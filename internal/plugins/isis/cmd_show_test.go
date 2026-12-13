// Design: docs/architecture/isis/isis-13-cli-diag-interop.md -- `show isis ...` / `clear isis
// ...` proxy registration + contract tests.
// Related: cmd_show.go -- the proxy handlers under test.
//
// VALIDATES: every ze-isis:show-* / ze-isis:clear-* command declared in the
// grammar has a registered RPC handler with a PluginCommand (so the command is
// reachable rather than 404ing at dispatch, the project's recurring "unwired"
// defect); a proxy answers a nil dispatcher gracefully; and a word typed after
// any of these commands is judged by the dispatcher before a proxy runs.
// PREVENTS: a show/clear command whose wire method is declared but never wired,
// a proxy that panics on a nil dispatcher, and a stray word passed through to
// the IS-IS engine.

package isis

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestISISShowClearRPCsRegistered: the surviving show/clear surface is registered,
// each with a handler and the PluginCommand that lets the engine claim the same
// command name (proxy contract), and retired subcommand RPCs are absent.
func TestISISShowClearRPCsRegistered(t *testing.T) {
	want := map[string]string{
		"ze-isis:show-isis":       cmdShowISIS,
		"ze-isis:show-neighbor":   cmdShowNeighbor,
		"ze-isis:show-database":   cmdShowDatabase,
		"ze-isis:show-route":      cmdShowRoute,
		"ze-isis:show-interface":  cmdShowInterface,
		"ze-isis:show-hostname":   cmdShowHostname,
		"ze-isis:show-spf-log":    cmdShowSPFLog,
		"ze-isis:clear-adjacency": cmdClearAdjacency,
		"ze-isis:clear-counters":  cmdClearCounters,
	}
	byMethod := make(map[string]pluginserver.RPCRegistration)
	for _, r := range pluginserver.AllBuiltinRPCs() {
		byMethod[r.WireMethod] = r
	}
	for method, pluginCmd := range want {
		r, ok := byMethod[method]
		require.Truef(t, ok, "RPC %s is registered", method)
		assert.NotNilf(t, r.Handler, "RPC %s has a handler", method)
		assert.Equalf(t, pluginCmd, r.PluginCommand, "RPC %s fronts the right plugin command", method)
	}
	for _, retired := range []string{"ze-isis:show-database-detail", "ze-isis:show-route-ipv6"} {
		_, present := byMethod[retired]
		assert.Falsef(t, present, "retired RPC %s must be absent", retired)
	}
}

// TestISISProxyNilDispatcher: a proxy degrades gracefully when no dispatcher is
// wired instead of panicking on a nil dereference.
func TestISISProxyNilDispatcher(t *testing.T) {
	resp, err := forwardShowNeighbor(&pluginserver.CommandContext{}, commandtest.Args())
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, "dispatcher unavailable")
}

// TestISISCommandWordsJudgedByDispatcher drives the real declarations of every
// `show isis*` and `clear isis*` command (no leaf, the views of pipeDecls, the
// default selectors, the retired spelling of `show isis
// database`) through command.CanonicalLine, the judgment the dispatcher and
// ForwardToPlugin both run (command.ValidateModelArgs) before a proxy or the
// engine is asked. The proxies and the engine read no word themselves.
//
// VALIDATES: AC-10 for IS-IS: a word no declaration takes is refused with a
// problem echoing the line, a why, and a fix that starts with the command and
// carries no refused word; AC-11: `show isis database detail` is refused with
// the declared why and the pipe form that replaced it.
// PREVENTS: a stray word reaching the IS-IS engine, which no longer refuses
// one, or the retired detail word answered with a generic refusal that does
// not name `| depth 2`.
func TestISISCommandWordsJudgedByDispatcher(t *testing.T) {
	registerISISPipesForTest(t)

	for _, cmd := range []string{
		cmdShowISIS, cmdShowNeighbor, cmdShowDatabase,
		cmdShowHostname, cmdShowSPFLog, cmdClearAdjacency, cmdClearCounters,
	} {
		line := cmd + " extra"
		_, err := command.CanonicalLine(line)
		refusal, isRefusal := errors.AsType[*opererr.Error](err)
		require.True(t, isRefusal, "%q: want an operator refusal, got %v", line, err)
		assert.Equal(t, `"`+line+`" holds the word extra, which `+cmd+` does not take`, refusal.Problem(), "problem of %q", line)
		assert.NotEmpty(t, refusal.Why(), "why of %q", line)
		assert.True(t, strings.HasPrefix(refusal.Fix(), cmd), "fix of %q = %q, want a %s line", line, refusal.Fix(), cmd)
		assert.NotContains(t, refusal.Fix(), "extra", "fix of %q must not carry the refused word", line)
	}

	// One word names an interface. The dispatcher checks the spelling and
	// the engine checks whether the interface belongs to IS-IS.
	const input = "show isis interface extra"
	canonical, err := command.CanonicalLine(input)
	require.NoError(t, err)
	assert.Equal(t, "show isis interface | limit name extra", canonical)
	line, err := command.ReadDispatchLine(canonical)
	require.NoError(t, err)
	require.NoError(t, line.ResidualRefusal())
	ops := line.DeclaredOperations()
	require.Len(t, ops, 1)
	eng := newStage4PopulatedEngine(t)
	status, _, err := eng.executeCommand(cmdShowInterface, []sdk.PipeOperation{sdk.PipeOperation(ops[0])})
	require.Equal(t, rpc.StatusError, status)
	unknown, isRefusal := errors.AsType[*opererr.Error](err)
	require.True(t, isRefusal, "%q: want an operator refusal, got %v", input, err)
	assert.Equal(t, `unknown IS-IS interface "extra"`, unknown.Problem())
	assert.Contains(t, unknown.Why(), "eth0, lo")
	assert.Equal(t, "show isis interface | limit name eth0", unknown.Fix())
	assert.NotContains(t, unknown.Fix(), "extra")

	const twoWords = input + " stray"
	_, err = command.CanonicalLine(twoWords)
	leftover, isRefusal := errors.AsType[*opererr.Error](err)
	require.True(t, isRefusal, "%q: want an operator refusal, got %v", twoWords, err)
	assert.Equal(t, `"show isis interface extra stray" holds the words extra stray, which show isis interface does not take`, leftover.Problem())
	assert.NotEmpty(t, leftover.Why())
	assert.True(t, strings.HasPrefix(leftover.Fix(), cmdShowInterface))
	assert.NotContains(t, leftover.Fix(), "extra")
	assert.NotContains(t, leftover.Fix(), "stray")

	_, err = command.CanonicalLine("show isis database detail")
	retired, isRefusal := errors.AsType[*opererr.Error](err)
	require.True(t, isRefusal, "show isis database detail: want an operator refusal, got %v", err)
	assert.Equal(t, `"show isis database detail" is a retired spelling`, retired.Problem())
	assert.Equal(t, whyRetiredDatabaseDetail, retired.Why())
	assert.Equal(t, cmdShowDatabase+" | depth 2", retired.Fix())

	// `detail` followed by another word matches no declared spelling, since a
	// spelling matches the whole tail, and is refused as words the command
	// does not take.
	_, err = command.CanonicalLine("show isis database detail extra")
	stray, isRefusal := errors.AsType[*opererr.Error](err)
	require.True(t, isRefusal, "show isis database detail extra: want an operator refusal, got %v", err)
	assert.Equal(t, `"show isis database detail extra" holds the words detail extra, which show isis database does not take`, stray.Problem())
}
