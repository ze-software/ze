// Design: docs/architecture/api/process-protocol.md -- Stage 1 abort inertness for l2tp-auth-radius
// Related: register.go -- runPlugin EventBus subscription deferral and guarded teardown

package l2tpauthradius

import (
	"context"
	"encoding/json"
	"net"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/radius"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	inertStage1Timeout  = 5 * time.Second
	inertGoroutineWait  = 500 * time.Millisecond
	inertGoroutinePoll  = 5 * time.Millisecond
	inertCallbackConfig = "ze-plugin-callback:configure"
	inertCallbackReg    = "ze-plugin-callback:share-registry"
	inertReportCode     = "doctor-l2tp-auth-radius-inert-sentinel"
	inertReportSubject  = "sentinel-subject"
)

// countingEventBus tracks both cumulative Subscribe calls and currently active
// subscriptions so Stage 1 abort tests can prove zero subscriptions happened
// and normal-start tests can prove Stage 2 redelivery does not double-subscribe.
type countingEventBus struct {
	mu         sync.Mutex
	next       uint64
	subCalls   int
	activeSubs map[uint64]string
}

func newCountingEventBus() *countingEventBus {
	return &countingEventBus{activeSubs: make(map[uint64]string)}
}

func (b *countingEventBus) Subscribe(namespace, event string, _ func(any)) func() {
	b.mu.Lock()
	b.subCalls++
	b.next++
	id := b.next
	b.activeSubs[id] = namespace + "/" + event
	b.mu.Unlock()
	return func() {
		b.mu.Lock()
		delete(b.activeSubs, id)
		b.mu.Unlock()
	}
}

func (b *countingEventBus) Emit(_, _ string, _ any) (int, error) {
	return 0, nil
}

func (b *countingEventBus) counts() (subCalls, active int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.subCalls, len(b.activeSubs)
}

// TestRunL2TPAuthRadiusInertOnStage1Abort verifies that runPlugin preserves its
// pre-Stage-1 !p.IsInternal() refusal, performs zero EventBus subscriptions and
// zero global teardown (authInstance client, report source) on internal Stage 1
// abort, and subscribes once (even across Stage 2 redelivery) and unsubscribes
// cleanly on normal startup and shutdown.
//
// VALIDATES: AC-1, AC-2 -- external mode refuses before Stage 1 with exit 1;
// internal Stage 1 abort leaves EventBus subscribe count at 0 and sentinel
// authInstance/report globals untouched; normal start + Stage 2 redelivery
// subscribes once and tears down cleanly.
// PREVENTS: Pre-Stage-1 EventBus subscriptions and unconditional defer calls to
// retireAuthClient, closeCoAListener, report.ClearSource, and retireAccounting.
func TestRunL2TPAuthRadiusInertOnStage1Abort(t *testing.T) {
	_, cancelWarmup := sdk.SignalContext()
	cancelWarmup()

	t.Run("external-mode-refused-before-stage1", func(t *testing.T) {
		bus := newCountingEventBus()
		restoreBus := installCountingBus(t, bus)
		defer restoreBus()

		serverConn, clientConn := net.Pipe()
		exitCh := make(chan int, 1)
		var wg sync.WaitGroup
		wg.Go(func() {
			exitCh <- runPlugin(clientConn)
		})

		select {
		case code := <-exitCh:
			if code != 1 {
				t.Fatalf("external runPlugin exit code = %d, want 1", code)
			}
		case <-time.After(inertStage1Timeout):
			_ = serverConn.Close() //nolint:errcheck // unblock timed-out runner
			_ = clientConn.Close() //nolint:errcheck // unblock timed-out runner
			t.Fatal("external runPlugin did not exit promptly")
		}
		_ = serverConn.Close() //nolint:errcheck // cleanup pipe
		_ = clientConn.Close() //nolint:errcheck // cleanup pipe
		wg.Wait()

		subCalls, active := bus.counts()
		if subCalls != 0 {
			t.Fatalf("external refusal called Subscribe %d time(s), want 0", subCalls)
		}
		if active != 0 {
			t.Fatalf("external refusal left %d active subscription(s), want 0", active)
		}
	})

	t.Run("internal-stage1-abort-is-inert", func(t *testing.T) {
		bus := newCountingEventBus()
		restoreBus := installCountingBus(t, bus)
		defer restoreBus()

		// Install a sentinel auth client and a sentinel report warning under
		// source Name to prove Stage 1 abort runs neither retireAuthClient nor
		// report.ClearSource(Name).
		sentinelClient, err := radius.NewClient(radius.ClientConfig{
			Servers: []radius.Server{{Address: "127.0.0.1:1812", SharedKey: []byte("sentinel-key")}},
			Timeout: time.Second,
			Retries: 1,
		})
		if err != nil {
			t.Fatalf("create sentinel RADIUS client: %v", err)
		}
		prevClient := authInstance.swapClient(sentinelClient, "sentinel-nas", "127.0.0.1:1812", nil, "")
		t.Cleanup(func() {
			if cur := authInstance.swapClient(prevClient, "", "", nil, ""); cur != nil && cur != prevClient {
				_ = cur.Close() //nolint:errcheck // test cleanup
			}
			report.ClearWarning(Name, inertReportCode, inertReportSubject)
		})

		report.RaiseWarning(Name, inertReportCode, inertReportSubject, "sentinel warning")

		baseline := runtime.NumGoroutine()
		exitCode := driveAuthRadiusStage1Abort(t)
		if exitCode != 1 {
			t.Fatalf("internal Stage 1 abort exit code = %d, want 1", exitCode)
		}

		subCalls, active := bus.counts()
		if subCalls != 0 {
			t.Fatalf("Stage 1 abort called Subscribe %d time(s), want 0", subCalls)
		}
		if active != 0 {
			t.Fatalf("Stage 1 abort left %d active subscription(s), want 0", active)
		}

		authInstance.mu.RLock()
		gotClient := authInstance.client
		authInstance.mu.RUnlock()
		if gotClient != sentinelClient {
			t.Fatalf("authInstance.client = %p, want sentinel %p preserved", gotClient, sentinelClient)
		}

		if !hasReportWarning(Name, inertReportCode, inertReportSubject) {
			t.Fatal("Stage 1 abort cleared sentinel report warning via report.ClearSource")
		}

		if leaked := waitForAuthRadiusGoroutines(baseline, inertGoroutineWait); leaked > 0 {
			t.Fatalf("Stage 1 abort leaked %d goroutine(s) (baseline=%d)", leaked, baseline)
		}
	})

	t.Run("normal-start-redeliver-and-shutdown", func(t *testing.T) {
		bus := newCountingEventBus()
		restoreBus := installCountingBus(t, bus)
		defer restoreBus()

		baseline := runtime.NumGoroutine()
		serverConn, clientConn := net.Pipe()
		bridge := rpc.NewDirectBridge()
		mux := rpc.NewMuxConn(rpc.NewConn(serverConn, serverConn))

		ctx, cancel := context.WithTimeout(context.Background(), inertStage1Timeout)
		defer cancel()

		exitCh := make(chan int, 1)
		var wg sync.WaitGroup
		wg.Go(func() {
			exitCh <- runPlugin(rpc.NewBridgedConn(clientConn, bridge))
		})
		t.Cleanup(func() {
			bridge.CloseCallbacks()
			_ = mux.Close()        //nolint:errcheck // best-effort test cleanup
			_ = serverConn.Close() //nolint:errcheck // best-effort test cleanup
			_ = clientConn.Close() //nolint:errcheck // best-effort test cleanup
			wg.Wait()
		})

		req := waitAuthRadiusRequest(t, ctx, mux)
		if req.Method != rpc.MethodDeclareRegistration {
			t.Fatalf("stage 1 method = %q, want %q", req.Method, rpc.MethodDeclareRegistration)
		}
		// Before Stage 2 configure runs, zero EventBus subscriptions exist.
		if subCalls, _ := bus.counts(); subCalls != 0 {
			t.Fatalf("Subscribe called %d time(s) before Stage 2 configure, want 0", subCalls)
		}
		if err := mux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}); err != nil {
			t.Fatalf("send stage 1 reply: %v", err)
		}

		cfgInput := &rpc.ConfigureInput{
			Sections: []rpc.ConfigSection{{Root: configRootL2TP, Data: "{}"}},
		}
		if _, err := mux.CallRPC(ctx, inertCallbackConfig, cfgInput); err != nil {
			t.Fatalf("stage 2 configure: %v", err)
		}
		firstSubCalls, firstActive := bus.counts()
		if firstSubCalls == 0 {
			t.Fatal("expected EventBus subscriptions after Stage 2 configure, got 0")
		}
		if firstActive != firstSubCalls {
			t.Fatalf("active subscriptions = %d, want %d", firstActive, firstSubCalls)
		}

		req = waitAuthRadiusRequest(t, ctx, mux)
		if err := mux.SendResult(ctx, req.ID, struct{}{}); err != nil {
			t.Fatalf("send stage 3 reply: %v", err)
		}
		if _, err := mux.CallRPC(ctx, inertCallbackReg, &rpc.ShareRegistryInput{}); err != nil {
			t.Fatalf("stage 4 share-registry: %v", err)
		}
		req = waitAuthRadiusRequest(t, ctx, mux)
		if err := mux.SendResult(ctx, req.ID, struct{}{}); err != nil {
			t.Fatalf("send stage 5 reply: %v", err)
		}
		if _, err := bridge.SendCallback(ctx, rpc.MethodRuntimeReady, nil); err != nil {
			t.Fatalf("runtime-ready barrier: %v", err)
		}

		// Redeliver Stage 2 configure and verify no duplicate subscriptions.
		rawCfg, err := json.Marshal(cfgInput)
		if err != nil {
			t.Fatalf("marshal configure input: %v", err)
		}
		if _, err := bridge.SendCallback(ctx, inertCallbackConfig, rawCfg); err != nil {
			t.Fatalf("redelivered configure: %v", err)
		}
		afterSubCalls, afterActive := bus.counts()
		if afterSubCalls != firstSubCalls {
			t.Fatalf("redelivered configure added subscriptions (%d -> %d)", firstSubCalls, afterSubCalls)
		}
		if afterActive != firstActive {
			t.Fatalf("active subscriptions changed on redelivery (%d -> %d)", firstActive, afterActive)
		}

		bridge.CloseCallbacks()
		_ = mux.Close()        //nolint:errcheck // trigger clean plugin shutdown
		_ = serverConn.Close() //nolint:errcheck // trigger clean plugin shutdown
		_ = clientConn.Close() //nolint:errcheck // trigger clean plugin shutdown

		select {
		case code := <-exitCh:
			if code != 0 {
				t.Fatalf("runPlugin clean shutdown exit code = %d, want 0", code)
			}
		case <-ctx.Done():
			t.Fatal("runPlugin did not exit after connection close")
		}
		wg.Wait()

		if _, finalActive := bus.counts(); finalActive != 0 {
			t.Fatalf("clean shutdown left %d active subscription(s), want 0", finalActive)
		}
		if leaked := waitForAuthRadiusGoroutines(baseline, inertGoroutineWait); leaked > 0 {
			t.Fatalf("clean shutdown after Stage 2 redelivery leaked %d goroutine(s)", leaked)
		}
	})
}

func installCountingBus(t *testing.T, bus *countingEventBus) func() {
	t.Helper()
	eventBusMu.Lock()
	previous := storedBus
	eventBusMu.Unlock()
	reg := registry.Lookup(Name)
	if reg == nil {
		t.Fatalf("missing plugin registration %q", Name)
	}
	reg.ConfigureEventBus(bus)
	return func() {
		reg.ConfigureEventBus(previous)
	}
}

func hasReportWarning(source, code, subject string) bool {
	warnings := report.Warnings()
	for i := range warnings {
		w := &warnings[i]
		if w.Source != source {
			continue
		}
		if w.Code != code {
			continue
		}
		if w.Subject == subject {
			return true
		}
	}
	return false
}

func driveAuthRadiusStage1Abort(t *testing.T) int {
	t.Helper()
	serverConn, clientConn := net.Pipe()
	bridge := rpc.NewDirectBridge()
	conn := rpc.NewBridgedConn(clientConn, bridge)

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
		exitCh <- runPlugin(conn)
	})

	timer := time.NewTimer(inertStage1Timeout)
	defer timer.Stop()

	var exitCode int
	select {
	case exitCode = <-exitCh:
	case <-timer.C:
		bridge.CloseCallbacks()
		_ = serverConn.Close() //nolint:errcheck // unblock timed-out runner
		_ = clientConn.Close() //nolint:errcheck // unblock timed-out runner
		t.Fatal("runPlugin did not exit after Stage 1 abort")
	}

	bridge.CloseCallbacks()
	_ = serverConn.Close() //nolint:errcheck // ensure pipe closed
	_ = clientConn.Close() //nolint:errcheck // ensure pipe closed
	serverWG.Wait()
	runnerWG.Wait()
	return exitCode
}

func waitAuthRadiusRequest(t *testing.T, ctx context.Context, mux *rpc.MuxConn) *rpc.Request {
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

func waitForAuthRadiusGoroutines(baseline int, wait time.Duration) int {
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
