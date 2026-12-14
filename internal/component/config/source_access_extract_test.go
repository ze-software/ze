// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Related: source_access.go -- SourceAccessMembers, PolicyLookup, ExtractHubSourceAccess, ExtractPrometheusSourceAccess
// Related: loader_extract.go -- environment service and bus hub extractors
// Related: lg_transport.go -- ResolveEffectiveLG carries source access lists

package config

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// VALIDATES: SourceAccessMembers, PolicyLookup, and every management/hub
// config extractor preserve nil (absent) vs empty (present empty) vs active
// allow-from/deny-from members, and read them regardless of enabled (AC-20).
// PREVENTS: silently dropping allow-from/deny-from when a surface starts via
// CLI flag or env var with enabled unset, or collapsing an empty list to open.

func TestSourceAccessMembersDistinguishesAbsentEmptyAndInactive(t *testing.T) {
	assert.Nil(t, SourceAccessMembers(nil, "allow-from"))

	absent := NewTree()
	assert.Nil(t, SourceAccessMembers(absent, "allow-from"))

	empty := NewTree()
	empty.KeepEmptyList("allow-from")
	gotEmpty := SourceAccessMembers(empty, "allow-from")
	require.NotNil(t, gotEmpty, "present empty leaf-list must remain non-nil so Build refuses it")
	assert.Empty(t, gotEmpty)

	active := NewTree()
	active.SetSlice("allow-from", []string{"@mgmt", "192.0.2.0/24"})
	assert.Equal(t, []string{"@mgmt", "192.0.2.0/24"}, SourceAccessMembers(active, "allow-from"))

	leafInactive := NewTree()
	leafInactive.SetSlice("allow-from", []string{"192.0.2.0/24"})
	leafInactive.SetLeafInactive("allow-from", true)
	assert.Nil(t, SourceAccessMembers(leafInactive, "allow-from"))

	allMembersInactive := NewTree()
	allMembersInactive.SetSlice("allow-from", []string{"192.0.2.0/24"})
	require.NoError(t, allMembersInactive.DeactivateMultiValue("allow-from", "192.0.2.0/24"))
	assert.Nil(t, SourceAccessMembers(allMembersInactive, "allow-from"))
}

func TestPolicyLookupResolvesAddressGroupsAndFailsClosedOnUnknown(t *testing.T) {
	noPolicy := NewTree()
	lookup := PolicyLookup(noPolicy)
	_, err := sourceaccess.Build("environment web", []string{"@missing"}, nil, lookup)
	require.Error(t, err, "unknown address-group must fail closed even when no policy container exists")

	withPolicy := NewTree()
	policy := withPolicy.GetOrCreateContainer("policy")
	group := NewTree()
	group.SetSlice("cidr", []string{"192.0.2.0/24"})
	policy.AddListEntry("address-group", "mgmt", group)

	pol, err := sourceaccess.Build("environment web", []string{"@mgmt"}, nil, PolicyLookup(withPolicy))
	require.NoError(t, err)
	assert.True(t, pol.Allows(netip.MustParseAddr("192.0.2.10")))
	assert.False(t, pol.Allows(netip.MustParseAddr("198.51.100.10")))
}

func TestExtractSourceAccessListsRegardlessOfEnabled(t *testing.T) {
	tree := NewTree()
	env := tree.GetOrCreateContainer("environment")

	web := env.GetOrCreateContainer("web")
	web.SetSlice("allow-from", []string{"192.0.2.1/32"})
	web.SetSlice("deny-from", []string{"192.0.2.2/32"})

	mcp := env.GetOrCreateContainer("mcp")
	mcp.SetSlice("allow-from", []string{"@mcp-ops"})
	mcp.SetSlice("deny-from", []string{"198.51.100.2/32"})

	lg := env.GetOrCreateContainer("looking-glass")
	lg.SetSlice("allow-from", []string{"203.0.113.0/24"})
	lg.SetSlice("deny-from", []string{"203.0.113.99/32"})

	gnmi := env.GetOrCreateContainer("gnmi")
	gnmi.SetSlice("allow-from", []string{"10.0.0.0/8"})
	gnmi.SetSlice("deny-from", []string{"10.0.0.1/32"})

	api := env.GetOrCreateContainer("api-server")
	rest := api.GetOrCreateContainer("rest")
	rest.SetSlice("allow-from", []string{"172.16.0.0/12"})
	rest.SetSlice("deny-from", []string{"172.16.0.1/32"})
	grpc := api.GetOrCreateContainer("grpc")
	grpc.SetSlice("allow-from", []string{"192.168.0.0/16"})
	grpc.SetSlice("deny-from", []string{"192.168.0.1/32"})

	tel := tree.GetOrCreateContainer("telemetry")
	prom := tel.GetOrCreateContainer("prometheus")
	prom.SetSlice("allow-from", []string{"100.64.0.0/10"})
	prom.SetSlice("deny-from", []string{"100.64.0.1/32"})

	bus := tree.GetOrCreateContainer("bus")
	hub := bus.GetOrCreateContainer("hub")
	hub.SetSlice("allow-from", []string{"192.0.2.0/24"})
	hub.SetSlice("deny-from", []string{"192.0.2.9/32"})

	webCfg, ok := ExtractWebSettings(tree)
	require.True(t, ok)
	assert.Equal(t, []string{"192.0.2.1/32"}, webCfg.AllowFrom)
	assert.Equal(t, []string{"192.0.2.2/32"}, webCfg.DenyFrom)

	mcpCfg, ok := ExtractMCPSettings(tree)
	require.True(t, ok)
	assert.Equal(t, []string{"@mcp-ops"}, mcpCfg.AllowFrom)
	assert.Equal(t, []string{"198.51.100.2/32"}, mcpCfg.DenyFrom)

	lgCfg, ok := ExtractLGSettings(tree)
	require.True(t, ok)
	assert.Equal(t, []string{"203.0.113.0/24"}, lgCfg.AllowFrom)
	assert.Equal(t, []string{"203.0.113.99/32"}, lgCfg.DenyFrom)

	effLG, err := ResolveEffectiveLG(tree)
	require.NoError(t, err)
	assert.Equal(t, []string{"203.0.113.0/24"}, effLG.AllowFrom)
	assert.Equal(t, []string{"203.0.113.99/32"}, effLG.DenyFrom)

	gnmiCfg, ok := ExtractGNMISettings(tree)
	require.True(t, ok)
	assert.Equal(t, []string{"10.0.0.0/8"}, gnmiCfg.AllowFrom)
	assert.Equal(t, []string{"10.0.0.1/32"}, gnmiCfg.DenyFrom)

	apiCfg, ok := ExtractAPISettings(tree)
	require.True(t, ok)
	assert.Equal(t, []string{"172.16.0.0/12"}, apiCfg.RESTAllowFrom)
	assert.Equal(t, []string{"172.16.0.1/32"}, apiCfg.RESTDenyFrom)
	assert.Equal(t, []string{"192.168.0.0/16"}, apiCfg.GRPCAllowFrom)
	assert.Equal(t, []string{"192.168.0.1/32"}, apiCfg.GRPCDenyFrom)

	promAllow, promDeny := ExtractPrometheusSourceAccess(tree)
	assert.Equal(t, []string{"100.64.0.0/10"}, promAllow)
	assert.Equal(t, []string{"100.64.0.1/32"}, promDeny)

	hubAllow, hubDeny := ExtractHubSourceAccess(tree)
	assert.Equal(t, []string{"192.0.2.0/24"}, hubAllow)
	assert.Equal(t, []string{"192.0.2.9/32"}, hubDeny)

	hubCfg, err := ExtractHubConfig(tree)
	require.NoError(t, err)
	assert.Equal(t, []string{"192.0.2.0/24"}, hubCfg.AllowFrom)
	assert.Equal(t, []string{"192.0.2.9/32"}, hubCfg.DenyFrom)
}
