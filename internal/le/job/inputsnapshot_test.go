// Related: inputsnapshot.go -- the scoped input-change question these tests drive
//
// VALIDATES: ChangedInputs names a changed path only when the caller's
// population reaches it, and judges content rather than the commit, so another
// session's edit or commit outside that population changes nothing.
// PREVENTS: a scoped lint or a scoped verify PASS refusing for an edit it never
// reads, and either accepting a state whose own inputs moved under it.

package job

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	yangglue "github.com/ze-software/ze/internal/le/yang/glue"
)

// reachesOnly answers a population holding exactly the named paths.
func reachesOnly(paths ...string) func(string) bool {
	return func(rel string) bool { return slices.Contains(paths, rel) }
}

func fixtureSnapshot(t *testing.T, root string) InputSnapshot {
	t.Helper()
	snapshot, err := SnapshotInputs(root, LintLabel)
	if err != nil {
		t.Fatalf("SnapshotInputs: %v", err)
	}
	return snapshot
}

func fixtureChanged(t *testing.T, root string, start InputSnapshot, reaches func(string) bool) []InputChange {
	t.Helper()
	changed, err := ChangedInputs(root, start, reaches)
	if err != nil {
		t.Fatalf("ChangedInputs: %v", err)
	}
	return changed
}

// TestLintMeasuresIgnoredCompiledYANG checks sharing and planning after the
// generator publishes a local cache outside Git's dirty-path population.
func TestLintMeasuresIgnoredCompiledYANG(t *testing.T) {
	const artifact = "internal/component/config/yang/coreyang/compiled.go"
	const manifest = "internal/component/config/yang/compiled-sources.json"
	const source = "package coreyang\n"
	root := fixtureRepo(t)
	write(t, root, ".gitignore", "/"+artifact+"\n/"+manifest+"\n")
	write(t, root, manifest, `{
		"format": 1,
		"sources": {},
		"compiler": {"go.mod": "0000000000000000000000000000000000000000000000000000000000000000"},
		"artifacts": {"`+artifact+`": "0000000000000000000000000000000000000000000000000000000000000000"}
	}`)
	write(t, root, artifact, source)
	before := fixtureInputHash(t, root, LintLabel)
	start := fixtureSnapshot(t, root)
	wholeTree := fixtureInputHash(t, root, "whole-tree")
	write(t, root, artifact, source+"// edited\n")
	if got := fixtureInputHash(t, root, LintLabel); got == before {
		t.Error("editing the ignored YANG artifact kept the lint fingerprint")
	}
	want := []InputChange{{Path: artifact, Kind: ChangedContent}}
	if got := fixtureChanged(t, root, start, reachesOnly(artifact)); !slices.Equal(got, want) {
		t.Errorf("editing the YANG artifact changed %v, want %v", got, want)
	}
	if got := fixtureChanged(t, root, start, reachesOnly("tracked.txt")); len(got) != 0 {
		t.Errorf("unrelated scope saw the YANG artifact edit: %v", got)
	}
	if got := fixtureInputHash(t, root, "whole-tree"); got != wholeTree {
		t.Error("editing the ignored YANG artifact changed an unrelated label's fingerprint")
	}
	write(t, root, artifact, source)
	if got := fixtureInputHash(t, root, LintLabel); got != before {
		t.Error("restoring the original YANG bytes did not restore the input fingerprint")
	}
	if err := os.Remove(filepath.Join(root, filepath.FromSlash(artifact))); err != nil {
		t.Fatal(err)
	}
	if got := fixtureChanged(t, root, start, reachesOnly(artifact)); !slices.Equal(got, want) {
		t.Errorf("deleting the YANG artifact changed %v, want %v", got, want)
	}
	if got := fixtureInputHash(t, root, LintLabel); got == before {
		t.Error("deleting the ignored YANG artifact kept the lint fingerprint")
	}
	if err := os.Symlink(filepath.Join(root, "tracked.txt"), filepath.Join(root, filepath.FromSlash(artifact))); err != nil {
		t.Fatal(err)
	}
	if hash, err := InputHash(root, LintLabel); err == nil || !strings.Contains(err.Error(), artifact) {
		t.Errorf("a replaced generated symlink answered hash %q and error %v, want an input refusal naming %s", hash, err, artifact)
	}
}

// TestLintAcceptsATrackedFileTheIgnoreRulesMatch hands the guard a tracked file
// a .gitignore pattern also matches, then an untracked one beside it.
//
// VALIDATES: git's index decides a path its ignore rules match, so the tracked
// file is accepted and only the untracked one is refused by name.
// PREVENTS: the quick query over the rules alone deciding the refusal, which
// would refuse a file the fingerprint does read.
func TestLintAcceptsATrackedFileTheIgnoreRulesMatch(t *testing.T) {
	const tracked, untracked = "built/tracked.go", "built/untracked.go"
	root := fixtureRepo(t)
	write(t, root, tracked, "package built\n")
	runGit(t, root, "add", tracked)
	write(t, root, ".gitignore", "/built/*.go\n")
	selected := map[string]bool{tracked: true}
	if err := CheckLintInputs(root, selected, LintYANGInputs{}); err != nil {
		t.Fatalf("a tracked file the ignore rules match was refused: %v", err)
	}
	write(t, root, untracked, "package built\n")
	selected[untracked] = true
	err := CheckLintInputs(root, selected, LintYANGInputs{})
	if err == nil {
		t.Fatalf("the ignored input %s was accepted", untracked)
	}
	if !strings.Contains(err.Error(), untracked) {
		t.Errorf("the refusal does not name %s: %v", untracked, err)
	}
	if strings.Contains(err.Error(), tracked) {
		t.Errorf("the refusal names the tracked file %s: %v", tracked, err)
	}
}

// TestLintAdmitsOnlyPreparedYANGArtifacts verifies the actual generator's
// files are the only ignored Go inputs the guard accepts.
func TestLintAdmitsOnlyPreparedYANGArtifacts(t *testing.T) {
	const artifact = "internal/plugins/probe/yang/compiled.go"
	const register = "internal/plugins/probe/yang/register.go"
	const other = "internal/unowned/compiled.go"
	root := fixtureRepo(t)
	write(t, root, ".gitignore", "/"+artifact+"\n/"+register+"\n/"+other+"\n/"+yangglue.CompiledCacheManifest+"\n")
	write(t, root, "go.mod", "module example.test/lint\n\ngo 1.27.0\n")
	write(t, root, yangglue.CompilerCacheMarker, "package yangglue\n")
	write(t, root, "internal/plugins/probe/yang/probe-conf.yang", `module probe-conf {
		namespace "urn:probe";
		prefix probe;
		container probe { leaf value { type string; } }
	}`)
	if _, err := yangglue.WriteCompiled(root); err != nil {
		t.Fatalf("generate fixture: %v", err)
	}
	generated, err := PrepareLintYANGInputs(t.Context(), root)
	if err != nil {
		t.Fatalf("prepare fixture for lint: %v", err)
	}
	selected := map[string]bool{artifact: true, register: true}
	if err := CheckLintInputs(root, selected, generated); err != nil {
		t.Fatalf("the compiler's ignored files were refused: %v", err)
	}
	if err := generated.CheckSnapshot(fixtureSnapshot(t, root)); err != nil {
		t.Fatalf("the prepared generation differed from the snapshot: %v", err)
	}
	write(t, root, other, "package unowned\n")
	selected[other] = true
	if err := CheckLintInputs(root, selected, generated); err == nil || !strings.Contains(err.Error(), other) {
		t.Fatalf("ignore guard answered %v for unowned compiler input %s", err, other)
	}
	write(t, root, artifact, "package yang\n")
	if err := generated.CheckSnapshot(fixtureSnapshot(t, root)); err == nil || !strings.Contains(err.Error(), artifact) {
		t.Fatalf("edited YANG cache answered %v, want a preparation refusal naming %s", err, artifact)
	}
}

// TestChangedInputsJudgesOnlyTheReachedPaths edits one path the population
// reaches and three it does not: a tracked file, a new file and an ignored tree.
// Only the reached path is named.
func TestChangedInputsJudgesOnlyTheReachedPaths(t *testing.T) {
	root := fixtureRepo(t)
	start := fixtureSnapshot(t, root)

	write(t, root, "tracked.txt", "one, edited by this population")
	write(t, root, "changed.txt", "two, edited by another session")
	write(t, root, "elsewhere/new.go", "package elsewhere\n")
	write(t, root, "docs/page.md", "a page")

	got := fixtureChanged(t, root, start, reachesOnly("tracked.txt"))
	want := []InputChange{{Path: "tracked.txt", Kind: ChangedDirty}}
	if !slices.Equal(got, want) {
		t.Fatalf("changed = %v, want only the reached tracked.txt %v", got, want)
	}
	if got := fixtureChanged(t, root, start, reachesOnly("unrelated.go")); len(got) != 0 {
		t.Fatalf("an unreached population saw changes %v", got)
	}
}

// TestChangedInputsSeesEveryKindOfReachedChange covers each way a reached
// input moves, and the kind each one reports: a clean file edited, a dirty file
// edited again, a new file, a deletion, a clean file changed and committed so
// that it is clean again, and a non-ASCII name, which Git quotes unless asked
// for -z output.
func TestChangedInputsSeesEveryKindOfReachedChange(t *testing.T) {
	changes := []struct {
		name   string
		path   string
		kind   ChangeKind
		change func(*testing.T, string)
	}{
		{"clean-edited", "tracked.txt", ChangedDirty, func(t *testing.T, root string) {
			write(t, root, "tracked.txt", "one, edited")
		}},
		{"dirty-edited", "changed.txt", ChangedContent, func(t *testing.T, root string) {
			write(t, root, "changed.txt", "two, edited twice")
		}},
		{"created", "fresh.go", ChangedDirty, func(t *testing.T, root string) {
			write(t, root, "fresh.go", "package fresh\n")
		}},
		{"deleted", "tracked.txt", ChangedDirty, func(t *testing.T, root string) {
			if err := os.Remove(filepath.Join(root, "tracked.txt")); err != nil {
				t.Fatalf("delete: %v", err)
			}
		}},
		{"edited-and-committed", "tracked.txt", ChangedCommitted, func(t *testing.T, root string) {
			write(t, root, "tracked.txt", "one, committed")
			runGit(t, root, "add", "tracked.txt")
			runGit(t, root, "commit", "--quiet", "-m", "edit tracked")
		}},
		{"non-ascii-created", "naïve.go", ChangedDirty, func(t *testing.T, root string) {
			write(t, root, "naïve.go", "package naive\n")
		}},
		{"non-ascii-committed", "naïve.go", ChangedCommitted, func(t *testing.T, root string) {
			write(t, root, "naïve.go", "package naive\n")
			runGit(t, root, "add", "naïve.go")
			runGit(t, root, "commit", "--quiet", "-m", "add a non-ASCII name")
		}},
	}
	for _, change := range changes {
		t.Run(change.name, func(t *testing.T) {
			root := fixtureRepo(t)
			start := fixtureSnapshot(t, root)
			change.change(t, root)
			got := fixtureChanged(t, root, start, reachesOnly(change.path))
			want := []InputChange{{Path: change.path, Kind: change.kind}}
			if !slices.Equal(got, want) {
				t.Fatalf("changed = %v, want %v", got, want)
			}
		})
	}
}

// TestChangedInputsIgnoresACommitThatKeepsTheContent moves HEAD the way another
// session's commit does: once by committing a reached dirty file unchanged, and
// once by committing an unrelated file. The content the population reads is
// the same, so nothing changed; the whole-tree hash called both a change.
func TestChangedInputsIgnoresACommitThatKeepsTheContent(t *testing.T) {
	root := fixtureRepo(t)
	start := fixtureSnapshot(t, root)
	reaches := reachesOnly("changed.txt", "tracked.txt")

	runGit(t, root, "add", "changed.txt")
	runGit(t, root, "commit", "--quiet", "-m", "absorb the dirty reached file")
	write(t, root, "plan/spec.md", "a spec")
	write(t, root, "other.go", "package other\n")
	runGit(t, root, "add", "plan/spec.md", "other.go")
	runGit(t, root, "commit", "--quiet", "-m", "another session's commit")

	if got := fixtureChanged(t, root, start, reaches); len(got) != 0 {
		t.Fatalf("a commit that kept the reached content reported %v", got)
	}
}

// TestChangedInputsRefusesAnUnmeasuredStart proves a zero snapshot is not an
// empty measurement that matches any tree.
func TestChangedInputsRefusesAnUnmeasuredStart(t *testing.T) {
	root := fixtureRepo(t)
	if changed, err := ChangedInputs(root, InputSnapshot{}, reachesOnly("tracked.txt")); err == nil {
		t.Fatalf("an unmeasured start answered %v with no error", changed)
	}
}

// TestSnapshotInputsRefusesMeasurementErrors keeps the fail-closed contract
// InputHash has, for the population that reads the path: no repository is an
// error, and an unreadable input refuses a caller that reaches it. A caller
// that never reads that path is not refused by it.
func TestSnapshotInputsRefusesMeasurementErrors(t *testing.T) {
	if _, err := SnapshotInputs(outsideAnyRepository(t), LintLabel); err == nil {
		t.Fatal("a directory outside any repository produced a snapshot")
	}
	root := fixtureRepo(t)
	if err := os.Symlink("loop.go", filepath.Join(root, "loop.go")); err != nil {
		t.Fatalf("make unreadable input: %v", err)
	}
	start := fixtureSnapshot(t, root)
	_, err := ChangedInputs(root, start, reachesOnly("loop.go"))
	if err == nil {
		t.Fatal("an unreadable reached input produced an answer")
	}
	if !strings.Contains(err.Error(), "loop.go") {
		t.Fatalf("unreadable input error does not name the path: %v", err)
	}
	if got := fixtureChanged(t, root, start, reachesOnly("tracked.txt")); len(got) != 0 {
		t.Fatalf("an unreadable path nobody reads reported %v", got)
	}
}
