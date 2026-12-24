// Design: docs/architecture/bfd.md -- Prometheus metric surface
// Related: bfd.go -- plugin lifecycle that wires the metrics hook onto loops
// Related: engine/engine.go -- MetricsHook interface implemented here
//
// Prometheus metrics for the BFD plugin. Counters are incremented
// directly from the engine via a MetricsHook. The sessions gauge is
// pushed the same way, each time a session is made, changes its state
// or is removed (sessionCounts), so nothing runs at a scrape.
//
// Metric naming follows the ze_<subsystem>_<name>_<unit> convention
// used by other plugins (see sysrib.go for the reference shape).
package bfd

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/bfd/engine"
	"github.com/ze-software/ze/internal/component/bfd/packet"
	"github.com/ze-software/ze/internal/component/bfd/transport"
	"github.com/ze-software/ze/internal/core/metrics"
)

// labelMode is the Prometheus label carrying the BFD session mode.
const labelMode = "mode"

// labelInstance is the Prometheus label carrying the network instance of a
// session. Prometheus accepts no hyphen in the name of a label.
const labelInstance = "network_instance"

// bfdMetrics is the set of Prometheus metrics the BFD plugin publishes.
// The fields are populated once in bindMetricsRegistry; subsequent reads
// load through bfdMetricsPtr atomically.
type bfdMetrics struct {
	sessions         metrics.GaugeVec     // labels: state, mode, network_instance
	transitions      metrics.CounterVec   // labels: from, to, diag, mode
	detectionExpired metrics.CounterVec   // labels: mode
	txPackets        metrics.CounterVec   // labels: mode
	rxPackets        metrics.CounterVec   // labels: mode
	authFailures     metrics.CounterVec   // labels: mode
	sendFailures     metrics.CounterVec   // labels: mode, packet
	firstIgnored     metrics.CounterVec   // labels: mode
	echoTxPackets    metrics.CounterVec   // labels: mode (single-hop only)
	echoRxPackets    metrics.CounterVec   // labels: mode
	echoRTTUs        metrics.HistogramVec // labels: mode; RTT microseconds
}

// echoRTTBuckets are the histogram cell boundaries for
// ze_bfd_echo_rtt_us. The range targets sub-1ms loops (data center,
// direct links) through 5 s (satellite, WAN). Values outside the top
// bucket accumulate in the +Inf overflow cell.
var echoRTTBuckets = []float64{
	1_000, 5_000, 10_000, 50_000,
	100_000, 500_000, 1_000_000, 5_000_000,
}

// bfdMetricsPtr holds the active metrics set. Nil while
// bindMetricsRegistry has not been called yet (early CLI invocations,
// unit tests running without a Prometheus registry).
var bfdMetricsPtr atomic.Pointer[bfdMetrics]

// bindMetricsRegistry creates the BFD Prometheus metrics from reg.
// Called via registry.Registration.ConfigureMetrics before
// runBFDPlugin. Safe to call multiple times (last writer wins); Stage
// 4 registers once per daemon lifetime.
//
// The name deliberately avoids the project-wide SetMetricsRegistry
// convention because that helper is internal to each plugin and the
// pre-write guard disallows duplicating a top-level symbol across
// plugins.
func bindMetricsRegistry(reg metrics.Registry) {
	if reg == nil {
		return
	}
	m := &bfdMetrics{
		sessions:    reg.GaugeVec("ze_bfd_sessions", "Live BFD session count by state.", []string{"state", labelMode, labelInstance}),
		transitions: reg.CounterVec("ze_bfd_transitions_total", "BFD session state transitions.", []string{"from", "to", "diag", labelMode}),
		detectionExpired: reg.CounterVec("ze_bfd_detection_expired_total",
			"Detection-timer expirations (RFC 5880 Section 6.8.4).", []string{labelMode}),
		txPackets:    reg.CounterVec("ze_bfd_tx_packets_total", "BFD Control packets transmitted.", []string{labelMode}),
		rxPackets:    reg.CounterVec("ze_bfd_rx_packets_total", "BFD Control packets received (after TTL gate).", []string{labelMode}),
		authFailures: reg.CounterVec("ze_bfd_auth_failures_total", "BFD authentication verify failures.", []string{labelMode}),
		sendFailures: reg.CounterVec("ze_bfd_send_failures_total",
			"BFD packets the transport refused to send, by packet (control, echo, echo-reflect, control-source).",
			[]string{labelMode, "packet"}),
		firstIgnored: reg.CounterVec("ze_bfd_first_packets_ignored_total",
			"BFD Control packets with Your Discriminator zero dropped because another session of the neighbor sent them.",
			[]string{labelMode}),
		echoTxPackets: reg.CounterVec("ze_bfd_echo_tx_packets_total", "BFD Echo packets transmitted (RFC 5880 Section 6.4).", []string{labelMode}),
		echoRxPackets: reg.CounterVec("ze_bfd_echo_rx_packets_total", "BFD Echo packets received on UDP port 3785.", []string{labelMode}),
		echoRTTUs: reg.HistogramVec("ze_bfd_echo_rtt_us",
			"BFD Echo round-trip time in microseconds (RFC 5880 Section 6.4).",
			echoRTTBuckets, []string{labelMode}),
	}
	bfdMetricsPtr.Store(m)
	liveSessions.publishAll()
	// ze_task_panics_total{component="bfd"}: the receive and express tasks'
	// panic boundaries, one per package that owns the task.
	transport.SetPanicMetrics(reg)
	engine.SetPanicMetrics(reg)
}

// sessionCell names one series of ze_bfd_sessions.
type sessionCell struct {
	state          packet.State
	mode, instance string
}

// sessionCounts counts the sessions of every loop. It keeps the counts itself,
// because a session can be made before a registry is bound: runBFDPlugin binds
// the registry again once the plugin has started. Safe for concurrent use. Its
// lock is a leaf: the engine calls it with the lock of a loop held.
type sessionCounts struct {
	mu    sync.Mutex
	cells map[sessionCell]int
}

// liveSessions is what ze_bfd_sessions shows.
var liveSessions = &sessionCounts{cells: make(map[sessionCell]int)}

// change adds delta sessions to cell and pushes the new count. A cell that
// falls to 0 stays, so that a scrape shows the 0 and not the last value.
func (c *sessionCounts) change(cell sessionCell, delta int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cells[cell] += delta
	c.publishLocked(cell)
}

// publishAll pushes every count to the registry that was just bound.
func (c *sessionCounts) publishAll() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for cell := range c.cells {
		c.publishLocked(cell)
	}
}

// publishLocked pushes the count of cell. The caller MUST hold c.mu.
func (c *sessionCounts) publishLocked(cell sessionCell) {
	m := bfdMetricsPtr.Load()
	if m == nil {
		return
	}
	m.sessions.With(cell.state.String(), cell.mode, cell.instance).Set(float64(c.cells[cell]))
}

// metricsHook is the engine.MetricsHook implementation that forwards
// events into the live Prometheus counters. A nil bfdMetricsPtr is a
// no-op so the engine can run without telemetry wired up.
type metricsHook struct{}

// OnSessionAdded counts a new session in the sessions gauge.
func (metricsHook) OnSessionAdded(state packet.State, mode, instance string) {
	liveSessions.change(sessionCell{state: state, mode: mode, instance: instance}, 1)
}

// OnSessionRemoved takes a session that is gone out of the sessions gauge.
func (metricsHook) OnSessionRemoved(state packet.State, mode, instance string) {
	liveSessions.change(sessionCell{state: state, mode: mode, instance: instance}, -1)
}

// OnStateChange moves the session to its new state in the sessions
// gauge, increments the transitions counter and, on a
// Control-Detect-Expired diagnostic, also the detection-expired
// counter. RFC 5880 Section 6.8.4 is the sole path that sets that
// diagnostic in the current engine, so the two events are one-to-one.
func (metricsHook) OnStateChange(from, to packet.State, diag packet.Diag, mode, instance string) {
	liveSessions.change(sessionCell{state: from, mode: mode, instance: instance}, -1)
	liveSessions.change(sessionCell{state: to, mode: mode, instance: instance}, 1)
	m := bfdMetricsPtr.Load()
	if m == nil {
		return
	}
	m.transitions.With(from.String(), to.String(), diag.String(), mode).Inc()
	if diag == packet.DiagControlDetectExpired && to == packet.StateDown {
		m.detectionExpired.With(mode).Inc()
	}
}

// OnTxPacket increments the TX packet counter for mode.
func (metricsHook) OnTxPacket(mode string) {
	m := bfdMetricsPtr.Load()
	if m == nil {
		return
	}
	m.txPackets.With(mode).Inc()
}

// OnRxPacket increments the RX packet counter for mode.
func (metricsHook) OnRxPacket(mode string) {
	m := bfdMetricsPtr.Load()
	if m == nil {
		return
	}
	m.rxPackets.With(mode).Inc()
}

// OnAuthFailure increments the auth-failures counter for mode. Called
// from engine.handleInbound when Machine.Verify rejects a packet.
func (metricsHook) OnAuthFailure(mode string) {
	m := bfdMetricsPtr.Load()
	if m == nil {
		return
	}
	m.authFailures.With(mode).Inc()
}

// OnSendFailure increments the send-failures counter for mode and
// packetKind. Called from engine.warnSendFailedLocked for every packet the
// transport refused, whether or not that failure was logged at Warn.
func (metricsHook) OnSendFailure(mode, packetKind string) {
	m := bfdMetricsPtr.Load()
	if m == nil {
		return
	}
	m.sendFailures.With(mode, packetKind).Inc()
}

// OnFirstPacketIgnored increments the ignored first-packet counter for mode.
// Called from engine.handleInbound for a packet another session of the neighbor
// sent while the shared session is Up with the first one.
func (metricsHook) OnFirstPacketIgnored(mode string) {
	m := bfdMetricsPtr.Load()
	if m == nil {
		return
	}
	m.firstIgnored.With(mode).Inc()
}

// OnEchoTx increments the echo TX counter. Single-hop only.
func (metricsHook) OnEchoTx(mode string) {
	m := bfdMetricsPtr.Load()
	if m == nil {
		return
	}
	m.echoTxPackets.With(mode).Inc()
}

// OnEchoRx increments the echo RX counter. Single-hop only.
func (metricsHook) OnEchoRx(mode string) {
	m := bfdMetricsPtr.Load()
	if m == nil {
		return
	}
	m.echoRxPackets.With(mode).Inc()
}

// OnEchoRTT records a round-trip observation against the RTT
// histogram. The engine converts its time.Duration RTT into
// microseconds here so the histogram buckets line up with the
// echoRTTBuckets constant.
func (metricsHook) OnEchoRTT(mode string, rtt time.Duration) {
	m := bfdMetricsPtr.Load()
	if m == nil {
		return
	}
	m.echoRTTUs.With(mode).Observe(float64(rtt.Microseconds()))
}

// attachMetricsHook installs the metricsHook on a newly-created Loop.
// Called from loopFor immediately after engine.NewReplaceableLoop so every TX/RX
// and state change flows through the same hook regardless of which
// (network instance, mode) tuple created the loop.
func attachMetricsHook(loop *engine.Loop) {
	if loop == nil {
		return
	}
	loop.SetMetricsHook(metricsHook{})
}
