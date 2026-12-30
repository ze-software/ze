// Design: docs/guide/graceful-restart.md -- forwarding-state-always
// Related: plugin_fixture_gr_forwarding_always.go -- the scenario this file registers

package fixture

func init() {
	Register("plugin/gr-forwarding-always", grForwardingAlways)
}
