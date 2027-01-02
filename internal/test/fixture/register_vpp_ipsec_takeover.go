// Design: docs/functional-tests.md -- registers the fixture of the VPP IPsec takeover.

package fixture

func init() {
	Register("vpp/vpp-ipsec-takeover", vppIPsecTakeoverDriver)
	Register("vpp/vpp-ipsec-takeover-unwanted", vppIPsecUnwantedDriver)
	Register("vpp/vpp-ipsec-restart-keeps-the-rules", vppIPsecRestartDriver)
}
