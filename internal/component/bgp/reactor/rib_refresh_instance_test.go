// Design: docs/architecture/update-building.md -- clear bgp rib out for a peer that bgp-rib does not feed, in one network instance.
// Related: reactor_rib_refresh.go -- ResendRIBFromDisabledPeersInInstance

package reactor

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
)

// TestClearRIBOutStaysInItsNetworkInstance resends to two peers with `rib from
// disable` that have one address, one in the default instance and one in red.
//
// VALIDATES: a clear of one instance resends to the peer of that instance alone,
// whether the selector is the address, the name, the AS or `*`. A name of the other
// instance selects nobody.
// PREVENTS: `clear network instance red bgp rib out 192.0.2.10`, which resent to the
// peer of the default instance and left the one of red out.
// MUTATION: in ResendRIBFromDisabledPeersInInstance (reactor_rib_refresh.go), give
// getMatchingPeersSelInInstance "" in place of instance.
func TestClearRIBOutStaysInItsNetworkInstance(t *testing.T) {
	const address = "192.0.2.10"
	acceptAll, err := filterapi.NewPolicy(nil, policy.FinalAccept)
	require.NoError(t, err)

	r := New(&Config{LocalAS: 65000})
	require.NoError(t, r.ConfigureInstance("red", 1002, "", nil, &Config{LocalAS: 65000, RouterID: 0x01020304}))

	type side struct {
		instance, name string
		peer           *Peer
		conn           *recordingConn
	}
	sides := []*side{{name: "edge-main"}, {instance: "red", name: "edge-red"}}
	graphPeers := make([]busgraph.DeliveryPeer, 0, len(sides))
	participants := make(map[string]plugin.BusParticipantOverride, len(sides))
	for _, s := range sides {
		s.peer, s.conn = setupRIBFromDisableRefreshPeer(t, address, true, acceptAll)
		s.peer.settings.Name = s.name
		s.peer.settings.NetworkInstance = s.instance
		s.peer.settings.StaticRoutes = []StaticRoute{{
			Prefix:  netip.MustParsePrefix("198.51.100.0/24"),
			NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("192.0.2.1")),
		}}
		s.peer.reactor = r
		r.mu.Lock()
		r.peerMapLocked(s.instance)[s.peer.settings.PeerKey()] = s.peer
		r.mu.Unlock()

		path := "/bgp/peer/" + s.name
		if s.instance != "" {
			path = "/network/instance/" + s.instance + path
		}
		graphPeers = append(graphPeers, busgraph.DeliveryPeer{Addr: address, NetworkInstance: s.instance, Path: path})
		participants[path] = plugin.BusParticipantOverride{
			Path:  path,
			Block: plugin.BusBlock{RIB: plugin.BusRIBConfig{From: plugin.BusRIBDisable}},
		}
	}
	graph, err := busgraph.BuildDeliveryGraph("bgp", graphPeers, plugin.BusConfig{Participants: participants}, nil)
	require.NoError(t, err)
	r.SetDeliveryGraph(graph)
	api := &reactorAPIAdapter{r: r}

	for i, asked := range sides {
		other := sides[1-i]
		for _, sel := range []string{address, asked.name, selector.ASN(asked.peer.PeerAS()).String(), "*"} {
			t.Run(asked.name+" by "+sel, func(t *testing.T) {
				askedBefore, otherBefore := len(asked.conn.written()), len(other.conn.written())
				resent, refused, peers, err := api.ResendRIBFromDisabledPeers(t.Context(), asked.instance, sel)
				require.NoError(t, err)
				require.Equal(t, []int{1, 0, 1}, []int{resent, refused, peers})
				require.Equal(t, []string{"borr", "route", "eorr"}, refreshWireLabels(t, asked.conn.written()[askedBefore:]))
				require.Len(t, other.conn.written(), otherBefore, "the peer of the other instance gets nothing")
			})
		}
		t.Run(asked.name+" does not know "+other.name, func(t *testing.T) {
			resent, refused, peers, err := api.ResendRIBFromDisabledPeersFamily(t.Context(), asked.instance, other.name, family.IPv4Unicast)
			require.NoError(t, err)
			require.Equal(t, []int{0, 0, 0}, []int{resent, refused, peers})
		})
	}
}
