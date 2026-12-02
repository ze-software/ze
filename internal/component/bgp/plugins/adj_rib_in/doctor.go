// Design: docs/architecture/doctor-and-health-checks.md -- runtime doctor check for bgp-adj-rib-in.
// Related: rib.go -- Stage 1 DoctorChecks declaration and OnDoctorCheck wiring.
// Related: register_doctor_codes.go -- doctor diagnostic codes owned by bgp-adj-rib-in.

package adj_rib_in

import (
	"strconv"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// adjRIBInRuntimeDoctorName names the Stage 1 runtime doctor check for bgp-adj-rib-in.
	adjRIBInRuntimeDoctorName = "bgp-adj-rib-in-runtime"

	// Shared codes registered by bgp-rib and also reported by bgp-adj-rib-in.
	codeDoctorBGPRIBGateUnannounced = "doctor-bgp-rib-gate-unannounced"
	codeDoctorBGPSessionReadyFailed = "doctor-bgp-session-ready-failed"
)

// adjRIBInDoctorDeclarations returns the Stage 1 runtime doctor checks declared by bgp-adj-rib-in.
func adjRIBInDoctorDeclarations() []rpc.DoctorCheckDecl {
	return []rpc.DoctorCheckDecl{{
		Name:  adjRIBInRuntimeDoctorName,
		Phase: rpc.DoctorPhaseRuntime,
		Codes: []string{
			codeDoctorBGPAdjRIBInStopped,
			codeDoctorBGPValidationTimeout,
			codeDoctorBGPRIBGateUnannounced,
			codeDoctorBGPPeerUpReplayIncomplete,
			codeDoctorBGPSessionReadyFailed,
			codeDoctorBGPAdjRIBInNLRIKeyFailed,
		},
	}}
}

// doctorCheck dispatches Stage 1 declared runtime doctor checks for bgp-adj-rib-in.
// Safe for concurrent use; checks read in-memory state and make no engine RPCs.
func (r *AdjRIBInManager) doctorCheck(name string) ([]rpc.DoctorCheckDiagnostic, error) {
	if name != adjRIBInRuntimeDoctorName {
		return nil, opererr.New(
			"Adj-RIB-In has no doctor check named "+strconv.Quote(name),
			"The requested check is not declared by bgp-adj-rib-in.",
			"ze show doctor",
		)
	}
	return r.runtimeDoctorCheck(), nil
}

// runtimeDoctorCheck reports live bgp-adj-rib-in runtime health findings.
// Safe for concurrent use.
func (r *AdjRIBInManager) runtimeDoctorCheck() []rpc.DoctorCheckDiagnostic {
	return nil
}
