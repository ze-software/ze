// Design: docs/architecture/api/process-protocol.md -- once-per-tier DeliveryGraph compilation.
// Related: startup.go -- tierGraphSync and finishStage1TierBarrier.
package server

import (
	"context"
	"net"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func installStage1ValidateCounter(t *testing.T, target *Server) *atomic.Int64 {
	t.Helper()
	var count atomic.Int64
	fn := func(s *Server) {
		if s == target {
			count.Add(1)
		}
	}
	prev := stage1DisseminationValidateHook.Swap(&fn)
	t.Cleanup(func() {
		stage1DisseminationValidateHook.Store(prev)
	})
	return &count
}

func registerTierGraphTestPlugin(
	t *testing.T,
	name string,
	regDecl *sdk.Registration,
	onConfigure func(string, *rpc.BusParticipantFilter),
) plugin.PluginConfig {
	t.Helper()
	require.NoError(t, registry.Register(registry.Registration{
		Name:          name,
		Description:   "tier delivery graph rebuild test plugin",
		Sends:         regDecl.Sends,
		Receives:      regDecl.Receives,
		Dissemination: regDecl.Dissemination,
		CLIHandler:    func([]string) int { return 0 },
		RunEngine: func(conn net.Conn) int {
			p := sdk.NewWithConn(name, conn)
			defer p.Close() //nolint:errcheck // best-effort test cleanup
			p.OnConfigure(func([]sdk.ConfigSection) error {
				if onConfigure != nil {
					onConfigure(name, p.ParticipantFilter())
				}
				return nil
			})
			if err := p.Run(context.Background(), regDecl); err != nil {
				return 1
			}
			return 0
		},
	}))
	return plugin.PluginConfig{
		Name:           name,
		CompiledPlugin: name,
		Internal:       true,
		Encoder:        plugin.EncodingJSON,
	}
}

// TestTierStartupDeduplicatesDeliveryGraphRebuilds proves a multi-plugin boot
// tier compiles the candidate dissemination graph once and refreshes the live
// DeliveryGraph once at the Stage 1 to Stage 2 barrier, instead of O(N) times.
//
// VALIDATES: booting N plugins in one tier triggers exactly 1 Stage 1
// dissemination validation and 1 Stage 2 DeliveryGraph refresh, while every
// plugin still receives its compiled Stage 2 ParticipantFilter.
// PREVENTS: O(N) redundant DeliveryGraph rebuilds during boot across Stage 1
// onRegistration and concurrent Stage 2 deliverConfigRPCWithCoordinator.
func TestTierStartupDeduplicatesDeliveryGraphRebuilds(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	peers := []busgraph.DeliveryPeer{
		{Addr: "192.0.2.1", Name: "p1", Path: "/" + disseminationTestNamespace + "/entry/p1"},
		{Addr: "192.0.2.2", Name: "p2", Path: "/" + disseminationTestNamespace + "/entry/p2"},
	}
	candidateDisseminationResolver(t, func(map[string]any) ([]busgraph.DeliveryPeer, error) {
		return peers, nil
	})

	s, _ := newLifecycleStartupServer(t)
	s.reactor = &mockReloadReactor{tree: map[string]any{}}
	s.UpdateDeliveryGraph(disseminationTestNamespace, peers)

	validateCount := installStage1ValidateCounter(t, s)
	genBefore := s.appliedGen.Load()

	var filtersMu sync.Mutex
	seenFilters := make(map[string]*rpc.BusParticipantFilter)
	recordFilter := func(name string, f *rpc.BusParticipantFilter) {
		filtersMu.Lock()
		seenFilters[name] = f
		filtersMu.Unlock()
	}

	const totalPlugins = 8
	plugins := make([]plugin.PluginConfig, 0, totalPlugins)
	plugins = append(plugins, registerTierGraphTestPlugin(t, "tier-dissem-table", &sdk.Registration{
		Sends:         disseminationTestSends(),
		Receives:      disseminationTestReceives(),
		Dissemination: []rpc.DisseminationDecl{disseminationTestDeclaration()},
	}, recordFilter))

	var tb textbuf.Buffer
	for i := 1; i < totalPlugins; i++ {
		name := tb.Reset().Str("tier-worker-").Int(int64(i)).String()
		decl := &sdk.Registration{}
		if i%2 == 1 {
			decl.Receives = disseminationTestReceives()
		}
		plugins = append(plugins, registerTierGraphTestPlugin(t, name, decl, recordFilter))
	}

	require.NoError(t, s.runPluginPhase(plugins))

	assert.Equal(t, int64(1), validateCount.Load(),
		"Stage 1 dissemination validation must run once per tier, not once per plugin")
	assert.Equal(t, uint64(1), s.appliedGen.Load()-genBefore,
		"Stage 2 DeliveryGraph refresh must run once per tier, not once per plugin")

	pm := s.procManager.Load()
	require.NotNil(t, pm)
	for _, cfg := range plugins {
		proc := pm.Get(cfg.Name)
		require.NotNil(t, proc, "plugin %s must be present", cfg.Name)
		assert.Equal(t, plugin.StageRunning, proc.Stage(), "plugin %s must reach StageRunning", cfg.Name)
	}

	filtersMu.Lock()
	defer filtersMu.Unlock()
	require.Len(t, seenFilters, totalPlugins)
	dissemFilter := seenFilters["tier-dissem-table"]
	require.NotNil(t, dissemFilter, "dissemination plugin must receive compiled Stage 2 ParticipantFilter")
	assert.NotEmpty(t, dissemFilter.SendRules)
	assert.NotEmpty(t, dissemFilter.ReceiveRules)
	for i := 1; i < totalPlugins; i += 2 {
		name := tb.Reset().Str("tier-worker-").Int(int64(i)).String()
		workerFilter := seenFilters[name]
		require.NotNil(t, workerFilter, "worker %s must receive compiled Stage 2 ParticipantFilter", name)
		assert.NotEmpty(t, workerFilter.ReceiveRules)
	}
}

// TestTierStartupPreservesDisseminationRefusalAtBarrier proves deduplicating
// Stage 1 dissemination validation to the tier barrier still refuses incomplete
// grants before any plugin in the tier enters Stage 2 configure.
//
// VALIDATES: an invalid dissemination grant fails runPluginPhase with the exact
// opererr text before Stage 2 runs, executing validation once and 0 refreshes.
// PREVENTS: tier-level deduplication weakening Stage 1 dissemination gating or
// leaking Stage 2 configure calls to a refused tier.
func TestTierStartupPreservesDisseminationRefusalAtBarrier(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const tableName = "tier-bad-table"
	peers := []busgraph.DeliveryPeer{
		{Addr: "192.0.2.1", Name: "p1", Path: "/" + disseminationTestNamespace + "/entry/p1"},
		{Addr: "192.0.2.2", Name: "p2", Path: "/" + disseminationTestNamespace + "/entry/p2"},
	}
	candidateDisseminationResolver(t, func(map[string]any) ([]busgraph.DeliveryPeer, error) {
		return peers, nil
	})

	tree := map[string]any{
		"bus": map[string]any{
			"endpoint": map[string]any{
				tableName: map[string]any{
					"receive": map[string]any{
						"allow": []any{"none"},
					},
				},
			},
		},
	}

	s, _ := newLifecycleStartupServer(t)
	s.reactor = &mockReloadReactor{tree: tree}
	s.UpdateDeliveryGraph(disseminationTestNamespace, peers)

	validateCount := installStage1ValidateCounter(t, s)
	genBefore := s.appliedGen.Load()

	var configuredCount atomic.Int64
	onConfigure := func(string, *rpc.BusParticipantFilter) {
		configuredCount.Add(1)
	}

	const totalPlugins = 6
	plugins := make([]plugin.PluginConfig, 0, totalPlugins)
	plugins = append(plugins, registerTierGraphTestPlugin(t, tableName, &sdk.Registration{
		Sends:         disseminationTestSends(),
		Receives:      disseminationTestReceives(),
		Dissemination: []rpc.DisseminationDecl{disseminationTestDeclaration()},
	}, onConfigure))

	var tb textbuf.Buffer
	for i := 1; i < totalPlugins; i++ {
		name := tb.Reset().Str("tier-sibling-").Int(int64(i)).String()
		plugins = append(plugins, registerTierGraphTestPlugin(t, name, &sdk.Registration{}, onConfigure))
	}

	err := s.runPluginPhase(plugins)
	require.Error(t, err)
	assert.ErrorContains(t, err, "dissemination grants")
	assert.ErrorContains(t, err, "incomplete destination grants")
	assert.ErrorContains(t, err, tableName)
	assert.Equal(t, int64(1), validateCount.Load(),
		"Stage 1 dissemination validation must run once for the refused tier")
	assert.Equal(t, genBefore, s.appliedGen.Load(),
		"refused tier must not trigger a Stage 2 DeliveryGraph refresh")
	assert.Equal(t, int64(0), configuredCount.Load(),
		"no plugin in a refused tier may enter Stage 2 configure")
}
