// Design: docs/functional-tests.md -- compiled fixtures a .ci drives
// Related: exabgp_check_migrated_fixture.go -- the body of this check

package fixture

// The check of what `ze exabgp migrate` wrote, read from the file a step kept.
func init() {
	Register("exabgp/check-migrated", exabgpCheckMigratedDriver)
}
