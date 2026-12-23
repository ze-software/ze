// Design: docs/architecture/policyroute/policy-routing.md -- what a stop leaves, and the start that follows it
// Related: installer.go -- policyState.stop
// Related: rules_diff.go -- replaceRules, undoAutoRoutes

package policyroute

import (
	"errors"
	"net/netip"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/firewall"
)

// keptTables is a firewall backend that remembers the tables it was last given.
type keptTables struct{ names []string }

func (b *keptTables) Apply(desired []firewall.Table) error {
	b.names = nil
	for i := range desired {
		b.names = append(b.names, desired[i].Name)
	}
	return nil
}

func (*keptTables) ListTables() ([]firewall.Table, error)                { return nil, nil }
func (*keptTables) GetCounters(string) ([]firewall.ChainCounters, error) { return nil, nil }
func (*keptTables) Close() error                                         { return nil }

// VALIDATES: a daemon stop under flush-on-shutdown false leaves ze_pr, and a
// removal by a reload withdraws it whatever the option says.
// PREVENTS: a one-shot run losing its policy routes as it exits, and a removed
// plugin leaving its table behind while the daemon lives on.
func TestWithdrawOnStopFollowsTheStopAndTheOption(t *testing.T) {
	const backendName = "policyroute-stop"
	backend := &keptTables{}
	if err := firewall.RegisterBackend(backendName, func() (firewall.Backend, error) { return backend, nil }); err != nil {
		t.Fatal(err)
	}
	if err := firewall.LoadBackend(backendName); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := firewall.RegisterTables("policy-routes", nil); err != nil {
			t.Error(err)
		}
		if err := firewall.CloseBackend(); err != nil {
			t.Error(err)
		}
	})

	for _, test := range []struct {
		name           string
		removed, flush bool
		stays          bool
	}{
		{name: "daemon stop, flush", flush: true},
		{name: "daemon stop, no flush", stays: true},
		{name: "removed by a reload, flush", removed: true, flush: true},
		{name: "removed by a reload, no flush", removed: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			table := firewall.Table{Name: policyRoutingTable, Family: firewall.FamilyInet}
			if err := firewall.RegisterTables("policy-routes", []firewall.Table{table}); err != nil {
				t.Fatal(err)
			}
			if err := firewall.ApplyAll(); err != nil {
				t.Fatal(err)
			}
			if !slices.Contains(backend.names, policyRoutingTable) {
				t.Fatalf("before the stop the backend holds %v, want %s", backend.names, policyRoutingTable)
			}

			s := &policyState{openKernel: policyRouting.openKernel, register: policyRouting.register, reconcile: policyRouting.reconcile}
			s.stop(test.removed, test.flush)

			if got := slices.Contains(backend.names, policyRoutingTable); got != test.stays {
				t.Fatalf("after the stop %s in the kernel = %v, want %v", policyRoutingTable, got, test.stays)
			}
		})
	}
}

// refusingRules records what replaceRules asks for and refuses every ip rule.
type refusingRules struct {
	recordingRules
	refusal error
}

func (r *refusingRules) applyIPRules([]ipRuleSpec) error { return r.refusal }

// VALIDATES: a next hop that changed and kept its auto table is installed over
// the old one, and nothing then deletes the table's route.
// PREVENTS: the removal of the old next hop emptying the table the new one uses.
func TestReplaceRulesKeepsTheTableOfAChangedNextHop(t *testing.T) {
	before := autoRouteSpec{Table: 2000, NextHop: netip.MustParseAddr("192.0.2.2")}
	after := autoRouteSpec{Table: 2000, NextHop: netip.MustParseAddr("192.0.2.3")}

	rec := &recordingRules{}
	if err := replaceRules(rec, &translationResult{AutoRoutes: []autoRouteSpec{before}}, &translationResult{AutoRoutes: []autoRouteSpec{after}}, tablesUnchanged); err != nil {
		t.Fatalf("replaceRules: %v", err)
	}
	if !slices.Equal(rec.addedRoutes, []autoRouteSpec{after}) {
		t.Fatalf("added %+v, want only %+v", rec.addedRoutes, after)
	}
	if len(rec.removedRoutes) != 0 {
		t.Fatalf("removed %+v, want none: the table holds the new next hop", rec.removedRoutes)
	}
}

// VALIDATES: an install that fails after it replaced a next hop puts the old one
// back and removes only the route of a table it opened itself.
// PREVENTS: a refused commit leaving the old ip rule in front of the new next
// hop, or of an empty table.
func TestReplaceRulesPutsTheOldNextHopBackOnFailure(t *testing.T) {
	before := autoRouteSpec{Table: 2000, NextHop: netip.MustParseAddr("192.0.2.2")}
	after := autoRouteSpec{Table: 2000, NextHop: netip.MustParseAddr("192.0.2.3")}
	opened := autoRouteSpec{Table: 2001, NextHop: netip.MustParseAddr("192.0.2.4")}
	refusal := errors.New("the kernel refused the rule")

	rec := &refusingRules{refusal: refusal}
	err := replaceRules(rec, &translationResult{AutoRoutes: []autoRouteSpec{before}}, &translationResult{
		AutoRoutes: []autoRouteSpec{after, opened},
		IPRules:    []ipRuleSpec{{Priority: 100, Mark: fwmarkBase, Mask: 0xFFFFFFFF, Table: 2001}},
	}, tablesUnchanged)
	if !errors.Is(err, refusal) {
		t.Fatalf("replaceRules = %v, want %v", err, refusal)
	}
	if want := []autoRouteSpec{after, opened, before}; !slices.Equal(rec.addedRoutes, want) {
		t.Fatalf("installed routes %+v, want %+v: the last one puts the old next hop back", rec.addedRoutes, want)
	}
	if !slices.Equal(rec.removedRoutes, []autoRouteSpec{opened}) {
		t.Fatalf("removed %+v, want only %+v", rec.removedRoutes, opened)
	}
}

// VALIDATES: a first install over what an earlier process left installs the
// next hop the configuration names, and clears the auto table it does not use.
// PREVENTS: a start that trusts the next hop of an old run, or that deletes the
// route it just installed because the leftover names the same table.
func TestReplaceRulesMovesFromWhatAnEarlierRunLeft(t *testing.T) {
	rule := ipRuleSpec{Priority: 100, Mark: fwmarkBase, Mask: 0xFFFFFFFF, Table: 2000}
	stale := ipRuleSpec{Priority: 101, Mark: fwmarkBase + 1, Mask: 0xFFFFFFFF, Table: 2001}
	left := &translationResult{
		IPRules:    []ipRuleSpec{rule, stale},
		AutoRoutes: []autoRouteSpec{{Table: 2000}, {Table: 2001}},
	}
	wanted := autoRouteSpec{Table: 2000, NextHop: netip.MustParseAddr("192.0.2.2")}

	rec := &recordingRules{}
	if err := replaceRules(rec, left, &translationResult{IPRules: []ipRuleSpec{rule}, AutoRoutes: []autoRouteSpec{wanted}}, tablesUnchanged); err != nil {
		t.Fatalf("replaceRules: %v", err)
	}
	if len(rec.addedRules) != 0 {
		t.Fatalf("added rules %+v, want none: the kernel refuses a rule it holds", rec.addedRules)
	}
	if !slices.Equal(rec.removedRules, []ipRuleSpec{stale}) {
		t.Fatalf("removed rules %+v, want only %+v", rec.removedRules, stale)
	}
	if !slices.Equal(rec.addedRoutes, []autoRouteSpec{wanted}) {
		t.Fatalf("added routes %+v, want only %+v", rec.addedRoutes, wanted)
	}
	if !slices.Equal(rec.removedRoutes, []autoRouteSpec{{Table: 2001}}) {
		t.Fatalf("removed routes %+v, want only table 2001", rec.removedRoutes)
	}
}
