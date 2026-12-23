package firewall

import (
	"errors"
	"slices"
	"testing"
)

// VALIDATES: spec-vrf-3-linux-instances AC-36 -- a reconcile says "queued" when a
// filter restore keeps the tables from the kernel, "applied" when the kernel holds
// them, and neither with an error. ApplyAll answers success for "queued", as before.
// PREVENTS: an owner that removes its old routes because its new tables are "applied",
// while the kernel still marks packets for the old ones.
func TestReconcileAnswersQueuedDuringRestore(t *testing.T) {
	want := func(step string, wantResult ReconcileResult, wantErr error) {
		t.Helper()
		got, err := Reconcile()
		if got != wantResult || !errors.Is(err, wantErr) {
			t.Errorf("%s: Reconcile() = %d, %v; want %d, %v", step, got, err, wantResult, wantErr)
		}
	}
	table := func(name string) []Table { return []Table{{Name: name, Family: FamilyInet}} }
	register := func(owner, name string) {
		t.Helper()
		if err := RegisterTables(owner, table(name)); err != nil {
			t.Fatalf("register %s: %v", name, err)
		}
	}

	b := &restoreRecordingBackend{}
	installBackend(t, "reconcile-result", b)
	register("target", "ze_previous")
	want("no restore", ReconcileApplied, nil)

	// The restore owns the writer.
	restore, err := StageTableRestoreForBackend(t.Context(), []string{"target"}, "reconcile-result")
	if err != nil {
		t.Fatal(err)
	}
	register("unrelated", "ze_unrelated")
	want("a restore owns the writer", ReconcileQueued, nil)
	if err := ApplyAll(); err != nil {
		t.Errorf("ApplyAll during a restore = %v, want nil", err)
	}
	if err := FlushAllTables(); !errors.Is(err, errTableRestoreOwnsBackend) {
		t.Errorf("a flush during a restore = %v, want %v", err, errTableRestoreOwnsBackend)
	}
	if got := len(b.completed); got != 1 {
		t.Errorf("the backend got %d applies, want only the one before the restore", got)
	}
	if err := restore.Prepare(t.Context(), map[string][]Table{"target": table("ze_candidate")}, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := restore.Select(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	want("the ruleset has switched and the restore has not settled", ReconcileQueued, nil)
	if err := restore.Settle(); err != nil {
		t.Fatal(err)
	}
	if !restore.NeedsReconcile() {
		t.Error("the restore does not ask for the reconcile it queued")
	}
	want("the restore has settled", ReconcileApplied, nil)
	if got := b.last(); !slices.Equal(got, []string{"ze_candidate", "ze_unrelated"}) {
		t.Errorf("the backend holds %v, want the candidate and the queued table", got)
	}

	// A backend that refuses.
	refused := errors.New("the test backend refuses")
	installBackend(t, "reconcile-refused", &countingBackend{applyErr: refused})
	register("target", "ze_previous")
	want("a backend that fails", ReconcileUnspecified, refused)

	// No backend at all.
	resetBackends()
	resetTables()
	autoload := defaultBackendForAutoload
	defaultBackendForAutoload = ""
	t.Cleanup(func() { defaultBackendForAutoload = autoload })
	want("no backend and nothing to apply", ReconcileApplied, nil)
	register("target", "ze_previous")
	want("no backend and a table to apply", ReconcileUnspecified, errFirewallBackendNotLoaded)

	// A reconcile that took the writer just before a restore staged itself with a
	// backend of its own. The test sets that state by hand, because the two calls
	// cannot be interleaved from outside.
	staged := &TableRestore{private: b}
	setRestore := func(r *TableRestore) {
		tableRegistry.mu.Lock()
		defer tableRegistry.mu.Unlock()
		tableRegistry.restore = r
	}
	setRestore(staged)
	t.Cleanup(func() { setRestore(nil) })
	applies := len(b.completed)
	want("a restore is staged and no backend is loaded", ReconcileQueued, nil)
	if len(b.completed) != applies {
		t.Error("the reconcile called the backend of the restore")
	}
	if !staged.suppressedOrdinary.Load() {
		t.Error("the restore does not know that it queued a reconcile")
	}
}
