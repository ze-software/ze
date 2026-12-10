// Related: treehash.go -- the fingerprint these tests drive from its entry point
//
// VALIDATES: the native tree hash includes the commit, tracked diff, and sorted
// untracked-file fingerprints required by job admission and verify certificates.
// PREVENTS: attachment to a run that never saw the asker's tree.

package job

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func fixtureInputHash(t *testing.T, root, label string) string {
	t.Helper()
	hash, err := InputHash(root, label)
	if err != nil {
		t.Fatalf("InputHash(%q): %v", label, err)
	}
	return hash
}

// TestInputHashRefusesMeasurementErrors distinguishes operational failures
// from a measured deletion, for both declared and whole-tree input labels.
func TestInputHashRefusesMeasurementErrors(t *testing.T) {
	for _, label := range []string{LintLabel, "whole-tree"} {
		t.Run(label, func(t *testing.T) {
			if hash, err := InputHash(outsideAnyRepository(t), label); err == nil || hash != "" {
				t.Fatalf("non-repository hash = %q, error %v", hash, err)
			}
			t.Run("git-index", func(t *testing.T) {
				root := fixtureRepo(t)
				write(t, root, ".git/index", "not a Git index")
				if hash, err := InputHash(root, label); err == nil || hash != "" {
					t.Fatalf("failed Git query hash = %q, error %v", hash, err)
				}
			})
			t.Run("unreadable-input", func(t *testing.T) {
				root := fixtureRepo(t)
				if err := os.Symlink("loop.go", filepath.Join(root, "loop.go")); err != nil {
					t.Fatalf("make unreadable input: %v", err)
				}
				hash, err := InputHash(root, label)
				if err == nil || hash != "" {
					t.Fatalf("unreadable input hash = %q, error %v", hash, err)
				}
				if !strings.Contains(err.Error(), "loop.go") {
					t.Fatalf("input error does not name the path: %v", err)
				}
			})
		})
	}
}

// TestInputHashIncludesDeletedInputs proves that an actual ENOENT remains a
// measured state, not the operational-error refusal above.
func TestInputHashIncludesDeletedInputs(t *testing.T) {
	root := fixtureRepo(t)
	before := fixtureInputHash(t, root, LintLabel)
	if err := os.Remove(filepath.Join(root, "tracked.txt")); err != nil {
		t.Fatalf("delete tracked fixture input: %v", err)
	}
	after := fixtureInputHash(t, root, LintLabel)
	if after == before {
		t.Fatal("a tracked deletion did not change the input fingerprint")
	}
	if again := fixtureInputHash(t, root, LintLabel); again != after {
		t.Fatal("an unchanged deletion did not retain its fingerprint")
	}
}

// TestAdmissionRefusesUnmeasuredInputs exercises initial admission and the
// remeasurement after waiting. Neither can claim or share a successful digest.
func TestAdmissionRefusesUnmeasuredInputs(t *testing.T) {
	detach(t)
	adm := admission(t, outsideAnyRepository(t))
	if ticket, err := adm.Admit(LintLabel, []string{"fixture"}); err == nil || ticket != nil {
		t.Fatalf("unmeasured admission = %#v, error %v", ticket, err)
	}
	waited := &pending{label: LintLabel, key: "same-work", mayAttach: true, treeStale: true}
	held := entry{state: "running", label: LintLabel, key: "same-work", tree: "old-inputs"}
	if shared, err := adm.shares(waited, held); err == nil || shared {
		t.Fatalf("unmeasured sharing = %v, error %v", shared, err)
	}
	if ticket, err := adm.queue(t.Context(), waited); err == nil || ticket != nil {
		t.Fatalf("unmeasured queued claim = %#v, error %v", ticket, err)
	}
}

// TestTreeHashMatchesTheFixtureTranscript builds the specified byte stream
// independently from TreeHash and compares the resulting digest.
func TestTreeHashMatchesTheFixtureTranscript(t *testing.T) {
	repo := fixtureRepo(t)

	want := fixtureTreeHash(t, repo)
	if got := TreeHash(repo); got != want {
		t.Errorf("TreeHash = %s, fixture transcript says %s", got, want)
	}
}

// TestTreeHashSeesEveryFixtureChange is the discrimination half: a hash that
// answered a constant would pass no matter how its transcript was assembled.
func TestTreeHashSeesEveryFixtureChange(t *testing.T) {
	repo := fixtureRepo(t)
	before := TreeHash(repo)

	steps := []struct {
		name string
		do   func()
	}{
		{"a tracked file changes", func() { write(t, repo, "tracked.txt", "moved") }},
		{"an untracked file appears", func() { write(t, repo, "fresh.txt", "new") }},
		{"an untracked file changes", func() { write(t, repo, "fresh.txt", "newer") }},
	}

	seen := map[string]bool{before: true}
	for _, step := range steps {
		step.do()
		got := TreeHash(repo)
		if seen[got] {
			t.Errorf("%s: the hash did not move", step.name)
		}
		if want := fixtureTreeHash(t, repo); got != want {
			t.Errorf("%s: TreeHash = %s, fixture transcript says %s", step.name, got, want)
		}
	}
}

// TestTreeHashIgnoresWhatGitIgnores verifies the property required by the
// registry. The jobs directory is under tmp/, which is ignored. Therefore,
// writing an entry must not change the tree hash. If each admission changed
// the hash, two askers of one question would never match the same tree.
func TestTreeHashIgnoresWhatGitIgnores(t *testing.T) {
	repo := fixtureRepo(t)
	before := TreeHash(repo)

	if err := os.MkdirAll(filepath.Join(repo, JobsDir), 0o755); err != nil {
		t.Fatalf("make the jobs directory: %v", err)
	}
	write(t, repo, filepath.Join(JobsDir, "probe.job"), "LABEL=probe\n")

	if got := TreeHash(repo); got != before {
		t.Error("admitting a job moved the tree hash, so no two askers would ever attach")
	}
}

// TestTreeHashOutsideARepositoryIsStillAnAnswer pins the NO_HEAD stand-in.
func TestTreeHashOutsideARepositoryIsStillAnAnswer(t *testing.T) {
	dir := outsideAnyRepository(t)
	wantBytes := sha256.Sum256([]byte("NO_HEAD\n"))
	want := hex.EncodeToString(wantBytes[:])
	if got := TreeHash(dir); got != want {
		t.Errorf("TreeHash outside a repository = %q, want %q", got, want)
	}
}

// TestDirtyManifestMatchesTheStateFileFixture pins the per-path half of the
// verification certificate. It covers changed, untracked, ignored, and deleted
// paths.
func TestDirtyManifestMatchesTheStateFileFixture(t *testing.T) {
	repo := fixtureRepo(t)
	manifest, err := DirtyManifest(repo)
	if err != nil {
		t.Fatalf("DirtyManifest: %v", err)
	}

	for _, rel := range []string{"changed.txt", "untracked.txt"} {
		want, err := fileHash(filepath.Join(repo, rel))
		if err != nil {
			t.Fatalf("hash fixture %s: %v", rel, err)
		}
		if got := manifest[rel]; got != want {
			t.Errorf("manifest[%q] = %q, want %q", rel, got, want)
		}
	}
	if _, exists := manifest[filepath.Join("tmp", "ignored.txt")]; exists {
		t.Error("the dirty manifest included an ignored path")
	}

	if err := os.Remove(filepath.Join(repo, "changed.txt")); err != nil {
		t.Fatal(err)
	}
	after, err := DirtyManifest(repo)
	if err != nil {
		t.Fatalf("DirtyManifest after the deletion: %v", err)
	}
	if got := after["changed.txt"]; got != "MISSING" {
		t.Errorf("deleted path fingerprint = %q, want MISSING", got)
	}
}

// TestDirtyManifestRefusesAnUnlistedTree proves a failed listing is reported,
// never answered as an empty manifest that every path would match.
func TestDirtyManifestRefusesAnUnlistedTree(t *testing.T) {
	repo := fixtureRepo(t)
	write(t, repo, ".git/index", "not a Git index")
	if manifest, err := DirtyManifest(repo); err == nil {
		t.Fatalf("an unlisted tree answered the manifest %v", manifest)
	}
	if snapshot := SnapshotTree(repo); snapshot.ManifestErr == nil {
		t.Fatalf("SnapshotTree hid the failed listing: %#v", snapshot)
	}
}

// fixtureRepo builds a checkout holding one of each thing the hash is defined
// over, and answers its path.
func fixtureRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()

	runGit(t, dir, "init", "--quiet")
	runGit(t, dir, "config", "user.email", "test@example.com")
	runGit(t, dir, "config", "user.name", "test")
	runGit(t, dir, "config", "commit.gpgsign", "false")

	write(t, dir, ".gitignore", "tmp/\n")
	write(t, dir, "tracked.txt", "one")
	write(t, dir, "changed.txt", "two")
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "--quiet", "-m", "fixture")

	write(t, dir, "changed.txt", "two, changed")
	write(t, dir, "untracked.txt", "three")
	write(t, dir, filepath.Join("tmp", "ignored.txt"), "four")
	return dir
}

// outsideAnyRepository answers a fresh directory in which git finds no
// repository. A t.TempDir() can lie inside one, because a developer's
// GOTMPDIR can sit in a repository, so git's upward search would answer that
// repository's HEAD. GIT_CEILING_DIRECTORIES stops the search at the
// directory's parent: git still looks in the directory it starts in, so the
// ceiling is the nearest proper ancestor. The code under test sets no
// environment on its git commands and inherits this one. The setup refuses
// itself when git still finds a repository there, so a failed ceiling never
// reads as the code's red.
func outsideAnyRepository(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(dir))
	cmd := exec.CommandContext(t.Context(), "git", "rev-parse", "--git-dir")
	cmd.Dir = dir
	if out, err := cmd.Output(); err == nil {
		t.Fatalf("setup: git still finds the repository %q from %s", strings.TrimSpace(string(out)), dir)
	}
	return dir
}

// fixtureTreeHash assembles the specified hash transcript independently of the
// production helpers. Every Git command succeeds in fixtureRepo.
func fixtureTreeHash(t *testing.T, dir string) string {
	t.Helper()
	sum := sha256.New()
	for _, args := range [][]string{
		{"rev-parse", "HEAD"},
		{"diff", "HEAD"},
	} {
		if _, err := sum.Write(runGitOutput(t, dir, args...)); err != nil {
			t.Fatal(err)
		}
	}
	untracked := strings.Split(strings.TrimSuffix(string(runGitOutput(t, dir, "ls-files", "-o", "--exclude-standard")), "\n"), "\n")
	slices.Sort(untracked)
	for _, rel := range untracked {
		if rel == "" {
			continue
		}
		if _, err := sum.Write([]byte(rel + "\n")); err != nil {
			t.Fatal(err)
		}
		content, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
		fingerprint := "MISSING"
		if err == nil {
			digest := sha256.Sum256(content)
			fingerprint = hex.EncodeToString(digest[:])
		}
		if _, err := sum.Write([]byte(fingerprint + "\n")); err != nil {
			t.Fatal(err)
		}
	}
	return hex.EncodeToString(sum.Sum(nil))
}

// git runs one git command in a fixture tree.
func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v in %s: %v: %s", args, dir, err, out)
	}
}

func runGitOutput(t *testing.T, dir string, args ...string) []byte {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v in %s: %v", args, dir, err)
	}
	return out
}

// write puts one file in a fixture tree, making its directory when it has to.
func write(t *testing.T, dir, rel, body string) {
	t.Helper()
	path := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("make %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}
