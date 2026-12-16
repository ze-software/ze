// Design: docs/contributing/spec-workflow.md -- the metadata table every spec opens with
// Related: closure.go -- splitSpecs, which reads the Split from row of an added spec
// Related: ../status/specstatus.go -- metaRows, MetadataStatus and metaField, the inventory's readers of this table

package specpath

import (
	"regexp"
	"strings"
)

// metadataHeader matches the header row of a spec's metadata table.
var metadataHeader = regexp.MustCompile(`^\|\s*Field\s*\|\s*Value\s*\|`)

// MetadataSpan answers where the body rows of a spec's metadata table sit in
// lines, as the half-open range first to end, and whether the table was found.
// The range is empty when it was not.
//
// The scan is anchored on the "| Field | Value |" header row rather than on a
// line count, because plan/templates/TEMPLATE.md opens with a six-line
// authoring comment that pushes the table past any fixed window. It stops at
// the first "## " heading and at the first line that leaves the table, so the
// trailing header rows of the Assumptions, TDD and Interop tables further down
// the file are never matched. This is the one statement of the table's extent:
// the inventory (internal/le/spec/status) and the split rule (splitSpecs) both
// read it.
func MetadataSpan(lines []string) (first, end int, found bool) {
	for index, line := range lines {
		if strings.HasPrefix(line, "## ") {
			break
		}
		if !found {
			if metadataHeader.MatchString(line) {
				found = true
				first, end = index+1, index+1
			}
			continue
		}
		if !strings.HasPrefix(strings.TrimSpace(line), "|") {
			break
		}
		end = index + 1
	}
	return first, end, found
}

// MetadataRowField answers the field a metadata row names, the text after its
// first cell, and whether the row separates the two with a `|`.
func MetadataRowField(row string) (field, rest string, separated bool) {
	field, rest, separated = strings.Cut(strings.TrimPrefix(strings.TrimSpace(row), "|"), "|")
	return strings.TrimSpace(field), rest, separated
}
