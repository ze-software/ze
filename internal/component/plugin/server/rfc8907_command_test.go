package server

import (
	"context"
	"errors"
	"io"
	"iter"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/bgp/transaction"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	_ "github.com/ze-software/ze/internal/component/tacacs/yang"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestDispatcherRegister verifies command registration.
//
// VALIDATES: Commands are registered and retrievable.
//
// PREVENTS: Missing command handlers causing silent failures.
func TestDispatcherRegister(t *testing.T) {
	d := dispatch.NewDispatcher()

	handler := func(ctx *dispatch.CommandContext, args command.ValidatedArgs) (*plugin.Response, error) {
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}

	if err := d.Register("test command", handler, "Test command help"); err != nil {
		t.Fatal(err)
	}

	cmd := d.Lookup("test command")
	require.NotNil(t, cmd, "registered command must be found")
	assert.Equal(t, "test command", cmd.Name)
	assert.Equal(t, "Test command help", cmd.ShortHelp)

	// Verify handler is set
	require.NotNil(t, cmd.Handler)
}

// TestDispatcherDispatch verifies command routing.
//
// VALIDATES: Commands are routed to correct handler with args.
//
// PREVENTS: Command misdirection or lost arguments.
func TestDispatcherDispatch(t *testing.T) {
	d := dispatch.NewDispatcher()

	var receivedArgs []string
	handler := func(ctx *dispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
		args := validated.Tokens()
		receivedArgs = args
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}

	if err := d.RegisterWithOptions("alpha show", handler, "Show alpha", dispatch.RegisterOptions{ArgDefs: freeTextArgs()}); err != nil {
		t.Fatal(err)
	}

	resp, err := d.Dispatch(nil, "alpha show extensive")
	require.NoError(t, err)
	assert.Equal(t, "done", resp.Status)
	assert.Equal(t, []string{"extensive"}, receivedArgs)
}

// TestDispatchRejectsFlagShapedArgs is the fix for the silent-swallow class.
//
// matchCommandTokens walks only the KEY's tokens and never checks that the
// input is exhausted; it returns the unmatched tail as args and reports a
// successful match. For a command whose node has no leaves there are no
// ArgDefs, so the validation guarded by `len(matchedCmd.ArgDefs) > 0` is
// skipped entirely and the tail reaches a handler that may ignore it. The real
// case: `show l2tp --user alice tunnels` matched `show l2tp`, whose handler
// takes `_ []string`, so the operator got the SUMMARY for the DEFAULT user,
// exit 0, with no hint that `--user alice` and `tunnels` were both discarded.
//
// A flag-shaped token can never be legitimate here: ArgKind has no signed
// numeric kind (internal/component/command/node.go:17-20), and a declared pipe
// operation such as `| peer X` never reaches the args at all: the partition
// hands it to the handler as the command's pipe list.
//
// VALIDATES: a flag-shaped leftover is rejected with a non-nil error and the
// handler never runs.
// PREVENTS: acting as, or reporting on, something the operator did not ask for
// while returning success.
func TestDispatchRejectsFlagShapedArgs(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "long flag before subcommand", input: "alpha show --user alice detail", want: "--user"},
		{name: "short flag", input: "alpha show -u alice", want: "-u"},
		{name: "single-dash long form", input: "alpha show -user alice", want: "-user"},
		{name: "flag after positional", input: "alpha show detail --user alice", want: "--user"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := dispatch.NewDispatcher()
			called := false
			if err := d.Register("alpha show", func(ctx *dispatch.CommandContext, args command.ValidatedArgs) (*plugin.Response, error) {
				called = true
				return &plugin.Response{Status: plugin.StatusDone}, nil
			}, "Show alpha"); err != nil {
				t.Fatal(err)
			}

			resp, err := d.Dispatch(nil, tt.input)
			require.Error(t, err, "flag-shaped leftover must not dispatch successfully")
			assert.Contains(t, err.Error(), tt.want)
			if resp != nil {
				assert.Equal(t, plugin.StatusError, resp.Status)
			}
			assert.False(t, called, "handler ran despite the rejected flag")
		})
	}
}

// TestDispatchAllowsNonFlagArgs pins the behavior the fix must NOT break.
//
// Zero ArgDefs does not mean "takes no arguments": extractArgDefs reads YANG
// LEAF children only (internal/component/config/yang/command.go), so the ~60%
// of command nodes whose children are containers get nil ArgDefs while their
// handlers still read positional args (all of OSPF, the L2TP diag verbs,
// `clear l2tp tunnel id 42`). A run of several positional words, shaped as
// filter names and their values, arrives the same way. Pipe operations do not:
// the engine no longer folds `| peer X | family ipv4` into args, and hands the
// declared ones to the handler as its pipe list.
//
// VALIDATES: ordinary positional args, a run of several positional words, a
// bare "-", the "--" end-of-options marker, and negative-looking values all
// still reach the handler untouched.
// PREVENTS: a flag check that overreaches into "reject any leftover", which
// would disable OSPF and L2TP teardown.
func TestDispatchAllowsNonFlagArgs(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  []string
	}{
		{name: "plain positional", input: "alpha show extensive", want: []string{"extensive"}},
		{name: "folded pipe filters", input: "alpha show peer 10.0.0.1 family ipv4 count", want: []string{"peer", "10.0.0.1", "family", "ipv4", "count"}},
		{name: "bare dash", input: "alpha show -", want: []string{"-"}},
		{name: "end of options marker", input: "alpha show --", want: []string{"--"}},
		{name: "negative-looking value", input: "alpha show -5", want: []string{"-5"}},
		{name: "kebab filter name", input: "alpha show prefix-summary", want: []string{"prefix-summary"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := dispatch.NewDispatcher()
			var got []string
			if err := d.RegisterWithOptions("alpha show", func(ctx *dispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
				args := validated.Tokens()
				got = args
				return &plugin.Response{Status: plugin.StatusDone}, nil
			}, "Show alpha", dispatch.RegisterOptions{ArgDefs: freeTextArgs()}); err != nil {
				t.Fatal(err)
			}

			resp, err := d.Dispatch(nil, tt.input)
			require.NoError(t, err)
			assert.Equal(t, "done", resp.Status)
			assert.Equal(t, tt.want, got)
		})
	}
}

// TestDispatcherDispatchNoArgs verifies dispatch with no extra args.
//
// VALIDATES: Commands without args receive empty slice.
//
// PREVENTS: Nil slice causing panics in handlers.
func TestDispatcherDispatchNoArgs(t *testing.T) {
	d := dispatch.NewDispatcher()

	var receivedArgs []string
	handler := func(ctx *dispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
		args := validated.Tokens()
		receivedArgs = args
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}

	if err := d.Register("daemon shutdown", handler, "Shutdown daemon"); err != nil {
		t.Fatal(err)
	}

	resp, err := d.Dispatch(nil, "daemon shutdown")
	require.NoError(t, err)
	assert.Equal(t, "done", resp.Status)
	assert.Empty(t, receivedArgs)
}

// TestDispatcherUnknownCommand verifies error for unknown commands.
//
// VALIDATES: Unknown commands return dispatch.ErrUnknownCommand.
//
// PREVENTS: Silent failures on typos or unsupported commands.
func TestDispatcherUnknownCommand(t *testing.T) {
	d := dispatch.NewDispatcher()

	resp, err := d.Dispatch(nil, "unknown command")
	require.Error(t, err)
	assert.True(t, errors.Is(err, dispatch.ErrUnknownCommand))
	assert.Nil(t, resp)
}

// TestDispatcherEmptyCommand verifies error for empty input.
//
// VALIDATES: Empty commands are rejected.
//
// PREVENTS: Panics or undefined behavior on empty input.
func TestDispatcherEmptyCommand(t *testing.T) {
	d := dispatch.NewDispatcher()

	resp, err := d.Dispatch(nil, "")
	require.Error(t, err)
	assert.Nil(t, resp)

	resp, err = d.Dispatch(nil, "   ")
	require.Error(t, err)
	assert.Nil(t, resp)
}

// TestDispatcherLongestMatch verifies longest prefix matching.
//
// VALIDATES: More specific commands take precedence.
//
// PREVENTS: "alpha show" matching when "alpha show extensive" is meant.
func TestDispatcherLongestMatch(t *testing.T) {
	d := dispatch.NewDispatcher()

	var matched string
	if err := d.RegisterWithOptions("alpha", func(ctx *dispatch.CommandContext, args command.ValidatedArgs) (*plugin.Response, error) {
		matched = "alpha"
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}, "", dispatch.RegisterOptions{ArgDefs: freeTextArgs()}); err != nil {
		t.Fatal(err)
	}
	if err := d.RegisterWithOptions("alpha show", func(ctx *dispatch.CommandContext, args command.ValidatedArgs) (*plugin.Response, error) {
		matched = "alpha show"
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}, "", dispatch.RegisterOptions{ArgDefs: freeTextArgs()}); err != nil {
		t.Fatal(err)
	}
	if err := d.Register("alpha show extensive", func(ctx *dispatch.CommandContext, args command.ValidatedArgs) (*plugin.Response, error) {
		matched = "alpha show extensive"
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}, ""); err != nil {
		t.Fatal(err)
	}

	// "alpha show extensive" should match the most specific
	_, err := d.Dispatch(nil, "alpha show extensive")
	require.NoError(t, err)
	assert.Equal(t, "alpha show extensive", matched)

	// "alpha show summary" should match "alpha show" with arg "summary"
	_, err = d.Dispatch(nil, "alpha show summary")
	require.NoError(t, err)
	assert.Equal(t, "alpha show", matched)

	// "alpha list" should match "alpha" with arg "list"
	_, err = d.Dispatch(nil, "alpha list")
	require.NoError(t, err)
	assert.Equal(t, "alpha", matched)
}

// TestDispatcherTokenize verifies command tokenization.
//
// VALIDATES: Commands are split correctly on whitespace.
//
// PREVENTS: Argument parsing errors from extra whitespace.
func TestDispatcherTokenize(t *testing.T) {
	tests := []struct {
		input  string
		tokens []string
	}{
		{"alpha show", []string{"alpha", "show"}},
		{"alpha  show", []string{"alpha", "show"}},
		{"  alpha show  ", []string{"alpha", "show"}},
		{"alpha\tshow", []string{"alpha", "show"}},
		{"update text nlri add 10.0.0.0/24", []string{"update", "text", "nlri", "add", "10.0.0.0/24"}},
		// Quoted strings
		{`myapp check "hello world"`, []string{"myapp", "check", "hello world"}},
		{`register command "myapp status" description "Show status"`, []string{"register", "command", "myapp status", "description", "Show status"}},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			tokens, err := dispatch.Tokenize(tt.input)
			require.NoError(t, err)
			assert.Equal(t, tt.tokens, tokens)
		})
	}
}

// TestTokenizeRejectsBackslash verifies bare and undefined quoted escapes
// remain refused, while the defined quoted escape preserves literal quotes.
//
// VALIDATES: Bare backslashes and unknown quoted escapes return an error;
// escaped quotes inside a quoted value reach one argument unchanged.
// PREVENTS: Admitting unknown escapes or splitting a literal quoted value.
func TestTokenizeRejectsBackslash(t *testing.T) {
	inputs := []struct {
		line string
		want []string
	}{
		{line: `set path C:\Users`},
		{line: `myapp path "C:\Users\test"`},
		{line: `myapp set "value with \"quotes\""`, want: []string{"myapp", "set", `value with "quotes"`}},
	}
	for _, input := range inputs {
		t.Run(input.line, func(t *testing.T) {
			tokens, err := dispatch.Tokenize(input.line)
			if input.want == nil {
				require.ErrorIs(t, err, dispatch.ErrBackslashInCommand)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, input.want, tokens)
		})
	}
}

// TestDispatcherHandlerError verifies handler error propagation.
//
// VALIDATES: Handler errors are returned to caller.
//
// PREVENTS: Swallowed errors hiding failures.
func TestDispatcherHandlerError(t *testing.T) {
	d := dispatch.NewDispatcher()

	handlerErr := errors.New("handler failed")
	if err := d.Register("fail", func(ctx *dispatch.CommandContext, args command.ValidatedArgs) (*plugin.Response, error) {
		return nil, handlerErr
	}, ""); err != nil {
		t.Fatal(err)
	}

	resp, err := d.Dispatch(nil, "fail")
	require.Error(t, err)
	assert.True(t, errors.Is(err, handlerErr))
	assert.Nil(t, resp)
}

// TestDispatcherListCommands verifies command listing.
//
// VALIDATES: All registered commands are returned.
//
// PREVENTS: Help command missing available commands.
func TestDispatcherListCommands(t *testing.T) {
	d := dispatch.NewDispatcher()

	if err := d.Register("daemon shutdown", nil, "Shutdown the daemon"); err != nil {
		t.Fatal(err)
	}
	if err := d.Register("alpha show", nil, "Show alpha"); err != nil {
		t.Fatal(err)
	}
	if err := d.Register("show rib", nil, "Show the RIB"); err != nil {
		t.Fatal(err)
	}

	cmds := d.Commands()
	assert.Len(t, cmds, 3)

	// Check all are present
	names := make(map[string]bool)
	for _, cmd := range cmds {
		names[cmd.Name] = true
	}
	assert.True(t, names["daemon shutdown"])
	assert.True(t, names["alpha show"])
	assert.True(t, names["show rib"])
}

// TestCommandContextNilServer verifies accessor methods return nil safely when Server is nil.
//
// VALIDATES: Nil-safe accessors return nil/zero when Server is not set.
// PREVENTS: Nil pointer panics in tests or handlers that don't need a full Server.
func TestCommandContextNilServer(t *testing.T) {
	ctx := &dispatch.CommandContext{}

	assert.Nil(t, ctx.Reactor(), "Reactor() should return nil when Server is nil")
	assert.Nil(t, ctx.Dispatcher(), "dispatch.Dispatcher() should return nil when Server is nil")
	assert.Nil(t, ctx.CommitManager(), "CommitManager() should return nil when Server is nil")
	assert.Nil(t, (&Server{}).Subscriptions(), "Subscriptions() should return nil when unset on Server")
}

// TestCommandContextAccessors verifies accessor methods delegate to Server fields correctly.
//
// VALIDATES: Accessor methods on dispatch.CommandContext return the corresponding Server fields.
// PREVENTS: Accessor methods returning wrong or stale values.
func TestCommandContextAccessors(t *testing.T) {
	reactor := &mockReactor{}
	dispatcher := dispatch.NewDispatcher()
	cm := transaction.NewCommitManager()
	subs := newSubscriptionManager()

	srv := &Server{
		reactor:       reactor,
		dispatcher:    dispatcher,
		commitManager: cm,
		subscriptions: subs,
	}

	ctx := &dispatch.CommandContext{Server: srv}

	assert.Equal(t, reactor, ctx.Reactor(), "Reactor() should return server's reactor")
	assert.Equal(t, dispatcher, ctx.Dispatcher(), "dispatch.Dispatcher() should return server's dispatcher")
	assert.Equal(t, cm, ctx.CommitManager(), "CommitManager() should return server's commitManager")
	assert.Equal(t, subs, srv.Subscriptions(), "Subscriptions() should return server's subscriptions")
}

// VALIDATES: AC-1 -- dispatch.CommandContext.Context uses request -> server -> background fallback.
// PREVENTS: request cancellation being dropped before dispatch reaches handlers.
func TestCommandContextContextFallback(t *testing.T) {
	serverCtx, serverCancel := context.WithCancel(t.Context())
	defer serverCancel()

	requestCtx, requestCancel := context.WithCancel(t.Context())
	defer requestCancel()

	srv := &Server{ctx: serverCtx}

	assert.Same(t, requestCtx, (&dispatch.CommandContext{Server: srv, RequestContext: requestCtx}).Context())
	assert.Same(t, serverCtx, (&dispatch.CommandContext{Server: srv}).Context())

	backgroundCtx := (&dispatch.CommandContext{}).Context()
	require.NotNil(t, backgroundCtx)
	assert.NoError(t, backgroundCtx.Err())
}

// VALIDATES: AC-2 -- subsystem dispatch derives child work from the caller context.
// PREVENTS: canceled callers still reaching subsystem RPC handlers through a new root context.
func TestDispatchSubsystemUsesCommandContextContext(t *testing.T) {
	t.Parallel()

	engineSide, subsystemSide := net.Pipe()
	t.Cleanup(func() { _ = engineSide.Close() })
	t.Cleanup(func() { _ = subsystemSide.Close() })

	proc := process.NewProcess(plugin.PluginConfig{Name: "test-subsystem"})
	proc.SetConn(muxPluginConn(t, engineSide))
	markProcessRunning(t, proc)

	handler := &SubsystemHandler{proc: proc, commands: []string{"show version"}}
	subsystemConn := ipc.NewPluginConn(subsystemSide, subsystemSide)

	readCtx, readCancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer readCancel()

	gotRequest := make(chan struct{}, 1)
	readErrCh := make(chan error, 1)
	go func() {
		_, err := subsystemConn.ReadRequest(readCtx)
		if err != nil {
			readErrCh <- err
			return
		}
		gotRequest <- struct{}{}
	}()

	parentCtx, cancelParent := context.WithCancel(context.Background())
	cancelParent()

	resp, err := dispatch.NewDispatcher().DispatchSubsystem(&dispatch.CommandContext{RequestContext: parentCtx}, handler, "show version")
	require.Error(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	if !strings.Contains(resp.Error, context.Canceled.Error()) {
		t.Fatalf("expected canceled error in response, got %q", resp.Error)
	}

	select {
	case <-gotRequest:
		t.Fatal("subsystem received a request despite canceled parent context")
	case readErr := <-readErrCh:
		assert.ErrorIs(t, readErr, context.DeadlineExceeded)
	case <-time.After(time.Second):
		t.Fatal("subsystem read did not complete")
	}
}

// TestDispatchSubsystemRefusesACommandNoLongerDeclared dispatches a command to
// a subsystem that does not declare it: the state a subsystem that starts again
// leaves when it declares its commands anew after Dispatch found it by the old
// ones.
//
// VALIDATES: the line is refused as an unknown command and nothing is sent;
// method: the subsystem reads its end of the connection until the engine closes
// it, so a command sent would be read as a request.
// PREVENTS: an operator's command panicking the daemon with "BUG: opererr.New
// called with an empty fix", because the line was judged as the command "".
func TestDispatchSubsystemRefusesACommandNoLongerDeclared(t *testing.T) {
	for name, declared := range map[string][]string{
		"declares nothing":         nil,
		"declares another command": {"show uptime"},
	} {
		t.Run(name, func(t *testing.T) {
			engineSide, subsystemSide := net.Pipe()
			t.Cleanup(func() { _ = engineSide.Close() })
			t.Cleanup(func() { _ = subsystemSide.Close() })
			proc := process.NewProcess(plugin.PluginConfig{Name: "test-subsystem"})
			proc.SetConn(muxPluginConn(t, engineSide))
			markProcessRunning(t, proc)
			handler := &SubsystemHandler{proc: proc, commands: declared}

			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			subsystemConn := ipc.NewPluginConn(subsystemSide, subsystemSide)
			read := make(chan error, 1)
			go func() {
				_, err := subsystemConn.ReadRequest(ctx)
				read <- err
			}()

			resp, err := dispatch.NewDispatcher().DispatchSubsystem(&dispatch.CommandContext{RequestContext: ctx}, handler, "show version")
			require.ErrorIs(t, err, dispatch.ErrUnknownCommand)
			assert.Nil(t, resp)
			assert.Contains(t, err.Error(), `unknown command "show version"`)

			require.NoError(t, engineSide.Close())
			assert.Error(t, <-read, "the subsystem read a request for a command it does not declare")
		})
	}
}

// VALIDATES: AC-2 -- plugin RPC routing derives timeout contexts from the caller context.
// PREVENTS: plugin execute-command requests surviving caller cancellation because they start from Background.
func TestRouteToProcessUsesParentContextTimeout(t *testing.T) {
	t.Parallel()

	engineSide, pluginSide := net.Pipe()
	t.Cleanup(func() { _ = engineSide.Close() })
	t.Cleanup(func() { _ = pluginSide.Close() })

	proc := process.NewProcess(plugin.PluginConfig{Name: "test-plugin"})
	proc.SetConn(muxPluginConn(t, engineSide))
	markProcessRunning(t, proc)

	cmd := &dispatch.RegisteredCommand{
		Name:      "plugin command",
		LowerName: "plugin command",
		Timeout:   time.Second,
		Process:   proc,
	}

	pluginConn := ipc.NewPluginConn(pluginSide, pluginSide)
	readCtx, readCancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer readCancel()

	gotRequest := make(chan struct{}, 1)
	readErrCh := make(chan error, 1)
	go func() {
		_, err := pluginConn.ReadRequest(readCtx)
		if err != nil {
			readErrCh <- err
			return
		}
		gotRequest <- struct{}{}
	}()

	parentCtx, cancelParent := context.WithCancel(context.Background())
	cancelParent()

	resp, err := dispatch.NewDispatcher().RouteToProcess(&dispatch.CommandContext{RequestContext: parentCtx}, cmd, nil, "*")
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	if !strings.Contains(resp.Error, context.Canceled.Error()) {
		t.Fatalf("expected canceled error in response, got %q", resp.Error)
	}

	select {
	case <-gotRequest:
		t.Fatal("plugin received a request despite canceled parent context")
	case readErr := <-readErrCh:
		assert.ErrorIs(t, readErr, context.DeadlineExceeded)
	case <-time.After(time.Second):
		t.Fatal("plugin read did not complete")
	}
}

// TestDispatcherPluginMatch verifies plugin command dispatch via the registry.
//
// VALIDATES: Plugin commands are matched by the dispatcher's plugin registry path.
// PREVENTS: Plugin commands unreachable through normal dispatch.
func TestDispatcherPluginMatch(t *testing.T) {
	d := dispatch.NewDispatcher()

	// Register plugin command with full prefix — plugins that handle
	// commands arriving via update-route RPC must include the verb and domain
	// prefix (e.g., "request bgp watchdog announce", not bare "announce").
	proc := process.NewProcess(plugin.PluginConfig{Name: "bgp-watchdog"})
	d.Registry().Register(proc, []dispatch.CommandDef{
		{Name: "request bgp watchdog announce"},
	})

	// Prefixed command matches (process not running → error, but not dispatch.ErrUnknownCommand)
	_, err := d.Dispatch(nil, "request bgp watchdog announce dnsr")
	require.Error(t, err)
	assert.False(t, errors.Is(err, dispatch.ErrUnknownCommand),
		"plugin command should match, got: %v", err)
}

// TestDispatcherCaseInsensitive verifies case handling.
//
// VALIDATES: Commands are matched case-insensitively.
//
// PREVENTS: Users typing "Alpha Show" failing when "alpha show" works.
func TestDispatcherCaseInsensitive(t *testing.T) {
	d := dispatch.NewDispatcher()

	called := false
	if err := d.Register("alpha show", func(ctx *dispatch.CommandContext, args command.ValidatedArgs) (*plugin.Response, error) {
		called = true
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}, ""); err != nil {
		t.Fatal(err)
	}

	// Should match regardless of case
	_, err := d.Dispatch(nil, "ALPHA SHOW")
	require.NoError(t, err)
	assert.True(t, called)

	called = false
	_, err = d.Dispatch(nil, "Alpha Show")
	require.NoError(t, err)
	assert.True(t, called)
}

// TestDispatchTypedSelectorMissingValue verifies keyworded selectors fail cleanly
// when the selector value is omitted.
func TestDispatchTypedSelectorMissingValue(t *testing.T) {
	d := dispatch.NewDispatcher()

	if err := d.RegisterWithOptions("show demo name detail", func(_ *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		t.Fatal("handler should not be called without selector value")
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}, "Show demo detail", dispatch.RegisterOptions{
		ArgDefs: []command.ArgDef{commandtest.Must(command.NewStringArg("name", nil, nil, command.ArgOptions{Mandatory: true}))},
	}); err != nil {
		t.Fatal(err)
	}

	ctx := &dispatch.CommandContext{}
	_, err := d.Dispatch(ctx, "show demo name detail")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "required argument missing: name")
	assert.Contains(t, err.Error(), "The command definition makes name mandatory and supplies no further explanation")
	assert.Contains(t, err.Error(), "\nfix: show demo name detail name <name>")
}

// demoSectionArg is the optional leaf the selector fixtures declare after
// their selector, which takes the word typed after the command. The selector
// leaf is filled by the value typed inside the path (HeadBound), so it takes
// no word of the tail: without this leaf the trailing word is one the command
// does not take, and the dispatcher refuses it.
func demoSectionArg() command.ArgDef {
	return commandtest.Must(command.NewStringArg("section", nil, nil, command.ArgOptions{}))
}

// TestDispatchTypedSelectorExtractsValue verifies generic typed selectors populate
// dispatch.CommandContext.Selector and still allow trailing handler args.
//
// VALIDATES: the value typed after the selector keyword inside the path fills
// the selector leaf, and the word after the command reaches the leaf the
// grammar declares for it, never the already-filled selector leaf.
// PREVENTS: a trailing word read as the selector's value.
func TestDispatchTypedSelectorExtractsValue(t *testing.T) {
	d := dispatch.NewDispatcher()

	var calledName, calledSection string
	var calledArgs []string
	if err := d.RegisterWithOptions("show demo name detail", func(ctx *dispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
		args := validated.Tokens()
		calledName = ctx.Selector("name")
		calledSection, _ = validated.Value("section")
		calledArgs = args
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}, "Show demo detail", dispatch.RegisterOptions{
		ArgDefs: []command.ArgDef{
			commandtest.Must(command.NewStringArg("name", nil, nil, command.ArgOptions{Mandatory: true})),
			demoSectionArg(),
		},
	}); err != nil {
		t.Fatal(err)
	}

	ctx := &dispatch.CommandContext{}
	resp, err := d.Dispatch(ctx, "show demo name node-1 detail counters")
	require.NoError(t, err)
	assert.Equal(t, "done", resp.Status)
	assert.Equal(t, "node-1", calledName)
	assert.Equal(t, "counters", calledSection)
	assert.Equal(t, []string{"counters"}, calledArgs)
}

// TestDispatchImplicitSelectorExtractsValue verifies the generic dispatcher can
// carry one positional selector between a resource token and a later action token.
//
// VALIDATES: the selector typed inside the path fills the selector leaf, and
// the word after the command reaches the leaf the grammar declares for it.
// PREVENTS: a trailing word read as the selector's value.
func TestDispatchImplicitSelectorExtractsValue(t *testing.T) {
	d := dispatch.NewDispatcher()

	var calledSelector, calledSection string
	var calledArgs []string
	if err := d.RegisterWithOptions("show demo entry detail", func(ctx *dispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
		args := validated.Tokens()
		calledSelector = ctx.Selector("selector")
		calledSection, _ = validated.Value("section")
		calledArgs = args
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}, "Show entry detail", dispatch.RegisterOptions{
		RequiresSelector: true,
		ArgDefs: []command.ArgDef{
			commandtest.Must(command.NewStringArg("selector", nil, nil, command.ArgOptions{Mandatory: true})),
			demoSectionArg(),
		},
	}); err != nil {
		t.Fatal(err)
	}

	ctx := &dispatch.CommandContext{}
	resp, err := d.Dispatch(ctx, "show demo entry node-1 detail counters")
	require.NoError(t, err)
	assert.Equal(t, "done", resp.Status)
	assert.Equal(t, "node-1", calledSelector)
	assert.Equal(t, "counters", calledSection)
	assert.Equal(t, []string{"counters"}, calledArgs)
}

// TestDispatchImplicitSelectorMissingValue verifies missing positional selectors
// fail cleanly for generic commands that require them.
func TestDispatchImplicitSelectorMissingValue(t *testing.T) {
	d := dispatch.NewDispatcher()

	if err := d.RegisterWithOptions("show demo entry detail", func(_ *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		t.Fatal("handler should not be called without selector")
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}, "Show entry detail", dispatch.RegisterOptions{
		RequiresSelector: true,
		ArgDefs:          []command.ArgDef{commandtest.Must(command.NewStringArg("selector", nil, nil, command.ArgOptions{Mandatory: true}))},
	}); err != nil {
		t.Fatal(err)
	}

	ctx := &dispatch.CommandContext{}
	_, err := d.Dispatch(ctx, "show demo entry detail")
	require.Error(t, err)
	assert.Equal(t, "show demo entry detail requires a selector\n"+
		"The command definition makes selector mandatory and supplies no further explanation\n"+
		"fix: show demo entry detail <selector>", err.Error())
}

// TestDispatchNoSelectorNeeded verifies commands without selectors dispatch normally.
func TestDispatchNoSelectorNeeded(t *testing.T) {
	d := dispatch.NewDispatcher()

	if err := d.RegisterWithOptions("show demo brief", func(ctx *dispatch.CommandContext, args command.ValidatedArgs) (*plugin.Response, error) {
		assert.Empty(t, ctx.Selector("name"))
		assert.Empty(t, ctx.Selector("selector"))
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}, "Show demo brief", dispatch.RegisterOptions{}); err != nil {
		t.Fatal(err)
	}

	ctx := &dispatch.CommandContext{}
	resp, err := d.Dispatch(ctx, "show demo brief")
	require.NoError(t, err)
	assert.Equal(t, "done", resp.Status)
}

// TestForwardToPluginNotRegistered verifies ForwardToPlugin returns error
// when the plugin command is not registered (plugin not running).
//
// VALIDATES: ForwardToPlugin returns wrapped dispatch.ErrUnknownCommand for missing commands.
// PREVENTS: Silent failures when proxy handlers call ForwardToPlugin before plugin starts.
func TestForwardToPluginNotRegistered(t *testing.T) {
	d := dispatch.NewDispatcher()

	resp, err := d.ForwardToPlugin(nil, "request bgp rib query-routes", nil, "*")
	require.Error(t, err)
	assert.Nil(t, resp)
	assert.True(t, errors.Is(err, dispatch.ErrUnknownCommand),
		"expected dispatch.ErrUnknownCommand, got: %v", err)
	assert.Contains(t, err.Error(), "request bgp rib query-routes")
}

// TestForwardToPluginRegistered verifies ForwardToPlugin finds registered commands.
// The process is not running, so routeToProcess fails — but the lookup succeeds.
//
// VALIDATES: ForwardToPlugin looks up commands by exact name in the registry.
// PREVENTS: Proxy handlers unable to reach plugin commands after registration.
func TestForwardToPluginRegistered(t *testing.T) {
	d := dispatch.NewDispatcher()

	// Register a plugin command (process not running)
	proc := process.NewProcess(plugin.PluginConfig{Name: "bgp-rib"})
	d.Registry().Register(proc, []dispatch.CommandDef{
		{Name: "request bgp rib query-routes"},
	})

	// ForwardToPlugin should find the command but fail because process isn't running
	resp, err := d.ForwardToPlugin(nil, "request bgp rib query-routes", nil, "*")
	require.Error(t, err)
	assert.False(t, errors.Is(err, dispatch.ErrUnknownCommand),
		"command should be found in registry, got: %v", err)
	// routeToProcess returns dispatch.ErrPluginProcessNotRunning
	assert.True(t, errors.Is(err, dispatch.ErrPluginProcessNotRunning),
		"expected dispatch.ErrPluginProcessNotRunning, got: %v", err)
	assert.Nil(t, resp)
}

// VALIDATES: builtin proxy handlers preserve caller cancellation when forwarding to plugins.
// PREVENTS: ForwardToPlugin re-rooting proxy commands at context.Background().
func TestForwardToPluginUsesParentContext(t *testing.T) {
	t.Parallel()

	engineSide, pluginSide := net.Pipe()
	t.Cleanup(func() { _ = engineSide.Close() })
	t.Cleanup(func() { _ = pluginSide.Close() })

	proc := process.NewProcess(plugin.PluginConfig{Name: "bgp-rib"})
	proc.SetConn(muxPluginConn(t, engineSide))
	markProcessRunning(t, proc)

	d := dispatch.NewDispatcher()
	d.Registry().Register(proc, []dispatch.CommandDef{
		{Name: "request bgp rib query-routes"},
	})

	pluginConn := ipc.NewPluginConn(pluginSide, pluginSide)
	readCtx, readCancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer readCancel()

	gotRequest := make(chan struct{}, 1)
	readErrCh := make(chan error, 1)
	go func() {
		_, err := pluginConn.ReadRequest(readCtx)
		if err != nil {
			readErrCh <- err
			return
		}
		gotRequest <- struct{}{}
	}()

	parentCtx, cancelParent := context.WithCancel(context.Background())
	cancelParent()

	resp, err := d.ForwardToPlugin(&dispatch.CommandContext{RequestContext: parentCtx}, "request bgp rib query-routes", nil, "*")
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	if !strings.Contains(resp.Error, context.Canceled.Error()) {
		t.Fatalf("expected canceled error in response, got %q", resp.Error)
	}

	select {
	case <-gotRequest:
		t.Fatal("plugin received a request despite canceled parent context")
	case readErr := <-readErrCh:
		assert.ErrorIs(t, readErr, context.DeadlineExceeded)
	case <-time.After(time.Second):
		t.Fatal("plugin read did not complete")
	}
}

// TestForwardToPluginBuiltinConflict verifies that registering a builtin
// with "show rib rpf" conflicts with a plugin command "show rib rpf".
// "rpf" is a real child of show rib, not a view: a builtin child named like a
// view of its parent (such as "status" on show rib) is refused at registration,
// before the plugin conflict this test is about could be reached.
//
// VALIDATES: Builtin proxy "show rib rpf" blocks plugin registration of same name.
// PREVENTS: Duplicate command name confusion in dispatch.
func TestForwardToPluginBuiltinConflict(t *testing.T) {
	d := dispatch.NewDispatcher()

	// Register builtin "show rib rpf" (the proxy handler)
	if err := d.Register("show rib rpf", func(_ *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}, "RIB reverse-path check"); err != nil {
		t.Fatal(err)
	}

	// Plugin tries to register same name -- should be rejected
	proc := process.NewProcess(plugin.PluginConfig{Name: "bgp-rib"})
	results := d.Registry().Register(proc, []dispatch.CommandDef{
		{Name: "show rib rpf"},
	})
	assert.False(t, results[0].OK, "plugin 'show rib rpf' should conflict with builtin 'show rib rpf'")
	assert.Contains(t, results[0].Error, "conflicts with builtin")
}

// mockAuthorizer implements aaa.Authorizer for testing.
type mockAuthorizer struct {
	allow bool
}

func (m *mockAuthorizer) Authorize(_, _, _ string, _ bool) bool {
	return m.allow
}

// TestDispatcherAuthorizationAllow verifies authorized commands execute.
//
// VALIDATES: AC-1 — dispatch.Dispatcher permits command when authorizer returns Allow.
// PREVENTS: Authorization blocking all commands.
func TestDispatcherAuthorizationAllow(t *testing.T) {
	d := dispatch.NewDispatcher()
	d.SetAuthorizer(&mockAuthorizer{allow: true})

	called := false
	if err := d.Register("alpha show", func(_ *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		called = true
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}, ""); err != nil {
		t.Fatal(err)
	}

	ctx := &dispatch.CommandContext{Username: "noc-user"}
	resp, err := d.Dispatch(ctx, "alpha show")
	require.NoError(t, err)
	assert.Equal(t, "done", resp.Status)
	assert.True(t, called)
}

// TestDispatcherAuthorizationDeny verifies denied commands return error.
//
// VALIDATES: AC-2 — dispatch.Dispatcher blocks command when authorizer returns Deny.
// PREVENTS: Authorization bypass allowing all commands.
func TestDispatcherAuthorizationDeny(t *testing.T) {
	d := dispatch.NewDispatcher()
	d.SetAuthorizer(&mockAuthorizer{allow: false})

	if err := d.Register("restart", func(_ *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		t.Fatal("handler should not be called when denied")
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}, ""); err != nil {
		t.Fatal(err)
	}

	ctx := &dispatch.CommandContext{Username: "noc-user"}
	resp, err := d.Dispatch(ctx, "restart")
	require.Error(t, err)
	assert.True(t, errors.Is(err, dispatch.ErrUnauthorized))
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, plugin.UnauthorizedMessage)
	assert.Contains(t, resp.Error, "restart", "the denial must name the command it refused")
}

// TestDispatcherNoAuthorizerAllowsAll verifies nil authorizer permits everything.
//
// VALIDATES: AC-5 — No authorizer set = all commands allowed.
// PREVENTS: Nil authorizer causing panics or denials.
func TestDispatcherNoAuthorizerAllowsAll(t *testing.T) {
	d := dispatch.NewDispatcher()
	// No SetAuthorizer call

	called := false
	if err := d.Register("restart", func(_ *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		called = true
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}, ""); err != nil {
		t.Fatal(err)
	}

	resp, err := d.Dispatch(nil, "restart")
	require.NoError(t, err)
	assert.Equal(t, "done", resp.Status)
	assert.True(t, called)
}

// TestDispatcherAuthorizationUsesReadOnly verifies ReadOnly flag is passed to authorizer.
//
// VALIDATES: ReadOnly flag from Command is used for section selection.
// PREVENTS: All commands evaluated against wrong section.
func TestDispatcherAuthorizationUsesReadOnly(t *testing.T) {
	d := dispatch.NewDispatcher()

	var capturedReadOnly bool
	d.SetAuthorizer(&readOnlyCapture{captured: &capturedReadOnly})

	if err := d.RegisterWithOptions("alpha show", func(_ *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}, "", dispatch.RegisterOptions{ReadOnly: true}); err != nil {
		t.Fatal(err)
	}

	if err := d.RegisterWithOptions("config set", func(_ *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}, "", dispatch.RegisterOptions{ReadOnly: false}); err != nil {
		t.Fatal(err)
	}

	ctx := &dispatch.CommandContext{Username: "user1"}

	// ReadOnly command
	resp, err := d.Dispatch(ctx, "alpha show")
	require.NoError(t, err)
	assert.Equal(t, "done", resp.Status)
	assert.True(t, capturedReadOnly, "alpha show should be ReadOnly=true")

	// Write command
	resp, err = d.Dispatch(ctx, "config set")
	require.NoError(t, err)
	assert.Equal(t, "done", resp.Status)
	assert.False(t, capturedReadOnly, "config set should be ReadOnly=false")
}

// VALIDATES: AC-8 -- daemon lifecycle commands are write commands for API read-only enforcement.
// PREVENTS: no-auth API callers running daemon reload/shutdown because the daemon prefix was treated as read-only.
func TestIsReadOnlyPathDaemonLifecycle(t *testing.T) {
	assert.True(t, dispatch.IsReadOnlyPath("show status"), "show status is read-only")

	for _, path := range []string{"request reload", "request shutdown", "request reboot", "request halt"} {
		t.Run(path, func(t *testing.T) {
			assert.False(t, dispatch.IsReadOnlyPath(path), "%s mutates daemon state", path)
		})
	}
}

// VALIDATES: dispatch.IsReadOnlyPath answers for a verb exactly what command.Verbs says
// its role is, for every verb the registry holds.
// PREVENTS: the second verb list this function held until 2026-09-14, which
// named eight words where the registry names three reads. A verb added to
// command.Verbs, or a verb whose role changes there, moves this test with it,
// so a copy cannot grow back unnoticed
// (docs/architecture/cli/command-verbs.md, T-8).
func TestIsReadOnlyPathTracksTheVerbRegistry(t *testing.T) {
	reads := 0
	for verb, role := range command.Verbs {
		want := role == command.RoleRead
		if want {
			reads++
		}
		assert.Equal(t, want, dispatch.IsReadOnlyPath(verb+" anything"),
			"verb %q carries role %d, so dispatch.IsReadOnlyPath must answer %v", verb, role, want)
	}
	assert.Positive(t, reads, "the registry cannot hold zero read verbs")
	assert.True(t, dispatch.IsReadOnlyPath("resolve dns a"),
		"resolve carries command.RoleRead, so a read-only operator reaches it")
}

// VALIDATES: the legacy noun-first roots stay reads and hold no canonical verb.
// PREVENTS: a verb being spelled again inside dispatch.LegacyReadRoots, which would put
// the registry's answer and this map's answer in two places again.
func TestLegacyReadRootsHoldNoVerb(t *testing.T) {
	for root := range dispatch.LegacyReadRoots {
		assert.False(t, command.IsVerb(root),
			"%q is a canonical verb: its role belongs in command.Verbs, not here", root)
		assert.True(t, dispatch.IsReadOnlyPath(root+" anything"), "%q roots a read", root)
	}
}

// VALIDATES: AC-11 -- Daemon reload through dispatcher emits an audit record with actor, surface, and action.
// PREVENTS: Lifecycle operations bypassing the unified audit trail.
func TestDispatcherDaemonReloadAuditRecord(t *testing.T) {
	d := dispatch.NewDispatcher()
	if err := d.RegisterWithOptions("request reload", func(_ *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map{"result": "ok"}}, nil
	}, "reload", dispatch.RegisterOptions{AuditAction: audit.ActionDaemonReload}); err != nil {
		t.Fatal(err)
	}
	recorder, err := audit.NewMemory(100)
	require.NoError(t, err)
	d.SetAuditRecorder(recorder)

	resp, err := d.Dispatch(&dispatch.CommandContext{
		Username:   "alice",
		RemoteAddr: "192.0.2.10:2222",
		Surface:    audit.SSH,
	}, "request reload")

	require.NoError(t, err)
	require.NotNil(t, resp)
	entries := recorder.Query(audit.Filter{Action: audit.ActionDaemonReload})
	require.Len(t, entries, 1)
	assert.Equal(t, "alice", entries[0].Actor)
	assert.Equal(t, "192.0.2.10:2222", entries[0].RemoteAddr)
	assert.Equal(t, audit.SSH, entries[0].Surface)
	assert.Equal(t, audit.OutcomeSuccess, entries[0].Outcome)
}

// readOnlyCapture captures the readOnly argument passed to Authorize.
type readOnlyCapture struct {
	captured *bool
}

func (r *readOnlyCapture) Authorize(_, _, _ string, readOnly bool) bool {
	*r.captured = readOnly
	return true
}

// TestDispatcherAuthorizationUsesUsername verifies Username from context is passed.
//
// VALIDATES: AC-12 — dispatch.CommandContext.Username passed to authorizer.
// PREVENTS: Authorization using wrong or empty username.
func TestDispatcherAuthorizationUsesUsername(t *testing.T) {
	d := dispatch.NewDispatcher()

	var capturedUsername string
	d.SetAuthorizer(&usernameCapture{captured: &capturedUsername})

	if err := d.Register("alpha show", func(_ *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}, ""); err != nil {
		t.Fatal(err)
	}

	ctx := &dispatch.CommandContext{Username: "admin-user"}
	resp, err := d.Dispatch(ctx, "alpha show")
	require.NoError(t, err)
	assert.Equal(t, "done", resp.Status)
	assert.Equal(t, "admin-user", capturedUsername)
}

// usernameCapture captures the username argument passed to Authorize.
type usernameCapture struct {
	captured *string
}

func (u *usernameCapture) Authorize(username, _, _ string, _ bool) bool {
	*u.captured = username
	return true
}

// TestDispatcherWithAuthzStore verifies the authz.Store integrates with the dispatcher.
// This is the wiring test: authz.Store satisfies server.Authorizer and controls dispatch.
//
// VALIDATES: AC-3 — authz.Store plugs into dispatch.Dispatcher as Authorizer.
// PREVENTS: Type mismatch or interface incompatibility at integration boundary.
func TestDispatcherWithAuthzStore(t *testing.T) {
	store := authz.NewStore()

	// Create a restrictive profile: allow "alpha show", deny everything else
	store.AddProfile(authz.Profile{
		Name: "noc",
		Run: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: "alpha show"},
			},
		},
		Edit: authz.Section{Default: authz.Deny},
	})
	store.AssignProfiles("operator", []string{"noc"})

	d := dispatch.NewDispatcher()
	d.SetAuthorizer(authz.StoreAuthorizer{Store: store})

	showCalled := false
	if err := d.RegisterWithOptions("alpha show", func(_ *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		showCalled = true
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}, "", dispatch.RegisterOptions{ReadOnly: true}); err != nil {
		t.Fatal(err)
	}

	restartCalled := false
	if err := d.RegisterWithOptions("restart", func(_ *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		restartCalled = true
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}, "", dispatch.RegisterOptions{ReadOnly: true}); err != nil {
		t.Fatal(err)
	}

	ctx := &dispatch.CommandContext{Username: "operator"}

	// Allowed command
	resp, err := d.Dispatch(ctx, "alpha show")
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	assert.True(t, showCalled)

	// Denied command
	resp, err = d.Dispatch(ctx, "restart")
	require.Error(t, err)
	assert.True(t, errors.Is(err, dispatch.ErrUnauthorized))
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.False(t, restartCalled)

	// Empty username denied when user assignments exist (fail closed)
	noAuthCtx := &dispatch.CommandContext{Username: ""}
	_, err = d.Dispatch(noAuthCtx, "restart")
	require.Error(t, err)
	assert.True(t, errors.Is(err, dispatch.ErrUnauthorized))

	// Unassigned user denied when user assignments exist (fail closed)
	unknownCtx := &dispatch.CommandContext{Username: "unknown-user"}
	_, err = d.Dispatch(unknownCtx, "restart")
	require.Error(t, err)
	assert.True(t, errors.Is(err, dispatch.ErrUnauthorized))
}

// TestDispatcherAuthorizationAppliesToPluginCommands verifies that authorization
// is checked for commands that reach the plugin path rather than a builtin
// handler. The command is registered as a plugin command (not a builtin), so a
// denial here proves the check happens before the dispatcher routes to the
// plugin process, not that the command was simply unrecognized.
//
// VALIDATES: AC-4 — Authorization applies to all command paths, not just builtins.
// PREVENTS: Authorization bypass by sending plugin/subsystem commands, which skip
//
//	the builtin authorization check in Dispatch.
func TestDispatcherAuthorizationAppliesToPluginCommands(t *testing.T) {
	d := dispatch.NewDispatcher()
	d.SetAuthorizer(&mockAuthorizer{allow: false})

	// Register as a PLUGIN command, so it resolves on the plugin path and is not
	// a builtin. Authorization must still deny it before it routes to the process.
	const pluginCmd = "show custom-probe"
	proc := process.NewProcess(plugin.PluginConfig{Name: "test-proc"})
	results := d.Registry().Register(proc, []dispatch.CommandDef{
		{Name: pluginCmd},
	})
	require.Len(t, results, 1)
	require.True(t, results[0].OK, "plugin command registration must succeed: %s", results[0].Error)

	ctx := &dispatch.CommandContext{Username: "noc-user"}
	resp, err := d.Dispatch(ctx, pluginCmd)
	require.Error(t, err)
	assert.True(t, errors.Is(err, dispatch.ErrUnauthorized))
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, plugin.UnauthorizedMessage)
}

// TestDispatcherUnknownCommandNotReportedAsUnauthorized verifies that a command
// registered nowhere reports dispatch.ErrUnknownCommand even when the authorizer denies
// everything. Nothing can execute, so there is no authorization to bypass, and
// reporting a denial would send an operator to debug their RBAC profile for what
// is really a typo.
//
// VALIDATES: A denial message means "your profile blocked this", not "no such command".
// PREVENTS: Every typo coming back as "restricted by access control" for read-only
//
//	profiles, whose Edit section denies this path by default.
func TestDispatcherUnknownCommandNotReportedAsUnauthorized(t *testing.T) {
	d := dispatch.NewDispatcher()
	d.SetAuthorizer(&mockAuthorizer{allow: false})

	ctx := &dispatch.CommandContext{Username: "noc-user"}
	_, err := d.Dispatch(ctx, "no such command anywhere")
	require.Error(t, err)
	assert.True(t, errors.Is(err, dispatch.ErrUnknownCommand), "want dispatch.ErrUnknownCommand, got %v", err)
	assert.False(t, errors.Is(err, dispatch.ErrUnauthorized), "a command that exists nowhere is not an authorization failure")
}

// fakeAccountant records accounting calls for testing.
type fakeAccountant struct {
	starts       []string // commands that triggered START
	stops        []string // commands that triggered STOP
	startUsers   []string
	startRemotes []string
	stopUsers    []string
	stopRemotes  []string
}

func (f *fakeAccountant) CommandStart(username, remoteAddr, command string) string {
	f.starts = append(f.starts, command)
	f.startUsers = append(f.startUsers, username)
	f.startRemotes = append(f.startRemotes, remoteAddr)
	return "task-1"
}

func (f *fakeAccountant) CommandStop(_, username, remoteAddr, command string) {
	f.stops = append(f.stops, command)
	f.stopUsers = append(f.stopUsers, username)
	f.stopRemotes = append(f.stopRemotes, remoteAddr)
}

// TestDispatcherAccountingHook verifies that the accounting hook is called on command dispatch.
//
// VALIDATES: AC-8 -- accounting START/STOP records sent around command execution.
// PREVENTS: accounting hook never firing after being wired.
func TestDispatcherAccountingHook(t *testing.T) {
	d := dispatch.NewDispatcher()
	acct := &fakeAccountant{}
	d.SetAccountingHook(acct)

	if err := d.Register("show version", func(_ *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map{"version": "v1.0"}}, nil
	}, "Show version"); err != nil {
		t.Fatal(err)
	}

	ctx := &dispatch.CommandContext{Username: "admin", RemoteAddr: "10.0.0.1:12345"}
	resp, err := d.Dispatch(ctx, "show version")

	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	assert.Equal(t, []string{"show version"}, acct.starts, "START should fire before handler")
	assert.Equal(t, []string{"show version"}, acct.stops, "STOP should fire after handler")
}

// RFC requirement: RFC8907-8.3-4 positive -- commands without a username are accounted as entered, without inventing an authenticated identity.
func TestDispatcherAccountingWithoutUsername(t *testing.T) {
	d := dispatch.NewDispatcher()
	acct := &fakeAccountant{}
	d.SetAccountingHook(acct)

	if err := d.Register("show version", func(_ *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}, "Show version"); err != nil {
		t.Fatal(err)
	}

	// An absent identity is distinct from an absent command.
	for _, ctx := range []*dispatch.CommandContext{{}, nil} {
		_, err := d.Dispatch(ctx, "show version")
		require.NoError(t, err)
	}
	assert.Equal(t, []string{"show version", "show version"}, acct.starts)
	assert.Equal(t, []string{"show version", "show version"}, acct.stops)
	assert.Equal(t, []string{"", ""}, acct.startUsers)
}

// TestDispatcherAccountingNilHook verifies commands work without an accounting hook.
//
// VALIDATES: AC-5 -- no accounting hook = no crash, normal operation.
// PREVENTS: nil pointer dereference when accounting is disabled.
func TestDispatcherAccountingNilHook(t *testing.T) {
	d := dispatch.NewDispatcher()
	// No accounting hook set.

	if err := d.Register("show version", func(_ *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}, "Show version"); err != nil {
		t.Fatal(err)
	}

	ctx := &dispatch.CommandContext{Username: "admin"}
	resp, err := d.Dispatch(ctx, "show version")

	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)
}

// TestDispatcherBeginAccounting verifies non-Dispatch command paths can share
// the same accounting hook as normal command dispatch.
//
// VALIDATES: streaming handlers can emit AAA START/STOP records.
// PREVENTS: SSH streaming commands bypassing TACACS+ accounting.
func TestDispatcherBeginAccounting(t *testing.T) {
	d := dispatch.NewDispatcher()
	acct := &fakeAccountant{}
	d.SetAccountingHook(acct)

	ctx := &dispatch.CommandContext{Username: "admin", RemoteAddr: "10.0.0.1:12345"}
	stop := d.BeginAccounting(ctx, "monitor event")
	assert.Equal(t, []string{"monitor event"}, acct.starts)
	assert.Equal(t, []string{"admin"}, acct.startUsers)
	assert.Equal(t, []string{"10.0.0.1:12345"}, acct.startRemotes)
	assert.Empty(t, acct.stops)

	stop()
	assert.Equal(t, []string{"monitor event"}, acct.stops)
}

// RFC requirement: RFC8907-8.3-4 negative -- denied, unknown and malformed commands cannot bypass accounting at the dispatch entry point.
func TestDispatcherAccountsRefusedCommands(t *testing.T) {
	for _, input := range []string{"show version", "unknown command", `show \\bad`} {
		d := dispatch.NewDispatcher()
		acct := &fakeAccountant{}
		d.SetAccountingHook(acct)
		d.SetAuthorizer(&mockAuthorizer{allow: false})
		if err := d.Register("show version", func(_ *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
			t.Fatal("denied handler ran")
			return nil, errors.New("denied handler ran")
		}, ""); err != nil {
			t.Fatal(err)
		}
		_, err := d.Dispatch(&dispatch.CommandContext{Username: "alice"}, input)
		require.Error(t, err)
		assert.Equal(t, []string{input}, acct.starts)
		assert.Equal(t, []string{input}, acct.stops)
	}
}

// The same context can be reused or updated by a handler. STOP retains the
// identity under which START was issued.
func TestDispatcherAccountingCapturesIdentityAtEntry(t *testing.T) {
	d := dispatch.NewDispatcher()
	acct := &fakeAccountant{}
	d.SetAccountingHook(acct)
	ctx := &dispatch.CommandContext{Username: "alice", RemoteAddr: "192.0.2.1"}
	stop := d.BeginAccounting(ctx, "show version")
	ctx.Username = "bob"
	ctx.RemoteAddr = "192.0.2.2"
	stop()
	assert.Equal(t, []string{"alice"}, acct.startUsers)
	assert.Equal(t, []string{"192.0.2.1"}, acct.startRemotes)
	assert.Equal(t, []string{"show version"}, acct.stops)
	assert.Equal(t, []string{"alice"}, acct.stopUsers)
	assert.Equal(t, []string{"192.0.2.1"}, acct.stopRemotes)
}

// TestDispatcherArgValidation verifies that valid args pass and invalid args are rejected
// when ArgDefs are configured on a command.
//
// VALIDATES: AC-7, AC-8 -- valid args pass, invalid enum rejected before handler.
func TestDispatcherArgValidation(t *testing.T) {
	d := dispatch.NewDispatcher()

	var called bool
	handler := func(ctx *dispatch.CommandContext, args command.ValidatedArgs) (*plugin.Response, error) {
		called = true
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}

	if err := d.RegisterWithOptions("test arg validation", handler, "Show goroutines", dispatch.RegisterOptions{
		ReadOnly: true,
		ArgDefs: []command.ArgDef{
			commandtest.Must(command.NewEnumArg("mode", []string{"blocked", "full", "summary"}, command.ArgOptions{})),
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Valid enum arg.
	called = false
	resp, err := d.Dispatch(nil, "test arg validation summary")
	require.NoError(t, err)
	assert.Equal(t, "done", resp.Status)
	assert.True(t, called)

	// Invalid enum arg.
	called = false
	resp, err = d.Dispatch(nil, "test arg validation invalid")
	require.Error(t, err)
	assert.False(t, called)
	assert.Contains(t, resp.Error, "invalid")
}

// TestDispatcherKeywordExtraction verifies keyword-value pair matching.
//
// VALIDATES: AC-13, AC-14 -- keyword-value pairs matched and validated.
func TestDispatcherKeywordExtraction(t *testing.T) {
	d := dispatch.NewDispatcher()

	var receivedArgs []string
	handler := func(ctx *dispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
		args := validated.Tokens()
		receivedArgs = args
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}

	if err := d.RegisterWithOptions("show ping", handler, "Ping", dispatch.RegisterOptions{
		ReadOnly: true,
		ArgDefs: []command.ArgDef{
			commandtest.Must(command.NewUintArg("count", 32, nil, command.ArgOptions{})),
			commandtest.Must(command.NewStringArg("dest", nil, nil, command.ArgOptions{})),
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Valid keyword-value pair.
	resp, err := d.Dispatch(nil, "show ping count 5")
	require.NoError(t, err)
	assert.Equal(t, "done", resp.Status)
	assert.Equal(t, []string{"count", "5"}, receivedArgs)

	// Missing value after keyword.
	_, err = d.Dispatch(nil, "show ping count")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "requires a value")
}

// TestDispatcherPositionalMatching verifies positional arg validation.
//
// Method: a synthetic command, at a path no production package declares
// anything on, takes one enum leaf. It must not borrow a real command's path:
// a production default selector or retired spelling on that path would judge
// the word before the leaf does.
//
// VALIDATES: AC-15 -- unmatched positional args validated against enum types.
func TestDispatcherPositionalMatching(t *testing.T) {
	d := dispatch.NewDispatcher()

	handler := func(ctx *dispatch.CommandContext, args command.ValidatedArgs) (*plugin.Response, error) {
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}

	if err := d.RegisterWithOptions("show fixture goroutines", handler, "Goroutines", dispatch.RegisterOptions{
		ReadOnly: true,
		ArgDefs: []command.ArgDef{
			commandtest.Must(command.NewEnumArg("mode", []string{"blocked", "full", "summary"}, command.ArgOptions{})),
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Valid positional.
	resp, err := d.Dispatch(nil, "show fixture goroutines blocked")
	require.NoError(t, err)
	assert.Equal(t, "done", resp.Status)

	// Invalid positional.
	resp, err = d.Dispatch(nil, "show fixture goroutines invalid")
	require.Error(t, err)
	assert.Contains(t, resp.Error, "invalid")
}

// TestDispatcherMixedArgs verifies mixed positional + keyword args.
//
// VALIDATES: AC-16 -- mixed positional and keyword args parsed correctly.
func TestDispatcherMixedArgs(t *testing.T) {
	d := dispatch.NewDispatcher()

	var receivedArgs []string
	handler := func(ctx *dispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
		args := validated.Tokens()
		receivedArgs = args
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}

	if err := d.RegisterWithOptions("show ping", handler, "Ping", dispatch.RegisterOptions{
		ReadOnly: true,
		ArgDefs: []command.ArgDef{
			commandtest.Must(command.NewUintArg("count", 32, nil, command.ArgOptions{})),
			commandtest.Must(command.NewStringArg("dest", nil, nil, command.ArgOptions{})),
			commandtest.Must(command.NewStringArg("timeout", nil, nil, command.ArgOptions{})),
		},
	}); err != nil {
		t.Fatal(err)
	}

	resp, err := d.Dispatch(nil, "show ping 192.168.1.1 count 5 timeout 3s")
	require.NoError(t, err)
	assert.Equal(t, "done", resp.Status)
	assert.Equal(t, []string{"192.168.1.1", "count", "5", "timeout", "3s"}, receivedArgs)
}

// TestDispatcherMandatoryMissing verifies that missing mandatory args are rejected.
//
// VALIDATES: AC-17 -- required argument missing rejected.
func TestDispatcherMandatoryMissing(t *testing.T) {
	d := dispatch.NewDispatcher()

	handler := func(ctx *dispatch.CommandContext, args command.ValidatedArgs) (*plugin.Response, error) {
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}

	if err := d.RegisterWithOptions("show tcp-check", handler, "TCP check", dispatch.RegisterOptions{
		ReadOnly: true,
		ArgDefs: []command.ArgDef{
			commandtest.Must(command.NewStringArg("host", nil, nil, command.ArgOptions{Mandatory: true})),
			commandtest.Must(command.NewUintArg("port", 16, nil, command.ArgOptions{Mandatory: true})),
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Missing mandatory args.
	_, err := d.Dispatch(nil, "show tcp-check")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "required argument missing")
	assert.Contains(t, err.Error(), "required argument missing: host")
	assert.Contains(t, err.Error(), "required argument missing: port")
	assert.Contains(t, err.Error(), "\nfix: show tcp-check host <host> port <port>")
}

// TestDispatcherNoArgDefsRefusesWords verifies a command that declares no
// leaf takes no word: the words typed after it are refused before its handler
// runs, with the line as typed and the command alone as the fix.
//
// VALIDATES: the leftover refusal (docs/architecture/api/commands.md, the
// Design decisions row on a word left over after a command's declared
// grammar) for a builtin with no ArgDefs.
// PREVENTS: a word the command never declared reaching a handler that ignores
// it, the pass-through this test pinned before that row.
func TestDispatcherNoArgDefsRefusesWords(t *testing.T) {
	d := dispatch.NewDispatcher()

	called := false
	handler := func(ctx *dispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
		called = true
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}

	if err := d.Register("show version", handler, "Show version"); err != nil {
		t.Fatal(err)
	}

	resp, err := d.Dispatch(nil, "show version anything goes here")
	require.Error(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, err.Error(), `"show version anything goes here" holds the words anything goes here, which show version does not take`)
	assert.Contains(t, err.Error(), "show version declares no argument or view that takes them")
	assert.Contains(t, err.Error(), "\nfix: show version")
	assert.False(t, called, "the handler must not run on a refused word")
}

// TestDispatcherArgValidationUnion verifies union type validation in the dispatcher.
//
// VALIDATES: AC-11, AC-12 -- union accepts enum and uint members.
func TestDispatcherArgValidationUnion(t *testing.T) {
	d := dispatch.NewDispatcher()

	var called bool
	handler := func(ctx *dispatch.CommandContext, args command.ValidatedArgs) (*plugin.Response, error) {
		called = true
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}

	if err := d.RegisterWithOptions("set system file-descriptors", handler, "Set FD limit", dispatch.RegisterOptions{
		ArgDefs: []command.ArgDef{
			commandtest.Must(command.NewUnionArg("limit", []command.ArgDef{commandtest.Must(command.NewUintArg("limit", 64, nil, command.ArgOptions{})), commandtest.Must(command.NewEnumArg("limit", []string{"max"}, command.ArgOptions{}))}, command.ArgOptions{})),
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Enum member.
	called = false
	resp, err := d.Dispatch(nil, "set system file-descriptors max")
	require.NoError(t, err)
	assert.True(t, called)
	assert.Equal(t, "done", resp.Status)

	// Uint member.
	called = false
	resp, err = d.Dispatch(nil, "set system file-descriptors 1024")
	require.NoError(t, err)
	assert.True(t, called)
	assert.Equal(t, "done", resp.Status)

	// Invalid.
	called = false
	resp, err = d.Dispatch(nil, "set system file-descriptors invalid")
	require.Error(t, err)
	assert.False(t, called)
	assert.Contains(t, resp.Error, "invalid")
}

// TestDispatcherDuplicateKeywordRejected verifies that duplicate keywords are rejected.
//
// VALIDATES: Review fix -- duplicate keywords like "count 5 count 10" are rejected.
func TestDispatcherDuplicateKeywordRejected(t *testing.T) {
	d := dispatch.NewDispatcher()

	handler := func(ctx *dispatch.CommandContext, args command.ValidatedArgs) (*plugin.Response, error) {
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}

	if err := d.RegisterWithOptions("show ping", handler, "Ping", dispatch.RegisterOptions{
		ReadOnly: true,
		ArgDefs: []command.ArgDef{
			commandtest.Must(command.NewUintArg("count", 32, nil, command.ArgOptions{})),
			commandtest.Must(command.NewStringArg("dest", nil, nil, command.ArgOptions{})),
		},
	}); err != nil {
		t.Fatal(err)
	}

	_, err := d.Dispatch(nil, "show ping count 5 count 10")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "duplicate keyword")
}

// TestDispatcherPositionalErrorMessage verifies that unmatched positional args
// produce a helpful error listing valid keywords when no enum/union exists.
//
// VALIDATES: Review fix -- positionalError lists keyword names instead of empty enum.
func TestDispatcherPositionalErrorMessage(t *testing.T) {
	d := dispatch.NewDispatcher()

	handler := func(ctx *dispatch.CommandContext, args command.ValidatedArgs) (*plugin.Response, error) {
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}

	if err := d.RegisterWithOptions("show ping", handler, "Ping", dispatch.RegisterOptions{
		ReadOnly: true,
		ArgDefs: []command.ArgDef{
			commandtest.Must(command.NewUintArg("count", 32, nil, command.ArgOptions{})),
			commandtest.Must(command.NewUintArg("timeout", 32, nil, command.ArgOptions{})),
		},
	}); err != nil {
		t.Fatal(err)
	}

	resp, err := d.Dispatch(nil, "show ping hello")
	require.Error(t, err)
	assert.Contains(t, resp.Error, "unexpected argument")
	assert.Contains(t, resp.Error, "count")
}

// TestPositionalErrorNamesTheOneOpenDefinition drives the refusal an operator
// reads when a command declares ONE value and the token does not fit its type.
//
// VALIDATES: the message states why the value was refused. `show route lookup`
// publishes `show route lookup <ip>`, a bare value with no keyword, so a
// message offering `ip` as a keyword names a spelling the grammar never asks
// for and drops the only fact the operator needs.
// PREVENTS: the regression declaring a typed leaf introduced. The handler's own
// netip.ParseAddr used to answer, and the keyword list replaced it with a list
// of one (plan/journal/guard-addition-drops-what-it-refuses.md).
func TestPositionalErrorNamesTheOneOpenDefinition(t *testing.T) {
	handler := func(ctx *dispatch.CommandContext, args command.ValidatedArgs) (*plugin.Response, error) {
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}

	d := dispatch.NewDispatcher()
	if err := d.RegisterWithOptions("show route lookup", handler, "Route lookup", dispatch.RegisterOptions{
		ReadOnly: true,
		ArgDefs: []command.ArgDef{
			commandtest.Must(command.NewStringArg("ip", nil, []*regexp.Regexp{regexp.MustCompile(`^[0-9a-fA-F:.]+$`)}, command.ArgOptions{Mandatory: true})),
		},
	}); err != nil {
		t.Fatal(err)
	}

	resp, err := d.Dispatch(nil, "show route lookup not-an-ip")
	require.Error(t, err)
	require.NotNil(t, resp)
	assert.Contains(t, resp.Error, `"not-an-ip"`, "the message names the value the operator typed")
	assert.Contains(t, resp.Error, `"not-an-ip" is not in the accepted format`, "the message states why it was refused")
	assert.Contains(t, resp.Error, "\nfix: show route lookup <", "the fix is the command with the placeholder in place of the value")
	assert.NotContains(t, resp.Error, "does not match expected pattern")
	assert.NotContains(t, resp.Error, "valid keywords", "a bare value slot has no keyword to offer")
}

// TestMissingMandatoryOutranksAnUnplaceableToken drives the refusal an operator
// reads when a call omits a mandatory value AND carries a keyword group the
// command's own grammar declares while its argument definitions do not hold it.
//
// VALIDATES: `show policy test peer <selector> update <hex>` is refused for the
// direction it omits. Two tokens sit against one open definition, so no token
// can be named as the direction the operator meant, and the missing argument is
// the only fault the dispatcher can state.
// PREVENTS: `invalid value "update", expected one of: import, export`, which
// refuses a token the operator typed correctly and leaves the fault they made
// unnamed. The opposite polarity is
// TestPositionalErrorNamesTheOneOpenDefinition, where one token stands against
// one open definition and the value refusal is the answer.
func TestMissingMandatoryOutranksAnUnplaceableToken(t *testing.T) {
	handler := func(ctx *dispatch.CommandContext, args command.ValidatedArgs) (*plugin.Response, error) {
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}

	d := dispatch.NewDispatcher()
	if err := d.RegisterWithOptions("show policy test peer", handler, "Policy dry run", dispatch.RegisterOptions{
		ReadOnly: true,
		ArgDefs: []command.ArgDef{
			commandtest.Must(command.NewStringArg("selector", nil, nil, command.ArgOptions{Mandatory: true})),
			commandtest.Must(command.NewEnumArg("direction", []string{"import", "export"}, command.ArgOptions{Mandatory: true})),
		},
	}); err != nil {
		t.Fatal(err)
	}
	// The keyword group the command's grammar declares beside its leaves, as
	// ze-policy-cmd.yang declares update on show policy test: the dispatcher
	// reads it from the model, so `update FFFF` is no word left over.
	withModelModifierGroups(t, "show policy test peer", map[string][]command.ArgDef{
		"update": {commandtest.Must(command.NewStringArg("hex", nil, nil, command.ArgOptions{Mandatory: true}))},
	})

	resp, err := d.Dispatch(nil, "show policy test peer test-peer update FFFF")
	require.Error(t, err)
	require.NotNil(t, resp)
	assert.Contains(t, resp.Error, "required argument missing: direction")
	assert.Contains(t, resp.Error, "The command definition makes direction mandatory and supplies no further explanation")
	assert.Contains(t, resp.Error, "\nfix: show policy test peer")
	assert.NotContains(t, resp.Error, "invalid value", "the handler's own keyword is not a refused value")
	assert.NotContains(t, resp.Error, "is not an accepted value", "the handler's own keyword is not a refused value")
	assert.NotContains(t, resp.Error, "is not in the accepted format", "the handler's own keyword is not a refused value")

	accepted, err := d.Dispatch(nil, "show policy test peer test-peer export update FFFF")
	require.NoError(t, err, "the documented form still reaches the handler")
	assert.Equal(t, plugin.StatusDone, accepted.Status)
}

// TestPositionalErrorSkipsAFilledDefinition proves the keyword list drops a
// definition that already holds a value.
//
// VALIDATES: positionalError reads the OPEN definitions. A filled one cannot
// take a second value, so naming it as a keyword advertises a spelling the
// dispatcher answers with "duplicate keyword".
func TestPositionalErrorSkipsAFilledDefinition(t *testing.T) {
	handler := func(ctx *dispatch.CommandContext, args command.ValidatedArgs) (*plugin.Response, error) {
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}

	d := dispatch.NewDispatcher()
	if err := d.RegisterWithOptions("show ping", handler, "Ping", dispatch.RegisterOptions{
		ReadOnly: true,
		ArgDefs: []command.ArgDef{
			commandtest.Must(command.NewUintArg("count", 32, nil, command.ArgOptions{})),
			commandtest.Must(command.NewUintArg("timeout", 32, nil, command.ArgOptions{})),
			commandtest.Must(command.NewUintArg("size", 32, nil, command.ArgOptions{})),
		},
	}); err != nil {
		t.Fatal(err)
	}

	resp, err := d.Dispatch(nil, "show ping count 5 hello")
	require.Error(t, err)
	require.NotNil(t, resp)
	assert.Contains(t, resp.Error, "unexpected argument")
	assert.NotContains(t, resp.Error, "count", "count already holds a value")
	assert.Contains(t, resp.Error, "timeout")
	assert.Contains(t, resp.Error, "size")
}

// TestTakesInlineSelector proves the predicate MCP relies on agrees with what
// Dispatch actually accepts, for both polarities.
//
// VALIDATES: TakesInlineSelector is true exactly when matchCommandTokens would
// consume an interior selector token, and Dispatch resolves the spliced form.
// PREVENTS: a command-string BUILDER (MCP) advertising or placing a peer
// selector on a command the dispatcher reads none for -- the defect that made
// every peer-scoped MCP tool emit `peer <sel> show bgp peer detail`.
func TestTakesInlineSelector(t *testing.T) {
	selectorDef := []command.ArgDef{commandtest.Must(command.NewStringArg("selector", nil, nil, command.ArgOptions{Mandatory: true}))}

	tests := []struct {
		name string
		cmd  *dispatch.Command
		want bool
	}{
		{"interior selector slot", &dispatch.Command{Name: "show bgp peer detail", ArgDefs: selectorDef}, true},
		{"two-token key with selector", &dispatch.Command{Name: "peer update", ArgDefs: selectorDef}, true},
		{"no mandatory string arg", &dispatch.Command{Name: "show bgp health"}, false},
		{"single token has no interior slot", &dispatch.Command{Name: "announce", ArgDefs: selectorDef}, false},
		{"selector name is itself a key token", &dispatch.Command{Name: "show vpn ipsec peer selector", ArgDefs: selectorDef}, false},
		{"ambiguous: two mandatory string args", &dispatch.Command{
			Name: "request cache forward",
			ArgDefs: []command.ArgDef{
				commandtest.Must(command.NewStringArg("id", nil, nil, command.ArgOptions{Mandatory: true})),
				commandtest.Must(command.NewStringArg("selector", nil, nil, command.ArgOptions{Mandatory: true})),
			},
		}, false},
		{"nil command", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, tt.cmd.TakesInlineSelector())
		})
	}

	// The predicate is only useful if the spliced form really dispatches, so
	// drive it through Dispatch rather than trusting the boolean alone.
	d := dispatch.NewDispatcher()
	var gotSelector string
	if err := d.RegisterWithOptions("show bgp peer detail", func(ctx *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		gotSelector = ctx.PeerSelector()
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}, "Peer detail", dispatch.RegisterOptions{ArgDefs: selectorDef}); err != nil {
		t.Fatal(err)
	}

	ctx := &dispatch.CommandContext{}
	resp, err := d.Dispatch(ctx, "show bgp peer 10.0.0.1 detail")
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	assert.Equal(t, "10.0.0.1", gotSelector)
}

// TestResolveSinglePeer proves the selector resolution the peer-scoped commands
// share: a configured NAME resolves, an address still resolves, the wildcard and
// every exclusion form are refused by name, and an unmatched or ambiguous
// selector fails with the value quoted.
//
// The two-peer fixture is load-bearing for the exclusion rows. With exactly two
// peers "!edge1" matches exactly one peer, so the ambiguity branch would NOT
// catch it: without the explicit refusal it resolves cleanly and hands the
// caller the WRONG peer. That is the shape the refusal exists to stop, and a
// three-peer fixture would hide it behind an ambiguity error.
//
// VALIDATES: dispatch.ResolveSinglePeer accepts every selector form the YANG leaf
// advertises (an address, a peer name or an AS pattern), returns exactly one peer or a named error, and
// refuses set-valued selectors (`*`, `!<sel>`) rather than resolving them.
// PREVENTS: two regressions. (1) the one this replaced --
// raw/pause/resume/clear-soft/remove calling netip.ParseAddr on the selector, so
// `send bgp peer1 raw ...` was rejected with "invalid peer address" even though
// peer1 is the configured peer's name. (2) the INVERSION that shipped with it:
// selectorMatchesPeer dropped the exclude flag on the name and ASN arms, so
// `delete bgp peer !edge1` resolved to edge1 -- deleting exactly the peer the
// operator asked to spare.
func TestResolveSinglePeer(t *testing.T) {
	edge1 := netip.MustParseAddr("10.0.0.1")
	edge2 := netip.MustParseAddr("10.0.0.2")
	srv := &Server{reactor: &mockReactor{peers: []plugin.PeerInfo{
		{Address: edge1, Name: "edge1", PeerAS: rpc.RemoteASOf(65001)},
		{Address: edge2, Name: "edge2", PeerAS: rpc.RemoteASOf(65002)},
	}}}

	tests := []struct {
		name     string
		selector string
		want     netip.Addr
		wantErr  error
		errHas   string
	}{
		{"configured peer name", "edge1", edge1, nil, ""},
		{"other peer name", "edge2", edge2, nil, ""},
		{"ip literal still works", "10.0.0.1", edge1, nil, ""},
		{"asn selector", "as65002", edge2, nil, ""},
		{"wildcard refused", "*", netip.Addr{}, dispatch.ErrNoSpecificPeer, `"*"`},
		{"empty refused", "", netip.Addr{}, dispatch.ErrNoSpecificPeer, `"*"`},
		{"unknown name", "nope", netip.Addr{}, dispatch.ErrNoPeerMatchesSelector, `"nope"`},
		// An address that matches no current peer passes through: the handler
		// downstream owns "no such peer". Only a non-address selector must
		// resolve here, since nothing downstream could interpret one.
		{"unknown address passes through", "192.0.2.9", netip.MustParseAddr("192.0.2.9"), nil, ""},
		{"ambiguous glob", "10.0.0.*", netip.Addr{}, dispatch.ErrAmbiguousPeerSelector, `"10.0.0.*"`},
		// Exclusion selectors name a SET. Each of these would otherwise resolve
		// to exactly one peer in this two-peer topology -- the wrong one for the
		// name/ASN arms, the complement for the address/glob arms -- and would
		// change meaning the day a third peer is configured.
		{"exclude by name refused", "!edge1", netip.Addr{}, dispatch.ErrExcludePeerSelector, `"!edge1"`},
		{"exclude by asn refused", "!as65001", netip.Addr{}, dispatch.ErrExcludePeerSelector, `"!as65001"`},
		{"exclude by address refused", "!10.0.0.1", netip.Addr{}, dispatch.ErrExcludePeerSelector, `"!10.0.0.1"`},
		{"exclude by glob refused", "!10.0.0.2*", netip.Addr{}, dispatch.ErrExcludePeerSelector, `"!10.0.0.2*"`},
		// Parse rejects "!*" outright, so ParseDefault falls back to
		// PeerName("!*") and IsExclude() is false. The raw-string half of the
		// guard is what refuses it with usable advice instead of sending the
		// operator to look for a peer named "!*".
		{"exclude-all refused", "!*", netip.Addr{}, dispatch.ErrExcludePeerSelector, `"!*"`},
		{"bare bang refused", "!", netip.Addr{}, dispatch.ErrExcludePeerSelector, `"!"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := &dispatch.CommandContext{Server: srv, Peer: tt.selector}
			got, resp, err := dispatch.ResolveSinglePeer(ctx, "raw")
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				require.NotNil(t, resp)
				assert.Equal(t, plugin.StatusError, resp.Status)
				assert.Contains(t, resp.Error, tt.errHas, "error must quote the offending selector")
				assert.Contains(t, resp.Error, "raw", "error must name the action")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

// TestSelectorMatchesPeerPolarity pins the exclude flag on every selector kind
// the helper handles, INCLUDING the two arms Selector.Matches cannot answer.
//
// Why this exists separately from TestResolveSinglePeer: that test now refuses
// exclusion selectors before the helper ever runs, so it can no longer detect an
// inverted arm. The helper still claims, in its own doc comment, to mirror
// cmd/peer's filterPeersBySelectorValue -- and a claim of parity that nothing
// checks is how the inversion got in. Driving the helper directly keeps the
// claim honest for the next caller, who may well want the set semantics.
//
// VALIDATES: selectorMatchesPeer negates the KindName and KindASN comparisons
// when the selector carries "!", and defers to Selector.Matches (which negates
// internally) for the address-shaped kinds.
// PREVENTS: the shipped inversion -- `return p.Name == sel.NameValue()` and
// `return p.PeerAS == sel.ASNValue()` discarding the exclude flag, so "!edge1"
// matched edge1 and "!as65001" matched the peer inside AS 65001.
func TestSelectorMatchesPeerPolarity(t *testing.T) {
	edge1 := plugin.PeerInfo{Address: netip.MustParseAddr("10.0.0.1"), Name: "edge1", PeerAS: rpc.RemoteASOf(65001)}
	edge2 := plugin.PeerInfo{Address: netip.MustParseAddr("10.0.0.2"), Name: "edge2", PeerAS: rpc.RemoteASOf(65002)}

	tests := []struct {
		name      string
		selector  string
		wantEdge1 bool
		wantEdge2 bool
	}{
		{"name includes only its own peer", "edge1", true, false},
		{"excluded name spares its own peer", "!edge1", false, true},
		{"asn includes only its own peer", "as65001", true, false},
		{"excluded asn spares its own peer", "!as65001", false, true},
		{"address includes only its own peer", "10.0.0.1", true, false},
		{"excluded address spares its own peer", "!10.0.0.1", false, true},
		{"glob includes matching peers", "10.0.0.*", true, true},
		{"excluded glob spares matching peers", "!10.0.0.*", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sel := selector.ParseDefault(tt.selector)
			assert.Equal(t, tt.wantEdge1, dispatch.SelectorMatchesPeer(sel, &edge1), "edge1 (as65001)")
			assert.Equal(t, tt.wantEdge2, dispatch.SelectorMatchesPeer(sel, &edge2), "edge2 (as65002)")
		})
	}
}

// TestDispatcherPositionalTypedLeaf covers the FIRST shape the positional
// matcher could not fill: a mandatory leaf whose YANG type is not a string.
//
// VALIDATES: a positional token is offered to every ArgKind, so `show tcp-check
// <host> <port> timeout <t>` fills the uint16 `port` leaf and dispatches.
// PREVENTS: the shipped Phase 2 loop, which tested only ArgEnum/ArgUnion/
// ArgString. The numeric token skipped `port` (uint), landed on the next
// STRING leaf (`source`), and Phase 3 then rejected the fully-formed command
// with "required argument missing: port".
func TestDispatcherPositionalTypedLeaf(t *testing.T) {
	d := dispatch.NewDispatcher()

	var receivedArgs []string
	handler := func(_ *dispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
		args := validated.Tokens()
		receivedArgs = args
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}

	// Same ArgDef shape the YANG produces for `show tcp-check`
	// (internal/plugins/diag/yang/ze-diag-cmd.yang): two mandatory leaves, the
	// second of them a uint16, followed by two optional string leaves.
	if err := d.RegisterWithOptions("show tcp-check", handler, "TCP check", dispatch.RegisterOptions{
		ReadOnly: true,
		ArgDefs: []command.ArgDef{
			commandtest.Must(command.NewStringArg("host", nil, nil, command.ArgOptions{Mandatory: true})),
			commandtest.Must(command.NewUintArg("port", 16, nil, command.ArgOptions{Mandatory: true})),
			commandtest.Must(command.NewStringArg("source", nil, nil, command.ArgOptions{})),
			commandtest.Must(command.NewStringArg("timeout", nil, nil, command.ArgOptions{})),
		},
	}); err != nil {
		t.Fatal(err)
	}

	resp, err := d.Dispatch(nil, "show tcp-check 127.0.0.1 1 timeout 2s")
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, "done", resp.Status)
	assert.Equal(t, []string{"127.0.0.1", "1", "timeout", "2s"}, receivedArgs,
		"the handler still owns the raw tail; matching must not rewrite it")

	// The mandatory typed leaf is still REQUIRED: filling it positionally must
	// not turn Phase 3 into a rubber stamp.
	receivedArgs = nil
	_, err = d.Dispatch(nil, "show tcp-check 127.0.0.1")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "required argument missing: port")
	assert.Contains(t, err.Error(), "The command definition makes port mandatory and supplies no further explanation")
	assert.Contains(t, err.Error(), "\nfix: show tcp-check 127.0.0.1 port <port>")
	assert.Nil(t, receivedArgs)

	// Out-of-range values are still rejected by the leaf's own type.
	_, err = d.Dispatch(nil, "show tcp-check 127.0.0.1 65536")
	require.Error(t, err)
}

// TestDispatcherPositionalPrefersMandatory pins the order the positional
// matcher offers a token in: a required leaf before an optional one.
//
// VALIDATES: an optional leaf that merely accepts the same lexical shape cannot
// starve a mandatory leaf of its value.
// PREVENTS: first-fit-in-declaration-order, which lets the optional `source`
// string swallow a token the mandatory `port` needed and then reports the
// command as incomplete.
func TestDispatcherPositionalPrefersMandatory(t *testing.T) {
	d := dispatch.NewDispatcher()

	handler := func(_ *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}

	// `source` is declared BEFORE the mandatory `port` and accepts any string,
	// so declaration order alone would bind the numeric token to it.
	if err := d.RegisterWithOptions("show demo probe", handler, "Probe", dispatch.RegisterOptions{
		ReadOnly: true,
		ArgDefs: []command.ArgDef{
			commandtest.Must(command.NewStringArg("source", nil, nil, command.ArgOptions{})),
			commandtest.Must(command.NewUintArg("port", 16, nil, command.ArgOptions{Mandatory: true})),
		},
	}); err != nil {
		t.Fatal(err)
	}

	resp, err := d.Dispatch(nil, "show demo probe 179")
	require.NoError(t, err)
	assert.Equal(t, "done", resp.Status)
}

// TestDispatchTerminalNounSelector covers the SECOND shape: a command whose own
// noun is the LAST key token, so its selector can only arrive as a trailing
// positional.
//
// VALIDATES: `delete bgp peer <selector>` reaches its handler with the selector
// applied to the command context.
// PREVENTS: the shipped guard. matchCommandTokens fills only INTERIOR selector
// slots (it needs a later key token to stop at), so a terminal noun yielded no
// selector at all and RequiresSelector rejected the documented form outright
// with "delete bgp peer requires a selector" -- the root cause of
// test/plugin/api-peer-remove.ci.
func TestDispatchTerminalNounSelector(t *testing.T) {
	d := dispatch.NewDispatcher()

	var gotPeer string
	var gotArgs []string
	handler := func(ctx *dispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
		args := validated.Tokens()
		gotPeer = ctx.PeerSelector()
		gotArgs = args
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}

	if err := d.RegisterWithOptions("delete bgp peer", handler, "Remove a peer", dispatch.RegisterOptions{
		RequiresSelector: true,
		ArgDefs:          []command.ArgDef{commandtest.Must(command.NewStringArg("selector", nil, nil, command.ArgOptions{Mandatory: true}))},
	}); err != nil {
		t.Fatal(err)
	}

	ctx := &dispatch.CommandContext{}
	resp, err := d.Dispatch(ctx, "delete bgp peer 127.0.0.1")
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, "done", resp.Status)
	assert.Equal(t, "127.0.0.1", gotPeer, "the trailing positional must reach the handler as the peer selector")
	assert.Equal(t, "127.0.0.1", ctx.Selector("selector"))
	assert.Equal(t, []string{"127.0.0.1"}, gotArgs,
		"the tail is still handed to the handler unchanged")

	// A configured peer NAME is a selector too, not only an address.
	ctx = &dispatch.CommandContext{}
	_, err = d.Dispatch(ctx, "delete bgp peer edge1")
	require.NoError(t, err)
	assert.Equal(t, "edge1", gotPeer)
}

// TestDispatchTerminalNounSelectorBoundaries fences the trailing-positional
// selector so it cannot swallow a payload the handler owns.
//
// VALIDATES: the selector is adopted ONLY from a lone trailing token, only for
// a command that requires a selector, and never over one supplied out of band.
// PREVENTS: the greedy reading of the same fix. The registrations below are
// synthetic: a single-token command carrying `leaf selector mandatory` whose
// real arguments are a multi-token route, which is the shape
// ze-cli-announce-cmd.yang declares under `send bgp`. Binding its FIRST
// positional would silently announce to a peer named "unicast".
func TestDispatchTerminalNounSelectorBoundaries(t *testing.T) {
	selectorDefs := []command.ArgDef{commandtest.Must(command.NewStringArg("selector", nil, nil, command.ArgOptions{Mandatory: true}))}

	t.Run("multi-token payload is not a selector", func(t *testing.T) {
		d := dispatch.NewDispatcher()
		if err := d.RegisterWithOptions("announce", func(_ *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
			t.Fatal("handler must not run without a selector")
			return &plugin.Response{Status: plugin.StatusDone}, nil
		}, "Announce", dispatch.RegisterOptions{RequiresSelector: true, ArgDefs: selectorDefs}); err != nil {
			t.Fatal(err)
		}

		_, err := d.Dispatch(&dispatch.CommandContext{}, "announce unicast 10.0.0.0/24 next-hop 192.0.2.1")
		require.Error(t, err)
		assert.Equal(t, "announce requires a selector\n"+
			"unicast 10.0.0.0/24 next-hop 192.0.2.1 are 4 values typed without a keyword, so none is taken as the selector."+
			" The command definition makes selector mandatory and supplies no further explanation\n"+
			"fix: announce <selector>", err.Error())
	})

	t.Run("no trailing token still reports the selector as missing", func(t *testing.T) {
		d := dispatch.NewDispatcher()
		if err := d.RegisterWithOptions("delete bgp peer", func(_ *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
			t.Fatal("handler must not run without a selector")
			return &plugin.Response{Status: plugin.StatusDone}, nil
		}, "Remove a peer", dispatch.RegisterOptions{RequiresSelector: true, ArgDefs: selectorDefs}); err != nil {
			t.Fatal(err)
		}

		_, err := d.Dispatch(&dispatch.CommandContext{}, "delete bgp peer")
		require.Error(t, err)
		assert.Equal(t, "delete bgp peer requires a selector\n"+
			"The command definition makes selector mandatory and supplies no further explanation\n"+
			"fix: delete bgp peer <selector>", err.Error())
	})

	t.Run("an out-of-band selector wins over the trailing token", func(t *testing.T) {
		d := dispatch.NewDispatcher()
		var gotPeer string
		var gotArgs []string
		if err := d.RegisterWithOptions("peer raw", func(ctx *dispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
			args := validated.Tokens()
			gotPeer = ctx.PeerSelector()
			gotArgs = args
			return &plugin.Response{Status: plugin.StatusDone}, nil
		}, "Raw bytes", dispatch.RegisterOptions{RequiresSelector: true, ArgDefs: selectorDefs}); err != nil {
			t.Fatal(err)
		}

		ctx := &dispatch.CommandContext{Peer: "10.0.0.9"}
		_, err := d.Dispatch(ctx, "peer raw deadbeef")
		require.NoError(t, err)
		assert.Equal(t, "10.0.0.9", gotPeer, "the caller-supplied selector must not be replaced by the payload")
		assert.Equal(t, []string{"deadbeef"}, gotArgs)
	})

	t.Run("a command that needs no selector is untouched", func(t *testing.T) {
		d := dispatch.NewDispatcher()
		var gotPeer string
		if err := d.RegisterWithOptions("show demo record", func(ctx *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
			gotPeer = ctx.PeerSelector()
			return &plugin.Response{Status: plugin.StatusDone}, nil
		}, "Record", dispatch.RegisterOptions{ReadOnly: true, ArgDefs: selectorDefs}); err != nil {
			t.Fatal(err)
		}

		ctx := &dispatch.CommandContext{}
		_, err := d.Dispatch(ctx, "show demo record whatever")
		require.NoError(t, err)
		assert.Equal(t, "*", gotPeer, "no RequiresSelector means no trailing-positional adoption")
	})
}

// noopHandler answers every dispatch-guard test that only cares about routing.
func noopHandler(_ *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return &plugin.Response{Status: plugin.StatusDone}, nil
}

// TestMatchBuiltinRefusesWhenLongerPathMatches verifies the longer-path rule
// that matchBuiltinTokens applies before it serves a match.
//
// VALIDATES: longerCommandPath sees a registered path past the tokens the
// parent claimed, and stops seeing one once the parent claimed them all.
//
// PREVENTS: a command registered at a short path swallowing a child another
// owner registered, which is how `show bgp rpki status` would reach
// handleBgpSummary and be rejected as an address family.
//
// A builtin child always sorts ahead of its parent, because its key is the
// parent key plus a suffix and updateSortedKeys orders by length. The rule is
// therefore exercised here at the guard, and end to end against plugin names in
// TestShowBgpDoesNotSwallowPluginSubcommands.
func TestMatchBuiltinRefusesWhenLongerPathMatches(t *testing.T) {
	d := dispatch.NewDispatcher()
	if err := d.Register("show demo", noopHandler, "Demo"); err != nil {
		t.Fatal(err)
	}
	if err := d.Register("show demo detail", noopHandler, "Demo detail"); err != nil {
		t.Fatal(err)
	}

	tokens := []string{"show", "demo", "detail"}
	assert.True(t, d.LongerCommandPath(tokens, 2), "the child path must be visible past the parent match")
	assert.False(t, d.LongerCommandPath(tokens, 3), "an exhausted input leaves no longer path to find")

	upper := []string{"SHOW", "DEMO", "DETAIL"}
	assert.True(t, d.LongerCommandPath(upper, 2), "registration keys are lowercase, so the walk must lower its tokens")
}

// TestMatchBuiltinServesWhenNoLongerPathMatches verifies the guard refuses
// nothing when the tokens reach no registered command past the match.
//
// VALIDATES: an ordinary command still resolves, with and without a sibling
// registered elsewhere in the tree.
//
// PREVENTS: R-1, a guard eager enough to break every command on the dispatch
// path it sits on.
func TestMatchBuiltinServesWhenNoLongerPathMatches(t *testing.T) {
	d := dispatch.NewDispatcher()
	if err := d.Register("show demo", noopHandler, "Demo"); err != nil {
		t.Fatal(err)
	}
	if err := d.Register("show other detail", noopHandler, "Other detail"); err != nil {
		t.Fatal(err)
	}

	cmd, args, _, ok := d.MatchBuiltinTokens([]string{"show", "demo"})
	require.True(t, ok, "an exact match must be served")
	require.NotNil(t, cmd)
	assert.Equal(t, "show demo", cmd.Name)
	assert.Empty(t, args)

	cmd, args, _, ok = d.MatchBuiltinTokens([]string{"show", "other", "detail"})
	require.True(t, ok, "a longer key that matches must be served by the walk itself")
	require.NotNil(t, cmd)
	assert.Equal(t, "show other detail", cmd.Name)
	assert.Empty(t, args)
}

// TestMatchBuiltinKeepsArgumentsForLeftoverValues verifies AC-4.
//
// VALIDATES: leftover tokens that name no registered command still reach the
// handler as arguments.
//
// PREVENTS: the naive rule the spec rejects, refusing any match that leaves
// tokens over. Leftovers are how every argument-taking command works, so that
// rule would break `show bgp ipv4`.
func TestMatchBuiltinKeepsArgumentsForLeftoverValues(t *testing.T) {
	d := dispatch.NewDispatcher()
	if err := d.Register("show demo summary", noopHandler, "Demo summary"); err != nil {
		t.Fatal(err)
	}

	cmd, args, _, ok := d.MatchBuiltinTokens([]string{"show", "demo", "summary", "ipv4"})
	require.True(t, ok, "a value argument must not be read as a command path")
	require.NotNil(t, cmd)
	assert.Equal(t, "show demo summary", cmd.Name)
	assert.Equal(t, []string{"ipv4"}, args)

	cmd, args, _, ok = d.MatchBuiltinTokens([]string{"show", "demo", "summary", "ipv4", "unicast"})
	require.True(t, ok, "two value arguments must not be read as a command path")
	require.NotNil(t, cmd)
	assert.Equal(t, []string{"ipv4", "unicast"}, args)
}

// TestShowBgpDoesNotSwallowPluginSubcommands verifies AC-2 and assumption A-1.
//
// VALIDATES: the guard sees PLUGIN-registered names, so a builtin `show bgp`
// refuses the match for each of the four plugin subtrees and the plugin
// fallback in Dispatch answers instead.
//
// PREVENTS: R-2. A guard reading d.commands alone passes every builtin test and
// still sends `show bgp rpki status` to handleBgpSummary, which rejects "rpki"
// as an address family.
func TestShowBgpDoesNotSwallowPluginSubcommands(t *testing.T) {
	d := dispatch.NewDispatcher()
	// The plugin registry holds no leaves: its commands' grammar is the model's.
	withModelFreeText(t, "show bgp rpki roa")
	if err := d.Register("show bgp", noopHandler, "BGP overview"); err != nil {
		t.Fatal(err)
	}
	if err := d.Register("show bgp peer list", noopHandler, "BGP peer list"); err != nil {
		t.Fatal(err)
	}

	proc := process.NewProcess(plugin.PluginConfig{Name: "bgp-subtrees"})
	results := d.Registry().Register(proc, []dispatch.CommandDef{
		{Name: "show bgp rpki status"},
		{Name: "show bgp rpki roa"},
		// The rpki plugin owns a command whose leaf token is the word
		// spec-cli-show-bgp-is-the-command retired from `show bgp`. It is here
		// because that spelling is the one a mistake would reach: the builtin
		// parent takes `summary` as its leftover token and answers
		// unknown-command for it (handleBgpOverview,
		// internal/component/bgp/plugins/cmd/peer/summary.go), so a guard that
		// missed this path would turn a working plugin command into that error.
		{Name: "show bgp rpki summary"},
		{Name: "show bgp rs status"},
		{Name: "show bgp rs peers"},
		{Name: "show bgp adj-rib-in"},
		{Name: "show bgp adj-rib-in status"},
		{Name: "show bgp healthcheck"},
	})
	for _, result := range results {
		require.True(t, result.OK, "%s: %s", result.Name, result.Error)
	}

	plugins := []string{
		"show bgp rpki status",
		"show bgp rpki summary",
		"show bgp rs peers",
		"show bgp adj-rib-in",
		"show bgp healthcheck",
		"show bgp rpki roa 10.0.0.0/24",
	}
	for _, input := range plugins {
		t.Run(input, func(t *testing.T) {
			_, _, _, ok := d.MatchBuiltinTokens(strings.Fields(input))
			assert.False(t, ok, "the builtin parent must refuse a path the plugin registry owns")

			_, err := d.Dispatch(nil, input)
			require.Error(t, err, "the plugin process is not running in this test")
			assert.ErrorIs(t, err, dispatch.ErrPluginProcessNotRunning,
				"the command must reach the plugin route, not the builtin handler")
		})
	}

	cmd, args, _, ok := d.MatchBuiltinTokens([]string{"show", "bgp"})
	require.True(t, ok, "the bare parent must still resolve")
	assert.Equal(t, "show bgp", cmd.Name)
	assert.Empty(t, args)

	cmd, args, _, ok = d.MatchBuiltinTokens([]string{"show", "bgp", "ipv4"})
	require.True(t, ok, "a family argument must still reach the overview handler")
	assert.Equal(t, "show bgp", cmd.Name)
	assert.Equal(t, []string{"ipv4"}, args)

	cmd, args, _, ok = d.MatchBuiltinTokens([]string{"show", "bgp", "peer", "list"})
	require.True(t, ok, "a longer builtin path must resolve to itself")
	assert.Equal(t, "show bgp peer list", cmd.Name)
	assert.Empty(t, args)
}

// TestGuardSeesSubsystemCommands verifies the third registry the guard reads.
//
// VALIDATES: a subsystem command below a builtin parent refuses the parent
// match, and a subsystem command that only shares a prefix does not.
//
// PREVENTS: a forked subsystem's command being swallowed by a parent container
// the way the plugin subtrees were.
func TestGuardSeesSubsystemCommands(t *testing.T) {
	d := dispatch.NewDispatcher()
	if err := d.Register("show demo", noopHandler, "Demo"); err != nil {
		t.Fatal(err)
	}

	manager := NewSubsystemManager()
	manager.handlers["forked"] = &SubsystemHandler{commands: []string{"show demo trace"}}

	assert.False(t, d.LongerCommandPath([]string{"show", "demo", "trace"}, 2),
		"an empty subsystem manager declares no command below the parent")

	d.SetSubsystems(manager)
	assert.True(t, d.LongerCommandPath([]string{"show", "demo", "trace"}, 2),
		"a subsystem command below the parent must refuse the parent match")
	assert.False(t, d.LongerCommandPath([]string{"show", "demo", "tracer"}, 2),
		"the subsystem comparison is exact, never a prefix")
}

// TestBuiltinPathsResolveToTheirOwnHandler verifies AC-1, AC-3 and AC-5 of
// spec-cli-dispatch-child-guard against the real YANG command tree.
//
// VALIDATES: assumption A-3. `container bgp` and `container ospf` each carry a
// ze:command and still have children, and every path under a command resolves
// to the command registered at that path: bare `show bgp` to ze-bgp:overview,
// and its child `show bgp peer` to ze-bgp:peers. A word no child takes
// (`show bgp ipv4`) reaches the parent as an argument; judging it is the
// tail judgment's job (judgeCommandTail, internal/component/command), which
// refuses it as left over, never the matcher's.
//
// PREVENTS: the parent command stealing a child path, and the guard refusing a
// parent whose leftover token is a value.
func TestBuiltinPathsResolveToTheirOwnHandler(t *testing.T) {
	loader, err := yang.DefaultLoader()
	require.NoError(t, err, "load YANG")

	wireToPaths := yang.WireMethodToPaths(loader)
	assert.Contains(t, wireToPaths["ze-bgp:overview"], "show bgp", "the container command must produce the bare path")
	assert.NotContains(t, wireToPaths["ze-bgp:overview"], "show bgp peer", "the child subject is not the parent's path")
	assert.Contains(t, wireToPaths["ze-bgp:peers"], "show bgp peer", "the peer subject must produce its own path")

	d := dispatch.NewDispatcher()
	if err := dispatch.LoadBuiltinsWithAliases(d, dispatch.AllBuiltinRPCs(), wireToPaths, yang.PathToDescription(loader), yang.PathToHelp(loader),
		yang.PathToArgDefs(loader), yang.BuildCommandTree(loader)); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		input string
		key   string
		args  []string
	}{
		{input: "show bgp", key: "show bgp"},
		{input: "show bgp ipv4", key: "show bgp", args: []string{"ipv4"}},
		{input: "show bgp peer", key: "show bgp peer"},
		{input: "show bgp peer ipv4", key: "show bgp peer", args: []string{"ipv4"}},
		{input: "show bgp update-delay", key: "show bgp update-delay"},
		{input: "show rib", key: "show rib"},
		{input: "show rib nexthop", key: "show rib nexthop"},
		{input: "show rib bgp", key: "show rib", args: []string{"bgp"}},
		{input: "show ospf", key: "show ospf"},
		{input: "show ospf instance", key: "show ospf instance"},
		{input: "show system ntp", key: "show system ntp"},
	}
	for _, tc := range cases {
		t.Run(tc.input, func(t *testing.T) {
			cmd, args, _, ok := d.MatchBuiltinTokens(strings.Fields(tc.input))
			require.True(t, ok, "must resolve to a builtin")
			require.NotNil(t, cmd)
			assert.Equal(t, tc.key, cmd.Name, "must resolve to the command registered at its own path")
			if len(tc.args) == 0 {
				assert.Empty(t, args)
				return
			}
			assert.Equal(t, tc.args, args)
		})
	}
}

// TestShowBgpSummaryIsNotRegistered verifies AC-4 and AC-10 of
// spec-cli-show-bgp-is-the-command against the real YANG command tree.
//
// VALIDATES: `show bgp summary` is no command. The YANG tree produces no path
// for it and no wire method of its own, so `./le cli list`, which reads the
// same WireMethodToPath map (internal/le/cli/list/register.go), cannot name
// it. Typed anyway, it matches `show bgp` and hands `summary` over as an
// argument, never as a command path. The dispatcher's tail judgment
// (judgeCommandTail, internal/component/command/tail_judgment.go) then runs it
// as `show bgp | summary`, because a lone view word after a command runs that
// view (docs/architecture/api/commands.md, the 2026-12-09 view-word row) and
// `show bgp` declares `| summary` (the third 2026-12-14 row). The same holds
// one level down: `show bgp peer summary` matches `show bgp peer` with
// `summary` as its argument.
//
// PREVENTS: the command surviving as a registered second spelling of
// `show bgp | summary`, with a wire method and a path of its own.
//
// The registration half of the retirement, the method gone from
// dispatch.AllBuiltinRPCs, is held by TestRegisteredWireMethods
// (internal/component/plugin/all/all_test.go) against its snapshot, because the
// handler registers in a package this one cannot import.
//
// The assertion below is the ONLY place in internal/ that still spells the
// retired method, and it spells it to prove it is gone.
func TestShowBgpSummaryIsNotRegistered(t *testing.T) {
	loader, err := yang.DefaultLoader()
	require.NoError(t, err, "load YANG")

	wireToPaths := yang.WireMethodToPaths(loader)
	assert.NotContains(t, wireToPaths, "ze-bgp:summary", "the wire method is retired")
	for method, paths := range wireToPaths {
		assert.NotContains(t, paths, "show bgp summary",
			"no wire method may produce the retired path (%s)", method)
	}

	d := dispatch.NewDispatcher()
	if err := dispatch.LoadBuiltinsWithAliases(d, dispatch.AllBuiltinRPCs(), wireToPaths, yang.PathToDescription(loader), yang.PathToHelp(loader),
		yang.PathToArgDefs(loader), yang.BuildCommandTree(loader)); err != nil {
		t.Fatal(err)
	}

	assert.Nil(t, d.Lookup("show bgp summary"), "no dispatcher key answers the retired path")

	cmd, args, _, ok := d.MatchBuiltinTokens([]string{"show", "bgp", "summary"})
	require.True(t, ok, "the tokens still reach a builtin: the parent")
	require.NotNil(t, cmd)
	assert.Equal(t, "show bgp", cmd.Name, "the parent takes the match")
	assert.Equal(t, []string{"summary"}, args, "`summary` arrives as an argument, not as a command path")

	assert.Nil(t, d.Lookup("show bgp peer summary"), "no dispatcher key answers summary below the peer subject")
	cmd, args, _, ok = d.MatchBuiltinTokens([]string{"show", "bgp", "peer", "summary"})
	require.True(t, ok, "the tokens reach a builtin: the peer subject")
	require.NotNil(t, cmd)
	assert.Equal(t, "show bgp peer", cmd.Name, "the peer subject takes the match")
	assert.Equal(t, []string{"summary"}, args, "`summary` arrives as an argument, not as a command path")
}

// unguardedMatch repeats the longest-prefix walk matchBuiltinTokens performs,
// with the longer-path guard left out. It is the control the AC-7 sweep
// compares against. A guard that changed an answer it must not change is then
// visible as a difference rather than as an absence.
func unguardedMatch(d *dispatch.Dispatcher, tokens []string) (*dispatch.Command, []string) {
	for _, key := range d.SortedKeys() {
		cmd := d.Lookup(key)
		if cmd == nil {
			continue
		}
		args, _, ok := dispatch.MatchCommandTokens(tokens, key, cmd.ArgDefs)
		if ok {
			return cmd, args
		}
	}
	return nil, nil
}

// TestNoArgTakingKeyIsAPrefixOfAnotherPath verifies AC-7 and assumption A-2 over
// every dispatcher key the real YANG tree produces.
//
// Nine argument-taking keys ARE strict prefixes of a longer path, `show route`
// and `show route lookup` among them. The collision is handled rather than
// absent. The guard tests for a registered PATH. So a value typed where the
// longer path expects a keyword resolves exactly as it did before the guard.
//
// VALIDATES: for every such key, the guarded match and the unguarded match agree
// once the leftover token names no command.
//
// PREVENTS: R-3, a parent elsewhere in the tree that already relies on keeping a
// value the guard CAN mistake for a child command.
func TestNoArgTakingKeyIsAPrefixOfAnotherPath(t *testing.T) {
	loader, err := yang.DefaultLoader()
	require.NoError(t, err, "load YANG")

	pathToArgDefs := yang.PathToArgDefs(loader)
	d := dispatch.NewDispatcher()
	if err := dispatch.LoadBuiltinsWithAliases(d, dispatch.AllBuiltinRPCs(), yang.WireMethodToPaths(loader), yang.PathToDescription(loader), yang.PathToHelp(loader),
		pathToArgDefs, yang.BuildCommandTree(loader)); err != nil {
		t.Fatal(err)
	}

	keys := d.SortedKeys()
	require.Greater(t, len(keys), 100, "the builtin surface must be loaded, or this test proves nothing")

	// A token no YANG container can be named, standing for the value an operator
	// types where an argument-taking key meets a longer registered path.
	const value = "zz-not-a-command"

	collisions := 0
	for _, key := range keys {
		if len(pathToArgDefs[key]) == 0 {
			continue
		}
		for _, other := range keys {
			if !strings.HasPrefix(other, key+" ") {
				continue
			}
			collisions++
			tokens := append(strings.Fields(key), value) //nolint:gocritic // a fresh slice per case is the point
			assert.False(t, d.LongerCommandPath(tokens, len(strings.Fields(key))),
				"%q: a value must not be read as a step toward %q", key, other)

			wantCmd, wantArgs := unguardedMatch(d, tokens)
			gotCmd, gotArgs, _, ok := d.MatchBuiltinTokens(tokens)
			if wantCmd == nil {
				assert.False(t, ok, "%q: the guard must not invent a match", key)
				continue
			}
			require.True(t, ok, "%q: the guard refused a match the walk alone serves", key)
			assert.Same(t, wantCmd, gotCmd, "%q: the guard must not change which command answers", key)
			assert.Equal(t, wantArgs, gotArgs, "%q: the guard must not change the arguments", key)
		}
	}
	assert.Positive(t, collisions, "the sweep found no collision, so it proved nothing")
}

// BenchmarkMatchBuiltinTokens measures assumption A-4, the guard's cost on the
// dispatch path, over the real builtin key set.
//
// The exact-match case pays nothing: the guard returns before its first
// comparison. The leftover-token case walks one path per spare token.
func BenchmarkMatchBuiltinTokens(b *testing.B) {
	loader, err := yang.DefaultLoader()
	require.NoError(b, err, "load YANG")

	d := dispatch.NewDispatcher()
	if err := dispatch.LoadBuiltinsWithAliases(d, dispatch.AllBuiltinRPCs(), yang.WireMethodToPaths(loader), yang.PathToDescription(loader), yang.PathToHelp(loader),
		yang.PathToArgDefs(loader), yang.BuildCommandTree(loader)); err != nil {
		b.Fatal(err)
	}

	inputs := map[string][]string{
		"exact":    {"show", "bgp", "summary"},
		"one-arg":  {"show", "bgp", "summary", "ipv4"},
		"two-args": {"show", "bgp", "summary", "ipv4", "unicast"},
	}
	for name, tokens := range inputs {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for range b.N {
				if _, _, _, ok := d.MatchBuiltinTokens(tokens); !ok {
					b.Fatal("no match")
				}
			}
		})
	}

	// The guard alone, which is the cost this change adds. The whole-match
	// numbers above also include the cost of walking the builtin key index.
	for name, tokens := range inputs {
		b.Run("guard/"+name, func(b *testing.B) {
			consumed := 3
			b.ReportAllocs()
			for range b.N {
				if d.LongerCommandPath(tokens, consumed) {
					b.Fatal("no longer path exists for these tokens")
				}
			}
		})
	}
}

// gatedAnswerWriter writes an answer's first line straight away and holds every
// line after it until release is closed. The head is that first line, so a test
// can prove routeToProcess returned on the head, before one record existed.
type gatedAnswerWriter struct {
	writer  io.Writer
	release <-chan struct{}
	written atomic.Int64
}

// Write puts one framed answer line on the wire, after the gate for every line
// but the first.
//
// The count is taken AFTER the gate and BEFORE the write, and both halves of
// that order are load-bearing. writer is a net.Pipe, so Write returns only once
// the reader has taken the bytes: counting after the write lets the reader
// observe the head, return from routeToProcess and read this counter while the
// head's increment is still pending, which reports zero lines for a line the
// reader is already holding. Counting before the gate has the opposite fault,
// because the second line would raise the count to two while it waits, and the
// reader would see two lines for one written. Only one goroutine writes, so the
// load and the add need no atomicity between them.
func (g *gatedAnswerWriter) Write(line []byte) (int, error) {
	if g.written.Load() > 0 {
		<-g.release
	}
	g.written.Add(1)
	return g.writer.Write(line)
}

// recordAnsweringPlugin is a plugin process that answers one execute-command
// with the record sequence rows produces, under the envelope key names. Every
// line after the head waits on the gate.
type recordAnsweringPlugin struct {
	proc    *process.Process
	gate    *gatedAnswerWriter
	release chan struct{}
	served  chan error
}

// startRecordAnsweringPlugin wires a plugin process the way production wires one
// -- a MuxConn, which is what routes an answer's lines by id -- and serves one
// execute-command on the far end.
func startRecordAnsweringPlugin(t *testing.T, ctx context.Context, key string, rows iter.Seq[rpc.RowRecord]) *recordAnsweringPlugin {
	t.Helper()

	engineSide, pluginSide := net.Pipe()
	t.Cleanup(func() { _ = engineSide.Close() })
	t.Cleanup(func() { _ = pluginSide.Close() })

	mux := rpc.NewMuxConn(rpc.NewConn(engineSide, engineSide))
	t.Cleanup(func() { _ = mux.Close() })

	proc := process.NewProcess(plugin.PluginConfig{Name: "record-plugin"})
	proc.SetConn(ipc.NewMuxPluginConn(mux))
	markProcessRunning(t, proc)

	peer := &recordAnsweringPlugin{
		proc:    proc,
		release: make(chan struct{}),
		served:  make(chan error, 1),
	}
	peer.gate = &gatedAnswerWriter{release: peer.release}

	go func() {
		conn := rpc.NewConn(pluginSide, pluginSide)
		req, readErr := conn.ReadRequest(ctx)
		if readErr != nil {
			peer.served <- readErr
			return
		}
		if req.Method != "ze-plugin-callback:execute-command" {
			peer.served <- errors.New("unexpected method: " + req.Method)
			return
		}
		peer.gate.writer = conn.AnswerWriter(ctx)
		peer.served <- rpc.WriteRecordAnswer(peer.gate, req.ID,
			rpc.AnswerTail{Key: key}, rows)
	}()
	return peer
}

// command is the registered command a test routes to this plugin.
func (p *recordAnsweringPlugin) command() *dispatch.RegisteredCommand {
	return &dispatch.RegisteredCommand{
		Name:      "show plugin peers",
		LowerName: "show plugin peers",
		Timeout:   10 * time.Second,
		Process:   p.proc,
	}
}

// walk opens the gate and returns every record the answer carried. The walker
// starts BEFORE the gate opens, so the producer never runs ahead of the reader:
// one answer in flight is bounded by the read queue, and this keeps the test on
// the same lock step the protocol assumes.
func (p *recordAnsweringPlugin) walk(t *testing.T, ctx context.Context, rows iter.Seq[rpc.Record]) []rpc.Record {
	t.Helper()

	walked := make(chan []rpc.Record, 1)
	go func() {
		var got []rpc.Record
		for record := range rows {
			got = append(got, record)
		}
		walked <- got
	}()
	close(p.release)

	select {
	case got := <-walked:
		require.NoError(t, <-p.served)
		return got
	case <-ctx.Done():
		t.Fatal("the walk did not finish")
		return nil
	}
}

// peerRows is the walk a test plugin answers with: one self-describing row for
// each of count peers, produced one at a time. Every row is stated through one
// value, which the writer appends before the yield returns.
func peerRows(count int) iter.Seq[rpc.RowRecord] {
	return func(yield func(rpc.RowRecord) bool) {
		var row rpc.RawRow
		for i := range count {
			row = rpc.RawRow(`{"peer":"10.0.0.` + strconv.Itoa(i) + `"}`)
			if !yield(rpc.RowRecord{Item: &row}) {
				return
			}
		}
	}
}

// TestRouteToProcessBuildsRecords checks that a plugin answer the peer streamed
// reaches the dispatcher as a row generator rather than as one flattened
// payload. The method: the plugin end writes a walk past the buffer threshold,
// holding every record behind a gate until the test releases it, so what
// routeToProcess returned with can be read before a single record exists.
//
// VALIDATES: AC-8 of spec-record-answers-1-sdk-path -- a plugin's
// execute-command answer is read as a record sequence.
// VALIDATES: AC-4's other half -- the engine never holds the whole collection
// for a streamed plugin answer: routeToProcess returns on the head, and the
// payload it returns is the walk.
// PREVENTS: routeToProcess wrapping a streamed answer as plugin.RawJSON, which
// would collapse the walk the plugin exists to stream.
func TestRouteToProcessBuildsRecords(t *testing.T) {
	t.Parallel()

	// Past the buffer threshold, so the answer is streamed rather than
	// collapsed into one document.
	const rows = rpc.AnswerBufferThreshold + 3

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	peer := startRecordAnsweringPlugin(t, ctx, "peers", peerRows(rows))

	resp, err := dispatch.NewDispatcher().RouteToProcess(&dispatch.CommandContext{RequestContext: ctx}, peer.command(), nil, "*")
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	assert.Equal(t, int64(1), peer.gate.written.Load(),
		"routeToProcess must return on the head, with no record written yet")

	_, flattened := resp.Data.(plugin.RawJSON)
	assert.False(t, flattened, "a streamed answer must not be flattened into one payload")
	records, generated := plugin.RecordRows(resp)
	require.True(t, generated, "a streamed answer is a plugin.Records payload")
	assert.Equal(t, "peers", records.Key)

	got := peer.walk(t, ctx, rpc.HeldRecords(records.Rows))
	require.Len(t, got, rows)
	assert.Equal(t, `{"peer":"10.0.0.0"}`, string(got[0].Item), "the records arrive in walk order")
	assert.Equal(t, `{"peer":"10.0.0.`+strconv.Itoa(rows-1)+`"}`, string(got[rows-1].Item))
}

// TestRouteToProcessRefusesARowThatIsNotJSON checks that a record whose payload
// a plugin sent as something other than JSON is rejected rather than forwarded
// to an operator. The method: a streamed answer whose second row is not JSON,
// walked to its end.
//
// A record line's payload is the plugin's bytes and the answer parser forwards
// them unread, so the engine is the boundary that has to check them. Rejecting
// the one row keeps the rows around it, which is what a wide row already does.
//
// VALIDATES: the Security Review of spec-record-answers-1-sdk-path -- a record
// line from a plugin is untrusted, and a row that is not valid JSON is refused
// rather than forwarded. The rejected row quotes none of the payload.
// PREVENTS: `| json` and `| table` being handed bytes no format can render,
// which is the failure plugin.RawJSON.MarshalJSON refuses on the buffered path.
func TestRouteToProcessRefusesARowThatIsNotJSON(t *testing.T) {
	t.Parallel()

	const rows = rpc.AnswerBufferThreshold + 3
	const poison = `<not json at all>`

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	walk := func(yield func(rpc.RowRecord) bool) {
		var row rpc.RawRow
		for i := range rows {
			row = rpc.RawRow(`{"peer":"10.0.0.` + strconv.Itoa(i) + `"}`)
			if i == 1 {
				row = rpc.RawRow(poison)
			}
			if !yield(rpc.RowRecord{Item: &row}) {
				return
			}
		}
	}

	peer := startRecordAnsweringPlugin(t, ctx, "peers", walk)

	resp, err := dispatch.NewDispatcher().RouteToProcess(&dispatch.CommandContext{RequestContext: ctx}, peer.command(), nil, "*")
	require.NoError(t, err)
	records, generated := plugin.RecordRows(resp)
	require.True(t, generated)

	got := peer.walk(t, ctx, rpc.HeldRecords(records.Rows))
	require.Len(t, got, rows, "rejecting one row must not cost the rows around it")

	assert.Equal(t, `{"peer":"10.0.0.0"}`, string(got[0].Item))
	assert.Empty(t, got[1].Item, "the row that is not JSON is not forwarded as an item")
	require.NotEmpty(t, got[1].Fault, "it is forwarded as a rejected row instead")
	assert.JSONEq(t, `{"message":"plugin answer row is not JSON","record":2,"bytes":17}`,
		string(got[1].Fault))
	assert.NotContains(t, string(got[1].Fault), poison,
		"the rejection must not put the payload in front of the operator")
	assert.Equal(t, `{"peer":"10.0.0.2"}`, string(got[2].Item), "the walk continues")
}

// TestAnchoredSelectorResolvesThePeerScopedPath proves a value sitting between
// two key tokens reaches the leaf the model anchored to the first of them.
//
// The shape is `announce`. The same wire method is declared at two paths, bare
// and under `peer <selector>`. The peer-scoped one carries two mandatory
// pattern-less strings. The dispatcher is built here rather than from the YANG
// loader so the case runs in every build, including one with ze_bgp off. The
// operator path over the real model is `test/plugin/api-announce-unicast.ci`.
//
// VALIDATES: the selector is lifted out of the arguments, the command is not
// shifted by it, and the handler receives the tail it parses.
//
// PREVENTS: the model rendering a grammar the dispatcher cannot match.
// implicitSelectorDef sees two candidate leaves here and answers nil, so
// without the anchor the operator who copies the generated usage line is told
// `unknown command`.
func TestAnchoredSelectorResolvesThePeerScopedPath(t *testing.T) {
	defs := []command.ArgDef{
		commandtest.Must(command.NewStringArg(dispatch.SelectorLeaf, nil, nil, command.ArgOptions{Mandatory: true, Anchor: "peer"})),
		commandtest.Must(command.NewStringArg("prefix", nil, nil, command.ArgOptions{Mandatory: true})),
	}

	args, selectors, ok := dispatch.MatchCommandTokens(
		[]string{"peer", "192.0.2.9", "announce", "unicast", "198.51.100.0/24", "next-hop", "self"},
		"peer announce unicast", defs)
	require.True(t, ok, "the peer-scoped path resolves")
	assert.Equal(t, "192.0.2.9", selectors[dispatch.SelectorLeaf], "the selector is lifted out of the arguments")
	assert.Equal(t, []string{"198.51.100.0/24", "next-hop", "self"}, args, "the handler receives the tail it parses")

	// The bare path is the same command with no peer named, which reads as
	// every peer. Its own defs carry no selector, so none is bound.
	bareArgs, bareSelectors, ok := dispatch.MatchCommandTokens(
		[]string{"announce", "unicast", "198.51.100.0/24", "next-hop", "self"},
		"announce unicast", defs[1:])
	require.True(t, ok, "the bare path resolves")
	assert.Empty(t, bareSelectors, "a bare announce names no peer")
	assert.Equal(t, []string{"198.51.100.0/24", "next-hop", "self"}, bareArgs)
}

// TestAnchoredDefAnswersNilWhenTheModelDoesNotSayWhich proves the anchor lookup
// has an outside: it names one leaf, or it names none.
//
// VALIDATES: two unmatched leaves anchored to one keyword answer nil, and an
// already-matched leaf is not offered a second value.
//
// PREVENTS: a silent pick between two candidates, which would bind an
// operator's value to whichever leaf the slice happened to list first.
func TestAnchoredDefAnswersNilWhenTheModelDoesNotSayWhich(t *testing.T) {
	two := []command.ArgDef{
		commandtest.Must(command.NewStringArg("selector", nil, nil, command.ArgOptions{Mandatory: true, Anchor: "peer"})),
		commandtest.Must(command.NewStringArg("other", nil, nil, command.ArgOptions{Mandatory: true, Anchor: "peer"})),
	}
	assert.Nil(t, dispatch.AnchoredDef("peer", two, nil), "two leaves on one keyword name none")

	one := []command.ArgDef{
		commandtest.Must(command.NewStringArg("selector", nil, nil, command.ArgOptions{Mandatory: true, Anchor: "peer"})),
		commandtest.Must(command.NewStringArg("prefix", nil, nil, command.ArgOptions{Mandatory: true})),
	}
	require.NotNil(t, dispatch.AnchoredDef("peer", one, nil))
	assert.Equal(t, "selector", dispatch.AnchoredDef("peer", one, nil).Name(), "the anchored leaf wins over an unanchored one")
	assert.Nil(t, dispatch.AnchoredDef("announce", one, nil), "a keyword no leaf names answers nil")
	assert.Nil(t, dispatch.AnchoredDef("peer", one, map[string]string{"selector": "192.0.2.9"}), "a matched leaf takes no second value")
}

// A refused configuration command is displayed to the operator and may become
// transcript output. Its response and accounting records must hide every word
// of a quoted credential while retaining the path that was refused.
func TestDispatcherRedactsDeniedSecretCommand(t *testing.T) {
	d := dispatch.NewDispatcher()
	d.SetAuthorizer(&mockAuthorizer{allow: false})
	accountant := &fakeAccountant{}
	d.SetAccountingHook(accountant)
	if err := d.RegisterWithOptions("set", func(*dispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
		t.Fatal("denied command executed")
		return nil, errors.New("denied command executed")
	}, "Set configuration", dispatch.RegisterOptions{ArgDefs: freeTextArgs()}); err != nil {
		t.Fatal(err)
	}
	input := `set system authentication tacacs server 192.0.2.1 key "private first middle tail-value"`
	response, err := d.Dispatch(&dispatch.CommandContext{Username: "alice"}, input)
	require.ErrorIs(t, err, dispatch.ErrUnauthorized)
	require.NotNil(t, response)
	require.Len(t, accountant.starts, 1)
	require.Len(t, accountant.stops, 1)
	for _, output := range []string{response.Error, accountant.starts[0], accountant.stops[0]} {
		assert.NotContains(t, output, "private")
		assert.NotContains(t, output, "middle")
		assert.NotContains(t, output, "tail-value")
		assert.Contains(t, output, "192.0.2.1 key <redacted>")
	}
}

// Peer scoping adds a prefix to typed accounting. It must not prevent the
// schema from recognizing an assignment to a credential leaf.
func TestPeerScopedAccountingMasksCredential(t *testing.T) {
	d := dispatch.NewDispatcher()
	accountant := &fakeAccountant{}
	d.SetAccountingHook(accountant)
	args := []string{"system", "authentication", "tacacs", "server", "192.0.2.1", "key", "private middle tail-value"}
	finish := d.BeginAccountingArgs(&dispatch.CommandContext{Username: "alice"}, "set", args, "192.0.2.2")
	finish()
	require.Len(t, accountant.starts, 1)
	require.Len(t, accountant.stops, 1)
	for _, output := range []string{accountant.starts[0], accountant.stops[0]} {
		assert.NotContains(t, output, "private")
		assert.NotContains(t, output, "tail-value")
		assert.Contains(t, output, "peer set system authentication tacacs server 192.0.2.1 key <redacted>")
	}
	assert.Equal(t, "private middle tail-value", args[len(args)-1], "masking must not alter the supplied command")
}

// TestDispatchNamesTheBoundOfAKeywordBoundValue proves a value bound by its
// keyword is judged by the argument validator, not by the token matcher.
//
// VALIDATES: `show demo name <5 chars>` against `length "1..4"` is refused with
// the bound and never reaches the handler; 4 characters reach it.
// PREVENTS: the matcher refusing the match for a bad value, which answered
// "unknown command" for `show metrics name` with 129 characters.
func TestDispatchNamesTheBoundOfAKeywordBoundValue(t *testing.T) {
	d := dispatch.NewDispatcher()
	var got map[string]string
	handler := func(ctx *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		got = ctx.Selectors
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}
	defs := []command.ArgDef{commandtest.Must(command.NewStringArg("name", []command.UintRange{{Min: 1, Max: 4}}, nil, command.ArgOptions{Mandatory: true}))}
	require.NoError(t, d.RegisterWithOptions("show demo name", handler, "Demo", dispatch.RegisterOptions{ArgDefs: defs, ReadOnly: true}))

	_, err := d.Dispatch(&dispatch.CommandContext{}, "show demo name abcde")
	require.Error(t, err)
	assert.NotErrorIs(t, err, dispatch.ErrUnknownCommand)
	assert.Contains(t, err.Error(), `"abcde" is outside the accepted length (5 characters)`)
	assert.Contains(t, err.Error(), "\nname accepts 1..4 characters\n")
	assert.Contains(t, err.Error(), "<1..4 characters>", "the fix holds the placeholder in place of the value")
	assert.Nil(t, got, "the over-long value reached the handler")

	_, err = d.Dispatch(&dispatch.CommandContext{}, "show demo name abcd")
	require.NoError(t, err)
	assert.Equal(t, "abcd", got["name"])
}
