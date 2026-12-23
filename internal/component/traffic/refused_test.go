// Design: docs/architecture/traffic/fw-7-traffic-vpp.md -- an interface that cannot be served
// Related: refused.go -- reportRefused and clearLeftOut, which these tests drive
// Related: missing_undo_test.go -- missingKernel and wholeBackend
// Related: start_test.go -- leftoverKernel and useBackend

package traffic

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

var errRefusedRoot = errors.New("the test qdisc has a filter")

// rootFix is the command that makes a device of refusingKernel usable.
func rootFix(name string) string {
	return "tc qdisc replace dev " + name + " root handle 2: fq"
}

// refusingKernel is missingKernel that answers for some interfaces, as the kernel
// backend does, that it could not put their root back. It then changes nothing.
type refusingKernel struct {
	missingKernel
	roots map[string]bool
}

func (k refusingKernel) Apply(ctx context.Context, desired map[string]InterfaceQoS) error {
	var refusals []error
	for _, name := range slices.Sorted(maps.Keys(desired)) {
		if k.roots[name] {
			refusals = append(refusals, &RefusedInterfaceError{Interface: name, Fix: rootFix(name), Cause: errRefusedRoot})
		}
	}
	if len(refusals) > 0 {
		return errors.Join(refusals...)
	}
	return k.missingKernel.Apply(ctx, desired)
}

// refusedReported answers the fix of each refused interface reported now.
func refusedReported() map[string]string {
	fixes := map[string]string{}
	warnings := report.Warnings()
	for i := range warnings {
		issue := &warnings[i]
		if issue.Source == trafficReportSource && issue.Code == codeDoctorTrafficInterfaceRefused {
			fixes[issue.Subject] = issue.Fix
		}
	}
	return fixes
}

func mustReportRefused(t *testing.T, want ...string) {
	t.Helper()
	fixes := map[string]string{}
	for _, name := range want {
		fixes[name] = rootFix(name)
	}
	if got := refusedReported(); !maps.Equal(got, fixes) {
		t.Errorf("reported %v as refused, want %v", got, fixes)
	}
}

// VALIDATES: a start limits the interfaces it can, and reports each one with a root
// Ze could not put back, with the command that makes it usable. A commit that keeps
// such an entry fails with that command, its rollback puts the limits back, and the
// commit after the command clears the report.
// PREVENTS: one qdisc of an operator that leaves every interface without limits.
func TestTrafficStartLeavesARefusedInterfaceOut(t *testing.T) {
	kernel := refusingKernel{missingKernel: registerMissingKernel(t, "eth0", "eth1", "eth2", "eth3"), roots: map[string]bool{"eth1": true, "eth3": true}}
	useBackend(t, kernel)
	kernel.remove("eth2")

	driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: shapedSections("eth0", "10mbit", "eth1", "1mbit", "eth2", "1mbit", "eth3", "1mbit")},
		func(ctx context.Context, bridge *rpc.DirectBridge) {
			running := map[string]uint64{"eth0": 10_000_000}
			kernel.mustShape(t, running)
			mustReportRefused(t, "eth1", "eth3")
			mustReportMissing(t, "eth2")

			failed := commitTraffic(ctx, t, bridge, shapedSections("eth0", "20mbit", "eth1", "1mbit"))
			for _, want := range []string{errRefusedRoot.Error(), rootFix("eth1")} {
				if !strings.Contains(failed, want) {
					t.Errorf("apply answered %q, want one that holds %q", failed, want)
				}
			}
			rollbackTraffic(ctx, t, bridge)
			kernel.mustShape(t, running)
			mustReportRefused(t, "eth1", "eth3")

			delete(kernel.roots, "eth1") // the operator ran the command
			if failed := commitTraffic(ctx, t, bridge, shapedSections("eth0", "20mbit", "eth1", "1mbit")); failed != "" {
				t.Fatalf("the commit after the repair: %s", failed)
			}
			kernel.mustShape(t, map[string]uint64{"eth0": 20_000_000, "eth1": 1_000_000})
			mustReportRefused(t)
			mustReportMissing(t)
		})
}

// VALIDATES: no finding about an interface that was left out sends the operator to a
// restart of the plugin.
// PREVENTS: a repair that takes the limits of every L2TP and PPPoE subscriber away for a
// moment, where a commit repairs the one interface.
func TestLeftOutFindingsNameNoRestart(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	reportMissing(&MissingInterfaceError{Interface: "eth1", Cause: errLeaveGone})
	reportRefused(&RefusedInterfaceError{Interface: "eth2", Fix: rootFix("eth2"), Cause: errRefusedRoot})

	issues := report.Warnings()
	if len(issues) != 2 {
		t.Fatalf("warnings = %v, want one for each interface", issues)
	}
	for _, issue := range issues {
		if strings.Contains(issue.Message+issue.Fix, "restart") {
			t.Errorf("the finding %s names a restart: %q", issue.Code, issue.Message)
		}
		if !strings.Contains(issue.Message, limitLater) {
			t.Errorf("the finding %s does not say how the interface gets its limits: %q", issue.Code, issue.Message)
		}
	}
}

// VALIDATES: the finding of an interface that was left out stays through an apply
// that fails for another reason, and goes when the interface has its limits.
// PREVENTS: an interface without limits that no finding names.
func TestLeftOutFindingOutlivesAnotherFailure(t *testing.T) {
	wanted := map[string]InterfaceQoS{"eth0": {}, "eth1": {}}
	for name, tt := range map[string]struct {
		missing Backend
		found   interface {
			Backend
			setFail(error)
		}
	}{
		"a full state backend": {
			missing: wholeBackend{holdingBackend: &holdingBackend{}, missing: []string{"eth1"}},
			found:   &holdingBackend{fail: errReapplyDataplane},
		},
		"a backend that leaves the others alone": {
			missing: restoringBackend{wholeBackend{holdingBackend: &holdingBackend{}, missing: []string{"eth1"}}},
			found:   restoringBackend{wholeBackend{holdingBackend: &holdingBackend{fail: errReapplyDataplane}}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)
			if err := applyPresent(t.Context(), tt.missing, wanted); err != nil {
				t.Fatalf("applyPresent: %v", err)
			}
			mustReportMissing(t, "eth1")

			if err := applyPresent(t.Context(), tt.found, wanted); !errors.Is(err, errReapplyDataplane) {
				t.Fatalf("applyPresent = %v, want %v", err, errReapplyDataplane)
			}
			mustReportMissing(t, "eth1")

			tt.found.setFail(nil)
			if err := applyPresent(t.Context(), tt.found, wanted); err != nil {
				t.Fatalf("applyPresent: %v", err)
			}
			mustReportMissing(t)
		})
	}
}

// restoringBackend is wholeBackend with the mark of a backend that leaves alone the
// interfaces it is not given.
type restoringBackend struct{ wholeBackend }

func (restoringBackend) RestoreOriginal(context.Context, string) error { return nil }

// VALIDATES: an interface has one finding, for the reason it is left out now.
func TestLeftOutInterfaceHasOneFinding(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	missing := &MissingInterfaceError{Interface: "eth1", Cause: errLeaveGone}
	refused := &RefusedInterfaceError{Interface: "eth1", Fix: rootFix("eth1"), Cause: errRefusedRoot}

	reportMissing(missing)
	reportRefused(refused)
	mustReportMissing(t)
	mustReportRefused(t, "eth1")
	reportMissing(missing)
	mustReportMissing(t, "eth1")
	mustReportRefused(t)
}

// VALIDATES: a commit that names a missing interface leaves the interface whose
// entry it removes with its limits.
// PREVENTS: a refused commit that already released an interface.
func TestTrafficCommitWithAMissingInterfaceReleasesNothing(t *testing.T) {
	kernel := registerMissingKernel(t, "eth0", "eth1", "eth2")
	kernel.remove("eth0")

	driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: shapedSections("eth1", "1mbit", "eth2", "5mbit")},
		func(ctx context.Context, bridge *rpc.DirectBridge) {
			failed := commitTraffic(ctx, t, bridge, shapedSections("eth0", "1mbit", "eth2", "20mbit"))
			if !strings.Contains(failed, errLeaveGone.Error()) {
				t.Fatalf("apply answered %q, want a refusal of the missing interface", failed)
			}
			kernel.mustShape(t, map[string]uint64{"eth1": 1_000_000, "eth2": 5_000_000})
			rollbackTraffic(ctx, t, bridge)
		})
}

// VALIDATES: the first commit after a start with no traffic control releases what a
// crashed Ze left shaped, in its rollback when it is refused, and runs the observers. A
// later commit does neither again.
// PREVENTS: a device that keeps the limits of a crashed Ze, and subscribers without
// limits on a loaded backend, until a commit succeeds.
func TestTrafficFirstCommitReleasesTheLeftoversOfACrash(t *testing.T) {
	kernel := leftoverKernel{&kernelLike{
		shaped:  map[string]uint64{"eth1": 1, "eth2": 2},
		refuses: map[string]bool{"eth0": true}, stuck: map[string]bool{}, gone: map[string]bool{},
	}}
	useBackend(t, kernel)
	var observed atomic.Int32
	observeBackends(t, func() { observed.Add(1) })

	driveTrafficLifecycle(t, &rpc.ConfigureInput{}, func(ctx context.Context, bridge *rpc.DirectBridge) {
		if failed := commitTraffic(ctx, t, bridge, shapedSections("eth0", "10mbit")); !strings.Contains(failed, errLeaveRefused.Error()) {
			t.Fatalf("apply answered %q, want the kernel's error", failed)
		}
		kernel.mustShape(t, map[string]uint64{"eth1": 1, "eth2": 2})
		rollbackTraffic(ctx, t, bridge)
		kernel.mustShape(t, map[string]uint64{"eth2": 2})
		if got := observed.Load(); got != 1 {
			t.Errorf("the observers ran %d times after the rollback, want 1", got)
		}

		kernel.refuse()
		for _, rate := range []string{"10mbit", "20mbit"} {
			if failed := commitTraffic(ctx, t, bridge, shapedSections("eth0", rate)); failed != "" {
				t.Fatalf("apply: %s", failed)
			}
		}
		kernel.mustShape(t, map[string]uint64{"eth0": 20_000_000, "eth2": 2})
		reported := 0
		for _, issue := range report.Errors(0) {
			if issue.Code == codeDoctorTrafficLeftBehind {
				reported++
			}
		}
		if reported != 1 {
			t.Errorf("the device that stays shaped was reported %d times, want 1", reported)
		}
		if got := observed.Load(); got != 1 {
			t.Errorf("the observers ran %d times after the commits, want 1", got)
		}
	})
}
