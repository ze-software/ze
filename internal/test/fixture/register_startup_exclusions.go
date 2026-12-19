// Design: docs/functional-tests.md -- what a daemon serves beside the config blocks it left out at start
// Related: startup_exclusions_fixture.go -- the body of this driver

package fixture

func init() {
	Register("parse/startup-exclusions", startupExclusions)
}
