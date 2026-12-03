// Design: docs/architecture/api/process-protocol.md -- Stage 1 abort inertness for connected.
// Related: connected.go -- runConnectedPlugin and runConnectedPluginWithRIB.

package connected

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/family"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	inertTestDeadline     = 5 * time.Second
	inertGoroutineWait    = 500 * time.Millisecond
	inertGoroutinePoll    = 5 * time.Millisecond
	cbConfigureMethod     = "ze-plugin-callback:configure"
	cbShareRegistryMethod = "ze-plugin-callback:share-registry"
	cbDeliverEventMethod  = "ze-plugin-callback:deliver-event"
	engDeclareCapsMethod  = "ze-plugin-engine:declare-capabilities"
	engReadyMethod        = "ze-plugin-engine:ready"
)

func waitConnectedGoroutineBaseline(baseline int) int {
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

func runConnectedStage1AbortCase(t *testing.T, internal bool, runner func(net.Conn) int) {
	t.Helper()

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
		exitCh <- runner(conn)
	})

	var code int
	select {
	case code = <-exitCh:
	case <-time.After(inertTestDeadline):
		t.Fatal("connected runner did not exit after Stage 1 rejection")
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
		t.Fatalf("connected exit code = %d, want 1", code)
	}
	if leaked := waitConnectedGoroutineBaseline(baseline); leaked > 0 {
		t.Fatalf("Stage 1 abort leaked %d goroutine(s)", leaked)
	}
}

// TestRunConnectedInertOnStage1Abort verifies that connected resolves no
// Loc-RIB singleton and withdraws no paths on Stage 1 abort in both internal
// and external modes, and resolves its Loc-RIB exactly once across normal
// startup and Stage 2 configure redelivery.
//
// VALIDATES: AC-1, AC-2 -- Stage 1 abort never invokes Loc-RIB resolution or
// path withdrawal and leaks zero goroutines; normal startup with configure
// redelivery resolves Loc-RIB once, publishes addresses, and withdraws them on
// clean shutdown.
// PREVENTS: Pre-Stage-1 locrib.Default() allocation or unguarded
// withdrawLocalPaths() on Stage 1 abort in connected.
func TestRunConnectedInertOnStage1Abort(t *testing.T) {
	// Warm up Go's lazy process-wide os/signal.loop goroutine before measuring
	// goroutine baselines in subtests.
	_, cancelWarmup := sdk.SignalContext()
	cancelWarmup()

	t.Run("stage1 abort internal does not resolve locrib", func(t *testing.T) {
		var resolves atomic.Int64
		ctx := context.Background()
		runConnectedStage1AbortCase(t, true, func(conn net.Conn) int {
			return runConnectedPluginWithRIB(ctx, conn, func() *locrib.RIB {
				resolves.Add(1)
				return locrib.NewRIB()
			})
		})
		if got := resolves.Load(); got != 0 {
			t.Fatalf("Stage 1 abort resolved Loc-RIB %d times, want 0", got)
		}
	})

	t.Run("stage1 abort external does not resolve locrib", func(t *testing.T) {
		var resolves atomic.Int64
		ctx := context.Background()
		runConnectedStage1AbortCase(t, false, func(conn net.Conn) int {
			return runConnectedPluginWithRIB(ctx, conn, func() *locrib.RIB {
				resolves.Add(1)
				return locrib.NewRIB()
			})
		})
		if got := resolves.Load(); got != 0 {
			t.Fatalf("Stage 1 abort resolved Loc-RIB %d times, want 0", got)
		}
	})

	t.Run("stage1 abort runConnectedPlugin entry point", func(t *testing.T) {
		runConnectedStage1AbortCase(t, true, runConnectedPlugin)
	})

	t.Run("normal startup and configure redelivery", func(t *testing.T) {
		baseline := runtime.NumGoroutine()
		ctx, cancel := context.WithTimeout(context.Background(), inertTestDeadline)
		defer cancel()

		rib := locrib.NewRIB()
		var resolves atomic.Int64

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
					case rpc.MethodEmitEvent:
						if mux.SendResult(ctx, req.ID, rpc.EmitEventOutput{}) != nil {
							return
						}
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
			exitCh <- runConnectedPluginWithRIB(ctx, clientConn, func() *locrib.RIB {
				resolves.Add(1)
				return rib
			})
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
				t.Fatalf("connected did not reach %s: %v", name, ctx.Err())
			}
		}

		waitStage(declared, "declare-registration")
		if _, err := mux.CallRPC(ctx, cbConfigureMethod, rpc.ConfigureInput{}); err != nil {
			t.Fatalf("Stage 2 configure failed: %v", err)
		}
		if got := resolves.Load(); got != 1 {
			t.Fatalf("after Stage 2 configure, resolves = %d, want 1", got)
		}

		waitStage(caps, "declare-capabilities")
		if _, err := mux.CallRPC(ctx, cbShareRegistryMethod, rpc.ShareRegistryInput{}); err != nil {
			t.Fatalf("Stage 4 share-registry failed: %v", err)
		}
		waitStage(ready, "ready")

		// Redeliver configure to verify one-time Loc-RIB initialization.
		if _, err := mux.CallRPC(ctx, cbConfigureMethod, rpc.ConfigureInput{}); err != nil {
			t.Fatalf("redelivered configure failed: %v", err)
		}
		if got := resolves.Load(); got != 1 {
			t.Fatalf("after configure redelivery, resolves = %d, want 1", got)
		}

		envelope, err := json.Marshal(rpc.EventEnvelope{
			Namespace: ifaceevents.Namespace,
			Event:     ifaceevents.EventAddrAdded,
			Payload:   json.RawMessage(`{"name":"eth0","unit":0,"index":2,"address":"192.0.2.1","prefix-length":24,"family":"ipv4","managed":true}`),
		})
		if err != nil {
			t.Fatalf("marshal addr-added envelope: %v", err)
		}
		if _, err := mux.CallRPC(ctx, cbDeliverEventMethod, rpc.DeliverEventInput{Event: string(envelope)}); err != nil {
			t.Fatalf("deliver addr-added failed: %v", err)
		}

		addr := netip.MustParseAddr("192.0.2.1")
		pfx := netip.MustParsePrefix("192.0.2.0/24")
		_, matched, ok := rib.LPM(family.IPv4Unicast, addr)
		if !ok {
			t.Fatalf("expected connected prefix %s in Loc-RIB after addr-added", pfx)
		}
		if matched != pfx {
			t.Fatalf("Loc-RIB matched prefix = %s, want %s", matched, pfx)
		}

		_ = mux.Close() //nolint:errcheck // trigger clean shutdown

		var code int
		select {
		case code = <-exitCh:
		case <-ctx.Done():
			t.Fatalf("connected did not exit cleanly: %v", ctx.Err())
		}
		serverWG.Wait()
		runnerWG.Wait()

		if code != 0 {
			t.Fatalf("connected clean shutdown exit code = %d, want 0", code)
		}
		if _, _, ok := rib.LPM(family.IPv4Unicast, addr); ok {
			t.Fatalf("expected connected prefix %s withdrawn from Loc-RIB on shutdown", pfx)
		}
		if leaked := waitConnectedGoroutineBaseline(baseline); leaked > 0 {
			t.Fatalf("after clean shutdown, leaked %d goroutine(s)", leaked)
		}
	})
}
