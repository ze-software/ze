// Design: docs/functional-tests.md -- process orchestration, a signal sent to one plugin's process
// Related: signal_plugin_fixture.go -- the body of this step

package fixture

// The step that ends, stops or continues one forked plugin, by the pid the
// daemon reports for it.
func init() {
	Register("daemon/signal-plugin", signalPlugin)
}
