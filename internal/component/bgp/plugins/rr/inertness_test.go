// Design: docs/architecture/api/process-protocol.md -- Stage 1 abort inertness for bgp-rr
// Related: rr.go -- runRouteReflector and serveRouteReflector lifecycle

package rr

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
	inertSentinelGateCmd    = "sentinel-rr-gate"
	inertStage1RejectParams = `{"code":"stage1-aborted","message":"stage 1 rejected by inertness test"}`
)

// TestRunBGPRRInertOnStage1Abort verifies runRouteReflector starts no
// issuequeue or validation worker goroutines and does not register
// ribevents.RegisterGateDispatch before Stage 1 completes, and initializes
// idempotently on Stage 2 redelivery.
//
// VALIDATES: AC-1, AC-2 -- Stage 1 abort returns exit code 1 with zero
// goroutine leaks and leaves ribevents.RegisterGateDispatch unoccupied;
// Stage 2 redelivery spawns no duplicate workers and clean shutdown joins
// all workers.
// PREVENTS: Pre-Stage-1 validation/issuequeue goroutine launches or
// gate-dispatch registration on startup failure.
func TestRunBGPRRInertOnStage1Abort(t *testing.T) {
	t.Run("stage1_abort_internal", func(t *testing.T) {
		verifyRRStage1Abort(t, true)
	})
	t.Run("stage1_abort_external", func(t *testing.T) {
		verifyRRStage1Abort(t, false)
	})
	t.Run("stage2_redelivery_and_clean_shutdown", func(t *testing.T) {
		verifyRRStage2Redelivery(t)
	})
}

func verifyRRStage1Abort(t *testing.T, internal bool) {
	t.Helper()

	t.Cleanup(func() {
		ribevents.NoteValidationGate(ribevents.ValidationGateState{Enabled: false})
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
		_ = serverConn.Close() //nolint:errcheck // test teardown
		_ = clientConn.Close() //nolint:errcheck // test teardown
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
		exitCh <- runRouteReflector(runConn)
	})

	timer := time.NewTimer(inertTestDeadline)
	defer timer.Stop()
	var exitCode int
	select {
	case exitCode = <-exitCh:
	case <-timer.C:
		t.Fatal("runRouteReflector did not exit within deadline after Stage 1 rejection")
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
	if leaked := waitForGoroutineBaseline(baseline, inertGoroutineWait); leaked > 0 {
		t.Errorf("Stage 1 abort leaked %d goroutine(s)", leaked)
	}
}

func verifyRRStage2Redelivery(t *testing.T) {
	t.Helper()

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
		exitCh <- runRouteReflector(clientConn)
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

	// Wait for the event loop and its async callback workers to start before
	// snapshotting the steady-state goroutine count.
	if _, err := engineMux.CallRPC(ctx, rpc.MethodRuntimeReady, nil); err != nil {
		t.Fatalf("runtime-ready: %v", err)
	}
	afterStart := runtime.NumGoroutine()

	if _, err := engineMux.CallRPC(ctx, inertMethodConfigure, &rpc.ConfigureInput{}); err != nil {
		t.Fatalf("redelivered configure failed: %v", err)
	}
	if leaked := waitForGoroutineBaseline(afterStart, inertGoroutineWait); leaked > 0 {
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
		t.Fatal("runRouteReflector did not exit after bye")
	}
	runnerWG.Wait()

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
