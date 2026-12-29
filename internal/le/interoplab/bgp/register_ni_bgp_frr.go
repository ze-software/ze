// Design: docs/architecture/testing/interop.md -- dual-VRF BGP (MD5, BFD, GR, overlapping IPs/prefixes) against FRR.
// Related: prepare_ni_bgp_frr.go -- FRR VRF/dummy setup and Ze writable GR storage.
// Related: check_ni_bgp.go -- BGP, TCP-MD5, BFD, kernel table, and ZGR3 restart assertions.
package bgp

import "github.com/ze-software/ze/internal/le/interoplab"

func init() {
	specialCheckers[niBGPFRRScenario] = checkNIBGPFRR
	registerPeerPreparation(niBGPFRRScenario, prepareNIBGPFRRPeers)
	// Pure layer-2 VLAN segments (eth1 for VRF red, eth2 for VRF blue) so both
	// Ze and FRR assign identical overlapping 192.0.2.0/24 addresses inside
	// their own Linux VRFs without colliding in the container's default table.
	linkDeclarations[niBGPFRRScenario] = []interoplab.Link{
		{Name: niBGPRedLinkName, VLAN: niBGPRedVLAN, Members: []string{"ze", peerFRR}},
		{Name: niBGPBlueLinkName, VLAN: niBGPBlueVLAN, Members: []string{"ze", peerFRR}},
	}
	// Both Ze and FRR attach interfaces to Linux VRFs (`CONFIG_NET_VRF`).
	scenarioKernelCapabilities[niBGPFRRScenario] = []string{kernelCapIfaceVRF}
}
