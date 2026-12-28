// Design: docs/architecture/core-design.md -- kernel redistribute tests

package kernel

import (
	"net/netip"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/redistribute"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/routewatch"
	"github.com/ze-software/ze/internal/core/rtproto"
	kernelevents "github.com/ze-software/ze/internal/plugins/kernel/events"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

type capturedBatch struct {
	Protocol redistevents.ProtocolID
	AFI      uint16
	SAFI     uint8
	Entries  []redistevents.RouteChangeEntry
}

type mockBus struct {
	mu      sync.Mutex
	subs    map[string][]func(any)
	batches []capturedBatch
}

func newMockBus() *mockBus {
	return &mockBus{subs: make(map[string][]func(any))}
}

func (m *mockBus) Emit(namespace, eventType string, payload any) (int, error) {
	m.mu.Lock()
	key := namespace + ":" + eventType
	handlers := append([]func(any){}, m.subs[key]...)
	m.mu.Unlock()
	for _, h := range handlers {
		h(payload)
	}
	return len(handlers), nil
}

func (m *mockBus) Subscribe(namespace, eventType string, handler func(payload any)) func() {
	m.mu.Lock()
	key := namespace + ":" + eventType
	m.subs[key] = append(m.subs[key], handler)
	m.mu.Unlock()
	return func() {}
}

func newCapturingBus() (*mockBus, func()) {
	bus := newMockBus()
	unsub := kernelevents.RouteChange.Subscribe(bus, func(b *redistevents.RouteChangeBatch) {
		batch := capturedBatch{
			Protocol: b.Protocol,
			AFI:      b.AFI,
			SAFI:     b.SAFI,
		}
		batch.Entries = append(batch.Entries, b.Entries...)
		bus.mu.Lock()
		bus.batches = append(bus.batches, batch)
		bus.mu.Unlock()
	})
	return bus, unsub
}

func TestKernelSourceRegistration(t *testing.T) {
	registerKernelSources()
	src, ok := redistribute.LookupSource("kernel")
	require.True(t, ok)
	assert.Equal(t, "kernel", src.Name)
	assert.Equal(t, "kernel", src.Protocol)
}

func TestKernelRouteAdd(t *testing.T) {
	bus, unsub := newCapturingBus()
	defer unsub()

	obs := newRouteObserver(bus)

	obs.handleRouteEvent(routewatch.RouteEvent{
		Prefix:   netip.MustParsePrefix("10.0.0.0/24"),
		NextHop:  netip.MustParseAddr("192.168.1.1"),
		Protocol: 16,
		TableID:  networkinstance.DefaultTableID,
		Metric:   100,
		Action:   routewatch.ActionAdd,
	})

	require.Len(t, bus.batches, 1)
	b := bus.batches[0]
	assert.Equal(t, kernelevents.ProtocolID, b.Protocol)
	require.Len(t, b.Entries, 1)
	assert.Equal(t, redistevents.ActionAdd, b.Entries[0].Action)
	assert.Equal(t, netip.MustParsePrefix("10.0.0.0/24"), b.Entries[0].Prefix)
	assert.Equal(t, netip.MustParseAddr("192.168.1.1"), b.Entries[0].NextHop)
	assert.Equal(t, uint32(100), b.Entries[0].Metric)
}

// TestKernelRouteFilterDemotedRouter has the kernel write its own copy of a default route that
// Ze learned from a router, and list it.
//
// VALIDATES: the copy is not imported, and the same route at the metric of the kernel is.
// PREVENTS: a second IPv6 default route in the RIB, which a redistribution would announce.
//
// MUTATION: remove the IsDemotedRA test of importable, and it is red.
func TestKernelRouteFilterDemotedRouter(t *testing.T) {
	bus, unsub := newCapturingBus()
	defer unsub()
	obs := newRouteObserver(bus)
	route := routewatch.RouteEvent{
		Prefix:   netip.MustParsePrefix("::/0"),
		NextHop:  netip.MustParseAddr("fe80::1"),
		Protocol: int(rtproto.RA),
		TableID:  networkinstance.DefaultTableID,
		Metric:   rtproto.DemotedRAMetric,
		Action:   routewatch.ActionAdd,
	}
	obs.handleRouteEvent(route)
	obs.listRoute(route)
	assert.Empty(t, bus.batches)
	assert.Empty(t, obs.routes[tablePrefix{table: route.TableID, prefix: route.Prefix}])

	route.Metric = 1024
	obs.handleRouteEvent(route)
	assert.Len(t, bus.batches, 1)
}

func TestKernelRouteDelete(t *testing.T) {
	bus, unsub := newCapturingBus()
	defer unsub()

	obs := newRouteObserver(bus)

	obs.handleRouteEvent(routewatch.RouteEvent{
		Prefix:   netip.MustParsePrefix("10.0.0.0/24"),
		NextHop:  netip.MustParseAddr("192.168.1.1"),
		Protocol: 16,
		TableID:  networkinstance.DefaultTableID,
		Action:   routewatch.ActionAdd,
	})

	obs.handleRouteEvent(routewatch.RouteEvent{
		Prefix:   netip.MustParsePrefix("10.0.0.0/24"),
		Protocol: 16,
		TableID:  networkinstance.DefaultTableID,
		Action:   routewatch.ActionRemove,
	})

	require.Len(t, bus.batches, 2)
	assert.Equal(t, redistevents.ActionRemove, bus.batches[1].Entries[0].Action)
}

func TestKernelRouteFilterKernel(t *testing.T) {
	bus, unsub := newCapturingBus()
	defer unsub()

	obs := newRouteObserver(bus)

	obs.handleRouteEvent(routewatch.RouteEvent{
		Prefix:   netip.MustParsePrefix("10.0.0.0/24"),
		Protocol: rtprotKernel,
		TableID:  networkinstance.DefaultTableID,
		Action:   routewatch.ActionAdd,
	})

	assert.Empty(t, bus.batches)
}

func TestKernelRouteFilterRedirect(t *testing.T) {
	bus, unsub := newCapturingBus()
	defer unsub()

	obs := newRouteObserver(bus)

	obs.handleRouteEvent(routewatch.RouteEvent{
		Prefix:   netip.MustParsePrefix("10.0.0.0/24"),
		Protocol: rtprotRedirect,
		TableID:  networkinstance.DefaultTableID,
		Action:   routewatch.ActionAdd,
	})

	assert.Empty(t, bus.batches)
}

func TestKernelRouteFilterZeOwned(t *testing.T) {
	bus, unsub := newCapturingBus()
	defer unsub()
	obs := newRouteObserver(bus)
	external := routewatch.RouteEvent{
		Prefix:   netip.MustParsePrefix("10.0.0.0/24"),
		Protocol: 16,
		TableID:  networkinstance.DefaultTableID,
		Action:   routewatch.ActionAdd,
	}
	obs.handleRouteEvent(external)

	for _, protocol := range []int{rtproto.FIBKernel, rtproto.Static, rtproto.PolicyRoute} {
		owned := external
		owned.Protocol = protocol
		obs.handleRouteEvent(owned)
		owned.Action = routewatch.ActionRemove
		obs.handleRouteEvent(owned)
	}
	require.Len(t, bus.batches, 1, "Ze events must not enter external candidates")

	// A Ze deletion at the same prefix must not retire the external candidate.
	obs.withdrawAll()
	require.Len(t, bus.batches, 2)
	require.Equal(t, redistevents.ActionRemove, bus.batches[1].Entries[0].Action)
	require.Equal(t, external.Prefix, bus.batches[1].Entries[0].Prefix)
}

func TestKernelRouteSnapshot(t *testing.T) {
	bus, unsub := newCapturingBus()
	defer unsub()

	obs := newRouteObserver(bus)

	prefixes := []string{"10.0.0.0/24", "172.16.0.0/16", "192.168.1.0/24"}
	for _, p := range prefixes {
		obs.handleRouteEvent(routewatch.RouteEvent{
			Prefix:   netip.MustParsePrefix(p),
			Protocol: 16,
			TableID:  networkinstance.DefaultTableID,
			Action:   routewatch.ActionAdd,
		})
	}

	require.Len(t, bus.batches, 3)
	for i, b := range bus.batches {
		assert.Equal(t, redistevents.ActionAdd, b.Entries[0].Action)
		assert.Equal(t, netip.MustParsePrefix(prefixes[i]), b.Entries[0].Prefix)
	}

	obs.mu.Lock()
	assert.Len(t, obs.announced, 3)
	obs.mu.Unlock()
}

func TestKernelShutdownWithdraw(t *testing.T) {
	bus, unsub := newCapturingBus()
	defer unsub()

	obs := newRouteObserver(bus)

	obs.handleRouteEvent(routewatch.RouteEvent{
		Prefix:   netip.MustParsePrefix("10.0.0.0/24"),
		Protocol: 16,
		TableID:  networkinstance.DefaultTableID,
		Action:   routewatch.ActionAdd,
	})
	obs.handleRouteEvent(routewatch.RouteEvent{
		Prefix:   netip.MustParsePrefix("172.16.0.0/16"),
		Protocol: 3,
		TableID:  networkinstance.DefaultTableID,
		Action:   routewatch.ActionAdd,
	})

	require.Len(t, bus.batches, 2)

	obs.withdrawAll()

	withdrawCount := 0
	for _, b := range bus.batches {
		if b.Entries[0].Action == redistevents.ActionRemove {
			withdrawCount++
		}
	}
	assert.Equal(t, 2, withdrawCount)

	obs.mu.Lock()
	assert.Empty(t, obs.announced)
	obs.mu.Unlock()
}

// VALIDATES: spec-vrf-6-redistribution AC-5 -- kernel registers InstanceRoutes: true
// and ConfigReads=[network], parses configured instance tables, tracks (TableID, Prefix)
// independently across main (254) and instance (1001), ignores unowned tables (1050),
// preserves explicit Table on add/replay/remove, and withdraws instance routes when
// the instance is removed on live config reload.
func TestKernelImporterNamesInstanceTable(t *testing.T) {
	registerKernelSources()
	src, ok := redistribute.LookupSource(pluginName)
	require.True(t, ok)
	assert.True(t, src.InstanceRoutes, "kernel source must declare InstanceRoutes: true")

	reg := registry.Lookup(pluginName)
	require.NotNil(t, reg)
	assert.Contains(t, reg.ConfigReads, networkinstance.ConfigRoot)

	tables, present, err := parseKernelTables([]sdk.ConfigSection{
		{Root: pluginName, Data: `{"kernel":{}}`},
		{Root: networkinstance.ConfigRoot, Data: `{"network":{"instance":{"red":{"table":"1001"}}}}`},
	})
	require.NoError(t, err)
	require.True(t, present)
	assert.Equal(t, []uint32{networkinstance.DefaultTableID, 1001}, tables)

	bus, unsub := newCapturingBus()
	defer unsub()
	obs := newRouteObserver(bus)
	require.NoError(t, obs.applyConfiguredTables(tables))

	prefix := netip.MustParsePrefix("10.7.0.0/16")
	mainNH := netip.MustParseAddr("192.0.2.1")
	redNH := netip.MustParseAddr("198.51.100.1")

	obs.handleRouteEvent(routewatch.RouteEvent{
		Prefix:   prefix,
		NextHop:  redNH,
		Protocol: 16,
		TableID:  1001,
		Metric:   10,
		Action:   routewatch.ActionAdd,
	})
	obs.handleRouteEvent(routewatch.RouteEvent{
		Prefix:   prefix,
		NextHop:  mainNH,
		Protocol: 16,
		TableID:  networkinstance.DefaultTableID,
		Metric:   20,
		Action:   routewatch.ActionAdd,
	})
	// Unowned table 1050 must be ignored.
	obs.handleRouteEvent(routewatch.RouteEvent{
		Prefix:   netip.MustParsePrefix("10.8.0.0/16"),
		NextHop:  netip.MustParseAddr("203.0.113.1"),
		Protocol: 16,
		TableID:  1050,
		Action:   routewatch.ActionAdd,
	})

	require.Len(t, bus.batches, 2)
	assert.Equal(t, uint32(1001), bus.batches[0].Entries[0].Table)
	assert.Equal(t, redNH, bus.batches[0].Entries[0].NextHop)
	assert.Equal(t, networkinstance.DefaultTableID, bus.batches[1].Entries[0].Table)
	assert.Equal(t, mainNH, bus.batches[1].Entries[0].NextHop)

	// Replay emits both tables explicitly.
	obs.reemitAll(42)
	require.Len(t, bus.batches, 4)
	replayedTables := map[uint32]netip.Addr{}
	for _, b := range bus.batches[2:4] {
		replayedTables[b.Entries[0].Table] = b.Entries[0].NextHop
	}
	assert.Equal(t, map[uint32]netip.Addr{
		1001:                           redNH,
		networkinstance.DefaultTableID: mainNH,
	}, replayedTables)

	// Removing from 1001 withdraws only 1001, leaving 254 intact.
	obs.handleRouteEvent(routewatch.RouteEvent{
		Prefix:   prefix,
		NextHop:  redNH,
		Protocol: 16,
		TableID:  1001,
		Metric:   10,
		Action:   routewatch.ActionRemove,
	})
	require.Len(t, bus.batches, 5)
	assert.Equal(t, redistevents.ActionRemove, bus.batches[4].Entries[0].Action)
	assert.Equal(t, uint32(1001), bus.batches[4].Entries[0].Table)

	// Re-add another prefix in 1001, then remove table 1001 via live config reload.
	otherPrefix := netip.MustParsePrefix("10.9.0.0/16")
	obs.handleRouteEvent(routewatch.RouteEvent{
		Prefix:   otherPrefix,
		NextHop:  redNH,
		Protocol: 16,
		TableID:  1001,
		Action:   routewatch.ActionAdd,
	})
	require.Len(t, bus.batches, 6)
	require.NoError(t, obs.applyConfiguredTables([]uint32{networkinstance.DefaultTableID}))
	require.Len(t, bus.batches, 7)
	assert.Equal(t, redistevents.ActionRemove, bus.batches[6].Entries[0].Action)
	assert.Equal(t, uint32(1001), bus.batches[6].Entries[0].Table)
	assert.Equal(t, otherPrefix, bus.batches[6].Entries[0].Prefix)

	// Main-table route survives throughout until final stop.
	obs.withdrawAll()
	require.Len(t, bus.batches, 8)
	assert.Equal(t, redistevents.ActionRemove, bus.batches[7].Entries[0].Action)
	assert.Equal(t, networkinstance.DefaultTableID, bus.batches[7].Entries[0].Table)
	assert.Equal(t, prefix, bus.batches[7].Entries[0].Prefix)
}

// Verify mockBus implements ze.EventBus.
var _ ze.EventBus = (*mockBus)(nil)
