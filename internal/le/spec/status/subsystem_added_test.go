package specstatus

import (
	"reflect"
	"testing"
)

// TestExemptRowAddedIsOnlyOneRow walks what a row-only edit is.
//
// VALIDATES: SubsystemRows reads every Subsystem row of the header table and
// none below it; ExemptRowAdded answers the text without the one row it added
// to a table that had none, and refuses a second row, a row already present
// before, and a row outside the header table.
// PREVENTS: a design edit passing the Existing Mechanisms gate beside the row.
func TestExemptRowAddedIsOnlyOneRow(t *testing.T) {
	t.Parallel()
	before := "# Spec: x\n\n| Field | Value |\n|---|---|\n| Status | design |\n\n## Task\n\n| Subsystem | decoy |\n"
	after := "# Spec: x\n\n| Field | Value |\n|---|---|\n| Status | design |\n| Subsystem | bgp |\n\n## Task\n\n| Subsystem | decoy |\n"
	if got := SubsystemRows(after); !reflect.DeepEqual(got, []string{"bgp"}) {
		t.Fatalf("SubsystemRows = %q, want the header row alone", got)
	}
	if got := SubsystemRows(before); len(got) != 0 {
		t.Fatalf("SubsystemRows read a row below the header table: %q", got)
	}
	unrowed, _, added := ExemptRowAdded(before, after)
	if !added || unrowed != before {
		t.Fatalf("ExemptRowAdded = %q, %t; want the text before and true", unrowed, added)
	}
	twice := "# Spec: x\n\n| Field | Value |\n|---|---|\n| Status | design |\n| Subsystem | bgp |\n| Subsystem | bmp |\n\n## Task\n"
	if _, _, added := ExemptRowAdded(before, twice); added {
		t.Error("two added rows were read as one")
	}
	if _, _, added := ExemptRowAdded(after, after+"more\n"); added {
		t.Error("a row the text already held was read as added")
	}
	below := before + "| Subsystem | bgp |\n"
	if unrowed, _, added := ExemptRowAdded(before, below); added || unrowed != below {
		t.Error("a row added below the header table was read as the Subsystem row")
	}
}

// TestSubsystemConflictRemovedIsTheRowConflictAlone walks the conflict a
// rebase leaves when each side wrote its own Subsystem row.
//
// VALIDATES: SubsystemConflictRemoved answers the text without a conflict block
// whose lines are Subsystem rows, a split line and a base line, and that text
// is the base ExemptRowAdded reads one resolved row against; it refuses a block
// holding any other line, two such blocks, and a text with no block.
// PREVENTS: a conflict resolution that keeps one Subsystem row refused as a
// design edit, and a resolution of any other conflict passing as one.
func TestSubsystemConflictRemovedIsTheRowConflictAlone(t *testing.T) {
	t.Parallel()
	head := "# Spec: x\n\n| Field | Value |\n|---|---|\n| Status | design |\n"
	tail := "| Release reason | r |\n\n## Task\n"
	block := "<<<<<<< HEAD\n| Subsystem | mgmt-security |\n=======\n| Subsystem | config-cli |\n>>>>>>> 49ab0f6a77 (plan: x)\n"
	removed, conflicted := SubsystemConflictRemoved(head + block + tail)
	if !conflicted || removed != head+tail {
		t.Fatalf("SubsystemConflictRemoved = %q, %t; want the text without the block and true", removed, conflicted)
	}
	if unrowed, _, added := ExemptRowAdded(removed, head+"| Subsystem | config-cli |\n"+tail); !added || unrowed != removed {
		t.Fatalf("one resolved row was not read as the row added to the text without the block: %q, %t", unrowed, added)
	}
	threeWay := "<<<<<<< HEAD\n| Subsystem | bgp |\n||||||| base\n=======\n| Subsystem | bmp |\n>>>>>>> 1234567 (x)\n"
	if removed, conflicted := SubsystemConflictRemoved(head + threeWay + tail); !conflicted || removed != head+tail {
		t.Errorf("a three-way conflict over the row = %q, %t; want the text without it", removed, conflicted)
	}
	other := "<<<<<<< HEAD\n| Subsystem | bgp |\n| Priority | P0 |\n=======\n| Subsystem | bmp |\n>>>>>>> 1234567 (x)\n"
	if _, conflicted := SubsystemConflictRemoved(head + other + tail); conflicted {
		t.Error("a conflict that also holds another row was read as the row conflict alone")
	}
	if _, conflicted := SubsystemConflictRemoved(head + block + block + tail); conflicted {
		t.Error("two conflicts over the row were read as one")
	}
	if text, conflicted := SubsystemConflictRemoved(head + tail); conflicted || text != head+tail {
		t.Error("a text with no conflict was read as holding one")
	}
}

// TestExemptRowAddedReadsOneSplitFromRow walks the second exempt row.
//
// VALIDATES: ExemptRowAdded answers the text without one Split from row added
// to a header table that had none, and says it may not ride a move; it refuses
// a second Split from row, a row already present before, a row below the
// header table, and a value the split rule cannot read. A Subsystem row still
// rides a move.
// PREVENTS: a malformed or doubled declaration, or one written outside the
// header table, passing the spec gates as a row-only edit.
func TestExemptRowAddedReadsOneSplitFromRow(t *testing.T) {
	t.Parallel()
	head := "# Spec: x\n\n| Field | Value |\n|---|---|\n| Status | design |\n"
	tail := "\n## Task\n\nwork\n"
	before := head + tail
	split := head + "| Split from | `spec-whole` |\n" + tail
	unrowed, withMove, added := ExemptRowAdded(before, split)
	if !added || unrowed != before {
		t.Fatalf("ExemptRowAdded = %q, %t; want the text before and true", unrowed, added)
	}
	if withMove {
		t.Error("a Split from row was allowed to ride a move; it passes only alone")
	}
	if _, withMove, added := ExemptRowAdded(before, head+"| Subsystem | bgp |\n"+tail); !added || !withMove {
		t.Errorf("a Subsystem row = %t, %t; want added and allowed to ride a move", added, withMove)
	}
	for name, after := range map[string]string{
		"second row":     head + "| Split from | spec-whole |\n| Split from | spec-other |\n" + tail,
		"already held":   split + "more\n",
		"below table":    before + "| Split from | spec-whole |\n",
		"file suffix":    head + "| Split from | spec-whole.md |\n" + tail,
		"no spec prefix": head + "| Split from | whole |\n" + tail,
		"two cells":      head + "| Split from | spec-whole | spec-other |\n" + tail,
	} {
		base := before
		if name == "already held" {
			base = split
		}
		if unrowed, _, added := ExemptRowAdded(base, after); added || unrowed != after {
			t.Errorf("%s: ExemptRowAdded = %q, %t; want the text unchanged and false", name, unrowed, added)
		}
	}
}
