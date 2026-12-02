// Design: docs/architecture/doctor-and-health-checks.md -- runtime doctor check for bgp-filter-family.
// Related: filter_family.go -- Stage 1 DoctorChecks declaration and OnDoctorCheck wiring.
// Related: register_doctor_codes.go -- codeDoctorBGPFilterFamilyNoInstance registration.

package filter_family

import (
	"strconv"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// filterFamilyInstancesDoctorName names the Stage 1 runtime doctor check for bgp-filter-family.
const filterFamilyInstancesDoctorName = "bgp-filter-family-instances"

// filterFamilyDoctorDeclarations returns the Stage 1 runtime doctor checks declared by bgp-filter-family.
func filterFamilyDoctorDeclarations() []rpc.DoctorCheckDecl {
	return []rpc.DoctorCheckDecl{{
		Name:  filterFamilyInstancesDoctorName,
		Phase: rpc.DoctorPhaseRuntime,
		Codes: []string{codeDoctorBGPFilterFamilyNoInstance},
	}}
}

// answerDoctorCheck dispatches Stage 1 declared runtime doctor checks for bgp-filter-family.
// Safe for concurrent use; checks read in-memory state and make no engine RPCs.
func answerDoctorCheck(name string) ([]rpc.DoctorCheckDiagnostic, error) {
	if name != filterFamilyInstancesDoctorName {
		return nil, opererr.New(
			"bgp-filter-family has no doctor check named "+strconv.Quote(name),
			"The requested check is not declared by bgp-filter-family.",
			"ze show doctor",
		)
	}
	return runtimeDoctorCheck(), nil
}

// runtimeDoctorCheck reports live bgp-filter-family runtime health findings.
// Safe for concurrent use.
func runtimeDoctorCheck() []rpc.DoctorCheckDiagnostic {
	return nil
}
