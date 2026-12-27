// Design: docs/architecture/api/process-protocol.md -- Stage 1 abort inertness for IKE engine
// Related: register.go -- runEngine lifecycle, guarded Stage 2 init, and ownership-checked teardown

package engine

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

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/slogutil"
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

var inertnessBackendSeq atomic.Uint64

// countingIKEDP wraps bypassDP to observe dataplane Close calls.
type countingIKEDP struct {
	*bypassDP
	closeCount atomic.Int32
}

func (d *countingIKEDP) Close() error {
	d.closeCount.Add(1)
	return d.bypassDP.Close()
}

// countingIKEBus records EventBus subscribe and unsubscribe counts for IKE
// engine lifecycle tests.
type countingIKEBus struct {
	subCount   atomic.Int32
	unsubCount atomic.Int32
}

var _ ze.EventBus = (*countingIKEBus)(nil)

func (*countingIKEBus) Emit(_, _ string, _ any) (int, error) { return 0, nil }

func (b *countingIKEBus) Subscribe(_, _ string, _ func(any)) func() {
	b.subCount.Add(1)
	var once sync.Once
	return func() {
		once.Do(func() {
			b.unsubCount.Add(1)
		})
	}
}

// TestRunIKEEngineInertOnStage1Abort verifies that runEngine neither loads nor
// closes the IPsec dataplane, mutates no process globals, attaches no EventBus
// subscriptions, and leaks no address/metrics/issuequeue goroutines on Stage 1
// abort, while normal startup initializes once across Stage 2 redelivery and
// tears down cleanly on exit.
//
// VALIDATES: AC-1, AC-2 -- Stage 1 abort (internal bridged and external pipe)
// returns 1 with sentinel dataplane, activeTablePtr, activePeersMap,
// reEstablishFn, and ikeIssueQueue preserved, zero EventBus subscriptions, and
// zero leaked goroutines; normal startup initializes once, stays idempotent on
// post-Stage-5 configure redelivery, and unwinds cleanly on shutdown.
// PREVENTS: Pre-Stage-1 dataplane.Load, unconditional dataplane.CloseBackend,
// global clobbering, and leaked address-worker / metrics / issuequeue workers.
func TestRunIKEEngineInertOnStage1Abort(t *testing.T) {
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
			var loadCount atomic.Int32
			configuredDP := &countingIKEDP{bypassDP: &bypassDP{}}
			configuredName := "test-ike-inertness-cfg-" + strconv.FormatUint(inertnessBackendSeq.Add(1), 10)
			if err := dataplane.Register(configuredName, func() (dataplane.Dataplane, error) {
				loadCount.Add(1)
				return configuredDP, nil
			}); err != nil {
				t.Fatalf("register configured dataplane: %v", err)
			}

			sentinelDP := &countingIKEDP{bypassDP: &bypassDP{}}
			sentinelName := "test-ike-inertness-sentinel-" + strconv.FormatUint(inertnessBackendSeq.Add(1), 10)
			if err := dataplane.Register(sentinelName, func() (dataplane.Dataplane, error) {
				return sentinelDP, nil
			}); err != nil {
				t.Fatalf("register sentinel dataplane: %v", err)
			}
			if err := dataplane.Load(sentinelName); err != nil {
				t.Fatalf("load sentinel dataplane: %v", err)
			}

			sentinelTable := NewSATable()
			sentinelPeers := map[string]*PeerSession{"sentinel-peer": {peerName: "sentinel-peer"}}
			sentinelReEst := func() {}
			sentinelQueue := new(issuequeue.Queue)
			bus := &countingIKEBus{}

			origName := ikeDataplaneFn
			origLog := loggerPtr.Load()
			origBus := getEventBus()
			origTable := activeTablePtr.Swap(sentinelTable)
			origReEst := reEstablishFn.Swap(&sentinelReEst)
			origQueue := ikeIssueQueue.Swap(sentinelQueue)
			peersMu.RLock()
			origPeers := activePeersMap
			origOwner := activePeersOwner
			peersMu.RUnlock()

			ikeDataplaneFn = func() string { return configuredName }
			setLogger(slogutil.DiscardLogger())
			setEventBus(bus)
			setActivePeers(sentinelPeers)

			t.Cleanup(func() {
				ikeDataplaneFn = origName
				loggerPtr.Store(origLog)
				setEventBus(origBus)
				activeTablePtr.Store(origTable)
				reEstablishFn.Store(origReEst)
				ikeIssueQueue.Store(origQueue)
				setActivePeersFor(origOwner, origPeers)
				_ = dataplane.CloseBackend() //nolint:errcheck // best-effort test cleanup
			})

			baseline := runtime.NumGoroutine()
			exitCode := driveIKEStage1Abort(t, internal)
			if exitCode != 1 {
				t.Fatalf("runEngine(%s) exit code = %d, want 1", mode, exitCode)
			}

			if got := loadCount.Load(); got != 0 {
				t.Errorf("dataplane.Load called %d time(s) on Stage 1 abort, want 0", got)
			}
			if got := sentinelDP.closeCount.Load(); got != 0 {
				t.Errorf("sentinel dataplane closed %d time(s) on Stage 1 abort, want 0", got)
			}
			if got := dataplane.Get(); got != sentinelDP {
				t.Errorf("dataplane.Get() = %v after Stage 1 abort, want sentinel %p", got, sentinelDP)
			}
			if got := activeTablePtr.Load(); got != sentinelTable {
				t.Errorf("activeTablePtr = %p after Stage 1 abort, want sentinel %p", got, sentinelTable)
			}
			peersMu.RLock()
			_, hasSentinelPeer := activePeersMap["sentinel-peer"]
			peersMu.RUnlock()
			if !hasSentinelPeer {
				t.Error("sentinel activePeersMap entry was overwritten or cleared on Stage 1 abort")
			}
			if got := reEstablishFn.Load(); got != &sentinelReEst {
				t.Errorf("reEstablishFn = %p after Stage 1 abort, want sentinel %p", got, &sentinelReEst)
			}
			if got := ikeIssueQueue.Load(); got != sentinelQueue {
				t.Errorf("ikeIssueQueue = %p after Stage 1 abort, want sentinel %p", got, sentinelQueue)
			}
			if got := bus.subCount.Load(); got != 0 {
				t.Errorf("EventBus Subscribe called %d time(s) on Stage 1 abort, want 0", got)
			}
			if leaked := waitIKEGoroutines(baseline, inertnessGoroutineWait); leaked > 0 {
				t.Errorf("Stage 1 abort leaked %d goroutine(s) (baseline=%d, after=%d)", leaked, baseline, baseline+leaked)
			}
		})
	}

	t.Run("normal startup and Stage 2 redelivery initialize once", func(t *testing.T) {
		var loadCount atomic.Int32
		dp := &countingIKEDP{bypassDP: &bypassDP{}}
		dpName := "test-ike-inertness-normal-" + strconv.FormatUint(inertnessBackendSeq.Add(1), 10)
		if err := dataplane.Register(dpName, func() (dataplane.Dataplane, error) {
			loadCount.Add(1)
			return dp, nil
		}); err != nil {
			t.Fatalf("register normal dataplane: %v", err)
		}

		bus := &countingIKEBus{}
		origName := ikeDataplaneFn
		origLog := loggerPtr.Load()
		origBus := getEventBus()
		origTable := activeTablePtr.Swap(nil)
		origReEst := reEstablishFn.Swap(nil)
		origQueue := ikeIssueQueue.Swap(nil)
		peersMu.RLock()
		origPeers := activePeersMap
		origOwner := activePeersOwner
		peersMu.RUnlock()

		ikeDataplaneFn = func() string { return dpName }
		setLogger(slogutil.DiscardLogger())
		setEventBus(bus)
		setActivePeers(nil)

		t.Cleanup(func() {
			ikeDataplaneFn = origName
			loggerPtr.Store(origLog)
			setEventBus(origBus)
			activeTablePtr.Store(origTable)
			reEstablishFn.Store(origReEst)
			ikeIssueQueue.Store(origQueue)
			setActivePeersFor(origOwner, origPeers)
			_ = dataplane.CloseBackend() //nolint:errcheck // best-effort test cleanup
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
			PluginName:      "ike",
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

		if got := loadCount.Load(); got != 1 {
			t.Errorf("dataplane.Load called %d time(s) after startup, want 1", got)
		}
		if activeTablePtr.Load() == nil {
			t.Error("activeTablePtr is nil after startup")
		}
		if ActivePeers() == nil {
			t.Error("ActivePeers() is nil after startup")
		}
		if reEstablishFn.Load() == nil {
			t.Error("reEstablishFn is nil after startup")
		}
		if ikeIssueQueue.Load() == nil {
			t.Error("ikeIssueQueue is nil after startup")
		}
		subsAfterStartup := bus.subCount.Load()
		if subsAfterStartup == 0 {
			t.Error("expected address worker to subscribe to EventBus on startup")
		}

		// Redeliver configure inside the runtime loop and verify one-time init
		// does not reload the dataplane or duplicate subscriptions/workers.
		cfgRaw, err := json.Marshal(cfgInput)
		if err != nil {
			t.Fatalf("marshal configure input: %v", err)
		}
		if _, err := bridge.SendCallback(ctx, inertnessConfigureMethod, cfgRaw); err != nil {
			t.Fatalf("redelivered configure: %v", err)
		}
		if got := loadCount.Load(); got != 1 {
			t.Errorf("dataplane.Load called %d time(s) after redelivery, want 1", got)
		}
		if got := bus.subCount.Load(); got != subsAfterStartup {
			t.Errorf("EventBus Subscribe count = %d after redelivery, want %d", got, subsAfterStartup)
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
			t.Fatalf("ike engine did not exit on clean shutdown: %v", ctx.Err())
		}
		wg.Wait()

		if got := dp.closeCount.Load(); got != 1 {
			t.Errorf("dataplane Close called %d time(s) on shutdown, want 1", got)
		}
		if got := activeTablePtr.Load(); got != nil {
			t.Errorf("activeTablePtr = %p after shutdown, want nil", got)
		}
		if got := ActivePeers(); got != nil {
			t.Errorf("ActivePeers() = %v after shutdown, want nil", got)
		}
		if got := reEstablishFn.Load(); got != nil {
			t.Errorf("reEstablishFn = %p after shutdown, want nil", got)
		}
		if got := ikeIssueQueue.Load(); got != nil {
			t.Errorf("ikeIssueQueue = %p after shutdown, want nil", got)
		}
		if got := bus.unsubCount.Load(); got != subsAfterStartup {
			t.Errorf("EventBus unsubscribed %d time(s) on shutdown, want %d", got, subsAfterStartup)
		}
		if leaked := waitIKEGoroutines(baseline, inertnessGoroutineWait); leaked > 0 {
			t.Errorf("clean shutdown leaked %d goroutine(s) (baseline=%d, after=%d)", leaked, baseline, baseline+leaked)
		}
	})
}

func driveIKEStage1Abort(t *testing.T, internal bool) int {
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
		t.Fatal("ike runEngine timed out on Stage 1 abort")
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

func waitIKEGoroutines(baseline int, wait time.Duration) int {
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
