// Design: docs/contributing/rfc-conformance-gates.md -- what a commit owes Thomas's decision on scope
// Related: scope.go -- the record, its reader, and the action that writes it
// Related: leaves.go -- CommitLeaves, the tree the commit leaves
// Related: discriminate_commit.go -- the proof-record judge behind the same registered check
//
// scope_commit.go holds two commit judges. judgeScopeRecords refuses a scope
// record that did not come from his terminal, or that he would lose.
// judgeSummaryScope refuses a summary that settles the scope of an RFC without
// his record. Each judges only what the commit adds, changes or removes.
package rfc

import (
	"path"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/le/commit/changecheck"
)

// scopeRecordAt answers the stem of the scope record rel holds. inside reports
// whether rel lies in the scope directory and is not its README, and a file
// inside that names no numbered RFC answers stem "".
func scopeRecordAt(rel string) (stem string, inside bool) {
	name, inside := strings.CutPrefix(rel, scopeRel+"/")
	if !inside {
		return "", false
	}
	if rel == scopeReadmeRel {
		return "", false
	}
	stem, page := strings.CutSuffix(name, ".md")
	// refuse-by-default: guards carriedScopeProblem -- it refuses a file inside the directory that has no stem
	if !page {
		return "", true
	}
	if !scopedStem(stem) {
		return "", true
	}
	return stem, true
}

// notAScopeRecord refuses a file of the scope directory that is no record.
func notAScopeRecord(rel, fix string) *opererr.Error {
	return opererr.New(rel+" is not a scope record",
		"that directory holds one record per numbered RFC, named for it as rfc7600.md is, and its README", fix)
}

// scopeRecordProblem answers what is wrong with the record of stem as the tree
// leaves reads holds it: its form, or what it contradicts. nil means it stands.
// The caller MUST ask leaves.failed before it uses the answer.
func scopeRecordProblem(leaves *trackedLeaves, stem, text string) *opererr.Error {
	record, problem := parseScopeRecord(text, stem, scopeRelOf(stem))
	if problem != nil {
		return problem
	}
	return scopeContradiction(leaves, &record)
}

// judgeScopeRecords answers the refusal of the scope records change carries or
// removes, or "" when it accepts them. stillCited answers whether shipped Go of
// the tree the commit leaves cites the RFC; it is asked only for a record whose
// removal would leave the RFC unaccounted for.
//
// The receipt is read from the checkout, because git never carries it.
func judgeScopeRecords(change changecheck.Change, stillCited func(stem string) (bool, error)) (string, error) {
	leaves := &trackedLeaves{source: CommitLeaves(change)}
	parent := &trackedLeaves{source: LeavesReader(change.Before)}
	checkout := &trackedLeaves{source: treeLeaves(change.Root)}
	var refusals []string
	for _, rel := range slices.Sorted(slices.Values(change.Paths)) {
		problem := carriedScopeProblem(leaves, parent, checkout, rel)
		if err := firstFailure(parent, leaves, checkout); err != nil {
			return "", err
		}
		if problem != nil {
			refusals = append(refusals, problem.Error())
		}
	}
	for _, rel := range slices.Sorted(slices.Values(change.Removed)) {
		stem, _ := scopeRecordAt(rel)
		if stem == "" {
			continue
		}
		account := leaves.account(stem)
		if leaves.failed != nil {
			return "", leaves.failed
		}
		if account.Accounted() {
			continue
		}
		cited, err := stillCited(stem)
		if err != nil {
			return "", err
		}
		if !cited {
			continue
		}
		refusals = append(refusals, opererr.New("this commit removes "+rel+", and shipped Go still cites "+stem,
			"nothing else accounts for the RFC: "+account.Detail,
			"take `remove "+rel+"` out of this commit. When the decision has changed, "+scopeRewriteFix(stem)).Error())
	}
	return strings.Join(refusals, refusalSeparator), nil
}

// carriedScopeProblem answers what is wrong with one carried path, nil when it
// is no scope record, when the commit leaves the record as the parent had it, or
// when the record stands and its receipt matches it.
func carriedScopeProblem(leaves, parent, checkout *trackedLeaves, rel string) *opererr.Error {
	stem, inside := scopeRecordAt(rel)
	// refuse-by-default: guards judgeScopeRecords -- a path outside the scope directory is another judge's
	if !inside {
		return nil
	}
	if stem == "" {
		return notAScopeRecord(rel, "take `file "+rel+"` out of this commit")
	}
	text := leaves.carried(rel)
	if before, held := parent.text(rel); held && before == text {
		return nil
	}
	if problem := scopeRecordProblem(leaves, stem, text); problem != nil {
		return problem
	}
	receipt := scopeReceiptRelOf(stem)
	recorded, held := checkout.text(receipt)
	if held && recorded == scopeReceipt(stem, text) {
		return nil
	}
	found := "has no receipt, " + receipt
	if held {
		found = "does not match its receipt, " + receipt
	}
	return opererr.New(rel+" "+found,
		"only `./le rfc scope`, run from Thomas's terminal, writes both, so a record without its receipt is not his decision",
		scopeRewriteFix(stem))
}

// judgeSummaryScope answers the refusal of the summaries of numbered RFCs that
// change adds, or moves into a state the published count leaves out, without the
// scope record that decides it. It answers "" when it accepts them.
//
// A summary that moves within standards/rfc/short/ keeps its RFC, so it is
// compared with the text it had at the path the commit removes. One the parent
// holds in the state it keeps is settled, and is not judged. A summary that does
// not parse is read for the state its Meta table still spells (declaredState).
// Refusing it for its form belongs to judgeSummaries, and so does refusing one
// that leaves its enrolment (leavesEnrolment).
func judgeSummaryScope(change changecheck.Change) (string, error) {
	leaves := &trackedLeaves{source: CommitLeaves(change)}
	parent := &trackedLeaves{source: LeavesReader(change.Before)}
	var refusals []string
	for _, rel := range slices.Sorted(slices.Values(change.Paths)) {
		stem := strings.TrimSuffix(path.Base(rel), ".md")
		if !IsRFC(stem) {
			continue
		}
		if rel != summaryRelOf(stem) {
			continue
		}
		before, held := parent.text(rel)
		if !held {
			before, held = movedSummary(parent, change.Removed, stem)
		}
		text := leaves.carried(rel)
		problem := summaryScopeProblem(leaves, stem, text, before, held)
		withdrawn := held && leavesEnrolment(parent, leaves, stem, before, text)
		if err := firstFailure(parent, leaves); err != nil {
			return "", err
		}
		if withdrawn {
			continue
		}
		if problem != nil {
			refusals = append(refusals, problem.Error())
		}
	}
	return strings.Join(refusals, refusalSeparator), nil
}

// leavesEnrolment reports whether an edit takes an enrolled summary out of its
// enrolment. unenrolledSummary refuses that edit with or without a scope record,
// so a second refusal that asks for the record would name a fix that fixes
// nothing. A side that does not parse is not one unenrolledSummary reads.
func leavesEnrolment(parent, leaves *trackedLeaves, stem, before, text string) bool {
	rel := summaryRelOf(stem)
	was, problem := parent.summaryMeta(before, stem, rel)
	// refuse-by-default: guards judgeSummaryScope -- false keeps its refusal
	if problem != "" {
		return false
	}
	now, problem := leaves.summaryMeta(text, stem, rel)
	// refuse-by-default: guards judgeSummaryScope -- false keeps its refusal
	if problem != "" {
		return false
	}
	return was.Enrolled() && !now.Enrolled()
}

// movedSummary answers the parent's text of stem's summary at another path under
// standards/rfc/short/ that the commit removes, and false when it removes none.
func movedSummary(parent *trackedLeaves, removed []string, stem string) (string, bool) {
	for _, rel := range removed {
		if !strings.HasPrefix(rel, summaryRel+"/") {
			continue
		}
		if path.Base(rel) == stem+".md" {
			return parent.text(rel)
		}
	}
	return "", false
}

// summaryScopeProblem judges one carried summary against the scope record. held
// is whether the parent had a summary of the RFC, whose text is before.
func summaryScopeProblem(leaves *trackedLeaves, stem, text, before string, held bool) *opererr.Error {
	rel := summaryRelOf(stem)
	state, uncounted := declaredState(text, stem)
	entry := rel + " is a new summary"
	if held {
		if keepsItsScope(before, stem, uncounted) {
			return nil
		}
		entry = rel + " moves to " + state
	}
	record := scopeRelOf(stem)
	recorded, decided := leaves.text(record)
	if !decided {
		return opererr.New(entry+", and Thomas has not decided on the scope of "+stem+": "+record+" does not exist",
			"whether an RFC is in scope is his decision, and a summary that settles it alone takes its place",
			"ask him, and carry in this commit the record he writes from his own terminal with this line:\n"+scopeCommandLine(stem))
	}
	decision, problem := parseScopeRecord(recorded, stem, record)
	if problem != nil {
		return problem
	}
	if problem := scopeContradiction(leaves, &decision); problem != nil {
		return problem
	}
	if uncounted && decision.Profile != scopeNone {
		return opererr.New(rel+" declares "+state+", and "+record+" puts the RFC in the profile "+decision.Profile,
			"that state leaves the RFC out of the published count, and Thomas decided that it counts",
			"finish the summary in that profile with /ze-rfc. When he now keeps the RFC out of scope, he runs this from his own terminal with "+
				scopeNone+" as the profile:\n"+scopeCommandLine(stem))
	}
	return nil
}

// keepsItsScope reports whether an edit of a summary leaves its scope as the
// parent had it: it does not enter a state the published count leaves out, or
// it was already in one.
func keepsItsScope(before, stem string, uncounted bool) bool {
	if uncounted {
		_, was := declaredState(before, stem)
		return was
	}
	return true
}

// declaredState answers the state the Meta table of a summary spells, as
// uncountedMeta does, and also for a table ParseMeta refuses. Both sides of an
// edit are read with it, so the repair of a broken summary keeps the state the
// broken table declared, and an author who breaks an enrolled summary, or edits
// one already broken, cannot move it out of scope in either step. A table whose
// rows cannot be read at all is in no state, so its repair out of scope needs
// the record: nothing shows that the RFC was out of scope before.
func declaredState(text, stem string) (state string, uncounted bool) {
	rows, err := metaRows(text, summaryRelOf(stem))
	if err != nil {
		// refuse-by-default: guards keepsItsScope -- a parent in no state keeps none, so the move needs his record
		return "", false
	}
	declared := Meta{Implementation: implementationZe}
	for _, row := range rows {
		switch row.Label {
		case metaEnrolment:
			declared.Enrolment = row.Value
		case metaImplementation:
			if implementationKinds[row.Value] {
				declared.Implementation = row.Value
			}
		}
	}
	return uncountedMeta(&declared)
}

// uncountedState reports whether text is the summary of a numbered RFC that is
// accounted for and leaves the published count, so that its rows owe nothing. It
// is false for a summary that does not parse, which is in no state, and for a
// draft or a contract of another publisher: anyone can write such a state there,
// while a numbered RFC enters it only with Thomas's record (judgeSummaryScope).
func uncountedState(text, stem string) bool {
	// refuse-by-default: guards gapCorpus.owes and lostRequirements -- a row that is not excused is judged
	if !IsRFC(stem) {
		return false
	}
	meta, err := ParseMeta(text, stem, summaryRelOf(stem))
	if err != nil {
		// refuse-by-default: guards gapCorpus.owes and lostRequirements -- a summary nobody can parse accounts for nothing (accountUnparsed)
		return false
	}
	_, uncounted := uncountedMeta(&meta)
	return uncounted
}

// uncountedMeta answers the state a Meta table spells that the published count
// leaves out, and false when it spells none.
func uncountedMeta(meta *Meta) (state string, uncounted bool) {
	if !implementationCounts(meta.Implementation) {
		return metaImplementation + " " + meta.Implementation, true
	}
	switch meta.Enrolment {
	case dispositionOutOfScope, dispositionNonNormative, dispositionSourceRestricted:
		return metaEnrolment + " " + meta.Enrolment, true
	}
	return "", false
}

// carried answers the text of a path the commit carries. A path it names and
// holds no text of is a read that failed, which failed then reports.
func (l *trackedLeaves) carried(rel string) string {
	text, held := l.text(rel)
	if held {
		return text
	}
	if l.failed == nil {
		l.failed = opererr.New("the commit carries "+rel+" and holds no text of it",
			"a check that could not read its input has judged nothing",
			"prepare the commit again from the files as they stand")
	}
	return ""
}

// firstFailure answers the read that failed first in the first of the trees that
// holds one. A caller names the trees in the order it reads them, so the error
// names the input that stopped the judgment.
func firstFailure(trees ...*trackedLeaves) error {
	for _, tree := range trees {
		if tree.failed != nil {
			return tree.failed
		}
	}
	return nil
}
