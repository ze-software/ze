// Design: docs/architecture/core-design.md -- Batch update forwarding and dedup
// Related: reactor_api_forward.go -- single-update forwarding
// Related: ended_source_withdrawal.go -- the withdrawals of an UPDATE whose source ended

package reactor

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var maxForwardDestinations = env.GetInt("ze.fwd.dest.cap", 4096)

// errNoDestinations is returned by ForwardUpdatesDirect when the caller
// supplies an empty (or entirely invalid) destination list. Callers that
// intend "no forward" must use Plugin.ReleaseCached instead; an empty
// destination list is NOT interpreted as a wildcard. The error is
// unexported -- it reaches external plugins only as the string form
// through the RPC boundary.
var errNoDestinations = errors.New("forward-cached: empty destination list (use ReleaseCached to ack without forward)")
var errNoPeersMatch = errors.New("forward-cached: no established peers match destinations")

// ForwardUpdatesDirect forwards cached UPDATEs to an explicit destination list,
// bypassing the text-command tokenise path used by ForwardUpdate. rs-fastpath-3:
// this is the reactor-owned primitive exposed via the SDK's Plugin.ForwardCached.
//
// For each updateID the engine:
//  1. Looks up the cached entry (missing ids log a BUG warning and continue).
//  2. Runs the same per-destination loop as ForwardUpdate via a shared
//     selector parsed ONCE per call (egress filter chain, EBGP wire cache,
//     copy-on-modify via Outgoing Peer Pool -- all unchanged).
//  3. Acks the entry for pluginName so the cache-consumer contract is
//     maintained (FIFO or unordered per consumer registration).
//
// Destinations are peer addresses. Port 0 matches any peer instance with the
// same address (rs plugin default); non-zero port entries dedup to address
// only today -- matching is Addr-based, so multi-port instances of the same
// address all match. Source-peer exclusion happens inside ForwardUpdate.
//
// Duplicate IDs are collapsed before dispatch; the API accepts any order.
// Empty destinations return errNoDestinations without dispatching: this
// prevents an accidental wildcard broadcast when a caller passes the empty
// slice or when every supplied entry is malformed. A refused batch still acks
// every id for pluginName -- refusing to forward is not refusing to own the
// entries the caller took delivery of.
//
// Empty updateIDs is a success no-op (returns nil without dispatching).
// Non-empty updateIDs with every id missing returns the last per-id lookup
// error. At least one id processed returns nil (per-id dispatch failures
// are logged and do not fail the batch).
//
// sender is the AUTHORITY, gated on `send [ update ]` for every destination:
// this rail puts a full UPDATE on each one's wire, and the destinations come
// from the CALLER, so without the gate a process reached any peer it could name.
// pluginName stays what it was, the cache consumer whose acks are tracked, and
// it is not an identity anything trusts. A refused batch still acks every id,
// for the reason the destination-resolution branch below already states.
func (a *reactorAPIAdapter) ForwardUpdatesDirect(updateIDs []uint64, destinations []netip.AddrPort, pluginName string, sender plugin.Sender) error {
	return a.forwardUpdatesInInstance("", updateIDs, destinations, pluginName, sender, nil)
}

func (a *reactorAPIAdapter) forwardUpdatesInInstance(instance string, updateIDs []uint64, destinations []netip.AddrPort, pluginName string, sender plugin.Sender, bound *boundForwardRequest) error {
	inst := canonicalInstance(instance)
	if err := requireBoundForwardContext(sender, bound); err != nil {
		if bound == nil {
			a.ackBatch(updateIDs, pluginName)
		}
		return err
	}
	if len(updateIDs) == 0 {
		if bound == nil {
			return nil
		}
	}
	origin := announceOrigin(sender)
	if !origin.sender.IsSet() {
		sendNoSenderDenied(destinationsTarget(len(destinations)), origin)
		if bound == nil {
			a.ackBatch(updateIDs, pluginName)
		}
		return fmt.Errorf("%w: %d destinations, send type %s",
			errSendNoSender, len(destinations), origin.sendType)
	}
	if len(destinations) > maxForwardDestinations {
		reportPluginRequestRefusal(sender, "Ze refused the cached UPDATE batch because it named more destinations than one request allows.")
		fwdLogger().Error("forward-cached: destination list exceeds cap",
			"code", diagnostic.CodeDoctorPluginRequestRefused,
			"count", len(destinations), "cap", maxForwardDestinations, "plugin", pluginName)
		if bound == nil {
			a.ackBatch(updateIDs, pluginName)
		}
		return fmt.Errorf("forward-cached: %d destinations exceeds cap %d", len(destinations), maxForwardDestinations)
	}

	// Resolve destination peers ONCE per batch under a single r.mu.RLock.
	// Replaces per-ID ForwardUpdate peer-map walks that previously ran N times.
	// The peer set is a batch-level snapshot: peers that join or leave during
	// the flush window (~50ms) are not reflected, which is acceptable for a
	// route-server flush window.
	matchingPeers, resolveErr := a.cachedDestinationPeersInInstance(inst, destinations, sender, bound, permissionRoutes{cachedIDs: updateIDs})
	if resolveErr != nil {
		// Refusing the batch is not a reason to keep its cache entries. The
		// caller took delivery of every id, so the cache-consumer contract owes
		// an ack on each one whatever the outcome -- exactly as the per-id
		// refused-source branch below does. An unordered consumer has no
		// cumulative ack to sweep them later, so skipping this pinned their read
		// buffers until the 5-minute safety valve.
		if bound == nil {
			a.ackBatch(updateIDs, pluginName)
		}
		if errors.Is(resolveErr, errNoDestinations) {
			reportPluginRequestRefusal(sender, "Ze refused to forward the cached UPDATE batch because the request named no valid destination.")
			fwdLogger().Warn("forward-cached: empty destination list, refusing to broadcast",
				"code", diagnostic.CodeDoctorPluginRequestRefused,
				"ids", len(updateIDs), "plugin", pluginName)
			return resolveErr
		}
		if errors.Is(resolveErr, errNoPeersMatch) {
			fwdLogger().Debug("forward-cached: no established peers match destinations",
				"ids", len(updateIDs), "destinations", len(destinations), "plugin", pluginName)
			return resolveErr
		}
		reportEngineDefect("forward target resolution",
			"Ze refused a forwarded batch because its destination lookup returned an unexpected error.")
		fwdLogger().Error("BUG: ForwardUpdatesDirect: invalid destinations",
			"code", diagnostic.CodeDoctorInternalDefect,
			"count", len(destinations), "err", resolveErr)
		return resolveErr
	}

	// The permission runs over the RESOLVED peers rather than the address list,
	// so it reads the same peer objects the forward will write to. Refusing every
	// one of them is an error for the caller, and refusing some is not: a batch
	// aimed at a mixed set serves the destinations it may reach, which is what
	// getMatchingPeersSel does for a selector.
	a.r.mu.RLock()
	permitted, refused := filterForwardPermittedPeers(matchingPeers, origin, permissionRoutes{cachedIDs: updateIDs})
	a.r.mu.RUnlock()
	if len(permitted) == 0 && refused > 0 {
		if bound == nil {
			a.ackBatch(updateIDs, pluginName)
		}
		return sendNotPermitted(textbuf.StrIntStr("", int64(len(destinations)), " destinations"), origin)
	}
	matchingPeers = permitted
	if bound != nil {
		if len(updateIDs) == 0 {
			return bound.targetError
		}
	}

	ids := dedupIDs(updateIDs)

	var lastErr error
	var dispatchErr error
	processed := 0

	for _, id := range ids {
		update, ok := a.r.recentUpdates.getRetained(id)
		if !ok {
			for _, peer := range matchingPeers {
				peer.recordRefusal(forwardCacheExpired, 1, refusalDetail{})
			}
			fwdLogger().Debug("cached forward refused: UPDATE no longer available",
				"id", id, "plugin", pluginName)
			lastErr = ErrUpdateExpired
			continue
		}

		func() {
			defer a.r.recentUpdates.Release(id)
			srcInfo, stage, sourceErr := cachedSourceForRequest(update, bound)
			if stage != nil {
				defer stage.release()
				srcInfo.bound = stage
			}
			if sourceErr != nil {
				complete, withdrawErr := withdrawAfterSourceEnd(update, matchingPeers)
				if withdrawErr != nil {
					dispatchErr = errors.Join(dispatchErr, withdrawErr)
				}
				if complete {
					// It announced nothing, so nothing of it was refused.
					if pluginName != "" && bound == nil {
						if ackErr := a.r.recentUpdates.Ack(id, pluginName); ackErr != nil {
							reportCacheAckFailure(pluginName, id, ackErr)
							cacheLogger().Warn("cache ack after withdrawal failed", "code", codeDoctorBGPCachePressure, "fix", fixCachePressure,
								"id", id, "plugin", pluginName, "err", ackErr)
						}
					}
					processed++
					return
				}
				for _, peer := range matchingPeers {
					if peer != update.receivedPeer {
						peer.recordForwardRefusal(forwardSourceMissing, update.WireUpdate)
					}
				}
				// Fail CLOSED, per-id: this rail is the one bgp-rs uses, so the RFC 4456
				// hole would be widest here. The entry is still acked below so refusing
				// does not leak it, and the refusal is logged because a guard that
				// neither denies nor speaks does not exist. See errForwardNoSource.
				fwdLogger().Warn("forward-cached refused: source peer is not an established peer",
					"code", codeDoctorBGPSessionDropped,
					"id", id, "source", update.SourcePeerIP, "plugin", pluginName)
				lastErr = errForwardNoSource
				if pluginName != "" && bound == nil {
					if ackErr := a.r.recentUpdates.Ack(id, pluginName); ackErr != nil {
						reportCacheAckFailure(pluginName, id, ackErr)
						cacheLogger().Warn("cache ack after refused forward failed", "code", codeDoctorBGPCachePressure, "fix", fixCachePressure,
							"id", id, "plugin", pluginName, "err", ackErr)
					}
				}
				processed++
				return
			}

			// Exclude source peer from destinations for this ID.
			var filteredBuf [16]*Peer
			filtered := filteredBuf[:0]
			for _, peer := range matchingPeers {
				if peer != srcInfo.peer {
					filtered = append(filtered, peer)
				}
			}

			if len(filtered) > 0 {
				srcInfo.sender = sender
				fwdErr := a.forwardUpdateCore(update, id, filtered, srcInfo)
				if fwdErr != nil {
					fwdErr = withdrawAfterFailedForward(fwdErr, update, filtered)
				}
				switch {
				case fwdErr == nil:
				case errors.Is(fwdErr, errForwardWithdrawn):
					// Settled (errForwardWithdrawn): the caller owes no retry, so
					// this is not one of its failures. The refusal itself was
					// logged at WARN and counted on the peer, unless the source
					// had only ended meanwhile (forwardOvertaken).
					fwdLogger().Debug("ForwardUpdatesDirect: route not announced, any earlier version is withdrawn",
						"id", id, "err", fwdErr)
				default:
					if !errors.Is(fwdErr, errAllDestinationsSuppressed) {
						dispatchErr = errors.Join(dispatchErr, fwdErr)
					}
					fwdLogger().Debug("ForwardUpdatesDirect: dispatch returned",
						"id", id, "err", fwdErr)
				}
			}

			if pluginName != "" && bound == nil {
				if ackErr := a.r.recentUpdates.Ack(id, pluginName); ackErr != nil {
					reportCacheAckFailure(pluginName, id, ackErr)
					cacheLogger().Warn("cache ack after forward failed", "code", codeDoctorBGPCachePressure, "fix", fixCachePressure,
						"id", id, "plugin", pluginName, "err", ackErr)
				}
			}
			processed++
		}()
	}

	if bound != nil {
		return errors.Join(bound.targetError, lastErr, dispatchErr)
	}
	if processed == 0 {
		return lastErr
	}
	return nil
}

// ackBatch acks every id for pluginName without forwarding. Used by the
// batch-level refusal paths, which decline before the per-id loop can ack.
// A no-op when pluginName is empty (a non-consumer caller owes no ack).
func (a *reactorAPIAdapter) ackBatch(updateIDs []uint64, pluginName string) {
	if pluginName == "" {
		return
	}
	for _, id := range dedupIDs(updateIDs) {
		if ackErr := a.r.recentUpdates.Ack(id, pluginName); ackErr != nil {
			if emit, suppressed := a.r.cacheAckLog.allow(a.r.nowUnixNano()); emit {
				cacheLogger().Warn("cache ack on refused batch failed",
					"code", codeDoctorBGPCachePressure,
					"id", id,
					"plugin", pluginName,
					"why", "cached UPDATE entries expired before the consumer acknowledged them, indicating cache pressure or a delayed consumer",
					"fix", fixCachePressure,
					"suppressed-since-last", suppressed,
					"error", ackErr)
			}
			var msg textbuf.Buffer
			msg.Str("BGP cache ack failed on refused batch for plugin ").Str(pluginName).
				Str(" (id ").Uint(id).Str("): ").Str(ackErr.Error())
			report.RaiseErrorFixOnce(reportSourceBGP, codeDoctorBGPCachePressure, pluginName,
				report.FitMessage(msg.String()),
				fixCachePressure, wellKnownScanLogInterval)
		}
	}
}

// resolveDestinationPeers maps destination addresses to peers under a single
// r.mu.RLock. Returns errNoDestinations when no valid destination addresses
// are provided. The returned slice is a batch-level snapshot.
//
// Zone-scoped IPv6 destinations (e.g. fe80::2%sp) preserve their zone and
// match only peers on the same transport scope, never another interface's
// peer with the same link-local address. Unscoped destinations match peers
// by their zone-stripped address.
func (a *reactorAPIAdapter) resolveDestinationPeers(destinations []netip.AddrPort) ([]*Peer, error) {
	return a.resolveDestinationPeersInInstance("", destinations)
}

func (a *reactorAPIAdapter) resolveDestinationPeersInInstance(instance string, destinations []netip.AddrPort) ([]*Peer, error) {
	inst := canonicalInstance(instance)
	if len(destinations) == 0 {
		return nil, errNoDestinations
	}

	// Dedup destination addresses. Port is ignored (match by Addr only).
	// Zone-scoped IPv6 destinations retain their zone so peers on distinct
	// interfaces with the same link-local address stay separate.
	var addrsBuf [16]netip.Addr
	addrs := addrsBuf[:0]
	for _, d := range destinations {
		addr := d.Addr().Unmap()
		if !addr.IsValid() {
			continue
		}
		if slices.Contains(addrs, addr) {
			continue
		}
		addrs = append(addrs, addr)
	}
	if len(addrs) == 0 {
		return nil, errNoDestinations
	}

	a.r.mu.RLock()
	var peersBuf [16]*Peer
	matched := peersBuf[:0]
	for _, peer := range a.r.peerMapLocked(inst) {
		if a.r.matchesAnyDestination(addrs, peer.Settings().Address) {
			matched = append(matched, peer)
		}
	}
	a.r.mu.RUnlock()

	if len(matched) == 0 {
		return nil, errNoPeersMatch
	}

	// Return a heap copy so matched outlives the stack buffer.
	result := make([]*Peer, len(matched))
	copy(result, matched)
	return result, nil
}

// matchesAnyDestination reports whether peerAddr matches any deduplicated
// destination address. When both peerAddr and dest carry a zone, they must
// name the same transport scope (so fe80::2%sp matches fe80::2%sp and never
// fe80::2%other); when either side is unscoped, the address matches without
// its zone (preserving legacy unscoped peers and unscoped callers).
func (r *Reactor) matchesAnyDestination(destinations []netip.Addr, peerAddr netip.Addr) bool {
	peerAddr = peerAddr.Unmap()
	for _, dest := range destinations {
		if dest.Zone() != "" && peerAddr.Zone() != "" {
			if r.sameTransportAddress(peerAddr, dest) == transportAddressSame {
				return true
			}
			continue
		}
		if peerAddr.WithZone("") == dest.WithZone("") {
			return true
		}
	}
	return false
}

// resolveSourceInfo builds a forwardSourceInfo for the given source peer
// address under r.mu.RLock.
//
// A disconnected or removed source yields info.resolved == false, and the caller
// MUST refuse the forward on that. It used to return the zero value and call that
// "safe": it is not, because every consumer in forwardUpdateCore reads those zeros
// as decisions -- isIBGP=false alone disables both the RFC 4456 reflection
// suppression and the ORIGINATOR_ID / CLUSTER_LIST injection. See
// errForwardNoSource.
//
// Established is required, not merely present: Peer.clearEncodingContexts zeroes
// remoteRouterID on teardown, so a torn-down peer's facts would inject
// ORIGINATOR_ID 0.0.0.0. Same condition as resolveRelaySource.
func (a *reactorAPIAdapter) resolveSourceInfo(srcAddr netip.Addr) forwardSourceInfo {
	var info forwardSourceInfo
	a.r.mu.RLock()
	if srcPeer, ok := a.r.findPeerByAddr(srcAddr); ok && srcPeer.State() == PeerStateEstablished {
		s := srcPeer.Settings()
		info = forwardSourceInfo{
			// Guarded: source may be a dynamic peer still resolving its ASN.
			isIBGP:         srcPeer.IsIBGP(),
			isRRClient:     s.RouteReflectorClient,
			remoteRouterID: srcPeer.RemoteRouterID(),
			globalLocalAS:  s.GlobalLocalAS,
			resolved:       true,
			peer:           srcPeer,
		}
		// Filled for every source: the in-process egress filters and the
		// export chain's source-peer fields read it.
		info.filterInfo = filterapi.PeerFilterInfo{
			PeerOwner:    srcPeer.sourceOwner,
			ConnectionID: connectionIDOf(srcPeer.currentSession()),
			Address:      s.Address,
			PeerAS:       srcPeer.PeerAS(),
			// Effective per-peer local AS, matching the forward-path src/dest
			// filterInfo fills (reactor_api_forward.go, peer_forward_facts.go)
			// so no egress filter ever reads a silent zero from src.LocalAS.
			LocalAS:   s.LocalAS,
			Name:      s.Name,
			GroupName: s.GroupName,
			// The one IBGP rule, as the forward-path fills carry it.
			IsIBGP:   info.isIBGP,
			RSClient: s.RSClient,
		}
	}
	a.r.mu.RUnlock()
	return info
}

// ReleaseUpdates acks a batch of cached updateIDs for pluginName without
// forwarding. Symmetric with ForwardUpdatesDirect for the "decided not to
// forward" path (e.g. bgp-rs selectForwardTargets returned no targets).
//
// pluginName MUST be non-empty -- this method is specifically for the
// cache-consumer ack path. With an empty pluginName the method is a silent
// no-op, NOT equivalent to the single-id ReleaseUpdate (which decrements
// retainCount instead). Callers that want retain-count release must use
// the per-id ReleaseUpdate path.
func (a *reactorAPIAdapter) ReleaseUpdates(updateIDs []uint64, pluginName string) error {
	if pluginName == "" {
		// Refuse to fall through to ReleaseUpdate silently: this method is
		// the cache-consumer ack batch path, not the retain-count release
		// path. Early return keeps the API narrow and the intent explicit.
		return nil
	}
	if len(updateIDs) == 0 {
		return nil
	}
	for _, id := range dedupIDs(updateIDs) {
		if ackErr := a.r.recentUpdates.Ack(id, pluginName); ackErr != nil {
			reportCacheAckFailure(pluginName, id, ackErr)
			cacheLogger().Warn("cache ack on release failed", "code", codeDoctorBGPCachePressure, "fix", fixCachePressure,
				"id", id, "plugin", pluginName, "err", ackErr)
		}
	}
	return nil
}

// dedupIDs returns a slice of unique IDs preserving first-occurrence order.
// Used by ForwardUpdatesDirect and ReleaseUpdates to collapse any duplicate
// IDs the caller passed.
//
// Common case (rs hot path): IDs are already unique. The function scans
// once with a small inline set (stack-allocated for <=16 items, no map
// promotion) and returns the input slice verbatim when no duplicate is
// found -- zero allocation. Only when a duplicate is actually seen do we
// promote to a map-backed rewrite.
func dedupIDs(ids []uint64) []uint64 {
	if len(ids) < 2 {
		return ids
	}
	// Linear scan for duplicates. For N<=16 this is the cheapest option
	// (no map, no allocation). rs's batches average well below 16
	// distinct sources per flush, so most calls terminate here.
	const inlineScan = 16
	if len(ids) <= inlineScan {
		for i := range ids {
			for j := i + 1; j < len(ids); j++ {
				if ids[i] == ids[j] {
					return dedupIDsMap(ids)
				}
			}
		}
		return ids
	}
	// Large batch: map-backed duplicate detection. Single pass, bails to
	// rewrite only when a duplicate is actually seen.
	seen := make(map[uint64]struct{}, len(ids))
	for i, id := range ids {
		if _, dup := seen[id]; dup {
			return dedupIDsMapFrom(ids, seen, i)
		}
		seen[id] = struct{}{}
	}
	return ids
}

// dedupIDsMap allocates the full map-backed rewrite for the small-input case
// (N<=16) once a duplicate is confirmed.
func dedupIDsMap(ids []uint64) []uint64 {
	seen := make(map[uint64]struct{}, len(ids))
	return dedupIDsMapFrom(ids, seen, 0)
}

// dedupIDsMapFrom builds the deduped slice starting at index start using
// the partially-populated seen set from the scanning pass. The prefix
// ids[:start] is already confirmed unique and is copied verbatim.
func dedupIDsMapFrom(ids []uint64, seen map[uint64]struct{}, start int) []uint64 {
	out := make([]uint64, 0, len(ids))
	out = append(out, ids[:start]...)
	for _, id := range ids[start:] {
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}
