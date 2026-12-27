// Design: docs/architecture/mpls/mpls-kernel.md -- registration for L3VPN MPLS dataplane fixtures
// Related: l3vpn_dataplane_fixture.go -- shared L3VPN route and MPLS entry helpers
// Related: l3vpn_dataplane_fixture_linux.go -- Linux kernel netlink checks and VRF OpPop fixture
// Related: vpp_l3vpn_dataplane_fixture.go -- VPP stub L3VPN dataplane fixture

package fixture

func init() {
	Register(l3vpnKernelDriverName, l3vpnKernelDriver)
	Register(l3vpnCheckForwardingName, l3vpnCheckForwardingDriver)
	Register(vppL3VPNDriverName, vppL3VPNDataplaneDriver)
	Register(vppL3VPNProducerName, vppL3VPNDataplaneProducer)
}
