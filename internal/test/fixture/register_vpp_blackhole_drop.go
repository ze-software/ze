// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- VPP FIB blackhole drop functional fixture registration
// Related: vpp_blackhole_drop_fixture.go -- driver for vpp/vpp-blackhole-drop (AC-11)
// Related: misc_fixture_vpp.go -- shared VPP stub, peer, and ze launcher helpers

package fixture

func init() {
	Register("vpp/vpp-blackhole-drop", vppBlackholeDropDriver)
}
