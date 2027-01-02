// Design: docs/architecture/bgp/structural-forwarding.md -- one received route, several destinations
// Related: rfc7311_aigp_readvertise_test.go -- newAIGPReplayFixture, the reactor and sockets this file extends
// Related: rfc4659_vpnv6_relay_test.go, rfc4456_non_client_rails_test.go -- the callers

package reactor

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
)

// fanOutPeer is what a fan-out test says about one peer. The local AS is 65000,
// so a peerAS of 65000 makes the session internal.
type fanOutPeer struct {
	peerAS   uint32
	rrClient bool
	families []family.Family
}

// fanOutFixture is one source and two destinations whose Established sessions
// write into recording sockets. The source is f.source, the first destination is
// f.destination, and second is the other one.
type fanOutFixture struct {
	*aigpReplayFixture
	second     *Peer
	secondConn *recordingConn
}

// newFanOutFixture gives every peer an accepting import and export policy that
// leaves the next hop alone, the send grants of both forwarding rails, and the
// families it negotiated. Nothing is received before the facts of all three
// peers are published, because the source receipt captures them.
func newFanOutFixture(t *testing.T, source, first, second fanOutPeer) *fanOutFixture {
	t.Helper()
	f := &fanOutFixture{aigpReplayFixture: newAIGPReplayFixture(t, nil)}
	f.second, f.secondConn = newAnnouncePeer(t, "198.18.232.3")
	f.r.peers[f.second.Settings().PeerKey()] = f.second
	f.r.fwdPool.registerOutgoingPool(fwdKey{peerAddr: f.second.Settings().PeerKey()}, 4096)
	f.second.sendCtx.Store(f.source.sendCtx.Load())
	f.second.sendCtxID, f.second.recvCtxID = f.ctxID, f.ctxID
	f.second.session.sendCtxID = f.ctxID
	f.second.SetReactor(f.r)

	peers := []*Peer{f.source, f.destination, f.second}
	for index, role := range []fanOutPeer{source, first, second} {
		settings := peers[index].settings
		settings.PeerAS = role.peerAS
		settings.GlobalLocalAS = settings.LocalAS
		settings.LocalAddress = netip.MustParseAddr("10.0.0.254")
		settings.RouteReflectorClient = role.rrClient
		settings.Bus = testBusBlockForGrants(
			testPeerEndpointGrant{Name: "aigp-forwarder", SendAll: true},
			testPeerEndpointGrant{Name: rsFixtureRelay, Send: []string{"update"}},
		)
		settings.ImportPolicy = mustPolicy(t, nil, routepolicy.FinalAccept)
		settings.ExportPolicy = setExportNextHopUnchanged(mustPolicy(t, nil, routepolicy.FinalAccept))
		negotiateForwardTestFamilies(peers[index], role.families...)
	}
	publishTestBusGraph(t, f.r)
	for _, peer := range peers {
		peer.refreshForwardFacts()
	}
	return f
}

// forwardFast receives body and forwards it on the route server's fast path
// (reactorForwardRS). When it returns, every byte this rail wrote is in the
// recording sockets: the direct writes are flushed here and the barrier waits for
// each forward worker. The fast path answers no error, so this returns nil: the
// result lets one caller drive both rails.
func (f *fanOutFixture) forwardFast(t *testing.T, body []byte) error {
	t.Helper()
	id := f.receive(t, body)
	update, found := f.r.recentUpdates.Get(id)
	require.True(t, found, "the received route is in the forward cache")
	skipped, dispatched := reactorForwardRS(f.r, update, id, f.source.Settings().Address, f.source)
	require.Empty(t, skipped, "the fast path hands no destination to the cached rail")
	require.Positive(t, dispatched, "the fast path decided this route")
	f.source.session.flushFwdDirty()
	forwardSocketBarrier(t, f.r)
	return nil
}

// forwardCached receives body and forwards it on the cached rail (ForwardUpdate),
// the one a plugin such as bgp-rr or bgp-rs asks for, toward both destinations.
// The call queues every item before it returns, and the barrier waits for each
// forward worker, so the recording sockets are final when this returns. The error
// is the caller's to judge, after it has read the sockets: a rail that suppressed
// every destination answers one.
func (f *fanOutFixture) forwardCached(t *testing.T, body []byte) error {
	t.Helper()
	id := f.receive(t, body)
	both := selector.Addrs([]netip.Addr{f.destination.Settings().Address, f.second.Settings().Address})
	api := &reactorAPIAdapter{r: f.r}
	err := api.ForwardUpdate(both, id, "aigp-forwarder", plugin.SenderOf("aigp-forwarder"))
	forwardSocketBarrier(t, f.r)
	return err
}
