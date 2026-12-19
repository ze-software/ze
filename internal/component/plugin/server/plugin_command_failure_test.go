// Design: docs/architecture/api/commands.md -- a registered plugin command that got no answer
// Related: plugin_command_failure.go -- the refusals under test
// Related: command.go -- routeToProcessWithEvents, the route the tests drive

package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	failureEndpoint = "edge-failure"
	failureCommand  = "show zz-failure state"
	failureRestart  = "ze request plugin restart edge-failure"
)

// failureRegistration is the registration of failureCommand by the plugin
// endpoint proc runs, whose call may last timeout.
func failureRegistration(proc *process.Process, timeout time.Duration) *RegisteredCommand {
	return &RegisteredCommand{Name: failureCommand, LowerName: failureCommand, Timeout: timeout, Process: proc}
}

// forkedFailurePlugin registers failureCommand on a plugin reached over the
// RPC connection a forked plugin uses. The plugin reads one request and hands
// it to serve, which writes the answer, or none, on the plugin's own end.
func forkedFailurePlugin(t *testing.T, timeout time.Duration, serve func(conn *rpc.Conn, side net.Conn, id uint64)) *RegisteredCommand {
	t.Helper()
	engineSide, pluginSide := net.Pipe()
	t.Cleanup(func() { _ = engineSide.Close() })
	t.Cleanup(func() { _ = pluginSide.Close() })
	proc := process.NewProcess(plugin.PluginConfig{Name: failureEndpoint})
	proc.SetConn(muxPluginConn(t, engineSide))
	proc.SetRunning(true)

	served := make(chan error, 1)
	go func() {
		conn := rpc.NewConn(pluginSide, pluginSide)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		request, err := conn.ReadRequest(ctx)
		if err == nil {
			serve(conn, pluginSide, request.ID)
		}
		served <- err
	}()
	t.Cleanup(func() { assert.NoError(t, <-served, "the plugin must receive the command") })
	return failureRegistration(proc, timeout)
}

// bridgedFailurePlugin registers failureCommand on a plugin that runs in this
// process and answers with handle. A nil handle is a plugin that takes the
// command and never answers it.
func bridgedFailurePlugin(t *testing.T, timeout time.Duration, handle func() (*rpc.ExecuteCommandOutput, error)) *RegisteredCommand {
	t.Helper()
	engineSide, pluginSide := net.Pipe()
	t.Cleanup(func() { _ = engineSide.Close() })
	t.Cleanup(func() { _ = pluginSide.Close() })
	conn := muxPluginConn(t, engineSide)
	bridge := rpc.NewDirectBridge()
	bridge.SetExecuteCommand(func(string, string, []string, string, []rpc.PipeOperation) (*rpc.ExecuteCommandOutput, error) {
		return handle()
	})
	bridge.SetReady()
	conn.SetBridge(bridge)
	if handle != nil {
		done := make(chan struct{})
		// The worker stands in for the SDK's bridge loop. Closing the
		// callbacks ends it.
		go func() {
			defer close(done)
			for request := range bridge.ExecuteCommandRequests() {
				out, err := bridge.RunExecuteCommand(request)
				request.Result <- rpc.ExecuteCommandResult{Output: out, Err: err}
			}
		}()
		t.Cleanup(func() { <-done })
	}
	t.Cleanup(bridge.CloseCallbacks)
	proc := process.NewProcess(plugin.PluginConfig{Name: failureEndpoint})
	proc.SetConn(conn)
	proc.SetRunning(true)
	return failureRegistration(proc, timeout)
}

// requireOneFix checks that text reads as one operator error: problem in its
// first line, and fix alone on its last line, the only fix line it holds.
func requireOneFix(t *testing.T, text, problem, fix string) {
	t.Helper()
	lines := strings.Split(text, "\n")
	assert.Contains(t, lines[0], problem, "the problem is the first line of:\n%s", text)
	assert.Equal(t, "fix: "+fix, lines[len(lines)-1], "the fix is the last line, alone, of:\n%s", text)
	assert.Equal(t, 1, strings.Count(text, "fix: "), "one fix in:\n%s", text)
}

// TestPluginCommandNotSentNamesTheFix drives a registered command whose plugin
// cannot be asked: its process does not run, no process serves it, or ze holds
// no connection to it.
//
// VALIDATES: each refusal is an operator error naming the command, the plugin
// and the one command that repairs it, and still wraps the sentinel callers
// branch on.
// PREVENTS: an operator reading "plugin process not running" or "plugin
// connection closed", which name no plugin and no fix.
func TestPluginCommandNotSentNamesTheFix(t *testing.T) {
	stopped := process.NewProcess(plugin.PluginConfig{Name: failureEndpoint})
	unconnected := process.NewProcess(plugin.PluginConfig{Name: failureEndpoint})
	unconnected.SetRunning(true)

	for _, tc := range []struct {
		name     string
		proc     *process.Process
		sentinel error
		problem  string
		fix      string
	}{
		{"process not running", stopped, ErrPluginProcessNotRunning,
			`the command "show zz-failure state" was not run: plugin "edge-failure" serves it and is not running`, failureRestart},
		{"no process", nil, ErrPluginProcessNotRunning,
			`the command "show zz-failure state" was not run: no plugin process serves it`, "ze show system subsystem list"},
		{"connection closed", unconnected, ErrPluginConnectionClosed,
			`the command "show zz-failure state" was not run: the connection to plugin "edge-failure", which serves it, is closed`, failureRestart},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewDispatcher().routeToProcess(nil, failureRegistration(tc.proc, time.Second), nil, "*")
			require.ErrorIs(t, err, tc.sentinel)
			_, operator := errors.AsType[*opererr.Error](err)
			require.True(t, operator, "want an operator error, got %T: %v", err, err)
			requireOneFix(t, err.Error(), tc.problem, tc.fix)
		})
	}
}

// TestPluginOwnRefusalPassesThrough drives a command whose plugin handler
// returns an error, in process and over a forked plugin's connection.
//
// VALIDATES: the answer is the handler's text, byte for byte, on both
// transports: a plain text, an operator error with its own fix, and a handler
// whose own inner call ran out of time while the command's call had not.
// PREVENTS: ze putting its own words, "failed to send request" or a restart of
// a plugin that works, over a refusal the plugin wrote.
func TestPluginOwnRefusalPassesThrough(t *testing.T) {
	for name, refusal := range map[string]error{
		"plain":               errors.New("target broke"),
		"operator error":      opererr.New("no table named x", "the plugin holds two tables", "ze show zz-failure tables"),
		"inner call ended":    fmt.Errorf("read the session table: %w", context.DeadlineExceeded),
		"inner bridge closed": fmt.Errorf("read the session table: %w", rpc.ErrBridgeClosed),
	} {
		t.Run(name+"/forked", func(t *testing.T) {
			cmd := forkedFailurePlugin(t, 10*time.Second, func(conn *rpc.Conn, _ net.Conn, id uint64) {
				assert.NoError(t, conn.SendError(t.Context(), id, refusal.Error()))
			})
			resp, err := NewDispatcher().routeToProcess(nil, cmd, nil, "*")
			require.NoError(t, err)
			assert.Equal(t, plugin.StatusError, resp.Status)
			assert.Equal(t, refusal.Error(), resp.Error)
		})
		t.Run(name+"/in process", func(t *testing.T) {
			cmd := bridgedFailurePlugin(t, 10*time.Second, func() (*rpc.ExecuteCommandOutput, error) { return nil, rpc.NewCommandHandlerError(refusal) })
			resp, err := NewDispatcher().routeToProcess(nil, cmd, nil, "*")
			require.NoError(t, err)
			assert.Equal(t, plugin.StatusError, resp.Status)
			assert.Equal(t, refusal.Error(), resp.Error)
		})
	}
}

// TestPluginCallFailureNamesTheFix drives a command whose call fails between
// ze and the plugin, which therefore wrote no refusal.
//
// VALIDATES: a connection that ends and a plugin whose callback loop failed
// are answered with the restart of the plugin; a call that reached its
// deadline is answered with the list of running plugins, because the plugin may still be
// running the command. Each answer keeps its cause as evidence.
// PREVENTS: "failed to send request: ..." with no plugin and no fix, and a
// timed out command telling the operator to restart a plugin that is working.
func TestPluginCallFailureNamesTheFix(t *testing.T) {
	const noAnswer = `the command "show zz-failure state" got no answer from plugin "edge-failure"`
	const stillWaiting = `ze stopped waiting for plugin "edge-failure" to answer the command "show zz-failure state"`
	for _, tc := range []struct {
		name    string
		command func(t *testing.T) *RegisteredCommand
		problem string
		cause   string
		fix     string
	}{
		{"forked connection ends", func(t *testing.T) *RegisteredCommand {
			return forkedFailurePlugin(t, 10*time.Second, func(_ *rpc.Conn, side net.Conn, _ uint64) { _ = side.Close() })
		}, noAnswer, "", failureRestart},
		{"forked deadline", func(t *testing.T) *RegisteredCommand {
			return forkedFailurePlugin(t, 200*time.Millisecond, func(*rpc.Conn, net.Conn, uint64) {})
		}, stillWaiting, context.DeadlineExceeded.Error(), showSubsystemListFix},
		{"in process loop failed", func(t *testing.T) *RegisteredCommand {
			return bridgedFailurePlugin(t, 10*time.Second, func() (*rpc.ExecuteCommandOutput, error) {
				return nil, fmt.Errorf("%w: bridge callback panic: boom", rpc.ErrBridgeFailed)
			})
		}, noAnswer, "bridge callback panic: boom", failureRestart},
		{"in process deadline", func(t *testing.T) *RegisteredCommand {
			return bridgedFailurePlugin(t, 200*time.Millisecond, nil)
		}, stillWaiting, context.DeadlineExceeded.Error(), showSubsystemListFix},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := NewDispatcher().routeToProcess(nil, tc.command(t), nil, "*")
			require.NoError(t, err, "the answer is a response, as the typed dispatch route needs")
			assert.Equal(t, plugin.StatusError, resp.Status)
			requireOneFix(t, resp.Error, tc.problem, tc.fix)
			assert.Contains(t, resp.Error, tc.cause)
		})
	}
}

// failureContext is the context of a command on a daemon whose configuration
// starts the plugins names, and no other.
func failureContext(names ...string) *CommandContext {
	configs := make([]plugin.PluginConfig, 0, len(names))
	for _, name := range names {
		configs = append(configs, plugin.PluginConfig{Name: name})
	}
	s := &Server{}
	s.procManager.Store(process.NewProcessManager(configs))
	return &CommandContext{Server: s}
}

// TestPluginCommandFailureOfAnOwnSessionNamesNoRestart drives the same
// failures for a plugin the configuration starts and for one that connected by
// itself (HandleAdHocPluginSession), which request plugin restart refuses.
//
// VALIDATES: a configured plugin is repaired by its restart; a session that
// connected by itself is repaired by starting its program again, and the
// reason says why ze cannot; a deadline names the list that holds such a
// session.
// PREVENTS: ze request plugin restart cli-debug-..., which answers that the
// name is not a configured plugin.
func TestPluginCommandFailureOfAnOwnSessionNamesNoRestart(t *testing.T) {
	const (
		programAgain = "start the plugin program again, so that it opens a new session"
		cannot       = "ze cannot restart it"
	)
	states := []struct {
		name          string
		command       func(t *testing.T) *RegisteredCommand
		configuredFix string
		ownFix        string
		saysCannot    bool
	}{
		{"stopped", func(*testing.T) *RegisteredCommand {
			return failureRegistration(process.NewProcess(plugin.PluginConfig{Name: failureEndpoint}), time.Second)
		}, failureRestart, programAgain, true},
		{"connection closed", func(*testing.T) *RegisteredCommand {
			proc := process.NewProcess(plugin.PluginConfig{Name: failureEndpoint})
			proc.SetRunning(true)
			return failureRegistration(proc, time.Second)
		}, failureRestart, programAgain, true},
		{"unanswered", func(t *testing.T) *RegisteredCommand {
			return forkedFailurePlugin(t, 10*time.Second, func(_ *rpc.Conn, side net.Conn, _ uint64) { _ = side.Close() })
		}, failureRestart, programAgain, true},
		{"deadline", func(t *testing.T) *RegisteredCommand {
			return forkedFailurePlugin(t, 200*time.Millisecond, func(*rpc.Conn, net.Conn, uint64) {})
		}, "ze show system subsystem list", `ze cli -c "system command list verbose"`, false},
	}
	text := func(t *testing.T, ctx *CommandContext, cmd *RegisteredCommand) string {
		t.Helper()
		resp, err := NewDispatcher().routeToProcess(ctx, cmd, nil, "*")
		if err != nil {
			return err.Error()
		}
		require.NotNil(t, resp)
		return resp.Error
	}
	for _, tc := range states {
		t.Run(tc.name+"/configured", func(t *testing.T) {
			got := text(t, failureContext(failureEndpoint), tc.command(t))
			requireOneFix(t, got, failureEndpoint, tc.configuredFix)
			assert.NotContains(t, got, cannot)
		})
		t.Run(tc.name+"/own session", func(t *testing.T) {
			got := text(t, failureContext("another-plugin"), tc.command(t))
			requireOneFix(t, got, failureEndpoint, tc.ownFix)
			assert.Equal(t, tc.saysCannot, strings.Contains(got, cannot), got)
			assert.NotContains(t, got, "request plugin restart")
		})
	}
}

// TestPluginWithNoCommandHandlerNamesTheMaintainer drives a command whose
// plugin answers the SDK's no-handler code.
//
// VALIDATES: on both transports the answer says that the plugin registered the
// command and cannot run it, and sends the operator to its maintainer.
// PREVENTS: "unknown method: ze-plugin-callback:execute-command" printed as
// the plugin's own refusal, with no fix, or a restart that changes nothing.
func TestPluginWithNoCommandHandlerNamesTheMaintainer(t *testing.T) {
	const noHandler = "unknown method: ze-plugin-callback:execute-command"
	for name, command := range map[string]func(t *testing.T) *RegisteredCommand{
		"forked": func(t *testing.T) *RegisteredCommand {
			return forkedFailurePlugin(t, 10*time.Second, func(conn *rpc.Conn, _ net.Conn, id uint64) {
				assert.NoError(t, conn.SendCodedError(t.Context(), id, rpc.CodeNoHandler, noHandler))
			})
		},
		"in process": func(t *testing.T) *RegisteredCommand {
			return bridgedFailurePlugin(t, 10*time.Second, func() (*rpc.ExecuteCommandOutput, error) {
				return nil, rpc.NewCodedError(rpc.CodeNoHandler, noHandler)
			})
		},
	} {
		t.Run(name, func(t *testing.T) {
			resp, err := NewDispatcher().routeToProcess(nil, command(t), nil, "*")
			require.NoError(t, err)
			assert.Equal(t, plugin.StatusError, resp.Status)
			requireOneFix(t, resp.Error,
				`plugin "edge-failure" registered the command "show zz-failure state" and cannot run it`,
				"contact the maintainer of plugin edge-failure for a corrected build")
		})
	}
}

// TestUndrainedPluginCommandNamesTheFix words a command that waits for the
// events queued for its plugin, when they were not applied.
//
// VALIDATES: a plugin that stopped, or lost its connection, between the drain
// and the send gets the refusal it gets when it was down before, with its
// restart; a command another process took over, and an event the plugin
// refused, name ze show errors. None of them says the command may have run.
// PREVENTS: ze show errors for a plugin that only has to be restarted.
func TestUndrainedPluginCommandNamesTheFix(t *testing.T) {
	down := process.NewProcess(plugin.PluginConfig{Name: failureEndpoint})
	up := process.NewProcess(plugin.PluginConfig{Name: failureEndpoint})
	up.SetRunning(true)
	const notSent = "Cannot run show zz-failure state on plugin edge-failure"
	for _, tc := range []struct {
		name     string
		proc     *process.Process
		drain    error
		sentinel error
		problem  string
		fix      string
	}{
		{"process stopped", down, ErrPluginProcessNotRunning, ErrPluginProcessNotRunning, "is not running", failureRestart},
		{"queue ended with its process", down, fmt.Errorf("plugin edge-failure: event owner stopped: %w", process.ErrConnectionClosed),
			ErrPluginProcessNotRunning, "is not running", failureRestart},
		{"queue ended with its connection", up, fmt.Errorf("plugin edge-failure: event owner stopped: %w", process.ErrConnectionClosed),
			ErrPluginConnectionClosed, "is closed", failureRestart},
		{"connection replaced", up, ErrPluginConnectionClosed, ErrPluginConnectionClosed, "is closed", failureRestart},
		{"owner replaced", up, errCommandOwnerReplaced, ErrPluginProcessNotRunning, notSent, "ze show errors"},
		{"event refused", up, errors.New("the plugin refused the event"), nil, notSent, "ze show errors"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			refusal := undrainedCommandRefusal(failureContext(failureEndpoint), failureRegistration(tc.proc, time.Second), tc.drain)
			requireOneFix(t, refusal.Error(), tc.problem, tc.fix)
			if tc.sentinel != nil {
				require.ErrorIs(t, refusal, tc.sentinel)
			}
		})
	}

	// The route: a process whose event queue never started ended its drain.
	t.Run("route", func(t *testing.T) {
		cmd := forkedFailurePluginNotAsked(t)
		_, err := NewDispatcher().routeToProcessWithEvents(failureContext(failureEndpoint), cmd, nil, nil, "*", true)
		require.ErrorIs(t, err, ErrPluginConnectionClosed)
		requireOneFix(t, err.Error(), "was not run", failureRestart)
	})
}

// forkedFailurePluginNotAsked registers failureCommand on a plugin ze holds a
// connection to and that no command reaches.
func forkedFailurePluginNotAsked(t *testing.T) *RegisteredCommand {
	t.Helper()
	engineSide, pluginSide := net.Pipe()
	t.Cleanup(func() { _ = engineSide.Close() })
	t.Cleanup(func() { _ = pluginSide.Close() })
	proc := process.NewProcess(plugin.PluginConfig{Name: failureEndpoint})
	proc.SetConn(muxPluginConn(t, engineSide))
	proc.SetRunning(true)
	return failureRegistration(proc, time.Second)
}

// TestUnreadablePluginAnswerNamesTheFix drives a command whose plugin answers
// a document that is not JSON.
//
// VALIDATES: the answer is an operator error naming the plugin and the
// command, whose fix, show errors, finds the event this answer raised.
// PREVENTS: "failed to read answer: ..." with no plugin and no fix, and a fix
// that sends the operator to a list that does not hold the failure.
func TestUnreadablePluginAnswerNamesTheFix(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	cmd := bridgedFailurePlugin(t, 10*time.Second, func() (*rpc.ExecuteCommandOutput, error) {
		return &rpc.ExecuteCommandOutput{Status: plugin.StatusDone, Data: json.RawMessage("not json")}, nil
	})
	resp, err := NewDispatcher().routeToProcess(nil, cmd, nil, "*")
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusError, resp.Status)
	requireOneFix(t, resp.Error,
		`ze cannot read the answer of plugin "edge-failure" to the command "show zz-failure state"`, fixShowErrors)
	assert.Contains(t, resp.Error, "answer document is not JSON")

	event := serverEventOf(CodeDoctorPluginAnswerUndelivered)
	require.NotNil(t, event, "no event on the bus: %v", report.Errors(0))
	assert.Equal(t, failureCommand, event.Subject)
	assert.Contains(t, event.Message, failureEndpoint)
}
