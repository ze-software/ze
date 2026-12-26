// Design: docs/architecture/api/commands.md -- shared dispatch test helpers for plugin/server live tests
// Related: ../dispatch/test_helpers_test.go -- pure-dispatch test helpers

package server

import (
	"encoding/json"
	"net"
	"regexp"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func streamingLookup(t *testing.T, input string) (dispatch.StreamingHandler, []string) {
	t.Helper()
	handler, validated, err := lookupStreamingLine(input)
	if err != nil {
		t.Fatalf("lookupStreamingLine(%q): %v", input, err)
	}
	return handler, validated.Tokens()
}

func lookupStreamingLine(input string) (dispatch.StreamingHandler, command.ValidatedArgs, error) {
	line, err := command.ReadStreamLine(input, command.StreamRenderingEngine)
	if err != nil {
		return nil, command.ValidatedArgs{}, err
	}
	return dispatch.GetStreamingHandlerRendered(&line)
}

const (
	keywordTrailing      = "clear demo out"
	keywordAnchored      = "request demo teardown"
	keywordUnguarded     = "request demo release"
	keywordOperator      = "scoped"
	keywordPatterned     = "request demo refresh"
	keywordLoose         = "send demo withdraw tag"
	keywordText          = "request demo disable"
	keywordTextUnguarded = "request demo retain"
)

type keywordCall struct {
	path     string
	peer     string
	selector string
	value    string
	tokens   []string
}

func keywordDispatcher(t *testing.T) (*dispatch.Dispatcher, *[]keywordCall) {
	t.Helper()
	calls := &[]keywordCall{}
	d := dispatch.NewDispatcher()
	register := func(path string, guarded bool, defs []command.ArgDef) {
		require.NoError(t, d.RegisterWithOptions(path, func(ctx *dispatch.CommandContext, args command.ValidatedArgs) (*plugin.Response, error) {
			value, _ := args.Value(dispatch.SelectorLeaf)
			*calls = append(*calls, keywordCall{path: path, peer: ctx.PeerSelector(), selector: ctx.Selector(dispatch.SelectorLeaf), value: value, tokens: args.Tokens()})
			return &plugin.Response{Status: plugin.StatusDone}, nil
		}, "Act on one peer", dispatch.RegisterOptions{RequiresSelector: guarded, ArgDefs: defs}))
	}
	register(keywordTrailing, true, []command.ArgDef{
		commandtest.Must(command.NewStringArg(dispatch.SelectorLeaf, nil, nil, command.ArgOptions{Mandatory: true})),
		commandtest.Must(command.NewStringArg("family", nil, nil, command.ArgOptions{KeywordOnly: true})),
		commandtest.Must(command.NewUintArg("asn", 32, nil, command.ArgOptions{})),
	})
	register(keywordAnchored, true, []command.ArgDef{
		commandtest.Must(command.NewStringArg(dispatch.SelectorLeaf, nil, nil, command.ArgOptions{Mandatory: true, Anchor: "demo"})),
		commandtest.Must(command.NewUintArg("subcode", 8, nil, command.ArgOptions{Mandatory: true})),
	})
	register(keywordUnguarded, false, []command.ArgDef{
		commandtest.Must(command.NewStringArg(dispatch.SelectorLeaf, nil, nil, command.ArgOptions{Mandatory: true})),
		commandtest.Must(command.NewStringArg("family", nil, nil, command.ArgOptions{KeywordOnly: true})),
	})
	register(keywordPatterned, true, []command.ArgDef{
		commandtest.Must(command.NewStringArg(dispatch.SelectorLeaf, nil, nil, command.ArgOptions{Mandatory: true, Anchor: "demo"})),
		commandtest.Must(command.NewStringArg("family", nil, []*regexp.Regexp{regexp.MustCompile(`^[a-z0-9-]+/[a-z0-9-]+$`)}, command.ArgOptions{Mandatory: true})),
	})
	register(keywordLoose, true, []command.ArgDef{
		commandtest.Must(command.NewStringArg(dispatch.SelectorLeaf, nil, nil, command.ArgOptions{Mandatory: true, Anchor: "demo"})),
		commandtest.Must(command.NewStringArg("key", nil, nil, command.ArgOptions{Mandatory: true})),
		commandtest.Must(command.NewStringArg("value", nil, nil, command.ArgOptions{})),
	})
	register(keywordText, true, []command.ArgDef{
		commandtest.Must(command.NewStringArg(dispatch.SelectorLeaf, nil, nil, command.ArgOptions{Mandatory: true, Anchor: "demo"})),
		commandtest.Must(command.NewStringArg("message", nil, nil, command.ArgOptions{Rest: true})),
	})
	register(keywordTextUnguarded, false, []command.ArgDef{
		commandtest.Must(command.NewStringArg(dispatch.SelectorLeaf, nil, nil, command.ArgOptions{Mandatory: true})),
		commandtest.Must(command.NewStringArg("family", nil, nil, command.ArgOptions{Rest: true})),
	})
	return d, calls
}

const (
	forwardCommand   = "show rib"
	forwardOwner     = "test-rib-owner"
	forwardEngineRPC = "request testproto rib query"
	forwardPluginRPC = "request testproto rib plugin-query"
	forwardOperator  = "operator"
	forwardSelection = "show rib | limit protocol testproto"
)

var providerAnswer = json.RawMessage(`{"source":"provider"}`)

func openForwardCommand(t *testing.T) (*dispatch.Dispatcher, *atomic.Int32) {
	t.Helper()
	resetPipeOperationRegistries(t)
	t.Cleanup(command.EmptyProtocolProvidersForTest())
	command.RegisterPipeFilters([]string{forwardCommand}, command.PipeFilter{
		Name: "limit", Argument: command.ArgText,
		Keys:     []string{"protocol", "family"},
		KeyKinds: map[string]string{"protocol": command.ValueKindName, "family": command.ValueKindName},
	}, command.PipeFilter{Name: "best", Argument: command.ArgNone})
	t.Cleanup(command.EmptyDefaultSelectorsForTest())
	t.Cleanup(func() { command.UnregisterPluginCommandDeclarations(forwardOwner) })
	require.NoError(t, command.RegisterPluginCommandDeclarations(forwardOwner, []command.PluginCommandDeclaration{
		{Command: forwardCommand, DefaultSelector: command.SelectByKey("protocol")},
	}))
	command.RegisterProviderCommand(forwardCommand)
	own := &atomic.Int32{}
	d := dispatch.NewDispatcher()
	require.NoError(t, d.Register(forwardCommand, func(*dispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
		own.Add(1)
		return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map{"source": "own"}}, nil
	}, "the command's own table"))
	return d, own
}

func registerForwardProvider(t *testing.T, hidden string) {
	t.Helper()
	t.Cleanup(func() { command.UnregisterPluginProtocolProviders(forwardOwner) })
	require.NoError(t, command.RegisterPluginProtocolProviders(forwardOwner, []command.ProtocolProvider{{
		Command: forwardCommand, Protocol: "testproto", HiddenCommand: hidden,
		Views: []command.PipeFilter{{Name: "received", Argument: command.ArgNone}},
	}}))
}

func registerEngineHidden(t *testing.T, d *dispatch.Dispatcher, hidden string) *atomic.Int32 {
	t.Helper()
	calls := &atomic.Int32{}
	require.NoError(t, d.Register(hidden, func(*dispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
		calls.Add(1)
		return &plugin.Response{Status: plugin.StatusDone, Data: plugin.RawJSON(providerAnswer)}, nil
	}, "the provider's hidden command"))
	return calls
}

func operatorContext() *dispatch.CommandContext {
	return &dispatch.CommandContext{Username: forwardOperator, Sender: plugin.OperatorSender(), RendersResidualChain: true}
}

type forwardCall struct {
	command string
	args    []string
	pipe    []rpc.PipeOperation
}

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

func servePluginCommand(t *testing.T, d *dispatch.Dispatcher, name string, bridged bool, calls int, target *forwardTarget) {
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
	results := d.Registry().Register(proc, []dispatch.CommandDef{{Name: name}})
	require.Len(t, results, 1)
	require.True(t, results[0].OK, results[0].Error)
}

func answerDocument(t *testing.T, resp *plugin.Response) string {
	t.Helper()
	require.NotNil(t, resp)
	document, err := plugin.ResponseJSON(resp, nil)
	require.NoError(t, err)
	return document
}
