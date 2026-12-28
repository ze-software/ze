// Design: docs/architecture/testing/interop.md -- dual-VRF IPv4/IPv6 L3VPN PE on Linux kernel against FRR 10.7.1.
// Related: prepare_l3vpn_pe_frr.go -- FRR VRF/dummy setup and MPLS sysctls.
// Related: check_l3vpn_pe_frr.go -- LDP, VPNv4/VPNv6, MPLS OpPop, VRF isolation, and end-to-end ping assertions.
package bgp

// kernelCapMPLS names the kernel capability required when Linux AF_MPLS
// forwarding is exercised by a scenario's router containers.
const kernelCapMPLS = "mpls"

func init() {
	registerRootedPeerPreparation(l3vpnPEFRRScenario, prepareL3VPNPEFRRPeers)
	// Both Ze (kernel PE) and FRR attach interfaces to Linux VRFs
	// (`CONFIG_NET_VRF`) and forward packets via Linux AF_MPLS (`mpls`).
	scenarioKernelCapabilities[l3vpnPEFRRScenario] = []string{kernelCapIfaceVRF, kernelCapMPLS}
}
