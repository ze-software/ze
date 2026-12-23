// Design: docs/architecture/rib/unified-locrib.md -- a received label's path from an UPDATE to the FIB's entry
// Related: rib_bestchange.go -- mirrorToLocRIB, which keeps the received labels
// Related: ../../../sysrib/ldp_binding.go -- imposedLabels, which drops Implicit NULL
package rib

import (
	"context"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginmanager "github.com/ze-software/ze/internal/component/plugin/manager"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/distance"
	"github.com/ze-software/ze/internal/core/rib/igpcost"
	"github.com/ze-software/ze/internal/core/rib/locrib"
)

// systemRIBWait bounds the startup, each wait for a publication and the joined
// stop, one at a time. It never bounds the life of the running system RIB.
const systemRIBWait = 20 * time.Second

// fibInput holds what the running system RIB sends the FIB writers.
type fibInput struct {
	mu      sync.Mutex
	entries []sysribevents.BestChangeEntry
}

// newest answers the last entry sent for prefix.
func (f *fibInput) newest(prefix netip.Prefix) (sysribevents.BestChangeEntry, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range slices.Backward(f.entries) {
		if f.entries[i].Prefix == prefix {
			return f.entries[i], true
		}
	}
	return sysribevents.BestChangeEntry{}, false
}

// startSystemRIB starts the registered system RIB through the real plugin
// server. It reads the daemon's own Loc-RIB, locrib.Default, and the answer
// collects the (system-rib, best-change) event a FIB writer subscribes to.
func startSystemRIB(t *testing.T) *fibInput {
	t.Helper()
	// The server and its plugins live as long as this context, so it carries no
	// deadline: a deadline would end them between two subtests.
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)

	const root = "rib"
	tree := map[string]any{root: map[string]any{}}
	needs := zeconfig.ConfigNeedHolds(tree)
	names, err := registry.ResolveDependencies([]string{root}, nil, needs)
	require.NoError(t, err)
	plugins := make([]plugin.PluginConfig, len(names))
	for i, name := range names {
		plugins[i] = plugin.PluginConfig{Name: name, Internal: true}
	}
	host, err := pluginserver.NewServer(&pluginserver.ServerConfig{Plugins: plugins, ConfigNeedHolds: needs}, plugin.NewCoordinator(tree))
	require.NoError(t, err)
	manager := pluginmanager.NewManager()
	previousBus := registry.GetEventBus()
	registry.SetEventBus(host)

	input := &fibInput{}
	unsubscribe := sysribevents.BestChange.Subscribe(host, func(batch *sysribevents.BestChangeBatch) {
		input.mu.Lock()
		defer input.mu.Unlock()
		for i := range batch.Changes {
			entry := batch.Changes[i]
			entry.Labels = slices.Clone(entry.Labels)
			input.entries = append(input.entries, entry)
		}
	})
	t.Cleanup(func() {
		defer distance.Set(nil)
		defer registry.SetEventBus(previousBus)
		defer unsubscribe()
		joined, stop := context.WithTimeout(context.WithoutCancel(ctx), systemRIBWait)
		defer stop()
		host.Stop()
		assert.NoError(t, manager.StopAll(joined))
		assert.NoError(t, host.Wait(joined))
	})
	require.NoError(t, manager.StartAll(ctx, host, nil))
	host.SetProcessSpawner(manager)
	require.NoError(t, host.StartWithContext(ctx))
	started, stopWaiting := context.WithTimeout(ctx, systemRIBWait)
	defer stopWaiting()
	require.NoError(t, host.WaitForStartupComplete(started))
	return input
}

// VALIDATES: a labeled unicast UPDATE whose label is Implicit NULL (3) reaches
// the FIB's entry with no label, over the next hop the UPDATE names, for IPv4
// and IPv6, while the Loc-RIB keeps the received label. An ordinary label and
// Explicit NULL reach the entry as received.
// PREVENTS: the route a neighbor announces for its own prefix sent to the data
// plane as a push of label 3, which it refuses, so the prefix is not installed.
//
// RFC requirement: RFC3032-2.1-1 positive -- for a labeled-unicast UPDATE received with label 3, the system RIB publishes to the FIB writers an entry with no label, over the next hop the UPDATE names, for IPv4 and IPv6.
// RFC requirement: RFC3032-2.1-1 negative -- for a labeled-unicast UPDATE received with an ordinary label, or with Explicit NULL (0 for IPv4, 2 for IPv6), the system RIB publishes to the FIB writers an entry with exactly that label.
func TestReceivedImplicitNullReachesTheFIBUnlabeled(t *testing.T) {
	connected := redistevents.RegisterProtocol("connected")
	input := startSystemRIB(t)

	r := newTestRIBManager(t)
	loc := locrib.Default()
	r.SetLocRIB(loc)
	igpcost.Set(func(addr netip.Addr) igpcost.Distance { return igpcost.Resolve(loc, addr) })
	t.Cleanup(func() {
		r.SetLocRIB(nil)
		igpcost.Set(nil)
	})
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)

	const device = "implicit-null0"
	nextHop4, nextHop6 := netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("2001:db8:1::1")
	for fam, nextHop := range map[family.Family]netip.Addr{family.IPv4Unicast: nextHop4, family.IPv6Unicast: nextHop6} {
		cover := netip.PrefixFrom(nextHop, nextHop.BitLen())
		loc.Insert(fam, cover, locrib.Path{Source: connected, Interface: device})
		t.Cleanup(func() { loc.Remove(fam, cover, connected, 0) })
	}

	peer := netip.MustParseAddr("198.51.100.1")
	for _, tc := range []struct {
		name              string
		prefix            string
		received, imposed []uint32
	}{
		{"IPv4 Implicit NULL", "198.18.31.0/24", []uint32{3}, nil},
		{"IPv4 ordinary label", "198.18.32.0/24", []uint32{500}, []uint32{500}},
		{"IPv4 Explicit NULL", "198.18.33.0/24", []uint32{0}, []uint32{0}},
		{"IPv6 Implicit NULL", "2001:db8:31::/48", []uint32{3}, nil},
		{"IPv6 ordinary label", "2001:db8:32::/48", []uint32{600}, []uint32{600}},
		{"IPv6 Explicit NULL", "2001:db8:33::/48", []uint32{2}, []uint32{2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prefix := netip.MustParsePrefix(tc.prefix)
			nlri := labeledNLRI(0, false, prefix, tc.received)
			fam, nextHop := family.IPv4Unicast, nextHop4
			announce, withdraw := labeledUpdateBody(nextHop4.As4(), 0, nlri), labeledWithdrawBody(nlri)
			if prefix.Addr().Is6() {
				fam, nextHop = family.IPv6Unicast, nextHop6
				announce, withdraw = labeledUpdateBodyV6(nextHop6.As16(), 0, nlri), labeledWithdrawBodyV6(nlri)
			}
			feedReceived(r, 1, peer, ctxID, announce)
			t.Cleanup(func() { feedReceived(r, 1, peer, ctxID, withdraw) })

			best, held := loc.Best(fam, prefix)
			require.True(t, held, "the UPDATE reaches the Loc-RIB")
			assert.Equal(t, tc.received, best.Labels, "the Loc-RIB keeps the received label")

			require.Eventually(t, func() bool {
				_, sent := input.newest(prefix)
				return sent
			}, systemRIBWait, 5*time.Millisecond, "the system RIB sends the FIB no entry")
			entry, _ := input.newest(prefix)
			assert.NotEqual(t, routeaction.Withdraw, entry.Action)
			assert.Equal(t, nextHop, entry.NextHop)
			assert.Equal(t, device, entry.Interface)
			assert.True(t, slices.Equal(tc.imposed, entry.Labels), "the FIB is sent %v, want %v", entry.Labels, tc.imposed)
		})
	}
}
