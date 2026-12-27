// Design: docs/architecture/policyroute/policy-routing.md -- the arrival rule, and the guard of a member
// Related: guard.go -- arrivalRule, guardList and the sets

package policyroute

import (
	"errors"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/firewall"
)

// on puts a policy on interfaces, each written "name" or "name@instance".
func on(policy PolicyRoute, interfaces ...string) PolicyRoute {
	policy.Interfaces = nil
	for _, text := range interfaces {
		name, instance, _ := strings.Cut(text, "@")
		policy.Interfaces = append(policy.Interfaces, InterfaceSpec{Name: name, Instance: instance})
	}
	return policy
}

func mustTranslate(t *testing.T, policies ...PolicyRoute) *translationResult {
	t.Helper()
	result, err := newAllocator().translate(policies)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

// unguardedMemberMarks lists the terms outside a guard that set a mark whose routing rule
// is in the band of members.
func unguardedMemberMarks(table *firewall.Table, rules []ipRuleSpec) []string {
	if table == nil {
		return nil
	}
	var found []string
	for _, chain := range table.Chains {
		if strings.HasPrefix(chain.Name, guardChainPrefix) {
			continue
		}
		for _, term := range chain.Terms {
			for _, action := range term.Actions {
				mark, ok := action.(firewall.SetMark)
				if !ok {
					continue
				}
				if slices.ContainsFunc(rules, func(rule ipRuleSpec) bool { return rule.Mark == mark.Value && rule.Priority < 1000 }) {
					found = append(found, term.Name)
				}
			}
		}
	}
	return found
}

// VALIDATES: the first rule of each table that marks matches every mark of policy routing
// and no other, and jumps to a chain that returns the device of an instance before it
// clears the mark; a table that only accepts, drops or sets the MSS has none.
// PREVENTS: a marked packet that comes back in and circles, and a member's own mark cleared
// on its second pass.
func TestPolicyArrivalRule(t *testing.T) {
	for name, policy := range map[string]PolicyRoute{
		"the default instance": steering("p", 100),
		"a member":             on(steering("p", 100), "eth1@red"),
		"a next hop":           steering("p", "192.0.2.1"),
	} {
		t.Run(name, func(t *testing.T) {
			table := mustTranslate(t, policy).Tables[0]
			first := table.Chains[0].Terms[0]
			match, ok := first.Matches[0].(firewall.MatchMark)
			if !ok || len(first.Matches) != 1 {
				t.Fatalf("the first rule matches %+v, want one mark", first.Matches)
			}
			for mark, want := range map[uint32]bool{0x4FFFF: false, 0x50000: true, 0x5FFFF: true, 0x60000: false, 0x5a000001: false} {
				if got := mark&match.Mask == match.Value; got != want {
					t.Errorf("the arrival rule matches mark %#x = %v, want %v", mark, got, want)
				}
			}
			if want := []firewall.Action{firewall.Jump{Target: arrivalChain}}; !reflect.DeepEqual(first.Actions, want) {
				t.Errorf("the first rule does %+v, want %+v", first.Actions, want)
			}
			at := slices.IndexFunc(table.Chains, func(chain firewall.Chain) bool { return chain.Name == arrivalChain })
			if at < 0 {
				t.Fatal("the arrival chain is missing")
			}
			terms := table.Chains[at].Terms
			if table.Chains[at].IsBase || len(terms) != 2 {
				t.Fatalf("arrival chain = %+v, want two rules and no hook", table.Chains[at])
			}
			if !reflect.DeepEqual(terms[0].Matches, []firewall.Match{firewall.MatchInputInterfaceKind{Kind: "vrf"}}) ||
				!reflect.DeepEqual(terms[0].Actions, []firewall.Action{firewall.Return{}}) {
				t.Errorf("the first arrival rule is %+v, want a return for the kind vrf", terms[0])
			}
			if len(terms[1].Matches) != 0 || !reflect.DeepEqual(terms[1].Actions, []firewall.Action{firewall.SetMark{Value: 0, Mask: 0xFFFFFFFF}}) {
				t.Errorf("the second arrival rule is %+v, want the mark cleared", terms[1])
			}
		})
	}

	quiet := steering("p", 100, 200, 300)
	quiet.Rules[0].Action = PolicyAction{Disposition: DispositionAccept}
	quiet.Rules[1].Action = PolicyAction{Disposition: DispositionDrop}
	quiet.Rules[2].Action = PolicyAction{Disposition: DispositionContinue, TCPMSS: 1436}
	table := mustTranslate(t, on(quiet, "eth0", "eth1@red")).Tables[0]
	if len(table.Chains) != 1 || len(table.Chains[0].Terms) != 6 || len(table.Sets) != 0 {
		t.Errorf("a policy that marks nothing gives %+v, want its six rules alone", table)
	}
}

// VALIDATES: with no member, the table is the rules of the policies behind the arrival
// rule: no guard, no set. A member gives both, as the positive control.
// PREVENTS: a change of ze_pr on every router for the sake of network instances.
func TestPolicyTableUnchangedWithoutInstance(t *testing.T) {
	plain := mustTranslate(t, steering("p", 100))
	table := plain.Tables[0]
	if len(table.Chains) != 2 || len(table.Sets) != 0 || len(plain.guarded) != 0 {
		t.Fatalf("table = %+v, want the hook and the arrival chain alone", table)
	}
	want := []firewall.Term{{
		Name:    "p-r0",
		Matches: []firewall.Match{firewall.MatchInputInterface{Name: "eth0"}, firewall.MatchProtocol{Protocol: "tcp"}},
		Actions: []firewall.Action{firewall.SetMark{Value: fwmarkBase, Mask: 0xFFFFFFFF}, firewall.Accept{}},
	}}
	if got := policyTerms(t, table); !reflect.DeepEqual(got, want) {
		t.Errorf("rules = %+v, want %+v", got, want)
	}

	member := mustTranslate(t, on(steering("p", 100), "eth0@red"))
	if len(member.Tables[0].Chains) != 3 || len(member.Tables[0].Sets) != 2 || !slices.Equal(member.guarded, []string{"red"}) {
		t.Errorf("table of a member = %+v, want a guard and two sets", member.Tables[0])
	}
}

// VALIDATES: on a member the MSS is set before the jump, the guard returns the addresses of
// the router and IPv6 multicast and then marks, and the next rule of the policy follows.
// PREVENTS: a guard that ends the policy, or that leaves a packet for the router marked.
func TestPolicyGuardKeepsLaterTerms(t *testing.T) {
	policy := on(steering("p", 100, 200), "eth1@red")
	policy.Rules[0].Action.TCPMSS = 1400
	policy.Rules[1].Action = PolicyAction{Disposition: DispositionDrop}
	result := mustTranslate(t, policy)
	table := result.Tables[0]

	terms := policyTerms(t, table)
	if len(terms) != 2 {
		t.Fatalf("rules = %+v, want the two of the policy", terms)
	}
	if want := []firewall.Action{firewall.SetTCPMSS{Size: 1400}, firewall.Jump{Target: "guard-1"}}; !reflect.DeepEqual(terms[0].Actions, want) {
		t.Errorf("the marking rule does %+v, want %+v", terms[0].Actions, want)
	}
	if want := []firewall.Action{firewall.Drop{}}; !reflect.DeepEqual(terms[1].Actions, want) {
		t.Errorf("the rule after it does %+v, want %+v", terms[1].Actions, want)
	}

	guard := table.Chains[2]
	matches := []firewall.Match{
		firewall.MatchInSet{SetName: "member4_red", MatchField: firewall.SetFieldDestAddr, ProvidedType: firewall.SetTypeIPv4},
		firewall.MatchInSet{SetName: "member6_red", MatchField: firewall.SetFieldDestAddr, ProvidedType: firewall.SetTypeIPv6},
		firewall.MatchDestinationAddress{Prefixes: []netip.Prefix{netip.MustParsePrefix("ff00::/8")}},
	}
	if guard.Name != "guard-1" || guard.IsBase || len(guard.Terms) != len(matches)+1 {
		t.Fatalf("guard = %+v, want three returns and the mark", guard)
	}
	for i, match := range matches {
		if !reflect.DeepEqual(guard.Terms[i].Matches, []firewall.Match{match}) || !reflect.DeepEqual(guard.Terms[i].Actions, []firewall.Action{firewall.Return{}}) {
			t.Errorf("guard rule %d = %+v, want a return for %+v", i, guard.Terms[i], match)
		}
	}
	last := guard.Terms[len(matches)]
	if want := []firewall.Action{firewall.SetMark{Value: result.IPRules[0].Mark, Mask: 0xFFFFFFFF}, firewall.Accept{}}; len(last.Matches) != 0 || !reflect.DeepEqual(last.Actions, want) {
		t.Errorf("the guard ends with %+v, want %+v", last, want)
	}
	t.Run("continue leaves Accept off the guard", func(t *testing.T) {
		cont := on(steering("p", 100, 200), "eth1@red")
		cont.Rules[0].Action.Disposition = DispositionContinue
		cont.Rules[0].Action.TCPMSS = 1400
		cont.Rules[1].Action = PolicyAction{Disposition: DispositionDrop}
		res := mustTranslate(t, cont)
		guard := res.Tables[0].Chains[2]
		last := guard.Terms[len(matches)]
		if want := []firewall.Action{firewall.SetMark{Value: res.IPRules[0].Mark, Mask: 0xFFFFFFFF}}; len(last.Matches) != 0 || !reflect.DeepEqual(last.Actions, want) {
			t.Errorf("the continue guard ends with %+v, want %+v", last, want)
		}
	})
}

// VALIDATES: only the rule of a member has a guard and a priority of 100 to 999. When its
// interface joins an instance it gets a fresh mark, the guard and the other band, and
// loses them when it leaves or the commit is undone. After every write, no mark of the
// member band is set outside a guard.
// PREVENTS: a mark that keeps its number and changes its place before the local rule.
func TestPolicyGuardOnlyForMembers(t *testing.T) {
	outside := []PolicyRoute{on(steering("p", 100), "eth0", "eth1")}
	joined := []PolicyRoute{on(steering("p", 100), "eth0", "eth1@red")}
	k := newFakeKernel()
	k.router = map[string][]netip.Addr{"red": {netip.MustParseAddr("10.0.0.1")}}
	s := newFakeState(k)
	k.check = func(write string) {
		if found := unguardedMemberMarks(k.table, k.rules); len(found) != 0 {
			t.Fatalf("after %q the rules %q set a mark of the member band with no guard", write, found)
		}
	}
	expect := func(when string, guards int, priorities ...int) {
		t.Helper()
		if got := len(k.table.Chains) - 2; got != guards {
			t.Errorf("%s: %d guards, want %d", when, got, guards)
		}
		var got []int
		for _, rule := range k.rules {
			got = append(got, rule.Priority)
		}
		slices.Sort(got)
		if !slices.Equal(got, priorities) {
			t.Errorf("%s: priorities %v, want %v", when, got, priorities)
		}
	}

	if err := s.install(outside, nil); err != nil {
		t.Fatal(err)
	}
	expect("no member", 0, 10000)
	mark := k.rules[0].Mark
	old := s.snapshot()
	if err := s.install(joined, nil); err != nil {
		t.Fatal(err)
	}
	expect("eth1 joined", 1, 100, 10000)
	for _, rule := range k.rules {
		if rule.Priority == 100 && rule.Mark == mark {
			t.Error("the member kept the mark of the default instance")
		}
	}
	if err := s.undo(old); err != nil {
		t.Fatal(err)
	}
	expect("the undo", 0, 10000)
	if err := s.install(joined, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.install(outside, nil); err != nil {
		t.Fatal(err)
	}
	expect("eth1 left", 0, 10000)
}

// VALIDATES: one configuration takes 900 destinations for members beside 10,000 for the
// default instance, and 901 for members are refused.
// PREVENTS: one band that takes the room of the other.
func TestPolicyRuleCapWithInstance(t *testing.T) {
	tables := func(count int) []any {
		all := make([]any, count)
		for i := range all {
			all[i] = 10000 + i
		}
		return all
	}
	outside := steering("outside", tables(10000)...)
	result := mustTranslate(t, outside, on(steering("inside", tables(900)...), "eth1@red"))
	if last := result.IPRules[len(result.IPRules)-1].Priority; last != 999 {
		t.Errorf("the last rule of a member has priority %d, want 999", last)
	}
	_, err := newAllocator().translate([]PolicyRoute{outside, on(steering("inside", tables(901)...), "eth1@red")})
	requireRefusal(t, err, "needs 901 ", "limit is 900")
}

// VALIDATES: the sets of an instance hold its own router addresses and no other instance's;
// one address event changes one element and no rule; an unchanged commit reads the
// addresses too; a failed read or write raises the doctor code, and the next event clears it.
// PREVENTS: a guard that misses an address without a word.
func TestPolicyGuardAddresses(t *testing.T) {
	for text, want := range map[string]string{
		"10.0.0.1/24":        "10.0.0.1 10.0.0.255",
		"10.0.0.1/30":        "10.0.0.1 10.0.0.3",
		"10.0.0.1/31":        "10.0.0.1",
		"10.0.0.1/32":        "10.0.0.1",
		"2001:db8:0:1::5/64": "2001:db8:0:1::5 2001:db8:0:1::",
		"2001:db8::5/127":    "2001:db8::5",
		"2001:db8::5/128":    "2001:db8::5",
	} {
		var got []string
		for _, address := range routerAddresses(netip.MustParsePrefix(text)) {
			got = append(got, address.String())
		}
		if strings.Join(got, " ") != want {
			t.Errorf("the router addresses of %s are %q, want %q", text, got, want)
		}
	}

	parse := func(texts ...string) []netip.Addr {
		var addresses []netip.Addr
		for _, text := range texts {
			addresses = append(addresses, netip.MustParseAddr(text))
		}
		return addresses
	}
	k := newFakeKernel()
	k.router = map[string][]netip.Addr{"red": parse("10.0.0.1", "10.0.0.255", "2001:db8::1", "10.0.0.1"), "blue": parse("10.9.0.1")}
	s := newFakeState(k)
	elements := func(name string) string {
		for _, set := range k.table.Sets {
			if set.Name == name {
				return setElementValues(set)
			}
		}
		return "no set"
	}
	policies := []PolicyRoute{on(steering("p", 100), "eth1@red")}
	if err := s.install(policies, nil); err != nil {
		t.Fatal(err)
	}
	if got := elements("member4_red"); got != "10.0.0.1,10.0.0.255" {
		t.Errorf("member4_red = %s", got)
	}
	if got := elements("member6_red"); got != "2001:db8::1" {
		t.Errorf("member6_red = %s", got)
	}

	k.writes = nil
	k.router["red"] = append(k.router["red"], parse("10.0.1.1")...)
	s.refreshGuards()
	if want := []string{"add element 10.0.1.1 to member4_red"}; !slices.Equal(k.writes, want) {
		t.Errorf("writes of one event = %q, want %q", k.writes, want)
	}
	if !strings.Contains(setElementValues(s.current.result.Tables[0].Sets[0]), "10.0.1.1") {
		t.Error("the registered table misses the address, so a table made again would too")
	}

	k.writes = nil
	k.router["red"] = parse("10.0.0.1", "10.0.0.255", "2001:db8::1")
	if err := s.install(policies, nil); err != nil {
		t.Fatal(err)
	}
	if want := []string{"del element 10.0.1.1 from member4_red"}; !slices.Equal(k.writes, want) {
		t.Errorf("writes of an unchanged commit = %q, want %q", k.writes, want)
	}

	refused := errors.New("refused by the test")
	k.router["red"] = parse("10.0.0.2")
	k.fail = func(write string) error {
		if strings.Contains(write, " element ") {
			return refused
		}
		return nil
	}
	s.refreshGuards()
	found := s.checkGuards()
	if len(found) != 1 || found[0].Code != codePolicyRouteGuard || !strings.Contains(found[0].Message, "red") {
		t.Fatalf("findings after a failed write = %+v, want one %s that names red", found, codePolicyRouteGuard)
	}
	k.fail = nil
	s.refreshGuards()
	if found := s.checkGuards(); len(found) != 0 || elements("member4_red") != "10.0.0.2" {
		t.Errorf("after the next event: findings %+v, member4_red %s", found, elements("member4_red"))
	}

	k.unread = refused
	s.refreshGuards()
	if len(s.checkGuards()) != 1 || elements("member4_red") != "10.0.0.2" {
		t.Error("a failed read is not reported, or changed the set")
	}
	if err := s.install([]PolicyRoute{on(steering("p", 200), "eth1@red")}, nil); !errors.Is(err, refused) {
		t.Errorf("an install that cannot read the addresses = %v, want %v", err, refused)
	}
}
