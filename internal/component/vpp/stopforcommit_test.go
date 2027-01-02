// Design: docs/architecture/vpp-direct-start.md -- a commit that needs another VPP stops the one in the systemd unit.
package vpp

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/systemdunit"
)

const (
	commitTestUnit    = "ze-vpp@26.53.41.service"
	commitTestOldUnit = "ze-vpp@26.53.40.service"
)

// unitHost is a host with systemd. Each running unit holds the heap setting that its
// VPP read when it started.
type unitHost struct {
	mu      sync.Mutex
	running map[string]string
	// stopping is how many more queries see a stopped unit still on its way out.
	stopping  int
	stopError error
}

func newUnitHost(t *testing.T) *unitHost {
	t.Helper()
	host := &unitHost{running: map[string]string{}}
	show, stop, poll := showVPPUnitPropsFn, stopVPPUnitFn, unitPollInterval
	mode, name := forcedVPPSystemdModeFn, forcedVPPUnitNameFn
	t.Cleanup(func() {
		showVPPUnitPropsFn, stopVPPUnitFn, unitPollInterval = show, stop, poll
		forcedVPPSystemdModeFn, forcedVPPUnitNameFn = mode, name
	})
	unitPollInterval = time.Millisecond
	forcedVPPSystemdModeFn = func() string { return "on" }
	forcedVPPUnitNameFn = func() string { return commitTestUnit }
	showVPPUnitPropsFn = func(_ context.Context, unit string, _ ...string) (systemdunit.Properties, error) {
		return systemdunit.ParseProperties([]byte("ActiveState=" + host.state(unit) + "\n")), nil
	}
	stopVPPUnitFn = func(_ context.Context, unit string) error {
		host.mu.Lock()
		defer host.mu.Unlock()
		if host.stopError != nil {
			return host.stopError
		}
		delete(host.running, unit)
		return nil
	}
	return host
}

func (h *unitHost) state(unit string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.running[unit]; ok {
		return "active"
	}
	if h.stopping > 0 {
		h.stopping--
		return "deactivating"
	}
	return "inactive"
}

// heap answers the setting that the running VPP of unit read, or "" without one.
func (h *unitHost) heap(unit string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.running[unit]
}

// manage is the manager of a host with systemd: it adopts a VPP that runs, or starts
// one, and leaves it running when it ends. A heap of "refused" ends every start after
// VPP read it.
func (h *unitHost) manage(ctx context.Context, settings *VPPSettings, _ *startupRequirements, _ bool, ready chan<- startupSignal) error {
	h.mu.Lock()
	if _, ok := h.running[commitTestUnit]; !ok {
		h.running[commitTestUnit] = settings.Memory.MainHeap
	}
	refused := h.running[commitTestUnit] == "refused"
	h.mu.Unlock()
	if refused {
		err := errors.New("VPP did not accept its heap")
		ready <- startupFailed{err: err}
		return err
	}
	ready <- startupReady{}
	<-ctx.Done()
	return nil
}

func heapSettings(heap string) *VPPSettings {
	return &VPPSettings{Enabled: true, Memory: MemorySettings{MainHeap: heap}}
}

func startedUnitLifecycle(t *testing.T, host *unitHost, heap string) *vppLifecycle {
	t.Helper()
	setupTestRunDir(t, t.TempDir())
	lc := newVPPLifecycle(t.Context(), host.manage)
	lc.prepareStop = prepareVPPStopForCommit
	t.Cleanup(func() { _ = lc.Stop() })
	if err := errors.Join(lc.Install(heapSettings(heap)), lc.Start()); err != nil {
		t.Fatal(err)
	}
	return lc
}

// VALIDATES: under systemd a commit that changes what VPP reads at its start gives a
// VPP that read the new settings, also when the unit needs time to end. One that
// changes a timer of Ze keeps VPP. One that disables VPP ends it, and only then drops
// what Ze stored about its start.
// PREVENTS: a commit that succeeds while VPP goes on with the settings before it.
func TestCommitStopsTheVPPInItsUnit(t *testing.T) {
	host := newUnitHost(t)
	lc := startedUnitLifecycle(t, host, "1G")

	timer := heapSettings("1G")
	timer.Recovery.AliveTime = 20
	host.stopError = errors.New("this commit needs no stop")
	if err := lc.Install(timer); err != nil {
		t.Fatalf("a commit of a timer: %v", err)
	}
	host.stopError = nil

	host.stopping = 3
	if err := lc.Install(heapSettings("2G")); err != nil {
		t.Fatal(err)
	}
	if got := host.heap(commitTestUnit); got != "2G" {
		t.Errorf("the running VPP read the heap %q, want 2G", got)
	}

	files := vppStartFiles{dir: vppRunDir()}
	if err := files.writeCheck(startCheck{PidfdInode: checkTestInode, Verdict: startVerdictUsable}); err != nil {
		t.Fatal(err)
	}
	disabled := heapSettings("2G")
	disabled.Enabled = false
	host.stopError = errors.New("polkit says no")
	if err := lc.Install(disabled); err == nil {
		t.Error("a commit that could not stop VPP succeeded")
	}
	if got := host.heap(commitTestUnit); got != "2G" {
		t.Errorf("after the refused commit VPP has the heap %q, want 2G", got)
	}
	if _, err := files.readCheck(checkTestInode); err != nil {
		t.Errorf("the record of a VPP that still runs is gone: %v", err)
	}

	host.stopError = nil
	if err := lc.Install(disabled); err != nil {
		t.Fatal(err)
	}
	if got := host.heap(commitTestUnit); got != "" {
		t.Errorf("VPP is disabled and runs with the heap %q", got)
	}
	if _, err := files.readCheck(checkTestInode); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the record of the ended VPP is still there: %v", err)
	}
}

// VALIDATES: a commit whose VPP is refused gives back a VPP that read the settings of
// before, and not the one that read the refused ones.
// PREVENTS: a restoration that adopts the candidate's VPP.
func TestRefusedCommitRestoresTheVPPOfBefore(t *testing.T) {
	host := newUnitHost(t)
	lc := startedUnitLifecycle(t, host, "1G")
	if err := lc.Install(heapSettings("refused")); err == nil {
		t.Fatal("the refused settings were committed")
	}
	if got := host.heap(commitTestUnit); got != "1G" {
		t.Errorf("the running VPP read the heap %q, want 1G", got)
	}
}

// VALIDATES: a planned restart of ze leaves the VPP of the unit running, also when the
// configuration changed in between.
// PREVENTS: traffic that stops because Ze restarts.
func TestDaemonRestartKeepsTheVPPInItsUnit(t *testing.T) {
	host := newUnitHost(t)
	lc := startedUnitLifecycle(t, host, "1G")
	lc.endLeftVPP = endVPPLeftByManager(func() bool { return true })
	host.stopError = errors.New("nobody may stop this VPP")
	if err := lc.Stop(); err != nil {
		t.Fatal(err)
	}
	startedUnitLifecycle(t, host, "2G")
	if got := host.heap(commitTestUnit); got != "1G" {
		t.Errorf("the VPP that forwards was replaced: its heap is %q", got)
	}
}

// VALIDATES: a stop of ze ends its VPP in the systemd unit, also when the unit needs time
// to end, and says so when systemd refuses.
// PREVENTS: a VPP that forwards although nobody controls it, with the rules of IPsec gone.
func TestStopOfZeEndsTheVPPInItsUnit(t *testing.T) {
	host := newUnitHost(t)
	ctx, cancel := context.WithCancel(t.Context())
	setupTestRunDir(t, t.TempDir())
	lc := newVPPLifecycle(ctx, host.manage)
	lc.endLeftVPP = endVPPLeftByManager(func() bool { return false })
	if err := errors.Join(lc.Install(heapSettings("1G")), lc.Start()); err != nil {
		t.Fatal(err)
	}
	cancel() // The signal that stops ze comes before the stop of the plugin.
	host.stopError = errors.New("polkit says no")
	refusal, ok := errors.AsType[*opererr.Error](lc.Stop())
	if !ok {
		t.Fatal("a stop that left VPP running says nothing")
	}
	if want := "Ze cannot stop the VPP in " + commitTestUnit; refusal.Problem() != want || refusal.Why() != vppStopsWithZe {
		t.Errorf("the stop answers %q and %q", refusal.Problem(), refusal.Why())
	}
	host.stopError, host.stopping = nil, 3
	if err := lc.Stop(); err != nil {
		t.Fatal(err)
	}
	if got := host.heap(commitTestUnit); got != "" {
		t.Errorf("ze stopped, and VPP runs on with the heap %q", got)
	}
}

// VALIDATES: a stop of ze ends its VPP where it runs: in the unit of the release before
// after an upgrade, and by its process when no unit holds it.
// PREVENTS: a stop that ends an empty unit while VPP runs on elsewhere.
func TestStopOfZeEndsTheVPPOutsideTheUnitOfItsRelease(t *testing.T) {
	for name, tc := range map[string]struct {
		cgroup  string
		signals int32
	}{
		"unit of the release before": {cgroup: "/system.slice/" + commitTestOldUnit},
		"no unit":                    {cgroup: "/user.slice/user-1000.slice/session-1.scope", signals: 1},
	} {
		t.Run(name, func(t *testing.T) {
			host := newUnitHost(t)
			setupTestRunDir(t, t.TempDir())
			old := outsideUnitVPP(t)
			peerCgroupFn = func(*processWitness) (string, error) { return tc.cgroup, nil }
			if tc.signals == 0 {
				host.running[commitTestOldUnit] = "1G"
			}
			if err := endVPPLeftByManager(func() bool { return false })(t.Context()); err != nil {
				t.Fatal(err)
			}
			if got := host.heap(commitTestOldUnit); got != "" {
				t.Errorf("the VPP in %s still runs", commitTestOldUnit)
			}
			if got := old.kills.Load(); got != tc.signals {
				t.Errorf("that VPP got %d signals, want %d", got, tc.signals)
			}
		})
	}
}

// VALIDATES: ze comes up when its first start of VPP fails at boot, whatever the reason, and
// the manager goes on trying. A commit that corrects the cause gives a running VPP. The
// same failure in a commit still refuses that commit.
// PREVENTS: a router without SSH, whose service restarts for ever because VPP does not start.
func TestBootGoesOnWhenVPPDoesNotStart(t *testing.T) {
	setupTestRunDir(t, t.TempDir())
	ended := make(chan string, 4)
	lc := newVPPLifecycle(t.Context(), func(ctx context.Context, settings *VPPSettings, _ *startupRequirements, _ bool, ready chan<- startupSignal) error {
		if settings.Memory.MainHeap == "refused" {
			ready <- startupRetrying{err: errors.New("the process of VPP ended before it answered")}
		} else {
			ready <- startupReady{}
		}
		<-ctx.Done()
		ended <- settings.Memory.MainHeap
		return nil
	})
	t.Cleanup(func() { _ = lc.Stop() })
	if err := errors.Join(lc.Install(heapSettings("refused")), lc.Start()); err != nil {
		t.Fatalf("ze does not come up: %v", err)
	}
	select {
	case heap := <-ended:
		t.Fatalf("the manager of %q ended, so nobody tries VPP again", heap)
	default:
	}
	if err := lc.Install(heapSettings("1G")); err != nil {
		t.Fatalf("the commit that corrects the cause: %v", err)
	}
	if got := <-ended; got != "refused" {
		t.Errorf("the commit ended the manager of %q, want the one that failed", got)
	}
	if err := lc.Install(heapSettings("refused")); err == nil {
		t.Error("a commit whose VPP does not start succeeded")
	}
}

// VALIDATES: a VPP that an upgrade kept in the unit of the release before is stopped
// there, and not looked for in the unit of this release.
// PREVENTS: a commit that stops an empty unit, and a VPP with old settings that stays.
func TestCommitStopsTheVPPOfTheReleaseBefore(t *testing.T) {
	host := newUnitHost(t)
	host.running[commitTestOldUnit] = "1G"
	peer, _ := newPeerTestWitness(t, checkTestInode)
	connector := NewConnector("unused")
	if err := peer.bind(connector.Identity(), 1, processObservers.peerSlots); err != nil {
		t.Fatal(err)
	}
	connector.conn = &identityWitnessedConnection{connectorConnection: &recordingConnection{}, peer: peer}
	connector.connected, connector.generation = true, 1
	setActiveConnector(connector)
	cgroup := peerCgroupFn
	peerCgroupFn = func(*processWitness) (string, error) { return "/system.slice/" + commitTestOldUnit, nil }
	t.Cleanup(func() {
		setActiveConnector(nil)
		peerCgroupFn = cgroup
	})
	stop, err := prepareVPPStopForCommit()
	if err != nil {
		t.Fatal(err)
	}
	if err := stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := host.heap(commitTestOldUnit); got != "" {
		t.Errorf("the VPP in %s still runs", commitTestOldUnit)
	}
}

// outsideUnitVPP is Ze's VPP in the login session of a person. Only the start record
// leads to it, as when the connection is lost at the moment of a commit.
func outsideUnitVPP(t *testing.T) *signalTestDescriptor {
	t.Helper()
	old := &signalTestDescriptor{identity: processIdentity{device: 1, inode: checkTestInode}}
	record := StartRecord{PID: oldVPPPID, PidfdInode: checkTestInode}
	if err := writeStartRecordAtomic(vppStartFiles{dir: vppRunDir()}.path(vppStartRecordFile), record); err != nil {
		t.Fatal(err)
	}
	open, cgroup := openProcessFn, peerCgroupFn
	t.Cleanup(func() { openProcessFn, peerCgroupFn = open, cgroup })
	openProcessFn = func(int) (*processWitness, error) {
		if old.isDead() {
			return nil, errProcessEnded
		}
		return newProcessWitness(old)
	}
	peerCgroupFn = func(*processWitness) (string, error) { return "/user.slice/user-1000.slice/session-1.scope", nil }
	return old
}

// VALIDATES: AC-27: while Ze's VPP runs outside every ze-vpp@ unit, a commit that needs
// another VPP and one that disables VPP are refused with the text of the spec's example
// 14, in the check and in the commit. The manager, that VPP and its settings stay. A
// commit of a timer passes, and after the printed command the first commit does too.
// PREVENTS: a commit that succeeds beside a VPP with the settings before it, and an
// outage for a commit that is refused.
func TestCommitIsRefusedBesideAVPPOutsideItsUnit(t *testing.T) {
	host := newUnitHost(t)
	lc := startedUnitLifecycle(t, host, "1G")
	old := outsideUnitVPP(t)
	manager := lc.active
	disabled := heapSettings("1G")
	disabled.Enabled = false
	for name, settings := range map[string]*VPPSettings{"another heap": heapSettings("2G"), "disabled": disabled} {
		for step, ask := range map[string]func(*VPPSettings) error{"check": lc.CheckStop, "commit": lc.Install} {
			refusal, ok := errors.AsType[*opererr.Error](ask(settings))
			if !ok {
				t.Fatalf("%s: the %s was not refused", name, step)
			}
			got := [3]string{refusal.Problem(), refusal.Why(), refusal.Fix()}
			want := [3]string{
				"VPP cannot take this commit: it runs outside " + commitTestUnit,
				"VPP reads these settings only when it starts, and Ze does not end a VPP that no unit holds (process 4711). " +
					"Nothing was changed. Run the command, which stops the traffic until VPP is back, and commit again",
				"sudo kill 4711 && tail --pid=4711 -f /dev/null && sudo systemctl start " + commitTestUnit,
			}
			if got != want {
				t.Errorf("%s: the %s answers\n%q\nwant\n%q", name, step, got, want)
			}
		}
	}
	if lc.active != manager {
		t.Error("the refused commit replaced the manager")
	}
	select {
	case <-manager.done:
		t.Error("the refused commit ended the manager")
	default:
	}
	if old.kills.Load() != 0 {
		t.Error("the refused commit signaled that VPP")
	}
	timer := heapSettings("1G")
	timer.Recovery.AliveTime = 20
	if err := errors.Join(lc.CheckStop(timer), lc.Install(timer)); err != nil {
		t.Errorf("a commit of a timer: %v", err)
	}

	old.markDead()
	if err := lc.Install(heapSettings("2G")); err != nil {
		t.Fatalf("after the printed command: %v", err)
	}
	if got := host.heap(commitTestUnit); got != "2G" {
		t.Errorf("the running VPP read the heap %q, want 2G", got)
	}
}

// VALIDATES: a VPP that ends just before a commit does not hide the next one, which the
// manager starts in the unit with the settings before the commit.
// PREVENTS: a commit that succeeds while VPP goes on with the settings before it.
func TestCommitStopsTheVPPThatFollowsACrash(t *testing.T) {
	host := newUnitHost(t)
	peer, descriptor := newPeerTestWitness(t, checkTestInode)
	descriptor.dead = true
	connector := NewConnector("unused")
	if err := peer.bind(connector.Identity(), 1, processObservers.peerSlots); err != nil {
		t.Fatal(err)
	}
	connector.conn = &identityWitnessedConnection{connectorConnection: &recordingConnection{}, peer: peer}
	connector.connected, connector.generation = true, 1
	setActiveConnector(connector)
	cgroup := peerCgroupFn
	peerCgroupFn = func(*processWitness) (string, error) { return "", errors.New("no such process") }
	t.Cleanup(func() {
		setActiveConnector(nil)
		peerCgroupFn = cgroup
	})
	stop, err := prepareVPPStopForCommit()
	if err != nil {
		t.Fatal(err)
	}
	host.running[commitTestUnit] = "1G" // The manager started it again.
	if err := stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := host.heap(commitTestUnit); got != "" {
		t.Errorf("the VPP with the heap %s still runs", got)
	}
}

type releasingWitnessedConnection struct {
	*recordingConnection
	peer *processWitness
}

func (c *releasingWitnessedConnection) processPeer() *processWitness { return c.peer }

func (c *releasingWitnessedConnection) Disconnect() {
	c.recordingConnection.Disconnect()
	_ = c.peer.release()
}

// VALIDATES: 6c: runningVPP retains a ProcessLease under connector.mu so the
// returned peer witness stays valid across concurrent connector.Close() until
// the caller invokes release().
// PREVENTS: closing the witness pidfd under prepareVPPStopForCommit or endVPPOfUnit.
func TestRunningVPPPeerRemainsValidAcrossConnectorClose(t *testing.T) {
	descriptor := &peerTestDescriptor{identity: processIdentity{device: 1, inode: checkTestInode}}
	peer, err := newProcessWitness(descriptor)
	if err != nil {
		t.Fatal(err)
	}
	connector := NewConnector("unused")
	if err := peer.bind(connector.Identity(), 1, processObservers.peerSlots); err != nil {
		t.Fatal(err)
	}
	connector.conn = &releasingWitnessedConnection{recordingConnection: &recordingConnection{}, peer: peer}
	connector.connected, connector.generation = true, 1
	setActiveConnector(connector)
	t.Cleanup(func() { setActiveConnector(nil) })

	process, _, release, err := runningVPP()
	if err != nil || process == nil {
		t.Fatalf("runningVPP() = (%v, %v), want live peer witness", process, err)
	}

	connector.Close()

	descriptor.mu.Lock()
	closesBefore := descriptor.closes
	descriptor.mu.Unlock()
	if closesBefore != 0 {
		t.Fatalf("descriptor closed %d times while runningVPP lease still held", closesBefore)
	}
	if err := process.alive(); err != nil {
		t.Fatalf("process.alive() after connector.Close() = %v, want nil", err)
	}

	release()

	descriptor.mu.Lock()
	closesAfter := descriptor.closes
	descriptor.mu.Unlock()
	if closesAfter != 1 {
		t.Fatalf("descriptor closes after release() = %d, want 1", closesAfter)
	}
	if _, err := process.exit(); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("process.exit() after release() = %v, want io.ErrClosedPipe", err)
	}
}

// VALIDATES: 6e: on a systemd host, endVPPOfUnit does not SIGKILL an outside-unit
// VPP whose start-record ManifestSHA256 belongs to another Ze release; it leaves
// it alone with a doctor-vpp-not-ours warning and still stops own unit.
// PREVENTS: killing another Ze release's outside-unit VPP on stop.
func TestStopOfZeLeavesOutsideUnitOtherReleaseVPPAlone(t *testing.T) {
	host := newUnitHost(t)
	setupTestRunDir(t, t.TempDir())
	t.Cleanup(clearUnitIdentityReports)
	clearUnitIdentityReports()

	old := outsideUnitVPP(t)
	record := StartRecord{
		PID:            oldVPPPID,
		PidfdInode:     checkTestInode,
		ManifestSHA256: strings.Repeat("b", 64),
	}
	if err := writeStartRecordAtomic(vppStartFiles{dir: vppRunDir()}.path(vppStartRecordFile), record); err != nil {
		t.Fatal(err)
	}
	prevExpected := expectedManifestSHA256Fn
	expectedManifestSHA256Fn = func() (string, error) { return strings.Repeat("a", 64), nil }
	t.Cleanup(func() { expectedManifestSHA256Fn = prevExpected })

	host.running[commitTestUnit] = "1G"

	if err := endVPPLeftByManager(func() bool { return false })(t.Context()); err != nil {
		t.Fatalf("endVPPLeftByManager: %v", err)
	}
	if got := old.kills.Load(); got != 0 {
		t.Errorf("outside-unit other-release VPP received %d signals, want 0", got)
	}
	if !hasWarningWithCode(doctorVPPNotOursCode) {
		t.Errorf("missing %s warning for outside-unit other-release VPP", doctorVPPNotOursCode)
	}
	if got := host.heap(commitTestUnit); got != "" {
		t.Errorf("own unit %s still runs with heap %q", commitTestUnit, got)
	}
}
