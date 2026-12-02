// Design: docs/contributing/spec-workflow.md -- the spec's Design documents and Design presentation sections
// Related: documents.go -- the rows the check holds the table to
// Related: judge.go -- the judge approval the check owes
//
// check.go judges a spec's ## Design documents against the derivation and its
// ## Design presentation against the subsections it owes
// (spec-design-needs-owner-approval, AC-14). It
// judges completeness and form only: whether a verdict is true is the judge's
// and Thomas's to say.
package specdesign

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	docconsistency "github.com/ze-software/ze/internal/le/doc/consistency"
	"github.com/ze-software/ze/internal/le/doc/readrecord"
)

// requirementPrefix answers the id prefix of the requirements of the summary
// stem. It is a copy of rfc.Prefix, which owns the rule: this package cannot
// import internal/le/rfc, whose spec/roadmap import closes a cycle through
// internal/le/spec in spec/roadmap's tests. TestDesignCheckContractRows
// compares the two.
func requirementPrefix(stem string) string { return strings.ToUpper(stem) }

// contractSummaries is the tree of the requirement summaries: RFCs, drafts
// and the contracts other people wrote that Ze obeys.
const contractSummaries = "standards/rfc/short/"

// presentationSubsections are the subsections ## Design presentation owes,
// each with content.
var presentationSubsections = []string{
	"What changes", "Before and after", "Alternatives set aside", "Documents departed from", choicesHeading,
}

// departedHeading is the subsection that names every page a departs row
// departs from.
const departedHeading = "Documents departed from"

// checkAnswer is the answer of `le spec design check`.
type checkAnswer struct {
	Spec     string   `json:"spec"`
	Status   string   `json:"status"`
	Problems []string `json:"problems,omitempty"`
}

// readyToPresent is the status of a spec that owes nothing.
const readyToPresent = "ready to present"

// Text renders the check for a person: one line per problem, then the command
// that lists the owed rows.
func (a checkAnswer) Text() string {
	var tb textbuf.Buffer
	if len(a.Problems) == 0 {
		return tb.Str(a.Spec).Str(": ").Str(readyToPresent).Byte('\n').String()
	}
	for _, problem := range a.Problems {
		tb.Str(problem).Byte('\n')
	}
	return tb.String()
}

// listCommand is the last line of every failing check.
func listCommand(spec specFile) string {
	return "run ./le spec design documents spec " + spec.relative + " to list the owed rows"
}

// judgeStep says whether a judgment asks for the judge's approval: the judge
// itself runs the check without it, since its record is what it writes.
type judgeStep int

const (
	judgeStepUnspecified judgeStep = iota
	judgeStepOwed
	judgeStepBeingTaken
)

// checkSpec answers every problem of spec against derived, in the table's
// order, then the presentation's, then the judge's. It answers an error only
// when a page or a record cannot be read, never a pass.
func checkSpec(root string, spec specFile, derived derivation, step judgeStep) ([]string, error) {
	var problems []string
	rows, shape, found := spec.documentsTable()
	if !found {
		problems = append(problems, spec.name()+": has no ## "+documentsHeading+" section; fix: add it after ## Existing Mechanisms "+
			"(plan/templates/TEMPLATE.md) with a row for each page below")
	}
	problems = append(problems, shape...)
	problems = append(problems, missingRows(spec, derived, rows)...)
	pages := pageCache{root: root, texts: map[string]pageText{}}
	for _, row := range rows {
		rowProblems, err := judgeRow(spec, derived, row, &pages)
		if err != nil {
			return nil, err
		}
		problems = append(problems, rowProblems...)
	}
	unverified, err := unverifiedCitations(rows, &pages)
	if err != nil {
		return nil, err
	}
	problems = append(problems, presentationProblems(spec, rows, unverified)...)
	if step == judgeStepOwed {
		judgeProblem, err := judgeApprovalProblem(root, spec)
		if err != nil {
			return nil, err
		}
		if judgeProblem != "" {
			problems = append(problems, judgeProblem)
		}
	}
	return problems, nil
}

// missingRows names each derived page that carries a decision row and that the
// table gives no row, and under it each decision row the derivation lists on
// that page, so the author sees what the judge will read the verdicts against.
// A page with no decision row owes no row: the table carries one only for a
// section the design relies on or departs from, which the derivation cannot
// know. A page the checkout does not hold is named too, since its header is
// what needs correcting. It does not match rows to the decision rows of a page
// that has a row: the design judge reads each page's Design decisions section
// once and holds every decision row on it to a verdict, so the check asks only
// for a row on every page that carries one.
func missingRows(spec specFile, derived derivation, rows []tableRow) []string {
	var missing []string
	pages := 0
	for _, page := range derived.Pages {
		if slices.ContainsFunc(rows, func(row tableRow) bool { return row.document == page.Document }) {
			continue
		}
		if !page.needsRow() {
			continue
		}
		pages++
		line := "  - " + page.Document + "  (" + strings.Join(page.DerivedFrom, "; ") + ")"
		if page.Missing {
			line += ": the page does not exist; fix: correct the header that names it"
		}
		missing = append(missing, line)
		for _, decision := range derived.Decisions {
			if decision.Document != page.Document {
				continue
			}
			missing = append(missing, "  - "+decision.Document+", "+decisionsSection+", decision of "+decision.Date+
				": \""+decision.Decision+"\"")
		}
	}
	if pages == 0 {
		return nil
	}
	head := spec.name() + ": ## " + documentsHeading + " is missing a row for " + itoaPages(pages) +
		" its subsystems or files owe"
	tail := []string{
		"  why: a spec never departs from a decision of Thomas's without a discussion with him, " +
			"so it gives a verdict on each decision row of every design page derived from the subsystems or files it changes, " +
			"which the design judge reads it against",
		"  fix: add a row with a verdict for each decision row listed under its page; " + listCommand(spec),
	}
	return append(append([]string{head}, missing...), tail...)
}

// itoaPages spells a page count.
func itoaPages(count int) string {
	if count == 1 {
		return "1 page"
	}
	return strconv.Itoa(count) + " pages"
}

// pageText is one page as read for the check: its sections and the rows of
// its Facts and Design decisions sections, or that the checkout does not hold
// it.
type pageText struct {
	missing   bool
	sections  []readrecord.Section
	facts     []docconsistency.FactRow
	decisions []docconsistency.DecisionRow
}

// pageCache reads each page a row names once.
type pageCache struct {
	root  string
	texts map[string]pageText
}

// page answers document as the checkout holds it.
func (c *pageCache) page(document string) (pageText, error) {
	if cached, found := c.texts[document]; found {
		return cached, nil
	}
	body, err := os.ReadFile(filepath.Join(c.root, filepath.FromSlash(document))) //nolint:gosec // a checkout-relative page a row names
	if errors.Is(err, os.ErrNotExist) {
		c.texts[document] = pageText{missing: true}
		return c.texts[document], nil
	}
	if err != nil {
		return pageText{}, errors.New("read " + document + ": " + err.Error())
	}
	text := string(body)
	c.texts[document] = pageText{
		sections: readrecord.Sections(text), facts: docconsistency.ParseFacts(text).Rows,
		decisions: docconsistency.ParseDecisions(text).Rows,
	}
	return c.texts[document], nil
}

// judgeRow answers what is wrong with one table row: its verdict word, the
// page and section it names, its quote, a silent verdict the row may not
// give, a fact row's verdict, and a contract row's requirement id.
func judgeRow(spec specFile, derived derivation, row tableRow, pages *pageCache) ([]string, error) {
	var problems []string
	where := spec.name() + ": " + row.where()
	if !slices.Contains([]string{verdictAgrees, verdictDeparts, verdictSilent}, row.verdict) {
		problems = append(problems, where+": the verdict "+quoted(row.verdict)+" is none of agrees, departs, silent; fix: give one of the three")
	}
	page, err := pages.page(row.document)
	if err != nil {
		return nil, err
	}
	if page.missing {
		return append(problems, where+": "+row.document+" does not exist; fix: name the page by its path from the repository root"), nil
	}
	section, found := readrecord.Find(page.sections, row.section)
	if !found {
		problems = append(problems, where+": "+row.document+" holds no section "+quoted(row.section)+
			"; fix: name the heading of the section the binding statement is quoted from")
	}
	switch row.verdict {
	case verdictAgrees, verdictDeparts:
		problems = append(problems, statementProblems(where, row, page, section, found)...)
	case verdictSilent:
		problems = append(problems, silentProblems(where, derived, row)...)
	}
	if row.verdict == verdictDeparts {
		if row.section == factsSection {
			problems = append(problems, where+": a fact row cannot depart, since a design corrects a wrong fact rather than "+
				"departing from it; fix: give agrees, or correct the fact on "+row.document+" with the new evidence")
		}
		problems = append(problems, departedDecisionProblems(where, row, page)...)
	}
	return append(problems, contractProblems(where, row)...), nil
}

// departedDecisionProblems judges a departs row on a Design decisions
// section: its Binding statement quotes the Decision cell of one decision row
// of the page whole. Thomas's approval records the departure by that
// statement, and the gate that lets a decision row change (doc consistency's
// decision-row check, through DepartureApproved) finds the approval only by a
// statement that holds the row's whole Decision cell, so a departure cited by a
// few words would be approved and then refuse the very change it approved.
func departedDecisionProblems(where string, row tableRow, page pageText) []string {
	// refuse-by-default: guards judgeRow -- a departure from any other section quotes a span, which quoteProblems judges
	if row.section != decisionsSection {
		return nil
	}
	departure := Departure{Page: row.document, Section: row.section, Statement: row.statement}
	for _, decision := range page.decisions {
		if departure.names(row.document, decision.Decision) {
			return nil
		}
	}
	return []string{where + ": the departs row does not quote a Decision cell of " + row.document + " whole, " +
		"so Thomas's approval of it could not be matched to the decision row when that row changes; " +
		"fix: quote the Decision cell of the row the design departs from, whole, as the page writes it"}
}

// statementProblems judges the binding statement of an agrees or departs row:
// a fact row quotes one Fact cell whole, every other row a verbatim span of
// its section. A row on a Design decisions section cites its decision row by a
// few of the row's words, a span of the section like any other; which row the
// words name is the judge's to check, not this one's.
func statementProblems(where string, row tableRow, page pageText, section readrecord.Section, found bool) []string {
	if row.section == factsSection {
		return factCellProblems(where, row, page.facts, found)
	}
	return quoteProblems(where, row, section, found)
}

// factCellProblems judges a fact row's binding statement: the Fact cell of one
// row of the page's Facts section, whole, blanks compared as one. A part of a
// cell is refused, so a corrected fact fails every spec that cites it.
func factCellProblems(where string, row tableRow, facts []docconsistency.FactRow, found bool) []string {
	if normalized(unquoted(row.statement)) == "" {
		return []string{where + ": the " + row.verdict + " row quotes nothing; fix: quote the Fact cell the design relies on, whole"}
	}
	if !found {
		return nil
	}
	if _, cited := findFact(row, facts); cited {
		return nil
	}
	return []string{where + ": the binding statement is not one Fact cell of " + row.document +
		"; fix: quote the Fact cell of one row of its ## Facts, whole, as the page writes it"}
}

// findFact answers the fact row whose Fact cell row's binding statement is,
// blanks compared as one.
func findFact(row tableRow, facts []docconsistency.FactRow) (docconsistency.FactRow, bool) {
	quote := normalized(unquoted(row.statement))
	for _, fact := range facts {
		if normalized(fact.Fact) == quote {
			return fact, true
		}
	}
	return docconsistency.FactRow{}, false
}

// contractProblems judges a row on a requirement summary under standards/rfc/short/: it
// cannot be silent, and its binding statement is the checklist line from the
// requirement id on, so it opens with `[<PREFIX>-`.
func contractProblems(where string, row tableRow) []string {
	stem, isSummary := contractStem(row.document)
	// refuse-by-default: guards judgeRow -- a row on a page outside standards/rfc/short/ cites no requirement, so it owes no id
	if !isSummary {
		return nil
	}
	var problems []string
	if row.verdict == verdictSilent {
		problems = append(problems, where+": a contract row cannot be silent, since it cites a requirement Ze must obey; "+
			"fix: give agrees or departs")
	}
	opening := "[" + requirementPrefix(stem) + "-"
	if !strings.HasPrefix(strings.TrimSpace(unquoted(row.statement)), opening) {
		problems = append(problems, where+": the binding statement does not open with a requirement id "+opening+"...]; "+
			"fix: quote the checklist line of "+row.document+" from its id on")
	}
	return problems
}

// contractStem answers the summary stem of a document under standards/rfc/short/.
func contractStem(document string) (string, bool) {
	name, isUnder := strings.CutPrefix(document, contractSummaries)
	if !isUnder {
		return "", false
	}
	return strings.CutSuffix(name, ".md")
}

// unverifiedCitation is a fact row the table cites whose Status is not
// verified, with the table row that cites it.
type unverifiedCitation struct {
	row  tableRow
	fact docconsistency.FactRow
}

// unverifiedCitations answers every cited fact whose Status is not
// `verified: <how>`. A malformed Status counts as unverified: nothing says it
// was checked.
func unverifiedCitations(rows []tableRow, pages *pageCache) ([]unverifiedCitation, error) {
	var unverified []unverifiedCitation
	for _, row := range rows {
		if row.section != factsSection {
			continue
		}
		page, err := pages.page(row.document)
		if err != nil {
			return nil, err
		}
		fact, cited := findFact(row, page.facts)
		if !cited {
			continue
		}
		if fact.Verification() == docconsistency.FactVerified {
			continue
		}
		unverified = append(unverified, unverifiedCitation{row: row, fact: fact})
	}
	return unverified, nil
}

// quoteProblems judges the binding statement of an agrees or departs row: a
// verbatim span of the section it names, blanks compared as one.
func quoteProblems(where string, row tableRow, section readrecord.Section, found bool) []string {
	quote := normalized(unquoted(row.statement))
	if quote == "" {
		return []string{where + ": the " + row.verdict + " row quotes nothing; fix: quote the sentence of the section the verdict stands against"}
	}
	if !found {
		return nil
	}
	if strings.Contains(normalized(section.Text), quote) {
		return nil
	}
	return []string{where + ": the binding statement is not a verbatim span of " + row.document + ", " + row.section +
		"; fix: quote the section's own words"}
}

// silentProblems judges a silent row: it needs a reason, and neither a page
// the spec modifies nor a decision row may be silent.
func silentProblems(where string, derived derivation, row tableRow) []string {
	var problems []string
	if strings.TrimSpace(row.stands) == "" {
		problems = append(problems, where+": the silent row gives no reason; fix: say why the page says nothing on what the design changes")
	}
	if slices.Contains(derived.modified, row.document) {
		problems = append(problems, where+": the spec modifies "+row.document+", so it cannot be silent on it; fix: give agrees or departs")
	}
	if row.section == decisionsSection {
		problems = append(problems, where+": a decision row cannot be silent; fix: give agrees or departs")
	}
	if row.section == factsSection {
		problems = append(problems, where+": a fact row cannot be silent, since it names a fact the design relies on; "+
			"fix: give agrees, quoting the Fact cell")
	}
	return problems
}

// presentationProblems judges ## Design presentation: each owed subsection
// present with content, every departs page named under Documents departed
// from, and every unverified fact the table cites quoted under Choices for
// Thomas, since he decides whether the design may rest on it.
func presentationProblems(spec specFile, rows []tableRow, unverified []unverifiedCitation) []string {
	presentation, found := spec.section(presentationHeading)
	if !found {
		return []string{spec.name() + ": has no ## " + presentationHeading + " section; fix: add it before ## Implementation Steps " +
			"with the subsections " + strings.Join(presentationSubsections, ", ")}
	}
	var problems []string
	subsections := spec.subsections(presentation)
	for _, heading := range presentationSubsections {
		sub, present := readrecord.Find(subsections, heading)
		if !present {
			problems = append(problems, spec.name()+": ## "+presentationHeading+" has no ### "+heading+"; fix: write it")
			continue
		}
		if sub.End == sub.Start {
			problems = append(problems, spec.name()+": ### "+heading+" is empty; fix: write it")
		}
	}
	departed, _ := readrecord.Find(subsections, departedHeading)
	for _, row := range rows {
		if row.verdict != verdictDeparts {
			continue
		}
		if strings.Contains(departed.Text, row.document) {
			continue
		}
		problems = append(problems, spec.name()+": "+row.where()+" departs, and ### "+departedHeading+
			" does not name "+row.document+"; fix: present the departure there with its before and after")
	}
	choices, _ := readrecord.Find(subsections, choicesHeading)
	for index := range unverified {
		citation := &unverified[index]
		if strings.Contains(normalized(choices.Text), normalized(citation.fact.Fact)) {
			continue
		}
		problems = append(problems, spec.name()+": "+citation.row.where()+" cites a fact whose Status is "+
			quoted(citation.fact.Status)+", and ### "+choicesHeading+" does not quote it; fix: quote the fact there "+
			"with what settles it, so Thomas decides whether the design rests on it")
	}
	return problems
}

// normalized collapses every run of blanks to one space, so a quote wrapped
// across lines still matches.
func normalized(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

// unquoted removes one pair of double quotes around a binding statement.
func unquoted(statement string) string {
	trimmed := strings.TrimSpace(statement)
	for _, pair := range [][2]string{{"\"", "\""}, {"“", "”"}} {
		inner, opened := strings.CutPrefix(trimmed, pair[0])
		if !opened {
			continue
		}
		if closedInner, closed := strings.CutSuffix(inner, pair[1]); closed {
			return closedInner
		}
	}
	return trimmed
}

// quoted wraps a cell for a problem line.
func quoted(cell string) string { return "\"" + cell + "\"" }
