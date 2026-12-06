// RFC: standards/rfc/short/rfc4271.md -- Section 4.3, a withdrawn route is identified in the context of the connection it was advertised on
// Design: docs/architecture/core-design.md -- BGP peer reload: swap or restart
// Overview: peer_initial_sync.go -- the establishment-time send of the same set
// Related: peer_settings_apply.go -- the reload swap that calls deliverStaticRouteDelta
package reactor

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"net/netip"
	"reflect"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/report"
)

// staticWireSet is the static route set one connection has been sent.
//
// The session pointer is half of the value rather than a detail: RFC 4271
// Section 4.3 scopes "previously advertised" to one BGP speaker connection, so a
// set recorded on a connection that has gone says nothing about the one running
// now. Comparing the pointer guards concurrent reloads during transitions, and
// Peer.clearStaticWire clears the record on session teardown (Peer.runOnce) so
// a disconnected peer does not pin the ended *Session in memory.
type staticWireSet struct {
	session  *Session
	routes   []StaticRoute
	nextHops map[string]netip.Addr // Sent next hop per RouteKey(), used by withdrawStaticRoutes when resolution fails.
}

// clearStaticWire drops the static wire record for session so a disconnected
// peer does not pin the ended *Session and its per-session tables in memory.
// Caller MUST NOT hold p.mu (lock order is staticMu then p.mu).
func (p *Peer) clearStaticWire(session *Session) {
	p.staticMu.Lock()
	defer p.staticMu.Unlock()
	if p.staticWire.session == session {
		p.staticWire = staticWireSet{}
	}
}

// recordStaticWireNextHops merges sentNH into Peer.staticWire.nextHops.
// Caller MUST hold p.staticMu.
func (p *Peer) recordStaticWireNextHops(sentNH map[string]netip.Addr) {
	if len(sentNH) == 0 {
		return
	}
	if p.staticWire.nextHops == nil {
		p.staticWire.nextHops = make(map[string]netip.Addr, len(sentNH))
	}
	for k, nh := range sentNH {
		if nh.IsValid() {
			p.staticWire.nextHops[k] = nh
		}
	}
}

// staticWireNextHopsAfterDelta builds the next-hop map matching the surviving
// routes after a static delta: newly sent routes use sentNH and surviving
// unchanged routes keep their previously recorded sent next hop.
func staticWireNextHopsAfterDelta(prev map[string]netip.Addr, surviving []StaticRoute, sentNH map[string]netip.Addr) map[string]netip.Addr {
	if len(surviving) == 0 {
		return nil
	}
	next := make(map[string]netip.Addr, len(surviving))
	for i := range surviving {
		key := surviving[i].RouteKey()
		if nh, ok := sentNH[key]; ok && nh.IsValid() {
			next[key] = nh
		} else if nh, ok := prev[key]; ok && nh.IsValid() {
			next[key] = nh
		}
	}
	return next
}

// sendStaticRoutes writes routes to this peer and answers the ones that reached
// the wire, in the order they were sent.
//
// The answer is what the caller records as this connection's static set
// (Peer.staticWire), so it holds only the routes a peer really received: a route
// whose next hop could not be resolved, and a route whose build or write failed,
// are both left out. Recording the configured set instead would have a later
// reload withdraw a route the peer never held, and suppress the re-announcement
// of one it never got.
//
// group is the peer's group-updates setting. It is read by the caller rather than
// here because it is immutable on a running peer -- a change to it forces a
// session restart (hotSwappableSettings, peer_settings_apply.go).
//
// The returned slice is one allocation per call. Both callers run once per
// session establishment or once per reload, so this is a control-plane cost and
// not a per-UPDATE one (ai/rules/performance.md).
func (p *Peer) sendStaticRoutes(session *Session, routes []StaticRoute, group bool, maxMsgSize int) []StaticRoute {
	sent, _ := p.sendStaticRoutesWithNextHops(session, routes, group, maxMsgSize, false)
	return sent
}

// sendStaticRoutesWithNextHops writes routes with send-scoped configStatic
// provenance and returns both the sent routes and the resolved next hop sent
// for each route key.
func (p *Peer) sendStaticRoutesWithNextHops(session *Session, routes []StaticRoute, group bool, maxMsgSize int, prefixSIDAllowed bool) ([]StaticRoute, map[string]netip.Addr) {
	if len(routes) == 0 || session == nil {
		return nil, nil
	}
	// RFC 4659 Section 3.4
	routes = p.negotiatedStaticRoutes(routes)
	if len(routes) == 0 {
		return nil, nil
	}
	if group {
		return p.sendStaticRoutesGroupedWithNextHops(session, routes, maxMsgSize, prefixSIDAllowed)
	}

	addr := p.addrString
	sent := make([]StaticRoute, 0, len(routes))
	sentNH := make(map[string]netip.Addr, len(routes))
	for i := range routes {
		route := &routes[i]
		fam := route.Family()
		// Resolve next-hop from RouteNextHop policy.
		nextHop, nextHopSelf, nhErr := p.resolveNextHopIntent(session, route.NextHop, fam)
		if nhErr != nil {
			p.warnStaticNextHopUnresolved(addr, route.Prefix, nhErr)
			continue
		}
		addPath := p.addPathFor(fam)
		scopeGen := p.scopeGeneration.Load()
		ub := message.GetUpdateBuilder(p.settings.LocalAS, p.IsIBGP(), p.asn4(), addPath)
		update, buildErr := buildStaticRouteUpdateNew(ub, route, nextHop, p.linkLocalNextHopFor(session, nextHop, fam), p.sendCtx.Load(), prefixSIDAllowed)
		if buildErr != nil {
			message.PutUpdateBuilder(ub)
			p.recordOriginFailure(buildErr, 1)
			routesLogger().Warn("static route not sent", "code", codeDoctorBGPRouteNotSent, "peer", addr, "prefix", route.Prefix, "error", buildErr)
			continue
		}
		owner := fwdItem{peer: p, session: session, originated: true, configStatic: true, nextHopSelf: nextHopSelf, scopeGeneration: scopeGen}
		err := session.sendUpdateOwnedWithSplit(context.Background(), update, maxMsgSize, addPath, bgptypes.ReplayNone, &owner, (*Session).writeUpdate)
		message.PutUpdateBuilder(ub)
		if err != nil {
			p.recordOriginRefusal(err, 1, routeWriteFailed)
			if isSessionFatalStaticSendError(session, err) {
				routesLogger().Debug("static route send stopped: session closed", "peer", addr, "prefix", route.Prefix.String(), "error", err)
				return sent, sentNH
			}
			p.warnStaticSendFailed(addr, "static route send failed", route.Prefix.String(), err)
			continue
		}
		sent = append(sent, *route)
		sentNH[route.RouteKey()] = nextHop
		routesLogger().Debug("route sent", "peer", addr, "prefix", route.Prefix.String(), "nextHop", route.NextHop.String())
	}
	return sent, sentNH
}

// negotiatedStaticRoutes answers the routes whose family this session
// negotiated, in their configured order, and logs each route it leaves out.
//
// RFC 4659 Section 3.4: "In order for two PEs to exchange labeled IPv6 VPN
// NLRIs, they MUST use BGP Capabilities Negotiation to ensure that they both
// are capable of properly processing such NLRIs."
//
// The same holds for every family a configured route can name, so the filter
// reads the negotiated set rather than a list of families. A route left out is
// not sent and so not recorded in Peer.staticWire: a later reload neither
// withdraws it nor claims the peer holds it. With no negotiated set there is no
// session to send on, and nothing is answered.
func (p *Peer) negotiatedStaticRoutes(routes []StaticRoute) []StaticRoute {
	nc := p.negotiated.Load()
	if nc == nil {
		return nil
	}
	kept := make([]StaticRoute, 0, len(routes))
	for i := range routes {
		fam := routes[i].Family()
		if !nc.Has(fam) {
			p.recordRefusal(routeFamilyMissing, 1, refusalDetail{fix: staticRouteFix})
			routesLogger().Warn("static route not sent: family not negotiated with the peer",
				"code", codeDoctorBGPRouteNotSent,
				"peer", p.addrString, "prefix", routes[i].Prefix.String(), "family", fam.String())
			continue
		}
		kept = append(kept, routes[i])
	}
	return kept
}

// sendStaticRoutesGrouped is sendStaticRoutes for a peer that asks for grouping:
// legacy IPv4-unicast routes with identical attributes travel in one UPDATE.
// Other routes use their family builder and are recorded independently.
//
// A legacy multi-route batch is all or nothing. BuildGroupedUnicast hands the whole
// group to one send, so a failure says nothing about which of its prefixes
// reached the peer, and the safe reading of "unknown" is that none did: the
// group is then left out of the answer, and a later reload announces it again
// rather than suppressing a route the peer may not hold.
func (p *Peer) sendStaticRoutesGroupedWithNextHops(session *Session, routes []StaticRoute, maxMsgSize int, prefixSIDAllowed bool) ([]StaticRoute, map[string]netip.Addr) {
	addr := p.addrString
	sent := make([]StaticRoute, 0, len(routes))
	sentNH := make(map[string]netip.Addr, len(routes))

	for _, grouped := range groupRoutesByAttributes(routes) {
		var params []message.UnicastParams
		var included []StaticRoute
		var includedNH []netip.Addr
		groupedNextHopSelf := false
		var groupedScopeGen uint64
		for i := range grouped {
			route := &grouped[i]
			fam := route.Family()
			nextHop, nextHopSelf, nhErr := p.resolveNextHopIntent(session, route.NextHop, fam)
			if nhErr != nil {
				p.warnStaticNextHopUnresolved(addr, route.Prefix, nhErr)
				continue
			}
			// RFC 8950 Section 3 carries IPv4 NLRI with IPv6 next hops in
			// MP_REACH, not legacy NLRI. RFC 8277 Section 2: "This is done by
			// sending a Multiprotocol BGP UPDATE message, i.e., an UPDATE
			// message with an MP_REACH_NLRI attribute as specified in [RFC4760]."
			// An IPv4 prefix alone therefore does not license legacy batching.
			legacyGroup := len(grouped) > 1 && fam == family.IPv4Unicast && nextHop.Is4()
			if legacyGroup {
				scopeGen := p.scopeGeneration.Load()
				if params == nil {
					params = make([]message.UnicastParams, 0, len(grouped))
					included = make([]StaticRoute, 0, len(grouped))
					includedNH = make([]netip.Addr, 0, len(grouped))
					groupedNextHopSelf = nextHopSelf
					groupedScopeGen = scopeGen
				} else if scopeGen != 0 && (groupedScopeGen == 0 || scopeGen < groupedScopeGen) {
					groupedScopeGen = scopeGen
				}
				params = append(params, toStaticRouteUnicastParams(route, nextHop, p.linkLocalNextHopFor(session, nextHop, fam), p.sendCtx.Load(), prefixSIDAllowed))
				included = append(included, *route)
				includedNH = append(includedNH, nextHop)
				continue
			}

			addPath := p.addPathFor(fam)
			scopeGen := p.scopeGeneration.Load()
			ub := message.GetUpdateBuilder(p.settings.LocalAS, p.IsIBGP(), p.asn4(), addPath)
			update, buildErr := buildStaticRouteUpdateNew(ub, route, nextHop, p.linkLocalNextHopFor(session, nextHop, fam), p.sendCtx.Load(), prefixSIDAllowed)
			if buildErr != nil {
				message.PutUpdateBuilder(ub)
				p.recordOriginFailure(buildErr, 1)
				routesLogger().Warn("static route not sent", "code", codeDoctorBGPRouteNotSent, "peer", addr, "prefix", route.Prefix, "error", buildErr)
				continue
			}
			owner := fwdItem{peer: p, session: session, originated: true, configStatic: true, nextHopSelf: nextHopSelf, scopeGeneration: scopeGen}
			err := session.sendUpdateOwnedWithSplit(context.Background(), update, maxMsgSize, addPath, bgptypes.ReplayNone, &owner, (*Session).writeUpdate)
			message.PutUpdateBuilder(ub)
			if err != nil {
				p.recordOriginRefusal(err, 1, routeWriteFailed)
				if isSessionFatalStaticSendError(session, err) {
					routesLogger().Debug("static route send stopped: session closed", "peer", addr, "prefix", route.Prefix.String(), "error", err)
					return sent, sentNH
				}
				p.warnStaticSendFailed(addr, "static route send failed", route.Prefix.String(), err)
				continue
			}
			sent = append(sent, *route)
			sentNH[route.RouteKey()] = nextHop
			routesLogger().Debug("route sent", "peer", addr, "prefix", route.Prefix.String(), "nextHop", route.NextHop.String())
		}

		if len(params) == 0 {
			continue
		}

		// Only resolved legacy IPv4 unicast reaches the size-aware batch builder.
		ub := message.GetUpdateBuilder(p.settings.LocalAS, p.IsIBGP(), p.asn4(), p.addPathFor(family.IPv4Unicast))
		sendConfigStatic := func(update *message.Update) error {
			owner := fwdItem{peer: p, session: session, originated: true, configStatic: true, nextHopSelf: groupedNextHopSelf, scopeGeneration: groupedScopeGen}
			return session.sendUpdateCounted(context.Background(), update, nil, bgptypes.ReplayNone, &owner, (*Session).writeUpdate)
		}
		unsent, err := ub.BuildGroupedUnicastUnsent(params, maxMsgSize, sendConfigStatic)
		message.PutUpdateBuilder(ub)
		if err != nil {
			p.recordOriginRefusal(err, unsent, routeWriteFailed)
			firstPrefix := included[0].Prefix.String()
			if isSessionFatalStaticSendError(session, err) {
				routesLogger().Debug("grouped static route send stopped: session closed", "peer", addr, "prefix", firstPrefix, "error", err)
				return sent, sentNH
			}
			p.warnStaticSendFailed(addr, "grouped static route send failed", firstPrefix, err)
			continue
		}
		sent = append(sent, included...)
		for i := range included {
			sentNH[included[i].RouteKey()] = includedNH[i]
			routesLogger().Debug("route sent", "peer", addr, "prefix", included[i].Prefix.String(), "nextHop", included[i].NextHop.String())
		}
	}
	return sent, sentNH
}

// deliverStaticRouteDelta moves a running session from the static route set it
// holds to the set wanted, by announcing what it does not have and withdrawing
// what the configuration no longer names.
//
// It is the reason StaticRoutes is a hot-swappable field: without it the new set
// would sit on the peer and reach no wire until the next connection, which is the
// silent-discard failure hotSwappableSettings exists to prevent
// (peer_settings_apply.go).
//
// Called from applyHotSwappableSettings AFTER p.mu is released, on the config
// reload goroutine. p.staticMu is what makes that safe: the establishment
// goroutine holds the same lock across "read the set, send it, record it"
// (sendInitialRoutes), so the two never interleave on one connection and a
// withdrawal can never precede the announcement it takes back.
//
// A connection that has not been sent its static set yet is left alone. Its
// initial send reads the settings under p.mu after this function's caller wrote
// them, so it sends the new set itself, and a delta as well would send every
// route twice.
func (p *Peer) deliverStaticRouteDelta(wanted []StaticRoute) {
	p.staticMu.Lock()
	defer p.staticMu.Unlock()

	session := p.currentSession()
	if session == nil || p.staticWire.session != session {
		return
	}

	announce, withdraw := staticRouteDelta(p.staticWire.routes, wanted)
	if len(announce) == 0 && len(withdraw) == 0 {
		return
	}
	p.configuredRecipeEpoch.Add(1)

	// A peer with no negotiated capabilities has no established session to
	// deliver on. Answering rather than assuming a default keeps this path from
	// building an UPDATE against an encoding nobody agreed.
	nc := p.negotiated.Load()
	if nc == nil {
		return
	}
	maxMsgSize := int(message.MaxMessageLength(msgtype.TypeUPDATE, nc.ExtendedMessage))

	// RFC 8669 Section 8: "The propagation to other ASes MUST be explicitly
	// configured." One answer for this whole delta, because it is a property of
	// the session rather than of a route (Peer.prefixSIDAllowed,
	// forward_prefix_sid.go).
	prefixSIDAllowed := p.prefixSIDAllowed()

	// Configured static sends and withdrawals carry send-scoped configStatic
	// provenance so the RIB retains them for refresh while skipping peer-up
	// replay (handleSentStructured, plugins/rib/rib_structured.go).
	p.withdrawStaticRoutes(session, withdraw, maxMsgSize, prefixSIDAllowed)
	sent, sentNH := p.sendStaticRoutesWithNextHops(session, announce, p.settings.GroupUpdates, maxMsgSize, prefixSIDAllowed)

	p.staticWire.routes = staticWireAfterDelta(wanted, announce, sent)
	p.staticWire.nextHops = staticWireNextHopsAfterDelta(p.staticWire.nextHops, p.staticWire.routes, sentNH)

	routesLogger().Debug("static routes delivered on the running session",
		"peer", p.addrString,
		"announced", len(sent),
		"withdrawn", len(withdraw),
		"held", len(p.staticWire.routes))
}

// reconcileConfiguredRoutes re-evaluates peer-configured local routes (static
// routes, default-originate, and registered plugin routes) against this peer's
// current export policy on session. Changed attributes emit replacement UPDATEs,
// unchanged routes are suppressed by Adj-RIB-Out signature equality, genuine
// policy denial synthesizes an ownRouteWithdrawal and updates staticWire.routes,
// and fail-closed filter errors preserve existing advertisements.
//
// RFC 4271 Section 9.1.3: "All routes in the Loc-RIB are processed into
// Adj-RIBs-Out according to configured policy."
func (p *Peer) reconcileConfiguredRoutes(ctx context.Context, session *Session) {
	if p == nil {
		return
	}
	if session == nil {
		return
	}
	if ctx.Err() != nil {
		return
	}
	p.staticMu.Lock()
	defer p.staticMu.Unlock()

	if p.currentSession() != session {
		return
	}
	if p.staticWire.session != session {
		return
	}
	nc := p.negotiated.Load()
	if nc == nil {
		return
	}
	maxMsgSize := int(message.MaxMessageLength(msgtype.TypeUPDATE, nc.ExtendedMessage))
	prefixSIDAllowed := p.prefixSIDAllowed()

	configured := p.negotiatedStaticRoutes(p.staticRoutes())
	if len(configured) > 0 {
		surviving, sentNH := p.reconcileStaticRouteList(ctx, session, configured, p.staticWire.routes, maxMsgSize, prefixSIDAllowed)
		p.staticWire.routes = surviving
		p.staticWire.nextHops = staticWireNextHopsAfterDelta(p.staticWire.nextHops, surviving, sentNH)
	}
	if ctx.Err() != nil {
		return
	}
	if len(p.settings.DefaultOriginate) > 0 {
		p.sendDefaultOriginateRoutesWithMode(ctx, session, nc, true, family.Family{})
	}
	if ctx.Err() != nil {
		return
	}
	if len(p.settings.PluginRoutes) > 0 {
		// Mirror sendInitialRoutes: plugin-registered routes stay untagged
		// (configStatic == false).
		sendReconcile := func(update *message.Update) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			owner := fwdItem{
				peer:                p,
				session:             session,
				originated:          true,
				ownRouteWithdrawal:  true,
				reconcileConfigured: true,
			}
			return session.sendUpdateCounted(ctx, update, nil, bgptypes.ReplayNone, &owner, (*Session).writeUpdate)
		}
		p.sendPluginRoutesVia(session, sendReconcile)
	}
}

// reconcileStaticRouteList re-evaluates each negotiated configured static route
// individually under reconcileConfigured mode with send-scoped configStatic
// provenance and returns the surviving set and resolved next hops for
// Peer.staticWire. Caller MUST hold p.staticMu.
func (p *Peer) reconcileStaticRouteList(ctx context.Context, session *Session, routes, held []StaticRoute, maxMsgSize int, prefixSIDAllowed bool) ([]StaticRoute, map[string]netip.Addr) {
	heldByKey := make(map[string]struct{}, len(held))
	for i := range held {
		heldByKey[held[i].RouteKey()] = struct{}{}
	}
	addr := p.addrString
	surviving := make([]StaticRoute, 0, len(routes))
	sentNH := make(map[string]netip.Addr, len(routes))
	keepRemainingHeld := func(from int) ([]StaticRoute, map[string]netip.Addr) {
		for j := from; j < len(routes); j++ {
			if _, wasHeld := heldByKey[routes[j].RouteKey()]; wasHeld {
				surviving = append(surviving, routes[j])
			}
		}
		return surviving, sentNH
	}
	for i := range routes {
		if ctx.Err() != nil {
			return keepRemainingHeld(i)
		}
		route := &routes[i]
		key := route.RouteKey()
		_, wasHeld := heldByKey[key]
		fam := route.Family()
		nextHop, nextHopSelf, nhErr := p.resolveNextHopIntent(session, route.NextHop, fam)
		if nhErr != nil {
			p.warnStaticNextHopUnresolved(addr, route.Prefix, nhErr)
			if wasHeld {
				surviving = append(surviving, *route)
			}
			continue
		}
		addPath := p.addPathFor(fam)
		scopeGen := p.scopeGeneration.Load()
		ub := message.GetUpdateBuilder(p.settings.LocalAS, p.IsIBGP(), p.asn4(), addPath)
		update, buildErr := buildStaticRouteUpdateNew(ub, route, nextHop, p.linkLocalNextHopFor(session, nextHop, fam), p.sendCtx.Load(), prefixSIDAllowed)
		if buildErr != nil {
			message.PutUpdateBuilder(ub)
			p.recordOriginFailure(buildErr, 1)
			routesLogger().Warn("static route not sent", "code", codeDoctorBGPRouteNotSent, "peer", addr, "prefix", route.Prefix, "error", buildErr)
			if wasHeld {
				surviving = append(surviving, *route)
			}
			continue
		}
		owner := fwdItem{
			peer:                p,
			session:             session,
			originated:          true,
			configStatic:        true,
			nextHopSelf:         nextHopSelf,
			scopeGeneration:     scopeGen,
			ownRouteWithdrawal:  true,
			reconcileConfigured: true,
		}
		err := session.sendUpdateOwnedWithSplit(ctx, update, maxMsgSize, addPath, bgptypes.ReplayNone, &owner, (*Session).writeUpdate)
		message.PutUpdateBuilder(ub)
		if err != nil {
			p.recordOriginRefusal(err, 1, routeWriteFailed)
			if isSessionFatalStaticSendError(session, err) {
				routesLogger().Debug("static route reconcile stopped: session closed", "peer", addr, "prefix", route.Prefix.String(), "error", err)
				return keepRemainingHeld(i)
			}
			p.warnStaticSendFailed(addr, "static route reconcile send failed", route.Prefix.String(), err)
			if wasHeld {
				surviving = append(surviving, *route)
			}
			continue
		}
		switch {
		case owner.reconcileFailed:
			if wasHeld {
				surviving = append(surviving, *route)
			}
		case owner.reconcileDenied:
			// Genuine policy denial withdrew any held advertisement.
		default:
			surviving = append(surviving, *route)
			sentNH[key] = nextHop
		}
	}
	return surviving, sentNH
}

// readvertiseStaticRoutesForFamily re-evaluates configured static routes of
// fam on session after an RFC 2545 / RFC 4659 next-hop condition flip while
// leaving Peer.staticWire entries for every other family untouched.
//
// RFC 2545 Section 3: "The link-local address shall be included in the Next Hop
// field if and only if the BGP speaker shares a common subnet with the entity
// identified by the global IPv6 address carried in the Network Address of Next
// Hop field and the peer the route is being advertised to."
//
// If next-hop resolution now fails for a previously held route of fam, the
// route is withdrawn via withdrawStaticRoutes (falling back to its recorded
// staticWire.nextHops address) and removed from staticWire. Otherwise each
// route of fam is rebuilt with the current link-scope generation and sent with
// send-scoped configStatic and nextHopSelf provenance.
func (p *Peer) readvertiseStaticRoutesForFamily(ctx context.Context, session *Session, fam family.Family) {
	if p == nil {
		return
	}
	if session == nil {
		return
	}
	if ctx.Err() != nil {
		return
	}
	p.staticMu.Lock()
	defer p.staticMu.Unlock()

	if p.currentSession() != session {
		return
	}
	if p.staticWire.session != session {
		return
	}
	nc := p.negotiated.Load()
	if nc == nil {
		return
	}
	if !nc.Has(fam) {
		return
	}

	otherRoutes := make([]StaticRoute, 0, len(p.staticWire.routes))
	heldFamByKey := make(map[string]StaticRoute)
	for i := range p.staticWire.routes {
		rt := p.staticWire.routes[i]
		if rt.Family() == fam {
			heldFamByKey[rt.RouteKey()] = rt
			continue
		}
		otherRoutes = append(otherRoutes, rt)
	}

	allConfigured := p.staticRoutes()
	configuredFam := make([]StaticRoute, 0, len(allConfigured))
	for i := range allConfigured {
		if allConfigured[i].Family() == fam {
			configuredFam = append(configuredFam, allConfigured[i])
		}
	}
	if len(configuredFam) == 0 && len(heldFamByKey) == 0 {
		return
	}

	maxMsgSize := int(message.MaxMessageLength(msgtype.TypeUPDATE, nc.ExtendedMessage))
	prefixSIDAllowed := p.prefixSIDAllowed()
	addr := p.addrString

	survivingFam := make([]StaticRoute, 0, len(configuredFam))
	sentFamNH := make(map[string]netip.Addr, len(configuredFam))

	keepRemainingHeld := func(from int) {
		for j := from; j < len(configuredFam); j++ {
			if _, wasHeld := heldFamByKey[configuredFam[j].RouteKey()]; wasHeld {
				survivingFam = append(survivingFam, configuredFam[j])
			}
		}
	}

	for i := range configuredFam {
		if ctx.Err() != nil {
			keepRemainingHeld(i)
			break
		}
		route := &configuredFam[i]
		key := route.RouteKey()
		_, wasHeld := heldFamByKey[key]

		nextHop, nextHopSelf, nhErr := p.resolveNextHopIntent(session, route.NextHop, fam)
		if nhErr != nil {
			p.warnStaticNextHopUnresolved(addr, route.Prefix, nhErr)
			if wasHeld {
				p.withdrawStaticRoutes(session, []StaticRoute{*route}, maxMsgSize, prefixSIDAllowed)
			}
			continue
		}

		addPath := p.addPathFor(fam)
		scopeGen := p.scopeGeneration.Load()
		ub := message.GetUpdateBuilder(p.settings.LocalAS, p.IsIBGP(), p.asn4(), addPath)
		update, buildErr := buildStaticRouteUpdateNew(ub, route, nextHop, p.linkLocalNextHopFor(session, nextHop, fam), p.sendCtx.Load(), prefixSIDAllowed)
		if buildErr != nil {
			message.PutUpdateBuilder(ub)
			p.recordOriginFailure(buildErr, 1)
			routesLogger().Warn("static route not sent", "code", codeDoctorBGPRouteNotSent, "peer", addr, "prefix", route.Prefix, "error", buildErr)
			if wasHeld {
				survivingFam = append(survivingFam, *route)
			}
			continue
		}

		owner := fwdItem{
			peer:            p,
			session:         session,
			originated:      true,
			configStatic:    true,
			nextHopSelf:     nextHopSelf,
			scopeGeneration: scopeGen,
		}
		err := session.sendUpdateOwnedWithSplit(ctx, update, maxMsgSize, addPath, bgptypes.ReplayNone, &owner, (*Session).writeUpdate)
		message.PutUpdateBuilder(ub)
		if err != nil {
			p.recordOriginRefusal(err, 1, routeWriteFailed)
			if isSessionFatalStaticSendError(session, err) {
				routesLogger().Debug("static route readvertise stopped: session closed", "peer", addr, "prefix", route.Prefix.String(), "error", err)
				keepRemainingHeld(i)
				break
			}
			p.warnStaticSendFailed(addr, "static route readvertise send failed", route.Prefix.String(), err)
			if wasHeld {
				survivingFam = append(survivingFam, *route)
			}
			continue
		}
		survivingFam = append(survivingFam, *route)
		sentFamNH[key] = nextHop
	}

	combined := make([]StaticRoute, 0, len(otherRoutes)+len(survivingFam))
	combined = append(combined, otherRoutes...)
	combined = append(combined, survivingFam...)
	p.staticWire.routes = combined
	p.staticWire.nextHops = staticWireNextHopsAfterDelta(p.staticWire.nextHops, combined, sentFamNH)
}

// withdrawStaticRoutes takes routes back from a running session.
//
// The withdrawal is built from the ANNOUNCEMENT the peer received, and then
// rewritten with message.SynthesizeWithdraw: the NLRI moves into the Withdrawn
// Routes field for IPv4 unicast, and MP_REACH_NLRI becomes MP_UNREACH_NLRI for
// every other family (RFC 4760 Section 4), with a labeled NLRI's label stack, one
// label or several, replaced by the one Compatibility field of RFC 8277 Section 2.4
// (framed with the family's send ADD-PATH). That is what makes one code path serve
// a VPN route, a labeled-unicast route and a plain prefix alike, without this
// package naming an NLRI type that lives in a plugin.
//
// RFC 4271 Section 4.3 identifies a withdrawn route "in the context of the BGP
// speaker - BGP speaker connection to which it has been previously advertised",
// so a connection that has advertised nothing is written nothing, exactly as the
// API rail decides it (withdrawBatchFromPeers, reactor_api_batch.go). The caller
// only ever passes routes taken from Peer.staticWire, which is what this
// connection was sent, so the guard fires for a connection whose initial send
// reached no socket at all.
func (p *Peer) withdrawStaticRoutes(session *Session, routes []StaticRoute, maxMsgSize int, prefixSIDAllowed bool) {
	if len(routes) == 0 {
		return
	}
	if session == nil || !session.advertised.Load() {
		routesLogger().Info("withdrawal withheld: this session has advertised no route to the peer",
			"peer", p.addrString,
			"routes", len(routes),
			"rfc", "RFC 4271 Section 4.3")
		return
	}

	handle := getBuildBuf()
	defer putBuildBuf(handle)

	for i := range routes {
		route := &routes[i]
		fam := route.Family()
		nextHop, nhErr := p.resolveNextHop(session, route.NextHop, fam)
		if nhErr != nil {
			if recorded, ok := p.staticWire.nextHops[route.RouteKey()]; ok && recorded.IsValid() {
				nextHop = recorded
				nhErr = nil
			}
		}
		if nhErr != nil {
			p.recordRefusal(routeNextHopFailed, 1, refusalDetail{fix: staticNextHopFix})
			routesLogger().Warn("static route not withdrawn: its next hop no longer resolves",
				"code", codeDoctorBGPRouteNotSent,
				"peer", p.addrString, "prefix", route.Prefix, "error", nhErr)
			continue
		}
		addPath := p.addPathFor(fam)
		scopeGen := p.scopeGeneration.Load()

		ub := message.GetUpdateBuilder(p.settings.LocalAS, p.IsIBGP(), p.asn4(), addPath)
		update, buildErr := buildStaticRouteUpdateNew(ub, route, nextHop, p.linkLocalNextHopFor(session, nextHop, fam), p.sendCtx.Load(), prefixSIDAllowed)
		if buildErr != nil {
			message.PutUpdateBuilder(ub)
			p.recordOriginFailure(buildErr, 1)
			routesLogger().Warn("static route not withdrawn: its announcement does not build",
				"code", codeDoctorBGPRouteNotSent,
				"peer", p.addrString, "prefix", route.Prefix, "error", buildErr)
			continue
		}
		body, ok := updateBody(handle.Buf, update)
		message.PutUpdateBuilder(ub)
		if !ok {
			p.recordRefusal(routeSizeExceeded, 1, refusalDetail{fix: staticRouteFix})
			routesLogger().Warn("static route not withdrawn: its announcement does not fit the build buffer",
				"code", codeDoctorBGPRouteNotSent,
				"peer", p.addrString, "prefix", route.Prefix)
			continue
		}
		withdrawn, changed := message.SynthesizeWithdraw(body, addPath)
		if !changed {
			p.recordRefusal(routeBuildFailed, 1, refusalDetail{fix: staticRouteFix})
			routesLogger().Warn("static route not withdrawn: its announcement carries no reachable route",
				"code", codeDoctorBGPRouteNotSent,
				"peer", p.addrString, "prefix", route.Prefix)
			continue
		}
		owner := fwdItem{peer: p, session: session, originated: true, configStatic: true, scopeGeneration: scopeGen}
		if err := session.sendBodyOwnedWithSplit(context.Background(), withdrawn, maxMsgSize, addPath, bgptypes.ReplayNone, &owner); err != nil {
			p.recordOriginRefusal(err, 1, routeWriteFailed)
			if isSessionFatalStaticSendError(session, err) {
				routesLogger().Debug("static route withdraw stopped: session closed", "peer", p.addrString, "prefix", route.Prefix.String(), "error", err)
				return
			}
			p.warnStaticSendFailed(p.addrString, "static route withdraw failed", route.Prefix.String(), err)
			continue
		}
		routesLogger().Debug("route withdrawn", "peer", p.addrString, "prefix", route.Prefix.String())
	}
}

// updateBody lays a built UPDATE out as one RFC 4271 Section 4.3 message body:
// the withdrawn-routes length and field, the path-attributes length and field,
// and the NLRI. It answers false when buf cannot hold the result, which is the
// caller's signal that nothing was written.
//
// The header is left off because the two readers of the answer, SynthesizeWithdraw
// and ParseUpdateSections, both take a body.
func updateBody(buf []byte, update *message.Update) ([]byte, bool) {
	if update == nil {
		return nil, false
	}
	total := 2 + len(update.WithdrawnRoutes) + 2 + len(update.PathAttributes) + len(update.NLRI)
	if total > len(buf) || len(update.WithdrawnRoutes) > 0xFFFF || len(update.PathAttributes) > 0xFFFF {
		return nil, false
	}

	//nolint:gosec // G115: both lengths are bounded above.
	binary.BigEndian.PutUint16(buf[0:2], uint16(len(update.WithdrawnRoutes)))
	n := 2
	n += copy(buf[n:], update.WithdrawnRoutes)
	//nolint:gosec // G115: both lengths are bounded above.
	binary.BigEndian.PutUint16(buf[n:n+2], uint16(len(update.PathAttributes)))
	n += 2
	n += copy(buf[n:], update.PathAttributes)
	n += copy(buf[n:], update.NLRI)
	return buf[:n], true
}

// staticRouteDelta answers what a session holding held must be sent to hold
// wanted instead: the routes to announce, and the routes to withdraw.
//
// Identity is StaticRoute.RouteKey, which is prefix, route distinguisher and path
// identifier -- what the peer keys its own table on. A route whose key stays and
// whose attributes change is announced and NOT withdrawn: RFC 4271 Section 3.1
// makes a second advertisement of one destination replace the first, so a
// withdrawal beside it would take the new route away again.
func staticRouteDelta(held, wanted []StaticRoute) (announce, withdraw []StaticRoute) {
	wantedByKey := make(map[string]int, len(wanted))
	for i := range wanted {
		wantedByKey[wanted[i].RouteKey()] = i
	}
	heldByKey := make(map[string]int, len(held))
	for i := range held {
		heldByKey[held[i].RouteKey()] = i
	}

	for i := range held {
		if _, keeps := wantedByKey[held[i].RouteKey()]; !keeps {
			withdraw = append(withdraw, held[i])
		}
	}
	for i := range wanted {
		at, has := heldByKey[wanted[i].RouteKey()]
		if has && reflect.DeepEqual(held[at], wanted[i]) {
			continue
		}
		announce = append(announce, wanted[i])
	}
	return announce, withdraw
}

// staticWireAfterDelta is the set the connection holds once a delta has been
// delivered: every wanted route, minus the ones the announce failed to send.
//
// A route the announce did not reach the wire with is left out so a later reload
// announces it again. A route the withdrawal failed on is left out too, because
// it is not in wanted: the peer may still hold it, and re-announcing a route it
// has costs one UPDATE where the other reading blackholes it (adj_rib_out.go,
// forget).
func staticWireAfterDelta(wanted, announce, sent []StaticRoute) []StaticRoute {
	if len(announce) == len(sent) {
		return wanted
	}

	sentKeys := make(map[string]struct{}, len(sent))
	for i := range sent {
		sentKeys[sent[i].RouteKey()] = struct{}{}
	}
	announced := make(map[string]struct{}, len(announce))
	for i := range announce {
		announced[announce[i].RouteKey()] = struct{}{}
	}

	after := make([]StaticRoute, 0, len(wanted))
	for i := range wanted {
		key := wanted[i].RouteKey()
		if _, owed := announced[key]; owed {
			if _, ok := sentKeys[key]; !ok {
				continue
			}
		}
		after = append(after, wanted[i])
	}
	return after
}

// sameStaticRouteSet reports whether two headers name the same routes without
// comparing them: every writer of PeerSettings.StaticRoutes REPLACES the slice
// and none mutates the backing array, so one header is one set.
//
// It is how applyHotSwappableSettings knows whether the copier it was given
// delivered this field. Reading the answer off the write itself is what keeps a
// field from being classified swappable and then not delivered, which is the
// invariant hotSwappableSettings guards (peer_settings_apply.go).
func sameStaticRouteSet(a, b []StaticRoute) bool {
	if len(a) != len(b) {
		return false
	}
	if len(a) == 0 {
		return true
	}
	return &a[0] == &b[0]
}

// isSessionFatalStaticSendError reports whether err or session state means the
// BGP session can no longer accept further static-route writes. Every other
// error (such as route-scoped build, split, or Adj-RIB-Out filter errors)
// condemns only the current route so later independent static routes still go
// out while the session remains Established.
func isSessionFatalStaticSendError(session *Session, err error) bool {
	if session == nil {
		return true
	}
	if session.tearingDown.Load() {
		return true
	}
	if session.State() != fsm.StateEstablished {
		return true
	}
	if errors.Is(err, ErrNotConnected) {
		return true
	}
	if errors.Is(err, ErrInvalidState) {
		return true
	}
	if errors.Is(err, ErrSessionTearingDown) {
		return true
	}
	if errors.Is(err, context.Canceled) {
		return true
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	return false
}

// warnStaticSendFailed reports a static route skipped because sending it failed
// while the BGP session remained up. Rate-limited per peer so a bulk failure
// emits one coded warning per second.
func (p *Peer) warnStaticSendFailed(addr, operation, prefixStr string, err error) {
	subject := addr
	if subject == "" {
		subject = p.peerAddrLabel()
	}
	if emit, suppressed := p.routeNotSentLog.allow(p.nowUnixNano()); emit {
		routesLogger().Warn(operation,
			"code", codeDoctorBGPRouteNotSent,
			"peer", subject,
			"prefix", prefixStr,
			"why", "the configured static route was skipped while the BGP session stays up",
			"fix", fixRouteNotSent,
			"suppressed-since-last", suppressed,
			"error", err)
	}
	report.RaiseErrorFixOnce(reportSourceBGP, codeDoctorBGPRouteNotSent, subject,
		report.FitMessage("BGP "+operation+" ("+prefixStr+") on peer "+subject+": "+err.Error()),
		fixRouteNotSent, wellKnownScanLogInterval)
}

// warnStaticNextHopUnresolved reports a static route skipped because its next
// hop failed to resolve. Rate-limited per peer so a broken next-hop policy
// over many configured routes emits one coded warning per second.
func (p *Peer) warnStaticNextHopUnresolved(addr string, prefix netip.Prefix, nhErr error) {
	p.recordRefusal(routeNextHopFailed, 1, refusalDetail{fix: staticNextHopFix})
	prefixStr := prefix.String()
	subject := addr
	if subject == "" {
		subject = p.peerAddrLabel()
	}
	if emit, suppressed := p.routeNotSentLog.allow(p.nowUnixNano()); emit {
		routesLogger().Warn("static route not sent: next-hop resolution failed",
			"code", codeDoctorBGPRouteNotSent,
			"peer", subject,
			"prefix", prefixStr,
			"why", "the configured static route was skipped while the BGP session stays up",
			"fix", fixRouteNotSent,
			"suppressed-since-last", suppressed,
			"error", nhErr)
	}
	report.RaiseErrorFixOnce(reportSourceBGP, codeDoctorBGPRouteNotSent, subject,
		report.FitMessage("BGP static route "+prefixStr+" was not sent to peer "+subject+": next-hop resolution failed: "+nhErr.Error()),
		fixRouteNotSent, wellKnownScanLogInterval)
}

// configuredStaticRecipeForKey checks whether this peer still has a live
// configured static route matching (fam, keyNLRI, addPath) on a negotiated
// family, and if so builds a fresh pre-gate UPDATE for transactional renewal or
// restoration.
func (p *Peer) configuredStaticRecipeForKey(session *Session, fam family.Family, keyNLRI []byte, addPath bool) (update *message.Update, epoch, scopeGen uint64, ok bool) {
	if p == nil {
		return nil, 0, 0, false
	}
	if session == nil {
		return nil, 0, 0, false
	}
	if len(keyNLRI) == 0 {
		return nil, 0, 0, false
	}
	nc := p.negotiated.Load()
	if nc == nil {
		return nil, 0, 0, false
	}
	if !nc.Has(fam) {
		return nil, 0, 0, false
	}
	epoch = p.configuredRecipeEpoch.Load()
	routes := p.staticRoutes()
	prefixSIDAllowed := p.prefixSIDAllowed()
	for i := range routes {
		route := &routes[i]
		if route.Family() != fam {
			continue
		}
		nextHop, nhErr := p.resolveNextHop(session, route.NextHop, fam)
		if nhErr != nil {
			continue
		}
		scopeGen = p.scopeGeneration.Load()
		ub := message.GetUpdateBuilder(p.settings.LocalAS, p.IsIBGP(), p.asn4(), addPath)
		built, buildErr := buildStaticRouteUpdateNew(ub, route, nextHop, p.linkLocalNextHopFor(session, nextHop, fam), p.sendCtx.Load(), prefixSIDAllowed)
		if buildErr != nil {
			message.PutUpdateBuilder(ub)
			continue
		}
		if built == nil {
			message.PutUpdateBuilder(ub)
			continue
		}
		if updateMatchesKeyNLRI(built, fam, keyNLRI) {
			cloned := cloneMessageUpdate(built)
			message.PutUpdateBuilder(ub)
			return cloned, epoch, scopeGen, true
		}
		message.PutUpdateBuilder(ub)
	}
	return nil, 0, 0, false
}

func updateMatchesKeyNLRI(update *message.Update, fam family.Family, keyNLRI []byte) bool {
	if update == nil {
		return false
	}
	if len(keyNLRI) == 0 {
		return false
	}
	if fam == family.IPv4Unicast && len(update.NLRI) > 0 {
		return bytes.Equal(update.NLRI, keyNLRI)
	}
	_, _, val, found := attribute.AttrFind(update.PathAttributes, attribute.AttrMPReachNLRI)
	if !found {
		return false
	}
	if len(val) < 5 {
		return false
	}
	mpFam, off, err := pathsLimitMP(val, true)
	// refuse-by-default: guards configuredStaticRecipeForKey -- malformed MP_REACH cannot match a configured recipe key, so returning false fails closed
	if err != nil {
		return false
	}
	if mpFam != fam {
		return false
	}
	return bytes.Equal(val[off:], keyNLRI)
}

func cloneMessageUpdate(u *message.Update) *message.Update {
	if u == nil {
		return nil
	}
	return &message.Update{
		WithdrawnRoutes: bytes.Clone(u.WithdrawnRoutes),
		PathAttributes:  bytes.Clone(u.PathAttributes),
		NLRI:            bytes.Clone(u.NLRI),
	}
}

// configuredSlotRevision reads the current sent revision from p.adjOut for the
// single announced route encoded in update on session. Returns (0, false) when
// the slot is empty (e.g., previously denied by export policy) or unbound.
func (p *Peer) configuredSlotRevision(session *Session, update *message.Update) (uint64, bool) {
	if p == nil {
		return 0, false
	}
	if session == nil {
		return 0, false
	}
	if update == nil {
		return 0, false
	}
	handle := getBuildBuf()
	defer putBuildBuf(handle)

	body, ok := updateBody(handle.Buf, update)
	if !ok {
		return 0, false
	}
	encoding := bgpctx.Registry.Get(session.sendCtxID)
	var scratch [nlrisplit.PrefixKeyScratchSize]byte
	var rev uint64
	found := false
	err := walkAnnouncedNLRI(body, encoding, func(fam family.Family, raw []byte, _ bool, _ int) bool {
		key, keyErr := adjOutKeyFor(encoding, fam, raw, false, scratch[:])
		if keyErr != nil {
			return false
		}
		rev, found = p.adjOut.slotRevision(session, key)
		return false
	})
	if err != nil {
		return 0, false
	}
	return rev, found
}

// refreshStaticRoutesForFamily re-advertises configured static routes of fam on
// session during a reactor-answered refresh for a peer with `rib from disable`
// (C-14). Skips any prefix currently held by a standing direct route in
// skipDirectEntries so the direct route wins while standing. Each configured
// route carries its slot's stored sent receipt with ReplayRefresh when
// populated (keeping owner/revision and allowing export-policy denial to
// withdraw it), or writes fresh when the slot has no entry.
func (p *Peer) refreshStaticRoutesForFamily(ctx context.Context, session *Session, fam family.Family, skipDirectEntries []directOriginSnapshotEntry) (sentCount, refusedCount int, err error) {
	if p == nil {
		return 0, 0, nil
	}
	if session == nil {
		return 0, 0, nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return 0, 0, ctxErr
	}
	p.staticMu.Lock()
	defer p.staticMu.Unlock()

	if p.currentSession() != session {
		return 0, 0, nil
	}
	nc := p.negotiated.Load()
	if nc == nil {
		return 0, 0, nil
	}
	if !nc.Has(fam) {
		return 0, 0, nil
	}

	allConfigured := p.staticRoutes()
	if len(allConfigured) == 0 {
		return 0, 0, nil
	}

	maxMsgSize := int(message.MaxMessageLength(msgtype.TypeUPDATE, nc.ExtendedMessage))
	prefixSIDAllowed := p.prefixSIDAllowed()
	addr := p.addrString
	destOwner := p.sourceOwner
	destSession := session.initialReplay.Load()
	bindDest := destOwner != 0 && destSession != 0 && p.establishedSession.Load() == session

	var lastErr error
	for i := range allConfigured {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return sentCount, refusedCount, ctxErr
		}
		rt := &allConfigured[i]
		if rt.Family() != fam {
			continue
		}
		if directEntriesCoverStatic(skipDirectEntries, rt) {
			continue
		}
		nextHop, nextHopSelf, nhErr := p.resolveNextHopIntent(session, rt.NextHop, fam)
		if nhErr != nil {
			p.warnStaticNextHopUnresolved(addr, rt.Prefix, nhErr)
			refusedCount++
			lastErr = nhErr
			continue
		}
		addPath := p.addPathFor(fam)
		scopeGen := p.scopeGeneration.Load()
		ub := message.GetUpdateBuilder(p.settings.LocalAS, p.IsIBGP(), p.asn4(), addPath)
		update, buildErr := buildStaticRouteUpdateNew(ub, rt, nextHop, p.linkLocalNextHopFor(session, nextHop, fam), p.sendCtx.Load(), prefixSIDAllowed)
		if buildErr != nil {
			message.PutUpdateBuilder(ub)
			p.recordOriginFailure(buildErr, 1)
			routesLogger().Warn("static route not sent", "code", codeDoctorBGPRouteNotSent, "peer", addr, "prefix", rt.Prefix, "error", buildErr)
			refusedCount++
			lastErr = buildErr
			continue
		}
		rev, hasRev := p.configuredSlotRevision(session, update)
		owner := fwdItem{
			peer:            p,
			session:         session,
			originated:      true,
			configStatic:    true,
			nextHopSelf:     nextHopSelf,
			scopeGeneration: scopeGen,
		}
		replay := bgptypes.ReplayNone
		if hasRev {
			owner.authority = adjOutExpected
			owner.expectedMessage = rev
			if bindDest {
				owner.destinationOwner = destOwner
				owner.destinationSession = destSession
			}
			replay = bgptypes.ReplayRefresh
		}
		sendErr := session.sendUpdateOwnedWithSplit(ctx, update, maxMsgSize, addPath, replay, &owner, (*Session).writeUpdate)
		message.PutUpdateBuilder(ub)
		if sendErr != nil {
			p.recordOriginRefusal(sendErr, 1, routeWriteFailed)
			refusedCount++
			lastErr = sendErr
			if isSessionFatalStaticSendError(session, sendErr) {
				routesLogger().Debug("static route refresh stopped: session closed", "peer", addr, "prefix", rt.Prefix.String(), "error", sendErr)
				return sentCount, refusedCount, lastErr
			}
			p.warnStaticSendFailed(addr, "static route refresh send failed", rt.Prefix.String(), sendErr)
			continue
		}
		sentCount++
	}
	return sentCount, refusedCount, lastErr
}
