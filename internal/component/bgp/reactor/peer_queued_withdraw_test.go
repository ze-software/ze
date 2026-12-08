// Design: docs/architecture/update-building.md -- the initial sync drains the withdrawals queued for its session
// Related: peer_queued_withdraw.go -- queueWithdrawBatch, queuedWithdrawalRunLocked and sendQueuedWithdrawalRun, the framing these tests pin
// Related: peer_queued_announce_test.go -- the announcement twins of these tests
// Related: reactor_api_batch_gate_test.go -- drainBetweenContext, wirePrefixes and requireGateSettled

package reactor

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
)

// queuedWithdrawalOf is a withdraw command of nlris, IPv4 unicast, as
// queueWithdrawForPeer hands it to the peer.
func queuedWithdrawalOf(nlris ...nlri.NLRI) *queuedWithdrawal {
	return &queuedWithdrawal{adapter: &reactorAPIAdapter{}, batch: bgptypes.NLRIBatch{Family: family.IPv4Unicast, NLRIs: nlris}}
}

// queueOneWithdrawal queues a withdraw command of n alone and answers the
// queue's error, for the tests that check the queue's refusals.
func queueOneWithdrawal(peer *Peer, n nlri.NLRI) error {
	_, err := peer.queueWithdrawBatch(queuedWithdrawalOf(n))
	return err
}

// gateRailWithdrawal is gateRailBatch for the given prefixes.
func gateRailWithdrawal(prefixes ...netip.Prefix) bgptypes.NLRIBatch {
	batch := gateRailBatch()
	batch.NLRIs = batch.NLRIs[:0]
	for _, prefix := range prefixes {
		batch.NLRIs = append(batch.NLRIs, nlri.NewINET(family.IPv4Unicast, prefix, 0, false))
	}
	return batch
}

// announcedThenGated announces prefixes to a fresh peer with the gate open, so
// the session has advertised them and their withdrawal is not withheld
// (splitOnAdvertised), then closes the gate as an initial sync does. It
// answers the peer, its adapter, its connection and how many octets the
// announcement wrote.
func announcedThenGated(t *testing.T, leaf string, prefixes []netip.Prefix) (*Peer, *reactorAPIAdapter, *recordingConn, int) {
	t.Helper()
	peer, conn := newGroupUpdatesPeer(t, "10.0.0.2", leaf)
	adapter := groupUpdatesReactor([]*Peer{peer}, false)
	require.NoError(t, adapter.AnnounceNLRIBatch(t.Context(), selector.All(), gateRailWithdrawal(prefixes...), plugin.OperatorSender()))
	announced := len(conn.written())
	require.NotZero(t, announced, "the announce MUST reach the wire before the withdrawal")
	peer.testInitialSync().sendingInitialRoutes.Store(1)
	require.True(t, peer.shouldQueue(), "the rail reads the gate closed while the sync is owed")
	return peer, adapter, conn, announced
}

// TestQueuedWithdrawCommandLeavesAsOneUpdate checks that a withdraw command
// queued while the initial sync runs reaches the wire framed as the direct
// write frames it.
//
// VALIDATES: three withdrawals of one command, queued through the withdraw
// rail while the gate is closed, leave the final drain as ONE UPDATE carrying
// the three prefixes in order; with `group-updates false` they leave as three
// UPDATEs of one prefix each, in order.
// PREVENTS: one UPDATE per queued withdrawal, which made a withdraw command's
// framing depend on whether it arrived before or after the sync ended.
func TestQueuedWithdrawCommandLeavesAsOneUpdate(t *testing.T) {
	for _, tc := range []struct {
		leaf    string
		updates int
	}{
		{leaf: "absent", updates: 1},
		{leaf: "false", updates: len(gateRailPrefixes)},
	} {
		t.Run("group-updates-"+tc.leaf, func(t *testing.T) {
			peer, adapter, conn, announced := announcedThenGated(t, tc.leaf, gateRailPrefixes)
			require.NoError(t, adapter.WithdrawNLRIBatch(t.Context(), selector.All(), gateRailBatch(), plugin.OperatorSender()))
			require.Len(t, conn.written(), announced, "the withdraw command is queued while the gate is closed")

			require.False(t, peer.drainAndCloseQueueGate(peer.testInitialSync(), peer.addrString, message.MaxMsgLen))
			require.Len(t, updateBodies(t, conn.written()[announced:]), tc.updates,
				"the drain frames the command as the direct write does for this peer")
			require.Equal(t, gateRailPrefixes, wirePrefixes(t, conn.written()[announced:], true),
				"the withdrawals leave in the order the command named them")
			requireGateSettled(t, peer)
		})
	}
}

// TestQueuedWithdrawCommandNotSplitByDrain drives the withdraw rail with the
// session's gate closed and runs the final drain at the rail's first context
// read that finds anything queued (drainBetweenContext). Before the command was
// queued under one p.mu hold, that read came between two of its NLRIs: the
// drain took the first alone and the rest left directly in a second UPDATE.
//
// VALIDATES: the drain finds the whole command queued and sends it as ONE
// UPDATE withdrawing the three prefixes in order, and leaves nothing parked.
// PREVENTS: a drain that observes part of a withdraw command and splits its
// framing.
func TestQueuedWithdrawCommandNotSplitByDrain(t *testing.T) {
	peer, adapter, conn, announced := announcedThenGated(t, "absent", gateRailPrefixes)

	ctx := &drainBetweenContext{Context: t.Context(), peer: peer}
	require.NoError(t, adapter.WithdrawNLRIBatch(ctx, selector.All(), gateRailBatch(), plugin.OperatorSender()))
	require.True(t, ctx.drained, "the drain MUST run once the rail queued the command")

	bodies := updateBodies(t, conn.written()[announced:])
	require.Len(t, bodies, 1, "the command MUST leave in one UPDATE")
	require.Equal(t, gateRailPrefixes, updatePrefixes(t, bodies[0], true), "the UPDATE withdraws the command's prefixes in order")
	requireGateSettled(t, peer)
}

// TestQueuedWithdrawalOrderAcrossAnnounces checks that a run never crosses an
// announcement queued between two withdraw commands.
//
// VALIDATES: a withdraw command of two prefixes, an announce command of one and
// a withdraw command of two, queued in that order while the gate is closed,
// leave the final drain as three UPDATEs in queue order, each carrying exactly
// its own command's prefixes.
// PREVENTS: a withdrawal that overtakes the announcement it follows, or a run
// that joins two commands.
func TestQueuedWithdrawalOrderAcrossAnnounces(t *testing.T) {
	first := []netip.Prefix{netip.MustParsePrefix("10.40.0.0/24"), netip.MustParsePrefix("10.40.1.0/24")}
	middle := []netip.Prefix{netip.MustParsePrefix("10.40.2.0/24")}
	last := []netip.Prefix{netip.MustParsePrefix("10.40.3.0/24"), netip.MustParsePrefix("10.40.4.0/24")}
	peer, adapter, conn, announced := announcedThenGated(t, "absent", append(append([]netip.Prefix{}, first...), last...))

	require.NoError(t, adapter.WithdrawNLRIBatch(t.Context(), selector.All(), gateRailWithdrawal(first...), plugin.OperatorSender()))
	require.NoError(t, adapter.AnnounceNLRIBatch(t.Context(), selector.All(), gateRailWithdrawal(middle...), plugin.OperatorSender()))
	require.NoError(t, adapter.WithdrawNLRIBatch(t.Context(), selector.All(), gateRailWithdrawal(last...), plugin.OperatorSender()))
	require.Len(t, conn.written(), announced, "every command is queued while the gate is closed")

	require.False(t, peer.drainAndCloseQueueGate(peer.testInitialSync(), peer.addrString, message.MaxMsgLen))
	bodies := updateBodies(t, conn.written()[announced:])
	require.Len(t, bodies, 3, "each command leaves in one UPDATE of its own")
	require.Equal(t, first, updatePrefixes(t, bodies[0], true), "the first withdraw command leaves first, whole")
	require.Empty(t, updatePrefixes(t, bodies[0], false), "the first UPDATE announces nothing")
	require.Equal(t, middle, updatePrefixes(t, bodies[1], false), "the announcement keeps its place between the two")
	require.Empty(t, updatePrefixes(t, bodies[1], true), "the announcement withdraws nothing")
	require.Equal(t, last, updatePrefixes(t, bodies[2], true), "the second withdraw command leaves last, whole")
	requireGateSettled(t, peer)
}

// TestQueueWithdrawBatchGateAndCap checks the two reads queueWithdrawBatch
// makes once for a whole command.
//
// VALIDATES: an open gate queues none of the command and answers
// errQueueGateOpen with zero queued; a queue with room for two of three NLRIs
// takes the first two, in order, under one batch number, and answers
// ErrOpQueueFull with two queued.
// PREVENTS: a withdraw command split between the queue and the direct write,
// and a cap refusal that misreports how many withdrawals were queued.
func TestQueueWithdrawBatchGateAndCap(t *testing.T) {
	command := gateRailBatch()

	open := NewPeer(NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65000, 65001, 0x01010101))
	open.state.Store(int32(PeerStateEstablished))
	queued, err := open.queueWithdrawBatch(queuedWithdrawalOf(command.NLRIs...))
	require.ErrorIs(t, err, errQueueGateOpen, "an Established peer with no sync owed has its gate open")
	require.Zero(t, queued, "an open gate queues none of the command")
	require.Empty(t, open.opQueue, "nothing is parked behind an open gate")

	full := NewPeer(NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65000, 65001, 0x01010101))
	full.opQueueMax = 2
	queued, err = full.queueWithdrawBatch(queuedWithdrawalOf(command.NLRIs...))
	require.ErrorIs(t, err, ErrOpQueueFull)
	require.Equal(t, 2, queued, "the queue takes the NLRIs that fit")
	full.mu.Lock()
	defer full.mu.Unlock()
	require.Len(t, full.opQueue, 2)
	require.NotZero(t, full.opQueue[0].Batch, "a command's withdrawals carry a batch number")
	require.Equal(t, full.opQueue[0].Batch, full.opQueue[1].Batch, "one command, one batch number")
	require.Equal(t, gateRailPrefixes[0].String(), full.opQueue[0].withdrawnNLRI().String(), "the first NLRI is queued first")
	require.Equal(t, gateRailPrefixes[1].String(), full.opQueue[1].withdrawnNLRI().String(), "then the second")
}

// TestQueuedWithdrawalRunBoundaries checks where a withdrawal run ends, on the
// queue alone.
//
// VALIDATES: a run takes the withdrawals of the same command that follow
// without a gap, ends at an announcement and at another command, holds one
// withdrawal for a peer that does not group updates, and ends before the NLRI
// that would pass the NLRI build buffer.
// PREVENTS: a run that reorders a command's withdrawals around another
// caller's operation, joins two commands, or outgrows the one build buffer.
func TestQueuedWithdrawalRunBoundaries(t *testing.T) {
	routes := make([]nlri.NLRI, 0, 4)
	for index := range 4 {
		routes = append(routes, queuedRunRoute(index).NLRI())
	}
	one, two := queuedWithdrawalOf(routes[:2]...), queuedWithdrawalOf(routes[2:]...)
	withdraw := func(command *queuedWithdrawal, index int, batch uint64) peerOp {
		return peerOp{Type: PeerOpWithdraw, Withdrawal: command, Index: index, Batch: batch}
	}
	peer := NewPeer(NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65000, 65001, 0x01010101))

	peer.mu.Lock()
	defer peer.mu.Unlock()
	peer.opQueue = []peerOp{
		withdraw(one, 0, 1),
		withdraw(one, 1, 1),
		{Type: PeerOpAnnounce, Route: queuedRunRoute(9)},
		withdraw(two, 0, 2),
		withdraw(two, 1, 2),
		withdraw(one, 0, 3),
	}
	require.Equal(t, 2, peer.queuedWithdrawalRunLocked(0, false, queuedBuildOctets), "the run holds the command's two withdrawals and ends at the announcement")
	require.Equal(t, 1, peer.queuedWithdrawalRunLocked(1, false, queuedBuildOctets), "a run from inside a command takes the rest of it")
	require.Equal(t, 2, peer.queuedWithdrawalRunLocked(3, false, queuedBuildOctets), "the second command ends at the first withdrawal of another batch")
	require.Equal(t, 1, peer.queuedWithdrawalRunLocked(5, false, queuedBuildOctets), "a run ends with the queue")

	peer.settings.GroupUpdates = false
	require.Equal(t, 1, peer.queuedWithdrawalRunLocked(0, false, queuedBuildOctets), "a peer that does not group updates is sent every withdrawal alone")
	peer.settings.GroupUpdates = true

	// A /32 is five octets on the wire, so a 4096-octet NLRI buffer holds 819.
	const fits = queuedBuildOctets / 5
	many := make([]nlri.NLRI, 0, fits+50)
	for index := range fits + 50 {
		many = append(many, queuedRunRoute(index).NLRI())
	}
	command := queuedWithdrawalOf(many...)
	peer.opQueue = peer.opQueue[:0]
	for index := range many {
		peer.opQueue = append(peer.opQueue, withdraw(command, index, 4))
	}
	require.Equal(t, fits, peer.queuedWithdrawalRunLocked(0, false, queuedBuildOctets),
		"the run ends before the NLRI that would pass the NLRI build buffer")
}

// TestQueuedWithdrawalRunHalvesWhenMPUnreachOverflows checks the fallback of an
// IPv6 unicast run whose NLRIs fit the NLRI buffer while the MP_UNREACH_NLRI
// carrying them does not fit the attribute buffer: 455 /64 withdrawals are 4095
// octets of NLRI, and seven octets of attribute header and AFI/SAFI push the
// attribute past 4096.
//
// VALIDATES: the build keeps half the run, which then fits, carries those
// withdrawals in order, and logs no refusal.
// PREVENTS: a run dropped whole, or logged as not sent, when only its length
// overflowed the attribute buffer.
func TestQueuedWithdrawalRunHalvesWhenMPUnreachOverflows(t *testing.T) {
	routesLog := captureRoutesLog(t)
	const total = 455
	nlris := make([]nlri.NLRI, 0, total)
	for index := range total {
		addr := netip.AddrFrom16([16]byte{0x20, 0x01, 0x0d, 0xb8, 6: byte(index >> 8), 7: byte(index)})
		nlris = append(nlris, nlri.NewINET(family.IPv6Unicast, netip.PrefixFrom(addr, 64), 0, false))
	}
	command := &queuedWithdrawal{adapter: &reactorAPIAdapter{}, batch: bgptypes.NLRIBatch{Family: family.IPv6Unicast, NLRIs: nlris}}
	unit := command.batch

	update := command.buildRun(make([]byte, queuedBuildOctets), make([]byte, queuedBuildOctets), &unit, announceFacts{})
	require.NotNil(t, update, "the halved run fits the attribute buffer")
	require.Len(t, unit.NLRIs, total/2, "the run was halved once")
	require.Equal(t, nlris[:total/2], unit.NLRIs, "the build keeps the first half, in order")
	require.Empty(t, routesLog.String(), "a run that left in a smaller build is not a withdrawal refused")
}

// TestSentNLRICount checks how a failed split's written octets map to the
// withdrawals they carried.
//
// VALIDATES: octets ending on an NLRI boundary count the NLRIs before it;
// octets ending inside an NLRI, past the run, or covering the whole run answer
// 0, so the drain charges the whole run.
// PREVENTS: a failed send charging withdrawals that reached the wire, or
// naming a withdrawal the split never cut at.
func TestSentNLRICount(t *testing.T) {
	nlris := []nlri.NLRI{queuedRunRoute(0).NLRI(), queuedRunRoute(1).NLRI(), queuedRunRoute(2).NLRI()}
	require.Equal(t, 0, sentNLRICount(nlris, 0, false), "nothing written")
	require.Equal(t, 1, sentNLRICount(nlris, 5, false), "one /32 written")
	require.Equal(t, 2, sentNLRICount(nlris, 10, false), "two /32 written")
	require.Equal(t, 0, sentNLRICount(nlris, 7, false), "a chunk that ends inside an NLRI is not told apart")
	require.Equal(t, 0, sentNLRICount(nlris, 15, false), "every NLRI written: the failed chunk carried none of the run")
	require.Equal(t, 1, sentNLRICount(nlris, 9, true), "with ADD-PATH a /32 is nine octets")
}
