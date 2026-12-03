//go:build linux

// Design: docs/functional-tests.md -- causal namespace fixtures for BGP.
// Related: plugin_fixture_rfc2545_condition_flip_linux.go -- shared prefix flip driver and status observer.
package fixture

func init() {
	Register("plugin/rfc2545-condition-flip", rfc2545ConditionFlipDriver)
	Register("plugin/rfc2545-condition-flip-status", rfc2545ConditionFlipStatusDriver, StopsDaemon)
}
