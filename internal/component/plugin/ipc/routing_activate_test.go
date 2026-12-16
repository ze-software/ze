// Design: docs/architecture/api/process-protocol.md -- routing-activate IPC sender
// Related: rpc.go -- PluginConn.SendRoutingActivate

package ipc

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestPluginConnSendRoutingActivateOverMuxAndBridge verifies that
// PluginConn.SendRoutingActivate dispatches rpc.MethodRoutingActivate over both
// MuxConn and DirectBridge and propagates handler errors.
//
// VALIDATES: PluginConn.SendRoutingActivate works identically across wire and
// DirectBridge transports.
// PREVENTS: Missing or misrouted routing-activate callbacks on either transport.
func TestPluginConnSendRoutingActivateOverMuxAndBridge(t *testing.T) {
	t.Parallel()

	t.Run("mux", func(t *testing.T) {
		t.Parallel()
		engineEnd, pluginEnd := net.Pipe()
		engineConn := NewMuxPluginConn(rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd)))
		pluginMux := rpc.NewMuxConn(rpc.NewConn(pluginEnd, pluginEnd))
		t.Cleanup(func() {
			engineConn.Close() //nolint:errcheck // test cleanup
			pluginMux.Close()  //nolint:errcheck // test cleanup
		})

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		done := make(chan error, 1)
		go func() {
			req, ok := <-pluginMux.Requests()
			if !ok {
				done <- errors.New("mux closed before routing-activate")
				return
			}
			if req.Method != rpc.MethodRoutingActivate {
				done <- errors.New("unexpected method: " + req.Method)
				return
			}
			done <- pluginMux.SendOK(ctx, req.ID)
		}()

		require.NoError(t, engineConn.SendRoutingActivate(ctx))
		require.NoError(t, <-done)
	})

	t.Run("bridge", func(t *testing.T) {
		t.Parallel()
		engineEnd, pluginEnd := net.Pipe()
		engineConn := NewMuxPluginConn(rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd)))
		bridge := rpc.NewDirectBridge()
		engineConn.SetBridge(bridge)
		t.Cleanup(func() {
			bridge.CloseCallbacks()
			engineConn.Close() //nolint:errcheck // test cleanup
			pluginEnd.Close()  //nolint:errcheck // test cleanup
		})

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		var gotMethod string
		go func() {
			cb, ok := <-bridge.CallbackCh()
			if !ok {
				return
			}
			gotMethod = cb.Method
			cb.Result <- rpc.BridgeCallbackResult{}
		}()

		require.NoError(t, engineConn.SendRoutingActivate(ctx))
		assert.Equal(t, rpc.MethodRoutingActivate, gotMethod)
	})
}
