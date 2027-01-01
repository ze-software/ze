// Design: docs/architecture/update-building.md -- duplicate evidence of received routes in the shared Adj-RIB-Out.
// Related: session_ownership_received.go -- comparesReceived and holdsReceived.
// Related: rfc4271_received_duplicate_test.go -- the same comparison on the reload, selected and recovery rails.
// Related: selected_origin_duplicate_test.go -- the local-origin twin of the PATHS-LIMIT case.
package reactor

import (
	"encoding/binary"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestValidationRelayAfterInitialRelay relays one stored route through the real
// relay rail with the marks a process sets.
//
// VALIDATES: a relay marked ValidationChange writes nothing when an initial
// relay already carried the same UPDATE with the same bytes, and is written
// when the bytes differ. An unmarked relay is always written.
// PREVENTS: each route whose import validation lands during a client's peer-up
// replay reaching that client twice, and the mark's comparison silencing a
// process that answers a refresh with relay-stored-route (RFC 2918 Section 4).
func TestValidationRelayAfterInitialRelay(t *testing.T) {
	rail := newOwedRail(t)
	rail.destination.settings.ExportPolicy = mustPolicy(t, nil, routepolicy.FinalAccept)
	rail.destination.refreshForwardFacts()
	session := rail.source.currentSession()
	original := captureRecoveryFixtureOrigin(t, rail.source, session, rail.source.sendCtxID)
	route := rpc.StoredRoute{SourcePeer: original.address.String(), SourceOwner: original.owner, SourceReceipt: original.receipt,
		SourceConnectionID: session.connectionID, SourcePolicyEpoch: rail.source.sourcePolicyEpoch.Load(),
		Family: family.IPv4Unicast.String(), MsgID: 7, NLRIFraming: rpc.NLRIFramingPrefixOnly,
		Attr: []byte{0x40, 0x01, 0x01, 0x00, 0x40, 0x02, 0x00, 0x40, 0x03, 0x04, 0xc0, 0x00, 0x02, 0x01}, NextHop: []byte{0xc0, 0x00, 0x02, 0x01}, NLRI: syncOrderPrefixWire}
	api := &reactorAPIAdapter{r: rail.r}
	relay := func(initial, validation bool, want int, why string) {
		t.Helper()
		route.InitialUpdate, route.ValidationChange = initial, validation
		require.NoError(t, api.relayRoutesToPeers(t.Context(), rail.destination.Settings().Address, []*Peer{rail.destination},
			[]rpc.StoredRoute{route}, plugin.OperatorSender(), nil, relayReplay{}))
		require.NoError(t, rail.r.fwdPool.barrierPeer(t.Context(), rail.destination.Settings().PeerKey()))
		require.Len(t, recoveryWrittenUpdates(t, rail.conn.written()), want, why)
	}

	relay(true, false, 1, "the peer-up replay is written")
	relay(false, true, 1, "the validation relay repeats what the replay carried")
	relay(false, false, 2, "a relay with no mark is always written")

	relay(true, false, 3, "a second initial relay is always written")
	route.Attr = slices.Concat(route.Attr, []byte{0xc0, 0x08, 0x04, 0xfd, 0xe8, 0x00, 0x01}) // COMMUNITIES 65000:1.
	relay(false, true, 4, "a validation relay with other attributes is written")
	written := recoveryWrittenUpdates(t, rail.conn.written())
	_, _, community, found := attribute.AttrFind(written[3].PathAttributes, attribute.AttrCommunity)
	require.True(t, found)
	require.Equal(t, []byte{0xfd, 0xe8, 0, 1}, community)
}

// TestSelectedReceivedDuplicateWithPathsLimit sends a received selected route
// to an ADD-PATH peer with a PATHS-LIMIT, so the write is filtered a second
// time after the limit.
//
// VALIDATES: a repeat is retained with nothing written, a changed attribute is
// written under the same outgoing Path Identifier, and the absence withdraws
// that identifier.
// PREVENTS: the second filter pass losing the retained slot or its identifier,
// which would announce the route again or leave it at the peer.
func TestSelectedReceivedDuplicateWithPathsLimit(t *testing.T) {
	f := newSelectedWriterFixture(t, true)
	f.peer.session.pathsLimit = newPathsLimitAdmission(map[family.Family]uint16{family.IPv4Unicast: 2},
		map[family.Family]capability.AddPathMode{family.IPv4Unicast: capability.AddPathSend}, capability.AddPathSend)
	route := f.route(t, 1, "192.0.2.79", 0, false)
	require.Equal(t, rpc.SelectedWritten, receivedSubmit(t, f, route, false))

	before := f.conn.written()
	require.Len(t, updateBodies(t, before), 1)
	route.Revision = 2
	require.Equal(t, rpc.SelectedUnchanged, receivedSubmit(t, f, route, false))
	require.Equal(t, before, f.conn.written(), "a route the peer already holds was announced again")
	require.Len(t, f.peer.adjOut.routes, 1)

	changed := *route.Route
	changed.Attr = slices.Concat(changed.Attr, []byte{0xc0, 0x08, 0x04, 0xfd, 0xe8, 0x00, 0x01}) // COMMUNITIES 65000:1.
	route.Route, route.Revision = &changed, 3
	require.Equal(t, rpc.SelectedWritten, receivedSubmit(t, f, route, false), "a changed attribute must be written")

	absent := rpc.SelectedRoute{Family: route.Family, KeyNLRI: route.KeyNLRI, Revision: 4, Kind: rpc.SelectedRouteAbsent}
	answer, err := f.send(t, t.Context(), absent)
	require.NoError(t, err)
	require.Equal(t, rpc.SelectedAbsent, answer.Results[0].Outcome)

	bodies := updateBodies(t, f.conn.written())
	require.Len(t, bodies, 3)
	// RFC 7911 Section 3: the four-octet Path Identifier precedes each NLRI.
	framed := func(body []byte) []byte {
		return body[4+int(binary.BigEndian.Uint16(body[2:4])):]
	}
	announced := framed(bodies[0])
	require.Equal(t, route.KeyNLRI, announced[4:])
	require.Equal(t, announced, framed(bodies[1]), "the changed route keeps its outgoing identifier")
	community, found := bodyPathAttr(t, bodies[1], byte(attribute.AttrCommunity))
	require.True(t, found)
	require.Equal(t, []byte{0xfd, 0xe8, 0, 1}, community)
	withdrawn := bodies[2][2 : 2+int(binary.BigEndian.Uint16(bodies[2][:2]))]
	require.Equal(t, announced, withdrawn, "the absence withdraws the advertised identifier")
	require.Empty(t, f.peer.adjOut.routes)
}

// TestRecoveryDecisionAfterResendComparesBytes gives a peer a route by a peer-up
// replay from bgp-rib, which names no source receipt. It sends the route again as a
// refresh does, and then offers it as the decision of a recovery round, first with
// the same bytes and then with another MED.
//
// VALIDATES: the refresh leaves a digest in the slot, so the decision writes nothing
// for equal bytes and writes the changed ones.
// PREVENTS: a peer that keeps the old attributes of an elected route after an export
// change, as GRACEFUL_SHUTDOWN in a stop drain is (RFC 4271 Section 9.1.3).
func TestRecoveryDecisionAfterResendComparesBytes(t *testing.T) {
	rail := newOwedRail(t)
	owedRailInitialReplay(t, rail, 7)
	written := recoveryWrittenUpdates(t, rail.conn.written())
	require.Len(t, written, 1)
	sent := fwdPackUpdateBody(written[0])
	replayed, held := adjOutTestEntry(rail.destination)
	require.True(t, held)
	require.Zero(t, replayed.owner.sourceReceipt, "guard: the replay names no source receipt")
	require.NotEmpty(t, replayed.signature, "guard: the replay leaves a digest")

	resend := fwdItem{originated: true, authority: adjOutExpected, expectedMessage: replayed.revision,
		sourcePolicyEpoch: replayed.owner.policyEpoch}
	adjOutTestSend(t, rail.destination, nil, &resend, append([]byte(nil), sent...))
	require.Len(t, recoveryWrittenUpdates(t, rail.conn.written()), 2, "a refresh always writes")
	resent, held := adjOutTestEntry(rail.destination)
	require.True(t, held)
	require.Equal(t, replayed.signature, resent.signature, "the same bytes leave the same digest")

	decide := func(body []byte) {
		t.Helper()
		owner := resent.owner
		item := fwdItem{authority: adjOutRecovery, receivedPeer: owner.source,
			receivedGeneration: owner.generation, sourcePolicyEpoch: owner.policyEpoch,
			sourceMessageID: owner.message}
		adjOutTestSend(t, rail.destination, owner.source, &item, body)
	}
	decide(append([]byte(nil), sent...))
	require.Len(t, recoveryWrittenUpdates(t, rail.conn.written()), 2, "the peer already holds the elected route")
	decide(ownershipRailBody(family.IPv4Unicast, false, syncOrderPrefixWire, 77))
	written = recoveryWrittenUpdates(t, rail.conn.written())
	require.Len(t, written, 3, "the elected route has other attributes now")
	_, _, med, found := attribute.AttrFind(written[2].PathAttributes, attribute.AttrMED)
	require.True(t, found)
	require.Equal(t, []byte{0, 0, 0, 77}, med)
}

// TestReloadRelayTakesOverSelectedSlot offers the received UPDATE a selecting
// process wrote again, with the same bytes, on the rail of a policy reload.
//
// VALIDATES: the relay is written and the slot stops carrying the selection.
// PREVENTS: the selecting process withdrawing, when it ends, a route that
// another process now serves to the peer (retireSelected).
func TestReloadRelayTakesOverSelectedSlot(t *testing.T) {
	f := newSelectedWriterFixture(t, false)
	require.Equal(t, rpc.SelectedWritten, receivedSubmit(t, f, f.route(t, 1, "192.0.2.79", 0, false), false))
	bodies := updateBodies(t, f.conn.written())
	require.Len(t, bodies, 1)
	entry, held := adjOutTestEntry(f.peer)
	require.True(t, held)
	require.True(t, entry.hasSelection())

	owner := entry.owner
	item := fwdItem{authority: adjOutForwarded, relay: fwdRelayPolicyReload, receivedPeer: owner.source,
		receivedGeneration: owner.generation, sourcePolicyEpoch: owner.policyEpoch,
		sourceReceipt: owner.sourceReceipt, sourceMessageID: owner.message}
	body := append([]byte(nil), bodies[0]...)
	adjOutTestSend(t, f.peer, owner.source, &item, body)

	bodies = updateBodies(t, f.conn.written())
	require.Len(t, bodies, 2, "a slot another rail's selection holds must be taken over by a write")
	require.Equal(t, body, bodies[1])
	entry, held = adjOutTestEntry(f.peer)
	require.True(t, held)
	require.False(t, entry.hasSelection(), "the selection must not outlive the takeover")
	require.True(t, adjOutSameReceivedUpdate(owner, entry.owner), "the two writes carry the same received UPDATE")
}

// TestRecoveryDecisionKeepsSelectedSlot offers the received UPDATE a selecting
// process wrote again, with the same bytes, as the decision of a recovery
// round. The selecting process then withdraws the route.
//
// VALIDATES: the decision writes nothing and leaves the selection on the slot,
// so the process's own absence still withdraws the route.
// PREVENTS: a recovery decision taking the slot from the selecting process,
// whose later withdrawal would then be refused (adjOutWrite.allow) while the
// peer keeps the route.
func TestRecoveryDecisionKeepsSelectedSlot(t *testing.T) {
	f := newSelectedWriterFixture(t, false)
	route := f.route(t, 1, "192.0.2.79", 0, false)
	require.Equal(t, rpc.SelectedWritten, receivedSubmit(t, f, route, false))
	bodies := updateBodies(t, f.conn.written())
	require.Len(t, bodies, 1)
	entry, held := adjOutTestEntry(f.peer)
	require.True(t, held)
	require.True(t, entry.hasSelection())

	owner := entry.owner
	item := fwdItem{authority: adjOutRecovery, receivedPeer: owner.source,
		receivedGeneration: owner.generation, sourcePolicyEpoch: owner.policyEpoch,
		sourceReceipt: owner.sourceReceipt, sourceMessageID: owner.message}
	adjOutTestSend(t, f.peer, owner.source, &item, append([]byte(nil), bodies[0]...))

	require.Len(t, updateBodies(t, f.conn.written()), 1, "the peer already holds the elected route")
	entry, held = adjOutTestEntry(f.peer)
	require.True(t, held)
	require.True(t, entry.hasSelection(), "the decision must leave the slot to its selecting process")

	absent := rpc.SelectedRoute{Family: route.Family, KeyNLRI: route.KeyNLRI, Revision: 2, Kind: rpc.SelectedRouteAbsent}
	answer, err := f.send(t, t.Context(), absent)
	require.NoError(t, err)
	require.Equal(t, rpc.SelectedAbsent, answer.Results[0].Outcome)
	bodies = updateBodies(t, f.conn.written())
	require.Len(t, bodies, 2, "the selecting process's absence must reach the peer")
	withdrawn := bodies[1][2 : 2+int(binary.BigEndian.Uint16(bodies[1][:2]))]
	require.Equal(t, route.KeyNLRI, withdrawn)
	require.Empty(t, f.peer.adjOut.routes)
}
