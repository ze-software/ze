// Design: docs/architecture/fleet-config.md -- a client whose hub has no configuration for it
// Related: client.go -- both fetch paths hand each answer to answeredNoConfig first
// Related: chain.go -- chainRuntime keeps the wait, because the ping loop reads it too
// Related: first_wait.go -- the same wait for a device that has nothing to run yet
// Related: handler.go -- the warning of a refused configuration, which a wait clears

package managed

import (
	"context"

	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/fleet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// configWaitingSubject is the report-bus subject of the one warning this
	// device holds while its hub has no configuration for it.
	configWaitingSubject = "configuration from the hub"
	// configWaitingNoReason and configWaitingNoText stand for what a hub left
	// out of its answer, so the warning never ends on an empty name.
	configWaitingNoReason = "not given"
	configWaitingNoText   = "the hub gave no reason"
)

// configWait is why a device waits for a configuration: the reason code its
// hub gave, and the key of the label that is not set when that is the cause.
// Both come from the hub, bounded and with no control character.
type configWait struct {
	reason string
	label  string
}

// answeredNoConfig settles a fetch answer that says the hub has no
// configuration for this device now, and answers true for it. The caller MUST
// hand it every answer of a config-fetch before it reads any other field, and
// MUST go no further with one it settled. It answers false for any other
// answer, which ends a wait.
//
// A device that waits applies nothing and sends no acknowledgement: it keeps
// the configuration it runs. The caller keeps the session, whose next
// config-changed fetches again, or ends the session when that fetch gets no
// answer (errNoticeUnanswered). An edit the device holds goes to the hub as
// under a hold (uploadHeld), so the hub's operator can adopt it. active and
// baseline are the two hashes read before the fetch.
func answeredNoConfig(ctx context.Context, mc *rpc.MuxConn, cfg *ClientConfig, access *BaselineAccess, resp fleet.ConfigFetchResponse, active, baseline ConfigVersion) bool {
	if resp.Status != fleet.FetchStatusNoConfig {
		cfg.endConfigWait()
		return false
	}
	cfg.startConfigWait(resp)
	// The hub no longer offers a configuration this device refused earlier.
	clearConfigRefused()
	holding := Diverged(active, baseline)
	if holding {
		uploadHeld(ctx, mc, cfg, access, active, resp)
	}
	cfg.reportHold(holding)
	return true
}

// startConfigWait records that this device waits, and says why in one log
// line and one report-bus warning. The same reason and label again says
// nothing: only a change is news to the operator.
func (cfg *ClientConfig) startConfigWait(resp fleet.ConfigFetchResponse) {
	wait, text := configWaitOf(resp)
	if !cfg.chain().startWait(wait) {
		return
	}
	fix := configWaitFix(cfg.Server)
	logger().Warn("the hub has no configuration for this device now; this device keeps the configuration it runs and waits for one",
		"code", codeDoctorManagedConfigWaiting, "name", cfg.Name, "server", cfg.Server,
		"reason", wait.reason, "text", text, "label", wait.label, "fix", fix)
	report.RaiseWarningFix(doctorComponent, codeDoctorManagedConfigWaiting, configWaitingSubject,
		report.FitMessage(wait.problem(text)+
			". This device keeps the configuration it runs, stays connected and fetches again when its hub announces a configuration"),
		fix)
}

// configWaitOf reads why the hub has no configuration out of a no-config
// answer: the reason and the label, and the text that says the reason in
// words. All three come from the hub, so they are bounded and hold no control
// character. The reason and the text are never empty.
func configWaitOf(resp fleet.ConfigFetchResponse) (wait configWait, text string) {
	wait.reason = boundResyncAlarmText(resp.Reason, configWaitingNoReason)
	if resp.Label != "" {
		wait.label = boundResyncAlarmText(resp.Label, configWaitingNoReason)
	}
	return wait, boundResyncAlarmText(resp.Text, configWaitingNoText)
}

// problem says what is wrong in the operator's words, for a running device and
// for a first start alike. text is the one configWaitOf answered.
func (w configWait) problem(text string) string {
	said := "the hub has no configuration for this device now: " + text + " (reason " + w.reason + ")"
	if w.label == "" {
		return said
	}
	return said + ". The label that is not set is " + w.label
}

// configWaitFix is what an operator runs to see the cause and correct it. It
// runs on the hub: nothing on the device is wrong.
func configWaitFix(server string) string {
	return "ze show fleet assignment on the hub at " + server
}

// endConfigWait ends the wait and clears its warning. It does nothing for a
// device that does not wait.
func (cfg *ClientConfig) endConfigWait() {
	if !cfg.chain().endWait() {
		return
	}
	report.ClearWarning(doctorComponent, codeDoctorManagedConfigWaiting, configWaitingSubject)
}
