// Design: docs/contributing/rfc-conformance-gates.md -- what a commit is refused for
// Overview: change.go -- the judges of one commit, in order
// Related: summary_commit.go -- lostRequirements, the one rule of a lost row
// Related: priority_export.go -- LoadRequirementStems, which reads the same summaries for a closure
// Related: roadmapcorpus.go -- isStandardsSummary, the shape of a summary's path
//
// publisher_commit.go refuses a commit that drops a requirement row from the
// summary of another publisher (standards/<publisher>/short/). `./le rfc check`
// does not read those summaries, so nothing else would notice, and a spec could
// then drop the gap it named. Enrolment, the walk and the public row are not
// judged: no gate and no figure reads them there. A draft or a contract kept in
// standards/rfc/short/ is judged here once its summary is removed, because
// `./le rfc check` no longer sees it either.
package rfc

import (
	"path"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/le/commit/changecheck"
)

// summaryAmong reads the summary of stem at the first of homes this tree holds,
// and answers that path. A tree that holds none answers a form with no text and
// no row, and "". The caller MUST ask failed before it uses the answer.
func (l *trackedLeaves) summaryAmong(homes []string, stem string) (summaryForm, string) {
	for _, rel := range homes {
		text, held := l.text(rel)
		if !held {
			continue
		}
		form := summaryForm{text: text, defects: map[summaryDefect]string{}}
		register, err := keywordRegisterOver(l.read, stem)
		if err == nil {
			form.rows, err = ParseSummaryText(text, stem, rel, register)
		}
		if err != nil {
			form.defects[summaryUnparsed] = err.Error()
			return form, rel
		}
		form.listed = true
		return form, rel
	}
	return summaryForm{listed: true}, ""
}

// judgePublisherSummaries answers one refusal per summary of another publisher
// that lost a row with no retirement paragraph, or "" when none did. It judges
// the removal of a draft or a contract from standards/rfc/short/ the same way. A stem
// names one document whatever its directory (LoadRequirementStems refuses two),
// so a summary that moves, out of standards/rfc/short/ too, is compared with the
// text it had where it stood. A summary that stops parsing is refused as well:
// its rows could be dropped under that cover, and be missing from the repair.
func judgePublisherSummaries(change changecheck.Change) (string, error) {
	homes := map[string][]string{}
	for _, rel := range slices.Concat(change.Paths, change.Removed) {
		if !isStandardsSummary(rel) {
			continue
		}
		stem := strings.TrimSuffix(path.Base(rel), ".md")
		if stemRE.MatchString(stem) {
			homes[stem] = append(homes[stem], rel)
		}
	}
	leaves := &trackedLeaves{source: CommitLeaves(change)}
	parent := &trackedLeaves{source: LeavesReader(change.Before)}
	var refusals []string
	for _, stem := range sortedKeysOf(homes) {
		inRFCStore := func(rel string) bool { return rel == summaryRelOf(stem) }
		if !slices.ContainsFunc(homes[stem], func(rel string) bool { return !inRFCStore(rel) }) {
			// judgeSummaries reads the RFC store, and removedSummary the removal of
			// a numbered RFC, which shipped Go cites. Nothing cites a draft or a
			// contract kept there, so its removal is judged by its rows, here.
			if IsRFC(stem) {
				continue
			}
			if _, stays := leaves.text(summaryRelOf(stem)); stays {
				continue
			}
		}
		was, held := parent.summaryAmong(homes[stem], stem)
		now, left := leaves.summaryAmong(homes[stem], stem)
		if err := firstFailure(parent, leaves); err != nil {
			return "", err
		}
		if held == "" {
			continue
		}
		rel := left
		if rel == "" {
			rel = held
		}
		refusal := lostRequirements(leaves, stem, rel, &now, &was)
		if problem, unread := now.defects[summaryUnparsed]; unread && !was.has(summaryUnparsed) {
			refusal = opererr.New(rel+" does not parse: "+problem,
				"nobody could tell which requirements it lost, and no spec that names an RFC gap could be closed",
				"correct "+rel+" as the first line says")
		}
		if leaves.failed != nil {
			return "", leaves.failed
		}
		if refusal != nil {
			refusals = append(refusals, refusal.Error())
		}
	}
	return strings.Join(refusals, refusalSeparator), nil
}
