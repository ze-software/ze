// Design: docs/architecture/traffic/fw-7-traffic-vpp.md -- undoing a failed commit, and leaving a backend
// Related: leave.go -- the helpers these tests drive through the engine
// Related: reapply_test.go -- holdingBackend and the commit helpers

package traffic

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const leaveKernelBackend = "test-leave-kernel"

var (
	errLeaveRefused = errors.New("the test kernel refuses the interface")
	errLeaveGone    = errors.New("the test kernel has no such device")
)

// kernelLike is a dataplane as the kernel backend drives it: Apply programs the
// interfaces it is given one by one in name order, stops at the first one that
// is refused, and leaves every other interface as it is.
type kernelLike struct {
	mu      sync.Mutex
	shaped  map[string]uint64 // interface -> root rate in bit/s
	refuses map[string]bool
	stuck   map[string]bool // interfaces RestoreOriginal and Close cannot restore
	gone    map[string]bool // devices that do not exist, which hold no shaping
	applied bool            // an Apply succeeded
}

func (b *kernelLike) Apply(_ context.Context, desired map[string]InterfaceQoS) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, name := range slices.Sorted(maps.Keys(desired)) {
		if b.gone[name] {
			return fmt.Errorf("interface %q: %w", name, errLeaveGone)
		}
		if b.refuses[name] {
			return fmt.Errorf("interface %q: %w", name, errLeaveRefused)
		}
		b.shaped[name] = desired[name].Qdisc.RateBps
	}
	b.applied = true
	return nil
}

func (b *kernelLike) RestoreOriginal(_ context.Context, name string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.stuck[name] {
		return fmt.Errorf("restore %q: %w", name, errLeaveRefused)
	}
	delete(b.shaped, name)
	return nil
}

func (*kernelLike) ListQdiscs(string) (InterfaceQoS, error) { return InterfaceQoS{}, nil }

func (b *kernelLike) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(b.shaped)) {
		if b.stuck[name] {
			errs = append(errs, &ShapedInterfaceError{Device: name, Fix: "remove what is left on " + name, Cause: errLeaveRefused})
			continue
		}
		delete(b.shaped, name)
	}
	return errors.Join(errs...)
}

// remove deletes a device, and the kernel drops its shaping with it.
func (b *kernelLike) remove(name string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.gone[name] = true
	delete(b.shaped, name)
}

// stick sets the interfaces that cannot be restored from now on.
func (b *kernelLike) stick(names ...string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	clear(b.stuck)
	for _, name := range names {
		b.stuck[name] = true
	}
}

// refuse sets the interfaces the kernel refuses from now on.
func (b *kernelLike) refuse(names ...string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	clear(b.refuses)
	for _, name := range names {
		b.refuses[name] = true
	}
}

func (b *kernelLike) mustShape(t *testing.T, want map[string]uint64) {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	if !maps.Equal(b.shaped, want) {
		t.Errorf("the kernel shapes %v, want %v", b.shaped, want)
	}
}

func registerKernelLike(t *testing.T) *kernelLike {
	t.Helper()
	b := &kernelLike{shaped: map[string]uint64{}, refuses: map[string]bool{}, stuck: map[string]bool{}, gone: map[string]bool{}}
	if err := RegisterBackend(leaveKernelBackend, func() (Backend, error) { return b, nil }); err != nil {
		t.Fatalf("register backend: %v", err)
	}
	return b
}

// shapedSections is a config with one TBF root for each interface, given as
// pairs of a name and a rate.
func shapedSections(pairs ...string) []rpc.ConfigSection {
	var ifaces []string
	for pair := range slices.Chunk(pairs, 2) {
		ifaces = append(ifaces, `"`+pair[0]+`":{"qdisc":{"type":"tbf","rate":"`+pair[1]+`"}}`)
	}
	return []rpc.ConfigSection{{
		Root: configRootTraffic,
		Data: `{"traffic":{"control":{"backend":"` + leaveKernelBackend + `","interface":{` + strings.Join(ifaces, ",") + `}}}}`,
	}}
}

func leftBehindReported() bool {
	return slices.ContainsFunc(report.Errors(0), func(issue report.Issue) bool {
		return issue.Source == trafficReportSource && issue.Code == codeDoctorTrafficLeftBehind
	})
}

// VALIDATES: a commit the kernel refuses part way leaves the previous config
// running: the changed rate is back, the removed interface is shaped again, and
// an interface the commit added is released.
// PREVENTS: a refused commit whose rate stays in force, and a removed interface
// that is not shaped although the running config shapes it.
func TestTrafficFailedKernelApplyPutsThePreviousConfigBack(t *testing.T) {
	t.Cleanup(ResetBackendsForTest())
	b := registerKernelLike(t)
	before := map[string]uint64{"eth0": 10_000_000, "eth3": 5_000_000}

	driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: shapedSections("eth0", "10mbit", "eth3", "5mbit")},
		func(ctx context.Context, bridge *rpc.DirectBridge) {
			b.mustShape(t, before)
			b.refuse("eth2")
			failed := commitTraffic(ctx, t, bridge, shapedSections("eth0", "20mbit", "eth1", "1mbit", "eth2", "1mbit"))
			if !strings.Contains(failed, errLeaveRefused.Error()) {
				t.Fatalf("apply answered %q, want the kernel's error", failed)
			}
			if strings.Contains(failed, sdk.ErrRunningConfigLost.Error()) {
				t.Errorf("apply answered %q, and the rollback puts the running config back", failed)
			}
			rollbackTraffic(ctx, t, bridge)
			b.mustShape(t, before)
		})
}

// VALIDATES: when the previous config cannot be put back, the rollback fails with
// the kernel's error, and the previous config stays the one a later commit undoes to.
// PREVENTS: a half-applied kernel that the transaction takes for repaired.
func TestTrafficFailedKernelApplyThatCannotBeUndoneFailsTheRollback(t *testing.T) {
	t.Cleanup(ResetBackendsForTest())
	b := registerKernelLike(t)

	driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: shapedSections("eth0", "10mbit")},
		func(ctx context.Context, bridge *rpc.DirectBridge) {
			b.refuse("eth0")
			for range 2 {
				failed := commitTraffic(ctx, t, bridge, shapedSections("eth0", "20mbit"))
				if !strings.Contains(failed, errLeaveRefused.Error()) {
					t.Fatalf("apply answered %q, want the kernel's error", failed)
				}
				if undone := tryRollback(ctx, t, bridge); !strings.Contains(undone, errLeaveRefused.Error()) {
					t.Fatalf("rollback answered %q, want the kernel's error", undone)
				}
			}
			if failed := commitTraffic(ctx, t, bridge, shapedSections("eth1", "1mbit")); failed != "" {
				t.Fatalf("apply: %s", failed)
			}
			b.refuse()
			rollbackTraffic(ctx, t, bridge)
			b.mustShape(t, map[string]uint64{"eth0": 10_000_000})
		})
}

// VALIDATES: the rollback of a commit the kernel accepted releases the interfaces
// only that commit had.
// PREVENTS: an interface that stays shaped by a commit another plugin refused.
func TestTrafficRollbackReleasesTheInterfacesTheCommitAdded(t *testing.T) {
	t.Cleanup(ResetBackendsForTest())
	b := registerKernelLike(t)

	driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: shapedSections("eth0", "10mbit")},
		func(ctx context.Context, bridge *rpc.DirectBridge) {
			if failed := commitTraffic(ctx, t, bridge, shapedSections("eth0", "20mbit", "eth1", "1mbit")); failed != "" {
				t.Fatalf("apply: %s", failed)
			}
			rollbackTraffic(ctx, t, bridge)
			b.mustShape(t, map[string]uint64{"eth0": 10_000_000})
		})
}

// VALIDATES: an interface that cannot be released does not keep the previous
// config from being applied.
func TestPutBackAppliesThePreviousConfigAlthoughAReleaseFails(t *testing.T) {
	b := &kernelLike{shaped: map[string]uint64{"eth0": 2, "eth1": 2}, stuck: map[string]bool{"eth1": true}}
	previous := map[string]InterfaceQoS{"eth0": {Qdisc: Qdisc{RateBps: 1}}}
	err := putBack(t.Context(), b, map[string]InterfaceQoS{"eth0": {}, "eth1": {}}, previous)
	if !errors.Is(err, errLeaveRefused) {
		t.Errorf("putBack = %v, want the error of the release", err)
	}
	b.mustShape(t, map[string]uint64{"eth0": 1, "eth1": 2})
}

// VALIDATES: a failed Apply that the backend undid itself is not undone again.
// PREVENTS: a second apply that fails and turns a config in force into a lost one.
func TestTrafficFailedApplyIsNotUndoneTwice(t *testing.T) {
	t.Cleanup(ResetBackendsForTest())
	made := registerHolding(t, reapplyBackendA, nil)

	driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: reapplySections(reapplyBackendA, "eth0")},
		func(ctx context.Context, bridge *rpc.DirectBridge) {
			b := made.latest(t)
			calls := 0
			b.setOnApply(func(context.Context) { calls++ })
			b.setFail(errReapplyDataplane)
			failed := commitTraffic(ctx, t, bridge, reapplySections(reapplyBackendA, "eth1"))
			if !strings.Contains(failed, errReapplyDataplane.Error()) {
				t.Fatalf("apply answered %q, want the backend's error", failed)
			}
			if strings.Contains(failed, sdk.ErrRunningConfigLost.Error()) {
				t.Errorf("apply answered %q for a config the backend put back", failed)
			}
			if calls != 1 {
				t.Errorf("the backend was asked to apply %d times, want 1", calls)
			}
		})
}

// VALIDATES: a commit that leaves a backend empties it before it is closed, when
// the block is changed to another backend and when it is deleted.
// PREVENTS: policers that keep limiting traffic after the operator removed them.
func TestTrafficLeavingABackendEmptiesIt(t *testing.T) {
	for name, sections := range map[string][]rpc.ConfigSection{
		"another backend is chosen": reapplySections(reapplyBackendB, "eth1"),
		"the block is deleted":      nil,
	} {
		t.Run(name, func(t *testing.T) {
			if sections == nil && defaultBackendName == "" {
				t.Skip("this platform has no default backend, so a deleted block leaves none")
			}
			t.Cleanup(ResetBackendsForTest())
			made := registerHolding(t, reapplyBackendA, nil)
			registerHolding(t, reapplyBackendB, nil)
			if defaultBackendName != "" {
				registerHolding(t, defaultBackendName, nil)
			}

			driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: reapplySections(reapplyBackendA, "eth0")},
				func(ctx context.Context, bridge *rpc.DirectBridge) {
					left := made.latest(t)
					if failed := commitTraffic(ctx, t, bridge, sections); failed != "" {
						t.Fatalf("apply: %s", failed)
					}
					if got := left.holds(); got != "" {
						t.Errorf("the backend that was left still holds %q, want nothing", got)
					}
					if !left.isClosed() {
						t.Error("the backend that was left is not closed")
					}
				})
		})
	}
}

// VALIDATES: a dataplane that does not answer is left, and the operator is told
// under doctor-traffic-left-behind.
// PREVENTS: a dead VPP that keeps the operator from leaving backend vpp, and one
// that still polices with nothing said.
func TestTrafficLeavingAnUnreachableBackendSucceedsAndSaysSo(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	t.Cleanup(ResetBackendsForTest())
	madeA := registerHolding(t, reapplyBackendA, nil)
	madeB := registerHolding(t, reapplyBackendB, nil)

	driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: reapplySections(reapplyBackendA, "eth0")},
		func(ctx context.Context, bridge *rpc.DirectBridge) {
			madeA.latest(t).setFail(DataplaneUnreachable(errReapplyDataplane))
			if failed := commitTraffic(ctx, t, bridge, reapplySections(reapplyBackendB, "eth1")); failed != "" {
				t.Fatalf("apply: %s", failed)
			}
			assertTrafficBackend(t, madeB, "eth1")
			if !leftBehindReported() {
				t.Errorf("no %s error after the dataplane was left with its traffic control", codeDoctorTrafficLeftBehind)
			}
		})
}

// VALIDATES: a dataplane that answers and refuses to let go fails the commit, and
// its backend stays the loaded one.
// PREVENTS: a commit that reports success while the old limits stay in force.
func TestTrafficBackendThatRefusesToBeEmptiedFailsTheCommit(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	t.Cleanup(ResetBackendsForTest())
	madeA := registerHolding(t, reapplyBackendA, nil)
	registerHolding(t, reapplyBackendB, nil)

	driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: reapplySections(reapplyBackendA, "eth0")},
		func(ctx context.Context, bridge *rpc.DirectBridge) {
			madeA.latest(t).setFail(errReapplyDataplane)
			failed := commitTraffic(ctx, t, bridge, reapplySections(reapplyBackendB, "eth1"))
			if !strings.Contains(failed, errReapplyDataplane.Error()) {
				t.Fatalf("apply answered %q, want the dataplane's error", failed)
			}
			assertTrafficBackend(t, madeA, "eth0")
			if leftBehindReported() {
				t.Errorf("%s is reported for a backend that is still in use", codeDoctorTrafficLeftBehind)
			}
		})
}

// VALIDATES: when the new backend cannot be loaded after the old one was emptied,
// the old one gets the previous config back.
// PREVENTS: a refused commit that leaves the running backend with nothing.
func TestTrafficFailedLoadAfterEmptyingPutsTheConfigBack(t *testing.T) {
	t.Cleanup(ResetBackendsForTest())
	madeA := registerHolding(t, reapplyBackendA, nil)
	errLoad := errors.New("the test backend does not load")
	if err := RegisterBackend(reapplyBackendB, func() (Backend, error) { return nil, errLoad }); err != nil {
		t.Fatalf("register backend: %v", err)
	}

	driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: reapplySections(reapplyBackendA, "eth0")},
		func(ctx context.Context, bridge *rpc.DirectBridge) {
			b := madeA.latest(t)
			failed := commitTraffic(ctx, t, bridge, reapplySections(reapplyBackendB, "eth1"))
			if !strings.Contains(failed, errLoad.Error()) {
				t.Fatalf("apply answered %q, want the load error", failed)
			}
			rollbackTraffic(ctx, t, bridge)
			assertTrafficBackend(t, madeA, "eth0")
			if got := b.applies(); got != 3 {
				t.Errorf("the backend was applied %d times, want 3: the start, the emptying and the previous config", got)
			}
		})
}

// VALIDATES: the mark of an unreachable dataplane keeps the message and the cause.
func TestDataplaneUnreachableKeepsItsCause(t *testing.T) {
	err := fmt.Errorf("apply: %w", DataplaneUnreachable(errReapplyDataplane))
	if !errors.Is(err, ErrDataplaneUnreachable) {
		t.Errorf("%v does not wrap ErrDataplaneUnreachable", err)
	}
	if !errors.Is(err, errReapplyDataplane) {
		t.Errorf("%v does not wrap its cause", err)
	}
	if want := "apply: " + errReapplyDataplane.Error(); err.Error() != want {
		t.Errorf("message = %q, want %q", err.Error(), want)
	}
}
