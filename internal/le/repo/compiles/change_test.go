// Design: docs/architecture/testing/tracked-build-gate.md -- the scoped compile of a prospective commit
// Goal: prove JudgeChange refuses exactly the break a commit introduces: a
// package that compiled in the tree the commit starts from and does not in the
// tree it produces, and names the unselected file that repairs it.
// Method: commit a small module, change it in the working tree, commit only a
// selection of that change, and judge the two trees.
package repocompiles

import (
	"context"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/repo/export"
	"github.com/ze-software/ze/internal/le/repo/objects"
)

// The fixture module: a producer, its test, and a package that calls it.
const (
	changeModule   = "module fixture\n\ngo 1.22\n"
	changeManifest = "ze_fixture gated\n"

	prodPath     = "prod/prod.go"
	prodTestPath = "prod/prod_test.go"
	userPath     = "user/user.go"
	prodPackage  = "fixture/prod"
	userPackage  = "fixture/user"

	prodPlain = "package prod\n\n// Value answers one.\nfunc Value() int { return 1 }\n"
	prodTest  = "package prod\n\nimport \"testing\"\n\nfunc TestValue(t *testing.T) {\n\tif Value() != 1 {\n\t\tt.Fatal(\"value\")\n\t}\n}\n"
	userPlain = "package user\n\nimport \"fixture/prod\"\n\n// Twice answers two.\nfunc Twice() int { return 2 * prod.Value() }\n"

	// The change: Value takes an argument, and its test and its caller pass one.
	prodScaled     = "package prod\n\n// Value answers scale.\nfunc Value(scale int) int { return scale }\n"
	prodTestScaled = "package prod\n\nimport \"testing\"\n\nfunc TestValue(t *testing.T) {\n\tif Value(1) != 1 {\n\t\tt.Fatal(\"value\")\n\t}\n}\n"
	userScaled     = "package user\n\nimport \"fixture/prod\"\n\n// Twice answers two.\nfunc Twice() int { return 2 * prod.Value(1) }\n"
)

func changeBase() map[string]string {
	return map[string]string{
		"go.mod":        changeModule,
		featureManifest: changeManifest,
		prodPath:        prodPlain,
		prodTestPath:    prodTest,
		userPath:        userPlain,
	}
}

func changeScaled() map[string]string {
	return map[string]string{prodPath: prodScaled, prodTestPath: prodTestScaled, userPath: userScaled}
}

func changeGit(t *testing.T, repo string, args ...string) {
	t.Helper()
	argv := append([]string{"-C", repo, "-c", "commit.gpgsign=false", "-c", "core.hooksPath=" + os.DevNull}, args...)
	cmd := exec.CommandContext(t.Context(), "git", argv...)
	cmd.Env = selftestGitEnv()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

func changeWrite(t *testing.T, repo string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		full := filepath.Join(repo, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// changeFixture commits base, writes work into the working tree, and commits
// only the selected paths and the removals of it, as `./le commit create`
// commits a selection. The answer judges that commit against its parent, with
// the rest of the working tree's change as the unselected candidates.
func changeFixture(t *testing.T, base, work map[string]string, selected, removed []string) Change {
	t.Helper()
	// The export is written under the session scratch of the fixture checkout.
	t.Setenv("CLAUDE_CODE_SESSION_ID", "change-compile-fixture")
	repo := t.TempDir()
	changeGit(t, repo, "init", "-q")
	changeWrite(t, repo, base)
	changeGit(t, repo, "add", "-A")
	changeGit(t, repo, "commit", "-q", "-m", "base")
	changeWrite(t, repo, work)
	if len(selected) != 0 {
		changeGit(t, repo, append([]string{"add", "--"}, selected...)...)
	}
	if len(removed) != 0 {
		changeGit(t, repo, append([]string{"rm", "-q", "--"}, removed...)...)
	}
	changeGit(t, repo, "commit", "-q", "-m", "selection")
	var unselected []string
	for _, name := range slices.Sorted(maps.Keys(work)) {
		if !slices.Contains(selected, name) {
			unselected = append(unselected, name)
		}
	}
	return Change{
		Repo: repo, Before: "HEAD~1", After: "HEAD",
		Paths:      slices.Concat(selected, removed),
		Candidates: func() ([]string, error) { return unselected, nil },
	}
}

func brokenPackages(verdict ChangeVerdict) []string {
	names := make([]string, 0, len(verdict.Broken))
	for _, one := range verdict.Broken {
		names = append(names, one.Package)
	}
	return names
}

// VALIDATES: a test file carried without the production change it calls is
// the commit's break, and the unselected production file is named as missing.
// PREVENTS: commit ce33b20113, whose reactor tests called a signature that
// stayed uncommitted, so HEAD did not compile its test packages.
func TestJudgeChangeRefusesATestCarriedWithoutItsProduction(t *testing.T) {
	change := changeFixture(t, changeBase(), changeScaled(), []string{prodTestPath}, nil)

	verdict := JudgeChange(t.Context(), change)

	if verdict.State != ChangeBreaks {
		t.Fatalf("state = %d (%s), want the change judged as a break", verdict.State, verdict.Detail)
	}
	if got := brokenPackages(verdict); !slices.Equal(got, []string{prodPackage}) {
		t.Fatalf("broken = %v, want only %s", got, prodPackage)
	}
	if !strings.Contains(verdict.Broken[0].Output, "Value") {
		t.Fatalf("the breakage does not carry the compiler's words:\n%s", verdict.Broken[0].Output)
	}
	if !slices.Equal(verdict.Missing, []string{prodPath}) {
		t.Fatalf("missing = %v, want only %s", verdict.Missing, prodPath)
	}
	if !verdict.MissingExact {
		t.Fatal("the one missing file was not reported as needed")
	}
}

// VALIDATES: a production signature change carried without its callers breaks
// the importing package, and the unselected caller is named as missing.
// PREVENTS: the second incident shape, a one-argument function whose callers
// stayed uncommitted in another package.
func TestJudgeChangeRefusesASignatureCarriedWithoutItsCallers(t *testing.T) {
	change := changeFixture(t, changeBase(), changeScaled(), []string{prodPath, prodTestPath}, nil)

	verdict := JudgeChange(t.Context(), change)

	if verdict.State != ChangeBreaks {
		t.Fatalf("state = %d (%s), want the change judged as a break", verdict.State, verdict.Detail)
	}
	if got := brokenPackages(verdict); !slices.Equal(got, []string{userPackage}) {
		t.Fatalf("broken = %v, want only %s", got, userPackage)
	}
	if !slices.Equal(verdict.Missing, []string{userPath}) {
		t.Fatalf("missing = %v, want only %s", verdict.Missing, userPath)
	}
}

// VALIDATES: a package's first test file, a variant the base tree has no
// record of, is judged by the package it tests.
// PREVENTS: a new test file that calls an uncommitted function passing because
// nothing compiled "before" to compare it with.
func TestJudgeChangeJudgesAFirstTestFileByItsPackage(t *testing.T) {
	base := changeBase()
	delete(base, prodTestPath)

	change := changeFixture(t, base, changeScaled(), []string{prodTestPath}, nil)
	verdict := JudgeChange(t.Context(), change)

	if verdict.State != ChangeBreaks {
		t.Fatalf("state = %d (%s), want the change judged as a break", verdict.State, verdict.Detail)
	}
	if got := brokenPackages(verdict); !slices.Equal(got, []string{prodPackage}) {
		t.Fatalf("broken = %v, want only %s", got, prodPackage)
	}
	if !slices.Equal(verdict.Missing, []string{prodPath}) {
		t.Fatalf("missing = %v, want only %s", verdict.Missing, prodPath)
	}
}

// The load-error shape: the producer's test imports a package that only the
// working tree holds.
const (
	helperPath       = "helper/helper.go"
	helperSource     = "package helper\n\n// One answers one.\nfunc One() int { return 1 }\n"
	prodTestImported = "package prod\n\nimport (\n\t\"testing\"\n\n\t\"fixture/helper\"\n)\n\n" +
		"func TestValue(t *testing.T) {\n\tif Value() != helper.One() {\n\t\tt.Fatal(\"value\")\n\t}\n}\n"
)

// VALIDATES: a test carried without the new package it imports is the
// commit's break, charged to the package it tests alone, and the unselected
// file of the missing package is named.
// PREVENTS: the synthesized test main, which fails behind the same load
// error, being read as a package the commit adds and reported as a second
// break that no file repairs.
func TestJudgeChangeRefusesATestCarriedWithoutThePackageItImports(t *testing.T) {
	work := map[string]string{prodTestPath: prodTestImported, helperPath: helperSource}

	verdict := JudgeChange(t.Context(), changeFixture(t, changeBase(), work, []string{prodTestPath}, nil))

	if verdict.State != ChangeBreaks {
		t.Fatalf("state = %d (%s), want the change judged as a break", verdict.State, verdict.Detail)
	}
	if got := brokenPackages(verdict); !slices.Equal(got, []string{prodPackage}) {
		t.Fatalf("broken = %v, want only %s", got, prodPackage)
	}
	if !slices.Equal(verdict.Missing, []string{helperPath}) {
		t.Fatalf("missing = %v, want only %s", verdict.Missing, helperPath)
	}
}

// VALIDATES: a test that already imported a missing package before the commit
// never refuses a commit that reaches its package.
// PREVENTS: the synthesized test main, which has no earlier state of its own,
// refusing a commit for a load error HEAD already held.
func TestJudgeChangeNeverRefusesATestThatAlreadyFailedToLoad(t *testing.T) {
	base := changeBase()
	base[prodTestPath] = prodTestImported
	work := map[string]string{prodPath: prodPlain + "\n// Other answers two.\nfunc Other() int { return 2 }\n"}

	verdict := JudgeChange(t.Context(), changeFixture(t, base, work, []string{prodPath}, nil))

	if verdict.State != ChangeCompiles {
		t.Fatalf("state = %d (%s, broken %v), want no break", verdict.State, verdict.Detail, brokenPackages(verdict))
	}
	if !slices.Equal(verdict.AlreadyBroken, []string{prodPackage}) {
		t.Fatalf("already broken = %v, want %s named", verdict.AlreadyBroken, prodPackage)
	}
}

// VALIDATES: a package that did not compile before the commit is reported as
// already broken and is never the commit's break.
// PREVENTS: the gate refusing a commit for a red it did not cause, which
// ai/META-DECISIONS.md forbids and which deadlocks the commit that repairs it.
func TestJudgeChangeNeverRefusesWhatWasAlreadyBroken(t *testing.T) {
	base := changeBase()
	base[userPath] = "package user\n\nimport \"fixture/prod\"\n\n// Twice answers two.\nfunc Twice() int { return 2 * prod.Absent() }\n"
	work := map[string]string{prodPath: prodPlain + "\n// Other answers two.\nfunc Other() int { return 2 }\n"}

	verdict := JudgeChange(t.Context(), changeFixture(t, base, work, []string{prodPath}, nil))

	if verdict.State != ChangeCompiles {
		t.Fatalf("state = %d (%s, broken %v), want no break", verdict.State, verdict.Detail, brokenPackages(verdict))
	}
	if !slices.Equal(verdict.AlreadyBroken, []string{userPackage}) {
		t.Fatalf("already broken = %v, want %s named: without it this test cannot tell a judged tree from one that was never compiled",
			verdict.AlreadyBroken, userPackage)
	}
}

// VALIDATES: a selection that carries everything it needs is judged and
// compiles, and a carried file the host's tags exclude is named as not judged.
// PREVENTS: a green that comes from a run that compiled nothing, and a verdict
// that silently covers a file no package compiled.
func TestJudgeChangeAcceptsASelectionThatCarriesWhatItNeeds(t *testing.T) {
	const otherTagPath = "prod/other.go"
	work := changeScaled()
	work[otherTagPath] = "//go:build ze_never_set\n\npackage prod\n\n// Elsewhere does not compile here.\nfunc Elsewhere() int { return absent }\n"
	selected := slices.Sorted(maps.Keys(work))

	verdict := JudgeChange(t.Context(), changeFixture(t, changeBase(), work, selected, nil))

	if verdict.State != ChangeCompiles {
		t.Fatalf("state = %d (%s, broken %v), want a judged compile", verdict.State, verdict.Detail, brokenPackages(verdict))
	}
	if verdict.Packages != 2 {
		t.Fatalf("packages = %d, want the changed package and its importer", verdict.Packages)
	}
	if len(verdict.AlreadyBroken) != 0 {
		t.Fatalf("already broken = %v, want none", verdict.AlreadyBroken)
	}
	if !slices.Equal(verdict.Skipped, []string{otherTagPath}) {
		t.Fatalf("skipped = %v, want %s named as not compiled", verdict.Skipped, otherTagPath)
	}
}

// VALIDATES: a commit that only removes a file an importer still needs is the
// commit's break.
// PREVENTS: a removal-only commit escaping the judgement because it carries no
// file to compile.
func TestJudgeChangeRefusesARemovalAnImporterNeeds(t *testing.T) {
	const extraPath = "prod/extra.go"
	base := changeBase()
	base[extraPath] = "package prod\n\n// Extra answers three.\nfunc Extra() int { return 3 }\n"
	base[userPath] = "package user\n\nimport \"fixture/prod\"\n\n// Twice answers six.\nfunc Twice() int { return 2 * prod.Extra() }\n"

	verdict := JudgeChange(t.Context(), changeFixture(t, base, nil, nil, []string{extraPath}))

	if verdict.State != ChangeBreaks {
		t.Fatalf("state = %d (%s), want the removal judged as a break", verdict.State, verdict.Detail)
	}
	if got := brokenPackages(verdict); !slices.Equal(got, []string{userPackage}) {
		t.Fatalf("broken = %v, want only %s", got, userPackage)
	}
	if len(verdict.Missing) != 0 {
		t.Fatalf("missing = %v, want none: no unselected file exists", verdict.Missing)
	}
}

// VALIDATES: a commit with no Go file is not applicable, and one that moves a
// dependency is not judged, each before anything is exported.
// PREVENTS: a prose commit paying for a compile, and a dependency change
// widening the commit gate into a whole-module compile.
func TestJudgeChangeScopesBeforeItExports(t *testing.T) {
	prose := JudgeChange(t.Context(), Change{Repo: t.TempDir(), Paths: []string{"docs/page.md"}})
	if prose.State != ChangeNotApplicable {
		t.Fatalf("a prose commit: state = %d (%s), want not applicable", prose.State, prose.Detail)
	}

	moved := JudgeChange(t.Context(), Change{Repo: t.TempDir(), Paths: []string{prodPath, "go.mod"}})
	if moved.State != ChangeNotJudged {
		t.Fatalf("a dependency move: state = %d (%s), want not judged", moved.State, moved.Detail)
	}
	if !strings.Contains(moved.Detail, "go.mod") {
		t.Fatalf("the reason does not name the path that moved the dependency: %s", moved.Detail)
	}
}

// VALIDATES: a broken file added to a directory that previously held only
// build-excluded Go files is refused as a break added by the commit.
// PREVENTS: holdsGoSource seeing an excluded .go file and splitFailing
// treating go list's NoGoError in the base tree as AlreadyBroken.
func TestJudgeChangeRefusesABrokenFileInABuildExcludedDirectory(t *testing.T) {
	const (
		excludedPath = "gated/only_other.go"
		commonPath   = "gated/common.go"
		gatedPackage = "fixture/gated"
	)
	base := changeBase()
	base[excludedPath] = "//go:build ze_never_set\n\npackage gated\n\n// OnlyOther is excluded here.\nfunc OnlyOther() int { return 1 }\n"
	work := map[string]string{
		commonPath: "package gated\n\n// Common does not compile.\nfunc Common() int { return missing }\n",
	}

	verdict := JudgeChange(t.Context(), changeFixture(t, base, work, []string{commonPath}, nil))

	if verdict.State != ChangeBreaks {
		t.Fatalf("state = %d (%s, already %v), want the broken file refused", verdict.State, verdict.Detail, verdict.AlreadyBroken)
	}
	if got := brokenPackages(verdict); !slices.Equal(got, []string{gatedPackage}) {
		t.Fatalf("broken = %v, want only %s", got, gatedPackage)
	}
	if !verdict.Broken[0].Added {
		t.Fatal("broken package was not marked as added by the commit")
	}
	if len(verdict.AlreadyBroken) != 0 {
		t.Fatalf("already broken = %v, want none", verdict.AlreadyBroken)
	}
}

// VALIDATES: a broken non-test file added to a directory that previously held
// only external *_test files is refused as a break added by the commit.
// PREVENTS: splitFailing treating the base package's empty Export (because no
// non-test files existed before) as AlreadyBroken and admitting broken code.
func TestJudgeChangeRefusesABrokenFileInAnExternalTestOnlyDirectory(t *testing.T) {
	const (
		extTestPath = "ext/ext_test.go"
		extProdPath = "ext/ext.go"
		extPackage  = "fixture/ext"
	)
	base := changeBase()
	base[extTestPath] = "package ext_test\n\nimport \"testing\"\n\nfunc TestExt(t *testing.T) {}\n"
	work := map[string]string{
		extProdPath: "package ext\n\n// Broken does not compile.\nfunc Broken() int { return missing }\n",
	}

	verdict := JudgeChange(t.Context(), changeFixture(t, base, work, []string{extProdPath}, nil))

	if verdict.State != ChangeBreaks {
		t.Fatalf("state = %d (%s, already %v), want the broken file refused", verdict.State, verdict.Detail, verdict.AlreadyBroken)
	}
	if got := brokenPackages(verdict); !slices.Equal(got, []string{extPackage}) {
		t.Fatalf("broken = %v, want only %s", got, extPackage)
	}
	if !verdict.Broken[0].Added {
		t.Fatal("broken package was not marked as added by the commit")
	}
	if len(verdict.AlreadyBroken) != 0 {
		t.Fatalf("already broken = %v, want none", verdict.AlreadyBroken)
	}
}

// VALIDATES: a newly introduced bad TestMain signature (which fails only in
// the synthesized <pkg>.test main) is refused, while the same error already
// present in HEAD is reported as already broken and never refuses.
// PREVENTS: dropping <pkg>.test records blindly and hiding _testmain.go errors.
func TestJudgeChangeJudgesTestMainSignatureErrors(t *testing.T) {
	// TestMain with no parameters fails checkTestFunc in cmd/go/internal/load,
	// setting Error on <pkg>.test while the package and its test variant compile.
	const badTestMain = "package prod\n\nfunc TestMain() {}\n"

	work := map[string]string{prodTestPath: badTestMain}
	verdict := JudgeChange(t.Context(), changeFixture(t, changeBase(), work, []string{prodTestPath}, nil))

	if verdict.State != ChangeBreaks {
		t.Fatalf("newly broken TestMain: state = %d (%s), want the break refused", verdict.State, verdict.Detail)
	}
	if got := brokenPackages(verdict); !slices.Equal(got, []string{prodPackage}) {
		t.Fatalf("broken = %v, want only %s", got, prodPackage)
	}
	if !strings.Contains(verdict.Broken[0].Output, "TestMain") {
		t.Fatalf("breakage output does not name TestMain:\n%s", verdict.Broken[0].Output)
	}

	preBrokenBase := changeBase()
	preBrokenBase[prodTestPath] = badTestMain
	unrelated := map[string]string{prodPath: prodPlain + "\n// Other answers two.\nfunc Other() int { return 2 }\n"}
	clean := JudgeChange(t.Context(), changeFixture(t, preBrokenBase, unrelated, []string{prodPath}, nil))

	if clean.State != ChangeCompiles {
		t.Fatalf("pre-existing bad TestMain: state = %d (%s, broken %v), want no refusal",
			clean.State, clean.Detail, brokenPackages(clean))
	}
	if !slices.Equal(clean.AlreadyBroken, []string{prodPackage}) {
		t.Fatalf("already broken = %v, want %s", clean.AlreadyBroken, prodPackage)
	}
}

// VALIDATES: a directory with a real pre-existing load error (such as a
// package-name conflict where go list reports empty GoFiles and a non-nil
// Error) is treated as AlreadyBroken rather than noBuildableSource/fresh.
// PREVENTS: noBuildableSource() misclassifying a pre-existing directory-load
// failure as a newly added package and refusing an unrelated edit to it.
func TestJudgeChangeNeverRefusesAPreExistingPackageLoadError(t *testing.T) {
	const conflictPath = "user/conflict.go"
	base := changeBase()
	base[conflictPath] = "package other\n\n// Conflict causes a directory load error.\nfunc Conflict() int { return 0 }\n"
	work := map[string]string{
		userPath: userPlain + "\n// Note is an unrelated edit.\nfunc Note() int { return 0 }\n",
	}

	verdict := JudgeChange(t.Context(), changeFixture(t, base, work, []string{userPath}, nil))

	if verdict.State != ChangeCompiles {
		t.Fatalf("state = %d (%s, broken %v), want AlreadyBroken rather than a refusal",
			verdict.State, verdict.Detail, brokenPackages(verdict))
	}
	if !slices.Equal(verdict.AlreadyBroken, []string{userPackage}) {
		t.Fatalf("already broken = %v, want %s", verdict.AlreadyBroken, userPackage)
	}
}

// VALIDATES: a newly added package that fails to compile is refused with
// Breakage.Added set to true.
// PREVENTS: a fresh package escaping refusal because it has no earlier state.
func TestJudgeChangeRefusesANewlyAddedBrokenPackage(t *testing.T) {
	const (
		freshPath    = "freshpkg/fresh.go"
		freshPackage = "fixture/freshpkg"
	)
	work := map[string]string{
		freshPath: "package freshpkg\n\n// Broken does not compile.\nfunc Broken() int { return missing }\n",
	}

	verdict := JudgeChange(t.Context(), changeFixture(t, changeBase(), work, []string{freshPath}, nil))

	if verdict.State != ChangeBreaks {
		t.Fatalf("state = %d (%s), want the fresh broken package refused", verdict.State, verdict.Detail)
	}
	if got := brokenPackages(verdict); !slices.Equal(got, []string{freshPackage}) {
		t.Fatalf("broken = %v, want only %s", got, freshPackage)
	}
	if !verdict.Broken[0].Added {
		t.Fatal("fresh broken package was not marked Added=true")
	}
	if !strings.Contains(verdict.Broken[0].Output, "missing") {
		t.Fatalf("fresh breakage output does not carry compiler text:\n%s", verdict.Broken[0].Output)
	}
}

// VALIDATES: missing() narrows multiple unselected candidates in the broken
// package's neighborhood to only the files required to compile.
// PREVENTS: blaming unrelated dirty files in the same directory on the fix line.
func TestJudgeChangeNarrowsMissingCandidatesToNeededFiles(t *testing.T) {
	work := changeScaled()
	work["prod/unrelated.go"] = "package prod\n\n// Unrelated is dirty but not needed.\nfunc Unrelated() int { return 9 }\n"
	work["prod/extra.go"] = "package prod\n\n// Extra is dirty but not needed.\nfunc Extra() int { return 10 }\n"

	verdict := JudgeChange(t.Context(), changeFixture(t, changeBase(), work, []string{prodTestPath}, nil))

	if verdict.State != ChangeBreaks {
		t.Fatalf("state = %d (%s), want break", verdict.State, verdict.Detail)
	}
	if !slices.Equal(verdict.Missing, []string{prodPath}) {
		t.Fatalf("missing = %v, want only %s with unrelated files dropped", verdict.Missing, prodPath)
	}
	if !verdict.MissingExact {
		t.Fatal("MissingExact = false, want true after narrowing")
	}
}

// VALIDATES: when more than missingExactMax candidates sit in the broken
// package's neighborhood, missing() returns the candidate set without
// narrowing and sets MissingExact to false.
// PREVENTS: unbounded per-file recompiles when many files in one directory are dirty.
func TestJudgeChangeStopsNarrowingAboveMissingExactMax(t *testing.T) {
	work := changeScaled()
	for index := range missingExactMax {
		id := strconv.Itoa(index + 1)
		work["prod/extra"+id+".go"] = "package prod\n\n// Extra" + id + " pads the candidate set.\nfunc Extra" + id + "() int { return " + id + " }\n"
	}

	verdict := JudgeChange(t.Context(), changeFixture(t, changeBase(), work, []string{prodTestPath}, nil))

	if verdict.State != ChangeBreaks {
		t.Fatalf("state = %d (%s), want break", verdict.State, verdict.Detail)
	}
	if verdict.MissingExact {
		t.Fatalf("MissingExact = true for %d candidates (> %d), want false", len(verdict.Missing), missingExactMax)
	}
	if len(verdict.Missing) != missingExactMax+1 {
		t.Fatalf("len(missing) = %d (%v), want %d", len(verdict.Missing), verdict.Missing, missingExactMax+1)
	}
	if !slices.Contains(verdict.Missing, prodPath) {
		t.Fatalf("missing = %v does not include %s", verdict.Missing, prodPath)
	}
}

// VALIDATES: JudgeChange does not mutate process-global GOCACHE when GOCACHE
// is unset in the caller's environment.
// PREVENTS: concurrent callers or sibling tests inheriting a fixture repo's
// GOCACHE via os.Setenv.
func TestJudgeChangeDoesNotMutateProcessGOCACHE(t *testing.T) {
	t.Setenv("GOCACHE", "")
	work := map[string]string{prodPath: prodPlain + "\n// Other answers two.\nfunc Other() int { return 2 }\n"}

	verdict := JudgeChange(t.Context(), changeFixture(t, changeBase(), work, []string{prodPath}, nil))

	if verdict.State != ChangeCompiles {
		t.Fatalf("state = %d (%s), want clean compile", verdict.State, verdict.Detail)
	}
	if got := os.Getenv("GOCACHE"); got != "" {
		t.Fatalf("process GOCACHE was mutated to %q, want empty", got)
	}
}

// VALIDATES: JudgeChange exports only build inputs (skipping standards/ and
// non-Go test/ fixtures) and hands that export to Inspect.
// PREVENTS: unpacking ~18,600 non-Go files on every commit compile/lint.
func TestJudgeChangeUsesBuildInputsExportAndCallsInspect(t *testing.T) {
	base := changeBase()
	base["standards/rfc/full/rfc7606.txt"] = "rfc text\n"
	base["test/plugin/case.ci"] = "ci fixture\n"
	work := map[string]string{prodPath: prodPlain + "\n// Extra answers three.\nfunc Extra() int { return 3 }\n"}

	change := changeFixture(t, base, work, []string{prodPath}, nil)
	inspected := false
	change.Inspect = func(_ context.Context, tree string) {
		inspected = true
		if _, err := os.Stat(filepath.Join(tree, filepath.FromSlash(prodPath))); err != nil {
			t.Errorf("Inspect tree missing %s: %v", prodPath, err)
		}
		if _, err := os.Stat(filepath.Join(tree, "standards", "rfc", "full", "rfc7606.txt")); err == nil {
			t.Errorf("Inspect tree unexpectedly includes standards/")
		}
		if _, err := os.Stat(filepath.Join(tree, "test", "plugin", "case.ci")); err == nil {
			t.Errorf("Inspect tree unexpectedly includes non-Go test/ fixture")
		}
	}

	verdict := JudgeChange(t.Context(), change)
	if verdict.State != ChangeCompiles {
		t.Fatalf("state = %d (%s), want clean compile", verdict.State, verdict.Detail)
	}
	if !inspected {
		t.Fatal("Inspect was not called after ChangeCompiles")
	}
}

// VALIDATES: changeRun.inspect restores the exported tree back to after using
// the caller's live context even when the compile context has already expired.
// PREVENTS: a compile timeout while holds==before failing restore and forcing
// lint to unpack the whole repository a second time.
func TestChangeRunInspectRestoresAfterWhenCompileCtxExpired(t *testing.T) {
	work := map[string]string{prodPath: prodPlain + "\n// Restored answers four.\nfunc Restored() int { return 4 }\n"}
	change := changeFixture(t, changeBase(), work, []string{prodPath}, nil)
	repo, err := filepath.Abs(change.Repo)
	if err != nil {
		t.Fatal(err)
	}
	before, err := objects.ResolveTree(t.Context(), repo, change.Before)
	if err != nil {
		t.Fatal(err)
	}
	after, err := objects.ResolveTree(t.Context(), repo, change.After)
	if err != nil {
		t.Fatal(err)
	}
	tree := t.TempDir()
	if err := export.CommitBuildInputs(t.Context(), repo, before, tree); err != nil {
		t.Fatal(err)
	}

	expiredCtx, cancel := context.WithCancel(t.Context())
	cancel()

	run := &changeRun{
		ctx:    expiredCtx,
		repo:   repo,
		tree:   tree,
		before: before,
		after:  after,
		paths:  change.Paths,
		holds:  before,
		ready:  true,
	}

	inspected := false
	run.inspect(t.Context(), func(ctx context.Context, exported string) {
		inspected = true
		if ctx.Err() != nil {
			t.Errorf("Inspect received expired ctx: %v", ctx.Err())
		}
		body, readErr := os.ReadFile(filepath.Join(exported, filepath.FromSlash(prodPath)))
		if readErr != nil {
			t.Fatalf("read restored prod.go: %v", readErr)
		}
		if !strings.Contains(string(body), "func Restored()") {
			t.Errorf("Inspect saw un-restored content:\n%s", body)
		}
	})
	if !inspected {
		t.Fatal("run.inspect did not invoke callback after restoring under caller ctx")
	}
}
