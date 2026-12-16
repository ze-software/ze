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
		{Family: family.IPv4Unicast, PrefixLength: 8, Prefixes: 1},
		{Family: family.IPv4Unicast, PrefixLength: 16, Prefixes: 1},
		{Family: family.IPv4Unicast, PrefixLength: 24, Prefixes: 1},
		{Family: family.IPv6Unicast, PrefixLength: 32, Prefixes: 1},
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
