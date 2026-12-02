// VALIDATES: shell-standard Ctrl+C (cancel/clear line without quitting) and
// Ctrl+D (exit on empty line, forward-delete on non-empty line) keybindings.
// PREVENTS: Ctrl+C triggering quit confirmation mid-line or on an empty prompt,
// and Ctrl+D doing nothing on an empty prompt.

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newShellKeyEditorModel(t *testing.T) Model {
	t.Helper()
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")
	require.NoError(t, os.WriteFile(configPath, []byte(testValidBGPConfig), 0o600))

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ed.Close() })

	m, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	m.width = 80
	m.height = 24
	m.showConfigContent()
	return m
}

// TestCtrlCClearsLineAndNeverQuits verifies Ctrl+C clears typed input,
// overlays, history browsing, and confirmation prompts without quitting.
//
// VALIDATES: Ctrl+C cancels active input/overlays/confirmations and returns to
// a clean prompt without setting confirmQuit or quitting.
// PREVENTS: Ctrl+C prompting to quit instead of clearing the line.
func TestCtrlCClearsLineAndNeverQuits(t *testing.T) {
	t.Run("clears typed input and resets history browsing", func(t *testing.T) {
		m := newShellKeyEditorModel(t)
		m.history.Append("show")
		m.history.Append("edit bgp")
		recalled, ok := m.handleHistoryUp().(Model)
		require.True(t, ok)
		require.Equal(t, "edit bgp", recalled.InputValue())

		next, cmd := pressKey(t, &recalled, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})

		assert.Equal(t, "", next.InputValue(), "Ctrl+C should clear the input line")
		assert.False(t, next.confirmQuit, "Ctrl+C must not ask to quit")
		assert.False(t, next.quitting, "Ctrl+C must not quit")
		assert.Equal(t, "", next.StatusMessage(), "Ctrl+C should clear status message")
		assert.Nil(t, cmd, "Ctrl+C clearing input should return no command")

		// Next Up arrow starts from the newest history entry again.
		again, ok := next.handleHistoryUp().(Model)
		require.True(t, ok)
		assert.Equal(t, "edit bgp", again.InputValue(), "Ctrl+C should reset history browsing")
	})

	t.Run("empty prompt stays open without quit confirmation", func(t *testing.T) {
		m := newShellKeyEditorModel(t)
		m.textInput.SetValue("")

		next, cmd := pressKey(t, &m, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})

		assert.Equal(t, "", next.InputValue())
		assert.False(t, next.confirmQuit, "Ctrl+C on empty prompt must not ask to quit")
		assert.False(t, next.quitting, "Ctrl+C on empty prompt must not quit")
		assert.Nil(t, cmd)
	})

	t.Run("closes dropdown and clears input in one press", func(t *testing.T) {
		menu := menuModel(t)
		require.True(t, menu.ShowDropdown())
		require.NotEmpty(t, menu.InputValue())

		next, cmd := pressKey(t, &menu, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})

		assert.Equal(t, "", next.InputValue(), "Ctrl+C should clear typed text")
		assert.False(t, next.ShowDropdown(), "Ctrl+C should close the dropdown")
		assert.Equal(t, revealNothing, next.revealLevel())
		assert.False(t, next.confirmQuit, "Ctrl+C must not ask to quit")
		assert.Nil(t, cmd)
	})

	t.Run("cancels quit confirmation instead of force quitting", func(t *testing.T) {
		m := newShellKeyEditorModel(t)
		m.confirmQuit = true
		m.statusMessage = "Quit? (Esc/y to confirm, any other key to cancel)"

		next, cmd := pressKey(t, &m, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})

		assert.False(t, next.confirmQuit, "Ctrl+C should cancel quit confirmation")
		assert.False(t, next.quitting, "Ctrl+C must not confirm quit")
		assert.Equal(t, "", next.StatusMessage())
		assert.Nil(t, cmd)
	})

	t.Run("restores config view when non-config output was shown", func(t *testing.T) {
		m := newShellKeyEditorModel(t)
		m.setViewportText("1 issue(s):\n  line 3: missing required field")
		require.False(t, m.showingConfig)

		next, cmd := pressKey(t, &m, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})

		assert.True(t, next.showingConfig, "Ctrl+C should return to config view")
		assert.False(t, next.confirmQuit)
		assert.Nil(t, cmd)
	})
}

// TestCtrlDExitsOnEmptyLineAndDeletesForwardWithInput verifies shell-standard
// Ctrl+D handling across operational mode, config mode, pending changes, and
// non-empty input lines.
//
// VALIDATES: Ctrl+D on an empty line matches exit (config->operational,
// operational->quit, guarded by pending changes), and on a non-empty line
// deletes forward without exiting.
// PREVENTS: Ctrl+D being a no-op on an empty prompt or exiting mid-command.
func TestCtrlDExitsOnEmptyLineAndDeletesForwardWithInput(t *testing.T) {
	t.Run("empty line in config mode switches to operational then exits", func(t *testing.T) {
		m := newShellKeyEditorModel(t)
		require.Equal(t, ModeConfig, m.Mode())

		op, cmd1 := pressKey(t, &m, tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
		assert.Equal(t, ModeOperational, op.Mode(), "first Ctrl+D in config mode should switch to operational")
		assert.False(t, op.quitting, "first Ctrl+D in config mode must not quit session")
		assert.Nil(t, cmd1)

		done, cmd2 := pressKey(t, &op, tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
		assert.True(t, done.quitting, "second Ctrl+D in operational mode should quit")
		require.NotNil(t, cmd2, "quitting Ctrl+D must return tea.Quit")
		_, isQuit := cmd2().(tea.QuitMsg)
		assert.True(t, isQuit, "command must be tea.Quit")
	})

	t.Run("empty line in command-only mode exits immediately", func(t *testing.T) {
		m := NewCommandModel(FilesystemAuthorityOperatorLocal)
		m.width = 80
		m.height = 24

		done, cmd := pressKey(t, &m, tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})

		assert.True(t, done.quitting, "Ctrl+D on empty operational prompt should quit")
		require.NotNil(t, cmd)
		_, isQuit := cmd().(tea.QuitMsg)
		assert.True(t, isQuit)
	})

	t.Run("empty line with pending changes in config mode asks confirmation", func(t *testing.T) {
		m := newShellKeyEditorModel(t)
		require.NoError(t, m.editor.SetValue([]string{"bgp"}, "router-id", "9.9.9.9"))
		require.True(t, m.hasPendingChanges())

		next, cmd := pressKey(t, &m, tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})

		assert.Equal(t, ModeConfig, next.Mode(), "must stay in config mode until confirmed")
		assert.True(t, next.confirmQuit, "pending changes must ask confirmation")
		assert.True(t, next.confirmExitConfig, "confirmation must be for config exit")
		assert.False(t, next.quitting)
		assert.Contains(t, next.StatusMessage(), "Pending changes")
		assert.Nil(t, cmd)
	})

	t.Run("empty line with pending changes in operational mode asks confirmation", func(t *testing.T) {
		m := newShellKeyEditorModel(t)
		require.NoError(t, m.editor.SetValue([]string{"bgp"}, "router-id", "9.9.9.9"))
		m.SetMode(ModeOperational)
		require.True(t, m.hasPendingChanges())

		next, cmd := pressKey(t, &m, tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})

		assert.True(t, next.confirmQuit, "pending changes must ask confirmation before quitting")
		assert.False(t, next.confirmExitConfig)
		assert.False(t, next.quitting)
		assert.Contains(t, next.StatusMessage(), "Pending changes")
		assert.Nil(t, cmd)
	})

	t.Run("non-empty line deletes character forward instead of exiting", func(t *testing.T) {
		m := newShellKeyEditorModel(t)
		m.textInput.SetValue("set bgp")
		m.textInput.SetCursor(3)

		next, _ := pressKey(t, &m, tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})

		assert.Equal(t, ModeConfig, next.Mode(), "Ctrl+D with text must not exit config mode")
		assert.False(t, next.quitting, "Ctrl+D with text must not quit")
		assert.False(t, next.confirmQuit)
		assert.Equal(t, "setbgp", next.InputValue(), "Ctrl+D mid-line should forward-delete at cursor")
	})

	t.Run("empty line with dropdown open closes dropdown and exits", func(t *testing.T) {
		m := newShellKeyEditorModel(t)
		m.showDropdown = true
		m.completions = []Completion{{Text: "set"}}
		m.selected = 0

		next, cmd := pressKey(t, &m, tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})

		assert.Equal(t, ModeOperational, next.Mode())
		assert.False(t, next.ShowDropdown())
		assert.Nil(t, cmd)
	})
}

// TestIdleAndHelpHintsReflectShellKeybindings verifies the idle hint line and
// help overlay advertise Ctrl-C to clear and Ctrl-D to exit.
//
// VALIDATES: operators can discover Ctrl-C and Ctrl-D from the idle hint and
// help overlay in both editor and command-only modes.
// PREVENTS: stale hints telling operators only Esc quits.
func TestIdleAndHelpHintsReflectShellKeybindings(t *testing.T) {
	m := newShellKeyEditorModel(t)
	hint := m.MessageHint()
	assert.Contains(t, hint, "Ctrl-C: clear")
	assert.Contains(t, hint, "Ctrl-D: exit")

	editorHelp := m.renderHelpOverlay(strings.Repeat("\n", 30))
	assert.Contains(t, editorHelp, "Ctrl-C")
	assert.Contains(t, editorHelp, "Ctrl-D")

	cmdModel := NewCommandModel(FilesystemAuthorityOperatorLocal)
	cmdHelp := cmdModel.renderHelpOverlay(strings.Repeat("\n", 30))
	assert.Contains(t, cmdHelp, "Ctrl-C")
	assert.Contains(t, cmdHelp, "Ctrl-D")
}
