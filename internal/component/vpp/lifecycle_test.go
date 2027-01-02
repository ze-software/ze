// Design: docs/research/vpp-deployment-reference.md -- VPP failure lifecycle state machine tests.

package vpp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
)

type signalTestDescriptor struct {
	mu       sync.Mutex
	identity processIdentity
	dead     bool
	failure  error
	kills    atomic.Int32
	killErr  error
	probeErr error
}

func (d *signalTestDescriptor) Identity() processIdentity { return d.identity }
func (d *signalTestDescriptor) isDead() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.dead
}
func (d *signalTestDescriptor) markDead() {
	d.mu.Lock()
	d.dead = true
	d.mu.Unlock()
}
func (d *signalTestDescriptor) Exited() (bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.dead, d.failure
}
func (d *signalTestDescriptor) Close() error { return nil }
func (d *signalTestDescriptor) Kill() error {
	d.kills.Add(1)
	d.mu.Lock()
	err := d.killErr
	if err == nil {
		d.dead = true
	}
	d.mu.Unlock()
	return err
}
func (d *signalTestDescriptor) ProbeSignal() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.probeErr
}

func newSignalTestLease(t *testing.T, inode uint64) (*ProcessLease, *signalTestDescriptor) {
	t.Helper()
	desc := &signalTestDescriptor{identity: processIdentity{device: 1, inode: inode}}
	w, err := newProcessWitness(desc)
	if err != nil {
		t.Fatal(err)
	}
	slots := make(chan struct{}, 8)
	if err := w.bind(nextConnectorIdentity(), 1, slots); err != nil {
		t.Fatal(err)
	}
	lease, err := w.retain()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = lease.Close()
		_ = w.release()
	})
	return lease, desc
}

type fakeLifecycleClock struct {
	mu  sync.Mutex
	now time.Time
}

func newFakeLifecycleClock(start time.Time) *fakeLifecycleClock {
	return &fakeLifecycleClock{now: start}
}

func (c *fakeLifecycleClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeLifecycleClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

type capturedVPPEvent struct {
	Name    string
	Payload string
}

func captureVPPEvents(t *testing.T) func() []capturedVPPEvent {
	t.Helper()
	prev := getEventBus()
	t.Cleanup(func() { setVPPEventBus(prev) })
	var mu sync.Mutex
	var events []capturedVPPEvent
	setVPPEventBus(runtimeStatsTestBus{emit: func(ns, ev string, payload any) {
		if ns != vppevents.Namespace {
			return
		}
		p, _ := payload.(string)
		mu.Lock()
		events = append(events, capturedVPPEvent{Name: ev, Payload: p})
		mu.Unlock()
	}})
	return func() []capturedVPPEvent {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(events)
	}
}

func eventNames(evs []capturedVPPEvent) []string {
	out := make([]string, len(evs))
	for i, ev := range evs {
		out[i] = ev.Name
	}
	return out
}

func testRecoverySettings() RecoverySettings {
	return RecoverySettings{
		AliveTime:    10,
		VerifyTime:   20,
		Deadline:     120,
		LongReadTime: 60,
		CrashLoop:    CrashLoopSettings{Count: 3, Window: 600},
	}
}

func newLifecycleTestManager(t *testing.T, s RecoverySettings) *VPPManager {
	t.Helper()
	dir := t.TempDir()
	cfg := &VPPSettings{
		Enabled:   true,
		APISocket: filepath.Join(dir, "api.sock"),
		Memory:    MemorySettings{MainHeap: "1G", HugepageSize: "2M", Buffers: 128000},
		Stats:     StatsSettings{SegmentSize: "512M", SocketPath: filepath.Join(dir, "stats.sock"), PollInterval: 30},
		LCP:       LCPSettings{Enabled: false},
		Recovery:  s,
	}
	m := NewVPPManager(cfg, dir, "/unused/vpp")
	m.connector.SetRecoverySettings(s)
	return m
}

func waitUntilCondition(t *testing.T, pred func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !pred() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for lifecycle condition")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func sendHealthTick(t *testing.T, ticks chan<- time.Time, now time.Time) {
	t.Helper()
	select {
	case ticks <- now:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out sending health tick at %v (health worker already exited)", now)
	}
}

func waitDoneProbe(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for probe execution (health worker exited before probing)")
	}
}

// VALIDATES: B-10, AC-45: an older Ze release VPP in ze-vpp@<other>.service with a
// differing manifest digest triggers one planned stop-before-start restart without
// vpp/lost or vpp/withdrawn or crash-loop entries, while matching digests adopt
// without restarting.
// PREVENTS: programming an older patched VPP build or restarting an identical build.
func TestUpgradeWithDifferentManifestDigestPerformsPlannedRestart(t *testing.T) {
	t.Run("differing digest in other release unit performs stop-before-start", func(t *testing.T) {
		evs := captureVPPEvents(t)
		m := newLifecycleTestManager(t, testRecoverySettings())
		m.unitName = "ze-vpp@26.50.32.service"
		m.manifestSHA256 = strings.Repeat("a", 64)

		lease, desc := newSignalTestLease(t, 6101)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		var order []string
		var orderMu sync.Mutex
		recordStep := func(s string) {
			orderMu.Lock()
			order = append(order, s)
			orderMu.Unlock()
		}

		var starts atomic.Int32
		done := make(chan error, 1)
		go func() {
			done <- m.runLifecycleWithOps(ctx, filepath.Join(m.confDir, "startup.conf"), lifecycleOps{
				now:          time.Now,
				waitDuration: realWaitDuration,
				probeExistingSocket: func(context.Context) (*socketPeerProbe, error) {
					if starts.Load() > 0 {
						return nil, errors.New("no existing socket")
					}
					return &socketPeerProbe{
						classification: peerIdentityClassification{
							verdict:   peerIdentityOtherRelease,
							otherUnit: "ze-vpp@26.50.31.service",
							record:    StartRecord{PID: 4001, PidfdInode: 6101, ManifestSHA256: strings.Repeat("b", 64)},
						},
						lease:   lease,
						cleanup: func() {},
					}, nil
				},
				stopOtherReleaseUnit: func(_ context.Context, otherUnit string, peer *ProcessLease) (stopUnitResult, error) {
					recordStep("stop:" + otherUnit)
					desc.mu.Lock()
					desc.dead = true
					desc.mu.Unlock()
					if peer == nil {
						t.Error("expected retained peer lease for stop-before-start")
					}
					return stopUnitResult{terminated: true}, nil
				},
				startVPP: func(_ context.Context, _ string, readyEvent string) (*activeVPPInstance, error) {
					starts.Add(1)
					recordStep("start:" + m.unitName)
					m.emitEvent(readyEvent)
					m.ready = true
					m.notifyStartup(nil)
					newLease, _ := newSignalTestLease(t, 6102)
					return &activeVPPInstance{lease: newLease, lossCh: make(chan error, 1)}, nil
				},
				cleanupActive:    m.stopAndCleanupActive,
				checkRecoveryEnd: func(context.Context, *activeVPPInstance) (bool, string) { return false, "" },
			})
		}()

		waitUntilCondition(t, func() bool {
			return slices.Contains(eventNames(evs()), vppevents.EventConnected)
		})
		cancel()
		if err := <-done; err != nil {
			t.Fatalf("runLifecycleWithOps returned error: %v", err)
		}

		expected := []string{"stop:ze-vpp@26.50.31.service", "start:ze-vpp@26.50.32.service"}
		orderMu.Lock()
		gotOrder := slices.Clone(order)
		orderMu.Unlock()
		if !slices.Equal(gotOrder, expected) {
			t.Fatalf("upgrade order = %v, want %v", gotOrder, expected)
		}
		for _, ev := range evs() {
			if ev.Name == vppevents.EventLost || ev.Name == vppevents.EventWithdrawn {
				t.Fatalf("planned upgrade emitted %s", ev.Name)
			}
		}
		if len(m.history.restarts.timestamps) != 0 {
			t.Fatalf("planned upgrade recorded %d crash-loop restarts", len(m.history.restarts.timestamps))
		}
	})

	t.Run("matching digest adopts without unit restart", func(t *testing.T) {
		dir := t.TempDir()
		startRecordPath := filepath.Join(dir, vppStartRecordFile)
		const digest = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
		const inode uint64 = 6201
		if err := writeStartRecordAtomic(startRecordPath, StartRecord{
			PID:            4200,
			PidfdInode:     inode,
			ManifestSHA256: digest,
		}); err != nil {
			t.Fatal(err)
		}
		prevPeerInUnit := peerInUnitFn
		t.Cleanup(func() { peerInUnitFn = prevPeerInUnit })
		peerInUnitFn = func(_ *processWitness, unit string) (bool, string, error) {
			return unit == "ze-vpp@26.50.32.service", "/system.slice/ze-vpp@26.50.32.service", nil
		}
		peer, _ := newPeerTestWitness(t, inode)
		c, err := classifyPeerIdentity(peer, startRecordPath, digest, "ze-vpp@26.50.32.service")
		if err != nil {
			t.Fatalf("classifyPeerIdentity: %v", err)
		}
		if c.verdict != peerIdentityInUnit {
			t.Fatalf("verdict = %d, want peerIdentityInUnit (no restart)", c.verdict)
		}
	})
}

// VALIDATES: AC-4: missed probes shorter than alive-time leave state Ready and emit nothing.
// PREVENTS: spurious VPP kill or loss declaration on brief main-thread work.
func TestLateProbeInsideAliveTimeChangesNothing(t *testing.T) {
	clock := newFakeLifecycleClock(time.Unix(1000, 0))
	c := NewConnector("unused")
	c.healthClock = clock.Now
	c.SetRecoverySettings(RecoverySettings{AliveTime: 10, VerifyTime: 20, Deadline: 120, LongReadTime: 60})
	c.resetHealthClock(clock.Now())

	conn := new(recordingConnection)
	c.mu.Lock()
	c.conn, c.connected, c.generation = conn, true, 1
	c.mu.Unlock()

	ticks := make(chan time.Time)
	doneProbe := make(chan struct{}, 8)
	var failProbe atomic.Bool
	failProbe.Store(true)

	c.mu.Lock()
	c.health = c.startHealthWithPolicyLocked(conn, 1, ticks, func() {}, func(context.Context, connectorConnection) error {
		failed := failProbe.Load()
		doneProbe <- struct{}{}
		if failed {
			return context.DeadlineExceeded
		}
		return nil
	})
	c.mu.Unlock()
	t.Cleanup(c.Close)

	lossCh, err := c.ConnectionLoss()
	if err != nil {
		t.Fatal(err)
	}

	// Silence for 8s (< alive-time 10s): no loss declared.
	for range 8 {
		clock.Advance(time.Second)
		sendHealthTick(t, ticks, clock.Now())
		waitDoneProbe(t, doneProbe)
	}
	select {
	case l := <-lossCh:
		t.Fatalf("declared loss prematurely inside alive-time: %v", l)
	default:
	}

	// Probe answers at 9s: resets clock; still connected.
	failProbe.Store(false)
	clock.Advance(time.Second)
	sendHealthTick(t, ticks, clock.Now())
	waitDoneProbe(t, doneProbe)
	if !c.IsConnected() {
		t.Fatal("connector lost connection on recovered late probe")
	}
}

// VALIDATES: AC-5: silence for alive-time publishes vpp/lost (cause: alive-test) before vpp/disconnected.
// PREVENTS: declaring loss on first timeout or omitting cause on EventLost.
func TestSilenceForAliveTimeDeclaresLoss(t *testing.T) {
	clock := newFakeLifecycleClock(time.Unix(2000, 0))
	c := NewConnector("unused")
	c.healthClock = clock.Now
	c.SetRecoverySettings(RecoverySettings{AliveTime: 10, VerifyTime: 20, Deadline: 120, LongReadTime: 60})
	c.resetHealthClock(clock.Now())

	conn := new(recordingConnection)
	c.mu.Lock()
	c.conn, c.connected, c.generation = conn, true, 1
	c.mu.Unlock()

	ticks := make(chan time.Time)
	doneTick := make(chan struct{}, 16)
	c.mu.Lock()
	c.health = c.startHealthWithPolicyLocked(conn, 1, ticks, func() {}, func(context.Context, connectorConnection) error {
		doneTick <- struct{}{}
		return context.DeadlineExceeded
	})
	c.mu.Unlock()
	t.Cleanup(c.Close)

	lossCh, _ := c.ConnectionLoss()
	for range 9 {
		clock.Advance(time.Second)
		sendHealthTick(t, ticks, clock.Now())
		waitDoneProbe(t, doneTick)
	}
	select {
	case l := <-lossCh:
		t.Fatalf("loss before alive-time: %v", l)
	default:
	}

	clock.Advance(time.Second) // 10s reached
	sendHealthTick(t, ticks, clock.Now())
	select {
	case l := <-lossCh:
		if cause := lossCauseFromError(l); cause != vppevents.LossCauseAliveTest {
			t.Fatalf("loss cause = %q, want %q", cause, vppevents.LossCauseAliveTest)
		}
	case <-time.After(time.Second):
		t.Fatal("did not declare loss at alive-time")
	}

	evs := captureVPPEvents(t)
	m := newLifecycleTestManager(t, testRecoverySettings())
	m.ready = true
	m.declareLoss(vppevents.LossCauseAliveTest, false)
	got := evs()
	if len(got) != 2 || got[0].Name != vppevents.EventLost || got[1].Name != vppevents.EventDisconnected {
		t.Fatalf("events = %+v, want [lost, disconnected]", got)
	}
	var payload vppevents.LostPayload
	if err := json.Unmarshal([]byte(got[0].Payload), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Cause != vppevents.LossCauseAliveTest {
		t.Fatalf("payload cause = %q, want alive-test", payload.Cause)
	}
}

// VALIDATES: AC-6: a transport error declares loss immediately with cause transport.
// PREVENTS: waiting alive-time on an already broken Unix socket.
func TestTransportErrorDeclaresLossAtOnce(t *testing.T) {
	clock := newFakeLifecycleClock(time.Unix(3000, 0))
	c := NewConnector("unused")
	c.healthClock = clock.Now
	c.SetRecoverySettings(RecoverySettings{AliveTime: 10, VerifyTime: 20, Deadline: 120, LongReadTime: 60})
	c.resetHealthClock(clock.Now())

	conn := new(recordingConnection)
	c.mu.Lock()
	c.conn, c.connected, c.generation = conn, true, 1
	c.mu.Unlock()

	ticks := make(chan time.Time)
	c.mu.Lock()
	c.health = c.startHealthWithPolicyLocked(conn, 1, ticks, func() {}, func(context.Context, connectorConnection) error {
		return net.ErrClosed
	})
	c.mu.Unlock()
	t.Cleanup(c.Close)

	lossCh, _ := c.ConnectionLoss()
	clock.Advance(time.Second)
	sendHealthTick(t, ticks, clock.Now())
	select {
	case l := <-lossCh:
		if cause := lossCauseFromError(l); cause != vppevents.LossCauseTransport {
			t.Fatalf("cause = %q, want %q", cause, vppevents.LossCauseTransport)
		}
	case <-time.After(time.Second):
		t.Fatal("transport error did not declare loss immediately")
	}
}

// VALIDATES: AC-7: a proven process exit declares loss with process-exit, sends no signal,
// skips form (1) verification, and restarts immediately.
// PREVENTS: waiting verify-time or calling form (1) on a dead VPP process.
func TestProvenExitSkipsFormOne(t *testing.T) {
	evs := captureVPPEvents(t)
	m := newLifecycleTestManager(t, testRecoverySettings())
	clock := newFakeLifecycleClock(time.Unix(4000, 0))

	lease1, desc1 := newSignalTestLease(t, 7001)
	lease2, _ := newSignalTestLease(t, 7002)
	exited1 := make(chan error, 1)

	var form1Called, killCalled, starts atomic.Int32
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- m.runLifecycleWithOps(ctx, filepath.Join(m.confDir, "startup.conf"), lifecycleOps{
			now:          clock.Now,
			waitDuration: realWaitDuration,
			startVPP: func(_ context.Context, _ string, readyEvent string) (*activeVPPInstance, error) {
				n := starts.Add(1)
				m.emitEvent(readyEvent)
				m.ready = true
				m.notifyStartup(nil)
				if n == 1 {
					return &activeVPPInstance{lease: lease1, exited: exited1, lossCh: make(chan error, 1)}, nil
				}
				return &activeVPPInstance{lease: lease2, exited: make(chan error, 1), lossCh: make(chan error, 1)}, nil
			},
			reconnectSameProcess: func(context.Context, *ProcessLease) (*ProcessLease, *runtimeStats, <-chan error, error) {
				form1Called.Add(1)
				return nil, nil, nil, errors.New("form1 should be skipped")
			},
			killPeer: func(*activeVPPInstance) error {
				killCalled.Add(1)
				return nil
			},
			closeTransportOnly: func(active *activeVPPInstance) { m.closeTransportKeepLease(active) },
			cleanupActive:      m.stopAndCleanupActive,
			checkRecoveryEnd:   func(context.Context, *activeVPPInstance) (bool, string) { return false, "" },
		})
	}()

	waitUntilCondition(t, func() bool {
		return slices.Contains(eventNames(evs()), vppevents.EventConnected)
	})

	desc1.mu.Lock()
	desc1.dead = true
	desc1.mu.Unlock()
	exited1 <- errors.New("process exited")

	waitUntilCondition(t, func() bool {
		return slices.Contains(eventNames(evs()), vppevents.EventReconnected)
	})
	cancel()
	if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected lifecycle error: %v", err)
	}

	if form1Called.Load() != 0 {
		t.Fatalf("form1 reconnect ran %d times on proven exit, want 0", form1Called.Load())
	}
	if killCalled.Load() != 0 {
		t.Fatalf("killPeer ran %d times on already-exited process, want 0", killCalled.Load())
	}
	var sawLostProcessExit bool
	for _, ev := range evs() {
		if ev.Name == vppevents.EventLost {
			var p vppevents.LostPayload
			if json.Unmarshal([]byte(ev.Payload), &p) == nil && p.Cause == vppevents.LossCauseProcessExit {
				sawLostProcessExit = true
			}
		}
	}
	if !sawLostProcessExit {
		t.Fatalf("expected vpp/lost with cause process-exit, got %+v", evs())
	}
}

// VALIDATES: AC-9: declared long reads widen silence allowance to long-read-time and
// return to alive-time when ended.
// PREVENTS: killing a healthy VPP during a barrier-holding route dump.
func TestDeclaredLongReadExtendsAliveTest(t *testing.T) {
	clock := newFakeLifecycleClock(time.Unix(5000, 0))
	c := NewConnector("unused")
	c.healthClock = clock.Now
	c.SetRecoverySettings(RecoverySettings{AliveTime: 10, VerifyTime: 20, Deadline: 120, LongReadTime: 60})
	c.resetHealthClock(clock.Now())

	conn := new(recordingConnection)
	c.mu.Lock()
	c.conn, c.connected, c.generation = conn, true, 1
	c.mu.Unlock()

	ticks := make(chan time.Time)
	doneTick := make(chan struct{}, 32)
	c.mu.Lock()
	c.health = c.startHealthWithPolicyLocked(conn, 1, ticks, func() {}, func(context.Context, connectorConnection) error {
		doneTick <- struct{}{}
		return context.DeadlineExceeded
	})
	c.mu.Unlock()
	t.Cleanup(c.Close)

	lossCh, _ := c.ConnectionLoss()
	endRead := c.BeginLongRead("fib-mark")

	// 25s of silence (> alive-time 10s, < long-read-time 60s): still Ready.
	for range 25 {
		clock.Advance(time.Second)
		sendHealthTick(t, ticks, clock.Now())
		waitDoneProbe(t, doneTick)
	}
	select {
	case l := <-lossCh:
		t.Fatalf("declared long read killed VPP at %v", l)
	default:
	}

	// Ending the read makes alive-time apply immediately at the next tick.
	endRead()
	clock.Advance(time.Second)
	sendHealthTick(t, ticks, clock.Now())
	select {
	case l := <-lossCh:
		if lossCauseFromError(l) != vppevents.LossCauseAliveTest {
			t.Fatalf("cause = %q, want alive-test", lossCauseFromError(l))
		}
	case <-time.After(time.Second):
		t.Fatal("expected alive-test loss once long read ended")
	}
}

// VALIDATES: D-7: a reply of any kind during a declared read restarts the silence clock.
// PREVENTS: counting earlier silence against an actively progressing long dump.
func TestReplyDuringLongReadRestartsTheClock(t *testing.T) {
	clock := newFakeLifecycleClock(time.Unix(6000, 0))
	c := NewConnector("unused")
	c.healthClock = clock.Now
	c.SetRecoverySettings(RecoverySettings{AliveTime: 10, VerifyTime: 20, Deadline: 120, LongReadTime: 60})
	c.resetHealthClock(clock.Now())

	conn := new(recordingConnection)
	c.mu.Lock()
	c.conn, c.connected, c.generation = conn, true, 1
	c.mu.Unlock()

	ticks := make(chan time.Time)
	doneTick := make(chan struct{}, 8)
	c.mu.Lock()
	c.health = c.startHealthWithPolicyLocked(conn, 1, ticks, func() {}, func(context.Context, connectorConnection) error {
		doneTick <- struct{}{}
		return context.DeadlineExceeded
	})
	c.mu.Unlock()
	t.Cleanup(c.Close)

	lossCh, _ := c.ConnectionLoss()
	endRead := c.BeginLongRead("fib-mark")
	defer endRead()

	// Silent 40s (< 60s), then RecordReply restarts both clocks at t=40s.
	clock.Advance(40 * time.Second)
	sendHealthTick(t, ticks, clock.Now())
	waitDoneProbe(t, doneTick)
	c.RecordReply()

	// Another 40s (total 80s from start, 40s since reply): still alive (< 60s).
	clock.Advance(40 * time.Second)
	sendHealthTick(t, ticks, clock.Now())
	waitDoneProbe(t, doneTick)
	select {
	case l := <-lossCh:
		t.Fatalf("declared loss before long-read-time after reply: %v", l)
	default:
	}

	// Reaching 60s after the reply triggers loss.
	clock.Advance(20 * time.Second)
	sendHealthTick(t, ticks, clock.Now())
	select {
	case l := <-lossCh:
		if lossCauseFromError(l) != vppevents.LossCauseAliveTest {
			t.Fatalf("cause = %q, want alive-test", lossCauseFromError(l))
		}
	case <-time.After(time.Second):
		t.Fatal("did not declare loss at long-read-time after reply")
	}
}

// VALIDATES: AC-30: silence for long-read-time inside a declared read declares alive-test loss.
// PREVENTS: a hung main thread during a declared read suspending failure detection forever.
func TestHangDuringLongReadDeclaresLossAtTheBound(t *testing.T) {
	clock := newFakeLifecycleClock(time.Unix(7000, 0))
	c := NewConnector("unused")
	c.healthClock = clock.Now
	c.SetRecoverySettings(RecoverySettings{AliveTime: 10, VerifyTime: 20, Deadline: 120, LongReadTime: 60})
	c.resetHealthClock(clock.Now())

	conn := new(recordingConnection)
	c.mu.Lock()
	c.conn, c.connected, c.generation = conn, true, 1
	c.mu.Unlock()

	ticks := make(chan time.Time)
	doneTick := make(chan struct{}, 8)
	c.mu.Lock()
	c.health = c.startHealthWithPolicyLocked(conn, 1, ticks, func() {}, func(context.Context, connectorConnection) error {
		doneTick <- struct{}{}
		return context.DeadlineExceeded
	})
	c.mu.Unlock()
	t.Cleanup(c.Close)

	lossCh, _ := c.ConnectionLoss()
	endRead := c.BeginLongRead("fib-mark")
	defer endRead()

	clock.Advance(59 * time.Second)
	sendHealthTick(t, ticks, clock.Now())
	waitDoneProbe(t, doneTick)
	select {
	case l := <-lossCh:
		t.Fatalf("loss before long-read-time: %v", l)
	default:
	}

	clock.Advance(time.Second) // 60s reached
	sendHealthTick(t, ticks, clock.Now())
	select {
	case l := <-lossCh:
		if lossCauseFromError(l) != vppevents.LossCauseAliveTest {
			t.Fatalf("cause = %q, want alive-test", lossCauseFromError(l))
		}
	case <-time.After(time.Second):
		t.Fatal("hang during long read was not declared lost at long-read-time")
	}
}

// VALIDATES: D-7: an unclosed declared read expires after long-read-time so alive-time applies again.
// PREVENTS: leaked BeginLongRead calls permanently raising alive-time.
func TestUnclosedLongReadExpires(t *testing.T) {
	clock := newFakeLifecycleClock(time.Unix(8000, 0))
	c := NewConnector("unused")
	c.healthClock = clock.Now
	c.SetRecoverySettings(RecoverySettings{AliveTime: 10, VerifyTime: 20, Deadline: 120, LongReadTime: 60})
	c.resetHealthClock(clock.Now())

	conn := new(recordingConnection)
	c.mu.Lock()
	c.conn, c.connected, c.generation = conn, true, 1
	c.mu.Unlock()

	var failProbe atomic.Bool
	doneProbe := make(chan struct{}, 8)
	ticks := make(chan time.Time)
	c.mu.Lock()
	c.health = c.startHealthWithPolicyLocked(conn, 1, ticks, func() {}, func(context.Context, connectorConnection) error {
		failed := failProbe.Load()
		doneProbe <- struct{}{}
		if failed {
			return context.DeadlineExceeded
		}
		return nil
	})
	c.mu.Unlock()
	t.Cleanup(c.Close)

	lossCh, _ := c.ConnectionLoss()
	_ = c.BeginLongRead("forgotten-read") // Intentionally never closed.

	// Step past long-read-time (65s in 5s steps) while probes keep succeeding.
	// Healthy probes keep lastReply fresh without refreshing the leaked long read.
	for range 13 {
		clock.Advance(5 * time.Second)
		sendHealthTick(t, ticks, clock.Now())
		waitDoneProbe(t, doneProbe)
	}

	// Now VPP hangs: alive-time (10s) must apply, NOT 60s.
	failProbe.Store(true)
	clock.Advance(10 * time.Second)
	sendHealthTick(t, ticks, clock.Now())
	select {
	case l := <-lossCh:
		if lossCauseFromError(l) != vppevents.LossCauseAliveTest {
			t.Fatalf("cause = %q, want alive-test", lossCauseFromError(l))
		}
	case <-time.After(time.Second):
		t.Fatal("expired unclosed long read did not revert to alive-time")
	}
}

// VALIDATES: AC-8: inside verify-time, same retained pidfd + ping + presence check adopts
// via vpp/adopted and never emits vpp/reconnected or kills VPP.
// PREVENTS: needlessly killing a live VPP whose API dropped momentarily.
func TestFormOneAdoptsSameProcess(t *testing.T) {
	evs := captureVPPEvents(t)
	m := newLifecycleTestManager(t, testRecoverySettings())
	clock := newFakeLifecycleClock(time.Unix(9000, 0))

	lease1, desc1 := newSignalTestLease(t, 7101)
	lease2, _ := newSignalTestLease(t, 7101)
	loss1 := make(chan error, 1)
	loss2 := make(chan error, 1)

	checkName := fmt.Sprintf("test-adopt-presence-%d", nextConnectorIdentity())
	var presenceCalls atomic.Int32
	if err := RegisterPresenceCheck(checkName, func(context.Context, *Connector) error {
		presenceCalls.Add(1)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		presenceChecksState.Lock()
		delete(presenceChecksState.byName, checkName)
		presenceChecksState.Unlock()
	})

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- m.runLifecycleWithOps(ctx, filepath.Join(m.confDir, "startup.conf"), lifecycleOps{
			now:          clock.Now,
			waitDuration: realWaitDuration,
			startVPP: func(_ context.Context, _ string, readyEvent string) (*activeVPPInstance, error) {
				m.emitEvent(readyEvent)
				m.ready = true
				m.notifyStartup(nil)
				return &activeVPPInstance{lease: lease1, exited: make(chan error, 1), lossCh: loss1}, nil
			},
			reconnectSameProcess: func(reconnectCtx context.Context, old *ProcessLease) (*ProcessLease, *runtimeStats, <-chan error, error) {
				same, err := old.SameProcess(lease2)
				if err != nil || !same {
					return nil, nil, nil, errors.New("not same process")
				}
				if err := runPresenceChecks(reconnectCtx, m.connector); err != nil {
					return nil, nil, nil, err
				}
				m.emitEvent(vppevents.EventAdopted)
				m.ready = true
				return lease2, nil, loss2, nil
			},
			killPeer:           func(*activeVPPInstance) error { t.Error("form 1 killPeer called"); return nil },
			closeTransportOnly: func(active *activeVPPInstance) { m.closeTransportKeepLease(active) },
			cleanupActive:      m.stopAndCleanupActive,
			checkRecoveryEnd:   func(context.Context, *activeVPPInstance) (bool, string) { return false, "" },
		})
	}()

	waitUntilCondition(t, func() bool {
		return slices.Contains(eventNames(evs()), vppevents.EventConnected)
	})
	loss1 <- &connectionLossError{cause: vppevents.LossCauseTransport, err: net.ErrClosed}

	waitUntilCondition(t, func() bool {
		return slices.Contains(eventNames(evs()), vppevents.EventAdopted)
	})
	cancel()
	if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected lifecycle error: %v", err)
	}

	names := eventNames(evs())
	if slices.Contains(names, vppevents.EventReconnected) {
		t.Fatalf("form 1 emitted reconnected: %v", names)
	}
	if desc1.kills.Load() != 0 {
		t.Fatalf("form 1 sent %d kills", desc1.kills.Load())
	}
	if presenceCalls.Load() == 0 {
		t.Fatal("form 1 did not run registered presence check")
	}
}

// VALIDATES: D-3, D-7: SameProcess error or different physical peer fails form (1).
// PREVENTS: adopting a restarted replacement process as if forwarding state survived.
func TestFormOneRefusesAnotherProcess(t *testing.T) {
	oldLease, _ := newSignalTestLease(t, 7201)
	otherLease, desc2 := newSignalTestLease(t, 7202)

	same, err := oldLease.SameProcess(otherLease)
	if err != nil {
		t.Fatalf("SameProcess different peer returned err: %v", err)
	}
	if same {
		t.Fatal("SameProcess returned true for different pidfs inodes")
	}

	desc2.mu.Lock()
	desc2.dead = true
	desc2.mu.Unlock()
	if same, err := oldLease.SameProcess(otherLease); err == nil || same {
		t.Fatalf("SameProcess on dead lease = (%v, %v), want (false, err)", same, err)
	}
}

// VALIDATES: AC-10: after verify-time expires without adoption, SIGKILL is sent
// through retained pidfd and restart waits for exit proof.
// PREVENTS: spawning a second VPP beside a hung process.
func TestVerifyTimeExpiryKillsThroughPidfd(t *testing.T) {
	evs := captureVPPEvents(t)
	s := RecoverySettings{
		AliveTime:    2,
		VerifyTime:   1,
		Deadline:     60,
		LongReadTime: 10,
		CrashLoop:    CrashLoopSettings{Count: 3, Window: 60},
	}
	m := newLifecycleTestManager(t, s)
	clock := newFakeLifecycleClock(time.Unix(10000, 0))

	lease1, desc1 := newSignalTestLease(t, 7301)
	lease2, _ := newSignalTestLease(t, 7302)
	loss1 := make(chan error, 1)

	var starts atomic.Int32
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- m.runLifecycleWithOps(ctx, filepath.Join(m.confDir, "startup.conf"), lifecycleOps{
			now: clock.Now,
			waitDuration: func(waitCtx context.Context, d time.Duration) error {
				clock.Advance(d)
				return waitCtx.Err()
			},
			startVPP: func(_ context.Context, _ string, readyEvent string) (*activeVPPInstance, error) {
				n := starts.Add(1)
				m.emitEvent(readyEvent)
				m.ready = true
				m.notifyStartup(nil)
				if n == 1 {
					return &activeVPPInstance{lease: lease1, exited: make(chan error, 1), lossCh: loss1}, nil
				}
				if desc1.kills.Load() == 0 {
					t.Error("started replacement VPP before pidfd kill")
				}
				return &activeVPPInstance{lease: lease2, exited: make(chan error, 1), lossCh: make(chan error, 1)}, nil
			},
			reconnectSameProcess: func(context.Context, *ProcessLease) (*ProcessLease, *runtimeStats, <-chan error, error) {
				return nil, nil, nil, errors.New("still hung")
			},
			killPeer:           m.killActiveVPPPeer,
			waitPeerExit:       waitActiveVPPExit,
			closeTransportOnly: func(active *activeVPPInstance) { m.closeTransportKeepLease(active) },
			cleanupActive:      m.stopAndCleanupActive,
			checkRecoveryEnd:   func(context.Context, *activeVPPInstance) (bool, string) { return false, "" },
		})
	}()

	waitUntilCondition(t, func() bool {
		return slices.Contains(eventNames(evs()), vppevents.EventConnected)
	})
	loss1 <- &connectionLossError{cause: vppevents.LossCauseAliveTest, err: context.DeadlineExceeded}

	waitUntilCondition(t, func() bool {
		return slices.Contains(eventNames(evs()), vppevents.EventReconnected)
	})
	cancel()
	if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected lifecycle error: %v", err)
	}

	if desc1.kills.Load() != 1 {
		t.Fatalf("pidfd kills = %d, want 1", desc1.kills.Load())
	}
}

// VALIDATES: AC-17: Ze's own VPP outside ze-vpp@<release>.service is ended through
// retained pidfd after loss, starts ze-vpp@<release>.service, and counts one restart.
// PREVENTS: abandoning unit recovery or failing to terminate an out-of-unit Ze VPP.
func TestVPPOutsideUnitIsEndedAfterALoss(t *testing.T) {
	evs := captureVPPEvents(t)
	s := RecoverySettings{AliveTime: 2, VerifyTime: 1, Deadline: 60, LongReadTime: 10, CrashLoop: CrashLoopSettings{Count: 3, Window: 60}}
	m := newLifecycleTestManager(t, s)
	m.unitName = "ze-vpp@26.50.32.service"
	clock := newFakeLifecycleClock(time.Unix(11000, 0))

	lease1, desc1 := newSignalTestLease(t, 7401)
	lease2, _ := newSignalTestLease(t, 7402)
	loss1 := make(chan error, 1)

	var starts atomic.Int32
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- m.runLifecycleWithOps(ctx, filepath.Join(m.confDir, "startup.conf"), lifecycleOps{
			now: clock.Now,
			waitDuration: func(waitCtx context.Context, d time.Duration) error {
				clock.Advance(d)
				return waitCtx.Err()
			},
			startVPP: func(_ context.Context, _ string, readyEvent string) (*activeVPPInstance, error) {
				n := starts.Add(1)
				m.emitEvent(readyEvent)
				m.ready = true
				m.notifyStartup(nil)
				if n == 1 {
					return &activeVPPInstance{lease: lease1, outsideUnit: true, exited: make(chan error, 1), lossCh: loss1}, nil
				}
				return &activeVPPInstance{lease: lease2, outsideUnit: false, exited: make(chan error, 1), lossCh: make(chan error, 1)}, nil
			},
			reconnectSameProcess: func(context.Context, *ProcessLease) (*ProcessLease, *runtimeStats, <-chan error, error) {
				return nil, nil, nil, errors.New("verify failed")
			},
			killPeer:           m.killActiveVPPPeer,
			waitPeerExit:       waitActiveVPPExit,
			closeTransportOnly: func(active *activeVPPInstance) { m.closeTransportKeepLease(active) },
			cleanupActive:      m.stopAndCleanupActive,
			checkRecoveryEnd:   func(context.Context, *activeVPPInstance) (bool, string) { return false, "" },
		})
	}()

	waitUntilCondition(t, func() bool {
		return slices.Contains(eventNames(evs()), vppevents.EventConnected)
	})
	loss1 <- &connectionLossError{cause: vppevents.LossCauseAliveTest, err: context.DeadlineExceeded}

	waitUntilCondition(t, func() bool {
		return slices.Contains(eventNames(evs()), vppevents.EventReconnected)
	})
	cancel()
	if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected lifecycle error: %v", err)
	}

	if desc1.kills.Load() != 1 {
		t.Fatalf("outside-unit pidfd kills = %d, want 1", desc1.kills.Load())
	}
	if len(m.history.restarts.timestamps) != 1 {
		t.Fatalf("restarts counted = %d, want 1", len(m.history.restarts.timestamps))
	}
	var sawOutsideUnit bool
	for _, ev := range evs() {
		if ev.Name == vppevents.EventLost {
			var p vppevents.LostPayload
			if json.Unmarshal([]byte(ev.Payload), &p) == nil && p.OutsideUnit {
				sawOutsideUnit = true
			}
		}
	}
	if !sawOutsideUnit {
		t.Fatal("expected vpp/lost payload to report outside-unit=true")
	}
}

// VALIDATES: AC-18, AC-34, B-3: a VPP not proven by D-5 receives zero programming
// messages, zero signals, and no second VPP is started until its exit proof arrives.
// PREVENTS: taking over or killing /usr/bin/vpp or fighting for DPDK/hugepage resources.
func TestVPPNotOursIsNeverProgrammedOrSignalled(t *testing.T) {
	t.Cleanup(clearUnitIdentityReports)
	clearUnitIdentityReports()

	evs := captureVPPEvents(t)
	m := newLifecycleTestManager(t, testRecoverySettings())
	foreignLease, foreignDesc := newSignalTestLease(t, 7501)
	ownLease, _ := newSignalTestLease(t, 7502)

	var starts atomic.Int32
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- m.runLifecycleWithOps(ctx, filepath.Join(m.confDir, "startup.conf"), lifecycleOps{
			now:          time.Now,
			waitDuration: realWaitDuration,
			probeExistingSocket: func(context.Context) (*socketPeerProbe, error) {
				if starts.Load() > 0 || foreignDesc.isDead() {
					return nil, errors.New("no existing socket")
				}
				return &socketPeerProbe{
					classification: peerIdentityClassification{verdict: peerIdentityNotOurs},
					lease:          foreignLease,
					cleanup:        func() {},
				}, errors.New("no matching /run/ze-vpp start record")
			},
			startVPP: func(_ context.Context, _ string, readyEvent string) (*activeVPPInstance, error) {
				if !foreignDesc.isDead() {
					t.Error("started Ze VPP while foreign VPP still lived")
				}
				starts.Add(1)
				m.emitEvent(readyEvent)
				m.ready = true
				m.notifyStartup(nil)
				return &activeVPPInstance{lease: ownLease, exited: make(chan error, 1), lossCh: make(chan error, 1)}, nil
			},
			cleanupActive:    m.stopAndCleanupActive,
			checkRecoveryEnd: func(context.Context, *activeVPPInstance) (bool, string) { return false, "" },
		})
	}()

	waitUntilCondition(t, func() bool {
		return hasWarningWithCode(doctorVPPNotOursCode)
	})
	if starts.Load() != 0 {
		t.Fatalf("started %d VPPs while foreign process ran", starts.Load())
	}
	if foreignDesc.kills.Load() != 0 {
		t.Fatalf("sent %d signals to foreign VPP", foreignDesc.kills.Load())
	}

	// Foreign process exits: Ze clears warning and starts its own VPP.
	foreignDesc.markDead()

	waitUntilCondition(t, func() bool {
		return slices.Contains(eventNames(evs()), vppevents.EventConnected)
	})
	cancel()
	if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected lifecycle error: %v", err)
	}

	if starts.Load() != 1 {
		t.Fatalf("starts = %d, want 1 after foreign VPP exited", starts.Load())
	}
	if hasWarningWithCode(doctorVPPNotOursCode) {
		t.Fatal("expected doctor-vpp-not-ours warning to clear after foreign exit")
	}
}

// VALIDATES: AC-33: when the kernel refuses SIGKILL (EPERM), nothing is started beside
// the live process, deadline withdraws, and only the exit proof leads to starting a new VPP.
// PREVENTS: fighting an unkillable VPP started by another user for ports/sockets.
func TestRefusedSignalStartsNothing(t *testing.T) {
	evs := captureVPPEvents(t)
	s := RecoverySettings{AliveTime: 2, VerifyTime: 1, Deadline: 30, LongReadTime: 10, CrashLoop: CrashLoopSettings{Count: 3, Window: 60}}
	m := newLifecycleTestManager(t, s)
	clock := newFakeLifecycleClock(time.Unix(12000, 0))

	lease1, desc1 := newSignalTestLease(t, 7601)
	desc1.killErr = syscall.EPERM
	lease2, _ := newSignalTestLease(t, 7602)
	loss1 := make(chan error, 1)

	var starts atomic.Int32
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- m.runLifecycleWithOps(ctx, filepath.Join(m.confDir, "startup.conf"), lifecycleOps{
			now: clock.Now,
			waitDuration: func(waitCtx context.Context, d time.Duration) error {
				clock.Advance(d)
				select {
				case <-waitCtx.Done():
					return waitCtx.Err()
				default:
					return nil
				}
			},
			startVPP: func(_ context.Context, _ string, readyEvent string) (*activeVPPInstance, error) {
				n := starts.Add(1)
				if n == 2 && !desc1.isDead() {
					t.Error("started second VPP while EPERM-refused VPP still lived")
				}
				m.emitEvent(readyEvent)
				m.ready = true
				m.notifyStartup(nil)
				if n == 1 {
					return &activeVPPInstance{lease: lease1, exited: make(chan error, 1), lossCh: loss1}, nil
				}
				return &activeVPPInstance{lease: lease2, exited: make(chan error, 1), lossCh: make(chan error, 1)}, nil
			},
			reconnectSameProcess: func(context.Context, *ProcessLease) (*ProcessLease, *runtimeStats, <-chan error, error) {
				return nil, nil, nil, errors.New("verify failed")
			},
			killPeer:           m.killActiveVPPPeer,
			waitPeerExit:       waitActiveVPPExit,
			closeTransportOnly: func(active *activeVPPInstance) { m.closeTransportKeepLease(active) },
			cleanupActive:      m.stopAndCleanupActive,
			checkRecoveryEnd:   func(context.Context, *activeVPPInstance) (bool, string) { return false, "" },
		})
	}()

	waitUntilCondition(t, func() bool {
		return slices.Contains(eventNames(evs()), vppevents.EventConnected)
	})
	loss1 <- &connectionLossError{cause: vppevents.LossCauseAliveTest, err: context.DeadlineExceeded}

	// Deadline must emit withdrawn while EPERM process is still alive.
	waitUntilCondition(t, func() bool {
		return slices.Contains(eventNames(evs()), vppevents.EventWithdrawn)
	})
	if starts.Load() != 1 {
		t.Fatalf("starts = %d while unkillable process remained alive, want 1", starts.Load())
	}

	// Exit proof allows restart and vpp/recovered.
	desc1.markDead()
	waitUntilCondition(t, func() bool {
		return slices.Contains(eventNames(evs()), vppevents.EventRecovered)
	})
	cancel()
	if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected lifecycle error: %v", err)
	}
}

// VALIDATES: AC-19: passing recovery deadline outside Ready publishes vpp/withdrawn
// once with reason recovery-deadline.
// PREVENTS: never withdrawing or emitting repeated withdrawn events.
func TestDeadlineWithdraws(t *testing.T) {
	evs := captureVPPEvents(t)
	s := RecoverySettings{AliveTime: 2, VerifyTime: 1, Deadline: 30, LongReadTime: 10, CrashLoop: CrashLoopSettings{Count: 10, Window: 600}}
	m := newLifecycleTestManager(t, s)
	clock := newFakeLifecycleClock(time.Unix(13000, 0))

	lease1, desc1 := newSignalTestLease(t, 7701)
	lease2, _ := newSignalTestLease(t, 7702)
	exited1 := make(chan error, 1)

	var starts, failRestarts atomic.Int32
	failRestarts.Store(1)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- m.runLifecycleWithOps(ctx, filepath.Join(m.confDir, "startup.conf"), lifecycleOps{
			now: clock.Now,
			waitDuration: func(waitCtx context.Context, d time.Duration) error {
				clock.Advance(d)
				return waitCtx.Err()
			},
			startVPP: func(_ context.Context, _ string, readyEvent string) (*activeVPPInstance, error) {
				if starts.Load() == 0 {
					starts.Add(1)
					m.emitEvent(readyEvent)
					m.ready = true
					m.notifyStartup(nil)
					return &activeVPPInstance{lease: lease1, exited: exited1, lossCh: make(chan error, 1)}, nil
				}
				if failRestarts.Load() != 0 {
					return nil, errors.New("start refused")
				}
				starts.Add(1)
				m.emitEvent(readyEvent)
				m.ready = true
				return &activeVPPInstance{lease: lease2, exited: make(chan error, 1), lossCh: make(chan error, 1)}, nil
			},
			cleanupActive:    m.stopAndCleanupActive,
			checkRecoveryEnd: func(context.Context, *activeVPPInstance) (bool, string) { return false, "" },
		})
	}()

	waitUntilCondition(t, func() bool {
		return slices.Contains(eventNames(evs()), vppevents.EventConnected)
	})
	desc1.mu.Lock()
	desc1.dead = true
	desc1.mu.Unlock()
	exited1 <- errors.New("crashed")

	waitUntilCondition(t, func() bool {
		return slices.Contains(eventNames(evs()), vppevents.EventWithdrawn)
	})
	failRestarts.Store(0)
	waitUntilCondition(t, func() bool {
		return slices.Contains(eventNames(evs()), vppevents.EventRecovered)
	})
	cancel()
	if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected lifecycle error: %v", err)
	}

	var withdrawCount int
	var reason string
	for _, ev := range evs() {
		if ev.Name == vppevents.EventWithdrawn {
			withdrawCount++
			var p vppevents.WithdrawnPayload
			if json.Unmarshal([]byte(ev.Payload), &p) == nil {
				reason = p.Reason
			}
		}
	}
	if withdrawCount != 1 || reason != vppevents.WithdrawReasonRecoveryDeadline {
		t.Fatalf("withdrawCount=%d reason=%q, want 1 recovery-deadline", withdrawCount, reason)
	}
}

// VALIDATES: AC-20: reaching crash-loop count inside window emits vpp/withdrawn
// (reason: crash-loop) BEFORE attempting the 3rd restart.
// PREVENTS: executing a 3rd crash-loop restart before withdrawing routes.
func TestCrashLoopWithdrawsBeforeTheThirdRestart(t *testing.T) {
	evs := captureVPPEvents(t)
	s := RecoverySettings{AliveTime: 2, VerifyTime: 1, Deadline: 300, LongReadTime: 10, CrashLoop: CrashLoopSettings{Count: 3, Window: 600}}
	m := newLifecycleTestManager(t, s)
	m.history = &lifecycleHistory{}
	m.history.returnWait.currentWait = time.Millisecond // keep test fast while verifying pre-3rd withdrawal
	clock := newFakeLifecycleClock(time.Unix(14000, 0))

	var starts atomic.Int32
	var startSawWithdrawn atomic.Bool
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- m.runLifecycleWithOps(ctx, filepath.Join(m.confDir, "startup.conf"), lifecycleOps{
			now: clock.Now,
			waitDuration: func(waitCtx context.Context, d time.Duration) error {
				clock.Advance(d)
				return waitCtx.Err()
			},
			startVPP: func(_ context.Context, _ string, readyEvent string) (*activeVPPInstance, error) {
				n := starts.Add(1)
				if n == 4 { // initial boot (1) + 1st restart (2) + 2nd restart (3) + 3rd restart attempt (4)
					startSawWithdrawn.Store(slices.Contains(eventNames(evs()), vppevents.EventWithdrawn))
				}
				lease, desc := newSignalTestLease(t, uint64(7800+n))
				exited := make(chan error, 1)
				m.emitEvent(readyEvent)
				m.ready = true
				m.notifyStartup(nil)
				if n <= 3 {
					desc.mu.Lock()
					desc.dead = true
					desc.mu.Unlock()
					exited <- errors.New("crash")
				}
				return &activeVPPInstance{lease: lease, exited: exited, lossCh: make(chan error, 1)}, nil
			},
			cleanupActive:    m.stopAndCleanupActive,
			checkRecoveryEnd: func(context.Context, *activeVPPInstance) (bool, string) { return false, "" },
		})
	}()

	waitUntilCondition(t, func() bool {
		return slices.Contains(eventNames(evs()), vppevents.EventWithdrawn) && starts.Load() >= 4
	})
	cancel()
	if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected lifecycle error: %v", err)
	}

	if !startSawWithdrawn.Load() {
		t.Fatal("vpp/withdrawn was not emitted BEFORE attempting the 3rd restart")
	}
	var payload vppevents.WithdrawnPayload
	for _, ev := range evs() {
		if ev.Name == vppevents.EventWithdrawn {
			_ = json.Unmarshal([]byte(ev.Payload), &payload)
			break
		}
	}
	if payload.Reason != vppevents.WithdrawReasonCrashLoop || payload.Restarts != 3 {
		t.Fatalf("withdrawn payload = %+v, want crash-loop with 3 restarts", payload)
	}
}

// VALIDATES: AC-21, AC-22, B-7, D-6: backoff is 0s on first restart in window,
// doubles inside window up to 60s, and restarts older than window stop counting.
// PREVENTS: never-resetting backoff or exceeding maxRestartBackoff (60s).
func TestBackoffFollowsTheWindow(t *testing.T) {
	var w restartWindow
	window := 600 * time.Second
	now := time.Unix(1000, 0)

	// 1st restart: 0 delay, then record puts 1 in window -> 2nd gets 1s, 3rd gets 2s, ..., cap 60s.
	wantDelays := []time.Duration{
		0,
		1 * time.Second,
		2 * time.Second,
		4 * time.Second,
		8 * time.Second,
		16 * time.Second,
		32 * time.Second,
		60 * time.Second,
		60 * time.Second,
	}
	for i, want := range wantDelays {
		got := w.backoff(now, window, time.Second, maxRestartBackoff)
		if got != want {
			t.Fatalf("restart %d backoff = %v, want %v", i+1, got, want)
		}
		w.record(now, window)
		now = now.Add(time.Second)
	}

	// Advancing past window prunes every restart so next delay resets to 0.
	now = now.Add(window)
	if got := w.backoff(now, window, time.Second, maxRestartBackoff); got != 0 {
		t.Fatalf("after window expiry backoff = %v, want 0", got)
	}
}

// VALIDATES: AC-44, B-6: after crash-loop withdrawal return wait starts at 60s,
// doubles on loss during wait or < 10m up to 600s, and resets to 60s after 10m up.
// PREVENTS: oscillating interfaces immediately after crash-loop or stuck 600s wait forever.
func TestReturnWaitDoublesAndGoesBack(t *testing.T) {
	timing := timingFromRecovery(testRecoverySettings())
	var tr returnWaitTracker
	now := time.Unix(20000, 0)

	tr.onCrashLoopWithdrawal(timing)
	if wait := tr.startStabilizing(now, timing); wait != 60*time.Second {
		t.Fatalf("initial return wait = %v, want 60s", wait)
	}

	// Loss during stabilization wait doubles wait to 120s -> 240s -> 480s -> 600s (cap).
	for _, want := range []time.Duration{120 * time.Second, 240 * time.Second, 480 * time.Second, 600 * time.Second, 600 * time.Second} {
		now = now.Add(10 * time.Second)
		tr.onLoss(now, timing)
		if tr.currentWait != want {
			t.Fatalf("currentWait after early loss = %v, want %v", tr.currentWait, want)
		}
		wait := tr.startStabilizing(now, timing)
		if wait != want {
			t.Fatalf("startStabilizing = %v, want %v", wait, want)
		}
	}

	// Complete stabilization, then lose within 10 minutes: stays capped at 600s.
	now = now.Add(600 * time.Second)
	tr.completeStabilizing(now)
	tr.onLoss(now.Add(5*time.Minute), timing)
	if tr.currentWait != 600*time.Second {
		t.Fatalf("loss within 10m did not preserve cap: %v", tr.currentWait)
	}

	// Complete stabilization and stay up >= 10 minutes -> resets to 60s.
	tr.completeStabilizing(now)
	tr.maybeResetWait(now.Add(10*time.Minute), timing)
	if tr.currentWait != 60*time.Second {
		t.Fatalf("wait after 10m up = %v, want 60s", tr.currentWait)
	}
}

// VALIDATES: AC-41: a planned plugin restart emits disconnected then reconnected and
// leaves the crash-loop restart list unchanged.
// PREVENTS: planned plugin changes falsely counting toward crash-loop withdrawal.
func TestPlannedRestartIsNoLoss(t *testing.T) {
	evs := captureVPPEvents(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var runCount atomic.Int32
	runtime := newVPPLifecycle(ctx, func(runCtx context.Context, settings *VPPSettings, req *startupRequirements, reconnected bool, ready chan<- startupSignal) error {
		idx := runCount.Add(1)
		m := newLifecycleTestManager(t, settings.Recovery)
		m.hasRunOnce = reconnected
		m.requirements = req
		m.startup = ready
		if hist, ok := runCtx.Value(lifecycleHistoryContextKey{}).(*lifecycleHistory); ok && hist != nil {
			m.history = hist
		}
		if idx == 1 {
			m.history.restarts.record(time.Unix(1000, 0), 600*time.Second)
		}
		ev := vppevents.EventConnected
		if reconnected {
			ev = vppevents.EventReconnected
		}
		m.emitEvent(ev)
		m.ready = true
		m.notifyStartup(nil)
		<-runCtx.Done()
		m.retireReadiness()
		return nil
	})

	// Seed history window inside runtime.
	first := &VPPSettings{Enabled: true, APISocket: filepath.Join(t.TempDir(), "api.sock"), Recovery: testRecoverySettings()}
	if err := runtime.Install(first); err != nil {
		t.Fatal(err)
	}
	if err := runtime.Start(); err != nil {
		t.Fatal(err)
	}

	// Trigger a planned restart (different APISocket makes startsSameVPP false).
	second := *first
	second.APISocket = filepath.Join(t.TempDir(), "api2.sock")
	if err := runtime.Install(&second); err != nil {
		t.Fatal(err)
	}
	if err := runtime.Stop(); err != nil {
		t.Fatal(err)
	}

	names := eventNames(evs())
	want := []string{vppevents.EventConnected, vppevents.EventDisconnected, vppevents.EventReconnected, vppevents.EventDisconnected}
	if !slices.Equal(names, want) {
		t.Fatalf("events = %v, want %v", names, want)
	}
	if slices.Contains(names, vppevents.EventLost) {
		t.Fatalf("planned restart emitted lost: %v", names)
	}
	if count := len(runtime.history.restarts.timestamps); count != 1 {
		t.Fatalf("planned restart modified restart list count = %d, want 1", count)
	}
}

// VALIDATES: AC-43: recovery stays open while any D-4 condition (absent previously
// bound port, unanswered firewall apply, waiting links, FIB replay) is pending,
// while VPP link refusals do not hold recovery open.
// PREVENTS: declaring recovery finished prematurely or hanging forever on VPP refusals.
func TestRecoveryEndsOnlyWhenNothingIsOwed(t *testing.T) {
	evs := captureVPPEvents(t)
	s := RecoverySettings{AliveTime: 2, VerifyTime: 1, Deadline: 30, LongReadTime: 10, CrashLoop: CrashLoopSettings{Count: 5, Window: 600}}
	m := newLifecycleTestManager(t, s)
	m.linkHold = NewLinkHold()
	m.linkHold.SetDesiredHold(true)
	clock := newFakeLifecycleClock(time.Unix(15000, 0))

	// Register temporary recovery condition representing port/firewall/FIB pending state.
	condName := fmt.Sprintf("test-rec-cond-%d", nextConnectorIdentity())
	var externalPending atomic.Bool
	externalPending.Store(true)
	if err := RegisterRecoveryCondition(condName, func(context.Context) (bool, string) {
		if externalPending.Load() {
			return true, "port/firewall/fib still owed"
		}
		return false, ""
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		recoveryConditionsState.Lock()
		delete(recoveryConditionsState.byName, condName)
		recoveryConditionsState.Unlock()
	})

	// Put a waiting link into LinkHold (simulating link waiting for firewall rules).
	if held := m.linkHold.RequestUp(WaitingLink{SwIfIndex: 7, Name: "eth0", Owner: 1}); !held {
		t.Fatal("expected waiting link to be held")
	}

	lease1, desc1 := newSignalTestLease(t, 7901)
	lease2, _ := newSignalTestLease(t, 7902)
	exited1 := make(chan error, 1)

	var starts atomic.Int32
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- m.runLifecycleWithOps(ctx, filepath.Join(m.confDir, "startup.conf"), lifecycleOps{
			now: clock.Now,
			waitDuration: func(waitCtx context.Context, d time.Duration) error {
				clock.Advance(d)
				return waitCtx.Err()
			},
			startVPP: func(_ context.Context, _ string, readyEvent string) (*activeVPPInstance, error) {
				n := starts.Add(1)
				m.emitEvent(readyEvent)
				m.ready = true
				m.notifyStartup(nil)
				if n == 1 {
					return &activeVPPInstance{lease: lease1, exited: exited1, lossCh: make(chan error, 1)}, nil
				}
				return &activeVPPInstance{lease: lease2, exited: make(chan error, 1), lossCh: make(chan error, 1)}, nil
			},
			cleanupActive: m.stopAndCleanupActive,
			checkRecoveryEnd: func(checkCtx context.Context, _ *activeVPPInstance) (bool, string) {
				if p, detail := checkRecoveryConditions(checkCtx); p {
					return true, detail
				}
				if m.linkHold.HasPendingWaitingLinks(true) {
					return true, "waiting link"
				}
				return false, ""
			},
		})
	}()

	// Clear initial boot conditions quickly.
	externalPending.Store(false)
	m.linkHold.SetDown(7)

	waitUntilCondition(t, func() bool {
		return m.history != nil && m.history.logs.currentState() == LifecycleReady
	})

	// Now arm pending conditions and crash VPP so recovery blocks until deadline!
	externalPending.Store(true)
	m.linkHold.RequestUp(WaitingLink{SwIfIndex: 8, Name: "eth1", Owner: 1})
	desc1.mu.Lock()
	desc1.dead = true
	desc1.mu.Unlock()
	exited1 <- errors.New("crashed")

	waitUntilCondition(t, func() bool {
		return slices.Contains(eventNames(evs()), vppevents.EventWithdrawn)
	})

	// Clear external condition and refuse the waiting link via NotifyRulesRefused
	// (a VPP refusal is an answer and must NOT hold recovery open).
	externalPending.Store(false)
	m.linkHold.NotifyRulesRefused()

	waitUntilCondition(t, func() bool {
		return slices.Contains(eventNames(evs()), vppevents.EventRecovered)
	})
	cancel()
	if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected lifecycle error: %v", err)
	}
}

// VALIDATES: AC-42, B-8: ten attempts with the same failure cause emit one
// warning line, a new cause emits another, and recovery logs the attempt count.
// PREVENTS: log flooding during prolonged VPP outages.
func TestRepeatedFailureLogsOnce(t *testing.T) {
	var buf bytes.Buffer
	handler := slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})
	lg := slog.New(handler)
	_ = slogutil.DiscardLogger()

	var f failureLogState
	errA := errors.New("connect refused")
	errB := errors.New("bundle verification failed")
	for range 10 {
		f.recordFailure(lg, "connect-refused", "vpp: restart attempt failed", errA)
	}
	f.recordFailure(lg, "bundle-bad", "vpp: restart attempt failed", errB)

	output := buf.String()
	if got := strings.Count(output, "vpp: restart attempt failed"); got != 2 {
		t.Fatalf("warn lines = %d, want 2 (output=%s)", got, output)
	}

	buf.Reset()
	infoLg := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo}))
	f.recordRecovered(infoLg, "vpp: dataplane ready")
	if !strings.Contains(buf.String(), "attempts=11") {
		t.Fatalf("recovered log %q did not report attempts=11", buf.String())
	}
}

// VALIDATES: Risks R-6: a manager replaced mid-recovery publishes disconnected
// (when ready) without vpp/lost and its successor starts cleanly as at boot.
// PREVENTS: leaking recovery state or spurious vpp/lost events across replacements.
func TestReplacementDuringRecoveryStartsAsAtBoot(t *testing.T) {
	evs := captureVPPEvents(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var runCount atomic.Int32
	inReconfiguring := make(chan struct{})
	runtime := newVPPLifecycle(ctx, func(runCtx context.Context, settings *VPPSettings, req *startupRequirements, reconnected bool, ready chan<- startupSignal) error {
		idx := runCount.Add(1)
		m := newLifecycleTestManager(t, settings.Recovery)
		m.hasRunOnce = reconnected
		m.requirements = req
		m.startup = ready
		m.ready = true
		m.notifyStartup(nil)
		if idx == 1 {
			close(inReconfiguring)
		} else {
			m.emitEvent(vppevents.EventReconnected)
		}
		<-runCtx.Done()
		m.retireReadiness()
		return nil
	})

	first := &VPPSettings{Enabled: true, APISocket: filepath.Join(t.TempDir(), "api1.sock"), Recovery: testRecoverySettings()}
	if err := runtime.Install(first); err != nil {
		t.Fatal(err)
	}
	if err := runtime.Start(); err != nil {
		t.Fatal(err)
	}
	<-inReconfiguring

	second := *first
	second.APISocket = filepath.Join(t.TempDir(), "api2.sock")
	if err := runtime.Install(&second); err != nil {
		t.Fatal(err)
	}
	if err := runtime.Stop(); err != nil {
		t.Fatal(err)
	}

	names := eventNames(evs())
	if slices.Contains(names, vppevents.EventLost) {
		t.Fatalf("replacement emitted vpp/lost: %v", names)
	}
	if !slices.Contains(names, vppevents.EventDisconnected) || !slices.Contains(names, vppevents.EventReconnected) {
		t.Fatalf("replacement events = %v, want disconnected and reconnected", names)
	}
}

// VALIDATES: D-4 -- after a deadline withdrawal, settleReconfiguring gives the
// new VPP start a fresh deadline window to finish async monitor start and
// interface restore instead of treating the expired pre-withdrawal deadline as
// an immediate presence-check loss on millisecond zero.
func TestPostWithdrawalReconfigureWaitsForPresence(t *testing.T) {
	t.Run("waits for presence after withdrawal", func(t *testing.T) {
		m := newLifecycleTestManager(t, testRecoverySettings())
		clock := newFakeLifecycleClock(time.Unix(10000, 0))
		timing := timingFromRecovery(testRecoverySettings())
		active := &activeVPPInstance{exited: make(chan error, 1), lossCh: make(chan error, 1)}
		withdrawn := true
		var presenceCalls int
		ops := lifecycleOps{
			now: clock.Now,
			waitDuration: func(context.Context, time.Duration) error {
				clock.Advance(timing.recoveryPollInterval)
				return nil
			},
			checkRecoveryEnd: func(context.Context, *activeVPPInstance) (bool, string) {
				return false, ""
			},
			checkPresence: func(context.Context) error {
				presenceCalls++
				if presenceCalls < 3 {
					return errors.New("iface-vpp: interface monitor not yet started")
				}
				return nil
			},
		}
		settled, loss := m.settleReconfiguring(
			t.Context(),
			&active,
			ops,
			timing,
			&lifecycleHistory{},
			&withdrawn,
			clock.Now().Add(-5*time.Second),
			slogutil.DiscardLogger(),
			func(LifecycleState, ...any) {},
			func(time.Time) {},
		)
		if !settled {
			t.Fatalf("settled = false (loss=%+v), want true once presence succeeds", loss)
		}
		if loss.cause != "" {
			t.Fatalf("loss.cause = %q, want empty", loss.cause)
		}
		if presenceCalls != 3 {
			t.Fatalf("presenceCalls = %d, want 3", presenceCalls)
		}
	})

	t.Run("fails once fresh reconfigure deadline expires", func(t *testing.T) {
		m := newLifecycleTestManager(t, testRecoverySettings())
		clock := newFakeLifecycleClock(time.Unix(10000, 0))
		timing := timingFromRecovery(testRecoverySettings())
		active := &activeVPPInstance{exited: make(chan error, 1), lossCh: make(chan error, 1)}
		withdrawn := true
		ops := lifecycleOps{
			now: clock.Now,
			waitDuration: func(context.Context, time.Duration) error {
				clock.Advance(timing.deadline)
				return nil
			},
			checkRecoveryEnd: func(context.Context, *activeVPPInstance) (bool, string) {
				return false, ""
			},
			checkPresence: func(context.Context) error {
				return errors.New("iface-vpp: created interface missing")
			},
		}
		settled, loss := m.settleReconfiguring(
			t.Context(),
			&active,
			ops,
			timing,
			&lifecycleHistory{},
			&withdrawn,
			clock.Now().Add(-5*time.Second),
			slogutil.DiscardLogger(),
			func(LifecycleState, ...any) {},
			func(time.Time) {},
		)
		if settled {
			t.Fatal("settled = true, want false after fresh reconfigure deadline expires")
		}
		if loss.cause != vppevents.LossCauseAliveTest {
			t.Fatalf("loss.cause = %q, want %q", loss.cause, vppevents.LossCauseAliveTest)
		}
	})
}

// VALIDATES: 6a: non-*bundleRefusalError boot and retry failures raise a warning on
// the report bus under doctor-vpp-process / start-check (visible to show warnings
// and ze doctor), deduplicate identical log lines across retries, and clear on recovery.
// PREVENTS: silent boot/retry crashes invisible to show warnings and ze doctor.
func TestNonRefusalBootFailureReportsAndDeduplicates(t *testing.T) {
	t.Cleanup(clearStartRefusalReports)
	clearStartRefusalReports()

	before := logger()
	t.Cleanup(func() { setVPPLogger(before) })
	var logBuf bytes.Buffer
	setVPPLogger(slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn})))

	rig := newCheckRig(t, realAnswers(t))
	startupCh := make(chan startupSignal, 1)
	rig.manager.startup = startupCh

	firstErr := errors.New("exec failed: permission denied")
	rig.manager.reportStartFailure(firstErr)

	// Drain initial startup signal so subsequent calls mimic retry iterations.
	select {
	case sig := <-startupCh:
		if _, ok := sig.(startupRetrying); !ok {
			t.Fatalf("startup signal = %#v, want startupRetrying", sig)
		}
	default:
		t.Fatal("expected startupRetrying signal on first boot failure")
	}

	if _, present, _ := report.SourceWarnings(processReportSource, codeDoctorVPPProcess, startCheckSubject); !present {
		t.Fatal("first non-refusal boot failure missing from report.Warnings()")
	}
	foundInDoctor := false
	for _, f := range checkProcessPeer(diagnostic.DoctorCheckContext{}) {
		if f.Code == codeDoctorVPPProcess && strings.Contains(f.Message, "permission denied") {
			foundInDoctor = true
			break
		}
	}
	if !foundInDoctor {
		t.Fatal("non-refusal boot failure missing from ze doctor findings")
	}

	// Same error on retry MUST NOT spam logs.
	rig.manager.reportStartFailure(firstErr)
	if got := strings.Count(logBuf.String(), startFailedRetryLog); got != 1 {
		t.Fatalf("warn log lines for repeated failure = %d, want 1\n%s", got, logBuf.String())
	}

	// Different *opererr.Error updates warning and logs once more.
	secondErr := opererr.Wrap(errors.New("socket refused"), "vpp: connect", "Could not connect to VPP API socket.", "ze doctor")
	rig.manager.reportStartFailure(secondErr)
	if got := strings.Count(logBuf.String(), startFailedRetryLog); got != 2 {
		t.Fatalf("warn log lines after new failure = %d, want 2\n%s", got, logBuf.String())
	}
	got, present := startFailureReport()
	if !present || got.Fix != "ze doctor" {
		t.Fatalf("updated warning = %+v (present=%v), want Fix=ze doctor", got, present)
	}

	// Recovery clears startCheckSubject.
	rig.manager.endStartRefusal(rig.files)
	if _, present, _ := report.SourceWarnings(processReportSource, codeDoctorVPPProcess, startCheckSubject); present {
		t.Fatal("startCheckSubject warning remained after recovery")
	}

	// Recovery also clears startCheckSubject when startFiles is nil.
	rig.manager.startFiles = nil
	rig.manager.reportStartFailure(firstErr)
	if _, present, _ := report.SourceWarnings(processReportSource, codeDoctorVPPProcess, startCheckSubject); !present {
		t.Fatal("warning missing before nil-startFiles recovery")
	}
	// stats unavailable returns err after runManagedStartupSteps; startCheckSubject still clears beforehand.
	if _, err := rig.manager.activateManagedWithMode(t.Context(), rig.owned, func(string) (runtimeStatsClient, error) {
		return nil, errors.New("stats unavailable")
	}, vppevents.EventConnected); err == nil {
		t.Fatal("expected error when stats connection is unavailable")
	}
	if _, present, _ := report.SourceWarnings(processReportSource, codeDoctorVPPProcess, startCheckSubject); present {
		t.Fatal("startCheckSubject warning remained after nil-startFiles recovery")
	}
}
