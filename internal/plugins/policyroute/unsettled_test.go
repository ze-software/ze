// Design: docs/architecture/policyroute/policy-routing.md -- what the worker and the next install put right
// Related: unsettled.go -- setUnsettled, markSettled, putTableBack
// Related: installer.go -- policyState
// Related: queued_test.go -- restoringFirewall

package policyroute

import (
	"bytes"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/slogutil"
)

var errRefusedByTest = errors.New("refused by the test")

// tickOnce runs the repair worker of s for one tick, up to its end.
func tickOnce(s *policyState) {
	wake, tick, done := make(chan struct{}), make(chan time.Time), make(chan struct{})
	go func() {
		s.repairOn(wake, tick)
		close(done)
	}()
	tick <- time.Time{}
	close(wake)
	<-done
}

// guardElements answers the elements of a set of the ze_pr in the kernel.
func guardElements(k *fakeKernel, name string) string {
	if k.table == nil {
		return "no table"
	}
	for _, set := range k.table.Sets {
		if set.Name == name {
			return setElementValues(set)
		}
	}
	return "no set"
}

// guardedState answers a state with one policy on a member of red, whose router address is
// 10.0.0.1.
func guardedState(t *testing.T) (*fakeKernel, *policyState) {
	t.Helper()
	k := newFakeKernel()
	k.router = map[string][]netip.Addr{"red": {netip.MustParseAddr("10.0.0.1")}}
	s := newFakeState(k)
	if err := s.install([]PolicyRoute{on(steering("p", 100), "eth1@red")}, nil); err != nil {
		t.Fatal(err)
	}
	k.writes = nil
	return k, s
}

func refuseElements(write string) error {
	if strings.Contains(write, " element ") {
		return errRefusedByTest
	}
	return nil
}

// daemonThat makes registry.DaemonStopping answer stopping for the length of a test.
func daemonThat(t *testing.T, stopping bool) {
	t.Helper()
	previous := registry.GetPluginServer()
	registry.SetPluginServer(&daemonServer{running: !stopping})
	t.Cleanup(func() { registry.SetPluginServer(previous) })
}

type daemonServer struct {
	registry.PluginServerAccessor
	running bool
}

func (d *daemonServer) Running() bool                     { return d.running }
func (*daemonServer) SetMetricsRegistry(metrics.Registry) {}

// VALIDATES: a tick gives a guard the address that no event announced, and clears the
// finding of a failed write; the finding names a look and not a reload. A tick with no
// guarded policy, or with no policy, does not open the kernel.
// PREVENTS: an address that stays out of the guard until the next address change, and a
// router that pays for guards it does not have.
func TestPolicyTickFillsTheGuards(t *testing.T) {
	k, s := guardedState(t)
	k.router["red"] = []netip.Addr{netip.MustParseAddr("10.0.0.2")}
	k.fail = refuseElements
	tickOnce(s)
	found := s.checkGuards()
	if len(found) != 1 || found[0].Fix != "ze show firewall ruleset" || !strings.Contains(found[0].Message, "every 5 seconds") {
		t.Fatalf("findings after a failed write = %+v, want one that says where to look", found)
	}
	k.fail = nil
	tickOnce(s)
	if got := guardElements(k, "member4_red"); got != "10.0.0.2" {
		t.Errorf("after a tick member4_red = %s, want 10.0.0.2", got)
	}
	if found := s.checkGuards(); len(found) != 0 {
		t.Errorf("findings after the tick = %+v, want none", found)
	}

	k = newFakeKernel("192.0.2.1")
	s = newFakeState(k)
	opened := 0
	s.openKernel = func() (policyKernel, error) { opened++; return k, nil }
	tickOnce(s)
	if err := s.install([]PolicyRoute{steering("p", "192.0.2.1", 100)}, nil); err != nil {
		t.Fatal(err)
	}
	opened = 0
	tickOnce(s)
	if opened != 0 {
		t.Errorf("a tick with no guarded policy opened the kernel %d times", opened)
	}
}

// VALIDATES: when a stop of the firewall plugin flushed ze_pr, an address change after it
// puts the table back with the new address, and a tick does when that failed. It stays out
// at a daemon stop, where the flush is meant.
// PREVENTS: a registration that takes policy routing out of the owners the firewall gives
// their tables back to, with nobody left to ask for ze_pr.
func TestPolicyTablePutBackAfterAFlush(t *testing.T) {
	flush := func(k *fakeKernel) {
		k.table = nil
		k.router["red"] = []netip.Addr{netip.MustParseAddr("10.0.0.2")}
	}

	t.Run("the daemon runs", func(t *testing.T) {
		daemonThat(t, false)
		k, s := guardedState(t)
		flush(k)
		k.fail = func(write string) error {
			if write == "ze_pr" {
				return errRefusedByTest
			}
			return nil
		}
		s.refreshGuards()
		if len(s.checkGuards()) != 1 {
			t.Error("a table that cannot be put back is not reported")
		}
		k.fail = nil
		tickOnce(s)
		if got := guardElements(k, "member4_red"); got != "10.0.0.2" {
			t.Errorf("member4_red = %s, want the table back with 10.0.0.2", got)
		}
		if found := s.checkGuards(); len(found) != 0 {
			t.Errorf("findings = %+v, want none", found)
		}
	})

	t.Run("a filter restore owns the firewall", func(t *testing.T) {
		k, s := guardedState(t)
		flush(k)
		s.reconcile = func() error { return errTablesQueued }
		s.refreshGuards()
		if found := s.checkGuards(); len(found) != 0 {
			t.Errorf("findings = %+v, want none: the restore asks for the table", found)
		}
	})

	t.Run("the daemon stops", func(t *testing.T) {
		daemonThat(t, true)
		k, s := guardedState(t)
		flush(k)
		s.refreshGuards()
		if k.table != nil {
			t.Error("ze_pr came back after the flush of the daemon stop")
		}
	})
}

// VALIDATES: a removal of the old rules that cannot start is logged once, however many
// ticks meet it, and is done when the kernel answers.
// PREVENTS: one warning every 5 seconds.
func TestPolicyRemovalFailureIsSaidOnce(t *testing.T) {
	var out bytes.Buffer
	previous := logger()
	setLogger(slogutil.LoggerWithOutput("policy.routes", "warn", &out))
	t.Cleanup(func() { setLogger(previous) })

	f := &restoringFirewall{k: newFakeKernel()}
	s := f.state()
	if err := s.install([]PolicyRoute{steering("p", 100)}, nil); err != nil {
		t.Fatal(err)
	}
	f.owned = true
	if err := s.install([]PolicyRoute{steering("p", 200)}, nil); err != nil {
		t.Fatal(err)
	}
	f.owned = false
	openKernel := s.openKernel
	s.openKernel = func() (policyKernel, error) { return nil, errRefusedByTest }
	for range 3 {
		s.settle()
	}
	if got := strings.Count(out.String(), "the earlier rules and routes stay"); got != 1 {
		t.Errorf("the failure is logged %d times, want once:\n%s", got, out.String())
	}
	s.openKernel = openKernel
	s.settle()
	if len(f.k.rules) != 1 {
		t.Errorf("rules = %+v, want the new one", f.k.rules)
	}
}

// VALIDATES: a look at the next-hop routes that keeps failing is logged once, whether the
// kernel does not answer or refuses the route, and once more after a look that succeeded.
// PREVENTS: one warning at each event of an interface.
// MUTATION: writeLostRoutes without its test of routeFailure turns the counts red, and one
// that never clears it turns the last count red.
func TestPolicyLostRouteFailureIsSaidOnce(t *testing.T) {
	const hop = "192.0.2.1"
	for name, set := range map[string]func(k *fakeKernel, failure error){
		"unread":  func(k *fakeKernel, failure error) { k.heldErr = failure },
		"refused": func(k *fakeKernel, failure error) { k.fail = func(string) error { return failure } },
	} {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			previous := logger()
			setLogger(slogutil.LoggerWithOutput("policy.routes", "warn", &out))
			t.Cleanup(func() { setLogger(previous) })
			k := newFakeKernel(hop)
			s := newFakeState(k)
			if err := s.install([]PolicyRoute{steering("p", hop)}, nil); err != nil {
				t.Fatal(err)
			}
			for round := 1; round <= 2; round++ {
				k.routes = nil
				set(k, errRefusedByTest)
				for range 3 {
					s.repair()
				}
				if got := strings.Count(out.String(), "not every lost route is written again"); got != round {
					t.Fatalf("the failure is logged %d times in round %d:\n%s", got, round, out.String())
				}
				set(k, nil)
				s.repair()
				if len(k.routes) != 1 {
					t.Fatalf("routes = %+v, want the lost one back", k.routes)
				}
			}
		})
	}
}

// VALIDATES: when the firewall refuses to remove ze_pr at a stop of this plugin alone, the
// rules and routes stay with it, and the worker removes them once it does. When the daemon
// stops they go at once, because no worker is left.
// PREVENTS: a ze_pr in the kernel whose marks have no rule.
func TestPolicyStopOverARefusedTable(t *testing.T) {
	setup := func(t *testing.T) (*fakeKernel, *policyState, func() error) {
		t.Helper()
		k := newFakeKernel("192.0.2.1")
		s := newFakeState(k)
		if err := s.install([]PolicyRoute{steering("p", "192.0.2.1")}, nil); err != nil {
			t.Fatal(err)
		}
		reconcile := s.reconcile
		s.reconcile = func() error { return errRefusedByTest }
		return k, s, reconcile
	}

	t.Run("the daemon runs", func(t *testing.T) {
		daemonThat(t, false)
		k, s, reconcile := setup(t)
		s.stop(false, true)
		s.settle()
		if len(k.rules) != 1 || len(k.routes) != 1 {
			t.Fatalf("rules %+v and routes %+v, want one of each beside ze_pr", k.rules, k.routes)
		}
		s.reconcile = reconcile
		s.settle()
		if k.table != nil || len(k.rules)+len(k.routes) != 0 {
			t.Errorf("still there: table %v, rules %+v, routes %+v", k.table, k.rules, k.routes)
		}
	})

	t.Run("the daemon stops", func(t *testing.T) {
		daemonThat(t, true)
		k, s, _ := setup(t)
		s.stop(false, true)
		if len(k.rules)+len(k.routes) != 0 {
			t.Errorf("rules %+v and routes %+v stay after the daemon", k.rules, k.routes)
		}
	})
}

// VALIDATES: a commit that changes no policy writes a next-hop route the kernel lost.
// PREVENTS: a commit answered as a success while the packets take the ordinary routes, on a
// router with no interface events.
func TestPolicyUnchangedCommitWritesALostRoute(t *testing.T) {
	const hop = "192.0.2.1"
	k := newFakeKernel(hop)
	s := newFakeState(k)
	policies := []PolicyRoute{steering("p", hop)}
	if err := s.install(policies, nil); err != nil {
		t.Fatal(err)
	}
	k.routes = nil
	if err := s.install(policies, nil); err != nil {
		t.Fatal(err)
	}
	if got := k.lead(s.current.result.IPRules[0].Mark); got != hop {
		t.Errorf("the packets go to %s, want %s", got, hop)
	}
}

// VALIDATES: an install fails, and changes no rule, when an address cannot be written to a
// set that is there, because the update of ze_pr keeps the elements of that set. An undo
// goes on and reports it.
// PREVENTS: a new guard that starts without an address of the router.
func TestPolicyInstallFailsOnAnUnwrittenGuard(t *testing.T) {
	k, s := guardedState(t)
	old := s.snapshot()
	rules := slices.Clone(k.rules)
	k.router["red"] = append(k.router["red"], netip.MustParseAddr("10.0.0.2"))
	k.fail = refuseElements
	next := []PolicyRoute{on(steering("p", 200), "eth1@red")}
	if err := s.install(next, nil); !errors.Is(err, errRefusedByTest) {
		t.Fatalf("install = %v, want the refusal", err)
	}
	if s.current != old || !slices.Equal(k.rules, rules) {
		t.Errorf("the refused install left rules %+v, want %+v", k.rules, rules)
	}

	k.fail = nil
	if err := s.install(next, nil); err != nil {
		t.Fatal(err)
	}
	k.router["red"] = append(k.router["red"], netip.MustParseAddr("10.0.0.3"))
	k.fail = refuseElements
	if err := s.undo(old); !errors.Is(err, errRefusedByTest) {
		t.Errorf("undo = %v, want the refusal, so the rollback is reported as incomplete", err)
	}
	if !slices.Equal(k.rules, rules) {
		t.Errorf("after the undo the rules are %+v, want %+v", k.rules, rules)
	}
}

// VALIDATES: while installs of two configurations with 500 next hops each wait for a filter
// restore, each new install of one of them takes the numbers it had. The same holds while
// the kernel refuses ze_pr.
// PREVENTS: a rejected restore that cannot install the earlier policies, because the
// numbers of both configurations are in use.
func TestPolicyUnsettledInstallsKeepTheirNumbers(t *testing.T) {
	first, second := manyHops(1, 500), manyHops(2, 500)
	kernel := func() *fakeKernel {
		k := newFakeKernel()
		for _, policy := range []PolicyRoute{first, second} {
			for i := range policy.Rules {
				k.reachable[policy.Rules[i].Action.NextHop] = true
			}
		}
		return k
	}

	t.Run("queued", func(t *testing.T) {
		f := &restoringFirewall{k: kernel()}
		s := f.state()
		if err := s.install([]PolicyRoute{first}, nil); err != nil {
			t.Fatal(err)
		}
		rules := slices.Clone(f.k.rules)
		f.owned = true
		for _, policy := range []PolicyRoute{second, first, second, first} {
			if err := s.install([]PolicyRoute{policy}, nil); err != nil {
				t.Fatalf("an install that is queued: %v", err)
			}
			if len(f.k.rules) != 1000 {
				t.Fatalf("the kernel holds %d rules, want the 500 of each configuration", len(f.k.rules))
			}
		}
		f.owned = false
		s.settle()
		if !slices.Equal(f.k.rules, rules) {
			t.Errorf("the kernel holds %d rules after the restore, want the first 500 as they were", len(f.k.rules))
		}
	})

	t.Run("uncertain", func(t *testing.T) {
		k := kernel()
		s := newFakeState(k)
		if err := s.install([]PolicyRoute{first}, nil); err != nil {
			t.Fatal(err)
		}
		s.reconcile = func() error { return errRefusedByTest }
		for range 3 {
			if err := s.install([]PolicyRoute{second}, nil); !errors.Is(err, errTablesUncertain) {
				t.Fatalf("install = %v, want %v", err, errTablesUncertain)
			}
		}
		if len(k.rules) != 1000 {
			t.Errorf("the kernel holds %d rules, want 1000", len(k.rules))
		}
	})
}

// VALIDATES: each answer of the firewall has its own meaning here, and one that says
// nothing is an error.
// PREVENTS: an unknown answer read as applied, whose removals would follow.
func TestReconcileAnswerOfEachResult(t *testing.T) {
	for _, test := range []struct {
		result firewall.ReconcileResult
		err    error
		want   error
	}{
		{firewall.ReconcileApplied, nil, nil},
		{firewall.ReconcileQueued, nil, errTablesQueued},
		{firewall.ReconcileUnspecified, nil, errReconcileUnknown},
		{firewall.ReconcileUnspecified, errRefusedByTest, errRefusedByTest},
	} {
		if got := reconcileAnswer(test.result, test.err); !errors.Is(got, test.want) {
			t.Errorf("result %d, error %v: %v, want %v", test.result, test.err, got, test.want)
		}
	}
}
