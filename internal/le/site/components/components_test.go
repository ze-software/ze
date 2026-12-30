package components

import (
	"strings"
	"testing"
)

const catalog = `{"quarter": "2026-10-01",
 "release": [{"id": "bgp", "short": "BGP", "title": "BGP", "specs": ["later"]}],
 "after": [{"id": "fleet", "short": "Fleet", "title": "Fleet management", "note": "after", "specs": ["fleet-hub"]}],
 "closed-before-rows": {"gone": "bgp"}}`

// TestParseRefusesACatalogThatWouldMisplaceASpec parses the catalog the
// site build and the commit gate both read.
//
// VALIDATES: a valid catalog is answered; an unknown key, no release
// component, an id held twice, a spec listed twice, and a closed-before-rows
// entry naming no release component are refused, naming the file.
// PREVENTS: a catalog mistake placing a spec in a component nobody chose.
func TestParseRefusesACatalogThatWouldMisplaceASpec(t *testing.T) {
	t.Parallel()
	const name = "website/data/release-components.json"
	parsed, err := Parse(name, []byte(catalog))
	if err != nil {
		t.Fatalf("Parse refused a valid catalog: %v", err)
	}
	if parsed.KindOf("bgp") != KindRelease || parsed.KindOf("fleet") != KindAfter || parsed.KindOf("bfd") != KindUnspecified {
		t.Fatalf("KindOf answers bgp=%d fleet=%d bfd=%d", parsed.KindOf("bgp"), parsed.KindOf("fleet"), parsed.KindOf("bfd"))
	}
	if ids := parsed.AllIDs(); len(ids) != 2 || ids[0] != "bgp" || ids[1] != "fleet" {
		t.Fatalf("AllIDs = %v, want [bgp fleet]", ids)
	}
	rich, err := Parse(name, []byte(`{"quarter":"2026-10-01","release":[{"id":"bgp","short":"BGP","title":"BGP","summary":"Speaker","capabilities":["eBGP","iBGP"],"limitations":"MRAI","specs":[]}],"after":[]}`))
	if err != nil {
		t.Fatalf("Parse refused component overlay fields: %v", err)
	}
	if rich.Release[0].Summary != "Speaker" || len(rich.Release[0].Capabilities) != 2 || rich.Release[0].Limitations != "MRAI" {
		t.Fatalf("overlay fields = %+v", rich.Release[0])
	}
	for _, content := range []string{
		`{"release": [{"id": "bgp"}], "owner": "x"}`,
		`{"release": []}`,
		`{"release": [{"id": "bgp"}, {"id": "bgp"}]}`,
		`{"release": [{"id": ""}]}`,
		`{"release": [{"id": "bgp", "specs": ["a"]}], "after": [{"id": "fleet", "specs": ["a"]}]}`,
		`{"release": [{"id": "bgp"}], "after": [{"id": "fleet"}], "closed-before-rows": {"a": "fleet"}}`,
		`{"release": [{"id": "bgp", "specs": ["a"]}], "closed-before-rows": {"a": "bgp"}}`,
	} {
		if _, err := Parse(name, []byte(content)); err == nil {
			t.Errorf("Parse accepted %s", content)
		} else if !strings.Contains(err.Error(), name) {
			t.Errorf("the refusal of %s does not name %s: %v", content, name, err)
		}
	}
}

// VALIDATES: PlacementOf files a spec under plan/release/, plan/post-release/
// or plan/proposals/ in its tree, and answers no placement for a path no
// spec bucket holds.
// PREVENTS: a file that is no spec read as a proposal, which owes no row.
func TestPlacementOfFilesASpecByItsTree(t *testing.T) {
	t.Parallel()
	for file, want := range map[string]Placement{
		"plan/release/fixes/spec-a.md":            PlacementRelease,
		"plan/release/features/spec-a.md":         PlacementRelease,
		"plan/post-release/features/spec-a.md":    PlacementPostRelease,
		"plan/post-release/engineering/spec-a.md": PlacementPostRelease,
		"plan/proposals/spec-a.md":                PlacementProposal,
		"plan/x/spec-a.md":                        PlacementUnspecified,
		"plan/release/fixes/notes.md":             PlacementUnspecified,
	} {
		if got := PlacementOf(file); got != want {
			t.Errorf("PlacementOf(%s) = %d, want %d", file, got, want)
		}
	}
}

// TestDeclaredIsTheOneRuleOfWhereAComponentIsDeclared walks every case of
// Declared.
//
// VALIDATES: a release spec answers the release id of its one row and is
// refused with no row, an empty, repeated, unknown or after-release row; a
// post-release spec answers the id of its one row, a release component or
// one after the release, and is refused with no row (a list naming it
// included), an empty, repeated or unknown row, or a row and a list; a
// proposal answers its row or its list, or no component, and is refused when
// declared by both; a path in no tree the rule covers is refused. Each
// refusal names the spec, and the fix of a post-release spec offers every id.
// PREVENTS: the commit gate and the site build placing a spec differently,
// and a post-release spec landing without the component the next release's
// objective counts it in.
func TestDeclaredIsTheOneRuleOfWhereAComponentIsDeclared(t *testing.T) {
	t.Parallel()
	parsed, err := Parse("catalog", []byte(catalog))
	if err != nil {
		t.Fatal(err)
	}
	const (
		release  = "plan/release/fixes/spec-"
		post     = "plan/post-release/features/spec-"
		proposal = "plan/proposals/spec-"
	)
	cases := []struct {
		name, tree, spec string
		rows             []string
		id               string
		declared         bool
		refusal, fix     string
	}{
		{"release-row", release, "a", []string{"bgp"}, "bgp", true, "", ""},
		{"release-no-row", release, "a", nil, "", false, "has no Subsystem row", "with one of these ids: bgp"},
		{"release-listed-no-row", release, "later", nil, "", false, "still lists it under bgp", ""},
		{"release-empty", release, "a", []string{""}, "", false, "has an empty Subsystem row", ""},
		{"release-two-rows", release, "a", []string{"bgp", "bgp"}, "", false, "has 2 Subsystem rows", ""},
		{"release-unknown", release, "a", []string{"bfd"}, "", false, "does not hold", "write one of these ids in its Subsystem row: bgp"},
		{"release-after", release, "a", []string{"fleet"}, "", false, "comes after the first release", ""},
		{"post-release-row", post, "a", []string{"bgp"}, "bgp", true, "", ""},
		{"post-after-row", post, "a", []string{"fleet"}, "fleet", true, "", ""},
		{"post-no-row", post, "a", nil, "", false, "has no Subsystem row", "with one of these ids: bgp, fleet"},
		{"post-listed-no-row", post, "later", nil, "", false, "still lists it under bgp", "add | Subsystem | bgp |"},
		{"post-after-listed-no-row", post, "fleet-hub", nil, "", false, "still lists it under fleet", "add | Subsystem | fleet |"},
		{"post-empty", post, "a", []string{""}, "", false, "has an empty Subsystem row", "ready for the objective the next release sets"},
		{"post-two-rows", post, "a", []string{"bgp", "fleet"}, "", false, "has 2 Subsystem rows", ""},
		{"post-unknown", post, "a", []string{"bfd"}, "", false, "does not hold", "write one of these ids in its Subsystem row: bgp, fleet"},
		{"post-twice", post, "later", []string{"bgp"}, "", false, "declares its component twice", ""},
		{"proposal-row", proposal, "a", []string{"fleet"}, "fleet", true, "", ""},
		{"proposal-list", proposal, "later", nil, "bgp", true, "", ""},
		{"proposal-after-list", proposal, "fleet-hub", nil, "fleet", true, "", ""},
		{"proposal-undeclared", proposal, "a", nil, "", false, "", ""},
		{"proposal-empty", proposal, "a", []string{""}, "", false, "has an empty Subsystem row", "or delete the row"},
		{"proposal-twice", proposal, "later", []string{"bgp"}, "", false, "declares its component twice", ""},
		{"unfiled", "plan/x/spec-", "a", []string{"bgp"}, "", false, "is filed in no tree the Subsystem rule covers", ""},
	}
	for _, test := range cases {
		file := test.tree + test.spec + ".md"
		id, declared, err := parsed.Declared(test.spec, file, test.rows)
		if test.refusal != "" {
			if err == nil || !strings.Contains(err.Error(), test.refusal) || !strings.Contains(err.Error(), file) {
				t.Errorf("%s: want a refusal naming %s and %q, got %v", test.name, file, test.refusal, err)
				continue
			}
			if !strings.Contains(err.Error(), test.fix) {
				t.Errorf("%s: the refusal does not carry %q: %v", test.name, test.fix, err)
			}
			continue
		}
		if err != nil || id != test.id || declared != test.declared {
			t.Errorf("%s: Declared = %q, %t, %v; want %q, %t", test.name, id, declared, err, test.id, test.declared)
		}
	}
}
