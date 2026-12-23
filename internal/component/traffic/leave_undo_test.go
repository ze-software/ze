// Design: docs/architecture/traffic/fw-7-traffic-vpp.md -- undoing a failed commit, and leaving a backend
// Related: leave.go -- emptyBackend, reportUnrestored and putBack
// Related: leave_test.go -- kernelLike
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
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// tryRollback is rollbackTraffic for a rollback that can fail. It returns the
// error of the answer.
func tryRollback(ctx context.Context, t *testing.T, bridge *rpc.DirectBridge) string {
	t.Helper()
	return sendStatus(ctx, t, bridge, reapplyRollbackMethod, map[string]string{"transaction-id": "tx-1"})
}

// failNext sets what every Apply of the instances loaded from now on answers.
func (f *holdingFactory) failNext(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.next = err
}

// leftBehind answers the fix of each doctor-traffic-left-behind event, by subject.
func leftBehind() map[string]string {
	fixes := map[string]string{}
	issues := report.Errors(0)
	for i := range issues {
		issue := &issues[i]
		if issue.Source == trafficReportSource && issue.Code == codeDoctorTrafficLeftBehind {
			fixes[issue.Subject] = issue.Fix
		}
	}
	return fixes
}

// VALIDATES: a commit that leaves the kernel for a backend that refuses the
// config, and the rollback of one that took it, shape the kernel as before.
// PREVENTS: a refused change of the backend that leaves the kernel with no
// traffic control.
func TestTrafficKernelComesBackWhenItsReplacementIsUndone(t *testing.T) {
	for name, refusal := range map[string]error{
		"the new backend fails": errReapplyDataplane,
		"the commit is undone":  nil,
	} {
		t.Run(name, func(t *testing.T) {
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)
			t.Cleanup(ResetBackendsForTest())
			kernel := registerKernelLike(t)
			registerHolding(t, reapplyBackendA, refusal)
			before := map[string]uint64{"eth0": 10_000_000}

			driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: shapedSections("eth0", "10mbit")},
				func(ctx context.Context, bridge *rpc.DirectBridge) {
					failed := commitTraffic(ctx, t, bridge, reapplySections(reapplyBackendA, "eth1"))
					if refusal != nil {
						if !strings.Contains(failed, refusal.Error()) {
							t.Fatalf("apply answered %q, want the new backend's error", failed)
						}
					} else {
						if failed != "" {
							t.Fatalf("apply: %s", failed)
						}
						kernel.mustShape(t, map[string]uint64{})
					}
					rollbackTraffic(ctx, t, bridge)
					if got := GetBackend(); got != kernel {
						t.Errorf("the loaded backend is %T, want the kernel", got)
					}
					kernel.mustShape(t, before)
					if got := leftBehind(); len(got) != 0 {
						t.Errorf("reported %v, and nothing was left behind", got)
					}
				})
		})
	}
}

// VALIDATES: the first commit after a start with no traffic control leaves the
// kernel as it was when it fails part way and when it is rolled back.
// PREVENTS: an interface shaped by a refused commit, with no config that says so.
func TestTrafficFirstCommitThatIsUndoneShapesNothing(t *testing.T) {
	t.Run("it fails part way", func(t *testing.T) {
		t.Cleanup(ResetBackendsForTest())
		kernel := registerKernelLike(t)
		driveTrafficLifecycle(t, &rpc.ConfigureInput{}, func(ctx context.Context, bridge *rpc.DirectBridge) {
			kernel.refuse("eth1")
			failed := commitTraffic(ctx, t, bridge, shapedSections("eth0", "10mbit", "eth1", "1mbit"))
			if !strings.Contains(failed, errLeaveRefused.Error()) {
				t.Fatalf("apply answered %q, want the kernel's error", failed)
			}
			rollbackTraffic(ctx, t, bridge)
			kernel.mustShape(t, map[string]uint64{})
		})
	})
	t.Run("it is rolled back", func(t *testing.T) {
		t.Cleanup(ResetBackendsForTest())
		kernel := registerKernelLike(t)
		driveTrafficLifecycle(t, &rpc.ConfigureInput{}, func(ctx context.Context, bridge *rpc.DirectBridge) {
			if failed := commitTraffic(ctx, t, bridge, shapedSections("eth0", "10mbit")); failed != "" {
				t.Fatalf("apply: %s", failed)
			}
			rollbackTraffic(ctx, t, bridge)
			kernel.mustShape(t, map[string]uint64{})
			if failed := commitTraffic(ctx, t, bridge, shapedSections("eth0", "20mbit")); failed != "" {
				t.Fatalf("the next apply: %s", failed)
			}
			kernel.mustShape(t, map[string]uint64{"eth0": 20_000_000})
		})
	})
}

// VALIDATES: a commit that removes a device with its shaping goes through, and so
// does the rollback of one whose added device is already deleted.
// PREVENTS: a device that is gone and restarts the plugin, which takes the
// shaping of every interface away.
func TestTrafficGoneDeviceFailsNoCommitAndNoRollback(t *testing.T) {
	t.Cleanup(ResetBackendsForTest())
	kernel := registerKernelLike(t)

	driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: shapedSections("eth0", "10mbit", "eth1", "1mbit")},
		func(ctx context.Context, bridge *rpc.DirectBridge) {
			kernel.remove("eth1")
			if failed := commitTraffic(ctx, t, bridge, shapedSections("eth0", "10mbit")); failed != "" {
				t.Fatalf("the commit that removes the device: %s", failed)
			}
			if failed := commitTraffic(ctx, t, bridge, shapedSections("eth0", "20mbit", "eth2", "1mbit")); failed != "" {
				t.Fatalf("the commit that adds a device: %s", failed)
			}
			kernel.remove("eth2")
			rollbackTraffic(ctx, t, bridge)
			kernel.mustShape(t, map[string]uint64{"eth0": 10_000_000})
		})
}

// VALIDATES: after a rollback that failed, a dataplane restart gets the previous
// config, on the backend that stays and on one that is loaded again.
// PREVENTS: a refused config that a later VPP restart brings into force.
func TestReapplyBackendAfterAFailedRollbackAppliesTheEarlierConfig(t *testing.T) {
	for name, refused := range map[string]string{
		"the backend stays":           reapplyBackendA,
		"the backend is loaded again": reapplyBackendB,
	} {
		t.Run(name, func(t *testing.T) {
			t.Cleanup(ResetBackendsForTest())
			t.Cleanup(clearReapplyFailure)
			madeA := registerHolding(t, reapplyBackendA, nil)
			registerHolding(t, reapplyBackendB, nil)

			driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: reapplySections(reapplyBackendA, "eth0")},
				func(ctx context.Context, bridge *rpc.DirectBridge) {
					if failed := commitTraffic(ctx, t, bridge, reapplySections(refused, "eth1")); failed != "" {
						t.Fatalf("apply: %s", failed)
					}
					madeA.failNext(errReapplyDataplane)
					madeA.latest(t).setFail(errReapplyDataplane)
					if failed := tryRollback(ctx, t, bridge); !strings.Contains(failed, errReapplyDataplane.Error()) {
						t.Fatalf("rollback answered %q, want the dataplane's error", failed)
					}
					madeA.latest(t).setFail(nil)
					if err := ReapplyBackend(reapplyBackendA); err != nil {
						t.Fatalf("ReapplyBackend = %v, want nil", err)
					}
					assertTrafficBackend(t, madeA, "eth0")
				})
		})
	}
}

// VALIDATES: a backend that loses its config while it is emptied fails the commit
// with that answer, stays the loaded one, and gets the config back in the rollback.
// PREVENTS: a commit that goes on over a backend in an unknown state, and one that
// fails and leaves the running backend with nothing.
func TestTrafficLostConfigWhileEmptyingIsPutBackByTheRollback(t *testing.T) {
	t.Cleanup(ResetBackendsForTest())
	madeA := registerHolding(t, reapplyBackendA, nil)
	registerHolding(t, reapplyBackendB, nil)

	driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: reapplySections(reapplyBackendA, "eth0")},
		func(ctx context.Context, bridge *rpc.DirectBridge) {
			b := madeA.latest(t)
			b.setFail(sdk.RunningConfigLost(errReapplyDataplane, "", ""))
			failed := commitTraffic(ctx, t, bridge, reapplySections(reapplyBackendB, "eth1"))
			if !strings.Contains(failed, sdk.ErrRunningConfigLost.Error()) {
				t.Fatalf("apply answered %q, want one that says %q", failed, sdk.ErrRunningConfigLost)
			}
			b.setFail(nil)
			rollbackTraffic(ctx, t, bridge)
			assertTrafficBackend(t, madeA, "eth0")
			if got := b.applies(); got != 2 {
				t.Errorf("the backend was applied %d times, want 2: the start and the rollback", got)
			}
		})
}

// VALIDATES: an undo that applied the previous config clears the finding of a
// dataplane that did not take its traffic control back.
// PREVENTS: a doctor finding that outlives its repair.
func TestTrafficUndoThatAppliesTheConfigClearsTheReapplyFinding(t *testing.T) {
	// raise makes the dataplane refuse a reapply, and answers its backend.
	raise := func(t *testing.T, made *holdingFactory) *holdingBackend {
		t.Helper()
		b := made.latest(t)
		b.setFail(errReapplyDataplane)
		if err := ReapplyBackend(reapplyBackendA); err == nil {
			t.Fatal("ReapplyBackend = nil, want the dataplane's error")
		}
		if !reapplyWarned() {
			t.Fatalf("no %s warning after a refused reapply", codeDoctorTrafficReapply)
		}
		return b
	}
	start := &rpc.ConfigureInput{Sections: reapplySections(reapplyBackendA, "eth0")}

	t.Run("the rollback applies it", func(t *testing.T) {
		t.Cleanup(ResetBackendsForTest())
		t.Cleanup(clearReapplyFailure)
		made := registerHolding(t, reapplyBackendA, nil)
		driveTrafficLifecycle(t, start, func(ctx context.Context, bridge *rpc.DirectBridge) {
			b := raise(t, made)
			b.setFail(sdk.RunningConfigLost(errReapplyDataplane, "", ""))
			if failed := commitTraffic(ctx, t, bridge, reapplySections(reapplyBackendA, "eth1")); failed == "" {
				t.Fatal("the apply succeeded, want a lost config")
			}
			b.setFail(nil)
			rollbackTraffic(ctx, t, bridge)
			if reapplyWarned() {
				t.Errorf("the %s warning is still raised after the rollback applied the config", codeDoctorTrafficReapply)
			}
		})
	})
	t.Run("a refused change of the backend applies it", func(t *testing.T) {
		t.Cleanup(ResetBackendsForTest())
		t.Cleanup(clearReapplyFailure)
		made := registerHolding(t, reapplyBackendA, nil)
		registerHolding(t, reapplyBackendB, errReapplyDataplane)
		driveTrafficLifecycle(t, start, func(ctx context.Context, bridge *rpc.DirectBridge) {
			raise(t, made).setFail(nil)
			if failed := commitTraffic(ctx, t, bridge, reapplySections(reapplyBackendB, "eth1")); failed == "" {
				t.Fatal("the apply succeeded, want the new backend's refusal")
			}
			rollbackTraffic(ctx, t, bridge)
			assertTrafficBackend(t, made, "eth0")
			if reapplyWarned() {
				t.Errorf("the %s warning is still raised after the undo applied the config", codeDoctorTrafficReapply)
			}
		})
	})
}

// VALIDATES: a dataplane that never answers keeps a commit for emptyTimeout, which
// is below the apply budget, and then counts as one that does not answer. A stop
// of Ze is not such an answer.
// PREVENTS: a silent VPP that takes the whole apply budget, so that the operator
// cannot leave it.
func TestEmptyBackendWaitsForItsOwnBound(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		silent := &holdingBackend{fail: context.DeadlineExceeded}
		silent.setOnApply(func(ctx context.Context) { <-ctx.Done() })
		start := time.Now()
		unreached, err := emptyBackend(t.Context(), silent)
		if err != nil {
			t.Errorf("err = %v, want nil: the commit goes on", err)
		}
		if !errors.Is(unreached, context.DeadlineExceeded) {
			t.Errorf("unreached = %v, want the deadline", unreached)
		}
		if took := time.Since(start); took >= applyBudget {
			t.Errorf("the emptying took %s of an apply budget of %s", took, applyBudget)
		}

		stopped, stop := context.WithCancel(t.Context())
		stop()
		silent.setFail(context.Canceled)
		unreached, err = emptyBackend(stopped, silent)
		if unreached != nil {
			t.Errorf("unreached = %v for a stop of Ze, want nil", unreached)
		}
		if !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v, want %v", err, context.Canceled)
		}
	})
}

// VALIDATES: a commit that leaves the kernel reports each interface the kernel
// still shapes, with the fix that the backend gave for it.
// PREVENTS: an interface that stays shaped after a commit that reports success, and a
// command that removes something else than what is left there.
func TestTrafficLeavingTheKernelReportsWhatStaysShaped(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	t.Cleanup(ResetBackendsForTest())
	kernel := registerKernelLike(t)
	registerHolding(t, reapplyBackendA, nil)

	driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: shapedSections("eth0", "10mbit", "eth1", "1mbit", "eth2", "1mbit")},
		func(ctx context.Context, bridge *rpc.DirectBridge) {
			kernel.stick("eth0", "eth2")
			if failed := commitTraffic(ctx, t, bridge, reapplySections(reapplyBackendA, "eth1")); failed != "" {
				t.Fatalf("apply: %s", failed)
			}
			got := leftBehind()
			for _, name := range []string{"eth0", "eth2"} {
				if want := "remove what is left on " + name; got[name] != want {
					t.Errorf("the fix for %s is %q, want %q", name, got[name], want)
				}
			}
			if len(got) != 2 {
				t.Errorf("reported %v, want eth0 and eth2 alone", got)
			}
		})
}

// VALIDATES: a stop of the engine reports the interface the kernel still shapes, with
// the fix that the backend gave for it.
// PREVENTS: an interface that stays shaped with one log line that names no repair.
func TestTrafficStopReportsWhatStaysShaped(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	t.Cleanup(ResetBackendsForTest())
	kernel := registerKernelLike(t)

	driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: shapedSections("eth0", "10mbit", "eth1", "1mbit")},
		func(context.Context, *rpc.DirectBridge) { kernel.stick("eth0") })

	if got, want := leftBehind(), map[string]string{"eth0": "remove what is left on eth0"}; !maps.Equal(got, want) {
		t.Errorf("reported %v after the stop, want %v", got, want)
	}
}

// VALIDATES: the interfaces of a joined and wrapped backend error are all found.
// PREVENTS: a report about the first interface of an answer that names several.
func TestErrorsOfFindsEveryOne(t *testing.T) {
	err := fmt.Errorf("apply: %w", errors.Join(
		&ShapedInterfaceError{Device: "eth0", Cause: errLeaveRefused},
		errLeaveGone,
		errors.Join(fmt.Errorf("close: %w", &ShapedInterfaceError{Device: "eth1", Cause: errLeaveRefused})),
	))
	var devices []string
	for _, shaped := range errorsOf[*ShapedInterfaceError](err) {
		devices = append(devices, shaped.Device)
	}
	if want := []string{"eth0", "eth1"}; !slices.Equal(devices, want) {
		t.Errorf("shaped interfaces = %v, want %v", devices, want)
	}
	if got := errorsOf[*ShapedInterfaceError](errLeaveRefused); len(got) != 0 {
		t.Errorf("shaped interfaces of another error = %v, want none", got)
	}
}
