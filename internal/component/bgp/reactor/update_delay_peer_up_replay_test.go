// Design: docs/architecture/behavior/peer-lifecycle.md -- startup convergence hold and peer-up replay
// RFC: standards/rfc/short/rfc4724.md -- Section 4.1 initial routing update deferral and End-of-RIB
// Related: update_delay.go -- updateDelayHold, holdInitialUpdateWithDelivery, runHeldInitialUpdates
// Related: peer_up_delivery.go -- Peer.startEstablishedSession

package reactor

import (
	"context"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestUpdateDelayPreservesPeerUpReplayWithoutDeadlock proves that when a peer
// establishes while the startup update-delay hold is armed:
//
//  1. Peer.startEstablishedSession starts BFD and returns immediately instead
//     of blocking the FSM callback / read loop behind a peer-up replay whose
//     initial-sync gate is held shut by update-delay.
//  2. Nothing is written to the wire while the hold is active.
//  3. Once the hold releases (via inbound End-of-RIB convergence), the
//     deferred peer-up notification runs alongside the initial sync, the joined
//     bound replay delivers the stored route well inside its deadline, and the
//     End-of-RIB marker follows the replayed route (RFC 4724 Section 4.1).
//
// VALIDATES: AC-23 (goroutine-waits-on-its-own-exit 2026-11-20).
func TestUpdateDelayPreservesPeerUpReplayWithoutDeadlock(t *testing.T) {
	f := newBoundRelayWireFixture(t, false)
	peer := f.target.peer
	session := peer.currentSession()
	r := f.target.api.r

	r.fwdPool.Stop()
	pool := newFwdPool(func(_ fwdKey, items []fwdItem) {
		for i := range items {
			if items[i].peer != nil {
				t.Error("the bound carrier escaped to the ordinary forwarding handler")
			}
		}
	}, fwdPoolConfig{chanSize: 8, idleTimeout: time.Minute})
	t.Cleanup(pool.Stop)
	r.fwdPool = pool
	pool.registerOutgoingPool(fwdKey{peerAddr: peer.settings.PeerKey()}, 4096)

	// Negotiate Graceful Restart with RestartState=false so update-delay waits
	// for peer's inbound IPv4 unicast End-of-RIB before releasing.
	localCaps := []capability.Capability{
		&capability.Multiprotocol{AFI: capability.AFIIPv4, SAFI: capability.SAFIUnicast},
		&capability.ASN4{ASN: peer.settings.LocalAS},
		&capability.GracefulRestart{RestartTime: 120},
	}
	remoteCaps := []capability.Capability{
		&capability.Multiprotocol{AFI: capability.AFIIPv4, SAFI: capability.SAFIUnicast},
		&capability.ASN4{ASN: peer.settings.PeerAS},
		&capability.GracefulRestart{
			RestartTime: 120,
			Families: []capability.GracefulRestartFamily{{
				AFI:  capability.AFIIPv4,
				SAFI: capability.SAFIUnicast,
			}},
		},
	}
	neg := capability.Negotiate(localCaps, remoteCaps, capability.PeerIdentity{
		LocalASN: peer.settings.LocalAS,
		PeerASN:  peer.settings.PeerAS,
	})
	session.mu.Lock()
	session.negotiated = neg
	session.mu.Unlock()
	peer.negotiated.Store(NewNegotiatedCapabilities(neg))

	clk := updateDelayClock()
	require.True(t, r.updateDelay.arm(t.Context(), clk,
		UpdateDelay{MaxDelay: 60 * time.Second}, []*Peer{peer}))

	var bfdStarted atomic.Bool
	peer.bfd.afterClaim = func() { bfdStarted.Store(true) }

	peer.enterEstablished(session)
	require.Equal(t, int32(1), session.sendingInitialRoutes.Load())
	require.True(t, session.initialSyncEOROwed.Load())

	sender, err := f.target.owner.Sender().WithDestination(peer.sourceOwner, session.initialReplay.Load())
	require.NoError(t, err)
	route := f.route
	route.InitialUpdate = true

	const replayDeadline = 4 * time.Second
	var (
		mu             sync.Mutex
		handled        bool
		bfdBeforeRelay bool
		relayErr       error
		relayElapsed   time.Duration
		wireAtReturn   []byte
	)
	replayDone := make(chan struct{})
	r.addPeerObserver(peerUpReplayConsumer{up: func() {
		defer close(replayDone)
		ctx, cancel := context.WithTimeout(t.Context(), replayDeadline)
		defer cancel()
		began := time.Now()
		err := f.target.api.RelayStoredRouteBound(ctx, peer.settings.Address, []rpc.StoredRoute{route}, sender, f.target.owner)
		elapsed := time.Since(began)
		written := f.target.conn.written()

		mu.Lock()
		handled = true
		bfdBeforeRelay = bfdStarted.Load()
		relayErr = err
		relayElapsed = elapsed
		wireAtReturn = written
		mu.Unlock()
	}})
	t.Cleanup(func() {
		if session.initialSyncStart.Load() != syncLatchStarted {
			return
		}
		select {
		case <-session.initialSyncDone:
		case <-time.After(10 * time.Second):
			t.Error("the session's initial sync never returned")
		}
	})

	// Step 1: startEstablishedSession MUST return immediately while held
	// (no deadlock against the closed gate and no 30s replay timeout).
	estStart := time.Now()
	peer.startEstablishedSession(session)
	require.Less(t, time.Since(estStart), replayDeadline/2,
		"startEstablishedSession must return immediately while update-delay holds the session")
	require.True(t, bfdStarted.Load(), "BFD client must start even while update-delay holds routes")
	require.True(t, updateDelayHolding(r), "update-delay must remain armed until inbound End-of-RIB")
	require.Equal(t, syncLatchNotStarted, session.initialSyncStart.Load(),
		"initial sync must not start while held")
	require.Empty(t, f.target.conn.written(), "nothing may be written while update-delay holds the session")
	mu.Lock()
	require.False(t, handled, "peer-up replay must wait for update-delay release rather than time out")
	mu.Unlock()

	// Step 2: peer's inbound End-of-RIB arrives and releases the hold.
	peer.updateDelayEndOfRIB(family.IPv4Unicast)
	require.False(t, updateDelayHolding(r), "inbound End-of-RIB must release update-delay")
	require.Equal(t, updateDelayConverged.String(), updateDelayReason(r))

	// Step 3: deferred peer-up replay completes cleanly and precedes End-of-RIB.
	select {
	case <-replayDone:
	case <-time.After(5 * time.Second):
		t.Fatal("deferred peer-up replay did not run after update-delay release")
	}

	mu.Lock()
	gotHandled := handled
	gotBFD := bfdBeforeRelay
	gotErr := relayErr
	gotElapsed := relayElapsed
	gotAtReturn := wireAtReturn
	mu.Unlock()

	require.True(t, gotHandled)
	require.True(t, gotBFD)
	require.NoError(t, gotErr, "peer-up replay must succeed after update-delay release")
	require.Less(t, gotElapsed, replayDeadline/2)

	atReturn := updateBodies(t, gotAtReturn)
	require.Len(t, atReturn, 1, "the replayed stored route must be on the wire before End-of-RIB")
	wantPrefix := []netip.Prefix{netip.MustParsePrefix("198.18.7.0/24")}
	require.Equal(t, wantPrefix, updatePrefixes(t, atReturn[0], false))

	select {
	case <-session.initialSyncDone:
	case <-time.After(10 * time.Second):
		t.Fatal("initial sync did not finish after deferred peer-up delivery returned")
	}

	bodies := updateBodies(t, f.target.conn.written())
	require.Len(t, bodies, 2, "the replayed route, then one End-of-RIB for IPv4 unicast")
	assert.Equal(t, wantPrefix, updatePrefixes(t, bodies[0], false))
	assert.Equal(t, eorWire(family.IPv4Unicast)[19:], bodies[1], "End-of-RIB must follow the replayed route")
	assert.False(t, peer.initialSyncInProgress())
	assert.False(t, session.initialSyncEOROwed.Load())
}

// TestUpdateDelayDroppedHeldPeerSkipsDeferredPeerUp verifies that if a held
// peer drops before update-delay releases, releasing the hold does not invoke
// its deferred peer-up notification or start its ended session's initial sync.
func TestUpdateDelayDroppedHeldPeerSkipsDeferredPeerUp(t *testing.T) {
	r := &Reactor{}
	clk := updateDelayClock()
	held := updateDelayGRPeer(r, 1)
	never := updateDelayGRPeer(r, 1)
	require.True(t, r.updateDelay.arm(t.Context(), clk,
		UpdateDelay{MaxDelay: 30 * time.Second}, []*Peer{held, never}))

	var upCount atomic.Int32
	r.addPeerObserver(peerUpReplayConsumer{up: func() { upCount.Add(1) }})

	session := held.testInitialSync()
	held.startEstablishedSession(session)
	require.True(t, updateDelayHolding(r))
	require.Zero(t, upCount.Load())

	// Session drops before the hold releases.
	held.updateDelayPeerDown()
	session.endInitialSync()

	clk.Add(30 * time.Second)
	require.False(t, updateDelayHolding(r))
	require.Never(t, func() bool { return upCount.Load() > 0 }, 50*time.Millisecond, time.Millisecond,
		"dropped held session must never trigger deferred peer-up notification")
	require.Equal(t, int32(1), session.sendingInitialRoutes.Load())
}
