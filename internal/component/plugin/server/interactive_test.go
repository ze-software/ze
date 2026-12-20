// Design: docs/architecture/api/commands.md -- a command that holds a session
// Related: interactive.go -- sibling interactive registry and SessionManager

package server

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/audit"
)

// fakeInteractiveHandle is a minimal InteractiveSessionHandle for unit tests.
type fakeInteractiveHandle struct {
	limits InteractiveLimits
	ioSink InteractiveSessionIO

	mu          sync.Mutex
	inputs      [][]byte
	inputClosed bool
	resizes     [][2]int
	signals     []InteractiveSignal
	closeReason InteractiveEndReason
	closeCount  int
	closed      chan struct{}
	closeOnce   sync.Once
	exit        InteractiveExit
	waitHook    func()
	onClose     func(reason InteractiveEndReason)
}

func newFakeInteractiveHandle(limits InteractiveLimits, ioSink InteractiveSessionIO) *fakeInteractiveHandle {
	return &fakeInteractiveHandle{
		limits: limits,
		ioSink: ioSink,
		closed: make(chan struct{}),
		exit:   InteractiveExit{ExitStatus: 0, Reason: InteractiveEndExited},
	}
}

func (h *fakeInteractiveHandle) Limits() InteractiveLimits { return h.limits }

func (h *fakeInteractiveHandle) WriteInput(data []byte) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	copied := append([]byte(nil), data...)
	h.inputs = append(h.inputs, copied)
	return nil
}

func (h *fakeInteractiveHandle) CloseInput() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.inputClosed = true
	return nil
}

func (h *fakeInteractiveHandle) Resize(cols, rows int) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.resizes = append(h.resizes, [2]int{cols, rows})
	return nil
}

func (h *fakeInteractiveHandle) Signal(sig InteractiveSignal) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.signals = append(h.signals, sig)
	return nil
}

func (h *fakeInteractiveHandle) Close(reason InteractiveEndReason) error {
	var fn func(InteractiveEndReason)
	h.closeOnce.Do(func() {
		h.mu.Lock()
		h.closeReason = reason
		h.closeCount++
		fn = h.onClose
		h.mu.Unlock()
		close(h.closed)
	})
	if fn != nil {
		fn(reason)
	}
	return nil
}

func (h *fakeInteractiveHandle) Wait() InteractiveExit {
	if h.waitHook != nil {
		h.waitHook()
	} else {
		<-h.closed
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.exit
}

func (h *fakeInteractiveHandle) allInput() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var b strings.Builder
	for _, chunk := range h.inputs {
		b.Write(chunk)
	}
	return b.String()
}

func (h *fakeInteractiveHandle) inputWasClosed() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.inputClosed
}

func (h *fakeInteractiveHandle) closedWith() (InteractiveEndReason, int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.closeReason, h.closeCount
}

type recordingInteractiveAuthz struct {
	mu       sync.Mutex
	allow    bool
	commands []string
	readOnly []bool
}

func (a *recordingInteractiveAuthz) Authorize(_, _, cmd string, readOnly bool) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.commands = append(a.commands, cmd)
	a.readOnly = append(a.readOnly, readOnly)
	return a.allow
}

// TestRegisterInteractiveRequiresOneShotForm checks that registering an
// interactive command rejects missing or unknown one-shot forms, empty
// prefixes, nil handlers, empty plugin commands, and duplicates, and accepts
// InteractiveOneShotBounded.
//
// VALIDATES: spec-container-5-shell AC-19 (registry half).
// PREVENTS: an interactive command entering the registry without a declared
// one-shot form.
func TestRegisterInteractiveRequiresOneShotForm(t *testing.T) {
	const prefix = "request test interactive register"
	t.Cleanup(func() { UnregisterInteractiveHandler(prefix) })

	noop := func(_ context.Context, _ *Server, _ InteractiveRequest, ioSink InteractiveSessionIO) (InteractiveSessionHandle, error) {
		return newFakeInteractiveHandle(DefaultInteractiveLimits(), ioSink), nil
	}

	if err := RegisterInteractiveHandler(prefix, "", noop); err == nil {
		t.Fatal("empty one-shot form was accepted, want error")
	}
	if err := RegisterInteractiveHandler(prefix, "streaming-only", noop); err == nil {
		t.Fatal("unknown one-shot form was accepted, want error")
	}
	if err := RegisterInteractiveHandler("", InteractiveOneShotBounded, noop); err == nil {
		t.Fatal("empty prefix was accepted, want error")
	}
	if err := RegisterInteractiveHandler(prefix, InteractiveOneShotBounded, nil); err == nil {
		t.Fatal("nil handler was accepted, want error")
	}
	if err := RegisterPluginInteractiveHandler(prefix, InteractiveOneShotBounded, "", noop); err == nil {
		t.Fatal("empty plugin command was accepted, want error")
	}

	if err := RegisterInteractiveHandler(prefix, InteractiveOneShotBounded, noop); err != nil {
		t.Fatalf("RegisterInteractiveHandler valid: %v", err)
	}
	if err := RegisterInteractiveHandler(prefix, InteractiveOneShotBounded, noop); err == nil {
		t.Fatal("duplicate registration was accepted, want error")
	}

	oneShot, ok := InteractiveOneShot(prefix)
	if !ok {
		t.Fatal("InteractiveOneShot returned ok=false, want true")
	}
	if oneShot != InteractiveOneShotBounded {
		t.Fatalf("InteractiveOneShot = %q, want %q", oneShot, InteractiveOneShotBounded)
	}
	if !IsInteractiveCommand(prefix + " name web") {
		t.Fatal("IsInteractiveCommand returned false for registered prefix")
	}
	if IsInteractiveCommand("show unrelated command") {
		t.Fatal("IsInteractiveCommand returned true for unrelated command")
	}
}

// TestSessionRouteAuthorizesAsStateChanging proves the session route always
// authorizes with readOnly=false, accounts for refused commands, rejects pipe
// chains on live sessions, and records session-start/session-end audit entries
// without storing session bytes.
//
// VALIDATES: spec-container-5-shell AC-9 (authorization, accounting, audit).
// PREVENTS: interactive commands reusing read-only streaming authorization or
// logging session keystrokes into the audit log.
func TestSessionRouteAuthorizesAsStateChanging(t *testing.T) {
	const prefix = "show test interactive authz"
	const secretBytes = "SECRET-SESSION-KEYSTROKES"

	var lastHandle *fakeInteractiveHandle
	err := RegisterInteractiveHandler(prefix, InteractiveOneShotBounded, func(_ context.Context, _ *Server, _ InteractiveRequest, ioSink InteractiveSessionIO) (InteractiveSessionHandle, error) {
		h := newFakeInteractiveHandle(DefaultInteractiveLimits(), ioSink)
		lastHandle = h
		return h, nil
	})
	if err != nil {
		t.Fatalf("RegisterInteractiveHandler: %v", err)
	}
	t.Cleanup(func() { UnregisterInteractiveHandler(prefix) })

	srv, err := NewServer(&ServerConfig{}, nil)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	t.Cleanup(srv.Stop)

	d := srv.Dispatcher()
	// Intentionally mark the builtin ReadOnly=true to prove interactive
	// dispatch still forces readOnly=false.
	defs := []command.ArgDef{
		commandtest.Must(command.NewStringArg("name", nil, nil, command.ArgOptions{})),
	}
	if err := d.RegisterWithOptions(prefix, func(_ *CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		return nil, errors.New("builtin handler must not run for interactive command")
	}, "test interactive", RegisterOptions{ReadOnly: true, ArgDefs: defs}); err != nil {
		t.Fatalf("RegisterWithOptions: %v", err)
	}

	authz := &recordingInteractiveAuthz{allow: false}
	acct := &fakeAccountant{}
	auditLog, err := audit.NewMemory(audit.MinMaxEntries)
	if err != nil {
		t.Fatalf("audit.NewMemory: %v", err)
	}
	d.SetAuthorizer(authz)
	d.SetAccountingHook(acct)
	d.SetAuditRecorder(auditLog)

	ctx := &CommandContext{
		Server:     srv,
		Username:   "readonly-op",
		RemoteAddr: "192.0.2.10:2222",
		Surface:    audit.SSH,
		Sender:     plugin.OperatorSender(),
	}

	// 1. Live session denied -> readOnly=false, accounted START+STOP, audit denied.
	if _, openErr := srv.Sessions().Open(ctx, InteractiveOpenOptions{CommandLine: prefix + " name web"}); !errors.Is(openErr, ErrUnauthorized) {
		t.Fatalf("denied Open error = %v, want ErrUnauthorized", openErr)
	}
	if len(authz.readOnly) != 1 || authz.readOnly[0] {
		t.Fatalf("live authz readOnly = %v, want [false]", authz.readOnly)
	}
	if len(acct.starts) != 1 || len(acct.stops) != 1 {
		t.Fatalf("denied Open accounting starts=%d stops=%d, want 1 and 1", len(acct.starts), len(acct.stops))
	}

	// 2. One-shot Dispatch denied even though builtin is ReadOnly=true.
	if _, dispErr := d.Dispatch(ctx, prefix+" name web"); !errors.Is(dispErr, ErrUnauthorized) {
		t.Fatalf("denied Dispatch error = %v, want ErrUnauthorized", dispErr)
	}
	if len(authz.readOnly) != 2 || authz.readOnly[1] {
		t.Fatalf("dispatch authz readOnly = %v, want [false, false]", authz.readOnly)
	}
	if len(acct.starts) != 2 || len(acct.stops) != 2 {
		t.Fatalf("denied Dispatch accounting starts=%d stops=%d, want 2 and 2", len(acct.starts), len(acct.stops))
	}

	// 3. Allowed live session records session-start before output and session-end
	// with metadata only (never session bytes).
	authz.allow = true
	var gotOut strings.Builder
	sess, err := srv.Sessions().Open(ctx, InteractiveOpenOptions{
		CommandLine: prefix + " name web",
		Output: func(_ InteractiveStream, data []byte) error {
			// Verify session-start was already recorded before first byte flows.
			entries := auditLog.Query(audit.Filter{Action: audit.ActionSessionStart})
			foundStart := false
			for _, e := range entries {
				if e.Outcome == audit.OutcomeSuccess {
					foundStart = true
					break
				}
			}
			if !foundStart {
				t.Error("output byte delivered before session-start audit entry was recorded")
			}
			gotOut.Write(data)
			return nil
		},
	})
	if err != nil {
		t.Fatalf("allowed Open: %v", err)
	}
	if err := sess.WriteInput([]byte(secretBytes)); err != nil {
		t.Fatalf("WriteInput: %v", err)
	}
	if err := lastHandle.ioSink.WriteOutput(InteractiveStreamStdout, []byte(secretBytes)); err != nil {
		t.Fatalf("WriteOutput: %v", err)
	}
	if gotOut.String() != secretBytes {
		t.Fatalf("output = %q, want %q", gotOut.String(), secretBytes)
	}
	if err := sess.Close(InteractiveEndExited); err != nil {
		t.Fatalf("Close: %v", err)
	}

	// Pipe chains are refused on live sessions.
	if _, pipeErr := srv.Sessions().Open(ctx, InteractiveOpenOptions{CommandLine: prefix + " name web | json"}); pipeErr == nil {
		t.Fatal("pipe chain on live interactive session was accepted, want error")
	}

	allEntries := auditLog.Query(audit.Filter{})
	var sawStartOK, sawEndOK, sawDenied bool
	for _, e := range allEntries {
		if strings.Contains(e.Detail, secretBytes) {
			t.Fatalf("audit entry leaked session bytes: %+v", e)
		}
		if e.Action == audit.ActionSessionStart && e.Outcome == audit.OutcomeDenied {
			sawDenied = true
		}
		if e.Action == audit.ActionSessionStart && e.Outcome == audit.OutcomeSuccess {
			sawStartOK = true
		}
		if e.Action == audit.ActionSessionEnd && e.Outcome == audit.OutcomeSuccess {
			sawEndOK = true
			if !strings.Contains(e.Detail, "reason=exited") {
				t.Errorf("session-end detail %q missing reason=exited", e.Detail)
			}
			if !strings.Contains(e.Detail, "bytes-in=") || !strings.Contains(e.Detail, "bytes-out=") {
				t.Errorf("session-end detail %q missing byte counts", e.Detail)
			}
		}
	}
	if !sawDenied || !sawStartOK || !sawEndOK {
		t.Fatalf("audit flags denied=%v start=%v end=%v, want all true (entries=%+v)", sawDenied, sawStartOK, sawEndOK, allEntries)
	}
}

// TestInteractiveClosedSetParsers verifies that every member of the closed
// end-reason, stream, and signal enums round-trips and unknown values refuse.
//
// VALIDATES: spec-container-5-shell session message closed sets.
// PREVENTS: silent acceptance of unknown end reasons, streams, or signals.
func TestInteractiveClosedSetParsers(t *testing.T) {
	reasons := []InteractiveEndReason{
		InteractiveEndExited, InteractiveEndSignaled, InteractiveEndClientClosed,
		InteractiveEndIdleTimeout, InteractiveEndAbsoluteTimeout, InteractiveEndDaemonStopping,
		InteractiveEndPluginStopped, InteractiveEndOperatorClosed, InteractiveEndContainerStopped,
		InteractiveEndError,
	}
	for _, r := range reasons {
		parsed, err := ParseInteractiveEndReason(r.String())
		if err != nil || parsed != r {
			t.Errorf("ParseInteractiveEndReason(%q) = (%v, %v), want (%v, nil)", r.String(), parsed, err, r)
		}
	}
	if _, err := ParseInteractiveEndReason("bogus"); err == nil {
		t.Error("unknown end reason was accepted")
	}

	streams := []InteractiveStream{InteractiveStreamPTY, InteractiveStreamStdout, InteractiveStreamStderr}
	for _, s := range streams {
		parsed, err := ParseInteractiveStream(s.String())
		if err != nil || parsed != s {
			t.Errorf("ParseInteractiveStream(%q) = (%v, %v), want (%v, nil)", s.String(), parsed, err, s)
		}
	}
	if _, err := ParseInteractiveStream("stdin"); err == nil {
		t.Error("unknown stream was accepted")
	}

	signals := []InteractiveSignal{
		InteractiveSignalHUP, InteractiveSignalINT, InteractiveSignalQUIT,
		InteractiveSignalTERM, InteractiveSignalKILL, InteractiveSignalUSR1,
		InteractiveSignalUSR2, InteractiveSignalWINCH, InteractiveSignalSTOP,
		InteractiveSignalCONT,
	}
	for _, sig := range signals {
		parsed, err := ParseInteractiveSignal(sig.String())
		if err != nil || parsed != sig {
			t.Errorf("ParseInteractiveSignal(%q) = (%v, %v), want (%v, nil)", sig.String(), parsed, err, sig)
		}
	}
	if _, err := ParseInteractiveSignal("BOGUS"); err == nil {
		t.Error("unknown signal was accepted")
	}
}
