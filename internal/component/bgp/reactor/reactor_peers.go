// Design: docs/architecture/core-design.md — peer add/remove/lookup
// RFC: standards/rfc/short/rfc4271.md — ManualStop seals a stopping reactor against a new peer
// RFC: standards/rfc/short/rfc7911.md — a removed peer's Path Identifiers are released
// RFC: standards/rfc/short/rfc8654.md — a peer's outgoing pool is sized for extended messages
// Overview: reactor.go — BGP reactor event loop and peer management
// Related: created_peer_in_range.go — the refusal of an address a dynamic group accepts

package reactor

import (
	"context"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"strconv"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/opererr"
)

// parsePeerAddrToKey converts a peer address string (bare IP or "ip:port") to a
// netip.AddrPort map key. Bare IPs get DefaultBGPPort. Invalid strings return a
// zero AddrPort (which will simply not match any peer in the map).
func parsePeerAddrToKey(s string) netip.AddrPort {
	// Try as "ip:port" first.
	if ap, err := netip.ParseAddrPort(s); err == nil {
		return ap
	}
	// Try as bare IP with default port.
	if addr, err := netip.ParseAddr(s); err == nil {
		return netip.AddrPortFrom(addr, DefaultBGPPort)
	}
	return netip.AddrPort{}
}

// findPeerByAddr looks up a peer by address in the default instance, trying
// default port first.
// Must be called with r.mu held (RLock or Lock).
func (r *Reactor) findPeerByAddr(addr netip.Addr) (*Peer, bool) {
	return r.findPeerByAddrInInstance("", addr)
}

// findPeerByAddrInInstance looks up a peer by address in instance, trying
// default port first. Falls back to iterating peers by IP for non-standard port
// peers, and for a link-local peer whose interface is spelled another way or is
// that of its local address (peerIsAt).
// Must be called with r.mu held (RLock or Lock).
func (r *Reactor) findPeerByAddrInInstance(instance string, addr netip.Addr) (*Peer, bool) {
	peers := r.peerMapLocked(instance)
	// Fast path: default port (standard BGP)
	if peer, ok := peers[peerKeyFromAddrPort(addr, DefaultBGPPort)]; ok {
		return peer, true
	}
	// A default-port peer still wins when its interface is spelled as an alias, or
	// comes from its local address.
	for key, peer := range peers {
		if key.Port() != DefaultBGPPort {
			continue
		}
		if peerIsAt(peer.Settings(), addr) {
			return peer, true
		}
	}
	// Slow path: search by IP (custom per-peer ports)
	for _, peer := range peers {
		if peerIsAt(peer.Settings(), addr) {
			return peer, true
		}
	}
	return nil, false
}

// findPeerKeyByAddr looks up a peer's map key and peer by address in the
// default instance. Must be called with r.mu held.
func (r *Reactor) findPeerKeyByAddr(addr netip.Addr) (netip.AddrPort, *Peer, bool) {
	return r.findPeerKeyByAddrInInstance("", addr)
}

// findPeerKeyByAddrInInstance looks up a peer's map key and peer by address in
// instance. Must be called with r.mu held.
func (r *Reactor) findPeerKeyByAddrInInstance(instance string, addr netip.Addr) (netip.AddrPort, *Peer, bool) {
	peers := r.peerMapLocked(instance)
	key := peerKeyFromAddrPort(addr, DefaultBGPPort)
	if peer, ok := peers[key]; ok {
		return key, peer, true
	}
	for k, peer := range peers {
		if k.Port() != DefaultBGPPort {
			continue
		}
		if peerIsAt(peer.Settings(), addr) {
			return k, peer, true
		}
	}
	for k, peer := range peers {
		if peerIsAt(peer.Settings(), addr) {
			return k, peer, true
		}
	}
	return netip.AddrPort{}, nil, false
}

// peerListenPort returns the port to listen on for a peer.
//
// A peer naming connection > local > port gets a listener of its own on it; the
// rest share the daemon's port. The value read here is LocalPort and never Port,
// because Port is the REMOTE endpoint, the port Ze dials. Both leaves wrote Port
// until 2026-09-06, so a config naming both listened on the port of the peer
// rather than the port the operator asked for (peer_settings.go).
func (r *Reactor) peerListenPort(s *PeerSettings) int {
	return listenPortFor(s, r.instancePortLocked(s.NetworkInstance))
}

// listenPortFor is peerListenPort with the daemon's port passed in, so the
// same rule answers for a reactor and for a configuration read with no
// reactor (gtsmPeersFromResolvedTree). A daemon port of zero means the
// default.
func listenPortFor(s *PeerSettings, daemonPort int) int {
	if s.LocalPort != 0 && s.LocalPort != DefaultBGPPort {
		return int(s.LocalPort)
	}
	if daemonPort != 0 {
		return daemonPort
	}
	return DefaultBGPPort
}

// AddPeer adds a peer to the reactor.
func (r *Reactor) AddPeer(settings *PeerSettings) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.addPeerLocked(settings)
}

// addPeerLocked is AddPeer for a caller that holds r.mu for writing, so it can
// record what goes with the peer in the same critical section that publishes it
// (Reactor.AddDynamicPeer).
func (r *Reactor) addPeerLocked(settings *PeerSettings) error {
	// Normalize peer Address for consistent lookup (handles IPv4-mapped IPv6)
	// This ensures connections from 10.0.0.1 match peers configured as ::ffff:10.0.0.1
	//
	// The settings are written only when the normalization changes them. A
	// caller may add again the very settings value an earlier, removed Peer
	// was built on, and that Peer's link-scope publication can still read it
	// from the table-watch worker, which holds no reactor lock
	// (Peer.storeLinkScopeLocked). Settings that were added once are already
	// normalized, so the second add writes nothing and that reader races no
	// write. The reload and operation undo steps do not depend on this: they
	// add a snapshot (Peer.settingsSnapshot, Peer.reloadSettingsSnapshot).
	if address := settings.Address.Unmap(); address != settings.Address {
		settings.Address = address
	}
	inst := canonicalInstance(settings.NetworkInstance)
	if settings.NetworkInstance != inst {
		settings.NetworkInstance = inst
	}
	if err := r.validateInstanceExistsLocked(inst); err != nil {
		return err
	}

	key := settings.PeerKey()
	peers := r.peerMapLocked(inst)
	if _, exists := peers[key]; exists {
		return ErrPeerExists
	}

	// Validate and normalize LocalAddress (only if set)
	if settings.LocalAddress.IsValid() {
		// Normalize IPv4-mapped IPv6 addresses (e.g., ::ffff:192.168.1.1 -> 192.168.1.1),
		// written only when it changes, for the reason given for Address above.
		if local := settings.LocalAddress.Unmap(); local != settings.LocalAddress {
			settings.LocalAddress = local
		}

		// Refuse unspecified local addresses when the peer does not listen.
		if settings.LocalAddress.IsUnspecified() && !settings.Connection.Accept {
			return unspecifiedLocalIPRefusal(settings.Name, settings.GroupName, settings.LocalAddress.String(), settings.IsDynamic)
		}

		// Check self-referential (Address == LocalAddress)
		// Allow for loopback (127.0.0.0/8 or ::1) to support testing with next-hop self
		isLoopback := settings.Address.IsLoopback() && settings.LocalAddress.IsLoopback()
		if settings.Address == settings.LocalAddress {
			if !isLoopback {
				return fmt.Errorf("peer %s: address cannot equal local-address", settings.Address)
			}
		}

		// Linux binds a link-local TCP source to an interface. The dialer
		// supplies that interface through the local address's zone.
		if settings.LocalAddress.Is6() {
			if settings.LocalAddress.IsLinkLocalUnicast() {
				if settings.LocalAddress.Zone() == "" {
					fix := "ze show interface | summary"
					if zone := settings.Address.Zone(); zone != "" {
						if settings.Name != "" {
							target := "set bgp peer " + configtext.QuoteCommandWord(settings.Name)
							if settings.GroupName != "" {
								target = "set bgp group " + configtext.QuoteCommandWord(settings.GroupName)
								if !settings.IsDynamic {
									target += " peer " + configtext.QuoteCommandWord(settings.Name)
								}
							}
							fix = target + " connection local ip " +
								configtext.QuoteCommandWord(settings.LocalAddress.WithZone(zone).String())
						}
					}
					return opererr.New(
						fmt.Sprintf("peer %s: link-local local-address %s has no interface zone", settings.Address, settings.LocalAddress),
						"TCP cannot bind a link-local source unless its interface is specified.",
						fix,
					)
				}
			}
		}

		// Check address family mismatch (IPv4 peer with IPv6 LocalAddress or vice versa)
		// Note: Both Address and LocalAddress are already unmapped at this point
		if settings.Address.Is4() != settings.LocalAddress.Is4() {
			return fmt.Errorf("peer %s: address family mismatch (IPv4/IPv6)", settings.Address)
		}
	}

	// Before binding, scoped spellings are declarations: the same config can
	// still create numeric literal names that change Go's name-first lookup.
	// Once the listener pass runs, additions must obey startup's check against
	// current kernel interfaces; deferred VPP work may remain owed. This covers
	// the listener-open window while running and peersStarted are still false.
	if r.listenersStarted {
		if err := r.validatePeerTransportsInInstanceLocked(inst, settings); err != nil {
			return err
		}
	}

	peer := NewPeer(settings)
	peer.SetClock(r.clock)
	peer.SetDialer(r.dialer)
	peer.SetReactor(r)
	// Set message callback to forward raw bytes to reactor's message receiver
	peer.messageCallback = r.messageReceiverForPeer(peer)
	// A reload that restarts a peer builds this Peer while the RIB's sent routes
	// for the address survive, and their export decisions were the old Peer's.
	peer.raiseExportPolicyFrom(nextMsgID())
	r.putPeerInInstanceLocked(inst, key, peer)
	r.peerGeneration.Add(1)
	if !settings.IsDynamic {
		// This peer can replace one that the startup hold still waits for.
		r.updateDelayOf(inst).adopt(key, peer)
	}

	// Track peer's prefix demand for pool auto-sizing (AC-28).
	if r.fwdWeights != nil {
		r.fwdWeights.AddPeer(peer.peerAddrLabel(), totalPrefixMax(settings.PrefixMaximum), len(settings.PrefixMaximum))
	}

	// Register per-peer pool for steady-state micro-burst absorption.
	// Default to 4K (standard); re-registered with 64K in notifyPeerEstablished
	// if Extended Message (RFC 8654) is negotiated.
	if r.fwdPool != nil {
		r.fwdPool.registerOutgoingPool(fwdKey{instance: inst, peerAddr: key}, message.MaxMsgLen)
	}

	// Update Prometheus gauges if metrics are configured.
	if r.rmetrics != nil {
		instLabel := metricInstanceLabel(inst)
		r.rmetrics.peersConfigured.With(instLabel).Set(float64(len(r.peerMapLocked(inst))))
		r.rmetrics.peersAddedTotal.With(instLabel).Inc()
		r.setPrefixConfigMetricsLocked(peer, settings, r.clock.Now())
	}

	// Raise / clear prefix-stale on the report bus based on PrefixUpdated.
	// Mirrors the existing Prometheus stale gauge but is operator-visible via
	// `ze show warnings` and the login banner.
	//
	// Lock ordering: this is called while r.mu is held by AddPeer's caller.
	// The report bus acquires its own internal mutex; reactor.mu -> report.mu
	// is the established ordering. The bus is a leaf component (no imports
	// of reactor), so no inversion is possible.
	// The oldest per-family date drives both surfaces, so the alarm stays
	// raised while any one family is stale.
	oldestUpdated := settings.oldestPrefixUpdated()
	raisePrefixStaleInInstance(inst, settings.Address.String(), oldestUpdated, r.clock.Now())

	// Log staleness warning if prefix data is outdated.
	if isPrefixDataStale(oldestUpdated, r.clock.Now()) {
		reactorLogger().Warn("prefix data is stale",
			"code", CodeDoctorBGPPrefixStale, "fix", prefixRefreshFixInInstance(inst, settings.Address.String()),
			"network-instance", metricInstanceLabel(inst),
			"peer", settings.Address,
			"updated", oldestUpdated,
		)
	}

	// Once the start's own listener pass has run (Reactor.listenersStarted),
	// open the listener this peer needs: a peer added before that pass is
	// covered by it, and one added after it has nobody else to open it. This
	// holds from that pass, before running is set: the standalone start sets
	// running only after its plugin waits. A connection the early listener
	// accepts waits in the peer's inbound slot until the peer starts
	// (acceptOrReject, setInboundConnection). Active-only peers dial out and
	// never accept inbound, so they get no listener. A listener that cannot
	// start rolls the addition back, so AddPeer answers the listen error.
	//
	// Start the peer only once the reactor is running and the plugin startup
	// barrier has lifted (Reactor.peersStarted). A peer added before that is
	// started by the barrier's copy, so it cannot reach Established before the
	// plugins its policy names are connected.
	//
	// A stop that has begun stays sealed: reactor.go shuts the listeners and
	// marks every peer stopping under this same lock, so starting one here
	// would open a session nothing notifies and the cancel closes in silence
	// (RFC 4271 Section 8.2.2, ManualStop). The peer stays in r.peers, inert,
	// and the process is leaving.
	//
	// lastAccepted is the last connection that was accepted before this peer's
	// password was on its listening socket (recordPasswordChangeLocked). A
	// listener that is opened again answers a later one (reopenListenerLocked).
	lastAccepted := r.inboundArrivals.Load()
	if r.listenersStarted && !r.stopping {
		if settings.LocalAddress.IsValid() && settings.Connection.IsPassive() {
			listenPort := r.peerListenPort(settings)
			lkey, existing, hasListener := r.listenerForAddressPortInInstance(inst, settings.LocalAddress, listenPort)
			if !hasListener {
				// A listener that waits for its address is no error, and the peer stays.
				if err := r.startListenerForAddressPortInInstance(inst, settings.LocalAddress, listenPort); err != nil {
					// Rollback peer addition
					r.dropPeerInInstanceLocked(inst, key)
					r.releasePeerForwardingLocked(key, peer)
					return err
				}
			} else if r.listenerPasswordStaleInInstanceLocked(inst, settings, existing) {
				// The listener exists, and its socket can hold another password
				// for this address than the peer has.
				var err error
				lastAccepted, err = r.reopenListenerInInstanceLocked(inst, lkey, existing, settings.LocalAddress, listenPort)
				if err != nil {
					r.dropPeerInInstanceLocked(inst, key)
					r.releasePeerForwardingLocked(key, peer)
					logListenRefusal(err)
					return err
				}
			}
		}
	}
	// Before r.mu is released, so no connection finds this peer first.
	r.recordPasswordChangeInInstanceLocked(inst, peer, lastAccepted)
	if r.running && !r.stopping {
		if r.peersStarted {
			peer.StartWithContext(r.ctx)
		} else {
			// Name a peer held by a refusal while its barrier is closed.
			r.logPeerHeldByRefusalLocked(peer)
		}
	}

	// Republish the peer-to-process index, which this peer's attach blocks have
	// just changed (delivery_graph.go). Only once the index is live: the
	// startup load calls AddPeer once per peer, and StartWithContext publishes
	// once for the whole set rather than once per peer.
	if r.deliveryPublished {
		r.publishDeliveryGraphLocked()
	}

	return nil
}

// RemovePeer removes a peer from the reactor.
// Looks up by address, trying default port first then searching by IP.
func (r *Reactor) RemovePeer(addr netip.Addr) error {
	_, err := r.removePeerAt(addr)
	return err
}

// removePeerAt is RemovePeer, and answers the address the removed peer is configured
// with. addr can spell it in another way, with the interface that the peer takes from
// its local address (peerIsAt). What the reactor keeps by the address of a peer MUST be
// deleted by the answer, never by addr.
func (r *Reactor) removePeerAt(addr netip.Addr) (netip.Addr, error) {
	return r.removePeerInInstanceAt("", addr)
}

// removePeerInInstanceAt removes the peer at addr in instance and returns the
// peer's configured address.
func (r *Reactor) removePeerInInstanceAt(instance string, addr netip.Addr) (netip.Addr, error) {
	inst := canonicalInstance(instance)
	removal, err := r.doRemovePeerInInstance(inst, addr)
	if err != nil {
		return netip.Addr{}, err
	}
	norm := addr.Unmap()
	if removal.source != nil {
		norm = removal.source.Settings().Address.Unmap()
	}
	r.mu.Lock()
	delete(r.createdPeerMetaLocked(inst), norm)
	r.mu.Unlock()
	// The Cease, the removal down and the index without the peer, in that
	// order, after releasing r.mu (completeRemovals).
	if removal.removed != nil {
		r.completeRemovals(removal)
	}
	if removal.source != nil {
		// RFC 5082 Section 3: the route and the ICMP rules leave with the peer.
		r.publishGTSMForPeer(removal.source.Settings())
	}
	r.reconcileRunningDisseminationOwners(nil)
	return norm, nil
}

// doRemovePeer performs the locked peer-removal work in the default instance
// and returns its complete terminal obligation, including the captured
// recipients. The caller MUST pass it to completeRemovals exactly once after
// releasing r.mu. The removed peer is sent a Cease with subcode Peer
// De-configured.
func (r *Reactor) doRemovePeer(addr netip.Addr) (peerRemoval, error) {
	return r.doRemovePeerInInstance("", addr)
}

// doRemovePeerInInstance performs the locked peer-removal work in instance.
func (r *Reactor) doRemovePeerInInstance(instance string, addr netip.Addr) (peerRemoval, error) {
	inst := canonicalInstance(instance)
	r.mu.Lock()
	defer r.mu.Unlock()

	// Normalize address for consistent lookup (handles IPv4-mapped IPv6)
	addr = addr.Unmap()

	key, peer, exists := r.findPeerKeyByAddrInInstance(inst, addr)
	if !exists {
		return peerRemoval{}, ErrPeerNotFound
	}
	// RFC 4486 Section 4: subcode 3 "Peer De-configured".
	return r.removePeerInInstanceLocked(inst, key, peer, message.NotifyCeasePeerDeconfigured), nil
}

// releasePeerForwardingLocked gives back what adding peer under key registered
// with the forward pool: its prefix demand, which sizes the buffers every peer
// shares, its outgoing pool and its source statistics. The caller MUST hold r.mu
// for writing, and MUST have dropped the peer from its instance's peer map.
func (r *Reactor) releasePeerForwardingLocked(key netip.AddrPort, peer *Peer) {
	if r.fwdWeights != nil {
		r.fwdWeights.RemovePeer(peer.peerAddrLabel())
	}
	if r.fwdPool != nil {
		r.fwdPool.unregisterOutgoingPool(fwdKey{instance: peer.networkInstance(), peerAddr: key})
		r.fwdPool.removeSourceStats(peer.Settings().Address)
	}
}

// removePeerLocked removes the selected endpoint in its instance. The caller
// MUST hold r.mu and MUST pass the result to completeRemovals after releasing it.
func (r *Reactor) removePeerLocked(key netip.AddrPort, peer *Peer, subcode uint8) peerRemoval {
	return r.removePeerInInstanceLocked(peer.networkInstance(), key, peer, subcode)
}

// removePeerInInstanceLocked removes key/peer from instance. The caller MUST
// hold r.mu and MUST pass the result to completeRemovals after releasing it.
func (r *Reactor) removePeerInInstanceLocked(instance string, key netip.AddrPort, peer *Peer, subcode uint8) peerRemoval {
	inst := canonicalInstance(instance)
	settings := peer.Settings()
	localAddr := settings.LocalAddress
	listenPort := r.peerListenPort(settings)

	// RFC 4486 Section 4: a de-configured peer is told so (stopWithCease), by
	// the caller once r.mu is released (peerStop).
	stop := peerStop{peer: peer, subcode: subcode}

	// Release the AS-wide BGP Identifier claim synchronously, for the same
	// reason the reload-remove path does (reactor_api.go): Stop only cancels a
	// context, so without this the outgoing peer's claim outlives its removal
	// until its goroutine happens to be scheduled. A RemovePeer+AddPeer pair
	// (re-address, or a router-id move) would then meet its own stale claim and
	// answer the legitimate new session with Bad BGP Identifier, decided purely
	// by scheduling. The peer's own later release is a no-op that cannot touch a
	// new holder's entry (routerIDClaims.release checks holder.peer == p).
	peer.releaseRouterIDClaimWith(inst, r.routerIDsForLocked(inst))

	// Clear any prefix-stale warning for this peer from the report bus.
	// Threshold warnings are cleared by Session.ClearReportedWarnings
	// during the session teardown defer in peer_run.go.
	clearPrefixStaleInInstance(inst, key.Addr().String())

	if peer.health != nil {
		peer.health.stop()
	}

	// Drop the RFC 7911 Path Identifiers ze assigned to this peer's paths
	// (forward_path_id.go). Removal is the point where those paths are gone for
	// good: a peer that merely reconnects keeps its entries, so it re-announces
	// each path under the identifier the destinations already hold, which they
	// read as the replacement it is.
	fwdPathIDs.releaseSource(fwdPathSource{sourceID: peer.SourceID(), peerOwner: peer.sourceOwner})

	r.dropPeerInInstanceLocked(inst, key)
	r.peerGeneration.Add(1)

	// Update Prometheus metrics if configured.
	if r.rmetrics != nil {
		instLabel := metricInstanceLabel(inst)
		r.rmetrics.peersConfigured.With(instLabel).Set(float64(len(r.peerMapLocked(inst))))
		r.rmetrics.peersRemovedTotal.With(instLabel).Inc()

		// Remove per-peer label entries so removed peers don't linger in /metrics.
		label := peer.peerAddrLabel()
		r.rmetrics.peerState.Delete(label, instLabel)
		r.rmetrics.overflowItems.Delete(label, instLabel)
		r.rmetrics.overflowRatio.Delete(label, instLabel)
		r.rmetrics.sessionDuration.Delete(label, instLabel)
		r.rmetrics.connectRetryCounter.Delete(label, instLabel)

		// Message counters have peer + type + network_instance labels.
		for _, msgType := range msgTypeNames {
			r.rmetrics.peerMsgRecv.Delete(label, msgType, instLabel)
			r.rmetrics.peerMsgSent.Delete(label, msgType, instLabel)
		}

		// Session lifecycle counters (peer + network_instance).
		r.rmetrics.sessionsEstablished.Delete(label, instLabel)
		r.rmetrics.sessionFlaps.Delete(label, instLabel)

		// Multi-label counters (peer + from/to + network_instance or peer + code/subcode + network_instance).
		for _, from := range peerStateNames {
			for _, to := range peerStateNames {
				r.rmetrics.stateTransitions.Delete(label, from, to, instLabel)
			}
		}
		for _, code := range notifCodeNames {
			for _, sub := range notifSubcodeNames {
				r.rmetrics.notifSent.Delete(label, code, sub, instLabel)
				r.rmetrics.notifRecv.Delete(label, code, sub, instLabel)
			}
		}
		// Wire-layer metrics.
		r.rmetrics.wireBytesRecv.Delete(label, instLabel)
		r.rmetrics.wireBytesSent.Delete(label, instLabel)
		r.rmetrics.wireReadErrors.Delete(label, instLabel)
		r.rmetrics.wireWriteErrors.Delete(label, instLabel)
		r.rmetrics.attrSpanSpill.Delete(label, instLabel)
		r.rmetrics.typedNLRIMalformed.Delete(label, typedNLRIActionWithdrawn, instLabel)
		r.rmetrics.typedNLRIMalformed.Delete(label, typedNLRIActionDiscarded, instLabel)
		r.rmetrics.openBadPeerAS.Delete(label, instLabel)
		r.rmetrics.fwdCongestionEvents.Delete(label, instLabel)
		r.rmetrics.fwdCongestionResume.Delete(label, instLabel)
		r.rmetrics.prefixTeardownTotal.Delete(label, instLabel)
		r.rmetrics.prefixStale.Delete(label, instLabel)
		r.rmetrics.peerConnectAttempts.Delete(label, instLabel)
		r.rmetrics.peerConnectAttemptSeconds.Delete(label, instLabel)
		r.rmetrics.peerDialSeconds.Delete(label, "ok", instLabel)
		r.rmetrics.peerDialSeconds.Delete(label, "fail", instLabel)
		r.rmetrics.peerBackoffSeconds.Delete(label, instLabel)
		r.rmetrics.captureDroppedEvents.Delete(label, instLabel)
		r.rmetrics.adjOutSuppressed.Delete(label, instLabel)
		r.rmetrics.adjOutWithheld.Delete(label, instLabel)
		r.rmetrics.adjOutHeldForRIB.Delete(label, instLabel)
	}

	r.releasePeerForwardingLocked(key, peer)

	// Count all claims of the stored socket in this instance, not just one
	// address spelling. Its exact configured key stays authoritative when TCP
	// translates a wildcard; another spelling can identify its original
	// declaration or observed endpoint. A dynamic group or unknown alias
	// retains the socket.
	if localAddr.IsValid() {
		listeners := r.listenerMapLocked(inst)
		configuredKey := net.JoinHostPort(localAddr.String(), strconv.Itoa(listenPort))
		for lkey, listener := range listeners {
			binding := newListenerBinding(netip.Addr{}, listenPort, listener).withStoredDeclaration(lkey)
			if lkey != configuredKey {
				if !binding.bound.IsValid() {
					// Only an exact configured key identifies a simulation.
					continue
				}
				localAddress := localAddr.Unmap().WithZone("")
				if binding.bound.WithZone("") != localAddress {
					if binding.declaration.WithZone("") != localAddress {
						continue
					}
				}
			}
			claimants, _, known := r.listenerClaimantsForBindingInInstance(inst, binding)
			if !known {
				continue
			}
			if claimants != 0 {
				continue
			}
			listener.Stop()
			waitCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = listener.Wait(waitCtx)
			cancel()
			delete(listeners, lkey)
		}
	}

	// Capture the terminal recipients and generation in the same critical
	// section that removes the peer. A concurrent publication after this lock
	// is released cannot change who receives the removed lifetime's down.
	return r.removalLocked(peer, stop)
}

// AddDynamicPeer adds a peer to the running reactor from a config tree the
// caller built, and starts it. `create bgp peer <address> asn <asn> ...` is the
// command that reaches it (handleBgpPeerCreate,
// internal/component/bgp/plugins/cmd/peer/create.go).
//
// The tree has the same shape as one peer's subtree in the configuration file,
// so parsePeerFromTree reads both and a leaf added there is honored here. The
// tree goes into the running configuration (recordCreatedPeerLocked,
// reactor_api.go); the configuration FILE is not written: `update bgp config`
// does that. A reload whose candidate does not declare the peer keeps it
// running (createdPeers, reactor.go), and RemovePeer is how it leaves.
//
// The local AS and the router ID default to the reactor's own when the tree
// states neither. When neither the tree nor the reactor holds one, the call is
// refused naming the leaf (createdPeerSettings): a bgp section with no session
// requires neither globally.
//
// The remote address leaf parsePeerFromTree requires is filled in here from
// addr under `connection > remote > ip`. The caller MUST supply
// `connection > local > ip` (an address or "auto"); nothing is invented here.
func (r *Reactor) AddDynamicPeer(addr netip.Addr, tree map[string]any) error {
	return r.AddDynamicPeerWithGrantInInstance("", addr, tree, "", nil)
}

// AddDynamicPeerInInstance adds a peer to networkInstance from tree and starts it.
func (r *Reactor) AddDynamicPeerInInstance(networkInstance string, addr netip.Addr, tree map[string]any) error {
	return r.AddDynamicPeerWithGrantInInstance(networkInstance, addr, tree, "", nil)
}

// AddDynamicPeerWithGrant adds a peer at addr in the default instance from tree
// and records its runtime creator, granted bus endpoints, and inherited RIB
// lines.
func (r *Reactor) AddDynamicPeerWithGrant(addr netip.Addr, tree map[string]any, createdBy string, grantedEndpoints []string) error {
	return r.AddDynamicPeerWithGrantInInstance("", addr, tree, createdBy, grantedEndpoints)
}

// AddDynamicPeerWithGrantInInstance adds a peer at addr strictly within
// networkInstance from tree and records its runtime creator, granted bus
// endpoints, and inherited RIB lines.
func (r *Reactor) AddDynamicPeerWithGrantInInstance(networkInstance string, addr netip.Addr, tree map[string]any, createdBy string, grantedEndpoints []string) error {
	inst := canonicalInstance(networkInstance)
	addr = addr.Unmap()
	name := peerConfigNameFor(addr)

	// Refuse before mutating tree, building settings, or publishing a peer when
	// the target instance is not configured, the derived name already belongs
	// to another peer in that instance, or a dynamic group in that instance
	// already accepts the address (all rechecked under the write lock below
	// before addPeerLocked publishes anything).
	r.mu.RLock()
	instErr := r.validateInstanceExistsLocked(inst)
	collisionErr := r.createdPeerNameCollisionInInstanceLocked(inst, addr, name)
	rangeErr := r.createdPeerInRangeInInstanceLocked(inst, addr)
	r.mu.RUnlock()
	if instErr != nil {
		return instErr
	}
	if collisionErr != nil {
		return collisionErr
	}
	if rangeErr != nil {
		return rangeErr
	}

	conn := treeContainer(tree, "connection")
	treeContainer(conn, "remote")["ip"] = addr.String()

	settings, err := r.createdPeerSettingsInInstance(inst, addr, tree)
	if err != nil {
		return err
	}
	settings.NetworkInstance = inst

	meta := r.computeCreatedPeerMeta(createdBy, grantedEndpoints)

	// RFC 5082 Section 3: the route and the filter rules are in place before
	// addPeerLocked starts the peer. The second publication reads the set this
	// call left, so a refused peer keeps none of them. Every return below
	// releases r.mu before it runs.
	defer r.publishGTSMWithJoining([]*PeerSettings{settings})()

	r.mu.Lock()
	if err := r.validateInstanceExistsLocked(inst); err != nil {
		r.mu.Unlock()
		return err
	}
	normAddr := settings.Address.Unmap()
	pm := r.peerMapLocked(inst)
	if _, exists := pm[settings.PeerKey()]; exists {
		r.mu.Unlock()
		return ErrPeerExists
	}
	// The address belongs to a configured peer that a commit removed and is
	// about to add again (peer_replacement.go). A created peer would take it
	// first, and the addition, or the rollback, would then be refused.
	if r.replacementForInInstanceLocked(inst, normAddr) != nil {
		r.mu.Unlock()
		return ErrPeerExists
	}
	if err := r.createdPeerNameCollisionInInstanceLocked(inst, normAddr, settings.Name); err != nil {
		r.mu.Unlock()
		return err
	}
	if err := r.createdPeerInRangeInInstanceLocked(inst, normAddr); err != nil {
		r.mu.Unlock()
		return err
	}
	// Stage the created-peer mark and metadata before addPeerLocked publishes
	// the delivery graph so the very first published graph carries the creator
	// grant and inherited RIB lines with no ungranted window.
	created := r.ensureCreatedPeersLocked(inst)
	created[normAddr] = settings.Name
	if !meta.isEmpty() {
		createdMeta := r.ensureCreatedPeerMetaLocked(inst)
		createdMeta[normAddr] = meta
	}
	if err := r.addPeerLocked(settings); err != nil {
		delete(created, normAddr)
		delete(r.createdPeerMetaLocked(inst), normAddr)
		r.mu.Unlock()
		return err
	}
	// The mark and the running configuration entry are written in the critical
	// section that publishes the peer. Nothing serializes this command against
	// a reload, and a reload snapshots the peers and the marks under one lock
	// (reconcilePeersJournaled, reactor_api.go): a peer it saw running but not
	// marked, it would remove, while this call went on to mark and record a
	// peer that no longer runs. The address is the one addPeerLocked
	// normalized, which is the one the reload compares the marks against.
	if err := r.recordCreatedPeerInInstanceLocked(inst, settings.Address, settings.Name, tree); err != nil {
		delete(created, normAddr)
		delete(r.createdPeerMetaLocked(inst), normAddr)
		r.dropPeerInInstanceLocked(inst, settings.PeerKey())
		if r.deliveryPublished {
			r.publishDeliveryGraphLocked()
		}
		r.mu.Unlock()
		return err
	}
	addedPeer := pm[settings.PeerKey()]
	r.mu.Unlock()

	r.reconcileRunningDisseminationOwners(addedPeer)
	return nil
}

// CreatedPeerInheritedRIB returns the inherited RIB exchange policy and origin
// recorded when the runtime peer at addr was created, if any. Safe for
// concurrent use.
func (r *Reactor) CreatedPeerInheritedRIB(addr netip.Addr) (plugin.BusRIBConfig, string, bool) {
	return r.CreatedPeerInheritedRIBInInstance("", addr)
}

// CreatedPeerInheritedRIBInInstance is CreatedPeerInheritedRIB for the runtime
// peer created at addr in network instance ("" or "default" is the default
// one). Safe for concurrent use.
func (r *Reactor) CreatedPeerInheritedRIBInInstance(instance string, addr netip.Addr) (plugin.BusRIBConfig, string, bool) {
	if r == nil {
		return plugin.BusRIBConfig{}, "", false
	}
	if !addr.IsValid() {
		return plugin.BusRIBConfig{}, "", false
	}
	norm := addr.Unmap()
	r.mu.RLock()
	defer r.mu.RUnlock()
	if _, active := r.createdPeersLocked(instance)[norm]; !active {
		return plugin.BusRIBConfig{}, "", false
	}
	meta, ok := r.createdPeerMetaLocked(instance)[norm]
	if !ok {
		return plugin.BusRIBConfig{}, "", false
	}
	if meta.InheritedRIB.IsEmpty() {
		return plugin.BusRIBConfig{}, "", false
	}
	return meta.InheritedRIB, meta.InheritedRIBOrigin, true
}

// CreatedPeerBusPath returns the canonical short bus path of the runtime peer
// created at addr in the default network instance (e.g.
// "/bgp/peer/peer-192.0.2.9"), if it is currently tracked as a runtime-created
// peer. Safe for concurrent use.
func (r *Reactor) CreatedPeerBusPath(addr netip.Addr) (string, bool) {
	if r == nil {
		return "", false
	}
	if !addr.IsValid() {
		return "", false
	}
	norm := addr.Unmap()
	r.mu.RLock()
	defer r.mu.RUnlock()
	name, active := r.createdPeers[norm]
	if !active {
		return "", false
	}
	if name == "" {
		return "", false
	}
	return "/bgp/peer/" + name, true
}

// createdPeerSettings answers the settings of the peer `create bgp peer`
// builds at addr from tree, a peer subtree whose two required connection
// leaves are already filled in. tree is not written to.
//
// AddDynamicPeer builds a created peer through it, and RestoreCreatedPeers
// (reactor_api.go) rebuilds one through it from the entry the running
// configuration recorded, so a restored peer is the peer that was created.
// The caller MUST NOT hold r.mu: the defaults are read under it.
//
// The peer is built by the pipeline that builds every peer the file declares
// (TreeReloadFunc): the entry joins a copy of the running configuration under
// its name and the whole tree is built (createdPeerFromRunning). A created
// peer therefore inherits the bgp-level import and export policy, the default
// filters and every other layered setting exactly as a configured peer does.
// Built from its own entry alone, an EBGP peer had an absent policy, which
// RFC 8212 Section 3 turns into refusing every route both ways, so there is
// no second builder: a reactor holding no TreeReloadFunc refuses the peer.
// CreateReactorFromTree (../config/loader_create.go) gives every reactor one,
// whether its config came from a file or from stdin.
func (r *Reactor) createdPeerSettings(addr netip.Addr, tree map[string]any) (*PeerSettings, error) {
	return r.createdPeerSettingsInInstance("", addr, tree)
}

func (r *Reactor) createdPeerSettingsInInstance(instance string, addr netip.Addr, tree map[string]any) (*PeerSettings, error) {
	inst := canonicalInstance(instance)
	name := peerConfigNameFor(addr)
	r.mu.RLock()
	treeReloadFn := r.treeReloadFunc
	running := r.configTree
	r.mu.RUnlock()

	if treeReloadFn == nil {
		return nil, fmt.Errorf("dynamic peer %s: this reactor holds no configuration pipeline to build it (SetTreeReloadFunc was never called): %w", addr, ErrIncompleteConfig)
	}
	var (
		settings *PeerSettings
		err      error
	)
	if inst == "" {
		settings, err = createdPeerFromRunning(treeReloadFn, running, name, tree)
	} else {
		settings, err = createdPeerFromRunningInInstance(inst, treeReloadFn, running, name, tree)
	}
	if err != nil {
		return nil, fmt.Errorf("dynamic peer %s: %w", addr, err)
	}
	// A bgp section with no peer and no group loads with no global router-id
	// (it does nothing, owner 2026-10-16; config.EverySessionCarries), so a
	// created peer is the first that can resolve none. The config validator
	// guards every configured peer; this guards the one it never sees, and a
	// zero is refused here rather than sent in an OPEN.
	// RFC 6286 Section 2.1: "The BGP Identifier is a 4-octet, unsigned,
	// non-zero integer that should be unique within an AS."
	if settings.RouterID == 0 {
		return nil, fmt.Errorf("dynamic peer %s: missing required router-id (neither global nor peer-level): %w", addr, ErrIncompleteConfig)
	}
	// The peer carries the name the running configuration declares it under,
	// and the one `update bgp config` writes it to the file under, so a reload
	// operation that names that entry finds this peer (runningPeerSettings,
	// operation.go) and a file that later declares it compares equal by name.
	settings.Name = name
	settings.NetworkInstance = inst

	// The test port override reaches a peer built HERE as well as one built by
	// the config loader, which applies it in applyPortOverride
	// (internal/component/bgp/config/peers.go). A peer is a peer whichever
	// route created it, and a runtime-created one that dialed 179 while every
	// configured peer dialed the harness port would reach no test server.
	if port, override := PortOverrideFromEnv(); override {
		settings.Port = port
	}
	return settings, nil
}

// createdPeerFromRunning builds the peer entry declares under name, as the
// reload pipeline builds it from the running configuration with the entry
// added. running is not written to: the bgp block and the peer list are
// copies (copyToPeerList). An entry already recorded under name, the one
// RestoreCreatedPeers rebuilds, is replaced by itself.
func createdPeerFromRunning(build TreeReloadFunc, running map[string]any, name string, entry map[string]any) (*PeerSettings, error) {
	root, bgp, peers := copyToPeerList(running)
	order := peerEntryOrder(bgp, peers)
	if _, known := peers[name]; !known {
		order = append(order, name)
	}
	peers[name] = entry
	writePeerList(bgp, peers, order)

	built, _, _, err := build(root)
	if err != nil {
		return nil, err
	}
	for _, settings := range built {
		if settings.Name == name {
			return settings, nil
		}
	}
	return nil, fmt.Errorf("the configuration pipeline built no peer %s from its entry: %w", name, ErrIncompleteConfig)
}

// createdPeerFromRunningInInstance builds a dynamic peer for a named network
// instance by projecting its network > instance > <instance> > bgp block into
// the top-level bgp position of a cloned running tree so TreeReloadFunc runs
// the full resolution, schema-default, and policy pipeline against it.
func createdPeerFromRunningInInstance(instance string, build TreeReloadFunc, running map[string]any, name string, entry map[string]any) (*PeerSettings, error) {
	synthetic := maps.Clone(running)
	if synthetic == nil {
		synthetic = make(map[string]any)
	}
	instBGP, _ := bgpSubtreeInConfigTree(running, instance)
	synthetic[configRootNameBGP] = maps.Clone(instBGP)
	settings, err := createdPeerFromRunning(build, synthetic, name, entry)
	if err != nil {
		return nil, err
	}
	settings.NetworkInstance = canonicalInstance(instance)
	return settings, nil
}

// PortOverrideFromEnv answers the process-wide override for the port Ze dials.
func PortOverrideFromEnv() (uint16, bool) {
	return bgptypes.PortOverrideFromEnv()
}

// treeContainer answers the child map at key, creating it when the tree holds
// none.
//
// A value of another type at that key is REPLACED. The tree is built by the
// caller for this one call and never read from a file, so anything but a
// container there is a caller defect rather than operator data, and the parser
// below reports the leaf it could not find.
func treeContainer(tree map[string]any, key string) map[string]any {
	if child, ok := tree[key].(map[string]any); ok {
		return child
	}
	child := make(map[string]any)
	tree[key] = child
	return child
}
