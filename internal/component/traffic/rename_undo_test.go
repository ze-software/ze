// Design: docs/architecture/traffic/fw-7-traffic-vpp.md -- undoing a failed commit
// Related: register.go -- runEngine, which leaves the undo to the rollback
// Related: leave_test.go -- kernelLike
// Related: reapply_test.go -- holdingBackend and the commit helpers

package traffic

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// selectingKernel is kernelLike for config names that select their device, as an
// interface with an os-name does. It remembers the name each device was programmed
// for, and an Apply that succeeds releases the device a name left.
type selectingKernel struct {
	*kernelLike
	namesMu sync.Mutex
	device  map[string]string // config name -> kernel device
	holder  map[string]string // kernel device -> config name
}

// point makes name select device, as the interface component publishes it.
func (k *selectingKernel) point(name, device string) {
	k.namesMu.Lock()
	defer k.namesMu.Unlock()
	k.device[name] = device
}

func (k *selectingKernel) Apply(ctx context.Context, desired map[string]InterfaceQoS) error {
	k.namesMu.Lock()
	defer k.namesMu.Unlock()
	for _, name := range slices.Sorted(maps.Keys(desired)) {
		device := k.device[name]
		if err := k.kernelLike.Apply(ctx, map[string]InterfaceQoS{device: desired[name]}); err != nil {
			return err
		}
		k.holder[device] = name
	}
	return k.release(ctx, func(name, device string) bool {
		_, applied := desired[name]
		return applied && k.device[name] != device
	})
}

func (k *selectingKernel) RestoreOriginal(ctx context.Context, name string) error {
	k.namesMu.Lock()
	defer k.namesMu.Unlock()
	return k.release(ctx, func(holder, _ string) bool { return holder == name })
}

func (k *selectingKernel) release(ctx context.Context, left func(name, device string) bool) error {
	var errs []error
	for _, device := range slices.Sorted(maps.Keys(k.holder)) {
		if !left(k.holder[device], device) {
			continue
		}
		errs = append(errs, k.kernelLike.RestoreOriginal(ctx, device))
		delete(k.holder, device)
	}
	return errors.Join(errs...)
}

func registerSelectingKernel(t *testing.T) *selectingKernel {
	t.Helper()
	k := &selectingKernel{
		kernelLike: &kernelLike{shaped: map[string]uint64{}, refuses: map[string]bool{}, stuck: map[string]bool{}, gone: map[string]bool{}},
		device:     map[string]string{},
		holder:     map[string]string{},
	}
	if err := RegisterBackend(leaveKernelBackend, func() (Backend, error) { return k, nil }); err != nil {
		t.Fatalf("register backend: %v", err)
	}
	return k
}

// VALIDATES: a commit that changes the os-name of a shaped interface, and that the
// kernel refuses part way, changes nothing more until the rollback. The rollback
// runs after the interface component put the earlier name back, and leaves the
// first device with its limits and the other one as it was.
// PREVENTS: an undo made while the refused name is published, which shapes the
// device of the refused commit and releases the one that ran before.
func TestTrafficFailedCommitThatMovesAnEntryIsUndoneOnItsFirstDevice(t *testing.T) {
	t.Cleanup(ResetBackendsForTest())
	kernel := registerSelectingKernel(t)
	kernel.point("wan", "eth0")
	kernel.point("wlan", "eth9")

	driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: shapedSections("wan", "10mbit")},
		func(ctx context.Context, bridge *rpc.DirectBridge) {
			kernel.point("wan", "eth1")
			kernel.refuse("eth9")
			failed := commitTraffic(ctx, t, bridge, shapedSections("wan", "20mbit", "wlan", "1mbit"))
			if !strings.Contains(failed, errLeaveRefused.Error()) {
				t.Fatalf("apply answered %q, want the kernel's error", failed)
			}
			kernel.mustShape(t, map[string]uint64{"eth0": 10_000_000, "eth1": 20_000_000})

			kernel.point("wan", "eth0")
			rollbackTraffic(ctx, t, bridge)
			kernel.mustShape(t, map[string]uint64{"eth0": 10_000_000})
		})
}

// VALIDATES: a commit that moved an entry to another device, and that a later part
// of the transaction refused, is rolled back to the first device.
// PREVENTS: a device that stays shaped by a commit another plugin refused.
func TestTrafficRollbackOfAnEntryThatMovedShapesItsFirstDevice(t *testing.T) {
	t.Cleanup(ResetBackendsForTest())
	kernel := registerSelectingKernel(t)
	kernel.point("wan", "eth0")

	driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: shapedSections("wan", "10mbit")},
		func(ctx context.Context, bridge *rpc.DirectBridge) {
			kernel.point("wan", "eth1")
			if failed := commitTraffic(ctx, t, bridge, shapedSections("wan", "20mbit")); failed != "" {
				t.Fatalf("apply: %s", failed)
			}
			kernel.mustShape(t, map[string]uint64{"eth1": 20_000_000})

			kernel.point("wan", "eth0")
			rollbackTraffic(ctx, t, bridge)
			kernel.mustShape(t, map[string]uint64{"eth0": 10_000_000})
		})
}

// VALIDATES: the commit after a refused first one uses the backend that is loaded.
// PREVENTS: a second instance of a backend that reads the state the first one
// stored, before the Close of the first one removes it.
func TestTrafficRefusedFirstCommitDoesNotLoadItsBackendTwice(t *testing.T) {
	t.Cleanup(ResetBackendsForTest())
	made := registerHolding(t, reapplyBackendA, errReapplyDataplane)

	driveTrafficLifecycle(t, &rpc.ConfigureInput{}, func(ctx context.Context, bridge *rpc.DirectBridge) {
		if failed := commitTraffic(ctx, t, bridge, reapplySections(reapplyBackendA, "eth0")); failed == "" {
			t.Fatal("the first apply succeeded, want the dataplane's error")
		}
		first := made.latest(t)
		first.setFail(nil)
		if failed := commitTraffic(ctx, t, bridge, reapplySections(reapplyBackendA, "eth0")); failed != "" {
			t.Fatalf("the second apply: %s", failed)
		}
		if made.latest(t) != first {
			t.Error("the second commit loaded the backend again")
		}
		assertTrafficBackend(t, made, "eth0")
	})
}
