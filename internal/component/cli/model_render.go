// Design: docs/architecture/config/yang-config-design.md — config editor
// Overview: model.go — Model definition, Update loop, key dispatch
// Related: model_mode.go — mode-aware prompt rendering
// Related: diff.go — line-based LCS diff for gutter annotation
// Related: diff_tree.go — tree-aware diff using YANG schema

package cli

import (
	"errors"
	"strings"
	"sync"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	xansi "github.com/charmbracelet/x/ansi"
	"github.com/muesli/reflow/ansi"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// sanitizeForDisplay strips or escapes non-printable characters and ANSI escape
// sequences from config content before terminal rendering. This prevents raw
// escape codes in config values from corrupting the TUI display.
//
// Preserved: tab (0x09), newline (0x0A), carriage return (0x0D).
// Stripped: C0 controls (0x00-0x08, 0x0B-0x0C, 0x0E-0x1F), DEL (0x7F),
// C1 controls (0x80-0x9F), and ANSI escape sequences (\x1b[...X, \x1b]...ST).
func sanitizeForDisplay(s string) string {
	// Fast path: if no suspicious bytes, return as-is.
	hasSuspicious := false
	for i := range len(s) {
		b := s[i]
		if b < 0x20 && b != '\t' && b != '\n' && b != '\r' {
			hasSuspicious = true
			break
		}
		if b == 0x7F || b == 0x1b {
			hasSuspicious = true
			break
		}
		// C1 control range: 0x80-0x9F (first byte of UTF-8 encoding)
		if b >= 0x80 && b <= 0x9F {
			hasSuspicious = true
			break
		}
	}
	if !hasSuspicious {
		return s
	}

	var b textbuf.Buffer
	b.Grow(len(s))
	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		r := runes[i]

		// Strip ANSI escape sequences: ESC [ ... final_byte or ESC ] ... ST
		if r == 0x1b && i+1 < len(runes) {
			next := runes[i+1]
			if next == '[' {
				// CSI sequence: ESC [ (params) final_byte (0x40-0x7E)
				i += 2 // skip ESC [
				for i < len(runes) && (runes[i] < 0x40 || runes[i] > 0x7E) {
					i++
				}
				// skip the final byte
				continue
			}
			if next == ']' {
				// OSC sequence: ESC ] ... (ST = ESC \ or BEL)
				i += 2 // skip ESC ]
				for i < len(runes) {
					if runes[i] == 0x07 { // BEL terminates OSC
						break
					}
					if runes[i] == 0x1b && i+1 < len(runes) && runes[i+1] == '\\' {
						i++ // skip the backslash too
						break
					}
					i++
				}
				continue
			}
			// Other ESC sequences (e.g., ESC ( B): skip ESC + next char
			i++
			continue
		}

		// Allow tab, newline, carriage return
		if r == '\t' || r == '\n' || r == '\r' {
			b.WriteRune(r)
			continue
		}

		// Strip C0 controls (0x00-0x1F), DEL (0x7F), C1 controls (0x80-0x9F)
		if r < 0x20 || r == 0x7F || (r >= 0x80 && r <= 0x9F) {
			b.WriteRune(unicode.ReplacementChar)
			continue
		}

		b.WriteRune(r)
	}

	return b.String()
}

// oneRow makes a declared text safe to draw on ONE screen row. It strips the
// bytes sanitizeForDisplay refuses, which keeps tab, newline and carriage
// return, and it then folds every whitespace run into a single space.
//
// The fold is not cosmetic. View counts the message area as two entries, and it
// reads the prompt row from that count. A newline inside a row draws a line
// View did not count. The cursor then sits one row above the prompt.
//
// The build checks summaries in this tree and Stage 1 checks the command
// modules external plugins send. Keep the row count correct even when a
// client receives malformed text from a daemon.
func oneRow(text string) string {
	return textbuf.Join(strings.Fields(sanitizeForDisplay(text)), " ")
}

// setViewportData sets content with line mapping in the viewport.
// When originalContent is provided and differs from content, a diff gutter
// is prepended to each line showing change markers: ' ' unchanged, '+' added,
// '-' removed, '*' modified. The line mapping is adjusted so validation
// highlighting still finds the correct lines.
//
// When a YANG schema is available and the view was built at the root
// (data.path), uses tree-aware diff
// that respects container boundaries (solving LCS brace-misalignment). Falls back
// to line-based LCS diff for subtrees or when schema is unavailable.
func (m *Model) setViewportData(data viewportData) {
	if data.renderError != nil {
		m.setViewportText(data.renderError.Error())
		return
	}
	content := sanitizeForDisplay(data.content)
	data.content = content
	data.originalContent = sanitizeForDisplay(data.originalContent)
	var gutterLines map[int]int
	// diffedLines maps the text the gutter diffed onto the validated text:
	// the view's own content, or the full blocks that stand in for it.
	diffedLines := data.lineMapping

	// Apply diff gutter when original was explicitly provided, content differs,
	// and the changes column is enabled. The changes column controls all change indicators
	// (both diff gutter markers and annotated column markers).
	changesEnabled := data.forceChanges || !m.hasEditor() || m.diffGutterEnabled()
	if changesEnabled && data.hasOriginal && data.originalContent != data.content {
		treeDiffed := false
		// The view's own path decides, not the model's position: a root view
		// drawn inside a context (`top show`) is still a root view.
		if m.editor != nil && m.editor.schema != nil && len(data.path) == 0 {
			if diffs, err := computeTreeAnnotatedDiff(data.originalContent, data.content, m.editor.schema); err == nil {
				treeDiffed = true
				if len(diffs) > 0 {
					content, gutterLines = renderDiffLines(diffs, data.content)
				}
			}
		}
		if !treeDiffed {
			// The line diff prints the texts it is given, so a view that holds
			// the screen's short forms hands it the full blocks instead, and
			// the map of those blocks with them.
			texts := changeTexts{content: data.content, original: data.originalContent}
			if data.fullBlocks != nil {
				texts.content = sanitizeForDisplay(data.fullBlocks.content)
				texts.original = sanitizeForDisplay(data.fullBlocks.original)
				diffedLines = data.fullBlocks.lineMapping
			}
			content, gutterLines = annotateContentWithGutter(texts.original, texts.content)
		}
	}

	// Validation line numbers index the validated content (runValidation validates
	// ContentAtPath(nil)). A view that renders a different string cannot position
	// them, so it opts out rather than styling an unrelated line.
	errs, warns := m.validationErrors, m.validationWarnings
	if data.noValidationHighlight {
		errs, warns = nil, nil
	}

	// The gutter numbers its rows against the text it diffed, so its map is
	// composed with the map of that text, never with the map of another print
	// of the view.
	lineMapping := data.lineMapping
	if gutterLines != nil {
		if diffedLines != nil {
			for display, working := range gutterLines {
				gutterLines[display] = diffedLines[working]
			}
		}
		lineMapping = gutterLines
	}
	highlighted := highlightValidationIssues(content, errs, warns, lineMapping, m.showHints)
	if changesEnabled && data.hasOriginal {
		highlighted += secretChangeLines(data.secretChanges)
	}
	m.viewportRecoverable = data.recoverable
	m.setViewportContent(highlighted)
	m.viewport.GotoTop()
	m.showViewport = true
	m.showingConfig = true
	m.err = nil
}

// diffGutterEnabled reports whether the diff gutter is enabled for the active
// local or remote editor.
func (m *Model) diffGutterEnabled() bool {
	if m.editor != nil {
		return m.editor.diffGutterEnabled()
	}
	if hooks, ok := m.editorBackend.(RemoteEditorHooks); ok {
		return hooks.DiffGutterEnabled()
	}
	return m.editorBackend != nil
}

// secretChangeLines names each secret leaf whose value moved, one per line, and
// publishes neither value. It is appended after the highlighting, so it adds no
// display line the validation line mapping has to account for.
//
// Each line comes from secretChangeLine (editor_mask.go), which the commit diff
// also writes: one property, one wording, on every surface.
func secretChangeLines(paths []string) string {
	if len(paths) == 0 {
		return ""
	}
	var b textbuf.Buffer
	for _, leafPath := range paths {
		b.Byte('\n').Str(secretChangeLine(leafPath))
	}
	return b.String()
}

// configViewAtPath builds a viewportData for the config at the given path,
// including original content for diff gutter annotation.
func (m *Model) configViewAtPath(path []string) *viewportData {
	if m.editor == nil {
		hooks, ok := m.editorBackend.(RemoteEditorHooks)
		if !ok {
			return &viewportData{}
		}
		lines := hooks.CandidateLines()
		baseline, hasBaseline := hooks.BaselineLines()
		content, lineMapping := sliceConfigLinesAtPath(lines, path)
		originalContent := ""
		if hasBaseline {
			originalContent, _ = sliceConfigLinesAtPath(baseline, path)
		}
		return &viewportData{
			content:         content,
			originalContent: originalContent,
			hasOriginal:     hasBaseline,
			lineMapping:     lineMapping,
			recoverable:     hooks.RecoverableSecrets(),
			path:            path,
		}
	}
	masked := m.editor.DisplayContentAtPath(path)
	recoverable, err := m.recoverableForView(masked)
	if err != nil {
		if !errors.Is(err, errKeepMaskedView) {
			return &viewportData{renderError: err}
		}
	}
	return m.candidateConfigView(path, masked, recoverable)
}

// errKeepMaskedView reports that the view stays masked rather than disclosing
// recoverable secret material.
var errKeepMaskedView = errors.New("keep masked view")

// recoverableForView checks the same edit permission as a raw configuration
// download, scoped to this session's named config. A local file editor and
// attached console run with the operator's OS authority. Other unbound models
// (including the browser editor) keep the masked view. Credential-free views
// have nothing to disclose and require no authorization request.
func (m *Model) recoverableForView(masked string) (*config.Tree, error) {
	if !m.editor.treeValid {
		return nil, errKeepMaskedView
	}
	if m.editor.schema == nil {
		return nil, errKeepMaskedView
	}
	if !strings.Contains(masked, config.SecretDataPlaceholder) {
		return nil, errKeepMaskedView
	}
	if m.configAuthorizer != nil {
		if m.authorizeConfigVerb(cmdCommit) != nil {
			// A caller without edit permission keeps the masked view: the denial
			// selects that view and is not a failure to report.
			return nil, errKeepMaskedView
		}
	} else if m.filesystemAuthority != FilesystemAuthorityOperatorLocal {
		return nil, errKeepMaskedView
	}
	return m.editor.RecoverableTree()
}

func (m *Model) candidateConfigView(path []string, masked string, recoverable *config.Tree) *viewportData {
	place := m.validationLinePlacer(path)
	mapping := place(masked)
	if recoverable != nil {
		// The operator can copy this candidate back into Ze. Grouped change
		// markers and prior values belong to the masked comparison view.
		return &viewportData{content: m.editor.serializeView(recoverable, path, config.FormScreen), lineMapping: mapping, path: path, recoverable: true}
	}
	view := &viewportData{
		content:         masked,
		originalContent: m.editor.DisplayOriginalContentAtPath(path),
		lineMapping:     mapping,
		hasOriginal:     true,
		secretChanges:   m.editor.changedSecretsAt(path),
		path:            path,
	}
	// With a change to mark, the view is the change view, which prints full
	// blocks and never a short form. At the root the tree diff writes them from
	// the two trees and falls back to the line diff when either side does not
	// parse; under a path the gutter line-diffs two texts directly. In both
	// cases the view carries full blocks in config.FormFile
	// (viewportData.fullBlocks), with their own map onto the validated text:
	// their rows are not the rows of the screen's text the view holds.
	if view.originalContent != masked {
		blocks := m.editor.displayContentAtPath(path, config.FormFile)
		view.fullBlocks = &changeTexts{
			content:     blocks,
			original:    m.editor.displayOriginalContentAtPath(path, config.FormFile),
			lineMapping: place(blocks),
		}
	}
	return view
}

// validationLineMapping maps content, a view at path, to the text
// runValidation checked, which is the screen's text of the whole
// configuration (Editor.ContentAtPath): for each row, the 1-based line of
// that text it stands for. Nil means the view is that text row for row. An
// empty map places no hint.
func (m *Model) validationLineMapping(content string, path []string) map[int]int {
	return m.validationLinePlacer(path)(content)
}

// validationLinePlacer answers the function that maps a view at path to the
// validated text (validationLineMapping). A view under a path and the full
// blocks of its change view are two prints of the same statements, so a
// caller that draws both asks once and places each.
//
// At the root the view is the validated text, or opens its lines
// (rootLineMapping). Under a path the view's rows are numbered from its
// context and validation lines from the root, so the placer first finds the
// lines of the validated text the view prints (Editor.validatedSpanAt), then
// reads the view's rows against them. When it cannot find them it answers an
// empty map for every content, never nil: a nil map would read the two
// numberings as one and put a hint on another statement's row.
//
// A hint on the line that opens the context itself (`peer edge {` for a
// missing mandatory field or a duplicate remote address) is on no row of a
// view under that path, which starts after that line: `show | errors` names
// it and `top show` draws it.
func (m *Model) validationLinePlacer(path []string) func(content string) map[int]int {
	if len(m.validationErrors)+len(m.validationWarnings) == 0 {
		return func(string) map[int]int { return nil }
	}
	validated := m.editor.ContentAtPath(nil)
	if len(path) == 0 {
		return func(content string) map[int]int { return m.rootLineMapping(content, validated) }
	}
	span, placed := m.editor.validatedSpanAt(validated, path)
	if !placed {
		return func(string) map[int]int { return map[int]int{} }
	}
	return span.positions
}

// rootLineMapping maps a view of the whole configuration to validated. An
// ephemeral login password can add a canonical placeholder row to the view,
// and open the short line of its entry into a block to hold it. A compare
// prints every block the screen folds. Both are rows opening the validated
// text's lines, which unfolding reads: a hint stays on the row of the
// statement it names, and the rows the validated text does not print carry
// none.
func (m *Model) rootLineMapping(content, validated string) map[int]int {
	positions := make(map[int]int)
	e := m.editor
	if strings.Count(content, "\n") == strings.Count(validated, "\n") {
		return nil
	}
	// Mask the validated text the same way as the display, so a real stored
	// password matches its masked row. A display-only password has no such row.
	// KeepRefusedValues retains API-refused leaf values so root hints are not
	// dropped when a display-only password or compare fallback opens lines.
	baseline := splitDiffLines(e.serializeView(e.displayTreeOfValidated(validated), nil, config.FormScreen))
	if len(baseline) != len(splitDiffLines(validated)) {
		return positions
	}
	placed, complete := unfoldedPositions(splitDiffLines(content), baseline)
	if !complete {
		return positions // The two renders differ by more than inserted rows.
	}
	return placed
}

// viewportTabSpaces matches lipgloss.Style's default 4-space tab expansion so
// Hardwrap measures the same display width lipgloss renders. Without this,
// Hardwrap counts each '\t' as width 0 while lipgloss expands it to 4 spaces
// and wraps lines again inside viewport.View, overflowing past the viewport's
// height into the protected bottom command zone.
const viewportTabSpaces = "    "

// bottomRows is the protected bottom zone below the scrolling viewport:
// mode rule (1) + message area (2) + prompt (1).
const bottomRows = 4

// viewportTextReplacer normalizes carriage returns and expands tabs to
// lipgloss.Style's default 4 spaces before Hardwrap runs. Without this:
//   - Hardwrap counts '\t' as width 0 while lipgloss expands it to 4 spaces
//     and wraps lines again inside viewport.View, overflowing past the
//     viewport's height into the protected bottom command zone.
//   - Hardwrap treats '\r' as ExecuteAction (width 0) while lipgloss's Wrap
//     treats bare '\r' as whitespace (width 1) and a width-exact line ending
//     in "\r\n" triggers an extra wrap before '\r'.
var viewportTextReplacer = strings.NewReplacer(
	"\r\n", "\n",
	"\r", "",
	"\t", viewportTabSpaces,
)

func wrapForViewport(content string, width int) string {
	return xansi.Hardwrap(viewportTextReplacer.Replace(content), width, true)
}

// setViewportContent is the one place content reaches the viewport. It keeps
// the text as given in viewportContent and hands the viewport that text
// wrapped at the viewport's width, so a line wider than the terminal (a
// `| raw` answer is one line of JSON) is shown whole instead of clipped at the
// edge. A resize wraps viewportContent again (rewrapViewport).
//
// The wrap is done here, once per content or width change, in one linear
// pass. The viewport's own SoftWrap is not used: it rescans a long line from
// its start for every screen row on every redraw, which takes seconds per
// frame on an answer of a few hundred kilobytes.
func (m *Model) setViewportContent(content string) {
	m.viewportContent = content
	m.viewport.SetContent(wrapForViewport(content, m.viewport.Width()))
}

// rewrapViewport wraps the current content again after the viewport's width
// changed, keeping the scroll position where the viewport can still reach it.
func (m *Model) rewrapViewport() {
	y := m.viewport.YOffset()
	m.viewport.SetContent(wrapForViewport(m.viewportContent, m.viewport.Width()))
	m.viewport.SetYOffset(y)
}

// loginWarningLines renders non-empty login warnings shown above the message
// area, bounded to one screen row per line via oneRow so slice length equals
// rendered row count. Both viewportHeight and View call this so scroll bounds,
// rendered height and cursor row always agree.
func (m Model) loginWarningLines() []string {
	var warningLines []string
	for _, w := range m.loginWarnings {
		msg := oneRow(w.Message)
		if msg == "" {
			continue
		}
		warningLines = append(warningLines, warningLineStyle.Render("warning: "+msg))
		if cmd := oneRow(w.Command); cmd != "" {
			warningLines = append(warningLines, warningLineStyle.Render("  run: "+cmd))
		}
	}
	return warningLines
}

// viewportHeight answers the exact row count available to the scrolling
// viewport above the protected bottom zone (mode rule, login warnings,
// message area and prompt). Update and View MUST both size the viewport from
// this so scrolling bounds and rendered height never diverge.
func (m Model) viewportHeight() int {
	return max(m.screenHeight()-bottomRows-len(m.messageRowsAbove()), 0)
}

// syncViewportHeight aligns the viewport's scroll height with the space above
// the protected bottom zone and clamps YOffset if the viewport grew.
func (m *Model) syncViewportHeight() {
	m.viewport.SetHeight(m.viewportHeight())
	m.viewport.SetYOffset(m.viewport.YOffset())
}

// setViewportText sets simple text content without line mapping.
// Use for non-config content like diffs, history, or messages.
// Skips validation highlighting since this is not config content.
func (m *Model) setViewportText(content string) {
	m.viewportRecoverable = false
	content = sanitizeForDisplay(content)
	m.setViewportContent(content)
	m.viewport.GotoTop()
	m.showViewport = true
	m.showingConfig = false
	m.err = nil
}

// setError shows a failure that came with nothing beside it (setErrorBeneath).
func (m *Model) setError(err error) {
	m.setErrorBeneath("", err)
}

// setErrorBeneath is the one place a failure reaches m.err. An error of several
// lines (an operator error: problem, why, fix) is shown whole in the
// viewport, as the conflicts refusal is, because the feedback row holds one
// line and a longer error pushed the prompt off the frame; the row then shows
// its first line (feedbackLine), unless a lifecycle question waiting for its
// answer holds the row. A nil err clears the row.
//
// beside is what the failed command said besides its error, its warnings
// first. It goes in the viewport above the error, because the row has no room
// for it. Empty leaves the viewport to the error alone.
func (m *Model) setErrorBeneath(beside string, err error) {
	text := strings.TrimRight(beside, "\n")
	if err != nil {
		if failure := err.Error(); strings.Contains(failure, "\n") {
			text = withWarning(text, failure)
		}
	}
	if text != "" {
		m.setViewportText(text)
	}
	m.err = err
}

// setViewportTextBottom sets content bottom-aligned in the viewport.
// Prepends blank lines so content hugs the bottom when shorter than the viewport.
func (m *Model) setViewportTextBottom(content string) {
	m.viewportRecoverable = false
	content = sanitizeForDisplay(content)

	vpHeight := m.viewportHeight()
	contentLines := strings.Count(content, "\n") + 1
	if pad := vpHeight - contentLines; pad > 0 {
		content = strings.Repeat("\n", pad) + content
	}

	m.setViewportContent(content)
	m.viewport.GotoBottom()
	m.showViewport = true
	m.showingConfig = false
	m.err = nil
}

// highlightValidationIssues adds styling to lines with validation errors or warnings.
// Errors are highlighted in red with inline message, warnings in yellow with inline message.
// lineMapping maps filtered line numbers to original line numbers (used when showing filtered content).
func highlightValidationIssues(content string, errors, warnings []ConfigValidationError, lineMapping map[int]int, showHints bool) string {
	if len(errors) == 0 && len(warnings) == 0 {
		return content
	}

	// Build maps: line number → short diagnostic message (1-based, in original content).
	// Errors take precedence over warnings on the same line.
	errorMsgs := make(map[int]string)
	for _, e := range errors {
		if e.Line > 0 {
			errorMsgs[e.Line] = shortDiagnostic(e.Message)
		}
	}

	warningMsgs := make(map[int]string)
	for _, w := range warnings {
		if w.Line > 0 && errorMsgs[w.Line] == "" {
			warningMsgs[w.Line] = shortDiagnostic(w.Message)
		}
	}

	if len(errorMsgs) == 0 && len(warningMsgs) == 0 {
		return content
	}

	lines := strings.Split(content, "\n")
	for i, line := range lines {
		filteredLineNum := i + 1 // Convert to 1-based

		// Determine the original line number to check
		var origLineNum int
		if lineMapping != nil {
			origLineNum = lineMapping[filteredLineNum]
		} else {
			origLineNum = filteredLineNum
		}

		if origLineNum > 0 {
			var tb textbuf.Buffer
			if msg, ok := errorMsgs[origLineNum]; ok {
				styled := errorLineStyle.Render(line)
				if showHints {
					hint := dimStyle.Render(tb.Str("  ← ").Str(msg).String())
					lines[i] = tb.Str(styled).Str(hint).String()
				} else {
					lines[i] = styled
				}
			} else if msg, ok := warningMsgs[origLineNum]; ok {
				styled := warningLineStyle.Render(line)
				if showHints {
					hint := dimStyle.Render(tb.Str("  ← ").Str(msg).String())
					lines[i] = tb.Str(styled).Str(hint).String()
				} else {
					lines[i] = styled
				}
			}
		}
	}

	return textbuf.Join(lines, "\n")
}

// shortDiagnostic extracts a concise message for inline display.
// e.g. `peer 1.1.1.1: missing required field "remote as"` → `missing: remote as`
// e.g. `hold-time must be 0 or >= 3` → kept as-is.
func shortDiagnostic(msg string) string {
	// Strip "peer X.X.X.X: " prefix if present
	if idx := strings.Index(msg, ": "); idx >= 0 {
		msg = msg[idx+2:]
	}
	// Shorten "missing required field "X"" → "missing: X"
	if strings.HasPrefix(msg, "missing required field") {
		if start := strings.IndexByte(msg, '"'); start >= 0 {
			if end := strings.IndexByte(msg[start+1:], '"'); end >= 0 {
				var tb textbuf.Buffer
				return tb.Str("missing: ").Str(msg[start+1 : start+1+end]).String()
			}
		}
	}
	return msg
}

// altView creates a tea.View with AltScreen enabled and optional hardware cursor.
func altView(s string, cursor *tea.Cursor) tea.View {
	v := tea.NewView(s)
	v.AltScreen = true
	v.Cursor = cursor
	return v
}

const (
	// altViewMarginColumns is the column count paddedAltView prepends to every
	// line.
	altViewMarginColumns = 1

	// terminalWidthFallback is the terminal width, in columns, assumed before
	// the first WindowSizeMsg reports the real one.
	terminalWidthFallback = 80
)

// altContentWidth answers the column count a full-screen view wrapped by
// paddedAltView may fill: the terminal width less the left margin. Every view
// paddedAltView wraps MUST size its lines with this width, never with m.width,
// or a line that fills the width ends one column past the terminal edge and
// the terminal clips its last character.
func (m Model) altContentWidth() int {
	width := m.width
	if width <= 0 {
		width = terminalWidthFallback
	}
	return width - altViewMarginColumns
}

// paddedAltView creates an alt-screen view with 1 row top padding and a left
// margin of altViewMarginColumns, so full-screen content stands off the
// terminal edge. The content MUST be sized with altContentWidth.
func paddedAltView(s string) tea.View {
	lines := strings.Split(s, "\n")
	var b textbuf.Buffer
	b.Reset(len(s) + len(lines)*altViewMarginColumns + 1)
	b.Byte('\n')
	for i, line := range lines {
		b.Repeat(" ", altViewMarginColumns)
		b.Str(line)
		if i < len(lines)-1 {
			b.Byte('\n')
		}
	}
	v := tea.NewView(b.String())
	v.AltScreen = true
	return v
}

// Each session retains one rendered viewport across Bubble Tea model copies.
// Content, geometry and scroll position can change independently of the prompt.
type viewportRenderCache struct {
	mu                  sync.Mutex
	content             string
	width, height, x, y int
	rendered            string
}

func (m *Model) renderViewport() string {
	c := m.viewportCache
	if c == nil {
		return m.viewport.View()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	w, h := m.viewport.Width(), m.viewport.Height()
	x, y := m.viewport.XOffset(), m.viewport.YOffset()
	if c.rendered == "" || c.content != m.viewportContent || c.width != w || c.height != h || c.x != x || c.y != y {
		c.content, c.width, c.height, c.x, c.y = m.viewportContent, w, h, x, y
		c.rendered = m.viewport.View()
	}
	return c.rendered
}

// View implements tea.Model.
func (m Model) View() tea.View {
	if m.quitting {
		return tea.NewView("")
	}

	// Full-screen monitor session (any streaming command with RenderFunc).
	if m.monitorSession != nil && m.monitorSession.RenderFunc != nil {
		return paddedAltView(m.monitorSession.RenderFunc(m.altContentWidth(), m.height))
	}

	// Active live view (dashboard / ping / traceroute) renders its own full
	// screen. A "" result means the view is in a scrollback ("| log") mode and
	// falls through to the normal viewport render below.
	if m.activeView != nil {
		if content := m.activeView.render(&m); content != "" {
			// The view states its own subject and nothing else.
			//
			// A fault it reports is rendered HERE, in the one error zone
			// every surface shares. A reader then looks in the same place
			// whatever command they ran
			// (docs/architecture/cli/error-surface.md).
			if problem := m.activeView.problem(&m); problem != "" {
				var tb textbuf.Buffer
				content = tb.Str(content).Byte('\n').Str(errorStyle.Render(problem)).String()
			}
			return paddedAltView(content)
		}
	}

	// A context or mode change can alter the prompt after the last resize.
	// Fit this view's input and cursor together, leaving its stored value intact.
	m.fitPromptInput()

	// Use fixed height to prevent scrolling when dropdown appears.
	viewHeight := m.screenHeight()

	// Layout: viewport at top, then the protected bottom zone — mode rule,
	// login warnings, message area (2 lines) and prompt. Login warnings shrink
	// the viewport rather than pushing the command zone off the frame.
	warningLines := m.messageRowsAbove()
	aboveBottom := max(viewHeight-bottomRows, 0)
	if len(warningLines) > aboveBottom {
		warningLines = warningLines[:aboveBottom]
	}
	vpHeight := aboveBottom - len(warningLines)

	var lines []string
	if m.showViewport && vpHeight > 0 {
		m.viewport.SetHeight(vpHeight)
		m.viewport.SetYOffset(m.viewport.YOffset())
		vpLines := strings.Split(m.renderViewport(), "\n")
		if len(vpLines) > vpHeight {
			vpLines = vpLines[:vpHeight]
		}
		lines = append(lines, vpLines...)
	}

	// Pad between viewport and bottom area.
	for len(lines) < vpHeight {
		lines = append(lines, "")
	}

	// The rule separating the content from the input area.
	lines = append(lines, m.modeRule())

	// Warning lines above message area.
	lines = append(lines, warningLines...)

	// Message area (2 lines) + prompt — always at the bottom.
	msg1, msg2 := m.messageLines()
	lines = append(lines, msg1, msg2, m.buildPrompt()+m.renderInputWithGhost())
	promptLine := len(lines) - 1

	baseView := textbuf.Join(lines, "\n")

	// The explanation region: what Tab reveals once the candidate list is
	// exhausted, and what ? reveals for the highlighted candidate
	// (model_help_level.go).
	//
	// It is tested before the menu because revealLevel ranks it above the menu.
	// The menu stays open underneath, so one Escape takes off the explanation
	// and the candidate list is on the screen again.
	if m.revealLevel() == revealExplanation {
		return altView(m.overlayExplanation(baseView), nil)
	}

	// Overlay dropdown if showing
	if m.showDropdown && len(m.completions) > 0 {
		return altView(m.overlayDropdown(baseView), nil)
	}

	// Help overlay
	if m.showHelp {
		return altView(m.renderHelpOverlay(baseView), nil)
	}

	// Hardware cursor on the prompt line so the terminal handles blink
	// natively without re-rendering (which breaks SSH text selection).
	var cursor *tea.Cursor
	if c := m.textInput.Cursor(); c != nil && promptLine < len(lines) {
		promptWidth := ansi.PrintableRuneWidth(m.buildPrompt())
		cur := tea.NewCursor(c.X+promptWidth, promptLine)
		cur.Blink = c.Blink
		cur.Shape = c.Shape
		cur.Color = c.Color
		if m.textInput.Placeholder != "" && m.textInput.Value() == "" {
			// A blinking block can recolor the placeholder glyph under it in xterm.js.
			cur.Shape = tea.CursorBar
		}
		cursor = cur
	}

	return altView(baseView, cursor)
}

// modeRule draws the line between the scrolling content and the input area.
// It wears the mode's prompt color and ends with the mode's name, so the
// operator reads which mode the next line runs in. It is the only frame the
// content has: a box with side walls put its glyphs into every selection
// copied out of the terminal.
//
// It shows the mode, not the failure state: a failure turns the prompt
// magenta (promptColor), and a magenta rule ending in a mode name would read
// as a third mode.
func (m Model) modeRule() string {
	width := m.width
	if width <= 0 {
		width = terminalWidthFallback
	}
	style := promptConfigStyle
	if m.mode == ModeOperational {
		style = promptOperationalStyle
	}
	name := m.mode.String()
	dashes := width - len(name) - 1
	if dashes < 1 {
		return style.Render(strings.Repeat("─", width))
	}
	var tb textbuf.Buffer
	tb.Str(strings.Repeat("─", dashes)).Byte(' ').Str(name)
	return style.Render(tb.String())
}

// messageLines returns the two lines for the message area above the prompt.
//
// Line 1 (top): command feedback — a lifecycle question waiting for its
// answer, else how a commit window ended, else the welcome banner, a command
// result, or the error. A question outranks an error here (feedbackLine), and
// nothing on line 2 can hide either. With none of them, the state of an open
// monitored commit.
// Line 2 (bottom): help, in this order — the ? hint, the selected candidate's
// summary while the menu is open, the error or the answer that the outcome of a
// window keeps off line 1, the state of an open monitored commit that line 1
// has no room for, the validation hint, the idle banner.
func (m Model) messageLines() (string, string) {
	// Line 1: command feedback
	line1 := m.feedbackLine()

	// Line 2: help and hints
	line2 := m.warningLine()

	return line1, line2
}

// feedbackLine returns the top message line: a lifecycle question waiting for
// its answer, else how a commit window ended, else command results and status.
//
// The question is drawn first, before any error: its confirm flag takes the
// next key whatever is on screen (handleKeyMsg), so a row that showed an
// error or a later status instead would have that key answer a question the
// operator cannot see. What lands while it waits stays in err and
// statusMessage and is drawn once a key cancels the question.
//
// The outcome of a window comes before an error, because it answers no command:
// an operator whose change was rolled back must read so, whatever they typed
// wrong meanwhile. The error is then on line 2 (outcomeCompanion).
func (m Model) feedbackLine() string {
	if rows := m.monitoredQuestionRows(); len(rows) > 0 {
		return warnStyle.Render(rows[len(rows)-1])
	}
	if m.question != "" {
		var tb textbuf.Buffer
		return warnStyle.Render(tb.Str("► ").Str(m.question).String())
	}
	if m.windowOutcome != "" {
		var tb textbuf.Buffer
		return successStyle.Render(tb.Str("► ").Str(m.windowOutcome).String())
	}
	if text, style, held := m.answerRow(); held {
		return style.Render(text)
	}
	if text, style, open := m.monitoredRow(); open {
		return style.Render(text)
	}
	// Idle line 1 is BLANK. The idle banner is help, so it belongs to line 2.
	//
	// This used to fall through to idleInfoLine as well. With no error, no
	// status message and no hint, both lines then rendered the same string.
	// That is the state a session is in the moment it leaves configuration
	// mode, so the banner was printed twice above the prompt.
	return ""
}

// answerRow is what the last command left for the message area: its error, else its
// status. False means that there is neither. The outcome of a window is no such answer,
// although statusMessage holds it too.
func (m Model) answerRow() (string, lipgloss.Style, bool) {
	// refuse-by-default: guards feedbackLine -- the error is the text to draw, not a failure of this read
	if err := m.feedbackError(); err != nil {
		// A refusal a command wrote whole reads as `ze <command>` prints it.
		if line, refused := plugin.RefusalLine(err); refused {
			return line, errorStyle, true
		}
		// The row holds the first line; an error of several lines is whole in
		// the viewport (setError).
		problem, _, _ := strings.Cut(err.Error(), "\n")
		var tb textbuf.Buffer
		return tb.Str("Error: ").Str(problem).String(), errorStyle, true
	}
	if m.statusMessage == m.windowOutcome {
		return "", styleAsIs, false // Line 1 has it, or both are empty.
	}
	if m.statusMessage == "" {
		return "", styleAsIs, false
	}
	if strings.HasPrefix(m.statusMessage, "welcome") {
		return m.statusMessage, welcomeStyle, true
	}
	style := successStyle
	if strings.HasPrefix(m.statusMessage, "commit blocked") {
		style = errorStyle
	}
	var tb textbuf.Buffer
	return tb.Str("► ").Str(m.statusMessage).String(), style, true
}

// feedbackError is the error that the message area shows: the last command's, or that
// the history of this mode could not be read.
func (m Model) feedbackError() error {
	if m.err != nil {
		return m.err
	}
	if m.history != nil {
		return m.history.loadErrors[m.mode]
	}
	return nil
}

// feedbackHeld reports whether line 1 shows a question, the outcome of a window, an
// error or an answer, so that nothing else can use it.
func (m Model) feedbackHeld() bool {
	return m.question != "" || m.windowOutcome != "" || m.statusMessage != "" || m.feedbackError() != nil
}

// warningLine returns the bottom message line: warnings, help, and hints.
func (m Model) warningLine() string {
	text, style := m.warningText()
	return style.Render(text)
}

// warningText returns the text of the bottom message line and the style that
// renders it. warningLine renders the pair, and MessageHint reads the text, so
// a test asserts on the words an operator reads rather than on escapes.
//
// The last two rows build their own styled string from several spans, so they
// answer styleAsIs: their text is already final.
func (m Model) warningText() (string, lipgloss.Style) {
	// Completion hint from ? or validation warning/error. The ? hint carries a
	// command's declared summary, which a plugin can write, so it is bounded to
	// one row here at the render boundary.
	if m.completionHint != "" {
		style := hintStyle
		if m.completionHintDim {
			style = dimStyle
		} else if strings.HasPrefix(m.completionHint, "invalid ") {
			style = warnStyle
		}
		return oneRow(m.completionHint), style
	}
	// The selected candidate's declared summary, while the menu is open. The
	// menu row is the name alone, so this row says what the name does.
	//
	// The text is READ from the selection. No key handler writes it, so an
	// arrow key moves it by construction. It renders whole. The summary is a
	// declared sentence, and no width here cuts one.
	//
	// muted is the role a description wears (docs/architecture/cli/color-system.md).
	if m.showDropdown && m.selected >= 0 && m.selected < len(m.completions) {
		// A plugin declares this text, so it is bounded to one row before it
		// reaches the terminal.
		summary := oneRow(m.completions[m.selected].ShortHelp)
		// The box already holds this text when the node declares only ONE.
		// Repeating it here says nothing the box has not said, and the copy on
		// this row is the one a terminal edge cuts. A node that declares two,
		// which every command and every config node can, has a summary and an
		// explanation that differ, and both belong on the screen.
		if summary != "" && summary != oneRow(m.explanation) {
			return summary, dimStyle
		}
	}
	// An error or an answer that the outcome of a window keeps off line 1.
	if text, style, held := m.outcomeCompanion(); held {
		return oneRow(text), style
	}
	// An open monitored commit, when line 1 is taken.
	if m.feedbackHeld() {
		if text, style, open := m.monitoredRow(); open {
			return text, style
		}
	}
	// Validation hints
	if hint := m.validationHintLine(); hint != "" {
		return hint, styleAsIs
	}
	return m.idleInfoLine(), styleAsIs
}

// MessageHint returns the text of the second message line with every style
// stripped, which is what an operator reads there. The `.et` harness asserts on
// this rather than on the rendered row, so a color change never breaks a test
// about words.
func (m Model) MessageHint() string {
	text, _ := m.warningText()
	return sanitizeForDisplay(text)
}

// idleInfoLine returns the default info line shown when there's no error or status.
func (m Model) idleInfoLine() string {
	var tb textbuf.Buffer
	if m.hasEditor() {
		tb.Str("Ze Editor [").Str(m.mode.String()).Byte(']')
		if m.Dirty() {
			tb.Str(" [modified]")
		}
	} else {
		tb.Str("Ze CLI [").Str(m.mode.String()).Byte(']')
	}
	info := tb.String()

	// Validation indicator
	if len(m.validationErrors) > 0 {
		info += errorStyle.Render(textbuf.StrIntStr(" ", int64(len(m.validationErrors)), " error(s)"))
	} else if len(m.validationWarnings) > 0 {
		info += dimStyle.Render(textbuf.StrIntStr(" ", int64(len(m.validationWarnings)), " warning(s)"))
	}

	info += dimStyle.Render("  (Tab/?: complete, Ctrl-C: clear, Ctrl-D: exit)")
	return dimStyle.Render(info)
}

// validationHintLine returns a brief summary of validation issues when idle.
// Helps the user understand why lines are highlighted (red=error, yellow=warning).
func (m Model) validationHintLine() string {
	if len(m.validationErrors) == 0 && len(m.validationWarnings) == 0 {
		return ""
	}
	hint := "  red=error, yellow=missing field — 'show | errors' for details, 'show' for config"
	return dimStyle.Render(hint)
}

// overlayIndent is the column an overlay box starts at, so the box is clear of
// the left edge.
const overlayIndent = 2

// overlayDropdown renders the dropdown as a floating overlay on the base view.
// The dropdown is positioned above the prompt line to avoid covering the typed command.
func (m Model) overlayDropdown(base string) string {
	promptLine, availableAbove := promptAnchor(base)
	return placeAbovePrompt(base, m.renderDropdownBox(availableAbove), promptLine)
}

// overlayExplanation renders the explanation region as a floating overlay on the
// base view, in the place and with the bounds the dropdown uses. One box is
// drawn at a time, and the explanation is the one View draws when both are
// revealed (model_help_level.go).
func (m Model) overlayExplanation(base string) string {
	promptLine, availableAbove := promptAnchor(base)
	return placeAbovePrompt(base, m.renderExplanationBox(availableAbove), promptLine)
}

// promptAnchor finds the prompt row of a rendered base view, and the rows above
// it an overlay box can use.
func promptAnchor(base string) (promptLine, availableAbove int) {
	lines := strings.Split(base, "\n")
	promptLine = len(lines) - 1
	for promptLine > 0 && strings.TrimSpace(lines[promptLine]) == "" {
		promptLine--
	}
	return promptLine, max(promptLine, 3)
}

// placeAbovePrompt puts a rendered box over the base view. The box sits above
// the prompt row and clear of the two message rows under it, so the typed
// command stays readable.
func placeAbovePrompt(base, box string, promptLine int) string {
	const messageRows = 2
	height := strings.Count(box, "\n") + 1
	return placeOverlay(overlayIndent, max(promptLine-height-messageRows, 0), box, base)
}

// placeOverlay places a foreground string over a background string at position (x, y).
func placeOverlay(x, y int, fg, bg string) string {
	fgLines := strings.Split(fg, "\n")
	bgLines := strings.Split(bg, "\n")
	fgHeight := len(fgLines)

	// Clamp y position
	if y < 0 {
		y = 0
	}
	if y+fgHeight > len(bgLines) {
		y = len(bgLines) - fgHeight
	}
	if y < 0 {
		y = 0
	}

	result := make([]string, 0, len(bgLines))
	for i, bgLine := range bgLines {
		if i < y || i >= y+fgHeight {
			result = append(result, bgLine)
			continue
		}

		// Overlay foreground line at position x
		fgLine := fgLines[i-y]
		result = append(result, overlayLine(bgLine, fgLine, x))
	}

	return textbuf.Join(result, "\n")
}

// overlayLine places fg on top of bg at position x, handling ANSI codes.
func overlayLine(bg, fg string, x int) string {
	bgWidth := ansi.PrintableRuneWidth(bg)
	fgWidth := ansi.PrintableRuneWidth(fg)

	// ANSI reset to prevent style bleed
	const reset = "\x1b[0m"

	var tb textbuf.Buffer
	// If bg is shorter than x, just pad and add fg
	if bgWidth <= x {
		return tb.Str(bg).Str(reset).Repeat(" ", x-bgWidth).Str(fg).String()
	}

	// Need to slice bg around fg insertion point
	// Walk through bg tracking visible position vs byte position
	left := truncateAtWidth(bg, x)
	leftWidth := ansi.PrintableRuneWidth(left)

	// Pad if truncation was short
	pad := max(x-leftWidth, 0)

	// Get right portion: skip x + fgWidth visible chars
	right := skipWidth(bg, x+fgWidth)

	// Collect ANSI sequences from bg up to the right-portion cut point,
	// so we can restore the background's active styling after the overlay.
	bgRestore := collectAnsiState(bg, x+fgWidth)

	return tb.Str(left).Str(reset).Repeat(" ", pad).Str(fg).Str(reset).Str(bgRestore).Str(right).String()
}

// collectAnsiState walks s up to width visible characters and returns
// all ANSI escape sequences encountered, concatenated. Replaying these
// sequences restores the terminal styling that was active at that point.
func collectAnsiState(s string, width int) string {
	var seqs textbuf.Buffer
	var seq textbuf.Buffer
	w := 0
	inEsc := false

	for _, r := range s {
		if w >= width && !inEsc {
			break
		}

		if r == '\x1b' {
			inEsc = true
			seq.Reset()
			seq.WriteRune(r)
			continue
		}
		if inEsc {
			seq.WriteRune(r)
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
				inEsc = false
				seqs.Str(seq.String())
			}
			continue
		}

		w++
	}

	return seqs.String()
}

// truncateAtWidth returns the prefix of s up to width visible characters.
func truncateAtWidth(s string, width int) string {
	if width <= 0 {
		return ""
	}

	var result textbuf.Buffer
	w := 0
	inEsc := false

	for _, r := range s {
		if r == '\x1b' {
			inEsc = true
			result.WriteRune(r)
			continue
		}
		if inEsc {
			result.WriteRune(r)
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
				inEsc = false
			}
			continue
		}

		if w >= width {
			break
		}
		result.WriteRune(r)
		w++
	}

	return result.String()
}

// skipWidth returns the suffix of s after skipping width visible characters.
func skipWidth(s string, width int) string {
	if width <= 0 {
		return s
	}

	w := 0
	inEsc := false
	i := 0

	for _, r := range s {
		if w >= width && !inEsc {
			return s[i:]
		}

		if r == '\x1b' {
			inEsc = true
			i += len(string(r))
			continue
		}
		if inEsc {
			i += len(string(r))
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
				inEsc = false
			}
			continue
		}

		w++
		i += len(string(r))
	}

	return ""
}

// renderDropdownBox renders the dropdown with a simple format.
// availableHeight is the number of screen lines available for the entire dropdown
// (including borders). Uses plain text (no ANSI) for consistent width calculations.
func (m Model) renderDropdownBox(availableHeight int) string {
	// Compute max visible items from available height:
	// 2 lines for borders (top + bottom), 1 line for "more" indicator if truncated.
	maxItems := availableHeight - 2
	if len(m.completions) > maxItems && maxItems > 1 {
		maxItems-- // Reserve line for "... N more" indicator
	}
	if maxItems < 1 {
		maxItems = 1
	}
	maxShow := min(maxItems, len(m.completions))

	// Calculate scroll offset
	start := 0
	if m.selected >= maxShow {
		start = m.selected - maxShow + 1
	}
	end := start + maxShow
	if end > len(m.completions) {
		end = len(m.completions)
		start = max(0, end-maxShow)
	}

	innerWidth := m.overlayInnerWidth()

	var lines []string
	lines = append(lines, boxTopBorder("Completions", innerWidth))

	for i := start; i < end; i++ {
		// The row is the command name alone. The selected candidate's summary
		// is on message line 2, whole (warningText). The menu spends none of
		// its width on prose, so it cuts none.
		//
		// A name wider than the box would break the frame, so boxContentRow
		// clamps it there. That clamp bounds the frame. It does not shorten
		// prose. The longest command name in the repository is 31 runes,
		// against an inner width of 48 or more, so no name reaches it today.
		prefix := "  "
		if i == m.selected {
			prefix = "> "
		}

		var lb textbuf.Buffer
		lines = append(lines, boxContentRow(lb.Str(prefix).Str(m.completions[i].Text).String(), innerWidth))
	}

	if len(m.completions) > maxShow {
		var mb textbuf.Buffer
		mb.Str("  ... ").Int(int64(len(m.completions) - maxShow)).Str(" more")
		lines = append(lines, boxContentRow(mb.String(), innerWidth))
	}

	lines = append(lines, boxBottomBorder(innerWidth))

	return textbuf.Join(lines, "\n")
}

// renderExplanationBox draws the region that holds the long explanation of the
// command the operator typed. availableHeight is the number of screen rows the
// whole box can use, borders included, exactly as renderDropdownBox is bounded.
//
// A plugin declares this text, so the shared page projection sanitizes it and
// wraps at most its input byte count into rows. Only the current terminal-sized
// page is drawn. Neither bound changes the 4096-byte declaration allowance.
func (m Model) renderExplanationBox(availableHeight int) string {
	innerWidth := m.overlayInnerWidth()
	page := m.explanationPage(availableHeight)
	lines := make([]string, 0, len(page.lines)+3)
	lines = append(lines, boxTopBorder(m.explanationSubject, innerWidth))
	for _, line := range page.lines {
		lines = append(lines, boxContentRow(line, innerWidth))
	}
	if page.footer {
		var hint textbuf.Buffer
		hint.Str("PgUp/PgDn  rows ").Int(int64(page.offset + 1)).Byte('-').Int(int64(page.offset + len(page.lines))).Str(" of ").Int(int64(page.total))
		if page.offset < page.maxOffset {
			hint.Str("  ... more")
		}
		lines = append(lines, boxContentRow(hint.String(), innerWidth))
	}
	lines = append(lines, boxBottomBorder(innerWidth))

	return textbuf.Join(lines, "\n")
}

// screenHeight is the frame's row authority before and after the first resize.
// Paging and View MUST use it together so their available rows agree.
func (m Model) screenHeight() int {
	if m.height < 10 {
		return 24
	}
	return m.height
}

// overlayInnerWidth is the width inside an overlay box, between the space each
// side wall carries. The box is indented 2 columns, its two borders take 4, and
// 4 columns of margin keep it off the right edge of the terminal. It is clamped
// to [48, 96]: 48 is the width the dropdown was fixed at, and 96 caps it on an
// ultra-wide terminal.
func (m Model) overlayInnerWidth() int {
	return min(max(m.width-10, 48), 96)
}

// boxTopBorder draws the top of an overlay box, with the title reading out of
// the left corner: ╭─ title ────╮. A title wider than the box is clamped, so the
// frame closes whatever it says.
func boxTopBorder(title string, innerWidth int) string {
	// The row between the corners is innerWidth+2 wide, and the dash and the
	// two spaces around the title take 3 of it.
	name := []rune(title)
	if len(name) > innerWidth-2 {
		name = name[:max(innerWidth-2, 0)]
	}

	var tb textbuf.Buffer
	return tb.Str("╭─ ").Str(string(name)).Byte(' ').Repeat("─", innerWidth-len(name)-1).Str("╮").String()
}

// boxContentRow draws one row inside an overlay box. The text is clamped to the
// inner width, so a long line cannot break the frame. It is then padded, so
// every row of the box is one width.
func boxContentRow(text string, innerWidth int) string {
	row := []rune(text)
	if len(row) > innerWidth {
		row = row[:innerWidth]
	}

	var tb textbuf.Buffer
	return tb.Str("│ ").Str(string(row)).Repeat(" ", innerWidth-len(row)).Str(" │").String()
}

// boxBottomBorder draws the bottom of an overlay box.
func boxBottomBorder(innerWidth int) string {
	var tb textbuf.Buffer
	return tb.Str("╰").Repeat("─", innerWidth+2).Str("╯").String()
}

// wrapForBox splits text into rows of at most width runes, and reads no further
// once linesMax rows are ready. The caller states that bound: the current screen
// for a clipped region, or the input byte count for a scrollable explanation.
//
// It keeps the line breaks the author wrote, and breaks a longer line at its
// last space, or mid-word when one word fills the row. A tab becomes a space and
// a carriage return is dropped: both move the cursor inside a drawn row.
func wrapForBox(text string, width, linesMax int) []string {
	if width < 1 {
		width = 1
	}

	lines := make([]string, 0, linesMax)
	var line []rune
	breakAt := -1 // Rune index in line just after its last space, -1 when none.

	for _, r := range text {
		if len(lines) >= linesMax {
			return lines
		}
		if r == '\r' {
			continue
		}
		if r == '\t' {
			r = ' '
		}
		if r == '\n' {
			lines = append(lines, string(line))
			line, breakAt = line[:0], -1
			continue
		}

		line = append(line, r)
		if r == ' ' {
			breakAt = len(line)
		}
		if len(line) <= width {
			continue
		}

		cut := breakAt
		if cut < 1 {
			cut = width
		}
		lines = append(lines, strings.TrimRight(string(line[:cut]), " "))
		line = append(line[:0], line[cut:]...)
		breakAt = -1
	}

	if len(line) > 0 && len(lines) < linesMax {
		lines = append(lines, string(line))
	}
	return lines
}

// renderHelpOverlay renders help as a floating overlay.
// Shows full editor help when an editor is attached, or command-only help otherwise.
func (m Model) renderHelpOverlay(base string) string {
	var help string
	if m.hasEditor() {
		// The command lines derive from editorCommands, the table completion
		// reads, so the overlay never carries a second copy of a command's help.
		help = editorHelpCommands() + `
Modes:
  configure            Enter config mode (from operational mode)
  (config commands in operational mode auto-switch to config mode)

Load:
  load file absolute replace <path>    Replace entire config from file
  load file absolute merge <path>      Merge file at root
  load file relative replace <path>    Replace context subtree from file
  load file relative merge <path>      Merge file at current context
  load terminal absolute replace       Paste mode - replace entire config
  load terminal absolute merge         Paste mode - merge at root
  load terminal relative replace       Paste mode - replace context subtree
  load terminal relative merge         Paste mode - merge at context
  (Paste mode: type content, then Ctrl-D to apply)

Keys:
  Tab                  Complete / cycle suggestions
  ↑↓                   Navigate dropdown / scroll output
  Enter                Execute command / accept selection
  Ctrl-C               Cancel / clear input line
  Ctrl-D               Exit current mode / session (on empty line)
  Ctrl-U / Ctrl-W      Clear before cursor / delete word
  Esc                  Close overlay / clear input / quit

Press Esc to close this help.`
	} else {
		help = `Commands:
  Type operational commands (e.g., peer list, daemon status)
  Use pipe operators to format output:
    <cmd> | table          Render as table (default)
    <cmd> | json           Pretty-print JSON
    <cmd> | json compact   Single-line JSON
    <cmd> | match <pat>    Filter lines matching pattern
    <cmd> | count          Count output lines
  exit                     Exit CLI

Keys:
  Tab                  Complete / cycle suggestions
  ↑↓                   Navigate dropdown / browse history
  Shift+↑↓             Scroll viewport one line
  Ctrl+↑↓ / PgUp/PgDn Scroll viewport one page
  Enter                Execute command / accept selection
  Ctrl-C               Cancel / clear input line
  Ctrl-D               Exit CLI (on empty line)
  Ctrl-U / Ctrl-W      Clear before cursor / delete word
  Esc                  Close overlay / clear input / quit

Press Esc to close this help.`
	}

	overlay := overlayStyle.Render(help)

	// Center the overlay
	lines := strings.Split(base, "\n")
	overlayLines := strings.Split(overlay, "\n")

	// Simple overlay: just show it after a few lines of base
	var result textbuf.Buffer
	for i, line := range lines {
		if i < 3 {
			result.Str(line).Byte('\n')
		}
	}
	result.Byte('\n')
	for _, line := range overlayLines {
		result.Str(line).Byte('\n')
	}

	return result.String()
}

// promptColor returns the style the prompt wears, which is this session's
// state. Blue is operational mode, green is configuration mode, and magenta is
// a command that failed. Failure outranks the mode, because the operator needs
// to see the failure whichever mode they are in. It clears as soon as a command
// succeeds (Model.err, cleared in Model.Update).
func (m Model) promptColor() lipgloss.Style {
	if m.err != nil {
		return promptStyle
	}
	if m.mode == ModeOperational {
		return promptOperationalStyle
	}
	return promptConfigStyle
}

// buildPrompt returns the context-aware prompt string.
func (m Model) buildPrompt() string {
	style := m.promptColor()

	if m.mode == ModeOperational {
		return style.Render("ze> ")
	}

	if len(m.contextPath) == 0 {
		return style.Render("ze# ")
	}

	// The breadcrumb keeps the context color in every state. It says WHERE the
	// operator is, which a failed command does not change.
	contextStr := textbuf.Join(m.contextPath, " ")
	var context textbuf.Buffer
	label := context.Byte('[').Str(contextStr).Byte(']').String()
	var tb textbuf.Buffer
	return tb.Str(style.Render("ze")).Str(contextStyle.Render(label)).Str(style.Render("# ")).String()
}

// renderInputWithGhost renders the text input.
// Ghost text is rendered by the textinput's native suggestion feature,
// so this is a simple pass-through.
func (m Model) renderInputWithGhost() string {
	return m.textInput.View()
}
