// Design: docs/contributing/spec-workflow.md -- a relocation re-files a spec and edits no design
// Related: ../path/metadata.go -- MetadataSpan and MetadataRowField, the metadata table the re-filing rows sit in
// Related: ../path/specpath.go -- ReferenceExpression and Cited, what a citation of a spec is and the path it names
// Related: ../path/closure.go -- relocatedSpecs, the same move read from a commit's file population
// Related: ../path/closedcitation.go -- ClosedCitation, the form that may replace the path of a closed spec
// Related: closedcitation.go -- ClosedIn, the git reads a caller's Closed check makes

package specstatus

import (
	"path"
	"regexp"
	"slices"
	"strings"

	specpath "github.com/ze-software/ze/internal/le/spec/path"
)

// specCitation matches one citation of a spec on a line: a closed citation
// (specpath.ClosedCitation), or a spec's path as prose cites it, from the
// checkout root or relative to the citing file (specpath.Cited resolves the
// second). The closed form comes first and holds no slash, so the two never
// overlap.
var specCitation = regexp.MustCompile(specpath.ClosedCitationExpression() + `|` + specpath.ReferenceExpression())

// Closed answers whether commit closed the spec once filed at target, and
// deleted it, as the asker can see the repository: specstatus.ClosedIn over
// the asker's HEAD. A check that cannot answer answers false.
type Closed func(target, commit string) bool

// refiledFields are the metadata rows a move between buckets rewrites: where
// the work ranks in its new queue, and why it belongs there.
var refiledFields = [...]string{FieldPriority, FieldReleaseReason}

// The two re-filing fields, as the metadata table names them.
const (
	FieldPriority      = "Priority"
	FieldReleaseReason = "Release reason"
)

// FieldSubsystem is the metadata row naming the component a spec belongs to,
// as an id of website/data/release-components.json. It is not a re-filing
// field: a relocation leaves it as written.
const FieldSubsystem = "Subsystem"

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
	first, end, _ := specpath.MetadataSpan(lines)
	for index := first; index < end; index++ {
		named, _, separated := specpath.MetadataRowField(lines[index])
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
// one. A carriage return the row ended with stays. specpath.MetadataRowField has already found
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
// path holds confirms, or is replaced by the closed citation of that spec
// (specpath.ClosedCitation) when holds files nothing at the path and closed,
// the caller's git check, confirms the named commit deleted it. With no closed
// check the replacement is an edit. A rewritten path may be relative: it is read from file,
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
//
// closed is the caller's check of a closed citation, at most one. It is
// optional so le spec move, which never writes one, passes none.
func Relocated(before, after, file string, moves bool, holds func(path string) bool, closed ...Closed) (rows []string, only bool) {
	if len(closed) > 1 {
		panic("BUG: specstatus.Relocated: more than one closed-citation check")
	}
	var closing Closed
	if len(closed) == 1 {
		closing = closed[0]
	}
	old := strings.Split(before, "\n")
	proposed := strings.Split(after, "\n")
	if len(old) != len(proposed) {
		return nil, false
	}
	// The range of metadata rows stays empty for a text that does not move,
	// and for one with no metadata table, so no row of either is re-filed.
	first, end := 0, 0
	if moves {
		first, end, _ = specpath.MetadataSpan(old)
	}
	differing := 0
	for index, line := range old {
		written := proposed[index]
		if line == written {
			continue
		}
		differing++
		if recited(line, written, file, holds, closing) {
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
	field, _, separated := specpath.MetadataRowField(row)
	if !separated {
		return false
	}
	other, _, separated := specpath.MetadataRowField(written)
	if !separated {
		return false
	}
	if field != other {
		return false
	}
	return slices.Contains(refiledFields[:], field)
}

// recited reports whether written, a line of the text at file, is line with
// nothing changed but where the specs it cites are filed: the text around the
// citations is equal, and each citation is refiled, or, when closing is
// given, replaced by the closed citation of a closed spec. A line that cites
// no spec has no citation to re-file, so any difference in it is an edit.
func recited(line, written, file string, holds func(path string) bool, closing Closed) bool {
	cited := citations(line)
	rewritten := citations(written)
	if len(cited) != len(rewritten) {
		return false
	}
	from, to := 0, 0
	for index, span := range cited {
		other := rewritten[index]
		before := line[from:span[0]]
		if before != written[to:other[0]] {
			return false
		}
		citation, replacement := line[span[0]:span[1]], written[other[0]:other[1]]
		if !recitation(citation, replacement, file, holds, closing, linkTarget(before)) {
			return false
		}
		from, to = span[1], other[1]
	}
	return line[from:] == written[to:]
}

// citations answers the span of every citation of a spec on line, in order.
// A path quoted in backticks of its own spans its backticks too, so that the
// closed citation, which carries its own, can replace it with the text around
// it unchanged. A backtick another span already took is not taken again.
func citations(line string) [][]int {
	spans := specCitation.FindAllStringIndex(line, -1)
	taken := 0
	for _, span := range spans {
		if line[span[0]] == '`' {
			taken = span[1]
			continue
		}
		if span[0] > taken {
			if span[1] < len(line) {
				if line[span[0]-1] == '`' {
					if line[span[1]] == '`' {
						span[0]--
						span[1]++
					}
				}
			}
		}
		taken = span[1]
	}
	return spans
}

// linkTarget reports whether a citation that follows before is the target of
// a Markdown link, where the closed citation would break the link.
func linkTarget(before string) bool { return strings.HasSuffix(before, "](") }

// recitation reports whether replacement, a citation of the text at file, may
// stand where citation stood: the same citation, the same path quoted the same
// way and refiled, or the closed citation of the spec citation names.
func recitation(citation, replacement, file string, holds func(path string) bool, closing Closed, linked bool) bool {
	if citation == replacement {
		return true
	}
	if _, closed := specpath.ClosedCommit(citation); closed {
		// A closed citation turned into a path, or into another commit, is
		// an edit: the closure it records is a fact of the design's history.
		return false
	}
	cited, quoted := unquoted(citation)
	if commit, closed := specpath.ClosedCommit(replacement); closed {
		if linked {
			return false
		}
		return closedReplacement(cited, replacement, commit, file, holds, closing)
	}
	rewritten, requoted := unquoted(replacement)
	if quoted != requoted {
		return false
	}
	return refiled(cited, rewritten, file, holds)
}

// unquoted answers a citation's path without the backticks that quote it,
// and whether it had them.
func unquoted(citation string) (cited string, quoted bool) {
	if len(citation) > 1 {
		if strings.HasPrefix(citation, "`") {
			if strings.HasSuffix(citation, "`") {
				return citation[1 : len(citation)-1], true
			}
		}
	}
	return citation, false
}

// closedReplacement reports whether replacement, the closed citation naming
// commit, is how the text at file may now cite the spec cited names: it is
// the form specpath.ClosedCitation writes for that spec and that commit, no
// spec is filed at the path, and closing confirms the commit deleted it.
func closedReplacement(cited, replacement, commit, file string, holds func(path string) bool, closing Closed) bool {
	// refuse-by-default: guards Relocated -- a caller that passes no closed
	// check cannot prove the closure, so the replacement is judged as an edit.
	if closing == nil {
		return false
	}
	target, isCitation := specpath.Cited(file, cited)
	if !isCitation {
		return false
	}
	if replacement != specpath.ClosedCitation(target, commit) {
		return false
	}
	if holds(target) {
		return false
	}
	return closing(target, commit)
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
