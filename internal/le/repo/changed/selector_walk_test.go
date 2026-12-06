// Design: docs/architecture/testing/verify-freshness-scope.md -- one selector for the change set

package repochanged

import (
	"slices"
	"testing"
)

// TestReverseWalkStopsAtATestImporter checks the edge kinds of the reverse walk.
//
// VALIDATES: a package whose test files import a changed package is selected,
// and a package whose compiled files import it is selected and walked on from.
// PREVENTS: the walk carrying a change through a test-only import to the
// importers of that package, which link its compiled files and never its
// tests (an ssh change once selected bgp/config, web and plugin/all because
// config/cli's tests import ssh).
func TestReverseWalkStopsAtATestImporter(t *testing.T) {
	// seed <- compiled <- compiledOfCompiled
	// seed <~ tested   <- compiledOfTested   (<~ is a test-file import)
	// seed <~ both, and compiled <- both: both is met as a test importer at
	// level 1 and as a compiled importer at level 2, so the walk goes on to
	// compiledOfBoth at level 3.
	graph := &packageGraph{
		importers: map[string][]string{
			"seed":     {"compiled"},
			"compiled": {"compiledOfCompiled", "both"},
			"tested":   {"compiledOfTested"},
			"both":     {"compiledOfBoth"},
		},
		testImporters: map[string][]string{
			"seed": {"tested", "both"},
		},
	}
	for _, test := range []struct {
		depth int
		want  []string
	}{
		{1, []string{"both", "compiled", "seed", "tested"}},
		{2, []string{"both", "compiled", "compiledOfCompiled", "seed", "tested"}},
		{3, []string{"both", "compiled", "compiledOfBoth", "compiledOfCompiled", "seed", "tested"}},
	} {
		selected := reverseWalk(graph, []string{"seed"}, test.depth)
		got := make([]string, 0, len(selected))
		for name := range selected {
			got = append(got, name)
		}
		slices.Sort(got)
		if !slices.Equal(got, test.want) {
			t.Errorf("depth %d selected %v, want %v", test.depth, got, test.want)
		}
	}
}
