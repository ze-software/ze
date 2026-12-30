// Design: docs/guide/graceful-restart.md -- Ze waits for its neighbors after a restart
// Related: plugin_fixture_gr_restart_defers.go -- the drivers this file registers

package fixture

func init() {
	Register("plugin/gr-restart-defers-by-default", grRestartDefers)
	Register(grDeferNextHops, grRestartNextHops)
}
