package server

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestCommandHelpUnknownNameAnswersAnOperatorError drives the real dispatcher,
// loaded from the real YANG tree and the registered handlers, with a name
// neither command registry holds.
//
// VALIDATES: the refusal is an operator error. It names what the operator
// typed, says why no help came back, and ends with a fix line holding a command
// this same dispatcher runs, the one that lists the names the help accepts
// (ai/rules/user-facing-errors.md).
// PREVENTS: the bare "unknown command: <name>" answer, which left the operator
// with no reason and no next step on every surface that shows it.
func TestCommandHelpUnknownNameAnswersAnOperatorError(t *testing.T) {
	loader, err := yang.DefaultLoader()
	require.NoError(t, err, "load YANG")

	d := dispatch.NewDispatcher()
	if err := dispatch.LoadBuiltinsWithAliases(d, dispatch.AllBuiltinRPCs(), yang.WireMethodToPaths(loader), yang.PathToDescription(loader),
		yang.PathToHelp(loader), yang.PathToArgDefs(loader), yang.BuildCommandTree(loader)); err != nil {
		t.Fatal(err)
	}
	ctx := &dispatch.CommandContext{Server: &Server{dispatcher: d}}

	resp, err := d.Dispatch(ctx, `system command help name "no such command"`)
	require.Error(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)

	refusal, isOperatorError := errors.AsType[*opererr.Error](err)
	require.True(t, isOperatorError, "the refusal is an operator error, got %T: %v", err, err)
	assert.Equal(t, "unknown command: no such command", refusal.Problem(),
		"the first line names what the operator typed")
	assert.NotEmpty(t, refusal.Why(), "the refusal says why no help came back")
	assert.Equal(t, refusal.Error(), resp.Error, "every surface prints the whole operator error")

	lines := strings.Split(resp.Error, "\n")
	require.Len(t, lines, 3, "problem, why and fix, one per line: %q", resp.Error)
	assert.Equal(t, "fix: "+refusal.Fix(), lines[2], "the fix is the last line, alone")

	// The fix line is only a fix when the command it names runs. Dispatch it
	// through the dispatcher that refused the name.
	listed, err := d.Dispatch(ctx, refusal.Fix())
	require.NoError(t, err, "the fix command %q must run", refusal.Fix())
	require.NotNil(t, listed)
	assert.Equal(t, plugin.StatusDone, listed.Status, "answer: %s", listed.Error)
}
