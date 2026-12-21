// Design: docs/contributing/rfc-conformance-gates.md -- what a commit is refused for
// Overview: change.go -- the judges of one commit, in order
// Related: account.go -- summaryMeta and walkProblem, the producers of a summary's problems
// Related: scope_commit.go -- judgeSummaryScope, which holds the summary to Thomas's decision
// Related: check_ratchets.go -- newSummaryOwes, lostRequirementIDs and leftGatedLevels, the rules shared with the whole-tree check
// Related: publisher_commit.go -- the summaries of every other publisher, held to lostRequirements alone
//
// summary_commit.go refuses a commit that takes the requirements of an RFC out
// of the published count, or leaves them gated on a list nobody walked. It
// compares the KINDS of problem the commit leaves with those its parent had, so
// a partial repair of a broken summary lands.
package rfc

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/commit/changecheck"
)

// summaryDefect is one kind of problem a tree holds of a summary, whatever the
// commit did. Zero is no kind.
type summaryDefect uint8

const (
	summaryDefectUnspecified summaryDefect = iota
	// summaryUnparsed is a Meta table or a checklist no reader can parse.
	summaryUnparsed
	// summaryUnpublished is an enrolled summary with no public row.
	summaryUnpublished
	// summaryUnwalked is an enrolled summary with no valid extraction sign-off,
	// or a sign-off too broken to say how the RFC writes its obligations.
	summaryUnwalked
)

// summaryDefects are the kinds in the order a refusal lists them.
var summaryDefects = []summaryDefect{summaryUnparsed, summaryUnpublished, summaryUnwalked}

// summaryForm is what one tree holds of one summary. The zero value is a tree
// that holds none.
type summaryForm struct {
	text string
	// meta is nil when the Meta table does not parse, or there is no summary.
	meta *Meta
	// rows are the requirement rows, and listed says that they were read.
	rows    []Requirement
	listed  bool
	defects map[summaryDefect]string
}

// has reports whether the tree already had the defect. A summary that does not
// parse hides the other two, so its parent is taken to have had them: the edit
// that makes it parse again is a repair, and may land alone.
func (f *summaryForm) has(defect summaryDefect) bool {
	if _, held := f.defects[defect]; held {
		return true
	}
	_, hidden := f.defects[summaryUnparsed]
	return hidden
}

// enrolled reports whether the summary's requirements are known to be gated.
func (f *summaryForm) enrolled() bool {
	if f.meta == nil {
		return false
	}
	return f.meta.Enrolled()
}

// summaryForm reads the summary of stem from its text and from the files of this
// tree it rests on. The caller MUST ask failed before it uses the answer.
func (l *trackedLeaves) summaryForm(text, stem string) summaryForm {
	rel := summaryRelOf(stem)
	form := summaryForm{text: text, defects: map[summaryDefect]string{}}
	meta, problem := l.summaryMeta(text, stem, rel)
	if problem != "" {
		form.defects[summaryUnparsed] = problem
		return form
	}
	form.meta = &meta
	if meta.Enrolled() {
		if !Implements(&meta) {
			form.defects[summaryUnpublished] = "its `" + metaSupport + "` row is `" + supportNone + "`, so it has no public row"
		}
	}
	register, err := keywordRegisterOver(l.read, stem)
	if err != nil {
		form.defects[summaryUnwalked] = err.Error()
		return form
	}
	form.rows, err = ParseSummaryText(text, stem, rel, register)
	if err != nil {
		form.defects[summaryUnparsed] = err.Error()
		return form
	}
	form.listed = true
	if meta.Enrolled() {
		if problem := l.walkProblem(form.rows, stem); problem != "" {
			form.defects[summaryUnwalked] = problem
		}
	}
	return form
}

// summaryStemAt answers the stem whose summary or extraction sign-off rel is,
// and "" for any other path, the README of either directory included.
func summaryStemAt(rel string) string {
	stem, summary := strings.CutSuffix(strings.TrimPrefix(rel, summaryRel+"/"), ".md")
	if !summary {
		stem = strings.TrimSuffix(strings.TrimPrefix(rel, extractionRel+"/"), jsonSuffix)
	}
	if !stemRE.MatchString(stem) {
		return ""
	}
	if rel == summaryRelOf(stem) {
		return stem
	}
	if rel == correctionExtractionRel(stem) {
		return stem
	}
	return ""
}

// judgeSummaries answers one refusal per problem the commit gives a summary, or
// "" when it gives none. It judges each summary the commit carries or removes,
// and each whose extraction sign-off it carries or removes. stillCited answers
// whether shipped Go of the tree the commit leaves cites the RFC; it is asked
// only for a summary the commit removes.
func judgeSummaries(change changecheck.Change, stillCited func(stem string) (bool, error)) (string, error) {
	var stems []string
	for _, rel := range slices.Concat(change.Paths, change.Removed) {
		if stem := summaryStemAt(rel); stem != "" {
			stems = append(stems, stem)
		}
	}
	slices.Sort(stems)
	leaves := &trackedLeaves{source: CommitLeaves(change)}
	parent := &trackedLeaves{source: LeavesReader(change.Before)}
	var refusals []string
	for _, stem := range slices.Compact(stems) {
		rel := summaryRelOf(stem)
		before, held := parent.text(rel)
		text, left := leaves.text(rel)
		if err := firstFailure(parent, leaves); err != nil {
			return "", err
		}
		if !left {
			// A sign-off may come before its summary. A summary the parent held
			// and the commit does not leave is one it removes.
			if !held {
				continue
			}
			refusal, err := removedSummary(stem, stillCited)
			if err != nil {
				return "", err
			}
			if refusal != "" {
				refusals = append(refusals, refusal)
			}
			continue
		}
		if !held {
			before, held = movedSummary(parent, change.Removed, stem)
		}
		var was summaryForm
		if held {
			was = parent.summaryForm(before, stem)
		}
		found := summaryProblems(leaves, stem, leaves.summaryForm(text, stem), was, held)
		if err := firstFailure(parent, leaves); err != nil {
			return "", err
		}
		for _, one := range found {
			refusals = append(refusals, one.Error())
		}
	}
	return strings.Join(refusals, refusalSeparator), nil
}

// removedSummary refuses the removal of the summary of a numbered RFC that
// shipped Go still cites. "" accepts it: the RFC is then retired.
func removedSummary(stem string, stillCited func(stem string) (bool, error)) (string, error) {
	// refuse-by-default: guards judgeSummaries -- a citation names a numbered RFC alone, so no other document is cited
	if !IsRFC(stem) {
		return "", nil
	}
	cited, err := stillCited(stem)
	if err != nil {
		return "", err
	}
	if !cited {
		return "", nil
	}
	rel := summaryRelOf(stem)
	return opererr.New("this commit removes "+rel+", and shipped Go still cites "+stem,
		"the code would follow an RFC whose requirements no file lists, and the published count would lose them",
		"take `remove "+rel+"` out of this commit, or carry in it the removal of the code that follows the RFC").Error(), nil
}

// summaryProblems compares the summary the commit leaves, now, with the one its
// parent held, was, and answers each problem the parent did not have. held is
// whether the parent had a summary of the document.
func summaryProblems(leaves *trackedLeaves, stem string, now, was summaryForm, held bool) []*opererr.Error {
	var found []*opererr.Error
	for _, refusal := range []*opererr.Error{
		unenrolledSummary(leaves, stem, &now, &was, held),
		lostRequirements(leaves, stem, summaryRelOf(stem), &now, &was),
		loweredLevels(leaves, stem, &now, &was),
	} {
		if refusal != nil {
			found = append(found, refusal)
		}
	}
	for _, defect := range summaryDefects {
		problem, left := now.defects[defect]
		if !left {
			continue
		}
		if was.has(defect) {
			continue
		}
		found = append(found, defectRefusal(stem, defect, problem, &now))
	}
	return found
}

// unenrolledSummary refuses a summary whose requirements no gate checks any
// more, and a new one that `./le rfc check` refuses too (newSummaryOwes). nil
// means neither.
func unenrolledSummary(leaves *trackedLeaves, stem string, now, was *summaryForm, held bool) *opererr.Error {
	// refuse-by-default: guards summaryProblems -- a Meta table that does not parse is refused as summaryUnparsed
	if now.meta == nil {
		return nil
	}
	if now.enrolled() {
		return nil
	}
	rel := summaryRelOf(stem)
	enroll := "`| " + metaEnrolment + " | " + enrolmentEnrolled + " |`"
	if was.enrolled() {
		return opererr.New(rel+" was enrolled, and now declares "+metaEnrolment+" "+now.meta.Enrolment+" and "+
			metaImplementation+" "+now.meta.Implementation,
			"its requirements were checked and counted, and this commit would take them out of both",
			"restore the rows "+enroll+" and `| "+metaImplementation+" | "+was.meta.Implementation+" |` in the Meta table of "+rel)
	}
	if held {
		return nil
	}
	// refuse-by-default: guards summaryProblems -- a checklist that does not parse is refused as a defect of its own
	if !now.listed {
		return nil
	}
	gated := gatedCounts(now.rows)[stem]
	// The rule is checkOutOfScope's, which judges every summary of a tree.
	if now.meta.OutOfScope() && gated == 0 {
		return opererr.New(rel+" is new, declares "+metaEnrolment+" "+dispositionOutOfScope+", and lists no gated requirement",
			"that disposition says the requirements are written down and the feature alone is declined, so an empty list records nothing",
			"list the RFC's MUST-level obligations in "+rel+" with /ze-rfc. When its text states none, declare `| "+metaEnrolment+" | "+
				dispositionNonNormative+" |` with a reason that cites the text")
	}
	debt, count := newSummaryOwes(now.meta, "", gated, func() (*Inventory, error) {
		return newDeriverOver(leaves.read).Inventory(stem, 0)
	})
	walk := "walk the RFC's text into " + correctionExtractionRel(stem) + " with /ze-rfc. "
	start := "This starts the walk:\n" + walkCommand(stem)
	var tb textbuf.Buffer
	switch debt {
	case newSummarySettled:
		return nil
	case newSummaryUngated:
		state, fix := metaEnrolment+" "+now.meta.Enrolment, "write the row "+enroll+" in the Meta table of "+rel+", and "+walk+start
		if uncounted, is := uncountedMeta(now.meta); is {
			state = uncounted
			fix = "when Ze's own Go does not implement the RFC, write the row `| " + metaEnrolment + " | " + dispositionOutOfScope +
				" |` with a dated reason in the Meta table of " + rel + ". When it does, write the rows " + enroll + " and `| " +
				metaImplementation + " | " + implementationZe + " |` there, and " + walk + start
		}
		return opererr.New(tb.Str(rel).Str(" is new and lists ").Int(int64(count)).Str(" gated requirement(s), and it declares ").
			Str(state).String(),
			"no gate would check those requirements, and the published count would not hold them", fix)
	case newSummaryEmpty:
		walk += "Record a keyword that binds no speaker there as not-a-requirement. "
		fix := "list those obligations in " + rel + ", write the row " + enroll + " in its Meta table, and " + walk + start
		if _, is := uncountedMeta(now.meta); is {
			fix = "list those obligations in " + rel + ". When Ze's own Go does not implement the RFC, write the row `| " +
				metaEnrolment + " | " + dispositionOutOfScope + " |` with a dated reason in its Meta table. When it does, write the rows " +
				enroll + " and `| " + metaImplementation + " | " + implementationZe + " |` there, and " + walk + start
		}
		return opererr.New(tb.Str(rel).Str(" is new and lists no gated requirement, and the RFC's text holds ").Int(int64(count)).
			Str(" MUST-level keyword(s)").String(),
			"a summary that missed its requirements reads the same as an RFC that has none", fix)
	case newSummaryUnspecified, newSummaryUnread:
	}
	panic("BUG: unenrolledSummary: newSummaryOwes answered a debt no parsed summary has")
}

// requirementIDs answers the ids of rows.
func requirementIDs(rows []Requirement) map[string]bool {
	ids := make(map[string]bool, len(rows))
	for index := range rows {
		ids[rows[index].RID] = true
	}
	return ids
}

// lostRequirements refuses the summary at rel for the requirement rows its
// parent listed, that it dropped, and that no retirement paragraph of the tree
// the commit leaves retires. nil means every row is there or retired. The summary
// of a numbered RFC that owed no gate at the parent and owes none now is not
// judged (uncountedState).
func lostRequirements(leaves *trackedLeaves, stem, rel string, now, was *summaryForm) *opererr.Error {
	// refuse-by-default: guards summaryProblems -- a checklist that does not parse is refused as a defect of its own
	if !now.listed {
		return nil
	}
	if uncountedState(was.text, stem) {
		if uncountedState(now.text, stem) {
			return nil
		}
	}
	record := correctionRel + "/" + stem + ".md"
	text, _ := leaves.text(record)
	lost := lostRequirementIDs(requirementIDs(was.rows), requirementIDs(now.rows), retiredBy(text, stem))
	if len(lost) == 0 {
		return nil
	}
	document := "the document"
	if IsRFC(stem) {
		document = "the RFC"
	}
	return opererr.New(rel+" no longer lists "+strings.Join(lost, ", "),
		"a requirement id is permanent, and deleting its row drops the obligation with nothing to say so",
		"put each row back in "+rel+". When no sentence of "+document+" states it, carry instead a `Retired` paragraph for each id in "+
			record+", in the format "+correctionRel+"/README.md shows")
}

// loweredLevels refuses an RFC enrolled before and after whose gated rows are
// gated no longer, unless the tree the commit leaves holds the correction that
// authorizes each lower level. nil means no row left. The rule is the one of
// checkLevelRatchet (leftGatedLevels, correctionAuthorizes).
func loweredLevels(leaves *trackedLeaves, stem string, now, was *summaryForm) *opererr.Error {
	if !was.enrolled() {
		return nil
	}
	if !now.enrolled() {
		return nil
	}
	levels := make(map[string]string, len(was.rows))
	for index := range was.rows {
		levels[was.rows[index].RID] = was.rows[index].Level
	}
	left := slices.DeleteFunc(slices.Clone(now.rows), func(row Requirement) bool {
		return !leftGatedLevels(levels[row.RID], &row)
	})
	if len(left) == 0 {
		return nil
	}
	record := correctionRel + "/" + stem + ".md"
	text, _ := leaves.text(record)
	corrections := parseCorrections(text)
	source, _, sourced, err := sourceTextOver(leaves.read, stem)
	if err != nil {
		return opererr.Wrap(err, "the text of "+stem+" cannot be read",
			"a check that could not read its input has judged nothing", "make the file readable, then run the same command again")
	}
	var lowered []string
	for index := range left {
		row := &left[index]
		if !correctionAuthorizes(row.RID, corrections, source) {
			lowered = append(lowered, row.RID+" ("+levels[row.RID]+" to "+row.Level+")")
		}
	}
	if len(lowered) == 0 {
		return nil
	}
	rel := summaryRelOf(stem)
	fix := "restore each level in " + rel + ". When the document itself states the lower strength, carry instead a `Correction` paragraph for each id in " +
		record + ", in the format " + correctionRel + "/README.md shows"
	if !sourced {
		fix += ". The quote is compared with the document's own text, which the repository does not hold: " + sourceFetchAdviceOver(leaves.read, stem)
	}
	return opererr.New(rel+" takes "+strings.Join(lowered, ", ")+" out of the gated requirements",
		"the row keeps its id and its tests, so nothing else would show that Ze no longer owes them", fix)
}

// walkCommand is the line that starts the walk of stem's text.
func walkCommand(stem string) string {
	return "./le " + area + " extraction create " + keyStem + " " + stem
}

// defectRefusal renders one defect of the summary the commit leaves.
func defectRefusal(stem string, defect summaryDefect, problem string, now *summaryForm) *opererr.Error {
	rel := summaryRelOf(stem)
	switch defect {
	case summaryUnparsed:
		return opererr.New(rel+" does not parse: "+problem,
			"no gate and no figure can read its requirements, so the published count would lose them",
			"correct "+rel+" as the first line says. This names what is still wrong:\n./le "+area+" check")
	case summaryUnpublished:
		return opererr.New(rel+" is enrolled, and "+problem,
			"an RFC with no public row leaves the published share, and its open requirements are shown nowhere",
			"write the row `| "+metaSupport+" | "+now.meta.Aggregate+" |` in the Meta table of "+rel+", with a `"+
				metaSupportArea+"` row beside it, and delete the `"+metaAggregate+"` row")
	case summaryUnwalked:
		signOff := correctionExtractionRel(stem)
		// Only a sign-off that cannot be read is a defect of a summary that
		// owes none (summaryForm).
		opening := rel + " cannot be read with its sign-off: "
		if now.enrolled() {
			opening = rel + " is enrolled, and "
		}
		return opererr.New(opening+problem,
			"nothing bounds the requirements the summary missed, so the published share leaves the RFC out",
			"walk the RFC's text into "+signOff+" with /ze-rfc until every site is classified, and carry that file in this commit. "+
				"This starts the walk:\n"+walkCommand(stem))
	case summaryDefectUnspecified:
	}
	panic("BUG: defectRefusal: a summary defect no tree has")
}
