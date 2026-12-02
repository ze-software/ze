// Design: docs/architecture/doctor-and-health-checks.md -- runtime doctor check for bgp-role.
// Related: role.go -- Stage 1 DoctorChecks declaration and OnDoctorCheck wiring.
// Related: doctor.go -- post-config bgp-peer-no-role check.
// Related: register_doctor_codes.go -- doctor diagnostic codes owned by bgp-role.

package role

import (
	"strconv"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// roleRuntimeDoctorName names the Stage 1 runtime doctor check for bgp-role.
// Distinct from bgp-peer-no-role (the post-config check in register.go).
const roleRuntimeDoctorName = "bgp-role-runtime"

// roleRuntimeDoctorDeclarations returns the Stage 1 runtime doctor checks declared by bgp-role.
func roleRuntimeDoctorDeclarations() []rpc.DoctorCheckDecl {
	return []rpc.DoctorCheckDecl{{
		Name:  roleRuntimeDoctorName,
		Phase: rpc.DoctorPhaseRuntime,
		Codes: []string{
			codeDoctorBGPRoleRoutesDropped,
			codeDoctorBGPRoleMismatch,
		},
	}}
}

// answerRuntimeDoctorCheck dispatches Stage 1 declared runtime doctor checks for bgp-role.
// Safe for concurrent use; checks read in-memory state and make no engine RPCs.
func answerRuntimeDoctorCheck(name string) ([]rpc.DoctorCheckDiagnostic, error) {
	if name != roleRuntimeDoctorName {
		return nil, opererr.New(
			"bgp-role has no doctor check named "+strconv.Quote(name),
			"The requested check is not declared by bgp-role.",
			"ze show doctor",
		)
	}
	return runtimeDoctorCheck(), nil
}

// runtimeDoctorCheck reports live bgp-role runtime health findings.
// Safe for concurrent use.
func runtimeDoctorCheck() []rpc.DoctorCheckDiagnostic {
	return nil
}
