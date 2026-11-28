// Design: docs/contributing/spec-workflow.md -- a relocation re-files a spec and edits no design
// Related: specstatus.go -- metaSpan and rowField, the metadata table the re-filing rows sit in
// Related: ../path/specpath.go -- ReferenceExpression and Cited, what a citation of a spec is and the path it names
// Related: ../path/closure.go -- relocatedSpecs, the same move read from a commit's file population

package specstatus

import (
	"path"
	"regexp"
	"slices"
	"strings"

	specpath "github.com/ze-software/ze/internal/le/spec/path"
)

// specReference matches a spec's path as prose cites it, from the checkout
// root or relative to the citing file (specpath.Cited resolves the second).
var specReference = regexp.MustCompile(specpath.ReferenceExpression())

// refiledFields are the metadata rows a move between buckets rewrites: where
// the work ranks in its new queue, and why it belongs there.
var refiledFields = [...]string{FieldPriority, FieldReleaseReason}

// The two re-filing fields, as the metadata table names them.
const (
	FieldPriority      = "Priority"
	FieldReleaseReason = "Release reason"
)

// Priority is one value of the Priority row: its name and the work it ranks.
type Priority struct {
	Name    string
	Meaning string
}

// priorities is the one declaration of the Priority vocabulary, most urgent
// first. docs/contributing/spec-workflow.md, "Spec status vocabulary",
// describes each rank;
// le spec move offers these values and the roadmap orders by them.
var priorities = [...]Priority{
	{"P0", "security, data loss or fail-open"},
	{"P1", "routing, configuration or lifecycle correctness"},
	{"P2", "release proof or delivery, or a release-independent proposal"},
	{"P3", "post-release work"},
}

// Priorities answers the Priority vocabulary, most urgent first. The caller
// owns the slice.
func Priorities() []Priority { return slices.Clone(priorities[:]) }

// PriorityRank answers the position of name in the Priority vocabulary, most
// urgent first, and false for a name the vocabulary does not hold.
func PriorityRank(name string) (rank int, ranked bool) {
	for index := range priorities {
		if priorities[index].Name == name {
			return index, true
		}
	}
	return 0, false
}

// RefileRow answers text with the value of the metadata row that names field
// replaced by value, and false when the metadata table holds no such row. The
// row keeps its first cell as written, so Relocated reads the same field on
// both sides. field MUST be a re-filing field, because no other row may change
// in a relocation, and value MUST hold no `|` and no line break; a caller that
// passes either is a Ze defect.
func RefileRow(text, field, value string) (string, bool) {
	if !slices.Contains(refiledFields[:], field) {
		panic("BUG: specstatus.RefileRow: " + field + " is not a row a relocation may rewrite")
	}
	if strings.ContainsAny(value, "|\r\n") {
		panic("BUG: specstatus.RefileRow: the value would break the metadata table")
	}
	lines := strings.Split(text, "\n")
	first, end, _ := metaSpan(lines)
	for index := first; index < end; index++ {
		named, _, separated := rowField(lines[index])
		if !separated {
			continue
		}
		if named != field {
			continue
		}
		lines[index] = refiledCell(lines[index], value)
		return strings.Join(lines, "\n"), true
	}
	return text, false
}

// refiledCell answers row with its value cell replaced by value: the row up to
// and including the pipe that closes its first cell, then the value, then
// the rest of the row from the pipe that closes the value cell, so a cell
// after it stays as written. A row whose value cell has no closing pipe gets
// one. A carriage return the row ended with stays. rowField has already found
// the pipe that closes the first cell.
func refiledCell(row, value string) string {
	ending := ""
	if strings.HasSuffix(row, "\r") {
		ending = "\r"
		row = row[:len(row)-1]
	}
	body := strings.TrimLeft(row, " \t")
	lead := row[:len(row)-len(body)]
	if strings.HasPrefix(body, "|") {
		lead += "|"
		body = body[1:]
	}
	separator := strings.IndexByte(body, '|')
	rest := body[separator+1:]
	closing := strings.IndexByte(rest, '|')
	if closing < 0 {
		return lead + body[:separator+1] + " " + value + " |" + ending
	}
	return lead + body[:separator+1] + " " + value + " " + rest[closing:] + ending
}

// Relocated judges whether after is before with nothing changed but where
// specs are filed, and answers the metadata rows the change rewrote, as it
// wrote them. It is the one statement of what a relocation may change: the
// write hooks (internal/le/hookruntime), the commit gate (internal/le/commit)
// and le spec move (internal/le/spec/move), which holds every text it writes
// to it, all ask it, so none holds a copy.
//
// The two texts hold the same number of lines, and every line that differs is
// one of two kinds. A citation line differs only in the spec paths it cites:
// each rewritten path names the same spec file as before, at a current bucket
// path holds confirms. A rewritten path may be relative: it is read from file,
// the root-relative path after is written at (specpath.Cited), so a citation
// written as ../features/spec-x.md is judged as the path it names. A citation
// a line keeps unchanged is not judged, even in a text that moves: what it
// names there is the citation checker's question. A re-filing row, accepted
// only when moves says the spec itself changes bucket, is the Priority or the
// Release reason row of the metadata
// table, with the same field on both sides. Every other difference is an edit
// of the design and answers false: a Status change, a line added or removed,
// a word of prose. A text that does not move and differs in no line answers
// false too: it re-files nothing.
//
// holds answers whether a spec is filed at a current bucket path once the
// change lands. Each caller reads the side it can see: the working tree for a
// hook, the commit's population for the commit gate. The rows are the only
// prose a relocation adds, so a caller that judges added prose judges them.
func Relocated(before, after, file string, moves bool, holds func(path string) bool) (rows []string, only bool) {
	old := strings.Split(before, "\n")
	proposed := strings.Split(after, "\n")
	if len(old) != len(proposed) {
		return nil, false
	}
	// The range of metadata rows stays empty for a text that does not move,
	// and for one with no metadata table, so no row of either is re-filed.
	first, end := 0, 0
	if moves {
		first, end, _ = metaSpan(old)
	}
	differing := 0
	for index, line := range old {
		written := proposed[index]
		if line == written {
			continue
		}
		differing++
		if recited(line, written, file, holds) {
			continue
		}
		if index < first {
			return nil, false
		}
		if index >= end {
			return nil, false
		}
		if !refiledRow(line, written) {
			return nil, false
		}
		rows = append(rows, written)
	}
	// The committed text written unchanged in another bucket is the plainest
	// move. A text that stays where it is and differs in no line re-files
	// nothing, so it is no relocation: a write that changes nothing is judged
	// by every gate, as it was before this rule.
	if moves {
		return rows, true
	}
	return rows, differing != 0
}

// refiledRow reports whether row and written are the same re-filing field of
// the metadata table. A row turned into another field is an edit: the field a
// row names is part of the design's record, and only its value is re-filed.
func refiledRow(row, written string) bool {
	field, _, separated := rowField(row)
	if !separated {
		return false
	}
	other, _, separated := rowField(written)
	if !separated {
		return false
	}
	if field != other {
		return false
	}
	return slices.Contains(refiledFields[:], field)
}

// recited reports whether written, a line of the text at file, is line with
// nothing changed but the bucket of the specs it cites: the text around the
// citations is equal, and each citation is refiled. A line that cites no spec
// has no citation to re-file, so any difference in it is an edit.
func recited(line, written, file string, holds func(path string) bool) bool {
	cited := specReference.FindAllStringIndex(line, -1)
	rewritten := specReference.FindAllStringIndex(written, -1)
	if len(cited) != len(rewritten) {
		return false
	}
	from, to := 0, 0
	for index, span := range cited {
		other := rewritten[index]
		if line[from:span[0]] != written[to:other[0]] {
			return false
		}
		if !refiled(line[span[0]:span[1]], written[other[0]:other[1]], file, holds) {
			return false
		}
		from, to = span[1], other[1]
	}
	return line[from:] == written[to:]
}

// refiled reports whether to, as the text at file cites it, is where the spec
// cited at from is filed: the citation unchanged, or the same file name at a
// current bucket path holds confirms. to is resolved from file first
// (specpath.Cited), so a relative citation names the path it resolves to. A
// path in a retired directory is never where a spec is filed, and neither is
// one that resolves outside every recognized directory.
func refiled(from, to, file string, holds func(path string) bool) bool {
	if from == to {
		return true
	}
	if path.Base(from) != path.Base(to) {
		return false
	}
	target, cited := specpath.Cited(file, to)
	if !cited {
		return false
	}
	if !specpath.IsSpec(target) {
		return false
	}
	return holds(target)
}
