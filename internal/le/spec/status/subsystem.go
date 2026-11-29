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
