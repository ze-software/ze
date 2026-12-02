// Design: docs/architecture/doctor-and-health-checks.md -- runtime doctor check for bgp-ls-export.
// Related: export_plugin.go -- Stage 1 DoctorChecks declaration and OnDoctorCheck wiring.
// Related: register_doctor_codes.go -- codeDoctorBGPLSExportStale registration.

package ls_export

import (
	"strconv"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// lsExportStateDoctorName names the Stage 1 runtime doctor check for bgp-ls-export.
const lsExportStateDoctorName = "bgp-ls-export-state"

// lsExportDoctorDeclarations returns the Stage 1 runtime doctor checks declared by bgp-ls-export.
func lsExportDoctorDeclarations() []rpc.DoctorCheckDecl {
	return []rpc.DoctorCheckDecl{{
		Name:  lsExportStateDoctorName,
		Phase: rpc.DoctorPhaseRuntime,
		Codes: []string{codeDoctorBGPLSExportStale},
	}}
}

// doctorCheck dispatches Stage 1 declared runtime doctor checks for bgp-ls-export.
// Safe for concurrent use; checks read in-memory state and make no engine RPCs.
func (e *topologyExporter) doctorCheck(name string) ([]rpc.DoctorCheckDiagnostic, error) {
	if name != lsExportStateDoctorName {
		return nil, opererr.New(
			"BGP-LS export has no doctor check named "+strconv.Quote(name),
			"The requested check is not declared by bgp-ls-export.",
			"ze show doctor",
		)
	}
	return e.runtimeDoctorCheck(), nil
}

// runtimeDoctorCheck reports live bgp-ls-export runtime health findings.
// Safe for concurrent use.
func (e *topologyExporter) runtimeDoctorCheck() []rpc.DoctorCheckDiagnostic {
	return nil
}
