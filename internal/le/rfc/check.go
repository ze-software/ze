// Design: docs/architecture/core-design.md -- the rfc area, as one command
// Detail: check_baseline.go -- committed snapshots and HEAD carrier construction
// Detail: check_ratchets.go -- monotonic requirement and evidence checks
// Detail: check_status.go -- public ledger agreement checks
// Detail: check_audit.go -- audit schema, freshness, disclosure, and ratchets
// Detail: check_extraction.go -- extraction, drain, and generated-page checks
// Detail: check_compile.go -- tagged-package type checking
// Detail: check_publisher.go -- tags of contracts kept outside standards/rfc/
// Detail: check_scope.go -- the scope records, and a source text nobody can read
// Detail: discriminate.go -- the recorded proofs this check reads and counts
//
// check.go owns the control flow for `le rfc check`. Every leaf computes one
// concern and this function fixes the diagnostic order to the Python producer's.
package rfc

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/rfc/graph"
)

// Finding is one thing the gate refuses, in the PARTS the check had before it
// formatted them.
//
// Message is what the check authored and what `./le rfc check` prints, so it is
// carried rather than rebuilt: a formatter here would be a second author of a
// sentence twenty checks already write, and it would drift. The parts beside it
// are the check's own inputs, never a parse of Message. A consumer that wants
// columns -- the published gate page does -- reads the parts; one that wants
// the line reads Message (ai/rules/principles.md).
//
// A check with no requirement in hand fills Message alone. That is a finding
// about a file, a ratchet or a ledger row, and it states itself.
type Finding struct {
	Message string `json:"message"`
	// Where is the summary file and line this was raised at.
	Where string `json:"where,omitempty"`
	// RID, Level, Section and Text are the requirement's own.
	RID     string `json:"rid,omitempty"`
	Level   string `json:"level,omitempty"`
	Section string `json:"section,omitempty"`
	Text    string `json:"text,omitempty"`
	// Issue is what is wrong, without the requirement's own text after it.
	Issue string `json:"issue,omitempty"`
	// Check is the group of checks that raised this finding (CheckGroups).
	Check CheckGroupKey `json:"check,omitempty"`
}

// note answers a finding that carries a message and no parts.
func note(message string) Finding { return Finding{Message: message} }

// notes wraps a check that answers messages rather than findings, so one list
// carries every violation and Violations is rendered from that one list.
func notes(messages []string) []Finding {
	out := make([]Finding, 0, len(messages))
	for _, message := range messages {
		out = append(out, note(message))
	}
	return out
}

// findingMessages renders the lines the gate prints.
func findingMessages(findings []Finding) []string {
	if len(findings) == 0 {
		return nil
	}
	out := make([]string, 0, len(findings))
	for _, finding := range findings {
		out = append(out, finding.Message)
	}
	return out
}

// requirementFinding answers a finding that carries one requirement's parts.
func requirementFinding(req Requirement, issue, message string) Finding {
	return Finding{Message: message, Where: requirementWhere(req), RID: req.RID,
		Level: req.Level, Section: req.Section, Text: req.Text, Issue: issue}
}

// CheckReport is the structured result of one RFC check.
type CheckReport struct {
	CannotRun string `json:"cannot-run,omitempty"`
	// Findings is every violation, in parts. Violations is rendered from it, so
	// the two cannot hold different populations.
	Findings      []Finding     `json:"findings,omitempty"`
	Violations    []string      `json:"violations,omitempty"`
	Gated         int           `json:"gated,omitempty"`
	Enrolled      int           `json:"enrolled,omitempty"`
	Partial       int           `json:"partial"`
	PartialScopes []Requirement `json:"partial-scopes"`
	// LinuxLimitCandidates are register-backed proposals, never approvals or
	// automatic annotations. They do not change the exit code.
	LinuxLimitCandidates []LinuxLimitCandidate `json:"linux-limit-candidates,omitempty"`
	// EvidenceBaseline says what the exclusion evidence ratchet could not
	// compare with, one notice per line: no HEAD^, so it judged every row as
	// untouched; no pushed branch; or a history (HEAD^'s or the pushed
	// branch's) holding no copy of the backlog file that parses, so no count
	// was compared with it. Empty when every half compared. It does not change
	// the exit code.
	EvidenceBaseline string `json:"evidence-baseline,omitempty"`
	Tags             int    `json:"tags,omitempty"`
	// PublisherTags names the requirements a test tags whose contract is kept
	// under standards/<publisher>/ and not standards/rfc/. The check judges no
	// row of such a contract yet, so they count in no figure here, and the
	// report says so (splitPublisherTags).
	PublisherTags []string `json:"publisher-tags,omitempty"`
	// The two gap figures render even at zero, for the reason the
	// discrimination figures below do: they are published debt. A demonstrated
	// gap is a `{gap}` row a test asserts through rfcgap.Demonstrate, which goes
	// red the day the behavior lands; a described gap is the annotation's prose
	// alone. GapsByStem carries the same split for each summary.
	GapsDemonstrated int                 `json:"gaps-demonstrated"`
	GapsDescribed    int                 `json:"gaps-described"`
	GapsByStem       map[string]GapCount `json:"gaps-by-stem,omitempty"`
	Evidence         map[string]int      `json:"evidence,omitempty"`
	Signed           int                 `json:"signed,omitempty"`
	SignedByRegister map[string]int      `json:"signed-by-register,omitempty"`
	Unsigned         int                 `json:"unsigned,omitempty"`
	SignedUnenrolled []string            `json:"signed-unenrolled,omitempty"`
	AuditProven      int                 `json:"audit-proven,omitempty"`
	AuditFindings    int                 `json:"audit-findings,omitempty"`
	AuditVerdicts    int                 `json:"audit-verdicts,omitempty"`
	AuditDone        int                 `json:"audit-done,omitempty"`
	AuditTotal       int                 `json:"audit-total,omitempty"`
	// The discrimination figures render even at zero, unlike every count above
	// them. They are published DEBT, and an absent key would let a consumer
	// read "nothing is proven yet" as "this gate has no such stage".
	// DiscriminationProven sums DiscriminationProvenMutant (clause-level
	// mutation) and DiscriminationProvenRevert (whole-function panic halt) so
	// callers see both the total and the proof-strength split.
	DiscriminationProven       int `json:"discrimination-proven"`
	DiscriminationProvenMutant int `json:"discrimination-proven-mutant"`
	DiscriminationProvenRevert int `json:"discrimination-proven-revert"`
	// Route-mix breakdown of verified revert records and upgrade backlog,
	// rendering even at zero so consumers distinguish a zero backlog from an
	// absent stage (ai/rules/principles.md).
	DiscriminationRevertUnitMutatable    int `json:"discrimination-revert-unit-mutatable"`
	DiscriminationRevertUnitNotMutatable int `json:"discrimination-revert-unit-not-mutatable"`
	DiscriminationRevertFunctional       int `json:"discrimination-revert-functional"`
	DiscriminationRevertInterop          int `json:"discrimination-revert-interop"`
	DiscriminationUpgradeBacklog         int `json:"discrimination-upgrade-backlog"`
	DiscriminationOwed                   int `json:"discrimination-owed"`
	DiscriminationEscaped                int `json:"discrimination-escaped"`
	// DiscriminationRouteBaseline says when HEAD^ could not be read so the
	// change-scoped route ratchet judged no new or changed revert records.
	// Empty when HEAD^ was read.
	DiscriminationRouteBaseline string `json:"discrimination-route-baseline,omitempty"`
	// DiscriminationRemovable names the records whose TAG is gone. They are
	// reported rather than refused: a record dies with the tag it proves, so an
	// orphan has nothing left to be wrong about and the next action is to delete
	// it, not to re-record it.
	DiscriminationRemovable []string `json:"discrimination-removable,omitempty"`
	// DiscriminationDrifted names the records the working tree contradicts under
	// an edit nobody has committed. Reported rather than refused: the drift
	// belongs to whoever is editing that file, and it becomes their violation at
	// their commit (owner decision, 2026-08-31). None of them is counted as
	// proven, because an unverified verdict is counted by nothing.
	DiscriminationDrifted []string `json:"discrimination-drifted,omitempty"`
	// DiscriminationChanged counts the grandfathered tagged units whose behavior
	// changed since HEAD with no proof recorded. A MEASUREMENT of the unproven
	// backlog, never a violation: it renders at zero for the reason the three
	// figures above do, so an absent key cannot read as "this gate has no such
	// stage" (owner decision, 2026-08-31).
	DiscriminationChanged int `json:"discrimination-changed"`
	// DiscriminationBacklog counts the tagged units the unpushed commits added
	// without proving. A MEASUREMENT of how much sits behind the obligation,
	// never a violation: the unpushed set is hundreds of commits deep here,
	// nobody can clear it inside the change in hand, and billing it is what gets
	// a ratchet removed rather than obeyed.
	//
	// nil says the branch it is measured against did not resolve, and renders as
	// JSON null. A plain int cannot carry that: a branch nobody could read and a
	// branch nothing is ahead of are opposite answers that both count 0, and a
	// reader of the second kind of 0 would take a measurement that never ran for
	// a clean backlog (ai/rules/principles.md). The branch is named by
	// backlogRevision, which is where that name is declared.
	DiscriminationBacklog *int `json:"discrimination-backlog"`
	// DiscriminationUnresolved counts the tagged units that measurement could
	// not read at BOTH revisions. It renders beside the count above because a
	// zero the walk never looked for is not a zero: almost every tag keys on a
	// function, and a resolver answering nothing would publish an empty backlog
	// over a corpus it never opened (ai/rules/principles.md).
	DiscriminationUnresolved int `json:"discrimination-unresolved"`
	// UnscannedTags are the `RFC requirement:` comments in production Go that
	// no carrier claims. Published debt, not a violation: they predate the
	// check, and a ratchet that reds the tree over standing debt gets removed
	// rather than obeyed.
	UnscannedTags []UnscannedTag `json:"unscanned-tags,omitempty"`
}

// demonstratedStemsPhrase names the summaries that hold a demonstrated gap,
// with each one's count, and answers "" when none does. The described side is
// not listed per stem: it is most of the corpus, and the JSON report carries
// every stem's split.
func demonstratedStemsPhrase(byStem map[string]GapCount) string {
	var tb textbuf.Buffer
	for _, stem := range sortedKeysOf(byStem) {
		count := byStem[stem]
		if count.Demonstrated == 0 {
			continue
		}
		if tb.Len() == 0 {
			tb.Str("; demonstrated in ")
		} else {
			tb.Str(", ")
		}
		tb.Str(stem).Byte(' ').Int(int64(count.Demonstrated))
	}
	return tb.String()
}

// Text renders the diagnostics and success summary the Python gate prints.
func (r *CheckReport) Text() string {
	var tb textbuf.Buffer
	if r.CannotRun != "" {
		return tb.Str("rfc-requirements: cannot run: ").Str(r.CannotRun).Byte('\n').String()
	}
	if len(r.Violations) > 0 {
		tb.Str("rfc-requirements: ").Int(int64(len(r.Violations))).Str(" violation(s)\n\n")
		for _, violation := range r.Violations {
			tb.Str("  * ").Str(violation).Byte('\n')
		}
		tb.Str("\nRules: every MUST-level requirement of an enrolled RFC needs\n").
			Str("a positive AND a negative test tagged `RFC requirement: <ID> <polarity>`,\n").
			Str("or an annotation saying why not. A {lower-layer} row is proven by a\n").
			Str("positive test alone. A {gap} row can also carry a\n").
			Str("`RFC requirement: <ID> gap` tag on a Go test that calls rfcgap.Demonstrate.\n").
			Str("See ai/skills/ze-rfc.md.\n")
		tb.Str("partial: ").Int(int64(r.Partial)).Str(" gated rows; zero whole-requirement credit.\n")
		for i := range r.PartialScopes {
			req := &r.PartialScopes[i]
			tb.Str(req.RID).Str(": ").Str(req.Text).Str("\n  scoped evidence: ").Str(req.Annotation.Reason).Str("; whole requirement remains unproven.\n")
		}
		r.writePublisherTags(&tb)
		r.writeLinuxLimitCandidates(&tb)
		r.writeEvidenceBaseline(&tb)
		r.writeDiscriminationRouteBaseline(&tb)
		return tb.String()
	}
	percentage := 0.0
	if r.AuditTotal > 0 {
		percentage = 100 * float64(r.AuditDone) / float64(r.AuditTotal)
	}
	tb.Str("rfc-requirements OK: ").Int(int64(r.Gated)).Str(" gated MUST-level requirement(s) across ").
		Int(int64(r.Enrolled)).Str(" enrolled RFC(s); ").Int(int64(r.Tags)).Str(" test tag(s) resolved.\n")
	r.writePublisherTags(&tb)
	tb.Str("evidence: ").Str(evidencePhrase(r.Evidence)).Str(" (unit evidence proves the algorithm; only a running non-unit test proves the daemon or a peer).\n")
	tb.Str("gaps: ").Int(int64(r.GapsDemonstrated)).Str(" demonstrated by a test, ").
		Int(int64(r.GapsDescribed)).Str(" described by the annotation alone, of ").
		Int(int64(r.GapsDemonstrated + r.GapsDescribed)).Str(" {gap} row(s) in every summary").
		Str(demonstratedStemsPhrase(r.GapsByStem)).Str(".\n")
	tb.Str("partial: ").Int(int64(r.Partial)).Str(" gated rows with scoped evidence and a remaining gap; zero whole-requirement credit.\n")
	for i := range r.PartialScopes {
		req := &r.PartialScopes[i]
		tb.Str(req.RID).Str(": ").Str(req.Text).Str("\n  scoped evidence: ").Str(req.Annotation.Reason).Str("; whole requirement remains unproven.\n")
	}
	tb.Str("extraction: ").Str(registerPhrase(r.SignedByRegister)).Str(" signed off of ").Int(int64(r.Enrolled)).
		Str(" enrolled; ").Int(int64(r.Unsigned)).Str(" unsigned (grandfathered backlog).\n")
	// The line above counts the ENROLLED set, so a completed walk for a stem
	// nobody has enrolled yet lands in no figure on it. Reading the file count
	// beside the total is then the only way to notice, and nothing said so.
	if len(r.SignedUnenrolled) > 0 {
		tb.Str("extraction: ").Int(int64(len(r.SignedUnenrolled))).
			Str(" further sign-off(s) are valid but uncounted above, because the stem is not enrolled (").
			Str(strings.Join(r.SignedUnenrolled, ", ")).
			Str("). The walk is done and starts counting the day its summary declares `| Enrolment | enrolled |`.\n")
	}
	tb.Str("audit: ").Int(int64(r.AuditProven)).Str(" proven, ").Int(int64(r.AuditFindings)).
		Str(" audited-but-not-proven, of ").Int(int64(r.AuditVerdicts)).Str(" verdict(s); ").
		Int(int64(r.AuditDone)).Str(" of ").Int(int64(r.AuditTotal)).Str(" auditable requirement(s) audited (").
		Str(strconv.FormatFloat(percentage, 'f', 2, 64)).Str("%); a missing verdict is legal (the audit is sampled, the gate is total).\n")
	tb.Str("discrimination: ").Int(int64(r.DiscriminationProven)).Str(" proven (").
		Int(int64(r.DiscriminationProvenMutant)).Byte(' ').Str(RouteMutant).Str(", ").
		Int(int64(r.DiscriminationProvenRevert)).Byte(' ').Str(RouteRevert).Str("), ").
		Int(int64(r.DiscriminationOwed)).Str(" owed, ").Int(int64(r.DiscriminationEscaped)).
		Str(" escaped; a proof is a recorded break under which the tagged unit itself goes red, ").
		Str("and a tag the commit under test did not add is grandfathered. These are tag-claim records, not whole-requirement proofs; partial scope remains binding.\n")
	tb.Str("discrimination route mix: ").
		Int(int64(r.DiscriminationProvenMutant)).Byte(' ').Str(RouteMutant).Str(", ").
		Int(int64(r.DiscriminationRevertUnitMutatable)).Byte(' ').Str(RouteRevert).Str(" unit mutatable, ").
		Int(int64(r.DiscriminationRevertUnitNotMutatable)).Byte(' ').Str(RouteRevert).Str(" unit not mutatable, ").
		Int(int64(r.DiscriminationRevertFunctional)).Byte(' ').Str(RouteRevert).Str(" functional, ").
		Int(int64(r.DiscriminationRevertInterop)).Byte(' ').Str(RouteRevert).Str(" interop, ").
		Int(int64(r.DiscriminationEscaped)).Str(" escaped; upgrade backlog: ").
		Int(int64(r.DiscriminationUpgradeBacklog)).Str(".\n")
	if r.DiscriminationBacklog != nil {
		tb.Str("discrimination: ").Int(int64(*r.DiscriminationBacklog)).
			Str(" tagged unit(s) carry a tag added since ").Str(backlogRevision).
			Str(" with no proof recorded. A MEASUREMENT of the unpushed backlog, not an ").
			Str("obligation being enforced: nothing on this line is a violation and the exit ").
			Str("code is unchanged. The owed count above bills only what the commit under test ").
			Str("added, which is the one change its author can still record a proof in.\n")
	}
	if len(r.DiscriminationRemovable) > 0 {
		tb.Str("discrimination: ").Int(int64(len(r.DiscriminationRemovable))).
			Str(" record(s) can be removed, because the tag each one proved is gone (").
			Str(strings.Join(r.DiscriminationRemovable, ", ")).
			Str("). A record dies with its tag, so an orphan is deleted rather than re-recorded.\n")
	}
	if len(r.DiscriminationDrifted) > 0 {
		tb.Str("discrimination: ").Int(int64(len(r.DiscriminationDrifted))).
			Str(" record(s) do not match the working tree under an edit nobody has committed (").
			Str(strings.Join(r.DiscriminationDrifted, ", ")).
			Str("). None counts as proven while that edit stands, and none is a violation here: ").
			Str("the drift belongs to whoever edited that file, and it becomes their violation ").
			Str("at their commit.\n")
	}
	tb.Str("discrimination: ").Int(int64(r.DiscriminationChanged)).
		Str(" grandfathered tagged unit(s) changed behavior since HEAD with no proof recorded. ").
		Str("A MEASUREMENT of the unproven backlog, not an obligation: nothing on this line is a ").
		Str("violation and the exit code is unchanged. Whether it becomes one is a later decision.\n")
	if r.DiscriminationUnresolved > 0 {
		tb.Str("discrimination: ").Int(int64(r.DiscriminationUnresolved)).
			Str(" further tagged unit(s) could not be read at both HEAD and here, so the count ").
			Str("above them counted neither. A unit key names a function, and one that resolves ").
			Str("at neither revision is a measurement that did not run rather than a clean one.\n")
	}
	if len(r.UnscannedTags) > 0 {
		tb.Str("unscanned: ").Int(int64(len(r.UnscannedTags))).
			Str(" 'RFC requirement:' comment(s) sit in production Go on no carrier, so nothing resolves them and nothing runs them; ").
			Int(int64(unscannedRefused(r.UnscannedTags))).
			Str(" of those would be refused outright, having no polarity. They read as evidence to a person and are counted by no gate.\n")
	}
	r.writeLinuxLimitCandidates(&tb)
	r.writeEvidenceBaseline(&tb)
	r.writeDiscriminationRouteBaseline(&tb)
	return tb.String()
}

func (r *CheckReport) writeEvidenceBaseline(tb *textbuf.Buffer) {
	if r.EvidenceBaseline != "" {
		tb.Str(r.EvidenceBaseline).Str(".\n")
	}
}

func (r *CheckReport) writeDiscriminationRouteBaseline(tb *textbuf.Buffer) {
	if r.DiscriminationRouteBaseline != "" {
		tb.Str(r.DiscriminationRouteBaseline).Str(".\n")
	}
}

func (r *CheckReport) writeLinuxLimitCandidates(tb *textbuf.Buffer) {
	for _, candidate := range r.LinuxLimitCandidates {
		tb.Str("linux-limit candidate: ").Str(candidate.RID).Str(" at ").Str(candidate.Where).
			Str(" is named by ").Str(candidate.LimitID).Str(" in ").Str(linuxLimitRegisterRel).
			Str("; owner approval is required before this classification is published. No annotation was changed.\n")
	}
}

// unscannedRefused counts the production tags no scanner could read even if one
// claimed their file.
func unscannedRefused(tags []UnscannedTag) int {
	refused := 0
	for index := range tags {
		if tags[index].Refusal != "" {
			refused++
		}
	}
	return refused
}

func evidenceCounts(tags []Tag, carriers []Carrier) map[string]int {
	out := map[string]int{}
	for _, carrier := range carriers {
		if carrier.Tier != tierUnrun {
			out[carrier.Label()] = 0
		}
	}
	for _, tag := range tags {
		out[evidenceLabel(tag.File, carriers)]++
	}
	return out
}

func evidencePhrase(counts map[string]int) string {
	ordered := []string{"unit/verify", "functional/verify", "editor/verify", "interop/nightly"}
	knownSet := map[string]bool{}
	var parts []string
	for _, label := range ordered {
		if _, held := counts[label]; !held {
			continue
		}
		knownSet[label] = true
		var tb textbuf.Buffer
		parts = append(parts, tb.Str(label).Byte(' ').Int(int64(counts[label])).String())
	}
	var extra []string
	for label := range counts {
		if !knownSet[label] {
			extra = append(extra, label)
		}
	}
	slices.Sort(extra)
	for _, label := range extra {
		var tb textbuf.Buffer
		parts = append(parts, tb.Str(label).Byte(' ').Int(int64(counts[label])).String())
	}
	return strings.Join(parts, ", ")
}

// Check runs the complete read-only check over tree and returns its exit code.
//
// approvals is the commit session's `./le rfc approve` rows, unit to reason,
// and the coverage ratchet reads it for an owner-ruled tag move alone. A caller
// with no commit session passes nil, which approves no move: the ratchet then
// refuses every lost polarity, as it does for a session that recorded none.
func Check(tree string, approvals map[string]string) (CheckReport, int) {
	report, err := check(tree, time.Now(), approvals)
	if err != nil {
		return CheckReport{CannotRun: err.Error()}, 3
	}
	if len(report.Violations) > 0 {
		return report, 1
	}
	return report, 0
}

func check(tree string, today time.Time, approvals map[string]string) (CheckReport, error) {
	collected, err := Collect(tree)
	if err != nil {
		return CheckReport{}, err
	}
	stems, err := summaryStems(tree)
	if err != nil {
		return CheckReport{}, err
	}
	if err := checkSourcesReadable(tree, stems); err != nil {
		return CheckReport{}, err
	}
	baseMetas, enrolledKnown := baselineMetas(tree)
	baselineEnrolled := enrolledFrom(baseMetas)
	baseEnrolled := baselineEnrolled
	if !enrolledKnown {
		baseEnrolled = map[string]bool{}
	}
	levels, evidencePrints, unreadableLevels, levelsKnown := baselineLevels(tree)
	ids := baselineIDs(levels)
	baselineStems, stemsKnown := baselineSummaryStems(tree)
	if !stemsKnown {
		baselineStems = map[string]bool{}
	}
	rows := rowsFrom(collected.Metas)
	deriver := NewDeriver(tree)
	signed, extractionErrors, err := evaluateExtractions(deriver, collected.Requirements)
	if err != nil {
		return CheckReport{}, err
	}
	signedSet := map[string]bool{}
	for stem := range signed {
		signedSet[stem] = true
	}
	newly := map[string]bool{}
	if enrolledKnown {
		for stem := range collected.Enrolled {
			if !baselineEnrolled[stem] {
				newly[stem] = true
			}
		}
	}

	records, err := loadDiscrimination(tree)
	if err != nil {
		return CheckReport{}, err
	}
	// One reader and one scope index for every discrimination consumer below.
	// Each resolves a unit key inside a file's text, and a second cache would
	// re-read the same files for the same answers.
	discriminationSources := newSourceReader(tree)
	discriminationIndex := newScopeIndex()
	// The committed tag corpus is read once, at the three revisions this check
	// compares, and serves four consumers: the polarity and evidence ratchets
	// below, which only run where the enrolled sets meet; the obligation, which
	// bills what the tip commit added against the commit before it; the backlog,
	// which measures what the unpushed commits added against the pushed branch;
	// and the changed-unit measurement, which reads the tip's own blobs.
	committed := readCommittedTags(tree, discriminationIndex)
	// Every tag is resolved to the unit it sits in ONCE. Three consumers read
	// that answer: the claim fingerprint each record is verified against, the
	// obligation a unit new since HEAD owes, and the orphan exemption that tells
	// a record whose tag is gone from one the tree contradicts.
	discriminationCovers, err := tagCovers(discriminationSources, discriminationIndex, collected.Tags)
	if err != nil {
		return CheckReport{}, err
	}
	// The stored proofs are re-verified ONCE, and the verdicts serve both the
	// ratchet and the published figures. A record that no longer verifies is
	// therefore refused and uncounted by one decision rather than two.
	discrimination, err := verifyDiscrimination(tree, records, discriminationCovers)
	if err != nil {
		return CheckReport{}, err
	}

	// Read at the tree under check, as the level corrections are: the record
	// that retires a row lands in the same commit that deletes it.
	retired, err := retiredIDs(tree)
	if err != nil {
		return CheckReport{}, err
	}

	headRecordDetails, headRecordsKnown := baselineDiscriminationRecords(tree, headRevision)
	headRecords := provingCoverSet(headRecordDetails)
	priorRecords, priorRecordsKnown := baselineDiscriminationRecords(tree, priorRevision)
	// Without HEAD's records nobody can say whether a lost negative test was
	// proven, so no row is excused one.
	heldAtHead := committed.Head
	if headRecordsKnown {
		heldAtHead = heldOwed(committed.Head, collected.Requirements, evidencePrints, headRecords)
	}

	var findings []Finding
	findings = append(findings, inGroup(CheckRequirementLists, notes(checkEnrolment(tree, collected.Enrolled, baseEnrolled, stems, signedSet)))...)
	findings = append(findings, inGroup(CheckRequirementLists, notes(checkNewSummaries(deriver, stems, baselineStems, collected.Enrolled,
		collected.Requirements, collected.ParseByStem, stemsKnown, collected.Metas)))...)
	if intersects(collected.Enrolled, baseEnrolled) {
		carriers, err := carriers(tree)
		if err != nil {
			return CheckReport{}, err
		}
		findings = append(findings, inGroup(CheckRequirementLists, notes(checkRetiredRequirements(collected.Requirements, collected.Enrolled,
			ids, baseEnrolled, stems, baselineStems, collected.ParseByStem, retired)))...)
		findings = append(findings, inGroup(CheckRequirementLists, notes(checkLevelRatchet(tree, collected.Requirements, collected.Enrolled,
			levels, baseEnrolled)))...)
		findings = append(findings, inGroup(CheckTestEvidence, notes(checkCoverageRatchet(collected.Requirements, collected.Tags,
			collected.Enrolled, heldAtHead, baseEnrolled, approvals)))...)
		findings = append(findings, inGroup(CheckTestEvidence, notes(checkEvidenceRatchet(collected.Requirements, collected.Tags,
			collected.Enrolled, carriers, baselineEvidence(tree, committed.Tags), baseEnrolled)))...)
	}
	findings = append(findings, inGroup(CheckRequirementLists, notes(collected.ParseErrors))...)
	// A document under standards/reference/ is non-normative until the owner moves it into
	// standards/rfc/full/ or standards/rfc/drafts/ (standards/reference/README.md).
	referenceErrors, err := checkReferenceSources(tree, stems)
	if err != nil {
		return CheckReport{}, err
	}
	findings = append(findings, inGroup(CheckRequirementLists, notes(referenceErrors))...)
	// A document under standards/rfc/declined/ will never be implemented and must not also
	// appear in the active corpus or be cited as a source (standards/rfc/declined/README.md).
	declinedErrors, err := checkDeclinedSources(tree, stems)
	if err != nil {
		return CheckReport{}, err
	}
	findings = append(findings, inGroup(CheckRequirementLists, notes(declinedErrors))...)
	// A scope record is Thomas's decision on an RFC no profile lists. The commit
	// judge holds it to his receipt; this stage holds it to its form and the tree.
	scopeErrors, err := checkScopeRecords(tree)
	if err != nil {
		return CheckReport{}, err
	}
	findings = append(findings, inGroup(CheckRequirementLists, notes(scopeErrors))...)
	findings = append(findings, inGroup(CheckRequirementLists, notes(checkIDAllocation(collected.Requirements, ids, unreadableLevels, retired, levelsKnown)))...)
	judgedTags, publisherTags, err := splitPublisherTags(tree, collected.Requirements, collected.Tags)
	if err != nil {
		var tb textbuf.Buffer
		findings = append(findings, inGroup(CheckRequirementLists, notes([]string{
			tb.Str("a test tag names an id standards/rfc/short/ does not list, and the other publishers' summaries could not be read to look for it: ").Err(err).String()}))...)
	}
	findings = append(findings, inGroup(CheckTestEvidence, evaluate(collected.Requirements, judgedTags, collected.Enrolled))...)
	// One reader for every check that holds a row to its RFC text or to what the
	// shipped ze links: cutting a text into sections and sentences, and listing
	// the linked packages, are the same answers each time.
	evidence := newEvidenceReader(tree)
	// An {intent} marker on a row Ze does not owe, or on a proven row, says
	// nothing true, so it is refused beside the coverage findings. Not owed is
	// judged on the row's evidence, as the figures judge it.
	findings = append(findings, inGroup(CheckTestEvidence, evaluateIntent(collected.Requirements, provenRequirements(discrimination), evidence))...)
	findings = append(findings, inGroup(CheckTestEvidence, evaluateGapTags(collected.Requirements, collected.GapTags))...)
	successors := successorsFrom(collected.Metas)
	findings = append(findings, inGroup(CheckRequirementLists, notes(checkSuperseded(tree, collected.Requirements, successors, stems)))...)
	// The dependency graph is parsed from the RFC texts on every check: it is
	// the header authority both lineage checks read (graph.Load).
	corpus, err := graph.Load(tree)
	if err != nil {
		return CheckReport{}, err
	}
	findings = append(findings, inGroup(CheckRequirementLists, notes(checkUpdatedBy(collected.Requirements, corpus, stems)))...)
	findings = append(findings, inGroup(CheckRequirementLists, notes(checkUpdatedByMembership(collected.Requirements, collected.Metas)))...)
	findings = append(findings, inGroup(CheckRequirementLists, notes(checkUseCaseMembers(collected.Profiles, collected.Metas)))...)
	findings = append(findings, inGroup(CheckRequirementLists, notes(checkHeaderLinks(collected.Metas, corpus)))...)
	carriers, err := carriers(tree)
	if err != nil {
		return CheckReport{}, err
	}
	// The naming rule judges the whole tree, not only where the enrolled sets
	// meet: a file's name and its tags disagree whatever the baseline holds. A
	// gap tag names its stem as a proof tag does, so both are read.
	nameFindings, err := checkTestFileNames(tree, carriers, slices.Concat(collected.Tags, collected.GapTags),
		collected.Requirements, stems)
	if err != nil {
		return CheckReport{}, err
	}
	findings = append(findings, inGroup(CheckTestEvidence, notes(nameFindings))...)
	// A gap test is evidence only when it runs, exactly as a proof test is, so
	// its package is type-checked with theirs.
	compileErrors, err := checkTagPackagesCompile(tree, slices.Concat(collected.Tags, collected.GapTags), carriers)
	if err != nil {
		return CheckReport{}, err
	}
	findings = append(findings, inGroup(CheckTestEvidence, notes(compileErrors))...)
	findings = append(findings, inGroup(CheckAnnotations, notes(checkLowerLayerProducer(discriminationSources, collected.Requirements)))...)
	findings = append(findings, inGroup(CheckAnnotations, notes(checkPartialScopes(discriminationSources, collected.Requirements)))...)
	findings = append(findings, inGroup(CheckAnnotations, notes(checkFeatureDeclined(evidence, discriminationSources, collected.Requirements)))...)
	evidenceRefusals, evidenceNotice := checkExclusionEvidence(evidence, collected.Requirements,
		priorEvidence(tree, evidencePrints, unreadableLevels, levelsKnown))
	findings = append(findings, inGroup(CheckAnnotations, notes(evidenceRefusals))...)
	findings = append(findings, inGroup(CheckAnnotations, notes(checkZeRolesInText(evidence, collected.Metas, collected.Requirements)))...)
	findings = append(findings, inGroup(CheckAnnotations, notes(checkDeclinedFeaturesInText(evidence, collected.Metas, collected.Requirements)))...)
	linuxLimitFindings, linuxLimitCandidates := checkLinuxLimit(tree, collected.Requirements)
	findings = append(findings, inGroup(CheckAnnotations, linuxLimitFindings)...)
	findings = append(findings, inGroup(CheckRequirementLists, notes(checkRowQuotes(evidence, collected.Requirements)))...)
	findings = append(findings, inGroup(CheckRequirementLists, notes(checkRollupTargets(collected.Requirements, collected.Enrolled)))...)
	findings = append(findings, inGroup(CheckPublicStatus, notes(checkStatusAgreement(collected.Requirements, rows, collected.Enrolled)))...)
	findings = append(findings, inGroup(CheckPublicStatus, notes(checkSummaryDisposition(tree, collected.Metas, collected.Requirements)))...)
	findings = append(findings, inGroup(CheckPublicStatus, notes(checkPublicRowMonotonic(collected.Metas, baseMetas,
		enrolledKnown, newly)))...)

	audits, err := loadAudits(tree, collected.Enrolled)
	if err != nil {
		return CheckReport{}, err
	}
	baselineAuditSet, auditsKnown := baselineAudits(tree)
	auditFileErrors, err := checkAuditFiles(tree, collected.Enrolled, stems)
	if err != nil {
		return CheckReport{}, err
	}
	findings = append(findings, inGroup(CheckAudits, notes(auditFileErrors))...)
	findings = append(findings, inGroup(CheckAudits, notes(checkAuditSchema(collected.Requirements, collected.Tags, audits)))...)
	findings = append(findings, inGroup(CheckAudits, notes(checkPartialProofs(collected.Requirements, audits, discriminationCovers, discrimination)))...)
	states := auditFreshness(auditFreshnessInput{Tree: tree, Requirements: collected.Requirements,
		Tags: collected.Tags, Enrolled: collected.Enrolled, Audits: audits})
	findings = append(findings, inGroup(CheckAudits, notes(checkAuditFreshness(collected.Requirements, states)))...)
	findings = append(findings, inGroup(CheckAudits, notes(checkAuditDisclosure(collected.Requirements, rows, collected.Enrolled, audits)))...)
	findings = append(findings, inGroup(CheckAudits, notes(checkAuditNote(tree, collected.Requirements, collected.Tags, collected.Enrolled, audits)))...)
	findings = append(findings, inGroup(CheckAudits, notes(checkAuditFindings(collected.Requirements, collected.Enrolled, audits,
		baselineAuditSet, auditsKnown)))...)
	findings = append(findings, inGroup(CheckAudits, notes(checkAuditVerdictRatchet(collected.Requirements, collected.Enrolled, audits,
		baselineAuditSet, auditsKnown, baseEnrolled)))...)
	findings = append(findings, inGroup(CheckAudits, notes(checkAuditLowerLayer(collected.Requirements, collected.Enrolled, audits,
		baselineAuditSet, evidencePrints)))...)

	headRecordBlobs, headRecordBlobsKnown := baselineRecordBlobs(tree, records)
	obligations := discriminationInput{Verdicts: discrimination,
		Requirements: collected.Requirements, Gated: proofGated(collected.Requirements, collected.Enrolled), Covers: discriminationCovers,
		HeadCovers: committed.Head, PriorCovers: committed.Prior, PriorKnown: committed.PriorKnown,
		BacklogCovers: committed.Backlog, BacklogRef: committed.BacklogRef,
		HeadRecords: headRecords, HeadRecordDetails: headRecordDetails, HeadKnown: headRecordsKnown,
		PriorRecords: priorRecords, PriorRecordsKnown: priorRecordsKnown, Carriers: carriers,
		Sources: discriminationSources, Index: discriminationIndex,
		HeadSources: newTextReader(headRecordBlobs), HeadBlobsKnown: headRecordBlobsKnown,
		HeadTagBlobs: committed.Blobs}
	findings = append(findings, inGroup(CheckProofRecords, notes(checkDiscriminationRatchet(obligations)))...)

	findings = append(findings, inGroup(CheckTextReviews, notes(extractionErrors))...)
	extractions, err := LoadExtractions(tree)
	if err != nil {
		return CheckReport{}, err
	}
	findings = append(findings, inGroup(CheckTextReviews, notes(checkExtractionRatchet(tree, extractions)))...)
	findings = append(findings, inGroup(CheckTextReviews, notes(checkDrainFloor(tree, collected.Enrolled, signed, today)))...)

	report := CheckReport{Findings: findings, Violations: findingMessages(findings), LinuxLimitCandidates: linuxLimitCandidates,
		EvidenceBaseline: evidenceNotice}
	for i := range collected.Requirements {
		req := &collected.Requirements[i]
		if req.Gated() && collected.Enrolled[req.RFC] {
			report.Gated++
		}
	}
	credited := credited(signed, collected.Enrolled)
	report.Enrolled = len(collected.Enrolled)
	report.Tags = len(judgedTags)
	report.PublisherTags = publisherTags
	report.GapsByStem = gapCounts(collected.Requirements, demonstratedGaps(collected.Requirements, collected.GapTags))
	for _, count := range report.GapsByStem {
		report.GapsDemonstrated += count.Demonstrated
		report.GapsDescribed += count.Described
	}
	for _, row := range CoverageRows(collected.Requirements, collected.Tags, carriers) {
		if collected.Enrolled[row.RFC] {
			report.Partial += row.Partial
		}
	}
	report.PartialScopes = []Requirement{}
	for i := range collected.Requirements {
		req := &collected.Requirements[i]
		if req.Annotation != nil && req.Annotation.Kind == AnnotationPartial {
			report.PartialScopes = append(report.PartialScopes, *req)
		}
	}
	report.Evidence = evidenceCounts(judgedTags, carriers)
	report.Signed = len(credited)
	report.SignedByRegister = registerCounts(credited)
	report.Unsigned = len(collected.Enrolled) - len(credited)
	report.SignedUnenrolled = uncredited(signed, collected.Enrolled)
	auditRows, worklist := auditCoverageRows(auditCoverageInput{Requirements: collected.Requirements,
		Tags: collected.Tags, Enrolled: collected.Enrolled, Carriers: carriers, Audits: audits, States: states})
	for _, row := range auditRows {
		report.AuditProven += row.Proven
		report.AuditVerdicts += row.Verdicts
		report.AuditDone += row.Audited
		report.AuditTotal += row.Auditable
	}
	report.AuditFindings = len(worklist)
	routeMix := discriminationRouteMix(discriminationSources, discriminationIndex, carriers, discrimination)
	report.DiscriminationProvenMutant = routeMix.Mutant
	report.DiscriminationProvenRevert = routeMix.Revert()
	report.DiscriminationProven = routeMix.Proven()
	report.DiscriminationEscaped = routeMix.Escaped
	report.DiscriminationRevertUnitMutatable = routeMix.RevertUnitMutatable
	report.DiscriminationRevertUnitNotMutatable = routeMix.RevertUnitNotMutatable
	report.DiscriminationRevertFunctional = routeMix.RevertFunctional
	report.DiscriminationRevertInterop = routeMix.RevertInterop
	report.DiscriminationUpgradeBacklog = routeMix.UpgradeBacklog
	if !priorRecordsKnown {
		report.DiscriminationRouteBaseline = "discrimination route ratchet: HEAD^ could not be read, so no new or changed revert records were judged against it"
	}
	report.DiscriminationOwed = len(discriminationOwed(obligations))
	report.DiscriminationBacklog = discriminationBacklog(obligations)
	report.DiscriminationRemovable = discriminationRemovable(discrimination)
	report.DiscriminationDrifted = discriminationDrifted(obligations)
	report.DiscriminationChanged, report.DiscriminationUnresolved = discriminationChangedUnits(obligations)
	report.UnscannedTags, err = unscannedTags(tree, carriers)
	if err != nil {
		return CheckReport{}, err
	}
	return report, nil
}

// discriminationRemovable names the records whose tag is gone, in record order.
func discriminationRemovable(verdicts []DiscriminationVerdict) []string {
	var out []string
	for index := range verdicts {
		if !verdicts[index].removable() {
			continue
		}
		var tb textbuf.Buffer
		out = append(out, tb.Str(verdicts[index].Record.RID).Byte(' ').
			Str(verdicts[index].Record.Polarity).Str(" at ").
			Str(verdicts[index].Record.Unit).String())
	}
	return out
}

func intersects(left, right map[string]bool) bool {
	for key := range left {
		if right[key] {
			return true
		}
	}
	return false
}
