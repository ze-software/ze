// Design: docs/contributing/spec-workflow.md -- the Subsystem and Split from rows, and the row-only edit the Existing Mechanisms gate does not judge
// Related: ../path/metadata.go -- MetadataSpan and MetadataRowField, the metadata table the row sits in
// Related: relocation.go -- FieldSubsystem, and Relocated, which a row-only edit composes with

package specstatus

import (
	"strings"

	specpath "github.com/ze-software/ze/internal/le/spec/path"
)

// SubsystemRows answers the value of every Subsystem row of text's metadata
// table, in order, each trimmed. A table with no such row answers none, and
// an empty row answers "". A row of the same shape further down the file is
// not read.
func SubsystemRows(text string) []string {
	return fieldRows(text, FieldSubsystem)
}

// fieldRows answers the value of every row of text's metadata table that
// names field, in order, each trimmed, as SubsystemRows describes.
func fieldRows(text, field string) []string {
	lines := strings.Split(text, "\n")
	first, end, _ := specpath.MetadataSpan(lines)
	var values []string
	for _, line := range lines[first:end] {
		named, rest, separated := specpath.MetadataRowField(line)
		if !separated {
			continue
		}
		if named != field {
			continue
		}
		value, _, _ := strings.Cut(rest, "|")
		values = append(values, strings.TrimSpace(value))
	}
	return values
}

// exemptRow is a metadata row a spec edit may add alone without editing a
// design: its field, whether its value is well formed, and whether it may also
// ride a move between buckets.
type exemptRow struct {
	field    string
	valid    func(rest string) bool
	withMove bool
}

// exemptRows are the rows ExemptRowAdded recognizes. The Subsystem row names
// the component the homepage countdown counts the spec in; the commit gate
// judges its value (components.Declared), so any value passes here, and it
// may ride a move (the release backfill). The Split from row names the spec
// this one was split from; it passes only with a value the split rule reads
// (specpath.SplitFromValue) and only alone, with no other changed line
// (Thomas, 2026-12-16), and the commit gate's split rule (specpath.ClosedStems)
// still judges the split it declares.
var exemptRows = []exemptRow{
	{field: FieldSubsystem, valid: func(string) bool { return true }, withMove: true},
	{field: specpath.SplitFromField, valid: func(rest string) bool {
		_, ok := specpath.SplitFromValue(rest)
		return ok
	}, withMove: false},
}

// ExemptRowAdded answers after with the one exempt row it added to the
// metadata table removed (exemptRows), whether that row may also ride a move,
// and true, when before's metadata table holds no row of that field and
// after's holds exactly one, with a well-formed value. Otherwise it answers
// after unchanged and false. One row at most is removed, so a write adding two
// exempt rows leaves one in the answer. It judges nothing else: the caller
// compares the answer with before (a row-only edit answers before itself) or,
// when withMove, hands it to Relocated (a move that also adds the row), so the
// gates that let a re-filing pass let the row pass with it, and no other edit.
func ExemptRowAdded(before, after string) (unrowed string, withMove, added bool) {
	for _, row := range exemptRows {
		if unrowed, added := rowAdded(before, after, row); added {
			return unrowed, row.withMove, true
		}
	}
	return after, false, false
}

// rowAdded answers after without its one row of row.field, and true, when
// before's metadata table holds no such row, after's holds exactly one, and
// row.valid accepts its value. A row of that field further down the file is
// not read.
func rowAdded(before, after string, row exemptRow) (string, bool) {
	if len(fieldRows(before, row.field)) != 0 {
		return after, false
	}
	lines := strings.Split(after, "\n")
	first, end, _ := specpath.MetadataSpan(lines)
	added := -1
	for index := first; index < end; index++ {
		field, rest, separated := specpath.MetadataRowField(lines[index])
		if !separated {
			continue
		}
		if field != row.field {
			continue
		}
		if added >= 0 {
			return after, false
		}
		if !row.valid(rest) {
			return after, false
		}
		added = index
	}
	if added < 0 {
		return after, false
	}
	return strings.Join(append(lines[:added:added], lines[added+1:]...), "\n"), true
}

// The lines git writes around a merge conflict: the open, the base of a
// three-way conflict, the split between the two sides, and the close.
const (
	conflictOpen  = "<<<<<<<"
	conflictBase  = "|||||||"
	conflictSplit = "======="
	conflictClose = ">>>>>>>"
)

// SubsystemConflictRemoved answers text without its one merge conflict over
// the Subsystem row: a block from a conflict open line to its close, whose
// every line between is a split line, a base line or a Subsystem row. A rebase
// that meets a Subsystem row written on each side leaves that block in the
// header table, and resolving it to one row adds no design, so the text
// without the block is the base ExemptRowAdded compares the resolution with.
// A text with no such block, or with two, answers itself and false.
func SubsystemConflictRemoved(text string) (string, bool) {
	lines := strings.Split(text, "\n")
	start, stop := -1, -1
	for index, line := range lines {
		if !strings.HasPrefix(line, conflictOpen) {
			continue
		}
		end, rowsOnly := subsystemConflictEnd(lines, index)
		if !rowsOnly {
			continue
		}
		if start >= 0 {
			return text, false
		}
		start, stop = index, end
	}
	if start < 0 {
		return text, false
	}
	return strings.Join(append(lines[:start:start], lines[stop+1:]...), "\n"), true
}

// subsystemConflictEnd answers the close line of the conflict block that opens
// at lines[open], and whether every line inside it is a split line, a base line
// or a Subsystem row. A block with no close, or with any other line, is not a
// conflict over the row alone.
func subsystemConflictEnd(lines []string, open int) (end int, rowsOnly bool) {
	for index := open + 1; index < len(lines); index++ {
		line := lines[index]
		if strings.HasPrefix(line, conflictClose) {
			return index, true
		}
		if strings.HasPrefix(line, conflictSplit) {
			continue
		}
		if strings.HasPrefix(line, conflictBase) {
			continue
		}
		field, _, separated := specpath.MetadataRowField(line)
		if !separated {
			return index, false
		}
		if field != FieldSubsystem {
			return index, false
		}
	}
	return len(lines), false
}
