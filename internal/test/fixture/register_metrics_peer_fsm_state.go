// Design: docs/plugin-development/metrics.md -- BGP FSM gauge exposition.
// Related: plugin_fixture_metrics_peer_fsm_state.go -- live scrape observer.

package fixture

func init() {
	Register("plugin/metrics-peer-fsm-state", metricsPeerFSMStateDriver, StopsDaemon)
}
