// Design: docs/architecture/bfd.md -- when a Down closes an adjacency.
// Related: peer_bfd.go -- runOpenedBFDClient, runBFDClient, runBFDSubscriber
// Related: rfc5882_bfd_neighbor_admin_down_test.go -- subscribedFixture
// Related: rfc5882_bfd_bring_up_failure_test.go -- bfdMove, requireClosedByBFD
// RFC: standards/rfc/short/rfc5882.md -- Sections 3.3, 4.1 and 4.2.1
package reactor

import (
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bgp/fsm"
)

// missedFailure is change as the engine sends it to a peer that was too far
// behind to read an earlier path failure.
func missedFailure(change api.StateChange) api.StateChange {
	change.MissedPathFailure = true
	return change
}

// TestBFDUpToDownClosesEstablished brings BFD up under an Established session and
// then lets the path fail.
//
// RFC 5882 Section 3.3 spares only the transitions "that occur in the process of
// bringing up a BFD session". Section 4.2.1: "Therefore, when a BFD session
// transitions from Up to Down, action SHOULD be taken in the control protocol to
// signal the lack of connectivity for the path over which BFD is running."
//
// RFC requirement: RFC5882-3.3-1 negative -- only the bring-up is spared: once BFD came Up, its move from Up to Down closes the Established BGP session with Cease / BFD Down. The BFD handle is a fake.
//
// VALIDATES: the bring-up changes nothing, and the Up to Down closes the session
// with Cease / BFD Down.
// PREVENTS: an exception for the bring-up that also hides a real path failure.
// MUTATION: answer false from PathFailed for a Down that left Up.
func TestBFDUpToDownClosesEstablished(t *testing.T) {
	f := newSubscribedFixture(t, 90*time.Second, neighborAdminDown)
	require.NoError(t, f.session.handleOpen(openBodyWithBFDStrict(90)))
	require.NoError(t, f.session.handleKeepalive())
	f.change(t, bfdMove(api.StateDown, api.StateInit))
	f.change(t, bfdMove(api.StateInit, api.StateUp))
	require.Equal(t, fsm.StateEstablished, f.session.State())
	f.requireNoNotification(t)

	f.change(t, bfdMove(api.StateUp, api.StateDown))
	f.requireClosedByBFD(t)
}

// TestLocalAdminDownAllowsTheSession has Ze's own BFD session in AdminDown, as
// `shutdown true` leaves it, before the peer's OPEN and after it.
//
// RFC 5882 Section 4.1: "If the session state on either the local or remote
// system (if known) is AdminDown, BFD has been administratively disabled, and
// the establishment of a control protocol adjacency MUST be allowed."
//
// RFC requirement: RFC5882-4.1-1 positive -- the local half: a strict BGP session establishes while Ze's own BFD session is in AdminDown, whether it entered that state before the OPEN or while the session waited in OpenSent. The BFD handle is a fake.
//
// VALIDATES: the strict session establishes in both cases, with one KEEPALIVE and
// no NOTIFICATION.
// PREVENTS: an operator who shuts BFD down losing every strict BGP session.
// MUTATION: drop AdminDown from bfdStrictHolds, or map AdminDown to no event in
// bfdEventFor.
func TestLocalAdminDownAllowsTheSession(t *testing.T) {
	t.Run("before-the-open", func(t *testing.T) {
		f := newSubscribedFixture(t, 90*time.Second, api.StateChange{State: api.StateAdminDown})
		require.NoError(t, f.session.handleOpen(openBodyWithBFDStrict(90)))
		require.Equal(t, fsm.StateOpenConfirm, f.session.State())
		require.Equal(t, 1, f.keepalives(t))
		require.NoError(t, f.session.handleKeepalive())
		require.Equal(t, fsm.StateEstablished, f.session.State(), "no hold-down is owed")
		f.requireNoNotification(t)
	})
	t.Run("while-it-waits", func(t *testing.T) {
		f := newSubscribedFixture(t, 90*time.Second, api.StateChange{State: api.StateDown})
		require.NoError(t, f.session.handleOpen(openBodyWithBFDStrict(90)))
		require.NoError(t, f.session.handleKeepalive())
		require.Equal(t, fsm.StateOpenSent, f.session.State())
		require.Zero(t, f.keepalives(t))

		f.change(t, bfdMove(api.StateDown, api.StateAdminDown))
		delayOpenAwait(t, func() bool { return f.session.State() == fsm.StateEstablished })
		require.Equal(t, 1, f.keepalives(t))
		f.requireNoNotification(t)
	})
}

// TestMissedBFDFailureClosesEstablished gives an Established session a change that
// is harmless by itself and stands for a path failure the engine discarded.
//
// VALIDATES: the session closes with Cease / BFD Down, whatever the newest state
// is (RFC 5882 Section 4.2.1).
// PREVENTS: a peer that was behind keeping its session over a path that failed.
// MUTATION: deliver BfdDown only for a change whose State is Down.
func TestMissedBFDFailureClosesEstablished(t *testing.T) {
	for _, tc := range []struct {
		name   string
		newest api.StateChange
	}{
		{"up", bfdMove(api.StateInit, api.StateUp)},
		{"init", bfdMove(api.StateDown, api.StateInit)},
		{"admin-down", bfdMove(api.StateUp, api.StateAdminDown)},
		{"bring-up-failure", bfdMove(api.StateInit, api.StateDown)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSubscribedFixture(t, 90*time.Second, neighborAdminDown)
			require.NoError(t, f.session.handleOpen(openBodyWithBFDStrict(90)))
			require.NoError(t, f.session.handleKeepalive())
			require.Equal(t, fsm.StateEstablished, f.session.State())

			f.change(t, missedFailure(tc.newest))
			f.requireClosedByBFD(t)
		})
	}
}

// TestBFDClientOpenedOnAFailureCloses opens the BFD client of an Established
// session that is not strict, with a channel whose first value is no snapshot: the
// buffer filled, and the snapshot and a path failure were discarded.
//
// VALIDATES: the session closes with Cease / BFD Down, and the peer's reading is
// the newest state.
// PREVENTS: the read that seeds the peer's state consuming the failure with it.
// MUTATION: ignore openedOnFailure in runBFDClient.
func TestBFDClientOpenedOnAFailureCloses(t *testing.T) {
	f := newOpenConfirmFixture(t, 90*time.Second, nil, api.StateDown)
	require.NoError(t, f.session.handleOpen(validOpenBody()))
	require.NoError(t, f.session.handleKeepalive())
	require.Equal(t, fsm.StateEstablished, f.session.State())

	first := missedFailure(bfdMove(api.StateInit, api.StateUp))
	first.When = f.clock.Now()
	handle := &fakeBFDHandle{ch: make(chan api.StateChange, 4)}
	handle.ch <- first
	api.SetService(&fakeBFDService{handle: handle})
	t.Cleanup(func() { api.SetService(nil) })

	f.session.settings.LocalAddress = netip.MustParseAddr("192.0.2.2")
	f.session.settings.BFD = &BFDSettings{Enabled: true}
	peer := NewPeer(f.session.settings)
	peer.SetClock(f.clock)
	peer.mu.Lock()
	peer.session = f.session
	peer.mu.Unlock()
	peer.startBFDClient()
	t.Cleanup(peer.stopBFDClient)

	(&subscribedFixture{openConfirmFixture: f, peer: peer, handle: handle}).requireClosedByBFD(t)
	state, _, live := peer.bfdSessionState()
	require.True(t, live)
	require.Equal(t, api.StateUp, state)
}
