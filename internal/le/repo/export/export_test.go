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

// VALIDATES: when repo/cache exists, Commit caches commit:vendor under
// cache/export-vendor/<tree-sha> and symlinks dest/vendor there even when
// repo/vendor has dirty or untracked edits or commit differs from HEAD.
// PREVENTS: a single uncommitted edit under vendor/ disabling the vendor
// symlink shortcut for every session and forcing repeated ~132 MB extractions.
func TestExportCommitCachesVendorByTreeHashWhenDirty(t *testing.T) {
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, "cache"), 0o750); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "init", "-q")
	writeFiles(t, repo, map[string]string{
		".gitignore":         "cache/\n",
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

	// Dirty and untracked edits under repo/vendor must never leak, yet
	// dest/vendor must still symlink into cache/export-vendor/<v2-tree-sha>.
	writeFiles(t, repo, map[string]string{
		"vendor/modules.txt":  "# dirty\n",
		"vendor/untracked.go": "package untracked\n",
	})

	destDirty := t.TempDir()
	if err := Commit(ctx, repo, v2, destDirty); err != nil {
		t.Fatalf("export v2 with dirty vendor: %v", err)
	}
	v2Tree, ok := gitTreeObject(ctx, repo, v2+":vendor")
	if !ok {
		t.Fatal("missing v2 vendor tree")
	}
	wantV2Cache, err := filepath.Abs(filepath.Join(repo, "cache", vendorCacheDir, v2Tree))
	if err != nil {
		t.Fatal(err)
	}
	target, err := os.Readlink(filepath.Join(destDirty, "vendor"))
	if err != nil {
		t.Fatalf("dest/vendor should symlink to cached vendor tree: %v", err)
	}
	if target != wantV2Cache {
		t.Fatalf("dest/vendor links to %q, want %q", target, wantV2Cache)
	}
	if data, err := os.ReadFile(filepath.Join(destDirty, "vendor", "modules.txt")); err != nil || string(data) != "# v2\n" {
		t.Fatalf("cached vendor/modules.txt = %q, err=%v", data, err)
	}
	if _, err := os.Stat(filepath.Join(destDirty, "vendor", "untracked.go")); err == nil {
		t.Fatalf("untracked vendor file leaked into cached vendor")
	}

	// Exporting older commit v1 caches under its own tree SHA without colliding.
	destV1 := t.TempDir()
	if err := Commit(ctx, repo, v1, destV1); err != nil {
		t.Fatalf("export v1: %v", err)
	}
	v1Tree, ok := gitTreeObject(ctx, repo, v1+":vendor")
	if !ok {
		t.Fatal("missing v1 vendor tree")
	}
	wantV1Cache, err := filepath.Abs(filepath.Join(repo, "cache", vendorCacheDir, v1Tree))
	if err != nil {
		t.Fatal(err)
	}
	targetV1, err := os.Readlink(filepath.Join(destV1, "vendor"))
	if err != nil {
		t.Fatalf("destV1/vendor should symlink to cached v1 vendor tree: %v", err)
	}
	if targetV1 != wantV1Cache {
		t.Fatalf("destV1/vendor links to %q, want %q", targetV1, wantV1Cache)
	}
	if data, err := os.ReadFile(filepath.Join(destV1, "vendor", "modules.txt")); err != nil || string(data) != "# v1\n" {
		t.Fatalf("cached v1 vendor/modules.txt = %q, err=%v", data, err)
	}
	if err := os.RemoveAll(destDirty); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(wantV2Cache, "modules.txt")); err != nil || string(data) != "# v2\n" {
		t.Fatalf("cache damaged after RemoveAll(dest): data=%q err=%v", data, err)
	}
}

// VALIDATES: pruneVendorCache keeps the newest keep entries including active
// and leaves dotfiles (.lock, .tmp-*) untouched.
// PREVENTS: unbounded disk growth under cache/export-vendor/.
func TestPruneVendorCacheBoundsEntries(t *testing.T) {
	root := t.TempDir()
	base := time.Now().Add(-10 * time.Minute)
	dirs := []string{"aaaa", "bbbb", "cccc", "dddd", "eeee"}
	for i, name := range dirs {
		p := filepath.Join(root, name)
		if err := os.Mkdir(p, 0o750); err != nil {
			t.Fatal(err)
		}
		ts := base.Add(time.Duration(i) * time.Minute)
		if err := os.Chtimes(p, ts, ts); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, ".lock"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, ".tmp-inflight"), 0o750); err != nil {
		t.Fatal(err)
	}

	pruneVendorCache(root, "aaaa", 3)

	// Expect active "aaaa" plus the 2 newest ("eeee", "dddd"), and both dotfiles.
	for _, keep := range []string{"aaaa", "dddd", "eeee", ".lock", ".tmp-inflight"} {
		if _, err := os.Lstat(filepath.Join(root, keep)); err != nil {
			t.Errorf("expected %s to remain after prune: %v", keep, err)
		}
	}
	for _, drop := range []string{"bbbb", "cccc"} {
		if _, err := os.Lstat(filepath.Join(root, drop)); err == nil {
			t.Errorf("expected stale %s to be pruned", drop)
		}
	}
}

// VALIDATES: CommitBuildInputs skips non-Go trees (standards/, plan/, docs/,
// third_party/, non-Go fixtures in test/, and nested modules) while keeping
// root-module Go packages, sibling files in mixed Go package dirs, and vendor/.
// PREVENTS: unpacking ~18,600 non-Go files on every commit compile and lint.
func TestExportCommitBuildInputsFiltersNonGoTrees(t *testing.T) {
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q")
	writeFiles(t, repo, map[string]string{
		"go.mod":                       "module example.invalid/fixture\n",
		".golangci.yml":                "version: \"2\"\n",
		"internal/a/a.go":              "package a\n",
		"cmd/ze/main.go":               "package main\n",
		"vendor/modules.txt":           "# v1\n",
		"standards/rfc/full/rfc1.txt":  "rfc\n",
		"plan/spec-one.md":             "spec\n",
		"docs/guide.md":                "doc\n",
		"third_party/mod/go.mod":       "module third\n",
		"third_party/mod/x.go":         "package mod\n",
		"test/plugin/huge.ci":          "ci\n",
		"test/integration/it_test.go":  "package integration\n",
		"test/integration/fixture.txt": "embed-sibling\n",
		"deploy/appliance/sub/go.mod":  "module nested\n",
		"deploy/appliance/sub/main.go": "package main\n",
		"deploy/docker/tags_test.go":   "package docker\n",
	})
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "mixed")

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	commit, err := objects.Resolve(ctx, repo, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	if err := CommitBuildInputs(ctx, repo, commit, dest); err != nil {
		t.Fatalf("CommitBuildInputs: %v", err)
	}
	got := treeOf(t, dest)

	wantPresent := []string{
		"go.mod",
		".golangci.yml",
		"internal/a/a.go",
		"cmd/ze/main.go",
		"vendor/modules.txt",
		"test/integration/it_test.go",
		"test/integration/fixture.txt",
		"deploy/docker/tags_test.go",
	}
	for _, p := range wantPresent {
		if _, ok := got[p]; !ok {
			t.Errorf("CommitBuildInputs omitted required build input %s", p)
		}
	}
	wantAbsent := []string{
		"standards/rfc/full/rfc1.txt",
		"plan/spec-one.md",
		"docs/guide.md",
		"third_party/mod/go.mod",
		"third_party/mod/x.go",
		"test/plugin/huge.ci",
		"deploy/appliance/sub/go.mod",
		"deploy/appliance/sub/main.go",
	}
	for _, p := range wantAbsent {
		if _, ok := got[p]; ok {
			t.Errorf("CommitBuildInputs unexpectedly included non-build file %s", p)
		}
	}
}

// VALIDATES: CommitExcluding omits named top-level entries including vendor/.
// PREVENTS: non-compile gates such as rfcgaps from unpacking or linking vendor/.
func TestExportCommitExcludingOmitsNamedEntries(t *testing.T) {
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q")
	writeFiles(t, repo, map[string]string{
		"internal/a/a.go":          "package a\n",
		"standards/rfc/short/a.md": "summary\n",
		"vendor/modules.txt":       "# v1\n",
		"third_party/tool/README":  "tp\n",
	})
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "initial")

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	commit, err := objects.Resolve(ctx, repo, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	if err := CommitExcluding(ctx, repo, commit, dest, "vendor", "third_party"); err != nil {
		t.Fatalf("CommitExcluding: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(dest, "vendor")); err == nil {
		t.Fatal("vendor should be completely omitted when excluded")
	}
	got := treeOf(t, dest)
	if _, ok := got["standards/rfc/short/a.md"]; !ok {
		t.Errorf("standards/rfc/short/a.md missing from CommitExcluding export")
	}
	if _, ok := got["third_party/tool/README"]; ok {
		t.Errorf("third_party/tool/README should be excluded")
	}
}

// VALIDATES: acquireExportLock serializes concurrent unpackers and respects
// context deadlines when another holder owns cache/export.lock.
// PREVENTS: overlapping commits from deadlocking past their timeout or
// thrashing disk simultaneously.
func TestExportLockSerializesAndHonorsContext(t *testing.T) {
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, "cache"), 0o750); err != nil {
		t.Fatal(err)
	}
	release, err := acquireExportLock(t.Context(), repo)
	if err != nil {
		t.Fatalf("first acquireExportLock: %v", err)
	}
	shortCtx, cancel := context.WithTimeout(t.Context(), 80*time.Millisecond)
	defer cancel()
	if _, err := acquireExportLock(shortCtx, repo); err == nil {
		t.Fatal("second acquireExportLock succeeded while lock was held")
	}
	release()

	release2, err := acquireExportLock(t.Context(), repo)
	if err != nil {
		t.Fatalf("acquireExportLock after release: %v", err)
	}
	release2()
}

// VALIDATES: both ensureCachedVendor and acquireExportLock activate when
// repo/cache is a symlink to an external directory, matching Ze's real
// checkout layout (`cache -> ~/.cache/ze`).
// PREVENTS: os.Lstat treating the symlinked cache/ as non-directory and
// silently disabling the vendor cache and unpack lock on the real checkout.
func TestExportCommitCachesVendorAndLocksThroughSymlinkedCache(t *testing.T) {
	repo := t.TempDir()
	externalCache := t.TempDir()
	if err := os.Symlink(externalCache, filepath.Join(repo, "cache")); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "init", "-q")
	writeFiles(t, repo, map[string]string{
		".gitignore":         "cache\n",
		"go.mod":             "module example.invalid/fixture\n",
		"vendor/modules.txt": "# v1\n",
	})
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "v1")

	// Dirty vendor/ so only the content-addressed cache can supply a symlink.
	writeFiles(t, repo, map[string]string{"vendor/modules.txt": "# dirty\n"})

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	v1, err := objects.Resolve(ctx, repo, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	if err := Commit(ctx, repo, v1, dest); err != nil {
		t.Fatalf("Commit through symlinked cache: %v", err)
	}
	v1Tree, ok := gitTreeObject(ctx, repo, v1+":vendor")
	if !ok {
		t.Fatal("missing v1 vendor tree")
	}
	target, err := os.Readlink(filepath.Join(dest, "vendor"))
	if err != nil {
		t.Fatalf("dest/vendor was not symlinked through symlinked cache: %v", err)
	}
	if !strings.HasSuffix(target, filepath.Join("cache", vendorCacheDir, v1Tree)) {
		t.Fatalf("dest/vendor links to %q, want suffix %q", target, filepath.Join("cache", vendorCacheDir, v1Tree))
	}
	if _, err := os.Stat(filepath.Join(externalCache, exportLockFile)); err != nil {
		t.Fatalf("export.lock was not created under symlinked cache target: %v", err)
	}
}
