// Design: docs/architecture/plugin/rib-storage-design.md -- registration for L3VPN PE control-plane functional fixtures
// Design: docs/architecture/mpls/mpls-kernel.md -- kernel and VPP L3VPN PE end-to-end verification
// Related: l3vpn_pe_fixture.go -- shared BGP backbone speaker, CLI JSON assertions, and check driver
// Related: l3vpn_pe_fixture_linux.go -- Linux kernel netlink VRF table and AF_MPLS OpPop verifier
// Related: vpp_l3vpn_pe_fixture.go -- VPP stub L3VPN PE fixture

package fixture

func init() {
	Register(l3vpnPEPeerDriverName, l3vpnPEPeerDriver)
	Register(l3vpnPECheckDriverName, l3vpnPECheckDriver)
	Register(vppL3VPNPEDriverName, vppL3VPNPEDriver)
	Register(l3vpnVRFPingDriverName, l3vpnVRFPingDriver)
}
