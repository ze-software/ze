// Design: docs/contributing/spec-workflow.md -- the independent design judge
// Related: approval.go -- the design digest the verdict is bound to
// Related: check.go -- the table the judge's verdict needs to pass
//
// judge.go records the independent judge's verdict on a spec's design, bound
// to the design digest, in tmp/spec-design/judged/<stem>.md
// (spec-design-needs-owner-approval, AC-15, AC-16,
// C-3). The judge is an agent that did not write the spec; the action refuses
// one with no agent identity, and one that has not read the section behind
// every agrees or departs row of the table and the Design decisions section of
// every derived page that carries a decision row. A silent row, and a page
// with no row, owe no read. The documents action lists those sections, with
// the reads that clear each, so the judge learns them before any verdict.
package specdesign

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/doc/doorindex"
	"github.com/ze-software/ze/internal/le/doc/readrecord"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	"github.com/ze-software/ze/internal/le/standards"
)

// updaterFullTextLinesMax bounds the front-matter line window an independent
// judge reads when a derived updater standard has only a full .txt file and no
// short/*.md summary.
const updaterFullTextLinesMax = 200

// recordsDir holds every record of this area, untracked, written only by
// `le spec design`.
const recordsDir = "tmp/spec-design"

// judgedDir holds one judge record per spec.
const judgedDir = recordsDir + "/judged"

// The two verdicts a judge records.
const (
	judgeApprove = "approve"
	judgeRefuse  = "refuse"
)

// judgment is one judge record.
type judgment struct {
	Spec     string `json:"spec"`
	Digest   string `json:"digest"`
	Verdict  string `json:"verdict"`
	Sentence string `json:"sentence"`
	Judge    string `json:"judge"`
	Date     string `json:"date"`
}

// judgmentFields are the record's lines, in order, each `<field>: <value>`.
var judgmentFields = []string{"Spec", "Digest", "Verdict", "Sentence", "Judge", "Date"}

// judgedPath is the judge record of stem, from the checkout root.
func judgedPath(root, stem string) string {
	return filepath.Join(root, filepath.FromSlash(judgedDir), stem+".md")
}

// values answers the record's fields in judgmentFields order.
func (j judgment) values() []string {
	return []string{j.Spec, j.Digest, j.Verdict, j.Sentence, j.Judge, j.Date}
}

// readJudgment answers the judge record of stem. A record that does not exist
// answers found false; one that cannot be read or parsed is an error naming
// the file, never an absent record, since an unreadable approval must not
// pass for none and send the spec back silently.
func readJudgment(root, stem string) (record judgment, found bool, err error) {
	file := judgedPath(root, stem)
	body, err := os.ReadFile(file) //nolint:gosec // the record of a validated stem under tmp/spec-design
	if errors.Is(err, os.ErrNotExist) {
		return judgment{}, false, nil
	}
	if err != nil {
		return judgment{}, false, fmt.Errorf("read the judge record %s: %w", file, err)
	}
	fields := map[string]string{}
	scanner := bufio.NewScanner(strings.NewReader(string(body)))
	for scanner.Scan() {
		name, value, ok := strings.Cut(scanner.Text(), ": ")
		if !ok {
			continue
		}
		fields[name] = value
	}
	for _, name := range judgmentFields {
		if fields[name] == "" {
			return judgment{}, false, errors.New("the judge record " + file + " carries no " + name +
				" line; fix: have ze-design-judge judge the spec again")
		}
	}
	record = judgment{Spec: fields["Spec"], Digest: fields["Digest"], Verdict: fields["Verdict"],
		Sentence: fields["Sentence"], Judge: fields["Judge"], Date: fields["Date"]}
	return record, true, nil
}

// writeJudgment replaces the judge record of stem atomically.
func writeJudgment(root, stem string, record judgment) error {
	var tb textbuf.Buffer
	for position, name := range judgmentFields {
		tb.Str(name).Str(": ").Str(record.values()[position]).Byte('\n')
	}
	return replaceRecord(root, judgedDir, stem+".md", tb.String())
}

// judgeApprovalProblem answers why spec has no current judge approval, or ""
// when it has one: a record of this design digest whose verdict is approve.
func judgeApprovalProblem(root string, spec specFile) (string, error) {
	record, found, err := readJudgment(root, spec.stem)
	if err != nil {
		return "", err
	}
	judgeCommand := "have ze-design-judge judge it (./le spec design judge spec " + spec.relative +
		" verdict approve reason \"<sentence>\")"
	if !found {
		return spec.name() + ": no judge has judged this design; fix: " + judgeCommand, nil
	}
	if record.Digest != DesignDigest(spec.text) {
		return spec.name() + ": the judge judged another text (digest " + shortDigest(record.Digest) +
			", now " + shortDigest(DesignDigest(spec.text)) + "); fix: " + judgeCommand, nil
	}
	if record.Verdict != judgeApprove {
		return spec.name() + ": the judge refused this design on " + record.Date + ": " + record.Sentence +
			"; fix: correct the design, then " + judgeCommand, nil
	}
	return "", nil
}

// trailerStart is the start of a line a commit reads as a trailer: the judge's
// sentence never starts with one, so it cannot pose as a trailer wherever it
// is carried.
var trailerStart = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]*:`)

// reasonProblem answers what is wrong with the judge's sentence, or "".
func reasonProblem(reason string) string {
	if strings.TrimSpace(reason) == "" {
		return "the reason is empty; fix: give one sentence saying why the verdict holds"
	}
	if strings.ContainsAny(reason, "\r\n") {
		return "the reason spans more than one line; fix: give one sentence on one line"
	}
	if trailerStart.MatchString(reason) {
		return "the reason starts like a trailer key; fix: start the sentence with a word, not `Key:`"
	}
	return ""
}

// judgeHarness identifies which agent harness supplies the judge's identity
// and file-read evidence.
type judgeHarness int

const (
	judgeHarnessUnspecified judgeHarness = iota
	judgeHarnessClaude
	judgeHarnessAntigravity
	judgeHarnessCodex
)

// judgeCaller is the resolved identity of the agent invoking `le spec design
// judge`, together with the transcript path for transcript-backed harnesses.
type judgeCaller struct {
	harness        judgeHarness
	fingerprint    string
	transcriptPath string
}

// judgedSection is one door or section a row of the spec's Design documents
// table names, or a derived updater/obsoleter standard owed before approve: a
// door whole, any other page's section from its heading through the heading
// that ends it.
type judgedSection struct {
	document string
	section  readrecord.Section
	door     bool
	// approveOnly marks derived-but-uncited updater/obsoleter standards owed
	// before approve while letting a judge record refuse immediately.
	approveOnly bool
}

// line renders the section for the refusal and for the documents action: the
// read calls that clear it, one when the section fits one read, else the
// parts readrecord.Section.ReadParts names, each under the read tool's cap,
// which the coverage combines.
func (j judgedSection) line(harness judgeHarness) string {
	if harness == judgeHarnessCodex {
		if j.door {
			return "  - " + j.document + ": cat " + j.document
		}
		var advice textbuf.Buffer
		for index, part := range j.section.ReadParts() {
			if index > 0 {
				advice.Str(", then ")
			}
			advice.Str("sed -n '").Int(int64(part.Offset)).Byte(',').Int(int64(part.Last())).Str("p' ").Str(j.document)
		}
		return "  - " + j.document + ", " + j.section.Heading + ": " + advice.String()
	}
	if j.door {
		return "  - " + j.document + ": Read the whole door"
	}
	if harness == judgeHarnessAntigravity {
		return "  - " + j.document + ", " + j.section.Heading + ": " + antigravityReadAdvice(j.section)
	}
	return "  - " + j.document + ", " + j.section.Heading + ": " + j.section.ReadAdvice()
}

// read reports whether coverage holds a current read record of the section.
func (j judgedSection) read(coverage readCoverage) (bool, error) {
	if j.door {
		return coverage.doorRead(j.document)
	}
	return coverage.sectionRead(j.document, j.section)
}

// antigravityReadAdvice is readrecord.Section.ReadAdvice in read_file's terms:
// the StartLine and EndLine of each part. recordStitchedLineRuns combines
// adjacent line ranges, so parts count together.
func antigravityReadAdvice(section readrecord.Section) string {
	parts := section.ReadParts()
	var advice textbuf.Buffer
	if len(parts) == 1 {
		advice.Str("read_file with ")
	} else {
		advice.Str("read_file in ").Int(int64(len(parts))).Str(" parts, which count together: ")
	}
	for index, part := range parts {
		if index > 0 {
			advice.Str(", then ")
		}
		advice.Str("StartLine ").Int(int64(part.Offset)).Str(" and EndLine ").Int(int64(part.Last()))
	}
	return advice.String()
}

// readCoverage abstracts the per-harness lookup of whole-door and section-read
// proof: Claude Code reads tmp/session markers written by its PostToolUse Read
// hook, and Antigravity and Codex check their own transcripts.
type readCoverage interface {
	doorRead(door string) (bool, error)
	sectionRead(page string, section readrecord.Section) (bool, error)
}

type claudeReadCoverage struct {
	stores      []readrecord.Store
	fingerprint string
}

func (c claudeReadCoverage) doorRead(door string) (bool, error) {
	return doorRead(c.stores, door, c.fingerprint), nil
}

func (c claudeReadCoverage) sectionRead(page string, section readrecord.Section) (bool, error) {
	return sectionRead(c.stores, page, c.fingerprint, section)
}

type antigravityReadCoverage struct {
	root  string
	reads antigravityReads
}

func (a antigravityReadCoverage) doorRead(door string) (bool, error) {
	return a.reads.doorRead(a.root, door)
}

func (a antigravityReadCoverage) sectionRead(page string, section readrecord.Section) (bool, error) {
	return a.reads.sectionRead(a.root, page, section)
}

// judgedSections answers every door and section an agrees or departs row
// names, once per door and once per page and section, in table order, then the
// Design decisions section of every page derived carries a decision row on, in
// the derivation's order, then every uncited updates/obsoletes standard of a
// cited RFC (marked approveOnly so immediate refuse stays unblocked): the reads
// the judge owes, which the documents action lists and uncoveredRows filters.
// A silent row cites no words the judge checks, and a page with no row and no
// decision row says nothing about the change, so neither owes a read. A row
// whose verdict is none of the three, or whose page or section the checkout
// does not hold, is the check's to report, so it owes no read.
func judgedSections(rows []tableRow, derived derivation, pages *pageCache) ([]judgedSection, error) {
	owed := judgedOwed{seen: map[string]bool{}, pages: pages}
	citedRFC := map[string]bool{}
	var citedRFCs []string
	for _, row := range rows {
		if !isBindingVerdict(row.verdict) {
			continue
		}
		if err := owed.add(row.document, row.section, false); err != nil {
			return nil, err
		}
		ref, ok := rowStandardRef(row.document)
		if !ok {
			continue
		}
		if ref.publisher != rfcPublisher {
			continue
		}
		citedRFC[ref.stem] = true
		if !slices.Contains(citedRFCs, ref.stem) {
			citedRFCs = append(citedRFCs, ref.stem)
		}
	}
	for _, page := range derived.Pages {
		if !page.OwesRow {
			continue
		}
		if err := owed.add(page.Document, decisionsSection, false); err != nil {
			return nil, err
		}
	}
	if derived.lineage != nil {
		addedUpdater := map[string]bool{}
		for _, stem := range citedRFCs {
			for _, edge := range derived.lineage.Lineage(stem) {
				updater := edge.From
				if citedRFC[updater] {
					continue
				}
				if addedUpdater[updater] {
					continue
				}
				addedUpdater[updater] = true
				if err := owed.addUpdaterStandard(updater); err != nil {
					return nil, err
				}
			}
		}
	}
	return owed.sections, nil
}

// judgedOwed collects the reads judgedSections answers, each door and each
// page and section once.
type judgedOwed struct {
	seen     map[string]bool
	pages    *pageCache
	sections []judgedSection
}

// add owes the read of heading on document: a door whole, any other page's
// section as the checkout holds it. A page or a section the checkout does
// not hold owes no read.
func (o *judgedOwed) add(document, heading string, approveOnly bool) error {
	door := strings.HasPrefix(document, doorindex.Dir+"/")
	if door {
		if o.seen[document] {
			return nil
		}
		o.seen[document] = true
		o.sections = append(o.sections, judgedSection{document: document, door: true, approveOnly: approveOnly})
		return nil
	}
	page, err := o.pages.page(document)
	if err != nil {
		return err
	}
	if page.missing {
		return nil
	}
	section, found := resolvePageSection(page, heading)
	// refuse-by-default: guards judgedSections -- a section the page does not hold is the check's to refuse (judgeRow), so it owes no read
	if !found {
		return nil
	}
	o.addSection(document, section, approveOnly)
	return nil
}

// addSection records one resolved section read on document once.
func (o *judgedOwed) addSection(document string, section readrecord.Section, approveOnly bool) {
	if section.Start == 0 {
		return
	}
	var keyBuf textbuf.Buffer
	key := keyBuf.Str(document).Byte(0).Str(section.Heading).String()
	if o.seen[key] {
		return
	}
	o.seen[key] = true
	o.sections = append(o.sections, judgedSection{document: document, section: section, approveOnly: approveOnly})
}

// addUpdaterStandard appends the approve-only read owed for an uncited
// updating or obsoleting RFC stem: Compliance Checklist when its summary has
// one, its top-level summary sections (or whole summary) when its summary
// lacks a checklist, or the first updaterFullTextLinesMax lines (or whole
// file) of its full .txt when no summary exists.
func (o *judgedOwed) addUpdaterStandard(stem string) error {
	summaryPath, fullTextPath := standards.ResolvePaths(o.pages.root, rfcPublisher, stem)
	if summaryPath != "" {
		page, err := o.pages.page(summaryPath)
		if err != nil {
			return err
		}
		if page.missing {
			return nil
		}
		if checklist, hasChecklist := readrecord.Find(page.sections, checklistSection); hasChecklist {
			o.addSection(summaryPath, checklist, true)
			return nil
		}
		if len(page.sections) == 0 {
			o.addSection(summaryPath, readrecord.WholeSection(page.rawText), true)
			return nil
		}
		minLevel := page.sections[0].Level
		for _, sec := range page.sections[1:] {
			minLevel = min(minLevel, sec.Level)
		}
		for _, sec := range page.sections {
			if sec.Level == minLevel {
				o.addSection(summaryPath, sec, true)
			}
		}
		return nil
	}
	if fullTextPath == "" {
		return nil
	}
	page, err := o.pages.page(fullTextPath)
	if err != nil {
		return err
	}
	if page.missing {
		return nil
	}
	totalLines := len(splitDiskLines(page.rawText))
	if totalLines <= 0 {
		return nil
	}
	if totalLines <= updaterFullTextLinesMax {
		o.addSection(fullTextPath, readrecord.WholeSection(page.rawText), true)
		return nil
	}
	if frontMatter, ok := readrecord.LineRangeSection(page.rawText, 1, updaterFullTextLinesMax); ok {
		o.addSection(fullTextPath, frontMatter, true)
	}
	return nil
}

// uncoveredRows answers each section judgedSections names for rows and
// derived that coverage holds no current read record of. When verdict is
// judgeRefuse, approveOnly updater reads are skipped so a judge can record an
// immediate refusal without reading remaining uncited updaters.
func uncoveredRows(coverage readCoverage, verdict string, rows []tableRow, derived derivation, pages *pageCache) ([]judgedSection, error) {
	sections, err := judgedSections(rows, derived, pages)
	if err != nil {
		return nil, err
	}
	var uncovered []judgedSection
	for _, judged := range sections {
		if verdict == judgeRefuse && judged.approveOnly {
			continue
		}
		read, err := judged.read(coverage)
		if err != nil {
			return nil, err
		}
		if !read {
			uncovered = append(uncovered, judged)
		}
	}
	return uncovered, nil
}

// judgedRead is one read the judge owes before any verdict, as the documents
// action publishes it: a door read whole, or a section's Reads, each an
// offset and a limit, which count together.
type judgedRead struct {
	Document string      `json:"document"`
	Section  string      `json:"section,omitempty"`
	Whole    bool        `json:"whole,omitempty"`
	Parts    []readRange `json:"parts,omitempty"`
}

// readRange is one Read: the 1-based line it starts at and the number of lines
// it returns.
type readRange struct {
	Offset int `json:"offset"`
	Limit  int `json:"limit"`
}

// documentsAnswer is the answer of `le spec design documents`: the rows the
// spec owes, then every read the judge owes on the rows its table holds, so a
// judge learns each range before it records any verdict.
type documentsAnswer struct {
	derivation
	// Table reports whether the spec has a Design documents section. Without
	// one, Reads is empty because no row names a page yet, not because the
	// judge owes nothing.
	Table bool         `json:"table"`
	Reads []judgedRead `json:"reads"`
	// sections and harness render Reads in the read tool's own terms.
	sections []judgedSection
	harness  judgeHarness
}

// Text renders the derivation, then one line per read the judge owes.
func (a documentsAnswer) Text() string {
	var tb textbuf.Buffer
	tb.Str(a.derivation.Text())
	if !a.Table {
		tb.Str("the spec has no ## ").Str(documentsHeading).
			Str(" section yet, so no row names a section the judge reads; write the table, then run this again\n")
		return tb.String()
	}
	tb.Str(strconv.Itoa(len(a.sections))).Str(" reads the judge owes before any verdict, one per door and section an agrees or departs row of the ## ").
		Str(documentsHeading).Str(" table names, and the ").Str(decisionsSection).
		Str(" section of each page above that carries a decision row; a silent row and a page with no row owe none:\n")
	for _, judged := range a.sections {
		tb.Str(judged.line(a.harness)).Byte('\n')
	}
	return tb.String()
}

// documentsReads answers derived with every read the judge owes on spec's
// table and derived's decision rows, advised in the terms of the harness this
// process runs under. A spec with no table yet lists none: the check refuses
// it before any judge reads, and the text says so.
func documentsReads(root string, spec specFile, derived derivation) (documentsAnswer, error) {
	rows, _, found := spec.documentsTable()
	pages := pageCache{root: root, texts: map[string]pageText{}}
	var sections []judgedSection
	if found {
		var err error
		sections, err = judgedSections(rows, derived, &pages)
		if err != nil {
			return documentsAnswer{}, err
		}
	}
	answer := documentsAnswer{derivation: derived, Table: found, Reads: []judgedRead{}, sections: sections, harness: adviceHarness()}
	for _, judged := range sections {
		if judged.door {
			answer.Reads = append(answer.Reads, judgedRead{Document: judged.document, Whole: true})
			continue
		}
		read := judgedRead{Document: judged.document, Section: judged.section.Heading}
		for _, part := range judged.section.ReadParts() {
			read.Parts = append(read.Parts, readRange{Offset: part.Offset, Limit: part.Limit})
		}
		answer.Reads = append(answer.Reads, read)
	}
	return answer, nil
}

// adviceHarness answers the harness whose read tool the documents action
// advises in, in the order resolveJudgeCaller takes but never refusing, since
// a report needs no identity: Claude Code for a process with ZE_AGENT_ID,
// else Antigravity for one with an Antigravity conversation id, then Codex by thread id.
func adviceHarness() judgeHarness {
	agent, err := lepath.ExplicitAgent()
	if err != nil {
		return judgeHarnessClaude
	}
	if agent != "" {
		return judgeHarnessClaude
	}
	if os.Getenv(agyConversationIDEnv) != "" {
		return judgeHarnessAntigravity
	}
	if os.Getenv(codexThreadEnv) != "" {
		return judgeHarnessCodex
	}
	return judgeHarnessClaude
}

// doorRead reports whether some store holds the whole-read marker of door for
// fingerprint. A marker that cannot be stat'ed is no record, so the door stays
// owed and the refusal names the Read that clears it.
func doorRead(stores []readrecord.Store, door, fingerprint string) bool {
	for _, store := range stores {
		if _, err := os.Stat(readrecord.WholeReadMarker(store.Dir, store.Key(door), fingerprint)); err == nil {
			return true
		}
	}
	return false
}

// sectionRead reports whether some store records fingerprint's read of
// section of page as it stands. A record that cannot be read is an error,
// never "not read" (readrecord.SectionRead).
func sectionRead(stores []readrecord.Store, page, fingerprint string, section readrecord.Section) (bool, error) {
	for _, store := range stores {
		read, err := readrecord.SectionRead(readrecord.SectionMarker(store.Dir, store.Key(page), fingerprint), section)
		if err != nil {
			return false, err
		}
		if read {
			return true, nil
		}
	}
	return false, nil
}

// judgeAnswer is the answer of a recorded verdict.
type judgeAnswer struct {
	judgment
	Rows int `json:"rows"`
}

// Text renders the recorded verdict for a person.
func (a judgeAnswer) Text() string {
	var tb textbuf.Buffer
	return tb.Str("judged ").Str(a.Spec).Str(" (digest ").Str(shortDigest(a.Digest)).Str("): ").Str(a.Verdict).
		Str(", ").Str(strconv.Itoa(a.Rows)).Str(" rows, each section read by this agent\n").String()
}

// resolveJudgeCaller identifies the agent running the judge action. An
// explicit ZE_AGENT_ID selects Claude Code subagent identity; otherwise an
// Antigravity conversation is resolved from ANTIGRAVITY_CONVERSATION_ID and
// ANTIGRAVITY_APP_DATA_DIR (even when an outer shell inherited
// CLAUDE_CODE_SESSION_ID); Codex uses its own thread id.
func resolveJudgeCaller(root string) (judgeCaller, []string) {
	agent, err := lepath.ExplicitAgent()
	if err != nil {
		return judgeCaller{}, []string{
			"refused: " + err.Error(),
			"  fix: run the judge from an agent whose commands carry its own ZE_AGENT_ID",
		}
	}
	if agent != "" {
		session, err := lepath.ResolveSessionID(root)
		if err != nil {
			return judgeCaller{}, []string{"refused: " + err.Error(), "  fix: run the judge inside a harness session"}
		}
		fingerprint, err := lepath.AgentFingerprint(session, agent)
		if err != nil {
			return judgeCaller{}, []string{"refused: " + err.Error()}
		}
		return judgeCaller{harness: judgeHarnessClaude, fingerprint: fingerprint}, nil
	}
	if caller, refusal, isAgy := resolveAntigravityCaller(); isAgy {
		return caller, refusal
	}
	if thread := os.Getenv(codexThreadEnv); thread != "" {
		path, err := codexTranscriptPath(thread)
		if err != nil {
			return judgeCaller{}, []string{"refused: " + err.Error(), "  fix: run ze-design-judge from a fresh Codex subagent with local session history enabled"}
		}
		return judgeCaller{harness: judgeHarnessCodex, fingerprint: codexPrefix + thread, transcriptPath: path}, nil
	}
	return judgeCaller{}, []string{
		"refused: this process has no agent identity, so no judge's read records can be named",
		"  why: the judge is an independent agent that did not write the spec, and the main thread is the author's",
		"  fix: have a ze-design-judge agent run the command with its identity line (ZE_AGENT_ID) in front, or from an Antigravity or Codex subagent",
	}
}

// judge records verdict and reason on the spec at relative, for the agent this
// process runs for.
func judge(root, relative, verdict, reason string) (any, int) {
	spec, err := loadSpec(root, relative)
	if err != nil {
		return nil, refuseAction("refused: " + err.Error())
	}
	caller, refusal := resolveJudgeCaller(root)
	if len(refusal) != 0 {
		return nil, refuseAction(refusal...)
	}
	if problem := reasonProblem(reason); problem != "" {
		return nil, refuseAction("refused: " + problem)
	}
	return judgeSpec(root, spec, caller, verdict, reason)
}

// judgeSpec judges the coverage and, for an approval, the table, then writes
// the record.
func judgeSpec(root string, spec specFile, caller judgeCaller, verdict, reason string) (any, int) {
	derived, err := derive(root, spec)
	if err != nil {
		return nil, refuseAction("refused: " + err.Error())
	}
	var coverage readCoverage
	switch caller.harness {
	case judgeHarnessUnspecified:
		return nil, refuseAction("refused: unknown judge harness")
	case judgeHarnessClaude:
		coverage = claudeReadCoverage{stores: readrecord.Stores(root), fingerprint: caller.fingerprint}
	case judgeHarnessCodex:
		coverage, err = loadCodexReads(root, caller, spec.relative)
		if err != nil {
			return nil, refuseAction("refused: "+err.Error(), "  fix: spawn a fresh Codex subagent in this checkout to run ze-design-judge on "+spec.relative)
		}
	case judgeHarnessAntigravity:
		reads, err := loadAntigravityReads(root, caller.transcriptPath, spec.relative)
		if err != nil {
			return nil, refuseAction("refused: " + err.Error())
		}
		if reads.editedSpec {
			return nil, refuseAction(
				"refused: this Antigravity conversation edited "+spec.relative+", so it cannot judge its own design",
				"  why: the judge is an independent agent that did not write the spec",
				"  fix: spawn a fresh Antigravity subagent (invoke_subagent) to run ze-design-judge on "+spec.relative,
			)
		}
		coverage = antigravityReadCoverage{root: root, reads: reads}
	default:
		panic("BUG: unhandled judgeHarness")
	}
	rows, _, _ := spec.documentsTable()
	pages := pageCache{root: root, texts: map[string]pageText{}}
	uncovered, err := uncoveredRows(coverage, verdict, rows, derived, &pages)
	if err != nil {
		return nil, refuseAction("refused: " + err.Error())
	}
	var refusal []string
	if len(uncovered) != 0 {
		refusal = append(refusal, "refused: this agent has not read "+strconv.Itoa(len(uncovered))+
			" section(s) an agrees or departs row cites or whose decision rows the spec owes a verdict")
		for _, row := range uncovered {
			refusal = append(refusal, row.line(caller.harness))
		}
		fixLine := "  fix: read each listed range with the Read tool, then run the judge again"
		if caller.harness == judgeHarnessAntigravity {
			fixLine = "  fix: read each listed range with read_file, then run the judge again"
		}
		if caller.harness == judgeHarnessCodex {
			fixLine = "  fix: run each listed command separately and return its full output, then run the judge again"
		}
		refusal = append(refusal,
			"  why: a judge vouches only for what it read, so the section of each agrees or departs row, and the Design"+
				" decisions section of each derived page with a decision row, is read before the verdict;"+
				" ./le spec design documents spec "+spec.relative+" lists every range before any verdict",
			fixLine)
	}
	if verdict == judgeApprove {
		problems, err := checkSpec(root, spec, derived, judgeStepBeingTaken)
		if err != nil {
			return nil, refuseAction("refused: " + err.Error())
		}
		if len(problems) != 0 {
			refusal = append(refusal, "refused: the table does not pass ./le spec design check, so no approval is recorded")
			refusal = append(refusal, problems...)
			refusal = append(refusal, "  fix: hand the problems to the spec's author, or record refuse naming the row")
		}
	}
	if len(refusal) != 0 {
		return nil, refuseAction(refusal...)
	}
	record := judgment{
		Spec: spec.name(), Digest: DesignDigest(spec.text), Verdict: verdict, Sentence: reason,
		Judge: caller.fingerprint, Date: time.Now().Format(time.DateOnly),
	}
	if err := writeJudgment(root, spec.stem, record); err != nil {
		return nil, refuseAction("refused: " + err.Error())
	}
	return judgeAnswer{judgment: record, Rows: len(rows)}, 0
}
