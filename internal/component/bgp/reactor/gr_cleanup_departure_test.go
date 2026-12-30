// Design: docs/guide/graceful-restart.md -- the loss of a graceful neighbor while another source leaves
// Related: end_of_rib_during_departure_test.go -- the same overlap at an End-of-RIB
// Related: election_retained_test.go -- each step of such an election alone
// Related: rs_withdrawal_convergence_test.go -- publishLookupTap and lookupSizes

package reactor

import (
	"bytes"
	"context"
	"net"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/retention"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// The capabilities of the neighbor that is lost, as its OPEN carries them.
var (
	// grLossShort: Graceful Restart, 120 seconds, IPv4 unicast, forwarding kept.
	grLossShort = []byte{64, 6, 0, 120, 0, 1, 1, 0x80}
	// grLossLongOnly: Graceful Restart with no family, and IPv4 unicast in the LLGR
	// capability alone, 60 seconds. Its Restart Time counts as zero (RFC 9494
	// Section 4.2), so the long-lived period starts at the loss.
	grLossLongOnly = []byte{64, 2, 0, 120, 71, 7, 0, 1, 1, 0x80, 0, 0, 60}
)

// TestGRCleanupWithDepartureInProgress loses a graceful neighbor A while Ze decides
// the departure of another source B, with the real bgp-gr, bgp-rib and forwarder.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-27 (r) and A-17: at a first
// loss, at a first loss of a family that only the LLGR capability lists, and at a
// second loss before the End-of-RIB, the client ends on A's route, and the handling
// of A's loss finishes.
// PREVENTS: bgp-gr's cleanup and an election that wait for each other until a time
// limit, and a client left without a route that Ze retains.
// Method: the election for B's prefix is held inside bgp-rib's answer. It goes on once
// A is lost. At the second loss it goes on once bgp-gr published the cleanup that opens
// its purge. bgp-gr is inside its handler then: the forwarder settles that cleanup only
// after the client's worker decided it, and that worker is held.
func TestGRCleanupWithDepartureInProgress(t *testing.T) {
	for _, forwarder := range []string{grPurgeRouteServer, grPurgeReflector} {
		t.Run(forwarder, func(t *testing.T) {
			t.Run("first loss", func(t *testing.T) { grCleanupWithDeparture(t, forwarder, grLossShort, false) })
			t.Run("first loss, long-lived only", func(t *testing.T) { grCleanupWithDeparture(t, forwarder, grLossLongOnly, false) })
			t.Run("second loss before End-of-RIB", func(t *testing.T) { grCleanupWithDeparture(t, forwarder, grLossShort, true) })
		})
	}
}

func grCleanupWithDeparture(t *testing.T, forwarder string, lost []byte, second bool) {
	t.Helper()
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	longLived := bytes.Equal(lost, grLossLongOnly)
	peers, srv := grCleanupRouter(t, forwarder, lost)
	a := grCleanupConnect(t, peers[0], 0x0a00f301, lost)
	b := grCleanupConnect(t, peers[1], 0x0a00f302, nil)
	client := grCleanupConnect(t, peers[2], 0x0a00f303, grLossLongOnly)
	for _, peer := range peers {
		// A route sent before this fence is lowered can reach the client twice.
		lowEventually(t, func() bool { return !peer.initialUpdateOwed.Load() }, "the peer-up replay fence lowered")
	}
	kept, gone := netip.MustParsePrefix("10.41.0.0/24"), netip.MustParsePrefix("10.42.0.0/24")
	pathA, pathB := collapseASPathValue(4, 65002, 65002), collapseASPathValue(4, 65003)
	attrsA, attrsB := firstASAttrs(4, 65002, 65002), firstASAttrs(4, 65003)
	holds := func(prefix netip.Prefix, path []byte) func() bool {
		return func() bool { return bytes.Contains(ownershipLiveRead(t, client).routes[prefix], path) }
	}

	ownershipLiveSend(t, a, nil, attrsA, kept, gone)
	lowEventually(t, holds(kept, pathA), "the client holds A's route")
	lowEventually(t, holds(gone, pathA), "the client holds A's other route")
	ordinaryBoundaryDrain(t, a)
	if second {
		lowLiveDepart(t, a)
		grCleanupStored(t, srv, a, map[string]uint8{kept.String(): 1, gone.String(): 1})
		a = grCleanupConnect(t, peers[0], 0x0a00f301, lost)
		ownershipLiveSend(t, a, nil, attrsA, kept)
		grCleanupStored(t, srv, a, map[string]uint8{kept.String(): 0, gone.String(): 1})
		ordinaryBoundaryDrain(t, a)
	}
	ownershipLiveSend(t, b, nil, attrsB, kept)
	lowEventually(t, holds(kept, pathB), "the client moved to B's better route")
	ordinaryBoundaryDrain(t, b)
	before := len(ownershipLiveRead(t, client).announcements[kept])

	tap := &lookupSizes{destination: client.peer.Settings().Address, seen: make(map[string]struct{}), hold: make(chan struct{})}
	release := sync.OnceFunc(func() { close(tap.hold) })
	t.Cleanup(release)
	publishLookupTap(t, tap.after)
	lowLiveDepart(t, b)
	lowEventually(t, func() bool {
		requests, _, _ := tap.result()
		return requests == 1
	}, "the election for B's prefix held in bgp-rib's answer")

	// Subscribed only now, so no cleanup of an earlier step can open the round.
	purging := make(chan struct{})
	opened := sync.OnceFunc(func() { close(purging) })
	t.Cleanup(srv.Subscribe(retention.Namespace, retention.CleanupEventType, func(any) { opened() }))
	lowLiveDepart(t, a)
	if second {
		select {
		case <-purging:
		case <-time.After(5 * time.Second):
			t.Fatal("control: bgp-gr never started the purge of the second loss")
		}
	}
	require.True(t, holds(kept, pathB)(), "control: the client lost B's route while its election was held")
	release()

	lowEventually(t, holds(kept, pathA), "the client ends on the route that Ze retains")
	gr := srv.ProcessManager().Get("bgp-gr")
	require.NotNil(t, gr)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	require.NoError(t, gr.DrainEventsApplied(ctx), "bgp-gr did not finish with the loss")
	switch {
	case second:
		grCleanupStored(t, srv, a, map[string]uint8{kept.String(): 1})
		ownershipLiveDecided(t, client, gone)
	case longLived:
		grCleanupStored(t, srv, a, map[string]uint8{kept.String(): 2, gone.String(): 2})
	default:
		grCleanupStored(t, srv, a, map[string]uint8{kept.String(): 1, gone.String(): 1})
	}
	view := ownershipLiveRead(t, client)
	require.Contains(t, string(view.routes[kept]), string(pathA))
	if longLived {
		// RFC 9494 Section 4.3: the route carries LLGR_STALE.
		stale := string([]byte{0xff, 0xff, 0, 6})
		require.Contains(t, string(view.routes[kept]), stale)
		for _, attrs := range view.announcements[kept][before:] {
			if bytes.Contains(attrs, pathA) {
				require.Contains(t, string(attrs), stale, "the client was sent the route without its mark")
			}
		}
	}
	require.Equal(t, PeerStateEstablished, client.peer.State())
	issues := report.Errors(0)
	for i := range issues {
		issue := &issues[i]
		require.NotEqual(t, "doctor-bgp-plugin-events-undelivered", issue.Code, "a delivery reached its time limit: %s", issue.Message)
		require.NotEqual(t, "doctor-bgp-gr-rib-command-failed", issue.Code, "the cleanup reached its time limit: %s", issue.Message)
	}
}

// grCleanupStored waits until bgp-rib holds exactly these prefixes of source, each at
// its stale level.
func grCleanupStored(t *testing.T, srv *pluginserver.Server, source *lowLivePeer, want map[string]uint8) {
	t.Helper()
	address := source.peer.Settings().Address.String()
	lowEventually(t, func() bool {
		levels := grDownStaleLevels(t, llgrWriterRoutes(t, srv, "received", address))
		if len(levels) != len(want) {
			return false
		}
		for prefix, level := range want {
			got, present := levels[prefix]
			if !present {
				return false
			}
			if got != level {
				return false
			}
		}
		return true
	}, "the routes that bgp-rib holds of the lost neighbor")
}

// grCleanupRouter runs two external sources and a client that forwarder serves: a
// route-server client of bgp-rs, or an internal client of bgp-rr. The first source
// can be retained as lost says. None of the peers is connected.
func grCleanupRouter(t *testing.T, forwarder string, lost []byte) ([]*Peer, *pluginserver.Server) {
	t.Helper()
	r := New(&Config{ListenAddr: "127.0.0.1:0"})
	clientAS := uint32(65004)
	if forwarder == grPurgeReflector {
		clientAS = 65000
	}
	settings := []*PeerSettings{
		acceptingLiveSettings(t, "192.0.2.231", 65000, 65002),
		acceptingLiveSettings(t, "192.0.2.232", 65000, 65003),
		acceptingLiveSettings(t, "192.0.2.233", 65000, clientAS),
	}
	for i, wire := range [][]byte{lost, nil, grLossLongOnly} {
		capabilities, err := capability.Parse(wire)
		require.NoError(t, err)
		settings[i].Capabilities = append(settings[i].Capabilities, capabilities...)
		if len(wire) != 0 {
			addTestPeerBusGrant(settings[i], testPeerEndpointGrant{Name: "bgp-gr", Receive: strings.Fields("open state eor")})
		}
	}
	if bytes.Equal(lost, grLossLongOnly) {
		// One peer with long-lived puts this filter in every export list.
		llgrEgressExport(t)(settings[2])
	}
	plugins := []plugin.PluginConfig{
		{Name: routepolicy.PluginName, Internal: true, Encoder: "json"},
		{Name: "bgp-gr", Internal: true, Encoder: "json"},
	}
	receive := "update-received state open-received"
	if forwarder == grPurgeReflector {
		settings[2].RouteReflectorClient = true
		receive += " refresh"
		plugins = append(plugins, plugin.PluginConfig{Name: grPurgeReflector, Internal: true, Encoder: "json"})
	}
	for _, s := range settings {
		if forwarder == grPurgeRouteServer {
			s.RSClient = true
		}
		lowLiveAttachProcess(t, s, "bgp-rib", "update state refresh eor")
		lowLiveAttachProcess(t, s, forwarder, receive)
		lowLiveAttachProcess(t, s, "bgp-adj-rib-in", "update-received state")
		require.NoError(t, r.AddPeer(s))
	}
	srv := flowForwardPluginServer(t, r, plugins...)
	r.SetPluginServer(srv)
	require.NoError(t, r.StartWithContext(context.Background()))
	t.Cleanup(func() { stopAndWait(t, r) })
	startBorrowedPeers(t, r, srv)
	peers := make([]*Peer, 0, len(settings))
	for _, s := range settings {
		peers = append(peers, r.peers[s.PeerKey()])
	}
	t.Cleanup(func() {
		// Stop the restart timers before the plugins and sockets are released.
		for _, peer := range peers {
			r.notifyPeerClosed(peer, closeWithReason(rpc.ReasonPeerRemoved))
		}
	})
	return peers, srv
}

// grCleanupConnect is grPurgeConnect with the restart capabilities of the OPEN given
// by the caller.
func grCleanupConnect(t *testing.T, peer *Peer, identifier uint32, restart []byte) *lowLivePeer {
	t.Helper()
	lowEventually(t, func() bool {
		if peer.currentSession() != nil && peer.SessionState() == fsm.StateActive {
			return true
		}
		lowLiveWakeReconnect(peer)
		return false
	}, "the peer to be Active")
	server, remote := net.Pipe()
	live := &lowLivePeer{peer: peer, remote: remote, stopped: make(chan struct{})}
	live.startCapture(t)
	t.Cleanup(func() {
		// MUST close before joining: the reader may be waiting for a header.
		_ = remote.Close()
		_ = server.Close()
		<-live.stopped
	})
	require.NoError(t, peer.acceptConnection(server))
	as := peer.Settings().PeerAS
	parameters := []byte{
		2, 6, 65, 4, 0, 0, byte(as >> 8), byte(as), // ASN4.
		2, 6, 1, 4, 0, 1, 0, 1, // IPv4 unicast.
	}
	if len(restart) != 0 {
		parameters = append(parameters, 2, byte(len(restart)))
		parameters = append(parameters, restart...)
	}
	live.send(t, message.PackTo(&message.Open{Version: 4, MyAS: uint16(as), HoldTime: 90,
		BGPIdentifier: identifier, OptionalParams: parameters}, nil))
	lowEventually(t, func() bool { return peer.SessionState() == fsm.StateOpenConfirm }, "the OPEN accepted")
	live.send(t, message.PackTo(message.NewKeepalive(), nil))
	lowEventually(t, func() bool {
		return peer.State() == PeerStateEstablished && !peer.pendingSync()
	}, "the peer's initial sync")
	return live
}
