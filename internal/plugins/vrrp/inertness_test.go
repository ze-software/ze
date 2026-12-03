// Design: docs/architecture/api/process-protocol.md -- Stage 1 abort inertness for vrrp.
// Related: register.go -- runVRRPEngine lifecycle and guarded teardown.

package vrrp

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	inertTestDeadline     = 5 * time.Second
	inertGoroutineWait    = 500 * time.Millisecond
	inertGoroutinePoll    = 5 * time.Millisecond
	cbConfigureMethod     = "ze-plugin-callback:configure"
	cbShareRegistryMethod = "ze-plugin-callback:share-registry"
	engDeclareCapsMethod  = "ze-plugin-engine:declare-capabilities"
	engReadyMethod        = "ze-plugin-engine:ready"
)

func waitVRRPGoroutineBaseline(baseline int) int {
	if runtime.NumGoroutine() <= baseline {
		return 0
	}
	deadline := time.NewTimer(inertGoroutineWait)
	defer deadline.Stop()
	ticker := time.NewTicker(inertGoroutinePoll)
	defer ticker.Stop()
	for {
		runtime.Gosched()
		if cur := runtime.NumGoroutine(); cur <= baseline {
			return 0
		}
		select {
		case <-deadline.C:
			cur := runtime.NumGoroutine()
			if cur <= baseline {
				return 0
			}
			return cur - baseline
		case <-ticker.C:
		}
	}
}

// TestRunVRRPInertOnStage1Abort verifies that runVRRPEngine starts no
// issuequeue worker, preserves sentinel liveEngine and issueQueuePtr globals
// on Stage 1 abort, preserves its external-mode refusal, and initializes
// globals once across normal startup and Stage 2 configure redelivery.
//
// VALIDATES: AC-1, AC-2 -- Stage 1 abort and external refusal leave liveEngine,
// issueQueuePtr, and goroutines untouched; normal 5-stage startup with
// configure redelivery publishes liveEngine and issueQueuePtr once, serves
// show vrrp, and CAS-clears both on clean shutdown.
// PREVENTS: Pre-Stage-1 issuequeue launches, liveEngine publication, and
// unconditional setIssueQueue(nil) clobbers on Stage 1 abort in vrrp.
func TestRunVRRPInertOnStage1Abort(t *testing.T) {
	// Warm up Go's lazy process-wide os/signal.loop goroutine before measuring
	// goroutine baselines in subtests.
	_, cancelWarmup := sdk.SignalContext()
	cancelWarmup()

	t.Run("stage1 abort internal", func(t *testing.T) {
		sentinelEng := newEngine(clock.RealClock{}, enginePlatform{}, engineDeps{})
		prevEng := liveEngine.Swap(sentinelEng)
		t.Cleanup(func() { liveEngine.Store(prevEng) })

		sentinelQueue := new(issuequeue.Queue)
		prevQueue := issueQueuePtr.Swap(sentinelQueue)
		t.Cleanup(func() { issueQueuePtr.Store(prevQueue) })

		baseline := runtime.NumGoroutine()
		serverConn, clientConn := net.Pipe()
		bridge := rpc.NewDirectBridge()
		bridged := rpc.NewBridgedConn(clientConn, bridge)
		defer func() {
			bridge.CloseCallbacks()
			_ = serverConn.Close() //nolint:errcheck // best-effort test cleanup
			_ = clientConn.Close() //nolint:errcheck // best-effort test cleanup
		}()

		errCh := make(chan error, 1)
		var serverWG sync.WaitGroup
		serverWG.Go(func() {
			_ = serverConn.SetDeadline(time.Now().Add(inertTestDeadline)) //nolint:errcheck // test deadline
			line, err := rpc.NewFrameReader(serverConn).Read()
			if err != nil {
				errCh <- err
				return
			}
			id, method, _, err := rpc.ParseLine(line)
			if err != nil {
				errCh <- err
				return
			}
			if method != rpc.MethodDeclareRegistration {
				errCh <- fmt.Errorf("first RPC method = %q, want %q", method, rpc.MethodDeclareRegistration)
				return
			}
			frame := rpc.FormatError(id, json.RawMessage(`{"code":"stage1-aborted","message":"rejected"}`))
			_ = rpc.NewFrameWriter(serverConn).Write(frame) //nolint:errcheck // best-effort test reply
			_ = serverConn.Close()                          //nolint:errcheck // close after Stage 1 rejection
			errCh <- nil
		})

		exitCh := make(chan int, 1)
		var runnerWG sync.WaitGroup
		runnerWG.Go(func() {
			exitCh <- runVRRPEngine(bridged)
		})

		var code int
		select {
		case code = <-exitCh:
		case <-time.After(inertTestDeadline):
			t.Fatal("runVRRPEngine did not exit after Stage 1 rejection")
		}

		bridge.CloseCallbacks()
		_ = serverConn.Close() //nolint:errcheck // unblock cleanup
		_ = clientConn.Close() //nolint:errcheck // unblock cleanup
		serverWG.Wait()
		runnerWG.Wait()

		if err := <-errCh; err != nil {
			t.Fatalf("Stage 1 wire exchange failed: %v", err)
		}
		if code != 1 {
			t.Fatalf("runVRRPEngine exit code = %d, want 1", code)
		}
		if got := liveEngine.Load(); got != sentinelEng {
			t.Fatalf("Stage 1 abort clobbered liveEngine: got %p, want sentinel %p", got, sentinelEng)
		}
		if got := issueQueuePtr.Load(); got != sentinelQueue {
			t.Fatalf("Stage 1 abort clobbered issueQueuePtr: got %p, want sentinel %p", got, sentinelQueue)
		}
		if leaked := waitVRRPGoroutineBaseline(baseline); leaked > 0 {
			t.Fatalf("Stage 1 abort leaked %d goroutine(s)", leaked)
		}
	})

	t.Run("external refusal", func(t *testing.T) {
		sentinelEng := newEngine(clock.RealClock{}, enginePlatform{}, engineDeps{})
		prevEng := liveEngine.Swap(sentinelEng)
		t.Cleanup(func() { liveEngine.Store(prevEng) })

		sentinelQueue := new(issuequeue.Queue)
		prevQueue := issueQueuePtr.Swap(sentinelQueue)
		t.Cleanup(func() { issueQueuePtr.Store(prevQueue) })

		baseline := runtime.NumGoroutine()
		serverConn, clientConn := net.Pipe()
		defer func() {
			_ = serverConn.Close() //nolint:errcheck // best-effort test cleanup
			_ = clientConn.Close() //nolint:errcheck // best-effort test cleanup
		}()

		if code := runVRRPEngine(clientConn); code != 1 {
			t.Fatalf("runVRRPEngine(external) exit code = %d, want 1", code)
		}
		if got := liveEngine.Load(); got != sentinelEng {
			t.Fatalf("external refusal clobbered liveEngine: got %p, want sentinel %p", got, sentinelEng)
		}
		if got := issueQueuePtr.Load(); got != sentinelQueue {
			t.Fatalf("external refusal clobbered issueQueuePtr: got %p, want sentinel %p", got, sentinelQueue)
		}
		if leaked := waitVRRPGoroutineBaseline(baseline); leaked > 0 {
			t.Fatalf("external refusal leaked %d goroutine(s)", leaked)
		}
	})

	t.Run("normal startup and configure redelivery", func(t *testing.T) {
		prevEng := liveEngine.Swap(nil)
		t.Cleanup(func() { liveEngine.Store(prevEng) })
		prevQueue := issueQueuePtr.Swap(nil)
		t.Cleanup(func() { issueQueuePtr.Store(prevQueue) })

		ctx, cancel := context.WithTimeout(context.Background(), inertTestDeadline)
		defer cancel()

		serverConn, clientConn := net.Pipe()
		bridge := rpc.NewDirectBridge()
		bridge.SetDispatchRPC(func(_ context.Context, _ string, _ json.RawMessage) (json.RawMessage, error) {
			return json.RawMessage(`{"status":"ok"}`), nil
		})
		bridged := rpc.NewBridgedConn(clientConn, bridge)
		mux := rpc.NewMuxConn(rpc.NewConn(serverConn, serverConn))

		declared := make(chan struct{})
		caps := make(chan struct{})
		ready := make(chan struct{})
		var serverWG sync.WaitGroup
		serverWG.Go(func() {
			for {
				select {
				case <-ctx.Done():
					return
				case req, ok := <-mux.Requests():
					if !ok {
						return
					}
					switch req.Method {
					case rpc.MethodDeclareRegistration:
						if mux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}) != nil {
							return
						}
						close(declared)
					case engDeclareCapsMethod:
						if mux.SendOK(ctx, req.ID) != nil {
							return
						}
						close(caps)
					case engReadyMethod:
						if mux.SendOK(ctx, req.ID) != nil {
							return
						}
						close(ready)
					default:
						if mux.SendOK(ctx, req.ID) != nil {
							return
						}
					}
				}
			}
		})

		exitCh := make(chan int, 1)
		var runnerWG sync.WaitGroup
		runnerWG.Go(func() {
			exitCh <- runVRRPEngine(bridged)
		})

		defer func() {
			bridge.CloseCallbacks()
			_ = mux.Close()        //nolint:errcheck // best-effort test cleanup
			_ = serverConn.Close() //nolint:errcheck // best-effort test cleanup
			_ = clientConn.Close() //nolint:errcheck // best-effort test cleanup
			serverWG.Wait()
			runnerWG.Wait()
		}()

		waitStage := func(ch <-chan struct{}, name string) {
			t.Helper()
			select {
			case <-ch:
			case <-ctx.Done():
				t.Fatalf("vrrp did not reach %s: %v", name, ctx.Err())
			}
		}

		waitStage(declared, "declare-registration")
		if _, err := mux.CallRPC(ctx, cbConfigureMethod, rpc.ConfigureInput{}); err != nil {
			t.Fatalf("Stage 2 configure failed: %v", err)
		}
		firstEng := liveEngine.Load()
		if firstEng == nil {
			t.Fatal("after Stage 2 configure, liveEngine is nil")
		}
		firstQueue := issueQueuePtr.Load()
		if firstQueue == nil {
			t.Fatal("after Stage 2 configure, issueQueuePtr is nil")
		}

		waitStage(caps, "declare-capabilities")
		if _, err := mux.CallRPC(ctx, cbShareRegistryMethod, rpc.ShareRegistryInput{}); err != nil {
			t.Fatalf("Stage 4 share-registry failed: %v", err)
		}
		waitStage(ready, "ready")

		rawCfg, err := json.Marshal(rpc.ConfigureInput{})
		if err != nil {
			t.Fatalf("marshal configure input: %v", err)
		}
		if _, err := bridge.SendCallback(ctx, cbConfigureMethod, rawCfg); err != nil {
			t.Fatalf("redelivered configure failed: %v", err)
		}
		if got := liveEngine.Load(); got != firstEng {
			t.Fatalf("after configure redelivery, liveEngine changed: got %p, want %p", got, firstEng)
		}
		if got := issueQueuePtr.Load(); got != firstQueue {
			t.Fatalf("after configure redelivery, issueQueuePtr changed: got %p, want %p", got, firstQueue)
		}

		out, err := bridge.ExecuteCommand(ctx, "1", cmdShowVRRP, nil, "", nil)
		if err != nil {
			t.Fatalf("show vrrp command failed: %v", err)
		}
		if out == nil {
			t.Fatal("show vrrp output is nil")
		}
		if out.Status != rpc.StatusDone {
			t.Fatalf("show vrrp status = %q, want %q", out.Status, rpc.StatusDone)
		}

		bridge.CloseCallbacks()
		_ = mux.Close() //nolint:errcheck // shut down server mux

		var code int
		select {
		case code = <-exitCh:
		case <-ctx.Done():
			t.Fatalf("vrrp did not exit cleanly: %v", ctx.Err())
		}
		serverWG.Wait()
		runnerWG.Wait()

		if code != 0 {
			t.Fatalf("vrrp clean shutdown exit code = %d, want 0", code)
		}
		if got := liveEngine.Load(); got != nil {
			t.Fatalf("after shutdown, liveEngine = %p, want nil", got)
		}
		if got := issueQueuePtr.Load(); got != nil {
			t.Fatalf("after shutdown, issueQueuePtr = %p, want nil", got)
		}
	})
}
