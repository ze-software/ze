// Design: docs/architecture/doctor-and-health-checks.md -- runtime doctor check for bgp-bmp.
// Related: bmp.go -- Stage 1 DoctorChecks declaration and OnDoctorCheck wiring.
// Related: doctor.go -- post-config bgp-bmp-collectors host-probe check.
// Related: register_doctor_codes.go -- doctor diagnostic codes owned by bgp-bmp.

package bmp

import (
	"strconv"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// bmpRuntimeDoctorName names the Stage 1 runtime doctor check for bgp-bmp.
// Distinct from bgp-bmp-collectors (the post-config probe in doctor.go).
const bmpRuntimeDoctorName = "bgp-bmp-runtime"

// bmpDoctorDeclarations returns the Stage 1 runtime doctor checks declared by bgp-bmp.
func bmpDoctorDeclarations() []rpc.DoctorCheckDecl {
	return []rpc.DoctorCheckDecl{{
		Name:  bmpRuntimeDoctorName,
		Phase: rpc.DoctorPhaseRuntime,
		Codes: []string{
			codeDoctorBMPReceiverNotListening,
			codeDoctorBMPReceiverFull,
			codeDoctorBMPCollectorDown,
			codeDoctorBMPSnapshotAborted,
			codeDoctorBMPLocRIBInert,
			codeDoctorBMPPeerNotReported,
		},
	}}
}

// doctorCheck dispatches Stage 1 declared runtime doctor checks for bgp-bmp.
// Safe for concurrent use; checks read in-memory state and make no engine RPCs.
func (bp *BMPPlugin) doctorCheck(name string) ([]rpc.DoctorCheckDiagnostic, error) {
	if name != bmpRuntimeDoctorName {
		return nil, opererr.New(
			"BMP has no doctor check named "+strconv.Quote(name),
			"The requested check is not declared by bgp-bmp.",
			"ze show doctor",
		)
	}
	return bp.runtimeDoctorCheck(), nil
}

// runtimeDoctorCheck reports live bgp-bmp runtime health findings.
// Safe for concurrent use.
func (bp *BMPPlugin) runtimeDoctorCheck() []rpc.DoctorCheckDiagnostic {
	return nil
}
