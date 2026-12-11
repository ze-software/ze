// Design: docs/architecture/isis/isis-13-cli-diag-interop.md -- `show isis ...` / `clear isis
// ...` proxy registration + contract tests.
// Related: cmd_show.go -- the proxy handlers under test.
//
// VALIDATES: every ze-isis:show-* / ze-isis:clear-* command declared in the
// grammar has a registered RPC handler with a PluginCommand (so the command is
// reachable rather than 404ing at dispatch, the project's recurring "unwired"
// defect); the proxy handlers reject extra args and a nil dispatcher gracefully.
// PREVENTS: a show/clear command whose wire method is declared but never wired,
// and a proxy that panics on a nil dispatcher or silently accepts stray args.

package isis

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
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

// TestISISShowProxyArgsRejected: every surviving proxy of a command that declares no
// default selector rejects extra args before touching the dispatcher (the proxied
// plugin commands take none), and the retired `detail` token returns an actionable
// pipe replacement. `show isis route` declares `family` its default selector, so its
// proxy reads no positional word: the dispatcher judged it first
// (TestISISRouteFamilyJudgedByDispatcher).
func TestISISShowProxyArgsRejected(t *testing.T) {
	handlers := []func(*pluginserver.CommandContext, command.ValidatedArgs) (*plugin.Response, error){
		forwardShowISIS, forwardShowNeighbor, forwardShowDatabase,
		forwardShowInterface, forwardShowHostname,
		forwardShowSPFLog, forwardClearAdjacency, forwardClearCounters,
	}
	for _, h := range handlers {
		resp, err := h(&pluginserver.CommandContext{}, commandtest.Args("extra"))
		require.NoError(t, err)
		require.NotNil(t, resp)
		assert.Equal(t, plugin.StatusError, resp.Status)
		assert.Contains(t, resp.Error, "unexpected argument")
	}

	dbResp, err := forwardShowDatabase(&pluginserver.CommandContext{}, commandtest.Args("detail"))
	require.NoError(t, err)
	require.NotNil(t, dbResp)
	assert.Equal(t, plugin.StatusError, dbResp.Status)
	assert.Contains(t, dbResp.Error, "retired")
	assert.Contains(t, dbResp.Error, "| depth 2")

	// The route proxy neither reads nor refuses the word: it goes straight to the
	// dispatcher, absent in this context.
	rtResp, err := forwardShowRoute(&pluginserver.CommandContext{}, commandtest.Args("ipv6"))
	require.NoError(t, err)
	require.NotNil(t, rtResp)
	assert.Equal(t, plugin.StatusError, rtResp.Status)
	assert.Contains(t, rtResp.Error, "dispatcher unavailable")
	assert.NotContains(t, rtResp.Error, "unexpected argument")
}
