// Design: docs/architecture/api/process-protocol.md -- the barrier that holds the peers of every network instance
// Related: register_peer_start.go -- peerStartCandidate.Complete
// Related: doctor_runtime_test.go -- the same corrections in the default instance alone

package reactor

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/family"
)

// undecodablePeer is a peer with an address family that no plugin decodes, so
// StartPeers refuses to start any peer.
func undecodablePeer(addr, name string) *PeerSettings {
	settings := barrierTestPeer(addr)
	settings.Name = name
	settings.Capabilities = []capability.Capability{&capability.Multiprotocol{AFI: 99, SAFI: 99}}
	return settings
}

// refusedPeerStart starts r, whose peers the caller added, and has StartPeers
// refuse them.
func refusedPeerStart(t *testing.T, r *Reactor) *pluginserver.Server {
	t.Helper()
	srv := newBorrowedPluginServer(t, r)
	r.SetPluginServer(srv)
	require.NoError(t, r.StartWithContext(t.Context()))
	t.Cleanup(func() { stopAndWait(t, r) })
	require.NoError(t, srv.WaitForStartupComplete(t.Context()))
	require.Error(t, r.StartPeers())
	return srv
}

// correctPeer publishes one accepted configuration in which a decodable peer
// replaces the one of the same name and address, and answers the new peer.
func correctPeer(t *testing.T, r *Reactor, srv *pluginserver.Server, generation uint64, instance string, old *PeerSettings) *Peer {
	t.Helper()
	commit, err := prepareRefusedPeerStart(srv, t.Context(), nil, generation)
	require.NoError(t, err)
	require.NotNil(t, commit)
	require.NoError(t, r.RemovePeerInInstance(instance, old.Address))
	corrected := barrierTestPeer(old.Address.String())
	corrected.Name = old.Name
	require.NoError(t, r.AddPeerInInstance(instance, corrected))
	require.NoError(t, commit.Complete(t.Context(), true))
	return peerInInstance(t, r, instance, old.Address.String())
}

func peerInInstance(t *testing.T, r *Reactor, instance, addr string) *Peer {
	t.Helper()
	for _, peer := range r.PeersInInstance(instance) {
		if peer.Settings().Address.String() == addr {
			return peer
		}
	}
	require.FailNow(t, "no such peer", "network instance %q address %s", instance, addr)
	return nil
}

// VALIDATES: one barrier holds the peers of every network instance. A commit that
// corrects nothing opens it for none of them, whichever instance holds the peer
// that cannot start, and the correction starts them all.
// PREVENTS: the peers of a VRF that never start after a refused start was
// corrected, and a barrier that opens while a peer of a VRF still has no decoder.
func TestAcceptedCorrectionStartsPeersOfEveryInstance(t *testing.T) {
	for _, tc := range []struct{ name, refused string }{
		{"refused in the default instance", ""},
		{"refused in blue", "blue"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := New(&Config{ListenAddr: "127.0.0.1:0"})
			require.NoError(t, r.ConfigureInstance("blue", 1001, "", nil, &Config{LocalAS: 65000, RouterID: 0x01020304}))
			require.NoError(t, r.AddPeer(barrierTestPeer("127.0.0.71")))
			require.NoError(t, r.AddPeerInInstance("blue", barrierTestPeer("127.0.0.72")))
			bad := undecodablePeer("127.0.0.73", "bad")
			require.NoError(t, r.AddPeerInInstance(tc.refused, bad))
			srv := refusedPeerStart(t, r)
			main := peerInInstance(t, r, "", "127.0.0.71")
			blue := peerInInstance(t, r, "blue", "127.0.0.72")

			unrelated, err := prepareRefusedPeerStart(srv, t.Context(), nil, 1)
			require.NoError(t, err)
			require.NotNil(t, unrelated)
			require.NoError(t, unrelated.Complete(t.Context(), true))
			assert.False(t, peerStarted(main), "nothing was corrected")
			assert.False(t, peerStarted(blue), "nothing was corrected")

			corrected := correctPeer(t, r, srv, 2, tc.refused, bad)
			assert.True(t, peerStarted(corrected))
			assert.True(t, peerStarted(main), "the peer of the default instance")
			assert.True(t, peerStarted(blue), "the peer of blue")
			assert.False(t, r.doctorSnapshot().peerStart.refused)
		})
	}
}

// VALIDATES: spec-bgp-graceful-restart-rfc-defects-1 D28 after a refused start: a
// corrected peer of a VRF starts while another one there is still refused, and it
// takes the place of the peer it replaces in the hold of its own instance.
// PREVENTS: a hold of a VRF that waits its whole max-delay for a peer that no
// longer exists.
func TestCorrectedPeerJoinsTheHoldOfItsInstance(t *testing.T) {
	r := New(&Config{ListenAddr: "127.0.0.1:0"})
	r.SetClock(updateDelayClock())
	require.NoError(t, r.ConfigureInstance("blue", 1001, "", nil,
		&Config{LocalAS: 65000, RouterID: 0x01020304, UpdateDelay: UpdateDelay{MaxDelay: time.Hour}}))
	first, second := undecodablePeer("127.0.0.74", "first"), undecodablePeer("127.0.0.75", "second")
	require.NoError(t, r.AddPeerInInstance("blue", first))
	require.NoError(t, r.AddPeerInInstance("blue", second))
	srv := refusedPeerStart(t, r)
	settle := func(peer *Peer) {
		peer.negotiated.Store(&NegotiatedCapabilities{
			families:        map[family.Family]bool{family.IPv4Unicast: true},
			GracefulRestart: &capability.GracefulRestart{RestartTime: 120},
		})
		require.True(t, r.updateDelayOf("blue").holdInitialUpdate(peer, NewSession(peer.Settings())))
		peer.updateDelayEndOfRIB(family.IPv4Unicast)
	}

	started := correctPeer(t, r, srv, 1, "blue", first)
	require.True(t, peerStarted(started))
	assert.False(t, peerStarted(peerInInstance(t, r, "blue", "127.0.0.75")), "it still has no decoder")
	settle(started)
	status := r.UpdateDelayStatusInInstance("blue")
	require.True(t, status.Holding, "the peer that is still refused is awaited")
	require.Equal(t, 2, status.ExpectedPeers)

	settle(correctPeer(t, r, srv, 2, "blue", second))
	assert.Equal(t, updateDelayConverged.String(), r.UpdateDelayStatusInInstance("blue").Reason)
}
