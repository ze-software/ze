package ribrows

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/core/family"
)

// answerRows are two IPv4 prefixes and one IPv6 prefix, each prefix's rows
// contiguous: 10.1.0.0/16 with a selected two-member equal-cost group of bgp
// and ospf and a static path standing by, 10.0.0.0/8 with one selected static
// path, a hidden static path on 10.2.0.0/24, and an IPv6 isis route.
func answerRows() []Row[testAttributes] {
	rows := []Row[testAttributes]{
		testRow("10.0.0.0/8", "static", "192.0.2.8"),
		testRow("10.1.0.0/16", "bgp", "192.0.2.1"),
		testRow("10.1.0.0/16", "ospf", "192.0.2.2"),
		testRow("10.1.0.0/16", "static", "192.0.2.3"),
		testRow("10.2.0.0/24", "static", "192.0.2.9"),
		testRow("2001:db8::/32", "isis", "2001:db8::1"),
	}
	rows[0].Selected = true
	rows[1].Selected, rows[1].ECMPPaths = true, 2
	rows[2].Selected, rows[2].ECMPPaths = true, 2
	rows[4].Hidden, rows[4].HiddenReason = true, "rib import"
	rows[5].Selected = true
	return rows
}

// prefixesOf answers each row's protocol and prefix, in order.
func prefixesOf(rows []Row[testAttributes]) []string {
	named := make([]string, 0, len(rows))
	for i := range rows {
		named = append(named, rows[i].Protocol+" "+rows[i].Prefix.String())
	}
	return named
}

// VALIDATES: `| best`, `| hidden` and `| ecmp` keep the selected rows, the
// hidden rows and the selected rows of an equal-cost group; `| limit
// longest-match` keeps the rows of the most specific prefix containing the
// address in each family, and none when no prefix contains it.
// PREVENTS: a view that keeps a row it names out, a longest match taken per
// row instead of over every kept row, and a covering prefix answered beside
// the longest one.
func TestNarrowViewsAndLongestMatch(t *testing.T) {
	for _, tc := range []struct {
		name string
		ops  [][]string
		want []string
	}{
		{"best", [][]string{{ViewBest}}, []string{"static 10.0.0.0/8", "bgp 10.1.0.0/16", "ospf 10.1.0.0/16", "isis 2001:db8::/32"}},
		{"hidden", [][]string{{ViewHidden}}, []string{"static 10.2.0.0/24"}},
		{"ecmp", [][]string{{ViewECMP}}, []string{"bgp 10.1.0.0/16", "ospf 10.1.0.0/16"}},
		{"longest-match", [][]string{{OperationLimit, KeyLongestMatch, "10.1.2.3"}}, []string{"bgp 10.1.0.0/16", "ospf 10.1.0.0/16", "static 10.1.0.0/16"}},
		{"longest-match best", [][]string{{OperationLimit, KeyLongestMatch, "10.1.2.3"}, {ViewBest}}, []string{"bgp 10.1.0.0/16", "ospf 10.1.0.0/16"}},
		{"longest-match covered by /8 only", [][]string{{OperationLimit, KeyLongestMatch, "10.9.9.9"}}, []string{"static 10.0.0.0/8"}},
		{"longest-match no cover", [][]string{{OperationLimit, KeyLongestMatch, "172.16.0.1"}}, []string{}},
	} {
		got := prefixesOf(Narrow(answerRows(), queryOf(t, tc.ops...)))
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s kept %v, want %v", tc.name, got, tc.want)
		}
	}
}

// VALIDATES: `| limit longest-match` takes the longest match of each route table.
// PREVENTS: a longer prefix of a network instance hiding the route the main table
// uses for the address.
func TestLongestMatchOfEachTable(t *testing.T) {
	member := testRow("10.1.2.0/24", "connected", "")
	member.Table, member.TableID = "red", 1001
	wide := testRow("10.0.0.0/8", "connected", "")
	wide.Table, wide.TableID = "red", 1001
	rows := []Row[testAttributes]{testRow("10.1.0.0/16", "connected", ""), wide, member}
	got := prefixesOf(Narrow(rows, queryOf(t, []string{OperationLimit, KeyLongestMatch, "10.1.2.3"})))
	want := []string{"connected 10.1.0.0/16", "connected 10.1.2.0/24"}
	if !slices.Equal(got, want) {
		t.Errorf("kept %v, want %v", got, want)
	}
}

// VALIDATES: the routes envelope counts its rows, its distinct prefixes per
// family and its selected rows after the views (E-5); `| totals` counts them
// per family and protocol and `| histogram` the distinct prefixes per family
// and length, each sorted, and each replaces the rows.
// PREVENTS: a prefix of several rows counted once per row, counters taken
// before a view narrowed the rows, and an answer-replacing view answering the
// rows too.
func TestAnswerEnvelopeTotalsAndHistogram(t *testing.T) {
	answer := Answer(answerRows(), queryOf(t))
	routes, ok := answer.(Routes[testAttributes])
	if !ok {
		t.Fatalf("a line with no replacing view answers %T, want the routes envelope", answer)
	}
	if routes.RoutesTotal != 6 || routes.PrefixesTotal != 4 || routes.RoutesSelected != 4 || len(routes.Routes) != 6 {
		t.Errorf("envelope counters %d rows, %d prefixes, %d selected; want 6, 4, 4", routes.RoutesTotal, routes.PrefixesTotal, routes.RoutesSelected)
	}
	best, ok := Answer(answerRows(), queryOf(t, []string{ViewBest})).(Routes[testAttributes])
	if !ok || best.RoutesTotal != 4 || best.PrefixesTotal != 3 || best.RoutesSelected != 4 {
		t.Errorf("| best envelope %+v, want 4 rows of 3 prefixes, all selected", best)
	}

	answer = Answer(answerRows(), queryOf(t, []string{ViewTotals}))
	totals, ok := answer.(Totals)
	if !ok {
		t.Fatalf("| totals answers %T, want Totals", answer)
	}
	wantTotals := []TotalsRow{
		{Family: family.IPv4Unicast, Protocol: "bgp", RoutesTotal: 1, PrefixesTotal: 1, RoutesSelected: 1},
		{Family: family.IPv4Unicast, Protocol: "ospf", RoutesTotal: 1, PrefixesTotal: 1, RoutesSelected: 1},
		{Family: family.IPv4Unicast, Protocol: "static", RoutesTotal: 3, PrefixesTotal: 3, RoutesSelected: 1},
		{Family: family.IPv6Unicast, Protocol: "isis", RoutesTotal: 1, PrefixesTotal: 1, RoutesSelected: 1},
	}
	if !slices.Equal(totals.Totals, wantTotals) {
		t.Errorf("| totals = %+v, want %+v", totals.Totals, wantTotals)
	}

	answer = Answer(answerRows(), queryOf(t, []string{ViewHistogram}))
	histogram, ok := answer.(Histogram)
	if !ok {
		t.Fatalf("| histogram answers %T, want Histogram", answer)
	}
	wantHistogram := []HistogramRow{
		{Family: family.IPv4Unicast, PrefixLength: PrefixLengthOf(8), Prefixes: 1},
		{Family: family.IPv4Unicast, PrefixLength: PrefixLengthOf(16), Prefixes: 1},
		{Family: family.IPv4Unicast, PrefixLength: PrefixLengthOf(24), Prefixes: 1},
		{Family: family.IPv6Unicast, PrefixLength: PrefixLengthOf(32), Prefixes: 1},
	}
	if !slices.Equal(histogram.Histogram, wantHistogram) {
		t.Errorf("| histogram = %+v, want %+v", histogram.Histogram, wantHistogram)
	}
}

// VALIDATES: a producer's prefix counters follow the routes envelope's own
// counters as top-level keys, in the order declared, each counting the
// prefixes whose first row it keeps after every `| limit` and view, a counter
// at zero written as 0; a line ending in `| totals` or `| histogram` answers
// the replacing view alone.
// PREVENTS: a producer counter counted per row instead of per prefix, taken
// before a view narrowed the rows, omitted at zero or missing from the JSON
// the generic `| status` reads, or written on an answer that replaced the
// envelope.
func TestAnswerCountingProducerCounters(t *testing.T) {
	counters := []PrefixCounter[testAttributes]{
		{Key: "routes-ipv4", Counts: func(row *Row[testAttributes]) bool { return row.Family == family.IPv4Unicast }},
		{Key: "routes-static", Counts: func(row *Row[testAttributes]) bool { return row.Protocol == "static" }},
	}
	for _, tc := range []struct {
		name string
		ops  [][]string
		// envelope is the envelope's own counters: rows, prefixes, selected.
		envelope [3]int
		suffix   string
	}{
		{"every row", nil, [3]int{6, 4, 4}, `,"routes-ipv4":3,"routes-static":2}`},
		{"best", [][]string{{ViewBest}}, [3]int{4, 3, 4}, `,"routes-ipv4":2,"routes-static":1}`},
		{"family ipv6", [][]string{{OperationLimit, KeyFamily, "ipv6/unicast"}}, [3]int{1, 1, 1}, `,"routes-ipv4":0,"routes-static":0}`},
	} {
		var rows []Row[testAttributes]
		query := queryOf(t, tc.ops...)
		all := answerRows()
		for i := range all {
			if query.Keeps(&all[i].Core) {
				rows = append(rows, all[i])
			}
		}
		answer := AnswerCounting(rows, query, counters)
		counted, ok := answer.(CountedRoutes[testAttributes])
		if !ok {
			t.Fatalf("%s answers %T, want the counted routes envelope", tc.name, answer)
		}
		got := [3]int{counted.RoutesTotal, counted.PrefixesTotal, counted.RoutesSelected}
		if got != tc.envelope {
			t.Errorf("%s envelope counters %v, want %v", tc.name, got, tc.envelope)
		}
		raw, err := json.Marshal(answer)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if !bytes.HasSuffix(raw, []byte(tc.suffix)) {
			t.Errorf("%s answers %s, want it to end %s", tc.name, raw, tc.suffix)
		}
		var decoded map[string]any
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatalf("%s answers no JSON object: %v: %s", tc.name, err, raw)
		}
		if decoded["routes-total"] != float64(tc.envelope[0]) {
			t.Errorf("%s routes-total %v, want %d", tc.name, decoded["routes-total"], tc.envelope[0])
		}
	}

	if _, ok := AnswerCounting(answerRows(), queryOf(t, []string{ViewTotals}), counters).(Totals); !ok {
		t.Error("| totals answers its own view, with no producer counter")
	}
	if _, ok := AnswerCounting(answerRows(), queryOf(t, []string{ViewHistogram}), counters).(Histogram); !ok {
		t.Error("| histogram answers its own view, with no producer counter")
	}
}

// Goal: one counting rule for `| totals` and `| histogram` whether fed a whole
// slice or one row at a time with non-adjacent paths of one prefix, including
// VPN lengths, zero prefix lengths, families with no prefix length (`null`),
// unspecified selection (`null`) and empty tables.
// Method: feed an interleaved permutation of answerRows to TotalsCounter and
// HistogramCounter and compare against TotalsOf and HistogramOf; then feed
// non-adjacent BGP-shaped multi-peer, ADD-PATH, default-route, VPN, EVPN and
// FlowSpec rows, verify JSON encoding and round-trip unmarshaling, and check
// empty accumulators.
//
// VALIDATES: spec-show-rib-5-bgp-rib C-12, AC-19 -- incremental TotalsCounter
// and HistogramCounter match TotalsOf and HistogramOf over non-adjacent rows,
// count each prefix once, and write JSON null for families with no prefix
// length and for unknown selection counts.
// PREVENTS: a prefix with rows from two peers counted twice, `/0` confused
// with null, EVPN/FlowSpec writing 0 or "unknown" instead of JSON null, and an
// empty table writing JSON null instead of `[]`.
func TestViewsFedOneRowAtATime(t *testing.T) {
	sorted := answerRows()
	// Interleave rows so the three paths of 10.1.0.0/16 are not adjacent.
	interleaved := []Row[testAttributes]{
		sorted[1], // 10.1.0.0/16 bgp
		sorted[5], // 2001:db8::/32 isis
		sorted[0], // 10.0.0.0/8 static
		sorted[2], // 10.1.0.0/16 ospf
		sorted[4], // 10.2.0.0/24 static
		sorted[3], // 10.1.0.0/16 static
	}

	var totalsCounter TotalsCounter
	var histogramCounter HistogramCounter
	for i := range interleaved {
		row := &interleaved[i]
		prefix := []byte(row.Prefix.String())
		selection := SelectionNotSelected
		if row.Selected {
			selection = SelectionSelected
		}
		totalsCounter.Count(row.Family, row.Protocol, prefix, selection)
		histogramCounter.Count(row.Family, prefix, PrefixLengthOf(row.Prefix.Bits()))
	}
	wantTotals := TotalsOf(sorted)
	gotTotals := totalsCounter.Totals()
	if !slices.Equal(gotTotals.Totals, wantTotals.Totals) {
		t.Fatalf("TotalsCounter over interleaved rows = %+v, want %+v", gotTotals.Totals, wantTotals.Totals)
	}
	if !slices.Equal(TotalsOf(interleaved).Totals, wantTotals.Totals) {
		t.Fatalf("TotalsOf over interleaved rows = %+v, want %+v", TotalsOf(interleaved).Totals, wantTotals.Totals)
	}
	wantHistogram := HistogramOf(sorted)
	gotHistogram := histogramCounter.Histogram()
	if !slices.Equal(gotHistogram.Histogram, wantHistogram.Histogram) {
		t.Fatalf("HistogramCounter over interleaved rows = %+v, want %+v", gotHistogram.Histogram, wantHistogram.Histogram)
	}
	if !slices.Equal(HistogramOf(interleaved).Histogram, wantHistogram.Histogram) {
		t.Fatalf("HistogramOf over interleaved rows = %+v, want %+v", HistogramOf(interleaved).Histogram, wantHistogram.Histogram)
	}

	// Non-adjacent multi-peer and ADD-PATH rows across unicast (including /0),
	// VPN, EVPN and FlowSpec.
	family.RegisterTestFamilies()
	ipv4VPN := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIVPN}
	l2vpnEVPN := family.Family{AFI: family.AFIL2VPN, SAFI: family.SAFIEVPN}
	ipv4FlowSpec := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpec}

	type fedRow struct {
		fam       family.Family
		protocol  string
		prefix    string
		selection Selection
		length    PrefixLength
	}
	fed := []fedRow{
		{family.IPv4Unicast, "bgp", "10.0.0.0/24", SelectionSelected, PrefixLengthOf(24)},
		{family.IPv4Unicast, "bgp", "10.0.1.0/24", SelectionSelected, PrefixLengthOf(24)},
		{family.IPv4Unicast, "bgp", "0.0.0.0/0", SelectionSelected, PrefixLengthOf(0)},
		{ipv4VPN, "bgp", "65000:1:10.0.0.0/24", SelectionSelected, PrefixLengthOf(24)},
		{l2vpnEVPN, "bgp", "[2]:[0]:[48]:[aa:bb:cc:dd:ee:ff]", SelectionSelected, PrefixLength{}},
		{ipv4FlowSpec, "bgp", "match dst 10.0.0.0/24", SelectionSelected, PrefixLength{}},
		// Second peer and two ADD-PATH paths of 10.0.0.0/24, non-adjacent.
		{family.IPv4Unicast, "bgp", "10.0.0.0/24", SelectionNotSelected, PrefixLengthOf(24)},
		{family.IPv4Unicast, "bgp", "10.0.0.0/24", SelectionNotSelected, PrefixLengthOf(24)},
		{family.IPv4Unicast, "bgp", "10.0.0.0/24", SelectionNotSelected, PrefixLengthOf(24)},
		// Second peer for the same VPN route and EVPN route, plus a second EVPN route.
		{ipv4VPN, "bgp", "65000:1:10.0.0.0/24", SelectionNotSelected, PrefixLengthOf(24)},
		{l2vpnEVPN, "bgp", "[2]:[0]:[48]:[aa:bb:cc:dd:ee:ff]", SelectionNotSelected, PrefixLength{}},
		{l2vpnEVPN, "bgp", "[2]:[0]:[48]:[11:22:33:44:55:66]", SelectionSelected, PrefixLength{}},
		// FlowSpec route with a second path whose selection is unspecified.
		{ipv4FlowSpec, "bgp", "match dst 10.0.0.0/24", SelectionUnspecified, PrefixLength{}},
	}
	var bgpTotals TotalsCounter
	var bgpHistogram HistogramCounter
	// Also feed a per-family Counter to verify Totals agrees with Counter by construction.
	byFamily := make(map[family.Family]*Counter)
	for _, r := range fed {
		bgpTotals.Count(r.fam, r.protocol, []byte(r.prefix), r.selection)
		bgpHistogram.Count(r.fam, []byte(r.prefix), r.length)
		c, ok := byFamily[r.fam]
		if !ok {
			c = &Counter{}
			byFamily[r.fam] = c
		}
		c.Count([]byte(r.fam.String()), []byte(r.prefix), r.selection)
	}

	gotBGPTotals := bgpTotals.Totals()
	wantBGPTotals := []TotalsRow{
		{Family: ipv4FlowSpec, Protocol: "bgp", RoutesTotal: 2, PrefixesTotal: 1, selectedUnknown: true},
		{Family: ipv4VPN, Protocol: "bgp", RoutesTotal: 2, PrefixesTotal: 1, RoutesSelected: 1},
		{Family: family.IPv4Unicast, Protocol: "bgp", RoutesTotal: 6, PrefixesTotal: 3, RoutesSelected: 3},
		{Family: l2vpnEVPN, Protocol: "bgp", RoutesTotal: 3, PrefixesTotal: 2, RoutesSelected: 2},
	}
	if !slices.Equal(gotBGPTotals.Totals, wantBGPTotals) {
		t.Fatalf("BGP totals = %+v, want %+v", gotBGPTotals.Totals, wantBGPTotals)
	}
	for _, row := range gotBGPTotals.Totals {
		env := byFamily[row.Family]
		envPrefixes, envPrefixesKnown := env.PrefixesTotal()
		envSelected, envSelectedKnown := env.RoutesSelected()
		if row.RoutesTotal != env.RoutesTotal() || row.PrefixesTotalKnown() != envPrefixesKnown || row.RoutesSelectedKnown() != envSelectedKnown {
			t.Fatalf("%s totals %+v disagree with Counter", row.Family, row)
		}
		if envPrefixesKnown && row.PrefixesTotal != envPrefixes {
			t.Fatalf("%s prefixes-total = %d, Counter = %d", row.Family, row.PrefixesTotal, envPrefixes)
		}
		if envSelectedKnown && row.RoutesSelected != envSelected {
			t.Fatalf("%s routes-selected = %d, Counter = %d", row.Family, row.RoutesSelected, envSelected)
		}
	}
	totalsJSON, err := json.Marshal(gotBGPTotals)
	if err != nil {
		t.Fatalf("marshal totals: %v", err)
	}
	if !bytes.Contains(totalsJSON, []byte(`"family":"ipv4/flow","protocol":"bgp","routes-total":2,"prefixes-total":1,"routes-selected":null`)) {
		t.Fatalf("FlowSpec row with unspecified selection did not encode routes-selected null: %s", totalsJSON)
	}
	var decodedTotals Totals
	if err := json.Unmarshal(totalsJSON, &decodedTotals); err != nil {
		t.Fatalf("unmarshal totals: %v", err)
	}
	if !slices.Equal(decodedTotals.Totals, gotBGPTotals.Totals) {
		t.Fatalf("totals JSON round-trip = %+v, want %+v", decodedTotals.Totals, gotBGPTotals.Totals)
	}

	gotBGPHist := bgpHistogram.Histogram()
	wantBGPHist := []HistogramRow{
		{Family: ipv4FlowSpec, PrefixLength: PrefixLength{}, Prefixes: 1},
		{Family: ipv4VPN, PrefixLength: PrefixLengthOf(24), Prefixes: 1},
		{Family: family.IPv4Unicast, PrefixLength: PrefixLengthOf(0), Prefixes: 1},
		{Family: family.IPv4Unicast, PrefixLength: PrefixLengthOf(24), Prefixes: 2},
		{Family: l2vpnEVPN, PrefixLength: PrefixLength{}, Prefixes: 2},
	}
	if !slices.Equal(gotBGPHist.Histogram, wantBGPHist) {
		t.Fatalf("BGP histogram = %+v, want %+v", gotBGPHist.Histogram, wantBGPHist)
	}
	histJSON, err := json.Marshal(gotBGPHist)
	if err != nil {
		t.Fatalf("marshal histogram: %v", err)
	}
	wantHistJSON := `{"histogram":[` +
		`{"family":"ipv4/flow","prefix-length":null,"prefixes":1},` +
		`{"family":"ipv4/mpls-vpn","prefix-length":24,"prefixes":1},` +
		`{"family":"ipv4/unicast","prefix-length":0,"prefixes":1},` +
		`{"family":"ipv4/unicast","prefix-length":24,"prefixes":2},` +
		`{"family":"l2vpn/evpn","prefix-length":null,"prefixes":2}]}`
	if string(histJSON) != wantHistJSON {
		t.Fatalf("histogram JSON:\n got %s\nwant %s", histJSON, wantHistJSON)
	}
	var decodedHist Histogram
	if err := json.Unmarshal(histJSON, &decodedHist); err != nil {
		t.Fatalf("unmarshal histogram: %v", err)
	}
	if !slices.Equal(decodedHist.Histogram, gotBGPHist.Histogram) {
		t.Fatalf("histogram JSON round-trip = %+v, want %+v", decodedHist.Histogram, gotBGPHist.Histogram)
	}
	if bits, ok := decodedHist.Histogram[2].PrefixLength.Value(); !ok || bits != 0 {
		t.Fatalf("prefix-length 0 round-trip = (%d, %t), want (0, true)", bits, ok)
	}
	if _, ok := decodedHist.Histogram[0].PrefixLength.Value(); ok {
		t.Fatal("null prefix-length round-trip reported known=true, want false")
	}

	// Within one family, known prefix lengths sort ascending and null sorts last.
	var mixedHist HistogramCounter
	mixedHist.Count(l2vpnEVPN, []byte("evpn-mac-1"), PrefixLength{})
	mixedHist.Count(l2vpnEVPN, []byte("evpn-ip-24"), PrefixLengthOf(24))
	mixedHist.Count(l2vpnEVPN, []byte("evpn-ip-0"), PrefixLengthOf(0))
	wantMixed := []HistogramRow{
		{Family: l2vpnEVPN, PrefixLength: PrefixLengthOf(0), Prefixes: 1},
		{Family: l2vpnEVPN, PrefixLength: PrefixLengthOf(24), Prefixes: 1},
		{Family: l2vpnEVPN, PrefixLength: PrefixLength{}, Prefixes: 1},
	}
	if got := mixedHist.Histogram().Histogram; !slices.Equal(got, wantMixed) {
		t.Fatalf("mixed known/null histogram sort = %+v, want %+v", got, wantMixed)
	}

	// Empty inputs encode empty JSON arrays, never null.
	var emptyTotals TotalsCounter
	var emptyHist HistogramCounter
	for name, val := range map[string]struct {
		v    any
		want string
	}{
		"TotalsCounter empty":    {emptyTotals.Totals(), `{"totals":[]}`},
		"TotalsOf nil":           {TotalsOf[testAttributes](nil), `{"totals":[]}`},
		"HistogramCounter empty": {emptyHist.Histogram(), `{"histogram":[]}`},
		"HistogramOf nil":        {HistogramOf[testAttributes](nil), `{"histogram":[]}`},
	} {
		raw, err := json.Marshal(val.v)
		if err != nil {
			t.Fatalf("%s marshal: %v", name, err)
		}
		if string(raw) != val.want {
			t.Fatalf("%s = %s, want %s", name, raw, val.want)
		}
	}
}
