package redistribute

import (
	"context"
	"net/netip"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/family"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/routeinstall"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

type fakeRouteInstallClient struct {
	mu        sync.Mutex
	installed []rpc.RouteInstallEntry
	removed   []rpc.RouteRemoveEntry
}

func (f *fakeRouteInstallClient) RouteInstall(_ context.Context, routes []rpc.RouteInstallEntry) (uint32, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.installed = append(f.installed, routes...)
	return uint32(len(routes)), nil
}

func (f *fakeRouteInstallClient) RouteRemove(_ context.Context, routes []rpc.RouteRemoveEntry) (uint32, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removed = append(f.removed, routes...)
	return uint32(len(routes)), nil
}

func (f *fakeRouteInstallClient) Close() error { return nil }

var _ routeinstall.Client = (*fakeRouteInstallClient)(nil)

func parseSectionsWithRedBGP(t *testing.T, cfgText string) []sdk.ConfigSection {
	t.Helper()
	tree, err := config.ParseTreeWithYANG(cfgText, nil)
	require.NoError(t, err)
	pm := tree.ToPluginMap()
	if netMap, ok := pm[ni.ConfigRoot].(map[string]any); ok {
		if instMap, ok := netMap[ni.InstanceListKey].(map[string]any); ok {
			if redMap, ok := instMap["red"].(map[string]any); ok {
				redMap["bgp"] = map[string]any{"router-id": "192.0.2.1"}
			}
		}
	}
	sections, err := config.BuildPluginConfigSections(pm, registry.ConfigSectionRootsOf(Name))
	require.NoError(t, err)
	return sections
}

// VALIDATES: spec-vrf-6-redistribution AC-1 -- cross-instance EventBus leaking
// validates config rules, compiles per-family policy chains, installs accepted
// routes into target Loc-RIBs (both in-process TableSet and forked
// routeinstall.NewForTable) keyed by ("vrf-leak", (sourceTable<<16)|origProto)
// with NextHopTableID = sourceTable and source DistanceOverride, rejects
// NextHopTableID != 0 to block transitive re-leaking, skips BGP when target
// has BGP configured, and cleans up on removal, reload, and stop.
func TestCrossInstanceImportPolicyAndTable(t *testing.T) {
	restoreGlobal(t)
	t.Cleanup(redistevents.PreserveForTest())
	t.Cleanup(instanceLeaks.resetDefaultTables)

	staticID := redistevents.RegisterProtocol("static", redistevents.NoDrain("test"))
	connID := redistevents.RegisterProtocol("connected", redistevents.NoDrain("test"))
	bgpID := redistevents.RegisterProtocol("bgp", redistevents.DrainedBy("bgp"))
	vrfLeakID := redistevents.RegisterVRFLeakProtocol()

	const baseCfg = `
policy {
	statement ALLOW-TAG-100 {
		rule r1 {
			when { tag [ 100 ]; }
			action accept;
		}
		default deny;
	}
}
	network {
		instance red {
			table 1001;
			import {
				from default {
					ipv4 {
						filters [ ALLOW-TAG-100 ];
						final deny;
					}
					ipv6;
				}
			}
		}
		instance blue {
			table 1002;
			import {
				from default {
					ipv4;
				}
				from red {
					ipv4;
				}
			}
		}
	}
	`
	sections := parseSectionsWithRedBGP(t, baseCfg)
	require.NoError(t, verifyRedistributeConfig(sections))

	ts := locrib.NewTableSet()
	instanceLeaks.setTableSet(ts)
	state := &ruleState{}
	require.NoError(t, state.configure(sections))

	// Static IPv4 tag=100 from default (254) leaks into red (1001) and blue (1002);
	// static IPv4 tag=999 leaks only into blue (1002) (red's chain denies it).
	pfxAllow := netip.MustParsePrefix("10.1.0.0/24")
	pfxDeny := netip.MustParsePrefix("10.2.0.0/24")
	nh := netip.MustParseAddr("192.0.2.254")
	staticBatch := &redistevents.RouteChangeBatch{
		Protocol: staticID,
		AFI:      uint16(family.AFIIPv4),
		SAFI:     uint8(family.SAFIUnicast),
		Entries: []redistevents.RouteChangeEntry{
			{
				Action:              redistevents.ActionAdd,
				Prefix:              pfxAllow,
				NextHop:             nh,
				Table:               ni.DefaultTableID,
				Tag:                 100,
				HasDistanceOverride: true,
				DistanceOverride:    12,
				Metric:              5,
			},
			{
				Action:  redistevents.ActionAdd,
				Prefix:  pfxDeny,
				NextHop: nh,
				Table:   ni.DefaultTableID,
				Tag:     999,
			},
			// Entry already carrying NextHopTableID != 0 must not transitively re-leak.
			{
				Action:         redistevents.ActionAdd,
				Prefix:         netip.MustParsePrefix("10.99.0.0/24"),
				NextHop:        nh,
				Table:          1001,
				NextHopTableID: ni.DefaultTableID,
			},
		},
	}
	handleBatch(t.Context(), map[redistevents.ProtocolID]bool{}, staticBatch)

	redRIB, ok := ts.Lookup(1001)
	require.True(t, ok)
	bestAllow, hasAllow := redRIB.Best(family.IPv4Unicast, pfxAllow)
	require.True(t, hasAllow)
	assert.Equal(t, vrfLeakID, bestAllow.Source)
	assert.Equal(t, (ni.DefaultTableID<<16)|uint32(staticID), bestAllow.Instance)
	assert.Equal(t, ni.DefaultTableID, bestAllow.NextHopTableID)
	assert.Equal(t, nh, bestAllow.NextHop)
	assert.True(t, bestAllow.HasDistanceOverride)
	assert.Equal(t, uint8(12), bestAllow.DistanceOverride)
	assert.Equal(t, uint8(12), bestAllow.AdminDistance)
	assert.True(t, bestAllow.HasTag)
	assert.Equal(t, uint32(100), bestAllow.Tag)

	_, hasDenyInRed := redRIB.Best(family.IPv4Unicast, pfxDeny)
	assert.False(t, hasDenyInRed, "ALLOW-TAG-100 must reject tag 999 in red")

	blueRIB, ok := ts.Lookup(1002)
	require.True(t, ok)
	_, hasDenyInBlue := blueRIB.Best(family.IPv4Unicast, pfxDeny)
	assert.True(t, hasDenyInBlue, "blue accepts all IPv4 from default")
	_, hasTransitive := blueRIB.Best(family.IPv4Unicast, netip.MustParsePrefix("10.99.0.0/24"))
	assert.False(t, hasTransitive, "entries with NextHopTableID != 0 must not transitively leak")

	// Connected route without DistanceOverride inherits AD=5.
	connPrefix := netip.MustParsePrefix("198.51.100.0/24")
	handleBatch(t.Context(), map[redistevents.ProtocolID]bool{}, &redistevents.RouteChangeBatch{
		Protocol: connID,
		AFI:      uint16(family.AFIIPv4),
		SAFI:     uint8(family.SAFIUnicast),
		Entries: []redistevents.RouteChangeEntry{
			{Action: redistevents.ActionAdd, Prefix: connPrefix, Table: ni.DefaultTableID},
		},
	})
	bestConn, hasConn := blueRIB.Best(family.IPv4Unicast, connPrefix)
	require.True(t, hasConn)
	assert.Equal(t, uint8(5), bestConn.AdminDistance)
	assert.Equal(t, ni.DefaultTableID, bestConn.NextHopTableID)

	// EventBus BGP entry skips red (which runs BGP -> Phase 5 Option B2) but
	// leaks into blue (which has no BGP configured) at AD=20 for eBGP.
	bgpPrefix := netip.MustParsePrefix("203.0.113.0/24")
	handleBatch(t.Context(), map[redistevents.ProtocolID]bool{}, &redistevents.RouteChangeBatch{
		Protocol: bgpID,
		AFI:      uint16(family.AFIIPv4),
		SAFI:     uint8(family.SAFIUnicast),
		Entries: []redistevents.RouteChangeEntry{
			{
				Action:   redistevents.ActionAdd,
				Prefix:   bgpPrefix,
				NextHop:  nh,
				Table:    ni.DefaultTableID,
				Tag:      100,
				BGPClass: redistevents.BGPClassExternal,
			},
		},
	})
	_, hasBGPInRed := redRIB.Best(family.IPv4Unicast, bgpPrefix)
	assert.False(t, hasBGPInRed, "EventBus BGP leak must skip target instances running BGP")
	bestBGPInBlue, hasBGPInBlue := blueRIB.Best(family.IPv4Unicast, bgpPrefix)
	require.True(t, hasBGPInBlue, "EventBus BGP leak must enter target instances without BGP")
	assert.Equal(t, uint8(20), bestBGPInBlue.AdminDistance)

	// IPv6 route enters red via empty `ipv6;` container.
	v6Prefix := netip.MustParsePrefix("2001:db8:1::/48")
	handleBatch(t.Context(), map[redistevents.ProtocolID]bool{}, &redistevents.RouteChangeBatch{
		Protocol: staticID,
		AFI:      uint16(family.AFIIPv6),
		SAFI:     uint8(family.SAFIUnicast),
		Entries: []redistevents.RouteChangeEntry{
			{Action: redistevents.ActionAdd, Prefix: v6Prefix, NextHop: netip.MustParseAddr("2001:db8::1"), Table: ni.DefaultTableID},
		},
	})
	_, hasV6InRed := redRIB.Best(family.IPv6Unicast, v6Prefix)
	assert.True(t, hasV6InRed)

	// ActionRemove withdraws cleanly.
	handleBatch(t.Context(), map[redistevents.ProtocolID]bool{}, &redistevents.RouteChangeBatch{
		Protocol: staticID,
		AFI:      uint16(family.AFIIPv4),
		SAFI:     uint8(family.SAFIUnicast),
		Entries: []redistevents.RouteChangeEntry{
			{Action: redistevents.ActionRemove, Prefix: pfxAllow, Table: ni.DefaultTableID},
		},
	})
	_, hasAllowAfterRemove := redRIB.Best(family.IPv4Unicast, pfxAllow)
	assert.False(t, hasAllowAfterRemove)

	// Live reload removing blue's import withdraws leaked routes from blue.
	const narrowedCfg = `
policy {
	statement ALLOW-TAG-100 {
		rule r1 {
			when { tag [ 100 ]; }
			action accept;
		}
		default deny;
	}
}
network {
	instance red {
		table 1001;
		import {
			from default {
				ipv4 {
					filters [ ALLOW-TAG-100 ];
					final deny;
				}
				ipv6;
			}
		}
	}
	instance blue {
		table 1002;
	}
}
`
	narrowedSections := parseSectionsWithRedBGP(t, narrowedCfg)
	require.NoError(t, state.verify(narrowedSections))
	require.NoError(t, state.apply())
	_, hasBlueAfterReload := blueRIB.Best(family.IPv4Unicast, pfxDeny)
	assert.False(t, hasBlueAfterReload, "live reload removing import must withdraw leaked routes")

	// Stop withdraws remaining in-process leaked routes.
	instanceLeaks.withdrawLocalPaths()
	_, hasV6AfterStop := redRIB.Best(family.IPv6Unicast, v6Prefix)
	assert.False(t, hasV6AfterStop, "stop must withdraw in-process leaked paths")
}

func TestCrossInstanceImportForkedFallbackAndReplay(t *testing.T) {
	restoreGlobal(t)
	t.Cleanup(redistevents.PreserveForTest())
	t.Cleanup(instanceLeaks.resetDefaultTables)
	setReplayCoordinator(nil)
	t.Cleanup(func() { setReplayCoordinator(nil) })

	staticID := redistevents.RegisterProtocol("static", redistevents.NoDrain("test"))
	vrfLeakID := redistevents.RegisterVRFLeakProtocol()

	const cfgText = `
network {
	instance red {
		table 1001;
		import {
			from default {
				ipv4;
			}
		}
	}
}
`
	tree, err := config.ParseTreeWithYANG(cfgText, nil)
	require.NoError(t, err)
	sections, err := config.BuildPluginConfigSections(tree.ToPluginMap(), registry.ConfigSectionRootsOf(Name))
	require.NoError(t, err)
	state := &ruleState{}
	require.NoError(t, state.configure(sections))

	client := &fakeRouteInstallClient{}
	instanceLeaks.setTableSet(nil)
	instanceLeaks.setRuntime(t.Context(), client)

	bus := newTestBus()
	coord := newReplayCoordinator()
	setReplayCoordinator(coord)
	var emitted []*redistevents.RouteChangeBatch
	redistevents.ReplayRequestEvent.Subscribe(bus, func(req *redistevents.ReplayRequest) {
		b := &redistevents.RouteChangeBatch{
			Protocol: staticID,
			AFI:      uint16(family.AFIIPv4),
			SAFI:     uint8(family.SAFIUnicast),
			ReplayID: req.ReplayID,
			Entries: []redistevents.RouteChangeEntry{
				{
					Action:              redistevents.ActionAdd,
					Prefix:              netip.MustParsePrefix("10.20.0.0/24"),
					NextHop:             netip.MustParseAddr("192.0.2.9"),
					Table:               ni.DefaultTableID,
					HasDistanceOverride: true,
					DistanceOverride:    15,
				},
			},
		}
		emitted = append(emitted, b)
		handleBatch(t.Context(), map[redistevents.ProtocolID]bool{}, b)
	})

	id, fired := coord.onInstanceImportReplay(bus)
	require.True(t, fired)
	require.NotZero(t, id)
	require.Len(t, emitted, 1)

	client.mu.Lock()
	require.Len(t, client.installed, 1)
	inst := client.installed[0]
	client.mu.Unlock()

	assert.Equal(t, redistevents.ProtocolName(vrfLeakID), inst.Protocol)
	assert.Equal(t, uint32(1001), inst.TableID)
	assert.Equal(t, ni.DefaultTableID, inst.NextHopTableID)
	assert.Equal(t, (ni.DefaultTableID<<16)|uint32(staticID), inst.Instance)
	require.NotNil(t, inst.DistanceOverride)
	assert.Equal(t, uint8(15), *inst.DistanceOverride)

	// Incremental remove flushes RouteRemove over forked client.
	handleBatch(t.Context(), map[redistevents.ProtocolID]bool{}, &redistevents.RouteChangeBatch{
		Protocol: staticID,
		AFI:      uint16(family.AFIIPv4),
		SAFI:     uint8(family.SAFIUnicast),
		Entries: []redistevents.RouteChangeEntry{
			{
				Action: redistevents.ActionRemove,
				Prefix: netip.MustParsePrefix("10.20.0.0/24"),
				Table:  ni.DefaultTableID,
			},
		},
	})
	client.mu.Lock()
	require.Len(t, client.removed, 1)
	rem := client.removed[0]
	client.mu.Unlock()
	assert.Equal(t, redistevents.ProtocolName(vrfLeakID), rem.Protocol)
	assert.Equal(t, uint32(1001), rem.TableID)
	assert.Equal(t, (ni.DefaultTableID<<16)|uint32(staticID), rem.Instance)
}
