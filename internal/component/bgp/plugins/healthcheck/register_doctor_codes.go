// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/bgp/plugins/healthcheck.

package healthcheck

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	// codeDoctorBGPHealthcheckDown fires when an enabled healthcheck probe is
	// in DOWN state or timing out.
	codeDoctorBGPHealthcheckDown = "doctor-bgp-healthcheck-down"
	// codeDoctorBGPHealthcheckHookFailed fires when a healthcheck state hook
	// command fails or times out.
	codeDoctorBGPHealthcheckHookFailed = "doctor-bgp-healthcheck-hook-failed"
	// codeDoctorBGPHealthcheckWatchdogFailed fires when healthcheck cannot
	// dispatch a state change to bgp-watchdog.
	codeDoctorBGPHealthcheckWatchdogFailed = "doctor-bgp-healthcheck-watchdog-failed"
	// codeDoctorBGPHealthcheckGroupUnused fires when a probe group names no
	// watchdog pool configured on any peer.
	codeDoctorBGPHealthcheckGroupUnused = "doctor-bgp-healthcheck-group-unused"
	// codeDoctorBGPHealthcheckIPUnapplied fires when a configured service IP
	// was not added to or removed from its interface.
	codeDoctorBGPHealthcheckIPUnapplied = "doctor-bgp-healthcheck-ip-unapplied"

	exampleDoctorJSON     = "ze doctor '|' json"
	exampleShowErrors     = "ze show errors"
	exampleShowDiagPrefix = "ze show diagnostic "
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:  codeDoctorBGPHealthcheckDown,
		Title: "BGP healthcheck probe is down or timing out",
		Description: "An enabled BGP healthcheck probe is in DOWN state or timing out, so the associated watchdog routes " +
			"are withdrawn or degraded according to the probe configuration. Remedy: inspect probe state and failure details " +
			"with `ze show bgp healthcheck` and restore the monitored service.",
		Examples: []string{exampleDoctorJSON, "ze show bgp healthcheck", exampleShowDiagPrefix + codeDoctorBGPHealthcheckDown},
	},
	{
		Code:  codeDoctorBGPHealthcheckHookFailed,
		Title: "BGP healthcheck state hook command failed",
		Description: "A configured state-transition hook command for a BGP healthcheck probe exited non-zero or timed out, " +
			"so external actions expected on probe state change may not have run. Remedy: inspect recent errors with " +
			"`ze show errors` and test the configured hook command.",
		Examples: []string{exampleDoctorJSON, exampleShowErrors, exampleShowDiagPrefix + codeDoctorBGPHealthcheckHookFailed},
	},
	{
		Code:  codeDoctorBGPHealthcheckWatchdogFailed,
		Title: "BGP healthcheck could not drive bgp-watchdog",
		Description: "Healthcheck failed to dispatch an announce or withdraw transition to `bgp-watchdog` (or received a " +
			"non-done status), so the probe state change did not reach the advertised BGP routes. `ze show doctor` reports it until " +
			"a later command succeeds, and `ze show errors` holds one event for each state change. Remedy: when the message says no " +
			"watchdog group has the name, add that group to a peer or change the probe's `group`; otherwise verify that " +
			"`bgp-watchdog` is running.",
		Examples: []string{exampleDoctorJSON, exampleShowErrors, exampleShowDiagPrefix + codeDoctorBGPHealthcheckWatchdogFailed},
	},
	{
		Code:  codeDoctorBGPHealthcheckGroupUnused,
		Title: "BGP healthcheck probe group matches no watchdog pool",
		Description: "A configured healthcheck probe references a `group` name that does not match any `bgp-watchdog` pool " +
			"configured on any peer, so announcing or withdrawing that group affects zero peers. Remedy: align the probe's " +
			"`group` with a configured watchdog pool or remove the unused probe.",
		Examples: []string{exampleDoctorJSON, exampleShowDiagPrefix + codeDoctorBGPHealthcheckGroupUnused},
	},
	{
		Code:  codeDoctorBGPHealthcheckIPUnapplied,
		Title: "BGP healthcheck service IP was not applied to its interface",
		Description: "A service IP managed by `bgp-healthcheck` could not be added to or removed from its configured " +
			"network interface, leaving interface addressing out of sync with probe state. Remedy: inspect the interface " +
			"with `ze show interface | limit name <interface> | extensive`, and verify the configured interface name and address.",
		Examples: []string{exampleDoctorJSON, exampleShowDiagPrefix + codeDoctorBGPHealthcheckIPUnapplied},
	},
}

// doctorEventCodes declares the transient report-bus event codes this package raises.
var doctorEventCodes = []diagnostic.EventCode{
	{Code: codeDoctorBGPHealthcheckHookFailed},
	{Code: codeDoctorBGPHealthcheckWatchdogFailed},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: bgp-healthcheck: doctor code registration refused: " + err.Error())
		}
	}
	for _, ev := range doctorEventCodes {
		if err := diagnostic.RegisterEventCode(ev); err != nil {
			panic("BUG: bgp-healthcheck: doctor event code registration refused: " + err.Error())
		}
	}
}
