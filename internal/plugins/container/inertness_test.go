// Design: docs/architecture/api/process-protocol.md -- Stage 1 abort inertness for container
// Related: container.go -- runContainerEngine lifecycle, guarded Stage 2 sweep, and teardown

package container

import (
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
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

// countingContainerLibrary wraps fakeLibrary so tests can count sweep calls
// triggered by runContainerEngine without touching host mounts or cgroups.
type countingContainerLibrary struct {
	*fakeLibrary
	sweepCount atomic.Int32
}

func (l *countingContainerLibrary) sweep() []leftover {
	l.sweepCount.Add(1)
	return l.fakeLibrary.sweep()
}

// TestRunContainerEngineInertOnStage1Abort verifies that runContainerEngine
// neither sweeps host containers nor hands an engine client to siblings on
// Stage 1 abort, and runs its sweep and sibling hand-off exactly once across
// normal startup and Stage 2 configure redelivery.
//
// VALIDATES: AC-1, AC-2 -- Stage 1 abort (internal bridged and external pipe)
// returns 1 without calling buildRuntimeLibrary, sup.sweep(), or
// registeredSiblings.handEngine and leaks zero goroutines; normal startup runs
// buildRuntimeLibrary, sweep, and handEngine once, stays idempotent on
// post-Stage-5 configure redelivery, and exits cleanly with zero leaked
// goroutines.
// PREVENTS: Pre-Stage-1 sup.sweep() mutating host containers or
// registeredSiblings.handEngine clobbering siblings before Stage 1 succeeds.
func TestRunContainerEngineInertOnStage1Abort(t *testing.T) {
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
			var buildCount atomic.Int32
			var handEngineCount atomic.Int32
			lib := &countingContainerLibrary{fakeLibrary: &fakeLibrary{events: &eventLog{}}}

			origBuild := buildRuntimeLibrary
			buildRuntimeLibrary = func(_ *slog.Logger) runtimeLibrary {
				buildCount.Add(1)
				return lib
			}
			origStore := storeFactory
			storeFactory = storeFactoryOf(&fakeStore{})
			origReceivers := slices.Clone(registeredSiblings.receivers)
			registeredSiblings.receivers = append(slices.Clone(origReceivers), func(_ EngineClient) {
				handEngineCount.Add(1)
			})
			t.Cleanup(func() {
				buildRuntimeLibrary = origBuild
				storeFactory = origStore
				registeredSiblings.receivers = origReceivers
			})

			baseline := runtime.NumGoroutine()
			exitCode := driveContainerStage1Abort(t, internal)
			if exitCode != 1 {
				t.Fatalf("runContainerEngine(%s) exit code = %d, want 1", mode, exitCode)
			}
			if got := buildCount.Load(); got != 0 {
				t.Errorf("buildRuntimeLibrary called %d time(s) on Stage 1 abort, want 0", got)
			}
			if got := lib.sweepCount.Load(); got != 0 {
				t.Errorf("sup.sweep() called %d time(s) on Stage 1 abort, want 0", got)
			}
			if got := handEngineCount.Load(); got != 0 {
				t.Errorf("registeredSiblings.handEngine called %d time(s) on Stage 1 abort, want 0", got)
			}
			if leaked := waitContainerGoroutines(baseline, inertnessGoroutineWait); leaked > 0 {
				t.Errorf("Stage 1 abort leaked %d goroutine(s) (baseline=%d, after=%d)", leaked, baseline, baseline+leaked)
			}
		})
	}

	t.Run("normal startup and Stage 2 redelivery initialize once", func(t *testing.T) {
		var buildCount atomic.Int32
		var handEngineCount atomic.Int32
		lib := &countingContainerLibrary{fakeLibrary: &fakeLibrary{events: &eventLog{}}}

		origBuild := buildRuntimeLibrary
		buildRuntimeLibrary = func(_ *slog.Logger) runtimeLibrary {
			buildCount.Add(1)
			return lib
		}
		origStore := storeFactory
		storeFactory = storeFactoryOf(&fakeStore{})
		origReceivers := slices.Clone(registeredSiblings.receivers)
		registeredSiblings.receivers = append(slices.Clone(origReceivers), func(_ EngineClient) {
			handEngineCount.Add(1)
		})
		t.Cleanup(func() {
			buildRuntimeLibrary = origBuild
			storeFactory = origStore
			registeredSiblings.receivers = origReceivers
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
			exitCh <- runContainerEngine(rpc.NewBridgedConn(clientConn, bridge))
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

		cfgInput := &rpc.ConfigureInput{}
		if _, err := mux.CallRPC(ctx, inertnessConfigureMethod, cfgInput); err != nil {
			t.Fatalf("stage 2 configure: %v", err)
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

		if got := buildCount.Load(); got != 1 {
			t.Errorf("buildRuntimeLibrary called %d time(s) after startup, want 1", got)
		}
		if got := lib.sweepCount.Load(); got != 1 {
			t.Errorf("sup.sweep() called %d time(s) after startup, want 1", got)
		}
		if got := handEngineCount.Load(); got != 1 {
			t.Errorf("registeredSiblings.handEngine called %d time(s) after startup, want 1", got)
		}

		// Redeliver configure inside the runtime loop (failed live removal path)
		// and verify initialization and sweep remain idempotent.
		cfgRaw, err := json.Marshal(cfgInput)
		if err != nil {
			t.Fatalf("marshal configure input: %v", err)
		}
		if _, err := bridge.SendCallback(ctx, inertnessConfigureMethod, cfgRaw); err != nil {
			t.Fatalf("redelivered configure: %v", err)
		}
		if got := buildCount.Load(); got != 1 {
			t.Errorf("buildRuntimeLibrary called %d time(s) after redelivery, want 1", got)
		}
		if got := lib.sweepCount.Load(); got != 1 {
			t.Errorf("sup.sweep() called %d time(s) after redelivery, want 1", got)
		}
		if got := handEngineCount.Load(); got != 1 {
			t.Errorf("registeredSiblings.handEngine called %d time(s) after redelivery, want 1", got)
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
			t.Fatalf("container did not exit on clean shutdown: %v", ctx.Err())
		}
		wg.Wait()

		if leaked := waitContainerGoroutines(baseline, inertnessGoroutineWait); leaked > 0 {
			t.Errorf("clean shutdown leaked %d goroutine(s) (baseline=%d, after=%d)", leaked, baseline, baseline+leaked)
		}
	})
}

func driveContainerStage1Abort(t *testing.T, internal bool) int {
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
		exitCh <- runContainerEngine(runnerConn)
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
		t.Fatal("runContainerEngine timed out on Stage 1 abort")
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

func waitContainerGoroutines(baseline int, wait time.Duration) int {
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
