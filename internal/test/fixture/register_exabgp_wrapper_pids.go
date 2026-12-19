// Design: docs/functional-tests.md -- compiled fixtures a .ci drives
// Related: exabgp_wrapper_pids_fixture.go -- the body of this program

package fixture

// The check that a wrapper was started again, or was not.
func init() {
	Register("exabgp/wrapper-pids", wrapperPIDsDriver)
}
