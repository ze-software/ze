// Design: docs/architecture/config/yang-config-design.md -- mapped vocabularies must agree both ways

package archenumeration

import (
	"slices"
	"strings"
	"testing"

	repochanged "github.com/ze-software/ze/internal/le/repo/changed"
)

// VALIDATES: explicit maps, arrays, slices, const declarations and switches are
// compared at their vocabulary positions, independently of legacy matching.
// PREVENTS: clean mappings producing copies, drift hiding beside a match, and a
// value from a shadowed package constant masking the value the code uses.
func TestYANGVocabularyShapes(t *testing.T) {
	const three = "model/three"
	const two = "model/two"
	const letters = "model/letters"
	model := Corpus{Name: yangEnumsCorpus, Closed: true,
		EnumLeaves: map[string][]string{
			three: {"alpha", "beta", "gamma"}, two: {"alpha", "beta"}, "model/one": {"alpha"}, letters: {"a", "b"},
			"model/repeated": {"ab", "abb"},
		},
		Groups: []Group{{Name: three, Keys: []string{"alpha", "beta", "gamma"}}},
	}
	found, err := Check("testdata/yang-vocabulary", []string{"."}, []Corpus{model}, 0)
	if err != nil {
		t.Fatal(err)
	}
	type expected struct {
		symbol, kind, path string
		missing, extra     []string
	}
	want := []expected{
		{"wrongKeys", KindLiteral, two, []string{"beta"}, []string{"gamma"}},
		{"missing", KindLiteral, two, []string{"beta"}, nil},
		{"extra", KindLiteral, two, nil, []string{"delta", "zulu"}},
		{"first", KindLiteral, three, []string{"gamma"}, []string{"extra"}},
		{"shadow", KindLiteral, two, []string{"alpha"}, []string{"local"}},
		{"removed", KindMarker, "model/removed", nil, nil},
		{"container", KindMarker, "model/container", nil, nil},
		{"", KindMarker, two, nil, nil},
		{"opaque", KindLiteral, two, nil, nil},
		{"divergent", KindLiteral, two, nil, nil},
		{"firstLetter", KindLiteral, letters, []string{"b"}, []string{"c"}},
	}
	if len(found) != len(want) {
		t.Fatalf("want %d rows, got %d:\n%s", len(want), len(found), found.Text())
	}
	for i, row := range found {
		expect := want[i]
		if row.Kind != expect.kind || row.Symbol != expect.symbol || row.Corpus != yangEnumsCorpus ||
			row.File != "mappings.go" || row.Line == 0 || row.Mapping == nil {
			t.Errorf("row %d: got %+v, want %+v", i, row, expect)
			continue
		}
		if row.Mapping.Path != expect.path || !slices.Equal(row.Mapping.Missing, expect.missing) ||
			!slices.Equal(row.Mapping.Extra, expect.extra) {
			t.Errorf("row %d: got %+v, want %+v", i, row.Mapping, expect)
		}
		if wantUnresolved := expect.symbol == "opaque" || expect.symbol == "divergent"; row.Mapping.Unresolved != wantUnresolved {
			t.Errorf("row %d: unresolved = %t, want %t", i, row.Mapping.Unresolved, wantUnresolved)
		}
		for _, word := range append(append([]string{expect.path}, expect.missing...), expect.extra...) {
			if !strings.Contains(row.Detail, word) {
				t.Errorf("row %d omits %q: %s", i, word, row.Detail)
			}
		}
	}
}

// VALIDATES: the resolved schema indexes one-value leaves and omits ordinary leaves.
// PREVENTS: the heuristic copy threshold from excluding valid explicit mappings.
func TestYANGVocabularyIndexIncludesSingletonLeaf(t *testing.T) {
	leaves := yangCorpus(t).EnumLeaves
	const root = "ze-mtu-cmd/show/mtu/"
	if got := leaves[root+"search"]; !slices.Equal(got, []string{"exhaustive"}) {
		t.Errorf("search leaf vocabulary = %v, want exhaustive", got)
	}
	if _, exists := leaves[root+"host"]; exists {
		t.Error("the host IP address leaf was indexed as an enumeration")
	}
}

// VALIDATES: changing the model alone can break the gate on an unchanged Go declaration.
// PREVENTS: the package selector or its working-tree fallback hiding the disagreement.
func TestSchemaOnlyChangeChecksEveryExplicitMapping(t *testing.T) {
	rows := Findings{
		{Kind: KindLiteral, File: "internal/consumer/table.go", Mapping: &YANGMapping{Path: "model/mode"}},
		{Kind: KindLiteral, File: "internal/consumer/table.go"},
	}
	for _, scope := range []repochanged.ScopeReport{
		{Packages: []string{"./internal/model"}}, {Widened: true},
	} {
		report, err := inChangeSet(rows, scope, func() ([]string, error) {
			return []string{"internal/model/schema.yang"}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if report.exitCode() != 1 || len(report.Findings) != 1 || report.Findings[0].Mapping == nil {
			t.Errorf("schema-only change kept the wrong rows: %+v", report)
		}
	}
}
