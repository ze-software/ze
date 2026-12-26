// Design: docs/architecture/api/commands.md -- a command that holds a session
// Related: interactive.go -- SessionManager.Stop and Server.OnStop integration

package server

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"

	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/audit"
)

// TestSessionsEndAtServerStop proves the Server.OnStop hook ends every active
// session with InteractiveEndDaemonStopping, waits for every relay to finish,
// stays safe across concurrent/second Stop calls, and refuses new sessions
// after Stop begins.
//
// VALIDATES: spec-container-5-shell AC-14 (stop-hook half) and concurrent
// second-signal safety.
// PREVENTS: session relays or processes outliving daemon stop.
func TestSessionsEndAtServerStop(t *testing.T) {
	const prefix = "request test interactive stop"

	var relaysFinished atomic.Int32
	var handles []*fakeInteractiveHandle
	var handlesMu sync.Mutex

	err := dispatch.RegisterInteractiveHandler(prefix, dispatch.InteractiveOneShotBounded, func(_ context.Context, _ dispatch.Runtime, _ dispatch.InteractiveRequest, ioSink dispatch.InteractiveSessionIO) (dispatch.InteractiveSessionHandle, error) {
		h := newFakeInteractiveHandle(dispatch.DefaultInteractiveLimits(), ioSink)
		h.waitHook = func() {
			<-h.closed
			relaysFinished.Add(1)
		}
		handlesMu.Lock()
		handles = append(handles, h)
		handlesMu.Unlock()
		return h, nil
	})
	if err != nil {
		t.Fatalf("RegisterInteractiveHandler: %v", err)
	}
	t.Cleanup(func() { dispatch.UnregisterInteractiveHandler(prefix) })

	srv, err := NewServer(&ServerConfig{}, nil)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	auditLog, err := audit.NewMemory(audit.MinMaxEntries)
	if err != nil {
		t.Fatalf("audit.NewMemory: %v", err)
	}
	srv.Dispatcher().SetAuditRecorder(auditLog)

	ctx := &dispatch.CommandContext{Server: srv, Username: "op", Surface: audit.SSH, Sender: plugin.OperatorSender()}
	s1, err := srv.Sessions().Open(ctx, dispatch.InteractiveOpenOptions{CommandLine: prefix})
	if err != nil {
		t.Fatalf("Open 1: %v", err)
	}
	s2, err := srv.Sessions().Open(ctx, dispatch.InteractiveOpenOptions{CommandLine: prefix})
	if err != nil {
		t.Fatalf("Open 2: %v", err)
	}
	if got := srv.Sessions().ActiveCount(); got != 2 {
		t.Fatalf("ActiveCount = %d, want 2", got)
	}

	// Simulate two concurrent Stop calls (e.g., second signal during stop).
	var stopWG sync.WaitGroup
	stopWG.Add(2)
	go func() {
		defer stopWG.Done()
		srv.Stop()
	}()
	go func() {
		defer stopWG.Done()
		srv.Stop()
	}()
	stopWG.Wait()

	if got := relaysFinished.Load(); got != 2 {
		t.Fatalf("relaysFinished = %d, want 2", got)
	}
	if got := srv.Sessions().ActiveCount(); got != 0 {
		t.Fatalf("ActiveCount after Stop = %d, want 0", got)
	}
	if reason := s1.Wait().Reason; reason != dispatch.InteractiveEndDaemonStopping {
		t.Errorf("session 1 exit reason = %s, want %s", reason, dispatch.InteractiveEndDaemonStopping)
	}
	if reason := s2.Wait().Reason; reason != dispatch.InteractiveEndDaemonStopping {
		t.Errorf("session 2 exit reason = %s, want %s", reason, dispatch.InteractiveEndDaemonStopping)
	}

	ended := auditLog.Query(audit.Filter{Action: audit.ActionSessionEnd})
	if len(ended) != 2 {
		t.Fatalf("session-end audit entries = %d, want 2", len(ended))
	}
	if _, lateErr := srv.Sessions().Open(ctx, dispatch.InteractiveOpenOptions{CommandLine: prefix}); lateErr == nil {
		t.Fatal("Open after Stop succeeded, want refusal")
	}
}
