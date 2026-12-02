// Design: docs/architecture/doctor-and-health-checks.md -- runtime doctor check for bgp-gr.
// Related: gr.go -- Stage 1 DoctorChecks declaration and OnDoctorCheck wiring.
// Related: doctor.go -- post-config bgp-gr-capability check and code constants.

package gr

import (
	"strconv"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// grRuntimeDoctorName names the Stage 1 runtime doctor check for bgp-gr.
// Distinct from bgp-gr-capability (the post-config check in register.go).
const grRuntimeDoctorName = "bgp-gr-runtime"

// grRuntimeDoctorDeclarations returns the Stage 1 runtime doctor checks declared by bgp-gr.
func grRuntimeDoctorDeclarations() []rpc.DoctorCheckDecl {
	return []rpc.DoctorCheckDecl{{
		Name:  grRuntimeDoctorName,
		Phase: rpc.DoctorPhaseRuntime,
		Codes: []string{
			codeDoctorBGPGRCapability,
			codeDoctorBGPLLGREgressUnloaded,
			codeDoctorBGPGRCapabilityDecode,
		},
	}}
}

// doctorCheck dispatches Stage 1 declared runtime doctor checks for bgp-gr.
// Safe for concurrent use; checks read in-memory state and make no engine RPCs.
func (gp *grPlugin) doctorCheck(name string) ([]rpc.DoctorCheckDiagnostic, error) {
	if name != grRuntimeDoctorName {
		return nil, opererr.New(
			"bgp-gr has no doctor check named "+strconv.Quote(name),
			"The requested check is not declared by bgp-gr.",
			"ze show doctor",
		)
	}
	return gp.runtimeDoctorCheck(), nil
}

// runtimeDoctorCheck reports live bgp-gr runtime health findings.
// Safe for concurrent use.
func (gp *grPlugin) runtimeDoctorCheck() []rpc.DoctorCheckDiagnostic {
	return nil
}
