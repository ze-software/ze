package cli

import (
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
)

// VALIDATES: spec-cli-pipe-column-modifiers AC-7 — CommandCompleter propagates
// Suggestion.Group into Completion.Group for both Complete and CompleteChecked
// without altering the 4-group order produced by command.TreeCompleter.
// PREVENTS: dropping Group metadata or re-sorting grouped pipe completions at
// the command-to-cli boundary.
func TestCommandCompleterPropagatesGroupAndOrder(t *testing.T) {
	t.Cleanup(command.EmptyPipeFiltersForTest())
	t.Cleanup(command.EmptyAliasesForTest())

	const cmdPath = "show stage2 cli-group"
	command.RegisterPipeFilters([]string{cmdPath},
		command.PipeFilter{Name: "capabilities", Description: "Show capabilities", Argument: command.ArgNone},
		command.PipeFilter{Name: "limit", Description: "Narrow rows", Argument: command.ArgText, Keys: []string{"name"}},
	)

	cc := NewCommandCompleter(nil)
	got := cc.Complete(cmdPath + " | ")
	checked, err := cc.CompleteChecked(cmdPath + " | ")
	if err != nil {
		t.Fatalf("CompleteChecked returned error: %v", err)
	}
	if !slices.Equal(got, checked) {
		t.Fatalf("Complete and CompleteChecked diverged:\n got: %+v\nwant: %+v", got, checked)
	}
	if len(got) == 0 {
		t.Fatal("CommandCompleter returned no pipe completions")
	}

	groupRank := map[string]int{
		command.PipeGroupView.String():   0,
		command.PipeGroupFilter.String(): 1,
		command.PipeGroupShape.String():  2,
		command.PipeGroupFormat.String(): 3,
	}
	seenGroups := make(map[string]bool, 4)
	prevRank := -1
	for _, comp := range got {
		rank, ok := groupRank[comp.Group]
		if !ok {
			t.Fatalf("Completion %q has missing or unknown Group %q", comp.Text, comp.Group)
		}
		if rank < prevRank {
			t.Errorf("Completion %q (group %q) broke 4-group ordering", comp.Text, comp.Group)
		}
		prevRank = rank
		seenGroups[comp.Group] = true
	}
	for grp := range groupRank {
		if !seenGroups[grp] {
			t.Errorf("expected at least one completion in group %q", grp)
		}
	}
}
