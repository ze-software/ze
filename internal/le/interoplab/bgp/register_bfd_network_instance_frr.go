// Design: docs/architecture/testing/interop.md -- static next-hop BFD in a named network instance against FRR.
// Related: check_bfd_network_instance_frr.go -- the checker registered here.
package bgp

func init() {
	specialCheckers[bfdInstanceFRRScenario] = checkBFDNetworkInstanceFRR
	// ze.conf puts eth0 in a VRF, which the lab's kernel must support.
	scenarioKernelCapabilities[bfdInstanceFRRScenario] = []string{kernelCapIfaceVRF}
}
