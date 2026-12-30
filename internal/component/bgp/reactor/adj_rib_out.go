// Design: docs/architecture/update-building.md -- final wire ownership and local duplicate evidence
// RFC: standards/rfc/short/rfc4271.md -- Adj-RIB-Out and Update-Send Process
// Related: session_ownership.go -- serialized native path admission and recording
// Related: session_write.go -- buffered frontier, flush and failure retirement
package reactor

import (
	"bytes"
	"maps"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
)

// adjRIBOut is one destination Session's ordered buffered ownership frontier.
//
// RFC 4271 Section 3.2: "The Adj-RIBs-Out stores information the local BGP
// speaker selected for advertisement to its peers."
//
// Its writers are final writers under writeMu. The destination's recovery
// worker also reads the owed set under mu, without being a final writer. A
// successful flush commits pending changes; a failed write retires the session
// and invalidates the table. There is no independently readable committed cache
// or second owner inventory. The bound is the native paths currently advertised
// to this recipient, and the owed set holds at most one record per such path.
// mu also serializes session binding and teardown with a replacement writer.
type adjRIBOut struct {
	mu      sync.Mutex
	session *Session
	routes  map[adjOutKey]*adjRIBOutRoute
	// entries holds the slots routes points at; every reset of routes clears
	// it (adjRIBOutEntries).
	entries adjRIBOutEntries
	// sourcePaths is a derived index of source-owned ADD-PATH slots, keyed
	// before outgoing identifier generation. It has the same lifetime as
	// routes, not the recent-update cache or its allocator mappings.
	sourcePaths map[adjOutSourceKey]uint32
	// selectedPaths is a derived index over current routes, not a selection
	// history. It retires exact output slots after a selected source changes.
	selectedPaths map[fwdPathKey]selectedSlots
	// displacedPaths indexes direct-held slots that displaced or held back a
	// RIB selected route, keyed by the original selected fwdPathKey. Nil until
	// a direct route collides with a RIB route; cleared on RIB withdrawal,
	// RIB exit, hand-back, slot deletion, or session reset.
	displacedPaths map[fwdPathKey]selectedSlots
	// displaced stores the displaced or held-back RIB-selected route per
	// direct-held slot. Stored lazily on adjRIBOut rather than inline on
	// adjRIBOutRoute so non-colliding routes keep adjRIBOutRoute <= 152 bytes.
	displaced map[adjOutKey]displacedRIBEntry
	// heldBackAttempt records the most recent Session.selectedAttempt whose
	// selected announcement was held back by a directHeld slot, read under mu
	// by writeSelected while writeMu is still held.
	heldBackAttempt uint64
	// giveBacks lists the routes a refusal withdrew under writeMu, whose slot
	// can owe the peer a route of another origin (Peer.giveBackDisplaced). Nil
	// until a refusal withdraws one. Every reset of routes clears it.
	giveBacks []refusedGiveBack
	// giveBackWake tells the peer's readvertise worker that giveBacks is not
	// empty. Capacity 1; senders never block. NewPeer sets it once.
	giveBackWake chan struct{}
	// operatorSent holds the message IDs that the operator's routes in the tables
	// of ended sessions were sent under. The RIB's peer-up replay names a route by
	// that ID, and by nothing that says whose it is (adjOutWrite.recordOrigin). The
	// value is endedSessions when the table was cleared. Nil when none was held.
	operatorSent map[uint64]uint64
	// endedSessions counts the resets of this table, one or more for each session.
	endedSessions uint64
	// owed holds the keys whose owner withdrawal this destination did not
	// emit, because the RIB elects what replaces the route
	// (adjOutWrite.allow). Every reset of routes clears it: a record is framed
	// for the session it was owed to.
	owed map[adjOutKey]*adjOutOwed
	// owedSlab allocates the adjOutOwed records owed points at in chunks;
	// cleared when owed drains past adjRIBOutOwedReclaimThreshold or on dropOwed.
	owedSlab adjRIBOutOwedSlab
	// departureLate says that a departure command ended its wait while this
	// destination still owed its keys (joinDeparture). A later command does not
	// wait again before the owed set was empty once: a full table is a hundred
	// commands or more, and a wait for each would hold up the next client for
	// minutes. Atomic, because a write that blocks in the socket can hold mu. A
	// mark that is set just after the set emptied only spares one more wait.
	departureLate atomic.Bool
	// tombstones holds the keys of source-owned entries a write deleted
	// outside a recovery decision, at a destination without ADD-PATH send:
	// a candidate still in flight to this writer, or dropped on a generation
	// move, would otherwise meet no entry and be written with no election.
	// Every reset of routes clears it, and it holds at most one key per
	// prefix so deleted in this session.
	tombstones map[adjOutKey]struct{}
	// released holds the exact sent receipts a write removed while their
	// source held an in-place import invalidation open
	// (adjOutWrite.keepReleased): the owner, its slot (identifier reservation
	// and ingress binding), the revision and the invalidation's apply epoch.
	// Only that invalidation's abort restore re-installs one
	// (sentOwnerCurrent); an install of the key, the source's own withdrawal
	// or the owner's exact removal drops it, and so do the invalidation's
	// release, the source's departure, revocation and stop
	// (Reactor.dropReleasedSource). Every reset of routes clears it. A key
	// holds at most one record per owner (keepReleased), so it holds at most
	// one record for each source whose receipt of the key an invalidation still
	// open removed in this session: the records live only for that window.
	released map[adjOutKey][]adjOutReleased
	// outputCut is a monotonic per-Session ownership/arbitration fence, advanced
	// under mu on every native Adj-RIB-Out mutation (install, replace, delete,
	// owed/contested/tombstone/released/PATHS-LIMIT changes). Never wraps or
	// resets on a live session; invalidates when the session retires.
	outputCut uint64
	// peakRoutes, peakTombstones and peakOwed record high-water map sizes since
	// the last empty-table reclaim or session reset so maybeReclaimLocked can
	// free oversized Go map bucket arrays once a table drains after a mass
	// withdrawal without thrashing small steady-state cycles.
	peakRoutes     int
	peakTombstones int
	peakOwed       int
	pending        bool
	// suppressed counts the routes this peer was NOT sent because it already
	// held them. A suppression and a drop are different outcomes and an operator
	// must be able to tell them apart (ai/rules/principles.md), so the count is
	// kept beside the debug line adjOutWrite.noteSuppressed writes.
	suppressed atomic.Uint64
	// withheld counts the routes this peer was NOT withdrawn from, because the
	// session had advertised nothing for a withdrawal to name (RFC 4271
	// Section 4.3, withdrawBatchFromPeers). It sits beside suppressed for the
	// same reason: an operator reading a peer that received no UPDATE must be
	// able to tell which decision produced the silence.
	withheld atomic.Uint64
	// heldForRIB counts direct withdrawals that were held back because the
	// RIB's selected route held the prefix slot and no direct route did. Kept
	// separate from withheld so the two outcomes never conflate.
	heldForRIB atomic.Uint64
	// exported is how much of each count above the reactor's Prometheus
	// counters already carry (reactorMetrics.exportAdjRIBOutCounters).
	exported adjRIBOutExported
}

// adjRIBOutExported holds the part of each Adj-RIB-Out count already added to
// its Prometheus counter, so the metrics refresh adds only what arrived since.
// The counts stay atomics the writer bumps with no metrics lookup, and the
// refresh turns them into the per-peer counters an operator scrapes. NOT safe
// for concurrent use: only updatePeriodicMetrics, on the one metricsUpdateLoop
// goroutine, reads or writes it.
type adjRIBOutExported struct {
	suppressed uint64
	withheld   uint64
	heldForRIB uint64
}

// adjOutAuthority separates forwarded paths from fenced maintenance.
// Unspecified is invalid for a source-bound writer, never local permission.
type adjOutAuthority uint8

const (
	adjOutUnspecified adjOutAuthority = iota
	adjOutForwarded
	adjOutExpected
	adjOutRecovery
	adjOutInitial
	adjOutSelected
)

// adjOutPath is borrowed producer provenance for one final native path.
// Ordinary withdrawal equality deliberately excludes revision.
type adjOutPath struct {
	source   *Peer
	received uint32
	addPath  bool
	revision uint64
	// generation is the owner's source session generation
	// (Peer.forwardGeneration) when the path was written. Ownership equality
	// ignores it, so a GR-retained path stays withdrawable by the same source
	// on its new session; it tells which session of the source wrote it.
	generation uint64
	// revocation is the owner's Peer.forwardRevocation when the path was
	// written. Equality ignores it like the generation;
	// adjOutOwnerSessionCurrent reads both.
	revocation uint64
	// policyEpoch is the original admission, never the epoch at replay/write.
	// Ordinary withdrawal identity deliberately ignores it; announcement
	// fences read it through sourcePolicyCurrent (allow's announcement and
	// expected-owner checks, adjOutHolds, heldSurvivor).
	policyEpoch uint64
	// message is the owner's RECEIVED message ID, the revision of the source's
	// route the destination holds. revision is the SENT receipt's ID and
	// cannot say which received revision that was, so an elected candidate is
	// compared with this field (recoveryAdmission.admit). Equality ignores it.
	message       uint64
	sourceReceipt uint64
	connectionID  uint64 // Original physical source on this current SENT slot, never history.
}

// adjOutAnnouncer is one source session that announced an owed key: the
// source and its session generation (Peer.forwardGeneration) at the write.
type adjOutAnnouncer struct {
	source     *Peer
	generation uint64
}

// adjOutExclusion is one source a record's election skips, bounded by a
// forward generation (Peer.forwardGeneration) at or above every session of
// that source the exclusion covers: a departure's ended session, a chosen
// survivor's session that ended before its write, or, for a survivor the
// round judged sessionless (recoveryAdmission.unsendableSurvivor), the newest
// generation issued when the round's source snapshot was taken
// (recoverySourceSnapshot.issued). A later session of the source is not
// excluded, so its route, graceful-restart retained or live, stays electable.
// departed is the newest session a DEPARTURE covers, zero when none did: only
// a departure says a path is gone, so only it lets a write withdraw one. A
// survivor that could not be written says only that it cannot be sent.
// receipt names the ended session an election excluded, zero for a departure's
// exclusion. The close of that receipt lifts the election's part
// (adjOutOwed.liftElection), and a round excludes one receipt at most once.
type adjOutExclusion struct {
	source     uint64 // original Peer owner, never address identity
	generation uint64
	departed   uint64
	receipt    uint64
}

// adjOutOwed is one key whose decision belongs to the destination's recovery
// worker. It names the destination session it was owed to, and carries a copy
// of the destination-framed NLRI, because the writer's bytes are pooled. A key
// keeps ONE record while it is owed: every later owe merges into it, so a
// round deciding the key never loses an owe made while it ran. Pointer-bearing
// fields sit first to minimize GC ptrdata scanning. Every field is read and
// written under adjRIBOut.mu (except nlri, which is immutable once the record
// is published, and done after doneCh initializes it under adjRIBOut.mu).
type adjOutOwed struct {
	session *Session
	// nlri points into nlriInline for NLRIs up to len(nlriInline) octets
	// (IPv4/IPv6 with or without 4-octet ADD-PATH Path ID, VPNv4), or a
	// dedicated heap slice for longer NLRIs (e.g. FlowSpec, EVPN). Immutable
	// after creation (apart from oweAnnouncementFraming before releasing mu).
	nlri []byte
	// excluded names the sources whose candidates the election skips, each
	// up to its session bound: a departed source, and a chosen survivor whose
	// session ended before its write. An owner withdrawal or a lifecycle
	// removal excludes nobody. Bounded by the configured sources.
	excluded []adjOutExclusion
	// movers are the owner identities of forwarded WITHDRAWALS of the key
	// since the last round's snapshot. Only the chosen candidate's own
	// withdrawal makes a decision's route dead, so the admission compares the
	// candidate with this set. Bounded by the distinct paths that wrote.
	movers []adjOutPath
	// announcers are the source sessions that announced the key while it was
	// owed. Unlike movers it is not cleared at snapshot and dies with the
	// record: a round subtracts from excluded every source whose announcer is
	// still current or newer than the exclusion's bound, so a reconnected
	// source's new route stays electable whichever of its departure and its
	// re-announcement reached the writer first, and after that new session
	// ended under graceful restart. Bounded by the configured sources.
	announcers []adjOutAnnouncer
	// done is allocated lazily by doneCh when a waiter (oweDeparture) needs
	// completion notification, and closed when the record leaves the owed set,
	// whatever removed it: a decision, an originated announcement, or a table
	// reset. Nil when no waiter ever asked for it.
	done chan struct{}
	// epoch moves whenever the question asked of the RIB changes (a source
	// is excluded), so an admission answering an older question leaves the
	// key owed for the next round instead of writing a stale answer.
	epoch  uint64
	family family.Family
	// announced reports a forwarded or initial-replay ANNOUNCEMENT of the key
	// since the last round's snapshot: a route the round's drain may not
	// have applied. The admission still decides, and leaves the key owed with
	// its epoch moved, so the next round elects with the newer route.
	announced bool
	// nlriInline stores small destination-framed NLRIs inline inside the slab
	// slot so owe avoids a per-prefix heap allocation. 24 octets covers IPv4,
	// IPv6 /128, IPv4/IPv6 with 4-octet ADD-PATH Path ID (21 octets max), and
	// VPNv4 without increasing struct size past 152 octets on 64-bit targets.
	nlriInline [24]byte
}

// doneCh returns the record's completion channel, allocating it lazily on the
// first waiter (oweDeparture). Explicit withdrawals and PATHS-LIMIT elections
// never wait on a record, so leaving done nil avoids allocating a channel per
// owed key. MUST be called with adjRIBOut.mu held.
func (o *adjOutOwed) doneCh() <-chan struct{} {
	if o.done == nil {
		o.done = make(chan struct{})
	}
	return o.done
}

// owe returns the key's record, creating it from owedSlab when the key is not
// owed. The copy is deliberate: raw is the write's staging storage
// (adjOutWrite.stageOwe), which the pooled writer reuses, and the record
// outlives the write. Small NLRIs copy into record.nlriInline with zero extra
// heap allocation, and done stays nil until doneCh is called. MUST be called
// with mu held.
func (a *adjRIBOut) owe(key adjOutKey, session *Session, fam family.Family, raw []byte) *adjOutOwed {
	if record := a.owed[key]; record != nil {
		return record
	}
	if a.owed == nil {
		a.owed = make(map[adjOutKey]*adjOutOwed)
	}
	record := a.owedSlab.take(len(a.owed))
	record.session = session
	record.family = fam
	if len(raw) > 0 {
		if len(raw) <= len(record.nlriInline) {
			n := copy(record.nlriInline[:], raw)
			record.nlri = record.nlriInline[:n:n]
		} else {
			record.nlri = append([]byte(nil), raw...)
		}
	}
	a.owed[key] = record
	if len(a.owed) > a.peakOwed {
		a.peakOwed = len(a.owed)
	}
	a.outputCut++
	return record
}

// exclude merges exclusion into the record's excluded set, raising each bound
// of an existing exclusion of the source and never lowering one, and moves
// the epoch, so a round that asked without it never settles the key. An older
// session's departure merged later therefore never narrows what a newer one
// covers.
func (o *adjOutOwed) exclude(exclusion adjOutExclusion) {
	o.epoch++
	for i := range o.excluded {
		existing := &o.excluded[i]
		if existing.source != exclusion.source {
			continue
		}
		existing.generation = max(existing.generation, exclusion.generation)
		existing.departed = max(existing.departed, exclusion.departed)
		existing.receipt = max(existing.receipt, exclusion.receipt)
		return
	}
	o.excluded = append(o.excluded, exclusion)
}

// exclusionOf returns the record's exclusion of source, and whether it has one.
func (o *adjOutOwed) exclusionOf(source uint64) (adjOutExclusion, bool) {
	for _, exclusion := range o.excluded {
		if exclusion.source == source {
			return exclusion, true
		}
	}
	return adjOutExclusion{}, false
}

// spares reports whether owner's path is newer than every departure the
// record's exclusion of owner's source carries: written by a session no
// departure covers, live or retained by graceful restart. A recovery write
// withdraws nothing such a path holds. RFC 4724 Section 4.2: "it MUST
// retain the routes received from the peer for all the address families that
// were previously received in the Graceful Restart Capability and MUST mark
// them as stale routing information." MUST be called with adjRIBOut.mu held.
func (o *adjOutOwed) spares(owner adjOutPath) bool {
	if owner.source == nil {
		return false
	}
	exclusion, excluded := o.exclusionOf(owner.source.sourceOwner)
	if !excluded {
		return false
	}
	return owner.generation > exclusion.departed
}

// noteAnnouncer records a source-bound announcement of the key by owner: an
// ANNOUNCE mover, and owner's session as a current announcer. A source the
// record excludes moves the epoch on entering the set, because the next
// round subtracts it and so asks the RIB another question. MUST be called
// with adjRIBOut.mu held.
func (o *adjOutOwed) noteAnnouncer(owner adjOutPath, mover bool) {
	if mover {
		o.announced = true
	}
	for i := range o.announcers {
		if o.announcers[i].source == owner.source {
			// A policy reload can offer a route of an older session, which ended.
			o.announcers[i].generation = max(o.announcers[i].generation, owner.generation)
			return
		}
	}
	o.announcers = append(o.announcers, adjOutAnnouncer{source: owner.source, generation: owner.generation})
	if _, excluded := o.exclusionOf(owner.source.sourceOwner); excluded {
		o.epoch++
	}
}

// electableExcluded returns the excluded sources a round asks the RIB to
// skip: excluded minus every source with an announcer that is still current
// or newer than the exclusion's bound. A current session's route for the
// key is a valid candidate, a newer session's route that graceful restart
// retained is one too, and the RIB already released or replaced the departed
// session's paths unless GR retained them. Returns nil with zero allocations
// when no excluded source applies; otherwise returns a fresh slice the caller
// may append to. MUST be called with adjRIBOut.mu held.
func (o *adjOutOwed) electableExcluded() []uint64 {
	if len(o.excluded) == 0 {
		return nil
	}
	var excluded []uint64
	for _, exclusion := range o.excluded {
		if o.announcerLifts(exclusion) {
			continue
		}
		if excluded == nil {
			excluded = make([]uint64, 0, len(o.excluded))
		}
		excluded = append(excluded, exclusion.source)
	}
	return excluded
}

// announcerLifts reports whether an announcer of the exclusion's source lifts
// it: its session is current, or newer than the exclusion's bound. Every
// announcer of the address is asked, because a Peer rebuilt for the address
// is a second announcer beside the old one.
func (o *adjOutOwed) announcerLifts(exclusion adjOutExclusion) bool {
	for i := range o.announcers {
		announcer := &o.announcers[i]
		if announcer.source.sourceOwner != exclusion.source {
			continue
		}
		if forwardSourceCurrent(announcer.source, announcer.generation) {
			return true
		}
		// RFC 4724 Section 4.2: "The router MUST NOT differentiate between
		// stale and other routing information during forwarding."
		if announcer.generation > exclusion.generation {
			return true
		}
	}
	return false
}

// noteMover records a forwarded withdrawal of the key by owner.
func (o *adjOutOwed) noteMover(owner adjOutPath) {
	for i := range o.movers {
		if adjOutSameOwner(o.movers[i], owner) {
			return
		}
	}
	o.movers = append(o.movers, owner)
}

// moved reports whether candidate withdrew the key since the snapshot.
func (o *adjOutOwed) moved(candidate adjOutPath) bool {
	for i := range o.movers {
		if adjOutSameOwner(o.movers[i], candidate) {
			return true
		}
	}
	return false
}

// removeOwed removes the key's record when it is still record, and completes
// its waiters if any asked for doneCh. MUST be called with mu held.
func (a *adjRIBOut) removeOwed(key adjOutKey, record *adjOutOwed) {
	if record == nil {
		return
	}
	if a.owed[key] != record {
		return
	}
	delete(a.owed, key)
	if len(a.owed) == 0 {
		a.departureLate.Store(false)
		if a.peakOwed >= adjRIBOutOwedReclaimThreshold {
			a.owed = nil
			a.owedSlab.clear()
			a.peakOwed = 0
		}
	}
	a.outputCut++
	if record.done != nil {
		close(record.done)
	}
}

// dropOwed empties the owed set with the table it belongs to, and completes
// every waiter: the session that owed the keys is gone, and so is every route
// the keys could have replaced. MUST be called with mu held.
func (a *adjRIBOut) dropOwed() {
	if len(a.owed) != 0 {
		a.outputCut++
	}
	for _, record := range a.owed {
		if record.done != nil {
			close(record.done)
		}
	}
	a.owed = nil
	a.departureLate.Store(false)
	a.owedSlab.clear()
	a.peakOwed = 0
}

// adjOutKey adds presence to fwdPathKey: identifier zero is a valid identifier.
type adjOutKey struct {
	path    fwdPathKey
	addPath bool
}

// adjOutSourceKey names an ingress path independently of its outgoing ID.
// A nil source is not indexed; the zero key is therefore uninitialized.
type adjOutSourceKey struct {
	path    fwdPathKey
	source  *Peer
	addPath bool
}

func adjOutSourceKeyFor(key *adjOutKey, owner adjOutPath) adjOutSourceKey {
	out := adjOutSourceKey{path: key.path, source: owner.source, addPath: owner.addPath}
	out.path.received = owner.received
	return out
}

// setOwner updates the derived ingress index when a recorded slot changes
// ownership. The caller MUST hold mu and retain a newly installed outgoing ID.
func (a *adjRIBOut) setOwner(key *adjOutKey, entry *adjRIBOutRoute, owner adjOutPath) {
	if key.addPath {
		if !adjOutSameOwner(entry.owner, owner) {
			if entry.owner.source != nil {
				delete(a.sourcePaths, adjOutSourceKeyFor(key, entry.owner))
			}
			if owner.source != nil {
				if a.sourcePaths == nil {
					a.sourcePaths = make(map[adjOutSourceKey]uint32)
				}
				a.sourcePaths[adjOutSourceKeyFor(key, owner)] = key.path.received
			}
		}
	}
	entry.owner = owner
	a.outputCut++
}

// releasePath drops a recorded slot's identifier reservation and derived
// ingress binding. The caller MUST hold mu and remove the slot from routes.
func (a *adjRIBOut) releasePath(key *adjOutKey, entry *adjRIBOutRoute) {
	if !key.addPath {
		return
	}
	if entry.owner.source != nil {
		delete(a.sourcePaths, adjOutSourceKeyFor(key, entry.owner))
	}
	fwdPathIDs.release(key.path.received)
	a.outputCut++
}

// displacedRIBEntry records a RIB-selected route that a direct-held slot
// displaced or held back while directHeld stood. Kept in adjRIBOut.displaced
// so adjRIBOutRoute stays compact (<= 152 bytes).
type displacedRIBEntry struct {
	owner    plugin.SelectedOwner
	key      fwdPathKey
	revision uint64
	attempt  uint64
}

// adjRIBOutRoute retains no forwarded attributes. Local advertisements share
// one signature per body. Received advertisements share one fixed-size digest
// per body section, the evidence that a later write of the same received UPDATE
// would repeat what the peer holds. Both keep exact NLRI when the semantic key
// loses wire information (labels, framing, or noncanonical prefix bits).
//
// initialRelay marks a slot written by a stored-route relay marked
// initial-update: a peer-up replay, an interface flip or a policy reload. It is
// the only slot a live forward or a validation relay can repeat
// (adjOutWrite.comparesReceived).
//
// selection is a pointer rather than an inline 144-byte selectedOutput so
// RS-forwarded and local-unselected routes keep selection nil with zero
// allocation, halving per-route memory footprint. Pointer-bearing fields sit
// first to minimize GC ptrdata scanning.
type adjRIBOutRoute struct {
	signature    []byte
	exactNLRI    []byte
	selection    *selectedOutput
	owner        adjOutPath
	revision     uint64
	initialRelay bool
	// contested is sticky: some candidate other than this owner reached the
	// writer for the key since the entry was installed (another source's
	// announcement, an announcement meeting a record or a tombstone, or a
	// recovery write). The owner's own re-announcement is the election only
	// while it is clear. It dies with the entry.
	contested bool
	// directHeld is true while a direct-rail route owns this slot. While set,
	// RIB selected announcements are held back (recording displaced metadata in
	// adjRIBOut.displaced) rather than overwriting the slot.
	directHeld bool
	// origin is the kind of origin whose version of the route the peer holds. It
	// outlives directHeld: a slot that is being handed back to the RIB still
	// holds the direct route until the RIB's own is written.
	origin originSlotKind
	// judged is the exportGeneration under which a forward last wrote this route or
	// found it unchanged, zero for every other writer (fwdItem.exportOvertakes). It
	// is 32 bits wide to fill the padding of the struct.
	judged uint32
}

// originSlotKind names who, among the origins of a route Ze originates, put it
// in a slot. A refused or denied announcement withdraws only what its own kind of
// origin sent (adjOutWrite.allow).
type originSlotKind uint8

const (
	// originSlotOther: a named-commit route, a legacy fallback, or a route of
	// another speaker or of the RIB.
	originSlotOther originSlotKind = iota
	// originSlotOperator: a direct route no participant is tracked for.
	originSlotOperator
	// originSlotParticipant: a direct route of a tracked bus participant.
	originSlotParticipant
	// originSlotStatic: a static route of the peer's configuration.
	originSlotStatic
	// originSlotDefault: the default route of `default-originate`.
	originSlotDefault
	// originSlotPlugin: a route a plugin registered for the peer's configuration.
	originSlotPlugin
)

// configured reports whether the peer's configuration is the origin.
func (k originSlotKind) configured() bool {
	return k >= originSlotStatic
}

func (r *adjRIBOutRoute) originSlot() originSlotKind {
	return r.origin
}

// displacedEntry returns the displaced-RIB record for key, if any.
// Caller MUST hold mu.
func (a *adjRIBOut) displacedEntry(key adjOutKey) (displacedRIBEntry, bool) {
	if len(a.displaced) == 0 {
		return displacedRIBEntry{}, false
	}
	d, ok := a.displaced[key]
	if !ok {
		return displacedRIBEntry{}, false
	}
	if d.owner.Done() == nil {
		return displacedRIBEntry{}, false
	}
	return d, true
}

// hasDisplacedRIB reports whether key records a displaced or held-back RIB
// selected route waiting for hand-back on direct withdrawal.
// Caller MUST hold mu.
func (a *adjRIBOut) hasDisplacedRIB(key adjOutKey) bool {
	_, ok := a.displacedEntry(key)
	return ok
}

// hasSelection reports whether this route slot carries a RIB-selected output.
func (r *adjRIBOutRoute) hasSelection() bool {
	return r != nil && r.selection != nil && r.selection.owner.Done() != nil
}

// selectionValue returns the slot's selectedOutput, or the zero value when the
// route was written by a non-selected rail.
func (r *adjRIBOutRoute) selectionValue() selectedOutput {
	if r == nil {
		return selectedOutput{}
	}
	if r.selection == nil {
		return selectedOutput{}
	}
	return *r.selection
}

// setSelection stores next on the slot, allocating a selectedOutput only when
// next carries a selecting owner and releasing the pointer otherwise.
func (r *adjRIBOutRoute) setSelection(next selectedOutput) {
	if next.owner.Done() == nil {
		r.clearSelection()
		return
	}
	if r.selection == nil {
		r.selection = new(selectedOutput)
	}
	*r.selection = next
}

// clearSelection drops any selectedOutput attached to the slot.
func (r *adjRIBOutRoute) clearSelection() {
	if r == nil {
		return
	}
	r.selection = nil
}

// tombstone notes a deleted source-owned key. MUST be called with mu held.
func (a *adjRIBOut) tombstone(key adjOutKey) {
	if a.tombstones == nil {
		a.tombstones = make(map[adjOutKey]struct{})
	}
	a.tombstones[key] = struct{}{}
	if len(a.tombstones) > a.peakTombstones {
		a.peakTombstones = len(a.tombstones)
	}
	a.outputCut++
}

// tombstoned reports whether key is tombstoned. The emptiness test keeps the
// common write free of a lookup. MUST be called with mu held.
func (a *adjRIBOut) tombstoned(key adjOutKey) bool {
	if len(a.tombstones) == 0 {
		return false
	}
	_, found := a.tombstones[key]
	return found
}

// clearRoutes empties routes and everything framed for them: source bindings,
// identifier reservations, the owed set, tombstones and released receipts.
// MUST hold mu.
func (a *adjRIBOut) clearRoutes() {
	a.keepOperatorSent()
	if len(a.routes) != 0 {
		fwdPathIDs.mu.Lock()
		for key := range a.routes {
			if key.addPath {
				fwdPathIDs.releaseLocked(key.path.received)
			}
		}
		fwdPathIDs.mu.Unlock()
	}
	if len(a.released) != 0 {
		fwdPathIDs.mu.Lock()
		// An ADD-PATH key holds one record (takeReleased), so one reservation.
		for key := range a.released {
			if key.addPath {
				fwdPathIDs.releaseLocked(key.path.received)
			}
		}
		fwdPathIDs.mu.Unlock()
	}
	a.sourcePaths = nil
	a.selectedPaths = nil
	a.displacedPaths = nil
	a.displaced = nil
	a.heldBackAttempt = 0
	a.giveBacks = nil
	a.routes = nil
	a.entries.clear()
	a.tombstones = nil
	a.released = nil
	a.peakRoutes = 0
	a.peakTombstones = 0
	a.dropOwed()
	a.outputCut++
	a.pending = false
}

// maybeReclaimLocked releases unused entry chunks and oversized Go map bucket
// arrays after mass withdrawals once freed slots (or peak table population on
// an empty table) reach adjRIBOutReclaimThreshold. Small steady-state cycles
// stay below the threshold and keep reusing slots and buckets with zero
// allocations. Live tombstones are never discarded prematurely; only an empty
// oversized tombstones map is reset to nil. MUST be called with mu held.
func (a *adjRIBOut) maybeReclaimLocked() {
	if len(a.tombstones) == 0 && a.peakTombstones >= adjRIBOutReclaimThreshold {
		a.tombstones = nil
		a.peakTombstones = 0
	}
	if len(a.routes) == 0 {
		if a.peakRoutes < adjRIBOutReclaimThreshold {
			return
		}
		a.entries.clear()
		a.routes = nil
		if len(a.sourcePaths) == 0 {
			a.sourcePaths = nil
		}
		if len(a.selectedPaths) == 0 {
			a.selectedPaths = nil
		}
		if len(a.displacedPaths) == 0 {
			a.displacedPaths = nil
		}
		if len(a.displaced) == 0 {
			a.displaced = nil
		}
		a.peakRoutes = 0
		return
	}
	if len(a.entries.freed) < adjRIBOutReclaimThreshold {
		return
	}
	if len(a.entries.freed) < 4*len(a.routes) {
		return
	}
	a.compactLocked()
}

// compactLocked repacks surviving entries into a fresh entry store and
// right-sized maps so dead chunks and oversized Go map bucket arrays can be
// garbage-collected. Every *adjRIBOutRoute pointer is confined to a.routes
// under a.mu (with writers also serialized by Session.writeMu), and old slots
// are left untouched for GC rather than zeroed in place. MUST be called with
// mu held.
func (a *adjRIBOut) compactLocked() {
	var freshEntries adjRIBOutEntries
	freshRoutes := make(map[adjOutKey]*adjRIBOutRoute, len(a.routes))
	for key, old := range a.routes {
		if old == nil {
			continue
		}
		slot := freshEntries.take()
		*slot = *old
		freshRoutes[key] = slot
	}
	a.entries = freshEntries
	a.routes = freshRoutes
	if len(a.sourcePaths) == 0 {
		a.sourcePaths = nil
	} else {
		freshSource := make(map[adjOutSourceKey]uint32, len(a.sourcePaths))
		maps.Copy(freshSource, a.sourcePaths)
		a.sourcePaths = freshSource
	}
	if len(a.selectedPaths) == 0 {
		a.selectedPaths = nil
	} else {
		freshSelected := make(map[fwdPathKey]selectedSlots, len(a.selectedPaths))
		maps.Copy(freshSelected, a.selectedPaths)
		a.selectedPaths = freshSelected
	}
	if len(a.displacedPaths) == 0 {
		a.displacedPaths = nil
	} else {
		freshDisplacedPaths := make(map[fwdPathKey]selectedSlots, len(a.displacedPaths))
		maps.Copy(freshDisplacedPaths, a.displacedPaths)
		a.displacedPaths = freshDisplacedPaths
	}
	if len(a.displaced) == 0 {
		a.displaced = nil
	} else {
		freshDisplaced := make(map[adjOutKey]displacedRIBEntry, len(a.displaced))
		maps.Copy(freshDisplaced, a.displaced)
		a.displaced = freshDisplaced
	}
}

// currentOutputCut returns the monotonic output cut bound to session, or false
// if the table is no longer bound to session.
func (a *adjRIBOut) currentOutputCut(session *Session) (uint64, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.session == nil && session != nil {
		a.session = session
	}
	if a.session != session {
		return 0, false
	}
	return a.outputCut, true
}

// adjRIBOutSignature borrows the normalized attributes of one outgoing path.
// RFC 4760 Section 3 puts next-hop and NLRI together in MP_REACH. Retain its
// family, next hop and flags, omitting the sibling NLRIs and the length field
// and Extended Length bit that describe the whole batch. The key and exact
// NLRI bytes identify the individual route. Classic IPv4 uses before alone.
type adjRIBOutSignature struct {
	before, nextHop, after []byte
	flags                  attribute.AttributeFlags
	mp                     bool
}

// equal compares the borrowed ranges without allocating on reannouncement.
func (s adjRIBOutSignature) equal(stored []byte) bool {
	if !s.mp {
		return bytes.Equal(stored, s.before)
	}
	if len(stored) != len(s.before)+2+len(s.nextHop)+len(s.after) {
		return false
	}
	if !bytes.HasPrefix(stored, s.before) {
		return false
	}
	stored = stored[len(s.before):]
	if stored[0] != byte(s.flags) {
		return false
	}
	if stored[1] != byte(attribute.AttrMPReachNLRI) {
		return false
	}
	return bytes.Equal(stored[2:2+len(s.nextHop)], s.nextHop) && bytes.Equal(stored[2+len(s.nextHop):], s.after)
}

// store detaches one shared signature per output section from the build buffer.
func (s adjRIBOutSignature) store() []byte {
	if !s.mp {
		return append([]byte{}, s.before...)
	}
	owned := make([]byte, 0, len(s.before)+2+len(s.nextHop)+len(s.after))
	owned = append(owned, s.before...)
	owned = append(owned, byte(s.flags), byte(attribute.AttrMPReachNLRI))
	owned = append(owned, s.nextHop...)
	return append(owned, s.after...)
}

// reset empties the table.
//
// Called on session teardown. RFC 4271 Section 3.2 makes the Adj-RIB-Out a model
// of what a PEER holds, and a peer reached over a new TCP connection holds
// nothing: RFC 4271 Section 6.3 has the receiver delete every route from a
// session that closed. Keeping the table across a teardown would suppress the
// re-advertisement the new session is owed, which is the one way a suppression
// table can blackhole a prefix.
func (a *adjRIBOut) reset() {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.clearRoutes()
	a.session = nil
	a.endedSessions++
}

// dropReplayedOperators forgets the operator's message IDs of older sessions. It
// is called at the end of a session that the RIB owed no replay any more: the
// routes they name were sent again, and are in this table, or are gone. A session
// cut before that keeps them for the next one, and so does one that wrote nothing.
func (a *adjRIBOut) dropReplayedOperators() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.session == nil {
		return
	}
	for id, ended := range a.operatorSent {
		if ended != a.endedSessions {
			delete(a.operatorSent, id)
		}
	}
}

// keepOperatorSent notes the message IDs of the operator's routes before routes is
// dropped. MUST hold mu.
func (a *adjRIBOut) keepOperatorSent() {
	for _, entry := range a.routes {
		if entry.originSlot() != originSlotOperator {
			continue
		}
		if a.operatorSent == nil {
			a.operatorSent = make(map[uint64]uint64)
		}
		a.operatorSent[entry.revision] = a.endedSessions
	}
}

// suppressedCount is how many routes this peer was not sent because it already
// held them. Read by tests and by the metrics refresh that publishes
// ze_bgp_adj_rib_out_suppressed_total. Safe for concurrent use.
func (a *adjRIBOut) suppressedCount() uint64 {
	return a.suppressed.Load()
}

// withheldCount is how many routes this peer was not withdrawn from, because the
// session had advertised nothing. Read by tests and by the metrics refresh
// that publishes ze_bgp_adj_rib_out_withheld_total. Safe for concurrent use.
func (a *adjRIBOut) withheldCount() uint64 {
	return a.withheld.Load()
}

// HeldForRIBCount is how many direct withdrawals were held back on this peer
// because the RIB's selected route held the prefix slot and no direct route did.
// Kept separate from withheldCount. Read by tests and by the metrics refresh
// that publishes ze_bgp_adj_rib_out_held_for_rib_total. Safe for concurrent use.
func (a *adjRIBOut) HeldForRIBCount() uint64 {
	return a.heldForRIB.Load()
}

// slotRevision returns the current sent revision recorded for key on session,
// or (0, false) when session does not match or key has no installed entry.
// Safe for concurrent use.
func (a *adjRIBOut) slotRevision(session *Session, key adjOutKey) (uint64, bool) {
	if a == nil {
		return 0, false
	}
	if session == nil {
		return 0, false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.session != session {
		return 0, false
	}
	entry := a.routes[key]
	if entry == nil {
		return 0, false
	}
	if entry.revision == 0 {
		return 0, false
	}
	return entry.revision, true
}

// hasSourceOwnedOrdinary reports whether this destination session's Adj-RIB-Out
// currently holds at least one source-owned non-FlowSpec route.
func (a *adjRIBOut) hasSourceOwnedOrdinary(session *Session) bool {
	if a == nil {
		return false
	}
	if session == nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.session != session {
		return false
	}
	for key, entry := range a.routes {
		if entry != nil && entry.owner.source != nil && !ribevents.IsFlowSpec(key.path.family) {
			return true
		}
	}
	return false
}

// recordWithheld counts routes a withdrawal did not take from one peer.
func (a *adjRIBOut) recordWithheld(routes int) {
	if routes <= 0 {
		return
	}
	a.withheld.Add(uint64(routes)) //nolint:gosec // G115: a batch's NLRI count is non-negative
	adjRIBOutWithheld.Add(uint64(routes))
}

// recordHeldForRIB counts direct withdrawals held back because the RIB's
// selected route holds the slot. Kept separate from recordWithheld.
func (a *adjRIBOut) recordHeldForRIB(routes int) {
	if routes <= 0 {
		return
	}
	a.heldForRIB.Add(uint64(routes)) //nolint:gosec // G115: a batch's NLRI count is non-negative
	adjRIBOutHeldForRIB.Add(uint64(routes))
}

// adjRIBOutSuppressed is the same count over every peer, for a test that has no
// Peer in hand.
var adjRIBOutSuppressed atomic.Uint64

// adjRIBOutWithheld is withheldCount over every peer, for a test that has no
// Peer in hand.
var adjRIBOutWithheld atomic.Uint64

// adjRIBOutHeldForRIB is HeldForRIBCount over every peer, for a test that has
// no Peer in hand.
var adjRIBOutHeldForRIB atomic.Uint64

// recordSuppressed counts routes withheld from one peer.
func (a *adjRIBOut) recordSuppressed(routes int) {
	if routes <= 0 {
		return
	}
	a.suppressed.Add(uint64(routes)) //nolint:gosec // G115: a batch's NLRI count is non-negative
	adjRIBOutSuppressed.Add(uint64(routes))
}

// announceSignature reads the actual section encoding. IPv4 unicast with an
// IPv6 next hop also travels in MP_REACH (RFC 8950 Section 4). A malformed,
// ambiguous or mismatched MP envelope supplies no duplicate evidence.
func announceSignature(attrs []byte, fam family.Family, nlriLen int, multiprotocol bool) (adjRIBOutSignature, bool) {
	if !multiprotocol {
		return adjRIBOutSignature{before: attrs}, true
	}
	start, flags, value, found := attribute.AttrFind(attrs, attribute.AttrMPReachNLRI)
	if !found {
		return adjRIBOutSignature{}, false
	}
	actual, offset, err := pathsLimitMP(value, true)
	if err != nil {
		return adjRIBOutSignature{}, false
	}
	if actual != fam {
		return adjRIBOutSignature{}, false
	}
	if len(value)-offset != nlriLen {
		return adjRIBOutSignature{}, false
	}
	header := 3
	if flags&attribute.FlagExtLength != 0 {
		header++
	}
	after := attrs[start+header+len(value):]
	if _, _, _, duplicate := attribute.AttrFind(after, attribute.AttrMPReachNLRI); duplicate {
		return adjRIBOutSignature{}, false
	}
	return adjRIBOutSignature{before: attrs[:start], flags: flags &^ attribute.FlagExtLength,
		mp: true, nextHop: value[:offset], after: after}, true
}
