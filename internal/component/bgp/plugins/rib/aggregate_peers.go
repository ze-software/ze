// Design: docs/architecture/plugin/rib-storage-design.md -- which peers hold an aggregate, and why a contributing AS does not
// RFC: standards/rfc/short/rfc9774.md -- Section 6.2 not advertising aggregate routes to contributing ASes
// Related: aggregate.go -- synthesizes the aggregate and calls settleAggregatePeers when it changes
// Related: rib_source_shutdown.go -- calls replayAggregatesToPeer when a peer comes up
// Related: aggregate_retry.go -- announceAggregateToPeer, and the retry of an announcement that failed

package rib

import (
	"context"
	"encoding/binary"
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// appendASPath4ContributingASes appends every AS a 4-byte wire AS_PATH names in
// an AS_SEQUENCE or an AS_SET. parseASPath4ForAggregate stops at the first
// segment that is not a sequence, because brief aggregation only reads the
// common leading sequence. A contributing AS is one the route came through,
// and an AS_SET names such ASes too. AS_CONFED_SEQUENCE and AS_CONFED_SET name
// member ASes, which no external peer can be.
func appendASPath4ContributingASes(dst []uint32, data []byte) []uint32 {
	for len(data) >= 2 {
		segType := attribute.ASPathSegmentType(data[0])
		need := int(data[1]) * 4
		data = data[2:]
		if need > len(data) {
			return dst
		}
		if segType == attribute.ASSequence || segType == attribute.ASSet {
			for off := 0; off < need; off += 4 {
				dst = append(dst, binary.BigEndian.Uint32(data[off:off+4]))
			}
		}
		data = data[need:]
	}
	return dst
}

// aggregateContributingASes is the sorted set of ASes the contributors came
// through, which is what an AS_SET of the aggregate would have held.
//
// RFC 9774 Appendix C: "As a result, a contributing AS will not install the aggregated route into its RIB since the route is an AS_PATH loop."
// Brief aggregation drops those ASes from the AS_PATH, so the speaker withholds
// the aggregate from them itself (RFC 9774 Section 6.2).
func aggregateContributingASes(contributors []aggregateContributor) []uint32 {
	var out []uint32
	for i := range contributors {
		out = append(out, contributors[i].ContributingASes...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// sameContributingASes reports whether two aggregates are withheld from the
// same ASes. An absent aggregate is withheld from none.
func (a *synthesizedAggregate) sameContributingASes(b *synthesizedAggregate) bool {
	var left, right []uint32
	if a != nil {
		left = a.ContributingASes
	}
	if b != nil {
		right = b.ContributingASes
	}
	return slices.Equal(left, right)
}

// recordPeerSessionASLocked keeps the AS and the type of the session a state
// event reports. PeerASN is written by a received UPDATE only, so it does not
// name the AS of a peer that has sent no route yet, and a peer needs no route
// of its own to be in a contributing AS.
// Caller MUST hold peerMu for writing, after recordPeerStateLocked.
func (r *RIBManager) recordPeerSessionASLocked(owner uint64, peerAS rpc.RemoteAS, internal bool) {
	meta := r.peerMeta[owner]
	if meta == nil {
		return
	}
	asn, known := peerAS.ASN()
	if !known {
		return
	}
	meta.sessionASN = asn
	meta.sessionInternal = internal
}

// remoteAS answers the AS of the peer's session and whether the session is
// internal, and false while no event has stated an AS. The state event is the
// newer statement. An UPDATE states the AS for a peer whose up carried none.
func (m *peerMetadata) remoteAS() (asn uint32, internal, known bool) {
	if m == nil {
		return 0, false, false
	}
	if m.sessionASN != 0 {
		return m.sessionASN, m.sessionInternal, true
	}
	if m.PeerASN == 0 {
		return 0, false, false
	}
	return m.PeerASN, m.IsIBGP || m.PeerASN == m.LocalASN, true
}

// externalNeighborAS answers the AS of the external peer owner names, and false
// for an internal peer or an owner whose AS is not known. The neighbor counts
// as contributing beside the AS_PATH because it can be absent from it: a route
// server need not add its own AS (RFC 7947 Section 2.2.2.1).
// Caller MUST NOT hold peerMu.
func (r *RIBManager) externalNeighborAS(owner uint64) (uint32, bool) {
	r.peerMu.RLock()
	defer r.peerMu.RUnlock()
	asn, internal, known := r.peerMeta[owner].remoteAS()
	if !known {
		return 0, false
	}
	if internal {
		return 0, false
	}
	return asn, true
}

// aggregateWithheldFrom reports whether a peer must not be sent the aggregate.
//
// RFC 9774 Section 6.2: "An aggregate prefix SHOULD NOT be announced to the contributing ASes."
// The same section asks for the more specific routes instead. Ze suppresses none
// of them for an aggregate, so nothing is owed here for that.
//
// An internal peer is never withheld from: the local AS forms the aggregate and
// does not contribute to it. A peer whose AS is not known may be in a
// contributing AS, so it is withheld from until its AS is stated.
func aggregateWithheldFrom(agg *synthesizedAggregate, meta *peerMetadata) bool {
	asn, internal, known := meta.remoteAS()
	// refuse-by-default: guards RIBManager.aggregateSends -- a peer whose AS is not stated may be in a contributing AS, so true sends it nothing
	if !known {
		return true
	}
	if internal {
		return false
	}
	_, contributing := slices.BinarySearch(agg.ContributingASes, asn)
	return contributing
}

// takesAggregates reports whether the session takes routes from this RIB at all.
// A peer with `rib from disable` takes none, and to an attached observer this
// RIB has no authority to send. Whether a peer that takes routes may have one
// aggregate is aggregateWithheldFrom.
func takesAggregates(meta *peerMetadata) bool {
	// refuse-by-default: guards RIBManager.aggregateSends -- a peer with no recorded session has stated no authority to send to it, so false sends it nothing
	if meta == nil {
		return false
	}
	if meta.ribFromDisable {
		return false
	}
	return !meta.attachedObserver
}

// aggregateSend is one peer an aggregate command is owed to.
type aggregateSend struct {
	owner uint64
	addr  string
	// internal says the session is internal, so the peer is told the MED.
	internal bool
}

// aggregateAnnounceCommandFor is the command that announces agg to one peer. The
// MED of an aggregate is the one its contributors carry, which a neighboring AS
// set, so only an internal peer is told it.
//
// RFC 4271 Section 5.1.4: "The MULTI_EXIT_DISC attribute received from a
// neighboring AS MUST NOT be propagated to other neighboring ASes."
func aggregateAnnounceCommandFor(agg *synthesizedAggregate, internal bool) string {
	if internal {
		return formatAggregateAnnounceCommand(agg)
	}
	external := *agg
	external.HasMED = false
	return formatAggregateAnnounceCommand(&external)
}

// settleAggregatePeers makes every peer hold what it is owed after a change to
// one aggregate: agg is announced to the peers that take routes from this RIB
// (takesAggregates) and that it is not withheld from, and taken back from every
// other peer that was sent it. A nil agg is owed to
// nobody. changed says the route itself differs from what was sent before, so
// the peers that already hold it are sent it again.
//
// The withdrawal goes to a peer whose session is down as well. The engine keeps
// what this plugin announced and sends it again when that peer returns, so a
// withdrawal kept from the down peer would leave it the old aggregate for good.
//
// Caller MUST hold aggregatePublishMu, and MUST have stored agg in
// activeAggregates first: replayAggregateToPeer compares against that value.
func (r *RIBManager) settleAggregatePeers(prefix netip.Prefix, agg *synthesizedAggregate, changed bool) {
	announce, withdraw := r.aggregateSends(prefix, agg, changed)
	for _, target := range withdraw {
		r.withdrawAggregateFromPeer(context.Background(), prefix, target)
	}
	if len(announce) == 0 {
		return
	}
	toInternal, toExternal := aggregateAnnounceCommandFor(agg, true), aggregateAnnounceCommandFor(agg, false)
	for _, target := range announce {
		cmd := toExternal
		if target.internal {
			cmd = toInternal
		}
		r.announceAggregateToPeer(context.Background(), prefix, target, cmd)
	}
}

// aggregateSends decides who is announced and who is withdrawn from, and
// records the announcements it hands out. Both lists are in address order.
// Lock order: aggregateMu, then peerMu.
func (r *RIBManager) aggregateSends(prefix netip.Prefix, agg *synthesizedAggregate, changed bool) (announce, withdraw []aggregateSend) {
	r.aggregateMu.Lock()
	defer r.aggregateMu.Unlock()
	r.peerMu.RLock()
	defer r.peerMu.RUnlock()

	for owner := range r.aggregateHolders[prefix] {
		if r.peerMeta[owner] == nil {
			// The peer was removed from the configuration, and the engine
			// dropped its routes with it.
			r.forgetAggregateHolderLocked(prefix, owner)
		}
	}
	for owner, meta := range r.peerMeta {
		if !meta.Address.IsValid() {
			continue
		}
		_, holds := r.aggregateHolders[prefix][owner]
		_, internal, _ := meta.remoteAS()
		target := aggregateSend{owner: owner, addr: meta.Address.String(), internal: internal}
		owed := agg != nil && takesAggregates(meta) && !aggregateWithheldFrom(agg, meta)
		if !owed {
			if holds {
				withdraw = append(withdraw, target)
			}
			continue
		}
		if !r.peerUp[owner] {
			continue // Its next session is sent the aggregate by the replay.
		}
		if holds && !changed {
			continue
		}
		r.recordAggregateHolderLocked(prefix, owner)
		announce = append(announce, target)
	}
	byAddr := func(a, b aggregateSend) int {
		if a.addr < b.addr {
			return -1
		}
		if a.addr > b.addr {
			return 1
		}
		return 0
	}
	slices.SortFunc(announce, byAddr)
	slices.SortFunc(withdraw, byAddr)
	return announce, withdraw
}

// recordAggregateHolderLocked notes that owner is sent the aggregate. It is
// recorded before the send: a command that fails may still have been kept by
// the engine, and a withdrawal of a route a peer never held costs nothing.
// Caller MUST hold aggregateMu.
func (r *RIBManager) recordAggregateHolderLocked(prefix netip.Prefix, owner uint64) {
	if r.aggregateHolders == nil {
		r.aggregateHolders = make(map[netip.Prefix]map[uint64]aggregateDelivery)
	}
	owners := r.aggregateHolders[prefix]
	if owners == nil {
		owners = make(map[uint64]aggregateDelivery)
		r.aggregateHolders[prefix] = owners
	}
	if _, holds := owners[owner]; !holds {
		owners[owner] = aggregateDelivery{state: aggregateDeliverySent}
	}
}

// forgetAggregateHolderLocked drops owner, and the prefix with its last holder.
// Caller MUST hold aggregateMu.
func (r *RIBManager) forgetAggregateHolderLocked(prefix netip.Prefix, owner uint64) {
	owners := r.aggregateHolders[prefix]
	delete(owners, owner)
	if len(owners) == 0 {
		delete(r.aggregateHolders, prefix)
	}
}

// forgetAggregateHolder drops a peer removed from the configuration from every
// aggregate it holds. The engine dropped the routes sent to that peer with it,
// so no withdrawal is owed.
// Caller MUST NOT hold peerMu or aggregateMu.
func (r *RIBManager) forgetAggregateHolder(owner uint64) {
	r.aggregateMu.Lock()
	defer r.aggregateMu.Unlock()
	for prefix := range r.aggregateHolders {
		r.forgetAggregateHolderLocked(prefix, owner)
	}
}

// withdrawAggregateFromPeer takes the aggregate back from one peer. A peer the
// engine refused the withdrawal for stays a holder, so its next session, or the
// next change of the aggregate, tries again.
func (r *RIBManager) withdrawAggregateFromPeer(ctx context.Context, prefix netip.Prefix, target aggregateSend) {
	r.dropAggregateRetry(prefix, target)
	cmd := formatAggregateWithdrawCommand(&synthesizedAggregate{Prefix: prefix, Family: aggregateFamily(prefix)})
	if !r.sendAggregateCommand(ctx, target.addr, cmd) {
		return
	}
	r.aggregateMu.Lock()
	r.forgetAggregateHolderLocked(prefix, target.owner)
	r.aggregateMu.Unlock()
}

// sendAggregateCommand reports whether the engine accepted the command.
// updateRouteRequest already logs and raises a refusal.
func (r *RIBManager) sendAggregateCommand(ctx context.Context, peerAddr, cmd string) bool {
	return r.updateRouteWithMetaContext(ctx, peerAddr, cmd, map[string]any{"rib-aggregate": true}) == nil
}

// replayAggregatesToPeer brings a peer that has just come up to date with every
// aggregate: it is announced those it is not withheld from, and withdrawn from
// those it still holds and no longer may (RFC 9774 Section 6.2). It stops when ctx,
// the context of the session, ends: the next session is sent all of them again.
// Caller MUST NOT hold aggregatePublishMu.
func (r *RIBManager) replayAggregatesToPeer(ctx context.Context, owner uint64, peerAddr string) {
	if peerAddr == "" {
		return
	}
	for _, prefix := range r.aggregatePrefixesFor(owner) {
		if ctx.Err() != nil {
			return
		}
		r.replayAggregateToPeer(ctx, prefix, aggregateSend{owner: owner, addr: peerAddr})
	}
}

// aggregatePrefixesFor lists the active aggregates and those owner still holds,
// in prefix order.
func (r *RIBManager) aggregatePrefixesFor(owner uint64) []netip.Prefix {
	r.aggregateMu.Lock()
	defer r.aggregateMu.Unlock()
	var out []netip.Prefix
	for prefix := range r.activeAggregates {
		out = append(out, prefix)
	}
	for prefix, owners := range r.aggregateHolders {
		if _, holds := owners[owner]; holds {
			out = append(out, prefix)
		}
	}
	slices.SortFunc(out, netip.Prefix.Compare)
	return slices.Compact(out)
}

// replayAggregateToPeer sends one aggregate, or its withdrawal, and repeats
// while the answer changes under it. The replay does not take
// aggregatePublishMu: the delivery loop takes it to recompute, and a replay
// that held it while the engine waits on that loop would stop both. So a
// recomputation can send its own command between this one's decision and its
// send, and the last thing the peer hears would be the older of the two.
func (r *RIBManager) replayAggregateToPeer(ctx context.Context, prefix netip.Prefix, target aggregateSend) {
	owed, internal, holds := r.aggregateOwedTo(prefix, target.owner)
	for {
		if owed != nil {
			r.announceAggregateToPeer(ctx, prefix, target, aggregateAnnounceCommandFor(owed, internal))
			holds = true
		} else if holds {
			r.withdrawAggregateFromPeer(ctx, prefix, target)
		}
		if ctx.Err() != nil {
			return
		}
		next, nextInternal, stillHolds := r.aggregateOwedTo(prefix, target.owner)
		if next == owed {
			return
		}
		owed, internal, holds = next, nextInternal, holds || stillHolds
	}
}

// aggregateOwedTo answers the active aggregate owner is owed, nil when there is
// none, when the peer takes no routes from this RIB and when it is withheld from
// the peer. It answers too whether the session is internal, and whether the peer
// holds an aggregate. A peer that is owed the aggregate is recorded as a holder.
// The answer is the stored value and MUST NOT be modified.
// Lock order: aggregateMu, then peerMu.
func (r *RIBManager) aggregateOwedTo(prefix netip.Prefix, owner uint64) (owed *synthesizedAggregate, internal, holds bool) {
	r.aggregateMu.Lock()
	defer r.aggregateMu.Unlock()
	_, holds = r.aggregateHolders[prefix][owner]
	agg := r.activeAggregates[prefix]
	if agg == nil {
		return nil, false, holds
	}
	r.peerMu.RLock()
	meta := r.peerMeta[owner]
	_, internal, _ = meta.remoteAS()
	allowed := takesAggregates(meta) && !aggregateWithheldFrom(agg, meta)
	r.peerMu.RUnlock()
	if !allowed {
		return nil, internal, holds
	}
	r.recordAggregateHolderLocked(prefix, owner)
	return agg, internal, true
}
