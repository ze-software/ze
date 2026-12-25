// Design: docs/architecture/api/commands.md -- the dispatcher forwards a line that selects a protocol provider
// Related: provider_forward.go -- forwardToProvider, hiddenProviderRefusal

package server

import (
	"encoding/json"
	"errors"
	"net"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	forwardCommand   = "show rib"
	forwardOwner     = "test-rib-owner"
	forwardEngineRPC = "request testproto rib query"
	forwardPluginRPC = "request testproto rib plugin-query"
	forwardTableRPC  = "request testproto rib table"
	forwardOperator  = "operator"
	// forwardSelection is the canonical line that selects the test provider.
	forwardSelection = "show rib | limit protocol testproto"
	// forwardNarrowed selects the provider by its one word, narrows the
	// family and runs the provider's view.
	forwardNarrowed = "show rib testproto | limit family ipv4/unicast | received"
)

// providerAnswer is what a provider's hidden command answers, told from the
// command's own answer by its source.
var providerAnswer = json.RawMessage(`{"source":"provider"}`)

// forwardedOperations are the operations forwardNarrowed hands the provider:
// its declared stages in typed order, less the one that selected it.
var forwardedOperations = []command.PipeOperation{
	{Name: "limit", Args: []string{"family", "ipv4/unicast"}},
	{Name: "received"},
}

// openForwardCommand opens `show rib` to protocol providers as its owner
// would: a `| limit` of protocol and family keys, the protocol key its default
// selector, and a `| best` view. It answers a dispatcher whose builtin
// `show rib` answers {"source":"own"} and counts its calls.
func openForwardCommand(t *testing.T) (*Dispatcher, *atomic.Int32) {
	t.Helper()
	resetPipeOperationRegistries(t)
	t.Cleanup(command.EmptyProtocolProvidersForTest())
	command.RegisterPipeFilters([]string{forwardCommand}, command.PipeFilter{
		Name: "limit", Argument: command.ArgText,
		Keys:     []string{"protocol", "family"},
		KeyKinds: map[string]string{"protocol": command.ValueKindName, "family": command.ValueKindName},
	}, command.PipeFilter{Name: "best", Argument: command.ArgNone})
	// The system RIB, which this binary links (all_import_test.go), declares
	// show rib's own selector from init(); this test's owner declares its own
	// on an empty registry, as it declares its own pipe filters.
	t.Cleanup(command.EmptyDefaultSelectorsForTest())
	t.Cleanup(func() { command.UnregisterPluginCommandDeclarations(forwardOwner) })
	require.NoError(t, command.RegisterPluginCommandDeclarations(forwardOwner, []command.PluginCommandDeclaration{
		{Command: forwardCommand, DefaultSelector: command.SelectByKey("protocol")},
	}))
	command.RegisterProviderCommand(forwardCommand)
	own := &atomic.Int32{}
	d := NewDispatcher()
	require.NoError(t, d.Register(forwardCommand, func(*CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
		own.Add(1)
		return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map{"source": "own"}}, nil
	}, "the command's own table"))
	return d, own
}

// registerForwardProvider registers the testproto provider of `show rib`,
// whose hidden command is hidden and whose one view is `| received`.
func registerForwardProvider(t *testing.T, hidden string) {
	t.Helper()
	t.Cleanup(func() { command.UnregisterPluginProtocolProviders(forwardOwner) })
	require.NoError(t, command.RegisterPluginProtocolProviders(forwardOwner, []command.ProtocolProvider{{
		Command: forwardCommand, Protocol: "testproto", HiddenCommand: hidden,
		Views: []command.PipeFilter{{Name: "received", Argument: command.ArgNone}},
	}}))
}

// registerEngineHidden registers hidden as an engine-side RPC handler that
// answers providerAnswer and counts its calls.
func registerEngineHidden(t *testing.T, d *Dispatcher, hidden string) *atomic.Int32 {
	t.Helper()
	calls := &atomic.Int32{}
	require.NoError(t, d.Register(hidden, func(*CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
		calls.Add(1)
		return &plugin.Response{Status: plugin.StatusDone, Data: plugin.RawJSON(providerAnswer)}, nil
	}, "the provider's hidden command"))
	return calls
}

// operatorContext is the context of a line an operator typed.
func operatorContext() *CommandContext {
	return &CommandContext{Username: forwardOperator, Sender: plugin.OperatorSender(), RendersResidualChain: true}
}

// forwardCall is one request a test plugin command received.
type forwardCall struct {
	command string
	args    []string
	pipe    []rpc.PipeOperation
}

// forwardTarget records the requests a test plugin command receives and
// answers each with providerAnswer. Safe for concurrent use.
type forwardTarget struct {
	mu    sync.Mutex
	calls []forwardCall
}

func (f *forwardTarget) answer(name string, args []string, pipe []rpc.PipeOperation) *rpc.ExecuteCommandOutput {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, forwardCall{command: name, args: args, pipe: pipe})
	return &rpc.ExecuteCommandOutput{Status: plugin.StatusDone, Data: providerAnswer}
}

func (f *forwardTarget) received() []forwardCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

// servePluginCommand registers name as a plugin command answered by target:
// in process over a DirectBridge when bridged is true, else over the RPC
// connection a forked plugin uses, which then expects exactly calls requests.
func servePluginCommand(t *testing.T, d *Dispatcher, name string, bridged bool, calls int, target *forwardTarget) {
	t.Helper()
	if !bridged {
		done := registerExecuteCommandTarget(t, d, name, calls, func(_ int, input *rpc.ExecuteCommandInput) (*rpc.ExecuteCommandOutput, error) {
			return target.answer(input.Command, input.Args, input.Pipe), nil
		})
		t.Cleanup(func() { assert.NoError(t, <-done, "the forked plugin command received the requests it expected") })
		return
	}
	engineSide, pluginSide := net.Pipe()
	t.Cleanup(func() { _ = engineSide.Close() })
	t.Cleanup(func() { _ = pluginSide.Close() })
	engineMux := rpc.NewMuxConn(rpc.NewConn(engineSide, engineSide))
	t.Cleanup(func() { _ = engineMux.Close() })
	conn := ipc.NewMuxPluginConn(engineMux)
	bridge := rpc.NewDirectBridge()
	bridge.SetExecuteCommand(func(_, commandName string, args []string, _ string, pipe []rpc.PipeOperation) (*rpc.ExecuteCommandOutput, error) {
		return target.answer(commandName, args, pipe), nil
	})
	bridge.SetReady()
	conn.SetBridge(bridge)
	stop := make(chan struct{})
	// The worker stands in for the SDK's bridge loop, which drains the typed
	// execute-command requests one at a time; it ends with the test.
	go func() {
		for {
			select {
			case req := <-bridge.ExecuteCommandRequests():
				out, err := bridge.RunExecuteCommand(req)
				req.Result <- rpc.ExecuteCommandResult{Output: out, Err: err}
			case <-stop:
				return
			}
		}
	}()
	t.Cleanup(bridge.CloseCallbacks)
	t.Cleanup(func() { close(stop) })
	proc := process.NewProcess(plugin.PluginConfig{Name: "bridged-plugin"})
	proc.SetConn(conn)
	proc.SetRunning(true)
	results := d.Registry().Register(proc, []CommandDef{{Name: name}})
	require.Len(t, results, 1)
	require.True(t, results[0].OK, results[0].Error)
}

// answerDocument answers the JSON document of resp.
func answerDocument(t *testing.T, resp *plugin.Response) string {
	t.Helper()
	require.NotNil(t, resp)
	document, err := plugin.ResponseJSON(resp, nil)
	require.NoError(t, err)
	return document
}

// TestProtocolProviderForwarding: a line whose `| limit protocol <p>` selects
// a registered provider, by the one word or by the pipe form typed in either
// order, is forwarded to the provider's hidden plugin command, in process and
// forked alike, which receives the line's declared operations in typed order
// less the selecting stage; every spelling gets the same answer; a line that
// selects no provider runs the command's own handler.
//
// VALIDATES: spec-show-rib-2-plugin-declaration AC-4.
// PREVENTS: the command's own handler answering a provider's line, the
// selecting stage reaching the provider, the stages reordered or dropped on
// the way, or a transport on which the forwarding does not reach the plugin.
func TestProtocolProviderForwarding(t *testing.T) {
	for _, transport := range []struct {
		name    string
		bridged bool
	}{{"in process", true}, {"forked", false}} {
		t.Run(transport.name, func(t *testing.T) {
			d, own := openForwardCommand(t)
			registerForwardProvider(t, forwardPluginRPC)
			lines := []string{
				forwardNarrowed,
				"show rib | limit protocol testproto | limit family ipv4/unicast | received",
				"show rib | limit family ipv4/unicast | limit protocol testproto | received",
			}
			target := &forwardTarget{}
			servePluginCommand(t, d, forwardPluginRPC, transport.bridged, len(lines), target)

			for _, line := range lines {
				resp, err := d.Dispatch(operatorContext(), line)
				require.NoError(t, err, line)
				assert.JSONEq(t, string(providerAnswer), answerDocument(t, resp), line)
			}
			calls := target.received()
			require.Len(t, calls, len(lines), "each line is forwarded once")
			for i, call := range calls {
				assert.Equal(t, forwardPluginRPC, call.command, lines[i])
				assert.Empty(t, call.args, lines[i])
				assert.Equal(t, pluginPipe(forwardedOperations), call.pipe, lines[i])
			}
			assert.Zero(t, own.Load(), "a line selecting a provider never runs the command's own handler")

			for _, line := range []string{"show rib", "show rib | best", "show rib | limit protocol other"} {
				resp, err := d.Dispatch(operatorContext(), line)
				require.NoError(t, err, line)
				assert.JSONEq(t, `{"source":"own"}`, answerDocument(t, resp), line)
			}
			assert.Equal(t, int32(3), own.Load())
			assert.Len(t, target.received(), len(lines), "a line selecting no provider is not forwarded")
		})
	}

	t.Run("a command a plugin serves", func(t *testing.T) {
		openForwardCommand(t) // the registries only: this dispatcher holds no builtin show rib
		d := NewDispatcher()
		registerForwardProvider(t, forwardPluginRPC)
		own := &forwardTarget{}
		servePluginCommand(t, d, forwardCommand, false, 0, own)
		target := &forwardTarget{}
		servePluginCommand(t, d, forwardPluginRPC, true, 0, target)

		resp, err := d.Dispatch(operatorContext(), forwardSelection+" | received")
		require.NoError(t, err)
		assert.JSONEq(t, string(providerAnswer), answerDocument(t, resp))
		calls := target.received()
		require.Len(t, calls, 1, "the plugin-command route forwards as the builtin route does")
		assert.Equal(t, []rpc.PipeOperation{{Name: "received"}}, calls[0].pipe)
		assert.Empty(t, own.received(), "the command's own plugin is not asked")
	})
}

// TestProtocolProviderEngineSideRPC: a provider whose hidden command is an
// engine-side RPC handler, with no plugin command of that name, is found among
// the builtins and its handler called once, with the declared operations less
// the selecting stage on its context and its validated arguments; the plugin
// command its handler forwards to answers once, so no provider is selected
// again; and a hidden command nothing holds is refused with forwardRefusal's
// operator error.
//
// VALIDATES: spec-show-rib-2-plugin-declaration AC-7 (D-10).
// PREVENTS: the forwarding looking among plugin commands alone, so the bgp
// provider's engine-side hidden command answers "not available"; an engine
// handler receiving the unnarrowed line; the forwarding re-entering Dispatch.
func TestProtocolProviderEngineSideRPC(t *testing.T) {
	t.Run("the handler is called once and its forward answers once", func(t *testing.T) {
		d, own := openForwardCommand(t)
		registerForwardProvider(t, forwardEngineRPC)
		table := &forwardTarget{}
		servePluginCommand(t, d, forwardTableRPC, false, 1, table)
		var handled atomic.Int32
		var fromContext, fromValidated []command.PipeOperation
		require.NoError(t, d.Register(forwardEngineRPC, func(ctx *CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
			handled.Add(1)
			fromContext = ctx.PipeOperations()
			fromValidated = validated.PipeOperations()
			return d.ForwardToPlugin(ctx, forwardTableRPC, nil, "")
		}, "the provider's hidden command"))

		resp, err := d.Dispatch(operatorContext(), forwardNarrowed)
		require.NoError(t, err)
		assert.JSONEq(t, string(providerAnswer), answerDocument(t, resp))
		assert.Equal(t, int32(1), handled.Load(), "the engine-side hidden command is called once")
		assert.Equal(t, forwardedOperations, fromContext, "the context carries the operations")
		assert.Equal(t, forwardedOperations, fromValidated, "the validated arguments carry the operations")
		calls := table.received()
		require.Len(t, calls, 1, "the handler's forward answers once")
		assert.Equal(t, forwardTableRPC, calls[0].command)
		assert.Equal(t, pluginPipe(forwardedOperations), calls[0].pipe)
		assert.Zero(t, own.Load())
	})

	t.Run("a hidden command nothing holds is refused", func(t *testing.T) {
		d, own := openForwardCommand(t)
		registerForwardProvider(t, forwardEngineRPC)
		_, err := d.Dispatch(operatorContext(), "show rib testproto")
		require.Error(t, err)
		assert.ErrorIs(t, err, ErrUnknownCommand)
		_, operatorError := errors.AsType[*opererr.Error](err)
		assert.True(t, operatorError, "forwardRefusal's operator error: %v", err)
		assert.Zero(t, own.Load(), "the command's own handler does not answer in its place")
	})
}

// TestProtocolProviderPluginCommandRPC: a provider whose hidden command is a
// plugin command, with no builtin of that name, is reached in process and
// forked with the line's operations less the selecting stage; where a builtin
// and a plugin command hold the name, the builtin answers, as for a typed
// line.
//
// VALIDATES: spec-show-rib-2-plugin-declaration AC-8 (D-10).
// PREVENTS: a plugin-command provider unreachable on one transport, or one
// name reaching two handlers depending on the route that resolves it.
func TestProtocolProviderPluginCommandRPC(t *testing.T) {
	for _, transport := range []struct {
		name    string
		bridged bool
	}{{"in process", true}, {"forked", false}} {
		t.Run(transport.name, func(t *testing.T) {
			d, _ := openForwardCommand(t)
			registerForwardProvider(t, forwardPluginRPC)
			target := &forwardTarget{}
			servePluginCommand(t, d, forwardPluginRPC, transport.bridged, 1, target)

			resp, err := d.Dispatch(operatorContext(), forwardSelection+" | received")
			require.NoError(t, err)
			assert.JSONEq(t, string(providerAnswer), answerDocument(t, resp))
			calls := target.received()
			require.Len(t, calls, 1)
			assert.Equal(t, forwardPluginRPC, calls[0].command)
			assert.Equal(t, []rpc.PipeOperation{{Name: "received"}}, calls[0].pipe)
		})
	}

	t.Run("a name both kinds hold is answered by the builtin", func(t *testing.T) {
		d, _ := openForwardCommand(t)
		registerForwardProvider(t, forwardPluginRPC)
		target := &forwardTarget{}
		servePluginCommand(t, d, forwardPluginRPC, true, 0, target)
		var builtin atomic.Int32
		require.NoError(t, d.RegisterWithOptions(forwardPluginRPC, func(*CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
			builtin.Add(1)
			return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map{"source": "builtin"}}, nil
		}, "the builtin proxy holding the plugin command's name", RegisterOptions{PluginProxy: true}))

		resp, err := d.Dispatch(operatorContext(), "show rib testproto")
		require.NoError(t, err)
		assert.JSONEq(t, `{"source":"builtin"}`, answerDocument(t, resp))
		assert.Equal(t, int32(1), builtin.Load())
		assert.Empty(t, target.received(), "the plugin command of the same name is not asked")
	})
}

// requireHiddenRefusal asserts that a typed hidden command was refused with
// an operator error whose one fix is the canonical line fix.
func requireHiddenRefusal(t *testing.T, resp *plugin.Response, err error, fix string) {
	t.Helper()
	require.Error(t, err)
	refusal, operatorError := errors.AsType[*opererr.Error](err)
	require.True(t, operatorError, "the refusal is an operator error: %v", err)
	text := refusal.Error()
	assert.Contains(t, text, "hidden command")
	assert.Equal(t, 1, strings.Count(text, "fix: "), "one fix line: %s", text)
	assert.True(t, strings.HasSuffix(text, "fix: "+fix), "the fix is the canonical line: %s", text)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
}

// TestProviderHiddenRPCRefusedWhenTyped: an operator who types a provider's
// hidden command, engine-side or a plugin command, is refused before any
// handler runs, with the canonical line as the fix; that fix, dispatched,
// selects the same provider and reaches the hidden command; a plugin's
// dispatch of the plugin-command hidden command answers.
//
// VALIDATES: spec-show-rib-2-plugin-declaration AC-5.
// PREVENTS: an operator reaching a provider's table outside its command's
// line and authorization; a fix naming a line that selects no provider (the
// fix's words are copied from the line reader's, and this test is the check
// that compares them); a refusal that also stops the plugins that dispatch it.
func TestProviderHiddenRPCRefusedWhenTyped(t *testing.T) {
	t.Run("an engine-side hidden command", func(t *testing.T) {
		d, _ := openForwardCommand(t)
		registerForwardProvider(t, forwardEngineRPC)
		handled := registerEngineHidden(t, d, forwardEngineRPC)

		resp, err := d.Dispatch(operatorContext(), forwardEngineRPC)
		requireHiddenRefusal(t, resp, err, forwardSelection)
		assert.Zero(t, handled.Load(), "the handler never runs for a typed hidden command")

		resp, err = d.Dispatch(operatorContext(), forwardSelection)
		require.NoError(t, err, "the fix selects the provider")
		assert.JSONEq(t, string(providerAnswer), answerDocument(t, resp))
		assert.Equal(t, int32(1), handled.Load(), "the dispatcher's forwarding reaches the hidden command")
	})

	t.Run("a plugin-command hidden command", func(t *testing.T) {
		d, _ := openForwardCommand(t)
		registerForwardProvider(t, forwardPluginRPC)
		target := &forwardTarget{}
		servePluginCommand(t, d, forwardPluginRPC, true, 0, target)

		resp, err := d.Dispatch(operatorContext(), forwardPluginRPC)
		requireHiddenRefusal(t, resp, err, forwardSelection)
		assert.Empty(t, target.received(), "the plugin is never asked for a typed hidden command")

		caller := &CommandContext{
			Username: internalPluginIdentity("caller-plugin"), Sender: plugin.SenderOf(keytest.Default("caller-plugin")),
			RendersResidualChain: true,
		}
		resp, err = d.Dispatch(caller, forwardPluginRPC)
		require.NoError(t, err, "a plugin's dispatch reaches the hidden command")
		assert.JSONEq(t, string(providerAnswer), answerDocument(t, resp))

		resp, err = d.Dispatch(operatorContext(), forwardSelection)
		require.NoError(t, err, "the fix selects the provider")
		assert.JSONEq(t, string(providerAnswer), answerDocument(t, resp))
		assert.Len(t, target.received(), 2)
	})
}

// TestProtocolProviderAuthorizedOnCanonicalLine: one deny entry naming
// `show rib | limit protocol <p>` refuses every spelling of that protocol's
// line, the protocol stage typed after another `| limit` included, while
// `show rib` and `show rib | best` stay allowed; a profile that allows
// `show rib` alone reaches the provider with no entry for its hidden command.
//
// VALIDATES: spec-show-rib-2-plugin-declaration AC-6 (D-3, D-4); its run
// validates A-1, that a deny entry sees the pipe tokens of the line as read.
// PREVENTS: a deny entry failing open for a spelling, or the forwarded call
// authorized a second time on the hidden command's path.
func TestProtocolProviderAuthorizedOnCanonicalLine(t *testing.T) {
	withProfile := func(t *testing.T, profile authz.Profile) (*Dispatcher, *atomic.Int32, *atomic.Int32) {
		t.Helper()
		d, own := openForwardCommand(t)
		registerForwardProvider(t, forwardEngineRPC)
		handled := registerEngineHidden(t, d, forwardEngineRPC)
		store := authz.NewStore()
		store.AddProfile(profile)
		store.AssignProfiles(forwardOperator, []string{profile.Name})
		d.SetAuthorizer(authz.StoreAuthorizer{Store: store})
		return d, own, handled
	}

	t.Run("one deny entry refuses every spelling of the protocol", func(t *testing.T) {
		section := authz.Section{Default: authz.Allow, Entries: []authz.Entry{
			{Number: 10, Action: authz.Deny, Match: forwardSelection},
		}}
		d, own, handled := withProfile(t, authz.Profile{Name: "no-testproto", Run: section, Edit: section})
		for _, line := range []string{
			"show rib testproto",
			forwardSelection,
			"show rib testproto | received",
			"show rib | limit family ipv4/unicast | limit protocol testproto",
		} {
			_, err := d.Dispatch(operatorContext(), line)
			assert.ErrorIs(t, err, ErrUnauthorized, line)
		}
		assert.Zero(t, handled.Load(), "a denied line reaches no provider")

		for _, line := range []string{"show rib", "show rib | best"} {
			_, err := d.Dispatch(operatorContext(), line)
			assert.NoError(t, err, line)
		}
		assert.Equal(t, int32(2), own.Load())
	})

	t.Run("a profile allowing show rib alone reaches the provider", func(t *testing.T) {
		section := authz.Section{Default: authz.Deny, Entries: []authz.Entry{
			{Number: 10, Action: authz.Allow, Match: forwardCommand},
		}}
		d, _, handled := withProfile(t, authz.Profile{Name: "rib-only", Run: section, Edit: section})

		resp, err := d.Dispatch(operatorContext(), "show rib testproto")
		require.NoError(t, err, "the hidden command's path is not authorized again")
		assert.JSONEq(t, string(providerAnswer), answerDocument(t, resp))
		assert.Equal(t, int32(1), handled.Load())

		_, err = d.Dispatch(operatorContext(), forwardEngineRPC)
		assert.ErrorIs(t, err, ErrUnauthorized, "the profile names no entry for the hidden command itself")
	})
}

// TestInternalOnlyCommandRefusedForOperatorAndAllowedForPlugins proves that a
// hidden plumbing command registered via command.RegisterInternalOnlyCommand is
// refused with an actionable opererr pointing to its operator fix when typed
// directly by an operator (on both builtin-proxy and plugin-command dispatch
// paths), while plugin process dispatches (e.g. bgp-bmp's show bmp | rib via
// DispatchCommand / DispatchCommandArgs), trusted internal RPCs, and
// ForwardToPlugin all continue to succeed, and unauthorized profiles still
// receive ErrUnauthorized first.
//
// VALIDATES: Review Gate code-6 internal-only command guard.
// PREVENTS: direct operator invocation of internal plugin plumbing commands or
// breaking cross-plugin dispatches such as bgp-bmp and bgp-adj-rib-in.
func TestInternalOnlyCommandRefusedForOperatorAndAllowedForPlugins(t *testing.T) {
	t.Cleanup(command.EmptyInternalOnlyCommandsForTest())

	const (
		builtinPlumbing = "request bgp rib test-query-routes"
		pluginPlumbing  = "request bgp adj-rib-in test-query-routes"
		wantFix         = "show rib bgp"
		wantAdjFix      = "show rib bgp | adj-rib-in"
	)
	command.RegisterInternalOnlyCommand(builtinPlumbing, wantFix)
	command.RegisterInternalOnlyCommand(pluginPlumbing, wantAdjFix)

	t.Run("builtin proxy refused for operator and allowed for plugin and internal RPC", func(t *testing.T) {
		d := NewDispatcher()
		var handled atomic.Int32
		require.NoError(t, d.RegisterWithOptions(builtinPlumbing, func(*CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
			handled.Add(1)
			return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map{"ok": true}}, nil
		}, "internal plumbing", RegisterOptions{Hidden: true, PluginProxy: true}))

		// Direct operator dispatch is refused before the handler runs.
		resp, err := d.Dispatch(operatorContext(), builtinPlumbing)
		require.Error(t, err)
		refusal, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "expected *opererr.Error, got %T (%v)", err, err)
		assert.Contains(t, refusal.Problem(), builtinPlumbing)
		assert.Equal(t, wantFix, refusal.Fix())
		require.NotNil(t, resp)
		assert.Equal(t, plugin.StatusError, resp.Status)
		assert.Zero(t, handled.Load(), "handler must not run for direct operator invocation")

		// Plugin process dispatch (Sender: SenderOf) succeeds.
		pluginCtx := &CommandContext{
			Username: internalPluginIdentity("bgp-bmp"),
			Sender:   plugin.SenderOf(keytest.Default("bgp-bmp")),
		}
		resp, err = d.Dispatch(pluginCtx, builtinPlumbing)
		require.NoError(t, err)
		assert.Equal(t, plugin.StatusDone, resp.Status)
		assert.Equal(t, int32(1), handled.Load())

		// Trusted in-process RPC (Username: internalRPCIdentity) succeeds.
		internalCtx := &CommandContext{
			Username: internalRPCIdentity,
		}
		resp, err = d.Dispatch(internalCtx, builtinPlumbing)
		require.NoError(t, err)
		assert.Equal(t, plugin.StatusDone, resp.Status)
		assert.Equal(t, int32(2), handled.Load())
	})

	t.Run("plugin command refused for operator and allowed for plugin and ForwardToPlugin", func(t *testing.T) {
		d := NewDispatcher()
		target := &forwardTarget{}
		servePluginCommand(t, d, pluginPlumbing, true, 0, target)

		resp, err := d.Dispatch(operatorContext(), pluginPlumbing)
		require.Error(t, err)
		refusal, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "expected *opererr.Error, got %T (%v)", err, err)
		assert.Contains(t, refusal.Problem(), pluginPlumbing)
		assert.Equal(t, wantAdjFix, refusal.Fix())
		require.NotNil(t, resp)
		assert.Equal(t, plugin.StatusError, resp.Status)
		assert.Empty(t, target.received(), "plugin must not be called for direct operator invocation")

		// Plugin process dispatch succeeds.
		pluginCtx := &CommandContext{
			Username: internalPluginIdentity("bgp-bmp"),
			Sender:   plugin.SenderOf(keytest.Default("bgp-bmp")),
		}
		resp, err = d.Dispatch(pluginCtx, pluginPlumbing)
		require.NoError(t, err)
		assert.JSONEq(t, string(providerAnswer), answerDocument(t, resp))
		assert.Len(t, target.received(), 1)

		// Provider / internal ForwardToPlugin succeeds even with operator context.
		resp, err = d.ForwardToPlugin(operatorContext(), pluginPlumbing, nil, "*")
		require.NoError(t, err)
		assert.JSONEq(t, string(providerAnswer), answerDocument(t, resp))
		assert.Len(t, target.received(), 2)
	})

	t.Run("read-only profile still receives ErrUnauthorized before internal-only refusal", func(t *testing.T) {
		d := NewDispatcher()
		require.NoError(t, d.RegisterWithOptions(builtinPlumbing, func(*CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
			return &plugin.Response{Status: plugin.StatusDone}, nil
		}, "internal plumbing", RegisterOptions{Hidden: true, PluginProxy: true}))

		store := authz.NewStore()
		store.AddProfile(authz.Profile{
			Name: "read-only",
			Run:  authz.Section{Default: authz.Allow},
			Edit: authz.Section{Default: authz.Deny},
		})
		store.AssignProfiles(forwardOperator, []string{"read-only"})
		d.SetAuthorizer(authz.StoreAuthorizer{Store: store})

		_, err := d.Dispatch(operatorContext(), builtinPlumbing)
		assert.ErrorIs(t, err, ErrUnauthorized)
	})
}
