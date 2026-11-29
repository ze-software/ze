// Design: docs/architecture/README.md -- the page format: a fact row is judged when a commit adds or changes it
// Overview: facts.go -- the section parser and the row judgment
// Related: decisionschange.go -- the carried sections both change-set checks read
//
// factschange.go judges what a commit does to the Facts sections of the pages
// it carries: a row it adds, a changed row included, is judged as the tree
// check judges a row, and a shape problem it adds is refused. A fact has no
// owner gate: whoever holds new evidence corrects or removes a row, so a row
// the commit removes, and a row it leaves alone, is never judged.
package docconsistency

import (
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/commit/changecheck"
)

// factsCheckName is the name the Facts change-set check registers under: the
// bare command, which runs the same gate as `check`. `doc consistency check`
// names the decisions check, and a name is registered once; the refusal
// prints `./le <name>`, so it must be a line the reader can type.
const factsCheckName = name

// factsPagesTree is the tree whose pages the commit check judges: the design
// documentation, where the page format applies. The tree check also judges a
// page outside it when a // Design: header names that page.
const factsPagesTree = "docs/"

// judgeFactRows answers the refusal of a commit that adds a malformed fact
// row, a changed row counted as added, or a section shape problem its parent
// did not hold. It refuses nothing else.
func judgeFactRows(change changecheck.Change) (string, error) {
	sides, err := carriedSections(change, ParseFacts)
	if err != nil {
		return "", err
	}
	var malformed []string
	for i := range sides {
		side := &sides[i]
		// Guard: a `## Facts` heading outside docs/ (a spec, a skill) is
		// some other section of that name, never the page format's.
		if !strings.HasPrefix(side.page, factsPagesTree) {
			continue
		}
		for _, problem := range addedShapeProblems(side.before.Problems, side.after.Problems) {
			malformed = append(malformed, side.page+": the section "+problem.Text)
		}
		for _, row := range rowsMissingFrom(side.after.Rows, side.before.Rows) {
			for _, problem := range JudgeFactRow(change.Root, row) {
				malformed = append(malformed, side.page+": "+problem.Text)
			}
		}
	}
	return factRefusal(malformed), nil
}

// factRefusal renders the refusal, or "" when nothing is refused. The why and
// the fix are written once.
func factRefusal(malformed []string) string {
	if len(malformed) == 0 {
		return ""
	}
	var tb textbuf.Buffer
	for _, line := range malformed {
		tb.Str(line).Byte('\n')
	}
	tb.Str("  why: a fact row is evidence a design rests on, and a row whose source does not resolve ").
		Str("or whose status is unstated gives a reader nothing to check\n").
		Str("  fix: correct each named row (").Str(pageFormat).Str("), then run ./le doc consistency\n")
	return strings.TrimSuffix(tb.String(), "\n")
}
