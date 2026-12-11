// Design: docs/architecture/api/commands.md — command-owned pipe operations
// Related: usage_model_test.go — the same dispatcher, built from the model

package server_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"

	// The composition root registers the RIB command plugin's pipe operations
	// (registerPipeFilters, internal/component/bgp/plugins/cmd/rib/rib.go) and
	// the RIB command module that declares `show bgp rib`.
	_ "github.com/ze-software/ze/internal/component/plugin/all"
)

// TestPeerRibRefusesScopeArgument dispatches the scope of the RIB typed as an
// argument, the form the removed YANG scope leaf accepted.
//
// VALIDATES: AC-34, refusal half. `received` is a pipe operation of
// `show bgp rib` (D-9), so typed inside a longer line the dispatcher's reader
// refuses it before forwardRibRoutes runs, names it as a pipe operation, and
// gives the line in the pipe form as its fix. Typed alone it is a view word,
// which runs as `show bgp rib | received` (spec-cli-command-rationalization-
// families AC-9, Choice B): the handler receives it in its declared list and
// no argument.
// PREVENTS: the word reaching the plugin as an argument the model no longer
// declares, or a fix line the operator cannot type.
func TestPeerRibRefusesScopeArgument(t *testing.T) {
	const path = "show bgp rib"
	loader, err := yang.DefaultLoader()
	require.NoError(t, err)
	defs := yang.PathToArgDefs(loader)[path]

	called := false
	var operations []command.PipeOperation
	var tokens []string
	handler := func(_ *pluginserver.CommandContext, args command.ValidatedArgs) (*plugin.Response, error) {
		called = true
		operations = args.PipeOperations()
		tokens = args.Tokens()
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}
	d := pluginserver.NewDispatcher()
	require.NoError(t, d.RegisterWithOptions(path, handler, "under test", pluginserver.RegisterOptions{ArgDefs: defs}))

	_, dispatchErr := d.Dispatch(&pluginserver.CommandContext{}, "show bgp rib received count")
	require.Error(t, dispatchErr, "the scope typed as an argument was accepted")
	assert.Contains(t, dispatchErr.Error(), "received is a pipe operation of "+path+", not an argument")
	assert.Contains(t, dispatchErr.Error(), "\nfix: show bgp rib | received | count",
		"the fix is not the typed line in the pipe form")
	assert.False(t, called, "the handler ran on a refused argument")

	_, viewErr := d.Dispatch(&pluginserver.CommandContext{}, "show bgp rib received")
	require.NoError(t, viewErr, "the lone view word was refused")
	require.True(t, called, "the lone view word did not run the command")
	assert.Empty(t, tokens, "the view word reached the handler as an argument")
	require.Len(t, operations, 1, "the view word is the one declared operation")
	assert.Equal(t, "received", operations[0].Name)
	called = false

	// A limit peer operation typed as an argument is refused naming the pipe form.
	_, limitErr := d.Dispatch(&pluginserver.CommandContext{}, `show bgp rib limit peer "edge 1"`)
	require.Error(t, limitErr, "limit typed as an argument was accepted")
	assert.Contains(t, limitErr.Error(), "\nfix: show bgp rib | limit peer \"edge 1\"",
		"the fix split or dropped the quoted limit peer argument")
	assert.False(t, called, "the handler ran on a refused argument")
}

// TestPeerRibHandsItsOperationsPastTheSelector dispatches `show bgp rib` with
// peer narrowing, route direction, and a reducer typed after pipes, bare and
// quoted.
//
// VALIDATES: AC-34, answer half. The declaration sits on `show bgp rib`, so
// the lookup resolves the typed words to the registered path and the handler
// receives [limit peer <sel>, received, count] in chain order. A surface's own
// partition (command.ReadLocalLine) answers the same list for the same line.
// PREVENTS: a declared pipe chain on `show bgp rib` being left residual or
// refused as an unknown operation before the handler runs.
func TestPeerRibHandsItsOperationsPastTheSelector(t *testing.T) {
	const path = "show bgp rib"
	loader, err := yang.DefaultLoader()
	require.NoError(t, err)
	defs := yang.PathToArgDefs(loader)[path]
	require.Empty(t, defs, "display command %s must declare no path selector", path)

	var received []command.PipeOperation
	calls := 0
	handler := func(_ *pluginserver.CommandContext, args command.ValidatedArgs) (*plugin.Response, error) {
		calls++
		received = args.PipeOperations()
		// The RIB's count override answers {"count": N}, the generic's
		// shape, which Dispatch checks (CheckOverrideAnswer); so does this one.
		for _, operation := range received {
			if operation.Name == "count" {
				return &plugin.Response{Status: plugin.StatusDone, Data: plugin.RawJSON(`{"count":0}`)}, nil
			}
		}
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}
	d := pluginserver.NewDispatcher()
	require.NoError(t, d.RegisterWithOptions(path, handler, "under test", pluginserver.RegisterOptions{ArgDefs: defs}))

	for _, tc := range []struct {
		line string
		peer string
	}{
		{line: "show bgp rib | limit peer edge1 | received | count", peer: "edge1"},
		{line: `show bgp rib | limit peer "edge 1" | received | count`, peer: "edge 1"},
	} {
		t.Run(tc.line, func(t *testing.T) {
			want := []command.PipeOperation{
				{Name: "limit", Args: []string{"peer", tc.peer}},
				{Name: "received"},
				{Name: "count"},
			}
			before := calls
			_, dispatchErr := d.Dispatch(&pluginserver.CommandContext{}, tc.line)
			require.NoError(t, dispatchErr)
			require.Equal(t, before+1, calls, "the handler did not run")
			assert.Equal(t, want, received, "the handler's declared list")

			local, problem := command.ReadLocalLine(tc.line, "")
			require.Empty(t, problem, "the surface refused the chain")
			assert.Equal(t, want, local.DeclaredOperations(), "the surface's declared list")
		})
	}
}
