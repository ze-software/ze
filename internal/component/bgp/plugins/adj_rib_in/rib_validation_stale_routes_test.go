// Design: docs/architecture/plugin/rib-storage-design.md -- OPEN metadata kept while a route refers to it
// Related: rib_validation_config.go -- rememberValidationPeer, under test
// Related: compact_updates.go -- updateLog.connections, the count it reads

package adj_rib_in

import (
	"net/netip"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestReceivedUpdateReadsNoStaleRoute receives UPDATEs from a neighbor that came
// back after a graceful restart, while the routes of its old connection still
// stand in the store. Every UPDATE record of those routes but the newest is taken
// out of reach first, so reading a single one of them panics: the work that is
// allowed on them is zero, whatever their number.
//
// VALIDATES: an UPDATE asks whether a connection still has a route without reading
// the routes, for a connection that has some and for one that has none.
// PREVENTS: each UPDATE of a returning neighbor walking its whole old table with
// the store locked.
func TestReceivedUpdateReadsNoStaleRoute(t *testing.T) {
	const before, after, unknown = 41, 42, 43
	const staleChunks = 4
	p := newAdjOwnerProducer(t, false)
	source := receivedPeer{address: p.address, owner: 1701}
	p.receive(1701, before, 1, 0)
	table := p.r.store.table(source)

	p.r.mu.Lock()
	for n := range uint64(staleChunks * updateChunkSlots) {
		high, low := 128+byte(n>>8), byte(n)
		key := compactRouteKey{Fam: family.IPv4Unicast, Prefix: netip.PrefixFrom(netip.AddrFrom4([4]byte{10, high, low, 0}), 24)}
		update, err := table.receive(&receivedUpdate{
			attributes: []byte{0x40, 1, 1, 0}, nextHop: []byte{192, 0, 2, 1},
			messageID: 2 + n, policyEpoch: 5, owner: 1701, connectionID: before,
		})
		require.NoError(t, err)
		require.NoError(t, p.r.installLocked(source, key, []byte{24, 10, high, low}, update, routeVerdict{}))
		table.release(update)
	}
	chunks := table.updates.chunks
	require.Len(t, chunks, staleChunks+1, "one UPDATE for each stale route")
	hidden := slices.Clone(chunks[:staleChunks])
	clear(chunks[:staleChunks])
	p.r.mu.Unlock()

	require.NotPanics(t, func() {
		for n := range byte(3) {
			p.receive(1701, after, 5000+uint64(n), 1+n)
		}
	}, "an UPDATE read a route of the old connection")
	require.NotPanics(t, func() {
		p.r.mu.Lock()
		defer p.r.mu.Unlock()
		p.r.rememberValidationPeer(source, unknown, validationPeer{})
	}, "a connection without a route was looked for among the routes of the others")
	require.Contains(t, p.r.validationPeers, validationPeerKey{source: source, connection: before})
	require.Contains(t, p.r.validationPeers, validationPeerKey{source: source, connection: after})
	require.NotContains(t, p.r.validationPeers, validationPeerKey{source: source, connection: unknown})

	// The identity of the old connection goes with its last route.
	p.r.mu.Lock()
	copy(chunks, hidden)
	var stale []compactRouteKey
	table.walkAfter(0, func(route storedRoute) bool {
		if route.facts().connectionID == before {
			stale = append(stale, route.key())
		}
		return true
	})
	require.Len(t, stale, staleChunks*updateChunkSlots+1)
	for _, key := range stale {
		p.r.removeInstalled(source, key)
	}
	p.r.mu.Unlock()
	p.receive(1701, after, 5003, 4)
	require.NotContains(t, p.r.validationPeers, validationPeerKey{source: source, connection: before})
	require.Contains(t, p.r.validationPeers, validationPeerKey{source: source, connection: after})
}

// TestConnectionIsHeldByPendingRoute rejects the only route of a connection while
// it waits for validation.
//
// VALIDATES: a pending route keeps the identity of its connection, which the
// validator is given with it, and the end of its wait gives that up.
// PREVENTS: a route sent to the validator without the name and the AS of its peer,
// and an identity kept for a connection that holds nothing.
func TestConnectionIsHeldByPendingRoute(t *testing.T) {
	p := newAdjOwnerProducer(t, false)
	p.state(1701, 41, true)
	p.r.validationEnabled = true
	p.receive(1701, 41, 71, 0)
	source := receivedPeer{address: p.address, owner: 1701}
	require.Len(t, p.r.pending, 1)
	require.Contains(t, p.r.validationPeers, validationPeerKey{source: source, connection: 41})
	require.True(t, p.r.store.table(source).holdsConnection(41))

	_, err := p.r.handleBatchValidateTyped([]rpc.ValidationDecision{{
		PeerAddr: p.address.String(), PeerOwner: 1701, ConnectionID: 41,
		Family: "ipv4/unicast", Prefix: "10.77.0.0/24", MsgID: 71, ValState: ValidationInvalid,
	}})
	require.NoError(t, err)
	require.Empty(t, p.r.pending)
	require.False(t, p.r.store.table(source).holdsConnection(41))
	require.Empty(t, p.r.store.table(source).updates.connections)
}

// TestConnectionCountFollowsRestamp restamps one of two routes that share an UPDATE
// record, which makes a second record, and a route that is alone on its record,
// which changes that record.
//
// VALIDATES: the count of a connection is the number of its live records, and a
// table with no record counts no connection.
// PREVENTS: a connection that reads as gone while it holds routes, or as held for
// ever, after an aborted policy change.
func TestConnectionCountFollowsRestamp(t *testing.T) {
	table := newTestStore(t).open(receivedPeer{address: netip.MustParseAddr("192.0.2.7"), owner: 1})
	shared := []compactRouteKey{
		routeKeyFromStrings(family.IPv4Unicast, "10.1.0.0/24", 0),
		routeKeyFromStrings(family.IPv4Unicast, "10.1.1.0/24", 0),
	}
	alone := routeKeyFromStrings(family.IPv4Unicast, "10.1.2.0/24", 0)
	put := func(messageID, connection uint64, keys ...compactRouteKey) {
		update, err := table.receive(&receivedUpdate{
			attributes: []byte{0x40, 1, 1, 0}, nextHop: []byte{192, 0, 2, 1},
			messageID: messageID, policyEpoch: 5, owner: 1, connectionID: connection,
		})
		require.NoError(t, err)
		for _, key := range keys {
			address := key.Prefix.Addr().As4()
			require.NoError(t, table.put(key, []byte{24, address[0], address[1], address[2]}, update, routeVerdict{}))
		}
		table.release(update)
	}
	put(1, 41, shared...)
	put(2, 42, alone)
	require.Equal(t, map[uint64]int{41: 1, 42: 1}, table.updates.connections)

	pass := table.restampTo(6)
	for _, key := range []compactRouteKey{shared[0], alone} {
		route, stored := table.lookup(key)
		require.True(t, stored)
		facts := route.facts()
		restamped, err := pass.route(key, facts.pin())
		require.NoError(t, err)
		require.True(t, restamped)
	}
	require.Equal(t, map[uint64]int{41: 2, 42: 1}, table.updates.connections)

	require.True(t, table.remove(shared[0]))
	require.True(t, table.holdsConnection(41), "the other route of the UPDATE is still there")
	require.True(t, table.remove(shared[1]))
	require.False(t, table.holdsConnection(41))
	require.True(t, table.holdsConnection(42))
	require.True(t, table.remove(alone))
	require.Empty(t, table.updates.connections)
}
