// Design: docs/architecture/api/commands.md — command-owned pipe operations; protocol providers
// Related: usage_model_test.go — the same dispatcher, built from the model
// Related: protocol_provider_forward_test.go — the forwarding these lines reach, on a test provider

package server_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"

	// The composition root registers show rib (the system RIB: its pipe
	// operations and default selector, the command opened to protocol
	// providers) and BGP's provider of it (ribProvider,
	// internal/component/bgp/plugins/cmd/rib/show_rib_provider.go): its views,
	// its `| limit` keys and its hidden command.
	_ "github.com/ze-software/ze/internal/component/plugin/all"
)

// bgpProviderHidden answers the hidden command of BGP's provider of show rib,
// as the composition root registered it, so the test names no hidden command
// of its own.
func bgpProviderHidden(t *testing.T) string {
	t.Helper()
	provider, held := command.ProtocolProviderFor("show rib", "bgp")
	require.True(t, held, "the composition root registered no bgp provider of show rib")
	require.NotEmpty(t, provider.HiddenCommand, "the bgp provider of show rib names no hidden command")
	return provider.HiddenCommand
}

// TestShowRibBGPRefusesScopeArgument dispatches the scope of BGP's table typed
// as an argument after `show rib bgp`.
//
// VALIDATES: spec-show-rib-14 AC-8, refusal half. `received` is a view of BGP's
// provider of show rib, so typed inside a longer line after the protocol the
// dispatcher's reader refuses it before any handler runs, names it as a pipe
// operation of the provider's line, and gives the line in the pipe form as its
// fix. Typed alone after the protocol it is the second word after the command,
// never run (spec-show-rib-4 AC-6): refused with the one pipe fix. A view of
// show rib's own, typed alone, still runs as `show rib | <view>` (Choice B):
// the handler receives it in its declared list and no argument.
// PREVENTS: the word reaching a handler as an argument the model does not
// declare, a second word after the protocol run as a view, a refusal naming a
// command whose own set does not hold the operation, or a fix line the
// operator cannot type.
func TestShowRibBGPRefusesScopeArgument(t *testing.T) {
	const path = "show rib"
	loader, err := yang.DefaultLoader()
	require.NoError(t, err)
	defs := yang.PathToArgDefs(loader)[path]
	hidden := bgpProviderHidden(t)

	ownCalled, providerCalled := false, false
	var operations []command.PipeOperation
	var tokens []string
	own := func(_ *plugindispatch.CommandContext, args command.ValidatedArgs) (*plugin.Response, error) {
		ownCalled = true
		operations = args.PipeOperations()
		tokens = args.Tokens()
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}
	provider := func(*plugindispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
		providerCalled = true
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}
	d := plugindispatch.NewDispatcher()
	require.NoError(t, d.RegisterWithOptions(path, own, "under test", plugindispatch.RegisterOptions{ArgDefs: defs}))
	require.NoError(t, d.Register(hidden, provider, "the bgp provider's hidden command, under test"))

	_, dispatchErr := d.Dispatch(&plugindispatch.CommandContext{}, "show rib bgp received count")
	require.Error(t, dispatchErr, "the scope typed as an argument was accepted")
	assert.Contains(t, dispatchErr.Error(), "received is a pipe operation of show rib bgp, not an argument")
	assert.NotContains(t, dispatchErr.Error(), "one word alone runs as its view",
		"the why offers a one-word view the provider line refuses")
	assert.Contains(t, dispatchErr.Error(), "\nfix: show rib bgp | received | count",
		"the fix is not the typed line in the pipe form")
	assert.False(t, ownCalled, "show rib's handler ran on a refused argument")
	assert.False(t, providerCalled, "the provider ran on a refused argument")

	_, viewErr := d.Dispatch(&plugindispatch.CommandContext{}, "show rib bgp received")
	require.Error(t, viewErr, "a view word after the protocol ran")
	assert.Contains(t, viewErr.Error(),
		`"show rib bgp received" holds the word received after the protocol bgp, which show rib does not take`)
	assert.Contains(t, viewErr.Error(), "received is a view of show rib bgp, typed after a pipe")
	assert.True(t, strings.HasSuffix(viewErr.Error(), "\nfix: show rib bgp | received"),
		"the fix is not the one pipe form: %v", viewErr)
	assert.False(t, ownCalled, "show rib's handler ran on a refused view word")
	assert.False(t, providerCalled, "the provider ran on a refused view word")

	// A lone view word of show rib's own still runs as its view.
	_, bestErr := d.Dispatch(&plugindispatch.CommandContext{}, "show rib best")
	require.NoError(t, bestErr, "the lone view word was refused")
	require.True(t, ownCalled, "the lone view word did not run the command")
	assert.False(t, providerCalled, "a line selecting no provider reached the provider")
	assert.Empty(t, tokens, "the view word reached the handler as an argument")
	require.Len(t, operations, 1, "the view word is the one declared operation")
	assert.Equal(t, "best", operations[0].Name)
	ownCalled = false

	// A limit peer operation typed as an argument is refused naming the pipe form.
	_, limitErr := d.Dispatch(&plugindispatch.CommandContext{}, `show rib bgp limit peer "edge 1"`)
	require.Error(t, limitErr, "limit typed as an argument was accepted")
	assert.Contains(t, limitErr.Error(), "limit is a pipe operation of show rib bgp, not an argument")
	assert.Contains(t, limitErr.Error(), "\nfix: show rib bgp | limit peer \"edge 1\"",
		"the fix split or dropped the quoted limit peer argument")
	assert.False(t, ownCalled, "show rib's handler ran on a refused argument")
	assert.False(t, providerCalled, "the provider ran on a refused argument")
}

// TestShowRibBGPHandsItsOperationsPastTheSelector dispatches `show rib bgp`
// with peer narrowing, route direction, and a reducer typed after pipes, bare
// and quoted.
//
// VALIDATES: spec-show-rib-14 AC-8, answer half. The protocol word selects
// BGP's provider, so the line is forwarded to the provider's hidden command,
// which receives [limit peer <sel>, received, count] in chain order, less the
// stage that selected it; show rib's own handler never runs. A surface's own
// partition (command.ReadLocalLine) answers the same list for the same line,
// after the selecting `limit protocol bgp` stage the forwarding takes off.
// PREVENTS: a declared pipe chain on `show rib bgp` being left residual,
// refused as an unknown operation, or answered by show rib's own handler.
func TestShowRibBGPHandsItsOperationsPastTheSelector(t *testing.T) {
	const path = "show rib"
	loader, err := yang.DefaultLoader()
	require.NoError(t, err)
	defs := yang.PathToArgDefs(loader)[path]
	require.Empty(t, defs, "display command %s must declare no path selector", path)
	hidden := bgpProviderHidden(t)

	var received []command.PipeOperation
	calls, ownCalls := 0, 0
	provider := func(_ *plugindispatch.CommandContext, args command.ValidatedArgs) (*plugin.Response, error) {
		calls++
		received = args.PipeOperations()
		// BGP's count answers {"count": N}, the generic's shape, which
		// Dispatch checks (CheckOverrideAnswer); so does this one.
		for _, operation := range received {
			if operation.Name == "count" {
				return &plugin.Response{Status: plugin.StatusDone, Data: plugin.RawJSON(`{"count":0}`)}, nil
			}
		}
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}
	own := func(*plugindispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
		ownCalls++
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}
	d := plugindispatch.NewDispatcher()
	require.NoError(t, d.RegisterWithOptions(path, own, "under test", plugindispatch.RegisterOptions{ArgDefs: defs}))
	require.NoError(t, d.Register(hidden, provider, "the bgp provider's hidden command, under test"))

	selecting := command.PipeOperation{Name: "limit", Args: []string{"protocol", "bgp"}}
	for _, tc := range []struct {
		line string
		peer string
	}{
		{line: "show rib bgp | limit peer edge1 | received | count", peer: "edge1"},
		{line: `show rib bgp | limit peer "edge 1" | received | count`, peer: "edge 1"},
	} {
		t.Run(tc.line, func(t *testing.T) {
			want := []command.PipeOperation{
				{Name: "limit", Args: []string{"peer", tc.peer}},
				{Name: "received"},
				{Name: "count"},
			}
			before := calls
			_, dispatchErr := d.Dispatch(&plugindispatch.CommandContext{}, tc.line)
			require.NoError(t, dispatchErr)
			require.Equal(t, before+1, calls, "the provider's hidden command did not run")
			assert.Zero(t, ownCalls, "show rib's own handler answered a line that selects the bgp provider")
			assert.Equal(t, want, received, "the provider's declared list")

			local, problem := command.ReadLocalLine(tc.line, "")
			require.Empty(t, problem, "the surface refused the chain")
			assert.Equal(t, append([]command.PipeOperation{selecting}, want...), local.DeclaredOperations(),
				"the surface's declared list: the selecting stage, then the provider's list")
		})
	}
}
