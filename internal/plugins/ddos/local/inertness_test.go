// Design: docs/architecture/api/process-protocol.md -- Stage 1 abort inertness for ddos-local
// Related: register.go -- runEngine, startMaxDurationWorker, and activeResponder CAS teardown

package local

import (
	"context"
	"encoding/json"
	"net"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/firewall"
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

type countingLocalBus struct {
	active atomic.Int32
	total  atomic.Int32
}

var _ ze.EventBus = (*countingLocalBus)(nil)

func (*countingLocalBus) Emit(_, _ string, _ any) (int, error) { return 0, nil }

func (b *countingLocalBus) Subscribe(_, _ string, _ func(any)) func() {
	b.active.Add(1)
	b.total.Add(1)
	var once sync.Once
	return func() {
		once.Do(func() {
			b.active.Add(-1)
		})
	}
}

// TestRunDDoSLocalInertOnStage1Abort verifies that ddos-local launches no
// max-duration worker, touches no firewall backend, and preserves a sentinel
// activeResponder on Stage 1 abort, and still initializes once across Stage 2
// redelivery and cleans up on shutdown.
//
// VALIDATES: AC-1, AC-2 -- Stage 1 abort returns 1 with sentinel activeResponder
// preserved, zero firewall calls, zero EventBus subscriptions, and zero leaked
// goroutines; normal startup with Stage 2 redelivery sweeps stale tables once,
// starts the cap worker once, and CAS-clears activeResponder on shutdown.
// PREVENTS: Pre-Stage-1 startMaxDurationWorker goroutine launch and
// unconditional defer activeResponder.Store(nil) clobbering a live responder.
func TestRunDDoSLocalInertOnStage1Abort(t *testing.T) {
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
			countingBus := &countingLocalBus{}
			var bus ze.EventBus = countingBus
			prevBus := eventBusPtr.Swap(&bus)
			origReg, origApply := registerTables, applyAll
			var fwCalls atomic.Int32
			registerTables = func(string, []firewall.Table) error {
				fwCalls.Add(1)
				return nil
			}
			applyAll = func() error {
				fwCalls.Add(1)
				return nil
			}
			t.Cleanup(func() {
				registerTables, applyAll = origReg, origApply
				activeResponder.Swap(prevResp)
				eventBusPtr.Swap(prevBus)
			})

			baseline := runtime.NumGoroutine()
			exitCode := driveLocalStage1Abort(t, internal)
			if exitCode != 1 {
				t.Fatalf("runEngine(%s) exit code = %d, want 1", mode, exitCode)
			}
			if got := activeResponder.Load(); got != sentinel {
				t.Errorf("activeResponder = %p after Stage 1 abort, want sentinel %p", got, sentinel)
			}
			if got := fwCalls.Load(); got != 0 {
				t.Errorf("firewall register/apply called %d time(s) during Stage 1 abort, want 0", got)
			}
			if got := countingBus.total.Load(); got != 0 {
				t.Errorf("EventBus Subscribe called %d time(s) during Stage 1 abort, want 0", got)
			}
			if leaked := waitLocalGoroutines(baseline, inertnessGoroutineWait); leaked > 0 {
				t.Errorf("Stage 1 abort leaked %d goroutine(s) (baseline=%d, after=%d)", leaked, baseline, baseline+leaked)
			}
		})
	}

	t.Run("normal startup and Stage 2 redelivery initialize once", func(t *testing.T) {
		prevResp := activeResponder.Swap(nil)
		countingBus := &countingLocalBus{}
		var bus ze.EventBus = countingBus
		prevBus := eventBusPtr.Swap(&bus)
		origReg, origApply := registerTables, applyAll
		var applyCalls atomic.Int32
		registerTables = func(string, []firewall.Table) error { return nil }
		applyAll = func() error {
			applyCalls.Add(1)
			return nil
		}
		t.Cleanup(func() {
			registerTables, applyAll = origReg, origApply
			activeResponder.Swap(prevResp)
			eventBusPtr.Swap(prevBus)
		})

		baseline := runtime.NumGoroutine()
		ctx, cancel := context.WithTimeout(t.Context(), inertnessStage1Timeout)
		defer cancel()

		clientConn, hostConn := net.Pipe()
		mux := rpc.NewMuxConn(rpc.NewConn(hostConn, hostConn))
		bridge := rpc.NewDirectBridge()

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
			t.Fatal("activeResponder is nil after first configure")
		}
		subsAfterFirst := countingBus.active.Load()
		if subsAfterFirst == 0 {
			t.Fatal("expected active EventBus subscriptions after configure")
		}
		appliesAfterFirst := applyCalls.Load()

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

		// Redeliver configure in the runtime loop: clearStaleDropRule must not
		// re-run and subscriptions must not duplicate.
		rawCfg, err := json.Marshal(rpc.ConfigureInput{})
		if err != nil {
			t.Fatalf("marshal configure input: %v", err)
		}
		if _, err := bridge.SendCallback(ctx, inertnessConfigureMethod, rawCfg); err != nil {
			t.Fatalf("redelivered configure: %v", err)
		}
		if got := applyCalls.Load(); got != appliesAfterFirst {
			t.Errorf("applyAll calls after Stage 2 redelivery = %d, want %d (clearStaleDropRule must run once)", got, appliesAfterFirst)
		}
		if got := countingBus.active.Load(); got != subsAfterFirst {
			t.Errorf("active EventBus subscriptions after Stage 2 redelivery = %d, want %d", got, subsAfterFirst)
		}

		bridge.CloseCallbacks()
		_ = mux.Close() //nolint:errcheck // trigger clean shutdown
		select {
		case code := <-exitCh:
			if code != 0 {
				t.Errorf("clean shutdown exit code = %d, want 0", code)
			}
		case <-ctx.Done():
			t.Fatalf("ddos-local did not exit on clean shutdown: %v", ctx.Err())
		}
		wg.Wait()

		if got := activeResponder.Load(); got != nil {
			t.Errorf("activeResponder = %p after clean shutdown, want nil", got)
		}
		if got := countingBus.active.Load(); got != 0 {
			t.Errorf("active EventBus subscriptions after clean shutdown = %d, want 0", got)
		}
		if leaked := waitLocalGoroutines(baseline, inertnessGoroutineWait); leaked > 0 {
			t.Errorf("clean shutdown leaked %d goroutine(s) (baseline=%d, after=%d)", leaked, baseline, baseline+leaked)
		}
	})
}

func driveLocalStage1Abort(t *testing.T, internal bool) int {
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
		t.Fatal("ddos-local runEngine timed out on Stage 1 abort")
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

func waitLocalGoroutines(baseline int, wait time.Duration) int {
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
