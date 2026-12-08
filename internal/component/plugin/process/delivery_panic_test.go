// Design: docs/architecture/diagnostics/crash-capture.md -- recovered-panic crash capture for delivery recover sites
// Related: delivery.go -- safeBridgeCall, safeDeliverBatch

package process

import (
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const testDeliveryStackHeader = "=== Stack Trace ==="

// TestDeliveryRecoverWritesCrashRecord verifies that panics recovered by
// safeBridgeCall and safeDeliverBatch write recovered-panic crash records
// carrying the panic value and stack trace while preserving error returns,
// projection-error recording, and batch waiter signaling.
//
// VALIDATES: AC-17 -- safeBridgeCall and safeDeliverBatch record recovered panics in ze.crash.dir.
// PREVENTS: recovered delivery panics leaving no crash artifact for post-mortem or smoke verdicts.
func TestDeliveryRecoverWritesCrashRecord(t *testing.T) {
	t.Run("safeBridgeCall", func(t *testing.T) {
		const panicValue = "safe-bridge-call-sentinel"

		crashDir := t.TempDir()
		t.Cleanup(crashlog.SetCrashDirForTest(crashDir))

		err := safeBridgeCall(func() error {
			panic(panicValue)
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "plugin panic")
		assert.Contains(t, err.Error(), panicValue)

		crashes := crashlog.ListCrashes()
		require.Len(t, crashes, 1)
		assert.Equal(t, crashlog.KindRecovered, crashes[0].Kind)

		body := crashlog.ReadCrash(crashes[0].Name)
		assert.Contains(t, body, panicValue)
		assert.Contains(t, body, testDeliveryStackHeader)
		assert.Contains(t, body, "plugin process direct-bridge")
	})

	t.Run("safeDeliverBatch", func(t *testing.T) {
		const pluginName = "delivery-panic-crash-test"

		crashDir := t.TempDir()
		t.Cleanup(crashlog.SetCrashDirForTest(crashDir))

		engineEnd, pluginEnd := net.Pipe()
		engineMux := rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd))
		t.Cleanup(func() {
			engineMux.Close() //nolint:errcheck // test cleanup
			engineEnd.Close() //nolint:errcheck // test cleanup
			pluginEnd.Close() //nolint:errcheck // test cleanup
		})

		// A process given a connection without starting has a nil lifecycle
		// context, so deliverViaConn's context.WithTimeout panics inside
		// safeDeliverBatch rather than safeBridgeCall.
		p := NewProcess(plugin.PluginConfig{Name: pluginName, Encoder: "json"})
		p.SetConn(ipc.NewMuxPluginConn(engineMux))

		waiting := make(chan EventResult, 1)
		p.safeDeliverBatch([]EventDelivery{{Output: "event one", Result: waiting}}, nil, time.Second)

		select {
		case res := <-waiting:
			require.ErrorContains(t, res.Err, "delivery panic")
		default:
			t.Fatal("safeDeliverBatch did not signal waiting caller on panic")
		}
		require.Contains(t, p.DoctorRecord(time.Now()).ProjectionError, "delivery panic")

		crashes := crashlog.ListCrashes()
		require.Len(t, crashes, 1)
		assert.Equal(t, crashlog.KindRecovered, crashes[0].Kind)

		body := crashlog.ReadCrash(crashes[0].Name)
		assert.Contains(t, body, "cannot create context from nil parent")
		assert.Contains(t, body, testDeliveryStackHeader)
		assert.Contains(t, body, "safeDeliverBatch")
		assert.Contains(t, body, pluginName)
	})
}
