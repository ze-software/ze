// Design: docs/architecture/diagnostics/production-diagnostics.md -- the hub drives the background drift monitor
// Related: main_system.go -- applyDriftInterval, startDriftMonitor and installMetricsRegistry, which these tests drive
// Related: main.go -- runYANGConfig, which starts the monitor and stops it

package hub

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/engine"
	zepki "github.com/ze-software/ze/internal/component/pki"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/drift"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/vrffollow"
	"github.com/ze-software/ze/internal/core/vrfnet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
	"github.com/ze-software/ze/pkg/zefs"
)

// keepDriftMonitor puts the process-wide drift monitor back when the test ends:
// stopped, at its earlier interval, with no registry.
func keepDriftMonitor(t *testing.T) {
	t.Helper()
	saved, _ := drift.Interval()
	t.Cleanup(func() {
		drift.Stop()
		drift.SetInterval(saved)
		drift.SetMetricsRegistry(nil)
	})
}

// driftTree builds the config tree of a daemon with the given drift-interval. An
// empty interval leaves the leaf out.
func driftTree(dir, interval string) *zeconfig.Tree {
	tree := nameServerTree(dir)
	if interval != "" {
		tree.GetOrCreateContainer("system").GetOrCreateContainer("diagnostics").Set("drift-interval", interval)
	}
	return tree
}

func requireDriftInterval(t *testing.T, want time.Duration, when string) {
	t.Helper()
	got, set := drift.Interval()
	require.True(t, set, "%s: the monitor must have an interval", when)
	require.Equal(t, want, got, when)
}

// requireDriftMetrics asserts that the monitor registered all of its metrics in
// reg. Names lists a vector with no sample too, so no sweep has to run.
func requireDriftMetrics(t *testing.T, reg *metrics.PrometheusRegistry) {
	t.Helper()
	names, err := reg.Names()
	require.NoError(t, err)
	require.Contains(t, names, "ze_dataplane_state")
	require.Contains(t, names, "ze_dataplane_differences")
	require.Contains(t, names, "ze_dataplane_checks_total")
}

// registryOnlyExporter is a prepared exporter that opens no listener.
type registryOnlyExporter struct{ reg *metrics.PrometheusRegistry }

func (e registryOnlyExporter) Registry() *metrics.PrometheusRegistry { return e.reg }
func (registryOnlyExporter) StartListeners(context.Context, []vrfnet.Endpoint, *vrffollow.Follower) (io.Closer, error) {
	return io.NopCloser(nil), nil
}

// TestHubDriftMonitorWiring drives the hub's reload and telemetry start, and
// reads what reached the monitor.
//
// VALIDATES: AC-6, AC-1. An accepted reload changes the interval. A reload whose
// promotion fails keeps it, and so does a nil tree. An absent leaf is 300 seconds
// and a written 0 is zero. Each path that installs a metrics registry gives it to
// the monitor.
// PREVENTS: a drift-interval that validates and changes nothing, an interval from
// a configuration the router does not run, and a monitor with no metrics.
func TestHubDriftMonitorWiring(t *testing.T) {
	t.Run("reload", func(t *testing.T) {
		keepDriftMonitor(t)
		keepPublishedNameServers(t)
		resetAAABundleForTest(t)
		clearAPIEnv(t)
		t.Cleanup(func() { _ = zepki.Load(nil) })
		require.NoError(t, zepki.Load(nil))

		dir := t.TempDir()
		running := driftTree(dir, "60")
		srv, cp := reloadDriver(t, running.ToPluginMap())
		cp.SetRoot("system", map[string]any{"authentication": map[string]any{}})
		resolveCandidate := liveLocalUsers(nil, func() ([]authz.UserConfig, error) {
			return liveConfigUsers(cp)
		}, nil)
		publishAcceptedLocalIdentity(newAcceptedLocalIdentity(nil, nil, resolveCandidate, "accepted-token"))

		applyDriftInterval(running)
		requireDriftInterval(t, time.Minute, "startup")

		configPath := filepath.Join(dir, "router.conf")
		store := newTestStore(t, dir)
		oldStamp := "20270101-090000.000"
		require.NoError(t, store.WriteFile(configPath, []byte("active-file"), 0o600))
		require.NoError(t, store.WriteVersion(configPath, []byte("active-version"), mustParseReloadStamp(t, oldStamp)))
		setConfigPointer(t, store, configPath, zefs.KeyConfigActive, oldStamp)
		load := func(interval string) func() (map[string]any, *zeconfig.Tree, reloadSelection, error) {
			tree := driftTree(dir, interval)
			return func() (map[string]any, *zeconfig.Tree, reloadSelection, error) {
				delivered := tree.ToPluginMap()
				return delivered, tree, nil, nil
			}
		}

		_, err := storage.WriteCandidateVersion(store, configPath, []byte("accepted"), mustParseReloadStamp(t, "20270101-100000.000"))
		require.NoError(t, err)
		require.NoError(t, runReloadContext(t.Context(), reloadSourceCommit, srv, nil, cp, store, configPath, load("120"), nil))
		requireDriftInterval(t, 2*time.Minute, "an accepted reload")

		_, err = storage.WriteCandidateVersion(store, configPath, []byte("refused"), mustParseReloadStamp(t, "20270101-110000.000"))
		require.NoError(t, err)
		err = runReloadContext(t.Context(), reloadSourceCommit, srv, nil, cp, failAcquireStorage{Storage: store}, configPath, load("30"), nil)
		require.ErrorContains(t, err, "promote candidate")
		requireDriftInterval(t, 2*time.Minute, "a reload whose promotion failed")

		applyDriftInterval(nil)
		requireDriftInterval(t, 2*time.Minute, "a nil tree")

		require.NoError(t, runReloadContext(t.Context(), reloadSourceCommit, srv, nil, cp, nil, "", load("0"), nil))
		requireDriftInterval(t, 0, "an accepted reload that turns the checks off")

		require.NoError(t, runReloadContext(t.Context(), reloadSourceCommit, srv, nil, cp, nil, "", load(""), nil))
		requireDriftInterval(t, 5*time.Minute, "an accepted reload with no leaf")
	})

	t.Run("metrics registry", func(t *testing.T) {
		keepDriftMonitor(t)
		savedRegistry, savedPrepare, savedStart := registry.GetMetricsRegistry(), telemetryPrepare, metrics.StartExporter
		t.Cleanup(func() {
			registry.SetMetricsRegistry(savedRegistry)
			telemetryPrepare, metrics.StartExporter = savedPrepare, savedStart
		})

		prepared := metrics.NewPrometheusRegistry()
		telemetryPrepare = func(map[string]any, *slog.Logger) (preparedTelemetryExporter, error) {
			return registryOnlyExporter{reg: prepared}, nil
		}
		require.NotNil(t, prepareStandaloneTelemetry(zeconfig.NewTree(), nil))
		requireDriftMetrics(t, prepared)

		started := metrics.NewPrometheusRegistry()
		telemetryPrepare = nil
		metrics.StartExporter = func(map[string]any, *slog.Logger) (*metrics.PrometheusRegistry, io.Closer) {
			return started, io.NopCloser(nil)
		}
		require.NotNil(t, prepareStandaloneTelemetry(zeconfig.NewTree(), nil))
		requireDriftMetrics(t, started)
	})
}

const (
	driftProbeName = "hub-drift-stop-probe"

	driftCheckStarted = "check started"
	driftCheckEnded   = "check ended"
	driftPluginDrain  = "plugin drains"
	driftPluginEnded  = "plugin ended"

	// driftProbeConfig runs a sweep each second, beside the probe plugin.
	driftProbeConfig = "system { diagnostics { drift-interval 1; } }\n" +
		"bus { endpoint probe { internal " + driftProbeName + "; } }\n"
)

// driftStopProbe records, in order, what a stop does to a drift check in flight
// and to a plugin. Its check waits until its context ends, so a check is in
// flight for as long as the monitor lets it be.
type driftStopProbe struct {
	// checking hands over one check in flight. It has no buffer, so a receiver
	// gets a check that runs now.
	checking chan struct{}

	mu     sync.Mutex
	events []string
}

func (p *driftStopProbe) record(event string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.events = append(p.events, event)
}

func (p *driftStopProbe) check(ctx context.Context) drift.Report {
	p.record(driftCheckStarted)
	select {
	case p.checking <- struct{}{}:
		<-ctx.Done()
	case <-ctx.Done():
	}
	p.record(driftCheckEnded)
	return drift.Report{Subsystem: driftProbeName, Status: drift.StatusClean}
}

// requireChecksEndBefore asserts that a check ran, and that none ran or ended
// from event on.
func (p *driftStopProbe) requireChecksEndBefore(t *testing.T, event string) {
	t.Helper()
	p.mu.Lock()
	events := slices.Clone(p.events)
	p.mu.Unlock()
	at := slices.Index(events, event)
	require.GreaterOrEqual(t, at, 0, "%q must happen, got %v", event, events)
	require.Contains(t, events[:at], driftCheckEnded, "a check must end before %q, got %v", event, events)
	require.NotContains(t, events[at:], driftCheckStarted, "no check may start from %q on, got %v", event, events)
	require.NotContains(t, events[at:], driftCheckEnded, "no check may be in flight at %q, got %v", event, events)
}

// newDriftStopProbe prepares a hub boot and registers the probe's check and its
// plugin, which declares a stop drain.
func newDriftStopProbe(t *testing.T) *driftStopProbe {
	t.Helper()
	keepDriftMonitor(t)
	resetAAABundleForTest(t)
	resetServicesNotStarted()
	t.Cleanup(resetServicesNotStarted)
	clearAPIEnv(t)
	withCleanRegistry(t)
	oldDir := env.Get("ze.config.dir")
	require.NoError(t, env.Set("ze.config.dir", t.TempDir()))
	t.Cleanup(func() { require.NoError(t, env.Set("ze.config.dir", oldDir)) })
	previousServer := registry.GetPluginServer()
	t.Cleanup(func() { registry.SetPluginServer(previousServer) })
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })

	probe := &driftStopProbe{checking: make(chan struct{})}
	t.Cleanup(drift.Register(driftProbeName, probe.check))
	require.NoError(t, registry.Register(registry.Registration{
		Name:        driftProbeName,
		Description: "records when the hub drains it and when it ends",
		CLIHandler:  func([]string) int { return 0 },
		RunEngine: func(conn net.Conn) int {
			p := sdk.NewWithConn(driftProbeName, conn)
			defer func() { _ = p.Close() }()
			p.OnDrain(func(context.Context, rpc.DrainInput) error {
				probe.record(driftPluginDrain)
				return nil
			})
			// The connection closing is what ends an internal plugin, so the
			// error it leaves is not what these tests ask about.
			_ = p.Run(context.Background(), &sdk.Registration{DrainBudget: 1})
			probe.record(driftPluginEnded)
			return 0
		},
	}))
	return probe
}

// checkedSubsystem refuses to start once a drift check is in flight.
type checkedSubsystem struct {
	refusingSubsystem
	checking <-chan struct{}
	limit    time.Duration
}

func (s *checkedSubsystem) Start(context.Context, ze.EventBus, ze.ConfigProvider) error {
	select {
	case <-s.checking:
		return s.cause
	case <-time.After(s.limit):
		return errors.New("no drift check ran")
	}
}

// TestHubDriftMonitorStopsBeforePluginsOnRefusedStart boots the hub with a
// subsystem that refuses to start while a drift check is in flight. That exit
// stops the plugin server from inside the engine, before any deferred call.
//
// VALIDATES: boot gives the monitor the configured interval and starts it, and a
// failed start ends the monitor before the plugins.
// PREVENTS: a check that asks plugins the stop already ended, and a monitor that
// outlives the run that started it.
func TestHubDriftMonitorStopsBeforePluginsOnRefusedStart(t *testing.T) {
	probe := newDriftStopProbe(t)
	oldBNG := bngRegister
	t.Cleanup(func() { bngRegister = oldBNG })
	bngRegister = func(_ *zeconfig.Tree, _ map[string]any, _ string, e *engine.Engine) ([]webPortalService, []serviceNotStarted) {
		require.NoError(t, e.RegisterSubsystem(&checkedSubsystem{
			cause:    errors.New("subsystem start sentinel"),
			checking: probe.checking,
			limit:    storeWriteBound(t),
		}))
		return nil, nil
	}

	exit := runYANGConfig(newTestStore(t), "-", []byte(driftProbeConfig), nil, 0, -1,
		false, false, "", false, "", "", false, nil)

	require.Equal(t, 1, exit)
	requireDriftInterval(t, time.Second, "boot")
	probe.requireChecksEndBefore(t, driftPluginEnded)
}

// TestHubDriftMonitorStopsBeforeDrain stops a serving hub with SIGTERM while a
// drift check is in flight.
//
// VALIDATES: an ordinary stop ends the monitor before the drain asks the routing
// plugins to withdraw.
// PREVENTS: the routes that a stop withdraws being reported as dataplane drift.
func TestHubDriftMonitorStopsBeforeDrain(t *testing.T) {
	probe := newDriftStopProbe(t)
	readyFile := filepath.Join(t.TempDir(), "ready")
	oldReady := env.Get("ze.ready.file")
	require.NoError(t, env.Set("ze.ready.file", readyFile))
	t.Cleanup(func() { require.NoError(t, env.Set("ze.ready.file", oldReady)) })
	store := newTestStore(t)

	// This sink keeps SIGTERM from its default action, which ends the test binary.
	sink := make(chan os.Signal, 2)
	signal.Notify(sink, syscall.SIGTERM)
	t.Cleanup(func() { signal.Stop(sink) })

	expired := time.After(storeWriteBound(t))
	exit := make(chan int, 1)
	go func() {
		exit <- runYANGConfig(store, "-", []byte(driftProbeConfig), nil, 0, -1,
			false, false, "", false, "", "", false, nil)
	}()

	// The ready file says that the hub handles its signals.
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for ready := false; !ready; {
		select {
		case code := <-exit:
			t.Fatalf("runYANGConfig exited with %d before it was ready", code)
		case <-expired:
			t.Fatal("runYANGConfig never wrote its ready file")
		case <-tick.C:
			_, err := os.Stat(readyFile)
			ready = err == nil
		}
	}
	checked := false
	select {
	case <-probe.checking:
		checked = true
	case <-expired:
	}

	// Stop the hub before any assertion, so that no failure leaves it running.
	require.NoError(t, syscall.Kill(os.Getpid(), syscall.SIGTERM))
	select {
	case code := <-exit:
		require.Zero(t, code)
	case <-time.After(time.Minute):
		t.Fatal("runYANGConfig did not return after SIGTERM")
	}
	require.True(t, checked, "the monitor must run a check while the hub serves")
	probe.requireChecksEndBefore(t, driftPluginDrain)
}
