// Design: docs/architecture/rib/unified-locrib.md -- the system RIB resolves, orders and publishes per route table.
// Related: route_tables.go -- nhResolvers, gatewayTable

package sysrib

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// Two network instance tables. No name exists for either.
const (
	redTable  uint32 = 1001
	blueTable uint32 = 1002
)

// tablesFixture is a running system RIB over a daemon's whole table set.
type tablesFixture struct {
	set    *locrib.TableSet
	client *routeViewClient
	bus    *testEventBus
	source redistevents.ProtocolID
}

// forEachPlacement runs check against the real worker reading the daemon's
// tables, then against the real worker reading the selected feed of the same
// authority, as a forked system RIB does.
func forEachPlacement(t *testing.T, check func(t *testing.T, f *tablesFixture)) {
	t.Helper()
	for name, forked := range map[string]bool{"internal": false, "forked": true} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			t.Cleanup(cancel)
			f := &tablesFixture{set: locrib.NewTableSet(), bus: newTestEventBus(), source: redistevents.RegisterProtocol("static")}
			f.client = openTablesSysRIB(t, ctx, f.set, forked, newSysRIB(), f.bus)
			require.NoError(t, f.client.Start(ctx))
			waitForCurrentSysRIB(t, f.client)
			check(t, f)
		})
	}
}

func (f *tablesFixture) insert(t *testing.T, table uint32, prefix string, path locrib.Path) {
	t.Helper()
	store, err := f.set.Table(table)
	require.NoError(t, err)
	if path.Source == 0 {
		path.Source = f.source
	}
	parsed := netip.MustParsePrefix(prefix)
	store.Insert(familyForPrefix(parsed), parsed, path)
}

func (f *tablesFixture) remove(t *testing.T, table uint32, prefix string) {
	t.Helper()
	store, held := f.set.Lookup(table)
	require.True(t, held)
	parsed := netip.MustParsePrefix(prefix)
	store.Remove(familyForPrefix(parsed), parsed, f.source, 0)
}

// published answers every entry published for prefix in table, oldest first.
func (f *tablesFixture) published(table uint32, prefix string) []outgoingChange {
	parsed := netip.MustParsePrefix(prefix)
	var found []outgoingChange
	f.bus.mu.Lock()
	defer f.bus.mu.Unlock()
	for i := range f.bus.events {
		batch, ok := f.bus.events[i].Payload.(*outgoingBatch)
		if !ok {
			continue
		}
		for j := range batch.Changes {
			if batch.Changes[j].Prefix == parsed && batch.Changes[j].TableID == table {
				found = append(found, batch.Changes[j])
			}
		}
	}
	return found
}

// await waits until the newest entry of prefix in table satisfies want.
func (f *tablesFixture) await(t *testing.T, table uint32, prefix string, want func(*outgoingChange) bool) outgoingChange {
	t.Helper()
	var last outgoingChange
	waitFor(t, 5*time.Second, func() bool {
		entries := f.published(table, prefix)
		if len(entries) == 0 {
			return false
		}
		last = entries[len(entries)-1]
		return want(&last)
	})
	return last
}

func overDevice(name string) func(*outgoingChange) bool {
	return func(entry *outgoingChange) bool {
		return entry.Action != routeaction.Withdraw && entry.Interface == name
	}
}

func withdrawn(entry *outgoingChange) bool { return entry.Action == routeaction.Withdraw }

func via(gateway string) locrib.Path {
	return locrib.Path{NextHop: netip.MustParseAddr(gateway)}
}

// VALIDATES: spec-vrf-2 AC-3: a route of a table resolves its gateway in that
// table, though the main table covers the same address over another device.
// PREVENTS: one resolver answering for every table. Before the tables, the red
// route was never published: the system RIB subscribed to main alone.
func TestSysRIBResolvesInRouteTable(t *testing.T) {
	forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
		f.insert(t, mainTable, "192.0.2.0/24", locrib.Path{Interface: "main0"})
		f.insert(t, redTable, "192.0.2.0/24", locrib.Path{Interface: "red0"})
		f.insert(t, redTable, "198.51.100.0/24", via("192.0.2.1"))
		f.insert(t, mainTable, "198.51.100.0/24", via("192.0.2.1"))

		red := f.await(t, redTable, "198.51.100.0/24", overDevice("red0"))
		assert.Zero(t, red.NextHopTableID, "a next hop of the route's own table names none")
		f.await(t, mainTable, "198.51.100.0/24", overDevice("main0"))
	})
}

// VALIDATES: spec-vrf-2 AC-4: a route that names a next-hop table resolves
// there, and its entry names both tables.
// PREVENTS: the next hop resolved in the route's own table, which covers the
// address over another device.
func TestSysRIBResolvesInNextHopTable(t *testing.T) {
	forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
		f.insert(t, mainTable, "192.0.2.0/24", locrib.Path{Interface: "main0"})
		f.insert(t, redTable, "192.0.2.0/24", locrib.Path{Interface: "red0"})
		leaked := via("192.0.2.1")
		leaked.NextHopTableID = mainTable
		f.insert(t, redTable, "198.51.100.0/24", leaked)

		entry := f.await(t, redTable, "198.51.100.0/24", overDevice("main0"))
		assert.Equal(t, mainTable, entry.NextHopTableID)
	})
}

// VALIDATES: a route that leaves a table is withdrawn from it by number, and
// the copy in its new table stands.
// PREVENTS: a route left forwarding in its old table. The kernel writer no
// longer removes it there when a change names another table.
func TestSysRIBWithdrawsFromTheTableARouteLeaves(t *testing.T) {
	forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
		const prefix = "198.51.100.0/24"
		f.insert(t, redTable, prefix, locrib.Path{Interface: "red0"})
		f.await(t, redTable, prefix, overDevice("red0"))

		f.insert(t, blueTable, prefix, locrib.Path{Interface: "blue0"})
		f.remove(t, redTable, prefix)

		f.await(t, redTable, prefix, withdrawn)
		f.await(t, blueTable, prefix, overDevice("blue0"))
		for _, entry := range f.published(blueTable, prefix) {
			assert.False(t, withdrawn(&entry), "leaving one table withdraws nothing from the other")
		}
	})
}

// VALIDATES: spec-vrf-2 R-4: a changed cover of the main table re-evaluates the
// red route that resolved through it, and not the blue route that resolves the
// same address in its own table.
// PREVENTS: a leaked route left on a dead device, or every table re-evaluated
// for one table's change.
//
// A re-evaluation that changes nothing publishes nothing, so the publications
// alone cannot show that the blue route was left alone. The test also reads the
// dependents a change of each cover reaches, the list cascadeChanges starts from.
//
// MUTATION: in nhResolvers.covered, append the hops of every table's resolver.
// MUTATION: in nhResolvers.track, record every hop in the main table's resolver.
func TestSysRIBCascadePerTable(t *testing.T) {
	forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
		f.insert(t, mainTable, "192.0.2.0/24", locrib.Path{Interface: "main0"})
		f.insert(t, blueTable, "192.0.2.0/24", locrib.Path{Interface: "blue0"})
		leaked := via("192.0.2.1")
		leaked.NextHopTableID = mainTable
		f.insert(t, redTable, "198.51.100.0/24", leaked)
		f.insert(t, blueTable, "198.51.100.0/24", via("192.0.2.1"))
		f.await(t, redTable, "198.51.100.0/24", overDevice("main0"))
		f.await(t, blueTable, "198.51.100.0/24", overDevice("blue0"))
		before := len(f.published(blueTable, "198.51.100.0/24"))

		cover := netip.MustParsePrefix("192.0.2.0/24")
		for coverTable, routeTable := range map[uint32]uint32{mainTable: redTable, blueTable: blueTable} {
			reached, err := readConsumer(f.client.rib, f.client, "ze show rib nexthop", func(resolvers *nhResolvers) []nhDependent {
				var dependents []nhDependent
				for _, hop := range resolvers.covered(coverTable, cover, nil) {
					dependents = append(dependents, resolvers.dependents(hop)...)
				}
				return dependents
			})
			require.NoError(t, err)
			assert.Equal(t, []nhDependent{{table: routeTable, prefix: netip.MustParsePrefix("198.51.100.0/24")}}, reached,
				"a change of the cover in table %d reaches the route of table %d alone", coverTable, routeTable)
		}

		f.insert(t, mainTable, "192.0.2.0/24", locrib.Path{Interface: "main1"})
		f.await(t, redTable, "198.51.100.0/24", overDevice("main1"))
		assert.Len(t, f.published(blueTable, "198.51.100.0/24"), before, "the blue route did not depend on the main cover")
	})
}

// VALIDATES: a cover precedes its dependent only when it is in the table the
// dependent resolves in: its own, or the one its next hop names.
// PREVENTS: a cover of another table reordering a publication, or a leaked
// route sent ahead of the cover it needs.
func TestSysRIBPublicationOrderPerTable(t *testing.T) {
	dependent := netip.MustParsePrefix("198.51.100.0/24")
	cover := netip.MustParsePrefix("203.0.113.0/24")
	for name, tc := range map[string]struct {
		coverTable, nextHopTable uint32
		first                    netip.Prefix
	}{
		"cover in the same table":     {redTable, 0, cover},
		"cover in another table":      {mainTable, 0, dependent},
		"cover in the next-hop table": {mainTable, mainTable, cover},
	} {
		t.Run(name, func(t *testing.T) {
			batches, err := orderForwarding(map[family.Family][]outgoingChange{family.IPv4Unicast: {
				{Action: routeaction.Add, TableID: redTable, Prefix: dependent, Protocol: "static",
					NextHop: netip.MustParseAddr("203.0.113.1"), NextHopTableID: tc.nextHopTable},
				{Action: routeaction.Add, TableID: tc.coverTable, Prefix: cover, Protocol: "static", Interface: "port1"},
			}}, 0)
			require.NoError(t, err)
			require.NotEmpty(t, batches)
			assert.Equal(t, tc.first, batches[0].Changes[0].Prefix)
		})
	}
}

// VALIDATES: spec-vrf-2 AC-13: adds, updates, withdrawals and a replay each name
// their table, 254 for main.
// PREVENTS: an entry with no table, which a FIB writer can only guess about.
func TestSysRIBEveryEntryNamesItsTable(t *testing.T) {
	forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
		tables := map[uint32]string{mainTable: "198.51.100.0/24", redTable: "203.0.113.0/24"}
		for table, prefix := range tables {
			f.insert(t, table, prefix, locrib.Path{Interface: "port0"})
			f.await(t, table, prefix, overDevice("port0"))
			f.insert(t, table, prefix, locrib.Path{Interface: "port1"})
			f.await(t, table, prefix, overDevice("port1"))
		}
		replayed := 0
		for _, entries := range f.client.rib.replayChanges() {
			for i := range entries {
				replayed++
				assert.Equal(t, tables[entries[i].TableID], entries[i].Prefix.String(), "a replayed entry names its table")
			}
		}
		assert.Equal(t, len(tables), replayed, "a replay holds the route of each table")
		for table, prefix := range tables {
			f.remove(t, table, prefix)
			f.await(t, table, prefix, withdrawn)
		}
	})
}

// VALIDATES: spec-vrf-2 AC-13 for the cleanup withdraw: one prefix published in
// two tables is two ledger rows, each withdrawn from its own table.
// PREVENTS: a ledger keyed by prefix, which withdraws one of the two.
func TestRouteViewCleanupWithdrawsFromEachTable(t *testing.T) {
	var authority routeViewAuthority
	owner, opened := routeViewOpenTest(t, &authority, locrib.NewRIB())
	page := routeViewReadTest(t, &authority, owner, opened.Session, 0, 1)
	bus := newTestEventBus()
	both, red := routeViewOutputBatch(), routeViewOutputBatch()
	both.Changes[0].TableID = mainTable
	red.Changes[0].TableID = redTable
	both.Changes = append(both.Changes, red.Changes...)
	_, err := authority.publish(t.Context(), owner, routeViewPublication{Session: opened.Session, Cursor: page.Cursor, Operation: 1, Batch: both}, bus)
	require.NoError(t, err)
	_, err = authority.close(owner, opened.Session)
	require.NoError(t, err)

	last, ok := bus.lastEvent().Payload.(*outgoingBatch)
	require.True(t, ok)
	var tables []uint32
	for i := range last.Changes {
		assert.True(t, withdrawn(&last.Changes[i]))
		tables = append(tables, last.Changes[i].TableID)
	}
	slices.Sort(tables)
	assert.Equal(t, []uint32{mainTable, redTable}, tables)
}

// VALIDATES: spec-vrf-2 AC-23: a Service SID, the route's own or an equal-cost
// member's, resolves in the main table for a red route and for a route whose
// next hop names the red table.
// PREVENTS: a red cover of the SID keeping up a route whose underlay is gone.
func TestSysRIBServiceSIDResolvesInMainTable(t *testing.T) {
	const own, member = "2001:db8:a::/48", "2001:db8:b::/48"
	forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
		for _, table := range []uint32{mainTable, redTable} {
			f.insert(t, table, "192.0.2.0/24", locrib.Path{Interface: "port0"})
			f.insert(t, table, own, locrib.Path{Interface: "port0"})
			f.insert(t, table, member, locrib.Path{Interface: "port0"})
		}
		route := func(protocol, gateway, sid string, nextHopTable uint32) locrib.Path {
			return locrib.Path{Source: redistevents.RegisterProtocol(protocol), NextHop: netip.MustParseAddr(gateway),
				DistanceOverride: 20, HasDistanceOverride: true, Metric: 10,
				SRv6SID: netip.MustParseAddr(sid), NextHopTableID: nextHopTable}
		}
		for _, at := range []struct{ table, nextHopTable uint32 }{{redTable, 0}, {mainTable, redTable}} {
			f.insert(t, at.table, "198.51.100.0/24", route("bgp", "192.0.2.1", "2001:db8:a::1", at.nextHopTable))
			f.insert(t, at.table, "198.51.100.0/24", route("ospf", "192.0.2.2", "2001:db8:b::1", at.nextHopTable))
			f.await(t, at.table, "198.51.100.0/24", func(entry *outgoingChange) bool { return len(entry.ECMPPaths) == 1 })
		}

		f.remove(t, mainTable, member)
		for _, table := range []uint32{redTable, mainTable} {
			entry := f.await(t, table, "198.51.100.0/24", func(entry *outgoingChange) bool { return len(entry.ECMPPaths) == 0 })
			assert.Equal(t, netip.MustParseAddr("2001:db8:a::1"), entry.SRv6SID, "the member whose SID lost its main cover left")
		}
		f.remove(t, mainTable, own)
		for _, table := range []uint32{redTable, mainTable} {
			f.await(t, table, "198.51.100.0/24", withdrawn)
		}
	})
}

// VALIDATES: a selected page and a candidate page carry the table from the
// daemon's stores through JSON, and a candidate request reads the one it names.
// PREVENTS: one prefix in two tables reaching a consumer as one route.
func TestRouteViewCarriesTable(t *testing.T) {
	set := locrib.NewTableSet()
	red, err := set.Table(redTable)
	require.NoError(t, err)
	prefix := netip.MustParsePrefix("198.51.100.0/24")
	path := locrib.Path{Source: redistevents.RegisterProtocol("static"), NextHop: netip.MustParseAddr("192.0.2.1"),
		ECMP: []locrib.NextHop{{Addr: netip.MustParseAddr("192.0.2.2")}}}
	set.Main().Insert(family.IPv4Unicast, prefix, path)
	path.NextHopTableID = mainTable
	red.Insert(family.IPv4Unicast, prefix, path)
	var authority routeViewAuthority
	owner := routeViewOwner()
	t.Cleanup(func() { assert.NoError(t, authority.cleanup(owner)) })
	opened, err := authority.open(t.Context(), owner, set, rpc.RouteViewOpenInput{})
	require.NoError(t, err)

	page := routeViewReadTest(t, &authority, owner, opened.Session, opened.Cursor, 4096)
	encoded, err := json.Marshal(page)
	require.NoError(t, err)
	var decoded rpc.RouteViewReadOutput
	require.NoError(t, json.Unmarshal(encoded, &decoded))
	require.Len(t, decoded.Entries, 2)
	assert.Equal(t, mainTable, decoded.Entries[0].TableID)
	assert.Zero(t, decoded.Entries[0].Path.NextHopTableID)
	assert.Equal(t, redTable, decoded.Entries[1].TableID)
	assert.Equal(t, mainTable, decoded.Entries[1].Path.NextHopTableID)
	require.Len(t, decoded.Entries[1].Path.ECMP, 1)
	assert.Equal(t, mainTable, decoded.Entries[1].Path.ECMP[0].NextHopTableID)

	_, err = authority.readCandidates(t.Context(), owner, rpc.RouteViewCandidatesInput{
		Session: opened.Session, Limit: rpc.RouteViewRecordsMax})
	requireRouteViewRefusal(t, err, "Candidate request names no route table",
		`Add "table-id" to the request: 254 for the main table, or the number of a network instance table`)
	for _, want := range []uint32{mainTable, redTable} {
		asked := want
		candidates, err := authority.readCandidates(t.Context(), owner, rpc.RouteViewCandidatesInput{
			Session: opened.Session, Limit: rpc.RouteViewRecordsMax, TableID: asked})
		require.NoError(t, err)
		encoded, err := json.Marshal(candidates)
		require.NoError(t, err)
		var read rpc.RouteViewCandidatesOutput
		require.NoError(t, json.Unmarshal(encoded, &read))
		require.Len(t, read.Entries, 1)
		var entry candidateEntry
		require.NoError(t, json.Unmarshal(read.Entries[0], &entry))
		assert.Equal(t, want, entry.TableID, "asked for table %d", asked)
		assert.Equal(t, uint32(1), read.OtherTablesTotal)
	}
}

// VALIDATES: the forked projection answers a longest match in the table asked,
// and refuses an entry of a table no route can name.
// PREVENTS: a red cover answering a main lookup.
func TestRouteViewProjectionPerTable(t *testing.T) {
	inMainTable, inRed := projectionEntry("192.0.2.0/24"), projectionEntry("192.0.2.0/25")
	inRed.TableID = redTable
	projection := projectionFixture(t)
	_, err := projection.Apply(projectionPage(3, rpc.RouteViewPhaseSnapshot, true, inMainTable, inRed))
	require.NoError(t, err)
	address := netip.MustParseAddr("192.0.2.1")
	for table, want := range map[uint32]string{mainTable: "192.0.2.0/24", redTable: "192.0.2.0/25"} {
		_, matched, found := projection.TableLPM(table, family.IPv4Unicast, address)
		require.True(t, found, "table %d", table)
		assert.Equal(t, want, matched.String())
	}
	_, _, found := projection.TableLPM(blueTable, family.IPv4Unicast, address)
	assert.False(t, found, "a table with no route covers nothing")

	for _, table := range []uint32{7000, 0} {
		invalid := projectionEntry("192.0.2.0/24")
		invalid.TableID = table
		_, err = projectionFixture(t).Apply(projectionPage(2, rpc.RouteViewPhaseSnapshot, true, invalid))
		require.ErrorContains(t, err, "is not a table a route can name", "table %d", table)
	}
}

// VALIDATES: a publication that names a table no route can hold, for the route,
// its next hop or a member's, is refused; an instance table is accepted.
// PREVENTS: a writer programming a table no producer owns.
func TestRouteViewOutputRefusesInvalidTable(t *testing.T) {
	for name, tc := range map[string]struct {
		set     func(*sysribevents.BestChangeEntry)
		refused bool
	}{
		"instance table":           {func(e *sysribevents.BestChangeEntry) { e.TableID, e.NextHopTableID = redTable, mainTable }, false},
		"no table":                 {func(e *sysribevents.BestChangeEntry) { e.TableID = 0 }, true},
		"invalid table":            {func(e *sysribevents.BestChangeEntry) { e.TableID = 7000 }, true},
		"invalid next-hop table":   {func(e *sysribevents.BestChangeEntry) { e.NextHopTableID = 7000 }, true},
		"invalid member's table":   {func(e *sysribevents.BestChangeEntry) { e.ECMPPaths[0].NextHopTableID = 7000 }, true},
		"the local table of Linux": {func(e *sysribevents.BestChangeEntry) { e.TableID = 255 }, true},
	} {
		batch := routeViewOutputBatch()
		tc.set(&batch.Changes[0])
		err := routeViewValidateOutput(&batch)
		assert.Equal(t, tc.refused, err != nil, "%s: %v", name, err)
	}
}

// VALIDATES: the native size of a publication counts the table keys as JSON
// writes them.
// PREVENTS: a native publication admitted over the frame its JSON twin fits.
func TestRouteViewOutputEntrySizeCountsTables(t *testing.T) {
	input := routeViewPublication{Session: "size", Operation: 1, Batch: routeViewOutputBatch()}
	input.Batch.Changes[0].TableID = redTable
	input.Batch.Changes[0].NextHopTableID = mainTable
	input.Batch.Changes[0].ECMPPaths[0].NextHopTableID = mainTable
	assert.Equal(t, len(routeViewOutputJSON(t, input)), routeViewPublicationBytes(input))

	// An entry that names no table writes no table-id key, so it counts none.
	input.Batch.Changes[0].TableID = 0
	assert.Equal(t, len(routeViewOutputJSON(t, input)), routeViewPublicationBytes(input))
}

// showTables runs show rib with the operations through the running consumer.
func (f *tablesFixture) showTables(t *testing.T, pipes ...sdk.PipeOperation) map[string]any {
	t.Helper()
	data, err := f.client.ShowRIB(t.Context(), sdk.CommandInstance{}, pipes)
	require.NoError(t, err)
	var answer map[string]any
	require.NoError(t, json.Unmarshal([]byte(encodedAnswer(t, data)), &answer))
	return answer
}

// VALIDATES: spec-vrf-2 AC-18: show rib lists main alone, and `| limit table-id`
// lists the table it numbers, whose rows write `table` null and the number.
// PREVENTS: rows of two tables mixed with nothing to tell them apart.
func TestShowRIBAnswersOneTable(t *testing.T) {
	forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
		f.insert(t, mainTable, "10.0.0.0/8", locrib.Path{Interface: "eth1"})
		f.insert(t, redTable, "10.0.0.0/8", locrib.Path{Interface: "eth2"})
		for _, pipes := range [][]sdk.PipeOperation{nil, {limitOp(ribrows.KeyTableID, "254")}} {
			rows := routesOf(t, f.showTables(t, pipes...))
			require.Len(t, rows, 1)
			assert.Equal(t, "eth1", rows[0]["interface"])
			assert.Equal(t, "default", rows[0]["table"])
			attributes, _ := rows[0]["attributes"].(map[string]any)
			assert.NotContains(t, attributes, "table-id")
		}
		rows := routesOf(t, f.showTables(t, limitOp(ribrows.KeyTableID, "1001")))
		require.Len(t, rows, 1)
		assert.Equal(t, "eth2", rows[0]["interface"])
		assert.Nil(t, rows[0]["table"])
		attributes, _ := rows[0]["attributes"].(map[string]any)
		assert.Equal(t, float64(redTable), attributes["table-id"])
	})
}

// VALIDATES: spec-vrf-2 AC-19: other-tables-total counts the tables other than
// the listed one that hold a route, whatever other key the line has.
// PREVENTS: an operator reading an answer about main as the whole RIB.
func TestShowRIBCountsOtherTables(t *testing.T) {
	forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
		f.insert(t, mainTable, "10.0.0.0/8", locrib.Path{Interface: "eth1"})
		f.insert(t, redTable, "10.0.0.0/8", locrib.Path{Interface: "eth2"})
		for _, pipes := range [][]sdk.PipeOperation{
			nil,
			{limitOp(ribrows.KeyTableID, "1001")},
			{limitOp(ribrows.KeyExact, "203.0.113.0/24")},
			{limitOp(ribrows.KeyFamily, "ipv6/unicast")},
		} {
			assert.Equal(t, float64(1), f.showTables(t, pipes...)[keyOtherTablesTotal], "%v", pipes)
		}
		f.remove(t, redTable, "10.0.0.0/8")
		assert.Equal(t, float64(0), f.showTables(t)[keyOtherTablesTotal], "the emptied table holds no route")
	})
}

// VALIDATES: spec-vrf-2 AC-30: one gateway in two tables is two rows, each
// naming its table, and a dependent names the table that holds it.
// PREVENTS: a leaked route listed as a route of the table it resolves in.
func TestShowRIBNexthopNamesEveryTable(t *testing.T) {
	forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
		f.insert(t, mainTable, "192.0.2.0/24", locrib.Path{Interface: "main0"})
		f.insert(t, redTable, "192.0.2.0/24", locrib.Path{Interface: "red0"})
		f.insert(t, redTable, "198.51.100.0/24", via("192.0.2.1"))
		leaked := via("192.0.2.1")
		leaked.NextHopTableID = mainTable
		f.insert(t, redTable, "203.0.113.0/24", leaked)
		f.await(t, redTable, "198.51.100.0/24", overDevice("red0"))
		f.await(t, redTable, "203.0.113.0/24", overDevice("main0"))

		answer, err := readConsumer(f.client.rib, f.client, "ze show rib nexthop", (*nhResolvers).showRIBNexthop)
		require.NoError(t, err)
		require.Len(t, answer.NextHops, 2)
		assert.Equal(t, mainTable, answer.NextHops[0].TableID)
		assert.Equal(t, []nextHopDependent{{Prefix: netip.MustParsePrefix("203.0.113.0/24"), TableID: redTable}}, answer.NextHops[0].Dependents)
		assert.Equal(t, redTable, answer.NextHops[1].TableID)
		assert.Equal(t, []nextHopDependent{{Prefix: netip.MustParsePrefix("198.51.100.0/24"), TableID: redTable}}, answer.NextHops[1].Dependents)
	})
}

// labeled answers whether an entry programs its route with exactly labels.
func labeled(labels ...uint32) func(*outgoingChange) bool {
	return func(entry *outgoingChange) bool {
		return entry.Action != routeaction.Withdraw && slices.Equal(entry.Labels, labels)
	}
}

// VALIDATES: spec-vrf-2 AC-21: an LDP binding labels the published main-table
// route, which loses the label with the binding and gains it again. The same
// prefix in another table, and a main-table route whose next hop is looked up in
// another table, are published with no label throughout.
// PREVENTS: a red route sent with a label its peer bound for the main table.
func TestLDPBindingDecoratesMainTableOnly(t *testing.T) {
	registerLDPBindingTestProtocols(t)
	const both, leaked, peer = "198.51.100.0/24", "203.0.113.0/24", "192.0.2.1"
	forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
		bind := func(action mplsfib.LabelBindingAction) {
			t.Helper()
			var batch mplsfib.LabelBindingBatch
			for _, fec := range []string{both, leaked} {
				batch.Bindings = append(batch.Bindings, mplsfib.LabelBinding{
					Action: action, FEC: netip.MustParsePrefix(fec), PeerID: "10.0.0.1",
					NextHops: []netip.Addr{netip.MustParseAddr(peer)}, Label: 16,
				})
			}
			require.NoError(t, f.client.HandleEvent(makeLabelBindingEnvelope(t, batch)))
		}
		f.insert(t, mainTable, "192.0.2.0/24", locrib.Path{Interface: "main0"})
		f.insert(t, redTable, "192.0.2.0/24", locrib.Path{Interface: "red0"})
		f.insert(t, mainTable, both, via(peer))
		f.await(t, mainTable, both, overDevice("main0"))
		bind(mplsfib.LabelBindingAdd)
		f.await(t, mainTable, both, labeled(16))

		// The binding is held from here on, so a route it wrongly labels is
		// published with the label the first time.
		f.insert(t, redTable, both, via(peer))
		other := via(peer)
		other.NextHopTableID = redTable
		f.insert(t, mainTable, leaked, other)
		f.await(t, redTable, both, overDevice("red0"))
		f.await(t, mainTable, leaked, overDevice("red0"))

		bind(mplsfib.LabelBindingWithdraw)
		f.await(t, mainTable, both, labeled())
		bind(mplsfib.LabelBindingAdd)
		f.await(t, mainTable, both, labeled(16))

		for _, route := range []struct {
			table  uint32
			prefix string
		}{{redTable, both}, {mainTable, leaked}} {
			for _, entry := range f.published(route.table, route.prefix) {
				assert.Empty(t, entry.Labels, "%s in table %d", route.prefix, route.table)
				assert.Equal(t, netip.MustParseAddr(peer), entry.NextHop, "%s in table %d", route.prefix, route.table)
			}
		}
	})
}

// VALIDATES: spec-vrf-2 AC-20 for a distance commit: each table's selected path
// follows the new distances, though the producers sent their routes once.
// PREVENTS: a reselection of the main table alone, which leaves a red route on
// the protocol the operator demoted.
func TestSysRIBDistanceChangeReachesEveryTable(t *testing.T) {
	const prefix = "198.51.100.0/24"
	tables := []uint32{mainTable, redTable}
	ospf, isis := redistevents.RegisterProtocol("ospf"), redistevents.RegisterProtocol("isis")
	forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
		for _, table := range tables {
			f.insert(t, table, prefix, locrib.Path{Source: isis, Interface: "isis0"})
			f.insert(t, table, prefix, locrib.Path{Source: ospf, Interface: "ospf0"})
			f.await(t, table, prefix, overDevice("ospf0"))
		}
		distances, err := parseAdminDistanceConfig(`{"rib":{"distance":{"isis":100}}}`)
		require.NoError(t, err)
		permitted, err := parseFIBImportConfig("{}")
		require.NoError(t, err)
		require.NoError(t, f.client.applyConfiguration(t.Context(), distances, permitted))
		for _, table := range tables {
			f.await(t, table, prefix, overDevice("isis0"))
		}
	})
}

// awaitShownPaths waits until show rib lists prefix of the main table over
// paths next hops, all of one forwarding group, and answers the rows. What that
// group owes the FIB is published by then.
func (f *tablesFixture) awaitShownPaths(t *testing.T, prefix string, paths int) []map[string]any {
	t.Helper()
	var rows []map[string]any
	waitFor(t, 5*time.Second, func() bool {
		rows = routesOf(t, f.showTables(t, limitOp(ribrows.KeyExact, prefix)))
		if len(rows) != paths {
			return false
		}
		return !slices.ContainsFunc(rows, func(row map[string]any) bool { return row["ecmp-paths"] != float64(paths) })
	})
	// The rows can show a group the worker has yet to publish. The worker scans
	// for show rib between two publications, so a second scan waits for it.
	f.showTables(t)
	return rows
}

// equalCost is a path of protocol that ties with every other equalCost path.
func equalCost(protocol, gateway string, nextHopTable uint32) locrib.Path {
	return locrib.Path{Source: redistevents.RegisterProtocol(protocol), NextHop: netip.MustParseAddr(gateway),
		DistanceOverride: 20, HasDistanceOverride: true, Metric: 10, NextHopTableID: nextHopTable}
}

// VALIDATES: two next hops looked up in two tables that end at one gateway and
// device are published once, whether both are members or one is the primary.
// show rib still lists each, because selection holds both.
// PREVENTS: a leaked path that gives one IPv4 next hop two shares, or that makes
// Linux refuse a whole IPv6 route.
func TestSysRIBPublishesOneNextHopForTwoTables(t *testing.T) {
	const prefix, shared = "198.51.100.0/24", "192.0.2.1"
	for name, tc := range map[string]struct {
		paths   []locrib.Path
		members []string
	}{
		"two members": {
			[]locrib.Path{equalCost("bgp", "192.0.2.9", 0), equalCost("ospf", shared, 0), equalCost("isis", shared, redTable)},
			[]string{shared},
		},
		"the primary and a member": {
			[]locrib.Path{equalCost("bgp", shared, 0), equalCost("ospf", shared, redTable)},
			nil,
		},
	} {
		t.Run(name, func(t *testing.T) {
			forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
				for _, table := range []uint32{mainTable, redTable} {
					f.insert(t, table, "192.0.2.0/24", locrib.Path{Interface: "port0"})
				}
				for i := range tc.paths {
					f.insert(t, mainTable, prefix, tc.paths[i])
				}
				f.awaitShownPaths(t, prefix, len(tc.paths))

				entry := f.await(t, mainTable, prefix, overDevice("port0"))
				assert.Equal(t, tc.paths[0].NextHop, entry.NextHop)
				var members []string
				for i := range entry.ECMPPaths {
					members = append(members, entry.ECMPPaths[i].NextHop.String())
				}
				assert.Equal(t, tc.members, members)
			})
		})
	}
}

// VALIDATES: of two members with one address looked up in two tables, each show
// rib row carries the weight and labels of its own path.
// PREVENTS: a row joined to the other member because the address, the source and
// the device agree. The instances are swapped for the second prefix, so the
// order the rows are built in cannot hide it.
func TestShowRIBJoinsMemberByNextHopTable(t *testing.T) {
	forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
		for prefix, tableOf := range map[string]map[uint8]uint32{
			"198.51.100.0/24": {1: 0, 2: redTable},
			"203.0.113.0/24":  {1: redTable, 2: 0},
		} {
			f.insert(t, mainTable, prefix, equalCost("bgp", "192.0.2.9", 0))
			for _, instance := range []uint8{1, 2} {
				path := equalCost("ospf", "192.0.2.1", tableOf[instance])
				path.Instance, path.Weight, path.Labels = uint32(instance), instance+1, []uint32{100 * uint32(instance)}
				f.insert(t, mainTable, prefix, path)
			}
			members := 0
			for _, row := range f.awaitShownPaths(t, prefix, 3) {
				if row["protocol"] != "ospf" {
					continue
				}
				members++
				attributes, ok := row["attributes"].(map[string]any)
				require.True(t, ok)
				instance, ok := attributes["instance"].(float64)
				require.True(t, ok)
				assert.Equal(t, instance+1, attributes["weight"], "%s instance %v", prefix, instance)
				assert.Equal(t, []any{100 * instance}, attributes["labels"], "%s instance %v", prefix, instance)
				assert.NotContains(t, attributes, "next-hop-table-id")
			}
			assert.Equal(t, 2, members, prefix)
		}
	})
}

// shaped answers path with its share and label stack.
func shaped(path locrib.Path, weight uint8, labels ...uint32) locrib.Path {
	path.Weight, path.Labels = weight, labels
	return path
}

// steered gives a path a Service SID that the connected IPv6 prefix covers.
func steered(path locrib.Path) locrib.Path {
	path.SRv6SID = netip.MustParseAddr("2001:db8:1::5")
	return path
}

// hopText writes one published next hop as its gateway, share and label stack.
func hopText(gateway netip.Addr, weight uint8, labels []uint32) string {
	return fmt.Sprintf("%s x%d %v", gateway, weight, labels)
}

// publishedHops inserts paths for prefix of the main table, whose last path is
// over a next hop no other names. It waits until that one is published, so every
// path was read, and answers the entry's next hops, the primary first.
func (f *tablesFixture) publishedHops(t *testing.T, prefix string, paths ...locrib.Path) []string {
	t.Helper()
	for i := range paths {
		f.insert(t, mainTable, prefix, paths[i])
	}
	last := paths[len(paths)-1].NextHop
	entry := f.await(t, mainTable, prefix, func(entry *outgoingChange) bool {
		return slices.ContainsFunc(entry.ECMPPaths, func(hop sysribevents.ECMPPath) bool { return hop.NextHop == last })
	})
	hops := []string{hopText(entry.NextHop, entry.Weight, entry.Labels)}
	for i := range entry.ECMPPaths {
		hops = append(hops, hopText(entry.ECMPPaths[i].NextHop, entry.ECMPPaths[i].Weight, entry.ECMPPaths[i].Labels))
	}
	return hops
}

// VALIDATES: spec-vrf-2 AC-13: an IPv4 route of a router with one table keeps a
// next hop two of its gateways resolve to, once per path, with each path's share.
// A repeat of the primary is dropped where its lookup was in another table, and
// from an IPv6 route, and only when its label stack is the primary's or a Service
// SID replaces both.
// PREVENTS: IPv4 shares that change on a router with no instance, an IPv6 route
// Linux refuses whole, and a labeled path lost beside an unlabeled one.
func TestSysRIBRepeatOfThePrimaryNextHop(t *testing.T) {
	const v4, v6 = "198.51.100.0/24", "2001:db8:ffff::/48"
	last4, last6 := equalCost("static", "192.0.2.254", 0), equalCost("static", "2001:db8:1::fe", 0)
	for name, tc := range map[string]struct {
		prefix string
		paths  []locrib.Path
		want   []string
	}{
		"IPv4, one table": {
			v4, []locrib.Path{equalCost("bgp", "10.0.1.1", 0), equalCost("ospf", "10.0.2.1", 0), last4},
			[]string{"192.0.2.1 x0 []", "192.0.2.1 x1 []", "192.0.2.254 x1 []"},
		},
		"IPv4, one table, unequal shares": {
			v4, []locrib.Path{shaped(equalCost("bgp", "10.0.1.1", 0), 3), shaped(equalCost("ospf", "10.0.2.1", 0), 2), last4},
			[]string{"192.0.2.1 x3 []", "192.0.2.1 x2 []", "192.0.2.254 x1 []"},
		},
		"IPv6, one table": {
			v6, []locrib.Path{equalCost("bgp", "2001:db8:a::1", 0), equalCost("ospf", "2001:db8:b::1", 0), last6},
			[]string{"2001:db8:1::1 x0 []", "2001:db8:1::fe x1 []"},
		},
		"IPv4, two tables": {
			v4, []locrib.Path{equalCost("bgp", "192.0.2.1", 0), equalCost("ospf", "192.0.2.1", redTable), last4},
			[]string{"192.0.2.1 x0 []", "192.0.2.254 x1 []"},
		},
		"IPv4, two tables, other labels": {
			v4, []locrib.Path{equalCost("bgp", "192.0.2.1", 0), shaped(equalCost("ospf", "192.0.2.1", redTable), 1, 300), last4},
			[]string{"192.0.2.1 x0 []", "192.0.2.1 x1 [300]", "192.0.2.254 x1 []"},
		},
		"IPv6, one table, other labels": {
			v6, []locrib.Path{equalCost("bgp", "2001:db8:1::1", 0), shaped(equalCost("ospf", "2001:db8:1::1", 0), 1, 300), last6},
			[]string{"2001:db8:1::1 x0 []", "2001:db8:1::1 x1 [300]", "2001:db8:1::fe x1 []"},
		},
		"IPv6, a repeat beside other labels": {
			v6, []locrib.Path{
				shaped(equalCost("bgp", "2001:db8:1::1", 0), 1, 101), shaped(equalCost("ospf", "2001:db8:1::1", 0), 1, 101),
				shaped(equalCost("isis", "2001:db8:1::1", 0), 1, 201), last6,
			},
			[]string{"2001:db8:1::1 x1 [101]", "2001:db8:1::1 x1 [201]", "2001:db8:1::fe x1 []"},
		},
		"IPv6, other labels under one Service SID": {
			v6, []locrib.Path{
				steered(shaped(equalCost("bgp", "2001:db8:1::1", 0), 1, 101)),
				shaped(equalCost("ospf", "2001:db8:1::1", 0), 1, 201), last6,
			},
			[]string{"2001:db8:1::1 x1 [101]", "2001:db8:1::fe x1 []"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
				for _, table := range []uint32{mainTable, redTable} {
					f.insert(t, table, "192.0.2.0/24", locrib.Path{Interface: "port0"})
					f.insert(t, table, "2001:db8:1::/64", locrib.Path{Interface: "port0"})
				}
				for _, recursive := range []string{"10.0.1.0/24", "10.0.2.0/24"} {
					f.insert(t, mainTable, recursive, via("192.0.2.1"))
				}
				for _, recursive := range []string{"2001:db8:a::/48", "2001:db8:b::/48"} {
					f.insert(t, mainTable, recursive, via("2001:db8:1::1"))
				}
				assert.Equal(t, tc.want, f.publishedHops(t, tc.prefix, tc.paths...))
			})
		})
	}
}

// VALIDATES: a member is compared with the primary by the labels the FIB is sent.
// A member LDP labels stays beside an unlabeled primary, and one LDP gives the
// primary's own label is dropped. LDP labels neither primary, because its next
// hop is looked up in the red table.
// PREVENTS: a comparison made before LDP adds its label, which answers both the
// other way round.
func TestSysRIBComparesTheLabelsLDPAdds(t *testing.T) {
	registerLDPBindingTestProtocols(t)
	const labeledMember, repeat, held, peer = "198.51.100.0/24", "203.0.113.0/24", "100.64.0.0/24", "192.0.2.1"
	forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
		for _, table := range []uint32{mainTable, redTable} {
			f.insert(t, table, "192.0.2.0/24", locrib.Path{Interface: "port0"})
		}
		var batch mplsfib.LabelBindingBatch
		for _, fec := range []string{labeledMember, repeat, held} {
			batch.Bindings = append(batch.Bindings, mplsfib.LabelBinding{
				Action: mplsfib.LabelBindingAdd, FEC: netip.MustParsePrefix(fec), PeerID: "10.0.0.1",
				NextHops: []netip.Addr{netip.MustParseAddr(peer)}, Label: 16,
			})
		}
		require.NoError(t, f.client.HandleEvent(makeLabelBindingEnvelope(t, batch)))
		f.insert(t, mainTable, held, via(peer))
		f.await(t, mainTable, held, labeled(16))

		last := equalCost("static", "192.0.2.254", 0)
		assert.Equal(t, []string{"192.0.2.1 x0 []", "192.0.2.1 x1 [16]", "192.0.2.254 x1 []"},
			f.publishedHops(t, labeledMember, equalCost("bgp", peer, redTable), equalCost("ospf", peer, 0), last))
		assert.Equal(t, []string{"192.0.2.1 x1 [16]", "192.0.2.254 x1 []"},
			f.publishedHops(t, repeat, shaped(equalCost("bgp", peer, redTable), 1, 16), equalCost("ospf", peer, 0), last))
	})
}

// VALIDATES: a repeat of the primary leaves a full group before the group is
// bounded, so every other next hop is published.
// PREVENTS: the last next hop cut from the group to make room for the repeat.
func TestSysRIBFullGroupLosesNoNextHopToARepeat(t *testing.T) {
	const prefix, shared = "198.51.100.0/24", "192.0.2.1"
	forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
		for _, table := range []uint32{mainTable, redTable} {
			f.insert(t, table, "192.0.2.0/24", locrib.Path{Interface: "port0"})
		}
		full := equalCost("ospf", shared, redTable)
		var want []netip.Addr
		for next := netip.MustParseAddr(shared).Next(); len(want) < sysribevents.MaxECMPPaths-1; next = next.Next() {
			want = append(want, next)
			full.ECMP = append(full.ECMP, locrib.NextHop{Addr: next})
		}
		f.insert(t, mainTable, prefix, equalCost("bgp", shared, 0))
		f.insert(t, mainTable, prefix, full)

		entry := f.await(t, mainTable, prefix, func(entry *outgoingChange) bool { return len(entry.ECMPPaths) > 0 })
		var members []netip.Addr
		for i := range entry.ECMPPaths {
			members = append(members, entry.ECMPPaths[i].NextHop)
		}
		assert.Equal(t, want, members)
	})
}
