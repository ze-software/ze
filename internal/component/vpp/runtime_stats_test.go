// Design: docs/research/vpp-deployment-reference.md -- runtime counters independent of telemetry

package vpp

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"go.fd.io/govpp/api"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/doctor"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/report"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

type runtimeStatsTestBus struct{ emit func(string, string, any) }

func (b runtimeStatsTestBus) Emit(namespace, event string, payload any) (int, error) {
	b.emit(namespace, event, payload)
	return 0, nil
}
func (runtimeStatsTestBus) Subscribe(string, string, func(any)) func() { return func() {} }

type portableWitnessedConn struct {
	recordingConnection
	peer *processWitness
}

func (c *portableWitnessedConn) processPeer() *processWitness { return c.peer }

type portableRuntimeStatsClient struct {
	*mockStatsProvider
	peer        *processWitness
	discMu      sync.Mutex
	disconnects int
}

func newPortableRuntimeStatsClient(peer *processWitness, provider *mockStatsProvider) *portableRuntimeStatsClient {
	return &portableRuntimeStatsClient{mockStatsProvider: provider, peer: peer}
}

func (c *portableRuntimeStatsClient) processPeer() *processWitness { return c.peer }
func (c *portableRuntimeStatsClient) Disconnect() {
	c.discMu.Lock()
	c.disconnects++
	c.discMu.Unlock()
}
func (c *portableRuntimeStatsClient) disconnectCount() int {
	c.discMu.Lock()
	defer c.discMu.Unlock()
	return c.disconnects
}

func runtimeStatsTestState(t *testing.T) {
	t.Helper()
	oldProvider := GetActiveStatsProvider()
	oldBus := getEventBus()
	oldMetrics := metricsRegPtr.Load()
	oldSettings, _ := getActiveVPPSettings()
	setActiveStatsProvider(nil)
	setActiveTelemetrySnapshotFn(nil)
	setActiveVPPSettings(nil)
	setVPPEventBus(nil)
	metricsRegPtr.Store(nil)
	t.Cleanup(func() {
		setActiveStatsProvider(oldProvider)
		setActiveTelemetrySnapshotFn(nil)
		setActiveVPPSettings(oldSettings)
		setVPPEventBus(oldBus)
		metricsRegPtr.Store(oldMetrics)
	})
}

func newPortableRuntimeStatsManager(t *testing.T, settings *VPPSettings) (*VPPManager, *processWitness) {
	t.Helper()
	peer, _ := newPeerTestWitness(t, 4242)
	conn := &Connector{
		connected:  true,
		conn:       &portableWitnessedConn{peer: peer},
		generation: 7,
	}
	return &VPPManager{
		connector:    conn,
		settings:     settings,
		requirements: newStartupRequirements(settings),
	}, peer
}

// The daemon's actual runtime doctor dispatcher reaches the registered stats
// finding and carries the retained source error and recovery command.
func TestVPPRuntimeStatsDoctorEntry(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	diagnostic.RegisterBuiltinCodes()
	if diagnostic.Lookup(codeDoctorVPPStats) == nil {
		t.Fatal("stats code has no explanation")
	}
	reportRuntimeStatsFailure("connection", errors.New("stats socket denied"))
	for _, finding := range doctor.RunRuntimeChecks(nil, nil) {
		if finding.Code != codeDoctorVPPStats {
			continue
		}
		if !strings.Contains(finding.Message, "stats socket denied") {
			t.Fatalf("cause lost: %+v", finding)
		}
		if finding.Fix != runtimeStatsFix {
			t.Fatalf("fix lost: %+v", finding)
		}
		return
	}
	t.Fatal("registered runtime doctor omitted failed stats")
}

// VALIDATES: AC-2 / R-4 -- vppLifecycle.Install adopts changes limited to
// vpp stats groups and poll-interval without restarting the VPP worker or
// closing the stats lease, clears disabled group metrics immediately, and
// updates live `show vpp` output.
// PREVENTS: unnecessary managed VPP restarts on telemetry edits or stale
// metrics persisting after a hot-reload.
func TestVPPHotReloadStatsWithoutRestart(t *testing.T) {
	runtimeStatsTestState(t)
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	reg := newTestRegistry()
	var regIface metrics.Registry = reg
	metricsRegPtr.Store(&regIface)

	runtime, runs := startupLifecycleTestRuntime(t)
	tx := newVPPConfigTx(runtime)
	initialSections := []sdk.ConfigSection{{
		Root: componentVPP,
		Data: `{"vpp":{"enabled":"true","external":"true","api-socket":"/run/hot/api.sock","stats":{"socket-path":"/run/hot/stats.sock","poll-interval":30}}}`,
	}}
	if err := tx.Configure(initialSections); err != nil {
		t.Fatalf("Configure: %v", err)
	}
	started := startupLifecycleCall(runtime.Start)
	first := <-runs

	// Attach a real runtimeStats lease + live statsPoller to simulate the active VPP.
	initialSettings, err := ParseConfigSections(initialSections)
	if err != nil {
		t.Fatalf("ParseConfigSections: %v", err)
	}
	manager, peer := newPortableRuntimeStatsManager(t, initialSettings)
	client := newPortableRuntimeStatsClient(peer, fullMockStatsProvider())
	polled := client.notifyPolls()
	lease, err := manager.connectRuntimeStatsGeneration(t.Context(), 7, func(string) (runtimeStatsClient, error) {
		return client, nil
	})
	if err != nil {
		t.Fatalf("connectRuntimeStatsGeneration: %v", err)
	}
	t.Cleanup(lease.Close)

	first.ready <- nil
	if err := <-started; err != nil {
		t.Fatalf("Start: %v", err)
	}

	// Wait for the initial poll cycle to complete (call 1 is startup probe, call 2 is first poller tick).
	waitPolls(t, polled, 2)
	// Trigger one synchronous poll to guarantee metric writes are visible before asserting.
	lease.poller.poll()
	if !reg.gaugeVecs[testMetricNodeClocks].has(testNodeIP4Input) {
		t.Fatal("expected initial nodes metric before hot-reload")
	}
	if !reg.gaugeVecs[testMetricBufferPoolCached].has(testPoolDefault) {
		t.Fatal("expected initial buffer-pools metric before hot-reload")
	}

	// Hot-reload: narrow groups to [interfaces, errors] and change poll-interval to 10.
	reloadedSections := []sdk.ConfigSection{{
		Root: componentVPP,
		Data: `{"vpp":{"enabled":"true","external":"true","api-socket":"/run/hot/api.sock","stats":{"socket-path":"/run/hot/stats.sock","poll-interval":10,"groups":["interfaces","errors"]}}}`,
	}}
	if err := tx.Verify(reloadedSections); err != nil {
		t.Fatalf("Verify reloaded stats: %v", err)
	}
	if err := tx.Apply(); err != nil {
		t.Fatalf("Apply reloaded stats: %v", err)
	}

	// Worker must NOT have restarted and stats lease must NOT have disconnected.
	select {
	case <-runs:
		t.Fatal("hot-reload of stats groups/poll-interval restarted the VPP worker")
	default:
	}
	select {
	case <-first.stopped:
		t.Fatal("hot-reload stopped the running VPP worker")
	default:
	}
	if client.disconnectCount() != 0 {
		t.Fatalf("hot-reload disconnected stats client (%d times)", client.disconnectCount())
	}

	// Wait for the reload-triggered poll cycle to run and clear disabled groups.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		snap := lease.poller.Snapshot()
		if snap.PollInterval == 10 && !reg.gaugeVecs[testMetricNodeClocks].has(testNodeIP4Input) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	if reg.gaugeVecs[testMetricNodeClocks].has(testNodeIP4Input) {
		t.Error("disabled nodes series survived hot-reload")
	}
	if reg.gaugeVecs[testMetricBufferPoolCached].has(testPoolDefault) {
		t.Error("disabled buffer-pools series survived hot-reload")
	}
	if reg.gaugeVecs[testMetricStatsGroupUp].has(StatGroupNodes) {
		t.Error("disabled nodes retained ze_vpp_stats_group_up after hot-reload")
	}
	if got := reg.gaugeVecs[testMetricStatsGroupUp].get(StatGroupErrors); got != 1 {
		t.Errorf("enabled errors group_up = %v, want 1", got)
	}

	// Verify live `show vpp` reflects the hot-reloaded settings and live poller snapshot.
	resp, err := handleShowVPP(nil, command.ValidatedArgs{})
	if err != nil {
		t.Fatalf("handleShowVPP: %v", err)
	}
	raw, err := json.Marshal(resp.Data)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	var status VPPStatusPayload
	if err := json.Unmarshal(raw, &status); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if !status.Enabled || !status.Telemetry.Connected || status.Telemetry.PollInterval != 10 {
		t.Fatalf("unexpected live show vpp payload: %+v", status)
	}
	for _, g := range status.Telemetry.Groups {
		wantEnabled := g.Name == StatGroupInterfaces || g.Name == StatGroupErrors
		if g.Enabled != wantEnabled {
			t.Errorf("show vpp group %q enabled=%v, want %v", g.Name, g.Enabled, wantEnabled)
		}
		if wantEnabled && g.State != statGroupStateOK {
			t.Errorf("show vpp enabled group %q state=%q, want ok", g.Name, g.State)
		}
		if !wantEnabled && g.State != statGroupStateDisabled {
			t.Errorf("show vpp disabled group %q state=%q, want disabled", g.Name, g.State)
		}
	}
}

// VALIDATES: Judge note #1 + AC-4 -- connectRuntimeStatsGeneration probes only
// active enabled groups (succeeding when interfaces is unselected or singly
// failing while another enabled group succeeds), fails when all enabled groups
// fail, and raises/clears per-group doctor-vpp-stats warnings independently.
// PREVENTS: failing the entire stats lease when interfaces is unselected or
// when only one stat group fails.
func TestRuntimeStatsProbeAndPerGroupReportBus(t *testing.T) {
	const testStatsSock = "/run/test/stats.sock"

	t.Run("unselected interfaces is not probed", func(t *testing.T) {
		runtimeStatsTestState(t)
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)

		settings := &VPPSettings{
			Enabled: true,
			Stats: StatsSettings{
				SocketPath:     testStatsSock,
				PollInterval:   30,
				Groups:         []string{StatGroupErrors},
				GroupsExplicit: true,
			},
		}
		manager, peer := newPortableRuntimeStatsManager(t, settings)
		client := newPortableRuntimeStatsClient(peer, &mockStatsProvider{
			ifaceErr: errors.New("interfaces unavailable"),
		})
		lease, err := manager.connectRuntimeStatsGeneration(t.Context(), 7, func(string) (runtimeStatsClient, error) {
			return client, nil
		})
		if err != nil {
			t.Fatalf("connectRuntimeStatsGeneration failed with unselected interfaces: %v", err)
		}
		defer lease.Close()
		if client.ifaceCalls != 0 {
			t.Errorf("unselected interfaces was probed %d times, want 0", client.ifaceCalls)
		}
		if client.errCalls != 1 {
			t.Errorf("selected errors was probed %d times, want 1", client.errCalls)
		}
	})

	t.Run("failing interfaces does not block healthy errors group", func(t *testing.T) {
		runtimeStatsTestState(t)
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)

		settings := &VPPSettings{
			Enabled: true,
			Stats: StatsSettings{
				SocketPath:     testStatsSock,
				PollInterval:   30,
				Groups:         []string{StatGroupInterfaces, StatGroupErrors, StatGroupBufferPools, StatGroupMemory},
				GroupsExplicit: true,
			},
		}
		manager, peer := newPortableRuntimeStatsManager(t, settings)
		client := newPortableRuntimeStatsClient(peer, &mockStatsProvider{
			ifaceErr: errors.New("interface directory failed"),
		})
		lease, err := manager.connectRuntimeStatsGeneration(t.Context(), 7, func(string) (runtimeStatsClient, error) {
			return client, nil
		})
		if err != nil {
			t.Fatalf("connectRuntimeStatsGeneration failed when errors group succeeded: %v", err)
		}
		defer lease.Close()

		// Verify GetErrorStats, GetBufferStats, GetMemoryStats raise and clear per-group warnings.
		client.mu.Lock()
		client.bufErr = errors.New("buffer pool unreadable")
		client.mu.Unlock()
		if err := lease.GetBufferStats(new(api.BufferStats)); err == nil {
			t.Fatal("expected GetBufferStats error")
		}
		if err := lease.GetMemoryStats(new(api.MemoryStats)); err != nil {
			t.Fatalf("GetMemoryStats unexpected error: %v", err)
		}
		// Memory success must not clear buffer-pools warning.
		foundBufWarning := false
		for _, w := range report.Warnings() {
			if w.Source == runtimeStatsReportSource && w.Code == codeDoctorVPPStats && w.Subject == StatGroupBufferPools {
				foundBufWarning = true
			}
		}
		if !foundBufWarning {
			t.Fatal("expected doctor-vpp-stats warning for buffer-pools subject")
		}

		// Recovery of buffer-pools clears its warning.
		client.mu.Lock()
		client.bufErr = nil
		client.mu.Unlock()
		if err := lease.GetBufferStats(new(api.BufferStats)); err != nil {
			t.Fatalf("GetBufferStats recovery error: %v", err)
		}
		for _, w := range report.Warnings() {
			if w.Source == runtimeStatsReportSource && w.Code == codeDoctorVPPStats && w.Subject == StatGroupBufferPools {
				t.Fatal("buffer-pools warning was not cleared after successful read")
			}
		}
	})

	t.Run("all enabled groups failing refuses stats lease", func(t *testing.T) {
		runtimeStatsTestState(t)
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)

		settings := &VPPSettings{
			Enabled: true,
			Stats: StatsSettings{
				SocketPath:     testStatsSock,
				PollInterval:   30,
				Groups:         []string{StatGroupInterfaces, StatGroupErrors},
				GroupsExplicit: true,
			},
		}
		manager, peer := newPortableRuntimeStatsManager(t, settings)
		client := newPortableRuntimeStatsClient(peer, &mockStatsProvider{
			err: errors.New("stats segment corrupt"),
		})
		lease, err := manager.connectRuntimeStatsGeneration(t.Context(), 7, func(string) (runtimeStatsClient, error) {
			return client, nil
		})
		if err == nil {
			lease.Close()
			t.Fatal("expected connectRuntimeStatsGeneration error when all enabled groups fail")
		}
		if client.disconnectCount() != 1 {
			t.Errorf("failed startup disconnects = %d, want 1", client.disconnectCount())
		}
	})
}

func TestRuntimeStatsCloseClearsLabeledSeriesForNextGeneration(t *testing.T) {
	runtimeStatsTestState(t)
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	reg := newTestRegistry()
	var regIface metrics.Registry = reg
	metricsRegPtr.Store(&regIface)

	gen1Settings := &VPPSettings{
		Enabled: true,
		Stats: StatsSettings{
			SocketPath:     "/run/vpp/stats.sock",
			PollInterval:   30,
			Groups:         []string{StatGroupInterfaces, StatGroupWorkers},
			GroupsExplicit: true,
		},
	}
	manager, peer := newPortableRuntimeStatsManager(t, gen1Settings)
	provider := &mockStatsProvider{
		sys: api.SystemStats{VectorRatePerWorker: []uint64{10, 20}},
	}
	client := newPortableRuntimeStatsClient(peer, provider)

	lease, err := manager.connectRuntimeStatsGeneration(t.Context(), 7, func(string) (runtimeStatsClient, error) {
		return client, nil
	})
	if err != nil {
		t.Fatalf("connectRuntimeStatsGeneration: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if reg.gaugeVecs[testMetricWorkerVectorRate].has("0") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !reg.gaugeVecs[testMetricWorkerVectorRate].has("0") {
		lease.Close()
		t.Fatal("expected ze_vpp_worker_vector_rate{worker=0} before Close")
	}

	lease.Close()

	if reg.gaugeVecs[testMetricWorkerVectorRate].has("0") {
		t.Fatal("stale ze_vpp_worker_vector_rate{worker=0} remained after active lease Close")
	}
	if reg.gaugeVecs[testMetricWorkerVectorRate].has("1") {
		t.Fatal("stale ze_vpp_worker_vector_rate{worker=1} remained after active lease Close")
	}
	if reg.gaugeVecs[testMetricStatsGroupUp].has(StatGroupWorkers) {
		t.Fatal("stale ze_vpp_stats_group_up{group=workers} remained after active lease Close")
	}
	if got := reg.gauges[testMetricStatsUp].get(); got != 0 {
		t.Errorf("ze_vpp_stats_up after Close = %v, want 0", got)
	}
}
