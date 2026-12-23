// Design: docs/architecture/ddos/cp-survival-5-detect-0-umbrella.md -- what a drop rule the firewall did not take leaves behind
// Related: drop.go -- installDrop, removeMitigation, retryWaiting
// Related: stale_table_test.go -- sweepBackend

package local

import (
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/ddosevent"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

var errDataplaneRefused = errors.New("the data plane refused the tables")

// useFirewall runs the test against the real firewall registry over a memory
// backend, and publishes a responder whose clock the test moves.
func useFirewall(t *testing.T) (r *responder, b *sweepBackend, advance func(time.Duration)) {
	t.Helper()
	b, name := newSweepBackend(t)
	if err := firewall.LoadBackend(name); err != nil {
		t.Fatalf("LoadBackend: %v", err)
	}
	r = newResponder(enforcing(), nil)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	r.now = func() time.Time { return now }
	publishResponder(t, r)
	return r, b, func(d time.Duration) { now = now.Add(d) }
}

func coarse() ddosevent.VectorTuple {
	return ddosevent.VectorTuple{DstPrefix: netip.MustParsePrefix("10.0.0.1/32")}
}

func narrow() ddosevent.VectorTuple {
	target := coarse()
	target.Proto = 17
	return target
}

// heldMatches is the number of matches of the drop term the backend holds, or -1
// when it holds no drop. The narrow drop has more than the coarse one.
func heldMatches(t *testing.T, b *sweepBackend) int {
	t.Helper()
	tables, err := b.ListTables()
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range tables {
		if table.Name == tableName {
			return len(table.Chains[0].Terms[0].Matches)
		}
	}
	return -1
}

// reconcile applies the registry as any other firewall owner does.
func reconcile(t *testing.T) {
	t.Helper()
	if err := firewall.ApplyAll(); err != nil {
		t.Fatalf("the reconcile of another owner failed: %v", err)
	}
}

func shown(t *testing.T) plugin.Map {
	t.Helper()
	resp, err := handleShowDdosLocal(nil, commandtest.Args())
	if err != nil {
		t.Fatal(err)
	}
	data, ok := resp.Data.(plugin.Map)
	if !ok {
		t.Fatalf("Data is %T, want plugin.Map", resp.Data)
	}
	return data
}

func requireShown(t *testing.T, active bool, waiting any) {
	t.Helper()
	if data := shown(t); data["active"] != active || data["waiting"] != waiting {
		t.Errorf("show ddos local answers %v, want active=%v waiting=%v", data, active, waiting)
	}
}

func requireWaitingTarget(t *testing.T, want ddosevent.VectorTuple) {
	t.Helper()
	if got := shown(t)["waiting-target"]; got != want {
		t.Errorf("show ddos local says that Ze tries %+v, want %+v", got, want)
	}
}

func requireFinding(t *testing.T, r *responder, want bool) {
	t.Helper()
	findings, err := answerDropCheck(dropCheck, r)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(findings) == 1; got != want {
		t.Errorf("doctor findings = %+v, want one: %v", findings, want)
	}
}

// VALIDATES: a refused narrowing keeps the drop already installed, in the kernel, in
// the registry and in what show reports, and the doctor names the refusal.
// PREVENTS: the refusal of a second rule leaving the attack with none.
func TestRefusedNarrowingKeepsTheDrop(t *testing.T) {
	r, b, _ := useFirewall(t)
	r.onDetected(&ddosevent.AttackDetected{Target: coarse()})
	before := heldMatches(t, b)
	if before < 0 {
		t.Fatal("setup: the first drop was not installed")
	}

	b.failReconcile(1, errDataplaneRefused)
	r.onCharacterized(&ddosevent.AttackCharacterized{Target: narrow()})

	requireShown(t, true, nil)
	if target := shown(t)["target"]; target != coarse() {
		t.Errorf("show names the drop %+v, want the one the kernel holds %+v", target, coarse())
	}
	requireFinding(t, r, true)
	reconcile(t)
	if got := heldMatches(t, b); got != before {
		t.Errorf("after the next reconcile the drop has %d matches, want the previous drop with %d", got, before)
	}

	r.onCleared(&ddosevent.AttackCleared{})
	requireShown(t, false, nil)
	requireFinding(t, r, false)
	if got := heldMatches(t, b); got >= 0 {
		t.Error("the clear left the drop in the kernel")
	}
}

// VALIDATES: a first drop the firewall refuses, as it does when another owner's table
// is wrong, is not registered and not reported active, and is tried again.
// PREVENTS: the refused rule failing every later firewall commit, and one refusal
// leaving the whole attack without a drop.
func TestRefusedFirstDropIsRetried(t *testing.T) {
	r, b, advance := useFirewall(t)
	b.failReconcile(1, errDataplaneRefused)
	r.onDetected(&ddosevent.AttackDetected{Target: coarse()})

	requireShown(t, false, "install")
	requireFinding(t, r, true)
	reconcile(t)
	if got := heldMatches(t, b); got >= 0 {
		t.Fatal("the refused drop stayed registered, and the next reconcile installed it")
	}

	r.enforceMaxDuration()
	requireShown(t, false, "install") // Not due yet.
	advance(dropRetryInterval)
	r.enforceMaxDuration()
	requireShown(t, true, nil)
	requireFinding(t, r, false)
	if heldMatches(t, b) < 0 {
		t.Error("the retry installed no drop")
	}
}

// VALIDATES: a drop the kernel did not confirm is applied once, is not reported
// active, and is still withdrawn when the attack clears.
// PREVENTS: a second deadline in the event handler, and a registered rule nobody owns.
func TestUnconfirmedDropIsOwned(t *testing.T) {
	r, b, _ := useFirewall(t)
	b.failReconcile(1, firewall.ErrKernelTimeout)
	r.onDetected(&ddosevent.AttackDetected{Target: coarse()})

	if heldMatches(t, b) >= 0 {
		t.Fatal("the handler applied a second time after a timeout")
	}
	requireShown(t, false, "install")
	reconcile(t)
	if heldMatches(t, b) < 0 {
		t.Fatal("the unconfirmed drop did not stay registered")
	}

	r.onCleared(&ddosevent.AttackCleared{})
	requireShown(t, false, nil)
	if heldMatches(t, b) >= 0 {
		t.Error("the clear left the drop in the kernel")
	}
}

// VALIDATES: a removal that the kernel refused or did not confirm stays with the
// responder and is tried again, across a config apply too, and show says so.
// PREVENTS: show answering that no drop is active while the victim stays blocked.
func TestFailedRemovalIsRetried(t *testing.T) {
	for _, failure := range []error{errDataplaneRefused, firewall.ErrKernelTimeout, firewall.ErrApplyUnconfirmed} {
		t.Run(failure.Error(), func(t *testing.T) {
			r, b, advance := useFirewall(t)
			r.onDetected(&ddosevent.AttackDetected{Target: coarse()})
			b.failReconcile(1, failure)
			r.onCleared(&ddosevent.AttackCleared{})
			requireShown(t, true, "removal")
			requireFinding(t, r, true)

			next := replaceResponder(enforcing(), nil, r, true)
			requireShown(t, true, "removal")
			next.enforceMaxDuration()
			if heldMatches(t, b) < 0 {
				t.Fatal("the removal was tried again before it was due")
			}
			advance(dropRetryInterval)
			next.enforceMaxDuration()
			requireShown(t, false, nil)
			requireFinding(t, next, false)
			if heldMatches(t, b) >= 0 {
				t.Error("the retry left the drop in the kernel")
			}
		})
	}
}

// VALIDATES: an attack detected while an old removal waits starts its own cap.
// PREVENTS: the cap of the old drop removing the new one on the next tick.
func TestNewDropAfterAFailedRemovalStartsItsOwnCap(t *testing.T) {
	r, b, advance := useFirewall(t)
	r.onDetected(&ddosevent.AttackDetected{Target: coarse()})
	advance(time.Hour)
	b.failReconcile(1, errDataplaneRefused)
	r.enforceMaxDuration()
	requireShown(t, true, "removal")

	r.onDetected(&ddosevent.AttackDetected{Target: narrow()})
	r.enforceMaxDuration()
	requireShown(t, true, nil)
	if heldMatches(t, b) < 0 {
		t.Error("the new drop was removed by the cap of the old one")
	}
}

// VALIDATES: a drop refused while an old removal waits is tried again until the firewall
// takes it, and the old drop is never registered again, also after a second refusal and
// a config apply.
// PREVENTS: the removal taking the place of the new attack, which then gets no drop.
// MUTATION: dropWasRefused that reads r.active in place of r.fallback turns this red.
func TestRefusedDropAfterAFailedRemovalIsRetried(t *testing.T) {
	r, b, advance := useFirewall(t)
	r.onDetected(&ddosevent.AttackDetected{Target: coarse()})
	b.failReconcile(1, errDataplaneRefused)
	r.onCleared(&ddosevent.AttackCleared{})
	requireShown(t, true, "removal")

	b.failReconcile(1, errDataplaneRefused)
	r.onDetected(&ddosevent.AttackDetected{Target: narrow()})
	requireShown(t, false, "install")
	requireWaitingTarget(t, narrow())
	if heldMatches(t, b) >= 0 {
		t.Error("the old drop is still in the kernel, and nothing wants it")
	}

	r = replaceResponder(enforcing(), nil, r, true)
	b.failReconcile(1, errDataplaneRefused)
	advance(dropRetryInterval)
	r.enforceMaxDuration()
	requireShown(t, false, "install")
	requireWaitingTarget(t, narrow())
	reconcile(t)
	if got := heldMatches(t, b); got >= 0 {
		t.Errorf("a drop with %d matches is registered after the second refusal, want none", got)
	}

	advance(dropRetryInterval)
	r.enforceMaxDuration()
	requireShown(t, true, nil)
	if target := shown(t)["target"]; target != narrow() {
		t.Errorf("show names the drop %+v, want that of the new attack %+v", target, narrow())
	}
}

// VALIDATES: after a loss of the kernel's rules, a repair that failed or that waits behind
// a filter restore confirms neither an install nor a removal, and both are tried again.
// PREVENTS: show and the doctor reporting the rules as back while nothing reached the kernel.
// MUTATION: publishDrop that ignores ReconcileQueued turns the "queued" cases red.
func TestUnrepairedLossConfirmsNothing(t *testing.T) {
	for name, repair := range map[string]struct {
		result firewall.ReconcileResult
		err    error
	}{
		"queued": {firewall.ReconcileQueued, nil},
		"failed": {firewall.ReconcileUnspecified, errDataplaneRefused},
	} {
		lose := func(t *testing.T) (*responder, *sweepBackend, func(time.Duration)) {
			t.Helper()
			r, b, advance := useFirewall(t)
			r.onDetected(&ddosevent.AttackDetected{Target: coarse()})
			reconcileAll = func() (firewall.ReconcileResult, error) { return repair.result, repair.err }
			b.failReconcile(1, sdk.ErrRunningConfigLost)
			return r, b, advance
		}
		t.Run(name+" at an install", func(t *testing.T) {
			r, _, advance := lose(t)
			r.onCharacterized(&ddosevent.AttackCharacterized{Target: narrow()})
			requireShown(t, false, "install")
			requireFinding(t, r, true)
			advance(dropRetryInterval)
			r.enforceMaxDuration()
			requireShown(t, true, nil)
		})
		t.Run(name+" at a removal", func(t *testing.T) {
			r, b, advance := lose(t)
			r.onCleared(&ddosevent.AttackCleared{})
			requireShown(t, true, "removal")
			requireFinding(t, r, true)
			advance(dropRetryInterval)
			r.enforceMaxDuration()
			requireShown(t, false, nil)
			if heldMatches(t, b) >= 0 {
				t.Error("the retry left the drop in the kernel")
			}
		})
	}
}

// VALIDATES: a drop published while no backend is loaded waits and names its own target,
// because the registry keeps it, and it is confirmed once a backend is there.
// PREVENTS: show naming the old drop as the outcome while the next reconcile installs the
// new one. TestApplyTablesKeepsWhatWasNotRefused proves that ApplyTables keeps the tables.
// MUTATION: publishDrop without its test of firewallBackend turns this red.
func TestDropWithoutABackendWaits(t *testing.T) {
	r, b, advance := useFirewall(t)
	r.onDetected(&ddosevent.AttackDetected{Target: coarse()})
	before := heldMatches(t, b)

	// Closing the real backend would load the kernel's own on Linux.
	applyTables = func(owner string, tables []firewall.Table) (firewall.ReconcileResult, error) {
		if err := firewall.RegisterTables(owner, tables); err != nil {
			t.Error(err)
		}
		return firewall.ReconcileUnspecified, errors.New("firewall backend not loaded")
	}
	firewallBackend = func() firewall.Backend { return nil }
	r.onCharacterized(&ddosevent.AttackCharacterized{Target: narrow()})
	requireShown(t, true, "install")
	requireWaitingTarget(t, narrow())
	requireFinding(t, r, true)

	reconcile(t)
	if got := heldMatches(t, b); got <= before {
		t.Errorf("the next reconcile installed a drop with %d matches, want the narrow one with more than %d", got, before)
	}
	applyTables, firewallBackend = productionApplyTables, productionFirewallBackend
	advance(dropRetryInterval)
	r.enforceMaxDuration()
	requireShown(t, true, nil)
	if target := shown(t)["target"]; target != narrow() {
		t.Errorf("show names the drop %+v, want the one installed %+v", target, narrow())
	}
}

// otherVictim is a coarse drop for another address than coarse.
func otherVictim() ddosevent.VectorTuple {
	return ddosevent.VectorTuple{DstPrefix: netip.MustParsePrefix("10.0.0.2/32")}
}

// heldHook is the hook of the drop the backend holds, and whether it holds one.
func heldHook(t *testing.T, b *sweepBackend) (firewall.ChainHook, bool) {
	t.Helper()
	tables, err := b.ListTables()
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range tables {
		if table.Name == tableName {
			return table.Chains[0].Hook, true
		}
	}
	return 0, false
}

// VALIDATES: a refused drop for another victim, or on another hook, is tried again until
// the firewall takes it, and the drop before it leaves the kernel.
// PREVENTS: the drop of an earlier attack passing for the fallback of a new one, which
// then gets no drop and no retry.
// MUTATION: installDrop without its test of changesTheDrop turns this red.
func TestRefusedDropForAnotherAttackIsRetried(t *testing.T) {
	for name, next := range map[string]*ddosevent.AttackDetected{
		"another victim": {Target: otherVictim(), Direction: ddosevent.DirectionLocal},
		"another hook":   {Target: coarse(), Direction: ddosevent.DirectionRemote},
	} {
		t.Run(name, func(t *testing.T) {
			r, b, advance := useFirewall(t)
			r.cfg.ForwardMitigation = true
			r.onDetected(&ddosevent.AttackDetected{Target: coarse(), Direction: ddosevent.DirectionLocal})
			b.failReconcile(1, errDataplaneRefused)
			r.onDetected(next)
			requireShown(t, false, "install")
			requireWaitingTarget(t, next.Target)
			if heldMatches(t, b) >= 0 {
				t.Error("the drop of the earlier attack is still in the kernel")
			}

			advance(dropRetryInterval)
			r.enforceMaxDuration()
			requireShown(t, true, nil)
			if target := shown(t)["target"]; target != next.Target {
				t.Errorf("show names the drop %+v, want that of the new attack %+v", target, next.Target)
			}
		})
	}
}

// VALIDATES: when the kernel lost its rules at the drop for another victim, the drop of
// the earlier attack does not come back with the reconcile of another owner.
// PREVENTS: a victim blocked again by a rule nobody wants, while show says none is active.
func TestLossAtAnotherVictimForgetsTheEarlierDrop(t *testing.T) {
	r, b, _ := useFirewall(t)
	r.onDetected(&ddosevent.AttackDetected{Target: coarse()})
	reconcileAll = func() (firewall.ReconcileResult, error) {
		return firewall.ReconcileUnspecified, errDataplaneRefused
	}
	b.failReconcile(1, sdk.ErrRunningConfigLost)
	r.onDetected(&ddosevent.AttackDetected{Target: otherVictim()})
	requireShown(t, false, "install")
	requireWaitingTarget(t, otherVictim())
	reconcile(t)
	if heldMatches(t, b) >= 0 {
		t.Error("the next reconcile installed the drop of the earlier attack")
	}
}

// VALIDATES: the cap of a refused drop counts from the moment the kernel takes it.
// PREVENTS: the cap ending the retries of a drop that never went in, which leaves the
// attack without one.
// MUTATION: dropWasRefused that calls startClock turns this red.
func TestCapOfARefusedDropCountsFromItsInstall(t *testing.T) {
	r, b, advance := useFirewall(t)
	const cap15 = 15 * time.Second
	r.cfg.MaxMitigationDuration = int(cap15 / time.Second)
	b.failReconcile(1, errDataplaneRefused)
	r.onDetected(&ddosevent.AttackDetected{Target: coarse()})
	b.failReconcile(1, errDataplaneRefused)
	advance(dropRetryInterval)
	r.enforceMaxDuration()

	advance(dropRetryInterval) // 20 seconds after the detection.
	r.enforceMaxDuration()
	requireShown(t, true, nil)
	advance(cap15 - time.Second)
	r.enforceMaxDuration()
	requireShown(t, true, nil)
	advance(time.Second)
	r.enforceMaxDuration()
	requireShown(t, false, nil)
}

// VALIDATES: the cap of a drop the kernel did not confirm counts from the attempt.
// PREVENTS: a drop that the kernel holds unseen outliving its cap.
// MUTATION: installDrop without its call of startClock turns this red.
func TestCapOfAnUnconfirmedDropCountsFromTheAttempt(t *testing.T) {
	r, b, advance := useFirewall(t)
	r.cfg.MaxMitigationDuration = 5
	b.failReconcile(1, firewall.ErrKernelTimeout)
	r.onDetected(&ddosevent.AttackDetected{Target: coarse()})
	advance(5 * time.Second)
	r.enforceMaxDuration()
	requireShown(t, false, nil)
	reconcile(t)
	if heldMatches(t, b) >= 0 {
		t.Error("the drop is still registered after its cap")
	}
}

// VALIDATES: a drop for another victim starts its own cap.
// PREVENTS: the age of an earlier drop removing the new one on the next tick.
func TestDropForAnotherVictimStartsItsOwnCap(t *testing.T) {
	r, _, advance := useFirewall(t) // The cap is one hour.
	r.onDetected(&ddosevent.AttackDetected{Target: coarse()})
	advance(time.Hour - time.Second)
	r.onDetected(&ddosevent.AttackDetected{Target: otherVictim()})
	advance(time.Second)
	r.enforceMaxDuration()
	requireShown(t, true, nil)
}

// VALIDATES: `forward-mitigation false` takes a FORWARD drop out of the kernel at the
// commit, also while an INPUT drop waits to replace it, and that INPUT drop stays wanted.
// PREVENTS: the hook of the waiting drop hiding the FORWARD one that is active.
// MUTATION: stopForwardDrop that returns while an INPUT drop waits turns this red.
func TestForwardDropEndsWhileAnIngressDropWaits(t *testing.T) {
	for name, refused := range map[string]bool{"the firewall takes the INPUT drop": false, "it refuses the INPUT drop": true} {
		t.Run(name, func(t *testing.T) {
			r, b, _ := useFirewall(t)
			r.cfg.ForwardMitigation = true
			r.onDetected(&ddosevent.AttackDetected{Target: coarse(), Direction: ddosevent.DirectionRemote})
			b.failReconcile(1, firewall.ErrKernelTimeout)
			r.onDetected(&ddosevent.AttackDetected{Target: otherVictim(), Direction: ddosevent.DirectionLocal})
			if hook, held := heldHook(t, b); !held || hook != firewall.HookForward {
				t.Fatalf("setup: the kernel must hold the FORWARD drop, held=%v hook=%v", held, hook)
			}

			if refused {
				b.failReconcile(1, errDataplaneRefused)
			}
			replaceResponder(enforcing(), nil, r, true) // forward-mitigation is false in it.
			hook, held := heldHook(t, b)
			if refused {
				if held {
					t.Errorf("the kernel holds a drop on hook %v, want none", hook)
				}
				requireShown(t, false, "install")
				requireWaitingTarget(t, otherVictim())
				return
			}
			if !held || hook != firewall.HookInput {
				t.Errorf("the kernel holds held=%v hook=%v, want the INPUT drop", held, hook)
			}
			requireShown(t, true, nil)
		})
	}
}

// VALIDATES: a drop whose backend was closed since leaves the kernel when the attack
// clears, although the backend loaded next does not know the table.
// PREVENTS: a removal reported as done that reached no kernel.
// MUTATION: withdrawDrop that only calls publishDrop turns this red.
func TestRemovalAfterTheBackendClosedReachesTheKernel(t *testing.T) {
	r, b, _ := useFirewall(t)
	r.onDetected(&ddosevent.AttackDetected{Target: coarse()})
	name := firewall.ActiveBackendName()
	if err := firewall.CloseBackend(); err != nil {
		t.Fatal(err)
	}
	b.applied = make(map[string]bool) // A backend loaded again starts with none.

	// Stands in for the default backend, which on Linux is the kernel's own.
	applyTables = func(owner string, tables []firewall.Table) (firewall.ReconcileResult, error) {
		if tables != nil && firewall.GetBackend() == nil {
			if err := firewall.LoadBackend(name); err != nil {
				t.Error(err)
			}
		}
		return productionApplyTables(owner, tables)
	}
	r.onCleared(&ddosevent.AttackCleared{})
	if heldMatches(t, b) >= 0 {
		t.Error("the clear left the drop in the kernel")
	}
	requireShown(t, false, nil)
}

// VALIDATES: a removal that fails on a backend loaded since the drop went in is completed
// by the retry, although that backend did not apply the table.
// PREVENTS: a retry reported as done that leaves the victim blocked with no owner.
// MUTATION: withdrawDrop that asks only whether a backend is loaded turns this red.
func TestRetriedRemovalOnANewBackendReachesTheKernel(t *testing.T) {
	r, b, advance := useFirewall(t)
	r.onDetected(&ddosevent.AttackDetected{Target: coarse()})
	inKernel, err := b.ListTables()
	if err != nil {
		t.Fatal(err)
	}
	next, name := newSweepBackend(t)
	for _, table := range inKernel {
		next.plant(table)
	}
	if err := firewall.LoadBackend(name); err != nil {
		t.Fatal(err)
	}

	next.failReconcile(1, errDataplaneRefused)
	r.onCleared(&ddosevent.AttackCleared{})
	requireShown(t, true, "removal")
	if heldMatches(t, next) < 0 {
		t.Fatal("setup: the failed removal must leave the drop in the kernel")
	}
	advance(dropRetryInterval)
	r.enforceMaxDuration()
	requireShown(t, false, nil)
	if heldMatches(t, next) >= 0 {
		t.Error("the retry left the drop in the kernel")
	}
}

// VALIDATES: a drop that met no backend waits, also when another owner loads one before
// this responder looks.
// PREVENTS: show naming the old drop as the outcome while the registry holds the new one.
// MUTATION: publishDrop that asks firewallBackend only after applyTables turns this red.
func TestDropWaitsWhenAnotherOwnerLoadsTheBackend(t *testing.T) {
	r, _, _ := useFirewall(t)
	r.onDetected(&ddosevent.AttackDetected{Target: coarse()})
	var loaded firewall.Backend
	firewallBackend = func() firewall.Backend { return loaded }
	applyTables = func(owner string, tables []firewall.Table) (firewall.ReconcileResult, error) {
		if err := firewall.RegisterTables(owner, tables); err != nil {
			t.Error(err)
		}
		loaded = &sweepBackend{}
		return firewall.ReconcileUnspecified, errors.New("firewall backend not loaded")
	}
	r.onCharacterized(&ddosevent.AttackCharacterized{Target: narrow()})
	requireShown(t, true, "install")
	requireWaitingTarget(t, narrow())
}

// VALIDATES: after a narrowing the kernel did not confirm, a refused retry goes back to
// the wide drop, which is the one registered then.
// PREVENTS: the refused narrow rule staying registered, which fails every later firewall
// commit, and the attack left with no drop.
func TestRefusedRetryOfAnUnconfirmedNarrowingRegistersTheWideDrop(t *testing.T) {
	r, b, advance := useFirewall(t)
	r.onDetected(&ddosevent.AttackDetected{Target: coarse()})
	before := heldMatches(t, b)
	b.failReconcile(1, firewall.ErrKernelTimeout)
	r.onCharacterized(&ddosevent.AttackCharacterized{Target: narrow()})
	requireWaitingTarget(t, narrow())

	b.failReconcile(1, errDataplaneRefused)
	advance(dropRetryInterval)
	r.enforceMaxDuration()
	requireShown(t, true, "install")
	requireWaitingTarget(t, coarse())
	reconcile(t)
	if got := heldMatches(t, b); got != before {
		t.Errorf("the registry holds a drop with %d matches, want the wide one with %d", got, before)
	}
}

// VALIDATES: after a loss that was not repaired, a refused retry of the narrower drop goes
// back to the wider one, which stays registered and is applied again.
// PREVENTS: the refusal of a narrower rule leaving the attack with none.
// MUTATION: dropWasRefused that reads r.active in place of r.fallback turns this red.
func TestRefusedRetryAfterALossKeepsTheWiderDrop(t *testing.T) {
	r, b, advance := useFirewall(t)
	r.onDetected(&ddosevent.AttackDetected{Target: coarse()})
	before := heldMatches(t, b)

	reconcileAll = func() (firewall.ReconcileResult, error) {
		return firewall.ReconcileUnspecified, errDataplaneRefused
	}
	b.failReconcile(1, sdk.ErrRunningConfigLost)
	r.onCharacterized(&ddosevent.AttackCharacterized{Target: narrow()})
	requireShown(t, false, "install")
	requireWaitingTarget(t, narrow())

	b.failReconcile(1, errDataplaneRefused)
	advance(dropRetryInterval)
	r.enforceMaxDuration()
	requireShown(t, false, "install")
	requireWaitingTarget(t, coarse())
	reconcile(t)
	if got := heldMatches(t, b); got != before {
		t.Errorf("the next reconcile left a drop with %d matches, want the wider one with %d", got, before)
	}

	advance(dropRetryInterval)
	r.enforceMaxDuration()
	requireShown(t, true, nil)
	if target := shown(t)["target"]; target != coarse() {
		t.Errorf("show names the drop %+v, want the wider one %+v", target, coarse())
	}
}
