// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- the check on the routes that failed
// Related: route_failure.go -- the record this check reports
// Related: register_doctor.go -- registers the explanation of the code this check reports
//
// The fib-vpp-route-failures check reports each route VPP did not answer for,
// refused, or was not asked for. It runs in the runtime phase through fib-vpp's
// own doctor callback, because only the running writer in the daemon holds the
// record.
package fibvpp

import (
	"slices"
	"time"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/privilege"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// routeFailuresCheckName is the runtime doctor check for the routes that failed.
const routeFailuresCheckName = "fib-vpp-route-failures"

// codeRouteFailed names a route VPP does not hold as Ze wants it.
const codeRouteFailed = "doctor-fib-vpp-route-failed"

// routeFailuresCheckDecl declares the runtime check in fib-vpp's Stage 1
// registration, so `show doctor` asks fib-vpp's process for it.
var routeFailuresCheckDecl = rpc.DoctorCheckDecl{
	Name:  routeFailuresCheckName,
	Phase: rpc.DoctorPhaseRuntime,
	Codes: []string{codeRouteFailed},
}

// routeFailedCodeMeta is the explanation `ze show diagnostic` prints for
// codeRouteFailed.
var routeFailedCodeMeta = diagnostic.CodeMeta{
	Code:  codeRouteFailed,
	Title: "a route could not be programmed into VPP, or removed from it",
	Description: "Ze sent VPP a route, or its withdrawal, and VPP did not answer in time, VPP refused it, or fib-vpp " +
		"could not carry it out. This ERROR means VPP can forward the prefix in another way than Ze's routes say, or " +
		"drop it. The finding names the route and the reason, and `ze show fib vpp` lists the same routes with " +
		"`skipped` and `skip-reason`. Ze does not send the route again by itself: it is sent when its best path " +
		"changes, or when VPP reconnects. The bound on an answer is `ze.fib.vpp.reply-timeout`. Remedy: restart Ze, " +
		"which sends every route again. When VPP refuses the route again, correct what the reason names. The finding " +
		"clears when a later install, replacement or withdrawal of the route succeeds. The fix gives the restart for " +
		"this process: a systemd command only when ze runs under ze.service, otherwise the steps for a ze started " +
		"another way.",
	Examples: []string{exampleShowDoctor, "ze show fib vpp", "ze show diagnostic doctor-fib-vpp-route-failed"},
}

// failedRoute is one entry of f.routeFailures as the check reports it.
type failedRoute struct {
	routeFailure
	key srv6RouteKey
}

// routeFailureDoctorFindings answers the fib-vpp-route-failures check: one error
// for each failed route, at most labelFindingsMax of them, and a count of the
// rest. A route the fib-vpp-srv6 check reports is left to it. Safe for
// concurrent use: it takes f.mu.
func routeFailureDoctorFindings(f *fibVPP) []rpc.DoctorCheckDiagnostic {
	// refuse-by-default: guards answerDoctorCheck -- with no writer no route was sent, and the vpp component reports why VPP is unreachable
	if f == nil {
		return nil
	}
	f.mu.RLock()
	failed := make([]failedRoute, 0, len(f.routeFailures))
	for key, failure := range f.routeFailures {
		if refusal, found := f.srv6Refusals[key]; found && !refusal.former {
			continue
		}
		failed = append(failed, failedRoute{routeFailure: failure, key: key})
	}
	f.mu.RUnlock()

	now := f.nowTime()
	slices.SortFunc(failed, func(a, b failedRoute) int { return compareRouteKeys(a.key, b.key) })
	shown := min(len(failed), labelFindingsMax)
	var findings []rpc.DoctorCheckDiagnostic
	for i := range failed[:shown] {
		findings = append(findings, routeFailedFinding(failed[i].message(now)))
	}
	if rest := len(failed) - shown; rest > 0 {
		var tb textbuf.Buffer
		tb.Str("fib-vpp: ").Int(int64(rest)).Str(" more routes failed; 'ze show fib vpp' lists them")
		findings = append(findings, routeFailedFinding(tb.String()))
	}
	return findings
}

// message names the route, why it failed, and how long it has stayed failed.
func (r *failedRoute) message(now time.Time) string {
	var tb textbuf.Buffer
	if r.withdrawn {
		tb.Str("fib-vpp: the withdrawal of route ")
	} else {
		tb.Str("fib-vpp: route ")
	}
	tb.Str(r.key.prefix.String()).Str(" in IP table ").Uint32(r.key.table).Str(" failed. ").Str(r.text())
	if r.withdrawn {
		tb.Str(". VPP can still forward the prefix through it")
	}
	if !r.firstFailed.IsZero() {
		age := max(now.Sub(r.firstFailed), 0)
		tb.Str(" (failing for ").Str(age.Truncate(time.Second).String()).Byte(')')
	}
	return tb.String()
}

// routeFailedFinding is one codeRouteFailed error carrying message.
func routeFailedFinding(message string) rpc.DoctorCheckDiagnostic {
	return rpc.DoctorCheckDiagnostic{
		Code:     codeRouteFailed,
		Severity: string(diagnostic.SeverityError),
		Message:  message,
		Fix:      privilege.RestartRemedy(),
	}
}
