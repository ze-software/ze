// Design: docs/architecture/api/process-protocol.md -- stored-route relay (egress-rail)
// RFC: standards/rfc/short/rfc7911.md -- Section 3, the Path Identifier prepended to an ADD-PATH NLRI
// Related: reactor_api_forward.go -- forwardUpdateCore, the single egress transform this reuses
// Related: reactor_api_forward_batch.go -- ForwardUpdatesDirect, the batch shape this mirrors
//
// RelayStoredRoute lets a plugin that holds routes as raw wire bytes (adj-rib-in)
// replay them to a newly-established peer through the SAME rail a live forward
// uses, instead of re-emitting them as "update hex ... add" announce commands.
//
// Why this exists: the announce rail prepends the local AS and THEN runs only the
// session's export filters, while the forward rail runs the full ordered egress
// steps (export policy plus the in-process role/OTC/community filters) and THEN
// prepends. One route, two transforms. A peer establishing while an UPDATE was in
// flight could therefore see a rewritten AS_PATH, a duplicate announce, or an OTC
// route that should have been suppressed. That was
// spec-fixit-bgp-egress-rail-divergence, closed 2026-08-14.

package reactor

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/source"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// Relay reconstruction failures. Each names the specific defect so a malformed
// stored route is greppable rather than an anonymous drop (ai/rules/cli.md).
//
// Reconstruction is not a detail that can be guessed. A stored AttrHex holds the
// WHOLE path-attribute section as received, MP_REACH/MP_UNREACH included, carrying
// every NLRI of the originating UPDATE rather than just this route's (assumption
// A-1 in the spec, verified against wireu.WireUpdate.Attrs). So the build strips
// attribute types 14/15, re-synthesizes a single-NLRI MP_REACH, and preserves the
// order of the surviving attributes -- see relay_payload.go.
//
// Every one of these fails the route CLOSED. A silent success that relayed
// nothing would look exactly like a working replay (ai/rules/evidence.md).
var (
	errRelayFamily     = errors.New("relay-stored-route: unknown address family")
	errRelayHex        = errors.New("relay-stored-route: stored route hex does not decode")
	errRelayTooLarge   = errors.New("relay-stored-route: stored route exceeds the maximum UPDATE size")
	errRelayAttrs      = errors.New("relay-stored-route: stored attribute block is malformed")
	errRelayNoSource   = routeSourceEnded("relay-stored-route: source peer is not established")
	errRelayBufferPool = errors.New("relay-stored-route: read buffer pool exhausted")
	errRelayNextHopLen = errors.New("relay-stored-route: ipv4 unicast next-hop is not 4 bytes")
	errRelayIncomplete = errors.New("relay-stored-route: replay incomplete, some routes were not relayed")

	// errRelayNLRIFraming refuses a route whose producer did not record how its
	// stored NLRI bytes are framed, when the source session negotiated ADD-PATH
	// for the family (RFC 7911).
	//
	// The reconstruction is tagged with the source peer's receive context so the
	// forward rail decodes attributes at the right ASN width, and that context
	// also declares the NLRI framing. RFC 7911 Section 3: "the NLRI encoding MUST
	// be extended by prepending the Path Identifier field, which is of four
	// octets". A stored prefix and a stored identifier-plus-prefix are both
	// well-formed byte strings, so the bytes cannot answer which one they are.
	// rpc.StoredRoute.NLRIFraming answers it, and its zero value says the producer
	// did not.
	//
	// Guessing is not available in either direction. Emitting a bare prefix under
	// an add-path context makes a destination that shares the context parse the
	// first four NLRI bytes as an identifier, which is a malformed UPDATE and a
	// session reset -- a peer-up replay would tear down the peer it is replaying
	// to. Inventing an identifier of 0 silently merges every path of the prefix
	// into one at the destination.
	//
	// After 2026-08-19 this reaches only a FORKED bgp-adj-rib-in built against the
	// rpc.StoredRoute that had no framing field: every in-tree producer records
	// it. A logged refusal loses one route; a corrupt frame loses the session.
	errRelayNLRIFraming = errors.New("relay-stored-route: stored NLRI framing is unrecorded under an add-path source")
)

// relaySource holds everything the relay needs about the peer a stored route was
// learned from. Resolved once per distinct source address per call.
//
// ok=false means the source peer is gone or not established. That fails the route
// CLOSED: without the source we cannot reproduce the egress transform a live
// forward would have applied (its AS_PATH prepend decision, RFC 4456 reflection
// rules and RFC 9234 role step all key off the source), and relaying under a
// zero-valued source would send the route with the WRONG transform rather than
// none at all.
type relaySource struct {
	addr       netip.Addr
	info       forwardSourceInfo
	ctxID      bgpctx.ContextID
	srcID      source.SourceID
	strAdr     string
	ok         bool
	generation uint64
	// receipt and metadata belong to one authenticated reconstruction, never
	// to the reusable source-session facts captured by newSourceReceiptFacts.
	receipt  uint64
	metadata map[string]any
}

// resolveRelaySource resolves the source peer's forwarding facts and receive
// encoding context under a single r.mu read.
//
// The context is load-bearing, and it is the source peer's receive context with
// ASN4 forced true. The stored attribute bytes went through the ingest
// reconciliation (collapseASPathFamily, session_read.go), so their AS_PATH is
// four-octet whatever the source session negotiated, while recvContextID still
// describes the wire that session reads. Labeling the reconstructed wire with
// the unmodified receive context would make every attribute-matching egress
// filter decode a four-octet AS_PATH at two octets. Everything else that
// context declares, the ADD-PATH map included, is preserved by the relabel.
func (a *reactorAPIAdapter) resolveRelaySource(srcAddr netip.Addr) relaySource {
	return a.resolveRelaySourceInInstance("", srcAddr)
}

func (a *reactorAPIAdapter) resolveRelaySourceInInstance(instance string, srcAddr netip.Addr) relaySource {
	out := relaySource{addr: srcAddr}
	a.r.mu.RLock()
	srcPeer, found := a.r.findPeerByAddrInInstance(instance, srcAddr)
	if found && srcPeer.State() == PeerStateEstablished {
		out = relaySourceForPeer(srcPeer, fwdContextIDWithASN4(srcPeer.recvContextID(), true), srcPeer.sessionAdvertisedLLGR())
	}
	a.r.mu.RUnlock()
	return out
}

// relaySourceForPeer captures one exact Peer's immutable forwarding facts.
// The caller supplies the original Session's receive encoding and LLGR offer;
// selecting another peer or session by address here would rebind its authority.
func relaySourceForPeer(srcPeer *Peer, contextID bgpctx.ContextID, llgrAdvertised bool) relaySource {
	out := relaySource{generation: srcPeer.forwardGeneration.Load(), ctxID: contextID}
	s := srcPeer.settingsSnapshot()
	out.addr = s.Address
	out.info = forwardSourceInfo{
		// Guarded: source may be a dynamic peer still resolving its ASN.
		isIBGP:         s.IsIBGP(),
		isRRClient:     s.RouteReflectorClient,
		remoteRouterID: srcPeer.RemoteRouterID(),
		globalLocalAS:  s.GlobalLocalAS,
		// Set on the same condition as relaySource.ok, so the facts stay
		// self-describing once they leave this struct for forwardUpdateCore.
		resolved: true,
		peer:     srcPeer,
	}
	// Filled for every source: the in-process egress filters and the
	// export chain's source-peer fields read it.
	out.info.filterInfo = filterapi.PeerFilterInfo{
		PeerOwner:    srcPeer.sourceOwner,
		ConnectionID: connectionIDOf(srcPeer.currentSession()),
		Address:      s.Address,
		PeerAS:       s.PeerAS,
		// Effective per-peer local AS, matching the forward path's src
		// filterInfo so no egress filter reads a silent zero.
		LocalAS:   s.LocalAS,
		Name:      s.Name,
		GroupName: s.GroupName,
		// The one IBGP rule, as the forward path's src fill carries it.
		IsIBGP:   out.info.isIBGP,
		RSClient: s.RSClient,
		// RFC 9494 Section 4.3: a rebuilt route carries no stale level,
		// so LLGREgressFilter recovers it from this flag and the stored
		// bytes (filterapi.MetaKeyRebuilt).
		LLGRAdvertised: llgrAdvertised,
	}
	out.srcID = srcPeer.SourceID()
	out.strAdr = srcPeer.addrString
	out.ok = forwardSourceCurrent(srcPeer, out.generation)
	return out
}

// RelayStoredRoute relays stored routes to one destination peer through the
// forward rail. Implements plugin.ReactorRelayCoordinator.
//
// Each route names the peer it was learned from, so the egress transform applied
// is the one that source implies: the same AS_PATH prepend, role/OTC step and
// export policy a live forward from that source would have run.
//
// An empty routes slice is a success no-op. A destination matching no
// established peer returns errNoPeersMatch without dispatching.
//
// sender is the AUTHORITY, gated on `send [ update ]`: every relayed route
// leaves as an UPDATE on the destination's wire, and both the destination and
// the route bytes come from the CALLER, so this rail could put a plugin's stored
// routes into a peer that never attached it.
func (a *reactorAPIAdapter) RelayStoredRoute(destination netip.Addr, routes []rpc.StoredRoute, sender plugin.Sender) error {
	return a.relayStoredRoutes(context.Background(), destination, routes, sender, nil)
}

// relayLiveRun offers stored routes of live sources to destination, in instance,
// for the pass replay names (policyReloadWalk). relayRetainedRun relays those of
// ended sources.
func (a *reactorAPIAdapter) relayLiveRun(instance string, destination netip.Addr, routes []rpc.StoredRoute, sender plugin.Sender, replay relayReplay) error {
	return a.relayStoredRoutesAsInInstance(context.Background(), instance, destination, routes, sender, nil, replay)
}

func (a *reactorAPIAdapter) relayStoredRoutes(ctx context.Context, destination netip.Addr, routes []rpc.StoredRoute, sender plugin.Sender, bound *boundForwardRequest) error {
	return a.relayStoredRoutesInInstance(ctx, "", destination, routes, sender, bound)
}

func (a *reactorAPIAdapter) relayStoredRoutesInInstance(ctx context.Context, instance string, destination netip.Addr, routes []rpc.StoredRoute, sender plugin.Sender, bound *boundForwardRequest) error {
	return a.relayStoredRoutesAsInInstance(ctx, instance, destination, routes, sender, bound, relayReplay{})
}

func (a *reactorAPIAdapter) relayStoredRoutesAsInInstance(ctx context.Context, instance string, destination netip.Addr, routes []rpc.StoredRoute, sender plugin.Sender, bound *boundForwardRequest, replay relayReplay) error {
	inst := canonicalInstance(instance)
	if err := requireBoundForwardContext(sender, bound); err != nil {
		return err
	}
	if len(routes) == 0 {
		if bound == nil {
			return nil
		}
	}
	origin := announceOrigin(sender)
	if !origin.sender.IsSet() {
		sendNoSenderDenied(peerTarget(destination), origin)
		return fmt.Errorf("%w: destination %s, send type %s", errSendNoSender, destination, origin.sendType)
	}

	// Resolve the destination once, reusing the batch resolver so this call
	// matches ForwardUpdatesDirect's semantics (Addr-based match, preserving
	// zone scope when specified).
	matchingPeers, err := a.relayDestinationPeersInInstance(inst, destination, sender, bound, permissionRoutes{routes: len(routes)})
	if err != nil {
		fwdLogger().Debug("relay-stored-route: destination did not resolve",
			"destination", destination, "routes", len(routes), "err", err)
		return err
	}

	// One destination, so the permission is all or nothing here.
	a.r.mu.RLock()
	permitted, refused := filterForwardPermittedPeers(matchingPeers, origin, permissionRoutes{routes: len(routes)})
	a.r.mu.RUnlock()
	if refused > 0 {
		return sendNotPermitted("destination "+destination.String(), origin)
	}
	return a.relayRoutesToPeersInInstance(ctx, inst, destination, permitted, routes, sender, bound, replay)
}

// relayReplay is what the engine adds to a stored relay. A refresh of a held
// advertisement (replayForwardInput) adds the sent receipt every announcement
// and withdrawal of the relay is fenced on, and the route metadata the first
// send's export policy read. A policy reload (replayNonSelectedRoutes) adds
// policyReload, and an interface or neighbor change (runExplicitReadvertisePass)
// adds readvertise. At most one of the two is set. The zero value is an ordinary
// relay, which is always written unless its route is marked
// StoredRoute.ValidationChange (relayKind).
type relayReplay struct {
	heldReceipt  uint64
	metadata     map[string]any
	plan         *replayForwardPlan
	refresh      *filterAllowance // that of a refresh offer, nil for every other relay
	policyReload bool
	readvertise  bool
}

// offersAgain reports whether err leaves the route of a refresh for a later offer.
// bgp-rib repeats that offer each second until the route is settled or its row is
// replaced, so it is no refusal to count and no failure to log.
func (replay *relayReplay) offersAgain(err error) bool {
	if replay.heldReceipt == 0 && replay.plan == nil {
		return false
	}
	return leftAlone(err)
}

// relayKind names the relay of route for its forward items. relayRunLen keeps
// routes of two kinds out of one item.
func (replay *relayReplay) relayKind(route *rpc.StoredRoute) fwdRelayKind {
	if replay.policyReload {
		return fwdRelayPolicyReload
	}
	if replay.readvertise {
		return fwdRelayReadvertise
	}
	if route.ValidationChange {
		return fwdRelayValidation
	}
	return fwdRelayStored
}

// relayAnswered reports whether err settles the relayed routes: the writer took
// them, or Ze decided against them. Every other error is a failed attempt.
func relayAnswered(err error) bool {
	if err == nil {
		return true
	}
	return errors.Is(err, errAllDestinationsSuppressed) || errors.Is(err, errForwardWithdrawn)
}

// relayRoutesToPeers relays routes to matchingPeers, which the caller resolved
// and checked against sender's send permission. destination names them in the
// log lines only: an address, or the selector a replay request carried. With a
// bound request the caller MUST have passed requireBoundForwardContext.
func (a *reactorAPIAdapter) relayRoutesToPeers(ctx context.Context, destination any, matchingPeers []*Peer, routes []rpc.StoredRoute, sender plugin.Sender, bound *boundForwardRequest, replay relayReplay) error {
	return a.relayRoutesToPeersInInstance(ctx, "", destination, matchingPeers, routes, sender, bound, replay)
}

func (a *reactorAPIAdapter) relayRoutesToPeersInInstance(ctx context.Context, instance string, destination any, matchingPeers []*Peer, routes []rpc.StoredRoute, sender plugin.Sender, bound *boundForwardRequest, replay relayReplay) error {
	inst := canonicalInstance(instance)
	if len(routes) == 0 {
		return nil
	}

	// A receipt is Session-wide. Resolving it is bounded by this call's routes
	// and creates neither a per-route authority cache nor an address fallback.
	// Reused across routes: scanAttrBlock replaces the contents each call, and
	// scratch avoids borrowing a second read-pool buffer alongside out so a
	// 1-slot pool can never deadlock itself.
	var spansBuf [16]relayAttrSpan
	spans := spansBuf[:0]
	var scratch relayBuildScratch
	waitedForPool := false

	var lastErr error
	relayed := 0
	eligible := 0

	for i := 0; i < len(routes); {
		route := &routes[i]

		// The routes this one reconstruction MAY coalesce: every leading route
		// that shares the source, family, attribute block, next hop and NLRI
		// framing, which is exactly the set the source could have sent in one
		// UPDATE. buildRelayUpdateWithScratch consumes as many of them as the message
		// ceiling allows and reports how many, so a run longer than one message
		// simply becomes the next iteration's run.
		run := relayRunLen(routes[i:])

		// Counted BEFORE the parse guard: a route dropped for an unparseable
		// source is still a route the caller asked us to relay, and leaving it
		// out of `eligible` made the completeness check below fail OPEN. The
		// whole run shares the source, so a guard below rejects all of it.
		eligible += run

		srcAddr, parseErr := netip.ParseAddr(route.SourcePeer)
		if parseErr != nil {
			var tb textbuf.Buffer
			reportPluginRequestRefusal(sender, "Ze refused to relay a stored route because its source peer was not a valid IP address.")
			fwdLogger().Error("relay-stored-route: unparseable source peer",
				"code", diagnostic.CodeDoctorPluginRequestRefused,
				"source", route.SourcePeer, "destination", destination,
				"family", route.Family, "err", parseErr)
			lastErr = errors.New(tb.Str("relay-stored-route: invalid source peer ").Quoted(route.SourcePeer).String())
			i += run
			continue
		}

		if relayUseOriginalRetirement(route) {
			if err := a.retireOriginalStoredRoute(ctx, matchingPeers, route, sender, bound); err != nil {
				lastErr = err
			} else {
				relayed += run
			}
			i += run
			continue
		}
		src, sourceErr := a.relaySourceForRequestInInstance(ctx, inst, srcAddr, route, sender, bound)
		if sourceErr != nil {
			for _, peer := range matchingPeers {
				if replay.offersAgain(sourceErr) {
					break
				}
				if peer.Settings().Address != srcAddr {
					peer.recordRefusal(forwardSourceMissing, run, refusalDetail{})
				}
			}
			lastErr = sourceErr
			i += run
			continue
		}
		if !src.ok {
			// Fail CLOSED. adj-rib-in drops a peer's routes when it goes down, so
			// this is the narrow race where the source left between the replay
			// snapshot and the relay. Sending under a zero-valued source would
			// apply the WRONG egress transform, which is worse than not sending:
			// the route is about to be withdrawn anyway.
			for _, peer := range matchingPeers {
				if peer.Settings().Address != srcAddr {
					peer.recordRefusal(forwardSourceMissing, run, refusalDetail{})
				}
			}
			fwdLogger().Warn("relay-stored-route: source peer not established, route not relayed",
				"code", codeDoctorBGPSessionDropped,
				"source", route.SourcePeer, "destination", destination, "family", route.Family)
			lastErr = errRelayNoSource
			i += run
			continue
		}
		if replay.heldReceipt != 0 || replay.plan != nil {
			// A refresh restates one held advertisement: its writes are fenced
			// on that receipt, and its export chain reads the metadata the
			// first send read.
			src.info.heldReceipt = replay.heldReceipt
			src.info.replayPlan = replay.plan
			src.info.refresh = replay.refresh
			src.metadata = replay.metadata
		}

		targets := relayOtherPeers(matchingPeers, src.info.peer)
		if len(targets) == 0 {
			eligible -= run
			i += run
			continue
		}
		var (
			update   *ReceivedUpdate
			updateID uint64
			consumed int
			needExt  bool
			buildErr error
		)
		for {
			update, updateID, consumed, needExt, buildErr = a.buildRelayUpdateWithScratch(routes[i:i+run], &src, &spans, &scratch)
			if !errors.Is(buildErr, errRelayBufferPool) {
				break
			}
			if !waitedForPool {
				waitedForPool = true
				fwdLogger().Info("relay-stored-route: waiting for read buffer pool",
					"source", route.SourcePeer, "destination", destination, "family", route.Family)
			}
			if waitErr := a.awaitRelayReadBuf(ctx, targets, &src, bound, needExt); waitErr != nil {
				buildErr = waitErr
				break
			}
		}
		if buildErr != nil {
			// The whole run is dropped, not just its first route. Every reason
			// buildRelayUpdateWithScratch refuses is read off the fields the run shares --
			// the family, the attribute block, the next hop, the framing -- so
			// the routes behind this one would each fail the same way. The one
			// size-derived refusal cannot fire for a run, because the fill loop
			// stops at the ceiling rather than overrunning it, and reports too
			// large only when a SINGLE route cannot be encoded.
			//
			// Nothing is withdrawn, unlike a route the forward rails refuse. The
			// stored record could not be read, so no decision excluded the route
			// from the peer (RFC 4271 Section 9.1.3), and a withdrawal built from
			// the same record could name another route.
			refusalClass := forwardRecoveryFailed
			if errors.Is(buildErr, errRelayNoSource) {
				refusalClass = forwardSourceMissing
			}
			for _, peer := range targets {
				peer.recordRefusal(refusalClass, run, refusalDetail{})
			}
			fwdLogger().Error("relay-stored-route: reconstruction failed",
				"code", codeDoctorBGPForwardSuppressed,
				"source", route.SourcePeer, "destination", destination,
				"family", route.Family, "routes", run, "err", buildErr)
			lastErr = buildErr
			if isRelayWaitAbort(buildErr) {
				break
			}
			i += run
			continue
		}
		if consumed < run {
			// Remaining routes of this run will be counted when the loop visits i+consumed.
			eligible -= run - consumed
		}

		// Drop the build-time retain LAST, and unconditionally. forwardUpdateCore
		// took one retain per dispatched peer and releases each from item.done
		// once the write completes, so this release is what evicts the entry --
		// returning the reconstruction buffer and every per-destination wire
		// variant adopted onto it -- exactly once. Deferred into a closure rather
		// than called inline so a panic inside forwardUpdateCore cannot strand the
		// entry (and its pooled buffer) until the 5-minute safety valve.
		fwdErr := func() error {
			defer a.r.recentUpdates.Release(updateID)
			src.info.sender = sender
			src.info.initialUpdate = routes[i].InitialUpdate
			src.info.relay = replay.relayKind(&routes[i])
			if bound != nil {
				stage, stageErr := bound.stage(src.receipt, routes[i].SourcePolicyEpoch)
				if stageErr != nil {
					if replay.offersAgain(stageErr) {
						return stageErr
					}
					for _, peer := range targets {
						peer.recordRefusal(forwardRecoveryFailed, consumed, refusalDetail{})
					}
					return stageErr
				}
				defer stage.release()
				src.info.bound = stage
			}
			return a.forwardUpdateCore(update, updateID, targets, src.info)
		}()
		if relayAnswered(fwdErr) {
			for _, peer := range targets {
				peer.noteRelayed(sender, routes[i:i+consumed])
			}
		}

		// A route the destination's egress policy suppressed is NOT a failure:
		// RFC 7947 community policy, RFC 4456 reflection rules and the RFC 9234
		// role step all skip the peer, and counting that as a drop made ONE
		// correctly-suppressed route fail the whole replay -- the common case on a
		// route server, leaving bgp-rs to skip its delta convergence loop.
		//
		// It is matched by its OWN sentinel, not by "nothing was dispatched".
		// forwardUpdateCore reaches zero dispatches for failures too (EBGP wire
		// build, read-buffer exhaustion, body build, a stopped pool), and treating
		// those as handled would hide exactly the load-dependent drops this spec
		// exists to surface.
		switch {
		case fwdErr == nil:
			relayed += consumed
		case errors.Is(fwdErr, errAllDestinationsSuppressed):
			relayed += consumed // handled: egress policy decided this peer gets nothing
			fwdLogger().Debug("relay-stored-route: suppressed for destination",
				"source", route.SourcePeer, "destination", destination,
				"family", route.Family, "routes", consumed)
		case errors.Is(fwdErr, errForwardWithdrawn):
			// Settled, not dropped: the same bytes would be refused again, and the
			// withdrawal that took their place is on its way. Reporting an
			// incomplete replay would make its owner send the route again forever.
			// It is no silent success either: the refusal is counted on the peer,
			// so `show doctor` reports it, and the step that refused it logged a
			// warning with the cause. A second warning for each chunk would only
			// repeat that one. A source that ended meanwhile is no refusal, and
			// nothing is counted or logged for it (forwardOvertaken).
			relayed += consumed
			fwdLogger().Debug("relay-stored-route: route not announced, any earlier version is withdrawn",
				"source", route.SourcePeer, "destination", destination,
				"family", route.Family, "routes", consumed, "err", fwdErr)
		case errors.Is(fwdErr, errRelayBufferPool):
			if !waitedForPool {
				waitedForPool = true
				fwdLogger().Info("relay-stored-route: waiting for read buffer pool",
					"source", route.SourcePeer, "destination", destination, "family", route.Family)
			}
			if waitErr := a.awaitRelayReadBuf(ctx, targets, &src, bound, needExt); waitErr != nil {
				fwdLogger().Error("relay-stored-route: forward failed",
					"code", codeDoctorBGPForwardSuppressed,
					"source", route.SourcePeer, "destination", destination,
					"family", route.Family, "routes", consumed, "err", waitErr)
				lastErr = waitErr
				break
			}
			eligible -= consumed
			continue
		case replay.offersAgain(fwdErr):
			lastErr = fwdErr
		default:
			fwdLogger().Error("relay-stored-route: forward failed",
				"code", codeDoctorBGPForwardSuppressed,
				"source", route.SourcePeer, "destination", destination,
				"family", route.Family, "routes", consumed, "err", fwdErr)
			lastErr = fwdErr
		}
		if isRelayWaitAbort(lastErr) {
			break
		}
		i += consumed
	}

	// A partial relay is NOT a success.
	//
	// Note what this does and does not buy: bgp-rs sends End-of-RIB on BOTH its
	// success and failure paths (rs/server_handlers.go, "Always send EOR when
	// replay terminates"), so an error here does NOT stop the peer being told its
	// table is complete. What it does do is return the failed operation
	// and skip bgp-rs's delta-convergence loop. Reporting it remains right --
	// silence would leave a partial replay indistinguishable from a whole one --
	// but the EOR-suppression that would make it fully fail-closed lives in
	// bgp-rs and is not this function's to give.
	if relayed < eligible {
		if lastErr == nil {
			reportEngineDefect("stored route replay accounting", "Ze could not account for every eligible stored route after replay and had no recorded refusal cause.")
			lastErr = errRelayIncomplete
		}
		if replay.offersAgain(lastErr) {
			return lastErr
		}
		fwdLogger().Info("relay-stored-route: incomplete replay",
			"destination", destination, "relayed", relayed, "eligible", eligible, "err", lastErr)
		return lastErr
	}
	return nil
}

// relayRunLen reports how many leading routes share everything a single UPDATE
// must state once: the source, the family, the attribute block, the next hop and
// the NLRI framing. Those are precisely the fields writeRelayPayload emits
// outside the NLRI section, so a run is a set of prefixes one message can carry.
//
// PathID is deliberately NOT part of the key. RFC 7911 Section 3 puts the
// identifier in front of each NLRI, inside the section, so paths with different
// identifiers still share one message.
func relayRunLen(routes []rpc.StoredRoute) int {
	first := &routes[0]
	if first.Withdraw {
		if first.SourceOwner != 0 {
			return 1
		}
	}
	n := 1
	for n < len(routes) {
		if !relaySameRun(first, &routes[n]) {
			break
		}
		n++
	}
	return n
}

// relaySameRun reports whether two stored routes agree on everything one
// relayed UPDATE and its forward item state once (relayRunLen).
func relaySameRun(a, b *rpc.StoredRoute) bool {
	return a.SourceOwner == b.SourceOwner &&
		a.SourceReceipt == b.SourceReceipt &&
		a.SourceConnectionID == b.SourceConnectionID &&
		a.SourcePeer == b.SourcePeer &&
		a.Family == b.Family &&
		a.NLRIFraming == b.NLRIFraming &&
		a.NextHopHex == b.NextHopHex &&
		a.MsgID == b.MsgID &&
		a.SourcePolicyEpoch == b.SourcePolicyEpoch &&
		a.Withdraw == b.Withdraw &&
		a.InitialUpdate == b.InitialUpdate &&
		a.ValidationChange == b.ValidationChange &&
		a.AttrHex == b.AttrHex
}

// relayRebuiltMeta is the ordinary stored-relay metadata. Selected operations
// provide their validated stale projection before reconstruction instead.
// These maps MUST NOT be written: egress and sent-event consumers only read.
var relayRebuiltMeta = map[string]any{filterapi.MetaKeyRebuilt: true}

// relayBuildScratch holds caller-scoped decode/compaction storage for
// buildRelayUpdateWithScratch so reconstruction consumes only ONE read-pool
// buffer (the output WireUpdate buffer) instead of two. That prevents a 1-slot
// read pool from deadlocking against itself during peer-up replay.
type relayBuildScratch struct {
	std [message.MaxMsgLen]byte
	ext []byte
}

func (s *relayBuildScratch) buf(extended bool) []byte {
	if !extended {
		return s.std[:]
	}
	if len(s.ext) < message.ExtMsgLen {
		s.ext = make([]byte, message.ExtMsgLen)
	}
	return s.ext
}

// awaitRelayReadBuf blocks peer-up replay until the needed read-buffer pool can
// lend a buffer, or until the caller context, reactor, bound plugin owner,
// source peer, or every destination target stops. A source the bound process
// retains has not stopped when its session ended. Mirrors Session.awaitReadBuffer
// by subscribing to pool.freed() before probing Get so no concurrent Return can
// be missed.
func (a *reactorAPIAdapter) awaitRelayReadBuf(ctx context.Context, targets []*Peer, src *relaySource, bound *boundForwardRequest, extended bool) error {
	pool := bufMuxStd
	if extended {
		pool = bufMuxExt
	}
	var rctx context.Context
	if a.r != nil {
		a.r.mu.RLock()
		stopping := a.r.stopping
		rctx = a.r.ctx
		a.r.mu.RUnlock()
		if stopping {
			return context.Canceled
		}
	}
	var rDone <-chan struct{}
	if rctx != nil {
		rDone = rctx.Done()
	}

	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if rctx != nil {
			if err := rctx.Err(); err != nil {
				return err
			}
		}
		if a.r != nil {
			a.r.mu.RLock()
			stopping := a.r.stopping
			a.r.mu.RUnlock()
			if stopping {
				return context.Canceled
			}
		}
		if bound != nil {
			if err := bound.owner.Current(); err != nil {
				return err
			}
		}
		if src.info.peer != nil && !forwardSourceCurrent(src.info.peer, src.generation) {
			if _, err := a.retainedColdRelaySource(src, bound); err != nil {
				return errRelayNoSource
			}
		}
		if !anyRelayTargetLive(targets) {
			return ErrNotConnected
		}

		// Subscribe before Get so a Return between Get and select wakes us.
		freed := pool.freed()
		if probe := pool.Get(); probe.Buf != nil {
			pool.Return(probe)
			return nil
		}

		var clk clock.Clock = clock.RealClock{}
		if a.r != nil {
			if a.r.clock != nil {
				clk = a.r.clock
			}
		}
		timer := clk.NewTimer(readBufferRecheck)

		select {
		case <-freed:
			timer.Stop()
		case <-timer.C():
			timer.Stop()
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-rDone:
			timer.Stop()
			return rctx.Err()
		}
	}
}

func anyRelayTargetLive(targets []*Peer) bool {
	for _, peer := range targets {
		if peer.State() == PeerStateEstablished {
			return true
		}
	}
	return false
}

func isRelayWaitAbort(err error) bool {
	return errors.Is(err, context.Canceled) ||
		errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, ErrNotConnected)
}

func (a *reactorAPIAdapter) buildRelayUpdate(routes []rpc.StoredRoute, src *relaySource, spans *[]relayAttrSpan) (*ReceivedUpdate, uint64, int, error) {
	var scratch relayBuildScratch
	update, id, consumed, _, err := a.buildRelayUpdateWithScratch(routes, src, spans, &scratch)
	return update, id, consumed, err
}

// buildRelayUpdateWithScratch reconstructs the received-shape update that forwardUpdateCore
// consumes from a route stored as raw wire bytes, and registers it in the recent
// UPDATE cache so its backing buffers have the SAME single owner a genuinely
// received UPDATE has.
//
// Returns the update and the cache id holding one build-time retain. The caller
// MUST Release that id after forwardUpdateCore returns, whatever the outcome.
//
// Buffer ownership is the reason this goes through the cache rather than owning a
// buffer directly: forwardUpdateCore hands the reconstructed wire to per-peer
// worker goroutines that write asynchronously, and may adopt further pool handles
// onto the entry for per-destination variants (adoptFwdHandle). recent_cache's
// evictLocked is the one place that returns all of them, exactly once. Inventing
// a second refcount here would duplicate that contract and risk returning a
// buffer still aliased by an in-flight write.
func (a *reactorAPIAdapter) buildRelayUpdateWithScratch(routes []rpc.StoredRoute, src *relaySource, spans *[]relayAttrSpan, scratch *relayBuildScratch) (*ReceivedUpdate, uint64, int, bool, error) {
	// Every field read here outside the NLRI section is shared by the whole run,
	// which is what relayRunLen guarantees, so the first route states them all.
	route := &routes[0]
	fam, known := family.LookupFamily(route.Family)
	if !known {
		return nil, 0, 0, false, errRelayFamily
	}

	// The reconstruction is emitted under the source's relabeled receive
	// context, whose ADD-PATH map is the source peer's own, so it must carry the
	// framing that context declares. fwdReencodeNLRIs converts
	// it per destination afterwards, in both directions, exactly as it does for a
	// live forward -- so there is one framing decision here and none below.
	srcAddPath := false
	srcExtMsg := false
	if srcCtx := bgpctx.Registry.Get(src.ctxID); srcCtx != nil {
		srcAddPath = srcCtx.AddPath(fam)
		srcExtMsg = srcCtx.ExtendedMessage()
	}
	// RFC 7911 Section 3: an ADD-PATH session prepends a four-octet Path
	// Identifier to every NLRI. Written unconditionally when the context declares
	// ADD-PATH, identifier 0 included -- the RFC reserves no value, and a
	// non-zero-only rule would drop a legal path.
	//
	// A context that declares none needs no decision: the stored bytes carry no
	// identifier under either framing.
	pathIDLen := 0
	if srcAddPath {
		switch route.NLRIFraming {
		case rpc.NLRIFramingPrefixOnly:
			pathIDLen = relayPathIDLen
		case rpc.NLRIFramingSourceWire:
			// The bytes already carry the source's framing, identifiers included.
		case rpc.NLRIFramingUnrecorded:
			return nil, 0, 0, false, errRelayNLRIFraming
		default:
			// Plugin framing codes form an open set; refuse unknown values before touching a buffer.
			return nil, 0, 0, false, errRelayNLRIFraming
		}
	}
	if route.Withdraw {
		return a.buildRelayWithdrawal(route, src, fam, pathIDLen)
	}

	const stdBodyMax = message.MaxMsgLen - message.HeaderLen

	attrLen := hex.DecodedLen(len(route.AttrHex))
	nhLen := hex.DecodedLen(len(route.NextHopHex))
	firstNLRILen := hex.DecodedLen(len(route.NLRIHex))
	if firstNLRILen == 0 || (nhLen == 0 && fam.NeedsNextHop()) {
		return nil, 0, 0, false, errRelayHex
	}
	if len(route.NextHopHex)%2 != 0 {
		return nil, 0, 0, false, errRelayHex
	}
	if nhLen > maxNextHopLen {
		if fam == family.IPv4Unicast {
			return nil, 0, 0, false, errRelayNextHopLen
		}
		return nil, 0, 0, false, errRelayTooLarge
	}
	var nextHopBuf [maxNextHopLen]byte
	nextHop := nextHopBuf[:nhLen]
	// hex.Decode does not leak src, so the []byte conversions are elided by the
	// compiler ("zero-copy string->[]byte conversion") and cost nothing per
	// route. A hand-rolled decoder was tried here and reverted: it was premised
	// on an allocation that measurement showed does not happen.
	if _, err := hex.Decode(nextHop, []byte(route.NextHopHex)); err != nil {
		return nil, 0, 0, false, errRelayHex
	}

	// Decode the stored attribute block and NLRI run into the caller-scoped
	// scratch buffer so reconstruction borrows only ONE read-pool slot (out)
	// rather than two. Compacting surviving attributes in place after
	// scanAttrBlock strips MP_REACH/MP_UNREACH first, leaving the rest of the
	// 4K scratch buffer free for the contiguous NLRI region.
	//
	// Coalescing also respects the source's negotiated message limit: a standard
	// 4K source never sent an UPDATE body above stdBodyMax, so capping coalescing
	// there keeps output in bufMuxStd. If an extended source cannot allocate any
	// 64K block under the current shared budget and attributes fit in 4K, cap
	// coalescing at stdBodyMax so replay degrades cleanly to 4K frames.
	attrsNeedExt := attrLen > message.MaxMsgLen
	coalesceMax := stdBodyMax
	wantExt := attrsNeedExt
	if srcExtMsg {
		extAlloc, _ := bufMuxExt.Stats()
		if attrsNeedExt || extAlloc > 0 || bufMuxExt.lendable() > 0 {
			coalesceMax = maxUpdateBodyLen
			if !wantExt {
				runNLRILen := 0
				for i := range routes {
					runNLRILen += pathIDLen + hex.DecodedLen(len(routes[i].NLRIHex))
					if runNLRILen > stdBodyMax {
						wantExt = true
						break
					}
				}
			}
		}
	}
	scratchSlice := scratch.buf(wantExt)
	if attrLen > len(scratchSlice) {
		return nil, 0, 0, false, errRelayTooLarge
	}
	attrs := scratchSlice[:attrLen]
	if _, err := hex.Decode(attrs, []byte(route.AttrHex)); err != nil {
		return nil, 0, 0, false, errRelayHex
	}

	scanned, ok := scanAttrBlock(*spans, attrs)
	*spans = scanned
	if !ok {
		return nil, 0, 0, false, errRelayAttrs
	}

	if len(nextHop) == 0 && !fam.NeedsNextHop() {
		if fsNH := relayFlowSpecNextHop(attrs, fam); len(fsNH) > 0 {
			nextHop = nextHopBuf[:copy(nextHopBuf[:], fsNH)]
		}
	}

	needNextHop := relayNeedsNextHopAttr(scanned, fam)
	// The stored next hop belongs to this route. A mixed received UPDATE can
	// also carry a legacy NEXT_HOP belonging to a different IPv4 announcement.
	// Four-octet IPv4 next hops use legacy framing. RFC 8950 Section 3
	// permits 16/32-octet IPv6 next hops for this family, which MUST remain
	// in MP_REACH. The source context must carry that negotiated pair.
	if fam == family.IPv4Unicast {
		switch len(nextHop) {
		case 4:
			if _, _, value, found := attribute.AttrFind(attrs, attribute.AttrNextHop); found {
				if len(value) != 4 {
					return nil, 0, 0, false, errRelayNextHopLen
				}
				copy(value, nextHop)
			}
		case 16, 32:
			ctx := bgpctx.Registry.Get(src.ctxID)
			if ctx == nil || ctx.ExtendedNextHopFor(fam) != family.AFIIPv6 {
				return nil, 0, 0, false, errRelayNextHopLen
			}
		default:
			return nil, 0, 0, false, errRelayNextHopLen
		}
	}

	// Compact surviving attributes in place so stripped MP_REACH/MP_UNREACH
	// bytes do not eat the NLRI region. Zero-length spans are retained at their
	// original positions so writeRelayPayload still slots a re-added legacy
	// NEXT_HOP where the source's MP_REACH stood.
	legacyIPv4 := fam == family.IPv4Unicast && len(nextHop) == 4
	keptAttrLen := 0
	for idx := range scanned {
		s := scanned[idx]
		if isRelayStrippedAttr(s.code, legacyIPv4) {
			scanned[idx] = relayAttrSpan{code: s.code, start: keptAttrLen, end: keptAttrLen}
			continue
		}
		n := s.end - s.start
		if keptAttrLen != s.start {
			copy(scratchSlice[keptAttrLen:keptAttrLen+n], attrs[s.start:s.end])
		}
		scanned[idx] = relayAttrSpan{code: s.code, start: keptAttrLen, end: keptAttrLen + n}
		keptAttrLen += n
	}
	// If a single route's surviving attributes plus its first NLRI still exceed
	// a 4K scratch buffer, upgrade once to the 64K scratch slice before
	// declaring it too large. Only the FIRST element has to fit: a run longer
	// than one message stops in the fill loop below and resumes on the next
	// iteration.
	if keptAttrLen+pathIDLen+firstNLRILen > len(scratchSlice) {
		if len(scratchSlice) < message.ExtMsgLen {
			extSlice := scratch.buf(true)
			copy(extSlice[:keptAttrLen], scratchSlice[:keptAttrLen])
			scratchSlice = extSlice
		}
		if keptAttrLen+pathIDLen+firstNLRILen > len(scratchSlice) {
			return nil, 0, 0, false, errRelayTooLarge
		}
	}
	attrs = scratchSlice[:keptAttrLen]
	nlriRegion := scratchSlice[keptAttrLen:]

	// Fill the NLRI section with as much of the run as this UPDATE can carry.
	// relayPayloadLen is asked before each element is accepted, so the message
	// ceiling is a STOP rather than a refusal: the run resumes in the next
	// reconstruction. That is what puts the replayed stream back into the
	// message shape the source sent, and it is the whole point of coalescing --
	// an egress policy that overflows the rebuilt message must overflow it on
	// this rail exactly as it does on the live forward.
	nlriLen := 0
	size := 0
	consumed := 0
	for i := range routes {
		elemLen := pathIDLen + hex.DecodedLen(len(routes[i].NLRIHex))
		if elemLen == pathIDLen {
			// An element with no NLRI bytes. Refused outright as the first
			// route, and it stops the run otherwise.
			break
		}
		if nlriLen+elemLen > len(nlriRegion) {
			break
		}
		elem := nlriRegion[nlriLen : nlriLen+elemLen]
		if _, err := hex.Decode(elem[pathIDLen:], []byte(routes[i].NLRIHex)); err != nil {
			if consumed == 0 {
				return nil, 0, 0, false, errRelayHex
			}
			break
		}
		if pathIDLen != 0 {
			binary.BigEndian.PutUint32(elem, routes[i].PathID)
		}
		trialSize, fits := relayPayloadLen(scanned, nextHop, nlriRegion[:nlriLen+elemLen], fam, needNextHop)
		if !fits {
			if consumed == 0 {
				return nil, 0, 0, false, errRelayTooLarge
			}
			break
		}
		if consumed > 0 && trialSize > coalesceMax {
			break
		}
		nlriLen += elemLen
		size = trialSize
		consumed++
	}
	if consumed == 0 {
		return nil, 0, 0, false, errRelayHex
	}
	nlri := nlriRegion[:nlriLen]

	// The reconstruction buffer is NOT returned here: it backs the WireUpdate for
	// the whole forward, including asynchronous per-peer writes, and is returned
	// when the cache evicts the entry.
	needExtOut := size > stdBodyMax
	out := getReadBuf(needExtOut)
	if out.Buf == nil {
		return nil, 0, 0, needExtOut, errRelayBufferPool
	}
	if size > len(out.Buf) {
		returnReadBuffer(out)
		return nil, 0, 0, false, errRelayTooLarge
	}
	n := writeRelayPayload(out.Buf, 0, scanned, attrs, nextHop, nlri, fam, needNextHop)

	metadata := src.metadata
	if metadata == nil {
		metadata = relayRebuiltMeta
	}
	var sourceOwner uint64
	if src.info.peer != nil {
		sourceOwner = src.info.peer.sourceOwner
	}
	rebuilt := &rebuiltReceivedUpdate{
		SourceOwner:        sourceOwner,
		poolBuf:            out,
		SourcePeerIP:       src.addr,
		receivedPeer:       src.info.peer,
		receivedGeneration: src.generation,
		SourcePolicyEpoch:  route.SourcePolicyEpoch,
		SourceReceipt:      src.receipt,
		// The forward path threads this into fwdItem.sourcePeerStr for the sent
		// event callback; the peer's cached string avoids a per-route allocation.
		SourcePeerStr:    src.strAdr,
		validationReplay: true,
		validationMsgID:  route.MsgID,
		ReceivedAt:       a.r.clock.Now(),
		// Ordinary relay Meta is the shared read-only relayRebuiltMeta; a
		// selected reconstruction supplies its validated stale projection
		// before publication. Other ingress
		// annotations a live UPDATE carries (meta["src-role"], meta["stale"]) are
		// not stored alongside the route, so no ingress step's answer is here,
		// and the filterapi.MetaKeyRebuilt key says so. An egress filter that
		// needs one of those facts recovers it rather than reading the absence
		// as "no".
		//
		// RFC 9494 Section 4.3: a stored route received with LLGR_STALE is not
		// fresh. LLGREgressFilter (gr_egress.go advertisedStaleLevel) recovers its
		// stale level with the ingress step's own predicate over the source's
		// LLGRAdvertised (resolveRelaySource) and these bytes.
		//
		// RFC 9234 role handling suppresses correctly here because the ingress
		// filter stamps OTC into the WIRE bytes before the route is stored, so
		// the wire-bytes egress rule (role/otc.go checkOTCEgress) sees it on the
		// reconstruction without needing meta. The meta-based Gao-Rexford
		// safety net in OTCEgressFilter recovers our role for the source peer
		// from config when meta lacks src-role (resolveSrcRole, role/otc.go),
		// which is an exact recovery because the ingress filter only ever copied
		// it out of the same config field. So a Meta without src-role does not
		// weaken the leak guard. Proven by
		// TestOTCEgressSuppressProviderLearnedWithoutMeta.
		Meta: metadata,
	}
	ru := &rebuilt.ReceivedUpdate
	// The stored bytes carry the four-octet AS path the ingest reconciliation
	// produced, so the wire must carry the relabeled context resolveRelaySource
	// built or every attribute-matching egress filter decodes AS_PATH at the
	// wrong ASN width.
	wireu.InitWireUpdate(&rebuilt.wire, out.Buf[:n], src.ctxID)
	updateID := nextMsgID()
	rebuilt.wire.SetMessageID(updateID)
	rebuilt.wire.SetSourceID(src.srcID)
	rebuilt.wire.SetSourceReceipt(src.receipt)
	rebuilt.wire.SetSourceOwner(sourceOwner)
	ru.WireUpdate = &rebuilt.wire

	// Add -> retainN -> Activate mirrors the received-UPDATE lifecycle with no
	// plugin consumers: Activate(id, 0) clears the pending flag while the
	// build-time retain keeps the entry alive, so a cache-consumer's cumulative
	// ack can pass over this entry without evicting a buffer still in flight
	// (ackEntryLocked only evicts at zero TOTAL consumers).
	a.r.recentUpdates.Add(ru)
	a.r.recentUpdates.retainN(updateID, 1)
	a.r.recentUpdates.Activate(updateID, 0)

	return ru, updateID, consumed, needExtOut, nil
}

// relayUseOriginalRetirement reports whether a stored withdrawal retires an
// acknowledged SENT slot directly via retireOriginalStoredRoute rather than
// flowing through buildRelayWithdrawal and the receive-validation gate.
// When receive validation or mandatory FlowSpec authorization is active and
// the route still carries a live original source receipt, the withdrawal MUST
// pass through forwardValidationWire so a stale removal cannot withdraw a
// currently eligible path and ADD-PATH preserves the advertised identifier.
func relayUseOriginalRetirement(route *rpc.StoredRoute) bool {
	if !route.Withdraw {
		return false
	}
	if route.SourceOwner == 0 {
		return false
	}
	if route.SourceReceipt == 0 {
		return true
	}
	fam, known := family.LookupFamily(route.Family)
	validationActive := ribevents.ValidationEnabled()
	if known {
		if ribevents.IsFlowSpec(fam) {
			validationActive = true
		}
	}
	if !validationActive {
		return true
	}
	source := sourceReceipts.recoverySource(route.SourceReceipt, route.SourceOwner)
	if !source.ok {
		return true
	}
	return !forwardSourceCurrent(source.info.peer, source.generation)
}

// buildRelayWithdrawal carries a removed validation path through the same
// source identity and ADD-PATH regeneration as its former advertisement.
func (a *reactorAPIAdapter) buildRelayWithdrawal(route *rpc.StoredRoute, src *relaySource, fam family.Family, pathIDLen int) (*ReceivedUpdate, uint64, int, bool, error) {
	nlriLen := pathIDLen + hex.DecodedLen(len(route.NLRIHex))
	if nlriLen == pathIDLen {
		return nil, 0, 0, false, errRelayHex
	}
	size := 4 + nlriLen
	if fam != family.IPv4Unicast {
		size += attrHeaderLen(3+nlriLen) + 3
	}
	if size > maxUpdateBody {
		return nil, 0, 0, false, errRelayTooLarge
	}
	needExtOut := size > message.MaxMsgLen-message.HeaderLen
	out := getReadBuf(needExtOut)
	if out.Buf == nil {
		return nil, 0, 0, needExtOut, errRelayBufferPool
	}
	buf := out.Buf[:size]
	clear(buf[:4])
	off := 2
	if fam == family.IPv4Unicast {
		binary.BigEndian.PutUint16(buf[:2], uint16(nlriLen))
		binary.BigEndian.PutUint16(buf[2+nlriLen:4+nlriLen], 0)
	} else {
		binary.BigEndian.PutUint16(buf[2:4], uint16(size-4))
		off = 4
		off += writeAttrHeader(buf, off, byte(attribute.FlagOptional), attribute.AttrMPUnreachNLRI, 3+nlriLen)
		binary.BigEndian.PutUint16(buf[off:off+2], uint16(fam.AFI))
		buf[off+2] = byte(fam.SAFI)
		off += 3
	}
	if pathIDLen != 0 {
		binary.BigEndian.PutUint32(buf[off:off+4], route.PathID)
		off += 4
	}
	if _, err := hex.Decode(buf[off:off+nlriLen-pathIDLen], []byte(route.NLRIHex)); err != nil {
		returnReadBuffer(out)
		return nil, 0, 0, false, errRelayHex
	}
	var sourceOwner uint64
	if src.info.peer != nil {
		sourceOwner = src.info.peer.sourceOwner
	}
	rebuilt := &rebuiltReceivedUpdate{
		SourceOwner:        sourceOwner,
		poolBuf:            out,
		SourcePeerIP:       src.addr,
		SourcePeerStr:      src.strAdr,
		receivedPeer:       src.info.peer,
		receivedGeneration: src.generation,
		SourcePolicyEpoch:  route.SourcePolicyEpoch,
		SourceReceipt:      src.receipt,
		ReceivedAt:         a.r.clock.Now(),
		validationReplay:   true,
		validationMsgID:    route.MsgID,
	}
	update := &rebuilt.ReceivedUpdate
	wireu.InitWireUpdate(&rebuilt.wire, buf, src.ctxID)
	updateID := nextMsgID()
	rebuilt.wire.SetMessageID(updateID)
	rebuilt.wire.SetSourceID(src.srcID)
	rebuilt.wire.SetSourceReceipt(src.receipt)
	rebuilt.wire.SetSourceOwner(sourceOwner)
	update.WireUpdate = &rebuilt.wire
	a.r.recentUpdates.Add(update)
	a.r.recentUpdates.retainN(updateID, 1)
	a.r.recentUpdates.Activate(updateID, 0)
	return update, updateID, 1, needExtOut, nil
}

// relayFlowSpecNextHop returns the next-hop field of the stored MP_REACH_NLRI
// for a FlowSpec route, or nil when the block holds none for fam.
//
// A FlowSpec route is stored by the selecting RIB, whose path block keeps the
// received MP_REACH_NLRI (ribevents.FlowSpecPath) and whose callers send no
// separate next hop. Reconstruction must still put the received field back:
// draft-simpson-idr-flowspec-redirect-02 Section 3 sends redirected packets
// "towards the IPv4 or IPv6 address specified in the 'Network Address of
// Next-Hop' field of the associated MP_REACH_NLRI", so an empty field voids the
// route's redirect action before forwardUpdateCore decides it. Every other
// FlowSpec field is cleared there (applyNextHopFamily, RFC 8955 Section 4).
//
// The slice aliases attrs, which outlives the payload write that copies it.
//
//	+0 AFI(2) +2 SAFI(1) +3 NHLen(1) +4 NH(NHLen) ...
func relayFlowSpecNextHop(attrs []byte, fam family.Family) []byte {
	_, _, value, found := attribute.AttrFind(attrs, attribute.AttrMPReachNLRI)
	if !found {
		return nil
	}
	if len(value) < 4 {
		return nil
	}
	if family.AFI(binary.BigEndian.Uint16(value)) != fam.AFI {
		return nil
	}
	if family.SAFI(value[2]) != fam.SAFI {
		return nil
	}
	end := 4 + int(value[3])
	if end > len(value) {
		return nil
	}
	return value[4:end]
}
