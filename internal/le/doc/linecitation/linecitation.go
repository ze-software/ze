// Design: docs/architecture/core-design.md -- native edit hook policy
// Related: ../../hookruntime/writeedit.go -- writeLineCitation, the Write and Edit gate that asks Find
// Related: ../../spec/move/move.go -- refileRows, which asks Find of the Release reason a move writes

// Package linecitation finds the line-number citations repository prose must
// not carry: a file path followed by `:<line>` and a URL ending in a `#L<line>`
// anchor. A line number goes stale with the next edit above it, so prose cites
// the file and the symbol instead (ai/rules/writing.md). The one exemption is a
// line of an RFC text under standards/rfc/full/, which never changes. This is the one
// statement of the rule: the write hook and every le action that writes prose
// ask it, so a text one accepts the other accepts too.
package linecitation

import (
	"regexp"
	"strings"
)

var (
	// fileLine matches a source or prose file followed by a line or a range.
	// Group 1 is the character before the file, group 2 the file.
	fileLine = regexp.MustCompile(`(^|[^A-Za-z0-9_])([A-Za-z0-9_./-]+\.(?:go|sh|md|mk|yang|ci|et|json|txt|c|h|cc|cpp|rs|java|ts|js)):[0-9]+(?:-[0-9]+)?`)
	// urlAnchor matches a URL whose fragment names a line or a range, in
	// either range form (#L3-9 or GitHub's #L3-L9). Group 1 is the fragment.
	urlAnchor = regexp.MustCompile(`https?://\S*?(#L\d+(?:-L?\d+)?)`)
)

// rfcText is the tree whose line numbers are stable: an RFC is never edited.
const rfcText = "standards/rfc/full/"

// Find answers each line-number citation line holds, in order: every file
// citation as matched, its surrounding space trimmed, then every URL citation
// as its line fragment. A citation of a file under standards/rfc/full/ is not answered.
func Find(line string) []string {
	var found []string
	for _, match := range fileLine.FindAllStringSubmatch(line, -1) {
		if strings.HasPrefix(match[2], rfcText) {
			continue
		}
		found = append(found, strings.TrimSpace(match[0]))
	}
	for _, match := range urlAnchor.FindAllStringSubmatch(line, -1) {
		found = append(found, match[1])
	}
	return found
}

// Strip answers line with the line part of every citation Find answers
// removed: the file and the URL stay, so the text still names what it cited.
func Strip(line string) string {
	line = fileLine.ReplaceAllStringFunc(line, func(match string) string {
		parts := fileLine.FindStringSubmatch(match)
		if strings.HasPrefix(parts[2], rfcText) {
			return match
		}
		return parts[1] + parts[2]
	})
	return urlAnchor.ReplaceAllStringFunc(line, func(match string) string {
		parts := urlAnchor.FindStringSubmatch(match)
		return strings.TrimSuffix(match, parts[1])
	})
}
