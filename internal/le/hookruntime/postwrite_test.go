// Related: postwrite.go -- the posttool-writeedit checks
//
// VALIDATES: a write to a file that feeds a derived artifact removes that
// artifact, and a write to a file that feeds a DIFFERENT one leaves it alone.
// PREVENTS: the stale read this spec exists to remove, and its opposite, an
// invalidation wide enough to delete every artifact on every edit.
//
// The generators are imported for their init(), which is what puts the three
// artifacts in the registry. Without them derived.All() is empty here and every
// assertion below passes over nothing.
package hookruntime

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/le/derived"
	docindex "github.com/ze-software/ze/internal/le/doc/index"
	leexec "github.com/ze-software/ze/internal/le/exec"
	"github.com/ze-software/ze/internal/le/go/lintversion"
	"github.com/ze-software/ze/internal/le/job"
	repopackagemap "github.com/ze-software/ze/internal/le/repo/packagemap"
)

// featurePage is the page internal/le/feature renders from the declarations
// under features/. This package links that one through the commit tooling.
const featurePage = "docs/features.md"

// fixtureFeature is one declaration the feature page renders from.
const fixtureFeature = `# X

## Meta

| Field | Value |
|-------|-------|
| Name | X |
| Page | docs/architecture/core-design.md |
| Kind | dev-tool |
| Scope | complete |
| Level | experimental |
| Components | internal/core/x |

## Description

X does x.
`

// derivedFixture builds a throwaway checkout holding one Go package, one
// documentation page and one feature declaration, then renders over it every
// derived artifact a session start may build.
func derivedFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeHookFixture(t, root, "features/x.md", fixtureFeature)
	for _, artifact := range derived.All() {
		if artifact.Path != featurePage {
			continue
		}
		if err := artifact.Rebuild(root); err != nil {
			t.Fatalf("seed %s: %v", featurePage, err)
		}
	}
	writeHookFixture(t, root, "ai/.keep", "")
	writeHookFixture(t, root, "internal/core/x/x.go",
		"// Design: docs/architecture/core-design.md -- x\n// Package x does x.\npackage x\n")
	writeHookFixture(t, root, "docs/architecture/core-design.md",
		"# Core design\n\n<!-- source: internal/core/x/x.go -- x -->\n")

	if _, err := repopackagemap.Update(root); err != nil {
		t.Fatalf("seed ai/PACKAGE-MAP.md: %v", err)
	}
	if _, err := docindex.Update(root); err != nil {
		t.Fatalf("seed ai/DOCS-TO-CODE.md: %v", err)
	}
	if _, err := docindex.UpdateCodeIndex(root); err != nil {
		t.Fatalf("seed ai/CODE-TO-DOCS.md: %v", err)
	}
	return root
}

// artifactStamp answers the modification time of one artifact, and fails the
// test when the file is absent.
func artifactStamp(t *testing.T, root, relative string) time.Time {
	t.Helper()
	info, err := os.Stat(filepath.Join(root, filepath.FromSlash(relative)))
	if err != nil {
		t.Fatalf("%s is absent: %v", relative, err)
	}
	return info.ModTime()
}

// TestEditingAnIndexFeedingSourceRemovesThePackageMap drives the hook that
// invalidates, over the entry point a session reaches: a Write payload.
//
// The edited file carries the `// Package` header the map takes its row text
// from, so the map can no longer describe the tree. It is REMOVED rather than
// rewritten: a rewrite costs half a second on an edit most sessions never read
// the map after, and a stamped-but-kept file is still read by the next grep.
func TestEditingAnIndexFeedingSourceRemovesThePackageMap(t *testing.T) {
	root := derivedFixture(t)
	writeHookFixture(t, root, "internal/core/x/x.go",
		"// Design: docs/architecture/core-design.md -- x\n// Package x does something else.\npackage x\n")

	payload := Payload{
		ToolName:  toolWrite,
		ToolInput: map[string]any{"file_path": filepath.Join(root, "internal", "core", "x", "x.go")},
	}
	code, message, found := Probe("postInvalidateDerived", payload, root)
	if !found {
		t.Fatal("postInvalidateDerived is not registered in nativeHookActions")
	}
	if code > 1 {
		t.Fatalf("the hook refused the write: %d %s", code, message)
	}

	if _, err := os.Stat(filepath.Join(root, "ai", "PACKAGE-MAP.md")); !os.IsNotExist(err) {
		t.Errorf("ai/PACKAGE-MAP.md survived an edit to the file it reads its row from: %v", err)
	}
	// The same Go write feeds BOTH ai/DOCS-TO-CODE.md and ai/CODE-TO-DOCS.md,
	// because both indexes render the unified bidirectional edge graph.
	if _, err := os.Stat(filepath.Join(root, "ai", "DOCS-TO-CODE.md")); !os.IsNotExist(err) {
		t.Errorf("ai/DOCS-TO-CODE.md survived an edit to a Go file: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "ai", "CODE-TO-DOCS.md")); !os.IsNotExist(err) {
		t.Errorf("ai/CODE-TO-DOCS.md survived an edit to a Go file: %v", err)
	}
}

// TestEditingANonSourceLeavesEveryArtifactInPlace is the scoping half.
//
// A page under docs/ feeds BOTH unified doc indexes (ai/CODE-TO-DOCS.md and
// ai/DOCS-TO-CODE.md) and nothing else, so ai/PACKAGE-MAP.md stays untouched
// down to its modification time. Editing an unrelated file (README.md) leaves
// all three derived artifacts untouched.
func TestEditingANonSourceLeavesEveryArtifactInPlace(t *testing.T) {
	root := derivedFixture(t)
	packageMap := artifactStamp(t, root, "ai/PACKAGE-MAP.md")
	docsToCode := artifactStamp(t, root, "ai/DOCS-TO-CODE.md")
	codeToDocs := artifactStamp(t, root, "ai/CODE-TO-DOCS.md")

	// First: a true non-source edit leaves all three artifacts untouched.
	writeHookFixture(t, root, "README.md", "# Readme\n")
	nonSource := Payload{
		ToolName:  toolWrite,
		ToolInput: map[string]any{"file_path": filepath.Join(root, "README.md")},
	}
	code, message, found := Probe("postInvalidateDerived", nonSource, root)
	if !found {
		t.Fatal("postInvalidateDerived is not registered in nativeHookActions")
	}
	if code > 1 {
		t.Fatalf("the hook refused the README write: %d %s", code, message)
	}
	if now := artifactStamp(t, root, "ai/PACKAGE-MAP.md"); !now.Equal(packageMap) {
		t.Errorf("ai/PACKAGE-MAP.md was rewritten by a README edit: %v then %v", packageMap, now)
	}
	if now := artifactStamp(t, root, "ai/DOCS-TO-CODE.md"); !now.Equal(docsToCode) {
		t.Errorf("ai/DOCS-TO-CODE.md was rewritten by a README edit: %v then %v", docsToCode, now)
	}
	if now := artifactStamp(t, root, "ai/CODE-TO-DOCS.md"); !now.Equal(codeToDocs) {
		t.Errorf("ai/CODE-TO-DOCS.md was rewritten by a README edit: %v then %v", codeToDocs, now)
	}

	// Second: an anchored docs edit invalidates BOTH doc indexes while leaving
	// ai/PACKAGE-MAP.md untouched.
	writeHookFixture(t, root, "docs/architecture/core-design.md",
		"# Core design\n\n<!-- source: internal/core/x/x.go -- x does x -->\n")
	payload := Payload{
		ToolName:  toolWrite,
		ToolInput: map[string]any{"file_path": filepath.Join(root, "docs", "architecture", "core-design.md")},
	}
	code, message, found = Probe("postInvalidateDerived", payload, root)
	if !found {
		t.Fatal("postInvalidateDerived is not registered in nativeHookActions")
	}
	if code > 1 {
		t.Fatalf("the hook refused the write: %d %s", code, message)
	}

	if now := artifactStamp(t, root, "ai/PACKAGE-MAP.md"); !now.Equal(packageMap) {
		t.Errorf("ai/PACKAGE-MAP.md was rewritten by a docs edit: %v then %v", packageMap, now)
	}
	if _, err := os.Stat(filepath.Join(root, "ai", "DOCS-TO-CODE.md")); !os.IsNotExist(err) {
		t.Errorf("ai/DOCS-TO-CODE.md survived an edit to an anchored doc page: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "ai", "CODE-TO-DOCS.md")); !os.IsNotExist(err) {
		t.Errorf("ai/CODE-TO-DOCS.md survived an edit to the page its anchors come from: %v", err)
	}
}

// TestATrackedArtifactIsNeverRemoved is the never-destroy-work half.
//
// Several sessions share one checkout, and git reads a removed tracked file as
// a deletion to stage, so another session's commit script would carry it. An
// artifact that is registered as derived and still tracked is a migration half
// done: the hook says so and removes nothing, rather than deleting a file the
// index holds (ai/rules/never-destroy-work.md).
func TestATrackedArtifactIsNeverRemoved(t *testing.T) {
	root := derivedFixture(t)
	gitInitFixture(t, root)

	stamp := artifactStamp(t, root, "ai/PACKAGE-MAP.md")
	writeHookFixture(t, root, "internal/core/x/x.go",
		"// Design: docs/architecture/core-design.md -- x\n// Package x moved on.\npackage x\n")

	payload := Payload{
		ToolName:  toolWrite,
		ToolInput: map[string]any{"file_path": filepath.Join(root, "internal", "core", "x", "x.go")},
	}
	code, message, found := Probe("postInvalidateDerived", payload, root)
	if !found {
		t.Fatal("postInvalidateDerived is not registered in nativeHookActions")
	}
	if code == 0 {
		t.Errorf("the hook was silent about a tracked artifact it is registered to remove: %s", message)
	}

	after, err := os.Stat(filepath.Join(root, "ai", "PACKAGE-MAP.md"))
	if err != nil {
		t.Fatalf("ai/PACKAGE-MAP.md was removed while git tracked it: %v", err)
	}
	if !after.ModTime().Equal(stamp) {
		t.Errorf("ai/PACKAGE-MAP.md was rewritten while git tracked it")
	}

	// The other half: a tracked artifact must not stop the pass. The same Go
	// edit feeds both ai/DOCS-TO-CODE.md and ai/CODE-TO-DOCS.md, which git
	// does not track here, so both have to go. A refusal that RETURNED would
	// leave every artifact behind the tracked one present and stale, which is
	// the wrong answer this check exists to prevent.
	if _, err := os.Stat(filepath.Join(root, "ai", "DOCS-TO-CODE.md")); !os.IsNotExist(err) {
		t.Errorf("an untracked artifact behind the tracked one survived the same write: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "ai", "CODE-TO-DOCS.md")); !os.IsNotExist(err) {
		t.Errorf("ai/CODE-TO-DOCS.md behind the tracked one survived the same write: %v", err)
	}
}

// TestRemovingAPackageHeaderStillInvalidatesTheMap covers the edit that DELETES
// the summary the map quotes.
//
// The map takes each row's text from a `// Package` comment, so removing that
// comment changes the row as surely as rewriting it: `recordPackage` falls back
// to the register.go description or to TODO. The invalidation predicate reads
// the file AFTER the write, where the deleted line is already gone, so a
// predicate that asks for a package header answers false exactly when the map
// has most obviously drifted.
func TestRemovingAPackageHeaderStillInvalidatesTheMap(t *testing.T) {
	root := derivedFixture(t)
	writeHookFixture(t, root, "internal/core/x/x.go",
		"// Design: docs/architecture/core-design.md -- x\npackage x\n")

	payload := Payload{
		ToolName:  toolWrite,
		ToolInput: map[string]any{"file_path": filepath.Join(root, "internal", "core", "x", "x.go")},
	}
	code, message, found := Probe("postInvalidateDerived", payload, root)
	if !found {
		t.Fatal("postInvalidateDerived is not registered in nativeHookActions")
	}
	if code > 1 {
		t.Fatalf("the hook refused the write: %d %s", code, message)
	}
	if _, err := os.Stat(filepath.Join(root, "ai", "PACKAGE-MAP.md")); !os.IsNotExist(err) {
		t.Errorf("ai/PACKAGE-MAP.md survived the deletion of the comment it quotes: %v", err)
	}
}

// TestTrackedFailsClosedWhenTheCheckoutCannotBeRead drives the guard's own
// error path.
//
// derived.Tracked answers a question whose false arm AUTHORIZES A DELETION, so an
// unreadable checkout must read as tracked. Answering false for any stat error
// means a checkout this process cannot look into licenses the removal of a file
// git may well be holding.
func TestTrackedFailsClosedWhenTheCheckoutCannotBeRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores the directory permission this test removes")
	}
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".git"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(root, 0o750) })

	if !derived.Tracked(root, "ai/PACKAGE-MAP.md") {
		t.Error("a checkout that cannot be read answered 'not tracked', which authorizes a deletion")
	}
}

// gitInitFixture makes the fixture tree a git checkout holding one artifact in
// its index. The index is what `derived.Tracked` reads, so a fixture that only creates
// .git would answer the opposite of what this test is about.
func gitInitFixture(t *testing.T, root string) {
	t.Helper()
	for _, arguments := range [][]string{
		{"init", "--quiet"},
		{"add", "ai/PACKAGE-MAP.md"},
	} {
		command := exec.CommandContext(t.Context(), "git", arguments...)
		command.Dir = root
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("git %s in the fixture: %v\n%s", arguments[0], err, output)
		}
	}
}

// TestAWriteRemovesADerivedDirectoryWhole covers the artifact that is a
// DIRECTORY rather than a file.
//
// standards/rfc/requirements holds one shard per summary, and the SET of shards is
// derived too: a summary that stops declaring requirements leaves a file the
// generator no longer owns. os.Remove refuses a directory holding anything, so
// a directory artifact would be reported unremovable on every edit and would
// stay on disk, stale, which is the answer this hook exists to prevent.
func TestAWriteRemovesADerivedDirectoryWhole(t *testing.T) {
	root := derivedFixture(t)
	writeHookFixture(t, root, "standards/rfc/requirements/rfc9999.md", "# RFC 9999\n")
	writeHookFixture(t, root, "standards/rfc/requirements/rfc9998.md", "# RFC 9998\n")
	writeHookFixture(t, root, "internal/core/x/x_test.go", "package x\n")

	payload := Payload{
		ToolName:  toolWrite,
		ToolInput: map[string]any{"file_path": filepath.Join(root, "internal", "core", "x", "x_test.go")},
	}
	code, message, found := Probe("postInvalidateDerived", payload, root)
	if !found {
		t.Fatal("postInvalidateDerived is not registered in nativeHookActions")
	}
	if code > 1 {
		t.Fatalf("the hook refused the write: %d %s", code, message)
	}
	if _, err := os.Stat(filepath.Join(root, "standards", "rfc", "requirements")); !os.IsNotExist(err) {
		t.Errorf("standards/rfc/requirements survived a write to a tag carrier: %v (%s)", err, message)
	}
}

// VALIDATES: the post-edit golangci-lint run carries GIT_OPTIONAL_LOCKS=0 and
// diff.autoRefreshIndex=false, so the git status and git diff its revgrep runs
// take no index lock, and it keeps --new-from-rev and the edited package.
// PREVENTS: the orphaned .git/index.lock. Lint's 30s timeout SIGKILLed a
// revgrep `git status` while it held the lock, and the empty lock blocked
// every session's git writes until someone removed it.
func TestPostLintCommandTakesNoIndexLock(t *testing.T) {
	linter := job.Tool{Path: "/bin/golangci-lint", Argv: []string{"golangci-lint"}, Environ: os.Environ()}
	command := postLintCommand(t.Context(), linter, "/repo", "internal/le/x/y.go")
	if !slices.Contains(command.Env, "GIT_OPTIONAL_LOCKS=0") {
		t.Errorf("lint environment lacks GIT_OPTIONAL_LOCKS=0")
	}
	if !slices.ContainsFunc(command.Env, func(entry string) bool { return strings.HasSuffix(entry, "=diff.autoRefreshIndex") }) {
		t.Errorf("lint environment does not turn diff.autoRefreshIndex off")
	}
	if !slices.Contains(command.Args, "--new-from-rev=HEAD") || !slices.Contains(command.Args, "./internal/le/x") {
		t.Errorf("lint argv lost its revision or single package: %v", command.Args)
	}
	if slices.Contains(command.Args, "./internal/le/x/...") {
		t.Errorf("lint argv used recursive /... instead of single package: %v", command.Args)
	}
	if got := postLintPackage("root.go"); got != "." {
		t.Errorf("postLintPackage(root.go) = %q, want %q", got, ".")
	}
	if !slices.Contains(command.Args, "--allow-parallel-runners") {
		t.Errorf("lint argv lacks --allow-parallel-runners: %v", command.Args)
	}
	if slices.Contains(command.Args, "--allow-serial-runners") {
		t.Errorf("lint argv still carries --allow-serial-runners: %v", command.Args)
	}
	if !slices.Contains(command.Args, "-j") {
		t.Errorf("lint argv lacks -j worker bound: %v", command.Args)
	}
	if command.Dir != "/repo" {
		t.Errorf("lint runs in %q, want the module root", command.Dir)
	}
}

// exitWith answers the error a process exiting with code gives, so a verdict is
// read from the real exec type rather than a stand-in.
func exitWith(t *testing.T, code int) error {
	t.Helper()
	err := exec.CommandContext(t.Context(), "sh", "-c", "exit "+strconv.Itoa(code)).Run()
	if err == nil {
		t.Fatalf("sh exit %d answered no error", code)
	}
	return err
}

// VALIDATES: only a clean exit passes and only golangci-lint's exit 1 is a list
// of issues; a run past the budget, any other exit code and a run that never
// started are each said as a lint that did NOT run.
// PREVENTS: the silent pass. A run killed while it waited behind another
// session's lint printed nothing, and the empty output read as a clean package.
func TestPostLintVerdictTellsANotRunFromAPass(t *testing.T) {
	const pkg = "./internal/le/x"
	const file = "internal/le/x/x.go"
	if result := postLintVerdict(pkg, file, "0 issues.\n", nil, false); result != nil {
		t.Errorf("a clean run was reported: %q", result.message)
	}

	issues := postLintVerdict(pkg, file, file+":1:1: unused (unused)\n", exitWith(t, lintIssuesFound), false)
	if issues == nil || issues.code != 2 || !strings.Contains(issues.message, "lint: 1 issue(s) in "+file) {
		t.Errorf("exit 1 was not reported as issues: %+v", issues)
	}

	notRun := map[string]*verdict{
		"killed at the budget":  postLintVerdict(pkg, file, "", exitWith(t, 1), true),
		"golangci-lint failure": postLintVerdict(pkg, file, "typecheck failed\n", exitWith(t, 3), false),
		"its own timeout":       postLintVerdict(pkg, file, "", exitWith(t, 4), false),
		"a binary that is gone": postLintVerdict(pkg, file, "", exec.ErrNotFound, false),
		"an error it logged":    postLintVerdict(pkg, file, "", exitWith(t, 7), false),
		"an unreadable exit 1":  postLintVerdict(pkg, file, "something new\n", exitWith(t, lintIssuesFound), false),
	}
	for name, result := range notRun {
		if result == nil || result.code != 2 || !strings.Contains(result.message, "lint did NOT run on "+pkg) {
			t.Errorf("%s: not reported as a lint that did not run: %+v", name, result)
			continue
		}
		if !strings.Contains(result.message, "./le go lint run scope") {
			t.Errorf("%s: the message names no command that reruns it: %q", name, result.message)
		}
	}
}

// VALIDATES: an issue in another file of the edited package does not block the
// edit, an issue in the edited file does and names only that file's issues,
// and a package that does not build blocks whichever file the failure names.
// PREVENTS: one session blocked, and its context filled, by another session's
// uncommitted lint issues on every edit to a shared package. The fixture is
// golangci-lint 2.14's text format as captured from a real run: an issue line,
// its source excerpt and caret, then the per-linter summary.
func TestPostLintVerdictJudgesOnlyTheEditedFile(t *testing.T) {
	const pkg = "./internal/le/x"
	const file = "internal/le/x/x.go"
	foreign := "internal/le/x/y_test.go:89:5: deferInLoop: Possible resource leak (gocritic)\n" +
		"\t\t\t\tdefer first.Clear()\n\t\t\t\t^\n" +
		"internal/le/x/z.go:3:1: exported: comment missing (revive)\n" +
		"2 issues:\n* gocritic: 1\n* revive: 1\n"

	other := postLintVerdict(pkg, file, foreign, exitWith(t, lintIssuesFound), false)
	if other == nil || other.code != 0 {
		t.Fatalf("issues in other files blocked the edit: %+v", other)
	}
	if !strings.Contains(other.message, "2 issue(s) in other changed files") {
		t.Errorf("the foreign count is wrong or missing: %q", other.message)
	}

	mine := postLintVerdict(pkg, file, file+":7:2: ineffassign: x assigned and not used (ineffassign)\n\tx := 1\n\t^\n"+foreign, exitWith(t, lintIssuesFound), false)
	if mine == nil || mine.code != 2 || !strings.Contains(mine.message, "1 issue(s) in "+file) {
		t.Fatalf("an issue in the edited file did not block: %+v", mine)
	}
	if strings.Contains(mine.message, "y_test.go") || strings.Contains(mine.message, "z.go") {
		t.Errorf("the blocking message carries another file's issues: %q", mine.message)
	}

	broken := "internal/le/x/a.go:1: : # github.com/ze-software/ze/internal/le/x\n" +
		"internal/le/x/b_test.go:319:56: not enough arguments in call to f\n" +
		"\thave (string)\n\twant (string, string) (typecheck)\n" +
		"1 issues:\n* typecheck: 1\n"
	build := postLintVerdict(pkg, file, broken, exitWith(t, lintIssuesFound), false)
	if build == nil || build.code != 2 || !strings.Contains(build.message, pkg+" does not build") {
		t.Errorf("a package that does not build was not blocked: %+v", build)
	}
}

// lintProbeFixture builds a throwaway module holding one unformatted Go file,
// and a PATH that holds the real gofmt beside a stand-in golangci-lint. The
// stand-in leaves a marker file when it is started, reports one issue in the
// edited file and exits as a run that found issues, and answers the release
// question as the pinned golangci-lint does, so a test reads whether
// postFormatGo started a linter process without running the real one. It
// answers the module root, the edited file and the marker's path.
func lintProbeFixture(t *testing.T) (root, edited, marker string) {
	t.Helper()
	gofmt, err := exec.LookPath("gofmt")
	if err != nil {
		t.Fatalf("gofmt is not on PATH, so the format step cannot be judged: %v", err)
	}
	root = t.TempDir()
	writeHookFixture(t, root, "go.mod", "module example.test/sample\n\ngo 1.24\n")
	writeHookFixture(t, root, "pkg/x.go", unformattedGo)
	tools := t.TempDir()
	marker = filepath.Join(tools, "lint-started")
	// The marker is written before the release question is answered, so a
	// subagent's edit that only asked for the release would still be seen.
	script := "#!/bin/sh\n: > '" + marker + "'\n" +
		"if [ \"$1\" = version ]; then printf 'dep\\t%s\\t%s\\t\\n' '" + lintversion.Module + "' '" + lintversion.Pinned + "'; exit 0; fi\n" +
		"echo 'pkg/x.go:1:1: stand-in issue (standin)'\nexit " + strconv.Itoa(lintIssuesFound) + "\n"
	if err := os.WriteFile(filepath.Join(tools, "golangci-lint"), []byte(script), 0o700); err != nil { //nolint:gosec // an executable stand-in the test itself wrote
		t.Fatal(err)
	}
	t.Setenv("PATH", tools+string(os.PathListSeparator)+filepath.Dir(gofmt))
	return root, filepath.Join(root, "pkg", "x.go"), marker
}

// VALIDATES: AC-12. A subagent's Go edit comes out formatted, starts no
// linter process and gets no verdict: its payload names the agent, which is
// what makes it a subagent's, with the harness's fork setting set or empty.
// The same setting with no agent id is the main thread's edit, which lints
// (TestForkVariableDoesNotMakeTheMainThreadASubagent).
// PREVENTS: a subagent starting a 60s lint outside job admission on every Go
// edit, and the opposite repair that skips the format step with the lint.
func TestSubagentEditFormatsAndSkipsLint(t *testing.T) {
	for name, setting := range map[string]string{"agent id in the payload": "", "agent id in the payload, fork variable set": "1"} {
		t.Run(name, func(t *testing.T) {
			root, edited, marker := lintProbeFixture(t)
			payload := Payload{ToolName: "Edit", ToolInput: map[string]any{"file_path": edited}, AgentID: "agent-1"}
			t.Setenv(forkVariable, setting)

			code, message, found := Probe("postFormatGo", payload, root)
			if !found {
				t.Fatal("postFormatGo is not registered in nativeHookActions")
			}
			if code != 0 || message != "" {
				t.Errorf("a subagent's edit got a lint verdict (code %d): %q", code, message)
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Errorf("a subagent's edit started the linter (marker stat: %v)", err)
			}
			body, err := os.ReadFile(edited) //nolint:gosec // the fixture file this test wrote
			if err != nil {
				t.Fatal(err)
			}
			if want := "package sample\n\nvar misaligned = 1\n"; string(body) != want {
				t.Errorf("the edited file was not formatted:\n got %q\nwant %q", body, want)
			}
		})
	}
}

// VALIDATES: a gofmt run that ran out of time is a blocking verdict that says
// the syntax and the lint are unchecked, and a run that formatted answers none.
// PREVENTS: a loaded machine skipping both checks in silence.
func TestFormatThatRanOutOfTimeSaysSo(t *testing.T) {
	got := formatVerdict("x.go", "", os.ErrDeadlineExceeded, true)
	if got == nil || got.code != 2 || !strings.Contains(got.message, "syntax and its lint are unchecked") {
		t.Errorf("an expired gofmt answered %+v, want a blocking verdict naming both checks", got)
	}
	if got := formatVerdict("x.go", "", nil, false); got != nil {
		t.Errorf("a formatted file answered %+v, want none", got)
	}
}

// VALIDATES: a Go edit that does not parse is refused with gofmt's error, which
// names the line, for a subagent and for the main thread, and no lint starts on
// a file nothing can parse.
// PREVENTS: a subagent, whose edits get no lint, handing back a file with a
// missing bracket and learning of it only from the main thread's test run.
func TestEditThatDoesNotParseIsRefused(t *testing.T) {
	for name, agent := range map[string]string{"subagent": "agent-1", "main thread": ""} {
		t.Run(name, func(t *testing.T) {
			root, edited, marker := lintProbeFixture(t)
			if err := os.WriteFile(edited, []byte("package sample\n\nfunc broken( {\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			payload := Payload{ToolName: "Edit", ToolInput: map[string]any{"file_path": edited}, AgentID: agent}
			code, message, found := Probe("postFormatGo", payload, root)
			if !found {
				t.Fatal("postFormatGo is not registered in nativeHookActions")
			}
			if code != 2 || !strings.Contains(message, "x.go:3:") {
				t.Errorf("code %d, message %q, want 2 and the line of the error", code, message)
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Errorf("a file that does not parse was linted (marker stat: %v)", err)
			}
		})
	}
}

// VALIDATES: AC-12 survivor. The main thread's Go edit is still formatted,
// and the linter still runs on its package and blocks on an issue in the file.
// PREVENTS: the subagent branch swallowing the main thread's lint.
func TestMainThreadEditStillLints(t *testing.T) {
	root, edited, marker := lintProbeFixture(t)

	code, message, found := Probe("postFormatGo", Payload{ToolName: "Edit", ToolInput: map[string]any{"file_path": edited}}, root)
	if !found {
		t.Fatal("postFormatGo is not registered in nativeHookActions")
	}
	if _, err := os.Stat(marker); err != nil {
		t.Errorf("the main thread's edit did not start the linter: %v", err)
	}
	if code != 2 || !strings.Contains(message, "1 issue(s) in pkg/x.go") {
		t.Errorf("the linter's issue in the edited file did not block (code %d): %q", code, message)
	}
	body, err := os.ReadFile(edited) //nolint:gosec // the fixture file this test wrote
	if err != nil {
		t.Fatal(err)
	}
	if want := "package sample\n\nvar misaligned = 1\n"; string(body) != want {
		t.Errorf("the edited file was not formatted:\n got %q\nwant %q", body, want)
	}
}

// VALIDATES: the post-edit lint starts the real golangci-lint even when the le
// shim comes first on PATH, as `le setup` arranges it, and still judges its
// output. Method: a shim carrying leexec.ShimMarker, which leaves a marker of
// its own, sits in a PATH entry ahead of the stand-in linter.
// PREVENTS: the main thread's lint going through `le exec`, which waits for a
// job slot (job.HoldTool) and spent the hook's 60s budget behind a test run.
func TestMainThreadLintSkipsTheShim(t *testing.T) {
	root, edited, marker := lintProbeFixture(t)
	shims := t.TempDir()
	shimMarker := filepath.Join(shims, "shim-started")
	shim := "#!/bin/sh\n" + leexec.ShimMarker + "\n: > '" + shimMarker + "'\nexit 0\n"
	if err := os.WriteFile(filepath.Join(shims, "golangci-lint"), []byte(shim), 0o700); err != nil { //nolint:gosec // an executable stand-in the test itself wrote
		t.Fatal(err)
	}
	t.Setenv("PATH", shims+string(os.PathListSeparator)+os.Getenv("PATH"))

	code, message, found := Probe("postFormatGo", Payload{ToolName: "Edit", ToolInput: map[string]any{"file_path": edited}}, root)
	if !found {
		t.Fatal("postFormatGo is not registered in nativeHookActions")
	}
	if _, err := os.Stat(shimMarker); !os.IsNotExist(err) {
		t.Errorf("the post-edit lint started the le shim (marker stat: %v)", err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Errorf("the post-edit lint did not start the real linter behind the shim: %v", err)
	}
	if code != 2 || !strings.Contains(message, "1 issue(s) in pkg/x.go") {
		t.Errorf("the real linter's issue in the edited file did not block (code %d): %q", code, message)
	}
}

// VALIDATES: MultiEdit Go edits are formatted by postFormatGo just like Write
// and Edit.
// PREVENTS: MultiEdit silently leaving unformatted Go on disk.
func TestMultiEditFormatsGoFile(t *testing.T) {
	root, edited, _ := lintProbeFixture(t)
	payload := Payload{
		ToolName:  toolMultiEdit,
		ToolInput: map[string]any{"file_path": edited},
		AgentID:   "agent-1",
	}
	code, message, found := Probe("postFormatGo", payload, root)
	if !found {
		t.Fatal("postFormatGo is not registered in nativeHookActions")
	}
	if code != 0 || message != "" {
		t.Fatalf("subagent MultiEdit got unexpected verdict (code %d): %q", code, message)
	}
	body, err := os.ReadFile(edited) //nolint:gosec // the fixture file this test wrote
	if err != nil {
		t.Fatal(err)
	}
	if want := "package sample\n\nvar misaligned = 1\n"; string(body) != want {
		t.Fatalf("MultiEdit did not format the Go file:\n got %q\nwant %q", body, want)
	}
}

// VALIDATES: postLintVerdict reports up to 15 issues in the edited file in one
// turn rather than truncating at 3, and reports how many remain.
// PREVENTS: forcing 3-4 repeated slow lint cycles when a file has >3 findings.
func TestPostLintShowsUpToFifteenIssues(t *testing.T) {
	const file = "internal/le/x/x.go"
	var out strings.Builder
	for line := 1; line <= 17; line++ {
		out.WriteString(file + ":" + strconv.Itoa(line) + ":1: issue number " + strconv.Itoa(line) + " (godot)\n")
	}
	verdict := postLintVerdict("./internal/le/x/...", file, out.String(), exitWith(t, lintIssuesFound), false)
	if verdict == nil || verdict.code != 2 {
		t.Fatalf("postLintVerdict = %+v, want blocking verdict", verdict)
	}
	if !strings.Contains(verdict.message, "issue number 15") {
		t.Errorf("verdict truncated before 15 issues:\n%s", verdict.message)
	}
	if strings.Contains(verdict.message, "issue number 16") {
		t.Errorf("verdict exceeded 15 displayed issues:\n%s", verdict.message)
	}
	if !strings.Contains(verdict.message, "2 more issue(s)") {
		t.Errorf("verdict did not report remaining count:\n%s", verdict.message)
	}
}

// VALIDATES: acquirePostLintSlot admits up to postLintMaxConcurrent concurrent
// holders through a symlinked tmp/ directory, refuses an additional holder once
// wait expires, and admits it as soon as a slot is released.
// PREVENTS: unbounded concurrent post-edit golangci-lint runs piling onto the
// host outside job admission.
func TestAcquirePostLintSlotCapsConcurrencyThroughSymlinkedTmp(t *testing.T) {
	root := t.TempDir()
	externalTmp := t.TempDir()
	if err := os.Symlink(externalTmp, filepath.Join(root, "tmp")); err != nil {
		t.Fatal(err)
	}

	releases := make([]func(), 0, postLintMaxConcurrent)
	for i := range postLintMaxConcurrent {
		release, err := acquirePostLintSlot(root, 100*time.Millisecond)
		if err != nil {
			t.Fatalf("acquire slot %d: %v", i, err)
		}
		releases = append(releases, release)
	}
	t.Cleanup(func() {
		for _, r := range releases {
			r()
		}
	})

	if _, err := acquirePostLintSlot(root, 120*time.Millisecond); err == nil {
		t.Fatal("third concurrent acquirePostLintSlot succeeded while all slots were held")
	}

	// Releasing one slot must immediately allow the next caller through.
	releases[0]()
	releases = releases[1:]

	next, err := acquirePostLintSlot(root, 200*time.Millisecond)
	if err != nil {
		t.Fatalf("acquirePostLintSlot after release: %v", err)
	}
	next()
}

// VALIDATES: postFormatGo records wait time, run time, and outcome (including
// issues and slot-full) to tmp/.ze-unadmitted-duration.txt, and a genuine
// defect introduced by the final edit in a multi-edit sequence is still caught.
// PREVENTS: slot queueing hiding developer wait time in telemetry, or
// concurrency capping letting a final-edit defect slip through unchecked.
func TestPostLintTelemetryRecordsWaitRunOutcomeAndCatchesFinalEditDefect(t *testing.T) {
	root, edited, _ := lintProbeFixture(t)
	if err := os.MkdirAll(filepath.Join(root, "tmp"), 0o750); err != nil {
		t.Fatal(err)
	}
	// Replace the stand-in linter so it passes when the file contains "clean"
	// and reports an issue when the final edit introduces "defectMarker".
	// Use POSIX shell read instead of grep because lintProbeFixture narrows PATH
	// to the stand-in dir and gofmt's directory.
	binDir, _, _ := strings.Cut(os.Getenv("PATH"), string(os.PathListSeparator))
	script := "#!/bin/sh\n" +
		"if [ \"$1\" = version ]; then printf 'dep\\t%s\\t%s\\t\\n' '" + lintversion.Module + "' '" + lintversion.Pinned + "'; exit 0; fi\n" +
		"while IFS= read -r line; do\n" +
		"  case \"$line\" in *defectMarker*) echo 'pkg/x.go:3:1: unused defectMarker (unused)'; exit " + strconv.Itoa(lintIssuesFound) + " ;; esac\n" +
		"done < '" + edited + "'\n" +
		"exit 0\n"
	if err := os.WriteFile(filepath.Join(binDir, "golangci-lint"), []byte(script), 0o700); err != nil { //nolint:gosec // test stand-in linter
		t.Fatal(err)
	}

	// Edit 1: clean code -> outcome=ok, code=0.
	if err := os.WriteFile(edited, []byte("package sample\n\nvar clean = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, msg, found := Probe("postFormatGo", Payload{ToolName: toolEdit, ToolInput: map[string]any{"file_path": edited}}, root)
	if !found || code != 0 {
		t.Fatalf("clean edit: found=%v code=%d msg=%q, want clean pass", found, code, msg)
	}

	// Edit 2 (final edit): introduces a genuine defect -> outcome=issues, code=2.
	if err := os.WriteFile(edited, []byte("package sample\n\nvar defectMarker = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, msg, found = Probe("postFormatGo", Payload{ToolName: toolEdit, ToolInput: map[string]any{"file_path": edited}}, root)
	if !found || code != 2 || !strings.Contains(msg, "unused defectMarker") {
		t.Fatalf("final edit defect: found=%v code=%d msg=%q, want blocking issue", found, code, msg)
	}

	body, err := os.ReadFile(filepath.Join(root, "tmp", ".ze-unadmitted-duration.txt")) //nolint:gosec // test fixture telemetry file
	if err != nil {
		t.Fatalf("read telemetry: %v", err)
	}
	text := string(body)
	if !strings.Contains(text, "./pkg outcome=ok wait=") || !strings.Contains(text, "./pkg outcome=issues wait=") {
		t.Errorf("telemetry missing ok/issues wait+run breakdown:\n%s", text)
	}
}
