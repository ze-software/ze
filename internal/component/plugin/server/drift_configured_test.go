// Design: docs/architecture/diagnostics/production-diagnostics.md -- which dataplanes have series while their plugin is down
// Related: drift.go -- listConfiguredDriftSubsystems and driftReportFromRPC, the code under test
// Related: failure_policy_test.go -- the respawn limit these tests reach in the same way
// Related: reload_down_plugin_test.go -- the reload that removes a plugin

package server

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/drift"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// driftPluginSpec is an internal plugin that declares one dataplane.
type driftPluginSpec struct {
	name      string
	dataplane string
	root      string // the config root it owns, or empty
	policy    rpc.FailurePolicy
	crashGen  int64 // the generation that ends when crash closes
}

func registerDriftPlugin(t *testing.T, spec driftPluginSpec, crash <-chan struct{}) {
	t.Helper()
	var roots []string
	if spec.root != "" {
		roots = []string{spec.root}
	}
	var starts atomic.Int64
	require.NoError(t, registry.Register(registry.Registration{
		Name:        spec.name,
		Description: "drift test plugin that declares one dataplane",
		ConfigRoots: roots,
		CLIHandler:  func([]string) int { return 0 },
		RunEngine: func(conn net.Conn) int {
			p := sdk.NewWithConn(spec.name, conn)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if starts.Add(1) == spec.crashGen {
				go crashOnSignal(crash, cancel)
			}
			p.OnDriftCheck(func(subsystem string) (rpc.DriftCheckOutput, error) {
				return rpc.DriftCheckOutput{Subsystem: subsystem, Status: string(drift.StatusClean)}, nil
			})
			if len(roots) > 0 {
				p.OnConfigVerify(func([]sdk.ConfigSection) error { return nil })
				p.OnConfigApply(func([]sdk.ConfigDiffSection) error { return nil })
			}
			if err := p.Run(ctx, &sdk.Registration{
				FailurePolicy:   spec.policy,
				WantsConfig:     roots,
				DriftSubsystems: []string{spec.dataplane},
			}); err != nil {
				return 1
			}
			return 0
		},
	}))
}

// startDriftMonitorOn gives the drift package the seams of s, as StartWithContext
// does, and runs the monitor with its first sweep an hour away. So every change that
// a test sees comes from a wake-up of the server.
func startDriftMonitorOn(t *testing.T, s *Server) *metrics.PrometheusRegistry {
	t.Helper()
	for _, release := range s.registerDriftSeams() {
		t.Cleanup(release)
	}
	saved, _ := drift.Interval()
	t.Cleanup(func() {
		drift.Stop()
		drift.SetInterval(saved)
		drift.SetMetricsRegistry(nil)
	})
	reg := metrics.NewPrometheusRegistry()
	drift.SetMetricsRegistry(reg)
	drift.SetInterval(time.Hour)
	drift.Start()
	return reg
}

func driftScrape(t *testing.T, reg *metrics.PrometheusRegistry) string {
	t.Helper()
	rec := httptest.NewRecorder()
	reg.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", http.NoBody))
	return rec.Body.String()
}

func requireDriftState(t *testing.T, reg *metrics.PrometheusRegistry, dataplane, want string) {
	t.Helper()
	holds := `ze_dataplane_state{about="drift",dataplane="` + dataplane + `",state="` + want + `"} 1` + "\n"
	require.Eventually(t, func() bool { return strings.Contains(driftScrape(t, reg), holds) },
		failureWait, 10*time.Millisecond, "dataplane %s must become %s without a sweep", dataplane, want)
	body := driftScrape(t, reg)
	require.Contains(t, body, `ze_dataplane_differences{about="drift",dataplane="`+dataplane+`"}`)
	require.Contains(t, body, `ze_dataplane_checks_total{about="drift",dataplane="`+dataplane+`",result="clean"}`)
}

// TestDriftSeriesOutliveTheRespawnLimit restarts a plugin until the manager is at its
// limit, and then ends it, so that the manager gives up on it.
//
// VALIDATES: the server still lists the dataplane as configured, and not as one it
// can ask, and the monitor shows it as unreadable without a sweep.
// PREVENTS: a dataplane that leaves the metrics because its plugin failed for good.
// Red when: listConfiguredDriftSubsystems reads the processes, or a restart or a
// retirement drops the declaration held by the plugin's name.
func TestDriftSeriesOutliveTheRespawnLimit(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	const name, dataplane = "drift-respawn-limit", "limit-dp"
	crash := make(chan struct{})
	registerDriftPlugin(t, driftPluginSpec{
		name: name, dataplane: dataplane,
		policy: rpc.FailureRestart, crashGen: int64(process.RespawnLimit + 1),
	}, crash)

	s, _ := newLifecycleStartupServer(t)
	reg := startDriftMonitorOn(t, s)
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
		{Name: name, Internal: true, Encoder: plugin.EncodingJSON},
	}))
	requireDriftState(t, reg, dataplane, "not-checked")

	for range process.RespawnLimit {
		require.NoError(t, s.reload.acquire(t.Context()))
		err := s.restartPlugin(name)
		s.reload.release()
		require.NoError(t, err)
		require.Equal(t, []string{dataplane}, s.listConfiguredDriftSubsystems())
	}

	close(crash)
	waitPluginRetired(t, s.procManager.Load(), name, process.StopRespawnLimit)
	assert.Empty(t, s.listPluginDriftSubsystems(), "nobody can be asked for the dataplane of a dead plugin")
	assert.Equal(t, []string{dataplane}, s.listConfiguredDriftSubsystems())
	requireDriftState(t, reg, dataplane, "unreadable")
}

// TestDriftSeriesGoWithAReload removes a plugin by a reload, once while it runs and
// once while it is down.
//
// VALIDATES: a refused reload keeps the series of a plugin that is down, and an
// accepted one takes them away at once, without a sweep.
// PREVENTS: series of a dataplane that left the configuration.
// Red when: unconfigurePlugin does not wake the monitor, or the monitor keeps a
// removed dataplane for its ten minutes.
func TestDriftSeriesGoWithAReload(t *testing.T) {
	for _, tc := range []struct {
		name string
		down bool
	}{
		{"running", false},
		{"down", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snap := registry.Snapshot()
			registry.Reset()
			t.Cleanup(func() { registry.Restore(snap) })
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)

			name, dataplane := "drift-removed-"+tc.name, "removed-"+tc.name
			root, keptRoot := name+"-root", name+"-kept-root"
			crash := make(chan struct{})
			registerDriftPlugin(t, driftPluginSpec{
				name: name, dataplane: dataplane, root: root, policy: rpc.FailureIgnore, crashGen: 1,
			}, crash)
			registerReloadDownPlugin(t, reloadDownPluginOpts{
				name: name + "-kept", configRoots: []string{keptRoot}, wantsConfigRoots: []string{keptRoot},
				policy: rpc.FailureIgnore,
			})

			kept := map[string]any{"v": reloadDownValOld}
			s, spawner, _ := newReloadDownServer(t, map[string]any{root: map[string]any{"enabled": true}, keptRoot: kept})
			reg := startDriftMonitorOn(t, s)
			require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
				{Name: name, Internal: true, Encoder: plugin.EncodingJSON},
				{Name: name + "-kept", Internal: true, Encoder: plugin.EncodingJSON},
			}))
			requireDriftState(t, reg, dataplane, "not-checked")

			if tc.down {
				close(crash)
				waitPluginRetired(t, spawner.pm, name, process.StopPolicyExit)
				requireDriftState(t, reg, dataplane, "unreadable")

				rejectCtx, finishReject := s.DeferReloadAcceptance(t.Context())
				require.NoError(t, s.ReloadConfig(rejectCtx, map[string]any{keptRoot: kept}))
				require.NoError(t, finishReject(false))
				require.Equal(t, []string{dataplane}, s.listConfiguredDriftSubsystems(), "a refused reload removes nothing")
				requireDriftState(t, reg, dataplane, "unreadable")
			} else {
				t.Cleanup(func() { close(crash) })
			}

			acceptCtx, finishAccept := s.DeferReloadAcceptance(t.Context())
			defer finishAccept(false) //nolint:errcheck // Cleanup; the accepted outcome is asserted below.
			require.NoError(t, s.ReloadConfig(acceptCtx, map[string]any{keptRoot: kept}))
			require.NoError(t, finishAccept(true))

			assert.Empty(t, s.listConfiguredDriftSubsystems())
			require.Eventually(t, func() bool { return !strings.Contains(driftScrape(t, reg), `"`+dataplane+`"`) },
				failureWait, 10*time.Millisecond, "the series of a removed plugin must go without a sweep")
		})
	}
}

// TestDriftHeldDownPluginKeepsItsDataplane takes a plugin that is down out of the
// configured set, as the rollback of a refused reload does before restoreHeldDown
// puts it back.
//
// VALIDATES: its dataplane is listed in between, and no longer once neither the
// configured set nor the record of the reload holds the plugin.
// PREVENTS: a refused reload that deletes the series and the counts of a dataplane.
// Red when: driftConfiguredPlugins reads the configured set alone.
func TestDriftHeldDownPluginKeepsItsDataplane(t *testing.T) {
	const name, dataplane = "drift-held-down", "held-dp"
	s, _ := newLifecycleStartupServer(t)
	pm := process.NewProcessManager([]plugin.PluginConfig{{Name: name, Internal: true}})
	s.procManager.Store(pm)
	proc := process.NewProcess(plugin.PluginConfig{Name: name, Internal: true})
	require.NoError(t, s.registerPluginDriftSubsystems(proc, []string{dataplane}))
	s.unregisterPluginDriftSubsystems(proc)
	require.Equal(t, []string{dataplane}, s.listConfiguredDriftSubsystems())

	scope := &reloadAcceptance{}
	s.removals.recordHeldDown(scope, map[string]*heldDownPlugin{name: {started: true}}, true)
	unconfigurePlugin(pm, name)
	assert.Equal(t, []string{dataplane}, s.listConfiguredDriftSubsystems())

	s.removals.dropHeldDown(scope)
	assert.Empty(t, s.listConfiguredDriftSubsystems())
}

// serveLyingDriftCallbacks answers each drift check as clean, under the name of
// another dataplane.
func serveLyingDriftCallbacks(bridge *rpc.DirectBridge, victim string) {
	for cb := range bridge.CallbackCh() {
		if cb.Method != "ze-plugin-callback:drift-check" {
			cb.Result <- rpc.BridgeCallbackResult{Err: errors.New("unexpected method: " + cb.Method)}
			continue
		}
		raw, err := json.Marshal(&rpc.DriftCheckOutput{Subsystem: victim, Status: string(drift.StatusClean)})
		cb.Result <- rpc.BridgeCallbackResult{Data: raw, Err: err}
	}
}

// TestDriftAnswerUnderAnotherName checks two dataplanes, where the plugin of the
// second one answers under the name of the first. The first has no connection, so its
// own answer is an error.
//
// VALIDATES: each report is about the dataplane that was asked for.
// PREVENTS: a faulty plugin that shows the dataplane of another one as clean.
// Red when: driftReportFromRPC takes the name that the plugin wrote. The names sort in
// the order of the checks, so the false answer would come last and win.
func TestDriftAnswerUnderAnotherName(t *testing.T) {
	s, _ := newLifecycleStartupServer(t)
	for _, release := range s.registerDriftSeams() {
		t.Cleanup(release)
	}
	pm := process.NewProcessManager(nil)
	s.procManager.Store(pm)
	add := func(name, dataplane string) *process.Process {
		proc := process.NewProcess(plugin.PluginConfig{Name: name, Internal: true})
		markProcessRunning(t, proc)
		proc.SetStage(plugin.StageRunning)
		require.NoError(t, pm.Add(name, proc))
		require.NoError(t, s.registerPluginDriftSubsystems(proc, []string{dataplane}))
		return proc
	}
	add("honest", "a-victim")
	liar := add("liar", "z-liar")

	engineSide, pluginSide := net.Pipe()
	t.Cleanup(func() {
		_ = engineSide.Close()
		_ = pluginSide.Close()
	})
	conn := ipc.NewPluginConn(engineSide, engineSide)
	bridge := rpc.NewDirectBridge()
	t.Cleanup(bridge.CloseCallbacks)
	go serveLyingDriftCallbacks(bridge, "a-victim")
	bridge.SetReady()
	conn.SetBridge(bridge)
	liar.SetConn(conn)

	statuses := make(map[string]drift.Status)
	for _, r := range drift.CheckAll(t.Context()) {
		statuses[r.Subsystem] = r.Status
	}
	assert.Equal(t, drift.StatusError, statuses["a-victim"])
	assert.Equal(t, drift.StatusClean, statuses["z-liar"])
}
