// Design: docs/architecture/api/process-protocol.md -- Stage 1 abort inertness for fib-kernel
// Related: register.go -- runFIBKernelPlugin lifecycle, deferred backend creation, and guarded teardown

package fibkernel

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
	inertnessFIBCfgJSON       = `{"fib":{"kernel":{"flush-on-stop":"false"}}}`
)

// countingFIBBackend wraps mockBackend to count close calls on shutdown.
type countingFIBBackend struct {
	*mockBackend
	closeCount *atomic.Int32
}

func (b *countingFIBBackend) close() error {
	b.closeCount.Add(1)
	return b.mockBackend.close()
}

// countingFIBBus records EventBus subscribe and unsubscribe counts for
// fib-kernel lifecycle tests.
type countingFIBBus struct {
	subCount   atomic.Int32
	unsubCount atomic.Int32
}

var _ ze.EventBus = (*countingFIBBus)(nil)

func (*countingFIBBus) Emit(_, _ string, _ any) (int, error) { return 0, nil }

func (b *countingFIBBus) Subscribe(_, _ string, _ func(any)) func() {
	b.subCount.Add(1)
	var once sync.Once
	return func() {
		once.Do(func() {
			b.unsubCount.Add(1)
		})
	}
}

// TestRunFIBKernelInertOnStage1Abort verifies that runFIBKernelPlugin opens no
// kernel route backend before Stage 1 succeeds, leaks zero goroutines on Stage
// 1 abort, and opens/closes its backend cleanly across normal startup and
// Stage 2 configure redelivery.
//
// VALIDATES: AC-1, AC-2 -- a Stage 1 abort over the internal bridge, and an
// external pipe, which the engine refuses before Stage 1
// (TestFIBKernelEngineRefusesASeparateProcess), each return 1 without calling
// newFIBBackend or backend.close and leak zero
// goroutines; normal startup opens the backend once in OnStarted, survives
// post-Stage-5 configure redelivery without reopening, serves show fib kernel,
// and closes the backend and unsubscribes all EventBus handlers on shutdown.
// PREVENTS: Pre-Stage-1 netlink.NewHandle() socket open and ensureMPLSGuard
// kernel route installs executing when Stage 1 fails.
func TestRunFIBKernelInertOnStage1Abort(t *testing.T) {
	// Warm up Go's once-per-process os/signal.loop goroutine before measuring
	// goroutine baselines.
	_, cancelWarmup := sdk.SignalContext()
	cancelWarmup()

	for _, internal := range []bool{true, false} {
		mode := "external"
		if internal {
			mode = "internal"
		}
		t.Run("stage1 abort "+mode, func(t *testing.T) {
			var openCount atomic.Int32
			var closeCount atomic.Int32

			origNewBackend := newFIBBackend
			newFIBBackend = func() routeBackend {
				openCount.Add(1)
				return &countingFIBBackend{mockBackend: newMockBackend(), closeCount: &closeCount}
			}
			t.Cleanup(func() {
				newFIBBackend = origNewBackend
			})

			baseline := runtime.NumGoroutine()
			exitCode := driveFIBKernelStage1Abort(t, internal)
			if exitCode != 1 {
				t.Fatalf("runFIBKernelPlugin(%s) exit code = %d, want 1", mode, exitCode)
			}
			if got := openCount.Load(); got != 0 {
				t.Errorf("newFIBBackend called %d time(s) on Stage 1 abort, want 0", got)
			}
			if got := closeCount.Load(); got != 0 {
				t.Errorf("backend.close() called %d time(s) on Stage 1 abort, want 0", got)
			}
			if leaked := waitFIBKernelGoroutines(baseline, inertnessGoroutineWait); leaked > 0 {
				t.Errorf("Stage 1 abort leaked %d goroutine(s) (baseline=%d, after=%d)", leaked, baseline, baseline+leaked)
			}
		})
	}

	t.Run("normal startup and Stage 2 redelivery open and close backend once", func(t *testing.T) {
		var openCount atomic.Int32
		var closeCount atomic.Int32
		bus := &countingFIBBus{}

		origNewBackend := newFIBBackend
		newFIBBackend = func() routeBackend {
			openCount.Add(1)
			return &countingFIBBackend{mockBackend: newMockBackend(), closeCount: &closeCount}
		}
		origBus := getEventBus()
		setEventBus(bus)
		t.Cleanup(func() {
			newFIBBackend = origNewBackend
			setEventBus(origBus)
		})

		baseline := runtime.NumGoroutine()
		ctx, cancel := context.WithTimeout(t.Context(), inertnessStage1Timeout)
		defer cancel()

		clientConn, hostConn := net.Pipe()
		mux := rpc.NewMuxConn(rpc.NewConn(hostConn, hostConn))
		bridge := rpc.NewDirectBridge()
		bridge.SetDispatchRPC(func(context.Context, string, json.RawMessage) (json.RawMessage, error) {
			return json.RawMessage(`{}`), nil
		})

		exitCh := make(chan int, 1)
		var wg sync.WaitGroup
		wg.Go(func() {
			exitCh <- runFIBKernelPlugin(rpc.NewBridgedConn(clientConn, bridge))
		})
		t.Cleanup(func() {
			bridge.CloseCallbacks()
			_ = mux.Close()        //nolint:errcheck // best-effort test cleanup
			_ = hostConn.Close()   //nolint:errcheck // best-effort test cleanup
			_ = clientConn.Close() //nolint:errcheck // best-effort test cleanup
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
			PluginName:      pluginName,
		}); err != nil {
			t.Fatalf("send stage 1 result: %v", err)
		}

		cfgInput := &rpc.ConfigureInput{
			Sections: []rpc.ConfigSection{{Root: configRoot, Data: inertnessFIBCfgJSON}},
		}
		if _, err := mux.CallRPC(ctx, inertnessConfigureMethod, cfgInput); err != nil {
			t.Fatalf("stage 2 configure: %v", err)
		}
		if got := openCount.Load(); got != 0 {
			t.Errorf("newFIBBackend called %d time(s) during Stage 2, want 0 (deferred to OnStarted)", got)
		}

		capReq := nextReq(inertnessDeclareCapMethod)
		if err := mux.SendOK(ctx, capReq.ID); err != nil {
			t.Fatalf("send stage 3 ok: %v", err)
		}
		if _, err := mux.CallRPC(ctx, inertnessShareRegMethod, &rpc.ShareRegistryInput{}); err != nil {
			t.Fatalf("stage 4 share-registry: %v", err)
		}
		readyReq := nextReq(inertnessReadyMethod)
		if err := mux.SendOK(ctx, readyReq.ID); err != nil {
			t.Fatalf("send stage 5 ok: %v", err)
		}
		if _, err := bridge.SendCallback(ctx, rpc.MethodRuntimeReady, nil); err != nil {
			t.Fatalf("runtime-ready: %v", err)
		}

		if got := openCount.Load(); got != 1 {
			t.Errorf("newFIBBackend called %d time(s) after OnStarted, want 1", got)
		}
		if got := closeCount.Load(); got != 0 {
			t.Errorf("backend.close() called %d time(s) while running, want 0", got)
		}
		if _, err := bridge.ExecuteCommand(ctx, "1", "show fib kernel", nil, "", nil); err != nil {
			t.Errorf("show fib kernel failed after startup: %v", err)
		}

		// Redeliver configure inside the runtime loop and verify backend is not reopened.
		cfgRaw, err := json.Marshal(cfgInput)
		if err != nil {
			t.Fatalf("marshal configure input: %v", err)
		}
		if _, err := bridge.SendCallback(ctx, inertnessConfigureMethod, cfgRaw); err != nil {
			t.Fatalf("redelivered configure: %v", err)
		}
		if got := openCount.Load(); got != 1 {
			t.Errorf("newFIBBackend called %d time(s) after redelivery, want 1", got)
		}

		bridge.CloseCallbacks()
		_ = mux.Close()        //nolint:errcheck // trigger clean shutdown
		_ = hostConn.Close()   //nolint:errcheck // trigger clean shutdown
		_ = clientConn.Close() //nolint:errcheck // trigger clean shutdown
		select {
		case code := <-exitCh:
			if code != 0 {
				t.Errorf("clean shutdown exit code = %d, want 0", code)
			}
		case <-ctx.Done():
			t.Fatalf("fib-kernel did not exit on clean shutdown: %v", ctx.Err())
		}
		wg.Wait()

		if got := closeCount.Load(); got != 1 {
			t.Errorf("backend.close() called %d time(s) on clean shutdown, want 1", got)
		}
		if gotSub, gotUnsub := bus.subCount.Load(), bus.unsubCount.Load(); gotSub == 0 || gotUnsub != gotSub {
			t.Errorf("EventBus subscriptions = %d, unsubscribed = %d on clean shutdown", gotSub, gotUnsub)
		}
		if leaked := waitFIBKernelGoroutines(baseline, inertnessGoroutineWait); leaked > 0 {
			t.Errorf("clean shutdown leaked %d goroutine(s) (baseline=%d, after=%d)", leaked, baseline, baseline+leaked)
		}
	})
}

func driveFIBKernelStage1Abort(t *testing.T, internal bool) int {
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
		exitCh <- runFIBKernelPlugin(runnerConn)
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
		t.Fatal("runFIBKernelPlugin timed out on Stage 1 abort")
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

func waitFIBKernelGoroutines(baseline int, wait time.Duration) int {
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
