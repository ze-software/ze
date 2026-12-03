// Design: docs/architecture/behavior/peer-lifecycle.md -- peer status and retry.
// Related: plugin_fixture_peer_state_connect_refused.go -- live refused-dial observer.

package fixture

func init() {
	Register("plugin/peer-state-connect-refused", peerStateConnectRefusedDriver, StopsDaemon)
}
