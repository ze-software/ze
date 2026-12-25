// Design: docs/architecture/testing/interop.md -- an authenticated BFD session of a network instance against BIRD.
// Related: check_bfd_network_instance_auth.go -- the checker registered here.
package bgp

func init() {
	specialCheckers[bfdInstanceAuthScenario] = checkBFDNetworkInstanceAuth
	// ze.conf puts eth0 in a VRF, which the lab's kernel must support.
	scenarioKernelCapabilities[bfdInstanceAuthScenario] = []string{kernelCapIfaceVRF}
}
