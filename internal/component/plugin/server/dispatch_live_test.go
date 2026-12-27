// Design: docs/architecture/diagnostics/production-diagnostics.md -- server watchdog probes for config tx lock and hung command handlers
// Related: ../dispatch/command_timeout_test.go -- pure Dispatcher timeout, ring-bound, and cap unit tests

package server

import (
	"context"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func TestServerWatchdogProbes(t *testing.T) {
	d := dispatch.NewDispatcher()
	d.SetHandlerTimeout(15 * time.Millisecond)
	s := &Server{dispatcher: d}
	s.setTxLockStallThreshold(15 * time.Millisecond)

	if stalled, _, _ := s.txLockWatchdogProbe(); stalled {
		t.Fatal("txLockWatchdogProbe reported stalled while unlocked")
	}
	if stalled, _, _ := s.hungHandlerWatchdogProbe(); stalled {
		t.Fatal("hungHandlerWatchdogProbe reported stalled with 0 hung handlers")
	}

	if !s.reload.tryAcquire() {
		t.Fatal("txLock.tryAcquire failed")
	}
	t.Cleanup(s.reload.release)

	if stalled, _, _ := s.txLockWatchdogProbe(); stalled {
		t.Fatal("txLockWatchdogProbe reported stalled immediately after acquire")
	}

	time.Sleep(25 * time.Millisecond)
	stalled, detail, held := s.txLockWatchdogProbe()
	if !stalled {
		t.Fatal("txLockWatchdogProbe did not report stall past threshold")
	}
	if detail == "" || held <= 15*time.Millisecond {
		t.Fatalf("txLockWatchdogProbe detail=%q held=%v, want non-empty detail and held > 15ms", detail, held)
	}

	unblock := make(chan struct{})
	t.Cleanup(func() { close(unblock) })
	if err := d.Register("show watchdog wedged", func(_ *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		<-unblock
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}, "watchdog wedged test"); err != nil {
		t.Fatalf("Register: %v", err)
	}
	_, _ = d.Dispatch(&dispatch.CommandContext{Server: runtimeOf(s)}, "show watchdog wedged")
	if hungStalled, hungDetail, _ := s.hungHandlerWatchdogProbe(); !hungStalled || !strings.Contains(hungDetail, "1 hung command handler") {
		t.Fatalf("hungHandlerWatchdogProbe = (%v, %q), want stalled with count", hungStalled, hungDetail)
	}
}

// TestDispatchJSONFormatAnswersTheDocument asks whether a chain ending in a
// format that prints JSON (`| json`, `| raw`) answers a data caller the JSON
// document the rendering surface prints, not that document quoted as a string.
func TestDispatchJSONFormatAnswersTheDocument(t *testing.T) {
	t.Parallel()
	for _, line := range []string{"test rows | json", "test rows | raw", "test rows | count | json"} {
		t.Run(line, func(t *testing.T) {
			t.Parallel()
			d, calls := rowsTarget(t)
			resp, err := d.Dispatch(&dispatch.CommandContext{Username: "alice"}, line)
			require.NoError(t, err)
			assert.Equal(t, int32(1), calls.Load())
			assert.IsType(t, plugin.RawJSON(""), resp.Data, "a JSON format answers a document")
			assert.JSONEq(t, surfaceAnswer(t, line, rowsDocument), dataOf(t, resp),
				"the document the rendering surface prints for the line")
		})
	}
}

// TestDispatchCommandCarriesRenderedText asks whether a plugin's
// dispatch-command of a line with a text format receives the rendered text as
// a JSON string on every transport: the DirectBridge value, the DirectBridge
// answer and the socket (T-1, AC-5).
func TestDispatchCommandCarriesRenderedText(t *testing.T) {
	t.Parallel()
	const line = "test rows | table"
	want := surfaceAnswer(t, line, rowsDocument)

	t.Run("dispatch-command", func(t *testing.T) {
		t.Parallel()
		d, _ := rowsTarget(t)
		s := &Server{subscriptions: newSubscriptionManager(), dispatcher: d}
		s.ctx, s.cancel = context.WithCancel(context.Background())
		defer s.cancel()
		proc := process.NewProcess(plugin.PluginConfig{Name: "rendered-bridge"})
		proc.SetRegistration(&plugin.PluginRegistration{Sends: []rpc.MessageSendDecl{{Message: cliTestRows}}})
		out, err := pipeChainBridge(s, proc).DispatchCommand(t.Context(), line)
		require.NoError(t, err)
		require.NotNil(t, out)
		assert.Equal(t, plugin.StatusDone, out.Status, out.Error)
		var text string
		require.NoError(t, json.Unmarshal(out.Data, &text), "the data is one JSON string")
		assert.Equal(t, want, text)
	})

	t.Run("dispatch-command answer", func(t *testing.T) {
		t.Parallel()
		d, _ := rowsTarget(t)
		s := &Server{subscriptions: newSubscriptionManager(), dispatcher: d}
		s.ctx, s.cancel = context.WithCancel(context.Background())
		defer s.cancel()
		proc := process.NewProcess(plugin.PluginConfig{Name: "rendered-answer"})
		proc.SetRegistration(&plugin.PluginRegistration{Sends: []rpc.MessageSendDecl{{Message: cliTestRows}}})
		answer, err := pipeChainBridge(s, proc).DispatchCommandAnswer(t.Context(), line)
		require.NoError(t, err)
		require.NotNil(t, answer)
		var items [][]byte
		for record := range answer.Records {
			items = append(items, record.Item)
		}
		require.Len(t, items, 1, "the text is one document")
		var text string
		require.NoError(t, json.Unmarshal(items[0], &text))
		assert.Equal(t, want, text)
	})

	t.Run("socket", func(t *testing.T) {
		t.Parallel()
		d, _ := rowsTarget(t)
		pluginSide, engineSide := net.Pipe()
		t.Cleanup(func() { _ = pluginSide.Close() })
		t.Cleanup(func() { _ = engineSide.Close() })
		proc := process.NewProcess(plugin.PluginConfig{Name: "rendered-socket"})
		proc.SetRegistration(&plugin.PluginRegistration{Sends: []rpc.MessageSendDecl{{Message: cliTestRows}}})
		proc.SetConn(ipc.NewPluginConn(engineSide, engineSide))
		s := &Server{subscriptions: newSubscriptionManager(), dispatcher: d}
		s.ctx, s.cancel = context.WithCancel(context.Background())
		defer s.cancel()
		handlerDone := make(chan struct{})
		go func() {
			defer close(handlerDone)
			s.handleSingleProcessCommandsRPC(proc)
		}()

		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		status, data, err := dispatchAnswerOverSocket(ctx, pluginSide, &rpc.DispatchCommandInput{Command: line})
		require.NoError(t, err)
		assert.Equal(t, rpc.StatusDone, status)
		var text string
		require.NoError(t, json.Unmarshal(data, &text), "the data is one JSON string")
		assert.Equal(t, want, text)

		require.NoError(t, pluginSide.Close())
		select {
		case <-handlerDone:
		case <-time.After(2 * time.Second):
			t.Fatal("handler did not exit")
		}
	})
}
