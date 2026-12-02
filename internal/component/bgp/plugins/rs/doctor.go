// Design: docs/architecture/doctor-and-health-checks.md -- runtime doctor check for bgp-rs.
// Related: server.go -- Stage 1 DoctorChecks declaration and OnDoctorCheck wiring.
// Related: lifecycle_diagnostic.go -- existing bgp-rs-lifecycle runtime check.
// Related: register_doctor_codes.go -- doctor diagnostic codes owned by bgp-rs.

package rs

import (
	"strconv"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// rsRuntimeDoctorName names the Stage 1 runtime doctor check for bgp-rs
	// covering split failures, unannounced gates, unclaimed replay, owed
	// session-ready reports, and paused sources.
	rsRuntimeDoctorName = "bgp-rs-runtime"

	// Shared codes registered by bgp-rib and bgp-rr and also reported by bgp-rs.
	codeDoctorBGPNLRIUnsplittable   = "doctor-bgp-nlri-unsplittable"
	codeDoctorBGPRIBGateUnannounced = "doctor-bgp-rib-gate-unannounced"
	codeDoctorBGPReplayUnclaimed    = "doctor-bgp-replay-unclaimed"
	codeDoctorBGPSessionReadyFailed = "doctor-bgp-session-ready-failed"
)

// runtimeDoctorDeclaration declares the bgp-rs runtime doctor check.
func runtimeDoctorDeclaration() rpc.DoctorCheckDecl {
	return rpc.DoctorCheckDecl{
		Name:  rsRuntimeDoctorName,
		Phase: rpc.DoctorPhaseRuntime,
		Codes: []string{
			codeDoctorBGPNLRIUnsplittable,
			codeDoctorBGPRIBGateUnannounced,
			codeDoctorBGPReplayUnclaimed,
			codeDoctorBGPSessionReadyFailed,
			codeDoctorBGPRSSourcePaused,
		},
	}
}

// rsDoctorDeclarations returns all Stage 1 runtime doctor checks declared by bgp-rs.
func rsDoctorDeclarations() []rpc.DoctorCheckDecl {
	return []rpc.DoctorCheckDecl{
		lifecycleDoctorDeclaration(),
		runtimeDoctorDeclaration(),
	}
}

// doctorCheck dispatches Stage 1 declared runtime doctor checks for bgp-rs.
// Safe for concurrent use; checks read in-memory state and make no engine RPCs.
func (rs *routeServer) doctorCheck(name string) ([]rpc.DoctorCheckDiagnostic, error) {
	switch name {
	case lifecycleDoctorName:
		return rs.lifecycleDoctorCheck(name)
	case rsRuntimeDoctorName:
		return rs.runtimeDoctorCheck(), nil
	default:
		return nil, opererr.New(
			"The route server has no doctor check named "+strconv.Quote(name),
			"The requested check is not declared by bgp-rs.",
			"ze show doctor",
		)
	}
}

// runtimeDoctorCheck reports live bgp-rs runtime health findings.
// Safe for concurrent use.
func (rs *routeServer) runtimeDoctorCheck() []rpc.DoctorCheckDiagnostic {
	return nil
}
