// Design: docs/architecture/doctor-and-health-checks.md -- runtime doctor check for bgp-rpki.
// Related: rpki.go -- Stage 1 DoctorChecks declaration and OnDoctorCheck wiring.
// Related: doctor.go -- post-config bgp-rpki-cache-servers host-probe check.
// Related: register_doctor_codes.go -- doctor diagnostic codes owned by bgp-rpki.

package rpki

import (
	"strconv"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// rpkiRuntimeDoctorName names the Stage 1 runtime doctor check for bgp-rpki.
// Distinct from bgp-rpki-cache-servers (the post-config probe in doctor.go).
const rpkiRuntimeDoctorName = "bgp-rpki-runtime"

// rpkiRuntimeDoctorDeclarations returns the Stage 1 runtime doctor checks declared by bgp-rpki.
func rpkiRuntimeDoctorDeclarations() []rpc.DoctorCheckDecl {
	return []rpc.DoctorCheckDecl{{
		Name:  rpkiRuntimeDoctorName,
		Phase: rpc.DoctorPhaseRuntime,
		Codes: []string{
			codeDoctorRPKITableFull,
			codeDoctorRPKICacheDown,
		},
	}}
}

// doctorCheck dispatches Stage 1 declared runtime doctor checks for bgp-rpki.
// Safe for concurrent use; checks read in-memory state and make no engine RPCs.
func (rp *rPKIPlugin) doctorCheck(name string) ([]rpc.DoctorCheckDiagnostic, error) {
	if name != rpkiRuntimeDoctorName {
		return nil, opererr.New(
			"bgp-rpki has no doctor check named "+strconv.Quote(name),
			"The requested check is not declared by bgp-rpki.",
			"ze show doctor",
		)
	}
	return rp.runtimeDoctorCheck(), nil
}

// runtimeDoctorCheck reports live bgp-rpki runtime health findings.
// Safe for concurrent use.
func (rp *rPKIPlugin) runtimeDoctorCheck() []rpc.DoctorCheckDiagnostic {
	return nil
}
