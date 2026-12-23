package reactor

import (
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// setSessionFacts gives the test session what the read path and the OPEN
// exchange would: whether the peer announced a route, and whether it
// advertised Route Refresh.
func setSessionFacts(peer *Peer, receivedRoute, routeRefresh bool) {
	peer.session.receivedRoute.Store(receivedRoute)
	peer.session.mu.Lock()
	peer.session.negotiated = &capability.Negotiated{RouteRefresh: routeRefresh}
	peer.session.mu.Unlock()
	peer.negotiated.Load().RouteRefresh = routeRefresh
}

// withDerivedRIBFeed returns a copy of settings carrying a feed-only bgp-rib
// bus block (`bgp:update` direction received, `bgp:state`).
func withDerivedRIBFeed(t *testing.T, settings *PeerSettings) *PeerSettings {
	t.Helper()
	return withBusGrants(settings, operatorGrant("bgp-rib", "update-received state", ""))
}

// TestDerivedFeedSwapKeepsSessionAndCatchesUp proves the reload path for a
// feed-only bus change: the session stays up, the bus block reaches the
// running peer and its delivery edges, and the peer is asked to re-send what it
// already sent so the new consumer learns it.
//
// VALIDATES: for a session that announced routes, peerSettingsSwapPlan judges
// the change swappable, and
// applyHotSwappableSettings writes one ROUTE-REFRESH per negotiated family on
// the SAME session (RFC 2918 Section 3).
// PREVENTS: adding a feed-only consumer restarting every established session,
// and a new RIB consumer that holds none of the routes the peer sent before
// the reload.
func TestDerivedFeedSwapKeepsSessionAndCatchesUp(t *testing.T) {
	peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast, family.IPv6Unicast)
	peer.settings.Bus = testBusNone()
	setSessionFacts(peer, true, true)
	session := peer.session

	next := withDerivedRIBFeed(t, peer.settings)
	copier, reason := peerSettingsSwapPlan(peer.settings, next, session)
	require.Empty(t, reason, "a feed-only bus change must not restart the session")
	require.NotNil(t, copier)

	mustApplyHotSwappableSettings(t, peer, next, copier)

	assert.Same(t, session, peer.session, "the running session must survive the swap")
	assert.Equal(t, PeerStateEstablished, peer.State())
	feeds, _ := busSendEndpointFeeds(peer.settings.Bus.Send)
	require.Contains(t, feeds, "bgp-rib")
	delivery := deliveryPeersFromSettings([]*PeerSettings{peer.settings})
	require.False(t, delivery[0].Bus.IsEmpty(), "the delivery graph input must carry the new feed")

	frames := bgpFrames(t, conn.written())
	require.Len(t, frames, 2, "one ROUTE-REFRESH per negotiated family")
	for i, afi := range []byte{1, 2} {
		frame := frames[i]
		require.Len(t, frame, 23, "a ROUTE-REFRESH is a header and four octets")
		assert.Equal(t, byte(5), frame[18], "message type ROUTE-REFRESH")
		assert.Equal(t, []byte{0, afi}, frame[19:21], "AFI")
		assert.Equal(t, byte(0), frame[21], "normal route refresh subtype")
		assert.Equal(t, byte(1), frame[22], "SAFI unicast")
	}
}

// TestDerivedFeedWithoutRoutesNeedsNoCatchUp proves the case
// reload-dynamic-peer-survives.ci reaches: a peer that announced no route and
// did not advertise Route Refresh owes a new consumer nothing, so the session
// stays up and the peer is asked for nothing.
//
// VALIDATES: Session.feedCatchUp answers feedCatchUpNothing before it looks
// at the capability.
// PREVENTS: a session that sent no route restarting on a derived feed.
func TestDerivedFeedWithoutRoutesNeedsNoCatchUp(t *testing.T) {
	peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
	peer.settings.Bus = testBusNone()
	setSessionFacts(peer, false, false)
	session := peer.session

	next := withDerivedRIBFeed(t, peer.settings)
	copier, reason := peerSettingsSwapPlan(peer.settings, next, session)
	require.Empty(t, reason, "a session with no route has nothing to catch up")
	mustApplyHotSwappableSettings(t, peer, next, copier)

	assert.Same(t, session, peer.session, "the running session must survive the swap")
	feeds, _ := busSendEndpointFeeds(peer.settings.Bus.Send)
	require.Contains(t, feeds, "bgp-rib")
	assert.Empty(t, conn.written(), "nothing to re-send, so nothing is asked")
}

// TestDerivedFeedRouteArrivingBeforeApplyRestarts proves the apply re-decides:
// the plan saw no route, the peer announced one before the apply, and it cannot
// re-send it, so the session is ended with RFC 4486 Section 4 subcode 6 "Other
// Configuration Change" rather than leave the new consumer without that route.
func TestDerivedFeedRouteArrivingBeforeApplyRestarts(t *testing.T) {
	peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
	peer.settings.Bus = testBusNone()
	peer.testInitialSync().sendingInitialRoutes.Store(0)
	setSessionFacts(peer, false, false)

	next := withDerivedRIBFeed(t, peer.settings)
	copier, reason := peerSettingsSwapPlan(peer.settings, next, peer.session)
	require.Empty(t, reason)
	peer.session.receivedRoute.Store(true)
	mustApplyHotSwappableSettings(t, peer, next, copier)

	frames := bgpFrames(t, conn.written())
	require.Len(t, frames, 1, "one NOTIFICATION and no ROUTE-REFRESH")
	assert.Equal(t, byte(3), frames[0][18], "message type NOTIFICATION")
	assert.Equal(t, []byte{6, 6}, frames[0][19:21], "Cease, Other Configuration Change")
}

// TestNoteReceivedRouteCountsAnnouncementsOnly proves the flag the catch-up
// reads: an announcement sets it, and a withdrawal or an End-of-RIB, which
// leave no route for a consumer to hold, do not.
func TestNoteReceivedRouteCountsAnnouncementsOnly(t *testing.T) {
	cases := []struct {
		name    string
		payload []byte
		want    bool
	}{
		{"end-of-rib", []byte{0, 0, 0, 0}, false},
		{"withdrawal", []byte{0, 4, 24, 10, 0, 0, 0, 0}, false},
		{"announcement", []byte{0, 0, 0, 0, 24, 10, 0, 0}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			session := NewSession(&PeerSettings{})
			session.noteReceivedRoute(wireu.NewWireUpdate(tc.payload, 0))
			assert.Equal(t, tc.want, session.receivedRoute.Load())
		})
	}
}

// TestDerivedFeedWithoutRouteRefreshRestarts proves the fail-closed half: a
// peer that announced routes and did not advertise Route Refresh cannot re-send
// them to a new consumer, so the change restarts the session rather than leave
// the consumer with half the peer's routes.
func TestDerivedFeedWithoutRouteRefreshRestarts(t *testing.T) {
	peer, _ := newInitialSyncPeer(t, true, family.IPv4Unicast)
	peer.settings.Bus = testBusNone()
	setSessionFacts(peer, true, false)

	_, reason := peerSettingsSwapPlan(peer.settings, withDerivedRIBFeed(t, peer.settings), peer.session)
	assert.Equal(t, "Bus", reason)
}

// TestDerivedFeedRemovalSendsNoRefresh proves the removal half: the lost
// consumer is named for the targeted "down" (Peer.unbindProcesses), and the peer
// is not asked to re-send anything.
func TestDerivedFeedRemovalSendsNoRefresh(t *testing.T) {
	peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
	setSessionFacts(peer, true, true)
	peer.settings.Bus = withDerivedRIBFeed(t, peer.settings).Bus

	next := *peer.settings
	next.Bus = testBusNone()
	gained, lost := busFeedChange(peer.settings.Bus, next.Bus)
	assert.Empty(t, gained)
	assert.Equal(t, []string{"bgp-rib"}, lost)

	copier, reason := peerSettingsSwapPlan(peer.settings, &next, peer.session)
	require.Empty(t, reason)
	mustApplyHotSwappableSettings(t, peer, &next, copier)
	assert.True(t, peer.settings.Bus.Send.AllowNone)
	assert.Empty(t, conn.written(), "a removed feed asks the peer for nothing")
}

// operatorGrant builds a testPeerEndpointGrant from space-separated receive and
// send token strings.
func operatorGrant(name, receive, send string) testPeerEndpointGrant {
	g := testPeerEndpointGrant{Name: name}
	for tok := range strings.FieldsSeq(receive) {
		if tok == events.TokenWildcard {
			g.ReceiveAll = true
		} else {
			g.Receive = append(g.Receive, tok)
		}
	}
	for tok := range strings.FieldsSeq(send) {
		if tok == events.TokenWildcard {
			g.SendAll = true
		} else {
			g.Send = append(g.Send, tok)
		}
	}
	return g
}

// withBusGrants returns a copy of settings whose Bus encodes grants.
func withBusGrants(settings *PeerSettings, grants ...testPeerEndpointGrant) *PeerSettings {
	next := *settings
	next.Bus = testBusBlockForGrants(grants...)
	return &next
}

// bindStep is one event the ordered bind delivery sent, with what the plugins
// and the peer could see at that moment.
type bindStep struct {
	event      string   // "up" or "down"
	processes  []string // the processes named
	reason     string
	replay     uint64   // InitialReplay on the peer info
	after      uint64   // AttachedAfter on the peer info
	graphFed   []string // processes the graph fed this peer's received UPDATEs
	wireFrames int      // BGP messages on the wire so far
}

// bindRecorder is a peerBindEvents that records each event with the graph and
// the wire as they stood, so a test can assert the ORDER of up, publish and
// ROUTE-REFRESH rather than only their presence.
type bindRecorder struct {
	t      *testing.T
	srv    *pluginserver.Server
	conn   *recordingConn
	onBind func()

	mu    sync.Mutex
	steps []bindStep
}

func (b *bindRecorder) record(event, reason string, peer *plugin.PeerInfo, processes []string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.steps = append(b.steps, bindStep{
		event:      event,
		processes:  append([]string(nil), processes...),
		reason:     reason,
		replay:     peer.InitialReplay,
		after:      peer.AttachedAfter,
		graphFed:   recv(b.srv.DeliveryGraph(), bgpevents.EventUpdate, events.DirReceived, peer.AddrStr()),
		wireFrames: len(bgpFrames(b.t, b.conn.written())),
	})
}

func (b *bindRecorder) OnPeerBound(peer *plugin.PeerInfo, _ any, stateProcesses, _ []string) {
	b.record("up", rpc.ReasonAttached, peer, stateProcesses)
	if b.onBind != nil {
		b.onBind()
	}
	// What the dispatcher does for each process that took the up.
	if receipt, ok := peer.PeerUpReceipt.(*sessionPluginReadiness); ok {
		for _, name := range stateProcesses {
			receipt.AcknowledgeProcessPeerUp(name)
		}
	}
}

func (b *bindRecorder) OnPeerUnbound(peer *plugin.PeerInfo, _ rpc.SessionState, reason string, processes []string) {
	b.record("down", reason, peer, processes)
}

func (b *bindRecorder) recorded() []bindStep {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]bindStep(nil), b.steps...)
}

// newBindingReactor puts peer in a reactor whose delivery graph is published
// into a real plugin server, with a recorder in place of the event dispatcher.
func newBindingReactor(t *testing.T, peer *Peer, conn *recordingConn) (*pluginserver.Server, *bindRecorder) {
	t.Helper()
	srv := &pluginserver.Server{}
	setupDeliveryGraphTestServer(t, srv, "bgp-rib", "bgp-rpki", "bystander", "monitor", "watcher")
	r := newTestReactor(t)
	r.api = srv
	rec := &bindRecorder{t: t, srv: srv, conn: conn}
	r.bindEvents = rec
	r.peers[peer.settings.PeerKey()] = peer
	peer.mu.Lock()
	peer.reactor = r
	peer.mu.Unlock()
	r.mu.Lock()
	r.publishDeliveryGraphLocked()
	r.mu.Unlock()
	return srv, rec
}

// fedUpdates returns the processes the published graph feeds peer's received
// UPDATEs to.
func fedUpdates(srv *pluginserver.Server, peer *Peer) []string {
	return recv(srv.DeliveryGraph(), bgpevents.EventUpdate, events.DirReceived, peer.settings.Address.String())
}

// TestOperatorReceiveOnlyBindingSwaps proves AC-1: a feed-only bus change
// granting no send permission and touching no bgp:open rule swaps in place.
//
// VALIDATES: peerSettingsSwapPlan returns a copier and no reason.
// PREVENTS: attaching bgp-rpki or a monitor to a running peer resetting it.
func TestOperatorReceiveOnlyBindingSwaps(t *testing.T) {
	peer, _ := newInitialSyncPeer(t, true, family.IPv4Unicast)
	peer.settings.Bus = testBusNone()
	setSessionFacts(peer, true, true)

	next := withBusGrants(peer.settings, operatorGrant("bgp-rpki", "update-received state", ""))
	copier, reason := peerSettingsSwapPlan(peer.settings, next, peer.session)
	assert.Empty(t, reason, "a feed-only bus change must not restart the session")
	assert.NotNil(t, copier)
}

// TestOperatorSendOrOpenBindingStillRestarts proves AC-2: a bus change that
// alters send-to-peer permissions or bgp:open delivery restarts.
func TestOperatorSendOrOpenBindingStillRestarts(t *testing.T) {
	for _, tc := range []struct{ name, receive, send string }{
		{"send update", "update-received", "update"},
		{"receive open", "open-received state", ""},
		{"receive open both directions", "open", ""},
		{"receive wildcard", "*", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			peer, _ := newInitialSyncPeer(t, true, family.IPv4Unicast)
			peer.settings.Bus = testBusNone()
			setSessionFacts(peer, false, true)
			next := withBusGrants(peer.settings, operatorGrant("monitor", tc.receive, tc.send))
			_, reason := peerSettingsSwapPlan(peer.settings, next, peer.session)
			assert.Equal(t, "Bus", reason)
		})
	}
}

// TestReceiveOnlyGainWithoutRouteRefreshRestarts proves AC-10: a peer that sent
// routes and cannot re-send them restarts for a route-bearing feed gain.
func TestReceiveOnlyGainWithoutRouteRefreshRestarts(t *testing.T) {
	peer, _ := newInitialSyncPeer(t, true, family.IPv4Unicast)
	peer.settings.Bus = testBusNone()
	setSessionFacts(peer, true, false)

	next := withBusGrants(peer.settings, operatorGrant("monitor", "update-received", ""))
	_, reason := peerSettingsSwapPlan(peer.settings, next, peer.session)
	assert.Equal(t, "Bus", reason)
}

// TestGainedReceiveOnlyBindingGetsUpBeforeRefresh proves AC-4's order: the
// attached process is told the session is up, with reason attached and no
// initial-replay token, before the ROUTE-REFRESH that makes the peer re-send.
// No other process is named.
func TestGainedReceiveOnlyBindingGetsUpBeforeRefresh(t *testing.T) {
	peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast, family.IPv6Unicast)
	setSessionFacts(peer, true, true)
	bystander := operatorGrant("bystander", "update-received state", "")
	peer.settings.Bus = testBusBlockForGrants(bystander)
	session := peer.session
	_, rec := newBindingReactor(t, peer, conn)

	next := withBusGrants(peer.settings, bystander, operatorGrant("monitor", "update-received state", ""))
	copier, reason := peerSettingsSwapPlan(peer.settings, next, peer.session)
	require.Empty(t, reason)
	mustApplyHotSwappableSettings(t, peer, next, copier)

	steps := rec.recorded()
	require.Len(t, steps, 1, "one targeted up and nothing else")
	assert.Equal(t, "up", steps[0].event)
	assert.Equal(t, []string{"monitor"}, steps[0].processes, "only the attached process is told")
	assert.Equal(t, rpc.ReasonAttached, steps[0].reason)
	assert.Zero(t, steps[0].replay, "an attached up carries no initial-replay token")
	assert.Zero(t, steps[0].wireFrames, "the up precedes the ROUTE-REFRESH")
	assert.Len(t, bgpFrames(t, conn.written()), 2, "then one ROUTE-REFRESH per negotiated family")
	assert.Same(t, session, peer.session)
}

// TestUpAcknowledgedBeforeGraphEdge proves AC-4/R-4: while the attached process
// is being told the session is up, the graph does not feed it, so a live UPDATE
// in that window cannot reach it; once the apply returns, it does.
func TestUpAcknowledgedBeforeGraphEdge(t *testing.T) {
	peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
	peer.settings.Bus = testBusNone()
	setSessionFacts(peer, false, true)
	srv, rec := newBindingReactor(t, peer, conn)

	next := withBusGrants(peer.settings, operatorGrant("monitor", "update-received state", ""))
	copier, reason := peerSettingsSwapPlan(peer.settings, next, peer.session)
	require.Empty(t, reason)
	mustApplyHotSwappableSettings(t, peer, next, copier)

	steps := rec.recorded()
	require.Len(t, steps, 1)
	assert.NotContains(t, steps[0].graphFed, "monitor", "the edge must not be published before the up returned")
	assert.Contains(t, fedUpdates(srv, peer), "monitor", "the edge is published after the up")
}

// TestChangedReceiveGrantIsDownThenUp proves AC-8 at the reactor: a kept
// feed-only endpoint whose feed changes is told down and then up, its edge
// absent from the graph for both, the ROUTE-REFRESH after the up, and the
// process that kept its feed named in neither.
func TestChangedReceiveGrantIsDownThenUp(t *testing.T) {
	peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
	setSessionFacts(peer, true, true)
	bystander := operatorGrant("bystander", "update-received state", "")
	peer.settings.Bus = testBusBlockForGrants(
		operatorGrant("bgp-rib", "update-received", ""),
		bystander,
	)
	srv, rec := newBindingReactor(t, peer, conn)
	require.Contains(t, fedUpdates(srv, peer), "bgp-rib")

	next := withBusGrants(peer.settings,
		operatorGrant("bgp-rib", "update-received state", ""),
		bystander)
	copier, reason := peerSettingsSwapPlan(peer.settings, next, peer.session)
	require.Empty(t, reason, "a changed receive-only feed swaps")
	mustApplyHotSwappableSettings(t, peer, next, copier)

	steps := rec.recorded()
	require.Len(t, steps, 2, "a down then an up")
	assert.Equal(t, "down", steps[0].event)
	assert.Equal(t, "up", steps[1].event)
	for _, step := range steps {
		assert.Equal(t, []string{"bgp-rib"}, step.processes, "no other process is told")
		assert.NotContains(t, step.graphFed, "bgp-rib", "the edge is absent between the down and the up")
		assert.Contains(t, step.graphFed, "bystander", "the kept endpoint keeps its edge")
		assert.Zero(t, step.wireFrames, "the ROUTE-REFRESH follows the up")
	}
	assert.Contains(t, fedUpdates(srv, peer), "bgp-rib")
	assert.Len(t, bgpFrames(t, conn.written()), 1, "one ROUTE-REFRESH for the one family")
}

// TestChangedFeedOfAnEndpointFedOpenKeepsItsFeed changes the feed of an endpoint
// the peer also names for bgp:open, through the same apply as a reload.
//
// VALIDATES: the endpoint is told down, then up, and the peer's bus block and the
// published graph then hold the new feed.
// PREVENTS: the apply leaving the block it wrote between the down and the up, which
// names the endpoint nowhere: the session stays up and the endpoint hears nothing
// more of the peer.
func TestChangedFeedOfAnEndpointFedOpenKeepsItsFeed(t *testing.T) {
	peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
	setSessionFacts(peer, true, true)
	peer.settings.Bus = testBusBlockForGrants(operatorGrant("bgp-rib", "update-received open-received", ""))
	srv, rec := newBindingReactor(t, peer, conn)
	require.Contains(t, fedUpdates(srv, peer), "bgp-rib")

	next := withBusGrants(peer.settings, operatorGrant("bgp-rib", "update-received open-received state", ""))
	copier, reason := peerSettingsSwapPlan(peer.settings, next, peer.session)
	require.Empty(t, reason, "a changed receive-only feed swaps")
	mustApplyHotSwappableSettings(t, peer, next, copier)

	steps := rec.recorded()
	require.Len(t, steps, 2, "a down then an up")
	assert.Equal(t, "down", steps[0].event)
	assert.Equal(t, "up", steps[1].event)
	assert.True(t, plugin.BusBlockEqual(next.Bus, peer.settings.Bus), "the peer holds the new bus block")
	assert.Contains(t, fedUpdates(srv, peer), "bgp-rib", "the endpoint is fed after the up")
}

// TestSentDirectionGrantNeedsNothingAdvertised proves AC-13: a feed covering
// the routes this speaker sent restarts once the session advertised one, since
// nothing re-sends them, and swaps on a session that advertised nothing, where
// the apply keeps the one connection and writes nothing. The wildcard restarts
// either way, for AC-2's reason.
func TestSentDirectionGrantNeedsNothingAdvertised(t *testing.T) {
	for _, receive := range []string{"update-sent state", "update"} {
		t.Run(receive+" advertised", func(t *testing.T) {
			peer, _ := newInitialSyncPeer(t, true, family.IPv4Unicast)
			peer.settings.Bus = testBusNone()
			setSessionFacts(peer, false, true)
			peer.session.advertised.Store(true)
			require.True(t, peer.hasAdvertised())
			_, reason := peerSettingsSwapPlan(peer.settings, withBusGrants(peer.settings, operatorGrant("monitor", receive, "")), peer.session)
			assert.Equal(t, "Bus", reason)
		})
		t.Run(receive+" nothing advertised", func(t *testing.T) {
			peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
			peer.settings.Bus = testBusNone()
			setSessionFacts(peer, false, false)
			session := peer.session
			next := withBusGrants(peer.settings, operatorGrant("monitor", receive, ""))
			copier, reason := peerSettingsSwapPlan(peer.settings, next, peer.session)
			require.Empty(t, reason)
			mustApplyHotSwappableSettings(t, peer, next, copier)
			assert.Same(t, session, peer.session, "one connection")
			assert.Equal(t, PeerStateEstablished, peer.State())
			assert.Empty(t, conn.written(), "no NOTIFICATION and nothing to ask for")
		})
	}
	peer, _ := newInitialSyncPeer(t, true, family.IPv4Unicast)
	peer.settings.Bus = testBusNone()
	setSessionFacts(peer, false, true)
	_, reason := peerSettingsSwapPlan(peer.settings, withBusGrants(peer.settings, operatorGrant("monitor", "*", "")), peer.session)
	assert.Equal(t, "Bus", reason)
}

// TestRouteFreeGrantNeedsNoCatchUp proves AC-14: a feed carrying no route needs
// no catch-up, even on a peer that sent routes and cannot re-send them, and a
// plugin-registered type counts as route-bearing.
func TestRouteFreeGrantNeedsNoCatchUp(t *testing.T) {
	peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
	peer.settings.Bus = testBusNone()
	setSessionFacts(peer, true, false)
	session := peer.session
	_, rec := newBindingReactor(t, peer, conn)

	next := withBusGrants(peer.settings, operatorGrant("watcher", "state", ""))
	copier, reason := peerSettingsSwapPlan(peer.settings, next, peer.session)
	require.Empty(t, reason, "a route-free feed does not restart")
	mustApplyHotSwappableSettings(t, peer, next, copier)
	assert.Same(t, session, peer.session)
	assert.Empty(t, conn.written(), "no ROUTE-REFRESH and no NOTIFICATION")
	steps := rec.recorded()
	require.Len(t, steps, 1)
	assert.Equal(t, "up", steps[0].event)

	plugged := endpointFeedSpec{msgs: map[string]events.Direction{"update-rpki": events.DirReceived}}
	received, sent := plugged.routeDirections()
	assert.True(t, received, "a plugin-registered type is route-bearing")
	assert.False(t, sent)
}

// TestBindRacesEstablished proves the session check of AC-17: the session the
// up was delivered for is gone by the write, so the attached process is told
// down again and the session restarts, rather than leave it with an up that
// belongs to no session or a second one from the next.
func TestBindRacesEstablished(t *testing.T) {
	peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
	peer.settings.Bus = testBusNone()
	setSessionFacts(peer, true, true)
	_, rec := newBindingReactor(t, peer, conn)
	replacement := NewSession(peer.settings)
	rec.onBind = func() {
		peer.mu.Lock()
		peer.session = replacement
		peer.mu.Unlock()
	}

	next := withBusGrants(peer.settings, operatorGrant("monitor", "update-received state", ""))
	copier, reason := peerSettingsSwapPlan(peer.settings, next, peer.session)
	require.Empty(t, reason)
	mustApplyHotSwappableSettings(t, peer, next, copier)

	var evs []string
	for _, step := range rec.recorded() {
		evs = append(evs, step.event+":"+strings.Join(step.processes, ","))
	}
	assert.Equal(t, []string{"up:monitor", "down:monitor"}, evs, "exactly one up, matched by a down")
	assert.Empty(t, conn.written(), "no ROUTE-REFRESH on a session the up was not about")
}

// TestIdenticalOperatorBindingReplacingDerived proves AC-18: an equivalent bus
// block changes nothing: no restart, and no process told down or up.
func TestIdenticalOperatorBindingReplacingDerived(t *testing.T) {
	peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
	setSessionFacts(peer, true, false)
	peer.settings.Bus = withDerivedRIBFeed(t, peer.settings).Bus
	_, rec := newBindingReactor(t, peer, conn)

	next := withBusGrants(peer.settings, operatorGrant("bgp-rib", "update-received state", ""))
	assert.True(t, peerSettingsEqual(peer.settings, next), "the two bus blocks are equivalent")
	copier, reason := peerSettingsSwapPlan(peer.settings, next, peer.session)
	require.Empty(t, reason)
	mustApplyHotSwappableSettings(t, peer, next, copier)
	assert.Empty(t, rec.recorded())
	assert.Empty(t, conn.written())
}

// graphUpObserver stands where the event dispatcher's observer stands, and
// records at each FSM up and each FSM down the processes the published graph
// feeds the peer's state event: the set onPeerStateChange reads at delivery
// time and sends the event to.
type graphUpObserver struct {
	srv *pluginserver.Server

	mu    sync.Mutex
	fed   [][]string
	downs [][]string
}

func (o *graphUpObserver) OnPeerEstablished(peer *Peer) {
	fed := recv(o.srv.DeliveryGraph(), bgpevents.EventState, events.DirUnspecified, peer.settings.Address.String())
	o.mu.Lock()
	o.fed = append(o.fed, fed)
	o.mu.Unlock()
}

func (o *graphUpObserver) OnPeerClosed(peer *Peer, _ sessionClose) {
	fed := recv(o.srv.DeliveryGraph(), bgpevents.EventState, events.DirUnspecified, peer.settings.Address.String())
	o.mu.Lock()
	o.downs = append(o.downs, fed)
	o.mu.Unlock()
}

// downsTo counts the downs name received: the targeted ones the recorder saw
// and the FSM ones whose graph read fed it.
func downsTo(name string, rec *bindRecorder, obs *graphUpObserver) int {
	count := 0
	for _, step := range rec.recorded() {
		if step.event == "down" && slices.Contains(step.processes, name) {
			count++
		}
	}
	obs.mu.Lock()
	defer obs.mu.Unlock()
	for _, fed := range obs.downs {
		if slices.Contains(fed, name) {
			count++
		}
	}
	return count
}

// upsTo counts the ups name received: the targeted ones the recorder saw and
// the FSM ones whose graph read fed it.
func upsTo(name string, rec *bindRecorder, obs *graphUpObserver) int {
	count := 0
	for _, step := range rec.recorded() {
		if step.event == "up" && slices.Contains(step.processes, name) {
			count++
		}
	}
	obs.mu.Lock()
	defer obs.mu.Unlock()
	for _, fed := range obs.fed {
		if slices.Contains(fed, name) {
			count++
		}
	}
	return count
}

// setUpPhase moves the peer's up phase the way announceEstablished does.
func setUpPhase(peer *Peer, phase sessionUpPhase) {
	peer.mu.RLock()
	session := peer.session
	r := peer.reactor
	peer.mu.RUnlock()
	peer.markSessionUp(r, session, phase)
}

// TestAttachBeforeEstablishedUpIsOneUp proves AC-17's Established window: the
// FSM published Established and has not yet told the plugins (setState runs
// before announceEstablished). A reload attaching a process inside that
// window must leave it exactly one up: the FSM's own, which reads the graph the
// reload published, and no targeted one.
//
// Method: an Established session whose up phase is unspecified, the apply,
// then announceEstablished with an observer reading the graph as the
// dispatcher does. Red when the apply judges the session by State() alone.
func TestAttachBeforeEstablishedUpIsOneUp(t *testing.T) {
	peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
	peer.settings.Bus = testBusNone()
	setSessionFacts(peer, false, true)
	srv, rec := newBindingReactor(t, peer, conn)
	obs := &graphUpObserver{srv: srv}
	peer.reactor.addPeerObserver(obs)
	session := peer.session
	setUpPhase(peer, sessionUpUnspecified)

	next := withBusGrants(peer.settings, operatorGrant("monitor", "update-received state", ""))
	copier, reason := peerSettingsSwapPlan(peer.settings, next, peer.session)
	require.Empty(t, reason)
	mustApplyHotSwappableSettings(t, peer, next, copier)
	peer.announceEstablished(peer.reactor, session)

	assert.Equal(t, 1, upsTo("monitor", rec, obs), "the attached process is told up exactly once")
	assert.Same(t, session, peer.session, "the session is kept")
}

// TestAttachWhileUpDeliveringRestarts proves the other half of the window: the
// FSM up is being delivered, so nobody can say whether it read the graph
// before or after the publish. The session restarts, and the attached process
// was told nothing targeted.
func TestAttachWhileUpDeliveringRestarts(t *testing.T) {
	peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
	peer.settings.Bus = testBusNone()
	setSessionFacts(peer, false, true)
	_, rec := newBindingReactor(t, peer, conn)
	setUpPhase(peer, sessionUpDelivering)

	next := withBusGrants(peer.settings, operatorGrant("monitor", "update-received state", ""))
	copier, reason := peerSettingsSwapPlan(peer.settings, next, peer.session)
	require.Empty(t, reason)
	mustApplyHotSwappableSettings(t, peer, next, copier)

	assert.Empty(t, rec.recorded(), "no targeted up while the FSM up is in flight")
	assertTeardownQueued(t, peer)
}

// TestAttachWhileNegotiatedRestarts proves the OpenConfirm window: the
// negotiated event went out on entry to OpenConfirm and the FSM up has not
// started, so nobody can say whether the attached process got the event. The
// session restarts rather than hand that process an up with no negotiated
// event before it, and the process was told nothing targeted.
func TestAttachWhileNegotiatedRestarts(t *testing.T) {
	peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
	peer.settings.Bus = testBusNone()
	setSessionFacts(peer, false, true)
	_, rec := newBindingReactor(t, peer, conn)
	setUpPhase(peer, sessionUpNegotiated)

	next := withBusGrants(peer.settings, operatorGrant("monitor", "update-received state", ""))
	copier, reason := peerSettingsSwapPlan(peer.settings, next, peer.session)
	require.Empty(t, reason)
	mustApplyHotSwappableSettings(t, peer, next, copier)

	assert.Empty(t, rec.recorded(), "no targeted up while the session is in OpenConfirm")
	assertTeardownQueued(t, peer)
}

// TestAttachWhileUpPhaseMovesRestarts proves the step-3 comparison: the FSM up
// starts between step 1, which saw no up, and the publish. Its graph read is
// then on either side of the publish, so the session restarts.
//
// Method: the copier's first call runs inside step 1, after the phase read,
// and moves the phase there.
func TestAttachWhileUpPhaseMovesRestarts(t *testing.T) {
	peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
	peer.settings.Bus = testBusNone()
	setSessionFacts(peer, false, true)
	_, rec := newBindingReactor(t, peer, conn)
	setUpPhase(peer, sessionUpUnspecified)

	next := withBusGrants(peer.settings, operatorGrant("monitor", "update-received state", ""))
	copier, reason := peerSettingsSwapPlan(peer.settings, next, peer.session)
	require.Empty(t, reason)
	calls := 0
	moving := func(dst, src *PeerSettings) {
		calls++
		if calls == 1 {
			setUpPhase(peer, sessionUpDelivering)
		}
		copier(dst, src)
	}
	mustApplyHotSwappableSettings(t, peer, next, moving)

	assert.Empty(t, rec.recorded(), "no targeted up: step 1 saw no up announced")
	assertTeardownQueued(t, peer)
}

// TestDetachedProcessToldDownWhenSessionClosesAfterPublish proves the step-4
// down for a detached process: the session was up at step 1 and closes after
// the publish took the process's edge away, so the FSM down will not reach it.
// The apply tells it down anyway.
//
// Method: the copier's second call runs inside step 3, after the session
// check and before the publish, and moves the peer out of Established there.
func TestDetachedProcessToldDownWhenSessionClosesAfterPublish(t *testing.T) {
	peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
	setSessionFacts(peer, true, true)
	peer.settings.Bus = testBusBlockForGrants(operatorGrant("monitor", "update-received state", ""))
	_, rec := newBindingReactor(t, peer, conn)

	next := withBusGrants(peer.settings)
	copier, reason := peerSettingsSwapPlan(peer.settings, next, peer.session)
	require.Empty(t, reason, "removing a feed-only endpoint swaps")
	calls := 0
	closing := func(dst, src *PeerSettings) {
		calls++
		if calls == 2 {
			peer.state.Store(int32(PeerStateConnecting))
		}
		copier(dst, src)
	}
	mustApplyHotSwappableSettings(t, peer, next, closing)

	var evs []string
	for _, step := range rec.recorded() {
		evs = append(evs, step.event+":"+strings.Join(step.processes, ","))
	}
	assert.Equal(t, []string{"down:monitor"}, evs, "the detached process is told down")
}

// TestAttachWhileSessionClosingIsToldDown proves review finding I5: the
// session closes while a reload attaches a process. The FSM down reads the
// graph before the publish carries the new edge, so it misses the process the
// reload has just told up. The apply MUST tell that process down itself, and
// MUST NOT restart: the session is going away on its own, and a teardown
// queued now is drained by the next session, which then reads a Cease.
//
// Method: the recorder's hook runs the FSM's close announcement right after
// the targeted up (step 2), so its graph read lands before the step-3 publish
// with no sleep. An observer reads the graph as the dispatcher's down does.
// The cases differ in how far the close got before the publish: only marked,
// cleared as runOnce's defer clears it, replaced by the next session, or
// replaced by a next session whose FSM up already read the graph without the
// process, which must restart that session and no other.
// Red when nothing marks the session closing before that read, or when the
// apply restarts a session that is no longer the one step 1 judged.
//
// VALIDATES: announceClosed and applyHotSwappableSettings step 4.
// PREVENTS: a process holding an up for a session no down reached it for,
// and a Cease sent to the session that follows.
func TestAttachWhileSessionClosingIsToldDown(t *testing.T) {
	for _, tc := range []struct {
		name   string
		next   func() *Session // the session the defer leaves, nil for none
		gone   bool            // runOnce's defer ran before the publish
		nextUp bool            // the next session's FSM up already ran
	}{
		{name: "marked"},
		{name: "cleared", gone: true},
		{name: "replaced", gone: true, next: func() *Session { return &Session{} }},
		{name: "replaced-up", gone: true, next: func() *Session { return &Session{} }, nextUp: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
			peer.settings.Bus = testBusNone()
			setSessionFacts(peer, true, true)
			srv, rec := newBindingReactor(t, peer, conn)
			obs := &graphUpObserver{srv: srv}
			peer.reactor.addPeerObserver(obs)
			session := peer.session
			var successor *Session
			rec.onBind = func() {
				peer.announceClosed(peer.reactor, session)
				peer.announceDown(peer.reactor, closeWithReason(rpc.ReasonTCPFailure))
				if !tc.gone {
					return
				}
				// What runOnce's defer does once the session's run returns.
				peer.mu.Lock()
				peer.session = nil
				if tc.next != nil {
					successor = tc.next()
					peer.session = successor
				}
				peer.upSession = nil
				peer.upPhase = sessionUpUnspecified
				peer.mu.Unlock()
				if successor != nil {
					// The initial-sync gate and End-of-RIB mark live on the
					// session, so the successor carries the closed gate the
					// fixture set (newInitialSyncPeer).
					peer.setTestInitialSync(1, true)
				}
				if tc.nextUp {
					// The next session's FSM up read the graph before the
					// publish, without the attached process's edge.
					setUpPhase(peer, sessionUpDelivered)
				}
			}

			next := withBusGrants(peer.settings, operatorGrant("monitor", "update-received state", ""))
			copier, reason := peerSettingsSwapPlan(peer.settings, next, peer.session)
			require.Empty(t, reason)
			mustApplyHotSwappableSettings(t, peer, next, copier)

			require.Equal(t, 1, upsTo("monitor", rec, obs), "the attached process was told up once")
			assert.Equal(t, 1, downsTo("monitor", rec, obs), "and down once for the session that closed")
			assert.Empty(t, bgpFrames(t, conn.written()), "a closing session is sent no ROUTE-REFRESH")
			peer.mu.RLock()
			defer peer.mu.RUnlock()
			var teardowns []*Session
			for _, op := range peer.opQueue {
				if op.Type == PeerOpTeardown {
					teardowns = append(teardowns, op.TeardownSession)
				}
			}
			if !tc.nextUp {
				assert.Empty(t, teardowns, "neither the closing session nor the next one is restarted")
				return
			}
			// The next session's up missed the process, so only a restart of
			// THAT session gives it an up: the one after reads the published
			// graph.
			require.Len(t, teardowns, 1, "the next session is restarted")
			assert.Same(t, successor, teardowns[0], "the restart is for the next session, not one after it")
		})
	}
}

// TestQueuedRestartDoesNotEndTheNextSession proves a binding restart reaches
// only the session it was decided for. A restart decided while the initial
// routing update runs waits in the op queue, and the queue outlives the
// session, so the next session's drain would otherwise send its Cease.
//
// Method: one peer, two Established sessions on recording connections. The
// restart is asked for one session while another may be the peer's by the
// time it is asked or drained; sendInitialRoutes then drains on the peer's
// session, and the wire says whether a NOTIFICATION left.
//
// VALIDATES: restartForBinding's target and the drain's TeardownSession check.
// PREVENTS: a Cease on a session that did nothing to earn it.
func TestQueuedRestartDoesNotEndTheNextSession(t *testing.T) {
	for _, tc := range []struct {
		name          string
		askAfterSwap  bool // the restart is asked after the next session replaced the first
		forNext       bool // the restart is for the next session
		notifications int
	}{
		{name: "queued-for-earlier", notifications: 0},
		{name: "asked-for-earlier", askAfterSwap: true, notifications: 0},
		{name: "for-current", askAfterSwap: true, forNext: true, notifications: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			peer, _ := newInitialSyncPeer(t, true, family.IPv4Unicast)
			first := peer.session
			other, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
			next := other.session
			target := first
			if tc.forNext {
				target = next
			}
			swap := func() {
				peer.mu.Lock()
				peer.session = next
				peer.mu.Unlock()
			}
			if tc.askAfterSwap {
				swap()
				peer.restartForBinding(target, []string{"monitor"}, "test restart")
			} else {
				peer.restartForBinding(target, []string{"monitor"}, "test restart")
				swap()
			}

			peer.runInitialSyncNow()

			notifications := 0
			for _, frame := range bgpFrames(t, conn.written()) {
				if frame[18] == 3 {
					notifications++
				}
			}
			assert.Equal(t, tc.notifications, notifications, "NOTIFICATIONs on the next session's wire")
		})
	}
}

// assertTeardownQueued checks the apply restarted the session: the peer is
// still sending its initial routes, so the teardown waits in its op queue.
func assertTeardownQueued(t *testing.T, peer *Peer) {
	t.Helper()
	peer.mu.RLock()
	defer peer.mu.RUnlock()
	for i := range peer.opQueue {
		if peer.opQueue[i].Type == PeerOpTeardown {
			return
		}
	}
	t.Fatal("the apply queued no session restart")
}
