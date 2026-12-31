// Design: docs/architecture/l2tp/README.md -- when the l2tp health row exists
// Related: health_applies.go -- healthApplies

package l2tp

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/plugin/runningconfig"
	"github.com/ze-software/ze/internal/core/health"
	"github.com/ze-software/ze/internal/core/metrics"
)

// healthTreeServer publishes the coordinator the daemon keeps its
// configuration in.
type healthTreeServer struct {
	registry.PluginServerAccessor
	coordinator *plugin.Coordinator
}

func (s healthTreeServer) ReactorAny() any                   { return s.coordinator }
func (healthTreeServer) SetMetricsRegistry(metrics.Registry) {}

// publishHealthTree makes tree the running configuration for one test.
func publishHealthTree(t *testing.T, tree map[string]any) *plugin.Coordinator {
	t.Helper()
	previous := registry.GetPluginServer()
	coordinator := plugin.NewCoordinator(tree)
	registry.SetPluginServer(healthTreeServer{coordinator: coordinator})
	runningconfig.ClearStartOmission()
	t.Cleanup(func() {
		registry.SetPluginServer(previous)
		runningconfig.ClearStartOmission()
	})
	return coordinator
}

// l2tpBlockTree holds an `l2tp` block with the given `enabled` value.
func l2tpBlockTree(enabled string) map[string]any {
	return map[string]any{SubsystemName: map[string]any{"enabled": enabled}}
}

// l2tpListenerTree holds a listener and no `l2tp` block.
func l2tpListenerTree() map[string]any {
	return map[string]any{"environment": map[string]any{"l2tp": map[string]any{
		"server": map[string]any{"main": map[string]any{"ip": "127.0.0.1"}},
	}}}
}

// l2tpRow answers the l2tp row of the report that `show health` and `/health`
// serve, or nil when the report has none.
func l2tpRow() *health.ComponentHealth {
	report := health.Check()
	for i := range report.Components {
		if report.Components[i].Name == SubsystemName {
			return &report.Components[i]
		}
	}
	return nil
}

func requireL2TPNotRunning(t *testing.T, why string) {
	t.Helper()
	row := l2tpRow()
	require.NotNil(t, row, why)
	require.Equal(t, health.StatusDegraded, row.Status, why)
	require.Equal(t, "subsystem not running", row.Reason, why)
}

// VALIDATES: a router with no L2TP configuration has no l2tp row, and one that
// configures L2TP reports it degraded while it does not run. The row follows an
// accepted reload in both directions.
// PREVENTS: a router with no L2TP reading degraded for ever, and a configured
// L2TP that never started losing its row.
// MUTATION: registering the check with health.Register turns the first and the
// last check red; gating it on LookupService() alone turns the others red.
// Dropping the pppoe test in l2tpConfigured turns the shared-block check red,
// and dropping either relay list turns its own check red.
func TestL2TPHealthRowFollowsTheConfiguration(t *testing.T) {
	require.Nil(t, LookupService(), "no L2TP may run in this test")
	coordinator := publishHealthTree(t, map[string]any{"system": map[string]any{"host": "edge"}})
	require.Nil(t, l2tpRow(), "nothing configures L2TP")

	coordinator.SetConfigTree(l2tpBlockTree("true"))
	requireL2TPNotRunning(t, "a reload added the l2tp block, and L2TP starts only with ze")

	coordinator.SetConfigTree(l2tpListenerTree())
	requireL2TPNotRunning(t, "a listener alone asks for L2TP")

	coordinator.SetConfigTree(l2tpBlockTree("false"))
	require.Nil(t, l2tpRow(), "the operator disabled L2TP")

	shared := map[string]any{"auth": map[string]any{}, "pool": map[string]any{}}
	coordinator.SetConfigTree(map[string]any{SubsystemName: shared})
	requireL2TPNotRunning(t, "an l2tp block with no pppoe block is a forgotten listener")

	pppoe := map[string]any{"enabled": "true"}
	coordinator.SetConfigTree(map[string]any{SubsystemName: shared, "pppoe": pppoe})
	require.Nil(t, l2tpRow(), "the l2tp block only holds what PPPoE shares")

	withListener := l2tpListenerTree()
	withListener[SubsystemName] = shared
	withListener["pppoe"] = pppoe
	coordinator.SetConfigTree(withListener)
	requireL2TPNotRunning(t, "a listener asks for L2TP beside PPPoE")

	for _, relay := range []string{"relay", "relay-realm"} {
		coordinator.SetConfigTree(map[string]any{
			SubsystemName: map[string]any{relay: map[string]any{"wholesale": map[string]any{"remote": "lns"}}},
			"pppoe":       pppoe,
		})
		requireL2TPNotRunning(t, relay+" sends PPPoE sessions over L2TP, which needs a listener")
	}

	coordinator.SetConfigTree(map[string]any{})
	require.Nil(t, l2tpRow(), "a reload removed L2TP")
}

// VALIDATES: an L2TP that the start left out of the running configuration keeps
// its degraded row, until a reload is accepted.
// PREVENTS: a refused l2tp block hiding the service that it took down.
// MUTATION: judging only the running configuration in runningconfig.Asks turns
// this red.
func TestL2TPHealthRowKeptWhenTheStartLeftItOut(t *testing.T) {
	require.Nil(t, LookupService(), "no L2TP may run in this test")
	publishHealthTree(t, map[string]any{})
	runningconfig.RecordStartOmission(l2tpBlockTree("true"))
	requireL2TPNotRunning(t, "the start left the l2tp block out")

	runningconfig.ClearStartOmission()
	require.Nil(t, l2tpRow(), "the accepted configuration holds no L2TP")
}

// VALIDATES: an L2TP that runs keeps its row after a reload takes it out of the
// configuration, because it serves until ze restarts.
// PREVENTS: a running service with no health row.
// MUTATION: dropping the LookupService check in healthApplies turns this red.
func TestL2TPHealthRowKeptWhileTheServiceRuns(t *testing.T) {
	useEnv(t, map[string]string{"ze.l2tp.skip-kernel-probe": "true"})
	withStubbedKernelWorker(t)
	publishHealthTree(t, map[string]any{})
	require.Nil(t, l2tpRow(), "nothing configures L2TP and none runs")

	startWithListener(t)
	require.NotNil(t, LookupService(), "the started subsystem must be published")
	require.NotNil(t, l2tpRow(), "L2TP runs, so it has a row")
}
