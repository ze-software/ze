// Design: docs/architecture/core-design.md — reactor shutdown sealing
// Related: reactor.go — Reactor.stop seal order
// Related: incoming_candidate.go — collision candidate publication seal
// Related: rfc4271_shutdown_notify_test.go — shutdown notification tests
//
// VALIDATES: once Reactor.Stop or Reactor.StopForRestart begins, no inbound
// accept (including the collision-candidate rail on an Established peer) or
// reconnect opens a new session, and concurrent accepts/reconnects exit cleanly
// under -race.
// PREVENTS: an inbound connection already accepted by a listener before stop
// entering handlePendingCollision during shutdownNotifyBudget and sending an
// unnotified BGP OPEN on a fresh Session.

package reactor

import (
	"context"
	"net"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
)

const (
	shutdownSealNet      = "tcp"
	shutdownSealAddr     = "127.0.0.1"
	shutdownSealLoopback = "127.0.0.1:0"
)

// TestReactorStopSealsIncomingCollisionCandidate proves that once Reactor.Stop
// or Reactor.StopForRestart marks a peer stopping, an already-accepted inbound
// connection arriving on an Established peer does not spawn a collision
// candidate or put an OPEN on the wire during shutdownNotifyBudget.
func TestReactorStopSealsIncomingCollisionCandidate(t *testing.T) {
	for _, tc := range []struct {
		name string
		stop func(*Reactor)
	}{
		{"shutdown", (*Reactor).Stop},
		{"restart", (*Reactor).StopForRestart},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := New(&Config{ListenAddr: shutdownSealLoopback, Standalone: true})
			require.NoError(t, r.Start())

			// Unreadable Established session holds Stop open for shutdownNotifyBudget
			// on the notify path and leaves SessionState == StateEstablished so
			// acceptOrReject enters the collision branch.
			session, _ := shutdownTestSession(t, fsm.StateEstablished)
			addr := netip.MustParseAddr(shutdownSealAddr)
			settings := NewPeerSettings(addr, 65001, 65002, 0x01020304)
			settings.Connection = ConnectionPassive
			peer := NewPeer(settings)
			peer.mu.Lock()
			peer.session = session
			peer.mu.Unlock()

			r.mu.Lock()
			r.peers[settings.PeerKey()] = peer
			r.mu.Unlock()

			stopped := make(chan struct{})
			go func() {
				defer close(stopped)
				tc.stop(r)
			}()

			require.Eventually(t, func() bool {
				return peer.stopping.Load()
			}, 5*time.Second, time.Millisecond, "stop never marked the peer stopping")

			ln, err := (&net.ListenConfig{}).Listen(context.Background(), shutdownSealNet, shutdownSealLoopback)
			require.NoError(t, err)
			t.Cleanup(func() { _ = ln.Close() })

			dialed := make(chan net.Conn, 1)
			go func() {
				dialCtx, dialCancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer dialCancel()
				far, dialErr := (&net.Dialer{}).DialContext(dialCtx, shutdownSealNet, ln.Addr().String())
				if dialErr != nil {
					close(dialed)
					return
				}
				dialed <- far
			}()

			accepted, acceptErr := ln.Accept()
			require.NoError(t, acceptErr)
			far, ok := <-dialed
			require.True(t, ok, "dial failed")
			t.Cleanup(func() { _ = far.Close() })

			r.handleConnection(accepted)

			require.NoError(t, far.SetReadDeadline(time.Now().Add(250*time.Millisecond)))
			buf := make([]byte, 4096)
			n, _ := far.Read(buf)
			require.Zero(t, n,
				"a stopping peer put %d octets on a late inbound collision connection", n)
			require.False(t, peer.hasPendingConnection(),
				"a stopping peer admitted a pending collision candidate")

			<-stopped
			waitCtx, waitCancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer waitCancel()
			_ = r.Wait(waitCtx)
		})
	}
}

// TestPeerSealSessionSealsPendingIncomingCandidate pins the lock-paired seam
// between handlePendingCollision publishing peer.pending and Peer.sealSession:
// a candidate already in peer.pending is sealed so Accept refuses it without
// sending an OPEN.
func TestPeerSealSessionSealsPendingIncomingCandidate(t *testing.T) {
	settings := NewPeerSettings(netip.MustParseAddr(shutdownSealAddr), 65001, 65002, 0x01020304)
	settings.Connection = ConnectionPassive
	peer := NewPeer(settings)

	candidateSession := NewSession(settings)
	require.NoError(t, candidateSession.Start())
	t.Cleanup(candidateSession.closeConn)

	near, far := net.Pipe()
	t.Cleanup(func() {
		_ = near.Close()
		_ = far.Close()
	})

	candidate := &incomingCandidate{
		peer:    peer,
		conn:    near,
		session: candidateSession,
	}
	peer.mu.Lock()
	peer.pending = candidate
	peer.mu.Unlock()

	peer.stopping.Store(true)
	peer.sealSession()

	require.True(t, candidateSession.tearingDown.Load(),
		"sealSession must seal an in-flight incoming candidate session")
	require.ErrorIs(t, candidateSession.Accept(near), ErrSessionTearingDown)
	require.Nil(t, candidateSession.Conn())
}

// TestReactorStopConcurrentAcceptAndReconnectSeal races inbound accepts,
// dynamic-group creation, address-added listener requests, and active peer
// reconnects against Reactor.Stop under -race and verifies clean shutdown.
func TestReactorStopConcurrentAcceptAndReconnectSeal(t *testing.T) {
	r := New(&Config{ListenAddr: shutdownSealLoopback, Port: freePort(t), Standalone: true})
	require.NoError(t, r.Start())

	dg := newTestDynamicGroup("shutdown-race", []string{"198.51.100.0/24"}, 16)
	dg.Settings.Connection = ConnectionPassive
	r.SetDynamicGroups([]*DynamicGroupConfig{dg})

	activeSettings := NewPeerSettings(netip.MustParseAddr("192.0.2.10"), 65001, 65002, 0x0102030a)
	activeSettings.Port = 179
	activeSettings.Connection = ConnectionActive
	dialer := &countingPipeDialer{}
	activePeer := NewPeer(activeSettings)
	activePeer.SetDialer(dialer)
	activePeer.setReconnectDelay(5*time.Millisecond, 20*time.Millisecond)

	passiveSettings := NewPeerSettings(netip.MustParseAddr(shutdownSealAddr), 65001, 65003, 0x0102030b)
	passiveSettings.LocalAddress = netip.MustParseAddr(shutdownSealAddr)
	passiveSettings.Connection = ConnectionPassive
	passivePeer := NewPeer(passiveSettings)

	r.mu.Lock()
	r.peers[activeSettings.PeerKey()] = activePeer
	r.peers[passiveSettings.PeerKey()] = passivePeer
	reactorCtx := r.ctx
	r.mu.Unlock()

	activePeer.StartWithContext(reactorCtx)
	passivePeer.StartWithContext(reactorCtx)
	t.Cleanup(activePeer.Stop)
	t.Cleanup(passivePeer.Stop)

	ln, err := (&net.ListenConfig{}).Listen(context.Background(), shutdownSealNet, shutdownSealLoopback)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })

	var wg sync.WaitGroup
	stopWorkers := make(chan struct{})

	// Concurrent inbound connection handler calls against configured peer.
	wg.Go(func() {
		for range 8 {
			select {
			case <-stopWorkers:
				return
			default:
			}
			farCh := make(chan net.Conn, 1)
			go func() {
				dialCtx, cancel := context.WithTimeout(context.Background(), time.Second)
				defer cancel()
				c, dialErr := (&net.Dialer{}).DialContext(dialCtx, shutdownSealNet, ln.Addr().String())
				if dialErr != nil {
					close(farCh)
					return
				}
				farCh <- c
			}()
			near, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			far, ok := <-farCh
			if ok {
				_ = far.Close()
			}
			r.handleConnection(near)
		}
	})

	// Concurrent dynamic-peer and address-added listener attempts.
	wg.Go(func() {
		local := netip.MustParseAddr(shutdownSealAddr)
		for i := range 20 {
			select {
			case <-stopWorkers:
				return
			default:
			}
			addr := netip.AddrFrom4([4]byte{198, 51, 100, byte(i + 1)})
			_ = r.tryCreateDynamicPeer(addr)
			r.handleAddressAdded(local)
		}
	})

	r.Stop()
	close(stopWorkers)
	_ = ln.Close()
	wg.Wait()

	// After Stop returns, no new dynamic peer or listener may be opened.
	require.Nil(t, r.tryCreateDynamicPeer(netip.MustParseAddr("198.51.100.250")),
		"tryCreateDynamicPeer created a peer after Reactor.Stop")

	waitCtx, waitCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer waitCancel()
	_ = r.Wait(waitCtx)
	require.NoError(t, activePeer.Wait(waitCtx))
	require.NoError(t, passivePeer.Wait(waitCtx))
}
