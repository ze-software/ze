package firewall

import (
	"context"
	"errors"
	"slices"
	"testing"
)

type restoreRecordingBackend struct {
	recordingBackend
	previous []Table
	prepared []Table
	plan     restoreRecordingPlan
}

func (b *restoreRecordingBackend) PrepareTableRestore(_ context.Context, previous, candidate []Table, _ string) (TableRestoreBackendPlan, error) {
	b.previous = previous
	b.prepared = candidate
	return &b.plan, nil
}

type restoreRecordingPlan struct {
	outcome TableRestoreOutcome
	calls   int
}

func (p *restoreRecordingPlan) Select(_ context.Context, candidate bool) (TableRestoreOutcome, error) {
	p.calls++
	if p.outcome == TableRestoreUnknown {
		return p.outcome, errors.New("reply unavailable")
	}
	if candidate {
		p.outcome = TableRestoreCandidate
	} else {
		p.outcome = TableRestorePrevious
	}
	return p.outcome, nil
}

func TestTableRestoreRetainsWriterThroughUncertainty(t *testing.T) {
	ctx := t.Context()
	b := &restoreRecordingBackend{}
	installBackend(t, "restore", b)
	previous := []Table{{Name: "ze_previous", Family: FamilyInet}}
	candidate := []Table{{Name: "ze_candidate", Family: FamilyInet}}
	if err := RegisterTables("target", previous); err != nil {
		t.Fatal(err)
	}
	if err := ApplyAll(); err != nil {
		t.Fatal(err)
	}
	restore, err := StageTableRestoreForBackend(ctx, []string{"target"}, "restore")
	if err != nil {
		t.Fatal(err)
	}
	if err := RegisterTables("target", []Table{{Name: "ze_ordinary_candidate", Family: FamilyInet}}); err != nil {
		t.Fatal(err)
	}
	if err := ApplyAll(); err != nil {
		t.Fatal(err)
	}
	if got := b.last(); !slices.Equal(got, []string{"ze_previous"}) {
		t.Fatalf("last ordinary apply = %v, want previous tables during staging", got)
	}
	if got := len(b.completed); got != 1 {
		t.Fatalf("ordinary applies while staging = %d, want only the baseline apply", got)
	}
	if err := restore.Prepare(ctx, map[string][]Table{"target": candidate}, ""); err != nil {
		t.Fatal(err)
	}
	if len(b.prepared) != 1 || b.prepared[0].Name != "ze_candidate" {
		t.Fatalf("prepared unexpected merged tables: %v", b.prepared)
	}
	b.plan.outcome = TableRestoreUnknown
	if outcome, err := restore.Select(ctx, true); err == nil || outcome != TableRestoreUnknown {
		t.Fatalf("candidate result = %v, %v; want uncertainty", outcome, err)
	}
	if err := restore.Settle(); err == nil {
		t.Fatal("released firewall writer without a known outcome")
	}
	if err := RegisterTables("unrelated", []Table{{Name: "ze_unrelated", Family: FamilyInet}}); err != nil {
		t.Fatal(err)
	}
	if err := ApplyAll(); err != nil {
		t.Fatal(err)
	}
	if got := b.last(); !slices.Equal(got, []string{"ze_previous"}) {
		t.Fatalf("ordinary apply crossed restore writer: %v", got)
	}
	if err := CloseBackend(); err == nil {
		t.Fatal("closed active backend while restore writer was held")
	}
	b.plan.outcome = TableRestoreCandidate
	if outcome, err := restore.Select(ctx, false); err != nil || outcome != TableRestorePrevious {
		t.Fatalf("compensation result = %v, %v", outcome, err)
	}
	if err := restore.Settle(); err != nil {
		t.Fatal(err)
	}
	if err := ApplyAll(); err != nil {
		t.Fatal(err)
	}
	if got := b.last(); !slices.Equal(got, []string{"ze_previous", "ze_unrelated"}) {
		t.Fatalf("compensated tables = %v, want previous and deferred unrelated tables", got)
	}
}

func TestTableRestoreRefusesBackendWithoutAtomicReplacement(t *testing.T) {
	b := &recordingBackend{}
	installBackend(t, "ordinary", b)
	if _, err := StageTableRestoreForBackend(t.Context(), []string{"target"}, "ordinary"); err == nil {
		t.Fatal("staged a restore on a backend without transactional replacement")
	}
}

func TestTableRestoreKeepsObserverUntilPhysicalOutcome(t *testing.T) {
	useCommitObservers(t)
	b := &restoreRecordingBackend{}
	installBackend(t, "observed-restore", b)
	var events []string
	recordingObserver(&events, "restore")
	r, err := StageTableRestoreForBackend(t.Context(), []string{"target"}, "observed-restore")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Prepare(t.Context(), map[string][]Table{"target": nil}, ""); err != nil {
		t.Fatal(err)
	}
	b.plan.outcome = TableRestoreUnknown
	if outcome, err := r.Select(t.Context(), true); outcome != TableRestoreUnknown || err == nil {
		t.Fatalf("unknown select = %v, %v", outcome, err)
	}
	if !slices.Equal(events, []string{"restore-before"}) {
		t.Fatalf("observer released during the physical submission: %v", events)
	}
	b.plan.outcome = TableRestoreCandidate
	if outcome, err := r.Select(t.Context(), false); outcome != TableRestorePrevious || err != nil {
		t.Fatalf("settled select = %v, %v", outcome, err)
	}
	if !slices.Equal(events, []string{"restore-before", "restore-after:ok"}) {
		t.Fatalf("one observer must cover the entire uncertain outcome: %v", events)
	}
	if err := r.Settle(); err != nil {
		t.Fatal(err)
	}
}

// VALIDATES: An unrelated owner that registered tables immediately before
// StageTableRestoreForBackend and called ApplyAll during the restore triggers
// NeedsReconcile() == true after rollback to TableRestorePrevious.
// PREVENTS: Silently dropping unrelated firewall table updates across a
// staged-and-rolled-back filter restore.
func TestTableRestoreDeferredReconcileIncludesSuppressedPreStageRegister(t *testing.T) {
	ctx := t.Context()
	b := &restoreRecordingBackend{}
	installBackend(t, "restore-pre-stage-register", b)

	previous := []Table{{Name: "ze_previous", Family: FamilyInet}}
	candidate := []Table{{Name: "ze_candidate", Family: FamilyInet}}
	if err := RegisterTables("target", previous); err != nil {
		t.Fatal(err)
	}
	if err := ApplyAll(); err != nil {
		t.Fatal(err)
	}

	// Unrelated owner registers right before StageTableRestoreForBackend, so
	// tableRegistry.revision is already bumped when stageRevision is captured.
	if err := RegisterTables("unrelated", []Table{{Name: "ze_unrelated", Family: FamilyInet}}); err != nil {
		t.Fatal(err)
	}

	restore, err := StageTableRestoreForBackend(ctx, []string{"target"}, "restore-pre-stage-register")
	if err != nil {
		t.Fatal(err)
	}

	// Unrelated owner's ApplyAll lands during the restore and is suppressed.
	if err := ApplyAll(); err != nil {
		t.Fatal(err)
	}
	if got := b.last(); !slices.Equal(got, []string{"ze_previous"}) {
		t.Fatalf("ordinary apply crossed restore writer: %v", got)
	}

	if err := restore.Prepare(ctx, map[string][]Table{"target": candidate}, ""); err != nil {
		t.Fatal(err)
	}
	if outcome, err := restore.Select(ctx, true); err != nil || outcome != TableRestoreCandidate {
		t.Fatalf("candidate select = %v, %v", outcome, err)
	}
	if outcome, err := restore.Select(ctx, false); err != nil || outcome != TableRestorePrevious {
		t.Fatalf("rollback select = %v, %v", outcome, err)
	}
	if err := restore.Settle(); err != nil {
		t.Fatal(err)
	}
	if !restore.NeedsReconcile() {
		t.Fatal("NeedsReconcile() = false after suppressing unrelated ApplyAll, want true")
	}
	if err := ApplyAll(); err != nil {
		t.Fatal(err)
	}
	if got := b.last(); !slices.Equal(got, []string{"ze_previous", "ze_unrelated"}) {
		t.Fatalf("reconciled tables = %v, want previous and deferred unrelated tables", got)
	}
}
