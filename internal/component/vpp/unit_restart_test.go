// Design: docs/research/vpp-deployment-reference.md -- D-5/D-6/D-9 systemd unit restart, NRestarts accounting, upgrade stop-before-start, and shutdown custody tests.

package vpp

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/systemdunit"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
)

// VALIDATES: D-5, A-15: a start record under /run/ze-vpp matching the API socket
// peer's pidfs identity and expected bundle manifest digest proves Ze's own VPP
// without ever reading /proc/<pid>/exe or MainPID.
// PREVENTS: relying on /proc/<pid>/exe when capabilities differ, using MainPID,
// or accepting a spoofed PID.
func TestStartRecordMatchesPeerPidfdAndManifestDigest(t *testing.T) {
	dir := t.TempDir()
	startRecordPath := filepath.Join(dir, vppStartRecordFile)
	const wantDigest = "1111111111111111111111111111111111111111111111111111111111111111"
	const peerInode uint64 = 8101

	if err := writeStartRecordAtomic(startRecordPath, StartRecord{
		PID:            4242,
		PidfdInode:     peerInode,
		Version:        PinnedVPPVersion,
		SourceCommit:   PinnedVPPSourceCommit,
		PatchDigest:    PinnedVPPPatchDigest,
		ManifestSHA256: wantDigest,
	}); err != nil {
		t.Fatal(err)
	}

	prevPeerInUnit := peerInUnitFn
	t.Cleanup(func() { peerInUnitFn = prevPeerInUnit })
	peerInUnitFn = func(p *processWitness, expectedUnit string) (bool, string, error) {
		ok := p != nil && p.identity.inode == peerInode && expectedUnit == "ze-vpp@26.50.31.service"
		return ok, "/system.slice/ze-vpp@26.50.31.service", nil
	}

	peer, _ := newPeerTestWitness(t, peerInode)
	classification, err := classifyPeerIdentity(peer, startRecordPath, wantDigest, "ze-vpp@26.50.31.service")
	if err != nil {
		t.Fatalf("classifyPeerIdentity returned unexpected error: %v", err)
	}
	if classification.verdict != peerIdentityInUnit {
		t.Fatalf("verdict = %d, want peerIdentityInUnit (%d)", classification.verdict, peerIdentityInUnit)
	}

	// Verify D-3 and D-5 invariants: production identity/unit code never opens
	// /proc/<pid>/exe and never queries or parses MainPID.
	for _, srcFile := range []string{"process_identity.go", "process_identity_linux.go", "unit_restart.go", "lifecycle.go"} {
		data, readErr := os.ReadFile(srcFile) //nolint:gosec // test checks static repository source invariant
		if readErr != nil {
			t.Fatal(readErr)
		}
		for line := range strings.SplitSeq(string(data), "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "//") {
				continue
			}
			if strings.Contains(trimmed, "Readlink") || strings.Contains(trimmed, `"/exe"`) || strings.Contains(trimmed, `+ "/exe`) {
				t.Fatalf("%s references proc exe (%s); D-5 forbids reading /proc/<pid>/exe", srcFile, trimmed)
			}
			if strings.Contains(trimmed, "MainPID") {
				t.Fatalf("%s references MainPID (%s); D-3 forbids MainPID", srcFile, trimmed)
			}
		}
	}
}

// VALIDATES: D-5, AC-18, AC-34: missing start record, pidfs mismatch, or a
// differing manifest digest not proven in ze-vpp@<other>.service classifies as
// peerIdentityNotOurs without ever reading /proc/<pid>/exe.
// PREVENTS: accepting a foreign or compromised VPP process on the API socket.
func TestStartRecordMissingOrMismatchedDigestRefusesVPP(t *testing.T) {
	const wantDigest = "2222222222222222222222222222222222222222222222222222222222222222"
	const otherDigest = "3333333333333333333333333333333333333333333333333333333333333333"

	prevOther := peerOtherReleaseUnitFn
	t.Cleanup(func() { peerOtherReleaseUnitFn = prevOther })
	peerOtherReleaseUnitFn = func(*processWitness, StartRecord, string) (string, bool, error) {
		return "", false, nil
	}

	peer, _ := newPeerTestWitness(t, 9001)

	t.Run("missing start record", func(t *testing.T) {
		missingPath := filepath.Join(t.TempDir(), vppStartRecordFile)
		c, err := classifyPeerIdentity(peer, missingPath, wantDigest, "ze-vpp@26.50.31.service")
		if err == nil {
			t.Fatal("expected error when start record is missing")
		}
		if c.verdict != peerIdentityNotOurs {
			t.Fatalf("verdict = %d, want peerIdentityNotOurs", c.verdict)
		}
	})

	t.Run("pidfd inode mismatch", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), vppStartRecordFile)
		if err := writeStartRecordAtomic(path, StartRecord{
			PID:            4242,
			PidfdInode:     9999,
			ManifestSHA256: wantDigest,
		}); err != nil {
			t.Fatal(err)
		}
		c, err := classifyPeerIdentity(peer, path, wantDigest, "ze-vpp@26.50.31.service")
		if err == nil {
			t.Fatal("expected error on pidfd inode mismatch")
		}
		if c.verdict != peerIdentityNotOurs {
			t.Fatalf("verdict = %d, want peerIdentityNotOurs", c.verdict)
		}
	})

	t.Run("differing manifest digest outside other unit", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), vppStartRecordFile)
		if err := writeStartRecordAtomic(path, StartRecord{
			PID:            4242,
			PidfdInode:     9001,
			ManifestSHA256: otherDigest,
		}); err != nil {
			t.Fatal(err)
		}
		c, err := classifyPeerIdentity(peer, path, wantDigest, "ze-vpp@26.50.31.service")
		if err == nil {
			t.Fatal("expected error on mismatched manifest digest")
		}
		if c.verdict != peerIdentityNotOurs {
			t.Fatalf("verdict = %d, want peerIdentityNotOurs", c.verdict)
		}
	})
}

// VALIDATES: D-6, AC-13, AC-14: each systemd unit state decides the exact D-6
// action (wait without start during activating/auto-restart, connect on new
// InvocationID, start on inactive/failed, and reset-failed before start on
// start-limit-hit).
// PREVENTS: sending redundant systemctl start during auto-restart (S-2) or
// getting stuck forever in failed start-limit-hit (S-4).
func TestUnitStateDecidesTheAction(t *testing.T) {
	t.Run("decision matrix", func(t *testing.T) {
		cases := []struct {
			name    string
			raw     string
			prevInv string
			want    unitRestartAction
			wantErr bool
		}{
			{
				name: "activating waits without start",
				raw:  "ActiveState=activating\nSubState=start\nInvocationID=inv-1\n",
				want: unitActionWait,
			},
			{
				name: "auto-restart substate waits without start",
				raw:  "ActiveState=activating\nSubState=auto-restart\nResult=signal\nInvocationID=inv-1\n",
				want: unitActionWait,
			},
			{
				name:    "deactivating waits without start",
				raw:     "ActiveState=deactivating\nSubState=stop-post\nInvocationID=inv-1\n",
				prevInv: "inv-1",
				want:    unitActionWait,
			},
			{
				name:    "active with unchanged InvocationID waits",
				raw:     "ActiveState=active\nSubState=running\nInvocationID=inv-1\n",
				prevInv: "inv-1",
				want:    unitActionWait,
			},
			{
				name:    "active with missing InvocationID after prior invocation waits",
				raw:     "ActiveState=active\nSubState=running\n",
				prevInv: "inv-1",
				want:    unitActionWait,
			},
			{
				name:    "active with new InvocationID connects without start",
				raw:     "ActiveState=active\nSubState=running\nInvocationID=inv-2\n",
				prevInv: "inv-1",
				want:    unitActionConnect,
			},
			{
				name: "active on initial connect with no prior invocation connects",
				raw:  "ActiveState=active\nSubState=running\nInvocationID=inv-1\n",
				want: unitActionConnect,
			},
			{
				name: "inactive starts unit",
				raw:  "ActiveState=inactive\nSubState=dead\n",
				want: unitActionStart,
			},
			{
				name: "failed with signal starts unit",
				raw:  "ActiveState=failed\nSubState=failed\nResult=signal\n",
				want: unitActionStart,
			},
			{
				name: "failed with start-limit-hit resets then starts",
				raw:  "ActiveState=failed\nSubState=failed\nResult=start-limit-hit\n",
				want: unitActionResetAndStart,
			},
			{
				name:    "missing ActiveState fails closed",
				raw:     "SubState=running\n",
				wantErr: true,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				props := systemdunit.ParseProperties([]byte(tc.raw))
				got, err := decideUnitRestartAction(props, tc.prevInv)
				if tc.wantErr {
					if err == nil {
						t.Fatalf("expected error, got action %d", got)
					}
					return
				}
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if got != tc.want {
					t.Fatalf("action = %d, want %d", got, tc.want)
				}
			})
		}
	})

	t.Run("prepare waits out auto-restart without sending start", func(t *testing.T) {
		prevShow := showVPPUnitPropsFn
		prevStart := startVPPUnitFn
		prevReset := resetVPPUnitFn
		prevPoll := unitPollInterval
		t.Cleanup(func() {
			showVPPUnitPropsFn = prevShow
			startVPPUnitFn = prevStart
			resetVPPUnitFn = prevReset
			unitPollInterval = prevPoll
		})
		unitPollInterval = time.Millisecond

		states := []string{
			"ActiveState=activating\nSubState=auto-restart\nInvocationID=inv-1\nNRestarts=1\n",
			"ActiveState=activating\nSubState=start\nInvocationID=inv-2\nNRestarts=1\n",
			"ActiveState=active\nSubState=running\nInvocationID=inv-1\nNRestarts=1\n",
			"ActiveState=active\nSubState=running\nInvocationID=inv-2\nNRestarts=1\n",
		}
		var idx atomic.Int32
		showVPPUnitPropsFn = func(context.Context, string, ...string) (systemdunit.Properties, error) {
			i := min(int(idx.Add(1)-1), len(states)-1)
			return systemdunit.ParseProperties([]byte(states[i])), nil
		}
		var ops []string
		startVPPUnitFn = func(_ context.Context, unit string) error {
			ops = append(ops, "start:"+unit)
			return nil
		}
		resetVPPUnitFn = func(_ context.Context, unit string) error {
			ops = append(ops, "reset:"+unit)
			return nil
		}

		m := newLifecycleTestManager(t, testRecoverySettings())
		m.unitName = "ze-vpp@26.50.32.service"
		started, err := m.prepareSystemdUnitForConnect(t.Context(), true, "inv-1")
		if err != nil {
			t.Fatalf("prepareSystemdUnitForConnect: %v", err)
		}
		if started {
			t.Fatal("expected wait+connect without sending systemctl start")
		}
		if len(ops) != 0 {
			t.Fatalf("unexpected systemctl actions during auto-restart: %v", ops)
		}
		if idx.Load() != 4 {
			t.Fatalf("expected 4 fresh reads, got %d", idx.Load())
		}
	})

	t.Run("start-limit-hit resets unit before starting", func(t *testing.T) {
		prevShow := showVPPUnitPropsFn
		prevStart := startVPPUnitFn
		prevReset := resetVPPUnitFn
		t.Cleanup(func() {
			showVPPUnitPropsFn = prevShow
			startVPPUnitFn = prevStart
			resetVPPUnitFn = prevReset
		})

		showVPPUnitPropsFn = func(context.Context, string, ...string) (systemdunit.Properties, error) {
			return systemdunit.ParseProperties([]byte("ActiveState=failed\nResult=start-limit-hit\nNRestarts=5\n")), nil
		}
		var ops []string
		resetVPPUnitFn = func(_ context.Context, unit string) error {
			ops = append(ops, "reset:"+unit)
			return nil
		}
		startVPPUnitFn = func(_ context.Context, unit string) error {
			ops = append(ops, "start:"+unit)
			return nil
		}

		m := newLifecycleTestManager(t, testRecoverySettings())
		m.unitName = "ze-vpp@26.50.32.service"
		m.unitTracker.observeConnected(systemdunit.ParseProperties([]byte("InvocationID=inv-1\nNRestarts=0\n")))

		started, err := m.prepareSystemdUnitForConnect(t.Context(), true, "inv-1")
		if err != nil {
			t.Fatalf("prepareSystemdUnitForConnect: %v", err)
		}
		if !started {
			t.Fatal("expected start after reset-failed")
		}
		wantOps := []string{"reset:ze-vpp@26.50.32.service", "start:ze-vpp@26.50.32.service"}
		if !slices.Equal(ops, wantOps) {
			t.Fatalf("ops = %v, want %v", ops, wantOps)
		}
	})
}

// VALIDATES: R-9, AC-15: Ze queries systemd properties afresh before every
// restart decision and never caches an earlier read across OS unit reloads.
// PREVENTS: acting on stale Restart= settings after systemctl daemon-reload.
func TestUnitIsReadBeforeEveryAction(t *testing.T) {
	prevShow := showVPPUnitPropsFn
	prevStart := startVPPUnitFn
	prevReset := resetVPPUnitFn
	prevPoll := unitPollInterval
	t.Cleanup(func() {
		showVPPUnitPropsFn = prevShow
		startVPPUnitFn = prevStart
		resetVPPUnitFn = prevReset
		unitPollInterval = prevPoll
	})
	unitPollInterval = time.Millisecond

	var mu sync.Mutex
	var unitResponses []string
	var showCalls int
	showVPPUnitPropsFn = func(context.Context, string, ...string) (systemdunit.Properties, error) {
		mu.Lock()
		defer mu.Unlock()
		showCalls++
		if len(unitResponses) == 0 {
			return systemdunit.Properties{}, errors.New("unexpected query")
		}
		resp := unitResponses[0]
		if len(unitResponses) > 1 {
			unitResponses = unitResponses[1:]
		}
		return systemdunit.ParseProperties([]byte(resp)), nil
	}

	var starts []string
	startVPPUnitFn = func(_ context.Context, unit string) error {
		starts = append(starts, unit)
		return nil
	}
	resetVPPUnitFn = func(context.Context, string) error { return nil }

	m := newLifecycleTestManager(t, testRecoverySettings())
	m.unitName = "ze-vpp@26.50.32.service"

	// Loss 1: unit has Restart=always so systemd is in auto-restart -> waits, 0 starts.
	mu.Lock()
	unitResponses = []string{
		"ActiveState=activating\nSubState=auto-restart\nRestart=always\nInvocationID=inv-1\nNRestarts=1\n",
		"ActiveState=active\nSubState=running\nRestart=always\nInvocationID=inv-2\nNRestarts=1\n",
	}
	mu.Unlock()
	started1, err := m.prepareSystemdUnitForConnect(t.Context(), true, "inv-1")
	if err != nil || started1 || len(starts) != 0 {
		t.Fatalf("loss 1: started=%v err=%v starts=%v, want wait/connect only", started1, err, starts)
	}
	callsAfterLoss1 := showCalls

	// Unit reloaded to Restart=no; loss 2 sees ActiveState=inactive -> starts unit.
	mu.Lock()
	unitResponses = []string{
		"ActiveState=failed\nSubState=failed\nResult=signal\nRestart=no\nInvocationID=inv-2\nNRestarts=1\n",
	}
	mu.Unlock()
	started2, err := m.prepareSystemdUnitForConnect(t.Context(), true, "inv-2")
	if err != nil || !started2 {
		t.Fatalf("loss 2: started=%v err=%v, want systemctl start", started2, err)
	}
	if showCalls <= callsAfterLoss1 {
		t.Fatalf("loss 2 did not query unit afresh (calls before=%d after=%d)", callsAfterLoss1, showCalls)
	}
	if !slices.Equal(starts, []string{"ze-vpp@26.50.32.service"}) {
		t.Fatalf("starts = %v, want 1 start on loss 2", starts)
	}
}

// VALIDATES: D-6 (What counts as a restart): an NRestarts advance beyond what
// Ze accounted for is counted into crash-loop history without double counting
// Ze's own single restart or treating an omitted NRestarts property as zero.
// PREVENTS: systemd auto-restart loops bypassing crash-loop withdrawal.
func TestRestartCountIncludesUnitRestarts(t *testing.T) {
	now := time.Unix(20000, 0)
	window := 10 * time.Minute

	t.Run("missing or invalid NRestarts is ignored", func(t *testing.T) {
		tracker := newSystemdUnitTracker()
		rw := &restartWindow{}
		if added := tracker.syncUnseenRestarts(systemdunit.ParseProperties([]byte("ActiveState=active\n")), now, window, rw); added != 0 {
			t.Fatalf("added = %d, want 0", added)
		}
		if added := tracker.syncUnseenRestarts(systemdunit.ParseProperties([]byte("NRestarts=bad\n")), now, window, rw); added != 0 {
			t.Fatalf("added = %d, want 0 on parse error", added)
		}
		if rw.count(now, window) != 0 {
			t.Fatalf("count = %d, want 0", rw.count(now, window))
		}
	})

	t.Run("single restart not double-counted across beginRestartAttempt", func(t *testing.T) {
		tracker := newSystemdUnitTracker()
		rw := &restartWindow{}
		tracker.observeConnected(systemdunit.ParseProperties([]byte("InvocationID=inv-1\nNRestarts=0\n")))

		// Ze enters restartLoop for 1 restart and sees systemd NRestarts=1 for it.
		tracker.beginRestartAttempt()
		added := tracker.syncUnseenRestarts(systemdunit.ParseProperties([]byte("NRestarts=1\n")), now, window, rw)
		if added != 0 {
			t.Fatalf("added extra = %d, want 0 for single accounted restart", added)
		}
		rw.record(now, window) // restartLoop's own record call
		if got := rw.count(now, window); got != 1 {
			t.Fatalf("restart count = %d, want 1", got)
		}
	})

	t.Run("tight systemd loop jumping NRestarts feeds crash-loop withdrawal", func(t *testing.T) {
		prevShow := showVPPUnitPropsFn
		t.Cleanup(func() { showVPPUnitPropsFn = prevShow })
		showVPPUnitPropsFn = func(context.Context, string, ...string) (systemdunit.Properties, error) {
			return systemdunit.ParseProperties([]byte("NRestarts=3\n")), nil
		}

		evs := captureVPPEvents(t)
		s := RecoverySettings{AliveTime: 2, VerifyTime: 1, Deadline: 60, LongReadTime: 10, CrashLoop: CrashLoopSettings{Count: 3, Window: 600}}
		m := newLifecycleTestManager(t, s)
		m.unitName = "ze-vpp@26.50.32.service"
		m.unitTracker.observeConnected(systemdunit.ParseProperties([]byte("InvocationID=inv-1\nNRestarts=0\n")))
		clock := newFakeLifecycleClock(time.Unix(30000, 0))

		lossCh := make(chan error, 1)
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
					if starts.Add(1) == 1 {
						lease, _ := newSignalTestLease(t, 8201)
						m.emitEvent(readyEvent)
						m.ready = true
						m.notifyStartup(nil)
						return &activeVPPInstance{lease: lease, exited: make(chan error, 1), lossCh: lossCh}, nil
					}
					return nil, errors.New("start failed after NRestarts loop")
				},
				reconnectSameProcess: func(context.Context, *ProcessLease) (*ProcessLease, *runtimeStats, <-chan error, error) {
					return nil, nil, nil, errors.New("dead")
				},
				killPeer:           m.killActiveVPPPeer,
				waitPeerExit:       waitActiveVPPExit,
				closeTransportOnly: func(active *activeVPPInstance) { m.closeTransportKeepLease(active) },
				cleanupActive:      m.stopAndCleanupActive,
				checkRecoveryEnd:   func(context.Context, *activeVPPInstance) (bool, string) { return false, "" },
				syncSystemdNRestarts: func(now time.Time, window time.Duration, restarts *restartWindow) {
					m.syncSystemdUnitRestarts(now, window, restarts)
				},
			})
		}()

		waitUntilCondition(t, func() bool {
			return slices.Contains(eventNames(evs()), vppevents.EventConnected)
		})
		lossCh <- &connectionLossError{cause: vppevents.LossCauseAliveTest, err: context.DeadlineExceeded}

		waitUntilCondition(t, func() bool {
			return slices.Contains(eventNames(evs()), vppevents.EventWithdrawn)
		})
		cancel()
		if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
			t.Fatalf("unexpected lifecycle error: %v", err)
		}

		var withdrawn *vppevents.WithdrawnPayload
		for _, ev := range evs() {
			if ev.Name == vppevents.EventWithdrawn {
				var p vppevents.WithdrawnPayload
				if strings.Contains(ev.Payload, `"crash-loop"`) {
					p.Reason = vppevents.WithdrawReasonCrashLoop
					withdrawn = &p
				}
			}
		}
		if withdrawn == nil {
			t.Fatalf("expected crash-loop withdrawal from NRestarts jump, got %v", evs())
		}
		if got := m.history.restarts.count(clock.Now(), 600*time.Second); got < 3 {
			t.Fatalf("restarts in window = %d, want >= 3", got)
		}
	})
}

// VALIDATES: B-10, AC-45: upgrade restart from ze-vpp@<other>.service executes
// strict stop-before-start, polling until BOTH retained pidfd exit proof and
// unit ActiveState inactive/failed hold (with SIGKILL fallback on stop error).
// PREVENTS: starting ze-vpp@<release>.service while ExecStopPost still releases cards.
func TestStopOtherReleaseUnitWaitsForExitAndUnitInactive(t *testing.T) {
	prevShow := showVPPUnitPropsFn
	prevStop := stopVPPUnitFn
	prevPoll := unitPollInterval
	t.Cleanup(func() {
		showVPPUnitPropsFn = prevShow
		stopVPPUnitFn = prevStop
		unitPollInterval = prevPoll
	})
	unitPollInterval = time.Millisecond

	t.Run("waits for both pidfd exit proof and unit inactive", func(t *testing.T) {
		lease, desc := newSignalTestLease(t, 8301)
		var pollCount atomic.Int32
		var stopCalled atomic.Int32

		stopVPPUnitFn = func(_ context.Context, unit string) error {
			if unit != "ze-vpp@26.50.31.service" {
				t.Fatalf("stop unit = %q, want ze-vpp@26.50.31.service", unit)
			}
			stopCalled.Add(1)
			return nil
		}
		showVPPUnitPropsFn = func(context.Context, string, ...string) (systemdunit.Properties, error) {
			n := pollCount.Add(1)
			switch n {
			case 1:
				// Initial pre-stop read: still active.
				return systemdunit.ParseProperties([]byte("ActiveState=active\nSubState=running\n")), nil
			case 2:
				// First post-stop poll: pidfd exited, but unit still running ExecStopPost (deactivating).
				desc.markDead()
				return systemdunit.ParseProperties([]byte("ActiveState=deactivating\n")), nil
			default:
				return systemdunit.ParseProperties([]byte("ActiveState=inactive\n")), nil
			}
		}

		m := newLifecycleTestManager(t, testRecoverySettings())
		res, err := m.stopOtherReleaseUnitProcess(t.Context(), "ze-vpp@26.50.31.service", lease)
		if err != nil {
			t.Fatalf("stopOtherReleaseUnitProcess: %v", err)
		}
		if !res.terminated {
			t.Fatal("expected terminated=true")
		}
		if stopCalled.Load() != 1 {
			t.Fatalf("stopCalled = %d, want 1", stopCalled.Load())
		}
		if pollCount.Load() < 3 {
			t.Fatalf("pollCount = %d, want >= 3 so deactivating waited for inactive", pollCount.Load())
		}
	})

	t.Run("falls back to pidfd SIGKILL when systemctl stop fails", func(t *testing.T) {
		lease, desc := newSignalTestLease(t, 8302)
		stopVPPUnitFn = func(context.Context, string) error {
			return errors.New("stop refused")
		}
		showVPPUnitPropsFn = func(context.Context, string, ...string) (systemdunit.Properties, error) {
			if desc.kills.Load() > 0 {
				return systemdunit.ParseProperties([]byte("ActiveState=failed\nResult=signal\n")), nil
			}
			return systemdunit.ParseProperties([]byte("ActiveState=active\n")), nil
		}

		m := newLifecycleTestManager(t, testRecoverySettings())
		res, err := m.stopOtherReleaseUnitProcess(t.Context(), "ze-vpp@26.50.31.service", lease)
		if err != nil {
			t.Fatalf("stopOtherReleaseUnitProcess fallback: %v", err)
		}
		if !res.terminated || desc.kills.Load() != 1 {
			t.Fatalf("terminated=%v kills=%d, want (true, 1)", res.terminated, desc.kills.Load())
		}
	})
}

// VALIDATES: AC-25, C-4: stopping Ze under the systemd start method leaves
// ze-vpp@<release>.service running with zero stop/kill calls and unchanged InvocationID.
// PREVENTS: Ze shutdown dropping data-plane forwarding on unit hosts.
func TestSystemdStopLeavesUnitRunningWithUnchangedInvocationID(t *testing.T) {
	prevStop := stopVPPUnitFn
	t.Cleanup(func() { stopVPPUnitFn = prevStop })

	var unitStops atomic.Int32
	stopVPPUnitFn = func(context.Context, string) error {
		unitStops.Add(1)
		return nil
	}

	const bootInvocationID = "deadbeefcafebabe0123456789abcdef"
	currentInvocationID := bootInvocationID

	evs := captureVPPEvents(t)
	m := newLifecycleTestManager(t, testRecoverySettings())
	m.unitName = "ze-vpp@26.50.32.service"
	lease, desc := newSignalTestLease(t, 8401)
	m.unitTracker.observeConnected(systemdunit.ParseProperties([]byte("InvocationID=" + bootInvocationID + "\nNRestarts=0\n")))

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- m.runLifecycleWithOps(ctx, filepath.Join(m.confDir, "startup.conf"), lifecycleOps{
			now: time.Now,
			startVPP: func(_ context.Context, _ string, readyEvent string) (*activeVPPInstance, error) {
				m.emitEvent(readyEvent)
				m.ready = true
				m.notifyStartup(nil)
				return &activeVPPInstance{lease: lease, exited: make(chan error, 1), lossCh: make(chan error, 1)}, nil
			},
			cleanupActive:    m.stopAndCleanupActive,
			checkRecoveryEnd: func(context.Context, *activeVPPInstance) (bool, string) { return false, "" },
		})
	}()

	waitUntilCondition(t, func() bool {
		return slices.Contains(eventNames(evs()), vppevents.EventConnected)
	})

	cancel()
	if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("clean systemd shutdown returned unexpected error: %v", err)
	}
	if unitStops.Load() != 0 {
		t.Fatalf("systemctl stop called %d times on clean Ze shutdown, want 0", unitStops.Load())
	}
	if desc.kills.Load() != 0 {
		t.Fatalf("pidfd SIGKILL called %d times on clean Ze shutdown, want 0", desc.kills.Load())
	}
	if currentInvocationID != bootInvocationID || m.unitTracker.previousInvocationID() != bootInvocationID {
		t.Fatalf("InvocationID changed from %q to %q", bootInvocationID, m.unitTracker.previousInvocationID())
	}
}
