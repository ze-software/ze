// Design: docs/architecture/api/process-protocol.md -- a receive grant belongs to one peer of one network instance
// Related: source_receipt_live.go -- liveSourceReceiveGranted
// Related: recovery_owed.go -- ownerReceives, decide
// Related: relay_recovery.go -- recoverySources, recoverySurvivorPolicyStale, lookupRecovery
// Related: reactor_readvertise.go -- runExplicitReadvertisePass
// Related: vrf_relay_test.go -- vrfRelayReactor, addParsedPeer, publishVRFRelayGraph

package reactor

import (
	"context"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// VALIDATES: the receive grant of one peer admits a live write of that peer's
// route alone, when a peer of another instance has the same address.
// PREVENTS: a default-instance grant serving the VRF peer at its address, and a
// VRF peer refused the grant written on it.
// Break: Receivers in place of ReceiversInInstance in liveSourceReceiveGranted.
func TestReceiveGrantServesOneInstance(t *testing.T) {
	for _, granted := range []string{"", vrfRelayRed} {
		t.Run("granted in instance "+granted, func(t *testing.T) {
			r := vrfRelayReactor(t)
			r.testBusEndpoints = []busgraph.BusParticipantInput{testBusEndpointAll("rib")}
			owner, done := sourceReceiptOwner(t)
			defer close(done)

			var store sourceReceiptStore
			peers := make(map[string]*Peer)
			receipts := make(map[string]*liveSourceReceipt)
			for _, instance := range []string{"", vrfRelayRed} {
				peer, facts := sourceReceiptFixture(t)
				peer.settings.NetworkInstance = instance
				peer.settings.Bus = testBusNone()
				if instance == granted {
					peer.settings.Bus = testBusSourceLease("rib")
				}
				peer.settings.BusOrigin = busgraph.BusOriginWritten
				peer.SetReactor(r)
				r.mu.Lock()
				r.peerMapLocked(instance)[peer.settings.PeerKey()] = peer
				r.mu.Unlock()
				live, err := store.issue(facts)
				require.NoError(t, err)
				t.Cleanup(live.close)
				peers[instance], receipts[instance] = peer, live
			}
			require.Equal(t, peers[""].addrString, peers[vrfRelayRed].addrString, "the fixture needs one address twice")

			graph := publishVRFRelayGraph(t, r)
			for instance, peer := range peers {
				receivers := graph.ReceiversInInstance(instance, events.LookupNamespaceID(bgpevents.Namespace),
					events.LookupEventTypeID(bgpevents.EventUpdate), events.DirReceived, peer.addrString)
				if instance == granted {
					require.Contains(t, receivers, "rib")
				} else {
					require.NotContains(t, receivers, "rib")
				}
			}

			for instance, peer := range peers {
				write, err := store.beginLive(receipts[instance].ID(), owner, peer.sourcePolicyEpoch.Load())
				if instance != granted {
					require.Error(t, err, "instance %q holds no grant", instance)
					continue
				}
				require.NoError(t, err, "instance %q holds the grant", instance)
				write.complete()
			}
		})
	}
}

// newRedOwedRail is an owedRail whose source and destination are in red, beside
// a second red source that offers the same prefixes.
func newRedOwedRail(t *testing.T) (*owedRail, *Peer, recoveryFixtureOrigin) {
	t.Helper()
	rail := newOwedRail(t)
	other := NewPeer(&PeerSettings{Address: netip.MustParseAddr("192.0.2.72"), Port: 179, LocalAS: 65000, PeerAS: 65072})
	acceptingPolicies(t, other.settings)
	session := sourceSessionFixture(t, other)
	other.SetReactor(rail.r)
	rail.r.mu.Lock()
	rail.r.peers[other.settings.PeerKey()] = other
	rail.r.mu.Unlock()
	attachRecoveryOwner(t, rail.r, other)
	moveToRenewInstance(t, rail.r, rail.source, rail.destination, other)
	return rail, other, captureRecoveryFixtureOrigin(t, other, session, rail.source.sendCtxID)
}

// VALIDATES: when the source of a prefix withdraws it, a client in a VRF gets
// the route another source of that VRF still offers, elected by the store of
// that VRF.
// PREVENTS: the client losing a prefix that is still reachable.
// Breaks, each alone: Receivers in ownerReceives (no election is asked for);
// no NetworkInstance in decide's request (the default store is asked);
// a.r.peers in recoverySources (the survivor is judged to have no session).
func TestVRFClientKeepsPrefixAnotherSourceOffers(t *testing.T) {
	rail, other, origin := newRedOwedRail(t)
	p := []byte{24, 192, 0, 2}
	rail.forward(t, false, p)
	require.Len(t, recoveryWrittenUpdates(t, rail.conn.written()), 1)

	rail.forward(t, true, p)
	request := rail.request(t)
	require.Equal(t, vrfRelayRed, request.NetworkInstance, "the election belongs to the client's VRF")
	require.Equal(t, p, request.Keys[0].NLRI)
	rail.release <- owedSurvivor(origin, other.sourcePolicyEpoch.Load(), p)

	lowEventually(t, func() bool { return len(rail.owed()) == 0 }, "the election decided the prefix")
	updates := recoveryWrittenUpdates(t, rail.conn.written())
	require.Len(t, updates, 2)
	require.Equal(t, p, updates[1].NLRI, "the other source's route replaces the withdrawn one")
	require.Empty(t, updates[1].WithdrawnRoutes)
}

// VALIDATES: a route of a VRF source admitted under an import policy that was
// since replaced is no replacement, so the client gets the withdrawal.
// PREVENTS: the prefix staying owed, elected again in every round, while the
// client keeps a route its source withdrew.
// Break: a.r.peers in recoverySurvivorPolicyStale.
func TestVRFSurvivorOfAnOldImportPolicyIsNotElected(t *testing.T) {
	rail, other, origin := newRedOwedRail(t)
	admitted := other.sourcePolicyEpoch.Load()
	other.advanceSourcePolicyEpoch()
	require.NotEqual(t, admitted, other.sourcePolicyEpoch.Load())

	p := []byte{24, 192, 0, 2}
	rail.forward(t, false, p)
	rail.forward(t, true, p)
	rail.request(t)
	rail.release <- owedSurvivor(origin, admitted, p)

	lowEventually(t, func() bool { return len(rail.owed()) == 0 }, "the election decided the prefix")
	updates := recoveryWrittenUpdates(t, rail.conn.written())
	require.Len(t, updates, 2)
	require.Equal(t, p, updates[1].WithdrawnRoutes)
	require.Empty(t, updates[1].NLRI)
}

// vrfStoreCall is one command a store was asked, and the instance it ran in.
type vrfStoreCall struct{ command, instance string }

// vrfStore records what a receive or recovery store is asked.
type vrfStore struct {
	mu    sync.Mutex
	calls []vrfStoreCall
}

func (s *vrfStore) record(command, instance string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, vrfStoreCall{command: command, instance: instance})
}

func (s *vrfStore) asked() []vrfStoreCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]vrfStoreCall(nil), s.calls...)
}

// isolateVRFStores restores the plugin registry and the reports after t, and
// has the dispatcher know the red instance.
func isolateVRFStores(t *testing.T) {
	t.Helper()
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })
	t.Cleanup(command.ReplaceNetworkInstancesForTest(func() []command.NetworkInstance {
		return []command.NetworkInstance{{Name: vrfRelayRed, TableID: 1001}}
	}))
}

// VALIDATES: an election asked of a RIB in another process runs in the
// client's VRF.
// PREVENTS: the default instance's store answering for a VRF, which withdraws
// a prefix the VRF still has, or offers a route of the default instance.
// Break: no Instance in the CommandContext of lookupRecovery.
func TestRecoveryCommandRunsInTheClientInstance(t *testing.T) {
	isolateVRFStores(t)
	require.Nil(t, ribevents.RecoveryProvider(), "the lookup must take the command path")
	const name = "vrf-recovery-store"
	p := []byte{24, 192, 0, 2}
	store := &vrfStore{}
	(&endedReloadFixture{t: t}).register(name, func(plug *sdk.Plugin) *sdk.Registration {
		plug.OnExecuteInstanceCommand(func(instance sdk.CommandInstance, _, asked string, _ []string, _ string, _ []sdk.PipeOperation) (string, any, error) {
			store.record(asked, instance.Name)
			return rpc.StatusDone, []ribevents.RecoveryOutcome{{NLRI: p, Withdraw: true}}, nil
		})
		return &sdk.Registration{Sends: testAllBGPSendDecls(), Receives: testAllBGPReceiveDecls(),
			Commands: []sdk.CommandDecl{{Name: recoveryCommandName, Instance: true}}}
	})
	r := vrfRelayReactor(t)
	r.testBusEndpoints = nil
	process := policyFinalPluginServer(t, r, name).ProcessManager().Get(name)
	require.NotNil(t, process)
	require.NotNil(t, process.Bridge())
	lowEventually(t, process.Bridge().HasExecuteCommand, "the store publishes its command callback")

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	outcomes, err := (&reactorAPIAdapter{r: r}).lookupRecovery(ctx, &ribevents.RecoveryRequest{
		NetworkInstance: vrfRelayRed, Destination: netip.MustParseAddr("192.0.2.2"), DestinationOwner: 7,
		Family: family.IPv4Unicast, Keys: []ribevents.RecoveryKey{{NLRI: p}},
	})
	require.NoError(t, err)
	require.Len(t, outcomes, 1)
	require.Equal(t, []vrfStoreCall{{command: recoveryCommandName, instance: vrfRelayRed}}, store.asked())
}

// VALIDATES: when the next hop toward a client in a VRF changes, Ze reads that
// VRF's stored routes and sends them to the client again.
// PREVENTS: the client keeping the old next hop, because the pass asks the
// default instance's store or looks for the client among the default peers.
// Breaks, each alone: policyReplayOwners in runExplicitReadvertisePass (nothing
// is asked); no Instance in dispatchReadvertiseCommand (the default store is
// asked); RelayStoredRoute in relayForOwner (no such client); r.peers in
// snapshotLiveReadvertiseSources (the wait covers the default peers).
func TestVRFClientIsReadvertisedFromItsOwnStore(t *testing.T) {
	isolateVRFStores(t)
	r, _, dst, conn, _ := newSyncOrderRail(t)
	f := &endedReloadFixture{t: t, r: r, dst: dst, session: dst.currentSession(), conn: conn, instance: vrfRelayRed}
	dst.testInitialSync().sendingInitialRoutes.Store(0)
	f.session.initialReplay.Store(71)
	dst.establishedSession.Store(f.session)
	negotiateForwardTestFamilies(dst, family.IPv4Unicast)
	acceptingPolicies(t, dst.settings)
	dst.settings.Bus = testBusBlockForGrants(operatorGrant(endedReloadFirst, "state", "update"))
	f.live = f.source("192.0.2.71", 65071)
	dst.refreshForwardFacts()
	moveToRenewInstance(t, r, dst, f.live.peer)

	sources := r.snapshotLiveReadvertiseSources(dst)
	require.Len(t, sources, 1, "the default instance's source is no source of a red client")
	require.Same(t, f.live.peer, sources[0].peer)

	route := f.route(f.live, endedReloadLiveOne)
	route.MsgID = 101
	store := &vrfStore{}
	f.register(endedReloadFirst, func(*sdk.Plugin) *sdk.Registration {
		return &sdk.Registration{Claims: []string{"bgp-peer-up-replay"},
			Sends: testAllBGPSendDecls(), Receives: testAllBGPReceiveDecls()}
	}, "bgp-peer-up-replay")
	f.register(endedReloadStore, func(plug *sdk.Plugin) *sdk.Registration {
		plug.OnExecuteInstanceCommand(func(instance sdk.CommandInstance, _, asked string, _ []string, _ string, _ []sdk.PipeOperation) (string, any, error) {
			store.record(asked, instance.Name)
			return rpc.StatusDone, ribevents.ReplayPage{Routes: []rpc.StoredRoute{route},
				Family: family.IPv4Unicast.String(), LastCursor: "101:1"}, nil
		})
		return &sdk.Registration{Sends: testAllBGPSendDecls(), Receives: testAllBGPReceiveDecls(),
			Commands: []sdk.CommandDecl{{Name: ribevents.ReplayRoutesCommand, Instance: true}}}
	})
	process := policyFinalPluginServer(t, r, endedReloadStore, endedReloadFirst).ProcessManager().Get(endedReloadStore)
	require.NotNil(t, process)
	require.NotNil(t, process.Bridge())
	lowEventually(t, process.Bridge().HasExecuteCommand, "the store publishes its command callback")

	ctx := f.context()
	dst.runExplicitReadvertisePass(ctx, ctx, f.session, dst.negotiated.Load(), []family.Family{family.IPv4Unicast}, "1", "71")
	require.Equal(t, []vrfStoreCall{{command: ribevents.ReplayRoutesCommand, instance: vrfRelayRed}}, store.asked())
	forwardSocketBarrier(t, r)
	announced, withdrawn := f.sentSince(0)
	require.Equal(t, []string{endedReloadLiveOne}, announced)
	require.Empty(t, withdrawn)
}

// VALIDATES: the commands ze show doctor gives for a refused send name the VRF
// peer, when a default peer of the same name and address holds the grant.
// PREVENTS: a fix that inspects the default peer, finds nothing missing and
// tells the operator to look elsewhere.
// Breaks: ParticipantPathForAddr in updateGrantFix, and in recoveryGrantFix.
func TestGrantFixNamesTheVRFPeer(t *testing.T) {
	r := vrfRelayReactor(t, "/bgp/peer/edge")
	addParsedPeer(t, r, "", "edge", "192.0.2.2", "")
	settings := addParsedPeer(t, r, vrfRelayRed, "edge", "192.0.2.2", "")
	r.mu.RLock()
	peer := r.peerMapLocked(vrfRelayRed)[settings.PeerKey()]
	r.mu.RUnlock()
	require.NotNil(t, peer)
	publishVRFRelayGraph(t, r)
	require.Contains(t, peer.updateGrantFix(peer.settingsSnapshot(), vrfRelayEndpoint),
		"set bus endpoint "+vrfRelayEndpoint+" send message bgp:update to /network/instance/red/bgp/peer/edge")

	peer.mu.Lock()
	peer.settings.Bus = testBusNone()
	peer.settings.BusOrigin = busgraph.BusOriginWritten
	peer.mu.Unlock()
	graph := publishVRFRelayGraph(t, r)
	require.Contains(t, recoveryGrantFix(graph, peer, vrfRelayEndpoint),
		"set network instance red bgp peer edge bus send allow bgp:update")
}
