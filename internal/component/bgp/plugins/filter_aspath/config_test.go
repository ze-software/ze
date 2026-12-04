package filter_aspath

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/configorder"
)

// TestParseOneASPathEntry verifies regex validation and length limits on
// pure-data as-path-list entries.
//
// VALIDATES: Invalid regexes and overly long regexes are refused at parse time.
// PREVENTS: Silent acceptance of malformed or unbounded AS-path regexes.
func TestParseOneASPathEntry(t *testing.T) {
	tests := []struct {
		name      string
		regex     string
		wantErr   bool
		errSubstr string
	}{
		{
			name:  "valid_regex",
			regex: `^65001$`,
		},
		{
			name:      "empty_regex",
			regex:     "",
			wantErr:   true,
			errSubstr: "missing regex",
		},
		{
			name:      "invalid_regex_syntax",
			regex:     `[invalid`,
			wantErr:   true,
			errSubstr: "invalid regex",
		},
		{
			name:      "regex_too_long",
			regex:     strings.Repeat("a", maxRegexLen+1),
			wantErr:   true,
			errSubstr: "exceeds maximum length",
		},
		{
			name:  "regex_at_max_length",
			regex: strings.Repeat("a", maxRegexLen),
		},
		{
			name:  "complex_regex",
			regex: `^\d+ \d+ \d+$`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseOneASPathEntry("test-list", tt.regex)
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
			if got.regex == nil {
				t.Error("regex is nil after successful parse")
			}
		})
	}
}

// TestParseAsPathLists_MapForm verifies map-form pure-data as-path-list parsing.
//
// VALIDATES: parseAsPathLists recovers the regex from the list key when the
// inner entry body is empty.
// PREVENTS: Failing to parse pure-data map-form entries without action leaves.
func TestParseAsPathLists_MapForm(t *testing.T) {
	policyCfg := map[string]any{
		"as-path-list": map[string]any{
			"PEERS-ONLY": map[string]any{
				"name": "PEERS-ONLY",
				"entry": map[string]any{
					`^\d+$`: map[string]any{},
				},
			},
		},
	}

	lists, err := parseAsPathLists(policyCfg)
	if err != nil {
		t.Fatalf("parseAsPathLists: %v", err)
	}
	peers, ok := lists["PEERS-ONLY"]
	if !ok {
		t.Fatal("PEERS-ONLY list missing")
	}
	if len(peers.entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(peers.entries))
	}
	if !peers.Matches("65001") {
		t.Error("regex should match single ASN")
	}
	if peers.Matches("65001 65002") {
		t.Error("regex should not match two ASNs")
	}
}

// TestParseAsPathLists_ListForm_OrderPreserved verifies slice-form entries
// preserve declaration order.
//
// VALIDATES: Slice-form pure-data as-path-list entries parse in order.
// PREVENTS: Reordering or dropping slice-form entries.
func TestParseAsPathLists_ListForm_OrderPreserved(t *testing.T) {
	policyCfg := map[string]any{
		"as-path-list": map[string]any{
			"ORDERED": map[string]any{
				"name": "ORDERED",
				"entry": []any{
					map[string]any{"regex": `^65001$`},
					map[string]any{"regex": `^65002$`},
				},
			},
		},
	}

	lists, err := parseAsPathLists(policyCfg)
	if err != nil {
		t.Fatalf("parseAsPathLists: %v", err)
	}
	ordered := lists["ORDERED"]
	if len(ordered.entries) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(ordered.entries))
	}
	if ordered.entries[0].regex.String() != `^65001$` || ordered.entries[1].regex.String() != `^65002$` {
		t.Errorf("order lost: got %q, %q", ordered.entries[0].regex.String(), ordered.entries[1].regex.String())
	}
}

// TestParseAsPathLists_MultiEntryMapFormRejected verifies that a multi-entry
// ordered-by-user list delivered without order metadata is refused.
//
// VALIDATES: Missing configorder metadata is refused loudly.
// PREVENTS: Arbitrary map iteration order on ordered-by-user YANG lists.
func TestParseAsPathLists_MultiEntryMapFormRejected(t *testing.T) {
	policyCfg := map[string]any{
		"as-path-list": map[string]any{
			"MULTI": map[string]any{
				"name": "MULTI",
				"entry": map[string]any{
					`^65001$`: map[string]any{},
					`^65002$`: map[string]any{},
				},
			},
		},
	}

	_, err := parseAsPathLists(policyCfg)
	if err == nil {
		t.Fatal("expected error for multi-entry map form, got nil")
	}
	if !strings.Contains(err.Error(), "no order") {
		t.Errorf("error %q does not say the order was missing", err.Error())
	}
}

// TestParseAsPathLists_NameTooLong verifies as-path-list name length bounds.
//
// VALIDATES: Names exceeding maxNameLen are refused.
// PREVENTS: Unbounded list names in config.
func TestParseAsPathLists_NameTooLong(t *testing.T) {
	longName := strings.Repeat("x", maxNameLen+1)
	policyCfg := map[string]any{
		"as-path-list": map[string]any{
			longName: map[string]any{
				"entry": map[string]any{
					`^65001$`: map[string]any{},
				},
			},
		},
	}

	_, err := parseAsPathLists(policyCfg)
	if err == nil {
		t.Fatal("expected error for long name, got nil")
	}
	if !strings.Contains(err.Error(), "exceeds maximum length") {
		t.Errorf("error %q does not mention length", err.Error())
	}
}

// TestParseAsPathLists_NoPolicyBlock verifies an empty policy block does not error.
//
// VALIDATES: Absent as-path-list block yields an empty map and nil error.
// PREVENTS: Spurious parse errors when no as-path-lists are configured.
func TestParseAsPathLists_NoPolicyBlock(t *testing.T) {
	policyCfg := map[string]any{}
	lists, err := parseAsPathLists(policyCfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(lists) != 0 {
		t.Errorf("expected empty map, got %d entries", len(lists))
	}
}

// TestParseAsPathListsTwoEntriesInNonLexicalOrder verifies that two entries
// load in the delivered operator order rather than lexical map key order.
//
// VALIDATES: configorder preserves operator entry order on multi-entry lists.
// PREVENTS: Silent key sorting replacing the operator's order.
func TestParseAsPathListsTwoEntriesInNonLexicalOrder(t *testing.T) {
	list := func(order []string) map[string]any {
		return map[string]any{
			"as-path-list": map[string]any{
				"ORDERED": map[string]any{
					"name": "ORDERED",
					"entry": map[string]any{
						`^65001`: map[string]any{},
						`^`:      map[string]any{},
					},
					configorder.OrderKey("entry"): order,
				},
			},
		}
	}

	for _, tc := range []struct {
		name  string
		order []string
	}{
		{"specific entry written first", []string{`^65001`, `^`}},
		{"catch-all written first", []string{`^`, `^65001`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lists, err := parseAsPathLists(list(tc.order))
			if err != nil {
				t.Fatalf("parseAsPathLists: %v", err)
			}
			ordered, ok := lists["ORDERED"]
			if !ok {
				t.Fatal("ORDERED list missing")
			}
			if len(ordered.entries) != 2 {
				t.Fatalf("got %d entries, want 2", len(ordered.entries))
			}
			if got := ordered.entries[0].regex.String(); got != tc.order[0] {
				t.Errorf("first entry regex is %q, want %q", got, tc.order[0])
			}
		})
	}
}
