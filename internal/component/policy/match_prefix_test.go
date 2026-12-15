// Design: docs/guide/route-policy.md -- inline prefix condition and shared prefix-bounds matching
// Related: match_prefix.go -- ParsePrefixBounds, PrefixEntry.Matches, CompilePrefixEntries

package policy_test

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/policygroup"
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
		{"ipv4_bare_host_normalized", "192.0.2.7", nil, nil, "192.0.2.7/32", 32, 32, false, ""},
		{"ipv4_refuses_host_bits", "10.1.2.3/8", nil, nil, "", 0, 0, true, "has host bits set"},
		{"ipv4_ge_eq_le_zero_on_default", "0.0.0.0/0", "0", "0", "0.0.0.0/0", 0, 0, false, ""},
		{"ipv6_default_exact", "::/0", nil, nil, "::/0", 0, 0, false, ""},
		{"ipv6_ge_eq_le_zero_on_default", "::/0", "0", "0", "::/0", 0, 0, false, ""},
		{"ipv6_exact_default", "2001:db8::/32", nil, nil, "2001:db8::/32", 32, 32, false, ""},
		{"ipv6_host_exact", "2001:db8::1/128", nil, nil, "2001:db8::1/128", 128, 128, false, ""},
		{"ipv6_bare_host_normalized", "2001:db8::7", nil, nil, "2001:db8::7/128", 128, 128, false, ""},
		{"ipv6_refuses_host_bits", "2001:db8::7/64", nil, nil, "", 0, 0, true, "has host bits set"},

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
	}, nil)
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
			if _, err := policy.CompilePrefixEntries(tc.val, nil); err == nil {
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
	compiled, err := policy.CompileRouteWhen(map[string]any{
		"prefix": map[string]any{
			"0.0.0.0/0":       map[string]any{"le": "7"},
			"192.168.10.0/24": map[string]any{},
		},
	}, nil)
	if err != nil {
		t.Fatalf("CompileRouteWhen: %v", err)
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

func groupResolver(groups map[string]map[string]any) policy.InstanceResolver {
	return func(name, filterType string) (map[string]any, error) {
		if filterType != "address-group" {
			return nil, policygroup.UnknownGroupError("policy", name)
		}
		cfg, ok := groups[name]
		if !ok {
			return nil, policygroup.UnknownGroupError("policy", name)
		}
		return cfg, nil
	}
}

// TestCompilePrefixEntriesGroup verifies AC-1..AC-4, AC-13, AC-16, AC-17 for
// inline `when prefix` keys referencing address groups, empty placeholders,
// explicit nobody, host-bit refusals with key-preserving renames, and
// per-key bound retention.
//
// VALIDATES: @group expansion applies each key's own ge/le bounds across both
// families, unmeetable bounds reject the entire entry with exact repair advice,
// empty placeholder beside populated key contributes nothing, sole empty or
// literal none key fails, and nobody keeps the positive condition false.
// PREVENTS: Dropping a family, clamping bounds, borrowing adjacent key bounds,
// or failing open when a group resolves to nobody.
func TestCompilePrefixEntriesGroup(t *testing.T) {
	resolve := groupResolver(map[string]map[string]any{
		"customers": {
			"cidr": []any{"203.0.113.0/24", "2001:d00::/24"},
		},
		"mixed-v6-48": {
			"cidr": []any{"203.0.113.0/24", "2001:db8:c::/48"},
		},
		"v4-only": {
			"cidr": []any{"203.0.113.0/24"},
		},
		"standby":    {},
		"quarantine": {"cidr": []any{"none"}},
	})

	t.Run("mixed_family_shared_le_26_and_adjacent_key_bounds", func(t *testing.T) {
		entries, err := policy.CompilePrefixEntries(map[string]any{
			"@customers": map[string]any{"le": "26"},
			"10.0.0.0/8": map[string]any{"ge": "16", "le": "24"},
		}, resolve)
		if err != nil {
			t.Fatalf("CompilePrefixEntries: %v", err)
		}
		for _, tc := range []struct {
			pfx  string
			want bool
		}{
			{"203.0.113.0/24", true},
			{"203.0.113.0/25", true},
			{"203.0.113.64/26", true},
			{"203.0.113.0/27", false},
			{"198.51.100.0/25", false},
			{"2001:d00::/24", true},
			{"2001:d00::/25", true},
			{"2001:d00::/26", true},
			{"2001:d00::/27", false},
			{"2001:e00::/25", false},
			{"10.1.0.0/16", true},
			{"10.1.2.0/24", true},
			{"10.1.2.0/25", false},
			{"10.0.0.0/8", false},
		} {
			if got := policy.MatchesAnyPrefix(entries, netip.MustParsePrefix(tc.pfx)); got != tc.want {
				t.Errorf("MatchesAnyPrefix(%s) = %v, want %v", tc.pfx, got, tc.want)
			}
		}
	})

	t.Run("exact_match_omitted_bounds_on_mixed_24_and_48", func(t *testing.T) {
		entries, err := policy.CompilePrefixEntries([]any{
			map[string]any{"prefix": "@mixed-v6-48"},
		}, resolve)
		if err != nil {
			t.Fatalf("CompilePrefixEntries: %v", err)
		}
		for _, tc := range []struct {
			pfx  string
			want bool
		}{
			{"203.0.113.0/24", true},
			{"203.0.113.0/25", false},
			{"2001:db8:c::/48", true},
			{"2001:db8:c::/49", false},
		} {
			if got := policy.MatchesAnyPrefix(entries, netip.MustParsePrefix(tc.pfx)); got != tc.want {
				t.Errorf("MatchesAnyPrefix(%s) = %v, want %v", tc.pfx, got, tc.want)
			}
		}
	})

	t.Run("unmeetable_bounds_refused_with_context_and_repairs", func(t *testing.T) {
		for _, tc := range []struct {
			name         string
			val          any
			cfg          string
			directSubstr []string
			treeSubstr   []string
		}{
			{
				name: "le_26_on_v6_48",
				val:  map[string]any{"@mixed-v6-48": map[string]any{"le": "26"}},
				cfg: `policy {
					address-group mixed-v6-48 { cidr [ 203.0.113.0/24 2001:db8:c::/48 ]; }
					statement S { rule R { when { prefix @mixed-v6-48 { le 26; } } action accept; } }
				}`,
				directSubstr: []string{
					"when prefix @mixed-v6-48",
					"@mixed-v6-48",
					"2001:db8:c::/48",
					"le 26",
					"exact matches",
					"raise le to at least 48",
					"separate groups",
				},
				treeSubstr: []string{
					"policy statement S rule R when prefix @mixed-v6-48",
					"@mixed-v6-48",
					"2001:db8:c::/48",
					"le 26",
					"exact matches",
					"raise le to at least 48",
					"separate groups",
				},
			},
			{
				name: "ge_48_on_v4_24",
				val:  map[string]any{"@mixed-v6-48": map[string]any{"ge": "48"}},
				cfg: `policy {
					address-group mixed-v6-48 { cidr [ 203.0.113.0/24 2001:db8:c::/48 ]; }
					statement S { rule R { when { prefix @mixed-v6-48 { ge 48; } } action accept; } }
				}`,
				directSubstr: []string{
					"when prefix @mixed-v6-48",
					"@mixed-v6-48",
					"203.0.113.0/24",
					"ge 48",
					"exact matches",
					"separate IPv4 and IPv6 groups",
				},
				treeSubstr: []string{
					"policy statement S rule R when prefix @mixed-v6-48",
					"@mixed-v6-48",
					"203.0.113.0/24",
					"ge 48",
					"exact matches",
					"separate IPv4 and IPv6 groups",
				},
			},
			{
				name: "le_16_on_v4_24",
				val:  map[string]any{"@v4-only": map[string]any{"le": "16"}},
				cfg: `policy {
					address-group v4-only { cidr [ 203.0.113.0/24 ]; }
					statement S { rule R { when { prefix @v4-only { le 16; } } action accept; } }
				}`,
				directSubstr: []string{
					"when prefix @v4-only",
					"@v4-only",
					"203.0.113.0/24",
					"le 16",
					"raise le to at least 24",
				},
				treeSubstr: []string{
					"policy statement S rule R when prefix @v4-only",
					"@v4-only",
					"203.0.113.0/24",
					"le 16",
					"raise le to at least 24",
				},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, err := policy.CompilePrefixEntries(tc.val, resolve)
				if err == nil {
					t.Fatalf("CompilePrefixEntries: expected error, got nil")
				}
				for _, want := range tc.directSubstr {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("CompilePrefixEntries error %q missing %q", err.Error(), want)
					}
				}
				tree, parseErr := config.ParseTreeWithYANG(tc.cfg, nil)
				if parseErr != nil {
					t.Fatalf("ParseTreeWithYANG: %v", parseErr)
				}
				_, valErr := config.ValidateCustomSections(tree)
				if valErr == nil {
					t.Fatalf("ValidateCustomSections: expected error, got nil")
				}
				for _, want := range tc.treeSubstr {
					if !strings.Contains(valErr.Error(), want) {
						t.Errorf("ValidateCustomSections error %q missing %q", valErr.Error(), want)
					}
				}
			})
		}
	})

	t.Run("empty_placeholder_and_nobody_semantics", func(t *testing.T) {
		// Empty placeholder beside populated key succeeds; only populated matches.
		entries, err := policy.CompilePrefixEntries(map[string]any{
			"@standby":       map[string]any{"le": "24"},
			"203.0.113.0/24": map[string]any{},
		}, resolve)
		if err != nil {
			t.Fatalf("mixed empty + literal: %v", err)
		}
		if !policy.MatchesAnyPrefix(entries, netip.MustParsePrefix("203.0.113.0/24")) {
			t.Error("expected 203.0.113.0/24 to match")
		}
		if policy.MatchesAnyPrefix(entries, netip.MustParsePrefix("203.0.113.0/25")) {
			t.Error("203.0.113.0/24 must keep its exact match and not borrow @standby's le 24")
		}

		// Sole empty group fails.
		if _, err := policy.CompilePrefixEntries(map[string]any{"@standby": map[string]any{}}, resolve); err == nil {
			t.Fatal("sole empty group succeeded, want refusal")
		}

		// Literal none as a key fails.
		if _, err := policy.CompilePrefixEntries(map[string]any{"none": map[string]any{}}, resolve); err == nil || !strings.Contains(err.Error(), "cannot use none as a key") {
			t.Fatalf("literal none key = %v, want key refusal", err)
		}

		// @quarantine (cidr [ none ]) keeps positive condition present and false.
		compiled, err := policy.CompileRouteWhen(map[string]any{
			"prefix": map[string]any{"@quarantine": map[string]any{}},
		}, resolve)
		if err != nil {
			t.Fatalf("CompileRouteWhen(@quarantine): %v", err)
		}
		if !compiled.Named() {
			t.Fatal("positive condition for @quarantine must stay present, not omitted")
		}
		route := ribpolicy.Route{Family: family.IPv4Unicast, Prefix: netip.MustParsePrefix("203.0.113.0/24")}
		if matched, err := compiled.Matches(&route); err != nil || matched {
			t.Fatalf("Matches on @quarantine = (%v, %v), want (false, nil)", matched, err)
		}

		// Empty placeholder beside @quarantine succeeds and matches nothing.
		entries, err = policy.CompilePrefixEntries(map[string]any{
			"@standby":    map[string]any{},
			"@quarantine": map[string]any{},
		}, resolve)
		if err != nil {
			t.Fatalf("@standby + @quarantine: %v", err)
		}
		if len(entries) != 0 {
			t.Fatalf("expected 0 entries for @standby + @quarantine, got %d", len(entries))
		}

		// Reversed ge > le MUST still be refused on @quarantine and @standby.
		if _, err := policy.CompilePrefixEntries(map[string]any{
			"@quarantine": map[string]any{"ge": "24", "le": "16"},
		}, resolve); err == nil || !strings.Contains(err.Error(), "ge 24 > le 16") {
			t.Fatalf("reversed bounds on @quarantine = %v, want ge 24 > le 16", err)
		}
		if _, err := policy.CompilePrefixEntries(map[string]any{
			"@standby":       map[string]any{"ge": "24", "le": "16"},
			"203.0.113.0/24": map[string]any{},
		}, resolve); err == nil || !strings.Contains(err.Error(), "ge 24 > le 16") {
			t.Fatalf("reversed bounds on @standby = %v, want ge 24 > le 16", err)
		}
	})

	t.Run("host_bits_on_key_offers_rename_preserving_children", func(t *testing.T) {
		_, err := policy.CompilePrefixEntries(
			map[string]any{"198.51.100.7/24": map[string]any{"le": "26"}},
			resolve,
		)
		if err == nil {
			t.Fatal("CompilePrefixEntries: expected host bits refusal")
		}
		for _, want := range []string{"has host bits set", "rename when prefix 198.51.100.7/24 to 198.51.100.0/24"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("CompilePrefixEntries error %q missing %q", err.Error(), want)
			}
		}
		_, valErr := config.LoadConfig(`policy {
			statement S { rule R { when { prefix 198.51.100.7/24 { le 26; } } action accept; } }
		}`, "test.conf", nil)
		if valErr == nil {
			t.Fatal("LoadConfig: expected host bits refusal")
		}
		for _, want := range []string{"has host bits set", "rename policy statement S rule R when prefix 198.51.100.7/24 to 198.51.100.0/24"} {
			if !strings.Contains(valErr.Error(), want) {
				t.Errorf("LoadConfig error %q missing %q", valErr.Error(), want)
			}
		}
	})
}

// TestCompilePrefixEntriesInvertedGroupBounds verifies invert yes complement
// prefix bounds checking and EmptyComplements handling for inline `when prefix`.
//
// VALIDATES: AC-3, AC-4, AC-17 -- complement prefixes from invert yes are
// checked against ge/le, le 24 on inverted /32 is refused naming the complement
// prefix, and EmptyComplements keeps the condition false while still refusing
// reversed ge > le.
// PREVENTS: Accepting invalid bounds on complemented prefixes or failing open
// on EmptyComplements.
func TestCompilePrefixEntriesInvertedGroupBounds(t *testing.T) {
	resolve := groupResolver(map[string]map[string]any{
		"inv-host": {
			"cidr":   []any{"192.0.2.1/32"},
			"invert": "yes",
		},
		"inv-net": {
			"cidr":   []any{"192.0.2.0/24"},
			"invert": "yes",
		},
		"empty-cover": {
			"cidr":   []any{"0.0.0.0/0"},
			"invert": "yes",
		},
	})

	// Unbounded inverted /24 matches outside prefixes (with exact length of each complement prefix).
	entries, err := policy.CompilePrefixEntries(map[string]any{
		"@inv-net": map[string]any{"le": "24"},
	}, resolve)
	if err != nil {
		t.Fatalf("inverted /24 with le 24: %v", err)
	}
	if policy.MatchesAnyPrefix(entries, netip.MustParsePrefix("192.0.2.0/24")) {
		t.Error("inverted 192.0.2.0/24 must not match 192.0.2.0/24")
	}
	if !policy.MatchesAnyPrefix(entries, netip.MustParsePrefix("198.51.100.0/24")) {
		t.Error("inverted 192.0.2.0/24 should match 198.51.100.0/24")
	}

	// Inverted /32 produces complement prefixes up to /32, which exceeds le 24.
	_, err = policy.CompilePrefixEntries(
		map[string]any{"@inv-host": map[string]any{"le": "24"}},
		resolve,
	)
	if err == nil {
		t.Fatal("CompilePrefixEntries: inverted /32 with le 24 succeeded, want refusal")
	}
	for _, want := range []string{"when prefix @inv-host", "@inv-host", "complement prefix", "/32", "le 24", "raise le to at least 32"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("CompilePrefixEntries error %q missing %q", err.Error(), want)
		}
	}
	tree, parseErr := config.ParseTreeWithYANG(`policy {
		address-group inv-host { cidr [ 192.0.2.1/32 ]; invert yes; }
		statement S { rule R { when { prefix @inv-host { le 24; } } action accept; } }
	}`, nil)
	if parseErr != nil {
		t.Fatalf("ParseTreeWithYANG: %v", parseErr)
	}
	_, valErr := config.ValidateCustomSections(tree)
	if valErr == nil {
		t.Fatal("ValidateCustomSections: inverted /32 with le 24 succeeded, want refusal")
	}
	for _, want := range []string{"policy statement S rule R when prefix @inv-host", "@inv-host", "complement prefix", "/32", "le 24", "raise le to at least 32"} {
		if !strings.Contains(valErr.Error(), want) {
			t.Errorf("ValidateCustomSections error %q missing %q", valErr.Error(), want)
		}
	}

	// EmptyComplements (0.0.0.0/0 inverted) with valid bounds stays false.
	compiled, err := policy.CompileRouteWhen(map[string]any{
		"prefix": map[string]any{"@empty-cover": map[string]any{"le": "24"}},
	}, resolve)
	if err != nil {
		t.Fatalf("CompileRouteWhen(@empty-cover): %v", err)
	}
	if !compiled.Named() {
		t.Fatal("positive condition for EmptyComplements must stay present")
	}
	route := ribpolicy.Route{Family: family.IPv4Unicast, Prefix: netip.MustParsePrefix("10.0.0.0/24")}
	if matched, err := compiled.Matches(&route); err != nil || matched {
		t.Fatalf("Matches on EmptyComplements = (%v, %v), want (false, nil)", matched, err)
	}

	// EmptyComplements still refuses reversed ge > le.
	if _, err := policy.CompilePrefixEntries(map[string]any{
		"@empty-cover": map[string]any{"ge": "24", "le": "16"},
	}, resolve); err == nil || !strings.Contains(err.Error(), "ge 24 > le 16") {
		t.Fatalf("reversed bounds on EmptyComplements = %v, want ge 24 > le 16", err)
	}
}

// TestRouteNextHopGroup verifies AC-5, AC-13, AC-16, AC-17 for route-policy
// `when next-hop`, plus safe error handling in CompileRouteChain when
// address-group is absent from policyCfg.
//
// VALIDATES: @group expansion, bare-host normalization, host-bits refusal,
// nobody/EmptyComplements always-false matching, zero allocations, and no panic
// when policyCfg omits address-group.
// PREVENTS: Host-bit masking, failing open on none/EmptyComplements, or nil-map
// panics in compileRouteChain.
func TestRouteNextHopGroup(t *testing.T) {
	resolve := groupResolver(map[string]map[string]any{
		"transit":     {"cidr": []any{"192.0.2.0/28", "2001:db8:1::/64"}},
		"standby":     {},
		"quarantine":  {"cidr": []any{"none"}},
		"empty-cover": {"cidr": []any{"0.0.0.0/0"}, "invert": "yes"},
	})

	compiled, err := policy.CompileRouteWhen(map[string]any{
		"next-hop": []any{"@transit", "198.51.100.7"},
	}, resolve)
	if err != nil {
		t.Fatalf("CompileRouteWhen(next-hop): %v", err)
	}
	for _, tc := range []struct {
		name string
		nh   netip.Addr
		want bool
	}{
		{"inside_v4_group", netip.MustParseAddr("192.0.2.5"), true},
		{"outside_v4_group", netip.MustParseAddr("192.0.2.17"), false},
		{"inside_v6_group", netip.MustParseAddr("2001:db8:1::9"), true},
		{"bare_host_exact", netip.MustParseAddr("198.51.100.7"), true},
		{"bare_host_miss", netip.MustParseAddr("198.51.100.8"), false},
		{"connected_no_nh", netip.Addr{}, false},
	} {
		r := ribpolicy.Route{Family: family.IPv4Unicast, NextHop: tc.nh}
		got, evalErr := compiled.Matches(&r)
		if evalErr != nil || got != tc.want {
			t.Errorf("%s: Matches = (%v, %v), want (%v, nil)", tc.name, got, evalErr, tc.want)
		}
	}

	// Zero allocations on the hot path.
	hotRoute := ribpolicy.Route{Family: family.IPv4Unicast, NextHop: netip.MustParseAddr("192.0.2.5")}
	if allocs := testing.AllocsPerRun(100, func() {
		ok, evalErr := compiled.Matches(&hotRoute)
		if evalErr != nil || !ok {
			t.Fatalf("Matches failed: %v %v", ok, evalErr)
		}
	}); allocs != 0 {
		t.Fatalf("next-hop RouteCheck allocated %.1f times per run, want 0", allocs)
	}

	// Literal none, @quarantine, and @empty-cover keep condition present and false.
	for _, tc := range []struct {
		name string
		val  []any
	}{
		{"literal_none", []any{"none"}},
		{"nobody_group", []any{"@quarantine"}},
		{"empty_complement", []any{"@empty-cover"}},
		{"standby_plus_quarantine", []any{"@standby", "@quarantine"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, err := policy.CompileRouteWhen(map[string]any{"next-hop": tc.val}, resolve)
			if err != nil {
				t.Fatalf("compile %s: %v", tc.name, err)
			}
			if !m.Named() {
				t.Fatalf("%s: positive condition omitted", tc.name)
			}
			if matched, err := m.Matches(&hotRoute); err != nil || matched {
				t.Fatalf("%s: Matches = (%v, %v), want (false, nil)", tc.name, matched, err)
			}
		})
	}

	// Host bits and sole empty group are refused.
	for _, bad := range [][]any{
		{"198.51.100.7/24"},
		{"2001:db8::7/64"},
		{"@standby"},
		{"none", "192.0.2.0/24"},
	} {
		if _, err := policy.CompileRouteWhen(map[string]any{"next-hop": bad}, resolve); err == nil {
			t.Errorf("next-hop %v succeeded, want refusal", bad)
		}
	}

	// CompileRouteChain must return an error (never panic) when policyCfg lacks address-group.
	stmtPolicy := map[string]any{
		"statement": map[string]any{
			"S": map[string]any{
				"rule": map[string]any{
					"r1": map[string]any{
						"when":   map[string]any{"next-hop": []any{"@missing"}},
						"action": "accept",
					},
				},
			},
		},
	}
	const missingGroupAttachment = "test-next-hop-missing-group"
	policy.MustRegisterRouteAttachment("test", missingGroupAttachment, []policy.Field{policy.FieldNextHop}, nil)
	if _, err := policy.CompileRouteChain(missingGroupAttachment, []string{"S"}, policy.FinalReject, stmtPolicy); err == nil {
		t.Fatal("CompileRouteChain with missing address-group succeeded, want error")
	}
}

// TestUnattachedStatementBoundsValidated proves original-tree validation
// catches unmeetable @group bounds, inverted complement bounds, and reversed
// ge > le even on an unattached policy statement.
//
// VALIDATES: AC-3, AC-4, AC-17 at config.ValidateCustomSections for unattached
// policy statements.
// PREVENTS: Bad bounds on unattached statements passing commit or validate.
func TestUnattachedStatementBoundsValidated(t *testing.T) {
	for _, tc := range []struct {
		name      string
		cfg       string
		errSubstr string
	}{
		{
			name: "mixed_group_le_26_unattached",
			cfg: `policy {
				address-group customers { cidr [ 203.0.113.0/24 2001:db8:c::/48 ]; }
				statement unused {
					rule r1 {
						when { prefix @customers { le 26; } }
						action accept;
					}
				}
			}`,
			errSubstr: "2001:db8:c::/48",
		},
		{
			name: "inverted_group_le_24_unattached",
			cfg: `policy {
				address-group inv { cidr [ 192.0.2.1/32 ]; invert yes; }
				statement unused {
					rule r1 {
						when { prefix @inv { le 24; } }
						action accept;
					}
				}
			}`,
			errSubstr: "complement prefix",
		},
		{
			name: "reversed_bounds_on_empty_complement_unattached",
			cfg: `policy {
				address-group full { cidr [ 0.0.0.0/0 ]; invert yes; }
				statement unused {
					rule r1 {
						when { prefix @full { ge 24; le 16; } }
						action accept;
					}
				}
			}`,
			errSubstr: "ge 24 > le 16",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tree, err := config.ParseTreeWithYANG(tc.cfg, nil)
			if err != nil {
				t.Fatalf("ParseTreeWithYANG: %v", err)
			}
			_, valErr := config.ValidateCustomSections(tree)
			if valErr == nil {
				t.Fatalf("ValidateCustomSections succeeded, want error containing %q", tc.errSubstr)
			}
			if !strings.Contains(valErr.Error(), tc.errSubstr) {
				t.Errorf("error %q missing %q", valErr.Error(), tc.errSubstr)
			}
		})
	}
}
