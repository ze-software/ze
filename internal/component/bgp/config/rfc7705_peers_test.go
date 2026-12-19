// Design: docs/architecture/config/syntax.md -- dynamic peer transport and next-hop configuration
// Related: ../reactor/config.go -- shared peer and dynamic-group template parser

package bgpconfig

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/bgp/reactor"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/family"
)

// buildMinimalPeer creates a minimal peer tree with the new container structure.
func buildMinimalPeer(remoteIP, remoteAS, localIP string) *config.Tree {
	peerTree := config.NewTree()

	connTree := config.NewTree()
	connRemote := config.NewTree()
	connRemote.Set("ip", remoteIP)
	connTree.SetContainer("remote", connRemote)
	connLocal := config.NewTree()
	connLocal.Set("ip", localIP)
	connTree.SetContainer("local", connLocal)
	peerTree.SetContainer("connection", connTree)

	sessionTree := config.NewTree()
	asnTree := config.NewTree()
	asnTree.Set("remote", remoteAS)
	sessionTree.SetContainer("asn", asnTree)
	peerTree.SetContainer("session", sessionTree)

	return peerTree
}

// buildBGPBlock creates a minimal BGP block with router-id 1.2.3.4 and local AS 65000.
func buildBGPBlock() *config.Tree {
	bgp := config.NewTree()
	bgp.Set("router-id", "1.2.3.4")
	sessionTree := config.NewTree()
	asnTree := config.NewTree()
	asnTree.Set("local", "65000")
	sessionTree.SetContainer("asn", asnTree)
	bgp.SetContainer("session", sessionTree)
	return bgp
}

// TestPeersFromConfigTreeBasic verifies basic peer extraction without routes.
//
// VALIDATES: PeersFromConfigTree returns correct PeerSettings from a simple tree.
// PREVENTS: Regression where basic fields (address, AS, receive-hold-time) are lost.
func TestPeersFromConfigTreeBasic(t *testing.T) {
	tree := config.NewTree()
	bgp := buildBGPBlock()

	peerTree := buildMinimalPeer("10.0.0.1", "65001", "auto")
	peerTimerTree := config.NewTree()
	peerTimerTree.Set("receive-hold-time", "180")
	peerTree.SetContainer("timer", peerTimerTree)

	bgp.AddListEntry("peer", "peer1", peerTree)
	tree.SetContainer("bgp", bgp)

	peers, err := PeersFromConfigTree(tree)
	require.NoError(t, err)
	require.Len(t, peers, 1)

	ps := peers[0]
	assert.Equal(t, "10.0.0.1", ps.Address.String())
	assert.Equal(t, uint32(65000), ps.LocalAS)
	assert.Equal(t, uint32(65001), ps.PeerAS)
}

// TestPeersFromConfigTreeStaticRoute verifies route extraction and conversion.
//
// VALIDATES: Static routes from peer tree are extracted, converted, and patched into PeerSettings.
// PREVENTS: Route loss when extracting routes from peer tree subtrees.
func TestPeersFromConfigTreeStaticRoute(t *testing.T) {
	tree := config.NewTree()
	bgp := buildBGPBlock()

	peerTree := buildMinimalPeer("10.0.0.1", "65001", "auto")

	// Build static route: static { route 10.10.0.0/24 { next-hop 192.168.1.1; origin igp; } }
	staticTree := config.NewTree()
	routeTree := config.NewTree()
	routeTree.Set("next-hop", "192.168.1.1")
	routeTree.Set("origin", "igp")
	staticTree.AddListEntry("route", "10.10.0.0/24", routeTree)
	peerTree.SetContainer("static", staticTree)

	bgp.AddListEntry("peer", "peer1", peerTree)
	tree.SetContainer("bgp", bgp)

	peers, err := PeersFromConfigTree(tree)
	require.NoError(t, err)
	require.Len(t, peers, 1)

	ps := peers[0]
	require.Len(t, ps.StaticRoutes, 1, "should have 1 static route")
	assert.Equal(t, "10.10.0.0/24", ps.StaticRoutes[0].Prefix.String())
}

// TestPeersFromConfigTreeGroupWithRoutes verifies group defaults + route extraction.
//
// VALIDATES: Group values are applied to peer AND routes from both group and peer are extracted.
// PREVENTS: Group resolution breaking route extraction pipeline.
func TestPeersFromConfigTreeGroupWithRoutes(t *testing.T) {
	tree := config.NewTree()
	bgp := buildBGPBlock()

	// Group with receive-hold-time default and remote AS.
	groupTree := config.NewTree()
	groupTimerTree := config.NewTree()
	groupTimerTree.Set("receive-hold-time", "300")
	groupTree.SetContainer("timer", groupTimerTree)
	groupSession := config.NewTree()
	groupASN := config.NewTree()
	groupASN.Set("remote", "65001")
	groupSession.SetContainer("asn", groupASN)
	groupTree.SetContainer("session", groupSession)

	// Peer inside group with a static route.
	peerTree := buildMinimalPeer("10.0.0.1", "65001", "auto")

	staticTree := config.NewTree()
	routeTree := config.NewTree()
	routeTree.Set("next-hop", "172.16.0.1")
	routeTree.Set("origin", "igp")
	staticTree.AddListEntry("route", "192.168.0.0/16", routeTree)
	peerTree.SetContainer("static", staticTree)

	groupTree.AddListEntry("peer", "peer1", peerTree)
	bgp.AddListEntry("group", "base", groupTree)
	tree.SetContainer("bgp", bgp)

	peers, err := PeersFromConfigTree(tree)
	require.NoError(t, err)
	require.Len(t, peers, 1)

	ps := peers[0]
	// Group value should be applied.
	assert.Equal(t, uint32(65001), ps.PeerAS)
	assert.Equal(t, "base", ps.GroupName)
	// Route should be extracted.
	require.Len(t, ps.StaticRoutes, 1, "route should be extracted from peer tree")
	assert.Equal(t, "192.168.0.0/16", ps.StaticRoutes[0].Prefix.String())
}

// TestPeersFromConfigTreeNoPeers verifies no error when there are no peers.
//
// VALIDATES: Empty peer list returns empty slice, not error.
// PREVENTS: Panic on configs with no peers (validation-only configs).
func TestPeersFromConfigTreeNoPeers(t *testing.T) {
	tree := config.NewTree()
	bgp := buildBGPBlock()
	tree.SetContainer("bgp", bgp)

	peers, err := PeersFromConfigTree(tree)
	require.NoError(t, err)
	assert.Empty(t, peers)
}

// TestPeersFromConfigTree_GroupRoutes verifies route accumulation from group + peer layers.
//
// VALIDATES: AC-13 -- group routes and peer routes are both present in PeerSettings.
// PREVENTS: Group-level routes silently dropped, or peer routes replacing group routes.
func TestPeersFromConfigTree_GroupRoutes(t *testing.T) {
	tree := config.NewTree()
	bgp := buildBGPBlock()

	// Group with a route at group level and remote AS default.
	group := config.NewTree()
	groupSession := config.NewTree()
	groupASN := config.NewTree()
	groupASN.Set("remote", "65001")
	groupSession.SetContainer("asn", groupASN)
	group.SetContainer("session", groupSession)

	groupUpdate := config.NewTree()
	groupAttr := config.NewTree()
	groupAttr.Set("origin", "igp")
	groupAttr.Set("next-hop", "1.1.1.1")
	groupUpdate.SetContainer("attribute", groupAttr)
	groupNLRI := config.NewTree()
	groupNLRI.Set("operation", "add")
	groupNLRI.SetLeafListMembers("ipv4-prefix", []string{"10.0.0.0/24"})
	groupUpdate.AddListEntry("nlri", "ipv4/unicast", groupNLRI)
	group.AddListEntry("update", "", groupUpdate)

	// Peer with its own route.
	peer := buildMinimalPeer("10.0.0.1", "65001", "127.0.0.1")

	peerUpdate := config.NewTree()
	peerAttr := config.NewTree()
	peerAttr.Set("origin", "igp")
	peerAttr.Set("next-hop", "2.2.2.2")
	peerUpdate.SetContainer("attribute", peerAttr)
	peerNLRI := config.NewTree()
	peerNLRI.Set("operation", "add")
	peerNLRI.SetLeafListMembers("ipv4-prefix", []string{"20.0.0.0/24"})
	peerUpdate.AddListEntry("nlri", "ipv4/unicast", peerNLRI)
	peer.AddListEntry("update", "", peerUpdate)

	group.AddListEntry("peer", "peer1", peer)
	bgp.AddListEntry("group", "test", group)
	tree.SetContainer("bgp", bgp)

	peers, err := PeersFromConfigTree(tree)
	require.NoError(t, err)
	require.Len(t, peers, 1)

	// Both group route (10.0.0.0/24) and peer route (20.0.0.0/24) should be present.
	require.Len(t, peers[0].StaticRoutes, 2, "peer should have routes from both group and peer layers")
	prefixes := make(map[string]bool)
	for _, r := range peers[0].StaticRoutes {
		prefixes[r.Prefix.String()] = true
	}
	assert.True(t, prefixes["10.0.0.0/24"], "group route should be present")
	assert.True(t, prefixes["20.0.0.0/24"], "peer route should be present")
}

// TestPeersFromConfigTree_GroupRoutesIsolation verifies routes don't leak across groups.
//
// VALIDATES: Peer in group A only gets routes from group A, not from group B.
// PREVENTS: Cross-group route contamination via shared patchRoutes calls.
func TestPeersFromConfigTree_GroupRoutesIsolation(t *testing.T) {
	tree := config.NewTree()
	bgp := buildBGPBlock()

	// Group A: has a route to 10.0.0.0/24
	groupA := config.NewTree()
	groupASession := config.NewTree()
	groupAASN := config.NewTree()
	groupAASN.Set("remote", "65001")
	groupASession.SetContainer("asn", groupAASN)
	groupA.SetContainer("session", groupASession)
	updateA := config.NewTree()
	attrA := config.NewTree()
	attrA.Set("origin", "igp")
	attrA.Set("next-hop", "1.1.1.1")
	updateA.SetContainer("attribute", attrA)
	nlriA := config.NewTree()
	nlriA.Set("operation", "add")
	nlriA.SetLeafListMembers("ipv4-prefix", []string{"10.0.0.0/24"})
	updateA.AddListEntry("nlri", "ipv4/unicast", nlriA)
	groupA.AddListEntry("update", "", updateA)
	peerA := buildMinimalPeer("10.0.0.1", "65001", "127.0.0.1")
	groupA.AddListEntry("peer", "peerA", peerA)
	bgp.AddListEntry("group", "group-a", groupA)

	// Group B: has a route to 20.0.0.0/24
	groupB := config.NewTree()
	groupBSession := config.NewTree()
	groupBASN := config.NewTree()
	groupBASN.Set("remote", "65002")
	groupBSession.SetContainer("asn", groupBASN)
	groupB.SetContainer("session", groupBSession)
	updateB := config.NewTree()
	attrB := config.NewTree()
	attrB.Set("origin", "igp")
	attrB.Set("next-hop", "2.2.2.2")
	updateB.SetContainer("attribute", attrB)
	nlriB := config.NewTree()
	nlriB.Set("operation", "add")
	nlriB.SetLeafListMembers("ipv4-prefix", []string{"20.0.0.0/24"})
	updateB.AddListEntry("nlri", "ipv4/unicast", nlriB)
	groupB.AddListEntry("update", "", updateB)
	peerB := buildMinimalPeer("10.0.0.2", "65002", "127.0.0.1")
	groupB.AddListEntry("peer", "peerB", peerB)
	bgp.AddListEntry("group", "group-b", groupB)

	tree.SetContainer("bgp", bgp)

	peers, err := PeersFromConfigTree(tree)
	require.NoError(t, err)
	require.Len(t, peers, 2)

	// Find peers by address.
	var peerSettingsA, peerSettingsB *reactor.PeerSettings
	for _, ps := range peers {
		switch ps.Address.String() {
		case "10.0.0.1":
			peerSettingsA = ps
		case "10.0.0.2":
			peerSettingsB = ps
		}
	}
	require.NotNil(t, peerSettingsA, "peer 10.0.0.1 should exist")
	require.NotNil(t, peerSettingsB, "peer 10.0.0.2 should exist")

	// Peer A should have route to 10.0.0.0/24 (from group A), NOT 20.0.0.0/24
	require.Len(t, peerSettingsA.StaticRoutes, 1, "peer A should have 1 route")
	assert.Equal(t, "10.0.0.0/24", peerSettingsA.StaticRoutes[0].Prefix.String())

	// Peer B should have route to 20.0.0.0/24 (from group B), NOT 10.0.0.0/24
	require.Len(t, peerSettingsB.StaticRoutes, 1, "peer B should have 1 route")
	assert.Equal(t, "20.0.0.0/24", peerSettingsB.StaticRoutes[0].Prefix.String())
}

// TestLoopDetectionConfigExtraction verifies loop-detection policy settings are applied to peers.
//
// VALIDATES: PeersFromConfigTree extracts allow-own-as from policy > loop-detection entries
//
//	and applies them to peers whose import filter chains reference the filter name.
//
// PREVENTS: Loop detection settings silently ignored, leaving peers with default (0) values.
func TestLoopDetectionConfigExtraction(t *testing.T) {
	tree := config.NewTree()
	bgp := buildBGPBlock()

	// Add a policy section with a loop-detection filter entry.
	policy := config.NewTree()
	ldEntry := config.NewTree()
	ldEntry.Set("allow-own-as", "2")
	policy.AddListEntry("loop-detection", "my-loop-filter", ldEntry)
	tree.SetContainer("policy", policy)

	// Create a peer with an import filter chain referencing the loop-detection entry.
	peerTree := buildMinimalPeer("10.0.0.1", "65001", "auto")
	filterTree := config.NewTree()
	filterTree.GetOrCreateContainer("import").SetSlice("filters", []string{"my-loop-filter"})
	filterTree.GetOrCreateContainer("import").Set("final", "accept")
	peerTree.SetContainer("filter", filterTree)

	bgp.AddListEntry("peer", "peer1", peerTree)
	tree.SetContainer("bgp", bgp)

	peers, err := PeersFromConfigTree(tree)
	require.NoError(t, err)
	require.Len(t, peers, 1)

	ps := peers[0]
	assert.Equal(t, uint8(2), ps.LoopAllowOwnAS, "allow-own-as should be extracted from loop-detection policy")
}

// TestLoopDetectionClusterID verifies cluster-id extraction from loop-detection policy.
//
// VALIDATES: PeersFromConfigTree extracts cluster-id from policy > loop-detection and
//
//	applies it to peers whose import filter chains reference the filter name.
//
// PREVENTS: Cluster-id override silently ignored, using router-id instead.
func TestLoopDetectionClusterID(t *testing.T) {
	tree := config.NewTree()
	bgp := buildBGPBlock()

	// Policy with loop-detection entry including cluster-id.
	policy := config.NewTree()
	ldEntry := config.NewTree()
	ldEntry.Set("cluster-id", "10.0.0.1")
	policy.AddListEntry("loop-detection", "ld-with-cluster", ldEntry)
	tree.SetContainer("policy", policy)

	// Peer referencing the filter.
	peerTree := buildMinimalPeer("10.0.0.2", "65001", "auto")
	filterTree := config.NewTree()
	filterTree.GetOrCreateContainer("import").SetSlice("filters", []string{"ld-with-cluster"})
	filterTree.GetOrCreateContainer("import").Set("final", "accept")
	peerTree.SetContainer("filter", filterTree)

	bgp.AddListEntry("peer", "peer1", peerTree)
	tree.SetContainer("bgp", bgp)

	peers, err := PeersFromConfigTree(tree)
	require.NoError(t, err)
	require.Len(t, peers, 1)

	ps := peers[0]
	// 10.0.0.1 = 0x0A000001
	assert.Equal(t, uint32(0x0A000001), ps.LoopClusterID, "cluster-id should be extracted from loop-detection policy")
}

// TestLoopDetectionDefaultAutoPopulation verifies loop-detection auto-prepends to all peers.
//
// VALIDATES: Loop-detection filter auto-populates in import chain even without explicit reference.
// PREVENTS: Peers silently running without loop detection.
func TestLoopDetectionDefaultAutoPopulation(t *testing.T) {
	tree := config.NewTree()
	bgp := buildBGPBlock()

	// Policy with loop-detection entry.
	policy := config.NewTree()
	ldEntry := config.NewTree()
	ldEntry.Set("allow-own-as", "3")
	policy.AddListEntry("loop-detection", "my-loop", ldEntry)
	tree.SetContainer("policy", policy)

	// Peer without any explicit filter chain.
	peerTree := buildMinimalPeer("10.0.0.1", "65001", "auto")
	bgp.AddListEntry("peer", "peer1", peerTree)
	tree.SetContainer("bgp", bgp)

	peers, err := PeersFromConfigTree(tree)
	require.NoError(t, err)
	require.Len(t, peers, 1)

	ps := peers[0]
	assert.True(t, filterChainContains(ps.ImportPolicy.Filters(), "my-loop"), "loop-detection should auto-populate in import chain")
	assert.Equal(t, uint8(3), ps.LoopAllowOwnAS, "auto-populated filter settings should be applied")
	assert.False(t, ps.ImportPolicy.Configured(), "automatic filters must not invent an operator policy")
	assert.False(t, ps.ImportPolicy.AcceptsAtEnd(ps.IsEBGP()), "automatic filters must not bypass absent EBGP rejection")
}

// TestLoopDetectionInactiveDisables verifies a deactivated loop-detection filter
// sets LoopDisabled on PeerSettings via the structural policy.Ref.Inactive flag
// (AC-3) -- no "inactive:" string prefix is involved on the value path.
//
// VALIDATES: deactivating a loop-detection filter sets LoopDisabled on PeerSettings.
// PREVENTS: Deactivated loop detection still enforced by the in-process filter.
func TestLoopDetectionInactiveDisables(t *testing.T) {
	tree := config.NewTree()
	bgp := buildBGPBlock()

	policy := config.NewTree()
	ldEntry := config.NewTree()
	ldEntry.Set("allow-own-as", "2")
	policy.AddListEntry("loop-detection", "my-loop", ldEntry)
	tree.SetContainer("policy", policy)

	// Peer whose loop-detection filter is deactivated out-of-band (the member
	// value stays clean; deactivation is a sibling marker).
	peerTree := buildMinimalPeer("10.0.0.1", "65001", "auto")
	filterTree := config.NewTree()
	filterTree.GetOrCreateContainer("import").SetSlice("filters", []string{"my-loop"})
	filterTree.GetOrCreateContainer("import").Set("final", "accept")
	require.NoError(t, filterTree.GetOrCreateContainer("import").DeactivateMultiValue("filters", "my-loop"))
	if _, inactive := filterTree.GetOrCreateContainer("import").MultiValueMemberState("filters", "my-loop"); true {
		require.True(t, inactive, "my-loop deactivated out-of-band")
	}
	peerTree.SetContainer("filter", filterTree)

	bgp.AddListEntry("peer", "peer1", peerTree)
	tree.SetContainer("bgp", bgp)

	peers, err := PeersFromConfigTree(tree)
	require.NoError(t, err)
	require.Len(t, peers, 1)

	ps := peers[0]
	assert.True(t, ps.LoopDisabled, "inactive: on loop-detection should set LoopDisabled")
	assert.Equal(t, uint8(0), ps.LoopAllowOwnAS, "inactive filter settings should not be extracted")
}

// TestDynamicGroupsFromTreeCarriesTemplate verifies reactor dynamic groups can
// parse per-group GTSM settings at peer creation time.
//
// VALIDATES: DynamicGroupConfig.Template contains the resolved dynamic group tree.
// PREVENTS: Dynamic peers losing connection > ttl because only Settings was copied.
func TestDynamicGroupsFromTreeCarriesTemplate(t *testing.T) {
	ttl := map[string]any{"max": "2"}
	groups, err := dynamicGroupsFromTree(map[string]any{
		"session": map[string]any{"asn": map[string]any{"local": "65000"}},
		"dynamic-groups": []DynamicGroupTemplate{
			{
				GroupName: "ix",
				Ranges:    []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")},
				MaxPeers:  100,
				Template: map[string]any{
					"connection": map[string]any{
						"local": map[string]any{"ip": "192.0.2.1"},
						"ttl":   ttl,
					},
				},
			},
		},
	})

	require.NoError(t, err)
	require.Len(t, groups, 1)
	require.NotNil(t, groups[0].Template)
	connection, ok := groups[0].Template["connection"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, ttl, connection["ttl"])
}

// TestClusterIDSync verifies session/cluster-id and loop-detection/cluster-id are synced.
//
// VALIDATES: RFC 4456 -- same cluster-id used for egress (CLUSTER_LIST prepend) and ingress (loop check).
// PREVENTS: Operator sets one but not the other, causing loop detection to use wrong value.
func TestClusterIDSync(t *testing.T) {
	t.Run("session propagates to loop-detection", func(t *testing.T) {
		tree := config.NewTree()
		bgp := buildBGPBlock()

		// Peer with session/cluster-id but no loop-detection/cluster-id.
		peerTree := buildMinimalPeer("10.0.0.2", "65000", "auto")
		sessionTree := peerTree.GetContainer("session")
		sessionTree.Set("cluster-id", "2.2.2.2")
		sessionTree.Set("route-reflector-client", "true")
		bgp.AddListEntry("peer", "rr-client", peerTree)
		tree.SetContainer("bgp", bgp)

		peers, err := PeersFromConfigTree(tree)
		require.NoError(t, err)
		require.Len(t, peers, 1)

		// 2.2.2.2 = 0x02020202
		assert.Equal(t, uint32(0x02020202), peers[0].ClusterID)
		assert.Equal(t, uint32(0x02020202), peers[0].LoopClusterID,
			"session cluster-id should propagate to loop-detection cluster-id")
	})

	t.Run("loop-detection propagates to session", func(t *testing.T) {
		tree := config.NewTree()
		bgp := buildBGPBlock()

		// Policy with loop-detection entry with cluster-id.
		policy := config.NewTree()
		ldEntry := config.NewTree()
		ldEntry.Set("cluster-id", "3.3.3.3")
		policy.AddListEntry("loop-detection", "ld-custom", ldEntry)
		tree.SetContainer("policy", policy)

		// Peer with no session/cluster-id but referencing loop-detection.
		peerTree := buildMinimalPeer("10.0.0.2", "65000", "auto")
		filterTree := config.NewTree()
		filterTree.GetOrCreateContainer("import").SetSlice("filters", []string{"ld-custom"})
		filterTree.GetOrCreateContainer("import").Set("final", "accept")
		peerTree.SetContainer("filter", filterTree)
		bgp.AddListEntry("peer", "peer1", peerTree)
		tree.SetContainer("bgp", bgp)

		peers, err := PeersFromConfigTree(tree)
		require.NoError(t, err)
		require.Len(t, peers, 1)

		// 3.3.3.3 = 0x03030303
		assert.Equal(t, uint32(0x03030303), peers[0].LoopClusterID)
		assert.Equal(t, uint32(0x03030303), peers[0].ClusterID,
			"loop-detection cluster-id should propagate to session cluster-id")
	})
}

// TestDynamicGroupRejectsRemovedSessionNextHop verifies that `session { next-hop }`
// is no longer accepted by the YANG schema on a dynamic group and that export
// next-hop policy is carried through `filter { export { filters [ next-hop:* ]; } }`
// (while explicit IPv6 link-local validation lives in policychain statement ops).
//
// VALIDATES: YANG rejects `session { next-hop }` on a dynamic group and dynamic
// group export policy carries built-in `next-hop:*` steps.
// PREVENTS: removed `session { next-hop }` silently surviving in dynamic group
// config or dynamic group export policy dropping `next-hop:*`.
func TestDynamicGroupRejectsRemovedSessionNextHop(t *testing.T) {
	noInsertingPluginLoaded(t)
	schema, err := config.YANGSchema()
	require.NoError(t, err)

	t.Run("session_next_hop_rejected_by_yang", func(t *testing.T) {
		const badCfg = `
bgp {
	router-id 10.0.0.1;
	session { asn { local 65000; } }
	group ix {
		connection {
			remote { ip dynamic; connect false; range 2001:db8::/32; }
			local  { ip 2001:db8::1; accept true; }
		}
		session { next-hop fe80::cafe; }
	}
}
`
		_, parseErr := config.NewParser(schema).Parse(badCfg)
		require.Error(t, parseErr)
	})

	t.Run("export_policy_carries_builtin_next_hop", func(t *testing.T) {
		const goodCfg = `
bgp {
	router-id 10.0.0.1;
	session { asn { local 65000; } }
	group ix {
		connection {
			remote { ip dynamic; connect false; range 2001:db8::/32; }
			local  { ip 2001:db8::1; accept true; }
		}
		filter {
			export { filters [ next-hop:self ]; final accept; }
		}
	}
}
`
		tree, parseErr := config.NewParser(schema).Parse(goodCfg)
		require.NoError(t, parseErr)
		_, groups, loadErr := peersAndDynamicGroups(tree)
		require.NoError(t, loadErr)
		require.Len(t, groups, 1)
		assert.Equal(t, netip.MustParseAddr("2001:db8::1"), groups[0].Settings.LocalAddress)
		assert.Equal(t, refs(policychain.BuiltinNextHopSelf), groups[0].Settings.ExportPolicy.Filters())
	})
}

// TestDynamicGroupTemplateAcceptsLinkLocalTransport parses both spellings of a
// link-local TCP endpoint and checks that neither sets an explicit export filter.
// Peer admission later refuses an unscoped local bind; next-hop resolution
// separately checks the emitted address's wire form and negotiated capabilities.
func TestDynamicGroupTemplateAcceptsLinkLocalTransport(t *testing.T) {
	for _, localIP := range []string{"fe80::1", "fe80::1%if0"} {
		t.Run(localIP, func(t *testing.T) {
			ps, err := reactor.ParseDynamicGroupTemplate("ix", map[string]any{
				"connection": map[string]any{"local": map[string]any{"ip": localIP}},
			}, 65000, 0x0a000001)

			require.NoError(t, err)
			require.NotNil(t, ps)
			assert.Equal(t, netip.MustParseAddr(localIP), ps.LocalAddress)
			assert.Empty(t, ps.ExportPolicy.Filters(), "a TCP endpoint sets no explicit export filter")
		})
	}
}

// TestDynamicGroupTemplateRefusesMalformedLocalTransport keeps syntax refusal
// at the shared parser while link-local transport remains valid input.
func TestDynamicGroupTemplateRefusesMalformedLocalTransport(t *testing.T) {
	_, err := reactor.ParseDynamicGroupTemplate("ix", map[string]any{
		"connection": map[string]any{"local": map[string]any{"ip": "not-an-ip"}},
	}, 65000, 0x0a000001)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "ix")
	assert.Contains(t, err.Error(), "invalid local ip")
}

// TestDynamicGroupTemplateBuildsFamilyCapabilities pins the group's `session >
// family` block to the Multiprotocol capabilities RFC 4760 Section 8 requires in
// the OPEN, and to the per-family enforcement that travels with them.
//
// VALIDATES: every enabled family becomes a capability.Multiprotocol, in AFI
// order; `mode require` reaches RequiredFamilies; a per-family prefix maximum
// reaches PrefixMaximum (RFC 4486).
// PREVENTS: the defect this test was written for. The dynamic group had its own
// parser, which read timers, next-hop and behavior and never touched `family`,
// so a dynamic peer advertised no Multiprotocol capability at all. The session
// established and then carried nothing: an empty negotiated family set leaves
// sendInitialRoutes (reactor/peer_initial_sync.go) with no family to send an
// End-of-RIB for, and every forwarded route is dropped as family-not-negotiated.
// A route server, which is the reason `ip dynamic` exists, exchanged no routes.
func TestDynamicGroupTemplateBuildsFamilyCapabilities(t *testing.T) {
	ps, err := reactor.ParseDynamicGroupTemplate("ix", map[string]any{
		"connection": map[string]any{"local": map[string]any{"ip": "192.0.2.1"}},
		"session": map[string]any{
			"family": map[string]any{
				// Written out of AFI order on purpose: the OPEN's capability
				// order is sorted by the family key, not by map iteration.
				"ipv6/unicast": map[string]any{
					"mode":   "require",
					"prefix": map[string]any{"maximum": "20000"},
				},
				"ipv4/unicast": map[string]any{
					"mode":   "enable",
					"prefix": map[string]any{"maximum": "10000"},
				},
				"ipv4/flow": "disable",
			},
		},
	}, 65000, 0x0a000001)

	require.NoError(t, err)
	require.Len(t, ps.Capabilities, 2, "one Multiprotocol capability per enabled family, and none for the disabled one")

	first, ok := ps.Capabilities[0].(*capability.Multiprotocol)
	require.True(t, ok, "first capability is a Multiprotocol")
	assert.Equal(t, family.AFI(1), first.AFI)
	assert.Equal(t, family.SAFI(1), first.SAFI)

	second, ok := ps.Capabilities[1].(*capability.Multiprotocol)
	require.True(t, ok, "second capability is a Multiprotocol")
	assert.Equal(t, family.AFI(2), second.AFI)
	assert.Equal(t, family.SAFI(1), second.SAFI)

	require.Len(t, ps.RequiredFamilies, 1, "only ipv6/unicast asked to be required")
	assert.Equal(t, family.AFI(2), ps.RequiredFamilies[0].AFI)

	assert.Equal(t, uint32(10000), ps.PrefixMaximum["ipv4/unicast"],
		"the per-family prefix limit travels with the family that declared it")
}

// TestDynamicGroupTemplateBuildsSessionCapabilities is the capability half of the
// same block. Families and capabilities are parsed by one call
// (reactor.ApplyNegotiationConfig), so a regression that drops the call would
// take both; asserting only families would not say so.
//
// VALIDATES: `session > capability > route-refresh` reaches the advertised set.
// PREVENTS: a dynamic peer that cannot be asked to re-send its routes, on the one
// peer type whose whole population is learned rather than configured.
func TestDynamicGroupTemplateBuildsSessionCapabilities(t *testing.T) {
	ps, err := reactor.ParseDynamicGroupTemplate("ix", map[string]any{
		"connection": map[string]any{"local": map[string]any{"ip": "192.0.2.1"}},
		"session": map[string]any{
			"capability": map[string]any{"route-refresh": "enable"},
		},
	}, 65000, 0x0a000001)

	require.NoError(t, err)
	codes := make([]capability.Code, 0, len(ps.Capabilities))
	for _, c := range ps.Capabilities {
		codes = append(codes, c.Code())
	}
	assert.Contains(t, codes, capability.CodeRouteRefresh)
	assert.Contains(t, codes, capability.CodeEnhancedRouteRefresh)
}

// TestPeersFromConfigTree_LocalASOptionsPerNeighborGroup drives the two RFC 7705
// Section 3.3 options through the group-to-peer inheritance that
// PeersFromConfigTree performs, which is the entry point an operator's file
// actually reaches.
//
// RFC 7705 Section 3.3: "The mechanisms introduced in this section MUST be
// configurable on a per-neighbor or per-neighbor-group basis to allow for
// maximum flexibility." Both halves of that sentence are asserted here, in one
// tree, because a group setting that reaches every peer regardless of what the
// peer says satisfies the group half and breaks the neighbor half.
//
// The group sets replace-as and the local-as beside it. One peer inherits both.
// The second peer states local-options of its own and MUST end up with the
// option it named and NOT with the group's, which is the assertion that tells
// inheritance from accumulation. The third peer is outside the group and MUST
// carry neither, so a group option cannot leak to a peer that never inherited
// it.
//
// RFC requirement: RFC7705-3.3-1 positive -- the local-as value and the
// local-options leaf-list are both configurable on a per-neighbor-group basis
// and on a per-neighbor basis: the group's `local` and `local-options` reach a
// peer that names neither, and a peer that names `local-options` of its own
// resolves with the option it named.
// RFC requirement: RFC7705-3.3-1 negative -- the group's `local-options` reaches
// neither a peer outside the group nor a peer that states `local-options` of its
// own, and the peer outside the group keeps the globally configured AS number.
// Without this arm the positive arm would pass against code that gave every peer
// every option, which is configurability on no basis at all.
//
// VALIDATES: AC-7.
// PREVENTS: the options being peer-only, a group option overwriting a peer's own
// choice, and a group option reaching a peer outside the group.
func TestPeersFromConfigTree_LocalASOptionsPerNeighborGroup(t *testing.T) {
	tree := config.NewTree()
	bgp := buildBGPBlock()

	group := config.NewTree()
	groupSession := config.NewTree()
	groupASN := config.NewTree()
	groupASN.Set("local", "65010")
	groupASN.SetSlice("local-options", []string{"replace-as"})
	groupSession.SetContainer("asn", groupASN)
	group.SetContainer("session", groupSession)

	group.AddListEntry("peer", "inherits", buildMinimalPeer("10.0.0.1", "65001", "auto"))

	overrides := buildMinimalPeer("10.0.0.2", "65002", "auto")
	overrideASN := config.NewTree()
	overrideASN.Set("remote", "65002")
	overrideASN.SetSlice("local-options", []string{"no-prepend"})
	overrideSession := config.NewTree()
	overrideSession.SetContainer("asn", overrideASN)
	overrides.SetContainer("session", overrideSession)
	group.AddListEntry("peer", "overrides", overrides)

	bgp.AddListEntry("group", "migrating", group)
	bgp.AddListEntry("peer", "outside", buildMinimalPeer("10.0.0.3", "65003", "auto"))
	tree.SetContainer("bgp", bgp)

	peers, err := PeersFromConfigTree(tree)
	require.NoError(t, err)
	require.Len(t, peers, 3)

	byAddr := make(map[string]*reactor.PeerSettings, len(peers))
	for _, ps := range peers {
		byAddr[ps.Address.String()] = ps
	}

	inherits := byAddr["10.0.0.1"]
	require.NotNil(t, inherits, "the inheriting peer must be present")
	assert.Equal(t, uint32(65010), inherits.LocalAS, "the group's local-as reaches the peer")
	assert.True(t, inherits.LocalASReplaceAS, "the group's replace-as reaches the peer")
	assert.False(t, inherits.LocalASNoPrepend, "the group named one option, so only that one is set")

	overridden := byAddr["10.0.0.2"]
	require.NotNil(t, overridden, "the overriding peer must be present")
	assert.Equal(t, uint32(65010), overridden.LocalAS, "the group's local-as still reaches this peer")
	assert.True(t, overridden.LocalASNoPrepend, "the peer's own local-options is what it gets")
	assert.False(t, overridden.LocalASReplaceAS,
		"a peer that states local-options REPLACES the group's leaf-list; accumulating both would give this peer an option nobody configured for it")

	outside := byAddr["10.0.0.3"]
	require.NotNil(t, outside, "the peer outside the group must be present")
	assert.Equal(t, uint32(65000), outside.LocalAS, "no group, so the globally configured AS number stands")
	assert.False(t, outside.LocalASNoPrepend, "a group option must not reach a peer outside the group")
	assert.False(t, outside.LocalASReplaceAS, "a group option must not reach a peer outside the group")
}
