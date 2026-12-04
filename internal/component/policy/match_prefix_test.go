// Design: docs/guide/route-policy.md -- inline prefix condition and shared prefix-bounds matching
// Related: match_prefix.go -- ParsePrefixBounds, PrefixEntry.Matches, CompilePrefixEntries

package policy_test

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/family"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
)

// TestParsePrefixBoundsDefaultsAndBoundaries verifies exact-match-by-default
// rules and every IPv4 and IPv6 numeric boundary for ge and le.
//
// VALIDATES: Omitted ge/le defaults to exact prefix length; ge alone defaults
// le to 32 (IPv4) or 128 (IPv6); le alone defaults ge to prefix length; bounds
// below prefix length, above family max, or with ge > le are refused.
// PREVENTS: Off-by-one length bounds, accidental match-all on omitted le, or
// silent acceptance of cross-family lengths such as ge 48 on an IPv4 prefix.
func TestParsePrefixBoundsDefaultsAndBoundaries(t *testing.T) {
	tests := []struct {
		name      string
		prefix    string
		ge        any
		le        any
		wantPfx   string
		wantGe    uint8
		wantLe    uint8
		wantErr   bool
		errSubstr string
	}{
		// Exact-match-by-default rules.
		{"ipv4_default_exact", "0.0.0.0/0", nil, nil, "0.0.0.0/0", 0, 0, false, ""},
		{"ipv4_exact_default", "10.0.0.0/8", nil, nil, "10.0.0.0/8", 8, 8, false, ""},
		{"ipv4_host_exact", "192.0.2.1/32", nil, nil, "192.0.2.1/32", 32, 32, false, ""},
		{"ipv4_masks_host_bits", "10.1.2.3/8", nil, nil, "10.0.0.0/8", 8, 8, false, ""},
		{"ipv6_default_exact", "::/0", nil, nil, "::/0", 0, 0, false, ""},
		{"ipv6_exact_default", "2001:db8::/32", nil, nil, "2001:db8::/32", 32, 32, false, ""},
		{"ipv6_host_exact", "2001:db8::1/128", nil, nil, "2001:db8::1/128", 128, 128, false, ""},

		// ge-only defaults le to family max.
		{"ipv4_ge_only", "10.0.0.0/8", "16", nil, "10.0.0.0/8", 16, 32, false, ""},
		{"ipv4_ge_only_default_base", "0.0.0.0/0", "25", nil, "0.0.0.0/0", 25, 32, false, ""},
		{"ipv4_ge_at_bits_boundary", "10.0.0.0/8", 8, nil, "10.0.0.0/8", 8, 32, false, ""},
		{"ipv4_ge_at_32_boundary", "10.0.0.0/8", 32, nil, "10.0.0.0/8", 32, 32, false, ""},
		{"ipv6_ge_only", "2001:db8::/32", "48", nil, "2001:db8::/32", 48, 128, false, ""},
		{"ipv6_ge_at_bits_boundary", "2001:db8::/32", 32, nil, "2001:db8::/32", 32, 128, false, ""},
		{"ipv6_ge_at_128_boundary", "2001:db8::/32", 128, nil, "2001:db8::/32", 128, 128, false, ""},

		// le-only defaults ge to prefix bits.
		{"ipv4_le_only", "10.0.0.0/8", nil, "24", "10.0.0.0/8", 8, 24, false, ""},
		{"ipv4_le_only_default_base", "0.0.0.0/0", nil, "7", "0.0.0.0/0", 0, 7, false, ""},
		{"ipv4_le_at_bits_boundary", "10.0.0.0/8", nil, 8, "10.0.0.0/8", 8, 8, false, ""},
		{"ipv4_le_at_32_boundary", "10.0.0.0/8", nil, 32, "10.0.0.0/8", 8, 32, false, ""},
		{"ipv6_le_only", "2001:db8::/32", nil, "48", "2001:db8::/32", 32, 48, false, ""},
		{"ipv6_le_at_bits_boundary", "2001:db8::/32", nil, 32, "2001:db8::/32", 32, 32, false, ""},
		{"ipv6_le_at_128_boundary", "2001:db8::/32", nil, 128, "2001:db8::/32", 32, 128, false, ""},

		// Both ge and le set (string, float64, int).
		{"ipv4_both_strings", "10.0.0.0/8", "16", "24", "10.0.0.0/8", 16, 24, false, ""},
		{"ipv4_both_float64", "10.0.0.0/8", float64(16), float64(24), "10.0.0.0/8", 16, 24, false, ""},
		{"ipv4_ge_equals_le", "10.0.0.0/8", "20", "20", "10.0.0.0/8", 20, 20, false, ""},
		{"ipv6_both_boundaries", "2001:db8::/32", "32", "128", "2001:db8::/32", 32, 128, false, ""},
		{"ipv6_ge_equals_le", "2001:db8::/32", "48", "48", "2001:db8::/32", 48, 48, false, ""},

		// Invalid IPv4 boundaries.
		{"ipv4_ge_below_bits", "10.0.0.0/8", "7", nil, "", 0, 0, true, "ge 7 is less than prefix length /8"},
		{"ipv4_ge_above_32", "10.0.0.0/8", "33", nil, "", 0, 0, true, "ge 33 exceeds family max 32"},
		{"ipv4_ge_negative", "10.0.0.0/8", "-1", nil, "", 0, 0, true, "ge -1 is less than prefix length /8"},
		{"ipv4_le_below_bits", "10.0.0.0/8", nil, "7", "", 0, 0, true, "le 7 is less than prefix length /8"},
		{"ipv4_le_above_32", "10.0.0.0/8", nil, "33", "", 0, 0, true, "le 33 exceeds family max 32"},
		{"ipv4_ge_gt_le", "10.0.0.0/8", "24", "23", "", 0, 0, true, "ge 24 > le 23"},

		// Invalid IPv6 boundaries.
		{"ipv6_ge_below_bits", "2001:db8::/32", "31", nil, "", 0, 0, true, "ge 31 is less than prefix length /32"},
		{"ipv6_ge_above_128", "2001:db8::/32", "129", nil, "", 0, 0, true, "ge 129 exceeds family max 128"},
		{"ipv6_le_below_bits", "2001:db8::/32", nil, "31", "", 0, 0, true, "le 31 is less than prefix length /32"},
		{"ipv6_le_above_128", "2001:db8::/32", nil, "129", "", 0, 0, true, "le 129 exceeds family max 128"},
		{"ipv6_ge_gt_le", "2001:db8::/32", "64", "63", "", 0, 0, true, "ge 64 > le 63"},

		// Invalid inputs.
		{"empty_prefix", "", nil, nil, "", 0, 0, true, "prefix is empty"},
		{"invalid_cidr", "not-a-cidr", nil, nil, "", 0, 0, true, "invalid prefix"},
		{"non_integer_ge", "10.0.0.0/8", "abc", nil, "", 0, 0, true, "not an integer"},
		{"fractional_le", "10.0.0.0/8", nil, float64(16.5), "", 0, 0, true, "not an integer"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := policy.ParsePrefixBounds(tc.prefix, tc.ge, tc.le)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ParsePrefixBounds(%q, %v, %v) succeeded (%+v), want error containing %q",
						tc.prefix, tc.ge, tc.le, got, tc.errSubstr)
				}
				if tc.errSubstr != "" && !strings.Contains(err.Error(), tc.errSubstr) {
					t.Errorf("error %q does not contain %q", err.Error(), tc.errSubstr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParsePrefixBounds(%q, %v, %v): unexpected error: %v", tc.prefix, tc.ge, tc.le, err)
			}
			if got.Prefix.String() != tc.wantPfx {
				t.Errorf("Prefix = %s, want %s", got.Prefix, tc.wantPfx)
			}
			if got.Ge != tc.wantGe || got.Le != tc.wantLe {
				t.Errorf("bounds = [%d, %d], want [%d, %d]", got.Ge, got.Le, tc.wantGe, tc.wantLe)
			}
		})
	}
}

// TestPrefixEntryMatchesAndMultiEntryOR verifies IPv4 and IPv6 matching across
// exact-match defaults, ge-only, le-only, cross-family rejection, invalid
// prefixes, and multi-entry OR evaluation.
//
// VALIDATES: Exact match rejects subnets, ge-only matches to family max,
// le-only matches from prefix length to le, multi-entry OR matches any entry,
// and cross-family or invalid prefixes never match.
// PREVENTS: Leaking subnets through exact-match rules or cross-family matches.
func TestPrefixEntryMatchesAndMultiEntryOR(t *testing.T) {
	mustEntry := func(pfx string, ge, le any) policy.PrefixEntry {
		t.Helper()
		e, err := policy.ParsePrefixBounds(pfx, ge, le)
		if err != nil {
			t.Fatalf("ParsePrefixBounds(%q, %v, %v): %v", pfx, ge, le, err)
		}
		return e
	}

	exactV4 := mustEntry("192.168.10.0/24", nil, nil)
	if !exactV4.Matches(netip.MustParsePrefix("192.168.10.0/24")) {
		t.Error("exact /24 did not match itself")
	}
	if exactV4.Matches(netip.MustParsePrefix("192.168.10.0/25")) {
		t.Error("exact /24 matched more-specific /25")
	}
	if exactV4.Matches(netip.MustParsePrefix("192.168.0.0/16")) {
		t.Error("exact /24 matched less-specific /16")
	}
	if exactV4.Matches(netip.Prefix{}) {
		t.Error("exact /24 matched invalid prefix")
	}
	if exactV4.Matches(netip.MustParsePrefix("2001:db8::/32")) {
		t.Error("IPv4 entry matched IPv6 prefix")
	}

	exactDefault := mustEntry("0.0.0.0/0", nil, nil)
	if !exactDefault.Matches(netip.MustParsePrefix("0.0.0.0/0")) {
		t.Error("exact 0.0.0.0/0 did not match 0.0.0.0/0")
	}
	if exactDefault.Matches(netip.MustParsePrefix("10.0.0.0/8")) {
		t.Error("exact 0.0.0.0/0 matched 10.0.0.0/8")
	}

	geOnlyV6 := mustEntry("2001:db8::/32", "48", nil)
	if geOnlyV6.Matches(netip.MustParsePrefix("2001:db8::/47")) {
		t.Error("IPv6 ge 48 matched /47")
	}
	if !geOnlyV6.Matches(netip.MustParsePrefix("2001:db8::/48")) {
		t.Error("IPv6 ge 48 missed /48")
	}
	if !geOnlyV6.Matches(netip.MustParsePrefix("2001:db8::1/128")) {
		t.Error("IPv6 ge 48 missed /128")
	}
	if geOnlyV6.Matches(netip.MustParsePrefix("10.0.0.0/8")) {
		t.Error("IPv6 entry matched IPv4 prefix")
	}

	entries, err := policy.CompilePrefixEntries(map[string]any{
		"192.168.10.0/24": map[string]any{},
		"198.51.100.0/22": map[string]any{"le": "24"},
		"2001:db8::/32":   map[string]any{"ge": "48", "le": "64"},
	})
	if err != nil {
		t.Fatalf("CompilePrefixEntries: %v", err)
	}
	for _, tc := range []struct {
		prefix string
		want   bool
	}{
		{"192.168.10.0/24", true},
		{"192.168.10.0/25", false},
		{"198.51.100.0/22", true},
		{"198.51.101.0/24", true},
		{"198.51.101.0/25", false},
		{"2001:db8:1::/48", true},
		{"2001:db8:1::/64", true},
		{"2001:db8:1::/65", false},
		{"203.0.113.0/24", false},
	} {
		if got := policy.MatchesAnyPrefix(entries, netip.MustParsePrefix(tc.prefix)); got != tc.want {
			t.Errorf("MatchesAnyPrefix(%s) = %v, want %v", tc.prefix, got, tc.want)
		}
	}
}

// TestCompilePrefixEntriesValidation verifies that empty, non-map, or
// malformed inline prefix conditions are refused at compile time.
//
// VALIDATES: CompilePrefixEntries rejects nil, empty map, empty slice,
// non-map values, non-map entry bodies, and invalid ge/le bounds.
// PREVENTS: Silent match-nothing inline prefix conditions.
func TestCompilePrefixEntriesValidation(t *testing.T) {
	for _, tc := range []struct {
		name string
		val  any
	}{
		{"nil", nil},
		{"empty_map", map[string]any{}},
		{"empty_slice", []any{}},
		{"scalar_string", "10.0.0.0/8"},
		{"bad_entry_body", map[string]any{"10.0.0.0/8": "not-a-map"}},
		{"invalid_bounds", map[string]any{"10.0.0.0/8": map[string]any{"ge": "24", "le": "16"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := policy.CompilePrefixEntries(tc.val); err == nil {
				t.Fatalf("CompilePrefixEntries(%#v) succeeded, want error", tc.val)
			}
		})
	}
}

// TestRoutePrefixConditionZeroAlloc verifies that the registered inline prefix
// condition compiles on RouteConditions and allocates nothing per route check.
//
// VALIDATES: policy.PrefixCondition is wired into RouteConditions with exact
// matching and zero per-route heap allocations.
// PREVENTS: Hot-path allocations in Loc-RIB/redistribute inline prefix checks.
func TestRoutePrefixConditionZeroAlloc(t *testing.T) {
	compiled, err := policy.CompileRouteMatch(map[string]any{
		"prefix": map[string]any{
			"0.0.0.0/0":       map[string]any{"le": "7"},
			"192.168.10.0/24": map[string]any{},
		},
	}, false, nil)
	if err != nil {
		t.Fatalf("CompileRouteMatch: %v", err)
	}

	matchRoute := ribpolicy.Route{Family: family.IPv4Unicast, Prefix: netip.MustParsePrefix("192.168.10.0/24")}
	missRoute := ribpolicy.Route{Family: family.IPv4Unicast, Prefix: netip.MustParsePrefix("192.168.10.0/25")}

	ok, err := compiled.Matches(&matchRoute)
	if err != nil || !ok {
		t.Fatalf("Matches(192.168.10.0/24) = (%v, %v), want (true, nil)", ok, err)
	}
	ok, err = compiled.Matches(&missRoute)
	if err != nil || ok {
		t.Fatalf("Matches(192.168.10.0/25) = (%v, %v), want (false, nil)", ok, err)
	}

	allocs := testing.AllocsPerRun(100, func() {
		matched, evalErr := compiled.Matches(&matchRoute)
		if evalErr != nil || !matched {
			t.Fatalf("Matches failed: %v, %v", matched, evalErr)
		}
	})
	if allocs != 0 {
		t.Fatalf("inline prefix RouteCheck allocated %.1f times per run, want 0", allocs)
	}
}
