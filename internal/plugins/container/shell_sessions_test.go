// Design: docs/architecture/container/runtime.md -- shell session table, lifecycle, drain, doctor checks, and metrics

package container

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

type fakeShellSessionBridge struct {
	mu       sync.Mutex
	onInput  func(data []byte, eof bool) error
	onResize func(cols, rows int) error
	onSignal func(signal string) error
	onClose  func(reason string) error
	outputs  []fakeShellOutput
	exit     *sdk.InteractiveExit
	exitCh   chan sdk.InteractiveExit
}

type fakeShellOutput struct {
	stream string
	data   string
}

func newFakeShellSessionBridge() *fakeShellSessionBridge {
	return &fakeShellSessionBridge{exitCh: make(chan sdk.InteractiveExit, 1)}
}

func (b *fakeShellSessionBridge) OnInput(fn func(data []byte, eof bool) error) {
	b.mu.Lock()
	b.onInput = fn
	b.mu.Unlock()
}

func (b *fakeShellSessionBridge) OnResize(fn func(cols, rows int) error) {
	b.mu.Lock()
	b.onResize = fn
	b.mu.Unlock()
}

func (b *fakeShellSessionBridge) OnSignal(fn func(signal string) error) {
	b.mu.Lock()
	b.onSignal = fn
	b.mu.Unlock()
}

func (b *fakeShellSessionBridge) OnClose(fn func(reason string) error) {
	b.mu.Lock()
	b.onClose = fn
	b.mu.Unlock()
}

func (b *fakeShellSessionBridge) WriteOutput(stream string, data []byte) error {
	b.mu.Lock()
	b.outputs = append(b.outputs, fakeShellOutput{stream: stream, data: string(data)})
	b.mu.Unlock()
	return nil
}

func (b *fakeShellSessionBridge) SendExit(exit sdk.InteractiveExit) error {
	b.mu.Lock()
	cp := exit
	b.exit = &cp
	b.mu.Unlock()
	select {
	case b.exitCh <- exit:
	default:
	}
	return nil
}

func (b *fakeShellSessionBridge) sendInput(data []byte, eof bool) error {
	b.mu.Lock()
	fn := b.onInput
	b.mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn(data, eof)
}

type fakeShellProcess struct {
	mu       sync.Mutex
	procPID  int
	inBuf    bytes.Buffer
	inClosed bool
	survived bool
	reasons  []string
	exitCh   chan shellExitResult
	exitOnce sync.Once
	onTerm   func(reason string)
}

func newFakeShellProcess(pid int) *fakeShellProcess {
	return &fakeShellProcess{
		procPID: pid,
		exitCh:  make(chan shellExitResult, 1),
	}
}

func (p *fakeShellProcess) pid() int { return p.procPID }

func (p *fakeShellProcess) writeInput(data []byte) error {
	p.mu.Lock()
	_, err := p.inBuf.Write(data)
	p.mu.Unlock()
	return err
}

func (p *fakeShellProcess) closeInput() error {
	p.mu.Lock()
	p.inClosed = true
	p.mu.Unlock()
	return nil
}

func (p *fakeShellProcess) resize(_, _ int) error { return nil }
func (p *fakeShellProcess) signal(string) error   { return nil }

func (p *fakeShellProcess) terminate(reason string, _ time.Duration) bool {
	p.mu.Lock()
	p.reasons = append(p.reasons, reason)
	surv := p.survived
	cb := p.onTerm
	p.mu.Unlock()
	if cb != nil {
		cb(reason)
	}
	p.finish(shellExitResult{reason: reason})
	return surv
}

func (p *fakeShellProcess) finish(res shellExitResult) {
	p.exitOnce.Do(func() {
		p.exitCh <- res
	})
}

func (p *fakeShellProcess) wait() shellExitResult {
	return <-p.exitCh
}

type fakeShellLauncher struct {
	mu       sync.Mutex
	nextPID  int
	err      error
	procs    []*fakeShellProcess
	survived bool
	onTerm   func(reason string)
	onStart  func(spec shellLaunchSpec, proc *fakeShellProcess)
}

func (l *fakeShellLauncher) start(_ context.Context, spec shellLaunchSpec) (shellProcess, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.err != nil {
		return nil, l.err
	}
	l.nextPID++
	p := newFakeShellProcess(1000 + l.nextPID)
	p.survived = l.survived
	p.onTerm = l.onTerm
	l.procs = append(l.procs, p)
	if l.onStart != nil {
		l.onStart(spec, p)
	}
	return p, nil
}

func setupRunningContainerForShell(t *testing.T, names ...string) *supervisor {
	t.Helper()
	lib := &fakeLibrary{events: &eventLog{}}
	store := &fakeStore{}
	store.setAnswer(readyImage())
	sup := newSupervisor(slogutil.DiscardLogger(), lib, storeFactoryOf(store), nil)
	t.Cleanup(sup.close)

	instances := make([]instanceConfig, 0, len(names))
	for _, n := range names {
		instances = append(instances, instanceConfig{name: n, image: "redis:7", enabled: true})
	}
	if err := sup.install(containerConfig{instances: instances, shell: defaultShellConfig()}); err != nil {
		t.Fatalf("install: %v", err)
	}
	for _, n := range names {
		if _, err := sup.start(context.Background(), n); err != nil {
			t.Fatalf("start %s: %v", n, err)
		}
	}
	return sup
}

// TestSessionTableCapsPerContainer validates AC-11: the default per-container
// limit (4) refuses a 5th open session with a message naming the cap, the list
// command, and the delete command; the daemon-wide cap (16) refuses a 17th.
func TestSessionTableCapsPerContainer(t *testing.T) {
	table := newShellSessionTable(slogutil.DiscardLogger(), time.Now)
	for i := range 4 {
		if _, err := table.admit("web", "alice", "ssh", "192.0.2.1", 4); err != nil {
			t.Fatalf("admit %d: %v", i+1, err)
		}
	}
	_, err := table.admit("web", "bob", "ssh", "192.0.2.2", 4)
	if err == nil {
		t.Fatal("5th session on web was admitted, want refusal")
	}
	msg := err.Error()
	if !strings.Contains(msg, "4") {
		t.Errorf("cap error %q does not state limit 4", msg)
	}
	if !strings.Contains(msg, "ze show container session list") {
		t.Errorf("cap error %q does not name ze show container session list", msg)
	}
	if !strings.Contains(msg, "ze delete container session id") {
		t.Errorf("cap error %q does not name ze delete container session id", msg)
	}

	// Fill up to daemon cap 16 across other containers.
	for _, name := range []string{"app1", "app2", "app3"} {
		for i := range 4 {
			if _, admitErr := table.admit(name, "alice", "ssh", "192.0.2.1", 4); admitErr != nil {
				t.Fatalf("admit %s %d: %v", name, i+1, admitErr)
			}
		}
	}
	if _, err := table.admit("app4", "alice", "ssh", "192.0.2.1", 4); err == nil {
		t.Fatal("17th daemon session was admitted, want refusal")
	}
}

// TestSessionIDWrapSkipsZeroAndActive validates monotonic ID wrapping from
// MaxUint32 back to 1 without returning 0 or colliding with active sessions.
func TestSessionIDWrapSkipsZeroAndActive(t *testing.T) {
	table := newShellSessionTable(slogutil.DiscardLogger(), time.Now)
	table.mu.Lock()
	table.nextID = shellSessionIDMax - 1
	table.sessions[1] = &shellSessionEntry{id: 1, container: "web"}
	table.byContainer["web"] = 1
	id1, err1 := table.nextSessionIDLocked()
	id2, err2 := table.nextSessionIDLocked()
	table.mu.Unlock()
	if err1 != nil || err2 != nil {
		t.Fatalf("unexpected id errors: %v, %v", err1, err2)
	}
	if id1 != shellSessionIDMax {
		t.Fatalf("first id = %d, want %d", id1, shellSessionIDMax)
	}
	if id2 != 2 {
		t.Fatalf("wrapped id = %d, want 2 (skipping 0 and active 1)", id2)
	}
}

// TestSessionListAndDeleteSingle validates AC-12: show container session list
// emits kebab-case fields and delete container session id closes only the named
// session with operator-closed while unknown IDs point at the list command.
func TestSessionListAndDeleteSingle(t *testing.T) {
	clock := newFakeClock()
	sup := setupRunningContainerForShell(t, "web")
	sup.now = clock.current
	sup.sessions.now = clock.current
	launcher := &fakeShellLauncher{}

	b1 := newFakeShellSessionBridge()
	b2 := newFakeShellSessionBridge()
	if _, err := handleShellOpen(context.Background(), sup, launcher, b1, sdk.InteractiveRequest{
		Args: []string{"web"}, Caller: "alice", Surface: "ssh", RemoteAddress: "192.0.2.10:51234",
	}); err != nil {
		t.Fatalf("open 1: %v", err)
	}
	clock.advance(5 * time.Second)
	if _, err := handleShellOpen(context.Background(), sup, launcher, b2, sdk.InteractiveRequest{
		Args: []string{"web"}, Caller: "bob", Surface: "grpc", RemoteAddress: "192.0.2.20:51235",
	}); err != nil {
		t.Fatalf("open 2: %v", err)
	}

	status, payload, err := answerSessionList(sup)
	if err != nil || status != rpc.StatusDone {
		t.Fatalf("answerSessionList: status=%s err=%v", status, err)
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal session list: %v", err)
	}
	var decoded struct {
		Sessions []map[string]any `json:"sessions"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal session list: %v", err)
	}
	if len(decoded.Sessions) != 2 {
		t.Fatalf("session count = %d, want 2", len(decoded.Sessions))
	}
	for _, key := range []string{"id", "container", "user", "surface", "remote-address", "started-at", "idle-seconds"} {
		if _, ok := decoded.Sessions[0][key]; !ok {
			t.Errorf("session row missing key %q: %v", key, decoded.Sessions[0])
		}
	}
	if got := decoded.Sessions[0]["remote-address"]; got != "192.0.2.10:51234" {
		t.Errorf("first session remote-address = %v, want 192.0.2.10:51234", got)
	}
	if got := decoded.Sessions[1]["remote-address"]; got != "192.0.2.20:51235" {
		t.Errorf("second session remote-address = %v, want 192.0.2.20:51235", got)
	}
	idle, ok := decoded.Sessions[0]["idle-seconds"].(float64)
	if !ok {
		t.Fatalf("first session idle-seconds = %T (%v), want float64", decoded.Sessions[0]["idle-seconds"], decoded.Sessions[0]["idle-seconds"])
	}
	if idle != 5 {
		t.Errorf("first session idle-seconds = %v, want 5", idle)
	}

	// Delete session 1 only.
	if status, _, delErr := answerDeleteSession(sup, []string{"1"}); delErr != nil || status != rpc.StatusDone {
		t.Fatalf("delete session 1: status=%s err=%v", status, delErr)
	}
	exit := <-b1.exitCh
	if exit.Reason != shellEndReasonOperatorClosed {
		t.Errorf("session 1 exit reason = %q, want %q", exit.Reason, shellEndReasonOperatorClosed)
	}
	if len(sup.sessions.list()) != 1 {
		t.Fatalf("remaining sessions = %d, want 1", len(sup.sessions.list()))
	}

	// Unknown ID names ze show container session list.
	if _, _, unknownErr := answerDeleteSession(sup, []string{"99"}); unknownErr == nil || !strings.Contains(unknownErr.Error(), "ze show container session list") {
		t.Fatalf("unknown session error = %v, want fix naming ze show container session list", unknownErr)
	}
	// Invalid IDs 0 and overflow refused.
	for _, bad := range []string{"0", "4294967296", "abc"} {
		if _, _, badErr := answerDeleteSession(sup, []string{bad}); badErr == nil {
			t.Errorf("delete session %q succeeded, want refusal", bad)
		}
	}

	// Clean up second session.
	if _, _, delErr := answerDeleteSession(sup, []string{"2"}); delErr != nil {
		t.Fatalf("delete session 2: %v", delErr)
	}
	<-b2.exitCh
}

// TestContainerRestartEndsSessions validates AC-13: restarting a container ends
// sessions on that container with container-stopped while preserving sessions
// on other containers and letting the restart complete normally.
func TestContainerRestartEndsSessions(t *testing.T) {
	sup := setupRunningContainerForShell(t, "web", "db")
	launcher := &fakeShellLauncher{}
	bWeb := newFakeShellSessionBridge()
	bDB := newFakeShellSessionBridge()

	if _, err := handleShellOpen(context.Background(), sup, launcher, bWeb, sdk.InteractiveRequest{
		Args: []string{"web"}, Caller: "alice", Surface: "ssh",
	}); err != nil {
		t.Fatalf("open web: %v", err)
	}
	if _, err := handleShellOpen(context.Background(), sup, launcher, bDB, sdk.InteractiveRequest{
		Args: []string{"db"}, Caller: "alice", Surface: "ssh",
	}); err != nil {
		t.Fatalf("open db: %v", err)
	}

	if state, err := sup.restart(context.Background(), "web"); err != nil || state != StateRunning {
		t.Fatalf("restart web: state=%v err=%v", state, err)
	}
	exit := <-bWeb.exitCh
	if exit.Reason != shellEndReasonContainerStopped {
		t.Errorf("web session exit reason = %q, want %q", exit.Reason, shellEndReasonContainerStopped)
	}
	if rows := sup.sessions.list(); len(rows) != 1 || rows[0].Container != "db" {
		t.Fatalf("remaining sessions = %+v, want only db", rows)
	}
	sup.sessions.endForContainer("db", shellEndReasonContainerStopped)
	<-bDB.exitCh
}

type recordingStopLibrary struct {
	fakeLibrary
	onStop func(name string)
}

func (l *recordingStopLibrary) create(ctx context.Context, req *startRequest) (createdContainer, error) {
	inner, err := l.fakeLibrary.create(ctx, req)
	if err != nil {
		return nil, err
	}
	return &recordingStopCreated{createdContainer: inner, name: req.instance.name, onStop: l.onStop}, nil
}

type recordingStopCreated struct {
	createdContainer
	name   string
	onStop func(name string)
}

func (c *recordingStopCreated) signal(sig syscall.Signal) error {
	if c.onStop != nil {
		c.onStop(c.name)
	}
	return c.createdContainer.signal(sig)
}

// TestReloadPreservesOpenSessionsAndDrainEndsBeforeStop validates AC-14:
// changing container shell limits preserves running containers and open
// sessions, while supervisor.drain ends sessions with daemon-stopping BEFORE
// stopping containers.
func TestReloadPreservesOpenSessionsAndDrainEndsBeforeStop(t *testing.T) {
	var orderMu sync.Mutex
	var events []string
	record := func(ev string) {
		orderMu.Lock()
		events = append(events, ev)
		orderMu.Unlock()
	}

	lib := &recordingStopLibrary{
		onStop: func(string) { record("container-stop") },
	}
	lib.events = &eventLog{}
	store := &fakeStore{}
	store.setAnswer(readyImage())
	sup := newSupervisor(slogutil.DiscardLogger(), lib, storeFactoryOf(store), nil)
	t.Cleanup(sup.close)

	cfg := containerConfig{
		instances: []instanceConfig{{name: "web", image: "redis:7", enabled: true}},
		shell:     defaultShellConfig(),
	}
	if err := sup.install(cfg); err != nil {
		t.Fatalf("install: %v", err)
	}
	if _, err := sup.start(context.Background(), "web"); err != nil {
		t.Fatalf("start web: %v", err)
	}

	launcher := &fakeShellLauncher{onTerm: func(reason string) {
		record("session-end:" + reason)
	}}
	b := newFakeShellSessionBridge()
	if _, err := handleShellOpen(context.Background(), sup, launcher, b, sdk.InteractiveRequest{
		Args: []string{"web"}, Caller: "alice", Surface: "ssh",
	}); err != nil {
		t.Fatalf("open web: %v", err)
	}

	// Reload modifying only shell limits keeps container and session open.
	reloaded := containerConfig{
		instances: []instanceConfig{{name: "web", image: "redis:7", enabled: true}},
		shell:     shellConfig{idleTimeout: 120 * time.Second, absoluteTimeout: 600 * time.Second, sessionLimit: 2},
	}
	if err := sup.install(reloaded); err != nil {
		t.Fatalf("reload install: %v", err)
	}
	if len(sup.restartPending) != 0 {
		t.Fatalf("shell reload marked containers for restart: %v", sup.restartPending)
	}
	if len(sup.sessions.list()) != 1 {
		t.Fatalf("shell reload dropped open sessions: %+v", sup.sessions.list())
	}

	if err := sup.drain(context.Background(), rpc.DrainInput{}); err != nil {
		t.Fatalf("drain: %v", err)
	}
	<-b.exitCh

	orderMu.Lock()
	got := slices.Clone(events)
	orderMu.Unlock()
	if len(got) < 2 {
		t.Fatalf("drain events = %v, want session-end before container-stop", got)
	}
	if got[0] != "session-end:"+shellEndReasonDaemonStopping {
		t.Errorf("first drain event = %q, want session-end:%s", got[0], shellEndReasonDaemonStopping)
	}
	if got[1] != "container-stop" {
		t.Errorf("second drain event = %q, want container-stop", got[1])
	}
}

// TestSessionSurvivedAndTerminalRefusedDoctorFindings validates AC-21 and
// AC-22 doctor checks and verifies codes live inside containerDiagnosticCodes.
func TestSessionSurvivedAndTerminalRefusedDoctorFindings(t *testing.T) {
	sup := setupRunningContainerForShell(t, "web")
	// AC-22: surviving process reported by container-session-process-survived.
	survivedLauncher := &fakeShellLauncher{survived: true}
	b := newFakeShellSessionBridge()
	if _, err := handleShellOpen(context.Background(), sup, survivedLauncher, b, sdk.InteractiveRequest{
		Args: []string{"web"}, Caller: "alice", Surface: "ssh",
	}); err != nil {
		t.Fatalf("open survived: %v", err)
	}
	if err := sup.sessions.closeByID(1, shellEndReasonOperatorClosed); err != nil {
		t.Fatalf("close session: %v", err)
	}
	<-b.exitCh
	findings, err := sup.answerDoctorCheck("container-session-process-survived")
	if err != nil {
		t.Fatalf("answerDoctorCheck survived: %v", err)
	}
	if len(findings) != 1 {
		t.Fatalf("survived findings = %d, want 1", len(findings))
	}
	if findings[0].Code != codeSessionProcessSurvived {
		t.Errorf("code = %q, want %q", findings[0].Code, codeSessionProcessSurvived)
	}
	if !strings.Contains(findings[0].Message, "web") || !strings.Contains(findings[0].Message, "1001") {
		t.Errorf("message %q missing container name or pid", findings[0].Message)
	}
	if findings[0].Fix != "ze request container restart name web" {
		t.Errorf("fix = %q, want ze request container restart name web", findings[0].Fix)
	}

	// AC-21: refused terminal descriptor reported by container-terminal-refused.
	refuseLauncher := &fakeShellLauncher{err: errors.New(codeTerminalRefused + ": not a PTY master")}
	b2 := newFakeShellSessionBridge()
	_, openErr := handleShellOpen(context.Background(), sup, refuseLauncher, b2, sdk.InteractiveRequest{
		Args: []string{"web"}, Caller: "alice", Surface: "ssh",
		Terminal: &sdk.InteractiveTerminal{Term: "xterm", Cols: 80, Rows: 24},
	})
	if openErr == nil {
		t.Fatal("expected terminal refused error")
	}
	termFindings, err := sup.answerDoctorCheck("container-terminal-refused")
	if err != nil {
		t.Fatalf("answerDoctorCheck terminal refused: %v", err)
	}
	if len(termFindings) != 1 || termFindings[0].Code != codeTerminalRefused {
		t.Fatalf("terminal refused findings = %+v, want 1 finding with %s", termFindings, codeTerminalRefused)
	}
	if len(sup.sessions.list()) != 0 {
		t.Fatalf("failed terminal open left session admitted: %+v", sup.sessions.list())
	}

	// Removing container clears both records.
	if err := sup.install(containerConfig{shell: defaultShellConfig()}); err != nil {
		t.Fatalf("remove install: %v", err)
	}
	if f, _ := sup.answerDoctorCheck("container-session-process-survived"); len(f) != 0 {
		t.Errorf("expected survived findings cleared on removal, got %+v", f)
	}
	if f, _ := sup.answerDoctorCheck("container-terminal-refused"); len(f) != 0 {
		t.Errorf("expected terminal-refused findings cleared on removal, got %+v", f)
	}
}

// TestShellSessionMetrics validates the five Prometheus shell metrics and
// cleanup of per-container series on instance removal.
func TestShellSessionMetrics(t *testing.T) {
	prev := containerMetricsPtr.Load()
	reg := newStateMetricsRegistry()
	bindMetrics(reg)
	t.Cleanup(func() { containerMetricsPtr.Store(prev) })

	sup := setupRunningContainerForShell(t, "web")
	var outFn func(stream string, data []byte) error
	launcher := &fakeShellLauncher{onStart: func(spec shellLaunchSpec, _ *fakeShellProcess) {
		outFn = spec.onOutput
	}}
	b := newFakeShellSessionBridge()
	if _, err := handleShellOpen(context.Background(), sup, launcher, b, sdk.InteractiveRequest{
		Args: []string{"web"}, Caller: "alice", Surface: "ssh",
	}); err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := b.sendInput([]byte("ls\n"), false); err != nil {
		t.Fatalf("sendInput: %v", err)
	}
	if err := outFn("stdout", []byte("ok\n")); err != nil {
		t.Fatalf("onOutput: %v", err)
	}
	if got, _ := reg.gauge(metricShellSessionsOpen, "web"); got != 1 {
		t.Errorf("sessions_open = %v, want 1", got)
	}
	if got, _ := reg.counter(metricShellSessionsStartedTotal, "web"); got != 1 {
		t.Errorf("sessions_started_total = %v, want 1", got)
	}
	if got, _ := reg.counter(metricShellBytesInTotal, "web"); got != 3 {
		t.Errorf("bytes_in_total = %v, want 3", got)
	}
	if got, _ := reg.counter(metricShellBytesOutTotal, "web"); got != 3 {
		t.Errorf("bytes_out_total = %v, want 3", got)
	}

	if err := sup.sessions.closeByID(1, shellEndReasonOperatorClosed); err != nil {
		t.Fatalf("close: %v", err)
	}
	<-b.exitCh
	if got, _ := reg.gauge(metricShellSessionsOpen, "web"); got != 0 {
		t.Errorf("sessions_open after close = %v, want 0", got)
	}
	if got, _ := reg.counter(metricShellSessionsEndedTotal, shellEndReasonOperatorClosed); got != 1 {
		t.Errorf("sessions_ended_total{reason=operator-closed} = %v, want 1", got)
	}

	if err := sup.install(containerConfig{shell: defaultShellConfig()}); err != nil {
		t.Fatalf("remove web: %v", err)
	}
	for _, metric := range []string{metricShellSessionsOpen, metricShellSessionsStartedTotal, metricShellBytesInTotal, metricShellBytesOutTotal} {
		if _, ok := reg.gauge(metric, "web"); ok {
			t.Errorf("%s gauge still present after removal", metric)
		}
		if _, ok := reg.counter(metric, "web"); ok {
			t.Errorf("%s counter still present after removal", metric)
		}
	}
}
