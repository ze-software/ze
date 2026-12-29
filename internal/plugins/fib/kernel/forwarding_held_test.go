// Design: docs/architecture/fib/README.md -- the routes the kernel still holds
// Related: forwarding_held.go -- heldForwardingState

package fibkernel

import (
	"errors"
	"net/netip"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// fakeForwardingReader answers both listings from the test and counts the
// second one.
type fakeForwardingReader struct {
	ze       []installedRoute
	zeErr    error
	tables   []tableRoute
	tableErr error
	wanted   []map[routeKey]struct{}
	closed   bool
}

func (r *fakeForwardingReader) listZeRoutes() ([]installedRoute, error) { return r.ze, r.zeErr }

func (r *fakeForwardingReader) listTableRoutes(want map[routeKey]struct{}) ([]tableRoute, error) {
	r.wanted = append(r.wanted, want)
	if r.tableErr != nil {
		return nil, r.tableErr
	}
	var listed []tableRoute
	for i := range r.tables {
		if _, asked := want[r.tables[i].key]; asked {
			listed = append(listed, r.tables[i])
		}
	}
	return listed, nil
}

func (r *fakeForwardingReader) close() { r.closed = true }

// askHeld asks fib-kernel's registered answer, with no plugin running, what
// reader's kernel holds.
func askHeld(t *testing.T, reader *fakeForwardingReader, routes []registry.ForwardingRoute) ([]bool, error) {
	t.Helper()
	previous := newForwardingReader
	newForwardingReader = func() (forwardingReader, error) { return reader, nil }
	t.Cleanup(func() { newForwardingReader = previous })

	reg := registry.Lookup(pluginName)
	if reg == nil || reg.HoldsForwardingState == nil {
		t.Fatal("fib-kernel registers no HoldsForwardingState")
	}
	held, err := reg.HoldsForwardingState(routes)
	if !reader.closed {
		t.Error("the listing was left open")
	}
	return held, err
}

// Goal: fib-kernel answers which routes the kernel holds from a listing of the
// kernel, by table and prefix, and never from what it installed itself.
// Method: give the listing and compare the answer for each asked route.
//
// VALIDATES: AC-9 (b), (c), AC-16, AC-23.
// PREVENTS: a route seeded as preserved that the kernel lost, that another
// table holds, or whose redirect leads to a table that forwards it nowhere.
func TestForwardingStateHeldListsZeRoutes(t *testing.T) {
	const prefix, blue, red = "192.0.2.0/24", uint32(1001), uint32(1002)
	destination := netip.MustParsePrefix(prefix)
	main := registry.ForwardingRoute{Prefix: destination, Table: mainTableID}
	inBlue := registry.ForwardingRoute{Prefix: destination, Table: blue}
	installed := func(table uint32) installedRoute {
		return installedRoute{prefix: prefix, table: table, nextHops: 1}
	}

	t.Run("by table and prefix", func(t *testing.T) {
		reader := &fakeForwardingReader{ze: []installedRoute{installed(blue)}}
		held, err := askHeld(t, reader, []registry.ForwardingRoute{
			main, inBlue,
			{Prefix: netip.MustParsePrefix("192.0.2.0/25"), Table: blue},
			{Prefix: netip.MustParsePrefix("192.0.2.9/24"), Table: blue},
		})
		if err != nil {
			t.Fatal(err)
		}
		if want := []bool{false, true, false, true}; !slices.Equal(held, want) {
			t.Errorf("held = %v, want %v", held, want)
		}
		if len(reader.wanted) != 0 {
			t.Error("the other tables were listed for routes with no redirect")
		}
	})

	t.Run("a route with only dead next hops is not held", func(t *testing.T) {
		reader := &fakeForwardingReader{ze: []installedRoute{
			{prefix: prefix, table: mainTableID, degraded: true},
			{prefix: prefix, table: blue, nextHops: 1, degraded: true},
		}}
		held, err := askHeld(t, reader, []registry.ForwardingRoute{main, inBlue})
		if err != nil {
			t.Fatal(err)
		}
		if want := []bool{false, true}; !slices.Equal(held, want) {
			t.Errorf("held = %v, want %v", held, want)
		}
	})

	t.Run("a failed listing answers an error", func(t *testing.T) {
		refused := errors.New("listing refused")
		if _, err := askHeld(t, &fakeForwardingReader{zeErr: refused}, []registry.ForwardingRoute{main}); !errors.Is(err, refused) {
			t.Errorf("error = %v, want the refused listing", err)
		}
		redirect := registry.ForwardingRoute{Prefix: destination, Table: mainTableID, NextTables: []uint32{blue}}
		reader := &fakeForwardingReader{ze: []installedRoute{installed(mainTableID)}, tableErr: refused}
		if _, err := askHeld(t, reader, []registry.ForwardingRoute{redirect}); !errors.Is(err, refused) {
			t.Errorf("error = %v, want the refused second listing", err)
		}
	})

	live, dead, onward := tableHop{}, tableHop{dead: true}, tableHop{redirects: true}
	in := func(table, priority uint32, hops ...tableHop) tableRoute {
		return tableRoute{key: routeKey{prefix: prefix, table: table}, priority: priority, hops: hops}
	}
	discard := func(table, priority uint32) tableRoute {
		return tableRoute{key: routeKey{prefix: prefix, table: table}, priority: priority, discards: true}
	}
	for _, tc := range []struct {
		name   string
		next   []uint32
		tables []tableRoute
		want   bool
	}{
		{"the table it names forwards the prefix", []uint32{blue}, []tableRoute{in(blue, 0, live)}, true},
		{"the route it leads to is gone", []uint32{blue}, nil, false},
		{"another table has the prefix", []uint32{blue}, []tableRoute{in(red, 0, live)}, false},
		{"the route it leads to has only dead next hops", []uint32{blue}, []tableRoute{in(blue, 0, dead, dead)}, false},
		{"one next hop of the route it leads to is live", []uint32{blue}, []tableRoute{in(blue, 0, dead, live)}, true},
		{"the route it leads to discards", []uint32{blue}, []tableRoute{discard(blue, 0)}, false},
		{"the route it leads to is a redirect", []uint32{blue}, []tableRoute{in(blue, 0, onward)}, false},
		{"a dead redirect beside a live next hop", []uint32{blue},
			[]tableRoute{in(blue, 0, live, tableHop{dead: true, redirects: true})}, true},
		{"the preferred route discards", []uint32{blue}, []tableRoute{in(blue, 20, live), discard(blue, 10)}, false},
		{"the preferred route forwards", []uint32{blue}, []tableRoute{discard(blue, 20), in(blue, 10, live)}, true},
		{"the preferred route is dead", []uint32{blue}, []tableRoute{in(blue, 20, live), in(blue, 10, dead)}, true},
		{"both tables of two redirects forward it", []uint32{blue, red}, []tableRoute{in(blue, 0, live), in(red, 0, live)}, true},
		{"one table of two redirects lost it", []uint32{blue, red}, []tableRoute{in(blue, 0, live)}, false},
	} {
		t.Run("redirect: "+tc.name, func(t *testing.T) {
			reader := &fakeForwardingReader{ze: []installedRoute{installed(mainTableID)}, tables: tc.tables}
			held, err := askHeld(t, reader, []registry.ForwardingRoute{
				{Prefix: destination, Table: mainTableID, NextTables: tc.next},
			})
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(held, []bool{tc.want}) {
				t.Errorf("held = %v, want %v", held, tc.want)
			}
			if len(reader.wanted) != 1 {
				t.Errorf("the other tables were listed %d times, want once", len(reader.wanted))
			}
		})
	}

	t.Run("a redirect ze's own table lost is not followed", func(t *testing.T) {
		reader := &fakeForwardingReader{tables: []tableRoute{in(blue, 0, live)}}
		held, err := askHeld(t, reader, []registry.ForwardingRoute{
			{Prefix: destination, Table: mainTableID, NextTables: []uint32{blue}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if held[0] {
			t.Error("held, want not held: the kernel lost the redirect itself")
		}
		if len(reader.wanted) != 0 {
			t.Error("the other tables were listed for a redirect that is gone")
		}
	})
}
