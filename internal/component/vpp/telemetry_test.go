package vpp

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.fd.io/govpp/api"

	"github.com/ze-software/ze/internal/core/metrics"
)

const (
	testMetricStatsUp             = "ze_vpp_stats_up"
	testMetricStatsGroupUp        = "ze_vpp_stats_group_up"
	testMetricIfaceRxPackets      = "ze_vpp_interface_rx_packets"
	testMetricNodeClocks          = "ze_vpp_node_clocks"
	testMetricSysVectorRate       = "ze_vpp_system_vector_rate"
	testMetricErrorCountTotal     = "ze_vpp_error_count_total"
	testMetricBufferPoolCached    = "ze_vpp_buffer_pool_cached"
	testMetricBufferPoolUsed      = "ze_vpp_buffer_pool_used"
	testMetricBufferPoolAvailable = "ze_vpp_buffer_pool_available"
	testMetricMemoryHeapTotal     = "ze_vpp_memory_heap_total_bytes"
	testMetricMemoryHeapUsed      = "ze_vpp_memory_heap_used_bytes"
	testMetricMemoryHeapFree      = "ze_vpp_memory_heap_free_bytes"
	testMetricWorkerVectorRate    = "ze_vpp_worker_vector_rate"

	testNodeIP4Input  = "ip4-input"
	testNodeIP4Lookup = "ip4-lookup"
	testPoolDefault   = "default-numa-0"
	testIfaceEth0     = "eth0"
	testErrorReason   = "ip4 ttl <= 1"
)

// mockStatsProvider implements statsProvider for testing.
//
// polled is a test-only signal: the poller calls GetInterfaceStats first on
// every poll cycle when interfaces is enabled. The mock sends that poll's call
// number on polled after it has taken the lock and read the provider state,
// letting a test wait for a specific poll cycle deterministically instead of
// sleeping a fixed duration.
// The channel is buffered and the send is non-blocking, so it never stalls
// the poller when no test is waiting.
type mockStatsProvider struct {
	mu       sync.Mutex
	iface    api.InterfaceStats
	node     api.NodeStats
	sys      api.SystemStats
	errStats api.ErrorStats
	bufStats api.BufferStats
	memStats api.MemoryStats

	err      error
	ifaceErr error
	nodeErr  error
	sysErr   error
	errErr   error
	bufErr   error
	memErr   error

	calls      int
	ifaceCalls int
	nodeCalls  int
	sysCalls   int
	errCalls   int
	bufCalls   int
	memCalls   int
	polled     chan int
}

func (m *mockStatsProvider) GetInterfaceStats(s *api.InterfaceStats) error {
	m.mu.Lock()
	m.calls++
	m.ifaceCalls++
	n := m.calls
	polled := m.polled
	err := m.ifaceErr
	if err == nil {
		err = m.err
	}
	if err == nil {
		*s = m.iface
	}
	m.mu.Unlock()

	if polled != nil {
		select {
		case polled <- n:
		default:
		}
	}
	return err
}

// notifyPolls makes the mock signal each poll cycle (by call number) on a
// buffered channel. Tests call this before starting the poller, then receive
// from the channel to wait for poll cycles deterministically. Because the
// number is the value of calls read under the same lock that guards the
// provider state, a poll with number > k is guaranteed to have read any state
// set while holding the lock when calls was <= k.
func (m *mockStatsProvider) notifyPolls() <-chan int {
	ch := make(chan int, 16)
	m.mu.Lock()
	m.polled = ch
	m.mu.Unlock()
	return ch
}

// recvPoll blocks for one poll-cycle signal and returns its call number, or
// fails the test on timeout.
func recvPoll(t *testing.T, ch <-chan int, what string) int {
	t.Helper()
	timeout := time.NewTimer(5 * time.Second)
	defer timeout.Stop()
	select {
	case n := <-ch:
		return n
	case <-timeout.C:
		t.Fatalf("timed out waiting for %s", what)
		return 0
	}
}

// waitPolls blocks until n poll cycles have started (n receives on the signal
// channel), or fails the test if they do not occur within a generous deadline.
func waitPolls(t *testing.T, ch <-chan int, n int) {
	t.Helper()
	for range n {
		recvPoll(t, ch, "poll cycle")
	}
}

// waitPollAfterChange returns once a full poll cycle that ran strictly after
// call number base has completed (metrics written). base must be captured
// while holding provider.mu during the state change, so a poll with number
// > base provably read the post-change state.
//
// The signal fires after a poll's GetInterfaceStats read the provider state,
// so the signal for poll N also proves poll N-1 fully completed (including its
// metric writes). We therefore wait for the first signal with number > base
// (that poll read the new state) and then one further signal (proving the
// new-state poll finished writing metrics).
func waitPollAfterChange(t *testing.T, ch <-chan int, base int) {
	t.Helper()
	for {
		if recvPoll(t, ch, "post-change poll") > base {
			recvPoll(t, ch, "post-change poll completion")
			return
		}
	}
}

func (m *mockStatsProvider) GetNodeStats(s *api.NodeStats) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nodeCalls++
	err := m.nodeErr
	if err == nil {
		err = m.err
	}
	if err != nil {
		return err
	}
	*s = m.node
	return nil
}

func (m *mockStatsProvider) GetSystemStats(s *api.SystemStats) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sysCalls++
	err := m.sysErr
	if err == nil {
		err = m.err
	}
	if err != nil {
		return err
	}
	*s = m.sys
	return nil
}

func (m *mockStatsProvider) GetErrorStats(s *api.ErrorStats) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.errCalls++
	err := m.errErr
	if err == nil {
		err = m.err
	}
	if err != nil {
		return err
	}
	*s = m.errStats
	return nil
}

func (m *mockStatsProvider) GetBufferStats(s *api.BufferStats) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.bufCalls++
	err := m.bufErr
	if err == nil {
		err = m.err
	}
	if err != nil {
		return err
	}
	if s.Buffer == nil {
		s.Buffer = make(map[string]api.BufferPool, len(m.bufStats.Buffer))
	}
	maps.Copy(s.Buffer, m.bufStats.Buffer)
	return nil
}

func (m *mockStatsProvider) GetMemoryStats(s *api.MemoryStats) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.memCalls++
	err := m.memErr
	if err == nil {
		err = m.err
	}
	if err != nil {
		return err
	}
	if len(m.memStats.Main) > 0 {
		if s.Main == nil {
			s.Main = make(map[int]api.MemoryCounters, len(m.memStats.Main))
		}
		maps.Copy(s.Main, m.memStats.Main)
	}
	if len(m.memStats.Stat) > 0 {
		if s.Stat == nil {
			s.Stat = make(map[int]api.MemoryCounters, len(m.memStats.Stat))
		}
		maps.Copy(s.Stat, m.memStats.Stat)
	}
	return nil
}

// collectableGauge records Set calls for test assertions.
type collectableGauge struct {
	mu  sync.Mutex
	val float64
}

func (g *collectableGauge) Set(v float64) { g.mu.Lock(); g.val = v; g.mu.Unlock() }
func (g *collectableGauge) Inc()          { g.mu.Lock(); g.val++; g.mu.Unlock() }
func (g *collectableGauge) Dec()          { g.mu.Lock(); g.val--; g.mu.Unlock() }
func (g *collectableGauge) Add(v float64) { g.mu.Lock(); g.val += v; g.mu.Unlock() }
func (g *collectableGauge) get() float64  { g.mu.Lock(); defer g.mu.Unlock(); return g.val }

// collectableCounter records Add/Inc calls for test assertions.
type collectableCounter struct {
	mu  sync.Mutex
	val float64
}

func (c *collectableCounter) Inc()          { c.mu.Lock(); c.val++; c.mu.Unlock() }
func (c *collectableCounter) Add(v float64) { c.mu.Lock(); c.val += v; c.mu.Unlock() }
func (c *collectableCounter) get() float64  { c.mu.Lock(); defer c.mu.Unlock(); return c.val }

func metricLabelKey(labels ...string) string {
	return strings.Join(labels, "\x00")
}

// collectableGaugeVec records per-label gauge values.
type collectableGaugeVec struct {
	mu     sync.Mutex
	gauges map[string]*collectableGauge
}

func newCollectableGaugeVec() *collectableGaugeVec {
	return &collectableGaugeVec{gauges: make(map[string]*collectableGauge)}
}

func (v *collectableGaugeVec) With(labels ...string) metrics.Gauge {
	key := metricLabelKey(labels...)
	v.mu.Lock()
	defer v.mu.Unlock()
	g, ok := v.gauges[key]
	if !ok {
		g = &collectableGauge{}
		v.gauges[key] = g
	}
	return g
}

func (v *collectableGaugeVec) Delete(labels ...string) bool {
	key := metricLabelKey(labels...)
	v.mu.Lock()
	defer v.mu.Unlock()
	_, ok := v.gauges[key]
	delete(v.gauges, key)
	return ok
}

func (v *collectableGaugeVec) get(labels ...string) float64 {
	key := metricLabelKey(labels...)
	v.mu.Lock()
	defer v.mu.Unlock()
	g, ok := v.gauges[key]
	if !ok {
		return 0
	}
	return g.get()
}

func (v *collectableGaugeVec) has(labels ...string) bool {
	key := metricLabelKey(labels...)
	v.mu.Lock()
	defer v.mu.Unlock()
	_, ok := v.gauges[key]
	return ok
}

func (v *collectableGaugeVec) count() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return len(v.gauges)
}

// collectableCounterVec records per-label counter values.
type collectableCounterVec struct {
	mu       sync.Mutex
	counters map[string]*collectableCounter
}

func newCollectableCounterVec() *collectableCounterVec {
	return &collectableCounterVec{counters: make(map[string]*collectableCounter)}
}

func (v *collectableCounterVec) With(labels ...string) metrics.Counter {
	key := metricLabelKey(labels...)
	v.mu.Lock()
	defer v.mu.Unlock()
	c, ok := v.counters[key]
	if !ok {
		c = &collectableCounter{}
		v.counters[key] = c
	}
	return c
}

func (v *collectableCounterVec) Delete(labels ...string) bool {
	key := metricLabelKey(labels...)
	v.mu.Lock()
	defer v.mu.Unlock()
	_, ok := v.counters[key]
	delete(v.counters, key)
	return ok
}

func (v *collectableCounterVec) get(labels ...string) float64 {
	key := metricLabelKey(labels...)
	v.mu.Lock()
	defer v.mu.Unlock()
	c, ok := v.counters[key]
	if !ok {
		return 0
	}
	return c.get()
}

func (v *collectableCounterVec) has(labels ...string) bool {
	key := metricLabelKey(labels...)
	v.mu.Lock()
	defer v.mu.Unlock()
	_, ok := v.counters[key]
	return ok
}

// testRegistry returns collectable metrics for assertions.
type testRegistry struct {
	gauges      map[string]*collectableGauge
	counters    map[string]*collectableCounter
	gaugeVecs   map[string]*collectableGaugeVec
	counterVecs map[string]*collectableCounterVec
	labelNames  map[string][]string
}

func newTestRegistry() *testRegistry {
	return &testRegistry{
		gauges:      make(map[string]*collectableGauge),
		counters:    make(map[string]*collectableCounter),
		gaugeVecs:   make(map[string]*collectableGaugeVec),
		counterVecs: make(map[string]*collectableCounterVec),
		labelNames:  make(map[string][]string),
	}
}

func (r *testRegistry) Counter(name, _ string) metrics.Counter {
	c := &collectableCounter{}
	r.counters[name] = c
	return c
}

func (r *testRegistry) Gauge(name, _ string) metrics.Gauge {
	g := &collectableGauge{}
	r.gauges[name] = g
	return g
}

func (r *testRegistry) CounterVec(name, _ string, labels []string) metrics.CounterVec {
	v := newCollectableCounterVec()
	r.counterVecs[name] = v
	r.labelNames[name] = slices.Clone(labels)
	return v
}

func (r *testRegistry) GaugeVec(name, _ string, labels []string) metrics.GaugeVec {
	v := newCollectableGaugeVec()
	r.gaugeVecs[name] = v
	r.labelNames[name] = slices.Clone(labels)
	return v
}

func (r *testRegistry) Histogram(_, _ string, _ []float64) metrics.Histogram { return nil }
func (r *testRegistry) HistogramVec(_, _ string, _ []float64, _ []string) metrics.HistogramVec {
	return nil
}

// VALIDATES: AC-1 — stats client connected to stats socket.
// VALIDATES: AC-2 — poll timer fires, reads InterfaceStats/NodeStats/SystemStats.
// PREVENTS: stats poller not calling provider methods.
func TestStatsPollerRun(t *testing.T) {
	provider := &mockStatsProvider{
		iface: api.InterfaceStats{
			Interfaces: []api.InterfaceCounters{
				{InterfaceName: "eth0", Rx: api.InterfaceCounterCombined{Packets: 100, Bytes: 5000}},
			},
		},
		sys: api.SystemStats{VectorRate: 42},
	}

	reg := newTestRegistry()
	m := newVPPMetrics(reg)
	poller := newStatsPoller(provider, m, time.Millisecond*50)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	polled := provider.notifyPolls()
	go poller.run(ctx)

	// Wait for at least one poll cycle.
	waitPolls(t, polled, 1)
	cancel()

	provider.mu.Lock()
	calls := provider.calls
	provider.mu.Unlock()

	if calls < 1 {
		t.Fatalf("expected at least 1 poll call, got %d", calls)
	}
}

// VALIDATES: AC-3 — ze_vpp_interface_rx_packets counter present per interface.
// VALIDATES: AC-4 — ze_vpp_interface_tx_bytes counter present per interface.
// VALIDATES: AC-5 — ze_vpp_interface_drops counter present per interface.
// PREVENTS: interface metrics not converted from VPP stats.
func TestInterfaceStatsToMetrics(t *testing.T) {
	provider := &mockStatsProvider{
		iface: api.InterfaceStats{
			Interfaces: []api.InterfaceCounters{
				{
					InterfaceName: "GigE0/0/0",
					Rx:            api.InterfaceCounterCombined{Packets: 1000, Bytes: 64000},
					Tx:            api.InterfaceCounterCombined{Packets: 500, Bytes: 32000},
					Drops:         7,
					RxErrors:      3,
					TxErrors:      1,
				},
				{
					InterfaceName: "local0",
					Rx:            api.InterfaceCounterCombined{Packets: 0, Bytes: 0},
					Tx:            api.InterfaceCounterCombined{Packets: 0, Bytes: 0},
					Drops:         0,
				},
			},
		},
	}

	reg := newTestRegistry()
	m := newVPPMetrics(reg)
	poller := newStatsPoller(provider, m, time.Millisecond*50)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	polled := provider.notifyPolls()
	go poller.run(ctx)
	waitPolls(t, polled, 2) // first signal proves the initial poll completed.
	cancel()

	// Check per-interface metrics via GaugeVec.
	rxPkts := reg.counterVecs["ze_vpp_interface_rx_packets"]
	if rxPkts == nil {
		t.Fatal("ze_vpp_interface_rx_packets not registered")
	}
	if got := rxPkts.get("GigE0/0/0"); got != 1000 {
		t.Errorf("rx_packets for GigE0/0/0: got %v, want 1000", got)
	}

	txBytes := reg.counterVecs["ze_vpp_interface_tx_bytes"]
	if txBytes == nil {
		t.Fatal("ze_vpp_interface_tx_bytes not registered")
	}
	if got := txBytes.get("GigE0/0/0"); got != 32000 {
		t.Errorf("tx_bytes for GigE0/0/0: got %v, want 32000", got)
	}

	drops := reg.counterVecs["ze_vpp_interface_drops"]
	if drops == nil {
		t.Fatal("ze_vpp_interface_drops not registered")
	}
	if got := drops.get("GigE0/0/0"); got != 7 {
		t.Errorf("drops for GigE0/0/0: got %v, want 7", got)
	}

	rxErrs := reg.counterVecs["ze_vpp_interface_rx_errors"]
	if rxErrs == nil {
		t.Fatal("ze_vpp_interface_rx_errors not registered")
	}
	if got := rxErrs.get("GigE0/0/0"); got != 3 {
		t.Errorf("rx_errors for GigE0/0/0: got %v, want 3", got)
	}

	txErrs := reg.counterVecs["ze_vpp_interface_tx_errors"]
	if txErrs == nil {
		t.Fatal("ze_vpp_interface_tx_errors not registered")
	}
	if got := txErrs.get("GigE0/0/0"); got != 1 {
		t.Errorf("tx_errors for GigE0/0/0: got %v, want 1", got)
	}

	// Verify second interface (local0) has zero counters.
	if got := rxPkts.get("local0"); got != 0 {
		t.Errorf("rx_packets for local0: got %v, want 0", got)
	}
}

// VALIDATES: AC-6 — ze_vpp_node_clocks gauge present per graph node.
// VALIDATES: AC-7 — ze_vpp_node_vectors gauge present per graph node.
// PREVENTS: node metrics not extracted from VPP stats.
func TestNodeStatsToMetrics(t *testing.T) {
	provider := &mockStatsProvider{
		node: api.NodeStats{
			Nodes: []api.NodeCounters{
				{NodeName: "ip4-input", Clocks: 9999, Vectors: 5000, Calls: 100},
				{NodeName: "ip4-lookup", Clocks: 3000, Vectors: 2000, Calls: 50},
			},
		},
	}

	reg := newTestRegistry()
	m := newVPPMetrics(reg)
	poller := newStatsPoller(provider, m, time.Millisecond*50)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	polled := provider.notifyPolls()
	go poller.run(ctx)
	waitPolls(t, polled, 2) // first signal proves the initial poll completed.
	cancel()

	clocks := reg.gaugeVecs["ze_vpp_node_clocks"]
	if clocks == nil {
		t.Fatal("ze_vpp_node_clocks not registered")
	}
	if got := clocks.get("ip4-input"); got != 9999 {
		t.Errorf("node clocks for ip4-input: got %v, want 9999", got)
	}

	vectors := reg.gaugeVecs["ze_vpp_node_vectors"]
	if vectors == nil {
		t.Fatal("ze_vpp_node_vectors not registered")
	}
	if got := vectors.get("ip4-lookup"); got != 2000 {
		t.Errorf("node vectors for ip4-lookup: got %v, want 2000", got)
	}

	calls := reg.gaugeVecs["ze_vpp_node_calls"]
	if calls == nil {
		t.Fatal("ze_vpp_node_calls not registered")
	}
	if got := calls.get("ip4-input"); got != 100 {
		t.Errorf("node calls for ip4-input: got %v, want 100", got)
	}
}

// VALIDATES: AC-8 — ze_vpp_system_vector_rate gauge present.
// PREVENTS: system metrics not read from VPP stats.
func TestSystemStatsToMetrics(t *testing.T) {
	provider := &mockStatsProvider{
		sys: api.SystemStats{
			VectorRate: 1500,
			InputRate:  800,
		},
	}

	reg := newTestRegistry()
	m := newVPPMetrics(reg)
	poller := newStatsPoller(provider, m, time.Millisecond*50)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	polled := provider.notifyPolls()
	go poller.run(ctx)
	waitPolls(t, polled, 2) // first signal proves the initial poll completed.
	cancel()

	vectorRate := reg.gauges["ze_vpp_system_vector_rate"]
	if vectorRate == nil {
		t.Fatal("ze_vpp_system_vector_rate not registered")
	}
	if got := vectorRate.get(); got != 1500 {
		t.Errorf("vector_rate: got %v, want 1500", got)
	}

	inputRate := reg.gauges["ze_vpp_system_input_rate"]
	if inputRate == nil {
		t.Fatal("ze_vpp_system_input_rate not registered")
	}
	if got := inputRate.get(); got != 800 {
		t.Errorf("input_rate: got %v, want 800", got)
	}
}

// VALIDATES: AC-12 — poll frequency matches config.
// PREVENTS: poll interval not respected.
func TestStatsPollInterval(t *testing.T) {
	provider := &mockStatsProvider{}

	reg := newTestRegistry()
	m := newVPPMetrics(reg)

	// Use 100ms interval, check that 3 polls happen within ~350ms.
	poller := newStatsPoller(provider, m, time.Millisecond*100)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go poller.run(ctx)
	time.Sleep(time.Millisecond * 350)
	cancel()

	provider.mu.Lock()
	calls := provider.calls
	provider.mu.Unlock()

	// With 100ms interval and 350ms wait, expect 3-4 calls.
	if calls < 3 || calls > 5 {
		t.Errorf("expected 3-5 poll calls in 350ms at 100ms interval, got %d", calls)
	}
}

// VALIDATES: AC-13 — ze_vpp_stats_up gauge is 1 when connected.
// VALIDATES: AC-14 — ze_vpp_stats_up gauge is 0 when disconnected.
// PREVENTS: stats_up gauge not tracking connection state.
func TestStatsUpGauge(t *testing.T) {
	provider := &mockStatsProvider{}

	reg := newTestRegistry()
	m := newVPPMetrics(reg)
	poller := newStatsPoller(provider, m, time.Millisecond*50)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	polled := provider.notifyPolls()
	go poller.run(ctx)
	waitPolls(t, polled, 2) // first signal proves the initial poll completed.

	statsUp := reg.gauges["ze_vpp_stats_up"]
	if statsUp == nil {
		t.Fatal("ze_vpp_stats_up not registered")
	}
	if got := statsUp.get(); got != 1 {
		t.Errorf("stats_up while connected: got %v, want 1", got)
	}

	// Simulate disconnect by setting error.
	provider.mu.Lock()
	provider.err = api.VPPApiError(1)
	base := provider.calls
	provider.mu.Unlock()

	waitPollAfterChange(t, polled, base)

	if got := statsUp.get(); got != 0 {
		t.Errorf("stats_up while disconnected: got %v, want 0", got)
	}
	cancel()
}

// VALIDATES: AC-3 — counter delta correct across multiple polls and VPP restart.
// PREVENTS: counters double-counting or losing data on VPP counter reset.
func TestInterfaceCounterDelta(t *testing.T) {
	provider := &mockStatsProvider{
		iface: api.InterfaceStats{
			Interfaces: []api.InterfaceCounters{
				{InterfaceName: "eth0", Rx: api.InterfaceCounterCombined{Packets: 100}},
			},
		},
	}

	reg := newTestRegistry()
	m := newVPPMetrics(reg)
	poller := newStatsPoller(provider, m, time.Millisecond*50)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	polled := provider.notifyPolls()
	go poller.run(ctx)
	waitPolls(t, polled, 2) // first signal proves the initial poll completed.

	rxPkts := reg.counterVecs["ze_vpp_interface_rx_packets"]
	if rxPkts == nil {
		t.Fatal("ze_vpp_interface_rx_packets not registered")
	}
	got1 := rxPkts.get("eth0")
	if got1 != 100 {
		t.Fatalf("first poll rx_packets: got %v, want 100", got1)
	}

	// Simulate counter increment (200 total = +100 delta).
	provider.mu.Lock()
	provider.iface = api.InterfaceStats{
		Interfaces: []api.InterfaceCounters{
			{InterfaceName: "eth0", Rx: api.InterfaceCounterCombined{Packets: 200}},
		},
	}
	base := provider.calls
	provider.mu.Unlock()
	waitPollAfterChange(t, polled, base)

	got2 := rxPkts.get("eth0")
	if got2 != 200 {
		t.Errorf("second poll rx_packets: got %v, want 200 (100 + 100 delta)", got2)
	}

	// Simulate VPP restart: counter resets to 50 (less than previous 200).
	provider.mu.Lock()
	provider.iface = api.InterfaceStats{
		Interfaces: []api.InterfaceCounters{
			{InterfaceName: "eth0", Rx: api.InterfaceCounterCombined{Packets: 50}},
		},
	}
	base = provider.calls
	provider.mu.Unlock()
	waitPollAfterChange(t, polled, base)

	got3 := rxPkts.get("eth0")
	if got3 != 250 {
		t.Errorf("after counter reset rx_packets: got %v, want 250 (200 + 50 post-reset)", got3)
	}
	cancel()
}

// VALIDATES: AC-11 — stats client reconnects, metrics resume after recovery.
// PREVENTS: stats poller not recovering after transient VPP failure.
func TestStatsReconnect(t *testing.T) {
	provider := &mockStatsProvider{
		sys: api.SystemStats{VectorRate: 100},
	}

	reg := newTestRegistry()
	m := newVPPMetrics(reg)
	poller := newStatsPoller(provider, m, time.Millisecond*50)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	polled := provider.notifyPolls()
	go poller.run(ctx)
	waitPolls(t, polled, 2) // first signal proves the initial poll completed.

	// Stats should be up.
	statsUp := reg.gauges["ze_vpp_stats_up"]
	if statsUp == nil {
		t.Fatal("ze_vpp_stats_up not registered")
	}
	if got := statsUp.get(); got != 1 {
		t.Fatalf("stats_up initially: got %v, want 1", got)
	}

	// Simulate VPP crash.
	provider.mu.Lock()
	provider.err = api.VPPApiError(1)
	base := provider.calls
	provider.mu.Unlock()
	waitPollAfterChange(t, polled, base)

	if got := statsUp.get(); got != 0 {
		t.Errorf("stats_up during error: got %v, want 0", got)
	}

	// Simulate VPP recovery.
	provider.mu.Lock()
	provider.err = nil
	provider.sys = api.SystemStats{VectorRate: 200}
	base = provider.calls
	provider.mu.Unlock()
	waitPollAfterChange(t, polled, base)

	if got := statsUp.get(); got != 1 {
		t.Errorf("stats_up after recovery: got %v, want 1", got)
	}

	vectorRate := reg.gauges["ze_vpp_system_vector_rate"]
	if got := vectorRate.get(); got != 200 {
		t.Errorf("vector_rate after recovery: got %v, want 200", got)
	}
	cancel()
}

func fullMockStatsProvider() *mockStatsProvider {
	return &mockStatsProvider{
		iface: api.InterfaceStats{
			Interfaces: []api.InterfaceCounters{
				{
					InterfaceName: testIfaceEth0,
					Rx:            api.InterfaceCounterCombined{Packets: 42, Bytes: 4200},
					Tx:            api.InterfaceCounterCombined{Packets: 21, Bytes: 2100},
					Drops:         2,
					RxErrors:      1,
					TxErrors:      1,
				},
			},
		},
		node: api.NodeStats{
			Nodes: []api.NodeCounters{
				{NodeName: testNodeIP4Input, Clocks: 1000, Vectors: 50, Calls: 10},
			},
		},
		sys: api.SystemStats{
			VectorRate:          12,
			InputRate:           34,
			NumWorkerThreads:    2,
			VectorRatePerWorker: []uint64{5, 11, 17},
		},
		errStats: api.ErrorStats{
			Errors: []api.ErrorCounter{
				{CounterName: "/err/ip4-input/" + testErrorReason, Values: []uint64{3, 4}},
			},
		},
		bufStats: api.BufferStats{
			Buffer: map[string]api.BufferPool{
				testPoolDefault: {PoolName: testPoolDefault, Cached: 100, Used: 200, Available: 700},
			},
		},
		memStats: api.MemoryStats{
			Main: map[int]api.MemoryCounters{
				0: {Total: 4096, Used: 1024, Free: 3072},
			},
			Stat: map[int]api.MemoryCounters{
				0: {Total: 2048, Used: 512, Free: 1536},
			},
		},
	}
}

// VALIDATES: AC-1 -- default 6 groups exported, all 13 legacy ze_vpp_* metric
// names/types/labels preserved unchanged, and opt-in workers excluded by default.
// PREVENTS: renaming legacy metrics, missing default groups, or emitting opt-in
// workers series under default configuration.
func TestPollDefaultGroupsAndExistingNamesPreserved(t *testing.T) {
	// Verify statGroupRegistry matches canonical allStatGroups and defaultStatGroups.
	gotNames := make([]string, 0, len(statGroupRegistry))
	gotDefaults := make([]string, 0, len(statGroupRegistry))
	for _, def := range statGroupRegistry {
		gotNames = append(gotNames, def.name)
		if def.defaultEnabled {
			gotDefaults = append(gotDefaults, def.name)
		}
	}
	if !slices.Equal(gotNames, allStatGroups) {
		t.Fatalf("statGroupRegistry order = %v, want %v", gotNames, allStatGroups)
	}
	if !slices.Equal(gotDefaults, defaultStatGroups) {
		t.Fatalf("statGroupRegistry defaults = %v, want %v", gotDefaults, defaultStatGroups)
	}

	reg := newTestRegistry()
	m := newVPPMetrics(reg)

	// Verify all 13 existing metric names, types, and label names byte-for-byte.
	legacyCounterVecs := []string{
		testMetricIfaceRxPackets,
		"ze_vpp_interface_tx_packets",
		"ze_vpp_interface_rx_bytes",
		"ze_vpp_interface_tx_bytes",
		"ze_vpp_interface_drops",
		"ze_vpp_interface_rx_errors",
		"ze_vpp_interface_tx_errors",
	}
	for _, name := range legacyCounterVecs {
		if reg.counterVecs[name] == nil {
			t.Fatalf("missing legacy CounterVec %q", name)
		}
		if !slices.Equal(reg.labelNames[name], []string{metricLabelInterface}) {
			t.Errorf("labels for %q = %v, want [%s]", name, reg.labelNames[name], metricLabelInterface)
		}
	}
	legacyNodeGaugeVecs := []string{
		testMetricNodeClocks,
		"ze_vpp_node_vectors",
		"ze_vpp_node_calls",
	}
	for _, name := range legacyNodeGaugeVecs {
		if reg.gaugeVecs[name] == nil {
			t.Fatalf("missing legacy GaugeVec %q", name)
		}
		if !slices.Equal(reg.labelNames[name], []string{metricLabelNode}) {
			t.Errorf("labels for %q = %v, want [%s]", name, reg.labelNames[name], metricLabelNode)
		}
	}
	for _, name := range []string{testMetricSysVectorRate, "ze_vpp_system_input_rate", testMetricStatsUp} {
		if reg.gauges[name] == nil {
			t.Fatalf("missing legacy Gauge %q", name)
		}
	}

	provider := fullMockStatsProvider()
	poller := newStatsPoller(provider, m, time.Second)
	poller.poll()

	if got := reg.gauges[testMetricStatsUp].get(); got != 1 {
		t.Errorf("ze_vpp_stats_up = %v, want 1", got)
	}
	groupUp := reg.gaugeVecs[testMetricStatsGroupUp]
	for _, name := range defaultStatGroups {
		if !groupUp.has(name) || groupUp.get(name) != 1 {
			t.Errorf("ze_vpp_stats_group_up{%s} = (present=%v, val=%v), want (true, 1)", name, groupUp.has(name), groupUp.get(name))
		}
	}
	if groupUp.has(StatGroupWorkers) {
		t.Error("opt-in workers group emitted ze_vpp_stats_group_up by default")
	}
	if reg.gaugeVecs[testMetricWorkerVectorRate].count() != 0 {
		t.Error("opt-in workers group emitted ze_vpp_worker_vector_rate by default")
	}

	if got := reg.counterVecs[testMetricIfaceRxPackets].get(testIfaceEth0); got != 42 {
		t.Errorf("iface rx packets = %v, want 42", got)
	}
	if got := reg.gaugeVecs[testMetricNodeClocks].get(testNodeIP4Input); got != 1000 {
		t.Errorf("node clocks = %v, want 1000", got)
	}
	if got := reg.gaugeVecs[testMetricErrorCountTotal].get(testNodeIP4Input, testErrorReason); got != 7 {
		t.Errorf("error count total = %v, want 7", got)
	}
	if got := reg.gaugeVecs[testMetricBufferPoolCached].get(testPoolDefault); got != 100 {
		t.Errorf("buffer pool cached = %v, want 100", got)
	}
	if got := reg.gaugeVecs[testMetricMemoryHeapTotal].get(memoryHeapMain); got != 4096 {
		t.Errorf("memory main total = %v, want 4096", got)
	}
	if got := reg.gaugeVecs[testMetricMemoryHeapUsed].get(memoryHeapStatSegment); got != 512 {
		t.Errorf("memory stat-segment used = %v, want 512", got)
	}
}

// VALIDATES: AC-2 -- selecting specific groups replaces the default set, opt-in
// workers exports per-worker rates sharing one GetSystemStats call with system,
// and hot-reloading removes disabled group series.
// PREVENTS: polling unselected groups, duplicate GetSystemStats calls per tick,
// or stale series surviving after group disable.
func TestPollSelectedGroupsReplaceDefaults(t *testing.T) {
	provider := fullMockStatsProvider()
	reg := newTestRegistry()
	m := newVPPMetrics(reg)

	poller := newStatsPollerWithSettings(provider, m, StatsSettings{
		SocketPath:     defaultVPPStatsSocket,
		PollInterval:   15,
		Groups:         []string{StatGroupInterfaces, StatGroupErrors},
		GroupsExplicit: true,
	}, time.Second)
	poller.poll()

	groupUp := reg.gaugeVecs[testMetricStatsGroupUp]
	if !groupUp.has(StatGroupInterfaces) || groupUp.get(StatGroupInterfaces) != 1 {
		t.Errorf("expected interfaces group_up=1")
	}
	if !groupUp.has(StatGroupErrors) || groupUp.get(StatGroupErrors) != 1 {
		t.Errorf("expected errors group_up=1")
	}
	for _, disabled := range []string{StatGroupNodes, StatGroupSystem, StatGroupBufferPools, StatGroupMemory, StatGroupWorkers} {
		if groupUp.has(disabled) {
			t.Errorf("disabled group %q emitted ze_vpp_stats_group_up", disabled)
		}
	}
	if reg.gaugeVecs[testMetricNodeClocks].count() != 0 {
		t.Error("unselected nodes group emitted metrics")
	}
	if reg.gaugeVecs[testMetricBufferPoolCached].count() != 0 {
		t.Error("unselected buffer-pools group emitted metrics")
	}
	if reg.gaugeVecs[testMetricMemoryHeapTotal].count() != 0 {
		t.Error("unselected memory group emitted metrics")
	}
	if provider.nodeCalls != 0 || provider.sysCalls != 0 || provider.bufCalls != 0 || provider.memCalls != 0 {
		t.Errorf("unselected groups were polled: node=%d sys=%d buf=%d mem=%d",
			provider.nodeCalls, provider.sysCalls, provider.bufCalls, provider.memCalls)
	}

	// Switch to system + workers: verify workers exports 0,1,2 with ONE GetSystemStats call,
	// and previously enabled interfaces/errors series are deleted.
	poller.UpdateSettings(StatsSettings{
		SocketPath:     defaultVPPStatsSocket,
		PollInterval:   10,
		Groups:         []string{StatGroupSystem, StatGroupWorkers},
		GroupsExplicit: true,
	})
	poller.poll()

	if provider.sysCalls != 1 {
		t.Fatalf("expected exactly 1 GetSystemStats call shared by system+workers, got %d", provider.sysCalls)
	}
	if groupUp.has(StatGroupInterfaces) || groupUp.has(StatGroupErrors) {
		t.Error("disabled interfaces/errors retained ze_vpp_stats_group_up")
	}
	if reg.counterVecs[testMetricIfaceRxPackets].has(testIfaceEth0) {
		t.Error("disabled interfaces retained labeled series")
	}
	if reg.gaugeVecs[testMetricErrorCountTotal].count() != 0 {
		t.Error("disabled errors retained labeled series")
	}
	workers := reg.gaugeVecs[testMetricWorkerVectorRate]
	for idx, want := range []float64{5, 11, 17} {
		label := string(rune('0' + idx))
		if !workers.has(label) || workers.get(label) != want {
			t.Errorf("worker %s rate = (present=%v, val=%v), want (true, %v)", label, workers.has(label), workers.get(label), want)
		}
	}
	if !groupUp.has(StatGroupWorkers) || groupUp.get(StatGroupWorkers) != 1 {
		t.Error("enabled workers group did not set group_up=1")
	}
}

// VALIDATES: AC-4 -- single group failure sets its ze_vpp_stats_group_up=0,
// clears its stale labeled series, leaves all other enabled groups updating
// with ze_vpp_stats_up=1; failing all enabled groups sets ze_vpp_stats_up=0.
// PREVENTS: early return in poll starving healthy groups or leaving stale
// metrics behind on group error.
func TestPollGroupFailureIsolated(t *testing.T) {
	provider := fullMockStatsProvider()
	reg := newTestRegistry()
	m := newVPPMetrics(reg)
	poller := newStatsPoller(provider, m, time.Second)

	// Poll 1: all 6 default groups healthy.
	poller.poll()
	if !reg.gaugeVecs[testMetricErrorCountTotal].has(testNodeIP4Input, testErrorReason) {
		t.Fatal("expected initial error metric to be populated")
	}

	// Poll 2: inject failure in errors group only; advance interface & buffer counters.
	provider.errErr = errors.New("error directory busy")
	provider.iface.Interfaces[0].Rx.Packets = 100
	provider.bufStats.Buffer[testPoolDefault] = api.BufferPool{
		PoolName: testPoolDefault, Cached: 150, Used: 250, Available: 600,
	}
	poller.poll()

	groupUp := reg.gaugeVecs[testMetricStatsGroupUp]
	if !groupUp.has(StatGroupErrors) || groupUp.get(StatGroupErrors) != 0 {
		t.Errorf("failing errors group_up = (present=%v, val=%v), want (true, 0)", groupUp.has(StatGroupErrors), groupUp.get(StatGroupErrors))
	}
	if reg.gaugeVecs[testMetricErrorCountTotal].count() != 0 {
		t.Error("failing errors group did not clear stale labeled series")
	}
	if got := reg.gauges[testMetricStatsUp].get(); got != 1 {
		t.Errorf("ze_vpp_stats_up = %v, want 1 while other enabled groups succeed", got)
	}
	if got := reg.counterVecs[testMetricIfaceRxPackets].get(testIfaceEth0); got != 100 {
		t.Errorf("healthy interfaces did not update during errors failure: got %v, want 100", got)
	}
	if got := reg.gaugeVecs[testMetricBufferPoolCached].get(testPoolDefault); got != 150 {
		t.Errorf("healthy buffer-pools did not update during errors failure: got %v, want 150", got)
	}

	snap := poller.Snapshot()
	if !snap.Connected {
		t.Error("snapshot Connected = false while 5 of 6 groups succeeded")
	}
	var errGroup VPPStatGroupStatus
	for _, g := range snap.Groups {
		if g.Name == StatGroupErrors {
			errGroup = g
		}
	}
	if errGroup.State != statGroupStateError || !strings.Contains(errGroup.LastError, "error directory busy") {
		t.Errorf("errors snapshot = %+v, want state=error with error message", errGroup)
	}
	if _, err := time.Parse(time.RFC3339, errGroup.LastPoll); err != nil {
		t.Errorf("errors LastPoll %q is not RFC3339: %v", errGroup.LastPoll, err)
	}

	// Poll 3: fail ALL enabled groups -> ze_vpp_stats_up drops to 0 and Connected becomes false.
	provider.err = errors.New("statseg disconnected")
	poller.poll()
	if got := reg.gauges[testMetricStatsUp].get(); got != 0 {
		t.Errorf("ze_vpp_stats_up = %v, want 0 when all enabled groups fail", got)
	}
	if poller.Snapshot().Connected {
		t.Error("snapshot Connected = true when all enabled groups failed")
	}
}

// VALIDATES: AC-6 -- /err/<node>/<reason> parsing, multi-thread sum into
// ze_vpp_error_count_total{node,reason}, counter decrease/reset without panic,
// vanished series deletion, and safe skipping of malformed counter names.
// PREVENTS: panics on counter reset or malformed statseg names, wrong thread
// summation, or leaked series for vanished error counters.
func TestErrorGroupMetricsAndReset(t *testing.T) {
	const reasonSlash = "l2/bad vlan"
	provider := &mockStatsProvider{
		errStats: api.ErrorStats{
			Errors: []api.ErrorCounter{
				{CounterName: "/err/ip4-input/" + testErrorReason, Values: []uint64{10, 20, 5}},
				{CounterName: "/err/ip4-lookup/" + reasonSlash, Values: []uint64{7}},
				// Malformed entries must be skipped safely with no panic or empty labels.
				{CounterName: "", Values: []uint64{1}},
				{CounterName: "err/no-leading-slash/x", Values: []uint64{2}},
				{CounterName: "/err/", Values: []uint64{3}},
				{CounterName: "/err/onlynode", Values: []uint64{4}},
				{CounterName: "/err/ip4-input/", Values: []uint64{5}},
				{CounterName: "/err//empty-node", Values: []uint64{6}},
			},
		},
	}
	reg := newTestRegistry()
	m := newVPPMetrics(reg)
	poller := newStatsPollerWithSettings(provider, m, StatsSettings{
		Groups:         []string{StatGroupErrors},
		GroupsExplicit: true,
	}, time.Second)

	// Poll 1: sums values across worker threads and skips malformed entries.
	poller.poll()
	errVec := reg.gaugeVecs[testMetricErrorCountTotal]
	if errVec.count() != 2 {
		t.Fatalf("error series count = %d, want 2 (malformed entries must be skipped)", errVec.count())
	}
	if got := errVec.get(testNodeIP4Input, testErrorReason); got != 35 {
		t.Errorf("poll 1 %s/%s = %v, want 35", testNodeIP4Input, testErrorReason, got)
	}
	if got := errVec.get(testNodeIP4Lookup, reasonSlash); got != 7 {
		t.Errorf("poll 1 %s/%s = %v, want 7", testNodeIP4Lookup, reasonSlash, got)
	}

	// Poll 2: VPP restart/counter reset lowers value from 35 to 4 without panic,
	// and second error counter vanishes so its series is deleted.
	provider.errStats = api.ErrorStats{
		Errors: []api.ErrorCounter{
			{CounterName: "/err/ip4-input/" + testErrorReason, Values: []uint64{1, 3}},
		},
	}
	poller.poll()
	if got := errVec.get(testNodeIP4Input, testErrorReason); got != 4 {
		t.Errorf("poll 2 after reset = %v, want 4", got)
	}
	if errVec.has(testNodeIP4Lookup, reasonSlash) {
		t.Error("vanished error counter series was not deleted")
	}
}

// VALIDATES: buffer-pools and memory group metrics, multi-heap summation, and
// stale series cleanup when pools or heaps vanish.
// PREVENTS: missing buffer/memory metrics or leaked series for vanished pools
// or heaps.
func TestBufferPoolAndMemoryGroupMetrics(t *testing.T) {
	const poolSecondary = "numa-1"
	provider := &mockStatsProvider{
		bufStats: api.BufferStats{
			Buffer: map[string]api.BufferPool{
				testPoolDefault: {PoolName: testPoolDefault, Cached: 10, Used: 20, Available: 30},
				poolSecondary:   {PoolName: "", Cached: 4, Used: 5, Available: 6},
			},
		},
		memStats: api.MemoryStats{
			Main: map[int]api.MemoryCounters{
				0: {Total: 1000, Used: 400, Free: 600},
				1: {Total: 2000, Used: 500, Free: 1500},
			},
			Stat: map[int]api.MemoryCounters{
				0: {Total: 800, Used: 200, Free: 600},
			},
		},
	}
	reg := newTestRegistry()
	m := newVPPMetrics(reg)
	poller := newStatsPollerWithSettings(provider, m, StatsSettings{
		Groups:         []string{StatGroupBufferPools, StatGroupMemory},
		GroupsExplicit: true,
	}, time.Second)

	poller.poll()

	cached := reg.gaugeVecs[testMetricBufferPoolCached]
	used := reg.gaugeVecs[testMetricBufferPoolUsed]
	avail := reg.gaugeVecs[testMetricBufferPoolAvailable]
	if cached.get(testPoolDefault) != 10 || used.get(testPoolDefault) != 20 || avail.get(testPoolDefault) != 30 {
		t.Errorf("default pool = (%v, %v, %v), want (10, 20, 30)",
			cached.get(testPoolDefault), used.get(testPoolDefault), avail.get(testPoolDefault))
	}
	if cached.get(poolSecondary) != 4 || used.get(poolSecondary) != 5 || avail.get(poolSecondary) != 6 {
		t.Errorf("secondary pool (map key fallback) = (%v, %v, %v), want (4, 5, 6)",
			cached.get(poolSecondary), used.get(poolSecondary), avail.get(poolSecondary))
	}

	memTotal := reg.gaugeVecs[testMetricMemoryHeapTotal]
	memUsed := reg.gaugeVecs[testMetricMemoryHeapUsed]
	memFree := reg.gaugeVecs[testMetricMemoryHeapFree]
	if memTotal.get(memoryHeapMain) != 3000 || memUsed.get(memoryHeapMain) != 900 || memFree.get(memoryHeapMain) != 2100 {
		t.Errorf("main heap = (%v, %v, %v), want (3000, 900, 2100)",
			memTotal.get(memoryHeapMain), memUsed.get(memoryHeapMain), memFree.get(memoryHeapMain))
	}
	if memTotal.get(memoryHeapStatSegment) != 800 || memUsed.get(memoryHeapStatSegment) != 200 || memFree.get(memoryHeapStatSegment) != 600 {
		t.Errorf("stat-segment heap = (%v, %v, %v), want (800, 200, 600)",
			memTotal.get(memoryHeapStatSegment), memUsed.get(memoryHeapStatSegment), memFree.get(memoryHeapStatSegment))
	}

	// Poll 2: drop secondary pool and main heap while updating stat-segment heap.
	provider.bufStats = api.BufferStats{
		Buffer: map[string]api.BufferPool{
			testPoolDefault: {PoolName: testPoolDefault, Cached: 11, Used: 21, Available: 31},
		},
	}
	provider.memStats = api.MemoryStats{
		Stat: map[int]api.MemoryCounters{
			0: {Total: 3000, Used: 700, Free: 2300},
			1: {Total: 2000, Used: 500, Free: 1500},
		},
	}
	poller.poll()

	if cached.has(poolSecondary) || used.has(poolSecondary) || avail.has(poolSecondary) {
		t.Error("vanished buffer pool series was not deleted")
	}
	if memTotal.has(memoryHeapMain) || memUsed.has(memoryHeapMain) || memFree.has(memoryHeapMain) {
		t.Error("vanished main heap series was not deleted")
	}
	if memTotal.get(memoryHeapStatSegment) != 5000 || memUsed.get(memoryHeapStatSegment) != 1200 || memFree.get(memoryHeapStatSegment) != 3800 {
		t.Errorf("stat-segment updated heap = (%v, %v, %v), want (5000, 1200, 3800)",
			memTotal.get(memoryHeapStatSegment), memUsed.get(memoryHeapStatSegment), memFree.get(memoryHeapStatSegment))
	}
}

// VALIDATES: AC-3 / A-1 -- when per-node-counters is false and VPP returns 0
// node entries, nodes group reports state="empty" while group_up=1 and stats_up=1.
// PREVENTS: falsely reporting nodes as error or stats_up=0 when VPP has
// per-node-counters off by default.
func TestPollNodesEmptyStateWithoutPerNodeCounters(t *testing.T) {
	provider := &mockStatsProvider{
		node: api.NodeStats{Nodes: nil},
	}
	reg := newTestRegistry()
	m := newVPPMetrics(reg)
	poller := newStatsPollerWithSettings(provider, m, StatsSettings{
		Groups:          []string{StatGroupNodes},
		GroupsExplicit:  true,
		PerNodeCounters: false,
	}, time.Second)

	poller.poll()

	if got := reg.gaugeVecs[testMetricStatsGroupUp].get(StatGroupNodes); got != 1 {
		t.Errorf("nodes group_up = %v, want 1", got)
	}
	if got := reg.gauges[testMetricStatsUp].get(); got != 1 {
		t.Errorf("stats_up = %v, want 1", got)
	}
	snap := poller.Snapshot()
	var nodesStatus VPPStatGroupStatus
	for _, g := range snap.Groups {
		if g.Name == StatGroupNodes {
			nodesStatus = g
		}
	}
	if nodesStatus.State != statGroupStateEmpty {
		t.Errorf("nodes state = %q, want %q", nodesStatus.State, statGroupStateEmpty)
	}
	if nodesStatus.LastError != "" || nodesStatus.LastPoll == "" {
		t.Errorf("nodes snapshot = %+v, want empty last-error and populated last-poll", nodesStatus)
	}

	// When per-node-counters is true, empty Nodes reports state="ok" (not "empty").
	poller.UpdateSettings(StatsSettings{
		Groups:          []string{StatGroupNodes},
		GroupsExplicit:  true,
		PerNodeCounters: true,
	})
	poller.poll()
	for _, g := range poller.Snapshot().Groups {
		if g.Name == StatGroupNodes && g.State != statGroupStateOK {
			t.Errorf("nodes state with per-node-counters=true = %q, want %q", g.State, statGroupStateOK)
		}
	}
}
