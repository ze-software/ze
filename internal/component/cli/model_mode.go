// Design: docs/architecture/config/yang-config-design.md — editor mode switching
// Design: docs/architecture/api/commands.md — the model sends the typed line and renders the residual chain
// Overview: model.go — editor model and update loop
// Detail: completer_command.go — operational mode command completion
// Related: model_render.go — mode-aware prompt rendering

package cli

import (
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var errNoDaemonConnectionOperationalModeRequires = errors.New("no daemon connection (operational mode requires a running daemon)")

// IsConfigureCommand recognizes the exact mode-entry control shared by Enter,
// recall and browser adapters. The caller MUST retain its existing whitespace
// handling; arguments and pipes belong to normal command dispatch.
func IsConfigureCommand(input string) bool {
	return input == cmdConfigure
}

// FilesystemAuthority states which filesystem access a model can request.
// Unknown is the zero value and MUST fail closed.
type FilesystemAuthority uint8

const (
	// FilesystemAuthorityUnknown grants no file access. Browser adapters accept
	// supplied content instead; daemon models declare their confined authority.
	FilesystemAuthorityUnknown FilesystemAuthority = iota
	// FilesystemAuthorityOperatorLocal allows effects in a process the operator
	// owns, where normal operating-system permissions are authoritative.
	FilesystemAuthorityOperatorLocal
	// FilesystemAuthorityDaemon permits reads through the registered
	// configuration-directory policy, never caller-local filesystem effects.
	FilesystemAuthorityDaemon
)

// EditorMode represents the current editor mode.
type EditorMode int

const (
	// ModeConfig is the config editing mode (default when editor loaded).
	ModeConfig EditorMode = iota
	// ModeOperational is the operational command mode.
	ModeOperational
)

// Mode name constants.
const (
	modeNameConfig      = "config"
	modeNameOperational = "operational"
)

// String returns the mode name.
func (m EditorMode) String() string {
	if m == ModeOperational {
		return modeNameOperational
	}
	return modeNameConfig
}

// modeState saves the screen state for a mode.
type modeState struct {
	refreshConfig   bool            // Rebuild a credential-bearing screen under the current edit policy.
	viewportContent string          // Content displayed in viewport
	viewportYOffset int             // Vertical scroll position
	showViewport    bool            // Whether viewport was active
	statusMessage   string          // Status message at time of switch
	histSnap        historySnapshot // Command history snapshot for this mode
}

// Mode returns the current editor mode.
func (m Model) Mode() EditorMode {
	return m.mode
}

// SetMode switches the editor to the given mode, saving and restoring screen state.
func (m *Model) SetMode(target EditorMode) {
	if m.mode == target {
		var tb textbuf.Buffer
		m.statusMessage = tb.Str("already in ").Str(target.String()).Str(" mode").String()
		return
	}

	// Save current mode's state
	state := modeState{
		refreshConfig:   m.mode == ModeConfig && m.viewportRecoverable,
		viewportYOffset: m.viewport.YOffset(),
		showViewport:    m.showViewport,
		statusMessage:   m.statusMessage,
		histSnap:        m.history.snapshot(),
	}
	if !state.refreshConfig {
		state.viewportContent = m.viewportContent
	}
	m.modeStates[m.mode] = state

	// Switch mode
	m.mode = target

	// Restore target mode's state
	saved := m.modeStates[target]
	m.viewportRecoverable = false
	m.showViewport = saved.showViewport
	m.statusMessage = saved.statusMessage
	m.history.restore(saved.histSnap)
	m.history.mode = target

	m.setViewportContent(saved.viewportContent)
	if saved.refreshConfig {
		m.showConfigContent()
	}
	m.viewport.SetYOffset(saved.viewportYOffset)

	// Warn when entering command mode without a daemon connection
	if target == ModeOperational && m.commandExecutor == nil {
		m.statusMessage = "no daemon connection — completions available, but commands will not execute"
	}
}

// configModeCommands lists config commands that trigger a switch from operational mode to config mode.
var configModeCommands = map[string]bool{
	cmdSet: true, cmdDelete: true, cmdShow: true, cmdOption: true, cmdEdit: true,
	cmdDeactivate: true, cmdActivate: true,
	cmdCommit: true, cmdSave: true, cmdDiscard: true,
	cmdRollback: true, cmdLoad: true,
	cmdTop: true, cmdUp: true,
	cmdResume:  true,
	cmdCompare: true, cmdHistory: true, cmdRename: true, cmdCopy: true, cmdInsert: true,
}

// isOperationalVerb returns true if the input starts with a verb that works
// in both config mode (config viewer) and operational mode (operational dispatch).
// When no editor is loaded, these fall through to operational dispatch instead
// of showing "config mode not available".
func isOperationalVerb(input string) bool {
	fields := strings.Fields(input)
	if len(fields) == 0 {
		return false
	}
	if fields[0] == cmdShow {
		// `show sessions` is the editor's alone: no daemon command answers
		// it, so from operational mode it enters config mode.
		return !isShowSessions(fields)
	}
	return false
}

// isShowSessions reports whether fields are exactly `show sessions`.
func isShowSessions(fields []string) bool {
	if len(fields) != 2 {
		return false
	}
	return fields[1] == cmdSessions
}

// ShouldEnterConfigMode preserves automatic entry for editor commands that do
// not resolve operationally. registered MUST use the command source serving the
// session; it is nil only when no daemon matcher is available. Recognition does
// not grant permission: the selected executor still authorizes the command.
func ShouldEnterConfigMode(input string, registered func(string) bool) bool {
	if !isConfigCommand(input) {
		return false
	}
	if isOperationalVerb(input) {
		return false
	}
	if registered != nil {
		if registered(input) {
			return false
		}
	}
	return true
}

// completesFromConfig uses the same mode decision as Enter, so completion and
// explanation never describe a config edit that will dispatch operationally.
func (m Model) completesFromConfig(input string) bool {
	return isConfigCommandWithArgs(input) && ShouldEnterConfigMode(input, m.registeredOperational)
}

// SetRegisteredOperational installs the session's live dispatch recognition.
// The callback MUST be safe for concurrent use when backed by a daemon registry.
func (m *Model) SetRegisteredOperational(registered func(string) bool) {
	m.registeredOperational = registered
}

// isConfigCommand returns true if the input starts with a config editing command.
func isConfigCommand(input string) bool {
	fields := strings.Fields(input)
	if len(fields) == 0 {
		return false
	}
	return configModeCommands[fields[0]]
}

// isConfigCommandWithArgs returns true if the input starts with a config editing command
// followed by arguments or a trailing space. Used by updateCompletions to decide when
// to switch from merged completions to YANG-only completions.
func isConfigCommandWithArgs(input string) bool {
	fields := strings.Fields(input)
	if len(fields) == 0 {
		return false
	}
	if !configModeCommands[fields[0]] {
		return false
	}
	return len(fields) > 1 || strings.HasSuffix(input, " ")
}

// executeOperationalCommand sends a command to the daemon via the injected executor.
// The executor receives the line as typed, pipe chain included, and the model
// renders the residual chain here, so all entry points (ze cli, SSH, plugin
// CLI) get pipe support automatically. The executor MUST therefore answer the
// line as a caller that renders: the command's declared operations run in its
// handler, and the answer is data for formatFn, built from the same partition.
// Returns a tea.Cmd that produces a commandResultMsg with the response.
func (m Model) executeOperationalCommand(input string) tea.Cmd {
	executor := m.commandExecutor
	opts := command.RenderOptions{Width: m.width}
	return func() tea.Msg {
		if executor == nil {
			m.reportRefusal(input, plugin.RefusalKindUnavailable)
			return commandResultMsg{
				err: errNoDaemonConnectionOperationalModeRequires,
			}
		}
		var formatFn func(string) string
		var pipeErr string
		if m.filesystemAuthority == FilesystemAuthorityOperatorLocal {
			_, formatFn, pipeErr = command.ProcessPipesDefaultFormatLocalWithOptions(input, m.cliFormat, opts)
		} else {
			// The daemon's dispatcher runs the line, so the formatter reads it
			// with that dispatcher's resolver.
			opts.Resolve = m.lineResolver
			_, formatFn, pipeErr = command.ProcessPipesDefaultFormatCheckedWithOptions(input, m.cliFormat, opts)
		}
		if pipeErr != "" {
			m.reportRefusal(input, plugin.RefusalKindLine)
			var tb2 textbuf.Buffer
			return commandResultMsg{err: errors.New(tb2.Str("pipe error: ").Str(pipeErr).String())}
		}
		output, err := executor(input)
		if err != nil {
			return commandResultMsg{err: err, result: commandResult{
				besideError:       besideError(output, formatFn, err),
				transportComplete: output.TransportComplete,
			}}
		}
		if output.InteractiveCommand != "" {
			return commandResultMsg{result: commandResult{
				interactiveCommand: output.InteractiveCommand,
				transportComplete:  output.TransportComplete,
			}}
		}
		if output.ChangedMode != "" {
			return commandResultMsg{result: commandResult{
				changedMode:       output.ChangedMode,
				statusMessage:     output.Text,
				transportComplete: output.TransportComplete,
			}}
		}
		return commandResultMsg{result: commandResult{
			output:            withWarning(output.Warning, formatFn(output.Text)),
			transportComplete: output.TransportComplete,
		}}
	}
}

// besideError answers what a failed command said besides err: its warnings,
// then the answer it completed, when it has one. A failure with no answer is
// not rendered, because a chain such as `| count` would count nothing as a
// result. A caller the daemon denied the command is shown the refusal alone, as
// on the SSH exec channel: a warning can describe what that caller may not read.
func besideError(output CommandOutput, formatFn func(string) string, err error) string {
	if errors.Is(err, plugindispatch.ErrUnauthorized) {
		return ""
	}
	if output.Text == "" {
		return output.Warning
	}
	return withWarning(output.Warning, formatFn(output.Text))
}

// withWarning puts the warning a command stated above its rendered answer, as
// the local route prints it on stderr before the answer on stdout. A command
// that warned of nothing keeps its rendering unchanged.
func withWarning(warning, rendered string) string {
	if warning == "" {
		return rendered
	}
	var tb textbuf.Buffer
	return tb.Str(warning).Byte('\n').Str(rendered).String()
}
