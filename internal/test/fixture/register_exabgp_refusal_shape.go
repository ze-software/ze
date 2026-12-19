// Design: docs/functional-tests.md -- compiled fixtures a .ci drives
// Related: exabgp_refusal_shape_fixture.go -- the body of this program

package fixture

// The check of how ze refuses a command, in the form of each API version.
func init() {
	Register("exabgp/refusal-shape", refusalShapeDriver)
}
