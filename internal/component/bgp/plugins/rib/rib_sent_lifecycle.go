// Design: docs/architecture/plugin/rib-storage-design.md -- one sent lifecycle inventory.
package rib

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strconv"

	bgp "github.com/ze-software/ze/internal/component/bgp"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// sentLifecycleWrite owns encoded command bytes, never borrowed pool storage.
// The collecting caller MUST hold peerMu; it MUST dispatch after releasing it.
type sentLifecycleWrite struct {
	owner   uint64
	session uint64 // original SENT event, never a lookup of the current recipient
	peer    string
	command string
	message uint64
}

// receivedOwner retains native identity, received ADD-PATH presence/identifier,
// and generation. One UPDATE can carry several paths for the same prefix.
type receivedOwner struct {
	key     ribOutKey
	message uint64
	addPath bool
}

func receivedOwnerKey(fam family.Family, raw []byte, addPath bool, message uint64) (receivedOwner, bool) {
	if fam.SAFI == family.SAFIMPLSLabel {
		// The received FamilyRIB stores labeled routes as stripped CIDR bytes.
		fam.SAFI = family.SAFIUnicast
	}
	key, ok := ribOutRouteKey(fam, raw, addPath)
	return receivedOwner{key: key, message: message, addPath: addPath}, ok
}

// path is the received path that owner names, without its revision.
func (owner receivedOwner) path() receivedOwner {
	owner.message = 0
	return owner
}

// removedReceivedOwners is an operation-local index, never a retained inventory.
// Its zero value selects nothing. Callers MUST collect it before removing the
// received entries and while holding peerMu.
type removedReceivedOwners map[family.Family]removedReceivedPaths

// removedReceivedPaths holds, for each path (receivedOwner.path) that one operation
// took from a source, the received message it held. The store of a source keeps one
// revision of a path, so a path has one message here.
type removedReceivedPaths map[receivedOwner]uint64

// names reports whether sent was built from exactly a removed revision.
func (paths removedReceivedPaths) names(sent receivedOwner) bool {
	message, removed := paths[sent.path()]
	if !removed {
		return false
	}
	return message == sent.message
}

// ended reports whether the source has nothing left behind sent: its path was
// removed, and sent holds the removed revision or an older one. A destination keeps
// an older one when the source replaced the route and its session ended before Ze
// had sent the change. Message IDs grow in receipt order over all sessions, so a
// copy of a newer revision stays, whichever connection received it. A copy without a
// recorded message has no place in that order, and ends with an equal one alone.
// RFC 4271 Section 9.2: "All newly installed routes and all newly unfeasible
// routes for which there is no replacement route SHALL be advertised to its
// peers by means of an UPDATE message."
func (paths removedReceivedPaths) ended(sent receivedOwner) bool {
	if sent.message == 0 {
		return paths.names(sent)
	}
	message, removed := paths[sent.path()]
	if !removed {
		return false
	}
	return sent.message <= message
}

func (removed *removedReceivedOwners) add(fam family.Family, raw []byte, addPath bool, message uint64) {
	owner, ok := receivedOwnerKey(fam, raw, addPath, message)
	if !ok {
		return
	}
	if *removed == nil {
		*removed = make(removedReceivedOwners)
	}
	paths := (*removed)[fam]
	if paths == nil {
		paths = make(removedReceivedPaths)
		(*removed)[fam] = paths
	}
	paths[owner.path()] = message
}

// sentReceivedOwner translates egress framing back to the existing ingress
// receipt. Egress PathID, including zero, is never an ingress identifier.
func sentReceivedOwner(fam family.Family, key ribOutKey, entry *ribOutEntry) (receivedOwner, bool) {
	if fam.SAFI == family.SAFIMPLSLabel {
		_, cidr, err := nlrisplit.ExtractLabels([]byte(entry.NativeNLRI), entry.AddPath)
		if err != nil {
			return receivedOwner{}, false
		}
		owner, ok := receivedOwnerKey(fam, cidr, entry.AddPath, entry.SourceMessageID)
		if !ok {
			return receivedOwner{}, false
		}
		key = owner.key
	}
	key.PathID = entry.SourcePath
	return receivedOwner{key: key, message: entry.SourceMessageID, addPath: entry.SourceAddPath}, true
}

// selectedWorkerOwnsSentLocked reports whether the selected worker of the
// destination sent this copy and still serves its Session. Every caller publishes
// the new selection after it removed the received path, and that worker then
// replaces or withdraws the route. A second withdrawal from here would start an
// election at a destination that needs none, and the engine resets the
// destination's session when no election can run. The row stays until the sent
// event of the worker's write. Caller MUST hold peerMu.
func (r *RIBManager) selectedWorkerOwnsSentLocked(destination uint64, entry *ribOutEntry) bool {
	if !entry.Selected {
		return false
	}
	address, known := r.peerAddressLocked(destination)
	if !known {
		return false
	}
	return r.selectedDispatch.serves(destination, selectedDestinationID{peer: address, session: entry.DestinationSession})
}

// withdrawRemovedSentLocked withdraws the copies of the received paths that this
// operation removed, a copy of an older revision included (removedReceivedPaths.ended).
// A fresh received revision can precede both forwarding and sent projection; absence
// of an old revision alone is not a purge instruction.
// Caller MUST hold peerMu and MUST dispatch returned writes after unlocking.
func (r *RIBManager) withdrawRemovedSentLocked(source uint64, removed removedReceivedOwners) []sentLifecycleWrite {
	r.fenceSentLifecycleLocked(source)
	r.retirePendingRemovedLocked(source, removed)
	r.markRetiredStagesForRemovedLocked(source, removed)
	var writes []sentLifecycleWrite
	r.ribOut.RangePeers(func(destination uint64) bool {
		for fam, owners := range removed {
			r.ribOut.UpdateFamily(destination, fam, func(key ribOutKey, entry *ribOutEntry) (bool, bool) {
				if entry.SourceOwner != source {
					return false, false
				}
				owner, ok := sentReceivedOwner(fam, key, entry)
				if !ok {
					return false, false
				}
				if !owners.ended(owner) {
					return false, false
				}
				if r.selectedWorkerOwnsSentLocked(destination, entry) {
					return false, false
				}
				writes = append(writes, r.sentRemoval(destination, fam, key, entry))
				entry.release()
				return false, true
			})
		}
		return true
	})
	return writes
}

// pruneSentSourceLocked removes whole source families, not selected received
// generations. An empty keep list is the explicit release-routes operation.
// Caller MUST hold peerMu and MUST dispatch returned writes after unlocking.
func (r *RIBManager) pruneSentSourceLocked(source uint64, keep []family.Family) []sentLifecycleWrite {
	r.fenceSentLifecycleLocked(source)
	r.retirePendingSourceFamiliesLocked(source, keep)
	r.markRetiredStagesForSourceFamiliesLocked(source, keep)
	var writes []sentLifecycleWrite
	r.ribOut.UpdateAllMatchingFamilies(func(fam family.Family) bool {
		return !slices.Contains(keep, fam)
	}, func(destination uint64, fam family.Family, key ribOutKey, entry *ribOutEntry) (bool, bool) {
		if entry.SourceOwner != source {
			return false, false
		}
		if r.selectedWorkerOwnsSentLocked(destination, entry) {
			return false, false
		}
		writes = append(writes, r.sentRemoval(destination, fam, key, entry))
		entry.release()
		return false, true
	})
	return writes
}

// sentRemoval MUST encode owned command bytes before the caller releases entry.
// It preserves the actual sent receipt for final-writer admission.
func (r *RIBManager) sentRemoval(destination uint64, fam family.Family, key ribOutKey, entry *ribOutEntry) sentLifecycleWrite {
	address, _ := r.peerAddressLocked(destination)
	withdraw := ribOutEntry{NativeNLRI: entry.NativeNLRI, AddPath: entry.AddPath}
	return sentLifecycleWrite{owner: destination, session: entry.DestinationSession, peer: address.String(),
		command: bgp.FormatWithdrawCommand(reconstructRoute(withdraw, fam, key)), message: entry.MsgID}
}

// attachSentSourceCommunityLocked decorates the sent copies of matching stale
// received paths, and answers how many of them attachSentCommunity refused.
// A decorated copy takes the level of its received path, which the caller has
// already raised for LLGR_STALE and left alone for any other community, so the
// copy of a path in its conventional GR period is decorated at level 1. The
// copy of a fresh path is not decorated. A refused copy keeps its attributes
// and its level while the loop decorates the rest, so the caller MUST report a
// nonzero answer: that copy is still advertised without the community. The
// command deletes no received entry, so it MUST NOT infer withdrawals from an
// asynchronous sent projection. Caller MUST hold peerMu.
func (r *RIBManager) attachSentSourceCommunityLocked(source uint64, fam family.Family, community []byte) (refused int) {
	received := r.bgpPeers[source]
	// refuse-by-default: guards attachCommunityCommand -- a source with no received routes has no stale path a sent copy can match, so no copy was missed
	if received == nil {
		return 0
	}
	owners := make(map[receivedOwner]uint8)
	addPath := received.IsAddPath(fam)
	received.IterateFamily(fam, func(raw []byte, entry storage.RouteEntry) bool {
		owner, ok := receivedOwnerKey(fam, raw, addPath, entry.MsgID)
		if ok {
			owners[owner] = entry.StaleLevel
		}
		return true
	})
	r.ribOut.UpdateAll(fam, func(_ uint64, _ family.Family, key ribOutKey, entry *ribOutEntry) (bool, bool) {
		if entry.SourceOwner != source {
			return false, false
		}
		owner, ok := sentReceivedOwner(fam, key, entry)
		if !ok {
			return false, false
		}
		level, present := owners[owner]
		if !present {
			return false, false
		}
		if level == storage.StaleLevelFresh {
			return false, false
		}
		if !attachSentCommunity(entry, community) {
			refused++
			return false, false
		}
		entry.StaleLevel = level
		return true, false
	})
	return refused
}

// attachSentCommunity attaches community to both views of one sent copy: the
// sent view (AttrHandle), which show, withdrawal and the opted-only stale pass
// read, and the export input, which every replay that judges export policy
// again hands the engine (a resend toward a destination whose export list has
// no readvertise member, a whole-chain pass). The community is a fact of the
// retained route, so a replay built from either view restates it. Decorating
// the sent view alone re-advertised the route as it was before retention on
// each of those rails.
//
// RFC 9494 Section 4.2: "The helper router MUST attach the LLGR_STALE community to the stale routes being retained."
// RFC 9494 Section 4.3: "The LLGR_STALE community MUST NOT be removed when the route is further advertised."
//
// Each view replaces one owned reference to a deduplicated immutable block; the
// bytes pool.SentBlock returns are never written. Both replacements are stored
// before either view moves, so a false answer leaves the entry as it was, and an
// old block is released only once the new one took its place. True with neither
// view moved means both already held the community.
func attachSentCommunity(entry *ribOutEntry, community []byte) bool {
	sent, err := pool.SentBlock(entry.AttrHandle)
	if err != nil {
		return false
	}
	sentBlock, sentChanged, ok := blockWithCommunity(sent, community)
	if !ok {
		return false
	}
	inputBlock, inputChanged, ok := entry.inputWithCommunity(community)
	if !ok {
		return false
	}
	sentRef, inputRef := entry.AttrHandle, entry.InputHandle
	if sentChanged {
		sentRef, err = pool.StoreSent(sentBlock)
		if err != nil {
			return false
		}
	}
	if inputChanged {
		inputRef, err = pool.StoreSent(inputBlock)
		// refuse-by-default: guards attachPhysicalSourceCommunityCommand -- false is a copy it counts into the operator error it answers the GR plugin
		if err != nil {
			if sentChanged {
				pool.ReleaseSent(sentRef)
			}
			return false
		}
	}
	if sentChanged {
		entry.replaceSentHandle(sentRef)
	}
	if inputChanged {
		entry.replaceInputHandle(inputRef)
	}
	return true
}

// blockWithCommunity answers a copy of the attribute block wire whose
// COMMUNITIES attribute also holds community, creating the attribute when the
// block has none. A new attribute goes before the first one with a higher type
// code, as storage.RouteEntry.ToWireBytes writes it: the resend and the election
// of one route then have one digest at the final writer. An MP attribute is no
// such place, because the forward path moves it to the front (attrEmitter.run).
// changed is false, and no copy is made, when the block
// already holds it. ok is false for a block whose framing does not walk, or
// whose COMMUNITIES attribute cannot grow by one more value. wire may be
// pooled bytes and is never written. The loop is bounded by len(wire): every
// pass consumes one whole attribute.
func blockWithCommunity(wire, community []byte) (replacement []byte, changed, ok bool) {
	code := byte(attribute.AttrCommunity)
	place := len(wire)
	for offset := 0; offset < len(wire); {
		if len(wire)-offset < 3 {
			return nil, false, false
		}
		header := 3
		length := int(wire[offset+2])
		if wire[offset]&0x10 != 0 {
			if len(wire)-offset < 4 {
				return nil, false, false
			}
			header = 4
			length = int(binary.BigEndian.Uint16(wire[offset+2:]))
		}
		end := offset + header + length
		if end > len(wire) {
			return nil, false, false
		}
		if wire[offset+1] != code {
			if offset < place && followsCommunities(wire[offset+1]) {
				place = offset
			}
			offset = end
			continue
		}
		value := wire[offset+header : end]
		if containsCommunity(value, community) {
			return nil, false, true
		}
		newLength := len(value) + len(community)
		if newLength > 65535 {
			return nil, false, false
		}
		replacement = make([]byte, 0, len(wire)+len(community)+1)
		replacement = append(replacement, wire[:offset]...)
		flags := wire[offset] &^ 0x10
		if newLength > 255 {
			replacement = append(replacement, flags|0x10, code, byte(newLength>>8), byte(newLength))
		} else {
			replacement = append(replacement, flags, code, byte(newLength))
		}
		replacement = append(replacement, value...)
		replacement = append(replacement, community...)
		replacement = append(replacement, wire[end:]...)
		return replacement, true, true
	}
	replacement = make([]byte, 0, len(wire)+3+len(community))
	replacement = append(replacement, wire[:place]...)
	replacement = appendAttr(replacement, code, 0xc0, community)
	return append(replacement, wire[place:]...), true, true
}

// followsCommunities reports whether a new COMMUNITIES attribute goes before one
// with this type code. An MP attribute keeps its place and decides nothing.
func followsCommunities(code byte) bool {
	if code == byte(attribute.AttrMPReachNLRI) {
		return false
	}
	if code == byte(attribute.AttrMPUnreachNLRI) {
		return false
	}
	return code > byte(attribute.AttrCommunity)
}

// dispatchSentLifecycle sends each lifecycle write and answers every refusal,
// one per destination, joined. Each write stands alone, so a refusal does not
// stop the rest. The sent inventory already dropped (or holds) the entry, so a
// refused write leaves that destination disagreeing with it: a caller that
// answers somebody MUST pass the error on, and only a caller nobody waits for
// (a timer, a command whose answer carries no error) may log it instead.
func (r *RIBManager) dispatchSentLifecycle(writes []sentLifecycleWrite) error {
	var refused []error
	for _, write := range writes {
		if err := r.updateRouteWithMeta(write.peer, write.command, sentLifecycleMeta(write)); err != nil {
			refused = append(refused, sentWriteRefused(write.peer, err))
		}
	}
	return errors.Join(refused...)
}

// sentWriteRefused names the destination whose write the engine refused, and
// the engine's reason.
func sentWriteRefused(destination string, err error) error {
	return fmt.Errorf("peer %s refused the write: %w", destination, err)
}

// sentLifecycleMeta marks a lifecycle write as RIB feedback and carries the
// sent receipt the writer admits it against, as a decimal string.
func sentLifecycleMeta(write sentLifecycleWrite) map[string]any {
	var digits [20]byte
	return map[string]any{"rib-lifecycle": true, metaKeyReplay: true,
		"destination-owner":           strconv.FormatUint(write.owner, 10),
		bgptypes.SentOwnerMessageMeta: string(strconv.AppendUint(digits[:0], write.message, 10))}
}

// projectRecoveryWriteLocked is R-12 at the sent projection. A recovery write
// installs a survivor bgp-rib's own lookup elected; when a lifecycle purge
// removed that survivor between the lookup and this projection, the purge
// emitted no removal for this destination, because the entry was not yet
// projected. The entry is then removed here, in the same peerMu section that
// stored it, and the removal the purge would have emitted is queued for the
// recovery-removal dispatcher, never sent on the event path.
//
// A survivor whose long-lived period started in the same window gets the same
// removal: the copy was judged as a route the destination may hold unmarked, and
// the start of the period changed only the copies it found. The removal starts an
// election, which offers the route again at its level. Caller MUST hold peerMu.
//
// RFC 9494 Section 4.3: "The route SHOULD NOT be advertised to any neighbor from which the Long-Lived Graceful Restart Capability has not been received."
func (r *RIBManager) projectRecoveryWriteLocked(destination uint64, fam family.Family, key ribOutKey) {
	entry, stored := r.ribOut.Get(destination, fam, key)
	if !stored {
		return
	}
	gone, provenance := r.recoveryCandidateGone(fam, key, entry)
	if !provenance {
		msg := textbuf.New().Str("bgp-rib: recovery write projected without candidate provenance for destination ").
			Uint(destination).Str(" family ").Str(fam.String()).Str(" source ").Str(entry.SourcePeer).String()
		reportErr := raiseTransientIssue(r.issues, diagnostic.CodeDoctorInternalDefect, entry.SourcePeer, msg, fixShowErrors)
		logger().Warn("recovery write projected without its candidate's provenance (a Ze defect in the recovery write); "+
			"stored without the purge check, so a survivor purged before this write stays at the destination until the next decision for the prefix",
			"code", diagnostic.CodeDoctorInternalDefect,
			"destination", destination, "family", fam, "source", entry.SourcePeer, issuequeue.Outcome(reportErr))
		return
	}
	if gone {
		r.removeProjectedLocked(destination, fam, key, entry)
		return
	}
	if r.recoveryCandidateCrossed(fam, key, entry) {
		r.removeProjectedLocked(destination, fam, key, entry)
	}
}

// recoveryCandidateCrossed reports whether the received path sent was built from
// is long-lived stale now, while sent was judged below that level. A path the
// source has replaced since answers false, as in recoveryCandidateGone: the new
// revision reaches the destination by itself. Caller holds peerMu.
func (r *RIBManager) recoveryCandidateCrossed(fam family.Family, key ribOutKey, sent ribOutEntry) bool {
	if sent.StaleLevel >= storage.DepreferenceThreshold {
		return false
	}
	received := r.bgpPeers[sent.SourceOwner]
	// refuse-by-default: guards projectRecoveryWriteLocked -- a source with no received routes was answered as gone before this question
	if received == nil {
		return false
	}
	var inline [4]storage.PrefixPath
	paths, addPath, _ := sentSourcePaths(received, fam, key, &sent, inline[:0])
	crossed := false
	for i := range paths {
		path := &paths[i]
		if addPath == sent.SourceAddPath && path.PathID == sent.SourcePath && path.Entry.MsgID == sent.SourceMessageID {
			level := storage.AdvertisedStaleLevel(path.Entry.StaleLevel, path.Entry.ReceivedLLGRStale)
			crossed = level >= storage.DepreferenceThreshold
		}
		path.Release()
	}
	return crossed
}

// recoveryWriteLevel is the stale level the election offered the route of a
// recovery write at, zero for a fresh route. The reactor hands the level to the
// export chain in the route metadata, and the sent event carries it back: as the
// uint8 bgp-rib answered in-process, as a float64 in a JSON event.
func recoveryWriteLevel(meta map[string]any) uint8 {
	switch level := meta[metaKeyStale].(type) {
	case uint8:
		return level
	case float64:
		if level > 0 && level <= 255 {
			return uint8(level)
		}
	}
	return storage.StaleLevelFresh
}

// projectForwardedWriteLocked is R-12 for a forwarded write. A lifecycle
// removal (purge-stale, release-routes, restart-time expiry, a community
// purge, retain-routes pruning a family) emits a removal only where the source
// already owns the sent entry. The sent event of a forwarded write of the
// removed path can still be queued behind it, because commands and events
// reach bgp-rib on different goroutines: that entry is projected after the
// removal and would stay at the destination with nothing left to remove it.
// It is removed here when forwardedSourceGone says the path is gone, and the
// removal the lifecycle would have emitted is queued for the R-12 dispatcher.
// The caller MUST call it only for an event lifecycleFollowedLocked reported
// true for. Caller MUST hold peerMu.
func (r *RIBManager) projectForwardedWriteLocked(destination uint64, fam family.Family, key ribOutKey) {
	entry, stored := r.ribOut.Get(destination, fam, key)
	if !stored {
		return
	}
	if !r.forwardedSourceGone(fam, key, entry) {
		return
	}
	if r.selectedWorkerOwnsSentLocked(destination, &entry) {
		return
	}
	r.removeProjectedLocked(destination, fam, key, entry)
}

// removeProjectedLocked deletes one just-projected entry whose source path is
// gone and queues the removal for the R-12 dispatcher, never sending it on the
// event path. Caller MUST hold peerMu.
func (r *RIBManager) removeProjectedLocked(destination uint64, fam family.Family, key ribOutKey, entry ribOutEntry) {
	r.queueRecoveryRemovalLocked(r.sentRemoval(destination, fam, key, &entry))
	// The family container stays even when empty: storeSentEntries is still
	// writing into it for the rest of the UPDATE and calls PruneEmpty at end.
	r.ribOut.DeleteKeepingContainer(destination, fam, key)
	entry.release()
}

// sourceApplied records how far bgp-rib has applied one source's received
// UPDATEs, which a forwarded write's sent projection needs to tell a path a
// lifecycle removal took from one not applied yet (forwardedSourceGone).
type sourceApplied struct {
	// received is the highest received UPDATE message ID applied.
	received uint64
	// lifecycle is received's value when a lifecycle removal of the source's
	// sent copies last ran: every received message up to it was applied
	// before that removal.
	lifecycle uint64
}

// noteReceivedLocked records that the received UPDATE message of source was
// applied. Message IDs grow in receipt order, so the highest is kept. The
// entry lives as long as peerUp's: one per configured source owner. Caller MUST hold
// peerMu.
func (r *RIBManager) noteReceivedLocked(source, message uint64) {
	applied := r.sourceApplied[source]
	if message <= applied.received {
		return
	}
	applied.received = message
	r.sourceApplied[source] = applied
}

// fenceSentLifecycleLocked marks a lifecycle removal of source's sent copies:
// a write of any received message applied so far can now have lost its path
// to this removal before its sent event was projected. Caller MUST hold
// peerMu.
func (r *RIBManager) fenceSentLifecycleLocked(source uint64) {
	applied, known := r.sourceApplied[source]
	if !known {
		return
	}
	applied.lifecycle = applied.received
	r.sourceApplied[source] = applied
}

// lifecycleFollowedLocked reports whether a lifecycle removal of the source
// ran after bgp-rib applied the received message a forwarded write carries,
// once per stored NLRI section of a sent event (not per NLRI), so a write no
// removal followed (every write outside a GR or LLGR cleanup) pays one parse
// and one lookup per section and no inventory walk. A
// write with no source (a local origination) or no received message answers
// false. Caller MUST hold peerMu.
func (r *RIBManager) lifecycleFollowedLocked(source, message uint64) bool {
	if message == 0 {
		return false
	}
	if source == 0 {
		return false
	}
	return message <= r.sourceApplied[source].lifecycle
}

// recoveryRemovals is the long-lived bgp-rib lifecycle dispatcher that sends
// the removals projectRecoveryWriteLocked and projectForwardedWriteLocked
// queue (R-12). A synchronous engine RPC on
// the event path would stop bgp-rib applying events while it is in flight, so
// every destination's drain would wait behind it.
//
// Lifecycle: startRecoveryRemovals creates the one-slot wake channel and
// starts the one worker; queueRecoveryRemovalLocked appends under peerMu and
// wakes it, send-or-skip; stopRecoveryRemovals cancels the worker's context,
// which also cancels the send in flight, joins the worker, then drops what is
// still pending. Start and stop are not safe for concurrent use with each
// other: the plugin's run function owns both.
type recoveryRemovals struct {
	wake   chan struct{}
	done   chan struct{}
	cancel context.CancelFunc
	send   func(context.Context, sentLifecycleWrite) error
}

// startRecoveryRemovals starts the dispatcher under a context derived from
// parent. send performs one removal and MUST return when its context ends.
// The caller MUST call stopRecoveryRemovals before it drops the manager.
func (r *RIBManager) startRecoveryRemovals(parent context.Context, send func(context.Context, sentLifecycleWrite) error) {
	ctx, cancel := context.WithCancel(parent)
	d := &recoveryRemovals{wake: make(chan struct{}, 1), done: make(chan struct{}), cancel: cancel, send: send}
	r.peerMu.Lock()
	r.removals = d
	r.peerMu.Unlock()
	d.wake <- struct{}{} // Removals queued before the start go out now.
	go r.runRecoveryRemovals(ctx, d)
}

// stopRecoveryRemovals cancels, then joins, then drops the pending removals.
// It MUST be called after startRecoveryRemovals. Dropping is the fault window
// of a stopped bgp-rib: no recovery owner exists then, and a destination still
// holding a purged path keeps it until the next decision for its key.
func (r *RIBManager) stopRecoveryRemovals() {
	r.peerMu.Lock()
	d := r.removals
	r.removals = nil
	r.peerMu.Unlock()
	if d == nil {
		return
	}
	d.cancel()
	<-d.done
	r.peerMu.Lock()
	r.recoveryPending = nil
	r.peerMu.Unlock()
}

// queueRecoveryRemovalLocked appends one removal and wakes the dispatcher
// without blocking. The pending list is unbounded by design: it holds one
// entry per projected write whose source path was gone at its projection,
// never one per event. A forwarded write is checked only once a lifecycle
// removal of its source followed its received message, and each queued entry
// left ribOut, so the list stays below the source's routes times the
// destinations. Caller MUST hold peerMu.
func (r *RIBManager) queueRecoveryRemovalLocked(write sentLifecycleWrite) {
	r.recoveryPending = append(r.recoveryPending, write)
	if r.removals == nil {
		return
	}
	select {
	case r.removals.wake <- struct{}{}:
	default: // A wake is already pending; the worker takes the whole list.
	}
}

// runRecoveryRemovals is the dispatcher's worker. Its loop has no bound by
// design: it runs until stopRecoveryRemovals cancels ctx.
func (r *RIBManager) runRecoveryRemovals(ctx context.Context, d *recoveryRemovals) {
	defer close(d.done)
	for {
		select {
		case <-ctx.Done():
			return
		case <-d.wake:
		}
		r.peerMu.Lock()
		writes := r.recoveryPending
		r.recoveryPending = nil
		r.peerMu.Unlock()
		for _, write := range writes {
			if ctx.Err() != nil {
				return
			}
			d.send(ctx, write) //nolint:errcheck // the send logs its failure; each removal stands alone, so the rest still go
		}
	}
}

// sendRecoveryRemoval is the dispatcher's production send: the lifecycle
// write through the engine, under the dispatcher's context.
func (r *RIBManager) sendRecoveryRemoval(ctx context.Context, write sentLifecycleWrite) error {
	return r.updateRouteWithMetaContext(ctx, write.peer, write.command, sentLifecycleMeta(write))
}
