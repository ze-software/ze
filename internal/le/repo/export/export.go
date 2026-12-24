// Design: docs/architecture/testing/tracked-build-gate.md -- the one `git archive` export every le tool uses
//
// Package export materializes a commit into a directory, so a tool can judge
// what git holds rather than what the working tree holds, and builds that
// tree's own le personality (BuildLe, build.go) for a tool that must run the
// le of the commit rather than today's. It is a helper library and registers
// no command.
//
// A revision is resolved with objects.Resolve (internal/le/repo/objects), the
// one revision resolver le's committed-source readers share; this package
// takes the commit that resolver answered.
package export

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// Commit extracts commit's tree into dest, streaming `git archive` straight
// into `tar` so no second copy of the archive is held in memory or on disk.
//
// `git archive` rather than a worktree: it reads the object store and writes
// nothing into .git/. A worktree registration outlives a killed run and then
// needs pruning by hand, and several sessions share this checkout.
//
// vendor/ is always present in dest: when commit's vendor tree matches a clean
// HEAD working-tree vendor/ directory, dest/vendor is symlinked to repo/vendor
// instead of archiving and extracting ~132 MB of vendored files on every call.
// os.RemoveAll unlinks symlinks without traversing into repo/vendor. Whenever
// vendor/ differs from HEAD, has uncommitted changes, or repo has no clean
// vendor/ directory, vendor/ is extracted from commit's archive as before.
//
// dest MUST be an existing, empty directory. `tar -x` overwrites archived
// paths but never removes extras, so a non-empty directory CAN put a file back
// into the view that the commit deleted; Commit refuses one. On an error dest
// may hold a partial tree, and the caller that created dest removes it.
//
// commit is passed to git as one argv element, never through a shell, and a
// value that git would read as an option is refused. ctx bounds both children.
func Commit(ctx context.Context, repo, commit, dest string) error {
	if strings.HasPrefix(commit, "-") {
		return fmt.Errorf("export %q: a revision cannot start with '-'; pass the full sha objects.Resolve answered", commit)
	}
	if err := emptyDirectory(dest); err != nil {
		return err
	}

	linkVendor := canSymlinkVendor(ctx, repo, commit)
	archiveArgs := []string{"-C", repo, "archive", "--format=tar", commit}
	if linkVendor {
		archiveArgs = append(archiveArgs, "--", ".", ":(exclude)vendor")
	}
	archive := exec.CommandContext(ctx, "git", archiveArgs...)       //nolint:gosec // commit is one argv element and cannot be an option
	untar := exec.CommandContext(ctx, "tar", "-xf", "-", "-C", dest) //nolint:gosec // dest is the caller's empty scratch directory

	pipe, err := archive.StdoutPipe()
	if err != nil {
		return fmt.Errorf("pipe git archive: %w", err)
	}
	untar.Stdin = pipe
	var archiveErr, untarErr textbuf.Buffer
	archive.Stderr = &archiveErr
	untar.Stderr = &untarErr

	if err := archive.Start(); err != nil {
		return fmt.Errorf("start git archive: %w", err)
	}
	if err := untar.Start(); err != nil {
		startErr := fmt.Errorf("start tar: %w", err)
		if killErr := archive.Process.Kill(); killErr != nil {
			startErr = errors.Join(startErr, fmt.Errorf("kill git archive: %w", killErr))
		}
		archive.Wait() //nolint:errcheck // reaps the child just killed; its exit status is the kill, already reported
		return startErr
	}

	// tar is waited on first: it is the reader. Then the pipe is drained --
	// THIS PROCESS still holds its read end, so a tar that died early would not
	// give `git archive` an EPIPE and it would block on a full pipe forever.
	tarWait := untar.Wait()
	if _, drainErr := io.Copy(io.Discard, pipe); drainErr != nil && tarWait == nil {
		return fmt.Errorf("drain git archive output: %w", drainErr)
	}
	gitWait := archive.Wait()

	if gitWait != nil {
		return fmt.Errorf("git archive %s: %w: %s", commit, gitWait, strings.TrimSpace(archiveErr.String()))
	}
	if tarWait != nil {
		return fmt.Errorf("tar -x into %s: %w: %s", dest, tarWait, strings.TrimSpace(untarErr.String()))
	}
	if linkVendor {
		src, err := filepath.Abs(filepath.Join(repo, "vendor"))
		if err != nil {
			return fmt.Errorf("resolve vendor symlink source: %w", err)
		}
		if err := os.Symlink(src, filepath.Join(dest, "vendor")); err != nil {
			return fmt.Errorf("link vendor into %s: %w", dest, err)
		}
	}
	return nil
}

// canSymlinkVendor reports whether commit's vendor tree matches HEAD's vendor
// tree and repo holds an unmodified vendor/ directory on disk. Any error or
// mismatch returns false so Commit falls back to extracting vendor/ from git.
func canSymlinkVendor(ctx context.Context, repo, commit string) bool {
	vendorDir := filepath.Join(repo, "vendor")
	info, err := os.Lstat(vendorDir)
	// refuse-by-default: guards Commit -- no vendor directory to link; extract from archive
	if err != nil {
		return false
	}
	if !info.IsDir() {
		return false
	}
	commitTree, ok := gitTreeObject(ctx, repo, commit+":vendor")
	if !ok {
		return false
	}
	headTree, ok := gitTreeObject(ctx, repo, "HEAD:vendor")
	if !ok {
		return false
	}
	if commitTree != headTree {
		return false
	}
	// Ensure no staged, unstaged, or untracked change exists under vendor/.
	// --no-optional-locks avoids racing the shared index lock; --untracked-files=normal
	// prevents a user's status.showUntrackedFiles=no from hiding dirty files.
	status := exec.CommandContext(ctx, "git", "--no-optional-locks", "-C", repo, "status", "--porcelain", "--untracked-files=normal", "--", "vendor") //nolint:gosec // constant pathspec
	out, err := status.Output()
	// refuse-by-default: guards Commit -- cannot prove vendor/ matches HEAD; extract from archive
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(out)) == ""
}

// gitTreeObject returns the object ID of spec (such as "<commit>:vendor") if
// it names a git tree.
func gitTreeObject(ctx context.Context, repo, spec string) (string, bool) {
	cmd := exec.CommandContext(ctx, "git", "-C", repo, "rev-parse", "--verify", spec) //nolint:gosec // spec is a resolved commit or HEAD plus constant :vendor
	out, err := cmd.Output()
	if err != nil {
		// refuse-by-default: guards canSymlinkVendor -- absent tree or git error means do not symlink
		return "", false
	}
	id := strings.TrimSpace(string(out))
	if id == "" {
		return "", false
	}
	kindOut, err := exec.CommandContext(ctx, "git", "-C", repo, "cat-file", "-t", id).Output() //nolint:gosec // id is a verified git object id
	if err != nil {
		// refuse-by-default: guards canSymlinkVendor -- git error means do not symlink
		return "", false
	}
	if strings.TrimSpace(string(kindOut)) != "tree" {
		// refuse-by-default: guards canSymlinkVendor -- non-tree object means do not symlink
		return "", false
	}
	return id, true
}

// emptyDirectory refuses a dest that is missing, not a directory, or holds
// anything, naming the fix.
func emptyDirectory(dest string) error {
	entries, err := os.ReadDir(dest)
	if err != nil {
		return fmt.Errorf("export into %s: %w; create an empty directory first", dest, err)
	}
	if len(entries) > 0 {
		return fmt.Errorf("export into %s: the directory holds %d entries; export into an empty directory, because tar never removes a file the commit deleted", dest, len(entries))
	}
	return nil
}
