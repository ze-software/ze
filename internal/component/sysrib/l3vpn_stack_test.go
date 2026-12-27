// Design: docs/architecture/rib/unified-locrib.md -- L3VPN [transport, vpn] label stacking in sysrib
// Related: nhresolver.go -- ResolveWithTransport collects table-254 transport labels
// Related: ldp_binding.go -- applyLabelBindings cascades table-254 bindings to VRF dependents

package sysrib

import (
	"net/netip"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/rib/locrib"
)

const l3vpnTable uint32 = 1000

// VALIDATES: spec-vrf-8a AC-2 -- a VRF route (table=1000, Labels=[80000])
// resolving through a table-254 labeled transport route (static/RSVP/OSPF-SR
// carrying [16001]) emits stacked labels [16001, 80000] outermost-first, and
// a table-254 Implicit NULL [3] transport route leaves only [80000] (or takes
// only [16001] when VPN label itself is [3]).
// PREVENTS: VRF cross-table resolution dropping underlay transport labels or
// leaking Implicit NULL 3 into the stacked label output.
func TestL3VPNStackingLabeledTransportAndImplicitNull(t *testing.T) {
	ids := registerLDPBindingTestProtocols(t)
	const vrfPrefix = "10.10.0.0/24"
	const peLoopback = "192.0.2.100/32"
	const linkSubnet = "172.16.0.0/24"

	t.Run("labeled transport stacks [transport, vpn]", func(t *testing.T) {
		forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
			f.insert(t, mainTable, linkSubnet, locrib.Path{Source: ids.connected, Interface: "eth0"})
			f.insert(t, mainTable, peLoopback, locrib.Path{
				Source:  ids.ospf,
				NextHop: netip.MustParseAddr("172.16.0.2"),
				Labels:  []uint32{16001},
			})
			f.await(t, mainTable, peLoopback, labeled(16001))

			f.insert(t, l3vpnTable, vrfPrefix, locrib.Path{
				Source:         ids.bgp,
				NextHop:        netip.MustParseAddr("192.0.2.100"),
				NextHopTableID: mainTable,
				Labels:         []uint32{80000},
			})
			entry := f.await(t, l3vpnTable, vrfPrefix, labeled(16001, 80000))
			assert.Equal(t, netip.MustParseAddr("172.16.0.2"), entry.NextHop)
			assert.Equal(t, "eth0", entry.Interface)
			assert.Equal(t, mainTable, entry.NextHopTableID)
		})
	})

	t.Run("table-254 Implicit NULL transport keeps [vpn] only", func(t *testing.T) {
		forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
			f.insert(t, mainTable, linkSubnet, locrib.Path{Source: ids.connected, Interface: "eth0"})
			f.insert(t, mainTable, peLoopback, locrib.Path{
				Source:  ids.bgp,
				NextHop: netip.MustParseAddr("172.16.0.2"),
				Labels:  []uint32{3},
			})
			f.await(t, mainTable, peLoopback, labeled())

			f.insert(t, l3vpnTable, vrfPrefix, locrib.Path{
				Source:         ids.bgp,
				NextHop:        netip.MustParseAddr("192.0.2.100"),
				NextHopTableID: mainTable,
				Labels:         []uint32{80000},
			})
			entry := f.await(t, l3vpnTable, vrfPrefix, labeled(80000))
			assert.Equal(t, netip.MustParseAddr("172.16.0.2"), entry.NextHop)
		})
	})

	t.Run("VPN Implicit NULL over labeled transport keeps [transport]", func(t *testing.T) {
		forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
			f.insert(t, mainTable, linkSubnet, locrib.Path{Source: ids.connected, Interface: "eth0"})
			f.insert(t, mainTable, peLoopback, locrib.Path{
				Source:  ids.ospf,
				NextHop: netip.MustParseAddr("172.16.0.2"),
				Labels:  []uint32{16001},
			})
			f.await(t, mainTable, peLoopback, labeled(16001))

			f.insert(t, l3vpnTable, vrfPrefix, locrib.Path{
				Source:         ids.bgp,
				NextHop:        netip.MustParseAddr("192.0.2.100"),
				NextHopTableID: mainTable,
				Labels:         []uint32{3},
			})
			f.await(t, l3vpnTable, vrfPrefix, labeled(16001))
		})
	})
}

// VALIDATES: spec-vrf-8a AC-2 -- a VRF route resolving via an unlabeled
// LDP-decoratable table-254 IGP FEC collects the peer's LDP label via
// ldpLookup and pushes [ldp_label, vpn], while a non-LDP-decoratable transport
// route (e.g. bgp) does not pick up an LDP binding.
// PREVENTS: VRF egress routes bypassing LDP transport encapsulation or wrongly
// applying LDP bindings to non-decoratable protocols.
func TestL3VPNStackingLDPTransportDecoration(t *testing.T) {
	ids := registerLDPBindingTestProtocols(t)
	const vrfPrefix = "10.20.0.0/24"
	const peLoopback = "192.0.2.101/32"
	const linkSubnet = "172.16.1.0/24"
	igpNH := netip.MustParseAddr("172.16.1.2")

	forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
		f.insert(t, mainTable, linkSubnet, locrib.Path{Source: ids.connected, Interface: "eth1"})
		f.insert(t, mainTable, peLoopback, locrib.Path{
			Source:  ids.ospf,
			NextHop: igpNH,
		})
		f.await(t, mainTable, peLoopback, overDevice("eth1"))

		require.NoError(t, f.client.HandleEvent(makeLabelBindingEnvelope(t, mplsfib.LabelBindingBatch{
			Bindings: []mplsfib.LabelBinding{{
				Action:   mplsfib.LabelBindingAdd,
				FEC:      netip.MustParsePrefix(peLoopback),
				PeerID:   "192.0.2.101",
				NextHops: []netip.Addr{igpNH},
				Label:    24001,
			}},
		})))
		f.await(t, mainTable, peLoopback, labeled(24001))

		f.insert(t, l3vpnTable, vrfPrefix, locrib.Path{
			Source:         ids.bgp,
			NextHop:        netip.MustParseAddr("192.0.2.101"),
			NextHopTableID: mainTable,
			Labels:         []uint32{80001},
		})
		entry := f.await(t, l3vpnTable, vrfPrefix, labeled(24001, 80001))
		assert.Equal(t, "eth1", entry.Interface)
	})

	// Non-LDP-decoratable protocol (bgp) in table 254 must not pick up LDP label.
	set := locrib.NewTableSet()
	mainRIB := set.Main()
	mainRIB.Insert(family.IPv4Unicast, netip.MustParsePrefix(linkSubnet), locrib.Path{Source: ids.connected, Interface: "eth1"})
	mainRIB.Insert(family.IPv4Unicast, netip.MustParsePrefix(peLoopback), locrib.Path{Source: ids.bgp, NextHop: igpNH})
	resolver := newNHResolver(mainRIB)
	resolved := resolver.ResolveWithTransport(netip.MustParseAddr("192.0.2.101"), func(pfx netip.Prefix, nh netip.Addr) (uint32, bool) {
		if pfx == netip.MustParsePrefix(peLoopback) && nh == igpNH {
			return 24001, true
		}
		return 0, false
	})
	require.True(t, resolved.Resolved)
	assert.Empty(t, resolved.TransportLabels)
}

// VALIDATES: spec-vrf-8a AC-2 -- multi-hop recursive transport resolution
// stacks labels outermost-first ([outer_igp_ldp, mid_bgp_lu, vpn]), including
// when the terminal hop is OnLink with an LDP binding.
// PREVENTS: inner/outer label inversion in multi-hop hierarchical LSPs (H-LSP /
// BGP-LU over LDP).
func TestL3VPNStackingMultiHopOrder(t *testing.T) {
	ids := registerLDPBindingTestProtocols(t)
	const (
		vrfPrefix   = "10.30.0.0/24"
		bgpLUPrefix = "192.0.2.200/32"
		igpPrefix   = "10.0.0.2/32"
		linkSubnet  = "172.16.2.0/24"
	)
	igpLinkNH := netip.MustParseAddr("172.16.2.2")

	t.Run("ResolveWithTransport outermost-first unit", func(t *testing.T) {
		rib := locrib.NewRIB()
		rib.Insert(family.IPv4Unicast, netip.MustParsePrefix(linkSubnet), locrib.Path{Source: ids.connected, Interface: "eth2"})
		rib.Insert(family.IPv4Unicast, netip.MustParsePrefix(igpPrefix), locrib.Path{Source: ids.ospf, NextHop: igpLinkNH})
		rib.Insert(family.IPv4Unicast, netip.MustParsePrefix(bgpLUPrefix), locrib.Path{
			Source:  ids.bgp,
			NextHop: netip.MustParseAddr("10.0.0.2"),
			Labels:  []uint32{20001, 20002},
		})
		resolver := newNHResolver(rib)
		res := resolver.ResolveWithTransport(netip.MustParseAddr("192.0.2.200"), func(pfx netip.Prefix, nh netip.Addr) (uint32, bool) {
			if pfx == netip.MustParsePrefix(igpPrefix) && nh == igpLinkNH {
				return 16055, true
			}
			return 0, false
		})
		require.True(t, res.Resolved)
		assert.Equal(t, []uint32{16055, 20001, 20002}, res.TransportLabels)

		// Terminal OnLink hop must also contribute its label before returning.
		ribOnLink := locrib.NewRIB()
		ribOnLink.Insert(family.IPv4Unicast, netip.MustParsePrefix(igpPrefix), locrib.Path{
			Source:    ids.ospf,
			NextHop:   igpLinkNH,
			Interface: "eth2",
			OnLink:    true,
		})
		ribOnLink.Insert(family.IPv4Unicast, netip.MustParsePrefix(bgpLUPrefix), locrib.Path{
			Source:  ids.bgp,
			NextHop: netip.MustParseAddr("10.0.0.2"),
			Labels:  []uint32{20001},
		})
		resOnLink := newNHResolver(ribOnLink).ResolveWithTransport(netip.MustParseAddr("192.0.2.200"), func(pfx netip.Prefix, nh netip.Addr) (uint32, bool) {
			if pfx == netip.MustParsePrefix(igpPrefix) && nh == igpLinkNH {
				return 16099, true
			}
			return 0, false
		})
		require.True(t, resOnLink.Resolved)
		assert.True(t, resOnLink.OnLink)
		assert.Equal(t, []uint32{16099, 20001}, resOnLink.TransportLabels)
	})

	t.Run("end-to-end multi-hop [outer_igp_ldp, mid_bgp_lu, vpn]", func(t *testing.T) {
		forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
			f.insert(t, mainTable, linkSubnet, locrib.Path{Source: ids.connected, Interface: "eth2"})
			f.insert(t, mainTable, igpPrefix, locrib.Path{Source: ids.ospf, NextHop: igpLinkNH})
			f.insert(t, mainTable, bgpLUPrefix, locrib.Path{
				Source:  ids.bgp,
				NextHop: netip.MustParseAddr("10.0.0.2"),
				Labels:  []uint32{20001},
			})
			f.await(t, mainTable, igpPrefix, overDevice("eth2"))
			f.await(t, mainTable, bgpLUPrefix, labeled(20001))

			require.NoError(t, f.client.HandleEvent(makeLabelBindingEnvelope(t, mplsfib.LabelBindingBatch{
				Bindings: []mplsfib.LabelBinding{{
					Action:   mplsfib.LabelBindingAdd,
					FEC:      netip.MustParsePrefix(igpPrefix),
					PeerID:   "10.0.0.2",
					NextHops: []netip.Addr{igpLinkNH},
					Label:    16055,
				}},
			})))
			f.await(t, mainTable, igpPrefix, labeled(16055))

			f.insert(t, l3vpnTable, vrfPrefix, locrib.Path{
				Source:         ids.bgp,
				NextHop:        netip.MustParseAddr("192.0.2.200"),
				NextHopTableID: mainTable,
				Labels:         []uint32{80002},
			})
			entry := f.await(t, l3vpnTable, vrfPrefix, labeled(16055, 20001, 80002))
			assert.Equal(t, igpLinkNH, entry.NextHop)
		})
	})
}

// VALIDATES: spec-vrf-8a AC-2 -- when [transport..., vpn...] exceeds
// mplsfib.MaxLabelStack, sysrib refuses the overflowing primary/member without
// truncating (fibEntry returns fibForbidden when no usable ECMP member exists,
// drops overflowing ECMP members, and promotes a usable ECMP member).
// PREVENTS: silent label stack truncation or kernel/VPP netlink failures from
// stacks deeper than MaxLabelStack.
func TestL3VPNStackingOverflowRefusedWithoutTruncating(t *testing.T) {
	ids := registerLDPBindingTestProtocols(t)
	set := locrib.NewTableSet()
	mainRIB := set.Main()

	linkSubnet := netip.MustParsePrefix("172.16.3.0/24")
	mainRIB.Insert(family.IPv4Unicast, linkSubnet, locrib.Path{Source: ids.connected, Interface: "eth3"})

	fullStack := make([]uint32, mplsfib.MaxLabelStack)
	for i := range fullStack {
		fullStack[i] = uint32(10000 + i)
	}
	deepNH := netip.MustParseAddr("192.0.2.210")
	shortNH := netip.MustParseAddr("192.0.2.211")
	mainRIB.Insert(family.IPv4Unicast, netip.MustParsePrefix("192.0.2.210/32"), locrib.Path{
		Source:  ids.bgp,
		NextHop: netip.MustParseAddr("172.16.3.2"),
		Labels:  fullStack,
	})
	mainRIB.Insert(family.IPv4Unicast, netip.MustParsePrefix("192.0.2.211/32"), locrib.Path{
		Source:  ids.bgp,
		NextHop: netip.MustParseAddr("172.16.3.3"),
		Labels:  []uint32{16002},
	})

	s := newSysRIB()
	s.resolvers.Store(localNHResolvers(set))

	vrfPfx := netip.MustParsePrefix("10.40.0.0/24")
	key := prefixKey{table: l3vpnTable, family: family.IPv4Unicast, prefix: vrfPfx}

	// Single overflowing primary (16 transport + 1 VPN = 17 > MaxLabelStack) is refused cleanly.
	s.mu.Lock()
	s.routes[key] = map[string]*protocolRoute{
		"bgp": {
			protocol:     "bgp",
			nextHop:      deepNH,
			nextHopTable: mainTable,
			priority:     20,
			labels:       []uint32{80003},
		},
	}
	s.best[key] = s.routes[key]["bgp"]
	_, verdict := s.fibEntry(key, s.best[key])
	s.mu.Unlock()
	assert.Equal(t, fibForbidden, verdict, "overflowing primary must be refused (fibForbidden), never truncated")

	// Exactly MaxLabelStack (15 transport + 1 VPN = 16) is accepted.
	s.mu.Lock()
	mainRIB.Insert(family.IPv4Unicast, netip.MustParsePrefix("192.0.2.210/32"), locrib.Path{
		Source:  ids.bgp,
		NextHop: netip.MustParseAddr("172.16.3.2"),
		Labels:  fullStack[:mplsfib.MaxLabelStack-1],
	})
	entryExact, verdictExact := s.fibEntry(key, s.best[key])
	s.mu.Unlock()
	assert.Equal(t, fibProved, verdictExact)
	assert.Len(t, entryExact.Labels, mplsfib.MaxLabelStack)

	// Restore 16-label transport (17 total) alongside a valid 1-label ECMP member:
	// overflowing primary promotes the valid member; valid primary drops overflowing ECMP member.
	mainRIB.Insert(family.IPv4Unicast, netip.MustParsePrefix("192.0.2.210/32"), locrib.Path{
		Source:  ids.bgp,
		NextHop: netip.MustParseAddr("172.16.3.2"),
		Labels:  fullStack,
	})
	s.mu.Lock()
	s.routes[key]["bgp"].ecmpNextHops = []locrib.NextHop{{Addr: shortNH}}
	entryPromoted, verdictPromoted := s.fibEntry(key, s.best[key])
	s.mu.Unlock()
	assert.Equal(t, fibProved, verdictPromoted)
	assert.Equal(t, []uint32{16002, 80003}, entryPromoted.Labels)
	assert.Empty(t, entryPromoted.ECMPPaths)

	s.mu.Lock()
	s.routes[key]["bgp"].nextHop = shortNH
	s.routes[key]["bgp"].ecmpNextHops = []locrib.NextHop{{Addr: deepNH}}
	entryFiltered, verdictFiltered := s.fibEntry(key, s.best[key])
	s.mu.Unlock()
	assert.Equal(t, fibProved, verdictFiltered)
	assert.Equal(t, []uint32{16002, 80003}, entryFiltered.Labels)
	assert.Empty(t, entryFiltered.ECMPPaths, "overflowing ECMP member must be dropped without truncating")
}

// VALIDATES: spec-vrf-8a AC-2 -- dynamic LDP binding add, label change, and
// withdraw cascade through applyLabelBindings to dependent VRF routes (both
// direct table-254 IGP covers and multi-hop BGP-LU -> IGP FEC chains) without
// double-emitting the direct table-254 FEC route.
// PREVENTS: stale LDP transport labels remaining on VRF routes after LDP
// binding events.
func TestL3VPNStackingDynamicLDPCascade(t *testing.T) {
	ids := registerLDPBindingTestProtocols(t)
	set := locrib.NewTableSet()
	mainRIB := set.Main()

	linkSubnet := netip.MustParsePrefix("172.16.4.0/24")
	igpFEC := netip.MustParsePrefix("10.0.0.4/32")
	bgpLUPfx := netip.MustParsePrefix("192.0.2.220/32")
	vrfDirectPfx := netip.MustParsePrefix("10.50.0.0/24")
	vrfMultiHopPfx := netip.MustParsePrefix("10.51.0.0/24")
	igpLinkNH := netip.MustParseAddr("172.16.4.2")

	mainRIB.Insert(family.IPv4Unicast, linkSubnet, locrib.Path{Source: ids.connected, Interface: "eth4"})
	mainRIB.Insert(family.IPv4Unicast, igpFEC, locrib.Path{Source: ids.ospf, NextHop: igpLinkNH})
	mainRIB.Insert(family.IPv4Unicast, bgpLUPfx, locrib.Path{
		Source:  ids.bgp,
		NextHop: netip.MustParseAddr("10.0.0.4"),
		Labels:  []uint32{20010},
	})

	s := newSysRIB()
	s.resolvers.Store(localNHResolvers(set))

	applySelected := func(table uint32, pfx netip.Prefix, path locrib.Path) {
		t.Helper()
		prepared, err := prepareRouteViewSelected(&locrib.Change{
			TableID: table,
			Kind:    locrib.ChangeAdd,
			Family:  family.IPv4Unicast,
			Prefix:  pfx,
			Best:    path,
		})
		require.NoError(t, err)
		_, err = s.applySelectedBatch([]routeViewSelectedChange{prepared})
		require.NoError(t, err)
	}

	applySelected(mainTable, igpFEC, locrib.Path{Source: ids.ospf, AdminDistance: 110, NextHop: igpLinkNH})
	applySelected(mainTable, bgpLUPfx, locrib.Path{
		Source:        ids.bgp,
		AdminDistance: 20,
		NextHop:       netip.MustParseAddr("10.0.0.4"),
		Labels:        []uint32{20010},
	})
	applySelected(l3vpnTable, vrfDirectPfx, locrib.Path{
		Source:         ids.bgp,
		AdminDistance:  20,
		NextHop:        netip.MustParseAddr("10.0.0.4"),
		NextHopTableID: networkinstance.DefaultTableID,
		Labels:         []uint32{80010},
	})
	applySelected(l3vpnTable, vrfMultiHopPfx, locrib.Path{
		Source:         ids.bgp,
		AdminDistance:  20,
		NextHop:        netip.MustParseAddr("192.0.2.220"),
		NextHopTableID: networkinstance.DefaultTableID,
		Labels:         []uint32{80011},
	})

	findChanges := func(changes []outgoingChange, table uint32, pfx netip.Prefix) []outgoingChange {
		var out []outgoingChange
		for i := range changes {
			if changes[i].TableID == table && changes[i].Prefix == pfx {
				out = append(out, changes[i])
			}
		}
		return out
	}

	// 1. Add LDP binding 16100 -> table-254 FEC (once), direct VRF [16100, 80010], multi-hop VRF [16100, 20010, 80011].
	changes := s.applyLabelBindings([]mplsfib.LabelBindingBatch{{
		Bindings: []mplsfib.LabelBinding{{
			Action:   mplsfib.LabelBindingAdd,
			FEC:      igpFEC,
			PeerID:   "10.0.0.4",
			NextHops: []netip.Addr{igpLinkNH},
			Label:    16100,
		}},
	}})[family.IPv4Unicast]

	mainChanges := findChanges(changes, mainTable, igpFEC)
	require.Len(t, mainChanges, 1, "direct table-254 FEC must be emitted once, never duplicated")
	assert.Equal(t, routeaction.Update, mainChanges[0].Action)
	assert.Equal(t, []uint32{16100}, mainChanges[0].Labels)

	vrfDirect := findChanges(changes, l3vpnTable, vrfDirectPfx)
	require.Len(t, vrfDirect, 1)
	assert.Equal(t, routeaction.Update, vrfDirect[0].Action)
	assert.Equal(t, []uint32{16100, 80010}, vrfDirect[0].Labels)

	vrfMulti := findChanges(changes, l3vpnTable, vrfMultiHopPfx)
	require.Len(t, vrfMulti, 1)
	assert.Equal(t, routeaction.Update, vrfMulti[0].Action)
	assert.Equal(t, []uint32{16100, 20010, 80011}, vrfMulti[0].Labels)

	// 2. Relabel 16100 -> 16200 updates both VRF routes cleanly.
	changes = s.applyLabelBindings([]mplsfib.LabelBindingBatch{{
		Bindings: []mplsfib.LabelBinding{{
			Action:   mplsfib.LabelBindingAdd,
			FEC:      igpFEC,
			PeerID:   "10.0.0.4",
			NextHops: []netip.Addr{igpLinkNH},
			Label:    16200,
		}},
	}})[family.IPv4Unicast]

	assert.Equal(t, []uint32{16200}, findChanges(changes, mainTable, igpFEC)[0].Labels)
	assert.Equal(t, []uint32{16200, 80010}, findChanges(changes, l3vpnTable, vrfDirectPfx)[0].Labels)
	assert.Equal(t, []uint32{16200, 20010, 80011}, findChanges(changes, l3vpnTable, vrfMultiHopPfx)[0].Labels)

	// 3. Withdraw LDP binding restores plain [80010] and [20010, 80011] without withdrawing routes.
	changes = s.applyLabelBindings([]mplsfib.LabelBindingBatch{{
		Bindings: []mplsfib.LabelBinding{{
			Action: mplsfib.LabelBindingWithdraw,
			FEC:    igpFEC,
			PeerID: "10.0.0.4",
		}},
	}})[family.IPv4Unicast]

	mainWithdraw := findChanges(changes, mainTable, igpFEC)
	require.Len(t, mainWithdraw, 1)
	assert.Equal(t, routeaction.Update, mainWithdraw[0].Action)
	assert.Empty(t, mainWithdraw[0].Labels)

	vrfDirectWithdraw := findChanges(changes, l3vpnTable, vrfDirectPfx)
	require.Len(t, vrfDirectWithdraw, 1)
	assert.Equal(t, routeaction.Update, vrfDirectWithdraw[0].Action)
	assert.Equal(t, []uint32{80010}, vrfDirectWithdraw[0].Labels)

	vrfMultiWithdraw := findChanges(changes, l3vpnTable, vrfMultiHopPfx)
	require.Len(t, vrfMultiWithdraw, 1)
	assert.Equal(t, routeaction.Update, vrfMultiWithdraw[0].Action)
	assert.True(t, slices.Equal([]uint32{20010, 80011}, vrfMultiWithdraw[0].Labels))
}
