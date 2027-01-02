// Related: compact_updates.go -- updateLog.offer and chunkFor, which keep the bound
// Related: store_cost_compact_test.go -- arrivalChunksMax, the bound itself

package adj_rib_in

import (
	"encoding/binary"
	"testing"

	"github.com/stretchr/testify/require"
)

// scatteredUpdates is one peer whose routes came in an UPDATE each, with what each
// of them has to read back.
type scatteredUpdates struct {
	t     *testing.T
	table *receivedTable
	live  map[uint32]bool
	next  uint32
	peak  int // the most UPDATE records the peer held at once
}

func newScatteredUpdates(t *testing.T) *scatteredUpdates {
	return &scatteredUpdates{t: t, table: newTestStore(t).open(limitsPeer), live: make(map[uint32]bool)}
}

// scatteredOctets is what the n-th UPDATE carries: a MULTI_EXIT_DISC and a next hop
// that no other one has.
func scatteredOctets(n uint32) (attributes, nextHop []byte) {
	return binary.BigEndian.AppendUint32([]byte{0x80, 4, 4}, n), binary.BigEndian.AppendUint32(nil, 172<<24|16<<16|n)
}

// announce stores count more routes, each in an UPDATE of its own.
func (s *scatteredUpdates) announce(count int) {
	s.t.Helper()
	for range count {
		attributes, nextHop := scatteredOctets(s.next)
		ref, err := s.table.receive(&receivedUpdate{
			attributes: attributes, nextHop: nextHop, messageID: uint64(s.next) + 1, connectionID: 1, owner: 1,
		})
		require.NoError(s.t, err)
		route := hostRoute(s.next)
		require.NoError(s.t, s.table.put(route.key, route.nlri, ref, routeVerdict{}))
		s.table.release(ref)
		s.live[s.next] = true
		s.next++
		s.peak = max(s.peak, len(s.live))
		require.LessOrEqual(s.t, arrivalChunks(s.table), arrivalChunksMax(s.peak), "after UPDATE %d", s.next)
	}
}

// withdraw removes count routes, from the n-th on.
func (s *scatteredUpdates) withdraw(n uint32, count int) {
	s.t.Helper()
	for range count {
		require.True(s.t, s.table.remove(hostRoute(n).key))
		delete(s.live, n)
		n++
	}
}

// requireIntact reads every route that stayed, then drops the peer.
func (s *scatteredUpdates) requireIntact() {
	s.t.Helper()
	require.Equal(s.t, len(s.live), s.table.length())
	for n := range s.live {
		route, stored := s.table.lookup(hostRoute(n).key)
		require.True(s.t, stored, "route %d", n)
		attributes, nextHop, err := route.octets()
		require.NoError(s.t, err)
		wantAttributes, wantNextHop := scatteredOctets(n)
		require.Equal(s.t, wantAttributes, attributes, "route %d", n)
		require.Equal(s.t, wantNextHop, nextHop, "route %d", n)
		require.Equal(s.t, uint64(n)+1, route.facts().messageID)
		require.Equal(s.t, hostRoute(n).nlri, route.appendNLRI(nil))
	}
	store := s.table.store
	store.drop(limitsPeer)
	require.Nil(s.t, store.table(limitsPeer))
	require.Zero(s.t, arrivalChunks(s.table), "the dropped table keeps no chunk")
	requireNothingShared(s.t, store.shared)
}

// TestCompactStoreArrivalChunkBound withdraws routes that each came in an UPDATE of
// its own, and counts the chunks of UPDATE records that stay. An UPDATE record never
// moves, so one of them keeps the 256 records of its chunk. The expected counts
// follow from the numbers of that design: a chunk has 256 records, and one that has
// lost 64 takes new ones. So when a new chunk is made, every other one has 193 at
// least. A chunk also takes no message ID more than 2^32 above its first one. So a
// peer can have one chunk more for each 2^32 UPDATEs of the process, which no test
// reaches.
//
// VALIDATES: AC-3 of spec-compact-adj-rib-in-storage: a peer that held P UPDATEs at
// once has at most P/193 + 1 chunks, before, during and after the withdrawals. The
// routes that stay read the octets they came with, and the end of the peer gives
// every chunk and every attribute back.
// PREVENTS: withdrawals across many UPDATEs that make a peer hold more chunks with
// each round of churn, until its session ends.
func TestCompactStoreArrivalChunkBound(t *testing.T) {
	const (
		chunks  = 20
		records = 256 // of one chunk
		quarter = 64  // the free records at which a chunk takes new ones
	)
	t.Run("one UPDATE stays in each chunk", func(t *testing.T) {
		peer := newScatteredUpdates(t)
		peer.announce(chunks * records)
		require.Equal(t, chunks, arrivalChunks(peer.table), "%d UPDATEs fill %d chunks", chunks*records, chunks)
		for chunk := range uint32(chunks) {
			// Another place in each chunk, the first and the last among them.
			stays := chunk * (records - 1) / (chunks - 1)
			peer.withdraw(chunk*records, int(stays))
			peer.withdraw(chunk*records+stays+1, int(records-1-stays))
		}
		require.Len(t, peer.live, chunks)
		require.Equal(t, chunks, arrivalChunks(peer.table), "one chunk for each UPDATE that stays")
		require.LessOrEqual(t, arrivalChunks(peer.table), arrivalChunksMax(chunks*records))
		for id, chunk := range peer.table.updates.chunks {
			require.Equal(t, 1, chunk.live, "chunk %d", id)
		}
		peer.requireIntact()
	})
	t.Run("each chunk loses one less than a quarter", func(t *testing.T) {
		peer := newScatteredUpdates(t)
		peer.announce(records)
		for chunk := range uint32(chunks) {
			// This UPDATE starts the next chunk, which closes this one. No closed
			// chunk has room for it, so the peer is at the bound and not below it.
			peer.announce(1)
			require.Equal(t, int(chunk)+2, arrivalChunks(peer.table))
			require.Equal(t, arrivalChunksMax(peer.peak), arrivalChunks(peer.table), "%d UPDATEs", peer.peak)
			peer.withdraw(chunk*records, quarter-1)
			peer.announce(records - 1)
		}
		require.Equal(t, chunks+1, arrivalChunks(peer.table))
		peer.requireIntact()
	})
	t.Run("each chunk loses a quarter", func(t *testing.T) {
		peer := newScatteredUpdates(t)
		peer.announce(chunks * records)
		for chunk := range uint32(chunks) {
			peer.withdraw(chunk*records, quarter)
		}
		for round := range 5 {
			peer.announce(chunks * quarter)
			require.Equal(t, chunks, arrivalChunks(peer.table), "round %d: the new UPDATEs go where others left", round)
			peer.withdraw(peer.next-chunks*quarter, chunks*quarter)
			require.Len(t, peer.live, chunks*(records-quarter), "round %d", round)
		}
		peer.requireIntact()
	})
}
