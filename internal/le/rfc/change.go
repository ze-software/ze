// Design: docs/contributing/rfc-conformance-gates.md -- what a commit is refused for
// Related: register.go -- registers judgeChange as the `rfc check` change-set check
// Related: discriminate_commit.go -- judgeStaleRecords, the proof records a commit stales
// Related: scope_commit.go -- judgeScopeRecords and judgeSummaryScope, Thomas's decision on scope
// Related: summary_commit.go -- judgeSummaries, the form of a summary
// Related: publisher_commit.go -- judgePublisherSummaries, the rows of another publisher's summary
// Related: citation_commit.go -- judgeCitations, an RFC shipped Go starts to follow
//
// change.go joins the judges of one commit behind the one registered name.
// `./le rfc check` judges a whole tree. These judge only what a commit adds.
package rfc

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/le/commit/changecheck"
)

// refusalSeparator stands between two refusals of one commit. Each refusal is
// several lines, and a blank line shows where the next one starts.
const refusalSeparator = "\n\n"

// judgeChange answers every refusal of the commit, or "" when it accepts it. An
// error is a run that could not judge, and no refusal is then answered.
func judgeChange(change changecheck.Change) (string, error) {
	cited := &citationIndex{change: change}
	var refusals []string
	for _, judge := range []func() (string, error){
		func() (string, error) { return judgeStaleRecords(change) },
		func() (string, error) { return judgeScopeRecords(change, cited.left) },
		func() (string, error) { return judgeSummaries(change, cited.left) },
		func() (string, error) { return judgePublisherSummaries(change) },
		func() (string, error) { return judgeSummaryScope(change) },
		func() (string, error) { return judgeCitations(change, cited) },
	} {
		text, err := judge()
		if err != nil {
			return "", err
		}
		if text == "" {
			continue
		}
		// The two scope judges answer the same contradiction when a commit
		// carries a record and its summary, so a repeated refusal is dropped.
		for refusal := range strings.SplitSeq(text, refusalSeparator) {
			if !slices.Contains(refusals, refusal) {
				refusals = append(refusals, refusal)
			}
		}
	}
	return strings.Join(refusals, refusalSeparator), nil
}
