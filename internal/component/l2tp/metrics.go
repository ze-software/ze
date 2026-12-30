// Design: docs/architecture/l2tp/l2tp-10-metrics.md -- Prometheus metrics exposure
// Related: observer_metrics.go -- the finished buckets that feed the echo quality metrics
// Related: subsystem.go -- Start/Stop wires metrics registration and poller

package l2tp

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// l2tpMetrics holds registered Prometheus metrics for the L2TP subsystem.
// Populated once by bindL2TPMetrics; subsequent reads go through l2tpMetricsPtr.
type l2tpMetrics struct {
	sessionsActive    metrics.Gauge
	sessionsStarting  metrics.Gauge
	sessionsFinishing metrics.Gauge
	tunnelsActive     metrics.Gauge

	// These add up every session. None has a label that names a session or a
	// customer: a router carries thousands of sessions, and whoever may scrape
	// must not read who is connected. `show l2tp session` answers for one.
	sessionState        metrics.GaugeVec
	sessionRxBytesTotal metrics.Counter
	sessionTxBytesTotal metrics.Counter
	sessionRxPktsTotal  metrics.Counter
	sessionTxPktsTotal  metrics.Counter

	// These add up every login, for the same reason. `show l2tp echo` and
	// `show l2tp health` answer for one.
	lcpEchoRTTSecs   metrics.Histogram
	lcpEchoLossRatio metrics.Histogram
	bucketState      metrics.GaugeVec

	// relayTotal is ze_l2tp_relay_total (relay_metrics.go).
	relayTotal metrics.CounterVec

	// sessionLCPOpenedTotal is ze_l2tp_session_lcp_opened_total, stepped
	// by countSessionLCPOpened.
	sessionLCPOpenedTotal metrics.CounterVec
}

// labelProxyLCP is the Prometheus label carrying what the LNS did with the
// LAC's proxy LCP AVPs; its values are ppp.ProxyLCPOutcome's String forms.
const labelProxyLCP = "proxy_lcp"

// labelState is the Prometheus label carrying a state; its values are the String
// forms of L2TPSessionState, or of BucketState for ze_l2tp_bucket_state.
const labelState = "state"

var echoRTTBuckets = []float64{
	0.001, 0.002, 0.005,
	0.01, 0.02, 0.05,
	0.1, 0.2, 0.5,
	1.0, 2.0, 5.0,
}

// echoLossBuckets separates a clean line from a bad one. A histogram counts a
// value equal to a bound under that bound, so 0 holds the buckets that lost no
// echo at all.
var echoLossBuckets = []float64{0, 0.01, 0.05, 0.1, 0.25, 0.5, 1}

var l2tpMetricsPtr atomic.Pointer[l2tpMetrics]

// lateMetricsHookSeq allocates a distinct hook name per deferred Subsystem
// start so registry.InjectPluginMetrics's per-name idempotency never suppresses
// a subsequent start or test run in the same process.
var lateMetricsHookSeq atomic.Uint64

// lateMetricsHandle links one Subsystem.Start invocation to the callback
// registered with registry.InjectPluginMetrics. Stop and unwind detach the
// handle so a stopped subsystem is neither referenced nor mutated when a
// registry arrives later.
//
// Lock ordering: Subsystem.mu -> lateMetricsHandle.mu (detach). invoke copies
// sub under lateMetricsHandle.mu, releases it, and only then acquires
// Subsystem.mu inside onLateMetricsRegistry. Safe for concurrent use.
type lateMetricsHandle struct {
	mu  sync.Mutex
	sub *Subsystem
	gen uint64
}

func (h *lateMetricsHandle) detach() {
	h.mu.Lock()
	h.sub = nil
	h.mu.Unlock()
}

func (h *lateMetricsHandle) isAttached() bool {
	h.mu.Lock()
	attached := h.sub != nil
	h.mu.Unlock()
	return attached
}

func (h *lateMetricsHandle) invoke(reg metrics.Registry) {
	h.mu.Lock()
	sub := h.sub
	gen := h.gen
	h.sub = nil
	h.mu.Unlock()
	if sub == nil {
		return
	}
	sub.onLateMetricsRegistry(gen, reg)
}

func nextL2TPMetricsHookName() string {
	var tb textbuf.Buffer
	return tb.Str("l2tp-subsystem-").Uint(lateMetricsHookSeq.Add(1)).String()
}

// registerLateL2TPMetrics asks the plugin registry to invoke h once a metrics
// registry exists (immediately if one arrived between Start's nil check and
// this call). Caller MUST NOT hold Subsystem.mu because InjectPluginMetrics
// may invoke h.invoke synchronously.
func registerLateL2TPMetrics(h *lateMetricsHandle) {
	if !h.isAttached() {
		return
	}
	registry.InjectPluginMetrics(nextL2TPMetricsHookName(), h.invoke)
}

func bindL2TPMetrics(reg metrics.Registry) *l2tpMetrics {
	if reg == nil {
		return nil
	}
	l2tpPanics().guard.SetMetricsRegistry(reg)
	m := &l2tpMetrics{
		sessionsActive:    reg.Gauge("ze_l2tp_sessions_active", "Number of L2TP sessions in established state."),
		sessionsStarting:  reg.Gauge("ze_l2tp_sessions_starting", "Number of L2TP sessions in negotiation."),
		sessionsFinishing: reg.Gauge("ze_l2tp_sessions_finishing", "Number of L2TP sessions being torn down."),
		tunnelsActive:     reg.Gauge("ze_l2tp_tunnels_active", "Number of active L2TP tunnels."),

		sessionState:        reg.GaugeVec("ze_l2tp_session_state", "Number of L2TP sessions in each FSM state (idle, wait-tunnel, wait-reply, wait-connect, wait-cs-answer, established).", []string{labelState}),
		sessionRxBytesTotal: reg.Counter("ze_l2tp_session_rx_bytes_total", "Bytes received on the pppN interfaces of all L2TP sessions."),
		sessionTxBytesTotal: reg.Counter("ze_l2tp_session_tx_bytes_total", "Bytes transmitted on the pppN interfaces of all L2TP sessions."),
		sessionRxPktsTotal:  reg.Counter("ze_l2tp_session_rx_packets_total", "Packets received on the pppN interfaces of all L2TP sessions."),
		sessionTxPktsTotal:  reg.Counter("ze_l2tp_session_tx_packets_total", "Packets transmitted on the pppN interfaces of all L2TP sessions."),

		lcpEchoRTTSecs:   reg.Histogram("ze_l2tp_lcp_echo_rtt_seconds", "Average LCP echo round-trip time of each finished 100s bucket, over all logins.", echoRTTBuckets),
		lcpEchoLossRatio: reg.Histogram("ze_l2tp_lcp_echo_loss_ratio", "LCP echo loss ratio (0 to 1) of each finished 100s bucket, over all logins.", echoLossBuckets),
		bucketState:      reg.GaugeVec("ze_l2tp_bucket_state", "Number of tracked logins by the state of their last finished 100s bucket (established, negotiating, down).", []string{labelState}),

		relayTotal: bindRelayMetrics(reg),

		sessionLCPOpenedTotal: reg.CounterVec("ze_l2tp_session_lcp_opened_total",
			"Sessions whose LCP first reached Opened, by what the LNS did with the LAC's proxy LCP (proxy_lcp: none, accepted, renegotiated).",
			[]string{labelProxyLCP}),
	}
	// Each state has a series from the start. Add keeps the counts of an observer
	// that is already bound to this registry, where Set would clear them.
	for state := BucketStateEstablished; state <= BucketStateDown; state++ {
		m.bucketState.With(state.String()).Add(0)
	}
	l2tpMetricsPtr.Store(m)
	return m
}

// countSessionLCPOpened steps ze_l2tp_session_lcp_opened_total for a
// session whose LCP reached Opened for the first time. The caller (the
// reactor's handleLCPUp) MUST call it once per session, not on each LCP
// reopen, and never with ppp.ProxyLCPOutcomeUnknown, which no EventLCPUp the
// driver emits carries. Safe for concurrent use; a no-op until the metrics
// registry is bound, as every L2TP metric is.
func countSessionLCPOpened(outcome ppp.ProxyLCPOutcome) {
	m := l2tpMetricsPtr.Load()
	if m == nil {
		return
	}
	m.sessionLCPOpenedTotal.With(outcome.String()).Inc()
}

// -- Stats poller --

// l2tpStatsPoller periodically reads the pppN interface counters and adds what
// each one gained to the totals over all sessions. It forgets an interface when
// its session is gone, and what that session carried stays in the totals.
type l2tpStatsPoller struct {
	reactors  []*l2tpReactor
	readStats func(string) (*iface.InterfaceStats, error)
	interval  time.Duration
	cancel    context.CancelFunc
	done      chan struct{}

	prev map[string]ifaceSnapshot // pppN -> its counters at the last poll
}

type ifaceSnapshot struct {
	rxBytes   uint64
	rxPackets uint64
	txBytes   uint64
	txPackets uint64
}

var getStatsFn = iface.GetStats

func newL2TPStatsPoller(reactors []*l2tpReactor, interval time.Duration) *l2tpStatsPoller {
	return &l2tpStatsPoller{
		reactors:  reactors,
		readStats: getStatsFn,
		interval:  interval,
		prev:      make(map[string]ifaceSnapshot),
	}
}

func (p *l2tpStatsPoller) start() {
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	p.done = make(chan struct{})
	go p.run(ctx)
}

func (p *l2tpStatsPoller) stop() {
	if p.cancel != nil {
		p.cancel()
		<-p.done
	}
}

func (p *l2tpStatsPoller) run(ctx context.Context) {
	defer close(p.done)
	ticker := time.NewTicker(p.interval)
	defer ticker.Stop()

	for {
		p.poll()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (p *l2tpStatsPoller) poll() {
	m := l2tpMetricsPtr.Load()
	if m == nil {
		return
	}

	seen := make(map[string]struct{})

	var tunnelCount, sessionEstablished, sessionNegotiating, sessionFinishing int
	var byState [L2TPSessionEstablished + 1]int

	for _, reactor := range p.reactors {
		snap := reactor.Snapshot()
		tunnelCount += snap.TunnelCount
		for ti := range snap.Tunnels {
			t := &snap.Tunnels[ti]
			for si := range t.Sessions {
				s := &t.Sessions[si]
				byState[s.StateNum]++
				// Only established and finishing sessions override the negotiating metric.
				//exhaustive:ignore
				switch L2TPSessionState(s.StateNum) {
				case L2TPSessionEstablished:
					sessionEstablished++
				case L2TPSessionIdle:
					sessionFinishing++
				default:
					sessionNegotiating++
				}

				if s.PppInterface == "" {
					continue
				}

				seen[s.PppInterface] = struct{}{}

				stats, err := p.readStats(s.PppInterface)
				if err != nil {
					continue
				}

				prev := p.prev[s.PppInterface]
				addCounterDelta(m.sessionRxBytesTotal, prev.rxBytes, stats.RxBytes)
				addCounterDelta(m.sessionTxBytesTotal, prev.txBytes, stats.TxBytes)
				addCounterDelta(m.sessionRxPktsTotal, prev.rxPackets, stats.RxPackets)
				addCounterDelta(m.sessionTxPktsTotal, prev.txPackets, stats.TxPackets)

				p.prev[s.PppInterface] = ifaceSnapshot{
					rxBytes:   stats.RxBytes,
					rxPackets: stats.RxPackets,
					txBytes:   stats.TxBytes,
					txPackets: stats.TxPackets,
				}
			}
		}
	}

	m.tunnelsActive.Set(float64(tunnelCount))
	m.sessionsActive.Set(float64(sessionEstablished))
	m.sessionsStarting.Set(float64(sessionNegotiating))
	m.sessionsFinishing.Set(float64(sessionFinishing))

	for state, count := range byState {
		m.sessionState.With(L2TPSessionState(state).String()).Set(float64(count)) //nolint:gosec // an index of byState
	}

	for name := range p.prev {
		if _, ok := seen[name]; !ok {
			delete(p.prev, name)
		}
	}
}

// addCounterDelta adds what an interface counter gained since prev. A lower
// reading is a new interface under the same name, which counts from zero.
func addCounterDelta(total metrics.Counter, prev, curr uint64) {
	var delta uint64
	if curr >= prev {
		delta = curr - prev
	} else {
		delta = curr
	}
	if delta > 0 {
		total.Add(float64(delta))
	}
}

func parsePollInterval() time.Duration {
	const defaultInterval = 30 * time.Second
	raw := env.Get("ze.l2tp.metrics.poll-interval")
	if raw == "" {
		return defaultInterval
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return defaultInterval
	}
	return d
}
