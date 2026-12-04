// Design: docs/architecture/core-design.md -- in-process BGP inline prefix condition
// Related: match_prefix.go -- compileBGPPrefixCondition
// Related: statement.go -- MatchConditions registration

package policychain_test

import (
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/policy"
)

// TestBGPInlinePrefixCondition verifies that policy.PrefixCondition is wired
// into policychain.MatchConditions for IPv4 and IPv6 prefixes with exact-match
// default, ge/le bounds, multi-entry OR, invalid prefix refusal, and zero
// per-check allocation.
//
// VALIDATES: Inline prefix conditions compile and evaluate over MatchRoute
// identically to Loc-RIB RouteConditions with zero heap allocation.
// PREVENTS: Stubbed or diverging BGP inline prefix matching.
func TestBGPInlinePrefixCondition(t *testing.T) {
	compiled, err := policy.CompileMatch(policychain.MatchConditions, map[string]any{
		"prefix": map[string]any{
			"0.0.0.0/0":       map[string]any{"le": "7"},
			"192.168.10.0/24": map[string]any{},
			"2001:db8::/32":   map[string]any{"ge": "48", "le": "64"},
		},
	}, false, nil)
	if err != nil {
		t.Fatalf("CompileMatch: %v", err)
	}

	for _, tc := range []struct {
		name   string
		prefix netip.Prefix
		want   bool
	}{
		{"default_in_le_7", netip.MustParsePrefix("0.0.0.0/0"), true},
		{"slash_7_in_le_7", netip.MustParsePrefix("10.0.0.0/7"), true},
		{"slash_8_outside_le_7", netip.MustParsePrefix("10.0.0.0/8"), false},
		{"exact_lan_hit", netip.MustParsePrefix("192.168.10.0/24"), true},
		{"exact_lan_subnet_miss", netip.MustParsePrefix("192.168.10.0/25"), false},
		{"ipv6_in_range", netip.MustParsePrefix("2001:db8:1::/48"), true},
		{"ipv6_below_ge", netip.MustParsePrefix("2001:db8::/32"), false},
		{"ipv6_above_le", netip.MustParsePrefix("2001:db8:1::/65"), false},
		{"invalid_prefix", netip.Prefix{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			route := policychain.MatchRoute{Prefix: tc.prefix}
			got, evalErr := compiled.Matches(&route)
			if evalErr != nil {
				t.Fatalf("Matches(%v): %v", tc.prefix, evalErr)
			}
			if got != tc.want {
				t.Errorf("Matches(%v) = %v, want %v", tc.prefix, got, tc.want)
			}
		})
	}

	warmRoute := policychain.MatchRoute{Prefix: netip.MustParsePrefix("192.168.10.0/24")}
	allocs := testing.AllocsPerRun(100, func() {
		got, evalErr := compiled.Matches(&warmRoute)
		if evalErr != nil || !got {
			t.Fatalf("Matches failed: %v, %v", got, evalErr)
		}
	})
	if allocs != 0 {
		t.Fatalf("BGP inline prefix check allocated %.1f times per run, want 0", allocs)
	}
}
