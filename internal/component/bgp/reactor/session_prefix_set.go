// Design: docs/architecture/behavior/fsm-established.md -- the received route set of every family
// RFC: standards/rfc/short/rfc7313.md -- Section 4, a BoRR marks a family's routes stale and the EoRR purges them
// Overview: session_prefix.go -- prefix limit enforcement, checkPrefixLimits
// Related: session_read.go -- processValidatedMessage settles withdraw-only bodies and refresh markers
// Related: peer_stats.go -- sessionPrefixCounts publishes each family's routes-received

package reactor

import (
	"encoding/binary"
	"slices"
	"unsafe"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/family"
)

// identityArenaChunkOctets is the size of one chunk of a family's identity
// arena. A chunk is made once at its final capacity and never moved or grown,
// so a string view into it stays valid for as long as the set holding the view
// keeps it. An identity larger than a chunk gets a chunk of its own size.
const identityArenaChunkOctets = 64 << 10

// identityArena stores the bytes of every route identity longer than
// maxShortPrefixKeyLen octets that one family's set holds, so the set is keyed
// by string views into it and storing a new identity costs no heap allocation
// of its own (ai/rules/performance.md: a per-NLRI function MUST NOT allocate).
// Each identity is stored once. A removed identity's bytes stay in their chunk
// and count as dead until the family's set is rebuilt (compactLongSet).
//
// NOT safe for concurrent use: the session read goroutine owns it, as it owns
// prefixCounts.
type identityArena struct {
	chunks     [][]byte
	liveOctets int
	deadOctets int
}

// store copies key into the arena and returns a string view of the copy, built
// without a second copy as attrpool keys its dedup index (bytesToString,
// attrpool/pool.go). key MUST NOT be empty. The view MUST NOT outlive the
// arena: the set holding it is rebuilt with the arena or dropped with it.
func (a *identityArena) store(key []byte) string {
	last := len(a.chunks) - 1
	if last < 0 || cap(a.chunks[last])-len(a.chunks[last]) < len(key) {
		a.chunks = append(a.chunks, make([]byte, 0, max(identityArenaChunkOctets, len(key))))
		last++
	}
	chunk := a.chunks[last]
	start := len(chunk)
	// Within the chunk's capacity, checked above, so append never moves it.
	chunk = append(chunk, key...)
	a.chunks[last] = chunk
	a.liveOctets += len(key)
	return unsafe.String(&chunk[start], len(key)) //nolint:gosec // audited: chunks never move or shrink while a view of them is in a set
}

// release counts the octets of an identity its set no longer holds as dead.
func (a *identityArena) release(octets int) {
	a.liveOctets -= octets
	a.deadOctets += octets
}

// compactDue reports whether the set over this arena is due a rebuild: its
// dead octets exceed its live octets, and reach one chunk. The second bound
// amortizes the rebuild for a small set: without it, a set of a few identities
// would be rebuilt, a fresh chunk included, on almost every withdrawal.
func (a *identityArena) compactDue() bool {
	if a.deadOctets <= a.liveOctets {
		return false
	}
	return a.deadOctets >= identityArenaChunkOctets
}

// compactLongSet rebuilds a long-identity set over a new arena holding only the
// live identities. Called between messages, never during a walk, because a
// walk or the rollback journal may hold the old set.
func compactLongSet(set map[string]struct{}) (map[string]struct{}, *identityArena) {
	rebuilt := &identityArena{}
	out := make(map[string]struct{}, len(set))
	for key := range set {
		out[rebuilt.store(unsafe.Slice(unsafe.StringData(key), len(key)))] = struct{}{} //nolint:gosec // audited: read-only view, copied into the new arena before the old one is dropped
	}
	return out, rebuilt
}

// staleRouteSet holds the identities of one family that a received RFC 7313
// BoRR marked stale and that the peer has not re-sent since. It has the form
// of the family's current set: a packed short-identity set, a long-identity
// map and the arena under it. An identity lives in the current set or in the
// stale set, never both, so the refresh adds no memory per identity.
type staleRouteSet struct {
	short *packedIdentitySet
	long  map[string]struct{}
	arena *identityArena
}

// size returns the number of identities the stale set holds.
func (st *staleRouteSet) size() int {
	if st == nil {
		return 0
	}
	return st.short.len() + len(st.long)
}

// insertShort puts a packed identity back into the stale set.
func (st *staleRouteSet) insertShort(sk uint64) {
	if st.short == nil {
		st.short = &packedIdentitySet{}
	}
	st.short.insert(sk)
}

// insertLong stores a long identity into the stale set.
func (st *staleRouteSet) insertLong(key []byte) {
	if st.long == nil {
		st.long = make(map[string]struct{})
	}
	if st.arena == nil {
		st.arena = &identityArena{}
	}
	st.long[st.arena.store(key)] = struct{}{}
}

// shortSetFor returns fk's packed short-key set, building the outer map and
// the set lazily on first use.
func (pc *prefixCounts) shortSetFor(fk uint32) *packedIdentitySet {
	if pc.shortSets == nil {
		pc.shortSets = make(map[uint32]*packedIdentitySet)
	}
	set, ok := pc.shortSets[fk]
	if !ok {
		set = &packedIdentitySet{}
		pc.shortSets[fk] = set
	}
	return set
}

// longSetFor returns fk's long-key set and the arena its keys view, building
// both lazily on first use.
func (pc *prefixCounts) longSetFor(fk uint32) (map[string]struct{}, *identityArena) {
	if pc.sets == nil {
		pc.sets = make(map[uint32]map[string]struct{})
	}
	if pc.arenas == nil {
		pc.arenas = make(map[uint32]*identityArena)
	}
	set, ok := pc.sets[fk]
	if !ok {
		set = make(map[string]struct{})
		pc.sets[fk] = set
	}
	arena, ok := pc.arenas[fk]
	if !ok {
		arena = &identityArena{}
		pc.arenas[fk] = arena
	}
	return set, arena
}

// setLen returns the number of distinct route identities fk holds: the
// current set and, during an enhanced route refresh, the stale set. It is the
// family's routes-received, and the size set-based enforcement judges.
func (pc *prefixCounts) setLen(fk uint32) int {
	return pc.shortSets[fk].len() + len(pc.sets[fk]) + pc.stale[fk].size()
}

// hasKey reports whether fk's route set, current or stale, holds the wire
// identity key.
func (pc *prefixCounts) hasKey(fk uint32, key []byte) bool {
	stale := pc.stale[fk]
	if len(key) <= maxShortPrefixKeyLen {
		sk := packShortPrefixKey(key)
		if pc.shortSets[fk].has(sk) {
			return true
		}
		if stale == nil {
			return false
		}
		return stale.short.has(sk)
	}
	if _, ok := pc.sets[fk][string(key)]; ok {
		return true
	}
	if stale == nil {
		return false
	}
	_, ok := stale.long[string(key)]
	return ok
}

// enforcesSet reports whether fk is refused by its set: an installed family,
// or a retained rs-client family. Every other family keeps its set for
// routes-received only, and its maximum judges its offered tally.
func (pc *prefixCounts) enforcesSet(fk uint32) bool {
	if pc.installed[fk] {
		return true
	}
	return pc.retained[fk]
}

// prefixSetChange is one mutation an UPDATE made to a family's set. When
// isShort is true, shortKey holds the packed uint64 key directly so rollback
// allocates nothing. Otherwise entry is a VIEW into the message payload, so a
// change is only replayable while that message is being checked;
// checkPrefixLimits clears the journal before it returns, which is exactly
// that window.
//
// stale says the change touched the stale set of an enhanced route refresh:
// with added, the identity moved from the stale set into the current set (the
// peer re-sent it); without, the identity left the stale set (the peer
// withdrew it).
type prefixSetChange struct {
	fk       uint32
	isShort  bool
	addPath  bool
	added    bool
	stale    bool
	shortKey uint64
	entry    []byte
}

// applyPrefixSetSections applies every section of one UPDATE to its family's
// route set, and settles each PrefixCountInstalled family's count. It returns
// the same pair as applyPrefixCheck.
//
// The set's whole content is here, and it is a SET, not a tally. Each family
// holds the registered identity of every NLRI it currently has. So:
//
//   - a re-announcement of a prefix the peer already has moves nothing, which is
//     what a BGP implicit withdraw (RFC 4271 Section 3.1) actually does to a RIB;
//   - a withdrawal of a prefix ze never held moves nothing;
//   - a route refresh that replays the peer's whole table moves nothing.
//
// None of that is true of an event tally. What this counts is the cardinality of
// the prefixes the peer currently advertises, maintained as they enter and
// leave. It is not the size of any RIB: it is taken before import policy runs,
// so it is above what `show bgp` reports as routes-accepted for a peer whose
// prefixes that policy rejects.
//
// Every family keeps its set, but only an installed or a retained family is
// refused by it (enforcesSet): an `offered` family's maximum judges its offered
// tally, in checkPrefixLimits.
//
// A message REFUSED anywhere never moves any set, exactly as it never reaches
// the RIB (processMessage, session_read.go, returns before plugin delivery).
// Refusal is all-or-nothing across families, and the family that refuses need
// not be one judged by its set: the sets are mutated as the sections are read,
// and checkPrefixLimits keeps the journal alive until the whole message has an
// answer, so rollbackPrefixSets undoes every one of them whichever family said
// no. Counting a family of a message no reader can see would report prefixes
// that are not there.
//
// A family judged by its set stops taking new prefixes the moment its set
// passes its maximum, so one over-limit message can grow a set to maximum+1
// and no further. Without that bound a peer could make ze build a set the size
// of its message before throwing it away, and a Go map does not return its
// buckets when its entries go. The count this reports is therefore maximum+1:
// the size at which the family crossed its bound, not the size the whole
// message would have reached.
func (s *Session) applyPrefixSetSections(
	sections []prefixSection,
	hasLimits bool,
	sectionCounts *[maxPrefixSections]int,
	sectionCounted *[maxPrefixSections]bool,
) (*message.Notification, bool) {
	for i, sec := range sections {
		maximum, over, visited := s.applyPrefixSetSection(sec, hasLimits)
		sectionCounts[i] = visited
		sectionCounted[i] = true
		if !over {
			continue
		}
		// The set size is read before the caller's rollback runs, so the
		// operator is told the size at which the family crossed its bound.
		current := int64(s.prefixCounts.setLen(sec.fk))
		return s.reportPrefixExceeded(sec.fk, s.prefixFamilyName(sec.fk), current, maximum)
	}

	// Every installed family accepted the message, so each one's count is now
	// the size of its set. The delta is routed through the same two helpers the
	// offered mode uses, so the warning threshold, its clear, and the
	// ze_bgp_prefix_count gauge behave identically under both modes.
	for i, sec := range sections {
		if !s.prefixCounts.installed[sec.fk] {
			continue
		}
		if containsPrefixSectionFamily(sections[:i], sec.fk) {
			continue
		}
		delta := int64(s.prefixCounts.setLen(sec.fk)) - s.prefixCounts.counts[sec.fk]
		if delta == 0 {
			continue
		}
		if delta < 0 {
			s.applyPrefixDelta(sec.fk, delta)
			continue
		}
		if !hasLimits {
			s.applyPrefixDelta(sec.fk, delta)
			continue
		}
		// The maximum was checked above on this same size, so this call cannot
		// refuse the message a second time. The answer is propagated rather
		// than discarded: a refusal here would mean two readings of one number
		// disagree, and enforcement wins over tidiness whenever they do.
		n, d := s.applyPrefixCheck(sec.fk, delta)
		if n != nil {
			return n, d
		}
		if d {
			return nil, true
		}
	}
	return nil, false
}

// applyPrefixSetSection applies one section to its family's set, journals
// every change it makes, and reports whether a family judged by its set
// crossed its maximum.
//
// Announcing a prefix the set already holds and withdrawing one it does not both
// journal nothing, which is what makes the count immune to a repeated
// announcement and to an unmatched withdrawal.
func (s *Session) applyPrefixSetSection(sec prefixSection, hasLimits bool) (maximum uint32, over bool, visited int) {
	if s.prefixSetVisit == nil {
		// A nil visitor would walk the section, count it, and change nothing, so
		// the family would report an empty set with no error anywhere.
		panic("BUG: applyPrefixSetSection: prefixSetVisit is unbound, so this Session did not come from NewSession")
	}
	pc := s.prefixCounts

	if !sec.announce {
		if pc.setLen(sec.fk) == 0 {
			return 0, false, countPrefixEntries(sec.fk, sec.bytes, sec.addPath, true)
		}
	}

	w := &s.prefixSetWalk
	w.shortSet = pc.shortSets[sec.fk]
	w.set = pc.sets[sec.fk]
	w.arena = pc.arenas[sec.fk]
	w.stale = pc.stale[sec.fk]
	w.fk = sec.fk
	w.announce = sec.announce
	w.addPath = sec.addPath
	w.keyFunc = nlrisplit.GetPrefixKey(familyFromKey(sec.fk))
	w.maximum = 0
	w.hasMax = false
	w.over = false

	if hasLimits && sec.announce && pc.enforcesSet(sec.fk) {
		w.maximum, _, w.hasMax = s.prefixConfigLookup(sec.fk)
	}

	visited = forEachPrefixEntry(sec.fk, sec.bytes, sec.addPath, !sec.announce, s.prefixSetVisit)
	if sec.announce {
		if n := w.size(); n > pc.peakSet[sec.fk] {
			if pc.peakSet == nil {
				pc.peakSet = make(map[uint32]int)
			}
			pc.peakSet[sec.fk] = n
		}
	}
	w.shortSet = nil
	w.set = nil
	w.arena = nil
	w.stale = nil

	return w.maximum, w.over, visited
}

// prefixSetReclaimMinPeak is the peak cardinality at or above which an emptied
// per-family prefix set is deleted so Go can collect its packed table and, for
// the long identities, its map buckets and arena.
const prefixSetReclaimMinPeak = 4096

// reclaimEmptyPrefixSets deletes per-family sets that grew to at least
// prefixSetReclaimMinPeak entries and have drained to zero, releasing the
// packed table of the packed identities and the Go map buckets and arena of
// the long ones on long-lived sessions. shortSetFor and longSetFor recreate
// them lazily on the next announcement.
func (s *Session) reclaimEmptyPrefixSets(sections []prefixSection) {
	pc := s.prefixCounts
	if pc.peakSet == nil {
		return
	}
	for _, sec := range sections {
		if pc.peakSet[sec.fk] < prefixSetReclaimMinPeak {
			continue
		}
		if pc.setLen(sec.fk) != 0 {
			continue
		}
		delete(pc.shortSets, sec.fk)
		delete(pc.sets, sec.fk)
		delete(pc.arenas, sec.fk)
		delete(pc.stale, sec.fk)
		delete(pc.peakSet, sec.fk)
	}
}

// settlePrefixSets runs once a message's set changes are final, rolled back
// or kept: it reclaims emptied sets, rebuilds a long-identity set whose arena
// holds more dead octets than live ones, and publishes each family's size as
// its routes-received for the peer snapshot.
func (s *Session) settlePrefixSets(sections []prefixSection) {
	s.reclaimEmptyPrefixSets(sections)
	pc := s.prefixCounts
	for i, sec := range sections {
		if containsPrefixSectionFamily(sections[:i], sec.fk) {
			continue
		}
		pc.compactFamily(sec.fk)
		s.sessionPrefixes.publishRoutes(sec.fk, pc.setLen(sec.fk))
	}
}

// compactFamily rebuilds fk's current and stale long-identity sets when their
// arenas are due (identityArena.compactDue). The count does not move.
func (pc *prefixCounts) compactFamily(fk uint32) {
	if arena := pc.arenas[fk]; arena != nil && arena.compactDue() {
		pc.sets[fk], pc.arenas[fk] = compactLongSet(pc.sets[fk])
	}
	if stale := pc.stale[fk]; stale != nil && stale.arena != nil && stale.arena.compactDue() {
		stale.long, stale.arena = compactLongSet(stale.long)
	}
}

// prefixSetWalk is the state one call to applyPrefixSetSection hands its
// visitor. It is a field of the Session rather than a closure because the
// visitor reaches the family's splitter through a func value, which makes Go
// treat it as escaping: a closure built for each NLRI section would then be one
// heap allocation for every section of every inbound UPDATE. Bound once in
// NewSession, it is none.
//
// One section is walked at a time, on the session read goroutine. Section state
// is overwritten for each walk; identity scratch is reused by that same goroutine.
type prefixSetWalk struct {
	session    *Session
	shortSet   *packedIdentitySet
	set        map[string]struct{}
	arena      *identityArena
	stale      *staleRouteSet
	fk         uint32
	maximum    uint32
	announce   bool
	hasMax     bool
	over       bool
	addPath    bool
	keyFunc    nlrisplit.PrefixKeyFunc
	scratch    [nlrisplit.PrefixKeyScratchSize]byte
	pathInline [4 + nlrisplit.PrefixKeyScratchSize]byte
	pathKey    []byte
}

// size returns the walked family's set size, current and stale together.
func (w *prefixSetWalk) size() int {
	return w.shortSet.len() + len(w.set) + w.stale.size()
}

// visit applies one NLRI to the family's set and journals the change it makes.
// It stops changing anything once the family has crossed its maximum, which is
// the bound that stops one over-limit message from growing the set by its own
// length before the set is thrown away.
func (w *prefixSetWalk) visit(entry []byte) bool {
	if w.over {
		return true
	}
	// RFC 8277 Sections 2.4 and 2.5: labels and Compatibility do not name routes.
	key, err := w.identity(entry, w.addPath, !w.announce)
	// refuse-by-default: guards Session.applyPrefixSetSection -- the registered key refuses a malformed NLRI RFC 7606 already ruled on, so it enters no set and the walk goes on
	if err != nil {
		return true
	}
	if len(key) <= maxShortPrefixKeyLen {
		w.visitShort(packShortPrefixKey(key))
		return true
	}
	w.visitLong(key, entry)
	return true
}

// visitShort applies one packed uint64 identity (wire length <= 7 octets) to
// the family's set with zero heap allocations.
func (w *prefixSetWalk) visitShort(sk uint64) {
	journal := &w.session.prefixSetJournal
	if !w.announce {
		if w.shortSet.remove(sk) {
			*journal = append(*journal, prefixSetChange{fk: w.fk, isShort: true, shortKey: sk})
			return
		}
		if w.stale == nil {
			return
		}
		if w.stale.short.remove(sk) {
			*journal = append(*journal, prefixSetChange{fk: w.fk, isShort: true, stale: true, shortKey: sk})
		}
		return
	}
	if w.shortSet == nil {
		w.shortSet = w.session.prefixCounts.shortSetFor(w.fk)
	}
	if !w.shortSet.insert(sk) {
		return
	}
	change := prefixSetChange{fk: w.fk, isShort: true, added: true, shortKey: sk}
	if w.stale != nil {
		// RFC 7313 Section 4: a re-sent route replaces its stale one.
		if w.stale.short.remove(sk) {
			change.stale = true
		}
	}
	*journal = append(*journal, change)
	w.over = w.hasMax && int64(w.size()) > int64(w.maximum)
}

// visitLong applies one long wire identity (> 7 octets) to the family's set,
// storing its bytes in the family's arena rather than in a string of its own.
func (w *prefixSetWalk) visitLong(key, entry []byte) {
	journal := &w.session.prefixSetJournal
	if !w.announce {
		if _, held := w.set[string(key)]; held {
			delete(w.set, string(key))
			w.arena.release(len(key))
			*journal = append(*journal, prefixSetChange{fk: w.fk, addPath: w.addPath, entry: entry})
			return
		}
		if w.stale == nil {
			return
		}
		if _, held := w.stale.long[string(key)]; held {
			delete(w.stale.long, string(key))
			w.stale.arena.release(len(key))
			*journal = append(*journal, prefixSetChange{fk: w.fk, addPath: w.addPath, stale: true, entry: entry})
		}
		return
	}
	if _, held := w.set[string(key)]; held {
		return
	}
	if w.set == nil {
		w.set, w.arena = w.session.prefixCounts.longSetFor(w.fk)
	}
	w.set[w.arena.store(key)] = struct{}{}
	change := prefixSetChange{fk: w.fk, addPath: w.addPath, added: true, entry: entry}
	if w.stale != nil {
		// RFC 7313 Section 4: a re-sent route replaces its stale one.
		if _, held := w.stale.long[string(key)]; held {
			delete(w.stale.long, string(key))
			w.stale.arena.release(len(key))
			change.stale = true
		}
	}
	*journal = append(*journal, change)
	w.over = w.hasMax && int64(w.size()) > int64(w.maximum)
}

// identity returns a borrowed registered key, retaining the negotiated Path ID.
// entry is one registered splitter's output, whose ADD-PATH width is checked
// here before any slice assumes it. Callers MUST copy a key they retain; the
// next call reuses scratch and pathKey. A pathKey holds at most one NLRI key
// plus its four-octet Path ID; its backing storage is reused.
//
// RFC 8277 Section 2.4: "Upon reception, the value of the Compatibility field
// MUST be ignored." Also: "If the procedures of [RFC7911] are being used, the
// respective values of the "path identifier" fields must match as well."
// Wire layout: [Path ID:4, if negotiated][native NLRI framing and value].
// The registered operation removes non-key fields from the native NLRI;
// the four Path ID octets precede the resulting key, including Path ID zero.
func (w *prefixSetWalk) identity(entry []byte, addPath, withdraw bool) ([]byte, error) {
	raw := entry
	if addPath {
		// RFC 7911 Section 3: "the NLRI encoding MUST be extended by prepending
		// the Path Identifier field, which is of four octets."
		if len(raw) < 4 {
			return nil, nlri.ErrPathIDTruncated
		}
		raw = raw[4:]
	}
	key, err := w.keyFunc(raw, w.scratch[:], withdraw)
	if err != nil {
		return nil, err
	}
	if !addPath {
		return key, nil
	}
	if len(key) == len(raw) && len(raw) > 0 && &key[0] == &raw[0] {
		return entry, nil // Opaque identity already includes the Path ID without copying.
	}
	if w.pathKey == nil {
		w.pathKey = w.pathInline[:0]
	}
	w.pathKey = slices.Grow(w.pathKey[:0], 4+len(key))
	w.pathKey = append(w.pathKey, entry[:4]...)
	w.pathKey = append(w.pathKey, key...)
	return w.pathKey, nil
}

// rollbackPrefixSets undoes every change this message made to a family's set,
// newest first. The order matters: a message that withdraws a prefix and
// announces it again journals a delete and then an insert over the same
// identity, and only replaying backwards puts that prefix back. A change that
// touched the stale set of an enhanced route refresh is put back into the
// stale set, so a refused UPDATE leaves both sets as they were.
func (s *Session) rollbackPrefixSets() {
	pc := s.prefixCounts
	for _, c := range slices.Backward(s.prefixSetJournal) {
		if c.isShort {
			pc.rollbackShort(c)
			continue
		}
		// Rebuild from the unchanged journal input, never the reused key scratch.
		// RFC 8277 Section 2.4 requires withdrawal context for Compatibility.
		s.prefixSetWalk.keyFunc = nlrisplit.GetPrefixKey(familyFromKey(c.fk))
		key, err := s.prefixSetWalk.identity(c.entry, c.addPath, !c.added)
		if err != nil {
			// Only successfully keyed entries are journaled, and neither the
			// message nor the registry changes during checkPrefixLimits.
			panic("BUG: rollbackPrefixSets: journaled route identity changed")
		}
		pc.rollbackLong(c, key)
	}
}

// rollbackShort undoes one journaled change to a packed identity.
func (pc *prefixCounts) rollbackShort(c prefixSetChange) {
	if c.added {
		pc.shortSets[c.fk].remove(c.shortKey)
		if c.stale {
			pc.stale[c.fk].insertShort(c.shortKey)
		}
		return
	}
	if c.stale {
		pc.stale[c.fk].insertShort(c.shortKey)
		return
	}
	pc.shortSetFor(c.fk).insert(c.shortKey)
}

// rollbackLong undoes one journaled change to a long identity.
func (pc *prefixCounts) rollbackLong(c prefixSetChange, key []byte) {
	if c.added {
		delete(pc.sets[c.fk], string(key))
		pc.arenas[c.fk].release(len(key))
		if c.stale {
			pc.stale[c.fk].insertLong(key)
		}
		return
	}
	if c.stale {
		pc.stale[c.fk].insertLong(key)
		return
	}
	set, arena := pc.longSetFor(c.fk)
	set[arena.store(key)] = struct{}{}
}

// settleWithdrawOnlyBody applies one withdraw-only UPDATE body that is
// delivered on its own, before the primary body of its UPDATE is checked: a
// further MP family's body of an RFC 7606 treat-as-withdraw
// (message.SynthesizeWithdrawFamilies, bodies[1:]) or the withdrawal of a
// malformed typed NLRI (rfc7606Validation.typedWithdrawBodies). Its identities
// leave their family's set, and its withdrawals lower the offered tally and
// count in the session's withdrawn total, as a primary body's withdrawals do,
// so the set never keeps a route the RIB withdrew.
//
// It is settled on its own and never rolled back: it is delivered before the
// primary body is checked, so its withdrawals are final whatever happens to the
// primary body, as the receive ceiling already treats the same bodies
// (receiveCeilingWithdrawals).
func (s *Session) settleWithdrawOnlyBody(wu *wireu.WireUpdate) {
	notif, drop := s.checkPrefixLimits(wu)
	// A withdrawal never refuses: collectPrefixSections marks a section
	// announced only for an NLRI or MP_REACH_NLRI field, which a withdraw-only
	// body Ze built does not carry, and checkPrefixLimits judges a maximum only
	// on an announced section.
	if notif != nil {
		panic("BUG: settleWithdrawOnlyBody: the prefix limits refused a withdraw-only body with a NOTIFICATION")
	}
	if drop {
		panic("BUG: settleWithdrawOnlyBody: the prefix limits dropped a withdraw-only body")
	}
}

// applyReceivedRefreshMarker mirrors a received RFC 7313 BoRR or EoRR in the
// family's route set, before the message is delivered, so the set and bgp-rib
// see each marker at the same place among the peer's UPDATEs. body is the one
// body every reader of the message reads (normalizeReceivedRouteRefresh): a
// ROUTE-REFRESH from a peer that did not send the Enhanced Route Refresh
// capability carries subtype 0 there and moves nothing, so this tests no
// capability of its own.
//
// A plain route refresh moves nothing: the routes the peer sends again are
// re-announcements, which a set does not count twice.
func (s *Session) applyReceivedRefreshMarker(body []byte) {
	if s.prefixCounts == nil {
		return
	}
	if len(body) != routeRefreshBodyLen {
		return
	}
	fk := familyKey(family.Family{
		AFI:  family.AFI(binary.BigEndian.Uint16(body[0:2])),
		SAFI: family.SAFI(body[3]),
	})
	switch message.RouteRefreshSubtype(body[routeRefreshSubtypeOffset]) {
	case message.RouteRefreshNormal:
		return
	case message.RouteRefreshBoRR:
		// RFC 7313 Section 4
		s.prefixCounts.markStale(fk)
	case message.RouteRefreshEoRR:
		// RFC 7313 Section 4
		s.prefixCounts.purgeStale(fk)
		s.settleInstalledCount(fk)
	default:
		// The subtype is the peer's, an open set. screenRouteRefresh has already
		// ignored any other value (RFC 7313 Section 5) before this runs.
		return
	}
	s.sessionPrefixes.publishRoutes(fk, s.prefixCounts.setLen(fk))
}

// markStale marks every route fk holds stale, mirroring bgp-rib's
// handleBoRRForPeer.
//
// RFC 7313 Section 4: "When a BGP speaker receives a BoRR message from a peer,
// it MUST mark all the routes with the given Address Family Identifier and
// Subsequent Address Family Identifier, <AFI, SAFI> [RFC2918], from that peer
// as stale."
//
// With no stale route held, the current set becomes the stale set by moving
// the two set headers and the arena, with no copy, and a new current set
// starts empty. A further BoRR before the EoRR, which bgp-rib answers by
// marking every route of the family stale again, moves the current set's
// identities into the stale set. The size does not move either way.
func (pc *prefixCounts) markStale(fk uint32) {
	stale := pc.stale[fk]
	if stale.size() == 0 {
		if pc.stale == nil {
			pc.stale = make(map[uint32]*staleRouteSet)
		}
		pc.stale[fk] = &staleRouteSet{short: pc.shortSets[fk], long: pc.sets[fk], arena: pc.arenas[fk]}
		delete(pc.shortSets, fk)
		delete(pc.sets, fk)
		delete(pc.arenas, fk)
		return
	}
	pc.shortSets[fk].each(stale.insertShort)
	for key := range pc.sets[fk] {
		stale.insertLong(unsafe.Slice(unsafe.StringData(key), len(key))) //nolint:gosec // audited: read-only view of an arena the stale set keeps alive
	}
	delete(pc.shortSets, fk)
	delete(pc.sets, fk)
	delete(pc.arenas, fk)
}

// purgeStale removes every route of fk still marked stale, mirroring bgp-rib's
// handleEoRRForPeer: the stale set is dropped whole, its maps and arena with
// it. An EoRR with no BoRR before it finds no stale set and moves nothing, as
// bgp-rib ignores it (RFC 7313 Section 4: "A BGP speaker MAY ignore any EoRR
// message received without a prior receipt of an associated BoRR message.").
// No timer drops the stale set, because bgp-rib keeps none: the Section 4 MAY
// bound on stale retention is not implemented.
//
// RFC 7313 Section 4: "When a BGP speaker receives an EoRR message from a peer,
// it MUST immediately remove any routes from the peer that are still marked as
// stale for that <AFI, SAFI>."
func (pc *prefixCounts) purgeStale(fk uint32) {
	delete(pc.stale, fk)
}

// settleInstalledCount re-derives an installed family's count from its set
// after the set moved outside an UPDATE (an EoRR purge), through the helper the
// UPDATE path uses, so the gauge and the warning clear follow. A purge only
// lowers the set, so it refuses nothing.
func (s *Session) settleInstalledCount(fk uint32) {
	if !s.prefixCounts.installed[fk] {
		return
	}
	delta := int64(s.prefixCounts.setLen(fk)) - s.prefixCounts.counts[fk]
	if delta == 0 {
		return
	}
	s.applyPrefixDelta(fk, delta)
}
