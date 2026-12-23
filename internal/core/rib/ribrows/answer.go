// Design: docs/architecture/rib/unified-locrib.md -- the show rib answers: the routes envelope and the answer-replacing views
// Related: row.go -- the row the answers hold and count
// Related: query.go -- the line whose views these apply
// Related: counter.go -- the counting rule of the routes envelope

package ribrows

import (
	"bytes"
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

// CountedRoutes is the routes envelope with the producer's counters written
// after the envelope's own.
type CountedRoutes[A any] struct {
	Routes[A]
	counts []prefixCount
}

// prefixCount is the value of one producer counter.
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

// optionalCount encodes an integer count, or JSON null when unknown.
type optionalCount struct {
	value int
	known bool
}

// MarshalJSON writes the count, or null when unknown.
func (c optionalCount) MarshalJSON() ([]byte, error) {
	if !c.known {
		return jsonNull, nil
	}
	return strconv.AppendInt(nil, int64(c.value), 10), nil
}

// TotalsRow is one line of `show rib | totals`: the envelope counters of one
// protocol in one family. When a row fed to TotalsCounter named no prefix or
// stated no selection, the corresponding counter has no answer and encodes as
// JSON null, matching the routes envelope (Counter).
type TotalsRow struct {
	Family          family.Family `json:"family"`
	Protocol        string        `json:"protocol"`
	RoutesTotal     int           `json:"routes-total"`
	PrefixesTotal   int           `json:"prefixes-total"`
	RoutesSelected  int           `json:"routes-selected"`
	prefixesUnknown bool
	selectedUnknown bool
}

// PrefixesTotalKnown reports whether PrefixesTotal holds a known count.
func (r TotalsRow) PrefixesTotalKnown() bool { return !r.prefixesUnknown }

// RoutesSelectedKnown reports whether RoutesSelected holds a known count.
func (r TotalsRow) RoutesSelectedKnown() bool { return !r.selectedUnknown }

// MarshalJSON writes the totals row, encoding any unknown counter as JSON null.
func (r TotalsRow) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Family         family.Family `json:"family"`
		Protocol       string        `json:"protocol"`
		RoutesTotal    int           `json:"routes-total"`
		PrefixesTotal  optionalCount `json:"prefixes-total"`
		RoutesSelected optionalCount `json:"routes-selected"`
	}{
		Family:         r.Family,
		Protocol:       r.Protocol,
		RoutesTotal:    r.RoutesTotal,
		PrefixesTotal:  optionalCount{value: r.PrefixesTotal, known: !r.prefixesUnknown},
		RoutesSelected: optionalCount{value: r.RoutesSelected, known: !r.selectedUnknown},
	})
}

// UnmarshalJSON reads a totals row, recording a JSON null counter as unknown.
func (r *TotalsRow) UnmarshalJSON(data []byte) error {
	var wire struct {
		Family         family.Family `json:"family"`
		Protocol       string        `json:"protocol"`
		RoutesTotal    int           `json:"routes-total"`
		PrefixesTotal  *int          `json:"prefixes-total"`
		RoutesSelected *int          `json:"routes-selected"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	*r = TotalsRow{
		Family:      wire.Family,
		Protocol:    wire.Protocol,
		RoutesTotal: wire.RoutesTotal,
	}
	if wire.PrefixesTotal != nil {
		r.PrefixesTotal = *wire.PrefixesTotal
	} else {
		r.prefixesUnknown = true
	}
	if wire.RoutesSelected != nil {
		r.RoutesSelected = *wire.RoutesSelected
	} else {
		r.selectedUnknown = true
	}
	return nil
}

// Totals is the answer of `show rib | totals`.
type Totals struct {
	Totals []TotalsRow `json:"totals"`
}

// PrefixLength is the prefix length of a histogram row, or null for a family
// whose routes carry no prefix length (such as EVPN or FlowSpec). The zero
// PrefixLength is that null, and PrefixLengthOf makes every other, zero
// included.
type PrefixLength struct {
	value int
	known bool
}

// PrefixLengthOf is the prefix length bits.
func PrefixLengthOf(bits int) PrefixLength {
	return PrefixLength{value: bits, known: true}
}

// Value reports the prefix length and whether one is present.
func (p PrefixLength) Value() (int, bool) {
	return p.value, p.known
}

// MarshalJSON writes the prefix length, or null when none is present.
func (p PrefixLength) MarshalJSON() ([]byte, error) {
	if !p.known {
		return jsonNull, nil
	}
	return strconv.AppendInt(nil, int64(p.value), 10), nil
}

// UnmarshalJSON reads an integer prefix length, or null.
func (p *PrefixLength) UnmarshalJSON(data []byte) error {
	if bytes.Equal(bytes.TrimSpace(data), jsonNull) {
		*p = PrefixLength{}
		return nil
	}
	var bits int
	if err := json.Unmarshal(data, &bits); err != nil {
		return err
	}
	*p = PrefixLengthOf(bits)
	return nil
}

// comparePrefixLength orders known prefix lengths ascending and places null
// after every known length.
func comparePrefixLength(a, b PrefixLength) int {
	if a.known != b.known {
		if a.known {
			return -1
		}
		return 1
	}
	return cmp.Compare(a.value, b.value)
}

// HistogramRow is one line of `show rib | histogram`: how many prefixes of
// one family have one prefix length, or null for a family whose routes carry
// no prefix length.
type HistogramRow struct {
	Family       family.Family `json:"family"`
	PrefixLength PrefixLength  `json:"prefix-length"`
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

// AnswerStating is Answer for a producer whose routes envelope states a number
// it was given rather than counts over the rows: value under the top-level key
// key, where the generic `| status` and `| summary` read it. key MUST be a key
// the envelope does not already write. A view that replaces the envelope
// carries no producer number.
func AnswerStating[A any](rows []Row[A], q *Query, key string, value int) any {
	if q.replace != "" {
		return Answer(rows, q)
	}
	return CountedRoutes[A]{Routes: RoutesOf(Narrow(rows, q)), counts: []prefixCount{{key: key, value: value}}}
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
// that prefix taken over every row the `| limit` keys kept, one per family and
// route table, as `show ip route <address>` answers on other routers. A lookup
// happens in one table, so a longer prefix of another table hides nothing. No row is kept when no
// prefix contains the address.
func keepLongestMatch[A any](rows []Row[A], addr netip.Addr) []Row[A] {
	// refuse-by-default: guards Narrow -- a line with no | limit longest-match keeps every row.
	if !addr.IsValid() {
		return rows
	}
	type lookup struct {
		family family.Family
		table  uint32
	}
	longest := make(map[lookup]int)
	for i := range rows {
		prefix := rows[i].Prefix
		if !prefix.Contains(addr) {
			continue
		}
		in := lookup{family: rows[i].Family, table: tableIDOf(&rows[i].Core)}
		if bits, ok := longest[in]; ok {
			if bits >= prefix.Bits() {
				continue
			}
		}
		longest[in] = prefix.Bits()
	}
	kept := rows[:0]
	for i := range rows {
		bits, ok := longest[lookup{family: rows[i].Family, table: tableIDOf(&rows[i].Core)}]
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

// totalsKey identifies one (family, protocol) bucket of TotalsCounter.
type totalsKey struct {
	family   family.Family
	protocol string
}

// totalsBucket holds the Counter of one (family, protocol) pair.
type totalsBucket struct {
	family   family.Family
	protocol string
	counter  Counter
}

// TotalsCounter counts rows into `show rib | totals` one row at a time, using
// Counter for every (family, protocol) bucket so `| totals` agrees with the
// routes envelope by construction. Rows of one prefix need not be adjacent.
//
// The zero TotalsCounter is ready to use. NOT safe for concurrent use.
type TotalsCounter struct {
	index     map[totalsKey]int
	buckets   []totalsBucket
	familyBuf []byte
}

// Count counts one row: its family, protocol, prefix as the producer spells
// it, and what the row's selected says. Every row of one answer MUST spell
// one prefix one way, because a prefix is told from another by its bytes.
// Count keeps no reference to prefix.
func (c *TotalsCounter) Count(fam family.Family, protocol string, prefix []byte, selection Selection) {
	key := totalsKey{family: fam, protocol: protocol}
	at, ok := c.index[key]
	if !ok {
		if c.index == nil {
			c.index = make(map[totalsKey]int)
		}
		at = len(c.buckets)
		c.index[key] = at
		c.buckets = append(c.buckets, totalsBucket{family: fam, protocol: protocol})
	}
	c.familyBuf = fam.AppendTo(c.familyBuf[:0])
	c.buckets[at].counter.Count(c.familyBuf, prefix, selection)
}

// Totals builds the sorted Totals answer over every row counted so far. An
// empty counter answers an empty list, never null.
func (c *TotalsCounter) Totals() Totals {
	totals := make([]TotalsRow, len(c.buckets))
	for i := range c.buckets {
		bucket := &c.buckets[i]
		prefixes, prefixesKnown := bucket.counter.PrefixesTotal()
		selected, selectedKnown := bucket.counter.RoutesSelected()
		row := TotalsRow{
			Family:          bucket.family,
			Protocol:        bucket.protocol,
			RoutesTotal:     bucket.counter.RoutesTotal(),
			prefixesUnknown: !prefixesKnown,
			selectedUnknown: !selectedKnown,
		}
		if prefixesKnown {
			row.PrefixesTotal = prefixes
		}
		if selectedKnown {
			row.RoutesSelected = selected
		}
		totals[i] = row
	}
	slices.SortFunc(totals, func(a, b TotalsRow) int {
		if compared := cmp.Compare(a.Family.String(), b.Family.String()); compared != 0 {
			return compared
		}
		return cmp.Compare(a.Protocol, b.Protocol)
	})
	return Totals{Totals: totals}
}

// TotalsOf counts the rows per family and protocol, sorted by family then
// protocol.
func TotalsOf[A any](rows []Row[A]) Totals {
	var counter TotalsCounter
	var prefix []byte
	for i := range rows {
		prefix = rows[i].Prefix.AppendTo(prefix[:0])
		selection := SelectionNotSelected
		if rows[i].Selected {
			selection = SelectionSelected
		}
		counter.Count(rows[i].Family, rows[i].Protocol, prefix, selection)
	}
	return counter.Totals()
}

// histogramKey identifies one (family, prefix-length) bucket of
// HistogramCounter.
type histogramKey struct {
	family family.Family
	length PrefixLength
}

// histogramBucket holds the Counter that deduplicates distinct prefixes in
// one (family, prefix-length) bucket.
type histogramBucket struct {
	family  family.Family
	length  PrefixLength
	counter Counter
}

// HistogramCounter counts distinct prefixes into `show rib | histogram` one
// row at a time, using Counter per (family, prefix-length) bucket so each
// prefix is counted once regardless of how many paths it has or whether its
// rows are adjacent.
//
// The zero HistogramCounter is ready to use. NOT safe for concurrent use.
type HistogramCounter struct {
	index     map[histogramKey]int
	buckets   []histogramBucket
	familyBuf []byte
}

// Count counts one row: its family, prefix as the producer spells it, and its
// prefix length (or the zero PrefixLength for a family whose routes carry no
// prefix length). Every row of one answer MUST spell one prefix one way,
// because a prefix is told from another by its bytes. Count keeps no
// reference to prefix.
func (c *HistogramCounter) Count(fam family.Family, prefix []byte, length PrefixLength) {
	if len(prefix) == 0 {
		return
	}
	key := histogramKey{family: fam, length: length}
	at, ok := c.index[key]
	if !ok {
		if c.index == nil {
			c.index = make(map[histogramKey]int)
		}
		at = len(c.buckets)
		c.index[key] = at
		c.buckets = append(c.buckets, histogramBucket{family: fam, length: length})
	}
	c.familyBuf = fam.AppendTo(c.familyBuf[:0])
	c.buckets[at].counter.Count(c.familyBuf, prefix, SelectionNotSelected)
}

// Histogram builds the sorted Histogram answer over every row counted so far.
// Rows are sorted by family, then ascending prefix length with null last. An
// empty counter answers an empty list, never null.
func (c *HistogramCounter) Histogram() Histogram {
	histogram := make([]HistogramRow, len(c.buckets))
	for i := range c.buckets {
		bucket := &c.buckets[i]
		prefixes, _ := bucket.counter.PrefixesTotal()
		histogram[i] = HistogramRow{
			Family:       bucket.family,
			PrefixLength: bucket.length,
			Prefixes:     prefixes,
		}
	}
	slices.SortFunc(histogram, func(a, b HistogramRow) int {
		if compared := cmp.Compare(a.Family.String(), b.Family.String()); compared != 0 {
			return compared
		}
		return comparePrefixLength(a.PrefixLength, b.PrefixLength)
	})
	return Histogram{Histogram: histogram}
}

// HistogramOf counts the distinct prefixes per family and prefix length,
// sorted by family then length.
func HistogramOf[A any](rows []Row[A]) Histogram {
	var counter HistogramCounter
	var prefix []byte
	for i := range rows {
		prefix = rows[i].Prefix.AppendTo(prefix[:0])
		var length PrefixLength
		if rows[i].Prefix.IsValid() {
			length = PrefixLengthOf(rows[i].Prefix.Bits())
		}
		counter.Count(rows[i].Family, prefix, length)
	}
	return counter.Histogram()
}
