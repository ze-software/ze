package job

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// VALIDATES: waiting jobs acquire freed slots in deterministic FIFO order
// based on their WAITING_NS timestamp, while dead or SIGSTOP-stale waiters
// (whose mtime exceeds fifoGrace) never deadlock younger live waiters.
// PREVENTS: younger jobs repeatedly jumping ahead of older queued waiters
// on a busy machine, and a dead/frozen waiter blocking the queue forever.
func TestFIFOWaiterOrderAndStaleBypass(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	regDir := filepath.Join(root, filepath.FromSlash(JobsDir))
	if err := os.MkdirAll(regDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	admOld := &Admission{
		Root: root, Slots: 1, Poll: 10 * time.Millisecond,
		Banner: time.Hour, Stall: StallDefault, ResultWait: ResultWaitDefault,
		Unshared: true, fifoGrace: 500 * time.Millisecond,
	}
	admYoung := &Admission{
		Root: root, Slots: 1, Poll: 10 * time.Millisecond,
		Banner: time.Hour, Stall: StallDefault, ResultWait: ResultWaitDefault,
		Unshared: true, fifoGrace: 500 * time.Millisecond,
	}

	now := time.Now()
	olderJob := &pending{label: "older", argv: []string{"le", "test"}, unshared: true, requestedAt: now.Add(-2 * time.Second)}
	var olderNotice waitNotice
	admOld.announceWait(olderJob, now.Add(-2*time.Second), &olderNotice)
	if olderNotice.path == "" {
		t.Fatal("older waiter failed to write record")
	}
	defer admOld.withdrawWait(&olderNotice)
	olderJob.myWaiterPath = olderNotice.path

	// A younger job asking while olderNotice is live and fresh must wait.
	youngerJob := &pending{label: "younger", argv: []string{"le", "lint"}, unshared: true, requestedAt: now.Add(-1 * time.Second)}
	out := admYoung.claim(context.Background(), youngerJob)
	if out.state != stateBusy {
		t.Fatalf("younger job state = %v, want stateBusy behind older waiter", out.state)
	}

	// The older waiter itself must be admitted immediately when it asks.
	outOld := admOld.claim(context.Background(), olderJob)
	if outOld.state != stateClaimed {
		t.Fatalf("older job state = %v, want stateClaimed", outOld.state)
	}
	holder := &Ticket{
		Label: olderJob.label, Kind: KindClaimed, Entry: outOld.entry,
		adm: admOld, started: outOld.started, unshared: true, lockFile: outOld.lockFile,
	}
	holder.Release(0)

	// Simulate older waiter frozen (mtime past fifoGrace): younger must bypass it.
	past := time.Now().Add(-2 * time.Second)
	if err := os.Chtimes(olderNotice.path, past, past); err != nil {
		t.Fatalf("Chtimes: %v", err)
	}
	outBypass := admYoung.claim(context.Background(), youngerJob)
	if outBypass.state != stateClaimed {
		t.Fatalf("younger job after stale grace = %v, want stateClaimed", outBypass.state)
	}
	t2 := &Ticket{
		Label: youngerJob.label, Kind: KindClaimed, Entry: outBypass.entry,
		adm: admYoung, started: outBypass.started, unshared: true, lockFile: outBypass.lockFile,
	}
	t2.Release(0)

	// Refresh olderNotice and then drop its flock (simulating SIGKILL): younger bypasses.
	touchWait(&olderNotice)
	if err := olderNotice.lockFile.Close(); err != nil {
		t.Fatalf("close older lock: %v", err)
	}
	olderNotice.lockFile = nil
	outDead := admYoung.claim(context.Background(), youngerJob)
	if outDead.state != stateClaimed {
		t.Fatalf("younger job after flock drop = %v, want stateClaimed", outDead.state)
	}
	t3 := &Ticket{
		Label: youngerJob.label, Kind: KindClaimed, Entry: outDead.entry,
		adm: admYoung, started: outDead.started, unshared: true, lockFile: outDead.lockFile,
	}
	t3.Release(0)
}
