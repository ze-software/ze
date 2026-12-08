// Design: docs/architecture/core-design.md -- reactor peer opQueue and the initial-sync gate.
// Related: reactor_api_batch.go -- AnnounceNLRIBatch, WithdrawNLRIBatch, queueAnnounceForPeer, queueWithdrawForPeer.
// Related: peer_queue_gate_test.go -- the peer-level refusal these rails act on.
// Overview: group_updates_framing_test.go -- the harness these tests borrow.
//
// TestQueueRefusedAfterGateOpens proves the queue refuses once the initial
// sync's final drain has opened the gate. It cannot see what the batch rails do
// with that refusal: a rail that dropped the refused NLRIs would leave it green.
// These tests drive the rails through the refusal and read the peer's wire.
package reactor

import (
	"context"
	"net/netip"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
)

// gateRailPrefixes is the batch both rails send. Three NLRIs tell a rail that
// sent the whole refused command apart from one that sent part of it, or none.
var gateRailPrefixes = []netip.Prefix{
	netip.MustParsePrefix("10.20.0.0/24"),
	netip.MustParsePrefix("10.20.1.0/24"),
	netip.MustParsePrefix("10.20.2.0/24"),
}

// drainBetweenContext is the seam that replays the interleaving inside one rail
// call. The first Err that finds an operation already queued runs the initial
// sync's final drain there. Both rails queue a whole command under one hold
// (Peer.queueAnnounceBatch, Peer.queueWithdrawBatch), so that Err comes after
// the command is queued, and the drain sends it whole. Err answers nil
// throughout, so the rail never stops on the context. Not safe for concurrent
// use: the rail calls it from one goroutine.
type drainBetweenContext struct {
	context.Context
	peer    *Peer
	drained bool
}

func (c *drainBetweenContext) Err() error {
	if c.drained {
		return nil
	}
	c.peer.mu.RLock()
	queued := len(c.peer.opQueue)
	c.peer.mu.RUnlock()
	if queued == 0 {
		return nil
	}
	c.drained = true
	c.peer.drainAndCloseQueueGate(c.peer.testInitialSync(), c.peer.addrString, message.MaxMsgLen)
	return nil
}

// drainAtContext is the seam that opens the gate between a rail's shouldQueue
// read and its queueing: it runs the initial sync's final drain at the first
// Err made by the function named at, which is the rail's context read just
// before it queues (queueAnnounceForPeerWithFallback, queueWithdrawForPeer).
// The queue is still empty there, so the drain sends nothing and opens the
// gate, and the queueing meets errQueueGateOpen. queuedAtDrain records what
// the queue held when the drain ran. Err answers nil throughout. Not safe for
// concurrent use: the rail calls it from one goroutine.
type drainAtContext struct {
	context.Context
	peer          *Peer
	at            string
	drained       bool
	queuedAtDrain int
}

func (c *drainAtContext) Err() error {
	if c.drained {
		return nil
	}
	if !errCalledFrom(c.at) {
		return nil
	}
	c.peer.mu.RLock()
	c.queuedAtDrain = len(c.peer.opQueue)
	c.peer.mu.RUnlock()
	c.drained = true
	c.peer.drainAndCloseQueueGate(c.peer.testInitialSync(), c.peer.addrString, message.MaxMsgLen)
	return nil
}

// errCalledFrom reports whether the function that called the Err method on
// the stack is the one named. It skips the Err frames and reads the first
// frame after them, inlined frames included (runtime.CallersFrames).
func errCalledFrom(name string) bool {
	var pcs [16]uintptr
	frames := runtime.CallersFrames(pcs[:runtime.Callers(2, pcs[:])])
	for {
		frame, more := frames.Next()
		if !strings.HasSuffix(frame.Function, ".Err") {
			return strings.HasSuffix(frame.Function, "."+name)
		}
		if !more {
			return false
		}
	}
}

// gateRailBatch is the three-prefix IPv4 unicast batch under test.
func gateRailBatch() bgptypes.NLRIBatch {
	nlris := make([]nlri.NLRI, 0, len(gateRailPrefixes))
	for _, prefix := range gateRailPrefixes {
		nlris = append(nlris, nlri.NewINET(family.IPv4Unicast, prefix, 0, false))
	}
	return bgptypes.NLRIBatch{
		Family:  family.IPv4Unicast,
		NLRIs:   nlris,
		NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("1.1.1.1")),
	}
}

// wirePrefixes reads, in wire order, the prefixes every UPDATE in stream carries
// in its NLRI section, or in its Withdrawn Routes field when withdrawn is true.
func wirePrefixes(t *testing.T, stream []byte, withdrawn bool) []netip.Prefix {
	t.Helper()
	var prefixes []netip.Prefix
	for _, body := range updateBodies(t, stream) {
		prefixes = append(prefixes, updatePrefixes(t, body, withdrawn)...)
	}
	return prefixes
}

// requireGateSettled checks the state the refusal MUST leave: nothing parked
// behind the finished drain, and the gate open for the next operation.
func requireGateSettled(t *testing.T, peer *Peer) {
	t.Helper()
	peer.mu.RLock()
	parked := len(peer.opQueue)
	peer.mu.RUnlock()
	require.Zero(t, parked, "no operation may be parked behind a finished drain")
	require.False(t, peer.shouldQueue(), "the gate stays open after the final drain")
}

// TestAnnounceBatchSendsRefusedAfterGateOpens drives AnnounceNLRIBatch with the
// gate closed when the rail reads shouldQueue, and opens it at the rail's
// context read just before it queues (drainAtContext), while the queue is
// still empty. The queue then refuses the whole command with errQueueGateOpen,
// and the rail MUST send all of it directly. The assertion reads the peer's
// connection, so a rail that counted the batch as accepted and dropped the
// refused NLRIs goes red. Both settings of update groups run, because the
// refused command takes the group path when groups are on.
//
// VALIDATES: the announce rail sends the whole command directly after the
// queue refused it, in order and in one UPDATE, and nothing stays parked.
// PREVENTS: a route counted as accepted that the peer never receives.
func TestAnnounceBatchSendsRefusedAfterGateOpens(t *testing.T) {
	for _, groups := range []bool{false, true} {
		name := "groups-off"
		if groups {
			name = "groups-on"
		}
		t.Run(name, func(t *testing.T) {
			peer, conn := newGroupUpdatesPeer(t, "10.0.0.2", "absent")
			adapter := groupUpdatesReactor([]*Peer{peer}, groups)
			peer.testInitialSync().sendingInitialRoutes.Store(1)
			require.True(t, peer.shouldQueue(), "the rail reads the gate closed while the sync is owed")

			ctx := &drainAtContext{Context: t.Context(), peer: peer, at: "queueAnnounceForPeerWithFallback"}
			require.NoError(t, adapter.AnnounceNLRIBatch(ctx, selector.All(), gateRailBatch(), plugin.OperatorSender()))
			require.True(t, ctx.drained, "the drain MUST run at the rail's context read before it queues")
			require.Zero(t, ctx.queuedAtDrain, "the drain MUST find the queue empty, so the queue refuses the whole command")

			require.Len(t, updateBodies(t, conn.written()), 1, "the direct write frames the command in one UPDATE")
			require.Equal(t, gateRailPrefixes, wirePrefixes(t, conn.written(), false),
				"every prefix the queue refused goes out directly, in order")
			requireGateSettled(t, peer)
		})
	}
}

// TestWithdrawBatchSendsRefusedAfterGateOpens is the withdraw rail's twin. The
// prefixes are first announced with the gate open, so the session has advertised
// a route and the withdrawal is not withheld (splitOnAdvertised). The gate then
// closes, and WithdrawNLRIBatch runs through the same interleaving: the drain
// runs at the rail's context read just before it queues (drainAtContext), the
// queue refuses the whole command, and the rail MUST send all of it directly.
//
// VALIDATES: the withdraw rail sends the whole command directly after the queue
// refused it, in order and in one UPDATE, and nothing stays parked.
// PREVENTS: a withdrawal reported done while the peer keeps the route.
func TestWithdrawBatchSendsRefusedAfterGateOpens(t *testing.T) {
	for _, groups := range []bool{false, true} {
		name := "groups-off"
		if groups {
			name = "groups-on"
		}
		t.Run(name, func(t *testing.T) {
			peer, conn := newGroupUpdatesPeer(t, "10.0.0.2", "absent")
			adapter := groupUpdatesReactor([]*Peer{peer}, groups)
			require.False(t, peer.shouldQueue(), "the announce goes out directly")
			require.NoError(t, adapter.AnnounceNLRIBatch(t.Context(), selector.All(), gateRailBatch(), plugin.OperatorSender()))
			announced := len(conn.written())
			require.NotZero(t, announced, "the announce MUST reach the wire before the withdrawal")

			peer.testInitialSync().sendingInitialRoutes.Store(1)
			require.True(t, peer.shouldQueue(), "the rail reads the gate closed while the sync is owed")

			ctx := &drainAtContext{Context: t.Context(), peer: peer, at: "queueWithdrawForPeer"}
			require.NoError(t, adapter.WithdrawNLRIBatch(ctx, selector.All(), gateRailBatch(), plugin.OperatorSender()))
			require.True(t, ctx.drained, "the drain MUST run at the rail's context read before it queues")
			require.Zero(t, ctx.queuedAtDrain, "the drain MUST find the queue empty, so the queue refuses the whole command")

			require.Len(t, updateBodies(t, conn.written()[announced:]), 1, "the direct write frames the command in one UPDATE")
			require.Equal(t, gateRailPrefixes, wirePrefixes(t, conn.written()[announced:], true),
				"every withdrawal the queue refused goes out directly, in order")
			requireGateSettled(t, peer)
		})
	}
}
