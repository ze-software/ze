// Design: docs/architecture/bgp/structural-forwarding.md -- original mapping ownership.
// Related: source_receipt.go -- immutable ingress facts; forward_path_id.go -- mapping lock.
package reactor

import (
	"errors"

	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/source"
)

// fwdPathSource is a stable logical peer, including two distinct configured
// peers whose shared address gives them the same registry SourceID.
// Its zero value names no learned source. It grants no forwarding authority.
type fwdPathSource struct {
	sourceID  source.SourceID
	peerOwner uint64
}

// fwdPathOrigin is the immutable origin of one received generation, not the
// cache/replay ID or a current Session. Only newFwdPathOrigin and, for a release,
// releaseFwdPathOrigin construct runtime values. Its zero value is invalid; callers
// MUST propagate constructor failure.
// The monotonic physical birth and ingress IDs already exist; no history is kept.
type fwdPathOrigin struct {
	source       fwdPathSource
	instance     string // network instance of the source, whose receive store holds the route
	connectionID uint64
	messageID    uint64
}

// errFwdPathOriginReleased says that the receipt of the source session is gone. It
// is the one origin failure that the end of a session causes (forwardOvertaken).
var errFwdPathOriginReleased = errors.New("path identifier origin: original source receipt was released")

// newFwdPathOrigin resolves original facts in one leaf receipt-store read.
// The caller MUST pass the original ReceivedUpdate, never an effective wire
// copy: policy and section copies do not carry the original validation MsgID.
func newFwdPathOrigin(update *ReceivedUpdate) (fwdPathOrigin, error) {
	if update == nil {
		return fwdPathOrigin{}, errors.New("path identifier origin: received update is missing")
	}
	if update.WireUpdate == nil {
		return fwdPathOrigin{}, errors.New("path identifier origin: received wire is missing")
	}
	if update.SourceReceipt == 0 {
		return fwdPathOrigin{}, errors.New("path identifier origin: original source receipt is missing")
	}
	if update.SourceOwner == 0 {
		return fwdPathOrigin{}, errors.New("path identifier origin: original peer owner is missing")
	}
	messageID := update.sourceMessageID()
	// Zero is the existing unversioned removal generation; it never supersedes
	// a versioned announcement on this connection and grants no authority.
	// The facts of a record never change after its issue, so they are read outside
	// the store. The store MUST be free before networkInstance takes the source's
	// lock: Peer then receipt store is the order everywhere (beginLive,
	// sourceLeaseWithGrant), and the opposite order here stopped both sides for ever
	// as soon as a writer waited for the source.
	sourceReceipts.mu.Lock()
	record := sourceReceipts.entries[update.SourceReceipt]
	sourceReceipts.mu.Unlock()
	if record == nil {
		return fwdPathOrigin{}, errFwdPathOriginReleased
	}
	if record.facts.peerOwner != update.SourceOwner {
		return fwdPathOrigin{}, errors.New("path identifier origin: receipt belongs to another peer owner")
	}
	if record.facts.connectionID == 0 {
		return fwdPathOrigin{}, errors.New("path identifier origin: original physical connection is missing")
	}
	if record.facts.source.srcID != update.WireUpdate.SourceID() {
		return fwdPathOrigin{}, errors.New("path identifier origin: receipt belongs to another source")
	}
	return fwdPathOrigin{source: fwdPathSource{sourceID: record.facts.source.srcID, peerOwner: record.facts.peerOwner}, instance: record.facts.source.info.peer.networkInstance(), connectionID: record.facts.connectionID, messageID: messageID}, nil
}

// releaseFwdPathOrigin is newFwdPathOrigin for the release of the identifiers that
// update, a withdrawal, no longer needs. The receipt of a session goes soon after its
// end, often before the withdrawal leaves the recent-update cache, so its absence is
// no failure then. The origin it answers for an ended session names no connection,
// and releasedBy compares the message alone. A receipt missing for a session that is
// up stays an error. The origin of an ended session MUST NOT generate an identifier.
func releaseFwdPathOrigin(update *ReceivedUpdate) (fwdPathOrigin, error) {
	origin, err := newFwdPathOrigin(update)
	if !errors.Is(err, errFwdPathOriginReleased) {
		return origin, err
	}
	if forwardSourceCurrent(update.receivedPeer, update.receivedGeneration) {
		return fwdPathOrigin{}, err
	}
	return fwdPathOrigin{source: fwdPathSource{sourceID: update.WireUpdate.SourceID(), peerOwner: update.SourceOwner},
		messageID: update.sourceMessageID()}, nil
}

// errFwdPathOriginIncomplete marks a Path Identifier rewrite that met an
// announcement without the original source facts it generates the identifier
// under.
var errFwdPathOriginIncomplete = errors.New("path identifier rewrite: original source facts are incomplete")

// fwdNeedsPathOrigin reports whether body carries NLRI that sendCtx frames with
// a Path Identifier: announced NLRI, and withdrawn NLRI too when withdrawals is
// true. A body that does not parse needs one, so the caller refuses it.
// RFC 7911 Section 4 negotiates ADD-PATH for each family on its own.
func fwdNeedsPathOrigin(body []byte, sendCtx *bgpctx.EncodingContext, withdrawals bool) bool {
	needed := false
	err := fwdBodySections(body, func(_ []byte, fam family.Family, withdraw, _ bool) error {
		if withdraw && !withdrawals {
			return nil
		}
		needed = needed || sendCtx.AddPath(fam)
		return nil
	})
	return err != nil || needed
}

// fwdBodyPathOrigin answers the origin body's Path Identifiers belong to at a
// destination that frames with sendCtx. Origin facts that are missing are an
// error only where body needs them (fwdNeedsPathOrigin): an announcement
// generates its identifier under them (RFC 7911 Section 2).
//
// withdrawals says that a withdrawal needs them too. The caller MUST pass false
// only for an item the writer admits as adjOutForwarded. That writer finds the
// identifier it sent from its own record of the source and of the identifier the
// source used (bindSourcePath), so such a withdrawal leaves with
// fwdPathIDUnassigned and still reaches the route.
func fwdBodyPathOrigin(update *ReceivedUpdate, body []byte, sendCtx *bgpctx.EncodingContext, withdrawals bool) (fwdPathOrigin, error) {
	if !sendCtx.AnyAddPath() {
		return fwdPathOrigin{}, nil
	}
	origin, err := newFwdPathOrigin(update)
	if err != nil && !fwdNeedsPathOrigin(body, sendCtx, withdrawals) {
		return fwdPathOrigin{}, nil
	}
	return origin, err
}

// forwardOvertaken reports whether cause, the error that left a forward of update
// without its origin, comes from the ordinary end of its source, or of the record
// that an AIGP replay re-advertises, after the forward began: for example while an
// export filter kept its answer. The receipt went with that end, so its absence is
// neither a refusal to count nor a defect to report, and the destination's worker
// writes no announcement of update.
//
// Any other cause is a defect, whatever became of the source. So is a released
// receipt of a selected or a bound forward, whose write token keeps the receipt.
// The session itself is asked, not forwardOriginalCurrent: an election may stage the
// route of an ended session, whose receipt goes when its retention ends.
func (r *Reactor) forwardOvertaken(update *ReceivedUpdate, source forwardSourceInfo, cause error) bool {
	if !errors.Is(cause, errFwdPathOriginReleased) {
		return false
	}
	if source.selected != nil {
		return false
	}
	if source.bound != nil {
		return false
	}
	if replay := update.aigpReplay; replay != nil {
		if !r.currentAIGPAdvertisement(replay.record) {
			return true
		}
	}
	return !forwardSourceCurrent(update.receivedPeer, update.receivedGeneration)
}

// fwdPathMapping holds one bounded latest original stamp beside the current ID.
// A late replay can use an existing identifier without regressing that stamp.
// Its zero ID is valid; map membership, not the value, establishes presence.
type fwdPathMapping struct {
	id      uint32
	origin  fwdPathOrigin
	release *fwdPathRelease
}

// fwdPathRelease is one current compare-release claim, invalidated on every
// allocation/reuse. Nonzero size gives concurrently live claims distinct identity.
// One row holds at most one claim; no completed claim or history is retained.
type fwdPathRelease struct{ _ byte }

func (mapping fwdPathMapping) withOrigin(origin fwdPathOrigin) fwdPathMapping {
	mapping.release = nil
	if origin.connectionID < mapping.origin.connectionID {
		return mapping
	}
	if origin.connectionID == mapping.origin.connectionID {
		if origin.messageID < mapping.origin.messageID {
			return mapping
		}
	}
	mapping.origin = origin
	return mapping
}

// releasedBy admits only a withdrawal at least as new as this mapping. A
// reconnect takes ownership away from an old retained withdrawal; a newer
// withdrawal can retire an obsolete mapping once its original presence is gone.
//
// An origin without a connection is that of an ended session (releaseFwdPathOrigin).
// Message IDs are process-wide and grow, so the message alone then says whether a
// later announcement, on that session or on a newer one, uses the mapping. Message
// zero names no generation (an unversioned replay), so it proves neither side older
// and the mapping stays.
func (mapping fwdPathMapping) releasedBy(origin fwdPathOrigin) bool {
	if origin.connectionID == 0 {
		if origin.messageID == 0 {
			return false
		}
		if mapping.origin.messageID == 0 {
			return false
		}
		return mapping.origin.messageID <= origin.messageID
	}
	if origin.connectionID < mapping.origin.connectionID {
		return false
	}
	if origin.connectionID > mapping.origin.connectionID {
		return true
	}
	return mapping.origin.messageID <= origin.messageID
}
