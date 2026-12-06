// Design: docs/architecture/api/process-protocol.md -- SDK SetExitDisposition tests over DirectBridge and MuxConn
// Related: sdk_exit_disposition.go -- Plugin.SetExitDisposition

package sdk

import (
	"context"
	"encoding/json"
	"net"
	"testing"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestSetExitDispositionBothTransports verifies that Plugin.SetExitDisposition
// validates locally and sends MethodSetExitDisposition over both DirectBridge
// and framed MuxConn transports.
//
// VALIDATES: SDK SetExitDisposition rejects invalid dispositions before sending
// and transmits the exact method and payload over DirectBridge and MuxConn.
// PREVENTS: Transport divergence between in-process and forked plugins for
// runtime exit disposition.
func TestSetExitDispositionBothTransports(t *testing.T) {
	t.Run("direct-bridge", func(t *testing.T) {
		bridge := rpc.NewDirectBridge()
		var gotMethod string
		var gotInput rpc.SetExitDispositionInput
		bridge.SetDispatchRPC(func(_ context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
			gotMethod = method
			if err := json.Unmarshal(params, &gotInput); err != nil {
				return nil, err
			}
			return nil, nil
		})
		bridge.SetReady()

		client, engine := net.Pipe()
		p := NewWithConn("exit-disp-direct", rpc.NewBridgedConn(client, bridge))
		t.Cleanup(func() {
			if err := p.Close(); err != nil {
				t.Error(err)
			}
			if err := engine.Close(); err != nil {
				t.Error(err)
			}
		})

		if err := p.SetExitDisposition(t.Context(), "invalid"); err == nil {
			t.Fatal("SetExitDisposition accepted invalid disposition")
		}
		if gotMethod != "" {
			t.Fatalf("invalid disposition still sent RPC %q", gotMethod)
		}

		if err := p.SetExitDisposition(t.Context(), rpc.ExitDispositionKeep); err != nil {
			t.Fatalf("SetExitDisposition(keep) = %v", err)
		}
		if gotMethod != rpc.MethodSetExitDisposition || gotInput.Disposition != rpc.ExitDispositionKeep {
			t.Fatalf("direct dispatch got (%q, %+v)", gotMethod, gotInput)
		}
	})

	t.Run("mux-conn", func(t *testing.T) {
		client, server := net.Pipe()
		p := NewWithConn("exit-disp-mux", client)
		srvMux := rpc.NewMuxConn(rpc.NewConn(server, server))
		t.Cleanup(func() {
			if err := p.Close(); err != nil {
				t.Error(err)
			}
			if err := srvMux.Close(); err != nil {
				t.Error(err)
			}
			if err := server.Close(); err != nil {
				t.Error(err)
			}
		})

		ctx := t.Context()
		errCh := make(chan error, 1)
		go func() {
			errCh <- p.SetExitDisposition(ctx, rpc.ExitDispositionWithdraw)
		}()

		req := readEngineRequest(t, ctx, srvMux)
		if req.Method != rpc.MethodSetExitDisposition {
			t.Fatalf("mux method = %q, want %q", req.Method, rpc.MethodSetExitDisposition)
		}
		var got rpc.SetExitDispositionInput
		if err := json.Unmarshal(req.Params, &got); err != nil {
			t.Fatalf("unmarshal params: %v", err)
		}
		if got.Disposition != rpc.ExitDispositionWithdraw {
			t.Fatalf("mux dispatch got %+v, want withdraw", got)
		}
		if err := srvMux.SendOK(ctx, req.ID); err != nil {
			t.Fatalf("SendOK: %v", err)
		}
		if err := <-errCh; err != nil {
			t.Fatalf("SetExitDisposition(withdraw) = %v", err)
		}
	})
}
