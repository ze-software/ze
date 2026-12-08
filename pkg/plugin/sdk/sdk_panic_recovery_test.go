// Design: docs/architecture/api/process-protocol.md -- SDK callback panic recovery and crash capture
// Related: sdk_dispatch.go -- bridgeCallbackPanicError, handleBridgeCallback, handleBridgeExecuteCommand
// Related: sdk_source_policy.go -- sourcePolicyWorker.call

package sdk

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const testStackTraceHeader = "=== Stack Trace ==="

// TestBridgeCallbackPanicKeepsValueAndStack verifies that panics recovered by
// handleBridgeCallback and handleBridgeExecuteCommand keep the panic value in
// the returned error, preserve rpc.ErrBridgeFailed wrapping, and write a
// recovered-panic crash record carrying the panic value and stack trace.
//
// VALIDATES: AC-16 -- SDK bridge callback and execute-command panic recovery preserves value and stack.
// PREVENTS: bridgeCallbackPanicError dropping the panic value, stack trace, or crash record.
func TestBridgeCallbackPanicKeepsValueAndStack(t *testing.T) {
	t.Run("callback", func(t *testing.T) {
		const panicValue = "bridge-callback-sentinel-value"

		crashDir := t.TempDir()
		t.Cleanup(crashlog.SetCrashDirForTest(crashDir))

		p, _, bridge := newBridgedTestPair(t)
		p.OnEvent(func(string) error {
			panic(panicValue)
		})

		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		t.Cleanup(cancel)

		loopDone := make(chan error, 1)
		go func() {
			loopDone <- p.bridgeEventLoop(ctx)
		}()

		_, err := bridge.SendCallback(ctx, callbackDeliverEvent, json.RawMessage(`{"event":"x"}`))
		require.Error(t, err)
		require.ErrorIs(t, err, rpc.ErrBridgeFailed)
		assert.Contains(t, err.Error(), panicValue)

		select {
		case loopErr := <-loopDone:
			require.Error(t, loopErr)
			require.ErrorIs(t, loopErr, rpc.ErrBridgeFailed)
			assert.Contains(t, loopErr.Error(), panicValue)
		case <-time.After(2 * time.Second):
			t.Fatal("bridge event loop did not exit after callback panic")
		}

		crashes := crashlog.ListCrashes()
		require.Len(t, crashes, 1)
		assert.Equal(t, crashlog.KindRecovered, crashes[0].Kind)

		body := crashlog.ReadCrash(crashes[0].Name)
		assert.Contains(t, body, panicValue)
		assert.Contains(t, body, testStackTraceHeader)
		assert.Contains(t, body, "handleBridgeCallback")
		assert.Contains(t, body, "plugin-sdk bridge-callback")
	})

	t.Run("execute-command", func(t *testing.T) {
		const panicValue = "execute-command-sentinel-value"

		crashDir := t.TempDir()
		t.Cleanup(crashlog.SetCrashDirForTest(crashDir))

		p, _, bridge := newBridgedTestPair(t)
		p.OnExecuteCommand(func(_, _ string, _ []string, _ string, _ []PipeOperation) (string, any, error) {
			panic(panicValue)
		})
		p.activateBridge()

		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		t.Cleanup(cancel)

		loopDone := make(chan error, 1)
		go func() {
			loopDone <- p.bridgeEventLoop(ctx)
		}()

		_, err := bridge.ExecuteCommand(ctx, "serial-1", "show panic", nil, "", nil)
		require.Error(t, err)
		require.ErrorIs(t, err, rpc.ErrBridgeFailed)
		assert.Contains(t, err.Error(), panicValue)

		select {
		case loopErr := <-loopDone:
			require.Error(t, loopErr)
			require.ErrorIs(t, loopErr, rpc.ErrBridgeFailed)
			assert.Contains(t, loopErr.Error(), panicValue)
		case <-time.After(2 * time.Second):
			t.Fatal("bridge event loop did not exit after execute-command panic")
		}

		crashes := crashlog.ListCrashes()
		require.Len(t, crashes, 1)
		assert.Equal(t, crashlog.KindRecovered, crashes[0].Kind)

		body := crashlog.ReadCrash(crashes[0].Name)
		assert.Contains(t, body, panicValue)
		assert.Contains(t, body, testStackTraceHeader)
		assert.Contains(t, body, "handleBridgeExecuteCommand")
		assert.Contains(t, body, callbackExecuteCommand)
	})
}

// TestSourcePolicyPanicWritesCrashRecord verifies that a panic recovered by
// sourcePolicyWorker.call preserves the panic value in the returned error and
// writes a recovered-panic crash record carrying the panic value and stack.
//
// VALIDATES: AC-17 -- sourcePolicyWorker.call writes a crash record with value and stack on panic.
// PREVENTS: source-policy handler panics disappearing without a crash file or stack trace.
func TestSourcePolicyPanicWritesCrashRecord(t *testing.T) {
	const (
		pluginName = "source-policy-test-owner"
		panicValue = "source-policy-sentinel-value"
	)

	crashDir := t.TempDir()
	t.Cleanup(crashlog.SetCrashDirForTest(crashDir))

	w := newSourcePolicyWorker(pluginName, func(context.Context, rpc.SourcePolicyInput) error {
		panic(panicValue)
	}, func(error) {})

	handlerErr, panicked := w.call(context.Background(), rpc.SourcePolicyInput{
		TransactionID: "tx-1",
		Operation:     rpc.SourcePolicyPrepare,
		Source: rpc.SourcePolicyIdentity{
			Peer:              "192.0.2.1",
			PeerOwner:         1,
			SessionGeneration: 1,
			PolicyEpoch:       1,
		},
		DeadlineMS: time.Now().Add(time.Second).UnixMilli(),
	})
	require.NoError(t, handlerErr)
	require.Error(t, panicked)
	assert.Contains(t, panicked.Error(), pluginName)
	assert.Contains(t, panicked.Error(), panicValue)

	crashes := crashlog.ListCrashes()
	require.Len(t, crashes, 1)
	assert.Equal(t, crashlog.KindRecovered, crashes[0].Kind)

	body := crashlog.ReadCrash(crashes[0].Name)
	assert.Contains(t, body, panicValue)
	assert.Contains(t, body, pluginName)
	assert.Contains(t, body, testStackTraceHeader)
	assert.Contains(t, body, "plugin-sdk source-policy")
}
