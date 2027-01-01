// Design: docs/architecture/api/process-protocol.md -- how an external plugin is started
// Related: sysproc.go -- KillGroupOnCancel

package plugin

import (
	"errors"
	"os"
	"os/exec"
	"testing"
)

// TestGroupStopAfterTheChildEnded cancels a child that Wait has already reaped. exec runs
// Cancel from a goroutine of its own, so a context that ends as the child exits gives this
// order.
//
// VALIDATES: Cancel answers os.ErrProcessDone for a group that is gone, which exec reads as
// "the child had ended".
// PREVENTS: Wait answering "exec: canceling Cmd: no such process" for a child that exited
// with success (TestScaleStopJoinsActualDescendants failed on it).
// METHOD: Cancel is called after Wait returned, so no scheduling decides the order.
//
// MUTATION: answer the error of KillProcessGroup as it is.
func TestGroupStopAfterTheChildEnded(t *testing.T) {
	child := exec.CommandContext(t.Context(), "true")
	KillGroupOnCancel(child)
	if err := StartChild(child); err != nil {
		t.Fatal(err)
	}
	if err := child.Wait(); err != nil {
		t.Fatalf("the child did not exit with success: %v", err)
	}
	if err := child.Cancel(); !errors.Is(err, os.ErrProcessDone) {
		t.Fatalf("Cancel of a child that ended answered %v, want os.ErrProcessDone", err)
	}
}
