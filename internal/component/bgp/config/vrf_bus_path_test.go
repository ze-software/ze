// Design: docs/architecture/api/architecture.md -- a VRF peer's bus path in the graph a doctor check compiles
// Related: bus_requirements.go -- buildBGPDeliveryPeersFromTree, populationInstance
// Related: implied_filters.go -- impliedTargetPathForPeer, impliedTargetPathForGroup

package bgpconfig

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/reactor"
	"github.com/ze-software/ze/internal/component/config"
)

// VALIDATES: the graph compiled for a VRF's BGP block names its peers as the
// reactor publishes them, so a grant to a VRF peer's path is one the
// route-server check accepts, and an implied filter names the same path.
// PREVENTS: `ze doctor` warning that a VRF peer lacks a grant the bus holds.
func TestVRFPeerBusPathInCompiledConfig(t *testing.T) {
	registerTestRelay(t)
	tree := parsedTree(t, `bus {
  endpoint relay-owner {
   internal relay-owner;
   send { message bgp:update { to [ /network/instance/red/bgp/peer/client ]; } }
  }
 }
 network { instance red {
  table 1001;
  bgp {
   router-id 192.0.2.254; session { asn { local 65000; } }
   peer client {
    connection { remote { ip 192.0.2.1; } local { ip 192.0.2.254; } }
    session { asn { remote 65001; } }
    behavior { rs-fast-path true; }
    filter { import { final accept; } export { final accept; } }
   }
  }
 } }`)
	blocks := config.BGPBlocks(tree)
	require.Len(t, blocks, 1)
	require.Equal(t, "red", blocks[0].Instance)
	scoped := scopedTreeForBlock(tree, blocks[0])
	peers, groups, resolved, err := buildPeerPopulationsCollectedInInstance(scoped, blocks[0].Instance, nil)
	require.NoError(t, err)
	require.Len(t, peers, 1)
	busCtx, err := compileBGPBusContext(scoped, peers, groups, resolved, nil)
	require.NoError(t, err)

	const path = "/network/instance/red/bgp/peer/client"
	require.Equal(t, path, busCtx.graph.ParticipantPathForAddrInInstance("red", "192.0.2.1"))
	require.True(t, busCtx.graph.MaySendInInstance("red", "192.0.2.1", "relay-owner", "update"))
	require.Empty(t, doctorCheckBGPRouteServerAttach(diagnosticContext(tree)))

	require.Equal(t, path, impliedTargetPathForPeer(peers[0]))
	group := &reactor.DynamicGroupConfig{GroupName: "ix", Settings: &reactor.PeerSettings{NetworkInstance: "red"}}
	require.Equal(t, "/network/instance/red/bgp/group/ix", impliedTargetPathForGroup(group))
	group.Settings.NetworkInstance = ""
	require.Equal(t, "/bgp/group/ix", impliedTargetPathForGroup(group))
}
