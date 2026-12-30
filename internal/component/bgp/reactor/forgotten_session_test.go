// Design: docs/architecture/bgp/structural-forwarding.md -- the end of a session that left a withdrawal to the store
// Related: forgotten_session.go -- withdrawForgotten
// Related: removed_path_relay_test.go -- the same removal while the forwarder knows the session
// Related: peer_ready_producer_test.go -- the fixture that runs the real plugins

package reactor

import (
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// everyRouteEligible answers for a receive store that has taken in no withdrawal yet.
func everyRouteEligible(t *testing.T) {
	t.Helper()
	ribevents.RegisterValidationLookup(func(ribevents.ValidationRoute, uint64) bool { return true }, nil)
}

// TestForgottenSessionLosesTheRouteItWithdrew ends the session of a source whose
// withdrawal the live forward left to the receive store. The forwarder handles the end
// before the store removes the route, so it knows the session no more when the change of
// the store comes. bgp-rs, bgp-rr and the writer are the real ones.
//
// VALIDATES: RFC 4271 Section 9.2. The client loses the route once the session has ended
// for every process, with no change of the store.
// PREVENTS: a client that keeps a dead route for as long as its own session lasts.
// Break: `if !record.removalLeft {` to `if record != nil {` in takeForgotten.
func TestForgottenSessionLosesTheRouteItWithdrew(t *testing.T) {
	for _, owner := range []string{"bgp-rs", "bgp-rr"} {
		t.Run(owner, func(t *testing.T) {
			// Runs after the server has stopped.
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
			everyRouteEligible(t)
			sourceSession := readyProducerAttachSource(t, f.source, proc)

			f.destination.resetAPISync([]string{owner})
			raiseTestReplayFence(f.destination, owner)
			session := readyProducerSession(f.destination)
			token := f.destination.initialReplayToken()
			client, err := plugin.SenderOf(owner).WithDestination(f.destination.sourceOwner, token)
			require.NoError(t, err)
			readyProducerOpen(t, proc, f.destination, session)
			readyProducerState(t, proc, f.destination, session, rpc.SessionStateUp, token)
			readyProducerAwaitSender(t, api, client, token, false)
			wire := func() []string {
				kinds := wireKinds(parseWireUpdates(t, f.conn.written()))
				return slices.DeleteFunc(kinds, func(kind string) bool { return kind == "end-of-rib" })
			}

			announce := f.publish(t, f.source, f.ctxID, syncOrderAnnounceBody)
			readyProducerReceive(t, proc, f.source, sourceSession, announce)
			require.Eventually(t, func() bool { return slices.Equal(wire(), []string{"announce"}) },
				5*time.Second, time.Millisecond, "the client is sent the route")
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
			require.Equal(t, []string{"announce"}, wire(), "the live forward leaves the withdrawal to the store")

			f.source.state.Store(int32(PeerStateStopped))
			readyProducerState(t, proc, f.source, sourceSession, rpc.SessionStateDown, 0)
			sourceSession.closeSourceReceipt()
			require.Eventually(t, func() bool { return slices.Equal(wire(), []string{"announce", "withdraw"}) },
				5*time.Second, time.Millisecond, "the client must lose the route that its source withdrew")
		})
	}
}

// TestForgottenSessionWaitsForItsLastLease ends a session that a process retains.
//
// VALIDATES: the routes of a session go only when no process can offer them any more, and
// only when the session left a withdrawal to the store. RFC 4724 Section 4.2: the routes
// that a process retains stay at the client.
// PREVENTS: a Graceful Restart that loses its retained routes at the client.
// Break: `if lease.retains() {` to `if lease == nil {` in takeForgotten.
func TestForgottenSessionWaitsForItsLastLease(t *testing.T) {
	for _, tc := range []struct {
		name            string
		withdrawn, kept bool
		want            []string
	}{
		{name: "a retained session", withdrawn: true, kept: true, want: []string{"announce"}},
		{name: "a session that nobody retains", withdrawn: true, want: []string{"announce", "withdraw"}},
		{name: "a session that left nothing to the store", want: []string{"announce"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := ownershipRailNew(t, nil)
			t.Cleanup(func() { ribevents.RegisterValidationLookup(nil, nil) })
			everyRouteEligible(t)
			api := &reactorAPIAdapter{r: f.r}
			wire := func() []string { return wireKinds(parseWireUpdates(t, f.conn.written())) }
			settled := func() []string {
				require.NoError(t, f.r.fwdPool.Barrier(t.Context()))
				return wire()
			}
			announce := f.publish(t, f.source, f.ctxID, syncOrderAnnounceBody)
			require.NoError(t, api.forwardUpdateCore(announce, f.id, []*Peer{f.destination}, replayFenceSource(f.source, false)))
			require.Equal(t, []string{"announce"}, settled())
			if tc.withdrawn {
				withdraw := f.publish(t, f.source, f.ctxID, syncOrderWithdrawBody)
				selected, denied, refused, err := forwardValidationWire(withdraw)
				require.NoError(t, err)
				require.Nil(t, selected, "the store still holds the route, so the live forward has nothing to send")
				require.Nil(t, denied)
				require.Nil(t, refused)
			}
			owner, err := plugin.NewSelectedOwner(plugin.SenderOf("bgp-rs"), t.Context().Done(), nil)
			require.NoError(t, err)
			receipt := f.source.currentSession().sourceReceiptID()
			lease, err := sourceReceipts.acquire(receipt, owner)
			require.NoError(t, err)
			require.NoError(t, lease.retain())

			f.source.state.Store(int32(PeerStateStopped))
			f.source.currentSession().closeSourceReceipt()
			require.Equal(t, []string{"announce"}, settled(), "the process still retains the session")
			if !tc.kept {
				require.NoError(t, sourceReceipts.releaseOwned(t.Context(), receipt, owner))
			}
			require.Equal(t, tc.want, settled())
			require.NoError(t, sourceReceipts.releaseOwned(t.Context(), receipt, owner))
		})
	}
}

// TestForgottenSessionLeavesOwedRoutesToTheDeparture asks for the routes of an ended
// session that a client still holds, while the client owes a decision on its one route.
//
// VALIDATES: a route that the departure of that session owes is left out. It stays in when
// it is owed for another reason, when only an election or the departure of an older session
// excludes the source, and toward an ADD-PATH client.
// PREVENTS: a second list of a full table for each slow client, and elections that start
// again for it. Also a client that keeps a route because its record was taken for one of a
// departure.
// Break: `return exclusion.departed >= owner.generation` to `return false` in departureTakes.
func TestForgottenSessionLeavesOwedRoutesToTheDeparture(t *testing.T) {
	const ended = 7 // the generation of the session that ended
	for _, tc := range []struct {
		name      string
		addPath   bool
		owed      bool
		exclusion adjOutExclusion // of the source, none when its generation is zero
		left      bool
	}{
		{name: "owed by the departure", owed: true, exclusion: adjOutExclusion{generation: ended, departed: ended}, left: true},
		{name: "not owed"},
		{name: "owed for another reason", owed: true},
		{name: "excluded by an election", owed: true, exclusion: adjOutExclusion{generation: ended}},
		{name: "owed by the departure of an older session", owed: true, exclusion: adjOutExclusion{generation: ended - 1, departed: ended - 1}},
		{name: "owed by the departure with ADD-PATH", addPath: true, owed: true, exclusion: adjOutExclusion{generation: ended, departed: ended}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var r *Reactor
			var client *Peer
			// RFC 7911 Section 3: the Path Identifier, then the prefix. Zero is the one
			// identifier whose path has the key of the record that owes the prefix.
			wire := []byte{0, 0, 0, 0, 24, 192, 0, 2}
			if tc.addPath {
				r, client, _ = recoveryAddPathRail(t)
			} else {
				r, _, client, _, _ = newSyncOrderRail(t)
				client.testInitialSync().sendingInitialRoutes.Store(0)
				wire = wire[4:]
			}
			source := recoveryAdvertiseFailed(t, r, client, ownershipRailBody(family.IPv4Unicast, false, wire, 0))
			session := client.currentSession()

			table := &client.adjOut
			table.mu.Lock()
			held := len(table.routes)
			var receipt uint64
			for key, entry := range table.routes {
				entry.owner.generation = ended
				receipt = entry.owner.sourceReceipt
				if !tc.owed {
					continue
				}
				key.path.received = 0 // An ADD-PATH client is owed the prefix (oweDeparture).
				record := table.owe(key, session, family.IPv4Unicast, []byte{24, 192, 0, 2})
				if tc.exclusion.generation != 0 {
					exclusion := tc.exclusion
					exclusion.source = source.sourceOwner
					record.exclude(exclusion)
				}
			}
			table.mu.Unlock()
			require.Equal(t, 1, held)

			paths, _ := table.pathsOfReceipt(session, receipt)
			if tc.left {
				require.Empty(t, paths)
			} else {
				require.Len(t, paths, 1)
			}
		})
	}
}

// TestRemovalAfterTheSessionEndedIsNotLeft judges a withdrawal whose session ended, for
// every process too, while the forward asked the store.
//
// VALIDATES: the forward refuses the UPDATE as one of an ended source, and its caller
// then withdraws the route itself (withdrawAfterSourceEnd).
// PREVENTS: a withdrawal left to the store after the last check of the session, which
// nothing would send.
// Break: `if !record.deliveryOpen {` to `if record.id == 0 {` in noteRemovalLeft.
func TestRemovalAfterTheSessionEndedIsNotLeft(t *testing.T) {
	f := ownershipRailNew(t, nil)
	t.Cleanup(func() { ribevents.RegisterValidationLookup(nil, nil) })
	everyRouteEligible(t)
	withdraw := f.publish(t, f.source, f.ctxID, syncOrderWithdrawBody)
	owner, err := plugin.NewSelectedOwner(plugin.SenderOf("bgp-rs"), t.Context().Done(), nil)
	require.NoError(t, err)
	_, err = sourceReceipts.acquire(withdraw.SourceReceipt, owner) // Keeps the record.
	require.NoError(t, err)
	f.source.state.Store(int32(PeerStateStopped))
	f.source.currentSession().closeSourceReceipt()
	_, _, _, err = forwardValidationWire(withdraw)
	require.ErrorIs(t, err, errForwardNoSource)
	require.NoError(t, sourceReceipts.releaseOwned(t.Context(), withdraw.SourceReceipt, owner))
}
