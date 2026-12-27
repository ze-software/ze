// Design: docs/architecture/policyroute/policy-routing.md -- owed next hops, limits and the undo with a network instance
// Related: installer_test.go -- fakeKernel, and the same tests on a router with no instance

package policyroute

import (
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"testing"

	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// overMember answers a policy on member of instance with one next hop that member leads to.
func overMember(member, instance, hop string) PolicyRoute {
	policy := on(steering("p", hop), member+"@"+instance)
	policy.Rules[0].Action.Member = member
	return policy
}

// owedAddresses gives eth0 a prefix, a VLAN unit over it another one, eth1 the prefix of
// eth0 again, and eth5 and eth6 one prefix each.
const owedAddresses = `{"interface":{"backend":"kernel","ethernet":{` +
	`"eth0":{"unit":{"0":{"ipv4":{"address":"198.51.100.2/24"}},"200":{"vlan-id":"200","ipv4":{"address":"203.0.113.2/24"}}}},` +
	`"eth1":{"unit":{"0":{"ipv4":{"address":"198.51.100.3/24"}}}},` +
	`"eth5":{"unit":{"0":{"ipv4":{"address":"10.5.0.1/24"}}}},` +
	`"eth6":{"unit":{"0":{"ipv4":{"address":"10.6.0.1/24"}}}}}}}`

// VALIDATES: a next hop in the prefix of an interface that is not up is owed at a start, at
// an install and at a rollback: each succeeds, its table is empty, the doctor names the
// interface, and repair writes the route. It holds for an interface, for a VLAN unit over
// it and for a member, with and without an instance on the router. A next hop over a network
// that no configuration names is written at once, and so is one behind the interface that is
// up when two hold its prefix. A prefix of another instance makes nothing owed.
// PREVENTS: a commit or a rollback that fails on the state of a link, and a route that is
// owed to an interface that cannot lead to it.
func TestPolicyNextHopIsOwedInEachPlace(t *testing.T) {
	const before = "192.0.2.77"
	for _, test := range []struct {
		name, instances string
		policy          PolicyRoute
		up              []string // The addresses that are up.
		reached         bool
		waits           string // The interface it is owed to. Empty when it is written or refused.
	}{
		{name: "an interface", policy: steering("p", "198.51.100.1"), waits: "eth0"},
		{name: "a VLAN unit", policy: steering("p", "203.0.113.1"), waits: "eth0.200"},
		{name: "a VLAN unit, its parent up", policy: steering("p", "203.0.113.1"), up: []string{"198.51.100.2"}, waits: "eth0.200"},
		{name: "an interface, an instance on the router", instances: testInstances5, policy: steering("p", "198.51.100.1"), waits: "eth0"},
		{name: "a VLAN unit, an instance on the router", instances: testInstances5, policy: steering("p", "203.0.113.1"), waits: "eth0.200"},
		{name: "a member", instances: testInstances5, policy: overMember("eth5", "red", "10.5.0.9"), waits: "eth5"},
		{name: "a network in no configuration", policy: steering("p", "172.31.0.1"), reached: true},
		{name: "a network in no configuration, an instance on the router", instances: testInstances5, policy: steering("p", "172.31.0.1"), reached: true},
		{name: "two interfaces, one up", policy: steering("p", "198.51.100.1"), up: []string{"198.51.100.3"}, reached: true},

		{name: "a network nobody reaches", policy: steering("p", "172.31.0.1")},
		{name: "a prefix of a member, from the default instance", instances: testInstances5, policy: steering("p", "10.5.0.9")},
		{name: "a prefix of the default instance, from a member", instances: testInstances5, policy: overMember("eth5", "red", "198.51.100.1")},
		{name: "a prefix of another member", instances: testInstances5, policy: overMember("eth5", "red", "10.6.0.9")},
	} {
		t.Run(test.name, func(t *testing.T) {
			configured, err := configuredAddresses([]sdk.ConfigSection{
				{Root: "network", Data: test.instances}, {Root: "interface", Data: owedAddresses},
			})
			if err != nil {
				t.Fatal(err)
			}
			hop := test.policy.Rules[0].Action.NextHop
			k := newFakeKernel(before)
			for _, address := range test.up {
				k.up[netip.MustParseAddr(address)] = true
			}
			k.reachable[hop] = test.reached
			s := newFakeState(k)
			policies := []PolicyRoute{test.policy}

			err = s.install(policies, configured)
			if !test.reached && test.waits == "" {
				requireRefusal(t, err, hop.String(), "cannot be reached")
				if len(k.rules)+len(k.routes) != 0 {
					t.Errorf("rules %+v and routes %+v stay after the refusal", k.rules, k.routes)
				}
				return
			}
			if err != nil {
				t.Fatalf("a start: %v", err)
			}
			look := func(when string) {
				t.Helper()
				lead, found := k.lead(s.current.result.IPRules[0].Mark), s.checkNextHopRoutes()
				if test.reached {
					if lead != hop.String() || len(found) != 0 {
						t.Errorf("%s: the packets go to %s with findings %+v, want %s and none", when, lead, found, hop)
					}
					return
				}
				if lead != "ordinary" {
					t.Errorf("%s: the packets go to %s, want the ordinary routes", when, lead)
				}
				if len(found) != 1 || !strings.Contains(found[0].Message, "interface "+test.waits+" is up") {
					t.Errorf("%s: findings %+v, want one that names %s", when, found, test.waits)
				}
			}
			look("after a start")
			s.repair()
			look("after a repair")

			// A commit takes it away, and its rollback asks for it again.
			old := s.snapshot()
			if err := s.install([]PolicyRoute{steering("p", before)}, configured); err != nil {
				t.Fatal(err)
			}
			if err := s.undo(old); err != nil {
				t.Fatalf("a rollback: %v", err)
			}
			look("after a rollback")

			if err := s.install([]PolicyRoute{steering("p", before)}, configured); err != nil {
				t.Fatal(err)
			}
			if err := s.install(policies, configured); err != nil {
				t.Fatalf("an install: %v", err)
			}
			look("after an install")

			k.reachable[hop] = true
			s.repair()
			if got := k.lead(s.current.result.IPRules[0].Mark); got != hop.String() {
				t.Errorf("after the return the packets go to %s, want %s", got, hop)
			}
			if found := s.checkNextHopRoutes(); len(found) != 0 {
				t.Errorf("findings after the return = %+v, want none", found)
			}
		})
	}
}

const testInstances5 = `{"network":{"instance":{"red":{"table":"1001","interface":["eth5","eth6"]}}}}`

// handlerBus keeps the handler of each interface event.
type handlerBus struct{ handlers map[string]func(any) }

func (b *handlerBus) Emit(string, string, any) (int, error) { return 0, nil }

func (b *handlerBus) Subscribe(namespace, event string, handler func(any)) func() {
	if namespace == ifaceevents.Namespace {
		b.handlers[event] = handler
	}
	return func() { delete(b.handlers, event) }
}

// VALIDATES: an interface that comes up, an address of the default instance and an address
// of a named one each wake the worker, which writes the missing route and leaves one that is
// there. The end of a run of the plugin ends its subscriptions.
// PREVENTS: a next hop that stays owed because its event wakes nobody.
func TestPolicyNextHopRouteReturnsAtEachEvent(t *testing.T) {
	const hop = "10.5.0.9"
	k := newFakeKernel(hop)
	s := newFakeState(k)
	if err := s.install([]PolicyRoute{overMember("eth5", "red", hop)}, nil); err != nil {
		t.Fatal(err)
	}
	// The test is the worker, so it knows when a look has ended.
	s.worker.Do(func() { s.wake = make(chan struct{}, 1) })
	bus := &handlerBus{handlers: make(map[string]func(any))}
	stop := startRepairWorker(s, bus)
	look := func(event string) {
		t.Helper()
		handler := bus.handlers[event]
		if handler == nil {
			t.Fatalf("nobody listens for %s", event)
		}
		handler("{}")
		select {
		case <-s.wake:
		default:
			t.Fatalf("%s does not wake the worker", event)
		}
		wake := make(chan struct{}, 1)
		wake <- struct{}{}
		close(wake)
		s.repairOn(wake, nil)
	}
	for _, event := range []string{ifaceevents.EventUp, ifaceevents.EventAddrAdded, ifaceevents.EventInstanceAddrAdded} {
		k.routes = nil
		look(event)
		if len(k.routes) != 1 || k.routes[0].Member != "eth5" {
			t.Errorf("after %s the kernel holds routes %+v, want the one over eth5", event, k.routes)
		}
		k.writes = nil
		look(event)
		if len(k.writes) != 0 {
			t.Errorf("%s wrote %q over a route that is there", event, k.writes)
		}
	}
	stop()
	if len(bus.handlers) != 0 {
		t.Errorf("%d subscriptions stay after the end of the run", len(bus.handlers))
	}
}

// VALIDATES: an install that fails at any write leaves a policy of a member as it was, with
// its route, its rule and its guard, and nothing of the new one; a lost answer puts the old
// ze_pr back first. It holds when the next hop changes, and when the interface joins, leaves
// or changes its instance.
// PREVENTS: an undo that takes the route of the old member, or leaves the one of the new.
func TestPolicyInstallUndoOfMember(t *testing.T) {
	const a, b = "10.0.0.8", "10.0.0.9"
	refused := errors.New("refused by the test")
	outside := on(steering("p", a), "eth1")
	for _, change := range []struct {
		name     string
		old, new PolicyRoute
	}{
		{"another next hop", overMember("eth1", "red", a), overMember("eth1", "red", b)},
		{"another member", overMember("eth1", "red", a), overMember("eth2", "red", a)},
		{"another instance", overMember("eth1", "red", a), overMember("eth1", "blue", b)},
		{"it joins an instance", outside, overMember("eth1", "red", a)},
		{"it leaves its instance", overMember("eth1", "red", a), outside},
	} {
		for _, failure := range []string{"add route", "add rule", "ze_pr", "the lost answer"} {
			t.Run(change.name+", "+failure, func(t *testing.T) {
				k := newFakeKernel(a, b)
				k.router = map[string][]netip.Addr{"red": {netip.MustParseAddr("10.0.0.1")}, "blue": {netip.MustParseAddr("10.0.0.2")}}
				s := newFakeState(k)
				if err := s.install([]PolicyRoute{change.old}, nil); err != nil {
					t.Fatal(err)
				}
				result, leads := s.current.result, k.leads()
				k.writes = nil

				failed := false
				if failure == "the lost answer" {
					reconcile := s.reconcile
					s.reconcile = func() error {
						err := reconcile()
						if !failed {
							failed = true
							return refused
						}
						return err
					}
				} else {
					k.fail = func(write string) error {
						if !failed && strings.HasPrefix(write, failure) {
							failed = true
							return refused
						}
						return nil
					}
				}
				if err := s.install([]PolicyRoute{change.new}, nil); !errors.Is(err, refused) {
					t.Fatalf("install = %v, want the refusal", err)
				}
				if s.current.result != result {
					t.Error("the installed configuration changed")
				}
				if got := k.leads(); !maps.Equal(got, leads) {
					t.Errorf("the policy leads to %v, want %v", got, leads)
				}
				if !slices.Equal(k.rules, result.IPRules) || !slices.Equal(k.routes, result.AutoRoutes) {
					t.Errorf("the kernel holds rules %+v and routes %+v, want %+v and %+v", k.rules, k.routes, result.IPRules, result.AutoRoutes)
				}
				if found := unguardedMemberMarks(k.table, k.rules); len(found) != 0 {
					t.Errorf("terms %q mark packets of a member with no guard", found)
				}
				if failure == "the lost answer" {
					first := slices.Index(k.writes, "ze_pr")
					if first+1 >= len(k.writes) || k.writes[first+1] != "ze_pr" {
						t.Errorf("writes %q: the undo does not start with ze_pr", k.writes)
					}
				}
			})
		}
	}
}

// limitSections answers a configuration with eth0 in the default instance, eth1 in red and
// eth4 in blue, which all hold 10.1.0.0/16 and 10.2.0.0/16. policies is JSON.
func limitSections(policies ...string) []sdk.ConfigSection {
	const addresses = `{"unit":{"0":{"ipv4":{"address":["10.1.255.1/16","10.2.255.1/16"]}}}}`
	return []sdk.ConfigSection{
		{Root: configRoot, Data: `{"policy":{"route":{` + strings.Join(policies, ",") + `}}}`},
		{Root: "network", Data: `{"network":{"instance":{"red":{"table":"1001","interface":["eth1"]},"blue":{"table":"1002","interface":["eth4"]}}}}`},
		{Root: "interface", Data: `{"interface":{"backend":"kernel","ethernet":{"eth0":` + addresses + `,"eth1":` + addresses + `,"eth4":` + addresses + `}}}`},
	}
}

// limitPolicy answers the JSON of a policy named after its interface, with count rules.
func limitPolicy(interfaceName string, count int, then func(i int) string) string {
	rules := make([]string, count)
	for i := range rules {
		rules[i] = fmt.Sprintf(`"r%d":{"order":"%d","when":{"protocol":"tcp"},"then":{%s}}`, i, i, then(i))
	}
	return fmt.Sprintf(`"on-%s":{"interface":%q,"rule":{%s}}`, interfaceName, interfaceName, strings.Join(rules, ","))
}

// hopsFrom answers different next hops of 10.<net>.0.0/16.
func hopsFrom(net int) func(i int) string {
	return func(i int) string {
		return fmt.Sprintf(`"next-hop":"10.%d.%d.%d","accept":""`, net, (i+1)>>8, (i+1)&255)
	}
}

// startFrom runs what a start runs over k: it reads the sections and installs.
func startFrom(s *policyState, k *fakeKernel, sections []sdk.ConfigSection) error {
	policies, err := parsePolicySections(sections)
	if err != nil {
		return err
	}
	for i := range policies {
		for j := range policies[i].Rules {
			k.reachable[policies[i].Rules[j].Action.NextHop] = true
		}
	}
	return s.install(policies, nil)
}

// VALIDATES: with instances on the router, 500 next hops are accepted and 501 refused, for a
// member and for the default instance, at the check of a commit and at a start. One next hop
// in two instances counts twice. 500 next hops of a member are replaced by 500 others, and
// the undo of that fits too. The default instance takes 10,000 destinations and not 10,001.
// With no free table the commit fails and the running policy stays.
// PREVENTS: a count that takes the same address in two instances for one table.
func TestPolicyNextHopLimitWithInstance(t *testing.T) {
	tables := func(i int) string { return fmt.Sprintf(`"table":"%d","accept":""`, 20000+i) }
	const hopsRefused = "policy routing needs %d different next hops, and the limit is 500"
	for _, test := range []struct {
		name            string
		accepted, above []string
		refusal         string
	}{
		{
			"a member",
			[]string{limitPolicy("eth1", 500, hopsFrom(1))}, []string{limitPolicy("eth1", 501, hopsFrom(1))},
			fmt.Sprintf(hopsRefused, 501),
		},
		{
			"the default instance",
			[]string{limitPolicy("eth0", 500, hopsFrom(1))}, []string{limitPolicy("eth0", 501, hopsFrom(1))},
			fmt.Sprintf(hopsRefused, 501),
		},
		{
			"the same next hops in two instances",
			[]string{limitPolicy("eth1", 250, hopsFrom(1)), limitPolicy("eth4", 250, hopsFrom(1))},
			[]string{limitPolicy("eth1", 251, hopsFrom(1)), limitPolicy("eth4", 251, hopsFrom(1))},
			fmt.Sprintf(hopsRefused, 502),
		},
		{
			"the tables of the default instance",
			[]string{limitPolicy("eth0", 10000, tables)}, []string{limitPolicy("eth0", 10001, tables)},
			"10001 different destinations, and the limit is 10000",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			accepted, above := limitSections(test.accepted...), limitSections(test.above...)
			if err := verifyPolicyConfig(accepted); err != nil {
				t.Errorf("the check of a commit at the limit: %v", err)
			}
			requireRefusal(t, verifyPolicyConfig(above), test.refusal, "fix: ")
			k := newFakeKernel()
			requireRefusal(t, startFrom(newFakeState(k), k, above), test.refusal, "fix: ")
			if len(k.writes) != 0 {
				t.Errorf("a start that is refused wrote %d times", len(k.writes))
			}
		})
	}

	k := newFakeKernel()
	s := newFakeState(k)
	for _, net := range []int{1, 2, 1} {
		if err := startFrom(s, k, limitSections(limitPolicy("eth1", 500, hopsFrom(net)))); err != nil {
			t.Fatalf("500 next hops of a member: %v", err)
		}
		if len(k.routes) != 500 {
			t.Fatalf("the kernel holds %d routes, want 500", len(k.routes))
		}
	}
	old := s.snapshot()
	if err := startFrom(s, k, limitSections(limitPolicy("eth1", 500, hopsFrom(2)))); err != nil {
		t.Fatal(err)
	}
	if err := s.undo(old); err != nil {
		t.Fatalf("the undo at the limit: %v", err)
	}

	for table := autoTableBase; table <= autoTableMax; table++ {
		k.strange = append(k.strange, table)
	}
	leads := k.leads()
	k.writes = nil
	err := startFrom(s, k, limitSections(limitPolicy("eth1", 1, hopsFrom(2))))
	if !errors.Is(err, errNoNumbersLeft) {
		t.Fatalf("install with no free table = %v, want %v", err, errNoNumbersLeft)
	}
	if len(k.writes) != 0 || !maps.Equal(k.leads(), leads) {
		t.Errorf("the refused commit wrote %q", k.writes)
	}
}

// VALIDATES: while a restore adds the first network instance or deletes the last one, and
// fails after its switch, each mark of the default instance has its rule behind priority
// 1001, the last place of the local rule, after every write. It holds when the old ruleset
// comes back and when it does not. No rule of policy routing is between the two bands.
// PREVENTS: a policy of the default instance that takes the packets for the router while the
// interface component moves the local rule. That move is not a part of policy routing.
func TestPolicyRulesStayBehindTheLocalRule(t *testing.T) {
	const hop = "10.0.0.9"
	stays := on(steering("stays", 100), "eth0")
	without := []PolicyRoute{stays, on(steering("p", hop), "eth1")}
	with := []PolicyRoute{stays, overMember("eth1", "red", hop)}
	for _, change := range []struct {
		name     string
		old, new []PolicyRoute
	}{
		{"the first instance", without, with},
		{"the last instance", with, without},
	} {
		for _, complete := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, the old ruleset returns: %t", change.name, complete), func(t *testing.T) {
				f := &restoringFirewall{k: newFakeKernel(hop)}
				s := f.state()
				if err := s.install(change.old, nil); err != nil {
					t.Fatal(err)
				}
				checkMeaning(t, f.k)
				meaning := f.k.check
				f.k.check = func(write string) {
					meaning(write)
					if found := unguardedMemberMarks(f.k.table, f.k.rules); len(found) != 0 {
						t.Fatalf("after %q the terms %q of the default instance have a rule before the local rule", write, found)
					}
					for _, rule := range f.k.rules {
						if rule.Priority > 999 && rule.Priority < 10000 {
							t.Fatalf("after %q rule %+v is between the two bands", write, rule)
						}
					}
				}
				before, old := slices.Clone(f.registered), s.snapshot()
				f.owned = true
				s.beginReload()
				if err := s.install(change.new, nil); err != nil {
					t.Fatal(err)
				}
				if err := f.put(f.registered); err != nil { // The switch of the restore.
					t.Fatal(err)
				}
				if err := s.undo(old); err != nil {
					t.Fatal(err)
				}
				if complete {
					if err := f.put(before); err != nil {
						t.Fatal(err)
					}
				}
				f.owned = false
				s.endReload()
				s.settle()
				if !slices.Equal(f.k.rules, old.result.IPRules) {
					t.Errorf("rules = %+v, want those of the old configuration %+v", f.k.rules, old.result.IPRules)
				}
			})
		}
	}
}
