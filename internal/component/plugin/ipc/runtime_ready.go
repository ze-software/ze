// Design: docs/architecture/api/process-protocol.md -- initialization receipt
// Related: configure_serving.go -- exclusive startup request ownership

package ipc

import (
	"context"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// SendRuntimeReadyServing MUST run before the runtime request reader starts.
// It joins the plugin's declared initializer while its sole startup reader
// serves nested engine calls. The caller MUST pass a bounded startup context.
// The single callback worker is canceled and joined on every return path.
// A nested call may return a pending reply. Its server MUST send one result
// on a buffered channel even when the connection has since closed.
func (pc *PluginConn) SendRuntimeReadyServing(ctx context.Context, serve func(*rpc.Request) (<-chan error, error)) error {
	if pc.bridge.Load() != nil {
		// Generic bridge callbacks queue for the SDK event loop. Nested engine
		// calls already use its separately installed direct dispatch handler.
		_, err := pc.CallRPC(ctx, rpc.MethodRuntimeReady, nil)
		return err
	}
	if pc.mux == nil {
		_, err := pc.CallRPC(ctx, rpc.MethodRuntimeReady, nil)
		return err
	}
	requestCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	// One worker owns the complete initialization callback, never one worker
	// per nested request. The mux remains the only underlying wire reader.
	go func() {
		_, err := pc.CallRPC(requestCtx, rpc.MethodRuntimeReady, nil)
		done <- err
	}()
	for {
		requests := pc.mux.Requests()
		if pc.pendingReply != nil {
			requests = nil
		}
		select {
		case err := <-done:
			return err
		case err := <-pc.pendingReply:
			pc.pendingReply = nil
			if err != nil {
				cancel()
				<-done //nolint:errcheck // joins the callback after a failed reply
				return err
			}
		case request, ok := <-requests:
			if !ok {
				cancel()
				<-done //nolint:errcheck // joins the canceled worker; this path answers its own error
				return rpc.ErrMuxConnClosed
			}
			reply, err := serve(request)
			if err != nil {
				cancel()
				<-done //nolint:errcheck // joins the canceled worker; this path answers its own error
				return err
			}
			pc.pendingReply = reply
		case <-ctx.Done():
			cancel()
			<-done //nolint:errcheck // joins the canceled worker; this path answers its own error
			return ctx.Err()
		}
	}
}
