// Design: docs/functional-tests.md -- the show rib checks, a receive store that announces its gate and stops
// Related: validation_gate_store_fixture.go -- the body of this plugin

package fixture

func init() {
	Register("plugin/validation-gate-store", validationGateStore)
}
