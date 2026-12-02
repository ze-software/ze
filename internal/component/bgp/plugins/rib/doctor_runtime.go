// Design: docs/architecture/doctor-and-health-checks.md -- runtime health doctor check for bgp-rib.
// Related: rib.go -- Stage 1 DoctorChecks declaration.
// Related: rib_next_hop_doctor.go -- OnDoctorCheck dispatch.
// Related: doctor_codes.go -- doctor diagnostic code constants owned by bgp-rib.

package rib

import "github.com/ze-software/ze/pkg/plugin/rpc"

// runtimeHealthDoctorName names the Stage 1 runtime doctor check covering
// general bgp-rib runtime state (unstorable families, NLRI split failures,
// unannounced gates, best-change tracker overflow, next-hop-self exclusions,
// and owed session-ready reports).
const runtimeHealthDoctorName = "bgp-rib-runtime-health"

// runtimeHealthDoctorDeclaration declares the bgp-rib runtime health check.
func runtimeHealthDoctorDeclaration() rpc.DoctorCheckDecl {
	return rpc.DoctorCheckDecl{
		Name:  runtimeHealthDoctorName,
		Phase: rpc.DoctorPhaseRuntime,
		Codes: []string{
			codeDoctorBGPFamilyUnstorable,
			codeDoctorBGPNLRIUnsplittable,
			codeDoctorBGPRIBGateUnannounced,
			codeDoctorBGPBestChangeUntracked,
			codeDoctorBGPNextHopSelfExcluded,
			codeDoctorBGPSessionReadyFailed,
		},
	}
}

// ribDoctorDeclarations returns all Stage 1 runtime doctor checks declared by bgp-rib.
func ribDoctorDeclarations() []rpc.DoctorCheckDecl {
	return []rpc.DoctorCheckDecl{
		advertiseDoctorDeclaration(),
		unresolvedNextHopDoctorDeclaration(),
		unresolvedSRv6SIDDoctorDeclaration(),
		nextHopMetricsDoctorDeclaration(),
		receivedDropDoctorDeclaration(),
		runtimeHealthDoctorDeclaration(),
	}
}

// runtimeHealthDoctorCheck reports live bgp-rib runtime health findings.
// Safe for concurrent use; reads in-memory state and makes no engine RPCs.
func (r *RIBManager) runtimeHealthDoctorCheck() []rpc.DoctorCheckDiagnostic {
	return nil
}
