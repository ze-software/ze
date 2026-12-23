// Design: docs/architecture/traffic/fw-7-traffic-vpp.md -- undoing a failed commit
// Related: leave.go -- applyPresent and applyWithin, which these tests drive
// Related: rename_undo_test.go -- selectingKernel
// Related: reapply_test.go -- holdingBackend and the commit helpers

package traffic

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// missingKernel is selectingKernel with the typed answer of the kernel backend
// for a device that does not exist.
type missingKernel struct{ *selectingKernel }

func (k missingKernel) Apply(ctx context.Context, desired map[string]InterfaceQoS) error {
	err := k.selectingKernel.Apply(ctx, desired)
	if !errors.Is(err, errLeaveGone) {
		return err
	}
	k.namesMu.Lock()
	defer k.namesMu.Unlock()
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, name := range slices.Sorted(maps.Keys(desired)) {
		if k.gone[k.device[name]] {
			return &MissingInterfaceError{Interface: name, Cause: err}
		}
	}
	return err
}

// registerMissingKernel registers a kernel on which each name selects the device
// of the same name.
func registerMissingKernel(t *testing.T, names ...string) missingKernel {
	t.Helper()
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	t.Cleanup(ResetBackendsForTest())
	k := missingKernel{&selectingKernel{
		kernelLike: &kernelLike{shaped: map[string]uint64{}, refuses: map[string]bool{}, stuck: map[string]bool{}, gone: map[string]bool{}},
		device:     map[string]string{},
		holder:     map[string]string{},
	}}
	for _, name := range names {
		k.point(name, name)
	}
	if err := RegisterBackend(leaveKernelBackend, func() (Backend, error) { return k, nil }); err != nil {
		t.Fatalf("register backend: %v", err)
	}
	return k
}

// missingReported answers the interfaces reported as left out now, sorted.
func missingReported() []string {
	var names []string
	warnings := report.Warnings()
	for i := range warnings {
		issue := &warnings[i]
		if issue.Source == trafficReportSource && issue.Code == codeDoctorTrafficInterfaceMissing {
			names = append(names, issue.Subject)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

func mustReportMissing(t *testing.T, want ...string) {
	t.Helper()
	if got := missingReported(); !slices.Equal(got, want) {
		t.Errorf("reported %v as missing, want %v", got, want)
	}
}

// VALIDATES: a commit that keeps the entry of a deleted device fails, and its
// rollback gives every other interface its limits back and names the device.
// PREVENTS: a rollback that fails on that device and restarts the plugin, after
// which no interface has its limits.
func TestTrafficFailedCommitIsUndoneWithoutAMissingDevice(t *testing.T) {
	kernel := registerMissingKernel(t, "eth0", "eth1", "eth2")

	driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: shapedSections("eth0", "10mbit", "eth1", "1mbit", "eth2", "5mbit")},
		func(ctx context.Context, bridge *rpc.DirectBridge) {
			kernel.remove("eth1")
			failed := commitTraffic(ctx, t, bridge, shapedSections("eth0", "20mbit", "eth1", "1mbit", "eth2", "20mbit"))
			if !strings.Contains(failed, errLeaveGone.Error()) {
				t.Fatalf("apply answered %q, want a refusal of the missing device", failed)
			}
			mustReportMissing(t)
			rollbackTraffic(ctx, t, bridge)
			kernel.mustShape(t, map[string]uint64{"eth0": 10_000_000, "eth2": 5_000_000})
			mustReportMissing(t, "eth1")
		})
}

// VALIDATES: a commit that removes the entry of a deleted device, and that a later
// plugin refuses, is rolled back on the other interfaces.
// PREVENTS: the same lost limits, on the commit that repairs the config.
func TestTrafficAcceptedCommitIsUndoneWithoutAMissingDevice(t *testing.T) {
	kernel := registerMissingKernel(t, "eth0", "eth1")

	driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: shapedSections("eth0", "10mbit", "eth1", "1mbit")},
		func(ctx context.Context, bridge *rpc.DirectBridge) {
			kernel.remove("eth1")
			if failed := commitTraffic(ctx, t, bridge, shapedSections("eth0", "20mbit")); failed != "" {
				t.Fatalf("apply: %s", failed)
			}
			rollbackTraffic(ctx, t, bridge)
			kernel.mustShape(t, map[string]uint64{"eth0": 10_000_000})
			mustReportMissing(t, "eth1")
		})
}

// VALIDATES: a commit that leaves the kernel and is undone gives the kernel its
// config back without a device that was deleted meanwhile.
// PREVENTS: a change of the backend whose undo leaves no traffic control at all.
func TestTrafficBackendChangeIsUndoneWithoutAMissingDevice(t *testing.T) {
	kernel := registerMissingKernel(t, "eth0", "eth1")
	registerHolding(t, reapplyBackendA, nil)

	driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: shapedSections("eth0", "1mbit", "eth1", "10mbit")},
		func(ctx context.Context, bridge *rpc.DirectBridge) {
			if failed := commitTraffic(ctx, t, bridge, reapplySections(reapplyBackendA, "eth1")); failed != "" {
				t.Fatalf("apply: %s", failed)
			}
			kernel.remove("eth0")
			rollbackTraffic(ctx, t, bridge)
			kernel.mustShape(t, map[string]uint64{"eth1": 10_000_000})
			mustReportMissing(t, "eth0")
		})
}

// VALIDATES: when the earlier device of an entry is gone, the undo releases the
// device the refused commit moved that entry to.
// PREVENTS: a device that keeps the limits of a refused commit.
func TestTrafficUndoReleasesTheNewDeviceOfAMissingOne(t *testing.T) {
	kernel := registerMissingKernel(t)
	kernel.point("wan", "eth0")

	driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: shapedSections("wan", "10mbit")},
		func(ctx context.Context, bridge *rpc.DirectBridge) {
			kernel.point("wan", "eth1")
			if failed := commitTraffic(ctx, t, bridge, shapedSections("wan", "20mbit")); failed != "" {
				t.Fatalf("apply: %s", failed)
			}
			kernel.remove("eth0")
			kernel.point("wan", "eth0")
			rollbackTraffic(ctx, t, bridge)
			kernel.mustShape(t, map[string]uint64{})
			mustReportMissing(t, "wan")
		})
}

// VALIDATES: an undo that the kernel refuses for one interface goes on with the
// ones after it, and answers every refusal. A refusal is not a missing device.
// PREVENTS: interfaces that keep the refused config because of an earlier one.
func TestApplyPresentGoesOnAfterARefusal(t *testing.T) {
	kernel := registerMissingKernel(t, "eth0", "eth1", "eth2")
	kernel.refuse("eth0", "eth1")

	err := applyPresent(t.Context(), kernel, map[string]InterfaceQoS{
		"eth0": {Qdisc: Qdisc{RateBps: 1}},
		"eth1": {Qdisc: Qdisc{RateBps: 2}},
		"eth2": {Qdisc: Qdisc{RateBps: 3}},
	})
	if !errors.Is(err, errLeaveRefused) {
		t.Fatalf("applyPresent = %v, want the refusals", err)
	}
	for _, name := range []string{"eth0", "eth1"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("applyPresent = %v, want one that names %s", err, name)
		}
	}
	kernel.mustShape(t, map[string]uint64{"eth2": 3})
	mustReportMissing(t)
}

// VALIDATES: a missing device after a refused one is still left out and reported,
// and only the refusal is answered.
func TestApplyPresentFindsAMissingDeviceAfterARefusal(t *testing.T) {
	kernel := registerMissingKernel(t, "eth0", "eth1", "eth2")
	kernel.refuse("eth0")
	kernel.remove("eth1")

	err := applyPresent(t.Context(), kernel, map[string]InterfaceQoS{
		"eth0": {Qdisc: Qdisc{RateBps: 1}},
		"eth1": {Qdisc: Qdisc{RateBps: 2}},
		"eth2": {Qdisc: Qdisc{RateBps: 3}},
	})
	if !errors.Is(err, errLeaveRefused) {
		t.Fatalf("applyPresent = %v, want the refusal", err)
	}
	if errors.Is(err, errLeaveGone) {
		t.Errorf("applyPresent = %v, want no error for the missing device", err)
	}
	kernel.mustShape(t, map[string]uint64{"eth2": 3})
	mustReportMissing(t, "eth1")
}

// wholeBackend takes its map as the full state, as the vpp backend does, and
// refuses all of it for one missing interface.
type wholeBackend struct {
	*holdingBackend
	missing []string
}

func (b wholeBackend) Apply(ctx context.Context, desired map[string]InterfaceQoS) error {
	for _, name := range b.missing {
		if _, asked := desired[name]; asked {
			return &MissingInterfaceError{Interface: name, Cause: fmt.Errorf("interface %q: %w", name, errLeaveGone)}
		}
	}
	return b.holdingBackend.Apply(ctx, desired)
}

// VALIDATES: a backend that takes the full state gets the config in one Apply
// without the missing interfaces, and any other refusal is answered.
// PREVENTS: one missing VPP interface that keeps the limits of all the others off,
// and an Apply of one interface that removes the others.
func TestApplyPresentGivesAFullStateBackendWhatExists(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	b := wholeBackend{holdingBackend: &holdingBackend{}, missing: []string{"eth1", "eth3"}}
	wanted := map[string]InterfaceQoS{"eth0": {}, "eth1": {}, "eth2": {}, "eth3": {}}

	if err := applyPresent(t.Context(), b, wanted); err != nil {
		t.Fatalf("applyPresent: %v", err)
	}
	if got := b.holds(); got != "eth0,eth2" {
		t.Errorf("the dataplane holds %q, want eth0,eth2", got)
	}
	if len(wanted) != 4 {
		t.Errorf("the wanted config lost entries: %v", wanted)
	}
	mustReportMissing(t, "eth1", "eth3")

	b.setFail(errReapplyDataplane)
	if err := applyPresent(t.Context(), b, wanted); !errors.Is(err, errReapplyDataplane) {
		t.Errorf("applyPresent = %v, want %v", err, errReapplyDataplane)
	}
}

// VALIDATES: the apply of a commit, of its rollback and of a reapply each has a
// deadline below the apply budget.
// PREVENTS: a VPP that never answers and holds the engine lock for the whole
// budget, and a reapply that holds it while a commit waits.
func TestTrafficAppliesAreBoundedBelowTheBudget(t *testing.T) {
	t.Cleanup(ResetBackendsForTest())
	made := registerHolding(t, reapplyBackendA, nil)

	driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: reapplySections(reapplyBackendA, "eth0")},
		func(ctx context.Context, bridge *rpc.DirectBridge) {
			var left time.Duration
			made.latest(t).setOnApply(func(ctx context.Context) {
				if deadline, ok := ctx.Deadline(); ok {
					left = time.Until(deadline)
				}
			})
			mustBeBounded := func(what string) {
				t.Helper()
				if left <= 0 || left >= applyBudget {
					t.Errorf("%s has %s to finish, want a bound below %s", what, left, applyBudget)
				}
				left = 0
			}
			if failed := commitTraffic(ctx, t, bridge, reapplySections(reapplyBackendA, "eth1")); failed != "" {
				t.Fatalf("apply: %s", failed)
			}
			mustBeBounded("the commit")
			rollbackTraffic(ctx, t, bridge)
			mustBeBounded("the rollback")
			if err := ReapplyBackend(reapplyBackendA); err != nil {
				t.Fatalf("ReapplyBackend: %v", err)
			}
			mustBeBounded("the reapply")
		})
}

// VALIDATES: an apply on a silent dataplane ends at the bound, counted from the
// given start, and says so. It keeps the mark of a dataplane that did not answer.
func TestApplyWithinNamesTheBound(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		silent := &holdingBackend{fail: DataplaneUnreachable(context.DeadlineExceeded)}
		silent.setOnApply(func(ctx context.Context) { <-ctx.Done() })
		const spent = 3 * time.Second
		start := time.Now()
		err := applyWithin(t.Context(), silent, start.Add(-spent), func(ctx context.Context) error { return silent.Apply(ctx, nil) })
		if took := time.Since(start); took != programTimeout-spent {
			t.Errorf("the apply took %s, want %s", took, programTimeout-spent)
		}
		if !errors.Is(err, ErrDataplaneUnreachable) {
			t.Errorf("applyWithin = %v, want one that wraps ErrDataplaneUnreachable", err)
		}
		if !strings.Contains(err.Error(), programTimeout.String()) {
			t.Errorf("applyWithin = %v, want one that names %s", err, programTimeout)
		}
	})
}
