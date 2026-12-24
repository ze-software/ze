// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/bgp/server.

package server

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	// CodeDoctorBGPPluginsNotReady names the barrier failure logged here and
	// reported by the reactor using this session's successful marker writes.
	CodeDoctorBGPPluginsNotReady = "doctor-bgp-plugins-not-ready"
	// CodeDoctorBGPPluginEventsUndelivered is the doctor diagnostic code
	// "doctor-bgp-plugin-events-undelivered" for BGP EventBus notifications
	// that could not be emitted to subscribed components or plugins.
	CodeDoctorBGPPluginEventsUndelivered = "doctor-bgp-plugin-events-undelivered"

	// PluginEventsUndeliveredFix is the executable CLI command operators run
	// to inspect plugin state when a BGP EventBus notification fails to emit.
	PluginEventsUndeliveredFix = "ze show system subsystem list"

	// CodeDoctorBGPOpenValidationUnavailable is the doctor diagnostic code
	// "doctor-bgp-open-validation-unavailable" for an OPEN refused because a
	// plugin that holds the peer's OPEN policy could not be asked. The server
	// spells it because the reactor imports this package: askOpenValidators
	// logs under it here, and the reactor's bgp-runtime check declares it.
	CodeDoctorBGPOpenValidationUnavailable = "doctor-bgp-open-validation-unavailable"

	// OpenValidationUnavailableFix is the command that shows which plugin is
	// not running or not answering.
	OpenValidationUnavailableFix = "ze show system subsystem list"

	// CodeDoctorBGPRepeatedOpenRefused is the doctor diagnostic code
	// "doctor-bgp-repeated-open-refused" for a plugin that started while a
	// session was up and refused its OPEN. The reactor raises it.
	CodeDoctorBGPRepeatedOpenRefused = "doctor-bgp-repeated-open-refused"

	doctorShowCmd = "ze show doctor"
)

func init() {
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code: CodeDoctorBGPPluginsNotReady, Title: "A BGP plugin failed to become ready",
		Description: "A startup timeout or a peer-up delivery left a plugin unready. The row names the affected sessions that actually sent End-of-RIB while that plugin was missing. Inspect process status and its startup or delivery errors.",
		Examples:    []string{doctorShowCmd, PluginEventsUndeliveredFix},
	}); err != nil {
		panic("BUG: bgp server: doctor code registration refused: " + err.Error())
	}
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code:  CodeDoctorBGPPluginEventsUndelivered,
		Title: "BGP event could not be delivered on the event bus",
		Description: "The BGP engine or server could not emit a runtime notification " +
			"(such as End-of-RIB, listener-ready, congestion state, or update notification) " +
			"to subscribers on the internal event bus. " +
			"The BGP session keeps running, but plugins or components watching that event may miss a state transition. " +
			"Remedy: inspect running plugins with ze show system subsystem list and check ze show errors for the failing event.",
		Examples: []string{
			doctorShowCmd,
			"ze show errors",
			PluginEventsUndeliveredFix,
			"ze show diagnostic " + CodeDoctorBGPPluginEventsUndelivered,
		},
	}); err != nil {
		panic("BUG: bgp server: doctor code registration refused: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: CodeDoctorBGPPluginEventsUndelivered}); err != nil {
		panic("BUG: bgp server: event code registration refused: " + err.Error())
	}
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code:  CodeDoctorBGPRepeatedOpenRefused,
		Title: "A plugin that started while a BGP session was up refuses its OPEN",
		Description: "A plugin that validates OPENs (for example bgp-role, the RFC 9234 role check) started while the session was up. " +
			"Ze gave it the OPEN of that session, and it refused. " +
			"The session stays up, because the start of a plugin never ends one, but the next session of the peer is refused. " +
			"Remedy: correct the peer's configuration that the plugin checks, or have the peer's operator correct its side.",
		Examples: []string{
			"ze show errors",
			"ze show bgp peer",
			"ze show diagnostic " + CodeDoctorBGPRepeatedOpenRefused,
		},
	}); err != nil {
		panic("BUG: bgp server: doctor code registration refused: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: CodeDoctorBGPRepeatedOpenRefused}); err != nil {
		panic("BUG: bgp server: event code registration refused: " + err.Error())
	}
	// No event code: the reactor's bgp-runtime check reports the standing
	// state, so the code is declared by that check and by nothing else.
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code:  CodeDoctorBGPOpenValidationUnavailable,
		Title: "BGP OPEN refused because its validation plugin did not answer",
		Description: "A plugin holds OPEN policy for this peer (for example bgp-role, the RFC 9234 role check) and could not be asked: " +
			"it has no connection to the engine, or its answer did not arrive. " +
			"Ze refuses the connection whose OPEN it could not validate. A separately established connection can keep serving the peer. " +
			"Remedy: find the plugin with ze show system subsystem list and restart it, or delete the peer's configuration that the plugin validates.",
		Examples: []string{
			doctorShowCmd,
			OpenValidationUnavailableFix,
			"ze show diagnostic " + CodeDoctorBGPOpenValidationUnavailable,
		},
	}); err != nil {
		panic("BUG: bgp server: doctor code registration refused: " + err.Error())
	}
}
