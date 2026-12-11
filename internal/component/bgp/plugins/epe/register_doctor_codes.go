// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/bgp/plugins/epe.

package epe

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	// codeDoctorBGPEPEReplayFailed fires when bgp-epe fails to replay its
	// topology snapshot to subscribers.
	codeDoctorBGPEPEReplayFailed = "doctor-bgp-epe-replay-failed"

	exampleDoctorJSON     = "ze doctor '|' json"
	exampleShowErrors     = "ze show errors"
	exampleShowDiagPrefix = "ze show diagnostic "
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:  codeDoctorBGPEPEReplayFailed,
		Title: "BGP EPE snapshot replay failed",
		Description: "The `bgp-epe` plugin failed to replay its Egress Peer Engineering topology snapshot, so consumers such " +
			"as `bgp-ls-export` may lack current PeerNode SID entries. Remedy: inspect recent errors with `ze show errors` and " +
			"verify `bgp-epe` and `bgp-ls-export` health with `ze show doctor`.",
		Examples: []string{exampleDoctorJSON, exampleShowErrors, exampleShowDiagPrefix + codeDoctorBGPEPEReplayFailed},
	},
}

// doctorEventCodes declares the transient report-bus event codes this package raises.
var doctorEventCodes = []diagnostic.EventCode{
	{Code: codeDoctorBGPEPEReplayFailed},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: bgp-epe: doctor code registration refused: " + err.Error())
		}
	}
	for _, ev := range doctorEventCodes {
		if err := diagnostic.RegisterEventCode(ev); err != nil {
			panic("BUG: bgp-epe: doctor event code registration refused: " + err.Error())
		}
	}
}
