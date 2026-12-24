// Design: docs/architecture/core-design.md -- redistribution stays in one routing table
// Related: table_diagnostic.go -- the report on a route that states no table

package redistribute

import (
	"encoding/json"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	configredist "github.com/ze-software/ze/internal/component/config/redistribute"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
	"github.com/ze-software/ze/internal/test/pluginengine"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// redTable is the routing table of a named network instance in these tests.
const redTable uint32 = 1001

// tablePrefix is the one prefix the tests below have in both tables.
const tablePrefix = "10.7.0.0/16"

// tableRules imports the reload source into BGP in each of tables.
func tableRules(tables ...uint32) []configredist.ImportRule {
	rules := make([]configredist.ImportRule, 0, len(tables))
	for _, table := range tables {
		rules = append(rules, configredist.ImportRule{Table: table, Source: reloadSource, Destination: "bgp"})
	}
	return rules
}

// tableEntry is one route of prefix. Its metric is its table, so a consumer that
// got the route of the other table is seen by the metric too.
func tableEntry(action redistevents.RouteAction, table uint32, prefix string) redistevents.RouteChangeEntry {
	return redistevents.RouteChangeEntry{Action: action, Table: table, Prefix: netip.MustParsePrefix(prefix), Metric: table}
}

// tableBatch is one batch of the reload source.
func tableBatch(id redistevents.ProtocolID, replayID uint64, entries ...redistevents.RouteChangeEntry) *redistevents.RouteChangeBatch {
	return &redistevents.RouteChangeBatch{Protocol: id, AFI: afiIPv4, SAFI: safiUnicst, ReplayID: replayID, Entries: entries}
}

// heldIn answers whether the BGP consumer of table holds tablePrefix.
func heldIn(table uint32) bool {
	consumerHeld.mu.Lock()
	defer consumerHeld.mu.Unlock()
	_, ok := consumerHeld.set[heldKey{table: table, consumer: "bgp", source: reloadSource, family: family.IPv4Unicast, prefix: netip.MustParsePrefix(tablePrefix)}]
	return ok
}

// requireOneRouteOf requires that consumer got tablePrefix once, from table.
func requireOneRouteOf(t *testing.T, consumer *stubConsumer, table uint32) {
	t.Helper()
	injected := consumer.snapshotInjected()
	require.Len(t, injected, 1, "the consumer of table %d", table)
	require.Equal(t, tablePrefix, injected[0].entry.Prefix)
	require.Equal(t, table, injected[0].entry.Table)
	require.Equal(t, table, injected[0].entry.Metric)
}

// tableProducer is a producer with routes in more than one table. It answers a
// replay request with its whole set, because a request does not name a table.
type tableProducer struct {
	emit func(replayID uint64, entries ...redistevents.RouteChangeEntry)
	live []redistevents.RouteChangeEntry
}

// startTableRig starts the dispatcher, the replay coordinator and the watcher of
// consumers with rules for both tables, and one producer with an empty set.
func startTableRig(t *testing.T) (*testBus, *tableProducer) {
	t.Helper()
	resetState(t)
	id := redistevents.RegisterProtocol(reloadSource)
	redistevents.RegisterProducer(id)
	installRules(tableRules(mainTable, redTable))
	bus := newTestBus()
	setEventBus(bus)
	coord := newReplayCoordinator()
	setReplayCoordinator(coord)
	t.Cleanup(func() { setReplayCoordinator(nil) })

	handle := events.Register[*redistevents.RouteChangeBatch](reloadSource, redistevents.EventType)
	producer := &tableProducer{}
	producer.emit = func(replayID uint64, entries ...redistevents.RouteChangeEntry) {
		_, err := handle.Emit(bus, tableBatch(id, replayID, entries...))
		require.NoError(t, err)
	}
	redistevents.ReplayRequestEvent.Subscribe(bus, func(r *redistevents.ReplayRequest) {
		producer.emit(r.ReplayID, producer.live...)
	})
	for _, unsubscribe := range subscribe(t.Context(), bus, nil) {
		t.Cleanup(unsubscribe)
	}
	t.Cleanup(watchConsumers(bus, coord))
	return bus, producer
}

// TestRedistributionMainTableIsOneTable sends a route of the main table, then
// changes that state no table: a withdrawal of that route, a new route, a replay,
// and two routes beside a good one. It then withdraws the first route with 254.
//
// VALIDATES: AC-102 -- an entry with table 0 is dropped and reported, once for
// its batch, whatever its action. The good entry of the same batch arrives, and
// the withdrawal that states 254 still finds the route.
// PREVENTS: table 0 read as the main table, and a route lost with no report.
//
// MUTATION: remove the reportNoTable call of handleBatch or of handleReplayBatch,
// and it is red.
func TestRedistributionMainTableIsOneTable(t *testing.T) {
	for _, transport := range pluginengine.Transports() {
		t.Run(transport.String(), func(t *testing.T) {
			engine, reporter := startWithdrawalReporter(t, transport)
			resetState(t)
			id := redistevents.RegisterProtocol(reloadSource)
			installRules(tableRules(mainTable))
			consumer := registerBGPConsumer(t)
			coord := newReplayCoordinator()
			setReplayCoordinator(coord)
			t.Cleanup(func() { setReplayCoordinator(nil) })
			reports := func() []rpc.ReportIssueInput {
				reporter.queue.Flush()
				var out []rpc.ReportIssueInput
				for _, call := range engine.RPCs() {
					if call.Method != rpc.MethodReportIssue {
						continue
					}
					var in rpc.ReportIssueInput
					require.NoError(t, json.Unmarshal(call.Params, &in))
					out = append(out, in)
				}
				return out
			}

			handleBatch(reporter.ctx, nil, tableBatch(id, 0, tableEntry(redistevents.ActionAdd, mainTable, tablePrefix)))
			require.Len(t, consumer.snapshotInjected(), 1)
			require.Equal(t, uint32(254), consumer.snapshotInjected()[0].entry.Table)
			require.Empty(t, reports(), "a route that states its table is not reported")

			handleBatch(reporter.ctx, nil, tableBatch(id, 0, tableEntry(redistevents.ActionRemove, 0, tablePrefix)))
			require.Empty(t, consumer.snapshotWithdrawn(), "a withdrawal with no table withdraws nothing")
			require.True(t, heldIn(mainTable))
			require.Len(t, reports(), 1)

			handleBatch(reporter.ctx, nil, tableBatch(id, 0, tableEntry(redistevents.ActionAdd, 0, "10.8.0.0/16")))
			require.Len(t, consumer.snapshotInjected(), 1, "a route with no table reaches no consumer")
			require.Len(t, reports(), 2)

			replayID, fired := coord.onConsumerRegistered(newTestBus(), mainTable, "bgp")
			require.True(t, fired)
			handleBatch(reporter.ctx, nil, tableBatch(id, replayID, tableEntry(redistevents.ActionAdd, 0, "10.9.0.0/16")))
			require.Len(t, consumer.snapshotInjected(), 1, "a replay with no table reaches no consumer")
			require.Len(t, reports(), 3)

			handleBatch(reporter.ctx, nil, tableBatch(id, 0,
				tableEntry(redistevents.ActionAdd, 0, "10.10.0.0/16"),
				tableEntry(redistevents.ActionAdd, mainTable, "10.11.0.0/16"),
				tableEntry(redistevents.ActionAdd, 0, "10.12.0.0/16")))
			require.Len(t, consumer.snapshotInjected(), 2)
			require.Equal(t, "10.11.0.0/16", consumer.snapshotInjected()[1].entry.Prefix)

			handleBatch(reporter.ctx, nil, tableBatch(id, 0, tableEntry(redistevents.ActionRemove, mainTable, tablePrefix)))
			require.Len(t, consumer.snapshotWithdrawn(), 1)
			require.False(t, heldIn(mainTable))

			got := reports()
			require.Len(t, got, 4, "one report for each batch that has an entry with no table")
			for i, want := range []string{"Number dropped: 1. First: remove of " + tablePrefix, "Number dropped: 1. First: add of 10.8.0.0/16",
				"Number dropped: 1. First: add of 10.9.0.0/16", "Number dropped: 2. First: add of 10.10.0.0/16"} {
				assert.Equal(t, rpc.ReportRaise, got[i].Action)
				assert.Equal(t, rpc.ReportError, got[i].Severity)
				assert.Equal(t, noTableCode, got[i].Code)
				assert.Equal(t, noTableFix, got[i].Fix)
				assert.Contains(t, got[i].Message, want)
				assert.Contains(t, got[i].Message, reloadSource)
			}
			require.NotNil(t, diagnostic.Lookup(noTableCode))
			require.Contains(t, diagnostic.EventCodes(), noTableCode)
		})
	}
}

// TestRedistributionStaysInTable has the same prefix, from the same source, in the
// main table and in the table of an instance, with a BGP consumer in each.
//
// VALIDATES: AC-21 -- each consumer gets the route of its own table, whether it
// registers before the producer announces or after it, in each order. A
// withdrawal, a consumer that is replaced and a rule that goes away change one
// table and leave the other.
// PREVENTS: a route that crosses from one instance to another, and a withdrawal
// in one instance that takes the route of the other away.
//
// MUTATION: remove the comparison of tables in handleBatch, the one in
// handleReplayBatch or the one in retireEpisode, and it is red.
func TestRedistributionStaysInTable(t *testing.T) {
	both := []redistevents.RouteChangeEntry{
		tableEntry(redistevents.ActionAdd, mainTable, tablePrefix),
		tableEntry(redistevents.ActionAdd, redTable, tablePrefix),
	}
	register := func(t *testing.T, table uint32) *stubConsumer {
		t.Helper()
		consumer := &stubConsumer{name: "bgp"}
		require.NoError(t, configredist.RegisterConsumer(table, consumer))
		return consumer
	}
	orders := map[string][2]uint32{"main table first": {mainTable, redTable}, "instance first": {redTable, mainTable}}

	for name, order := range orders {
		t.Run("consumers before the routes, "+name, func(t *testing.T) {
			_, producer := startTableRig(t)
			first, second := register(t, order[0]), register(t, order[1])
			producer.emit(0, both...)
			requireOneRouteOf(t, first, order[0])
			requireOneRouteOf(t, second, order[1])
		})
		t.Run("consumers after the routes, "+name, func(t *testing.T) {
			_, producer := startTableRig(t)
			producer.live = both
			producer.emit(0, both...)
			first := register(t, order[0])
			requireOneRouteOf(t, first, order[0])
			second := register(t, order[1])
			requireOneRouteOf(t, second, order[1])
			requireOneRouteOf(t, first, order[0])
		})
	}

	t.Run("a withdrawal", func(t *testing.T) {
		_, producer := startTableRig(t)
		inMain, inRed := register(t, mainTable), register(t, redTable)
		producer.emit(0, both...)
		producer.emit(0, tableEntry(redistevents.ActionRemove, redTable, tablePrefix))
		require.Len(t, inRed.snapshotWithdrawn(), 1)
		require.Empty(t, inMain.snapshotWithdrawn())
		require.False(t, heldIn(redTable))
		require.True(t, heldIn(mainTable))
	})

	t.Run("a replaced consumer", func(t *testing.T) {
		_, producer := startTableRig(t)
		inMain, inRed := register(t, mainTable), register(t, redTable)
		producer.live = both
		producer.emit(0, both...)
		successor := &stubConsumer{name: "bgp"}
		require.True(t, configredist.ReregisterConsumer(redTable, successor))
		requireOneRouteOf(t, successor, redTable)
		require.True(t, heldIn(mainTable), "the consumer of the main table still holds its route")
		consumerHeld.mu.Lock()
		for key := range consumerHeld.retired {
			assert.Equal(t, redTable, key.table, "only the replaced consumer has ended")
		}
		assert.Len(t, consumerHeld.retired, 1)
		consumerHeld.mu.Unlock()

		producer.emit(0, tableEntry(redistevents.ActionRemove, redTable, tablePrefix))
		require.Len(t, inRed.snapshotWithdrawn(), 1, "the route is withdrawn at the consumer that accepted it")
		require.Len(t, successor.snapshotWithdrawn(), 1)
		require.Empty(t, inMain.snapshotWithdrawn())
	})

	t.Run("a rule that goes away", func(t *testing.T) {
		_, producer := startTableRig(t)
		inMain, inRed := register(t, mainTable), register(t, redTable)
		producer.live = both
		producer.emit(0, both...)
		reload(t, &ruleState{}, tableRules(mainTable))
		require.Len(t, inRed.snapshotWithdrawn(), 1)
		require.Empty(t, inMain.snapshotWithdrawn())
		requireOneRouteOf(t, inMain, mainTable)
	})
}

// TestReplayPeerPerTable has one peer address with a BGP session in the main table
// and one in the table of an instance.
//
// VALIDATES: K-9 (2) -- each session is an edge of its own, its replay gives it
// the route of its own table, and a table with no rule fires no replay.
// PREVENTS: the second session left without its routes, because the address was
// already up in the other table.
//
// MUTATION: leave table out of tablePeer in onPeerUp, or out of the entry that
// fire records, and it is red.
func TestReplayPeerPerTable(t *testing.T) {
	const peer = "192.0.2.7"
	bus, producer := startTableRig(t)
	inMain, inRed := &stubConsumer{name: "bgp"}, &stubConsumer{name: "bgp"}
	require.NoError(t, configredist.RegisterConsumer(mainTable, inMain))
	require.NoError(t, configredist.RegisterConsumer(redTable, inRed))
	producer.live = []redistevents.RouteChangeEntry{
		tableEntry(redistevents.ActionAdd, mainTable, tablePrefix),
		tableEntry(redistevents.ActionAdd, redTable, tablePrefix),
	}
	coord := getReplayCoordinator()

	require.True(t, coord.onStateUp(bus, mainTable, peer, ""))
	requireOneRouteOf(t, inMain, mainTable)
	require.Equal(t, peer, inMain.snapshotInjected()[0].entry.Peer)
	require.Empty(t, inRed.snapshotInjected(), "the peer of the instance is not up")

	require.True(t, coord.onStateUp(bus, redTable, peer, ""), "the same address in another table is another peer")
	requireOneRouteOf(t, inRed, redTable)
	requireOneRouteOf(t, inMain, mainTable)

	coord.onPeerDown(redTable, peer)
	require.False(t, coord.onStateUp(bus, mainTable, peer, ""), "the session in the main table did not go down")
	require.True(t, coord.onStateUp(bus, redTable, peer, ""))
	require.True(t, coord.onStateUp(bus, redTable, "192.0.2.8", ""))
	installRules(tableRules(mainTable))
	require.False(t, coord.onStateUp(bus, redTable, "192.0.2.9", ""), "no rule imports into BGP in that table")
}

// TestRedistributionOriginASPerTable gives the main table a local AS and judges a
// route with no origin AS in each table.
//
// VALIDATES: K-9 (3) -- the route of a table with no BGP keeps no origin AS, so it
// is not validated.
// PREVENTS: a route of an instance validated against the AS of the main table.
//
// MUTATION: ask LocalOriginAS for mainTable in applyBatchOriginAS, and it is red.
func TestRedistributionOriginASPerTable(t *testing.T) {
	ribpolicy.PublishLocalOriginAS(mainTable, 65000)
	t.Cleanup(func() { ribpolicy.PublishLocalOriginAS(mainTable, 0) })
	for table, want := range map[uint32]uint32{mainTable: 65000, redTable: 0} {
		entry := tableEntry(redistevents.ActionAdd, table, tablePrefix)
		route := redistRoute(reloadSource, 0, family.IPv4Unicast, &entry)
		applyBatchOriginAS(&route, 0)
		assert.Equal(t, want, route.Route.OriginAS, "table %d", table)
		assert.Equal(t, want != 0, route.Route.HasOriginAS, "table %d", table)
	}
}

// TestFactoryConsumersPerTable builds the consumers of one factory for two tables.
//
// VALIDATES: AC-21 -- one factory gives each table a consumer of its own.
// PREVENTS: the consumer of the second table installed over the first.
//
// MUTATION: publish each built consumer in mainTable, and it is red.
func TestFactoryConsumersPerTable(t *testing.T) {
	const destination = "factorytabletest"
	configredist.ResetConsumersForTest()
	t.Cleanup(configredist.ResetConsumersForTest)
	require.NoError(t, configredist.RegisterDestination(configredist.Destination{Name: destination}))
	require.NoError(t, configredist.RegisterConsumerFactory(configredist.ConsumerFactory{
		Name: destination,
		New:  func(configredist.RouteUpdater) configredist.RedistConsumer { return &stubConsumer{name: destination} },
	}))

	publishFactoryConsumers(constructFactoryConsumers(&nopUpdater{}, []uint32{mainTable, redTable}))

	inMain, ok := configredist.LookupConsumer(mainTable, destination)
	require.True(t, ok)
	inRed, ok := configredist.LookupConsumer(redTable, destination)
	require.True(t, ok)
	assert.NotSame(t, inMain, inRed)
}
