// Design: docs/architecture/api/process-protocol.md -- Stage 1 abort inertness for interface engine
// Related: register.go -- runEngine lifecycle, guarded Stage 2 workers, and deferred teardown

package iface

import (
	"context"
	"encoding/json"
	"net"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/dnssource"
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

var inertnessIfaceBackendSeq atomic.Uint64

// countingIfaceBackend wraps fakeBackend to observe Close calls.
type countingIfaceBackend struct {
	*fakeBackend
	closeCount atomic.Int32
}

func (b *countingIfaceBackend) Close() error {
	b.closeCount.Add(1)
	return b.fakeBackend.Close()
}

// countingIfaceBus records EventBus subscribe and unsubscribe counts for
// interface engine lifecycle tests.
type countingIfaceBus struct {
	subCount   atomic.Int32
	unsubCount atomic.Int32
}

var _ ze.EventBus = (*countingIfaceBus)(nil)

func (*countingIfaceBus) Emit(_, _ string, _ any) (int, error) { return 0, nil }

func (b *countingIfaceBus) Subscribe(_, _ string, _ func(any)) func() {
	b.subCount.Add(1)
	var once sync.Once
	return func() {
		once.Do(func() {
			b.unsubCount.Add(1)
		})
	}
}

// TestRunIfaceEngineInertOnStage1Abort verifies that iface's runEngine leaks
// zero goroutines, zero SubscribeCollectNotify handles, and zero EventBus
// subscriptions on Stage 1 abort while preserving sentinel globals and active
// backend, and that normal startup + Stage 2 redelivery initializes workers
// and subscriptions once and tears down cleanly on exit.
//
// VALIDATES: AC-1, AC-2 -- Stage 1 abort (internal bridged and external pipe)
// returns 1 with sentinel globalTracker, globalPPPoEClients, raLearned,
// addressOwnerTrigger, deviceOwnerTrigger, and active backend intact, zero
// SubscribeCollectNotify calls, zero EventBus subscriptions, and zero leaked
// goroutines; normal startup initializes workers/subscriptions once across
// post-Stage-5 configure redelivery and cleans up all goroutines,
// subscriptions, globals, and backend on shutdown.
// PREVENTS: Pre-Stage-1 launch of 7 workers, global overwrites, collect
// subscription leaks, and straight-line teardown skipped on p.Run error.
func TestRunIfaceEngineInertOnStage1Abort(t *testing.T) {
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
			sentinelBackend := &countingIfaceBackend{fakeBackend: &fakeBackend{ifaces: map[string]fakeIface{}}}
			sentinelName := "test-iface-inertness-sentinel-" + strconv.FormatUint(inertnessIfaceBackendSeq.Add(1), 10)
			if err := RegisterBackend(sentinelName, func() (Backend, error) { return sentinelBackend, nil }); err != nil {
				t.Fatalf("register sentinel backend: %v", err)
			}
			if err := LoadBackend(sentinelName); err != nil {
				t.Fatalf("load sentinel backend: %v", err)
			}

			sentinelTracker := newRateTracker()
			sentinelPPPoE := &pppoeClientSet{mu: new(sync.Mutex), active: map[string]*PPPoEClient{}}
			sentinelRA := &dnssource.Follower{}
			var addrTriggerHits atomic.Int32
			var devTriggerHits atomic.Int32
			bus := &countingIfaceBus{}

			origTracker := globalTracker.Swap(sentinelTracker)
			origPPPoE := globalPPPoEClients.Swap(sentinelPPPoE)
			origRA := raLearned.Swap(sentinelRA)
			origBus := GetEventBus()
			addressOwnerMu.Lock()
			origAddrTrigger := addressOwnerTrigger
			addressOwnerTrigger = func() { addrTriggerHits.Add(1) }
			addressOwnerMu.Unlock()
			deviceOwnerMu.Lock()
			origDevTrigger := deviceOwnerTrigger
			deviceOwnerTrigger = func() { devTriggerHits.Add(1) }
			deviceOwnerMu.Unlock()
			SetEventBus(bus)

			t.Cleanup(func() {
				globalTracker.Store(origTracker)
				globalPPPoEClients.Store(origPPPoE)
				raLearned.Store(origRA)
				SetEventBus(origBus)
				setAddressOwnerReconcileTrigger(origAddrTrigger)
				setDeviceOwnerReconcileTrigger(origDevTrigger)
				_ = CloseBackend() //nolint:errcheck // best-effort test cleanup
			})

			probeBefore := SubscribeCollectNotify(func([]InterfaceInfo) {})
			UnsubscribeCollectNotify(probeBefore)

			baseline := runtime.NumGoroutine()
			exitCode := driveIfaceStage1Abort(t, internal)
			if exitCode != 1 {
				t.Fatalf("runEngine(%s) exit code = %d, want 1", mode, exitCode)
			}

			if got := globalTracker.Load(); got != sentinelTracker {
				t.Errorf("globalTracker = %p after Stage 1 abort, want sentinel %p", got, sentinelTracker)
			}
			if got := globalPPPoEClients.Load(); got != sentinelPPPoE {
				t.Errorf("globalPPPoEClients = %p after Stage 1 abort, want sentinel %p", got, sentinelPPPoE)
			}
			if got := raLearned.Load(); got != sentinelRA {
				t.Errorf("raLearned = %p after Stage 1 abort, want sentinel %p", got, sentinelRA)
			}
			addressOwnerMu.Lock()
			gotAddrTrigger := addressOwnerTrigger
			addressOwnerMu.Unlock()
			if gotAddrTrigger != nil {
				gotAddrTrigger()
			}
			if got := addrTriggerHits.Load(); got != 1 {
				t.Errorf("sentinel addressOwnerTrigger hits = %d after Stage 1 abort, want 1", got)
			}
			deviceOwnerMu.Lock()
			gotDevTrigger := deviceOwnerTrigger
			deviceOwnerMu.Unlock()
			if gotDevTrigger != nil {
				gotDevTrigger()
			}
			if got := devTriggerHits.Load(); got != 1 {
				t.Errorf("sentinel deviceOwnerTrigger hits = %d after Stage 1 abort, want 1", got)
			}
			if got := sentinelBackend.closeCount.Load(); got != 0 {
				t.Errorf("sentinel backend Close() called %d time(s) on Stage 1 abort, want 0", got)
			}
			if got := GetBackend(); got != sentinelBackend {
				t.Errorf("GetBackend() = %v after Stage 1 abort, want sentinel %p", got, sentinelBackend)
			}
			if got := bus.subCount.Load(); got != 0 {
				t.Errorf("EventBus Subscribe called %d time(s) on Stage 1 abort, want 0", got)
			}
			probeAfter := SubscribeCollectNotify(func([]InterfaceInfo) {})
			UnsubscribeCollectNotify(probeAfter)
			if probeAfter != probeBefore+1 {
				t.Errorf("SubscribeCollectNotify called %d time(s) during Stage 1 abort, want 0", probeAfter-probeBefore-1)
			}
			if leaked := waitIfaceGoroutines(baseline, inertnessGoroutineWait); leaked > 0 {
				t.Errorf("Stage 1 abort leaked %d goroutine(s) (baseline=%d, after=%d)", leaked, baseline, baseline+leaked)
			}
		})
	}

	t.Run("normal startup and Stage 2 redelivery initialize once", func(t *testing.T) {
		var created []*countingIfaceBackend
		var createdMu sync.Mutex
		backendName := "test-iface-inertness-normal-" + strconv.FormatUint(inertnessIfaceBackendSeq.Add(1), 10)
		if err := RegisterBackend(backendName, func() (Backend, error) {
			b := &countingIfaceBackend{fakeBackend: &fakeBackend{ifaces: map[string]fakeIface{}}}
			createdMu.Lock()
			created = append(created, b)
			createdMu.Unlock()
			return b, nil
		}); err != nil {
			t.Fatalf("register normal backend: %v", err)
		}

		bus := &countingIfaceBus{}
		origTracker := globalTracker.Swap(nil)
		origPPPoE := globalPPPoEClients.Swap(nil)
		origRA := raLearned.Swap(nil)
		origBus := GetEventBus()
		addressOwnerMu.Lock()
		origAddrTrigger := addressOwnerTrigger
		addressOwnerMu.Unlock()
		deviceOwnerMu.Lock()
		origDevTrigger := deviceOwnerTrigger
		deviceOwnerMu.Unlock()
		globalResolver.mu.Lock()
		origResolverBound := globalResolver.bound
		origResolverUnsub := globalResolver.unsub
		globalResolver.bound = true
		globalResolver.unsub = nil
		globalResolver.mu.Unlock()
		SetEventBus(bus)

		t.Cleanup(func() {
			globalTracker.Store(origTracker)
			globalPPPoEClients.Store(origPPPoE)
			raLearned.Store(origRA)
			SetEventBus(origBus)
			setAddressOwnerReconcileTrigger(origAddrTrigger)
			setDeviceOwnerReconcileTrigger(origDevTrigger)
			globalResolver.mu.Lock()
			globalResolver.bound = origResolverBound
			globalResolver.unsub = origResolverUnsub
			globalResolver.mu.Unlock()
			_ = CloseBackend() //nolint:errcheck // best-effort test cleanup
		})

		probeBefore := SubscribeCollectNotify(func([]InterfaceInfo) {})
		UnsubscribeCollectNotify(probeBefore)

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
			exitCh <- runEngine(rpc.NewBridgedConn(clientConn, bridge))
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
			PluginName:      componentNameInterface,
		}); err != nil {
			t.Fatalf("send stage 1 result: %v", err)
		}

		cfgInput := &rpc.ConfigureInput{
			Sections: []rpc.ConfigSection{{
				Root: configRootInterface,
				Data: `{"interface":{"backend":"` + backendName + `"}}`,
			}},
		}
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

		if globalTracker.Load() == nil {
			t.Error("globalTracker is nil after startup")
		}
		if raLearned.Load() == nil {
			t.Error("raLearned is nil after startup")
		}
		subsAfterFirst := bus.subCount.Load()
		if subsAfterFirst == 0 {
			t.Error("expected EventBus subscriptions after startup")
		}

		// Redeliver configure inside the runtime loop and verify workers,
		// EventBus subscriptions, and SubscribeCollectNotify stay singletons.
		cfgRaw, err := json.Marshal(cfgInput)
		if err != nil {
			t.Fatalf("marshal configure input: %v", err)
		}
		if _, err := bridge.SendCallback(ctx, inertnessConfigureMethod, cfgRaw); err != nil {
			t.Fatalf("redelivered configure: %v", err)
		}
		if got := bus.subCount.Load(); got != subsAfterFirst {
			t.Errorf("EventBus Subscribe count = %d after redelivery, want %d", got, subsAfterFirst)
		}
		probeDuring := SubscribeCollectNotify(func([]InterfaceInfo) {})
		UnsubscribeCollectNotify(probeDuring)
		if got := probeDuring - probeBefore - 1; got != 1 {
			t.Errorf("SubscribeCollectNotify called %d time(s) across startup + redelivery, want 1", got)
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
			t.Fatalf("interface engine did not exit on clean shutdown: %v", ctx.Err())
		}
		wg.Wait()

		if got := bus.unsubCount.Load(); got != subsAfterFirst {
			t.Errorf("EventBus unsubscribed %d time(s) on shutdown, want %d", got, subsAfterFirst)
		}
		if got := globalTracker.Load(); got != nil {
			t.Errorf("globalTracker = %p after shutdown, want nil", got)
		}
		if got := raLearned.Load(); got != nil {
			t.Errorf("raLearned = %p after shutdown, want nil", got)
		}
		if got := GetBackend(); got != nil {
			t.Errorf("GetBackend() = %v after shutdown, want nil", got)
		}
		createdMu.Lock()
		instances := append([]*countingIfaceBackend(nil), created...)
		createdMu.Unlock()
		var totalClose int32
		for _, inst := range instances {
			totalClose += inst.closeCount.Load()
		}
		if int(totalClose) != len(instances) {
			t.Errorf("Close called %d time(s) across %d backend instance(s), want %d", totalClose, len(instances), len(instances))
		}
		if leaked := waitIfaceGoroutines(baseline, inertnessGoroutineWait); leaked > 0 {
			t.Errorf("clean shutdown leaked %d goroutine(s) (baseline=%d, after=%d)", leaked, baseline, baseline+leaked)
		}
	})
}

func driveIfaceStage1Abort(t *testing.T, internal bool) int {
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
		t.Fatal("interface runEngine timed out on Stage 1 abort")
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

func waitIfaceGoroutines(baseline int, wait time.Duration) int {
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
