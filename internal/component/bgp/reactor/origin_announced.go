// Design: docs/architecture/bgp/structural-forwarding.md -- withheld routes are withdrawn, originated routes
// RFC: standards/rfc/short/rfc7606.md -- Section 7.2, a malformed AS_PATH
// Related: origin_direct.go -- the record of each participant's version
// Related: origin_refused.go -- the command rail, which settles the versions recorded here
// Related: queued_refused.go -- the queue drain, whose versions were recorded when they were queued
// Related: session_ownership.go -- adjOutWrite.allow, which asks repeatsOperator

package reactor

import (
	"fmt"
	"slices"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/family"
)

// announcedVersion is a version that a command recorded just before its write.
type announcedVersion struct {
	key     directOriginKey
	item    nlri.NLRI
	version *directOriginContribution
	// earlier is the version of the same participant that this one replaced in the
	// record, nil for none.
	earlier *directOriginContribution
}

// announcedVersions are the versions of one unit toward one peer, in the unit's order.
type announcedVersions []announcedVersion

// find returns the index of the version recorded under key. It looks from the index
// from on, and then at the ones before it, so that a caller that asks in the unit's
// order looks at each version once.
func (v announcedVersions) find(key directOriginKey, from int) (int, bool) {
	for i := range v {
		at := (from + i) % len(v)
		if v[at].key == key {
			return at, true
		}
	}
	return from, false
}

// recordAnnounced records nlris, the routes of a command that target is sent next, whose
// builds begin at builds[off]. A policy reload can take a route back as soon as the peer
// has it, and marks the version it finds in the record (directOriginTable.markHeld), so
// the version is there before the write. The caller settles each version from what the
// write did with it.
func (t *directOriginTable) recordAnnounced(target announceTarget, nlris []nlri.NLRI, off int) announcedVersions {
	if target.directOwner.Done() == nil {
		return nil
	}
	if off >= len(target.builds) {
		return nil
	}
	builds := target.builds[off:]
	versions := make(announcedVersions, 0, len(nlris))
	for i, item := range nlris {
		if i >= len(builds) {
			break
		}
		version, earlier := t.record(target.directOwner, target.peer, item, builds[i])
		if version == nil {
			continue
		}
		versions = append(versions, announcedVersion{
			key: directKeyFor(target.peer, version.build.originIdentity), item: item, version: version, earlier: earlier,
		})
	}
	return versions
}

// passOverVersion is passOver for a version that a command recorded before its write.
func (t *directOriginTable) passOverVersion(announced *announcedVersion, keep bool) (seq uint64, found bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	at := slices.Index(t.entries[announced.key], announced.version)
	if at < 0 {
		return 0, false
	}
	if keep {
		announced.version.withheld = true
	} else {
		t.dropLocked(announced.key, at)
	}
	return announced.version.seq, true
}

// dropLocked removes the version at index at of the record of key. Caller MUST hold t.mu.
func (t *directOriginTable) dropLocked(key directOriginKey, at int) {
	list := t.entries[key]
	if !list[at].retained {
		t.removeOwnerKeyLocked(list[at].owner, key)
	}
	list = slices.Delete(list, at, at+1)
	t.entries[key] = list
	if len(list) == 0 {
		t.deleteKeyLocked(key)
	}
}

// restoreEarlier takes announced out of the record, because it was never written, and
// puts the version that it had replaced back. It does nothing where the participant has
// replaced or withdrawn the version since. A participant that ended with its routes kept
// keeps the one that is put back.
func (t *directOriginTable) restoreEarlier(announced *announcedVersion) {
	t.mu.Lock()
	defer t.mu.Unlock()
	list := t.entries[announced.key]
	at := slices.Index(list, announced.version)
	if at < 0 {
		return
	}
	earlier := announced.earlier
	if earlier == nil {
		t.dropLocked(announced.key, at)
		return
	}
	if announced.version.retained {
		earlier.retained = true
	}
	if !earlier.owner.SameIncarnation(announced.version.owner) {
		t.removeOwnerKeyLocked(announced.version.owner, announced.key)
	}
	list[at] = earlier
}

// restoreUnsent settles the record after a write that failed for its session or its
// context, and not for a route. A version that the writer named has been settled by its
// cause, and one that the peer was sent stays. Each other one gives its place in the
// record back to the version it had replaced, which is what the peer can hold. newest is
// the last message ID allocated before the write.
func (target announceTarget) restoreUnsent(table *directOriginTable, fam family.Family, withheld *withheldRoutes, newest uint64) {
	for i := len(target.versions) - 1; i >= 0; i-- { // Backwards, so that a route named twice ends as it began.
		announced := &target.versions[i]
		if key, ok := directWithdrawKeyFor(target.peer, fam, announced.item); ok && withheld.cause(key) != withheldNot {
			continue
		}
		slot, revision := target.heldSlot(fam, announced.item)
		if revision > newest && !slot.replacedParticipant() {
			continue
		}
		table.restoreEarlier(announced)
	}
}

// markUnansweredVersions marks the versions of routes, for which a filter did not answer.
func (t *directOriginTable) markUnansweredVersions(target announceTarget, batch *bgptypes.NLRIBatch, routes []nlri.NLRI) {
	at := 0
	for _, item := range routes {
		identity, err := newOriginIdentity(batch.Family, originNativeBytes(item), item.PathID(), nlri.HasPathID(item))
		if err != nil {
			continue // Such a route is never recorded.
		}
		if i, found := target.versions.find(directKeyFor(target.peer, identity), at); found {
			at = i + 1
			t.passOverVersion(&target.versions[i], true)
		}
	}
}

// queuedVersion returns the recorded version that item, the NLRI value of a queue entry,
// names (directOriginTable.passOver), nil where its participant has replaced or withdrawn
// it since.
func (p *Peer) queuedVersion(fam family.Family, item nlri.NLRI) *directOriginContribution {
	if p.reactor == nil {
		return nil
	}
	identity, err := newOriginIdentity(fam, originNativeBytes(item), item.PathID(), nlri.HasPathID(item))
	// refuse-by-default: guards sendQueuedUnit -- a route with no identity is never recorded, so no version has its name
	if err != nil {
		return nil
	}
	table := &p.reactor.directOrigins
	table.mu.Lock()
	defer table.mu.Unlock()
	for _, version := range table.entries[directKeyFor(p, identity)] {
		if namesVersion(version, item) {
			return version
		}
	}
	return nil
}

// clearQueuedMarks clears the marks of the versions of routes, which a drain is about to
// send. A version can be marked while it waits, as a version that the peer lost
// (directOriginTable.markHeld, directOriginTable.markPeer). The mark is cleared before
// the send, so that a withdrawal of the route that follows it at once can set it again.
func (p *Peer) clearQueuedMarks(fam family.Family, routes []nlri.NLRI) {
	for _, item := range routes {
		if version := p.queuedVersion(fam, item); version != nil {
			p.reactor.directOrigins.noteWithheld(version, false)
		}
	}
}

// settleQueuedTaken settles the versions of routes that a drain did not write, because
// their slots had been filled since they were queued (noteTaken).
func (p *Peer) settleQueuedTaken(session *Session, fam family.Family, routes []nlri.NLRI, owner *fwdItem) {
	if !owner.directOrigin {
		return
	}
	for _, item := range routes {
		if version := p.queuedVersion(fam, item); version != nil {
			p.noteTaken(session, fam, item, version)
		}
	}
}

// repeatsOperator reports whether the write repeats, for a participant, the route that
// an operator's command put in entry's slot. The slot then stays the operator's, so that
// the end of the participant leaves the route with the peer (replacedOnWire).
//
// A participant's version that goes out in the place of the operator's own
// (slotLimit.lost) does not repeat it: the operator's route was denied or refused, and
// the slot holds an older version of it. The participant's takes that slot over, and
// leaves with the participant.
func (w *adjOutWrite) repeatsOperator(entry *adjRIBOutRoute) bool {
	item := w.session.sentForward
	if item == nil {
		return false
	}
	if item.slots.lost == originSlotOperator {
		return false
	}
	return entry.originSlot() == originSlotOperator && itemOriginSlot(item) == originSlotParticipant
}

// errPolicyASPathMalformed refuses an originated route to which export policy gave an
// AS_PATH that does not frame.
var errPolicyASPathMalformed = fmt.Errorf("export policy answered a malformed AS_PATH: %w", errBuildRejected)

// payloadASPathMalformed reports whether body, an UPDATE body whose AS numbers have four
// octets with asn4 and two without, carries an AS_PATH that its receiver has to treat as
// malformed. A body that does not frame is malformed too.
func payloadASPathMalformed(body []byte, asn4 bool) bool {
	sections, err := wire.ParseUpdateSections(body)
	if err != nil {
		return true
	}
	_, _, value, found := attribute.AttrFind(sections.Attrs(body), attribute.AttrASPath)
	return found && asPathMalformed(value, asn4)
}

// asPathMalformed judges the value of an AS_PATH as its receiver does. Types 3 and 4 are
// those of RFC 5065 Section 3.
//
// RFC 7606 Section 7.2: "An AS_PATH is considered malformed if an unrecognized segment
// type is encountered or if it contains a malformed segment." A segment is one if it
// overruns or underruns the attribute, or if "It has a Path Segment Length field of
// zero."
func asPathMalformed(value []byte, asn4 bool) bool {
	width := 2
	if asn4 {
		width = 4
	}
	for len(value) > 0 {
		if len(value) < 2 {
			return true
		}
		segment, count := attribute.ASPathSegmentType(value[0]), int(value[1])
		if segment < attribute.ASSet {
			return true
		}
		if segment > attribute.ASConfedSet {
			return true
		}
		if count == 0 {
			return true
		}
		octets := 2 + count*width
		if len(value) < octets {
			return true
		}
		value = value[octets:]
	}
	return false
}
