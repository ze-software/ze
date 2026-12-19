// Design: docs/functional-tests.md -- compiled fixtures a .ci drives
// Related: exabgp_ls_vpn_reader_fixture.go -- the body of this program

package fixture

// The helper a real ExaBGP runs: it reads what ExaBGP decoded from Ze.
func init() {
	Register("exabgp/ls-vpn-reader", lsVPNReaderDriver)
}
