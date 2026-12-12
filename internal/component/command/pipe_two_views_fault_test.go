// Design: docs/architecture/api/commands.md -- a view replaces the command's answer, and what follows it
// Related: pipe_partition.go -- TwoViewsFault, the refusal of a handler handed two views

package command

import (
	"strings"
	"testing"
)

// TestTwoViewsFaultNamesTheCommandAndBothViews asks whether the refusal a
// handler answers when it is handed two views names the command, both views,
// the disagreement and the fix.
//
// Method: TwoViewsFault is built for one command and two views, and its
// problem, why and fix are read.
//
// VALIDATES: spec-cli-command-rationalization-families, "Operations after a
// view": the internal fault every view handler answers reads the same, with a
// problem, a why and a fix.
// PREVENTS: a handler answering one view and dropping the other, or a fault
// that does not say which views reached which command.
func TestTwoViewsFaultNamesTheCommandAndBothViews(t *testing.T) {
	fault := TwoViewsFault("show bfd", "status", "summary")
	if fault == nil {
		t.Fatal("TwoViewsFault answered nil")
	}
	wantProblem := "internal fault: show bfd was handed two views, | status and | summary"
	if fault.Problem() != wantProblem {
		t.Errorf("problem = %q, want %q", fault.Problem(), wantProblem)
	}
	if !strings.Contains(fault.Why(), "the dispatcher and show bfd disagree") {
		t.Errorf("why = %q, want it to name the dispatcher and show bfd disagreeing", fault.Why())
	}
	if fault.Fix() != "ze show doctor" {
		t.Errorf("fix = %q, want %q", fault.Fix(), "ze show doctor")
	}
}

// TestAfterViewFaultNamesTheCommandTheViewAndTheOperation asks whether the
// refusal a handler answers when it is handed an operation after its view
// names the command, the operation, the view and the fix.
//
// VALIDATES: spec-cli-command-rationalization-families, "Operations after a
// view": an operation after the view reaching a handler is refused as an
// internal fault with a problem, a why and a fix.
// PREVENTS: a handler applying or dropping an operation the partition never
// hands it, a silently wrong answer.
func TestAfterViewFaultNamesTheCommandTheViewAndTheOperation(t *testing.T) {
	fault := AfterViewFault("show bgp irr", "status", "get")
	if fault == nil {
		t.Fatal("AfterViewFault answered nil")
	}
	wantProblem := "internal fault: show bgp irr was handed | get after the view | status"
	if fault.Problem() != wantProblem {
		t.Errorf("problem = %q, want %q", fault.Problem(), wantProblem)
	}
	if !strings.Contains(fault.Why(), "the dispatcher and show bgp irr disagree") {
		t.Errorf("why = %q, want it to name the dispatcher and show bgp irr disagreeing", fault.Why())
	}
	if fault.Fix() != "ze show doctor" {
		t.Errorf("fix = %q, want %q", fault.Fix(), "ze show doctor")
	}
}
