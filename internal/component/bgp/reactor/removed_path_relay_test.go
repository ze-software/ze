// Design: docs/architecture/bgp/structural-forwarding.md -- receive validation and cache changes
// Related: relay_retire_original.go -- queueEndedRemoval
// Related: peer_ready_producer_test.go -- the fixture that runs the real plugins

package reactor

import (
	"encoding/hex"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestRemovedPathIsWithdrawnFromTheClient has a source withdraw a validated route
// while the receive store has not taken that UPDATE yet, so the live forward leaves the
// withdrawal to the store. The store, bgp-rs or bgp-rr, and the writer are the real ones.
//
// VALIDATES: RFC 4271 Section 3.1. The client loses the route once the store removed it,
// also when the session of the source ended in between.
// PREVENTS: a withdrawal that names no source session, which the engine refused
// (bgp-rs) or the reflector dropped (bgp-rr). The client then kept the route, and sent
// traffic to a dead path, for as long as its own session lasted.
func TestRemovedPathIsWithdrawnFromTheClient(t *testing.T) {
	for _, owner := range []string{"bgp-rs", "bgp-rr"} {
		for _, ended := range []bool{false, true} {
			name := owner + "/source up"
			if ended {
				name = owner + "/source ended"
			}
			t.Run(name, func(t *testing.T) {
				removedPathIsWithdrawn(t, owner, ended)
			})
		}
	}
}

// readyProducerOpen delivers the OPEN that peer sent, as the engine does before the
// session comes up. It carries no Multiprotocol capability, so it offers IPv4 unicast.
func readyProducerOpen(t *testing.T, proc *process.Process, peer *Peer, session *Session) {
	t.Helper()
	require.NoError(t, proc.Bridge().DeliverStructured([]any{&rpc.StructuredEvent{
		PeerAddress: peer.addrString, PeerAS: rpc.RemoteASOf(peer.PeerAS()), PeerOwner: peer.sourceOwner,
		ConnectionID: session.connectionID, EventType: rpc.EventKindOpen, Direction: rpc.DirectionReceived,
		RawMessage: &bgptypes.RawMessage{RawBytes: validOpenBody()},
	}}))
}

func removedPathIsWithdrawn(t *testing.T, owner string, ended bool) {
	t.Helper()
	// Runs after the server has stopped: the gate of the store goes with it.
	t.Cleanup(func() { ribevents.RegisterValidationLookup(nil, nil) })
	f := ownershipRailNew(t, nil)
	f.source.settings.RSClient = owner == "bgp-rs"
	f.destination.settings.RSClient = owner == "bgp-rs"
	f.destination.settings.RouteReflectorClient = owner == "bgp-rr"
	f.source.refreshForwardFacts()
	f.destination.refreshForwardFacts()
	f.destination.settings.Bus = testBusBlockForGrants(readyProducerOutputGrant(owner))
	api, proc := readyProducerServer(t, f.r, owner)
	api.forwarded = make(chan []uint64, 8) // Set before the first event, which starts the forwards.
	store := api.server.ProcessManager().Get("bgp-adj-rib-in")
	require.NotNil(t, store)
	fixtureRIBCommand(t, api.server, "request bgp adj-rib-in enable-validation")
	sourceSession := readyProducerAttachSource(t, f.source, store, proc)

	f.destination.resetAPISync([]string{owner})
	raiseTestReplayFence(f.destination, owner)
	session := readyProducerSession(f.destination)
	token := f.destination.initialReplayToken()
	client, err := plugin.SenderOf(owner).WithDestination(f.destination.sourceOwner, token)
	require.NoError(t, err)
	// bgp-rr relays a changed route only in a family that the OPEN of the client offers.
	readyProducerOpen(t, proc, f.destination, session)
	readyProducerState(t, proc, f.destination, session, rpc.SessionStateUp, token)
	readyProducerAwaitSender(t, api, client, token, false)

	// The store reports a new route twice, as pending and as accepted, so the client can
	// be sent the same announcement more than once. bgp-rs also ends its replay with an
	// End-of-RIB marker. Only the changes of the route count here.
	wire := func() []string {
		kinds := wireKinds(parseWireUpdates(t, f.conn.written()))
		return slices.Compact(slices.DeleteFunc(kinds, func(kind string) bool { return kind == "end-of-rib" }))
	}
	t.Cleanup(func() {
		if t.Failed() {
			t.Log("the client was sent", wireKinds(parseWireUpdates(t, f.conn.written())))
		}
	})
	announce := f.publish(t, f.source, f.ctxID, syncOrderAnnounceBody)
	readyProducerReceive(t, store, f.source, sourceSession, announce)
	readyProducerReceive(t, proc, f.source, sourceSession, announce)
	fixtureRIBCommand(t, api.server, "request bgp adj-rib-in accept-routes",
		f.source.Settings().Address.String(), "ipv4/unicast", "192.0.2.0/24", "0", "1",
		strconv.FormatUint(announce.WireUpdate.MessageID(), 10),
		strconv.FormatUint(f.source.sourceOwner, 10), strconv.FormatUint(sourceSession.connectionID, 10))
	require.Eventually(t, func() bool { return slices.Equal(wire(), []string{"announce"}) },
		5*time.Second, time.Millisecond, "the client is sent the validated route")

	// The forwarder takes the withdrawal ahead of the store.
	withdraw := f.publish(t, f.source, f.ctxID, syncOrderWithdrawBody)
	readyProducerReceive(t, proc, f.source, sourceSession, withdraw)
	deadline := time.After(5 * time.Second)
	for taken := false; !taken; {
		select {
		case ids := <-api.forwarded:
			taken = slices.Contains(ids, withdraw.WireUpdate.MessageID())
		case <-deadline:
			t.Fatal("the withdrawal never reached the live forward")
		}
	}
	require.Equal(t, []string{"announce"}, wire(), "the live forward leaves the withdrawal to the store, which still holds the route")

	if ended {
		f.source.state.Store(int32(PeerStateStopped))
	}
	readyProducerReceive(t, store, f.source, sourceSession, withdraw)
	require.Eventually(t, func() bool { return slices.Equal(wire(), []string{"announce", "withdraw"}) },
		5*time.Second, time.Millisecond, "the client must lose the route that the store removed")
}

// TestEndedRemovalStopsAtItsMessage relays the removal of a path of an ended source to
// a client that holds a version of it.
//
// VALIDATES: the message ID of the removal bounds it. A version that the source
// announced after it stays, and so does the same prefix from another source. The
// removal that covers the version withdraws it.
// PREVENTS: a late removal that takes a newer route from the client.
func TestEndedRemovalStopsAtItsMessage(t *testing.T) {
	f := ownershipRailNew(t, nil)
	announce := f.publish(t, f.source, f.ctxID, syncOrderAnnounceBody)
	api := &reactorAPIAdapter{r: f.r}
	require.NoError(t, api.forwardUpdateCore(announce, f.id, []*Peer{f.destination}, replayFenceSource(f.source, false)))
	wire := func() []string { return wireKinds(parseWireUpdates(t, f.conn.written())) }
	require.Eventually(t, func() bool { return slices.Equal(wire(), []string{"announce"}) }, 5*time.Second, time.Millisecond)

	// The other source sent the same prefix, which the client was not given.
	other := f.publish(t, f.other, f.ctxID, syncOrderAnnounceBody)
	removal := func(source *Peer, update *ReceivedUpdate, message uint64) {
		t.Helper()
		require.NoError(t, api.RelayStoredRoute(f.destination.Settings().Address, []rpc.StoredRoute{{
			SourcePeer: source.addrString, SourceOwner: update.SourceOwner, SourceReceipt: update.SourceReceipt,
			SourceConnectionID: source.currentSession().connectionID, Family: family.IPv4Unicast.String(),
			NLRIHex: hex.EncodeToString(syncOrderPrefixWire), NLRIFraming: rpc.NLRIFramingPrefixOnly,
			MsgID: message, Withdraw: true, ValidationChange: true,
		}}, plugin.OperatorSender()))
		require.NoError(t, f.r.fwdPool.Barrier(t.Context()))
	}
	f.source.state.Store(int32(PeerStateStopped))
	f.other.state.Store(int32(PeerStateStopped))
	held := announce.WireUpdate.MessageID()

	removal(f.source, announce, held-1)
	require.Equal(t, []string{"announce"}, wire(), "the client holds a version newer than the removal")
	removal(f.other, other, other.WireUpdate.MessageID())
	require.Equal(t, []string{"announce"}, wire(), "the client holds the route of another source")
	removal(f.source, announce, held)
	require.Equal(t, []string{"announce", "withdraw"}, wire(), "the removal covers the version that the client holds")
}
