package bmp

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: `show bmp` is the one BMP proxy RPC, and the four retired
// subcommand RPCs (`show bmp sessions|peers|collectors|rib`) are gone.
// PREVENTS: a retired wire method surviving beside the bare subject.
func TestShowBMPRPCRegistration(t *testing.T) {
	var found []string
	for _, reg := range plugindispatch.AllBuiltinRPCs() {
		if strings.HasPrefix(reg.WireMethod, "ze-bgp:show-bmp") {
			found = append(found, reg.WireMethod)
		}
	}
	assert.Equal(t, []string{wireShowBMP}, found, "show bmp is the only BMP proxy RPC")
}

// VALIDATES: the `show bmp` RPC forwards to the plugin command of the same path.
func TestShowBMPPluginCommands(t *testing.T) {
	var matched bool
	for _, reg := range plugindispatch.AllBuiltinRPCs() {
		if reg.WireMethod != wireShowBMP {
			continue
		}
		matched = true
		assert.Equal(t, "show bmp", reg.PluginCommand, "wrong PluginCommand for %s", reg.WireMethod)
	}
	assert.True(t, matched, "missing RPC: %s", wireShowBMP)
}

// VALIDATES: the `show bmp` proxy handler is registered with a handler.
func TestShowBMPHandlersNonNil(t *testing.T) {
	for _, reg := range plugindispatch.AllBuiltinRPCs() {
		if reg.WireMethod == wireShowBMP {
			assert.NotNil(t, reg.Handler, "handler %s must not be nil", reg.WireMethod)
		}
	}
	assert.NotNil(t, forwardShowBMP, "handler show bmp must not be nil")
}

// registerBMPPipesForTest registers the pipe operations and branch aliases
// `show bmp` declares (pipeDecls) as Stage 1 registers them for the running
// plugin (registerPluginPipes in plugin/server/startup.go), and records the
// command path, so CanonicalLine judges the words after `show bmp` against the
// plugin's own declarations.
func registerBMPPipesForTest(t *testing.T) {
	t.Helper()
	const owner = "test-bmp-dispatch"
	var operations []command.PluginPipeFilter
	var aliases []command.PluginAlias
	for _, decl := range pipeDecls() {
		if decl.Argument == "" {
			aliases = append(aliases, command.PluginAlias{
				Command: decl.Command,
				Alias:   command.Alias{Name: decl.Name, Description: decl.Description, Expansion: decl.Expansion},
			})
			continue
		}
		argument, known := command.PipeArgKindNamed(decl.Argument)
		require.True(t, known, "pipe %q states argument %q, outside the vocabulary", decl.Name, decl.Argument)
		operations = append(operations, command.PluginPipeFilter{
			Command: decl.Command,
			Filter:  command.PipeFilter{Name: decl.Name, Description: decl.Description, Argument: argument},
		})
	}
	commands := []string{cmdShowBMP}
	require.NoError(t, command.RegisterPluginPipeFilters(owner, commands, operations))
	t.Cleanup(func() { command.UnregisterPluginPipeFilters(owner) })
	require.NoError(t, command.RegisterPluginAliases(owner, commands, aliases))
	t.Cleanup(func() { command.UnregisterPluginAliases(owner) })
	require.NoError(t, command.RegisterCommandPath(cmdShowBMP))
}

// VALIDATES: AC-9 and AC-10, the words typed after `show bmp` are judged by
// the dispatcher's one judgment (command.CanonicalLine) from the plugin's own
// declarations, before the proxy or the plugin runs: each retired subcommand
// word and `status` names a view and runs as its pipe, and any other word is
// refused with a problem quoting the line, a why naming the views, and a fix
// in pipe form that does not carry the refused word.
// PREVENTS: a stray word after `show bmp` reaching the proxy, which forwards
// no argument, so the bare tree would answer a question the operator did not
// ask. Replaces the proxy's own refusal (refuseBMPPositionalArgs, deleted).
func TestShowBMPWordsJudgedByTheDispatcher(t *testing.T) {
	registerBMPPipesForTest(t)
	for _, view := range []string{branchSessions, branchPeers, branchCollectors, branchRIB, pipeOpStatus, pipeOpSummary} {
		got, err := command.CanonicalLine(cmdShowBMP + " " + view)
		require.NoError(t, err, "show bmp %s", view)
		assert.Equal(t, cmdShowBMP+" | "+view, got, "show bmp %s runs as its view", view)
	}

	for _, line := range []string{cmdShowBMP + " bogus-word", cmdShowBMP + " peers extra"} {
		_, err := command.CanonicalLine(line)
		refusal, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "%q: want an operator refusal, got %v", line, err)
		assert.Contains(t, refusal.Problem(), "does not take", line)
		assert.Contains(t, refusal.Why(), branchSessions, "%q: the why names the views", line)
		assert.Contains(t, refusal.Why(), pipeOpStatus, "%q: the why names the views", line)
		assert.True(t, strings.HasPrefix(refusal.Fix(), cmdShowBMP+" | "), "%q: fix %q is not the pipe form", line, refusal.Fix())
		assert.NotContains(t, refusal.Fix(), "bogus-word", line)
		assert.NotContains(t, refusal.Fix(), "extra", line)
	}
}
