//go:build ze_bgp && ze_copp && ze_lg

// Design: docs/architecture/config/yang-config-design.md -- Address group membership
// Design: docs/architecture/core-design.md -- Plugin failure decisions
// Related: address_pairing_test.go -- every address-member leaf has a block or boot hold

package policy_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/plugin/all" // The daemon's compiled-in registrations.
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
)

// VALIDATES: BGP, CoPP, MRT, RPKI, and filter_community declare policy in
// ConfigReads while preserving their existing reads; the startup service blocks
// for bgp/peer[*], bgp/group[*], bgp/group[*]/peer[*], mrt,
// control-plane-protection, and environment/looking-glass/next-hop-range match
// the expected concrete startup scopes; and global bgp/blackhole,
// policy/statement, and policy/prefix-list stay outside service blocks so they
// hold boot.
// PREVENTS: a missing ConfigReads entry leaving a consumer with stale group
// membership, a missing service block halting boot on an isolated peer or
// additional service, or a service block accidentally swallowing a boot-holding
// essential path.
func TestAddressGroupStartupScopes(t *testing.T) {
	readChecks := []struct {
		plugin    string
		wantReads []string
	}{
		{plugin: "bgp", wantReads: []string{"bfd", policy.RootName}},
		{plugin: "copp", wantReads: []string{"bgp", policy.RootName}},
		{plugin: "mrt", wantReads: []string{policy.RootName}},
		{plugin: "bgp-rpki", wantReads: []string{"pki", policy.RootName}},
		{plugin: "bgp-filter-community", wantReads: []string{policy.RootName}},
	}
	for _, tc := range readChecks {
		reg := registry.LookupWithoutYANG(tc.plugin)
		require.NotNil(t, reg, "plugin %q must be registered", tc.plugin)
		for _, want := range tc.wantReads {
			assert.Contains(t, reg.ConfigReads, want, "plugin %q must declare %q in ConfigReads", tc.plugin, want)
		}
	}

	scopedCases := []struct {
		errPath  string
		wantPath string
	}{
		{
			errPath:  "bgp/peer[192.0.2.1]/blackhole/prefixes",
			wantPath: "bgp/peer[192.0.2.1]",
		},
		{
			errPath:  "bgp/group[branches]/connection/remote/range",
			wantPath: "bgp/group[branches]",
		},
		{
			errPath:  "bgp/group[branches]/blackhole/prefixes",
			wantPath: "bgp/group[branches]",
		},
		{
			errPath:  "bgp/group[branches]/peer[2001:db8::1]/blackhole/prefixes",
			wantPath: "bgp/group[branches]/peer[2001:db8::1]",
		},
		{
			errPath:  "mrt/peer-filter",
			wantPath: "mrt",
		},
		{
			errPath:  "control-plane-protection/bgp/trusted-source",
			wantPath: "control-plane-protection",
		},
		{
			errPath:  "environment/looking-glass/next-hop-range[192.0.2.0/24]/name",
			wantPath: "environment/looking-glass/next-hop-range",
		},
		{
			// RPKI cache failures remain isolated from BGP.
			errPath:  "bgp/rpki/cache-server[rtr1]/address",
			wantPath: "bgp/rpki/cache-server[rtr1]",
		},
	}
	for _, tc := range scopedCases {
		gotPath, gotService, matched := config.MatchServiceBlock(tc.errPath)
		assert.True(t, matched, "path %q must match a service block", tc.errPath)
		assert.Equal(t, tc.wantPath, gotPath, "path %q matched wrong concrete block", tc.errPath)
		assert.NotEmpty(t, gotService, "path %q must carry a human service name", tc.errPath)
	}

	bootHeldPaths := []string{
		"bgp/blackhole/prefixes",
		"policy/statement[s1]/rule[r1]/when/prefix",
		"policy/statement[s1]/rule[r1]/when/next-hop",
		"policy/prefix-list[pl1]/entry[10]/prefix",
	}
	for _, path := range bootHeldPaths {
		gotPath, _, matched := config.MatchServiceBlock(path)
		assert.False(t, matched, "boot-holding path %q must not match a service block (got %q)", path, gotPath)
	}
}
