// Design: docs/functional-tests.md -- compiled fixtures a .ci drives
// Related: exabgp_standalone_driver_fixture.go -- the body of this program

package fixture

// The daemon side of a wrapper that runs with no hub, on its standard streams.
func init() {
	Register("exabgp/standalone-driver", standaloneDriver)
}
