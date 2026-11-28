// Design: docs/contributing/spec-workflow.md -- a closed spec is cited by its name and the commit that closed it
// Related: specpath.go -- ReferenceExpression, the path form a closed citation replaces
// Related: ../status/closedcitation.go -- ClosedIn and ClosingCommit, the git reads that prove one true

package specpath

import (
	"path"
	"regexp"
	"strconv"
	"strings"
)

// ClosedCommitDigits is the shortest commit name a closed citation carries:
// git's abbreviation at --abbrev=10, which git lengthens when ten digits are
// ambiguous.
const ClosedCommitDigits = 10

// closedCitationPattern matches one closed citation, the whole text, and
// captures its commit.
var closedCitationPattern = regexp.MustCompile(`^` + ClosedCitationExpression() + `$`)

// ClosedCitation answers the text that cites the spec once filed at target
// after commit closed it and deleted the file: the spec's file name without
// its suffix, quoted, then the closing commit. For
// plan/release/fixes/spec-x.md closed in 2d509d3946 it answers
// "`spec-x` (closed in 2d509d3946)". This is the one statement of the form:
// the relocation rule (internal/le/spec/status, Relocated) accepts this text
// in place of a path, and le spec citation prints it as the repair of a
// dangling path.
func ClosedCitation(target, commit string) string {
	name := strings.TrimSuffix(path.Base(target), nameSuffix)
	return "`" + name + "` (closed in " + commit + ")"
}

// ClosedCitationExpression answers the regular expression of a closed
// citation as ClosedCitation writes it, with one capture, the commit: lower
// case hexadecimal, at least ClosedCommitDigits digits and at most a full
// SHA-1. No match of it holds a slash, so no match of ReferenceExpression
// overlaps one.
func ClosedCitationExpression() string {
	return "`" + regexp.QuoteMeta(namePrefix) + "[a-z0-9][a-z0-9-]*` \\(closed in ([0-9a-f]{" +
		strconv.Itoa(ClosedCommitDigits) + ",40})\\)"
}

// ClosedCommit answers the commit text, all of it a closed citation, names,
// and false for text that is not exactly one closed citation.
func ClosedCommit(text string) (commit string, closed bool) {
	match := closedCitationPattern.FindStringSubmatch(text)
	if match == nil {
		return "", false
	}
	return match[1], true
}
