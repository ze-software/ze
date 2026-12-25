// Design: docs/architecture/testing/interop.md -- dual-stack OSPFv2 and OSPFv3 inside a Linux VRF against FRR.
// Related: prepare_ni_ospf_frr.go -- FRR VRF and passive dummy preparation.
// Related: check_ni_ospf_frr.go -- adjacency, LSDB, and kernel table 1001 assertions.
package bgp

func init() {
	specialCheckers[niOSPFFRRScenario] = checkNIOSPFFRR
	registerPeerPreparation(niOSPFFRRScenario, prepareNIOSPFFRRPeers)
	// Both Ze and FRR put eth0 in Linux VRF `red` (table 1001), which requires
	// kernel VRF support (`CONFIG_NET_VRF`).
	scenarioKernelCapabilities[niOSPFFRRScenario] = []string{kernelCapIfaceVRF}
}
