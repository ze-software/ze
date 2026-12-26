// Design: docs/architecture/api/commands.md — path arguments and stdin on the daemon route

package dispatch

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestFlagRefusalNamesTheLocalCommand proves the dispatcher's refusal of a
// flag is an operator error whose fix is a command that answers the operator.
//
// Goal: a flag sent to a command that also has a local-data handler is
// refused with the local `ze` command to run as its fix; a flag sent to a
// daemon-only command, which takes no flag, is refused with the command's help
// as its fix, never with a local command no registry holds.
// Method: flagRefusal over `show plugin list`, which the plugin host
// registers as local data, and over a path no local registry holds.
//
// VALIDATES: ai/rules/user-facing-errors.md, the problem, why and fix of a
// refusal; the cut between client flags and daemon grammar
// (docs/architecture/cli/command-namespacing.md, "Which register a token
// belongs to").
// PREVENTS: a flag refusal that names no command to run.
func TestFlagRefusalNamesTheLocalCommand(t *testing.T) {
	refusal := FlagRefusal("show plugin list", "--all", "show plugin list --all")
	assert.Equal(t, `unexpected flag "--all"`, refusal.Problem())
	assert.Equal(t, "flags are interpreted by the client, not the daemon; "+
		"the ze command reads its flags on the host that holds what it reads", refusal.Why())
	assert.Equal(t, "ze show plugin list --all", refusal.Fix())

	refusal = FlagRefusal("show no-such-local", "-u", "show no-such-local -u")
	assert.Equal(t, `unexpected flag "-u"`, refusal.Problem())
	assert.Equal(t, "flags are interpreted by the client, not the daemon; "+
		"show no-such-local takes no flag, and its help lists what it takes", refusal.Why())
	assert.Equal(t, `show command help "show no-such-local"`, refusal.Fix())
	assert.NotContains(t, refusal.Error(), "ze show", "a daemon-only command named a local command")
}

// TestDispatchFlagRefusalFixLeavesThePipeChain proves the dispatcher builds
// the local command's fix from the command part of the line: a pipe chain
// typed after it stays out of the fix, because a shell would take its `|` as
// a shell pipe, and the handler never runs.
//
// VALIDATES: ai/rules/user-facing-errors.md, a fix the operator can paste.
// PREVENTS: `ze show plugin list --all | json` offered as the command to run.
func TestDispatchFlagRefusalFixLeavesThePipeChain(t *testing.T) {
	d := NewDispatcher()
	ran := false
	require.NoError(t, d.Register("show plugin list",
		func(_ *CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
			ran = true
			return &plugin.Response{Status: plugin.StatusDone}, nil
		}, "List plugins"))

	resp, err := d.Dispatch(nil, "show plugin list --all | json")
	refusal, operatorError := errors.AsType[*opererr.Error](err)
	require.True(t, operatorError, "Dispatch answered %v, not an operator error", err)
	assert.Equal(t, `unexpected flag "--all"`, refusal.Problem())
	assert.Equal(t, "ze show plugin list --all", refusal.Fix())
	require.NotNil(t, resp)
	assert.Equal(t, refusal.Error(), resp.Error)
	assert.False(t, ran, "the handler ran for a line holding a flag")
}
