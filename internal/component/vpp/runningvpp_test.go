// Design: docs/architecture/vpp-direct-start.md -- a ze that comes back to the VPP of an earlier one.
package vpp

import (
	"context"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/memclnt"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
)

const oldVPPPID = 4711

var (
	oldVPPDigest = strings.Repeat("a", 64)
	// errStartAsked is what the host answers in these tests when Ze starts a VPP.
	errStartAsked = errors.New("a start was asked for")
)

// oldVPPRig is a manager, and the VPP that an earlier ze left running. Linux, the API
// socket and the start of a new VPP are stand-ins. The decisions are the real ones.
type oldVPPRig struct {
	m     *VPPManager
	files vppStartFiles
	old   *signalTestDescriptor
	// process is what Ze holds of that VPP, and old itself unless a test replaces it.
	process processDescriptor
	api     *startupLiveVPP
	// apiAnswer replaces the answer to a question about messages.
	apiAnswer func() error
	// silentUntil is when that VPP begins to answer on its socket.
	silentUntil time.Time

	mu    sync.Mutex
	asked []string // The commands that VPP got.

	starts atomic.Int32
	// beside counts the starts that came while the old VPP still ran.
	beside atomic.Int32
}

// newOldVPPRig gives a host without systemd. That VPP answers, was checked, and was given
// every plugin of the settings.
func newOldVPPRig(t *testing.T, features ...startupFeature) *oldVPPRig {
	t.Helper()
	m := newLifecycleTestManager(t, testRecoverySettings())
	m.settings.startup = features
	rig := &oldVPPRig{m: m, files: vppStartFiles{dir: m.confDir}, api: &startupLiveVPP{},
		old: &signalTestDescriptor{identity: processIdentity{device: 1, inode: checkTestInode}}}
	rig.process = rig.old
	m.linkHold = NewLinkHold()
	m.manifestSHA256, m.startFiles = oldVPPDigest, &rig.files
	m.startsFromMemory = func() error {
		rig.starts.Add(1)
		if !rig.old.isDead() {
			rig.beside.Add(1)
		}
		return errStartAsked
	}
	rig.record(t, oldVPPDigest)
	rig.give(t)
	if err := rig.files.writeCheck(startCheck{PidfdInode: checkTestInode, Verdict: startVerdictUsable}); err != nil {
		t.Fatal(err)
	}
	// The statistics client waits 3 seconds for a path that is not there, and gives up at
	// once on a file that is no socket. VPP is used without statistics then.
	if err := os.WriteFile(m.settings.Stats.SocketPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	open, connect, mode, poll := openProcessFn, connectVPPOnceFn, forcedVPPSystemdModeFn, vppStartPollInterval
	t.Cleanup(func() {
		openProcessFn, connectVPPOnceFn, forcedVPPSystemdModeFn, vppStartPollInterval = open, connect, mode, poll
		forgetVPPStart(rig.files)
	})
	vppStartPollInterval = 10 * time.Millisecond
	forcedVPPSystemdModeFn = func() string { return "off" }
	openProcessFn = rig.openProcess
	connectVPPOnceFn = rig.connect
	return rig
}

func (r *oldVPPRig) record(t *testing.T, digest string) {
	t.Helper()
	record := StartRecord{PID: oldVPPPID, PidfdInode: checkTestInode, ManifestSHA256: digest}
	if err := writeStartRecordAtomic(r.files.path(vppStartRecordFile), record); err != nil {
		t.Fatal(err)
	}
}

// give stores that VPP was given the plugins of the settings without those of lacks.
func (r *oldVPPRig) give(t *testing.T, lacks ...string) {
	t.Helper()
	choice, err := startupChoiceOf(r.m.settings)
	if err != nil {
		t.Fatal(err)
	}
	given := slices.DeleteFunc(choice.plugins, func(plugin string) bool { return slices.Contains(lacks, plugin) })
	stored := startModules{PidfdInode: checkTestInode, Modules: vppModules{Plugins: given}}
	if err := writeStartFile(r.files.path(vppStartModulesFile), stored); err != nil {
		t.Fatal(err)
	}
}

func (r *oldVPPRig) openProcess(pid int) (*processWitness, error) {
	if pid != oldVPPPID {
		return nil, errProcessEnded
	}
	if r.old.isDead() {
		return nil, errProcessEnded
	}
	return newProcessWitness(r.process)
}

// connect gives each connection a process witness of its own, as the kernel does.
func (r *oldVPPRig) connect(context.Context, string) (connectorConnection, error) {
	if r.old.isDead() {
		return nil, os.ErrNotExist
	}
	if time.Now().Before(r.silentUntil) {
		return nil, os.ErrNotExist
	}
	peer, err := newProcessWitness(r.process)
	if err != nil {
		return nil, err
	}
	return &oldVPPConnection{recordingConnection: &recordingConnection{open: r.stream}, rig: r, peer: peer}, nil
}

func (r *oldVPPRig) stream(ctx context.Context) (api.Stream, error) {
	if r.old.isDead() {
		return nil, io.EOF
	}
	stream := &startupCLITestStream{ctx: ctx}
	stream.receive = func() (api.Message, error) {
		request, ok := stream.request.(*startupCLIRequest)
		if !ok {
			return &memclnt.ControlPingReply{}, nil
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		r.asked = append(r.asked, request.Cmd)
		return &startupCLIReply{}, nil
	}
	return stream, nil
}

func (r *oldVPPRig) commands() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.asked)
}

// start is one start of VPP by the manager. What was taken into use is given up at the
// end of the test.
func (r *oldVPPRig) start(t *testing.T) (*activeVPPInstance, error) {
	t.Helper()
	active, err := r.m.startVPPInstance(t.Context(), "", vppevents.EventConnected)
	t.Cleanup(func() {
		if active != nil {
			_ = r.m.stopAndCleanupActive(context.Background(), active)
		}
		r.m.connector.Close()
		r.m.linkHold.OnConnected(nil)
	})
	return active, err
}

// run drives the whole lifecycle of a manager that finds the old VPP. end stops it as a
// normal stop of ze does.
func (r *oldVPPRig) run(t *testing.T) (end func() error) {
	t.Helper()
	ops := r.m.defaultLifecycleOps()
	ops.checkRecoveryEnd = func(context.Context, *activeVPPInstance) (bool, string) { return false, "" }
	ops.checkPresence = nil
	ctx, cancel := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	go func() { ended <- r.m.runLifecycleWithOps(ctx, "", ops) }()
	stop := sync.OnceValue(func() error {
		cancel()
		err := <-ended
		r.m.linkHold.OnConnected(nil)
		return err
	})
	t.Cleanup(func() { _ = stop() })
	return stop
}

// requireStartAfterTheEnd checks that exactly one VPP was started, after the old one.
func (r *oldVPPRig) requireStartAfterTheEnd(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, errStartAsked) {
		t.Errorf("the start answers %v, want the start of a new VPP", err)
	}
	if got := r.starts.Load(); got != 1 {
		t.Errorf("Ze started %d VPPs, want 1", got)
	}
	if r.beside.Load() != 0 {
		t.Error("Ze started a VPP beside the one that still ran")
	}
}

// requireUntouched checks that the old VPP runs and that no other one was started.
func (r *oldVPPRig) requireUntouched(t *testing.T) {
	t.Helper()
	if got := r.old.kills.Load(); got != 0 {
		t.Errorf("Ze signaled the VPP that runs %d times", got)
	}
	if r.old.isDead() {
		t.Error("the VPP that ran has ended")
	}
	if got := r.starts.Load(); got != 0 {
		t.Errorf("Ze started %d VPPs beside the one that runs", got)
	}
}

type oldVPPConnection struct {
	*recordingConnection
	rig  *oldVPPRig
	peer *processWitness
	once sync.Once
}

func (c *oldVPPConnection) processPeer() *processWitness { return c.peer }

func (c *oldVPPConnection) Disconnect() { c.once.Do(func() { _ = c.peer.release() }) }

func (c *oldVPPConnection) NewAPIChannel() (api.Channel, error) {
	return oldVPPChannel{vpp: c.rig.api, rig: c.rig}, nil
}

type oldVPPChannel struct {
	startupLiveChannel
	rig *oldVPPRig
}

func (c oldVPPChannel) CheckCompatiblity(messages ...api.Message) error {
	if c.rig.apiAnswer != nil {
		return c.rig.apiAnswer()
	}
	return c.startupLiveChannel.CheckCompatiblity(messages...)
}

// stubbornDescriptor is a process that takes the signal and does not end.
type stubbornDescriptor struct{ *signalTestDescriptor }

func (d stubbornDescriptor) Kill() error {
	d.kills.Add(1)
	return nil
}

// unitDescriptor is the VPP of a unit, which systemd sees end later than the kernel.
type unitDescriptor struct {
	*signalTestDescriptor
	host *unitHost
	unit string
}

func (d unitDescriptor) Kill() error {
	d.host.mu.Lock()
	delete(d.host.running, d.unit)
	d.host.stopping = 3
	d.host.mu.Unlock()
	return d.signalTestDescriptor.Kill()
}

// holdInUnit puts the old VPP into unit, and gives the manager a host with systemd. An
// empty unit leaves that VPP outside every ze-vpp@ unit.
func (r *oldVPPRig) holdInUnit(t *testing.T, unit string) *unitHost {
	t.Helper()
	host := newUnitHost(t)
	cgroup := "/user.slice/user-1000.slice/session-1.scope"
	if unit != "" {
		host.running[unit] = "old"
		cgroup = "/system.slice/" + unit
		r.process = unitDescriptor{signalTestDescriptor: r.old, host: host, unit: unit}
	}
	realCgroup, stop := peerCgroupFn, stopVPPUnitFn
	t.Cleanup(func() { peerCgroupFn, stopVPPUnitFn = realCgroup, stop })
	peerCgroupFn = func(*processWitness) (string, error) { return cgroup, nil }
	stopVPPUnitFn = func(ctx context.Context, stopped string) error {
		if err := stop(ctx, stopped); err != nil {
			return err
		}
		if stopped == unit {
			r.old.markDead()
		}
		return nil
	}
	r.m.unitName = commitTestUnit
	return host
}

// VALIDATES: AC-9, AC-26: without systemd a ze that comes back uses the VPP that an
// earlier ze started: the same process, whose check is not run again. A normal stop of ze
// then ends it through its pidfd.
// PREVENTS: an outage because ze was killed, and a VPP that outlives a normal stop.
func TestOwnerlessVPPIsAdopted(t *testing.T) {
	events := captureVPPEvents(t)
	rig := newOldVPPRig(t)
	if err := os.WriteFile(rig.m.settings.APISocket, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	end := rig.run(t)
	waitUntilCondition(t, func() bool { return slices.Contains(eventNames(events()), vppevents.EventConnected) })
	rig.requireUntouched(t)
	if got := rig.commands(); len(got) != 0 {
		t.Errorf("a checked VPP was asked %q", got)
	}
	if err := end(); err != nil {
		t.Errorf("the stop of ze answers %v", err)
	}
	if got := rig.old.kills.Load(); got != 1 {
		t.Errorf("a normal stop of ze signaled its VPP %d times, want once", got)
	}
}

// VALIDATES: AC-22: without systemd, a ze that comes back and finds neither the list nor the
// result of the check uses that VPP all the same. It asks that VPP nothing, and stores and
// reports "not checked".
// PREVENTS: the VPP of an earlier ze that is ended as one that Ze started just now.
func TestOwnerlessVPPWithoutListIsKept(t *testing.T) {
	rig := newOldVPPRig(t)
	if err := rig.files.remove(vppStartModulesFile, vppStartCheckFile); err != nil {
		t.Fatal(err)
	}
	active, err := rig.start(t)
	if err != nil || active == nil || !active.adopted {
		t.Fatalf("the start gives %+v and %v, want that the running VPP is adopted", active, err)
	}
	rig.requireUntouched(t)
	if got := rig.commands(); len(got) != 0 {
		t.Errorf("that VPP was asked %q", got)
	}
	check, err := rig.files.readCheck(checkTestInode)
	if err != nil || check.Verdict != startVerdictNotChecked {
		t.Errorf("start-check holds %+v and %v, want %s", check, err, startVerdictNotChecked)
	}
	requireNotCheckedReport(t, zeRestartFix)
}

// startFailureReport answers the report of a start that failed under doctor-vpp-process.
func startFailureReport() (report.Issue, bool) {
	warnings := report.Warnings()
	for i := range warnings {
		if warnings[i].Code == codeDoctorVPPProcess && warnings[i].Subject == startCheckSubject {
			return warnings[i], true
		}
	}
	return report.Issue{}, false
}

// requireUnrecordedReport waits until Ze reports that it cannot read the record of its own
// VPP, with fix. That VPP runs on, and is never called somebody else's.
func (r *oldVPPRig) requireUnrecordedReport(t *testing.T, fix string) {
	t.Helper()
	waitUntilCondition(t, func() bool { _, found := startFailureReport(); return found })
	got, _ := startFailureReport()
	if want := "VPP is not used: Ze cannot read the start record of its own VPP (process 4711)"; !strings.HasPrefix(got.Message, want) {
		t.Errorf("the report says %q\nwant %q", got.Message, want)
	}
	if got.Fix != fix {
		t.Errorf("the fix is %q, want %q", got.Fix, fix)
	}
	if hasWarningWithCode(doctorVPPNotOursCode) {
		t.Errorf("Ze reports its own VPP under %s", doctorVPPNotOursCode)
	}
	r.requireUntouched(t)
}

// VALIDATES: AC-26: a VPP that holds the start lock and answers is Ze's own, also when its
// start record is damaged or gone. Ze says so, with the command that gives a new record, at
// its first look and at the one after a loss. It neither uses nor ends that VPP. One that
// does not hold the lock is still not Ze's.
// PREVENTS: the report that somebody else's VPP has the socket, with the advice to stop it.
func TestVPPWithoutAReadableRecordIsStillOurs(t *testing.T) {
	damage := func(t *testing.T, rig *oldVPPRig) {
		t.Helper()
		t.Cleanup(clearUnitIdentityReports)
		clearUnitIdentityReports()
		clearStartRefusalReports()
		rig.holdLock(t)
		if err := os.WriteFile(rig.files.path(vppStartRecordFile), []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(rig.m.settings.APISocket, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("at the first look", func(t *testing.T) {
		rig := newOldVPPRig(t)
		damage(t, rig)
		rig.run(t)
		rig.requireUnrecordedReport(t, zeRestartFix)
	})
	t.Run("without a record", func(t *testing.T) {
		rig := newOldVPPRig(t)
		damage(t, rig)
		rig.forgetRecord(t)
		rig.run(t)
		rig.requireUnrecordedReport(t, zeRestartFix)
	})
	t.Run("after a loss", func(t *testing.T) {
		rig := newOldVPPRig(t)
		damage(t, rig)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		ended := make(chan error, 1)
		go func() {
			var withdrawn bool
			var reason string
			var next time.Time
			_, err := rig.m.restartLoop(ctx, "", rig.m.defaultLifecycleOps(), timingFromRecovery(rig.m.settings.Recovery),
				&lifecycleHistory{}, &withdrawn, &reason, &next, time.Time{}, logger(),
				func(LifecycleState, ...any) {}, func(time.Time) {})
			ended <- err
		}()
		rig.requireUnrecordedReport(t, zeRestartFix)
		cancel()
		if err := <-ended; !errors.Is(err, context.Canceled) {
			t.Errorf("the restart loop ends with %v", err)
		}
	})
	for name, tc := range map[string]struct{ unit, fix string }{
		"in its unit":        {unit: commitTestUnit, fix: "sudo systemctl restart " + commitTestUnit},
		"outside every unit": {fix: "sudo kill 4711 && tail --pid=4711 -f /dev/null && sudo systemctl start " + commitTestUnit},
	} {
		t.Run(name, func(t *testing.T) {
			rig := newOldVPPRig(t)
			damage(t, rig)
			rig.holdInUnit(t, tc.unit)
			_, err := rig.start(t)
			if refusal := refusalOf(t, err); refusal.Code != codeDoctorVPPProcess || refusal.Fix != tc.fix {
				t.Errorf("the start answers %s with the fix %q\nwant %s with %q", refusal.Code, refusal.Fix, codeDoctorVPPProcess, tc.fix)
			}
			rig.requireUntouched(t)
		})
	}
	t.Run("another process holds the lock", func(t *testing.T) {
		rig := newOldVPPRig(t)
		damage(t, rig)
		stranger, _ := newPeerTestWitness(t, checkTestInode+1)
		found, err := classifyPeerIdentity(stranger, rig.files.path(vppStartRecordFile), oldVPPDigest, "")
		if err == nil || found.verdict != peerIdentityNotOurs {
			t.Errorf("a stranger beside Ze's VPP gives the verdict %d and %v, want %d", found.verdict, err, peerIdentityNotOurs)
		}
	})
}

// VALIDATES: AC-26: an adopted VPP is no child of this ze, and Ze still learns of its
// end, reports the loss and starts VPP again after it.
// PREVENTS: a VPP that crashes and that nobody starts again.
func TestAdoptedVPPIsSupervisedWithoutSystemd(t *testing.T) {
	events := captureVPPEvents(t)
	rig := newOldVPPRig(t)
	end := rig.run(t)
	waitUntilCondition(t, func() bool { return slices.Contains(eventNames(events()), vppevents.EventConnected) })
	rig.old.markDead()
	deadline := time.Now().Add(20 * time.Second)
	for rig.starts.Load() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("Ze did not start VPP again after the adopted one ended")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if rig.beside.Load() != 0 {
		t.Error("Ze started a VPP beside the one that still ran")
	}
	if !slices.Contains(eventNames(events()), vppevents.EventLost) {
		t.Errorf("the events %q name no loss", eventNames(events()))
	}
	if got := rig.old.kills.Load(); got != 0 {
		t.Errorf("Ze signaled a process that had ended %d times", got)
	}
	_ = end()
}

// VALIDATES: AC-26: a commit that ends the last manager also ends a VPP of an earlier ze
// that no manager used, through the pidfd and with the proof of its end.
// PREVENTS: a commit that enables VPP beside one that still runs.
func TestCommitEndsTheRecordedVPPWithoutSystemd(t *testing.T) {
	rig := newOldVPPRig(t)
	setupTestRunDir(t, rig.files.dir)
	stop, err := prepareVPPStopForCommit()
	if err != nil {
		t.Fatal(err)
	}
	if err := stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := rig.old.kills.Load(); got != 1 {
		t.Errorf("that VPP got %d signals, want one", got)
	}
	if err := stop(t.Context()); err != nil {
		t.Errorf("with no VPP left the stop answers %v", err)
	}
}

// VALIDATES: AC-26: the start record finds a VPP of Ze that has no socket, as one that
// loads or hangs. A record whose process ended, or whose PID belongs to another process
// now, finds nobody, and that other process is never signaled.
// PREVENTS: a second VPP beside one that Ze did not see, and the end of a stranger.
func TestRecordedVPPIsFoundWithoutItsSocket(t *testing.T) {
	t.Run("runs", func(t *testing.T) {
		rig := newOldVPPRig(t)
		rig.record(t, strings.Repeat("b", 64)) // Of another release, so that it has to end.
		rig.silentUntil = time.Now().Add(time.Hour)
		_, err := rig.start(t)
		rig.requireStartAfterTheEnd(t, err)
		if got := rig.old.kills.Load(); got != 1 {
			t.Errorf("Ze signaled the recorded VPP %d times, want once", got)
		}
	})
	t.Run("ended", func(t *testing.T) {
		rig := newOldVPPRig(t)
		rig.old.markDead()
		_, err := rig.start(t)
		rig.requireStartAfterTheEnd(t, err)
	})
	t.Run("the PID of another process", func(t *testing.T) {
		rig := newOldVPPRig(t)
		stranger := &signalTestDescriptor{identity: processIdentity{device: 1, inode: checkTestInode + 1}}
		rig.process = stranger
		rig.silentUntil = time.Now().Add(time.Hour)
		if _, err := rig.start(t); !errors.Is(err, errStartAsked) {
			t.Errorf("the start answers %v, want the start of a new VPP", err)
		}
		if got := stranger.kills.Load(); got != 0 {
			t.Errorf("Ze signaled a process that is not its VPP %d times", got)
		}
	})
}

// VALIDATES: AC-26: a VPP of another release is ended once, and VPP is started after its
// end: through the pidfd without systemd, and through its own unit with systemd. With
// systemd, one that no ze-vpp@ unit holds is not proven to be Ze's, and stays.
// PREVENTS: two releases of VPP that run together, and the end of a VPP that is not Ze's.
func TestOwnerlessVPPOfAnotherReleaseIsReplacedOnce(t *testing.T) {
	other := strings.Repeat("b", 64)
	t.Run("without systemd", func(t *testing.T) {
		rig := newOldVPPRig(t)
		rig.record(t, other)
		if err := os.WriteFile(rig.m.settings.APISocket, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		rig.run(t)
		waitUntilCondition(t, func() bool { return rig.starts.Load() > 0 })
		if got := rig.old.kills.Load(); got != 1 {
			t.Errorf("Ze signaled the VPP of another release %d times, want once", got)
		}
		if rig.beside.Load() != 0 {
			t.Error("Ze started a VPP beside the one that still ran")
		}
	})
	t.Run("in its unit", func(t *testing.T) {
		rig := newOldVPPRig(t)
		rig.record(t, other)
		host := rig.holdInUnit(t, commitTestOldUnit)
		_, err := rig.start(t)
		rig.requireStartAfterTheEnd(t, err)
		if got := host.heap(commitTestOldUnit); got != "" {
			t.Errorf("%s still runs", commitTestOldUnit)
		}
	})
	t.Run("outside every unit", func(t *testing.T) {
		rig := newOldVPPRig(t)
		rig.record(t, other)
		rig.holdInUnit(t, "")
		_, err := rig.start(t)
		if refusal, ok := errors.AsType[*bundleRefusalError](err); !ok || refusal.Code != doctorVPPNotOursCode {
			t.Errorf("the start answers %v, want %s", err, doctorVPPNotOursCode)
		}
		rig.requireUntouched(t)
	})
}

// VALIDATES: AC-26: a VPP of this release that does not answer within alive-time and then
// verify-time is ended, and not before. One that answers just inside is used. With
// systemd Ze also waits until the unit reports its end.
// PREVENTS: the end of a VPP that is only slow, and a start during the card steps of the
// unit.
func TestSilentVPPIsEndedAfterTheLimits(t *testing.T) {
	const limits = 30 * time.Second // 10 and 20 seconds, of testRecoverySettings.
	t.Run("silent", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			rig := newOldVPPRig(t)
			rig.silentUntil = time.Now().Add(time.Hour)
			begun := time.Now()
			_, err := rig.start(t)
			rig.requireStartAfterTheEnd(t, err)
			if got := rig.old.kills.Load(); got != 1 {
				t.Errorf("Ze signaled the silent VPP %d times, want once", got)
			}
			if waited := time.Since(begun); waited < limits || waited > limits+time.Second {
				t.Errorf("Ze waited %s for an answer, want %s", waited, limits)
			}
		})
	})
	t.Run("just inside", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			rig := newOldVPPRig(t)
			rig.silentUntil = time.Now().Add(limits - time.Second)
			used, err := rig.m.settleOldVPP(t.Context())
			if err != nil || !used {
				t.Errorf("a VPP that answers inside the limits gives %v and %v", used, err)
			}
			rig.requireUntouched(t)
			rig.m.connector.Close()
		})
	})
	t.Run("in its unit", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			rig := newOldVPPRig(t)
			host := rig.holdInUnit(t, commitTestUnit)
			rig.silentUntil = time.Now().Add(time.Hour)
			used, err := rig.m.settleOldVPP(t.Context())
			if err != nil || used {
				t.Fatalf("a silent VPP gives %v and %v, want that VPP is started", used, err)
			}
			if got := host.state(commitTestUnit); got != "inactive" {
				t.Errorf("Ze goes on while the unit is %s", got)
			}
			if !rig.old.isDead() {
				t.Error("Ze goes on while that VPP runs")
			}
		})
	})
}

// VALIDATES: AC-26: the time for an old VPP is no part of the 45 seconds in which the new
// one gets ready. With limits above the 60 seconds that the start of the plugin waits for
// an old VPP, the plugin starts without VPP and its manager goes on.
// PREVENTS: a silent VPP that makes the start of the VPP plugin fail.
func TestOldVPPTakesNoTimeFromTheStart(t *testing.T) {
	const load = 40 * time.Second
	for name, tc := range map[string]struct {
		alive, verify uint16
		start         time.Duration // When the start of the plugin ends.
		ready         time.Duration // When VPP is ready.
	}{
		"default limits": {alive: 10, verify: 20, start: 30*time.Second + load, ready: 30*time.Second + load},
		"raised limits":  {alive: 50, verify: 50, start: 60 * time.Second, ready: 100*time.Second + load},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				rig := newOldVPPRig(t)
				rig.silentUntil = time.Now().Add(time.Hour)
				rig.m.settings.Recovery.AliveTime, rig.m.settings.Recovery.VerifyTime = tc.alive, tc.verify
				started := rig.m.startsFromMemory
				rig.m.startsFromMemory = func() error {
					time.Sleep(load)
					return started()
				}
				begun := time.Now()
				var ready atomic.Int64
				lifecycle := newVPPLifecycle(t.Context(), func(ctx context.Context, _ *VPPSettings, _ *startupRequirements, _ bool, receipt chan<- startupSignal) error {
					clock, ok := ctx.Value(startClockContextKey{}).(chan<- bool)
					if !ok {
						t.Error("the lifecycle gives its manager no clock")
					}
					rig.m.startClock = clock
					_, err := rig.m.startVPPInstance(ctx, "", vppevents.EventConnected)
					if !errors.Is(err, errStartAsked) {
						receipt <- startupFailed{err: err}
						return err
					}
					ready.Store(int64(time.Since(begun)))
					receipt <- startupReady{}
					<-ctx.Done()
					return nil
				})
				if err := errors.Join(lifecycle.Install(rig.m.settings), lifecycle.Start()); err != nil {
					t.Errorf("the start of the plugin failed: %v", err)
				}
				if took := time.Since(begun).Round(time.Second); took != tc.start {
					t.Errorf("the start of the plugin took %s, want %s", took, tc.start)
				}
				time.Sleep(tc.ready - tc.start + time.Second)
				if took := time.Duration(ready.Load()).Round(time.Second); took != tc.ready {
					t.Errorf("VPP was ready after %s, want %s", took, tc.ready)
				}
				if got := rig.old.kills.Load(); got != 1 {
					t.Errorf("the silent VPP got %d signals, want one", got)
				}
				if err := lifecycle.Stop(); err != nil {
					t.Error(err)
				}
			})
		})
	}
}

// VALIDATES: AC-27: the fix of doctor-vpp-outside-unit ends that VPP, waits for its end
// and then starts the unit. For a VPP in the unit of the release before it stops that
// unit first.
// PREVENTS: a command that leaves the old VPP running beside the new one.
func TestOutsideUnitFixEndsThatVPP(t *testing.T) {
	for cgroup, want := range map[string]string{
		"/user.slice/user-1000.slice/session-1.scope": "sudo kill 4711 && tail --pid=4711 -f /dev/null && sudo systemctl start " + commitTestUnit,
		"/system.slice/" + commitTestOldUnit:          "sudo systemctl stop " + commitTestOldUnit + " && sudo systemctl start " + commitTestUnit,
	} {
		found := peerIdentityClassification{verdict: peerIdentityOutsideUnit, pid: oldVPPPID, cgroup: cgroup}
		if _, fix, _ := formatOutsideUnitDiagnostic(found, commitTestUnit, "", nil); fix != want {
			t.Errorf("for %s the fix is\n%s\nwant\n%s", cgroup, fix, want)
		}
	}
}

// VALIDATES: 6d: oldVPP.cannotEnd handles nil and empty errors without panicking,
// renders *opererr.Error causes as a single line without embedded fix lines, and
// uses systemctl status <unit> when o.unit is non-empty vs sudo kill -KILL <pid>.
// PREVENTS: panic on empty reason, multiline opererr in Why, and wrong kill fix for systemd units.
func TestOldVPPCannotEndFormattingAndFix(t *testing.T) {
	const wantKillFix = "sudo kill -KILL 4711"
	t.Run("empty error without unit", func(t *testing.T) {
		old := oldVPP{record: StartRecord{PID: oldVPPPID}}
		err := old.cannotEnd(t.Context(), errors.New(""))
		refusal := refusalOf(t, err)
		if refusal.Why != "Ze starts no second VPP beside it, and goes on trying" {
			t.Errorf("Why = %q", refusal.Why)
		}
		if refusal.Fix != wantKillFix {
			t.Errorf("Fix = %q, want %s", refusal.Fix, wantKillFix)
		}
	})

	t.Run("nil cause without unit", func(t *testing.T) {
		old := oldVPP{record: StartRecord{PID: oldVPPPID}}
		err := old.cannotEnd(t.Context(), nil)
		refusal := refusalOf(t, err)
		if refusal.Fix != wantKillFix {
			t.Errorf("Fix = %q, want %s", refusal.Fix, wantKillFix)
		}
	})

	t.Run("opererr cause with systemd unit", func(t *testing.T) {
		old := oldVPP{
			record: StartRecord{PID: oldVPPPID},
			unit:   commitTestOldUnit,
		}
		cause := opererr.Wrap(
			errors.New("polkit denied\nunit still active"),
			"Ze cannot stop the VPP in "+commitTestOldUnit,
			vppReadsAtStart,
			"systemctl status "+commitTestOldUnit,
		)
		err := old.cannotEnd(t.Context(), cause)
		refusal := refusalOf(t, err)
		if strings.Contains(refusal.Why, "\n") {
			t.Errorf("Why contains newline: %q", refusal.Why)
		}
		if strings.Contains(refusal.Why, "fix:") {
			t.Errorf("Why embeds opererr fix line: %q", refusal.Why)
		}
		wantPrefix := "Ze cannot stop the VPP in " + commitTestOldUnit + ": polkit denied unit still active."
		if !strings.HasPrefix(refusal.Why, wantPrefix) {
			t.Errorf("Why = %q, want prefix %q", refusal.Why, wantPrefix)
		}
		if refusal.Fix != "systemctl status "+commitTestOldUnit {
			t.Errorf("Fix = %q, want systemctl status %s", refusal.Fix, commitTestOldUnit)
		}
	})
}
