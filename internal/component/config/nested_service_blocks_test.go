// Design: docs/architecture/config/yang-config-design.md -- service and definition blocks in startup validation
// Related: service_blocks.go -- nested wildcard service blocks and ancestor subsumption
// Related: tree.go -- Tree.RemovePath on nested keyed list entries

package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang"
)

const (
	testBGPPeerWild      = "bgp/peer[*]"
	testBGPGroupWild     = "bgp/group[*]"
	testBGPGroupPeerWild = "bgp/group[*]/peer[*]"
	testBGPGroupEdge     = "bgp/group[edge]"
	testBGPGroupPeerV6   = "bgp/group[edge]/peer[2001:db8::1]"
	testBGPGroupPeerV6B  = "bgp/group[edge]/peer[2001:db8::2]"
	testBGPGroupCIDR     = "bgp/group[10.0.0.0/8]"
	testBGPGroupCIDRPeer = "bgp/group[10.0.0.0/8]/peer[2001:db8::/48]"
)

// VALIDATES: entryBlockPrefix allows multiple [*] segments for service blocks
// while keeping definition blocks terminal-wildcard only; registerBlock and
// matchWildcardServiceBlock match nested wildcards and return the longest
// concrete path naming every matched key; Tree.RemovePath removes only the
// nested keyed entry (including IPv6 and CIDR keys) without touching siblings
// or the enclosing group; excludedAncestor subsumes a failing nested peer into
// its failing parent group in the same pass.
// PREVENTS: a bad grouped BGP peer dropping its enclosing group or sibling
// peers, a CIDR key slash splitting a path mid-key, or a definition block
// registering nested wildcards.
func TestNestedKeyedServiceBlock(t *testing.T) {
	t.Cleanup(snapshotServiceBlocks())
	serviceBlocks.Lock()
	serviceBlocks.entries = nil
	serviceBlocks.Unlock()

	// 1. entryBlockPrefix: allowNested=true accepts multi-wildcard patterns;
	// allowNested=false restricts definition blocks and entry validators to
	// a single terminal wildcard.
	prefix, err := entryBlockPrefix(testBGPGroupPeerWild, true)
	require.NoError(t, err)
	assert.Equal(t, "bgp/group[*]/peer", prefix)

	prefix, err = entryBlockPrefix("a/b[*]/c/d[*]/e[*]", true)
	require.NoError(t, err)
	assert.Equal(t, "a/b[*]/c/d[*]/e", prefix)

	_, err = entryBlockPrefix(testBGPGroupPeerWild, false)
	require.Error(t, err, "definition blocks must remain terminal-wildcard only")

	for _, bad := range []string{
		"",
		"[*]",
		"bgp/group[*]/name",
		"bgp/group[*]/[*]",
		"bgp/group[edge]/peer[*]",
		"bgp//group[*]/peer[*]",
		"bgp/group[*][*]",
	} {
		_, err = entryBlockPrefix(bad, true)
		assert.Error(t, err, "malformed nested wildcard %q must fail", bad)
	}

	// 2. registerBlock: service blocks accept multi-wildcard paths; definition
	// blocks still refuse them; malformed wildcard paths are rejected.
	require.NoError(t, RegisterServiceBlock(testBGPPeerWild, "BGP peer"))
	require.NoError(t, RegisterServiceBlock(testBGPGroupWild, "BGP group"))
	require.NoError(t, RegisterServiceBlock(testBGPGroupPeerWild, "BGP group peer"))
	assert.Error(t, RegisterServiceBlock(testBGPGroupPeerWild, "duplicate"))
	assert.Error(t, RegisterServiceBlock("bgp/group[*]/name", "non-terminal wildcard"))
	assert.Error(t, RegisterDefinitionBlock(testBGPGroupPeerWild, "nested def"))

	// 3. matchWildcardServiceBlock & MatchServiceBlock: longest concrete path
	// wins and names every matched key, including IPv6 and CIDR keys.
	cases := []struct {
		errPath  string
		wantPath string
		wantSvc  string
		wantOK   bool
	}{
		{
			errPath:  "bgp/peer[192.0.2.1]/blackhole/prefixes",
			wantPath: "bgp/peer[192.0.2.1]",
			wantSvc:  "BGP peer 192.0.2.1",
			wantOK:   true,
		},
		{
			errPath:  "bgp/group[edge]/connection/remote/range",
			wantPath: testBGPGroupEdge,
			wantSvc:  "BGP group edge",
			wantOK:   true,
		},
		{
			errPath:  testBGPGroupPeerV6 + "/blackhole/prefixes",
			wantPath: testBGPGroupPeerV6,
			wantSvc:  "BGP group peer edge 2001:db8::1",
			wantOK:   true,
		},
		{
			errPath:  testBGPGroupPeerV6,
			wantPath: testBGPGroupPeerV6,
			wantSvc:  "BGP group peer edge 2001:db8::1",
			wantOK:   true,
		},
		{
			errPath:  testBGPGroupCIDRPeer + "/blackhole/prefixes",
			wantPath: testBGPGroupCIDRPeer,
			wantSvc:  "BGP group peer 10.0.0.0/8 2001:db8::/48",
			wantOK:   true,
		},
		{
			errPath:  "bgp/group[*]/peer[*]/blackhole/prefixes",
			wantPath: testBGPGroupPeerWild,
			wantSvc:  "BGP group peer * *",
			wantOK:   true,
		},
		{
			// Non-matching nested segment falls back to the enclosing group block.
			errPath:  "bgp/group[edge]/peer-extra[p1]/blackhole/prefixes",
			wantPath: testBGPGroupEdge,
			wantSvc:  "BGP group edge",
			wantOK:   true,
		},
		{
			// Empty nested key must not match bgp/group[*]/peer[*]; falls back to group.
			errPath:  "bgp/group[edge]/peer[]/blackhole/prefixes",
			wantPath: testBGPGroupEdge,
			wantSvc:  "BGP group edge",
			wantOK:   true,
		},
		{
			// Global bgp/blackhole matches no peer or group service block.
			errPath: "bgp/blackhole/prefixes",
			wantOK:  false,
		},
	}
	for _, tc := range cases {
		gotPath, gotSvc, gotOK := MatchServiceBlock(tc.errPath)
		assert.Equal(t, tc.wantOK, gotOK, "errPath=%s", tc.errPath)
		assert.Equal(t, tc.wantPath, gotPath, "errPath=%s", tc.errPath)
		assert.Equal(t, tc.wantSvc, gotSvc, "errPath=%s", tc.errPath)
	}

	assert.True(t, ServiceBlockRemoves(
		testBGPGroupEdge+"/connection/remote/range",
		testBGPGroupPeerV6+"/blackhole/prefixes",
	), "excluding a group must cover its nested peers")
	assert.False(t, ServiceBlockRemoves(
		testBGPGroupPeerV6+"/blackhole/prefixes",
		testBGPGroupPeerV6B+"/blackhole/prefixes",
	), "excluding one nested peer must not cover a sibling peer")
	assert.False(t, ServiceBlockRemoves(
		testBGPGroupPeerV6+"/blackhole/prefixes",
		testBGPGroupEdge+"/connection/remote/range",
	), "excluding one nested peer must not cover the enclosing group")

	// 4. Tree.RemovePath: removes only the targeted nested peer (including
	// IPv6 and CIDR keys) while preserving sibling peers and the enclosing group.
	tree := NewTree()
	bgp := tree.GetOrCreateContainer("bgp")

	edge := NewTree()
	edge.Set("description", "edge group")
	pV6A := NewTree()
	pV6A.Set("description", "peer-a")
	pV6B := NewTree()
	pV6B.Set("description", "peer-b")
	pCIDR := NewTree()
	pCIDR.Set("description", "peer-cidr")
	edge.AddListEntry("peer", "2001:db8::1", pV6A)
	edge.AddListEntry("peer", "2001:db8::2", pV6B)
	edge.AddListEntry("peer", "198.51.100.0/24", pCIDR)
	bgp.AddListEntry("group", "edge", edge)

	cidrGrp := NewTree()
	cidrGrp.Set("description", "cidr group")
	pNestedCIDR := NewTree()
	pNestedCIDR.Set("description", "nested-cidr")
	pNestedSibling := NewTree()
	pNestedSibling.Set("description", "nested-sibling")
	cidrGrp.AddListEntry("peer", "2001:db8::/48", pNestedCIDR)
	cidrGrp.AddListEntry("peer", "192.0.2.1", pNestedSibling)
	bgp.AddListEntry("group", "10.0.0.0/8", cidrGrp)

	require.True(t, tree.RemovePath(testBGPGroupPeerV6))
	assert.False(t, tree.RemovePath(testBGPGroupPeerV6), "second removal must report false")
	require.NotNil(t, bgp.GetList("group")["edge"], "enclosing group must survive")
	desc, ok := bgp.GetList("group")["edge"].Get("description")
	assert.True(t, ok)
	assert.Equal(t, "edge group", desc)
	assert.Nil(t, edge.GetList("peer")["2001:db8::1"])
	assert.NotNil(t, edge.GetList("peer")["2001:db8::2"], "sibling IPv6 peer must survive")
	assert.NotNil(t, edge.GetList("peer")["198.51.100.0/24"], "sibling CIDR peer must survive")

	require.True(t, tree.RemovePath("bgp/group[edge]/peer[198.51.100.0/24]"))
	assert.Nil(t, edge.GetList("peer")["198.51.100.0/24"])
	assert.NotNil(t, edge.GetList("peer")["2001:db8::2"])

	require.True(t, tree.RemovePath(testBGPGroupCIDRPeer))
	assert.NotNil(t, bgp.GetList("group")["10.0.0.0/8"], "CIDR-keyed enclosing group must survive")
	assert.Nil(t, cidrGrp.GetList("peer")["2001:db8::/48"])
	assert.NotNil(t, cidrGrp.GetList("peer")["192.0.2.1"], "sibling under CIDR-keyed group must survive")

	// 5. excludedAncestor & groupScopedFailures: a failing bgp/group[g]
	// subsumes a failing bgp/group[g]/peer[p] in the same pass, including when
	// g is a CIDR key containing slashes.
	pending, scoped := groupScopedFailures(nil, []SectionValidationError{
		{
			Section: "bgp",
			Err: yang.ValidationError{
				Path:    testBGPGroupEdge + "/connection/remote/range",
				Type:    yang.ErrTypeReference,
				Message: "group range bad",
			},
		},
		{
			Section: "bgp",
			Err: yang.ValidationError{
				Path:    testBGPGroupPeerV6 + "/blackhole/prefixes",
				Type:    yang.ErrTypeReference,
				Message: "nested peer blackhole bad",
			},
		},
		{
			Section: "bgp",
			Err: yang.ValidationError{
				Path:    testBGPGroupCIDR + "/connection/remote/range",
				Type:    yang.ErrTypeReference,
				Message: "cidr group range bad",
			},
		},
		{
			Section: "bgp",
			Err: yang.ValidationError{
				Path:    testBGPGroupCIDRPeer + "/blackhole/prefixes",
				Type:    yang.ErrTypeReference,
				Message: "cidr nested peer blackhole bad",
			},
		},
		{
			Section: "bgp",
			Err: yang.ValidationError{
				Path:    "bgp/group[other]/peer[192.0.2.9]/blackhole/prefixes",
				Type:    yang.ErrTypeReference,
				Message: "other group peer bad",
			},
		},
	})
	require.True(t, scoped)
	require.Len(t, pending, 3)

	byPath := make(map[string]*pendingExclusion, len(pending))
	for _, entry := range pending {
		byPath[entry.path] = entry
	}
	require.Contains(t, byPath, testBGPGroupEdge)
	require.Contains(t, byPath, testBGPGroupCIDR)
	require.Contains(t, byPath, "bgp/group[other]/peer[192.0.2.9]")
	assert.NotContains(t, byPath, testBGPGroupPeerV6, "nested peer must be subsumed by failing parent group")
	assert.NotContains(t, byPath, testBGPGroupCIDRPeer, "CIDR nested peer must be subsumed by failing CIDR parent group")

	edgeCause := joinExclusionCauses(byPath[testBGPGroupEdge].causes).Error()
	assert.Contains(t, edgeCause, "group range bad")
	assert.Contains(t, edgeCause, "nested peer blackhole bad")

	cidrCause := joinExclusionCauses(byPath[testBGPGroupCIDR].causes).Error()
	assert.Contains(t, cidrCause, "cidr group range bad")
	assert.Contains(t, cidrCause, "cidr nested peer blackhole bad")

	// Direct excludedAncestor checks on sibling and non-ancestor boundaries.
	assert.Same(t, byPath[testBGPGroupEdge], excludedAncestor(testBGPGroupPeerV6, byPath))
	assert.Same(t, byPath[testBGPGroupCIDR], excludedAncestor(testBGPGroupCIDRPeer, byPath))
	assert.Nil(t, excludedAncestor("bgp/group[other]/peer[192.0.2.10]", byPath))
}
