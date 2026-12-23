// Design: docs/architecture/testing/interop.md -- the decisions of the BGP aggregation scenario, in both directions.
// Related: check_aggregate_frr_predicate.go -- the predicates judged here.
package bgp

import (
	"encoding/hex"
	"net/netip"
	"slices"
	"strings"
	"testing"
)

// aggregateFRRCheckerBranches drives every predicate of the aggregation
// scenario with an answer it must accept and with one answer per wrong reading.
//
// VALIDATES: the aggregate is accepted only with every attribute Ze owes it,
// and an absence only from a complete answer that holds its control.
// PREVENTS: a wrong origin AS, a missing ATOMIC_AGGREGATE, a covering or
// neighboring prefix, or an answer that measured nothing passing the scenario.
func aggregateFRRCheckerBranches(t *testing.T) {
	t.Run("aggregate received", aggregateReceivedBranches)
	t.Run("FRR table", aggregateTableBranches)
	t.Run("kernel table", aggregateKernelBranches)
	t.Run("UPDATE dump", aggregateDumpBranches)
}

type aggregateVerdictCase struct {
	name  string
	err   error
	valid bool
}

func judgeAggregateCases(t *testing.T, cases []aggregateVerdictCase) {
	t.Helper()
	for _, question := range cases {
		if question.valid && question.err != nil {
			t.Errorf("%s: refused: %v", question.name, question.err)
		}
		if !question.valid && question.err == nil {
			t.Errorf("%s: accepted", question.name)
		}
	}
}

func aggregateReceivedBranches(t *testing.T) {
	ze := netip.MustParseAddr("172.30.0.2")
	const good = `{"prefix":"10.246.0.0/16","paths":[{"aspath":{"string":"65000","length":1},"origin":"IGP",` +
		`"atomicAggregate":true,"aggregatorAs":65000,"aggregatorId":"172.30.0.2","valid":true,"nexthops":[{"ip":"172.30.0.2"}]}]}`
	changed := func(from, to string) error {
		if !strings.Contains(good, from) {
			t.Fatalf("the answer holds no %q to change", from)
		}
		return requireAggregateReceived(strings.Replace(good, from, to, 1), ze)
	}
	judgeAggregateCases(t, []aggregateVerdictCase{
		{"the default aggregate", requireAggregateReceived(good, ze), true},
		{"the contributor's AS left in the path", changed(`"string":"65000"`, `"string":"65000 65001"`), false},
		{"an AS_SET", changed(`"string":"65000"`, `"string":"65000 {65001}"`), false},
		{"no ATOMIC_AGGREGATE", changed(`"atomicAggregate":true,`, ""), false},
		{"no AGGREGATOR", changed(`"aggregatorAs":65000,"aggregatorId":"172.30.0.2",`, ""), false},
		{"the contributor as aggregator AS", changed(`"aggregatorAs":65000`, `"aggregatorAs":65001`), false},
		{"another aggregator ID", changed(`"aggregatorId":"172.30.0.2"`, `"aggregatorId":"172.30.0.3"`), false},
		{"an unreadable aggregator ID", changed(`"aggregatorId":"172.30.0.2"`, `"aggregatorId":""`), false},
		{"the contributor's next hop", changed(`"ip":"172.30.0.2"`, `"ip":"172.30.0.3"`), false},
		{"another prefix", changed(`"prefix":"10.246.0.0/16"`, `"prefix":"10.246.1.0/24"`), false},
		{"an invalid route", changed(`"valid":true`, `"valid":false`), false},
		{"an absent prefix", requireAggregateReceived("{}", ze), false},
		{"no answer", requireAggregateReceived("", ze), false},
	})
}

func aggregateTableBranches(t *testing.T) {
	table := func(prefixes ...string) string {
		var routes []string
		for _, prefix := range prefixes {
			routes = append(routes, `"`+prefix+`":[{}]`)
		}
		return `{"vrfId":0,"vrfName":"default","tableVersion":4,"routerId":"172.30.0.15","routes":{` + strings.Join(routes, ",") + `}}`
	}
	control := []string{aggregateSurvivor}
	gone := []string{aggregatePrefix, aggregateSpecific}
	judgeAggregateCases(t, []aggregateVerdictCase{
		{"only the control", requireFRRTablePrefixes(table(aggregateSurvivor), control, gone), true},
		{"the aggregate still held", requireFRRTablePrefixes(table(aggregateSurvivor, aggregatePrefix), control, gone), false},
		{"the contributor still held", requireFRRTablePrefixes(table(aggregateSurvivor, aggregateSpecific), control, gone), false},
		{"the control lost too", requireFRRTablePrefixes(table(), control, gone), false},
		{"no BGP instance", requireFRRTablePrefixes("{}", control, gone), false},
		{"no answer", requireFRRTablePrefixes("", control, gone), false},
		{"no control named", requireFRRTablePrefixes(table(), nil, gone), false},
	})
}

func aggregateKernelBranches(t *testing.T) {
	const (
		connected = "172.30.0.0/24 dev eth0 proto kernel scope link src 172.30.0.2\n"
		discard   = "blackhole 10.246.0.0/16 proto 250 metric 200\n"
		specific  = "10.246.1.0/24 via 172.30.0.3 dev eth0 proto 250 metric 20\n"
		other     = "10.248.0.0/24 via 172.30.0.3 dev eth0 proto 250 metric 20\n"
	)
	gateway := netip.MustParseAddr("172.30.0.3")
	survivor := aggregateKernelRoute{prefix: aggregateSurvivor, want: kernelRouteForwarded, gateway: gateway}
	held := []aggregateKernelRoute{
		{prefix: aggregatePrefix, want: kernelRouteDiscard},
		{prefix: aggregateSpecific, want: kernelRouteForwarded, gateway: gateway},
		survivor,
	}
	gone := []aggregateKernelRoute{
		{prefix: aggregatePrefix, want: kernelRouteUnspecified},
		{prefix: aggregateSpecific, want: kernelRouteUnspecified},
		survivor,
	}
	judgeAggregateCases(t, []aggregateVerdictCase{
		{"a discard beside its contributor", requireKernelPrefixRoutes(connected+discard+specific+other, held), true},
		{"an aggregate that forwards", requireKernelPrefixRoutes(connected+"10.246.0.0/16 via 172.30.0.3 dev eth0\n"+specific+other, held), false},
		{"an unreachable aggregate", requireKernelPrefixRoutes(connected+"unreachable 10.246.0.0/16 proto 250\n"+specific+other, held), false},
		{"no aggregate", requireKernelPrefixRoutes(connected+specific+other, held), false},
		{"a discarded contributor", requireKernelPrefixRoutes(connected+discard+"blackhole 10.246.1.0/24 proto 250\n"+other, held), false},
		{"another gateway", requireKernelPrefixRoutes(connected+discard+"10.246.1.0/24 via 172.30.0.15 dev eth0\n"+other, held), false},
		{"an on-link contributor", requireKernelPrefixRoutes(connected+discard+"10.246.1.0/24 dev eth0 scope link\n"+other, held), false},
		{"no gateway after via", requireKernelPrefixRoutes(connected+discard+"10.246.1.0/24 via\n"+other, held), false},
		{"an unreadable gateway", requireKernelPrefixRoutes(connected+discard+"10.246.1.0/24 via eth0\n"+other, held), false},
		{"two routes for the aggregate", requireKernelPrefixRoutes(connected+discard+discard+specific+other, held), false},

		{"both routes gone", requireKernelPrefixRoutes(connected+other, gone), true},
		{"the discard outlives the aggregate", requireKernelPrefixRoutes(connected+discard+other, gone), false},
		{"the contributor stays", requireKernelPrefixRoutes(connected+specific+other, gone), false},
		{"the control gone too", requireKernelPrefixRoutes(connected, gone), false},
		{"no answer", requireKernelPrefixRoutes("", gone), false},
		{"no control expected", requireKernelPrefixRoutes(connected, gone[:2]), false},
	})
}

func aggregateDumpBranches(t *testing.T) {
	// Each record is an MRT header this reader skips, then one BGP message. The
	// header holds the aggregate's NLRI octets, which must not count as a route.
	record := func(message []byte) string {
		return "10 0a f6 00 00 10 00 04 ac 1e 00 02 ac 1e 00 03 " + hex.EncodeToString(message)
	}
	dump := func(records ...string) string {
		return strings.ReplaceAll(strings.Join(records, ""), " ", "")
	}
	// An UPDATE body with no withdrawn route, ORIGIN IGP, and nlri.
	update := func(nlri ...byte) string {
		return record(speakerMessage(bgpUpdate, append([]byte{0, 0, 0, 4, 0x40, 1, 1, 0}, nlri...)))
	}
	control := update(24, 10, 247, 0)
	aggregate := update(16, 10, 246)
	specific := update(24, 10, 246, 1)
	withdrawal := record(speakerMessage(bgpUpdate, []byte{0, 3, 16, 10, 246, 0, 0}))
	keepalive := record(speakerMessage(bgpKeepalive, nil))
	withheld := func(answer string) error { return requireDumpAnnounced(answer, aggregateControl, aggregatePrefix) }

	announced, err := dumpAnnouncedPrefixes(dump(control, keepalive, specific, aggregate) + "\n")
	if err != nil {
		t.Fatalf("a complete dump was refused: %v", err)
	}
	if want := []string{aggregateControl, aggregateSpecific, aggregatePrefix}; !slices.Equal(announced, want) {
		t.Fatalf("the dump announces %v, want %v", announced, want)
	}
	judgeAggregateCases(t, []aggregateVerdictCase{
		{"the control alone", withheld(dump(control)), true},
		{"a more specific route beside it", withheld(dump(specific, control)), true},
		{"a withdrawal of the aggregate", withheld(dump(withdrawal, control)), true},
		{"the aggregate present as a control", requireDumpAnnounced(dump(aggregate), aggregatePrefix), true},
		{"the aggregate received", withheld(dump(aggregate, control)), false},
		{"the aggregate after the control", withheld(dump(control, aggregate)), false},
		{"both in one UPDATE", withheld(dump(update(24, 10, 247, 0, 16, 10, 246))), false},
		{"no control", withheld(dump(specific)), false},
		{"only a KEEPALIVE", withheld(dump(keepalive)), false},
		{"no answer", withheld(""), false},
		{"not hex", withheld("od: no such file"), false},
		{"a message cut short", withheld(dump(control, aggregate[:len(aggregate)-4])), false},
		{"a header cut short", withheld(dump(control) + strings.Repeat("ff", 17)), false},
		{"an attribute length past the message", withheld(dump(control, record(speakerMessage(bgpUpdate, []byte{0, 0, 0, 9})))), false},
		{"a prefix longer than IPv4", withheld(dump(control, update(33, 10, 246, 0, 0, 0))), false},
	})
}
