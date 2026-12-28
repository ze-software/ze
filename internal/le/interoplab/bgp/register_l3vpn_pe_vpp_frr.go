// Design: docs/architecture/testing/interop.md -- dual-VRF IPv4/IPv6 L3VPN PE on VPP v26.06 against FRR 10.7.1.
// Related: prepare_l3vpn_pe_vpp_frr.go -- VPP deployment container setup, af_packet VLAN link, and FRR VRFs.
// Related: check_l3vpn_pe_vpp_frr.go -- LDP, VPNv4/VPNv6, VPP DEAG OpPop, VPP VRF MPLS push, and end-to-end ping.
package bgp

import "github.com/ze-software/ze/internal/le/interoplab"

const (
	l3vpnVPPBackboneLinkName = "l3vpn-vpp"
	l3vpnVPPBackboneVLAN     = 103
)

func init() {
	registerRootedPeerPreparation(l3vpnPEVPPFRRScenario, prepareL3VPNPEVPPFRRPeers)
	// Pure layer-2 VLAN segment (eth1) connects VPP af_packet (host-eth1) to
	// FRR and keeps Docker's eth0 bridge untouched.
	linkDeclarations[l3vpnPEVPPFRRScenario] = []interoplab.Link{
		{Name: l3vpnVPPBackboneLinkName, VLAN: l3vpnVPPBackboneVLAN, Members: []string{"ze", peerFRR}},
	}
	// FRR runs Linux VRFs (`CONFIG_NET_VRF`) and AF_MPLS (`mpls`) on the host kernel.
	scenarioKernelCapabilities[l3vpnPEVPPFRRScenario] = []string{kernelCapIfaceVRF, kernelCapMPLS}
}
