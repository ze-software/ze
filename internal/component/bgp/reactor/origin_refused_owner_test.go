// Design: docs/architecture/bgp/structural-forwarding.md -- withheld routes are withdrawn, originated routes
// RFC: standards/rfc/short/rfc4271.md -- Section 9.1.3, a route excluded from an Adj-RIB-Out
// Related: origin_refused_test.go -- the other rails, and refusedOriginBatch
// Related: selected_origin_writer_test.go -- newSelectedOriginFixture

package reactor

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestRefusedSelectedOriginWithdrawsAndGoesOn sends the RIB's selection of a
// version that cannot be sent, with a second route behind it in the batch.
//
// VALIDATES: the version the peer holds is withdrawn, the second route is sent,
// the receipt names the refusal and its cause, and it is counted once.
// PREVENTS: a refusal on the default rail ending the batch with an error, which
// leaves the old version with the peer and the RIB retrying for ever.
func TestRefusedSelectedOriginWithdrawsAndGoesOn(t *testing.T) {
	communities := func(count int) func(*originBuildInput) {
		return func(input *originBuildInput) {
			input.attributes = append(input.attributes, communitiesAttr(count)...)
		}
	}
	nextHop := func(address string) func(*originBuildInput) {
		return func(input *originBuildInput) {
			input.nextHop = bgptypes.NewNextHopExplicit(netip.MustParseAddr(address))
		}
	}
	for _, tc := range []struct {
		name   string
		change func(*originBuildInput)
		cause  rpc.SelectedRefusal
	}{
		{name: "build", change: communities(refusedAtBuild), cause: rpc.SelectedRefusalSize},
		{name: "send", change: communities(refusedAtSend), cause: rpc.SelectedRefusalSize},
		{name: "next hop of another family", change: nextHop("2001:db8::1"), cause: rpc.SelectedRefusalNextHop},
		{name: "next hop is the peer", change: nextHop("192.0.2.80"), cause: rpc.SelectedRefusalNextHop},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSelectedOriginFixture(t, false)
			f.peer.session.doctorPeer = f.peer // The writer counts a peer-own next hop through it.
			first, _ := f.issue(t, selectedOriginBuildInput(), 1)
			answer, err := f.send(t, t.Context(), first)
			require.NoError(t, err)
			require.Equal(t, rpc.SelectedWritten, answer.Results[0].Outcome)
			before := len(updateBodies(t, f.conn.written()))

			changed := selectedOriginBuildInput()
			tc.change(&changed)
			refused, _ := f.issue(t, changed, 2)
			behind := selectedOriginBuildInput()
			behind.native = []byte{24, 198, 18, 8}
			next, _ := f.issue(t, behind, 3)
			f.mu.Lock()
			f.cut = 3
			f.current[string(refused.KeyNLRI)] = 2
			f.current[string(next.KeyNLRI)] = 3
			f.mu.Unlock()
			batch, err := plugin.NewSelectedBatch(rpc.SelectRoutesInput{Destination: f.peer.addrString,
				DestinationSession: f.peer.session.initialReplay.Load(), Routes: []rpc.SelectedRoute{refused, next}})
			require.NoError(t, err)

			answer, err = f.api.SelectRoutes(t.Context(), batch, f.owner)
			require.NoError(t, err, "the refusal is an answer, not a failure of the batch")
			require.Equal(t, rpc.SelectedRefused, answer.Results[0].Outcome)
			require.Equal(t, tc.cause, answer.Results[0].Refusal)
			require.Equal(t, rpc.SelectedWritten, answer.Results[1].Outcome)

			bodies := updateBodies(t, f.conn.written())[before:]
			require.Len(t, bodies, 2, "one withdrawal, then the second route")
			requireBareWithdrawal(t, []byte{24, 198, 18, 7}, bodies[0])
			require.Equal(t, []netip.Prefix{netip.MustParsePrefix("198.18.8.0/24")}, updatePrefixes(t, bodies[1], false))
			require.Equal(t, 1, refusedHeldRoutes(f.peer))
			require.Equal(t, uint64(1), f.peer.refusals.data.latest[refusedOrigin].total)
		})
	}
}

// TestRefusedOperatorCommandSparesTheSelectedRoute refuses an operator's command
// for a prefix the peer holds from the RIB's own selection.
//
// VALIDATES: the selected route stays, nothing is written, and a withdrawal that
// reaches the final writer is not counted as an operator's one held back.
// PREVENTS: a refused command taking down the RIB's route.
func TestRefusedOperatorCommandSparesTheSelectedRoute(t *testing.T) {
	f := newSelectedOriginFixture(t, false)
	selected, _ := f.issue(t, selectedOriginBuildInput(), 1)
	_, err := f.send(t, t.Context(), selected)
	require.NoError(t, err)
	before := len(f.conn.written())

	item := nlri.NewINET(family.IPv4Unicast, netip.MustParsePrefix("198.18.7.0/24"), 0, false)
	batch := refusedOriginBatch(refusedAtBuild, item)
	var output rpc.UpdateRouteOutput
	require.Error(t, f.api.writeDirectAnnounceNLRIBatch(t.Context(), []*Peer{f.peer}, &batch, plugin.OperatorSender(),
		[]attribute.Attribute{attribute.OriginIGP}, nil, PeerState(0), &output))
	f.peer.withdrawRefusedRoutes(t.Context(), f.peer.session, family.IPv4Unicast, []nlri.NLRI{item}, nil)

	require.Len(t, f.conn.written(), before, "nothing is written")
	require.Equal(t, 1, refusedHeldRoutes(f.peer))
	require.Zero(t, f.peer.adjOut.HeldForRIBCount())
}

// refusedParticipants is a peer two bus participants announce one route to.
type refusedParticipants struct {
	api          *reactorAPIAdapter
	peer         *Peer
	conn         *recordingConn
	ownerA       plugin.SelectedOwner
	ownerB       plugin.SelectedOwner
	stopB        func()
	bodiesBefore int
}

func newRefusedParticipants(t *testing.T) *refusedParticipants {
	t.Helper()
	api, peer, conn := newDirectOriginPeerFixture(t, "script-a", "script-b")
	peer.session.adjOut = &peer.adjOut
	ownerA, _ := originOwnerFixture(t, "script-a")
	ownerB, stopB := originOwnerFixture(t, "script-b")
	return &refusedParticipants{api: api, peer: peer, conn: conn, ownerA: ownerA, ownerB: ownerB, stopB: stopB}
}

func (f *refusedParticipants) announce(t *testing.T, owner plugin.SelectedOwner, nextHop string, count int) error {
	t.Helper()
	f.bodiesBefore = len(updateBodies(t, f.conn.written()))
	batch := participantBatch("198.18.7.0/24", nextHop, owner)
	if count > 0 {
		input := selectedOriginBuildInput()
		batch.Wire = attribute.NewAttributesWire(append(input.attributes, communitiesAttr(count)...), input.attributeContext)
	}
	return f.api.AnnounceNLRIBatch(t.Context(), selector.ParseDefault(f.peer.addrString), batch, owner.Sender())
}

// written returns the messages since the last announce call began.
func (f *refusedParticipants) written(t *testing.T) [][]byte {
	t.Helper()
	return updateBodies(t, f.conn.written())[f.bodiesBefore:]
}

func (f *refusedParticipants) sendConfigured(t *testing.T) {
	t.Helper()
	f.peer.settings.StaticRoutes = []StaticRoute{staticRouteAt("198.18.7.0/24", "192.0.2.252")}
	installed := f.peer.sendStaticRoutes(f.peer.session, f.peer.settings.StaticRoutes, false, 4096)
	require.Len(t, installed, 1)
	f.peer.staticWire = staticWireSet{session: f.peer.session, routes: installed}
}

func requireAnnouncedNextHop(t *testing.T, body []byte, last byte) {
	t.Helper()
	require.Empty(t, updatePrefixes(t, body, true), "no withdrawal")
	require.Equal(t, []netip.Prefix{netip.MustParsePrefix("198.18.7.0/24")}, updatePrefixes(t, body, false))
	hop, found := bodyPathAttr(t, body, 3)
	require.True(t, found)
	require.Equal(t, []byte{192, 0, 2, last}, hop)
}

// TestRefusedParticipantSparesOtherOrigins refuses the route of a participant
// while another origin holds the prefix on the peer.
//
// VALIDATES: another participant's, an operator's and a configured route each
// stay, and nothing is written.
// PREVENTS: a refused command withdrawing a route its own origin never sent.
func TestRefusedParticipantSparesOtherOrigins(t *testing.T) {
	for _, tc := range []struct {
		name string
		hold func(*testing.T, *refusedParticipants)
	}{
		{name: "another participant", hold: func(t *testing.T, f *refusedParticipants) {
			require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
			require.NoError(t, f.announce(t, f.ownerB, "192.0.2.20", 0))
		}},
		{name: "operator", hold: func(t *testing.T, f *refusedParticipants) {
			require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
			batch := refusedOriginBatch(0, nlri.NewINET(family.IPv4Unicast, netip.MustParsePrefix("198.18.7.0/24"), 0, false))
			var output rpc.UpdateRouteOutput
			require.NoError(t, f.api.writeDirectAnnounceNLRIBatch(t.Context(), []*Peer{f.peer}, &batch, plugin.OperatorSender(),
				[]attribute.Attribute{attribute.OriginIGP}, nil, PeerState(0), &output))
		}},
		{name: "configured", hold: func(t *testing.T, f *refusedParticipants) { f.sendConfigured(t) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRefusedParticipants(t)
			tc.hold(t, f)
			require.Error(t, f.announce(t, f.ownerA, "192.0.2.10", refusedAtBuild))
			require.Empty(t, f.written(t), "nothing is written")
			require.Equal(t, 1, refusedHeldRoutes(f.peer), "the other origin's route stays")
		})
	}
}

// TestRefusedParticipantGivesTheRouteBack refuses the route of a participant that
// had displaced another origin which still announces the prefix.
//
// VALIDATES: the displaced route is sent again with no withdrawal, and when that
// participant leaves too, the route is withdrawn and the refused version is not
// chosen.
// PREVENTS: the peer losing a route that still stands, and a refused version
// winning a later choice between participants.
func TestRefusedParticipantGivesTheRouteBack(t *testing.T) {
	t.Run("participant", func(t *testing.T) {
		f := newRefusedParticipants(t)
		require.NoError(t, f.announce(t, f.ownerB, "192.0.2.20", 0))
		require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
		require.Error(t, f.announce(t, f.ownerA, "192.0.2.10", refusedAtBuild))
		require.Len(t, f.written(t), 1)
		requireAnnouncedNextHop(t, f.written(t)[0], 20)

		f.stopB()
		require.NoError(t, f.api.EndOriginOwner(t.Context(), f.ownerB))
		require.Len(t, f.written(t), 2)
		requireBareWithdrawal(t, []byte{24, 198, 18, 7}, f.written(t)[1])
	})
	t.Run("configured", func(t *testing.T) {
		f := newRefusedParticipants(t)
		f.sendConfigured(t)
		require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
		require.Error(t, f.announce(t, f.ownerA, "192.0.2.10", refusedAtBuild))
		require.Len(t, f.written(t), 1)
		requireAnnouncedNextHop(t, f.written(t)[0], 252)
	})
}

// TestRefusedPeerOwnNextHopAnswersTheCaller announces a route, then a version
// whose next hop is the peer's own address.
//
// VALIDATES: RFC 4271 Section 5.1.3: "A route originated by a BGP speaker SHALL
// NOT be advertised to a peer using an address of that peer as NEXT_HOP." The
// caller gets that refusal, the version the peer holds is withdrawn, and the
// refusal is counted once.
// PREVENTS: a command that sent nothing being answered as announced.
func TestRefusedPeerOwnNextHopAnswersTheCaller(t *testing.T) {
	f := newRefusedParticipants(t)
	f.peer.session.doctorPeer = f.peer
	require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
	require.ErrorIs(t, f.announce(t, f.ownerA, "192.0.2.50", 0), errNextHopPeerOwn)
	require.Len(t, f.written(t), 1)
	requireBareWithdrawal(t, []byte{24, 198, 18, 7}, f.written(t)[0])
	require.Equal(t, uint64(1), f.peer.refusals.data.latest[refusedOrigin].total)
}

// TestOriginRefusalsAreHardErrors reads how the announce rail classifies each
// refusal of an originated route.
//
// VALIDATES: the caller is told the cause.
// PREVENTS: the refusal reported as a family the peer did not negotiate.
func TestOriginRefusalsAreHardErrors(t *testing.T) {
	for _, refusal := range []error{errBuildRejected, ErrNextHopSelfNoLocal, ErrNextHopLinkLocalOnly, errNextHopPeerOwn} {
		require.True(t, isHardAnnounceError(refusal), refusal.Error())
	}
}
