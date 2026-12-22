// Design: docs/architecture/fib/fib-depth-4-srv6.md -- VPP SRv6 refusal and ownership-restore doctor check
// Related: srv6_state.go -- durable ownership restore and store-unavailable classification
// Related: srv6.go -- SRv6 steering lifecycle whose refusals this check reports
// Related: register_doctor.go -- registers the explanation of the code this check reports
//
// The fib-vpp-srv6 check reports what only the writer knows: an SRv6 ownership
// reconciliation error that blocks route mutations to preserve forwarding, and
// each SRv6 service route fib-vpp refused (for example because no persistent
// daemon store is initialized or VPP steering failed). When no persistent store
// exists and no SRv6 service route was requested, plain IP and MPLS routes are
// programmed normally and this check stays silent. It runs in the runtime phase
// through fib-vpp's own doctor callback, because the writer lives in fib-vpp's
// process, which may be a forked one.
//
// It also warns about SRv6 steering that stays in a VPP table the main table
// used before `fib vpp table-id` changed, once the replay after the restart had
// its time to move it. Ze does not remove that steering by itself: a prefix
// missing from a partial replay is no proof that its route is gone.
package fibvpp

import (
	"errors"
	"slices"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/privilege"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// srv6CheckName is the runtime doctor check for fib-vpp's SRv6 ownership and
// route refusals.
const srv6CheckName = "fib-vpp-srv6"

// codeSRv6Refused names an SRv6 ownership reconciliation failure or an SRv6
// service route that fib-vpp refused to program into VPP.
const codeSRv6Refused = "doctor-fib-vpp-srv6-refused"

// codeSRv6FormerTable names SRv6 steering that stays in a former VPP table of
// the main table, because no main route for the prefix came to replace it.
const codeSRv6FormerTable = "doctor-fib-vpp-srv6-former-table"

// srv6CheckDecl declares the runtime check in fib-vpp's Stage 1 registration,
// so `show doctor` asks fib-vpp's process for it.
var srv6CheckDecl = rpc.DoctorCheckDecl{
	Name:  srv6CheckName,
	Phase: rpc.DoctorPhaseRuntime,
	Codes: []string{codeSRv6Refused, codeSRv6FormerTable},
}

// srv6RefusedCodeMeta is the explanation `ze show diagnostic` prints for
// codeSRv6Refused.
var srv6RefusedCodeMeta = diagnostic.CodeMeta{
	Code:  codeSRv6Refused,
	Title: "VPP SRv6 service route or ownership restore was refused",
	Description: "fib-vpp records VPP SRv6 policies, steering entries and ordinary fallback routes in " +
		"daemon-owned durable state so a restart can reconcile ownership without touching another writer's " +
		"entries. When no persistent store is configured, plain IP and MPLS routes are still programmed, " +
		"while any SRv6 service route is refused and reported here. This ERROR also fires when durable SRv6 " +
		"ownership cannot be restored (corrupt state, unreadable store, conflicting VPP policy, or an " +
		"unconfirmed mutation), in which case fib-vpp blocks further route mutations to preserve forwarding, " +
		"or when an SRv6 steering mutation fails. Remedy: when durable state is unavailable, initialize a " +
		"persistent store with `ze init`, then restart Ze; when ownership restore failed, run `ze show data check`, " +
		"then restart Ze; when VPP does not hold the table of the route, create it with `vppctl ip table add` (IPv4) " +
		"or `vppctl ip6 table add` (IPv6) and the table number, then restart Ze; otherwise restart Ze using the " +
		"command in the finding's fix.",
	Examples: []string{exampleShowDoctor, "ze show diagnostic doctor-fib-vpp-srv6-refused"},
}

// srv6FormerTableCodeMeta is the explanation `ze show diagnostic` prints for
// codeSRv6FormerTable.
var srv6FormerTableCodeMeta = diagnostic.CodeMeta{
	Code:  codeSRv6FormerTable,
	Title: "SRv6 steering stays in a VPP table the main table no longer uses",
	Description: "After a change of `fib vpp table-id` and a restart, Ze moves the SRv6 steering of a main route to " +
		"the new VPP table when the route is next announced, and removes it when the route is withdrawn. This WARNING " +
		"means the replay after the restart is over and did not name the prefix, so its steering is still in the former " +
		"table and VPP still forwards the prefix there through SRv6. Ze does not remove it by itself, because a prefix " +
		"the replay did not name can still have a route. Remedy: when the prefix has no main route any more, remove the " +
		"steering with the `vppctl sr steer del` command in the finding's fix, then restart Ze, which forgets its record " +
		"of the steering. The finding also clears when a main route for the prefix is announced or withdrawn.",
	Examples: []string{exampleShowDoctor, "ze show diagnostic doctor-fib-vpp-srv6-former-table"},
}

// refusedRoute is one entry of f.srv6Refusals as the check reports it. steered
// is true while VPP still holds SRv6 steering for the route.
type refusedRoute struct {
	srv6Refusal
	key     srv6RouteKey
	steered bool
}

// srv6RefusalFix returns the remediation command for one refused SRv6 route.
func srv6RefusalFix(err error) string {
	if isSRv6StoreUnavailable(err) {
		return "ze init, then " + privilege.RestartRemedy()
	}
	if missing, ok := errors.AsType[*missingTableError](err); ok {
		return missing.create + ", then " + privilege.RestartRemedy()
	}
	return privilege.RestartRemedy()
}

// srv6DoctorFindings answers the fib-vpp-srv6 runtime check. With no writer
// there is no SRv6 state to judge: VPP being unreachable is reported by the
// vpp component's own checks. Safe for concurrent use: takes f.mu.
func srv6DoctorFindings(f *fibVPP) []rpc.DoctorCheckDiagnostic {
	if f == nil {
		// refuse-by-default: guards answerDoctorCheck -- an unreachable VPP is the vpp component's finding, not this check's
		return nil
	}
	f.mu.Lock()
	restoreErr := f.srv6RestoreErr
	refused := make([]refusedRoute, 0, len(f.srv6Refusals))
	for key, refusal := range f.srv6Refusals {
		refused = append(refused, refusedRoute{srv6Refusal: refusal, key: key, steered: f.srv6Installed[key]})
	}
	former := f.formerSteeringLocked()
	f.mu.Unlock()

	var findings []rpc.DoctorCheckDiagnostic
	if restoreErr != nil {
		var tb textbuf.Buffer
		tb.Str("fib-vpp: SRv6 ownership reconciliation failed (").Str(restoreErr.Error()).
			Str("), so fib-vpp blocks route mutations to preserve forwarding")
		findings = append(findings, srv6RefusedFinding(tb.String(), "ze show data check, then "+privilege.RestartRemedy()))
	}
	slices.SortFunc(refused, func(a, b refusedRoute) int { return compareRouteKeys(a.key, b.key) })
	shown := min(len(refused), labelFindingsMax)
	for i := range refused[:shown] {
		findings = append(findings, srv6RefusedFinding(refused[i].message(), srv6RefusalFix(refused[i].err)))
	}
	if rest := len(refused) - shown; rest > 0 {
		var tb textbuf.Buffer
		tb.Str("fib-vpp: ").Int(int64(rest)).Str(" more SRv6 routes were refused, or could not be removed from VPP")
		var overflowErr error
		for i := range refused[shown:] {
			if err := refused[shown+i].err; isSRv6StoreUnavailable(err) {
				overflowErr = err
				break
			}
		}
		findings = append(findings, srv6RefusedFinding(tb.String(), srv6RefusalFix(overflowErr)))
	}
	return append(findings, srv6FormerTableFindings(former)...)
}

// message says what failed for the route, and whether VPP can still forward it
// through SRv6: a failed clean-up or a failed replacement leaves the steering
// that was there.
func (r *refusedRoute) message() string {
	var tb textbuf.Buffer
	if r.former {
		tb.Str("fib-vpp: what the main table left for ").Str(r.key.prefix.String()).Str(" in its former IP table ").
			Uint32(r.key.table).Str(" could not be removed (").Str(r.err.Error()).
			Str("), so VPP can still forward the prefix through it")
		return tb.String()
	}
	tb.Str("fib-vpp: SRv6 route ").Str(r.key.prefix.String()).Str(" in IP table ").Uint32(r.key.table)
	if r.sid.IsValid() {
		tb.Str(" (SID ").Str(r.sid.String()).Byte(')')
	}
	cause := r.err.Error()
	if missing, ok := errors.AsType[*missingTableError](r.err); ok {
		cause = missing.problem // the finding's fix replaces the one of the error text
	}
	tb.Str(" was refused (").Str(cause)
	if r.steered {
		tb.Str("), and VPP can still forward it through the SRv6 steering it holds")
	} else {
		tb.Str("), so it is not forwarding via SRv6")
	}
	return tb.String()
}

// srv6FormerTableFindings is one warning for each route in former, at most
// labelFindingsMax of them, and a count of the rest.
func srv6FormerTableFindings(former []srv6RouteKey) []rpc.DoctorCheckDiagnostic {
	shown := min(len(former), labelFindingsMax)
	findings := make([]rpc.DoctorCheckDiagnostic, 0, shown+1)
	for _, key := range former[:shown] {
		prefix := key.prefix.String()
		var message, fix textbuf.Buffer
		message.Str("fib-vpp: SRv6 steering of ").Str(prefix).Str(" stays in IP table ").Uint32(key.table).
			Str(", which held the main table before `fib vpp table-id` changed. No main route for the prefix has replaced ").
			Str("it since Ze opened VPP, so VPP still forwards the prefix in that table through SRv6")
		fix.Str("vppctl sr steer del l3 ").Str(prefix).Str(" fib-table ").Uint32(key.table).
			Str(", then ").Str(privilege.RestartRemedy())
		findings = append(findings, srv6FormerTableFinding(message.String(), fix.String()))
	}
	if rest := len(former) - shown; rest > 0 {
		var tb textbuf.Buffer
		tb.Str("fib-vpp: ").Int(int64(rest)).Str(" more prefixes keep SRv6 steering in a former IP table of the main table")
		findings = append(findings, srv6FormerTableFinding(tb.String(),
			"apply the fixes of the prefixes listed above, then run 'ze show doctor' to list the rest"))
	}
	return findings
}

// srv6FormerTableFinding is one codeSRv6FormerTable warning carrying message
// and fix.
func srv6FormerTableFinding(message, fix string) rpc.DoctorCheckDiagnostic {
	return rpc.DoctorCheckDiagnostic{
		Code:     codeSRv6FormerTable,
		Severity: string(diagnostic.SeverityWarning),
		Message:  message,
		Fix:      fix,
	}
}

// srv6RefusedFinding is one codeSRv6Refused error carrying message and fix.
func srv6RefusedFinding(message, fix string) rpc.DoctorCheckDiagnostic {
	return rpc.DoctorCheckDiagnostic{
		Code:     codeSRv6Refused,
		Severity: string(diagnostic.SeverityError),
		Message:  message,
		Fix:      fix,
	}
}
