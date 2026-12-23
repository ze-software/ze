// Design: docs/architecture/traffic/fw-7-traffic-vpp.md -- an interface that does not exist, and the bound of an apply
// Related: leave.go -- applyPresent, applyWithin and restoreLeftovers, which these tests drive
// Related: missing_undo_test.go -- missingKernel and wholeBackend
// Related: reapply_test.go -- the commit helpers

package traffic

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// useBackend makes b the backend that shapedSections selects.
func useBackend(t *testing.T, b Backend) {
	t.Helper()
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	t.Cleanup(ResetBackendsForTest())
	if err := RegisterBackend(leaveKernelBackend, func() (Backend, error) { return b, nil }); err != nil {
		t.Fatalf("register backend: %v", err)
	}
}

// VALIDATES: a start with an entry for a missing interface limits the others and
// reports that one. A commit that keeps the entry stays refused as a whole, and the
// one that deletes it clears the report.
// PREVENTS: one absent card that leaves every interface without limits.
func TestTrafficStartLimitsTheInterfacesThatExist(t *testing.T) {
	kernel := registerMissingKernel(t, "eth0", "eth1", "eth2")
	kernel.remove("eth1")

	driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: shapedSections("eth0", "10mbit", "eth1", "1mbit", "eth2", "5mbit")},
		func(ctx context.Context, bridge *rpc.DirectBridge) {
			running := map[string]uint64{"eth0": 10_000_000, "eth2": 5_000_000}
			kernel.mustShape(t, running)
			mustReportMissing(t, "eth1")

			failed := commitTraffic(ctx, t, bridge, shapedSections("eth0", "20mbit", "eth1", "1mbit", "eth2", "5mbit"))
			if !strings.Contains(failed, errLeaveGone.Error()) {
				t.Fatalf("apply answered %q, want a refusal of the missing interface", failed)
			}
			rollbackTraffic(ctx, t, bridge)
			kernel.mustShape(t, running)
			mustReportMissing(t, "eth1")

			if failed := commitTraffic(ctx, t, bridge, shapedSections("eth0", "10mbit", "eth2", "5mbit")); failed != "" {
				t.Fatalf("the commit that deletes the entry: %s", failed)
			}
			mustReportMissing(t)
		})
}

// typedKernel is kernelLike that refuses an interface with no qdisc type, as the
// kernel backend does.
type typedKernel struct{ *kernelLike }

func (k typedKernel) Apply(ctx context.Context, desired map[string]InterfaceQoS) error {
	for name, qos := range desired {
		if qos.Qdisc.Type == qdiscUnknown {
			return fmt.Errorf("interface %q: unsupported qdisc type: %w", name, errLeaveRefused)
		}
	}
	return k.kernelLike.Apply(ctx, desired)
}

// VALIDATES: an entry with no qdisc block changes nothing on its interface, and the
// other interfaces get their limits. A commit that removes the block from an entry
// releases the interface, and its rollback limits it again.
// PREVENTS: one entry with no block that fails the start for every interface.
func TestTrafficEntryWithNoQdiscLimitsNothing(t *testing.T) {
	kernel := typedKernel{&kernelLike{
		shaped: map[string]uint64{}, refuses: map[string]bool{}, stuck: map[string]bool{}, gone: map[string]bool{},
	}}
	useBackend(t, kernel)
	sections := func(eth0 string) []rpc.ConfigSection {
		return []rpc.ConfigSection{{
			Root: configRootTraffic,
			Data: `{"traffic":{"control":{"backend":"` + leaveKernelBackend + `","interface":{"eth0":` + eth0 + `,"eth1":{}}}}}`,
		}}
	}
	limited := map[string]uint64{"eth0": 10_000_000}

	driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: sections(`{"qdisc":{"type":"tbf","rate":"10mbit"}}`)},
		func(ctx context.Context, bridge *rpc.DirectBridge) {
			kernel.mustShape(t, limited)
			if failed := commitTraffic(ctx, t, bridge, sections(`{}`)); failed != "" {
				t.Fatalf("the commit that removes the block: %s", failed)
			}
			kernel.mustShape(t, map[string]uint64{})
			rollbackTraffic(ctx, t, bridge)
			kernel.mustShape(t, limited)
		})
}

// VALIDATES: a backend that takes the full state gets, at a start and after a
// restart of its dataplane, one config without the missing interface.
// PREVENTS: a VPP that restarts without one interface and limits none.
func TestTrafficFullStateBackendRunsWithoutAMissingInterface(t *testing.T) {
	b := wholeBackend{holdingBackend: &holdingBackend{}, missing: []string{"eth1"}}
	useBackend(t, b)

	driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: shapedSections("eth0", "10mbit", "eth1", "1mbit")},
		func(context.Context, *rpc.DirectBridge) {
			if got := b.holds(); got != "eth0" {
				t.Fatalf("after the start the dataplane holds %q, want eth0", got)
			}
			if err := ReapplyBackend(leaveKernelBackend); err != nil {
				t.Errorf("ReapplyBackend: %v", err)
			}
			if got := b.applies(); got != 2 {
				t.Errorf("the dataplane took %d configs, want 2: the start and the reapply", got)
			}
			if got := b.holds(); got != "eth0" {
				t.Errorf("after the reapply the dataplane holds %q, want eth0", got)
			}
			mustReportMissing(t, "eth1")
		})
}

// watchedKernel is missingKernel that records what each Apply leaves: whether an
// Apply had a deadline, and whether one ended with fewer than two shaped devices.
type watchedKernel struct {
	missingKernel
	watchMu  sync.Mutex
	deadline bool
	gap      bool
}

func (w *watchedKernel) Apply(ctx context.Context, desired map[string]InterfaceQoS) error {
	err := w.missingKernel.Apply(ctx, desired)
	w.mu.Lock()
	shaped := len(w.shaped)
	w.mu.Unlock()
	w.watchMu.Lock()
	defer w.watchMu.Unlock()
	if _, bounded := ctx.Deadline(); bounded {
		w.deadline = true
	}
	if shaped < 2 {
		w.gap = true
	}
	return err
}

// VALIDATES: two entries that a refused commit exchanged keep both devices shaped
// through the undo, and no apply on the kernel has a deadline, in a commit, its
// rollback or a reapply.
// PREVENTS: a device that runs without limits until its other entry takes it, and a
// commit with many interfaces that fails with "context deadline exceeded" although
// nothing is wrong.
func TestTrafficUndoOfAnExchangeKeepsBothDevicesShaped(t *testing.T) {
	kernel := &watchedKernel{missingKernel: registerMissingKernel(t)}
	useBackend(t, kernel)
	kernel.point("lan", "eth0")
	kernel.point("wan", "eth1")

	driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: shapedSections("lan", "10mbit", "wan", "5mbit")},
		func(ctx context.Context, bridge *rpc.DirectBridge) {
			kernel.point("lan", "eth1")
			kernel.point("wan", "eth0")
			if failed := commitTraffic(ctx, t, bridge, shapedSections("lan", "20mbit", "wan", "5mbit")); failed != "" {
				t.Fatalf("apply: %s", failed)
			}
			kernel.point("lan", "eth0")
			kernel.point("wan", "eth1")
			rollbackTraffic(ctx, t, bridge)
			kernel.mustShape(t, map[string]uint64{"eth0": 10_000_000, "eth1": 5_000_000})
			if err := ReapplyBackend(leaveKernelBackend); err != nil {
				t.Fatalf("ReapplyBackend: %v", err)
			}
			kernel.watchMu.Lock()
			defer kernel.watchMu.Unlock()
			if kernel.gap {
				t.Error("an apply left a device without its limits")
			}
			if kernel.deadline {
				t.Error("an apply on the kernel had a deadline, which the kernel cannot keep")
			}
		})
}

// leftoverKernel is kernelLike with the devices eth1 and eth2 that a crashed Ze shaped.
// It releases eth1 alone, and nothing before its first Apply that succeeds.
type leftoverKernel struct{ *kernelLike }

func (k leftoverKernel) RestoreLeftovers(context.Context) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if !k.applied {
		return errLeaveRefused
	}
	delete(k.shaped, "eth1")
	return &ShapedInterfaceError{Device: "eth2", Fix: "tc qdisc del dev eth2 root", Cause: errLeaveRefused}
}

// VALIDATES: a start releases what a crashed Ze left shaped, after its first apply.
// A device it cannot release is reported and does not fail the start.
// PREVENTS: a device with limits that no config entry names.
func TestTrafficStartReleasesTheLeftoversOfACrash(t *testing.T) {
	kernel := leftoverKernel{&kernelLike{
		shaped:  map[string]uint64{"eth1": 1, "eth2": 2},
		refuses: map[string]bool{}, stuck: map[string]bool{}, gone: map[string]bool{},
	}}
	useBackend(t, kernel)

	driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: shapedSections("eth0", "10mbit")},
		func(context.Context, *rpc.DirectBridge) {
			kernel.mustShape(t, map[string]uint64{"eth0": 10_000_000, "eth2": 2})
			got := leftBehind()
			if len(got) != 1 {
				t.Errorf("reported %v, want eth2 alone", got)
			}
			if want := "tc qdisc del dev eth2 root"; got["eth2"] != want {
				t.Errorf("the fix for eth2 is %q, want %q", got["eth2"], want)
			}
		})
}

// VALIDATES: a commit whose new backend lost its config answers without emptying
// that backend, and the rollback empties it.
// PREVENTS: a commit that waits 8 seconds for the config and 5 more to empty a
// silent VPP, past the 10 seconds it asked for.
func TestTrafficNewBackendIsEmptiedInTheRollback(t *testing.T) {
	t.Cleanup(ResetBackendsForTest())
	madeA := registerHolding(t, reapplyBackendA, nil)
	lost := &holdingBackend{fail: sdk.RunningConfigLost(errReapplyDataplane, "", "")}
	var mu sync.Mutex
	calls := 0
	lost.setOnApply(func(context.Context) {
		mu.Lock()
		defer mu.Unlock()
		calls++
	})
	if err := RegisterBackend(reapplyBackendB, func() (Backend, error) { return lost, nil }); err != nil {
		t.Fatalf("register backend: %v", err)
	}
	mustHaveCalls := func(want int, when string) {
		t.Helper()
		mu.Lock()
		defer mu.Unlock()
		if calls != want {
			t.Errorf("%s the new backend was asked to apply %d times, want %d", when, calls, want)
		}
	}

	driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: reapplySections(reapplyBackendA, "eth0")},
		func(ctx context.Context, bridge *rpc.DirectBridge) {
			failed := commitTraffic(ctx, t, bridge, reapplySections(reapplyBackendB, "eth1"))
			if !strings.Contains(failed, errReapplyDataplane.Error()) {
				t.Fatalf("apply answered %q, want the new backend's error", failed)
			}
			mustHaveCalls(1, "at the answer of the commit")
			rollbackTraffic(ctx, t, bridge)
			mustHaveCalls(2, "after the rollback")
			assertTrafficBackend(t, madeA, "eth0")
		})
}

// VALIDATES: the finding of a missing interface is a warning with a fix, which
// `ze doctor` shows until it is repaired.
func TestMissingInterfaceIsAWarningWithAFix(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	reportMissing(&MissingInterfaceError{Interface: "eth1", Cause: errLeaveGone})

	found := slices.ContainsFunc(report.Warnings(), func(issue report.Issue) bool {
		return issue.Code == codeDoctorTrafficInterfaceMissing && issue.Fix == "delete traffic control interface eth1"
	})
	if !found {
		t.Errorf("warnings = %v, want one that names the fix", report.Warnings())
	}
	wanted := map[string]InterfaceQoS{"eth1": {}}
	clearLeftOut(wanted, nil)
	mustReportMissing(t, "eth1")
	clearLeftOut(wanted, wanted)
	mustReportMissing(t)
}
