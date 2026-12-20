// Design: docs/architecture/api/commands.md -- a command that holds a session
// Design: docs/architecture/config/yang-config-design.md -- config editor
// Related: model_interactive.go -- Bubble Tea ExecCommand hand-off

package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestModelReleasesAndRestoresTerminal verifies cli.Model routes registered
// interactive commands to tea.Exec, hands released terminal streams and current
// dimensions to interactiveExecCmd, routes stderr to stdout for SSH safety,
// and repaints cleanly with status/error feedback on interactiveSessionDoneMsg.
//
// VALIDATES: interactive command returns tea.Exec without calling
// commandExecutor; non-matching and piped lines keep commandExecutor; released
// streams and dimensions reach runner; stderr routes to stdout when stdout is
// attached; interactiveSessionDoneMsg handles exit 0, non-zero exit, and error.
// PREVENTS: interactive commands running through one-shot dispatch or leaking
// error text to daemon os.Stderr under Bubble Tea v2.
func TestModelReleasesAndRestoresTerminal(t *testing.T) {
	t.Run("matching operational command returns exec cmd without calling executor", func(t *testing.T) {
		m := NewCommandModel(FilesystemAuthorityDaemon)
		m.width = 120
		m.height = 40

		var execCalls int
		m.SetCommandExecutor(func(string) (CommandOutput, error) {
			execCalls++
			return CommandOutput{Text: "one-shot"}, nil
		})

		const cmdLine = "request test-shell name web"
		var runnerCalled bool
		m.SetInteractiveRunner(
			func(input string) bool { return strings.HasPrefix(input, "request test-shell") },
			func(context.Context, string, int, int, io.Reader, io.Writer, io.Writer) (int, error) {
				runnerCalled = true
				return 0, nil
			},
		)

		m.textInput.SetValue(cmdLine)
		updated, teaCmd := m.handleEnter()
		next, ok := updated.(Model)
		require.True(t, ok)

		require.NotNil(t, teaCmd)
		assert.Equal(t, 0, execCalls)
		assert.Equal(t, cmdLine, next.lastCommand)
		assert.False(t, runnerCalled, "runner must execute inside Bubble Tea Exec, not synchronously in Update")

		// Non-matching command stays on commandExecutor.
		next.textInput.SetValue("show version")
		_, nonMatchCmd := next.handleEnter()
		require.NotNil(t, nonMatchCmd)
		_ = nonMatchCmd()
		assert.Equal(t, 1, execCalls)

		// Piped interactive line stays on commandExecutor (AC-4 bounded record).
		next.textInput.SetValue(cmdLine + " | json")
		_, pipedCmd := next.handleEnter()
		require.NotNil(t, pipedCmd)
		_ = pipedCmd()
		assert.Equal(t, 2, execCalls)
	})

	t.Run("interactiveExecCmd forwards released streams dimensions and routes stderr to stdout", func(t *testing.T) {
		var gotCmd string
		var gotCols, gotRows int
		var gotInput string

		execCmd := &interactiveExecCmd{
			command: "request test-shell name web",
			cols:    100,
			rows:    30,
			run: func(_ context.Context, cmdLine string, cols, rows int, stdin io.Reader, stdout, stderr io.Writer) (int, error) {
				gotCmd = cmdLine
				gotCols = cols
				gotRows = rows
				data, err := io.ReadAll(stdin)
				if err != nil {
					return 1, err
				}
				gotInput = string(data)
				_, err = io.WriteString(stdout, "hello ")
				if err != nil {
					return 1, err
				}
				_, err = io.WriteString(stderr, "from-stderr")
				if err != nil {
					return 1, err
				}
				return 3, nil
			},
		}

		var outBuf, errBuf bytes.Buffer
		execCmd.SetStdin(strings.NewReader("typed-input"))
		execCmd.SetStdout(&outBuf)
		execCmd.SetStderr(&errBuf)

		require.NoError(t, execCmd.Run())
		assert.Equal(t, "request test-shell name web", gotCmd)
		assert.Equal(t, 100, gotCols)
		assert.Equal(t, 30, gotRows)
		assert.Equal(t, "typed-input", gotInput)
		assert.Equal(t, 3, execCmd.exitCode)
		assert.Equal(t, "hello from-stderr", outBuf.String())
		assert.Empty(t, errBuf.String(), "stderr must route to stdout so SSH operators see error text")
	})

	t.Run("interactiveSessionDoneMsg repaints and reports status or error", func(t *testing.T) {
		m := NewCommandModel(FilesystemAuthorityDaemon)
		m.width = 90
		m.height = 25

		// Exit 0 clears error and records concise status.
		updated, cmd := m.Update(interactiveSessionDoneMsg{command: "request test-shell name web", exitCode: 0})
		assert.Nil(t, cmd)
		after, ok := updated.(Model)
		require.True(t, ok)
		assert.NoError(t, after.err)
		assert.Equal(t, "session exited with status 0", after.statusMessage)

		// Non-zero exit records concise status and appends to command output scrollback.
		updated, cmd = after.Update(interactiveSessionDoneMsg{command: "request test-shell name web", exitCode: 3})
		assert.Nil(t, cmd)
		after, ok = updated.(Model)
		require.True(t, ok)
		assert.NoError(t, after.err)
		assert.Equal(t, "session exited with status 3", after.statusMessage)
		assert.Contains(t, after.outputBuf.String(), "session exited with status 3")

		// Error sets model error and appends error line to command output scrollback.
		boom := errors.New("container stopped")
		updated, cmd = after.Update(interactiveSessionDoneMsg{command: "request test-shell name web", exitCode: 1, err: boom})
		assert.Nil(t, cmd)
		after, ok = updated.(Model)
		require.True(t, ok)
		assert.ErrorIs(t, after.err, boom)
		assert.Empty(t, after.statusMessage)
		assert.Contains(t, after.outputBuf.String(), "container stopped")
	})
}
