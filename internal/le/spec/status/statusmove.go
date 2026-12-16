// Design: docs/contributing/spec-workflow.md -- a design Thomas approved moves to ready without the read gates
// Related: specstatus.go -- MetadataStatus, the reader of the Status row
// Related: ../path/metadata.go -- MetadataSpan and MetadataRowField, the metadata table the Status row sits in
// Related: relocation.go -- Relocated, the sibling rule of a write that edits no design

package specstatus

import (
	"strings"

	specpath "github.com/ze-software/ze/internal/le/spec/path"
)

// fieldStatus is the metadata row that names a spec's lifecycle state.
const fieldStatus = "Status"

// MovesOnlyToReady answers whether after is before with nothing changed but
// the value of its one metadata Status row, from design to ready: both texts
// hold the same number of lines and differ on exactly one line, which is the
// Status row of the metadata table on both sides, reading design before and
// ready after. It is the edit that marks a design Thomas approved ready
// (ai/META-DECISIONS.md, "How agents work"). Every other write answers false,
// an Updated row changed beside it included, so a gate that stands aside for
// this edit judges every other write as before. An error is a Status that
// MetadataStatus cannot read on either side, never "no move".
func MovesOnlyToReady(before, after string) (bool, error) {
	was, err := MetadataStatus(before)
	if err != nil {
		return false, err
	}
	now, err := MetadataStatus(after)
	if err != nil {
		return false, err
	}
	if was != statusDesign {
		return false, nil
	}
	if now != statusReady {
		return false, nil
	}
	beforeLines := strings.Split(before, "\n")
	afterLines := strings.Split(after, "\n")
	if len(beforeLines) != len(afterLines) {
		return false, nil
	}
	changed := -1
	for index := range beforeLines {
		if beforeLines[index] == afterLines[index] {
			continue
		}
		if changed >= 0 {
			return false, nil
		}
		changed = index
	}
	first, end, _ := specpath.MetadataSpan(beforeLines)
	if changed < first {
		return false, nil
	}
	if changed >= end {
		return false, nil
	}
	field, _, _ := specpath.MetadataRowField(beforeLines[changed])
	if field != fieldStatus {
		return false, nil
	}
	field, _, _ = specpath.MetadataRowField(afterLines[changed])
	return field == fieldStatus, nil
}
