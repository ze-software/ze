// Design: docs/architecture/api/process-protocol.md -- Stage 1 abort inertness for redistribute.
// Related: register.go -- runPlugin lifecycle and guarded teardown.

package redistribute

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	inertTestDeadline     = 5 * time.Second
	inertGoroutineWait    = 500 * time.Millisecond
	inertGoroutinePoll    = 5 * time.Millisecond
	cbConfigureMethod     = "ze-plugin-callback:configure"
	cbShareRegistryMethod = "ze-plugin-callback:share-registry"
	engDeclareCapsMethod  = "ze-plugin-engine:declare-capabilities"
	engReadyMethod        = "ze-plugin-engine:ready"
)

func waitRedistGoroutineBaseline(baseline int) int {
	if runtime.NumGoroutine() <= baseline {
		return 0
	}
	deadline := time.NewTimer(inertGoroutineWait)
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
			cur := runtime.NumGoroutine()
			if cur <= baseline {
				return 0
			}
			return cur - baseline
		case <-ticker.C:
		}
	}
}

func runRedistStage1AbortCase(t *testing.T, internal bool) {
	t.Helper()

	sentinelCoord := newReplayCoordinator()
	prevCoord := replayCoordPtr.Swap(sentinelCoord)
	t.Cleanup(func() { replayCoordPtr.Store(prevCoord) })

	sentinelKey := heldKey{
		consumer: "sentinel-consumer",
		source:   "static",
		family:   family.IPv4Unicast,
		prefix:   netip.MustParsePrefix("192.0.2.0/24"),
		table:    mainTable,
	}
	consumerHeld.mu.Lock()
	consumerHeld.set[sentinelKey] = heldRoute{state: heldLive}
	consumerHeld.mu.Unlock()
	t.Cleanup(func() {
		consumerHeld.mu.Lock()
		delete(consumerHeld.set, sentinelKey)
		consumerHeld.mu.Unlock()
	})

	baseline := runtime.NumGoroutine()
	serverConn, clientConn := net.Pipe()
	conn := clientConn
	var bridge *rpc.DirectBridge
	if internal {
		bridge = rpc.NewDirectBridge()
		conn = rpc.NewBridgedConn(clientConn, bridge)
	}
	defer func() {
		if bridge != nil {
			bridge.CloseCallbacks()
		}
		_ = serverConn.Close() //nolint:errcheck // best-effort test cleanup
		_ = clientConn.Close() //nolint:errcheck // best-effort test cleanup
	}()

	errCh := make(chan error, 1)
	var serverWG sync.WaitGroup
	serverWG.Go(func() {
		_ = serverConn.SetDeadline(time.Now().Add(inertTestDeadline)) //nolint:errcheck // test deadline
		line, err := rpc.NewFrameReader(serverConn).Read()
		if err != nil {
			errCh <- err
			return
		}
		id, method, _, err := rpc.ParseLine(line)
		if err != nil {
			errCh <- err
			return
		}
		if method != rpc.MethodDeclareRegistration {
			errCh <- fmt.Errorf("first RPC method = %q, want %q", method, rpc.MethodDeclareRegistration)
			return
		}
		frame := rpc.FormatError(id, json.RawMessage(`{"code":"stage1-aborted","message":"rejected"}`))
		_ = rpc.NewFrameWriter(serverConn).Write(frame) //nolint:errcheck // best-effort test reply
		_ = serverConn.Close()                          //nolint:errcheck // close after Stage 1 rejection
		errCh <- nil
	})

	exitCh := make(chan int, 1)
	var runnerWG sync.WaitGroup
	runnerWG.Go(func() {
		exitCh <- runPlugin(conn)
	})

	var code int
	select {
	case code = <-exitCh:
	case <-time.After(inertTestDeadline):
		t.Fatal("redistribute runPlugin did not exit after Stage 1 rejection")
	}

	if bridge != nil {
		bridge.CloseCallbacks()
	}
	_ = serverConn.Close() //nolint:errcheck // unblock cleanup
	_ = clientConn.Close() //nolint:errcheck // unblock cleanup
	serverWG.Wait()
	runnerWG.Wait()

	if err := <-errCh; err != nil {
		t.Fatalf("Stage 1 wire exchange failed: %v", err)
	}
	if code != 1 {
		t.Fatalf("redistribute exit code = %d, want 1", code)
	}
	if got := replayCoordPtr.Load(); got != sentinelCoord {
		t.Fatalf("Stage 1 abort clobbered replayCoordPtr: got %p, want sentinel %p", got, sentinelCoord)
	}
	consumerHeld.mu.Lock()
	_, kept := consumerHeld.set[sentinelKey]
	consumerHeld.mu.Unlock()
	if !kept {
		t.Fatal("Stage 1 abort cleared consumerHeld via beginRun(), expected sentinel entry preserved")
	}
	if leaked := waitRedistGoroutineBaseline(baseline); leaked > 0 {
		t.Fatalf("Stage 1 abort leaked %d goroutine(s)", leaked)
	}
}

// TestRunRedistributeInertOnStage1Abort verifies that redistribute does not
// call consumerHeld.beginRun(), start issuequeue, or clobber replayCoordPtr on
// Stage 1 abort, and initializes once across normal startup and Stage 2
// configure redelivery.
//
// VALIDATES: AC-1, AC-2 -- Stage 1 abort leaves consumerHeld, replayCoordPtr,
// and goroutines untouched; normal 5-stage startup initializes once, preserves
// live held routes across configure redelivery, and unwinds replayCoordPtr and
// workers on clean shutdown.
// PREVENTS: Pre-Stage-1 consumerHeld.beginRun(), issuequeue launches, and
// replayCoordPtr mutation on Stage 1 abort in redistribute.
func TestRunRedistributeInertOnStage1Abort(t *testing.T) {
	// Warm up Go's lazy process-wide os/signal.loop goroutine before measuring
	// goroutine baselines in subtests.
	_, cancelWarmup := sdk.SignalContext()
	cancelWarmup()

	t.Run("stage1 abort internal", func(t *testing.T) {
		runRedistStage1AbortCase(t, true)
	})

	t.Run("stage1 abort external", func(t *testing.T) {
		runRedistStage1AbortCase(t, false)
	})

	t.Run("normal startup and configure redelivery", func(t *testing.T) {
		prevCoord := replayCoordPtr.Swap(nil)
		t.Cleanup(func() { replayCoordPtr.Store(prevCoord) })
		prevBus := eventBusPtr.Load()
		eventBusPtr.Store(nil)
		t.Cleanup(func() { eventBusPtr.Store(prevBus) })

		staleKey := heldKey{
			consumer: "stale-consumer",
			source:   "static",
			family:   family.IPv4Unicast,
			prefix:   netip.MustParsePrefix("198.51.100.0/24"),
			table:    mainTable,
		}
		liveKey := heldKey{
			consumer: "live-consumer",
			source:   "static",
			family:   family.IPv4Unicast,
			prefix:   netip.MustParsePrefix("203.0.113.0/24"),
			table:    mainTable,
		}
		consumerHeld.mu.Lock()
		consumerHeld.set[staleKey] = heldRoute{state: heldLive}
		consumerHeld.mu.Unlock()
		t.Cleanup(func() {
			consumerHeld.mu.Lock()
			delete(consumerHeld.set, staleKey)
			delete(consumerHeld.set, liveKey)
			consumerHeld.mu.Unlock()
		})

		baseline := runtime.NumGoroutine()
		ctx, cancel := context.WithTimeout(context.Background(), inertTestDeadline)
		defer cancel()

		serverConn, clientConn := net.Pipe()
		mux := rpc.NewMuxConn(rpc.NewConn(serverConn, serverConn))

		declared := make(chan struct{})
		caps := make(chan struct{})
		ready := make(chan struct{})
		var serverWG sync.WaitGroup
		serverWG.Go(func() {
			for {
				select {
				case <-ctx.Done():
					return
				case req, ok := <-mux.Requests():
					if !ok {
						return
					}
					switch req.Method {
					case rpc.MethodDeclareRegistration:
						// The engine delivers what WantsConfig names, and nothing else tells
						// it that this plugin reads the block of an instance.
						// MUTATION: drop instanceRoot from the WantsConfig of runPlugin.
						var declaration rpc.DeclareRegistrationInput
						if err := json.Unmarshal(req.Params, &declaration); err != nil {
							t.Errorf("decode the declaration: %v", err)
						}
						for _, root := range []string{configRoot, instanceRoot} {
							if !slices.Contains(declaration.WantsConfig, root) {
								t.Errorf("WantsConfig = %q, want %q in it", declaration.WantsConfig, root)
							}
						}
						if mux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}) != nil {
							return
						}
						close(declared)
					case engDeclareCapsMethod:
						if mux.SendOK(ctx, req.ID) != nil {
							return
						}
						close(caps)
					case engReadyMethod:
						if mux.SendOK(ctx, req.ID) != nil {
							return
						}
						close(ready)
					default:
						if mux.SendOK(ctx, req.ID) != nil {
							return
						}
					}
				}
			}
		})

		exitCh := make(chan int, 1)
		var runnerWG sync.WaitGroup
		runnerWG.Go(func() {
			exitCh <- runPlugin(clientConn)
		})

		defer func() {
			_ = mux.Close()        //nolint:errcheck // best-effort test cleanup
			_ = serverConn.Close() //nolint:errcheck // best-effort test cleanup
			_ = clientConn.Close() //nolint:errcheck // best-effort test cleanup
			serverWG.Wait()
			runnerWG.Wait()
		}()

		waitStage := func(ch <-chan struct{}, name string) {
			t.Helper()
			select {
			case <-ch:
			case <-ctx.Done():
				t.Fatalf("redistribute did not reach %s: %v", name, ctx.Err())
			}
		}

		waitStage(declared, "declare-registration")
		if _, err := mux.CallRPC(ctx, cbConfigureMethod, rpc.ConfigureInput{}); err != nil {
			t.Fatalf("Stage 2 configure failed: %v", err)
		}

		firstCoord := replayCoordPtr.Load()
		if firstCoord == nil {
			t.Fatal("after Stage 2 configure, replayCoordPtr is nil")
		}
		consumerHeld.mu.Lock()
		_, stalePresent := consumerHeld.set[staleKey]
		consumerHeld.set[liveKey] = heldRoute{state: heldLive}
		consumerHeld.mu.Unlock()
		if stalePresent {
			t.Fatal("after Stage 2 configure, stale prior-run entry was not cleared by beginRun()")
		}

		waitStage(caps, "declare-capabilities")
		if _, err := mux.CallRPC(ctx, cbShareRegistryMethod, rpc.ShareRegistryInput{}); err != nil {
			t.Fatalf("Stage 4 share-registry failed: %v", err)
		}
		waitStage(ready, "ready")

		// Redeliver configure and confirm beginRun() and issuequeue.Start do not rerun.
		if _, err := mux.CallRPC(ctx, cbConfigureMethod, rpc.ConfigureInput{}); err != nil {
			t.Fatalf("redelivered configure failed: %v", err)
		}
		if got := replayCoordPtr.Load(); got != firstCoord {
			t.Fatalf("after configure redelivery, replayCoordPtr changed: got %p, want %p", got, firstCoord)
		}
		consumerHeld.mu.Lock()
		_, liveKept := consumerHeld.set[liveKey]
		consumerHeld.mu.Unlock()
		if !liveKept {
			t.Fatal("configure redelivery wiped live consumerHeld entry via duplicate beginRun()")
		}

		_ = mux.Close() //nolint:errcheck // trigger clean shutdown

		var code int
		select {
		case code = <-exitCh:
		case <-ctx.Done():
			t.Fatalf("redistribute did not exit cleanly: %v", ctx.Err())
		}
		serverWG.Wait()
		runnerWG.Wait()

		if code != 0 {
			t.Fatalf("redistribute clean shutdown exit code = %d, want 0", code)
		}
		if got := replayCoordPtr.Load(); got != nil {
			t.Fatalf("after shutdown, replayCoordPtr = %p, want nil", got)
		}
		if leaked := waitRedistGoroutineBaseline(baseline); leaked > 0 {
			t.Fatalf("after clean shutdown, leaked %d goroutine(s)", leaked)
		}
	})
}
