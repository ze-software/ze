// Design: docs/architecture/plugin/rib-storage-design.md — Option B2 in-process BGP-to-BGP VRF route leaking
// Related: rib_leak.go — vrfLeakStore, zero-copy Clone/Release, policy Sets, transitive guard
// Related: config_tx.go — network/import and network/instance/*/import verification and chain compilation

package rib

import (
	"encoding/json"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/policy"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/family"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func vrfLeakUpdateEvent(
	t *testing.T,
	networkInstance string,
	owner, msgID uint64,
	peer, nextHop netip.Addr,
	pfx netip.Prefix,
	extraAttrs ...byte,
) *rpc.StructuredEvent {
	t.Helper()
	nh4 := nextHop.As4()
	attrs := []byte{
		0x40, 0x01, 0x01, 0x00, // ORIGIN: IGP
		0x40, 0x02, 0x0a, 0x02, 0x02, 0x00, 0x00, 0xfd, 0xe9, 0x00, 0x00, 0xfd, 0xea, // AS_PATH: [65001, 65002]
		0x40, 0x03, 0x04, nh4[0], nh4[1], nh4[2], nh4[3], // NEXT_HOP
	}
	attrs = append(attrs, extraAttrs...)
	nlri := encodeCIDRNLRI(pfx)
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
		ConnectionID:    51,
		PeerAddress:     peer.String(),
		PeerAS:          rpc.RemoteASOf(65001),
		LocalAS:         65000,
		SourceReceipt:   msgID,
		RemoteRouterID:  0x02020202,
		RawMessage: &bgptypes.RawMessage{
			Type:        msgtype.TypeUPDATE,
			MessageID:   msgID,
			SourceOwner: owner,
			RawBytes:    body,
			WireUpdate:  wu,
			AttrsWire:   aw,
		},
	}
}

func vrfLeakWithdrawEvent(t *testing.T, networkInstance string, owner, msgID uint64, peer netip.Addr, pfx netip.Prefix) *rpc.StructuredEvent {
	t.Helper()
	nlri := encodeCIDRNLRI(pfx)
	body := []byte{byte(len(nlri) >> 8), byte(len(nlri))}
	body = append(body, nlri...)
	body = append(body, 0x00, 0x00)

	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)
	wu := wireu.NewWireUpdate(body, ctxID)
	wu.SetSourceOwner(owner)
	wu.SetSourceReceipt(msgID)

	return &rpc.StructuredEvent{
		NetworkInstance: networkInstance,
		EventType:       rpc.EventKindUpdate,
		PeerOwner:       owner,
		ConnectionID:    51,
		PeerAddress:     peer.String(),
		PeerAS:          rpc.RemoteASOf(65001),
		LocalAS:         65000,
		SourceReceipt:   msgID,
		RawMessage: &bgptypes.RawMessage{
			Type:        msgtype.TypeUPDATE,
			MessageID:   msgID,
			SourceOwner: owner,
			RawBytes:    body,
			WireUpdate:  wu,
		},
	}
}

func vrfLeakIPv6UpdateEvent(t *testing.T, networkInstance string, owner, msgID uint64, peer, nextHop netip.Addr, pfx netip.Prefix) *rpc.StructuredEvent {
	t.Helper()
	nh16 := nextHop.As16()
	nlri := encodeCIDRNLRI(pfx)
	mpVal := make([]byte, 0, 5+16+len(nlri))
	mpVal = append(mpVal, 0x00, 0x02, 0x01, 16)
	mpVal = append(mpVal, nh16[:]...)
	mpVal = append(mpVal, 0x00)
	mpVal = append(mpVal, nlri...)

	attrs := []byte{
		0x40, 0x01, 0x01, 0x00, // ORIGIN: IGP
		0x40, 0x02, 0x06, 0x02, 0x01, 0x00, 0x00, 0xfd, 0xe9, // AS_PATH: [65001]
		0x80, 0x0e, byte(len(mpVal)),
	}
	attrs = append(attrs, mpVal...)
	body := []byte{0x00, 0x00, byte(len(attrs) >> 8), byte(len(attrs))}
	body = append(body, attrs...)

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
		ConnectionID:    52,
		PeerAddress:     peer.String(),
		PeerAS:          rpc.RemoteASOf(65001),
		LocalAS:         65000,
		SourceReceipt:   msgID,
		RemoteRouterID:  0x03030303,
		RawMessage: &bgptypes.RawMessage{
			Type:        msgtype.TypeUPDATE,
			MessageID:   msgID,
			SourceOwner: owner,
			RawBytes:    body,
			WireUpdate:  wu,
			AttrsWire:   aw,
		},
	}
}

func encodeCIDRNLRI(pfx netip.Prefix) []byte {
	bits := pfx.Bits()
	octets := (bits + 7) / 8
	addrBytes := pfx.Addr().AsSlice()
	out := make([]byte, 1+octets)
	out[0] = byte(bits)
	copy(out[1:], addrBytes[:octets])
	return out
}

func vrfLeakSections(
	instances map[string]uint32,
	defaultImport map[string]any,
	instanceImports map[string]map[string]any,
	policyMap map[string]any,
) []sdk.ConfigSection {
	sections := []sdk.ConfigSection{
		{Root: configRootBGP, Data: `{"bgp":{"router-id":"192.0.2.1","local-as":65000}}`},
	}
	networkObj := make(map[string]any)
	if defaultImport != nil {
		networkObj["import"] = defaultImport
	}
	if len(instances) > 0 {
		instList := make(map[string]any, len(instances))
		for name, tableID := range instances {
			instBody := map[string]any{
				"table-id": tableID,
				"bgp":      map[string]any{"router-id": "192.0.2.1", "local-as": 65000},
			}
			if imp, ok := instanceImports[name]; ok && imp != nil {
				instBody["import"] = imp
			}
			instList[name] = instBody
			bgpSection, _ := json.Marshal(map[string]any{
				"network": map[string]any{
					"instance": map[string]any{
						name: map[string]any{
							"bgp": map[string]any{"router-id": "192.0.2.1", "local-as": 65000},
						},
					},
				},
			})
			sections = append(sections, sdk.ConfigSection{
				Root:            instanceRootBGP,
				NetworkInstance: name,
				Table:           tableID,
				Data:            string(bgpSection),
			})
		}
		networkObj["instance"] = instList
	}
	if len(networkObj) > 0 {
		netJSON, _ := json.Marshal(map[string]any{"network": networkObj})
		sections = append(sections, sdk.ConfigSection{
			Root: ni.ConfigRoot,
			Data: string(netJSON),
		})
	}
	if policyMap != nil {
		polJSON, _ := json.Marshal(map[string]any{policy.RootName: policyMap})
		sections = append(sections, sdk.ConfigSection{
			Root: policy.RootName,
			Data: string(polJSON),
		})
	}
	return sections
}

func setupTestVRFLeakPlugin(t *testing.T, sections []sdk.ConfigSection) *ribPlugin {
	t.Helper()
	prevPlugin := activePlugin.Load()
	prevManager := activeManager.Load()
	prevMetrics := metricsPtr.Load()
	t.Cleanup(func() {
		activePlugin.Store(prevPlugin)
		activeManager.Store(prevManager)
		metricsPtr.Store(prevMetrics)
	})

	rp := newRIBPlugin(t.Context(), nil, false)
	require.NoError(t, rp.initRuntime())
	t.Cleanup(rp.shutdown)

	cfg, hasCfg, err := parseRIBPluginConfigSections(unconfiguredPluginRIB(), sections)
	require.NoError(t, err)
	require.True(t, hasCfg)
	require.NoError(t, rp.installConfig(cfg))
	require.NoError(t, rp.startWorkers(t.Context()))
	return rp
}

// TestVRFLeakConfigValidationRefusals proves verifyRIBConfig refuses invalid
// network/import and network/instance/*/import rules identically to
// redistribute (self-import, unknown instance, filters without final, missing
// policy statement, invalid final).
func TestVRFLeakConfigValidationRefusals(t *testing.T) {
	baseInstances := map[string]uint32{"red": 1011, "blue": 1012}

	t.Run("refuses default self-import", func(t *testing.T) {
		sections := vrfLeakSections(baseInstances, map[string]any{
			"from": map[string]any{"default": map[string]any{"ipv4": true}},
		}, nil, nil)
		err := verifyRIBConfig(sections)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "cannot import routes from itself")
	})

	t.Run("refuses named instance self-import", func(t *testing.T) {
		sections := vrfLeakSections(baseInstances, nil, map[string]map[string]any{
			"red": {"from": map[string]any{"red": map[string]any{"ipv4": true}}},
		}, nil)
		err := verifyRIBConfig(sections)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "cannot import routes from itself")
	})

	t.Run("refuses unknown source instance", func(t *testing.T) {
		sections := vrfLeakSections(baseInstances, nil, map[string]map[string]any{
			"red": {"from": map[string]any{"ghost": map[string]any{"ipv4": true}}},
		}, nil)
		err := verifyRIBConfig(sections)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "unknown network instance ghost")
	})

	t.Run("refuses filters without final", func(t *testing.T) {
		sections := vrfLeakSections(baseInstances, nil, map[string]map[string]any{
			"red": {
				"from": map[string]any{
					"default": map[string]any{
						"ipv4": map[string]any{
							"filters": []string{"S1"},
						},
					},
				},
			},
		}, nil)
		err := verifyRIBConfig(sections)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "names filters and no final")
	})

	t.Run("refuses undefined policy filter statement", func(t *testing.T) {
		sections := vrfLeakSections(baseInstances, nil, map[string]map[string]any{
			"red": {
				"from": map[string]any{
					"default": map[string]any{
						"ipv4": map[string]any{
							"filters": []string{"NO-SUCH-STATEMENT"},
							"final":   "deny",
						},
					},
				},
			},
		}, map[string]any{})
		err := verifyRIBConfig(sections)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "NO-SUCH-STATEMENT")
	})

	t.Run("accepts valid bidirectional import with compiled statement", func(t *testing.T) {
		pol := map[string]any{
			"statement": map[string]any{
				"LEAK-V4": map[string]any{
					"rule": map[string]any{
						"r1": map[string]any{
							"when":   map[string]any{"prefix": map[string]any{"10.11.0.0/24": map[string]any{}}},
							"action": "accept",
						},
					},
				},
			},
		}
		sections := vrfLeakSections(baseInstances,
			map[string]any{"from": map[string]any{"red": map[string]any{"ipv4": true}}},
			map[string]map[string]any{
				"red": {
					"from": map[string]any{
						"default": map[string]any{
							"ipv4": map[string]any{
								"filters": []string{"LEAK-V4"},
								"final":   "deny",
							},
						},
					},
				},
			}, pol)
		require.NoError(t, verifyRIBConfig(sections))
	})
}

// TestVRFLeakZeroCopyAndLocRIBNextHopTableID verifies default <-> named VRF
// BGP-to-BGP leaking shares Bundle and ASPath handles zero-copy with exact
// refcount balance, preserves full BGP attributes, stamps NextHopTableID in
// target Loc-RIB, resolves leaked next hops in the source table, and leaves
// VRFs without import rules completely isolated.
func TestVRFLeakZeroCopyAndLocRIBNextHopTableID(t *testing.T) {
	const (
		tableRed      = uint32(1011)
		tableIsolated = uint32(1012)
	)
	tables := locrib.DefaultTables()
	locDefault, err := tables.Table(ni.DefaultTableID)
	require.NoError(t, err)
	locRed, err := tables.Table(tableRed)
	require.NoError(t, err)
	locIso, err := tables.Table(tableIsolated)
	require.NoError(t, err)

	connectedProto := redistevents.RegisterProtocol("connected")
	nhDefault := netip.MustParseAddr("198.51.110.1")
	nhRed := netip.MustParseAddr("198.51.111.1")
	coverDefault := netip.MustParsePrefix("198.51.110.0/24")
	coverRed := netip.MustParsePrefix("198.51.111.0/24")
	pfxFromDefault := netip.MustParsePrefix("10.110.0.0/24")
	pfxFromRed := netip.MustParsePrefix("10.111.0.0/24")

	connPath := func(iface string) locrib.Path {
		return locrib.Path{Source: connectedProto, Interface: iface, AdminDistance: 0, Metric: 10}
	}
	locDefault.Insert(family.IPv4Unicast, coverDefault, connPath("eth0"))
	locRed.Insert(family.IPv4Unicast, coverRed, connPath("vrf-red0"))
	t.Cleanup(func() {
		locDefault.Remove(family.IPv4Unicast, coverDefault, connectedProto, 0)
		locRed.Remove(family.IPv4Unicast, coverRed, connectedProto, 0)
		locDefault.Remove(family.IPv4Unicast, pfxFromDefault, bgpProtocolID, 0)
		locDefault.Remove(family.IPv4Unicast, pfxFromRed, bgpProtocolID, 0)
		locRed.Remove(family.IPv4Unicast, pfxFromDefault, bgpProtocolID, 0)
		locRed.Remove(family.IPv4Unicast, pfxFromRed, bgpProtocolID, 0)
		locIso.Remove(family.IPv4Unicast, pfxFromDefault, bgpProtocolID, 0)
		locIso.Remove(family.IPv4Unicast, pfxFromRed, bgpProtocolID, 0)
	})

	rp := setupTestVRFLeakPlugin(t, vrfLeakSections(
		map[string]uint32{"red": tableRed, "isolated": tableIsolated},
		map[string]any{"from": map[string]any{"red": map[string]any{"ipv4": true}}},
		map[string]map[string]any{
			"red": {"from": map[string]any{"default": map[string]any{"ipv4": true}}},
		},
		nil,
	))

	defaultMgr, ok := rp.ribForInstance("")
	require.True(t, ok)
	redMgr, ok := rp.ribForInstance("red")
	require.True(t, ok)
	isoMgr, ok := rp.ribForInstance("isolated")
	require.True(t, ok)

	peerDefault := netip.MustParseAddr("192.0.2.10")
	peerRed := netip.MustParseAddr("192.0.2.11")
	rp.dispatchStructured(&rpc.StructuredEvent{NetworkInstance: "", EventType: rpc.EventKindState, PeerOwner: 1, DestinationSession: 101, PeerAddress: peerDefault.String(), State: rpc.SessionStateUp})
	rp.dispatchStructured(&rpc.StructuredEvent{NetworkInstance: "red", EventType: rpc.EventKindState, PeerOwner: 2, DestinationSession: 102, PeerAddress: peerRed.String(), State: rpc.SessionStateUp})

	// Extra BGP attributes on default's announcement: LOCAL_PREF 200, MED 50,
	// COMMUNITIES 65001:100, LARGE_COMMUNITIES 65001:1:2, EXT_COMMUNITIES.
	richAttrs := []byte{
		0x40, 0x04, 0x04, 0x00, 0x00, 0x00, 0x32, // MED: 50
		0x40, 0x05, 0x04, 0x00, 0x00, 0x00, 0xc8, // LOCAL_PREF: 200
		0xc0, 0x08, 0x04, 0xfd, 0xe9, 0x00, 0x64, // COMMUNITIES: 65001:100
		0xc0, 0x10, 0x08, 0x00, 0x02, 0xfd, 0xe9, 0x00, 0x00, 0x00, 0x09, // EXT_COMMUNITIES
		0xc0, 0x20, 0x0c, 0x00, 0x00, 0xfd, 0xe9, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x02, // LARGE_COMMUNITIES
	}
	rp.dispatchStructured(vrfLeakUpdateEvent(t, "", 1, 1, peerDefault, nhDefault, pfxFromDefault, richAttrs...))

	// Read source entry and verify refcounts + zero-copy handle sharing in red.
	nlriDef := encodeCIDRNLRI(pfxFromDefault)
	defaultMgr.peerMu.RLock()
	srcPeerRIB := defaultMgr.bgpPeers[1]
	require.NotNil(t, srcPeerRIB)
	srcEntry, ok := srcPeerRIB.LookupRetained(family.IPv4Unicast, nlriDef)
	defaultMgr.peerMu.RUnlock()
	require.True(t, ok)
	t.Cleanup(srcEntry.Release)

	redMgr.peerMu.RLock()
	leakedEntry, ok := redMgr.vrfLeaks.getRetainedLocked(ni.DefaultTableID, family.IPv4Unicast, pfxFromDefault)
	redMgr.peerMu.RUnlock()
	require.True(t, ok, "route must be leaked into red")
	t.Cleanup(leakedEntry.Release)

	assert.Equal(t, srcEntry.Bundle, leakedEntry.Bundle, "leaked route must share exact Bundle handle zero-copy")
	assert.Equal(t, srcEntry.ASPath, leakedEntry.ASPath, "leaked route must share exact ASPath handle zero-copy")
	// Source PeerRIB (1) + red vrfLeakStore (1) + srcEntry retained above (1) + leakedEntry retained above (1) = 4.
	require.Eventually(t, func() bool {
		return storage.Bundles.RefCount(srcEntry.Bundle) == 4
	}, time.Second, 5*time.Millisecond, "quiescent refcount: PeerRIB + red vrfLeakStore + srcEntry + leakedEntry = 4")
	_, getASPathErr := pool.ASPath.Get(srcEntry.ASPath)
	assert.NoError(t, getASPathErr)

	// red resolves nhDefault ONLY via source table 254 and stamps NextHopTableID = 254 in locRed.
	assert.False(t, redMgr.igpDistance(nhDefault).Resolved, "red's own table 1011 must not contain nhDefault")
	var gotRedPath locrib.Path
	var foundRed bool
	locRed.Inspect(family.IPv4Unicast, pfxFromDefault, func(g locrib.PathGroup) {
		for _, p := range g.Paths {
			if p.Source == bgpProtocolID {
				gotRedPath = p
				foundRed = true
			}
		}
	})
	require.True(t, foundRed, "leaked route must be mirrored into red Loc-RIB")
	assert.Equal(t, nhDefault, gotRedPath.NextHop)
	assert.Equal(t, ni.DefaultTableID, gotRedPath.NextHopTableID, "leaked Loc-RIB path must stamp NextHopTableID = 254")
	assert.Equal(t, uint32(50), gotRedPath.Metric)

	// show rib bgp | best on red preserves AS_PATH, COMMUNITIES, LOCAL_PREF, MED, and attributes.
	bs := newBestSource(redMgr, "", nil)
	defer bs.release()
	item, hasItem := bs.Next()
	require.True(t, hasItem)
	assert.Equal(t, pfxFromDefault.String(), item.Prefix)
	require.True(t, item.HasInEntry)
	b := item.InEntry.GetBundle()
	assert.True(t, b.HasLocalPref())
	assert.True(t, b.HasMED())
	assert.True(t, b.HasCommunities())
	assert.True(t, b.LargeCommunities.IsValid())
	assert.True(t, b.ExtCommunities.IsValid())
	bs.release()

	// Reverse direction simultaneously (red -> default) stamps NextHopTableID = tableRed.
	rp.dispatchStructured(vrfLeakUpdateEvent(t, "red", 2, 1, peerRed, nhRed, pfxFromRed))
	var gotDefPath locrib.Path
	var foundDef bool
	locDefault.Inspect(family.IPv4Unicast, pfxFromRed, func(g locrib.PathGroup) {
		for _, p := range g.Paths {
			if p.Source == bgpProtocolID {
				gotDefPath = p
				foundDef = true
			}
		}
	})
	require.True(t, foundDef, "red route must leak into default")
	assert.Equal(t, nhRed, gotDefPath.NextHop)
	assert.Equal(t, tableRed, gotDefPath.NextHopTableID)

	// Isolated VRF (no import) has zero routes.
	assert.False(t, locIso.Inspect(family.IPv4Unicast, pfxFromDefault, func(locrib.PathGroup) {}))
	assert.False(t, locIso.Inspect(family.IPv4Unicast, pfxFromRed, func(locrib.PathGroup) {}))
	isoMgr.peerMu.RLock()
	assert.Empty(t, isoMgr.vrfLeaks.entries)
	isoMgr.peerMu.RUnlock()

	// Withdraw from default removes leaked entry from red and drops leak refcounts cleanly.
	leakedEntry.Release()
	rp.dispatchStructured(vrfLeakWithdrawEvent(t, "", 1, 2, peerDefault, pfxFromDefault))
	require.Eventually(t, func() bool {
		return !locRed.Inspect(family.IPv4Unicast, pfxFromDefault, func(g locrib.PathGroup) {})
	}, time.Second, 5*time.Millisecond, "red Loc-RIB withdraws leaked route")
	// Only srcEntry retained by this test remains (1).
	require.Eventually(t, func() bool {
		return storage.Bundles.RefCount(srcEntry.Bundle) == 1
	}, time.Second, 5*time.Millisecond, "quiescent refcount after withdraw: srcEntry hold = 1")
	_, afterWithdrawErr := pool.ASPath.Get(srcEntry.ASPath)
	assert.NoError(t, afterWithdrawErr, "source ASPath handle must remain live while source entry holds its ref")
}

// TestVRFLeakPerFamilyFiltersAndSets verifies per-family ipv4/ipv6 matching,
// policy Sets (metric -> MED, tag, distance), and zero-copy ASPath sharing when
// MED is rewritten.
func TestVRFLeakPerFamilyFiltersAndSets(t *testing.T) {
	const tableRed = uint32(1011)
	tables := locrib.DefaultTables()
	locDefault, err := tables.Table(ni.DefaultTableID)
	require.NoError(t, err)
	locRed, err := tables.Table(tableRed)
	require.NoError(t, err)

	connectedProto := redistevents.RegisterProtocol("connected")
	nhV4 := netip.MustParseAddr("198.51.112.1")
	nhV6 := netip.MustParseAddr("2001:db8:112::1")
	coverV4 := netip.MustParsePrefix("198.51.112.0/24")
	coverV6 := netip.MustParsePrefix("2001:db8:112::/48")
	pfxAllow := netip.MustParsePrefix("10.120.1.0/24")
	pfxDeny := netip.MustParsePrefix("10.120.2.0/24")
	pfxV6 := netip.MustParsePrefix("2001:db8:120::/48")

	connPath := func(iface string) locrib.Path {
		return locrib.Path{Source: connectedProto, Interface: iface, AdminDistance: 0, Metric: 10}
	}
	locDefault.Insert(family.IPv4Unicast, coverV4, connPath("eth0"))
	locDefault.Insert(family.IPv6Unicast, coverV6, connPath("eth0"))
	t.Cleanup(func() {
		locDefault.Remove(family.IPv4Unicast, coverV4, connectedProto, 0)
		locDefault.Remove(family.IPv6Unicast, coverV6, connectedProto, 0)
		locDefault.Remove(family.IPv4Unicast, pfxAllow, bgpProtocolID, 0)
		locDefault.Remove(family.IPv4Unicast, pfxDeny, bgpProtocolID, 0)
		locDefault.Remove(family.IPv6Unicast, pfxV6, bgpProtocolID, 0)
		locRed.Remove(family.IPv4Unicast, pfxAllow, bgpProtocolID, 0)
		locRed.Remove(family.IPv4Unicast, pfxDeny, bgpProtocolID, 0)
		locRed.Remove(family.IPv6Unicast, pfxV6, bgpProtocolID, 0)
	})

	pol := map[string]any{
		"statement": map[string]any{
			"ALLOW-V4": map[string]any{
				"rule": map[string]any{
					"r1": map[string]any{
						"when": map[string]any{"prefix": map[string]any{pfxAllow.String(): map[string]any{}}},
						"set": map[string]any{
							"metric":   77,
							"tag":      42,
							"distance": 15,
						},
						"action": "accept",
					},
				},
			},
		},
	}

	// Enable ONLY ipv4 with filter + final deny; leave ipv6 disabled.
	rp := setupTestVRFLeakPlugin(t, vrfLeakSections(
		map[string]uint32{"red": tableRed},
		nil,
		map[string]map[string]any{
			"red": {
				"from": map[string]any{
					"default": map[string]any{
						"ipv4": map[string]any{
							"filters": []string{"ALLOW-V4"},
							"final":   "deny",
						},
					},
				},
			},
		},
		pol,
	))

	defaultMgr, ok := rp.ribForInstance("")
	require.True(t, ok)
	redMgr, ok := rp.ribForInstance("red")
	require.True(t, ok)

	peerV4 := netip.MustParseAddr("192.0.2.20")
	peerV6 := netip.MustParseAddr("2001:db8:2::20")
	rp.dispatchStructured(&rpc.StructuredEvent{NetworkInstance: "", EventType: rpc.EventKindState, PeerOwner: 1, DestinationSession: 110, PeerAddress: peerV4.String(), State: rpc.SessionStateUp})
	rp.dispatchStructured(&rpc.StructuredEvent{NetworkInstance: "", EventType: rpc.EventKindState, PeerOwner: 2, DestinationSession: 111, PeerAddress: peerV6.String(), State: rpc.SessionStateUp})

	rp.dispatchStructured(vrfLeakUpdateEvent(t, "", 1, 1, peerV4, nhV4, pfxAllow))
	rp.dispatchStructured(vrfLeakUpdateEvent(t, "", 1, 2, peerV4, nhV4, pfxDeny))
	rp.dispatchStructured(vrfLeakIPv6UpdateEvent(t, "", 2, 1, peerV6, nhV6, pfxV6))

	var gotPath locrib.Path
	var found bool
	locRed.Inspect(family.IPv4Unicast, pfxAllow, func(g locrib.PathGroup) {
		for _, p := range g.Paths {
			if p.Source == bgpProtocolID {
				gotPath = p
				found = true
			}
		}
	})
	require.True(t, found)
	assert.Equal(t, ni.DefaultTableID, gotPath.NextHopTableID)
	assert.Equal(t, uint32(77), gotPath.Metric)
	assert.True(t, gotPath.HasTag)
	assert.Equal(t, uint32(42), gotPath.Tag)
	assert.True(t, gotPath.HasDistanceOverride)
	assert.Equal(t, uint8(15), gotPath.DistanceOverride)

	// Denied IPv4 prefix and disabled IPv6 family MUST NOT enter red.
	assert.False(t, locRed.Inspect(family.IPv4Unicast, pfxDeny, func(locrib.PathGroup) {}))
	assert.False(t, locRed.Inspect(family.IPv6Unicast, pfxV6, func(locrib.PathGroup) {}))

	// MED override creates a distinct bundle while ASPath handle remains shared zero-copy.
	defaultMgr.peerMu.RLock()
	srcEntry, srcOK := defaultMgr.bgpPeers[1].LookupRetained(family.IPv4Unicast, encodeCIDRNLRI(pfxAllow))
	defaultMgr.peerMu.RUnlock()
	require.True(t, srcOK)
	defer srcEntry.Release()

	redMgr.peerMu.RLock()
	leakedEntry, leakOK := redMgr.vrfLeaks.getRetainedLocked(ni.DefaultTableID, family.IPv4Unicast, pfxAllow)
	redMgr.peerMu.RUnlock()
	require.True(t, leakOK)
	defer leakedEntry.Release()

	assert.Equal(t, srcEntry.ASPath, leakedEntry.ASPath, "ASPath must remain shared zero-copy even when MED Set rewrites Bundle")
	medData, err := pool.MED.Get(leakedEntry.GetBundle().MED)
	require.NoError(t, err)
	medVal, ok := formatUint32Attr(medData)
	require.True(t, ok)
	assert.Equal(t, uint32(77), medVal)
}

// TestVRFLeakTransitiveBlocked verifies transitive leaking default -> red -> blue
// is strictly prevented, and that when red loses its native route and falls
// back to default's leaked route, blue immediately withdraws the leak.
func TestVRFLeakTransitiveBlocked(t *testing.T) {
	const (
		tableRed  = uint32(1011)
		tableBlue = uint32(1012)
	)
	tables := locrib.DefaultTables()
	locDefault, err := tables.Table(ni.DefaultTableID)
	require.NoError(t, err)
	locRed, err := tables.Table(tableRed)
	require.NoError(t, err)
	locBlue, err := tables.Table(tableBlue)
	require.NoError(t, err)

	connectedProto := redistevents.RegisterProtocol("connected")
	nhDefault := netip.MustParseAddr("198.51.113.1")
	nhRed := netip.MustParseAddr("198.51.114.1")
	coverDefault := netip.MustParsePrefix("198.51.113.0/24")
	coverRed := netip.MustParsePrefix("198.51.114.0/24")
	pfxOnlyDefault := netip.MustParsePrefix("10.130.0.0/24")
	pfxFallback := netip.MustParsePrefix("10.131.0.0/24")

	connPath := func(iface string) locrib.Path {
		return locrib.Path{Source: connectedProto, Interface: iface, AdminDistance: 0, Metric: 10}
	}
	locDefault.Insert(family.IPv4Unicast, coverDefault, connPath("eth0"))
	locRed.Insert(family.IPv4Unicast, coverRed, connPath("vrf-red0"))
	t.Cleanup(func() {
		locDefault.Remove(family.IPv4Unicast, coverDefault, connectedProto, 0)
		locRed.Remove(family.IPv4Unicast, coverRed, connectedProto, 0)
		locDefault.Remove(family.IPv4Unicast, pfxOnlyDefault, bgpProtocolID, 0)
		locDefault.Remove(family.IPv4Unicast, pfxFallback, bgpProtocolID, 0)
		locRed.Remove(family.IPv4Unicast, pfxOnlyDefault, bgpProtocolID, 0)
		locRed.Remove(family.IPv4Unicast, pfxFallback, bgpProtocolID, 0)
		locBlue.Remove(family.IPv4Unicast, pfxOnlyDefault, bgpProtocolID, 0)
		locBlue.Remove(family.IPv4Unicast, pfxFallback, bgpProtocolID, 0)
	})

	rp := setupTestVRFLeakPlugin(t, vrfLeakSections(
		map[string]uint32{"red": tableRed, "blue": tableBlue},
		nil,
		map[string]map[string]any{
			"red":  {"from": map[string]any{"default": map[string]any{"ipv4": true}}},
			"blue": {"from": map[string]any{"red": map[string]any{"ipv4": true}}},
		},
		nil,
	))

	blueMgr, ok := rp.ribForInstance("blue")
	require.True(t, ok)

	peerDef := netip.MustParseAddr("192.0.2.30")
	peerRed := netip.MustParseAddr("192.0.2.31")
	rp.dispatchStructured(&rpc.StructuredEvent{NetworkInstance: "", EventType: rpc.EventKindState, PeerOwner: 1, DestinationSession: 120, PeerAddress: peerDef.String(), State: rpc.SessionStateUp})
	rp.dispatchStructured(&rpc.StructuredEvent{NetworkInstance: "red", EventType: rpc.EventKindState, PeerOwner: 2, DestinationSession: 121, PeerAddress: peerRed.String(), State: rpc.SessionStateUp})

	// 1. Default route leaks into red, MUST NOT re-leak into blue.
	rp.dispatchStructured(vrfLeakUpdateEvent(t, "", 1, 1, peerDef, nhDefault, pfxOnlyDefault))
	assert.True(t, locRed.Inspect(family.IPv4Unicast, pfxOnlyDefault, func(locrib.PathGroup) {}))
	assert.False(t, locBlue.Inspect(family.IPv4Unicast, pfxOnlyDefault, func(locrib.PathGroup) {}))
	blueMgr.peerMu.RLock()
	assert.False(t, blueMgr.vrfLeaks.hasPrefixLocked(family.IPv4Unicast, pfxOnlyDefault))
	blueMgr.peerMu.RUnlock()

	// 2. Native route in red beats default's leaked route (higher LOCAL_PREF 250) -> leaked into blue.
	highLP := []byte{0x40, 0x05, 0x04, 0x00, 0x00, 0x00, 0xfa}
	lowLP := []byte{0x40, 0x05, 0x04, 0x00, 0x00, 0x00, 0x64}
	rp.dispatchStructured(vrfLeakUpdateEvent(t, "", 1, 2, peerDef, nhDefault, pfxFallback, lowLP...))
	rp.dispatchStructured(vrfLeakUpdateEvent(t, "red", 2, 1, peerRed, nhRed, pfxFallback, highLP...))

	var gotBlue locrib.Path
	var foundBlue bool
	locBlue.Inspect(family.IPv4Unicast, pfxFallback, func(g locrib.PathGroup) {
		for _, p := range g.Paths {
			if p.Source == bgpProtocolID {
				gotBlue = p
				foundBlue = true
			}
		}
	})
	require.True(t, foundBlue, "native best in red must leak into blue")
	assert.Equal(t, tableRed, gotBlue.NextHopTableID)

	// Withdrawing red's native route causes red to select default's leaked route;
	// blue MUST immediately withdraw the non-native winner.
	rp.dispatchStructured(vrfLeakWithdrawEvent(t, "red", 2, 2, peerRed, pfxFallback))
	assert.True(t, locRed.Inspect(family.IPv4Unicast, pfxFallback, func(locrib.PathGroup) {}), "red retains default's leaked route")
	require.Eventually(t, func() bool {
		return !locBlue.Inspect(family.IPv4Unicast, pfxFallback, func(locrib.PathGroup) {})
	}, time.Second, 5*time.Millisecond, "blue must withdraw when red falls back to a leaked route")
}

// leakChainTables gives the default instance and red a connected route for the next
// hops of the leak chain, and answers a reader: whether table has a BGP path for
// prefix, and in which table its next hop resolves.
func leakChainTables(t *testing.T, prefix netip.Prefix, red, blue uint32) func(table uint32) (uint32, bool) {
	t.Helper()
	covers := map[uint32]netip.Prefix{
		ni.DefaultTableID: netip.MustParsePrefix("198.51.113.0/24"),
		red:               netip.MustParsePrefix("198.51.114.0/24"),
	}
	connected := redistevents.RegisterProtocol("connected")
	tables := locrib.DefaultTables()
	locs := make(map[uint32]*locrib.RIB)
	for _, table := range []uint32{ni.DefaultTableID, red, blue} {
		loc, err := tables.Table(table)
		require.NoError(t, err)
		locs[table] = loc
		if cover, ok := covers[table]; ok {
			loc.Insert(family.IPv4Unicast, cover, locrib.Path{Source: connected, Interface: "eth0", Metric: 10})
			t.Cleanup(func() { loc.Remove(family.IPv4Unicast, cover, connected, 0) })
		}
		t.Cleanup(func() { loc.Remove(family.IPv4Unicast, prefix, bgpProtocolID, 0) })
	}
	return func(table uint32) (uint32, bool) {
		var from uint32
		found := false
		locs[table].Inspect(family.IPv4Unicast, prefix, func(g locrib.PathGroup) {
			for i := range g.Paths {
				if g.Paths[i].Source == bgpProtocolID {
					from, found = g.Paths[i].NextHopTableID, true
				}
			}
		})
		return from, found
	}
}

// leakChainSections has red import from the default instance, and blue from red.
func leakChainSections(red, blue uint32) []sdk.ConfigSection {
	return vrfLeakSections(
		map[string]uint32{"red": red, "blue": blue},
		nil,
		map[string]map[string]any{
			"red":  {"from": map[string]any{"default": map[string]any{"ipv4": true}}},
			"blue": {"from": map[string]any{"red": map[string]any{"ipv4": true}}},
		},
		nil,
	)
}

// VALIDATES: an instance that is removed and configured again leaks its routes, also
// a route for a prefix that it only held as an import before.
// PREVENTS: a target that refuses the routes of the new instance as older than what
// it was told of the removed one.
func TestVRFLeakReachesTheTargetsOfAnInstanceThatCameBack(t *testing.T) {
	const (
		tableRed  = uint32(1011)
		tableBlue = uint32(1012)
	)
	prefix := netip.MustParsePrefix("10.133.0.0/24")
	nextHopTable := leakChainTables(t, prefix, tableRed, tableBlue)
	both := leakChainSections(tableRed, tableBlue)
	rp := setupTestVRFLeakPlugin(t, both)
	tx := rp.newConfigTx()

	upstream, customer := netip.MustParseAddr("192.0.2.30"), netip.MustParseAddr("192.0.2.31")
	upstreamHop := netip.MustParseAddr("198.51.113.1")
	rp.dispatchStructured(forkedPeerUp("", 1, upstream, false))
	for receipt := uint64(1); receipt <= 4; receipt++ {
		rp.dispatchStructured(vrfLeakUpdateEvent(t, "", 1, 2*receipt, upstream, upstreamHop, prefix, l3vpnWorseMED...))
		if receipt < 4 {
			rp.dispatchStructured(vrfLeakWithdrawEvent(t, "", 1, 2*receipt+1, upstream, prefix))
		}
	}
	_, found := nextHopTable(tableRed)
	require.True(t, found, "control: red must import the route of the default instance")
	_, found = nextHopTable(tableBlue)
	require.False(t, found, "control: an imported route must not be leaked again")

	without := append(vrfLeakSections(map[string]uint32{"blue": tableBlue}, nil, nil, nil),
		sdk.ConfigSection{Root: instanceRootBGP, NetworkInstance: "red", Table: tableRed, Data: "{}"})
	require.NoError(t, tx.Verify(without))
	require.NoError(t, tx.Apply())
	_, exists := rp.ribForInstance("red")
	require.False(t, exists, "control: red must be removed")
	require.NoError(t, tx.Verify(both))
	require.NoError(t, tx.Apply())

	rp.dispatchStructured(forkedPeerUp("red", 2, customer, false))
	rp.dispatchStructured(vrfLeakUpdateEvent(t, "red", 2, 1, customer, netip.MustParseAddr("198.51.114.1"), prefix))
	from, found := nextHopTable(tableBlue)
	require.True(t, found, "blue must import the route of the customer")
	require.Equal(t, tableRed, from)
}

// VALIDATES: when a session ends and its instance falls back to a route that it
// imports itself, the instances that import from it lose the route of that session.
// PREVENTS: the election after the purge from taking the fallback for a first best,
// which leaves the route of the ended session in the importing instance.
func TestVRFLeakSessionEndFallsBackToALeak(t *testing.T) {
	const (
		tableRed  = uint32(1011)
		tableBlue = uint32(1012)
	)
	prefix := netip.MustParsePrefix("10.132.0.0/24")
	nextHopTable := leakChainTables(t, prefix, tableRed, tableBlue)

	rp := setupTestVRFLeakPlugin(t, leakChainSections(tableRed, tableBlue))
	upstream, customer := netip.MustParseAddr("192.0.2.30"), netip.MustParseAddr("192.0.2.31")
	rp.dispatchStructured(forkedPeerUp("", 1, upstream, false))
	rp.dispatchStructured(forkedPeerUp("red", 2, customer, false))
	rp.dispatchStructured(vrfLeakUpdateEvent(t, "", 1, 1, upstream, netip.MustParseAddr("198.51.113.1"), prefix, l3vpnWorseMED...))
	rp.dispatchStructured(vrfLeakUpdateEvent(t, "red", 2, 1, customer, netip.MustParseAddr("198.51.114.1"), prefix))
	from, found := nextHopTable(tableBlue)
	require.True(t, found, "control: the route of the customer must reach blue")
	require.Equal(t, tableRed, from)

	rp.dispatchStructured(l3vpnPeerDown("red", 2, customer))

	from, found = nextHopTable(tableRed)
	require.True(t, found, "control: red must fall back to the route of the default instance")
	require.Equal(t, ni.DefaultTableID, from)
	_, found = nextHopTable(tableBlue)
	require.False(t, found, "blue must lose the route of the ended session")
}

// TestVRFLeakLiveReloadAndTeardown verifies live config reloads adding, updating,
// and removing import rules cleanly install, update, and withdraw leaked routes
// and maintain exact attrpool/bundle refcount balance across reloads & teardown.
func TestVRFLeakLiveReloadAndTeardown(t *testing.T) {
	const tableRed = uint32(1011)
	tables := locrib.DefaultTables()
	locDefault, err := tables.Table(ni.DefaultTableID)
	require.NoError(t, err)
	locRed, err := tables.Table(tableRed)
	require.NoError(t, err)

	connectedProto := redistevents.RegisterProtocol("connected")
	nhDefault := netip.MustParseAddr("198.51.115.1")
	coverDefault := netip.MustParsePrefix("198.51.115.0/24")
	pfxA := netip.MustParsePrefix("10.140.1.0/24")
	pfxB := netip.MustParsePrefix("10.140.2.0/24")

	locDefault.Insert(family.IPv4Unicast, coverDefault, locrib.Path{Source: connectedProto, Interface: "eth0", AdminDistance: 0, Metric: 10})
	t.Cleanup(func() {
		locDefault.Remove(family.IPv4Unicast, coverDefault, connectedProto, 0)
		locDefault.Remove(family.IPv4Unicast, pfxA, bgpProtocolID, 0)
		locDefault.Remove(family.IPv4Unicast, pfxB, bgpProtocolID, 0)
		locRed.Remove(family.IPv4Unicast, pfxA, bgpProtocolID, 0)
		locRed.Remove(family.IPv4Unicast, pfxB, bgpProtocolID, 0)
	})

	pol := map[string]any{
		"statement": map[string]any{
			"ONLY-B": map[string]any{
				"rule": map[string]any{
					"r1": map[string]any{
						"when":   map[string]any{"prefix": map[string]any{pfxB.String(): map[string]any{}}},
						"action": "accept",
					},
				},
			},
		},
	}

	// Step 1: start with NO import rules.
	s1 := vrfLeakSections(map[string]uint32{"red": tableRed}, nil, nil, pol)
	rp := setupTestVRFLeakPlugin(t, s1)
	tx := rp.newConfigTx()

	require.NoError(t, tx.Verify(s1))
	require.NoError(t, tx.Apply())

	peerDef := netip.MustParseAddr("192.0.2.40")
	rp.dispatchStructured(&rpc.StructuredEvent{NetworkInstance: "", EventType: rpc.EventKindState, PeerOwner: 1, DestinationSession: 130, PeerAddress: peerDef.String(), State: rpc.SessionStateUp})
	rp.dispatchStructured(vrfLeakUpdateEvent(t, "", 1, 1, peerDef, nhDefault, pfxA))
	rp.dispatchStructured(vrfLeakUpdateEvent(t, "", 1, 2, peerDef, nhDefault, pfxB))

	defaultMgr, ok := rp.ribForInstance("")
	require.True(t, ok)
	defaultMgr.peerMu.RLock()
	baseEntryA, ok := defaultMgr.bgpPeers[1].LookupRetained(family.IPv4Unicast, encodeCIDRNLRI(pfxA))
	defaultMgr.peerMu.RUnlock()
	require.True(t, ok)
	defer baseEntryA.Release()

	assert.False(t, locRed.Inspect(family.IPv4Unicast, pfxA, func(locrib.PathGroup) {}))
	assert.False(t, locRed.Inspect(family.IPv4Unicast, pfxB, func(locrib.PathGroup) {}))

	// Step 2: reload adding unfiltered red import from default.
	s2 := vrfLeakSections(map[string]uint32{"red": tableRed}, nil, map[string]map[string]any{
		"red": {"from": map[string]any{"default": map[string]any{"ipv4": true}}},
	}, pol)
	require.NoError(t, tx.Verify(s2))
	require.NoError(t, tx.Apply())
	assert.True(t, locRed.Inspect(family.IPv4Unicast, pfxA, func(locrib.PathGroup) {}))
	assert.True(t, locRed.Inspect(family.IPv4Unicast, pfxB, func(locrib.PathGroup) {}))

	// Step 3: reload tightening import filter to accept ONLY-B (withdraws pfxA).
	s3 := vrfLeakSections(map[string]uint32{"red": tableRed}, nil, map[string]map[string]any{
		"red": {
			"from": map[string]any{
				"default": map[string]any{
					"ipv4": map[string]any{
						"filters": []string{"ONLY-B"},
						"final":   "deny",
					},
				},
			},
		},
	}, pol)
	require.NoError(t, tx.Verify(s3))
	require.NoError(t, tx.Apply())
	assert.False(t, locRed.Inspect(family.IPv4Unicast, pfxA, func(locrib.PathGroup) {}), "pfxA must be withdrawn on reload")
	assert.True(t, locRed.Inspect(family.IPv4Unicast, pfxB, func(locrib.PathGroup) {}), "pfxB must remain leaked")

	// Step 4: reload removing red VRF tears down red cleanly and balances refcounts.
	s4 := append(vrfLeakSections(nil, nil, nil, pol),
		sdk.ConfigSection{Root: instanceRootBGP, NetworkInstance: "red", Table: tableRed, Data: "{}"},
		sdk.ConfigSection{Root: ni.ConfigRoot, Data: "{}"},
	)
	require.NoError(t, tx.Verify(s4))
	require.NoError(t, tx.Apply())
	_, redExists := rp.ribForInstance("red")
	assert.False(t, redExists)
	assert.False(t, locRed.Inspect(family.IPv4Unicast, pfxB, func(locrib.PathGroup) {}))
	require.Eventually(t, func() bool {
		return storage.Bundles.RefCount(baseEntryA.Bundle) == 3
	}, time.Second, 5*time.Millisecond, "quiescent refcount: PeerRIB pfxA + PeerRIB pfxB (shared bundle) + baseEntryA hold = 3")
}
