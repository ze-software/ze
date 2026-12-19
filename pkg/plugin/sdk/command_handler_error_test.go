// Design: docs/architecture/api/commands.md -- a registered plugin command that gets no answer
// Related: sdk_callbacks.go -- executeCommandValue, errNoCommandHandler
// Related: sdk_dispatch.go -- the two event loops, which answer rpc.CodeNoHandler

package sdk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// runTestPlugin runs p until the test ends and completes its startup.
func runTestPlugin(t *testing.T, p *Plugin, engine *engineSide) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		// The test ends the run by canceling it, and judges the answers.
		_ = p.Run(ctx, &Registration{}) //nolint:errcheck // see above
	}()
	t.Cleanup(func() {
		cancel()
		<-finished
	})
	completeStartup(t, ctx, engine)
	return ctx
}

// TestBridgedCommandHandlerErrorIsMarked runs, in process, a command whose
// handler refuses and one whose handler answers a value no JSON holds.
//
// VALIDATES: each failure is marked as the handler's, with its text and its
// causes unchanged, also when the handler's own call met a closed bridge.
// PREVENTS: the engine reading a handler's refusal as a failure of the bridge,
// and telling the operator to restart a plugin that works.
func TestBridgedCommandHandlerErrorIsMarked(t *testing.T) {
	t.Parallel()
	refusal := fmt.Errorf("read the session table: %w", rpc.ErrBridgeClosed)
	p, engine, bridge := newBridgedTestPair(t)
	p.OnExecuteCommand(func(_, command string, _ []string, _ string, _ []PipeOperation) (string, any, error) {
		if command == "show refused" {
			return rpc.StatusError, nil, refusal
		}
		return rpc.StatusDone, make(chan int), nil
	})
	ctx := runTestPlugin(t, p, engine)
	require.Eventually(t, bridge.HasExecuteCommand, 2*time.Second, time.Millisecond)

	_, err := bridge.ExecuteCommand(ctx, "", "show refused", nil, "*", nil)
	handler, marked := errors.AsType[*rpc.CommandHandlerError](err)
	require.True(t, marked, "got %T: %v", err, err)
	assert.Equal(t, refusal.Error(), handler.Error())
	require.ErrorIs(t, err, rpc.ErrBridgeClosed)

	_, err = bridge.ExecuteCommand(ctx, "", "show unwritable", nil, "*", nil)
	_, marked = errors.AsType[*rpc.CommandHandlerError](err)
	require.True(t, marked, "got %T: %v", err, err)
}

// TestCommandWithNoHandlerAnswersItsCode sends a command to a plugin that set
// no command handler, and to one that set a nil handler, on both transports.
//
// VALIDATES: the answer carries rpc.CodeNoHandler in each case.
// PREVENTS: the engine printing the SDK's own text as the plugin's refusal.
func TestCommandWithNoHandlerAnswersItsCode(t *testing.T) {
	t.Parallel()
	for name, setNil := range map[string]bool{"none set": false, "nil set": true} {
		t.Run(name+"/forked", func(t *testing.T) {
			t.Parallel()
			p, engine := newTestPair(t)
			if setNil {
				p.OnExecuteCommand(nil)
			}
			ctx := runTestPlugin(t, p, engine)
			_, err := engine.mux.CallRPC(ctx, callbackExecuteCommand, rpc.ExecuteCommandInput{Command: "show state"})
			line, refused := errors.AsType[*rpc.RPCCallError](err)
			require.True(t, refused, "got %T: %v", err, err)
			assert.Equal(t, rpc.CodeNoHandler, line.Code)
			assert.NotEmpty(t, line.Message)
		})
		t.Run(name+"/in process", func(t *testing.T) {
			t.Parallel()
			p, engine, bridge := newBridgedTestPair(t)
			if setNil {
				p.OnExecuteCommand(nil)
			}
			ctx := runTestPlugin(t, p, engine)
			require.Eventually(t, bridge.Ready, 2*time.Second, time.Millisecond)
			params, err := json.Marshal(rpc.ExecuteCommandInput{Command: "show state"})
			require.NoError(t, err)
			_, err = bridge.SendCallback(ctx, callbackExecuteCommand, params)
			coded, isCoded := errors.AsType[*rpc.CodedError](err)
			require.True(t, isCoded, "got %T: %v", err, err)
			assert.Equal(t, rpc.CodeNoHandler, coded.Code)
		})
	}
}
