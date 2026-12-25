// Design: docs/architecture/ospf/ospf-4-component-config.md -- multi-VRF OSPF runtime, commands, metrics, doctor, and redistribution.
// Design: docs/architecture/ospf/ospf-10-as-external-asbr.md -- per-VRF redistribution isolation.
// Design: docs/architecture/ospf/ospf-13-cli-diag-interop.md -- instance-scoped CLI, multi-instance show rib ospf, and doctor.
//
// VALIDATES: spec-vrf-4f Phase 4 (AC-1, AC-4, AC-6, AC-7, AC-8):
//   - TestOSPFInstanceRedistributionIsolation: InstanceRoutes: true, isolated per-table
//     redistribution Consumers and Sources (table 254 vs 1001), Replay isolation, and
//     clean teardown on VRF retirement.
//   - TestOSPFInstanceCommandsAndShowRIB: OnExecuteInstanceCommand dispatch across
//     default and named instances, refusal of unconfigured instances, bare multi-instance
//     `show rib ospf` (table name + attributes.table-id), and instance-scoped
//     `show network instance <name> rib ospf`.
//   - TestOSPFInstanceMetricsLabel: `network_instance` label across OSPF metrics for
//     default and named VRFs, plus gauge series deletion when a named VRF retires.
//   - TestOSPFInstanceAppliesAfterInterfaces: plugin dependency ordering places
//     `interface` before `ospf`, and a named VRF whose kernel VRF device appears after
//     activation reopens its transports via vrffollow without disturbing default.
//   - TestOSPFInstanceDoctorChecks: config-sanity, GR NVS, and runtime interface-address
//     doctor checks inspect named instances with `network instance <name> ospf ...` paths
//     while keeping default paths verbatim.
//
// PREVENTS: cross-VRF redistribution leaks, named-instance CLI falling back to default,
// bare `show rib ospf` hiding named-instance routes or omitting `table-id`, stale metrics
// after VRF removal, or doctor missing named-instance faults.

package ospf

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	configredist "github.com/ze-software/ze/internal/component/config/redistribute"
	ifcomp "github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/metrics"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	ospfpacket "github.com/ze-software/ze/internal/plugins/ospf/packet"
	ospfredistribute "github.com/ze-software/ze/internal/plugins/ospf/redistribute"
	"github.com/ze-software/ze/internal/plugins/ospf/transport"
	ospftypes "github.com/ze-software/ze/internal/plugins/ospf/types"
	ospfv3transport "github.com/ze-software/ze/internal/plugins/ospf/v3/transport"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	phase4VRFRed    = "red"
	phase4VRFBlue   = "blue"
	phase4TableRed  = uint32(1001)
	phase4RIDDef    = "1.1.1.1"
	phase4RIDRed    = "2.2.2.2"
	phase4Area0     = "0.0.0.0"
	phase4PrefixDef = "10.10.1.0/24"
	phase4PrefixRed = "10.20.2.0/24"
)

// phase4DeletingRegistry records GaugeVec/CounterVec writes and Delete calls
// keyed by "metric|label1,label2,..." so tests can verify both network_instance
// isolation and stale-gauge deletion on VRF removal.
type phase4DeletingRegistry struct {
	metrics.NopRegistry
	mu        sync.Mutex
	gauges    map[string]float64
	counters  map[string]float64
	deleted   map[string]bool
	labelDefs map[string][]string
}

func newPhase4DeletingRegistry() *phase4DeletingRegistry {
	return &phase4DeletingRegistry{
		gauges:    make(map[string]float64),
		counters:  make(map[string]float64),
		deleted:   make(map[string]bool),
		labelDefs: make(map[string][]string),
	}
}

func (r *phase4DeletingRegistry) GaugeVec(name, _ string, labels []string) metrics.GaugeVec {
	r.mu.Lock()
	r.labelDefs[name] = append([]string(nil), labels...)
	r.mu.Unlock()
	return &phase4GaugeVec{r: r, name: name}
}

func (r *phase4DeletingRegistry) CounterVec(name, _ string, labels []string) metrics.CounterVec {
	r.mu.Lock()
	r.labelDefs[name] = append([]string(nil), labels...)
	r.mu.Unlock()
	return &phase4CounterVec{r: r, name: name}
}

func (r *phase4DeletingRegistry) HistogramVec(name, help string, buckets []float64, labels []string) metrics.HistogramVec {
	r.mu.Lock()
	r.labelDefs[name] = append([]string(nil), labels...)
	r.mu.Unlock()
	return r.NopRegistry.HistogramVec(name, help, buckets, labels)
}

func (r *phase4DeletingRegistry) hasGauge(name string, labels ...string) (float64, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	v, ok := r.gauges[name+"|"+strings.Join(labels, ",")]
	return v, ok
}

func (r *phase4DeletingRegistry) counterVal(name string, labels ...string) float64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.counters[name+"|"+strings.Join(labels, ",")]
}

func (r *phase4DeletingRegistry) wasDeleted(name string, labels ...string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.deleted[name+"|"+strings.Join(labels, ",")]
}

func (r *phase4DeletingRegistry) remainingForInstance(instance string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var leftover []string
	suffix := "," + instance
	for k := range r.gauges {
		if strings.HasSuffix(k, suffix) || strings.HasSuffix(k, "|"+instance) {
			leftover = append(leftover, k)
		}
	}
	slices.Sort(leftover)
	return leftover
}

type phase4GaugeVec struct {
	r    *phase4DeletingRegistry
	name string
}

func (v *phase4GaugeVec) With(labels ...string) metrics.Gauge {
	return phase4Gauge{r: v.r, key: v.name + "|" + strings.Join(labels, ",")}
}

func (v *phase4GaugeVec) Delete(labels ...string) bool {
	key := v.name + "|" + strings.Join(labels, ",")
	v.r.mu.Lock()
	defer v.r.mu.Unlock()
	_, existed := v.r.gauges[key]
	delete(v.r.gauges, key)
	v.r.deleted[key] = true
	return existed
}

type phase4Gauge struct {
	r   *phase4DeletingRegistry
	key string
}

func (g phase4Gauge) Set(val float64) {
	g.r.mu.Lock()
	g.r.gauges[g.key] = val
	g.r.mu.Unlock()
}

func (g phase4Gauge) Inc() { g.Add(1) }
func (g phase4Gauge) Dec() { g.Add(-1) }
func (g phase4Gauge) Add(delta float64) {
	g.r.mu.Lock()
	g.r.gauges[g.key] += delta
	g.r.mu.Unlock()
}

type phase4CounterVec struct {
	r    *phase4DeletingRegistry
	name string
}

func (v *phase4CounterVec) With(labels ...string) metrics.Counter {
	return phase4Counter{r: v.r, key: v.name + "|" + strings.Join(labels, ",")}
}

func (v *phase4CounterVec) Delete(...string) bool { return false }

type phase4Counter struct {
	r   *phase4DeletingRegistry
	key string
}

func (c phase4Counter) Inc() { c.Add(1) }
func (c phase4Counter) Add(delta float64) {
	c.r.mu.Lock()
	c.r.counters[c.key] += delta
	c.r.mu.Unlock()
}

// phase4InstallPeerRoute installs a 2-way point-to-point Router-LSA pair
// between rootRID and peerRID where peerRID advertises a /24 stub network, so
// SPF computes a real intra-area route (RFC 2328 §16.1 skips the root's own
// directly-connected stubs). Both LSAs use InitialSequenceNumber.Next() so
// they replace any earlier 0x80000001 self-origination cleanly.
func phase4InstallPeerRoute(t *testing.T, db interface {
	Install(ospftypes.AreaID, ospfpacket.LSA) bool
}, rootRID, peerRID ospftypes.RouterID, stub [4]byte, metric ospftypes.Metric) {
	t.Helper()
	seq := ospftypes.InitialSequenceNumber.Next()
	rootLSA := ospfpacket.LSA{
		Header: ospfpacket.LSAHeader{
			Options:           ospftypes.OptionE,
			Type:              ospftypes.LSTypeRouter,
			LinkStateID:       ospftypes.LinkStateID(rootRID),
			AdvertisingRouter: rootRID,
			Sequence:          seq,
		},
		Router: &ospfpacket.RouterLSA{
			Links: []ospfpacket.RouterLink{{
				Type:     ospfpacket.RouterLinkTypeP2P,
				LinkID:   ospftypes.LinkStateID(peerRID),
				LinkData: [4]byte{192, 0, 2, 1},
				Metric:   10,
			}},
		},
	}
	peerLSA := ospfpacket.LSA{
		Header: ospfpacket.LSAHeader{
			Options:           ospftypes.OptionE,
			Type:              ospftypes.LSTypeRouter,
			LinkStateID:       ospftypes.LinkStateID(peerRID),
			AdvertisingRouter: peerRID,
			Sequence:          seq,
		},
		Router: &ospfpacket.RouterLSA{
			Links: []ospfpacket.RouterLink{
				{
					Type:     ospfpacket.RouterLinkTypeP2P,
					LinkID:   ospftypes.LinkStateID(rootRID),
					LinkData: [4]byte{192, 0, 2, 2},
					Metric:   10,
				},
				{
					Type:     ospfpacket.RouterLinkTypeStub,
					LinkID:   ospftypes.LinkStateID(stub),
					LinkData: [4]byte{255, 255, 255, 0},
					Metric:   metric,
				},
			},
		},
	}
	require.True(t, db.Install(ospftypes.BackboneArea, rootLSA), "install root Router-LSA")
	require.True(t, db.Install(ospftypes.BackboneArea, peerLSA), "install peer Router-LSA")
}

func phase4EngineConfig(rid string) ospfConfig {
	return ospfConfig{
		present:  true,
		RouterID: ridOf(rid),
		Areas:    []areaConfig{{AreaID: ospftypes.BackboneArea}},
	}
}

func phase4BuildVRF(t *testing.T, name string, table uint32, rid string, stub [4]byte) *vrfOSPF {
	t.Helper()
	be4 := &fakeBackend{}
	eng, err := newEngineForInstance(transport.New(be4), v4Codec{}, afIPv4Unicast, name, table)
	require.NoError(t, err)
	eng.initSPFWithLocRIB(nil)

	cfg := phase4EngineConfig(rid)
	eng.mu.Lock()
	eng.cfg = cfg
	eng.mu.Unlock()
	eng.configureSPF(cfg)

	if stub != ([4]byte{}) {
		phase4InstallPeerRoute(t, eng.lsdb, cfg.RouterID, ospftypes.RouterID{9, 9, 9, 1}, stub, 10)
		eng.spf.Run()
	}

	instMgr := newInstanceManager(eng, nil, nil)
	v6set, err := newV6EngineSetForInstance(name, table)
	require.NoError(t, err)
	v := &vrfOSPF{
		name:      name,
		table:     table,
		base:      eng,
		instances: instMgr,
		v6set:     v6set,
	}
	t.Cleanup(v.shutdown)
	return v
}

// TestOSPFInstanceRedistributionIsolation validates per-VRF redistribution:
// InstanceRoutes: true, per-table Consumers, per-table Sources stamping
// Table: 254 vs Table: 1001 on both live SPF deltas and Replay, and clean
// unregister/detach on VRF retirement.
func TestOSPFInstanceRedistributionIsolation(t *testing.T) {
	decl, ok := configredist.LookupSource(Namespace)
	require.True(t, ok, "ospf source must be registered at init")
	assert.True(t, decl.InstanceRoutes, "ospf source must declare InstanceRoutes: true")

	bus := newPhase3EventBus()
	prevBus := getEventBus()
	setEventBus(bus)
	t.Cleanup(func() {
		if prevBus != nil {
			setEventBus(prevBus)
		} else {
			eventBusPtr.Store(nil)
		}
	})

	prevDefConsumer, hadDefConsumer := configredist.LookupConsumer(ni.DefaultTableID, ospfredistribute.ConsumerName)
	t.Cleanup(func() {
		if hadDefConsumer {
			configredist.ReregisterConsumer(ni.DefaultTableID, prevDefConsumer)
		} else if cur, found := configredist.LookupConsumer(ni.DefaultTableID, ospfredistribute.ConsumerName); found {
			configredist.UnregisterConsumer(ni.DefaultTableID, cur)
		}
	})

	var (
		batchMu sync.Mutex
		batches []redistevents.RouteChangeBatch
	)
	unsubBatches := bus.Subscribe(Namespace, redistevents.EventType, func(payload any) {
		b, ok := payload.(*redistevents.RouteChangeBatch)
		if !ok {
			return
		}
		batchMu.Lock()
		batches = append(batches, redistevents.RouteChangeBatch{
			Protocol: b.Protocol,
			AFI:      b.AFI,
			ReplayID: b.ReplayID,
			Entries:  append([]redistevents.RouteChangeEntry(nil), b.Entries...),
		})
		batchMu.Unlock()
	})
	defer unsubBatches()

	vDef := phase4BuildVRF(t, ni.DefaultName, ni.DefaultTableID, phase4RIDDef, [4]byte{})
	vRed := phase4BuildVRF(t, phase4VRFRed, phase4TableRed, phase4RIDRed, [4]byte{})

	vDef.startWiring(exportChainConfig{})
	vRed.startWiring(exportChainConfig{})

	// Each VRF registers its own isolated consumer under its routing table.
	cDef, ok := configredist.LookupConsumer(ni.DefaultTableID, ospfredistribute.ConsumerName)
	require.True(t, ok, "default table must have an ospf consumer")
	cRed, ok := configredist.LookupConsumer(phase4TableRed, ospfredistribute.ConsumerName)
	require.True(t, ok, "red table 1001 must have an ospf consumer")
	assert.NotSame(t, cDef, cRed, "default and red must register distinct consumers")

	// Inject a route via each consumer and verify external LSAs stay isolated
	// inside the respective VRF's LSDB.
	cDef.InjectRoute(context.Background(), family.IPv4Unicast, configredist.RouteEntry{
		Prefix:       "198.51.100.0/24",
		Source:       "static",
		SourceMetric: 10,
		Table:        ni.DefaultTableID,
	})
	cRed.InjectRoute(context.Background(), family.IPv4Unicast, configredist.RouteEntry{
		Prefix:       "203.0.113.0/24",
		Source:       "static",
		SourceMetric: 20,
		Table:        phase4TableRed,
	})
	defExt := vDef.base.lsdb.Snapshot().ASExternal
	redExt := vRed.base.lsdb.Snapshot().ASExternal
	require.Len(t, defExt, 1)
	require.Len(t, redExt, 1)
	assert.Equal(t, "198.51.100.0", defExt[0].LinkStateID)
	assert.Equal(t, "203.0.113.0", redExt[0].LinkStateID)

	// Trigger SPF in both VRFs and verify live producer deltas carry each VRF's table.
	phase4InstallPeerRoute(t, vDef.base.lsdb, ridOf(phase4RIDDef), ospftypes.RouterID{9, 9, 9, 1}, [4]byte{10, 10, 1, 0}, 10)
	vDef.base.spf.Run()
	phase4InstallPeerRoute(t, vRed.base.lsdb, ridOf(phase4RIDRed), ospftypes.RouterID{9, 9, 9, 2}, [4]byte{10, 20, 2, 0}, 15)
	vRed.base.spf.Run()

	batchMu.Lock()
	liveCount := len(batches)
	require.GreaterOrEqual(t, liveCount, 2)
	byTable := make(map[uint32][]netip.Prefix)
	for _, b := range batches {
		for _, e := range b.Entries {
			byTable[e.Table] = append(byTable[e.Table], e.Prefix)
		}
	}
	batchMu.Unlock()
	assert.Contains(t, byTable[ni.DefaultTableID], netip.MustParsePrefix(phase4PrefixDef))
	assert.NotContains(t, byTable[ni.DefaultTableID], netip.MustParsePrefix(phase4PrefixRed))
	assert.Contains(t, byTable[phase4TableRed], netip.MustParsePrefix(phase4PrefixRed))
	assert.NotContains(t, byTable[phase4TableRed], netip.MustParsePrefix(phase4PrefixDef))

	// ReplayRequest must re-emit each VRF's routes under its own table ID.
	_, err := redistevents.ReplayRequestEvent.Emit(bus, &redistevents.ReplayRequest{ReplayID: 77})
	require.NoError(t, err)
	batchMu.Lock()
	replayByTable := make(map[uint32][]netip.Prefix)
	for _, b := range batches[liveCount:] {
		assert.Equal(t, uint64(77), b.ReplayID)
		for _, e := range b.Entries {
			replayByTable[e.Table] = append(replayByTable[e.Table], e.Prefix)
		}
	}
	batchMu.Unlock()
	assert.Contains(t, replayByTable[ni.DefaultTableID], netip.MustParsePrefix(phase4PrefixDef))
	assert.Contains(t, replayByTable[phase4TableRed], netip.MustParsePrefix(phase4PrefixRed))

	// Retiring red unregisters red's consumer and replay handler without disturbing default.
	vRed.retire()
	_, foundRed := configredist.LookupConsumer(phase4TableRed, ospfredistribute.ConsumerName)
	assert.False(t, foundRed, "retiring red must unregister its table-1001 consumer")
	_, foundDef := configredist.LookupConsumer(ni.DefaultTableID, ospfredistribute.ConsumerName)
	assert.True(t, foundDef, "retiring red must leave default's table-254 consumer intact")

	batchMu.Lock()
	beforePostRetireReplay := len(batches)
	batchMu.Unlock()
	_, err = redistevents.ReplayRequestEvent.Emit(bus, &redistevents.ReplayRequest{ReplayID: 78})
	require.NoError(t, err)
	batchMu.Lock()
	for _, b := range batches[beforePostRetireReplay:] {
		for _, e := range b.Entries {
			assert.NotEqual(t, phase4TableRed, e.Table, "retired red source must not answer replay")
		}
	}
	batchMu.Unlock()
}

// TestOSPFInstanceCommandsAndShowRIB validates instance-scoped operational
// command dispatch across default and named VRFs, refusal for unconfigured
// instances, bare multi-instance `show rib ospf`, and instance-scoped
// `show network instance <name> rib ospf`.
func TestOSPFInstanceCommandsAndShowRIB(t *testing.T) {
	rt := newOSPFRuntimeWithOptions(nil, ospfRuntimeOptions{})
	vDef := phase4BuildVRF(t, ni.DefaultName, ni.DefaultTableID, phase4RIDDef, [4]byte{10, 10, 1, 0})
	vRed := phase4BuildVRF(t, phase4VRFRed, phase4TableRed, phase4RIDRed, [4]byte{10, 20, 2, 0})

	rt.mu.Lock()
	rt.instances[ni.DefaultName] = vDef
	rt.instances[phase4VRFRed] = vRed
	rt.mu.Unlock()

	// Instance-scoped show/clear commands reach their target VRF.
	status, rawDef, err := rt.executeCommand(sdk.CommandInstance{}, cmdShowProcess, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, rpc.StatusDone, status)
	defSummary, ok := rawDef.(processSummaryView)
	require.True(t, ok, "show ospf answer must be processSummaryView")
	assert.Equal(t, phase4RIDDef, defSummary.RouterID)

	status, rawExplicitDef, err := rt.executeCommand(sdk.CommandInstance{Name: ni.DefaultName, TableID: ni.DefaultTableID}, cmdShowProcess, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, rpc.StatusDone, status)
	explicitDefSummary, ok := rawExplicitDef.(processSummaryView)
	require.True(t, ok, "explicit default show ospf answer must be processSummaryView")
	assert.Equal(t, phase4RIDDef, explicitDefSummary.RouterID)

	status, rawRed, err := rt.executeCommand(sdk.CommandInstance{Name: phase4VRFRed, TableID: phase4TableRed}, cmdShowProcess, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, rpc.StatusDone, status)
	redSummary, ok := rawRed.(processSummaryView)
	require.True(t, ok, "red show ospf answer must be processSummaryView")
	assert.Equal(t, phase4RIDRed, redSummary.RouterID)

	// Other show/clear/request commands also dispatch cleanly to red's own engine.
	for _, cmd := range []string{cmdShowInstance, cmdShowSPF, cmdShowGracefulRestart, cmdClearCounters} {
		st, _, cmdErr := rt.executeCommand(sdk.CommandInstance{Name: phase4VRFRed, TableID: phase4TableRed}, cmd, nil, nil)
		require.NoErrorf(t, cmdErr, "command %q in red must succeed", cmd)
		assert.Equalf(t, rpc.StatusDone, st, "command %q in red status", cmd)
	}

	// Unconfigured named instance is refused, never answered from default.
	status, _, err = rt.executeCommand(sdk.CommandInstance{Name: phase4VRFBlue, TableID: 1002}, cmdShowProcess, nil, nil)
	assert.Equal(t, rpc.StatusError, status)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "OSPF is not configured in network instance blue")

	status, _, err = rt.executeCommand(sdk.CommandInstance{Name: phase4VRFBlue, TableID: 1002}, cmdShowRIBProvider, nil, nil)
	assert.Equal(t, rpc.StatusError, status)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "OSPF is not configured in network instance blue")

	// Bare `show rib ospf` returns routes from BOTH default and red, carrying
	// `table` ("default" / "red") and `attributes.table-id` (omitted / 1001).
	status, bareRIB, err := rt.executeCommand(sdk.CommandInstance{}, cmdShowRIBProvider, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, rpc.StatusDone, status)
	bareRows := marshalRIBRows(t, bareRIB)
	require.Len(t, bareRows, 2)

	byPrefix := make(map[string]map[string]any, len(bareRows))
	for _, row := range bareRows {
		pfx, pfxOK := row["prefix"].(string)
		require.True(t, pfxOK, "route row prefix must be a string")
		byPrefix[pfx] = row
	}
	defRow := byPrefix[phase4PrefixDef]
	require.NotNil(t, defRow)
	assert.Equal(t, ni.DefaultName, defRow["table"])
	_, defHasTableID := ospfRibTestAttributes(t, defRow)["table-id"]
	assert.False(t, defHasTableID, "default-instance row must omit attributes.table-id")

	redRow := byPrefix[phase4PrefixRed]
	require.NotNil(t, redRow)
	assert.Equal(t, phase4VRFRed, redRow["table"])
	assert.Equal(t, float64(phase4TableRed), ospfRibTestAttributes(t, redRow)["table-id"])

	// `show network instance red rib ospf` returns red's route alone.
	status, redRIB, err := rt.executeCommand(sdk.CommandInstance{Name: phase4VRFRed, TableID: phase4TableRed}, cmdShowRIBProvider, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, rpc.StatusDone, status)
	redOnly := marshalRIBRows(t, redRIB)
	require.Len(t, redOnly, 1)
	assert.Equal(t, phase4PrefixRed, redOnly[0]["prefix"])
	assert.Equal(t, phase4VRFRed, redOnly[0]["table"])
	assert.Equal(t, float64(phase4TableRed), ospfRibTestAttributes(t, redOnly[0])["table-id"])

	// `show network instance default rib ospf` returns default's route alone.
	status, defRIB, err := rt.executeCommand(sdk.CommandInstance{Name: ni.DefaultName, TableID: ni.DefaultTableID}, cmdShowRIBProvider, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, rpc.StatusDone, status)
	defOnly := marshalRIBRows(t, defRIB)
	require.Len(t, defOnly, 1)
	assert.Equal(t, phase4PrefixDef, defOnly[0]["prefix"])
	assert.Equal(t, ni.DefaultName, defOnly[0]["table"])

	// When only named instances are configured, bare `show ospf` refuses while
	// bare `show rib ospf` still surfaces named-instance routes.
	rt.mu.Lock()
	delete(rt.instances, ni.DefaultName)
	rt.mu.Unlock()
	status, _, err = rt.executeCommand(sdk.CommandInstance{}, cmdShowProcess, nil, nil)
	assert.Equal(t, rpc.StatusError, status)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "OSPF is not configured in the default network instance")

	status, redOnlyBare, err := rt.executeCommand(sdk.CommandInstance{}, cmdShowRIBProvider, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, rpc.StatusDone, status)
	require.Len(t, marshalRIBRows(t, redOnlyBare), 1)
}

func marshalRIBRows(t *testing.T, answer any) []map[string]any {
	t.Helper()
	raw, err := json.Marshal(answer)
	require.NoError(t, err)
	var doc map[string]any
	require.NoError(t, json.Unmarshal(raw, &doc))
	return ospfRibTestRows(t, doc)
}

// TestOSPFInstanceMetricsLabel verifies that OSPF metrics stamp
// network_instance="default" vs network_instance="red" across engine,
// transports, LSDB, SPF, redistribution consumer, and multi-instance gauges,
// and that retiring a named VRF deletes its gauge cells without disturbing
// default's gauges.
func TestOSPFInstanceMetricsLabel(t *testing.T) {
	reg := newPhase4DeletingRegistry()
	prevReg := getMetricsRegistry()
	setMetricsRegistry(reg)
	t.Cleanup(func() {
		if prevReg != nil {
			setMetricsRegistry(prevReg)
		} else {
			metricsPtr.Store(nil)
		}
	})

	trDef := transport.New(&fakeBackend{})
	trDef.SetMetrics(reg)
	engDef, err := newEngineForInstance(trDef, v4Codec{}, afIPv4Unicast, ni.DefaultName, ni.DefaultTableID)
	require.NoError(t, err)
	engDef.initSPFWithLocRIB(nil)
	engDef.setMetrics(reg)
	engDef.setBFDMetrics(reg)
	mInst := reg.GaugeVec("ze_ospf_instances", "OSPFv2 instances", []string{labelNetworkInstance})
	instDef := newInstanceManager(engDef, nil, mInst)
	v6Def, err := newV6EngineSetForInstance(ni.DefaultName, ni.DefaultTableID)
	require.NoError(t, err)
	vDef := &vrfOSPF{name: ni.DefaultName, table: ni.DefaultTableID, base: engDef, instances: instDef, v6set: v6Def}
	t.Cleanup(vDef.shutdown)

	trRed := transport.New(&fakeBackend{})
	trRed.SetMetrics(reg)
	engRed, err := newEngineForInstance(trRed, v4Codec{}, afIPv4Unicast, phase4VRFRed, phase4TableRed)
	require.NoError(t, err)
	engRed.initSPFWithLocRIB(nil)
	engRed.setMetrics(reg)
	engRed.setBFDMetrics(reg)
	instRed := newInstanceManager(engRed, nil, mInst)
	v6Red, err := newV6EngineSetForInstance(phase4VRFRed, phase4TableRed)
	require.NoError(t, err)
	vRed := &vrfOSPF{name: phase4VRFRed, table: phase4TableRed, base: engRed, instances: instRed, v6set: v6Red}
	t.Cleanup(vRed.shutdown)

	// Drive observations on both instances.
	defCfg := phase4EngineConfig(phase4RIDDef)
	redCfg := phase4EngineConfig(phase4RIDRed)
	engDef.mu.Lock()
	engDef.cfg = defCfg
	engDef.mu.Unlock()
	engDef.configureSPF(defCfg)
	engRed.mu.Lock()
	engRed.cfg = redCfg
	engRed.mu.Unlock()
	engRed.configureSPF(redCfg)

	instDef.mInstances.With(ni.DefaultName).Set(1)
	instRed.mInstances.With(phase4VRFRed).Set(1)
	phase4InstallPeerRoute(t, engDef.lsdb, ridOf(phase4RIDDef), ospftypes.RouterID{9, 9, 9, 1}, [4]byte{10, 10, 1, 0}, 10)
	engDef.spf.Run()
	phase4InstallPeerRoute(t, engRed.lsdb, ridOf(phase4RIDRed), ospftypes.RouterID{9, 9, 9, 2}, [4]byte{10, 20, 2, 0}, 10)
	engRed.spf.Run()
	engDef.refreshExternalMetrics(engDef.lsdb, ridOf(phase4RIDDef))
	engRed.refreshExternalMetrics(engRed.lsdb, ridOf(phase4RIDRed))

	// Exercise OSPFv3 transport and redistribution consumer metrics with instance labels.
	trV6Red := ospfv3transport.New(&fakeV6Backend{})
	trV6Red.SetNetworkInstance(phase4VRFRed)
	trV6Red.SetMetrics(reg)
	trV6Red.RecordDrop("eth1", "test-drop")
	assert.Equal(t, float64(1), reg.counterVal("ze_ospf_packets_dropped_total", "eth1", "test-drop", phase4VRFRed))

	consRed := ospfredistribute.NewConsumer(engRed)
	consRed.SetNetworkInstance(phase4VRFRed)
	consRed.SetMetrics(reg)
	consRed.InjectRoute(context.Background(), family.IPv4Unicast, configredist.RouteEntry{
		Prefix: "198.51.100.0/24",
		Source: "static",
		Table:  phase4TableRed,
	})
	assert.Equal(t, float64(1), reg.counterVal("ze_ospf_redist_injected_total", "static", phase4VRFRed))

	// Both default and red gauges are present under their own network_instance labels.
	v, ok := reg.hasGauge("ze_ospf_lsdb_lsas", phase4Area0, "router", ni.DefaultName)
	assert.True(t, ok)
	assert.Equal(t, float64(2), v)
	v, ok = reg.hasGauge("ze_ospf_lsdb_lsas", phase4Area0, "router", phase4VRFRed)
	assert.True(t, ok)
	assert.Equal(t, float64(2), v)
	v, ok = reg.hasGauge("ze_ospf_routes_installed", "intra-area", "ipv4-unicast", phase4VRFRed)
	assert.True(t, ok)
	assert.Equal(t, float64(1), v)
	_, ok = reg.hasGauge("ze_ospf_abr", phase4VRFRed)
	assert.True(t, ok)
	_, ok = reg.hasGauge("ze_ospf_asbr", phase4VRFRed)
	assert.True(t, ok)
	_, ok = reg.hasGauge("ze_ospf_instances", phase4VRFRed)
	assert.True(t, ok)

	// Retiring red removes all red gauge cells while keeping default intact.
	vRed.retire()
	assert.Empty(t, reg.remainingForInstance(phase4VRFRed), "retiring red must delete all red gauge cells")
	assert.True(t, reg.wasDeleted("ze_ospf_instances", phase4VRFRed))
	assert.True(t, reg.wasDeleted("ze_ospf_lsdb_lsas", phase4Area0, "router", phase4VRFRed))
	assert.True(t, reg.wasDeleted("ze_ospf_routes_installed", "intra-area", "ipv4-unicast", phase4VRFRed))
	assert.True(t, reg.wasDeleted("ze_ospf_abr", phase4VRFRed))
	assert.True(t, reg.wasDeleted("ze_ospf_asbr", phase4VRFRed))

	v, ok = reg.hasGauge("ze_ospf_lsdb_lsas", phase4Area0, "router", ni.DefaultName)
	assert.True(t, ok, "retiring red must preserve default LSDB gauges")
	assert.Equal(t, float64(2), v)
	v, ok = reg.hasGauge("ze_ospf_instances", ni.DefaultName)
	assert.True(t, ok, "retiring red must preserve default instance gauge")
	assert.Equal(t, float64(1), v)
}

// TestOSPFInstanceAppliesAfterInterfaces verifies both plugin startup ordering
// (`interface` tier precedes `ospf`, `RoutingDistance.Key == "ospf"`) and
// runtime resilience when a named VRF device appears after activation:
// vrffollow reopens red's transports once the VRF device exists without
// disturbing the default instance.
func TestOSPFInstanceAppliesAfterInterfaces(t *testing.T) {
	ospfReg := registry.Lookup(Namespace)
	require.NotNil(t, ospfReg)
	assert.Contains(t, ospfReg.Dependencies, "interface")
	assert.Equal(t, Namespace, ospfReg.RoutingDistance.Key)

	cfg := map[string]any{
		ni.ConfigRoot: map[string]any{
			ni.InstanceListKey: map[string]any{
				phase4VRFRed: map[string]any{
					"table":   "1001",
					Namespace: map[string]any{"router-id": phase4RIDRed},
				},
			},
		},
	}
	resolved, err := registry.ResolveDependencies([]string{instancePlugin}, nil, config.ConfigNeedHolds(cfg))
	require.NoError(t, err)
	tiers, err := registry.TopologicalTiers(resolved, nil)
	require.NoError(t, err)
	tierOf := make(map[string]int)
	for idx, tier := range tiers {
		for _, name := range tier {
			tierOf[name] = idx
		}
	}
	assert.Less(t, tierOf["interface"], tierOf[Namespace], "interface plugin must start in an earlier tier than ospf")

	// Simulate a named VRF whose kernel VRF device does not exist yet at
	// activation, then appears once interface/network-instance finishes creating it.
	var (
		linksMu sync.Mutex
		links   = map[string]int{} // red absent initially
	)
	rt := newOSPFRuntimeWithOptions(nil, ospfRuntimeOptions{
		vrfLinks: func() (map[string]int, error) {
			linksMu.Lock()
			defer linksMu.Unlock()
			return maps.Clone(links), nil
		},
		vrfClock: clock.RealClock{},
	})
	t.Cleanup(rt.stopFollower)

	redBe := &controllableV4Backend{}
	redEng, err := newEngineForInstance(transport.New(redBe), v4Codec{}, afIPv4Unicast, phase4VRFRed, phase4TableRed)
	require.NoError(t, err)
	redEng.transport.EnableInterface("eth1", 0)
	require.NoError(t, redEng.transport.HandleLinkUp("eth1"))
	require.Equal(t, 1, redEng.transport.OpenInterfaceCount())

	vRed := &vrfOSPF{
		name:      phase4VRFRed,
		table:     phase4TableRed,
		base:      redEng,
		instances: newInstanceManager(redEng, nil, nil),
		v6set:     newV6EngineSet(),
	}
	t.Cleanup(vRed.shutdown)

	vRed.attachFollower(rt.registerFollow(vRed))
	rt.triggerFollowLook()
	require.Eventually(t, func() bool {
		return redEng.transport.OpenInterfaceCount() == 0
	}, 2*time.Second, 10*time.Millisecond, "red transport must close while VRF device is absent")

	// Once the interface plugin creates the VRF master device, vrffollow reopens red's socket.
	linksMu.Lock()
	links[phase4VRFRed] = 42
	linksMu.Unlock()
	rt.triggerFollowLook()

	require.Eventually(t, func() bool {
		return redEng.transport.OpenInterfaceCount() == 1
	}, 2*time.Second, 10*time.Millisecond, "red transport must reopen once VRF device appears")
}

// TestOSPFInstanceDoctorChecks verifies that OSPF config-sanity, GR NVS, and
// runtime interface-address doctor checks inspect named instances under
// `network/instance/*/ospf` with instance-scoped paths/fixes while leaving
// default-instance paths verbatim.
func TestOSPFInstanceDoctorChecks(t *testing.T) {
	// Build a config tree holding both default OSPF (unbound area) and named
	// instance `red` OSPF (missing router-id + unbound area + GR restarter).
	tree := config.NewTree()
	defOSPF := tree.GetOrCreateContainer(Namespace)
	defOSPF.Set("router-id", phase4RIDDef)
	defAreas := defOSPF.GetOrCreateContainer("areas")
	defAreas.AddListEntry("area", phase4Area0, config.NewTree())
	defIfaces := defOSPF.GetOrCreateContainer("interfaces")
	defEth := config.NewTree()
	defEth.Set("area", "0.0.0.9")
	defIfaces.AddListEntry("interface", "eth0", defEth)

	redInst := config.NewTree()
	redInst.Set("table", "1001")
	redOSPF := redInst.GetOrCreateContainer(Namespace)
	redAreas := redOSPF.GetOrCreateContainer("areas")
	redAreas.AddListEntry("area", phase4Area0, config.NewTree())
	redIfaces := redOSPF.GetOrCreateContainer("interfaces")
	redEth := config.NewTree()
	redEth.Set("area", "0.0.0.8")
	redIfaces.AddListEntry("interface", "eth1", redEth)
	redGR := redOSPF.GetOrCreateContainer("graceful-restart")
	redGR.GetOrCreateContainer("restarter").Set("support", "planned")
	tree.GetOrCreateContainer(ni.ConfigRoot).AddListEntry(ni.InstanceListKey, phase4VRFRed, redInst)

	// Make router-id derivation find no IPv4 interface so red emits router-id-missing.
	diags := checkOSPFConfigSanity(diagnostic.DoctorCheckContext{Tree: tree})
	var (
		foundDefUnbound bool
		foundRedUnbound bool
		foundRedNoRID   bool
	)
	for _, d := range diags {
		if d.Code == codeOSPFInterfaceAreaUnbound && strings.Contains(d.Message, "eth0") && !strings.Contains(d.Message, "network instance") {
			foundDefUnbound = true
		}
		if d.Code == codeOSPFInterfaceAreaUnbound && strings.Contains(d.Message, "eth1") && strings.Contains(d.Message, "network instance red") {
			foundRedUnbound = true
			assert.Contains(t, d.Fix, "set network instance red ospf")
		}
		if d.Code == codeOSPFRouterIDMissing && strings.Contains(d.Message, "network instance red") {
			foundRedNoRID = true
			assert.Contains(t, d.Fix, "set network instance red ospf router-id")
		}
	}
	assert.True(t, foundDefUnbound, "default-instance unbound-area finding must keep bare ospf wording: %+v", diags)
	assert.True(t, foundRedUnbound, "named-instance unbound-area finding must carry network instance red path: %+v", diags)
	assert.True(t, foundRedNoRID, "named-instance missing router-id finding must carry network instance red path: %+v", diags)

	// Per-VRF GR state checks isolate default vs red vs red2 keys.
	defKey := (&engine{}).grFactKey()
	redKey := (&engine{networkInstance: phase4VRFRed}).grFactKey()
	red2Key := (&engine{networkInstance: "red2"}).grFactKey()
	store := phase4StateStore{
		keys: map[string][]byte{
			defKey:  []byte(`{"version":1}`),
			redKey:  []byte(`{corrupt`),
			red2Key: []byte(`{"version":1}`),
		},
	}
	assert.NoError(t, checkGRStateForInstance(store, ""), "corrupt red key must not fail default GR check")
	assert.NoError(t, checkGRStateForInstance(store, "red2"), "corrupt red key must not fail red2 GR check")
	assert.Error(t, checkGRStateForInstance(store, phase4VRFRed), "corrupt red key must fail red GR check")

	grDiags := checkOSPFGracefulRestartNVS(diagnostic.DoctorCheckContext{Tree: tree})
	require.Len(t, grDiags, 1)
	assert.Equal(t, codeOSPFGracefulRestartNVS, grDiags[0].Code)
	assert.Contains(t, grDiags[0].Message, "network instance red")
	assert.Contains(t, grDiags[0].Fix, "ze show network instance red ospf graceful-restart")

	// Runtime interface-address doctor finding names the instance for named VRFs.
	installPrefixOriginationBackend(t)
	backend, ok := ifcomp.GetBackend().(*prefixOriginationBackend)
	require.True(t, ok, "prefix origination backend must be active")
	backend.mu.Lock()
	backend.failName = "eth1"
	backend.mu.Unlock()

	rt := newOSPFRuntimeWithOptions(nil, ospfRuntimeOptions{})
	vRed := phase4BuildVRF(t, phase4VRFRed, phase4TableRed, phase4RIDRed, [4]byte{})
	vRed.base.mu.Lock()
	vRed.base.running["eth1"] = interfaceConfig{Name: "eth1", AreaID: ospftypes.BackboneArea}
	vRed.base.mu.Unlock()
	rt.mu.Lock()
	rt.instances[phase4VRFRed] = vRed
	rt.mu.Unlock()

	findings := rt.interfaceAddressDoctorFindings()
	require.Len(t, findings, 1)
	assert.Equal(t, codeOSPFInterfaceAddressesUnavailable, findings[0].Code)
	assert.Contains(t, findings[0].Message, "network instance red")
	assert.Contains(t, findings[0].Message, "eth1")
}

type phase4StateStore struct {
	keys map[string][]byte
}

func (s phase4StateStore) ReadKey(k string) ([]byte, error) {
	v, ok := s.keys[k]
	if !ok {
		return nil, errors.New("absent")
	}
	return v, nil
}

func (s phase4StateStore) ListKeys(prefix string) ([]string, error) {
	var out []string
	for k := range s.keys {
		if strings.HasPrefix(k, prefix) {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out, nil
}
