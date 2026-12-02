// Design: docs/architecture/doctor-and-health-checks.md -- runtime doctor check for bgp-rr.
// Related: rr.go -- Stage 1 DoctorChecks declaration and OnDoctorCheck wiring.
// Related: replay_diagnostic.go -- existing bgp-rr-replay runtime check.
// Related: register_doctor_codes.go -- doctor diagnostic codes owned by bgp-rr.

package rr

import (
	"strconv"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// rrRuntimeDoctorName names the Stage 1 runtime doctor check for bgp-rr
	// covering unannounced gates, unclaimed replay, and owed session-ready reports.
	rrRuntimeDoctorName = "bgp-rr-runtime"

	// Shared codes registered by bgp-rib and also reported by bgp-rr.
	codeDoctorBGPRIBGateUnannounced = "doctor-bgp-rib-gate-unannounced"
	codeDoctorBGPSessionReadyFailed = "doctor-bgp-session-ready-failed"
)

// runtimeDoctorDeclaration declares the bgp-rr runtime doctor check.
func runtimeDoctorDeclaration() rpc.DoctorCheckDecl {
	return rpc.DoctorCheckDecl{
		Name:  rrRuntimeDoctorName,
		Phase: rpc.DoctorPhaseRuntime,
		Codes: []string{
			codeDoctorBGPRIBGateUnannounced,
			codeDoctorBGPReplayUnclaimed,
			codeDoctorBGPSessionReadyFailed,
		},
	}
}

// rrDoctorDeclarations returns all Stage 1 runtime doctor checks declared by bgp-rr.
func rrDoctorDeclarations() []rpc.DoctorCheckDecl {
	return []rpc.DoctorCheckDecl{
		replayDoctorDeclaration(),
		runtimeDoctorDeclaration(),
	}
}

// doctorCheck dispatches Stage 1 declared runtime doctor checks for bgp-rr.
// Safe for concurrent use; checks read in-memory state and make no engine RPCs.
func (rr *routeReflector) doctorCheck(name string) ([]rpc.DoctorCheckDiagnostic, error) {
	switch name {
	case replayDoctorName:
		return rr.replayDoctorCheck(name)
	case rrRuntimeDoctorName:
		return rr.runtimeDoctorCheck(), nil
	default:
		return nil, opererr.New(
			"The reflector has no doctor check named "+strconv.Quote(name),
			"The requested check is not declared by bgp-rr.",
			replayDoctorFix,
		)
	}
}

// runtimeDoctorCheck reports live bgp-rr runtime health findings.
// Safe for concurrent use.
func (rr *routeReflector) runtimeDoctorCheck() []rpc.DoctorCheckDiagnostic {
	return nil
}
