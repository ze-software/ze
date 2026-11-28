// Design: docs/contributing/spec-workflow.md -- moving a spec between queues
// Related: move.go -- the prepared move this answer describes

package specmove

import (
	"path"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// subjectOctetsMax is the longest commit subject ./le commit create accepts.
const subjectOctetsMax = 72

// Report is one move that was written: where the spec went, the re-filing
// rows it rewrote, every file written, the relative citations the moved spec
// keeps although they no longer name what they named, and the commit line
// that lands the move. Problems holds each failure after every text was
// published, such as a derived artifact the move could not remove; the move
// is on disk all the same, and the commit line lands it.
type Report struct {
	From     string   `json:"from"`
	To       string   `json:"to"`
	Rows     []string `json:"rows"`
	Written  []string `json:"written"`
	Kept     []string `json:"kept"`
	Problems []string `json:"problems"`
	Commit   string   `json:"commit"`
}

// report answers the written move.
func (m *move) report() Report {
	written := make([]string, 0, len(m.edits))
	for _, change := range m.edits {
		written = append(written, change.path)
	}
	rows := m.rows
	if rows == nil {
		rows = []string{}
	}
	kept := m.kept
	if kept == nil {
		kept = []string{}
	}
	return Report{From: m.from, To: m.to, Rows: rows, Written: written, Kept: kept,
		Problems: []string{}, Commit: commitLine(m.from, m.to, written[1:])}
}

// Text renders the move and the command that lands it.
func (r Report) Text() string {
	var tb textbuf.Buffer
	tb.Str("spec move: wrote ").Str(r.From).Str(" at ").Str(r.To).Byte('\n')
	for _, row := range r.Rows {
		tb.Str("  re-filed row: ").Str(strings.TrimSpace(row)).Byte('\n')
	}
	tb.Str("files written (").Int(int64(len(r.Written))).Str("):\n")
	for _, file := range r.Written {
		tb.Str("  ").Str(file).Byte('\n')
	}
	if len(r.Kept) > 0 {
		tb.Str("relative citations kept as written, naming no filed spec from the new path:\n")
		for _, reference := range r.Kept {
			tb.Str("  ").Str(reference).Byte('\n')
		}
	}
	for _, problem := range r.Problems {
		tb.Str("problem after the write: ").Str(problem).Byte('\n')
	}
	// Until the commit lands, both copies are on disk, and every command that
	// lists the specs (spec status, claim, citation) refuses the tree with
	// "is in two buckets". So the commit comes now, and the citation check,
	// which lists them too, only after it.
	tb.Str(r.From).Str(" stays in place until the commit removes it, and until then every spec command")
	tb.Str(" refuses the spec as filed in two buckets. Run this commit line now:\n")
	tb.Str(r.Commit).Byte('\n')
	if len(r.Kept) > 0 {
		tb.Str("then check the kept citations with: ./le spec citation check\n")
	}
	return tb.String()
}

// commitLine answers the ./le commit create line that lands the move: the new
// spec, the removal of the old one, and each citing file, with no test owed
// because a relocation changes prose only.
func commitLine(from, to string, citers []string) string {
	var tb textbuf.Buffer
	tb.Str(`./le commit create subject "`).Str(subject(from, to)).Str(`" file `).Str(shellWord(to)).
		Str(" remove ").Str(shellWord(from))
	for _, citer := range citers {
		tb.Str(" file ").Str(shellWord(citer))
	}
	tb.Str(` no-test "spec relocation, prose only"`)
	return tb.String()
}

// subject names the spec and its new queue, within the length the commit
// accepts.
func subject(from, to string) string {
	stem := strings.TrimSuffix(path.Base(from), ".md")
	queue := strings.TrimPrefix(path.Dir(to), "plan/")
	for _, candidate := range []string{"plan: re-file " + stem + " to " + queue, "plan: re-file " + stem} {
		if len(candidate) <= subjectOctetsMax {
			return candidate
		}
	}
	return "plan: re-file a spec in " + queue
}

// shellWord answers file as one word a shell reads back unchanged: as it is
// when it holds only path characters, single-quoted otherwise.
func shellWord(file string) string {
	plain := strings.IndexFunc(file, func(character rune) bool {
		switch {
		case 'a' <= character && character <= 'z':
			return false
		case 'A' <= character && character <= 'Z':
			return false
		case '0' <= character && character <= '9':
			return false
		case strings.ContainsRune("._/-+", character):
			return false
		default:
			return true
		}
	}) < 0
	if plain {
		return file
	}
	return "'" + strings.ReplaceAll(file, "'", `'\''`) + "'"
}
