// Design: docs/architecture/rib/unified-locrib.md -- the show rib answers: the counters of the routes envelope
// Related: answer.go -- Routes and RoutesOf, the whole answer this counts
// Related: row.go -- the row this counts

package ribrows

import "bytes"

// The keys of the routes envelope, as the json tags of Routes spell them
// (TestEnvelopeKeysAreTheRoutesTags): the rows, then the counters.
const (
	EnvelopeRoutes         = "routes"
	EnvelopeRoutesTotal    = "routes-total"
	EnvelopePrefixesTotal  = "prefixes-total"
	EnvelopeRoutesSelected = "routes-selected"
)

// Selection is what a row's selected key says. The zero value is the row that
// says nothing: its selected is null, because its view precedes the
// protocol's own selection.
type Selection uint8

const (
	SelectionUnspecified Selection = iota
	SelectionSelected
	SelectionNotSelected
)

// Counter counts the rows of one routes envelope, fed one row at a time. It
// is the one counting rule of the envelope: RoutesOf feeds it a whole answer,
// and show rib's provider-answer finisher feeds it a streamed one.
//
// It holds no row. It keeps the set of the distinct (family, prefix) pairs it
// met, so a prefix is counted once whether or not its rows are adjacent, and
// its size is bounded by the prefixes of the answer, not by its rows.
//
// The zero Counter is ready to use. NOT safe for concurrent use.
type Counter struct {
	routes   int
	selected int
	// selectionUnspecified and prefixUnspecified record a row that states no
	// selection, and one that names no family or no prefix. The counter such a
	// row belongs to has no answer then, and is never a number that ignores it.
	selectionUnspecified bool
	prefixUnspecified    bool
	prefixes             map[string]struct{}
	// key is the scratch a row's pair is spelled in, and last the pair of the
	// row before, so the rows of one prefix that follow each other cost no
	// lookup.
	key  []byte
	last []byte
}

// Count counts one row: familyName and prefix as the producer spells them,
// and what the row's selected says. Every row of one answer MUST be spelled
// one way, because a pair is told from another by its bytes. Count keeps
// neither slice.
func (c *Counter) Count(familyName, prefix []byte, selection Selection) {
	c.routes++
	switch selection {
	case SelectionSelected:
		c.selected++
	case SelectionNotSelected:
	case SelectionUnspecified:
		c.selectionUnspecified = true
	default:
		panic("BUG: ribrows: unknown row selection")
	}
	if len(familyName) == 0 {
		c.prefixUnspecified = true
		return
	}
	if len(prefix) == 0 {
		c.prefixUnspecified = true
		return
	}
	c.key = append(append(append(c.key[:0], familyName...), ' '), prefix...)
	if bytes.Equal(c.key, c.last) {
		return
	}
	c.key, c.last = c.last, c.key
	if _, seen := c.prefixes[string(c.last)]; seen {
		return
	}
	if c.prefixes == nil {
		c.prefixes = make(map[string]struct{})
	}
	c.prefixes[string(c.last)] = struct{}{}
}

// RoutesTotal is the number of rows counted.
func (c *Counter) RoutesTotal() int { return c.routes }

// PrefixesTotal is the number of distinct (family, prefix) pairs counted, and
// false when a row named no family or no prefix.
func (c *Counter) PrefixesTotal() (int, bool) {
	return len(c.prefixes), !c.prefixUnspecified
}

// RoutesSelected is the number of rows counted whose selected is true, and
// false when a row stated no selection: the view precedes the selection, so
// the answer cannot know the count.
func (c *Counter) RoutesSelected() (int, bool) {
	return c.selected, !c.selectionUnspecified
}
