// Design: docs/architecture/update-building.md -- duplicate evidence of received routes in the shared Adj-RIB-Out.
// Related: session_ownership_received.go -- comparesReceived, holdsReceived and holdsRecovered.
// Related: selected_writer_test.go -- received-route fixture of the selected rail.
// Related: recovery_owed_worker_test.go -- owedRail, the recovery election fixture.
package reactor

import (
	"encoding/hex"
	"encoding/json"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// receivedSubmit offers route through SelectRoutes as bgp-rib does, marked or
// not as an explicit refresh, and answers the final writer's outcome.
func receivedSubmit(t *testing.T, f *selectedWriterFixture, route rpc.SelectedRoute, refresh bool) rpc.SelectedRouteOutcome {
	t.Helper()
	f.mu.Lock()
	f.cut = route.Revision
	f.current[string(route.KeyNLRI)] = route.Revision
	f.mu.Unlock()
	batch, err := plugin.NewSelectedBatch(rpc.SelectRoutesInput{Destination: f.peer.addrString, Refresh: refresh,
		DestinationSession: f.peer.session.initialReplay.Load(), Routes: []rpc.SelectedRoute{route}})
	require.NoError(t, err)
	answer, err := f.api.SelectRoutes(t.Context(), batch, f.owner)
	require.NoError(t, err)
	require.Len(t, answer.Results, 1)
	require.Equal(t, route.Revision, answer.Results[0].CurrentRevision)
	return answer.Results[0].Outcome
}

// VALIDATES: a received route offered again by its selecting owner stays
// installed at the new revision with nothing written. A refresh, a moved stale
// level, a changed attribute and another received UPDATE are each written.
// PREVENTS: a policy reload announcing every unchanged received route again,
// and the comparison silencing a write the peer or bgp-rib is owed.
// RFC requirement: RFC4271-9.2-1 positive -- an ordinary reselection of the same received IPv4 unicast route leaves the peer connection's recorded bytes unchanged.
// RFC requirement: RFC4271-9.2-1 negative -- adding a COMMUNITIES attribute to that received route sends a new UPDATE carrying the community.
func TestSelectedReceivedDuplicateIPv4Unicast(t *testing.T) {
	f := newSelectedWriterFixture(t, false)
	route := f.route(t, 1, "192.0.2.79", 0, false)
	require.Equal(t, rpc.SelectedWritten, receivedSubmit(t, f, route, false))
	require.Len(t, updateBodies(t, f.conn.written()), 1)

	repeat := func(revision uint64) {
		t.Helper()
		before, counts := f.conn.written(), f.peer.session.updateSendTotals
		route.Revision = revision
		require.Equal(t, rpc.SelectedUnchanged, receivedSubmit(t, f, route, false))
		require.Equal(t, before, f.conn.written(), "a route the peer already holds was announced again")
		require.Equal(t, counts, f.peer.session.updateSendTotals, "a retained advertisement earns no wire credit")
		require.Len(t, f.peer.adjOut.routes, 1)
		for _, entry := range f.peer.adjOut.routes {
			require.Equal(t, revision, entry.selectionValue().revision, "the retained slot must follow its selection")
		}
	}
	repeat(2)

	// RFC 2918 Section 4: "the BGP speaker shall re-advertise to that peer the
	// Adj-RIB-Out of the <AFI, SAFI> carried in the message".
	route.Revision = 3
	require.Equal(t, rpc.SelectedWritten, receivedSubmit(t, f, route, true), "a refresh must re-advertise")
	require.Len(t, updateBodies(t, f.conn.written()), 2)

	// bgp-rib learns the stale level from the sent event of this write.
	route.Revision, route.StaleLevel = 4, rpc.SelectedStale
	require.Equal(t, rpc.SelectedWritten, receivedSubmit(t, f, route, false), "a moved stale level must be written")
	require.Len(t, updateBodies(t, f.conn.written()), 3)
	repeat(5)

	changed := *route.Route
	changed.AttrHex += "c00804fde80001" // COMMUNITIES 65000:1.
	route.Route, route.Revision = &changed, 6
	require.Equal(t, rpc.SelectedWritten, receivedSubmit(t, f, route, false), "a changed attribute must be written")
	bodies := updateBodies(t, f.conn.written())
	require.Len(t, bodies, 4)
	community, found := bodyPathAttr(t, bodies[3], byte(attribute.AttrCommunity))
	require.True(t, found)
	require.Equal(t, []byte{0xfd, 0xe8, 0, 1}, community)

	another := changed
	another.MsgID++
	route.Route, route.Revision = &another, 7
	require.Equal(t, rpc.SelectedWritten, receivedSubmit(t, f, route, false), "another received UPDATE must be written")
	require.Len(t, updateBodies(t, f.conn.written()), 5)
}

// receivedExportJudge answers the fixtures' one export filter. Before edit is
// set it accepts everything. After it, 192.0.2.0/24 is given MED 77 and every
// other prefix is accepted as it was.
func receivedExportJudge(t *testing.T, edit *atomic.Bool) *writerBoundaryTransport {
	t.Helper()
	judge := func(input rpc.FilterUpdateInput) (*rpc.FilterUpdateOutput, error) {
		if edit.Load() && strings.Contains(string(input.Fields), "192.0.2.0/24") {
			return &rpc.FilterUpdateOutput{Action: rpc.FilterModify,
				Sets: []rpc.FilterSet{{Field: "med", Action: rpc.FilterSetActionSet, Value: json.RawMessage("77")}}}, nil
		}
		return &rpc.FilterUpdateOutput{Action: rpc.FilterAccept}, nil
	}
	return &writerBoundaryTransport{
		answerTransport: &answerTransport{reads: []string{rpc.FilterFieldRaw, "prefix", "med"}, sets: []string{"med"}},
		conn:            errorVerdictConnection(t, true, judge),
	}
}

// VALIDATES: a policy reload of a destination that a process replays stored
// routes to announces the route the new policy changed and nothing for the
// route it left alone, and a second reload with no change announces nothing.
// The same stored routes relayed as an interface flip relays them are all sent.
// PREVENTS: the reload relay announcing the whole table again, and the reload
// mark reaching a relay that must always send.
// RFC requirement: RFC4271-9.2-1 positive -- an export policy reload that leaves a forwarded IPv4 unicast route unchanged sends the destination no UPDATE announcing that prefix.
// RFC requirement: RFC4271-9.2-1 negative -- the same reload sends the prefix whose MED the new policy sets, with that MED.
func TestPolicyReloadRelaySendsOnlyChangedRoutes(t *testing.T) {
	r, source, destination, conn, _ := newSyncOrderRail(t)
	r.clock = clock.RealClock{}
	destination.testInitialSync().sendingInitialRoutes.Store(0)
	var edit atomic.Bool
	r.filterTransportSeam = receivedExportJudge(t, &edit)
	r.orderedEgressSteps = []orderedEgressStep{{name: policyChainStepName}}

	ctx := bgpctx.EncodingContextWithAddPath(true, nil)
	ctxID, err := bgpctx.Registry.Register(ctx)
	require.NoError(t, err)
	source.recvCtxID = ctxID
	session := source.currentSession()
	session.SetSourceID(source.SourceID())
	original := captureRecoveryFixtureOrigin(t, source, session, ctxID)
	destination.sendCtx.Store(ctx)
	destination.sendCtxID = ctxID
	destination.session.setSendCtxID(ctxID)
	destination.session.negotiated = forwardFixtureNegotiation(destination)
	destination.settings.ExportPolicy = answerPolicyAt(t, "bgp export", routepolicy.FinalAccept, "rs-export")
	destination.settings.Bus = testBusBlockForGrants(operatorGrant("policy-retained-page", "state", "update"))
	destination.refreshForwardFacts()

	edited, untouched := netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("198.51.100.0/24")
	api := &reactorAPIAdapter{r: r}
	var page ribevents.ReplayPage
	for i, prefix := range []netip.Prefix{edited, untouched} {
		octets := prefix.Addr().As4()
		nlri := []byte{24, octets[0], octets[1], octets[2]}
		id := uint64(8301 + i)
		body := ownershipRailBody(family.IPv4Unicast, false, nlri, 0)
		// The live forward seeds the slot, so the reload's rebuilt relay is
		// compared with what the live rail wrote.
		update := syncOrderPublish(t, r, ctxID, id, body)
		require.NoError(t, api.forwardUpdateCore(update, id, []*Peer{destination}, replayFenceSource(source, false)))
		page.Routes = append(page.Routes, rpc.StoredRoute{
			SourcePeer: source.Settings().Address.String(), SourceOwner: original.owner, SourceReceipt: original.receipt,
			SourceConnectionID: session.connectionID, SourcePolicyEpoch: source.sourcePolicyEpoch.Load(),
			Family: family.IPv4Unicast.String(), MsgID: id, NLRIFraming: rpc.NLRIFramingPrefixOnly,
			AttrHex: hex.EncodeToString(body[4 : len(body)-len(nlri)]), NextHopHex: "0a000001", NLRIHex: hex.EncodeToString(nlri),
		})
	}
	page.LastIndex = uint64(len(page.Routes))
	require.NoError(t, r.fwdPool.barrierPeer(t.Context(), destination.Settings().PeerKey()))
	require.Len(t, updateBodies(t, conn.written()), 2, "both routes are advertised before the reload")
	policyReplayServer(t, r, func() (any, error) { return page, nil })

	announced := func(send func()) map[netip.Prefix][]byte {
		t.Helper()
		offset := len(conn.written())
		send()
		require.NoError(t, r.fwdPool.barrierPeer(t.Context(), destination.Settings().PeerKey()))
		sent := make(map[netip.Prefix][]byte)
		for _, body := range updateBodies(t, conn.written()[offset:]) {
			for _, prefix := range updateBodyAnnouncedPrefixes(t, body) {
				require.NotContains(t, sent, prefix, "a prefix was announced twice")
				sent[prefix] = body
			}
		}
		return sent
	}
	reload := func() { r.reconcilePeerExportPolicy(t.Context(), destination, destination.currentSession()) }

	edit.Store(true)
	sent := announced(reload)
	require.NotContains(t, sent, untouched, "the reload announced a route the new policy left alone")
	require.Contains(t, sent, edited, "the reload must announce the route the new policy changed")
	med, found := updateBodyMED(t, sent[edited])
	require.True(t, found)
	require.Equal(t, uint32(77), med)
	require.Empty(t, announced(reload), "a reload that changes nothing must be silent")

	flip := append([]rpc.StoredRoute(nil), page.Routes...)
	for i := range flip {
		flip[i].InitialUpdate = true
	}
	sent = announced(func() {
		require.NoError(t, api.RelayStoredRoute(destination.Settings().Address, flip, plugin.SenderOf(keytest.Default("policy-retained-page"))))
	})
	require.Len(t, sent, 2, "an interface flip sends every route of the family again")
}

// VALIDATES: a key two sources offered is decided by the recovery election
// after a policy reload too, and the elected route is written when the new
// policy changed its attributes. An election that changes nothing writes nothing.
// PREVENTS: the peer keeping the old attributes of a contested route after a
// reload, because the elected UPDATE is the one it was already sent
// (RFC 4271 Section 9.1.3).
func TestPolicyReloadUpdatesContestedRoute(t *testing.T) {
	rail := newOwedRail(t)
	other := adjOutTestOtherSource(rail.r, rail.source)
	attachRecoveryOwner(t, rail.r, rail.source, other)
	session := rail.source.currentSession()
	original := captureRecoveryFixtureOrigin(t, rail.source, session, rail.source.sendCtxID)
	var edit atomic.Bool
	rail.r.filterTransportSeam = receivedExportJudge(t, &edit)
	rail.r.orderedEgressSteps = []orderedEgressStep{{name: policyChainStepName}}
	rail.destination.settings.ExportPolicy = answerPolicyAt(t, "bgp export", routepolicy.FinalAccept, "contested")
	rail.destination.refreshForwardFacts()

	const message = 7
	epoch := rail.source.sourcePolicyEpoch.Load()
	elected := owedSurvivorMessage(original, epoch, syncOrderPrefixWire, message)
	route := rpc.StoredRoute{SourcePeer: original.address.String(), SourceOwner: original.owner, SourceReceipt: original.receipt,
		SourceConnectionID: session.connectionID, SourcePolicyEpoch: epoch, Family: family.IPv4Unicast.String(), MsgID: message,
		NLRIFraming: rpc.NLRIFramingPrefixOnly, AttrHex: "40010100400200400304c0000201", NextHopHex: "c0000201",
		NLRIHex: hex.EncodeToString(syncOrderPrefixWire)}
	api := &reactorAPIAdapter{r: rail.r}
	relay := func(replay relayReplay) {
		t.Helper()
		require.NoError(t, api.relayRoutesToPeers(t.Context(), rail.destination.Settings().Address, []*Peer{rail.destination},
			[]rpc.StoredRoute{route}, plugin.OperatorSender(), nil, replay))
		require.NoError(t, rail.r.fwdPool.barrierPeer(t.Context(), rail.destination.Settings().PeerKey()))
	}
	elect := func() {
		t.Helper()
		require.Equal(t, syncOrderPrefixWire, rail.request(t).Keys[0].NLRI)
		rail.release <- elected
		lowEventually(t, func() bool { return len(rail.owed()) == 0 }, "the round decided P")
	}

	relay(relayReplay{})
	require.Len(t, recoveryWrittenUpdates(t, rail.conn.written()), 1, "the first route of P is written")
	adjOutTestForward(t, rail.destination, other, syncOrderPrefixWire, 21) // Contests P.
	elect()
	require.Len(t, recoveryWrittenUpdates(t, rail.conn.written()), 1, "the client already holds the elected route")

	edit.Store(true)
	relay(relayReplay{policyReload: true})
	elect()
	written := recoveryWrittenUpdates(t, rail.conn.written())
	require.Len(t, written, 2, "the reload changed the attributes of the elected route")
	require.Equal(t, syncOrderPrefixWire, written[1].NLRI)
	_, _, med, found := attribute.AttrFind(written[1].PathAttributes, attribute.AttrMED)
	require.True(t, found)
	require.Equal(t, []byte{0, 0, 0, 77}, med)

	relay(relayReplay{policyReload: true})
	elect()
	require.Len(t, recoveryWrittenUpdates(t, rail.conn.written()), 2, "a reload that changes nothing must be silent")
}
