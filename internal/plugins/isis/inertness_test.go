// Design: docs/architecture/api/process-protocol.md -- Stage 1 abort inertness for IS-IS
// Related: register.go -- runISISEngine lazy Stage 2 initialization and CAS teardown

package isis

import (
	"context"
	"encoding/json"
	"net"
	"runtime"
	"sync"
	"testing"
	"time"

	configredist "github.com/ze-software/ze/internal/component/config/redistribute"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	isisredistribute "github.com/ze-software/ze/internal/plugins/isis/redistribute"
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

// TestRunISISInertOnStage1Abort verifies that runISISEngine performs zero
// global mutations (routeInstallPtr, issueQueue) and leaks zero goroutines when
// Stage 1 is rejected in both internal bridged and external pipe modes, while
// normal startup, Stage 2 configure redelivery, and clean shutdown still
// initialize once and CAS-clear both globals.
//
// VALIDATES: AC-1, AC-2 -- Stage 1 rejection returns exit code 1 with sentinel
// routeInstallPtr and issueQueue intact and zero leaked goroutines; full
// 5-stage startup with Stage 2 redelivery publishes and unwinds cleanly.
// PREVENTS: Pre-Stage-1 setRouteInstallClient, issuequeue.Start, and newEngine
// (locrib.Default) side effects on Stage 1 abort.
func TestRunISISInertOnStage1Abort(t *testing.T) {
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
			t.Cleanup(func() {
				routeInstallPtr.Store(prevRoute)
				issueQueue.Store(prevIssues)
			})

			sentinelRoute := &routeInstallTarget{}
			sentinelIssues := &issuequeue.Queue{}
			routeInstallPtr.Store(sentinelRoute)
			issueQueue.Store(sentinelIssues)

			baseline := runtime.NumGoroutine()
			exitCode := driveISISStage1Abort(t, bridged)
			if exitCode != 1 {
				t.Fatalf("runISISEngine exit code = %d, want 1", exitCode)
			}
			if got := routeInstallPtr.Load(); got != sentinelRoute {
				t.Fatalf("routeInstallPtr = %p, want sentinel %p preserved", got, sentinelRoute)
			}
			if got := issueQueue.Load(); got != sentinelIssues {
				t.Fatalf("issueQueue = %p, want sentinel %p preserved", got, sentinelIssues)
			}
			if leaked := waitForISISGoroutines(baseline, inertGoroutineWait); leaked > 0 {
				t.Fatalf("Stage 1 abort leaked %d goroutine(s) (baseline=%d)", leaked, baseline)
			}
		})
	}

	t.Run("normal-start-redeliver-and-shutdown", func(t *testing.T) {
		prevRoute := routeInstallPtr.Load()
		prevIssues := issueQueue.Load()
		prevConsumer, hadConsumer := configredist.LookupConsumer(redistTable, isisredistribute.ConsumerName)
		t.Cleanup(func() {
			routeInstallPtr.Store(prevRoute)
			issueQueue.Store(prevIssues)
			if hadConsumer {
				configredist.ReregisterConsumer(redistTable, prevConsumer)
			}
		})
		routeInstallPtr.Store(nil)
		issueQueue.Store(nil)

		baseline := runtime.NumGoroutine()
		serverConn, clientConn := net.Pipe()
		bridge := rpc.NewDirectBridge()
		mux := rpc.NewMuxConn(rpc.NewConn(serverConn, serverConn))

		ctx, cancel := context.WithTimeout(context.Background(), inertStage1Timeout)
		defer cancel()

		exitCh := make(chan int, 1)
		var wg sync.WaitGroup
		wg.Go(func() {
			exitCh <- runISISEngine(rpc.NewBridgedConn(clientConn, bridge))
		})
		t.Cleanup(func() {
			bridge.CloseCallbacks()
			_ = mux.Close()        //nolint:errcheck // best-effort test cleanup
			_ = serverConn.Close() //nolint:errcheck // best-effort test cleanup
			_ = clientConn.Close() //nolint:errcheck // best-effort test cleanup
			wg.Wait()
		})

		req := waitISISRequest(t, ctx, mux)
		if req.Method != rpc.MethodDeclareRegistration {
			t.Fatalf("stage 1 method = %q, want %q", req.Method, rpc.MethodDeclareRegistration)
		}
		if err := mux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}); err != nil {
			t.Fatalf("send stage 1 reply: %v", err)
		}

		cfgInput := &rpc.ConfigureInput{
			Sections: []rpc.ConfigSection{{Root: configRoot, Data: "{}"}},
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

		req = waitISISRequest(t, ctx, mux)
		if err := mux.SendResult(ctx, req.ID, struct{}{}); err != nil {
			t.Fatalf("send stage 3 reply: %v", err)
		}
		if _, err := mux.CallRPC(ctx, inertCallbackReg, &rpc.ShareRegistryInput{}); err != nil {
			t.Fatalf("stage 4 share-registry: %v", err)
		}
		req = waitISISRequest(t, ctx, mux)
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
				t.Fatalf("runISISEngine clean shutdown exit code = %d, want 0", code)
			}
		case <-ctx.Done():
			t.Fatal("runISISEngine did not exit after connection close")
		}
		wg.Wait()

		if got := issueQueue.Load(); got != nil {
			t.Fatalf("issueQueue = %p after clean shutdown, want nil", got)
		}
		if got := routeInstallPtr.Load(); got != nil {
			t.Fatalf("routeInstallPtr = %p after clean shutdown, want nil", got)
		}
		if leaked := waitForISISGoroutines(baseline, inertGoroutineWait); leaked > 0 {
			t.Fatalf("clean shutdown after Stage 2 redelivery leaked %d goroutine(s)", leaked)
		}
	})
}

func driveISISStage1Abort(t *testing.T, bridged bool) int {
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
		exitCh <- runISISEngine(conn)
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
		t.Fatal("runISISEngine did not exit after Stage 1 abort")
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

func waitISISRequest(t *testing.T, ctx context.Context, mux *rpc.MuxConn) *rpc.Request {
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

func waitForISISGoroutines(baseline int, wait time.Duration) int {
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
