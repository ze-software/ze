// Design: docs/architecture/plugin/rib-storage-design.md -- Adj-RIB-In received-route store
// Design: docs/architecture/pool-architecture.md -- the tables that hold attributes and next hops
// RFC: standards/rfc/short/rfc4271.md -- Section 3.2, Adj-RIBs-In
// RFC: standards/rfc/short/rfc8212.md -- Section 3, the policy epoch an abort puts back
// Detail: compact_attributes.go -- what is kept of an UPDATE's attributes
// Detail: compact_records.go -- one record per route
// Detail: compact_updates.go -- one record per UPDATE
// Detail: compact_restamp.go -- recognizing a route later, and its policy epoch
// Detail: compact_replay.go -- bytes that outlive the store's lock
// Detail: compact_shared.go -- the attribute blocks and next hops that routes share

package adj_rib_in

import (
	"bytes"
	"fmt"

	"github.com/ze-software/ze/internal/component/bgp/attrtable"
	"github.com/ze-software/ze/internal/core/family"
)

// receivedStore holds the routes received from every peer of one network
// instance. It owns the sequence every stored route gets, so a route stored or
// moved later always sorts after the ones before it, across peers.
//
// NOT safe for concurrent use on its own: AdjRIBInManager.mu guards it. A
// method that changes the store needs the write lock. lookup, walkAfter and
// every reader of a storedRoute need the read lock, and MAY run beside each
// other. shared belongs to all the stores of one plugin process and locks itself.
type receivedStore struct {
	shared   *sharedOctets
	tables   map[receivedPeer]*receivedTable
	sequence uint64 // the last one given out; the first route gets 1
	// place is where the relay puts a stored route's NEXT_HOP back.
	place nextHopPlace
	// attributeScratch is where receive separates the base attributes.
	attributeScratch []byte
	// The two limits are what a reference can name. Tests lower them.
	recordChunksMax int
	updateChunksMax int
}

// newReceivedStore returns an empty store over shared. place MUST be the rule
// the relay writer itself follows. Neither may be nil. Before the caller lets go
// of a store it MUST drop each peer, or what they held stays in shared.
func newReceivedStore(shared *sharedOctets, place nextHopPlace) *receivedStore {
	return &receivedStore{
		shared:          shared,
		place:           place,
		tables:          make(map[receivedPeer]*receivedTable),
		recordChunksMax: recordChunksMax,
		updateChunksMax: updateChunksMax,
	}
}

// table returns the table of peer, nil when it has none. lookup, walkAfter,
// length, importFiltered and holdsConnection answer on a nil table as on an empty
// one.
func (s *receivedStore) table(peer receivedPeer) *receivedTable { return s.tables[peer] }

// open returns the table of peer, creating it.
func (s *receivedStore) open(peer receivedPeer) *receivedTable {
	table := s.tables[peer]
	if table == nil {
		table = &receivedTable{store: s}
		s.tables[peer] = table
	}
	return table
}

// drop forgets every route of peer. It reads one record per UPDATE still
// referenced, to give back the two references it held, and no route record. The
// caller MUST forget every receivedRef and storedRoute of the peer.
func (s *receivedStore) drop(peer receivedPeer) {
	table := s.tables[peer]
	if table == nil {
		return
	}
	// The routes leave the store before their references are given back.
	chunks := table.updates.chunks
	*table = receivedTable{store: s}
	delete(s.tables, peer)
	for _, chunk := range chunks {
		if chunk == nil {
			continue
		}
		for i := range chunk.records {
			if chunk.records[i].references == 0 {
				continue
			}
			releaseOctets(s.shared.attributes, chunk.records[i].attributes)
			releaseOctets(s.shared.nextHops, chunk.nextHops[chunk.records[i].nextHop].ref)
		}
	}
}

// receivedTable holds the routes received from one peer. It has the same
// locking contract as its store.
type receivedTable struct {
	store    *receivedStore
	index    attrtable.Index[recordRef] // finds a route by its key
	logs     [recordClasses]recordLog
	updates  updateLog
	filtered int
	// named says that a route was installed here once. The status answer names
	// such a peer also while it holds no route, and does not name one whose routes
	// all wait for validation. AdjRIBInManager.installLocked sets it.
	named bool
	// moved counts the route records merging rewrote: with what the index rehashed,
	// operations cost beyond the routes they named.
	moved uint64
}

// receivedUpdate is what one received UPDATE says about the routes of one
// family. attributes is the attribute section as received; nextHop is the whole
// next-hop field as the peer framed it. The store copies both.
type receivedUpdate struct {
	attributes     []byte
	nextHop        []byte
	messageID      uint64
	policyEpoch    uint64
	owner          uint64
	receipt        uint64
	connectionID   uint64
	hasPathID      bool // the session negotiated ADD-PATH for this family
	importFiltered bool
	filterStep     string
}

// receive stores what the routes of one UPDATE and one family share, and
// returns a reference the caller holds. The caller MUST release it once it has
// put the routes, or keep it for a route that waits for validation. A reference
// no route took keeps nothing once released.
//
// An error refuses every route the UPDATE announces, and stored nothing. It is
// attrtable.ErrFull or errReceivedStoreFull when there is no room, and
// attrtable.ErrTooLong for a value no attribute can have. The routes the UPDATE
// replaces are then still in the table. The caller MUST remove them, because
// the peer has withdrawn them (RFC 4271 Section 9: the new route replaces the
// older one, "thus implicitly withdrawing the older route from service").
func (t *receivedTable) receive(update *receivedUpdate) (receivedRef, error) {
	store := t.store
	if len(store.attributeScratch) < len(update.attributes) {
		store.attributeScratch = make([]byte, max(len(update.attributes), 4096))
	}
	n, leftOut := splitBaseAttributes(store.attributeScratch, update.attributes, store.place)
	attributes, err := storeOctets(store.shared.attributes, store.attributeScratch[:n])
	if err != nil {
		return 0, fmt.Errorf("adj-rib-in: store received path attributes: %w", err)
	}
	nextHop, err := storeOctets(store.shared.nextHops, update.nextHop)
	if err != nil {
		releaseOctets(store.shared.attributes, attributes)
		return 0, fmt.Errorf("adj-rib-in: store received next hop: %w", err)
	}
	var flags uint8
	if update.hasPathID {
		flags |= updateHasPathID
	}
	if update.importFiltered {
		flags |= updateImportFiltered
	}
	if leftOut != nil && bytes.Equal(leftOut, update.nextHop) {
		flags |= updateNextHopLeftOut
	}
	ref, err := t.updates.add(attributes, nextHop, update.messageID, flags, updateOrigin{
		owner:        update.owner,
		connectionID: update.connectionID,
		receipt:      update.receipt,
		policyEpoch:  update.policyEpoch,
		filterStep:   update.filterStep,
	}, store.updateChunksMax)
	if err != nil {
		releaseOctets(store.shared.attributes, attributes)
		releaseOctets(store.shared.nextHops, nextHop)
		return 0, err
	}
	return ref, nil
}

// hold adds a reference to ref, which the caller MUST release.
func (t *receivedTable) hold(ref receivedRef) { t.updates.hold(ref) }

// release gives back one reference the caller holds.
func (t *receivedTable) release(ref receivedRef) {
	attributes, nextHop, last := t.updates.release(ref)
	if !last {
		return
	}
	releaseOctets(t.store.shared.attributes, attributes)
	releaseOctets(t.store.shared.nextHops, nextHop)
}

// holdsConnection reports whether the table holds an UPDATE of connection: one
// that a stored route, a route waiting for validation or the caller refers to. It
// reads one count and no route, however many routes the table holds.
func (t *receivedTable) holdsConnection(connection uint64) bool {
	if t == nil {
		return false
	}
	return t.updates.connections[connection] != 0
}

// routeVerdict is what validation and graceful restart decided about a route.
// The zero value is a route just received.
type routeVerdict struct {
	validationState uint8
	ineligible      bool
	retained        bool
}

func (v routeVerdict) flags() uint32 {
	flags := uint32(v.validationState) << recordStateShift
	if v.ineligible {
		flags |= recordIneligible
	}
	if v.retained {
		flags |= recordRetained
	}
	return flags
}

// put stores a route of the UPDATE ref names under a new sequence, replacing
// the one key had. nlri is the route's own NLRI, without its Path Identifier.
// The route takes its own reference to ref. An error refuses this route alone,
// and nothing changed: the route key had before is still stored, and the caller
// MUST remove it as receive says. errReceivedStoreFull is the one a full table
// gives.
func (t *receivedTable) put(key compactRouteKey, nlri []byte, ref receivedRef, verdict routeVerdict) error {
	if verdict.validationState > recordStateMax {
		return errRouteValidated
	}
	identity := identityOf(&key)
	var image recordImage
	if err := image.encode(&key, identity, nlri); err != nil {
		return err
	}
	owned := 0
	if image.class == recordOpaque {
		owned = len(nlri) + image.headOctets
	}
	chunk, id, err := t.openChunk(image.class, owned)
	if err != nil {
		return err
	}
	t.updates.hold(ref)
	if t.isFiltered(ref) {
		t.filtered++
	}
	slot := chunk.pushImage(&image, recordHeader{
		update:   uint32(ref) | verdict.flags(),
		sequence: uint32(t.store.sequence - chunk.base), //nolint:gosec // openChunk checked the distance
		afi:      key.Fam.AFI,
		safi:     key.Fam.SAFI,
	}, nlri, identity)
	stored := newRecordRef(image.class, id, slot)
	hash := hashRouteKey(&key, identity)
	// Looked up after openChunk, which can move records.
	old, replaced := t.find(hash, &key, identity)
	if replaced {
		t.index.Replace(hash, old, stored)
		t.forget(old)
	} else {
		t.index.Insert(hash, stored, t.hashOf)
	}
	return nil
}

// resequence moves the route of key to a new sequence, past every replay cursor
// already given out, and changes nothing else of it. It reports whether the
// route is stored.
func (t *receivedTable) resequence(key compactRouteKey) (bool, error) {
	identity := identityOf(&key)
	hash := hashRouteKey(&key, identity)
	old, stored := t.find(hash, &key, identity)
	if !stored {
		return false, nil
	}
	class, _, _ := old.split()
	from, slot := t.record(old)
	chunk, id, err := t.openChunk(class, opaqueOctets(class, from.body(class, slot)))
	if err != nil {
		return true, err
	}
	// openChunk can have moved the record.
	old, _ = t.find(hash, &key, identity)
	from, slot = t.record(old)
	header := from.headers[slot]
	header.sequence = uint32(t.store.sequence - chunk.base) //nolint:gosec // openChunk checked the distance
	moved := newRecordRef(class, id, chunk.pushCopy(class, header, from, slot))
	t.index.Replace(hash, old, moved)
	t.kill(old)
	return true, nil
}

// remove forgets the route of key and reports whether it was stored.
func (t *receivedTable) remove(key compactRouteKey) bool {
	identity := identityOf(&key)
	hash := hashRouteKey(&key, identity)
	ref, stored := t.find(hash, &key, identity)
	if !stored {
		return false
	}
	t.index.Remove(hash, ref, t.hashOf)
	t.forget(ref)
	return true
}

// length returns how many routes the table holds.
func (t *receivedTable) length() int {
	if t == nil {
		return 0
	}
	return t.index.Len()
}

// importFiltered returns how many of them import policy denied.
func (t *receivedTable) importFiltered() int {
	if t == nil {
		return 0
	}
	return t.filtered
}

// lookup returns the route of key.
func (t *receivedTable) lookup(key compactRouteKey) (storedRoute, bool) {
	if t == nil {
		return storedRoute{}, false
	}
	identity := identityOf(&key)
	ref, stored := t.find(hashRouteKey(&key, identity), &key, identity)
	if !stored {
		return storedRoute{}, false
	}
	class, _, _ := ref.split()
	chunk, slot := t.record(ref)
	return storedRoute{table: t, chunk: chunk, slot: slot, class: class}, true
}

// walkAfter calls visit for every route above sequence, in ascending sequence,
// until visit returns false. Zero walks them all. visit MAY set the verdict of
// the route it is given and MUST NOT store, move or remove any route.
//
// A walk ordered by message ID reads the same routes: message IDs do not rise
// with the sequence, so its caller has to see every route and keep the lowest.
func (t *receivedTable) walkAfter(sequence uint64, visit func(storedRoute) bool) {
	if t == nil {
		return
	}
	var readers [recordClasses]recordReader
	active := 0
	for class := range t.logs {
		log := &t.logs[class]
		if len(log.order) == 0 {
			continue
		}
		position, slot := log.chunkAfter(sequence)
		reader := recordReader{log: log, class: recordClass(class), position: position, slot: slot} //nolint:gosec // below recordClasses
		if reader.settle() {
			readers[active] = reader
			active++
		}
	}
	for active > 0 {
		lowest := 0
		for i := 1; i < active; i++ {
			if readers[i].sequence < readers[lowest].sequence {
				lowest = i
			}
		}
		reader := &readers[lowest]
		if !visit(storedRoute{table: t, chunk: reader.chunk, slot: reader.slot, class: reader.class}) {
			return
		}
		reader.slot++
		if !reader.settle() {
			active--
			readers[lowest] = readers[active]
		}
	}
}

// recordReader reads the live records of one class in ascending sequence.
type recordReader struct {
	log      *recordLog
	chunk    *recordChunk
	class    recordClass
	position int
	slot     int
	sequence uint64
}

// settle moves to the first live record at or after the current slot, and
// reports false when there is none.
func (r *recordReader) settle() bool {
	for ; r.position < len(r.log.order); r.position, r.slot = r.position+1, 0 {
		r.chunk = r.log.chunks[r.log.order[r.position]]
		for ; r.slot < len(r.chunk.headers); r.slot++ {
			if r.chunk.headers[r.slot].dead() {
				continue
			}
			r.sequence = r.chunk.sequence(r.slot)
			return true
		}
	}
	return false
}

// updateFacts is what an UPDATE says about its routes, without the bytes.
type updateFacts struct {
	messageID      uint64
	policyEpoch    uint64
	owner          uint64
	receipt        uint64
	connectionID   uint64
	filterStep     string
	hasPathID      bool
	importFiltered bool
	nextHopLeftOut bool // updateNextHopLeftOut
}

// updateFacts returns the facts of an UPDATE the caller holds.
func (t *receivedTable) updateFacts(ref receivedRef) updateFacts {
	chunk, record := t.updates.at(ref)
	origin := &chunk.origins[record.origin]
	return updateFacts{
		messageID:      chunk.messageID(record),
		policyEpoch:    origin.policyEpoch,
		owner:          origin.owner,
		receipt:        origin.receipt,
		connectionID:   origin.connectionID,
		filterStep:     origin.filterStep,
		hasPathID:      record.flags&updateHasPathID != 0,
		importFiltered: record.flags&updateImportFiltered != 0,
		nextHopLeftOut: record.flags&updateNextHopLeftOut != 0,
	}
}

// updateOctets returns the base attributes and the next hop of an UPDATE the
// caller holds, borrowed as storedRoute.octets is.
func (t *receivedTable) updateOctets(ref receivedRef) (attributes, nextHop []byte, err error) {
	attributesHeld, nextHopHeld := t.updateShared(ref)
	attributes, err = readOctets(t.store.shared.attributes, attributesHeld)
	if err != nil {
		return nil, nil, err
	}
	nextHop, err = readOctets(t.store.shared.nextHops, nextHopHeld)
	if err != nil {
		return nil, nil, err
	}
	return attributes, nextHop, nil
}

// updateShared returns the two references that an UPDATE the caller holds has.
// They are still the UPDATE's: the caller gives neither back.
func (t *receivedTable) updateShared(ref receivedRef) (attributesRef, nextHopRef) {
	chunk, record := t.updates.at(ref)
	return record.attributes, chunk.nextHops[record.nextHop].ref
}

func (t *receivedTable) isFiltered(ref receivedRef) bool {
	_, record := t.updates.at(ref)
	return record.flags&updateImportFiltered != 0
}

// routeFacts is what a stored route says without its bytes.
type routeFacts struct {
	updateFacts
	routeVerdict
	family   family.Family
	pathID   uint32
	sequence uint64
}

// storedRoute reads one stored route in place. It is valid until the store next
// stores, moves or removes a route, and the caller MUST hold the store's lock
// for as long as it uses it or anything it returned as borrowed. Borrowed octets
// that outlive the lock can become those of another route, with no error: a
// caller that keeps them copies them first (replayOctets).
type storedRoute struct {
	table *receivedTable
	chunk *recordChunk
	slot  int
	class recordClass
}

func (r storedRoute) header() *recordHeader { return &r.chunk.headers[r.slot] }

// key returns the key the route is stored under. For a route keyed by its
// family's identity it can allocate, so a walk asks it only where it is used.
func (r storedRoute) key() compactRouteKey { return r.chunk.key(r.class, r.slot) }

// facts returns everything but the key and the bytes.
func (r storedRoute) facts() routeFacts {
	header := r.header()
	return routeFacts{
		updateFacts:     r.table.updateFacts(header.receivedRef()),
		validationState: uint8(header.update >> recordStateShift & uint32(recordStateMax)), //nolint:gosec // three bits
		ineligible:      header.update&recordIneligible != 0,
		retained:        header.update&recordRetained != 0,
		family:          header.family(),
		pathID:          pathIDOf(r.class, r.chunk.body(r.class, r.slot)),
		sequence:        r.chunk.sequence(r.slot),
	}
}

// octets returns the base attributes of the route and its whole next-hop field
// as received, both borrowed. The base attributes never hold MP_REACH_NLRI or
// MP_UNREACH_NLRI, hold NEXT_HOP only where the relay could not put it back
// unchanged (splitBaseAttributes), and are empty when nothing else came.
func (r storedRoute) octets() (attributes, nextHop []byte, err error) {
	return r.table.updateOctets(r.header().receivedRef())
}

// attributesID identifies the base attributes: two stored routes have one ID
// exactly when their attributes are equal, so a walk MAY keep a verdict by it.
// Every route without base attributes has the same one. An ID means nothing once
// the lock is released, because a removed route's can be given out again.
func (r storedRoute) attributesID() attributesRef {
	id, _ := r.table.updateShared(r.header().receivedRef())
	return id
}

// appendNLRI appends the route's own NLRI as received, without its Path
// Identifier.
func (r storedRoute) appendNLRI(dst []byte) []byte {
	return r.chunk.appendNLRI(dst, r.class, r.slot)
}

// setVerdict changes what validation and graceful restart decided about the
// route. It needs the write lock.
func (r storedRoute) setVerdict(verdict routeVerdict) error {
	if verdict.validationState > recordStateMax {
		return errRouteValidated
	}
	header := r.header()
	header.update = header.update&^recordVerdictMask | verdict.flags()
	return nil
}

// identityOf returns the value of key.NLRI, empty when the key has none.
func identityOf(key *compactRouteKey) string {
	if !key.keyedByNLRI() {
		return ""
	}
	return key.NLRI.Value()
}

// newRecordRef packs a record's place.
func newRecordRef(class recordClass, id uint32, slot int) recordRef {
	return recordRef(uint32(class)<<(recordChunkBits+recordSlotBits) | id<<recordSlotBits | uint32(slot)) //nolint:gosec // slot is below recordChunkSlots
}

// split is the inverse of newRecordRef.
func (r recordRef) split() (class recordClass, id uint32, slot int) {
	return recordClass(r >> (recordChunkBits + recordSlotBits)),
		uint32(r) >> recordSlotBits & (recordChunksMax - 1),
		int(r & (recordChunkSlots - 1))
}

// record returns the chunk and slot ref names.
func (t *receivedTable) record(ref recordRef) (*recordChunk, int) {
	class, id, slot := ref.split()
	return t.logs[class].chunks[id], slot
}

// hashOf returns the hash of the key of a stored record.
func (t *receivedTable) hashOf(ref recordRef) uint64 {
	class, _, _ := ref.split()
	chunk, slot := t.record(ref)
	return chunk.hash(class, slot)
}

// find returns the record of key, whose hash and identity the caller computed.
func (t *receivedTable) find(hash uint64, key *compactRouteKey, identity string) (recordRef, bool) {
	return t.index.Find(hash, func(ref recordRef) bool {
		class, _, _ := ref.split()
		chunk, slot := t.record(ref)
		return chunk.holds(class, slot, key, identity)
	})
}

// openChunk takes the next sequence and returns the chunk of class that takes a
// record with it. It can merge closed chunks, which moves records, so a
// recordRef read before it is stale. It changes nothing when it returns an
// error.
func (t *receivedTable) openChunk(class recordClass, owned int) (*recordChunk, uint32, error) {
	log := &t.logs[class]
	sequence := t.store.sequence + 1
	id, closed, err := log.open(sequence, owned, t.store.recordChunksMax)
	if err != nil {
		return nil, 0, err
	}
	t.store.sequence = sequence
	if closed {
		t.compact(class, len(log.order)-2)
	}
	return log.chunks[id], id, nil
}

// forget drops a record that the index no longer names, with its reference.
func (t *receivedTable) forget(ref recordRef) {
	chunk, slot := t.record(ref)
	update := chunk.headers[slot].receivedRef()
	if t.isFiltered(update) {
		t.filtered--
	}
	t.kill(ref)
	t.release(update)
}

// kill marks a record dead and gives back what its chunk no longer needs.
func (t *receivedTable) kill(ref recordRef) {
	class, id, _ := ref.split()
	chunk, slot := t.record(ref)
	chunk.headers[slot].update |= recordDead
	chunk.live--
	chunk.opaqueLive -= opaqueOctets(class, chunk.body(class, slot))
	log := &t.logs[class]
	position := log.position(id)
	if chunk.live == 0 {
		log.drop(position)
		return
	}
	if position == len(log.order)-1 {
		return
	}
	t.compact(class, position)
}

// compact merges the closed chunk at position with a closed neighbor when the
// live records of both fit one chunk, and otherwise rewrites it alone when it
// holds too many dead octets. Either moves at most recordChunkSlots records. A
// merge leaves one chunk fewer, and a new chunk takes recordChunkSlots routes
// or recordOpaqueOctets octets to fill, so the moves stay in proportion to what
// was stored.
func (t *receivedTable) compact(class recordClass, position int) {
	log := &t.logs[class]
	chunk := log.chunks[log.order[position]]
	if position > 0 {
		if log.chunks[log.order[position-1]].mergeable(chunk) {
			t.merge(class, position-1, position)
			return
		}
	}
	if position+1 < len(log.order)-1 {
		if chunk.mergeable(log.chunks[log.order[position+1]]) {
			t.merge(class, position, position+1)
			return
		}
	}
	if chunk.wasteful() {
		t.merge(class, position, position)
	}
}

// merge rewrites the live records of the closed chunks from first to last,
// which are the same chunk or neighbors, into one that takes the place of the
// first. Under that chunk's id a record only ever moves to a lower slot, and
// every record before it has moved already, so a reference in the index never
// names two records.
func (t *receivedTable) merge(class recordClass, first, last int) {
	log := &t.logs[class]
	into := log.order[first]
	merged := &recordChunk{base: log.chunks[into].base}
	for position := first; position <= last; position++ {
		id := log.order[position]
		merged.copyLive(class, log.chunks[id], func(was, now int) {
			t.index.Replace(merged.hash(class, now), newRecordRef(class, id, was), newRecordRef(class, into, now))
			t.moved++
		})
	}
	log.chunks[into] = merged
	if last != first {
		log.drop(last)
	}
}
