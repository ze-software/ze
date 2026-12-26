package transaction

import (
	"errors"
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
)

// VALIDATES: AC-4 — CommitManager isolates open named commits with identical
// name "batch1" across default ("" / "default") and named VRF "red" for Start,
// Get, EndAt, Rollback, List, and OpenCommits.
// PREVENTS: named route commits in one VRF colliding with, reading, ending, or
// rolling back a same-named commit in another VRF.
func TestCommitManagerOverlappingNameAcrossInstances(t *testing.T) {
	cm := NewCommitManager()

	if err := cm.Start("batch1", "192.0.2.2"); err != nil {
		t.Fatalf("Start(default, batch1): %v", err)
	}
	if err := cm.StartInInstance("default", "batch1", "192.0.2.2"); !errors.Is(err, ErrCommitExists) {
		t.Fatalf("StartInInstance(default, batch1) = %v, want ErrCommitExists", err)
	}
	if err := cm.StartInInstance("red", "batch1", "192.0.2.2"); err != nil {
		t.Fatalf("StartInInstance(red, batch1): %v", err)
	}

	txDef, err := cm.Get("batch1")
	if err != nil {
		t.Fatalf("Get(default, batch1): %v", err)
	}
	txRed, err := cm.GetInInstance("red", "batch1")
	if err != nil {
		t.Fatalf("GetInInstance(red, batch1): %v", err)
	}
	if txDef == txRed {
		t.Fatal("default and red batch1 returned the same Transaction pointer")
	}
	if txDef.NetworkInstance() != "" {
		t.Errorf("txDef.NetworkInstance() = %q, want empty", txDef.NetworkInstance())
	}
	if txRed.NetworkInstance() != "red" {
		t.Errorf("txRed.NetworkInstance() = %q, want red", txRed.NetworkInstance())
	}

	// Queue a withdrawal only in red; default stays empty.
	pfx := netip.MustParsePrefix("203.0.113.0/24")
	if err := txRed.QueueWithdraw(nlri.NewINET(family.IPv4Unicast, pfx, 0, false)); err != nil {
		t.Fatalf("QueueWithdraw(red): %v", err)
	}
	if txDef.TotalCount() != 0 {
		t.Errorf("txDef.TotalCount() = %d, want 0", txDef.TotalCount())
	}
	if txRed.TotalCount() != 1 {
		t.Errorf("txRed.TotalCount() = %d, want 1", txRed.TotalCount())
	}

	// OpenCommits lists both deterministically with their NetworkInstance.
	open := cm.OpenCommits()
	if len(open) != 2 {
		t.Fatalf("len(OpenCommits) = %d, want 2", len(open))
	}
	if open[0].NetworkInstance != "" || open[0].Name != "batch1" || open[0].Queued != 0 {
		t.Errorf("open[0] = %+v, want default batch1 queued=0", open[0])
	}
	if open[1].NetworkInstance != "red" || open[1].Name != "batch1" || open[1].Queued != 1 {
		t.Errorf("open[1] = %+v, want red batch1 queued=1", open[1])
	}

	// Rollback red leaves default intact.
	discarded, err := cm.RollbackInInstance("red", "batch1")
	if err != nil {
		t.Fatalf("RollbackInInstance(red, batch1): %v", err)
	}
	if discarded != 1 {
		t.Errorf("discarded = %d, want 1", discarded)
	}
	if _, err := cm.GetInInstance("red", "batch1"); !errors.Is(err, ErrCommitNotFound) {
		t.Errorf("GetInInstance(red, batch1) after rollback = %v, want ErrCommitNotFound", err)
	}
	if _, err := cm.Get("batch1"); err != nil {
		t.Errorf("Get(default, batch1) after red rollback failed: %v", err)
	}

	// EndAt closes default cleanly.
	_, _, rev := txDef.Held()
	if err := cm.EndAt(txDef, rev); err != nil {
		t.Fatalf("EndAt(default, batch1): %v", err)
	}
	if len(cm.OpenCommits()) != 0 {
		t.Errorf("OpenCommits after closing both = %+v, want empty", cm.OpenCommits())
	}
}
