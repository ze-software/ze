// Design: docs/architecture/core-design.md — UPDATE forwarding, grouped sending, route refresh
// Design: docs/architecture/buffer-architecture.md -- zero-copy, copy-on-modify (shares Incoming Peer Pool buffer across peers)
// RFC: standards/rfc/short/rfc4271.md — LOCAL_PREF is internal-only (Section 5.1.5)
// RFC: standards/rfc/short/rfc4456.md — route reflection attribute injection (Section 8)
// Overview: reactor_api.go — API command handling core
// Related: reactor_api_batch.go — NLRI batch operations
// Related: reactor_wire.go — zero-allocation wire UPDATE builders
// Related: reactor_api_forward_batch.go — batch forwarding and dedup
// Related: forward_pool.go — per-peer forward worker pool used by ForwardUpdate
// Related: update_group.go — cross-peer UPDATE grouping index
// Related: forward_scratch.go — pooled per-UPDATE forward section scratch
// Detail: forward_build.go — progressive build for egress attribute modification
package reactor

import (
	"context"
	"errors"
	"fmt"
	"maps"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var errNoEstablishedPeersToForwardTo = errors.New("no established peers to forward to")

// errAllDestinationsSuppressed reports that every destination was skipped by a
// POLICY decision -- RFC 7947 community forwarding, RFC 4456 reflection rules, or
// an egress filter step -- rather than by a failure to build or dispatch the wire.
//
// The two are indistinguishable from dispatchedCount alone, and conflating them
// is not cosmetic: a caller that treats "nothing dispatched" as success in order
// to tolerate suppression then also swallows read-buffer exhaustion and
// wire-build failures, which are exactly the load-dependent drops worth
// reporting. Callers that must tell them apart test for this sentinel; callers
// that only care whether anything was sent can keep testing for the other.
var errAllDestinationsSuppressed = errors.New("all destinations suppressed by egress policy")

// errForwardNoSource refuses to forward a cached UPDATE whose source peer is no
// longer an established peer of this reactor. It is the forward rail's twin of
// errRelayNoSource (reactor_api_relay.go), which already made this call.
//
// Every fact that decides the egress transform comes from the SOURCE peer, and a
// missing source leaves each of them at a zero that downstream reads as a
// legitimate answer rather than as "unknown" (ai/rules/evidence.md):
//
//   - isIBGP=false disables BOTH halves of RFC 4456 Section 8 at once: the
//     non-client-to-non-client suppression that stops the route being reflected at
//     all, AND the ORIGINATOR_ID / CLUSTER_LIST injection. A route reflector that
//     forwards without those two attributes has removed the loop prevention RFC
//     4456 exists to provide, and a reflector-to-reflector loop is persistent, not
//     transient.
//   - remoteRouterID=0 would put 0.0.0.0 in ORIGINATOR_ID even where the injection
//     did run -- never a valid BGP Identifier, so no reflector downstream can
//     recognize its own id in it. Peer.clearEncodingContexts zeroes this field on
//     teardown (peer.go), which is why "present in r.peers" is not enough and the
//     guard requires an ESTABLISHED source.
//   - globalLocalAS=0 skips RFC 7947 community-based route-server forwarding
//     entirely, so control communities stop being honored.
//   - a zero source PeerFilterInfo hands every egress filter an empty address and
//     AS, so source-matching export policy silently stops matching.
//
// The window is live, not theoretical: peers leave r.peers on dynamic teardown
// (reactor_dynamic.go removeDynamicPeer), on API removal and on config reload
// (reactor_peers.go doRemovePeer), while the UPDATEs they sent stay in the
// recent-update cache for a plugin to forward. Sending such a route under the
// WRONG transform is strictly worse than not sending it.
//
// The refusal does not settle the UPDATE (withdrawAfterSourceEnd). Its withdrawals
// still reach the clients. Graceful Restart can retain the version of a route that
// the UPDATE announces, so a client without ADD-PATH that holds an earlier one gets
// an election: it sends the retained version with the facts of the session that
// received it, or another route, or the withdrawal.
var errForwardNoSource = routeSourceEnded("forward: source peer is not an established peer, refusing to forward")

// AnnounceEOR sends an End-of-RIB marker for the given address family each
// time it is asked: an operator or a script that asks for the marker gets it,
// as ExaBGP's announce_eor sends one per request
// (src/exabgp/reactor/api/command/announce.py). A request made while the
// peer's initial sync still runs is never dropped: the marker waits in the
// peer's forward queue and is written after the operations queued for that
// peer, as ExaBGP holds a requested marker until no route is pending. On a
// `manual-eor` peer it is the only marker the peer receives.
//
// sender is who asked for the marker: an attached process, or the operator.
// It is gated on `send [ update ]`: RFC 4724 Section 2 defines the
// End-of-RIB marker as an UPDATE message, and it closes the announce a process
// just made, so the permission that let it announce is the permission that lets
// it say the announce is complete.
func (a *reactorAPIAdapter) AnnounceEOR(sel *selector.Selector, afi uint16, safi uint8, sender plugin.Sender) error {
	return a.announceEOR(sel, family.Family{AFI: family.AFI(afi), SAFI: family.SAFI(safi)}, sender, false, nil)
}

var _ bgptypes.EORReportReactor = (*reactorAPIAdapter)(nil)

// AnnounceEORReport is AnnounceEOR that states in report what became of the
// marker at each matched peer, and answers an error only when no peer was asked.
func (a *reactorAPIAdapter) AnnounceEORReport(sel *selector.Selector, afi uint16, safi uint8, sender plugin.Sender, report *bgptypes.PeerReport) error {
	return a.announceEOR(sel, family.Family{AFI: family.AFI(afi), SAFI: family.SAFI(safi)}, sender, false, report)
}

// AnnounceReplayEOR sends the End-of-RIB that closes a plugin's replay (the
// route server's and the route reflector's). It is an automatic marker, so it
// stands down, answered as handled with nothing written, on a `manual-eor`
// peer, while the session's initial sync still owes its own marker or the peer
// still queues route operations, and once the family's marker is claimed for
// the session (claimInitialSyncEOR). An automatic request bound to a current
// destination also stands down when that session did not negotiate the family.
func (a *reactorAPIAdapter) AnnounceReplayEOR(sel *selector.Selector, afi uint16, safi uint8, sender plugin.Sender) error {
	return a.announceEOR(sel, family.Family{AFI: family.AFI(afi), SAFI: family.SAFI(safi)}, sender, true, nil)
}

// noteEORNotEstablished states in row that the session is down. The initial
// sync of the next session sends the marker of fam, after the routes that wait
// for it, except to a `manual-eor` peer, where nothing sends it.
func noteEORNotEstablished(row *bgptypes.PeerCommitResult, peer *Peer, fam family.Family) {
	if peer.settings.ManualEOR {
		row.LoseEOR(fam, bgptypes.CommitReasonNotEstablished)
		return
	}
	row.Because(bgptypes.CommitReasonNotEstablished)
}

// announceEOR is AnnounceEOR and AnnounceReplayEOR. once selects the replay
// form, which sends the family's one automatic marker for the session or
// nothing. Inlined peer iteration (not sendToMatchingPeers) to count, per peer,
// a marker queued or written, or a replay's marker stood down. A report that is
// not nil takes each peer's outcome in place of the error.
func (a *reactorAPIAdapter) announceEOR(sel *selector.Selector, fam family.Family, sender plugin.Sender, once bool, report *bgptypes.PeerReport) error {
	return a.announceEORInInstance("", sel, fam, sender, once, report)
}

func (a *reactorAPIAdapter) announceEORInInstance(instance string, sel *selector.Selector, fam family.Family, sender plugin.Sender, once bool, report *bgptypes.PeerReport) error {
	update := message.BuildEOR(fam)

	a.r.mu.RLock()
	defer a.r.mu.RUnlock()

	peers, err := a.getMatchingPeersSelInInstance(instance, sel, announceOrigin(sender))
	if err != nil {
		return err
	}
	if len(peers) == 0 {
		return eorNoPeerError(fam)
	}

	var errs []error
	sentCount := 0

	for _, peer := range peers {
		state := peer.State()
		row := report.Offer(peer.addrString, peer.Settings().Name, state.String(), 0)
		if state != PeerStateEstablished {
			noteEORNotEstablished(row, peer, fam)
			continue
		}
		target := announceTarget{peer: peer, session: peer.currentSession()}
		target.destinationOwner, target.destinationSession = sender.Destination()
		if err := destinationCurrent(peer, target.session, sender); err != nil {
			errs = append(errs, err)
			row.LoseEOR(fam, bgptypes.CommitReasonEORRefused)
			continue
		}
		// RFC 4760 Section 8: "A BGP speaker that uses Multiprotocol Extensions
		// SHOULD use the Capability Advertisement procedures [BGP-CAP] to
		// determine whether the speaker could use Multiprotocol Extensions with
		// a particular peer." The peer's OPEN can offer families outside the
		// negotiated set. Its bound automatic replay owes no marker for them.
		if nc := peer.negotiated.Load(); nc == nil || !nc.Has(fam) {
			if once && target.destinationOwner != 0 {
				negotiated := target.session.Negotiated()
				if negotiated != nil && !negotiated.SupportsFamily(fam) {
					sentCount++
				}
			}
			if nc == nil {
				// The session ended after its state was read.
				noteEORNotEstablished(row, peer, fam)
				continue
			}
			row.Because(bgptypes.CommitReasonFamilyNotNegotiated)
			continue
		}
		// The replay form stands down, answered as handled and with nothing
		// written, in three cases. A replay's marker is an AUTOMATIC one: Ze
		// sends it because a plugin finished replaying, not because anyone
		// asked. Counted as handled, so a route-server replay does not see a
		// spurious "no peers" error; never metered, because the package's EoR
		// counters (peer_stats.go incrEORSent) count markers that reached the
		// socket.
		//
		// 1. `behavior { manual-eor true }`: the operator withholds every
		// automatic marker from this peer, the sync's and a replay's alike,
		// because something else decides when its table is complete.
		if once && peer.settings.ManualEOR {
			logEORWithheldByManualEOR(peer, fam)
			sentCount++
			continue
		}
		// 2. The peer still queues route operations, or its session still owes
		// the initial sync's own marker. On a peer without manual-eor that
		// marker is the family's one automatic marker, and the sync writes it
		// after Ze's own table (sendInitialRoutes).
		//
		// An explicit request (once false) is never stood down: the caller asked
		// for the marker, so it is written, after the peer's queued operations.
		// It joins the forward queue below, where the worker holds it while the
		// session's queueing gate is closed (Peer.forwardOrderHold) and writes it
		// after everything queued ahead of it. A reactor without a forward pool
		// (test reactors only: Reactor.New always builds one) has no queue to
		// hold it in, so there it stands down too rather than overtake the
		// queued operations.
		if peer.shouldQueue() || peer.initialSyncMarkerOwed() {
			if once {
				logEORSuppressed(peer, fam, once)
				sentCount++
				continue
			}
			if a.r.fwdPool == nil {
				logEORSuppressed(peer, fam, once)
				row.Because(bgptypes.CommitReasonInitialSync)
				sentCount++
				continue
			}
		}
		// 3. The family is already claimed. The claim is Ze's own rule, not an
		// RFC sentence: one AUTOMATIC End-of-RIB per family per session, shared
		// by the initial sync and a replay, so a replay that finishes after the
		// sync, or after another replay, does not repeat the marker. Claiming
		// here is also the recovery path: an initial-sync send that failed
		// released the claim, so this producer legitimately takes it.
		//
		// An explicit request still claims the family when it is unclaimed, so
		// the automatic marker that would follow stands down: the sync's own
		// skips a claimed family, and so does a replay. claimed records whether
		// this call took the claim, so a failed send hands back only a claim it
		// owns.
		claimed, claimErr := target.claimEndOfRIB(fam)
		if claimErr != nil {
			errs = append(errs, claimErr)
			row.LoseEOR(fam, bgptypes.CommitReasonEORRefused)
			continue
		}
		if once && !claimed {
			sentCount++
			continue
		}
		// RFC 4724 Section 2: the marker indicates "the completion of the
		// initial routing update", so it joins the peer's forward queue behind
		// the items still owed there (queueEndOfRIB) and is written after
		// them. When an explicit request (once == false) comes from a producer
		// that holds an active retained origin for (peer, fam), initialUpdate is
		// false so the marker waits behind the peer's replay fence until the
		// selected-output owner flushes those retained origins and lowers the
		// fence. The worker meters it once it reaches the socket. A reactor
		// without a forward pool queues nothing, so nothing is owed ahead and
		// the marker is written at once.
		if a.r.fwdPool != nil {
			initialUpdate := once || !a.r.originReceipts.hasCurrentForProducerPeerFamily(sender, peer, fam)
			if !a.queueEndOfRIB(target, fam, update, claimed, initialUpdate) {
				if claimed {
					target.releaseEndOfRIBClaim(fam)
				}
				errs = append(errs, errForwardPoolStopped)
				row.LoseEOR(fam, bgptypes.CommitReasonEORRefused)
				continue
			}
			row.TookEOR()
			sentCount++
			continue
		}
		var sendErr error
		markerSession := target.session
		if target.destinationOwner == 0 {
			markerSession = peer.currentSession()
			if markerSession == nil {
				sendErr = ErrNotConnected
			} else {
				sendErr = markerSession.SendUpdate(update)
			}
		} else {
			owner := fwdItem{peer: peer, session: target.session,
				destinationOwner: target.destinationOwner, destinationSession: target.destinationSession,
				endOfRIB: &fwdEndOfRIB{session: target.session, family: fam, ownsClaim: claimed}}
			sendErr = target.session.sendUpdateOwnedWithSplit(context.Background(), update, message.MaxMsgLen, false, bgptypes.ReplayNone, &owner, (*Session).writeUpdate)
		}
		if err := sendErr; err != nil {
			// Release, or the family stays marked and the peer never gets it.
			if claimed {
				target.releaseEndOfRIBClaim(fam)
			}
			errs = append(errs, err)
			row.LoseEOR(fam, bgptypes.CommitReasonEORRefused)
		} else {
			peer.noteMarkerReadiness(markerSession)
			peer.incrEORSent()
			row.TookEOR()
			sentCount++
		}
	}

	if report != nil {
		return nil // The rows state each outcome, a failure included.
	}
	if sentCount == 0 && len(errs) == 0 {
		return eorNoPeerError(fam)
	}

	return errors.Join(errs...)
}

// eorNoPeerError answers an End-of-RIB request that reached no peer: none of
// the selected peers is established with the family negotiated.
func eorNoPeerError(fam family.Family) error {
	var tb textbuf.Buffer
	tb.Str("no End-of-RIB sent for ").Str(fam.String()).
		Str(": no selected peer is established with that family negotiated; ").
		Str("check the session and its families with show bgp")
	return errors.New(tb.String())
}

// logEORSuppressed records an End-of-RIB that announceEOR did not write
// because the peer still queues route operations or its session still owes
// the initial sync's own marker, and says which of the three conditions held:
// the queueing gate still closed, the sync's marker still owed after the gate
// opened, or operations still queued with the gate open.
//
// Two callers reach it, and the message names which. A replay's marker (once)
// stands down here in production, and nothing is wrong: on a peer without
// manual-eor (announceEOR stands a replay down on a manual-eor peer before it
// gets here) the initial sync writes the family's automatic marker after Ze's
// own table. An explicit request reaches it only on a reactor without a forward
// pool, which only a test builds (Reactor.New always builds one), where the
// marker has no queue to wait in.
//
// The peer is Established and negotiated the family: announceEOR skips every
// other peer before it asks. Info, not Warn: neither caller reports a fault an
// operator can act on (ai/rules/user-facing-errors.md). Cold path: once per
// End-of-RIB command per peer, never per UPDATE.
func logEORSuppressed(peer *Peer, fam family.Family, replay bool) {
	reason, syncWritesIt := eorSuppressionReason(peer)
	form := "requested"
	effect := "this reactor has no forward queue to hold the marker behind the queued operations; ask for it again once the initial sync has ended"
	if replay {
		form = "replay"
		effect = "no end-of-rib is written while route operations are still queued for this peer"
		if syncWritesIt {
			effect = "the initial sync writes this family's end-of-rib after its own table"
		}
	}
	routesLogger().Info("end-of-rib not written: route operations are still queued for this peer, or its initial sync still owes its own end-of-rib",
		"peer", peer.Settings().Address, "family", fam,
		"form", form, "reason", reason, "effect", effect)
}

// eorSuppressionReason names which of the three conditions logEORSuppressed
// reports held, and whether the session's initial sync is still to write its
// own marker: true while its queueing gate is closed or its marker is owed,
// false when operations are still queued with the gate open, which only a sync
// that ended without draining leaves.
func eorSuppressionReason(peer *Peer) (string, bool) {
	if peer.initialSyncInProgress() {
		return "initial-sync-in-progress", true
	}
	if peer.initialSyncMarkerOwed() {
		return "initial-sync-marker-owed", true
	}
	return "operations-queued-after-initial-sync", false
}

// logEORWithheldByManualEOR records a replay's End-of-RIB that announceEOR
// answered as handled and did not write because the peer has `behavior {
// manual-eor true }`. Info: the operator configured it, so nothing is wrong.
func logEORWithheldByManualEOR(peer *Peer, fam family.Family) {
	routesLogger().Info("end-of-rib of a replay not written: behavior manual-eor is set for this peer",
		"peer", peer.Settings().Address, "family", fam,
		"form", "replay", "reason", "manual-eor",
		"effect", "this peer receives only the end-of-rib a process or the operator asks for")
}

// SendRefresh sends a normal ROUTE-REFRESH message to matching peers.
// RFC 2918 Section 4: "A BGP speaker may send a ROUTE-REFRESH message to its peer only if it
// has received the Route Refresh Capability from its peer.".
func (a *reactorAPIAdapter) SendRefresh(sel *selector.Selector, afi uint16, safi uint8, sender plugin.Sender) error {
	return a.sendRouteRefresh(sel, afi, safi, message.RouteRefreshNormal, sender)
}

// SendBoRR sends a Beginning of Route Refresh marker to matching peers.
// RFC 7313 Section 4: "Before the speaker starts a route refresh...
// the speaker MUST send a BoRR message.".
func (a *reactorAPIAdapter) SendBoRR(sel *selector.Selector, afi uint16, safi uint8, sender plugin.Sender) error {
	return a.sendRouteRefresh(sel, afi, safi, message.RouteRefreshBoRR, sender)
}

// SendEoRR sends an End of Route Refresh marker to matching peers.
// RFC 7313 Section 4: "After the speaker completes the re-advertisement
// of the entire Adj-RIB-Out to the peer, it MUST send an EoRR message.".
func (a *reactorAPIAdapter) SendEoRR(sel *selector.Selector, afi uint16, safi uint8, sender plugin.Sender) error {
	return a.sendRouteRefresh(sel, afi, safi, message.RouteRefreshEoRR, sender)
}

// sendRouteRefresh sends a ROUTE-REFRESH message with the specified subtype.
// RFC 2918 Section 4: "A BGP speaker that is willing to receive the ROUTE-REFRESH message
// from its peer should advertise the Route Refresh Capability to the
// peer using BGP Capabilities advertisement [BGP-CAP]."
// RFC 2918 Section 4: "A BGP speaker may send a ROUTE-REFRESH message to its peer only if it
// has received the Route Refresh Capability from its peer."
//
// RFC 7313 Section 3.2 - Message Subtype values:
//   - 0: Normal Route Refresh (RFC 2918)
//   - 1: Beginning of Route Refresh (BoRR)
//   - 2: End of Route Refresh (EoRR)
//
// RFC 7313 Section 4: "The following procedures are applicable only if a BGP
// speaker has received the "Enhanced Route Refresh Capability" from a peer."
// BoRR and EoRR belong to those procedures, so a peer that did not send that
// capability is sent subtype 0 only.
//
// sender is who asked for the message: an attached process, or the operator.
// It is gated on `send [ refresh ]` and not on `send [ update ]`: a
// ROUTE-REFRESH asks the peer to re-advertise and carries no NLRI of ze's own,
// so a program that may ask for a refresh is not thereby allowed to originate
// routes. That is the whole point of the two send types being separate words.
func (a *reactorAPIAdapter) sendRouteRefresh(sel *selector.Selector, afi uint16, safi uint8, subtype message.RouteRefreshSubtype, sender plugin.Sender) error {
	return a.sendRouteRefreshInInstance("", sel, afi, safi, subtype, sender)
}

func (a *reactorAPIAdapter) sendRouteRefreshInInstance(instance string, sel *selector.Selector, afi uint16, safi uint8, subtype message.RouteRefreshSubtype, sender plugin.Sender) error {
	owner, _ := sender.Destination()
	if owner != 0 {
		return errors.New("bound route refresh requires its request context; use the original destination command")
	}
	return a.sendRouteRefreshContextInInstance(context.Background(), instance, sel, afi, safi, subtype, sender)
}

// SendRefreshBound sends a normal ROUTE-REFRESH message bound to the exact
// captured destination peer owner and session carried on sender. Operator
// requests carry no plugin process incarnation; plugin process requests must
// carry their authenticated OriginProducerFromContext and stay bound to its
// process context cancellation.
func (a *reactorAPIAdapter) SendRefreshBound(ctx context.Context, sel *selector.Selector, afi uint16, safi uint8, sender plugin.Sender) error {
	return a.SendRefreshBoundInInstance(ctx, "", sel, afi, safi, sender)
}

// SendRefreshBoundInInstance is SendRefreshBound scoped strictly to
// networkInstance.
func (a *reactorAPIAdapter) SendRefreshBoundInInstance(ctx context.Context, networkInstance string, sel *selector.Selector, afi uint16, safi uint8, sender plugin.Sender) error {
	inst := canonicalInstance(networkInstance)
	owner, session := sender.Destination()
	if owner == 0 {
		return errAdjOutSession
	}
	if session == 0 {
		return errAdjOutSession
	}
	if sender.IsOperator() {
		return a.sendRouteRefreshContextInInstance(ctx, inst, sel, afi, safi, message.RouteRefreshNormal, sender)
	}
	lifetime, err := plugin.OriginProducerFromContext(ctx)
	if err != nil {
		return err
	}
	if !lifetime.Sender().SameIssuer(sender) {
		return errAdjOutProvenance
	}
	if err := lifetime.Current(); err != nil {
		return err
	}
	process, ok := lifetime.ProcessContext()
	if !ok {
		return errAdjOutProvenance
	}
	work, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(process, cancel)
	defer func() { stop(); cancel() }()
	ctx = work
	return a.sendRouteRefreshContextInInstance(ctx, inst, sel, afi, safi, message.RouteRefreshNormal, sender)
}

// sendRouteRefreshContextInInstance is the shared body of every operator and
// process refresh: normal, BoRR, EoRR, bound and unbound. A peer that is not
// Established, or that lacks the capability the subtype needs, is skipped in
// silence. A peer whose session does not carry the family is skipped too: with
// another peer to write to the skip is logged and the command succeeds, and
// with none the command answers refreshFamilyRefused, because it sent nothing.
func (a *reactorAPIAdapter) sendRouteRefreshContextInInstance(ctx context.Context, instance string, sel *selector.Selector, afi uint16, safi uint8, subtype message.RouteRefreshSubtype, sender plugin.Sender) error {
	requiresEnhancedRR := subtype == message.RouteRefreshBoRR || subtype == message.RouteRefreshEoRR
	fam := family.Family{AFI: family.AFI(afi), SAFI: family.SAFI(safi)}

	rr := &message.RouteRefresh{
		AFI:     message.AFI(afi),
		SAFI:    message.SAFI(safi),
		Subtype: subtype,
	}

	data := message.PackTo(rr, nil)

	targets, err := a.chooseRefreshTargetsInInstance(instance, sel, sender)
	if err != nil {
		return err
	}

	var errs []error
	var withoutFamily []*Peer
	addressed := false // At least one peer passed every test, whatever its write answered.
	for _, target := range targets {
		if target.state != PeerStateEstablished {
			continue
		}

		peer, session, neg := target.peer, target.session, target.negotiated

		// RFC 2918 Section 4: normal route-refresh requires Route Refresh capability
		if !requiresEnhancedRR {
			if neg == nil || !neg.RouteRefresh {
				continue
			}
		}

		// RFC 7313: BoRR/EoRR require Enhanced Route Refresh capability
		if requiresEnhancedRR {
			if neg == nil || !neg.EnhancedRouteRefresh {
				continue
			}
		}

		// RFC 2918 Section 4: "The <AFI, SAFI> carried in such a message should be one of the
		// <AFI, SAFI> that the peer has advertised to the speaker at the session establishment
		// time via capability advertisement." The negotiated set also leaves out a
		// family only the peer advertised, whose routes ze could not take.
		if !neg.Has(fam) {
			withoutFamily = append(withoutFamily, peer)
			continue
		}
		addressed = true

		owner, _ := sender.Destination()
		if owner != 0 {
			if session == nil {
				errs = append(errs, errAdjOutSession)
				continue
			}
			err := session.sendUpdateCounted(ctx, &message.Update{}, nil, bgptypes.ReplayNone, nil, func(current *Session, _ *message.Update) error {
				if err := destinationCurrent(peer, current, sender); err != nil {
					return err
				}
				// RFC 7313 Section 4: do not send BoRR before EoR when GR is supported.
				if subtype == message.RouteRefreshBoRR {
					if err := current.checkBoRRAllowedHeld(fam); err != nil {
						return err
					}
				}
				return current.writeMessageHeld(rr)
			})
			if err == nil {
				err = destinationCurrent(peer, session, sender)
			}
			if err != nil {
				errs = append(errs, err)
			} else {
				peer.incrRefreshSent()
			}
			continue
		}
		if session == nil {
			errs = append(errs, ErrNotConnected)
			continue
		}
		// RFC 7313 Section 4: a BoRR or EoRR takes its place among the routes of
		// the refresh it brackets (sendRefreshMarker), and is counted when sent.
		if requiresEnhancedRR {
			if subtype == message.RouteRefreshBoRR {
				// RFC 7313 Section 4: speaker supporting GR MUST NOT send BoRR
				// for <AFI, SAFI> before sending EoR for <AFI, SAFI>.
				if err := session.checkBoRRAllowed(fam); err != nil {
					errs = append(errs, err)
					continue
				}
			}
			if err := peer.sendRefreshMarker(data, session); err != nil {
				errs = append(errs, err)
			}
			continue
		}
		if err := session.sendRouteRefresh(data); err != nil {
			errs = append(errs, err)
		} else {
			peer.incrRefreshSent()
		}
	}

	if !addressed && len(withoutFamily) != 0 {
		return refreshFamilyRefused(fam, withoutFamily)
	}
	for _, peer := range withoutFamily {
		routesLogger().Info("route refresh not sent to this peer: its session does not carry the address family",
			"peer", peer.addrString, "family", fam)
	}
	return errors.Join(errs...)
}

// ForwardUpdate forwards a cached UPDATE to peers matching the selector.
// Looks up the update by ID from the cache and sends to matching peers.
//
// sender is the AUTHORITY the forward runs under, and it is gated on
// `send [ update ]`: a full UPDATE lands on the destination's wire, which is
// exactly what that permission is the word for. Before this gate any connected
// process could call ze-bgp:cache-forward with an id it learned from peer A and
// relay that UPDATE into peer B, which never attached it.
//
// pluginName is a different contract and stays beside it: it names the cache
// consumer whose acks are tracked, is empty for a non-consumer, and is not an
// identity anything trusts (cacheConsumerNameFromCtx, plugins/cmd/cache).
// If pluginName is non-empty (cache consumer), records plugin ack after forwarding.
// Non-cache-consumer callers can still forward but don't participate in ack tracking.
// A refused forward still acks: refusing to forward is not refusing to own an
// entry the caller took delivery of, which is the rule ForwardUpdatesDirect
// states for its own refusals.
//
// Every per-destination change is recorded as INTENT into one edit set, and a
// destination that collected no intent is sent the bytes it was handed. So the
// question "what does this peer receive" is answered by which edits its facts
// record, never by its session type alone.
//
// RFC 4271 Section 9.1.2: the AS_PATH edit is recorded only for an EBGP
// destination. The local AS prepends, and a configured secondary AS prepends
// under it so the override ends up outermost (RFC 7705 Section 3.3). An RS
// client is the exception inside that exception: RFC 7947 Section 2.2.2 forbids
// modifying its AS_PATH, so nothing prepends and the edit transcodes the width
// only, which RFC 6793 Section 4.2.2 still requires when the two ends differ.
//
// An IBGP destination is NOT byte-transparent, and reading it that way is what
// this paragraph exists to prevent. It records no AS_PATH edit, and it still
// records the LOCAL_PREF and MED decisions (RFC 4271 Sections 5.1.5 and 5.1.4,
// applyFactsLocalPref and applyFactsMED), and a policy chain can replace its
// payload outright, at which point peerBaseWire is no longer the source and
// every question above is re-asked over the bytes this destination is sent.
//
// Zero-copy: the source bytes reach the wire only when mods.HasModifications()
// is false. Any recorded edit rebuilds into the destination's own buffer. The
// rebuild is skipped when an earlier destination in the SAME fan-out already
// produced these exact bytes, and the reuse is a copy into this destination's
// buffer rather than a shared one.
//
// RFC 8654 compliance: If the UPDATE exceeds a peer's max message size
// (4096 without Extended Message, 65535 with), it is split into multiple
// smaller UPDATEs that each fit within the limit.
func (a *reactorAPIAdapter) ForwardUpdate(sel *selector.Selector, updateID uint64, pluginName string, sender plugin.Sender) error {
	return a.ForwardUpdateInInstance("", sel, updateID, pluginName, sender)
}

// ForwardUpdateInInstance forwards a cached UPDATE strictly to peers matching
// sel within networkInstance.
func (a *reactorAPIAdapter) ForwardUpdateInInstance(networkInstance string, sel *selector.Selector, updateID uint64, pluginName string, sender plugin.Sender) error {
	inst := canonicalInstance(networkInstance)
	origin := announceOrigin(sender)
	update, ok := a.r.recentUpdates.getRetained(updateID)
	if !ok {
		if origin.sender.IsSet() && requireBoundForwardContext(sender, nil) == nil {
			a.recordUnavailableForwardInInstance(inst, sel, origin, nil, nil, forwardCacheExpired)
		}
		return ErrUpdateExpired
	}
	defer a.r.recentUpdates.Release(updateID)
	if pluginName != "" {
		defer func() {
			if ackErr := a.r.recentUpdates.Ack(updateID, pluginName); ackErr != nil {
				reportCacheAckFailure(pluginName, updateID, ackErr)
				cacheLogger().Warn("cache ack after forward failed", "code", codeDoctorBGPCachePressure, "fix", fixCachePressure,
					"id", updateID, "plugin", pluginName, "err", ackErr)
			}
		}()
	}

	// Refused whole, before any peer is resolved: a command nobody claimed has no
	// attach block to consult, and no peer is at fault. It sits after the ack
	// defer above so the entry is still owned, and before the filter so a
	// refusal is reported once as what it is rather than once per peer.
	if !origin.sender.IsSet() {
		sendNoSenderDenied(selectorTarget(sel), origin)
		return fmt.Errorf("%w: selector %s, send type %s", errSendNoSender, sel, origin.sendType)
	}

	if err := requireBoundForwardContext(sender, nil); err != nil {
		return err
	}
	srcInfo, sourceErr := originalCachedSource(update)
	if sourceErr != nil {
		a.r.mu.RLock()
		var clients []*Peer
		for _, peer := range a.r.peerMapLocked(inst) {
			if peer == update.receivedPeer {
				continue
			}
			if sel.Matches(peer.Settings().Address) {
				clients = append(clients, peer)
			}
		}
		clients, refused := filterForwardPermittedPeers(clients, origin, permissionRoutes{wire: update.WireUpdate})
		a.r.mu.RUnlock()
		if len(clients) == 0 && refused > 0 {
			return sendNotPermitted("selector "+sel.String(), origin)
		}
		complete, err := withdrawAfterSourceEnd(update, clients)
		if complete {
			if len(clients) == 0 {
				return fmt.Errorf("no peers match selector %s", sel)
			}
			return err
		}
		a.recordUnavailableForwardInInstance(inst, sel, origin, update.receivedPeer, update.WireUpdate, forwardSourceMissing)
		return errors.Join(sourceErr, err)
	}
	// Resolve destinations only after immutable original source validation. A
	// configured sibling sharing the address remains a different destination.
	a.r.mu.RLock()
	var peersBuf [16]*Peer
	matchingPeers := peersBuf[:0]
	for _, peer := range a.r.peerMapLocked(inst) {
		if peer == srcInfo.peer {
			continue
		}
		if sel.Matches(peer.Settings().Address) {
			matchingPeers = append(matchingPeers, peer)
		}
	}
	// The permission is resolved under the same lock the match ran under, and
	// before the source is judged: a destination this process may not reach is
	// not a destination, whatever the source turns out to be.
	permittedPeers, refused := filterForwardPermittedPeers(matchingPeers, origin, permissionRoutes{wire: update.WireUpdate})
	a.r.mu.RUnlock()

	if len(permittedPeers) == 0 && refused > 0 {
		return sendNotPermitted("selector "+sel.String(), origin)
	}

	// Fail CLOSED before considering destinations: without the source peer we
	// cannot reproduce the egress transform a live forward would have applied, and
	// the zero value would silently look like "IBGP=no, no reflection needed".
	// See errForwardNoSource.
	if !srcInfo.resolved {
		for _, peer := range permittedPeers {
			peer.recordForwardRefusal(forwardSourceMissing, update.WireUpdate)
		}
		fwdLogger().Warn("forward refused: source peer is not an established peer",
			"code", codeDoctorBGPSessionDropped,
			"id", updateID, "source", update.SourcePeerIP, "plugin", pluginName)
		return errForwardNoSource
	}

	if len(permittedPeers) == 0 {
		return fmt.Errorf("no peers match selector %s", sel)
	}

	srcInfo.sender = sender
	if err := a.forwardUpdateCore(update, updateID, permittedPeers, srcInfo); err != nil {
		return withdrawAfterFailedForward(err, update, permittedPeers)
	}
	return nil
}

// A cached-source admission failure precedes normal destination selection.
// Count only a destination the command addressed and was authorized to reach.
func (a *reactorAPIAdapter) recordUnavailableForward(sel *selector.Selector, origin sendOrigin, source *Peer, update *wireu.WireUpdate, reason refusalReason) {
	a.recordUnavailableForwardInInstance("", sel, origin, source, update, reason)
}

func (a *reactorAPIAdapter) recordUnavailableForwardInInstance(instance string, sel *selector.Selector, origin sendOrigin, source *Peer, update *wireu.WireUpdate, reason refusalReason) {
	count := refusedWireUnits(update)
	a.r.mu.RLock()
	defer a.r.mu.RUnlock()
	for _, peer := range a.r.peerMapLocked(instance) {
		if peer == source {
			continue
		}
		if !sel.Matches(peer.Settings().Address) {
			continue
		}
		if ok, _ := peer.mayForwardOrRelay(origin); ok {
			peer.recordRefusal(reason, count, refusalDetail{})
		}
	}
}

// forwardSourceInfo holds source-peer facts resolved once per ForwardUpdate call
// (or once per distinct source in a ForwardUpdatesDirect batch). These fields
// drive RFC 4456 route reflection, RFC 7947 community-based RS forwarding,
// and egress filter chain source matching.
//
// resolved is what makes the rest of the struct trustworthy, and every producer
// MUST set it. Without it the zero value is indistinguishable from a legitimately
// resolved EBGP non-RS source with no filters, and forwardUpdateCore would then
// quietly skip the RFC 4456 reflection rules and the RFC 7947 policy for a source
// it never actually found. See errForwardNoSource.
type forwardSourceInfo struct {
	bound *boundForwardStage // Non-nil only for captured synchronous legacy replay.
	// trackDelivery is set before a partitioned fan-out, so a later fatal
	// section can exclude that captured connection's earlier dispatches.
	trackDelivery  bool
	isIBGP         bool
	isRRClient     bool
	remoteRouterID uint32
	globalLocalAS  uint32
	filterInfo     filterapi.PeerFilterInfo
	resolved       bool
	peer           *Peer
	sender         plugin.Sender
	recovery       *recoveryAdmission
	selected       *selectedForwardStage
	// retainedElection is true when an election chose the route of an ended
	// session that the electing process retains. It lets forwardOriginalCurrent
	// stage the route and gives no right to write it. Only queueRecovery sets
	// it, beside recovery.
	retainedElection bool
	// initialUpdate is true when the forward carries part of the destination's
	// initial routing update, a peer-up replay, so it passes the destination's
	// replay fence (Peer.forwardOrderHold). Only the relay rail sets it, from
	// rpc.StoredRoute.InitialUpdate.
	initialUpdate bool
	// relay names the stored-route relay this forward is, zero for a received
	// UPDATE. Only the relay rail sets it (relayRoutesToPeers).
	relay fwdRelayKind
	// flowSpecRedirectRefused is true when the forward carries only FlowSpec
	// rules whose redirect-to-IP action the RIB refused under
	// draft-simpson-idr-flowspec-redirect-02 Section 3, so every destination
	// receives them without the action. Only forwardUpdateValidated sets it,
	// for the copy forwardValidationWire split those rules into.
	flowSpecRedirectRefused bool
	// heldReceipt is the sent receipt of the advertisement a refresh restates
	// (replayForwardInput), zero for every other forward. Each item of such a
	// forward is fenced on it (fenceHeld), so the write replaces or removes
	// only the advertisement the destination still holds under that receipt.
	heldReceipt uint64
	// replayPlan, when non-nil, captures the post-policy effective bytes for a
	// transactional replay-action offer/renew without touching TCP, adjOut, or SENT.
	replayPlan *replayForwardPlan
	// refresh is the allowance of the refresh offer this forward carries out, nil
	// for every other forward (filterAllowance).
	refresh *filterAllowance
}

// fenceHeld binds item to the held advertisement a refresh restates. The
// Adj-RIB-Out then admits the write only where the destination's entry still
// carries that receipt (adjOutExpected): a route replaced, withdrawn or
// re-elected since the refresh was captured is left as it is. A forward that
// restates nothing leaves item a forwarded write.
func (srcInfo *forwardSourceInfo) fenceHeld(item *fwdItem) {
	// refuse-by-default: guards forwardUpdateSection -- zero is every forward but a refresh, which keeps its forwarded authority
	if srcInfo.heldReceipt == 0 {
		return
	}
	item.authority = adjOutExpected
	item.expectedMessage = srcInfo.heldReceipt
}

// writerFindsPath reports whether the destination's writer finds the Path
// Identifier it sent from its own record, so a withdrawal needs none from the
// source's origin facts. It does so for a forwarded write alone
// (adjOutWrite.allow, bindSourcePath). A refresh, a replay, a recovery and a
// selected write name the destination's slot by the identifier the body carries.
func (srcInfo *forwardSourceInfo) writerFindsPath() bool {
	if srcInfo.heldReceipt != 0 {
		return false
	}
	if srcInfo.replayPlan != nil {
		return false
	}
	return srcInfo.recovery == nil && srcInfo.selected == nil
}

// forwardUpdateSection dispatches one received-next-hop section through every
// existing egress policy. The caller MUST serialize dispatch for the source and
// keep update's cache entry alive until every worker releases it.
func (a *reactorAPIAdapter) forwardUpdateSection(update *ReceivedUpdate, updateID uint64, matchingPeers []*Peer, srcInfo forwardSourceInfo, sourceWire *wireu.WireUpdate, fatal map[*Session]error) forwardResult {
	result := forwardResult{fatal: fatal, trackDelivery: srcInfo.trackDelivery}
	// Unreachable from any production caller -- ForwardUpdate, ForwardUpdatesDirect
	// and RelayStoredRoute each refuse an unresolved source before getting here.
	// Kept so the zero value can never become a valid-looking answer at the one
	// place that acts on it: this function reads srcInfo six times below, and every
	// one of those reads treats "false"/"0" as a decision rather than as a miss.
	if !srcInfo.resolved {
		reportEngineDefect("source session facts",
			"Ze refused a forwarded route because the validated source session facts were missing.")
		fwdLogger().Error("BUG: forward refused: unresolved source facts reached forwardUpdateCore",
			"code", diagnostic.CodeDoctorInternalDefect,
			"id", updateID, "source", update.SourcePeerIP, "destinations", len(matchingPeers))
		result.err = errForwardNoSource
		return result
	}

	// RFC 4271 Section 9.1.2 (prepend the local AS to an EBGP peer) and RFC 6793
	// Section 4.2.2 (ASN4 transcoding, AS_TRANS) are recorded as INTENT on the
	// per-destination accumulator in the loop below, not produced here as a whole
	// rewritten payload.
	//
	// The (localAS, secondaryAS, dstASN4) wire cache that used to live here, and
	// the two atomic per-update EBGP wire slots it fell back on, existed only to
	// amortize a full payload copy across destinations. With the AS-path family
	// folded into the edit set there is no intermediate payload to share, so both
	// caches and the read-buffer adoption they required are gone.
	// The source's ASN width, resolved once for the whole fan-out: it is the
	// SrcASN4 half of every destination's AS-path intent.
	srcCtx := bgpctx.Registry.Get(sourceWire.SourceCtxID())
	srcASN4 := srcCtx != nil && srcCtx.ASN4()
	// The export input every destination's chain reads below, named before
	// any chain runs or an item leaves for the worker (forwardPrePolicy).
	prePolicy := newForwardPrePolicy(update, srcASN4)

	var parseCache fwdParseCache
	var dispatchedCount int
	ordinaryDestinations := len(matchingPeers)
	// Destinations skipped by a policy decision rather than by a failure. Only
	// when EVERY matching peer was skipped this way is "nothing dispatched" a
	// correct outcome rather than a drop -- see errAllDestinationsSuppressed.
	var suppressedCount int

	// Pooled per-UPDATE scratch holds the staging array, accumulator, AS_PATH
	// edit resolver, ORIGINATOR_ID bytes, prepend buffer, FlowSpec redirect,
	// and parsed community policy so none of them heap-escape per UPDATE.
	scratch := getFwdSectionScratch()
	defer putFwdSectionScratch(scratch)
	pending := scratch.pendingBuf[:0]

	type fwdBodyCacheEntry struct {
		rawBodies    [][]byte
		updates      []*message.Update
		supersedeKey uint64
	}
	groupsEnabled := a.r.updateGroups != nil && a.r.updateGroups.Enabled()
	var fwdBodyCache map[fwdBodyCacheKey]*fwdBodyCacheEntry
	if groupsEnabled {
		fwdBodyCache = make(map[fwdBodyCacheKey]*fwdBodyCacheEntry)
	}

	// The edit-set dedup rides the SAME gate the body cache already had, so the
	// feature inherits an existing off switch instead of adding one, and a
	// deployment with update groups disabled behaves exactly as it did before.
	// A fan-out of one has nothing to share, so it never pays for a digest.
	var dedup *fwdDedupTable
	if groupsEnabled && !a.r.forwardDedupOff && len(matchingPeers) > 1 {
		dedup = getFwdDedupTable()
		defer putFwdDedupTable(dedup)
	}

	srcFilter := srcInfo.filterInfo
	srcAddr := update.SourcePeerIP

	// RFC 4456 Section 8: ORIGINATOR_ID bytes are per-UPDATE (same source for all peers).
	origBuf := &scratch.origBuf
	if srcInfo.isIBGP {
		origBuf[0] = byte(srcInfo.remoteRouterID >> 24)
		origBuf[1] = byte(srcInfo.remoteRouterID >> 16)
		origBuf[2] = byte(srcInfo.remoteRouterID >> 8)
		origBuf[3] = byte(srcInfo.remoteRouterID)
	}

	// RFC 7947: Parse community-based forwarding policy for RS-client peers.
	var communityPolicy *wireu.CommunityPolicy
	var communityStripBytes []byte
	var largeCommunityStripBytes []byte
	var communityParsed bool
	rsLocalAS := srcInfo.globalLocalAS

	// One accumulator for the whole fan-out, Reset at the top of each
	// destination instead of a fresh value per destination. Reset clears every
	// field a later destination can read and leaves the inline arena alone, so
	// the cost is independent of the arena size (filterapi.ModAccumulator.Reset).
	//
	// This is an ISOLATION BOUNDARY, not a micro-optimisation: the storage is
	// now shared across destinations, so anything that outlived one iteration
	// would send this peer the previous peer's attributes. Nothing may retain a
	// slice returned by Ops() past the Reset that follows it -- the obligation
	// is stated on Reset, and buildModifiedPayload honors it by copying every
	// op value into the destination's own output buffer before returning.
	mods := &scratch.mods

	// Hoisted for the same reason the accumulator is: the resolver holds every
	// generator it can record inline, so one value serves the whole fan-out
	// without allocating per destination. Same isolation contract, too -- nothing
	// may read a generator after the Reset that follows it.
	aspathEdit := &scratch.aspathEdit
	// Three slots: the RS-client prepend a route requests is one to three
	// copies of the route server's AS (wireu.CommunityPolicy.RSPrepend).
	prependBuf := &scratch.prependBuf

	// RFC 4271 Section 5.1.5 needs one bit per UPDATE, not one scan per
	// destination: whether the source carries LOCAL_PREF at all. A destination
	// whose policy chain returned a full wire override re-asks over THAT payload
	// below, because the override is the base its rebuild runs over.
	srcHasLocalPref := payloadHasLocalPref(sourceWire.Payload())

	// RFC 8669 Section 8 needs the same one bit per UPDATE: whether the source
	// carries a Prefix-SID attribute at all. Same re-ask below for a destination
	// whose base is not the source payload (applyFactsPrefixSID,
	// forward_prefix_sid.go).
	srcHasPrefixSID := payloadHasAttr(sourceWire.Payload(), attribute.AttrPrefixSID)

	// RFC 4271 Section 5.1.4 needs one read per UPDATE for the same reason:
	// which MULTI_EXIT_DISC the source sent, which is the only received value
	// there is. A destination whose policy chain returned a full wire override
	// re-asks over THAT payload below, because a metric the override carries and
	// the source did not is the operator originating one (applyFactsMED).
	srcMED := payloadMED(sourceWire.Payload())

	// RFC 4271 Section 5.1.3 needs one read per UPDATE for the same reason: the
	// NEXT_HOP the source sent, which is what every destination is offered unless
	// something rewrites it for that destination (egressNextHopIsPeerOwn,
	// forward_next_hop.go).
	srcNextHop := payloadNextHop(sourceWire.Payload())
	srcNextHop.mpRedirectRefused = srcNextHop.mpRedirect && srcInfo.flowSpecRedirectRefused
	srcAIGP := payloadAIGP(sourceWire.Payload())
	srcAIGPNextHop := srcNextHop
	metricRevision := aigpRevision()
	var srcAIGPLinkMetric uint64
	sourceMessageID := update.sourceMessageID()
	if len(srcAIGP) != 0 {
		srcAIGPLinkMetric = sourceAIGPLinkMetric(srcInfo.peer)
		srcAIGPNextHop = aigpNextHop(sourceWire.Payload())
	}

	// RFC 1997 needs one scan per UPDATE, not one per destination: which
	// well-known communities the RECEIVED route carries. Scanned over the SOURCE
	// payload, never over a policy chain's wire override -- an export policy that
	// strips NO_EXPORT does not license the leak, because the route arrived
	// carrying it (wireu.WellKnown).
	srcWellKnown := a.r.scanWellKnownEgress(sourceWire.Payload(), update.SourcePeerIP)

	// Policy-denied announcements become source-bound synthesized withdrawals.
	// The final writer sends one only where the destination was advertised the
	// route, and rejects withdrawal of another source's current route.
	// Original withdrawn siblings remain ordinary.
	var withdrawals fwdWithdrawal
	var sectionBase *wireu.WireUpdate
	var sectionWires []*wireu.WireUpdate
	// Counts the messages this section owes against those it dispatched, so a
	// refused announcement is told apart from a dropped one (forwardTally).
	var tally forwardTally
	// Set when the source ended under a forward whose writer cannot find the path
	// it sent, so nothing was staged for that destination (forwardOvertaken).
	sourceEnded := false
	for _, peer := range matchingPeers {
		session := peer.currentSession()
		if result.failed(session) {
			ordinaryDestinations--
			continue
		}
		nextHopRefusal, singleNextHopRefusal := withholdNone, withholdNone
		scopeGen := peer.scopeGeneration.Load()
		facts := peer.forwardFacts()
		if facts == nil {
			tally.owed++
			continue
		}

		// RFC 1997: a well-known community is an unconditional prohibition, so it
		// is asked BEFORE the egress step pass -- ahead of every operator policy,
		// which cannot grant what the RFC refuses.
		//
		// THE PROHIBITION COVERS THE ANNOUNCEMENT, NOT THE WITHDRAWAL. All three
		// clauses read "MUST NOT be advertised", and taking a route back is not
		// advertising it. So this destination is sent the withdrawal of every route
		// the UPDATE names, its own withdrawals included: refusing the whole
		// message would leave the peer holding a prefix ze can no longer withdraw
		// until the session resets, which is a worse outcome than the leak the
		// clause prevents.
		withhold := !a.r.wellKnownAllowsEgress(srcWellKnown, !facts.isEBGP)

		// RFC 7947: Community-based selective forwarding for RS-client peers.
		if rsLocalAS != 0 && facts.rsClient && facts.peerAS != 0 {
			if !communityParsed {
				communityParsed = true
				scratch.cp = wireu.ParseCommunityPolicy(sourceWire.Payload(), rsLocalAS)
				communityPolicy = &scratch.cp
				communityStripBytes = wireu.StripControlCommunities(sourceWire.Payload(), rsLocalAS)
				largeCommunityStripBytes = wireu.StripLargeControlCommunities(sourceWire.Payload(), rsLocalAS)
			}
			// THE CONTROL COMMUNITIES DECIDE ABOUT A ROUTE, NOT ABOUT A MESSAGE.
			// ShouldForwardTo reads RSBlackhole, WhitelistASNs and BlacklistASNs off
			// the policy parsed from the ANNOUNCED route's communities
			// (wireu.ParseCommunityPolicy). The withdrawn routes traveling in the
			// same UPDATE carry no attribute and were tagged by nobody. Refusing the
			// whole message would leave an excluded client holding a prefix an
			// earlier UPDATE did advertise to it, and ze can no longer take that
			// prefix back until the session resets. Same reasoning, and the same
			// repair, as RFC 1997 above and on the route-server rail
			// (reactorForwardRS, forward_rs.go): the two rails MUST stay
			// behaviorally identical. The client is sent a withdrawal, so it is
			// not counted as suppressed (errAllDestinationsSuppressed).
			if !communityPolicy.ShouldForwardTo(facts.peerAS) {
				withhold = true
			}
		}

		// RFC 4456: Route reflection forwarding rules.
		//
		// isReflected says this destination receives the route BY REFLECTION: the
		// source is internal, the destination is internal, and one of the two is a
		// client (the pair the refusal below leaves standing). Two rules read it,
		// the RFC 4456 attribute injection and the
		// draft-ietf-idr-linklocal-capability Section 4 next-hop gate, so it is
		// derived once rather than spelled at each.
		isReflected := srcInfo.isIBGP && !facts.isEBGP
		if isReflected {
			if !srcInfo.isRRClient && !facts.rrClient {
				suppressedCount++
				continue
			}
		}

		mods.Reset()
		if withhold {
			mods.SetWithdraw()
		}

		// ONE operation carrying EVERY control community, not one per value.
		// filterapi.ModAccumulator.Op documents a Remove buffer as a whole number
		// of wire values, and filter_community's handler removes each of them.
		// Splitting here would work too, but it would leave the contract resting
		// on both route-server rails remembering to do it -- which is exactly how
		// this leaked: the handler used to accept a single value only, and
		// silently returned the list untouched for anything longer, so a route
		// tagged with two or more control communities kept all of them.
		if facts.rsClient && len(communityStripBytes) > 0 {
			mods.Op(8, filterapi.AttrModRemove, communityStripBytes)
		}
		// The large-community control values in the route server's own namespace
		// leave the same way, as ONE operation for code 32
		// (wireu.StripLargeControlCommunities). Both rails MUST record it.
		var rsEdits rsCommunityEdits
		if facts.rsClient && len(largeCommunityStripBytes) > 0 {
			mods.Op(32, filterapi.AttrModRemove, largeCommunityStripBytes)
			rsEdits.largeStrippedValues = len(largeCommunityStripBytes) / largeCommunityOctets
		}
		// Egress filter pass: the destination's export policy chain
		// (FilterStagePeerChain), which runs every plugin filter, community,
		// gr and role included, as a member. The engine owns no egress step
		// (buildOrderedEgressSteps). The chain reads the ORIGINAL payload and
		// may produce a full wire override.
		var exportWireOverride *wireu.WireUpdate
		var extraEgressGroups []egressGroupResult
		var exportRemovals [][]byte
		var withdrawMember string
		var egressNextHop policychain.NextHopIntent
		var egressRawOverride bool
		var egressNextHopAfterRaw bool
		var egressHasAutoDefault bool
		if facts.hasStaticNextHop {
			egressNextHop = facts.staticNextHop
		}
		// treatments collects the forwarding treatments the destination's
		// export chain set (egressStepResult.treatments).
		var treatments uint8
		// RFC 8671 Section 5.2: emit pre-policy Adj-RIB-Out candidate before export policy runs.
		if !mods.IsWithdraw() && srcInfo.replayPlan == nil {
			a.r.emitPrePolicyAdjRIBOut(peer, facts, sourceWire.Payload(), sourceWire.SourceCtxID(), prePolicyNextHopUnknownForFacts(facts))
		}
		// Set only when the export policy could not run: the withdrawals the
		// UPDATE carries, which are all this destination is sent.
		var stepCarried fwdCarried
		if len(a.r.orderedEgressSteps) > 0 && !mods.IsWithdraw() {
			destFilter := facts.filterInfo
			suppressed := false
			stepFailed := false
			withdrawn := false
			for range a.r.orderedEgressSteps {
				chainSession := policyview.ExportSession(destFilter, srcFilter, srcInfo.resolved, srcInfo.exportKind()).WithExportMetadata(update.Meta)
				res := a.r.runForwardEgressPolicyChain(peer, facts.exportPolicy, facts.addrStr, facts.peerAS, facts.localAS, !facts.isEBGP,
					&chainSession, sourceWire, srcInfo.filterAllowance())
				if !res.accept {
					suppressed = true
					stepFailed = res.failed
					withdrawn = res.withdraw
					withdrawMember = res.withdrawMember
					break
				}
				treatments |= res.treatments
				exportRemovals = res.removals
				if !facts.hasStaticNextHop {
					egressNextHop = res.nextHop
					egressRawOverride = res.rawOverride
					egressNextHopAfterRaw = res.nextHopAfterRaw
					egressHasAutoDefault = res.hasAutoDefaultNextHop
				}
				if res.wireOverride != nil {
					exportWireOverride = res.wireOverride
					// A policy replaces bytes, never the ingress path identity.
					exportWireOverride.SetSourceID(sourceWire.SourceID())
				}
				if len(res.extraGroups) > 0 {
					extraEgressGroups = res.extraGroups
					for egIdx := range extraEgressGroups {
						if extraEgressGroups[egIdx].wireOverride != nil {
							extraEgressGroups[egIdx].wireOverride.SetSourceID(sourceWire.SourceID())
						}
					}
				}
			}
			// A step that could not run (filter IPC error or unparseable
			// response, missing API server, filter panic) drops the announced
			// routes fail-closed, and is reported as a DROP so the relay's
			// completeness check cannot read a plugin timeout under load as a
			// complete replay.
			//
			// The withdrawals the UPDATE carries are not the policy's to decide
			// (fwdCarried), so they go out as withdrawals below. An UPDATE that
			// announces nothing loses nothing, and is no drop.
			//
			// For a route that an election offers, the step that could not run is
			// the refusal of that route below, as its on-error reject says. The
			// client usually holds a route that is gone, so a drop would leave it
			// there: the election tries the next route, and then withdraws.
			if suppressed && stepFailed && srcInfo.recovery == nil {
				stepCarried = withdrawals.carried.of(sourceWire)
				if stepCarried.err != nil {
					peer.recordForwardWithdrawalFailure(sourceWire, withdrawMember)
					fwdLogger().Warn("export policy could not run and the carried withdrawals could not be read",
						"code", codeDoctorBGPForwardSuppressed,
						"id", updateID, "peer", facts.addr, "err", stepCarried.err)
				}
				if !stepCarried.whole {
					tally.owed++
				}
				if len(stepCarried.wires) == 0 {
					continue
				}
			}
			// A member answered withdraw: the route is withdrawn toward this
			// destination whatever it holds.
			if withdrawn {
				mods.SetWithdraw()
				exportWireOverride = nil
				extraEgressGroups = nil
			}
			// A policy reject, or an election's filter that did not answer,
			// decided this destination must not hold
			// the route, and it may hold the previous generation: it is sent the
			// withdrawal, so it is not counted as suppressed.
			if suppressed {
				mods.SetWithdraw()
				exportWireOverride = nil
				extraEgressGroups = nil
			}
		}

		// Stage the accepted source decision before any survivor materialization
		// can fail. A successful first section replaces this same pending slot;
		// failures leave a real withdrawal-only parent, with no invented EOR.
		// RFC 4271 Section 9.1.3.
		retirementIndex := -1
		if len(exportRemovals) != 0 {
			retirement := fwdItem{peer: peer, session: session, authority: adjOutForwarded,
				meta: update.Meta, sourcePeerStr: update.SourcePeerStr, sourceMessageID: sourceMessageID,
				receivedPeer: update.receivedPeer, receivedGeneration: update.receivedGeneration,
				sourcePolicyEpoch: update.SourcePolicyEpoch, exportGeneration: facts.exportGeneration,
				scopeGeneration: scopeGen, sourceReceipt: update.SourceReceipt,
				initialUpdate: srcInfo.initialUpdate}
			if srcInfo.recovery != nil {
				retirement.authority = adjOutRecovery
			}
			srcInfo.fenceHeld(&retirement)
			if err := prepareFwdPolicyRemovals(&retirement, update, update.WireUpdate, exportRemovals, facts); err != nil {
				a.r.fwdPool.releaseItem(&retirement)
				// The end of the source takes back every route it still offered, the
				// excluded ones too, so the client keeps its session.
				if !a.r.forwardOvertaken(update, srcInfo, err) {
					reportAtomicAggregateRetirementFailure(facts.addrStr, err)
					result.fail(session, err)
					ordinaryDestinations--
					continue
				}
			}
			exportRemovals = nil
			if len(retirement.policyRemovals) != 0 {
				retirementIndex = len(pending)
				pending = append(pending, pendingFwd{item: retirement, key: facts.fwdKey(), cleanup: true})
				scratch.notePendingLen(len(pending))
			}
		}

		// Stack-allocated single-group fast path avoids heap allocation unless
		// a multi-prefix UPDATE split across rules with distinct attribute deltas.
		singleGroup := [1]egressGroupResult{{
			wireOverride:    exportWireOverride,
			treatments:      treatments,
			nextHop:         egressNextHop,
			nextHopAfterRaw: egressNextHopAfterRaw,
		}}
		egressGroups := singleGroup[:]
		if len(extraEgressGroups) > 0 && !mods.IsWithdraw() {
			egressGroups = make([]egressGroupResult, 0, 1+len(extraEgressGroups))
			egressGroups = append(egressGroups, singleGroup[0])
			egressGroups = append(egressGroups, extraEgressGroups...)
		}

		for gi := range egressGroups {
			if gi > 0 {
				mods.Reset()
				if withhold {
					mods.SetWithdraw()
				}
				if facts.rsClient && len(communityStripBytes) > 0 {
					mods.Op(8, filterapi.AttrModRemove, communityStripBytes)
				}
				if facts.rsClient && len(largeCommunityStripBytes) > 0 {
					mods.Op(32, filterapi.AttrModRemove, largeCommunityStripBytes)
				}
				nextHopRefusal, singleNextHopRefusal = withholdNone, withholdNone
				sectionBase = nil
				exportWireOverride = egressGroups[gi].wireOverride
				treatments = egressGroups[gi].treatments
				if !facts.hasStaticNextHop {
					egressNextHop = egressGroups[gi].nextHop
					egressNextHopAfterRaw = egressGroups[gi].nextHopAfterRaw
				}
			}

			// RFC 4456: Route reflection attribute injection.
			if isReflected {
				mods.Op(9, filterapi.AttrModSet, origBuf[:])
				mods.Op(10, filterapi.AttrModPrepend, facts.clusterIDBytes[:])
			}

			peerBaseWire := sourceWire
			if exportWireOverride != nil {
				peerBaseWire = exportWireOverride
			}
			// RFC 7947 Section 2.2: a filter that sets preserve-opaque-attributes
			// for this destination (bgp-rs toward a route-server client) passes it
			// the optional attributes Ze does not recognize, unchanged; without it
			// RFC 4271 Section 5's ordinary handling applies.
			preserveOpaque := treatments&policyview.TreatmentPreserveOpaqueAttributes.Bit() != 0
			baseNextHop := srcNextHop
			if peerBaseWire != sourceWire {
				baseNextHop = payloadNextHop(peerBaseWire.Payload())
				// A policy override rewrites the same received route, so the
				// RIB's verdict on that route still holds for it.
				baseNextHop.mpRedirectRefused = baseNextHop.mpRedirect && srcNextHop.mpRedirectRefused
			}
			selfWithheld := applyEgressNextHopIntent(facts, egressNextHop, egressRawOverride, egressNextHopAfterRaw, egressHasAutoDefault,
				srcNextHop, baseNextHop, sourceWire.Payload(), peerBaseWire.Payload(), mods)
			applyFactsSendCommunity(facts, mods)
			applyTreatmentCommunities(treatments, mods) // RFC 9494 Section 4.6
			scratch.redirect = resolveRedirectNextHop(facts, egressNextHop, egressRawOverride, egressHasAutoDefault,
				srcNextHop, baseNextHop, sourceWire.Payload(), peerBaseWire.Payload())
			applyNextHopFamilyRedirect(&scratch.redirect, mods, baseNextHop, peerBaseWire.Payload())
			// A raw policy can introduce a second next hop even when the received
			// UPDATE was single-field. Its AIGP decision needs each output section,
			// but always the original received metric and next hop.
			aigpBySection := len(srcAIGP) != 0 && peerBaseWire.MixesNLRIFields()
			var aigpCostWithheld bool
			if !aigpBySection {
				aigpCostWithheld = applyFactsAIGP(facts, srcAIGP, srcAIGPNextHop, peerBaseWire.Payload(), update.SourcePeerIP, srcAIGPLinkMetric, mods)
			}

			// RFC 2545 Section 3; draft-ietf-idr-linklocal-capability Section 4.
			// Normalize the effective policy field before the gates read it:
			// append the speaker's available own LL on a common subnet, or trim
			// a valid pair outside that subnet. Policy is not run again.
			applyEgressNextHopScope(peer, facts, mods, peerBaseWire.Payload(), baseNextHop.mpFamily)

			// The egress gates that refuse an announcement because of the next hop
			// about to be written: RFC 4271 Section 5.1.3 (next-hop self with no
			// local address, a next hop that is the peer's own address),
			// draft-ietf-idr-linklocal-capability Section 4 (a reflected
			// Link-Local-only next hop, a Link-Local-only next hop towards a peer
			// more than one hop away) and Section 2, and RFC 8950 Section 4. Each
			// quote is on egressNextHopWithheld (forward_next_hop.go), which the
			// route-server rail asks too. Asked AFTER the egress step pass and every
			// next-hop rewrite, because the address that matters is the one about to
			// be written: a policy may not grant what the RFC refuses.
			//
			// A refused destination is sent the withdrawal of the routes, its own
			// withdrawals included, as at the gates above.
			if !mods.IsWithdraw() {
				// RFC 4271 Section 5.1.3, RFC 8950 Section 4,
				// draft-ietf-idr-linklocal-capability Sections 2 and 4.
				if gate := egressNextHopWithheldWithSelf(peer, facts, mods, baseNextHop, isReflected, srcAddr, selfWithheld); gate != withholdNone {
					// A mixed output must retain its allowed sibling announcement.
					// Finish its edits, then judge the resulting sections without
					// running policy again.
					if peerBaseWire.MixesNLRIFields() {
						nextHopRefusal = gate
					} else {
						singleNextHopRefusal = gate
						gate.warn(facts, srcAddr, mods, baseNextHop)
						mods.SetWithdraw()
					}
				}
			}

			// RFC 4271 Section 5.1.5: LOCAL_PREF never crosses to an external peer.
			// Recorded AFTER the egress step pass, so the Suppress is the last
			// operation on code 5 and wins (filterapi.LastSetOrSuppress).
			//
			// Asked over peerBaseWire rather than over the source, because the payload
			// the rebuild reads is not always the source. A policy chain's wire
			// override replaces it. Re-asking whenever the two differ keeps the answer about the bytes this
			// destination is sent.
			baseHasLocalPref := srcHasLocalPref
			if peerBaseWire != sourceWire {
				baseHasLocalPref = payloadHasLocalPref(peerBaseWire.Payload())
			}
			applyFactsLocalPref(facts, baseHasLocalPref, mods)

			// RFC 8669 Section 8: the Prefix-SID leaves this AS only toward an EBGP
			// neighbor the operator has placed inside the SR domain. Asked over the
			// same two payloads, and for the same reason, as the sibling above.
			baseHasPrefixSID := srcHasPrefixSID
			if peerBaseWire != sourceWire {
				baseHasPrefixSID = payloadHasAttr(peerBaseWire.Payload(), attribute.AttrPrefixSID)
			}
			applyFactsPrefixSID(facts, baseHasPrefixSID, mods)
			// RFC 9252 Section 2: compare the original received entity with
			// the effective field after policy, configured rewriting and scope.
			if !mods.IsWithdraw() {
				applyEgressPrefixSIDNextHop(facts, mods, srcNextHop, baseNextHop, baseHasPrefixSID)
			}

			// RFC 4271 Section 5.1.4: a MED received from one neighboring AS never
			// reaches another. Asked over the same two payloads, and for the same
			// reason, as the sibling above. The PRECEDENCE differs: this Suppress
			// stands aside for a filter that originated a metric, because 5.1.4
			// forbids relaying somebody else's value rather than the attribute
			// itself (applyFactsMED, forward_med.go).
			baseMED := srcMED
			if peerBaseWire != sourceWire {
				baseMED = payloadMED(peerBaseWire.Payload())
			}
			applyFactsMED(facts, srcMED, baseMED, peerBaseWire.Payload(), mods)

			withdrawAll := mods.IsWithdraw()
			partitioned := nextHopRefusal != withholdNone || (withdrawAll && withdrawalBySection(peerBaseWire, false)) ||
				(aigpBySection && !withdrawAll)
			oneWire := [1]*wireu.WireUpdate{peerBaseWire}
			wires := oneWire[:]
			var splitBufIdx int
			var splitPool *peerPool
			// Set when the withdrawals below stand in for an announcement that
			// could not be sent as it is, rather than for one a gate refused.
			groupRefused := false
			if len(stepCarried.wires) != 0 {
				// The announced routes are left out rather than withdrawn: no
				// policy refused them, so nothing says the peer must lose them.
				partitioned, wires = true, stepCarried.wires
			} else if partitioned {
				// Materialize policy before partitioning, but not AS_PATH: a bad
				// announcement path must not consume a sibling's withdrawal.
				if !withdrawAll && mods.HasModifications() {
					splitPool = a.r.fwdPool.outgoingPool(facts.fwdKey())
					modified, bufIdx, modFail := buildModifiedPayload(peerBaseWire.Payload(), mods, a.r.attrModHandlers, splitPool, nil)
					if modFail.failed() {
						// RFC 4271 Section 9.1.3: every section of the UPDATE below is
						// withdrawn, because the policy that shapes it could not be applied
						// and the destination may hold an earlier version of the routes.
						peer.recordForwardModifyFailure(modFail, refusalUnits(peerBaseWire.Payload(), peerBaseWire.SourceCtxID()))
						a.r.recordModifyFailureWithdrawn(modFail, modifySiteEgressForward, facts.addr)
						withdrawAll = true
						groupRefused = true
					} else if modified != nil {
						base := wireu.NewWireUpdate(modified, peerBaseWire.SourceCtxID())
						base.SetSourceID(peerBaseWire.SourceID())
						peerBaseWire = base
						splitBufIdx = bufIdx
					}
				}
				if sectionBase != peerBaseWire {
					// RFC 7606 Section 5.1: "An UPDATE message MUST NOT contain
					// more than one of the following: non-empty Withdrawn Routes
					// field, non-empty Network Layer Reachability Information
					// field, MP_REACH_NLRI attribute, and MP_UNREACH_NLRI attribute."
					var splitErr error
					sectionWires, splitErr = wireu.SplitWireUpdate(peerBaseWire,
						len(peerBaseWire.Payload()), bgpctx.Registry.Get(peerBaseWire.SourceCtxID()))
					sectionBase = peerBaseWire
					if splitErr != nil {
						fwdLogger().Warn("withdrawal conversion failed, suppressing route", "code", codeDoctorBGPForwardSuppressed, "id", updateID, "peer", facts.addr, "err", splitErr)
					}
				}
				if len(sectionWires) == 0 {
					tally.owed++
					peer.recordForwardWithdrawalFailure(peerBaseWire, withdrawMember)
				}
				// SplitWireUpdate MUST own the sections before the intermediate
				// buffer is returned. A policy edit can remove the other fields:
				// its single-field fast path aliases base, so that item MUST keep
				// the buffer until its rebuild or dispatch releases it.
				sectionOwnsBytes := len(sectionWires) != 1 || sectionWires[0] != peerBaseWire
				if sectionOwnsBytes && splitBufIdx > 0 && splitPool != nil {
					splitPool.Return(splitBufIdx)
					splitBufIdx, splitPool = 0, nil
				}
				wires = sectionWires
			}

			// Bounded by the NLRI-bearing fields of the actual judged output.
			// No continuation invokes policy or recreates a mixed section. An
			// unpartitioned mixed UPDATE that has to be withdrawn one field at a
			// time restarts the loop once, over its sections.
			for sectionIdx := 0; sectionIdx < len(wires); sectionIdx++ {
				tally.owed++
				peerBaseWire := wires[sectionIdx]
				modBufIdx, modPoolRef := splitBufIdx, splitPool
				// The split buffer peerBaseWire aliases, kept until the rebuilt body
				// can be sent: a body that cannot is replaced by the withdrawal of
				// peerBaseWire, which reads these bytes.
				var heldBufIdx int
				var heldPool *peerPool
				sectionAIGPCostWithheld := aigpCostWithheld
				sectionNextHopRefusal := singleNextHopRefusal
				if partitioned {
					mods.Reset()
					baseNextHop := aigpNextHop(peerBaseWire.Payload())
					if withdrawAll {
						mods.SetWithdraw()
					} else {
						sectionSelfWithheld := selfWithheld
						if egressRawOverride && selfWithheld {
							sectionSelfWithheld = rawOverrideSelfWithheldForSection(
								facts, egressNextHop, egressNextHopAfterRaw, egressHasAutoDefault,
								srcNextHop, baseNextHop, sourceWire.Payload(), peerBaseWire.Payload(),
							)
						}
						gate := egressNextHopWithheldWithSelf(peer, facts, mods, baseNextHop, isReflected, srcAddr, sectionSelfWithheld)
						if nextHopRefusal == withholdInvalidWidth && baseNextHop.mpFamily != (family.Family{}) {
							// A wrong-width operation can be unsupported by the
							// materializer. Its refusal must survive mods.Reset rather
							// than silently restore the obsolete valid input. Only the
							// native section is refused; the legacy sibling is separate.
							gate = nextHopRefusal
						}
						sectionNextHopRefusal = gate
						if gate != withholdNone {
							gate.warn(facts, srcAddr, mods, baseNextHop)
							mods.SetWithdraw()
						}
					}
					if aigpBySection && !mods.IsWithdraw() && baseNextHop.valid() {
						sectionAIGPCostWithheld = applyFactsAIGP(facts, srcAIGP, srcAIGPNextHop, peerBaseWire.Payload(), srcAddr, srcAIGPLinkMetric, mods)
					}
				}
				// Every gate has decided by here. A withdrawal still to come means
				// this section could not be sent as it is, so it counts as refused.
				refused := groupRefused || !mods.IsWithdraw()

				// The AS-path family is recorded as INTENT, so the exactly-sized one-pass
				// writer emits it into the destination buffer alongside every other edit.
				// It used to be produced as a whole rewritten payload first, which made an
				// EBGP destination carrying any policy pay two full payload copies.
				//
				// Override, policy and protocol prepend are resolved together before
				// projecting the effective path to the destination's ASN width.
				peerBaseSrcASN4 := srcASN4
				// Only a policy chain's wire override can change the width the rebuild
				// must read.
				if peerBaseWire != sourceWire {
					if c := bgpctx.Registry.Get(peerBaseWire.SourceCtxID()); c != nil {
						peerBaseSrcASN4 = c.ASN4()
					}
				}
				aspathWidthChanged := false
				// A destination sent the withdrawal carries no AS_PATH, so the path is
				// not resolved for it: a resolve failure must not cost it the withdrawal.
				if facts.isEBGP && !mods.IsWithdraw() {
					intent := wireu.ASPathIntent{SrcASN4: peerBaseSrcASN4, DstASN4: facts.sendASN4}
					if facts.asOverride {
						intent.OverridePeerAS, intent.OverrideLocalAS = facts.peerAS, facts.localAS
					}
					if !facts.rsClient {
						// RFC 7705 Section 3.3: the globally configured AS is appended first
						// and the override immediately after, so the override ends up
						// outermost. The intent carries innermost first.
						if facts.secondaryAS == 0 {
							prependBuf[0] = facts.localAS
							intent.Prepend = prependBuf[:1]
						} else {
							prependBuf[0] = facts.secondaryAS
							prependBuf[1] = facts.localAS
							intent.Prepend = prependBuf[:2]
						}
					}
					if facts.rsClient && communityPolicy != nil {
						// RFC 7947 Section 2.2.2.1, RFC 8195 Section 4.2.1: the one prepend an RS
						// client receives is the one the route requests for it. No request, no
						// change (wireu.CommunityPolicy.RSPrepend).
						intent.Prepend = communityPolicy.RSPrepend(prependBuf[:0], facts.peerAS, rsLocalAS)
						rsEdits.prepended = len(intent.Prepend) > 0
					}
					// RFC 7947 Section 2.2.2: RS clients omit the protocol prepend unless the
					// route requests one. An explicitly configured override still belongs to
					// this same intent.
					changed, aspErr := aspathEdit.Record(mods, peerBaseWire.Payload(), intent)
					if aspErr != nil {
						// Fail closed: an EBGP peer receiving an unprepended path is a
						// routing-loop risk, and a two-octet peer reads a four-octet path as
						// garbage (ai/rules/evidence.md). The route is withdrawn below.
						peer.recordForwardRefusal(forwardASPathFailed, peerBaseWire)
						fwdLogger().Warn("AS_PATH resolve failed, route not announced",
							"code", codeDoctorBGPForwardSuppressed,
							"id", updateID, "peer", facts.addr, "localAS", facts.localAS,
							"secondaryAS", facts.secondaryAS, "asn4", facts.sendASN4,
							"outcome", fwdOutcomeWithdrawn, "err", aspErr)
						mods.SetWithdraw()
					} else {
						aspathWidthChanged = changed && peerBaseSrcASN4 != facts.sendASN4
					}
				}
				// RFC 7606 Section 7.2: "An UPDATE message with a malformed AS_PATH attribute
				// SHALL be handled using the approach of "treat-as-withdraw"." The peer would
				// drop the route, so it is refused here. Only a filter's raw answer can bring
				// such a path: the session judged the received one, and the step above reads
				// the path only where it has to change it.
				if egressRawOverride && !mods.IsWithdraw() {
					if payloadASPathMalformed(peerBaseWire.Payload(), peerBaseSrcASN4) {
						peer.recordForwardRefusal(forwardASPathFailed, peerBaseWire)
						fwdLogger().Warn("export policy answered a malformed AS_PATH, route not announced",
							"code", codeDoctorBGPForwardSuppressed,
							"id", updateID, "peer", facts.addr, "outcome", fwdOutcomeWithdrawn)
						mods.SetWithdraw()
					}
				}

				// An announcement this destination cannot be sent comes back here
				// once, as a withdrawal: the destination may hold an earlier version
				// of the route, and nothing later withdraws it. The final writer sends
				// the withdrawal only where the destination was advertised the route
				// (adjOutWrite.allow).
			materialize:
				// The prepend and the transcode are already recorded as intent above, so no
				// intermediate rewritten payload is produced here, no read buffer is
				// borrowed, and nothing is adopted onto the entry.
				peerWire := peerBaseWire
				opaqueReady := false
				var candidate fwdDedupCand
				var materialization []byte

				// A destination refused the announcement is sent the withdrawal of the
				// routes instead: RFC 9494 (the LLGR egress filter, toward an EBGP peer
				// that did not negotiate LLGR), every withhold gate above (RFC 7606
				// Section 2 treat-as-withdraw), and an UPDATE that could not be built
				// for this destination (RFC 8654 Section 4 for one too large, RFC 4271
				// Section 9.1.3). The conversion reads only the base
				// payload, so it is built once per base and shared (fwdWithdrawal), and
				// the shared wire lets the body cache below build its body once too.
				if mods.IsWithdraw() {
					if !partitioned && withdrawalBySection(peerBaseWire, false) {
						// Only a failure above reaches here: a gate that withdrew the
						// whole UPDATE partitioned it before this loop. One withdrawal
						// cannot carry its two MP families, so each field is withdrawn
						// in its own message, with no policy run again.
						if sectionBase != peerBaseWire {
							var splitErr error
							sectionWires, splitErr = wireu.SplitWireUpdate(peerBaseWire,
								len(peerBaseWire.Payload()), bgpctx.Registry.Get(peerBaseWire.SourceCtxID()))
							sectionBase = peerBaseWire
							if splitErr != nil {
								fwdLogger().Warn("withdrawal conversion failed, suppressing route",
									"code", codeDoctorBGPForwardSuppressed,
									"id", updateID, "peer", facts.addr, "err", splitErr)
							}
						}
						if len(sectionWires) == 0 {
							peer.recordForwardWithdrawalFailure(peerBaseWire, withdrawMember)
							continue
						}
						wires, partitioned, withdrawAll = sectionWires, true, true
						// The sections take over what this pass owed.
						groupRefused = refused
						tally.owed--
						sectionIdx = -1
						continue
					}
					if refused {
						// Only an announcement is refused. The withdrawal of a section
						// that announces nothing is that section's own delivery. Asked
						// here, while the section's bytes are still held.
						if announces, annErr := sentAnnounces(peerWire); annErr == nil {
							refused = announces
						}
					}
					withdrawal, err := withdrawals.of(update, peerWire)
					returnPeerBuf(modPoolRef, modBufIdx)
					modBufIdx, modPoolRef = 0, nil
					if err != nil {
						peer.recordForwardWithdrawalFailure(peerWire, withdrawMember)
						fwdLogger().Warn("withdrawal conversion failed, suppressing route",
							"code", codeDoctorBGPForwardSuppressed,
							"id", updateID, "peer", facts.addr, "err", err)
						continue
					}
					if sectionAIGPCostWithheld {
						peer.recordForwardRefusal(forwardAIGPCostMissing, peerWire)
					} else if sectionNextHopRefusal != withholdNone {
						peer.recordForwardRefusal(forwardNextHopFailed, peerWire)
					}
					peerWire = withdrawal
				} else if mods.HasModifications() {
					modPool := a.r.fwdPool.outgoingPool(facts.fwdKey())

					// Ask, before rebuilding, whether an earlier destination in this
					// same fan-out already produced exactly these bytes. A route server
					// or reflector sends one route to every client in a group, and the
					// group's members share their policy by construction, so the answer
					// is usually yes and the rebuild it skips is the most expensive step
					// on this path.
					//
					// The reuse is a COPY into this destination's own buffer, not a
					// shared one: the rebuild costs 416ns and the copy 2ns
					// (BenchmarkFanoutRebuildOnly), so the entire ownership question --
					// one buffer, several items, released after the last worker -- buys
					// 0.5% and is not worth its blast radius.
					var modified []byte
					var bufIdx int
					shared, cand := dedup.begin(fwdDedupIdentity{base: peerWire, preserveOpaque: preserveOpaque}, mods)
					if shared != nil {
						modified, bufIdx = copyMaterialization(shared, modPool)
					} else {
						var modFail modifyFailure
						modified, bufIdx, modFail = buildForwardPayload(peerWire.Payload(), mods, a.r.attrModHandlers, modPool, preserveOpaque)
						// Counts AND says it, once per reason per second; see
						// recordModifyFailure. This fires once per DESTINATION, so an
						// unbounded line here scaled with fan-out.
						if modFail.failed() {
							peer.recordForwardModifyFailure(modFail, refusalUnits(peerBaseWire.Payload(), peerBaseWire.SourceCtxID()))
							a.r.recordModifyFailureWithdrawn(modFail, modifySiteEgressForward, facts.addr)
							// Fail closed. The policy asked for a change we could not make,
							// so forwarding this route sends exactly what the policy exists
							// to prevent (ai/rules/evidence.md). This is a step
							// that COULD NOT RUN, not a policy decision, so it is not
							// counted as a policy suppression -- same distinction the
							// egress chain draws with egressStepResult.failed. The routes
							// are withdrawn instead (RFC 4271 Section 9.1.3).
							dedup.abandon(cand)
							mods.SetWithdraw()
							goto materialize
						}
						if modified != nil {
							recordMaterialization()
						}
						candidate, materialization = cand, modified
					}
					if modified != nil {
						opaqueReady = true
						heldBufIdx, heldPool = modBufIdx, modPoolRef
						// An ASN4 transcode folded into the rebuild changed the AS number
						// width of these bytes, so the wire must carry the DESTINATION's
						// context. Labeling it with the source context would let buildFwdBody
						// read the two as matching and forward re-encoded bytes as if they were
						// still the source's, or transcode them a second time.
						ctxID := peerWire.SourceCtxID()
						if aspathWidthChanged {
							ctxID = fwdContextIDWithASN4(peerWire.SourceCtxID(), facts.sendASN4)
						}
						srcID := peerWire.SourceID()
						peerWire = wireu.NewWireUpdate(modified, ctxID)
						// The rebuild changes the BYTES, never the peer they came from.
						// buildFwdBody keys ze's RFC 7911 Path Identifier on the ingress
						// path (source, received identifier), so a rebuilt wire that lost
						// its source would key every source's paths under the singleton
						// config source: two clients that both chose identifier 1 for
						// different prefixes would reach an ADD-PATH destination under one
						// identifier, and RFC 7911 Section 5 makes the second replace the
						// first. Every other rebuild site preserves it (wireu/split.go,
						// session_validation.go).
						peerWire.SetSourceID(srcID)
						modBufIdx = bufIdx
						modPoolRef = modPool
					}
				}

				item := fwdItem{peer: peer, meta: update.Meta, sourcePeerStr: update.SourcePeerStr, sourceMessageID: sourceMessageID, peerBufIdx: modBufIdx, peerPoolRef: modPoolRef}
				item.session, item.authority = session, adjOutForwarded
				srcInfo.fenceHeld(&item)
				if (srcInfo.heldReceipt != 0 || srcInfo.replayPlan != nil) && mods.IsWithdraw() {
					item.replayTransition = bgptypes.ReplayTransitionPolicyWithdrawn
					item.replayPriorReceipt = srcInfo.heldReceipt
				}
				item.receivedPeer, item.receivedGeneration = update.receivedPeer, update.receivedGeneration
				item.sourcePolicyEpoch = update.SourcePolicyEpoch
				item.sourceReceipt = update.SourceReceipt
				item.exportGeneration = facts.exportGeneration
				item.scopeGeneration = scopeGen
				item.initialUpdate = srcInfo.initialUpdate
				item.relay = srcInfo.relay
				item.aigpOrigin = announceOrigin(srcInfo.sender)
				item.aigpRevision = metricRevision
				item.aigpReplay = update.aigpReplay
				// applyFactsAIGP's cost refusal MUST reach the write receipt;
				// ordinary policy and source withdrawals must not retain a route.
				item.aigpCostWithheld = sectionAIGPCostWithheld
				if !mods.IsWithdraw() {
					// Only an announcement retains an export input.
					item.prePolicy = prePolicy
				}

				extendedMessage := facts.extendedMsg
				maxMsgSize := facts.maxMsgSize

				destCtxID := facts.sendCtxID
				if groupsEnabled {
					cacheKey := fwdBodyCacheKey{destCtxID: destCtxID, wire: peerWire, extended: extendedMessage, preserveOpaque: preserveOpaque}
					if cached, ok := fwdBodyCache[cacheKey]; ok {
						item.rawBodies = cached.rawBodies
						item.updates = cached.updates
						item.supersedeKey = cached.supersedeKey
						goto dispatch
					}
				}

				{
					effectiveWire := peerWire
					if !opaqueReady {
						// RFC 4271 Section 5: unmodified input is shared and MUST stay immutable.
						var attrErr error
						effectiveWire, attrErr = parseCache.forwardWire(peerWire, preserveOpaque, update)
						if attrErr != nil {
							peer.recordForwardRefusal(forwardBadAttributes, peerWire)
							fwdLogger().Warn("normalizing forwarding attributes", "code", codeDoctorBGPForwardSuppressed, "peer", facts.addr,
								"outcome", fwdRetryOutcome(mods.IsWithdraw()), "error", attrErr)
							dedup.abandon(candidate)
							if mods.IsWithdraw() {
								a.r.fwdPool.releaseItem(&item)
								continue
							}
							// Nothing was rebuilt, so the item's only buffer is the one
							// peerBaseWire aliases. The conversion reads it, then returns it.
							mods.SetWithdraw()
							goto materialize
						}
					}
					// RFC 7911 Section 2: an announcement needs the origin, and a
					// withdrawal only where the writer cannot find the identifier it
					// sent (fwdBodyPathOrigin).
					pathOrigin, originErr := fwdBodyPathOrigin(update, effectiveWire.Payload(), bgpctx.Registry.Get(destCtxID), !srcInfo.writerFindsPath())
					if originErr != nil {
						overtaken := a.r.forwardOvertaken(update, srcInfo, originErr)
						if !overtaken {
							peer.recordForwardRefusal(forwardPathOriginMissing, peerWire)
							reportForwardPathOriginFailure(facts.addrStr, originErr)
						}
						dedup.abandon(candidate)
						if mods.IsWithdraw() {
							// This is the withdrawal, and it cannot name the route.
							sourceEnded = sourceEnded || overtaken
							a.r.fwdPool.releaseItem(&item)
							returnPeerBuf(heldPool, heldBufIdx)
							continue
						}
						if !srcInfo.writerFindsPath() {
							// No withdrawal can name the route either.
							sourceEnded = sourceEnded || overtaken
							a.r.fwdPool.releaseItem(&item)
							returnPeerBuf(heldPool, heldBufIdx)
							continue
						}
						// RFC 4271 Section 9.1.3: the destination may hold an earlier
						// version. The buffers move as for a refused body below.
						if opaqueReady {
							a.r.fwdPool.releaseItem(&item)
							modBufIdx, modPoolRef = heldBufIdx, heldPool
							heldBufIdx, heldPool = 0, nil
						}
						mods.SetWithdraw()
						goto materialize
					}
					body, ok := buildFwdBody(effectiveWire, maxMsgSize, destCtxID, peer, facts.addr, &parseCache, pathOrigin)
					if !ok {
						dedup.abandon(candidate)
						if !body.withdraw {
							// A failed build MUST release any outgoing-pool buffer
							// acquired by the rebuild.
							a.r.fwdPool.releaseItem(&item)
							returnPeerBuf(heldPool, heldBufIdx)
							continue
						}
						// RFC 8654 Section 4: "Additionally, if the NLRI was previously
						// advertised to that peer, it must be withdrawn from service
						// ([RFC4271], Section 9.1.3)."
						//
						// A rebuilt body's buffer goes back now. The one peerBaseWire
						// aliases stays until the conversion has read it.
						if opaqueReady {
							a.r.fwdPool.releaseItem(&item)
							modBufIdx, modPoolRef = heldBufIdx, heldPool
							heldBufIdx, heldPool = 0, nil
						}
						mods.SetWithdraw()
						goto materialize
					}
					// Site 7: body.transcodeBuf backs the cross-context RFC 6793 transcode,
					// whose sections body.updates aliases zero-copy -- and the body cache
					// below hands those same sections to later destinations. Adopt onto the
					// entry, return at eviction (D-1/D-2).
					update.adoptFwdHandle(body.transcodeBuf)
					item.rawBodies = body.rawBodies
					item.updates = body.updates
					item.supersedeKey = body.supersedeKey

					if groupsEnabled {
						cacheKey := fwdBodyCacheKey{destCtxID: destCtxID, wire: peerWire, extended: extendedMessage, preserveOpaque: preserveOpaque}
						fwdBodyCache[cacheKey] = &fwdBodyCacheEntry{
							rawBodies:    body.rawBodies,
							updates:      body.updates,
							supersedeKey: body.supersedeKey,
						}
					}
				}
			dispatch:
				// RFC 7911 Section 2: preserve ingress identity before final admission.
				if err := prepareFwdPolicy(&item, update, update.WireUpdate, peerWire,
					mods.IsWithdraw() || sourceWire != update.WireUpdate || exportWireOverride != nil, exportRemovals, facts); err != nil {
					peer.recordForwardRefusal(forwardRecoveryFailed, peerWire)
					fwdLogger().Warn("forward provenance failed", "code", codeDoctorBGPForwardSuppressed, "peer", facts.addr,
						"outcome", fwdRetryOutcome(mods.IsWithdraw()), "err", err)
					dedup.abandon(candidate)
					if mods.IsWithdraw() {
						a.r.fwdPool.releaseItem(&item)
						returnPeerBuf(heldPool, heldBufIdx)
						continue
					}
					// RFC 4271 Section 9.1.3: the destination may hold an earlier
					// version. The item's provenance goes back now, and its rebuilt
					// buffer with it. The buffer peerBaseWire aliases stays until the
					// conversion has read it.
					if opaqueReady {
						modBufIdx, modPoolRef = heldBufIdx, heldPool
						heldBufIdx, heldPool = 0, nil
					} else {
						item.peerBufIdx, item.peerPoolRef = 0, nil
					}
					a.r.fwdPool.releaseItem(&item)
					mods.SetWithdraw()
					goto materialize
				}
				// The body no longer reads peerBaseWire: a rebuild copied it.
				returnPeerBuf(heldPool, heldBufIdx)
				if srcInfo.recovery != nil {
					// Every section of a recovery operation carries its own
					// authority: a withdrawal owns the obsolete sent slot, not the
					// policy-denied candidate's source, and an announcement is the
					// admission's decision, which a forwarded label would owe to
					// the very election that chose it.
					item.authority = adjOutRecovery
					item.supersedeKey = 0 // The operation owns every staged section.
					// R-12: bgp-rib checks a recovery write's projection against
					// the candidate's received path. The key goes in a fresh copy,
					// because item.meta is the update's shared map and
					// session.sentMeta hands it to the sent event of every write.
					meta := make(map[string]any, len(item.meta)+1)
					maps.Copy(meta, item.meta)
					meta[bgptypes.RecoveryWriteMeta] = true
					item.meta = meta
				}
				// Dedup borrows this item's buffer. Publish only after the body can
				// dispatch; an earlier failure MUST abandon before returning its slot.
				if candidate.valid {
					dedup.commit(candidate, materialization)
				}

				if !mods.IsWithdraw() && srcInfo.replayPlan == nil {
					a.r.recordRSCommunityEdits(rsEdits)
				}
				staged := pendingFwd{
					item: item,
					key:  facts.fwdKey(),
				}
				if len(stepCarried.wires) != 0 {
					// Sent, but no delivery of the announced routes the policy
					// could not judge: the drop owed above stays visible.
					staged.cleanup = !stepCarried.whole
				}
				if mods.IsWithdraw() {
					if refused {
						tally.refused++
					}
				}
				if retirementIndex >= 0 {
					staged.item.policyRemovals = pending[retirementIndex].item.policyRemovals
					staged.item.supersedeKey = 0
					pending[retirementIndex] = staged
					retirementIndex = -1
				} else {
					pending = append(pending, staged)
					scratch.notePendingLen(len(pending))
				}
				// The first staged section owns the whole decision's source removals.
				exportRemovals = nil
			}
		}
	}

	if len(pending) > 0 {
		switch {
		case srcInfo.replayPlan != nil:
			for i := range pending {
				if !pending[i].cleanup {
					srcInfo.replayPlan.capture(&pending[i].item)
					dispatchedCount++
					result.sentTo(pending[i].item.session)
				}
				if a.r.fwdPool != nil {
					a.r.fwdPool.releaseItem(&pending[i].item)
				}
			}
			// A plan that staged only withdrawals captured nothing, so the zero
			// dispatchedCount below answers a drop or a suppression, never success.
		case srcInfo.bound != nil:
			// Bound forward callers (forwardUpdates, relayRoutesToPeers) already
			// hold a cache retain on updateID until stage.release(), and
			// forwardUpdateCore joins every admitted worker before that
			// (boundForwardStage.join), so per-item retainN/Release
			// closures are redundant. An item that leaves the stage takes a
			// retain of its own (boundForwardStage.takeItem).
			for i := range pending {
				owner, session := srcInfo.bound.request.senderFor(pending[i].item.peer).Destination()
				pending[i].item.destinationOwner = owner
				pending[i].item.destinationSession = session
				pending[i].item.bound = srcInfo.bound
				srcInfo.bound.items = append(srcInfo.bound.items, pending[i].item)
				if !pending[i].cleanup {
					dispatchedCount++
					result.sentTo(pending[i].item.session)
				}
			}
		default: // An ordinary, selected or recovery forward: each item holds the cached UPDATE.
			a.r.recentUpdates.retainN(updateID, len(pending))
			releaseUpdate := func() { a.r.recentUpdates.Release(updateID) }
			for i := range pending {
				pending[i].item.done = releaseUpdate
				if srcInfo.selected != nil {
					pending[i].item.authority = adjOutSelected
					pending[i].item.selected = srcInfo.selected.write
					pending[i].item.supersedeKey = 0
					srcInfo.selected.items = append(srcInfo.selected.items, pending[i].item)
					if !pending[i].cleanup {
						dispatchedCount++
						result.sentTo(pending[i].item.session)
					}
					continue
				}
				if srcInfo.recovery != nil {
					srcInfo.recovery.items = append(srcInfo.recovery.items, pending[i].item)
					if !pending[i].cleanup {
						dispatchedCount++
						result.sentTo(pending[i].item.session)
					}
					continue
				}
				// Ordering gate: a destination inside its initial sync still has
				// route operations of its own to put on the wire. Sending this
				// UPDATE now would overtake them, and a forwarded withdraw landing
				// before the queued announce of the same prefix leaves the peer
				// holding a route that was withdrawn. Park it in overflow instead;
				// drainOverflow releases it when the sync ends, on this same
				// predicate (peer.go forwardOrderHold, forward_pool.go takeOverflowReleased).
				//
				// The same predicate carries the replay fence: while a process
				// still owes this destination part of its initial update, a live
				// change parks here and an item of that update passes
				// (Peer.initialUpdateOwed).
				pending[i].item.initialUpdate = srcInfo.initialUpdate
				if dst := pending[i].item.peer; dst != nil && dst.forwardOrderHold(srcInfo.initialUpdate) {
					if a.r.fwdPool.dispatchOverflow(pending[i].key, &pending[i].item) {
						a.r.fwdPool.recordOverflowed(srcAddr)
						if !pending[i].cleanup {
							dispatchedCount++
							result.sentTo(pending[i].item.session)
						}
					}
					continue
				}
				if a.r.fwdPool.TryDispatch(pending[i].key, &pending[i].item) {
					a.r.fwdPool.recordForwarded(srcAddr)
					if !pending[i].cleanup {
						dispatchedCount++
						result.sentTo(pending[i].item.session)
					}
				} else if a.r.fwdPool.dispatchOverflow(pending[i].key, &pending[i].item) {
					a.r.fwdPool.recordOverflowed(srcAddr)
					if !pending[i].cleanup {
						dispatchedCount++
						result.sentTo(pending[i].item.session)
					}
				}
				// dispatchOverflow false = pool stopped; done() already called (releasing cache ref).
			}
		}
	}

	if dispatchedCount == 0 {
		// Every destination skipped by policy is a correct outcome; anything else
		// reaching zero is a drop the caller must be able to see.
		if suppressedCount > 0 {
			if suppressedCount == ordinaryDestinations {
				if len(result.fatal) == 0 {
					result.err = errAllDestinationsSuppressed
					return result
				}
			}
		}
		if sourceEnded {
			// Not a drop: on a drop the recovery worker resets the client, and on
			// this error the election asks the RIB again (queuePathsLimitElection).
			result.err = errForwardNoSource
			return result
		}
		if ordinaryDestinations > 0 {
			result.err = errNoEstablishedPeersToForwardTo
			return result
		}
		if len(result.fatal) == 0 {
			result.err = errNoEstablishedPeersToForwardTo
		}
		return result
	}

	// Something was dispatched. A withdrawal sent because the announcement could
	// not be is no delivery, and the caller must be able to see that.
	tally.dispatched = dispatchedCount
	result.tallied(tally, sourceWire)
	return result
}

// DeleteUpdate removes an update from the cache without forwarding.
// Used when controller decides not to forward (filtering).
func (a *reactorAPIAdapter) DeleteUpdate(updateID uint64) error {
	if !a.r.recentUpdates.Delete(updateID) {
		return ErrUpdateExpired
	}
	return nil
}

// RetainUpdate prevents eviction of a cached UPDATE.
// Used by API for graceful restart - retain routes for replay.
func (a *reactorAPIAdapter) RetainUpdate(updateID uint64) error {
	if !a.r.recentUpdates.Retain(updateID) {
		return ErrUpdateExpired
	}
	return nil
}

// ReleaseUpdate handles cache release with two paths based on caller identity.
// Cache consumer (pluginName non-empty): acks the entry (FIFO validated),
// decrementing the pending consumer count. Does NOT decrement retain count.
// Non-consumer (pluginName empty): decrements API-level retain count only.
func (a *reactorAPIAdapter) ReleaseUpdate(updateID uint64, pluginName string) error {
	// If called by a plugin, ack the entry (decrements pending consumer count, FIFO validated).
	if pluginName != "" {
		if err := a.r.recentUpdates.Ack(updateID, pluginName); err != nil {
			return err
		}
		return nil
	}
	// Non-plugin caller: just decrement retain count
	if !a.r.recentUpdates.Release(updateID) {
		return ErrUpdateExpired
	}
	return nil
}

// ListUpdates returns all cached msg-ids (retained or non-expired).
func (a *reactorAPIAdapter) ListUpdates() []uint64 {
	return a.r.recentUpdates.List()
}

// RegisterCacheConsumer initializes tracking for a cache-consumer plugin.
// unordered=false: FIFO consumer (cumulative ack — existing behavior).
// unordered=true: per-entry ack only, no cumulative sweep. Required for
// consumers like bgp-rs that process entries out of global message ID order.
// The ordering is declared BEFORE the consumer is registered, and the order of
// these two calls is load-bearing. Each takes the cache lock on its own, so the
// other order leaves a window in which the consumer is registered and reads as
// FIFO, and one cumulative ack landing in that window evicts an entry this
// consumer has not handled. Marked-but-unregistered is the harmless half: the
// registration is what UnregisterConsumer and the walk key on.
func (a *reactorAPIAdapter) RegisterCacheConsumer(name string, unordered bool) {
	if unordered {
		a.r.recentUpdates.setConsumerUnordered(name)
	}
	a.r.recentUpdates.RegisterConsumer(name)
}

// UnregisterCacheConsumer removes a cache-consumer plugin and adjusts pending counts.
func (a *reactorAPIAdapter) UnregisterCacheConsumer(name string) {
	a.r.recentUpdates.UnregisterConsumer(name)
}

// applySendCommunityFilter suppresses community attributes not in the peer's send list.
// nil/empty SendCommunity means send all (default). "none" suppresses all.
// Individual types: "standard" (type 8), "large" (type 32), "extended" (type 16).
//
// The keywords are read by sendCommunitySuppression, which the precomputed
// per-peer path reads too, so this path and that one cannot disagree about what
// a keyword means.
func applySendCommunityFilter(dest *PeerSettings, mods *filterapi.ModAccumulator) {
	applySendCommunityMask(sendCommunitySuppression(dest.SendCommunity), mods)
}

// maxForwardDestinations caps how many destinations a single ForwardUpdatesDirect
// call may resolve. Prevents unbounded allocation under a buggy or malicious
// plugin. Default 4096 matches the typical upper bound on BGP peer count; well
// above practical multi-hundred-peer deployments. Exceeding the cap is an
// explicit error, not a silent truncation (rs-fastpath-3 rules/exact-or-reject).
// Override via `ze.fwd.dest.cap` for very-large deployments.
var _ = env.MustRegister(env.EnvEntry{
	Key: "ze.fwd.dest.cap", Type: "int", Default: "4096",
	Description: "Max destinations per Plugin.ForwardCached call (bounds per-call allocation)",
})
