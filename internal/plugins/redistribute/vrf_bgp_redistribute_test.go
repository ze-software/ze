// Design: docs/architecture/core-design.md -- redistribution stays in one routing table, late-join replay
// Design: docs/guide/redistribution.md -- per-table BGP consumers and shared admission lookup
// Related: consumers.go -- tableConsumerHub, scopedRouteUpdater, resolveStateEventTable

package redistribute

import (
	"context"
	"encoding/json"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/bgp/redistribute" // register the real bgp ConsumerFactory
	"github.com/ze-software/ze/internal/component/config"
	configredist "github.com/ze-software/ze/internal/component/config/redistribute"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

type recordingSingleConnUpdater struct {
	nopUpdater
	mu                  sync.Mutex
	lookupRegistrations int
	lookup              rpc.OriginAdmissionLookupHandler
	calls               []rpc.UpdateRouteInput
}

func (u *recordingSingleConnUpdater) OnOriginAdmissionLookup(handler rpc.OriginAdmissionLookupHandler) {
	u.mu.Lock()
	u.lookupRegistrations++
	u.lookup = handler
	u.mu.Unlock()
}

func (u *recordingSingleConnUpdater) UpdateRouteRequestResult(ctx context.Context, input rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
	u.mu.Lock()
	u.calls = append(u.calls, input)
	lookup := u.lookup
	u.mu.Unlock()

	if lookup != nil && input.OriginAdmissionID != 0 {
		if _, err := lookup(ctx, rpc.OriginAdmissionLookupInput{
			AdmissionID: input.OriginAdmissionID,
			Family:      family.IPv4Unicast.String(),
			Prefix:      "10.0.0.0/24",
			Destination: "192.0.2.2",
			PeerOwner:   42,
			Operation:   rpc.OriginIntakeAnnounce,
			DeadlineMS:  time.Now().Add(time.Second).UnixMilli(),
		}); err != nil {
			return nil, err
		}
	}
	return &rpc.UpdateRouteOutput{Announced: 1}, nil
}

func sectionJSON(t *testing.T, tree *config.Tree) string {
	t.Helper()
	raw, err := json.Marshal(tree.ToPluginMap())
	require.NoError(t, err)
	return string(raw)
}

func makeTopRedistSection(t *testing.T, source string) sdk.ConfigSection {
	t.Helper()
	tree := config.NewTree()
	dest := config.NewTree()
	dest.AddListEntry("import", source, config.NewTree())
	tree.GetOrCreateContainer("redistribute").AddListEntry("destination", "bgp", dest)
	return sdk.ConfigSection{Root: configRoot, Data: sectionJSON(t, tree)}
}

func makeInstanceRedistSection(t *testing.T, instance string, table uint32, source string) sdk.ConfigSection {
	t.Helper()
	tree := config.NewTree()
	inst := config.NewTree()
	dest := config.NewTree()
	dest.AddListEntry("import", source, config.NewTree())
	inst.GetOrCreateContainer("redistribute").AddListEntry("destination", "bgp", dest)
	tree.GetOrCreateContainer("network").AddListEntry("instance", instance, inst)
	return sdk.ConfigSection{
		Root:            instanceRoot,
		NetworkInstance: instance,
		Table:           table,
		Data:            sectionJSON(t, tree),
	}
}

// TestAdmissionLookupServesEachConsumer proves AC-41: ONE
// OnOriginAdmissionLookup callback on the single connection serves every
// per-table BGP consumer (`default` table 254 and named VRF `red` table 1001,
// including adding `red`'s rule via live commit), draws unique monotonic
// admission IDs from ONE shared counter, stamps `network-instance` on
// `update-route` for `red` while keeping `default` empty, and returns the exact
// table's snapshot on lookup.
//
// VALIDATES: tableConsumerHub, scopedRouteUpdater, BGPConsumer shared
// admissionIDAllocator, live-commit ruleState.verify/apply consumer addition.
// PREVENTS: Per-table consumers overwriting OnOriginAdmissionLookup, colliding
// admission IDs across VRFs, or omitting network-instance on VRF update-route.
func TestAdmissionLookupServesEachConsumer(t *testing.T) {
	resetState(t)
	staticID := redistevents.RegisterProtocol("static")
	require.NoError(t, configredist.RegisterSource(configredist.RouteSource{
		Name:           "static",
		Protocol:       "static",
		InstanceRoutes: true,
	}))

	base := &recordingSingleConnUpdater{}
	hub := newTableConsumerHub(base)
	hub.ensureTable(mainTable, "")
	setTableHub(hub)
	t.Cleanup(func() { setTableHub(nil) })

	rules := &ruleState{hub: hub}
	// Boot with only top-level `default` redistribution into BGP.
	require.NoError(t, rules.configure([]sdk.ConfigSection{
		makeTopRedistSection(t, "static"),
	}))
	hub.start()

	require.Equal(t, 1, base.lookupRegistrations, "base OnOriginAdmissionLookup must be registered exactly once")

	// Live commit adds `red` (table 1001) redistribution into BGP.
	require.NoError(t, rules.verify([]sdk.ConfigSection{
		makeTopRedistSection(t, "static"),
		makeInstanceRedistSection(t, "red", redTable, "static"),
	}))
	require.NoError(t, rules.apply())
	rules.committed()

	require.Equal(t, 1, base.lookupRegistrations, "adding a VRF consumer on live commit must not re-register base lookup")

	_, hasDefault := configredist.LookupConsumer(mainTable, "bgp")
	_, hasRed := configredist.LookupConsumer(redTable, "bgp")
	require.True(t, hasDefault, "default table 254 bgp consumer must be registered")
	require.True(t, hasRed, "red table 1001 bgp consumer must be registered")

	// Inject the EXACT SAME prefix in both default (254) and red (1001).
	handleBatch(t.Context(), nil, &redistevents.RouteChangeBatch{
		Protocol: staticID,
		AFI:      afiIPv4,
		SAFI:     safiUnicst,
		Entries: []redistevents.RouteChangeEntry{
			{Action: redistevents.ActionAdd, Table: mainTable, Prefix: netip.MustParsePrefix("10.0.0.0/24"), Metric: 10},
			{Action: redistevents.ActionAdd, Table: redTable, Prefix: netip.MustParsePrefix("10.0.0.0/24"), Metric: 20},
		},
	})

	base.mu.Lock()
	calls := append([]rpc.UpdateRouteInput(nil), base.calls...)
	lookup := base.lookup
	base.mu.Unlock()

	require.Len(t, calls, 2, "expected one update-route per table")
	assert.Empty(t, calls[0].NetworkInstance, "default table update-route must omit network-instance")
	assert.Equal(t, "red", calls[1].NetworkInstance, "red table update-route must stamp network-instance")
	assert.NotZero(t, calls[0].OriginAdmissionID)
	assert.NotZero(t, calls[1].OriginAdmissionID)
	assert.Greater(t, calls[1].OriginAdmissionID, calls[0].OriginAdmissionID, "admission IDs must be strictly monotonic across tables")

	// Query the single shared lookup handler for both IDs and verify exact table isolation.
	outDefault, err := lookup(t.Context(), rpc.OriginAdmissionLookupInput{
		AdmissionID: calls[0].OriginAdmissionID,
		Family:      family.IPv4Unicast.String(),
		Prefix:      "10.0.0.0/24",
		Destination: "192.0.2.2",
		PeerOwner:   42,
		Operation:   rpc.OriginIntakeAnnounce,
		DeadlineMS:  time.Now().Add(time.Second).UnixMilli(),
	})
	require.NoError(t, err)
	assert.Equal(t, mainTable, outDefault.Snapshot.Table)
	assert.Equal(t, uint32(10), outDefault.Snapshot.SourceMetric)

	outRed, err := lookup(t.Context(), rpc.OriginAdmissionLookupInput{
		AdmissionID: calls[1].OriginAdmissionID,
		Family:      family.IPv4Unicast.String(),
		Prefix:      "10.0.0.0/24",
		Destination: "192.0.2.2",
		PeerOwner:   42,
		Operation:   rpc.OriginIntakeAnnounce,
		DeadlineMS:  time.Now().Add(time.Second).UnixMilli(),
	})
	require.NoError(t, err)
	assert.Equal(t, redTable, outRed.Snapshot.Table)
	assert.Equal(t, uint32(20), outRed.Snapshot.SourceMetric)
}

// TestReplayTargetsPeerOfInstance proves AC-21 & parent P-5: VRF-tagged peer
// state events (both structured and text) resolve to the peer's own instance
// routing table, fire replay targeting only `(table, peer)` without touching
// the same peer IP in another table, fail closed for unknown named instances,
// and increment `ze_bgp_redistribute_replay_total{source, network_instance}`.
//
// VALIDATES: resolveStateEventTable, parseStateEvent network-instance parsing,
// replayCoordinator per-table targeting, ze_bgp_redistribute_replay_total
// network_instance label.
// PREVENTS: VRF peer-up events falling back to mainTable (254) or replaying
// default-table routes into a named instance.
func TestReplayTargetsPeerOfInstance(t *testing.T) {
	const peer = "192.0.2.2"
	bus, producer := startTableRig(t)

	rec := newRecordingRegistry()
	setMetricsRegistry(rec)
	t.Cleanup(func() { metricsPtr.Store(nil) })

	hub := newTableConsumerHub(nil)
	hub.ensureTable(mainTable, "")
	hub.ensureTable(redTable, "red")
	setTableHub(hub)
	t.Cleanup(func() { setTableHub(nil) })

	inMain, inRed := &stubConsumer{name: "bgp"}, &stubConsumer{name: "bgp"}
	require.NoError(t, configredist.RegisterConsumer(mainTable, inMain))
	require.NoError(t, configredist.RegisterConsumer(redTable, inRed))

	producer.live = []redistevents.RouteChangeEntry{
		tableEntry(redistevents.ActionAdd, mainTable, tablePrefix),
		tableEntry(redistevents.ActionAdd, redTable, tablePrefix),
	}
	coord := getReplayCoordinator()

	// 1. Text state event tagged with `network-instance red` parses cleanly and
	// resolves to redTable (1001).
	addr, state, reason, inst := parseStateEvent("peer " + peer + " remote as 65010 state up network-instance red initial-replay 7\n")
	require.Equal(t, peer, addr)
	require.Equal(t, "up", state)
	require.Empty(t, reason)
	require.Equal(t, "red", inst)

	table, ok := resolveStateEventTable(inst, hub)
	require.True(t, ok)
	require.Equal(t, redTable, table)

	require.True(t, coord.onStateUp(bus, table, addr, reason))
	requireOneRouteOf(t, inRed, redTable)
	assert.Equal(t, peer, inRed.snapshotInjected()[0].entry.Peer)
	assert.Empty(t, inMain.snapshotInjected(), "red peer-up must not replay into default table")

	// 2. Structured event for default (empty NetworkInstance) resolves to mainTable (254).
	defaultTable, ok := resolveStateEventTable("", hub)
	require.True(t, ok)
	require.Equal(t, mainTable, defaultTable)
	require.True(t, coord.onStateUp(bus, defaultTable, peer, ""))
	requireOneRouteOf(t, inMain, mainTable)
	assert.Equal(t, peer, inMain.snapshotInjected()[0].entry.Peer)

	// 3. Unknown named instance fails closed (never falls back to table 254).
	_, unknownOK := resolveStateEventTable("ghost-vrf", hub)
	assert.False(t, unknownOK, "unknown network instance must fail closed")

	// 4. ze_bgp_redistribute_replay_total carries both source and network_instance labels.
	assert.Equal(t, int64(1), rec.value("ze_bgp_redistribute_replay_total{"+reloadSource+",red}"))
	assert.Equal(t, int64(1), rec.value("ze_bgp_redistribute_replay_total{"+reloadSource+","+networkinstance.DefaultName+"}"))
}

// TestRetireForTxDropsHeldAndUnregistersConsumerWithRollback proves Phase 2
// pre-teardown section-retire drops held records and unregisters consumers for
// the retiring VRF table while leaving default (254) intact, and rollbackRetired
// restores the retired table's consumer if the transaction aborts.
func TestRetireForTxDropsHeldAndUnregistersConsumerWithRollback(t *testing.T) {
	resetState(t)
	base := &recordingSingleConnUpdater{}
	hub := newTableConsumerHub(base)
	hub.ensureTable(mainTable, "")
	hub.ensureTable(redTable, "red")
	hub.start()
	setTableHub(hub)
	t.Cleanup(func() { setTableHub(nil) })

	rules := &ruleState{hub: hub}
	consumerHeld.set[heldKey{consumer: "bgp", source: "static", family: family.IPv4Unicast, prefix: netip.MustParsePrefix("198.51.101.0/24"), table: redTable}] = heldRoute{}
	consumerHeld.set[heldKey{consumer: "bgp", source: "static", family: family.IPv4Unicast, prefix: netip.MustParsePrefix("203.0.113.0/24"), table: mainTable}] = heldRoute{}

	payload, err := json.Marshal([]rpc.ConfigDiffSection{{
		Root:            instanceRoot,
		NetworkInstance: "red",
		Table:           redTable,
		Removed:         "{}",
	}})
	require.NoError(t, err)

	require.NoError(t, rules.retireForTx("tx-1", payload))
	_, hasRed := configredist.LookupConsumer(redTable, "bgp")
	_, hasMain := configredist.LookupConsumer(mainTable, "bgp")
	assert.False(t, hasRed, "retired VRF table consumer must be unregistered")
	assert.True(t, hasMain, "default table consumer must remain registered")
	assert.Len(t, consumerHeld.set, 1, "only default table held record should remain")

	require.NoError(t, rules.rollbackRetired("tx-1"))
	_, hasRedRestored := configredist.LookupConsumer(redTable, "bgp")
	assert.True(t, hasRedRestored, "rollbackRetired must restore the VRF table consumer")
}
