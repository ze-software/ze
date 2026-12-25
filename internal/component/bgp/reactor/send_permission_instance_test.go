// Design: docs/architecture/api/architecture.md -- a bus grant belongs to one copy of a plugin
// Related: send_permission.go -- Peer.maySend
// Related: process_key.go -- servesHere and nameHere

package reactor

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/instancekey"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// keyedOwner is a live selecting owner whose sender is the process of key. Each
// call has a lifetime of its own, as each start of a process has.
func keyedOwner(t *testing.T, key instancekey.Key) plugin.SelectedOwner {
	t.Helper()
	owner, err := plugin.NewSelectedOwner(plugin.SenderOf(key), make(chan struct{}), nil)
	require.NoError(t, err)
	return owner
}

// VALIDATES: the send grant of a peer serves the copy of the plugin in the
// instance of this reactor, and no other copy of that name.
// PREVENTS: a copy in another network instance sending routes under the grant
// of the one the operator configured.
//
// MUTATION: call DeliveryGraph.MaySend with key.Name() in Peer.maySend; answer
// true from grantName in the plugin server.
func TestTwoInstancesDoNotShareASendGrant(t *testing.T) {
	peer, _ := newAttachedPeer(t, "10.0.0.2", sendUpdateOnly("injector"))
	newSendPermissionReactor(t, peer)

	assert.True(t, peer.maySend(announceOrigin(plugin.SenderOf(keytest.Default("injector")))))
	assert.False(t, peer.maySend(announceOrigin(plugin.SenderOf(keytest.Named("red", "injector")))))
	assert.False(t, peer.maySend(announceOrigin(plugin.OperatorSender())))
}

// VALIDATES: a reactor knows by name only the process of its own instance.
// PREVENTS: the name of another copy reaching a table of this reactor.
//
// MUTATION: answer true from servesHere.
func TestNameHereIsForTheInstanceServed(t *testing.T) {
	name, here := nameHere(plugin.SenderOf(keytest.Default("rib")))
	assert.True(t, here)
	assert.Equal(t, "rib", name)

	name, here = nameHere(plugin.SenderOf(keytest.Named("red", "rib")))
	assert.False(t, here)
	assert.Empty(t, name)

	_, here = nameHere(plugin.OperatorSender())
	assert.False(t, here)
}

// VALIDATES: two copies of one plugin have two entries in the replay register.
// PREVENTS: the acknowledgment of one copy replacing the floor of the other,
// which would admit its old transaction again.
//
// MUTATION: leave key.Scope().Name() out of either text of
// replayCallerIdentity.
func TestTwoInstancesHaveTwoReplayCallers(t *testing.T) {
	inDefault, inRed := keytest.Default("rib"), keytest.Named("red", "rib")

	first, _ := replayCallerIdentity(t.Context(), plugin.SenderOf(inDefault))
	second, _ := replayCallerIdentity(t.Context(), plugin.SenderOf(inRed))
	assert.NotEqual(t, first, second)

	owned := func(key instancekey.Key) string {
		ctx := plugin.WithOriginProducerContext(t.Context(), keyedOwner(t, key), nil)
		caller, _ := replayCallerIdentity(ctx, plugin.SenderOf(key))
		return caller
	}
	assert.NotEqual(t, owned(inDefault), owned(inRed))
	assert.Equal(t, owned(inRed), owned(inRed), "a restarted process keeps its entry")
}

// VALIDATES: only the process that the barrier of a peer means is credited.
// PREVENTS: the report of another copy lowering the replay fence, which
// releases live routes ahead of the replay that the peer still waits for.
//
// MUTATION: use the name of the issuer without nameHere in
// creditAPIReadyContext.
func TestReadinessOfAnotherInstanceIsNotCredited(t *testing.T) {
	peer, _ := newInitialSyncPeer(t, true, family.IPv4Unicast)
	peer.resetAPISync([]string{"rib"})
	peer.takeInitialReplayReceipt()
	token := peer.session.initialReplay.Load()
	peer.mu.Lock()
	peer.replayFence = []string{"rib"}
	peer.initialUpdateOwed.Store(true)
	peer.mu.Unlock()

	lowered, err := peer.creditAPIReadyContext(t.Context(), plugin.SenderOf(keytest.Named("red", "rib")), token, 0, 0)
	require.NoError(t, err)
	assert.False(t, lowered)
	assert.True(t, peer.initialUpdateOwed.Load())

	lowered, err = peer.creditAPIReadyContext(t.Context(), plugin.SenderOf(keytest.Default("rib")), token, 0, 0)
	require.NoError(t, err)
	assert.True(t, lowered)
	assert.False(t, peer.initialUpdateOwed.Load())
}

// VALIDATES: a route kept after the exit of its plugin is replaced and
// withdrawn by a new process of the same copy only.
// PREVENTS: a copy in another instance replacing or withdrawing a route that
// it never announced.
//
// MUTATION: compare the names of the two senders in directOriginTable.record or
// in removeForWithdraw.
func TestKeptRouteBelongsToOneInstance(t *testing.T) {
	peer, _ := newAttachedPeer(t, "10.0.0.2")
	batch := bgptypes.NLRIBatch{Family: family.IPv4Unicast, NLRIs: []nlri.NLRI{deniedRoute()},
		NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("192.0.2.99"))}
	build := captureDirectOriginBuilds(&batch)[0]
	require.NotNil(t, build)

	var table directOriginTable
	exited := keyedOwner(t, keytest.Default("script"))
	table.record(exited, peer, batch.NLRIs[0], build)
	require.Empty(t, table.endOwner(exited, true))
	key := directKeyFor(peer, build.originIdentity)
	require.Len(t, table.entries[key], 1)

	inRed := keyedOwner(t, keytest.Named("red", "script"))
	_, removed := table.removeForWithdraw(inRed, peer, build.originIdentity)
	assert.False(t, removed)
	_, earlier := table.record(inRed, peer, batch.NLRIs[0], build)
	assert.Nil(t, earlier, "the other copy adds a route and replaces none")
	assert.Len(t, table.entries[key], 2)

	_, earlier = table.record(keyedOwner(t, keytest.Default("script")), peer, batch.NLRIs[0], build)
	assert.NotNil(t, earlier, "the restarted copy replaces its kept route")
	assert.Len(t, table.entries[key], 2)
}

// VALIDATES: the configured output owner of a peer is the copy of the plugin in
// the instance of this reactor, and a copy of that name elsewhere is another
// process, not a failed owner.
// PREVENTS: a copy in another network instance marking the end of the routes of
// a peer that it does not serve.
//
// MUTATION: compare key.Name() with the name of the owner in
// boundOrdinaryMarkerOwner. The call then goes on and asks the plugin server.
func TestMarkerOwnerIsForTheInstanceServed(t *testing.T) {
	peer, _ := newAttachedPeer(t, "10.0.0.2")
	session := peer.session
	graph := buildTestDisseminationGraph(t, []pluginserver.DeliveryPeer{
		testDeliveryPeer("source", "", testBusSourceLease("script")),
		testDeliveryPeer("destination", "", testBusSelectedDest("script")),
	})
	configured, err := graph.ResolveDisseminationOwner("destination", SelectedDisseminationRole, []pluginserver.DisseminationProcess{{
		Name: "script", Declarations: []rpc.DisseminationDecl{{
			Namespace: "bgp", Role: SelectedDisseminationRole,
			SourceReceive:      []string{"update-received", "state"},
			DestinationReceive: []string{"state", "refresh", "update-sent"}, DestinationSend: []string{"update"},
		}},
	}})
	require.NoError(t, err)
	require.True(t, configured.IsSet())
	require.False(t, configured.Explicit())
	peer.fwdFacts.Store(&peerForwardFacts{dissemination: &disseminationSnapshot{
		peer: peer, session: session, owner: configured,
	}})
	api := &reactorAPIAdapter{r: &Reactor{}}

	bound, err := api.boundOrdinaryMarkerOwner(peer, session, keyedOwner(t, keytest.Named("red", configured.Name())))
	require.NoError(t, err)
	assert.False(t, bound)

	_, err = api.boundOrdinaryMarkerOwner(peer, session, keyedOwner(t, keytest.Default(configured.Name())))
	require.ErrorIs(t, err, errAdjOutSession, "the owner itself is looked up in the plugin server, which is absent here")
}
