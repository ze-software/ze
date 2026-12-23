// Design: docs/architecture/gtsm.md -- when the reactor publishes the GTSM kernel state
// Overview: gtsm.go -- publishGTSMWithJoining and WithdrawGTSMKernelState, the code under test
// Related: gtsm_transaction_test.go -- recordGTSMSets

package reactor

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestGTSMNamesAJoiningPeerInEveryPublication has another publication run while
// a command is creating a GTSM peer, as when a dynamic member connects then.
//
// VALIDATES: that publication names the joining peer, and the one after the
// creation ended does not name a peer that was refused.
// PREVENTS: the created peer starting with no route and no rule, because a
// member connected between its publication and its start.
func TestGTSMNamesAJoiningPeerInEveryPublication(t *testing.T) {
	r := New(&Config{ListenAddr: "127.0.0.1:0", Standalone: true})
	published := recordGTSMSets(t)
	joining := barrierTestPeer("127.0.0.64")
	joining.OutTTL = 255
	joining.MinTTL = 255

	end := r.publishGTSMWithJoining([]*PeerSettings{joining})
	r.publishGTSMKernelState()
	end()

	require.Len(t, *published, 3)
	require.True(t, gtsmSetNames((*published)[0].peers, joining.Address), "the publication of the creation")
	require.True(t, gtsmSetNames((*published)[1].peers, joining.Address), "the publication of a member meanwhile")
	require.False(t, gtsmSetNames((*published)[2].peers, joining.Address), "the publication after a refused creation")
}

// TestGTSMTakesTheLinkOfTheLocalAddress publishes a link-local peer that names no
// interface, while its local address does.
//
// VALIDATES: the peer is published on the interface of the local address, and one
// that names its own interface keeps it.
// PREVENTS: a peer that connects but gets no host route, because the gtsm
// component cannot tell which link it is on.
func TestGTSMTakesTheLinkOfTheLocalAddress(t *testing.T) {
	for remote, want := range map[string]string{
		"fe80::1":      "fe80::1%eth1",
		"fe80::1%eth2": "fe80::1%eth2",
	} {
		r := New(&Config{ListenAddr: "127.0.0.1:0", Standalone: true})
		published := recordGTSMSets(t)
		joining := barrierTestPeer(remote)
		joining.LocalAddress = mustParseAddr("fe80::2%eth1")
		joining.OutTTL = 255
		joining.MinTTL = 255

		end := r.publishGTSMWithJoining([]*PeerSettings{joining})

		require.Len(t, (*published)[0].peers, 1)
		require.Equal(t, want, (*published)[0].peers[0].Addr.String())
		end()
	}
}

// TestWithdrawGTSMKernelStatePublishesNoPeer withdraws while the reactor still
// has a GTSM peer.
//
// VALIDATES: the set published is empty.
// PREVENTS: the host routes and rules of a removed `bgp` block staying in a
// kernel that nothing reconciles any more.
func TestWithdrawGTSMKernelStatePublishesNoPeer(t *testing.T) {
	r := New(&Config{ListenAddr: "127.0.0.1:0", Standalone: true})
	settings := barrierTestPeer("127.0.0.65")
	settings.OutTTL = 255
	settings.MinTTL = 255
	require.NoError(t, r.AddPeer(settings))
	published := recordGTSMSets(t)
	r.publishGTSMFilter() // the start makes it the publisher, and is not recorded

	r.WithdrawGTSMKernelState()

	require.Len(t, *published, 1)
	require.Empty(t, (*published)[0].peers)
	require.Empty(t, (*published)[0].ranges)
}
