// Design: docs/guide/config-editor.md -- the lines this build of Ze does not know
// Related: editor_parse.go -- the parse that finds them when a configuration is opened
// Related: editor_commands.go -- commitContent, the one place that refuses to write without them

package cli

import (
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/secret"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redact"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// unknownLine is one line of a SET configuration that names a field this
// build's schema does not define. The editor opens the file without it, so the
// tree does not hold it and a write from the tree would drop it.
type unknownLine struct {
	number  int    // 1-based line of the opened text
	text    string // the line as an operator may read it, its secrets masked
	refusal string // the parser's refusal, without its line number
}

// unknownLinesOf answers the lines of content the lenient parse skipped, in
// the order of the text.
func unknownLinesOf(content string, fields []*config.LineError) []unknownLine {
	if len(fields) == 0 {
		return nil
	}
	lines := strings.Split(content, "\n")
	unknown := make([]unknownLine, 0, len(fields))
	for _, field := range fields {
		number := field.Line()
		unknown = append(unknown, unknownLine{
			number:  number,
			text:    displayUnknownLine(lines[number-1]),
			refusal: field.Message(),
		})
	}
	return unknown
}

// displayUnknownLine masks what an unknown line can hold of a secret. The
// schema does not resolve the path, so it cannot tell a secret leaf: the words
// decide. Everything after a credential keyword is masked, because a quoted
// secret can hold spaces.
func displayUnknownLine(line string) string {
	words := strings.Fields(line)
	for i, word := range words {
		var masked textbuf.Buffer
		if secret.IsEncoded(strings.Trim(word, `"'`)) {
			return masked.Join(words[:i], " ").Byte(' ').Str(redact.Placeholder).String()
		}
		if !redact.IsCredentialKeyword(word) {
			continue
		}
		if i == len(words)-1 {
			continue
		}
		return masked.Join(words[:i+1], " ").Byte(' ').Str(redact.Placeholder).String()
	}
	return redact.Command(strings.TrimSpace(line))
}

// unknownLinesRefusal says which lines the configuration would lose and what
// the operator can do. It is nil when there is none. The opening notice, the
// commit warning and the refusal of a write all print it, so the three agree.
func (e *Editor) unknownLinesRefusal() *opererr.Error {
	if len(e.unknownLines) == 0 {
		return nil
	}
	var problem textbuf.Buffer
	problem.Str("This configuration has ").Int(int64(len(e.unknownLines))).
		Str(" line(s) that this build of Ze does not know:")
	for _, line := range e.unknownLines {
		problem.Str("\n  line ").Int(int64(line.number)).Str(": ").Str(line.text).
			Str(" (").Str(line.refusal).Byte(')')
	}
	return opererr.New(problem.String(),
		"The editor cannot keep a line it cannot read, so a commit would write the configuration without it.",
		"correct or delete each line in the file and open the file again, or commit without them: "+commitNowForce)
}

// unknownLineIssues answers the refusal as a validation warning, which blocks
// a commit until the operator forces it. It names no validation line: those
// number the hierarchical view, which does not show the unknown lines. A
// session editor gets none, because its commit parses the committed
// configuration strictly and force does not pass that refusal.
func (e *Editor) unknownLineIssues() []ConfigValidationError {
	if e.session != nil {
		return nil
	}
	refusal := e.unknownLinesRefusal()
	if refusal == nil {
		return nil
	}
	return []ConfigValidationError{{Message: refusal.Error(), Severity: severityWarning}}
}

// unknownLinesLeftOut is the advisory line of a write the operator forced: it
// names the lines the written configuration no longer has.
func (e *Editor) unknownLinesLeftOut() string {
	var b textbuf.Buffer
	b.Str("written without the line(s) this build of Ze does not know: ")
	for i, line := range e.unknownLines {
		if i > 0 {
			b.Str(", ")
		}
		b.Str("line ").Int(int64(line.number))
	}
	return b.String()
}

// showUnknownLines opens the editor on the lines it could not read. The view
// of the configuration does not show them, so the operator reads this first.
func (m *Model) showUnknownLines() {
	issues := m.editor.unknownLineIssues()
	if len(issues) == 0 {
		return
	}
	var b textbuf.Buffer
	b.Str(issues[0].Message).Str("\n\nTo see the configuration without them, run: ").Str(cmdShow).Byte('\n')
	m.setViewportText(b.String())
}

// validateCommit judges the candidate of an editor without a session as every
// commit does, with the lines the commit would drop as a warning.
func (m *Model) validateCommit() ConfigValidationResult {
	return m.validateCandidate(m.editor.WorkingContent())
}

// validateCandidate is validateCommit for candidate, which Editor.CommitCandidate
// answers for a session.
func (m *Model) validateCandidate(candidate string) ConfigValidationResult {
	result := m.validator.ValidateTransition(m.editor.OriginalContent(), candidate)
	result.Warnings = append(result.Warnings, m.editor.unknownLineIssues()...)
	return result
}
