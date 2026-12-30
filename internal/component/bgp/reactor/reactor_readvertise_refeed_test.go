// Design: docs/architecture/bgp/interface-event-reactions.md -- direct rows in a next-hop re-advertisement pass
// Related: reactor_readvertise.go -- runRefeedLocalIfAvailable
// Related: reactor_readvertise_selected_test.go -- selectedFlipStart, the live bgp-rib that the test uses
package reactor

import (
	"errors"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestRefeedLocalKnowsEveryEarlierWrite writes many direct routes and rebuilds them
// at once, while bgp-rib still has most of their sent events in its queue.
//
// VALIDATES: the rebuild waits until bgp-rib applied the sent events, so it covers
// every route written before it.
// PREVENTS: a route that keeps the old next hop. bgp-rib would offer it under a
// receipt that is too old, or not at all, and then pass it over.
//
// The test cannot hold bgp-rib's queue still. Without the wait it fails when at
// least one of the events is still queued at the rebuild.
func TestRefeedLocalKnowsEveryEarlierWrite(t *testing.T) {
	const routes = 200
	f := selectedFlipStart(t, selectedFlipLiveOpts{enhancedRR: true})
	peer := f.dest.peer
	session := peer.currentSession()
	require.NotNil(t, session)
	owner := textbuf.StringUint(peer.sourceOwner)
	destination := textbuf.StringUint(session.initialReplay.Load())

	revisions := func(keys []adjOutKey) []uint64 {
		t.Helper()
		peer.adjOut.mu.Lock()
		defer peer.adjOut.mu.Unlock()
		read := make([]uint64, len(keys))
		for i, key := range keys {
			entry := peer.adjOut.routes[key]
			require.NotNil(t, entry, "route %d is in the Adj-RIB-Out", i)
			read[i] = entry.revision
		}
		return read
	}

	keys := make([]adjOutKey, routes)
	for i := range keys {
		// 2001:db8:7xx::/48, one for each route.
		prefix := netip.PrefixFrom(netip.AddrFrom16([16]byte{0x20, 0x01, 0x0d, 0xb8, 0x07, byte(i)}), 48)
		keys[i] = v6AdjOutKey(t, prefix, 0, false)
		writeDirectV6SelfRow(t, f.api, peer, prefix, 0, false)
	}
	written := revisions(keys)
	require.NoError(t, peer.runRefeedLocalIfAvailable(t.Context(), session, owner, destination, family.IPv6Unicast))
	for i, revision := range revisions(keys) {
		require.Greater(t, revision, written[i], "route %d was not rebuilt", i)
	}
}

// TestReadvertiseGoesOnAfterFailedEventOfRIB re-advertises to a client of a route
// server after the process that holds the direct rows failed one event. The process
// keeps that failure until it restarts.
//
// VALIDATES: each later pass still asks for the rebuild and sends the learned routes,
// and ends with one warning that names the process and the command that restarts it.
// PREVENTS: one failed event that leaves the old next hop on every learned route of
// the client at each later change, and a lost direct route that no warning names.
// Break: in runExplicitReadvertisePass, drop the continue after refeedLost = lost.
func TestReadvertiseGoesOnAfterFailedEventOfRIB(t *testing.T) {
	const rib = "readvertise-direct-rows"
	isolateVRFStores(t)
	r, _, dst, conn, _ := newSyncOrderRail(t)
	f := &endedReloadFixture{t: t, r: r, dst: dst, session: dst.currentSession(), conn: conn}
	dst.testInitialSync().sendingInitialRoutes.Store(0)
	f.session.initialReplay.Store(71)
	dst.establishedSession.Store(f.session)
	negotiateForwardTestFamilies(dst, family.IPv4Unicast)
	acceptingPolicies(t, dst.settings)
	dst.settings.Bus = testBusBlockForGrants(operatorGrant(endedReloadFirst, "state", "update"))
	f.live = f.source("192.0.2.71", 65071)
	dst.refreshForwardFacts()

	f.register(endedReloadFirst, func(*sdk.Plugin) *sdk.Registration {
		return &sdk.Registration{Claims: []string{"bgp-peer-up-replay"},
			Sends: testAllBGPSendDecls(), Receives: testAllBGPReceiveDecls()}
	}, "bgp-peer-up-replay")
	// The two command owners are two processes, as bgp-adj-rib-in and bgp-rib are.
	f.register(endedReloadStore, func(p *sdk.Plugin) *sdk.Registration {
		p.OnExecuteInstanceCommand(f.execute)
		return &sdk.Registration{Sends: testAllBGPSendDecls(), Receives: testAllBGPReceiveDecls(),
			Commands: []sdk.CommandDecl{{Name: ribevents.ReplayRoutesCommand, Instance: true}}}
	})
	f.register(rib, func(p *sdk.Plugin) *sdk.Registration {
		p.OnStructuredEvent(func([]any) error { return errors.New("the event was not applied") })
		p.OnExecuteInstanceCommand(f.execute)
		return &sdk.Registration{Sends: testAllBGPSendDecls(), Receives: testAllBGPReceiveDecls(),
			Commands: []sdk.CommandDecl{{Name: ribevents.RefeedLocalCommand, Instance: true}}}
	})
	manager := policyFinalPluginServer(t, r, endedReloadStore, rib, endedReloadFirst).ProcessManager()
	for _, name := range []string{endedReloadStore, rib} {
		require.NotNil(t, manager.Get(name))
		require.NotNil(t, manager.Get(name).Bridge())
		lowEventually(t, manager.Get(name).Bridge().HasExecuteCommand, name+" publishes its command callback")
	}
	f.serve([]rpc.StoredRoute{f.route(f.live, endedReloadLiveOne)})
	grPurgeFailOneEvent(t, manager.Get(rib))

	for range 2 {
		offset := len(conn.written())
		ctx := f.context()
		dst.runExplicitReadvertisePass(ctx, ctx, f.session, dst.negotiated.Load(), []family.Family{family.IPv4Unicast}, "1", "71")
		forwardSocketBarrier(t, r)
		announced, withdrawn := f.sentSince(offset)
		require.Equal(t, []string{endedReloadLiveOne}, announced)
		require.Empty(t, withdrawn)
		warnings := readvertiseDiagnostics()
		require.Len(t, warnings, 1)
		require.Contains(t, warnings[0].Message, "plugin "+rib+" missed an earlier event")
		require.Equal(t, "ze request plugin restart "+rib, warnings[0].Fix)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	require.Equal(t, []string{ribevents.RefeedLocalCommand + "@", ribevents.ReplayRoutesCommand + "@",
		ribevents.RefeedLocalCommand + "@", ribevents.ReplayRoutesCommand + "@"}, f.calls)
}
