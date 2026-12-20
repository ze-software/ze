// Design: docs/architecture/api/process-protocol.md -- a restarted endpoint is told of the sessions already up.
// Related: register_process_replacement.go -- the code under test.
package reactor

import (
	"context"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	bgpserver "github.com/ze-software/ze/internal/component/bgp/server"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: the replacement of a process that ended is told, with a state up of
// reason attached, about each session that is up, also one that came up while no
// process of that name ran. A session whose own up the replacement took is not
// told again. The up names the last UPDATE published before it, and the peer is
// asked for its routes again. A peer that cannot send them again keeps its
// session, and the up names no UPDATE, so the replacement does not claim routes
// it lacks.
// PREVENTS: a restarted bgp-adj-rib-in that never hears of a quiet source, so
// that every new route-server client waits two minutes and gets no route.
func TestReplacedProcessIsToldOfRunningSessions(t *testing.T) {
	type step struct {
		event string
		after uint64
	}
	for _, test := range []struct {
		name      string
		routes    bool // the peer announced routes on this session
		refresh   bool // the peer advertised Route Refresh
		absent    bool // the session came up while no process ran, so none took its up
		started   bool // the replacement subscribed in time to take the session's own up
		closes    bool // the session closes while the replacement takes its up
		want      []step
		refreshes int
	}{
		{name: "peer sends its routes again", routes: true, refresh: true, want: []step{{"up", 80}}, refreshes: 1},
		{name: "peer announced no route", refresh: true, want: []step{{"up", 80}}},
		{name: "peer cannot send its routes again", routes: true, want: []step{{"up", 0}}},
		{name: "session came up while no process ran", routes: true, refresh: true, absent: true, want: []step{{"up", 80}}, refreshes: 1},
		{name: "replacement took the session's own up", routes: true, refresh: true, started: true},
		{name: "session closes meanwhile", routes: true, refresh: true, closes: true, want: []step{{"up", 80}, {"down", 0}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
			peer.settings.Bus = testBusBlockForGrants(
				operatorGrant("bystander", "update-received state", ""), operatorGrant("monitor", "update-received state", ""))
			setSessionFacts(peer, test.routes, test.refresh)
			session := peer.session
			_, rec := newBindingReactor(t, peer, conn)
			r := peer.reactor
			peer.acceptedReceive(80).complete(80)

			if !test.absent {
				session.pluginReadiness.AcknowledgeProcessPeerUp("monitor")
			}
			r.forgetEndedProcess("monitor")
			if test.started {
				session.pluginReadiness.AcknowledgeProcessPeerUp("monitor")
			}
			if test.closes {
				rec.onBind = func() { peer.markSessionUp(r, session, sessionUpClosing) }
			}
			require.NoError(t, r.attachReplacedProcess(t.Context(), "monitor"))

			var got []step
			for _, recorded := range rec.recorded() {
				require.Equal(t, []string{"monitor"}, recorded.processes, "only the replacement is told")
				if recorded.event == "up" {
					require.Equal(t, rpc.ReasonAttached, recorded.reason)
					require.Zero(t, recorded.replay, "an attached up owes no initial replay")
					require.Zero(t, recorded.wireFrames, "the up precedes the ROUTE-REFRESH")
				}
				got = append(got, step{recorded.event, recorded.after})
			}
			require.Equal(t, test.want, got)
			frames := bgpFrames(t, conn.written())
			require.Len(t, frames, test.refreshes)
			for _, frame := range frames {
				require.Equal(t, byte(5), frame[18], "message type ROUTE-REFRESH")
			}
			require.Same(t, session, peer.session, "a replacement never costs a peer its session")

			require.NoError(t, r.attachReplacedProcess(t.Context(), "monitor"))
			require.Len(t, rec.recorded(), len(test.want), "a replacement is told once")
			require.NoError(t, r.attachReplacedProcess(t.Context(), "watcher"))
			require.Len(t, rec.recorded(), len(test.want), "a process the peer does not feed is told nothing")
			require.Len(t, bgpFrames(t, conn.written()), test.refreshes, "and the peer is asked for nothing more")
		})
	}
}

// VALIDATES: a replacement has heard of every session before the first peer is
// asked for its routes, and each peer that announced a route by then is asked.
// PREVENTS: a restarted bgp-rs that gets a source's answer before it was told of
// a client: it forwards the route to the sessions it knows, and the client, whose
// up owes no replay, never gets it.
func TestReplacedProcessIsToldOfEverySessionFirst(t *testing.T) {
	for _, test := range []struct {
		name      string
		announced bool // the peers announced routes before the restart, else while the last session is told
	}{
		{name: "routes before the restart", announced: true},
		{name: "first route while another session is told"},
	} {
		t.Run(test.name, func(t *testing.T) {
			first, firstConn := newInitialSyncPeer(t, true, family.IPv4Unicast)
			first.settings.Bus = testBusBlockForGrants(operatorGrant("monitor", "update-received state", ""))
			setSessionFacts(first, test.announced, true)
			second, secondConn := newInitialSyncPeer(t, true, family.IPv4Unicast)
			second.settings.Address = netip.MustParseAddr("10.0.0.3")
			second.addrString = "10.0.0.3"
			second.settings.Bus = testBusBlockForGrants(operatorGrant("monitor", "update-received state", ""))
			setSessionFacts(second, test.announced, true)

			srv, rec := newBindingReactor(t, first, firstConn)
			r := first.reactor
			second.mu.Lock()
			second.reactor = r
			second.mu.Unlock()
			r.mu.Lock()
			r.peers[second.settings.PeerKey()] = second
			r.publishDeliveryGraphLocked()
			r.mu.Unlock()
			require.Contains(t, fedUpdates(srv, first), "monitor")
			require.Contains(t, fedUpdates(srv, second), "monitor")

			var askedAtUp []int
			rec.onBind = func() {
				askedAtUp = append(askedAtUp, len(bgpFrames(t, firstConn.written()))+len(bgpFrames(t, secondConn.written())))
				if len(askedAtUp) == 2 {
					first.session.receivedRoute.Store(true)
					second.session.receivedRoute.Store(true)
				}
			}
			require.NoError(t, r.attachReplacedProcess(t.Context(), "monitor"))

			require.Equal(t, []int{0, 0}, askedAtUp, "no peer is asked before both sessions were told")
			for _, conn := range []*recordingConn{firstConn, secondConn} {
				frames := bgpFrames(t, conn.written())
				require.Len(t, frames, 1, "each peer is asked once for its one family")
				require.Equal(t, byte(5), frames[0][18], "message type ROUTE-REFRESH")
			}
		})
	}
}

// VALIDATES: a peer whose write path another writer holds does not hold the
// restart of a plugin: the replacement is told of every session, the peers with a
// free path are asked, the missed request is reported, and the context the
// restart runs under has not ended.
// PREVENTS: one peer that stopped reading failing the restart of every plugin it
// feeds, after which the plugin stays down.
//
// Method: the test holds the write path of the stuck peers, as a forward writer
// blocked on a full socket does. The second row has more stuck peers than the
// context has seconds, so a wait of a second for each of them would outlast it.
func TestStuckPeerDoesNotHoldAReplacement(t *testing.T) {
	for _, test := range []struct {
		name  string
		stuck int
		limit time.Duration
	}{
		{name: "one stuck peer", stuck: 1, limit: 10 * time.Second},
		{name: "more stuck peers than the restart has seconds", stuck: 5, limit: 4 * time.Second},
	} {
		t.Run(test.name, func(t *testing.T) {
			logs := rfc5882WarnSink(t)
			peers := make([]*Peer, test.stuck+1)
			conns := make([]*recordingConn, len(peers))
			for i := range peers {
				peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
				peer.settings.Address = netip.AddrFrom4([4]byte{10, 0, 1, byte(i + 1)})
				peer.addrString = peer.settings.Address.String()
				peer.settings.Bus = testBusBlockForGrants(operatorGrant("monitor", "update-received state", ""))
				setSessionFacts(peer, true, true)
				peers[i], conns[i] = peer, conn
			}
			_, rec := newBindingReactor(t, peers[0], conns[0])
			r := peers[0].reactor
			for _, peer := range peers[1:] {
				peer.mu.Lock()
				peer.reactor = r
				peer.mu.Unlock()
			}
			r.mu.Lock()
			for _, peer := range peers[1:] {
				r.peers[peer.settings.PeerKey()] = peer
			}
			r.publishDeliveryGraphLocked()
			r.mu.Unlock()

			stuck := peers[:test.stuck]
			releases := make([]func(), len(stuck))
			for i, peer := range stuck {
				releases[i] = holdWritePath(peer.session)
			}
			releaseAll := func() {
				for _, release := range releases {
					release()
				}
			}
			t.Cleanup(releaseAll)

			ctx, cancel := context.WithTimeout(t.Context(), test.limit)
			defer cancel()
			attached := make(chan error, 1)
			go func() { attached <- r.attachReplacedProcess(ctx, "monitor") }()
			var err error
			select {
			case err = <-attached:
			case <-ctx.Done():
				releaseAll()
				t.Fatalf("the restart waited for a stuck peer until its own context ended, then returned %v", <-attached)
			}
			require.NoError(t, err)
			require.NoError(t, ctx.Err(), "the restart still has time to finish")

			require.Len(t, rec.recorded(), len(peers), "the replacement is told of every session")
			frames := bgpFrames(t, conns[test.stuck].written())
			require.Len(t, frames, 1, "the peer with a free write path is asked")
			require.Equal(t, byte(5), frames[0][18], "message type ROUTE-REFRESH")
			for i, peer := range stuck {
				require.Empty(t, conns[i].written())
				require.Contains(t, logs.String(), "peer "+peer.addrString+": ROUTE-REFRESH", "the missed request is reported")
			}
			require.Equal(t, len(stuck), strings.Count(logs.String(), errWritePathBusy.Error()))
		})
	}
}

// VALIDATES: a process that a reload attached while it was being started again is
// told of the session once. When no process of that name ran during the reload,
// the up reached nobody, and the process is told when it starts.
// PREVENTS: two ups for one session with no down between them, which the ExaBGP
// bridge passes on to its script, and a reload that marks a session as told when
// nothing heard of it.
//
// Method: the production dispatcher and plugin server, and a process that
// subscribes to state events, so the acknowledgement is the delivery's own.
func TestReloadAndReplacementTellAProcessOnce(t *testing.T) {
	for _, test := range []struct {
		name      string
		running   bool // the replacement subscribed before the reload
		refreshes int  // the reload asks the peer, and so does an up that was still owed
	}{
		{name: "replacement runs during the reload", running: true, refreshes: 1},
		{name: "no process runs during the reload", refreshes: 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
			setSessionFacts(peer, true, true)
			r := New(&Config{ListenAddr: "127.0.0.1:0"})
			srv := flowForwardPluginServer(t, r)
			setupDeliveryGraphTestServer(t, srv, "monitor")
			r.api = srv
			dispatcher := bgpserver.NewEventDispatcher(srv)
			r.eventDispatcher = dispatcher
			r.bindEvents = dispatcher
			peer.settings.Bus = testBusNone()
			r.peers[peer.settings.PeerKey()] = peer
			peer.mu.Lock()
			peer.reactor = r
			peer.mu.Unlock()
			r.mu.Lock()
			r.publishDeliveryGraphLocked()
			r.mu.Unlock()

			// The predecessor took the session's own up, then ended.
			peer.session.pluginReadiness.AcknowledgeProcessPeerUp("monitor")
			r.forgetEndedProcess("monitor")

			log := &stateLog{}
			start := func() {
				go answerStateEvents(t.Context(), newStateSubscriber(t, srv, "monitor"), log, nil)
			}
			if test.running {
				start()
			}
			next := withBusGrants(peer.settings, operatorGrant("monitor", "update-received state", ""))
			copier, reason := peerSettingsSwapPlan(peer.settings, next, peer.session)
			require.Empty(t, reason)
			mustApplyHotSwappableSettings(t, peer, next, copier)
			if !test.running {
				require.Empty(t, log.recorded())
				start()
			}
			require.NoError(t, r.attachReplacedProcess(t.Context(), "monitor"))

			got := log.recorded()
			require.Len(t, got, 1, "one up for one session: %v", got)
			require.Contains(t, got[0], `\"state\":\"up\"`)
			require.Contains(t, got[0], `\"reason\":\"`+rpc.ReasonAttached+`\"`)
			require.Len(t, bgpFrames(t, conn.written()), test.refreshes)
		})
	}
}
