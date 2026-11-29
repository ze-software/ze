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
