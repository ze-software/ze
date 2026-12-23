// Design: docs/architecture/testing/interop.md -- the decisions of the received Implicit NULL scenario, in both directions.
// Related: check_labeled_implicit_null_predicate.go -- the predicates judged here.
package bgp

import (
	"net/netip"
	"strings"
	"testing"
)

// labeledImplicitNullCheckerBranches drives every predicate of the scenario with
// an answer it must accept and with one answer per wrong reading.
//
// VALIDATES: a received label is read from the selected BGP row of its prefix,
// and a missing encapsulation only from an answer that shows one on the control.
// PREVENTS: a label dropped before show rib, label 3 or 0 pushed for FRR's
// prefix, an ordinary label lost, or an answer that measured nothing passing.
func labeledImplicitNullCheckerBranches(t *testing.T) {
	t.Run("received label", receivedLabelBranches)
	t.Run("kernel labels", kernelLabelBranches)
	t.Run("FIB failures", fibSyncFailureBranches)
}

func receivedLabelBranches(t *testing.T) {
	want := labeledRouteWant{
		prefix: netip.MustParsePrefix(labeledImplicitNullPrefix4), label: labeledImplicitNullLabel,
		nextHop: netip.MustParseAddr("172.30.0.3"),
	}
	const good = `{"routes":[{"prefix":"10.203.0.0/24","family":"ipv4/unicast","protocol":"bgp","selected":true,` +
		`"next-hop":"172.30.0.3","attributes":{"instance":2,"labels":[3]}}],"routes-total":1}`
	changed := func(from, to string) error {
		if !strings.Contains(good, from) {
			t.Fatalf("the answer holds no %q to change", from)
		}
		return requireReceivedLabel(strings.Replace(good, from, to, 1), want)
	}
	judgeAggregateCases(t, []aggregateVerdictCase{
		{"label 3 as received", requireReceivedLabel(good, want), true},
		{"no label", changed(`,"labels":[3]`, ""), false},
		{"another label", changed("[3]", "[0]"), false},
		{"a deeper stack", changed("[3]", "[3,100]"), false},
		{"another next hop", changed(`"172.30.0.3"`, `"172.30.0.9"`), false},
		{"no next hop", changed(`"172.30.0.3"`, "null"), false},
		{"another protocol", changed(`"bgp"`, `"static"`), false},
		{"a route not selected", changed("true", "false"), false},
		{"another prefix", changed("10.203.0.0/24", "10.203.0.0/16"), false},
		{"no route", requireReceivedLabel(`{"routes":[],"routes-total":0}`, want), false},
		{"no routes list", requireReceivedLabel("{}", want), false},
		{"no answer", requireReceivedLabel("", want), false},
	})
}

func kernelLabelBranches(t *testing.T) {
	const (
		connected = "172.30.0.0/24 dev eth0 proto kernel scope link src 172.30.0.2\n"
		plain     = "10.203.0.0/24 via 172.30.0.3 dev eth0 proto 250 metric 20\n"
		pushed    = "10.204.0.0/24  encap mpls  100 via 172.30.0.9 dev eth0 proto 250 metric 20\n"
	)
	received := labeledRouteWant{
		prefix: netip.MustParsePrefix(labeledImplicitNullPrefix4), label: labeledImplicitNullLabel,
		nextHop: netip.MustParseAddr("172.30.0.3"),
	}
	ordinary := labeledRouteWant{
		prefix: netip.MustParsePrefix(labeledOrdinaryPrefix4), label: labeledOrdinaryLabel4,
		nextHop: netip.MustParseAddr("172.30.0.9"), pushed: true,
	}
	wants := []labeledRouteWant{received, ordinary}
	judge := func(table string) error { return requireKernelLabels(connected+table, wants) }
	judgeAggregateCases(t, []aggregateVerdictCase{
		{"plain beside pushed", judge(plain + pushed), true},
		{"label 3 pushed", judge("10.203.0.0/24  encap mpls  3 via 172.30.0.3 dev eth0\n" + pushed), false},
		{"Explicit NULL pushed", judge("10.203.0.0/24  encap mpls  0 via 172.30.0.3 dev eth0\n" + pushed), false},
		{"another encapsulation", judge("10.203.0.0/24  encap ip id 0 via 172.30.0.3 dev eth0\n" + pushed), false},
		{"FRR's prefix missing", judge(pushed), false},
		{"FRR's prefix through another gateway", judge("10.203.0.0/24 via 172.30.0.9 dev eth0\n" + pushed), false},
		{"FRR's prefix discarded", judge("blackhole 10.203.0.0/24 proto 250\n" + pushed), false},
		{"the ordinary label lost", judge(plain + "10.204.0.0/24 via 172.30.0.9 dev eth0\n"), false},
		{"another ordinary label", judge(plain + strings.Replace(pushed, "100", "101", 1)), false},
		{"a deeper ordinary stack", judge(plain + strings.Replace(pushed, "100", "100/200", 1)), false},
		{"an encapsulation with no value", judge(plain + "10.204.0.0/24 via 172.30.0.9 dev eth0 encap mpls\n"), false},
		{"the control missing", judge(plain), false},
		{"no answer", requireKernelLabels("", wants), false},
		{"no control expected", requireKernelLabels(connected+plain, wants[:1]), false},
	})

	const table6 = "2001:db8:203::/48 via fd00:1e::3 dev eth0 proto 250 metric 20 pref medium\n" +
		"2001:db8:204::/48  encap mpls  300 via 2001:db8:9::9 dev eth0 proto 250 metric 20 pref medium\n"
	wants6 := []labeledRouteWant{
		{prefix: netip.MustParsePrefix(labeledImplicitNullPrefix6), nextHop: netip.MustParseAddr("fd00:1e::3"), label: labeledImplicitNullLabel},
		{prefix: netip.MustParsePrefix(labeledOrdinaryPrefix6), nextHop: netip.MustParseAddr(labeledOrdinaryNextHop6), label: labeledOrdinaryLabel6, pushed: true},
	}
	judgeAggregateCases(t, []aggregateVerdictCase{
		{"IPv6 plain beside pushed", requireKernelLabels(table6, wants6), true},
		{"IPv6 ordinary label lost", requireKernelLabels(strings.Replace(table6, " encap mpls  300", "", 1), wants6), false},
	})

	if _, err := kernelPrefixEncap(connected, received.prefix); err == nil {
		t.Error("a table without the prefix was read as a route with no encapsulation")
	}
}

func fibSyncFailureBranches(t *testing.T) {
	const other = `{"source":"bgp","code":"session-dropped","severity":"error","subject":"172.30.0.3"}`
	const failure = `{"source":"fib-kernel","code":"fib-sync-failure","severity":"error","subject":"10.203.0.0/24"}`
	judgeAggregateCases(t, []aggregateVerdictCase{
		{"no error", requireNoFIBSyncFailure(`{"count":0,"errors":[]}`), true},
		{"a null list of no error", requireNoFIBSyncFailure(`{"count":0,"errors":null}`), true},
		{"another error", requireNoFIBSyncFailure(`{"count":1,"errors":[` + other + `]}`), true},
		{"a route not programmed", requireNoFIBSyncFailure(`{"count":2,"errors":[` + other + `,` + failure + `]}`), false},
		{"a count above the list", requireNoFIBSyncFailure(`{"count":2,"errors":[` + other + `]}`), false},
		{"no count", requireNoFIBSyncFailure(`{"errors":[]}`), false},
		{"another answer", requireNoFIBSyncFailure("{}"), false},
		{"no answer", requireNoFIBSyncFailure(""), false},
	})
}
