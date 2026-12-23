// Design: docs/architecture/gtsm.md -- when the reactor publishes the GTSM kernel state
// Overview: gtsm.go -- gtsmSessions and WithdrawGTSMKernelState, the code under test
// Related: gtsm_joining_test.go, gtsm_transaction_test.go -- recordGTSMSets

package reactor

import (
	"net/netip"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/gtsm"
)

// gtsmTestPeer is a peer with GTSM at addr.
func gtsmTestPeer(addr string) *PeerSettings {
	settings := barrierTestPeer(addr)
	settings.OutTTL = 255
	settings.MinTTL = 255
	return settings
}

// TestGTSMNamesAPeerThatJoinsDuringTheRead adds the joining peer to the reactor
// while a publication reads the set. The addition waits for the lock behind the
// first read, so it runs as soon as that read lets go of it.
//
// VALIDATES: every publication names the peer: it is a joining one or it is in
// the reactor, and at no moment neither.
// PREVENTS: a peer that starts with no route and no rule, because the reactor
// had not yet got it at one read and had it at the next.
func TestGTSMNamesAPeerThatJoinsDuringTheRead(t *testing.T) {
	r := New(&Config{ListenAddr: "127.0.0.1:0", Standalone: true})
	// Enough peers that the first read is still running when the addition asks
	// for the lock.
	for i := range 500 {
		addr := netip.AddrFrom4([4]byte{10, 7, byte(i >> 8), byte(i)})
		settings := gtsmTestPeer(addr.String())
		r.peers[netip.AddrPortFrom(addr, DefaultBGPPort)] = NewPeer(settings)
	}
	joining := gtsmTestPeer("127.0.0.66")
	key := netip.AddrPortFrom(joining.Address, DefaultBGPPort)
	peer := NewPeer(joining)
	published := recordGTSMSets(t)

	for round := range 200 {
		end := r.publishGTSMWithJoining([]*PeerSettings{joining})
		*published = nil

		var both sync.WaitGroup
		r.mu.Lock() // both goroutines queue behind this hold
		both.Go(r.publishGTSMKernelState)
		both.Go(func() {
			r.mu.Lock()
			r.peers[key] = peer
			r.mu.Unlock()
		})
		r.mu.Unlock()
		both.Wait()

		require.Len(t, *published, 1)
		require.True(t, gtsmSetNames((*published)[0].peers, joining.Address), "round %d", round)

		r.mu.Lock()
		delete(r.peers, key)
		r.mu.Unlock()
		end()
	}
}

// TestGTSMPublishesNothingAfterTheWithdrawal ends the addition of a peer after
// the reactor withdrew its kernel state, as a command that outlived the stop
// does. The reactor then starts again.
//
// VALIDATES: the end publishes nothing, and the next start publishes.
// PREVENTS: the routes and rules of a removed `bgp` block coming back into a
// kernel that nothing reconciles any more.
func TestGTSMPublishesNothingAfterTheWithdrawal(t *testing.T) {
	r := New(&Config{ListenAddr: "127.0.0.1:0", Standalone: true})
	require.NoError(t, r.AddPeer(gtsmTestPeer("127.0.0.67")))
	published := recordGTSMSets(t)
	end := r.publishGTSMWithJoining([]*PeerSettings{gtsmTestPeer("127.0.0.68")})

	r.WithdrawGTSMKernelState()
	*published = nil
	end()
	require.Empty(t, *published, "the end of an addition after the withdrawal")

	filters := 0
	previous := setGTSMFilter
	setGTSMFilter = func([]gtsm.Peer, []gtsm.Range) error {
		filters++
		return nil
	}
	t.Cleanup(func() { setGTSMFilter = previous })
	r.publishGTSMFilter()
	require.Equal(t, 1, filters, "the publication of the next start")
}

// TestReplacedReactorLeavesTheKernelStateToTheNextOne starts a second reactor
// while the first has not yet withdrawn its state, as a restart of the plugin
// does when the first engine is slow to stop. The first one then ends an addition
// and withdraws.
//
// VALIDATES: the first reactor publishes nothing after the second one started,
// and the second one still withdraws at its own stop.
// PREVENTS: the late withdrawal of the replaced engine taking the routes and the
// rules of the engine that runs, with nothing that publishes them again.
func TestReplacedReactorLeavesTheKernelStateToTheNextOne(t *testing.T) {
	published := recordGTSMSets(t)
	first := New(&Config{ListenAddr: "127.0.0.1:0", Standalone: true})
	first.publishGTSMFilter()
	first.publishGTSMAtPeerStart()
	end := first.publishGTSMWithJoining([]*PeerSettings{gtsmTestPeer("127.0.0.69")})
	require.Len(t, *published, 2, "the first reactor publishes until it is replaced")

	second := New(&Config{ListenAddr: "127.0.0.1:0", Standalone: true})
	require.NoError(t, second.AddPeer(gtsmTestPeer("127.0.0.70")))
	second.publishGTSMFilter()
	second.publishGTSMAtPeerStart()
	*published = nil

	end()
	first.WithdrawGTSMKernelState()
	require.Empty(t, *published, "the replaced reactor")

	second.WithdrawGTSMKernelState()
	require.Len(t, *published, 1, "the withdrawal of the reactor that ran last")
	require.Empty(t, (*published)[0].peers)
	require.Nil(t, gtsmPublisher.Load(), "a stopped reactor is not kept in memory")
}

// TestGTSMPublishesNothingAfterTheClose closes the publications, as the engine
// does at a stop of the daemon, and then ends an addition that outlived it.
//
// VALIDATES: neither the end nor a withdrawal publishes.
// PREVENTS: a command that outlived the stop writing the ze_gtsm table again
// after the firewall plugin removed it.
func TestGTSMPublishesNothingAfterTheClose(t *testing.T) {
	r := New(&Config{ListenAddr: "127.0.0.1:0", Standalone: true})
	published := recordGTSMSets(t)
	end := r.publishGTSMWithJoining([]*PeerSettings{gtsmTestPeer("127.0.0.71")})
	*published = nil

	r.CloseGTSMPublications()
	end()
	r.WithdrawGTSMKernelState()
	require.Empty(t, *published)
}
