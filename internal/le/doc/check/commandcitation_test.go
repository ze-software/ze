package doccheck

import (
	"strconv"
	"strings"
	"testing"

	leretired "github.com/ze-software/ze/internal/le/le/retired"
	leroot "github.com/ze-software/ze/internal/le/le/root"
)

// judgedReason answers the reason leroot.JudgeCitation gives for words, the
// reason an unheld finding must carry, and fails the test when it holds them.
func judgedReason(t *testing.T, words ...string) string {
	t.Helper()
	err := leroot.JudgeCitation(words)
	if err == nil {
		t.Fatalf("le holds `le %s`, so it cannot stand for a line le does not hold", strings.Join(words, " "))
	}
	return err.Error()
}

// retiredTagLine answers a line that names the first retired build tag
// package leretired declares, and that tag, so this file names no retired
// form itself.
func retiredTagLine(t *testing.T) (string, string) {
	t.Helper()
	for _, retired := range leretired.Retirements() {
		if retired.Kind == leretired.RetiredTag {
			return "//go:build " + retired.Old + "\n", retired.Old
		}
	}
	t.Fatal("leretired declares no retired build tag")
	return "", ""
}

// TestNoCitationNamesAVerbTheRegistryDoesNotHold proves the retired-name sweep
// judges every cited le command against what le registers (AC-25 of
// spec-le-cli-usability), a former spelling of a command included.
//
// VALIDATES: a cited area, namespace or first verb le does not hold fails the
// gate with its file and line, a former spelling among them with the reason
// leroot.JudgeCitation gives and no name of what replaced it; a held one and
// a record do not.
// PREVENTS: a page or a Go string keeping a command le never had or no longer
// holds, and a former spelling skipped or answered with its replacement.
//
// Method: a fixture checkout cites a held command, a verb the `doc check` area
// does not hold, an area le does not hold, a shipped Go argv naming an absent
// verb, a former spelling (`le test-unit all`, which le now spells `le test
// unit all`), and an absent verb in a historical record. The `doc check` area
// registers in this test binary, so the registry answers for it. The four
// citations le does not hold are refused with their file and line and the
// check answers 1; the held one is not, and the record is not judged.
func TestNoCitationNamesAVerbTheRegistryDoesNotHold(t *testing.T) {
	root := fixtureRepository(t, map[string]string{
		"docs/held.md":        "Run `le doc check links` to check the links.\n",
		"docs/verb.md":        "first line\nRun `le doc check no-such-verb` here.\n",
		"docs/area.md":        "Run `le no-such-area` here.\n",
		"internal/x/x.go":     `cmd := exec.Command("le", "doc", "check", "absent")` + "\n",
		"docs/retired.md":     "Run `le test-unit all` here.\n",
		"plan/learned/old.md": "We ran `le doc check no-such-verb` that day.\n",
	})

	report, code := runRetiredCheck(root)
	swept, ok := report.(retiredReport)
	if !ok {
		t.Fatalf("report is %T, want retiredReport: %v", report, report)
	}
	if code != 1 {
		t.Errorf("exit code=%d, want 1: a cited command le does not hold fails the gate\n%s", code, swept.Text())
	}

	want := []UnheldCitation{
		{File: "docs/area.md", Line: 1, Cited: "le no-such-area"},
		{File: "docs/retired.md", Line: 1, Cited: "le test-unit all"},
		{File: "docs/verb.md", Line: 2, Cited: "le doc check no-such-verb"},
		{File: "internal/x/x.go", Line: 1, Cited: "le doc check absent"},
	}
	if len(swept.Unheld) != len(want) {
		t.Fatalf("unheld=%+v, want %d findings %+v", swept.Unheld, len(want), want)
	}
	for index, finding := range swept.Unheld {
		if finding.File != want[index].File || finding.Line != want[index].Line || finding.Cited != want[index].Cited {
			t.Errorf("finding %d=%+v, want %+v", index, finding, want[index])
		}
		if finding.Reason == "" {
			t.Errorf("finding %d names no reason: %+v", index, finding)
		}
	}
	if !strings.Contains(swept.Unheld[2].Reason, "holds no action no-such-verb") {
		t.Errorf("verb reason=%q, want it to name the verb le does not hold", swept.Unheld[2].Reason)
	}
	if !strings.Contains(swept.Unheld[2].Reason, "links") {
		t.Errorf("verb reason=%q, want it to list the verbs the area holds", swept.Unheld[2].Reason)
	}
	if !strings.Contains(swept.Unheld[0].Reason, "no-such-area") {
		t.Errorf("area reason=%q, want it to name the area le does not hold", swept.Unheld[0].Reason)
	}
	former := swept.Unheld[1]
	if wantReason := judgedReason(t, "test-unit", "all"); former.Reason != wantReason {
		t.Errorf("former spelling reason=%q, want the resolver's own %q", former.Reason, wantReason)
	}
	if strings.Contains(former.Reason, "test unit") {
		t.Errorf("former spelling reason=%q names its replacement, so a rename layer survives", former.Reason)
	}
	if len(swept.Rows) != len(leretired.Retirements()) {
		t.Errorf("the report holds %d rows, want one per retired name (%d): a former command must not be a row",
			len(swept.Rows), len(leretired.Retirements()))
	}
	if swept.Lines != 0 {
		t.Errorf("the report counts %d line(s) naming a retired name, want 0: a former command is a citation\n%s",
			swept.Lines, swept.Text())
	}
	if !strings.Contains(swept.Text(), "unheld docs/verb.md:2: le doc check no-such-verb") {
		t.Errorf("text does not name the unheld citation:\n%s", swept.Text())
	}
	if !strings.Contains(swept.Text(), "unheld docs/retired.md:1: le test-unit all: "+former.Reason+"\n") {
		t.Errorf("text does not name the former spelling as an unheld citation:\n%s", swept.Text())
	}

	// A checkout whose only finding is one unheld citation fails the gate on
	// that citation alone.
	alone := fixtureRepository(t, map[string]string{
		"docs/held.md": "Run `le doc check links` to check the links.\n",
		"docs/verb.md": "first line\nRun `le doc check no-such-verb` here.\n",
	})
	if _, code := runRetiredCheck(alone); code != 1 {
		t.Errorf("exit code=%d with one unheld citation and no retired name, want 1", code)
	}
}

// TestUnheldCitationIsNotJudgedInTestCodeOrSpecs proves the two declared path
// rules of the unheld-citation judgement (citationUnjudgedRules): test code
// and plan/ specs are not judged for a command le does not hold, a former
// spelling included, while the same citation in a doc and in shipped Go is,
// and a retired build tag in either skipped kind is still reported by its row.
//
// VALIDATES: a citation of a verb le does not hold is reported in docs/ and
// in a shipped .go string, and not in a _test.go, under internal/test/, in a
// test/**/*.ci, or in a plan/ spec; a former spelling in a _test.go and a
// plan/ spec is reported nowhere; the retired-name judgement still reads a
// _test.go and a plan/ spec.
// PREVENTS: the path rules widening into shipped code or the instruction
// corpus, or silencing the retired-name sweep where they apply.
//
// Method: one fixture checkout writes the same unheld citation into each kind
// of file, and a former spelling and a retired build tag into a _test.go and a
// plan/ spec, then compares the unheld findings with the two judged files
// exactly.
func TestUnheldCitationIsNotJudgedInTestCodeOrSpecs(t *testing.T) {
	tagLine, tag := retiredTagLine(t)
	formerLine := "Run `le test-unit all` here.\n"
	argv := `cmd := exec.Command("le", "doc", "check", "absent")` + "\n"
	span := "Run `le doc check no-such-verb` here.\n"

	root := fixtureRepository(t, map[string]string{
		"docs/verb.md":                   span,
		"internal/x/x.go":                argv,
		"internal/x/x_test.go":           argv,
		"internal/test/fixture/f.go":     argv,
		"test/plugin/t.ci":               span,
		"plan/release/spec-x.md":         span,
		"plan/release/spec-retired.md":   formerLine + tagLine,
		"internal/y/retired_use_test.go": "// " + formerLine + tagLine,
	})

	report, _ := runRetiredCheck(root)
	swept, ok := report.(retiredReport)
	if !ok {
		t.Fatalf("report is %T, want retiredReport: %v", report, report)
	}
	want := []UnheldCitation{
		{File: "docs/verb.md", Line: 1, Cited: "le doc check no-such-verb"},
		{File: "internal/x/x.go", Line: 1, Cited: "le doc check absent"},
	}
	if len(swept.Unheld) != len(want) {
		t.Fatalf("unheld=%+v, want exactly %+v", swept.Unheld, want)
	}
	for index, finding := range swept.Unheld {
		if finding.File != want[index].File || finding.Line != want[index].Line || finding.Cited != want[index].Cited {
			t.Errorf("finding %d=%+v, want %+v", index, finding, want[index])
		}
	}
	if !retiredFound(swept, tag, "plan/release/spec-retired.md", 2) {
		t.Errorf("a retired build tag in a plan/ spec is not reported:\n%s", swept.Text())
	}
	if !retiredFound(swept, tag, "internal/y/retired_use_test.go", 2) {
		t.Errorf("a retired build tag in a _test.go is not reported:\n%s", swept.Text())
	}
}

// TestCitationFindsArgvWithAVariableProgram proves the citation judgement
// reads a Go argv whose program is not the literal "le": a variable named le,
// or a helper named for le, the two shapes the ui fixtures run le in. A
// former spelling cited in those shapes is refused like any other word le
// does not hold.
//
// VALIDATES: `helper(ctx, work, nil, le, "<word>")`, `runLE(nil, "<word>")`
// and `leSTERun(ctx, ..., "<word>", ...)` are each read as an le citation at
// their file and line, with the reason leroot.JudgeCitation gives; a literal
// in a call that does not run le, and a held command in the same shape, are
// not reported.
// PREVENTS: `helper(ctx, work, nil, le, "docvalid")` and
// `runLE(nil, "port-defaults", "selftest")` passing the gate while the
// fixture fails with "unknown command".
func TestCitationFindsArgvWithAVariableProgram(t *testing.T) {
	root := fixtureRepository(t, map[string]string{
		"internal/x/fixture.go": strings.Join([]string{
			"package x",
			`	listing, err := uiLeDocvalidAnswersRunCommand(ctx, work, nil, le, "docvalid")`,
			`	portCases, err := runLE(nil, "port-defaults", "selftest", "|", "json")`,
			`	scoped, err := runLE(scopeEnv, "staticcheck-feature-matrix", "rows")`,
			`	got, err := leSTERun(ctx, export, nil, "verify", "lock")`,
			`	reader, err := os.ReadFile(filepath.Join(root, "feature-tags"))`,
			`	area := New("web-assets", nil)`,
			`	listing, err := uiLeDocvalidAnswersRunCommand(ctx, work, nil, le, "doc", "check", "links")`,
			`	dir := handleRequest(root, "qemu")`,
		}, "\n") + "\n",
	})

	report, err := sweepRetired(root)
	if err != nil {
		t.Fatal(err)
	}

	const file = "internal/x/fixture.go"
	want := []struct {
		form  string
		words []string
		line  int
	}{
		{"variable program named le", []string{"docvalid"}, 2},
		{"helper named for le, env first", []string{"port-defaults", "selftest"}, 3},
		{"helper named for le, named env", []string{"staticcheck-feature-matrix", "rows"}, 4},
		{"helper whose name starts with le, two words", []string{"verify", "lock"}, 5},
	}
	if len(report.Unheld) != len(want) {
		t.Fatalf("unheld=%+v, want exactly the %d le calls of lines 2 to 5", report.Unheld, len(want))
	}
	for index, tc := range want {
		finding := report.Unheld[index]
		cited := "le " + strings.Join(tc.words, " ")
		if finding.File != file || finding.Line != tc.line || finding.Cited != cited {
			t.Errorf("%s: finding %+v, want %s:%d citing %q", tc.form, finding, file, tc.line, cited)
			continue
		}
		if wantReason := judgedReason(t, tc.words...); finding.Reason != wantReason {
			t.Errorf("%s: reason=%q, want the resolver's own %q", tc.form, finding.Reason, wantReason)
		}
	}
	for _, finding := range report.Unheld {
		for _, line := range []int{6, 7, 8, 9} {
			if finding.Line == line {
				t.Errorf("%s:%d is not an le call le does not hold, but the sweep listed it as %q",
					file, line, finding.Cited+"@"+strconv.Itoa(line))
			}
		}
	}
}

// TestBareNumericLeSpanIsNotACitation proves a bare quoted or backtick `le <N>`
// span (BGP prefix-list / FlowSpec prefix-length comparison such as `le 128`)
// cites no le command, while explicit `ze le 128`, `./le 128`, Go argv
// `"le", "128"`, and multi-word `le 128 foo` remain judged as unheld.
//
// VALIDATES: bare `le <digits>` in backticks or quotes is not read as an le
// command citation, while explicit program forms and multi-word spans still are.
// PREVENTS: BGP prefix-list comments (`le 128`) failing retired-commands, or a
// numeric exemption hiding genuine unheld le invocations.
func TestBareNumericLeSpanIsNotACitation(t *testing.T) {
	for _, sample := range []string{
		"# (`le 128`). Its `default deny` refuses every other prefix (ze.conf).",
		"The entry matches with `le 32`.",
		`note := "prefix-list operator 'le 64' limits prefix length"`,
	} {
		if got := unheldCitations("test/interop/scenarios/x/inject.msg", 1, sample); len(got) != 0 {
			t.Errorf("prefix-length comparison %q was judged as unheld: %+v", sample, got)
		}
	}
	for _, sample := range []struct {
		file string
		line string
	}{
		{"docs/x.md", "Run `ze le 128` here."},
		{"docs/x.md", "./le 128"},
		{"docs/x.md", "Run `le 128 foo` here."},
		{"internal/x/x.go", `cmd := exec.Command("le", "128")`},
	} {
		if got := unheldCitations(sample.file, 1, sample.line); len(got) != 1 {
			t.Errorf("%s %q yielded %+v, want one unheld finding", sample.file, sample.line, got)
		}
	}
}
