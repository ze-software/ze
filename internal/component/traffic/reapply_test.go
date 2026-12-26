// Design: docs/architecture/traffic/fw-7-traffic-vpp.md -- traffic control after a dataplane restart
// Related: reapply.go -- ReapplyBackend and engineState
// Related: inertness_test.go -- the engine driver these tests run

package traffic

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	reapplyVerifyMethod   = "ze-plugin-callback:config-verify"
	reapplyApplyMethod    = "ze-plugin-callback:config-apply"
	reapplyRollbackMethod = "ze-plugin-callback:config-rollback"

	reapplyBackendA = "test-reapply-a"
	reapplyBackendB = "test-reapply-b"
)

var errReapplyDataplane = errors.New("the test dataplane refuses the apply")

// holdingBackend is one dataplane: it remembers the interfaces of each Apply,
// and holds those of the last one that succeeded.
type holdingBackend struct {
	mu      sync.Mutex
	applied [][]string
	fail    error
	closed  bool
	onApply func(ctx context.Context)
}

func (b *holdingBackend) Apply(ctx context.Context, desired map[string]InterfaceQoS) error {
	b.mu.Lock()
	onApply := b.onApply
	b.mu.Unlock()
	if onApply != nil {
		onApply(ctx)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.fail != nil {
		return b.fail
	}
	b.applied = append(b.applied, slices.Sorted(maps.Keys(desired)))
	return nil
}

func (*holdingBackend) ListQdiscs(string) (InterfaceQoS, error) { return InterfaceQoS{}, nil }

func (b *holdingBackend) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closed = true
	return nil
}

func (b *holdingBackend) setFail(err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.fail = err
}

func (b *holdingBackend) setOnApply(fn func(ctx context.Context)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.onApply = fn
}

func (b *holdingBackend) applies() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.applied)
}

func (b *holdingBackend) isClosed() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.closed
}

// holds is the interfaces of the last successful Apply, joined, "" for none.
func (b *holdingBackend) holds() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.applied) == 0 {
		return ""
	}
	return strings.Join(b.applied[len(b.applied)-1], ",")
}

// holdingFactory records every backend instance one name was loaded as.
type holdingFactory struct {
	mu   sync.Mutex
	made []*holdingBackend
	next error
}

// registerHolding registers name. fail, when not nil, is what every Apply of
// its instances answers.
func registerHolding(t *testing.T, name string, fail error) *holdingFactory {
	t.Helper()
	f := &holdingFactory{next: fail}
	if err := RegisterBackend(name, func() (Backend, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		b := &holdingBackend{fail: f.next}
		f.made = append(f.made, b)
		return b, nil
	}); err != nil {
		t.Fatalf("register backend %s: %v", name, err)
	}
	return f
}

// latest is the instance loaded last. It fails the test when none was loaded.
func (f *holdingFactory) latest(t *testing.T) *holdingBackend {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.made) == 0 {
		t.Fatal("the backend was never loaded")
	}
	return f.made[len(f.made)-1]
}

func reapplySections(backend, ifaceName string) []rpc.ConfigSection {
	return []rpc.ConfigSection{{
		Root: configRootTraffic,
		Data: `{"traffic":{"control":{"backend":"` + backend + `","interface":{"` + ifaceName + `":{"qdisc":{"type":"tbf","rate":"10mbit"}}}}}}`,
	}}
}

// sendStatus sends one callback and returns the error its answer carries, ""
// when the plugin accepted it.
func sendStatus(ctx context.Context, t *testing.T, bridge *rpc.DirectBridge, method string, input any) string {
	t.Helper()
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatalf("marshal %s: %v", method, err)
	}
	answer, err := bridge.SendCallback(ctx, method, raw)
	if err != nil {
		return err.Error()
	}
	if len(answer) == 0 {
		return ""
	}
	var status struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(answer, &status); err != nil {
		t.Fatalf("decode the answer of %s: %v", method, err)
	}
	return status.Error
}

// commitTraffic runs verify and apply of one candidate, and returns the error
// of the apply.
func commitTraffic(ctx context.Context, t *testing.T, bridge *rpc.DirectBridge, sections []rpc.ConfigSection) string {
	t.Helper()
	if refused := sendStatus(ctx, t, bridge, reapplyVerifyMethod, &rpc.ConfigVerifyInput{Sections: sections}); refused != "" {
		t.Fatalf("verify refused the candidate: %s", refused)
	}
	return sendStatus(ctx, t, bridge, reapplyApplyMethod, &rpc.ConfigApplyInput{
		Sections: []rpc.ConfigDiffSection{{Root: configRootTraffic}},
	})
}

func rollbackTraffic(ctx context.Context, t *testing.T, bridge *rpc.DirectBridge) {
	t.Helper()
	if failed := sendStatus(ctx, t, bridge, reapplyRollbackMethod, map[string]string{"transaction-id": "tx-1"}); failed != "" {
		t.Fatalf("rollback: %s", failed)
	}
}

func reapplyWarned() bool {
	return slices.ContainsFunc(report.Warnings(), func(issue report.Issue) bool {
		return issue.Source == trafficReportSource && issue.Code == codeDoctorTrafficReapply
	})
}

// VALIDATES: R-5 "Ze puts back everything it had configured": ReapplyBackend
// gives a restarted dataplane the running config, and only the backend that
// config selects.
// PREVENTS: a VPP restart that leaves traffic unpoliced until the next commit,
// and an apply of the running config to a backend it does not select.
func TestReapplyBackendAppliesTheRunningConfig(t *testing.T) {
	t.Cleanup(ResetBackendsForTest())
	made := registerHolding(t, reapplyBackendA, nil)

	code := driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: reapplySections(reapplyBackendA, "eth0")},
		func(context.Context, *rpc.DirectBridge) {
			b := made.latest(t)
			if err := ReapplyBackend("another-backend"); err != nil {
				t.Errorf("ReapplyBackend(another-backend) = %v, want nil", err)
			}
			if got := b.applies(); got != 1 {
				t.Errorf("Apply ran %d time(s) after another backend's restart, want 1 (the startup)", got)
			}
			if err := ReapplyBackend(reapplyBackendA); err != nil {
				t.Errorf("ReapplyBackend = %v, want nil", err)
			}
			if got := b.applies(); got != 2 {
				t.Errorf("Apply ran %d time(s) after the restart, want 2", got)
			}
			if got := b.holds(); got != "eth0" {
				t.Errorf("the restarted dataplane holds %q, want eth0", got)
			}
		})
	if code != 0 {
		t.Fatalf("engine exit code = %d, want 0", code)
	}

	if err := ReapplyBackend(reapplyBackendA); err != nil {
		t.Errorf("ReapplyBackend with no engine = %v, want nil", err)
	}
	if got := made.latest(t).applies(); got != 2 {
		t.Errorf("Apply ran %d time(s) in all, want 2: a stopped engine has nothing to put back", got)
	}
}

// VALIDATES: a dataplane restart with no traffic control configured does nothing.
// PREVENTS: a restart that programs a backend the operator never configured.
func TestReapplyBackendWithNoConfigDoesNothing(t *testing.T) {
	t.Cleanup(ResetBackendsForTest())
	made := registerHolding(t, reapplyBackendA, nil)
	if err := LoadBackend(reapplyBackendA); err != nil {
		t.Fatalf("load backend: %v", err)
	}

	driveTrafficLifecycle(t, &rpc.ConfigureInput{}, func(context.Context, *rpc.DirectBridge) {
		if err := ReapplyBackend(reapplyBackendA); err != nil {
			t.Errorf("ReapplyBackend = %v, want nil", err)
		}
	})
	if got := made.latest(t).applies(); got != 0 {
		t.Errorf("Apply ran %d time(s), want 0", got)
	}
}

// VALIDATES: a dataplane that refuses its traffic control back is reported under
// doctor-traffic-reapply, and the report goes when an apply succeeds.
// PREVENTS: a restarted dataplane that forwards unpoliced with nothing said, and
// a finding that outlives its repair.
func TestReapplyBackendReportsAFailureUntilItIsRepaired(t *testing.T) {
	t.Cleanup(ResetBackendsForTest())
	t.Cleanup(clearReapplyFailure)
	made := registerHolding(t, reapplyBackendA, nil)

	driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: reapplySections(reapplyBackendA, "eth0")},
		func(context.Context, *rpc.DirectBridge) {
			b := made.latest(t)
			b.setFail(errReapplyDataplane)
			if err := ReapplyBackend(reapplyBackendA); !errors.Is(err, errReapplyDataplane) {
				t.Errorf("ReapplyBackend = %v, want the dataplane's error", err)
			}
			if !reapplyWarned() {
				t.Errorf("no %s warning after a refused reapply", codeDoctorTrafficReapply)
			}
			b.setFail(nil)
			if err := ReapplyBackend(reapplyBackendA); err != nil {
				t.Errorf("ReapplyBackend after the repair = %v, want nil", err)
			}
			if reapplyWarned() {
				t.Errorf("the %s warning is still raised after a reapply that succeeded", codeDoctorTrafficReapply)
			}
		})
}

// VALIDATES: after a commit that is rolled back, a dataplane restart gets the
// config that runs, not the one that was refused.
// PREVENTS: a refused commit that a later VPP restart brings into force.
func TestReapplyBackendAfterARollbackAppliesTheEarlierConfig(t *testing.T) {
	t.Cleanup(ResetBackendsForTest())
	made := registerHolding(t, reapplyBackendA, nil)

	driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: reapplySections(reapplyBackendA, "eth0")},
		func(ctx context.Context, bridge *rpc.DirectBridge) {
			b := made.latest(t)
			if failed := commitTraffic(ctx, t, bridge, reapplySections(reapplyBackendA, "eth1")); failed != "" {
				t.Fatalf("apply: %s", failed)
			}
			if got := b.holds(); got != "eth1" {
				t.Fatalf("the dataplane holds %q after the commit, want eth1", got)
			}
			rollbackTraffic(ctx, t, bridge)
			if err := ReapplyBackend(reapplyBackendA); err != nil {
				t.Errorf("ReapplyBackend = %v, want nil", err)
			}
			if got := b.holds(); got != "eth0" {
				t.Errorf("the restarted dataplane holds %q, want eth0", got)
			}
		})
}

// VALIDATES: rolling back a commit that changed the backend loads the previous
// backend again with the previous config, and the next commit reaches it.
// PREVENTS: the previous config applied to the new backend, with the engine then
// taking the new backend for the previous one at every later commit.
func TestTrafficRollbackOfABackendChangeRestoresTheBackend(t *testing.T) {
	t.Cleanup(ResetBackendsForTest())
	madeA := registerHolding(t, reapplyBackendA, nil)
	madeB := registerHolding(t, reapplyBackendB, nil)

	driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: reapplySections(reapplyBackendA, "eth0")},
		func(ctx context.Context, bridge *rpc.DirectBridge) {
			if failed := commitTraffic(ctx, t, bridge, reapplySections(reapplyBackendB, "eth1")); failed != "" {
				t.Fatalf("apply: %s", failed)
			}
			replacement := madeB.latest(t)
			if got := replacement.holds(); got != "eth1" {
				t.Fatalf("the new backend holds %q, want eth1", got)
			}
			rollbackTraffic(ctx, t, bridge)

			assertTrafficBackend(t, madeA, "eth0")
			if got := replacement.holds(); got != "" {
				t.Errorf("the backend that was rolled back still holds %q, want nothing", got)
			}
			if !replacement.isClosed() {
				t.Error("the backend that was rolled back is not closed")
			}
			if err := ReapplyBackend(reapplyBackendA); err != nil {
				t.Errorf("ReapplyBackend = %v, want nil", err)
			}
			assertTrafficBackend(t, madeA, "eth0")

			if failed := commitTraffic(ctx, t, bridge, reapplySections(reapplyBackendA, "eth2")); failed != "" {
				t.Fatalf("apply after the rollback: %s", failed)
			}
			assertTrafficBackend(t, madeA, "eth2")
		})
}

// VALIDATES: a commit whose new backend refuses the config leaves the previous
// backend loaded with the previous config.
// PREVENTS: a refused commit that closes the running backend, and with it the
// traffic control that was in force.
func TestTrafficRefusedBackendChangeKeepsTheRunningBackend(t *testing.T) {
	t.Cleanup(ResetBackendsForTest())
	madeA := registerHolding(t, reapplyBackendA, nil)
	registerHolding(t, reapplyBackendB, errReapplyDataplane)

	driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: reapplySections(reapplyBackendA, "eth0")},
		func(ctx context.Context, bridge *rpc.DirectBridge) {
			failed := commitTraffic(ctx, t, bridge, reapplySections(reapplyBackendB, "eth1"))
			if !strings.Contains(failed, errReapplyDataplane.Error()) {
				t.Fatalf("apply answered %q, want the new backend's error", failed)
			}
			rollbackTraffic(ctx, t, bridge)
			assertTrafficBackend(t, madeA, "eth0")
		})
}

// VALIDATES: a commit whose backend could not put the previous config back
// (sdk.ErrRunningConfigLost) is rolled back to the config that ran before it.
// PREVENTS: a rollback that replays the undo of the commit before, and gives the
// dataplane a config from two commits back.
func TestTrafficRollbackOfALostConfigAppliesTheOneThatRan(t *testing.T) {
	t.Cleanup(ResetBackendsForTest())
	made := registerHolding(t, reapplyBackendA, nil)

	driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: reapplySections(reapplyBackendA, "eth0")},
		func(ctx context.Context, bridge *rpc.DirectBridge) {
			b := made.latest(t)
			if failed := commitTraffic(ctx, t, bridge, reapplySections(reapplyBackendA, "eth1")); failed != "" {
				t.Fatalf("apply: %s", failed)
			}
			b.setFail(sdk.RunningConfigLost(errReapplyDataplane, "", ""))
			failed := commitTraffic(ctx, t, bridge, reapplySections(reapplyBackendA, "eth2"))
			if !strings.Contains(failed, errReapplyDataplane.Error()) {
				t.Fatalf("apply answered %q, want the backend's error", failed)
			}
			b.setFail(nil)
			applies := b.applies()
			rollbackTraffic(ctx, t, bridge)
			if got := b.applies(); got != applies+1 {
				t.Errorf("the rollback made %d applies, want 1", got-applies)
			}
			assertTrafficBackend(t, made, "eth1")
		})
}

// VALIDATES: a commit whose new backend reports its config lost leaves the
// previous backend with the config it ran, through the rollback and through a
// later dataplane restart.
// PREVENTS: a rollback that replays the undo of the commit before on a backend
// that is closed, after which a dataplane restart brings back an older config.
func TestTrafficLostConfigOfANewBackendKeepsTheRunningConfig(t *testing.T) {
	t.Cleanup(ResetBackendsForTest())
	madeA := registerHolding(t, reapplyBackendA, nil)
	registerHolding(t, reapplyBackendB, sdk.RunningConfigLost(errReapplyDataplane, "", ""))

	driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: reapplySections(reapplyBackendA, "eth0")},
		func(ctx context.Context, bridge *rpc.DirectBridge) {
			if failed := commitTraffic(ctx, t, bridge, reapplySections(reapplyBackendA, "eth1")); failed != "" {
				t.Fatalf("apply: %s", failed)
			}
			failed := commitTraffic(ctx, t, bridge, reapplySections(reapplyBackendB, "eth2"))
			if !strings.Contains(failed, errReapplyDataplane.Error()) {
				t.Fatalf("apply answered %q, want the new backend's error", failed)
			}
			rollbackTraffic(ctx, t, bridge)
			assertTrafficBackend(t, madeA, "eth1")
			if err := ReapplyBackend(reapplyBackendA); err != nil {
				t.Errorf("ReapplyBackend = %v, want nil", err)
			}
			assertTrafficBackend(t, madeA, "eth1")
		})
}

// VALIDATES: a reapply that fails with a lost config names the cause and promises
// no rollback.
// PREVENTS: a doctor finding that tells the operator ze rolls a commit back when
// a dataplane restart, and no commit, made the apply.
func TestReapplyBackendPromisesNoRollback(t *testing.T) {
	t.Cleanup(ResetBackendsForTest())
	t.Cleanup(clearReapplyFailure)
	made := registerHolding(t, reapplyBackendA, nil)

	driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: reapplySections(reapplyBackendA, "eth0")},
		func(context.Context, *rpc.DirectBridge) {
			made.latest(t).setFail(sdk.RunningConfigLost(errReapplyDataplane, "", ""))
			err := ReapplyBackend(reapplyBackendA)
			if !errors.Is(err, errReapplyDataplane) {
				t.Fatalf("ReapplyBackend = %v, want the dataplane's error", err)
			}
			if strings.Contains(err.Error(), sdk.RunningConfigLostWhy) {
				t.Errorf("ReapplyBackend promises a rollback: %v", err)
			}
		})
}

// assertTrafficBackend checks that the loaded backend is the latest instance of
// made, still open, and holds the interfaces want names.
func assertTrafficBackend(t *testing.T, made *holdingFactory, want string) {
	t.Helper()
	b := made.latest(t)
	if got := GetBackend(); got != b {
		t.Fatalf("the loaded backend is %p, want %p", got, b)
	}
	if b.isClosed() {
		t.Error("the loaded backend is closed")
	}
	if got := b.holds(); got != want {
		t.Errorf("the loaded backend holds %q, want %q", got, want)
	}
}

// VALIDATES: an engine refused at Stage 1 leaves the running engine the one a
// dataplane restart reaches.
// PREVENTS: a refused second start after which a VPP restart puts nothing back.
func TestStage1AbortLeavesTheRunningEngineReachable(t *testing.T) {
	t.Cleanup(ResetBackendsForTest())
	live := &engineState{ctx: t.Context()}
	runningEngine.Store(live)
	t.Cleanup(func() { runningEngine.CompareAndSwap(live, nil) })

	if code := driveTrafficStage1Abort(t, true); code != 1 {
		t.Fatalf("runEngine exit code = %d, want 1", code)
	}
	if got := runningEngine.Load(); got != live {
		t.Errorf("the running engine is %p after another one was refused, want %p", got, live)
	}
}

// VALIDATES: an engine that stops during a reapply ends the reapply before it
// closes the backend.
// PREVENTS: a backend closed, and its state released, under an Apply in progress.
func TestEngineStopWaitsForAReapplyInProgress(t *testing.T) {
	t.Cleanup(ResetBackendsForTest())
	t.Cleanup(clearReapplyFailure)
	made := registerHolding(t, reapplyBackendA, nil)

	// How long the Apply stays after its context ended. An engine that does not
	// wait closes the backend within it.
	const lateFor = 100 * time.Millisecond
	entered := make(chan struct{})
	closedUnderApply := make(chan bool, 1)
	reapplied := make(chan struct{})

	driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: reapplySections(reapplyBackendA, "eth0")},
		func(ctx context.Context, _ *rpc.DirectBridge) {
			b := made.latest(t)
			b.setOnApply(func(applyCtx context.Context) {
				close(entered)
				<-applyCtx.Done()
				late := time.NewTimer(lateFor)
				defer late.Stop()
				<-late.C
				closedUnderApply <- b.isClosed()
			})
			go func() {
				defer close(reapplied)
				if err := ReapplyBackend(reapplyBackendA); err != nil {
					t.Errorf("ReapplyBackend = %v, want nil", err)
				}
			}()
			select {
			case <-entered:
			case <-ctx.Done():
				t.Fatal("the reapply never reached the backend")
			}
		})
	<-reapplied
	if <-closedUnderApply {
		t.Error("the engine closed the backend while a reapply was in progress")
	}
	if !made.latest(t).isClosed() {
		t.Error("the engine did not close its backend")
	}
}

func pendingTrafficWarned() bool {
	return slices.ContainsFunc(report.Warnings(), func(issue report.Issue) bool {
		return issue.Source == trafficReportSource && issue.Code == CodeDoctorTrafficPending
	})
}

// VALIDATES: AC-13 -- when a traffic backend answers ErrBackendNotReady at
// startup or at a commit, Ze records the configuration without waiting or
// failing, raises doctor-traffic-pending, applies it when ReapplyBackend runs
// after VPP connects (clearing doctor-traffic-pending), handles rollback while
// disconnected, and allows a commit leaving VPP to proceed immediately without
// being held by the disconnected VPP.
// PREVENTS: traffic-control commits hanging or failing while VPP is down, or
// leaving VPP blocked when VPP does not answer.
func TestTrafficWithoutVPPIsRecorded(t *testing.T) {
	t.Run("startup_and_commit_while_not_ready_apply_on_reconnect", func(t *testing.T) {
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)
		t.Cleanup(ResetBackendsForTest())
		made := registerHolding(t, reapplyBackendA, DataplaneUnreachable(ErrBackendNotReady))

		driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: reapplySections(reapplyBackendA, "eth0")},
			func(ctx context.Context, bridge *rpc.DirectBridge) {
				b := made.latest(t)
				if !pendingTrafficWarned() {
					t.Errorf("no %s warning after startup while backend not ready", CodeDoctorTrafficPending)
				}
				if got := b.holds(); got != "" {
					t.Errorf("not-ready backend applied %q, want nothing", got)
				}

				// Commit a new interface while still not ready: answers success immediately.
				if failed := commitTraffic(ctx, t, bridge, reapplySections(reapplyBackendA, "eth1")); failed != "" {
					t.Fatalf("commit while backend not ready failed: %s", failed)
				}
				if !pendingTrafficWarned() {
					t.Errorf("no %s warning after commit while backend not ready", CodeDoctorTrafficPending)
				}

				// Rollback of a queued commit while still not ready restores eth0 without failing.
				rollbackTraffic(ctx, t, bridge)
				if !pendingTrafficWarned() {
					t.Errorf("expected %s warning to remain while backend is still not ready", CodeDoctorTrafficPending)
				}

				// Commit eth2 while not ready, then VPP connects -> ReapplyBackend applies eth2 and clears pending.
				if failed := commitTraffic(ctx, t, bridge, reapplySections(reapplyBackendA, "eth2")); failed != "" {
					t.Fatalf("second commit while not ready failed: %s", failed)
				}
				b.setFail(nil)
				if err := ReapplyBackend(reapplyBackendA); err != nil {
					t.Fatalf("ReapplyBackend after reconnect: %v", err)
				}
				if got := b.holds(); got != "eth2" {
					t.Errorf("after reconnect backend holds %q, want eth2", got)
				}
				if pendingTrafficWarned() {
					t.Errorf("%s warning was not cleared after successful reapply", CodeDoctorTrafficPending)
				}
			})
	})

	t.Run("leaving_not_ready_backend_is_not_held_and_clears_pending", func(t *testing.T) {
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)
		t.Cleanup(ResetBackendsForTest())
		registerHolding(t, reapplyBackendA, DataplaneUnreachable(ErrBackendNotReady))
		madeB := registerHolding(t, reapplyBackendB, nil)

		driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: reapplySections(reapplyBackendA, "eth0")},
			func(ctx context.Context, bridge *rpc.DirectBridge) {
				if !pendingTrafficWarned() {
					t.Fatalf("expected %s warning after not-ready start", CodeDoctorTrafficPending)
				}
				if failed := commitTraffic(ctx, t, bridge, reapplySections(reapplyBackendB, "eth1")); failed != "" {
					t.Fatalf("commit leaving not-ready backend failed: %s", failed)
				}
				assertTrafficBackend(t, madeB, "eth1")
				if pendingTrafficWarned() {
					t.Errorf("%s warning survived after switching away from not-ready backend", CodeDoctorTrafficPending)
				}
				if !leftBehindReported() {
					t.Errorf("expected %s event when leaving not-ready backend", codeDoctorTrafficLeftBehind)
				}
			})
	})
}
