// Design: docs/contributing/committing.md -- the lint report of `./le commit create` and `./le commit push`, which never refuses
// Related: added.go -- ParseAddedLines, Select, ParseReport, LintAdded
//
// VALIDATES: the lint of a change reports exactly the findings on the lines
// the change adds: the zero-context diff is read for the new side of Go files
// only, a finding off those lines is dropped, and a run that linted nothing
// answers not judged, never clean.
// PREVENTS: a commit report that charges the author with a finding on a line
// they did not write, hides one on a line they did, or reads a lint that
// never ran as a clean result.

package golint

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// addedDiff is a `git diff -U0` of a modified file (a pure deletion hunk and a
// two-line addition whose second line begins with "++ "), a new file, a
// deleted file and a file that is not Go.
const addedDiff = `diff --git a/pkg/a.go b/pkg/a.go
index 1111111..2222222 100644
--- a/pkg/a.go
+++ b/pkg/a.go
@@ -3 +2,0 @@ package pkg
-// gone
@@ -10,0 +10,2 @@ func A() {
+	x := 1
+++ y
diff --git a/pkg/sub/b.go b/pkg/sub/b.go
new file mode 100644
index 0000000..3333333
--- /dev/null
+++ b/pkg/sub/b.go
@@ -0,0 +1,3 @@
+package sub
+
+func B() {}
diff --git a/old.go b/old.go
deleted file mode 100644
index 4444444..0000000
--- a/old.go
+++ /dev/null
@@ -1,2 +0,0 @@
-package main
-func main() {}
diff --git a/README.md b/README.md
index 5555555..6666666 100644
--- a/README.md
+++ b/README.md
@@ -1 +1 @@
-old
+new
`

// VALIDATES: ParseAddedLines answers the new-side spans of Go files only.
// PREVENTS: a deletion, a deleted file, a file that is not Go, or an added
// line that begins with "++ " being read as an added span or a file name.
func TestParseAddedLinesReadsTheNewSideOfGoFiles(t *testing.T) {
	added, err := ParseAddedLines(addedDiff)
	if err != nil {
		t.Fatalf("the diff was refused: %v", err)
	}
	want := AddedLines{
		"pkg/a.go":     {{first: 10, last: 11}},
		"pkg/sub/b.go": {{first: 1, last: 3}},
	}
	if len(added) != len(want) {
		t.Fatalf("added = %v, want %v", added, want)
	}
	for file, spans := range want {
		if !slices.Equal(added[file], spans) {
			t.Fatalf("%s spans = %v, want %v", file, added[file], spans)
		}
	}
	if got := added.Packages(); !slices.Equal(got, []string{"./pkg", "./pkg/sub"}) {
		t.Fatalf("packages = %v, want ./pkg ./pkg/sub", got)
	}
}

// VALIDATES: ParseAddedLines leaves out the files CI's `./...` lint does not
// reach: the module's vendor tree, and testdata, dot and underscore
// directories. A package at the module root, and one that only holds "vendor"
// in its name or below the root, stay in.
// PREVENTS: a push that adds a dependency reporting findings in vendored code,
// which CI never lints and nobody may fix there.
func TestParseAddedLinesLeavesOutWhatCIDoesNotLint(t *testing.T) {
	kept := []string{"main.go", "pkg/a.go", "pkg/vendor/b.go", "vendored/c.go"}
	left := []string{"vendor/example.com/x/d.go", "pkg/testdata/case/e.go", ".golangci/ruleguard/f.go", "pkg/_old/g.go"}
	var diff strings.Builder
	for _, name := range append(slices.Clone(kept), left...) {
		diff.WriteString("diff --git a/" + name + " b/" + name + "\n--- /dev/null\n+++ b/" + name + "\n@@ -0,0 +1 @@\n+package x\n")
	}
	added, err := ParseAddedLines(diff.String())
	if err != nil {
		t.Fatalf("the diff was refused: %v", err)
	}
	for _, name := range kept {
		if !slices.Equal(added[name], []lineSpan{{first: 1, last: 1}}) {
			t.Errorf("%s spans = %v, want its one added line", name, added[name])
		}
	}
	for _, name := range left {
		if spans, ok := added[name]; ok {
			t.Errorf("%s spans = %v, want it left out", name, spans)
		}
	}
}

// VALIDATES: a hunk header that does not parse is refused, never skipped.
// PREVENTS: a malformed diff read as one that adds nothing.
func TestParseAddedLinesRefusesAMalformedHunk(t *testing.T) {
	_, err := ParseAddedLines("diff --git a/x.go b/x.go\n--- a/x.go\n+++ b/x.go\n@@ -1 +z @@\n+x\n")
	if err == nil {
		t.Fatal("a hunk header with no readable new range was accepted")
	}
}

// VALIDATES: Select keeps a finding on an added line and drops one on an
// unchanged line of the same file or in a file the change did not touch.
// PREVENTS: the report charging a commit with findings it did not add.
func TestSelectKeepsOnlyFindingsOnAddedLines(t *testing.T) {
	added := AddedLines{"pkg/a.go": {{first: 10, last: 11}}}
	findings := []Issue{
		{Path: "pkg/a.go", Line: 11, Column: 2, Message: "second", Linter: "godot"},
		{Path: "pkg/a.go", Line: 9, Column: 1, Message: "before", Linter: "godot"},
		{Path: "pkg/a.go", Line: 10, Column: 1, Message: "first", Linter: "revive"},
		{Path: "pkg/a.go", Line: 12, Column: 1, Message: "after", Linter: "godot"},
		{Path: "pkg/other.go", Line: 10, Column: 1, Message: "untouched", Linter: "godot"},
	}
	kept := added.Select(findings)
	if len(kept) != 2 {
		t.Fatalf("kept %v, want the two findings on lines 10 and 11", kept)
	}
	if got := kept[0].String(); got != "pkg/a.go:10:1: first (revive)" {
		t.Fatalf("first kept = %q", got)
	}
	if got := kept[1].String(); got != "pkg/a.go:11:2: second (godot)" {
		t.Fatalf("second kept = %q", got)
	}
}

// VALIDATES: ParseReport reads golangci-lint's JSON report and makes an
// absolute path relative to the linted tree.
// PREVENTS: a finding whose absolute path never matches the diff's relative
// one, which would drop every finding and read as clean.
func TestParseReportMakesPathsRelativeToTheTree(t *testing.T) {
	tree := filepath.Join(t.TempDir(), "tree")
	body := `{"Issues":[{"FromLinter":"godot","Text":"Comment should end in a period\nmore","Pos":{"Filename":"` +
		filepath.ToSlash(filepath.Join(tree, "pkg", "a.go")) + `","Line":10,"Column":1}},` +
		`{"FromLinter":"revive","Text":"exported","Pos":{"Filename":"pkg/sub/b.go","Line":3,"Column":6}}],"Report":{}}`
	findings, err := ParseReport([]byte(body), tree)
	if err != nil {
		t.Fatalf("the report was refused: %v", err)
	}
	if len(findings) != 2 {
		t.Fatalf("findings = %v, want two", findings)
	}
	if got := findings[0].String(); got != "pkg/a.go:10:1: Comment should end in a period (godot)" {
		t.Fatalf("first finding = %q", got)
	}
	if findings[1].Path != "pkg/sub/b.go" {
		t.Fatalf("second path = %q", findings[1].Path)
	}
	if _, err := ParseReport([]byte("not json"), tree); err == nil {
		t.Fatal("a report that does not parse was accepted")
	}
}

// VALIDATES: a run that reports a typecheck finding is not judged, and a run
// whose findings all sit off the added lines is clean.
// PREVENTS: a package that does not type-check, whose linters never ran,
// reading as a clean lint.
func TestJudgedRefusesToCallATypecheckFailureClean(t *testing.T) {
	added := AddedLines{"pkg/a.go": {{first: 10, last: 10}}}
	verdict := AddedVerdict{Packages: []string{"./pkg"}}

	typecheck := verdict.judged(added, []Issue{{Path: "pkg/b.go", Line: 1, Column: 1, Message: "undefined: x", Linter: typecheckLinter}})
	if typecheck.State != AddedNotJudged {
		t.Fatalf("state = %d, want not judged", typecheck.State)
	}
	if !strings.Contains(typecheck.Detail, "undefined: x") {
		t.Fatalf("detail does not carry the typecheck finding: %s", typecheck.Detail)
	}
	clean := verdict.judged(added, []Issue{{Path: "pkg/a.go", Line: 3, Column: 1, Message: "old", Linter: "godot"}})
	if clean.State != AddedClean {
		t.Fatalf("state = %d, want clean when no finding sits on an added line", clean.State)
	}
	found := verdict.judged(added, []Issue{{Path: "pkg/a.go", Line: 10, Column: 1, Message: "new", Linter: "godot"}})
	if found.State != AddedFindings || len(found.Findings) != 1 {
		t.Fatalf("verdict = %+v, want one finding", found)
	}
}

// VALIDATES: LintAdded answers not applicable for a change that adds no Go
// line, and not judged, naming its packages, for a tree with no lint
// configuration, without starting golangci-lint.
// PREVENTS: a tree nobody can lint reading as clean.
func TestLintAddedAnswersWithoutALinterWhenItCannotLint(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	tree := t.TempDir()

	none := LintAdded(ctx, AddedRun{Repo: tree, Tree: tree, Added: AddedLines{}})
	if none.State != AddedNotApplicable {
		t.Fatalf("state = %d, want not applicable", none.State)
	}
	unconfigured := LintAdded(ctx, AddedRun{Repo: tree, Tree: tree, Added: AddedLines{"pkg/a.go": {{first: 1, last: 1}}}})
	if unconfigured.State != AddedNotJudged {
		t.Fatalf("state = %d, want not judged", unconfigured.State)
	}
	if !strings.Contains(unconfigured.Detail, configName) {
		t.Fatalf("detail does not name the missing configuration: %s", unconfigured.Detail)
	}
	if !slices.Equal(unconfigured.Packages, []string{"./pkg"}) {
		t.Fatalf("packages = %v, want ./pkg", unconfigured.Packages)
	}
	if _, err := os.Stat(filepath.Join(tree, configName)); err == nil {
		t.Fatal("the fixture tree holds a lint configuration")
	}
}

// VALIDATES: the command keeps the host pass's flags, uncaps the findings,
// writes the JSON report and bounds the run, with the packages last.
// PREVENTS: a finding on an added line hidden behind golangci-lint's
// per-linter cap, or an unbounded run.
func TestAddedArgvKeepsTheHostPassAndUncapsTheFindings(t *testing.T) {
	pass := PassPlan{
		Command:  []string{lintProgram, "run", "-j", "4", allowParallel, "./pkg", "./pkg/sub"},
		Packages: []string{"./pkg", "./pkg/sub"},
	}
	got := addedArgv("/bin/golangci-lint", &pass, "/tmp/report.json", 90*time.Second)
	want := []string{"/bin/golangci-lint", "run", "-j", "4", allowParallel,
		"--max-issues-per-linter=0", "--max-same-issues=0", "--output.json.path=/tmp/report.json", "--timeout=1m30s",
		"./pkg", "./pkg/sub"}
	if !slices.Equal(got, want) {
		t.Fatalf("argv = %v\nwant %v", got, want)
	}
}
