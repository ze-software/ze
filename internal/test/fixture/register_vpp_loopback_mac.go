// Design: docs/research/vpp-deployment-reference.md -- VPP loopback MAC derivation, override, and restore functional fixture registration.
// Related: vpp_loopback_mac_fixture.go -- driver verifying deterministic derived MAC, explicit override, and SIGHUP restore.

package fixture

func init() {
	Register(vppLoopbackMACDriverName, vppLoopbackMACDriver)
}
