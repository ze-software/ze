// Related: rfcgaps.go -- rfcGapsRefusal; ../rfc/gapitems.go -- JudgeGaps; ../rfc/fixture.go -- FixtureFiles, FixtureProof
//
// The goal is one rule: an RFC gap a spec names is finished, or an open spec
// names it, before the spec closes or its row drops the gap. Every test runs
// over a temporary repository holding the synthetic RFC 9999. The two wiring
// tests go through Create; the others land the judged commit and hand its two
// trees to the gate, because the gates before it owe nothing to the question.
//
// VALIDATES: spec-commits-keep-website-counts-honest AC-5, and AC-8 and AC-9
// for this check. A refusal test compares the whole message.
// PREVENTS: a spec that leaves the count of open work while its RFC
// requirement is still open and no other spec took it over.
package commit

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/rfc"
)

const (
	gapSpecPath  = "plan/release/fixes/spec-demo.md"
	gapHeirPath  = "plan/post-release/features/spec-heir.md"
	gapSummary   = "standards/rfc/short/" + rfc.FixtureStem + ".md"
	gapFullText  = "standards/rfc/full/" + rfc.FixtureStem + ".txt"
	gapProducer  = "internal/sample/widget.go"
	gapUnit      = "test/plugin/widget.ci"
	gapSecond    = "RFC9999-3-1"
	gapSendRow   = "- [ ] [" + rfc.FixtureRequirement + "] [MUST] A speaker MUST send the widget (§2)"
	gapSecondRow = "- [ ] [" + gapSecond + "] [MUST] A speaker MUST count the widget (§3)"
)

// The two halves of a refusal that every open gap shares.
const (
	gapWhy = "\nno open spec names it, so the count of the work left to do would drop while the work is not done\nfix: "
	gapFix = " to the `RFC gaps` row of the open spec that takes it over and to the `Work Not Done` table of " +
		gapSpecPath + ", then prepare the commit again"
)

// closingLeaves is the whole refusal of a closure that leaves item open.
func closingLeaves(item, owes string) string {
	return "closing " + gapSpecPath + " leaves the RFC gap " + item + " open: " + owes +
		gapWhy + "finish " + item + ", or add " + item + gapFix
}

// editDrops is the whole refusal of an edit that drops item while it is open.
// Its first fix is to undo the drop, which a closure has no row left to do.
func editDrops(item, owes string) string {
	return "this commit drops the RFC gap " + item + " from " + gapSpecPath + " while it is open: " + owes +
		gapWhy + "put " + item + " back in the `RFC gaps` row of the spec, or finish " + item + ", or add " + item + gapFix
}

// gapSpecText is a skeleton spec whose `RFC gaps` cell is gaps, with the given
// header rows after it.
func gapSpecText(stem, gaps, rows string) string {
	return "# Spec: " + stem + "\n\n| Field | Value |\n|-------|-------|\n| Status | skeleton |\n| RFC gaps | " + gaps + " |\n" +
		rows + "\n## Task\n\nwork\n"
}

// gapSummaryText is the synthetic RFC's summary with rows as its checklist.
func gapSummaryText(t *testing.T, rows ...string) string {
	t.Helper()
	head, _, found := strings.Cut(rfc.FixtureFiles()[gapSummary], "- [ ] ")
	if !found {
		t.Fatal("the fixture summary holds no checklist row")
	}
	return head + strings.Join(rows, "\n") + "\n"
}

// gapRepository is a Ze checkout whose HEAD holds the synthetic RFC corpus with
// rows as its checklist, and the demo spec naming gaps.
func gapRepository(t *testing.T, gaps string, rows ...string) string {
	t.Helper()
	root := newCommitRepository(t)
	configureCommitAuthor(t, root)
	if err := os.MkdirAll(filepath.Join(root, "tmp"), 0o750); err != nil {
		t.Fatal(err)
	}
	files := rfc.FixtureFiles()
	files[gapSummary] = gapSummaryText(t, rows...)
	files[gapFullText] = "Test RFC 9999\n\n2.  Widgets\n\n    A speaker MUST send the widget.\n"
	if strings.Contains(files[gapSummary], "["+gapSecond+"]") {
		files[gapFullText] += "\n3.  Counts\n\n    A speaker MUST count the widget.\n"
	}
	files[gapSpecPath] = gapSpecText("demo", gaps, "")
	commitFixture(t, root, "the corpus and the spec", files, nil)
	return root
}

// signGapRFC lands the extraction sign-off of the synthetic RFC, and one
// verified record per id of proven, each a tagged unit that breaks the one
// producer.
func signGapRFC(t *testing.T, root string, proven ...string) {
	t.Helper()
	writeCommitFixture(t, root, gapProducer, "package sample\n\n// SendWidget answers the widget the speaker sends.\n"+
		"func SendWidget(count int) int {\n\treturn count\n}\n")
	var unit strings.Builder
	var records []rfc.DiscriminationRecord
	for _, id := range proven {
		unit.WriteString("# RFC requirement: ")
		unit.WriteString(id)
		unit.WriteString(" positive -- the widget is sent\n")
		records = append(records, rfc.DiscriminationRecord{RID: id, Polarity: rfc.PolarityPositive, Unit: gapUnit,
			Route: rfc.RouteRevert, Producer: gapProducer + "::SendWidget", Break: "return count -> return 0",
			Citation: "expect=stdout:contains=OK"})
	}
	unit.WriteString("expect=stdout:contains=OK\n")
	writeCommitFixture(t, root, gapUnit, unit.String())
	mapped := map[string]string{"2:1": rfc.FixtureRequirement}
	if strings.Contains(readGapFile(t, root, gapSummary), "["+gapSecond+"]") {
		mapped["3:1"] = gapSecond
	}
	if err := rfc.FixtureProof(root, rfc.FixtureStem, mapped, records...); err != nil {
		t.Fatal(err)
	}
	runCommitGit(t, root, "add", "--", "standards", "internal", "test")
	runCommitGit(t, root, "commit", "-q", "-m", "the sign-off and the proofs")
}

func readGapFile(t *testing.T, root, path string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

// judgeGapCommit lands write and remove as one commit over HEAD and answers
// what the gate says of it. Every answer must have removed its export.
func judgeGapCommit(t *testing.T, root string, write map[string]string, remove ...string) error {
	t.Helper()
	parent := strings.TrimSpace(runCommitGitOutput(t, root, "rev-parse", "HEAD"))
	after := commitFixture(t, root, "the judged commit", write, remove)
	paths := slices.Sorted(maps.Keys(write))
	err := rfcGapsRefusal(root, paths, remove, nil, prospectiveContent{head: parent, before: parent, tree: after})
	left, globErr := filepath.Glob(filepath.Join(root, "tmp", "commit-gaps-*"))
	if globErr != nil {
		t.Fatal(globErr)
	}
	if len(left) != 0 {
		t.Errorf("the gate left its export behind: %v", left)
	}
	return err
}

// requireGapAnswer compares the gate's answer with the whole refusal want, or
// with an acceptance when want is empty.
func requireGapAnswer(t *testing.T, err error, want string) {
	t.Helper()
	got := ""
	if err != nil {
		got = err.Error()
		if code := exitCodeOf(err); code != 1 {
			t.Errorf("the refusal exits %d, want 1", code)
		}
	}
	if got != want {
		t.Fatalf("the gate answered:\n%s\nwant:\n%s", got, want)
	}
}

// createGapClosure lands work of the demo spec, reviews it and prepares the
// closure through the entry point an author runs.
func createGapClosure(t *testing.T, root string) error {
	t.Helper()
	t.Setenv("CLAUDE_CODE_SESSION_ID", "rfc-gaps-fixture")
	const code = "internal/demo.go"
	commitFixture(t, root, "demo work\n\nSpec-work: demo", map[string]string{code: "package internal\n\nconst Demo = 1\n"}, nil)
	recordFixtureReview(t, root, "spec", "demo", "verdict", "clean", "rounds", "1", "file", code)
	_, err := Create(root, &Options{Subject: "close the demo spec", Remove: []string{gapSpecPath},
		NoNews: "fixture: no operator-visible change"})
	return err
}

// TestCreateRefusesAClosureLeavingANamedGapOpen is the wiring row of the RFC
// gaps gate: a spec that names an unproven MUST row is closed through Create.
func TestCreateRefusesAClosureLeavingANamedGapOpen(t *testing.T) {
	root := gapRepository(t, rfc.FixtureRequirement, gapSendRow)
	requireGapAnswer(t, createGapClosure(t, root),
		closingLeaves(rfc.FixtureRequirement, rfc.FixtureRequirement+" still owes Ze code"))
}

// TestClosureAcceptsATransferredGap: the same closure is prepared once an open
// spec names the item, or its whole RFC. A corpus that does not parse shows
// that a transferred gap reads no figure.
func TestClosureAcceptsATransferredGap(t *testing.T) {
	t.Run("through Create", func(t *testing.T) {
		root := gapRepository(t, rfc.FixtureRequirement, gapSendRow)
		commitFixture(t, root, "the heir", map[string]string{gapHeirPath: gapSpecText("heir", rfc.FixtureRequirement, "")}, nil)
		requireGapAnswer(t, createGapClosure(t, root), "")
	})
	for _, named := range []string{rfc.FixtureRequirement, rfc.FixtureStem} {
		t.Run("owner names "+named, func(t *testing.T) {
			root := gapRepository(t, rfc.FixtureRequirement, "- [ ] [MUST] a row with no id does not parse (§2)")
			requireGapAnswer(t, judgeGapCommit(t, root,
				map[string]string{gapHeirPath: gapSpecText("heir", named, "")}, gapSpecPath), "")
		})
	}
}

// TestDroppingAnOpenGapFromTheRowIsRefused: a closure is two commits, so the
// first may not empty the row that the second is judged by. Another edit of
// the spec, and dropping a gap that is finished, pass.
func TestDroppingAnOpenGapFromTheRowIsRefused(t *testing.T) {
	t.Run("open", func(t *testing.T) {
		root := gapRepository(t, rfc.FixtureRequirement, gapSendRow)
		requireGapAnswer(t, judgeGapCommit(t, root, map[string]string{gapSpecPath: gapSpecText("demo", "-", "")}),
			editDrops(rfc.FixtureRequirement, rfc.FixtureRequirement+" still owes Ze code"))
	})
	t.Run("kept", func(t *testing.T) {
		root := gapRepository(t, rfc.FixtureRequirement, gapSendRow)
		requireGapAnswer(t, judgeGapCommit(t, root,
			map[string]string{gapSpecPath: gapSpecText("demo", rfc.FixtureRequirement, "| Priority | P1 |\n")}), "")
	})
	t.Run("proven", func(t *testing.T) {
		root := gapRepository(t, rfc.FixtureRequirement, gapSendRow)
		signGapRFC(t, root, rfc.FixtureRequirement)
		requireGapAnswer(t, judgeGapCommit(t, root, map[string]string{gapSpecPath: gapSpecText("demo", "-", "")}), "")
	})
}

// TestClosureOwesATestOfTheLayerUnderZe: a row a layer under Ze performs owes
// a test of that layer, and a verified record that breaks the producer the row
// names settles it.
func TestClosureOwesATestOfTheLayerUnderZe(t *testing.T) {
	const row = gapSendRow + " {lower-layer: Linux XFRM, linux:CONFIG_XFRM; " + gapProducer +
		"::SendWidget installs the state the kernel sends from}"
	t.Run("unproven", func(t *testing.T) {
		root := gapRepository(t, rfc.FixtureRequirement, row)
		requireGapAnswer(t, judgeGapCommit(t, root, nil, gapSpecPath),
			closingLeaves(rfc.FixtureRequirement, rfc.FixtureRequirement+" still owes a test of the layer under Ze"))
	})
	t.Run("proven", func(t *testing.T) {
		root := gapRepository(t, rfc.FixtureRequirement, row)
		signGapRFC(t, root, rfc.FixtureRequirement)
		requireGapAnswer(t, judgeGapCommit(t, root, nil, gapSpecPath), "")
	})
}

// TestClosureJudgesAnotherPublishersRow: a contract outside standards/rfc/ has
// no figure, so its row owes work while its summary marks it a gap.
func TestClosureJudgesAnotherPublishersRow(t *testing.T) {
	const contract = "standards/widgetco/short/widget-bus.md"
	const text = "# Widget bus\n\n## Compliance Checklist\n\n" +
		"- [ ] [WIDGET-BUS-x-1] [MUST] The bus MUST carry the widget {gap: no Ze code carries it yet}\n" +
		"- [ ] [WIDGET-BUS-x-2] [MUST] The bus MUST name the widget\n"
	for item, want := range map[string]string{
		"WIDGET-BUS-x-1": closingLeaves("WIDGET-BUS-x-1", "WIDGET-BUS-x-1 still owes Ze code"),
		"WIDGET-BUS-x-2": "",
		"widget-bus":     closingLeaves("widget-bus", "WIDGET-BUS-x-1 still owes Ze code"),
	} {
		t.Run(item, func(t *testing.T) {
			root := gapRepository(t, item, gapSendRow)
			requireGapAnswer(t, judgeGapCommit(t, root, map[string]string{contract: text}, gapSpecPath), want)
		})
	}
}

// TestCreateRefusesAClosureThatMarksItsContractOutOfScope: a contract needs no
// scope record, so marking it out of scope decides nothing, and the gap a spec
// names in it stays open.
func TestCreateRefusesAClosureThatMarksItsContractOutOfScope(t *testing.T) {
	const contract, item = "standards/widgetco/short/widget-bus.md", "WIDGET-BUS-x-1"
	const code = "internal/demo.go"
	t.Setenv("CLAUDE_CODE_SESSION_ID", "rfc-gaps-contract-fixture")
	root := gapRepository(t, item, gapSendRow)
	enrolled := gapSummaryText(t, "- [ ] ["+item+"] [MUST] The bus MUST carry the widget {gap: no Ze code carries it yet}")
	moved := strings.Replace(enrolled, "| Enrolment | enrolled |", "| Enrolment | out-of-scope |", 1)
	if moved == enrolled {
		t.Fatal("the fixture summary holds no enrolled row to change")
	}
	commitFixture(t, root, "demo work\n\nSpec-work: demo",
		map[string]string{code: "package internal\n\nconst Demo = 1\n", contract: enrolled}, nil)
	writeCommitFixture(t, root, contract, moved)
	recordFixtureReview(t, root, "spec", "demo", "verdict", "clean", "rounds", "1", "file", code, "file", contract)
	_, err := Create(root, &Options{Subject: "close the demo spec", Files: []string{contract}, Remove: []string{gapSpecPath},
		NoNews: "fixture: no operator-visible change"})
	requireGapAnswer(t, err, closingLeaves(item, item+" still owes Ze code"))
}

// TestClosureJudgesAnItemNoSummaryLists: at closure only a retired item
// passes. An edit may correct a misspelled one, and may not drop one together
// with its row.
func TestClosureJudgesAnItemNoSummaryLists(t *testing.T) {
	const unlisted = "RFC9999-2-9"
	const record = "standards/rfc/corrections/" + rfc.FixtureStem + ".md"
	const retired = "# RFC 9999\n\nRetired 2026-12-21: `" + unlisted + "` quoted a sentence of §2 that binds nobody.\n"
	t.Run("misspelled at closure", func(t *testing.T) {
		root := gapRepository(t, unlisted, gapSendRow)
		requireGapAnswer(t, judgeGapCommit(t, root, nil, gapSpecPath),
			"closing "+gapSpecPath+" leaves the RFC gap "+unlisted+" unanswered: no summary lists "+unlisted+
				"\na misspelled or deleted id cannot be shown to be finished, so its work could be lost"+
				"\nfix: correct "+unlisted+" in the `RFC gaps` row of "+gapSpecPath+" in a commit before the closure, or, when the "+
				"requirement was withdrawn, write the paragraph that retires "+unlisted+
				" under standards/rfc/corrections/, then prepare the commit again")
	})
	t.Run("retired at closure", func(t *testing.T) {
		root := gapRepository(t, unlisted, gapSendRow)
		requireGapAnswer(t, judgeGapCommit(t, root, map[string]string{record: retired}, gapSpecPath), "")
	})
	t.Run("corrected in an edit", func(t *testing.T) {
		root := gapRepository(t, unlisted, gapSendRow)
		requireGapAnswer(t, judgeGapCommit(t, root,
			map[string]string{gapSpecPath: gapSpecText("demo", rfc.FixtureRequirement, "")}), "")
	})
	t.Run("dropped with its row", func(t *testing.T) {
		root := gapRepository(t, gapSecond, gapSendRow, gapSecondRow)
		requireGapAnswer(t, judgeGapCommit(t, root, map[string]string{
			gapSpecPath: gapSpecText("demo", "-", ""), gapSummary: gapSummaryText(t, gapSendRow),
		}), "this commit drops the RFC gap "+gapSecond+" from "+gapSpecPath+" and its row from the summary"+
			"\na requirement deleted with the gap that named it is work nobody can find again"+
			"\nfix: put the row "+gapSecond+" back in its summary, or write the paragraph that retires "+gapSecond+
			" under standards/rfc/corrections/, then prepare the commit again")
	})
}

// TestClosureJudgesARollupByTheRowsItSums: a {rollup} row owes work while a
// row it sums does, and a rollup nothing settles owes work too.
func TestClosureJudgesARollupByTheRowsItSums(t *testing.T) {
	rollup := func(targets string) string {
		return gapSecondRow + " {rollup: " + targets + "; the summed rows are this sentence}"
	}
	const unsettled = ", which nothing settles: no summary lists it, its RFC is not enrolled, or it sums itself"
	for name, tc := range map[string]struct {
		targets string
		proven  []string
		want    string
	}{
		"a summed row is open": {targets: rfc.FixtureRequirement,
			want: closingLeaves(gapSecond, gapSecond+" still owes Ze code through "+rfc.FixtureRequirement+", a row it sums")},
		"every summed row is proven": {targets: rfc.FixtureRequirement, proven: []string{rfc.FixtureRequirement}},
		"it sums a stem": {targets: rfc.FixtureStem,
			want: closingLeaves(gapSecond, gapSecond+" still owes Ze code through "+rfc.FixtureRequirement+", a row it sums")},
		"it sums an unlisted row": {targets: "RFC9999-2-9",
			want: closingLeaves(gapSecond, gapSecond+" sums RFC9999-2-9"+unsettled)},
		"it sums itself": {targets: gapSecond,
			want: closingLeaves(gapSecond, gapSecond+" sums "+gapSecond+unsettled)},
	} {
		t.Run(name, func(t *testing.T) {
			root := gapRepository(t, gapSecond, gapSendRow, rollup(tc.targets))
			if len(tc.proven) != 0 {
				signGapRFC(t, root, tc.proven...)
			}
			requireGapAnswer(t, judgeGapCommit(t, root, nil, gapSpecPath), tc.want)
		})
	}
}

// TestGapRowFollowsAMovedOrSplitSpec: a spec moved with an edit, renamed or
// split keeps its items under another path. One that loses an item on the way
// is refused, named by the path the parent held it at.
func TestGapRowFollowsAMovedOrSplitSpec(t *testing.T) {
	const both = rfc.FixtureRequirement + ", " + gapSecond
	const moved = "plan/release/validation/spec-demo.md"
	const one = "plan/release/fixes/spec-demo-1-send.md"
	const two = "plan/release/fixes/spec-demo-2-count.md"
	const origin = "| Split from | `spec-demo` |\n"
	lost := editDrops(gapSecond, gapSecond+" still owes Ze code")
	for name, tc := range map[string]struct {
		write map[string]string
		want  string
	}{
		"moved with an edit": {write: map[string]string{moved: gapSpecText("demo", both, "| Priority | P1 |\n")}},
		"moved, one lost":    {write: map[string]string{moved: gapSpecText("demo", rfc.FixtureRequirement, "")}, want: lost},
		"renamed":            {write: map[string]string{"plan/release/fixes/spec-trial.md": gapSpecText("trial", both, "")}},
		"split": {write: map[string]string{
			one: gapSpecText("demo-1-send", rfc.FixtureRequirement, origin), two: gapSpecText("demo-2-count", gapSecond, origin),
		}},
		"split, one lost": {write: map[string]string{
			one: gapSpecText("demo-1-send", rfc.FixtureRequirement, origin), two: gapSpecText("demo-2-count", "-", origin),
		}, want: lost},
	} {
		t.Run(name, func(t *testing.T) {
			root := gapRepository(t, both, gapSendRow, gapSecondRow)
			requireGapAnswer(t, judgeGapCommit(t, root, tc.write, gapSpecPath), tc.want)
		})
	}
}

// TestNarrowingAnRFCToItsRowsKeepsTheNamedOnes: a walked RFC replaced by some
// of its requirements loses only the MUST rows no spec names any more.
func TestNarrowingAnRFCToItsRowsKeepsTheNamedOnes(t *testing.T) {
	for name, tc := range map[string]struct {
		gaps string
		heir string
		want string
	}{
		"one row left out": {gaps: rfc.FixtureRequirement, heir: "-",
			want: editDrops(rfc.FixtureStem, gapSecond+" still owes Ze code")},
		"both rows named":           {gaps: rfc.FixtureRequirement + ", " + gapSecond, heir: "-"},
		"the other row transferred": {gaps: rfc.FixtureRequirement, heir: gapSecond},
	} {
		t.Run(name, func(t *testing.T) {
			root := gapRepository(t, rfc.FixtureStem, gapSendRow, gapSecondRow)
			signGapRFC(t, root)
			requireGapAnswer(t, judgeGapCommit(t, root, map[string]string{
				gapSpecPath: gapSpecText("demo", tc.gaps, ""), gapHeirPath: gapSpecText("heir", tc.heir, ""),
			}), tc.want)
		})
	}
}

// TestClosureJudgesANamedRFCByItsMandatoryRows: a cell that names a whole RFC
// stands for its MUST rows, never its SHOULD rows, and owes the walk that shows
// the summary lists them all.
func TestClosureJudgesANamedRFCByItsMandatoryRows(t *testing.T) {
	const advisory = "- [ ] [RFC9999-2-2] [SHOULD] A speaker SHOULD log the widget (§2)"
	t.Run("unwalked", func(t *testing.T) {
		root := gapRepository(t, rfc.FixtureStem, gapSendRow, advisory)
		requireGapAnswer(t, judgeGapCommit(t, root, nil, gapSpecPath), closingLeaves(rfc.FixtureStem,
			rfc.FixtureStem+" still owes its walk, because it has no valid extraction sign-off (./le rfc extraction create stem "+
				rfc.FixtureStem+" starts one); "+rfc.FixtureRequirement+" still owes Ze code"))
	})
	t.Run("walked, a MUST row open", func(t *testing.T) {
		root := gapRepository(t, rfc.FixtureStem, gapSendRow, advisory)
		signGapRFC(t, root)
		requireGapAnswer(t, judgeGapCommit(t, root, nil, gapSpecPath),
			closingLeaves(rfc.FixtureStem, rfc.FixtureRequirement+" still owes Ze code"))
	})
	t.Run("walked, every MUST row proven", func(t *testing.T) {
		root := gapRepository(t, rfc.FixtureStem, gapSendRow, advisory)
		signGapRFC(t, root, rfc.FixtureRequirement)
		requireGapAnswer(t, judgeGapCommit(t, root, nil, gapSpecPath), "")
	})
}

// TestClosureReadsTheTreeTheCommitLeaves: another session's uncommitted files
// neither own the gap nor finish it, and a summary it left broken stops
// nothing.
func TestClosureReadsTheTreeTheCommitLeaves(t *testing.T) {
	refused := closingLeaves(rfc.FixtureRequirement, rfc.FixtureRequirement+" still owes Ze code")
	for name, dirty := range map[string]map[string]string{
		"an uncommitted owner":          {gapHeirPath: gapSpecText("heir", rfc.FixtureRequirement, "")},
		"an uncommitted broken summary": {gapSummary: "# RFC 9999\n\n- [ ] [MUST] a row with no id does not parse (§2)\n"},
	} {
		t.Run(name, func(t *testing.T) {
			root := gapRepository(t, rfc.FixtureRequirement, gapSendRow)
			for path, text := range dirty {
				writeCommitFixture(t, root, path, text)
			}
			requireGapAnswer(t, judgeGapCommit(t, root, nil, gapSpecPath), refused)
		})
	}
}

// TestGapRowJudgesTheCarriedHunks is AC-8 for this check, through Create: the
// row a `hunks` commit carries is judged, never the working-tree file's.
func TestGapRowJudgesTheCarriedHunks(t *testing.T) {
	kept := gapSpecText("demo", rfc.FixtureRequirement, "") + "\nOne more line.\n"
	dropped := gapSpecText("demo", "-", "")
	for name, tc := range map[string]struct {
		carried, disk, want string
	}{
		"the drop is outside the hunks": {carried: kept, disk: dropped},
		"the hunks hold the drop": {carried: dropped, disk: kept,
			want: editDrops(rfc.FixtureRequirement, rfc.FixtureRequirement+" still owes Ze code")},
	} {
		t.Run(name, func(t *testing.T) {
			root := gapRepository(t, rfc.FixtureRequirement, gapSendRow)
			t.Setenv("CLAUDE_CODE_SESSION_ID", "rfc-gaps-hunks-fixture")
			patch := writeHunkPatch(t, root, gapSpecPath, tc.carried, tc.disk)
			_, err := Create(root, &Options{Subject: "edit the demo spec",
				Hunks: []HunkSelection{{Path: gapSpecPath, Patch: patch}}})
			requireGapAnswer(t, err, tc.want)
		})
	}
}

// TestAnUnreadableCorpusIsNoAcceptance is AC-9 for this check: a summary that
// does not parse leaves the gap unjudged, so the gate answers exit 3 and names
// the file.
func TestAnUnreadableCorpusIsNoAcceptance(t *testing.T) {
	root := gapRepository(t, rfc.FixtureRequirement, "- [ ] [MUST] a row with no id does not parse (§2)")
	err := judgeGapCommit(t, root, nil, gapSpecPath)
	if err == nil {
		t.Fatal("a closure was accepted over a corpus the gate could not read")
	}
	if code := exitCodeOf(err); code != 3 {
		t.Errorf("the gate exits %d, want 3: %v", code, err)
	}
	for _, want := range []string{"the RFC gaps " + rfc.FixtureRequirement + " could not be judged", gapSummary} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the answer does not name %q:\n%v", want, err)
		}
	}
}
