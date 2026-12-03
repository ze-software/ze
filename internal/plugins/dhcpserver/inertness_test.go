// Design: docs/architecture/api/process-protocol.md -- Stage 1 abort inertness for dhcpserver
// Related: register.go -- runDHCPServerPlugin and lazy issuequeue lifecycle

package dhcpserver

import (
	"context"
	"encoding/json"
	"net"
	"runtime"
	"sync"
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

// TestRunDHCPServerInertOnStage1Abort verifies that dhcpserver starts no
// issuequeue worker before Stage 1 completes, preserves its immediate external
// mode refusal, and starts/stops cleanly across Stage 2 redelivery.
//
// VALIDATES: AC-1, AC-2 -- Stage 1 abort returns 1 with zero leaked goroutines;
// external mode returns 1 immediately without side effects; normal startup with
// Stage 2 redelivery drains all goroutines on clean shutdown.
// PREVENTS: Pre-Stage-1 issuequeue.Start(p) launching a worker goroutine before
// Stage 1 declare-registration succeeds.
func TestRunDHCPServerInertOnStage1Abort(t *testing.T) {
	// Warm up Go's lazy process-wide os/signal.loop goroutine before measuring
	// goroutine baselines in subtests.
	_, cancelWarmup := sdk.SignalContext()
	cancelWarmup()

	t.Run("stage1 abort stays inert", func(t *testing.T) {
		baseline := runtime.NumGoroutine()
		exitCode := driveDHCPStage1Abort(t, true)
		if exitCode != 1 {
			t.Fatalf("runDHCPServerPlugin exit code = %d, want 1", exitCode)
		}
		if leaked := waitDHCPGoroutines(baseline, inertnessGoroutineWait); leaked > 0 {
			t.Errorf("Stage 1 abort leaked %d goroutine(s) (baseline=%d, after=%d)", leaked, baseline, baseline+leaked)
		}
	})

	t.Run("external refusal stays inert before Stage 1", func(t *testing.T) {
		baseline := runtime.NumGoroutine()
		start := time.Now()
		exitCode := driveDHCPStage1Abort(t, false)
		elapsed := time.Since(start)
		if exitCode != 1 {
			t.Fatalf("external runDHCPServerPlugin exit code = %d, want 1", exitCode)
		}
		if elapsed > 2*time.Second {
			t.Errorf("external runDHCPServerPlugin took %v, want immediate refusal", elapsed)
		}
		if leaked := waitDHCPGoroutines(baseline, inertnessGoroutineWait); leaked > 0 {
			t.Errorf("external refusal leaked %d goroutine(s) (baseline=%d, after=%d)", leaked, baseline, baseline+leaked)
		}
	})

	t.Run("normal startup and Stage 2 redelivery clean shutdown", func(t *testing.T) {
		baseline := runtime.NumGoroutine()
		ctx, cancel := context.WithTimeout(t.Context(), inertnessStage1Timeout)
		defer cancel()

		clientConn, hostConn := net.Pipe()
		mux := rpc.NewMuxConn(rpc.NewConn(hostConn, hostConn))
		bridge := rpc.NewDirectBridge()
		bridge.SetDispatchRPC(func(_ context.Context, _ string, _ json.RawMessage) (json.RawMessage, error) {
			return nil, nil //nolint:nilnil // successful RPC acknowledgement without payload
		})

		exitCh := make(chan int, 1)
		var wg sync.WaitGroup
		wg.Go(func() {
			exitCh <- runDHCPServerPlugin(rpc.NewBridgedConn(clientConn, bridge))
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
			PluginName:      "dhcpserver",
		}); err != nil {
			t.Fatalf("send stage 1 result: %v", err)
		}

		if _, err := mux.CallRPC(ctx, inertnessConfigureMethod, rpc.ConfigureInput{}); err != nil {
			t.Fatalf("first configure: %v", err)
		}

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

		rawCfg, err := json.Marshal(rpc.ConfigureInput{})
		if err != nil {
			t.Fatalf("marshal configure input: %v", err)
		}
		if _, err := bridge.SendCallback(ctx, inertnessConfigureMethod, rawCfg); err != nil {
			t.Fatalf("redelivered configure: %v", err)
		}

		bridge.CloseCallbacks()
		_ = mux.Close() //nolint:errcheck // trigger clean shutdown
		select {
		case code := <-exitCh:
			if code != 0 {
				t.Errorf("clean shutdown exit code = %d, want 0", code)
			}
		case <-ctx.Done():
			t.Fatalf("dhcpserver did not exit on clean shutdown: %v", ctx.Err())
		}
		wg.Wait()

		if leaked := waitDHCPGoroutines(baseline, inertnessGoroutineWait); leaked > 0 {
			t.Errorf("clean shutdown leaked %d goroutine(s) (baseline=%d, after=%d)", leaked, baseline, baseline+leaked)
		}
	})
}

func driveDHCPStage1Abort(t *testing.T, internal bool) int {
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
		exitCh <- runDHCPServerPlugin(runnerConn)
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
		t.Fatal("dhcpserver runDHCPServerPlugin timed out on Stage 1 abort")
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

func waitDHCPGoroutines(baseline int, wait time.Duration) int {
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
