// Design: docs/architecture/api/process-protocol.md -- Stage 1 abort inertness for LDP
// Related: register.go -- runLDPEngine guarded issuequeue startup and CAS teardown

package ldp

import (
	"context"
	"encoding/json"
	"net"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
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

// TestRunLDPInertOnStage1Abort verifies that runLDPEngine leaves a pre-existing
// sentinel issueQueue untouched and leaks no goroutines when Stage 1 is
// rejected (both internal bridged and external pipe modes), while normal
// 5-stage startup with Stage 2 configure redelivery initializes issueQueue once
// and CAS-clears it on clean shutdown.
//
// VALIDATES: AC-1, AC-2 -- Stage 1 rejection returns exit code 1 with sentinel
// issueQueue preserved and zero leaked goroutines; normal startup plus Stage 2
// redelivery starts one queue and tears it down cleanly.
// PREVENTS: Pre-Stage-1 issuequeue.Start goroutine leaks and global issueQueue
// clobbering on Stage 1 abort.
func TestRunLDPInertOnStage1Abort(t *testing.T) {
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
			prevIssues := issueQueue.Load()
			t.Cleanup(func() {
				issueQueue.Store(prevIssues)
			})

			sentinelIssues := &issuequeue.Queue{}
			issueQueue.Store(sentinelIssues)

			baseline := runtime.NumGoroutine()
			exitCode := driveLDPStage1Abort(t, bridged)
			if exitCode != 1 {
				t.Fatalf("runLDPEngine exit code = %d, want 1", exitCode)
			}
			if got := issueQueue.Load(); got != sentinelIssues {
				t.Fatalf("issueQueue = %p, want sentinel %p preserved", got, sentinelIssues)
			}
			if leaked := waitForLDPGoroutines(baseline, inertGoroutineWait); leaked > 0 {
				t.Fatalf("Stage 1 abort leaked %d goroutine(s) (baseline=%d)", leaked, baseline)
			}
		})
	}

	t.Run("normal-start-redeliver-and-shutdown", func(t *testing.T) {
		prevIssues := issueQueue.Load()
		t.Cleanup(func() {
			issueQueue.Store(prevIssues)
		})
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
			exitCh <- runLDPEngine(rpc.NewBridgedConn(clientConn, bridge))
		})
		t.Cleanup(func() {
			bridge.CloseCallbacks()
			_ = mux.Close()        //nolint:errcheck // best-effort test cleanup
			_ = serverConn.Close() //nolint:errcheck // best-effort test cleanup
			_ = clientConn.Close() //nolint:errcheck // best-effort test cleanup
			wg.Wait()
		})

		req := waitLDPRequest(t, ctx, mux)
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
		if firstQueue == nil {
			t.Fatal("issueQueue = nil after Stage 2 configure, want initialized queue")
		}

		req = waitLDPRequest(t, ctx, mux)
		if err := mux.SendResult(ctx, req.ID, struct{}{}); err != nil {
			t.Fatalf("send stage 3 reply: %v", err)
		}
		if _, err := mux.CallRPC(ctx, inertCallbackReg, &rpc.ShareRegistryInput{}); err != nil {
			t.Fatalf("stage 4 share-registry: %v", err)
		}
		req = waitLDPRequest(t, ctx, mux)
		if err := mux.SendResult(ctx, req.ID, struct{}{}); err != nil {
			t.Fatalf("send stage 5 reply: %v", err)
		}
		if _, err := bridge.SendCallback(ctx, rpc.MethodRuntimeReady, nil); err != nil {
			t.Fatalf("runtime-ready barrier: %v", err)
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

		bridge.CloseCallbacks()
		_ = mux.Close()        //nolint:errcheck // trigger clean plugin shutdown
		_ = serverConn.Close() //nolint:errcheck // trigger clean plugin shutdown
		_ = clientConn.Close() //nolint:errcheck // trigger clean plugin shutdown

		select {
		case code := <-exitCh:
			if code != 0 {
				t.Fatalf("runLDPEngine clean shutdown exit code = %d, want 0", code)
			}
		case <-ctx.Done():
			t.Fatal("runLDPEngine did not exit after connection close")
		}
		wg.Wait()

		if got := issueQueue.Load(); got != nil {
			t.Fatalf("issueQueue = %p after clean shutdown, want nil", got)
		}
		if leaked := waitForLDPGoroutines(baseline, inertGoroutineWait); leaked > 0 {
			t.Fatalf("clean shutdown after Stage 2 redelivery leaked %d goroutine(s)", leaked)
		}
	})
}

func driveLDPStage1Abort(t *testing.T, bridged bool) int {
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
		exitCh <- runLDPEngine(conn)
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
		t.Fatal("runLDPEngine did not exit after Stage 1 abort")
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

func waitLDPRequest(t *testing.T, ctx context.Context, mux *rpc.MuxConn) *rpc.Request {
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

func waitForLDPGoroutines(baseline int, wait time.Duration) int {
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
