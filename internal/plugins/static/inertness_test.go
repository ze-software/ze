// Design: docs/architecture/api/process-protocol.md -- Stage 1 abort inertness for static.
// Related: register.go -- runStaticPlugin and runStaticPluginWithRIB.

package static

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

const (
	inertTestDeadline     = 5 * time.Second
	inertGoroutineWait    = 500 * time.Millisecond
	inertGoroutinePoll    = 5 * time.Millisecond
	cbConfigureMethod     = "ze-plugin-callback:configure"
	cbShareRegistryMethod = "ze-plugin-callback:share-registry"
	cbPostStartupMethod   = "ze-plugin-callback:post-startup"
	cbExecuteCmdMethod    = "ze-plugin-callback:execute-command"
	engDeclareCapsMethod  = "ze-plugin-engine:declare-capabilities"
	engReadyMethod        = "ze-plugin-engine:ready"
)

// inertCountingBus counts the subscriptions of all events in subscribes, and
// those of each event under its "namespace/type" in byEvent.
type inertCountingBus struct {
	mu           sync.Mutex
	byEvent      map[string]int
	subscribes   atomic.Int64
	unsubscribes atomic.Int64
	active       atomic.Int64
}

var _ ze.EventBus = (*inertCountingBus)(nil)

func (b *inertCountingBus) Emit(_, _ string, _ any) (int, error) {
	return 0, nil
}

func (b *inertCountingBus) Subscribe(namespace, eventType string, _ func(any)) func() {
	b.mu.Lock()
	if b.byEvent == nil {
		b.byEvent = make(map[string]int)
	}
	b.byEvent[namespace+"/"+eventType]++
	b.mu.Unlock()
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

// requireRuntimeSubscriptions requires the runtime subscriptions static holds
// while it runs, once each: the redistribute replay request, and the VPP
// connection, reconnection, and adoption events after which it installs its
// named-table routes again.
func (b *inertCountingBus) requireRuntimeSubscriptions(t *testing.T, when string) {
	t.Helper()
	want := map[string]int{
		redistevents.ReplayRequestEvent.Namespace() + "/" + redistevents.ReplayRequestEvent.EventType(): 1,
		vppevents.Namespace + "/" + vppevents.EventConnected:                                            1,
		vppevents.Namespace + "/" + vppevents.EventReconnected:                                          1,
		vppevents.Namespace + "/" + vppevents.EventAdopted:                                              1,
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if !maps.Equal(b.byEvent, want) {
		t.Fatalf("%s, subscriptions = %v, want %v", when, b.byEvent, want)
	}
}

func setStaticBusForTest(t *testing.T, eb ze.EventBus) {
	t.Helper()
	prev := eventBusPtr.Load()
	if eb == nil {
		eventBusPtr.Store(nil)
	} else {
		eventBusPtr.Store(&eb)
	}
	t.Cleanup(func() { eventBusPtr.Store(prev) })
}

func waitStaticGoroutineBaseline(baseline int) int {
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

func runStaticStage1AbortCase(t *testing.T, internal bool, runner func(net.Conn) int) {
	t.Helper()

	sentinel := newRouteManager(nil)
	prevRM := activeRouteManager.Swap(sentinel)
	t.Cleanup(func() { activeRouteManager.Store(prevRM) })

	bus := &inertCountingBus{}
	setStaticBusForTest(t, bus)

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
		t.Fatal("static runner did not exit after Stage 1 rejection")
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
		t.Fatalf("static exit code = %d, want 1", code)
	}
	if got := activeRouteManager.Load(); got != sentinel {
		t.Fatalf("Stage 1 abort clobbered activeRouteManager: got %p, want sentinel %p", got, sentinel)
	}
	if got := bus.subscribes.Load(); got != 0 {
		t.Fatalf("Stage 1 abort registered %d subscriptions, want 0", got)
	}
	if leaked := waitStaticGoroutineBaseline(baseline); leaked > 0 {
		t.Fatalf("Stage 1 abort leaked %d goroutine(s)", leaked)
	}
}

// TestRunStaticInertOnStage1Abort verifies that static starts no issuequeue,
// resolves no Loc-RIB, subscribes to no event, and preserves a
// pre-populated activeRouteManager sentinel on Stage 1 abort, and initializes
// once across normal startup and Stage 2 configure redelivery.
//
// VALIDATES: AC-1, AC-2 -- Stage 1 abort leaves activeRouteManager, EventBus,
// Loc-RIB resolution, and goroutines untouched; normal 5-stage startup with
// configure redelivery initializes once, serves show rib static, and unwinds
// cleanly on shutdown.
// PREVENTS: Pre-Stage-1 issuequeue launches, locrib.Default() calls, replay
// subscription leaks, and unconditional activeRouteManager.Store(nil) clobbers
// in static.
func TestRunStaticInertOnStage1Abort(t *testing.T) {
	// Warm up Go's lazy process-wide os/signal.loop goroutine before measuring
	// goroutine baselines in subtests.
	_, cancelWarmup := sdk.SignalContext()
	cancelWarmup()

	t.Run("stage1 abort internal", func(t *testing.T) {
		var resolves atomic.Int64
		ctx := context.Background()
		runStaticStage1AbortCase(t, true, func(conn net.Conn) int {
			return runStaticPluginWithRIB(ctx, conn, func() *locrib.RIB {
				resolves.Add(1)
				return locrib.NewRIB()
			})
		})
		if got := resolves.Load(); got != 0 {
			t.Fatalf("Stage 1 abort resolved Loc-RIB %d times, want 0", got)
		}
	})

	t.Run("stage1 abort external", func(t *testing.T) {
		var resolves atomic.Int64
		ctx := context.Background()
		runStaticStage1AbortCase(t, false, func(conn net.Conn) int {
			return runStaticPluginWithRIB(ctx, conn, func() *locrib.RIB {
				resolves.Add(1)
				return locrib.NewRIB()
			})
		})
		if got := resolves.Load(); got != 0 {
			t.Fatalf("Stage 1 abort resolved Loc-RIB %d times, want 0", got)
		}
	})

	t.Run("stage1 abort runStaticPlugin entry point", func(t *testing.T) {
		runStaticStage1AbortCase(t, true, runStaticPlugin)
	})

	t.Run("normal startup and configure redelivery", func(t *testing.T) {
		prevRM := activeRouteManager.Swap(nil)
		t.Cleanup(func() { activeRouteManager.Store(prevRM) })

		bus := &inertCountingBus{}
		setStaticBusForTest(t, bus)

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
			exitCh <- runStaticPluginWithRIB(ctx, clientConn, func() *locrib.RIB {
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
				t.Fatalf("static did not reach %s: %v", name, ctx.Err())
			}
		}

		waitStage(declared, "declare-registration")
		if _, err := mux.CallRPC(ctx, cbConfigureMethod, rpc.ConfigureInput{}); err != nil {
			t.Fatalf("Stage 2 configure failed: %v", err)
		}
		firstRM := activeRouteManager.Load()
		if firstRM == nil {
			t.Fatal("after Stage 2 configure, activeRouteManager is nil")
		}
		if got := resolves.Load(); got != 1 {
			t.Fatalf("after Stage 2 configure, resolves = %d, want 1", got)
		}
		bus.requireRuntimeSubscriptions(t, "after Stage 2 configure")

		waitStage(caps, "declare-capabilities")
		if _, err := mux.CallRPC(ctx, cbShareRegistryMethod, rpc.ShareRegistryInput{}); err != nil {
			t.Fatalf("Stage 4 share-registry failed: %v", err)
		}
		waitStage(ready, "ready")

		if _, err := mux.CallRPC(ctx, rpc.MethodRoutingActivate, struct{}{}); err != nil {
			t.Fatalf("routing-activate failed: %v", err)
		}
		if _, err := mux.CallRPC(ctx, cbPostStartupMethod, struct{}{}); err != nil {
			t.Fatalf("post-startup failed: %v", err)
		}

		// Redeliver configure and verify one-time runtime init idempotence.
		if _, err := mux.CallRPC(ctx, cbConfigureMethod, rpc.ConfigureInput{}); err != nil {
			t.Fatalf("redelivered configure failed: %v", err)
		}
		if got := activeRouteManager.Load(); got != firstRM {
			t.Fatalf("after configure redelivery, activeRouteManager changed: got %p, want %p", got, firstRM)
		}
		if got := resolves.Load(); got != 1 {
			t.Fatalf("after configure redelivery, resolves = %d, want 1", got)
		}
		bus.requireRuntimeSubscriptions(t, "after configure redelivery")

		answer, err := mux.CallAnswer(ctx, cbExecuteCmdMethod, rpc.ExecuteCommandInput{Command: cmdShowRIBProvider})
		if err != nil {
			t.Fatalf("show rib static failed: %v", err)
		}
		if answer.Type != rpc.AnswerTypeDocument {
			t.Fatalf("show rib static answer type = %q, want %q", answer.Type, rpc.AnswerTypeDocument)
		}
		var showDocs []string
		for rec := range answer.Records {
			if len(rec.Fault) != 0 {
				t.Fatalf("show rib static returned rejected row: %s", string(rec.Fault))
			}
			showDocs = append(showDocs, string(rec.Item))
		}
		if err := answer.Err(); err != nil {
			t.Fatalf("show rib static stream failed: %v", err)
		}
		if got := answer.Verdict(); got != rpc.VerdictDone {
			t.Fatalf("show rib static verdict = %q, want %q (message=%q)", got, rpc.VerdictDone, answer.Message())
		}
		if len(showDocs) != 1 {
			t.Fatalf("show rib static document count = %d, want 1", len(showDocs))
		}
		const emptyAnswer = `{"routes":[],"routes-total":0,"prefixes-total":0,"routes-selected":0}`
		if showDocs[0] != emptyAnswer {
			t.Fatalf("show rib static document = %q, want %q", showDocs[0], emptyAnswer)
		}

		_ = mux.Close() //nolint:errcheck // trigger clean shutdown

		var code int
		select {
		case code = <-exitCh:
		case <-ctx.Done():
			t.Fatalf("static did not exit cleanly: %v", ctx.Err())
		}
		serverWG.Wait()
		runnerWG.Wait()

		if code != 0 {
			t.Fatalf("static clean shutdown exit code = %d, want 0", code)
		}
		if got := activeRouteManager.Load(); got != nil {
			t.Fatalf("after shutdown, activeRouteManager = %p, want nil", got)
		}
		if got := bus.active.Load(); got != 0 {
			t.Fatalf("after shutdown, active subscriptions = %d, want 0", got)
		}
		if leaked := waitStaticGoroutineBaseline(baseline); leaked > 0 {
			t.Fatalf("after clean shutdown, leaked %d goroutine(s)", leaked)
		}
	})
}
