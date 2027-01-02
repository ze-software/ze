// Design: docs/architecture/mrt.md -- the TABLE_DUMP_V2 records a recorded table is made of
// Related: meter.go -- what the benchmarks measure on the routes

// Package storecost is for the benchmarks that say what a store of BGP routes
// costs: it gives them the routes of a recorded table, and measures heap and time.
package storecost

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/mrt"
)

// FileKey names the recorded table. ZE_TEST_MRT_FILE is the same setting in a shell.
const FileKey = "ze.test.mrt.file"

var _ = env.MustRegister(env.EnvEntry{
	Key: FileKey, Type: env.TypeString, Private: true,
	Description: "Recorded BGP table, a TABLE_DUMP_V2 file, that the memory benchmarks of the route stores read (tests)",
})

// recordedBatch is how many routes Each hands over at once, so that a caller can
// time its own work and not the reading of the file.
const recordedBatch = 1 << 16

var (
	errNoRoutes  = errors.New("the file holds no IPv4 or IPv6 unicast route of a TABLE_DUMP_V2 table")
	errNoNextHop = errors.New("an MP_REACH_NLRI attribute is too short for its next hop")
)

// Route is one route of a recorded table. Equal octets are not shared between
// routes, and the caller MUST NOT change them.
type Route struct {
	Neighbor int // 0 is the neighbor with the most routes
	IPv6     bool
	NLRI     []byte // the prefix length and the prefix
	// Attributes is the path attributes without MP_REACH_NLRI and MP_UNREACH_NLRI.
	Attributes []byte
	// NextHop is the next-hop field of MP_REACH_NLRI. It is nil for an IPv4 route
	// whose Attributes have a NEXT_HOP, and for a route that came without any.
	NextHop []byte
}

// Table is a recorded table that was read once, to count its routes.
type Table struct {
	path      string
	neighbors []neighbor // the one with the most routes first
}

type neighbor struct {
	index  uint16 // in the PEER_INDEX_TABLE
	routes int
}

// Open reads the table that FileKey names, and skips the benchmark when it names
// none.
func Open(tb testing.TB) *Table {
	tb.Helper()
	path := env.Get(FileKey)
	if path == "" {
		tb.Skipf("no recorded table to measure: set %s, or ZE_TEST_MRT_FILE, to a TABLE_DUMP_V2 file (rib.*.bz2 of RouteViews, bview.*.gz of RIPE RIS, or either one uncompressed, which reads faster)", FileKey)
	}
	table, err := openTable(path)
	if err != nil {
		tb.Fatalf("read the recorded table %s: %v", path, err)
	}
	return table
}

func openTable(path string) (*Table, error) {
	counts := make(map[uint16]int)
	err := mrt.ReadFile(path, &mrt.Handler{OnRIB: func(h mrt.Header, record *mrt.RIBRecord) error {
		if !unicast(h.Subtype) {
			return nil
		}
		for i := range record.Entries {
			counts[record.Entries[i].PeerIndex]++
		}
		return nil
	}})
	if err != nil {
		return nil, err
	}
	if len(counts) == 0 {
		return nil, errNoRoutes
	}
	table := &Table{path: path}
	for index, routes := range counts {
		table.neighbors = append(table.neighbors, neighbor{index: index, routes: routes})
	}
	slices.SortFunc(table.neighbors, func(a, b neighbor) int {
		if a.routes != b.routes {
			return cmp.Compare(b.routes, a.routes)
		}
		return cmp.Compare(a.index, b.index)
	})
	return table, nil
}

// Neighbors is how many neighbors the table has routes of.
func (t *Table) Neighbors() int { return len(t.neighbors) }

// Routes is how many routes the given number of neighbors have, those with the
// most routes first.
func (t *Table) Routes(neighbors int) int {
	routes := 0
	for _, each := range t.neighbors[:min(neighbors, len(t.neighbors))] {
		routes += each.routes
	}
	return routes
}

// Each reads the file again and visits the routes of that many neighbors in the
// order of the file, which goes prefix by prefix. visit gets them in batches, and
// MUST NOT keep a batch: the next one is written over it. It MAY keep the octets
// of a route.
func (t *Table) Each(tb testing.TB, neighbors int, visit func(batch []Route)) {
	tb.Helper()
	if err := t.each(neighbors, visit); err != nil {
		tb.Fatalf("read the recorded table %s: %v", t.path, err)
	}
}

func (t *Table) each(neighbors int, visit func(batch []Route)) error {
	rank := make(map[uint16]int)
	for i, each := range t.neighbors[:min(neighbors, len(t.neighbors))] {
		rank[each.index] = i
	}
	batch := make([]Route, 0, recordedBatch)
	err := mrt.ReadFile(t.path, &mrt.Handler{OnRIB: func(h mrt.Header, record *mrt.RIBRecord) error {
		if !unicast(h.Subtype) {
			return nil
		}
		prefix := append([]byte{record.PrefixLength}, record.Prefix...)
		for i := range record.Entries {
			at, wanted := rank[record.Entries[i].PeerIndex]
			if !wanted {
				continue
			}
			route := Route{Neighbor: at, IPv6: h.Subtype == mrt.TDV2RIBIPv6Unicast, NLRI: prefix}
			if err := route.takeAttributes(record.Entries[i].Attributes); err != nil {
				return err
			}
			batch = append(batch, route)
			if len(batch) == recordedBatch {
				visit(batch)
				clear(batch)
				batch = batch[:0]
			}
		}
		return nil
	}})
	if err != nil {
		return err
	}
	if len(batch) != 0 {
		visit(batch)
	}
	return nil
}

// unicast reports whether a TABLE_DUMP_V2 subtype holds the routes that are
// measured. A table with Path Identifiers is none of them.
func unicast(subtype uint16) bool {
	if subtype == mrt.TDV2RIBIPv4Unicast {
		return true
	}
	return subtype == mrt.TDV2RIBIPv6Unicast
}

// takeAttributes splits the attributes of a RIB entry, in place. From the first
// header that does not frame, the rest stays in Attributes as it was received.
// The loop is bounded by len(attributes), because each attribute takes octets.
func (r *Route) takeAttributes(attributes []byte) error {
	kept := attributes[:0]
	hasNextHop := false
	iterator := attribute.NewAttrIterator(attributes)
	for {
		start := iterator.Offset()
		code, _, value, ok := iterator.Next()
		if !ok {
			kept = append(kept, attributes[start:]...)
			r.Attributes = kept
			break
		}
		if code == attribute.AttrMPUnreachNLRI {
			continue
		}
		if code == attribute.AttrMPReachNLRI {
			nextHop, err := recordedNextHop(value)
			if err != nil {
				return fmt.Errorf("prefix % x: %w", r.NLRI, err)
			}
			// What follows moves over these octets.
			r.NextHop = bytes.Clone(nextHop)
			continue
		}
		if code == attribute.AttrNextHop {
			hasNextHop = true
		}
		kept = append(kept, attributes[start:iterator.Offset()]...)
	}
	if hasNextHop && !r.IPv6 {
		r.NextHop = nil
	}
	return nil
}

// recordedNextHop returns the next-hop field of an MP_REACH_NLRI of a RIB entry.
//
// RFC 6396 Section 4.3.4: "only the Next Hop Address Length and Next Hop Address
// fields are included." Some recordings have the whole attribute all the same. It
// begins with the address family, whose first octet is 0, and no length is 0.
func recordedNextHop(value []byte) ([]byte, error) {
	if len(value) == 0 {
		return nil, errNoNextHop
	}
	if value[0] == 0 {
		if len(value) < 4 {
			return nil, errNoNextHop
		}
		value = value[3:]
	}
	octets := int(value[0])
	if len(value) < 1+octets {
		return nil, errNoNextHop
	}
	return value[1 : 1+octets], nil
}
