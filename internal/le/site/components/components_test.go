package components

import (
	"strings"
	"testing"
)

const catalog = `{"quarter": "2026-10-01",
 "release": [{"id": "bgp", "short": "BGP", "title": "BGP", "specs": ["later"]}],
 "after": [{"id": "vpp", "short": "VPP", "title": "VPP", "note": "after", "specs": ["dataplane"]}],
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
	if parsed.KindOf("bgp") != KindRelease || parsed.KindOf("vpp") != KindAfter || parsed.KindOf("bfd") != KindUnspecified {
		t.Fatalf("KindOf answers bgp=%d vpp=%d bfd=%d", parsed.KindOf("bgp"), parsed.KindOf("vpp"), parsed.KindOf("bfd"))
	}
	for _, content := range []string{
		`{"release": [{"id": "bgp"}], "owner": "x"}`,
		`{"release": []}`,
		`{"release": [{"id": "bgp"}, {"id": "bgp"}]}`,
		`{"release": [{"id": ""}]}`,
		`{"release": [{"id": "bgp", "specs": ["a"]}], "after": [{"id": "vpp", "specs": ["a"]}]}`,
		`{"release": [{"id": "bgp"}], "after": [{"id": "vpp"}], "closed-before-rows": {"a": "vpp"}}`,
		`{"release": [{"id": "bgp", "specs": ["a"]}], "closed-before-rows": {"a": "bgp"}}`,
	} {
		if _, err := Parse(name, []byte(content)); err == nil {
			t.Errorf("Parse accepted %s", content)
		} else if !strings.Contains(err.Error(), name) {
			t.Errorf("the refusal of %s does not name %s: %v", content, name, err)
		}
	}
}

// TestDeclaredIsTheOneRuleOfWhereAComponentIsDeclared walks every case of
// Declared.
//
// VALIDATES: a release spec answers the release id of its one row and is
// refused with no row, an empty, repeated, unknown or after-release row; a
// spec outside the release answers its row or its list, or no component, and
// is refused when declared by both.
// PREVENTS: the commit gate and the site build placing a spec differently.
func TestDeclaredIsTheOneRuleOfWhereAComponentIsDeclared(t *testing.T) {
	t.Parallel()
	parsed, err := Parse("catalog", []byte(catalog))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, spec string
		release    bool
		rows       []string
		id         string
		declared   bool
		refusal    string
	}{
		{"release-row", "a", true, []string{"bgp"}, "bgp", true, ""},
		{"release-no-row", "a", true, nil, "", false, "has no Subsystem row"},
		{"release-listed-no-row", "later", true, nil, "", false, "still lists it under bgp"},
		{"release-empty", "a", true, []string{""}, "", false, "has an empty Subsystem row"},
		{"release-two-rows", "a", true, []string{"bgp", "bgp"}, "", false, "has 2 Subsystem rows"},
		{"release-unknown", "a", true, []string{"bfd"}, "", false, "does not hold"},
		{"release-after", "a", true, []string{"vpp"}, "", false, "comes after the first release"},
		{"post-row", "a", false, []string{"vpp"}, "vpp", true, ""},
		{"post-list", "later", false, nil, "bgp", true, ""},
		{"post-after-list", "dataplane", false, nil, "vpp", true, ""},
		{"post-undeclared", "a", false, nil, "", false, ""},
		{"post-twice", "later", false, []string{"bgp"}, "", false, "declares its component twice"},
	}
	for _, test := range cases {
		id, declared, err := parsed.Declared(test.spec, "plan/x/spec-"+test.spec+".md", test.release, test.rows)
		if test.refusal != "" {
			if err == nil || !strings.Contains(err.Error(), test.refusal) || !strings.Contains(err.Error(), "spec-"+test.spec+".md") {
				t.Errorf("%s: want a refusal naming the spec and %q, got %v", test.name, test.refusal, err)
			}
			continue
		}
		if err != nil || id != test.id || declared != test.declared {
			t.Errorf("%s: Declared = %q, %t, %v; want %q, %t", test.name, id, declared, err, test.id, test.declared)
		}
	}
}
