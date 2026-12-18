// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/bgp/plugins/rr.

package rr

import (
	"github.com/ze-software/ze/internal/core/bgp/doctorcode"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

const (
	// codeDoctorBGPReplayUnclaimed fires when claiming peer-up replay ownership
	// from bgp-adj-rib-in is refused or unanswered.
	codeDoctorBGPReplayUnclaimed = doctorcode.ReplayUnclaimed
	// codeDoctorBGPRRGrantMissing fires when a reflector peer's bus block lacks
	// a required send or receive grant for bgp-rr.
	codeDoctorBGPRRGrantMissing = "doctor-bgp-rr-grant-missing"
	// codeDoctorBGPValidationRelayFailed fires when a validation state change
	// cannot be relayed to a target peer.
	codeDoctorBGPValidationRelayFailed = doctorcode.ValidationRelayFailed

	exampleDoctorJSON     = "ze doctor '|' json"
	exampleShowErrors     = "ze show errors"
	exampleShowDiagPrefix = "ze show diagnostic "
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:  codeDoctorBGPReplayUnclaimed,
		Title: "BGP peer-up replay ownership was not claimed",
		Description: "The route reflector or route server could not claim replay ownership from `bgp-adj-rib-in`, so " +
			"peer-up routes may be announced twice when multiple replay owners run. Remedy: inspect plugin health with " +
			"`ze show doctor` and verify `bgp-adj-rib-in` is running and reachable.",
		Examples: []string{exampleDoctorJSON, exampleShowDiagPrefix + codeDoctorBGPReplayUnclaimed},
	},
	{
		Code:  codeDoctorBGPRRGrantMissing,
		Title: "Route reflector peer is missing required bus grants",
		Description: "A peer's bus block references a `bgp-rr` endpoint without granting the received-UPDATE feed or the " +
			"send permission required for reflection and replay, so routes from or to that peer are not reflected. Remedy: " +
			"add the missing `send` or `receive` permission for the reflector endpoint in the peer's or group's `bus` block.",
		Examples: []string{exampleDoctorJSON, exampleShowDiagPrefix + codeDoctorBGPRRGrantMissing},
	},
	{
		Code:  codeDoctorBGPValidationRelayFailed,
		Title: "BGP validation change could not be relayed to target peer",
		Description: "A route reflector or route server could not relay a validation state change to a destination peer, " +
			"leaving that peer with stale route eligibility or missing announcements. Remedy: inspect recent errors with " +
			"`ze show errors` and check the destination peer session.",
		Examples: []string{exampleDoctorJSON, exampleShowErrors, exampleShowDiagPrefix + codeDoctorBGPValidationRelayFailed},
	},
}

// doctorEventCodes declares the transient report-bus event codes this package raises.
var doctorEventCodes = []diagnostic.EventCode{
	{Code: codeDoctorBGPValidationRelayFailed},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: rr: doctor code registration refused: " + err.Error())
		}
	}
	for _, ev := range doctorEventCodes {
		if err := diagnostic.RegisterEventCode(ev); err != nil {
			panic("BUG: rr: doctor event code registration refused: " + err.Error())
		}
	}
}
