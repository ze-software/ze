// Design: docs/architecture/update-building.md -- one final ownership boundary
// RFC: standards/rfc/short/rfc4271.md -- source-scoped withdrawal and duplicate advertisements
// Related: adj_rib_out.go -- the existing per-recipient table
// Related: session_write.go -- caller holds writeMu through admission, write and flush
package reactor

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"log/slog"
	"slices"
	"sync"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

var errAdjOutProvenance = errors.New("outbound path has no valid source ownership")

// errAdjOutSession is the plugin protocol's retired-session refusal, so the
// update-route engine op classifies it with errors.Is and a plugin on either
// transport recognizes it as a definite non-delivery (rpc.UpdateRouteFailureTargetRetired).
var errAdjOutSession = rpc.ErrTargetSessionRetired
var errRawOwnership = errors.New("raw diagnostic bytes sent; session retired because outbound ownership cannot be determined")

// errAdjOutPolicy refuses received replay or recovery work whose original
// import-policy admission is absent or superseded. It is an error, never a
// silent no-op, so the caller keeps the work owed instead of counting it sent.
var errAdjOutPolicy = routeSourceEnded("outbound path was admitted under an import policy that is no longer current")

// adjOutWrite borrows one UPDATE's provenance. The pooled maps are bounded by
// native paths in one extended message and cleared before release. They are not
// a second recipient inventory. Callers MUST release after record or refusal.
type adjOutWrite struct {
	session   *Session
	table     *adjRIBOut
	encoding  *bgpctx.EncodingContext
	owners    map[adjOutKey]adjOutPath
	withdrawn map[adjOutKey]struct{}
	// bindings reserves every new source path through both filtering passes,
	// including proposals whose evicted source mapping no longer holds an ID.
	// Release drops these references after record retains the surviving slots.
	bindings map[adjOutSourceKey]uint32
	// owes, movers and refused stage this write's effects on owed keys:
	// the owner withdrawals it leaves to recovery, the forwarded writes of
	// keys already owed, and the replays refused at an owed key. allow
	// runs twice for a filtered body, so it stages per key, never applies;
	// applyStaged applies once after the last pass. An owe's bytes live in
	// oweNLRI, never in the body: see stageOwe.
	// announces and contested stage the announcement election (Data Flow
	// 3a): the source-bound announcements owed or merged into a record, and
	// the keys whose entry a candidate other than its owner reached.
	owes            map[adjOutKey]adjOutOwe
	oweNLRI         []byte
	movers          map[adjOutKey]adjOutPath
	refused         map[adjOutKey]struct{}
	expectedSkipped map[adjOutKey]struct{}
	sourceEnded     map[adjOutKey]struct{} // Held keys whose source can no longer send them.
	announces       map[adjOutKey]adjOutPath
	contested       map[adjOutKey]struct{}
	directHeldBack  map[adjOutKey]selectedOutput
	keyScratch      [nlrisplit.PrefixKeyScratchSize]byte
	removed         int
	suppressed      int
	heldForRIB      int
	source          *Peer
	policyEpoch     uint64
	sourceReceipt   uint64
	sourceSet       bool
	selected        bool
	pathSources     []wireu.SentPathSource
	raw             bool
	ordinals        map[family.Family]uint32
	// recoveryAnswers is not staged: both filter passes share it (recoveryOwedFor).
	recoveryAnswers []adjOutRecoveryAnswer
	// selectedRepeat is the selected write that may keep an equal installed
	// slot without writing it again (ordinarySelectedRepeat), nil otherwise.
	selectedRepeat *selectedWrite
	digester       receivedDigester
	// Counts come from the existing final-body record walk, before acceptance.
	announcedRoutes uint64
	withdrawnRoutes uint64
	// walk is the current section walk; allowVisit and recordVisit are its
	// visitors, bound once when the pool makes the write (adjOutSectionWalk).
	walk        adjOutSectionWalk
	allowVisit  func([]byte) bool
	recordVisit func([]byte) bool
}

var adjOutWritePool = sync.Pool{New: func() any {
	w := &adjOutWrite{
		owners:          make(map[adjOutKey]adjOutPath),
		withdrawn:       make(map[adjOutKey]struct{}),
		owes:            make(map[adjOutKey]adjOutOwe),
		movers:          make(map[adjOutKey]adjOutPath),
		refused:         make(map[adjOutKey]struct{}),
		expectedSkipped: make(map[adjOutKey]struct{}),
		sourceEnded:     make(map[adjOutKey]struct{}),
		announces:       make(map[adjOutKey]adjOutPath),
		contested:       make(map[adjOutKey]struct{}),
		directHeldBack:  make(map[adjOutKey]selectedOutput),
		ordinals:        make(map[family.Family]uint32),
	}
	w.allowVisit, w.recordVisit = w.allowNLRI, w.recordNLRI
	return w
}}

// beginAdjOut MUST be called under writeMu and paired with release. Captured
// Session identity and the teardown seal fence queued writes without acquiring
// Peer.mu (which precedes Session locks). The table's monotonic Session token
// additionally prevents an old writer from rebinding a replacement's frontier.
// Its mutex makes an old session's failure unable to clear replacement state.
// That table mutex stays held from a successful beginAdjOut until release, so
// code the writer runs in that window MUST NOT take it again: it reaches the
// table through the returned write, as owePathsLimitElections does. A
// sync.Mutex is not reentrant, and a second Lock parks the writer forever with
// writeMu held.
func (s *Session) beginAdjOut(raw bool) (*adjOutWrite, error) {
	if s.writeFailed != nil {
		return nil, s.writeFailed
	}
	if s.tearingDown.Load() {
		return nil, errAdjOutSession
	}
	if item := s.sentForward; item != nil {
		if item.destinationOwner != 0 {
			if item.peer == nil {
				return nil, errAdjOutSession
			}
			if item.peer.sourceOwner != item.destinationOwner {
				return nil, errAdjOutSession
			}
			if item.peer.establishedSession.Load() != s {
				return nil, errAdjOutSession
			}
			if s.initialReplay.Load() != item.destinationSession {
				return nil, errAdjOutSession
			}
		}
		if item.session != s {
			return nil, errAdjOutSession
		}
		if item.authority == adjOutUnspecified && !item.originated && item.endOfRIB == nil {
			return nil, errAdjOutProvenance
		}
		if item.bound != nil {
			if err := item.bound.current(item.peer, s); err != nil {
				return nil, err
			}
		} else if err := forwardedSourceEnded(item); err != nil {
			return nil, err
		}
		if item.authority == adjOutInitial {
			if err := s.checkInitialWrite(item); err != nil {
				return nil, err
			}
		}
		if item.authority == adjOutSelected {
			if err := item.selected.current(s); err != nil {
				return nil, err
			}
		}
		if item.peer != nil {
			s.adjOut = &item.peer.adjOut
		}
	}
	if s.adjOut == nil {
		s.adjOut = new(adjRIBOut)
	}
	s.adjOut.mu.Lock()
	if prior := s.adjOut.session; prior != nil && prior != s && prior.initialReplay.Load() > s.initialReplay.Load() {
		s.adjOut.mu.Unlock()
		return nil, errAdjOutSession
	}
	// The source may have ended since the checks above, and its departure owes a
	// withdrawal only for the routes this table holds. Asked again under the
	// table's mutex, either this write records its routes before the departure
	// reads the table, or it is refused.
	if err := forwardedSourceEnded(s.sentForward); err != nil {
		s.adjOut.mu.Unlock()
		return nil, err
	}
	if s.adjOut.session != s {
		s.adjOut.session = s
		s.adjOut.clearRoutes()
	}
	work, _ := adjOutWritePool.Get().(*adjOutWrite)
	work.session, work.table = s, s.adjOut
	if item := s.sentForward; item != nil {
		work.sourceReceipt = item.sourceReceipt
		if item.authority == adjOutSelected {
			if item.selected.retirement {
				work.source, work.sourceSet = item.receivedPeer, true
				work.policyEpoch = item.sourcePolicyEpoch
			}
		}
	}
	if len(s.pathsLimit) == 0 {
		work.selectedRepeat = work.ordinarySelectedRepeat()
	}
	work.raw = raw
	work.encoding = bgpctx.Registry.Get(s.sendCtxID)
	return work, nil
}

// forwardedSourceEnded refuses an item that carries a live source's route once
// that source's session has ended. These are authorized without a live source,
// so they pass:
//   - a retained write;
//   - a replay restore, whose source or retention lease handleReplayCommit
//     checked under this writeMu hold;
//   - the source removals of an elected retained route (retainedSource), whose
//     parent the round's write token covers under this writeMu hold
//     (recoveryAdmission.covers).
//
// It takes no lock: the caller holds the destination's writeMu.
func forwardedSourceEnded(item *fwdItem) error {
	if item == nil {
		return nil
	}
	if item.bound != nil {
		if !item.bound.source.live {
			return nil
		}
		source := &item.bound.source.lease.record.facts.source
		if !forwardSourceCurrent(source.info.peer, source.generation) {
			return errForwardNoSource
		}
		return nil
	}
	if item.authority != adjOutForwarded {
		return nil
	}
	if item.replayRestore {
		return nil
	}
	if item.retainedSource {
		return nil
	}
	if !forwardSourceCurrent(item.receivedPeer, item.receivedGeneration) {
		return errAdjOutProvenance
	}
	return nil
}

// exportOvertaken answers whether item forwards what an export policy decided before
// the received routes of the peer were last settled as a whole
// (Peer.exportSettledFrom). An announcement of it would send what the policy in force
// has not judged, and that policy already answered for the route. A withdrawal of it
// can still be owed (exportOvertakes).
//
// Only a forward carries the generation of the chain that judged it. The writer
// judges an originated route itself, and an owner sends the other kinds again.
//
// RFC 4271 Section 9.1.3: "All routes in the Loc-RIB are processed into
// Adj-RIBs-Out according to configured policy."
func (item *fwdItem) exportOvertaken() bool {
	if item.authority != adjOutForwarded {
		return false
	}
	if item.peer == nil {
		return false
	}
	return item.exportGeneration < item.peer.exportSettledFrom.Load()
}

// exportOvertakes answers whether the route in entry stands against a withdrawal of the
// overtaken item: a newer policy sent or confirmed it, from the UPDATE of item or a
// later one. Every other withdrawal is still owed. The caller MUST have checked that
// item is overtaken and that its source owns entry.
func (item *fwdItem) exportOvertakes(entry *adjRIBOutRoute) bool {
	if item.sourceMessageID == 0 {
		return false
	}
	if entry.owner.message < item.sourceMessageID {
		return false
	}
	return entry.judged > item.judgedGeneration()
}

// judgedGeneration answers what adjRIBOutRoute.judged records for a write of item. A
// nil item is a direct write, which no forward chain judged.
func (item *fwdItem) judgedGeneration() uint32 {
	if item == nil {
		return 0
	}
	if item.authority != adjOutForwarded {
		return 0
	}
	return uint32(item.exportGeneration) //nolint:gosec // a count of policy changes
}

// settleExportFrom raises exportSettledFrom to generation. Safe for concurrent use.
func (p *Peer) settleExportFrom(generation uint64) {
	for {
		current := p.exportSettledFrom.Load()
		if current >= generation {
			return
		}
		if p.exportSettledFrom.CompareAndSwap(current, generation) {
			return
		}
	}
}

// release MUST follow beginAdjOut on every path, while writeMu is still held.
func (w *adjOutWrite) release() {
	w.table.mu.Unlock()
	for _, id := range w.bindings {
		fwdPathIDs.release(id)
	}
	clear(w.bindings)
	clear(w.owners)
	clear(w.withdrawn)
	w.clearStaged()
	clear(w.ordinals)
	clear(w.recoveryAnswers) // Drops the Peer references a pooled write would keep alive.
	w.recoveryAnswers = w.recoveryAnswers[:0]
	w.session, w.table = nil, nil
	w.encoding = nil
	w.removed, w.suppressed, w.heldForRIB = 0, 0, 0
	w.source, w.pathSources = nil, nil
	w.selectedRepeat = nil
	w.sourceSet = false
	w.selected = false
	w.policyEpoch = 0
	w.sourceReceipt = 0
	w.announcedRoutes, w.withdrawnRoutes = 0, 0
	adjOutWritePool.Put(w)
}

// adjOutKeyFor computes the Adj-RIB-Out route key for a single
// destination-framed NLRI using the same ADD-PATH stripping and native identity
// normalization that adjOutWrite.allow and adjOutWrite.recordNLRI use.
// RFC 8277 Section 2.4: "Upon reception, the value of the Compatibility field
// MUST be ignored." RFC 7911 Section 3: "In order to carry the Path Identifier
// in an UPDATE message, the NLRI encoding MUST be extended by prepending the
// Path Identifier field, which is of four octets."
func adjOutKeyFor(encoding *bgpctx.EncodingContext, fam family.Family, raw []byte, withdraw bool, scratch []byte) (adjOutKey, error) {
	key := adjOutKey{addPath: encoding.AddPathFor(fam)}
	id := uint32(0)
	if key.addPath {
		if len(raw) < 4 {
			return key, errAdjOutProvenance
		}
		id = binary.BigEndian.Uint32(raw)
		raw = raw[4:]
	}
	// RFC 8277 Section 2.4 and RFC 7911 Section 5.
	err := fwdPathKeyFor(&key.path, fam, id, raw, withdraw, scratch)
	return key, err
}

// walkAnnouncedNLRI walks every announced NLRI in body (legacy IPv4 unicast
// NLRI first, then each MP_REACH_NLRI attribute in wire order) using the same
// nlrisplit.Get framing as adjOutWrite.filter. Returning false from visit stops
// the walk early.
func walkAnnouncedNLRI(body []byte, encoding *bgpctx.EncodingContext, visit func(fam family.Family, raw []byte, multiprotocol bool, occurrence int) bool) error {
	sec, err := wire.ParseUpdateSections(body)
	if err != nil {
		return err
	}
	stopped := false
	if legacy := sec.NLRI(body); len(legacy) > 0 {
		split := nlrisplit.Get(family.IPv4Unicast)
		if split == nil {
			return errAdjOutProvenance
		}
		occ := 0
		_, err = split(legacy, encoding.AddPathFor(family.IPv4Unicast), func(raw []byte) bool {
			keep := visit(family.IPv4Unicast, raw, false, occ)
			occ++
			if !keep {
				stopped = true
				return false
			}
			return true
		})
		if err != nil {
			return err
		}
		if stopped {
			return nil
		}
	}
	attrs := sec.Attrs(body)
	iter := attribute.NewAttrIterator(attrs)
	for code, _, value, ok := iter.Next(); ok; code, _, value, ok = iter.Next() {
		if code != attribute.AttrMPReachNLRI {
			continue
		}
		fam, off, cause := pathsLimitMP(value, true)
		if cause != nil {
			return cause
		}
		nlriBytes := value[off:]
		if len(nlriBytes) == 0 {
			continue
		}
		split := nlrisplit.Get(fam)
		if split == nil {
			return errAdjOutProvenance
		}
		occ := 0
		_, err = split(nlriBytes, encoding.AddPathFor(fam), func(raw []byte) bool {
			keep := visit(fam, raw, true, occ)
			occ++
			if !keep {
				stopped = true
				return false
			}
			return true
		})
		if err != nil {
			return err
		}
		if stopped {
			return nil
		}
	}
	if iter.Remaining() != 0 {
		return wire.ErrUpdateTruncated
	}
	return nil
}

// key follows registered native identity rather than a family enumeration.
// RFC 8277 Section 2.4: "Upon reception, the value of the Compatibility field
// MUST be ignored." RFC 7911 Section 3: "In order to carry the Path Identifier
// in an UPDATE message, the NLRI encoding MUST be extended by prepending the
// Path Identifier field, which is of four octets."
func (w *adjOutWrite) key(fam family.Family, raw []byte, withdraw bool) (adjOutKey, error) {
	return adjOutKeyFor(w.encoding, fam, raw, withdraw, w.keyScratch[:])
}

// recoverySpares reports whether the owed record of an ADD-PATH identifier's
// prefix spares owner's path (adjOutOwed.spares): a recovery is owed per
// prefix, identifier zero (oweDeparture). With no record nothing is spared.
// demotion is a limited election's withdrawal of a path that its plan judged.
// It spares a path of a source the round excluded only while that path's
// session is up or its end is still being delivered: the RIB did not rank the
// path then. Once the end was delivered, the plan has decided the path
// (recoveryAdmission.judgeEndedPath).
func (w *adjOutWrite) recoverySpares(key adjOutKey, owner adjOutPath, demotion bool) bool {
	prefix := key
	prefix.path.received = 0
	record := w.table.owed[prefix]
	if record == nil {
		return false
	}
	if !record.spares(owner) {
		return false
	}
	if !demotion {
		return true
	}
	if adjOutOwnerSessionCurrent(owner) {
		return true
	}
	return sourceReceipts.receiptOpen(owner.sourceReceipt)
}

func adjOutSameOwner(a, b adjOutPath) bool {
	return a.source == b.source && a.received == b.received && a.addPath == b.addPath
}

func (w *adjOutWrite) sourceBound() bool {
	item := w.session.sentForward
	return item != nil && item.authority != adjOutUnspecified
}

// isDirectOriginWrite reports whether item represents a direct-rail route
// origination (announce, session-up direct replay, or direct rebuild of an
// empty slot) rather than a configured static/default/plugin route or a
// source-bound write.
func isDirectOriginWrite(item *fwdItem) bool {
	if item == nil {
		return false
	}
	if !item.originated {
		return false
	}
	if item.configStatic {
		return false
	}
	if item.reconcileConfigured {
		return false
	}
	if item.legacyOriginFallback {
		return false
	}
	return item.authority == adjOutUnspecified
}

// isBoundExpected reports whether this write is an adjOutExpected write bound
// to a captured destination owner and session. Only bound Expected
// announcements answer for the keys left alone (keysLeftAlone).
func (w *adjOutWrite) isBoundExpected() bool {
	item := w.session.sentForward
	return item != nil && item.authority == adjOutExpected &&
		item.destinationOwner != 0 && item.destinationSession != 0
}

// ordinarySelectedRepeat answers the selected write whose route may already be
// installed: an issued local origin or an admitted received path, whose lease
// beginAdjOut checked. An explicit refresh always takes its usual final write.
// There is nothing to compare on the first selection of a key.
func (w *adjOutWrite) ordinarySelectedRepeat() *selectedWrite {
	item := w.session.sentForward
	// refuse-by-default: guards allow -- a direct write carries no selecting process and cannot earn a selected receipt
	if item == nil {
		return nil
	}
	if item.authority != adjOutSelected {
		return nil
	}
	work := item.selected
	if work.refresh {
		return nil
	}
	if work.origin.record == nil {
		// refuse-by-default: guards allow -- a write with neither an issued origin nor a source lease leaves settleRetained nothing to recheck
		if work.source.lease == nil {
			return nil
		}
	}
	if work.retirement {
		return nil
	}
	// refuse-by-default: guards allow -- an unadvertised native selection has no installed slot to retain
	if _, found := w.table.selectedPaths[work.output.key]; !found {
		return nil
	}
	return work
}

// allow keeps ordinary ownership across message IDs and sessions so a reconnected GR source can withdraw retained paths.
// RFC 4271 Section 9.2: "A BGP speaker SHOULD NOT advertise a given feasible BGP route from its Adj-RIB-Out
// if it would produce an UPDATE message containing the same BGP route as was previously advertised."
// RFC 7911 Section 5: "If a BGP speaker receives a message to withdraw a
// prefix with a Path Identifier not seen before, it SHOULD silently ignore it."
func (w *adjOutWrite) allow(fam family.Family, raw []byte, withdraw, multiprotocol bool, occurrence int, sig adjRIBOutSignature, readable bool) (bool, error) {
	key, err := w.key(fam, raw, withdraw)
	if err != nil {
		return false, err
	}
	entry := w.table.routes[key]
	var owner adjOutPath
	if w.sourceBound() {
		item := w.session.sentForward
		owner, err = item.writePath(fam, raw, withdraw, multiprotocol, occurrence)
		if err != nil {
			return false, err
		}
		// The owner's session generation and revocation epoch tell a departure
		// whether the source still owns the path. An expected write takes
		// the exact receipt's owner, under the request's epoch.
		owner.generation = item.receivedGeneration
		owner.policyEpoch = item.sourcePolicyEpoch
		owner.sourceReceipt = item.sourceReceipt
		if owner.source != nil {
			source := sourceReceipts.recoverySource(item.sourceReceipt, owner.source.sourceOwner)
			if source.ok {
				owner.connectionID = source.info.filterInfo.ConnectionID
			}
		}
		if owner.source != nil {
			owner.revocation = owner.source.forwardRevocation.Load()
		}
		// RFC 8212 Section 3 (sourcePolicyCurrent): a received announcement
		// admitted under a superseded or unrecorded import policy is refused
		// before it binds an identifier, is owed or elected, or is staged as
		// a recovery survivor. Withdrawals are never fenced here: a current
		// explicit withdrawal and an exact-owner removal keep their
		// authority. An expected write is fenced below, after its revision
		// check, on the exact receipt's owner and the request's epoch
		// (sentOwnerCurrent). A forwarded announcement is
		// dropped as the import policy would drop it, but for one that the
		// worker judged before the policy changed (judgedEpoch); a replay or recovery
		// survivor fails, so the work stays owed rather than reported sent.
		if !withdraw && item.authority != adjOutExpected && item.authority != adjOutUnspecified {
			if !sourcePolicyCurrent(owner.source, owner.policyEpoch) {
				if item.authority != adjOutForwarded {
					return false, errAdjOutPolicy
				}
				epoch, judged := item.judgedEpoch(owner.source, owner.policyEpoch)
				if !judged {
					if item.replayRestore {
						w.sourceEnded[key] = struct{}{}
					}
					return false, nil
				}
				owner.policyEpoch = epoch
			}
		}
		overtaken := item.exportOvertaken()
		if overtaken && !withdraw {
			return false, nil
		}
		if key.addPath {
			if owner.source != nil {
				if !withdraw || item.authority == adjOutForwarded || (item.authority == adjOutExpected && w.session.isPolicyDenialWithdrawal()) {
					// RFC 7911 Section 2: the recipient's path identity
					// survives a source-cache mapping's eviction.
					if w.bindSourcePath(&key, entry, owner, withdraw) {
						binary.BigEndian.PutUint32(raw, key.path.received)
						entry = w.table.routes[key]
					}
				}
			}
		}
		switch item.authority {
		case adjOutUnspecified:
			return false, errAdjOutProvenance
		case adjOutForwarded:
			if owner.source == nil {
				return false, errAdjOutProvenance
			}
			owner.message = item.sourceMessageID
			if !withdraw {
				if item.replayRestore {
					break
				}
				if w.offersRetained(key, owner) {
					if w.leavesRetained(key, entry, owner) {
						return false, nil
					}
					break
				}
				if newerSessionHolds(key, entry, owner) {
					return false, nil
				}
				if w.oweAnnouncement(fam, key, entry, owner, raw) {
					return false, nil
				}
				break
			}
			// refuse-by-default: guards allowNLRI -- a forwarded withdrawal
			// still carrying fwdPathIDUnassigned after bindSourcePath names a
			// path neither the source mapping nor this recipient's ingress
			// index knows, so it was never advertised here. The placeholder
			// is no outgoing identifier: it must not stage a mover of the
			// per-prefix owed record or drop a released receipt, and a
			// local or API path explicitly numbered 0 is not its target.
			// RFC 7911 Section 5: "If a BGP speaker receives a message to
			// withdraw a prefix with a Path Identifier not seen before, it
			// SHOULD silently ignore it."
			if key.addPath {
				if key.path.received == fwdPathIDUnassigned {
					return false, nil
				}
			}
			if overtaken && entry != nil && adjOutSameOwner(entry.owner, owner) {
				if item.exportOvertakes(entry) {
					return false, nil
				}
			}
			// RFC 4271 Section 9.2: a withdrawal of a key whose replacement
			// is being elected may kill the chosen route, so it makes its
			// source a mover of the record.
			w.stageMover(key, owner)
			// RFC 4271 Section 3.1: "the IP prefix that expresses the
			// destination for a previously advertised route can be
			// advertised in the WITHDRAWN ROUTES field". A key this
			// recipient holds no record of was never advertised to it, so
			// neither a received nor a synthesized withdrawal is sent: a
			// path held ineligible from its first receipt, or refused by an
			// egress gate before any announcement, stays silent.
			if entry == nil {
				// The source withdrew a receipt an invalidation removed: no
				// abort restore may bring it back.
				w.table.dropReleasedOwner(key, owner)
				return false, nil
			}
			if !adjOutSameOwner(entry.owner, owner) {
				return false, nil
			}
		case adjOutExpected:
			var exact adjOutPath
			// window is the released record's invalidation stamp, zero for
			// a live entry.
			var window uint64
			if entry == nil {
				// A receipt an open invalidation removed is re-sent by its
				// abort restore.
				released, held := w.releasedReceipt(key, owner.revision, withdraw)
				if !held {
					if !withdraw && w.isBoundExpected() {
						w.expectedSkipped[key] = struct{}{}
					}
					return false, nil
				}
				exact, window = released.owner, released.window
			}
			if !withdraw && w.table.owed[key] != nil {
				// A bgp-rib replay of an owed key replays the route being
				// replaced; the recovery write answers the replay instead.
				w.refused[key] = struct{}{}
				if w.isBoundExpected() {
					w.expectedSkipped[key] = struct{}{}
				}
				return false, nil
			}
			if entry != nil && entry.revision != owner.revision && !withdraw {
				// RFC 8212 Section 3 (sentOwnerCurrent): an abort restore
				// whose key a recovery survivor took while the receipt was
				// released is one candidate among several. It is owed, so
				// the recovery election chooses between the survivor and the
				// restored path, as a contested initial replay is.
				w.oweReleasedRestore(fam, key, entry, owner.revision, item.sourcePolicyEpoch, raw)
				if w.isBoundExpected() {
					w.expectedSkipped[key] = struct{}{}
				}
				return false, nil
			}
			if entry != nil {
				if owner.revision == 0 {
					if !withdraw && w.isBoundExpected() {
						w.expectedSkipped[key] = struct{}{}
					}
					return false, nil
				}
				if entry.revision != owner.revision {
					if !withdraw && w.isBoundExpected() {
						w.expectedSkipped[key] = struct{}{}
					}
					return false, nil
				}
				exact = entry.owner
			}
			owner = exact
			// RFC 8212 Section 3 (sentOwnerCurrent): the reactor decides
			// whether the re-send is admitted. A live entry re-announces
			// only under its own admission while it is the live one; a
			// released receipt only as the abort restore of the
			// invalidation that released it. The request's epoch must be
			// the live one either way, and the source Peer must still
			// exist. The entry is then owned under that epoch, so a
			// restored receipt is current again. Its removal is never
			// fenced, and a local owner has no import policy.
			if !withdraw {
				if !sentOwnerCurrent(owner, window, item.sourcePolicyEpoch) {
					if w.isBoundExpected() {
						w.sourceEnded[key] = struct{}{}
					}
					return false, nil
				}
				if owner.source != nil {
					owner.policyEpoch = item.sourcePolicyEpoch
				}
			}
		case adjOutInitial:
			if owner.source != item.receivedPeer {
				return false, errAdjOutProvenance
			}
			if withdraw {
				return false, nil
			}
			owner.message = item.sourceMessageID
			// A replay meeting a contested, foreign-owned, owed or
			// tombstoned key is one candidate among several and is owed. From
			// the entry's own uncontested owner it is refused: bgp-rib
			// replays only a revision still current in its Adj-RIB-In, so the
			// entry holds that revision or another of the same source.
			if w.oweAnnouncement(fam, key, entry, owner, raw) {
				return false, nil
			}
			if entry != nil {
				return false, nil
			}
		case adjOutRecovery:
			// The admission's per-key fence ran under writeMu before any
			// section. A denied survivor withdraws this old owner, not a path
			// attributed to the denied source.
			if !withdraw {
				// The admission's own survivor write: never owed, no mover.
				// writePath answers the bare receivedPeer when provenance is
				// nil, so a section without one would otherwise install an
				// originated-looking owner.
				if owner.source == nil {
					return false, errAdjOutProvenance
				}
				owner.message = item.sourceMessageID
				w.contested[key] = struct{}{}
				break
			}
			if entry == nil {
				return false, nil
			}
			if key.addPath && adjOutOwnerSessionCurrent(entry.owner) {
				// A departure withdraws an ADD-PATH identifier only while
				// the departed source's ended session or revoked binding
				// owns it: the reconnected session's newer path, a live
				// session's path whose import admission is superseded, or
				// an originated one, is never withdrawn for an old DOWN.
				// A PATHS-LIMIT demotion withdraws a current path the RIB
				// ranked outside the peer's limit, a policy-stale one
				// included.
				// draft-abraitis-idr-addpath-paths-limit Section 1
				if !item.pathsLimitDemotion {
					return false, nil
				}
			}
			if key.addPath && w.recoverySpares(key, entry.owner, item.pathsLimitDemotion) {
				// RFC 4724 Section 4.2: nor is a newer session's path
				// that ended under graceful restart, which no departure
				// the record carries covers.
				return false, nil
			}
			owner = entry.owner
		case adjOutSelected:
			if item.selected == nil {
				return false, errAdjOutProvenance
			}
			if withdraw {
				// Selected retirement names the existing destination slot, not
				// the replacement candidate's source or received Path Identifier.
				if entry == nil {
					return false, nil
				}
				if !entry.hasSelection() {
					return false, nil
				}
				if !item.selected.owns(*entry.selection) {
					return false, nil
				}
				if entry.selection.revision > item.selected.output.revision {
					return false, errSelectedRevision
				}
				if item.selected.retirement {
					if key != item.selected.retireKey {
						return false, errAdjOutProvenance
					}
				}
				owner = entry.owner
				break
			}
			if owner.source == nil {
				// beginAdjOut checked this actual origin lease under writeMu.
				// A caller's origin kind or a missing received source is not
				// admission: an uninitialized lease fails current before here.
				if item.selected.origin.record == nil {
					return false, errAdjOutProvenance
				}
			} else {
				owner.message = item.sourceMessageID
			}
			// Slot ownership rule: while a direct-rail route holds this slot,
			// the RIB's selected announcement is held back (not written to the
			// wire, no sent event) and recorded as displaced so direct
			// withdrawal hands the prefix back to the RIB.
			if entry != nil && entry.directHeld {
				if d, ok := w.table.displacedEntry(key); ok && item.selected.output.owner.SameIncarnation(d.owner) {
					if d.revision > item.selected.output.revision {
						return false, errSelectedRevision
					}
				}
				if w.directHeldBack == nil {
					w.directHeldBack = make(map[adjOutKey]selectedOutput)
				}
				w.directHeldBack[key] = item.selected.output
				return false, nil
			}
		}
	}
	if withdraw {
		item := w.session.sentForward
		if item != nil && item.forbidWithdrawals {
			return false, nil // Unowned stale batch cannot identify which local revision holds the key.
		}
		// An accepted legacy registry entry has no candidate receipt. It may
		// retire its direct output, but MUST NOT remove a later selected
		// owner. source == nil alone cannot distinguish these: selected local
		// output also has no received source. The actual selection owner is
		// recorded under this same final socket/table lock. Manual API writes
		// carry no registry restriction and keep their existing semantics.
		if item != nil && item.registryRetirement && entry.hasSelection() {
			return false, nil
		}
		// Direct withdrawal on a slot currently held by the RIB's selected
		// route (and no direct route) is held back so the withdrawal cannot
		// remove the RIB's route from the peer (spec item 15).
		// The withdrawal that stands in for a refused announcement is held back
		// too, and not counted: nobody asked to withdraw that route.
		if !w.sourceBound() && entry != nil && !entry.directHeld && entry.hasSelection() {
			if item == nil || item.refusedAfter == 0 {
				w.heldForRIB++
			}
			return false, nil
		}
		own := item != nil && item.ownRouteWithdrawal
		if own && entry == nil {
			return false, nil // Nothing under the key to withdraw.
		}
		if own && entry.owner.source != nil {
			return false, nil // Another source's route, which this request does not name.
		}
		if own && entry.hasSelection() {
			return false, nil // RIB-selected local output, which a non-stale unowned removal does not name.
		}
		if own && item.refusedAfter != 0 && entry.revision > item.refusedAfter {
			return false, nil // Sent after the refused announcement began (fwdItem.refusedAfter).
		}
		if item != nil && entry != nil && item.sparesSlotOf(entry.originSlot()) {
			return false, nil // Another kind of origin sent this route, and it still stands.
		}
		if w.owesWithdrawal(key, entry) {
			w.owes[key] = w.stageOwe(fam, raw)
			return false, nil
		}
		w.withdrawn[key] = struct{}{}
		return true, nil
	}
	if limited := w.session.sentForward; limited != nil && limited.slots.stops(entry) {
		if limited.withheld != nil {
			limited.withheld.add(key, withheldTaken)
		}
		return false, nil // Another owner took the slot after the rail had looked at it.
	}
	if entry != nil && entry.directHeld && w.reconcilesConfigured() {
		return false, nil // A policy reload announces nothing new, so the direct route stays.
	}
	// One slot is held by its local signature or by its received digest, never
	// by both: holdsLocal refuses a source-owned slot and holdsReceived a local one.
	held := w.holdsReceived(key, entry, owner, raw)
	if !held && readable {
		held = w.holdsLocal(key, entry, raw, sig)
	}
	if held {
		if w.selectedRepeat != nil {
			retained, retainErr := w.retainSelected(key, entry)
			if retainErr != nil {
				return false, retainErr
			}
			held = retained
		} else if owner.source == nil {
			held = w.suppressesLocalDuplicate()
			direct := isDirectOriginWrite(w.session.sentForward)
			if held && !entry.hasSelection() && (direct || !entry.directHeld) && !w.repeatsOperator(entry) {
				// Two origins announce one route, and the second writes nothing. It
				// stands behind the slot from here, so that a refusal or the end of the
				// first does not take the route back. A participant leaves the slot of
				// an operator's command to the operator, and a configured route and a
				// named commit's leave that of a direct route to its owner.
				w.recordOrigin(entry)
			}
		}
	}
	if held {
		// RFC 4271 Section 9.2: "A BGP speaker SHOULD NOT advertise a given feasible BGP route from its Adj-RIB-Out
		// if it would produce an UPDATE message containing the same BGP route as was previously advertised."
		// The policy of this write accepts what the peer holds.
		entry.judged = max(entry.judged, w.session.sentForward.judgedGeneration())
		w.suppressed++
		return false, nil
	}
	w.owners[key] = owner
	return true, nil
}

// reconcilesConfigured reports whether the write offers a configured route again
// after a change of export policy (Peer.reconcileConfiguredRoutes). A direct route
// that holds the slot had replaced the configured one, and still does: when the
// policy denies the direct route, its own replay gives the configured one back
// (denialGivesBack). A slot the RIB selected is not spared. The RIB offers its route
// again after this pass, and where the policy denies that one, nobody else would
// send the configured route. Caller MUST hold writeMu.
func (w *adjOutWrite) reconcilesConfigured() bool {
	item := w.session.sentForward
	return item != nil && item.reconcileConfigured
}

// comparesLocal reports whether this write's local announcements are compared
// with their installed slots, so filter reads their signature.
func (w *adjOutWrite) comparesLocal() bool {
	if !w.sourceBound() {
		return true
	}
	if w.selectedRepeat != nil && w.selectedRepeat.origin.record != nil {
		return true
	}
	return w.isReconcileLocal()
}

// suppressesLocalDuplicate reports whether a non-selected local write whose
// final wire signature matches the existing Adj-RIB-Out entry may be suppressed.
func (w *adjOutWrite) suppressesLocalDuplicate() bool {
	if !w.sourceBound() {
		return true
	}
	return w.isReconcileLocal()
}

// metaReconcile reports whether sent-event metadata marks a post-commit export
// reconciliation refresh of a non-selected local Adj-RIB-Out route.
func metaReconcile(meta map[string]any) bool {
	v, ok := meta[bgptypes.ReconcileMeta].(bool)
	return ok && v
}

// isReconcileLocal reports whether this write carries the local export
// reconciliation marker so holdsLocal suppresses unchanged local routes even
// when authority is adjOutExpected (sourceBound).
func (w *adjOutWrite) isReconcileLocal() bool {
	return w.session != nil && metaReconcile(w.session.sentMeta)
}

// noteSuppressed counts each withheld path once, after a complete filter pass.
func (w *adjOutWrite) noteSuppressed() {
	if w.suppressed == 0 {
		return
	}
	w.table.recordSuppressed(w.suppressed)
	// The arguments are boxed before slog reads the level, so a disabled line
	// would cost allocations for each UPDATE a policy reload leaves unwritten.
	lg := sessionLogger()
	if !lg.Enabled(context.Background(), slog.LevelDebug) {
		return
	}
	lg.Debug("announce suppressed: peer holds the final wire advertisement",
		"peer", w.session.settings.Address, "routes", w.suppressed)
}

// holdsLocal compares normalized outgoing bytes. Admission has already bound
// the family and ADD-PATH presence and identifier in key. A replacement for a
// withdrawal or earlier announcement in this body must still reach the wire.
func (w *adjOutWrite) holdsLocal(key adjOutKey, entry *adjRIBOutRoute, raw []byte, sig adjRIBOutSignature) bool {
	if w.raw {
		return false
	}
	if entry == nil {
		return false
	}
	if entry.owner.source != nil {
		return false
	}
	if entry.signature == nil {
		return false
	}
	if _, withdrawn := w.withdrawn[key]; withdrawn {
		return false
	}
	if _, announced := w.owners[key]; announced {
		return false
	}
	if metaReplayKind(w.session.sentMeta).IsReplay() && !w.isReconcileLocal() {
		return false
	}
	// A direct announce meeting a slot that is not yet direct-held (for
	// example, a RIB-selected local route or configured route with identical
	// attributes) must still take the slot so directHeld and displacedRIB are
	// recorded on the entry.
	if isDirectOriginWrite(w.session.sentForward) && !entry.directHeld {
		return false
	}
	return sig.equal(entry.signature) && adjOutExactNLRI(entry, key, raw)
}

// bindSourcePath uses the recipient's ingress index, never an evictable cache
// mapping. The caller MUST hold the table mutex, supply a source-owned ADD-PATH
// key, and patch only its private wire buffer when the outgoing ID changes.
// Unknown withdrawals do not allocate. A new announcement that meets another
// owner's slot gets a reserved identifier rather than replacing that path.
// RFC 7911 Section 2: "However, the Path Identifier MUST be assigned in such
// a way that the BGP speaker is able to use the (Prefix, Path Identifier) to
// uniquely identify a path advertised to a neighbor."
func (w *adjOutWrite) bindSourcePath(key *adjOutKey, entry *adjRIBOutRoute, owner adjOutPath, withdraw bool) bool {
	if entry != nil {
		if adjOutSameOwner(entry.owner, owner) {
			return false
		}
	}
	sourceKey := adjOutSourceKeyFor(key, owner)
	id, found := w.table.sourcePaths[sourceKey]
	if !found {
		stagedID, staged := w.bindings[sourceKey]
		if !staged {
			if withdraw {
				return false
			}
			stagedID = key.path.received
			_, stagedSlot := w.owners[*key]
			// RFC 7911 Section 2: a receipt another source released keeps
			// its slot, so its abort restore finds it free.
			heldSlot := w.table.releasedByOther(*key, owner)
			if entry != nil || stagedSlot || heldSlot {
				stagedID = fwdPathIDs.reserve()
			} else {
				// The source mapping may already have been evicted. Keep
				// this proposal out of later collision allocations too.
				fwdPathIDs.retain(stagedID)
			}
			if w.bindings == nil {
				w.bindings = make(map[adjOutSourceKey]uint32)
			}
			w.bindings[sourceKey] = stagedID
		}
		id = stagedID
	}
	if id == key.path.received {
		return false
	}
	key.path.received = id
	return true
}

// adjOutOwe is one staged owner withdrawal: the family and the
// destination-framed NLRI, in the write's oweNLRI.
type adjOutOwe struct {
	family family.Family
	nlri   []byte
}

// stageOwe copies raw into the write's own storage. raw points into the body
// being written, and the body does not hold still until applyStaged: when a
// pass removes a path, writeUpdateBody materializes the shorter body and
// copies it over the session write buffer the original sat in, so an owed
// path that stood before an emitted one would be read back as the emitted
// one. A mixed UPDATE that withdraws a route the source owns at this client
// and announces another is that shape: the withdrawal is owed, the
// announcement is written, and an owe read back from the rewritten buffer
// would ask the RIB about the announced prefix while the withdrawn one never
// reached the wire.
// RFC 4271 Section 9.2: "All newly installed routes and all newly unfeasible
// routes for which there is no replacement route SHALL be advertised to its
// peers by means of an UPDATE message."
// Each owe is a full slice expression, so no later append writes into it. A
// staged owe still reads the bytes it was given when an append reallocates
// oweNLRI, because the older array is never written again. Bounded by the
// NLRI octets of one extended message; clearStaged empties it.
func (w *adjOutWrite) stageOwe(fam family.Family, raw []byte) adjOutOwe {
	start := len(w.oweNLRI)
	w.oweNLRI = append(w.oweNLRI, raw...)
	end := len(w.oweNLRI)
	return adjOutOwe{family: fam, nlri: w.oweNLRI[start:end:end]}
}

// owesWithdrawal reports whether this admitted withdrawal is left to the
// destination's recovery worker instead of being emitted. It is, for a
// source-owned key at a destination without ADD-PATH send for the family,
// when the writer is source-bound (a forwarded owner withdrawal, received or
// synthesized, or a bgp-rib lifecycle removal), a recovery owner is
// registered, and that owner receives the owning source's UPDATEs
// (adjOutWrite.recoveryOwedFor, one answer per source per write). A recovery
// write is the decision itself and is never owed.
// RFC 4271 Section 9.2: "All newly installed routes and all newly unfeasible
// routes for which there is no replacement route SHALL be advertised to its
// peers by means of an UPDATE message." Whether a replacement exists is the
// RIB's election, so the bare withdrawal is not this writer's to send.
func (w *adjOutWrite) owesWithdrawal(key adjOutKey, entry *adjRIBOutRoute) bool {
	if entry == nil {
		return false
	}
	if entry.owner.source == nil {
		return false
	}
	if key.addPath {
		return false
	}
	if !w.sourceBound() {
		return false
	}
	if w.session.isPolicyDenialWithdrawal() {
		return false
	}
	switch w.session.sentForward.authority {
	case adjOutForwarded, adjOutExpected:
	case adjOutUnspecified, adjOutRecovery, adjOutInitial, adjOutSelected:
		return false
	}
	return w.recoveryOwedFor(entry.owner.source)
}

// oweAnnouncement reports whether a source-bound announcement (forwarded or
// initial replay) is left to the destination's recovery worker instead of
// being emitted, and stages its effects. At a destination without ADD-PATH
// send for the family, an announcement that meets a contested entry, an
// entry another owner holds, an owed record or a tombstone is one candidate
// among several: it sets the contested bit, and, while a recovery owner
// receives its source's UPDATEs, it owes the key with an empty excluded set
// or merges into the record. The first route of a key, and an uncontested
// owner's own re-announcement, is the election and is written as today.
// RFC 7947 Section 2.1: "the route server SHOULD perform one or more BGP
// Decision Processes to select routes for subsequent advertisement to its
// clients".
func (w *adjOutWrite) oweAnnouncement(fam family.Family, key adjOutKey, entry *adjRIBOutRoute, owner adjOutPath, raw []byte) bool {
	if key.addPath {
		return false // Every path reaches an ADD-PATH destination.
	}
	record := w.table.owed[key]
	if !adjOutContests(entry, owner, record != nil, w.table.tombstoned(key)) {
		return false
	}
	w.contested[key] = struct{}{}
	if !w.recoveryOwedFor(owner.source) {
		return false
	}
	w.announces[key] = owner
	if record == nil {
		w.owes[key] = w.stageAnnouncementOwe(fam, key, raw)
	}
	return true
}

// offersRetained reports whether this write is the offer, by a policy reload or
// an interface re-advertisement, of a route whose source session ended and which
// the replaying process retains (relayRetainedRun), and which no election can
// decide. leavesRetained decides it instead. Every other retained offer goes to
// the election as a live one does (oweAnnouncement).
func (w *adjOutWrite) offersRetained(key adjOutKey, owner adjOutPath) bool {
	switch w.session.sentForward.relay {
	case fwdRelayPolicyReload, fwdRelayReadvertise:
		if forwardSourceCurrent(owner.source, owner.generation) {
			return false
		}
		return !w.electsRetained(key, owner)
	case fwdRelayNone, fwdRelayStored, fwdRelayValidation:
		return false
	}
	return false
}

// electsRetained reports whether an election can decide a retained offer: the
// process that answers elections receives the source, and the end of the source's
// session was delivered. Before that delivery an election passes over the route.
func (w *adjOutWrite) electsRetained(key adjOutKey, owner adjOutPath) bool {
	if key.addPath {
		return false // Every path reaches an ADD-PATH destination.
	}
	if !w.recoveryOwedFor(owner.source) {
		return false
	}
	return !sourceReceipts.receiptOpen(owner.sourceReceipt)
}

// newerSessionHolds reports whether the key's entry is the same path from a
// newer session of owner's source. A retained offer of the older session must
// not take its place. Ownership equality ignores the session, so
// oweAnnouncement sees no contest between the two.
func newerSessionHolds(key adjOutKey, entry *adjRIBOutRoute, owner adjOutPath) bool {
	if key.addPath {
		return false
	}
	if entry == nil {
		return false
	}
	if entry.owner.generation <= owner.generation {
		return false
	}
	return adjOutSameOwner(entry.owner, owner)
}

// leavesRetained reports whether a retained route that offersRetained names is
// left unsent because the key has another holder: an owed record, whose election
// answers it, another source's route, or a route of the same source's newer
// session. With none of them no other candidate is on its way, or its own offer
// meets this route and is elected (oweAnnouncement), so the route is written.
// The tombstone of the route's own earlier withdrawal does not stop it.
func (w *adjOutWrite) leavesRetained(key adjOutKey, entry *adjRIBOutRoute, owner adjOutPath) bool {
	if key.addPath {
		return false // Every path reaches an ADD-PATH destination.
	}
	if w.table.owed[key] != nil {
		return true
	}
	if entry == nil {
		return false
	}
	if !adjOutSameOwner(entry.owner, owner) {
		return true
	}
	return adjOutOwnerSessionCurrent(entry.owner)
}

// adjOutContests reports whether owner's announcement is not the only
// candidate this writer has seen for the key.
func adjOutContests(entry *adjRIBOutRoute, owner adjOutPath, owed, tombstoned bool) bool {
	if owed {
		return true
	}
	if tombstoned {
		return true
	}
	if entry == nil {
		return false
	}
	if entry.contested {
		return true
	}
	return !adjOutSameOwner(entry.owner, owner)
}

// stageAnnouncementOwe stages the key's WITHDRAWAL NLRI, which a record
// needs when the round answers WITHDRAW, written once from the native key.
// For a labeled family the announcement carries its label stack where the
// withdrawal carries the Compatibility field; every other family's two
// framings are the same bytes and raw is copied as it is. A key the writer
// cannot convert keeps raw: the RIB still elects over it, and only the
// WITHDRAW answer's bytes would carry the stack.
// RFC 8277 Section 2.4: "Upon transmission, the Compatibility field SHOULD be
// set to 0x800000."
func (w *adjOutWrite) stageAnnouncementOwe(fam family.Family, key adjOutKey, raw []byte) adjOutOwe {
	var native []byte
	if key.path.overflow == "" {
		native = key.path.nlri[:key.path.length]
	} else {
		native = []byte(key.path.overflow) // Cold: a key longer than the inline array.
	}
	start := len(w.oweNLRI)
	w.oweNLRI = slices.Grow(w.oweNLRI, len(native)+3)
	n, err := nlrisplit.WithdrawalNLRIFromKey(fam, native, w.oweNLRI[start:start+len(native)+3])
	if err != nil {
		return w.stageOwe(fam, raw)
	}
	end := start + n
	w.oweNLRI = w.oweNLRI[:end]
	return adjOutOwe{family: fam, nlri: w.oweNLRI[start:end:end]}
}

// stageMover notes a forwarded withdrawal of a key owed before this write.
// The owe this write itself stages is applied after the last pass, so the
// withdrawal that creates a record is never its own mover.
func (w *adjOutWrite) stageMover(key adjOutKey, owner adjOutPath) {
	if w.table.owed[key] == nil {
		return
	}
	w.movers[key] = owner
}

// clearStaged drops the staged effects of a filter pass.
func (w *adjOutWrite) clearStaged() {
	clear(w.owes)
	w.oweNLRI = w.oweNLRI[:0]
	clear(w.movers)
	clear(w.refused)
	clear(w.expectedSkipped)
	clear(w.sourceEnded)
	clear(w.announces)
	clear(w.contested)
	clear(w.directHeldBack)
	w.heldForRIB = 0
}

// applyStaged MUST run once, under the table mutex, after the last filter
// pass of a write that returned no error. An owe merges into the key's record
// when the key is already owed. A key the same body also announces is not
// owed: RFC 4271 Section 4.3 reads "A BGP speaker SHOULD treat an UPDATE
// message of this form as though the WITHDRAWN ROUTES do not contain the
// address prefix." Every owe wakes the worker. The refusals are counted once
// per write, on the destination Peer, whose counter outlives the table.
func (w *adjOutWrite) applyStaged() {
	mutated := false
	for key, owner := range w.movers {
		if record := w.table.owed[key]; record != nil {
			record.noteMover(owner)
			mutated = true
		}
	}
	if len(w.refused) != 0 {
		if peer := w.session.sentForward.peer; peer != nil {
			peer.owedRefused.Add(uint64(len(w.refused)))
		}
	}
	if len(w.expectedSkipped) != 0 {
		if item := w.session.sentForward; item != nil {
			item.expectedSkipped += len(w.expectedSkipped)
			if item.bound != nil && item.bound.request != nil {
				item.bound.request.expectedSkipped.Store(true)
			}
		}
	}
	if len(w.sourceEnded) != 0 {
		if item := w.session.sentForward; item != nil {
			item.sourceEnded += len(w.sourceEnded)
			if item.bound != nil && item.bound.request != nil {
				item.bound.request.sourceEnded.Store(true)
			}
		}
	}
	for key := range w.contested {
		if entry := w.table.routes[key]; entry != nil {
			if !entry.contested {
				entry.contested = true
				mutated = true
			}
		}
	}
	for key, sel := range w.directHeldBack {
		if entry := w.table.routes[key]; entry != nil && entry.directHeld {
			w.table.setDisplacedRIB(key, entry, sel)
			w.table.heldBackAttempt = sel.attempt
			mutated = true
		}
	}
	if w.heldForRIB != 0 {
		w.table.recordHeldForRIB(w.heldForRIB)
	}
	merged := false
	for key, owner := range w.announces {
		if record := w.table.owed[key]; record != nil {
			// Owed before this write: an ANNOUNCE mover of the record.
			record.noteAnnouncer(owner, true)
			delete(w.announces, key)
			merged = true
			mutated = true
		}
	}
	if len(w.owes) == 0 {
		if mutated {
			w.table.outputCut++
		}
		if merged {
			w.session.wakeRecovery()
		}
		return
	}
	for key, owe := range w.owes {
		if _, announced := w.owners[key]; announced {
			continue
		}
		fresh := w.table.owed[key] == nil
		record := w.table.owe(key, w.session, owe.family, owe.nlri)
		if fresh {
			oweAnnouncementFraming(record.family, record.nlri)
		}
		if owner, announced := w.announces[key]; announced {
			// The announcement that created the record is no mover of it.
			record.noteAnnouncer(owner, !fresh)
			mutated = true
		}
	}
	if mutated {
		w.table.outputCut++
	}
	w.session.wakeRecovery()
}

// oweAnnouncementFraming rewrites, in place, a new owed record's copy of the
// withdrawn NLRI into the native announcement framing the RIB is asked in
// (ribevents.RecoveryRequest). Only a family whose withdrawal carries the
// Compatibility field differs: its three octets stand where the announcement
// carried its label stack, and 0x800000 has the S bit clear, so the RIB read a
// label stack that never ended and refused the key. Setting the S bit makes
// the field a one-label stack. The label names nothing: the RIB's route key
// drops the stack, the writer sets the field back to 0x800000 on every UPDATE
// it transmits (setWithdrawalCompatibility), and raw is the record's own copy.
// The writer framed raw with the family's withdrawal splitter, so it holds at
// least the Length octet and the field.
// RFC 8277 Section 2.4: "Upon reception, the value of the Compatibility field
// MUST be ignored."
//
//	withdrawn:    [Length:1][Compatibility:3][RD:8, SAFI 128 only][Prefix]
//	announcement: [Length:1][Label:20 TC:3 S:1][RD:8, SAFI 128 only][Prefix]
func oweAnnouncementFraming(fam family.Family, raw []byte) {
	if !nlrisplit.CarriesCompatibility(fam) {
		return
	}
	raw[3] |= 0x01 // The S (bottom of stack) bit of the third octet.
}

// adjOutExactNLRI avoids a second owned copy when the canonical key already
// contains the advertisement's exact native bytes.
func adjOutExactNLRI(entry *adjRIBOutRoute, key adjOutKey, raw []byte) bool {
	if entry.exactNLRI != nil {
		return bytes.Equal(entry.exactNLRI, raw)
	}
	if key.addPath {
		raw = raw[4:]
	}
	if key.path.overflow != "" {
		return key.path.overflow == string(raw)
	}
	return bytes.Equal(key.path.nlri[:key.path.length], raw)
}

func (w *adjOutWrite) section(dst, data, attrs []byte, fam family.Family, withdraw, multiprotocol bool, sig adjRIBOutSignature, readable bool) (int, error) {
	if len(data) == 0 {
		return 0, nil
	}
	// RFC 4760 Section 8: "To have a bi-directional exchange of routing
	// information for a particular <AFI, SAFI> between a pair of BGP speakers,
	// each such speaker MUST advertise to the other (via the Capability
	// Advertisement mechanism) the capability to support that particular
	// <AFI, SAFI> route."
	// RFC 4659 Section 3.4: "In order for two PEs to exchange labeled IPv6 VPN
	// NLRIs, they MUST use BGP Capabilities Negotiation to ensure that they both
	// are capable of properly processing such NLRIs."
	// SupportsFamily includes classic IPv4 negotiation and applies to raw
	// locally originated writes as well as managed writes (owner approval,
	// 2026-11-22). negotiateCapabilities publishes this immutable pointer under
	// writeMu; no Session.mu acquisition or duplicate capability fact is needed.
	split := nlrisplit.Get(fam)
	if withdraw {
		split = nlrisplit.GetWithdraw(fam)
	}
	if negotiated := w.session.negotiated; negotiated != nil &&
		!negotiated.SupportsFamily(fam) {
		if w.raw {
			// Preserve opaque diagnostic handling for malformed or unknown-family
			// raw payloads: only structurally valid unnegotiated sections are
			// cleanly withheld.
			if split == nil {
				return 0, errAdjOutProvenance
			}
			if _, err := split(data, w.encoding.AddPathFor(fam), func([]byte) bool { return true }); err != nil {
				return 0, err
			}
		}
		w.removed++
		return 0, nil
	}
	if split == nil {
		return 0, errAdjOutProvenance
	}
	w.walk = adjOutSectionWalk{
		dst: dst, attrs: attrs, sectionOctets: len(data), family: fam, withdraw: withdraw, multiprotocol: multiprotocol,
		signature: sig, readable: readable,
	}
	_, err := split(data, w.encoding.AddPathFor(fam), w.allowVisit)
	n, cause := w.walk.n, w.walk.cause
	w.walk = adjOutSectionWalk{}
	if err != nil {
		return 0, err
	}
	return n, cause
}

// filter first runs without a destination; unchanged bodies need no copy. A
// second pass materializes only a changed body into caller-owned pooled storage.
// RFC 4760 Section 4: "An UPDATE message that contains the MP_UNREACH_NLRI is
// not required to carry any other path attributes".
func (w *adjOutWrite) filter(dst, body []byte) (int, error) {
	sec, err := wire.ParseUpdateSections(body)
	if err != nil {
		return 0, err
	}
	attrs := sec.Attrs(body)
	n, err := w.section(adjOutSlice(dst, 2), sec.Withdrawn(body), nil, family.IPv4Unicast, true, false, adjRIBOutSignature{}, false)
	if err != nil {
		return 0, err
	}
	if dst != nil {
		binary.BigEndian.PutUint16(dst, uint16(n))
	}
	n += 2
	attrOffset := n
	n += 2
	// Populate withdrawal admission before announcements, irrespective of the
	// ordering of MP attributes. The second traversal writes their wire form.
	iter := attribute.NewAttrIterator(attrs)
	for code, _, value, ok := iter.Next(); ok; code, _, value, ok = iter.Next() {
		if code != attribute.AttrMPUnreachNLRI {
			continue
		}
		fam, off, cause := pathsLimitMP(value, false)
		if cause != nil {
			return 0, cause
		}
		if _, cause = w.section(nil, value[off:], nil, fam, true, true, adjRIBOutSignature{}, false); cause != nil {
			return 0, cause
		}
	}
	if iter.Remaining() != 0 {
		return 0, wire.ErrUpdateTruncated
	}
	// Stage legacy announcements before MP_REACH, matching the sent RIB's
	// native replacement order. Reserve their original tail position until
	// attribute filtering determines the final offset; filtering never grows it.
	var sig adjRIBOutSignature
	var readable bool
	if w.comparesLocal() {
		sig, readable = announceSignature(attrs, family.IPv4Unicast, len(sec.NLRI(body)), false)
	}
	legacyOffset := len(body) - len(sec.NLRI(body))
	count, err := w.section(adjOutSlice(dst, legacyOffset), sec.NLRI(body), attrs, family.IPv4Unicast, false, false, sig, readable)
	if err != nil {
		return 0, err
	}
	iter.Reset()
	start := 0
	paths := n - 4
	for code, flags, value, ok := iter.Next(); ok; code, flags, value, ok = iter.Next() {
		end := iter.Offset()
		if code != attribute.AttrMPReachNLRI && code != attribute.AttrMPUnreachNLRI {
			if dst != nil {
				copy(dst[n:], attrs[start:end])
			}
			n += end - start
			start = end
			continue
		}
		reach := code == attribute.AttrMPReachNLRI
		fam, off, cause := pathsLimitMP(value, reach)
		if cause != nil {
			return 0, cause
		}
		var sig adjRIBOutSignature
		var readable bool
		if reach && w.comparesLocal() {
			sig, readable = announceSignature(attrs, fam, len(value)-off, true)
		}
		header := end - start - len(value)
		outStart := n
		if dst != nil {
			copy(dst[n:], attrs[start:start+header+off])
		}
		n += header + off
		removed := w.removed
		count, cause := w.section(adjOutSlice(dst, n), value[off:], attrs, fam, !reach, true, sig, readable)
		if cause != nil {
			return 0, cause
		}
		if count == 0 && w.removed != removed {
			n = outStart
			start = end
			continue
		}
		paths += count
		n += count
		if dst != nil {
			if flags&attribute.FlagExtLength == 0 {
				dst[outStart+2] = byte(off + count)
			} else {
				binary.BigEndian.PutUint16(dst[outStart+2:], uint16(off+count))
			}
		}
		start = end
	}
	if dst != nil {
		binary.BigEndian.PutUint16(dst[attrOffset:], uint16(n-attrOffset-2))
		if n != legacyOffset {
			copy(dst[n:], dst[legacyOffset:legacyOffset+count])
		}
	}
	if w.removed != 0 && paths+count == 0 {
		return 0, nil
	}
	return n + count, nil
}

func adjOutSlice(dst []byte, off int) []byte {
	if dst == nil {
		return nil
	}
	return dst[off:]
}

// record applies withdrawals before announcements from only the final body.
// RFC 4271 Section 9: "If the UPDATE message contains a feasible route, the
// Adj-RIB-In will be updated with this route as follows: if the NLRI of the
// new route is identical to the one the route currently has stored in the
// Adj-RIB-In, then the new route SHALL replace the older route in the
// Adj-RIB-In, thus implicitly withdrawing the older route from service".
func (w *adjOutWrite) record(body []byte) error {
	sec, err := wire.ParseUpdateSections(body)
	if err != nil {
		return err
	}
	attrs := sec.Attrs(body)
	if err := w.recordSection(sec.Withdrawn(body), attrs, family.IPv4Unicast, true, false); err != nil {
		return err
	}
	for _, reach := range []bool{false, true} {
		if reach {
			if err := w.recordSection(sec.NLRI(body), attrs, family.IPv4Unicast, false, false); err != nil {
				return err
			}
		}
		iter := attribute.NewAttrIterator(attrs)
		for code, _, value, ok := iter.Next(); ok; code, _, value, ok = iter.Next() {
			wanted := attribute.AttrMPUnreachNLRI
			if reach {
				wanted = attribute.AttrMPReachNLRI
			}
			if code != wanted {
				continue
			}
			fam, off, cause := pathsLimitMP(value, reach)
			if cause != nil {
				return cause
			}
			if cause := w.recordSection(value[off:], attrs, fam, !reach, true); cause != nil {
				return cause
			}
		}
	}
	w.table.maybeReclaimLocked()
	return nil
}

func (w *adjOutWrite) recordSection(data, attrs []byte, fam family.Family, withdraw, multiprotocol bool) error {
	if len(data) == 0 {
		return nil
	}
	split := nlrisplit.Get(fam)
	if withdraw {
		split = nlrisplit.GetWithdraw(fam)
	}
	if split == nil {
		return errAdjOutProvenance
	}
	w.walk = adjOutSectionWalk{family: fam, withdraw: withdraw, multiprotocol: multiprotocol, attrs: attrs, sectionOctets: len(data)}
	_, err := split(data, w.encoding.AddPathFor(fam), w.recordVisit)
	cause := w.walk.cause
	w.walk = adjOutSectionWalk{}
	if err != nil {
		return err
	}
	w.table.pending = true
	return cause
}

// recordDeletion deletes key's entry. A source-owned entry deleted outside a
// recovery decision, at a destination without ADD-PATH send, leaves a
// tombstone: a candidate in flight to this writer, or dropped on a
// generation move, then meets it and is owed rather than written with no
// election. A recovery decision's own withdrawal removes the tombstone,
// because no candidate the destination may receive remained at its drain.
// A receipt removed because its import admission was superseded keeps its
// slot as a released record instead (keepReleased).
func (w *adjOutWrite) recordDeletion(key adjOutKey) {
	entry := w.table.routes[key]
	sourceOwned := false
	if entry != nil {
		if !w.keepReleased(key, entry) {
			w.table.releasePath(&key, entry)
		}
		sourceOwned = entry.owner.source != nil
	}
	delete(w.table.routes, key)
	if entry != nil {
		w.table.outputCut++
		if entry.hasSelection() {
			w.table.dropSelected(key, entry.selection.key)
		}
		w.table.clearDisplacedRIBLocked(key)
		// The entry's last read is above: keepReleased and releasePath copy
		// what they keep, so the slot can serve the next key installed.
		w.table.entries.free(entry)
	}
	if item := w.session.sentForward; item != nil && (item.authority == adjOutRecovery || item.authority == adjOutSelected) {
		delete(w.table.tombstones, key)
		return
	}
	if !sourceOwned {
		return
	}
	if key.addPath {
		return
	}
	w.table.tombstone(key)
}

// checkInitialWrite runs under writeMu, including before originated policy can
// suppress a replay. Expired authority must remain an error, not become an
// apparently successful policy no-op.
func (s *Session) checkInitialWrite(item *fwdItem) error {
	if item.initialReplay == 0 {
		return errAdjOutProvenance
	}
	if item.session != s {
		return errAdjOutSession
	}
	if item.initialReplay != s.initialReplay.Load() {
		return errAdjOutSession
	}
	if item.peer == nil {
		return errAdjOutProvenance
	}
	// item.session is s (checked above), so the owed marker read is this
	// session's own, the one its initial-replay receipt expires with.
	if !s.initialSyncEOROwed.Load() && !item.peer.initialUpdateOwed.Load() {
		return errAdjOutSession
	}
	if !item.initialUpdate {
		return errAdjOutProvenance
	}
	if item.expectedMessage == 0 {
		return errAdjOutProvenance
	}
	if item.initialLocal == (item.receivedPeer != nil) {
		return errAdjOutProvenance
	}
	if item.receivedPeer != nil && !initialSourceCurrent(item.receivedPeer, item.receivedGeneration, item.initialSourceState) {
		return errAdjOutProvenance
	}
	// RFC 8212 Section 3 (sourcePolicyCurrent): a received replay with an
	// absent or superseded original import admission is refused here, as an
	// error. A local replay (no received peer) carries no import policy.
	if !sourcePolicyCurrent(item.receivedPeer, item.sourcePolicyEpoch) {
		return errAdjOutPolicy
	}
	return nil
}
