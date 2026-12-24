// Design: docs/architecture/testing/tracked-build-gate.md -- the shared export materializes exactly what git holds.
// Goal: prove Commit writes the named commit's tree, byte for byte, and nothing
// the working tree or a later commit holds, and that it refuses what it cannot
// export.
// Method: build a two-commit repository with an uncommitted edit on top, export
// the first commit, and compare the exported tree with the files that commit
// recorded.
package export

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/le/repo/objects"
)

// gitIn runs git in repo with every user and system config shut out, so the
// fixture neither signs nor reads the developer's settings.
func gitIn(t *testing.T, repo string, args ...string) {
	t.Helper()
	command := exec.CommandContext(t.Context(), "git", append([]string{"-C", repo}, args...)...) //nolint:gosec // test-owned argv
	command.Env = append(os.Environ(),
		"GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=fixture", "GIT_AUTHOR_EMAIL=fixture@example.invalid",
		"GIT_COMMITTER_NAME=fixture", "GIT_COMMITTER_EMAIL=fixture@example.invalid",
	)
	out, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, out)
	}
}

// writeFiles writes each path to its content under root.
func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for path, content := range files {
		full := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// treeOf reads every regular file under root, keyed by its slash path,
// following symlinked directories so a symlinked vendor tree is compared by
// its contents.
func treeOf(t *testing.T, root string) map[string]string {
	t.Helper()
	found := map[string]string{}
	visited := map[string]bool{}
	if err := walkTree(root, "", visited, found); err != nil {
		t.Fatal(err)
	}
	return found
}

func walkTree(dir, prefix string, visited map[string]bool, found map[string]string) error {
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	if visited[realDir] {
		return nil
	}
	visited[realDir] = true
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		rel := filepath.Join(prefix, entry.Name())
		if entry.Type()&fs.ModeSymlink != 0 {
			info, statErr := os.Stat(path)
			if statErr != nil {
				return statErr
			}
			if info.IsDir() {
				if err := walkTree(path, rel, visited, found); err != nil {
					return err
				}
				continue
			}
		} else if entry.IsDir() {
			if err := walkTree(path, rel, visited, found); err != nil {
				return err
			}
			continue
		}
		content, readErr := os.ReadFile(path) //nolint:gosec // the test's own export
		if readErr != nil {
			return readErr
		}
		found[filepath.ToSlash(rel)] = string(content)
	}
	return nil
}

func TestExportHelperMaterialisesCommit(t *testing.T) {
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q")

	first := map[string]string{
		"go.mod":             "module example.invalid/fixture\n",
		"internal/a/a.go":    "package a\n",
		"vendor/modules.txt": "# vendored\n",
	}
	writeFiles(t, repo, first)
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "first")

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	firstCommit, err := objects.Resolve(ctx, repo, "HEAD")
	if err != nil {
		t.Fatalf("resolve the first commit: %v", err)
	}

	// A later commit edits one file and deletes another, and the working tree
	// carries an uncommitted file: none of it may reach the export of the
	// first commit.
	writeFiles(t, repo, map[string]string{"internal/a/a.go": "package a // edited\n", "later.txt": "later\n"})
	gitIn(t, repo, "rm", "-q", "go.mod")
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "second")
	writeFiles(t, repo, map[string]string{"uncommitted.txt": "working tree only\n"})

	dest := t.TempDir()
	if err := Commit(ctx, repo, firstCommit, dest); err != nil {
		t.Fatalf("export the first commit: %v", err)
	}
	got := treeOf(t, dest)
	if len(got) != len(first) {
		t.Errorf("the export holds %d files, want the %d the first commit recorded: %v", len(got), len(first), got)
	}
	for path, want := range first {
		if got[path] != want {
			t.Errorf("%s exported as %q, want %q", path, got[path], want)
		}
	}

	// The same directory now holds a tree, so a second export into it is
	// refused: tar would leave behind any file the second commit deleted.
	if err := Commit(ctx, repo, firstCommit, dest); err == nil {
		t.Error("an export into a non-empty directory was accepted")
	}
}

func TestExportHelperRefusesWhatItCannotExport(t *testing.T) {
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q")
	writeFiles(t, repo, map[string]string{"a.txt": "a\n"})
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "only")

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	cases := []struct {
		name     string
		revision string
	}{
		{"an unknown revision", "no-such-revision"},
		{"a revision git would read as an option", "--remote=elsewhere"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dest := t.TempDir()
			err := Commit(ctx, repo, tc.revision, dest)
			if err == nil {
				t.Fatalf("Commit(%q) exported something", tc.revision)
			}
			if !strings.Contains(err.Error(), tc.revision) {
				t.Errorf("the refusal does not name the revision %q: %v", tc.revision, err)
			}
			if left := treeOf(t, dest); len(left) != 0 {
				t.Errorf("a refused export left files behind: %v", left)
			}
		})
	}
}

// VALIDATES: Commit symlinks vendor/ to repo/vendor when commit's vendor tree
// matches a clean HEAD, and os.RemoveAll(dest) leaves repo/vendor intact.
// PREVENTS: copying ~132 MB of vendored files on every commit compile export.
func TestExportCommitSymlinksUnchangedCleanVendor(t *testing.T) {
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q")
	writeFiles(t, repo, map[string]string{
		"go.mod":             "module example.invalid/fixture\n\ngo 1.22\n",
		"main.go":            "package main\nfunc main() {}\n",
		"vendor/modules.txt": "# vendored\n",
	})
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "initial")

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	headCommit, err := objects.Resolve(ctx, repo, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	if err := Commit(ctx, repo, headCommit, dest); err != nil {
		t.Fatalf("export HEAD: %v", err)
	}
	vendorInfo, err := os.Lstat(filepath.Join(dest, "vendor"))
	if err != nil {
		t.Fatalf("lstat dest/vendor: %v", err)
	}
	if vendorInfo.Mode()&fs.ModeSymlink == 0 {
		t.Fatalf("dest/vendor is not a symlink despite matching clean HEAD")
	}
	target, err := os.Readlink(filepath.Join(dest, "vendor"))
	if err != nil {
		t.Fatal(err)
	}
	wantTarget, err := filepath.Abs(filepath.Join(repo, "vendor"))
	if err != nil {
		t.Fatal(err)
	}
	if target != wantTarget {
		t.Fatalf("dest/vendor links to %q, want %q", target, wantTarget)
	}
	if data, err := os.ReadFile(filepath.Join(dest, "vendor", "modules.txt")); err != nil || string(data) != "# vendored\n" {
		t.Fatalf("read dest/vendor/modules.txt through symlink: data=%q err=%v", data, err)
	}
	if err := os.RemoveAll(dest); err != nil {
		t.Fatalf("remove export: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(repo, "vendor", "modules.txt")); err != nil || string(data) != "# vendored\n" {
		t.Fatalf("repo/vendor damaged after RemoveAll(dest): data=%q err=%v", data, err)
	}
}

// VALIDATES: Commit extracts vendor/ from the archive whenever vendor/ has an
// uncommitted edit or commit's vendor tree differs from HEAD.
// PREVENTS: leaking dirty or wrong-revision vendored code into an export.
func TestExportCommitExtractsVendorWhenDirtyOrDifferent(t *testing.T) {
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q")
	writeFiles(t, repo, map[string]string{
		"go.mod":             "module example.invalid/fixture\n",
		"vendor/modules.txt": "# v1\n",
	})
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "v1")
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	v1, err := objects.Resolve(ctx, repo, "HEAD")
	if err != nil {
		t.Fatal(err)
	}

	writeFiles(t, repo, map[string]string{"vendor/modules.txt": "# v2\n"})
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "v2")
	v2, err := objects.Resolve(ctx, repo, "HEAD")
	if err != nil {
		t.Fatal(err)
	}

	// Case 1: exporting v1 while HEAD is v2 must extract v1's real directory.
	destV1 := t.TempDir()
	if err := Commit(ctx, repo, v1, destV1); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(filepath.Join(destV1, "vendor")); err != nil || info.Mode()&fs.ModeSymlink != 0 {
		t.Fatalf("old commit vendor should not be symlinked: info=%v err=%v", info, err)
	}
	if data, err := os.ReadFile(filepath.Join(destV1, "vendor", "modules.txt")); err != nil || string(data) != "# v1\n" {
		t.Fatalf("v1 vendor/modules.txt = %q, err=%v", data, err)
	}

	// Case 2: dirty vendor/ in working tree must extract HEAD's real directory.
	writeFiles(t, repo, map[string]string{"vendor/modules.txt": "# dirty\n"})
	destDirty := t.TempDir()
	if err := Commit(ctx, repo, v2, destDirty); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(filepath.Join(destDirty, "vendor")); err != nil || info.Mode()&fs.ModeSymlink != 0 {
		t.Fatalf("dirty working-tree vendor should not be symlinked: info=%v err=%v", info, err)
	}
	if data, err := os.ReadFile(filepath.Join(destDirty, "vendor", "modules.txt")); err != nil || string(data) != "# v2\n" {
		t.Fatalf("dirty export vendor/modules.txt = %q, err=%v", data, err)
	}

	// Case 3: untracked file under vendor/ must extract HEAD's real directory.
	writeFiles(t, repo, map[string]string{"vendor/modules.txt": "# v2\n", "vendor/extra.go": "package extra\n"})
	destUntracked := t.TempDir()
	if err := Commit(ctx, repo, v2, destUntracked); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(filepath.Join(destUntracked, "vendor")); err != nil || info.Mode()&fs.ModeSymlink != 0 {
		t.Fatalf("untracked file under vendor/ should not be symlinked: info=%v err=%v", info, err)
	}
	if _, err := os.Stat(filepath.Join(destUntracked, "vendor", "extra.go")); err == nil {
		t.Fatalf("untracked vendor/extra.go leaked into export")
	}
}
