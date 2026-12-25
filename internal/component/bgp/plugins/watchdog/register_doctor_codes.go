// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/bgp/plugins/watchdog.

package watchdog

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	// codeDoctorBGPWatchdogRefused fires when the BGP engine refuses a watchdog
	// announce or withdraw operation for a peer.
	codeDoctorBGPWatchdogRefused = "doctor-bgp-watchdog-refused"
	// codeDoctorBGPWatchdogRouteDropped fires when a configured watchdog route
	// carries a duplicate key or an unrecognized address family.
	codeDoctorBGPWatchdogRouteDropped = "doctor-bgp-watchdog-route-dropped"

	exampleDoctorJSON     = "ze doctor '|' json"
	exampleShowErrors     = "ze show errors"
	exampleShowDiagPrefix = "ze show diagnostic "
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:  codeDoctorBGPWatchdogRefused,
		Title: "BGP engine refused a watchdog announce or withdraw",
		Description: "The BGP engine refused an announce or withdraw request sent by `bgp-watchdog` for a peer, so the " +
			"watchdog route state on that peer does not match the pool state. Remedy: inspect recent errors with " +
			"`ze show errors` and, if denied by bus permissions, add `bgp:update` from the watchdog endpoint to the peer's or " +
			"group's `bus { receive ... }` block.",
		Examples: []string{exampleDoctorJSON, exampleShowErrors, exampleShowDiagPrefix + codeDoctorBGPWatchdogRefused},
	},
	{
		Code:  codeDoctorBGPWatchdogRouteDropped,
		Title: "Configured BGP watchdog route is invalid or duplicate",
		Description: "A configured watchdog route has a duplicate key or uses an address family unknown to the watchdog " +
			"index, so it cannot be tracked or advertised reliably. Ze does not start a peer that the route reaches. Ze and " +
			"the other peers run. Remedy: remove the duplicate or unsupported route from the `update` block that the message " +
			"names, run `ze config validate`, and commit. The commit that corrects the route starts the peer.",
		Examples: []string{exampleDoctorJSON, exampleShowDiagPrefix + codeDoctorBGPWatchdogRouteDropped},
	},
}

// doctorEventCodes declares the transient report-bus event codes this package raises.
var doctorEventCodes = []diagnostic.EventCode{
	{Code: codeDoctorBGPWatchdogRefused},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: bgp-watchdog: doctor code registration refused: " + err.Error())
		}
	}
	for _, ev := range doctorEventCodes {
		if err := diagnostic.RegisterEventCode(ev); err != nil {
			panic("BUG: bgp-watchdog: doctor event code registration refused: " + err.Error())
		}
	}
}
