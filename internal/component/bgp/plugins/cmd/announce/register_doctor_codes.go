// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/bgp/plugins/cmd/announce.

package announce

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	// codeDoctorBGPTimedWithdrawRefused fires when a timed announcement expires
	// and the BGP engine refuses its automatic withdrawal.
	codeDoctorBGPTimedWithdrawRefused = "doctor-bgp-timed-withdraw-refused"

	exampleDoctorJSON     = "ze doctor '|' json"
	exampleShowErrors     = "ze show errors"
	exampleShowDiagPrefix = "ze show diagnostic "
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:  codeDoctorBGPTimedWithdrawRefused,
		Title: "Timed BGP announcement withdrawal was refused",
		Description: "A timed BGP route announcement expired, and the automatic withdrawal request was refused, so the route " +
			"remains advertised on the peer without active timer tracking. Remedy: withdraw the route manually with the " +
			"withdraw command shown in the error report.",
		Examples: []string{exampleDoctorJSON, exampleShowErrors, exampleShowDiagPrefix + codeDoctorBGPTimedWithdrawRefused},
	},
}

// doctorEventCodes declares the transient report-bus event codes this package raises.
var doctorEventCodes = []diagnostic.EventCode{
	{Code: codeDoctorBGPTimedWithdrawRefused},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: bgp-announce: doctor code registration refused: " + err.Error())
		}
	}
	for _, ev := range doctorEventCodes {
		if err := diagnostic.RegisterEventCode(ev); err != nil {
			panic("BUG: bgp-announce: doctor event code registration refused: " + err.Error())
		}
	}
}
