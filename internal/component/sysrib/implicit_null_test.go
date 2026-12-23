// Design: docs/architecture/rib/unified-locrib.md -- the labels the system RIB sends the FIB.
// Related: ldp_binding.go -- imposedLabels, and the LDP labels added before it
// Related: route_tables_test.go -- tablesFixture, forEachPlacement

package sysrib

import (
	"net/netip"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
)

// VALIDATES: the FIB entry of a route holds the received label stack without
// Implicit NULL (3), over the next hop the gateway resolves to, in the live
// change and in a replay. Explicit NULL (0 and 2) and ordinary labels stay.
// show rib keeps the stack as received.
// PREVENTS: label 3 sent to a data plane, which refuses the route, and the
// received label lost from show rib to avoid it.
//
// A route that keeps a label names a directly connected gateway. The label was
// bound by that gateway, so a label over a gateway one route further would need
// the label of the way there as well, which is not what this test judges. A
// route left with no label is plain IP, so its gateway is a recursive one.
func TestSysRIBImposesNoImplicitNull(t *testing.T) {
	type target struct{ prefix, gateway, nextHop string }
	recursive := []target{
		{"198.51.100.0/24", "10.0.1.1", "192.0.2.1"},
		{"2001:db8:ffff::/48", "2001:db8:a::1", "2001:db8:1::1"},
	}
	direct := []target{
		{"198.51.100.0/24", "192.0.2.1", "192.0.2.1"},
		{"2001:db8:ffff::/48", "2001:db8:1::1", "2001:db8:1::1"},
	}
	for name, tc := range map[string]struct {
		received, imposed []uint32
	}{
		"Implicit NULL alone":         {[]uint32{3}, nil},
		"Implicit NULL twice":         {[]uint32{3, 3}, nil},
		"Implicit NULL at the bottom": {[]uint32{100, 3}, []uint32{100}},
		"Implicit NULL at the top":    {[]uint32{3, 100}, []uint32{100}},
		"ordinary label":              {[]uint32{500}, []uint32{500}},
		"ordinary stack":              {[]uint32{100, 200}, []uint32{100, 200}},
		"IPv4 Explicit NULL":          {[]uint32{0}, []uint32{0}},
		"IPv6 Explicit NULL":          {[]uint32{2}, []uint32{2}},
	} {
		t.Run(name, func(t *testing.T) {
			forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
				f.insert(t, mainTable, "192.0.2.0/24", locrib.Path{Interface: "port0"})
				f.insert(t, mainTable, "2001:db8:1::/64", locrib.Path{Interface: "port0"})
				f.insert(t, mainTable, "10.0.1.0/24", via("192.0.2.1"))
				f.insert(t, mainTable, "2001:db8:a::/48", via("2001:db8:1::1"))
				targets := direct
				if len(tc.imposed) == 0 {
					targets = recursive
				}
				for _, target := range targets {
					path := via(target.gateway)
					path.Labels = slices.Clone(tc.received)
					f.insert(t, mainTable, target.prefix, path)

					entry := f.await(t, mainTable, target.prefix, overDevice("port0"))
					assert.Equal(t, netip.MustParseAddr(target.nextHop), entry.NextHop, target.prefix)
					assert.True(t, slices.Equal(tc.imposed, entry.Labels), "%s: the FIB is sent %v, want %v", target.prefix, entry.Labels, tc.imposed)

					shown := f.shownAttributes(t, target.prefix)
					var received []any
					for _, label := range tc.received {
						received = append(received, float64(label))
					}
					assert.Equal(t, received, shown["labels"], "%s: show rib answers the received stack", target.prefix)
				}

				replayed := 0
				for _, entries := range f.client.rib.replayChanges() {
					for i := range entries {
						for _, target := range targets {
							if entries[i].Prefix.String() != target.prefix {
								continue
							}
							replayed++
							assert.True(t, slices.Equal(tc.imposed, entries[i].Labels), "%s: a replay sends %v, want %v", target.prefix, entries[i].Labels, tc.imposed)
						}
					}
				}
				assert.Equal(t, len(targets), replayed, "a replay holds both routes")
			})
		})
	}
}

// shownAttributes answers the attributes show rib gives the one path of prefix.
func (f *tablesFixture) shownAttributes(t *testing.T, prefix string) map[string]any {
	t.Helper()
	rows := routesOf(t, f.showTables(t, limitOp(ribrows.KeyExact, prefix)))
	require.Len(t, rows, 1, prefix)
	attributes, ok := rows[0]["attributes"].(map[string]any)
	require.True(t, ok, "%s: the row %v holds no attributes", prefix, rows[0])
	return attributes
}

// VALIDATES: a neighbor that moves between an ordinary label and Implicit NULL
// moves the FIB entry between a push and a plain route.
// PREVENTS: the pushed label left in place when the neighbor asks for none,
// because the entry without label 3 was taken for no change.
func TestSysRIBRelabelsToAndFromImplicitNull(t *testing.T) {
	const prefix = "198.51.100.0/24"
	forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
		f.insert(t, mainTable, "192.0.2.0/24", locrib.Path{Interface: "port0"})
		for _, step := range []struct{ received, imposed []uint32 }{
			{[]uint32{500}, []uint32{500}},
			{[]uint32{3}, nil},
			{[]uint32{600}, []uint32{600}},
		} {
			path := via("192.0.2.1")
			path.Labels = step.received
			f.insert(t, mainTable, prefix, path)
			f.await(t, mainTable, prefix, labeled(step.imposed...))
		}
	})
}

// VALIDATES: each member of an equal-cost group, and the fast-reroute backup,
// is sent its own stack without Implicit NULL. An IPv6 member that repeats the
// primary once label 3 is gone is dropped.
// PREVENTS: label 3 surviving on a member or on a repair path, and an IPv6 route
// Linux refuses whole because the repeat was judged before label 3 was dropped.
func TestSysRIBGroupImposesNoImplicitNull(t *testing.T) {
	const v4, v6, protected = "198.51.100.0/24", "2001:db8:ffff::/48", "203.0.113.0/24"
	forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
		f.insert(t, mainTable, "192.0.2.0/24", locrib.Path{Interface: "port0"})
		f.insert(t, mainTable, "2001:db8:1::/64", locrib.Path{Interface: "port0"})

		assert.Equal(t, []string{"192.0.2.1 x1 [500]", "192.0.2.2 x1 []", "192.0.2.254 x1 []"},
			f.publishedHops(t, v4,
				shaped(equalCost("bgp", "192.0.2.1", 0), 1, 500),
				shaped(equalCost("ospf", "192.0.2.2", 0), 1, 3),
				equalCost("static", "192.0.2.254", 0)))
		assert.Equal(t, []string{"2001:db8:1::1 x1 []", "2001:db8:1::fe x1 []"},
			f.publishedHops(t, v6,
				shaped(equalCost("bgp", "2001:db8:1::1", 0), 1, 3),
				shaped(equalCost("ospf", "2001:db8:1::1", 0), 1),
				equalCost("static", "2001:db8:1::fe", 0)))

		repaired := via("192.0.2.1")
		repaired.BackupNextHop = netip.MustParseAddr("192.0.2.7")
		repaired.BackupInterface = "port1"
		repaired.BackupRepairLabels = []uint32{16010, 3}
		f.insert(t, mainTable, protected, repaired)
		entry := f.await(t, mainTable, protected, overDevice("port0"))
		require.Len(t, entry.Backup, 1)
		assert.Equal(t, []uint32{16010}, entry.Backup[0].Labels)
	})
}

// VALIDATES: a path whose own protocol received Implicit NULL is sent unlabeled
// although an LDP binding of the same prefix and next hop has a label.
// PREVENTS: label 3 dropped before LDP labels the path, which would push LDP's
// label where the neighbor asked for none.
func TestSysRIBImplicitNullTakesNoLDPLabel(t *testing.T) {
	registerLDPBindingTestProtocols(t)
	const received, held, peer = "198.51.100.0/24", "100.64.0.0/24", "192.0.2.1"
	forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
		f.insert(t, mainTable, "192.0.2.0/24", locrib.Path{Interface: "port0"})
		var batch mplsfib.LabelBindingBatch
		for _, fec := range []string{received, held} {
			batch.Bindings = append(batch.Bindings, mplsfib.LabelBinding{
				Action: mplsfib.LabelBindingAdd, FEC: netip.MustParsePrefix(fec), PeerID: "10.0.0.1",
				NextHops: []netip.Addr{netip.MustParseAddr(peer)}, Label: 16,
			})
		}
		require.NoError(t, f.client.HandleEvent(makeLabelBindingEnvelope(t, batch)))
		f.insert(t, mainTable, held, via(peer))
		f.await(t, mainTable, held, labeled(16))

		path := via(peer)
		path.Labels = []uint32{3}
		f.insert(t, mainTable, received, path)
		entry := f.await(t, mainTable, received, overDevice("port0"))
		assert.Empty(t, entry.Labels)
	})
}
