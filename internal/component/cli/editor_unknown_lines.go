// Design: docs/guide/config-editor.md -- the lines this build of Ze does not know
// Related: editor_parse.go -- the parse that finds them when a configuration is opened
// Related: editor_commands.go -- commitContent, which refuses to write without them outside a session
// Related: editor_draft.go -- readCommittedTreeFrom, whose edits and saves they refuse in a session
// Related: editor_commit.go -- parseForCommit, whose commits they refuse in a session

package cli

import (
	"path/filepath"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/secret"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redact"
	"github.com/ze-software/ze/internal/core/resolve"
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
// It is for an editor without a session: sessionLinesRefusal is the other one.
func (e *Editor) unknownLinesRefusal() *opererr.Error {
	if len(e.unknownLines) == 0 {
		return nil
	}
	return refuseUnknownLines(e.unknownLines,
		"correct or delete each line in the file and open the file again, or commit without them: "+commitNowForce)
}

// sessionLinesRefusal is unknownLinesRefusal for a session, in the editor or
// through the API, which reads the committed text again at each command. The
// caller passes the text that the strict parse refused. It is nil when an unknown
// line is not the reason, and the parser's own error then stands. It never names
// force, which does not pass it.
func (e *Editor) sessionLinesRefusal(committed string) *opererr.Error {
	_, _, fields, err := parseSkippingUnknown(committed, e.schema)
	if err != nil {
		return nil //nolint:nilerr // Not only unknown lines are wrong, and the caller has the error of the strict parse.
	}
	if len(fields) == 0 {
		return nil
	}
	return refuseUnknownLines(unknownLinesOf(committed, fields), e.howToCorrect())
}

// SetLineCorrection replaces what a refusal over an unknown line tells the user
// to do, for a configuration that is not in the store of the daemon. The caller
// MUST call it before the first command of the session runs.
func (e *Editor) SetLineCorrection(steps string) {
	e.lineCorrection = steps
}

// howToCorrect says how to replace the committed configuration with a corrected
// copy. A session reads the active version in the store, so the copy has to be
// imported. Both commands name the folder of the store: a shell can resolve
// another one, and the import would replace the configuration of that one.
func (e *Editor) howToCorrect() string {
	if e.lineCorrection != "" {
		return e.lineCorrection
	}
	folder := resolve.StoreDir("")
	if filepath.IsAbs(e.originalPath) {
		folder = resolve.StoreDir(e.originalPath)
	}
	name := configtext.QuoteCommandWord(filepath.Base(e.originalPath))
	ze := "ze config "
	if folder != "" { // Empty where Ze has no default folder, and the shell has none either.
		var command textbuf.Buffer
		ze = command.Str("ZE_CONFIG_DIR=").Str(configtext.QuoteCommandWord(folder)).Str(" ze config ").String()
	}
	var steps textbuf.Buffer
	return steps.Str("in a shell on the router, run `").Str(ze).Str("cat ").Str(name).
		Str(" > fixed.conf`, correct or delete each line in fixed.conf, run `").Str(ze).
		Str("import --name ").Str(name).
		Str(" fixed.conf`, then try again here. Delete fixed.conf after that, because it holds the passwords").String()
}

// refuseUnknownLines names each of lines, which MUST NOT be empty, and ends with fix.
func refuseUnknownLines(lines []unknownLine, fix string) *opererr.Error {
	var problem textbuf.Buffer
	problem.Str("This configuration has ").Int(int64(len(lines))).
		Str(" line(s) that this build of Ze does not know:")
	for _, line := range lines {
		problem.Str("\n  line ").Int(int64(line.number)).Str(": ").Str(line.text).
			Str(" (").Str(line.refusal).Byte(')')
	}
	return opererr.New(problem.String(),
		"The editor cannot keep a line it cannot read, so a commit would write the configuration without it.",
		fix)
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
