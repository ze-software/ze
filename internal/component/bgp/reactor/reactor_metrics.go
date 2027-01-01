// Design: docs/architecture/core-design.md — reactor-level Prometheus metrics
// RFC: standards/rfc/short/rfc1997.md — well-known community egress suppression counter
// Overview: reactor.go — Reactor struct and lifecycle
// Related: forward_pool.go — overflow depth, pool ratio, source stats polled by metrics loop

package reactor

import (
	"net/netip"
	"time"

	"github.com/ze-software/ze/internal/core/bgp/fsmstate"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/networkinstance"
)

// Prometheus label NAMES. These name the dimension a metric is sliced by, and
// they are not the label values: metricLabelPeer is the string "peer" that
// heads the column, while the value identifies the peer. A label
// name is part of the metric's published contract, so an operator's query
// breaks when one changes.
const (
	metricLabelPeer            = "peer"
	metricLabelType            = "type"
	metricLabelCode            = "code"
	metricLabelSubcode         = "subcode"
	metricLabelFamily          = "family"
	metricLabelMode            = "mode"
	metricLabelNetworkInstance = "network_instance"
)

// metricsUpdateIntervalDefault is how often periodic metrics are refreshed.
// Overridable via ze.metrics.interval env var for testing.
const metricsUpdateIntervalDefault = 10 * time.Second

// metricsUpdateInterval returns the configured metrics refresh interval.
func metricsUpdateInterval() time.Duration {
	return env.GetDuration("ze.metrics.interval", metricsUpdateIntervalDefault)
}

// reactorMetrics holds Prometheus metrics for the reactor.
// Created once at startup when a metrics registry is set.
type reactorMetrics struct {
	// ze_info carries the router-id, local AS, and network_instance as labels,
	// so a reload that changes either one moves the gauge to a new series
	// (setInfoForInstance).
	info           metrics.GaugeVec
	infoVersion    string
	infoByInstance map[string][2]string

	// Per-instance + reactor-level gauges
	peersConfigured      metrics.GaugeVec // labels: network_instance
	uptimeSeconds        metrics.Gauge
	cacheEntries         metrics.Gauge
	forwardWorkersActive metrics.Gauge
	poolUsedRatio        metrics.Gauge // AC-18: overflow pool utilization (0.0 to 1.0)

	// Per-peer
	peerState     metrics.GaugeVec
	peerFSMState  metrics.GaugeVec   // The peer label is the full remote endpoint.
	filterWait    metrics.GaugeVec   // The peer label is the full remote endpoint.
	addressWait   metrics.GaugeVec   // The peer label is the full remote endpoint.
	peerMsgRecv   metrics.CounterVec // labels: peer, type
	peerMsgSent   metrics.CounterVec // labels: peer, type
	overflowItems metrics.GaugeVec   // AC-17: per-destination overflow depth
	overflowRatio metrics.GaugeVec   // AC-16: per-source overflowed/(forwarded+overflowed)

	// Session lifecycle (labeled by peer address)
	sessionsEstablished metrics.CounterVec // Times session reached Established
	sessionFlaps        metrics.CounterVec // Sessions dropped from Established
	stateTransitions    metrics.CounterVec // labels: peer, from, to
	notifSent           metrics.CounterVec // labels: peer, code, subcode
	notifRecv           metrics.CounterVec // labels: peer, code, subcode
	sessionDuration     metrics.GaugeVec   // Seconds since session established

	// connectRetryCounter is RFC 4271 Section 8 mandatory session attribute 2,
	// "the number of times a BGP peer has tried to establish a peer session".
	// A GAUGE, not a counter: the RFC's own §8.2.2 clauses reset it to zero on
	// an operator start or stop, and a Prometheus counter that goes down is a
	// counter reset to every consumer of rate().
	connectRetryCounter metrics.GaugeVec // labels: peer

	// An OPEN that arrived on a connection already in Established or OpenConfirm
	// and was refused with an FSM Error (session_handlers.go,
	// refuseUnexpectedOpenLocked). Non-zero names a peer that tried to
	// re-negotiate mid-session.
	openInEstablished metrics.CounterVec // labels: peer

	// Forward pool events
	fwdCongestionEvents  metrics.CounterVec // Channel full onset events (peer)
	fwdCongestionResume  metrics.CounterVec // Channel resumed from congestion (peer)
	fwdBufferDeniedTotal metrics.Counter    // AC-2: total buffer denials
	fwdTeardownTotal     metrics.Counter    // AC-4: forced congestion teardowns

	// Egress modification failures. A non-zero value means a configured
	// modification could not be applied to a route, so the route was suppressed
	// for that destination rather than forwarded unmodified. The reason label
	// set is closed (see modifyFailure.String, forward_modify_failure.go).
	updateModifyFailed metrics.CounterVec // labels: reason

	// RFC 1997 well-known community egress suppressions. A non-zero value means
	// a route received carrying NO_EXPORT, NO_ADVERTISE or NO_EXPORT_SUBCONFED
	// was withheld from a destination the community forbids. The suppression is
	// not configurable and is never logged per route, so this counter is the
	// only place an operator sees it. The label set is closed
	// (wireu.WellKnown.BlockingName).
	wellKnownSuppressed metrics.CounterVec // labels: community

	// The three outcomes of the final writer's Adj-RIB-Out that put nothing on
	// the wire for a route, per destination peer: an announcement the peer
	// already held unchanged (suppressed), a withdrawal toward a session that
	// had advertised nothing (withheld, RFC 4271 Section 4.3), and a direct
	// withdrawal of a slot the RIB's selected route holds (held for the RIB).
	// The writer counts them in adjRIBOut's atomics; updatePeriodicMetrics
	// publishes them here, so the write path takes no metrics lookup.
	adjOutSuppressed metrics.CounterVec // labels: peer
	adjOutWithheld   metrics.CounterVec // labels: peer
	adjOutHeldForRIB metrics.CounterVec // labels: peer

	// RFC 9774 Section 3 send guard: routes whose transmitted AS_PATH or AS4_PATH held
	// an AS_SET or AS_CONFED_SET, written to the peer as withdrawals instead
	// (session_rfc9774.go). The guard is not configurable, so this counter and the
	// rate-limited warning are the only places an operator sees it.
	asSetWithdrawn metrics.CounterVec // labels: network_instance

	// Route-server control communities a client sent, as the rebuilt UPDATE a
	// client is written applies them (recordRSCommunityEdits).
	rsPrependApplied       metrics.CounterVec // labels: network_instance
	rsLargeControlStripped metrics.CounterVec // labels: network_instance

	// Config + operational
	configReloads      metrics.Counter    // Successful config reloads
	configReloadErrors metrics.CounterVec // labels: error_type
	peersAddedTotal    metrics.CounterVec // Peers added via config (labels: network_instance)
	peersRemovedTotal  metrics.CounterVec // Peers removed via config (labels: network_instance)

	// captureDroppedEvents counts protocol-event-capture records shed because
	// the writer queue was full. Non-zero means the capture file has a gap;
	// the gap is also written into the stream (capture_replay.go).
	captureDroppedEvents metrics.CounterVec // labels: peer

	// Wire layer
	wireBytesRecv   metrics.CounterVec // labels: peer
	wireBytesSent   metrics.CounterVec // labels: peer
	wireReadErrors  metrics.CounterVec // labels: peer
	wireWriteErrors metrics.CounterVec // labels: peer

	// A received UPDATE whose attribute count exceeded the inline span capacity
	// (attribute.SpanInline), so its index spilled to the heap. The inline size is
	// a judgement about the attribute-count distribution rather than a measurement,
	// and this counter is what makes that judgement answerable from a running
	// daemon.
	attrSpanSpill metrics.CounterVec // labels: peer

	// Received NLRIs of a typed family that its own specification answers with
	// treat-as-withdraw (draft-ietf-bess-mup-safi Section 3.1.3.1): action
	// "withdrawn" when the route left the announcement as a withdrawal, "discarded"
	// when its route key could not form, so no withdrawal could name it.
	typedNLRIMalformed metrics.CounterVec // labels: peer, action

	// A received OPEN refused with NOTIFICATION 2/2 Bad Peer AS: an advertised AS of
	// zero (RFC 7607 Section 2) or one the peer is not configured for, migration pair
	// included (RFC 4271 Section 6.2, RFC 7705 Section 4.2). Before that check existed
	// such a peer established, so the refusal is counted rather than only logged.
	openBadPeerAS metrics.CounterVec // labels: peer

	// Startup timing (histograms)
	pluginStartupSeconds      metrics.Histogram    // WaitForPluginStartupComplete duration
	apiReadySeconds           metrics.Histogram    // WaitForAPIReady duration
	peerDialSeconds           metrics.HistogramVec // TCP dial duration (labels: peer, result)
	peerConnectAttemptSeconds metrics.HistogramVec // Full runOnce duration (labels: peer)
	peerConnectAttempts       metrics.CounterVec   // Connection attempts (labels: peer)
	peerBackoffSeconds        metrics.HistogramVec // Backoff wait duration (labels: peer)

	// Prefix limits (count-derived vectors labeled by peer + family + mode;
	// static config gauges by peer + family; peer-level vectors by peer)
	prefixCount           metrics.GaugeVec   // Current prefix count per family and count mode
	prefixMaximum         metrics.GaugeVec   // Configured hard maximum per family
	prefixWarning         metrics.GaugeVec   // Configured warning threshold per family
	prefixWarningExceeded metrics.GaugeVec   // 1 if count >= warning for this family and count mode
	prefixRatio           metrics.GaugeVec   // current_count / maximum (0.0 to 1.0+) per family and count mode
	prefixExceededTotal   metrics.CounterVec // Times this family exceeded maximum per count mode
	prefixTeardownTotal   metrics.CounterVec // Times session torn down for prefix limit (per peer)
	prefixStale           metrics.GaugeVec   // 1 if prefix updated timestamp is older than 6 months (per peer)

	// PATHS-LIMIT receive ceiling (labeled by peer + family)
	pathsLimitRefused metrics.CounterVec // Received paths refused over Ze's advertised limit

	// PATHS-LIMIT send elections that could not rank (labeled by peer + family)
	pathsLimitElectionFailed metrics.CounterVec // Contested routes sent in arrival order
}

// initReactorMetrics creates reactor-level metrics from the registry.
// Called during StartWithContext when metrics are enabled from config.
func initReactorMetrics(reg metrics.Registry, version, routerID, localAS string) *reactorMetrics {
	// ze_info gauge with version/router_id/local_as/network_instance labels
	info := reg.GaugeVec("ze_info", "Ze instance information.", []string{"version", "router_id", "local_as", metricLabelNetworkInstance})
	info.With(version, routerID, localAS, networkinstance.DefaultName).Set(1)

	m := &reactorMetrics{
		info:                 info,
		infoVersion:          version,
		infoByInstance:       map[string][2]string{"": {routerID, localAS}},
		peersConfigured:      reg.GaugeVec("ze_peers_configured", "Number of configured BGP peers.", []string{metricLabelNetworkInstance}),
		uptimeSeconds:        reg.Gauge("ze_uptime_seconds", "Seconds since reactor started."),
		cacheEntries:         reg.Gauge("ze_cache_entries", "UPDATE cache entry count."),
		forwardWorkersActive: reg.Gauge("ze_forward_workers_active", "Active forward pool workers."),
		poolUsedRatio:        reg.Gauge("ze_bgp_pool_used_ratio", "Overflow pool utilization (0.0 = empty, 1.0 = full)."),

		peerState:     reg.GaugeVec("ze_peer_state", "Peer lifecycle state (0=stopped, 1=connecting, 2=passive, 3=established, 4=idle-hold).", []string{metricLabelPeer, metricLabelNetworkInstance}),
		peerFSMState:  reg.GaugeVec("ze_peer_fsm_state", "BGP session FSM state (RFC 4273 bgpPeerState).", []string{metricLabelPeer, metricLabelNetworkInstance}),
		filterWait:    reg.GaugeVec("ze_peer_filter_data_wait", "1 while an import filter without its data keeps the peer from starting.", []string{metricLabelPeer, metricLabelNetworkInstance}),
		addressWait:   reg.GaugeVec("ze_peer_address_wait", "1 while the peer waits for its local address to be on an interface.", []string{metricLabelPeer, metricLabelNetworkInstance}),
		peerMsgRecv:   reg.CounterVec("ze_peer_messages_received_total", "BGP messages received from peer.", []string{metricLabelPeer, metricLabelType, metricLabelNetworkInstance}),
		peerMsgSent:   reg.CounterVec("ze_peer_messages_sent_total", "BGP messages sent to peer.", []string{metricLabelPeer, metricLabelType, metricLabelNetworkInstance}),
		overflowItems: reg.GaugeVec("ze_bgp_overflow_items", "Items in per-destination overflow buffer.", []string{metricLabelPeer, metricLabelNetworkInstance}),
		overflowRatio: reg.GaugeVec("ze_bgp_overflow_ratio", "Per-source overflow ratio: overflowed/(forwarded+overflowed).", []string{"source", metricLabelNetworkInstance}),

		// Session lifecycle
		sessionsEstablished: reg.CounterVec("ze_peer_sessions_established_total", "Times session reached Established.", []string{metricLabelPeer, metricLabelNetworkInstance}),
		sessionFlaps:        reg.CounterVec("ze_peer_session_flaps_total", "Sessions dropped from Established.", []string{metricLabelPeer, metricLabelNetworkInstance}),
		stateTransitions:    reg.CounterVec("ze_peer_state_transitions_total", "Peer lifecycle state transitions.", []string{metricLabelPeer, "from", "to", metricLabelNetworkInstance}),
		notifSent:           reg.CounterVec("ze_peer_notifications_sent_total", "NOTIFICATION messages sent.", []string{metricLabelPeer, metricLabelCode, metricLabelSubcode, metricLabelNetworkInstance}),
		notifRecv:           reg.CounterVec("ze_peer_notifications_received_total", "NOTIFICATION messages received.", []string{metricLabelPeer, metricLabelCode, metricLabelSubcode, metricLabelNetworkInstance}),
		sessionDuration:     reg.GaugeVec("ze_peer_session_duration_seconds", "Seconds since session established.", []string{metricLabelPeer, metricLabelNetworkInstance}),
		connectRetryCounter: reg.GaugeVec("ze_bgp_connect_retry_counter", "RFC 4271 ConnectRetryCounter: times this peer has tried to establish a session since the last operator start or stop.", []string{metricLabelPeer, metricLabelNetworkInstance}),
		openInEstablished: reg.CounterVec("ze_bgp_open_in_established_total",
			"OPEN messages refused because the connection was already in Established or OpenConfirm.", []string{metricLabelPeer, metricLabelNetworkInstance}),

		// Forward pool events
		fwdCongestionEvents:  reg.CounterVec("ze_forward_congestion_events_total", "Channel full events (onset).", []string{metricLabelPeer, metricLabelNetworkInstance}),
		fwdCongestionResume:  reg.CounterVec("ze_forward_congestion_resumed_total", "Channel resumed from congestion.", []string{metricLabelPeer, metricLabelNetworkInstance}),
		fwdBufferDeniedTotal: reg.Counter("ze_forward_buffer_denied_total", "Buffer denials due to congestion backpressure (AC-2)."),
		fwdTeardownTotal:     reg.Counter("ze_forward_congestion_teardown_total", "Forced session teardowns due to pool exhaustion (AC-4)."),

		wellKnownSuppressed: reg.CounterVec(
			"ze_bgp_wellknown_community_suppressed_total",
			"Routes withheld from a destination peer by an RFC 1997 well-known community.",
			[]string{"community", metricLabelNetworkInstance},
		),

		adjOutSuppressed: reg.CounterVec("ze_bgp_adj_rib_out_suppressed_total",
			"Routes not sent to a peer because its Adj-RIB-Out already held them with the same attributes.", []string{metricLabelPeer, metricLabelNetworkInstance}),
		adjOutWithheld: reg.CounterVec("ze_bgp_adj_rib_out_withheld_total",
			"Route withdrawals not sent to a peer because the session had advertised nothing for them to name.", []string{metricLabelPeer, metricLabelNetworkInstance}),
		adjOutHeldForRIB: reg.CounterVec("ze_bgp_adj_rib_out_held_for_rib_total",
			"Direct route withdrawals held back from a peer because the RIB's selected route holds the prefix.", []string{metricLabelPeer, metricLabelNetworkInstance}),

		asSetWithdrawn: reg.CounterVec(
			"ze_bgp_as_set_withdrawn_total",
			"Routes written as withdrawals because their AS_PATH or AS4_PATH held an AS_SET or AS_CONFED_SET (RFC 9774 Section 3).",
			[]string{metricLabelNetworkInstance},
		),

		rsPrependApplied: reg.CounterVec(
			"ze_bgp_rs_prepend_applied_total",
			"UPDATEs written to a route-server client carrying the AS_PATH prepend a route's large control community requested for that client (RFC 7947 Section 2.2.2.1).",
			[]string{metricLabelNetworkInstance},
		),
		rsLargeControlStripped: reg.CounterVec(
			"ze_bgp_rs_large_control_community_stripped_total",
			"LARGE_COMMUNITY values in the route server's own namespace removed from UPDATEs written to route-server clients.",
			[]string{metricLabelNetworkInstance},
		),

		updateModifyFailed: reg.CounterVec(
			"ze_bgp_update_modify_failed_total",
			"Egress modifications that could not be applied, so the route was suppressed for that destination.",
			[]string{"reason", metricLabelNetworkInstance},
		),

		// Config + operational
		configReloads:      reg.Counter("ze_config_reloads_total", "Successful config reloads."),
		configReloadErrors: reg.CounterVec("ze_config_reload_errors_total", "Failed config reloads.", []string{"error_type"}),
		peersAddedTotal:    reg.CounterVec("ze_peers_added_total", "Peers added via config.", []string{metricLabelNetworkInstance}),
		peersRemovedTotal:  reg.CounterVec("ze_peers_removed_total", "Peers removed via config.", []string{metricLabelNetworkInstance}),
		captureDroppedEvents: reg.CounterVec("ze_bgp_capture_dropped_events_total",
			"Protocol event capture records shed because the writer queue was full.", []string{metricLabelPeer, metricLabelNetworkInstance}),

		// Wire layer
		wireBytesRecv:   reg.CounterVec("ze_wire_bytes_received_total", "Bytes read from TCP.", []string{metricLabelPeer, metricLabelNetworkInstance}),
		wireBytesSent:   reg.CounterVec("ze_wire_bytes_sent_total", "Bytes written to TCP.", []string{metricLabelPeer, metricLabelNetworkInstance}),
		wireReadErrors:  reg.CounterVec("ze_wire_read_errors_total", "Socket read failures.", []string{metricLabelPeer, metricLabelNetworkInstance}),
		wireWriteErrors: reg.CounterVec("ze_wire_write_errors_total", "Socket write failures.", []string{metricLabelPeer, metricLabelNetworkInstance}),
		attrSpanSpill: reg.CounterVec("ze_bgp_update_span_spill_total",
			"Received UPDATEs whose attribute count exceeded the inline span capacity.", []string{metricLabelPeer, metricLabelNetworkInstance}),
		typedNLRIMalformed: reg.CounterVec("ze_bgp_update_nlri_malformed_total",
			"Received typed NLRIs with a malformed body, by what was done with them.", []string{metricLabelPeer, "action", metricLabelNetworkInstance}),
		openBadPeerAS: reg.CounterVec("ze_bgp_open_rejected_bad_peer_as_total",
			"Received OPENs refused with NOTIFICATION 2/2 Bad Peer AS.", []string{metricLabelPeer, metricLabelNetworkInstance}),

		// Startup and connection timing
		pluginStartupSeconds: reg.Histogram("ze_plugin_startup_seconds", "WaitForPluginStartupComplete duration.",
			[]float64{0.01, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 15}),
		apiReadySeconds: reg.Histogram("ze_api_ready_seconds", "WaitForAPIReady duration.",
			[]float64{0.01, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 15}),
		peerDialSeconds: reg.HistogramVec("ze_peer_dial_seconds", "TCP dial duration.",
			[]float64{0.001, 0.005, 0.01, 0.05, 0.1, 0.5, 1, 5}, []string{metricLabelPeer, "result", metricLabelNetworkInstance}),
		peerConnectAttemptSeconds: reg.HistogramVec("ze_peer_connect_attempt_seconds", "Full connection attempt (runOnce) duration.",
			[]float64{0.1, 0.5, 1, 5, 10, 30, 60, 300}, []string{metricLabelPeer, metricLabelNetworkInstance}),
		peerConnectAttempts: reg.CounterVec("ze_peer_connect_attempts_total", "Connection attempts.", []string{metricLabelPeer, metricLabelNetworkInstance}),
		peerBackoffSeconds: reg.HistogramVec("ze_peer_backoff_seconds", "Backoff wait duration before retry.",
			[]float64{1, 2, 5, 10, 30, 60, 120}, []string{metricLabelPeer, metricLabelNetworkInstance}),

		// RFC 4486: Prefix limit metrics
		prefixCount:           reg.GaugeVec("ze_bgp_prefix_count", "Current prefix count per family.", []string{metricLabelPeer, metricLabelFamily, metricLabelMode, metricLabelNetworkInstance}),
		prefixMaximum:         reg.GaugeVec("ze_bgp_prefix_maximum", "Configured hard maximum per family.", []string{metricLabelPeer, metricLabelFamily, metricLabelNetworkInstance}),
		prefixWarning:         reg.GaugeVec("ze_bgp_prefix_warning", "Configured warning threshold per family.", []string{metricLabelPeer, metricLabelFamily, metricLabelNetworkInstance}),
		prefixWarningExceeded: reg.GaugeVec("ze_bgp_prefix_warning_exceeded", "1 if count >= warning for this family.", []string{metricLabelPeer, metricLabelFamily, metricLabelMode, metricLabelNetworkInstance}),
		prefixRatio:           reg.GaugeVec("ze_bgp_prefix_ratio", "Current prefix count / maximum (0.0 to 1.0+).", []string{metricLabelPeer, metricLabelFamily, metricLabelMode, metricLabelNetworkInstance}),
		prefixExceededTotal:   reg.CounterVec("ze_bgp_prefix_maximum_exceeded_total", "Times this family exceeded maximum.", []string{metricLabelPeer, metricLabelFamily, metricLabelMode, metricLabelNetworkInstance}),
		prefixTeardownTotal:   reg.CounterVec("ze_bgp_prefix_teardown_total", "Times session torn down for prefix limit.", []string{metricLabelPeer, metricLabelNetworkInstance}),
		prefixStale:           reg.GaugeVec("ze_bgp_prefix_stale", "1 if prefix data is older than 6 months.", []string{metricLabelPeer, metricLabelNetworkInstance}),

		// draft-abraitis-idr-addpath-paths-limit Section 3: the receive ceiling
		pathsLimitRefused: reg.CounterVec("ze_bgp_paths_limit_refused_total", "Received paths refused over the PATHS-LIMIT Ze advertised.", []string{metricLabelPeer, metricLabelFamily, metricLabelNetworkInstance}),
		// draft-abraitis-idr-addpath-paths-limit Section 1: the send election
		pathsLimitElectionFailed: reg.CounterVec("ze_bgp_paths_limit_election_failed_total", "Contested routes sent in arrival order because the RIB could not rank their paths under the peer's PATHS-LIMIT.", []string{metricLabelPeer, metricLabelFamily, metricLabelNetworkInstance}),
	}
	m.seedInstanceSeries(networkinstance.DefaultName)
	return m
}

// bindPeerGauges gives the published peer the series named by its endpoint and
// network instance, with their current values. The caller MUST hold r.mu so
// publication and removal are serialized.
func (m *reactorMetrics) bindPeerGauges(key netip.AddrPort, peer *Peer) {
	peer.mu.Lock()
	defer peer.mu.Unlock()
	instLabel := metricInstanceLabel(peer.settings.NetworkInstance)
	peer.fsmStateGauge = metrics.SeedGaugeSeries(m.peerFSMState, peer.fsmStateGaugeValueLocked(), key.String(), instLabel)
	peer.filterWaitGauge = metrics.SeedGaugeSeries(m.filterWait, peer.filterWaitGaugeValueLocked(), key.String(), instLabel)
	peer.addressWait.gauge = metrics.SeedGaugeSeries(m.addressWait, peer.addressWaitGaugeValueLocked(), key.String(), instLabel)
}

// deletePeerGauges revokes writes before deleting the series bindPeerGauges
// made. The caller MUST hold r.mu so the key cannot be published again during
// deletion.
func (m *reactorMetrics) deletePeerGauges(key netip.AddrPort, peer *Peer) {
	peer.mu.Lock()
	defer peer.mu.Unlock()
	instLabel := metricInstanceLabel(peer.settings.NetworkInstance)
	peer.fsmStateGauge = nil
	m.peerFSMState.Delete(key.String(), instLabel)
	peer.filterWaitGauge = nil
	m.filterWait.Delete(key.String(), instLabel)
	peer.addressWait.gauge = nil
	m.addressWait.Delete(key.String(), instLabel)
}

// filterWaitGaugeValueLocked returns 1 while an import filter keeps the peer
// from starting, before its dial or before Ze's OPEN, and 0 otherwise. The
// caller MUST hold p.mu.
func (p *Peer) filterWaitGaugeValueLocked() float64 {
	if p.filterWait != "" {
		return 1
	}
	return 0
}

// setSessionLocked publishes or releases the peer's selected session and its
// gauge together. The caller MUST hold p.mu for writing.
func (p *Peer) setSessionLocked(session *Session) {
	p.session = session
	p.updateFSMStateGaugeLocked()
}

// observeSessionFSMState answers a transition only for the selected session.
// A callback can wait in the FSM's queue, so read the FSM's current state
// while holding p.mu, which also serializes session changes and peer removal.
func (p *Peer) observeSessionFSMState(session *Session) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.session == session {
		p.updateFSMStateGaugeLocked()
	}
}

// updateFSMStateGaugeLocked writes only a series the peer still owns.
// The caller MUST hold p.mu for writing.
func (p *Peer) updateFSMStateGaugeLocked() {
	if p.fsmStateGauge != nil {
		p.fsmStateGauge.Set(p.fsmStateGaugeValueLocked())
	}
}

// fsmStateGaugeValueLocked returns the RFC number for the current session or
// Idle while none is attached. The caller MUST hold p.mu.
func (p *Peer) fsmStateGaugeValueLocked() float64 {
	state := fsmstate.Idle
	if p.session != nil {
		state = p.session.State()
	}
	value, valid := state.Number()
	if !valid {
		panic("BUG: session FSM reported an unknown state")
	}
	return float64(value)
}

// metricsUpdateLoop periodically refreshes gauges that are read from snapshots
// rather than incremented on events. Runs until the reactor context is canceled.
func (r *Reactor) metricsUpdateLoop() {
	ticker := r.clock.NewTicker(metricsUpdateInterval())
	defer ticker.Stop()

	for {
		select {
		case <-r.ctx.Done():
			return
		case <-ticker.C():
			r.updatePeriodicMetrics()
		}
	}
}

// updatePeriodicMetrics refreshes snapshot-based gauges, and the per-peer
// Adj-RIB-Out counters whose counts live in atomics on the write path. NOT
// safe for concurrent use: metricsUpdateLoop is its one caller in the daemon.
func (r *Reactor) updatePeriodicMetrics() {
	m := r.rmetrics
	if m == nil {
		return
	}

	now := r.clock.Now()

	// Uptime
	m.uptimeSeconds.Set(now.Sub(r.startTime).Seconds())

	// Cache entries
	m.cacheEntries.Set(float64(r.recentUpdates.Len()))

	// Per-peer session duration, and the RFC 4271 Section 8 ConnectRetryCounter.
	// The counter is refreshed here rather than at each FSM mutation because
	// its producers live in the fsm package, which has no metrics registry;
	// a snapshot gauge reads the same value with no coupling.
	r.mu.RLock()
	r.forEachPeerLocked(func(k peerKey, peer *Peer) {
		label := peer.peerAddrLabel()
		instLabel := metricInstanceLabel(k.instance)
		if est := peer.EstablishedAt(); !est.IsZero() {
			m.sessionDuration.With(label, instLabel).Set(now.Sub(est).Seconds())
		}
		m.connectRetryCounter.With(label, instLabel).Set(float64(peer.ConnectRetryCounter()))
		m.exportAdjRIBOutCounters(label, instLabel, &peer.adjOut)
	})
	r.mu.RUnlock()

	// Forward pool workers + overflow metrics
	if r.fwdPool != nil {
		m.forwardWorkersActive.Set(float64(r.fwdPool.WorkerCount()))

		// AC-18: pool utilization ratio
		m.poolUsedRatio.Set(r.fwdPool.poolUsedRatio())

		// AC-17: per-destination overflow depth
		for k, depth := range r.fwdPool.overflowDepthsByInstance() {
			m.overflowItems.With(k.peer, metricInstanceLabel(k.instance)).Set(float64(depth))
		}

		// AC-16: per-source overflow ratio
		for peer, ratio := range r.fwdPool.sourceOverflowRatios() {
			m.overflowRatio.With(peer, networkinstance.DefaultName).Set(ratio)
		}
	}
}

// exportAdjRIBOutCounters adds to the peer's three Adj-RIB-Out counters what
// out counted since the previous refresh. The counts only grow for the life of
// the Peer (adjRIBOut.reset keeps them), so each delta is never negative. NOT
// safe for concurrent use: the caller is updatePeriodicMetrics, the only writer
// of out.exported.
func (m *reactorMetrics) exportAdjRIBOutCounters(label, instLabel string, out *adjRIBOut) {
	addCountDelta(m.adjOutSuppressed.With(label, instLabel), out.suppressedCount(), &out.exported.suppressed)
	addCountDelta(m.adjOutWithheld.With(label, instLabel), out.withheldCount(), &out.exported.withheld)
	addCountDelta(m.adjOutHeldForRIB.With(label, instLabel), out.HeldForRIBCount(), &out.exported.heldForRIB)
}

// addCountDelta adds count minus the part already exported to counter, then
// records count as exported. NOT safe for concurrent use.
func addCountDelta(counter metrics.Counter, count uint64, exported *uint64) {
	counter.Add(float64(count - *exported))
	*exported = count
}

// seedInstanceSeries publishes the counters that only the network instance
// labels, at zero where the instance has not counted yet. A labeled counter
// has no series until its first use, so without this a scrape cannot tell "no
// peer was removed" from "not measured", and a rate misses the first event.
// deleteInstanceSeries removes the same series.
func (m *reactorMetrics) seedInstanceSeries(instance string) {
	instLabel := metricInstanceLabel(instance)
	m.peersAddedTotal.With(instLabel)
	m.peersRemovedTotal.With(instLabel)
	m.asSetWithdrawn.With(instLabel)
	m.rsPrependApplied.With(instLabel)
	m.rsLargeControlStripped.With(instLabel)
}

// setInfoForInstance moves the ze_info gauge for instance to routerID and
// localAS, and seeds the instance's counters. Deletes the previous series for
// instance so a scrape never reports two identities for one instance. Caller
// MUST hold Reactor.mu.
func (m *reactorMetrics) setInfoForInstance(instance, routerID, localAS string) {
	m.seedInstanceSeries(instance)
	inst := canonicalInstance(instance)
	if m.infoByInstance == nil {
		m.infoByInstance = make(map[string][2]string)
	}
	instLabel := metricInstanceLabel(inst)
	if prev, ok := m.infoByInstance[inst]; ok {
		if prev[0] == routerID && prev[1] == localAS {
			return
		}
		m.info.Delete(m.infoVersion, prev[0], prev[1], instLabel)
	}
	m.info.With(m.infoVersion, routerID, localAS, instLabel).Set(1)
	m.infoByInstance[inst] = [2]string{routerID, localAS}
}

// deleteInstanceSeries removes per-instance metric series when a named network
// instance is removed. Caller MUST hold Reactor.mu.
func (m *reactorMetrics) deleteInstanceSeries(instance string) {
	inst := canonicalInstance(instance)
	instLabel := metricInstanceLabel(inst)
	if prev, ok := m.infoByInstance[inst]; ok {
		m.info.Delete(m.infoVersion, prev[0], prev[1], instLabel)
		delete(m.infoByInstance, inst)
	}
	m.peersConfigured.Delete(instLabel)
	m.peersAddedTotal.Delete(instLabel)
	m.peersRemovedTotal.Delete(instLabel)
	m.asSetWithdrawn.Delete(instLabel)
	m.rsPrependApplied.Delete(instLabel)
	m.rsLargeControlStripped.Delete(instLabel)
}
