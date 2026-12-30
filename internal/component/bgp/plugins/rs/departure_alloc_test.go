// Design: docs/architecture/plugin/rib-storage-design.md -- route-server peer-down withdrawal allocation and settlement.
// Related: source_lifetime.go, server_handlers.go, server_inventory.go.
package rs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// VALIDATES: recordDeparture adopts entries directly without cloning when
// actor.departure is nil, and merges entries cleanly (letting newer entries win
// on collisions) when actor.departure already exists.
// PREVENTS: allocating a duplicate full-table map on fresh peer teardown, or
// losing routes when a second departure merges into an unsettled one.
func TestRecordDepartureTakesOwnershipAndMergesExisting(t *testing.T) {
	rs := newTestRouteServer(t)
	source := rsFixtureKey("192.0.2.1", 10, 101)
	target1 := rsFixtureKey("192.0.2.2", 20, 102)
	target2 := rsFixtureKey("192.0.2.3", 30, 103)
	rsUp(rs, source, 201)
	rsUp(rs, target1, 202)

	k1 := withdrawalKey{owner: source.owner, fam: family.IPv4Unicast, prefix: netip.MustParsePrefix("10.0.1.0/24")}
	k2 := withdrawalKey{owner: source.owner, fam: family.IPv4Unicast, prefix: netip.MustParsePrefix("10.0.2.0/24")}
	k3 := withdrawalKey{owner: source.owner, fam: family.IPv4Unicast, prefix: netip.MustParsePrefix("10.0.3.0/24")}
	first := peerWithdrawalsFromMap(map[withdrawalKey]withdrawalEntry{
		k1: {owner: source.owner, connectionID: source.connectionID, generation: 1, msgID: 11},
	})

	rs.recordDeparture(source, first)

	rs.mu.RLock()
	dep := rs.peers[source].departure
	rs.mu.RUnlock()
	require.NotNil(t, dep)
	require.Same(t, first, dep.routes, "fresh departure must take direct ownership without copying")
	require.Equal(t, 1, dep.routes.Len())
	require.Contains(t, dep.targets, rsFixtureTarget(target1.address.String(), 20, 202))

	// Bring a second target up and merge a larger second departure with a colliding key.
	rsUp(rs, target2, 203)
	second := peerWithdrawalsFromMap(map[withdrawalKey]withdrawalEntry{
		k1: {owner: source.owner, connectionID: source.connectionID, generation: 2, msgID: 21},
		k2: {owner: source.owner, connectionID: source.connectionID, generation: 2, msgID: 22},
		k3: {owner: source.owner, connectionID: source.connectionID, generation: 2, msgID: 23},
	})

	rs.recordDeparture(source, second)

	rs.mu.RLock()
	dep = rs.peers[source].departure
	rs.mu.RUnlock()
	require.NotNil(t, dep)
	require.Same(t, second, dep.routes, "merging into a smaller bucket must reuse the larger incoming bucket")
	require.Equal(t, 3, dep.routes.Len())
	e1, ok := dep.routes.Get(k1)
	require.True(t, ok)
	require.Equal(t, uint64(2), e1.generation, "newer entry must win on collision")
	require.Equal(t, uint64(21), e1.msgID)
	e2, ok := dep.routes.Get(k2)
	require.True(t, ok)
	require.Equal(t, uint64(22), e2.msgID)
	e3, ok := dep.routes.Get(k3)
	require.True(t, ok)
	require.Equal(t, uint64(23), e3.msgID)
	require.Contains(t, dep.targets, rsFixtureTarget(target1.address.String(), 20, 202))
	require.Contains(t, dep.targets, rsFixtureTarget(target2.address.String(), 30, 203))
}

// VALIDATES: finishSourceDown detaches the bucket map in place with zero map
// clone in the single-owner non-retained case, and preserves sibling owners,
// GR-retained entries, withdrawalCounts, and addressTracked in partial cases.
// PREVENTS: redundant full-table map copies during single-owner teardown, or
// corrupting per-source inventory counts when owners share an address or retain
// families under Graceful Restart.
func TestFinishSourceDownDetachesSingleOwnerAndPreservesPartial(t *testing.T) {
	t.Run("single-owner-detach", func(t *testing.T) {
		rs := newTestRouteServer(t)
		source := rsFixtureKey("192.0.2.10", 41, 401)
		addr := source.address.String()
		ownerKey := withdrawalOwnerKey{address: addr, owner: source.owner, connectionID: source.connectionID}
		rs.peers[source] = &PeerState{Address: addr, downPending: true, downGeneration: 77}

		rs.withdrawalMu.Lock()
		for i := range 64 {
			prefix := netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 1, byte(i), 0}), 24)
			wk := withdrawalKey{owner: source.owner, fam: family.IPv4Unicast, prefix: prefix}
			rs.setWithdrawalLocked(addr, wk, withdrawalEntry{
				owner: source.owner, connectionID: source.connectionID, msgID: uint64(i + 1),
			})
		}
		origPeer := rs.withdrawals.Peer(addr)
		rs.withdrawalMu.Unlock()

		selected, err := rs.finishSourceDown(context.Background(), source)
		require.NoError(t, err)
		require.Equal(t, 64, selected.Len())
		require.Same(t, origPeer, selected, "single-owner finishSourceDown must detach the existing peer bucket directly")
		selected.Range(func(_ withdrawalKey, entry withdrawalEntry) bool {
			require.Equal(t, uint64(77), entry.generation)
			return true
		})

		rs.withdrawalMu.Lock()
		bucketExists := rs.withdrawals.HasPeer(addr)
		_, trackedExists := rs.addressTracked[addr]
		_, countExists := rs.withdrawalCounts[ownerKey]
		hasSource := rs.hasWithdrawalForSourceLocked(source)
		rs.withdrawalMu.Unlock()

		require.False(t, bucketExists)
		require.False(t, trackedExists)
		require.False(t, countExists)
		require.False(t, hasSource)
	})

	t.Run("partial-owner-and-gr-retained", func(t *testing.T) {
		rs := newTestRouteServer(t)
		source := rsFixtureKey("192.0.2.11", 42, 402)
		sibling := rsFixtureKey("192.0.2.11", 43, 403)
		addr := source.address.String()
		sourceOwnerKey := withdrawalOwnerKey{address: addr, owner: source.owner, connectionID: source.connectionID}
		siblingOwnerKey := withdrawalOwnerKey{address: addr, owner: sibling.owner, connectionID: sibling.connectionID}
		rs.peers[source] = &PeerState{
			Address:          addr,
			downPending:      true,
			downGeneration:   88,
			sourceLease:      true,
			sourceRetained:   true,
			retainedFamilies: map[family.Family]bool{family.IPv6Unicast: true},
		}
		rs.peers[sibling] = &PeerState{Address: addr, Up: true, RSClient: true}

		rs.withdrawalMu.Lock()
		for i := range 3 {
			prefix := netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 2, byte(i), 0}), 24)
			wk := withdrawalKey{owner: source.owner, fam: family.IPv4Unicast, prefix: prefix}
			rs.setWithdrawalLocked(addr, wk, withdrawalEntry{owner: source.owner, connectionID: source.connectionID})
		}
		var retainedKeys []withdrawalKey
		for i := range 2 {
			prefix := netip.PrefixFrom(netip.AddrFrom16([16]byte{0x20, 0x01, 0x0d, 0xb8, 0, byte(i)}), 48)
			wk := withdrawalKey{owner: source.owner, fam: family.IPv6Unicast, prefix: prefix}
			retainedKeys = append(retainedKeys, wk)
			rs.setWithdrawalLocked(addr, wk, withdrawalEntry{owner: source.owner, connectionID: source.connectionID})
		}
		for i := range 4 {
			prefix := netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 3, byte(i), 0}), 24)
			wk := withdrawalKey{owner: sibling.owner, fam: family.IPv4Unicast, prefix: prefix}
			rs.setWithdrawalLocked(addr, wk, withdrawalEntry{owner: sibling.owner, connectionID: sibling.connectionID})
		}
		rs.withdrawalMu.Unlock()

		selected, err := rs.finishSourceDown(context.Background(), source)
		require.NoError(t, err)
		require.Equal(t, 3, selected.Len())
		selected.Range(func(wk withdrawalKey, entry withdrawalEntry) bool {
			require.Equal(t, family.IPv4Unicast, wk.fam)
			require.Equal(t, source.owner, entry.owner)
			require.Equal(t, uint64(88), entry.generation)
			return true
		})

		rs.withdrawalMu.Lock()
		remaining := rs.withdrawals.Peer(addr)
		require.Equal(t, 6, remaining.Len())
		for _, wk := range retainedKeys {
			entry, exists := remaining.Get(wk)
			require.True(t, exists, "GR-retained IPv6 entry must stay in withdrawals")
			require.True(t, entry.retained)
		}
		require.Equal(t, 6, rs.addressTracked[addr])
		require.Equal(t, 2, rs.withdrawalCounts[sourceOwnerKey])
		require.Equal(t, 4, rs.withdrawalCounts[siblingOwnerKey])
		require.True(t, rs.hasWithdrawalForSourceLocked(source))
		require.True(t, rs.hasWithdrawalForSourceLocked(sibling))
		rs.withdrawalMu.Unlock()
	})

	t.Run("partial-owner-no-gr", func(t *testing.T) {
		rs := newTestRouteServer(t)
		source := rsFixtureKey("192.0.2.12", 44, 404)
		sibling := rsFixtureKey("192.0.2.12", 45, 405)
		addr := source.address.String()
		sourceOwnerKey := withdrawalOwnerKey{address: addr, owner: source.owner, connectionID: source.connectionID}
		siblingOwnerKey := withdrawalOwnerKey{address: addr, owner: sibling.owner, connectionID: sibling.connectionID}
		rs.peers[source] = &PeerState{Address: addr, downPending: true, downGeneration: 99}
		rs.peers[sibling] = &PeerState{Address: addr, Up: true, RSClient: true}

		rs.withdrawalMu.Lock()
		for i := range 3 {
			prefix := netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 4, byte(i), 0}), 24)
			wk := withdrawalKey{owner: source.owner, fam: family.IPv4Unicast, prefix: prefix}
			rs.setWithdrawalLocked(addr, wk, withdrawalEntry{owner: source.owner, connectionID: source.connectionID})
		}
		for i := range 2 {
			prefix := netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 5, byte(i), 0}), 24)
			wk := withdrawalKey{owner: sibling.owner, fam: family.IPv4Unicast, prefix: prefix}
			rs.setWithdrawalLocked(addr, wk, withdrawalEntry{owner: sibling.owner, connectionID: sibling.connectionID})
		}
		rs.withdrawalMu.Unlock()

		selected, err := rs.finishSourceDown(context.Background(), source)
		require.NoError(t, err)
		require.Equal(t, 3, selected.Len())
		selected.Range(func(_ withdrawalKey, entry withdrawalEntry) bool {
			require.Equal(t, source.owner, entry.owner)
			require.Equal(t, uint64(99), entry.generation)
			return true
		})

		rs.withdrawalMu.Lock()
		require.Equal(t, 2, rs.withdrawals.PeerLen(addr))
		require.Equal(t, 2, rs.addressTracked[addr])
		_, sourceCountExists := rs.withdrawalCounts[sourceOwnerKey]
		require.False(t, sourceCountExists)
		require.Equal(t, 2, rs.withdrawalCounts[siblingOwnerKey])
		require.False(t, rs.hasWithdrawalForSourceLocked(source))
		require.True(t, rs.hasWithdrawalForSourceLocked(sibling))
		rs.withdrawalMu.Unlock()
	})
}

// VALIDATES: mergePeerWithdrawals avoids copying when either input is empty,
// merges into the larger bucket when both are non-empty, and preserves src-wins
// collision semantics in every branch.
// PREVENTS: copying a 300k-route selected bucket into an empty queued bucket in
// sendBatchedWithdrawals, or reversing precedence when merging into the larger
// bucket.
func TestMergeWithdrawalEntriesPrecedenceAndOwnership(t *testing.T) {
	k1 := withdrawalKey{owner: 1, fam: family.IPv4Unicast, prefix: netip.MustParsePrefix("10.10.1.0/24")}
	k2 := withdrawalKey{owner: 1, fam: family.IPv4Unicast, prefix: netip.MustParsePrefix("10.10.2.0/24")}
	k3 := withdrawalKey{owner: 1, fam: family.IPv4Unicast, prefix: netip.MustParsePrefix("10.10.3.0/24")}

	empty := &peerWithdrawals{}
	src := peerWithdrawalsFromMap(map[withdrawalKey]withdrawalEntry{k1: {generation: 2}})
	got := mergePeerWithdrawals(empty, src)
	require.Same(t, src, got)

	dst := peerWithdrawalsFromMap(map[withdrawalKey]withdrawalEntry{k1: {generation: 1}})
	got = mergePeerWithdrawals(dst, nil)
	require.Same(t, dst, got)

	// src larger than dst: reuse src while letting src win on k1.
	k4 := withdrawalKey{owner: 1, fam: family.IPv4Unicast, prefix: netip.MustParsePrefix("10.10.4.0/24")}
	smallDst := peerWithdrawalsFromMap(map[withdrawalKey]withdrawalEntry{
		k1: {generation: 1},
		k2: {generation: 1},
	})
	largeSrc := peerWithdrawalsFromMap(map[withdrawalKey]withdrawalEntry{
		k1: {generation: 2},
		k3: {generation: 2},
		k4: {generation: 2},
	})
	got = mergePeerWithdrawals(smallDst, largeSrc)
	require.Same(t, largeSrc, got)
	require.Equal(t, 4, got.Len())
	e1, ok := got.Get(k1)
	require.True(t, ok)
	require.Equal(t, uint64(2), e1.generation, "src must win on collision when src is larger")
	e2, ok := got.Get(k2)
	require.True(t, ok)
	require.Equal(t, uint64(1), e2.generation)

	// dst larger than src: reuse dst while letting src win on k1.
	largeDst := peerWithdrawalsFromMap(map[withdrawalKey]withdrawalEntry{
		k1: {generation: 1},
		k2: {generation: 1},
		k3: {generation: 1},
	})
	smallSrc := peerWithdrawalsFromMap(map[withdrawalKey]withdrawalEntry{k1: {generation: 3}})
	got = mergePeerWithdrawals(largeDst, smallSrc)
	require.Same(t, largeDst, got)
	require.Equal(t, 3, got.Len())
	e1, ok = got.Get(k1)
	require.True(t, ok)
	require.Equal(t, uint64(3), e1.generation, "src must win on collision when dst is larger")
}

// VALIDATES: settleDepartureLocked builds deterministic batched departure
// commands once across all live targets, delivers identical batches to every
// target, retains only failed/unsent targets on error, and retries without
// losing owed routes or duplicating delivery to already-succeeded targets. The
// first target that is asked fails, and the others still get the departure. A
// settlement whose time is over asks no target and leaves no unknown outcome.
// PREVENTS: rebuilding and re-sorting departure commands per target peer,
// non-deterministic command order across families, losing owed routes on a
// transient target failure, or clients that keep dead routes because another
// client failed.
func TestSettleDepartureMultiTargetDeterministicAndRetry(t *testing.T) {
	const (
		sessionA = uint64(301)
		sessionB = uint64(302)
		sessionC = uint64(303)
	)
	rs := newTestRouteServer(t)

	var (
		mu       sync.Mutex
		failing  uint64 // the session of the first target that is asked
		failed   = true
		received = make(map[uint64][]string)
	)
	bridge := rpc.NewDirectBridge()
	pluginEnd, engineEnd := net.Pipe()
	t.Cleanup(func() { _ = engineEnd.Close() })
	p := sdk.NewWithConn("rs-departure-multi-target-test", rpc.NewBridgedConn(pluginEnd, bridge))
	t.Cleanup(func() { _ = p.Close() })
	bridge.SetDispatchNative(rsFixtureNativeOperation)
	bridge.SetDispatchRPC(func(_ context.Context, method string, raw json.RawMessage) (json.RawMessage, error) {
		if method != rpc.MethodUpdateRoute {
			return nil, fmt.Errorf("unexpected RPC method %s", method)
		}
		var input rpc.UpdateRouteInput
		if err := json.Unmarshal(raw, &input); err != nil {
			return nil, err
		}
		mu.Lock()
		if failing == 0 {
			failing = input.DestinationSession
		}
		shouldFail := input.DestinationSession == failing && failed
		if !shouldFail {
			received[input.DestinationSession] = append(received[input.DestinationSession], input.Command)
		}
		mu.Unlock()
		if shouldFail {
			return nil, errors.New("transient target error")
		}
		return json.RawMessage(`{"announced":0,"withdrawn":1}`), nil
	})
	bridge.SetDispatchCommand(func(context.Context, string) (*rpc.DispatchCommandOutput, error) {
		return &rpc.DispatchCommandOutput{Status: statusDone}, nil
	})
	bridge.SetReady()
	rs.plugin = p

	var released bool
	rs.sourceLeaseHook = func(_ context.Context, input rpc.SourceLeaseInput) error {
		if input.Action == rpc.SourceLeaseRelease {
			released = true
		}
		return nil
	}

	source := rsFixtureKey("192.0.2.20", 50, 500)
	targetA := rsFixtureKey("192.0.2.21", 51, 501)
	targetB := rsFixtureKey("192.0.2.22", 52, 502)
	targetC := rsFixtureKey("192.0.2.23", 53, 503)
	rsUp(rs, source, 300)
	rsUp(rs, targetA, sessionA)
	rsUp(rs, targetB, sessionB)
	rsUp(rs, targetC, sessionC)

	// Mark source as leased and down-pending with 505 IPv4 routes (2 batches) +
	// 2 IPv6 routes (1 batch) = 3 batched commands.
	rs.mu.Lock()
	actor := rs.peers[source]
	actor.Up = false
	actor.StateSeen = true
	actor.downPending = true
	actor.downGeneration = 12
	actor.sourceLease = true
	actor.sourceReceipt = 9001
	rs.mu.Unlock()

	addr := source.address.String()
	expectedEntries := make(map[withdrawalKey]withdrawalEntry, withdrawalBatchSize+7)
	rs.withdrawalMu.Lock()
	for i := range withdrawalBatchSize + 5 {
		prefix := netip.PrefixFrom(netip.AddrFrom4([4]byte{10, byte(i >> 8), byte(i), 0}), 24)
		wk := withdrawalKey{owner: source.owner, fam: family.IPv4Unicast, prefix: prefix}
		entry := withdrawalEntry{owner: source.owner, connectionID: source.connectionID}
		rs.setWithdrawalLocked(addr, wk, entry)
		entry.generation = 12
		expectedEntries[wk] = entry
	}
	for i := range 2 {
		prefix := netip.PrefixFrom(netip.AddrFrom16([16]byte{0x20, 0x01, 0x0d, 0xb8, 0, byte(i)}), 48)
		wk := withdrawalKey{owner: source.owner, fam: family.IPv6Unicast, prefix: prefix}
		entry := withdrawalEntry{owner: source.owner, connectionID: source.connectionID}
		rs.setWithdrawalLocked(addr, wk, entry)
		entry.generation = 12
		expectedEntries[wk] = entry
	}
	rs.withdrawalMu.Unlock()

	wantBuilt := buildDepartureCommands(expectedEntries)
	require.Len(t, wantBuilt, 3)
	wantCmds := make([]string, len(wantBuilt))
	for i, cmd := range wantBuilt {
		wantCmds[i] = cmd.command
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// A settlement whose time is over asks nobody and keeps every target owed.
	over, stop := context.WithCancel(ctx)
	stop()
	require.ErrorIs(t, rs.settlePendingDown(over, source), context.Canceled)
	mu.Lock()
	require.Zero(t, failing, "no target is asked after the end of the time")
	mu.Unlock()
	require.NoError(t, rs.unknownOutputFailure())
	rs.mu.RLock()
	require.NotNil(t, actor.departure)
	require.Len(t, actor.departure.targets, 3)
	rs.mu.RUnlock()

	// The next settlement fails on the first target and leaves its departure owed.
	err := rs.settlePendingDown(ctx, source)
	require.ErrorContains(t, err, "transient target error")
	require.False(t, released, "source lease must not release while a target stays owed")

	mu.Lock()
	for _, sess := range []uint64{sessionA, sessionB, sessionC} {
		if sess == failing {
			require.Empty(t, received[sess])
			continue
		}
		require.Equal(t, wantCmds, received[sess], "session %d must get the departure although another target failed", sess)
	}
	rs.mu.RLock()
	require.NotNil(t, actor.departure)
	require.Equal(t, withdrawalBatchSize+7, actor.departure.routes.Len())
	require.Len(t, actor.departure.targets, 1)
	for target, cause := range actor.departure.targets {
		require.Equal(t, failing, target.DestinationSession)
		require.Error(t, cause)
	}
	rs.mu.RUnlock()

	// Clear the transient error and retry settlement.
	failed = false
	mu.Unlock()

	require.NoError(t, rs.settleDeparture(ctx, source))
	require.True(t, released, "source lease must release once every target settles")

	rs.mu.RLock()
	require.Nil(t, actor.departure)
	rs.mu.RUnlock()

	mu.Lock()
	defer mu.Unlock()
	for _, sess := range []uint64{sessionA, sessionB, sessionC} {
		require.Equal(t, wantCmds, received[sess], "session %d must receive exact deterministic batches once", sess)
	}
}

// VALIDATES: sendDepartureRoutes builds deterministic grouped batches and
// delivers them to each target via updateRouteHook.
// PREVENTS: regressions in direct callers of sendDepartureRoutes.
func TestSendDepartureRoutesThinWrapper(t *testing.T) {
	rs := newTestRouteServer(t)
	source := rsFixtureKey("192.0.2.30", 60, 600)
	t1 := rsFixtureTarget("192.0.2.31", 61, 601)
	t2 := rsFixtureTarget("192.0.2.32", 62, 602)

	delivered := make(map[string][]string)
	rs.updateRouteHook = func(peer, cmd string) {
		delivered[peer] = append(delivered[peer], cmd)
	}

	v4b := withdrawalKey{owner: source.owner, fam: family.IPv4Unicast, prefix: netip.MustParsePrefix("10.20.2.0/24")}
	v4a := withdrawalKey{owner: source.owner, fam: family.IPv4Unicast, prefix: netip.MustParsePrefix("10.20.1.0/24")}
	v6a := withdrawalKey{owner: source.owner, fam: family.IPv6Unicast, prefix: netip.MustParsePrefix("2001:db8:1::/48")}
	entries := map[withdrawalKey]withdrawalEntry{
		v4b: {owner: source.owner, generation: 5},
		v4a: {owner: source.owner, generation: 5},
		v6a: {owner: source.owner, generation: 5},
	}

	require.NoError(t, rs.sendDepartureRoutes(context.Background(), source, entries, []rpc.ForwardTarget{t1, t2}))

	want := []string{
		"update text nlri del prefix 10.20.1.0/24 del prefix 10.20.2.0/24",
		"update text mp ipv6/unicast del prefix 2001:db8:1::/48",
	}
	require.Equal(t, want, delivered[t1.Destination])
	require.Equal(t, want, delivered[t2.Destination])
}
