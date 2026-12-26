// Design: docs/contributing/running-commands.md -- commit-artifacts liveness trim
package scratch

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/le/procscan"
)

// TestTrimCommitArtifacts proves the commit-artifacts liveness row prunes aged
// commit scripts, private indexes, and commit messages while preserving young
// files, running scripts, approval ledgers, directories, symlinks, and
// unrelated tmp/ files.
//
// VALIDATES: regular files directly under tmp/ matching `commit-*.sh`,
// `commit-*.index`, or `commit-msg-*.txt` older than commitArtifactIdleAge and
// not named in any running process argv are removed; young files, argv-named
// scripts, approval files, directories, symlinks, and unrelated tmp/ files stay.
// PREVENTS: unbounded accumulation of spent commit scripts and messages under
// tmp/ while keeping recent scripts runnable and approval ledgers untouched.
func TestTrimCommitArtifacts(t *testing.T) {
	now := time.Now()
	root := t.TempDir()
	tmpDir := filepath.Join(root, "tmp")
	old := commitArtifactIdleAge + time.Hour
	young := time.Hour

	agedFile(t, filepath.Join(tmpDir, "commit-01234567-a-abcdef.sh"), now, old)
	agedFile(t, filepath.Join(tmpDir, "commit-01234567-a-abcdef.index"), now, old)
	agedFile(t, filepath.Join(tmpDir, "commit-msg-01234567-a-abcdef.txt"), now, old)
	agedFile(t, filepath.Join(tmpDir, "commit-01234567-b-111111.sh"), now, young)
	agedFile(t, filepath.Join(tmpDir, "commit-01234567-running-222222.sh"), now, old)
	agedFile(t, filepath.Join(tmpDir, "commit-01234567-approved-row.sh"), now, old)
	agedFile(t, filepath.Join(tmpDir, "rfc-approved-01234567.txt"), now, old)
	agedFile(t, filepath.Join(tmpDir, "unrelated.txt"), now, old)
	agedDir(t, filepath.Join(tmpDir, "commit-dir.sh"), now, old)
	target := filepath.Join(root, "target.sh")
	agedFile(t, target, now, old)
	if err := os.Symlink(target, filepath.Join(tmpDir, "commit-link-333333.sh")); err != nil {
		t.Fatal(err)
	}

	running := procscan.Process{
		PID:   42,
		Start: "b",
		Argv:  []string{"bash", filepath.Join(tmpDir, "commit-01234567-running-222222.sh")},
	}
	row, removed := trimRowIn(t, root, commitArtifactsStore, now, running)
	want := []string{
		"commit-01234567-a-abcdef.index",
		"commit-01234567-a-abcdef.sh",
		"commit-msg-01234567-a-abcdef.txt",
	}
	if !slices.Equal(removed, want) {
		t.Errorf("removed %v, want %v", removed, want)
	}
	if row.EntriesRemoved != len(want) || row.Kept != 2 || row.Error != "" || row.Skipped != "" {
		t.Errorf("commit-artifacts row = %+v, want %d removed, 2 kept, no error/skip", row, len(want))
	}
	for _, kept := range []string{
		"commit-01234567-b-111111.sh",
		"commit-01234567-running-222222.sh",
		"commit-01234567-approved-row.sh",
		"rfc-approved-01234567.txt",
		"unrelated.txt",
		"commit-dir.sh",
		"commit-link-333333.sh",
	} {
		if !exists(t, filepath.Join(tmpDir, kept)) {
			t.Errorf("tmp/%s was removed", kept)
		}
	}
	if !exists(t, target) {
		t.Error("symlink target was removed")
	}
}
