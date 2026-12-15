package filter_prefix

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/configorder"
	"github.com/ze-software/ze/internal/core/policygroup"
)

// TestParseOneEntry verifies named pure-data prefix-list entry parsing,
// exact-match-by-default ge/le semantics, and all IPv4/IPv6 boundary checks.
//
// VALIDATES: Omitted ge/le defaults to exact prefix length; ge alone defaults
// le to 32 (IPv4) / 128 (IPv6); le alone defaults ge to prefix length; missing
// prefix, invalid CIDR, ge < bits, le < bits, ge > le, and bounds exceeding
// family max are rejected.
// PREVENTS: Silent default substitution to /32 or /128 when le is omitted, or
// acceptance of invalid prefix bounds.
func TestParseOneEntry(t *testing.T) {
	tests := []struct {
		name      string
		entryName string
		in        map[string]any
		wantGE    uint8
		wantLE    uint8
		wantErr   bool
		errSubstr string
	}{
		{
			name:      "ipv4_exact_default",
			entryName: "exact-10",
			in:        map[string]any{"prefix": "10.0.0.0/8"},
			wantGE:    8,
			wantLE:    8,
		},
		{
			name:      "ipv6_exact_default",
			entryName: "exact-v6",
			in:        map[string]any{"prefix": "2001:db8::/32"},
			wantGE:    32,
			wantLE:    32,
		},
		{
			name:      "ipv4_ge_only_defaults_le_32",
			entryName: "ge-only-v4",
			in:        map[string]any{"prefix": "0.0.0.0/0", "ge": "25"},
			wantGE:    25,
			wantLE:    32,
		},
		{
			name:      "ipv6_ge_only_defaults_le_128",
			entryName: "ge-only-v6",
			in:        map[string]any{"prefix": "2001:db8::/32", "ge": "48"},
			wantGE:    48,
			wantLE:    128,
		},
		{
			name:      "ipv4_le_only_defaults_ge_bits",
			entryName: "le-only-v4",
			in:        map[string]any{"prefix": "0.0.0.0/0", "le": "7"},
			wantGE:    0,
			wantLE:    7,
		},
		{
			name:      "ipv6_le_only_defaults_ge_bits",
			entryName: "le-only-v6",
			in:        map[string]any{"prefix": "2001:db8::/32", "le": "48"},
			wantGE:    32,
			wantLE:    48,
		},
		{
			name:      "explicit_ge_le_float64",
			entryName: "range-v4",
			in:        map[string]any{"prefix": "10.0.0.0/8", "ge": float64(16), "le": float64(24)},
			wantGE:    16,
			wantLE:    24,
		},
		{
			name:      "string_numeric_ge_le",
			entryName: "range-str",
			in:        map[string]any{"prefix": "10.0.0.0/8", "ge": "16", "le": "24"},
			wantGE:    16,
			wantLE:    24,
		},
		{
			name:      "missing_entry_name",
			entryName: "",
			in:        map[string]any{"prefix": "10.0.0.0/8"},
			wantErr:   true,
			errSubstr: "missing name",
		},
		{
			name:      "missing_prefix",
			entryName: "no-pfx",
			in:        map[string]any{"ge": float64(8)},
			wantErr:   true,
			errSubstr: "missing prefix",
		},
		{
			name:      "ge_below_bits_ipv4",
			entryName: "bad-ge-v4",
			in:        map[string]any{"prefix": "10.0.0.0/8", "ge": "7"},
			wantErr:   true,
			errSubstr: "less than prefix length /8",
		},
		{
			name:      "ge_below_bits_ipv6",
			entryName: "bad-ge-v6",
			in:        map[string]any{"prefix": "2001:db8::/32", "ge": "31"},
			wantErr:   true,
			errSubstr: "less than prefix length /32",
		},
		{
			name:      "ge_gt_le_invalid",
			entryName: "inverted",
			in:        map[string]any{"prefix": "10.0.0.0/8", "ge": float64(24), "le": float64(16)},
			wantErr:   true,
			errSubstr: "ge 24 > le 16",
		},
		{
			name:      "ge_exceeds_ipv4_max",
			entryName: "over-ge-v4",
			in:        map[string]any{"prefix": "10.0.0.0/8", "ge": float64(33)},
			wantErr:   true,
			errSubstr: "exceeds family max 32",
		},
		{
			name:      "le_exceeds_ipv4_max",
			entryName: "over-le-v4",
			in:        map[string]any{"prefix": "10.0.0.0/8", "le": float64(33)},
			wantErr:   true,
			errSubstr: "exceeds family max 32",
		},
		{
			name:      "ge_exceeds_ipv6_max",
			entryName: "over-ge-v6",
			in:        map[string]any{"prefix": "2001:db8::/32", "ge": float64(129)},
			wantErr:   true,
			errSubstr: "exceeds family max 128",
		},
		{
			name:      "le_exceeds_ipv6_max",
			entryName: "over-le-v6",
			in:        map[string]any{"prefix": "2001:db8::/32", "le": float64(129)},
			wantErr:   true,
			errSubstr: "exceeds family max 128",
		},
		{
			name:      "ge_max_boundary_ipv4",
			entryName: "max-v4",
			in:        map[string]any{"prefix": "10.0.0.0/8", "ge": float64(32), "le": float64(32)},
			wantGE:    32,
			wantLE:    32,
		},
		{
			name:      "le_max_boundary_ipv6",
			entryName: "max-v6",
			in:        map[string]any{"prefix": "2001:db8::/32", "ge": float64(32), "le": float64(128)},
			wantGE:    32,
			wantLE:    128,
		},
		{
			name:      "invalid_prefix",
			entryName: "bad-cidr",
			in:        map[string]any{"prefix": "not-a-cidr"},
			wantErr:   true,
			errSubstr: "invalid prefix",
		},
		{
			name:      "bare_host_ipv4_normalized",
			entryName: "host-v4",
			in:        map[string]any{"prefix": "192.0.2.7"},
			wantGE:    32,
			wantLE:    32,
		},
		{
			name:      "bare_host_ipv6_normalized",
			entryName: "host-v6",
			in:        map[string]any{"prefix": "2001:db8::7"},
			wantGE:    128,
			wantLE:    128,
		},
		{
			name:      "host_bits_ipv4_refused",
			entryName: "dirty-v4",
			in:        map[string]any{"prefix": "198.51.100.7/24"},
			wantErr:   true,
			errSubstr: "has host bits set",
		},
		{
			name:      "host_bits_ipv6_refused",
			entryName: "dirty-v6",
			in:        map[string]any{"prefix": "2001:db8::7/64"},
			wantErr:   true,
			errSubstr: "has host bits set",
		},
		{
			name:      "ge_eq_le_zero_on_default",
			entryName: "zero-bounds",
			in:        map[string]any{"prefix": "0.0.0.0/0", "ge": "0", "le": "0"},
			wantGE:    0,
			wantLE:    0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseOneEntry("test-list", tt.entryName, tt.in, policygroup.Lookup{})
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil", tt.errSubstr)
				}
				if tt.errSubstr != "" && !strings.Contains(err.Error(), tt.errSubstr) {
					t.Errorf("error %q does not contain %q", err.Error(), tt.errSubstr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(got) != 1 {
				t.Fatalf("got %d entries, want 1", len(got))
			}
			if got[0].Ge != tt.wantGE {
				t.Errorf("ge = %d, want %d", got[0].Ge, tt.wantGE)
			}
			if got[0].Le != tt.wantLE {
				t.Errorf("le = %d, want %d", got[0].Le, tt.wantLE)
			}
		})
	}
}

// TestParsePrefixLists_MapForm verifies map-form named prefix-list parsing.
//
// VALIDATES: parsePrefixLists reads named entries with explicit prefix leaves.
// PREVENTS: Treating the entry name key as the CIDR prefix.
func TestParsePrefixLists_MapForm(t *testing.T) {
	policyCfg := map[string]any{
		"prefix-list": map[string]any{
			"CUSTOMERS": map[string]any{
				"name": "CUSTOMERS",
				"entry": map[string]any{
					"corp-net": map[string]any{
						"prefix": "10.0.0.0/8",
						"ge":     float64(16),
						"le":     float64(24),
					},
				},
			},
		},
	}

	lists, err := parsePrefixLists(policyCfg)
	if err != nil {
		t.Fatalf("parsePrefixLists: %v", err)
	}
	cust, ok := lists["CUSTOMERS"]
	if !ok {
		t.Fatal("CUSTOMERS list missing")
	}
	if len(cust.entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(cust.entries))
	}
	e := cust.entries[0]
	want := netip.MustParsePrefix("10.0.0.0/8")
	if e.Prefix != want {
		t.Errorf("prefix = %v, want %v", e.Prefix, want)
	}
	if e.Ge != 16 || e.Le != 24 {
		t.Errorf("ge=%d le=%d, want 16/24", e.Ge, e.Le)
	}
}

// TestParseConfig_StringValuedDelivery drives parsePrefixLists with the
// JSON-string leaf values the plugin config framework delivers ("16", "24").
//
// VALIDATES: String-encoded ge/le bounds parse identically to numeric ones.
// PREVENTS: Silent fallback to defaults when YANG leaves arrive as strings.
func TestParseConfig_StringValuedDelivery(t *testing.T) {
	policyCfg := map[string]any{
		"prefix-list": map[string]any{
			"L": map[string]any{
				"entry": map[string]any{
					"e1": map[string]any{"prefix": "10.0.0.0/8", "ge": "16", "le": "24"},
				},
			},
		},
	}
	lists, err := parsePrefixLists(policyCfg)
	if err != nil {
		t.Fatalf("parsePrefixLists: %v", err)
	}
	pl, ok := lists["L"]
	if !ok {
		t.Fatalf("prefix-list L missing; got %v", lists)
	}
	if len(pl.entries) != 1 {
		t.Fatalf("got %d entries, want 1", len(pl.entries))
	}
	e := pl.entries[0]
	if e.Ge != 16 {
		t.Errorf("ge = %d, want 16 (string-valued)", e.Ge)
	}
	if e.Le != 24 {
		t.Errorf("le = %d, want 24 (string-valued)", e.Le)
	}
}

// TestParsePrefixLists_ListForm_OrderPreserved verifies slice-form named
// entries preserve user order and allow two ranges on the same base CIDR.
//
// VALIDATES: Two named entries on 0.0.0.0/0 coexist in declared order.
// PREVENTS: Collisions between entries sharing a base prefix.
func TestParsePrefixLists_ListForm_OrderPreserved(t *testing.T) {
	policyCfg := map[string]any{
		"prefix-list": map[string]any{
			"BAD-LENGTH": map[string]any{
				"name": "BAD-LENGTH",
				"entry": []any{
					map[string]any{"name": "too-big", "prefix": "0.0.0.0/0", "le": float64(7)},
					map[string]any{"name": "too-small", "prefix": "0.0.0.0/0", "ge": float64(25)},
				},
			},
		},
	}

	lists, err := parsePrefixLists(policyCfg)
	if err != nil {
		t.Fatalf("parsePrefixLists: %v", err)
	}
	ordered := lists["BAD-LENGTH"]
	if len(ordered.entries) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(ordered.entries))
	}
	if ordered.entries[0].Le != 7 || ordered.entries[1].Ge != 25 {
		t.Errorf("order lost: got %+v, %+v", ordered.entries[0], ordered.entries[1])
	}
}

// TestParsePrefixLists_MultiEntryMapFormRejected verifies that a multi-entry
// ordered-by-user list delivered without order metadata is refused.
//
// VALIDATES: Missing configorder metadata is refused loudly.
// PREVENTS: Arbitrary map iteration order on ordered-by-user YANG lists.
func TestParsePrefixLists_MultiEntryMapFormRejected(t *testing.T) {
	policyCfg := map[string]any{
		"prefix-list": map[string]any{
			"MULTI": map[string]any{
				"name": "MULTI",
				"entry": map[string]any{
					"e1": map[string]any{"prefix": "10.0.0.0/8"},
					"e2": map[string]any{"prefix": "192.168.0.0/16"},
				},
			},
		},
	}

	_, err := parsePrefixLists(policyCfg)
	if err == nil {
		t.Fatal("expected error for multi-entry map form, got nil")
	}
	if !strings.Contains(err.Error(), "no order") {
		t.Errorf("error %q does not say the order was missing", err.Error())
	}
	if !strings.Contains(err.Error(), "MULTI") {
		t.Errorf("error %q does not name the offending prefix-list", err.Error())
	}
}

// TestParsePrefixListsTwoEntriesInNonLexicalOrder verifies that two named
// entries sharing base 0.0.0.0/0 load in the delivered operator order and match
// both ranges while excluding middle lengths.
//
// VALIDATES: Multiple length ranges on 0.0.0.0/0 coexist in one prefix-list
// and preserve configorder entry sequence.
// PREVENTS: Key collisions or silent reordering of ordered-by-user entries.
func TestParsePrefixListsTwoEntriesInNonLexicalOrder(t *testing.T) {
	list := func(order []string) map[string]any {
		return map[string]any{
			"prefix-list": map[string]any{
				"BAD-LEN": map[string]any{
					"name": "BAD-LEN",
					"entry": map[string]any{
						"too-small": map[string]any{"prefix": "0.0.0.0/0", "ge": "25"},
						"too-big":   map[string]any{"prefix": "0.0.0.0/0", "le": "7"},
					},
					configorder.OrderKey("entry"): order,
				},
			},
		}
	}

	for _, tc := range []struct {
		name    string
		order   []string
		wantGe0 uint8
		wantLe0 uint8
	}{
		{"too-small written first", []string{"too-small", "too-big"}, 25, 32},
		{"too-big written first", []string{"too-big", "too-small"}, 0, 7},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lists, err := parsePrefixLists(list(tc.order))
			if err != nil {
				t.Fatalf("parsePrefixLists: %v", err)
			}
			pl := lists["BAD-LEN"]
			if len(pl.entries) != 2 {
				t.Fatalf("got %d entries, want 2", len(pl.entries))
			}
			if pl.entries[0].Ge != tc.wantGe0 || pl.entries[0].Le != tc.wantLe0 {
				t.Errorf("first entry bounds = [%d, %d], want [%d, %d]",
					pl.entries[0].Ge, pl.entries[0].Le, tc.wantGe0, tc.wantLe0)
			}
			if !pl.Matches(netip.MustParsePrefix("0.0.0.0/0")) {
				t.Error("0.0.0.0/0 should match too-big")
			}
			if pl.Matches(netip.MustParsePrefix("10.0.0.0/8")) {
				t.Error("10.0.0.0/8 should not match BAD-LEN")
			}
			if !pl.Matches(netip.MustParsePrefix("192.0.2.0/25")) {
				t.Error("192.0.2.0/25 should match too-small")
			}
		})
	}
}

// TestPrefixListEntryGroupBounds verifies AC-1, AC-2, AC-14, AC-16, AC-17 for
// named prefix-list entries referencing address groups: shared bounds across
// both families, exact match with omitted bounds, nobody/EmptyComplements
// preserving other entries, sole empty group refusal even beside another entry,
// reversed ge > le refusal on none/nobody, and Chain.SameDecisions sensitivity
// to policy-only address-group edits.
//
// VALIDATES: Named prefix-list entry expansion via policygroup.ResolveStatic.
// PREVENTS: Dropping a family, accepting sole empty @standby beside another
// entry, widening on none, or missing policy-only reload detection.
func TestPrefixListEntryGroupBounds(t *testing.T) {
	t.Run("AC1_shared_le_26_both_families", func(t *testing.T) {
		policyCfg := map[string]any{
			"address-group": map[string]any{
				"customers": map[string]any{
					"cidr": []any{"203.0.113.0/24", "2001:d00::/24"},
				},
			},
			"prefix-list": map[string]any{
				"pl": map[string]any{
					"entry": map[string]any{
						"10": map[string]any{"prefix": "@customers", "le": "26"},
					},
				},
			},
		}
		lists, err := parsePrefixLists(policyCfg)
		if err != nil {
			t.Fatalf("parsePrefixLists: %v", err)
		}
		pl := lists["pl"]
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
		} {
			if got := pl.Matches(netip.MustParsePrefix(tc.pfx)); got != tc.want {
				t.Errorf("pl.Matches(%s) = %v, want %v", tc.pfx, got, tc.want)
			}
		}
	})

	t.Run("AC2_omitted_bounds_exact_match_24_and_48", func(t *testing.T) {
		policyCfg := map[string]any{
			"address-group": map[string]any{
				"customers": map[string]any{
					"cidr": []any{"203.0.113.0/24", "2001:db8:c::/48"},
				},
			},
			"prefix-list": map[string]any{
				"pl": map[string]any{
					"entry": map[string]any{
						"10": map[string]any{"prefix": "@customers"},
					},
				},
			},
		}
		lists, err := parsePrefixLists(policyCfg)
		if err != nil {
			t.Fatalf("parsePrefixLists: %v", err)
		}
		pl := lists["pl"]
		for _, tc := range []struct {
			pfx  string
			want bool
		}{
			{"203.0.113.0/24", true},
			{"203.0.113.0/25", false},
			{"2001:db8:c::/48", true},
			{"2001:db8:c::/49", false},
		} {
			if got := pl.Matches(netip.MustParsePrefix(tc.pfx)); got != tc.want {
				t.Errorf("pl.Matches(%s) = %v, want %v", tc.pfx, got, tc.want)
			}
		}
	})

	t.Run("AC16_sole_empty_entry_refused_even_beside_valid_entry", func(t *testing.T) {
		policyCfg := map[string]any{
			"address-group": map[string]any{
				"standby": map[string]any{},
			},
			"prefix-list": map[string]any{
				"pl": map[string]any{
					"entry": []any{
						map[string]any{"name": "10", "prefix": "@standby"},
						map[string]any{"name": "20", "prefix": "10.0.0.0/8"},
					},
				},
			},
		}
		if _, err := parsePrefixLists(policyCfg); err == nil || !strings.Contains(err.Error(), "@standby") {
			t.Fatalf("sole empty @standby beside valid entry = %v, want refusal naming @standby", err)
		}
	})

	t.Run("AC17_none_and_quarantine_preserve_other_entries_and_refuse_reversed_bounds", func(t *testing.T) {
		policyCfg := map[string]any{
			"address-group": map[string]any{
				"quarantine": map[string]any{"cidr": []any{"none"}},
			},
			"prefix-list": map[string]any{
				"pl": map[string]any{
					"entry": []any{
						map[string]any{"name": "10", "prefix": "none"},
						map[string]any{"name": "20", "prefix": "@quarantine"},
						map[string]any{"name": "30", "prefix": "198.51.100.0/24"},
					},
				},
			},
		}
		lists, err := parsePrefixLists(policyCfg)
		if err != nil {
			t.Fatalf("parsePrefixLists: %v", err)
		}
		pl := lists["pl"]
		if !pl.Matches(netip.MustParsePrefix("198.51.100.0/24")) {
			t.Error("entry 30 should still match 198.51.100.0/24")
		}
		if pl.Matches(netip.MustParsePrefix("203.0.113.0/24")) {
			t.Error("none/@quarantine entries must not match 203.0.113.0/24")
		}

		// Reversed ge > le MUST fail even on literal none or @quarantine.
		for _, pfx := range []string{"none", "@quarantine"} {
			badCfg := map[string]any{
				"address-group": map[string]any{
					"quarantine": map[string]any{"cidr": []any{"none"}},
				},
				"prefix-list": map[string]any{
					"pl": map[string]any{
						"entry": map[string]any{
							"10": map[string]any{"prefix": pfx, "ge": "24", "le": "16"},
						},
					},
				},
			}
			if _, err := parsePrefixLists(badCfg); err == nil || !strings.Contains(err.Error(), "ge 24 > le 16") {
				t.Fatalf("reversed bounds on %s = %v, want ge 24 > le 16", pfx, err)
			}
		}
	})

	t.Run("AC14_policy_only_group_edit_flips_chain_SameDecisions", func(t *testing.T) {
		build := func(cidr string) *policychain.Chain {
			t.Helper()
			reg, err := policy.NewRegistry(policy.Instance{
				Name: "S",
				Type: policy.StatementFilterType,
				Config: map[string]any{
					"default": "deny",
					"rule": map[string]any{
						"r1": map[string]any{
							"when":   map[string]any{filterTypeName: "pl"},
							"action": "accept",
						},
					},
				},
			})
			if err != nil {
				t.Fatalf("NewRegistry: %v", err)
			}
			reg.AddData(filterTypeName, "pl", map[string]any{
				"entry": map[string]any{
					"10": map[string]any{"prefix": "@customers", "le": "26"},
				},
			})
			reg.AddData("address-group", "customers", map[string]any{
				"cidr": []any{cidr},
			})
			chain, err := policychain.Compile(testAttachmentBGP, reg, []policychain.Member{{Name: "S"}}, policy.FinalReject, policychain.Bases{})
			if err != nil {
				t.Fatalf("Compile: %v", err)
			}
			return chain
		}

		before := build("203.0.113.0/24")
		same := build("203.0.113.0/24")
		after := build("198.51.100.0/24")
		if !before.SameDecisions(same) {
			t.Error("unchanged address-group must keep SameDecisions true")
		}
		if before.SameDecisions(after) {
			t.Error("policy-only edit of @customers referenced via prefix-list must flip SameDecisions false")
		}
	})
}

// TestPrefixListEntryGroupUnmeetableBound verifies AC-3: unmeetable bounds on a
// mixed-family or single-family @group refuse the entire entry (including on an
// unattached prefix-list via config.ValidateCustomSections) and identify the
// entry path, group, offending member, bound, and valid repairs.
//
// VALIDATES: AC-3 unmeetable bound refusal on parsePrefixLists and unattached
// original-tree validation.
// PREVENTS: Silently clamping bounds, discarding a family, or deferring
// validation until a prefix-list is attached.
func TestPrefixListEntryGroupUnmeetableBound(t *testing.T) {
	cases := []struct {
		name      string
		groupCIDR string
		bound     string
		want      []string
	}{
		{
			name:      "le_26_with_v6_48",
			groupCIDR: "203.0.113.0/24 2001:db8:c::/48",
			bound:     "le 26;",
			want: []string{
				"policy prefix-list pl entry 10",
				"@customers",
				"2001:db8:c::/48",
				"le 26",
				"exact matches",
				"raise le to at least 48",
				"separate groups",
			},
		},
		{
			name:      "ge_48_with_v4_24",
			groupCIDR: "203.0.113.0/24 2001:db8:c::/48",
			bound:     "ge 48;",
			want: []string{
				"policy prefix-list pl entry 10",
				"@customers",
				"203.0.113.0/24",
				"ge 48",
				"exact matches",
				"separate IPv4 and IPv6 groups",
			},
		},
		{
			name:      "le_16_with_v4_24",
			groupCIDR: "203.0.113.0/24",
			bound:     "le 16;",
			want: []string{
				"policy prefix-list pl entry 10",
				"@customers",
				"203.0.113.0/24",
				"le 16",
				"exact matches",
				"raise le to at least 24",
				"separate groups",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfgText := "policy { address-group customers { cidr [ " + tc.groupCIDR + " ]; } prefix-list pl { entry 10 { prefix @customers; " + tc.bound + " } } }"
			tree, err := config.ParseTreeWithYANG(cfgText, nil)
			if err != nil {
				t.Fatalf("ParseTreeWithYANG: %v", err)
			}
			_, valErr := config.ValidateCustomSections(tree)
			if valErr == nil {
				t.Fatal("ValidateCustomSections succeeded on unattached invalid prefix-list, want refusal")
			}
			for _, substr := range tc.want {
				if !strings.Contains(valErr.Error(), substr) {
					t.Errorf("error %q missing %q", valErr.Error(), substr)
				}
			}
		})
	}
}

// TestPrefixListInvertedGroupBounds verifies AC-3 and AC-17 for prefix-list
// entries naming an inverted address group (`invert yes`), including complement
// prefix bound refusal and EmptyComplements.
//
// VALIDATES: Complement prefixes from invert yes are validated against ge/le,
// le 24 on inverted /32 is refused naming the entry, group, complement prefix,
// and repairs, and EmptyComplements matches nothing while refusing ge > le.
// PREVENTS: Skipping bound validation on complement prefixes or failing open on
// EmptyComplements.
func TestPrefixListInvertedGroupBounds(t *testing.T) {
	// Inverted /32 with le 24 must fail on complement /32 prefix, even when unattached.
	badCfg := `policy {
		address-group inv { cidr [ 192.0.2.1/32 ]; invert yes; }
		prefix-list pl {
			entry 10 { prefix @inv; le 24; }
		}
	}`
	tree, err := config.ParseTreeWithYANG(badCfg, nil)
	if err != nil {
		t.Fatalf("ParseTreeWithYANG: %v", err)
	}
	_, valErr := config.ValidateCustomSections(tree)
	if valErr == nil {
		t.Fatal("inverted /32 with le 24 succeeded, want refusal")
	}
	for _, substr := range []string{"policy prefix-list pl entry 10", "@inv", "complement prefix", "/32", "le 24", "raise le to at least 32"} {
		if !strings.Contains(valErr.Error(), substr) {
			t.Errorf("error %q missing %q", valErr.Error(), substr)
		}
	}

	// Inverted /24 with le 24 succeeds and matches outside 192.0.2.0/24.
	policyCfg := map[string]any{
		"address-group": map[string]any{
			"inv":        map[string]any{"cidr": []any{"192.0.2.0/24"}, "invert": "yes"},
			"empty-full": map[string]any{"cidr": []any{"0.0.0.0/0"}, "invert": "yes"},
		},
		"prefix-list": map[string]any{
			"outside": map[string]any{
				"entry": map[string]any{
					"10": map[string]any{"prefix": "@inv", "le": "24"},
				},
			},
			"nobody": map[string]any{
				"entry": map[string]any{
					"10": map[string]any{"prefix": "@empty-full", "le": "24"},
				},
			},
		},
	}
	lists, err := parsePrefixLists(policyCfg)
	if err != nil {
		t.Fatalf("parsePrefixLists: %v", err)
	}
	if lists["outside"].Matches(netip.MustParsePrefix("192.0.2.0/24")) {
		t.Error("inverted 192.0.2.0/24 must not match 192.0.2.0/24")
	}
	if !lists["outside"].Matches(netip.MustParsePrefix("198.51.100.0/24")) {
		t.Error("inverted 192.0.2.0/24 should match 198.51.100.0/24")
	}
	if lists["nobody"].Matches(netip.MustParsePrefix("10.0.0.0/24")) {
		t.Error("EmptyComplements prefix-list must match nothing")
	}

	// EmptyComplements with reversed ge > le must still be refused.
	reversedEmpty := `policy {
		address-group empty-full { cidr [ 0.0.0.0/0 ]; invert yes; }
		prefix-list pl {
			entry 10 { prefix @empty-full; ge 24; le 16; }
		}
	}`
	revTree, err := config.ParseTreeWithYANG(reversedEmpty, nil)
	if err != nil {
		t.Fatalf("ParseTreeWithYANG reversedEmpty: %v", err)
	}
	if _, valErr := config.ValidateCustomSections(revTree); valErr == nil || !strings.Contains(valErr.Error(), "ge 24 > le 16") {
		t.Fatalf("reversed bounds on EmptyComplements = %v, want ge 24 > le 16", valErr)
	}
}
