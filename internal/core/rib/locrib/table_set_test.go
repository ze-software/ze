// Design: docs/architecture/rib/unified-locrib.md -- one Loc-RIB per route table

package locrib

import (
	"errors"
	"net/netip"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redistevents"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
)

// instanceTable is the first table number after the base of the network
// instance range: a table other than main that a route can name.
const instanceTable uint32 = 1001

// DefaultTables reads the key pkg/plugin/sdk registers, which this test binary
// does not link; env.Get ends the process on an unregistered key.
var _ = env.MustRegister(env.EnvEntry{Key: "ze.plugin.hub.token", Type: "string", Description: "plugin auth token", Private: true, Secret: true})

// tableOf returns the store of table id of s.
func tableOf(t *testing.T, s *TableSet, id uint32) *RIB {
	t.Helper()
	rib, err := s.Table(id)
	require.NoError(t, err)
	require.Equal(t, id, rib.TableID())
	return rib
}

// VALIDATES: AC-1, one prefix in two tables is two routes: each table selects
// its own best, and removing one leaves the other's best unchanged.
// PREVENTS: a route of a network instance competing with, or withdrawing, the
// main-table route for the same prefix.
func TestTableSetIsolatesOnePrefix(t *testing.T) {
	set := NewTableSet()
	red := tableOf(t, set, instanceTable)
	mainRoute, redRoute := staticRoute(), staticRoute()
	mainRoute.Interface, redRoute.Interface = "eth0", "eth1"

	set.Main().Insert(famV4, pfx, mainRoute)
	red.Insert(famV4, pfx, redRoute)

	best, ok := set.Main().Best(famV4, pfx)
	require.True(t, ok)
	assert.Equal(t, "eth0", best.Interface)
	best, ok = red.Best(famV4, pfx)
	require.True(t, ok)
	assert.Equal(t, "eth1", best.Interface)

	revision := set.Main().Revision()
	_, changed := red.Remove(famV4, pfx, redRoute.Source, redRoute.Instance)
	assert.True(t, changed)
	_, ok = red.Best(famV4, pfx)
	assert.False(t, ok, "the withdrawn route is still selected in its table")
	best, ok = set.Main().Best(famV4, pfx)
	require.True(t, ok, "a withdrawal in another table removed the main route")
	assert.Equal(t, "eth0", best.Interface)
	assert.Equal(t, revision, set.Main().Revision(), "the main table's view moved")
}

// VALIDATES: every change names the table of the store that dispatched it,
// whichever mutation produced it: insert, hidden insert, update, removal, batch
// removal and re-selection.
// PREVENTS: a subscriber of several tables applying a change to the wrong one.
func TestTableSetStampsChangeTable(t *testing.T) {
	t.Run("main table", func(t *testing.T) { checkEveryChangeNames(t, networkinstance.DefaultTableID) })
	t.Run("instance table", func(t *testing.T) { checkEveryChangeNames(t, instanceTable) })
}

// checkEveryChangeNames drives one store of table id through each mutation that
// dispatches a change and requires every change to name id.
func checkEveryChangeNames(t *testing.T, id uint32) {
	t.Helper()
	rib := tableOf(t, NewTableSet(), id)
	var log changeLog
	rib.OnChange(log.record)
	expect := func(kind ChangeKind) {
		t.Helper()
		got := log.last(t)
		assert.Equal(t, kind, got.Kind)
		assert.Equal(t, id, got.TableID, "a %s change names the wrong table", kind)
		log.reset()
	}
	route := staticRoute()

	rib.Insert(famV4, pfx, route)
	expect(ChangeAdd)
	route.Metric = 7
	rib.Insert(famV4, pfx, route)
	expect(ChangeUpdate)

	sibling := route
	sibling.Instance, sibling.NextHop = 1, netip.MustParseAddr("192.0.2.2")
	rib.Insert(famV4, pfx, sibling)
	expect(ChangeUpdate) // same best, one more equal-cost member
	rib.Remove(famV4, pfx, sibling.Source, sibling.Instance)
	expect(ChangeUpdate)

	usePolicy(t, rib, nil, rejectAll)
	expect(ChangeRemove)
	clearPolicy(rib)
	expect(ChangeAdd)
	declare(t, map[string]uint8{"static": 77})
	rib.Reselect()
	expect(ChangeUpdate)

	rib.RemoveBatch([]RemoveKey{{Family: famV4, Prefix: pfx, Source: route.Source, Instance: route.Instance}})
	expect(ChangeRemove)

	// An insert whose own path is rejected withdraws the prefix.
	rib.Insert(famV4, pfx, route)
	expect(ChangeAdd)
	snap, err := ribpolicy.NewSnapshot(nil, rejectAll)
	require.NoError(t, err)
	ribpolicy.Set(snap) // usePolicy's cleanup clears it
	route.Metric = 8
	rib.Insert(famV4, pfx, route)
	expect(ChangeRemove)
}

// VALIDATES: R-3, a set-level subscriber receives the first change of a table
// created after it subscribed, and of the tables that existed before; once it
// unsubscribes, no table reaches it, one created later included.
// PREVENTS: the routes of a new network instance reaching no FIB.
func TestTableSetSubscriberSeesLaterTable(t *testing.T) {
	set := NewTableSet()
	early := tableOf(t, set, 1000)
	var log, other changeLog
	unsubscribe := set.OnChange(log.record)
	set.OnChange(other.record)
	late := tableOf(t, set, instanceTable)

	for _, rib := range []*RIB{set.Main(), early, late} {
		log.reset()
		rib.Insert(famV4, pfx, staticRoute())
		assert.Equal(t, rib.TableID(), log.last(t).TableID)
		assert.Len(t, log.changes, 1, "table %d reached the subscriber twice", rib.TableID())
	}

	unsubscribe()
	unsubscribe()
	log.reset()
	other.reset()
	route := staticRoute()
	route.Metric = 5
	after := tableOf(t, set, 1002)
	for _, rib := range []*RIB{set.Main(), early, late, after} {
		rib.Insert(famV4, pfx, route)
	}
	assert.Empty(t, log.changes, "a change reached a handler after it unsubscribed")
	assert.Len(t, other.changes, 4, "unsubscribing one handler silenced another")
}

// VALIDATES: the set creates no store for 0 or for a table no route can name,
// Lookup never creates one, and Tables lists what exists in number order.
// PREVENTS: a route kept in a table no FIB writer programs.
func TestTableSetRefusesInvalidTable(t *testing.T) {
	set := NewTableSet()
	for _, id := range []uint32{0, 253, 255, 999, 2000, 3000} {
		rib, err := set.Table(id)
		assert.Nil(t, rib, "table %d", id)
		_, refused := errors.AsType[*opererr.Error](err)
		assert.True(t, refused, "table %d: want an operator refusal, got %v", id, err)
	}
	_, ok := set.Lookup(instanceTable)
	assert.False(t, ok, "a table no route needed has a store")
	assert.Equal(t, []*RIB{set.Main()}, set.Tables())

	last, first := tableOf(t, set, 1999), tableOf(t, set, 1000)
	assert.Equal(t, []*RIB{set.Main(), first, last}, set.Tables())
	assert.Same(t, last, tableOf(t, set, 1999), "a second request built a second store")
	assert.Same(t, set.Main(), tableOf(t, set, networkinstance.DefaultTableID))
	found, ok := set.Lookup(1000)
	assert.True(t, ok)
	assert.Same(t, first, found)
}

// VALIDATES: AC-20, a new distance declaration and a new import policy re-judge
// the stored routes of every table.
// PREVENTS: a reload that re-ranks the main table and leaves a network instance
// on the old distances or the old filter.
func TestReselectReachesEveryTable(t *testing.T) {
	t.Run("distance", func(t *testing.T) {
		set := NewTableSet()
		ribs := []*RIB{set.Main(), tableOf(t, set, instanceTable)}
		declare(t, map[string]uint8{"static": 5, "ospf": 110})
		for _, rib := range ribs {
			rib.Insert(famV4, pfx, staticRoute())
			rib.Insert(famV4, pfx, ospfPath("192.0.2.9", 1))
		}
		declare(t, map[string]uint8{"static": 250, "ospf": 110})
		set.Reselect()
		for _, rib := range ribs {
			best, ok := rib.Best(famV4, pfx)
			require.True(t, ok)
			assert.Equal(t, redistevents.RegisterProtocol("ospf"), best.Source, "table %d kept the old winner", rib.TableID())
		}
	})
	t.Run("policy", func(t *testing.T) {
		set := DefaultTables()
		require.NotNil(t, set)
		route := staticRoute()
		prefix := netip.MustParsePrefix("10.77.0.0/24")
		ribs := []*RIB{set.Main(), tableOf(t, set, instanceTable)}
		t.Cleanup(func() {
			PublishPolicy(nil)
			for _, rib := range ribs {
				rib.Remove(famV4, prefix, route.Source, route.Instance)
			}
		})
		for _, rib := range ribs {
			rib.Insert(famV4, prefix, route)
		}
		snap, err := ribpolicy.NewSnapshot(nil, rejectAll)
		require.NoError(t, err)
		PublishPolicy(snap)
		for _, rib := range ribs {
			_, ok := rib.Best(famV4, prefix)
			assert.False(t, ok, "table %d keeps a route the policy rejects", rib.TableID())
		}
		PublishPolicy(nil)
		for _, rib := range ribs {
			_, ok := rib.Best(famV4, prefix)
			assert.True(t, ok, "table %d did not re-admit the route", rib.TableID())
		}
	})
}

// VALIDATES: the process-wide Loc-RIB every producer holds is the main table of
// the process-wide set.
// PREVENTS: producers and set-level readers working on two different stores.
func TestDefaultIsMainTableOfDefaultTables(t *testing.T) {
	require.NotNil(t, DefaultTables())
	assert.Same(t, DefaultTables(), DefaultTables())
	assert.Same(t, DefaultTables().Main(), Default())
	assert.Equal(t, networkinstance.DefaultTableID, Default().TableID())
	assert.Equal(t, networkinstance.DefaultTableID, NewRIB().TableID())
}

// VALIDATES: AC-12, an insert that updates a prefix allocates nothing in the
// main table and in an instance table, with no import chain, with a chain for
// another source, with a subscriber, and when a chain hides the path.
// PREVENTS: the table costing the BGP full-table insert path an allocation.
func TestTableSetInsertZeroAlloc(t *testing.T) {
	set := NewTableSet()
	var seen uint32
	set.OnChange(func(c Change) { seen = c.TableID }) //nolint:gocritic // hugeParam: the ChangeHandler signature passes Change by value
	for _, id := range []uint32{networkinstance.DefaultTableID, instanceTable} {
		rib := tableOf(t, set, id)
		route := ospfPath("203.0.113.1", 0)
		rib.Insert(famV4, pfx, route)
		measure := func(name string) {
			t.Helper()
			allocs := testing.AllocsPerRun(1000, func() {
				route.Metric++
				rib.Insert(famV4, pfx, route)
			})
			assert.Zero(t, allocs, "table %d, %s: an insert allocates", id, name)
		}
		measure("no chain")
		assert.Equal(t, id, seen)
		usePolicy(t, rib, map[redistevents.ProtocolID]ribpolicy.Chain{staticRoute().Source: rejectAll}, nil)
		measure("a chain for another source")
		usePolicy(t, rib, nil, rejectAll)
		measure("a hidden path")
		clearPolicy(rib)
	}
}

// VALIDATES: the shard metrics carry the table number, so two tables that hold
// one family keep their own series.
// PREVENTS: the depth of a network instance's shard overwriting the main one's.
func TestShardMetricsNameTheTable(t *testing.T) {
	reg := newBatchRecordingRegistry()
	SetMetricsRegistry(reg)
	t.Cleanup(func() { SetMetricsRegistry(nil) })
	set := NewTableSet()
	red := tableOf(t, set, instanceTable)
	route := staticRoute()
	set.Main().Insert(famV4, pfx, route)
	red.Insert(famV4, pfx, route)
	red.Lookup(famV4, pfx)
	red.Remove(famV4, pfx, route.Source, route.Instance)

	shards := shardLabel(shardIndex(pfx, len(set.Main().families[famV4].shards)))
	mainKey := "254|" + famV4.String() + "|" + shards
	redKey := "1001|" + famV4.String() + "|" + shards
	assert.Equal(t, map[string]float64{mainKey: 1, redKey: 0}, reg.gaugeSnapshot("ze_locrib_shard_depth"))
	inserts, _ := reg.counterSnapshot("ze_locrib_shard_inserts_total")
	assert.Equal(t, map[string]float64{mainKey: 1, redKey: 1}, inserts)
	lookups, _ := reg.counterSnapshot("ze_locrib_shard_lookups_total")
	assert.Equal(t, map[string]float64{redKey: 1}, lookups)
	removes, _ := reg.counterSnapshot("ze_locrib_shard_removes_total")
	assert.Equal(t, map[string]float64{redKey: 1}, removes)
	assert.Equal(t, []string{"table", "family", "shard"}, shardLabels())
}

// VALIDATES: moving a route's next hop to another table updates its one path
// and reaches subscribers with the new table.
// PREVENTS: a route that keeps forwarding through the table its next hop left.
func TestNextHopTableChangeIsAnUpdate(t *testing.T) {
	rib := tableOf(t, NewTableSet(), instanceTable)
	var log changeLog
	rib.OnChange(log.record)
	route := staticRoute()
	rib.Insert(famV4, pfx, route)
	log.reset()

	route.NextHopTableID = networkinstance.DefaultTableID
	_, changed := rib.Insert(famV4, pfx, route)
	assert.True(t, changed)
	got := log.last(t)
	assert.Equal(t, ChangeUpdate, got.Kind)
	assert.Equal(t, instanceTable, got.TableID)
	assert.Equal(t, networkinstance.DefaultTableID, got.Best.NextHopTableID)
	group, ok := rib.Lookup(famV4, pfx)
	require.True(t, ok)
	assert.Len(t, group.Paths, 1, "the same source's route became a second path")
}

// VALIDATES: a next-hop table that is the route's own table is stored as 0, the
// one spelling of "the route's own table", so the two spellings are one target.
// PREVENTS: one gateway programmed as two members of a multipath route.
func TestNextHopTableOfOwnTableIsStoredAsZero(t *testing.T) {
	rib := tableOf(t, NewTableSet(), instanceTable)
	implicit := ospfPath("192.0.2.9", 1)
	named := ospfPath("192.0.2.9", 2)
	named.NextHopTableID = instanceTable
	rib.Insert(famV4, pfx, implicit)
	rib.Insert(famV4, pfx, named)

	best, ok := rib.Best(famV4, pfx)
	require.True(t, ok)
	group, ok := rib.Lookup(famV4, pfx)
	require.True(t, ok)
	require.Len(t, group.Paths, 2)
	assert.Zero(t, group.Paths[1].NextHopTableID)
	assert.Empty(t, group.ForwardingMembers(best), "one target is listed twice")
}

// VALIDATES: each equal-cost member carries its own path's next-hop table, one
// gateway in two tables is two targets, and a member that only changes its table
// is a change of the group.
// PREVENTS: a multipath route resolving every member in the winner's table.
func TestMembersKeepTheirNextHopTable(t *testing.T) {
	rib := NewRIB()
	var log changeLog
	rib.OnChange(log.record)
	first := ospfPath("192.0.2.9", 1)
	second := ospfPath("192.0.2.9", 2)
	second.NextHopTableID = instanceTable
	rib.Insert(famV4, pfx, first)
	rib.Insert(famV4, pfx, second)

	membersOf := func() ([]ECMPMember, []ForwardingMember) {
		t.Helper()
		group, ok := rib.Lookup(famV4, pfx)
		require.True(t, ok)
		best, ok := rib.Best(famV4, pfx)
		require.True(t, ok)
		require.Equal(t, uint32(1), best.Instance)
		return group.ECMPMembers(best), group.ForwardingMembers(best)
	}
	members, forwarding := membersOf()
	require.Len(t, members, 1, "the gateway in another table is missing from the group")
	assert.Equal(t, instanceTable, members[0].NextHopTableID)
	require.Len(t, forwarding, 1)
	assert.Equal(t, instanceTable, forwarding[0].NextHopTableID)

	log.reset()
	second.NextHopTableID = 1002
	rib.Insert(famV4, pfx, second)
	assert.Equal(t, ChangeUpdate, log.last(t).Kind)
	_, forwarding = membersOf()
	require.Len(t, forwarding, 1)
	assert.Equal(t, uint32(1002), forwarding[0].NextHopTableID)

	// A path that names its whole group gives its own table to every member.
	explicit := staticRoute()
	explicit.NextHopTableID = instanceTable
	explicit.ECMP = []NextHop{{Addr: netip.MustParseAddr("192.0.2.3")}}
	group := PathGroup{Paths: []Path{explicit}}
	members = group.ECMPMembers(explicit)
	require.Len(t, members, 1)
	assert.Equal(t, instanceTable, members[0].NextHopTableID)
	forwarding = group.ForwardingMembers(explicit)
	require.Len(t, forwarding, 1)
	assert.Equal(t, instanceTable, forwarding[0].NextHopTableID)
}

// VALIDATES: tables are created, subscribed to and re-judged from several
// goroutines: every caller of one number gets one store, a subscriber sees each
// table's change once, and a handler may ask the set for a table.
// PREVENTS: two stores for one table, a table that misses a subscriber, and a
// deadlock between the set's lock and a shard's.
func TestTableSetConcurrentCreation(t *testing.T) {
	const tables = 32
	set := NewTableSet()
	var log changeLog
	set.OnChange(func(c Change) { //nolint:gocritic // hugeParam: the ChangeHandler signature passes Change by value
		if _, err := set.Table(c.TableID); err != nil {
			t.Errorf("table %d: %v", c.TableID, err)
		}
		log.record(c)
	})
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for i := range uint32(tables) {
				rib, err := set.Table(1000 + i)
				if err != nil {
					t.Errorf("table %d: %v", 1000+i, err)
					return
				}
				rib.Insert(famV4, pfx, staticRoute())
			}
		})
	}
	wg.Go(func() {
		for range tables {
			set.OnChange(func(Change) {})()
			set.Reselect()
		}
	})
	wg.Wait()

	assert.Len(t, set.Tables(), tables+1)
	seen := make(map[uint32]int)
	for i := range log.changes {
		seen[log.changes[i].TableID]++
	}
	assert.Len(t, seen, tables)
	for id, count := range seen {
		assert.Equal(t, 1, count, "table %d dispatched its one add more than once", id)
	}
}
