//go:build linux

// Design: docs/architecture/policyroute/policy-routing.md -- leftovers and lost routes in a real kernel
// Related: rules_integration_linux_test.go -- enterNamespace, buildDummyLink

package policyroute

import (
	"net"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/google/nftables"
	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/internal/test/userns"
)

// newKernelState answers a state over the kernel of this namespace. Its firewall is a
// bare table named ze_pr: the boot effect asks for the name alone.
func newKernelState(t *testing.T) *policyState {
	t.Helper()
	var registered []firewall.Table
	return &policyState{
		openKernel: policyRouting.openKernel,
		register:   func(tables []firewall.Table) error { registered = tables; return nil },
		reconcile: func() error {
			if len(registered) > 0 {
				addNftTable(t, policyRoutingTable)
			}
			return nil
		},
	}
}

func addNftTable(t *testing.T, name string) {
	t.Helper()
	conn, err := nftables.New()
	if err != nil {
		t.Fatal(err)
	}
	conn.AddTable(&nftables.Table{Family: nftables.TableFamilyINet, Name: name})
	if err := conn.Flush(); err != nil {
		t.Fatalf("add the nftables table %s: %v", name, err)
	}
}

// heldNow reads the policy routing of this namespace.
func heldNow(t *testing.T) (*translationResult, usedNumbers) {
	t.Helper()
	manager, err := newRuleManager()
	if err != nil {
		t.Fatal(err)
	}
	defer manager.close()
	held, used, err := manager.held()
	if err != nil {
		t.Fatal(err)
	}
	return held, used
}

// VALIDATES: the boot effect deletes the real table ze_pr, the rules and the routes of
// policy routing, and leaves another ze_* table, a foreign rule and a foreign route. A
// second run logs nothing.
// PREVENTS: a removal that works on the records of a process and not on the kernel.
func TestLeftPolicyNetNS(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	enterNamespace(t)
	link := buildDummyLink(t)
	earlier := newKernelState(t)
	if err := earlier.install([]PolicyRoute{steering("p", nextHop.String(), operatorTable)}, nil); err != nil {
		t.Fatal(err)
	}
	addNftTable(t, "ze_other")
	foreignRule, err := encodeIPRule(ipRuleSpec{Priority: 1500, Mark: 0x1, Mask: 0xFFFFFFFF, Table: operatorTable})
	if err != nil {
		t.Fatal(err)
	}
	if err := netlink.RuleAdd(foreignRule); err != nil {
		t.Fatal(err)
	}
	if err := netlink.RouteAdd(&netlink.Route{
		LinkIndex: link,
		Table:     2500,
		Protocol:  rtproto.Static,
		Scope:     netlink.SCOPE_LINK,
		Dst:       &net.IPNet{IP: probe.To4(), Mask: net.CIDRMask(32, 32)},
	}); err != nil {
		t.Fatal(err)
	}

	out := captureLeftLog(t)
	next := newKernelState(t)
	next.removeLeftAtStart()
	for _, text := range []string{"table inet ze_pr", "routing rule priority 10000", "route default via " + nextHop.String()} {
		if !strings.Contains(out.String(), text) {
			t.Errorf("the log does not name %q:\n%s", text, out)
		}
	}
	held, used := heldNow(t)
	if len(held.IPRules)+len(held.AutoRoutes) != 0 {
		t.Errorf("still in the kernel: %+v", held)
	}
	if !used.tables[2500] {
		t.Error("the route of another program is gone, or does not count as used")
	}
	conn, err := nftables.New()
	if err != nil {
		t.Fatal(err)
	}
	tables, err := conn.ListTablesOfFamily(nftables.TableFamilyINet)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(tables))
	for _, table := range tables {
		names = append(names, table.Name)
	}
	if !slices.Equal(names, []string{"ze_other"}) {
		t.Errorf("nftables tables = %q, want ze_other alone", names)
	}
	if err := netlink.RuleDel(foreignRule); err != nil {
		t.Errorf("the rule of another owner did not survive: %v", err)
	}

	out.Reset()
	next.removeLeftAtStart()
	if out.Len() != 0 {
		t.Errorf("a second look logged %q, want nothing", out)
	}
}

// VALIDATES: the kernel deletes the route of a next hop with its link, refuses it with
// errNextHopUnreachable while the link is down, and repair writes it once the link is up.
// An install with a next hop behind the link that is down is owed, over an empty table; one
// with a next hop in no configured prefix is refused, and the old policy steers on.
// PREVENTS: an errno of the kernel that the owing does not know, so a commit fails.
func TestPolicyNextHopRouteNetNS(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	enterNamespace(t)
	buildDummyLink(t)
	link, err := netlink.LinkByName("zepr0")
	if err != nil {
		t.Fatal(err)
	}
	configured := []configuredAddress{{Interface: "zepr0", Prefix: netip.PrefixFrom(localAddress, 24)}}
	s := newKernelState(t)
	if err := s.install([]PolicyRoute{steering("p", nextHop.String())}, configured); err != nil {
		t.Fatal(err)
	}
	gateway := func() string {
		t.Helper()
		routes, err := netlink.RouteGetWithOptions(probe, &netlink.RouteGetOptions{Mark: s.current.result.IPRules[0].Mark})
		if err != nil {
			return "none"
		}
		return routes[0].Gw.String()
	}
	if got := gateway(); got != nextHop.String() {
		t.Fatalf("a marked packet goes to %s, want %s", got, nextHop)
	}

	if err := netlink.LinkSetDown(link); err != nil {
		t.Fatal(err)
	}
	if found := s.checkNextHopRoutes(); len(found) != 1 {
		t.Fatalf("findings with the link down = %+v, want one", found)
	}
	const other = "192.0.2.3"
	if err := s.install([]PolicyRoute{steering("p", other)}, configured); err != nil {
		t.Fatalf("an install behind a link that is down: %v", err)
	}
	if got := gateway(); got != "none" {
		t.Errorf("a marked packet goes to %s while the route is owed, want no route", got)
	}
	if err := netlink.LinkSetUp(link); err != nil {
		t.Fatal(err)
	}
	s.repair()
	if got := gateway(); got != other {
		t.Errorf("after the link returned a marked packet goes to %s, want %s", got, other)
	}
	if found := s.checkNextHopRoutes(); len(found) != 0 {
		t.Errorf("findings after the return = %+v, want none", found)
	}

	err = s.install([]PolicyRoute{steering("p", "203.0.113.1")}, configured)
	requireRefusal(t, err, "203.0.113.1", "cannot be reached")
	if got := gateway(); got != other {
		t.Errorf("after the refusal a marked packet goes to %s, want %s", got, other)
	}
	held, _ := heldNow(t)
	if !slices.Equal(held.IPRules, s.current.result.IPRules) || !slices.Equal(held.AutoRoutes, s.current.result.AutoRoutes) {
		t.Errorf("the kernel holds %+v, want only %+v", held, s.current.result)
	}
}
