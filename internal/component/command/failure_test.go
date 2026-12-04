// VALIDATES: failureRegistry stores per-command failure declarations with exact
// path lookup (no prefix inheritance), in-tree conflict panics, Stage 1
// error-and-rollback semantics, and owner withdrawal.
// PREVENTS: parent handler failures leaking onto subcommands, or a failed or
// stopped plugin leaving stale failure declarations behind.

package command

import (
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestFailureRegistryExactPathNoInheritance verifies RegisterFailures and
// FailuresForCommand resolve by exact normalized path without prefix
// inheritance, clone returned slices, remain idempotent on equal declarations,
// and panic with BUG: on invalid or conflicting in-tree declarations.
//
// VALIDATES: AC-1, AC-3 exact-path failure registry semantics.
// PREVENTS: child commands inheriting parent handler failures or callers
// mutating internal registry state.
func TestFailureRegistryExactPathNoInheritance(t *testing.T) {
	ResetFailuresForTest()
	t.Cleanup(ResetFailuresForTest)

	const ribCmd = "show bgp rib"

	parentFailure := CommandFailure{
		Message: "selected output dispatcher failed fatally",
		Why:     "The dispatcher stopped deciding output for every destination.",
		Fix:     "ze request plugin restart bgp-rib",
	}
	siblingFailure := CommandFailure{
		Message: "an ordinary destination has no deciding refresh worker",
		Fix:     "ze show bgp rib status",
	}

	RegisterFailures([]string{"  Show   BGP  Rib "}, parentFailure)

	// Exact path hits (normalized case and spacing).
	got := FailuresForCommand(ribCmd)
	if !slices.Equal(got, []CommandFailure{parentFailure}) {
		t.Fatalf("FailuresForCommand(%s) = %+v, want [%+v]", ribCmd, got, parentFailure)
	}

	// Mutating the returned slice must not alter registry contents.
	got[0].Message = "mutated by caller"
	again := FailuresForCommand(ribCmd)
	if !slices.Equal(again, []CommandFailure{parentFailure}) {
		t.Fatalf("returned slice was not a defensive clone: got %+v", again)
	}

	// Child command must NOT inherit parent's failures.
	if child := FailuresForCommand("show bgp rib status"); child != nil {
		t.Errorf("child command inherited parent failures: %+v, want nil", child)
	}

	// Parent command must NOT inherit child's failures.
	RegisterFailures([]string{"clear bgp rib out-excluding-owner"}, siblingFailure)
	if parent := FailuresForCommand("clear bgp rib"); parent != nil {
		t.Errorf("parent command inherited child failures: %+v, want nil", parent)
	}

	// Restating an identical declaration is idempotent.
	RegisterFailures([]string{ribCmd}, parentFailure)

	// Empty floor after non-empty keeps non-empty.
	RegisterFailures([]string{ribCmd})
	if still := FailuresForCommand(ribCmd); !slices.Equal(still, []CommandFailure{parentFailure}) {
		t.Errorf("empty floor erased non-empty declaration: %+v", still)
	}

	// Conflicting non-empty declaration panics with BUG:.
	assertPanicsWithBug(t, "conflicting non-empty", func() {
		RegisterFailures([]string{ribCmd}, siblingFailure)
	})

	// Invalid failure declaration panics with BUG:.
	assertPanicsWithBug(t, "empty fix", func() {
		RegisterFailures([]string{"show invalid"}, CommandFailure{Message: "broken", Fix: ""})
	})

	// Non-empty failures with no command path panics with BUG:.
	assertPanicsWithBug(t, "no command path", func() {
		RegisterFailures(nil, siblingFailure)
	})
}

// TestPluginFailuresRegisterWithdrawAndRollback verifies PluginFailuresFromDecls,
// RegisterPluginFailures conflict rollback without panicking, and
// UnregisterPluginFailures restoring prior registry state.
//
// VALIDATES: AC-1, AC-4 plugin failure lifecycle and atomic conflict rollback.
// PREVENTS: a conflicting Stage 1 plugin declaration panicking the daemon or
// leaving partial entries behind after failure or plugin stop.
func TestPluginFailuresRegisterWithdrawAndRollback(t *testing.T) {
	ResetFailuresForTest()
	t.Cleanup(ResetFailuresForTest)

	const (
		ownerA    = "plugin-a"
		ownerB    = "plugin-b"
		alphaCmd  = "show plugin alpha"
		replayCmd = "request plugin alpha replay"
		betaCmd   = "show plugin beta fresh"
		statusFix = "ze show status"
	)

	f1 := rpc.CommandFailureDecl{
		Message: "rib snapshot unavailable",
		Why:     "The RIB worker is still rebuilding its index.",
		Fix:     "ze show bgp rib status",
	}
	f2 := rpc.CommandFailureDecl{
		Message: "target owner not found",
		Fix:     "ze show bgp peer list",
	}

	decls := []rpc.CommandDecl{
		{Name: "show undeclared"},
		{Name: alphaCmd, Failures: []rpc.CommandFailureDecl{f1}},
		{Name: replayCmd, Hidden: true, Failures: []rpc.CommandFailureDecl{f2}},
	}

	converted, err := PluginFailuresFromDecls(decls)
	if err != nil {
		t.Fatalf("PluginFailuresFromDecls: %v", err)
	}
	if len(converted) != 2 {
		t.Fatalf("PluginFailuresFromDecls returned %d entries, want 2 (undeclared skipped)", len(converted))
	}

	// Empty floor on one path yields to the plugin's non-empty declaration and
	// is restored when the plugin withdraws.
	RegisterFailures([]string{alphaCmd})

	if err := RegisterPluginFailures(ownerA, converted); err != nil {
		t.Fatalf("RegisterPluginFailures(%s): %v", ownerA, err)
	}

	want1 := []CommandFailure{{Message: f1.Message, Why: f1.Why, Fix: f1.Fix}}
	want2 := []CommandFailure{{Message: f2.Message, Fix: f2.Fix}}
	if got := FailuresForCommand(alphaCmd); !slices.Equal(got, want1) {
		t.Errorf("%s = %+v, want %+v", alphaCmd, got, want1)
	}
	if got := FailuresForCommand(replayCmd); !slices.Equal(got, want2) {
		t.Errorf("%s = %+v, want %+v", replayCmd, got, want2)
	}

	// A second plugin declaring one fresh command and one conflicting command
	// must fail with an error (not panic) and roll back its first write.
	conflictErr := RegisterPluginFailures(ownerB, []PluginFailures{
		{
			Command:  betaCmd,
			Failures: []CommandFailure{{Message: "beta failed", Fix: statusFix}},
		},
		{
			Command:  alphaCmd,
			Failures: []CommandFailure{{Message: "conflicting alpha failure", Fix: statusFix}},
		},
	})
	if conflictErr == nil {
		t.Fatal("RegisterPluginFailures accepted a conflicting declaration, want error")
	}
	if got := FailuresForCommand(betaCmd); got != nil {
		t.Errorf("rollback left partial entry behind for %s: %+v", betaCmd, got)
	}
	if got := FailuresForCommand(alphaCmd); !slices.Equal(got, want1) {
		t.Errorf("conflict altered existing %s declaration: %+v", alphaCmd, got)
	}

	// Withdrawing ownerA removes both declarations and restores the empty floor.
	UnregisterPluginFailures(ownerA)
	if got := FailuresForCommand(alphaCmd); got != nil {
		t.Errorf("%s outlived withdrawal: %+v", alphaCmd, got)
	}
	if got := FailuresForCommand(replayCmd); got != nil {
		t.Errorf("%s outlived withdrawal: %+v", replayCmd, got)
	}
	// Verify empty floor was restored (path still present with empty slice).
	if held, present := failureRegistry.get(alphaCmd); !present || len(held) != 0 {
		t.Errorf("empty floor not restored on %s: present=%v held=%+v", alphaCmd, present, held)
	}

	// Re-registering after withdrawal succeeds cleanly.
	if err := RegisterPluginFailures(ownerA, converted); err != nil {
		t.Fatalf("re-registering after withdrawal failed: %v", err)
	}
}

func assertPanicsWithBug(t *testing.T, label string, fn func()) {
	t.Helper()
	defer func() {
		raised := recover()
		if raised == nil {
			t.Fatalf("%s: expected BUG panic, got none", label)
		}
		text, ok := raised.(string)
		if !ok {
			t.Fatalf("%s: panicked with %T, want string", label, raised)
		}
		if !strings.HasPrefix(text, "BUG:") {
			t.Errorf("%s: panic %q does not start with BUG:", label, text)
		}
	}()
	fn()
}
