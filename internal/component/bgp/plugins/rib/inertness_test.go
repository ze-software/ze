// Design: docs/architecture/api/process-protocol.md -- Stage 1 abort inertness for bgp-rib
// Related: rib.go -- runRIBPlugin lifecycle

package rib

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
	"github.com/ze-software/ze/pkg/ze"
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
	inertSentinelGateCmd    = "sentinel-rib-gate"
	inertStage1RejectParams = `{"code":"stage1-aborted","message":"stage 1 rejected by inertness test"}`
)

type inertSentinelBus struct{}

func (*inertSentinelBus) Emit(_, _ string, _ any) (int, error)      { return 0, nil }
func (*inertSentinelBus) Subscribe(_, _ string, _ func(any)) func() { return func() {} }

// TestRunBGPRIBInertOnStage1Abort verifies runRIBPlugin launches zero workers,
// mutates zero process globals, and clears zero sentinel globals when Stage 1
// fails, while preserving Stage 1 CurrentSelection/OriginIntake declarations
// and initializing idempotently on Stage 2 redelivery.
//
// VALIDATES: AC-1, AC-2 -- Stage 1 abort in both internal and external modes
// returns exit code 1 with zero goroutine leaks, preserves sentinel
// activeManager, rpc.RegisterRouteInjector, FlowSpec lookups, gate dispatch,
// and EventBus, and declares CurrentSelection/OriginIntake at Stage 1;
// Stage 2 redelivery spawns no duplicate workers and clean shutdown clears
// owned globals.
// PREVENTS: Pre-Stage-1 selectedReporter/forwardStateTracker/sourceLeases/
// recoveryRemovals/issuequeue goroutine launches or unconditional defer
// clobbering of live RIB globals.
func TestRunBGPRIBInertOnStage1Abort(t *testing.T) {
	t.Run("stage1_abort_internal", func(t *testing.T) {
		verifyRIBStage1Abort(t, true)
	})
	t.Run("stage1_abort_external", func(t *testing.T) {
		verifyRIBStage1Abort(t, false)
	})
	t.Run("stage2_redelivery_and_clean_shutdown", func(t *testing.T) {
		verifyRIBStage2Redelivery(t)
	})
}

func verifyRIBStage1Abort(t *testing.T, internal bool) {
	t.Helper()

	prevManager := activeManager.Load()
	prevInjector := rpc.GetRouteInjector()
	prevBus := eventBusPtr.Load()
	t.Cleanup(func() {
		activeManager.Store(prevManager)
		rpc.RegisterRouteInjector(prevInjector)
		eventBusPtr.Store(prevBus)
		ribevents.RegisterFlowSpecLookup(nil, nil, nil, nil)
		ribevents.RegisterFlowSpecRedirectLookup(nil)
		ribevents.NoteValidationGate(ribevents.ValidationGateState{Enabled: false})
	})

	sentinelMgr := newRIBManager(nil)
	activeManager.Store(sentinelMgr)

	sentinelInjectorHit := false
	rpc.RegisterRouteInjector(func(_ uint32, _, _ string, _ []byte) error {
		sentinelInjectorHit = true
		return nil
	})

	sentinelBus := ze.EventBus(&inertSentinelBus{})
	eventBusPtr.Store(&sentinelBus)

	sentinelFlowSpecHit := false
	ribevents.RegisterFlowSpecLookup(
		func(ribevents.ValidationRoute, uint64) bool { return true },
		func(ribevents.ValidationRoute) bool { return true },
		func(ribevents.ValidationRoute) (ribevents.FlowSpecPath, bool) { return ribevents.FlowSpecPath{}, false },
		func() []ribevents.ValidationRoute {
			sentinelFlowSpecHit = true
			return nil
		},
	)

	sentinelRedirectHit := false
	ribevents.RegisterFlowSpecRedirectLookup(func(ribevents.ValidationRoute, uint64) bool {
		sentinelRedirectHit = true
		return true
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

	type stage1Checks struct {
		gateFree         bool
		currentSelection bool
		originIntake     bool
	}
	probeCh := make(chan stage1Checks, 1)
	var serverWG sync.WaitGroup
	serverWG.Go(func() {
		_ = serverConn.SetDeadline(time.Now().Add(inertTestDeadline)) //nolint:errcheck // net.Pipe supports deadlines
		line, err := rpc.NewFrameReader(serverConn).Read()
		if err != nil {
			probeCh <- stage1Checks{}
			return
		}
		id, method, params, parseErr := rpc.ParseLine(line)
		if parseErr != nil || method != rpc.MethodDeclareRegistration {
			_ = serverConn.Close() //nolint:errcheck // teardown after unexpected Stage 1 frame
			probeCh <- stage1Checks{}
			return
		}
		var decl rpc.DeclareRegistrationInput
		_ = json.Unmarshal(params, &decl) //nolint:errcheck // zero fields fail assertions below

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

		probeCh <- stage1Checks{
			gateFree:         gateHit,
			currentSelection: decl.CurrentSelection,
			originIntake:     decl.OriginIntake,
		}

		frame := rpc.FormatError(id, json.RawMessage(inertStage1RejectParams))
		_ = rpc.NewFrameWriter(serverConn).Write(frame) //nolint:errcheck // rejection frame write
		_ = serverConn.Close()                          //nolint:errcheck // close after Stage 1 rejection
	})

	exitCh := make(chan int, 1)
	var runnerWG sync.WaitGroup
	runnerWG.Go(func() {
		exitCh <- runRIBPlugin(runConn)
	})

	timer := time.NewTimer(inertTestDeadline)
	defer timer.Stop()
	var exitCode int
	select {
	case exitCode = <-exitCh:
	case <-timer.C:
		t.Fatal("runRIBPlugin did not exit within deadline after Stage 1 rejection")
	}

	if bridge != nil {
		bridge.CloseCallbacks()
	}
	_ = serverConn.Close() //nolint:errcheck // test teardown
	_ = clientConn.Close() //nolint:errcheck // test teardown
	serverWG.Wait()
	runnerWG.Wait()

	probe := <-probeCh
	if exitCode != 1 {
		t.Errorf("exit code = %d, want 1", exitCode)
	}
	if !probe.gateFree {
		t.Error("ribevents.RegisterGateDispatch was occupied before Stage 1 completed")
	}
	if !probe.currentSelection {
		t.Error("Stage 1 declare-registration omitted CurrentSelection")
	}
	if !probe.originIntake {
		t.Error("Stage 1 declare-registration omitted OriginIntake")
	}
	if activeManager.Load() != sentinelMgr {
		t.Error("sentinel activeManager was modified or cleared on Stage 1 abort")
	}
	if getEventBus() != sentinelBus {
		t.Error("sentinel eventBusPtr was modified or cleared on Stage 1 abort")
	}

	inj := rpc.GetRouteInjector()
	if inj == nil {
		t.Fatal("sentinel route injector was cleared on Stage 1 abort")
	}
	if err := inj(rpc.DefaultRouteTableID, "bgp", "", nil); err != nil {
		t.Errorf("sentinel route injector error: %v", err)
	}
	if !sentinelInjectorHit {
		t.Error("sentinel route injector was overwritten on Stage 1 abort")
	}

	_ = ribevents.FlowSpecRoutes()
	if !sentinelFlowSpecHit {
		t.Error("sentinel FlowSpec lookup was modified or cleared on Stage 1 abort")
	}
	if !ribevents.FlowSpecRedirectRefused(ribevents.ValidationRoute{}, 0) || !sentinelRedirectHit {
		t.Error("sentinel FlowSpec redirect lookup was modified or cleared on Stage 1 abort")
	}

	if leaked := waitForGoroutineBaseline(baseline, inertGoroutineWait); leaked > 0 {
		t.Errorf("Stage 1 abort leaked %d goroutine(s)", leaked)
	}
}

func verifyRIBStage2Redelivery(t *testing.T) {
	t.Helper()

	prevManager := activeManager.Load()
	prevInjector := rpc.GetRouteInjector()
	prevBus := eventBusPtr.Load()
	activeManager.Store(nil)
	rpc.RegisterRouteInjector(nil)
	t.Cleanup(func() {
		activeManager.Store(prevManager)
		rpc.RegisterRouteInjector(prevInjector)
		eventBusPtr.Store(prevBus)
		ribevents.RegisterFlowSpecLookup(nil, nil, nil, nil)
		ribevents.RegisterFlowSpecRedirectLookup(nil)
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
		exitCh <- runRIBPlugin(clientConn)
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
	if activeManager.Load() == nil {
		t.Fatal("activeManager was not published during Stage 2 configure")
	}
	if rpc.GetRouteInjector() == nil {
		t.Fatal("route injector was not registered during Stage 2 configure")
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
				_ = engineMux.SendOK(responderCtx, r.ID) //nolint:errcheck // best-effort mock engine answer
			}
		}
	})

	// First redelivery synchronizes past Stage 5 OnStarted (startRIBWorkers)
	// before snapshotting the steady-state goroutine count.
	if _, err := engineMux.CallRPC(ctx, inertMethodConfigure, &rpc.ConfigureInput{}); err != nil {
		t.Fatalf("first redelivered configure failed: %v", err)
	}
	afterStart := runtime.NumGoroutine()

	if _, err := engineMux.CallRPC(ctx, inertMethodConfigure, &rpc.ConfigureInput{}); err != nil {
		t.Fatalf("second redelivered configure failed: %v", err)
	}
	if leaked := waitForGoroutineBaseline(afterStart, inertGoroutineWait); leaked > 0 {
		t.Errorf("Stage 2 configure redelivery spawned %d extra goroutine(s)", leaked)
	}

	if _, err := engineMux.CallRPC(ctx, inertMethodBye, &rpc.ByeInput{Reason: "test-complete"}); err != nil {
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
		t.Fatal("runRIBPlugin did not exit after bye")
	}
	runnerWG.Wait()

	if activeManager.Load() != nil {
		t.Error("activeManager was not cleared on clean shutdown")
	}
	if rpc.GetRouteInjector() != nil {
		t.Error("route injector was not cleared on clean shutdown")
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
