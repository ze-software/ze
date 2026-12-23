// Design: docs/architecture/api/process-protocol.md -- Stage 1 abort inertness for sysctl
// Related: register.go -- runSysctlPlugin lifecycle, guarded EventBus subscriptions, and deferred teardown

package sysctl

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
	inertnessSysctlSubCount   = 10 // 7 of its own namespace, 3 of the interfaces
)

// countingSysctlBus records EventBus subscribe and unsubscribe counts for
// sysctl plugin lifecycle tests.
type countingSysctlBus struct {
	subCount   atomic.Int32
	unsubCount atomic.Int32
}

var _ ze.EventBus = (*countingSysctlBus)(nil)

func (*countingSysctlBus) Emit(_, _ string, _ any) (int, error) { return 0, nil }

func (b *countingSysctlBus) Subscribe(_, _ string, _ func(any)) func() {
	b.subCount.Add(1)
	var once sync.Once
	return func() {
		once.Do(func() {
			b.unsubCount.Add(1)
		})
	}
}

// TestRunSysctlPluginInertOnStage1Abort verifies that runSysctlPlugin attaches
// zero EventBus subscriptions and launches zero issuequeue goroutines on Stage
// 1 abort, and attaches all 10 subscriptions once across Stage 2 redelivery and
// unsubscribes all 10 cleanly on shutdown.
//
// VALIDATES: AC-1, AC-2 -- Stage 1 abort (internal bridged and external pipe)
// returns 1 with zero EventBus subscriptions and zero leaked goroutines;
// normal startup attaches all 10 subscriptions once, stays idempotent on
// post-Stage-5 configure redelivery, and unsubscribes all 10 and stops its
// issuequeue on clean shutdown.
// PREVENTS: Pre-Stage-1 EventBus subscriptions and straight-line unsubscribes
// leaked when p.Run returns an error.
func TestRunSysctlPluginInertOnStage1Abort(t *testing.T) {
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
			bus := &countingSysctlBus{}
			origBackend := newSysctlBackend
			origBus := getEventBusRef()
			newSysctlBackend = func() backend { return newFakeBackend() }
			setEventBusRef(bus)
			t.Cleanup(func() {
				newSysctlBackend = origBackend
				setEventBusRef(origBus)
			})

			baseline := runtime.NumGoroutine()
			exitCode := driveSysctlStage1Abort(t, internal)
			if exitCode != 1 {
				t.Fatalf("runSysctlPlugin(%s) exit code = %d, want 1", mode, exitCode)
			}
			if got := bus.subCount.Load(); got != 0 {
				t.Errorf("EventBus Subscribe called %d time(s) on Stage 1 abort, want 0", got)
			}
			if got := bus.unsubCount.Load(); got != 0 {
				t.Errorf("EventBus unsubscribe called %d time(s) on Stage 1 abort, want 0", got)
			}
			if leaked := waitSysctlGoroutines(baseline, inertnessGoroutineWait); leaked > 0 {
				t.Errorf("Stage 1 abort leaked %d goroutine(s) (baseline=%d, after=%d)", leaked, baseline, baseline+leaked)
			}
		})
	}

	t.Run("normal startup and Stage 2 redelivery subscribe once", func(t *testing.T) {
		bus := &countingSysctlBus{}
		origBackend := newSysctlBackend
		origBus := getEventBusRef()
		newSysctlBackend = func() backend { return newFakeBackend() }
		setEventBusRef(bus)
		t.Cleanup(func() {
			newSysctlBackend = origBackend
			setEventBusRef(origBus)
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
			exitCh <- runSysctlPlugin(rpc.NewBridgedConn(clientConn, bridge))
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
			PluginName:      "sysctl",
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

		if got := bus.subCount.Load(); got != inertnessSysctlSubCount {
			t.Errorf("EventBus Subscribe called %d time(s) after startup, want %d", got, inertnessSysctlSubCount)
		}

		// Redeliver configure inside the runtime loop and verify no duplicate
		// EventBus subscriptions or issuequeue workers are started.
		cfgRaw, err := json.Marshal(cfgInput)
		if err != nil {
			t.Fatalf("marshal configure input: %v", err)
		}
		if _, err := bridge.SendCallback(ctx, inertnessConfigureMethod, cfgRaw); err != nil {
			t.Fatalf("redelivered configure: %v", err)
		}
		if got := bus.subCount.Load(); got != inertnessSysctlSubCount {
			t.Errorf("EventBus Subscribe called %d time(s) after redelivery, want %d", got, inertnessSysctlSubCount)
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
			t.Fatalf("sysctl plugin did not exit on clean shutdown: %v", ctx.Err())
		}
		wg.Wait()

		if got := bus.unsubCount.Load(); got != inertnessSysctlSubCount {
			t.Errorf("EventBus unsubscribed %d time(s) on shutdown, want %d", got, inertnessSysctlSubCount)
		}
		if leaked := waitSysctlGoroutines(baseline, inertnessGoroutineWait); leaked > 0 {
			t.Errorf("clean shutdown leaked %d goroutine(s) (baseline=%d, after=%d)", leaked, baseline, baseline+leaked)
		}
	})
}

func driveSysctlStage1Abort(t *testing.T, internal bool) int {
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
		exitCh <- runSysctlPlugin(runnerConn)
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
		t.Fatal("runSysctlPlugin timed out on Stage 1 abort")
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

func waitSysctlGoroutines(baseline int, wait time.Duration) int {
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
