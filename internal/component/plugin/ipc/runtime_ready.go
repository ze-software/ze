// Design: docs/architecture/api/process-protocol.md -- initialization receipt
// Related: configure_serving.go -- exclusive startup request ownership

package ipc

import (
	"context"
	"sync"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// startupRequestTracker owns in-flight request IDs and the connection-scoped
// worker group for state RPCs offloaded during Stage 5 initialization.
// Safe for concurrent use.
type startupRequestTracker struct {
	mu     sync.Mutex
	active map[uint64]struct{}
	wg     sync.WaitGroup
	done   chan struct{}
}

// TrackStartupRequest reserves id while a Stage 5 offloaded state request runs.
// It returns admitted=false when id is already live on this connection so the
// caller can treat it as a request-ID collision. Safe for concurrent use.
func (pc *PluginConn) TrackStartupRequest(id uint64) (release func(), admitted bool) {
	pc.startupState.mu.Lock()
	if _, exists := pc.startupState.active[id]; exists {
		pc.startupState.mu.Unlock()
		return nil, false
	}
	if pc.startupState.active == nil {
		pc.startupState.active = make(map[uint64]struct{})
	}
	pc.startupState.active[id] = struct{}{}
	pc.startupState.mu.Unlock()
	return sync.OnceFunc(func() {
		pc.startupState.mu.Lock()
		delete(pc.startupState.active, id)
		pc.startupState.mu.Unlock()
	}), true
}

// HasStartupRequest reports whether id is currently owned by an in-flight
// Stage 5 offloaded state request. Safe for concurrent use.
func (pc *PluginConn) HasStartupRequest(id uint64) bool {
	pc.startupState.mu.Lock()
	_, exists := pc.startupState.active[id]
	pc.startupState.mu.Unlock()
	return exists
}

// StartStartupWorker launches the connection's Stage 5 startup state worker.
// The caller MUST invoke this at most once per connection, before
// SendRuntimeReadyServing returns, and MUST join it via WaitStartupWorkers or
// WaitStartupWorkersContext on connection teardown or handshake failure.
func (pc *PluginConn) StartStartupWorker(run func()) {
	done := make(chan struct{})
	pc.startupState.mu.Lock()
	pc.startupState.done = done
	pc.startupState.mu.Unlock()
	pc.startupState.wg.Go(func() {
		defer close(done)
		run()
	})
}

// WaitStartupWorkers waits for the connection's Stage 5 startup state worker
// to exit. MUST be called after SendRuntimeReadyServing has returned.
func (pc *PluginConn) WaitStartupWorkers() {
	pc.startupState.wg.Wait()
}

// WaitStartupWorkersContext waits for the connection's Stage 5 startup state
// worker to exit or for ctx to be canceled. MUST be called after
// SendRuntimeReadyServing has returned.
func (pc *PluginConn) WaitStartupWorkersContext(ctx context.Context) error {
	pc.startupState.mu.Lock()
	done := pc.startupState.done
	pc.startupState.mu.Unlock()
	if done != nil {
		select {
		case <-done:
			pc.startupState.wg.Wait()
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

// SendRuntimeReadyServing MUST run before the runtime request reader starts.
// It joins the plugin's declared initializer while its sole startup reader
// serves nested engine calls without head-of-line blocking subsequent requests.
// The caller MUST pass a bounded startup context. The single callback worker is
// canceled and joined on every return path.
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
		select {
		case err := <-done:
			return err
		case request, ok := <-pc.mux.Requests():
			if !ok {
				cancel()
				<-done //nolint:errcheck // joins the canceled worker; this path answers its own error
				return rpc.ErrMuxConnClosed
			}
			if _, err := serve(request); err != nil {
				cancel()
				<-done //nolint:errcheck // joins the canceled worker; this path answers its own error
				return err
			}
		case <-ctx.Done():
			cancel()
			<-done //nolint:errcheck // joins the canceled worker; this path answers its own error
			return ctx.Err()
		}
	}
}
