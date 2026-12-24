// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/bgp/plugins/adj_rib_in.

package adj_rib_in

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	// codeDoctorBGPAdjRIBInNLRIKeyFailed fires when a complex-family NLRI
	// (labeled unicast, VPN, EVPN, FlowSpec, etc.) cannot be keyed for
	// Adj-RIB-In installation or withdrawal.
	codeDoctorBGPAdjRIBInNLRIKeyFailed = "doctor-bgp-adj-rib-in-nlri-key-failed"
	// codeDoctorBGPAdjRIBInStopped fires when AdjRIBInManager enters terminal
	// mode after a validation owner failure and refuses all further routes.
	codeDoctorBGPAdjRIBInStopped = "doctor-bgp-adj-rib-in-stopped"
	// codeDoctorBGPValidationTimeout fires when pending received routes are
	// promoted to NotValidated after exceeding the validation timeout.
	codeDoctorBGPValidationTimeout = "doctor-bgp-validation-timeout"
	// codeDoctorBGPPeerUpReplayIncomplete fires when a peer-up Adj-RIB-In replay
	// fails or ends incomplete.
	codeDoctorBGPPeerUpReplayIncomplete = "doctor-bgp-peer-up-replay-incomplete"

	// fixShowAdjRIBIn is the operator command to inspect stored Adj-RIB-In state.
	fixShowAdjRIBIn = "ze show rib bgp | adj-rib-in"

	exampleDoctorJSON     = "ze doctor '|' json"
	exampleShowErrors     = "ze show errors"
	exampleShowDiagPrefix = "ze show diagnostic "
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:  codeDoctorBGPAdjRIBInNLRIKeyFailed,
		Title: "Adj-RIB-In could not derive a route key for a complex NLRI",
		Description: "An announced or withdrawn NLRI for a complex address family (such as labeled unicast, VPN, EVPN, or FlowSpec) " +
			"could not be converted into a storage key, so that NLRI was not installed or removed in Adj-RIB-In while other NLRIs in " +
			"the UPDATE continued processing. ze_adjribin_nlri_key_errors_total counts every occurrence; warnings are rate-limited per " +
			"peer, family, and operation. Remedy: inspect stored received routes with `ze show rib bgp | adj-rib-in` and check peer session " +
			"negotiation and wire encodings.",
		Examples: []string{exampleDoctorJSON, exampleShowErrors, exampleShowDiagPrefix + codeDoctorBGPAdjRIBInNLRIKeyFailed},
	},
	{
		Code:  codeDoctorBGPAdjRIBInStopped,
		Title: "Adj-RIB-In entered terminal state and refuses routes",
		Description: "The Adj-RIB-In receive store stopped accepting routes after a validation owner failure set its terminal " +
			"state, so every new route is refused until the daemon restarts. Remedy: restart the Ze daemon to reinitialize " +
			"Adj-RIB-In and its validation owner.",
		Examples: []string{exampleDoctorJSON, exampleShowDiagPrefix + codeDoctorBGPAdjRIBInStopped},
	},
	{
		Code:  codeDoctorBGPValidationTimeout,
		Title: "Received BGP routes promoted to NotValidated after validation timeout",
		Description: "Pending routes in Adj-RIB-In did not receive a validation verdict within the configured timeout and were " +
			"promoted to NotValidated so route processing could continue. Remedy: inspect RPKI cache status with `ze show bgp rpki` " +
			"and verify cache connectivity and validation-timeout configuration.",
		Examples: []string{exampleDoctorJSON, "ze show bgp rpki", exampleShowDiagPrefix + codeDoctorBGPValidationTimeout},
	},
	{
		Code:  codeDoctorBGPPeerUpReplayIncomplete,
		Title: "Adj-RIB-In peer-up replay failed or ended incomplete",
		Description: "Replaying stored received routes for a newly established peer failed or ended before completion, so the " +
			"peer may be missing routes learned before it came up. Remedy: reset the affected peer session with " +
			"`ze request peer <peer> teardown 4` to trigger a fresh replay.",
		Examples: []string{exampleDoctorJSON, exampleShowErrors, exampleShowDiagPrefix + codeDoctorBGPPeerUpReplayIncomplete},
	},
}

// doctorEventCodes declares the transient report-bus event codes this package raises.
var doctorEventCodes = []diagnostic.EventCode{
	{Code: codeDoctorBGPAdjRIBInNLRIKeyFailed},
	{Code: codeDoctorBGPPeerUpReplayIncomplete},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: adj-rib-in: doctor code registration refused: " + err.Error())
		}
	}
	for _, ev := range doctorEventCodes {
		if err := diagnostic.RegisterEventCode(ev); err != nil {
			panic("BUG: adj-rib-in: doctor event code registration refused: " + err.Error())
		}
	}
}
