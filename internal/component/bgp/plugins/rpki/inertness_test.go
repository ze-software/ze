// Design: docs/architecture/api/process-protocol.md -- Stage 1 abort inertness for bgp-rpki
// Related: rpki.go -- runRPKIPlugin lifecycle

package rpki

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/netip"
	"runtime"
	"sync"
	"testing"
	"time"

	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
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
	inertStage1RejectParams = `{"code":"stage1-aborted","message":"stage 1 rejected by inertness test"}`
)

// TestRunBGPRPKIInertOnStage1Abort verifies runRPKIPlugin launches no
// issuequeue or validationWorker goroutines and preserves any live
// ribpolicy.OriginValidator on Stage 1 abort, and initializes idempotently
// on Stage 2 redelivery.
//
// VALIDATES: AC-1, AC-2 -- Stage 1 abort returns exit code 1 with zero
// goroutine leaks and preserves a pre-populated sentinel OriginValidator;
// Stage 2 redelivery spawns no duplicate workers and clean shutdown returns
// goroutines to baseline.
// PREVENTS: Pre-Stage-1 validationWorker / issuequeue goroutine launches or
// unconditional defer ribpolicy.SetOriginValidator(nil) clobbering.
func TestRunBGPRPKIInertOnStage1Abort(t *testing.T) {
	t.Run("stage1_abort_internal", func(t *testing.T) {
		verifyRPKIStage1Abort(t, true)
	})
	t.Run("stage1_abort_external", func(t *testing.T) {
		verifyRPKIStage1Abort(t, false)
	})
	t.Run("stage2_redelivery_and_clean_shutdown", func(t *testing.T) {
		verifyRPKIStage2Redelivery(t)
	})
}

func verifyRPKIStage1Abort(t *testing.T, internal bool) {
	t.Helper()

	t.Cleanup(func() {
		ribpolicy.SetOriginValidator(nil)
	})
	ribpolicy.SetOriginValidator(func(_ netip.Prefix, _ uint32) ribpolicy.ValidationState {
		return ribpolicy.ValidationValid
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
		exitCh <- runRPKIPlugin(runConn)
	})

	timer := time.NewTimer(inertTestDeadline)
	defer timer.Stop()
	var exitCode int
	select {
	case exitCode = <-exitCh:
	case <-timer.C:
		t.Fatal("runRPKIPlugin did not exit within deadline after Stage 1 rejection")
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

	gotState := ribpolicy.ValidateOrigin(netip.MustParsePrefix("192.0.2.0/24"), 65000)
	if gotState != ribpolicy.ValidationValid {
		t.Errorf("sentinel OriginValidator state = %v, want ValidationValid", gotState)
	}

	if leaked := waitForGoroutineBaseline(baseline, inertGoroutineWait); leaked > 0 {
		t.Errorf("Stage 1 abort leaked %d goroutine(s)", leaked)
	}
}

func verifyRPKIStage2Redelivery(t *testing.T) {
	t.Helper()

	t.Cleanup(func() {
		ribpolicy.SetOriginValidator(nil)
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
		exitCh <- runRPKIPlugin(clientConn)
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
		t.Fatal("runRPKIPlugin did not exit after bye")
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
