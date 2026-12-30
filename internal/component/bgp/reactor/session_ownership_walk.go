// Design: docs/architecture/update-building.md -- one final ownership and duplicate boundary
// Related: session_ownership.go -- section and recordSection, the walks these visitors serve
// Related: session_ownership_received.go -- the digest recordNLRI keeps for a received route
// Related: adj_rib_out_store.go -- the entry slots recordNLRI installs
package reactor

import (
	"bytes"
	"crypto/sha256"

	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
)

// adjOutSectionWalk is one nlrisplit walk's state: the section's arguments and
// what its visitor accumulates. It lives in the pooled adjOutWrite, and the
// visitors are method values bound once per pooled write (adjOutWritePool), so
// a section walk captures nothing and allocates nothing per write. A func
// literal passed to the registered split function escapes with every variable
// it captures.
//
// section and recordSection each set it before their walk and zero it after,
// so it holds no reference into a pooled buffer between walks. Walks never
// nest: neither visitor reaches section or recordSection.
type adjOutSectionWalk struct {
	dst    []byte
	attrs  []byte
	stored []byte
	// signature and readable are section's argument, or recordSection's
	// signature read once per section (signatureRead).
	signature     adjRIBOutSignature
	family        family.Family
	sectionOctets int
	n             int
	occurrence    int
	cause         error
	withdraw      bool
	multiprotocol bool
	readable      bool
	signatureRead bool
	// digest is receivedDigest's answer for this section, read once.
	digest      [sha256.Size]byte
	digestRead  bool
	digestValid bool
}

// allowNLRI is section's visitor: it admits one NLRI and copies it into dst.
func (w *adjOutWrite) allowNLRI(raw []byte) bool {
	walk := &w.walk
	if walk.cause != nil {
		return true
	}
	// RFC 4271 Section 9.2 and RFC 7911 Section 5 apply to the final destination framing and original provenance.
	allowed, admissionErr := w.allow(walk.family, raw, walk.withdraw, walk.multiprotocol, walk.occurrence, walk.signature, walk.readable)
	walk.occurrence++
	// One refused NLRI fails the whole section. For errAdjOutPolicy that
	// relies on an invariant: every NLRI of an initial, replay or
	// recovery section shares one source and one original import epoch,
	// because the epoch is the item's (fwdItem.sourcePolicyEpoch) and a
	// packed section joins only items with equal epochs
	// (recoveryPackJoins, the forward bucket's run test). A stale NLRI
	// therefore means the whole section is stale.
	if admissionErr != nil {
		walk.cause = admissionErr
		return true
	}
	if !allowed {
		w.removed++
		return true
	}
	if walk.dst != nil {
		copy(walk.dst[walk.n:], raw)
	}
	walk.n += len(raw)
	return true
}

// recordNLRI is recordSection's visitor: it records one NLRI of the final body.
func (w *adjOutWrite) recordNLRI(raw []byte) bool {
	walk := &w.walk
	if walk.cause != nil {
		return true
	}
	key, keyErr := w.key(walk.family, raw, walk.withdraw)
	if keyErr != nil {
		walk.cause = keyErr
		return true
	}
	if walk.withdraw {
		if item := w.session.sentForward; item != nil && item.givesBack {
			w.noteGiveBack(walk.family, raw, key)
		}
		w.recordDeletion(key)
		w.withdrawnRoutes++
		return true
	}
	owner, ok := w.owners[key]
	if !ok {
		walk.cause = errAdjOutProvenance
		return true
	}
	if w.sourceSet && w.source != owner.source {
		walk.cause = errAdjOutProvenance
		return true
	}
	if w.sourceSet && w.sourceReceipt != owner.sourceReceipt {
		walk.cause = errAdjOutProvenance
		return true
	}
	w.source, w.sourceSet = owner.source, true
	w.policyEpoch = owner.policyEpoch
	w.sourceReceipt = owner.sourceReceipt
	if w.session.onMessageReceived != nil {
		ordinal := w.ordinals[walk.family]
		if owner.addPath {
			if w.pathSources == nil {
				w.pathSources = make([]wireu.SentPathSource, 0, len(w.owners))
			}
			w.pathSources = append(w.pathSources, wireu.SentPathSource{
				Family: walk.family, Ordinal: ordinal, PathID: owner.received,
			})
		}
		w.ordinals[walk.family] = ordinal + 1
	}
	if w.table.routes == nil {
		w.table.routes = make(map[adjOutKey]*adjRIBOutRoute)
	}
	entry := w.table.routes[key]
	if entry == nil {
		entry = w.table.entries.take()
		w.table.routes[key] = entry
		if len(w.table.routes) > w.table.peakRoutes {
			w.table.peakRoutes = len(w.table.routes)
		}
		if taken, held := w.table.takeReleased(key, owner); held {
			// The released receipt's slot, its identifier reservation
			// and ingress binding, passes to the entry; setOwner below
			// rebinds it if another owner takes the key.
			entry.owner = taken
		} else if key.addPath {
			fwdPathIDs.retain(key.path.received)
		}
	} else if !key.addPath && !adjOutSameOwner(entry.owner, owner) {
		// RFC 8212 Section 3: a recovery survivor replacing a receipt
		// its invalidation denied keeps the receipt's record, as a
		// removal does, so the abort restore can be owed to the
		// election between the two paths (oweReleasedRestore).
		w.keepReleased(key, entry)
	}
	w.table.setOwner(&key, entry, owner)
	item := w.session.sentForward
	switch {
	case item != nil && item.authority == adjOutSelected:
		entry.directHeld = false
		w.table.clearDisplacedRIBLocked(key)
		w.table.setSelected(key, entry, item.selected.output)
		w.table.removeOwed(key, w.table.owed[key])
	case isDirectOriginWrite(item):
		if entry.hasSelection() {
			w.table.setDisplacedRIB(key, entry, *entry.selection)
		}
		if entry.selection != nil {
			w.table.setSelected(key, entry, selectedOutput{})
		}
		entry.directHeld = true
	case item == nil || item.authority != adjOutExpected:
		entry.directHeld = false
		w.table.clearDisplacedRIBLocked(key)
		if entry.selection != nil {
			w.table.setSelected(key, entry, selectedOutput{})
		}
	}
	w.recordOrigin(entry)
	entry.judged = item.judgedGeneration()
	if entry.hasSelection() {
		w.selected = true
	}
	if _, contested := w.contested[key]; contested {
		entry.contested = true
	}
	delete(w.table.tombstones, key) // An installed entry carries the bit itself.
	if !w.sourceBound() {
		// An originated route is not a candidate of the election and is
		// not overridden by it: it decides an owed key itself.
		w.table.removeOwed(key, w.table.owed[key])
	}
	isReplay := metaReplayKind(w.session.sentMeta).IsReplay()
	switch {
	case w.session.sentForward == nil || w.session.sentForward.authority != adjOutExpected:
		// Non-Expected writes advance the revision unless they are replays of an
		// already-numbered slot (initial replay overwrites below with its own token).
		if !isReplay || entry.revision == 0 {
			entry.revision = w.session.sentReceipt.MessageID()
		}
	case !isReplay:
		// A same-session Expected write that is not a replay (such as refeed-local
		// rebuilding a direct row on a condition flip) keeps the slot's owner and
		// advances its revision to this write's own receipt, so the RIB's row and
		// the path record stay aligned.
		entry.revision = w.session.sentReceipt.MessageID()
	case entry.revision == 0:
		// A replay re-installing a released receipt keeps the revision its owner
		// names, so the owner's later exact removal still matches it; every other
		// Expected replay preserves the slot's existing nonzero revision.
		entry.revision = w.session.sentForward.expectedMessage
	}
	if item := w.session.sentForward; item != nil && item.authority == adjOutInitial {
		entry.revision = item.expectedMessage
	}
	priorEvidence, priorNLRI := entry.signature, entry.exactNLRI
	entry.signature, entry.exactNLRI, entry.initialRelay = nil, nil, false
	if owner.source == nil && !walk.signatureRead {
		walk.signature, walk.readable = announceSignature(walk.attrs, walk.family, walk.sectionOctets, walk.multiprotocol)
		walk.signatureRead = true
	}
	if owner.source == nil && walk.readable {
		if walk.stored == nil {
			walk.stored = walk.signature.store()
		}
		entry.signature = walk.stored
	}
	received := false
	if w.recordsDigest(owner) {
		entry.signature = w.keepReceivedDigest(priorEvidence)
		received = entry.signature != nil
	}
	if received {
		// recordsDigest answers true only for a source-bound write.
		item := w.session.sentForward
		entry.initialRelay = item.authority == adjOutForwarded && item.initialUpdate
	}
	// Selected and relayed retirement reconstruct the withdrawal from this
	// current slot, without asking its source or re-reading a possibly replaced
	// candidate. Retain framing the semantic key intentionally discards for
	// these outputs as well as for duplicate evidence, local or received.
	keepNative := received || entry.hasSelection()
	if owner.source == nil {
		keepNative = keepNative || walk.readable
	} else if !keepNative {
		if nlrisplit.GetWithdrawalWriter(walk.family) == nil {
			if !ribevents.IsFlowSpec(walk.family) {
				keepNative = true
			}
		}
	}
	if keepNative {
		if !adjOutExactNLRI(entry, key, raw) {
			if bytes.Equal(priorNLRI, raw) {
				entry.exactNLRI = priorNLRI
			} else {
				entry.exactNLRI = append([]byte(nil), raw...)
			}
		}
	}
	w.announcedRoutes++
	return true
}
