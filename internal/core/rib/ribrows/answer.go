// Design: docs/architecture/rib/unified-locrib.md -- the show rib answers: the routes envelope and the answer-replacing views
// Related: row.go -- the row the answers hold and count
// Related: query.go -- the line whose views these apply
// Related: counter.go -- the counting rule of the routes envelope

package ribrows

import (
	"cmp"
	"encoding/json"
	"net/netip"
	"slices"
	"strconv"

	"github.com/ze-software/ze/internal/core/family"
)

// Routes is the answer of show rib: the rows and the counters taken over them
// after every `| limit` and view (E-5).
type Routes[A any] struct {
	Routes         []Row[A] `json:"routes"`
	RoutesTotal    int      `json:"routes-total"`
	PrefixesTotal  int      `json:"prefixes-total"`
	RoutesSelected int      `json:"routes-selected"`
}

// PrefixCounter is a counter a producer adds to its routes envelope beside
// the envelope's own: the number of prefixes whose first row Counts keeps,
// written as the top-level key Key, where the generic `| status` and
// `| summary`, which answer an answer's top-level counters, read it. Key MUST
// be a key the envelope does not already write.
type PrefixCounter[A any] struct {
	Key    string
	Counts func(row *Row[A]) bool
}

// CountedRoutes is the routes envelope with the producer's prefix counters
// written after the envelope's own.
type CountedRoutes[A any] struct {
	Routes[A]
	counts []prefixCount
}

// prefixCount is the value of one producer prefix counter.
type prefixCount struct {
	key   string
	value int
}

// MarshalJSON writes the routes envelope, then each producer counter as a
// top-level key, in the order the producer declared them.
func (r CountedRoutes[A]) MarshalJSON() ([]byte, error) {
	envelope, err := json.Marshal(r.Routes)
	if err != nil {
		return nil, err
	}
	// The envelope is a JSON object: the counters go before its closing brace.
	out := envelope[:len(envelope)-1]
	for _, count := range r.counts {
		key, err := json.Marshal(count.key)
		if err != nil {
			return nil, err
		}
		out = append(append(append(out, ','), key...), ':')
		out = strconv.AppendInt(out, int64(count.value), 10)
	}
	return append(out, '}'), nil
}

// TotalsRow is one line of `show rib | totals`: the envelope counters of one
// protocol in one family.
type TotalsRow struct {
	Family         family.Family `json:"family"`
	Protocol       string        `json:"protocol"`
	RoutesTotal    int           `json:"routes-total"`
	PrefixesTotal  int           `json:"prefixes-total"`
	RoutesSelected int           `json:"routes-selected"`
}

// Totals is the answer of `show rib | totals`.
type Totals struct {
	Totals []TotalsRow `json:"totals"`
}

// HistogramRow is one line of `show rib | histogram`: how many prefixes of
// one family have one prefix length.
type HistogramRow struct {
	Family       family.Family `json:"family"`
	PrefixLength int           `json:"prefix-length"`
	Prefixes     int           `json:"prefixes"`
}

// Histogram is the answer of `show rib | histogram`.
type Histogram struct {
	Histogram []HistogramRow `json:"histogram"`
}

// Answer is the answer of the line over rows the producer built and kept with
// q.Keeps, a prefix's rows contiguous: the rows Narrow keeps, in the routes
// envelope, or the answer of the view that replaces it.
func Answer[A any](rows []Row[A], q *Query) any {
	return answerNarrowed(Narrow(rows, q), q)
}

// AnswerKeeping is Answer for a protocol provider that adds a narrowing view
// of its own, which the shared query does not read (Query.Add refuses an
// operation show rib does not declare, so the provider takes its view out of
// the line before it adds the rest): keeps, run after the line's `| limit`
// keys, its longest match and its shared views, keeps the rows the provider's
// view selects, before the routes envelope or an answer-replacing view counts
// them. keeps MUST NOT be nil: a line that names no provider view is answered
// by Answer.
func AnswerKeeping[A any](rows []Row[A], q *Query, keeps func(row *Row[A]) bool) any {
	rows = Narrow(rows, q)
	kept := rows[:0]
	for i := range rows {
		if keeps(&rows[i]) {
			kept = append(kept, rows[i])
		}
	}
	return answerNarrowed(kept, q)
}

// answerNarrowed is the answer of the line over the rows its narrowing kept:
// the routes envelope, or the answer of the view that replaces it.
func answerNarrowed[A any](rows []Row[A], q *Query) any {
	switch q.replace {
	case ViewTotals:
		return TotalsOf(rows)
	case ViewHistogram:
		return HistogramOf(rows)
	default:
		return RoutesOf(rows)
	}
}

// AnswerCounting is Answer for a producer whose routes envelope carries
// counters of its own: the rows Narrow keeps, in the routes envelope followed
// by each of counters taken over those rows, or the answer of the view that
// replaces the envelope, which carries no producer counter.
func AnswerCounting[A any](rows []Row[A], q *Query, counters []PrefixCounter[A]) any {
	if q.replace != "" {
		return Answer(rows, q)
	}
	return countedRoutesOf(Narrow(rows, q), counters)
}

// Narrow keeps, in place, the rows of the longest match of the line's
// `| limit longest-match`, then the rows each of its narrowing views keeps.
// rows are the rows q.Keeps kept.
func Narrow[A any](rows []Row[A], q *Query) []Row[A] {
	rows = keepLongestMatch(rows, q.longestMatch)
	kept := rows[:0]
	for i := range rows {
		if rowPasses(q.views, &rows[i].Core) {
			kept = append(kept, rows[i])
		}
	}
	return kept
}

// keepLongestMatch keeps the rows of the most specific prefix containing addr,
// that prefix taken over every row the `| limit` keys kept, one per family, as
// `show ip route <address>` answers on other routers. No row is kept when no
// prefix contains the address.
func keepLongestMatch[A any](rows []Row[A], addr netip.Addr) []Row[A] {
	// refuse-by-default: guards Narrow -- a line with no | limit longest-match keeps every row.
	if !addr.IsValid() {
		return rows
	}
	longest := make(map[family.Family]int)
	for i := range rows {
		prefix := rows[i].Prefix
		if !prefix.Contains(addr) {
			continue
		}
		if bits, ok := longest[rows[i].Family]; ok {
			if bits >= prefix.Bits() {
				continue
			}
		}
		longest[rows[i].Family] = prefix.Bits()
	}
	kept := rows[:0]
	for i := range rows {
		bits, ok := longest[rows[i].Family]
		if !ok {
			continue
		}
		if rows[i].Prefix.Bits() != bits {
			continue
		}
		if !rows[i].Prefix.Contains(addr) {
			continue
		}
		kept = append(kept, rows[i])
	}
	return kept
}

// RoutesOf counts the rows into the routes envelope (Counter). An answer with
// no row writes `"routes": []`, never null: a producer that kept no row (Narrow
// over a nil slice keeps nil) still answers an empty table.
func RoutesOf[A any](rows []Row[A]) Routes[A] {
	if rows == nil {
		rows = []Row[A]{}
	}
	var counter Counter
	var familyName, prefix []byte
	for i := range rows {
		familyName = rows[i].Family.AppendTo(familyName[:0])
		prefix = rows[i].Prefix.AppendTo(prefix[:0])
		selection := SelectionNotSelected
		if rows[i].Selected {
			selection = SelectionSelected
		}
		counter.Count(familyName, prefix, selection)
	}
	// A Core always names its family, its prefix and its selection, so every
	// counter has its answer here.
	return Routes[A]{
		Routes:         rows,
		RoutesTotal:    counter.routes,
		PrefixesTotal:  len(counter.prefixes),
		RoutesSelected: counter.selected,
	}
}

// countedRoutesOf counts the rows into the routes envelope and each producer
// counter. A prefix's rows are contiguous, so a prefix is counted where its
// first row is.
func countedRoutesOf[A any](rows []Row[A], counters []PrefixCounter[A]) CountedRoutes[A] {
	answer := CountedRoutes[A]{Routes: RoutesOf(rows), counts: make([]prefixCount, len(counters))}
	for c := range counters {
		answer.counts[c].key = counters[c].Key
	}
	for i := range rows {
		if i > 0 {
			if samePrefix(&rows[i-1].Core, &rows[i].Core) {
				continue
			}
		}
		for c := range counters {
			if counters[c].Counts(&rows[i]) {
				answer.counts[c].value++
			}
		}
	}
	return answer
}

// samePrefix reports whether two rows belong to one prefix of one family.
func samePrefix(a, b *Core) bool {
	return a.Family == b.Family && a.Prefix == b.Prefix
}

// TotalsOf counts the rows per family and protocol, sorted by family then
// protocol. A prefix's rows are contiguous, so a prefix is counted once per
// protocol where that protocol's first row of it is.
func TotalsOf[A any](rows []Row[A]) Totals {
	type totalsKey struct {
		family   family.Family
		protocol string
	}
	index := make(map[totalsKey]int)
	totals := make([]TotalsRow, 0)
	var lastPrefix []netip.Prefix
	for i := range rows {
		row := &rows[i]
		key := totalsKey{family: row.Family, protocol: row.Protocol}
		at, ok := index[key]
		if !ok {
			at = len(totals)
			index[key] = at
			totals = append(totals, TotalsRow{Family: row.Family, Protocol: row.Protocol})
			lastPrefix = append(lastPrefix, netip.Prefix{})
		}
		line := &totals[at]
		line.RoutesTotal++
		if row.Selected {
			line.RoutesSelected++
		}
		if lastPrefix[at] != row.Prefix {
			line.PrefixesTotal++
			lastPrefix[at] = row.Prefix
		}
	}
	slices.SortFunc(totals, func(a, b TotalsRow) int {
		if compared := cmp.Compare(a.Family.String(), b.Family.String()); compared != 0 {
			return compared
		}
		return cmp.Compare(a.Protocol, b.Protocol)
	})
	return Totals{Totals: totals}
}

// HistogramOf counts the distinct prefixes per family and prefix length,
// sorted by family then length.
func HistogramOf[A any](rows []Row[A]) Histogram {
	type lengthKey struct {
		family family.Family
		length int
	}
	index := make(map[lengthKey]int)
	histogram := make([]HistogramRow, 0)
	for i := range rows {
		if i > 0 {
			if samePrefix(&rows[i-1].Core, &rows[i].Core) {
				continue
			}
		}
		key := lengthKey{family: rows[i].Family, length: rows[i].Prefix.Bits()}
		at, ok := index[key]
		if !ok {
			at = len(histogram)
			index[key] = at
			histogram = append(histogram, HistogramRow{Family: key.family, PrefixLength: key.length})
		}
		histogram[at].Prefixes++
	}
	slices.SortFunc(histogram, func(a, b HistogramRow) int {
		if compared := cmp.Compare(a.Family.String(), b.Family.String()); compared != 0 {
			return compared
		}
		return cmp.Compare(a.PrefixLength, b.PrefixLength)
	})
	return Histogram{Histogram: histogram}
}
