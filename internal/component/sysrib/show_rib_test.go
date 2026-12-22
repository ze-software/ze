package sysrib

import (
	"encoding/json"
	"net/netip"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// fixtureShowRIBJSON answers show rib over the fixture's Loc-RIB and selected
// state as the plugin does: every prefix the daemon scan renders, through the
// JSON record the scan sends, joined by showRIBAnswer.
func fixtureShowRIBJSON(t *testing.T, s *candidateForwardingFixture, pipes ...sdk.PipeOperation) []byte {
	t.Helper()
	query, err := parseShowRIBQuery(pipes)
	if err != nil {
		t.Fatalf("show rib %v: %v", pipes, err)
	}
	var scanned []candidateEntry
	for _, fam := range s.rib.Families() {
		s.rib.Iterate(fam, func(prefix netip.Prefix, group locrib.PathGroup) bool {
			scanned = append(scanned, candidateEntryOf(mainTable, fam, prefix, &group))
			return true
		})
	}
	slices.SortFunc(scanned, compareCandidateEntries)
	entries := make([]candidateEntry, len(scanned))
	for i := range scanned {
		record, err := json.Marshal(&scanned[i])
		if err != nil {
			t.Fatalf("encode the scan record of %s: %v", scanned[i].Prefix, err)
		}
		if err := json.Unmarshal(record, &entries[i]); err != nil {
			t.Fatalf("decode the scan record %s: %v", record, err)
		}
	}
	encoded, err := json.Marshal(s.showRIBAnswer(entries, &query, 0))
	if err != nil {
		t.Fatalf("render show rib: %v", err)
	}
	return encoded
}

// fixtureShowRIB is fixtureShowRIBJSON read back as an operator's tool reads it.
func fixtureShowRIB(t *testing.T, s *candidateForwardingFixture, pipes ...sdk.PipeOperation) map[string]any {
	t.Helper()
	encoded := fixtureShowRIBJSON(t, s, pipes...)
	var answer map[string]any
	if err := json.Unmarshal(encoded, &answer); err != nil {
		t.Fatalf("read show rib back: %v: %s", err, encoded)
	}
	return answer
}

// routesOf answers the rows of a routes envelope, refusing any other shape.
func routesOf(t *testing.T, answer map[string]any) []map[string]any {
	t.Helper()
	list, ok := answer["routes"].([]any)
	if !ok {
		t.Fatalf("answer %v holds no routes list", answer)
	}
	rows := make([]map[string]any, len(list))
	for i, item := range list {
		row, ok := item.(map[string]any)
		if !ok {
			t.Fatalf("route %d is %T, want an object", i, item)
		}
		rows[i] = row
	}
	return rows
}

func limitOp(key, value string) sdk.PipeOperation {
	return sdk.PipeOperation{Name: ribrows.OperationLimit, Args: []string{key, value}}
}

func viewOp(name string) sdk.PipeOperation { return sdk.PipeOperation{Name: name} }

// showRIBCoreKeys are the fourteen core keys every row carries (E-1).
var showRIBCoreKeys = []string{"prefix", "family", "protocol", "selected", "next-hop", "interface",
	"distance", "metric", "age", "table", "route-type", "hidden", "hidden-reason", "ecmp-paths"}

// VALIDATES: AC-1 (one flat row per Loc-RIB candidate path in the routes
// envelope, every core key on every row, null where the path holds no value,
// the cross-protocol equal-cost member shown once as its own candidate row
// marked selected with the group's count, the E-5 counters), AC-2 (`| best`,
// `| hidden`, `| ecmp`), AC-3's protocol with no provider answered from the
// Loc-RIB rows, AC-4 (`| limit covering`, `longer`, `next-hop`, `table`,
// `exact`, `longest-match`) and the answer-replacing `| totals` and
// `| histogram` (Choice C-2).
// PREVENTS: a nested paths[] or bare-array answer, a zero written for an
// absent value, a forwarding-group member listed twice, and a key or view
// that answers rows it should have dropped.
func TestShowRibUnifiedEnvelopeAndFlatRows(t *testing.T) {
	bogon := netip.MustParsePrefix("192.0.2.0/24")
	previous := ribpolicy.Current()
	snap, err := ribpolicy.NewSnapshot(nil, candidateChain(func(r ribpolicy.Route) ribpolicy.Verdict {
		if r.Prefix == bogon {
			return ribpolicy.Verdict{Action: ribpolicy.ActionReject}
		}
		return ribpolicy.Verdict{Action: ribpolicy.ActionAccept}
	}))
	if err != nil {
		t.Fatalf("NewSnapshot: %v", err)
	}
	ribpolicy.Set(snap)
	t.Cleanup(func() { ribpolicy.Set(previous) })

	s := newCandidateForwardingFixture(t, fixtureRouteOverride)
	prefix := netip.MustParsePrefix("10.90.0.0/24")
	cover := netip.MustParsePrefix("10.0.0.0/8")
	staticHop := netip.MustParseAddr("198.51.100.3")
	offer := func(protocol string, change incomingChange) {
		change.Action = routeaction.Add
		s.offerCandidates(makePayload(protocol, family.IPv4Unicast, []incomingChange{change}))
	}
	offer("bgp", incomingChange{Prefix: prefix, NextHop: netip.MustParseAddr("198.51.100.1"), Priority: 20})
	offer("ospf", incomingChange{Prefix: prefix, NextHop: netip.MustParseAddr("198.51.100.2"), Priority: 20})
	offer("static", incomingChange{Prefix: prefix, NextHop: staticHop, Priority: 200})
	offer("connected", incomingChange{Prefix: prefix, Interface: "eth0", Priority: 250})
	offer("static", incomingChange{Prefix: bogon, NextHop: netip.MustParseAddr("198.51.100.9"), Priority: 1})
	offer("static", incomingChange{Prefix: cover, NextHop: netip.MustParseAddr("198.51.100.8"), Priority: 1})

	answer := fixtureShowRIB(t, s)
	rows := routesOf(t, answer)
	for key, want := range map[string]float64{"routes-total": 6, "prefixes-total": 3, "routes-selected": 3} {
		if answer[key] != want {
			t.Errorf("%s = %v, want %v: %v", key, answer[key], want, answer)
		}
	}
	byProtocol := make(map[string]map[string]any)
	for _, row := range rows {
		for _, key := range showRIBCoreKeys {
			if _, present := row[key]; !present {
				t.Errorf("row %v lacks core key %s", row, key)
			}
		}
		if row["age"] != nil || row["route-type"] != nil {
			t.Errorf("row %v writes a value the Loc-RIB does not hold (age, OSPF route type)", row)
		}
		if row["table"] != "default" || row["family"] != "ipv4/unicast" {
			t.Errorf("row %v: want table default and the canonical family", row)
		}
		if _, ok := row["attributes"].(map[string]any); !ok {
			t.Errorf("row %v has no attributes object", row)
		}
		if row["prefix"] != prefix.String() {
			continue
		}
		protocol, isText := row["protocol"].(string)
		if !isText {
			t.Fatalf("row %v has no protocol text", row)
		}
		if _, twice := byProtocol[protocol]; twice {
			t.Errorf("%s lists a %s row twice: %v", prefix, protocol, rows)
		}
		byProtocol[protocol] = row
	}
	if len(byProtocol) != 4 {
		t.Fatalf("%s has rows of %d protocols, want bgp, ospf, static and connected: %v", prefix, len(byProtocol), rows)
	}
	for _, member := range []string{"bgp", "ospf"} {
		row := byProtocol[member]
		if row["selected"] != true || row["ecmp-paths"] != float64(2) {
			t.Errorf("%s row %v: want selected with ecmp-paths 2, the forwarding group's count", member, row)
		}
		if row["distance"] != float64(20) {
			t.Errorf("%s row distance %v, want the resolved 20", member, row["distance"])
		}
	}
	standby := byProtocol["static"]
	if standby["selected"] != false || standby["ecmp-paths"] != nil || standby["next-hop"] != staticHop.String() {
		t.Errorf("standing-by static row %v: want not selected, ecmp-paths null and its own next hop", standby)
	}
	connected := byProtocol["connected"]
	if connected["next-hop"] != nil || connected["interface"] != "eth0" {
		t.Errorf("connected row %v: want next-hop null and interface eth0", connected)
	}
	for _, row := range rows {
		if row["prefix"] == bogon.String() {
			if row["hidden"] != true || row["selected"] != false || row["hidden-reason"] != "rib import" {
				t.Errorf("bogon row %v: want hidden by rib import and not selected", row)
			}
			continue
		}
		if row["hidden"] != false || row["hidden-reason"] != nil {
			t.Errorf("row %v: a path no chain hid has hidden false and hidden-reason null", row)
		}
	}

	for _, tc := range []struct {
		name  string
		pipes []sdk.PipeOperation
		want  int
		keep  func(row map[string]any) bool
	}{
		{"best", []sdk.PipeOperation{viewOp(ribrows.ViewBest)}, 3, func(row map[string]any) bool { return row["selected"] == true }},
		{"hidden", []sdk.PipeOperation{viewOp(ribrows.ViewHidden)}, 1, func(row map[string]any) bool { return row["hidden"] == true }},
		{"ecmp", []sdk.PipeOperation{viewOp(ribrows.ViewECMP)}, 2, func(row map[string]any) bool { return row["ecmp-paths"] == float64(2) }},
		{"protocol static", []sdk.PipeOperation{limitOp(ribrows.KeyProtocol, "static")}, 3, func(row map[string]any) bool { return row["protocol"] == "static" }},
		{"protocol ospf best", []sdk.PipeOperation{limitOp(ribrows.KeyProtocol, "ospf"), viewOp(ribrows.ViewBest)}, 1, func(row map[string]any) bool { return row["protocol"] == "ospf" }},
		{"covering", []sdk.PipeOperation{limitOp(ribrows.KeyCovering, "10.90.0.1")}, 5, func(row map[string]any) bool { return row["prefix"] != bogon.String() }},
		{"longest-match", []sdk.PipeOperation{limitOp(ribrows.KeyLongestMatch, "10.90.0.1")}, 4, func(row map[string]any) bool { return row["prefix"] == prefix.String() }},
		{"longest-match no cover", []sdk.PipeOperation{limitOp(ribrows.KeyLongestMatch, "172.16.0.1")}, 0, nil},
		{"longer", []sdk.PipeOperation{limitOp(ribrows.KeyLonger, "10.0.0.0/8")}, 5, func(row map[string]any) bool { return row["prefix"] != bogon.String() }},
		{"next-hop", []sdk.PipeOperation{limitOp(ribrows.KeyNextHop, staticHop.String())}, 1, func(row map[string]any) bool { return row["next-hop"] == staticHop.String() }},
		{"exact", []sdk.PipeOperation{limitOp(ribrows.KeyExact, prefix.String())}, 4, func(row map[string]any) bool { return row["prefix"] == prefix.String() }},
		{"prefix text", []sdk.PipeOperation{limitOp(ribrows.KeyPrefix, "10.9")}, 4, func(row map[string]any) bool { return row["prefix"] == prefix.String() }},
		{"family", []sdk.PipeOperation{limitOp(ribrows.KeyFamily, "ipv4/unicast")}, 6, nil},
		{"other family", []sdk.PipeOperation{limitOp(ribrows.KeyFamily, "ipv6/unicast")}, 0, nil},
		{"table default", []sdk.PipeOperation{limitOp(ribrows.KeyTable, "default")}, 6, nil},
		{"other table", []sdk.PipeOperation{limitOp(ribrows.KeyTable, "blue")}, 0, nil},
	} {
		answer := fixtureShowRIB(t, s, tc.pipes...)
		got := routesOf(t, answer)
		if len(got) != tc.want || answer["routes-total"] != float64(tc.want) {
			t.Errorf("%s: %d rows, routes-total %v, want %d: %v", tc.name, len(got), answer["routes-total"], tc.want, got)
			continue
		}
		for _, row := range got {
			if tc.keep != nil && !tc.keep(row) {
				t.Errorf("%s kept row %v", tc.name, row)
			}
		}
	}

	var totals struct {
		Totals []ribrows.TotalsRow `json:"totals"`
	}
	if err := json.Unmarshal(fixtureShowRIBJSON(t, s, viewOp(ribrows.ViewTotals)), &totals); err != nil {
		t.Fatalf("read | totals: %v", err)
	}
	wantTotals := []ribrows.TotalsRow{
		{Family: family.IPv4Unicast, Protocol: "bgp", RoutesTotal: 1, PrefixesTotal: 1, RoutesSelected: 1},
		{Family: family.IPv4Unicast, Protocol: "connected", RoutesTotal: 1, PrefixesTotal: 1},
		{Family: family.IPv4Unicast, Protocol: "ospf", RoutesTotal: 1, PrefixesTotal: 1, RoutesSelected: 1},
		{Family: family.IPv4Unicast, Protocol: "static", RoutesTotal: 3, PrefixesTotal: 3, RoutesSelected: 1},
	}
	if !slices.Equal(totals.Totals, wantTotals) {
		t.Errorf("| totals = %+v, want %+v", totals.Totals, wantTotals)
	}
	var histogram struct {
		Histogram []ribrows.HistogramRow `json:"histogram"`
	}
	if err := json.Unmarshal(fixtureShowRIBJSON(t, s, viewOp(ribrows.ViewHistogram)), &histogram); err != nil {
		t.Fatalf("read | histogram: %v", err)
	}
	wantHistogram := []ribrows.HistogramRow{
		{Family: family.IPv4Unicast, PrefixLength: ribrows.PrefixLengthOf(8), Prefixes: 1},
		{Family: family.IPv4Unicast, PrefixLength: ribrows.PrefixLengthOf(24), Prefixes: 2},
	}
	if !slices.Equal(histogram.Histogram, wantHistogram) {
		t.Errorf("| histogram = %+v, want %+v", histogram.Histogram, wantHistogram)
	}
}
