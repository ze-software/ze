// Design: docs/guide/graceful-restart.md -- bgp-gr in a child process, at the start of the long-lived period.
// Related: llgr_down_writer_test.go -- llgrDownLiveRouterWith and llgrDownWire, the same loss with bgp-gr in the daemon.
// Related: rfc4724_purge_queued_update_test.go -- the router and the held queue of bgp-rib.
// RFC 9494 Section 4.2 -- see standards/rfc/short/rfc9494.md.
package reactor

import (
	"net"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// grOnItsOwnConnection is pluginOnItsOwnConnection for bgp-gr.
func grOnItsOwnConnection(t *testing.T) {
	t.Helper()
	pluginOnItsOwnConnection(t, "bgp-gr")
}

// pluginOnItsOwnConnection runs the real plugin name on a connection with no
// DirectBridge, so that each event, command and filter question crosses the
// connection as it does for a plugin in its own process. The caller MUST call
// it before the plugin server starts: the cleanup then runs after that server
// stopped, which WrapRunnerForTest requires.
func pluginOnItsOwnConnection(t *testing.T, name string) {
	t.Helper()
	restore, err := registry.WrapRunnerForTest(name, func(conn net.Conn) net.Conn {
		return struct{ net.Conn }{conn}
	})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, restore()) })
}

// llgrEgressExport gives a peer the export list that a configured long-lived
// period gives it: bgp-gr's llgr-egress, then accept.
func llgrEgressExport(t *testing.T) func(*PeerSettings) {
	t.Helper()
	reg, err := routepolicy.NewRegistry()
	require.NoError(t, err)
	chain, err := policychain.Compile("bgp export", reg,
		[]policychain.Member{{Name: "llgr-egress", Plugin: "bgp-gr"}},
		routepolicy.FinalAccept, policychain.Bases{LocalPreference: 100})
	require.NoError(t, err)
	policy := mustPolicy(t, []routepolicy.Ref{{Name: "bgp-gr:llgr-egress"}}, routepolicy.FinalAccept).WithLibrary(chain)
	return func(s *PeerSettings) { s.ExportPolicy = policy }
}

// TestForkedLongLivedStartAnswersItsOwnFilter keeps bgp-gr, on a connection of its
// own, inside its handler of a lost session while Ze asks its llgr-egress about a
// route. These are cases (b) and (c) of AC-32 of the graceful restart defects.
//
// VALIDATES: bgp-gr in its own process answers llgr-egress while its handler of a lost session waits.
// PREVENTS: the start of the long-lived period refusing every route it resends for rpc.FilterUpdateTimeout,
// and a command that waits for bgp-rib's queue waiting for a route that bgp-gr has to judge.
func TestForkedLongLivedStartAnswersItsOwnFilter(t *testing.T) {
	t.Run("the handler waits for a resend", forkedHandlerWaitsForResend)
	t.Run("the handler waits for the queue of bgp-rib", forkedHandlerWaitsForQueue)
}

// forkedHandlerWaitsForResend loses the session of a peer whose Restart Time is 0,
// so the long-lived period starts inside bgp-gr's handler of the loss. That
// handler sends "request bgp rib source readvertise" and waits for it, while Ze asks
// bgp-gr's own llgr-egress about each route the command sends. The neighbor must
// get the route marked LLGR_STALE, and no withdrawal.
func forkedHandlerWaitsForResend(t *testing.T) {
	grOnItsOwnConnection(t)
	peers, srv := llgrDownLiveRouterWith(t, 0, llgrEgressExport(t))
	source, receiver := peers[0], peers[1]
	t.Cleanup(func() {
		// Stop GR timers before the SDK and sockets are released.
		for _, peer := range peers {
			peer.peer.reactor.notifyPeerClosed(peer.peer, closeWithReason(rpc.ReasonPeerRemoved))
		}
	})
	gr := srv.ProcessManager().Get("bgp-gr")
	require.NotNil(t, gr)
	require.False(t, gr.Conn().HasBridge(), "bgp-gr must run on its connection alone, or this test proves nothing")

	raw := []byte{24, 10, 0, 3}
	source.send(t, message.PackTo(&message.Update{
		PathAttributes: []byte{
			0x40, 1, 1, 0, // ORIGIN: IGP.
			0x40, 2, 0, // AS_PATH: empty iBGP path.
			0x40, 3, 4, 192, 0, 2, 1, // NEXT_HOP: source.
			0x40, 5, 4, 0, 0, 0, 100, // LOCAL_PREF.
		},
		NLRI: raw,
	}, nil))
	lowEventually(t, func() bool {
		announced, stale, withdrawn := llgrDownWire(t, receiver, raw)
		return announced == 1 && stale == 0 && withdrawn == 0
	}, "the route on the receiver's connection, through llgr-egress")
	lowEventually(t, func() bool {
		return len(llgrWriterRoutes(t, srv, "advertised", receiver.peer.addrString)) == 1
	}, "the route in the receiver's sent routes before the loss")

	// RFC 9494 Section 4.2: "The helper router MUST attach the LLGR_STALE community to the stale routes being retained."
	require.NoError(t, source.remote.Close())
	lowEventually(t, func() bool {
		_, stale, withdrawn := llgrDownWire(t, receiver, raw)
		require.Zero(t, withdrawn, "a stale route must reach the receiver with no withdrawal before it")
		return stale == 1
	}, "the LLGR_STALE route on the receiver's connection")

	rows := llgrWriterRoutes(t, srv, "received", source.peer.addrString)
	require.Len(t, rows, 1)
	require.Equal(t, uint8(2), rows[0].Attributes.StaleLevel)
	require.Equal(t, PeerStateEstablished, receiver.peer.State())
	require.True(t, gr.Running(), "bgp-gr must outlive the start of the long-lived period")
}

// forkedHandlerWaitsForQueue holds the queue of bgp-rib, puts a neighbor's
// ROUTE-REFRESH in it, and then loses the graceful source. bgp-gr's retain-routes
// waits behind the refresh. bgp-rib answers the refresh inside its handler, and each
// route of the answer passes bgp-gr's llgr-egress. When bgp-gr cannot answer that,
// bgp-rib's handler and bgp-gr's handler wait for each other.
func forkedHandlerWaitsForQueue(t *testing.T) {
	const hop = "198.18.249.1"
	prefix := netip.MustParsePrefix("198.19.245.0/24")
	grOnItsOwnConnection(t)
	export := llgrEgressExport(t)
	admissions := &grPurgeAdmissions{}
	peers, srv := grPurgeRouterWith(t, admissions, func(client *PeerSettings) {
		export(client)
		// Ze takes a ROUTE-REFRESH only when it advertised the capability itself.
		client.Capabilities = append(client.Capabilities, &capability.RouteRefresh{})
	}, grPurgeRouteServer)
	installLiveNextHop(t, netip.MustParseAddr(hop))
	gr := srv.ProcessManager().Get("bgp-gr")
	require.NotNil(t, gr)
	require.False(t, gr.Conn().HasBridge(), "bgp-gr must run on its connection alone, or this test proves nothing")
	source := grPurgeConnect(t, peers[0], 0x0a00f101)
	client := lowLiveConnect(t, peers[1], 0x0a00f102)
	for _, peer := range peers {
		lowEventually(t, func() bool { return !peer.initialUpdateOwed.Load() }, "the peer-up replay fence lowered")
	}
	address := source.peer.Settings().Address.String()
	ownershipLiveSend(t, source, nil, ordinarySelectedAttrs(hop, 100), prefix)
	ordinarySelectedWire(t, client, prefix, hop)
	lowEventually(t, func() bool {
		return len(llgrWriterRoutes(t, srv, "advertised", client.peer.Settings().Address.String())) == 1
	}, "the route recorded by bgp-rib as sent to the client")
	ordinaryBoundaryDrain(t, source)
	ordinaryBoundaryDrain(t, source)
	sent := len(ownershipLiveRead(t, client).announcements[prefix])

	rib := srv.ProcessManager().Get("bgp-rib")
	require.NotNil(t, rib)
	release := grPurgeHoldQueue(t, rib)
	held := admissions.rib.Load()
	client.send(t, message.PackTo(&message.RouteRefresh{AFI: 1, SAFI: 1}, nil))
	lowEventually(t, func() bool { return admissions.rib.Load() == held+1 }, "the ROUTE-REFRESH in bgp-rib's queue")
	lowLiveDepart(t, source)
	lowEventually(t, func() bool { return admissions.rib.Load() > held+1 }, "retain-routes to wait behind the ROUTE-REFRESH")
	require.Len(t, ownershipLiveRead(t, client).announcements[prefix], sent, "control: the refresh was answered although the queue was held")
	release()

	// Both ends of the circle: the refresh was answered through llgr-egress, and the
	// command of bgp-gr ran after it.
	lowEventually(t, func() bool { return len(ownershipLiveRead(t, client).announcements[prefix]) > sent },
		"the answer to the ROUTE-REFRESH, which bgp-gr judges inside its handler")
	lowEventually(t, func() bool {
		return grDownStaleLevels(t, llgrWriterRoutes(t, srv, "received", address))[prefix.String()] == 1
	}, "the lost source's route retained as stale")
	grDownSettle(t, srv, source.peer.reactor)
	ordinaryBoundaryCapture(t, client)
	require.Zero(t, ownershipLiveRead(t, client).withdrawals[prefix], "the client lost a route Graceful Restart must retain")
	require.Equal(t, PeerStateEstablished, client.peer.State())
	require.True(t, gr.Running(), "bgp-gr must finish the end of the session within its delivery timeout")
}
