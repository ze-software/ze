// Design: docs/architecture/api/architecture.md -- a session's dissemination destination is its published node.
// Related: dissemination_snapshot.go -- Peer.disseminationDestination.
// Related: delivery_graph.go -- Reactor.publishedDeliveryPeerLocked.
package reactor

import (
	"testing"

	"github.com/stretchr/testify/require"

	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

// TestEstablishedDestinationIsItsPublishedNode proves that the destination a
// session reaching Established resolves is a node the plugin server holds in
// the graph the reactor published. The server answers such a destination from
// the role graph it compiled once over the published set (its own tests count
// that compile), and compiles an isolated graph for any destination that
// differs.
//
// VALIDATES: for every published static peer, Peer.disseminationDestination
// over its settings snapshot is exactly one node of the server's published
// graph (DeliveryGraph.HoldsNode), as the server stores it: after
// dedupSecondaryPaths and its clone, bus blocks and session facts included.
// PREVENTS: a destination that differs from its published node in one field,
// which sends every session reaching Established back to a compile of its own.
func TestEstablishedDestinationIsItsPublishedNode(t *testing.T) {
	srv := &pluginserver.Server{}
	setupDeliveryGraphTestServer(t, srv, "looking-glass", "route-injector")
	r := newTestReactor(t)
	r.api = srv
	addPeersFromTree(t, r, deliveryTree(lookingGlass))

	r.mu.Lock()
	r.publishDeliveryGraphLocked()
	r.mu.Unlock()
	peers := r.PeersInInstance("")

	require.Len(t, peers, 2)
	published := srv.DeliveryGraph()
	for _, peer := range peers {
		destination := peer.disseminationDestination(peer.settingsSnapshot())
		require.True(t, published.HoldsNode(&destination), "peer %s is its published node", peer.addrString)
	}
}
