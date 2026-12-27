// Design: docs/architecture/plugin/rib-storage-design.md — single-process multi-VRF bgp-rib isolation (Option B2)
// Related: rib_vrf_runtime.go — ribPlugin multi-VRF routing, shared attrpool and single compactor
// Related: rib_inject.go — per-table inject-wire-route dispatch

package rib

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/metrics"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// vrfTestUpdateEvent builds a structured IPv4 unicast UPDATE event announcing
// prefix 10.0.0.0/8 from peer 192.0.2.2 with the given next hop and AS_PATH
// [65001] inside networkInstance.
func vrfTestUpdateEvent(t *testing.T, networkInstance string, owner, msgID uint64, peer, nextHop netip.Addr) *rpc.StructuredEvent {
	t.Helper()
	nh4 := nextHop.As4()
	attrs := []byte{
		0x40, 0x01, 0x01, 0x00, // ORIGIN: IGP
		0x40, 0x02, 0x06, 0x02, 0x01, 0x00, 0x00, 0xfd, 0xe9, // AS_PATH: AS_SEQUENCE [65001] (4-byte)
		0x40, 0x03, 0x04, nh4[0], nh4[1], nh4[2], nh4[3], // NEXT_HOP
	}
	nlri := []byte{8, 10} // 10.0.0.0/8
	body := []byte{0x00, 0x00, byte(len(attrs) >> 8), byte(len(attrs))}
	body = append(body, attrs...)
	body = append(body, nlri...)

	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)
	wu := wireu.NewWireUpdate(body, ctxID)
	wu.SetSourceOwner(owner)
	wu.SetSourceReceipt(msgID)
	aw, err := wu.Attrs()
	require.NoError(t, err)

	return &rpc.StructuredEvent{
		NetworkInstance: networkInstance,
		EventType:       rpc.EventKindUpdate,
		PeerOwner:       owner,
		ConnectionID:    41,
		PeerAddress:     peer.String(),
		PeerAS:          rpc.RemoteASOf(65001),
		LocalAS:         65000,
		SourceReceipt:   msgID,
		RemoteRouterID:  0x01010101,
		RawMessage: &bgptypes.RawMessage{
			Type:          msgtype.TypeUPDATE,
			MessageID:     msgID,
			SourceOwner:   owner,
			SourceReceipt: 0,
			RawBytes:      body,
			WireUpdate:    wu,
			AttrsWire:     aw,
		},
	}
}

// vrfTestConfigSections builds the multi-VRF config sections for default plus
// any named instances given as (name, tableID) pairs.
func vrfTestConfigSections(instances map[string]uint32) []sdk.ConfigSection {
	sections := []sdk.ConfigSection{
		{Root: configRootBGP, Data: `{"bgp":{"router-id":"192.0.2.1","local-as":65000}}`},
	}
	for name, tableID := range instances {
		sections = append(sections, sdk.ConfigSection{
			Root:            instanceRootBGP,
			NetworkInstance: name,
			Table:           tableID,
			Data:            `{"network":{"instance":{"` + name + `":{"bgp":{"router-id":"192.0.2.1","local-as":65000}}}}}`,
		})
	}
	return sections
}

// TestSingleProcessBGPRIBIsolatesVRFs verifies that one bgp-rib plugin process
// holds independent default (table 254), red (table 1001), and blue (table
// 1002) RIBManagers over one shared attrpool and one compaction scheduler.
//
// VALIDATES: AC-1, AC-5, AC-6, AC-51, Parent P-5 of spec-vrf-4e-2-bgp-vrf-engine.
// PREVENTS: Cross-VRF route leakage, cross-table next-hop resolution, duplicate
// compactors, unconfigured table wire injection, and collateral damage when
// removing one VRF.
func TestSingleProcessBGPRIBIsolatesVRFs(t *testing.T) {
	prevPlugin := activePlugin.Load()
	prevManager := activeManager.Load()
	prevMetrics := metricsPtr.Load()
	t.Cleanup(func() {
		activePlugin.Store(prevPlugin)
		activeManager.Store(prevManager)
		metricsPtr.Store(prevMetrics)
	})

	reg := metrics.NewPrometheusRegistry()
	SetMetricsRegistry(reg)

	const (
		tableDefault = ni.DefaultTableID
		tableRed     = uint32(1001)
		tableBlue    = uint32(1002)
		tableUnused  = uint32(1555)
	)

	tables := locrib.DefaultTables()
	locDefault, err := tables.Table(tableDefault)
	require.NoError(t, err)
	locRed, err := tables.Table(tableRed)
	require.NoError(t, err)
	locBlue, err := tables.Table(tableBlue)
	require.NoError(t, err)

	// Install distinct covering connected routes in each table so each VRF's
	// next hop resolves ONLY inside its own table (AC-6).
	connectedProto := redistevents.RegisterProtocol("connected")
	nhDefault := netip.MustParseAddr("198.51.100.1")
	nhRed := netip.MustParseAddr("198.51.101.1")
	nhBlue := netip.MustParseAddr("198.51.102.1")
	coverDefault := netip.MustParsePrefix("198.51.100.0/24")
	coverRed := netip.MustParsePrefix("198.51.101.0/24")
	coverBlue := netip.MustParsePrefix("198.51.102.0/24")
	testPrefix := netip.MustParsePrefix("10.0.0.0/8")

	connPath := func(iface string) locrib.Path {
		return locrib.Path{Source: connectedProto, Interface: iface, AdminDistance: 0, Metric: 10}
	}
	locDefault.Insert(family.IPv4Unicast, coverDefault, connPath("eth0"))
	locRed.Insert(family.IPv4Unicast, coverRed, connPath("vrf-red0"))
	locBlue.Insert(family.IPv4Unicast, coverBlue, connPath("vrf-blue0"))
	t.Cleanup(func() {
		locDefault.Remove(family.IPv4Unicast, coverDefault, connectedProto, 0)
		locRed.Remove(family.IPv4Unicast, coverRed, connectedProto, 0)
		locBlue.Remove(family.IPv4Unicast, coverBlue, connectedProto, 0)
		locDefault.Remove(family.IPv4Unicast, testPrefix, bgpProtocolID, 0)
		locRed.Remove(family.IPv4Unicast, testPrefix, bgpProtocolID, 0)
		locBlue.Remove(family.IPv4Unicast, testPrefix, bgpProtocolID, 0)
	})

	rp := newRIBPlugin(t.Context(), nil, false)
	require.NoError(t, rp.initRuntime())
	t.Cleanup(rp.shutdown)

	cfg, hasCfg, err := parseRIBPluginConfigSections(unconfiguredPluginRIB(), vrfTestConfigSections(map[string]uint32{
		"red":  tableRed,
		"blue": tableBlue,
	}))
	require.NoError(t, err)
	require.True(t, hasCfg)
	require.NoError(t, rp.installConfig(cfg))
	require.NoError(t, rp.startWorkers(t.Context()))

	// Exactly ONE compactor runs across all three instances.
	assert.Equal(t, int64(1), rp.compactors.Load(), "single bgp-rib process must run one shared compactor")

	// Prove per-table next-hop isolation (AC-6): red resolves its own next hop
	// in Table(1001) and MUST NOT resolve default's next hop in Table(254).
	redMgr, ok := rp.ribForInstance("red")
	require.True(t, ok)
	assert.True(t, redMgr.igpDistance(nhRed).Resolved, "red must resolve its own next hop in table 1001")
	assert.False(t, redMgr.igpDistance(nhDefault).Resolved, "red must NOT resolve default table 254 next hop")

	// Deliver identical peer IP (192.0.2.2) and identical prefix (10.0.0.0/8)
	// with distinct next hops into default, red, and blue.
	peer := netip.MustParseAddr("192.0.2.2")
	dedupBefore := pool.ASPath.Metrics().InternHits

	rp.dispatchStructured(&rpc.StructuredEvent{NetworkInstance: "", EventType: rpc.EventKindState, PeerOwner: 1, DestinationSession: 11, PeerAddress: peer.String(), State: rpc.SessionStateUp})
	rp.dispatchStructured(&rpc.StructuredEvent{NetworkInstance: "red", EventType: rpc.EventKindState, PeerOwner: 1, DestinationSession: 11, PeerAddress: peer.String(), State: rpc.SessionStateUp})
	rp.dispatchStructured(&rpc.StructuredEvent{NetworkInstance: "blue", EventType: rpc.EventKindState, PeerOwner: 1, DestinationSession: 11, PeerAddress: peer.String(), State: rpc.SessionStateUp})

	rp.dispatchStructured(vrfTestUpdateEvent(t, "", 1, 1, peer, nhDefault))
	rp.dispatchStructured(vrfTestUpdateEvent(t, "red", 1, 1, peer, nhRed))
	rp.dispatchStructured(vrfTestUpdateEvent(t, "blue", 1, 1, peer, nhBlue))

	// All three instances share ONE attrpool: identical AS_PATH [65001] hits dedup.
	assert.Greater(t, pool.ASPath.Metrics().InternHits, dedupBefore, "instances must share one attrpool")

	// Verify distinct best paths landed in each table with zero cross-leakage.
	assertBestNextHop := func(loc *locrib.RIB, want netip.Addr, label string) {
		t.Helper()
		var got netip.Addr
		found := loc.Inspect(family.IPv4Unicast, testPrefix, func(group locrib.PathGroup) {
			for _, p := range group.Paths {
				if p.Source == bgpProtocolID {
					got = p.NextHop
				}
			}
		})
		require.True(t, found, "%s: expected %s in Loc-RIB", label, testPrefix)
		assert.Equal(t, want, got, "%s: unexpected best next hop", label)
	}
	assertBestNextHop(locDefault, nhDefault, "default (table 254)")
	assertBestNextHop(locRed, nhRed, "red (table 1001)")
	assertBestNextHop(locBlue, nhBlue, "blue (table 1002)")

	// Per-table inject-wire-route dispatch (AC-5, AC-51).
	require.NoError(t, rp.handleInjectWireRouteForTable(tableRed, "bmp", "mon1:192.0.2.2", ipv4UpdateBody(24, 203, 0, 113)))
	require.NoError(t, rp.handleInjectWireRouteForTable(tableDefault, "bmp", "mon0:192.0.2.2", ipv4UpdateBody(24, 203, 0, 114)))
	err = rp.handleInjectWireRouteForTable(tableUnused, "bmp", "monX:192.0.2.2", ipv4UpdateBody(24, 203, 0, 115))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "table-id")
	assert.Contains(t, err.Error(), "1555")

	defaultMgr, ok := rp.ribForInstance("")
	require.True(t, ok)
	blueMgr, ok := rp.ribForInstance("blue")
	require.True(t, ok)
	assert.Contains(t, redMgr.ribInPool[bmpProtocolID], "mon1:192.0.2.2")
	assert.NotContains(t, defaultMgr.ribInPool[bmpProtocolID], "mon1:192.0.2.2")
	assert.NotContains(t, blueMgr.ribInPool[bmpProtocolID], "mon1:192.0.2.2")
	assert.Contains(t, defaultMgr.ribInPool[bmpProtocolID], "mon0:192.0.2.2")

	// VRF-scoped CLI commands route strictly by CommandInstance.
	status, _, cmdErr := rp.handleExecuteCommand(sdk.CommandInstance{Name: "green"}, "", cmdShowRIB, nil, "", nil)
	assert.Equal(t, statusError, status)
	require.Error(t, cmdErr)
	assert.Contains(t, cmdErr.Error(), "green")

	status, _, cmdErr = rp.handleExecuteCommand(sdk.CommandInstance{Name: "red"}, "", cmdShowRIB, nil, "", nil)
	require.NoError(t, cmdErr)
	assert.Equal(t, statusDone, status)

	// Prometheus metrics carry network_instance labels for all three instances (Parent P-5).
	rp.updateAllMetrics()
	scraped := scrapeRIBMetrics(t, reg)
	assert.Contains(t, scraped, `ze_rib_routes_in_total{network_instance="default"} 2`)
	assert.Contains(t, scraped, `ze_rib_routes_in_total{network_instance="red"} 2`)
	assert.Contains(t, scraped, `ze_rib_routes_in_total{network_instance="blue"} 1`)
	assert.Contains(t, scraped, `ze_rib_routes_in{network_instance="red",peer="192.0.2.2"} 1`)
	assert.Contains(t, scraped, `ze_rib_routes_in{network_instance="blue",peer="192.0.2.2"} 1`)

	// Removing red tears down ONLY red: withdraws its Loc-RIB route, refuses
	// table 1001 wire injection, deletes its gauges, and leaves default + blue intact.
	cfgWithoutRed, hasCfg, err := parseRIBPluginConfigSections(cfg, vrfTestConfigSections(map[string]uint32{
		"blue": tableBlue,
	}))
	require.NoError(t, err)
	require.True(t, hasCfg)
	require.NoError(t, rp.installConfig(cfgWithoutRed))

	_, stillRed := rp.ribForInstance("red")
	assert.False(t, stillRed, "red RIBManager must be removed")
	_, stillTableRed := rp.ribForTable(tableRed)
	assert.False(t, stillTableRed, "table 1001 mapping must be removed")

	// Table(1001) no longer has BGP's 10.0.0.0/8 route.
	redStillInLocRIB := locRed.Inspect(family.IPv4Unicast, testPrefix, func(group locrib.PathGroup) {
		for _, p := range group.Paths {
			assert.NotEqual(t, bgpProtocolID, p.Source, "red BGP route must be withdrawn from table 1001")
		}
	})
	assert.False(t, redStillInLocRIB, "table 1001 must not retain red BGP route after teardown")

	// Wire injection to removed table 1001 is now refused.
	err = rp.handleInjectWireRouteForTable(tableRed, "bmp", "mon1:192.0.2.2", ipv4UpdateBody(24, 203, 0, 116))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "table-id")

	// Default and blue stay completely untouched, and compactor count remains 1.
	assertBestNextHop(locDefault, nhDefault, "default after removing red")
	assertBestNextHop(locBlue, nhBlue, "blue after removing red")
	assert.Equal(t, int64(1), rp.compactors.Load(), "compactor count must remain 1 after removing red")

	rp.updateAllMetrics()
	scrapedAfter := scrapeRIBMetrics(t, reg)
	assert.NotContains(t, scrapedAfter, `ze_rib_routes_in_total{network_instance="red"}`, "removed VRF total gauge must be deleted")
	assert.NotContains(t, scrapedAfter, `ze_rib_routes_out_total{network_instance="red"}`, "removed VRF total out gauge must be deleted")
	assert.NotContains(t, scrapedAfter, `ze_rib_routes_in{network_instance="red",peer="192.0.2.2"}`, "removed VRF per-peer gauge must be deleted")
	assert.Contains(t, scrapedAfter, `ze_rib_routes_in_total{network_instance="default"} 2`)
	assert.Contains(t, scrapedAfter, `ze_rib_routes_in_total{network_instance="blue"} 1`)
}
