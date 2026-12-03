// Design: docs/architecture/api/process-protocol.md -- Stage 1 abort inertness proof for bgp-healthcheck
// Related: healthcheck.go -- runHealthcheckPlugin lifecycle

package healthcheck

import (
	"encoding/json"
	"net"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	inertRunnerDeadline = 5 * time.Second
	inertGoroutineWait  = 500 * time.Millisecond
	inertGoroutinePoll  = 5 * time.Millisecond
)

// TestRunHealthcheckPluginInertOnStage1Abort verifies that runHealthcheckPlugin
// exits 1 with zero leaked goroutines when Stage 1 declare-registration is
// rejected.
//
// VALIDATES: AC-1 -- bgp-healthcheck starts no issuequeue worker or probe loop
// before Stage 1 succeeds.
// PREVENTS: Stage 1 startup aborts leaking issuequeue goroutines.
func TestRunHealthcheckPluginInertOnStage1Abort(t *testing.T) {
	_, cancelWarmup := sdk.SignalContext()
	cancelWarmup()

	for _, mode := range []struct {
		name    string
		bridged bool
	}{
		{name: "internal", bridged: true},
		{name: "external", bridged: false},
	} {
		t.Run(mode.name, func(t *testing.T) {
			assertHealthcheckStage1AbortInert(t, mode.bridged)
		})
	}
}

func assertHealthcheckStage1AbortInert(t *testing.T, bridged bool) {
	t.Helper()

	baseline := runtime.NumGoroutine()
	serverConn, clientConn := net.Pipe()
	runnerConn := clientConn
	var bridge *rpc.DirectBridge
	if bridged {
		bridge = rpc.NewDirectBridge()
		runnerConn = rpc.NewBridgedConn(clientConn, bridge)
	}
	defer func() {
		if bridge != nil {
			bridge.CloseCallbacks()
		}
		_ = serverConn.Close() //nolint:errcheck // best-effort test cleanup
		_ = clientConn.Close() //nolint:errcheck // best-effort test cleanup
	}()

	errCh := make(chan error, 1)
	methodCh := make(chan string, 1)
	var serverWG sync.WaitGroup
	serverWG.Go(func() {
		method, err := rejectHealthcheckStage1(serverConn)
		methodCh <- method
		errCh <- err
	})

	exitCh := make(chan int, 1)
	var runnerWG sync.WaitGroup
	runnerWG.Go(func() {
		exitCh <- runHealthcheckPlugin(runnerConn)
	})

	timer := time.NewTimer(inertRunnerDeadline)
	defer timer.Stop()

	var exitCode int
	select {
	case exitCode = <-exitCh:
	case <-timer.C:
		_ = serverConn.Close() //nolint:errcheck // force unblock timed-out runner
		_ = clientConn.Close() //nolint:errcheck // force unblock timed-out runner
		t.Fatalf("runHealthcheckPlugin did not exit within %v after Stage 1 rejection", inertRunnerDeadline)
	}

	if bridge != nil {
		bridge.CloseCallbacks()
	}
	_ = serverConn.Close() //nolint:errcheck // unblock server cleanup
	_ = clientConn.Close() //nolint:errcheck // close client pipe
	serverWG.Wait()
	runnerWG.Wait()

	if err := <-errCh; err != nil {
		t.Fatalf("Stage 1 server exchange failed: %v", err)
	}
	if method := <-methodCh; method != rpc.MethodDeclareRegistration {
		t.Fatalf("first RPC method = %q, want %q", method, rpc.MethodDeclareRegistration)
	}
	if exitCode != 1 {
		t.Fatalf("exit code = %d, want 1", exitCode)
	}
	if leaked := waitForHealthcheckGoroutineBaseline(baseline); leaked > 0 {
		t.Fatalf("Stage 1 abort leaked %d goroutine(s) (baseline=%d, after=%d)", leaked, baseline, baseline+leaked)
	}
}

func rejectHealthcheckStage1(conn net.Conn) (string, error) {
	if err := conn.SetDeadline(time.Now().Add(inertRunnerDeadline)); err != nil {
		return "", err
	}
	line, err := rpc.NewFrameReader(conn).Read()
	if err != nil {
		return "", err
	}
	id, method, _, err := rpc.ParseLine(line)
	if err != nil {
		return "", err
	}
	frame := rpc.FormatError(id, json.RawMessage(`{"code":"stage1-aborted","message":"stage 1 rejected"}`))
	writeErr := rpc.NewFrameWriter(conn).Write(frame)
	_ = conn.Close() //nolint:errcheck // teardown after Stage 1 rejection
	return method, writeErr
}

func waitForHealthcheckGoroutineBaseline(baseline int) int {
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
