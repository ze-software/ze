// Design: docs/architecture/api/process-protocol.md -- the answer to a BoRR names the last UPDATE before it.
// Related: destination_marker.go -- sendBoundMarker
// Related: bound_legacy_wire_test.go -- the process, the neighbors and their wires
package reactor

import (
	"encoding/json"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestBoRRNamesTheLastUpdateOfItsSession asks for a BoRR and an EoRR on two sessions
// that were each sent one route.
//
// VALIDATES: the answer to the BoRR names the message ID of the UPDATE that left last on
// that session, which its sent event carries, and not that of the other session. The
// answer to the EoRR names none.
// PREVENTS: a process that reads its Adj-RIB-Out before it applied the sent event of a
// route ahead of the BoRR, and sends an EoRR on which the neighbor removes that route.
// MUTATION: in session_write.go, drop the assignment of wireWriter.lastUpdate.
func TestBoRRNamesTheLastUpdateOfItsSession(t *testing.T) {
	fixture := newBoundLegacyWireRIBFixture(t, false, false, false)
	named := make(map[uint64]struct{}, len(fixture.peers))
	for index, peer := range fixture.peers {
		route := fixture.requests[index]
		mark := func(action string) uint64 {
			t.Helper()
			output, err := fixture.client.UpdateRouteRequestResult(fixture.work, rpc.UpdateRouteInput{PeerSelector: route.PeerSelector,
				DestinationOwner: route.DestinationOwner, DestinationSession: route.DestinationSession, PeerMarker: action, MarkerFamily: "ipv4/unicast"})
			require.NoError(t, err)
			require.NotNil(t, output)
			frame := fixture.wires[index].next(t, fixture.work)
			require.NoError(t, frame.err)
			require.Equal(t, []string{action}, refreshWireLabels(t, frame.data))
			return output.LastUpdateID
		}
		require.Zero(t, mark("borr"), "nothing was published on this connection yet")

		// An UPDATE is published to the subscribers of sent messages through this callback.
		peer.session.onMessageReceived = func(*Session, netip.Addr, msgtype.MessageType, []byte, *wireu.WireUpdate, bgpctx.ContextID,
			rpc.MessageDirection, BufHandle, map[string]any, string, uint64) bool {
			return false
		}
		require.NoError(t, peer.session.SendUpdate(message.BuildEOR(family.IPv4Unicast)))
		frame := fixture.wires[index].next(t, fixture.work)
		require.NoError(t, frame.err)
		last := peer.session.sentReceipt.MessageID()
		require.NotZero(t, last)
		require.Equal(t, last, mark("borr"))
		require.Zero(t, mark("eorr"))
		named[last] = struct{}{}
	}
	require.Len(t, named, len(fixture.peers), "each session names its own UPDATE")
}

// TestSelectedBoRRNamesTheLastUpdate is the same for the markers of the selecting owner of
// an ordinary destination.
//
// VALIDATES: the receipt of a Begin names the last published UPDATE that is no selected
// output, also after the JSON framing that a forked bgp-rib reads. The receipt of an End
// names none.
// PREVENTS: an EoRR that leaves out a configured route whose sent event is on its way.
// MUTATION: in SelectRefresh, drop the write of output.LastUpdateID.
func TestSelectedBoRRNamesTheLastUpdate(t *testing.T) {
	const last = uint64(1<<53 + 1) // A float64 cannot hold it.
	fixture, input := selectedRefreshFixture(t)
	require.Zero(t, selectedRefreshCall(t, fixture, input).LastUpdateID, "no UPDATE left on this connection")
	fixture.peer.session.wireWriter.lastUnselected = last
	fixture.peer.session.wireWriter.lastUpdate = last + 1

	encoded, err := json.Marshal(selectedRefreshCall(t, fixture, input))
	require.NoError(t, err)
	var framed rpc.SelectRefreshOutput
	require.NoError(t, json.Unmarshal(encoded, &framed))
	require.Equal(t, last, framed.LastUpdateID)

	input.Action = rpc.SelectedRefreshEnd
	require.Zero(t, selectedRefreshCall(t, fixture, input).LastUpdateID)
}

// TestSelectedBoRRLeavesOutSelectedOutput has the selecting owner announce a route and
// withdraw it, after an UPDATE that the owner did not write.
//
// VALIDATES: the receipt of a Begin names the UPDATE that the owner did not write, and
// neither of its own. The answer to a bound BoRR names the last UPDATE of any kind. An
// UPDATE that the owner did not write is named again as soon as one leaves.
// PREVENTS: a refresh behind a large selected push that waits for the sent events of that
// push, and ends without an EoRR although nothing is missing.
// MUTATION: in noteUpdatePublishedHeld, set lastUnselected for every UPDATE.
func TestSelectedBoRRLeavesOutSelectedOutput(t *testing.T) {
	fixture, input := selectedRefreshFixture(t)
	session := fixture.peer.session
	session.onMessageReceived = func(*Session, netip.Addr, msgtype.MessageType, []byte, *wireu.WireUpdate, bgpctx.ContextID,
		rpc.MessageDirection, BufHandle, map[string]any, string, uint64) bool {
		return false
	}
	lastWritten := func() uint64 {
		session.holdWrites()
		defer session.releaseWrites()
		return session.lastUpdateHeld()
	}
	require.NoError(t, session.SendUpdate(message.BuildEOR(family.IPv4Unicast)))
	other := lastWritten()
	require.NotZero(t, other)

	route := fixture.route(t, 1, "192.0.2.79", 0, false)
	written, err := fixture.send(t, t.Context(), route)
	require.NoError(t, err)
	require.Equal(t, rpc.SelectedWritten, written.Results[0].Outcome)
	announced := lastWritten()
	require.Greater(t, announced, other)
	require.Equal(t, other, selectedRefreshCall(t, fixture, input).LastUpdateID)
	input.Action = rpc.SelectedRefreshEnd
	selectedRefreshCall(t, fixture, input)

	written, err = fixture.send(t, t.Context(), rpc.SelectedRoute{Family: route.Family, KeyNLRI: route.KeyNLRI,
		Revision: 2, Kind: rpc.SelectedRouteAbsent})
	require.NoError(t, err)
	require.Equal(t, rpc.SelectedAbsent, written.Results[0].Outcome)
	require.Greater(t, lastWritten(), announced)
	input.Action = rpc.SelectedRefreshBegin
	require.Equal(t, other, selectedRefreshCall(t, fixture, input).LastUpdateID)

	require.NoError(t, session.SendUpdate(message.BuildEOR(family.IPv4Unicast)))
	require.Greater(t, lastWritten(), other)
	require.Equal(t, lastWritten(), selectedRefreshCall(t, fixture, input).LastUpdateID)
}
