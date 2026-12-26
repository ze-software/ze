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

// Commit extracts commit's full tree into dest, streaming `git archive`
// straight into `tar` so no second copy of the archive is held in memory or on
// disk.
//
// `git archive` rather than a worktree: it reads the object store and writes
// nothing into .git/. A worktree registration outlives a killed run and then
// needs pruning by hand, and several sessions share this checkout.
//
// vendor/ is always present in dest when commit tracks it: when commit's vendor
// tree matches a clean HEAD working-tree vendor/, dest/vendor is symlinked to
// repo/vendor; otherwise, when repo/cache exists, commit's vendor tree is
// materialized once under repo/cache/export-vendor/<tree-sha> and symlinked
// into dest/vendor so dirty working-tree vendor edits never force repeated
// ~132 MB extractions. os.RemoveAll unlinks symlinks without traversing into
// the target.
//
// dest MUST be an existing, empty directory. `tar -x` overwrites archived
// paths but never removes extras, so a non-empty directory CAN put a file back
// into the view that the commit deleted; Commit refuses one. On an error dest
// may hold a partial tree, and the caller that created dest removes it.
//
// commit is passed to git as one argv element, never through a shell, and a
// value that git would read as an option is refused. ctx bounds both children.
func Commit(ctx context.Context, repo, commit, dest string) error {
	if err := validateExportArgs(commit, dest); err != nil {
		return err
	}
	vendorTarget, linkVendor := resolveVendorSymlink(ctx, repo, commit)
	var archivePaths []string
	if linkVendor {
		archivePaths = []string{".", ":(exclude)vendor"}
	}
	return extractWithLock(ctx, repo, commit, dest, archivePaths, false, vendorTarget)
}

// CommitBuildInputs extracts only the files of commit that Go compilation,
// test compilation, YANG code generation, and golangci-lint can read, skipping
// large non-Go trees (standards/, plan/, docs/, website/, third_party/, non-Go
// fixtures under test/, demos/, deploy/) and symlinking vendor/ via the same
// clean-working-tree or content-addressed cache shortcut as Commit.
func CommitBuildInputs(ctx context.Context, repo, commit, dest string) error {
	if err := validateExportArgs(commit, dest); err != nil {
		return err
	}
	vendorTarget, linkVendor := resolveVendorSymlink(ctx, repo, commit)
	paths, err := buildInputsPaths(ctx, repo, commit, linkVendor)
	if err != nil {
		return err
	}
	if len(paths) == 0 {
		return linkVendorIfNeeded(dest, vendorTarget)
	}
	return extractWithLock(ctx, repo, commit, dest, paths, true, vendorTarget)
}

// CommitExcluding extracts commit's tree into dest while omitting every
// top-level entry listed in exclude. When "vendor" is excluded, vendor/ is
// omitted completely; otherwise the vendor symlink/cache shortcut applies.
func CommitExcluding(ctx context.Context, repo, commit, dest string, exclude ...string) error {
	if err := validateExportArgs(commit, dest); err != nil {
		return err
	}
	excluded := make(map[string]bool, len(exclude)+1)
	for _, name := range exclude {
		excluded[name] = true
	}
	vendorTarget := ""
	if !excluded["vendor"] {
		var linkVendor bool
		vendorTarget, linkVendor = resolveVendorSymlink(ctx, repo, commit)
		if linkVendor {
			excluded["vendor"] = true
		}
	}
	paths, err := excludingTopPaths(ctx, repo, commit, excluded)
	if err != nil {
		return err
	}
	if len(paths) == 0 {
		return linkVendorIfNeeded(dest, vendorTarget)
	}
	return extractWithLock(ctx, repo, commit, dest, paths, true, vendorTarget)
}

func validateExportArgs(commit, dest string) error {
	if strings.HasPrefix(commit, "-") {
		return fmt.Errorf("export %q: a revision cannot start with '-'; pass the full sha objects.Resolve answered", commit)
	}
	return emptyDirectory(dest)
}

func extractWithLock(ctx context.Context, repo, commit, dest string, paths []string, literal bool, vendorTarget string) error {
	release, err := acquireExportLock(ctx, repo)
	if err != nil {
		return err
	}
	defer release()

	if err := streamGitArchive(ctx, repo, commit, dest, paths, literal); err != nil {
		return err
	}
	return linkVendorIfNeeded(dest, vendorTarget)
}

func linkVendorIfNeeded(dest, vendorTarget string) error {
	if vendorTarget == "" {
		return nil
	}
	if err := os.Symlink(vendorTarget, filepath.Join(dest, "vendor")); err != nil {
		return fmt.Errorf("link vendor into %s: %w", dest, err)
	}
	return nil
}

// streamGitArchive streams `git archive --format=tar <rev>` into `tar -xf - -C <dest>`.
// When literal is true, --literal-pathspecs is passed so every path from
// git ls-tree is matched literally rather than as a glob or magic pathspec.
func streamGitArchive(ctx context.Context, repo, rev, dest string, paths []string, literal bool) error {
	archiveArgs := make([]string, 0, 7+len(paths))
	if literal {
		archiveArgs = append(archiveArgs, "--literal-pathspecs")
	}
	archiveArgs = append(archiveArgs, "-C", repo, "archive", "--format=tar", rev)
	if len(paths) > 0 {
		archiveArgs = append(archiveArgs, "--")
		archiveArgs = append(archiveArgs, paths...)
	}
	archive := exec.CommandContext(ctx, "git", archiveArgs...)       //nolint:gosec // rev is one argv element and cannot be an option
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
		return fmt.Errorf("git archive %s: %w: %s", rev, gitWait, strings.TrimSpace(archiveErr.String()))
	}
	if tarWait != nil {
		return fmt.Errorf("tar -x into %s: %w: %s", dest, tarWait, strings.TrimSpace(untarErr.String()))
	}
	return nil
}

// workingVendorClean reports whether repo/vendor has no staged, unstaged, or
// untracked changes.
func workingVendorClean(ctx context.Context, repo string) bool {
	// --no-optional-locks avoids racing the shared index lock; --untracked-files=normal
	// prevents a user's status.showUntrackedFiles=no from hiding dirty files.
	status := exec.CommandContext(ctx, "git", "--no-optional-locks", "-C", repo, "status", "--porcelain", "--untracked-files=normal", "--", "vendor") //nolint:gosec // constant pathspec
	out, err := status.Output()
	// refuse-by-default: guards resolveVendorSymlink -- cannot prove vendor/ matches HEAD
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
		// refuse-by-default: guards resolveVendorSymlink -- absent tree or git error means do not symlink
		return "", false
	}
	id := strings.TrimSpace(string(out))
	if id == "" {
		return "", false
	}
	kindOut, err := exec.CommandContext(ctx, "git", "-C", repo, "cat-file", "-t", id).Output() //nolint:gosec // id is a verified git object id
	if err != nil {
		// refuse-by-default: guards resolveVendorSymlink -- git error means do not symlink
		return "", false
	}
	if strings.TrimSpace(string(kindOut)) != "tree" {
		// refuse-by-default: guards resolveVendorSymlink -- non-tree object means do not symlink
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
