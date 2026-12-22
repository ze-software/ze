// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- the route tables fib-vpp has a VPP table for
// Related: tables.go -- vppChangeOf, whose refusals this check reports
// Related: register_doctor.go -- registers the explanation of the code this check reports
//
// The fib-vpp-refused-routes check reports each route the writer refused because
// its table, or the table its next hop is looked up in, is one no route can
// name. It runs in the runtime phase through fib-vpp's own doctor callback,
// because the refusals live in fib-vpp's process, which may be a forked one.
package fibvpp

import (
	"errors"
	"slices"

	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/privilege"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// refusedRoutesCheckName is the runtime doctor check for the routes fib-vpp
// refused for the table they name.
const refusedRoutesCheckName = "fib-vpp-refused-routes"

// codeRouteRefused names a route whose tables map to no VPP table.
const codeRouteRefused = "doctor-fib-vpp-route-refused"

// refusedRoutesCheckDecl declares the runtime check in fib-vpp's Stage 1
// registration, so `show doctor` asks fib-vpp's process for it.
var refusedRoutesCheckDecl = rpc.DoctorCheckDecl{
	Name:  refusedRoutesCheckName,
	Phase: rpc.DoctorPhaseRuntime,
	Codes: []string{codeRouteRefused},
}

// routeRefusedCodeMeta is the explanation `ze show diagnostic` prints for
// codeRouteRefused.
var routeRefusedCodeMeta = diagnostic.CodeMeta{
	Code:  codeRouteRefused,
	Title: "fib-vpp refused a route because of the table it names",
	Description: "A route is in the main table, 254, or in the table of a network instance, 1000 to 1999, and its next " +
		"hop is looked up in one of the same tables. fib-vpp has a VPP table for those alone. This ERROR means a route " +
		"was published to it with another number, or with none, which the finding shows as table 0, so fib-vpp sent " +
		"VPP nothing for it. The number comes with the route, " +
		"so no setting under `fib vpp` changes it. Remedy: restart Ze, which publishes every route again. When the " +
		"finding comes back, run `ze show plugin list`, and correct or remove the external plugin that publishes the " +
		"route. The finding clears when the route is withdrawn, or announced again with tables a route can name. The finding " +
		"of a route that named no table stays until it is withdrawn without one, or Ze restarts. The fix " +
		"gives the restart for this process: a systemd command only when ze runs under ze.service, otherwise the steps " +
		"for a ze started another way.",
	Examples: []string{exampleShowDoctor, "ze show diagnostic doctor-fib-vpp-route-refused"},
}

// noteTableVerdictLocked records err, the answer vppChangeOf gave for change, or
// drops the recorded refusal of the same route when the tables are accepted. A
// withdrawal always drops it, because the refused route is gone. A change that
// names no table is recorded and dropped under table 0, which is no route's
// table, so it never touches the finding of a main-table route. Caller MUST hold
// f.mu.
func (f *fibVPP) noteTableVerdictLocked(change *incomingChange, err error) {
	key := routeTableKey{prefix: change.Prefix.Masked(), table: change.TableID}
	switch change.Action.Verb() {
	case routeaction.VerbInstall, routeaction.VerbReplace:
		if err == nil {
			delete(f.tableRefusals, key)
			return
		}
		if f.tableRefusals == nil {
			f.tableRefusals = make(map[routeTableKey]tableRefusal)
		}
		f.tableRefusals[key] = tableRefusal{protocol: change.Protocol, err: err}
	case routeaction.VerbRemove:
		delete(f.tableRefusals, key)
	case routeaction.VerbSkip:
		// An unknown action announces no route and withdraws none.
	default:
		panic("BUG: invalid normalized route verb")
	}
}

// holdsRouteLocked reports whether VPP holds an earlier version of the route at
// key. Caller MUST hold f.mu.
func (f *fibVPP) holdsRouteLocked(key routeTableKey) bool {
	table, err := vppTableOf(key.table, f.srv6TableID)
	// refuse-by-default: guards refusedRouteDoctorFindings -- no VPP table is the route's, so no version of it was ever programmed
	if err != nil {
		return false
	}
	held := srv6RouteKey{prefix: key.prefix, table: table}
	if _, found := f.installed[held]; found {
		return true
	}
	return f.mplsInstalled[held] || f.srv6Installed[held]
}

// refusedTableRoute is one entry of f.tableRefusals as the check reports it.
// held is true while VPP holds an earlier version of the route.
type refusedTableRoute struct {
	tableRefusal
	key  routeTableKey
	held bool
}

// refusedRouteDoctorFindings answers the fib-vpp-refused-routes check: one error
// for each refused route, at most labelFindingsMax of them, and a count of the
// rest. Safe for concurrent use: it takes f.mu.
func refusedRouteDoctorFindings(f *fibVPP) []rpc.DoctorCheckDiagnostic {
	// refuse-by-default: guards answerDoctorCheck -- with no writer no route was refused, and the vpp component reports why VPP is unreachable
	if f == nil {
		return nil
	}
	f.mu.Lock()
	refused := make([]refusedTableRoute, 0, len(f.tableRefusals))
	for key, refusal := range f.tableRefusals {
		refused = append(refused, refusedTableRoute{tableRefusal: refusal, key: key, held: f.holdsRouteLocked(key)})
	}
	f.mu.Unlock()

	slices.SortFunc(refused, func(a, b refusedTableRoute) int {
		return compareRouteKeys(srv6RouteKey(a.key), srv6RouteKey(b.key))
	})
	shown := min(len(refused), labelFindingsMax)
	var findings []rpc.DoctorCheckDiagnostic
	for i := range refused[:shown] {
		findings = append(findings, routeRefusedFinding(refused[i].message()))
	}
	if rest := len(refused) - shown; rest > 0 {
		var tb textbuf.Buffer
		tb.Str("fib-vpp: ").Int(int64(rest)).Str(" more routes were refused because of the table they name")
		findings = append(findings, routeRefusedFinding(tb.String()))
	}
	return findings
}

// message names the route, the table that was refused, and whether VPP still
// holds an earlier version of the route.
func (r *refusedTableRoute) message() string {
	var tb textbuf.Buffer
	tb.Str("fib-vpp: route ").Str(r.key.prefix.String()).Str(" in route table ").Uint32(r.key.table)
	if r.protocol != "" {
		tb.Str(" from ").Str(r.protocol)
	}
	tb.Str(" was refused (")
	if _, err := vppTableOf(r.key.table, 0); err == nil {
		tb.Str("next hop: ") // the route's own table is a valid one
	}
	cause := r.err.Error()
	if refusal, ok := errors.AsType[*opererr.Error](r.err); ok {
		cause = refusal.Problem() // the finding's fix replaces the one of the error text
	}
	tb.Str(cause)
	if r.held {
		tb.Str("), so VPP keeps the earlier version of the route")
	} else {
		tb.Str("), so fib-vpp did not program it")
	}
	return tb.String()
}

// routeRefusedFinding is one codeRouteRefused error carrying message.
func routeRefusedFinding(message string) rpc.DoctorCheckDiagnostic {
	return rpc.DoctorCheckDiagnostic{
		Code:     codeRouteRefused,
		Severity: string(diagnostic.SeverityError),
		Message:  message,
		Fix:      privilege.RestartRemedy(),
	}
}
