// Design: docs/architecture/api/process-protocol.md -- Stage 1 abort inertness for dnsresolver.
// Related: register.go -- runResolverPlugin lifecycle and guarded teardown.

package dnsresolver

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"runtime"
	"sync"
	"testing"
	"time"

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

func waitDNSResolverGoroutineBaseline(baseline int) int {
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

func runDNSResolverStage1AbortCase(t *testing.T, internal bool) {
	t.Helper()

	sentinel := newResolver(time.Now)
	prev := activeResolver.Swap(sentinel)
	t.Cleanup(func() { activeResolver.Store(prev) })

	baseline := runtime.NumGoroutine()
	serverConn, clientConn := net.Pipe()
	conn := clientConn
	var bridge *rpc.DirectBridge
	if internal {
		bridge = rpc.NewDirectBridge()
		conn = rpc.NewBridgedConn(clientConn, bridge)
	}
	defer func() {
		if bridge != nil {
			bridge.CloseCallbacks()
		}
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
		exitCh <- runResolverPlugin(conn)
	})

	var code int
	select {
	case code = <-exitCh:
	case <-time.After(inertTestDeadline):
		t.Fatal("runResolverPlugin did not exit after Stage 1 rejection")
	}

	if bridge != nil {
		bridge.CloseCallbacks()
	}
	_ = serverConn.Close() //nolint:errcheck // unblock cleanup
	_ = clientConn.Close() //nolint:errcheck // unblock cleanup
	serverWG.Wait()
	runnerWG.Wait()

	if err := <-errCh; err != nil {
		t.Fatalf("Stage 1 wire exchange failed: %v", err)
	}
	if code != 1 {
		t.Fatalf("dnsresolver exit code = %d, want 1", code)
	}
	if got := activeResolver.Load(); got != sentinel {
		t.Fatalf("Stage 1 abort clobbered activeResolver: got %p, want sentinel %p", got, sentinel)
	}
	if leaked := waitDNSResolverGoroutineBaseline(baseline); leaked > 0 {
		t.Fatalf("Stage 1 abort leaked %d goroutine(s)", leaked)
	}
}

// TestRunDNSResolverInertOnStage1Abort verifies that runResolverPlugin launches
// no sweeper goroutine and preserves a pre-populated activeResolver sentinel on
// Stage 1 abort, and starts the sweeper once across normal startup and Stage 2
// configure redelivery.
//
// VALIDATES: AC-1, AC-2 -- Stage 1 abort leaves activeResolver and goroutines
// untouched; normal 5-stage startup with configure redelivery starts one
// sweeper, publishes activeResolver once, and stops/clears both on clean
// shutdown.
// PREVENTS: Pre-Stage-1 res.start() goroutine launches and unconditional
// activeResolver.Store(nil) clobbers in dnsresolver.
func TestRunDNSResolverInertOnStage1Abort(t *testing.T) {
	// Warm up Go's lazy process-wide os/signal.loop goroutine before measuring
	// goroutine baselines in subtests.
	_, cancelWarmup := sdk.SignalContext()
	cancelWarmup()

	t.Run("stage1 abort internal", func(t *testing.T) {
		runDNSResolverStage1AbortCase(t, true)
	})

	t.Run("stage1 abort external", func(t *testing.T) {
		runDNSResolverStage1AbortCase(t, false)
	})

	t.Run("normal startup and configure redelivery", func(t *testing.T) {
		prev := activeResolver.Swap(nil)
		t.Cleanup(func() { activeResolver.Store(prev) })

		baseline := runtime.NumGoroutine()
		ctx, cancel := context.WithTimeout(context.Background(), inertTestDeadline)
		defer cancel()

		serverConn, clientConn := net.Pipe()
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
					case rpc.MethodEmitEvent:
						if mux.SendResult(ctx, req.ID, rpc.EmitEventOutput{}) != nil {
							return
						}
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
			exitCh <- runResolverPlugin(clientConn)
		})

		defer func() {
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
				t.Fatalf("dnsresolver did not reach %s: %v", name, ctx.Err())
			}
		}

		waitStage(declared, "declare-registration")
		if _, err := mux.CallRPC(ctx, cbConfigureMethod, rpc.ConfigureInput{}); err != nil {
			t.Fatalf("Stage 2 configure failed: %v", err)
		}
		firstRes := activeResolver.Load()
		if firstRes == nil {
			t.Fatal("after Stage 2 configure, activeResolver is nil")
		}

		waitStage(caps, "declare-capabilities")
		if _, err := mux.CallRPC(ctx, cbShareRegistryMethod, rpc.ShareRegistryInput{}); err != nil {
			t.Fatalf("Stage 4 share-registry failed: %v", err)
		}
		waitStage(ready, "ready")

		// Redeliver configure and verify sweeper and activeResolver initialize once.
		if _, err := mux.CallRPC(ctx, cbConfigureMethod, rpc.ConfigureInput{}); err != nil {
			t.Fatalf("redelivered configure failed: %v", err)
		}
		if got := activeResolver.Load(); got != firstRes {
			t.Fatalf("after configure redelivery, activeResolver changed: got %p, want %p", got, firstRes)
		}

		_ = mux.Close() //nolint:errcheck // trigger clean shutdown

		var code int
		select {
		case code = <-exitCh:
		case <-ctx.Done():
			t.Fatalf("dnsresolver did not exit cleanly: %v", ctx.Err())
		}
		serverWG.Wait()
		runnerWG.Wait()

		if code != 0 {
			t.Fatalf("dnsresolver clean shutdown exit code = %d, want 0", code)
		}
		if got := activeResolver.Load(); got != nil {
			t.Fatalf("after shutdown, activeResolver = %p, want nil", got)
		}
		if leaked := waitDNSResolverGoroutineBaseline(baseline); leaked > 0 {
			t.Fatalf("after clean shutdown, leaked %d goroutine(s)", leaked)
		}
	})
}
