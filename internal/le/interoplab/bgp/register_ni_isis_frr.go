// Design: docs/architecture/testing/interop.md -- dual-stack L1/L2 IS-IS inside a Linux VRF against FRR.
// Related: prepare_ni_isis_frr.go -- FRR VRF and passive dummy preparation.
// Related: check_ni_isis_frr.go -- adjacency, LSP, and kernel table 1001 assertions.
package bgp

func init() {
	specialCheckers[niISISFRRScenario] = checkNIISISFRR
	registerPeerPreparation(niISISFRRScenario, prepareNIISISFRRPeers)
	// Both Ze and FRR put eth0 in Linux VRF `red` (table 1001), which requires
	// kernel VRF support (`CONFIG_NET_VRF`).
	scenarioKernelCapabilities[niISISFRRScenario] = []string{kernelCapIfaceVRF}
}
