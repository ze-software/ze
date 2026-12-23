// Design: docs/architecture/api/process-protocol.md -- Stage 1 abort inertness for traffic
// Related: register.go -- runEngine lifecycle and ownsBackend-guarded CloseBackend

package traffic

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
)

const (
	inertnessStage1Timeout    = 5 * time.Second
	inertnessGoroutineWait    = 500 * time.Millisecond
	inertnessGoroutinePoll    = 5 * time.Millisecond
	inertnessConfigureMethod  = "ze-plugin-callback:configure"
	inertnessShareRegMethod   = "ze-plugin-callback:share-registry"
	inertnessDeclareCapMethod = "ze-plugin-engine:declare-capabilities"
	inertnessReadyMethod      = "ze-plugin-engine:ready"
	inertnessTrafficBackend   = "test-traffic-inertness"
	inertnessTrafficCfgJSON   = `{"traffic":{"control":{"backend":"test-traffic-inertness"}}}`
)

// countingTrafficBackend counts Apply and Close calls for inertness tests.
type countingTrafficBackend struct {
	applyCount atomic.Int32
	closeCount atomic.Int32
}

func (b *countingTrafficBackend) Apply(context.Context, map[string]InterfaceQoS) error {
	b.applyCount.Add(1)
	return nil
}

func (*countingTrafficBackend) ListQdiscs(string) (InterfaceQoS, error) {
	return InterfaceQoS{}, nil
}

func (b *countingTrafficBackend) Close() error {
	b.closeCount.Add(1)
	return nil
}

// TestRunTrafficEngineInertOnStage1Abort verifies that traffic's runEngine
// preserves a pre-existing active traffic backend on Stage 1 abort and on idle
// startups with no traffic/control section, while closing an owned backend on
// clean shutdown after Stage 2 configure and redelivery.
//
// VALIDATES: AC-1, AC-2 -- Stage 1 abort (internal bridged and external pipe)
// returns 1 without closing a sentinel active backend and leaks zero
// goroutines; idle startup with no traffic section preserves the sentinel
// backend; startup with a traffic/control section loads the backend, handles
// post-Stage-5 configure redelivery, and closes the backend on clean shutdown.
// PREVENTS: Unconditional defer CloseBackend() closing and restoring root
// qdiscs of a live traffic backend when a second runner aborts at Stage 1.
func TestRunTrafficEngineInertOnStage1Abort(t *testing.T) {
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
			t.Cleanup(ResetBackendsForTest())

			sentinel := &countingTrafficBackend{}
			if err := RegisterBackend("sentinel", func() (Backend, error) { return sentinel, nil }); err != nil {
				t.Fatalf("register sentinel backend: %v", err)
			}
			if err := LoadBackend("sentinel"); err != nil {
				t.Fatalf("load sentinel backend: %v", err)
			}

			baseline := runtime.NumGoroutine()
			exitCode := driveTrafficStage1Abort(t, internal)
			if exitCode != 1 {
				t.Fatalf("runEngine(%s) exit code = %d, want 1", mode, exitCode)
			}
			if got := sentinel.closeCount.Load(); got != 0 {
				t.Errorf("sentinel Close() called %d time(s) on Stage 1 abort, want 0", got)
			}
			if got := GetBackend(); got != sentinel {
				t.Errorf("GetBackend() = %v after Stage 1 abort, want sentinel %p", got, sentinel)
			}
			if leaked := waitTrafficGoroutines(baseline, inertnessGoroutineWait); leaked > 0 {
				t.Errorf("Stage 1 abort leaked %d goroutine(s) (baseline=%d, after=%d)", leaked, baseline, baseline+leaked)
			}
		})
	}

	t.Run("idle startup without traffic section preserves sentinel backend", func(t *testing.T) {
		t.Cleanup(ResetBackendsForTest())

		sentinel := &countingTrafficBackend{}
		if err := RegisterBackend("sentinel", func() (Backend, error) { return sentinel, nil }); err != nil {
			t.Fatalf("register sentinel backend: %v", err)
		}
		if err := LoadBackend("sentinel"); err != nil {
			t.Fatalf("load sentinel backend: %v", err)
		}

		baseline := runtime.NumGoroutine()
		exitCode := driveTrafficNormalLifecycle(t, &rpc.ConfigureInput{}, nil)
		if exitCode != 0 {
			t.Fatalf("idle startup exit code = %d, want 0", exitCode)
		}
		if got := sentinel.closeCount.Load(); got != 0 {
			t.Errorf("sentinel Close() called %d time(s) on idle startup, want 0", got)
		}
		if got := GetBackend(); got != sentinel {
			t.Errorf("GetBackend() = %v after idle startup, want sentinel %p", got, sentinel)
		}
		if leaked := waitTrafficGoroutines(baseline, inertnessGoroutineWait); leaked > 0 {
			t.Errorf("idle startup leaked %d goroutine(s) (baseline=%d, after=%d)", leaked, baseline, baseline+leaked)
		}
	})

	t.Run("normal startup and Stage 2 redelivery close owned backend on shutdown", func(t *testing.T) {
		t.Cleanup(ResetBackendsForTest())

		var created []*countingTrafficBackend
		var createdMu sync.Mutex
		if err := RegisterBackend(inertnessTrafficBackend, func() (Backend, error) {
			b := &countingTrafficBackend{}
			createdMu.Lock()
			created = append(created, b)
			createdMu.Unlock()
			return b, nil
		}); err != nil {
			t.Fatalf("register backend: %v", err)
		}

		cfgInput := &rpc.ConfigureInput{
			Sections: []rpc.ConfigSection{{Root: configRootTraffic, Data: inertnessTrafficCfgJSON}},
		}
		baseline := runtime.NumGoroutine()
		exitCode := driveTrafficNormalLifecycle(t, cfgInput, cfgInput)
		if exitCode != 0 {
			t.Fatalf("normal startup exit code = %d, want 0", exitCode)
		}

		if got := GetBackend(); got != nil {
			t.Errorf("GetBackend() = %v after clean shutdown, want nil", got)
		}
		createdMu.Lock()
		instances := append([]*countingTrafficBackend(nil), created...)
		createdMu.Unlock()
		if len(instances) == 0 {
			t.Fatal("expected at least one backend instance to be loaded")
		}
		var totalApply, totalClose int32
		for _, inst := range instances {
			totalApply += inst.applyCount.Load()
			totalClose += inst.closeCount.Load()
		}
		if totalApply != 2 {
			t.Errorf("Apply called %d time(s) across initial + redelivered configure, want 2", totalApply)
		}
		if int(totalClose) != len(instances) {
			t.Errorf("Close called %d time(s) across %d loaded instance(s), want %d", totalClose, len(instances), len(instances))
		}
		if leaked := waitTrafficGoroutines(baseline, inertnessGoroutineWait); leaked > 0 {
			t.Errorf("clean shutdown leaked %d goroutine(s) (baseline=%d, after=%d)", leaked, baseline, baseline+leaked)
		}
	})
}

func driveTrafficNormalLifecycle(t *testing.T, initialCfg, redeliverCfg *rpc.ConfigureInput) int {
	t.Helper()
	return driveTrafficLifecycle(t, initialCfg, func(ctx context.Context, bridge *rpc.DirectBridge) {
		if redeliverCfg == nil {
			return
		}
		cfgRaw, err := json.Marshal(redeliverCfg)
		if err != nil {
			t.Fatalf("marshal redeliver configure: %v", err)
		}
		if _, err := bridge.SendCallback(ctx, inertnessConfigureMethod, cfgRaw); err != nil {
			t.Fatalf("redelivered configure: %v", err)
		}
	})
}

// driveTrafficLifecycle starts a traffic engine with initialCfg, runs during
// once the engine is ready, and stops it cleanly. It returns the exit code.
func driveTrafficLifecycle(t *testing.T, initialCfg *rpc.ConfigureInput, during func(context.Context, *rpc.DirectBridge)) int {
	t.Helper()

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
		PluginName:      "traffic",
	}); err != nil {
		t.Fatalf("send stage 1 result: %v", err)
	}

	if _, err := mux.CallRPC(ctx, inertnessConfigureMethod, initialCfg); err != nil {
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

	during(ctx, bridge)

	bridge.CloseCallbacks()
	_ = mux.Close()        //nolint:errcheck // trigger clean shutdown
	_ = hostConn.Close()   //nolint:errcheck // trigger clean shutdown
	_ = clientConn.Close() //nolint:errcheck // trigger clean shutdown
	select {
	case code := <-exitCh:
		wg.Wait()
		return code
	case <-ctx.Done():
		t.Fatalf("traffic engine did not exit on clean shutdown: %v", ctx.Err())
		return -1
	}
}

func driveTrafficStage1Abort(t *testing.T, internal bool) int {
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
		t.Fatal("traffic runEngine timed out on Stage 1 abort")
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

func waitTrafficGoroutines(baseline int, wait time.Duration) int {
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
