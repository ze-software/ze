// Design: docs/architecture/doctor-and-health-checks.md -- the l2tp-shaper-apply runtime check and its two codes
// Related: shaper.go -- onSessionUp, onSessionRateChange, onSessionDown and applyOwnedRates raise and clear its warnings
// Related: rate_transaction.go -- applyRate raises and clears a session's not-applied warning
// Related: register.go -- runPlugin declares the check and answers its callback

package l2tpshaper

import (
	"errors"

	"github.com/ze-software/ze/internal/component/traffic"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/health"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// codeShaperNotApplied names a subscriber session whose rate the traffic
	// backend refused, at session-up, at a rate change, or when traffic control
	// loaded a backend, or that lost its rate when traffic control stopped. Its
	// subject is the session's canonical subscriber ID.
	codeShaperNotApplied = "doctor-l2tp-shaper-not-applied"
	// codeShaperNotRestored names an interface whose original queueing state
	// the traffic backend refused to restore after its session ended. Its
	// subject is the interface name, because the session is gone and the
	// interface is what keeps the problem.
	codeShaperNotRestored = "doctor-l2tp-shaper-not-restored"

	shaperHealthCheckName = "l2tp-shaper-apply"
	// shaperNotAppliedFix lists every shaped session with the rate in force. A
	// session at the wrong rate shows it, and one with no limit is absent.
	shaperNotAppliedFix = "ze show l2tp shaper"
	// shaperNotRestoredFix lists the active warnings, each naming the
	// interface and the backend's cause. It is the fix when the backend names none.
	shaperNotRestoredFix = "ze show warnings"
	// findingDetailError is the report detail key that holds a finding's cause.
	findingDetailError     = "error"
	findingDetailInterface = "interface"

	notAppliedAtSessionUp = "The shaper could not apply the subscriber's rate when the session came up"
	notAppliedAtRate      = "The shaper could not apply the subscriber's new rate"
	notAppliedAtLoad      = "The shaper could not apply the subscriber's rate again when traffic control started, stopped or changed its backend"
	notAppliedOwedWhy     = "the session runs without its rate until traffic control loads a backend that accepts it, RADIUS sets a rate, or the subscriber reconnects"
	notAppliedRateWhy     = "the session keeps its previous rate until a later rate change is applied"
	notRestoredProblem    = "The shaper could not restore the interface's original queueing after its session ended"
	notRestoredWhy        = "the interface keeps the departed subscriber's rate, so the next session on it is limited to that rate until the shaper applies its own"
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this
// package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:  codeShaperNotApplied,
		Title: "Subscriber shaping not applied",
		Description: "The l2tp-shaper plugin asked the traffic backend to program a subscriber session's download qdisc " +
			"and upload policer, and the backend refused. The shaper asks when the session comes up, when its rate changes, " +
			"and again each time traffic control starts, stops or changes its backend, because closing a backend removes the " +
			"limits of every session. After a refused rate change Ze puts the previous rate back. When the backend refuses that " +
			"too, and in the other cases, the session has no limit, and `show l2tp shaper` does not list it. The warning names " +
			"the subscriber, the interface and the backend's cause, often that no traffic backend is loaded. When the interface " +
			"has a queueing discipline that Ze could not put back, its fix is the command that makes the interface usable. The " +
			"warning is cleared when a rate for the session is applied or when the session ends. Repair the cause. The shaper then applies the rate when traffic control next loads a backend, when " +
			"RADIUS sets a rate, or when the subscriber reconnects.",
		Examples: []string{shaperNotAppliedFix, "ze show diagnostic " + codeShaperNotApplied},
	},
	{
		Code:  codeShaperNotRestored,
		Title: "Interface keeps a departed subscriber's shaping",
		Description: "When a subscriber session ends, the l2tp-shaper plugin asks the traffic backend to put back the " +
			"interface's original queueing and remove its upload policer, and the backend refused. A pppN name is reused " +
			"as soon as the subscriber count drops, so the next session on that interface is limited to the departed " +
			"subscriber's rate until the shaper programs it. The warning names the interface and the backend's cause. Its " +
			"fix is the command that removes the shaping, when the backend names one. The warning is cleared when the shaper " +
			"next programs or restores that interface, and when traffic control loads a backend, which tries the restore again.",
		Examples: []string{shaperNotRestoredFix, "ze show diagnostic " + codeShaperNotRestored},
	},
}

// registerDoctorCodes registers this package's doctor diagnostic codes. It
// MUST be called once, from init.
func registerDoctorCodes() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: " + Name + ": doctor code registration refused: " + err.Error())
		}
	}
}

// shaperHealthDeclaration is the runtime check the plugin declares at Stage 1.
// The running shaper raises the warnings itself, so its doctor callback reads
// them.
func shaperHealthDeclaration() rpc.DoctorCheckDecl {
	return rpc.DoctorCheckDecl{
		Name: shaperHealthCheckName, Phase: rpc.DoctorPhaseRuntime, Order: 713,
		Codes: []string{codeShaperNotApplied, codeShaperNotRestored},
	}
}

// checkShaperHealth answers the plugin's runtime doctor callback.
func checkShaperHealth(name string) ([]rpc.DoctorCheckDiagnostic, error) {
	if name != shaperHealthCheckName {
		return nil, opererr.New("Unknown shaper runtime check "+name,
			"The l2tp-shaper plugin declares only its "+shaperHealthCheckName+" check", "ze show doctor")
	}
	findings := retainedFindings(codeShaperNotApplied)
	return append(findings, retainedFindings(codeShaperNotRestored)...), nil
}

// retainedFindings answers this plugin's retained warnings under one doctor
// code as findings, each with its subject, message, cause and fix. With none
// retained, an evicted warning still answers as unknown, never as recovered.
func retainedFindings(code string) []rpc.DoctorCheckDiagnostic {
	var findings []rpc.DoctorCheckDiagnostic
	warnings := report.Warnings()
	for i := range warnings {
		issue := &warnings[i]
		if issue.Source != Name {
			continue
		}
		if issue.Code != code {
			continue
		}
		message := issue.Subject + ": " + issue.Message
		if cause, found := issue.Detail[findingDetailError].(string); found {
			message += ": " + cause
		}
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code: issue.Code, Severity: string(diagnostic.SeverityWarning), Message: message, Fix: issue.Fix,
		})
	}
	if len(findings) != 0 {
		return findings
	}
	status, reason := report.HealthProbeDegraded(code)()
	if status != health.StatusHealthy {
		return []rpc.DoctorCheckDiagnostic{{Code: code,
			Severity: string(diagnostic.SeverityWarning), Message: reason, Fix: shaperNotRestoredFix}}
	}
	return findings
}

// reportNotApplied logs and raises the warning of a session whose rate the
// backend refused. problem and why are the notApplied* pair of the event that
// failed. Callers MUST hold mutationMu, so a session-down that clears the
// warning cannot run between the failure and the raise.
func reportNotApplied(subscriberID, iface, problem, why string, err error) {
	fix, cause := sessionFailure(err, shaperNotAppliedFix)
	logger().Warn("l2tp-shaper: "+problem+"; "+why,
		"code", codeShaperNotApplied, "subscriber", subscriberID, findingDetailInterface, iface,
		"error", cause, "fix", fix)
	var message textbuf.Buffer
	message.Str(problem).Str(" on ").Str(iface).Str("; ").Str(why)
	report.RaiseWarningFix(Name, codeShaperNotApplied, subscriberID, report.FitMessage(message.String()),
		fix, map[string]any{findingDetailInterface: iface, findingDetailError: cause.Error()})
}

// sessionFailure answers the fix and the cause to show for err, which the backend
// answered for the limit of a session, or for the restore after the session ended. An
// error that carries a fix answers its own, and any other error answers fix. The text
// of a traffic.RefusedInterfaceError asks for a commit, which applies no limit of a
// session, so its cause takes the place of err.
func sessionFailure(err error, fix string) (string, error) {
	if refused, ok := errors.AsType[*traffic.RefusedInterfaceError](err); ok {
		return refused.Fix, refused.Cause
	}
	if shaped, ok := errors.AsType[*traffic.ShapedInterfaceError](err); ok {
		return shaped.Fix, err
	}
	return fix, err
}

// clearNotApplied clears the warning of the session subscriberID: its rate
// was applied, or it ended. Safe for concurrent use.
func clearNotApplied(subscriberID string) {
	report.ClearWarning(Name, codeShaperNotApplied, subscriberID)
}

// notRestoredSubject scopes a not-restored warning to the original created PPP
// unit when an IfIndex is present, so reusing pppN for a replacement session
// neither clears nor collides with the departed unit's warning.
func notRestoredSubject(target traffic.UnitTarget) string {
	if target.IfIndex == 0 {
		return target.Name
	}
	var buf textbuf.Buffer
	return buf.Str(target.Name).Str("#").Uint(uint64(target.IfIndex)).String()
}

// reportNotRestoredTarget logs and raises the warning of an original unit the
// backend refused to restore after subscriberID ended on it. Callers MUST hold
// mutationMu.
func reportNotRestoredTarget(subscriberID string, target traffic.UnitTarget, err error) {
	fix, cause := sessionFailure(err, shaperNotRestoredFix)
	logger().Warn("l2tp-shaper: "+notRestoredProblem+"; "+notRestoredWhy,
		"code", codeShaperNotRestored, "subscriber", subscriberID, findingDetailInterface, target.Name,
		"ifindex", target.IfIndex, "error", cause, "fix", fix)
	details := map[string]any{"subscriber": subscriberID, findingDetailInterface: target.Name, findingDetailError: cause.Error()}
	if target.IfIndex != 0 {
		details["ifindex"] = target.IfIndex
	}
	report.RaiseWarningFix(Name, codeShaperNotRestored, notRestoredSubject(target),
		notRestoredProblem+"; "+notRestoredWhy, fix, details)
}

// clearNotRestoredTarget clears the warning of target when a unit backend
// accepted a later program or restore of that same original unit.
func clearNotRestoredTarget(target traffic.UnitTarget) {
	clearNotRestored(notRestoredSubject(target))
}

// clearNotRestored clears the warning by stored report subject. Safe for
// concurrent use.
func clearNotRestored(subject string) {
	report.ClearWarning(Name, codeShaperNotRestored, subject)
}

// clearEveryNotRestored clears that warning of every interface. Safe for concurrent
// use.
func clearEveryNotRestored() {
	warnings := report.Warnings()
	for i := range warnings {
		if warnings[i].Source != Name {
			continue
		}
		if warnings[i].Code == codeShaperNotRestored {
			clearNotRestored(warnings[i].Subject)
		}
	}
}
