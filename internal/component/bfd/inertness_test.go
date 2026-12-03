// Design: docs/architecture/api/process-protocol.md -- Stage 1 abort inertness for BFD
// Related: bfd.go -- runBFDPlugin lifecycle, guarded issuequeue and api.Service publication

package bfd

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/bfd/api"
	zePlugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	inertStage1Timeout  = 5 * time.Second
	inertGoroutineWait  = 500 * time.Millisecond
	inertGoroutinePoll  = 5 * time.Millisecond
	inertCallbackConfig = "ze-plugin-callback:configure"
	inertCallbackReg    = "ze-plugin-callback:share-registry"
	inertDisabledBFDCfg = `{"bfd":{"enabled":false}}`
)

// sentinelBFDService is a stub api.Service installed before a Stage 1 abort to
// verify runBFDPlugin does not clobber a pre-existing live service.
type sentinelBFDService struct{}

func (*sentinelBFDService) EnsureSession(api.SessionRequest) (api.SessionHandle, error) {
	return nil, errors.New("sentinel")
}

func (*sentinelBFDService) ReleaseSession(api.SessionHandle) error { return nil }

func (*sentinelBFDService) Snapshot() []api.SessionState { return nil }

func (*sentinelBFDService) SessionDetail(string) (api.SessionState, bool) {
	return api.SessionState{}, false
}

func (*sentinelBFDService) Profiles() []api.ProfileState { return nil }

// sentinelBFDRawCapture is a stub api.RawCapture installed before a Stage 1
// abort to verify runBFDPlugin does not clear a pre-existing capture provider.
type sentinelBFDRawCapture struct{}

func (*sentinelBFDRawCapture) EnableRawCapture() {}

func (*sentinelBFDRawCapture) DisableRawCapture() {}

func (*sentinelBFDRawCapture) BFDRawCaptureSnapshot(int) []zePlugin.BGPRawCaptureEntry {
	return nil
}

// TestRunBFDPluginInertOnStage1Abort verifies that runBFDPlugin leaves sentinel
// api.Service / api.RawCapture globals untouched and leaks no issuequeue
// goroutine on Stage 1 abort (both internal bridged and external pipe modes),
// while normal startup, Stage 2 configure redelivery, and clean shutdown still
// publish and clear the service cleanly.
//
// VALIDATES: AC-1, AC-2 -- Stage 1 rejection returns exit code 1 with zero
// leaked goroutines and sentinel globals intact; full 5-stage startup with
// Stage 2 redelivery publishes api.Service once and clears it on shutdown.
// PREVENTS: Pre-Stage-1 issuequeue goroutine leaks and unconditional defer
// api.SetService(nil) / SetRawCaptureProvider(nil) clobbering a live instance.
func TestRunBFDPluginInertOnStage1Abort(t *testing.T) {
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
			prevSvc := api.GetService()
			prevCap := api.RawCaptureProvider()
			t.Cleanup(func() {
				api.SetService(prevSvc)
				api.SetRawCaptureProvider(prevCap)
			})

			sentinelSvc := &sentinelBFDService{}
			sentinelCap := &sentinelBFDRawCapture{}
			api.SetService(sentinelSvc)
			api.SetRawCaptureProvider(sentinelCap)

			baseline := runtime.NumGoroutine()
			exitCode := driveBFDStage1Abort(t, bridged)
			if exitCode != 1 {
				t.Fatalf("runBFDPlugin exit code = %d, want 1", exitCode)
			}
			if got := api.GetService(); got != sentinelSvc {
				t.Fatalf("api.GetService() = %v, want sentinel %p preserved", got, sentinelSvc)
			}
			if got := api.RawCaptureProvider(); got != sentinelCap {
				t.Fatalf("api.RawCaptureProvider() = %v, want sentinel %p preserved", got, sentinelCap)
			}
			if leaked := waitForBFDRunningGoroutines(baseline, inertGoroutineWait); leaked > 0 {
				t.Fatalf("Stage 1 abort leaked %d goroutine(s) (baseline=%d)", leaked, baseline)
			}
		})
	}

	t.Run("normal-start-redeliver-and-shutdown", func(t *testing.T) {
		prevSvc := api.GetService()
		prevCap := api.RawCaptureProvider()
		t.Cleanup(func() {
			api.SetService(prevSvc)
			api.SetRawCaptureProvider(prevCap)
		})
		api.SetService(nil)
		api.SetRawCaptureProvider(nil)

		baseline := runtime.NumGoroutine()
		serverConn, clientConn := net.Pipe()
		bridge := rpc.NewDirectBridge()
		mux := rpc.NewMuxConn(rpc.NewConn(serverConn, serverConn))

		ctx, cancel := context.WithTimeout(context.Background(), inertStage1Timeout)
		defer cancel()

		exitCh := make(chan int, 1)
		var wg sync.WaitGroup
		wg.Go(func() {
			exitCh <- runBFDPlugin(rpc.NewBridgedConn(clientConn, bridge))
		})
		t.Cleanup(func() {
			bridge.CloseCallbacks()
			_ = mux.Close()        //nolint:errcheck // best-effort test cleanup
			_ = serverConn.Close() //nolint:errcheck // best-effort test cleanup
			_ = clientConn.Close() //nolint:errcheck // best-effort test cleanup
			wg.Wait()
		})

		req := waitBFDRequest(t, ctx, mux)
		if req.Method != rpc.MethodDeclareRegistration {
			t.Fatalf("stage 1 method = %q, want %q", req.Method, rpc.MethodDeclareRegistration)
		}
		if err := mux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}); err != nil {
			t.Fatalf("send stage 1 reply: %v", err)
		}

		cfgInput := &rpc.ConfigureInput{
			Sections: []rpc.ConfigSection{{Root: configRoot, Data: inertDisabledBFDCfg}},
		}
		if _, err := mux.CallRPC(ctx, inertCallbackConfig, cfgInput); err != nil {
			t.Fatalf("stage 2 configure: %v", err)
		}

		req = waitBFDRequest(t, ctx, mux)
		if err := mux.SendResult(ctx, req.ID, struct{}{}); err != nil {
			t.Fatalf("send stage 3 reply: %v", err)
		}
		if _, err := mux.CallRPC(ctx, inertCallbackReg, &rpc.ShareRegistryInput{}); err != nil {
			t.Fatalf("stage 4 share-registry: %v", err)
		}
		req = waitBFDRequest(t, ctx, mux)
		if err := mux.SendResult(ctx, req.ID, struct{}{}); err != nil {
			t.Fatalf("send stage 5 reply: %v", err)
		}

		// Runtime-ready barrier proves OnStarted finished before we inspect globals.
		if _, err := bridge.SendCallback(ctx, rpc.MethodRuntimeReady, nil); err != nil {
			t.Fatalf("runtime-ready barrier: %v", err)
		}
		if api.GetService() == nil {
			t.Fatal("api.GetService() = nil after OnStarted, want published service")
		}
		if api.RawCaptureProvider() == nil {
			t.Fatal("api.RawCaptureProvider() = nil after OnStarted, want published provider")
		}

		// Redeliver Stage 2 configure (failed-removal path) and confirm no
		// duplicate issuequeue worker leaks after shutdown.
		rawCfg, err := json.Marshal(cfgInput)
		if err != nil {
			t.Fatalf("marshal configure input: %v", err)
		}
		if _, err := bridge.SendCallback(ctx, inertCallbackConfig, rawCfg); err != nil {
			t.Fatalf("redelivered configure: %v", err)
		}

		bridge.CloseCallbacks()
		_ = mux.Close()        //nolint:errcheck // trigger clean plugin shutdown
		_ = serverConn.Close() //nolint:errcheck // trigger clean plugin shutdown
		_ = clientConn.Close() //nolint:errcheck // trigger clean plugin shutdown

		select {
		case code := <-exitCh:
			if code != 0 {
				t.Fatalf("runBFDPlugin clean shutdown exit code = %d, want 0", code)
			}
		case <-ctx.Done():
			t.Fatal("runBFDPlugin did not exit after connection close")
		}
		wg.Wait()

		if api.GetService() != nil {
			t.Fatal("api.GetService() != nil after clean shutdown")
		}
		if api.RawCaptureProvider() != nil {
			t.Fatal("api.RawCaptureProvider() != nil after clean shutdown")
		}
		if leaked := waitForBFDRunningGoroutines(baseline, inertGoroutineWait); leaked > 0 {
			t.Fatalf("clean shutdown after Stage 2 redelivery leaked %d goroutine(s)", leaked)
		}
	})
}

func driveBFDStage1Abort(t *testing.T, bridged bool) int {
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
		exitCh <- runBFDPlugin(conn)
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
		t.Fatal("runBFDPlugin did not exit after Stage 1 abort")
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

func waitBFDRequest(t *testing.T, ctx context.Context, mux *rpc.MuxConn) *rpc.Request {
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

func waitForBFDRunningGoroutines(baseline int, wait time.Duration) int {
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
