package specstatus

import (
	"reflect"
	"testing"
)

// TestSubsystemAddedIsOnlyOneRow walks what a row-only edit is.
//
// VALIDATES: SubsystemRows reads every Subsystem row of the header table and
// none below it; SubsystemAdded answers the text without the one row it added
// to a table that had none, and refuses a second row, a row already present
// before, and a row outside the header table.
// PREVENTS: a design edit passing the Existing Mechanisms gate beside the row.
func TestSubsystemAddedIsOnlyOneRow(t *testing.T) {
	t.Parallel()
	before := "# Spec: x\n\n| Field | Value |\n|---|---|\n| Status | design |\n\n## Task\n\n| Subsystem | decoy |\n"
	after := "# Spec: x\n\n| Field | Value |\n|---|---|\n| Status | design |\n| Subsystem | bgp |\n\n## Task\n\n| Subsystem | decoy |\n"
	if got := SubsystemRows(after); !reflect.DeepEqual(got, []string{"bgp"}) {
		t.Fatalf("SubsystemRows = %q, want the header row alone", got)
	}
	if got := SubsystemRows(before); len(got) != 0 {
		t.Fatalf("SubsystemRows read a row below the header table: %q", got)
	}
	unrowed, added := SubsystemAdded(before, after)
	if !added || unrowed != before {
		t.Fatalf("SubsystemAdded = %q, %t; want the text before and true", unrowed, added)
	}
	twice := "# Spec: x\n\n| Field | Value |\n|---|---|\n| Status | design |\n| Subsystem | bgp |\n| Subsystem | bmp |\n\n## Task\n"
	if _, added := SubsystemAdded(before, twice); added {
		t.Error("two added rows were read as one")
	}
	if _, added := SubsystemAdded(after, after+"more\n"); added {
		t.Error("a row the text already held was read as added")
	}
	below := before + "| Subsystem | bgp |\n"
	if unrowed, added := SubsystemAdded(before, below); added || unrowed != below {
		t.Error("a row added below the header table was read as the Subsystem row")
	}
}

// TestSubsystemConflictRemovedIsTheRowConflictAlone walks the conflict a
// rebase leaves when each side wrote its own Subsystem row.
//
// VALIDATES: SubsystemConflictRemoved answers the text without a conflict block
// whose lines are Subsystem rows, a split line and a base line, and that text
// is the base SubsystemAdded reads one resolved row against; it refuses a block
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
	if unrowed, added := SubsystemAdded(removed, head+"| Subsystem | config-cli |\n"+tail); !added || unrowed != removed {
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
