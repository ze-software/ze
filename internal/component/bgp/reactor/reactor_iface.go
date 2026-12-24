// Design: docs/architecture/bgp/interface-event-reactions.md -- BGP reactions to interface events
// RFC: standards/rfc/short/rfc2545.md — the Section 3 link-local condition is re-settled on an address or neighbor change
// Overview: reactor.go — Reactor struct and lifecycle

package reactor

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"sync"
	"syscall"

	bgpserver "github.com/ze-software/ze/internal/component/bgp/server"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/report"
)

// bgpListenerReadyPayload is the JSON payload emitted by the reactor on
// (bgp, listener-ready) so config-transaction readiness waiters know a peer's
// local address is bound and ready.
type bgpListenerReadyPayload struct {
	Address string `json:"address"`
}

// refreshPeerLinkScopesMu serializes refreshPeerLinkScopes across its two
// callers. It is package-level because the Reactor struct belongs to
// reactor.go; serializing refreshes of distinct reactors costs nothing a
// test can see.
var refreshPeerLinkScopesMu sync.Mutex

// watchNeighborTable is the watch neighborWatchWorker starts. It is
// network.WatchNeighbors; a test replaces it and restores it in t.Cleanup,
// because the table registry is a one-shot slot filled by the interface
// component's init().
var watchNeighborTable = network.WatchNeighbors

// waitNeighborWatch is the wait between two neighbor watch starts. It is
// waitTableWatchRetry; a test replaces it to record the delays without
// sleeping through them, and restores it in t.Cleanup.
var waitNeighborWatch = waitTableWatchRetry

// errNeighborWatchEnded is the state of a watch that closed its channel while
// the reactor ran. The interface component's watch follows a replaced backend
// itself (watchIPv6Neighbors), so a close is a watch that failed: its kernel
// subscription ended, or the backend was closed with nothing in its place.
// The worker starts a new one after a delay.
var errNeighborWatchEnded = errors.New("the neighbor table watch ended; ze starts it again")

// startNeighborWatch starts neighborWatchWorker on the reactor's wait group.
// MUST be called after r.ctx is set, from StartWithContext.
func (r *Reactor) startNeighborWatch() {
	ctx := r.ctx
	r.wg.Go(func() { r.neighborWatchWorker(ctx) })
}

// neighborWatchWorker is the long-lived worker that keeps every live peer's
// neighbor view current. The Link-Local of a third-party next hop is derived
// from two entries (its global and the Link-Local with the same link-layer
// address), so each watch signal re-reads the table whole, once for every
// peer (refreshPeerLinkScopes). The refresh skip compares whole tables, so a
// change anywhere in the neighbor table rebuilds every live peer's snapshot
// once.
//
// superviseTableWatch keeps the watch open and starts it again after a
// failure. A replaced interface backend never closes the watch's channel,
// because the watch moves to the backend that replaced it. Every state the
// worker reaches is published (noteNeighborWatch), so a next hop sent without
// its router's Link-Local says whether the table it was answered from is
// watched.
//
// RFC 2545 Section 3 binds the form of each advertisement; when a neighbor
// table change moves a peer's effective Link-Local answer,
// refreshPeerLinkScopes publishes the new snapshot and signals that peer's
// readvertise worker without blocking this watch goroutine.
func (r *Reactor) neighborWatchWorker(ctx context.Context) {
	// published is the last state this worker stored. A later StartWithContext
	// starts a new worker: leave no state of this run behind for views built
	// before that worker publishes its own, and never erase the state the new
	// worker already published.
	var published *neighborWatchState
	defer func() { r.neighborWatch.CompareAndSwap(published, nil) }()
	changes, err := watchNeighborTable(ctx)
	r.superviseTableWatch(ctx, tableWatch{
		start: watchNeighborTable,
		wait:  waitNeighborWatch,
		ended: errNeighborWatchEnded,
		running: func() {
			published, _ = r.noteNeighborWatch(neighborWatchState{status: neighborWatchRunning})
			r.refreshPeerLinkScopes()
		},
		changed: r.refreshPeerLinkScopes,
		stopped: func(err error) {
			var changed bool
			published, changed = r.noteNeighborWatch(neighborWatchState{status: neighborWatchStopped, err: err})
			if changed {
				r.refreshPeerLinkScopes()
			}
		},
	}, changes, err)
}

// noteNeighborWatch publishes state, logs it when it differs from the state
// before, and answers the stored pointer and whether the state changed. The
// caller then refreshes every live peer so each view carries the new state: a
// view built while the table was watched would otherwise go on claiming it
// is. The worker keeps the pointer to clear only its own state when it ends.
func (r *Reactor) noteNeighborWatch(state neighborWatchState) (*neighborWatchState, bool) {
	previous := r.neighborWatchState()
	stored := &state
	r.neighborWatch.Store(stored)
	if previous.equal(state) {
		return stored, false
	}
	switch state.status {
	case neighborWatchRunning:
		reactorLogger().Info("watching the kernel neighbor table for RFC 2545 third-party link-local next hops")
	case neighborWatchStopped:
		reactorLogger().Warn("the kernel neighbor table is not watched: a change to a router's neighbor entry is not seen until the watch runs again",
			"code", codeDoctorBGPNeighborWatchStopped, "error", state.err, "remedy", neighborWatchFix(state.err), "fix", "ze show neighbor | limit family ipv6")
	case neighborWatchNotStarted:
		panic("BUG: the neighbor watch worker published the not-started state")
	default:
		panic("BUG: invalid neighbor watch status")
	}
	return stored, true
}

// neighborWatchState answers the state the worker last published, or
// not started before it published one.
func (r *Reactor) neighborWatchState() neighborWatchState {
	if state := r.neighborWatch.Load(); state != nil {
		return *state
	}
	return neighborWatchState{status: neighborWatchNotStarted}
}

// linkTableRead holds one ordered snapshot of the host interface address table
// and IPv6 neighbor table read under Reactor.readLinkTablesMu.
type linkTableRead struct {
	addresses []netip.Prefix
	addrErr   error
	connected []netip.Prefix
	neighbors neighborView
	seq       uint64
}

func maskedConnectedPrefixes(addresses []netip.Prefix) []netip.Prefix {
	if len(addresses) == 0 {
		return nil
	}
	connected := make([]netip.Prefix, len(addresses))
	for i, address := range addresses {
		connected[i] = address.Masked()
	}
	return connected
}

// readLinkTables reads the host interface address table and neighbor table
// under the leaf mutex readLinkTablesMu (taking no other lock) and numbers the
// read monotonically so every publisher (watch fan-out, reload, establishment)
// can keep the newer read inside Peer.scopePublishMu.
func (r *Reactor) readLinkTables() linkTableRead {
	watch := r.neighborWatchState()
	r.readLinkTablesMu.Lock()
	addresses, addrErr := readAddressTable()
	neighbors := readNeighborView(watch)
	r.linkTableSeq++
	seq := r.linkTableSeq
	r.readLinkTablesMu.Unlock()

	return linkTableRead{
		addresses: addresses,
		addrErr:   addrErr,
		connected: maskedConnectedPrefixes(addresses),
		neighbors: neighbors,
		seq:       seq,
	}
}

// readLinkTables reads the host interface address table and neighbor table
// through the peer's reactor when one is attached, or directly in reactorless
// unit tests.
func (p *Peer) readLinkTables() linkTableRead {
	if p.reactor != nil {
		return p.reactor.readLinkTables()
	}
	return readLinkTablesUnnumbered()
}

// readLinkTablesUnnumbered reads both tables for a peer or a session that has no
// reactor to number the read.
func readLinkTablesUnnumbered() linkTableRead {
	addresses, addrErr := readAddressTable()
	neighbors := readNeighborView(neighborWatchState{})
	return linkTableRead{
		addresses: addresses,
		addrErr:   addrErr,
		connected: maskedConnectedPrefixes(addresses),
		neighbors: neighbors,
	}
}

// refreshPeerLinkScopes re-reads the host interface and neighbor tables once
// through readLinkTables and publishes the new scope (and forwarding facts for
// live sessions) for every peer. When a live peer's effective RFC 2545 /
// RFC 4659 / third-party Link-Local answer changes, refreshForwardFactsIfLiveFrom
// raises Peer.scopeGeneration and signals the peer's readvertise worker.
//
// Section 3 decides the next-hop wire form against the subnets this host is
// attached to, and the snapshot that answers it is published at session
// establishment, at config reload, and here on address or neighbor watch events.
// Storing the scope for peers without a session (while leaving their fwdFacts
// nil) ensures an establishment whose table read preceded a change finds the
// newer scope under Peer.scopePublishMu.
//
// It runs on addressWatchWorker for an address change and on
// neighborWatchWorker for a neighbor change; refreshPeerLinkScopesMu serializes
// the two watches, while Peer.scopePublishMu orders every publisher of one peer.
// It MUST NOT hold reactor.mu while refreshing, so the peer list is copied
// under the read lock and the lock is released before any peer is touched.
func (r *Reactor) refreshPeerLinkScopes() {
	refreshPeerLinkScopesMu.Lock()
	defer refreshPeerLinkScopesMu.Unlock()
	r.mu.RLock()
	peers := make([]*Peer, 0, len(r.peers))
	for _, peer := range r.peers {
		peers = append(peers, peer)
	}
	r.mu.RUnlock()

	if len(peers) == 0 {
		return
	}

	tables := r.readLinkTables()
	if tables.addrErr != nil {
		r.linkScopeFailure.Store(&watchRefreshFailure{tables.addrErr})
		reactorLogger().Error("refresh receive NEXT_HOP addresses", "error", tables.addrErr, "code", codeDoctorBGPAddressReadFailed, "fix", "ze show interface | summary")
	} else {
		r.linkScopeFailure.Store(nil)
	}
	if tables.neighbors.err != nil {
		r.neighborRefreshFailure.Store(&watchRefreshFailure{tables.neighbors.err})
	} else {
		r.neighborRefreshFailure.Store(nil)
	}
	for _, peer := range peers {
		peer.mu.RLock()
		session := peer.session
		peer.mu.RUnlock()
		if session != nil {
			session.mu.RLock()
			conn := session.conn
			session.mu.RUnlock()
			if conn != nil {
				if session.refreshNextHopScope(tables, conn) {
					// The route lookup this asks for is a kernel call, and the
					// ROUTE-REFRESH that can follow it is a socket write. Both run
					// on the peer's worker, never here.
					peer.wakeSenderRecheck()
				}
			}
		}
		// An interface burst delivers one event per address, and the kernel already
		// holds every address of the burst by the time the first event is delivered.
		// Events 2..N therefore read a table identical to the one this peer's scope
		// was built from, and rebuilding on an identical table allocates a linkScope
		// and a forwarding-facts snapshot per peer per event to reach the same
		// answer. advanceScopeTableSeq still records the newer tableSeq under
		// scopePublishMu so an in-flight older read cannot overwrite it.
		//
		// This guard belongs here and NOT in refreshForwardFactsIfLiveFrom
		// (peer_forward_facts.go). That function is also the settings-apply path
		// (peer_settings_apply.go), which changes inputs the interface table says
		// nothing about, and must rebuild every time.
		if scope := peer.llScope.Load(); scope != nil && slices.Equal(scope.connected, tables.connected) && scope.neighbors.equal(tables.neighbors) {
			if peer.advanceScopeTableSeq(tables.seq, tables.connected, tables.neighbors) {
				continue
			}
		}
		peer.refreshForwardFactsIfLiveSeq(tables.connected, tables.neighbors, tables.seq)
	}
}

// listenPortsAt returns the ports the configuration wants a listener on at
// addr, by the rule the start uses (listenerSpecs): a passive peer or dynamic
// group bound to addr, each at its own listen port. It is empty when nothing
// accepts connections on addr.
// Caller MUST hold r.mu (read or write).
func (r *Reactor) listenPortsAt(addr netip.Addr) []int {
	var ports []int
	for _, spec := range r.listenerSpecs() {
		if sameTransportAddress(spec.addr, addr) {
			ports = append(ports, spec.port)
		}
	}
	return ports
}

// addressBound reports whether any peer or dynamic group names addr as its
// local address, whether it listens or only dials out.
// Caller MUST hold r.mu (read or write).
func (r *Reactor) addressBound(addr netip.Addr) bool {
	for _, peer := range r.peers {
		if sameTransportAddress(peer.Settings().LocalAddress, addr) {
			return true
		}
	}
	for _, dg := range r.dynamicGroups {
		if dg.Settings == nil {
			continue
		}
		if sameTransportAddress(dg.Settings.LocalAddress, addr) {
			return true
		}
	}
	return false
}

// handleAddressAdded starts the listeners the configuration wants on an
// address that appeared (listenPortsAt): one per listen port of the passive
// peers and dynamic groups bound to it, and none for a peer that only dials
// out. When every one of them is up it emits (bgp, listener-ready) so config
// transaction readiness waiters can settle. An address bound only by peers
// that dial out owes no listener, so it is ready as soon as it appears and the
// event goes out at once. It runs on addressWatchWorker and MUST be called
// without reactor.mu held.
//
// It answers false only when the address cannot be bound YET: an IPv6
// address still in duplicate address detection is in the table, and the
// kernel refuses to bind it (EADDRNOTAVAIL) until DAD clears its tentative
// flag. startListenerForAddressPort then answers nil and opens nothing, because
// the listener waits. That clearing is an address update of its own, so the worker leaves
// the address unrecorded and tries again on the next signal. The retry
// re-opens nothing already up, because startListenerForAddressPort returns
// nil for a key it already holds.
func (r *Reactor) handleAddressAdded(addr netip.Addr) bool {
	r.mu.Lock()
	bound := r.addressBound(addr)
	ports := r.listenPortsAt(addr)
	startErrs := make([]error, len(ports))
	waits := false
	for i, port := range ports {
		startErrs[i] = r.startListenerForAddressPort(addr, port)
		if startErrs[i] != nil {
			continue
		}
		if _, _, open := r.listenerForAddressPort(addr, port); !open {
			waits = true
		}
	}
	r.mu.Unlock()

	if !bound {
		return true
	}
	if len(ports) > 0 {
		reactorLogger().Info("iface: address added, starting listeners",
			"address", addr, "ports", ports)
	}

	usable := !waits
	ready := !waits
	for i, startErr := range startErrs {
		if startErr == nil {
			continue
		}
		ready = false
		port := ports[i]
		// A stopping reactor refuses the listener by design (reactor.go, the
		// r.stopping read in startListenerForAddressPort), and this handler runs
		// on the address watch worker, which ends only with the cancel -- so any
		// address change during a shutdown lands here. That is the seal working,
		// not an operator's problem, and Error would put it in front of them on
		// every stop that meets an address change.
		if errors.Is(startErr, errReactorStopping) {
			reactorLogger().Debug("iface: listener not started, reactor is stopping",
				"address", addr, "port", port)
			continue
		}
		if errors.Is(startErr, syscall.EADDRNOTAVAIL) {
			reactorLogger().Info("iface: address not usable yet, the listener starts when the kernel reports it usable",
				"address", addr, "port", port, "error", startErr)
			usable = false
			continue
		}
		// The refusal names the address, port and owner, and its own fix:
		// CAP_NET_BIND_SERVICE for a privileged port, the holder of a port in
		// use (startListenerForAddressPort, listenRefusal).
		logListenRefusal(startErr)
	}
	if !ready {
		return usable
	}
	if r.eventBus != nil {
		readyPayload, _ := json.Marshal(bgpListenerReadyPayload{Address: addr.String()})
		if _, emitErr := r.eventBus.Emit(bgpevents.Namespace, bgpevents.EventListenerReady, string(readyPayload)); emitErr != nil {
			addrStr := addr.String()
			reactorLogger().Warn("iface: listener-ready event not delivered",
				"code", bgpserver.CodeDoctorBGPPluginEventsUndelivered,
				"address", addrStr,
				"event", bgpevents.EventListenerReady,
				"why", "interface migration waiters or plugins watching listener readiness may time out or miss this address",
				"fix", bgpserver.PluginEventsUndeliveredFix,
				"error", emitErr)
			report.RaiseErrorFixOnce(reportSourceBGP, bgpserver.CodeDoctorBGPPluginEventsUndelivered, addrStr,
				report.FitMessage("BGP listener-ready event after interface address add was not delivered for "+addrStr+": "+emitErr.Error()),
				bgpserver.PluginEventsUndeliveredFix, wellKnownScanLogInterval)
		}
	}
	return true
}

// handleAddressRemoved stops every listener on an address that was removed,
// at any port. Nothing can accept on an address the host no longer holds, so
// the stop does not ask the configuration which ports it wants: a peer on a
// port of its own loses its listener, and so does a listener a reload left
// with no claimant (installDynamicGroupsLocked leaves a removed group's socket
// open, because it may be shared with a peer and closing it is the
// peer-removal path's decision). It runs on addressWatchWorker and MUST be
// called without reactor.mu held.
func (r *Reactor) handleAddressRemoved(addr netip.Addr) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for lkey, listener := range r.listeners {
		// startListenerForAddressPort builds every key with net.JoinHostPort,
		// so each one parses back to the address and port it was bound to.
		bound, err := netip.ParseAddrPort(lkey)
		if err != nil {
			reportEngineDefect("listener address",
				"Ze could not read the address of a listener it installed. That listener is still running.")
			reactorLogger().Error("iface: listener key is not an address and port, its listener is left running",
				"code", diagnostic.CodeDoctorInternalDefect,
				"key", lkey, "error", err,
				"fix", "none: this is a ze defect, report it with this log line")
			continue
		}
		if !sameTransportAddress(bound.Addr(), addr) {
			continue
		}
		reactorLogger().Info("iface: address removed, stopping listener",
			"address", addr, "port", bound.Port())
		listener.Stop()
		delete(r.listeners, lkey)
	}
}
