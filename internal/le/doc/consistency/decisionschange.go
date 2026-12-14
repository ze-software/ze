// Design: docs/architecture/README.md -- the page format: a decision row changes only with Thomas
// Overview: decisions.go -- the section parser and the row judgment
// Detail: decisionsbinding.go -- non-design page refusal and shipped-source binding checks
// Related: register.go -- registers judgeDecisionRows as a change-set check
// Related: factschange.go -- the Facts change-set check, over the same carried sections
//
// decisionschange.go judges what a commit does to the Design decisions
// sections of the pages it carries: a row it adds is judged as the tree check
// judges a row, and a row present at the parent that it changes or removes is
// refused unless Thomas admitted it, through an approved `departs` row of a
// spec or through `./le commit create ... decision-change "<his words>"`
// (spec-design-needs-owner-approval, AC-9, AC-10).
// A row the commit leaves alone is never judged, whatever it holds.
package docconsistency

import (
	"errors"
	"slices"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/commit/changecheck"
)

// DecisionChangedTrailer is `Decision-changed: <page>: <owner words>`, the
// trailer `./le commit create ... decision-change "<owner words>"` writes for
// each page whose decision rows the commit changes or removes. The commit
// package declares it (declaredTrailers), so a hand-written one is refused.
const DecisionChangedTrailer = "Decision-changed: "

// DepartureApproved answers whether an approved `departs` row of a spec names
// page and the decision row as it stood at the parent of the commit. An error
// is a lookup that could not answer, never "not approved".
type DepartureApproved func(root, page string, row DecisionRow) (bool, error)

var (
	departureMu       sync.Mutex
	departureApproved DepartureApproved
)

// RegisterDepartureLookup installs the one approval lookup this check asks,
// from the init() of the package that owns the approval records
// (internal/le/spec/design). It MUST be called at most once; a nil lookup or a
// second one is a Ze defect and panics.
func RegisterDepartureLookup(lookup DepartureApproved) {
	if lookup == nil {
		panic("BUG: docconsistency.RegisterDepartureLookup: a nil lookup")
	}
	departureMu.Lock()
	defer departureMu.Unlock()
	if departureApproved != nil {
		panic("BUG: docconsistency.RegisterDepartureLookup: a second lookup")
	}
	departureApproved = lookup
}

// approvedDeparture asks the registered lookup. Safe for concurrent use.
func approvedDeparture(root, page string, row DecisionRow) (bool, error) {
	departureMu.Lock()
	lookup := departureApproved
	departureMu.Unlock()
	// Guard: no registered lookup means this binary links no approval reader,
	// so no approval can be shown, and the change is refused. This "false" is
	// the fail-closed answer, never a lookup that ran.
	if lookup == nil {
		return false, nil
	}
	return lookup(root, page, row)
}

// LostDecision is a decision row the parent holds that the commit changes or
// removes. Changed is true when the commit adds a row of the same Date, which
// reads as the decision rewritten rather than dropped.
type LostDecision struct {
	Page    string
	Row     DecisionRow
	Changed bool
}

// carriedSection is a page section the row judges read: the Design
// decisions and the Facts sections.
type carriedSection interface {
	Present() bool
}

// pageSides is one carried page's section on both sides of the commit.
type pageSides[S carriedSection] struct {
	page          string
	before, after S
}

// carriedSections reads the section of every markdown page the commit
// carries or removes, on both sides, through parse, and keeps the pages where
// either side holds one. A read that fails is an error: the check could not
// judge.
func carriedSections[S carriedSection](change changecheck.Change, parse func(string) S) ([]pageSides[S], error) {
	var sides []pageSides[S]
	for _, page := range slices.Concat(change.Paths, change.Removed) {
		if !strings.HasSuffix(page, ".md") {
			continue
		}
		before, _, err := change.Before(page)
		if err != nil {
			return nil, err
		}
		after := ""
		if !slices.Contains(change.Removed, page) {
			after, _, err = change.After(page)
			if err != nil {
				return nil, err
			}
		}
		side := pageSides[S]{page: page, before: parse(before), after: parse(after)}
		if !side.before.Present() {
			if !side.after.Present() {
				continue
			}
		}
		sides = append(sides, side)
	}
	return sides, nil
}

// keyedRow is a section row with an identity: every cell, trimmed.
type keyedRow interface {
	key() string
}

// rowsMissingFrom answers the rows of rows that other does not hold, each row
// counted by its identity, so a reordering answers nothing.
func rowsMissingFrom[R keyedRow](rows, other []R) []R {
	held := map[string]int{}
	for _, row := range other {
		held[row.key()]++
	}
	var missing []R
	for _, row := range rows {
		if held[row.key()] > 0 {
			held[row.key()]--
			continue
		}
		missing = append(missing, row)
	}
	return missing
}

// lostDecisions answers the rows one page loses, each marked changed when an
// added row carries its Date.
func lostDecisions(side *pageSides[DecisionsSection]) (lost []LostDecision, added []DecisionRow) {
	lostRows := rowsMissingFrom(side.before.Rows, side.after.Rows)
	added = rowsMissingFrom(side.after.Rows, side.before.Rows)
	for _, row := range lostRows {
		changed := slices.ContainsFunc(added, func(candidate DecisionRow) bool { return candidate.Date == row.Date })
		lost = append(lost, LostDecision{Page: side.page, Row: row, Changed: changed})
	}
	return lost, added
}

// LostDecisions answers every decision row the parent holds that change
// changes or removes, over every page it carries. The commit package writes
// one Decision-changed: trailer per page it names.
func LostDecisions(change changecheck.Change) ([]LostDecision, error) {
	sides, err := carriedSections(change, ParseDecisions)
	if err != nil {
		return nil, err
	}
	var lost []LostDecision
	for i := range sides {
		pageLost, _ := lostDecisions(&sides[i])
		lost = append(lost, pageLost...)
	}
	return lost, nil
}

// ze point: documentation/directives/write-an-owner-decision-into-the-design-decisions-section-of-its-page
// judgeDecisionRows answers the refusal of a commit that adds a malformed
// decision row or a section shape problem its parent did not hold, adds a
// decision row on a non-design page (`docs/features/` or `docs/guide/`), adds
// a decision row alongside shipped source files not bound to that page, or
// changes or removes a row its parent holds without Thomas's admission:
// change.OwnerWords from his terminal, or an approved departure.
func judgeDecisionRows(change changecheck.Change) (string, error) {
	sides, err := carriedSections(change, ParseDecisions)
	if err != nil {
		return "", err
	}
	var malformed, unadmitted, misplaced, addedPages []string
	for i := range sides {
		side := &sides[i]
		for _, problem := range addedShapeProblems(side.before.Problems, side.after.Problems) {
			malformed = append(malformed, side.page+": the section "+problem.Text)
		}
		lost, added := lostDecisions(side)
		for _, row := range added {
			for _, problem := range JudgeDecisionRow(change.Root, row) {
				malformed = append(malformed, side.page+": "+problem.Text)
			}
		}
		if len(added) > 0 || (!side.before.Present() && side.after.Present()) {
			if isNotDecisionPage(side.page) {
				misplaced = append(misplaced, side.page+": adds a "+DecisionsHeading+" row outside "+architecturePagesTree)
			} else if len(added) > 0 {
				addedPages = append(addedPages, side.page)
			}
		}
		for _, decision := range lost {
			admitted, err := decisionAdmitted(change, decision)
			if err != nil {
				return "", err
			}
			if admitted {
				continue
			}
			unadmitted = append(unadmitted, lostText(decision))
		}
	}
	unbound, err := unboundDecisionSources(change, addedPages)
	if err != nil {
		return "", err
	}
	return decisionRefusal(malformed, unadmitted, misplaced, unbound), nil
}

// addedShapeProblems answers the shape problems the commit's side of a page
// holds (after) that its parent's side did not (before), each counted by its
// text.
func addedShapeProblems(before, after []SectionProblem) []SectionProblem {
	had := map[string]int{}
	for _, problem := range before {
		had[problem.Text]++
	}
	var added []SectionProblem
	for _, problem := range after {
		if had[problem.Text] > 0 {
			had[problem.Text]--
			continue
		}
		added = append(added, problem)
	}
	return added
}

// decisionAdmitted answers whether Thomas admitted the loss of one row: his
// words from the owner terminal admit every row the commit changes, and an
// approved departure admits the row it names.
func decisionAdmitted(change changecheck.Change, decision LostDecision) (bool, error) {
	if strings.TrimSpace(change.OwnerWords) != "" {
		return true, nil
	}
	approved, err := approvedDeparture(change.Root, decision.Page, decision.Row)
	if err != nil {
		return false, errors.Join(errors.New("the approval of a departure from "+decision.Page+" could not be read"), err)
	}
	return approved, nil
}

// lostText names one changed or removed row: the page, its date and its
// decision.
func lostText(decision LostDecision) string {
	verb := "removed"
	if decision.Changed {
		verb = "changed"
	}
	var tb textbuf.Buffer
	tb.Str(decision.Page).Str(": the decision of ").Str(decision.Row.Date).Str(" is ").Str(verb).
		Str(": ").Quoted(decision.Row.Decision)
	return tb.String()
}

// decisionRefusal renders the refusal, or "" when nothing is refused. Each
// kind of problem carries its why and its fix once.
func decisionRefusal(malformed, unadmitted, misplaced, unbound []string) string {
	var tb textbuf.Buffer
	for _, line := range malformed {
		tb.Str(line).Byte('\n')
	}
	if len(malformed) != 0 {
		tb.Str("  why: a decision row records what Thomas decided, and a row that does not resolve records nothing a reader can check\n").
			Str("  fix: correct each named row (").Str(pageFormat).Str("), then run ./le doc consistency\n")
	}
	for _, line := range misplaced {
		tb.Str(line).Byte('\n')
	}
	if len(misplaced) != 0 {
		tb.Str("  why: docs/features/ and docs/guide/ are not architecture design pages; the pre-edit hook and ./le spec design documents ignore their <!-- source: --> anchors, so a ruling written there does not bind specs or code\n").
			Str("  fix: move the ").Str(DecisionsHeading).Str(" row to the subsystem's design page under docs/architecture/ and bind each affected file with a // Design: header or a <!-- source: --> anchor there\n")
	}
	for _, line := range unbound {
		tb.Str(line).Byte('\n')
	}
	if len(unbound) != 0 {
		tb.Str("  why: a shipped Go or YANG file changed beside a new ").Str(DecisionsHeading).Str(" row is not protected against regression unless future edits and specs are forced to read that decision page\n").
			Str("  fix: add // Design: <decision-page> to each named Go file or anchor each named Go/YANG file with <!-- source: <path> -- ... --> on the docs/architecture/ decision page\n")
	}
	for _, line := range unadmitted {
		tb.Str(line).Byte('\n')
	}
	if len(unadmitted) != 0 {
		tb.Str("  why: a decision row holds what Thomas decided, and it changes only with him\n").
			Str("  fix: record the departure in the spec's ## Design documents and have Thomas approve it ").
			Str(`(./le spec design approve spec <spec-path> words "<what he said>"),` + "\n").
			Str(`       or, outside a spec, give Thomas this commit command with decision-change "<what he said>" to run from his terminal` + "\n")
	}
	return strings.TrimSuffix(tb.String(), "\n")
}
