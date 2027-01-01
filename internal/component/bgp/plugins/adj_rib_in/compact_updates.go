// Design: docs/architecture/plugin/rib-storage-design.md -- what the routes of one UPDATE share
// Overview: compact_store.go -- receivedTable, which owns one updateLog
// Related: compact_records.go -- the route records that reference these

package adj_rib_in

import (
	"errors"
	"math"
)

const (
	// updateChunkSlots is how many UPDATE records one chunk holds. A chunk keeps
	// its own origins and next hops, and holds no more of either than it holds
	// records, so an octet indexes both and can never run out.
	updateChunkSlots = 256
	// updateChunksMax is how many chunks a receivedRef can name.
	updateChunksMax = 1<<(receivedRefBits-8) - 1
	// updateChunkReuse is the free slot count at which a full chunk takes new
	// records again.
	updateChunkReuse = updateChunkSlots / 4
	// updateMessageSlack is the room a chunk leaves below its first message ID,
	// so a slightly older UPDATE does not need a chunk of its own.
	updateMessageSlack = 1 << 31
)

// receivedRefBits is the width of a receivedRef. A route record packs its flags
// above it.
const receivedRefBits = 26

// receivedRef names one UPDATE record of one receivedTable. Zero names none.
type receivedRef uint32

// errReceivedStoreFull refuses a route when a peer's table has no reference
// left to name it. Nothing was stored.
var errReceivedStoreFull = errors.New("adj-rib-in: the peer holds more routes than the received-route store can name")

const (
	updateImportFiltered uint8 = 1 << iota
	updateHasPathID
	updateUnversioned // The message ID is zero, and message is unused.
	// The source sent a NEXT_HOP with the routes' own next hop, and the stored
	// attributes lack it. An UPDATE whose routes came in MP_REACH_NLRI has it unset.
	updateNextHopLeftOut
)

// updateOrigin is what identifies where an UPDATE came from and which import
// policy judged it. Consecutive UPDATEs of one session share it.
type updateOrigin struct {
	owner        uint64
	connectionID uint64
	receipt      uint64
	policyEpoch  uint64
	filterStep   string
}

// updateRecord is what the routes of one UPDATE and one family share, 16 octets.
// references is zero in a free slot, whose message is the next free one.
type updateRecord struct {
	attributes attributesRef // names none when there are no base attributes
	message    uint32        // message ID minus the chunk's messageBase
	references uint32        // routes stored from it, plus holds
	nextHop    uint8         // index in the chunk's nextHops
	origin     uint8         // index in the chunk's origins
	flags      uint8
}

// updateChunk is a run of UPDATE records with the values they index.
type updateChunk struct {
	messageBase uint64
	records     []updateRecord
	origins     []chunkOrigin
	nextHops    []chunkNextHop
	live        int
	free        uint16 // slot plus one of the first free record, zero for none
	offered     bool   // in updateLog.partial
}

// chunkOrigin and chunkNextHop count the records of the chunk that use them; a
// count of zero frees the slot.
type (
	chunkOrigin struct {
		updateOrigin
		records int
	}
	chunkNextHop struct {
		ref     nextHopRef // each record of the chunk that uses it has its own reference
		records int
	}
)

// updateLog holds the UPDATE records of one peer. Records never move, because a
// route waiting for validation holds its reference outside the store. A chunk is
// dropped whole with its last record, and a chunk that lost a quarter of its
// records takes new ones.
//
// The zero value is empty. NOT safe for concurrent mutation.
type updateLog struct {
	chunks  []*updateChunk // nil where vacant
	vacant  []uint32
	partial []uint32 // chunks offered for reuse, some already dropped
	current uint32   // chunk taking new records, plus one; zero for none
	// connections counts the live records of each connection, with no entry for
	// none. Every received UPDATE asks whether an older connection still has one,
	// and the origins of the chunks answer no only after all of them were read.
	connections map[uint64]int
}

// at returns the chunk and the record ref names. A caller MUST hold a reference
// to it, so a missing record is a defect of this package.
func (l *updateLog) at(ref receivedRef) (*updateChunk, *updateRecord) {
	slot := uint32(ref) - 1
	chunk := l.chunks[slot/updateChunkSlots]
	record := &chunk.records[slot%updateChunkSlots]
	if record.references == 0 {
		panic("BUG: adj-rib-in: received UPDATE used after its last reference was released")
	}
	return chunk, record
}

// add stores one record with one reference. It takes over the caller's reference
// to attributes and to nextHop, and takes neither when it returns an error.
func (l *updateLog) add(attributes attributesRef, nextHop nextHopRef, messageID uint64, flags uint8, origin updateOrigin, chunksMax int) (receivedRef, error) {
	id, err := l.chunkFor(messageID, chunksMax)
	if err != nil {
		return 0, err
	}
	chunk := l.chunks[id]
	record := updateRecord{
		attributes: attributes,
		references: 1,
		nextHop:    chunk.useNextHop(nextHop),
		origin:     chunk.useOrigin(origin),
		flags:      flags,
	}
	if messageID == 0 {
		record.flags |= updateUnversioned
	} else {
		record.message = uint32(messageID - chunk.messageBase) //nolint:gosec // chunkFor checked the distance
	}
	slot := len(chunk.records)
	if chunk.free == 0 {
		chunk.records = append(chunk.records, record)
	} else {
		slot = int(chunk.free) - 1
		chunk.free = uint16(chunk.records[slot].message) //nolint:gosec // a slot number plus one
		chunk.records[slot] = record
	}
	chunk.live++
	if l.connections == nil {
		l.connections = make(map[uint64]int)
	}
	l.connections[origin.connectionID]++
	return receivedRef(id*updateChunkSlots + uint32(slot) + 1), nil //nolint:gosec // slot is below updateChunkSlots
}

// chunkFor returns a chunk with a free slot whose base messageID can be stored
// against. The loop is bounded by the offers, each of which it takes away.
func (l *updateLog) chunkFor(messageID uint64, chunksMax int) (uint32, error) {
	if l.current != 0 {
		if l.chunks[l.current-1].takes(messageID) {
			return l.current - 1, nil
		}
	}
	for len(l.partial) > 0 {
		id := l.partial[len(l.partial)-1]
		l.partial = l.partial[:len(l.partial)-1]
		chunk := l.chunks[id]
		if chunk == nil {
			continue
		}
		chunk.offered = false
		if chunk.takes(messageID) {
			l.current = id + 1
			return id, nil
		}
	}
	chunk := &updateChunk{messageBase: messageID - min(messageID, updateMessageSlack)}
	if last := len(l.vacant) - 1; last >= 0 {
		id := l.vacant[last]
		l.vacant = l.vacant[:last]
		l.chunks[id] = chunk
		l.current = id + 1
		return id, nil
	}
	if len(l.chunks) >= chunksMax {
		return 0, errReceivedStoreFull
	}
	l.chunks = append(l.chunks, chunk)
	l.current = uint32(len(l.chunks)) //nolint:gosec // bounded by chunksMax
	return l.current - 1, nil
}

// takes reports whether the chunk has a free slot and can hold messageID.
func (c *updateChunk) takes(messageID uint64) bool {
	if c.live == updateChunkSlots {
		return false
	}
	if messageID == 0 {
		return true
	}
	if messageID < c.messageBase {
		return false
	}
	return messageID-c.messageBase <= math.MaxUint32
}

// useOrigin returns the index of origin, counting one more record on it. The
// scan is bounded by updateChunkSlots, and the last origin comes first because
// a session repeats its own.
func (c *updateChunk) useOrigin(origin updateOrigin) uint8 {
	free := len(c.origins)
	for i := len(c.origins) - 1; i >= 0; i-- {
		if c.origins[i].records == 0 {
			free = i
			continue
		}
		if c.origins[i].updateOrigin == origin {
			c.origins[i].records++
			return uint8(i) //nolint:gosec // below updateChunkSlots
		}
	}
	entry := chunkOrigin{updateOrigin: origin, records: 1}
	if free == len(c.origins) {
		c.origins = append(c.origins, entry)
	} else {
		c.origins[free] = entry
	}
	return uint8(free) //nolint:gosec // fewer live origins than live records, and a slot is free
}

// useNextHop is useOrigin for a next hop.
func (c *updateChunk) useNextHop(ref nextHopRef) uint8 {
	free := len(c.nextHops)
	for i := len(c.nextHops) - 1; i >= 0; i-- {
		if c.nextHops[i].records == 0 {
			free = i
			continue
		}
		if c.nextHops[i].ref == ref {
			c.nextHops[i].records++
			return uint8(i) //nolint:gosec // below updateChunkSlots
		}
	}
	entry := chunkNextHop{ref: ref, records: 1}
	if free == len(c.nextHops) {
		c.nextHops = append(c.nextHops, entry)
	} else {
		c.nextHops[free] = entry
	}
	return uint8(free) //nolint:gosec // fewer live next hops than live records, and a slot is free
}

// setOrigin moves a record with one reference to another origin. The caller MUST
// keep the connection, whose records updateLog.connections counts.
func (c *updateChunk) setOrigin(record *updateRecord, origin updateOrigin) {
	c.origins[record.origin].records--
	record.origin = c.useOrigin(origin)
}

// messageID returns the message ID of one of the chunk's records.
func (c *updateChunk) messageID(record *updateRecord) uint64 {
	if record.flags&updateUnversioned != 0 {
		return 0
	}
	return c.messageBase + uint64(record.message)
}

// hold adds one reference to ref.
func (l *updateLog) hold(ref receivedRef) {
	_, record := l.at(ref)
	record.references++
}

// release drops one reference. When it was the last, it frees the record and
// returns the two references the record held, which the caller MUST release; last
// says so.
func (l *updateLog) release(ref receivedRef) (attributes attributesRef, nextHop nextHopRef, last bool) {
	chunk, record := l.at(ref)
	record.references--
	if record.references != 0 {
		return attributesRef{}, nextHopRef{}, false
	}
	attributes, nextHop = record.attributes, chunk.nextHops[record.nextHop].ref
	connection := chunk.origins[record.origin].connectionID
	l.connections[connection]--
	if l.connections[connection] == 0 {
		delete(l.connections, connection)
	}
	chunk.origins[record.origin].records--
	chunk.nextHops[record.nextHop].records--
	slot := uint32(ref) - 1
	*record = updateRecord{message: uint32(chunk.free)}
	chunk.free = uint16(slot%updateChunkSlots) + 1
	chunk.live--
	l.offer(slot/updateChunkSlots, chunk)
	return attributes, nextHop, true
}

// offer drops chunk id when it is empty, and otherwise puts it forward for new
// records once enough of its slots are free.
func (l *updateLog) offer(id uint32, chunk *updateChunk) {
	if chunk.live == 0 {
		l.chunks[id] = nil
		l.vacant = append(l.vacant, id)
		if l.current == id+1 {
			l.current = 0
		}
		if len(l.vacant) == len(l.chunks) {
			*l = updateLog{}
		}
		return
	}
	if l.current == id+1 {
		return
	}
	if chunk.offered {
		return
	}
	if updateChunkSlots-chunk.live < updateChunkReuse {
		return
	}
	chunk.offered = true
	l.partial = append(l.partial, id)
}
