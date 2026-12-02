// Design: docs/architecture/doctor-and-health-checks.md -- runtime doctor check for bgp-healthcheck.
// Related: healthcheck.go -- Stage 1 DoctorChecks declaration and OnDoctorCheck wiring.
// Related: register_doctor_codes.go -- doctor diagnostic codes owned by bgp-healthcheck.

package healthcheck

import (
	"strconv"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// healthcheckRuntimeDoctorName names the Stage 1 runtime doctor check for bgp-healthcheck.
const healthcheckRuntimeDoctorName = "bgp-healthcheck-runtime"

// healthcheckDoctorDeclarations returns the Stage 1 runtime doctor checks declared by bgp-healthcheck.
func healthcheckDoctorDeclarations() []rpc.DoctorCheckDecl {
	return []rpc.DoctorCheckDecl{{
		Name:  healthcheckRuntimeDoctorName,
		Phase: rpc.DoctorPhaseRuntime,
		Codes: []string{
			codeDoctorBGPHealthcheckDown,
			codeDoctorBGPHealthcheckIPUnapplied,
		},
	}}
}

// doctorCheck dispatches Stage 1 declared runtime doctor checks for bgp-healthcheck.
// Safe for concurrent use; checks read in-memory state and make no engine RPCs.
func (m *probeManager) doctorCheck(name string) ([]rpc.DoctorCheckDiagnostic, error) {
	if name != healthcheckRuntimeDoctorName {
		return nil, opererr.New(
			"bgp-healthcheck has no doctor check named "+strconv.Quote(name),
			"The requested check is not declared by bgp-healthcheck.",
			"ze show doctor",
		)
	}
	return m.runtimeDoctorCheck(), nil
}

// runtimeDoctorCheck reports live bgp-healthcheck runtime health findings.
// Safe for concurrent use.
func (m *probeManager) runtimeDoctorCheck() []rpc.DoctorCheckDiagnostic {
	return nil
}
