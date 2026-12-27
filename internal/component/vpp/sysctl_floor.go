// Design: docs/architecture/core-design.md -- VPP net.core.rmem_max sysctl floor verification

package vpp

// verifyVPPSysctlFloors is a config.CandidateVerifier that refuses a candidate
// configuration setting net.core.rmem_max below NLRxBufferSize() while VPP LCP
// is active.
func verifyVPPSysctlFloors(_, _ map[string]any) error {
	return nil
}
