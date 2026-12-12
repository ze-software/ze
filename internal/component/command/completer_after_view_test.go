// Design: docs/architecture/cli/command-completion.md -- Tab after a pipe offers what the partition accepts there
// Related: pipe_partition_test.go -- TestPartitionStopsClaimingAfterAView, the refusals this completion follows

package command

import (
	"slices"
	"testing"
)

// TestCompletionAfterAViewOffersWhatThePartitionAccepts asks whether Tab after
// a pipe offers, once the command has stopped taking its own operations (after
// a view, or after a residual operation), only what the partition accepts
// there: the catalog operations and formats, never an operation of the
// command's own name, which the partition refuses with the reordered line.
// Method: one command declares a keyed limit, a scope (received), the status
// override and an own-named view carrying ReplacesAnswer, the declarations of
// TestPartitionStopsClaimingAfterAView; each line is completed through
// TreeCompleter.Complete, the function every surface (SSH, `ze cli`, the web
// CLI, the completion plugin) calls, and the names offered are read.
// VALIDATES: spec-cli-command-rationalization-families, "The completer offers
// a command's own-named operations after a view"; docs/architecture/api/commands.md
// Design decisions, the row on `| limit` as pre-processing.
// PREVENTS: `show bgp rib | status | <TAB>` offering `limit`, which the line
// then refuses, while `where`, the filter of a view's answer, is offered.
func TestCompletionAfterAViewOffersWhatThePartitionAccepts(t *testing.T) {
	ResetPipeFiltersForTest()
	t.Cleanup(ResetPipeFiltersForTest)
	const path = "show view rows"
	RegisterPipeFilters([]string{path},
		PipeFilter{Name: "limit", Description: "rows of one peer", Argument: ArgText, Keys: []string{"peer"}},
		PipeFilter{Name: "received", Description: "received rows only"},
		PipeFilter{Name: "status", Description: "status of the rows"},
		PipeFilter{Name: "statistics", Description: "counters of the rows", ReplacesAnswer: true},
	)
	cc := NewTreeCompleter(nil)
	own := []string{"limit", "received", "statistics"}
	catalog := []string{"where", "count", "summary", "json"}

	for _, tc := range []struct {
		name    string
		line    string
		offered []string
		absent  []string
	}{
		{name: "before any view the command's own operations are offered", line: path + " | ",
			offered: slices.Concat(own, catalog, []string{"status"})},
		{name: "after a narrowing the command still takes its own operations", line: path + " | limit peer edge1 | ",
			offered: slices.Concat([]string{"received", "statistics", "status"}, catalog)},
		{name: "after a catalog view only the catalog is offered", line: path + " | status | ",
			offered: catalog, absent: own},
		{name: "after an own-named view only the catalog is offered", line: path + " | statistics | ",
			offered: catalog, absent: own},
		{name: "after a residual operation only the catalog is offered", line: path + " | where peer == edge1 | ",
			offered: catalog, absent: own},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := suggestionTexts(cc.Complete(tc.line))
			for _, name := range tc.offered {
				if !slices.Contains(got, name) {
					t.Errorf("Complete(%q) = %v, want %q offered", tc.line, got, name)
				}
			}
			for _, name := range tc.absent {
				if slices.Contains(got, name) {
					t.Errorf("Complete(%q) = %v, want %q not offered: the partition refuses it there", tc.line, got, name)
				}
			}
		})
	}

	t.Run("a partial name after a view completes no own operation", func(t *testing.T) {
		line := path + " | status | li"
		if got := suggestionTexts(cc.Complete(line)); len(got) != 0 {
			t.Errorf("Complete(%q) = %v, want nothing: `limit` is refused after the view", line, got)
		}
	})

	t.Run("the argument of an own operation typed after a view completes nothing", func(t *testing.T) {
		line := path + " | status | limit "
		if got := suggestionTexts(cc.Complete(line)); len(got) != 0 {
			t.Errorf("Complete(%q) = %v, want no key: the partition refuses the `limit`", line, got)
		}
		before := path + " | limit "
		if got := suggestionTexts(cc.Complete(before)); !slices.Equal(got, []string{"peer"}) {
			t.Errorf("Complete(%q) = %v, want [peer]", before, got)
		}
	})

	t.Run("a catalog argument after a view still completes", func(t *testing.T) {
		line := path + " | status | json "
		if got := suggestionTexts(cc.Complete(line)); !slices.Contains(got, "compact") {
			t.Errorf("Complete(%q) = %v, want the json sub-arguments", line, got)
		}
	})
}
