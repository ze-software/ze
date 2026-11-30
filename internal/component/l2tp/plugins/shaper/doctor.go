// Design: docs/architecture/doctor-and-health-checks.md -- the l2tp-shaper-apply runtime check and its two codes
// Related: shaper.go -- onSessionUp, onSessionRateChange and onSessionDown raise and clear its warnings
// Related: rate_transaction.go -- applyRate clears a session's warning after a confirmed CoA rate
// Related: register.go -- runPlugin declares the check and answers its callback

package l2tpshaper

import (
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/health"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// codeShaperNotApplied names a subscriber session whose rate the traffic
	// backend refused, at session-up or at a rate change. Its subject is the
	// session's canonical subscriber ID.
	codeShaperNotApplied = "doctor-l2tp-shaper-not-applied"
	// codeShaperNotRestored names an interface whose original queueing state
	// the traffic backend refused to restore after its session ended. Its
	// subject is the interface name, because the session is gone and the
	// interface is what keeps the problem.
	codeShaperNotRestored = "doctor-l2tp-shaper-not-restored"

	shaperHealthCheckName = "l2tp-shaper-apply"
	// shaperNotAppliedFix lists every shaped session with the rate in force,
	// so the operator sees which session runs at the wrong rate.
	shaperNotAppliedFix = "ze show l2tp shaper"
	// shaperNotRestoredFix lists the active warnings, each naming the
	// interface and the backend's cause.
	shaperNotRestoredFix = "ze show warnings"
	// findingDetailError is the report detail key that holds a finding's cause.
	findingDetailError = "error"

	notAppliedAtSessionUp = "The shaper could not apply the subscriber's rate when the session came up"
	notAppliedAtRate      = "The shaper could not apply the subscriber's new rate"
	notAppliedUpWhy       = "the session runs without the rate the shaper owes it until the subscriber reconnects"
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
			"and upload policer, and the backend refused: at session-up the session then runs unshaped, and at a rate " +
			"change it keeps its previous rate. The warning names the subscriber, the interface and the backend's cause, " +
			"often that no traffic backend is loaded. It is cleared when a later rate for the session is applied or when " +
			"the session ends. Repair the traffic backend; a session that came up unshaped is shaped when it reconnects.",
		Examples: []string{shaperNotAppliedFix, "ze show diagnostic " + codeShaperNotApplied},
	},
	{
		Code:  codeShaperNotRestored,
		Title: "Interface keeps a departed subscriber's shaping",
		Description: "When a subscriber session ends, the l2tp-shaper plugin asks the traffic backend to put back the " +
			"interface's original queueing and remove its upload policer, and the backend refused. A pppN name is reused " +
			"as soon as the subscriber count drops, so the next session on that interface is limited to the departed " +
			"subscriber's rate until the shaper programs it. The warning names the interface and the backend's cause. " +
			"It is cleared when the shaper next programs or restores that interface.",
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
// The warnings live in the plugin's own process, so only its doctor callback
// can read them, whether the plugin runs internal or forked.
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
func reportNotApplied(subscriberID, iface, problem, why string, cause error) {
	logger().Warn("l2tp-shaper: "+problem+"; "+why,
		"code", codeShaperNotApplied, "subscriber", subscriberID, "interface", iface,
		"error", cause, "fix", shaperNotAppliedFix)
	var message textbuf.Buffer
	message.Str(problem).Str(" on ").Str(iface).Str("; ").Str(why)
	report.RaiseWarningFix(Name, codeShaperNotApplied, subscriberID, report.FitMessage(message.String()),
		shaperNotAppliedFix, map[string]any{"interface": iface, findingDetailError: cause.Error()})
}

// clearNotApplied clears the warning of the session subscriberID: its rate
// was applied, or it ended. Safe for concurrent use.
func clearNotApplied(subscriberID string) {
	report.ClearWarning(Name, codeShaperNotApplied, subscriberID)
}

// reportNotRestored logs and raises the warning of an interface the backend
// refused to restore after the session subscriberID ended on it. Callers MUST
// hold mutationMu.
func reportNotRestored(subscriberID, iface string, cause error) {
	logger().Warn("l2tp-shaper: "+notRestoredProblem+"; "+notRestoredWhy,
		"code", codeShaperNotRestored, "subscriber", subscriberID, "interface", iface,
		"error", cause, "fix", shaperNotRestoredFix)
	report.RaiseWarningFix(Name, codeShaperNotRestored, iface, notRestoredProblem+"; "+notRestoredWhy,
		shaperNotRestoredFix, map[string]any{"subscriber": subscriberID, findingDetailError: cause.Error()})
}

// clearNotRestored clears the warning of the interface iface: the backend
// accepted a later program or restore of it. Safe for concurrent use.
func clearNotRestored(iface string) {
	report.ClearWarning(Name, codeShaperNotRestored, iface)
}
