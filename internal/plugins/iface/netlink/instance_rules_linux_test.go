//go:build linux

// Design: docs/architecture/policyroute/policy-routing.md -- one table of rule priorities
// Related: instance_rules_linux.go -- the rules this file moves

package ifacenetlink

import (
	"errors"
	"net"
	"strings"
	"testing"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/internal/test/userns"
	"github.com/ze-software/ze/internal/test/vrftest"
)

// addLocalRule adds a rule to the local table with no use of Ze's code, for one input
// interface when it names one.
func addLocalRule(t *testing.T, family, priority int, inputInterface string, protocol uint8) {
	t.Helper()
	if err := netlink.RuleAdd(localRuleOf(family, priority, inputInterface, protocol)); err != nil {
		t.Fatal(err)
	}
}

func deleteLocalRule(t *testing.T, family, priority int, inputInterface string, protocol uint8) {
	t.Helper()
	if err := netlink.RuleDel(localRuleOf(family, priority, inputInterface, protocol)); err != nil {
		t.Fatal(err)
	}
}

func localRuleOf(family, priority int, inputInterface string, protocol uint8) *netlink.Rule {
	rule := netlink.NewRule()
	rule.Family = family
	rule.Priority = priority
	rule.Table = unix.RT_TABLE_LOCAL
	rule.IifName = inputInterface
	rule.Protocol = protocol
	return rule
}

// VALIDATES: spec-vrf-3-linux-instances AC-25 -- a delete counts Ze's rules alone, and
// finds a rule with a selector in front of any of them before it deletes the first. A rule
// of the local table goes only while the other place has one, whoever added that.
// Method: read lists built by hand, with no kernel.
// PREVENTS: a delete that takes one of two rules and then stops, and a router with no rule
// of the local table.
//
// MUTATION: set front in ownRules only for the first own rule, or answer nil from
// requireOtherLocalRule at once.
func TestRulesOfADelete(t *testing.T) {
	const ze = uint8(rtproto.Iface)
	at := func(priority int, inputInterface string, protocol uint8) iprule.Installed {
		rule := localRuleOf(unix.AF_INET, priority, inputInterface, protocol)
		rule.Type = unix.FR_ACT_TO_TBL
		return iprule.Installed{Rule: *rule}
	}
	own, foreign := at(1001, "", ze), at(1001, "", unix.RTPROT_BOOT)
	selective := at(1001, "eth0", ze)
	for _, tc := range []struct {
		name   string
		held   []iprule.Installed
		count  int
		behind bool
	}{
		{"own", []iprule.Installed{own}, 1, false},
		{"the rule of another program in front", []iprule.Installed{foreign, own}, 1, false},
		{"only the rule of another program", []iprule.Installed{foreign}, 0, false},
		{"another program's selective rule in front", []iprule.Installed{at(1001, "eth0", unix.RTPROT_BOOT), own}, 1, false},
		{"a selective rule in front", []iprule.Installed{selective, own}, 1, true},
		{"a selective rule between two", []iprule.Installed{own, selective, own}, 2, true},
		{"a selective rule behind", []iprule.Installed{own, selective}, 1, false},
		{"a selective rule alone", []iprule.Installed{selective}, 0, false},
	} {
		count, front := ownRules(iprule.Local{Family: unix.AF_INET, WithInstance: true}, tc.held)
		if count != tc.count || (front != nil) != tc.behind {
			t.Errorf("%s: %d rules, front %+v; want %d and one in front: %v", tc.name, count, front, tc.count, tc.behind)
		}
	}

	local := iprule.Local{Family: unix.AF_INET}
	if err := requireOtherLocalRule(local, []iprule.Installed{at(0, "", unix.RTPROT_KERNEL), selective}); err == nil {
		t.Error("the delete at 0 was accepted with only a selective rule at 1001")
	}
	if err := requireOtherLocalRule(local, []iprule.Installed{foreign}); err != nil {
		t.Errorf("the delete at 0 with a rule at 1001: %v", err)
	}

	unread := selective
	unread.Unread = true
	for command, front := range map[string]*iprule.Installed{
		"ip rule del priority 1001 iif eth0 protocol 253 lookup 255": &selective,
		"ip -details rule show priority 1001":                        &unread,
	} {
		if fix := refuseFrontRule(front).Fix(); fix != command {
			t.Errorf("fix %q, want %q", fix, command)
		}
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-1 and AC-3 -- the local rule moves and comes
// back with no second one, whoever added the first, and only rules that do the same go. A
// lookup that finds no route in the table of an instance goes on to the main table, until
// the unreachable default route ends it. A default route of the instance wins over that
// one.
// PREVENTS: a packet of an instance that leaves by the default route of the router, a
// router that no longer finds its own addresses, and a rule of an operator deleted for
// having the priority of Ze's.
//
// AC-25: a rule of another program at 1001 stays, and Ze puts its own beside it.
//
// MUTATION: take the read of the rules out of AddInstanceRule, or DeleteFits out of
// isOwn (Ze then adds nothing beside the rule of another program). In DeleteInstanceRule
// take out the test of front, or requireOtherLocalRule. Take Metric out of unreachableDefault (the
// route of the instance then loses for IPv4). Take the metric or the destination out of
// isUnreachableDefault, or compare the protocol there.
func TestInstanceRulesNetNS(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	backend := instanceBackend(t)
	addInstance(t, backend, "red", redTable, redMark)
	if err := backend.SetAdminUp("red"); err != nil {
		t.Fatal(err)
	}
	vrftest.AddDummy(t, "out0", nil, "198.51.100.1/24", "2001:db8:2::1/64")
	vrftest.AddDummy(t, "red0", readLink(t, "red"), "192.0.2.1/24", "2001:db8:1::1/64")
	for _, family := range []struct {
		name                                 string
		v6                                   bool
		own, far, everything, outVia, redVia string
	}{
		{"IPv4", false, "198.51.100.1", "203.0.113.9", "0.0.0.0/0", "198.51.100.254", "192.0.2.254"},
		{"IPv6", true, "2001:db8:2::1", "2001:db8:9::9", "::/0", "2001:db8:2::fe", "2001:db8:1::fe"},
	} {
		t.Run(family.name, func(t *testing.T) {
			checkLocalRuleMoves(t, backend, family.v6, family.own)
			checkInstanceLookup(t, backend, family.v6, family.far, family.everything, family.outVia, family.redVia)
		})
	}
	if err := backend.DeleteInstanceRule(iface.InstanceRuleUnspecified, false); err == nil {
		t.Error("a delete that names no rule was accepted")
	}
	if err := backend.ReplaceUnreachableDefault(unix.RT_TABLE_MAIN, false); err == nil {
		t.Error("an unreachable default route was written in the main table")
	}
	if err := backend.AddRouteInTable("out0", "203.0.113.0/24", "198.51.100.254", 0, rtproto.Iface, unix.RT_TABLE_MAIN); err == nil {
		t.Error("the route method of an instance wrote in the main table")
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-24 -- the two answers of a kernel without the
// family, or without routing rules, have the name the interface component looks for. Another
// failure has not.
//
// MUTATION: take one of the two errors out of namedFamilyError, or name every error.
func TestAbsentFamilyIsNamed(t *testing.T) {
	for cause, absent := range map[error]bool{unix.EAFNOSUPPORT: true, unix.EOPNOTSUPP: true, unix.ENOBUFS: false} {
		err := namedFamilyError(cause)
		if errors.Is(err, iface.ErrAddressFamilyAbsent) != absent {
			t.Errorf("%v: error %v is of an absent family: %v, want %v", cause, err, !absent, absent)
		}
		if !errors.Is(err, cause) {
			t.Errorf("error %v lost its cause %v", err, cause)
		}
	}
}

func checkLocalRuleMoves(t *testing.T, backend *netlinkBackend, v6 bool, own string) {
	t.Helper()
	change := func(what string, do func(iface.InstanceRule, bool) error, rule iface.InstanceRule) {
		t.Helper()
		if err := do(rule, v6); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		routes, err := netlink.RouteGet(net.ParseIP(own))
		if err != nil {
			t.Fatalf("%s: look up %s, an address of the router: %v", what, own, err)
		}
		if routes[0].Type != unix.RTN_LOCAL {
			t.Errorf("%s: the route to %s, an address of the router, has type %d, want local", what, own, routes[0].Type)
		}
	}
	expect := func(what string, atStart, moved int) {
		t.Helper()
		if got := countRules(t, backend, iface.LocalRule, v6); got != atStart {
			t.Errorf("%s: %d local rules at 0, want %d", what, got, atStart)
		}
		if got := countRules(t, backend, iface.LocalRuleWithInstance, v6); got != moved {
			t.Errorf("%s: %d local rules at 1001, want %d", what, got, moved)
		}
	}
	family := ruleFamily(v6)
	refused := func(what string, rule iface.InstanceRule, command string) {
		t.Helper()
		err := backend.DeleteInstanceRule(rule, v6)
		if err == nil {
			t.Fatalf("%s: the delete was accepted", what)
		}
		if !strings.HasSuffix(err.Error(), "fix: ip "+command) {
			t.Errorf("%s: error %q does not end with the command %q", what, err, command)
		}
	}
	prefix := ""
	if v6 {
		prefix = "-6 "
	}

	expect("at the start", 1, 0)
	addLocalRule(t, family, iprule.LocalPriorityWithInstance, "", unix.RTPROT_BOOT)
	for range 2 {
		change("add beside the rule of another program", backend.AddInstanceRule, iface.LocalRuleWithInstance)
		expect("an add beside the rule of another program", 1, 2)
	}
	change("delete at 0", backend.DeleteInstanceRule, iface.LocalRule)
	expect("the rule moved", 0, 2)
	refused("a delete of the last local rules", iface.LocalRuleWithInstance, prefix+"rule add priority 0 lookup local")
	expect("a refused delete at 1001", 0, 2)

	// A rule for one interface in front of the one at 0.
	addLocalRule(t, family, iprule.LocalPriority, "out0", unix.RTPROT_BOOT)
	change("add at 0", backend.AddInstanceRule, iface.LocalRule)
	refused("a delete at 0 behind a rule for one interface", iface.LocalRule, prefix+"rule del priority 0 iif out0 protocol 3 lookup 255")
	expect("a refused delete at 0", 1, 2)
	deleteLocalRule(t, family, iprule.LocalPriority, "out0", unix.RTPROT_BOOT)

	// Only Ze's own goes, although the one of another program comes first.
	change("delete at 1001", backend.DeleteInstanceRule, iface.LocalRuleWithInstance)
	expect("the rule of another program alone", 1, 1)
	change("second delete at 1001", backend.DeleteInstanceRule, iface.LocalRuleWithInstance)
	expect("the rule of another program after a second delete", 1, 1)

	// A rule for one interface that has the protocol of Ze: its own stays behind it.
	addLocalRule(t, family, iprule.LocalPriorityWithInstance, "out0", uint8(rtproto.Iface))
	change("add at 1001 behind a rule for one interface", backend.AddInstanceRule, iface.LocalRuleWithInstance)
	change("delete at 1001 behind a rule for one interface", backend.DeleteInstanceRule, iface.LocalRuleWithInstance)
	expect("the rule of Ze stays", 1, 2)
	if !holdsRuleFor(t, backend, v6, "out0") {
		t.Fatal("the rule for one interface is gone")
	}
	deleteLocalRule(t, family, iprule.LocalPriorityWithInstance, "out0", uint8(rtproto.Iface))
	deleteLocalRule(t, family, iprule.LocalPriorityWithInstance, "", unix.RTPROT_BOOT)
	change("last delete at 1001", backend.DeleteInstanceRule, iface.LocalRuleWithInstance)
	expect("the rule is back", 1, 0)
}

func holdsRuleFor(t *testing.T, backend *netlinkBackend, v6 bool, inputInterface string) bool {
	t.Helper()
	held, err := backend.InstanceRules(v6)
	if err != nil {
		t.Fatal(err)
	}
	for i := range held {
		if held[i].InputInterface == inputInterface {
			return true
		}
	}
	return false
}

func checkInstanceLookup(t *testing.T, backend *netlinkBackend, v6 bool, far, everything, outVia, redVia string) {
	t.Helper()
	// leavesBy answers the device a packet of red to far leaves by, or "" for none.
	leavesBy := func() string {
		t.Helper()
		routes, err := netlink.RouteGetWithOptions(net.ParseIP(far), &netlink.RouteGetOptions{Oif: "red"})
		if err != nil {
			return ""
		}
		if routes[0].Type != unix.RTN_UNICAST {
			return ""
		}
		link, err := netlink.LinkByIndex(routes[0].LinkIndex)
		if err != nil {
			t.Fatal(err)
		}
		return link.Attrs().Name
	}
	if err := backend.AddRoute("out0", everything, outVia, 0, rtproto.Iface); err != nil {
		t.Fatal(err)
	}
	if got := leavesBy(); got != "out0" {
		t.Errorf("with no route in the table of red a packet leaves by %q, want out0 by the next rule", got)
	}
	expectDefault := func(what string, want bool) {
		t.Helper()
		held, err := backend.HasUnreachableDefault(redTable, v6)
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		if held != want {
			t.Errorf("%s: the table has the unreachable default route: %v, want %v", what, held, want)
		}
	}
	expectDefault("an empty table", false)
	// Two routes that are not it, and then the one of an operator.
	_, everywhere, err := net.ParseCIDR(everything)
	if err != nil {
		t.Fatal(err)
	}
	_, one, err := net.ParseCIDR(far + map[bool]string{false: "/32", true: "/128"}[v6])
	if err != nil {
		t.Fatal(err)
	}
	const other = 77
	byHand := func(destination *net.IPNet, metric int) *netlink.Route {
		return &netlink.Route{Dst: destination, Table: int(redTable), Type: unix.RTN_UNREACHABLE, Protocol: unix.RTPROT_BOOT, Priority: metric}
	}
	for _, tc := range []struct {
		what  string
		route *netlink.Route
		want  bool
	}{
		{"another metric", byHand(everywhere, other), false},
		{"another destination", byHand(one, int(iprule.UnreachableDefaultMetric)), false},
		{"the route of an operator", byHand(everywhere, int(iprule.UnreachableDefaultMetric)), true},
	} {
		if err := netlink.RouteAdd(tc.route); err != nil {
			t.Fatalf("%s: %v", tc.what, err)
		}
		expectDefault(tc.what, tc.want)
		if err := netlink.RouteDel(tc.route); err != nil {
			t.Fatalf("%s: %v", tc.what, err)
		}
	}
	for range 2 {
		if err := backend.ReplaceUnreachableDefault(redTable, v6); err != nil {
			t.Fatal(err)
		}
	}
	expectDefault("after the write", true)
	if got := leavesBy(); got != "" {
		t.Errorf("past the unreachable default route a packet of red leaves by %q", got)
	}

	const metric = 10
	if err := backend.AddRouteInTable("red0", everything, redVia, metric, rtproto.Iface, redTable); err != nil {
		t.Fatal(err)
	}
	if got := leavesBy(); got != "red0" {
		t.Errorf("with a default route in red a packet leaves by %q, want red0", got)
	}
	routes, err := backend.ListRoutesInTable("red0", everything, redTable)
	if err != nil {
		t.Fatal(err)
	}
	if len(routes) != 1 {
		t.Fatalf("listed %+v in the table of red, want one default route over red0", routes)
	}
	if routes[0].Metric != metric || routes[0].Gateway != redVia {
		t.Errorf("listed %+v, want metric %d and gateway %s", routes[0], metric, redVia)
	}
	if routes, err = backend.ListRoutes("red0", everything); err != nil || len(routes) != 0 {
		t.Errorf("the main table answers %v (error %v) over red0, want no route", routes, err)
	}
	if err := backend.RemoveRouteInTable("red0", everything, redVia, metric, rtproto.Iface, redTable); err != nil {
		t.Fatal(err)
	}
	if got := leavesBy(); got != "" {
		t.Errorf("after its default route went a packet of red leaves by %q", got)
	}
	for range 2 {
		if err := backend.DeleteUnreachableDefault(redTable, v6); err != nil {
			t.Fatal(err)
		}
	}
	expectDefault("after the delete", false)
	if got := leavesBy(); got != "out0" {
		t.Errorf("after the unreachable default route went a packet leaves by %q, want out0", got)
	}
}
