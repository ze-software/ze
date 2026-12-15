// Design: docs/architecture/api/architecture.md -- tests for BGP secondary /bgp/ip/<address> participant resolution
// Related: bus_participants.go -- resolveBGPSecondaryIPPath

package bgpconfig

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
)

func buildBGPParticipantsTree() *zeconfig.Tree {
	root := zeconfig.NewTree()
	bgp := zeconfig.NewTree()

	// Standalone peer edge1 at 192.0.2.1.
	edge1 := zeconfig.NewTree()
	edge1Conn := zeconfig.NewTree()
	edge1Rem := zeconfig.NewTree()
	edge1Rem.Set("ip", "192.0.2.1")
	edge1Conn.SetContainer("remote", edge1Rem)
	edge1.SetContainer("connection", edge1Conn)
	bgp.AddListEntry("peer", "edge1", edge1)

	// Static group transit with peer t1 at 192.0.2.2.
	transit := zeconfig.NewTree()
	t1 := zeconfig.NewTree()
	t1Conn := zeconfig.NewTree()
	t1Rem := zeconfig.NewTree()
	t1Rem.Set("ip", "192.0.2.2")
	t1Conn.SetContainer("remote", t1Rem)
	t1.SetContainer("connection", t1Conn)
	transit.AddListEntry("peer", "t1", t1)
	bgp.AddListEntry("group", "transit", transit)

	// Dynamic group clients accepting 198.51.100.0/24.
	clients := zeconfig.NewTree()
	clientsConn := zeconfig.NewTree()
	clientsRem := zeconfig.NewTree()
	clientsRem.Set("ip", "dynamic")
	clientsRem.SetSlice("range", []string{"198.51.100.0/24"})
	clientsConn.SetContainer("remote", clientsRem)
	clients.SetContainer("connection", clientsConn)
	bgp.AddListEntry("group", "clients", clients)

	root.SetContainer("bgp", bgp)
	return root
}

// TestResolveBGPSecondaryIPPath verifies M-3 and M-18 rules for /bgp/ip/<addr>.
//
// VALIDATES: Configured static standalone and grouped peers resolve with
// dormant=false; an unconfigured address inside a dynamic group range resolves
// to /bgp/group/<g> with dormant=true; an address outside all peers and ranges
// is refused naming configured IPs and dynamic ranges.
// PREVENTS: Unconfigured out-of-range /bgp/ip/ addresses silently accepted or
// valid dynamic-group addresses wrongly refused.
func TestResolveBGPSecondaryIPPath(t *testing.T) {
	tree := buildBGPParticipantsTree()

	// Standalone static peer.
	paths, dormant, _, err := resolveBGPSecondaryIPPath(tree, "/bgp/ip/192.0.2.1")
	require.NoError(t, err)
	assert.False(t, dormant)
	assert.Equal(t, []string{"/bgp/peer/edge1"}, paths)

	// Grouped static peer.
	paths, dormant, _, err = resolveBGPSecondaryIPPath(tree, "/bgp/ip/192.0.2.2")
	require.NoError(t, err)
	assert.False(t, dormant)
	assert.Equal(t, []string{"/bgp/group/transit/peer/t1"}, paths)

	// Unconfigured address inside dynamic group range -> dormant=true (M-18).
	paths, dormant, _, err = resolveBGPSecondaryIPPath(tree, "/bgp/ip/198.51.100.7")
	require.NoError(t, err)
	assert.True(t, dormant)
	assert.Equal(t, []string{"/bgp/group/clients"}, paths)

	// Unconfigured address outside every peer and dynamic range -> refused (M-18).
	_, _, validDesc, err := resolveBGPSecondaryIPPath(tree, "/bgp/ip/203.0.113.99")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "192.0.2.1")
	assert.Contains(t, err.Error(), "192.0.2.2")
	assert.Contains(t, err.Error(), "198.51.100.0/24")
	assert.Contains(t, validDesc, "198.51.100.0/24")

	// Malformed IP or CIDR suffix refused.
	_, _, _, err = resolveBGPSecondaryIPPath(tree, "/bgp/ip/not-an-ip")
	require.Error(t, err)
	_, _, _, err = resolveBGPSecondaryIPPath(tree, "/bgp/ip/198.51.100.0/24")
	require.Error(t, err)
}

func buildBGPParticipantsTreeWithPolicy(groupRanges []string, policyGroups map[string]struct {
	cidr   []string
	invert bool
}) *zeconfig.Tree {
	root := zeconfig.NewTree()
	if policyGroups != nil {
		pol := zeconfig.NewTree()
		for name, def := range policyGroups {
			entry := zeconfig.NewTree()
			if def.cidr != nil {
				entry.SetSlice("cidr", def.cidr)
			}
			if def.invert {
				entry.Set("invert", "yes")
			}
			pol.AddListEntry("address-group", name, entry)
		}
		root.SetContainer("policy", pol)
	}
	bgp := zeconfig.NewTree()
	dyn := zeconfig.NewTree()
	conn := zeconfig.NewTree()
	rem := zeconfig.NewTree()
	rem.Set("ip", "dynamic")
	rem.Set("connect", "false")
	if groupRanges != nil {
		rem.SetSlice("range", groupRanges)
	}
	conn.SetContainer("remote", rem)
	dyn.SetContainer("connection", conn)
	bgp.AddListEntry("group", "branches", dyn)
	root.SetContainer("bgp", bgp)
	return root
}

// TestBusParticipantsUseOneReader proves secondary /bgp/ip/<addr> participant
// resolution uses the shared config.BGPRemoteRanges reader instead of a second
// lenient copy: @group references (both families and invert yes) and standby
// mixed lists match, dormant templates admit nobody, and unparseable ranges,
// host bits, empty groups, and missing groups return errors instead of being
// silently skipped.
//
// VALIDATES: AC-6, AC-7, AC-13, AC-16, AC-17 on resolveBGPSecondaryIPPath.
// PREVENTS: dynamicGroupRanges silently dropping malformed or group-based
// ranges in bus participant path resolution.
func TestBusParticipantsUseOneReader(t *testing.T) {
	policyDefs := map[string]struct {
		cidr   []string
		invert bool
	}{
		"branches":    {cidr: []string{"10.20.0.0/16", "2001:db8:20::/48"}},
		"standby":     {},
		"quarantine":  {cidr: []string{"none"}},
		"empty-cover": {cidr: []string{"0.0.0.0/0"}, invert: true},
		"upper-half":  {cidr: []string{"0.0.0.0/1"}, invert: true},
	}

	t.Run("expands address group for both families", func(t *testing.T) {
		tree := buildBGPParticipantsTreeWithPolicy([]string{"@branches"}, policyDefs)
		for _, ip := range []string{"/bgp/ip/10.20.3.4", "/bgp/ip/2001:db8:20::9"} {
			paths, dormant, _, err := resolveBGPSecondaryIPPath(tree, ip)
			require.NoError(t, err, "path %s", ip)
			assert.True(t, dormant)
			assert.Equal(t, []string{"/bgp/group/branches"}, paths)
		}
		_, _, _, err := resolveBGPSecondaryIPPath(tree, "/bgp/ip/198.51.100.5")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "matches no configured BGP peer IP or dynamic group range")
	})

	t.Run("inverted group complements into eligible ranges", func(t *testing.T) {
		tree := buildBGPParticipantsTreeWithPolicy([]string{"@upper-half"}, policyDefs)
		paths, dormant, _, err := resolveBGPSecondaryIPPath(tree, "/bgp/ip/192.0.2.5")
		require.NoError(t, err)
		assert.True(t, dormant)
		assert.Equal(t, []string{"/bgp/group/branches"}, paths)

		_, _, _, err = resolveBGPSecondaryIPPath(tree, "/bgp/ip/10.0.0.1")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "matches no configured BGP peer IP or dynamic group range")
	})

	t.Run("empty standby beside literal admits literal", func(t *testing.T) {
		tree := buildBGPParticipantsTreeWithPolicy([]string{"@standby", "10.20.0.0/16"}, policyDefs)
		paths, dormant, _, err := resolveBGPSecondaryIPPath(tree, "/bgp/ip/10.20.5.6")
		require.NoError(t, err)
		assert.True(t, dormant)
		assert.Equal(t, []string{"/bgp/group/branches"}, paths)
	})

	for name, ranges := range map[string][]string{
		"literal none":     {"none"},
		"quarantine group": {"@quarantine"},
		"empty complement": {"@empty-cover"},
	} {
		t.Run("dormant template admits nobody "+name, func(t *testing.T) {
			tree := buildBGPParticipantsTreeWithPolicy(ranges, policyDefs)
			_, _, validDesc, err := resolveBGPSecondaryIPPath(tree, "/bgp/ip/10.20.3.4")
			require.Error(t, err)
			assert.Contains(t, err.Error(), "matches no configured BGP peer IP or dynamic group range")
			assert.Contains(t, validDesc, "dynamic group ranges: none")
		})
	}

	refused := []struct {
		name   string
		ranges []string
		want   string
	}{
		{"unparseable range not skipped", []string{"not-a-prefix"}, "is not an IPv4 or IPv6 address or prefix"},
		{"host bits refused", []string{"198.51.100.7/24"}, "has host bits set"},
		{"empty group alone refused", []string{"@standby"}, "only empty address groups"},
		{"missing group refused", []string{"@missing"}, "no address group missing is defined"},
	}
	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			tree := buildBGPParticipantsTreeWithPolicy(tc.ranges, policyDefs)
			_, _, _, err := resolveBGPSecondaryIPPath(tree, "/bgp/ip/10.20.3.4")
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}
