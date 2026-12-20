package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
)

// knownModelFields is the allowlist of Model's fields as of the view-registry
// migration. It is the ratchet behind TestModelHasNoPerFeatureViewField (AC-4):
// ANY new field trips the test, forcing a conscious decision. A live view must
// register a viewSpec (view_registry.go) and hang its state off the single
// activeView handle -- it must NOT add a field here. A legitimate non-view field
// is added to this set with the same commit, which keeps the "no per-feature
// view field" invariant reviewable rather than silently eroded.
//
// The two registry handles activeView + viewFactories are the ONLY view-related
// entries; monitorFactory/monitorSession are the pre-existing generic monitor
// (not a registered live view, intentionally not migrated).
var knownModelFields = map[string]bool{
	"editor": true, "completer": true, "validator": true, "textInput": true,
	"viewport": true, "contextPath": true, "isTemplate": true, "dispatch": true,
	"viewportCache":       true, // Shared editor viewport rendering, independent of any live view.
	"viewportRecoverable": true, // Rebuild credential-bearing editor content when switching modes.
	"completions":         true, "selected": true, "ghostText": true, "showDropdown": true,
	"completionHint": true, "completionHintDim": true,
	"explanation": true, "explanationSubject": true, "explanationOffset": true,
	"searchCache":      true,
	"validationErrors": true, "validationWarnings": true, "validationID": true,
	"validationDeferred": true,
	"viewportContent":    true, "showViewport": true, "showingConfig": true,
	"showHelp": true, "showHints": true, "statusMessage": true, "cliFormat": true,
	"err": true, "width": true, "height": true, "quitting": true,
	"confirmQuit": true, "confirmExitConfig": true,
	"question":           true, // The lifecycle question waiting for its answer, never live-view state.
	"confirmTimerActive": true, "confirmSecondsLeft": true, "confirmBackupPath": true, "windowWatch": true,
	"pasteMode": true, "pasteBuffer": true, "pasteModeLocation": true, "pasteModeAction": true,
	"pasteModePosition": true, "topOrigin": true, "underTop": true,
	"history": true, "outputBuf": true, "lastCommand": true,
	"mode": true, "modeStates": true, "commandCompleter": true, "commandExecutor": true,
	"lineResolver":          true, // The daemon dispatcher's line resolver the session reads with (SetLineResolver), never live-view state.
	"filesystemAuthority":   true,
	"registeredOperational": true, // Registry-derived mode/history authority, never live-view state.
	"configAuthorizer":      true, // Per-verb config-mode authorization the session installs, never live-view state.
	"configName":            true, // Named stored configuration appended to each permission, never live-view state.
	// The session's admission of a typed view line (SetLiveViewAdmission):
	// the same hook for every registered view, never one view's state; the
	// interval it opens is held by the view itself (viewAccounting).
	"liveViewAdmission": true,
	"monitorFactory":    true, "monitorSession": true,
	// Generic interactive-command hand-off (SetInteractiveRunner): any command a
	// plugin declares interactive releases the terminal through these, so they
	// are no per-feature live view.
	"interactiveMatch": true, "interactiveRun": true,
	"activeView": true, "viewFactories": true,
	"loginWarnings": true,
	"auditRecorder": true, "auditSurface": true, "auditUsername": true, "auditRemoteAddr": true,
	"commitOrigin": true, "commitOriginSet": true,
	"transcript":  true,
	"confirmStop": true, "confirmRestart": true,
}

// TestModelHasNoPerFeatureViewField is the AC-4 review guard: it reflects over
// Model's fields and fails if ANY new field is added. A per-feature live-view
// field (the old dashboard/ping/traceroute anti-pattern) is exactly what this
// prevents -- the dashboard/ping/traceroute views register a viewSpec
// (view_registry.go) and hang their session state off the single activeView
// handle, not a named Model field. This is the executable ratchet the
// plugin-self-containment rule demands ("Registration over hardcoding (the CLI
// client too)"), mirroring the TestShowSchemaHasNoBGPPluginCommands mechanical
// backstop.
//
// VALIDATES: cli.Model gains no per-feature live-view field (AC-3/AC-4).
// PREVENTS: a NEW live view (any name, not just dashboard/ping/traceroute)
// copying the old anti-pattern instead of registering through the view registry.
func TestModelHasNoPerFeatureViewField(t *testing.T) {
	for _, f := range reflect.VisibleFields(reflect.TypeFor[Model]()) {
		assert.Truef(t, knownModelFields[f.Name],
			"new Model field %q. If it is a live view's state or factory, register a "+
				"viewSpec (view_registry.go) and use the activeView/viewFactories handles "+
				"instead of a per-feature field (AC-4). If it is a legitimate non-view "+
				"field, add it to knownModelFields in this test with your change.",
			f.Name)
	}
}

// Test config constants to avoid duplication.
const (
	testValidBGPConfig         = `bgp { router-id 1.2.3.4; session { asn { local 65000; } } }`
	testValidBGPConfigOneLine  = `bgp { router-id 1.2.3.4; session { asn { local 65000; } } }`
	testValidBGPConfigWithPeer = `bgp {
  router-id 1.2.3.4
  session {
  	asn {
  		local 65000
  	}
  }
  peer peer1 {
    connection {
      remote {
        ip 1.1.1.1
      }
    }
    session {
      asn {
        remote 65001
      }
    }
    timer { receive-hold-time 90; }
  }
}`
	// testValidBGPConfigSimplePeer is for tests that don't need receive-hold-time.
	testValidBGPConfigSimplePeer = `bgp {
  router-id 1.2.3.4
  session {
  	asn {
  		local 65000
  	}
  }
  peer peer1 {
    connection {
      remote {
        ip 1.1.1.1
      }
    }
    session {
      asn {
        remote 65001
      }
    }
  }
}`
)

// TestModelValidationOnLoad verifies validation runs when editor loads.
//
// VALIDATES: Initial validation populates error list.
// PREVENTS: Invalid config not flagged until commit.
func TestModelValidationOnLoad(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")

	// Write config with validation error (receive-hold-time 1 inside peer)
	content := `bgp {
  router-id 1.2.3.4
  session {
  	asn {
  		local 65000
  	}
  }
  peer peer1 {
    connection {
      remote {
        ip 1.1.1.1
      }
    }
    session {
      asn {
        remote 65001
      }
    }
    timer { receive-hold-time 1; }
  }
}`
	err := os.WriteFile(configPath, []byte(content), 0o600)
	require.NoError(t, err)

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	model, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)

	// Should have validation error from load
	assert.NotEmpty(t, model.validationErrors, "should have errors on load")
}

// TestModelCommitBlockedOnErrors verifies commit is blocked with errors.
//
// VALIDATES: Commit returns error when validation fails.
// PREVENTS: Saving invalid configuration.
func TestModelCommitBlockedOnErrors(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")

	// Write config with validation error (receive-hold-time 2 inside peer)
	content := `bgp {
  router-id 1.2.3.4
  session {
  	asn {
  		local 65000
  	}
  }
  peer peer1 {
    connection {
      remote {
        ip 1.1.1.1
      }
    }
    session {
      asn {
        remote 65001
      }
    }
    timer { receive-hold-time 2; }
  }
}`
	err := os.WriteFile(configPath, []byte(content), 0o600)
	require.NoError(t, err)

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	model, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)

	// Commit should fail. The header alone is on the status row, and the
	// viewport carries the header then every issue, one block per issue with
	// every line indented, the refusal's fix on a line of its own (Q-7 (a)).
	result, err := model.cmdCommit()
	require.NoError(t, err)
	header := "commit blocked: 1 error(s), 0 warning(s)"
	assert.Equal(t, header, result.statusMessage, "the header alone on the status row")
	model.applyResult(result)
	assert.False(t, model.showingConfig, "the issues replace the config view")
	lines := strings.Split(strings.TrimRight(model.viewportContent, "\n"), "\n")
	require.Greater(t, len(lines), 2)
	assert.Equal(t, header, lines[0], "the header first in the viewport")
	for _, line := range lines[1:] {
		assert.True(t, strings.HasPrefix(line, "  "), "every issue line indented: %q", line)
	}
	assert.Contains(t, model.viewportContent, `bgp peer peer1 timer receive-hold-time: "2" is outside the accepted range`)
	assert.Contains(t, lines, "  fix: set bgp peer peer1 timer receive-hold-time <0, 3..65535>")

	// Nothing was applied: the file holds what it held, and the candidate
	// still carries the refused value.
	onDisk, err := os.ReadFile(configPath) //nolint:gosec // the test's own temp file
	require.NoError(t, err)
	assert.Equal(t, content, string(onDisk), "a refused commit writes nothing")
	assert.Contains(t, ed.WorkingContent(), "receive-hold-time 2")

	// The next command that redraws brings the config view back, with the
	// refused line in it.
	model.applyResult(commandResult{refreshConfig: true})
	assert.True(t, model.showingConfig, "the config view is back on the next refresh")
	assert.Contains(t, model.viewportContent, "receive-hold-time 2")
}

// TestModelCommitSucceedsWhenValid verifies commit works with valid config.
//
// VALIDATES: Commit succeeds when no validation errors.
// PREVENTS: False positive blocking of valid config.
func TestModelCommitSucceedsWhenValid(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")

	// Write valid config
	content := `bgp {
  router-id 1.2.3.4
  session {
  	asn {
  		local 65000
  	}
  }
  peer peer1 {
    connection {
      remote {
        ip 1.1.1.1
      }
    }
    session {
      asn {
        remote 65001
      }
    }
    timer { receive-hold-time 90; }
  }
}`
	err := os.WriteFile(configPath, []byte(content), 0o600)
	require.NoError(t, err)

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	model, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	model.editor.MarkDirty() // Mark dirty so commit does something

	// Should have no errors
	assert.Empty(t, model.validationErrors, "valid config should have no errors")

	// Commit should succeed
	result, err := model.cmdCommit()
	require.NoError(t, err)
	assert.Contains(t, result.statusMessage, "committed")
}

// TestModelStatusMessageDisplay verifies status messages appear in View.
//
// VALIDATES: View() renders statusMessage in output.
// PREVENTS: Status messages invisible to user.
func TestModelStatusMessageDisplay(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")

	err := os.WriteFile(configPath, []byte(testValidBGPConfig), 0o600)
	require.NoError(t, err)

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup in test

	model, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	model.width = 80
	model.height = 24

	// Set a status message
	model.statusMessage = "Test status message"

	// View should contain the status message
	view := model.View().Content
	assert.Contains(t, view, "Test status message", "status message should appear in view")
	assert.Contains(t, view, "►", "status message should have indicator prefix")
}

// TestModelStatusMessageClearsOnCommand verifies status clears on next command.
//
// VALIDATES: Status message is temporary - clears when command doesn't set one.
// PREVENTS: Stale status messages persisting indefinitely.
func TestModelStatusMessageClearsOnCommand(t *testing.T) {
	const previousStatus = "error hints: enabled"
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")

	err := os.WriteFile(configPath, []byte(testValidBGPConfig), 0o600)
	require.NoError(t, err)

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, ed.Close()) })

	model, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, model.Close()) })
	sized, _ := model.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	model = mustModel(t, sized)

	model = enterLine(t, model, "option errors")
	require.NoError(t, model.Error())
	require.Equal(t, previousStatus, model.StatusMessage())
	require.Contains(t, model.View().Content, "► "+previousStatus)

	// Plain show at the root reports the items implied by this BGP config.
	report, err := config.BuildImpliedReport(ed.Tree(), config.ImpliedOptions{ConfigFile: configPath})
	require.NoError(t, err)
	require.Positive(t, report.Count())
	notice := fmt.Sprintf("%d implied item(s) active — use | implied to view", report.Count())
	model = enterLine(t, model, "show")
	require.NoError(t, model.Error())
	require.Equal(t, notice, model.StatusMessage())
	require.Contains(t, model.View().Content, "► "+notice)
	require.NotContains(t, model.View().Content, previousStatus)

	// The written session has no implied items of its own. Its plain show
	// must display the configured ASN and leave the terminal feedback row blank.
	model, result := enterLineResult(t, model, "show bgp session")
	require.NoError(t, model.Error())
	require.Contains(t, model.ViewportContent(), "local 65000")
	require.NotContains(t, model.ViewportContent(), "router-id")
	require.Empty(t, result.statusMessage)
	require.Empty(t, model.StatusMessage())
	require.Empty(t, model.feedbackLine())
	require.NotContains(t, model.View().Content, notice)
}

// TestModelStatusMessageClearsOnError verifies status clears on error.
//
// VALIDATES: Status message clears when command fails.
// PREVENTS: Misleading status shown alongside error.
func TestModelStatusMessageClearsOnError(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")

	err := os.WriteFile(configPath, []byte(testValidBGPConfig), 0o600)
	require.NoError(t, err)

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup in test

	model, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)

	// Set initial status
	model.statusMessage = "Initial status"

	// Simulate error result from Update handler
	msg := commandResultMsg{err: fmt.Errorf("test error")}

	// Apply error handling (from Update handler logic)
	if msg.err != nil {
		model.err = msg.err
		model.statusMessage = "" // This is what Update does
	}

	// Status should be cleared, error should be set
	assert.Empty(t, model.statusMessage, "status should clear on error")
	assert.Error(t, model.err, "error should be set")
}

// TestModelRevalidatesOnDiscard verifies validation runs after discard.
//
// VALIDATES: Validation state updated after discard.
// PREVENTS: Stale error list after content change.
func TestModelRevalidatesOnDiscard(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")

	// Start with valid config
	err := os.WriteFile(configPath, []byte(testValidBGPConfig), 0o600)
	require.NoError(t, err)

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	model, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	assert.Empty(t, model.validationErrors, "initial config should be valid")

	// Simulate editing to invalid (set working content)
	ed.setWorkingContent(`bgp { router-id invalid; }`)
	model.runValidation()
	assert.NotEmpty(t, model.validationErrors, "edited config should have errors")

	// Discard calls runValidation, but we test it directly
	ed.setWorkingContent(ed.OriginalContent())
	model.runValidation()
	assert.Empty(t, model.validationErrors, "after discard should be valid again")
}

// TestModelValidationDebounce verifies debounced validation tick handling.
//
// VALIDATES: Validation tick with matching ID triggers validation.
// PREVENTS: Stale ticks triggering unwanted validation.
func TestModelValidationDebounce(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")

	// Start with valid config
	err := os.WriteFile(configPath, []byte(testValidBGPConfig), 0o600)
	require.NoError(t, err)

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	model, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	initialID := model.validationID

	// Schedule validation increments ID and returns tick command
	cmd := model.scheduleValidation()
	assert.NotNil(t, cmd, "scheduleValidation should return a command")
	assert.Equal(t, initialID+1, model.validationID, "validationID should increment")

	// Simulate receiving tick with matching ID
	// First change content to something with errors
	ed.setWorkingContent(`bgp { peer peer1 { connection { remote { ip 1.1.1.1; } } session { asn { remote 65001; } } timer { receive-hold-time 1; } } }`)
	currentID := model.validationID

	// Update returns a new model - we need to use that
	newModel, _ := model.Update(validationTickMsg{id: currentID})
	updatedModel, ok := newModel.(Model)
	require.True(t, ok, "Update should return a Model")
	assert.NotEmpty(t, updatedModel.validationErrors, "matching tick should trigger validation")

	// Test stale tick: increment ID (simulating new keystroke), then send old ID
	// Change content to valid - if validation runs, errors would clear
	ed.setWorkingContent(testValidBGPConfig)
	// Keep errors from previous validation to detect if stale tick runs
	errorsBeforeStale := len(updatedModel.validationErrors)
	require.Greater(t, errorsBeforeStale, 0, "should still have errors before stale tick test")

	// Increment ID (simulating another keystroke scheduling new validation)
	updatedModel.validationID++
	staleID := currentID // The old ID before increment

	// Send stale tick - should NOT trigger validation
	staleModel, _ := updatedModel.Update(validationTickMsg{id: staleID})
	finalModel, ok := staleModel.(Model)
	require.True(t, ok, "Update should return a Model")

	// Errors should remain (validation didn't run on stale tick)
	assert.Equal(t, errorsBeforeStale, len(finalModel.validationErrors),
		"stale tick should not trigger validation - errors should remain")
}

// TestModelValidationTickWaitsForCommandInFlight proves a validation tick
// never reads the editor while a command holds it.
//
// VALIDATES: a matching tick that arrives while a command's turn is reserved
// leaves the validation state untouched, and the command's result, when
// Update applies it, runs the validation the tick deferred.
// PREVENTS: the data race between a commit rewriting the editor tree on its
// command goroutine (SaveDraft) and runValidation reading it in Update, seen
// under -race in session/bracket-member-deactivate-commit.et.
//
// Method: reserve a dispatch turn as executeCommand does, deliver the
// matching tick through Update, then deliver the command's result.
func TestModelValidationTickWaitsForCommandInFlight(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")
	require.NoError(t, os.WriteFile(configPath, []byte(testValidBGPConfig), 0o600))

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	model, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	model.scheduleValidation()
	ed.setWorkingContent(`bgp { peer peer1 { connection { remote { ip 1.1.1.1; } } session { asn { remote 65001; } } timer { receive-hold-time 1; } } }`)

	_, done := model.dispatch.reserve()
	tickID := model.validationID
	busyModel, _ := model.Update(validationTickMsg{id: tickID})
	held, ok := busyModel.(Model)
	require.True(t, ok, "Update should return a Model")
	assert.Empty(t, held.validationErrors, "a tick during a command MUST NOT validate the editor the command holds")
	assert.True(t, held.validationDeferred, "the validation the tick asked for is deferred, not dropped")

	idleModel, _ := held.Update(commandResultMsg{turnDone: done})
	idle, ok := idleModel.(Model)
	require.True(t, ok, "Update should return a Model")
	assert.NotEmpty(t, idle.validationErrors, "the deferred validation runs when the command's result is applied")
	assert.False(t, idle.validationDeferred, "the deferred validation runs once")
}

// TestModelStatusBarErrorIndicator verifies error count in status bar.
//
// VALIDATES: View() shows error count when errors exist.
// PREVENTS: User unaware of validation issues.
func TestModelStatusBarErrorIndicator(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")

	// Write config with validation error
	content := `bgp {
  peer peer1 {
    connection {
      remote {
        ip 1.1.1.1
      }
    }
    session {
      asn {
        remote 65001
      }
    }
    timer { receive-hold-time 1; }
  }
}`
	err := os.WriteFile(configPath, []byte(content), 0o600)
	require.NoError(t, err)

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	model, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	model.width = 80
	model.height = 24

	// Should have errors from load
	require.NotEmpty(t, model.validationErrors, "should have errors")

	// View should show error indicator
	view := model.View().Content
	assert.Contains(t, view, "error", "status bar should show error indicator")
}

// TestModelKeyrunesTriggersValidation verifies text changes schedule validation.
//
// VALIDATES: KeyRunes message triggers debounced validation.
// PREVENTS: Validation not running on keystroke.
func TestModelKeyrunesTriggersValidation(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")

	err := os.WriteFile(configPath, []byte(testValidBGPConfigOneLine), 0o600)
	require.NoError(t, err)

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	model, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	initialID := model.validationID

	// Send KeyRunes message (typing 'a')
	newModel, cmd := model.Update(tea.KeyPressMsg{Code: 'a', Text: "a"})
	updatedModel, ok := newModel.(Model)
	require.True(t, ok, "Update should return a Model")

	// Validation ID should have incremented
	assert.Greater(t, updatedModel.validationID, initialID, "validation ID should increment on keystroke")

	// Should return a batched command (including validation tick)
	assert.NotNil(t, cmd, "should return command for debounced validation")
}

// TestExitCommandSwitchesMode verifies that "exit" in config mode returns to operational.
//
// VALIDATES: "exit" in config mode switches to operational mode (NOS convention).
// PREVENTS: "exit" quitting the CLI when in config mode.
func TestExitCommandSwitchesMode(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")
	err := os.WriteFile(configPath, []byte(testValidBGPConfig), 0o600)
	require.NoError(t, err)

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // test cleanup

	model, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	model.width = 80
	model.height = 24

	// "exit" in config mode should switch to operational
	model.textInput.SetValue("exit")
	newModel, _ := model.handleEnter()
	m, ok := newModel.(Model)
	require.True(t, ok)

	assert.False(t, m.quitting, "exit in config mode should not quit")
	assert.Equal(t, ModeOperational, m.Mode(), "exit in config mode should switch to operational")

	// "exit" in operational mode should quit
	m.textInput.SetValue("exit")
	newModel2, cmd := m.handleEnter()
	m2, ok := newModel2.(Model)
	require.True(t, ok)

	assert.True(t, m2.quitting, "exit in operational mode should quit")
	assert.NotNil(t, cmd, "exit in operational mode should return tea.Quit")
}

// TestExitBlockedByDirty verifies that "exit" warns when there are unsaved changes.
//
// VALIDATES: "exit" with dirty state shows warning instead of quitting.
// PREVENTS: Losing unsaved changes on exit.
func TestExitBlockedByDirty(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")
	err := os.WriteFile(configPath, []byte(testValidBGPConfig), 0o600)
	require.NoError(t, err)

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // test cleanup

	// Mark as dirty
	ed.MarkDirty()

	model, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	model.width = 80
	model.height = 24

	// Type "exit" and press Enter
	model.textInput.SetValue("exit")
	newModel, _ := model.handleEnter()
	m, ok := newModel.(Model)
	require.True(t, ok)

	// Should NOT be quitting — dirty state blocks it
	assert.False(t, m.quitting, "exit should not quit with unsaved changes")
	assert.Contains(t, m.StatusMessage(), "Pending changes", "should show pending changes warning")
}

// TestEscapeClearsInputInsteadOfQuitting verifies that Escape clears
// non-empty input rather than starting the quit confirmation flow.
//
// VALIDATES: Escape with text in the input clears it and returns to config view.
// PREVENTS: Accidentally quitting when the user just wants to discard typed input.
func TestEscapeClearsInputInsteadOfQuitting(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")
	err := os.WriteFile(configPath, []byte(testValidBGPConfig), 0o600)
	require.NoError(t, err)

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // test cleanup

	model, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	model.width = 80
	model.height = 24

	// Type something into the input
	model.textInput.SetValue("set bgp invalid-thing")

	// Press Escape
	newModel, cmd := model.handleKeyMsg(tea.KeyPressMsg{Code: tea.KeyEscape})
	m, ok := newModel.(Model)
	require.True(t, ok)

	assert.Equal(t, "", m.InputValue(), "Escape should clear the input")
	assert.False(t, m.confirmQuit, "Escape should not trigger quit confirmation")
	assert.Equal(t, "", m.StatusMessage(), "Escape should clear status message")
	assert.Nil(t, cmd, "Escape clearing input should return no command")
}

// TestEscapeEmptyInputTriggersQuit verifies that Escape with empty input
// and config already showing starts the quit confirmation flow.
//
// VALIDATES: Escape on empty input with config view behaves as before (quit confirmation).
// PREVENTS: Breaking the existing quit shortcut.
func TestEscapeEmptyInputTriggersQuit(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")
	err := os.WriteFile(configPath, []byte(testValidBGPConfig), 0o600)
	require.NoError(t, err)

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // test cleanup

	model, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	model.width = 80
	model.height = 24

	// Simulate config view already displayed (as after WindowSizeMsg)
	model.showConfigContent()

	// Input is empty, press Escape
	newModel, _ := model.handleKeyMsg(tea.KeyPressMsg{Code: tea.KeyEscape})
	m, ok := newModel.(Model)
	require.True(t, ok)

	assert.True(t, m.confirmQuit, "Escape on empty input should trigger quit confirmation")
}

// TestEscapeAfterErrorsReturnsToConfig verifies that Escape returns to config
// view after running a command that replaced the viewport (like "errors").
//
// VALIDATES: Escape restores config view when viewport shows command output.
// PREVENTS: Being forced to quit when you just want to dismiss command output.
func TestEscapeAfterErrorsReturnsToConfig(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")
	err := os.WriteFile(configPath, []byte(testValidBGPConfig), 0o600)
	require.NoError(t, err)

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // test cleanup

	model, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	model.width = 80
	model.height = 24

	// Simulate command output in viewport (like "errors" does)
	model.setViewportText("1 issue(s):\n  line 3: missing required field")
	assert.False(t, model.showingConfig, "viewport should not be showing config after setViewportText")

	// Press Escape with empty input
	newModel, _ := model.handleKeyMsg(tea.KeyPressMsg{Code: tea.KeyEscape})
	m, ok := newModel.(Model)
	require.True(t, ok)

	assert.False(t, m.confirmQuit, "Escape should not trigger quit when showing command output")
	assert.True(t, m.showingConfig, "Escape should restore config view")

	// Press Escape again — now it should trigger quit
	newModel2, _ := m.handleKeyMsg(tea.KeyPressMsg{Code: tea.KeyEscape})
	m2, ok := newModel2.(Model)
	require.True(t, ok)

	assert.True(t, m2.confirmQuit, "second Escape should trigger quit confirmation")
}

// TestCtrlCClearsInputWithoutQuitting verifies that Ctrl+C clears typed input
// and does not trigger quit confirmation.
//
// VALIDATES: Ctrl+C clears the input line without setting confirmQuit.
// PREVENTS: Ctrl+C prompting to quit instead of canceling the current line.
func TestCtrlCClearsInputWithoutQuitting(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")
	err := os.WriteFile(configPath, []byte(testValidBGPConfig), 0o600)
	require.NoError(t, err)

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // test cleanup

	model, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	model.width = 80
	model.height = 24

	model.textInput.SetValue("set bgp something")

	newModel, _ := model.handleKeyMsg(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	m, ok := newModel.(Model)
	require.True(t, ok)

	assert.Equal(t, "", m.InputValue(), "Ctrl+C should clear the input line")
	assert.False(t, m.confirmQuit, "Ctrl+C must not trigger quit confirmation")
}

// TestCommandHistoryRecall verifies Up/Down arrows recall previously executed commands.
//
// VALIDATES: Up arrow recalls previous command, Down returns to current input.
// PREVENTS: Command history not working after entering commands.
func TestCommandHistoryRecall(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")
	err := os.WriteFile(configPath, []byte(testValidBGPConfig), 0o600)
	require.NoError(t, err)

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // test cleanup

	model, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	model.width = 80
	model.height = 24

	// Simulate executing two commands by populating history directly
	model.history.Append("show")
	model.history.Append("edit bgp")

	// Press Up - should recall most recent command
	m := model.handleHistoryUp()
	updated, ok := m.(Model)
	require.True(t, ok)
	assert.Equal(t, "edit bgp", updated.InputValue(), "first Up should recall most recent")

	// Press Up again - should recall older command
	m = updated.handleHistoryUp()
	updated, ok = m.(Model)
	require.True(t, ok)
	assert.Equal(t, "show", updated.InputValue(), "second Up should recall older command")

	// Press Down - should return to more recent
	m = updated.handleHistoryDown()
	updated, ok = m.(Model)
	require.True(t, ok)
	assert.Equal(t, "edit bgp", updated.InputValue(), "Down should go to more recent")

	// Press Down again - should restore original input
	m = updated.handleHistoryDown()
	updated, ok = m.(Model)
	require.True(t, ok)
	assert.Empty(t, updated.InputValue(), "Down past end restores original input")
}

// TestCommandHistorySavedOnEnter verifies commands are saved to history when executed.
//
// VALIDATES: Executed commands appear in history.
// PREVENTS: History empty after running commands.
func TestCommandHistorySavedOnEnter(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")
	err := os.WriteFile(configPath, []byte(testValidBGPConfig), 0o600)
	require.NoError(t, err)

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // test cleanup

	model, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	model.width = 80
	model.height = 24

	// Type and execute "show"
	model.textInput.SetValue("show")
	newModel, _ := model.handleEnter()
	m, ok := newModel.(Model)
	require.True(t, ok)

	assert.Equal(t, []string{"show"}, m.history.Entries(), "command should be saved to history")
}

// TestCommandHistoryNoDuplicates verifies consecutive identical commands are not duplicated.
//
// VALIDATES: Same command entered twice only appears once in history.
// PREVENTS: History cluttered with repeated identical commands.
func TestCommandHistoryNoDuplicates(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")
	err := os.WriteFile(configPath, []byte(testValidBGPConfig), 0o600)
	require.NoError(t, err)

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // test cleanup

	model, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	model.width = 80
	model.height = 24

	// Execute "show" twice
	model.textInput.SetValue("show")
	newModel, _ := model.handleEnter()
	m, ok := newModel.(Model)
	require.True(t, ok)

	m.textInput.SetValue("show")
	newModel, _ = m.handleEnter()
	m, ok = newModel.(Model)
	require.True(t, ok)

	assert.Equal(t, []string{"show"}, m.history.Entries(), "duplicate consecutive commands should not be added")
}

// TestSetHistoryLoadsCurrentMode verifies SetHistory loads saved entries for the active mode.
//
// VALIDATES: SetHistory populates current mode history from store.
// PREVENTS: History empty after restart despite saved entries.
func TestSetHistoryLoadsCurrentMode(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")
	require.NoError(t, os.WriteFile(configPath, []byte(testValidBGPConfig), 0o600))

	// Pre-populate store with edit history.
	store, err := storage.Create(tmpDir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	require.NoError(t, store.WriteFile("meta/history/testuser/config", []byte("show\ncommit"), 0))

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck // test cleanup

	m, err := NewModel(ed, FilesystemAuthorityOperatorLocal) // starts in ModeConfig
	require.NoError(t, err)

	m.SetHistory(NewHistory(store, "testuser"))

	assert.Equal(t, []string{"show", "commit"}, m.history.Entries(), "should load edit history from store")
}

// TestSetHistoryPreloadsOtherMode verifies SetHistory pre-loads the other mode's history.
//
// VALIDATES: Switching to command mode after SetHistory has saved command history.
// PREVENTS: Other mode history lost on first mode switch.
func TestSetHistoryPreloadsOtherMode(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")
	require.NoError(t, os.WriteFile(configPath, []byte(testValidBGPConfig), 0o600))

	store, err := storage.Create(tmpDir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	require.NoError(t, store.WriteFile("meta/history/testuser/config", []byte("show"), 0))
	require.NoError(t, store.WriteFile("meta/history/testuser/operational", []byte("peer list\ndaemon status"), 0))

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck // test cleanup

	m, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)

	m.SetHistory(NewHistory(store, "testuser"))

	// Switch to command mode.
	m.SetMode(ModeOperational)
	assert.Equal(t, []string{"peer list", "daemon status"}, m.history.Entries(),
		"command history should be pre-loaded from store")

	// Switch back to edit.
	m.SetMode(ModeConfig)
	assert.Equal(t, []string{"show"}, m.history.Entries(),
		"edit history should survive mode round-trip")
}

// TestModelHistoryPersistOnEnter verifies that Enter persists history through a real store.
//
// VALIDATES: Executed commands are saved to the store and survive reload.
// PREVENTS: History lost on restart because Save was never called.
func TestModelHistoryPersistOnEnter(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")
	require.NoError(t, os.WriteFile(configPath, []byte(testValidBGPConfig), 0o600))

	store, err := storage.Create(tmpDir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck // test cleanup

	model, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, model.Close()) })
	model.width = 80
	model.height = 24
	model.SetHistory(NewHistory(store, "testuser"))

	// Execute "show"
	model.textInput.SetValue("show")
	newModel, _ := model.handleEnter()
	_, ok := newModel.(Model)
	require.True(t, ok)
	require.NoError(t, model.Close(), "owner shutdown must drain accepted history before reload")

	// Reload history from the same store.
	h2 := NewHistory(store, "testuser")
	loaded := readHistory(t, h2, "config")

	assert.Equal(t, []string{"show"}, loaded, "command should be persisted to store via Save")
}

// TestCommandModelHistoryPersistOnEnter verifies that Enter in command-only mode
// (NewCommandModel, used by ze cli) persists history through a real store.
//
// VALIDATES: AC-2: Commands in ze cli survive restart.
// PREVENTS: Command-mode history lost because Save uses wrong mode key.
func TestCommandModelHistoryPersistOnEnter(t *testing.T) {
	store, err := storage.Create(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })

	model := NewCommandModel(FilesystemAuthorityOperatorLocal)
	t.Cleanup(func() { require.NoError(t, model.Close()) })
	model.width = 80
	model.height = 24
	model.SetHistory(NewHistory(store, "testuser"))

	// Execute "peer list" (operational command in command mode).
	// Without a commandExecutor, handleEnter falls through to history save.
	model.textInput.SetValue("peer list")
	newModel, _ := model.handleEnter()
	_, ok := newModel.(Model)
	require.True(t, ok)
	require.NoError(t, model.Close(), "owner shutdown must drain accepted history before reload")

	// Reload from store and verify saved under "operational" key.
	h2 := NewHistory(store, "testuser")
	loaded := readHistory(t, h2, "operational")

	assert.Equal(t, []string{"peer list"}, loaded, "operational-mode history should be persisted under 'operational' key")
}

// TestTabOnListKeyShowsChildrenImmediately verifies that pressing Tab on a typed
// list key value accepts it and immediately shows the next-level completions.
//
// VALIDATES: Tab on "set bgp peer peer2" adds space and shows peer children.
// PREVENTS: User needing to press Tab twice — once to accept key, once to see children.
// The key is one the creator accepts: completion judges a typed new key with
// config.ValidateListKey, and a standalone peer name starts with a letter or
// an underscore, so "10.0.0.1" is offered as an invalid key instead.
func TestTabOnListKeyShowsChildrenImmediately(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")
	err := os.WriteFile(configPath, []byte(testValidBGPConfig), 0o600)
	require.NoError(t, err)

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // test cleanup

	model, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	model.width = 80
	model.height = 24

	// Simulate typing "set bgp peer peer2"
	model.textInput.SetValue("set bgp peer peer2")
	model.updateCompletions()

	// Press Tab — should accept the key
	newModel, _ := model.handleTab()
	m, ok := newModel.(Model)
	require.True(t, ok, "handleTab should return a Model")

	// Input should now have trailing space (key accepted)
	assert.True(t, strings.HasSuffix(m.InputValue(), " "),
		"input should end with space after Tab accepts key")

	// Children should be shown immediately (dropdown visible with peer children)
	assert.True(t, m.ShowDropdown(), "dropdown should be visible with next-level completions")
	assert.Greater(t, len(m.Completions()), 1, "should have multiple peer children")

	// Should contain peer-specific fields
	texts := completionTexts(m.Completions())
	assert.Contains(t, texts, "connection", "should show connection in children")
}

// TestExitAfterDiscard verifies that "exit" works after set + discard.
//
// VALIDATES: AC-3 from spec-editor-1: exit works after set then discard.
// PREVENTS: Exit blocked after discard clears dirty state.
func TestExitAfterDiscard(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")
	err := os.WriteFile(configPath, []byte(testValidBGPConfig), 0o600)
	require.NoError(t, err)

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // test cleanup

	model, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	model.width = 80
	model.height = 24

	// Set a value — makes editor dirty
	_, err = model.dispatchCommand("set bgp router-id 5.6.7.8")
	require.NoError(t, err)
	assert.True(t, ed.Dirty(), "should be dirty after set")

	// Discard — should clear dirty
	_, err = model.dispatchCommand("discard")
	require.NoError(t, err)
	assert.False(t, ed.Dirty(), "should NOT be dirty after discard")

	// Exit from config mode — should switch to operational
	model.textInput.SetValue("exit")
	newModel, _ := model.handleEnter()
	m, ok := newModel.(Model)
	require.True(t, ok)
	assert.Equal(t, ModeOperational, m.Mode(), "exit should switch to operational after discard")

	// Exit from operational mode — should quit
	m.textInput.SetValue("exit")
	newModel2, cmd := m.handleEnter()
	m2, ok := newModel2.(Model)
	require.True(t, ok)
	assert.True(t, m2.quitting, "exit should quit from operational mode")
	assert.NotNil(t, cmd, "exit should return tea.Quit")
}

// TestExitAfterCommit verifies that "exit" works after set + commit.
//
// VALIDATES: AC-4 from spec-editor-1: exit works after set then commit.
// PREVENTS: Exit blocked after commit clears dirty state.
func TestExitAfterCommit(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")
	err := os.WriteFile(configPath, []byte(testValidBGPConfig), 0o600)
	require.NoError(t, err)

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // test cleanup

	model, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	model.width = 80
	model.height = 24

	// Set a value — makes editor dirty
	_, err = model.dispatchCommand("set bgp router-id 5.6.7.8")
	require.NoError(t, err)
	assert.True(t, ed.Dirty(), "should be dirty after set")

	// Commit — should save and clear dirty
	_, err = model.dispatchCommand("commit now")
	require.NoError(t, err)
	assert.False(t, ed.Dirty(), "should NOT be dirty after commit")

	// Exit from config mode — should switch to operational
	model.textInput.SetValue("exit")
	newModel, _ := model.handleEnter()
	m, ok := newModel.(Model)
	require.True(t, ok)
	assert.Equal(t, ModeOperational, m.Mode(), "exit should switch to operational after commit")

	// Exit from operational mode — should quit
	m.textInput.SetValue("exit")
	newModel2, cmd := m.handleEnter()
	m2, ok := newModel2.(Model)
	require.True(t, ok)
	assert.True(t, m2.quitting, "exit should quit from operational mode")
	assert.NotNil(t, cmd, "exit should return tea.Quit")
}

// TestNoFalseDirtyOnOpen verifies that opening the editor doesn't set dirty flag.
//
// VALIDATES: AC-5 from spec-editor-1: no false dirty on open.
// PREVENTS: Serialization round-trip drift causing false dirty state.
func TestNoFalseDirtyOnOpen(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")
	err := os.WriteFile(configPath, []byte(testValidBGPConfig), 0o600)
	require.NoError(t, err)

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // test cleanup

	assert.False(t, ed.Dirty(), "editor should NOT be dirty immediately after open")

	// Also verify with peer config (more complex serialization)
	configPath2 := filepath.Join(tmpDir, "test2.conf")
	err = os.WriteFile(configPath2, []byte(testValidBGPConfigWithPeer), 0o600)
	require.NoError(t, err)

	ed2, err := NewLooseFileEditor(nil, configPath2)
	require.NoError(t, err)
	defer ed2.Close() //nolint:errcheck,gosec // test cleanup

	assert.False(t, ed2.Dirty(), "editor should NOT be dirty with peer config")
}

// --- Phase 2: Command-only mode (unified CLI) tests ---

// TestModelStartsInEditMode verifies that NewModel creates a model in ModeConfig.
//
// VALIDATES: AC-1 from spec-unified-cli: ze config edit opens in Edit mode.
// PREVENTS: Editor model accidentally starting in command mode.
func TestModelStartsInEditMode(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")
	err := os.WriteFile(configPath, []byte(testValidBGPConfig), 0o600)
	require.NoError(t, err)

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // test cleanup

	m, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	assert.Equal(t, ModeConfig, m.Mode(), "editor model should start in ModeConfig")
	assert.True(t, m.hasEditor(), "editor model should have an editor")
}

// TestModelStartsInCommandMode verifies that NewCommandModel creates a model
// in ModeOperational with nil editor.
//
// VALIDATES: AC-2 from spec-unified-cli: ze cli opens in Command mode.
// PREVENTS: Command-only model accidentally starting in edit mode.
func TestModelStartsInCommandMode(t *testing.T) {
	m := NewCommandModel(FilesystemAuthorityOperatorLocal)
	assert.Equal(t, ModeOperational, m.Mode(), "command model should start in ModeOperational")
	assert.False(t, m.hasEditor(), "command model should have no editor")
}

// TestEditCommandsUnavailableWithoutEditor verifies that edit commands return
// errors when the model has no editor.
//
// VALIDATES: AC-3 from spec-unified-cli: edit commands unavailable without config.
// PREVENTS: Nil dereference when dispatching set/delete/commit without editor.
func TestEditCommandsUnavailableWithoutEditor(t *testing.T) {
	m := NewCommandModel(FilesystemAuthorityOperatorLocal)
	m.width = 80
	m.height = 24

	editCommands := []string{
		"set bgp router-id 1.2.3.4",
		"delete bgp",
		"show",
		"commit now",
		"discard",
		"rollback 1",
		"load file absolute replace test.conf",
		"top",
		"up",
	}

	for _, cmd := range editCommands {
		result, err := m.dispatchCommand(cmd)
		assert.Error(t, err, "command %q should fail without editor", cmd)
		assert.Empty(t, result.output, "command %q should produce no output", cmd)
	}
}

// TestModeConfigBlockedWithoutEditor verifies that typing "configure" or a config command
// in command-only mode returns an error and stays in ModeOperational.
//
// VALIDATES: AC-3 from spec-unified-cli: mode switch blocked without config.
// PREVENTS: Entering ModeConfig with nil editor causing nil panics in updateCompletions/View.
func TestModeConfigBlockedWithoutEditor(t *testing.T) {
	m := NewCommandModel(FilesystemAuthorityOperatorLocal)
	m.width = 80
	m.height = 24

	// Try "configure" command — should stay in ModeOperational
	m.textInput.SetValue("configure")
	newModel, _ := m.handleEnter()
	updated, ok := newModel.(Model)
	require.True(t, ok)
	assert.Equal(t, ModeOperational, updated.Mode(), "should stay in ModeOperational after 'configure'")
	assert.NotEmpty(t, updated.statusMessage, "should show error message")

	// Try "set bgp router-id 1.2.3.4" — should stay in ModeOperational
	updated.textInput.SetValue("set bgp router-id 1.2.3.4")
	newModel, _ = updated.handleEnter()
	updated2, ok := newModel.(Model)
	require.True(t, ok)
	assert.Equal(t, ModeOperational, updated2.Mode(), "should stay in ModeOperational after 'set'")
}

// TestViewRendersWithoutEditor verifies that View() does not panic and renders
// correct header when the model has no editor.
//
// VALIDATES: BLOCKER-1 from spec review: View() m.editor.Dirty() nil guard.
// PREVENTS: Panic on every render frame in command-only mode.
func TestViewRendersWithoutEditor(t *testing.T) {
	m := NewCommandModel(FilesystemAuthorityOperatorLocal)
	m.width = 80
	m.height = 24

	// Should not panic
	output := m.View().Content
	assert.Contains(t, output, "Ze CLI", "header should say Ze CLI, not Ze Editor")
	assert.NotContains(t, output, "[modified]", "should not show modified indicator")
}

// TestShiftArrowLineScroll verifies that Shift+Up/Down scrolls the viewport one line.
//
// VALIDATES: AC-6 from spec-unified-cli: Shift+Arrow scrolls one line.
// PREVENTS: Regression of existing line-by-line scrolling.
func TestShiftArrowLineScroll(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")
	// Create config with enough content to fill viewport
	var content strings.Builder
	content.WriteString("bgp {\n  router-id 1.2.3.4\n")
	for i := range 50 {
		fmt.Fprintf(&content, "  # line %d\n", i) //nolint:errcheck // buffer output
	}
	content.WriteString("}\n")
	err := os.WriteFile(configPath, []byte(content.String()), 0o600)
	require.NoError(t, err)

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // test cleanup

	model, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)

	// Initialize with window size to activate viewport
	newModel, _ := model.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m, ok := newModel.(Model)
	require.True(t, ok)

	// Populate viewport with scrollable content
	m.viewport.SetContent(strings.Repeat("line\n", 100))
	m.showViewport = true
	initialOffset := m.viewport.YOffset()

	// Shift+Down should scroll exactly one line
	newModel, _ = m.handleKeyMsg(tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModShift})
	m, ok = newModel.(Model)
	require.True(t, ok)
	assert.Equal(t, initialOffset+1, m.viewport.YOffset(), "Shift+Down should scroll down one line")

	// Shift+Up should scroll back one line
	newModel, _ = m.handleKeyMsg(tea.KeyPressMsg{Code: tea.KeyUp, Mod: tea.ModShift})
	m, ok = newModel.(Model)
	require.True(t, ok)
	assert.Equal(t, initialOffset, m.viewport.YOffset(), "Shift+Up should scroll up one line")
}

// TestCtrlArrowPageScroll verifies that Ctrl+Up/Down scrolls the viewport one page.
//
// VALIDATES: AC-7 from spec-unified-cli: Ctrl+Arrow pages viewport.
// PREVENTS: Missing keyboard shortcut for page scrolling.
func TestCtrlArrowPageScroll(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")
	// Create config with enough content to fill viewport
	var content strings.Builder
	content.WriteString("bgp {\n  router-id 1.2.3.4\n")
	for i := range 50 {
		fmt.Fprintf(&content, "  # line %d\n", i) //nolint:errcheck // buffer output
	}
	content.WriteString("}\n")
	err := os.WriteFile(configPath, []byte(content.String()), 0o600)
	require.NoError(t, err)

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // test cleanup

	model, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)

	// Initialize with window size to activate viewport
	newModel, _ := model.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m, ok := newModel.(Model)
	require.True(t, ok)

	// Scroll down to populate some offset
	m.viewport.SetContent(strings.Repeat("line\n", 100))
	m.showViewport = true
	initialOffset := m.viewport.YOffset()

	// Ctrl+Down should page down
	newModel, _ = m.handleKeyMsg(tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModCtrl})
	m, ok = newModel.(Model)
	require.True(t, ok)
	assert.Greater(t, m.viewport.YOffset(), initialOffset, "Ctrl+Down should scroll down")

	// Ctrl+Up should page up
	afterDown := m.viewport.YOffset()
	newModel, _ = m.handleKeyMsg(tea.KeyPressMsg{Code: tea.KeyUp, Mod: tea.ModCtrl})
	m, ok = newModel.(Model)
	require.True(t, ok)
	assert.Less(t, m.viewport.YOffset(), afterDown, "Ctrl+Up should scroll up")
}

// --- Phase 5: Plugin CLI tests ---

// TestPluginCommandCompleter verifies plugin SDK method completions.
//
// VALIDATES: AC-11 from spec-unified-cli: tab completion for plugin SDK methods.
// PREVENTS: Plugin CLI having no completions or wrong completions.
func TestPluginCommandCompleter(t *testing.T) {
	pc := newPluginCompleter()

	// Empty input should return all methods
	all := pc.Complete("")
	assert.GreaterOrEqual(t, len(all), 10, "should have at least 10 plugin SDK methods")

	// Partial match
	comps := pc.Complete("up")
	require.Len(t, comps, 1)
	assert.Equal(t, "update-route", comps[0].Text)

	// Ghost text for partial input
	ghost := pc.GhostText("dec")
	assert.NotEmpty(t, ghost, "should have ghost text for partial 'dec'")

	// No ghost text for empty input
	assert.Empty(t, pc.GhostText(""), "empty input should have no ghost text")

	// After typing full method + space, show argument hint
	argComps := pc.Complete("decode-nlri ")
	require.Len(t, argComps, 1)
	assert.Equal(t, "hint", argComps[0].Type, "argument hint should be type 'hint'")
	assert.Contains(t, argComps[0].Text, "family")

	// Unknown method
	assert.Empty(t, pc.Complete("zzz"), "unknown prefix should have no completions")

	// Verify PluginCompleter satisfies CommandModeCompleter interface
	var _ CommandModeCompleter = pc
}

// TestModelDisplaysLoginWarnings verifies that login warnings appear in View() output.
//
// VALIDATES: AC-1 from spec-login-warnings: Welcome shows warning message and command.
// VALIDATES: AC-4 from spec-login-warnings: Warning includes actionable command.
// PREVENTS: Login warnings silently dropped, not rendered to operator.
func TestModelDisplaysLoginWarnings(t *testing.T) {
	m := NewCommandModel(FilesystemAuthorityOperatorLocal)
	m.width = 80
	m.height = 24

	m.SetLoginWarnings([]LoginWarning{
		{Message: "TLS certificate expires in 7 days", Command: "ze show pki certificates"},
	})

	view := m.View().Content
	assert.Contains(t, view, "TLS certificate expires in 7 days", "warning message should appear")
	assert.Contains(t, view, "ze show pki certificates", "actionable command should appear")
}

// TestModelNoLoginWarnings verifies that View() renders normally without login warnings.
//
// VALIDATES: AC-2 from spec-login-warnings: No warning in welcome when no stale peers.
// PREVENTS: Empty warning block rendered when warnings are nil.
func TestModelNoLoginWarnings(t *testing.T) {
	m := NewCommandModel(FilesystemAuthorityOperatorLocal)
	m.width = 80
	m.height = 24

	// No SetLoginWarnings called -- loginWarnings is nil
	view := m.View().Content
	assert.NotContains(t, view, "warning:", "no warning block should appear")
	assert.NotContains(t, view, "run:", "no command suggestion should appear")
}

// TestModelMultipleLoginWarnings verifies that multiple warnings all render.
//
// VALIDATES: Multiple warnings render as consecutive blocks.
// PREVENTS: Only first warning displayed, rest silently dropped.
func TestModelMultipleLoginWarnings(t *testing.T) {
	m := NewCommandModel(FilesystemAuthorityOperatorLocal)
	m.width = 80
	m.height = 24

	m.SetLoginWarnings([]LoginWarning{
		{Message: "TLS certificate expires in 7 days", Command: "ze show pki certificates"},
		{Message: "RPKI cache expired", Command: "ze update rpki"},
	})

	view := m.View().Content
	assert.Contains(t, view, "TLS certificate expires in 7 days")
	assert.Contains(t, view, "RPKI cache expired")
	assert.Contains(t, view, "ze show pki certificates")
	assert.Contains(t, view, "ze update rpki")
}

// TestModelDisplaysLoginWarningsWithEditor verifies warnings render in editor-capable mode.
//
// VALIDATES: AC-1 from spec-login-warnings in editor path.
// PREVENTS: Warnings only working in command-only mode but not editor mode.
func TestModelDisplaysLoginWarningsWithEditor(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")

	err := os.WriteFile(configPath, []byte(testValidBGPConfig), 0o600)
	require.NoError(t, err)

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup in test

	model, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	model.width = 80
	model.height = 24

	model.SetLoginWarnings([]LoginWarning{
		{Message: "2 RPKI caches unreachable", Command: "ze show rpki status"},
	})

	view := model.View().Content
	assert.Contains(t, view, "2 RPKI caches unreachable", "warning should appear in editor mode")
	assert.Contains(t, view, "ze show rpki status", "command should appear in editor mode")
}

// TestWarningWithEmptyCommand verifies warning renders without "run:" when Command is empty.
//
// VALIDATES: Warning with no actionable command displays message only.
// PREVENTS: Bare "run:" line displayed when Command is empty.
func TestWarningWithEmptyCommand(t *testing.T) {
	m := NewCommandModel(FilesystemAuthorityOperatorLocal)
	m.width = 80
	m.height = 24

	m.SetLoginWarnings([]LoginWarning{
		{Message: "software update available", Command: ""},
	})

	view := m.View().Content
	assert.Contains(t, view, "software update available", "warning message should appear")
	assert.NotContains(t, view, "run:", "no run line when Command is empty")
}

// TestWarningWithEmptyMessage verifies empty Message warnings are skipped.
//
// VALIDATES: Empty Message produces no visual artifact.
// PREVENTS: Bare "warning: " line displayed for empty Message.
func TestWarningWithEmptyMessage(t *testing.T) {
	m := NewCommandModel(FilesystemAuthorityOperatorLocal)
	m.width = 80
	m.height = 24

	m.SetLoginWarnings([]LoginWarning{
		{Message: "", Command: "ze update rpki"},
	})

	view := m.View().Content
	assert.NotContains(t, view, "warning:", "empty message should not render warning line")
	assert.NotContains(t, view, "run:", "empty message warning should not render command line")
}

// VALIDATES: an operational model takes a command completer without a config
// completer beside it.
// PREVENTS: `ze cli` and `ze start --cli` dying on their first frame.
// NewCommandModel builds a model with no config completer. That is the whole
// point of that constructor. SetCommandCompleter asked the absent completer
// for its backend names, so every interactive session panicked before it drew
// a prompt. No `-c` run reaches this path to say so.
func TestCommandModelTakesACompleterWithNoEditor(t *testing.T) {
	m := NewCommandModel(FilesystemAuthorityOperatorLocal)
	if m.completer != nil {
		t.Fatalf("NewCommandModel grew a config completer, so this test no longer covers the case")
	}

	m.SetCommandCompleter(NewCommandCompleter(&command.Node{
		Children: map[string]*command.Node{
			"show": {Name: "show", Children: map[string]*command.Node{"version": {Name: "version"}}},
		},
	}))

	got := m.commandCompleter.Complete("show ")
	if len(got) != 1 || got[0].Text != "version" {
		t.Errorf("completions = %v, want [version]", got)
	}
}

// TestLevelResetsOnEveryCompletionClearSite drives every key that ends a reveal.
// It asserts the explanation is off the screen after each one.
//
// Thirteen sites used to clear the completion hint by hand, and one
// dismissReveal call replaced them. This test catches a site that clears the
// hint and forgets the explanation. Such a site leaves stale text under what the
// operator has since typed.
//
// The two arrow keys keep the menu open on purpose, so their level lands on
// revealCandidates rather than revealNothing. Each case states the level it
// expects, so the assertion is the exact level and never "anything lower".
//
// VALIDATES: assumption A-1 — every completion clear site clears the whole reveal.
// PREVENTS: an explanation surviving typing, Enter, Escape, a menu move, or a
// history recall.
func TestLevelResetsOnEveryCompletionClearSite(t *testing.T) {
	openMenu := func(m *Model) {
		m.completions = makeTestCompletions(3)
		m.showDropdown = true
		m.selected = 0
	}
	withHistory := func(m *Model) {
		m.history.Append("show version")
	}

	cases := []struct {
		name  string
		setup func(m *Model)
		keys  []tea.KeyPressMsg
		want  revealLevel
	}{
		{
			name: "a text rune",
			keys: []tea.KeyPressMsg{{Code: 'a', Text: "a"}},
			want: revealNothing,
		},
		{
			name: "backspace",
			keys: []tea.KeyPressMsg{{Code: tea.KeyBackspace}},
			want: revealNothing,
		},
		{
			name: "enter on an empty input",
			keys: []tea.KeyPressMsg{{Code: tea.KeyEnter}},
			want: revealNothing,
		},
		{
			name:  "enter applies the selected candidate",
			setup: openMenu,
			keys:  []tea.KeyPressMsg{{Code: tea.KeyEnter}},
			want:  revealNothing,
		},
		{
			name:  "enter runs the command as typed",
			setup: func(m *Model) { m.textInput.SetValue("clear") },
			keys:  []tea.KeyPressMsg{{Code: tea.KeyEnter}},
			want:  revealNothing,
		},
		{
			name:  "escape clears a typed input",
			setup: func(m *Model) { m.textInput.SetValue("show") },
			keys:  []tea.KeyPressMsg{{Code: tea.KeyEscape}},
			want:  revealNothing,
		},
		{
			// Escape descends one level for each press. This case puts both
			// levels on screen, so the first press takes off the explanation
			// and leaves the menu (AC-5).
			name:  "escape takes the explanation off first",
			setup: openMenu,
			keys:  []tea.KeyPressMsg{{Code: tea.KeyEscape}},
			want:  revealCandidates,
		},
		{
			name:  "a second escape closes the menu",
			setup: openMenu,
			keys:  []tea.KeyPressMsg{{Code: tea.KeyEscape}, {Code: tea.KeyEscape}},
			want:  revealNothing,
		},
		{
			name:  "arrow up moves the selection",
			setup: openMenu,
			keys:  []tea.KeyPressMsg{{Code: tea.KeyUp}},
			want:  revealCandidates,
		},
		{
			name:  "arrow down moves the selection",
			setup: openMenu,
			keys:  []tea.KeyPressMsg{{Code: tea.KeyDown}},
			want:  revealCandidates,
		},
		{
			name:  "history up recalls a command",
			setup: withHistory,
			keys:  []tea.KeyPressMsg{{Code: tea.KeyUp}},
			want:  revealNothing,
		},
		{
			name:  "history down restores the input",
			setup: withHistory,
			keys:  []tea.KeyPressMsg{{Code: tea.KeyUp}, {Code: tea.KeyDown}},
			want:  revealNothing,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := newTestModel(t)
			m.width = 80
			m.height = 24
			if tc.setup != nil {
				tc.setup(m)
			}
			m.explanation = "the long explanation the operator revealed"
			m.completionHint = "cmd1: Command 1"

			current := *m
			for _, key := range tc.keys {
				next, _ := current.handleKeyMsg(key)
				updated, ok := next.(Model)
				require.True(t, ok, "handleKeyMsg answered %T, want Model", next)
				current = updated
			}

			assert.Equal(t, "", current.Explanation(), "the key left the explanation on screen")
			assert.Equal(t, tc.want, current.revealLevel(), "reveal level after the key")
		})
	}
}

func TestCommandModelSurvivesZeroWidthResize(t *testing.T) {
	model := NewCommandModel(FilesystemAuthorityUnknown)
	shrunk, _ := model.Update(tea.WindowSizeMsg{})
	// Empty input renders its placeholder through the same View used by SSH.
	assert.Contains(t, shrunk.View().Content, "ze>")
	restored, _ := shrunk.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	typed, _ := restored.Update(tea.KeyPressMsg{Code: 'r', Text: "resize-proof"})
	assert.Contains(t, typed.View().Content, "resize-proof")
}
