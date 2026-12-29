// Design: docs/guide/graceful-restart.md -- bgp-gr in a child process, at the start of the long-lived period.
// Related: llgr_down_writer_test.go -- llgrDownLiveRouterWith and llgrDownWire, the same loss with bgp-gr in the daemon.
// RFC 9494 Section 4.2 -- see standards/rfc/short/rfc9494.md.
package reactor

import (
	"net"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// grOnItsOwnConnection runs the real bgp-gr on a connection with no
// DirectBridge, so that each event, command and filter question crosses the
// connection as it does for a plugin in its own process. The caller MUST call
// it before the plugin server starts: the cleanup then runs after that server
// stopped, which WrapRunnerForTest requires.
func grOnItsOwnConnection(t *testing.T) {
	t.Helper()
	restore, err := registry.WrapRunnerForTest("bgp-gr", func(conn net.Conn) net.Conn {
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

// TestForkedLongLivedStartAnswersItsOwnFilter loses the session of a peer whose
// Restart Time is 0, so the long-lived period starts inside bgp-gr's handler of
// the loss. That handler sends "clear bgp rib out-excluding-owner" and waits
// for it, while Ze asks bgp-gr's own llgr-egress about each route the command
// sends. The neighbor must get the route marked LLGR_STALE, and no withdrawal.
//
// This is case (b) of AC-32 of the graceful restart defects. Case (c), where
// the handler waits for the queue of bgp-rib, comes with the ordered commands
// of D25.
//
// VALIDATES: bgp-gr in its own process answers llgr-egress while its handler of a lost session waits.
// PREVENTS: the start of the long-lived period refusing every route it resends for rpc.FilterUpdateTimeout.
func TestForkedLongLivedStartAnswersItsOwnFilter(t *testing.T) {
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
