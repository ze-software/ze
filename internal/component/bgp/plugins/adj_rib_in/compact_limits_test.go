// Related: compact_store_test.go -- the route helpers these use
// Related: compact_store.go -- the limits these reach

package adj_rib_in

import (
	"math"
	"math/rand/v2"
	"net/netip"
	"reflect"
	"slices"
	"testing"
	"unsafe"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/attrtable"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
)

// limitsPeer is the peer whose table these tests fill.
var limitsPeer = receivedPeer{address: netip.MustParseAddr("192.0.2.9"), owner: 1}

// TestCompactStoreChunkReclaimAndLatency withdraws and replaces a large table
// and counts the records each operation rewrote, so a busy machine cannot
// change the result.
//
// VALIDATES: AC-5: no operation rewrites more than a fixed number of records,
// whatever the table size, and dead chunks are dropped.
// PREVENTS: a withdrawal that rewrites the whole table with the store locked,
// and dead records kept after churn.
func TestCompactStoreChunkReclaimAndLatency(t *testing.T) {
	const count = 60 * recordChunkSlots
	// One closed chunk, one merge and one index segment each move at most one
	// chunk or segment, and a split can grow a half.
	const operationMax = 4 * recordChunkSlots
	load := func(t *testing.T) *receivedTable {
		table := newTestStore(t).open(limitsPeer)
		loadHostRoutes(t, table, count, 20)
		return table
	}
	rewritten := func(table *receivedTable) uint64 { return table.moved + table.index.RehashedForTest() }
	remove := func(t *testing.T, table *receivedTable, n uint32) {
		before := rewritten(table)
		require.True(t, table.remove(hostRoute(n).key))
		require.LessOrEqual(t, rewritten(table)-before, uint64(operationMax))
	}

	t.Run("arrival order", func(t *testing.T) {
		table := load(t)
		for n := range uint32(count) {
			remove(t, table, n)
		}
		require.Zero(t, table.moved, "a chunk that empties is dropped, not merged")
		require.Empty(t, table.logs[recordIPv4].chunks)
		requireNothingShared(t, table.store.shared)
	})
	t.Run("random order", func(t *testing.T) {
		table := load(t)
		rehashed := table.index.RehashedForTest()
		const seed = 7
		for i, n := range rand.New(rand.NewPCG(seed, 0)).Perm(count) { //nolint:gosec // a repeatable order
			remove(t, table, uint32(n))
			if live := count - i - 1; live%recordChunkSlots == 0 {
				// Two closed neighbors hold more than one chunk of routes.
				require.LessOrEqual(t, len(table.logs[recordIPv4].order), 2*(live/recordChunkSlots)+3, "seed %d, %d live", seed, live)
			}
		}
		require.LessOrEqual(t, table.moved, uint64(count), "merging costs at most one move for each route stored")
		require.LessOrEqual(t, table.index.RehashedForTest()-rehashed, uint64(8*count))
		require.Empty(t, table.logs[recordIPv4].chunks)
	})
	t.Run("one route replaced", func(t *testing.T) {
		table := load(t)
		for range 20 * recordChunkSlots {
			before := rewritten(table)
			loadHostRoutes(t, table, 1, 1)
			require.LessOrEqual(t, rewritten(table)-before, uint64(operationMax))
		}
		require.Equal(t, count, table.length())
		require.LessOrEqual(t, len(table.logs[recordIPv4].order), 63)
	})
	t.Run("long NLRI replaced", func(t *testing.T) {
		table := newTestStore(t).open(limitsPeer)
		route := namedRoute{routeKeyFromStrings(family.IPv4Unicast, "10.0.0.0/24", 0), make([]byte, 60000)}
		ref, err := table.receive(&receivedUpdate{messageID: 1})
		require.NoError(t, err)
		for range 200 {
			require.NoError(t, table.put(route.key, route.nlri, ref, routeVerdict{}))
			held := 0
			for _, chunk := range table.logs[recordOpaque].chunks {
				if chunk != nil {
					held += len(chunk.opaque)
				}
			}
			require.LessOrEqual(t, held, 2*recordOpaqueOctets)
		}
	})
	t.Run("peer dropped", func(t *testing.T) {
		table := load(t)
		store := table.store
		kept := store.open(receivedPeer{address: netip.MustParseAddr("192.0.2.10"), owner: 2})
		loadHostRoutes(t, kept, 100, 20)
		store.drop(limitsPeer)
		require.Nil(t, store.table(limitsPeer))
		require.Equal(t, 100, kept.length())
		held, _ := sharedLive(store.shared)
		require.Equal(t, 5+1, held, "the other peer's attributes and next hop")
	})
}

// refuseNewSizes makes table refuse every value of a size that it holds none of,
// with attrtable.ErrFull, as it does once all positions of that size are taken.
// That is 8,388,608 values in one section, and attrtable lowers the limit for
// nobody outside its package. So this writes the private field, and panics when
// the field is no longer there.
func refuseNewSizes[K any](table *attrtable.Values[K]) {
	classes := reflect.ValueOf(table).Elem().FieldByName("cells").FieldByName("classes")
	for section := range classes.Len() {
		for class := range classes.Index(section).Len() {
			limit := classes.Index(section).Index(class).FieldByName("limit")
			*(*uint32)(limit.Addr().UnsafePointer()) = 0
		}
	}
}

// TestCompactStorePoolExhaustionFailsClosed makes each fallible step fail. The
// reference a failed step kept is found when the test ends (newTestStore).
//
// VALIDATES: AC-5: a route the store cannot take is refused with an error that
// says what had no room, the routes, the counts and the shared octets stay as
// they were, and the caller can then remove the route it replaces.
// PREVENTS: a panic, a half-stored route or a leaked reference at a limit.
func TestCompactStorePoolExhaustionFailsClosed(t *testing.T) {
	setup := func(t *testing.T) (*receivedTable, func()) {
		table := newTestStore(t).open(limitsPeer)
		loadHostRoutes(t, table, 100, 10)
		values, octets := sharedLive(table.store.shared)
		sequence := table.store.sequence
		return table, func() {
			t.Helper()
			require.Equal(t, 100, table.length())
			require.Equal(t, sequence, table.store.sequence)
			valuesAfter, octetsAfter := sharedLive(table.store.shared)
			require.Equal(t, values, valuesAfter)
			require.Equal(t, octets, octetsAfter)
			for n := range uint32(100) {
				route, stored := table.lookup(hostRoute(n).key)
				require.True(t, stored)
				require.Equal(t, uint64(n/10*10)+1, route.facts().messageID)
			}
		}
	}
	// Two attributes that no UPDATE has room for together.
	attribute := append([]byte{0xd0, 99, 0xff, 0xff}, make([]byte, math.MaxUint16)...)
	oversized := slices.Concat(attribute, attribute)
	require.Greater(t, len(oversized), attrtable.ValueOctetsMax)
	med := []byte{0x80, 4, 4, 1, 2, 3, 4}

	t.Run("oversized attributes", func(t *testing.T) {
		table, unchanged := setup(t)
		_, err := table.receive(&receivedUpdate{attributes: oversized, nextHop: []byte{1, 2, 3, 4}, messageID: 500})
		require.ErrorIs(t, err, attrtable.ErrTooLong)
		unchanged()
	})
	t.Run("oversized next hop", func(t *testing.T) {
		table, unchanged := setup(t)
		_, err := table.receive(&receivedUpdate{attributes: med, nextHop: make([]byte, attrtable.ValueOctetsMax+1), messageID: 500})
		require.ErrorIs(t, err, attrtable.ErrTooLong)
		unchanged()
	})
	t.Run("attribute table full", func(t *testing.T) {
		table, unchanged := setup(t)
		refuseNewSizes(table.store.shared.attributes)
		communities := append([]byte{0xc0, 8, 200}, make([]byte, 200)...)
		_, err := table.receive(&receivedUpdate{attributes: communities, nextHop: []byte{1, 2, 3, 4}, messageID: 500})
		require.ErrorIs(t, err, attrtable.ErrFull)
		require.ErrorContains(t, err, "path attributes")
		unchanged()
		// What the table already holds is still taken.
		ref, err := table.receive(&receivedUpdate{attributes: []byte{0x80, 4, 4, 0, 0, 0, 0}, nextHop: []byte{192, 0, 2, 1}, messageID: 501})
		require.NoError(t, err)
		table.release(ref)
		unchanged()
		require.True(t, table.remove(hostRoute(0).key), "a withdrawal still works")
		require.Equal(t, 99, table.length())
	})
	t.Run("next hop table full", func(t *testing.T) {
		table, unchanged := setup(t)
		refuseNewSizes(table.store.shared.nextHops)
		_, err := table.receive(&receivedUpdate{attributes: med, nextHop: make([]byte, 32), messageID: 500})
		require.ErrorIs(t, err, attrtable.ErrFull)
		require.ErrorContains(t, err, "next hop")
		unchanged()
		require.True(t, table.remove(hostRoute(0).key), "a withdrawal still works")
	})
	// A reference that the table never gave out is refused where the one past
	// the last a value can count is, and needs no 1,073,741,823 others first.
	t.Run("no more references", func(t *testing.T) {
		table, unchanged := setup(t)
		other := newSharedOctets()
		attributes, err := other.attributes.Store(make([]byte, 300))
		require.NoError(t, err)
		nextHop, err := other.nextHops.Store(make([]byte, 300))
		require.NoError(t, err)

		route, _ := table.lookup(hostRoute(0).key)
		facts := route.facts()
		chunk, record := table.updates.at(route.header().receivedRef())
		restamp := func() {
			t.Helper()
			pass := table.restampTo(4)
			_, err := pass.route(hostRoute(0).key, facts.pin())
			require.ErrorIs(t, err, attrtable.ErrNotHeld)
		}
		attributesHeld := record.attributes
		record.attributes = attributes
		restamp()
		record.attributes = attributesHeld
		unchanged()

		nextHopHeld := chunk.nextHops[record.nextHop].ref
		chunk.nextHops[record.nextHop].ref = nextHop
		restamp()
		chunk.nextHops[record.nextHop].ref = nextHopHeld
		unchanged()

		route, _ = table.lookup(hostRoute(0).key)
		require.Equal(t, facts, route.facts())
	})
	t.Run("no UPDATE record left", func(t *testing.T) {
		table, unchanged := setup(t)
		table.store.updateChunksMax = 1
		var refs []receivedRef
		for {
			ref, err := table.receive(&receivedUpdate{attributes: med, messageID: 500})
			if err != nil {
				require.ErrorIs(t, err, errReceivedStoreFull)
				break
			}
			refs = append(refs, ref)
		}
		require.Len(t, refs, updateChunkSlots-10)
		route, _ := table.lookup(hostRoute(0).key)
		facts := route.facts()
		pass := table.restampTo(4)
		_, err := pass.route(hostRoute(0).key, facts.pin())
		require.ErrorIs(t, err, errReceivedStoreFull)
		route, _ = table.lookup(hostRoute(0).key)
		require.Equal(t, facts, route.facts())
		for _, ref := range refs {
			table.release(ref)
		}
		unchanged()
	})
	t.Run("no route record left", func(t *testing.T) {
		table := newTestStore(t).open(limitsPeer)
		table.store.recordChunksMax = 1
		loadHostRoutes(t, table, recordChunkSlots, recordChunkSlots)
		ref, err := table.receive(&receivedUpdate{attributes: med, messageID: 5000})
		require.NoError(t, err)
		sequence := table.store.sequence
		for _, n := range []uint32{recordChunkSlots, 0} { // a new route, and a replacement
			route := hostRoute(n)
			require.ErrorIs(t, table.put(route.key, route.nlri, ref, routeVerdict{}), errReceivedStoreFull)
		}
		_, err = table.resequence(hostRoute(0).key)
		require.ErrorIs(t, err, errReceivedStoreFull)
		table.release(ref)
		require.Equal(t, recordChunkSlots, table.length())
		require.Equal(t, sequence, table.store.sequence)
		route, stored := table.lookup(hostRoute(0).key)
		require.True(t, stored)
		require.Equal(t, uint64(1), route.facts().messageID)
		held, _ := sharedLive(table.store.shared)
		require.Equal(t, 2, held)
	})
}

// TestCompactStoreRecordSizes measures what one UPDATE and one route take.
//
// VALIDATES: an UPDATE record is 16 octets with its reference to the attribute
// block in it, and the fixed part of a route record is 12.
// PREVENTS: a wider reference that costs every UPDATE of a full table 8 octets.
func TestCompactStoreRecordSizes(t *testing.T) {
	require.EqualValues(t, 16, unsafe.Sizeof(updateRecord{}))
	require.EqualValues(t, 12, unsafe.Sizeof(recordHeader{}))
	require.EqualValues(t, 16, unsafe.Sizeof(chunkNextHop{}))
}

// TestCompactStoreDeltaLimits stores on both sides of every 32-bit distance.
//
// VALIDATES: the last distance a chunk can hold is stored in it, and the next
// one, or one below its base, goes to another chunk. Every value reads back.
// PREVENTS: a wrapped message ID or sequence naming another UPDATE or place.
func TestCompactStoreDeltaLimits(t *testing.T) {
	t.Run("message ID", func(t *testing.T) {
		table := newTestStore(t).open(limitsPeer)
		const first = uint64(1) << 40
		const base = first - updateMessageSlack
		held := make(map[receivedRef]uint64)
		for _, row := range []struct {
			messageID uint64
			chunks    int
		}{
			{first, 1}, {base, 1}, {0, 1}, {base + math.MaxUint32, 1}, // all in the first chunk
			{base + math.MaxUint32 + 1, 2}, {base - 1, 3}, {math.MaxUint64, 4}, {1, 5},
		} {
			ref, err := table.receive(&receivedUpdate{messageID: row.messageID})
			require.NoError(t, err)
			require.NotContains(t, held, ref)
			held[ref] = row.messageID
			require.Len(t, table.updates.chunks, row.chunks, "message ID %d", row.messageID)
			for ref, messageID := range held {
				require.Equal(t, messageID, table.updateFacts(ref).messageID)
			}
		}
	})
	t.Run("sequence", func(t *testing.T) {
		table := newTestStore(t).open(limitsPeer)
		ref, err := table.receive(&receivedUpdate{messageID: 1})
		require.NoError(t, err)
		var want []uint64
		for n, row := range []struct {
			sequence uint64
			chunks   int
		}{{1, 1}, {1 + math.MaxUint32, 1}, {2 + math.MaxUint32, 2}, {1 << 60, 3}} {
			table.store.sequence = row.sequence - 1
			route := hostRoute(uint32(n))
			require.NoError(t, table.put(route.key, route.nlri, ref, routeVerdict{}))
			want = append(want, row.sequence)
			require.Len(t, table.logs[recordIPv4].order, row.chunks)
		}
		var got []uint64
		table.walkAfter(0, func(route storedRoute) bool {
			got = append(got, route.facts().sequence)
			return true
		})
		require.Equal(t, want, got)
	})
}

// TestCompactStoreSharedValueLimits gives one table more sessions, next hops
// and filter steps than an octet counts.
//
// VALIDATES: each UPDATE reads back its own, before and after the others.
// PREVENTS: the 257th taking the index of the first.
func TestCompactStoreSharedValueLimits(t *testing.T) {
	table := newTestStore(t).open(limitsPeer)
	const count = 600
	refs := make([]receivedRef, count)
	step := func(n int) string { return hostRoute(uint32(n)).key.Prefix.String() }
	for n := range refs {
		ref, err := table.receive(&receivedUpdate{
			nextHop: []byte{10, 0, byte(n >> 8), byte(n)}, messageID: uint64(n) + 1,
			connectionID: uint64(n), filterStep: step(n), importFiltered: true,
		})
		require.NoError(t, err)
		refs[n] = ref
	}
	check := func(n int) {
		facts := table.updateFacts(refs[n])
		require.Equal(t, uint64(n), facts.connectionID)
		require.Equal(t, step(n), facts.filterStep)
		_, nextHop, err := table.updateOctets(refs[n])
		require.NoError(t, err)
		require.Equal(t, []byte{10, 0, byte(n >> 8), byte(n)}, nextHop)
	}
	for n := range refs {
		check(n)
	}
	// Free half of each chunk and fill it again.
	for n := 0; n < count; n += 2 {
		table.release(refs[n])
		ref, err := table.receive(&receivedUpdate{
			nextHop: []byte{10, 0, byte(n >> 8), byte(n)}, messageID: uint64(n) + 1000,
			connectionID: uint64(n), filterStep: step(n),
		})
		require.NoError(t, err)
		refs[n] = ref
	}
	for n := range refs {
		check(n)
	}
}

// TestCompactStorePrefixLengthLimits stores the last length of each address and
// the first one past it.
//
// VALIDATES: a length the address can have is stored inline, a longer one keeps
// its octets and its key, and a validation state past the last is refused.
// PREVENTS: a length past the address read as a valid one.
func TestCompactStorePrefixLengthLimits(t *testing.T) {
	table := newTestStore(t).open(limitsPeer)
	ref, err := table.receive(&receivedUpdate{messageID: 1})
	require.NoError(t, err)
	for _, row := range []struct {
		fam   family.Family
		bits  int
		class recordClass
	}{
		{family.IPv4Unicast, 0, recordIPv4},
		{family.IPv4Unicast, 32, recordIPv4},
		{family.IPv4Unicast, 33, recordOpaque},
		{family.IPv4Unicast, 255, recordOpaque},
		{family.IPv6Unicast, 0, recordIPv6},
		{family.IPv6Unicast, 128, recordIPv6},
		{family.IPv6Unicast, 129, recordOpaque},
		{family.IPv6Unicast, 255, recordOpaque},
	} {
		wire := append([]byte{byte(row.bits)}, make([]byte, (row.bits+7)/8)...)
		prefix, ok := nlri.WirePrefixToKey(wire, row.fam)
		require.True(t, ok)
		key := routeKeyFromWire(row.fam, prefix, 0)
		require.NoError(t, table.put(key, wire, ref, routeVerdict{validationState: recordStateMax}))
		route, stored := table.lookup(key)
		require.True(t, stored)
		require.Equal(t, row.class, route.class, "length %d", row.bits)
		require.Equal(t, key, route.key())
		require.Equal(t, wire, route.appendNLRI(nil))
		require.Equal(t, recordStateMax, route.facts().validationState)
		require.ErrorIs(t, route.setVerdict(routeVerdict{validationState: recordStateMax + 1}), errRouteValidated)
		require.ErrorIs(t, table.put(key, wire, ref, routeVerdict{validationState: recordStateMax + 1}), errRouteValidated)
	}
	require.ErrorIs(t, table.put(hostRoute(1).key, make([]byte, math.MaxUint16+1), ref, routeVerdict{}), errRouteTooLong)
}

// TestCompactStoreLookupAllocatesNothing looks up a stored and an absent route.
//
// VALIDATES: reading a prefix route costs no allocation.
// PREVENTS: garbage for each route an eligibility query asks about.
func TestCompactStoreLookupAllocatesNothing(t *testing.T) {
	table := newTestStore(t).open(limitsPeer)
	loadHostRoutes(t, table, 100, 10)
	stored, absent := hostRoute(1).key, hostRoute(1000).key
	require.Zero(t, testing.AllocsPerRun(100, func() {
		if route, ok := table.lookup(stored); ok {
			_ = route.facts()
		}
		_, _ = table.lookup(absent)
	}))
}
