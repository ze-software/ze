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
	"unicode"

	"github.com/ze-software/ze/internal/core/textbuf"
	docconsistency "github.com/ze-software/ze/internal/le/doc/consistency"
	"github.com/ze-software/ze/internal/le/doc/readrecord"
	"github.com/ze-software/ze/internal/le/rfc/graph"
	"github.com/ze-software/ze/internal/le/standards"
)

const (
	// checklistSection is the heading of the requirement checklist section in
	// normative standard summaries under standards/<publisher>/short/.
	checklistSection = "Compliance Checklist"
	// rfcPublisher identifies IETF RFC and Internet-Draft standards that
	// participate in internal/le/rfc/graph lineage.
	rfcPublisher = "rfc"
	// wholeHeading is the synthetic section heading citing an entire
	// plain-text standard file.
	wholeHeading = "Whole"
	// lineRangePrefix opens an explicit 1-based line-range section citation
	// ("lines S-E") on a plain-text standard file.
	lineRangePrefix = "lines "
	// utf8BOM is the UTF-8 byte order mark stripped from line 1 when comparing
	// tool transcripts against files on disk.
	utf8BOM = "\ufeff"
)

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
	problems = append(problems, missingStandards(root, spec, derived, rows)...)
	pages := pageCache{root: root, texts: map[string]pageText{}}
	missingDecisions, err := missingDecisionRows(spec, derived, rows, &pages)
	if err != nil {
		return nil, err
	}
	problems = append(problems, missingDecisions...)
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
// that page, so the author sees every decision row it owes. A page with no
// decision row owes no row: the table carries one only for a section the design
// relies on or departs from, which the derivation cannot know. A page the
// checkout does not hold is named too, since its header is what needs
// correcting. Decision rows on pages the table already names are checked by
// missingDecisionRows.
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
			missing = append(missing, formatDecisionBullet(decision))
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

// missingDecisionRows checks every derived decision row on pages that rows
// already names (skipping missing pages, which missingRows reports) and reports
// any decision row that has no uniquely matching agrees or departs verdict row.
func missingDecisionRows(spec specFile, derived derivation, rows []tableRow, pages *pageCache) ([]string, error) {
	hasRow := make(map[string]bool, len(rows))
	for _, row := range rows {
		hasRow[row.document] = true
	}
	missingPage := map[string]bool{}
	for _, page := range derived.Pages {
		if page.Missing {
			missingPage[page.Document] = true
		}
	}
	var missing []owedDecision
	for _, decision := range derived.Decisions {
		if !hasRow[decision.Document] {
			continue
		}
		if missingPage[decision.Document] {
			continue
		}
		page, err := pages.page(decision.Document)
		if err != nil {
			return nil, err
		}
		decRow := findDecisionRow(page.decisions, decision)
		if decisionCovered(decision, decRow, rows, page.decisions) {
			continue
		}
		missing = append(missing, decision)
	}
	if len(missing) == 0 {
		return nil, nil
	}
	lines := make([]string, 0, len(missing)+3)
	lines = append(lines, spec.name()+": ## "+documentsHeading+" is missing a verdict for "+
		itoaDecisions(len(missing))+" on pages it already names")
	for _, decision := range missing {
		lines = append(lines, formatDecisionBullet(decision))
	}
	lines = append(lines,
		"  why: every decision row on a derived design page owes an agrees or departs verdict in ## "+documentsHeading+
			" that identifies it uniquely, so no decision of Thomas's is passed over",
		"  fix: add an agrees row citing a unique span of its Decision or It forbids cell, "+
			"or a departs row quoting its Decision cell whole; "+listCommand(spec),
	)
	return lines, nil
}

// findDecisionRow locates the parsed DecisionRow on a page matching target,
// first by line number, then by normalized Decision and Date, falling back to
// target's own Decision and Date.
func findDecisionRow(decisions []docconsistency.DecisionRow, target owedDecision) docconsistency.DecisionRow {
	for _, decision := range decisions {
		if decision.Line == target.Line {
			return decision
		}
	}
	wantDecision := normalized(target.Decision)
	for _, decision := range decisions {
		if normalized(decision.Decision) == wantDecision && decision.Date == target.Date {
			return decision
		}
	}
	return docconsistency.DecisionRow{Decision: target.Decision, Date: target.Date}
}

// decisionCovered reports whether rows contains an agrees or departs row on
// decision's page and Design decisions section that uniquely covers decRow.
func decisionCovered(decision owedDecision, decRow docconsistency.DecisionRow, rows []tableRow, pageDecisions []docconsistency.DecisionRow) bool {
	for _, row := range rows {
		if row.document != decision.Document {
			continue
		}
		if row.section != decisionsSection {
			continue
		}
		if row.verdict == verdictDeparts {
			if departsDecisionMatches(row.statement, decision.Decision) {
				return true
			}
			continue
		}
		if row.verdict != verdictAgrees {
			continue
		}
		quote := normalized(unquoted(row.statement))
		matched := matchingDecisions(pageDecisions, quote)
		if len(matched) == 1 && sameDecisionRow(matched[0], decRow) {
			return true
		}
	}
	return false
}

// departsDecisionMatches reports whether statement quotes decision whole,
// blanks compared as one, with or without one surrounding pair of quotes.
func departsDecisionMatches(statement, decision string) bool {
	want := normalized(decision)
	if want == "" {
		return false
	}
	if normalized(unquoted(statement)) == want {
		return true
	}
	return normalized(statement) == want
}

// sameDecisionRow reports whether a and b identify the same decision row on a
// page: by line number when both carry one, else by normalized Decision and
// Date.
func sameDecisionRow(a, b docconsistency.DecisionRow) bool {
	if a.Line != 0 && b.Line != 0 {
		return a.Line == b.Line
	}
	return normalized(a.Decision) == normalized(b.Decision) && a.Date == b.Date
}

// hasLetterOrDigit reports whether text contains at least one Unicode letter
// or digit, so punctuation-only placeholders like "-" never match a decision
// row.
func hasLetterOrDigit(text string) bool {
	for _, r := range text {
		if unicode.IsLetter(r) {
			return true
		}
		if unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

// decisionRowExactMatches reports whether quote, already normalized, contains
// at least one letter or digit and equals row's Decision cell or its non-empty
// It forbids cell whole.
func decisionRowExactMatches(row docconsistency.DecisionRow, quote string) bool {
	if !hasLetterOrDigit(quote) {
		return false
	}
	if normalized(row.Decision) == quote {
		return true
	}
	if row.Forbids == "" {
		return false
	}
	return normalized(row.Forbids) == quote
}

// decisionRowMatches reports whether quote, already normalized, contains at
// least one letter or digit and appears in row's Decision cell or its
// non-empty It forbids cell.
func decisionRowMatches(row docconsistency.DecisionRow, quote string) bool {
	if !hasLetterOrDigit(quote) {
		return false
	}
	if strings.Contains(normalized(row.Decision), quote) {
		return true
	}
	if row.Forbids == "" {
		return false
	}
	return strings.Contains(normalized(row.Forbids), quote)
}

// matchingDecisions answers the decision rows of decisions that quote
// identifies: if any row matches quote as an exact Decision or It forbids cell,
// only those exact-matching rows are returned (so quoting a short decision
// whole is unambiguous even when another decision embeds its text); otherwise
// every row whose Decision or It forbids cell contains quote is returned.
func matchingDecisions(decisions []docconsistency.DecisionRow, quote string) []docconsistency.DecisionRow {
	var exact []docconsistency.DecisionRow
	for _, decision := range decisions {
		if decisionRowExactMatches(decision, quote) {
			exact = append(exact, decision)
		}
	}
	if len(exact) > 0 {
		return exact
	}
	var partial []docconsistency.DecisionRow
	for _, decision := range decisions {
		if decisionRowMatches(decision, quote) {
			partial = append(partial, decision)
		}
	}
	return partial
}

// formatDecisionBullet formats one owed decision row as a bullet line for a
// missing-rows problem.
func formatDecisionBullet(decision owedDecision) string {
	return "  - " + decision.Document + ", " + decisionsSection + ", decision of " + decision.Date +
		": \"" + decision.Decision + "\""
}

// itoaPages spells a page count.
func itoaPages(count int) string {
	if count == 1 {
		return "1 page"
	}
	return strconv.Itoa(count) + " pages"
}

// standardRef identifies one normative standard by publisher and stem.
type standardRef struct {
	publisher string
	stem      string
}

// isBindingVerdict reports whether verdict binds the spec to a cited
// requirement or section (agrees or departs, never silent).
func isBindingVerdict(verdict string) bool {
	switch verdict {
	case verdictAgrees, verdictDeparts:
		return true
	default:
		return false
	}
}

// rowStandardRef resolves a Design documents row's document path to its
// normative (publisher, stem) identity when it names a contract summary or
// tracked full standard text.
func rowStandardRef(document string) (standardRef, bool) {
	if pub, stem, ok := standards.ContractStem(document); ok {
		return standardRef{publisher: pub, stem: stem}, true
	}
	if pub, stem, ok := standards.FullTextStem(document); ok {
		return standardRef{publisher: pub, stem: stem}, true
	}
	return standardRef{}, false
}

// requiresStandardFloor reports whether a spec with scopes owes at least one
// governing-standard row when derived.Standards is non-empty: omitted scope or
// any scope outside strictly cli/tooling/docs (such as protocol, config, or
// plugin) owes the floor.
func requiresStandardFloor(scopes []string) bool {
	if len(scopes) == 0 {
		return true
	}
	for _, scope := range scopes {
		switch scope {
		case "cli", "tooling", "docs":
			continue
		default:
			return true
		}
	}
	return false
}

// transitiveObsoleters answers every corpus RFC stem that transitively
// obsoletes stem through KindObsoletes edges in g, bounded by a visited set.
func transitiveObsoleters(g *graph.Graph, stem string) []string {
	if g == nil {
		return nil
	}
	visited := map[string]bool{stem: true}
	queue := []string{stem}
	var out []string
	for head := 0; head < len(queue); head++ {
		for _, obsoleter := range g.Obsoleters(queue[head]) {
			if visited[obsoleter] {
				continue
			}
			visited[obsoleter] = true
			queue = append(queue, obsoleter)
			out = append(out, obsoleter)
		}
	}
	slices.Sort(out)
	return out
}

// missingStandards enforces the governing-standard Floor and Cited-Standard
// Lineage Closure rules over rows:
//  1. Floor: when derived.Standards is non-empty and the spec's Scope is not
//     strictly cli/tooling/docs, rows must contain at least one agrees or
//     departs row matching a derived standard (summary or full text).
//  2. Cited-Standard Lineage Closure: for every agrees or departs row resolving
//     to an RFC stem X, every corpus obsoletes successor of X in
//     derived.lineage must also carry an agrees or departs row.
func missingStandards(root string, spec specFile, derived derivation, rows []tableRow) []string {
	cited := map[standardRef]bool{}
	var citedRFCs []string
	for _, row := range rows {
		if !isBindingVerdict(row.verdict) {
			continue
		}
		ref, ok := rowStandardRef(row.document)
		if !ok {
			continue
		}
		cited[ref] = true
		if ref.publisher == rfcPublisher && !slices.Contains(citedRFCs, ref.stem) {
			citedRFCs = append(citedRFCs, ref.stem)
		}
	}
	var problems []string
	if len(derived.Standards) > 0 && requiresStandardFloor(spec.scopeValues()) {
		hasDerivedCitation := false
		for _, std := range derived.Standards {
			if cited[standardRef{publisher: std.Publisher, stem: std.Stem}] {
				hasDerivedCitation = true
				break
			}
		}
		if !hasDerivedCitation {
			var head textbuf.Buffer
			head.Str(spec.name()).Str(": ## ").Str(documentsHeading).
				Str(" cites no derived governing standard (").Str(itoaStandards(len(derived.Standards))).
				Str(" derived for this spec)")
			problems = append(problems, head.String())
			for _, std := range derived.Standards {
				problems = append(problems, formatStandardBullet(std))
			}
			var fix textbuf.Buffer
			fix.Str("  fix: add an agrees or departs row citing a derived standard's summary or full text; ").
				Str(listCommand(spec))
			problems = append(problems,
				"  why: a spec whose declared subsystems carry governing standards must account for at least one derived standard with agrees or departs, never silent",
				fix.String(),
			)
		}
	}
	for _, stem := range citedRFCs {
		obsoleters := transitiveObsoleters(derived.lineage, stem)
		var missing []string
		for _, obsoleter := range obsoleters {
			if cited[standardRef{publisher: rfcPublisher, stem: obsoleter}] {
				continue
			}
			missing = append(missing, formatObsoleterName(root, obsoleter))
		}
		if len(missing) == 0 {
			continue
		}
		var tb textbuf.Buffer
		tb.Str(spec.name()).Str(": ## ").Str(documentsHeading).Str(" cites obsoleted standard ").Str(stem).
			Str(" without accounting for its replacement ").Join(missing, ", ")
		problems = append(problems, tb.String())
		tb.Reset().Str("  fix: add an agrees or departs row citing each replacement standard (").
			Join(missing, ", ").Str("); ").Str(listCommand(spec))
		problems = append(problems,
			"  why: citing an obsoleted RFC without accounting for its obsoleting replacement risks designing against superseded behavior",
			tb.String(),
		)
	}
	return problems
}

func formatStandardBullet(std owedStandard) string {
	var tb textbuf.Buffer
	tb.Str("  - ").Str(std.Stem).Str(" [").Str(std.Relation).Byte(']')
	if std.Summary != "" {
		tb.Str(" summary=").Str(std.Summary)
	}
	if std.FullText != "" {
		tb.Str(" full-text=").Str(std.FullText)
	}
	if len(std.DerivedFrom) > 0 {
		tb.Str("  (").Join(std.DerivedFrom, "; ").Byte(')')
	}
	return tb.String()
}

func formatObsoleterName(root, stem string) string {
	summary, fullText := standards.ResolvePaths(root, rfcPublisher, stem)
	var tb textbuf.Buffer
	tb.Str(stem)
	if summary != "" {
		tb.Str(" (").Str(summary).Byte(')')
		return tb.String()
	}
	if fullText != "" {
		tb.Str(" (").Str(fullText).Byte(')')
		return tb.String()
	}
	return tb.String()
}

func itoaStandards(count int) string {
	if count == 1 {
		return "1 governing standard"
	}
	var tb textbuf.Buffer
	return tb.Int(int64(count)).Str(" governing standards").String()
}

// itoaDecisions spells a decision row count.
func itoaDecisions(count int) string {
	if count == 1 {
		return "1 decision row"
	}
	return strconv.Itoa(count) + " decision rows"
}

// pageText is one page as read for the check: its sections and the rows of
// its Facts and Design decisions sections (or plain-text standard sections for
// tracked full-text standards), or that the checkout does not hold it.
type pageText struct {
	missing        bool
	isTextStandard bool
	rawText        string
	sections       []readrecord.Section
	facts          []docconsistency.FactRow
	decisions      []docconsistency.DecisionRow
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
	if standards.IsStandardsFullText(document) {
		c.texts[document] = pageText{
			isTextStandard: true,
			rawText:        text,
			sections:       readrecord.TextSections(text),
		}
		return c.texts[document], nil
	}
	c.texts[document] = pageText{
		rawText:   text,
		sections:  readrecord.Sections(text),
		facts:     docconsistency.ParseFacts(text).Rows,
		decisions: docconsistency.ParseDecisions(text).Rows,
	}
	return c.texts[document], nil
}

// resolvePageSection resolves heading against page: Markdown headings for
// Markdown documents, and numbered RFC/draft sections, "Whole", or explicit
// "lines S-E" ranges for tracked plain-text standards.
func resolvePageSection(page pageText, heading string) (readrecord.Section, bool) {
	if !page.isTextStandard {
		return readrecord.Find(page.sections, heading)
	}
	if section, ok := readrecord.FindTextSection(page.sections, heading); ok {
		return section, true
	}
	if strings.EqualFold(strings.TrimSpace(heading), wholeHeading) {
		whole := readrecord.WholeSection(page.rawText)
		if whole.Start == 0 {
			return readrecord.Section{}, false
		}
		return whole, true
	}
	if start, through, ok := parseLineRangeHeading(heading); ok {
		return readrecord.LineRangeSection(page.rawText, start, through)
	}
	return readrecord.Section{}, false
}

// parseLineRangeHeading parses a case-insensitive "lines S-E" section selector
// into 1-based inclusive line bounds.
func parseLineRangeHeading(heading string) (start, through int, ok bool) {
	trimmed := strings.TrimSpace(heading)
	if len(trimmed) < len(lineRangePrefix) {
		return 0, 0, false
	}
	if !strings.EqualFold(trimmed[:len(lineRangePrefix)], lineRangePrefix) {
		return 0, 0, false
	}
	rest := strings.TrimSpace(trimmed[len(lineRangePrefix):])
	firstRaw, lastRaw, hasDash := strings.Cut(rest, "-")
	if !hasDash {
		return 0, 0, false
	}
	first, err := strconv.Atoi(strings.TrimSpace(firstRaw))
	if err != nil {
		return 0, 0, false
	}
	last, err := strconv.Atoi(strings.TrimSpace(lastRaw))
	if err != nil {
		return 0, 0, false
	}
	if first < 1 {
		return 0, 0, false
	}
	if last < first {
		return 0, 0, false
	}
	return first, last, true
}

// splitDiskLines splits text into lines normalized like readrecord.pageLines:
// leading UTF-8 BOM stripped, trailing final-newline element dropped, and
// trailing carriage returns trimmed.
func splitDiskLines(text string) []string {
	text = strings.TrimPrefix(text, utf8BOM)
	lines := strings.Split(text, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	for index, line := range lines {
		lines[index] = strings.TrimRight(line, "\r")
	}
	return lines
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
	section, found := resolvePageSection(page, row.section)
	if !found {
		problems = append(problems, where+": "+row.document+" holds no section "+quoted(row.section)+
			"; fix: name the heading of the section the binding statement is quoted from")
	}
	switch row.verdict {
	case verdictAgrees:
		stmtProblems := statementProblems(where, row, page, section, found)
		problems = append(problems, stmtProblems...)
		if found {
			if len(stmtProblems) == 0 {
				problems = append(problems, agreedDecisionProblems(where, row, page)...)
			}
		}
	case verdictDeparts:
		problems = append(problems, statementProblems(where, row, page, section, found)...)
		if row.section == factsSection {
			problems = append(problems, where+": a fact row cannot depart, since a design corrects a wrong fact rather than "+
				"departing from it; fix: give agrees, or correct the fact on "+row.document+" with the new evidence")
		}
		problems = append(problems, departedDecisionProblems(where, row, page)...)
	case verdictSilent:
		problems = append(problems, silentProblems(where, derived, row)...)
	}
	return append(problems, contractProblems(where, row, page)...), nil
}

// agreedDecisionProblems judges an agrees row on a Design decisions section
// whose binding statement is already a verbatim span of that section: the quote
// must match exactly one decision row of the page, so the table identifies
// which decision row the verdict stands against.
func agreedDecisionProblems(where string, row tableRow, page pageText) []string {
	// refuse-by-default: guards judgeRow -- an agrees row on any other section quotes a span, which quoteProblems judges
	if row.section != decisionsSection {
		return nil
	}
	quote := normalized(unquoted(row.statement))
	matches := len(matchingDecisions(page.decisions, quote))
	if matches == 0 {
		return []string{where + ": the agrees row cites no decision row of " + row.document +
			"; fix: cite a span of the Decision or It forbids cell of the decision row it stands against"}
	}
	if matches > 1 {
		return []string{where + ": the agrees row matches " + strconv.Itoa(matches) + " decision rows of " + row.document +
			", so it does not identify which one; fix: cite a longer span that appears in only the decision row it stands against"}
	}
	return nil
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
	for _, decision := range page.decisions {
		if departsDecisionMatches(row.statement, decision.Decision) {
			return nil
		}
	}
	return []string{where + ": the departs row does not quote a Decision cell of " + row.document + " whole, " +
		"so Thomas's approval of it could not be matched to the decision row when that row changes; " +
		"fix: quote the Decision cell of the row the design departs from, whole, as the page writes it"}
}

// statementProblems judges the binding statement of an agrees or departs row:
// a fact row quotes one Fact cell whole, every other row a verbatim span of
// its section. For a Design decisions row, judgeRow also checks that an agrees
// quote matches one decision row uniquely and that a departs quote holds the
// Decision cell whole.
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

// contractProblems judges a row on a normative summary under
// standards/<publisher>/short/*.md or a tracked full standard text under
// standards/*/full/*.txt or standards/rfc/drafts/*.txt: neither can be silent,
// and a contract summary carrying checklist requirements requires its binding
// statement to open with `[<PREFIX>-`.
func contractProblems(where string, row tableRow, page pageText) []string {
	if _, _, isFullText := standards.FullTextStem(row.document); isFullText {
		if row.verdict == verdictSilent {
			var tb textbuf.Buffer
			return []string{tb.Str(where).
				Str(": a standard row cannot be silent, since it cites a standard Ze must obey; fix: give agrees or departs").
				String()}
		}
		return nil
	}
	_, stem, isSummary := standards.ContractStem(row.document)
	// refuse-by-default: guards judgeRow -- a row on a page outside normative standards/ summaries and full texts cites no contract requirement
	if !isSummary {
		return nil
	}
	var problems []string
	if row.verdict == verdictSilent {
		var tb textbuf.Buffer
		problems = append(problems, tb.Str(where).
			Str(": a contract row cannot be silent, since it cites a requirement Ze must obey; fix: give agrees or departs").
			String())
	}
	var openBuf textbuf.Buffer
	opening := openBuf.Byte('[').Str(standards.RequirementPrefix(stem)).Byte('-').String()
	if requiresRequirementID(row.section, page, opening) {
		if !strings.HasPrefix(strings.TrimSpace(unquoted(row.statement)), opening) {
			var tb textbuf.Buffer
			problems = append(problems, tb.Str(where).
				Str(": the binding statement does not open with a requirement id ").Str(opening).
				Str("...]; fix: quote the checklist line of ").Str(row.document).Str(" from its id on").String())
		}
	}
	return problems
}

// requiresRequirementID reports whether a citation on a contract summary must
// open with `[<PREFIX>-`: when naming Compliance Checklist, when the summary
// holds a ## Compliance Checklist section, or when the summary carries
// `[<PREFIX>-` checklist rows under another heading.
func requiresRequirementID(section string, page pageText, opening string) bool {
	if section == checklistSection {
		return true
	}
	if _, hasChecklist := readrecord.Find(page.sections, checklistSection); hasChecklist {
		return true
	}
	return strings.Contains(page.rawText, opening)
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
