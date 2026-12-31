// Design: docs/architecture/ike/ipsec-10-cli-diag.md -- when the ipsec health row exists
// Related: health.go -- ipsecHealthApplies, checkIPsecHealth

package engine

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

// publishHealthTree makes tree the running configuration, with no IKE engine.
func publishHealthTree(t *testing.T, tree map[string]any) *plugin.Coordinator {
	t.Helper()
	previous := registry.GetPluginServer()
	table := activeTablePtr.Load()
	coordinator := plugin.NewCoordinator(tree)
	registry.SetPluginServer(healthTreeServer{coordinator: coordinator})
	runningconfig.ClearStartOmission()
	activeTablePtr.Store(nil)
	t.Cleanup(func() {
		registry.SetPluginServer(previous)
		runningconfig.ClearStartOmission()
		activeTablePtr.Store(table)
	})
	return coordinator
}

func ipsecHealthTree() map[string]any {
	return map[string]any{configRootVPN: map[string]any{"ipsec": map[string]any{"interface": "eth0"}}}
}

// ipsecRow answers the ipsec row of the report that `show health` and
// `/health` serve, or nil when the report has none.
func ipsecRow() *health.ComponentHealth {
	report := health.Check()
	for i := range report.Components {
		if report.Components[i].Name == "ipsec" {
			return &report.Components[i]
		}
	}
	return nil
}

func requireIPsecDown(t *testing.T, why string) {
	t.Helper()
	row := ipsecRow()
	require.NotNil(t, row, why)
	require.Equal(t, health.StatusDown, row.Status, why)
	require.Equal(t, "ike engine not running", row.Reason, why)
}

// VALIDATES: a router with no IPsec configuration has no ipsec row, and one
// that configures IPsec reports it down while the engine does not run. The row
// follows an accepted reload in both directions.
// PREVENTS: a router with no IPsec answering 503 on /health, and a configured
// engine that stopped or never started losing its row.
// MUTATION: registering the check with health.Register turns the first and the
// last check red; gating it on ActiveTable() != nil turns the others red.
func TestIPsecHealthRowFollowsTheConfiguration(t *testing.T) {
	coordinator := publishHealthTree(t, map[string]any{"system": map[string]any{"host": "edge"}})
	require.Nil(t, ipsecRow(), "nothing configures IPsec")

	coordinator.SetConfigTree(ipsecHealthTree())
	requireIPsecDown(t, "a reload added IPsec and no engine runs")

	coordinator.SetConfigTree(map[string]any{})
	require.Nil(t, ipsecRow(), "a reload removed IPsec")
}

// VALIDATES: a router that starts with IPsec configured and no engine is down.
// PREVENTS: a failed start reading as a router without IPsec.
// MUTATION: gating the row on ActiveTable() != nil turns this red.
func TestIPsecHealthRowReportsAFailedStart(t *testing.T) {
	publishHealthTree(t, ipsecHealthTree())
	requireIPsecDown(t, "IPsec is configured and its engine never started")
}

// VALIDATES: IPsec that the start left out of the running configuration keeps
// its down row, until a reload is accepted.
// PREVENTS: the omission hiding the service that it took down.
// MUTATION: judging only the running configuration in runningconfig.Asks turns
// this red.
func TestIPsecHealthRowKeptWhenTheStartLeftItOut(t *testing.T) {
	publishHealthTree(t, map[string]any{})
	runningconfig.RecordStartOmission(ipsecHealthTree())
	requireIPsecDown(t, "the start left IPsec out")

	runningconfig.ClearStartOmission()
	require.Nil(t, ipsecRow(), "the accepted configuration holds no IPsec")
}
