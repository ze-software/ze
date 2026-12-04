package filter_community_match

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/configorder"
)

// TestConfiguredCommunityMatchesAttributeValue verifies canonical community
// matching regardless of config spelling across standard, well-known, large,
// and extended communities.
//
// VALIDATES: Named, numeric, zero-padded, and raw hex community spellings match
// identical wire community values and reject different ones.
// PREVENTS: String-spelling mismatches between config and wire attributes.
func TestConfiguredCommunityMatchesAttributeValue(t *testing.T) {
	target20 := [8]byte{0, 2, 0xfd, 0xe8, 0, 0, 0, 20}
	target10 := [8]byte{0, 2, 0xfd, 0xe8, 0, 0, 0, 10}
	origin20 := [8]byte{0, 3, 0xfd, 0xe8, 0, 0, 0, 20}
	noExport := standardCommunities(0xffffff01)
	noAdvertise := standardCommunities(0xffffff02)

	for _, tc := range []struct {
		name, configured, kind string
		matching, other        []byte
	}{
		{"standard", "65001:100", "standard",
			standardCommunities(65001<<16 | 100), standardCommunities(65001<<16 | 200)},
		{"well-known name", "no-export", "", noExport, noAdvertise},
		{"numeric well-known", "65535:65281", "", noExport, noAdvertise},
		{"large decimal", "065001:00100:00200", "large",
			largeCommunity(65001, 100, 200), largeCommunity(65001, 100, 201)},
		{"route target", "target:65000:20", "extended", extendedCommunities(target20), extendedCommunities(target10)},
		{"site of origin", "origin:65000:20", "extended", extendedCommunities(origin20), extendedCommunities(target20)},
		{"raw extended hex", "0002FDE800000014", "extended", extendedCommunities(target20), extendedCommunities(target10)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entry := map[string]any{}
			if tc.kind != "" {
				entry["type"] = tc.kind
			}
			listCfg := map[string]any{"entry": map[string]any{tc.configured: entry}}
			if _, err := parseCommunityLists(map[string]any{
				"community-match": map[string]any{"SERVICE": listCfg},
			}); err != nil {
				t.Fatal(err)
			}
			if !judgeList(t, listCfg, tc.matching) {
				t.Fatalf("matching attribute rejected: %x", tc.matching)
			}
			if judgeList(t, listCfg, tc.other) {
				t.Fatalf("different attribute accepted: %x", tc.other)
			}
		})
	}
}

// TestParseOneCommunityEntryRejectsInvalidConfig verifies that malformed
// community values, unknown types, and overflows are refused at parse time.
//
// VALIDATES: Invalid community syntax, types, and lengths fail closed.
// PREVENTS: Silently ignoring unparseable community-match entries.
func TestParseOneCommunityEntryRejectsInvalidConfig(t *testing.T) {
	for _, tc := range []struct {
		name, value, kind string
	}{
		{"missing value", "", ""},
		{"invalid type", "65001:100", "bogus"},
		{"too long", strings.Repeat("x", maxCommunityLen+1), ""},
		{"standard overflow", "65536:1", "standard"},
		{"unknown name", "no-exprot", "standard"},
		{"large overflow", "1:2:4294967296", "large"},
		{"short extended hex", "0002fde8000000", "extended"},
		{"invalid extended hex", "0002fde8000000gg", "extended"},
		{"unknown extended name", "targte:65000:20", "extended"},
		{"extended overflow", "target:65000:4294967296", "extended"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entry := map[string]any{}
			if tc.kind != "" {
				entry["type"] = tc.kind
			}
			_, err := parseOneCommunityEntry("SERVICE", tc.value, entry)
			if err == nil {
				t.Fatal("invalid community match configuration accepted")
			}
		})
	}
}

// TestParseCommunityLists_ListForm_OrderPreserved verifies slice-form pure-data
// entries preserve declaration order and match any listed community.
//
// VALIDATES: Multi-entry pure-data lists match when any entry is present.
// PREVENTS: Dropping entries or failing to parse pure-data slice lists.
func TestParseCommunityLists_ListForm_OrderPreserved(t *testing.T) {
	policyCfg := map[string]any{
		"community-match": map[string]any{
			"ORDERED": map[string]any{
				"name": "ORDERED",
				"entry": []any{
					map[string]any{"community": "65001:100"},
					map[string]any{"community": "65001:200"},
				},
			},
		},
	}

	lists, err := parseCommunityLists(policyCfg)
	if err != nil {
		t.Fatalf("parseCommunityLists: %v", err)
	}
	ordered := lists["ORDERED"]
	if len(ordered.entries) != 2 {
		t.Fatalf("parsed %d entries, want 2", len(ordered.entries))
	}
	if ordered.entries[0].community != "65001:100" || ordered.entries[1].community != "65001:200" {
		t.Fatalf("order lost: got %q, %q", ordered.entries[0].community, ordered.entries[1].community)
	}
	listCfg, _ := policyCfg["community-match"].(map[string]any)["ORDERED"].(map[string]any)
	if !judgeList(t, listCfg, standardCommunities(65001<<16|100)) {
		t.Fatal("first entry did not match")
	}
	if !judgeList(t, listCfg, standardCommunities(65001<<16|200)) {
		t.Fatal("second entry did not match")
	}
	if judgeList(t, listCfg, standardCommunities(65001<<16|300)) {
		t.Fatal("unlisted community matched")
	}
}

// TestParseCommunityLists_MultiEntryMapFormRejected verifies that a multi-entry
// ordered-by-user list delivered without order metadata is refused.
//
// VALIDATES: Missing configorder metadata is refused loudly.
// PREVENTS: Arbitrary map iteration order on ordered-by-user YANG lists.
func TestParseCommunityLists_MultiEntryMapFormRejected(t *testing.T) {
	policyCfg := map[string]any{
		"community-match": map[string]any{
			"MULTI": map[string]any{
				"name": "MULTI",
				"entry": map[string]any{
					"65001:100": map[string]any{},
					"65001:200": map[string]any{},
				},
			},
		},
	}

	_, err := parseCommunityLists(policyCfg)
	if err == nil {
		t.Fatal("expected error for multi-entry map form, got nil")
	}
}

// TestParseCommunityLists_NameTooLong verifies community-match name length bounds.
//
// VALIDATES: Names exceeding maxNameLen are refused.
// PREVENTS: Unbounded list names in config.
func TestParseCommunityLists_NameTooLong(t *testing.T) {
	longName := strings.Repeat("x", maxNameLen+1)
	policyCfg := map[string]any{
		"community-match": map[string]any{
			longName: map[string]any{
				"entry": map[string]any{
					"65001:100": map[string]any{},
				},
			},
		},
	}

	_, err := parseCommunityLists(policyCfg)
	if err == nil {
		t.Fatal("expected error for long name, got nil")
	}
}

// TestParseCommunityLists_NoPolicyBlock verifies an empty policy block does not error.
//
// VALIDATES: Absent community-match block yields an empty map and nil error.
// PREVENTS: Spurious parse errors when no community-match lists are configured.
func TestParseCommunityLists_NoPolicyBlock(t *testing.T) {
	policyCfg := map[string]any{}
	lists, err := parseCommunityLists(policyCfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(lists) != 0 {
		t.Errorf("expected empty map, got %d entries", len(lists))
	}
}

// TestParseCommunityListsTwoEntriesInNonLexicalOrder verifies that two entries
// load in the delivered operator order rather than lexical map key order.
//
// VALIDATES: configorder preserves operator entry order on multi-entry lists.
// PREVENTS: Silent key sorting replacing the operator's order.
func TestParseCommunityListsTwoEntriesInNonLexicalOrder(t *testing.T) {
	list := func(order []string) map[string]any {
		return map[string]any{
			"community-match": map[string]any{
				"ORDERED": map[string]any{
					"name": "ORDERED",
					"entry": map[string]any{
						"65001:200": map[string]any{},
						"65001:100": map[string]any{},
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
		{"200 written first", []string{"65001:200", "65001:100"}},
		{"100 written first", []string{"65001:100", "65001:200"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lists, err := parseCommunityLists(list(tc.order))
			if err != nil {
				t.Fatalf("parseCommunityLists: %v", err)
			}
			ordered, ok := lists["ORDERED"]
			if !ok {
				t.Fatal("ORDERED list missing")
			}
			if len(ordered.entries) != 2 {
				t.Fatalf("got %d entries, want 2", len(ordered.entries))
			}
			if ordered.entries[0].community != tc.order[0] {
				t.Errorf("first entry = %q, want %q", ordered.entries[0].community, tc.order[0])
			}
		})
	}
}
