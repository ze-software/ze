// Design: docs/contributing/spec-workflow.md -- the Subsystem row, and the row-only edit the Existing Mechanisms gate does not judge
// Related: specstatus.go -- metaSpan and rowField, the metadata table the row sits in
// Related: relocation.go -- FieldSubsystem, and Relocated, which a row-only edit composes with

package specstatus

import "strings"

// SubsystemRows answers the value of every Subsystem row of text's metadata
// table, in order, each trimmed. A table with no such row answers none, and
// an empty row answers "". A row of the same shape further down the file is
// not read.
func SubsystemRows(text string) []string {
	lines := strings.Split(text, "\n")
	first, end, _ := metaSpan(lines)
	var values []string
	for _, line := range lines[first:end] {
		field, rest, separated := rowField(line)
		if !separated {
			continue
		}
		if field != FieldSubsystem {
			continue
		}
		value, _, _ := strings.Cut(rest, "|")
		values = append(values, strings.TrimSpace(value))
	}
	return values
}

// SubsystemAdded answers after with the one Subsystem row it added to the
// metadata table removed, and true, when before's metadata table holds no
// Subsystem row and after's holds exactly one. Otherwise it answers after
// unchanged and false. It judges nothing else: the caller compares the answer
// with before (a row-only edit answers before itself) or hands it to Relocated
// (a move that also adds the row), so the gates that let a re-filing pass let
// the row pass with it, and no other edit.
func SubsystemAdded(before, after string) (string, bool) {
	if len(SubsystemRows(before)) != 0 {
		return after, false
	}
	lines := strings.Split(after, "\n")
	first, end, _ := metaSpan(lines)
	added := -1
	for index := first; index < end; index++ {
		field, _, separated := rowField(lines[index])
		if !separated {
			continue
		}
		if field != FieldSubsystem {
			continue
		}
		if added >= 0 {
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
// without the block is the base SubsystemAdded compares the resolution with.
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
		field, _, separated := rowField(line)
		if !separated {
			return index, false
		}
		if field != FieldSubsystem {
			return index, false
		}
	}
	return len(lines), false
}
