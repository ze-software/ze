package specstatus

import (
	"slices"
	"testing"
)

// TestRefileRowRewritesOnlyTheMetadataValue rewrites each re-filing row.
//
// VALIDATES: RefileRow replaces the value cell of the metadata row that names
// the field, keeps its first cell as written and its carriage return, leaves a
// row of the same name outside the metadata table alone, and answers false
// for a table with no such row; the result is a relocation Relocated accepts
// for a spec that moves.
// PREVENTS: a row rewrite that edits the body, adds or joins a line, or turns
// one field into another, which every gate would then judge as a design edit.
func TestRefileRowRewritesOnlyTheMetadataValue(t *testing.T) {
	const text = "# Spec: x\n\n| Field | Value |\n|-------|-------|\n| Status | design |\n" +
		"|  Priority | P1 |\r\n| Release reason | old |\n\n## Task\n\n| Priority | body |\n"
	const want = "# Spec: x\n\n| Field | Value |\n|-------|-------|\n| Status | design |\n" +
		"|  Priority | P3 |\r\n| Release reason | after the release |\n\n## Task\n\n| Priority | body |\n"
	written, found := RefileRow(text, FieldPriority, "P3")
	if !found {
		t.Fatal("no Priority row found")
	}
	written, found = RefileRow(written, FieldReleaseReason, "after the release")
	if !found {
		t.Fatal("no Release reason row found")
	}
	if written != want {
		t.Fatalf("RefileRow wrote %q, want %q", written, want)
	}
	rows, only := Relocated(text, written, "plan/proposals/spec-x.md", true, func(string) bool { return false })
	if !only {
		t.Fatal("Relocated does not accept the rewritten rows")
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %q, want two", rows)
	}

	const bare = "# Spec: y\n\n| Field | Value |\n|-------|-------|\n| Status | design |\n\n| Priority | body |\n"
	if unchanged, found := RefileRow(bare, FieldPriority, "P0"); found {
		t.Fatalf("RefileRow found a Priority row outside the metadata table: %q", unchanged)
	}
}

// TestRefileRowKeepsTheCellsAfterTheValue rewrites a row with a third cell
// and one with no closing pipe.
//
// VALIDATES: only the value cell changes, a cell after it stays byte for
// byte with its carriage return, and a row missing its closing pipe gets one.
// PREVENTS: a rewrite that drops a trailing cell without a word, an edit to
// the table the developer never asked for.
func TestRefileRowKeepsTheCellsAfterTheValue(t *testing.T) {
	const head = "# Spec: x\n\n| Field | Value | Note |\n|-------|-------|------|\n"
	for _, row := range []struct{ before, after string }{
		{"| Priority | P1 | set 2026-11-01 |\r\n", "| Priority | P3 | set 2026-11-01 |\r\n"},
		{"| Priority | P1\n", "| Priority | P3 |\n"},
	} {
		written, found := RefileRow(head+row.before, FieldPriority, "P3")
		if !found {
			t.Fatalf("no Priority row found in %q", row.before)
		}
		if written != head+row.after {
			t.Errorf("RefileRow wrote %q, want %q", written, head+row.after)
		}
	}
}

// TestPriorityRankFollowsTheVocabulary reads the vocabulary back.
//
// VALIDATES: PriorityRank answers each declared rank's position, most urgent
// first, and refuses a name outside the vocabulary.
// PREVENTS: a roadmap that sorts an unknown priority among the known ones.
func TestPriorityRankFollowsTheVocabulary(t *testing.T) {
	var names []string
	for index, priority := range Priorities() {
		names = append(names, priority.Name)
		rank, ranked := PriorityRank(priority.Name)
		if !ranked {
			t.Errorf("%s is not ranked", priority.Name)
		}
		if rank != index {
			t.Errorf("%s ranks %d, want %d", priority.Name, rank, index)
		}
	}
	if !slices.Equal(names, []string{"P0", "P1", "P2", "P3"}) {
		t.Errorf("priorities = %q", names)
	}
	if _, ranked := PriorityRank("P4"); ranked {
		t.Error("P4 is ranked")
	}
}
