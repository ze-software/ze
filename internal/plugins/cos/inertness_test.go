// Design: docs/architecture/api/process-protocol.md -- Stage 1 abort inertness for cos
// Related: register.go -- runPlugin and dynamicHandler teardown ownership

package cos

import (
	"context"
	"encoding/json"
	"net"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

const (
	inertnessStage1Timeout    = 5 * time.Second
	inertnessGoroutineWait    = 500 * time.Millisecond
	inertnessGoroutinePoll    = 5 * time.Millisecond
	inertnessConfigureMethod  = "ze-plugin-callback:configure"
	inertnessShareRegMethod   = "ze-plugin-callback:share-registry"
	inertnessDeclareCapMethod = "ze-plugin-engine:declare-capabilities"
	inertnessReadyMethod      = "ze-plugin-engine:ready"
)

// countingCoSBus records Subscribe and unsubscribe calls so tests can observe
// whether dynamicHandler.stop() ran without inspecting build-tagged internals.
type countingCoSBus struct {
	subCount   atomic.Int32
	unsubCount atomic.Int32
}

var _ ze.EventBus = (*countingCoSBus)(nil)

func (*countingCoSBus) Emit(_, _ string, _ any) (int, error) { return 0, nil }

func (b *countingCoSBus) Subscribe(_, _ string, _ func(any)) func() {
	b.subCount.Add(1)
	var once sync.Once
	return func() {
		once.Do(func() {
			b.unsubCount.Add(1)
		})
	}
}

// TestRunCoSInertOnStage1Abort verifies that cos does not stop an unowned
// package-global dynamicHandler when Stage 1 aborts, and still stops its own
// dynamicHandler on clean shutdown after Stage 2 configure.
//
// VALIDATES: AC-1, AC-2 -- Stage 1 abort (both internal and external pipes)
// returns 1, leaves sentinel dynamicHandler and its subscriptions untouched,
// and leaks zero goroutines; normal startup stops the owned dynamicHandler on
// clean shutdown.
// PREVENTS: Unconditional defer dynamicHandler.stop() clobbering a live
// instance's dynamic CoS subscriptions on Stage 1 abort.
func TestRunCoSInertOnStage1Abort(t *testing.T) {
	// Warm up Go's lazy process-wide os/signal.loop goroutine before measuring
	// goroutine baselines in subtests.
	_, cancelWarmup := sdk.SignalContext()
	cancelWarmup()

	for _, internal := range []bool{true, false} {
		mode := "external"
		if internal {
			mode = "internal"
		}
		t.Run("stage1 abort "+mode, func(t *testing.T) {
			bus := &countingCoSBus{}
			sentinel := newCosHandlerFromStopped(
				bus,
				func(string, map[uint32]uint32, map[uint32]uint32) error { return nil },
				func(rpc.ReportIssueInput) error { return nil },
				nil,
			)
			prev := dynamicHandler
			dynamicHandler = sentinel
			t.Cleanup(func() {
				sentinel.stop()
				dynamicHandler = prev
			})

			baseline := runtime.NumGoroutine()
			exitCode := driveCoSStage1Abort(t, internal)
			if exitCode != 1 {
				t.Fatalf("runPlugin(%s) exit code = %d, want 1", mode, exitCode)
			}
			if dynamicHandler != sentinel {
				t.Errorf("dynamicHandler changed after Stage 1 abort")
			}
			if got := bus.unsubCount.Load(); got != 0 {
				t.Errorf("sentinel dynamicHandler unsubscribed %d time(s) on Stage 1 abort, want 0", got)
			}
			if leaked := waitCoSGoroutines(baseline, inertnessGoroutineWait); leaked > 0 {
				t.Errorf("Stage 1 abort leaked %d goroutine(s) (baseline=%d, after=%d)", leaked, baseline, baseline+leaked)
			}
		})
	}

	t.Run("normal startup stops owned handler on shutdown", func(t *testing.T) {
		bus := &countingCoSBus{}
		owned := newCosHandlerFromStopped(
			bus,
			func(string, map[uint32]uint32, map[uint32]uint32) error { return nil },
			func(rpc.ReportIssueInput) error { return nil },
			nil,
		)
		prev := dynamicHandler
		dynamicHandler = owned
		t.Cleanup(func() {
			owned.stop()
			dynamicHandler = prev
		})

		subsBefore := bus.subCount.Load()
		baseline := runtime.NumGoroutine()
		ctx, cancel := context.WithTimeout(t.Context(), inertnessStage1Timeout)
		defer cancel()

		clientConn, hostConn := net.Pipe()
		mux := rpc.NewMuxConn(rpc.NewConn(hostConn, hostConn))
		bridge := rpc.NewDirectBridge()

		exitCh := make(chan int, 1)
		var wg sync.WaitGroup
		wg.Go(func() {
			exitCh <- runPlugin(rpc.NewBridgedConn(clientConn, bridge))
		})
		t.Cleanup(func() {
			bridge.CloseCallbacks()
			_ = mux.Close()        //nolint:errcheck // test cleanup
			_ = clientConn.Close() //nolint:errcheck // test cleanup
			wg.Wait()
		})

		nextReq := func(want string) *rpc.Request {
			t.Helper()
			select {
			case req := <-mux.Requests():
				if req == nil {
					t.Fatalf("connection closed waiting for %s", want)
				}
				if req.Method != want {
					t.Fatalf("method = %q, want %q", req.Method, want)
				}
				return req
			case <-ctx.Done():
				t.Fatalf("timed out waiting for %s: %v", want, ctx.Err())
				return nil
			}
		}

		regReq := nextReq(rpc.MethodDeclareRegistration)
		if err := mux.SendResult(ctx, regReq.ID, &rpc.DeclareRegistrationOutput{
			ProtocolVersion: rpc.ProtocolVersion,
			PluginName:      Name,
		}); err != nil {
			t.Fatalf("send stage 1 result: %v", err)
		}

		// Complete Stage 2..5 handshake before redelivering configure in the
		// runtime loop to verify redelivery idempotency.
		if _, err := mux.CallRPC(ctx, inertnessConfigureMethod, rpc.ConfigureInput{}); err != nil {
			t.Fatalf("first configure: %v", err)
		}

		capReq := nextReq(inertnessDeclareCapMethod)
		if err := mux.SendOK(ctx, capReq.ID); err != nil {
			t.Fatalf("send capabilities ok: %v", err)
		}
		if _, err := mux.CallRPC(ctx, inertnessShareRegMethod, &rpc.ShareRegistryInput{}); err != nil {
			t.Fatalf("share registry: %v", err)
		}
		readyReq := nextReq(inertnessReadyMethod)
		if err := mux.SendOK(ctx, readyReq.ID); err != nil {
			t.Fatalf("send ready ok: %v", err)
		}
		if _, err := bridge.SendCallback(ctx, rpc.MethodRuntimeReady, nil); err != nil {
			t.Fatalf("runtime-ready: %v", err)
		}

		rawCfg, err := json.Marshal(rpc.ConfigureInput{})
		if err != nil {
			t.Fatalf("marshal configure input: %v", err)
		}
		if _, err := bridge.SendCallback(ctx, inertnessConfigureMethod, rawCfg); err != nil {
			t.Fatalf("redelivered configure: %v", err)
		}

		bridge.CloseCallbacks()
		_ = mux.Close() //nolint:errcheck // trigger clean shutdown
		select {
		case code := <-exitCh:
			if code != 0 {
				t.Errorf("clean shutdown exit code = %d, want 0", code)
			}
		case <-ctx.Done():
			t.Fatalf("cos did not exit on clean shutdown: %v", ctx.Err())
		}
		wg.Wait()

		if got := bus.unsubCount.Load(); got != subsBefore {
			t.Errorf("owned dynamicHandler unsubscribed %d time(s) on shutdown, want %d", got, subsBefore)
		}
		if leaked := waitCoSGoroutines(baseline, inertnessGoroutineWait); leaked > 0 {
			t.Errorf("clean shutdown leaked %d goroutine(s) (baseline=%d, after=%d)", leaked, baseline, baseline+leaked)
		}
	})
}

func driveCoSStage1Abort(t *testing.T, internal bool) int {
	t.Helper()

	serverConn, clientConn := net.Pipe()
	runnerConn := clientConn
	var bridge *rpc.DirectBridge
	if internal {
		bridge = rpc.NewDirectBridge()
		runnerConn = rpc.NewBridgedConn(clientConn, bridge)
	}
	defer func() {
		if bridge != nil {
			bridge.CloseCallbacks()
		}
		_ = serverConn.Close() //nolint:errcheck // test cleanup
		_ = clientConn.Close() //nolint:errcheck // test cleanup
	}()

	var serverWG sync.WaitGroup
	serverWG.Go(func() {
		_ = serverConn.SetDeadline(time.Now().Add(inertnessStage1Timeout)) //nolint:errcheck // net.Pipe deadline
		line, err := rpc.NewFrameReader(serverConn).Read()
		if err != nil {
			return
		}
		id, _, _, parseErr := rpc.ParseLine(line)
		if parseErr != nil {
			_ = serverConn.Close() //nolint:errcheck // test cleanup
			return
		}
		frame := rpc.FormatError(id, json.RawMessage(`{"code":"stage1-aborted","message":"rejected by inertness test"}`))
		_ = rpc.NewFrameWriter(serverConn).Write(frame) //nolint:errcheck // test teardown
		_ = serverConn.Close()                          //nolint:errcheck // test teardown
	})

	exitCh := make(chan int, 1)
	var runnerWG sync.WaitGroup
	runnerWG.Go(func() {
		exitCh <- runPlugin(runnerConn)
	})

	timer := time.NewTimer(inertnessStage1Timeout)
	defer timer.Stop()

	var exitCode int
	select {
	case exitCode = <-exitCh:
	case <-timer.C:
		if bridge != nil {
			bridge.CloseCallbacks()
		}
		_ = serverConn.Close() //nolint:errcheck // force unblock
		_ = clientConn.Close() //nolint:errcheck // force unblock
		t.Fatal("cos runPlugin timed out on Stage 1 abort")
	}

	if bridge != nil {
		bridge.CloseCallbacks()
	}
	_ = serverConn.Close() //nolint:errcheck // unblock server reader
	_ = clientConn.Close() //nolint:errcheck // close client end
	serverWG.Wait()
	runnerWG.Wait()
	return exitCode
}

func waitCoSGoroutines(baseline int, wait time.Duration) int {
	if runtime.NumGoroutine() <= baseline {
		return 0
	}
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	ticker := time.NewTicker(inertnessGoroutinePoll)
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
