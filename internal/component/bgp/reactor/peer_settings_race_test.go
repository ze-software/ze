// Design: docs/architecture/core-design.md — concurrent dynamic PeerSettings reads
// Related: reactor_dynamic.go — publishDynamicResolution writes PeerAS under p.mu
// Related: peer.go — Peer.PeerAS, Peer.IsIBGP, Peer.peerASLockFree, Peer.isIBGPLockFree
//
// VALIDATES: cross-goroutine readers of a dynamic peer's PeerAS and IBGP/EBGP
// classification (SendAnnounce, peerIsIBGPLockFree, drainDestClass, IsIBGP,
// PeerAS) synchronize cleanly against concurrent resolveDynamicPeerSettings
// writes under -race.
// PREVENTS: unlocked reads of mutable PeerSettings.PeerAS racing with
// publishDynamicResolution writing p.settings.PeerAS under p.mu.

package reactor

import (
	"net/netip"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
)

// TestDynamicPeerMutablePeerASReadersRaceFree races resolveDynamicPeerSettings
// against every cross-goroutine reader of a dynamic peer's AS and IBGP status.
func TestDynamicPeerMutablePeerASReadersRaceFree(t *testing.T) {
	settings := NewPeerSettings(netip.MustParseAddr("185.1.69.22"), 65000, 0, 0x01020304)
	settings.IsDynamic = true

	peer := NewPeer(settings)
	session := NewSession(settings)
	session.doctorPeer = peer

	peer.mu.Lock()
	peer.session = session
	peer.mu.Unlock()

	sessionIBGP := NewSession(settings)
	sessionIBGP.mu.Lock()
	sessionIBGP.peerOpen = &message.Open{MyAS: 65000, BGPIdentifier: 0x0a0b0c0d}
	sessionIBGP.mu.Unlock()

	sessionEBGP := NewSession(settings)
	sessionEBGP.mu.Lock()
	sessionEBGP.peerOpen = &message.Open{MyAS: 65001, BGPIdentifier: 0x0a0b0c0e}
	sessionEBGP.mu.Unlock()

	stop := make(chan struct{})
	var wg sync.WaitGroup

	// Writer: alternating dynamic-peer establishments rewriting settings.PeerAS.
	wg.Go(func() {
		for i := range 200 {
			if i%2 == 0 {
				peer.resolveDynamicPeerSettings(sessionIBGP)
			} else {
				peer.resolveDynamicPeerSettings(sessionEBGP)
			}
		}
		close(stop)
	})

	// Reader 1: locked accessors and SendAnnounce.
	wg.Go(func() {
		spec := bgptypes.RouteSpec{
			Prefix:  netip.MustParsePrefix("10.0.0.0/24"),
			NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("192.0.2.1")),
		}
		for {
			select {
			case <-stop:
				return
			default:
			}
			_ = peer.PeerAS()
			_ = peer.IsIBGP()
			_ = peer.IsEBGP()
			// Session is not Established, so SendAnnounce exercises p.IsIBGP()
			// and returns ErrInvalidState without touching a socket.
			_ = peer.SendAnnounce(spec, 65000)
		}
	})

	// Reader 2: lock-free hot-path readers (RS fast path + drain classification).
	wg.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			_ = peer.peerASLockFree()
			_ = peer.isIBGPLockFree()
			_ = peerIsIBGPLockFree(peer)
			_ = session.drainDestClass()
		}
	})

	wg.Wait()

	// Final write was i=199 (odd -> EBGP 65001).
	require.Equal(t, uint32(65001), peer.PeerAS())
	require.Equal(t, uint32(65001), peer.peerASLockFree())
	require.False(t, peer.isIBGPLockFree())
}
