// Design: docs/architecture/api/commands.md -- a command that holds a session
// Design: docs/architecture/config/yang-config-design.md -- config editor
// Related: model.go -- Model fields and Update dispatch
// Related: model_keys.go -- handleEnter hands matching commands to tea.Exec

package cli

import (
	"context"
	"io"

	tea "charm.land/bubbletea/v2"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	interactiveDefaultCols = 80
	interactiveDefaultRows = 24
)

// InteractiveRunnerFunc runs one interactive command session using the terminal
// streams released by Bubble Tea.
//
// Bubble Tea v2's Program.exec passes os.Stderr to SetStderr even when running
// over SSH (vendor/charm.land/bubbletea/v2/exec.go), so interactiveExecCmd
// redirects stderr to stdout whenever stdout is non-nil so remote error text
// reaches the operator rather than the daemon's own stderr.
type InteractiveRunnerFunc func(ctx context.Context, commandLine string, cols, rows int, stdin io.Reader, stdout, stderr io.Writer) (exitCode int, err error)

// interactiveSessionDoneMsg is delivered after Bubble Tea finishes the
// interactive session and calls RestoreTerminal.
type interactiveSessionDoneMsg struct {
	command  string
	exitCode int
	err      error
}

// interactiveExecCmd implements tea.ExecCommand so Bubble Tea releases the
// terminal before Run executes and restores it afterward.
type interactiveExecCmd struct {
	command  string
	cols     int
	rows     int
	run      InteractiveRunnerFunc
	stdin    io.Reader
	stdout   io.Writer
	stderr   io.Writer
	exitCode int
	err      error
}

func (c *interactiveExecCmd) SetStdin(r io.Reader)  { c.stdin = r }
func (c *interactiveExecCmd) SetStdout(w io.Writer) { c.stdout = w }
func (c *interactiveExecCmd) SetStderr(w io.Writer) { c.stderr = w }

func (c *interactiveExecCmd) Run() error {
	// Route stderr to stdout when a released terminal writer is attached so
	// error text reaches an SSH operator instead of daemon os.Stderr.
	stderr := c.stderr
	if c.stdout != nil {
		stderr = c.stdout
	}
	code, err := c.run(context.Background(), c.command, c.cols, c.rows, c.stdin, c.stdout, stderr)
	c.exitCode = code
	c.err = err
	return err
}

// SetInteractiveRunner installs the optional matcher and runner for interactive
// commands typed at the CLI prompt. Passing nil for either disables terminal
// release/restore hand-off on this model.
func (m *Model) SetInteractiveRunner(match func(string) bool, run InteractiveRunnerFunc) {
	m.interactiveMatch = match
	m.interactiveRun = run
}

// isInteractiveCommand reports whether input should release the terminal for a
// live interactive session. Lines with an unquoted pipe chain fall through to
// one-shot dispatch so the derived bounded record can be rendered (AC-4).
func (m Model) isInteractiveCommand(input string) bool {
	// refuse-by-default: guards handleEnter -- without both matcher and runner, commands use normal dispatch.
	if m.interactiveMatch == nil {
		return false
	}
	// refuse-by-default: guards handleEnter -- without both matcher and runner, commands use normal dispatch.
	if m.interactiveRun == nil {
		return false
	}
	if _, pipeAt, err := command.ScanExecution(input); err == nil && pipeAt >= 0 {
		return false
	}
	return m.interactiveMatch(input)
}

func (m *Model) startInteractiveSession(input string) tea.Cmd {
	cols := m.width
	rows := m.height
	if cols <= 0 {
		cols = interactiveDefaultCols
	}
	if rows <= 0 {
		rows = interactiveDefaultRows
	}
	execCmd := &interactiveExecCmd{
		command: input,
		cols:    cols,
		rows:    rows,
		run:     m.interactiveRun,
	}
	return tea.Exec(execCmd, func(err error) tea.Msg {
		msg := interactiveSessionDoneMsg{
			command:  input,
			exitCode: execCmd.exitCode,
			err:      execCmd.err,
		}
		if msg.err == nil && err != nil {
			msg.err = err
		}
		return msg
	})
}

func (m Model) handleInteractiveSessionDone(msg interactiveSessionDoneMsg) (tea.Model, tea.Cmd) {
	m.fitPromptInput()
	if msg.err != nil {
		m.statusMessage = ""
		if !m.hasEditor() && m.outputBuf != nil {
			var tb textbuf.Buffer
			tb.Str("error: ").Err(msg.err).Byte('\n')
			m.outputBuf.WriteString(tb.String())
			m.setViewportText(m.outputBuf.String())
			m.viewport.GotoBottom()
		}
		// setViewportText clears m.err, so set the error after appending output.
		m.setError(msg.err)
		return m, nil
	}
	var tb textbuf.Buffer
	tb.Str("session exited with status ").Int(int64(msg.exitCode))
	status := tb.String()
	m.err = nil
	m.statusMessage = status
	if msg.exitCode != 0 && !m.hasEditor() && m.outputBuf != nil {
		m.outputBuf.WriteString(status + "\n")
		m.setViewportText(m.outputBuf.String())
		m.viewport.GotoBottom()
	}
	return m, nil
}
