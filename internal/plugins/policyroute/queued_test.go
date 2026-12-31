// Design: docs/architecture/policyroute/policy-routing.md -- an install that waits for a filter restore
// Related: installer.go -- policyState.move, finish, settle and stop
// Related: installer_test.go -- fakeKernel

package policyroute

import (
	"errors"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/test/userns"
)

// restoringFirewall is a firewall registry over a fakeKernel whose writer a filter restore
// can own. While it does, a reconcile is queued, and only the switch of the restore writes.
type restoringFirewall struct {
	k          *fakeKernel
	registered []firewall.Table
	owned      bool
}

func (f *restoringFirewall) state() *policyState {
	return &policyState{
		openKernel: func() (policyKernel, error) { return f.k, nil },
		register:   func(tables []firewall.Table) error { f.registered = tables; return nil },
		reconcile: func() error {
			if f.owned {
				return errTablesQueued
			}
			return f.put(f.registered)
		},
	}
}

// put is one change of the ruleset in the kernel.
func (f *restoringFirewall) put(tables []firewall.Table) error {
	return f.k.write("ze_pr", func() { f.k.load(tables) })
}

// VALIDATES: while a filter restore owns the firewall, an install, an undo and a stop keep
// the rules and routes of both configurations, so each mark in the kernel leads to its own
// destination after every write, whether the restore succeeds, fails before or after its
// switch, or keeps the writer. The first tick after the reload with the writer free removes
// the old ones, and no tick during the reload does. An install that is applied removes them
// itself.
// PREVENTS: a queued install read as an applied one, whose removals leave the marks of the
// ruleset in the kernel with no rule.
func TestPolicyInstallQueuedByRestore(t *testing.T) {
	const a, b = "192.0.2.1", "192.0.2.2"
	oldLeads, newLeads := []string{a, "table 100"}, []string{b, "table 200"}
	oldPolicies, newPolicies := []PolicyRoute{steering("p", a, 100)}, []PolicyRoute{steering("p", b, 200)}

	// setup answers a kernel with the old policies, and a restore that has begun.
	setup := func(t *testing.T) (*restoringFirewall, *policyState, *policyInstall) {
		t.Helper()
		f := &restoringFirewall{k: newFakeKernel(a, b)}
		s := f.state()
		if err := s.install(oldPolicies, nil); err != nil {
			t.Fatal(err)
		}
		checkMeaning(t, f.k)
		f.owned = true
		s.beginReload()
		snap := s.snapshot()
		return f, s, snap
	}
	queue := func(t *testing.T, s *policyState) {
		t.Helper()
		if err := s.install(newPolicies, nil); err != nil {
			t.Fatalf("an install that is queued: %v", err)
		}
	}
	expect := func(t *testing.T, f *restoringFirewall, when string, rules int, leads []string) {
		t.Helper()
		if len(f.k.rules) != rules {
			t.Errorf("%s: the kernel holds rules %+v, want %d", when, f.k.rules, rules)
		}
		if got := slices.Sorted(maps.Values(f.k.leads())); !slices.Equal(got, leads) {
			t.Errorf("%s: the policies lead to %v, want %v", when, got, leads)
		}
	}
	end := func(f *restoringFirewall, s *policyState) {
		f.owned = false
		s.endReload()
	}

	t.Run("the restore succeeds", func(t *testing.T) {
		f, s, _ := setup(t)
		queue(t, s)
		expect(t, f, "queued", 4, oldLeads)
		if found := s.checkLeftPolicy(); len(found) != 0 {
			t.Errorf("findings while queued = %+v, want none", found)
		}
		if err := f.put(f.registered); err != nil {
			t.Fatal(err)
		}
		f.owned = false // The writer is free before the reload is over.

		// The worker takes a second tick only when it is done with the first.
		wake, tick := make(chan struct{}), make(chan time.Time)
		go s.repairOn(wake, tick)
		defer close(wake)
		look := func() { tick <- time.Time{}; tick <- time.Time{} }
		look()
		s.snapshot() // The lock is free once the second look has ended.
		expect(t, f, "a tick during the reload", 4, newLeads)
		s.endReload()
		look()
		s.snapshot()
		expect(t, f, "a tick after the reload", 2, newLeads)
		if len(f.k.routes) != 1 {
			t.Errorf("routes = %+v, want the new one", f.k.routes)
		}
	})

	t.Run("it fails before the switch", func(t *testing.T) {
		f, s, old := setup(t)
		queue(t, s)
		if err := s.undo(old); err != nil {
			t.Fatalf("an undo that is queued: %v", err)
		}
		expect(t, f, "undone", 4, oldLeads)
		end(f, s)
		s.settle()
		expect(t, f, "settled", 2, oldLeads)
	})

	t.Run("it fails after the switch", func(t *testing.T) {
		f, s, old := setup(t)
		before := slices.Clone(f.registered)
		queue(t, s)
		if err := f.put(f.registered); err != nil {
			t.Fatal(err)
		}
		if err := s.undo(old); err != nil {
			t.Fatal(err)
		}
		expect(t, f, "undone, with the new ruleset", 4, newLeads)
		if err := f.put(before); err != nil {
			t.Fatal(err)
		}
		expect(t, f, "the old ruleset is back", 4, oldLeads)
		end(f, s)
		s.settle()
		expect(t, f, "settled", 2, oldLeads)
	})

	t.Run("it keeps the writer", func(t *testing.T) {
		f, s, _ := setup(t)
		queue(t, s)
		s.endReload()
		for range 3 {
			s.settle()
		}
		expect(t, f, "still owned", 4, oldLeads)
	})

	t.Run("the plugin is removed", func(t *testing.T) {
		f, s, _ := setup(t)
		s.stop(true, true)
		expect(t, f, "removed", 2, oldLeads)
		s.removeLeftAtStart()
		expect(t, f, "a look for leftovers", 2, oldLeads)
		if err := f.put(f.registered); err != nil {
			t.Fatal(err)
		}
		end(f, s)
		s.settle()
		if f.k.table != nil || len(f.k.rules)+len(f.k.routes) != 0 {
			t.Errorf("still there: table %v, rules %+v, routes %+v", f.k.table, f.k.rules, f.k.routes)
		}
	})

	t.Run("the plugin starts again", func(t *testing.T) {
		f, s, _ := setup(t)
		queue(t, s)
		s.stop(false, true)
		expect(t, f, "stopped", 4, oldLeads)
		if err := s.install(newPolicies, nil); err != nil {
			t.Fatal(err)
		}
		// Both configurations are in the kernel already, so the start uses their numbers.
		expect(t, f, "started again", 4, oldLeads)
		end(f, s)
		s.settle()
		expect(t, f, "settled", 2, newLeads)
	})

	t.Run("the next install finishes it first", func(t *testing.T) {
		f, s, _ := setup(t)
		queue(t, s)
		end(f, s)
		if err := s.install(newPolicies, nil); err != nil {
			t.Fatal(err)
		}
		expect(t, f, "the same policies again", 2, newLeads)
	})

	t.Run("no restore", func(t *testing.T) {
		f, s, _ := setup(t)
		f.owned = false
		queue(t, s)
		expect(t, f, "applied", 2, newLeads)
	})
}

// VALIDATES: a commit that changes no policy is refused while the kernel refuses to take
// ze_pr back after an earlier failure, and succeeds once it does.
// PREVENTS: "policies unchanged" answered as a success over a ze_pr nobody knows.
func TestPolicyUnchangedInstallOverAnUncertainTable(t *testing.T) {
	const a, b = "192.0.2.1", "192.0.2.2"
	k := newFakeKernel(a, b)
	s := newFakeState(k)
	policies := []PolicyRoute{steering("p", a)}
	if err := s.install(policies, nil); err != nil {
		t.Fatal(err)
	}
	refused := errors.New("refused by the test")
	reconcile := s.reconcile
	s.reconcile = func() error { return refused }
	if err := s.install([]PolicyRoute{steering("p", b)}, nil); !errors.Is(err, errTablesUncertain) {
		t.Fatalf("install = %v, want %v", err, errTablesUncertain)
	}
	if err := s.install(policies, nil); !errors.Is(err, refused) {
		t.Errorf("an unchanged install over the uncertain table = %v, want the refusal", err)
	}
	s.reconcile = reconcile
	if err := s.install(policies, nil); err != nil {
		t.Errorf("an unchanged install once the kernel takes the table: %v", err)
	}
	if len(k.rules) != 1 || len(k.routes) != 1 {
		t.Errorf("the kernel holds rules %+v and routes %+v, want one of each", k.rules, k.routes)
	}
}

// VALIDATES: a queued answer of the firewall is told apart from an applied one, with the
// firewall of this process. On Linux that is the real nftables backend: the first reconcile
// loads it with no table too, to remove those of an old Ze (firewall.LegacySweepPending). So
// the test has a network namespace of its own. An ordinary user can read nftables only
// there, and as root the reconcile would delete the ze_ tables of the host.
// PREVENTS: production code that reads the nil of ApplyAll as applied.
//
// MUTATION: reconcileAnswer without the case of ReconcileApplied answers an error.
func TestReconcileTablesAnswersApplied(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	if err := reconcileTables(); err != nil {
		t.Errorf("with no backend and no table = %v, want nil", err)
	}
	if errors.Is(errTablesQueued, errTablesUncertain) {
		t.Error("a queued table reads as an uncertain one")
	}
}
