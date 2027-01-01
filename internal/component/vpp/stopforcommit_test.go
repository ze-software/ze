// Design: docs/architecture/vpp-direct-start.md -- a commit that needs another VPP stops the one in the systemd unit.
package vpp

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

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
func (h *unitHost) manage(ctx context.Context, settings *VPPSettings, _ *startupRequirements, _ bool, ready chan<- error) error {
	h.mu.Lock()
	if _, ok := h.running[commitTestUnit]; !ok {
		h.running[commitTestUnit] = settings.Memory.MainHeap
	}
	refused := h.running[commitTestUnit] == "refused"
	h.mu.Unlock()
	if refused {
		err := errors.New("VPP did not accept its heap")
		ready <- err
		return err
	}
	ready <- nil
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

// VALIDATES: the stop and the next start of the daemon leave the VPP of the unit
// running, also when the configuration changed in between.
// PREVENTS: traffic that stops because Ze restarts.
func TestDaemonRestartKeepsTheVPPInItsUnit(t *testing.T) {
	host := newUnitHost(t)
	lc := startedUnitLifecycle(t, host, "1G")
	host.stopError = errors.New("nobody may stop this VPP")
	if err := lc.Stop(); err != nil {
		t.Fatal(err)
	}
	startedUnitLifecycle(t, host, "2G")
	if got := host.heap(commitTestUnit); got != "1G" {
		t.Errorf("the VPP that forwards was replaced: its heap is %q", got)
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
	connector.conn = &identityWitnessedConnection{connectorConnection: &recordingConnection{}, peer: peer}
	connector.connected, connector.generation = true, 1
	setActiveConnector(connector)
	cgroup := peerCgroupFn
	peerCgroupFn = func(*processWitness) (string, error) { return "/system.slice/" + commitTestOldUnit, nil }
	t.Cleanup(func() {
		setActiveConnector(nil)
		peerCgroupFn = cgroup
	})
	if err := prepareVPPStopForCommit()(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := host.heap(commitTestOldUnit); got != "" {
		t.Errorf("the VPP in %s still runs", commitTestOldUnit)
	}
}
