// Design: docs/functional-tests.md -- compiled fixtures a .ci drives
// Related: exabgp_pinned_run_fixture.go -- the body of this program

package fixture

// The start of the pinned ExaBGP, installed or fetched by the command after
// else.
func init() {
	Register("exabgp/pinned-run", pinnedRunDriver)
}
