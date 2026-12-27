package reactor

import (
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/metrics"
)

// --- Spy types for metrics testing ---
// These capture values so tests can inspect what updatePeriodicMetrics set.

type spyGauge struct {
	mu    sync.Mutex
	value float64
	set   bool
}

func (g *spyGauge) Set(v float64)  { g.mu.Lock(); g.value = v; g.set = true; g.mu.Unlock() }
func (g *spyGauge) Inc()           { g.mu.Lock(); g.value++; g.set = true; g.mu.Unlock() }
func (g *spyGauge) Dec()           { g.mu.Lock(); g.value--; g.set = true; g.mu.Unlock() }
func (g *spyGauge) Add(v float64)  { g.mu.Lock(); g.value += v; g.set = true; g.mu.Unlock() }
func (g *spyGauge) Value() float64 { g.mu.Lock(); defer g.mu.Unlock(); return g.value }
func (g *spyGauge) WasSet() bool   { g.mu.Lock(); defer g.mu.Unlock(); return g.set }

type spyCounter struct {
	mu    sync.Mutex
	value float64
}

func (c *spyCounter) Inc()           { c.mu.Lock(); c.value++; c.mu.Unlock() }
func (c *spyCounter) Add(v float64)  { c.mu.Lock(); c.value += v; c.mu.Unlock() }
func (c *spyCounter) Value() float64 { c.mu.Lock(); defer c.mu.Unlock(); return c.value }

type spyGaugeVec struct {
	mu         sync.Mutex
	labelNames []string
	gauges     map[string]*spyGauge
}

func newSpyGaugeVec(labelNames []string) *spyGaugeVec {
	return &spyGaugeVec{
		labelNames: slices.Clone(labelNames),
		gauges:     make(map[string]*spyGauge),
	}
}

func (v *spyGaugeVec) With(labels ...string) metrics.Gauge {
	key := strings.Join(labels, ",")
	v.mu.Lock()
	defer v.mu.Unlock()
	if g, ok := v.gauges[key]; ok {
		return g
	}
	g := &spyGauge{}
	v.gauges[key] = g
	return g
}

// Delete removes the series, as the Prometheus vector does, so a test can see
// that a moved label set left no stale series behind.
func (v *spyGaugeVec) Delete(labels ...string) bool {
	key := strings.Join(labels, ",")
	v.mu.Lock()
	defer v.mu.Unlock()
	_, ok := v.gauges[key]
	delete(v.gauges, key)
	return ok
}

func (v *spyGaugeVec) get(labels ...string) *spyGauge {
	key := strings.Join(labels, ",")
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.gauges[key]
}

type spyCounterVec struct {
	mu         sync.Mutex
	labelNames []string
	counters   map[string]*spyCounter
}

func newSpyCounterVec(labelNames []string) *spyCounterVec {
	return &spyCounterVec{
		labelNames: slices.Clone(labelNames),
		counters:   make(map[string]*spyCounter),
	}
}

func (v *spyCounterVec) With(labels ...string) metrics.Counter {
	key := strings.Join(labels, ",")
	v.mu.Lock()
	defer v.mu.Unlock()
	if c, ok := v.counters[key]; ok {
		return c
	}
	c := &spyCounter{}
	v.counters[key] = c
	return c
}

// Delete removes the series the labels name, and answers whether one was
// there. It used to discard its labels and answer true, which made every
// cleanup look successful: a caller that deleted the wrong label value, or
// none at all, produced exactly the same spy state as a correct one. A metric
// leak is invisible to a spy that cannot forget.
func (v *spyCounterVec) Delete(labels ...string) bool {
	key := strings.Join(labels, ",")
	v.mu.Lock()
	defer v.mu.Unlock()
	if _, ok := v.counters[key]; !ok {
		return false
	}
	delete(v.counters, key)
	return true
}

// labelSets answers every series the vec currently holds, as the label slices
// they were created with.
func (v *spyCounterVec) labelSets() [][]string {
	v.mu.Lock()
	defer v.mu.Unlock()
	sets := make([][]string, 0, len(v.counters))
	for key := range v.counters {
		sets = append(sets, strings.Split(key, ","))
	}
	return sets
}

func (v *spyCounterVec) get(labels ...string) *spyCounter {
	key := strings.Join(labels, ",")
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.counters[key]
}

type spyRegistry struct {
	mu          sync.Mutex
	gauges      map[string]*spyGauge
	counters    map[string]*spyCounter
	gaugeVecs   map[string]*spyGaugeVec
	counterVecs map[string]*spyCounterVec
}

func newSpyRegistry() *spyRegistry {
	return &spyRegistry{
		gauges:      make(map[string]*spyGauge),
		counters:    make(map[string]*spyCounter),
		gaugeVecs:   make(map[string]*spyGaugeVec),
		counterVecs: make(map[string]*spyCounterVec),
	}
}

func (r *spyRegistry) Counter(name, _ string) metrics.Counter {
	r.mu.Lock()
	defer r.mu.Unlock()
	if c, ok := r.counters[name]; ok {
		return c
	}
	c := &spyCounter{}
	r.counters[name] = c
	return c
}

func (r *spyRegistry) Gauge(name, _ string) metrics.Gauge {
	r.mu.Lock()
	defer r.mu.Unlock()
	if g, ok := r.gauges[name]; ok {
		return g
	}
	g := &spyGauge{}
	r.gauges[name] = g
	return g
}

func (r *spyRegistry) CounterVec(name, _ string, labelNames []string) metrics.CounterVec {
	r.mu.Lock()
	defer r.mu.Unlock()
	if cv, ok := r.counterVecs[name]; ok {
		return cv
	}
	cv := newSpyCounterVec(labelNames)
	r.counterVecs[name] = cv
	return cv
}

func (r *spyRegistry) GaugeVec(name, _ string, labelNames []string) metrics.GaugeVec {
	r.mu.Lock()
	defer r.mu.Unlock()
	if gv, ok := r.gaugeVecs[name]; ok {
		return gv
	}
	gv := newSpyGaugeVec(labelNames)
	r.gaugeVecs[name] = gv
	return gv
}

func (r *spyRegistry) Histogram(string, string, []float64) metrics.Histogram {
	return spyNopHistogram{}
}

func (r *spyRegistry) HistogramVec(string, string, []float64, []string) metrics.HistogramVec {
	return spyNopHistogramVec{}
}

type spyNopHistogram struct{}

func (spyNopHistogram) Observe(float64) {}

type spyNopHistogramVec struct{}

func (spyNopHistogramVec) With(...string) metrics.Histogram { return spyNopHistogram{} }
func (spyNopHistogramVec) Delete(...string) bool            { return false }

func (r *spyRegistry) gauge(name string) *spyGauge {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.gauges[name]
}

func (r *spyRegistry) gaugeVec(name string) *spyGaugeVec {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.gaugeVecs[name]
}

func (r *spyRegistry) counter(name string) *spyCounter {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.counters[name]
}

func (r *spyRegistry) counterVec(name string) *spyCounterVec {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.counterVecs[name]
}

// --- Tests ---

// VALIDATES: AC-16 exposes the current session state for each published endpoint.
// PREVENTS: an IP-only label joining separate sessions, or a queued callback
// reporting a state that belongs to a candidate, retired session or removed peer.
func TestPeerFSMStateGauge(t *testing.T) {
	reg := metrics.NewPrometheusRegistry()
	r := New(&Config{ListenAddr: "127.0.0.1:0", Standalone: true})
	r.SetMetricsRegistry(reg)
	addr := netip.MustParseAddr("2001:db8::7")
	first := NewPeerSettings(addr, 65000, 65001, 0x01010101)
	first.AdminShutdown.Held = true
	second := NewPeerSettings(addr, 65000, 65001, 0x01010101)
	second.Port = 1179
	second.AdminShutdown.Held = true
	group := newTestDynamicGroup("metrics", []string{"198.51.100.0/24"}, 1)
	group.Settings.AdminShutdown.Held = true
	r.SetDynamicGroups([]*DynamicGroupConfig{group})
	require.NoError(t, r.AddPeer(first))
	require.NoError(t, r.StartWithContext(t.Context()))
	t.Cleanup(func() { stopAndWait(t, r) })

	const firstSeries = `ze_peer_fsm_state{network_instance="default",peer="[2001:db8::7]:179"} `
	const secondSeries = `ze_peer_fsm_state{network_instance="default",peer="[2001:db8::7]:1179"} `
	require.Contains(t, scrapePromMetrics(t, reg), firstSeries+"1\n", "peer present before metrics bind")
	peers := r.Peers()
	require.Len(t, peers, 1)
	peer := peers[0]
	require.NoError(t, r.AddPeer(second))
	require.Contains(t, scrapePromMetrics(t, reg), secondSeries+"1\n", "peer published after metrics bind")

	attach := func(session *Session) {
		peer.mu.Lock()
		defer peer.mu.Unlock()
		peer.setSessionLocked(session)
	}
	selected := NewSession(first)
	selected.fsm.SetTimers(nil)
	t.Cleanup(selected.cancelSession)
	require.NoError(t, selected.fsm.Event(fsm.EventManualStart))
	require.NoError(t, selected.fsm.Event(fsm.EventTCPConnectionConfirmed))
	attach(selected)
	require.Contains(t, scrapePromMetrics(t, reg), firstSeries+"4\n", "seed the already advanced selected session")

	candidate := NewSession(first)
	candidate.fsm.SetTimers(nil)
	t.Cleanup(candidate.cancelSession)
	candidate.fsm.SetCallback(func(_, _ fsm.State, _ fsm.Event) {
		peer.observeSessionFSMState(candidate)
	})
	require.NoError(t, candidate.fsm.Event(fsm.EventManualStart))
	require.Contains(t, scrapePromMetrics(t, reg), firstSeries+"4\n", "candidate's Connect leaves selected OpenSent intact")

	selected.fsm.SetCallback(func(_, to fsm.State, _ fsm.Event) {
		if to == fsm.StateOpenConfirm {
			// Queue an advancement before this callback samples the state.
			// The FSM drains the Established callback only after this one returns.
			require.NoError(t, selected.fsm.Event(fsm.EventKeepaliveMsg))
			peer.observeSessionFSMState(selected)
			require.Contains(t, scrapePromMetrics(t, reg), firstSeries+"6\n", "sample the physical state before draining the next callback")
			return
		}
		peer.observeSessionFSMState(selected)
	})
	require.NoError(t, selected.fsm.Event(fsm.EventBGPOpen))
	require.Contains(t, scrapePromMetrics(t, reg), firstSeries+"6\n", "the selected session moved to Established")
	attach(nil)
	peer.observeSessionFSMState(selected)
	require.Contains(t, scrapePromMetrics(t, reg), firstSeries+"1\n", "release restores Idle despite a late Established callback")
	attach(candidate)
	peer.observeSessionFSMState(selected)
	require.Contains(t, scrapePromMetrics(t, reg), firstSeries+"2\n", "only the now selected candidate owns the successor state")

	require.NoError(t, r.RemovePeer(addr))
	require.Equal(t, fsm.StateIdle, candidate.State(), "removal stopped the old session")
	peer.observeSessionFSMState(candidate)
	response := scrapePromMetrics(t, reg)
	require.NotContains(t, response, firstSeries, "removed peer's callback cannot recreate the series")
	require.Contains(t, response, secondSeries+"1\n", "same address, different port")

	readded := NewPeerSettings(addr, 65000, 65001, 0x01010101)
	readded.AdminShutdown.Held = true
	require.NoError(t, r.AddPeer(readded))
	// A delayed event from the removed peer still carries its old session.
	// Its physical FSM now says Connect, which the new idle peer must ignore.
	require.NoError(t, candidate.fsm.Event(fsm.EventManualStart))
	require.Equal(t, fsm.StateConnect, candidate.State(), "the retired observer received a real transition")
	response = scrapePromMetrics(t, reg)
	require.Contains(t, response, firstSeries+"1\n", "the new peer independently owns its endpoint")
	require.Contains(t, response, secondSeries+"1\n", "the other port retains its series")

	const dynamicSeries = `ze_peer_fsm_state{network_instance="default",peer="198.51.100.7:179"} `
	member := r.tryCreateDynamicPeer(netip.MustParseAddr("198.51.100.7"))
	require.NotNil(t, member)
	require.Contains(t, scrapePromMetrics(t, reg), dynamicSeries+"1\n", "learned peer starts at Idle")
	r.mu.Lock()
	removal := r.removeDynamicPeer(member, message.NotifyCeasePeerDeconfigured)
	r.mu.Unlock()
	r.completeRemovals(removal)
	require.NotContains(t, scrapePromMetrics(t, reg), dynamicSeries, "learned peer removal deletes its series")
}

// VALIDATES: Stopping a started reactor (cleanup) and aborting startup
// (abortStartup) delete ze_peer_fsm_state series from a shared Prometheus
// registry and revoke peer gauge references.
// PREVENTS: Stopped or failed-start reactors leaking stale ze_peer_fsm_state
// series on a shared registry across reloads or restarts.
func TestPeerFSMStateGaugeDeletedOnStopAndAbortStartup(t *testing.T) {
	reg := metrics.NewPrometheusRegistry()

	t.Run("stop deletes series from shared registry", func(t *testing.T) {
		r := New(&Config{ListenAddr: "127.0.0.1:0", Standalone: true})
		r.SetMetricsRegistry(reg)
		settings := NewPeerSettings(netip.MustParseAddr("192.0.2.10"), 65000, 65001, 0x01010101)
		settings.AdminShutdown.Held = true
		require.NoError(t, r.AddPeer(settings))
		require.NoError(t, r.StartWithContext(t.Context()))

		const series = `ze_peer_fsm_state{network_instance="default",peer="192.0.2.10:179"} `
		require.Contains(t, scrapePromMetrics(t, reg), series+"1\n", "started reactor publishes peer series")
		peer := r.Peers()[0]

		stopAndWait(t, r)
		require.NotContains(t, scrapePromMetrics(t, reg), series, "cleanup must delete peer FSM state series")
		peer.mu.RLock()
		gauge := peer.fsmStateGauge
		peer.mu.RUnlock()
		assert.Nil(t, gauge, "cleanup must revoke the peer gauge reference")
	})

	t.Run("abortStartup deletes series from shared registry", func(t *testing.T) {
		busy, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp4", "127.0.0.1:0")
		require.NoError(t, err)
		t.Cleanup(func() { busy.Close() }) //nolint:errcheck // test cleanup

		r := New(&Config{ListenAddr: busy.Addr().String(), Standalone: true})
		r.SetMetricsRegistry(reg)
		settings := NewPeerSettings(netip.MustParseAddr("192.0.2.11"), 65000, 65001, 0x01010101)
		settings.AdminShutdown.Held = true
		require.NoError(t, r.AddPeer(settings))

		// StartWithContext binds peer FSM gauges before binding the global
		// listener; the occupied address forces abortStartup.
		require.Error(t, r.StartWithContext(t.Context()))
		require.NotNil(t, r.rmetrics, "startup must have initialized metrics before aborting")

		const series = `ze_peer_fsm_state{network_instance="default",peer="192.0.2.11:179"} `
		require.NotContains(t, scrapePromMetrics(t, reg), series, "abortStartup must delete peer FSM state series")
		peer := r.Peers()[0]
		peer.mu.RLock()
		gauge := peer.fsmStateGauge
		peer.mu.RUnlock()
		assert.Nil(t, gauge, "abortStartup must revoke the peer gauge reference")
	})
}

// TestUpdatePeriodicMetrics_SetsOverflowGauges verifies that updatePeriodicMetrics
// reads forward pool state and sets the corresponding Prometheus gauges.
//
// VALIDATES: Phase 2 deferred — updatePeriodicMetrics() unit test with mock registry.
// PREVENTS: Overflow gauge values never being written after pool state changes.
func TestUpdatePeriodicMetrics_SetsOverflowGauges(t *testing.T) {
	reg := newSpyRegistry()
	pool := newFwdPool(func(_ fwdKey, _ []fwdItem) {
	}, fwdPoolConfig{chanSize: 8, idleTimeout: time.Second})
	defer pool.Stop()

	// Pre-populate source stats: source A has 80% forwarded, 20% overflowed.
	for range 8 {
		pool.recordForwarded(netip.MustParseAddr("10.0.0.1"))
	}
	for range 2 {
		pool.recordOverflowed(netip.MustParseAddr("10.0.0.1"))
	}

	// Create a worker so WorkerCount > 0 and OverflowDepths has an entry.
	pool.Dispatch(fwdKey{peerAddr: netip.MustParseAddrPort("192.168.1.1:179")}, &fwdItem{})
	require.Eventually(t, func() bool {
		return pool.WorkerCount() == 1
	}, time.Second, time.Millisecond)

	r := &Reactor{

		attrModHandlers: attrModHandlersWithDefaults(),
		fwdPool:         pool,
		rmetrics:        initReactorMetrics(reg, "test", "1.2.3.4", "65000"),
		clock:           clock.RealClock{},
		startTime:       time.Now().Add(-5 * time.Second),
		recentUpdates:   newRecentUpdateCache(100),
	}

	r.updatePeriodicMetrics()

	// AC-18: pool used ratio gauge was set.
	poolRatio := reg.gauge("ze_bgp_pool_used_ratio")
	require.NotNil(t, poolRatio, "ze_bgp_pool_used_ratio should be registered")
	assert.True(t, poolRatio.WasSet(), "pool used ratio should have been set")
	// Pool has 100 tokens, none acquired (dispatching to non-blocking handler returns tokens fast),
	// so ratio is 0 or close to 0.
	assert.InDelta(t, 0.0, poolRatio.Value(), 0.1, "pool ratio should be near 0 with idle pool")

	// Forward workers active was set.
	workers := reg.gauge("ze_forward_workers_active")
	require.NotNil(t, workers, "ze_forward_workers_active should be registered")
	assert.True(t, workers.WasSet(), "workers active should have been set")
	assert.Equal(t, 1.0, workers.Value(), "should have 1 active worker")

	// AC-16: per-source overflow ratio gauge was set for source A.
	overflowRatioVec := reg.gaugeVec("ze_bgp_overflow_ratio")
	require.NotNil(t, overflowRatioVec, "ze_bgp_overflow_ratio should be registered")
	srcGauge := overflowRatioVec.get("10.0.0.1", "default")
	require.NotNil(t, srcGauge, "overflow ratio should have been set for source 10.0.0.1")
	assert.InDelta(t, 0.2, srcGauge.Value(), 0.001, "source A: 2/10 = 0.2")

	// AC-17: per-destination overflow depth gauge was set.
	overflowItemsVec := reg.gaugeVec("ze_bgp_overflow_items")
	require.NotNil(t, overflowItemsVec, "ze_bgp_overflow_items should be registered")
	destGauge := overflowItemsVec.get("192.168.1.1", "default")
	require.NotNil(t, destGauge, "overflow items should have been set for destination 192.168.1.1")
	// Worker channel is not blocked, so overflow buffer should be empty.
	assert.Equal(t, 0.0, destGauge.Value(), "overflow depth should be 0 for non-congested peer")

	// Uptime was set (>0 since startTime is 5s ago).
	uptime := reg.gauge("ze_uptime_seconds")
	require.NotNil(t, uptime, "ze_uptime_seconds should be registered")
	assert.True(t, uptime.WasSet(), "uptime should have been set")
	assert.Greater(t, uptime.Value(), 0.0, "uptime should be positive")
}

// TestForwardDispatch_RecordForwarded_UpdatesMetrics verifies the end-to-end wiring
// from TryDispatch -> RecordForwarded -> updatePeriodicMetrics -> overflow_ratio gauge.
// This proves the forward path records source stats and the metrics loop picks them up.
//
// VALIDATES: Phase 2 deferred — ForwardUpdate -> RecordForwarded/RecordOverflowed wiring.
// PREVENTS: Source stats recorded but never read by metrics, or vice versa.
func TestForwardDispatch_RecordForwarded_UpdatesMetrics(t *testing.T) {
	reg := newSpyRegistry()
	blocker := make(chan struct{})
	handlerEntered := make(chan struct{}, 1)

	pool := newFwdPool(func(_ fwdKey, _ []fwdItem) {
		select {
		case handlerEntered <- struct{}{}:
		default:
		}
		<-blocker
	}, fwdPoolConfig{chanSize: 4, idleTimeout: time.Second})
	defer pool.Stop()

	key := fwdKey{peerAddr: netip.MustParseAddrPort("192.168.1.1:179")}

	// First dispatch: worker starts and blocks in handler on <-blocker.
	ok := pool.TryDispatch(key, &fwdItem{})
	require.True(t, ok, "first TryDispatch should succeed")
	pool.recordForwarded(netip.MustParseAddr("10.0.0.1"))

	// Wait for worker to consume from channel and block in handler.
	select {
	case <-handlerEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("handler did not enter")
	}

	// Fill the channel (chanSize=4): worker is blocked, so these stay queued.
	for range 4 {
		ok = pool.TryDispatch(key, &fwdItem{})
		require.True(t, ok, "TryDispatch should succeed while channel has space")
	}
	pool.recordForwarded(netip.MustParseAddr("10.0.0.1"))

	// Channel is full (4/4). TryDispatch should fail.
	ok = pool.TryDispatch(key, &fwdItem{})
	require.False(t, ok, "TryDispatch should fail (channel full)")
	ok = pool.dispatchOverflow(key, &fwdItem{})
	require.True(t, ok, "dispatchOverflow should succeed")
	pool.recordOverflowed(netip.MustParseAddr("10.0.0.1"))

	// Verify source stats: 2 forwarded, 1 overflowed = 1/3 ratio.
	ratios := pool.sourceOverflowRatios()
	assert.InDelta(t, 1.0/3.0, ratios["10.0.0.1"], 0.001)

	// Wire metrics and call updatePeriodicMetrics.
	r := &Reactor{
		attrModHandlers: attrModHandlersWithDefaults(),
		fwdPool:         pool,
		rmetrics:        initReactorMetrics(reg, "test", "1.2.3.4", "65000"),
		clock:           clock.RealClock{},
		startTime:       time.Now(),
		recentUpdates:   newRecentUpdateCache(100),
	}

	r.updatePeriodicMetrics()

	// Verify the overflow ratio gauge reflects the source stats.
	overflowRatioVec := reg.gaugeVec("ze_bgp_overflow_ratio")
	require.NotNil(t, overflowRatioVec)
	srcGauge := overflowRatioVec.get("10.0.0.1", "default")
	require.NotNil(t, srcGauge, "overflow ratio should be set for source 10.0.0.1")
	assert.InDelta(t, 1.0/3.0, srcGauge.Value(), 0.001,
		"overflow ratio gauge should reflect 1 overflowed / 3 total")

	// Verify overflow items gauge shows the overflow buffer depth.
	overflowItemsVec := reg.gaugeVec("ze_bgp_overflow_items")
	require.NotNil(t, overflowItemsVec)
	destGauge := overflowItemsVec.get("192.168.1.1", "default")
	require.NotNil(t, destGauge, "overflow items should be set for destination")
	assert.Equal(t, 1.0, destGauge.Value(), "overflow buffer should have 1 item")

	close(blocker)
}

// TestUpdatePeriodicMetrics_PublishesConnectRetryCounter verifies the RFC 4271
// Section 8 ConnectRetryCounter reaches Prometheus with its real value.
//
// VALIDATES: updatePeriodicMetrics reads Peer.ConnectRetryCounter and writes it
// to ze_bgp_connect_retry_counter under the peer's label.
//
// PREVENTS: The gauge being registered and never written, which reads on a
// dashboard as "this peer has never retried" for every peer forever. A
// registration-only test cannot tell that apart from a working gauge.
func TestUpdatePeriodicMetrics_PublishesConnectRetryCounter(t *testing.T) {
	reg := newSpyRegistry()
	settings := NewPeerSettings(mustParseAddr("192.0.2.7"), 65000, 65001, 0x01010101)
	peer := NewPeer(settings)
	for range 5 {
		peer.connectRetryCounter.Increment()
	}

	r := &Reactor{
		attrModHandlers: attrModHandlersWithDefaults(),
		rmetrics:        initReactorMetrics(reg, "test", "1.2.3.4", "65000"),
		clock:           clock.RealClock{},
		startTime:       time.Now().Add(-5 * time.Second),
		recentUpdates:   newRecentUpdateCache(100),
		peers:           map[netip.AddrPort]*Peer{settings.PeerKey(): peer},
	}

	r.updatePeriodicMetrics()

	vec := reg.gaugeVec("ze_bgp_connect_retry_counter")
	require.NotNil(t, vec, "ze_bgp_connect_retry_counter should be registered")
	g := vec.get(peer.peerAddrLabel(), "default")
	require.NotNil(t, g, "the gauge should have been written for this peer")
	assert.Equal(t, 5.0, g.Value(),
		"the gauge must carry the peer's ConnectRetryCounter, not a constant")
}

// TestMetricNames_MatchRegistration verifies that initReactorMetrics registers
// all expected Prometheus metric names, including overflow-specific ones.
//
// VALIDATES: Phase 2 deferred — exact Prometheus metric names match registration.
// PREVENTS: Metric name typo or missing registration breaking dashboards.
func TestMetricNames_MatchRegistration(t *testing.T) {
	reg := newSpyRegistry()
	_ = initReactorMetrics(reg, "1.0.0", "1.2.3.4", "65000")

	// Verify all expected scalar gauge names are registered.
	expectedGauges := []string{
		"ze_uptime_seconds",
		"ze_cache_entries",
		"ze_forward_workers_active",
		"ze_bgp_pool_used_ratio",
	}
	for _, name := range expectedGauges {
		g := reg.gauge(name)
		assert.NotNil(t, g, "expected gauge %q to be registered", name)
	}

	// Verify all expected gauge vec names are registered.
	expectedGaugeVecs := []string{
		"ze_info",
		"ze_peers_configured",
		"ze_peer_state",
		"ze_peer_fsm_state",
		"ze_bgp_overflow_items",
		"ze_bgp_overflow_ratio",
		"ze_peer_session_duration_seconds",
		"ze_bgp_connect_retry_counter",
		"ze_bgp_prefix_count",
		"ze_bgp_prefix_maximum",
		"ze_bgp_prefix_warning",
		"ze_bgp_prefix_warning_exceeded",
		"ze_bgp_prefix_ratio",
		"ze_bgp_prefix_stale",
	}
	for _, name := range expectedGaugeVecs {
		gv := reg.gaugeVec(name)
		assert.NotNil(t, gv, "expected gauge vec %q to be registered", name)
	}

	// Verify all expected scalar counter names are registered.
	expectedCounters := []string{
		"ze_config_reloads_total",
	}
	for _, name := range expectedCounters {
		reg.mu.Lock()
		_, ok := reg.counters[name]
		reg.mu.Unlock()
		assert.True(t, ok, "expected counter %q to be registered", name)
	}

	// Verify all expected counter vec names are registered.
	expectedCounterVecs := []string{
		"ze_peers_added_total",
		"ze_peers_removed_total",
		"ze_peer_messages_received_total",
		"ze_peer_messages_sent_total",
		"ze_peer_sessions_established_total",
		"ze_peer_session_flaps_total",
		"ze_peer_state_transitions_total",
		"ze_peer_notifications_sent_total",
		"ze_peer_notifications_received_total",
		"ze_forward_congestion_events_total",
		"ze_forward_congestion_resumed_total",
		"ze_config_reload_errors_total",
		"ze_wire_bytes_received_total",
		"ze_wire_bytes_sent_total",
		"ze_wire_read_errors_total",
		"ze_wire_write_errors_total",
		"ze_bgp_prefix_maximum_exceeded_total",
		"ze_bgp_prefix_teardown_total",
		// ze_bgp_hold_expiry_graced_total is REMOVED along with the
		// hold-timer grace branch that was its only producer (Thomas, 2026-08-03,
		// full RFC 4271 Section 8.2.2 Event 10 conformance). With no reprieve to
		// count it could only read zero, which an operator would misread as "no
		// congestion" rather than "not measured".
		"ze_bgp_open_in_established_total",
		"ze_bgp_adj_rib_out_suppressed_total",
		"ze_bgp_adj_rib_out_withheld_total",
		"ze_bgp_adj_rib_out_held_for_rib_total",
	}
	for _, name := range expectedCounterVecs {
		reg.mu.Lock()
		_, ok := reg.counterVecs[name]
		reg.mu.Unlock()
		assert.True(t, ok, "expected counter vec %q to be registered", name)
	}
}

// TestInitReactorMetricsRegistersAllMetrics verifies that initReactorMetrics
// registers the four count-derived prefix vectors with (peer, family, mode)
// labels while keeping static config and peer-level prefix vectors unchanged.
//
// VALIDATES: spec-bgp-prefix-count-mode-metric AC-1 label registration contract.
// PREVENTS: missing or extra mode labels causing Prometheus cardinality panics
// or spurious mode dimensions on static/peer-level metrics.
func TestInitReactorMetricsRegistersAllMetrics(t *testing.T) {
	reg := newSpyRegistry()
	_ = initReactorMetrics(reg, "1.0.0", "1.2.3.4", "65000")

	expectedGaugeLabels := map[string][]string{
		"ze_bgp_prefix_count":            {metricLabelPeer, metricLabelFamily, metricLabelMode, metricLabelNetworkInstance},
		"ze_bgp_prefix_ratio":            {metricLabelPeer, metricLabelFamily, metricLabelMode, metricLabelNetworkInstance},
		"ze_bgp_prefix_warning_exceeded": {metricLabelPeer, metricLabelFamily, metricLabelMode, metricLabelNetworkInstance},
		"ze_bgp_prefix_maximum":          {metricLabelPeer, metricLabelFamily, metricLabelNetworkInstance},
		"ze_bgp_prefix_warning":          {metricLabelPeer, metricLabelFamily, metricLabelNetworkInstance},
		"ze_bgp_prefix_stale":            {metricLabelPeer, metricLabelNetworkInstance},
	}
	for name, wantLabels := range expectedGaugeLabels {
		gv := reg.gaugeVec(name)
		require.NotNil(t, gv, "expected gauge vec %q to be registered", name)
		assert.Equal(t, wantLabels, gv.labelNames, "gauge vec %q label names", name)
	}

	expectedCounterLabels := map[string][]string{
		"ze_bgp_prefix_maximum_exceeded_total": {metricLabelPeer, metricLabelFamily, metricLabelMode, metricLabelNetworkInstance},
		"ze_bgp_prefix_teardown_total":         {metricLabelPeer, metricLabelNetworkInstance},
	}
	for name, wantLabels := range expectedCounterLabels {
		cv := reg.counterVec(name)
		require.NotNil(t, cv, "expected counter vec %q to be registered", name)
		assert.Equal(t, wantLabels, cv.labelNames, "counter vec %q label names", name)
	}

	// Verify against a real Prometheus registry that the exact label arities
	// succeed without panicking on With() and Delete().
	promReg := metrics.NewPrometheusRegistry()
	rm := initReactorMetrics(promReg, "1.0.0", "1.2.3.4", "65000")
	assert.NotPanics(t, func() {
		rm.prefixCount.With("10.0.0.1", "ipv4/unicast", "offered", "default").Set(1)
		rm.prefixRatio.With("10.0.0.1", "ipv4/unicast", "offered", "default").Set(0.5)
		rm.prefixWarningExceeded.With("10.0.0.1", "ipv4/unicast", "offered", "default").Set(1)
		rm.prefixExceededTotal.With("10.0.0.1", "ipv4/unicast", "offered", "default").Inc()
		rm.prefixMaximum.With("10.0.0.1", "ipv4/unicast", "default").Set(2)
		rm.prefixWarning.With("10.0.0.1", "ipv4/unicast", "default").Set(1)
		rm.prefixTeardownTotal.With("10.0.0.1", "default").Inc()
		rm.prefixStale.With("10.0.0.1", "default").Set(0)

		assert.True(t, rm.prefixCount.Delete("10.0.0.1", "ipv4/unicast", "offered", "default"))
		assert.True(t, rm.prefixRatio.Delete("10.0.0.1", "ipv4/unicast", "offered", "default"))
		assert.True(t, rm.prefixWarningExceeded.Delete("10.0.0.1", "ipv4/unicast", "offered", "default"))
		assert.True(t, rm.prefixExceededTotal.Delete("10.0.0.1", "ipv4/unicast", "offered", "default"))
	})
}
