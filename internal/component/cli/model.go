// Design: docs/architecture/config/yang-config-design.md — config editor
// Detail: model_keys.go — keyboard input handling
// Detail: model_render.go — View rendering, dropdown, message lines
// Detail: model_mode.go — editor mode switching (config/operational)
// Detail: model_search.go — config search and prefix-token matching
// Detail: history.go — command history persistence to zefs
// Detail: model_dashboard.go — dashboard session lifecycle
// Detail: model_output.go — bounded interactive display retention
// Detail: model_input.go — current prompt and input frame sizing

package cli

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Styles for the editor UI.
//
// The prompt carries three colors, and the color IS the state. An operator
// reads it on the line they are typing:
//
//   - blue (33) in operational mode, where a command runs against the daemon.
//   - green (82) in configuration mode, where an edit stages and nothing
//     reaches the daemon until commit.
//   - magenta (205) when the LAST command failed, in either mode. It clears on
//     the next command that succeeds.
//
// Owner directive, 2026-08-24. This deliberately reassigns three roles that
// `docs/architecture/cli/color-system.md` gives to structure, value and
// context. That page records the new mapping.
var (
	// promptStyle is the failure color, and the prompt wears it whenever
	// Model.err is set. It is the old unconditional prompt color: the hue an
	// operator already associates with the prompt now means something.
	promptStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("205"))
	// promptOperationalStyle colors `ze> `. A command typed here reaches the
	// daemon, so the prompt says so before the operator presses enter.
	promptOperationalStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("33"))
	// promptConfigStyle colors `ze# ` and `ze[...]# `. An edit typed here
	// stages and reaches nothing until commit.
	promptConfigStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("82"))
	successStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("82"))
	welcomeStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("226"))
	errorStyle        = lipgloss.NewStyle().Foreground(lipgloss.Color("196"))
	dimStyle          = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	hintStyle         = lipgloss.NewStyle().Foreground(lipgloss.Color("73"))
	warnStyle         = lipgloss.NewStyle().Foreground(lipgloss.Color("214"))
	contextStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("33"))
	// styleAsIs adds nothing to the text it renders. A row that composes its own
	// styled spans is already final, and this keeps the pair warningText answers
	// one shape for every row (model_render.go).
	styleAsIs    = lipgloss.NewStyle()
	overlayStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("62")).
			Padding(1, 2).
			Background(lipgloss.Color("236"))
	// errorLineStyle highlights lines with validation errors (red text on dark background).
	errorLineStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("196")).
			Background(lipgloss.Color("52"))
	// warningLineStyle highlights lines with validation warnings (yellow text on dark background).
	warningLineStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("226")).
				Background(lipgloss.Color("58"))
)

// changeTexts is the pair of texts a diff gutter compares: the content a view
// shows and the original it is marked against. lineMapping places the rows
// of content in the validated text, as viewportData.lineMapping places the
// rows of the view's own content.
type changeTexts struct {
	content     string
	original    string
	lineMapping map[int]int
}

// viewportData bundles content with its line mapping for display.
// This ensures content and mapping always travel together, avoiding implicit coupling.
type viewportData struct {
	renderError     error  // A protected credential could not be prepared for the requested view.
	recoverable     bool   // The viewport contains credentials released by the edit policy.
	content         string // The text content to display
	originalContent string // Original content for diff gutter
	hasOriginal     bool   // True when originalContent was explicitly set (distinguishes "not set" from "empty = new block")
	forceChanges    bool   // Force diff gutter even when changes column is disabled (used by show changes and show | compare)

	// lineMapping maps each row of content (1-based) to the line of the
	// validated text it stands for (1-based), at the root and under a path
	// alike (Model.validationLineMapping). Nil means content is the validated
	// text row for row. A row with no entry carries no hint, so an empty map
	// places none.
	lineMapping map[int]int

	// fullBlocks holds content and originalContent in config.FormFile, for a
	// view under a path whose two texts print the screen's short forms and
	// differ. The diff gutter line-diffs two texts there, and a change view
	// never prints a short form, so it diffs these, and places its rows
	// through their own lineMapping: the rows of the full blocks are not the
	// rows of content. Nil at the root, where the tree diff reads the trees
	// and writes its own lines, for a view with no change to mark, and for a
	// compare, whose texts are full blocks already.
	fullBlocks *changeTexts

	// noValidationHighlight suppresses validation error/warning styling for views
	// whose lines do not correspond to the validated content.
	//
	// runValidation validates ContentAtPath(nil) -- the full config serialized at
	// root -- specifically "so that line numbers align with what the user sees"
	// (model_commands_commit.go). A pruned compare view is a DIFFERENT string, so
	// its working-line numbers do not index the validated content and
	// highlightValidationIssues would style an unrelated line. Mapping pruned lines
	// back is not reliable either: identical lines (closing braces, or the same leaf
	// value under two peers) bind to the wrong parent. Showing no marker beats
	// showing a wrong one -- `show | errors` remains the accurate view.
	noValidationHighlight bool

	// secretChanges names each secret leaf whose value moved between the two
	// sides of this view, as a dotted path. Both sides render the same
	// placeholder, so the text diff reads them as equal and marks the line
	// unchanged. setViewportData writes one line per path, and nothing else can:
	// both values are gone by the time the diff has text.
	secretChanges []string

	// path is the position this view was built at, nil for the root.
	// setViewportData picks the diff annotator from it, never from the
	// model's position: `top show` draws a root view while the operator sits
	// inside a context, and `show <path>` draws a sub-view at the root.
	path []string
}

// CommandModeCompleter provides completions for command mode.
// CommandCompleter implements it for operational commands.
type CommandModeCompleter interface {
	Complete(input string) []Completion
	GhostText(input string) string
	// Explain answers the long explanation declared for the command the input
	// names, and false when the input names no command or the command declares
	// none. A caller MUST NOT invent text for a false answer.
	Explain(input string) (string, bool)
}

// Model is the Bubble Tea model for the editor.
type Model struct {
	editor        *Editor
	editorBackend EditorBackend
	completer     *Completer
	validator     *ConfigValidator
	textInput     textinput.Model
	viewport      viewport.Model
	viewportCache *viewportRenderCache
	contextPath   []string // Current edit context (e.g., ["neighbor", "192.168.1.1"])
	isTemplate    bool     // true when editing with wildcard (*)

	// topOrigin and underTop hold the operator's position while a
	// `top <command>` runs. cmdTop sets them on the per-command copy of the
	// Model (executeCommand) before it empties that copy's contextPath, and
	// the copy dies with the command, so the real Model never holds them.
	// Two fields rather than a pointer: a nil topOrigin is a valid origin,
	// the root. Read through operatorPosition.
	topOrigin []string
	underTop  bool

	// dispatch orders this session's config commands. A pointer, so the Model
	// copies Update makes share one queue -- as they share editor and
	// completer. See dispatchQueue in model_commands.go.
	dispatch *dispatchQueue

	// Completion state
	completions       []Completion
	selected          int    // Selected index in dropdown (-1 for ghost mode)
	ghostText         string // Inline ghost suggestion
	showDropdown      bool   // Whether to show dropdown
	completionHint    string // Transient description shown on second message line (clears on typing/Enter)
	completionHintDim bool   // When true, render hint in dim style (partial input); false = bright (confirmed)
	completionPending bool   // True when live completions await explicit Tab / '?'
	completionTail    int    // Raw trailing bytes of prompt input replaced by inserting a candidate
	completionError   bool   // True when the last completion query left a one-row error in statusMessage
	// explanation holds the long explanation now revealed, as the command
	// declares it. Empty means none is on screen, and it is what revealLevel
	// reads to tell revealExplanation from the levels below (model_help_level.go).
	explanation string
	// explanationSubject names the command explanation was revealed for. The
	// region that draws the text takes it as the title. It is captured beside
	// the text, and never derived from the prompt at render time. The title
	// then names the command whose words are on the screen.
	explanationSubject string
	// explanationOffset is a wrapped-row position, clamped against the current
	// terminal geometry when read. Each reveal/dismiss transition resets it.
	explanationOffset int
	searchCache       string // Cached SetView() output for / search (invalidated on tree change)

	// Validation state
	validationErrors   []ConfigValidationError
	validationWarnings []ConfigValidationError
	validationID       int  // Incremented on each text change for debounce
	validationDeferred bool // A validation tick arrived while a command held the editor

	// Display state
	viewportContent     string // Content shown in viewport
	viewportRecoverable bool   // Recheck the edit policy before restoring this view across a mode switch.
	showViewport        bool   // Whether viewport is active (for scrolling)
	showingConfig       bool   // Whether viewport shows config (false after command output)
	showHelp            bool   // Whether help overlay is shown
	showHints           bool   // Whether inline diagnostic hints are shown (← missing: ...)
	statusMessage       string // Temporary status message (clears on next command)

	// cliFormat is this session's `set cli format` override. Empty means "use the
	// configured default" (ze.cli.format, from the environment cli format default
	// YANG leaf). Session-scoped on purpose: the Model is per-session
	// (cmd/ze/hub/session_factory.go), and one operator's display choice must not
	// change what other concurrent SSH/web sessions see. Storing it via env.Set
	// would, because env.Set writes a process-global cache and os.Setenv.
	cliFormat string

	err      error
	width    int
	height   int
	quitting bool

	// Quit confirmation state
	confirmQuit       bool // True if waiting for y/n/Esc to confirm quit
	confirmExitConfig bool // True when confirmQuit was triggered by "exit" in config mode (switch to operational, not quit)
	// question is the lifecycle question (quit, leave config, stop, restart)
	// waiting for its answer, set by askQuestion and cleared by endQuestion.
	// It is held apart from statusMessage and err so that nothing landing
	// while it waits can hide it (feedbackLine).
	question string

	// Commit confirmed state (VyOS-style commit with auto-revert)
	confirmTimerActive bool        // True if waiting for confirm/abort
	windowWatch        WindowWatch // The daemon window this session last saw open (model_commit_window.go)
	confirmSecondsLeft int         // Countdown seconds remaining
	confirmBackupPath  string      // Path to backup for rollback on timeout/abort
	// windowOutcome says how a commit window ended, or that its end failed
	// (showWindowOutcome). It is held apart from statusMessage and err, because
	// nobody typed the command that it answers: it is drawn over both until the
	// operator enters the next line.
	windowOutcome string
	// windowCountdown is the countdown or the outcome last written to statusMessage, so
	// that it can be taken off once another commit replaced its window.
	windowCountdown string

	// Paste mode state (for load terminal ...)
	pasteMode         bool             // True if accumulating paste input
	pasteBuffer       *strings.Builder // Accumulates pasted lines
	pasteModeLocation string           // "absolute" or "relative"
	pasteModeAction   string           // "replace" or "merge"
	// pasteModePosition is the position `load terminal` ran at, nil for the
	// root. finishPasteMode applies the paste there, so the paste of a
	// `top load terminal relative ...` lands at the root.
	pasteModePosition []string

	// Command history (browsing, entries, and persistence)
	history *History

	// Accumulating output buffer (command-only mode)
	outputBuf   *outputBuffer // Bounded display scrollback shared by command and log views
	lastCommand string        // Most recently dispatched command (for echo in output buffer)

	// Mode state
	mode                  EditorMode               // Current editor mode (config or operational)
	modeStates            map[EditorMode]modeState // Saved screen state per mode
	commandCompleter      CommandModeCompleter     // Completer for command mode (nil if no daemon)
	configCompleter       ConfigCompletionProvider // Optional config completer when m.completer is nil
	registeredOperational func(string) bool        // Live dispatch recognition, before config-mode convenience.
	commandExecutor       CommandExecutor          // Executes operational commands via RPC (nil if no daemon)
	configAuthorizer      ConfigAuthorizer         // Judges editor entry and each mutation (nil: no check, see SetConfigAuthorizer)
	configName            string                   // Named stored configuration the session edits, appended to each permission ("" for the daemon's own)
	transcript            *TranscriptWriter        // Session transcript the executor records into; nil when disabled
	filesystemAuthority   FilesystemAuthority      // Whose OS identity would perform filesystem effects.

	// Monitor streaming state (generic monitor view; not a registered live view)
	monitorFactory MonitorFactory // Creates monitor sessions (nil if unavailable)
	// Interactive session hand-off (optional; nil disables Bubble Tea release/restore).
	interactiveMatch func(string) bool
	interactiveRun   InteractiveRunnerFunc
	// lineResolver is the daemon dispatcher's resolver (SetLineResolver): the
	// formatter judges a line under the command the dispatcher runs. Nil in a
	// process with no dispatcher.
	lineResolver command.CommandResolver
	// refusalReporter reports lines refused before reaching the daemon executor
	// or monitor factory (SetRefusalReporter). Nil in non-daemon processes.
	refusalReporter plugin.RefusedLineReporter
	monitorSession  *MonitorSession // Active monitor session (nil when not monitoring)

	// Live view registry state. The dashboard/ping/traceroute rich live views
	// register a viewSpec (view_registry.go) instead of each adding a field and
	// switch arm here. activeView is the single active full-screen view (nil
	// when none); viewFactories keys each view's injected concrete factory.
	activeView    activeView     // Active live view (nil when none)
	viewFactories map[string]any // Per-view factory, keyed by viewSpec.key
	// liveViewAdmission admits a typed line before its live view opens (nil:
	// the attached console, which authenticates nobody; SetLiveViewAdmission).
	liveViewAdmission LiveViewAdmission

	// Login warnings (set by SSH session, displayed on first render)
	loginWarnings []LoginWarning

	// Audit context (set by SSH session for config commit/discard attribution)
	auditRecorder   audit.Recorder
	auditSurface    string
	auditUsername   string
	auditRemoteAddr string

	// Trusted commit transport identity for management lockout protection (AC-19).
	commitOrigin    sourceaccess.CommitOrigin
	commitOriginSet bool
	remoteConfirm   *remoteConfirmTracker

	// Lifecycle confirmation state
	confirmStop    bool // True if waiting for y/n to confirm stop
	confirmRestart bool // True if waiting for y/n to confirm restart
	confirmRemote  bool // True if waiting for y/n/Esc to answer a daemon confirm prompt
	// confirmMonitored is true while the question of quitSession waits.
	confirmMonitored bool
}

// PipeFilter represents a filter in a pipe chain.
type PipeFilter struct {
	Type string // "grep", "head", "tail", "format", "compare"
	Arg  string // Pattern or count
}

// Debounce delay for validation after keystroke.
const validationDebounce = 100 * time.Millisecond

// Command names (used in multiple switch statements). A name that is also a
// canonical CLI verb takes its spelling from the verb registry
// (internal/component/command), so the word is declared once; the rest are
// editor-mode words the registry holds no entry for.
const (
	cmdSet        = command.VerbSet
	cmdShow       = command.VerbShow
	cmdOption     = "option"
	cmdDelete     = command.VerbDelete
	cmdCompare    = "compare"
	cmdEdit       = "edit"
	cmdCommit     = command.VerbCommit
	cmdDiscard    = "discard"
	cmdHistory    = "history"
	cmdRollback   = "rollback"
	cmdLoad       = "load"
	cmdSave       = "save"
	cmdErrors     = "errors"
	cmdTop        = "top"
	cmdUp         = "up"
	cmdExit       = "exit"
	cmdQuit       = "quit"
	cmdHelp       = "help"
	cmdRun        = "run"
	cmdConfigure  = "configure"
	cmdMatch      = "match"
	cmdSessions   = "sessions"
	cmdResume     = "resume"
	cmdSession    = "session"
	cmdAll        = "all"
	cmdBlame      = "blame"
	cmdImplied    = "implied"
	cmdStop       = "stop"
	cmdRestart    = "restart"
	cmdChanges    = "changes"
	cmdHead       = "head"
	cmdTail       = "tail"
	cmdNone       = "none"
	cmdFormat     = "format"
	cmdEnable     = "enable"
	cmdDisable    = "disable"
	cmdActivate   = "activate"
	cmdDeactivate = "deactivate"
	cmdActive     = "active"
	cmdInactive   = "inactive"
	cmdRename     = "rename"
	cmdCopy       = "copy"
	cmdInsert     = "insert"
)

// Show column names used as DB keys under /meta/show/<column>.
const (
	colAuthor  = "author"
	colDate    = "date"
	colSource  = "source"
	colChanges = "changes"
)

// Show format and source names for pipes and version display.
const (
	fmtTree   = "tree"
	fmtConfig = "config"
	FmtTree   = fmtTree
	FmtConfig = fmtConfig

	srcSaved     = "saved"
	srcConfirmed = "confirmed"
	SrcSaved     = srcSaved
	SrcConfirmed = srcConfirmed
	CmpRollback  = cmdRollback

	loadLocationAbsolute = "absolute"
	loadLocationRelative = "relative"
	loadActionReplace    = "replace"
	loadActionMerge      = "merge"
)

// Key string constants for v2 bubbletea key matching.
const (
	keyCtrlC = "ctrl+c"
	keyCtrlD = "ctrl+d"
	keyEnter = "enter"
	keyEsc   = "esc"
)

const footerQuitHint = "q/Esc Quit"

// Status messages for unavailable daemon operations.
const (
	msgStopNotAvailable    = "stop not available (not connected to daemon)"
	msgRestartNotAvailable = "restart not available (not connected to daemon)"
)

// commandResult carries state changes from a command back to Update.
// This allows commands to run in a tea.Cmd closure without losing state changes.
type commandResult struct {
	output            string        // Text to display in viewport (non-config content)
	besideError       string        // What a failed operational command said besides its error, shown above it
	recoverable       bool          // Text or filtered config output carries the authorized credentials.
	clearViewport     bool          // Clear editor viewport when output is intentionally empty
	configView        *viewportData // Config content to display with line mapping
	refreshConfig     bool          // Recompute config view from editor state (use when original baseline changed)
	statusMessage     string        // Temporary status message (shown above viewport, clears on next command)
	newContext        []string      // New context path (nil = no change)
	clearContext      bool          // True to clear context to root
	isTemplate        bool          // Template mode flag (used with newContext)
	showHelp          bool          // Show help overlay
	revalidate        bool          // Trigger re-validation after command
	transportComplete func()        // Runs after the result is applied to the viewport.

	// Commit confirmed state (must be propagated through result, not set directly on model)
	setConfirmTimer       bool   // True to set confirmTimerActive
	confirmTimerValue     bool   // Value to set confirmTimerActive to
	confirmBackupPath     string // Backup path for rollback (empty to clear)
	startConfirmCountdown int    // Seconds for countdown timer (0 = no countdown)
	// windowWatch, when set, replaces Model.windowWatch: the command ran on a
	// copy of the Model, so the daemon window it saw opened or closed is
	// propagated through the result like the confirm timer.
	windowWatch *WindowWatch
	// windowEnded says that the command itself ended the open window, so its answer
	// replaces what the model learned elsewhere of that end.
	windowEnded bool
	quit        bool // End the session once the command has worked (acceptThenQuit)

	// Paste mode state (for load terminal ...)
	enterPasteMode    bool   // True to enter paste mode
	pasteModeLocation string // "absolute" or "relative"
	pasteModeAction   string // "replace" or "merge"
	pasteModePosition []string

	// Remote command transition state (from CommandOutput / RemoteEditorHooks).
	interactiveCommand string
	changedMode        string
	confirmPrompt      string
	exitedConfig       bool
}

// Message types for the editor.
type (
	// commandResultMsg carries command results back to Update for application.
	commandResultMsg struct {
		result commandResult
		err    error
		// turnDone ends the command's dispatch turn; handleCommandResult
		// MUST call it once the result is applied. Nil for a command that
		// holds no turn (an operational command).
		turnDone func()
	}
	// exitTurnMsg delivers an exit the operator asked for while commands
	// were in flight, once its dispatch turn came: every command entered
	// before it has answered (requestExit). Update decides the exit while it
	// still holds the turn, then calls turnDone, exactly once.
	exitTurnMsg struct {
		request  exitRequest
		turnDone func()
	}
	contextChangedMsg struct{}
	successMsg        struct{}
	errorMsg          struct{ err error }
	outputMsg         struct{ text string }

	// validationTickMsg triggers debounced validation.
	// The id field is used to ignore stale ticks.
	validationTickMsg struct{ id int }

	// confirmCountdownMsg fires every second during a "commit confirmed" window.
	confirmCountdownMsg struct{}

	// draftPollMsg fires every 2 seconds to check if another session modified the draft.
	draftPollMsg struct{}
)

// NewModel creates a new editor model with the stated filesystem authority.
// The caller MUST call Close before releasing the editor or borrowed store.
// Construction starts no history worker; persistence starts on the first Save.
func NewModel(ed *Editor, filesystemAuthority FilesystemAuthority) (Model, error) {
	ti := textinput.New()
	ti.Prompt = ""
	ti.Placeholder = "type command or Tab for suggestions"
	ti.Focus()
	ti.CharLimit = 512
	ti.SetWidth(120)
	ti.ShowSuggestions = true
	ti.SetVirtualCursor(false)

	// The viewport carries no border: the mode rule below it (modeRule) is the
	// only frame, so text selected in the terminal copies without box glyphs.
	// Content reaches it already wrapped at its width (setViewportContent).
	vp := viewport.New(viewport.WithWidth(120), viewport.WithHeight(20))

	comp, err := NewCompleter()
	if err != nil {
		return Model{}, fmt.Errorf("failed to create completer: %w", err)
	}

	val, err := NewConfigValidator()
	if err != nil {
		return Model{}, fmt.Errorf("failed to create validator: %w", err)
	}
	val.SetValidationContext(ed.ValidationContext())

	// Run initial validation against hierarchical content (matching viewport display)
	// so line numbers align with what the user sees.
	result := val.Validate(ed.ContentAtPath(nil))
	result.Warnings = append(result.Warnings, ed.unknownLineIssues()...)

	welcome := welcomeStatus("")
	if ed.session != nil {
		welcome = welcomeStatus(ed.session.User)
	}
	history, err := NewHistoryWithMask(nil, "", ed.DisplayCommandAtPath)
	if err != nil {
		return Model{}, err
	}

	m := Model{
		editor:              ed,
		dispatch:            newDispatchQueue(),
		completer:           comp,
		validator:           val,
		filesystemAuthority: filesystemAuthority,
		textInput:           ti,
		viewport:            vp,
		viewportCache:       &viewportRenderCache{},
		contextPath:         nil,
		selected:            -1,
		history:             history,
		validationErrors:    result.Errors,
		validationWarnings:  result.Warnings,
		showHints:           true,
		mode:                ModeConfig,
		modeStates:          make(map[EditorMode]modeState),
		statusMessage:       welcome,
		pasteBuffer:         &strings.Builder{},
		outputBuf:           &outputBuffer{},
		viewFactories:       make(map[string]any),
	}
	m.showUnknownLines()
	return m, nil
}

// NewCommandModel creates a command-only model with no editor and the stated
// filesystem authority.
// Used by ze cli and plugin CLI where no config file is loaded.
// The model starts in ModeOperational with config commands unavailable.
// The caller MUST call Close when the session ends, before releasing any borrowed
// store. A command-only model starts no history worker until a persistent Save.
func NewCommandModel(filesystemAuthority FilesystemAuthority) Model {
	ti := textinput.New()
	ti.Prompt = ""
	ti.Placeholder = "type command or press Tab for suggestions"
	ti.Focus()
	ti.CharLimit = 512
	ti.SetWidth(120)
	ti.ShowSuggestions = true
	ti.SetVirtualCursor(false)

	// The viewport carries no border: the mode rule below it (modeRule) is the
	// only frame, so text selected in the terminal copies without box glyphs.
	// Content reaches it already wrapped at its width (setViewportContent).
	vp := viewport.New(viewport.WithWidth(120), viewport.WithHeight(20))

	history := NewHistory(nil, "")
	history.mode = ModeOperational
	return Model{
		textInput:           ti,
		viewport:            vp,
		viewportCache:       &viewportRenderCache{},
		dispatch:            newDispatchQueue(),
		filesystemAuthority: filesystemAuthority,
		selected:            -1,
		history:             history,
		mode:                ModeOperational,
		modeStates:          make(map[EditorMode]modeState),
		statusMessage:       welcomeStatus(""),
		pasteBuffer:         &strings.Builder{},
		outputBuf:           &outputBuffer{},
		viewFactories:       make(map[string]any),
	}
}

// welcomeStatus is the first status line of a session. It names the user a
// session editor belongs to, and no one when user is empty.
func welcomeStatus(user string) string {
	if user == "" {
		return "welcome to ze!"
	}
	var tb textbuf.Buffer
	return tb.Str("welcome to ze, ").Str(user).Byte('!').String()
}

// hasEditor returns true if the model has a config editor or remote editor backend attached.
func (m Model) hasEditor() bool {
	return m.editor != nil || m.editorBackend != nil
}

// writeCommandEcho appends "ze> <command>\n" to the scroll-back buffer,
// separated from prior output by a blank line.
// Called once per command dispatch so individual handlers do not repeat it.
func (m *Model) writeCommandEcho() {
	if m.hasEditor() {
		return
	}
	if m.outputBuf.Len() > 0 {
		buf := m.outputBuf.String()
		switch {
		case strings.HasSuffix(buf, "\n\n"):
			// already blank line
		case strings.HasSuffix(buf, "\n"):
			m.outputBuf.WriteString("\n")
		default:
			m.outputBuf.WriteString("\n\n")
		}
	}
	var tb textbuf.Buffer
	m.outputBuf.WriteString(tb.Str("ze> ").Str(m.lastCommand).Byte('\n').Slice())
}

// draftPollInterval is how often the model checks for draft changes by other sessions.
const draftPollInterval = 2 * time.Second

// Init implements tea.Model.
func (m Model) Init() tea.Cmd {
	if m.editor != nil && m.editor.HasSession() {
		return m.tick(draftPollInterval, draftPollMsg{})
	}
	if m.editor != nil {
		return nil
	}
	var countdown tea.Cmd
	if m.confirmTimerActive {
		countdown = m.tick(time.Second, confirmCountdownMsg{})
	}
	return tea.Batch(countdown, m.startRemoteNews())
}

// Update implements tea.Model. A live view that this message took off the
// screen (the operator stopped it, its last probe ended it, another view
// replaced it) closes the accounting interval its admitted line opened
// (viewAccounting), so no stop path of any view carries its own close.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	shown := m.activeView
	next, cmd := m.update(msg)
	updated, isModel := next.(Model)
	// A view's update may answer a model of its own (the browser driver
	// refuses such a view and releases it). This Model is no longer the
	// one running, so the interval closes with the session (Model.Close).
	if !isModel {
		return next, cmd
	}
	if shown != nil && updated.activeView != shown {
		shown.closeAccounting()
	}
	return updated, cmd
}

// update is Update before the live-view accounting settles.
func (m Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	if tick, ok := msg.(modelTickMsg); ok {
		if tick.owner != m.dispatch || tick.owner.ctx.Err() != nil {
			return m, nil
		}
		msg = tick.msg
	}

	switch msg := msg.(type) {
	case TimerMsg:
		if msg.owner != m.dispatch || msg.owner.ctx.Err() != nil {
			return m, nil
		}
		return m, msg.Wait

	case tea.KeyPressMsg:
		return m.handleKeyMsg(msg)

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		// PTY shutdown and early resize messages can report zero columns.
		m.fitPromptInput()
		m.viewport.SetHeight(m.viewportHeight())
		if width := max(msg.Width, 1); width != m.viewport.Width() {
			m.viewport.SetWidth(width)
			m.rewrapViewport()
		}
		m.viewport.SetYOffset(m.viewport.YOffset())
		// Show config on first size event (startup)
		if !m.showViewport && m.viewportContent == "" {
			if m.hasEditor() {
				if !m.dispatch.busy() {
					if m.editor != nil && m.editor.HasPendingEdit() {
						if err := m.editor.LoadPendingEdit(); err == nil {
							m.statusMessage = "Restored snapshot from previous session. Use 'commit now' to apply or 'discard' to revert."
							m.runValidation()
						}
					}
					if m.editor != nil || m.mode == ModeConfig {
						m.showConfigContent()
					} else {
						m.showViewport = true
					}
				}
			} else {
				m.showViewport = true
			}
		}
		return m, nil

	case commandResultMsg:
		return m.handleCommandResult(msg)

	case exitTurnMsg:
		// The turn is held while the exit is decided: every command before
		// it has answered and every command after it waits, so reading the
		// editor's pending changes here races no command goroutine.
		defer msg.turnDone()
		return m.decideExit(msg.request)

	case successMsg:
		m.err = nil
		return m, nil

	case errorMsg:
		m.setError(msg.err)
		return m, nil

	case outputMsg:
		m.setViewportText(msg.text)
		return m, nil

	case contextChangedMsg:
		m.updateCompletions()
		return m, nil

	case validationTickMsg:
		// Only validate if this tick matches current ID (not stale)
		if msg.id != m.validationID {
			return m, nil
		}
		// A command in flight owns the editor on its own goroutine (a commit
		// rewrites the tree in SaveDraft), so reading it here races that
		// write. handleCommandResult validates once the result is applied.
		if m.dispatch.busy() {
			m.validationDeferred = true
			return m, nil
		}
		m.runValidation()
		return m, nil

	case confirmCountdownMsg:
		return m.handleConfirmCountdown()

	case draftPollMsg:
		if m.editor == nil {
			return m.handleRemoteNews()
		}
		return m.handleDraftPoll()

	case remoteNewsMsg:
		return m.handleRemoteNewsResult(msg)

	case monitorPollMsg:
		return m.handleMonitorPoll()

	case interactiveSessionDoneMsg:
		return m.handleInteractiveSessionDone(msg)

	case viewMsg:
		// Route every live-view tick/data message to the single active view.
		// One arm replaces the former per-feature dashboard/ping/traceroute cases.
		// A stale tick after the view stopped (activeView nil) is a no-op.
		if m.activeView != nil {
			return m.activeView.update(&m, msg)
		}
		return m, nil
	}

	m.textInput, cmd = m.textInput.Update(msg)
	return m, cmd
}

// CommandOutput carries rendered text and its transport completion action into
// the Bubble Tea update loop. Warning is what the command warned about an
// answer it still gave (plugin.Response.WarningText); the session shows it
// above the answer, where `ze <command>` prints it first on stderr, and above
// the error of a command that failed (besideError).
type CommandOutput struct {
	Text               string
	Warning            string
	InteractiveCommand string
	ChangedMode        string
	TransportComplete  func()
}

// CommandExecutor executes one operational command.
//
// The model hands it the line as typed, pipe chain included, and renders the
// residual chain over the answer itself (executeOperationalCommand). An
// executor MUST answer the line as a caller that renders: in the daemon it
// dispatches with plugin.CallerIdentity.RendersResidualChain set; across a
// process boundary it sends what lets the daemon run only the command's
// declared operations (command.DispatchLine.DeclaredLine).
type CommandExecutor func(string) (CommandOutput, error)

// handleCommandResult applies the result of an executed command to the model.
func (m Model) handleCommandResult(msg commandResultMsg) (tea.Model, tea.Cmd) {
	if msg.turnDone != nil {
		defer msg.turnDone()
	}
	var complete tea.Cmd
	if msg.result.transportComplete != nil {
		complete = func() tea.Msg {
			msg.result.transportComplete()
			return nil
		}
	}
	if msg.err != nil {
		m.setErrorBeneath(msg.result.besideError, msg.err)
		m.statusMessage = "" // Clear status on error
		return m, complete
	}
	r := msg.result
	if r.quit {
		return m.quitNow()
	}

	// Apply context changes
	if r.clearContext {
		m.contextPath = nil
		m.isTemplate = false
	} else if r.newContext != nil {
		m.contextPath = r.newContext
		m.isTemplate = r.isTemplate
	}

	// Run validation before viewport update so highlightValidationIssues uses fresh errors.
	// A validation tick that arrived while the command held the editor was
	// deferred to here (validationDeferred). An operational command result
	// (turnDone == nil) arriving while a config command is still in flight MUST
	// NOT read the editor.
	editorOwns := msg.turnDone != nil || !m.dispatch.busy()
	if (r.revalidate || m.validationDeferred) && editorOwns {
		m.validationDeferred = false
		m.runValidation()
	}

	// Sync remote validation hints before viewport update so highlightValidationIssues
	// uses the latest daemon hints.
	if m.editor == nil && m.editorBackend != nil {
		m.syncRemoteValidation()
	}

	// Apply viewport changes
	switch {
	case r.refreshConfig && m.hasEditor() && editorOwns:
		m.setViewportData(*m.configViewAtPath(m.contextPath))
	case r.configView != nil:
		m.setViewportData(*r.configView)
	case r.output != "":
		if m.hasEditor() {
			m.setViewportText(r.output)
			m.viewportRecoverable = r.recoverable
		} else {
			// Command-only mode: accumulate output in scroll-back buffer.
			m.outputBuf.WriteString(r.output)
			m.setViewportText(m.outputBuf.String())
			m.viewport.GotoBottom()
		}
	case r.clearViewport && m.hasEditor():
		m.setViewportText("")
	}

	// Status message (temporary notification). A lifecycle question that
	// waits for its answer stays drawn over it (feedbackLine), as it does
	// over the error above; the key that cancels the question uncovers both.
	m.statusMessage = r.statusMessage

	// Other state
	if r.showHelp {
		m.showHelp = true
	}

	// Apply confirm timer state (must be propagated through result)
	if r.windowWatch != nil {
		m.windowWatch = *r.windowWatch
	}
	if r.windowEnded {
		m.windowOutcome = ""
	}
	// A nested `commit confirmed <s> force` restarts a running countdown. Its
	// tick chain re-arms itself while the window is open, so a second
	// tea.Tick here would count the window down twice a second.
	countdownRunning := m.confirmTimerActive
	if r.setConfirmTimer {
		m.confirmTimerActive = r.confirmTimerValue
		m.confirmBackupPath = r.confirmBackupPath
		if !r.confirmTimerValue {
			m.confirmSecondsLeft = 0
		}
	}

	var confirmTickCmd tea.Cmd
	// Start countdown timer if requested; a running one only takes the new
	// seconds.
	if r.startConfirmCountdown > 0 {
		m.confirmSecondsLeft = r.startConfirmCountdown
		if !countdownRunning {
			confirmTickCmd = m.tick(time.Second, confirmCountdownMsg{})
		}
	}

	// Apply paste mode state
	if r.enterPasteMode {
		m.pasteMode = true
		m.pasteBuffer.Reset()
		m.pasteModeLocation = r.pasteModeLocation
		m.pasteModeAction = r.pasteModeAction
		m.pasteModePosition = r.pasteModePosition
	}

	if r.changedMode == cmdConfigure || r.changedMode == modeNameConfig {
		if m.mode != ModeConfig {
			m.SetMode(ModeConfig)
		}
		m.syncRemoteModeEntry()
		m.updateCompletions()
		if confirmTickCmd == nil && m.confirmTimerActive && !countdownRunning {
			confirmTickCmd = m.tick(time.Second, confirmCountdownMsg{})
		}
		confirmTickCmd = tea.Batch(confirmTickCmd, m.startRemoteNews())
	}

	if r.exitedConfig {
		m.contextPath = nil
		m.isTemplate = false
		m.validationErrors = nil
		m.validationWarnings = nil
		if m.mode == ModeConfig {
			m.SetMode(ModeOperational)
		}
		m.updateCompletions()
	}

	if r.confirmPrompt != "" {
		m.askQuestion(questionRemote, r.confirmPrompt)
	}

	if r.interactiveCommand != "" {
		if m.interactiveRun == nil {
			m.setError(errors.New("interactive command runner is not configured"))
			return m, complete
		}
		m.err = nil
		execCmd := m.startInteractiveSession(r.interactiveCommand)
		var batch []tea.Cmd
		if complete != nil {
			batch = append(batch, complete)
		}
		batch = append(batch, execCmd)
		if confirmTickCmd != nil {
			batch = append(batch, confirmTickCmd)
		}
		return m, tea.Batch(batch...)
	}

	m.err = nil
	if confirmTickCmd != nil {
		if complete != nil {
			return m, tea.Batch(complete, confirmTickCmd)
		}
		return m, confirmTickCmd
	}
	return m, complete
}

// operatorPosition answers the position the operator typed the line at: the
// saved origin while a `top <command>` runs on this copy, the model's own
// position otherwise. A fix line names its command relative to this position,
// never to the root the copy resolves paths at.
func (m *Model) operatorPosition() []string {
	if m.underTop {
		return m.topOrigin
	}
	return m.contextPath
}

// applyCompletion applies a completion to the input.
func (m *Model) applyCompletion(comp Completion) {
	// Search results: replace input with the set command minus its last word (the value).
	if comp.Type == "search" {
		words := strings.Fields(comp.Text)
		if len(words) > 1 {
			var tb textbuf.Buffer
			m.textInput.SetValue(tb.Join(words[:len(words)-1], " ").Byte(' ').String())
		}
		m.textInput.CursorEnd()
		return
	}

	m.textInput.SetValue(completedTailInput(m.textInput.Value(), m.completionTail, comp))
	m.textInput.CursorEnd()
}

func completedTailInput(input string, tailBytes int, comp Completion) string {
	if tailBytes == 0 {
		if comp.InsertText == "" {
			return completedInput(input, comp.Text)
		}
	}
	insert := comp.InsertText
	if insert == "" {
		insert = comp.Text
	}
	cut := min(tailBytes, len(input))
	var tb textbuf.Buffer
	return tb.Str(input[:len(input)-cut]).Str(insert).Byte(' ').String()
}

// completedInput answers the text a candidate produces when it is applied to
// the input now typed. A trailing word with no space after it is what the
// operator is still typing, so the candidate REPLACES it. Otherwise the
// candidate is appended.
//
// applyCompletion writes this text into the prompt, and the ? reveal
// (model_keys.go) asks the completer to explain it. One function answers for
// both, so an explanation always describes the command the candidate would
// produce.
func completedInput(input, text string) string {
	words := tokenizeCommand(input)

	var tb textbuf.Buffer
	if len(words) > 0 && !strings.HasSuffix(input, " ") {
		words[len(words)-1] = text
		return tb.Str(joinTokensWithQuotes(words)).Byte(' ').String()
	}
	if strings.ContainsAny(text, " \t\"") {
		return tb.Str(input).Byte('"').Str(text).Str("\" ").String()
	}
	return tb.Str(input).Str(text).Byte(' ').String()
}

// commandCompleterInput answers the text the command completer reads for the
// input now in the prompt. It answers false when the command completer is not
// the completion source for that input.
//
// updateCompletions and the Tab reveal (model_keys.go) both read it, so the
// rule that strips the "run " prefix in config mode is declared once. An
// explanation read for another string is an explanation of another command.
func (m Model) commandCompleterInput() (string, bool) {
	if m.commandCompleter == nil {
		return "", false
	}

	input := m.textInput.Value()
	if strings.HasPrefix(input, "/") {
		// Search mode filters config set-commands, not commands.
		return "", false
	}

	if m.mode == ModeConfig {
		// Config mode reaches operational commands behind "run " alone, and
		// `top run ...` runs the same command (handleEnter strips the `top`).
		// The trailing spaces are preserved: they tell Complete that the last
		// word is finished.
		line, _ := LineBehindTop(input)
		if !strings.HasPrefix(line, cmdRun+" ") {
			return "", false
		}
		return line[len(cmdRun)+1:], true
	}

	if m.completesFromConfig(input) && m.hasConfigCompleter() {
		// A config command with arguments is completed from YANG.
		return "", false
	}
	return input, true
}

func (m Model) hasConfigCompleter() bool {
	return m.completer != nil || m.configCompleter != nil
}

func (m *Model) completeConfig(input string, contextPath []string) ([]Completion, string) {
	if m.completer != nil {
		tree := m.completionTree()
		return m.completer.Complete(tree, input, contextPath), m.completer.GhostText(tree, input, contextPath)
	}
	if m.configCompleter != nil {
		comps := m.configCompleter.CompleteConfig(input, contextPath)
		return comps, ConfigGhostTextFrom(input, comps)
	}
	return nil, ""
}

// completeOperational uses checked completion when the producer performs I/O.
// Static completers need no error channel. The failure is displayed rather than
// offered as an insertable candidate, and ghost text reuses the queried answer.
func (m *Model) completeOperational(input string, onRequest bool) {
	m.completionError = false
	if checked, ok := m.commandCompleter.(CheckedCommandCompleter); ok {
		var res CompletionResult
		var err error
		if onRequest {
			res, err = checked.CompleteCheckedResult(input)
		} else {
			res, err = checked.CompleteTypingResult(input)
		}
		if err != nil {
			m.completions = nil
			m.ghostText = ""
			m.completionError = true
			m.statusMessage = oneRow(err.Error())
			return
		}
		m.completions = res.Candidates
		m.completionPending = res.Pending
		m.completionTail = res.TailBytes
		if res.Pending {
			m.ghostText = ""
			return
		}
		m.ghostText = CommandGhostTextResult(input, res)
		return
	}
	if checked, ok := m.commandCompleter.(interface {
		CompleteChecked(string) ([]Completion, error)
	}); ok {
		completions, err := checked.CompleteChecked(input)
		if err != nil {
			m.completions = nil
			m.ghostText = ""
			m.completionError = true
			m.statusMessage = oneRow(err.Error())
			return
		}
		m.completions = completions
	} else {
		m.completions = m.commandCompleter.Complete(input)
	}
	m.ghostText = CommandGhostText(input, m.completions)
}

func (m *Model) updateCompletions() {
	m.updateCompletionsWith(false)
}

func (m *Model) updateCompletionsOnRequest() {
	m.updateCompletionsWith(true)
}

// updateCompletionsWith updates completions based on current input.
// onRequest is false while typing and true for explicit Tab / '?' requests.
// Cross-mode completions:
//   - Edit mode with "run " prefix → operational command completions
//   - Command mode with config command prefix → YANG completions
//   - Command mode top-level → merge operational + config command completions
func (m *Model) updateCompletionsWith(onRequest bool) {
	// Both describe one answer of completeOperational. Every other source
	// replaces the word under the cursor, so neither may outlive that answer.
	m.completionPending = false
	m.completionTail = 0

	input := m.textInput.Value()
	commandArgs, hasCommandArgs := m.commandCompleterInput()
	behindTop, underTop := LineBehindTop(input)

	switch {
	case strings.HasPrefix(input, "/"):
		// Search mode: /prefix tokens filter config set-commands.
		m.completions = m.searchConfig(input[1:])
		m.ghostText = ""

	case m.mode == ModeConfig && strings.HasPrefix(behindTop, cmdRun+" "):
		// Config mode with "run " prefix: delegate to command completer for operational completions.
		if hasCommandArgs {
			m.completeOperational(commandArgs, onRequest)
		}

	case m.mode == ModeOperational && m.completesFromConfig(input) && m.hasConfigCompleter():
		// Operational mode with a full config command followed by args: YANG completions.
		m.completions, m.ghostText = m.completeConfig(input, m.contextPath)

	case m.mode == ModeOperational:
		// Operational mode top-level: merge operational + config command completions.
		if hasCommandArgs {
			m.completeOperational(commandArgs, onRequest)
		}
		if !m.completionPending && !m.completionError {
			m.completions = appendCLIFormatCompletions(m.completions, input, m.cliFormatNames())
			if m.hasEditor() && (input == "" || strings.HasPrefix(cmdConfigure, input)) {
				m.completions = append(m.completions, Completion{
					Text: cmdConfigure, ShortHelp: "Enter config mode", Type: completionCommand,
				})
				if m.ghostText == "" && input != "" && strings.HasPrefix(cmdConfigure, input) {
					m.ghostText = cmdConfigure[len(input):]
				}
			}
			if m.hasConfigCompleter() {
				configComps, configGhost := m.completeConfig(input, m.contextPath)
				m.completions = appendNewCompletions(m.completions, configComps)
				if m.ghostText == "" {
					m.ghostText = configGhost
				}
			}
		}

	case m.mode == ModeConfig && underTop:
		// `top <command>` runs the rest of the line at the root, so the rest
		// completes as the root completes it: the editor's verbs, then the
		// root's nodes, never the current context's children.
		if m.hasConfigCompleter() {
			m.completions, m.ghostText = m.completeConfig(behindTop, nil)
		}

	case m.mode == ModeConfig:
		// Config mode: YANG completions.
		if m.hasConfigCompleter() {
			m.completions, m.ghostText = m.completeConfig(input, m.contextPath)
		}
	}

	// Filter session-dependent commands (resume) when no session is active.
	if m.editor != nil && !m.editor.HasSession() {
		m.completions = filterOutSessionCommands(m.completions)
	}

	// Reset dropdown state when input changes
	if !m.showDropdown {
		m.selected = -1
	}

	// Hide dropdown if no completions or single match
	if len(m.completions) <= 1 {
		m.showDropdown = false
		m.dismissReveal()
		m.selected = -1
	}

	// Surface validation completions on line 2 (e.g., invalid list key).
	// "warning" = dim (still typing), "error" = bright (value confirmed with space).
	// Done after dropdown hide so the hint isn't cleared.
	if len(m.completions) == 1 {
		switch m.completions[0].Type {
		case "warning":
			m.completionHint = m.completions[0].ShortHelp
			m.completionHintDim = true
			m.completions = nil
		case "error":
			m.completionHint = m.completions[0].ShortHelp
			m.completionHintDim = false
			m.completions = nil
		}
	}

	m.syncGhostSuggestions()
}

// syncGhostSuggestions feeds the current ghost text into the textinput's
// native suggestion system so the inline hint is rendered by textinput.View()
// with correct cursor and padding handling.
func (m *Model) syncGhostSuggestions() {
	if m.ghostText == "" || m.showDropdown {
		m.textInput.SetSuggestions(nil)
		return
	}
	m.textInput.SetSuggestions([]string{m.textInput.Value() + m.ghostText})
}

// --- Public Accessor Methods for Testing ---

// InputValue returns the current text input value.
func (m Model) InputValue() string {
	return m.textInput.Value()
}

// ContextPath returns the current context path.
func (m Model) ContextPath() []string {
	return m.contextPath
}

// Completions returns the current completion list.
func (m Model) Completions() []Completion {
	return m.completions
}

// GhostText returns the current ghost text suggestion.
func (m Model) GhostText() string {
	return m.ghostText
}

// ValidationErrors returns the current validation errors.
func (m Model) ValidationErrors() []ConfigValidationError {
	return m.validationErrors
}

// ValidationWarnings returns the current validation warnings.
func (m Model) ValidationWarnings() []ConfigValidationError {
	return m.validationWarnings
}

// Dirty returns true if there are unsaved changes.
func (m Model) Dirty() bool {
	if m.editor != nil {
		return m.editor.Dirty()
	}
	if hooks, ok := m.editorBackend.(RemoteEditorHooks); ok {
		return hooks.Dirty()
	}
	return false
}

// hasPendingChanges returns true if the editor has pending changes,
// using session-aware detection when a session is active.
//
// It reads the editor, so it MUST be called only where no dispatched command
// owns the editor on another goroutine: in Update with the dispatch queue
// idle, or in Update while the caller holds the dispatch turn (decideExit
// behind exitTurnMsg). An exit asked for while a command is in flight waits
// for its turn (requestExit) rather than reading an answer here.
func (m Model) hasPendingChanges() bool {
	if m.editor != nil {
		if m.editor.HasSession() {
			return m.editor.hasPendingSessionChanges()
		}
		return m.editor.Dirty()
	}
	if hooks, ok := m.editorBackend.(RemoteEditorHooks); ok {
		return hooks.HasPendingChanges()
	}
	return false
}

// handleDraftPoll checks if the draft file was modified by another session,
// and looks at the daemon's confirmed-commit window. Editor.checkDraftChanged
// re-reads the draft into the editor and pollDaemonWindow rebuilds the tree
// over a reverted window, whatever the viewport shows. Their notice takes the
// status line. The viewport is redrawn only while it shows the config: a
// command's answer on screen (a conflict list, a show, an error with its fix)
// stays until the operator moves on, and the next config view draws the
// refreshed tree. How a window ended is drawn over an error, which keeps the
// second line (showWindowOutcome). Reschedules the next poll.
func (m Model) handleDraftPoll() (tea.Model, tea.Cmd) {
	if m.editor == nil {
		return m, nil
	}
	if !m.editor.HasSession() {
		return m, nil
	}

	next := m.tick(m.draftPollDelay(), draftPollMsg{})
	// A command in flight owns the editor on its own goroutine, so the poll
	// MUST NOT re-read the draft into it now. It may also be this session's
	// own accept or abort: its result, not the poll, says how the window
	// ended. The next poll looks.
	if m.dispatch.busy() {
		return m, next
	}
	commandErr := m.err
	changed, notification := m.editor.checkDraftChanged()
	if changed {
		if notification != "" {
			m.statusMessage = notification
		}
		if m.showingConfig {
			m.showConfigContent()
		}
	}
	if notice, ok := m.pollDaemonWindow(); ok {
		m.statusMessage = notice
		if m.showingConfig {
			m.showConfigContent()
		}
	}
	m.keepErrorUnderOutcome(commandErr)

	return m, next
}

// autoSaveOnQuit saves a .edit snapshot when force-quitting with unsaved changes.
// In session mode, write-through already persists to .draft, so no snapshot needed.
// Skips touching the editor while a dispatched command owns it on another goroutine.
func (m *Model) autoSaveOnQuit() {
	if m.editor == nil {
		return
	}
	if m.dispatch.busy() {
		return
	}
	if m.editor.HasSession() {
		return
	}
	if m.editor.Dirty() {
		_ = m.editor.saveEditState() // Best effort — quitting anyway
	}
}

// StatusMessage returns the status the feedback row draws: the lifecycle
// question while one waits for its answer, how a commit window ended until the
// next line is entered, the current status message otherwise.
func (m Model) StatusMessage() string {
	if m.question != "" {
		return m.question
	}
	if m.windowOutcome != "" {
		return m.windowOutcome
	}
	return m.statusMessage
}

// Error returns the current command error and any observed daemon rollback
// failure. The window watch preserves the cause independently of display text.
func (m Model) Error() error {
	if m.windowWatch.revertFailed != nil {
		return errors.Join(m.err, m.windowWatch.revertFailed)
	}
	return m.err
}

// IsTemplate returns true if in template editing mode.
func (m Model) IsTemplate() bool {
	return m.isTemplate
}

// ShowDropdown returns true if the completion dropdown is visible.
func (m Model) ShowDropdown() bool {
	return m.showDropdown
}

// SelectedIndex returns the currently selected dropdown index.
func (m Model) SelectedIndex() int {
	return m.selected
}

// ConfirmTimerActive returns true if a commit confirm timer is active.
func (m Model) ConfirmTimerActive() bool {
	return m.confirmTimerActive || m.windowWatch.open
}

// ViewportContent returns the content currently displayed in the viewport.
func (m Model) ViewportContent() string {
	return m.viewportContent
}

// completionTree is the candidate tree a config completion reads: the
// editor's working tree, or nil when the model has no editor or a dispatched
// command currently owns the editor on another goroutine. Returning nil while
// busy lets the completer fall back to schema-only completions without racing
// an in-flight commit or mutation.
func (m *Model) completionTree() *config.Tree {
	if m.editor == nil {
		return nil
	}
	if m.dispatch.busy() {
		return nil
	}
	return m.editor.Tree()
}

// refreshActiveBackends propagates the backend names the working tree selects
// to the command completer. It MUST be called after every edit that can change
// a component's backend leaf: the command completer keeps the names it was
// last given. Callers run inside a dispatched command turn, so reading
// m.editor.Tree() directly is serialized with other mutations.
func (m *Model) refreshActiveBackends() {
	if m.completer == nil {
		return
	}
	var tree *config.Tree
	if m.editor != nil {
		tree = m.editor.Tree()
	}
	if cc, ok := m.commandCompleter.(*CommandCompleter); ok {
		cc.SetActiveBackends(m.completer.Backends(tree))
	}
}

// SetCommandCompleter sets the command mode completer.
// When set, command mode provides operational command completions.
// When nil, command mode has no completions (editor-only / standalone mode).
// Accepts any CommandModeCompleter (e.g., *CommandCompleter).
//
// The backend names a config completer derives are propagated only when the
// model HAS a config completer. NewCommandModel builds a model with none, which
// is what `ze cli` runs, and an operational completer needs no YANG-derived
// backend name to answer.
func (m *Model) SetCommandCompleter(cc CommandModeCompleter) {
	m.commandCompleter = cc
	if m.completer == nil {
		return
	}
	if tc, ok := cc.(*CommandCompleter); ok {
		tc.SetActiveBackends(m.completer.Backends(m.completionTree()))
	}
}

// SetCommandExecutor sets the function used to execute operational commands in command mode.
// The executor carries transport completion until the command output is applied.
// When nil, command mode shows an error on Enter.
// A caller that also calls SetStartMode MUST call this one first.
func (m *Model) SetCommandExecutor(fn CommandExecutor) {
	m.commandExecutor = fn
}

// SetConfigAuthorizer installs the check editor entry and each mutation pass
// before its handler runs (authorizeConfigVerb, ConfigPermission). A nil
// authorize means no check: only a surface that authenticates nobody (the
// attached console, and `ze config edit` in its file mode `-f` and backup mode
// `--backup`) leaves it nil. Plain `ze config edit` opens an SSH session and
// is authorized like one. configName
// non-empty means the session edits that named stored configuration, and the
// permission asked is the verb's string, a space, then the name
// (`config commit client-edge.conf`).
func (m *Model) SetConfigAuthorizer(authorize ConfigAuthorizer, configName string) {
	m.configAuthorizer = authorize
	m.configName = configName
}

// SetTranscript records every operational command the executor runs and the
// answer it returns. The daemon owns a remote session's model, so it also owns
// the transcript file: Close releases it when the session ends. Call this
// after SetCommandExecutor, because it wraps the executor set at that point.
func (m *Model) SetTranscript(tw *TranscriptWriter) {
	m.transcript = tw
	m.commandExecutor = WrapExecutorWithTranscript(m.commandExecutor, tw)
}

// Close ends dispatch/timers, drains accepted history publications, then closes
// the transcript. The owner MUST call Close when the session ends, before
// releasing the editor or store. Model copies share the *History, so the initial
// SSH model drains publications admitted by later Update copies. Draining does
// not require command results to be delivered to a stopped program.
func (m Model) Close() error {
	m.dispatch.end()
	m.history.Close()
	return errors.Join(m.history.LastWriteError(), m.transcript.Close())
}

// SetStartMode selects the mode this model opens in, before the program runs.
// NewModel opens in config mode, so a console that must greet the operator at
// the operational prompt calls this with ModeOperational. The welcome carries
// into the opened mode, so the operator reads it where they land.
//
// The caller MUST call SetCommandExecutor before this one. Opening operational
// mode with no executor replaces the welcome with the "no daemon connection"
// warning. That warning is the honest greeting for a console that cannot run a
// command, and the wrong one for a console that can.
func (m *Model) SetStartMode(mode EditorMode) {
	if m.mode == mode {
		return
	}
	saved := m.modeStates[mode]
	saved.statusMessage = m.statusMessage
	m.modeStates[mode] = saved
	m.SetMode(mode)
}

// SetLoginWarnings sets the login warnings to display in the welcome area.
// Called by the SSH session after collecting warnings from the daemon.
func (m *Model) SetLoginWarnings(warnings []LoginWarning) {
	m.loginWarnings = warnings
	m.syncViewportHeight()
}

// SetCommitOrigin binds the trusted transport identity for pre-commit
// management lockout checks (AC-19). Remote sessions pass the committing
// socket's surface and peer address; only positively verified local console
// callers pass sourceaccess.LocalCommitOrigin().
func (m *Model) SetCommitOrigin(origin sourceaccess.CommitOrigin) {
	m.commitOrigin = origin
	m.commitOriginSet = true
}

// effectiveCommitOrigin returns the trusted CommitOrigin for the current commit
// request, setting Confirmed and SupportsConfirm from this model's capabilities.
func (m *Model) effectiveCommitOrigin(confirmed bool) sourceaccess.CommitOrigin {
	return m.effectiveCommitOriginFor(confirmed, false)
}

// effectiveCommitOriginFor returns the trusted CommitOrigin for the current
// commit request with both Confirmed and Force populated. CheckCommitLockout
// ignores Force so direct ACL/VRF lockouts remain hard-gated on Confirmed.
func (m *Model) effectiveCommitOriginFor(confirmed, force bool) sourceaccess.CommitOrigin {
	origin := m.commitOrigin
	origin.Confirmed = confirmed
	origin.Force = force
	if m.editor != nil {
		if m.editor.HasSession() {
			origin.SupportsConfirm = m.editor.daemonWindow() != nil && m.editor.store != nil
		} else {
			origin.SupportsConfirm = m.editor.HasHistory()
		}
	}
	return origin
}

// SetAuditRecorder sets the audit sink and caller metadata for config mutations.
// When SetCommitOrigin has not been called explicitly, a remote surface or peer
// address also populates the commit lockout origin.
func (m *Model) SetAuditRecorder(recorder audit.Recorder, surface, username, remoteAddr string) {
	m.auditRecorder = recorder
	m.auditSurface = surface
	m.auditUsername = username
	m.auditRemoteAddr = remoteAddr
	if !m.commitOriginSet {
		if surface != "" || remoteAddr != "" {
			m.commitOrigin = sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceFromAudit(surface), username, remoteAddr, false, true)
		}
	}
}

func (m *Model) recordConfigCommit(detail string) {
	m.recordAudit(audit.ActionConfigCommit, detail)
}

func (m *Model) recordConfigDiscard(detail string) {
	m.recordAudit(audit.ActionConfigDiscard, detail)
}

func (m *Model) recordAudit(action, detail string) {
	if m.auditRecorder == nil {
		return
	}
	actor := m.auditUsername
	if actor == "" && m.editor != nil && m.editor.session != nil {
		actor = m.editor.session.User
	}
	surface := m.auditSurface
	if surface == "" {
		surface = audit.CLI
	}
	_ = m.auditRecorder.Record(audit.Entry{
		Actor:      actor,
		RemoteAddr: m.auditRemoteAddr,
		Surface:    surface,
		Action:     action,
		Detail:     detail,
		Outcome:    audit.OutcomeSuccess,
	})
}

// SetHistory transfers ownership of h to the model and drains the old history.
// The caller MUST use it only during setup, before copying/running the model,
// and MUST call Model.Close before releasing h's borrowed store. It loads the
// current and other mode so switching modes remains memory-only.
// The caller MUST supply h before its first load, record or Save; this setup
// binds the actual editor's schema before either mode is read.
func (m *Model) SetHistory(h *History) {
	if m.history != h {
		m.history.Close()
	}
	m.history = h
	if m.editor != nil {
		h.mask = m.editor.DisplayCommandAtPath
	}
	h.mode = m.mode
	// Load history for the current mode.
	loaded, err := h.Snapshot(m.mode)
	if err != nil {
		m.setError(err)
	} else {
		m.history.entries = loaded
	}
	// Pre-load history for the other mode into modeStates so it's
	// available when the user switches modes.
	other := ModeOperational
	if m.mode == ModeOperational {
		other = ModeConfig
	}
	loaded, err = h.Snapshot(other)
	if err != nil {
		m.setError(err)
	} else {
		saved := m.modeStates[other]
		saved.histSnap = historySnapshot{entries: loaded, idx: -1}
		m.modeStates[other] = saved
	}
}

// recordHistory reports unavailable recall without blocking command execution.
// History remembers a failed read so later commands cannot overwrite that mode.
func (m *Model) recordHistory(input string) {
	mode, record := HistoryCommandMode(m.mode, input, m.registeredOperational)
	if !record {
		return
	}
	if _, err := m.history.Record(mode, m.contextPath, input); err != nil {
		m.setError(err)
	}
	if err := m.history.LastWriteError(); err != nil {
		m.setError(err)
	}
}

// SetInput sets the text input value. Used by external packages (e.g. SSH)
// that cannot access the unexported textInput field directly.
func (m *Model) SetInput(value string) {
	m.textInput.SetValue(value)
}

// UpdateCompletions refreshes the completion list based on current input.
// Useful for testing to ensure completions are populated.
func (m *Model) UpdateCompletions() {
	m.updateCompletions()
}

// applyResult applies a commandResult to the model.
// Useful for testing to simulate what the Update handler does.
func (m *Model) applyResult(r commandResult) {
	if r.clearContext {
		m.contextPath = nil
		m.isTemplate = false
	} else if r.newContext != nil {
		m.contextPath = r.newContext
		m.isTemplate = r.isTemplate
	}
	if r.revalidate {
		m.runValidation()
	}
	if m.editor == nil && m.editorBackend != nil {
		m.syncRemoteValidation()
	}
	switch {
	case r.refreshConfig && m.hasEditor():
		m.setViewportData(*m.configViewAtPath(m.contextPath))
	case r.configView != nil:
		m.setViewportData(*r.configView)
	case r.output != "":
		m.setViewportText(r.output)
		m.viewportRecoverable = r.recoverable
	case r.clearViewport:
		m.setViewportText("")
	}
	m.statusMessage = r.statusMessage
	if r.exitedConfig {
		m.contextPath = nil
		m.isTemplate = false
		m.validationErrors = nil
		m.validationWarnings = nil
		if m.mode == ModeConfig {
			m.SetMode(ModeOperational)
		}
		m.updateCompletions()
	}
	if r.confirmPrompt != "" {
		m.askQuestion(questionRemote, r.confirmPrompt)
	}
	if r.showHelp {
		m.showHelp = true
	}
	if r.windowWatch != nil {
		m.windowWatch = *r.windowWatch
	}
	if r.windowEnded {
		m.windowOutcome = ""
	}
	if r.setConfirmTimer {
		m.confirmTimerActive = r.confirmTimerValue
		m.confirmBackupPath = r.confirmBackupPath
		if !r.confirmTimerValue {
			m.confirmSecondsLeft = 0
		}
	}
	if r.startConfirmCountdown > 0 {
		m.confirmSecondsLeft = r.startConfirmCountdown
	}
}
