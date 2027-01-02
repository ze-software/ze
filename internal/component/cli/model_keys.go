// Design: docs/architecture/config/yang-config-design.md — config editor
// Overview: model.go — TUI model struct and update dispatch

package cli

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// processStreamPipes selects the stream pipe boundary from the filesystem
// authority carried by this model. A daemon-hosted model must never open save
// destinations. The operator-local model owns the save lifecycle it receives.
func (m *Model) processStreamPipes(input string) (cmd string, format func(string) string, flags command.PipeFlags, saves *command.StreamSaves, errMsg string) {
	if m.filesystemAuthority == FilesystemAuthorityOperatorLocal {
		return command.ProcessStreamPipes(input, m.cliFormat)
	}
	cmd, format, flags, errMsg = command.ProcessRemoteStreamPipes(input, m.cliFormat)
	return cmd, format, flags, nil, errMsg
}

// handleKeyMsg dispatches keyboard input to the appropriate handler.
func (m Model) handleKeyMsg(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	key := tea.Key(msg)
	keyStr := key.String()

	// Active live view (dashboard / ping / traceroute, plain or piped) gets
	// first refusal on every key. Full-screen views absorb all keys; the piped
	// "| log" variants absorb only Esc/Ctrl-C/q and let other keys fall through
	// (so the scrollback stays scrollable). A single active-view delegate
	// replaces the former per-feature arms.
	if m.activeView != nil {
		if m.activeView.key(&m, keyStr) {
			return m, nil
		}
	}
	m.fitPromptInput()

	// Remote confirmation prompt takes priority alongside lifecycle confirms.
	if m.confirmRemote {
		answer := "n"
		if keyStr == keyEsc {
			answer = "esc"
		} else if key.Text == "y" || key.Text == "Y" {
			answer = "y"
		}
		m.endQuestion()
		return m, m.executeCommand(answer)
	}

	if m.confirmMonitored {
		return m.answerMonitoredQuit(key.Text)
	}

	// Lifecycle confirmation takes highest priority (quit, stop, restart).
	if m.confirmQuit || m.confirmStop || m.confirmRestart {
		confirmed := false
		if keyStr == keyEsc {
			if m.confirmQuit && !m.confirmExitConfig {
				return m.quitSession()
			}
			// Esc cancels config-exit and stop/restart confirmation.
		} else if key.Text == "y" || key.Text == "Y" {
			confirmed = true
		}
		if confirmed {
			alias := ""
			if m.confirmStop {
				alias = cmdStop
			}
			if m.confirmRestart {
				alias = cmdRestart
			}
			if canonical, recognized := contract.LifecycleCommand(alias); recognized {
				m.endQuestion()
				m.lastCommand = canonical
				return m, m.executeOperationalCommand(canonical)
			}
			if m.confirmQuit && m.confirmExitConfig {
				m.endQuestion()
				m.textInput.SetValue("")
				if m.editor == nil && m.editorBackend != nil {
					m.contextPath = nil
					m.isTemplate = false
					m.validationErrors = nil
					m.validationWarnings = nil
					m.SetMode(ModeOperational)
					m.updateCompletions()
					cmd := m.exitRemoteConfigCmd()
					return m, cmd
				}
				m.SetMode(ModeOperational)
				m.updateCompletions()
				return m, nil
			}
			if m.confirmQuit {
				return m.quitSession()
			}
		}
		// Any other key cancels, and uncovers what landed while it waited.
		m.endQuestion()
		return m, nil
	}

	// Escape descends exactly one reveal level, and the explanation is the
	// level it descends from first. It takes off the explanation and nothing
	// else: the operator typed those words to reach it, and the arm below
	// clears the whole input (AC-5).
	if keyStr == keyEsc && m.revealLevel() == revealExplanation {
		m.dismissReveal()
		return m, nil
	}

	// Page keys belong to the revealed explanation, including when a candidate
	// menu waits beneath it. They must not scroll output or dismiss the reveal.
	if m.revealLevel() == revealExplanation {
		switch key.Code {
		case tea.KeyPgUp:
			m.scrollExplanation(-1)
			return m, nil
		case tea.KeyPgDown:
			m.scrollExplanation(1)
			return m, nil
		}
	}

	if m.completionError {
		m.completionError = false
		m.statusMessage = ""
	}

	// Dropdown navigation takes priority
	if m.showDropdown && len(m.completions) > 0 {
		switch key.Code {
		case tea.KeyUp:
			m.selected--
			if m.selected < 0 {
				m.selected = len(m.completions) - 1
			}
			m.dismissReveal()
			return m, nil
		case tea.KeyDown:
			m.selected = (m.selected + 1) % len(m.completions)
			m.dismissReveal()
			return m, nil
		case tea.KeyEscape:
			m.showDropdown = false
			m.dismissReveal()
			m.selected = -1
			return m, nil
		case tea.KeyEnter:
			return m.handleEnter()
		case tea.KeyTab:
			if key.Mod.Contains(tea.ModShift) {
				return m.handleShiftTab()
			}
			return m.handleTab()
		}
	}

	// Handle help overlay
	if m.showHelp {
		if keyStr == keyEsc || keyStr == keyCtrlC {
			m.showHelp = false
			return m, nil
		}
		return m, nil // Ignore other keys when help is shown
	}

	// Handle paste mode (for load terminal ...)
	if m.pasteMode {
		return m.handlePasteModeKey(msg)
	}

	// Handle viewport scrolling with Shift+Arrow and PgUp/PgDown (when no dropdown)
	if m.showViewport && !m.showDropdown {
		switch {
		case key.Code == tea.KeyUp && key.Mod.Contains(tea.ModShift):
			m.viewport.ScrollUp(1)
			return m, nil
		case key.Code == tea.KeyDown && key.Mod.Contains(tea.ModShift):
			m.viewport.ScrollDown(1)
			return m, nil
		case key.Code == tea.KeyPgUp || (key.Code == tea.KeyUp && key.Mod.Contains(tea.ModCtrl)):
			m.viewport.PageUp()
			return m, nil
		case key.Code == tea.KeyPgDown || (key.Code == tea.KeyDown && key.Mod.Contains(tea.ModCtrl)):
			m.viewport.PageDown()
			return m, nil
		}
	}

	// Handle command history with Up/Down arrows
	switch key.Code {
	case tea.KeyUp:
		return m.handleHistoryUp(), nil
	case tea.KeyDown:
		return m.handleHistoryDown(), nil
	}

	switch {
	case keyStr == keyCtrlC:
		// Ctrl+C follows shell conventions: stop an active monitor, or dismiss
		// any reveal/menu and clear the input line without ever quitting.
		if m.monitorSession != nil {
			m.dismissReveal()
			m.stopMonitorSession()
			return m, nil
		}
		m.clearInputLine()
		return m, nil

	case keyStr == keyCtrlD && m.textInput.Value() == "":
		// Ctrl+D on an empty prompt acts like "exit" (stopping an active monitor
		// first). With text present, Ctrl+D falls through to textInput to delete
		// the character forward.
		m.dismissReveal()
		m.showDropdown = false
		m.selected = -1
		if m.monitorSession != nil {
			m.stopMonitorSession()
			return m, nil
		}
		return m.exitSession(true)

	case keyStr == keyEsc:
		// Every branch below leaves the prompt, so the reveal goes first.
		m.dismissReveal()
		// Stop active monitor session before considering quit.
		if m.monitorSession != nil {
			m.stopMonitorSession()
			return m, nil
		}
		// Escape with input or non-config viewport: clear and return to config view.
		if m.textInput.Value() != "" {
			m.clearInputLine()
			return m, nil
		}
		if m.hasEditor() && !m.showingConfig {
			m.clearInputLine()
			return m, nil
		}
		return m.requestExit(exitRequestEscape)

	case key.Code == tea.KeyTab && key.Mod.Contains(tea.ModShift):
		return m.handleShiftTab()

	case key.Code == tea.KeyTab:
		return m.handleTab()

	case key.Text == "?" && !m.cursorInQuote():
		// Inside an open quoted value ? is a character of the value, a URL
		// query string being the common case, so that key skips this arm
		// and the text arm below inserts it.
		//
		// ? reveals the long explanation of the candidate the operator has
		// singled out, in the box Tab opens. The candidate's summary is
		// already on message line 2, read from the selection (model_render.go
		// warningText), so this key adds the text that row cannot hold.
		//
		// With no candidate singled out there is nothing to explain, so ? does
		// what Tab does.
		if comp, ok := m.selectedCandidate(); ok {
			m.revealCandidateExplanation(comp)
			return m, nil
		}
		return m.handleTab()

	case key.Code == tea.KeyEnter:
		m.dismissReveal()
		return m.handleEnter()

	case key.Text != "":
		// Typing dismisses whatever the completion machinery revealed and
		// resets history browsing. The rune still reaches the input below.
		m.dismissReveal()
		m.history.resetBrowsing()
		// Pass to text input
		m.textInput, cmd = m.textInput.Update(msg)
		m.updateCompletions()
		return m, tea.Batch(cmd, m.scheduleValidation())
	}

	// All other key types (including Backspace): forward to text input for processing
	m.dismissReveal()
	m.history.resetBrowsing()
	m.textInput, cmd = m.textInput.Update(msg)
	m.updateCompletions()
	return m, tea.Batch(cmd, m.scheduleValidation())
}

// clearInputLine clears the prompt input, overlays, history browsing, and
// transient status, restoring the config view when non-config output was shown.
func (m *Model) clearInputLine() {
	m.dismissReveal()
	m.textInput.SetValue("")
	m.showDropdown = false
	m.selected = -1
	m.ghostText = ""
	m.syncGhostSuggestions()
	m.completions = nil
	m.history.resetBrowsing()
	m.statusMessage = ""
	m.windowOutcome = ""
	if m.hasEditor() && !m.showingConfig {
		m.showConfigContent()
	}
	m.updateCompletions()
}

// exitRequest names the exit the operator asked for. It is fixed when the
// operator asks, so an exit that waits behind commands in flight is carried
// out as it was typed.
type exitRequest uint8

const (
	exitRequestUnspecified exitRequest = iota
	// exitRequestLeaveConfig is `exit` or Ctrl-D in config mode: return to
	// operational mode, asking first when changes are pending.
	exitRequestLeaveConfig
	// exitRequestQuit is `quit`, or `exit` or Ctrl-D in operational mode:
	// end the session, asking first when changes are pending.
	exitRequestQuit
	// exitRequestEscape is Escape on an empty prompt over the config view:
	// always ask before ending the session.
	exitRequestEscape
)

// exitSession exits configuration mode to operational mode when exitConfigOnly
// is true in config mode, or terminates the session otherwise, prompting if
// changes are pending. The exit waits for the commands in flight before it
// (requestExit).
func (m Model) exitSession(exitConfigOnly bool) (tea.Model, tea.Cmd) {
	m.textInput.SetValue("")
	if exitConfigOnly {
		if m.mode == ModeConfig {
			return m.requestExit(exitRequestLeaveConfig)
		}
	}
	return m.requestExit(exitRequestQuit)
}

// requestExit carries out an exit once every command entered before it has
// answered. An exit is a command of the session like any other
// (dispatchQueue): typed or pasted behind `show ...`, it is never refused for
// arriving while that command is in flight, and it is decided against the
// editor only once that answer is on screen. The question it may ask then
// holds the feedback row until it is answered (askQuestion), even over the
// answers of commands typed after the exit, so the key that answers it
// answers a question the operator can see. With nothing in flight it is
// decided at once.
func (m Model) requestExit(request exitRequest) (tea.Model, tea.Cmd) {
	if m.dispatch.busy() {
		wait, done := m.dispatch.reserve()
		return m, func() tea.Msg {
			if !m.dispatch.await(wait) {
				done()
				return nil
			}
			return exitTurnMsg{request: request, turnDone: done}
		}
	}
	return m.decideExit(request)
}

// decideExit carries out an exit request against the editor's pending
// changes. It reads the editor, so it MUST run in Update with no command in
// flight, or while holding the request's own dispatch turn (exitTurnMsg).
func (m Model) decideExit(request exitRequest) (tea.Model, tea.Cmd) {
	switch request {
	case exitRequestLeaveConfig:
		if m.hasPendingChanges() {
			m.askQuestion(questionLeaveConfig, "Pending changes. Use 'commit now', 'discard all', or type y to force exit.")
			return m, nil
		}
		if m.editor == nil && m.editorBackend != nil {
			m.contextPath = nil
			m.isTemplate = false
			m.validationErrors = nil
			m.validationWarnings = nil
			m.SetMode(ModeOperational)
			m.updateCompletions()
			cmd := m.exitRemoteConfigCmd()
			return m, cmd
		}
		m.SetMode(ModeOperational)
		m.updateCompletions()
		return m, nil
	case exitRequestQuit:
		if m.hasPendingChanges() {
			m.askQuestion(questionQuit, "Pending changes. Use 'commit now', 'discard all', or type y to force quit.")
			return m, nil
		}
		if m.monitorSession != nil {
			m.stopMonitorSession()
		}
		return m.quitSession()
	case exitRequestEscape:
		if m.hasPendingChanges() {
			m.askQuestion(questionQuit, "Pending changes. Use 'commit now', 'discard all', or type y to force quit.")
			return m, nil
		}
		// The question of a monitored commit asks about quitting too.
		if view, open := m.monitoredView(); open {
			if view.startedHere {
				return m.quitSession()
			}
		}
		m.askQuestion(questionQuit, "Quit? (Esc/y to confirm, any other key to cancel)")
		return m, nil
	case exitRequestUnspecified:
		// No caller asks for it: exitSession and the Escape arm name a request.
	}
	panic("BUG: decideExit: unspecified exit request")
}

// lifecycleQuestion names a question askQuestion puts up, and so the confirm
// flag the lifecycle arm of handleKeyMsg reads to answer it.
type lifecycleQuestion uint8

const (
	questionUnspecified lifecycleQuestion = iota
	// questionQuit sets confirmQuit: y or Esc ends the session.
	questionQuit
	// questionLeaveConfig sets confirmQuit and confirmExitConfig: y returns to
	// operational mode, Esc cancels.
	questionLeaveConfig
	// questionStop sets confirmStop: y stops the daemon.
	questionStop
	// questionRestart sets confirmRestart: y restarts the daemon.
	questionRestart
	// questionRemote holds a daemon confirmation prompt waiting for y/n/Esc.
	questionRemote
	// questionMonitoredQuit sets confirmMonitored: a keeps the monitored commit and
	// quits, y quits, and every other key stays (answerMonitoredQuit).
	questionMonitoredQuit
)

// askQuestion puts a lifecycle question on the feedback row and sets the
// confirm flag that answers it, after clearing every other: one question
// waits at a time, and the key that answers it answers the question drawn (a
// `stop` asked while a `quit` waits for its turn is replaced by the quit's
// question once that turn comes, and no key answers both). The lifecycle arm of handleKeyMsg MUST end it with
// endQuestion. The question replaces the status on the row and is drawn
// before any error (feedbackLine): a command answer, a draft poll or a
// commit-confirmed countdown that lands while it waits writes the status or
// the error beneath it, and a key that cancels the question uncovers them.
func (m *Model) askQuestion(kind lifecycleQuestion, question string) {
	m.endQuestion()
	switch kind {
	case questionQuit:
		m.confirmQuit = true
	case questionLeaveConfig:
		m.confirmQuit = true
		m.confirmExitConfig = true
	case questionStop:
		m.confirmStop = true
	case questionRestart:
		m.confirmRestart = true
	case questionRemote:
		m.confirmRemote = true
	case questionMonitoredQuit:
		m.confirmMonitored = true
	case questionUnspecified:
		panic("BUG: askQuestion: unspecified question")
	}
	m.statusMessage = ""
	m.question = question
	if m.confirmMonitored {
		m.syncViewportHeight() // It can take more than one row.
	}
}

// endQuestion clears the lifecycle question and every confirm flag. It MUST
// be called by each arm that answers a question askQuestion put up.
func (m *Model) endQuestion() {
	m.question = ""
	m.confirmQuit = false
	m.confirmExitConfig = false
	m.confirmStop = false
	m.confirmRestart = false
	m.confirmRemote = false
	if m.confirmMonitored {
		m.confirmMonitored = false
		m.syncViewportHeight()
	}
}

// isCommentedSuggestion reports whether comp is a schema suggestion carrying a
// per-value comment that must be shown on the first Tab before being applied.
func isCommentedSuggestion(comp Completion) bool {
	return comp.Suggested && comp.ShortHelp != ""
}

// handleTab handles Tab key press.
func (m Model) handleTab() (tea.Model, tea.Cmd) {
	if m.showDropdown && len(m.completions) > 0 {
		if len(m.completions) == 1 {
			// Single candidate already shown in dropdown (e.g., a commented
			// suggestion): second Tab applies it and advances.
			m.applyCompletion(m.completions[0])
			m.showDropdown = false
			m.dismissReveal()
			m.selected = -1
			m.updateCompletions()
			if len(m.completions) > 1 {
				m.showDropdown = true
				m.selected = 0
				m.syncGhostSuggestions()
			}
			return m, nil
		}
		// Cycle through dropdown without issuing any new completion request.
		m.selected = (m.selected + 1) % len(m.completions)
		return m, nil
	}

	// Ensure completions are populated; ask live producers on explicit Tab.
	if len(m.completions) == 0 || m.completionPending {
		m.updateCompletionsOnRequest()
		if m.completionError {
			return m, nil
		}
	}

	if len(m.completions) == 1 && isCommentedSuggestion(m.completions[0]) {
		// Show a single suggestion with its comment before applying it so the
		// operator reads the comment; the next Tab or Enter writes it.
		m.showDropdown = true
		m.selected = 0
		m.syncGhostSuggestions()
		return m, nil
	}

	if m.ghostText != "" && !m.showDropdown {
		// Accept ghost text (common prefix of multiple matches, or single match)
		if len(m.completions) > 1 {
			// Multiple matches: apply common prefix without trailing space, filter
			// retained candidates in place (sending no second request), and show dropdown.
			extended := m.textInput.Value() + m.ghostText
			m.textInput.SetValue(extended)
			m.textInput.CursorEnd()
			prefix := m.filterPrefixAfterGhost(extended)
			m.completions = filterCompletionsByPrefix(m.completions, prefix)
			m.ghostText = ""
			m.completionPending = false
			if len(m.completions) > 1 {
				m.showDropdown = true
				m.selected = 0
			} else if len(m.completions) == 1 && isCommentedSuggestion(m.completions[0]) {
				m.showDropdown = true
				m.selected = 0
			}
			m.syncGhostSuggestions()
			return m, nil
		}
		// Single match: apply full completion with trailing space and refresh.
		m.applyCompletion(m.completions[0])
		m.updateCompletions()
		return m, nil
	}

	if len(m.completions) > 1 {
		// Show dropdown on Tab when multiple matches
		m.showDropdown = true
		m.selected = 0
		return m, nil
	}

	if len(m.completions) == 1 {
		// Skip hint-only completions (e.g., <value>, <string>) -- display-only, not applicable
		if m.completions[0].Type == completionHint {
			return m, nil
		}
		// Single completion: apply it and advance
		m.applyCompletion(m.completions[0])
		m.updateCompletions()
		// Auto-show dropdown if applying the completion reveals next-level options
		if len(m.completions) > 1 {
			m.showDropdown = true
			m.selected = 0
		}
		return m, nil
	}

	// The completion list is exhausted, so Tab has nothing left to add. It
	// reveals the explanation the command declares instead (AC-4).
	m.revealExplanation()
	return m, nil
}

func (m *Model) filterPrefixAfterGhost(extended string) string {
	if m.completionTail > 0 {
		newTail := min(m.completionTail+len(m.ghostText), len(extended))
		m.completionTail = newTail
		return extended[len(extended)-newTail:]
	}
	fields := strings.Fields(extended)
	if len(fields) == 0 {
		return ""
	}
	return fields[len(fields)-1]
}

func filterCompletionsByPrefix(completions []Completion, prefix string) []Completion {
	if prefix == "" {
		return completions
	}
	filtered := make([]Completion, 0, len(completions))
	for _, comp := range completions {
		if strings.HasPrefix(comp.Text, prefix) {
			filtered = append(filtered, comp)
		}
	}
	return filtered
}

// revealExplanation puts the long explanation of the typed command on the
// screen. When the command declares none, the message line says so. It invents
// no text: an unknown command and a command with no explanation both leave the
// level where it is.
//
// It MUST run after the last updateCompletions call on the path. That function
// calls dismissReveal whenever one candidate or none is left. That is the state
// which brings Tab here, so a reveal written before it is erased by it.
func (m *Model) revealExplanation() {
	input, ok := m.commandCompleterInput()
	if !ok {
		// The command completer is not the completion source for this input, so
		// nothing here knows what the operator typed. Config paths are the
		// config editor's own completion and declare no long form.
		return
	}

	m.revealExplanationOf(input)
}

// selectedCandidate answers the candidate the operator has singled out. That is
// the menu selection while the menu is open, and the one match ghost text offers
// while the menu is closed. It answers false when they singled out none.
func (m Model) selectedCandidate() (Completion, bool) {
	if m.showDropdown && m.selected >= 0 && m.selected < len(m.completions) {
		return m.completions[m.selected], true
	}
	if len(m.completions) == 1 && m.ghostText != "" {
		return m.completions[0], true
	}
	return Completion{}, false
}

// cursorInQuote reports whether the cursor sits inside an open double-quoted
// value. Only the input before the cursor counts, because that is where a typed
// character lands: a quote the operator opened later on the line, or closed
// earlier, says nothing about the cursor. The text input counts its cursor in
// runes, so the prefix is cut in runes.
func (m Model) cursorInQuote() bool {
	runes := []rune(m.textInput.Value())
	return quoteOpen(string(runes[:min(m.textInput.Position(), len(runes))]))
}

// revealCandidateExplanation puts the long explanation of one CANDIDATE on the
// screen. The operator has typed a prefix and highlighted a name. So the command
// to explain is the one the candidate would produce, and never the text now in
// the prompt.
func (m *Model) revealCandidateExplanation(comp Completion) {
	if input, ok := m.commandCompleterInput(); ok {
		m.revealExplanationOf(completedTailInput(input, m.completionTail, comp))
		return
	}

	// The command completer is not the source, so the candidate is a config
	// path. A config node declares the same two texts a command declares. The
	// ze:help extension is the one-line summary the menu row shows. The YANG
	// description is the explanation, and it is often a paragraph. The box takes
	// the explanation alone, so the row and the box never say one thing twice.
	// A node that declares no description declares no explanation, and
	// revealDeclared says so.
	m.revealDeclared(subjectOf(completedInput(m.textInput.Value(), comp.Text)), comp.Description)
}

// subjectOf names the command or the config path an explanation is about. A
// pipe operator explains nothing about it, so the subject is the command part,
// read under the one grammar (command.ReadCommandPart), where a quoted pipe is
// part of a word. TreeCompleter.Explain reads the same grammar.
func subjectOf(input string) string {
	commandPart, _ := command.ReadCommandPart(input)
	return textbuf.Join(strings.Fields(commandPart), " ")
}

// revealDeclared puts one declared text on the screen for one subject. An empty
// text is the subject declaring none, and the message row says which rather
// than leaving the operator with a key that did nothing.
func (m *Model) revealDeclared(subject, text string) {
	if subject == "" {
		return
	}
	if text == "" {
		// Silence would leave the operator unable to tell an undeclared
		// explanation from a dead key, so the message line says which it is.
		// It reads "<command>: <what>", the shape the ? hint uses.
		var tb textbuf.Buffer
		m.completionHint = tb.Str(subject).Str(": no explanation is declared").String()
		m.completionHintDim = true
		return
	}
	m.explanation = text
	m.explanationSubject = subject
	m.explanationOffset = 0
}

// revealExplanationOf puts the long explanation of one command on the screen.
// The caller states which command: the text in the prompt for Tab, and the text
// the highlighted candidate would produce for ?.
func (m *Model) revealExplanationOf(input string) {
	text, _ := m.commandCompleter.Explain(input)
	m.revealDeclared(subjectOf(input), text)
}

// handleShiftTab handles Shift+Tab key press.
func (m Model) handleShiftTab() (tea.Model, tea.Cmd) {
	if m.showDropdown && len(m.completions) > 0 {
		m.selected--
		if m.selected < 0 {
			m.selected = len(m.completions) - 1
		}
	}
	return m, nil
}

// handleEnter handles Enter key press.
func (m Model) handleEnter() (tea.Model, tea.Cmd) {
	// If dropdown is showing, apply selected completion
	if m.showDropdown && m.selected >= 0 && m.selected < len(m.completions) {
		m.applyCompletion(m.completions[m.selected])
		m.showDropdown = false
		m.dismissReveal()
		m.selected = -1
		m.updateCompletions()
		return m, nil
	}

	m.windowOutcome = "" // The operator had it on the screen while they typed.
	input := strings.TrimSpace(m.textInput.Value())
	if input == "" {
		// Empty Enter refreshes config view when viewport shows non-config content.
		if m.hasEditor() {
			m.showConfigContent()
			m.statusMessage = ""
		}
		return m, nil
	}

	// The verbs taken here, before dispatch (run, exit, quit, stop, restart,
	// clear), read no position, so behind `top` each behaves exactly as without
	// it: line is the input with any leading `top` dropped, and only the verb
	// tests read it. History and dispatch keep input, the line as typed.
	line := input
	if m.mode == ModeConfig {
		line, _ = LineBehindTop(input)
	}

	// Handle mode switching commands.
	// "run <args>" in config mode -> one-shot execution, stay in config mode.
	// "configure" in operational mode -> switch to config mode.
	// Config commands (set, delete, etc.) in operational mode -> switch to config mode and execute.
	if m.mode == ModeConfig && strings.HasPrefix(line, cmdRun+" ") {
		args := strings.TrimSpace(strings.TrimPrefix(line, cmdRun))
		m.textInput.SetValue("")
		m.recordHistory(input)
		m.showDropdown = false
		m.dismissReveal()
		m.selected = -1
		m.ghostText = ""
		m.syncGhostSuggestions()
		m.completions = nil
		if args == "clear" {
			m.outputBuf.Reset()
			m.showConfigContent()
			m.statusMessage = ""
			return m, nil
		}
		if spec, ok := resolveView(args); ok {
			// Registry longest-prefix match (editor "run" mode); the line is
			// admitted before its view opens. openTypedView mutates m, so
			// evaluate it before returning m.
			cmd := m.openTypedView(spec, args)
			return m, cmd
		}
		if isMonitorCommand(args) {
			cmd := m.startMonitorSession(args)
			return m, cmd
		}
		if m.isInteractiveCommand(args) {
			cmd := m.startInteractiveSession(args)
			return m, cmd
		}
		m.statusMessage = "running..."
		return m, m.executeOperationalCommand(args)
	}
	if m.mode == ModeConfig && line == cmdRun {
		m.textInput.SetValue("")
		m.statusMessage = "usage: run <command>"
		return m, nil
	}
	if m.mode == ModeOperational {
		if handleSetCLIFormat(input, &m) {
			m.recordHistory(input)
			return m, nil
		}
		configure := IsConfigureCommand(input)
		if configure || ShouldEnterConfigMode(input, m.registeredOperational) {
			if err := m.configAuthorizer.AuthorizeEntry(m.configName); err != nil {
				m.textInput.SetValue("")
				m.updateCompletions()
				return m, func() tea.Msg { return commandResultMsg{err: err} }
			}
			if !m.hasEditor() {
				m.textInput.SetValue("")
				m.statusMessage = "config mode not available (no config file loaded)"
				return m, nil
			}
			if m.editor == nil && m.editorBackend != nil && configure {
				m.textInput.SetValue("")
				cmd := m.enterRemoteConfig()
				return m, cmd
			}
			m.SetMode(ModeConfig)
			if configure {
				m.textInput.SetValue("")
				m.updateCompletions()
				return m, nil
			}
			// Entry grants no mutation. Dispatch still checks the command.
			line, _ = LineBehindTop(input)
		}
	}

	// Handle exit/quit here, not through dispatchCommand. While commands are
	// in flight the exit takes its turn behind them (requestExit).
	// In config mode, "exit" returns to operational mode (like NOS convention).
	// In operational mode, "exit" and "quit" terminate the CLI.
	if line == cmdExit || line == cmdQuit {
		return m.exitSession(line == cmdExit)
	}

	// Handle stop/restart: daemon lifecycle commands with confirmation.
	// These affect all connected users, so require y/N confirmation.
	if line == cmdStop {
		if m.commandExecutor == nil {
			m.textInput.SetValue("")
			m.statusMessage = "stop not available (not connected to daemon)"
			return m, nil
		}
		m.textInput.SetValue("")
		m.askQuestion(questionStop, "This will shut down the daemon. Continue? [y/N]")
		return m, nil
	}
	if line == cmdRestart {
		if m.commandExecutor == nil {
			m.textInput.SetValue("")
			m.statusMessage = "restart not available (not connected to daemon)"
			return m, nil
		}
		m.textInput.SetValue("")
		m.askQuestion(questionRestart, "This will restart the daemon. Continue? [y/N]")
		return m, nil
	}

	// Save to history
	m.recordHistory(input)

	// Clear input
	m.textInput.SetValue("")
	m.showDropdown = false
	m.dismissReveal()
	m.selected = -1
	m.ghostText = ""
	m.syncGhostSuggestions()
	m.completions = nil

	// Clear scrollback.
	if line == "clear" {
		m.outputBuf.Reset()
		if m.hasEditor() {
			m.showConfigContent()
		} else {
			m.setViewportContent("")
			m.viewport.GotoTop()
		}
		m.statusMessage = ""
		return m, nil
	}

	// Execute command -- dispatch based on mode
	if m.mode == ModeOperational {
		m.lastCommand = input
		m.writeCommandEcho()
		if spec, ok := resolveView(input); ok {
			// Registry longest-prefix match (operational mode); the line is
			// admitted before its view opens. openTypedView mutates m, so
			// evaluate it before returning m.
			cmd := m.openTypedView(spec, input)
			return m, cmd
		}
		if isMonitorCommand(input) {
			cmd := m.startMonitorSession(input)
			return m, cmd
		}
		if m.isInteractiveCommand(input) {
			cmd := m.startInteractiveSession(input)
			return m, cmd
		}
		m.statusMessage = "running..."
		return m, m.executeOperationalCommand(input)
	}
	return m, m.executeCommand(input)
}

// handlePasteModeKey handles key input during paste mode.
// Ctrl-D ends paste mode and processes the buffer.
// Enter adds a newline to the buffer.
// Other characters are accumulated.
func (m Model) handlePasteModeKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := tea.Key(msg)
	keyStr := key.String()

	switch {
	case keyStr == keyCtrlD:
		// End paste mode and process buffer
		return m.finishPasteMode()

	case keyStr == keyCtrlC || keyStr == keyEsc:
		// Cancel paste mode
		m.pasteMode = false
		m.pasteBuffer.Reset()
		m.statusMessage = "Paste mode canceled"
		return m, nil

	case key.Code == tea.KeyEnter:
		// Add newline to buffer
		m.pasteBuffer.WriteString("\n")
		return m, nil

	case key.Code == tea.KeyBackspace:
		// Remove last character from buffer
		s := m.pasteBuffer.String()
		if s != "" {
			m.pasteBuffer.Reset()
			m.pasteBuffer.WriteString(s[:len(s)-1])
		}
		return m, nil

	case key.Text != "":
		// Accumulate characters (includes space)
		m.pasteBuffer.WriteString(key.Text)
		return m, nil
	}

	// Keyboard input: unhandled keys are intentionally ignored (no action needed)
	return m, nil
}

// finishPasteMode ends paste mode and applies the buffered content.
func (m Model) finishPasteMode() (tea.Model, tea.Cmd) {
	content := m.pasteBuffer.String()
	m.pasteMode = false
	m.pasteBuffer.Reset()

	if strings.TrimSpace(content) == "" {
		m.statusMessage = "Paste mode: no content to apply"
		return m, nil
	}

	// The paste lands where `load terminal` ran, which is the root under
	// `top`. It is applied on a copy at that position, as a dispatched
	// command runs on a copy, so the real position stays where it is and the
	// result's view is drawn there. When another command is already in flight,
	// queue the paste on m.dispatch so it never races the active turn.
	at := m
	at.contextPath = m.pasteModePosition
	location := m.pasteModeLocation
	action := m.pasteModeAction
	if m.dispatch.busy() {
		wait, done := m.dispatch.reserve()
		return m, func() tea.Msg {
			if !m.dispatch.await(wait) {
				done()
				return nil
			}
			result, err := at.applyLoad(location, action, content, loadSourceTerminal)
			return commandResultMsg{result: result, err: err, turnDone: done}
		}
	}
	result, err := at.applyLoad(location, action, content, loadSourceTerminal)
	if err != nil {
		m.setError(err)
		return m, nil
	}

	// Apply the result
	m.applyResult(result)
	return m, nil
}

// handleHistoryUp recalls the previous command from history.
func (m Model) handleHistoryUp() tea.Model {
	value, ok := m.history.Up(m.textInput.Value())
	if !ok {
		return m
	}
	m.dismissReveal()
	m.textInput.SetValue(value)
	m.textInput.CursorEnd()
	m.updateCompletions()
	return m
}

// handleHistoryDown recalls the next command from history, or restores the original input.
func (m Model) handleHistoryDown() tea.Model {
	value, ok := m.history.Down()
	if !ok {
		return m
	}
	m.dismissReveal()
	m.textInput.SetValue(value)
	m.textInput.CursorEnd()
	m.updateCompletions()
	return m
}

// cliFormatLeafPath is the schema leaf an operator sets for the daemon-wide
// version of the choice `set cli format` makes for one session. That leaf's
// enumeration declares which formats exist, so this command reads it rather
// than spelling the set again (ai/rules/principles.md).
const cliFormatLeafPath = "environment/cli/format/default"

// cliFormatNames answers the formats `set cli format` accepts, sorted.
//
// It answers nil when the model carries no schema and when the leaf carries no
// enumeration. A caller MUST read nil as "the schema did not answer" and refuse
// every value, never as "every format is valid": the set is the guard, so an
// unread schema has to close it (ai/rules/principles.md).
func (m *Model) cliFormatNames() []string {
	if m.validator == nil {
		return nil
	}
	return sessionFormatNames(m.validator.schema)
}

// cliFormatCommandPath is the setting path `set cli format` names, as the
// operator types it.
var cliFormatCommandPath = []string{"cli", "format"}

// appendCLIFormatCompletions offers `set cli format` and the formats names
// holds. An empty names offers the command alone, so a session whose schema did
// not answer completes nothing rather than completing a format it will refuse.
func appendCLIFormatCompletions(completions []Completion, input string, names []string) []Completion {
	const cmd = "set cli format"
	if input == "" || strings.HasPrefix(cmd, input) {
		return append(completions, Completion{
			Text: cmd, ShortHelp: "Set default output format", Type: completionCommand,
		})
	}
	var tb textbuf.Buffer
	cmdSpace := tb.Str(cmd).Byte(' ').String()
	if input == cmd || input == cmdSpace {
		for _, name := range names {
			completions = append(completions, Completion{
				Text: tb.Reset().Str(cmd).Byte(' ').Str(name).String(), ShortHelp: tb.Reset().Str(name).Str(" format").String(), Type: completionValue,
			})
		}
		return completions
	}
	if strings.HasPrefix(input, cmdSpace) {
		partial := input[len(cmdSpace):]
		for _, name := range names {
			if strings.HasPrefix(name, partial) {
				completions = append(completions, Completion{
					Text: tb.Reset().Str(cmd).Byte(' ').Str(name).String(), ShortHelp: tb.Reset().Str(name).Str(" format").String(), Type: completionValue,
				})
			}
		}
	}
	return completions
}

// handleSetCLIFormat handles `set cli format [<value>]` in operational mode.
// Returns true if the input was handled.
func handleSetCLIFormat(input string, m *Model) bool {
	var schema *config.Schema
	if m.validator != nil {
		schema = m.validator.schema
	}
	answer, handled, err := ExecuteSessionFormat(schema, input, m.cliFormat)
	if !handled {
		return false
	}
	m.textInput.SetValue("")
	if err != nil {
		m.statusMessage = ""
		m.setError(err)
		return true
	}
	m.cliFormat = answer.Format
	m.statusMessage = answer.Output
	return true
}
