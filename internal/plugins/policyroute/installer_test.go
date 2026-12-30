// Design: docs/architecture/policyroute/policy-routing.md -- the order of an install, and its undo
// Related: installer.go -- policyState

package policyroute

import (
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/firewall"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// install is apply for a configuration with no named network instance.
func (s *policyState) install(policies []PolicyRoute, configured []configuredAddress) error {
	return s.apply(policyConfig{policies: policies, configured: configured})
}

// fakeKernel holds routing rules, next-hop routes and ze_pr as the kernel does, and calls
// check after every write. fail answers the error of a write, by its name.
type fakeKernel struct {
	rules    []ipRuleSpec
	routes   []autoRouteSpec
	strange  []uint32 // tables with a route of another program
	table    *firewall.Table
	tableErr error

	reachable map[netip.Addr]bool
	up        map[netip.Addr]bool
	// router holds what instanceAddresses answers, and unread its error.
	router map[string][]netip.Addr
	unread error
	// where is what places answers, whereErr its error, and looks how often it was asked.
	where    map[string]linkPlace
	whereErr error
	looks    int
	// heldErr is the error of held.
	heldErr error

	writes []string
	fail   func(write string) error
	check  func(write string)
}

func (k *fakeKernel) write(name string, change func()) error {
	if k.fail != nil {
		if err := k.fail(name); err != nil {
			return err
		}
	}
	change()
	k.writes = append(k.writes, name)
	if k.check != nil {
		k.check(name)
	}
	return nil
}

func (k *fakeKernel) applyAutoRoutes(routes []autoRouteSpec) error {
	for _, route := range routes {
		if !k.reachable[route.NextHop] {
			return fmt.Errorf("route to %s: %w", route.NextHop, errNextHopUnreachable)
		}
		if err := k.write("add route "+autoRouteText(route), func() {
			k.routes = slices.DeleteFunc(k.routes, func(r autoRouteSpec) bool { return r.Table == route.Table })
			k.routes = append(k.routes, route)
		}); err != nil {
			return err
		}
	}
	return nil
}

func (k *fakeKernel) applyIPRules(rules []ipRuleSpec) error {
	for _, rule := range rules {
		if slices.Contains(k.rules, rule) {
			return errors.New("file exists")
		}
		if err := k.write("add rule "+ipRuleText(rule), func() { k.rules = append(k.rules, rule) }); err != nil {
			return err
		}
	}
	return nil
}

func (k *fakeKernel) removeIPRules(rules []ipRuleSpec) error {
	var failed []error
	for _, rule := range rules {
		if !slices.Contains(k.rules, rule) {
			continue
		}
		failed = append(failed, k.write("del rule "+ipRuleText(rule), func() {
			k.rules = slices.DeleteFunc(k.rules, func(r ipRuleSpec) bool { return r == rule })
		}))
	}
	return errors.Join(failed...)
}

func (k *fakeKernel) removeAutoRoutes(routes []autoRouteSpec) error {
	var failed []error
	for _, route := range routes {
		if !slices.Contains(k.routes, route) {
			continue
		}
		failed = append(failed, k.write("del route "+autoRouteText(route), func() {
			k.routes = slices.DeleteFunc(k.routes, func(r autoRouteSpec) bool { return r == route })
		}))
	}
	return errors.Join(failed...)
}

func (k *fakeKernel) held() (*translationResult, usedNumbers, error) {
	used := usedNumbers{marks: map[uint32]bool{}, tables: map[uint32]bool{}}
	for _, rule := range k.rules {
		used.marks[rule.Mark] = true
		used.tables[rule.Table] = true
	}
	for _, route := range k.routes {
		used.tables[route.Table] = true
	}
	for _, table := range k.strange {
		used.tables[table] = true
	}
	return &translationResult{IPRules: slices.Clone(k.rules), AutoRoutes: slices.Clone(k.routes)}, used, k.heldErr
}

func (k *fakeKernel) addressesUp(string) (map[netip.Addr]bool, error) { return k.up, nil }
func (k *fakeKernel) policyTableHeld() (bool, error)                  { return k.table != nil, k.tableErr }
func (k *fakeKernel) close()                                          {}

func (k *fakeKernel) places() (map[string]linkPlace, error) {
	k.looks++
	return k.where, k.whereErr
}

func (k *fakeKernel) instanceAddresses(instance string) ([]netip.Addr, error) {
	return k.router[instance], k.unread
}

// syncGuardSet writes one element at a time, so a test can count them.
func (k *fakeKernel) syncGuardSet(set firewall.Set) error {
	if k.table == nil {
		return nil
	}
	for i := range k.table.Sets {
		held := &k.table.Sets[i]
		if held.Name != set.Name {
			continue
		}
		for _, element := range missing(set.Elements, held.Elements) {
			if err := k.write("add element "+element.Value+" to "+set.Name, func() { held.Elements = append(slices.Clone(held.Elements), element) }); err != nil {
				return err
			}
		}
		for _, element := range missing(held.Elements, set.Elements) {
			if err := k.write("del element "+element.Value+" from "+set.Name, func() { held.Elements = missing(held.Elements, []firewall.SetElement{element}) }); err != nil {
				return err
			}
		}
	}
	return nil
}

// load puts the registered tables in the kernel. An external set that is there keeps its
// elements, as in the nftables backend.
func (k *fakeKernel) load(registered []firewall.Table) {
	old := k.table
	k.table = nil
	if len(registered) == 0 {
		return
	}
	table := registered[0]
	table.Sets = slices.Clone(table.Sets)
	k.table = &table
	if old == nil {
		return
	}
	for i := range table.Sets {
		if table.Sets[i].Flags&firewall.SetFlagExternal == 0 {
			continue
		}
		for _, set := range old.Sets {
			if set.Name == table.Sets[i].Name {
				table.Sets[i].Elements = set.Elements
			}
		}
	}
}

func (k *fakeKernel) deletePolicyTable() error {
	return k.write("del table", func() { k.table = nil })
}

// lead answers where the kernel sends an IPv4 packet with mark: a next hop, a table, or
// the ordinary routes when the rule or the route is not there.
func (k *fakeKernel) lead(mark uint32) string {
	for _, rule := range k.rules {
		if rule.Mark != mark || rule.IsV6 {
			continue
		}
		if rule.Table < autoTableBase || rule.Table > autoTableMax {
			return fmt.Sprintf("table %d", rule.Table)
		}
		for _, route := range k.routes {
			if route.Table == rule.Table {
				return route.NextHop.String()
			}
		}
	}
	return "ordinary"
}

// leads answers where each term of the ze_pr in the kernel sends its packets, by the name
// of the term that sets the mark. The arrival chain only clears marks.
func (k *fakeKernel) leads() map[string]string {
	leads := make(map[string]string)
	if k.table == nil {
		return leads
	}
	for _, chain := range k.table.Chains {
		if chain.Name == arrivalChain {
			continue
		}
		for _, term := range chain.Terms {
			for _, action := range term.Actions {
				if set, ok := action.(firewall.SetMark); ok {
					leads[term.Name] = k.lead(set.Value)
				}
			}
		}
	}
	return leads
}

// policyTerms answers the terms of the policies in a table that marks: those of the chain on
// the hook, without the arrival rule in front of them.
func policyTerms(t *testing.T, table firewall.Table) []firewall.Term {
	t.Helper()
	terms := table.Chains[0].Terms
	if len(terms) == 0 || terms[0].Name != arrivalChain {
		t.Fatalf("terms = %+v, want the arrival rule first", terms)
	}
	return terms[1:]
}

// newFakeState answers a state over k, with a firewall registry of its own: reconcile
// puts the registered table in the kernel.
func newFakeState(k *fakeKernel) *policyState {
	var registered []firewall.Table
	return &policyState{
		openKernel: func() (policyKernel, error) { return k, nil },
		register:   func(tables []firewall.Table) error { registered = tables; return nil },
		reconcile: func() error {
			return k.write("ze_pr", func() { k.load(registered) })
		},
	}
}

func newFakeKernel(reachable ...string) *fakeKernel {
	k := &fakeKernel{reachable: map[netip.Addr]bool{}, up: map[netip.Addr]bool{}}
	for _, hop := range reachable {
		k.reachable[netip.MustParseAddr(hop)] = true
	}
	return k
}

// steering answers a policy named name on eth0 with one rule for each destination: a
// table number or a next hop. The rules are called r0, r1 and so on.
func steering(name string, destinations ...any) PolicyRoute {
	policy := PolicyRoute{Name: name, Interfaces: []InterfaceSpec{{Name: "eth0"}}}
	for i, d := range destinations {
		rule := PolicyRule{Name: fmt.Sprintf("r%d", i), Match: PolicyMatch{Protocol: "tcp"}}
		switch d := d.(type) {
		case int:
			rule.Action = PolicyAction{Type: ActionTable, Disposition: DispositionAccept, Table: uint32(d)}
		case string:
			rule.Action = PolicyAction{Type: ActionNextHop, Disposition: DispositionAccept, NextHop: netip.MustParseAddr(d)}
		}
		policy.Rules = append(policy.Rules, rule)
	}
	return policy
}

// checkMeaning makes k fail the test when, after any write, a term of the ze_pr in the
// kernel leads anywhere but where it led when that ze_pr went in.
func checkMeaning(t *testing.T, k *fakeKernel) {
	t.Helper()
	active := k.leads()
	k.check = func(write string) {
		if write == "ze_pr" {
			active = k.leads()
			return
		}
		if got := k.leads(); !maps.Equal(got, active) {
			t.Fatalf("after %q the marks in ze_pr lead to %v, and led to %v", write, got, active)
		}
	}
}

// indexes answers the place of the first removal, of the change of ze_pr and of the last
// addition in writes. A place is -1 when there is none.
func indexes(writes []string) (firstRemoval, change, lastAddition int) {
	firstRemoval, change, lastAddition = -1, -1, -1
	for i, write := range writes {
		switch {
		case write == "ze_pr":
			change = i
		case strings.HasPrefix(write, "add "):
			lastAddition = i
		case firstRemoval < 0:
			firstRemoval = i
		}
	}
	return firstRemoval, change, lastAddition
}

// VALIDATES: after every write of every install, each mark in ze_pr leads where its own
// configuration sends it, additions come before the change of ze_pr and removals after it,
// and a destination both configurations have keeps its mark and its table.
// PREVENTS: numbers that start again at each install, so that a mark leads for a moment to
// the next hop of another policy.
func TestPolicyNumbersKeepTheirMeaning(t *testing.T) {
	const a, b, c = "192.0.2.1", "192.0.2.2", "192.0.2.3"
	// over is a policy on eth1 in red, whose next hop is behind member.
	over := func(member, hop string) PolicyRoute {
		policy := on(steering("p", hop), "eth1@red")
		policy.Rules[0].Action.Member = member
		return policy
	}
	for _, test := range []struct {
		name        string
		first, next []PolicyRoute
		leads       []string // where the terms lead at the end, sorted
	}{
		{"a changed next hop", []PolicyRoute{steering("p", a)}, []PolicyRoute{steering("p", b)}, []string{b}},
		{
			"a policy in front",
			[]PolicyRoute{steering("p", a, 100)},
			[]PolicyRoute{steering("first", b, 200), steering("p", a, 100)},
			[]string{a, b, "table 100", "table 200"},
		},
		{"the first policy goes", []PolicyRoute{steering("first", b), steering("p", a)}, []PolicyRoute{steering("p", a)}, []string{a}},
		{"two swapped next hops", []PolicyRoute{steering("p", a, b)}, []PolicyRoute{steering("p", b, a)}, []string{a, b}},
		{"another table", []PolicyRoute{steering("p", 100)}, []PolicyRoute{steering("p", 200)}, []string{"table 200"}},
		{"every policy goes", []PolicyRoute{steering("p", a, c)}, nil, nil},
		{"the interface joins an instance", []PolicyRoute{steering("p", a)}, []PolicyRoute{over("eth1", a)}, []string{a}},
		{"another next hop in an instance", []PolicyRoute{over("eth1", a)}, []PolicyRoute{over("eth1", b)}, []string{b}},
		{"another member to the next hop", []PolicyRoute{over("eth1", a)}, []PolicyRoute{over("eth2", a)}, []string{a}},
	} {
		t.Run(test.name, func(t *testing.T) {
			k := newFakeKernel(a, b, c)
			s := newFakeState(k)
			if err := s.install(test.first, nil); err != nil {
				t.Fatal(err)
			}
			before := s.current.result.numbers
			k.writes = nil
			checkMeaning(t, k)
			if err := s.install(test.next, nil); err != nil {
				t.Fatal(err)
			}
			if got := slices.Sorted(maps.Values(k.leads())); !slices.Equal(got, test.leads) {
				t.Fatalf("the policies lead to %v, want %v", got, test.leads)
			}
			removal, change, addition := indexes(k.writes)
			if change < 0 || addition > change || (removal >= 0 && removal < change) {
				t.Fatalf("writes %q: want additions, then ze_pr, then removals", k.writes)
			}
			after := s.current.result.numbers
			for d, mark := range after.marks {
				if old, ok := before.marks[d]; ok && old != mark {
					t.Errorf("destination %+v moved from mark %#x to %#x", d, old, mark)
				}
			}
			for hop, table := range after.tables {
				if old, ok := before.tables[hop]; ok && old != table {
					t.Errorf("next hop %+v moved from table %d to %d", hop, old, table)
				}
			}
			if len(k.rules) != len(s.current.result.IPRules) || len(k.routes) != len(s.current.result.AutoRoutes) {
				t.Errorf("the kernel holds rules %+v and routes %+v beside those of the policies", k.rules, k.routes)
			}
		})
	}
}

// VALIDATES: a reload whose only change is the order of the rules writes ze_pr again with its
// terms in the new order, and every mark leads where it led. A reload with the same order
// writes nothing.
// PREVENTS: a moved rule that the configuration shows in its new place and the kernel runs in
// the old one, because each rule still has the content it had.
func TestPolicyReorderReachesTheKernel(t *testing.T) {
	config := func(order string) []PolicyRoute {
		t.Helper()
		policies, err := parsePolicyConfig(`{"policy":{"route":{"p":{"interface":"eth0","rule":{` +
			`"web":{"when":{"protocol":"tcp"},"then":{"table":"100","accept":""}},` +
			`"dns":{"when":{"protocol":"udp"},"then":{"table":"200","accept":""}},` +
			`"rest":{"then":{"drop":""}}` +
			`},"@rule":[` + order + `]}}}}`)
		if err != nil {
			t.Fatal(err)
		}
		return policies
	}
	k := newFakeKernel()
	s := newFakeState(k)
	running := func() []string {
		var names []string
		for _, term := range policyTerms(t, *k.table) {
			names = append(names, term.Name)
		}
		return names
	}

	written := `"web","dns","rest"`
	if err := s.install(config(written), nil); err != nil {
		t.Fatal(err)
	}
	if got, want := running(), []string{"p-web", "p-dns", "p-rest"}; !slices.Equal(got, want) {
		t.Fatalf("the kernel runs %q, want %q", got, want)
	}
	leads := k.leads()

	k.writes = nil
	if err := s.install(config(written), nil); err != nil {
		t.Fatal(err)
	}
	if len(k.writes) != 0 {
		t.Fatalf("the same order wrote %q", k.writes)
	}

	checkMeaning(t, k)
	if err := s.install(config(`"dns","web","rest"`), nil); err != nil {
		t.Fatal(err)
	}
	if got, want := running(), []string{"p-dns", "p-web", "p-rest"}; !slices.Equal(got, want) {
		t.Errorf("after the move the kernel runs %q, want %q", got, want)
	}
	if got := k.leads(); !maps.Equal(got, leads) {
		t.Errorf("after the move the marks lead to %v, and led to %v", got, leads)
	}
}

// VALIDATES: a start gives out none of the numbers it finds, the one of a route with no
// rule and of another program's route included, steers throughout, and removes what it
// found at its end. With every auto table in the way it removes them first.
// PREVENTS: a start whose rules meet the marks of the earlier ze_pr.
func TestPolicyStartOverWhatAnEarlierRunLeft(t *testing.T) {
	const a, b = "192.0.2.1", "192.0.2.2"
	captureLeftLog(t)
	k := newFakeKernel(a, b)
	if err := newFakeState(k).install([]PolicyRoute{steering("p", a, 100)}, nil); err != nil {
		t.Fatal(err)
	}
	orphan := autoRouteSpec{Table: 2005, NextHop: netip.MustParseAddr(b)}
	k.routes = append(k.routes, orphan)
	k.strange = []uint32{2001}
	old, used, err := k.held()
	if err != nil {
		t.Fatal(err)
	}

	checkMeaning(t, k)
	s := newFakeState(k)
	if err := s.install([]PolicyRoute{steering("p", b, 100)}, nil); err != nil {
		t.Fatal(err)
	}
	for _, mark := range s.current.result.numbers.marks {
		if used.marks[mark] {
			t.Errorf("mark %#x was in use and is given again", mark)
		}
	}
	for _, table := range s.current.result.numbers.tables {
		if used.tables[table] {
			t.Errorf("table %d was in use and is given again", table)
		}
	}
	for _, rule := range old.IPRules {
		if slices.Contains(k.rules, rule) {
			t.Errorf("rule %+v of the earlier run is still there", rule)
		}
	}
	if slices.Contains(k.routes, orphan) {
		t.Error("the route whose rule was gone is still there")
	}

	full := newFakeKernel(a)
	for table := autoTableBase; table <= autoTableMax; table++ {
		full.routes = append(full.routes, autoRouteSpec{Table: table, NextHop: netip.MustParseAddr(a)})
	}
	full.table = &firewall.Table{Name: policyRoutingTable, Chains: []firewall.Chain{{}}}
	s = newFakeState(full)
	if err := s.install([]PolicyRoute{steering("p", a)}, nil); err != nil {
		t.Fatalf("a start with every table in use: %v", err)
	}
	if full.writes[0] != "del table" {
		t.Errorf("the first write is %q, want the delete of ze_pr", full.writes[0])
	}
	if len(full.routes) != 1 {
		t.Errorf("the kernel holds %d routes, want the one of the policy", len(full.routes))
	}
}

// VALIDATES: an install that fails at any write leaves the old policy as it was, and
// nothing of the new one; an update whose answer is lost puts the old ze_pr back first; a
// ze_pr that cannot be put back keeps both sets until settle.
// PREVENTS: a refused commit that leaves packets with a mark no rule reads.
func TestPolicyInstallUndo(t *testing.T) {
	const a, b = "192.0.2.1", "192.0.2.2"
	oldPolicies := []PolicyRoute{steering("p", a, 100)}
	newPolicies := []PolicyRoute{steering("p", b, 200)}
	refused := errors.New("refused by the test")
	want := []string{a, "table 100"}

	leads := func(k *fakeKernel) []string { return slices.Sorted(maps.Values(k.leads())) }
	setup := func(t *testing.T) (*fakeKernel, *policyState, *translationResult) {
		t.Helper()
		k := newFakeKernel(a, b)
		s := newFakeState(k)
		if err := s.install(oldPolicies, nil); err != nil {
			t.Fatal(err)
		}
		k.writes = nil
		return k, s, s.current.result
	}
	intact := func(t *testing.T, k *fakeKernel, s *policyState, result *translationResult) {
		t.Helper()
		if s.current.result != result {
			t.Error("the installed configuration changed")
		}
		if got := leads(k); !slices.Equal(got, want) {
			t.Errorf("the policies lead to %v, want %v", got, want)
		}
		if !slices.Equal(k.rules, result.IPRules) || !slices.Equal(k.routes, result.AutoRoutes) {
			t.Errorf("the kernel holds rules %+v and routes %+v, want those of the old policy", k.rules, k.routes)
		}
	}
	failOn := func(prefix string) func(string) error {
		return func(write string) error {
			if strings.HasPrefix(write, prefix) {
				return refused
			}
			return nil
		}
	}

	for _, prefix := range []string{"add route", "add rule", "ze_pr"} {
		t.Run("refused at "+prefix, func(t *testing.T) {
			k, s, result := setup(t)
			once := true
			k.fail = func(write string) error {
				if once && strings.HasPrefix(write, prefix) {
					once = false
					return refused
				}
				return nil
			}
			if err := s.install(newPolicies, nil); !errors.Is(err, refused) {
				t.Fatalf("install = %v, want the refusal", err)
			}
			intact(t, k, s, result)
		})
	}

	t.Run("the answer of the update is lost", func(t *testing.T) {
		k, s, result := setup(t)
		reconcile := s.reconcile
		once := true
		s.reconcile = func() error {
			err := reconcile()
			if once {
				once = false
				return refused
			}
			return err
		}
		if err := s.install(newPolicies, nil); !errors.Is(err, refused) {
			t.Fatalf("install = %v, want the refusal", err)
		}
		intact(t, k, s, result)
		change := slices.Index(k.writes, "ze_pr")
		if k.writes[change+1] != "ze_pr" {
			t.Errorf("writes %q: the undo does not start with ze_pr", k.writes)
		}
	})

	t.Run("ze_pr cannot be put back", func(t *testing.T) {
		k, s, result := setup(t)
		reconcile := s.reconcile
		calls := 0
		s.reconcile = func() error {
			calls++
			if calls == 1 {
				if err := reconcile(); err != nil { // The kernel takes it, and the answer is lost.
					t.Error(err)
				}
			}
			return refused
		}
		checkMeaning(t, k)
		if err := s.install(newPolicies, nil); !errors.Is(err, errTablesUncertain) {
			t.Fatalf("install = %v, want %v", err, errTablesUncertain)
		}
		if len(k.rules) != 4 {
			t.Fatalf("the kernel holds rules %+v, want those of both configurations", k.rules)
		}
		s.settle()
		if len(k.rules) != 4 {
			t.Fatal("settle removed rules while the kernel still refuses ze_pr")
		}
		s.reconcile = reconcile
		s.settle()
		intact(t, k, s, result)
	})

	t.Run("an old rule that stays fails nothing", func(t *testing.T) {
		k, s, result := setup(t)
		k.fail = failOn("del rule")
		if err := s.install(newPolicies, nil); err != nil {
			t.Fatal(err)
		}
		found := s.checkLeftPolicy()
		if len(found) != 1 {
			t.Fatalf("findings = %+v, want one for the rules that stay", found)
		}
		if want := ipRuleText(result.IPRules[0]); !strings.Contains(found[0].Message, want) {
			t.Errorf("finding %q does not name the rule %q", found[0].Message, want)
		}
		k.fail = nil
		if err := s.install([]PolicyRoute{steering("p", b, 300)}, nil); err != nil {
			t.Fatal(err)
		}
		for _, rule := range result.IPRules {
			if slices.Contains(k.rules, rule) {
				t.Errorf("rule %+v is still there after the next install", rule)
			}
		}
	})

	t.Run("a later step fails", func(t *testing.T) {
		k, s, result := setup(t)
		old := s.snapshot()
		if err := s.install(newPolicies, nil); err != nil {
			t.Fatal(err)
		}
		checkMeaning(t, k)
		if err := s.undo(old); err != nil {
			t.Fatal(err)
		}
		intact(t, k, s, result)
	})

	t.Run("an undo goes on after a refused route", func(t *testing.T) {
		k, s, _ := setup(t)
		old := s.snapshot()
		if err := s.install(newPolicies, nil); err != nil {
			t.Fatal(err)
		}
		k.fail = failOn("add route")
		if err := s.undo(old); !errors.Is(err, refused) {
			t.Fatalf("undo = %v, want the refusal, so the rollback is reported as incomplete", err)
		}
		if got, want := leads(k), []string{"ordinary", "table 100"}; !slices.Equal(got, want) {
			t.Errorf("the policies lead to %v, want %v", got, want)
		}
	})

	t.Run("a start that fails leaves nothing it wrote", func(t *testing.T) {
		k := newFakeKernel(a)
		s := newFakeState(k)
		k.fail = failOn("add rule")
		if err := s.install(oldPolicies, nil); !errors.Is(err, refused) {
			t.Fatalf("install = %v, want the refusal", err)
		}
		if s.current != nil || len(k.rules)+len(k.routes) != 0 {
			t.Errorf("rules %+v and routes %+v stay after a start that failed", k.rules, k.routes)
		}
	})

	t.Run("a start whose answer is lost leaves nothing", func(t *testing.T) {
		k := newFakeKernel(a)
		s := newFakeState(k)
		reconcile := s.reconcile
		calls := 0
		s.reconcile = func() error {
			calls++
			if err := reconcile(); err != nil {
				return err
			}
			if calls == 1 {
				return refused // The kernel took the table.
			}
			return nil
		}
		if err := s.install(oldPolicies, nil); !errors.Is(err, refused) {
			t.Fatalf("install = %v, want the refusal", err)
		}
		if s.current != nil || k.table != nil || len(k.rules)+len(k.routes) != 0 {
			t.Errorf("table %v, rules %+v and routes %+v stay", k.table, k.rules, k.routes)
		}
	})
}

// manyHops answers a policy with one rule for each of count next hops from 10.<net>.0.0.
func manyHops(net byte, count int) PolicyRoute {
	hops := make([]any, count)
	for i := range hops {
		hops[i] = netip.AddrFrom4([4]byte{10, net, byte(i >> 8), byte(i)}).String()
	}
	return steering("many", hops...)
}

// VALIDATES: 500 different next hops and 10,000 destinations are accepted and one more is
// refused with the count, the limit and the fix; a next hop in many rules counts once;
// 500 next hops can be replaced by 500 others.
// PREVENTS: a commit that fits alone and finds no free table beside the running one.
func TestPolicyNextHopLimit(t *testing.T) {
	k := newFakeKernel()
	s := newFakeState(k)
	first, second := manyHops(1, 500), manyHops(2, 500)
	for _, policy := range []PolicyRoute{first, second} {
		for i := range policy.Rules {
			k.reachable[policy.Rules[i].Action.NextHop] = true
		}
	}
	first.Rules = append(first.Rules, PolicyRule{
		Name: "again", Match: PolicyMatch{Protocol: "udp"}, Action: first.Rules[0].Action,
	})
	for _, policy := range []PolicyRoute{first, second, first} {
		if err := s.install([]PolicyRoute{policy}, nil); err != nil {
			t.Fatalf("500 next hops: %v", err)
		}
		if len(k.routes) != 500 {
			t.Fatalf("the kernel holds %d routes, want 500", len(k.routes))
		}
	}
	old := s.snapshot()
	if err := s.install([]PolicyRoute{second}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.undo(old); err != nil {
		t.Fatalf("the undo at the limit: %v", err)
	}

	const refusal = "policy routing needs 501 different next hops, and the limit is 500"
	_, err := newAllocator().translate([]PolicyRoute{manyHops(1, 501)})
	requireRefusal(t, err, refusal, "then { table 100; accept; }")

	// The verify of a commit gives the same answer.
	rules := rulesJSON(501, func(i int) string { return fmt.Sprintf(`"next-hop":"10.1.%d.%d","accept":""`, i>>8, i&255) })
	config := `{"policy":{"route":{"many":{"interface":"eth0",` + rules + `}}}}`
	err = verifyPolicyConfig([]sdk.ConfigSection{{Root: configRoot, Data: config}})
	requireRefusal(t, err, refusal)

	tables := make([]any, 10001)
	for i := range tables {
		tables[i] = 10000 + i
	}
	result, err := newAllocator().translate([]PolicyRoute{steering("many", tables[:10000]...)})
	if err != nil {
		t.Fatalf("10,000 destinations: %v", err)
	}
	if last := result.IPRules[len(result.IPRules)-1].Priority; last != 19999 {
		t.Errorf("the last priority is %d, want 19999", last)
	}
	_, err = newAllocator().translate([]PolicyRoute{steering("many", tables...)})
	requireRefusal(t, err, "10001 different destinations, and the limit is 10000", "same table")
}

// rulesJSON answers the rules r0, r1 and so on of a policy as the engine delivers them: the
// rules by name, and the order they are written in beside them. then is the block of rule i.
func rulesJSON(count int, then func(i int) string) string {
	rules, order := make([]string, count), make([]string, count)
	for i := range rules {
		rules[i] = fmt.Sprintf(`"r%d":{"when":{"protocol":"tcp"},"then":{%s}}`, i, then(i))
		order[i] = fmt.Sprintf(`"r%d"`, i)
	}
	return `"rule":{` + strings.Join(rules, ",") + `},"@rule":[` + strings.Join(order, ",") + `]`
}

func requireRefusal(t *testing.T, err error, texts ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("accepted, want a refusal with %q", texts)
	}
	for _, text := range texts {
		if !strings.Contains(err.Error(), text) {
			t.Errorf("refusal %q does not say %q", err, text)
		}
	}
}

// VALIDATES: a rule on a member of a network instance has a mark of its own and a priority
// of 100 to 999, and one on an interface of the default instance 10000 to 19999; a policy
// that names both has a mark in each band; the member band takes 900 rules and not 901.
// PREVENTS: a rule of the default instance in front of the rule of the local table.
func TestPolicyRuleBands(t *testing.T) {
	policy := steering("p", 100)
	policy.Interfaces = []InterfaceSpec{{Name: "eth0"}, {Name: "eth1"}}
	policies := []PolicyRoute{policy}
	if err := placePolicies(policies, []sdk.ConfigSection{{
		Root: "network",
		Data: `{"network":{"instance":{"red":{"table":"1001","interface":["eth1"]}}}}`,
	}}); err != nil {
		t.Fatal(err)
	}
	result, err := newAllocator().translate(policies)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.IPRules) != 2 {
		t.Fatalf("rules = %+v, want one for each band", result.IPRules)
	}
	if got := result.IPRules[0].Priority; got != 10000 {
		t.Errorf("the rule of the default instance has priority %d, want 10000", got)
	}
	if got := result.IPRules[1].Priority; got != 100 {
		t.Errorf("the rule of the member has priority %d, want 100", got)
	}
	if result.IPRules[0].Mark == result.IPRules[1].Mark {
		t.Error("the two bands share a mark")
	}
	terms := policyTerms(t, result.Tables[0])
	if len(terms) != 2 {
		t.Fatalf("terms = %+v, want one for each interface", terms)
	}
	if want := (firewall.SetMark{Value: result.IPRules[0].Mark, Mask: 0xFFFFFFFF}); terms[0].Actions[0] != want {
		t.Errorf("term %s sets %+v, want %+v", terms[0].Name, terms[0].Actions[0], want)
	}
	guard := result.Tables[0].Chains[2]
	if want := (firewall.Jump{Target: guard.Name}); terms[1].Actions[0] != want {
		t.Errorf("term %s does %+v, want %+v", terms[1].Name, terms[1].Actions[0], want)
	}
	if want, got := (firewall.SetMark{Value: result.IPRules[1].Mark, Mask: 0xFFFFFFFF}), guard.Terms[len(guard.Terms)-1].Actions[0]; got != want {
		t.Errorf("the guard of the member ends with %+v, want %+v", got, want)
	}

	tables := make([]any, 901)
	for i := range tables {
		tables[i] = 10000 + i
	}
	member := func(count int) []PolicyRoute {
		policy := steering("many", tables[:count]...)
		policy.Interfaces[0].Instance = "red"
		return []PolicyRoute{policy}
	}
	full, err := newAllocator().translate(member(900))
	if err != nil {
		t.Fatalf("900 rules for members: %v", err)
	}
	if last := full.IPRules[899].Priority; last != 999 {
		t.Errorf("the last priority is %d, want 999", last)
	}
	_, err = newAllocator().translate(member(901))
	requireRefusal(t, err, "needs 901 ", "limit is 900")
}

// VALIDATES: a destination has one mark for each set of address families, so an IPv4-only
// rule and a rule of both families that name one table do not share a mark.
// PREVENTS: IPv6 packets of a rule that has only an IPv4 routing rule taking its table.
func TestPolicyMarkBelongsToTableAndFamilies(t *testing.T) {
	both := destination{Table: 100, IPv4: true, IPv6: true, Band: bandDefault}
	only4 := destination{Table: 100, IPv4: true, Band: bandDefault}
	result := &translationResult{}
	if err := newAllocator().steer([]destination{only4, both}, result); err != nil {
		t.Fatal(err)
	}
	if len(result.IPRules) != 3 {
		t.Fatalf("rules = %+v, want one for IPv4 alone and two for both families", result.IPRules)
	}
	if result.IPRules[0].IsV6 || result.IPRules[0].Mark == result.IPRules[2].Mark {
		t.Errorf("rules = %+v: the IPv4 mark leads IPv6 packets too", result.IPRules)
	}
	if result.IPRules[1].Priority != result.IPRules[2].Priority || result.IPRules[1].Mark != result.IPRules[2].Mark {
		t.Errorf("rules = %+v: the two families of one mark do not count as one", result.IPRules)
	}
}

// VALIDATES: the address of a cross-connect port is one of the interface with the name of
// the port, so a next hop behind it is found.
// PREVENTS: a policy next hop into another instance that Ze calls unreachable.
//
// MUTATION: read the units directly under each entry in configuredAddresses.
func TestConfiguredAddressesOfACrossConnect(t *testing.T) {
	configured, err := configuredAddresses([]sdk.ConfigSection{{Root: "interface", Data: `{"interface":{"cross-connect":{"rb":{"port":{` +
		`"rb-red":{"unit":{"0":{"ipv4":{"address":"192.0.2.1/30"}}}},"rb-blue":{}}}}}}`}})
	if err != nil {
		t.Fatal(err)
	}
	want := []configuredAddress{{Interface: "rb-red", Prefix: netip.MustParsePrefix("192.0.2.1/30")}}
	if !slices.Equal(configured, want) {
		t.Fatalf("configured addresses = %+v, want %+v", configured, want)
	}
}

// VALIDATES: a next hop in the configured prefix of an interface that is down, missing or
// without its address is owed: the install succeeds, its table is empty and the doctor
// reports it until repair writes the route. Any other next hop the kernel cannot reach
// fails the commit. repair writes a route that was lost and leaves one that is there.
// PREVENTS: a commit that depends on the state of a link at that moment.
func TestPolicyNextHopRouteReturns(t *testing.T) {
	const hop = "198.51.100.1"
	configured, err := configuredAddresses([]sdk.ConfigSection{{Root: "interface", Data: `{"interface":{"backend":"kernel",` +
		`"loopback":{"unit":{"0":{"ipv4":{"address":"203.0.113.9/32"}}}},` +
		`"ethernet":{"eth0":{"unit":{"200":{"vlan-id":"200","ipv4":{"address":["198.51.100.2/24"]}}}},` +
		`"eth1":{"unit":{"0":{"ipv4":{"address":"192.0.2.2/24"}}}}}}}`}})
	if err != nil {
		t.Fatal(err)
	}
	want := []configuredAddress{
		{Interface: "eth0.200", Prefix: netip.MustParsePrefix("198.51.100.2/24")},
		{Interface: "eth1", Prefix: netip.MustParsePrefix("192.0.2.2/24")},
		{Interface: "loopback", Prefix: netip.MustParsePrefix("203.0.113.9/32")},
	}
	if !slices.Equal(configured, want) {
		t.Fatalf("configured addresses = %+v, want %+v", configured, want)
	}

	k := newFakeKernel("192.0.2.1")
	s := newFakeState(k)
	lead := func() string { return k.lead(s.current.result.IPRules[0].Mark) }
	if err := s.install([]PolicyRoute{steering("p", "192.0.2.1")}, configured); err != nil {
		t.Fatal(err)
	}
	if err := s.install([]PolicyRoute{steering("p", hop)}, configured); err != nil {
		t.Fatalf("a next hop behind an interface that is down: %v", err)
	}
	if got := lead(); got != "ordinary" {
		t.Errorf("packets of the owed next hop go to %s, want the ordinary routes", got)
	}
	found := s.checkNextHopRoutes()
	if len(found) != 1 || found[0].Code != codePolicyRouteNextHop {
		t.Fatalf("findings = %+v, want one %s", found, codePolicyRouteNextHop)
	}
	for _, text := range []string{hop, "eth0.200"} {
		if !strings.Contains(found[0].Message, text) {
			t.Errorf("finding %q does not name %s", found[0].Message, text)
		}
	}
	s.repair()
	if len(s.checkNextHopRoutes()) != 1 {
		t.Error("the finding went while the next hop still cannot be reached")
	}

	k.reachable[netip.MustParseAddr(hop)] = true
	s.repair()
	if got := lead(); got != hop {
		t.Errorf("after the interface returned the packets go to %s, want %s", got, hop)
	}
	if found := s.checkNextHopRoutes(); len(found) != 0 {
		t.Errorf("findings after the return = %+v, want none", found)
	}
	k.writes = nil
	s.repair()
	if len(k.writes) != 0 {
		t.Errorf("repair wrote %q over a route that is there", k.writes)
	}
	k.routes = nil // The link goes down: the kernel deletes the route.
	s.repair()
	if got := lead(); got != hop {
		t.Errorf("a lost route was not written again: %s", got)
	}

	k.reachable = map[netip.Addr]bool{}
	err = s.install([]PolicyRoute{steering("p", "203.0.113.1")}, configured)
	requireRefusal(t, err, "203.0.113.1", "cannot be reached")
	k.up[netip.MustParseAddr("192.0.2.2")] = true
	err = s.install([]PolicyRoute{steering("p", "192.0.2.7")}, configured)
	requireRefusal(t, err, "192.0.2.7", "cannot be reached")
	if got := lead(); got != hop {
		t.Errorf("after two refusals the packets go to %s, want %s", got, hop)
	}
}
