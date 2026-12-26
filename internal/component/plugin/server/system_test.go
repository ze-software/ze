package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	plugipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// systemDispatchArgs judges tokens as every route judges the words after
// `system dispatch`: against the model's rest-of-line leaf `command`
// (ze-system-cmd.yang), so the handler reads the value the dispatcher binds.
func systemDispatchArgs(t *testing.T, tokens ...string) command.ValidatedArgs {
	t.Helper()
	validated, err := command.ValidateModelArgs("system dispatch", tokens, nil)
	require.NoError(t, err)
	return validated
}

// TestHandleSystemDispatch verifies ze-plugin:system-dispatch routes text commands
// through the standard dispatcher, enabling API socket clients to reach
// plugin-registered commands.
//
// VALIDATES: Text commands from API socket clients reach the dispatcher.
// PREVENTS: API socket clients unable to invoke plugin commands.
func TestHandleSystemDispatch(t *testing.T) {
	d := dispatch.NewDispatcher()

	var receivedArgs []string
	handler := func(_ *dispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
		args := validated.Tokens()
		receivedArgs = args
		return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map{"result": "ok"}}, nil
	}
	if err := d.RegisterWithOptions("watchdog announce", handler, "Announce watchdog", dispatch.RegisterOptions{ArgDefs: freeTextArgs()}); err != nil {
		t.Fatal(err)
	}

	srv := &Server{dispatcher: d}
	ctx := &dispatch.CommandContext{Server: srv, Peer: "*"}

	resp, err := handleSystemDispatch(ctx, systemDispatchArgs(t, "watchdog", "announce", "dnsr"))
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	assert.Equal(t, []string{"dnsr"}, receivedArgs)
}

// TestHandleSystemDispatchKeywordForm verifies the line typed after the
// `command` keyword, the form the web admin form, REST and MCP write
// (command.WriteInvocation), is dispatched whole, and that a word naming the
// leaf inside the line stays part of the line.
//
// VALIDATES: `system dispatch command <line>` dispatches <line>.
// PREVENTS: the keyword read as the first word of the dispatched command, or
// a later `command` word taken as a second keyword.
func TestHandleSystemDispatchKeywordForm(t *testing.T) {
	d := dispatch.NewDispatcher()

	var receivedArgs []string
	handler := func(_ *dispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
		receivedArgs = validated.Tokens()
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}
	if err := d.RegisterWithOptions("watchdog announce", handler, "Announce watchdog", dispatch.RegisterOptions{ArgDefs: freeTextArgs()}); err != nil {
		t.Fatal(err)
	}

	srv := &Server{dispatcher: d}
	ctx := &dispatch.CommandContext{Server: srv, Peer: "*"}

	resp, err := handleSystemDispatch(ctx, systemDispatchArgs(t, "command", "watchdog", "announce", "command"))
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	assert.Equal(t, []string{"command"}, receivedArgs)
}

// TestHandleDaemonReloadUsesFullReload verifies daemon-reload prefers the hub-level reload hook.
//
// VALIDATES: CLI reload RPC reaches the full daemon reload path when it is wired.
// PREVENTS: CLI commit refreshing plugins but skipping provider, engine, and subsystem reloads.
func TestHandleDaemonReloadUsesFullReload(t *testing.T) {
	reactor := &mockReactor{}
	server, err := NewServer(&ServerConfig{}, reactor)
	require.NoError(t, err)
	t.Cleanup(func() { server.Stop() })

	called := false
	server.SetFullReloadFunc(func(ctx context.Context) error {
		called = true
		assert.NotNil(t, ctx)
		return nil
	})
	server.SetConfigLoader(func() (map[string]any, []plugin.PluginConfig, error) {
		return nil, nil, fmt.Errorf("plugin-only reload should not be used")
	})

	resp, err := handleDaemonReload(&dispatch.CommandContext{Server: server}, commandtest.Args())
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	assert.True(t, called, "full reload hook should be called")
}

// TestHandleSystemDispatchMissingCommand verifies error on empty args.
//
// VALIDATES: Missing command returns error.
// PREVENTS: Panic on nil/empty args.
func TestHandleSystemDispatchMissingCommand(t *testing.T) {
	ctx := &dispatch.CommandContext{}

	resp, err := handleSystemDispatch(ctx, commandtest.Args())
	require.Error(t, err)
	assert.Equal(t, plugin.StatusError, resp.Status)
}

// TestHandleSystemDispatchMissingCommandNamesFix verifies the refusal of a
// dispatch with no command line is an operator error with a pasteable fix.
//
// VALIDATES: the returned error is an *opererr.Error whose fix is a complete
// `system dispatch command ...` line, and the answer carries its text whole.
// PREVENTS: a bare usage string with a <command> placeholder and no why.
func TestHandleSystemDispatchMissingCommandNamesFix(t *testing.T) {
	resp, err := handleSystemDispatch(&dispatch.CommandContext{}, commandtest.Args())
	require.Error(t, err)
	var refusal *opererr.Error
	require.ErrorAs(t, err, &refusal, "the refusal is an operator error")
	require.Equal(t, fixSystemDispatch, refusal.Fix())
	require.Equal(t, "system dispatch command show version", refusal.Fix())
	require.NotEmpty(t, refusal.Why())
	require.NotNil(t, resp)
	require.Equal(t, plugin.StatusError, resp.Status)
	require.Equal(t, refusal.Error(), resp.Error)
}

// TestHandleDaemonShutdownReactorlessUsesShutdownFunc verifies that a daemon
// without a BGP reactor stops via the daemon-provided shutdownFunc.
//
// VALIDATES: `request shutdown` on an OSPF-only (reactorless) daemon invokes the
// fallback shutdownFunc and reports done, instead of being refused for having no BGP.
// PREVENTS: the regression where a reactorless daemon could not be stopped by
// command and hung until the test timeout (ospf ldp-sync tests).
func TestHandleDaemonShutdownReactorlessUsesShutdownFunc(t *testing.T) {
	called := false
	// A reactorless daemon carries the Coordinator as its reactor; its
	// FullReactor() returns the coordinator itself (a no-op Stop), so ctx.Reactor()
	// is non-nil. The handler must recognize this fallback and use shutdownFunc,
	// not silently no-op on coordinator.Stop() (the ospf ldp-sync hang).
	srv := &Server{reactor: plugin.NewCoordinator(nil)}
	srv.SetShutdownFunc(func() { called = true })

	resp, err := handleDaemonShutdown(&dispatch.CommandContext{Server: srv}, commandtest.Args())
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	assert.False(t, called, "shutdown must wait for transport completion")
	resp.TransportComplete()
	assert.True(t, called, "reactorless shutdown must invoke the daemon shutdownFunc, not coordinator.Stop()")
}

// TestHandleDaemonShutdownRoutesThroughHub proves spec-daemon-drain-before-stop
// AC-8 at the handler: `request shutdown` on a BGP daemon (a real reactor, not
// the coordinator fallback) stops nothing itself and hands the stop to the
// daemon through shutdownFunc, so the hub drains before BGP sends its Cease.
// Method: a mock reactor and a recording shutdownFunc; after the transport
// completes, the reactor is still running and the function ran once.
func TestHandleDaemonShutdownRoutesThroughHub(t *testing.T) {
	reactor := &mockReactor{}
	calls := 0
	srv := &Server{reactor: reactor}
	srv.SetShutdownFunc(func() { calls++ })

	resp, err := handleDaemonShutdown(&dispatch.CommandContext{Server: srv}, commandtest.Args())
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	assert.Zero(t, calls, "shutdown must wait for transport completion")
	resp.TransportComplete()
	assert.Equal(t, 1, calls, "the stop must reach the daemon through shutdownFunc")
	assert.False(t, reactor.stopped, "the reactor must not be stopped before the hub's drain")
}

// TestHandleDaemonQuitRoutesThroughHub proves AC-8 for `quit`: the goroutine
// dump is its only difference from `request shutdown`, so it too hands the stop
// to the daemon through shutdownFunc and stops no reactor itself.
func TestHandleDaemonQuitRoutesThroughHub(t *testing.T) {
	reactor := &mockReactor{}
	calls := 0
	srv := &Server{reactor: reactor}
	srv.SetShutdownFunc(func() { calls++ })

	resp, err := handleDaemonQuit(&dispatch.CommandContext{Server: srv}, commandtest.Args())
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	assert.Zero(t, calls, "quit must wait for transport completion")
	resp.TransportComplete()
	assert.Equal(t, 1, calls, "the stop must reach the daemon through shutdownFunc")
	assert.False(t, reactor.stopped, "the reactor must not be stopped before the hub's drain")
}

// TestHandleDaemonShutdownNoReactorNoFuncErrors verifies a clean error when no
// shutdownFunc is available (fail closed, no panic).
func TestHandleDaemonShutdownNoReactorNoFuncErrors(t *testing.T) {
	resp, err := handleDaemonShutdown(&dispatch.CommandContext{Server: &Server{}}, commandtest.Args())
	require.Error(t, err)
	assert.Equal(t, plugin.StatusError, resp.Status)
}

// TestHandleSystemDispatchNoDispatcher verifies error when dispatcher unavailable.
//
// VALIDATES: Nil dispatcher returns error.
// PREVENTS: Panic when server has no dispatcher.
func TestHandleSystemDispatchNoDispatcher(t *testing.T) {
	ctx := &dispatch.CommandContext{Server: &Server{}}

	resp, err := handleSystemDispatch(ctx, systemDispatchArgs(t, "test"))
	require.ErrorIs(t, err, errDispatcherNotAvailable)
	assert.Equal(t, plugin.StatusError, resp.Status)
}

// TestHandleSystemDispatchJoinsArgs verifies the words of the line, judged
// one token each, reach the dispatcher as one command.
//
// VALIDATES: Multiple words bound to the rest-of-line leaf form one command string.
// PREVENTS: Only first arg used when multiple provided.
func TestHandleSystemDispatchJoinsArgs(t *testing.T) {
	d := dispatch.NewDispatcher()

	var receivedArgs []string
	handler := func(_ *dispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
		args := validated.Tokens()
		receivedArgs = args
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}
	if err := d.RegisterWithOptions("watchdog withdraw", handler, "Withdraw watchdog", dispatch.RegisterOptions{ArgDefs: freeTextArgs()}); err != nil {
		t.Fatal(err)
	}

	srv := &Server{dispatcher: d}
	ctx := &dispatch.CommandContext{Server: srv, Peer: "*"}

	resp, err := handleSystemDispatch(ctx, systemDispatchArgs(t, "watchdog", "withdraw", "dnsr"))
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	assert.Equal(t, []string{"dnsr"}, receivedArgs)
}

type gatedStopReactor struct {
	*mockReactor
	entered     chan struct{}
	release     chan struct{}
	enterOnce   sync.Once
	releaseOnce sync.Once
}

func newGatedStopReactor() *gatedStopReactor {
	return &gatedStopReactor{
		mockReactor: &mockReactor{},
		entered:     make(chan struct{}),
		release:     make(chan struct{}),
	}
}

func (r *gatedStopReactor) Stop() {
	r.enterOnce.Do(func() { close(r.entered) })
	<-r.release
	r.mockReactor.Stop()
}

func (r *gatedStopReactor) releaseStop() {
	r.releaseOnce.Do(func() { close(r.release) })
}

// TestDaemonTerminationSocketResponsePrecedesWait verifies every accepted
// daemon-termination command answers the admitted socket RPC before it releases
// the daemon wait loop.
//
// VALIDATES: shutdown, reboot, and quit return their success response before
// Server.Wait reports the explicit termination request.
// PREVENTS: Server.Stop closing the requesting process connection while its
// successful response is still waiting to be written.
func TestDaemonTerminationSocketResponsePrecedesWait(t *testing.T) {
	tests := []struct {
		name    string
		command string
		wire    func(*Server, *gatedStopReactor)
	}{
		// shutdown and quit stop the daemon only through shutdownFunc (the
		// route SIGTERM takes, so the stop drain runs first), and reboot only
		// through rebootFunc, so each verb wires the gated Stop as its function.
		{
			name:    "shutdown",
			command: "request shutdown",
			wire: func(s *Server, r *gatedStopReactor) {
				s.SetShutdownFunc(r.Stop)
			},
		},
		{
			name:    "reboot",
			command: "request reboot",
			wire: func(s *Server, r *gatedStopReactor) {
				s.SetRebootFunc(r.Stop)
			},
		},
		{
			name:    "quit",
			command: "request halt",
			wire: func(s *Server, r *gatedStopReactor) {
				s.SetShutdownFunc(r.Stop)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			reactor := newGatedStopReactor()
			t.Cleanup(reactor.releaseStop)

			s, err := NewServer(&ServerConfig{}, reactor)
			require.NoError(t, err)
			require.NoError(t, s.StartWithContext(context.Background()))
			if tt.wire != nil {
				tt.wire(s, reactor)
			}

			pluginSide, engineSide := net.Pipe()
			t.Cleanup(func() {
				_ = pluginSide.Close()
				_ = engineSide.Close()
			})

			proc := process.NewProcess(plugin.PluginConfig{Name: "daemon-termination-caller"})
			proc.SetRegistration(&plugin.PluginRegistration{
				Sends: []rpc.MessageSendDecl{{Message: busCLIPrefix + tt.command}},
			})
			proc.SetConn(plugipc.NewPluginConn(engineSide, engineSide))
			pm := process.NewProcessManager(nil)
			if err := pm.Add(proc.Name(), proc); err != nil {
				t.Fatal(err)
			}
			s.procManager.Store(pm)
			s.wg.Go(func() {
				s.handleSingleProcessCommandsRPC(proc)
			})

			waitDone := make(chan error, 1)
			go func() {
				waitDone <- s.Wait(testCtx)
			}()

			type callResult struct {
				status string
				err    error
			}
			callDone := make(chan callResult, 1)
			go func() {
				status, _, callErr := dispatchAnswerOverSocket(testCtx, pluginSide, &rpc.DispatchCommandInput{
					Command: tt.command,
				})
				callDone <- callResult{status: status, err: callErr}
			}()

			var result callResult
			select {
			case result = <-callDone:
			case <-testCtx.Done():
				t.Fatal("daemon command did not return its socket response")
			}
			require.NoError(t, result.err)
			assert.Equal(t, plugin.StatusDone, result.status)

			select {
			case <-reactor.entered:
			case <-testCtx.Done():
				t.Fatal("daemon command did not begin reactor shutdown after writing its response")
			}
			select {
			case err := <-waitDone:
				t.Fatalf("Server.Wait unblocked before the accepted response completed: %v", err)
			default:
			}

			reactor.releaseStop()
			select {
			case err := <-waitDone:
				require.NoError(t, err)
			case <-testCtx.Done():
				t.Fatal("daemon command did not unblock Server.Wait")
			}

			s.Stop()
			require.NoError(t, s.Wait(testCtx))
		})
	}
}

// VALIDATES: help and the verbose command list name the same provider before,
// during and after a plugin registers the path of its builtin proxy.
// PREVENTS: the proxy hiding the process and its timeout in help, or appearing
// as a second command beside its provider in the attached console.
func TestCommandDiscoveryTracksProxyProvider(t *testing.T) {
	const path = "show proxy-provider"
	const summary = "Show provider state"
	d := dispatch.NewDispatcher()
	ctx := &dispatch.CommandContext{Server: &Server{dispatcher: d}}
	bindCommandNodes(d.Registry(), commandNodeFixture{path: path, summary: summary})
	require.NoError(t, d.RegisterWithOptions(path, noopHandler, summary, dispatch.RegisterOptions{
		PluginProxy: true,
		Complete:    func(dispatch.Runtime, []string) []dispatch.Completion { return nil },
	}))
	check := func(source, timeout string) {
		t.Helper()
		resp, err := lookupCommandHelp(ctx, path)
		require.NoError(t, err)
		data, ok := resp.Data.(plugin.Map)
		require.True(t, ok)
		assert.Equal(t, source, data[fieldSource])
		if timeout == "" {
			assert.NotContains(t, data, fieldTimeout)
		} else {
			assert.Equal(t, timeout, data[fieldTimeout])
		}
		var rows []dispatch.Completion
		for record := range rpc.HeldRecords(commandRows(d, true)) {
			require.Nil(t, record.Fault)
			var row dispatch.Completion
			require.NoError(t, json.Unmarshal(record.Item, &row))
			if row.Value == path {
				rows = append(rows, row)
			}
		}
		require.Len(t, rows, 1)
		assert.Equal(t, source, rows[0].Source)
		assert.True(t, rows[0].Completable, "the proxy still completes arguments")
	}
	check(sourceBuiltin, "")
	proc := process.NewProcess(plugin.PluginConfig{Name: "provider-instance"})
	results := d.Registry().Register(proc, []dispatch.CommandDef{{Name: path, Timeout: 13 * time.Second}})
	require.Len(t, results, 1)
	require.True(t, results[0].OK, "registration: %s", results[0].Error)
	check(proc.Name(), "13s")
	d.Registry().Unregister(proc, []string{path})
	check(sourceBuiltin, "")
}

// VALIDATES: only an exact registration owns a proxy in a frozen dispatcher.
// PREVENTS: a different plugin command supplying argument values, help or a
// timeout under the proxy's path, even when the operator changes case.
func TestFrozenProxyIgnoresOtherCommand(t *testing.T) {
	const path = "show proxy-target"
	const mixed = "ShOw PrOxY-TaRgEt"
	const other = "show alternate-target"
	d := dispatch.NewDispatcher()
	ctx := &dispatch.CommandContext{Server: &Server{dispatcher: d}, RequestContext: t.Context()}
	require.NoError(t, d.RegisterWithOptions(path, noopHandler, "Show target", dispatch.RegisterOptions{PluginProxy: true}))
	reg := d.Registry()
	proc := process.NewProcess(plugin.PluginConfig{Name: "alternate-provider"})
	results := reg.Register(proc, []dispatch.CommandDef{{Name: other, Completable: true, Timeout: 13 * time.Second}})
	require.Len(t, results, 1)
	require.True(t, results[0].OK, "registration: %s", results[0].Error)
	reg.Freeze()

	help, err := lookupCommandHelp(ctx, mixed)
	require.NoError(t, err)
	data, ok := help.Data.(plugin.Map)
	require.True(t, ok)
	assert.Equal(t, path, data[fieldCommand])
	assert.Equal(t, sourceBuiltin, data[fieldSource])
	assert.NotContains(t, data, fieldTimeout)
	var matches []dispatch.Completion
	for record := range rpc.HeldRecords(commandRows(d, true)) {
		require.Nil(t, record.Fault)
		var row dispatch.Completion
		require.NoError(t, json.Unmarshal(record.Item, &row))
		if row.Value == path {
			matches = append(matches, row)
		}
	}
	require.Len(t, matches, 1)
	assert.Equal(t, sourceBuiltin, matches[0].Source)
	assert.False(t, matches[0].Completable)

	// The stopped plugin makes a forwarded query observable: the other
	// command, with no builtin on its path, reaches that provider, while the
	// proxy's path does not.
	_, err = handleArgComplete(ctx, other, nil, "")
	require.ErrorContains(t, err, "plugin is stopped: "+proc.Name())
	reply, err := handleArgComplete(ctx, mixed, nil, "")
	require.NoError(t, err)
	assert.Empty(t, completionValues(t, reply))
}

// VALIDATES: a proxied path completes once with its live provider's name.
// PREVENTS: offering the proxy and its plugin as two identical choices.
func TestCommandCompleteOffersProxyOnce(t *testing.T) {
	const path = "show proxy-choice"
	const summary = "Show a choice"
	d := dispatch.NewDispatcher()
	ctx := &dispatch.CommandContext{Server: &Server{dispatcher: d}}
	bindCommandNodes(d.Registry(), commandNodeFixture{path: path, summary: summary})
	require.NoError(t, d.RegisterWithOptions(path, noopHandler, summary, dispatch.RegisterOptions{PluginProxy: true}))
	proc := process.NewProcess(plugin.PluginConfig{Name: "choice-provider"})
	results := d.Registry().Register(proc, []dispatch.CommandDef{{Name: path}})
	require.Len(t, results, 1)
	require.True(t, results[0].OK, "registration: %s", results[0].Error)
	args, err := command.ValidateModelArgs("system command complete", []string{"show proxy"}, nil)
	require.NoError(t, err)
	resp, err := CommandCompleteResponse(ctx, args)
	require.NoError(t, err)
	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	assert.Equal(t, []dispatch.Completion{{Value: path, ShortHelp: summary, Source: proc.Name()}}, data[fieldCompletions])
}

// VALIDATES: the overview lists a proxied command once and hides a second
// proxy whose node declares it hidden.
// PREVENTS: publishing a second copy from the plugin registry.
func TestSystemHelpListsVisibleProxyOnce(t *testing.T) {
	const visible = "show proxy-overview"
	const hidden = "show proxy-private"
	const summary = "Show the overview"
	d := dispatch.NewDispatcher()
	bindCommandNodes(d.Registry(), commandNodeFixture{path: visible, summary: summary},
		commandNodeFixture{path: hidden, summary: summary, hidden: true})
	require.NoError(t, d.RegisterWithOptions(visible, noopHandler, summary, dispatch.RegisterOptions{PluginProxy: true}))
	require.NoError(t, d.RegisterWithOptions(hidden, noopHandler, summary, dispatch.RegisterOptions{PluginProxy: true, Hidden: true}))
	proc := process.NewProcess(plugin.PluginConfig{Name: "overview-provider"})
	for _, result := range d.Registry().Register(proc, []dispatch.CommandDef{{Name: visible}, {Name: hidden}}) {
		require.True(t, result.OK, "registration: %s", result.Error)
	}
	resp, err := HelpResponse(&dispatch.CommandContext{Server: &Server{dispatcher: d}})
	require.NoError(t, err)
	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	assert.Equal(t, []string{visible + " - " + summary}, data[fieldCommands])
}

// TestCommandRowsCarryDescription: `system command list` is the only answer the
// attached console of `ze start --cli` builds its command tree from. The long
// explanation therefore travels on it, beside the summary. A command that
// declares no explanation yields a row without the key. That is how the console
// tells an unwritten explanation from a written one.
//
// VALIDATES: the command list carries the explanation of a builtin and of a
// registered plugin command.
// PREVENTS: `?` in the attached console answering "no explanation is declared"
// for every command.
func TestCommandRowsCarryDescription(t *testing.T) {
	d := dispatch.NewDispatcher()
	handler := func(_ *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}
	if err := d.RegisterWithOptions("show explained", handler, "Show the explained thing",
		dispatch.RegisterOptions{Description: "The explanation a builtin declares."}); err != nil {
		t.Fatal(err)
	}
	if err := d.Register("show bare", handler, "Show the bare thing"); err != nil {
		t.Fatal(err)
	}

	// A plugin command's two texts are those of its node (AC-99).
	bindCommandNodes(d.Registry(),
		commandNodeFixture{path: "request explained", summary: "Explained plugin command",
			explanation: "The explanation a plugin declares."},
		commandNodeFixture{path: "request bare", summary: "Bare plugin command"},
	)
	proc := process.NewProcess(plugin.PluginConfig{Name: "test-proc"})
	for _, result := range d.Registry().Register(proc, []dispatch.CommandDef{
		{Name: "request explained"},
		{Name: "request bare"},
	}) {
		require.True(t, result.OK, "register %s: %s", result.Name, result.Error)
	}

	rows := make(map[string]map[string]any)
	for record := range rpc.HeldRecords(commandRows(d, false)) {
		require.Nil(t, record.Fault, "commandRows yielded a rejected row")
		var row map[string]any
		require.NoError(t, json.Unmarshal(record.Item, &row))
		value, _ := row["value"].(string)
		rows[value] = row
	}

	declared := map[string]string{
		"show explained":    "The explanation a builtin declares.",
		"request explained": "The explanation a plugin declares.",
	}
	for name, want := range declared {
		row, ok := rows[name]
		require.True(t, ok, "no row for %q", name)
		assert.Equal(t, want, row["description"], "description of %q", name)
	}

	for _, name := range []string{"show bare", "request bare"} {
		row, ok := rows[name]
		require.True(t, ok, "no row for %q", name)
		_, present := row["description"]
		assert.False(t, present, "row for %q carries description, want the key absent", name)
	}
}

// TestSubsystemListRowCarriesProcessMode verifies that SystemSubsystemListResponse
// reports process-mode for every subsystem and carries pid only for forked
// processes with a live positive PID. It also keeps the existing keys and
// envelope.
//
// VALIDATES: spec-plugin-smoke-run AC-19 -- subsystem list rows carry
// process-mode ("internal" or "external") and omit pid for in-daemon or
// zero-PID rows. The response keeps name, stage, running, command-count, and count.
// PREVENTS: missing process-mode or leaked zero pid on in-daemon rows.
func TestSubsystemListRowCarriesProcessMode(t *testing.T) {
	const (
		fieldProcessMode = "process-mode"
		fieldPID         = "pid"
		forkedPID        = 42424
	)

	d := dispatch.NewDispatcher()
	pm := process.NewProcessManager(nil)

	intProc := process.NewProcess(plugin.PluginConfig{Name: "in-daemon-sub", Internal: true})
	markProcessRunning(t, intProc)
	intProc.SetStage(plugin.StageRunning)
	require.NoError(t, pm.Add(intProc.Name(), intProc))
	for _, res := range d.Registry().Register(intProc, []dispatch.CommandDef{
		{Name: "show in-daemon one"},
		{Name: "show in-daemon two"},
	}) {
		require.True(t, res.OK, "register %s: %s", res.Name, res.Error)
	}

	extProc := process.NewProcess(plugin.PluginConfig{Name: "forked-sub"})
	setProcessExternalForTest(t, extProc, forkedPID)
	markProcessRunning(t, extProc)
	extProc.SetStage(plugin.StageRunning)
	require.NoError(t, pm.Add(extProc.Name(), extProc))
	for _, res := range d.Registry().Register(extProc, []dispatch.CommandDef{
		{Name: "show forked one"},
	}) {
		require.True(t, res.OK, "register %s: %s", res.Name, res.Error)
	}

	extNoPID := process.NewProcess(plugin.PluginConfig{Name: "forked-no-pid"})
	setProcessExternalForTest(t, extNoPID, 0)
	require.NoError(t, pm.Add(extNoPID.Name(), extNoPID))

	srv := &Server{dispatcher: d}
	srv.procManager.Store(pm)
	ctx := &dispatch.CommandContext{Server: srv}

	resp := SystemSubsystemListResponse(ctx)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusDone, resp.Status)

	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok, "expected plugin.Map, got %T", resp.Data)
	assert.Equal(t, 3, data[fieldCount])

	subs, ok := data[fieldSubsystems].([]map[string]any)
	require.True(t, ok, "expected []map[string]any, got %T", data[fieldSubsystems])
	require.Len(t, subs, 3)

	byName := make(map[string]map[string]any, len(subs))
	for _, row := range subs {
		name, _ := row["name"].(string)
		byName[name] = row
	}

	inRow, ok := byName["in-daemon-sub"]
	require.True(t, ok, "missing in-daemon-sub row")
	assert.Equal(t, "in-daemon-sub", inRow["name"])
	assert.Equal(t, "Running", inRow["stage"])
	assert.Equal(t, true, inRow["running"])
	assert.Equal(t, 2, inRow["command-count"])
	assert.Equal(t, processModeInternal, inRow[fieldProcessMode])
	_, hasInPID := inRow[fieldPID]
	assert.False(t, hasInPID, "in-daemon row must omit pid")

	extRow, ok := byName["forked-sub"]
	require.True(t, ok, "missing forked-sub row")
	assert.Equal(t, "forked-sub", extRow["name"])
	assert.Equal(t, "Running", extRow["stage"])
	assert.Equal(t, true, extRow["running"])
	assert.Equal(t, 1, extRow["command-count"])
	assert.Equal(t, processModeExternal, extRow[fieldProcessMode])
	assert.Equal(t, forkedPID, extRow[fieldPID])

	noPIDRow, ok := byName["forked-no-pid"]
	require.True(t, ok, "missing forked-no-pid row")
	assert.Equal(t, processModeExternal, noPIDRow[fieldProcessMode])
	_, hasZeroPID := noPIDRow[fieldPID]
	assert.False(t, hasZeroPID, "external row with zero PID must omit pid")
}

// systemCommandHelpArgs binds tokens through the model of `system command
// help`, as a route does, so the handler reads the rest-of-line `name` leaf
// the dispatcher hands it.
func systemCommandHelpArgs(t *testing.T, tokens ...string) command.ValidatedArgs {
	t.Helper()
	validated, err := command.ValidateModelArgs("system command help", tokens, nil)
	require.NoError(t, err)
	return validated
}
