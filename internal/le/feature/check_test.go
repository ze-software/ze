// Related: check.go -- the refusals these cases drive through Check
// Related: runrecord.go -- the recorded green run the S1 cases read
//
// VALIDATES: every refusal of `./le feature check` fires on the one field it
// names. Each case starts from a fixture tree that passes at Supported, so the
// refusal it asserts has an observed red against an observed green.
// PREVENTS: a level published above its evidence, and a check that passes
// because the field it should read was never read.

package feature

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
	"github.com/ze-software/ze/internal/le/rfc"
)

// passingDeclaration is a complete, supported, protocol feature whose every
// pointer resolves in the fixture tree.
const passingDeclaration = "# Widget\n\n## Meta\n\n| Field | Value |\n|-------|-------|\n" +
	"| Name | Widgets |\n| Page | docs/widget.md#use |\n| Kind | daemon |\n| Scope | complete |\n" +
	"| Level | supported |\n| Components | internal/widget |\n" +
	"| Real-path tests | test/plugin/widget.ci, internal/widget/widget_test.go::TestWidget |\n" +
	"| RFCs | " + rfc.FixtureStem + " |\n| Docs | docs/widget.md |\n" +
	"| Doc review | 2026-10-07: the page and the row prose read against Send |\n" +
	"| Defect review | 2026-10-07: no journal row or immediate spec names internal/widget |\n\n" +
	"## Description\n\nWidgets are sent to every peer.\n"

// fixtureTree writes a tree in which passingDeclaration passes, with edit
// applied to the declaration text, and answers its root.
func fixtureTree(t *testing.T, edit func(string) string) string {
	t.Helper()
	return fixtureTreeProving(t, edit, same)
}

// The fixture's second requirement, which a case adds to the summary to give
// the stem a row the proof of the first does not reach.
const (
	fixtureRIDDrop     = "RFC9999-2-2"
	fixtureRowDrop     = "- [ ] [" + fixtureRIDDrop + "] [MUST] A speaker MUST NOT drop the widget (§2)"
	fixtureLinuxLimit  = " {linux-limit: LL-FIXTURE; the kernel offers no primitive to keep it}"
	fixtureProducerRel = "internal/sample/widget.go"
	fixtureTaggedRel   = "test/plugin/widget-rfc.ci"
)

// fixtureTreeProving is fixtureTree with summary applied to the RFC summary,
// which is then walked and proven as the real pipeline reads it: an extraction
// sign-off mapping each section 2 sentence to its row, and a verified
// discrimination record of each polarity for the first row. The summary is
// edited BEFORE the proof is sealed, so a case's row change is never confused
// with a record gone stale.
func fixtureTreeProving(t *testing.T, edit, summary func(string) string) string {
	t.Helper()
	tree := t.TempDir()
	files := rfc.FixtureFiles()
	summaryRel := "standards/rfc/short/" + rfc.FixtureStem + ".md"
	files[summaryRel] = summary(files[summaryRel])
	files["standards/rfc/full/"+rfc.FixtureStem+".txt"] = "Test RFC 9999\n\n2.  Widgets\n\n" +
		"A speaker MUST send the widget.\n\nA speaker MUST NOT drop the widget.\n"
	files["internal/widget/widget.go"] = "package widget\n\nfunc Send() {}\n"
	files["internal/widget/widget_test.go"] = "package widget\n\nimport \"testing\"\n\nfunc TestWidget(t *testing.T) {}\n"
	files[fixtureProducerRel] = "package sample\n\n// SendWidget answers the widget the speaker sends.\n" +
		"func SendWidget(count int) int {\n\treturn count\n}\n"
	files["test/plugin/widget.ci"] = "cmd=foreground:seq=1:exec=ze\n"
	// The tagged unit is its own file, so a case that edits the real-path
	// test's recorded run never stales the RFC proof as a side effect.
	files[fixtureTaggedRel] = "# RFC requirement: " + rfc.FixtureRequirement + " positive -- the widget is sent\n" +
		"# RFC requirement: " + rfc.FixtureRequirement + " negative -- no widget, nothing sent\n" +
		"cmd=foreground:seq=1:exec=ze\nexpect=stdout:contains=OK\n"
	files["docs/widget.md"] = "# Widget\n"
	files["plan/release/fixes/spec-unrelated.md"] = "# Spec\n\n## Files to Modify\n- `internal/other/x.go`\n" // <!-- doc-links: ignore (a synthetic path in a test fixture: the spec names a file the tree does not hold) -->
	files["features/widget.md"] = edit(passingDeclaration)
	for rel, content := range files {
		writeFile(t, tree, rel, content)
	}
	mapped := map[string]string{"2:1": rfc.FixtureRequirement}
	if strings.Contains(files[summaryRel], fixtureRIDDrop) {
		mapped["2:2"] = fixtureRIDDrop
	}
	if err := rfc.FixtureProof(tree, rfc.FixtureStem, mapped, fixtureRecords()...); err != nil {
		t.Fatal(err)
	}
	writeFile(t, tree, fixtureScenarioDir+"/README", "a scenario directory\n")
	// Seeded before the record: the scenario's tree id is read through git.
	commitFixture(t, tree, fixtureCommitDate, "seed fixture")
	recordGreenRuns(t, tree, "widget", []string{fixtureScenario},
		"test/plugin/widget.ci", "internal/widget/widget_test.go::TestWidget")
	commitFixture(t, tree, fixtureCommitDate, "record green runs")
	return tree
}

// fixtureRecords is one unsealed record of each polarity for the fixture's
// first row: the tags of fixtureTaggedRel, broken by zeroing SendWidget's answer.
func fixtureRecords() []rfc.DiscriminationRecord {
	var records []rfc.DiscriminationRecord
	for _, polarity := range []string{rfc.PolarityPositive, rfc.PolarityNegative} {
		records = append(records, rfc.DiscriminationRecord{RID: rfc.FixtureRequirement, Polarity: polarity,
			Unit: fixtureTaggedRel, Route: rfc.RouteRevert, Producer: fixtureProducerRel + "::SendWidget",
			Break: "return count -> return 0", Citation: "expect=stdout:contains=OK"})
	}
	return records
}

// The fixture interop scenario, as a declaration cites it and where it lives.
const (
	fixtureScenario    = "fixture/widget-peer"
	fixtureScenarioDir = "test/interop-fixture/scenarios/widget-peer"
)

// fixtureCommitDate is older than every attestation in passingDeclaration, so a
// review dated 2026-10-07 is current against the seeded tree.
const fixtureCommitDate = "2026-10-01T12:00:00Z"

// commitFixture commits every file of tree at date, initializing the repository
// on first use: the staleness criteria read change dates from git.
func commitFixture(t *testing.T, tree, date, message string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(tree, ".git")); err != nil {
		fixtureGit(t, tree, date, "init", "--quiet", "--initial-branch=main")
		fixtureGit(t, tree, date, "config", "user.email", "test@example.com")
		fixtureGit(t, tree, date, "config", "user.name", "Ze Test")
		fixtureGit(t, tree, date, "config", "commit.gpgsign", "false")
	}
	fixtureGit(t, tree, date, "add", "--all")
	fixtureGit(t, tree, date, "commit", "--quiet", "--message="+message)
}

func fixtureGit(t *testing.T, tree, date string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", tree}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE="+date, "GIT_COMMITTER_DATE="+date)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v: %s", args[0], err, output)
	}
}

// The fixture interop suite: one scenario, widget-peer, resolved through
// interoplab.Discover exactly as a real suite's catalog is.
func init() {
	interoplab.RegisterCatalog(interoplab.Catalog{Suite: "fixture",
		Scenarios: func(root string) ([]interoplab.ScenarioSource, error) {
			return interoplab.Discover(filepath.Join(root, "test", "interop-fixture", "scenarios"), "",
				map[string]interoplab.Checker{"widget-peer": func(context.Context, *interoplab.CheckContext) error { return nil }})
		},
		// The check never runs a scenario; feature run tests pass their own runner.
		RunScenario: func(context.Context, string, string) interoplab.SuiteReport {
			return interoplab.SuiteReport{SetupError: "the fixture suite runs nothing", Code: 1}
		},
		Package:          "internal/le/interoplab/fixture/",
		ScenarioRoot:     "test/interop-fixture/scenarios",
		SelectorVariable: "FIXTURE_INTEROP_SCENARIO",
		Action:           "test integration/interop-fixture",
	})
}

func writeFile(t *testing.T, tree, rel, content string) {
	t.Helper()
	full := filepath.Join(tree, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestCheckRefusesUnreadableReleaseFixInventory(t *testing.T) {
	tree := fixtureTree(t, same)
	directory := filepath.Join(tree, "plan", "release", "fixes")
	if err := os.Rename(directory, directory+".saved"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, tree, "plan/release/fixes", "not a directory\n")

	_, _, err := checkOn(tree, fixtureToday)
	var pathError *os.PathError
	if !errors.As(err, &pathError) || pathError.Path != directory {
		t.Fatalf("unreadable release-fix inventory must stop the maturity check: %v", err)
	}
}

// recordGreenRuns writes a run record holding a green run of each test item at
// the item's present content and of each fixture-suite scenario at its
// directory's present content, which is what `feature run` writes after a pass.
func recordGreenRuns(t *testing.T, tree, id string, scenarios []string, items ...string) {
	t.Helper()
	record := RunRecord{Feature: id}
	for _, item := range items {
		file, _, _ := strings.Cut(item, goTestSeparator)
		blob, err := blobID(tree, file)
		if err != nil {
			t.Fatal(err)
		}
		record.Runs = append(record.Runs, TestRun{Test: item, TestBlob: blob, Commit: "abc", Date: "2026-10-07",
			Result: runResultPass})
	}
	for _, item := range scenarios {
		_, name, _ := strings.Cut(item, "/")
		treeID, err := scenarioTreeID(tree, "test/interop-fixture/scenarios/"+name)
		if err != nil {
			t.Fatal(err)
		}
		record.Interop = append(record.Interop, ScenarioRun{Scenario: item, ScenarioTree: treeID, Commit: "abc",
			Date: "2026-10-07", Result: runResultPass})
	}
	if err := writeRunRecord(tree, &record); err != nil {
		t.Fatal(err)
	}
}

func same(text string) string { return text }

// fixtureToday is the day judgeOne judges on: the day recordGreenRuns dates
// its runs, so every fixture run is current by age unless a case moves the day.
var fixtureToday = time.Date(2026, time.October, 7, 0, 0, 0, 0, time.UTC)

func judgeOne(t *testing.T, tree string) Verdict {
	t.Helper()
	return judgeOn(t, tree, fixtureToday)
}

// judgeOn is judgeOne with the check judging on today.
func judgeOn(t *testing.T, tree string, today time.Time) Verdict {
	t.Helper()
	verdicts, problems, err := checkOn(tree, today)
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) > 0 {
		t.Fatalf("parse problems: %v", problems)
	}
	for i := range verdicts {
		if verdicts[i].Declaration.ID == "widget" {
			return verdicts[i]
		}
	}
	t.Fatal("no verdict for widget")
	return Verdict{}
}

// requireRefused asserts one refusal of the widget verdict contains want.
func requireRefused(t *testing.T, verdict *Verdict, want string) {
	t.Helper()
	for _, refusal := range verdict.Refusals {
		if strings.Contains(refusal, want) {
			return
		}
	}
	t.Fatalf("no refusal containing %q; refusals: %v; unmet: %v", want, verdict.Refusals, verdict.Unmet)
}

// TestCheckAcceptsTheFixture is the green every refusal below is measured from.
func TestCheckAcceptsTheFixture(t *testing.T) {
	verdict := judgeOne(t, fixtureTree(t, same))
	if len(verdict.Refusals) != 0 {
		t.Fatalf("refusals on the passing fixture: %v (unmet %v)", verdict.Refusals, verdict.Unmet)
	}
	if verdict.Ceiling != LevelSupported {
		t.Fatalf("ceiling %v, want supported; unmet %v", verdict.Ceiling, verdict.Unmet)
	}
}

func TestCheckRefusesMissingPath(t *testing.T) {
	for _, path := range []string{"internal/absent", "../outside", "/etc"} {
		tree := fixtureTree(t, func(text string) string {
			return strings.Replace(text, "| Components | internal/widget |", "| Components | "+path+" |", 1)
		})
		verdict := judgeOne(t, tree)
		requireRefused(t, &verdict, "Components '"+path+"'")
	}
}

func TestCheckRefusesMissingGoTestFunction(t *testing.T) {
	tree := fixtureTree(t, func(text string) string {
		return strings.Replace(text, "::TestWidget", "::TestAbsent", 1)
	})
	verdict := judgeOne(t, tree)
	requireRefused(t, &verdict, "declares no function TestAbsent")
}

func TestCheckRefusesUnknownRFCStem(t *testing.T) {
	tree := fixtureTree(t, func(text string) string {
		return strings.Replace(text, "| RFCs | "+rfc.FixtureStem+" |", "| RFCs | rfc0 |", 1)
	})
	verdict := judgeOne(t, tree)
	requireRefused(t, &verdict, "RFCs 'rfc0'")
}

// TestCheckRefusesSupportedWithRFCGap: a walked stem whose one mandatory row
// the summary marks `{gap}` cannot carry a Supported feature, even with
// verified records on that row, because a gap is never proven and stays
// attainable.
func TestCheckRefusesSupportedWithRFCGap(t *testing.T) {
	tree := fixtureTreeProving(t, same, func(summary string) string {
		return strings.Replace(summary, "send the widget (§2)", "send the widget (§2) {gap: native sending is absent}", 1)
	})
	verdict := judgeOne(t, tree)
	requireRefused(t, &verdict, "S3: "+rfc.FixtureStem+" mandatory 0 of 1 attainable proven")
}

// TestCheckRefusesSupportedWithUnprovenRFC (AC-9).
// VALIDATES: S3 refuses a Supported feature listing an enrolled stem that is
// not walked, or walked with an attainable mandatory row no verified record
// proves, and names the stem and its figure.
// METHOD: start from the walked, proven fixture TestCheckAcceptsTheFixture
// accepts, then remove the extraction sign-off, or the discrimination records.
// PREVENTS: S3 reading an authored status, or an unwalked list, as proof.
func TestCheckRefusesSupportedWithUnprovenRFC(t *testing.T) {
	for name, tc := range map[string]struct {
		removed string
		want    string
	}{
		"not walked":   {"standards/rfc/extraction/" + rfc.FixtureStem + ".json", "S3: " + rfc.FixtureStem + " not walked"},
		"row unproven": {"standards/rfc/discrimination", "S3: " + rfc.FixtureStem + " mandatory 0 of 1 attainable proven"},
	} {
		t.Run(name, func(t *testing.T) {
			tree := fixtureTree(t, same)
			removed := filepath.Join(tree, filepath.FromSlash(tc.removed))
			if _, err := os.Stat(removed); err != nil {
				t.Fatalf("the proven fixture holds no %s to remove: %v", tc.removed, err)
			}
			if err := os.RemoveAll(removed); err != nil {
				t.Fatal(err)
			}
			verdict := judgeOne(t, tree)
			requireRefused(t, &verdict, tc.want)
		})
	}
}

// TestCheckAcceptsSupportedWithLinuxLimitOnly (AC-10).
// VALIDATES: a walked stem whose every attainable mandatory row is proven
// meets S3 when its only unmet row is `{linux-limit}`, which Linux cannot
// provide (owner rule).
// METHOD: add a second MUST row, mapped by the sign-off, and judge it three
// times: annotated `{linux-limit}` with a verified kernel register entry that
// blocks it, it is accepted; annotated with no register entry, and
// unannotated, the same row is refused as 1 of 2. That shows the row is
// counted, and only the annotation backed by its register evidence moves it
// out of the attainable rows (a row leaves the count only with checked
// evidence, notOwedGap).
// PREVENTS: a kernel limit blocking a feature, an S3 that never saw the row,
// or an annotation with no register entry excusing the row.
func TestCheckAcceptsSupportedWithLinuxLimitOnly(t *testing.T) {
	withRow := func(row string) func(string) string {
		return func(summary string) string { return strings.TrimRight(summary, "\n") + "\n" + row + "\n" }
	}
	const kernel = "7.2.9"
	register := "# Linux limitations\n\n## Entries\n\n### LL-FIXTURE\n\n" +
		"- **Kind:** kernel\n- **Effect:** blocks\n- **Status:** verified\n" +
		"- **Checked:** Linux " + kernel + ", 2026-10-20\n" +
		"- **Blocks:** " + fixtureRIDDrop + "\n- **Evidence:** net/widget.c, widget_drop has no primitive to keep it\n" +
		"- **Re-check:** inspect widget_drop at the shipped kernel version\n"

	limitedTree := fixtureTreeProving(t, same, withRow(fixtureRowDrop+fixtureLinuxLimit))
	writeFile(t, limitedTree, "docs/architecture/linux-limitations.md", register)
	writeFile(t, limitedTree, "internal/appliance/kernel.version", kernel+"\n")
	limited := judgeOne(t, limitedTree)
	if len(limited.Refusals) != 0 {
		t.Fatalf("refusals with only a {linux-limit} row unmet: %v (unmet %v)", limited.Refusals, limited.Unmet)
	}
	if limited.Ceiling != LevelSupported {
		t.Fatalf("ceiling %v, want supported; unmet %v", limited.Ceiling, limited.Unmet)
	}
	unregistered := judgeOne(t, fixtureTreeProving(t, same, withRow(fixtureRowDrop+fixtureLinuxLimit)))
	requireRefused(t, &unregistered, "S3: "+rfc.FixtureStem+" mandatory 1 of 2 attainable proven")
	unannotated := judgeOne(t, fixtureTreeProving(t, same, withRow(fixtureRowDrop)))
	requireRefused(t, &unannotated, "S3: "+rfc.FixtureStem+" mandatory 1 of 2 attainable proven")
}

func TestCheckRefusesSupportedWithImmediateSpec(t *testing.T) {
	tree := fixtureTree(t, same)
	writeFile(t, tree, "plan/release/fixes/spec-widget-bug.md", "# Spec\n\n## Files to Modify\n- `internal/widget/widget.go`\n") // <!-- doc-links: ignore (a synthetic path in a test fixture: the spec names a file the tree does not hold) -->
	verdict := judgeOne(t, tree)
	requireRefused(t, &verdict, "S5: plan/release/fixes/spec-widget-bug.md names internal/widget")
}

// TestCheckRefusesSupportedWithADeclaredSubsystem drives S5 with fix specs in
// the new form, which declare directories under `## Subsystems changed` and
// name no file.
//
// VALIDATES: a fix spec declaring the component's parent directory, the
// component itself, or a directory below it counts as a defect against the
// component, and one declaring a sibling that only shares a name prefix does
// not.
// PREVENTS: S5 going silent for every spec written from the current template,
// and a parent declaration (`internal`) never counting against
// `internal/<widget>`, since the old match looked for the component's path
// inside the section's text.
//
// MUTATION: (check.go, "if pathWithin(dir, trimmed) {", "if false {") turns the
// child row red.
// MUTATION: (check.go, "if pathWithin(trimmed, dir) {", "if false {") turns the
// parent row red.
// MUTATION: (check.go, "return strings.HasPrefix(path, ancestor+\"/\")", "return strings.HasPrefix(path, ancestor)")
// turns the sibling row red.
func TestCheckRefusesSupportedWithADeclaredSubsystem(t *testing.T) {
	const spec = "plan/release/fixes/spec-widget-bug.md"
	cases := []struct {
		name     string
		declared string
		refused  bool
	}{
		{"parent", "internal", true},
		{"same", "internal/widget/", true},
		{"child", "internal/widget/codec", true},
		{"sibling", "internal/widgetry", false},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			tree := fixtureTree(t, same)
			writeFile(t, tree, spec, "# Spec\n\n## Subsystems changed\n\n- `"+test.declared+"` -- the bug\n") // <!-- doc-links: ignore (a synthetic directory in a test fixture) -->
			verdict := judgeOne(t, tree)
			if test.refused {
				requireRefused(t, &verdict, "S5: "+spec+" names internal/widget in its Subsystems changed")
				return
			}
			for _, refusal := range verdict.Refusals {
				if strings.Contains(refusal, "S5: "+spec) {
					t.Fatalf("a sibling directory counted as a defect: %s", refusal)
				}
			}
		})
	}
}

// TestCheckRefusesSupportedWithoutGreenRun is owner decision D-6: a test that
// exists and was never run never reaches Supported, held or not, and one that
// changed since its run is never promoted to it (owner decision 2026-10-08: a
// Supported level HEAD holds is only warned, TestCheckKeepsAHeldSupportedLevelOverAChangedRun).
func TestCheckRefusesSupportedWithoutGreenRun(t *testing.T) {
	tree := fixtureTree(t, same)
	if err := os.Remove(filepath.Join(tree, runRecordRel("widget"))); err != nil {
		t.Fatal(err)
	}
	verdict := judgeOne(t, tree)
	requireRefused(t, &verdict, "test/plugin/widget.ci exists, not run")

	tree = promotedFixture(t, same, fixtureToday)
	writeFile(t, tree, "test/plugin/widget.ci", "cmd=foreground:seq=1:exec=ze changed\n")
	verdict = judgeOne(t, tree)
	requireRefused(t, &verdict, "test/plugin/widget.ci stale: test changed since its recorded green run")
}

func TestCheckRefusesStubOnlySupported(t *testing.T) {
	tree := fixtureTree(t, func(text string) string {
		return strings.Replace(text, "| Docs |",
			"| Stub evidence | test/plugin/widget.ci, internal/widget/widget_test.go::TestWidget |\n| Docs |", 1)
	})
	verdict := judgeOne(t, tree)
	requireRefused(t, &verdict, "S6: every S1 and S2 item is a stub")

	tree = fixtureTree(t, func(text string) string {
		return strings.Replace(text, "| Level | supported |", "| Level | stub-backed |", 1)
	})
	verdict = judgeOne(t, tree)
	requireRefused(t, &verdict, "Level stub-backed names no Stub evidence item")
}

func TestCheckRefusesUmbrellaAboveWorstPart(t *testing.T) {
	tree := fixtureTree(t, func(text string) string {
		return strings.Replace(text, "| Level | supported |", "| Level | experimental |", 1)
	})
	writeFile(t, tree, "features/protocol.md", "# P\n\n## Meta\n\n| Field | Value |\n|--|--|\n"+
		"| Name | Protocol |\n| Kind | umbrella |\n| Scope | complete |\n| Level | supported |\n"+
		"| Parts | widget |\n\n## Description\n\nThe protocol.\n")
	if err := os.Remove(filepath.Join(tree, runRecordRel("widget"))); err != nil {
		t.Fatal(err)
	}
	verdicts, _, err := checkOn(tree, fixtureToday)
	if err != nil {
		t.Fatal(err)
	}
	for i := range verdicts {
		if verdicts[i].Declaration.ID == "protocol" {
			requireRefused(t, &verdicts[i], "part widget bounds it at experimental")
			return
		}
	}
	t.Fatal("no verdict for the umbrella")
}

// protocolWith turns the passing declaration into a protocol feature carrying
// the Interop cell interop ("" for none).
func protocolWith(interop string) func(string) string {
	return func(text string) string {
		text = strings.Replace(text, "| Kind | daemon |", "| Kind | protocol |", 1)
		if interop == "" {
			return text
		}
		return strings.Replace(text, "| Docs |", "| Interop | "+interop+" |\n| Docs |", 1)
	}
}

// TestCheckRefusesUnresolvedScenario is AC-4: an Interop entry its suite's
// catalog does not list is refused, naming the suite and the name; a listed
// one resolves and satisfies S2 for a protocol feature.
func TestCheckRefusesUnresolvedScenario(t *testing.T) {
	verdict := judgeOne(t, fixtureTree(t, protocolWith("fixture/widget-peer")))
	if len(verdict.Refusals) > 0 {
		t.Fatalf("a resolving scenario was refused: %v", verdict.Refusals)
	}
	verdict = judgeOne(t, fixtureTree(t, protocolWith("fixture/no-such-peer")))
	requireRefused(t, &verdict, "suite fixture runs no scenario named 'no-such-peer'")
	verdict = judgeOne(t, fixtureTree(t, protocolWith("nolab/widget-peer")))
	requireRefused(t, &verdict, "no interop suite 'nolab' is registered")
}

// TestCheckRefusesSupportedProtocolWithoutInterop is S2: a protocol feature
// with no interop scenario, or only a stub one, stays below Supported.
func TestCheckRefusesSupportedProtocolWithoutInterop(t *testing.T) {
	verdict := judgeOne(t, fixtureTree(t, protocolWith("")))
	requireRefused(t, &verdict, "S2: no non-stub interop scenario")
	verdict = judgeOne(t, fixtureTree(t, func(text string) string {
		text = protocolWith("fixture/widget-peer")(text)
		return strings.Replace(text, "| Docs |", "| Stub evidence | fixture/widget-peer |\n| Docs |", 1)
	}))
	requireRefused(t, &verdict, "S2: no non-stub interop scenario")
}

// TestCheckRefusesStaleDefectReview is AC-8: a journal row dated after the
// Defect review and naming a Components path owes a re-review.
func TestCheckRefusesStaleDefectReview(t *testing.T) {
	tree := fixtureTree(t, same)
	writeFile(t, tree, "plan/journal/widget-class.md", "# Class\n\n| Date | Spec | Surface | Symptom | Fix |\n"+
		"|------|------|---------|---------|-----|\n"+
		"| 2026-10-08 | - | internal/widget | drops a peer | - |\n")
	commitFixture(t, tree, "2026-10-08T12:00:00Z", "journal row")
	verdict := judgeOne(t, tree)
	requireRefused(t, &verdict, "re-review owed: journal class widget-class row 2026-10-08 names internal/widget")
}

// TestCheckRefusesStaleDocReview is D-8(b): a Docs page changed after the Doc
// review refuses the declaration at ANY level, Experimental included, because a
// known-false sentence is never published.
func TestCheckRefusesStaleDocReview(t *testing.T) {
	tree := fixtureTree(t, func(text string) string {
		return strings.Replace(text, "| Level | supported |", "| Level | experimental |", 1)
	})
	writeFile(t, tree, "docs/widget.md", "# Widget\n\nWidgets now go to one peer.\n")
	commitFixture(t, tree, "2026-10-09T12:00:00Z", "docs change")
	verdict := judgeOne(t, tree)
	requireRefused(t, &verdict, "Doc review 2026-10-07 is older than the change to docs/widget.md on 2026-10-09")
}

// TestCheckSubsystemAndSubsystemOnlyDocReview validates that checkSubsystem
// requires a valid Subsystem id when website/data/release-components.json
// exists, and that adding only a Subsystem row does not trip staleDocReview
// while any prose change still does.
func TestCheckSubsystemAndSubsystemOnlyDocReview(t *testing.T) {
	tree := fixtureTree(t, func(text string) string {
		return strings.Replace(text, "| Level | supported |", "| Level | experimental |", 1)
	})
	writeFile(t, tree, "website/data/release-components.json",
		`{"quarter":"2026-10-01","release":[{"id":"bgp","short":"BGP","title":"BGP","specs":[]}],"after":[]}`)

	// Missing Subsystem row is refused when the catalog exists.
	verdict := judgeOne(t, tree)
	requireRefused(t, &verdict, "Subsystem is required")

	// Adding only a valid Subsystem row (committed after Doc review) clears the
	// check without tripping Doc review staleness.
	declPath := filepath.Join(tree, "features", "widget.md")
	raw, err := os.ReadFile(declPath)
	if err != nil {
		t.Fatal(err)
	}
	withSub := strings.Replace(string(raw), "| Kind | daemon |", "| Kind | daemon |\n| Subsystem | bgp |", 1)
	writeFile(t, tree, "features/widget.md", withSub)
	commitFixture(t, tree, "2026-10-09T12:00:00Z", "add subsystem row only")
	verdict = judgeOne(t, tree)
	if len(verdict.Refusals) > 0 {
		t.Fatalf("Subsystem-only edit was refused: %v", verdict.Refusals)
	}

	// Unknown Subsystem id is refused.
	writeFile(t, tree, "features/widget.md", strings.Replace(withSub, "| Subsystem | bgp |", "| Subsystem | nope |", 1))
	verdict = judgeOne(t, tree)
	requireRefused(t, &verdict, "Subsystem 'nope' is not a component")

	// A substantive prose edit after Doc review still trips Doc review.
	writeFile(t, tree, "features/widget.md", withSub+"\nExtra unchecked claim.\n")
	commitFixture(t, tree, "2026-10-10T12:00:00Z", "prose change")
	verdict = judgeOne(t, tree)
	requireRefused(t, &verdict, "Doc review 2026-10-07 is older than the change to features/widget.md on 2026-10-10")
}

// TestCheckRefusesUnmetExtraCriterion is AC-11: an extra criterion gating the
// declared level whose pointer does not resolve refuses the level; an
// attested or resolving one does not.
func TestCheckRefusesUnmetExtraCriterion(t *testing.T) {
	withExtra := func(cell string) func(string) string {
		return func(text string) string {
			return strings.Replace(text, "| Docs |", "| Extra criteria | "+cell+" |\n| Docs |", 1)
		}
	}
	verdict := judgeOne(t, fixtureTree(t, withExtra("supported: fuzzed parser = internal/widget/widget_test.go::TestWidget; "+
		"experimental: lab injection = 2026-10-07: read the injected bytes against Send")))
	if len(verdict.Refusals) > 0 {
		t.Fatalf("met extra criteria were refused: %v", verdict.Refusals)
	}
	verdict = judgeOne(t, fixtureTree(t, withExtra("supported: fuzzed parser = internal/widget/widget_test.go::FuzzWidget")))
	requireRefused(t, &verdict, "extra criterion 'fuzzed parser'")
}

// TestCheckRefusesInteropWithoutCurrentRun is D-6 as the owner reads it: an
// Interop entry counted toward Supported needs a recorded green run of the
// scenario directory as it is now, through S2 and through an extra criterion.
func TestCheckRefusesInteropWithoutCurrentRun(t *testing.T) {
	verdict := judgeOne(t, fixtureTree(t, protocolWith(fixtureScenario)))
	if len(verdict.Refusals) > 0 {
		t.Fatalf("a scenario with a current green run was refused: %v", verdict.Refusals)
	}

	tree := fixtureTree(t, protocolWith(fixtureScenario))
	recordGreenRuns(t, tree, "widget", nil, "test/plugin/widget.ci", "internal/widget/widget_test.go::TestWidget")
	verdict = judgeOne(t, tree)
	requireRefused(t, &verdict, "S2: "+fixtureScenario+" exists, not run")

	// A changed scenario refuses a promotion; a Supported level HEAD holds is
	// only warned (TestCheckKeepsAHeldSupportedLevelOverAChangedRun).
	tree = promotedFixture(t, protocolWith(fixtureScenario), fixtureToday)
	writeFile(t, tree, fixtureScenarioDir+"/README", "an edited scenario directory\n")
	verdict = judgeOne(t, tree)
	requireRefused(t, &verdict, "S2: "+fixtureScenario+" stale: scenario changed since its recorded green run")

	tree = promotedFixture(t, protocolWith(fixtureScenario), fixtureToday)
	writeFile(t, tree, fixtureScenarioDir+"/frr.conf", "an untracked file the runner would read\n")
	verdict = judgeOne(t, tree)
	requireRefused(t, &verdict, "S2: "+fixtureScenario+" stale: scenario changed since its recorded green run")

	tree = fixtureTree(t, func(text string) string {
		return strings.Replace(text, "| Docs |", "| Extra criteria | supported: lab = "+fixtureScenario+" |\n| Docs |", 1)
	})
	recordGreenRuns(t, tree, "widget", nil, "test/plugin/widget.ci", "internal/widget/widget_test.go::TestWidget")
	verdict = judgeOne(t, tree)
	requireRefused(t, &verdict, "extra criterion 'lab': "+fixtureScenario+" exists, not run")
}

// TestScenarioTreeIDIsGitsTreeID: on a clean checkout the scenario identity is
// the id git itself gives the directory, nested directories and the executable
// mode included; an edit or an untracked file changes it, an ignored file
// does not.
func TestScenarioTreeIDIsGitsTreeID(t *testing.T) {
	tree := fixtureTree(t, same)
	writeFile(t, tree, fixtureScenarioDir+"/peer/run.sh", "#!/bin/sh\n")
	if err := os.Chmod(filepath.Join(tree, fixtureScenarioDir, "peer", "run.sh"), 0o755); err != nil { //nolint:gosec // the executable mode is what the test is about
		t.Fatal(err)
	}
	// "peer.conf" sorts before the directory "peer" in git's order, because
	// git compares a directory's name as "peer/".
	writeFile(t, tree, fixtureScenarioDir+"/peer.conf", "a file beside the directory\n")
	writeFile(t, tree, ".gitignore", "*.log\n")
	commitFixture(t, tree, fixtureCommitDate, "nest the scenario")
	cmd := exec.CommandContext(t.Context(), "git", "-C", tree, "rev-parse", "HEAD:"+fixtureScenarioDir)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	clean, err := scenarioTreeID(tree, fixtureScenarioDir)
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.TrimSpace(string(out)); clean != want {
		t.Fatalf("scenario tree id %s, git says %s", clean, want)
	}

	writeFile(t, tree, fixtureScenarioDir+"/run.log", "ignored output\n")
	if ignored, err := scenarioTreeID(tree, fixtureScenarioDir); err != nil || ignored != clean {
		t.Fatalf("an ignored file changed the id: %s (err %v), want %s", ignored, err, clean)
	}
	writeFile(t, tree, fixtureScenarioDir+"/peer/extra.conf", "untracked\n")
	if untracked, err := scenarioTreeID(tree, fixtureScenarioDir); err != nil || untracked == clean {
		t.Fatalf("an untracked file left the id at %s (err %v)", untracked, err)
	}
}

// TestReleaseFixScanDoesNotTurnAbsentFeaturesIntoDefects distinguishes an open
// repair from optional work even when both name the same component path.
func TestReleaseFixScanDoesNotTurnAbsentFeaturesIntoDefects(t *testing.T) {
	tree := fixtureTree(t, same)
	writeFile(t, tree, "plan/post-release/features/spec-widget-extra.md", "# Spec\n\n## Files to Modify\n- `internal/widget/widget.go`\n") // <!-- doc-links: ignore (a synthetic component path in an isolated fixture) -->
	writeFile(t, tree, "plan/proposals/spec-widget-idea.md", "# Spec\n\n## Files to Modify\n- `internal/widget/widget.go`\n")              // <!-- doc-links: ignore (a synthetic component path in an isolated fixture) -->
	verdict := judgeOne(t, tree)
	for _, problem := range verdict.Unmet[LevelSupported] {
		if strings.HasPrefix(problem, "S5:") {
			t.Fatalf("optional work became a defect: %s", problem)
		}
	}
}
