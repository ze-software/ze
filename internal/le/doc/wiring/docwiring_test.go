// VALIDATES: spec-le-is-a-ze-binary AC-11 -- the changed-file router selects
// the same gates the script selects, and every failure it reports names the
// files it is about.
// PREVENTS: a router that reads fewer files than it claims, which passes a
// change nobody checked.

package docwiring

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	leaction "github.com/ze-software/ze/internal/le/le/action"
	repochanged "github.com/ze-software/ze/internal/le/repo/changed"
)

func TestExportedSymbolsReadsEachDeclarationForm(t *testing.T) {
	const content = `package example

func Exported() {}
func unexported() {}
type Kind struct{}
const One = 1
var Two = 2

const (
	Three = 3
	four  = 4
)
`
	symbols := exportedSymbols("internal/example/example.go", content)

	want := map[string]string{
		"Exported": "func",
		"Kind":     "type",
		"One":      "const",
		"Two":      "var",
		"Three":    "const",
	}
	got := make(map[string]string, len(symbols))
	for _, sym := range symbols {
		got[sym.Name] = sym.Kind
	}
	if len(got) != len(want) {
		t.Fatalf("read %d exported symbols, want %d: %+v", len(got), len(want), symbols)
	}
	for name, kind := range want {
		if got[name] != kind {
			t.Errorf("%s is a %q, want %q", name, got[name], kind)
		}
	}
}

// tree writes a fixture checkout and answers its root.
func tree(t *testing.T, files map[string]string) string {
	t.Helper()

	root := t.TempDir()
	for rel, body := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatalf("fixture directory: %v", err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatalf("fixture file: %v", err)
		}
	}
	return root
}

// pushedTree writes a fixture checkout, commits it, and points origin/main,
// and origin/HEAD through it as a clone has, at that commit, so the unpushed range Run judges starts from the fixture.
func pushedTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := tree(t, files)
	for _, args := range [][]string{
		{"init", "-q"},
		{"add", "-A"},
		{"-c", "user.email=t@ze", "-c", "user.name=t", "commit", "-qm", "fixture"},
		{"update-ref", "refs/remotes/origin/main", "HEAD"},
		{"symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main"},
	} {
		gitIn(t, root, args...)
	}
	return root
}

// gitIn runs one git command in the fixture and fails the test on an error.
func gitIn(t *testing.T, root string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...) //nolint:gosec,noctx // this test's own fixture
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, out)
	}
}

// driftChecker answers a checker over root that judges changed, holding the
// lines Run would hold: those changed since the fixture's origin/main.
func driftChecker(t *testing.T, root string, changed ...string) *checker {
	t.Helper()
	lines, base, err := repochanged.LinesSinceUpstream(root)
	if err != nil {
		t.Fatalf("LinesSinceUpstream: %v", err)
	}
	return &checker{root: root, base: base, lines: lines, report: Report{Changed: changed}}
}

func TestExportedSymbolsIgnoresACommentAndAnUnexportedBlockMember(t *testing.T) {
	const content = `package example

// Exported is not a declaration here.
const (
	Kept   = 1
	hidden = 2
)
`
	symbols := exportedSymbols("internal/example/example.go", content)
	if len(symbols) != 1 || symbols[0].Name != "Kept" {
		t.Errorf("read %+v, want only Kept", symbols)
	}
}

func TestParseSleepBaselineSumsTheDeltaLedger(t *testing.T) {
	for _, tc := range []struct {
		text   string
		want   int
		active bool
	}{
		{"125\n", 125, true},
		{"# a comment\n130\n-3\n-2\n", 125, true},
		{"130\n+5\n", 135, true},
		{"# nothing but prose\n", 0, false},
		{"", 0, false},
	} {
		got, active := parseSleepBaseline(tc.text)
		if got != tc.want || active != tc.active {
			t.Errorf("parseSleepBaseline(%q) = (%d, %v), want (%d, %v)", tc.text, got, active, tc.want, tc.active)
		}
	}
}

func TestTheRatchetRefusesATreeItCannotRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a mode-000 file, so the case cannot be built")
	}
	root := pushedTree(t, map[string]string{
		"test/.ci-sleep-baseline": "2\n",
		"test/ui/a.ci":            "time.sleep(1)  # why\n",
		"test/ui/b.ci":            "time.sleep(1)  # why\n",
	})
	if err := os.Chmod(filepath.Join(root, "test", "ui", "b.ci"), 0o000); err != nil {
		t.Fatalf("chmod: %v", err)
	}

	if report, code := Run(root, Options{Changed: []string{"test/ui/a.ci"}}); code == 0 {
		t.Fatalf("the gate passed over a tree it could not read: %+v", report)
	}

	// This assertion tests the RATCHET, not the complete run. The run above
	// stops earlier, because git cannot diff the unreadable file either, and
	// two other checks read the same .ci files. An exit-code-only test CAN pass
	// for their failures while the ratchet counts only readable files.
	g := &checker{root: root, report: Report{Changed: []string{"test/ui/a.ci"}}}
	g.runCheck(checkSleepRatchetName, actionRerun, g.checkSleepRatchet)
	report := g.report
	var ratchet *CheckResult
	for i, check := range report.Checks {
		if check.Name == checkSleepRatchetName {
			ratchet = &report.Checks[i]
		}
	}
	if ratchet == nil {
		t.Fatal("the ratchet did not run at all")
	}
	if !ratchet.Failed {
		t.Errorf("the ratchet answered %+v over a tree it could not read", *ratchet)
	}
	// An unreadable file contributes no sleep, and fewer sleeps is what PASSING
	// looks like. Naming the file is what makes the refusal actionable.
	if !strings.Contains(ratchet.Message, "b.ci") {
		t.Errorf("the refusal does not name the file: %q", ratchet.Message)
	}
	if len(report.Groups) == 0 {
		t.Error("the failure declared no group, so nobody is charged for it")
	}
}

func TestTheRatchetCountsExactlyAtItsCeiling(t *testing.T) {
	// The ceiling is a bound, so the case AT it passes and the case one above
	// it fails. The draft incubator is excluded from both counts.
	root := pushedTree(t, map[string]string{
		"test/.ci-sleep-baseline": "2\n",
		"test/ui/a.ci":            "time.sleep(1)  # why\ntime.sleep(2)  # why\n",
		"test/draft/hidden.ci":    "time.sleep(1)\ntime.sleep(1)\ntime.sleep(1)\n",
	})

	if _, code := Run(root, Options{Changed: []string{"test/ui/a.ci"}}); code != 0 {
		t.Error("a tree at the ceiling failed the ratchet, so the draft incubator was counted")
	}

	if err := os.WriteFile(filepath.Join(root, "test", "ui", "b.ci"),
		[]byte("time.sleep(3)  # why\n"), 0o600); err != nil {
		t.Fatalf("writing one sleep past the ceiling: %v", err)
	}
	report, code := Run(root, Options{Changed: []string{"test/ui/a.ci"}})
	if code == 0 {
		t.Errorf("a tree one sleep past the ceiling passed:\n%s", report.Text())
	}
}

func TestASleepIsJustifiedByACommentAboveOrBesideIt(t *testing.T) {
	lines := []string{
		"# the reason",
		"time.sleep(1)",
		"",
		"time.sleep(2)  # a trailing reason",
		"",
		"time.sleep(3)",
	}
	for _, tc := range []struct {
		idx  int
		want bool
	}{{1, true}, {3, true}, {5, false}} {
		if got := sleepIsJustified(lines, tc.idx); got != tc.want {
			t.Errorf("sleepIsJustified(line %d) = %v, want %v", tc.idx+1, got, tc.want)
		}
	}
}

func TestAFailingCheckNamesTheFilesItIsAbout(t *testing.T) {
	shard := "plan/known-failures/one.md"
	root := pushedTree(t, map[string]string{
		"test/.ci-sleep-baseline": "9\n",
		"test/ui/blind.ci":        "time.sleep(1)\n",
		shard:                     "It fails under load.\n",
	})

	report, code := Run(root, Options{Changed: []string{"test/ui/blind.ci", shard}})
	if code == 0 {
		t.Fatalf("both violations passed:\n%s", report.Text())
	}
	related := make(map[string]bool)
	for _, group := range report.Groups {
		if group.Kind != pathBearingKind {
			t.Errorf("a group that names files carries the kind %q", group.Kind)
		}
		for _, path := range group.Related {
			related[path] = true
		}
	}
	for _, want := range []string{"test/ui/blind.ci", shard} {
		if !related[want] {
			t.Errorf("no group names %s, so its red is charged to whoever is committing", want)
		}
	}
}

func TestAGroupSplitsWhenItNamesMorePathsThanOneLineCarries(t *testing.T) {
	// The verify log is read with a token limit, so a group carries at most
	// RelatedPerGroup paths and the rest go to sibling groups. Nothing is
	// dropped: a truncated list would hide the file that makes the red this
	// session's.
	var many []string
	for i := range RelatedPerGroup + 1 {
		many = append(many, "a"+strconv.Itoa(i))
	}
	g := &checker{}
	g.declareFailureGroup("check", many, "summary", "rerun")

	if len(g.report.Groups) != 2 {
		t.Fatalf("%d paths became %d group(s), want two", len(many), len(g.report.Groups))
	}
	if got := len(g.report.Groups[0].Related) + len(g.report.Groups[1].Related); got != len(many) {
		t.Errorf("the groups carry %d paths of %d", got, len(many))
	}
	if g.report.Groups[1].GroupID != "files:check#2" {
		t.Errorf("the sibling group is %q", g.report.Groups[1].GroupID)
	}

	// One path fewer stays in a single group, which is what makes the split a
	// bound rather than a habit.
	g = &checker{}
	g.declareFailureGroup("check", many[:RelatedPerGroup], "summary", "rerun")
	if len(g.report.Groups) != 1 {
		t.Errorf("%d paths became %d groups, want one", RelatedPerGroup, len(g.report.Groups))
	}
}

func TestACheckThatDeclaresNothingIsStillCharged(t *testing.T) {
	// A failure that declared no group would publish a count that agrees with
	// itself, and the reader would then drop the red.
	g := &checker{}
	code := g.runCheck("silent", "rerun", func() CheckResult {
		return CheckResult{Failed: true, Message: "it failed"}
	})

	if code == 0 {
		t.Error("a failing check answered 0")
	}
	if len(g.report.Groups) != 1 {
		t.Fatalf("a silent failure declared %d group(s), want one", len(g.report.Groups))
	}
	if g.report.Groups[0].Kind != unattributableKind {
		t.Errorf("the group's kind is %q, want the one the commit gate charges", g.report.Groups[0].Kind)
	}
}

func TestAnUnknownTargetIsRefusedRatherThanRun(t *testing.T) {
	g := &checker{root: t.TempDir()}
	result := g.runAction("not-an-action")

	if !result.Failed || result.Code != 2 ||
		!strings.Contains(result.Message, "no native callback") {
		t.Errorf("an undeclared target answered %+v", result)
	}
}

func TestANativeCallbackCannotPassWithoutAResult(t *testing.T) {
	g := &checker{root: t.TempDir()}
	result := g.runGoAction("silent", call{
		answer: func(string) (any, int) { return nil, 0 },
	})
	if !result.Failed || result.Code != 2 ||
		!strings.Contains(result.Message, "returned no result") {
		t.Errorf("a callback with no result answered %+v", result)
	}
}

func TestTheDesignRefCheckerIsDeclaredAsAFork(t *testing.T) {
	root := nativeGitTree(t, map[string]string{
		"go.mod":               "module fixture\n",
		"internal/x/source.go": "// Design: docs/missing.md\npackage x\n",
	})
	g := &checker{root: root}
	g.run()
	var design CheckResult
	for _, result := range g.report.Checks {
		if result.Name == checkDesignRefsName {
			design = result
			break
		}
	}
	if design.Name == "" {
		t.Fatal("the complete run omitted the design-reference checker")
	}
	if !design.Failed {
		t.Fatalf("the complete run passed a broken Design reference: %+v", design)
	}
	if !strings.Contains(design.Output, "internal/x/source.go:1: broken Design reference: docs/missing.md") {
		t.Errorf("design checker output = %q", design.Output)
	}
}

func TestAGoTargetRunsInThisProcessAndAMakeTargetDoesNot(t *testing.T) {
	root := t.TempDir()
	called := false
	g := &checker{root: root}
	native := g.runGoAction("native", call{answer: func(gotRoot string) (any, int) {
		called = gotRoot == root
		return docVerifyPage{text: "native output\n"}, 0
	}})
	if !called {
		t.Error("the Go target did not receive the router's repository root")
	}
	if native.Failed || native.Code != 0 {
		t.Errorf("the Go target answered %+v", native)
	}
	if native.Output != "native output\n" {
		t.Errorf("the Go target output = %q", native.Output)
	}
	if native.Message != "native PASSED" {
		t.Errorf("the Go target message = %q", native.Message)
	}

	missing := g.runAction("missing/action")
	if !missing.Failed || missing.Code != 2 {
		t.Errorf("an undeclared action answered %+v", missing)
	}
	if !strings.Contains(missing.Message, "no native callback for action missing/action") {
		t.Errorf("undeclared action message = %q", missing.Message)
	}
}

func TestTheAdvisoryFiresOnlyWhenNoTestChanged(t *testing.T) {
	changed := []string{"internal/component/cli/thing.go"}
	if functionalTestAdvisory(changed) == "" {
		t.Error("a user-facing change with no test change drew no advisory")
	}
	if got := functionalTestAdvisory(append(changed, "test/ui/thing.ci")); got != "" {
		t.Errorf("a change carrying a test drew an advisory: %q", got)
	}
	if got := functionalTestAdvisory([]string{"internal/component/bgp/reactor/peer.go"}); got != "" {
		t.Errorf("an area outside the table drew an advisory: %q", got)
	}
}

func TestReportIsStructuredDataWithKebabCaseKeys(t *testing.T) {
	raw, err := json.Marshal(Report{
		Changed: []string{"a.go"},
		Actions: []string{"wiring"},
		Checks:  []CheckResult{{Name: "ci-sleep-ratchet", Message: "ok"}},
		Groups:  []Group{{GroupID: "files:wiring", Kind: "files", Related: []string{"a.go"}}},
	})
	if err != nil {
		t.Fatalf("the payload does not encode: %v", err)
	}
	for _, want := range []string{`"changed"`, `"actions"`, `"checks"`, `"failure-groups"`, `"declared-groups"`, `"group-id"`, `"dry-run"`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("the payload has no %s key: %s", want, raw)
		}
	}
	if strings.Contains(string(raw), "_") {
		t.Errorf("a JSON key is snake_case: %s", raw)
	}
}

// VALIDATES: AC-7 -- the published grammar carries every value behind
// `changed-file`, and a file NAMED like a keyword is that keyword's value
// rather than a flag.
// PREVENTS: changed-file losing Repeat, which refuses the second keyword and
// leaves a commit's later files unexamined; and dry-run gaining a value, which
// would read the next path as its argument.
//
// It drives the command line rather than a hand-built Arguments, because the
// property is the GRAMMAR's and a hand-built map asserts nothing about what
// leaction made of the words an operator typed. `dry-run` selects the gates and
// runs none of them, so the line reaches the action and starts no check.
func TestTheGrammarTakesEveryValueBehindAKeyword(t *testing.T) {
	payload, code := Answer([]string{
		checkVerb,
		changedFileKeyword, dryRunKeyword,
		changedFileKeyword, "b.go",
		dryRunKeyword,
	})
	if code != 0 {
		t.Fatalf("the line answered %d, want 0: the grammar refused a line it declares", code)
	}
	report, ok := payload.(Report)
	if !ok {
		t.Fatalf("the line answered %T, want the router's report", payload)
	}
	if !report.DryRun {
		t.Error("the dry-run switch was not read, so the line would have run the gates")
	}
	if len(report.Changed) != 2 || report.Changed[0] != dryRunKeyword || report.Changed[1] != "b.go" {
		t.Errorf("the changed files are %v, want the two the line named in order", report.Changed)
	}
}

// VALIDATES: AC-5 -- the router dispatches through the table it publishes, so
// every refusal is the published grammar's own.
// PREVENTS: the parser this package used to carry, which took `-xh` as a
// changed file and answered "No wiring/doc/inventory checks needed" at exit 0.
func TestTheRouterRefusesEveryLineItsPublishedGrammarCannotRead(t *testing.T) {
	for _, refused := range [][]string{
		{changedFileKeyword},
		{"make", "false"},
		{"a.go"},
		{changedFileKeyword, "-xh", dryRunKeyword},
		{checkVerb, changedFileKeyword, "-xh"},
	} {
		if payload, code := Answer(refused); code != 2 {
			t.Errorf("%v answered %d with payload %v, want 2", refused, code, payload)
		}
	}
}

// VALIDATES: changes to the native orphan owner select the templ output gate.
// PREVENTS: routing changes to a deleted script while native checker edits skip
// their own gate.
func TestTheNativeTemplCheckerSelectsTheOutputGate(t *testing.T) {
	if !isTemplSource(templCheckerSource) {
		t.Errorf("%s does not select ze-templ-output-check", templCheckerSource)
	}
	if isTemplSource("internal/le/doc/wiring/native_test.go") {
		t.Error("an unrelated test file selects the templ output gate")
	}
}

func TestAChangedFileTheRouterCannotReadIsRefused(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a mode-000 file, so the case cannot be built")
	}
	// A changed file the router cannot read selects NO gate, so the change is
	// judged by nobody and the run still reads green. It is the one failure a
	// changed-file router can have, and it is why an unreadable file is told
	// apart from an absent one.
	root := pushedTree(t, map[string]string{
		"internal/component/config/yang/thing.yang": "// ze:command\n",
	})
	unreadable := filepath.Join(root, "internal", "component", "config", "yang", "thing.yang")
	if err := os.Chmod(unreadable, 0o000); err != nil {
		t.Fatalf("chmod: %v", err)
	}

	if _, err := selectedActions(root, "HEAD", []string{"internal/component/config/yang/thing.yang"}); err == nil {
		t.Error("the router selected gates for a tree it could not read")
	}

	// An ABSENT file is the other half of this question. It is not an error
	// because a caller uses this state for a path that the change deleted.
	if _, err := selectedActions(root, "HEAD", []string{"internal/component/config/yang/gone.yang"}); err != nil {
		t.Errorf("a deleted file was refused: %v", err)
	}
}

// VALIDATES: a git failure reading a file's base copy is an error, through
// the router and through the wiring check, while a path the base does not
// hold reads as empty.
// PREVENTS: a failed read of a deleted file's base copy reading as an empty
// file, which selects no gate for it and passes a change nobody judged.
func TestAFailedBaseReadIsRefused(t *testing.T) {
	root := pushedTree(t, map[string]string{
		"internal/component/config/yang/thing.yang": "// ze:command\n",
		"internal/x/x.go": "package x\n\nfunc Exported() {}\n",
	})
	if err := os.Remove(filepath.Join(root, "internal", "component", "config", "yang", "thing.yang")); err != nil {
		t.Fatal(err)
	}
	const missing = "0123456789abcdef0123456789abcdef01234567"

	selected, err := selectedActions(root, "HEAD", []string{"internal/component/config/yang/thing.yang"})
	if err != nil {
		t.Fatalf("the base copy of a deleted file could not be read: %v", err)
	}
	if !slices.Contains(selected, actionDocvalidCommandContract) {
		t.Errorf("the deleted file's base marker selected %v, want the command contract", selected)
	}
	if _, err := selectedActions(root, "HEAD", []string{"internal/component/config/yang/new.yang"}); err != nil {
		t.Errorf("a path the base does not hold was refused: %v", err)
	}
	if _, err := selectedActions(root, missing, []string{"internal/component/config/yang/thing.yang"}); err == nil {
		t.Error("the router read a base it could not resolve as an empty file")
	}

	g := &checker{root: root, base: repochanged.LineBase{Commit: missing}, report: Report{Changed: []string{"internal/x/x.go"}}}
	// Code 2 is the read failure alone. Failed without it is an unwired-symbol
	// finding, which a swallowed read also produces: Exported then reads as
	// added.
	if result := g.checkWiring(); result.Code != 2 {
		t.Errorf("the wiring check did not refuse a base it could not read: %+v", result)
	}
}

func TestTheRatchetRefusesABaselineItCannotRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a mode-000 file, so the case cannot be built")
	}
	// A baseline that is present and unreadable turns the ratchet OFF, and any
	// number of new sleeps then passes. An ABSENT baseline is the other fact:
	// the ratchet is not active for that tree at all.
	root := pushedTree(t, map[string]string{
		"test/.ci-sleep-baseline": "0\n",
		"test/ui/a.ci":            "time.sleep(1)  # why\n",
	})
	baseline := filepath.Join(root, "test", ".ci-sleep-baseline")
	if err := os.Chmod(baseline, 0o000); err != nil {
		t.Fatalf("chmod: %v", err)
	}

	// The ratchet is asked directly: a full run stops earlier, because git
	// cannot diff the unreadable baseline either.
	g := &checker{root: root, report: Report{Changed: []string{"test/ui/a.ci"}}}
	if result := g.checkSleepRatchet(); !result.Failed {
		t.Errorf("the ratchet turned itself off over a baseline it could not read: %+v", result)
	}

	if err := os.Remove(baseline); err != nil {
		t.Fatalf("removing the baseline: %v", err)
	}
	if _, code := Run(root, Options{Changed: []string{"test/ui/a.ci"}}); code != 0 {
		t.Error("a tree that commits no baseline was refused")
	}
}

// docDriftTree writes a committed fixture whose page claims two symbols of one
// file, then answers the root. A test edits one declaration and asks what the
// check makes of it.
func docDriftTree(t *testing.T) string {
	t.Helper()
	return pushedTree(t, map[string]string{
		"internal/x/x.go": "package x\n\nfunc Documented() int { return 1 }\n\nfunc Other() int { return 2 }\n",
		"docs/one.md":     "# One\n\nDocumented answers one.\n<!-- source: internal/x/x.go -- Documented -->\n",
		"docs/two.md":     "# Two\n\nOther answers two.\n<!-- source: internal/x/x.go -- Other -->\n",
	})
}

// editDocumented rewrites the body of Documented and leaves Other untouched.
func editDocumented(t *testing.T, root string) {
	t.Helper()
	body := "package x\n\nfunc Documented() int { return 42 }\n\nfunc Other() int { return 2 }\n"
	if err := os.WriteFile(filepath.Join(root, "internal", "x", "x.go"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestDocDriftRefusesAClaimWhoseSymbolChanged proves the check fires and
// BLOCKS, and the two siblings below prove it goes quiet on the same tree when
// the page follows and when the diff misses the claimed symbol. A check that
// never fires and a check that always fires read the same from a green bar, so
// every polarity is asserted (ai/rules/testing.md).
func TestDocDriftRefusesAClaimWhoseSymbolChanged(t *testing.T) {
	root := docDriftTree(t)
	editDocumented(t, root)

	g := driftChecker(t, root, "internal/x/x.go")
	result := g.checkDocDrift()
	if !result.Failed {
		t.Fatalf("a changed symbol whose page stood still passed: %+v", result)
	}
	if len(result.Violations) != 1 || !strings.Contains(result.Violations[0], "docs/one.md:4") {
		t.Fatalf("the finding does not name the claim: %+v", result.Violations)
	}
	if !strings.Contains(result.Violations[0], "Documented") {
		t.Errorf("the finding does not name the symbol: %q", result.Violations[0])
	}
	related := map[string]bool{}
	for _, group := range g.report.Groups {
		for _, path := range group.Related {
			related[path] = true
		}
	}
	for _, want := range []string{"internal/x/x.go", "docs/one.md"} {
		if !related[want] {
			t.Errorf("no group names %s, so the red is charged to whoever is committing", want)
		}
	}
}

func TestDocDriftAcceptsAPageChangedWithItsSymbol(t *testing.T) {
	root := docDriftTree(t)
	editDocumented(t, root)

	g := driftChecker(t, root, "internal/x/x.go", "docs/one.md")
	if result := g.checkDocDrift(); result.Failed {
		t.Errorf("a page changed with its symbol was refused: %+v", result.Violations)
	}
}

// TestDocDriftIgnoresAClaimTheDiffNeverReached is the precision this check
// blocks on. Editing Documented says nothing about the page that claims Other,
// and a file-level reading would refuse the commit for it.
func TestDocDriftIgnoresAClaimTheDiffNeverReached(t *testing.T) {
	root := docDriftTree(t)
	editDocumented(t, root)

	g := driftChecker(t, root, "internal/x/x.go", "docs/one.md")
	result := g.checkDocDrift()
	if strings.Contains(strings.Join(result.Violations, "\n"), "docs/two.md") {
		t.Errorf("the page claiming an untouched symbol was reported: %+v", result.Violations)
	}
}

// TestDocDriftIgnoresATestFile keeps the check on the product. A test file
// states no behavior a page describes.
func TestDocDriftIgnoresATestFile(t *testing.T) {
	root := tree(t, map[string]string{
		"internal/x/x_test.go": "package x\n",
		"docs/one.md":          "<!-- source: internal/x/x_test.go -- X -->\n",
	})

	g := &checker{root: root, report: Report{Changed: []string{"internal/x/x_test.go"}}}
	if result := g.checkDocDrift(); !result.Skipped {
		t.Errorf("a changed test file was judged: %+v", result)
	}
}

// TestDocDriftCountsAClaimItCannotResolve keeps an unanswerable claim visible.
// A page whose anchor names no symbol cannot be judged against a diff, and
// silence would read exactly like a clean check.
func TestDocDriftCountsAClaimItCannotResolve(t *testing.T) {
	root := docDriftTree(t)
	page := filepath.Join(root, "docs", "one.md")
	if err := os.WriteFile(page, []byte("# One\n\n<!-- source: internal/x/x.go -- the answering path -->\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	editDocumented(t, root)

	g := driftChecker(t, root, "internal/x/x.go")
	result := g.checkDocDrift()
	if result.Failed {
		t.Fatalf("an unresolvable claim refused the commit: %+v", result.Violations)
	}
	if !strings.Contains(result.Output, "name no symbol") {
		t.Errorf("the unresolvable claim was not counted: %q", result.Output)
	}
}

// TestEveryDelegatedTargetIsAnsweredHereOrDeclaredAFork keeps the selected
// target table total. The cutover answers every former fork as a native call.
func TestEveryDelegatedTargetIsAnsweredHereOrDeclaredAFork(t *testing.T) {
	for _, target := range actionOrderList() {
		if target == wiringTarget {
			continue
		}
		one, found := goActions[target]
		if !found {
			t.Errorf("%s has no native callback", target)
			continue
		}
		if one.answer == nil {
			t.Errorf("%s has a nil native callback", target)
		}
	}
	if got, want := len(goActions), len(actionOrderList())-1; got != want {
		t.Fatalf("native target table has %d rows, want %d", got, want)
	}
}

// TestCheckDeclaresTheKeywordsItEnforces holds the grammar `check` publishes.
// TestTheGrammarTakesEveryValueBehindAKeyword above holds the other half, which
// is what a line the published grammar accepts reaches the action as.
//
// VALIDATES: changed-file repeats and takes a value, so a caller names every
// file of a commit one keyword each, and a path spelled like a keyword is that
// keyword's value rather than a flag.
// PREVENTS: changed-file losing Repeat, which would refuse the second keyword
// and leave a commit's later files unexamined; and dry-run gaining a value,
// which would read the next path as its argument.
func TestCheckDeclaresTheKeywordsItEnforces(t *testing.T) {
	var declared []leaction.Parameter
	for _, row := range Actions().Actions {
		if row.Verb == checkVerb {
			declared = row.Parameters
		}
	}
	if len(declared) != 2 {
		t.Fatalf("check publishes %d parameter(s), want the two it takes: %v", len(declared), declared)
	}

	changed := declared[0]
	if changed.Keyword != changedFileKeyword || changed.Value == "" {
		t.Errorf("check publishes %+v first, want %q naming its value", changed, changedFileKeyword)
	}
	if !changed.Repeat {
		t.Error("check publishes changed-file as given once; a commit names every one of its files")
	}
	if changed.Requirement != leaction.Optional {
		t.Errorf("check publishes changed-file as %v; naming no file reads the changed set from git", changed.Requirement)
	}

	if dryRun := declared[1]; dryRun.Keyword != dryRunKeyword || dryRun.Value != "" {
		t.Errorf("check publishes %+v second, want %q as a switch that takes no value", dryRun, dryRunKeyword)
	}
}

// driftFindings answers the doc-drift violations one Run reported.
func driftFindings(t *testing.T, report Report) string {
	t.Helper()
	for _, check := range report.Checks {
		if check.Name == checkDocDriftName {
			return strings.Join(check.Violations, "\n")
		}
	}
	t.Fatalf("the run held no doc-drift result: %+v", report.Checks)
	return ""
}

// VALIDATES: a file named as changed that holds no hunk in the unpushed range
// answers every line through the gate entry point.
// PREVENTS: a named file whose change was already pushed answering "nothing
// touched", which passes every claim about it.
func TestANamedFileWithNoHunkIsWhollyChanged(t *testing.T) {
	root := docDriftTree(t)

	report, _ := Run(root, Options{Changed: []string{"internal/x/x.go"}})
	found := driftFindings(t, report)
	for _, want := range []string{"docs/one.md", "docs/two.md"} {
		if !strings.Contains(found, want) {
			t.Errorf("the claim on %s was not judged: %q", want, found)
		}
	}
}

// VALIDATES: the bare gate judges the unpushed range: the file set and the
// line set both run from the merge base with origin/main to the working tree.
// A committed-unpushed hunk and an uncommitted hunk in one file are both
// judged, a file deleted in an unpushed commit is in the file set, and a
// pushed, clean file is not.
// PREVENTS: the file set and the line set reading HEAD, which judged a
// committed change on nothing and an edited file on its last edit alone.
func TestTheGateJudgesTheUnpushedRange(t *testing.T) {
	body := "package x\n\nfunc Committed() int { return 1 }\n\nfunc Edited() int { return 2 }\n\nfunc Pushed() int { return 3 }\n"
	root := pushedTree(t, map[string]string{
		"internal/x/x.go":   body,
		"internal/y/y.go":   "package y\n\nfunc Clean() int { return 4 }\n",
		"internal/z/z.go":   "package z\n",
		"docs/committed.md": "<!-- source: internal/x/x.go -- Committed -->\n",
		"docs/edited.md":    "<!-- source: internal/x/x.go -- Edited -->\n",
		"docs/pushed.md":    "<!-- source: internal/x/x.go -- Pushed -->\n",
		"docs/clean.md":     "<!-- source: internal/y/y.go -- Clean -->\n",
	})
	write := func(text string) {
		if err := os.WriteFile(filepath.Join(root, "internal", "x", "x.go"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(strings.Replace(body, "return 1", "return 10", 1))
	if err := os.Remove(filepath.Join(root, "internal", "z", "z.go")); err != nil {
		t.Fatal(err)
	}
	gitIn(t, root, "add", "-A")
	gitIn(t, root, "-c", "user.email=t@ze", "-c", "user.name=t", "commit", "-qm", "unpushed")
	// The detached worktree `le verify worktree` makes tracks no upstream and
	// holds no uncommitted edit, so it judges the unpushed commit alone.
	detached := filepath.Join(t.TempDir(), "verify")
	gitIn(t, root, "worktree", "add", "-q", "--detach", detached, "HEAD")
	write(strings.Replace(strings.Replace(body, "return 1", "return 10", 1), "return 2", "return 20", 1))

	report, _ := Run(detached, Options{})
	if !slices.Contains(report.Changed, "internal/z/z.go") {
		t.Errorf("the detached worktree's file set %v misses the deleted file", report.Changed)
	}
	if found := driftFindings(t, report); !strings.Contains(found, "docs/committed.md") {
		t.Errorf("the detached worktree did not judge the unpushed commit: %q", found)
	}

	report, code := Run(root, Options{})
	if code == 0 {
		t.Fatalf("two changed symbols whose pages stood still passed: %+v", report)
	}
	changed := strings.Join(report.Changed, " ")
	for _, want := range []string{"internal/x/x.go", "internal/z/z.go"} {
		if !strings.Contains(changed, want) {
			t.Errorf("the file set %v misses %s", report.Changed, want)
		}
	}
	if strings.Contains(changed, "internal/y/y.go") {
		t.Errorf("the pushed, clean file was selected: %v", report.Changed)
	}

	found := driftFindings(t, report)
	for _, want := range []string{"docs/committed.md", "docs/edited.md"} {
		if !strings.Contains(found, want) {
			t.Errorf("the claim on %s was not judged: %q", want, found)
		}
	}
	for _, unwanted := range []string{"docs/pushed.md", "docs/clean.md"} {
		if strings.Contains(found, unwanted) {
			t.Errorf("the claim on %s was reported, but its symbol is pushed and clean: %q", unwanted, found)
		}
	}
}

// VALIDATES: a checkout with no pushed commit behind HEAD fails the gate with
// exit 2, on the bare route and on a named file.
// PREVENTS: a gate that cannot find the change answering that nothing changed.
func TestTheGateFailsClosedWithNoBase(t *testing.T) {
	root := tree(t, map[string]string{"internal/x/x.go": "package x\n"})
	gitIn(t, root, "init", "-q")
	gitIn(t, root, "add", "-A")
	gitIn(t, root, "-c", "user.email=t@ze", "-c", "user.name=t", "commit", "-qm", "fixture")

	for name, opts := range map[string]Options{
		"bare":       {},
		"named file": {Changed: []string{"internal/x/x.go"}},
	} {
		report, code := Run(root, opts)
		if code != 2 {
			t.Errorf("%s: exit %d, want 2: %+v", name, code, report)
		}
		if !report.Failed || !strings.Contains(report.Error, "no pushed commit") {
			t.Errorf("%s: the report does not name the missing base: %+v", name, report)
		}
		if len(report.Checks) != 0 {
			t.Errorf("%s: checks ran over a change nobody found: %+v", name, report.Checks)
		}
	}
}

// VALIDATES: isDocSource recognizes every anchor directory (docs/, ai/patterns/,
// features/, ai/doors/) and failing actionDocIndexCheck emits the live rerun
// command `./le doc index check` instead of the retired spelling.
// PREVENTS: edits to features/ or ai/doors/ skipping doc checks, or failure
// groups advising a retired doc-index command spelling.
func TestAnchorTreesSelectDocIndexCheckWithLiveRerunCommand(t *testing.T) {
	root := pushedTree(t, map[string]string{
		"features/demo.md":    "# Demo\n<!-- source: internal/x/x.go -- X -->\n",
		"ai/doors/demo.md":    "# Door\n<!-- source: internal/x/x.go -- X -->\n",
		"ai/patterns/demo.md": "# Pattern\n<!-- source: internal/x/x.go -- X -->\n",
	})

	for _, rel := range []string{"features/demo.md", "ai/doors/demo.md", "ai/patterns/demo.md"} {
		actions, err := selectedActions(root, "HEAD", []string{rel})
		if err != nil {
			t.Fatalf("selectedActions(%s): %v", rel, err)
		}
		if !slices.Contains(actions, actionDocCheckVerify) || !slices.Contains(actions, actionDocIndexCheck) {
			t.Errorf("selectedActions(%s) = %v, want %q and %q", rel, actions, actionDocCheckVerify, actionDocIndexCheck)
		}
	}

	g := &checker{root: root}
	res := g.runGoAction(actionDocIndexCheck, call{answer: func(string) (any, int) {
		return docVerifyPage{text: "stale\n"}, 1
	}})
	if !res.Failed || len(g.report.Groups) != 1 {
		t.Fatalf("runGoAction failed unexpectedly: res=%+v groups=%+v", res, g.report.Groups)
	}
	if got := g.report.Groups[0].Rerun; got != "./le doc index check" {
		t.Errorf("rerun command = %q, want %q", got, "./le doc index check")
	}
}

// VALIDATES: unanchored documentation files under docs/, ai/doors/,
// ai/patterns/, ai/digests/, features/, standards/, ai/INDEX.md, and the
// hierarchy/index checkers themselves all select actionDocCheckVerify.
// PREVENTS: an unanchored orphan doc, README edit, ai/INDEX.md edit, or door
// edit bypassing the documentation hierarchy gate in doc check/all.
func TestUnanchoredDocsAndHierarchySourcesSelectDocCheckVerify(t *testing.T) {
	root := pushedTree(t, map[string]string{
		"docs/guide/orphan.md":                "# Orphan without source anchor\n",
		"docs/guide/README.md":                "# Guide\n",
		"ai/INDEX.md":                         "# Index\n",
		"ai/doors/core.md":                    "# Core door\n<!-- door-base: internal/core -->\n",
		"ai/patterns/new.md":                  "# Pattern\n",
		"ai/digests/new.md":                   "# Digest\n",
		"features/new.md":                     "# Feature\n",
		"standards/README.md":                 "# Standards\n",
		"internal/le/doc/wiring/hierarchy.go": "package docwiring\n",
		"internal/le/doc/index/docstocode.go": "package docindex\n",
	})

	for _, rel := range []string{
		"docs/guide/orphan.md",
		"docs/guide/README.md",
		"ai/INDEX.md",
		"ai/doors/core.md",
		"ai/patterns/new.md",
		"ai/digests/new.md",
		"features/new.md",
		"standards/README.md",
		"internal/le/doc/wiring/hierarchy.go",
		"internal/le/doc/index/docstocode.go",
	} {
		actions, err := selectedActions(root, "HEAD", []string{rel})
		if err != nil {
			t.Fatalf("selectedActions(%s): %v", rel, err)
		}
		if !slices.Contains(actions, actionDocCheckVerify) {
			t.Errorf("selectedActions(%s) = %v, want %q", rel, actions, actionDocCheckVerify)
		}
	}
}
