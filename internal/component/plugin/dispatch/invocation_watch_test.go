// Design: docs/architecture/api/commands.md -- when an invocation that outlived its bound really ends
// Related: invocation_watch.go -- InvocationWatch
// Related: plugin_call_watch.go -- the forwarded plugin calls
// Related: panic_guard.go -- the panic boundary of a handler call

package dispatch

import (
	"context"
	"encoding/json"
	"iter"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/opid"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	watchedCommand = "show watched test"
	nestedCommand  = "show nested test"
	// watchedLimit is short because the tests that use it wait for it to pass.
	watchedLimit = 25 * time.Millisecond
	// watchedRowsBeforeHold makes a producer stream: it holds that many rows
	// before it writes the head.
	watchedRowsBeforeHold = rpc.AnswerBufferThreshold + 1
	panicSecret           = "secret-of-the-command"
)

// watchedCaller answers a caller whose dispatches report to the watch, and the
// function that makes the caller leave.
func watchedCaller(t *testing.T, d *Dispatcher) (*CommandContext, *InvocationWatch, context.CancelFunc) {
	t.Helper()
	watch := &InvocationWatch{}
	ctx, leave := context.WithCancel(WithInvocationWatch(context.Background(), watch))
	t.Cleanup(leave)
	return &CommandContext{
		Server: &stubRuntime{dispatcher: d}, Username: "alice", Surface: audit.CLI, RequestContext: ctx,
	}, watch, leave
}

// gate holds a handler or a plugin until the test opens it. The test MUST
// register open as a cleanup after the plugin it holds, so a failed test opens
// it before the plugin's own cleanup waits.
type gate struct {
	started chan struct{}
	release chan struct{}
	open    func()
}

func newGate() *gate {
	g := &gate{started: make(chan struct{}), release: make(chan struct{})}
	g.open = sync.OnceFunc(func() { close(g.release) })
	return g
}

// hold says the work began and waits for the gate, whatever its caller does.
func (g *gate) hold() {
	close(g.started)
	<-g.release
}

func inBackground(call func() (*plugin.Response, error)) <-chan handlerCallResult {
	answered := make(chan handlerCallResult, 1)
	go func() {
		resp, err := call()
		answered <- handlerCallResult{resp: resp, err: err}
	}()
	return answered
}

func requireIdle(t *testing.T, watch *InvocationWatch) {
	t.Helper()
	select {
	case <-watch.Idle():
	case <-time.After(10 * time.Second):
		t.Fatalf("the watch still counts %d", watch.Running())
	}
	require.Zero(t, watch.Running())
}

func requireNoLimit(t *testing.T, watch *InvocationWatch) {
	t.Helper()
	limit, expired := watch.ExpiredLimit()
	require.False(t, expired, "no execution limit expired, and the watch names %+v", limit)
}

func doneResponse() *plugin.Response { return &plugin.Response{Status: plugin.StatusDone} }

// TestInvocationWatch covers the watch a caller attaches to a dispatch.
//
// VALIDATES: AC-24 and AC-25 of spec-fleet-9-device-command-relay in the
// dispatcher: an invocation is counted from its start to its real end, on every
// route and every way it can end, the limit that expired is named, and a panic
// ends only its own command.
// PREVENTS: a caller that reads the answer of a canceled command as the end of
// its work, a count that is never released or released twice, and a handler
// defect that ends the process.
func TestInvocationWatch(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"canceled handler that ignores its context", watchCancelledHandler},
		{"nested dispatch", watchNestedDispatch},
		{"plugin document in process", watchBridgedDocument},
		{"plugin in process whose connection ends", watchBridgedConnectionEnd},
		{"plugin document over a connection", watchForkedDocument},
		{"plugin whose connection ends", watchForkedConnectionEnd},
		{"plugin streamed answer the caller stops reading", watchStreamedAnswerLeft},
		{"plugin streamed answer read to its end", watchStreamedAnswerRead},
		{"plugin streamed answer cut by its limit", watchStreamedAnswerLimit},
		{"plugin streamed answer the caller cancels", watchStreamedAnswerCancelled},
		{"proxied streamed answer cut by the handler's limit", watchProxyLimitDuringWalk},
		{"question past its own limit", watchQuestionPastItsLimit},
		{"subsystem command", watchSubsystem},
		{"handler that returns at its limit", watchLimitReturned},
		{"handler that ignores its limit", watchLimitIgnored},
		{"plugin command past its limit", watchPluginLimit},
		{"caller deadline is not an execution limit", watchCallerDeadline},
		{"caller that already left", watchCallerGone},
		{"handler with no deadline", watchUnboundedHandler},
		{"panic", watchPanic},
		{"panic after the handler was marked hung", watchPanicAfterHung},
		{"panic in a handler with no deadline", watchPanicUnbounded},
		{"handler that ends its goroutine", watchGoexit},
		{"no watch", watchAbsent},
	} {
		t.Run(tc.name, tc.run)
	}
}

func watchCancelledHandler(t *testing.T) {
	d := NewDispatcher()
	g := newGate()
	t.Cleanup(g.open)
	require.NoError(t, d.Register(watchedCommand, func(*CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
		g.hold()
		return doneResponse(), nil
	}, "test"))
	caller, watch, leave := watchedCaller(t, d)

	answered := inBackground(func() (*plugin.Response, error) { return d.Dispatch(caller, watchedCommand) })
	<-g.started
	require.Equal(t, 1, watch.Running())
	leave()
	require.ErrorIs(t, (<-answered).err, context.Canceled)
	require.Equal(t, 1, watch.Running(), "the caller has its answer and the handler still runs")

	g.open()
	requireIdle(t, watch)
	requireNoLimit(t, watch)
	require.Zero(t, d.HungHandlerCount(), "a canceled handler is not a hung one")
}

func watchNestedDispatch(t *testing.T) {
	d := NewDispatcher()
	g := newGate()
	t.Cleanup(g.open)
	require.NoError(t, d.Register(nestedCommand, func(*CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
		g.hold()
		return doneResponse(), nil
	}, "test"))
	require.NoError(t, d.Register(watchedCommand, func(ctx *CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		return d.Dispatch(ctx, nestedCommand)
	}, "test"))
	caller, watch, leave := watchedCaller(t, d)

	answered := inBackground(func() (*plugin.Response, error) { return d.Dispatch(caller, watchedCommand) })
	<-g.started
	require.Equal(t, 2, watch.Running(), "the outer and the nested handler")
	leave()
	<-answered
	require.Positive(t, watch.Running(), "the nested handler still runs")

	g.open()
	requireIdle(t, watch)
}

// requirePluginOutlives leaves while the plugin works, and checks that the
// command is counted until end runs and not after.
func requirePluginOutlives(t *testing.T, cmd *RegisteredCommand, started <-chan struct{}, end func()) {
	t.Helper()
	d := NewDispatcher()
	caller, watch, leave := watchedCaller(t, d)
	answered := inBackground(func() (*plugin.Response, error) { return d.RouteToProcess(caller, cmd, nil, "*") })
	<-started
	leave()
	answer := <-answered
	require.NoError(t, answer.err)
	require.Equal(t, plugin.StatusError, answer.resp.Status)
	require.Contains(t, answer.resp.Error, `ze stopped waiting for plugin "`+failureEndpoint+`"`)
	require.Equal(t, 1, watch.Running(), "the plugin still runs the command")

	end()
	requireIdle(t, watch)
	requireNoLimit(t, watch)
}

func watchBridgedDocument(t *testing.T) {
	g := newGate()
	cmd := bridgedFailurePlugin(t, 10*time.Second, func() (*rpc.ExecuteCommandOutput, error) {
		g.hold()
		return &rpc.ExecuteCommandOutput{Status: plugin.StatusDone, Data: json.RawMessage(`{"a":1}`)}, nil
	})
	t.Cleanup(g.open)
	requirePluginOutlives(t, cmd, g.started, g.open)
}

func watchBridgedConnectionEnd(t *testing.T) {
	engineSide, pluginSide := net.Pipe()
	t.Cleanup(func() { _ = engineSide.Close() })
	t.Cleanup(func() { _ = pluginSide.Close() })
	bridge := rpc.NewDirectBridge()
	bridge.SetExecuteCommand(func(string, string, []string, string, []rpc.PipeOperation) (*rpc.ExecuteCommandOutput, error) {
		return &rpc.ExecuteCommandOutput{Status: plugin.StatusDone}, nil
	})
	bridge.SetReady()
	conn := muxPluginConn(t, engineSide)
	conn.SetBridge(bridge)
	proc := process.NewProcess(plugin.PluginConfig{Name: failureEndpoint})
	proc.SetConn(conn)
	proc.SetRunning(true)

	// A plugin that takes the command and never answers it.
	started := make(chan struct{})
	go func() {
		<-bridge.ExecuteCommandRequests()
		close(started)
	}()
	end := sync.OnceFunc(bridge.CloseCallbacks)
	t.Cleanup(end)
	requirePluginOutlives(t, failureRegistration(proc, 10*time.Second), started, end)
}

func watchForkedDocument(t *testing.T) {
	g := newGate()
	cmd := forkedFailurePlugin(t, 10*time.Second, func(_ *rpc.Conn, side net.Conn, id uint64) {
		g.hold()
		_ = rpc.WriteDocumentAnswer(side, id, rpc.AnswerTail{}, json.RawMessage(`{"a":1}`))
	})
	t.Cleanup(g.open)
	requirePluginOutlives(t, cmd, g.started, g.open)
}

func watchForkedConnectionEnd(t *testing.T) {
	g := newGate()
	cmd := forkedFailurePlugin(t, 10*time.Second, func(_ *rpc.Conn, side net.Conn, _ uint64) {
		g.hold()
		_ = side.Close()
	})
	t.Cleanup(g.open)
	requirePluginOutlives(t, cmd, g.started, g.open)
}

// heldRows yields the rows that open a streamed answer, waits for g, then
// yields one more.
func heldRows(g *gate) iter.Seq[rpc.RowRecord] {
	return func(yield func(rpc.RowRecord) bool) {
		row := rpc.RowRecord{Item: rpc.RawRow(`{"name":"row"}`)}
		for range watchedRowsBeforeHold {
			if !yield(row) {
				return
			}
		}
		g.hold()
		yield(row)
	}
}

// streamingPlugin is a forked plugin that streams heldRows.
func streamingPlugin(t *testing.T, g *gate) *RegisteredCommand {
	t.Helper()
	cmd := forkedFailurePlugin(t, 10*time.Second, func(_ *rpc.Conn, side net.Conn, id uint64) {
		_ = rpc.WriteRecordAnswer(side, id, rpc.AnswerTail{Key: "rows"}, heldRows(g))
	})
	t.Cleanup(g.open)
	return cmd
}

func streamedRows(t *testing.T, resp *plugin.Response, err error) plugin.Records {
	t.Helper()
	require.NoError(t, err)
	require.NotNil(t, resp)
	require.Empty(t, resp.Error)
	records, streamed := resp.Data.(plugin.Records)
	require.True(t, streamed, "the answer is %T, want streamed rows", resp.Data)
	return records
}

// requireWholeWalk opens g and reads every row, and refuses a rejected one,
// which is how an answer that broke off reads.
func requireWholeWalk(t *testing.T, records plugin.Records, g *gate) {
	t.Helper()
	g.open()
	rows := 0
	for row := range records.Rows {
		require.Nil(t, row.Fault, "row %d is a rejected row", rows)
		rows++
	}
	require.Equal(t, watchedRowsBeforeHold+1, rows)
}

func watchStreamedAnswerLeft(t *testing.T) {
	d := NewDispatcher()
	g := newGate()
	cmd := streamingPlugin(t, g)
	caller, watch, _ := watchedCaller(t, d)
	resp, err := d.RouteToProcess(caller, cmd, nil, "*")
	// The consumer takes one row and stops.
	streamedRows(t, resp, err).Rows(func(rpc.RowRecord) bool { return false })
	<-g.started
	require.Equal(t, 1, watch.Running(), "the plugin still produces the answer")

	g.open()
	requireIdle(t, watch)
	requireNoLimit(t, watch)
}

func watchStreamedAnswerRead(t *testing.T) {
	d := NewDispatcher()
	g := newGate()
	cmd := streamingPlugin(t, g)
	caller, watch, _ := watchedCaller(t, d)
	resp, err := d.RouteToProcess(caller, cmd, nil, "*")
	records := streamedRows(t, resp, err)
	requireWholeWalk(t, records, g)
	require.False(t, records.Stopped())
	require.Zero(t, watch.Running(), "a caller that read the whole answer finds nothing running")
}

func watchStreamedAnswerLimit(t *testing.T) {
	watch := &InvocationWatch{}
	limit := &limitCause{InvocationLimit{Command: failureCommand, Plugin: failureEndpoint, Limit: time.Minute}}
	ctx, end := context.WithCancelCause(WithInvocationWatch(context.Background(), watch))
	t.Cleanup(func() { end(nil) })
	g := newGate()
	t.Cleanup(g.open)
	answer, ending, err := callPlugin(ctx, failureCommand, "", func(context.Context) (*rpc.Answer, error) {
		return rpc.NewAnswer(rpc.AnswerTail{Type: rpc.AnswerTypeMap}, rpc.AnswerTail{Count: 1}, func(yield func(rpc.Record) bool) {
			if yield(rpc.Record{Item: json.RawMessage(`{}`)}) {
				g.hold()
			}
		}), nil
	})
	require.NoError(t, err)
	rows := 0
	for range answer.Records {
		rows++
		<-g.started
		end(limit)
	}
	require.Equal(t, 1, rows)
	require.ErrorIs(t, ending.Err(), context.Canceled)
	_, metadataErr := ending.RecordAnswerMetadata()
	require.Error(t, metadataErr, "a cut answer has no terminator")
	expired, reached := watch.ExpiredLimit()
	require.True(t, reached)
	require.Equal(t, limit.InvocationLimit, expired)
	require.Equal(t, 1, watch.Running())

	g.open()
	requireIdle(t, watch)
}

// requireCutWalk reads every row and requires that the answer broke off: its
// last row is the one rejected row, which says so. atFirst runs in the walk, on
// the first row.
func requireCutWalk(t *testing.T, records plugin.Records, atFirst func()) {
	t.Helper()
	rows, rejected := 0, 0
	for row := range records.Rows {
		require.Zero(t, rejected, "a row follows the rejected one")
		if rows == 0 {
			atFirst()
		}
		rows++
		if row.Fault != nil {
			rejected++
		}
	}
	require.Equal(t, 1, rejected, "the walk of %d rows does not say that it broke off", rows)
	require.True(t, records.Stopped())
}

// watchStreamedAnswerCancelled has the caller leave while it reads the rows of
// a plugin behind a connection, which still produces them.
func watchStreamedAnswerCancelled(t *testing.T) {
	d := NewDispatcher()
	g := newGate()
	cmd := streamingPlugin(t, g)
	caller, watch, leave := watchedCaller(t, d)
	resp, err := d.RouteToProcess(caller, cmd, nil, "*")
	requireCutWalk(t, streamedRows(t, resp, err), func() {
		<-g.started
		leave()
	})
	require.Equal(t, 1, watch.Running(), "the plugin still produces the answer")
	requireNoLimit(t, watch)

	g.open()
	requireIdle(t, watch)
	requireNoLimit(t, watch)
}

// watchProxyLimitDuringWalk has a builtin hand on the rows of a plugin that
// stops producing them, until the limit of the builtin passes in the walk. The
// limit of the plugin is longer and never passes. The clock of the test moves
// only while every goroutine waits, so the rows before the hold always arrive
// before the limit.
func watchProxyLimitDuringWalk(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := NewDispatcher()
		d.SetHandlerTimeout(watchedLimit)
		g := newGate()
		cmd := streamingPlugin(t, g)
		caller, watch, _ := watchedCaller(t, d)
		resp, err := d.invokeHandlerBounded(&lineHandoff{}, caller, &Command{
			Name: watchedCommand,
			Handler: func(ctx *CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
				return d.RouteToProcess(ctx, cmd, nil, "*")
			},
		}, command.ValidatedArgs{})
		records := streamedRows(t, resp, err)
		requireNoLimit(t, watch)

		requireCutWalk(t, records, func() {})
		limit, expired := watch.ExpiredLimit()
		require.True(t, expired, "the limit that cut the rows is reported")
		require.Equal(t, InvocationLimit{Command: watchedCommand, Limit: watchedLimit}, limit)
		require.Equal(t, 1, watch.Running(), "the plugin still produces the answer")

		g.open()
		requireIdle(t, watch)
	})
}

// watchQuestionPastItsLimit has a handler ask a plugin a question of its own,
// as argument completion does, and return once the limit of the question
// passed. The plugin still works on the question. The clock of the test moves
// only while every goroutine waits, so the plugin always has the question
// before the limit.
func watchQuestionPastItsLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := NewDispatcher()
		g := newGate()
		cmd := forkedFailurePlugin(t, 10*time.Second, func(_ *rpc.Conn, side net.Conn, id uint64) {
			g.hold()
			_ = rpc.WriteDocumentAnswer(side, id, rpc.AnswerTail{}, json.RawMessage(`{"a":1}`))
		})
		t.Cleanup(g.open)
		caller, watch, _ := watchedCaller(t, d)
		during := 0
		var askErr error
		require.NoError(t, d.Register(watchedCommand, func(ctx *CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
			question, end := context.WithTimeout(ctx.Context(), watchedLimit)
			defer end()
			_, askErr = cmd.Process.Conn().SendExecuteCommand(question, &rpc.ExecuteCommandInput{Command: failureCommand})
			during = watch.Running()
			return doneResponse(), nil
		}, "test"))

		resp, err := d.Dispatch(caller, watchedCommand)
		require.NoError(t, err)
		require.Equal(t, plugin.StatusDone, resp.Status)
		require.ErrorIs(t, askErr, context.DeadlineExceeded)
		require.Equal(t, 1, during, "the handler alone is counted while it asks")
		<-g.started
		require.Zero(t, watch.Running(), "the handler returned, and its question holds nothing")
		requireNoLimit(t, watch)
	})
}

// watchedSubsystem is a subsystem that serves failureCommand with handle.
type watchedSubsystem struct {
	handle func(context.Context) (*plugin.Response, error)
}

func (s watchedSubsystem) MatchCommand(string) string { return failureCommand }

func (s watchedSubsystem) Handle(ctx context.Context, _ string, _ []rpc.PipeOperation) (*plugin.Response, error) {
	return s.handle(ctx)
}

func watchSubsystem(t *testing.T) {
	d := NewDispatcher()
	g := newGate()
	t.Cleanup(g.open)
	callEnded := make(chan error, 1)
	target := watchedSubsystem{handle: func(ctx context.Context) (*plugin.Response, error) {
		g.hold()
		callEnded <- ctx.Err()
		return doneResponse(), nil
	}}
	caller, watch, leave := watchedCaller(t, d)
	answered := inBackground(func() (*plugin.Response, error) { return d.DispatchSubsystem(caller, target, failureCommand) })
	<-g.started
	leave()
	answer := <-answered
	require.ErrorIs(t, answer.err, context.Canceled)
	require.Equal(t, plugin.StatusError, answer.resp.Status)
	require.Equal(t, 1, watch.Running())

	g.open()
	requireIdle(t, watch)
	require.NoError(t, <-callEnded, "the call outlives the caller, so its real end is known")

	watch = &InvocationWatch{}
	caller.RequestContext = WithInvocationWatch(context.Background(), watch)
	resp, err := d.DispatchSubsystem(caller, watchedSubsystem{handle: func(context.Context) (*plugin.Response, error) {
		return doneResponse(), nil
	}}, failureCommand)
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)
	require.Zero(t, watch.Running())
}

// watchLimitReturned has a handler return when its limit ends its context. The
// clock of the test moves only while every goroutine waits, so the grace the
// dispatcher gives the handler cannot pass before the handler ran.
func watchLimitReturned(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := NewDispatcher()
		d.SetHandlerTimeout(watchedLimit)
		require.NoError(t, d.Register(watchedCommand, func(ctx *CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
			<-ctx.Context().Done()
			return nil, context.Cause(ctx.Context())
		}, "test"))
		caller, watch, _ := watchedCaller(t, d)
		_, err := d.Dispatch(caller, watchedCommand)
		require.ErrorIs(t, err, context.DeadlineExceeded, "the cause still reads as an expired deadline")
		require.EqualError(t, err, context.DeadlineExceeded.Error())
		limit, expired := watch.ExpiredLimit()
		require.True(t, expired)
		require.Equal(t, InvocationLimit{Command: watchedCommand, Limit: watchedLimit}, limit)
		require.Zero(t, watch.Running(), "the handler returned, so its limit holds nothing")
	})
}

func watchLimitIgnored(t *testing.T) {
	d := NewDispatcher()
	d.SetHandlerTimeout(watchedLimit)
	g := newGate()
	t.Cleanup(g.open)
	require.NoError(t, d.Register(watchedCommand, func(*CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
		g.hold()
		return doneResponse(), nil
	}, "test"))
	caller, watch, _ := watchedCaller(t, d)
	resp, err := d.Dispatch(caller, watchedCommand)
	require.NoError(t, err)
	require.Contains(t, resp.Error, "command handler timed out: "+watchedCommand)
	limit, expired := watch.ExpiredLimit()
	require.True(t, expired, "the caller reads the limit with the answer")
	require.Equal(t, InvocationLimit{Command: watchedCommand, Limit: watchedLimit}, limit)
	require.Equal(t, 1, watch.Running())
	require.Equal(t, 1, d.HungHandlerCount())

	g.open()
	requireIdle(t, watch)
	require.Zero(t, d.HungHandlerCount())
}

func watchPluginLimit(t *testing.T) {
	d := NewDispatcher()
	// The plugin takes the command and never answers it.
	cmd := bridgedFailurePlugin(t, watchedLimit, nil)
	caller, watch, _ := watchedCaller(t, d)
	resp, err := d.RouteToProcess(caller, cmd, nil, "*")
	require.NoError(t, err)
	require.Contains(t, resp.Error, `ze stopped waiting for plugin "`+failureEndpoint+`"`)
	limit, expired := watch.ExpiredLimit()
	require.True(t, expired)
	require.Equal(t, InvocationLimit{Command: failureCommand, Plugin: failureEndpoint, Limit: watchedLimit}, limit)
	require.Equal(t, 1, watch.Running())
}

func watchCallerDeadline(t *testing.T) {
	d := NewDispatcher()
	require.NoError(t, d.Register(watchedCommand, func(ctx *CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		<-ctx.Context().Done()
		return nil, ctx.Context().Err()
	}, "test"))
	caller, watch, _ := watchedCaller(t, d)
	ctx, cancel := context.WithTimeout(caller.RequestContext, watchedLimit)
	t.Cleanup(cancel)
	caller.RequestContext = ctx
	_, err := d.Dispatch(caller, watchedCommand)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	requireIdle(t, watch)
	requireNoLimit(t, watch)
}

func watchCallerGone(t *testing.T) {
	d := NewDispatcher()
	cmd := forkedFailurePluginNotAsked(t)
	caller, watch, leave := watchedCaller(t, d)
	leave()
	resp, err := d.RouteToProcess(caller, cmd, nil, "*")
	require.NoError(t, err)
	require.Equal(t, plugin.StatusError, resp.Status)
	require.Zero(t, watch.Running(), "nothing was sent")

	_, err = d.DispatchSubsystem(caller, watchedSubsystem{handle: func(context.Context) (*plugin.Response, error) {
		t.Error("the subsystem was asked for a caller that left")
		return doneResponse(), nil
	}}, failureCommand)
	require.ErrorIs(t, err, context.Canceled)
	require.Zero(t, watch.Running())
}

// unboundedCaller is a watched caller whose dispatch a plugin made, which gives
// the handler no deadline.
func unboundedCaller(t *testing.T, d *Dispatcher) (*CommandContext, *InvocationWatch) {
	t.Helper()
	caller, watch, _ := watchedCaller(t, d)
	caller.Process = process.NewProcess(plugin.PluginConfig{Name: failureEndpoint})
	return caller, watch
}

func watchUnboundedHandler(t *testing.T) {
	d := NewDispatcher()
	caller, watch := unboundedCaller(t, d)
	during := 0
	resp, err := d.invokeHandlerBounded(&lineHandoff{}, caller, &Command{
		Name: watchedCommand,
		Handler: func(*CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
			during = watch.Running()
			return doneResponse(), nil
		},
	}, command.ValidatedArgs{})
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)
	require.Equal(t, 1, during)
	require.Zero(t, watch.Running())
}

// requirePanicAnswer checks what the caller of a command that panicked reads:
// an operator error that names the command and the crash record, and nothing of
// the panic itself.
func requirePanicAnswer(t *testing.T, resp *plugin.Response, err error) {
	t.Helper()
	require.NoError(t, err)
	require.NotNil(t, resp)
	require.Equal(t, plugin.StatusError, resp.Status)
	assert.NotContains(t, resp.Error, panicSecret)
	crashes := crashlog.ListCrashes()
	require.Len(t, crashes, 1)
	require.Equal(t, crashlog.KindRecovered, crashes[0].Kind)
	require.Contains(t, crashlog.ReadCrash(crashes[0].Name), panicSecret, "the record holds the panic")
	requireOneFix(t, resp.Error, "command failed inside Ze: "+watchedCommand, "ze show crashes | limit name "+crashes[0].Name)
	assert.Contains(t, resp.Error, "This command may have left a lock held: "+hungHandlerFix+
		" shows what waits for a lock, and a restart of ze clears it")
}

func countedPanics(t *testing.T) uint64 {
	t.Helper()
	count, declared := commandPanics().guard.Panics(taskHandler)
	require.True(t, declared)
	return count
}

func watchPanic(t *testing.T) {
	t.Cleanup(crashlog.SetCrashDirForTest(t.TempDir()))
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	registry := metrics.NewPrometheusRegistry()
	SetPanicMetrics(registry)
	before := countedPanics(t)

	d := NewDispatcher()
	var held sync.Mutex
	require.NoError(t, d.Register(watchedCommand, func(*CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
		held.Lock()
		defer held.Unlock()
		panic(panicSecret)
	}, "test"))
	caller, watch, _ := watchedCaller(t, d)
	caller.RequestContext, _ = opid.Ensure(caller.RequestContext)
	require.NotEmpty(t, caller.OpID())
	resp, err := d.Dispatch(caller, watchedCommand)
	requirePanicAnswer(t, resp, err)
	assert.Contains(t, resp.Error, "(operation-id: "+caller.OpID()+")")

	require.True(t, held.TryLock(), "a lock the handler releases with defer is free")
	held.Unlock()
	require.Zero(t, watch.Running())
	require.Equal(t, before+1, countedPanics(t))

	raised := false
	raisedErrors := report.Errors(0)
	for i := range raisedErrors {
		raised = raised || raisedErrors[i].Code == "doctor-internal-defect"
	}
	require.True(t, raised, "no internal-defect event: %v", raisedErrors)

	page := httptest.NewRecorder()
	registry.Handler().ServeHTTP(page, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", http.NoBody))
	const series = `ze_task_panics_total{component="command",task="handler"}`
	require.Contains(t, page.Body.String(), series)
	require.NotContains(t, page.Body.String(), series+" 0\n")
}

func watchPanicAfterHung(t *testing.T) {
	t.Cleanup(crashlog.SetCrashDirForTest(t.TempDir()))
	d := NewDispatcher()
	d.SetHandlerTimeout(watchedLimit)
	g := newGate()
	t.Cleanup(g.open)
	require.NoError(t, d.Register(watchedCommand, func(*CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
		g.hold()
		panic(panicSecret)
	}, "test"))
	caller, watch, _ := watchedCaller(t, d)
	resp, err := d.Dispatch(caller, watchedCommand)
	require.NoError(t, err)
	require.Contains(t, resp.Error, "command handler timed out")
	require.Equal(t, int64(1), d.hungHandlers.active.Load())

	g.open()
	requireIdle(t, watch)
	require.Zero(t, d.hungHandlers.active.Load(), "the hung count is released once, never below zero")
	require.False(t, d.hungHandlers.shouldRefuse(watchedCommand))
}

func watchPanicUnbounded(t *testing.T) {
	t.Cleanup(crashlog.SetCrashDirForTest(t.TempDir()))
	d := NewDispatcher()
	caller, watch := unboundedCaller(t, d)
	resp, err := d.invokeHandlerBounded(&lineHandoff{}, caller, &Command{
		Name:    watchedCommand,
		Handler: func(*CommandContext, command.ValidatedArgs) (*plugin.Response, error) { panic(panicSecret) },
	}, command.ValidatedArgs{})
	requirePanicAnswer(t, resp, err)
	require.Zero(t, watch.Running())
}

func watchGoexit(t *testing.T) {
	d := NewDispatcher()
	require.NoError(t, d.Register(watchedCommand, func(*CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
		runtime.Goexit()
		return doneResponse(), nil
	}, "test"))
	caller, watch, _ := watchedCaller(t, d)
	_, err := d.Dispatch(caller, watchedCommand)
	require.ErrorIs(t, err, errHandlerNoAnswer, "a missing answer is never a success")
	require.Zero(t, watch.Running())
}

func watchAbsent(t *testing.T) {
	ctx := context.Background()
	require.Equal(t, ctx, WithInvocationWatch(ctx, nil))
	require.Nil(t, invocationWatchOf(ctx))

	idle := &InvocationWatch{}
	requireIdle(t, idle)
	end := idle.begin()
	end()
	end()
	requireIdle(t, idle)

	// The call runs under the caller's own context, as it did before the watch.
	caller, cancel := context.WithCancel(ctx)
	t.Cleanup(cancel)
	want := rpc.NewAnswer(rpc.AnswerTail{Type: rpc.AnswerTypeDocument}, rpc.AnswerTail{}, nil)
	var used context.Context
	got, ending, err := callPlugin(caller, failureCommand, "", func(callCtx context.Context) (*rpc.Answer, error) {
		used = callCtx
		return want, nil
	})
	require.NoError(t, err)
	require.Same(t, want, got)
	require.Same(t, want, ending)
	require.Equal(t, caller, used)
}

// TestProxiedStreamedAnswerIsWhole drives a builtin that forwards to a plugin
// which is still producing rows when the builtin returns.
//
// VALIDATES: the context of a builtin handler lives until its generated rows
// were read, so the forwarded answer arrives whole.
// PREVENTS: the end of the handler's context cutting the rows the plugin had
// not written yet, with a watch and without one.
func TestProxiedStreamedAnswerIsWhole(t *testing.T) {
	for _, watched := range []bool{false, true} {
		name := "without a watch"
		if watched {
			name = "with a watch"
		}
		t.Run(name, func(t *testing.T) {
			d := NewDispatcher()
			g := newGate()
			cmd := streamingPlugin(t, g)
			caller, watch, _ := watchedCaller(t, d)
			if !watched {
				caller.RequestContext = context.Background()
			}
			var handlerCtx context.Context
			resp, err := d.invokeHandlerBounded(&lineHandoff{}, caller, &Command{
				Name: watchedCommand,
				Handler: func(ctx *CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
					handlerCtx = ctx.Context()
					return d.RouteToProcess(ctx, cmd, nil, "*")
				},
			}, command.ValidatedArgs{})
			records := streamedRows(t, resp, err)
			<-g.started
			require.NoError(t, handlerCtx.Err())
			requireWholeWalk(t, records, g)
			require.ErrorIs(t, handlerCtx.Err(), context.Canceled, "the end of the walk releases the context")
			require.Zero(t, watch.Running())
		})
	}
}
