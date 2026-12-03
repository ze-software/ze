// Design: docs/architecture/api/process-protocol.md -- Stage 1 abort inertness for bgp-adj-rib-in
// Related: rib.go -- runAdjRIBInPlugin lifecycle

package adj_rib_in

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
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
	inertSentinelGateCmd    = "sentinel-adj-rib-in-gate"
	inertStage1RejectParams = `{"code":"stage1-aborted","message":"stage 1 rejected by inertness test"}`
)

// TestRunAdjRIBInInertOnStage1Abort verifies runAdjRIBInPlugin starts no
// goroutines and mutates no process globals before Stage 1 completes, and
// initializes idempotently on Stage 2 redelivery with clean teardown.
//
// VALIDATES: AC-1, AC-2 -- Stage 1 abort returns exit code 1 with zero
// goroutine leaks and preserves sentinel rpc.RegisterBatchValidator and
// ribevents.RegisterGateDispatch slots; Stage 2 redelivery does not duplicate
// workers and clean shutdown clears owned registrations.
// PREVENTS: Pre-Stage-1 timeout scanner / issuequeue goroutine leaks or
// unguarded batch-validator / gate-dispatch clobbering on startup failure.
func TestRunAdjRIBInInertOnStage1Abort(t *testing.T) {
	t.Run("stage1_abort_internal", func(t *testing.T) {
		verifyAdjRIBInStage1Abort(t, true)
	})
	t.Run("stage1_abort_external", func(t *testing.T) {
		verifyAdjRIBInStage1Abort(t, false)
	})
	t.Run("stage2_redelivery_and_clean_shutdown", func(t *testing.T) {
		verifyAdjRIBInStage2Redelivery(t)
	})
}

func verifyAdjRIBInStage1Abort(t *testing.T, internal bool) {
	t.Helper()

	prevValidator := rpc.GetBatchValidator()
	t.Cleanup(func() {
		rpc.RegisterBatchValidator(prevValidator)
		ribevents.NoteValidationGate(ribevents.ValidationGateState{Enabled: false})
	})

	sentinelCalled := false
	rpc.RegisterBatchValidator(func(_ []rpc.ValidationDecision) (*rpc.BatchValidateResult, error) {
		sentinelCalled = true
		return &rpc.BatchValidateResult{Accepted: 1}, nil
	})

	_, warmCancel := sdk.SignalContext()
	warmCancel()
	baseline := runtime.NumGoroutine()
	serverConn, clientConn := net.Pipe()
	var bridge *rpc.DirectBridge
	runConn := clientConn
	if internal {
		bridge = rpc.NewDirectBridge()
		runConn = rpc.NewBridgedConn(clientConn, bridge)
	}
	defer func() {
		if bridge != nil {
			bridge.CloseCallbacks()
		}
		_ = serverConn.Close() //nolint:errcheck // best-effort test cleanup
		_ = clientConn.Close() //nolint:errcheck // best-effort test cleanup
	}()

	gateProbeOK := make(chan bool, 1)
	var serverWG sync.WaitGroup
	serverWG.Go(func() {
		_ = serverConn.SetDeadline(time.Now().Add(inertTestDeadline)) //nolint:errcheck // net.Pipe supports deadlines
		line, err := rpc.NewFrameReader(serverConn).Read()
		if err != nil {
			gateProbeOK <- false
			return
		}
		id, method, _, parseErr := rpc.ParseLine(line)
		if parseErr != nil || method != rpc.MethodDeclareRegistration {
			_ = serverConn.Close() //nolint:errcheck // teardown after unexpected Stage 1 frame
			gateProbeOK <- false
			return
		}

		// While runner is paused at Stage 1, verify gateDispatch is unoccupied.
		ribevents.NoteValidationGate(ribevents.ValidationGateState{Enabled: true, Command: inertSentinelGateCmd})
		gateHit := false
		release := ribevents.RegisterGateDispatch(func(_ context.Context, _ string, _ ...string) (string, json.RawMessage, error) {
			gateHit = true
			return statusDone, json.RawMessage(`{"answers":[true]}`), nil
		})
		_, _ = ribevents.LookupEligibilityRequest(context.Background(), ribevents.EligibilityRequest{
			Queries: []ribevents.EligibilityQuery{{}},
		})
		release()
		ribevents.NoteValidationGate(ribevents.ValidationGateState{Enabled: false})
		gateProbeOK <- gateHit

		frame := rpc.FormatError(id, json.RawMessage(inertStage1RejectParams))
		_ = rpc.NewFrameWriter(serverConn).Write(frame) //nolint:errcheck // rejection frame write
		_ = serverConn.Close()                          //nolint:errcheck // close after Stage 1 rejection
	})

	exitCh := make(chan int, 1)
	var runnerWG sync.WaitGroup
	runnerWG.Go(func() {
		exitCh <- runAdjRIBInPlugin(runConn)
	})

	timer := time.NewTimer(inertTestDeadline)
	defer timer.Stop()
	var exitCode int
	select {
	case exitCode = <-exitCh:
	case <-timer.C:
		t.Fatal("runAdjRIBInPlugin did not exit within deadline after Stage 1 rejection")
	}

	if bridge != nil {
		bridge.CloseCallbacks()
	}
	_ = serverConn.Close() //nolint:errcheck // test teardown
	_ = clientConn.Close() //nolint:errcheck // test teardown
	serverWG.Wait()
	runnerWG.Wait()

	if exitCode != 1 {
		t.Errorf("exit code = %d, want 1", exitCode)
	}
	if !<-gateProbeOK {
		t.Error("ribevents.RegisterGateDispatch was occupied before Stage 1 completed")
	}

	currentValidator := rpc.GetBatchValidator()
	if currentValidator == nil {
		t.Fatal("sentinel batch validator was cleared on Stage 1 abort")
	}
	if _, err := currentValidator(nil); err != nil {
		t.Errorf("sentinel batch validator returned error: %v", err)
	}
	if !sentinelCalled {
		t.Error("sentinel batch validator was overwritten on Stage 1 abort")
	}

	if leaked := waitForGoroutineBaseline(baseline, inertGoroutineWait); leaked > 0 {
		t.Errorf("Stage 1 abort leaked %d goroutine(s)", leaked)
	}
}

func verifyAdjRIBInStage2Redelivery(t *testing.T) {
	t.Helper()

	prevValidator := rpc.GetBatchValidator()
	rpc.RegisterBatchValidator(nil)
	t.Cleanup(func() {
		rpc.RegisterBatchValidator(prevValidator)
	})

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
		exitCh <- runAdjRIBInPlugin(clientConn)
	})

	ctx, cancel := context.WithTimeout(context.Background(), inertTestDeadline)
	defer cancel()

	// Stage 1: declare-registration.
	req := readInertMuxRequest(t, ctx, engineMux)
	if req.Method != rpc.MethodDeclareRegistration {
		t.Fatalf("stage 1 method = %q, want %q", req.Method, rpc.MethodDeclareRegistration)
	}
	if err := engineMux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}); err != nil {
		t.Fatalf("send stage 1 result: %v", err)
	}

	// Stage 2: configure.
	if _, err := engineMux.CallRPC(ctx, inertMethodConfigure, &rpc.ConfigureInput{}); err != nil {
		t.Fatalf("stage 2 configure: %v", err)
	}
	if rpc.GetBatchValidator() == nil {
		t.Fatal("batch validator was not registered during Stage 2 configure")
	}

	// Stage 3: declare-capabilities.
	req = readInertMuxRequest(t, ctx, engineMux)
	if req.Method != inertMethodDeclareCaps {
		t.Fatalf("stage 3 method = %q, want %q", req.Method, inertMethodDeclareCaps)
	}
	if err := engineMux.SendOK(ctx, req.ID); err != nil {
		t.Fatalf("send stage 3 ok: %v", err)
	}

	// Stage 4: share-registry.
	if _, err := engineMux.CallRPC(ctx, inertMethodShareReg, &rpc.ShareRegistryInput{}); err != nil {
		t.Fatalf("stage 4 share-registry: %v", err)
	}

	// Stage 5: ready.
	req = readInertMuxRequest(t, ctx, engineMux)
	if req.Method != inertMethodReady {
		t.Fatalf("stage 5 method = %q, want %q", req.Method, inertMethodReady)
	}
	if err := engineMux.SendOK(ctx, req.ID); err != nil {
		t.Fatalf("send stage 5 ok: %v", err)
	}

	// Answer any post-startup engine requests (OnStarted askGateOwners, etc.).
	responderCtx, stopResponder := context.WithCancel(ctx)
	var responderWG sync.WaitGroup
	responderWG.Go(func() {
		for {
			select {
			case <-responderCtx.Done():
				return
			case r, ok := <-engineMux.Requests():
				if !ok {
					return
				}
				if r.Method == rpc.MethodEmitEvent {
					_ = engineMux.SendResult(responderCtx, r.ID, &rpc.EmitEventOutput{Delivered: 0}) //nolint:errcheck // best-effort mock engine answer
				} else {
					_ = engineMux.SendOK(responderCtx, r.ID) //nolint:errcheck // best-effort mock engine answer
				}
			}
		}
	})

	// Wait for Stage 5 OnStarted (askGateOwners) and eventLoop async workers
	// before snapshotting the steady-state goroutine count.
	if _, err := engineMux.CallRPC(ctx, rpc.MethodRuntimeReady, nil); err != nil {
		t.Fatalf("runtime-ready failed: %v", err)
	}
	afterStart := runtime.NumGoroutine()

	// Redeliver Stage 2 configure (failed live removal recovery) and verify idempotence.
	if _, err := engineMux.CallRPC(ctx, inertMethodConfigure, &rpc.ConfigureInput{}); err != nil {
		t.Fatalf("redelivered configure failed: %v", err)
	}
	if leaked := waitForGoroutineBaseline(afterStart, inertGoroutineWait); leaked > 0 {
		t.Errorf("Stage 2 configure redelivery spawned %d extra goroutine(s)", leaked)
	}

	// Clean shutdown via bye.
	if _, err := engineMux.CallRPC(ctx, inertMethodBye, &rpc.ByeInput{Reason: "removed"}); err != nil {
		if !errors.Is(err, io.EOF) && !errors.Is(err, rpc.ErrMuxConnClosed) {
			t.Fatalf("bye rpc failed: %v", err)
		}
	}

	stopResponder()
	_ = engineMux.Close()  //nolint:errcheck // test teardown
	_ = serverConn.Close() //nolint:errcheck // test teardown
	_ = clientConn.Close() //nolint:errcheck // test teardown
	responderWG.Wait()

	timer := time.NewTimer(inertTestDeadline)
	defer timer.Stop()
	select {
	case exitCode := <-exitCh:
		if exitCode != 0 {
			t.Errorf("clean shutdown exit code = %d, want 0", exitCode)
		}
	case <-timer.C:
		t.Fatal("runAdjRIBInPlugin did not exit after bye")
	}
	runnerWG.Wait()

	if rpc.GetBatchValidator() != nil {
		t.Error("batch validator was not cleared on clean shutdown")
	}
	if leaked := waitForGoroutineBaseline(baseline, inertGoroutineWait); leaked > 0 {
		t.Errorf("clean shutdown leaked %d goroutine(s)", leaked)
	}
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

func waitForGoroutineBaseline(baseline int, wait time.Duration) int {
	if runtime.NumGoroutine() <= baseline {
		return 0
	}
	deadline := time.NewTimer(wait)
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
