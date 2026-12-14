// Design: docs/architecture/api/process-protocol.md -- Stage 1 abort inertness for ddos-flowspec
// Related: register.go -- runEngine, startMaxDurationWorker, and activeResponder CAS teardown

package flowspec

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

type countingFlowspecBus struct {
	active atomic.Int32
	total  atomic.Int32
}

var _ ze.EventBus = (*countingFlowspecBus)(nil)

func (*countingFlowspecBus) Emit(_, _ string, _ any) (int, error) { return 0, nil }

func (b *countingFlowspecBus) Subscribe(_, _ string, _ func(any)) func() {
	b.active.Add(1)
	b.total.Add(1)
	var once sync.Once
	return func() {
		once.Do(func() {
			b.active.Add(-1)
		})
	}
}

// TestRunDDoSFlowspecInertOnStage1Abort verifies that ddos-flowspec launches no
// max-duration worker and preserves a sentinel activeResponder on Stage 1
// abort, and still runs the worker once and CAS-clears activeResponder on clean
// shutdown after normal startup.
//
// VALIDATES: AC-1, AC-2 -- Stage 1 abort returns 1 with sentinel activeResponder
// preserved, zero EventBus subscriptions, and zero leaked goroutines; normal
// startup with Stage 2 redelivery starts the cap worker once and tears down
// cleanly.
// PREVENTS: Pre-Stage-1 startMaxDurationWorker goroutine launch and
// unconditional defer activeResponder.Store(nil) clobbering a live responder.
func TestRunDDoSFlowspecInertOnStage1Abort(t *testing.T) {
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
			sentinel := newResponder(DefaultConfig(), nil)
			prevResp := activeResponder.Swap(sentinel)
			countingBus := &countingFlowspecBus{}
			prevDispatch := newEventDispatch
			newEventDispatch = func() ze.EventBus { return countingBus }
			t.Cleanup(func() {
				activeResponder.Swap(prevResp)
				newEventDispatch = prevDispatch
			})

			baseline := runtime.NumGoroutine()
			exitCode := driveFlowspecStage1Abort(t, internal)
			if exitCode != 1 {
				t.Fatalf("runEngine(%s) exit code = %d, want 1", mode, exitCode)
			}
			if got := activeResponder.Load(); got != sentinel {
				t.Errorf("activeResponder = %p after Stage 1 abort, want sentinel %p", got, sentinel)
			}
			if got := countingBus.total.Load(); got != 0 {
				t.Errorf("EventBus Subscribe called %d time(s) during Stage 1 abort, want 0", got)
			}
			if leaked := waitFlowspecGoroutines(baseline, inertnessGoroutineWait); leaked > 0 {
				t.Errorf("Stage 1 abort leaked %d goroutine(s) (baseline=%d, after=%d)", leaked, baseline, baseline+leaked)
			}
		})
	}

	t.Run("normal startup and clean shutdown", func(t *testing.T) {
		prevResp := activeResponder.Swap(nil)
		countingBus := &countingFlowspecBus{}
		prevDispatch := newEventDispatch
		newEventDispatch = func() ze.EventBus { return countingBus }
		t.Cleanup(func() {
			activeResponder.Swap(prevResp)
			newEventDispatch = prevDispatch
		})

		baseline := runtime.NumGoroutine()
		ctx, cancel := context.WithTimeout(t.Context(), inertnessStage1Timeout)
		defer cancel()

		clientConn, hostConn := net.Pipe()
		mux := rpc.NewMuxConn(rpc.NewConn(hostConn, hostConn))
		bridge := rpc.NewDirectBridge()
		bridge.SetDispatchRPC(func(_ context.Context, method string, _ json.RawMessage) (json.RawMessage, error) {
			if method == rpc.MethodStateGet {
				return json.RawMessage(`{"found":false}`), nil
			}
			return nil, nil //nolint:nilnil // successful RPC acknowledgement without payload
		})

		exitCh := make(chan int, 1)
		var wg sync.WaitGroup
		wg.Go(func() {
			exitCh <- runEngine(rpc.NewBridgedConn(clientConn, bridge))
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

		if _, err := mux.CallRPC(ctx, inertnessConfigureMethod, rpc.ConfigureInput{}); err != nil {
			t.Fatalf("first configure: %v", err)
		}
		if activeResponder.Load() == nil {
			t.Fatal("activeResponder is nil after Stage 2 configure")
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
		if got := countingBus.active.Load(); got != 0 {
			t.Fatalf("subscriptions before post-startup = %d, want none", got)
		}
		if _, err := bridge.SendCallback(ctx, "ze-plugin-callback:post-startup", nil); err != nil {
			t.Fatalf("post-startup: %v", err)
		}
		subsAfterStart := countingBus.active.Load()
		if subsAfterStart == 0 {
			t.Fatal("expected active EventBus subscriptions after OnAllPluginsReady")
		}

		rawCfg, err := json.Marshal(rpc.ConfigureInput{})
		if err != nil {
			t.Fatalf("marshal configure input: %v", err)
		}
		if _, err := bridge.SendCallback(ctx, inertnessConfigureMethod, rawCfg); err != nil {
			t.Fatalf("redelivered configure: %v", err)
		}
		if activeResponder.Load() == nil {
			t.Fatal("activeResponder is nil after redelivered configure")
		}
		if got := countingBus.active.Load(); got != subsAfterStart {
			t.Errorf("active EventBus subscriptions after redelivery = %d, want %d", got, subsAfterStart)
		}

		bridge.CloseCallbacks()
		_ = mux.Close() //nolint:errcheck // trigger clean shutdown
		select {
		case code := <-exitCh:
			if code != 0 {
				t.Errorf("clean shutdown exit code = %d, want 0", code)
			}
		case <-ctx.Done():
			t.Fatalf("ddos-flowspec did not exit on clean shutdown: %v", ctx.Err())
		}
		wg.Wait()

		if got := activeResponder.Load(); got != nil {
			t.Errorf("activeResponder = %p after clean shutdown, want nil", got)
		}
		if got := countingBus.active.Load(); got != 0 {
			t.Errorf("active EventBus subscriptions after clean shutdown = %d, want 0", got)
		}
		if leaked := waitFlowspecGoroutines(baseline, inertnessGoroutineWait); leaked > 0 {
			t.Errorf("clean shutdown leaked %d goroutine(s) (baseline=%d, after=%d)", leaked, baseline, baseline+leaked)
		}
	})
}

func driveFlowspecStage1Abort(t *testing.T, internal bool) int {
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
		exitCh <- runEngine(runnerConn)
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
		t.Fatal("ddos-flowspec runEngine timed out on Stage 1 abort")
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

func waitFlowspecGoroutines(baseline int, wait time.Duration) int {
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
