// Design: docs/contributing/committing.md -- the lint report of create and push, which never refuses
// Related: lintgate.go -- LintState, lintChange, the lint create and push report
// Goal: prove create and push report the lint findings on the lines they add,
// say loudly when the lint did not run, and refuse nothing for either.
// Method: the compile gate's fixture checkout, with the golangci-lint run
// replaced by one that answers findings over the export the compile left.

package commit

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	golint "github.com/ze-software/ze/internal/le/go/lint"
	"github.com/ze-software/ze/internal/le/go/lintversion"
)

// VALIDATES: each lint state renders its `lint=` value, a finding on a line of
// its own, and a not-judged run with the lint command that answers it.
// PREVENTS: a lint that did not run reading quieter than a finding, or a
// report with no command to rerun the lint.
func TestLintLabelRendersEveryState(t *testing.T) {
	packages := []string{"./internal/le/commit", "./internal/le/go/lint"}
	scope := `./le go lint run scope "./internal/le/commit ./internal/le/go/lint"`

	ok := LintState{State: lintOK, Packages: packages}
	if got := ok.label("this commit"); got != "OK (2 package(s))" {
		t.Fatalf("ok label = %q", got)
	}
	found := LintState{State: lintFound, Packages: packages, Findings: []string{
		"internal/le/commit/lintgate.go:12:1: Comment should end in a period (godot)",
		"internal/le/go/lint/added.go:3:2: unused-parameter (revive)",
	}}
	text := found.label("this commit")
	if !strings.HasPrefix(text, "FINDINGS (2) on lines this commit adds;") {
		t.Fatalf("findings label does not open with the count:\n%s", text)
	}
	if !strings.Contains(text, scope) {
		t.Fatalf("findings label does not name the lint run that rechecks them:\n%s", text)
	}
	if !strings.HasSuffix(text, "\n  internal/le/commit/lintgate.go:12:1: Comment should end in a period (godot)"+
		"\n  internal/le/go/lint/added.go:3:2: unused-parameter (revive)") {
		t.Fatalf("findings label does not list each finding on its own line:\n%s", text)
	}
	notApplicable := LintState{State: lintNotApplicable, Detail: "no line added to a Go file"}
	if got := notApplicable.label("this commit"); got != "NOT-APPLICABLE (no line added to a Go file)" {
		t.Fatalf("not-applicable label = %q", got)
	}
	notJudged := LintState{State: lintNotJudged, Packages: packages, Detail: "the lint did not finish inside its 5m0s bound"}
	text = notJudged.label("this push")
	if !strings.HasPrefix(text, "NOT-JUDGED (the lint did not finish inside its 5m0s bound): lint did NOT run on what this push adds") {
		t.Fatalf("not-judged label does not say the lint did not run:\n%s", text)
	}
	if !strings.HasSuffix(text, "run it with: "+scope) {
		t.Fatalf("not-judged label does not end with the lint run:\n%s", text)
	}
	unscoped := LintState{State: lintNotJudged, Detail: "the added lines could not be read"}
	if !strings.HasSuffix(unscoped.label("this commit"), "run it with: ./le go lint run changed") {
		t.Fatalf("a not-judged run with no packages does not fall back to the change set:\n%s", unscoped.label("this commit"))
	}
}

// VALIDATES: a commit whose added lines carry a lint finding is still
// prepared, the lint runs in the export the compile left, and the report
// prints the finding on the added line and not the one on an unchanged line.
// PREVENTS: lint refusing a commit (ai/META-DECISIONS.md, "Ze is
// pre-release"), and a report that charges the commit with a line it did not
// add.
func TestCreateReportsLintFindingsAndStillPrepares(t *testing.T) {
	root := compileGateRepository(t, map[string]string{gateProdPath: gateProd, gateUserPath: gateUser})
	writeScaledChange(t, root)
	var exported string
	replaceLint(t, func(_ context.Context, run golint.AddedRun) golint.AddedVerdict {
		body, err := os.ReadFile(filepath.Join(run.Tree, filepath.FromSlash(gateProdPath)))
		if err == nil {
			exported = string(body)
		}
		all := []golint.Issue{
			{Path: gateProdPath, Line: 1, Column: 1, Message: "package comment missing", Linter: "revive"},
			{Path: gateProdPath, Line: 4, Column: 6, Message: "scale is unused", Linter: "unparam"},
		}
		return golint.AddedVerdict{State: golint.AddedFindings, Packages: run.Added.Packages(), Findings: run.Added.Select(all)}
	})

	prepared, err := compileGateCreate(t, root, &Options{Files: []string{gateProdPath, gateProdTestPath, gateUserPath}})

	if err != nil {
		t.Fatalf("a commit with a lint finding was refused: %v", err)
	}
	if exported != gateProdScaled {
		t.Fatalf("the lint did not read the tree the commit produces:\n%s", exported)
	}
	if prepared.Lint.State != lintFound {
		t.Fatalf("lint = %s, want findings", prepared.Lint.label("this commit"))
	}
	text := prepared.Text()
	if !strings.Contains(text, "\nlint=FINDINGS (1) on lines this commit adds;") {
		t.Fatalf("the create report prints no lint line:\n%s", text)
	}
	if !strings.Contains(text, "\n  prod/prod.go:4:6: scale is unused (unparam)\n") {
		t.Fatalf("the create report does not print the finding on the added line:\n%s", text)
	}
	if strings.Contains(text, "package comment missing") {
		t.Fatalf("the create report charges the commit with an unchanged line:\n%s", text)
	}
}

// VALIDATES: a commit prepared with no-compile is still linted, and a tree
// with no lint configuration reports NOT-JUDGED with the lint run to use, and
// is prepared.
// PREVENTS: no-compile silently skipping the lint, and a lint that could not
// run reading as clean.
func TestCreateReportsALintThatCouldNotRunAndStillPrepares(t *testing.T) {
	root := compileGateRepository(t, map[string]string{gateProdPath: gateProd, gateUserPath: gateUser})
	writeScaledChange(t, root)

	prepared, err := compileGateCreate(t, root, &Options{
		Files:     []string{gateProdPath, gateProdTestPath, gateUserPath},
		NoCompile: "the lint gate's own fixture",
	})

	if err != nil {
		t.Fatalf("a commit whose lint could not run was refused: %v", err)
	}
	if prepared.Lint.State != lintNotJudged {
		t.Fatalf("lint = %+v, want not judged", prepared.Lint)
	}
	text := prepared.Text()
	if !strings.Contains(text, "\nlint=NOT-JUDGED (the tree holds no "+golint.ConfigName) {
		t.Fatalf("the create report does not say why the lint did not run:\n%s", text)
	}
	if !strings.Contains(text, `run it with: ./le go lint run scope "./prod ./user"`) {
		t.Fatalf("the create report does not give the lint run for the commit's packages:\n%s", text)
	}
}

// VALIDATES: a commit whose golangci-lint is of another release than the
// pinned one is prepared, and its report reads NOT-JUDGED with the installed
// and pinned releases as the reason, then CI's install line run in the
// checkout before the scoped lint. The lint is handed the release-checking
// Linter.
// PREVENTS: a stale linter's "0 issues" reading as OK in the lint= report,
// so the push meets the finding in CI's lint stage first.
func TestCreateReportsALinterOfAnotherReleaseAndStillPrepares(t *testing.T) {
	root := compileGateRepository(t, map[string]string{gateProdPath: gateProd, gateUserPath: gateUser})
	writeScaledChange(t, root)
	stale := func(context.Context, string, []string) (string, error) {
		return "dep\t" + lintversion.Module + "\tv2.14.0\t\n", nil
	}
	replaceLint(t, func(ctx context.Context, run golint.AddedRun) golint.AddedVerdict {
		if run.Linter == nil {
			t.Error("the lint was handed no Linter, so nothing checks the linter's release")
		}
		refusal := lintversion.Check(ctx, stale, "/bin/golangci-lint", nil, run.Repo)
		if refusal == nil {
			t.Error("lintversion.Check passed v2.14.0")
			return golint.AddedVerdict{State: golint.AddedClean, Packages: run.Added.Packages()}
		}
		return golint.AddedVerdict{State: golint.AddedNotJudged, Packages: run.Added.Packages(),
			Detail: lintversion.Line(refusal), Fix: refusal.Fix()}
	})

	prepared, err := compileGateCreate(t, root, &Options{Files: []string{gateProdPath, gateProdTestPath, gateUserPath}})

	if err != nil {
		t.Fatalf("a commit whose linter is of another release was refused: %v", err)
	}
	text := prepared.Text()
	if !strings.Contains(text, "\nlint=NOT-JUDGED (the installed golangci-lint (/bin/golangci-lint) is v2.14.0, but this repository pins "+
		lintversion.Pinned) {
		t.Fatalf("the create report does not say which release the linter is:\n%s", text)
	}
	want := "run it with: cd " + root + " && " + lintversion.InstallLine + ` && ./le go lint run scope "./prod ./user"`
	if !strings.Contains(text, want) {
		t.Fatalf("the create report does not give CI's install line before the lint run:\n%s", text)
	}
}

// VALIDATES: the push report prints its lint line before the script line.
// PREVENTS: a finding read only after the push script already ran.
func TestPushTextPrintsTheLintBeforeTheScript(t *testing.T) {
	prepared := pushPrepared{
		Script: "tmp/commit-0000-push.sh", Target: "abc", Remote: "origin", Branch: "refs/heads/main", Applicable: true,
		Lint: LintState{State: lintFound, Packages: []string{"./prod"}, Findings: []string{"prod/prod.go:4:6: scale is unused (unparam)"}},
	}
	text := prepared.Text()
	if !strings.HasPrefix(text, "lint=FINDINGS (1) on lines this push adds;") {
		t.Fatalf("the push report does not open with its lint line:\n%s", text)
	}
	if strings.Index(text, "\nscript=") < strings.Index(text, "prod/prod.go:4:6") {
		t.Fatalf("the script line comes before the finding:\n%s", text)
	}
}

// replaceLint answers every lint of this test with answer, and restores the
// real run when the test ends. The test MUST NOT call t.Parallel.
func replaceLint(t *testing.T, answer func(context.Context, golint.AddedRun) golint.AddedVerdict) {
	t.Helper()
	previous := lintAdded
	lintAdded = answer
	t.Cleanup(func() { lintAdded = previous })
}
