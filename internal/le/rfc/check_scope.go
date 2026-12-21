// Design: docs/contributing/rfc-conformance-gates.md -- the whole-tree stage of the scope records
// Related: check.go -- the centralized check driver that runs this stage
// Related: scope_commit.go -- the commit judge, which alone asks for the receipt
//
// check_scope.go judges every scope record of a checkout: its form, and whether
// the tree contradicts it. It never asks for the receipt, which is an untracked
// file of Thomas's machine that CI does not hold.
package rfc

import (
	"errors"
	"io/fs"
	"os"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// checkScopeRecords refuses every file of standards/rfc/scope/ that is no record,
// every record with a fault of form, and every record the tree contradicts. A
// tree with no such directory holds no record, which is an answer.
func checkScopeRecords(tree string) ([]string, error) {
	entries, err := os.ReadDir(treePath(tree, scopeRel))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		var tb textbuf.Buffer
		return nil, parseErr(tb.Str(scopeRel).Str(": cannot read: ").Err(err))
	}
	leaves := &trackedLeaves{source: treeLeaves(tree)}
	var errs []string
	for _, entry := range entries {
		rel := scopeRel + "/" + entry.Name()
		stem, inside := scopeRecordAt(rel)
		if !inside {
			continue
		}
		if stem == "" {
			errs = append(errs, findingLine(notAScopeRecord(rel, "move "+rel+" out of the directory")))
			continue
		}
		text, _ := leaves.text(rel)
		problem := scopeRecordProblem(leaves, stem, text)
		if leaves.failed != nil {
			return nil, leaves.failed
		}
		if problem != nil {
			errs = append(errs, findingLine(problem))
		}
	}
	return errs, nil
}

// findingLine renders a refusal as the one line the check prints for each violation.
func findingLine(problem *opererr.Error) string {
	return problem.Problem() + ". " + strings.ReplaceAll(problem.Why()+". Fix: "+problem.Fix(), "\n", " ")
}

// checkSourcesReadable answers an error for the first summary whose RFC text is
// there and cannot be read. Every later stage asks only whether a text is held,
// so without this a text nobody could open would be reported as absent.
func checkSourcesReadable(tree string, summaries map[string]bool) error {
	leaves := treeLeaves(tree)
	for _, stem := range sortedSet(summaries) {
		if _, _, _, err := sourceTextOver(leaves, stem); err != nil {
			return err
		}
	}
	return nil
}
