// Design: docs/architecture/update-building.md -- one final ownership and duplicate boundary
// Related: adj_rib_out.go -- the table whose entries this store holds
// Related: session_ownership.go -- recordSection takes a slot, recordDeletion frees it
package reactor

// adjRIBOutEntrySlots is the slot count of one entry-store chunk. Installing a
// key allocates only when the free list is empty and the current chunk is
// full, so a write of N fresh keys allocates at most one chunk per this many
// keys, never one object per key.
const adjRIBOutEntrySlots = 256

// adjRIBOutReclaimThreshold is the minimum freed-slot count (or peak table
// population when the table empties) before adjRIBOut reclaims unused entry
// chunks and oversized map buckets. Sitting above a single steady-state
// announce/withdraw batch (1,000 IPv4 /24 prefixes per 4096-byte UPDATE) lets
// small cycles reuse slots with zero allocations while reclaiming memory right
// after mass peer withdrawals.
const adjRIBOutReclaimThreshold = 4096

// adjRIBOutEntries holds one table's adjRIBOutRoute slots: chunks of
// adjRIBOutEntrySlots entries and a free list of slots a deletion returned.
//
// Every slot ever taken is either the value of one routes key or on the free
// list. A peer that announces and withdraws in a small loop reuses its freed
// slots with zero allocations. Once a mass withdrawal frees at least
// adjRIBOutReclaimThreshold slots, adjRIBOut.maybeReclaimLocked clears the
// store (when empty) or repacks the surviving entries into fresh chunks so
// Go's GC reclaims the dead chunks; clear also drops everything on session
// reset.
//
// It is the table's: every method MUST be called with adjRIBOut.mu held. Not
// safe for concurrent use.
type adjRIBOutEntries struct {
	// chunk is the chunk new slots are cut from; cut counts the slots taken.
	chunk *[adjRIBOutEntrySlots]adjRIBOutRoute
	cut   int
	// freed holds zeroed slots a deletion returned, reused last in, first out.
	freed []*adjRIBOutRoute
}

// take returns a zeroed slot for a key being installed in routes. The caller
// MUST store it as that key's value, and MUST return it through free once the
// key is deleted and the entry's last read is done.
func (s *adjRIBOutEntries) take() *adjRIBOutRoute {
	if last := len(s.freed) - 1; last >= 0 {
		entry := s.freed[last]
		s.freed[last] = nil
		s.freed = s.freed[:last]
		// Zeroed again before use: a slot is never installed carrying another
		// key's owner, revision, signature, exact NLRI or contested bit.
		*entry = adjRIBOutRoute{}
		return entry
	}
	if s.chunk == nil || s.cut == adjRIBOutEntrySlots {
		s.chunk = new([adjRIBOutEntrySlots]adjRIBOutRoute)
		s.cut = 0
	}
	entry := &s.chunk[s.cut]
	s.cut++
	return entry
}

// free returns a deleted key's slot. The caller MUST have removed it from
// routes and MUST NOT read or keep it afterwards: the next take hands it to
// another key. Zeroing here drops the source Peer, selection and signature the
// slot referenced, so a free slot keeps nothing alive. A slot that is not a
// table entry (releasePath's temporary owner) MUST NOT be passed.
func (s *adjRIBOutEntries) free(entry *adjRIBOutRoute) {
	*entry = adjRIBOutRoute{}
	s.freed = append(s.freed, entry)
}

// clear drops every chunk and the free list. It runs with the reset of routes
// (clearRoutes), after which no slot of the old table is referenced.
func (s *adjRIBOutEntries) clear() {
	*s = adjRIBOutEntries{}
}

// adjRIBOutOwedReclaimThreshold is the peak owed-map population at which
// draining the owed set drops both the oversized map bucket array and the
// active owed slab chunk.
const adjRIBOutOwedReclaimThreshold = 1024

// adjRIBOutOwedChunkMin and adjRIBOutOwedChunkMax bound the bump-allocated
// slab chunk sizes for adjOutOwed records. Small steady-state cycles stay at
// the minimum chunk size; mass withdrawals double up to the maximum so large
// bursts allocate one chunk per 256 owed keys instead of one heap object per
// key.
const (
	adjRIBOutOwedChunkMin = 16
	adjRIBOutOwedChunkMax = 256
)

// adjRIBOutOwedSlab allocates adjOutOwed records in bump-allocated chunks.
//
// Individual slots are never reused in place: readers outside adjRIBOut.mu
// (recoveryAdmission, recoveryBucketMerge, oweDeparture) may hold a
// *adjOutOwed pointer or a slice into record.nlriInline after removeOwed
// deletes the key from adjRIBOut.owed. Dropping the slab reference when the
// owed set drains lets Go's GC keep any still-referenced chunk alive until
// those readers finish and reclaim it immediately afterward, with zero data
// races.
//
// Every method MUST be called with adjRIBOut.mu held. Not safe for concurrent
// use.
type adjRIBOutOwedSlab struct {
	chunk   []adjOutOwed
	cut     int
	nextCap int
}

// take returns a fresh zeroed *adjOutOwed slot from the current chunk,
// allocating a new chunk when full. liveCount is len(adjRIBOut.owed) before
// inserting the new record: when zero, the next chunk resets to
// adjRIBOutOwedChunkMin so small steady-state cycles stay compact; when
// nonzero, chunk size doubles up to adjRIBOutOwedChunkMax for bulk bursts.
func (s *adjRIBOutOwedSlab) take(liveCount int) *adjOutOwed {
	if s.cut == len(s.chunk) {
		size := adjRIBOutOwedChunkMin
		if liveCount > 0 {
			if s.nextCap > 0 {
				size = min(s.nextCap*2, adjRIBOutOwedChunkMax)
			}
		}
		s.chunk = make([]adjOutOwed, size)
		s.cut = 0
		s.nextCap = size
	}
	record := &s.chunk[s.cut]
	s.cut++
	return record
}

// clear drops the current slab reference so GC can reclaim it once all
// outstanding pointers and inline-NLRI slices are released.
func (s *adjRIBOutOwedSlab) clear() {
	*s = adjRIBOutOwedSlab{}
}
