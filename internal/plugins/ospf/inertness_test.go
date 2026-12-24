// Design: docs/architecture/api/process-protocol.md -- Stage 1 abort inertness for OSPF
// Related: register.go -- runOSPFEngine lazy Stage 2 initialization and CAS teardown

package ospf

import (
	"context"
	"encoding/json"
	"net"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	configredist "github.com/ze-software/ze/internal/component/config/redistribute"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/metrics"
	ospfredistribute "github.com/ze-software/ze/internal/plugins/ospf/redistribute"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	inertStage1Timeout  = 5 * time.Second
	inertGoroutineWait  = 500 * time.Millisecond
	inertGoroutinePoll  = 5 * time.Millisecond
	inertCallbackConfig = "ze-plugin-callback:configure"
	inertCallbackReg    = "ze-plugin-callback:share-registry"
)

// spyOSPFMetricsRegistry records metric registrations so Stage 1 abort tests
// can verify ze_ospf_instances and ze_ospf_af_instances are not registered or
// written before Stage 1 completes.
type spyOSPFMetricsRegistry struct {
	mu      sync.Mutex
	metrics []string
}

func (s *spyOSPFMetricsRegistry) record(name string) {
	s.mu.Lock()
	s.metrics = append(s.metrics, name)
	s.mu.Unlock()
}

func (s *spyOSPFMetricsRegistry) names() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.metrics)
}

func (s *spyOSPFMetricsRegistry) Counter(name, help string) metrics.Counter {
	s.record(name)
	return metrics.NopRegistry{}.Counter(name, help)
}

func (s *spyOSPFMetricsRegistry) Gauge(name, help string) metrics.Gauge {
	s.record(name)
	return metrics.NopRegistry{}.Gauge(name, help)
}

func (s *spyOSPFMetricsRegistry) CounterVec(name, help string, labelNames []string) metrics.CounterVec {
	s.record(name)
	return metrics.NopRegistry{}.CounterVec(name, help, labelNames)
}

func (s *spyOSPFMetricsRegistry) GaugeVec(name, help string, labelNames []string) metrics.GaugeVec {
	s.record(name)
	return metrics.NopRegistry{}.GaugeVec(name, help, labelNames)
}

func (s *spyOSPFMetricsRegistry) Histogram(name, help string, buckets []float64) metrics.Histogram {
	s.record(name)
	return metrics.NopRegistry{}.Histogram(name, help, buckets)
}

func (s *spyOSPFMetricsRegistry) HistogramVec(name, help string, buckets []float64, labelNames []string) metrics.HistogramVec {
	s.record(name)
	return metrics.NopRegistry{}.HistogramVec(name, help, buckets, labelNames)
}

// TestRunOSPFInertOnStage1Abort verifies that runOSPFEngine performs zero
// global mutations (issueQueue, routeInstallPtr), registers zero OSPF gauges,
// and leaks zero goroutines when Stage 1 is rejected in both internal bridged
// and external pipe modes, while normal 5-stage startup with Stage 2 configure
// redelivery initializes once and CAS-clears globals on shutdown.
//
// VALIDATES: AC-1, AC-2 -- Stage 1 rejection returns exit code 1 with sentinel
// globals intact, zero metric registrations, and zero leaked goroutines; full
// 5-stage startup with Stage 2 redelivery initializes once and unwinds cleanly.
// PREVENTS: Pre-Stage-1 issuequeue.Start, setRouteInstallClient, wireV4Engine
// (locrib.Default + opaque/SR registration), newInstanceManager gauge writes,
// and newV6EngineSet metric registration on Stage 1 abort.
func TestRunOSPFInertOnStage1Abort(t *testing.T) {
	// Warm up Go's lazy process-wide os/signal.loop goroutine before measuring
	// goroutine baselines in subtests.
	_, cancelWarmup := sdk.SignalContext()
	cancelWarmup()

	for _, bridged := range []bool{true, false} {
		mode := "external"
		if bridged {
			mode = "internal"
		}
		t.Run("stage1-abort-"+mode, func(t *testing.T) {
			prevRoute := routeInstallPtr.Load()
			prevIssues := issueQueue.Load()
			prevMetrics := metricsPtr.Load()
			t.Cleanup(func() {
				routeInstallPtr.Store(prevRoute)
				issueQueue.Store(prevIssues)
				metricsPtr.Store(prevMetrics)
			})

			sentinelRoute := &routeInstallTarget{}
			sentinelIssues := &issuequeue.Queue{}
			routeInstallPtr.Store(sentinelRoute)
			issueQueue.Store(sentinelIssues)

			spy := &spyOSPFMetricsRegistry{}
			var spyIface metrics.Registry = spy
			metricsPtr.Store(&spyIface)

			baseline := runtime.NumGoroutine()
			exitCode := driveOSPFStage1Abort(t, bridged)
			if exitCode != 1 {
				t.Fatalf("runOSPFEngine exit code = %d, want 1", exitCode)
			}
			if got := routeInstallPtr.Load(); got != sentinelRoute {
				t.Fatalf("routeInstallPtr = %p, want sentinel %p preserved", got, sentinelRoute)
			}
			if got := issueQueue.Load(); got != sentinelIssues {
				t.Fatalf("issueQueue = %p, want sentinel %p preserved", got, sentinelIssues)
			}
			if names := spy.names(); len(names) != 0 {
				t.Fatalf("Stage 1 abort registered metrics %v, want none", names)
			}
			if leaked := waitForOSPFGoroutines(baseline, inertGoroutineWait); leaked > 0 {
				t.Fatalf("Stage 1 abort leaked %d goroutine(s) (baseline=%d)", leaked, baseline)
			}
		})
	}

	t.Run("normal-start-redeliver-and-shutdown", func(t *testing.T) {
		prevRoute := routeInstallPtr.Load()
		prevIssues := issueQueue.Load()
		prevMetrics := metricsPtr.Load()
		prevConsumer, hadConsumer := configredist.LookupConsumer(redistTable, ospfredistribute.ConsumerName)
		t.Cleanup(func() {
			routeInstallPtr.Store(prevRoute)
			issueQueue.Store(prevIssues)
			metricsPtr.Store(prevMetrics)
			if hadConsumer {
				configredist.ReregisterConsumer(redistTable, prevConsumer)
			}
		})
		routeInstallPtr.Store(nil)
		issueQueue.Store(nil)
		spy := &spyOSPFMetricsRegistry{}
		var spyIface metrics.Registry = spy
		metricsPtr.Store(&spyIface)

		baseline := runtime.NumGoroutine()
		serverConn, clientConn := net.Pipe()
		bridge := rpc.NewDirectBridge()
		bridge.SetDispatchRPC(runtimeRollbackEngineReply)
		mux := rpc.NewMuxConn(rpc.NewConn(serverConn, serverConn))

		ctx, cancel := context.WithTimeout(context.Background(), inertStage1Timeout)
		defer cancel()

		exitCh := make(chan int, 1)
		var wg sync.WaitGroup
		wg.Go(func() {
			exitCh <- runOSPFEngine(rpc.NewBridgedConn(clientConn, bridge))
		})
		t.Cleanup(func() {
			bridge.CloseCallbacks()
			_ = mux.Close()        //nolint:errcheck // best-effort test cleanup
			_ = serverConn.Close() //nolint:errcheck // best-effort test cleanup
			_ = clientConn.Close() //nolint:errcheck // best-effort test cleanup
			wg.Wait()
		})

		req := waitOSPFRequest(t, ctx, mux)
		if req.Method != rpc.MethodDeclareRegistration {
			t.Fatalf("stage 1 method = %q, want %q", req.Method, rpc.MethodDeclareRegistration)
		}
		if err := mux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}); err != nil {
			t.Fatalf("send stage 1 reply: %v", err)
		}

		cfgInput := &rpc.ConfigureInput{
			Sections: []rpc.ConfigSection{{Root: Namespace, Data: "{}"}},
		}
		if _, err := mux.CallRPC(ctx, inertCallbackConfig, cfgInput); err != nil {
			t.Fatalf("stage 2 configure: %v", err)
		}
		firstQueue := issueQueue.Load()
		firstRoute := routeInstallPtr.Load()
		if firstQueue == nil {
			t.Fatal("issueQueue = nil after Stage 2 configure, want initialized queue")
		}
		if firstRoute == nil {
			t.Fatal("routeInstallPtr = nil after Stage 2 configure, want initialized client")
		}
		if !slices.Contains(spy.names(), "ze_ospf_instances") {
			t.Fatalf("expected ze_ospf_instances metric after Stage 2 configure, got %v", spy.names())
		}

		req = waitOSPFRequest(t, ctx, mux)
		if err := mux.SendResult(ctx, req.ID, struct{}{}); err != nil {
			t.Fatalf("send stage 3 reply: %v", err)
		}
		if _, err := mux.CallRPC(ctx, inertCallbackReg, &rpc.ShareRegistryInput{}); err != nil {
			t.Fatalf("stage 4 share-registry: %v", err)
		}
		req = waitOSPFRequest(t, ctx, mux)
		if err := mux.SendResult(ctx, req.ID, struct{}{}); err != nil {
			t.Fatalf("send stage 5 reply: %v", err)
		}
		if _, err := bridge.SendCallback(ctx, rpc.MethodRuntimeReady, nil); err != nil {
			t.Fatalf("runtime-ready barrier: %v", err)
		}
		if _, err := bridge.SendCallback(ctx, rpc.MethodRoutingActivate, nil); err != nil {
			t.Fatalf("routing-activate: %v", err)
		}

		// Redeliver Stage 2 configure and verify initialization is idempotent.
		rawCfg, err := json.Marshal(cfgInput)
		if err != nil {
			t.Fatalf("marshal configure input: %v", err)
		}
		if _, err := bridge.SendCallback(ctx, inertCallbackConfig, rawCfg); err != nil {
			t.Fatalf("redelivered configure: %v", err)
		}
		if got := issueQueue.Load(); got != firstQueue {
			t.Fatalf("redelivered configure replaced issueQueue (%p -> %p)", firstQueue, got)
		}
		if got := routeInstallPtr.Load(); got != firstRoute {
			t.Fatalf("redelivered configure replaced routeInstallPtr (%p -> %p)", firstRoute, got)
		}

		bridge.CloseCallbacks()
		_ = mux.Close()        //nolint:errcheck // trigger clean plugin shutdown
		_ = serverConn.Close() //nolint:errcheck // trigger clean plugin shutdown
		_ = clientConn.Close() //nolint:errcheck // trigger clean plugin shutdown

		select {
		case code := <-exitCh:
			if code != 0 {
				t.Fatalf("runOSPFEngine clean shutdown exit code = %d, want 0", code)
			}
		case <-ctx.Done():
			t.Fatal("runOSPFEngine did not exit after connection close")
		}
		wg.Wait()

		if got := issueQueue.Load(); got != nil {
			t.Fatalf("issueQueue = %p after clean shutdown, want nil", got)
		}
		if got := routeInstallPtr.Load(); got != nil {
			t.Fatalf("routeInstallPtr = %p after clean shutdown, want nil", got)
		}
		if leaked := waitForOSPFGoroutines(baseline, inertGoroutineWait); leaked > 0 {
			t.Fatalf("clean shutdown after Stage 2 redelivery leaked %d goroutine(s)", leaked)
		}
	})
}

func driveOSPFStage1Abort(t *testing.T, bridged bool) int {
	t.Helper()
	serverConn, clientConn := net.Pipe()
	var bridge *rpc.DirectBridge
	conn := clientConn
	if bridged {
		bridge = rpc.NewDirectBridge()
		conn = rpc.NewBridgedConn(clientConn, bridge)
	}

	var serverWG sync.WaitGroup
	serverWG.Go(func() {
		_ = serverConn.SetDeadline(time.Now().Add(inertStage1Timeout)) //nolint:errcheck // net.Pipe supports deadlines
		line, err := rpc.NewFrameReader(serverConn).Read()
		if err != nil {
			_ = serverConn.Close() //nolint:errcheck // best-effort test cleanup
			return
		}
		id, _, _, parseErr := rpc.ParseLine(line)
		if parseErr == nil {
			frame := rpc.FormatError(id, json.RawMessage(`{"code":"stage1-aborted","message":"rejected"}`))
			_ = rpc.NewFrameWriter(serverConn).Write(frame) //nolint:errcheck // best-effort rejection frame
		}
		_ = serverConn.Close() //nolint:errcheck // close after Stage 1 rejection
	})

	exitCh := make(chan int, 1)
	var runnerWG sync.WaitGroup
	runnerWG.Go(func() {
		exitCh <- runOSPFEngine(conn)
	})

	timer := time.NewTimer(inertStage1Timeout)
	defer timer.Stop()

	var exitCode int
	select {
	case exitCode = <-exitCh:
	case <-timer.C:
		if bridge != nil {
			bridge.CloseCallbacks()
		}
		_ = serverConn.Close() //nolint:errcheck // unblock timed-out runner
		_ = clientConn.Close() //nolint:errcheck // unblock timed-out runner
		t.Fatal("runOSPFEngine did not exit after Stage 1 abort")
	}

	if bridge != nil {
		bridge.CloseCallbacks()
	}
	_ = serverConn.Close() //nolint:errcheck // ensure pipe closed
	_ = clientConn.Close() //nolint:errcheck // ensure pipe closed
	serverWG.Wait()
	runnerWG.Wait()
	return exitCode
}

func waitOSPFRequest(t *testing.T, ctx context.Context, mux *rpc.MuxConn) *rpc.Request {
	t.Helper()
	select {
	case req := <-mux.Requests():
		if req == nil {
			t.Fatal("unexpected EOF waiting for plugin request")
		}
		return req
	case <-ctx.Done():
		t.Fatalf("timed out waiting for plugin request: %v", ctx.Err())
		return nil
	}
}

func waitForOSPFGoroutines(baseline int, wait time.Duration) int {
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
			if cur := runtime.NumGoroutine(); cur > baseline {
				return cur - baseline
			}
			return 0
		case <-ticker.C:
		}
	}
}
