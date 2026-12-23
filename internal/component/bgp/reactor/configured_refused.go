// Design: docs/architecture/bgp/structural-forwarding.md -- withheld routes are withdrawn, originated routes
// Related: origin_refused.go -- the withdrawal of a route that could not be sent
// Related: peer_initial_sync.go -- the default, plugin and queued routes these withdrawals stand in for
// Related: peer_static_wire.go -- the reconcile of configured routes

package reactor

import (
	"context"
	"fmt"
	"net/netip"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
)

// withdrawRefusedDefault withdraws the default route of fam this peer can hold
// an older version of, after cause refused its new version, and returns cause,
// joined with the withdrawal's own failure. newest is the last message ID
// allocated before the attempt began.
//
// The final writer decides whether the peer holds one that `default-originate`
// sent (adjOutWrite.allow). On the first send of a session it holds none, but the
// static phase before it can have sent a default route of its own, which stays
// (originSlotDefault). A connection that is closing, or that has advertised no
// route, is sent nothing. MUST be called without writeMu held.
//
// RFC 4271 Section 9.1.3: "If a route in Loc-RIB is excluded from a particular
// Adj-RIB-Out, the previously advertised route in that Adj-RIB-Out MUST be
// withdrawn from service by means of an UPDATE message (see 9.2)."
func (p *Peer) withdrawRefusedDefault(ctx context.Context, session *Session, fam family.Family, prefix netip.Prefix, cause error, newest uint64) error {
	if isSessionFatalStaticSendError(session, cause) {
		return cause
	}
	if !session.advertised.Load() {
		return cause
	}
	owner := fwdItem{peer: p, session: session, originated: true, configStatic: true, slotOrigin: originSlotDefault}
	held := []nlri.NLRI{nlri.NewINET(fam, prefix, 0, p.addPathFor(fam))}
	if err := p.sendRefusedRoutes(ctx, session, fam, held, &owner, newest); err != nil {
		return fmt.Errorf("%w; the default route sent before was not withdrawn: %w", cause, err)
	}
	return cause
}

// withdrawRefusedPlugin withdraws the routes of update, configured routes of a
// plugin that cause refused, where a plugin's route is what the peer holds. It
// returns cause, joined with the withdrawal's own failure.
func (p *Peer) withdrawRefusedPlugin(session *Session, update *message.Update, cause error, newest uint64) error {
	owner := fwdItem{peer: p, session: session, originated: true, slotOrigin: originSlotPlugin}
	return p.withdrawRefusedSend(session, update, &owner, cause, newest)
}

// withdrawUnbuiltPluginRoutes withdraws the versions this peer holds of plugin
// routes of fam whose new version did not build. routes are NLRIs in this peer's
// wire form. As for a refused send of the same reconcile (withdrawRefusedPlugin),
// a route that another origin put in the slot stays. A failure is logged, because
// the refusal is already counted. MUST be called without writeMu held.
func (p *Peer) withdrawUnbuiltPluginRoutes(ctx context.Context, session *Session, fam family.Family, routes [][]byte, maxMsgSize int) {
	newest := currentMsgID()
	owner := fwdItem{peer: p, session: session, originated: true, slotOrigin: originSlotPlugin}
	addPath := p.addPathFor(fam)
	for len(routes) > 0 {
		count, octets := 1, len(routes[0])
		for count < len(routes) && octets+len(routes[count]) <= refusedRunOctets {
			octets += len(routes[count])
			count++
		}
		updates, err := session.refusedWithdrawals(reachableBody(fam, concatNLRIs(routes[:count])))
		if err == nil {
			err = session.sendRefusedWithdrawals(ctx, updates, maxMsgSize, addPath, &owner, newest)
		}
		if err != nil {
			routesLogger().Warn("plugin routes not withdrawn after they could not be built",
				"code", codeDoctorBGPRouteNotSent, "peer", p.addrString, "family", fam.String(), "routes", len(routes), "error", err)
			return
		}
		routes = routes[count:]
	}
}

// refusedQueuedRunLocked returns the routes of the queued announcement at start
// and of the entries its command queued with it (queuedAnnounceRunLocked), and
// how many entries they are. One command has one next hop, so a next hop that
// does not resolve refuses all of them, and one withdrawal can name them all.
// A retired entry is counted and carries no route. MUST be called with p.mu held.
func (p *Peer) refusedQueuedRunLocked(start int, addPath bool, addr string) (routes []nlri.NLRI, entries int) {
	more := p.queuedAnnounceRunLocked(start, addPath, refusedRunOctets)
	routes = append(make([]nlri.NLRI, 0, 1+len(more)), p.opQueue[start].Route.NLRI())
	for i := range more {
		if more[i].Retired {
			logRetiredDropped(addr, &more[i])
			continue
		}
		routes = append(routes, more[i].Route.NLRI())
	}
	return routes, 1 + len(more)
}
