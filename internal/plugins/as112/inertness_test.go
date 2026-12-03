// Design: docs/architecture/api/process-protocol.md -- Stage 1 abort inertness for as112.
// Related: register.go -- runAS112Plugin lifecycle and guarded teardown.

package as112

import (
	"context"
	"encoding/json"
	"fmt"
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
	inertTestDeadline       = 5 * time.Second
	inertGoroutineWait      = 500 * time.Millisecond
	inertGoroutinePoll      = 5 * time.Millisecond
	cbConfigureMethod       = "ze-plugin-callback:configure"
	cbShareRegistryMethod   = "ze-plugin-callback:share-registry"
	engDeclareCapsMethod    = "ze-plugin-engine:declare-capabilities"
	engReadyMethod          = "ze-plugin-engine:ready"
	as112DisabledConfigJSON = `{"service":{"as112":{"enabled":false}}}`
)

type inertCountingBus struct {
	subscribes   atomic.Int64
	unsubscribes atomic.Int64
	active       atomic.Int64
}

var _ ze.EventBus = (*inertCountingBus)(nil)

func (b *inertCountingBus) Emit(_, _ string, _ any) (int, error) {
	return 0, nil
}

func (b *inertCountingBus) Subscribe(_, _ string, _ func(any)) func() {
	b.subscribes.Add(1)
	b.active.Add(1)
	var once sync.Once
	return func() {
		once.Do(func() {
			b.unsubscribes.Add(1)
			b.active.Add(-1)
		})
	}
}

func waitAS112GoroutineBaseline(baseline int) int {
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

// TestRunAS112InertOnStage1Abort verifies that runAS112Plugin performs zero
// EventBus subscriptions or withdrawals on Stage 1 abort, preserves its
// external-mode refusal, and initializes replay subscriptions once across
// normal startup and Stage 2 configure redelivery.
//
// VALIDATES: AC-1, AC-2 -- Stage 1 abort leaves EventBus subscriber counts and
// goroutines untouched; normal 5-stage start with configure redelivery
// subscribes once and unsubscribes cleanly on shutdown.
// PREVENTS: Pre-Stage-1 replay subscription leaks or unconditional withdraw on
// Stage 1 abort in as112.
func TestRunAS112InertOnStage1Abort(t *testing.T) {
	// Warm up Go's lazy process-wide os/signal.loop goroutine before measuring
	// goroutine baselines in subtests.
	_, cancelWarmup := sdk.SignalContext()
	cancelWarmup()

	t.Run("stage1 abort internal", func(t *testing.T) {
		bus := &inertCountingBus{}
		setBusForTest(t, bus)

		baseline := runtime.NumGoroutine()
		serverConn, clientConn := net.Pipe()
		bridge := rpc.NewDirectBridge()
		bridged := rpc.NewBridgedConn(clientConn, bridge)
		defer func() {
			bridge.CloseCallbacks()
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
			exitCh <- runAS112Plugin(bridged)
		})

		var code int
		select {
		case code = <-exitCh:
		case <-time.After(inertTestDeadline):
			t.Fatal("runAS112Plugin did not exit after Stage 1 rejection")
		}

		bridge.CloseCallbacks()
		_ = serverConn.Close() //nolint:errcheck // unblock cleanup
		_ = clientConn.Close() //nolint:errcheck // unblock cleanup
		serverWG.Wait()
		runnerWG.Wait()

		if err := <-errCh; err != nil {
			t.Fatalf("Stage 1 wire exchange failed: %v", err)
		}
		if code != 1 {
			t.Fatalf("runAS112Plugin exit code = %d, want 1", code)
		}
		if got := bus.subscribes.Load(); got != 0 {
			t.Fatalf("Stage 1 abort registered %d EventBus subscriptions, want 0", got)
		}
		if leaked := waitAS112GoroutineBaseline(baseline); leaked > 0 {
			t.Fatalf("Stage 1 abort leaked %d goroutine(s)", leaked)
		}
	})

	t.Run("external refusal", func(t *testing.T) {
		bus := &inertCountingBus{}
		setBusForTest(t, bus)

		baseline := runtime.NumGoroutine()
		serverConn, clientConn := net.Pipe()
		defer func() {
			_ = serverConn.Close() //nolint:errcheck // best-effort test cleanup
			_ = clientConn.Close() //nolint:errcheck // best-effort test cleanup
		}()

		if code := runAS112Plugin(clientConn); code != 1 {
			t.Fatalf("runAS112Plugin(external) exit code = %d, want 1", code)
		}
		if got := bus.subscribes.Load(); got != 0 {
			t.Fatalf("external refusal registered %d EventBus subscriptions, want 0", got)
		}
		if leaked := waitAS112GoroutineBaseline(baseline); leaked > 0 {
			t.Fatalf("external refusal leaked %d goroutine(s)", leaked)
		}
	})

	t.Run("normal startup and configure redelivery", func(t *testing.T) {
		bus := &inertCountingBus{}
		setBusForTest(t, bus)

		baseline := runtime.NumGoroutine()
		ctx, cancel := context.WithTimeout(context.Background(), inertTestDeadline)
		defer cancel()

		serverConn, clientConn := net.Pipe()
		bridge := rpc.NewDirectBridge()
		bridge.SetDispatchRPC(func(_ context.Context, _ string, _ json.RawMessage) (json.RawMessage, error) {
			return json.RawMessage(`{"status":"ok"}`), nil
		})
		bridged := rpc.NewBridgedConn(clientConn, bridge)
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
			exitCh <- runAS112Plugin(bridged)
		})

		defer func() {
			bridge.CloseCallbacks()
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
				t.Fatalf("as112 did not reach %s: %v", name, ctx.Err())
			}
		}

		waitStage(declared, "declare-registration")
		cfgInput := rpc.ConfigureInput{Sections: []rpc.ConfigSection{{
			Root: configRootService,
			Data: as112DisabledConfigJSON,
		}}}
		if _, err := mux.CallRPC(ctx, cbConfigureMethod, cfgInput); err != nil {
			t.Fatalf("Stage 2 configure failed: %v", err)
		}
		if got := bus.subscribes.Load(); got != 1 {
			t.Fatalf("after Stage 2 configure, subscribes = %d, want 1", got)
		}

		waitStage(caps, "declare-capabilities")
		if _, err := mux.CallRPC(ctx, cbShareRegistryMethod, rpc.ShareRegistryInput{}); err != nil {
			t.Fatalf("Stage 4 share-registry failed: %v", err)
		}
		waitStage(ready, "ready")

		// Redeliver configure over DirectBridge (failed-removal recovery path).
		rawCfg, err := json.Marshal(cfgInput)
		if err != nil {
			t.Fatalf("marshal configure input: %v", err)
		}
		if _, err := bridge.SendCallback(ctx, cbConfigureMethod, rawCfg); err != nil {
			t.Fatalf("redelivered configure failed: %v", err)
		}
		if got := bus.subscribes.Load(); got != 1 {
			t.Fatalf("after configure redelivery, subscribes = %d, want 1", got)
		}

		bridge.CloseCallbacks()
		_ = mux.Close() //nolint:errcheck // shut down server mux

		var code int
		select {
		case code = <-exitCh:
		case <-ctx.Done():
			t.Fatalf("as112 did not exit cleanly: %v", ctx.Err())
		}
		serverWG.Wait()
		runnerWG.Wait()

		if code != 0 {
			t.Fatalf("as112 clean shutdown exit code = %d, want 0", code)
		}
		if got := bus.active.Load(); got != 0 {
			t.Fatalf("after shutdown, active EventBus subscriptions = %d, want 0", got)
		}
		if leaked := waitAS112GoroutineBaseline(baseline); leaked > 0 {
			t.Fatalf("after clean shutdown, leaked %d goroutine(s)", leaked)
		}
	})
}
