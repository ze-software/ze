// Design: docs/architecture/exabgp-bridge.md -- a script that exits gives back the configured route it replaced
// Design: docs/architecture/bgp/structural-forwarding.md -- a refused route gives back the configured one it displaced
// Related: peer_static_wire.go -- sendStaticRoutes, the send this reuses
// Related: peer_initial_sync.go -- sendDefaultOriginateRoutesForFamily, the other send this reuses
// Related: reactor_api_batch.go -- WithdrawNLRIBatch, the withdrawal that asks for it

package reactor

import (
	"bytes"
	"context"
	"net/netip"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
)

// configuredGiveBack is one withdrawn NLRI that a configured route can replace.
type configuredGiveBack struct {
	item nlri.NLRI
	// static says a static route names item. Without one, only the default route
	// of `default-originate` does.
	static bool
}

// restoreConfigured gives back the configured routes a withdrawal names, and
// answers the NLRIs that remain to withdraw.
//
// It is ExaBGP's withdraw_owner (rib/outgoing.py): "A route which replaced one
// from the configuration gives it back rather than leaving the prefix
// unannounced". A withdrawn NLRI that this peer's configuration also announces
// is taken out of the withdrawal, and the configured route is sent in its
// place, where it replaces the route the withdrawal named. The configured route
// is a static one, or else the default route of `default-originate`. When Ze
// cannot send it, the NLRI stays in the withdrawal, so the peer does not keep
// the route that the withdrawal names.
//
// A connection that has not been sent its static set yet is sent nothing here:
// its initial send reads the same configuration and announces the static route
// itself, and the withdrawal no longer carries the NLRI that would take it back.
//
// A static route is matched by its family, ADD-PATH identifier, RD and
// prefix, never by its label (staticRouteIndex.find). MUST be called without
// p.mu, p.staticMu, writeMu or the adjOut lock held.
func (p *Peer) restoreConfigured(withdrawn []nlri.NLRI) []nlri.NLRI {
	return p.restoreConfiguredWhere(withdrawn, slotLimit{})
}

// restoreConfiguredWhere is restoreConfigured for the slots that slots allows. Each
// route carries the limit to the writer (fwdItem.slots), so one that another owner
// sent since the limit was read stays.
func (p *Peer) restoreConfiguredWhere(withdrawn []nlri.NLRI, slots slotLimit) []nlri.NLRI {
	// The set is read under the lock that a reload sends its own set under
	// (deliverStaticRouteDelta), so a route the reload removed is never given back.
	p.staticMu.Lock()
	defer p.staticMu.Unlock()

	configured := p.staticIndex()
	if len(configured.routes) == 0 && len(p.settings.DefaultOriginate) == 0 {
		return withdrawn
	}

	var give []StaticRoute
	var asked []configuredGiveBack
	var rest []nlri.NLRI
	for i, n := range withdrawn {
		route := configured.forNLRI(n)
		static := route != nil
		if !static && !p.originatesDefault(n) {
			if asked != nil {
				rest = append(rest, n)
			}
			continue
		}
		if asked == nil {
			rest = append(make([]nlri.NLRI, 0, len(withdrawn)), withdrawn[:i]...)
		}
		asked = append(asked, configuredGiveBack{item: n, static: static})
		if static {
			give = append(give, *route)
		}
	}
	if asked == nil {
		return withdrawn
	}

	session, nc := p.staticWireSession()
	if session == nil {
		for i := range asked {
			if !asked[i].static {
				rest = append(rest, asked[i].item)
			}
		}
		return rest
	}

	released := p.releaseDirectSlots(session, asked, slots)
	defer p.holdDirectSlots(session, released)

	if len(give) > 0 {
		maxMsgSize := int(message.MaxMessageLength(msgtype.TypeUPDATE, nc.ExtendedMessage))
		// Configured routes carry send-scoped configStatic provenance so the RIB
		// retains them for refresh while skipping peer-up replay
		// (deliverStaticRouteDelta).
		sent, sentNH := p.sendStaticRoutesFor(session, give, p.settings.GroupUpdates, maxMsgSize, p.prefixSIDAllowed(), slots)
		p.recordStaticWireSent(sent, sentNH)
		routesLogger().Debug("configured routes given back in place of a withdrawal",
			"peer", p.addrString,
			"given-back", len(sent),
			"asked", len(give))
	}
	for i := range asked {
		if !p.configuredReplaced(session, nc, &asked[i], slots) {
			rest = append(rest, asked[i].item)
		}
	}
	return rest
}

// releasedSlot is a slot that releaseDirectSlots took from its direct route.
type releasedSlot struct {
	key      adjOutKey
	revision uint64
}

// releaseDirectSlots ends the hold of a direct route on the slots of asked, so
// that a configured route takes them although it is the same route on the wire:
// the writer sends nothing for it, and names it the slot's origin
// (adjOutWrite.allow). Outside a hand-back a configured route that repeats a
// direct one leaves the slot to the direct one, and so does a slot that slots stops
// at.
func (p *Peer) releaseDirectSlots(session *Session, asked []configuredGiveBack, slots slotLimit) []releasedSlot {
	table := &p.adjOut
	table.mu.Lock()
	defer table.mu.Unlock()
	if table.session != session {
		return nil
	}
	var released []releasedSlot
	for i := range asked {
		key, ok := directWithdrawKeyFor(p, asked[i].item.Family(), asked[i].item)
		if !ok {
			continue
		}
		entry := table.routes[key]
		if entry == nil {
			continue
		}
		if !entry.directHeld {
			continue
		}
		if slots.stops(entry) {
			continue
		}
		entry.directHeld = false
		released = append(released, releasedSlot{key: key, revision: entry.revision})
	}
	return released
}

// holdDirectSlots gives the slots of released that no configured route took back
// to the direct route that still stands in them.
func (p *Peer) holdDirectSlots(session *Session, released []releasedSlot) {
	table := &p.adjOut
	table.mu.Lock()
	defer table.mu.Unlock()
	if table.session != session {
		return
	}
	for i := range released {
		entry := table.routes[released[i].key]
		if entry == nil {
			continue
		}
		if entry.revision != released[i].revision {
			continue
		}
		if !entry.originSlot().configured() {
			entry.directHeld = true
		}
	}
}

// staticWireSession answers the current session and what it negotiated, once
// that session has been sent its static set. Before that, and without a session,
// it answers nil. Caller MUST hold p.staticMu.
func (p *Peer) staticWireSession() (*Session, *NegotiatedCapabilities) {
	session := p.currentSession()
	if session == nil {
		return nil, nil
	}
	if p.staticWire.session != session {
		return nil, nil
	}
	nc := p.negotiated.Load()
	if nc == nil {
		return nil, nil
	}
	return session, nc
}

// configuredReplaced reports whether give needs no withdrawal any more, after
// its static route, if it has one, was offered to the peer. It sends the default
// route of `default-originate` where the static route did not leave, to a slot that
// slots allows. Caller MUST hold p.staticMu.
func (p *Peer) configuredReplaced(session *Session, nc *NegotiatedCapabilities, give *configuredGiveBack, slots slotLimit) bool {
	fam := give.item.Family()
	kind, revision := p.heldSlot(session, fam, give.item)
	if give.static {
		if kind.configured() {
			return true
		}
		// A route the RIB selected is the RIB's to withdraw.
		if p.selectedHoldsSlot(session, fam, give.item) {
			return true
		}
	}
	if p.originatesDefault(give.item) && p.giveDefaultBack(session, nc, fam, slots) {
		return true
	}
	return give.static && revision == 0 // The peer holds no route to withdraw.
}

// defaultSlotKey returns the Adj-RIB-Out key of the slot that the default route of
// `default-originate` takes for fam, and false for a family that has none. That
// route is announced with Path Identifier 0, which is part of the key on an ADD-PATH
// session alone. So whether another route shares the slot is asked of the keys, and
// not of its identifier.
func (p *Peer) defaultSlotKey(fam family.Family) (adjOutKey, bool) {
	prefix, _, known := defaultRouteForAFI(fam.AFI, netip.Addr{})
	if !known {
		return adjOutKey{}, false
	}
	return directWithdrawKeyFor(p, fam, nlri.NewINET(fam, prefix, 0, false))
}

// originatesDefault reports whether n takes the slot of a default route that
// `default-originate` announces to this peer. Only unicast has one.
func (p *Peer) originatesDefault(n nlri.NLRI) bool {
	if len(p.settings.DefaultOriginate) == 0 {
		return false
	}
	if n == nil {
		return false
	}
	// RFC 4271 Section 4.3: "A length of zero indicates a prefix that matches all
	// IP addresses (with prefix, itself, of zero octets)." It is asked first, because
	// it costs no key for the other routes of a full table.
	if !bytes.Equal(originNativeBytes(n), []byte{0}) {
		return false
	}
	if !p.originatesDefaultFor(n.Family()) {
		return false
	}
	slot, known := p.defaultSlotKey(n.Family())
	if !known {
		return false
	}
	key, keyed := directWithdrawKeyFor(p, n.Family(), n)
	return keyed && key == slot
}

// originatesDefaultFor reports whether `default-originate` is enabled for fam,
// one of the two unicast families.
func (p *Peer) originatesDefaultFor(fam family.Family) bool {
	if fam != family.IPv4Unicast && fam != family.IPv6Unicast {
		return false
	}
	for name, enabled := range p.settings.DefaultOriginate {
		if !enabled {
			continue
		}
		if configured, known := family.LookupFamily(name); known && configured == fam {
			return true
		}
	}
	return false
}

// giveDefaultBack sends the default route that `default-originate` announces for
// fam, in place of the route in its slot, and reports whether a configured route
// holds the slot after it. It leaves the slot of a route the RIB selected alone.
// A next hop, a filter or an export policy that refuses the default route leaves
// the slot as it was, and so does a slot that slots stops at.
// Caller MUST hold p.staticMu.
func (p *Peer) giveDefaultBack(session *Session, nc *NegotiatedCapabilities, fam family.Family, slots slotLimit) bool {
	prefix, _, known := defaultRouteForAFI(fam.AFI, netip.Addr{})
	if !known {
		return false
	}
	item := nlri.NewINET(fam, prefix, 0, false)
	if p.selectedHoldsSlot(session, fam, item) {
		return false
	}
	p.sendDefaultOriginateRoutesFor(p.runContext(), session, nc, false, slots, fam)
	kind, _ := p.heldSlot(session, fam, item)
	return kind.configured()
}

// runContext returns the context that ends when the peer is stopped, so that a send
// under it stops between two routes. It does not bound the default-originate filter:
// the filter chain takes no context (Peer.defaultOriginateFilterDecision), so a
// filter that does not answer holds the send, and the stop with it. A peer that was
// never started has none. MUST be called without p.mu held.
func (p *Peer) runContext() context.Context {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.ctx == nil {
		return context.Background()
	}
	return p.ctx
}

// giveDefaultBackFor sends the default route of `default-originate` where a
// static default route of routes is about to be withdrawn from the slot they
// share. The withdrawal of the static route then spares it (fwdItem.sparesSlotOf).
// A slot that another origin holds is left alone. Caller MUST hold p.staticMu.
func (p *Peer) giveDefaultBackFor(session *Session, nc *NegotiatedCapabilities, routes []StaticRoute) {
	if len(routes) == 0 {
		return
	}
	if isSessionFatalStaticSendError(session, nil) {
		return
	}
	unchanged := slotLimit{bounded: true, newest: currentMsgID()}
	for i := range routes {
		route := &routes[i]
		fam := route.Family()
		if !p.originatesDefaultFor(fam) {
			continue
		}
		slot, known := p.defaultSlotKey(fam)
		if !known {
			continue
		}
		if p.staticSlotKey(route) != slot {
			continue
		}
		kind, revision := p.heldSlot(session, fam, nlri.NewINET(fam, route.Prefix, 0, false))
		if revision != 0 && kind != originSlotStatic {
			continue
		}
		p.giveDefaultBack(session, nc, fam, unchanged)
	}
}

// selectedHoldsSlot reports whether item's slot on session holds a route that
// the RIB selected.
func (p *Peer) selectedHoldsSlot(session *Session, fam family.Family, item nlri.NLRI) bool {
	key, ok := directWithdrawKeyFor(p, fam, item)
	if !ok {
		return false
	}
	table := &p.adjOut
	table.mu.Lock()
	defer table.mu.Unlock()
	return table.session == session && table.routes[key].hasSelection()
}

// restoreConfiguredOrigin gives back a peer's configured route, a static one or
// else the default route of `default-originate`, after an exited participant's
// selected origin candidate was retired and left no surviving selected
// advertisement for build.key on the current session.
func (p *Peer) restoreConfiguredOrigin(build *originBuildValue) {
	if build == nil {
		return
	}
	// Read before the lock is waited for, so that no route sent meanwhile is replaced.
	unchanged := slotLimit{bounded: true, newest: currentMsgID()}
	p.staticMu.Lock()
	defer p.staticMu.Unlock()

	match := p.staticIndex().find(build.family, build.pathID, build.native)
	originated := false
	if p.originatesDefaultFor(build.family) {
		slot, known := p.defaultSlotKey(build.family)
		retired := directOriginSnapshotEntry{family: build.family, key: build.key, pathID: build.pathID}
		originated = known && p.entrySlotKey(&retired) == slot
	}
	if match == nil && !originated {
		return
	}

	session, nc := p.staticWireSession()
	if session == nil {
		return
	}
	if session.adjOut.hasSelectedPath(build.key) {
		return
	}
	if match != nil {
		maxMsgSize := int(message.MaxMessageLength(msgtype.TypeUPDATE, nc.ExtendedMessage))
		sent, sentNH := p.sendStaticRoutesFor(session, []StaticRoute{*match}, p.settings.GroupUpdates, maxMsgSize, p.prefixSIDAllowed(), unchanged)
		p.recordStaticWireSent(sent, sentNH)
		if len(sent) > 0 {
			return
		}
	}
	if originated {
		p.giveDefaultBack(session, nc, build.family, unchanged)
	}
}

// staticRouteKey writes the route key of r into buf, in the form the family's
// prefix key answers for a withdrawal: the length in bits, then the RD of a
// VPN route, then the octets that hold the prefix (RFC 4271 Section 4.3), the
// trailing bits masked. buf must hold nlrisplit.PrefixKeyScratchSize octets.
//
// RFC 4364 Section 4.1: "The purpose of the RD is solely to allow one to
// create distinct routes to a common IPv4 address prefix." The RD is part of
// the key, so the same prefix under another RD is another route.
func staticRouteKey(r *StaticRoute, buf []byte) []byte {
	prefix := r.Prefix.Masked()
	bits := prefix.Bits()
	off := 1
	if r.IsVPN() {
		bits += 8 * len(r.RDBytes)
		off += copy(buf[off:], r.RDBytes[:])
	}
	buf[0] = byte(bits)
	addr := prefix.Addr().AsSlice()
	octets := (prefix.Bits() + 7) / 8 // Rounded up: a partial octet still travels.
	off += copy(buf[off:], addr[:octets])
	return buf[:off]
}
