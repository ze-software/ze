package job

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// VALIDATES: HostRegistryDir resolves $XDG_STATE_HOME/ze/jobs (or $HOME/.local/state/ze/jobs)
// and EnsureHostRegistry symlinks tmp/.ze-jobs to the shared host directory
// while preserving capacity sharing across checkouts and preventing cross-root
// verdict attachment.
// PREVENTS: separate git worktrees running concurrent uncoordinated compiles
// or attaching to a different worktree's build verdict.
func TestEnsureHostRegistryLinksAndScopesAttachByRoot(t *testing.T) {
	detach(t)

	stateHome := t.TempDir()
	environ := []string{"XDG_STATE_HOME=" + stateHome, "HOME=" + t.TempDir()}
	wantTarget, err := HostRegistryDir(environ)
	if err != nil {
		t.Fatalf("HostRegistryDir: %v", err)
	}
	if want := filepath.Join(stateHome, "ze", "jobs"); wantTarget != want {
		t.Fatalf("HostRegistryDir = %q, want %q", wantTarget, want)
	}

	rootA := t.TempDir()
	rootB := t.TempDir()
	if err := EnsureHostRegistry(rootA, environ); err != nil {
		t.Fatalf("EnsureHostRegistry(rootA): %v", err)
	}
	if err := EnsureHostRegistry(rootB, environ); err != nil {
		t.Fatalf("EnsureHostRegistry(rootB): %v", err)
	}

	for _, root := range []string{rootA, rootB} {
		link := filepath.Join(root, filepath.FromSlash(JobsDir))
		target, err := os.Readlink(link)
		if err != nil {
			t.Fatalf("Readlink(%s): %v", link, err)
		}
		if target != wantTarget {
			t.Fatalf("symlink %s -> %q, want %q", link, target, wantTarget)
		}
	}

	// Slot capacity is shared across rootA and rootB, while attach is scoped
	// by root so rootB never borrows rootA's running verdict.
	admA := &Admission{
		Root: rootA, Slots: 1, Poll: 5 * time.Millisecond,
		Banner: time.Hour, Stall: StallDefault, ResultWait: ResultWaitDefault,
		MayAttach: true, Unshared: true,
	}
	admB := &Admission{
		Root: rootB, Slots: 1, Poll: 5 * time.Millisecond,
		Banner: time.Hour, Stall: StallDefault, ResultWait: ResultWaitDefault,
		MayAttach: true, Unshared: true,
	}

	ticketA, err := admA.Admit("lint", []string{"le", "go", "lint"})
	if err != nil {
		t.Fatalf("admA.Admit: %v", err)
	}
	if ticketA.Kind != KindClaimed {
		t.Fatalf("ticketA.Kind = %v, want KindClaimed", ticketA.Kind)
	}
	defer ticketA.Release(0)

	// Verify ROOT is recorded and shares() refuses cross-root attachment.
	body, err := os.ReadFile(admA.abs(ticketA.Entry))
	if err != nil {
		t.Fatalf("read entry: %v", err)
	}
	if got := field(body, rootField); got != filepath.Clean(rootA) {
		t.Fatalf("%s = %q, want %q", rootField, got, filepath.Clean(rootA))
	}

	held, ok := admB.readEntry(admA.abs(ticketA.Entry))
	if !ok {
		t.Fatal("admB.readEntry failed")
	}
	held.state = "running"
	held.tree = "abc123"
	shared, err := admB.shares(&pending{
		label:     held.label,
		key:       held.key,
		tree:      held.tree,
		mayAttach: true,
	}, held)
	if err != nil {
		t.Fatalf("shares: %v", err)
	}
	if shared {
		t.Fatal("shares() returned true across distinct worktree roots; want false")
	}
}

// VALIDATES: EnsureHostRegistry moves an empty or dead-only real tmp/.ze-jobs
// directory aside before symlinking, while leaving a directory with a live
// flocked entry intact.
func TestEnsureHostRegistryPreservesLiveRealDirectory(t *testing.T) {
	detach(t)

	environ := []string{"XDG_STATE_HOME=" + t.TempDir()}

	// Case 1: empty real directory is moved aside and replaced by symlink.
	emptyRoot := t.TempDir()
	realDir := filepath.Join(emptyRoot, filepath.FromSlash(JobsDir))
	if err := os.MkdirAll(realDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := EnsureHostRegistry(emptyRoot, environ); err != nil {
		t.Fatalf("EnsureHostRegistry(emptyRoot): %v", err)
	}
	if info, err := os.Lstat(realDir); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("expected %s to become a symlink, got err=%v mode=%v", realDir, err, info)
	}

	// Case 2: real directory with a live entry is left untouched.
	liveRoot := t.TempDir()
	adm := &Admission{
		Root: liveRoot, Slots: 1, Poll: time.Millisecond,
		Banner: time.Hour, Stall: StallDefault, ResultWait: ResultWaitDefault,
		Unshared: true,
	}
	ticket, err := adm.Admit("live", []string{"le", "test"})
	if err != nil {
		t.Fatalf("adm.Admit: %v", err)
	}
	if ticket.Kind != KindClaimed {
		t.Fatalf("ticket.Kind = %v, want KindClaimed", ticket.Kind)
	}
	defer ticket.Release(0)

	if err := EnsureHostRegistry(liveRoot, environ); err != nil {
		t.Fatalf("EnsureHostRegistry(liveRoot): %v", err)
	}
	liveDir := filepath.Join(liveRoot, filepath.FromSlash(JobsDir))
	if info, err := os.Lstat(liveDir); err != nil || info.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("live real registry dir was replaced by symlink unexpectedly: err=%v mode=%v", err, info)
	}
}
