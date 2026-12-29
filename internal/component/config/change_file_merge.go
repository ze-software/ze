// Design: docs/architecture/config/change-file-structural-ops.md -- when two renames of a session become one
// Overview: change_file.go -- the operations and their lines

package config

import (
	"slices"
	"strings"
)

// CoalesceRenameOps joins two renames of one session into one (`a` to `b` and
// `b` to `c` into `a` to `c`) when neither is saved and no operation between
// them names either name. The joined rename stands at the place of the first,
// so it would pass an operation that frees or takes one of the names.
//
// saved holds the operations that the shared draft already has, nil when it has
// none. The draft knows a saved operation by its line, so the line must stay.
// Equal lines are counted: with one saved, the first in ops is that one.
//
// Nothing is joined beside a creation record: the replay needs the intermediate
// addresses to clean up what was saved and to move the metadata.
func CoalesceRenameOps(ops, saved []StructuralOp) []StructuralOp {
	if len(ops) <= 1 {
		return ops
	}
	if slices.ContainsFunc(ops, func(op StructuralOp) bool { return op.Type == StructuralOpCreateEntry }) {
		return ops
	}

	savedLines := make(map[string]int, len(saved))
	for i := range saved {
		savedLines[formatStructuralLine(saved[i])]++
	}
	result := make([]StructuralOp, 0, len(ops))
	isSaved := make([]bool, 0, len(ops)) // Says it of the same index in result.
	for i := range ops {
		line := formatStructuralLine(ops[i])
		held := savedLines[line] > 0
		if held {
			savedLines[line]--
		}
		if !held && joinRename(result, isSaved, ops[i]) {
			continue
		}
		result = append(result, ops[i])
		isSaved = append(isSaved, held)
	}

	filtered := result[:0]
	for i := range result {
		if !isSaved[i] && result[i].Type == StructuralOpRename && result[i].OldKey == result[i].NewKey {
			continue
		}
		filtered = append(filtered, result[i])
	}
	return filtered
}

// joinRename joins next, which is not saved, into the rename of result that it
// continues, and reports whether there is one it can be joined into.
func joinRename(result []StructuralOp, isSaved []bool, next StructuralOp) bool {
	if next.Type != StructuralOpRename {
		return false
	}
	for i := range result {
		first := &result[i]
		if isSaved[i] {
			continue
		}
		if !continuesRename(*first, next) {
			continue
		}
		if slices.ContainsFunc(result[i+1:], func(between StructuralOp) bool { return namesEntryOf(between, next) }) {
			continue // A later rename can have given another entry this name.
		}
		first.NewKey = next.NewKey
		return true
	}
	return false
}

// continuesRename reports whether the rename next takes the entry that first,
// an operation of the same session, renamed.
func continuesRename(first, next StructuralOp) bool {
	return first.Type == StructuralOpRename &&
		first.SessionKey() == next.SessionKey() &&
		slices.Equal(first.ParentPath, next.ParentPath) &&
		first.ListName == next.ListName &&
		first.NewKey == next.OldKey
}

// namesEntryOf reports whether op names the old or the new entry of rename,
// something inside one, or something that holds one. The member operations of
// the session that renames are not counted: the callers rewrite them to the new
// name after the join.
func namesEntryOf(op, rename StructuralOp) bool {
	if op.isMemberOp() && op.SessionKey() == rename.SessionKey() {
		return false
	}
	for _, named := range op.namedPaths() {
		for _, entry := range rename.namedPaths() {
			if pathsMeet(named, entry) {
				return true
			}
		}
	}
	return false
}

// namedPaths answers the token paths the operation is about: both entries of a
// rename or a copy, the moved entry and its reference, and one path for every
// other operation. The key of an entry
// that the operation itself names is one token, as its line holds it.
func (op StructuralOp) namedPaths() [][]string {
	path := func(last ...string) []string {
		return append(append(slices.Clone(op.ParentPath), op.ListName), last...)
	}
	// Every other operation names its path with ParentPath and ListName alone.
	//exhaustive:ignore
	switch op.Type {
	case "", StructuralOpRename, StructuralOpCopyEntry, StructuralOpInsertEntry:
		return [][]string{path(op.OldKey), path(op.NewKey)}
	case StructuralOpDeleteEntry:
		return [][]string{path(op.OldKey)}
	}
	return [][]string{path()}
}

// pathsMeet reports whether one path is the other, or holds it. A key of
// several leaves is one token in a rename (`fe80::1 interface eth0`) and one
// token for each word in a path. Without the schema the two are compared by
// their first word, so two entries that differ only later count as the same
// one, and two renames stay two.
func pathsMeet(a, b []string) bool {
	for i := range min(len(a), len(b)) {
		if a[i] == b[i] {
			continue
		}
		return strings.HasPrefix(a[i], QuoteIfNeeded(b[i])+" ") || strings.HasPrefix(b[i], QuoteIfNeeded(a[i])+" ")
	}
	return true
}
