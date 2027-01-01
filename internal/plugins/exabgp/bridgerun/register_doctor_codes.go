// Design: docs/architecture/exabgp-bridge.md -- doctor diagnostic codes owned by internal/plugins/exabgp/bridgerun.
// Related: fleet.go -- invalid base64 UPDATE event warning site
package bridgerun

import "github.com/ze-software/ze/internal/core/diagnostic"

// codeDoctorInvalidBase64Update reports that the ExaBGP wrapper received a
// malformed positional `base64` UPDATE event line and refused it.
const codeDoctorInvalidBase64Update = "doctor-exabgp-invalid-base64-update"

// codeDoctorUnencodableEvent reports that the ExaBGP wrapper received a
// subscribed event whose type cannot be encoded for ExaBGP helper scripts.
const codeDoctorUnencodableEvent = "doctor-exabgp-unencodable-event"

// codeDoctorExitDispositionFailed reports that the ExaBGP wrapper failed to
// report its runtime exit disposition (`keep` or `withdraw`) to the daemon.
const codeDoctorExitDispositionFailed = "doctor-exabgp-exit-disposition-failed"

// codeDoctorRouterIDLookupFailed reports that the ExaBGP wrapper could not
// query or parse `show bgp peer | session-facts` to resolve IPv4 `next-hop self`
// router-IDs for IPv6 neighbors.
const codeDoctorRouterIDLookupFailed = "doctor-exabgp-router-id-lookup-failed"

// codeDoctorRefreshAnswerLate reports that the ExaBGP wrapper wrote held events to
// a script before the answer to its route refresh, because they reached the limit.
const codeDoctorRefreshAnswerLate = "doctor-exabgp-refresh-answer-late"

// Operator inspection commands listed beside every bridgerun doctor code.
const (
	exampleShowDoctor   = "ze show doctor"
	exampleShowWarnings = "ze show warnings"
)

var invalidBase64UpdateCodeMeta = diagnostic.CodeMeta{
	Code:  codeDoctorInvalidBase64Update,
	Title: "ExaBGP wrapper refused an invalid base64 UPDATE event",
	Description: "The ExaBGP wrapper received a positional `upd` event line that failed " +
		"syntax, bounds, or base64 validation and refused to forward it to operator scripts. " +
		"Inspect the warning error field and verify that the daemon and `ze exabgp plugin` binary " +
		"run the same version.",
	Examples: []string{
		exampleShowDoctor,
		exampleShowWarnings,
		"ze show diagnostic " + codeDoctorInvalidBase64Update,
	},
}

var unencodableEventCodeMeta = diagnostic.CodeMeta{
	Code:  codeDoctorUnencodableEvent,
	Title: "ExaBGP wrapper received an unencodable subscribed event",
	Description: "The ExaBGP wrapper received a bus event matching its receive subscription " +
		"whose type cannot be encoded in the ExaBGP script format. The warning is emitted once " +
		"per event type while valid subscribed events continue delivering normally. Restrict the " +
		"endpoint receive filter to supported BGP event types if the script does not expect it.",
	Examples: []string{
		exampleShowDoctor,
		exampleShowWarnings,
		"ze show diagnostic " + codeDoctorUnencodableEvent,
	},
}

var exitDispositionFailedCodeMeta = diagnostic.CodeMeta{
	Code:  codeDoctorExitDispositionFailed,
	Title: "ExaBGP wrapper failed to report its exit disposition",
	Description: "The ExaBGP wrapper adopted a script API version and attempted to tell " +
		"the daemon whether routes originated by this endpoint should be kept or withdrawn " +
		"on exit (`ze-plugin-engine:set-exit-disposition`), but the RPC returned an error. " +
		"Until the RPC succeeds or an explicit `external { on-exit ...; }` leaf is set, the " +
		"engine uses its default exit policy (`withdraw`).",
	Examples: []string{
		exampleShowDoctor,
		exampleShowWarnings,
		"ze show diagnostic " + codeDoctorExitDispositionFailed,
	},
}

var routerIDLookupFailedCodeMeta = diagnostic.CodeMeta{
	Code:  codeDoctorRouterIDLookupFailed,
	Title: "ExaBGP wrapper failed to resolve peer router-IDs for next-hop self",
	Description: "The ExaBGP wrapper could not query or parse `show bgp peer | session-facts` " +
		"while resolving IPv4 `next-hop self` announcements for IPv6 neighbors, so `next-hop self` " +
		"was passed through unchanged. Verify that the endpoint's bus send filter permits " +
		"`cli:show bgp peer` and that the BGP daemon is responding to session-facts queries.",
	Examples: []string{
		exampleShowDoctor,
		exampleShowWarnings,
		"ze show diagnostic " + codeDoctorRouterIDLookupFailed,
	},
}

var refreshAnswerLateCodeMeta = diagnostic.CodeMeta{
	Code:  codeDoctorRefreshAnswerLate,
	Title: "ExaBGP script got events before the answer to its route refresh",
	Description: "A script asked for a route refresh, and 8192 events for it arrived before the " +
		"daemon answered. The ExaBGP wrapper holds events until the answer is written, and does not " +
		"hold more than that, so it wrote them first. No event is lost, but a script that reads one " +
		"line after the command takes an event for its answer. If the script failed, restart its " +
		"endpoint. To keep it from happening, ask for one address family or one peer at a time.",
	Examples: []string{
		exampleShowDoctor,
		exampleShowWarnings,
		"ze show diagnostic " + codeDoctorRefreshAnswerLate,
	},
}

func init() {
	if err := diagnostic.Register(invalidBase64UpdateCodeMeta); err != nil {
		panic("BUG: bridgerun: register invalid-base64-update diagnostic code: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorInvalidBase64Update}); err != nil {
		panic("BUG: bridgerun: register invalid-base64-update event code: " + err.Error())
	}
	if err := diagnostic.Register(unencodableEventCodeMeta); err != nil {
		panic("BUG: bridgerun: register unencodable-event diagnostic code: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorUnencodableEvent}); err != nil {
		panic("BUG: bridgerun: register unencodable-event event code: " + err.Error())
	}
	if err := diagnostic.Register(exitDispositionFailedCodeMeta); err != nil {
		panic("BUG: bridgerun: register exit-disposition-failed diagnostic code: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorExitDispositionFailed}); err != nil {
		panic("BUG: bridgerun: register exit-disposition-failed event code: " + err.Error())
	}
	if err := diagnostic.Register(routerIDLookupFailedCodeMeta); err != nil {
		panic("BUG: bridgerun: register router-id-lookup-failed diagnostic code: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorRouterIDLookupFailed}); err != nil {
		panic("BUG: bridgerun: register router-id-lookup-failed event code: " + err.Error())
	}
	if err := diagnostic.Register(refreshAnswerLateCodeMeta); err != nil {
		panic("BUG: bridgerun: register refresh-answer-late diagnostic code: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorRefreshAnswerLate}); err != nil {
		panic("BUG: bridgerun: register refresh-answer-late event code: " + err.Error())
	}
}
