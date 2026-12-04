package filter_prefix

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/configorder"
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
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseOneEntry("test-list", tt.entryName, tt.in)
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
			if got.Ge != tt.wantGE {
				t.Errorf("ge = %d, want %d", got.Ge, tt.wantGE)
			}
			if got.Le != tt.wantLE {
				t.Errorf("le = %d, want %d", got.Le, tt.wantLE)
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
