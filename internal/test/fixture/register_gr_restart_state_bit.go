// Design: docs/guide/graceful-restart.md -- the OPEN of a Ze that restarted
// Related: plugin_fixture_gr_restart_state_bit.go -- the scenarios this file registers

package fixture

func init() {
	Register("plugin/gr-restart-state-bit", grRestartStateBit)
}
