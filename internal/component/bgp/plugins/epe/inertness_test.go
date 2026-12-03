// Design: docs/architecture/api/process-protocol.md -- Stage 1 abort inertness for bgp-epe
// Related: epe_plugin.go -- runEPEProducer lifecycle

package epe

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	inertTestDeadline       = 5 * time.Second
	inertGoroutineWait      = 500 * time.Millisecond
	inertGoroutinePoll      = 5 * time.Millisecond
	inertMethodConfigure    = "ze-plugin-callback:configure"
	inertMethodShareReg     = "ze-plugin-callback:share-registry"
	inertMethodBye          = "ze-plugin-callback:bye"
	inertMethodDeclareCaps  = "ze-plugin-engine:declare-capabilities"
	inertMethodReady        = "ze-plugin-engine:ready"
	inertStage1RejectParams = `{"code":"stage1-aborted","message":"stage 1 rejected by inertness test"}`
)

// countingEventBus tracks subscriptions and emissions to verify zero EventBus
// side effects on Stage 1 abort and idempotent subscription on Stage 2 redelivery.
type countingEventBus struct {
	ackMPLSFIB bool
	activeSubs atomic.Int32
	totalSubs  atomic.Int32
	emitCount  atomic.Int32
}

func (b *countingEventBus) Emit(_, _ string, payload any) (int, error) {
	b.emitCount.Add(1)
	if !b.ackMPLSFIB {
		return 0, nil
	}
	batch, ok := payload.(*mplsfib.EntryBatch)
	if !ok {
		return 0, nil
	}
	if batch == nil {
		return 0, nil
	}
	if batch.Acknowledge == nil {
		return 0, nil
	}
	batch.Acknowledge(nil)
	return 1, nil
}

func (b *countingEventBus) Subscribe(_, _ string, _ func(payload any)) func() {
	b.activeSubs.Add(1)
	b.totalSubs.Add(1)
	var once sync.Once
	return func() {
		once.Do(func() {
			b.activeSubs.Add(-1)
		})
	}
}

// TestRunBGPEPEInertOnStage1Abort verifies runEPEProducer preserves its
// bus == nil refusal, installs zero EventBus subscriptions and launches zero
// goroutines on Stage 1 abort, and subscribes idempotently on Stage 2 redelivery.
//
// VALIDATES: AC-1, AC-2 -- nil bus returns 1 before Stage 1; Stage 1 abort
// returns 1 with zero EventBus subscriptions, zero teardown emissions, and zero
// leaked goroutines; Stage 2 redelivery does not double-subscribe and clean
// shutdown unsubscribes completely.
// PREVENTS: Pre-Stage-1 EventBus subscription leaks, spurious teardown emits,
// or issuequeue worker leaks on startup failure.
func TestRunBGPEPEInertOnStage1Abort(t *testing.T) {
	t.Run("nil_bus_refusal", func(t *testing.T) {
		prevBus := registry.GetEventBus()
		registry.SetEventBus(nil)
		t.Cleanup(func() { registry.SetEventBus(prevBus) })

		_, warmCancel := sdk.SignalContext()
		warmCancel()
		baseline := runtime.NumGoroutine()
		serverConn, clientConn := net.Pipe()
		defer func() {
			_ = serverConn.Close() //nolint:errcheck // test teardown
			_ = clientConn.Close() //nolint:errcheck // test teardown
		}()

		exitCode := runEPEProducer(clientConn)
		if exitCode != 1 {
			t.Errorf("exit code with nil bus = %d, want 1", exitCode)
		}
		if leaked := waitForGoroutineBaseline(baseline); leaked > 0 {
			t.Errorf("nil-bus refusal leaked %d goroutine(s)", leaked)
		}
	})

	t.Run("stage1_abort", func(t *testing.T) {
		prevBus := registry.GetEventBus()
		bus := &countingEventBus{}
		registry.SetEventBus(bus)
		t.Cleanup(func() { registry.SetEventBus(prevBus) })

		_, warmCancel := sdk.SignalContext()
		warmCancel()
		baseline := runtime.NumGoroutine()
		serverConn, clientConn := net.Pipe()
		bridge := rpc.NewDirectBridge()
		bridged := rpc.NewBridgedConn(clientConn, bridge)
		defer func() {
			bridge.CloseCallbacks()
			_ = serverConn.Close() //nolint:errcheck // test teardown
			_ = clientConn.Close() //nolint:errcheck // test teardown
		}()

		var serverWG sync.WaitGroup
		serverWG.Go(func() {
			_ = serverConn.SetDeadline(time.Now().Add(inertTestDeadline)) //nolint:errcheck // net.Pipe supports deadlines
			line, err := rpc.NewFrameReader(serverConn).Read()
			if err != nil {
				return
			}
			id, _, _, parseErr := rpc.ParseLine(line)
			if parseErr != nil {
				_ = serverConn.Close() //nolint:errcheck // teardown after malformed frame
				return
			}
			frame := rpc.FormatError(id, json.RawMessage(inertStage1RejectParams))
			_ = rpc.NewFrameWriter(serverConn).Write(frame) //nolint:errcheck // rejection frame write
			_ = serverConn.Close()                          //nolint:errcheck // close after Stage 1 rejection
		})

		exitCh := make(chan int, 1)
		var runnerWG sync.WaitGroup
		runnerWG.Go(func() {
			exitCh <- runEPEProducer(bridged)
		})

		timer := time.NewTimer(inertTestDeadline)
		defer timer.Stop()
		var exitCode int
		select {
		case exitCode = <-exitCh:
		case <-timer.C:
			t.Fatal("runEPEProducer did not exit within deadline after Stage 1 rejection")
		}

		bridge.CloseCallbacks()
		_ = serverConn.Close() //nolint:errcheck // test teardown
		_ = clientConn.Close() //nolint:errcheck // test teardown
		serverWG.Wait()
		runnerWG.Wait()

		if exitCode != 1 {
			t.Errorf("exit code = %d, want 1", exitCode)
		}
		if got := bus.totalSubs.Load(); got != 0 {
			t.Errorf("EventBus Subscribe calls on Stage 1 abort = %d, want 0", got)
		}
		if got := bus.emitCount.Load(); got != 0 {
			t.Errorf("EventBus Emit calls on Stage 1 abort = %d, want 0", got)
		}
		if leaked := waitForGoroutineBaseline(baseline); leaked > 0 {
			t.Errorf("Stage 1 abort leaked %d goroutine(s)", leaked)
		}
	})

	t.Run("stage2_redelivery_and_clean_shutdown", func(t *testing.T) {
		prevBus := registry.GetEventBus()
		bus := &countingEventBus{ackMPLSFIB: true}
		registry.SetEventBus(bus)
		t.Cleanup(func() { registry.SetEventBus(prevBus) })

		_, warmCancel := sdk.SignalContext()
		warmCancel()
		baseline := runtime.NumGoroutine()
		serverConn, clientConn := net.Pipe()
		engineMux := rpc.NewMuxConn(rpc.NewConn(serverConn, serverConn))
		defer func() {
			_ = engineMux.Close()  //nolint:errcheck // test teardown
			_ = serverConn.Close() //nolint:errcheck // test teardown
			_ = clientConn.Close() //nolint:errcheck // test teardown
		}()

		exitCh := make(chan int, 1)
		var runnerWG sync.WaitGroup
		runnerWG.Go(func() {
			exitCh <- runEPEProducer(clientConn)
		})

		ctx, cancel := context.WithTimeout(context.Background(), inertTestDeadline)
		defer cancel()

		req := readInertMuxRequest(t, ctx, engineMux)
		if req.Method != rpc.MethodDeclareRegistration {
			t.Fatalf("stage 1 method = %q, want %q", req.Method, rpc.MethodDeclareRegistration)
		}
		if err := engineMux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}); err != nil {
			t.Fatalf("send stage 1 result: %v", err)
		}

		if _, err := engineMux.CallRPC(ctx, inertMethodConfigure, &rpc.ConfigureInput{}); err != nil {
			t.Fatalf("stage 2 configure: %v", err)
		}
		if got := bus.activeSubs.Load(); got != 2 {
			t.Fatalf("active subscriptions after Stage 2 = %d, want 2", got)
		}
		if got := bus.totalSubs.Load(); got != 2 {
			t.Fatalf("total subscriptions after Stage 2 = %d, want 2", got)
		}

		req = readInertMuxRequest(t, ctx, engineMux)
		if req.Method != inertMethodDeclareCaps {
			t.Fatalf("stage 3 method = %q, want %q", req.Method, inertMethodDeclareCaps)
		}
		if err := engineMux.SendOK(ctx, req.ID); err != nil {
			t.Fatalf("send stage 3 ok: %v", err)
		}

		if _, err := engineMux.CallRPC(ctx, inertMethodShareReg, &rpc.ShareRegistryInput{}); err != nil {
			t.Fatalf("stage 4 share-registry: %v", err)
		}

		req = readInertMuxRequest(t, ctx, engineMux)
		if req.Method != inertMethodReady {
			t.Fatalf("stage 5 method = %q, want %q", req.Method, inertMethodReady)
		}
		if err := engineMux.SendOK(ctx, req.ID); err != nil {
			t.Fatalf("send stage 5 ok: %v", err)
		}

		// Wait for the event loop to start before snapshotting the steady-state
		// goroutine count.
		if _, err := engineMux.CallRPC(ctx, rpc.MethodRuntimeReady, nil); err != nil {
			t.Fatalf("runtime-ready: %v", err)
		}
		afterStart := runtime.NumGoroutine()

		if _, err := engineMux.CallRPC(ctx, inertMethodConfigure, &rpc.ConfigureInput{}); err != nil {
			t.Fatalf("redelivered configure failed: %v", err)
		}
		if got := bus.totalSubs.Load(); got != 2 {
			t.Errorf("total subscriptions after Stage 2 redelivery = %d, want 2", got)
		}
		if leaked := waitForGoroutineBaseline(afterStart); leaked > 0 {
			t.Errorf("Stage 2 redelivery spawned %d extra goroutine(s)", leaked)
		}

		if _, err := engineMux.CallRPC(ctx, inertMethodBye, &rpc.ByeInput{Reason: "test-complete"}); err != nil {
			if !errors.Is(err, io.EOF) && !errors.Is(err, rpc.ErrMuxConnClosed) {
				t.Fatalf("bye rpc failed: %v", err)
			}
		}

		_ = engineMux.Close()  //nolint:errcheck // test teardown
		_ = serverConn.Close() //nolint:errcheck // test teardown
		_ = clientConn.Close() //nolint:errcheck // test teardown

		timer := time.NewTimer(inertTestDeadline)
		defer timer.Stop()
		select {
		case exitCode := <-exitCh:
			if exitCode != 0 {
				t.Errorf("clean shutdown exit code = %d, want 0", exitCode)
			}
		case <-timer.C:
			t.Fatal("runEPEProducer did not exit after bye")
		}
		runnerWG.Wait()

		if got := bus.activeSubs.Load(); got != 0 {
			t.Errorf("active subscriptions after clean shutdown = %d, want 0", got)
		}
		if leaked := waitForGoroutineBaseline(baseline); leaked > 0 {
			t.Errorf("clean shutdown leaked %d goroutine(s)", leaked)
		}
	})
}

func readInertMuxRequest(t *testing.T, ctx context.Context, mux *rpc.MuxConn) *rpc.Request {
	t.Helper()
	select {
	case req, ok := <-mux.Requests():
		if !ok {
			t.Fatal("engine mux closed before expected request")
		}
		return req
	case <-ctx.Done():
		t.Fatalf("timed out waiting for plugin request: %v", ctx.Err())
		return nil
	}
}

func waitForGoroutineBaseline(baseline int) int {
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
