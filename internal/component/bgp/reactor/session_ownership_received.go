// Design: docs/architecture/update-building.md -- duplicate evidence of received routes in the shared Adj-RIB-Out
// RFC: standards/rfc/short/rfc4271.md -- duplicate advertisements
// Related: session_ownership.go -- adjOutWrite.allow, which asks holdsReceived
// Related: session_ownership_walk.go -- recordNLRI, which keeps the digest
// Related: reactor_api_relay.go -- relayReplay, which names the relay of an item
package reactor

import (
	"bytes"
	"crypto/sha256"
	"hash"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
)

// fwdRelayKind names the stored-route relay that built a forward item.
type fwdRelayKind uint8

const (
	// fwdRelayNone: the item forwards a received UPDATE, not a stored route.
	fwdRelayNone fwdRelayKind = iota
	// fwdRelayStored: a process, a refresh or a peer-up replay asked for the
	// stored route to be sent. It is always written.
	fwdRelayStored
	// fwdRelayValidation: a process relays the stored route because its import
	// validation changed (rpc.StoredRoute.ValidationChange).
	fwdRelayValidation
	// fwdRelayPolicyReload: an export policy change offers the stored route
	// again. Only what the new policy changed is owed to the peer.
	fwdRelayPolicyReload
	// fwdRelayReadvertise: an interface or neighbor change offers every stored
	// route of a family again. It is always written, and a route of an ended
	// source goes to an election only where one can decide it
	// (adjOutWrite.electsRetained).
	fwdRelayReadvertise
)

// receivedDigester keeps the hash state and the fixed-byte scratch of
// readReceivedDigest in the pooled write, so that a digest allocates nothing
// once the write has taken its first one.
type receivedDigester struct {
	state   hash.Hash
	scratch [4]byte
}

// start empties the state for one digest that begins with lead.
func (d *receivedDigester) start(lead byte) {
	if d.state == nil {
		d.state = sha256.New()
	}
	d.state.Reset()
	d.scratch[0] = lead
	d.write(d.scratch[:1])
}

// write adds b to the digest. A hash.Hash never returns an error.
func (d *receivedDigester) write(b []byte) {
	_, _ = d.state.Write(b)
}

// comparesReceived is the closed list of writes that leave a received route
// off the wire when the peer already holds it in entry:
//   - a live forward and a validation relay, against a slot written by a
//     stored-route relay marked initial-update: a peer-up replay, an interface
//     flip or a policy reload. The replay fence parks both behind a peer-up
//     replay that can carry the same UPDATE. A process that forwards a retained
//     UPDATE again, to answer a refresh, takes the live rail too, so any other
//     slot MUST be written;
//   - a relay a policy reload marked;
//   - an ordinary selected write;
//   - a recovery decision (holdsRecovered).
//
// Every other write sends. RFC 2918 Section 4 has a refresh re-advertise the
// Adj-RIB-Out, and an interface flip re-sends its whole family by decision
// (docs/architecture/bgp/interface-event-reactions.md). A transactional restore
// sends because its withdrawal and its announcement are a pair the RIB settles.
func (w *adjOutWrite) comparesReceived(entry *adjRIBOutRoute) bool {
	if w.raw {
		return false
	}
	item := w.session.sentForward
	if item == nil {
		return false
	}
	switch item.authority {
	case adjOutForwarded:
		if item.replayRestore {
			return false
		}
		switch item.relay {
		case fwdRelayNone, fwdRelayValidation:
			return entry.initialRelay && !item.initialUpdate
		case fwdRelayPolicyReload:
			return true
		case fwdRelayStored, fwdRelayReadvertise:
			return false
		}
		return false
	case adjOutSelected:
		return w.selectedRepeat != nil
	case adjOutRecovery:
		return true
	case adjOutUnspecified, adjOutExpected, adjOutInitial:
		return false
	}
	return false
}

// holdsReceived reports whether the peer already holds exactly this received
// route, on a write that compares (comparesReceived): the slot was written from
// the same received UPDATE, and the final attributes, next hop and NLRI are the
// same. Because the UPDATE is the same one, leaving it unwritten leaves every
// ownership field of the slot right. A key with another candidate, and a key
// this body already touched, keep their normal admission.
func (w *adjOutWrite) holdsReceived(key adjOutKey, entry *adjRIBOutRoute, owner adjOutPath, raw []byte) bool {
	if entry == nil {
		return false
	}
	if owner.source == nil {
		return false
	}
	if !w.comparesReceived(entry) {
		return false
	}
	if _, withdrawn := w.withdrawn[key]; withdrawn {
		return false
	}
	if _, moving := w.movers[key]; moving {
		return false
	}
	if _, announced := w.owners[key]; announced {
		return false
	}
	if w.session.sentForward.authority == adjOutRecovery {
		return w.holdsRecovered(key, entry, owner, raw)
	}
	// A slot another rail's selection holds MUST be taken over by a write, as
	// retainSelected does the other way: left in place, the selection would
	// withdraw the route when its process ends (retireSelected). A recovery
	// decision is exempt above. It writes nothing on an equal slot, and taking
	// the selection from it would refuse the selecting process's own later
	// withdrawal (allow), so the peer would keep a withdrawn route.
	if w.selectedRepeat == nil {
		if entry.hasSelection() {
			return false
		}
	}
	// Zero is unrecorded provenance, which never proves the same UPDATE.
	if owner.message == 0 {
		return false
	}
	if owner.sourceReceipt == 0 {
		return false
	}
	if !adjOutSameReceivedUpdate(entry.owner, owner) {
		return false
	}
	if w.offersRetained(key, owner) {
		// allow admitted this offer without an election (leavesRetained), so
		// a contested bit left by an earlier candidate decides nothing here.
		return w.sameReceivedBytes(key, entry, raw)
	}
	if adjOutContests(entry, owner, w.table.owed[key] != nil, w.table.tombstoned(key)) {
		return false
	}
	return w.sameReceivedBytes(key, entry, raw)
}

// holdsRecovered is holdsReceived for a recovery decision, which only ever
// decides an owed and contested key. The elected route is held when the slot
// has its received revision AND the bytes export gives it now: an export policy
// change can alter the bytes of a revision the peer already has.
// RFC 4271 Section 9.1.3: "All routes in the Loc-RIB are processed into
// Adj-RIBs-Out according to configured policy."
// A slot with no digest was written from no recorded source session, so its
// revision alone decides, unless the route is long-lived stale. An ADD-PATH key
// is decided per prefix, never held.
func (w *adjOutWrite) holdsRecovered(key adjOutKey, entry *adjRIBOutRoute, owner adjOutPath, raw []byte) bool {
	if key.addPath {
		return false
	}
	if !adjOutHolds(entry, owner) {
		return false
	}
	if entry.signature == nil {
		// RFC 9494 Section 4.3: a long-lived stale route carries LLGR_STALE, and
		// nothing says that the recorded copy does, so it is written again.
		return staleLevelOf(w.session.sentMeta) < longLivedStaleLevel
	}
	return w.sameReceivedBytes(key, entry, raw)
}

// longLivedStaleLevel is the stale level from which a route is long-lived stale
// (RFC 9494 Section 4.3) and loses to every route below it.
const longLivedStaleLevel uint8 = 2

// staleLevelOf reads the stale level that a write carries. A route that carries
// none is fresh, level 0.
func staleLevelOf(meta map[string]any) uint8 {
	level, _ := meta[metaStaleKey].(uint8)
	return level
}

// sameReceivedBytes compares this section's digest and raw with the evidence
// recordNLRI kept for a received slot. entry MUST be owned by a source, whose
// signature is a digest and never local attribute bytes.
func (w *adjOutWrite) sameReceivedBytes(key adjOutKey, entry *adjRIBOutRoute, raw []byte) bool {
	if entry.signature == nil {
		return false
	}
	return adjOutExactNLRI(entry, key, raw) && bytes.Equal(entry.signature, w.receivedDigest())
}

// adjOutSameReceivedUpdate compares exact ingress provenance. The generation
// and the revocation are part of it: a slot written before its source was
// unbound and bound again reads as departed (adjOutOwnerSessionCurrent), so
// only a write can make it current.
func adjOutSameReceivedUpdate(a, b adjOutPath) bool {
	return adjOutSameOwner(a, b) && a.message == b.message && a.sourceReceipt == b.sourceReceipt &&
		a.policyEpoch == b.policyEpoch && a.connectionID == b.connectionID &&
		a.generation == b.generation && a.revocation == b.revocation
}

// retainSelected notes that the current selection keeps the equal slot entry
// without another announcement. It reports false for a slot this selecting
// owner did not install, which the write must take over. settleRetained moves
// the noted slots to the new revision once the whole attempt is admitted.
// selectedRepeat MUST be set.
func (w *adjOutWrite) retainSelected(key adjOutKey, entry *adjRIBOutRoute) (bool, error) {
	selected := w.selectedRepeat
	if !entry.hasSelection() {
		return false, nil
	}
	if !selected.owns(*entry.selection) {
		return false, nil
	}
	if entry.selection.revision > selected.output.revision {
		return false, errSelectedRevision
	}
	if selected.retained == nil {
		selected.retained = make(map[adjOutKey]struct{})
	}
	selected.retained[key] = struct{}{}
	return true, nil
}

// recordsDigest reports whether recordNLRI keeps the digest of owner's route:
// every received announcement whose UPDATE is recorded. A peer-up replay from
// bgp-rib names the received message and no receipt. A re-send of the slot that
// it wrote (adjOutExpected) keeps that owner, so it has no receipt either. Without
// a digest holdsRecovered would take the slot for the elected route on its
// revision alone, and a stop drain would leave GRACEFUL_SHUTDOWN off it. Only
// holdsRecovered reads the digest of a slot with no receipt: holdsReceived never
// takes one for the same received UPDATE.
func (w *adjOutWrite) recordsDigest(owner adjOutPath) bool {
	if owner.source == nil {
		return false
	}
	if owner.message == 0 {
		return false
	}
	if owner.sourceReceipt != 0 {
		return true
	}
	item := w.session.sentForward
	if item == nil {
		return false
	}
	return item.authority == adjOutInitial || item.authority == adjOutExpected
}

// keepReceivedDigest answers the evidence of a received route: prior when it
// already is this section's digest, and otherwise one copy shared by every
// route of the section. A repeat of a section therefore allocates nothing.
func (w *adjOutWrite) keepReceivedDigest(prior []byte) []byte {
	digest := w.receivedDigest()
	// refuse-by-default: guards sameReceivedBytes -- a slot with no digest never proves a duplicate
	if digest == nil {
		return nil
	}
	if w.walk.stored == nil {
		if bytes.Equal(prior, digest) {
			w.walk.stored = prior
		} else {
			w.walk.stored = append([]byte(nil), digest...)
		}
	}
	return w.walk.stored
}

// receivedDigest fingerprints the current section's route as this session is
// sent it. The scan reaches it only for a slot written from the same received
// UPDATE, and the record walk shares one digest across the section. Nil means
// the section has no digest, which never matches a recorded one.
func (w *adjOutWrite) receivedDigest() []byte {
	walk := &w.walk
	if !walk.digestRead {
		walk.digestRead = true
		walk.digestValid = w.readReceivedDigest()
	}
	if !walk.digestValid {
		return nil
	}
	return walk.digest[:]
}

// readReceivedDigest retains one path's attributes, irrespective of what
// else shares the body. RFC 4760 Sections 3 and 4 put a family's next hop in
// MP_REACH, and its independent withdrawals in MP_UNREACH. RFC 4271 Section
// 4.3 makes the length width a property of the whole attribute, including
// its other NLRI. The digest keeps the next hop used by this path and writes
// a canonical header for that reduced MP_REACH payload. It takes that part
// last, because a relay rebuilt from a stored route puts MP_REACH first
// (writeRelayPayload) where the live forward keeps the source's position.
//
// The stale level of the route leads the digest. bgp-rib learns the level from
// the sent event, so a route whose level moved is written even where its
// attributes did not change. A route that carries no level is fresh, level 0.
func (w *adjOutWrite) readReceivedDigest() bool {
	walk := &w.walk
	w.digester.start(staleLevelOf(w.session.sentMeta))
	iter := attribute.NewAttrIterator(walk.attrs)
	start := 0
	var reach []byte
	var reachFlags attribute.AttributeFlags
	for code, flags, value, ok := iter.Next(); ok; code, flags, value, ok = iter.Next() {
		end := iter.Offset()
		encoded := walk.attrs[start:end]
		start = end
		// All other attributes, including unrecognized optional transitive ones,
		// contribute their original wire encoding to the digest below.
		//exhaustive:ignore
		switch code {
		case attribute.AttrMPUnreachNLRI:
			continue
		case attribute.AttrNextHop:
			// RFC 4760 Section 3 uses only the MP_REACH next hop for this
			// path. NEXT_HOP belongs to an independent legacy sibling.
			if walk.multiprotocol {
				continue
			}
		case attribute.AttrMPReachNLRI:
			if !walk.multiprotocol {
				continue
			}
			fam, off, err := pathsLimitMP(value, true)
			// refuse-by-default: guards receivedDigest -- malformed next-hop data cannot prove a duplicate.
			if err != nil {
				return false
			}
			if fam != walk.family {
				continue
			}
			if reach != nil {
				return false
			}
			if len(value)-off != walk.sectionOctets {
				return false
			}
			reach, reachFlags = value[:off], flags
			continue
		}
		w.digester.write(encoded)
	}
	if iter.Remaining() != 0 {
		return false
	}
	if walk.multiprotocol != (reach != nil) {
		return false
	}
	if reach != nil {
		n := attribute.WriteHeaderTo(w.digester.scratch[:], 0, reachFlags&^attribute.FlagExtLength, attribute.AttrMPReachNLRI, uint16(len(reach))) //nolint:gosec // G115: fixed bytes plus the eight-bit next-hop length.
		w.digester.write(w.digester.scratch[:n])
		w.digester.write(reach)
	}
	w.digester.state.Sum(walk.digest[:0])
	return true
}
