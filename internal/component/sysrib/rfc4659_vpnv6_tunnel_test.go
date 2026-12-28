// Design: docs/architecture/rib/unified-locrib.md -- RFC 4659 Section 4 IPv6 VPN MPLS tunneling and next-hop resolution
// RFC: standards/rfc/short/rfc4659.md -- RFC4659-4-1, RFC4659-4-2, RFC4659-4-6, RFC4659-4-7 proof tests
// Related: sysrib.go -- crossTableL3VPNTransport, resolveMemberChecked, cascadeRecompute
// Related: nhresolver.go -- unmapNextHop, ResolveWithTransport, hopTransportLabels
// Related: ldp_binding.go -- applyLabelBindings

package sysrib

import (
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/rib/locrib"
)

const (
	rfc4659V4CoreDev = "eth0"
	rfc4659V6CoreDev = "eth1"
)

func nonWithdrawChange(entry *outgoingChange) bool {
	return entry.Action != routeaction.Withdraw
}

// VALIDATES: IPv6 VPN VRF route with a reachable table-254 backbone tunnel installs in the VRF FIB with stacked [transport, vpn] labels.
// PREVENTS: ingress PE dropping the backbone transport label when tunneling IPv6 VPN routes.
//
// RFC requirement: RFC4659-4-1 positive — IPv6 VPN VRF route with reachable backbone tunnel next hop installs in VRF FIB with backbone gateway and stacked [transport, vpn] labels.
func TestRFC4659IngressPEInstallsTunneledIPv6VPNRoute(t *testing.T) {
	ids := registerLDPBindingTestProtocols(t)
	const (
		vrfPrefix             = "2001:db8:401::/48"
		peLoopback            = "192.0.2.60/32"
		linkSubnet            = "172.16.30.0/24"
		transportLabel uint32 = 16060
		vpnLabel       uint32 = 80060
	)
	igpNH := netip.MustParseAddr("172.16.30.2")

	forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
		f.insert(t, mainTable, linkSubnet, locrib.Path{Source: ids.connected, Interface: rfc4659V4CoreDev})
		f.insert(t, mainTable, peLoopback, locrib.Path{
			Source:  ids.ospf,
			NextHop: igpNH,
			Labels:  []uint32{transportLabel},
		})
		f.await(t, mainTable, peLoopback, labeled(transportLabel))

		f.insert(t, l3vpnTable, vrfPrefix, locrib.Path{
			Source:         ids.bgp,
			NextHop:        netip.MustParseAddr("::ffff:192.0.2.60"),
			NextHopTableID: mainTable,
			Labels:         []uint32{vpnLabel},
		})
		entry := f.await(t, l3vpnTable, vrfPrefix, overDevice(rfc4659V4CoreDev))
		assert.Equal(t, []uint32{transportLabel, vpnLabel}, entry.Labels)
		assert.Equal(t, igpNH, entry.NextHop)
		assert.Equal(t, rfc4659V4CoreDev, entry.Interface)
		assert.Equal(t, mainTable, entry.NextHopTableID)
	})
}

// VALIDATES: IPv6 VPN VRF route is not installed in the VRF FIB while its egress PE next hop is absent from table 254, installs via cascade when table 254 resolves it, and is withdrawn when table 254 loses it.
// PREVENTS: unproved or stale tunneled IPv6 VPN routes programming ::ffff: next hops or remaining installed in VRF FIB without backbone PE reachability.
//
// RFC requirement: RFC4659-4-1 negative — IPv6 VPN VRF route whose egress PE next hop is unreachable in table 254 is not installed in the VRF FIB, and is withdrawn when lost.
func TestRFC4659UnreachableEgressPENotInstalledInVRFFIB(t *testing.T) {
	ids := registerLDPBindingTestProtocols(t)
	const (
		vrfPrefix             = "2001:db8:402::/48"
		peLoopback            = "192.0.2.61/32"
		linkSubnet            = "172.16.31.0/24"
		transportLabel uint32 = 16061
		vpnLabel       uint32 = 80061
	)
	igpNH := netip.MustParseAddr("172.16.31.2")

	forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
		f.insert(t, l3vpnTable, vrfPrefix, locrib.Path{
			Source:         ids.bgp,
			NextHop:        netip.MustParseAddr("::ffff:192.0.2.61"),
			NextHopTableID: mainTable,
			Labels:         []uint32{vpnLabel},
		})
		f.insert(t, mainTable, linkSubnet, locrib.Path{Source: ids.connected, Interface: rfc4659V4CoreDev})
		f.insert(t, mainTable, "198.51.100.254/32", locrib.Path{Source: ids.static, Interface: rfc4659V4CoreDev})
		f.await(t, mainTable, "198.51.100.254/32", overDevice(rfc4659V4CoreDev))

		for _, entry := range f.published(l3vpnTable, vrfPrefix) {
			assert.NotEqual(t, routeaction.Add, entry.Action, "unresolved PE loopback must emit zero RouteActionAdd into VRF FIB")
		}
		assert.Empty(t, f.published(l3vpnTable, vrfPrefix), "unresolved cross-table L3VPN route must emit no VRF FIB entry")

		f.insert(t, mainTable, peLoopback, locrib.Path{
			NextHop: igpNH,
			Labels:  []uint32{transportLabel},
		})
		f.await(t, mainTable, peLoopback, labeled(transportLabel))

		installed := f.await(t, l3vpnTable, vrfPrefix, overDevice(rfc4659V4CoreDev))
		assert.Equal(t, routeaction.Add, installed.Action)
		assert.Equal(t, []uint32{transportLabel, vpnLabel}, installed.Labels)
		assert.Equal(t, igpNH, installed.NextHop)

		f.remove(t, mainTable, peLoopback)
		waitFor(t, 5*time.Second, func() bool {
			entries := f.published(l3vpnTable, vrfPrefix)
			return len(entries) >= 2 && entries[len(entries)-1].Action == routeaction.Withdraw
		})
		entries := f.published(l3vpnTable, vrfPrefix)
		assert.Equal(t, routeaction.Withdraw, entries[len(entries)-1].Action)
	})
}

// VALIDATES: ::ffff:a.b.c.d BGP next hop unmaps to IPv4 for table-254 lookup and selects the IPv4 transport label.
// PREVENTS: IPv4-mapped IPv6 next hops failing IPv6 table-254 lookup instead of selecting IPv4 tunneling.
//
// RFC requirement: RFC4659-4-2 positive — ::ffff:a.b.c.d BGP next hop unmaps to IPv4 and selects IPv4 table-254 tunneling and IPv4 transport label.
func TestRFC4659IPv4MappedNextHopUsesIPv4Tunneling(t *testing.T) {
	ids := registerLDPBindingTestProtocols(t)
	const (
		vrfPrefix             = "2001:db8:403::/48"
		peLoopback            = "192.0.2.62/32"
		linkSubnet            = "172.16.32.0/24"
		transportLabel uint32 = 16062
		vpnLabel       uint32 = 80062
	)
	igpNH := netip.MustParseAddr("172.16.32.2")

	forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
		f.insert(t, mainTable, linkSubnet, locrib.Path{Source: ids.connected, Interface: rfc4659V4CoreDev})
		f.insert(t, mainTable, peLoopback, locrib.Path{
			Source:  ids.ospf,
			NextHop: igpNH,
			Labels:  []uint32{transportLabel},
		})
		f.await(t, mainTable, peLoopback, labeled(transportLabel))

		f.insert(t, l3vpnTable, vrfPrefix, locrib.Path{
			Source:         ids.bgp,
			NextHop:        netip.MustParseAddr("::ffff:192.0.2.62"),
			NextHopTableID: mainTable,
			Labels:         []uint32{vpnLabel},
		})
		entry := f.await(t, l3vpnTable, vrfPrefix, nonWithdrawChange)
		assert.True(t, entry.NextHop.Is4())
		assert.Equal(t, igpNH, entry.NextHop)
		assert.Equal(t, rfc4659V4CoreDev, entry.Interface)
		assert.Equal(t, []uint32{transportLabel, vpnLabel}, entry.Labels)
	})
}

// VALIDATES: native non-mapped IPv6 BGP next hops stay IPv6 and resolve via IPv6 table 254.
// PREVENTS: treating native IPv6 PE next hops as IPv4 or breaking IPv6 table-254 transport resolution.
//
// RFC requirement: RFC4659-4-2 negative — non-mapped native IPv6 BGP next hop stays IPv6 and resolves via IPv6 table 254.
func TestRFC4659NativeIPv6NextHopKeepsIPv6Tunneling(t *testing.T) {
	ids := registerLDPBindingTestProtocols(t)
	const (
		vrfPrefix             = "2001:db8:404::/48"
		peLoopback            = "2001:db8::63/128"
		linkSubnet            = "2001:db8:fe::/64"
		transportLabel uint32 = 36063
		vpnLabel       uint32 = 80063
	)
	igpNH := netip.MustParseAddr("2001:db8:fe::2")

	forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
		f.insert(t, mainTable, linkSubnet, locrib.Path{Source: ids.connected, Interface: rfc4659V6CoreDev})
		f.insert(t, mainTable, peLoopback, locrib.Path{
			Source:  ids.ospf,
			NextHop: igpNH,
			Labels:  []uint32{transportLabel},
		})
		f.await(t, mainTable, peLoopback, labeled(transportLabel))

		f.insert(t, l3vpnTable, vrfPrefix, locrib.Path{
			Source:         ids.bgp,
			NextHop:        netip.MustParseAddr("2001:db8::63"),
			NextHopTableID: mainTable,
			Labels:         []uint32{vpnLabel},
		})
		entry := f.await(t, l3vpnTable, vrfPrefix, nonWithdrawChange)
		assert.True(t, entry.NextHop.Is6())
		assert.False(t, entry.NextHop.Is4In6())
		assert.Equal(t, igpNH, entry.NextHop)
		assert.Equal(t, rfc4659V6CoreDev, entry.Interface)
		assert.Equal(t, []uint32{transportLabel, vpnLabel}, entry.Labels)
	})
}

// VALIDATES: MPLS LSP tunneling for IPv6 VPN pushes [transport, vpn] directly on the label stack with no IP/SRv6 outer header.
// PREVENTS: omitting the LSP tunnel label or attaching an SRv6/IP encapsulation header to an MPLS LSP tunnel.
//
// RFC requirement: RFC4659-4-6 positive — MPLS LSP tunneling for IPv6 VPN pushes [transport, vpn] directly on the label stack with no IP/SRv6 outer tunnel header.
func TestRFC4659MPLSTunnelPushesLabelStackDirectlyWithoutIPHeader(t *testing.T) {
	ids := registerLDPBindingTestProtocols(t)
	const (
		vrfPrefix             = "2001:db8:405::/48"
		peLoopback            = "192.0.2.64/32"
		linkSubnet            = "172.16.34.0/24"
		transportLabel uint32 = 16064
		vpnLabel       uint32 = 80064
	)
	igpNH := netip.MustParseAddr("172.16.34.2")

	forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
		f.insert(t, mainTable, linkSubnet, locrib.Path{Source: ids.connected, Interface: rfc4659V4CoreDev})
		f.insert(t, mainTable, peLoopback, locrib.Path{
			Source:  ids.ospf,
			NextHop: igpNH,
			Labels:  []uint32{transportLabel},
		})
		f.await(t, mainTable, peLoopback, labeled(transportLabel))

		f.insert(t, l3vpnTable, vrfPrefix, locrib.Path{
			Source:         ids.bgp,
			NextHop:        netip.MustParseAddr("::ffff:192.0.2.64"),
			NextHopTableID: mainTable,
			Labels:         []uint32{vpnLabel},
		})
		entry := f.await(t, l3vpnTable, vrfPrefix, overDevice(rfc4659V4CoreDev))
		assert.Equal(t, []uint32{transportLabel, vpnLabel}, entry.Labels)
		assert.False(t, entry.SRv6SID.IsValid())
		assert.Equal(t, igpNH, entry.NextHop)
	})
}

// VALIDATES: Implicit NULL backbone LSP pushes only [vpn] directly without leaking label 3 or adding IP encapsulation.
// PREVENTS: Implicit NULL label 3 entering the transport label stack or triggering IP/SRv6 encapsulation.
//
// RFC requirement: RFC4659-4-6 negative — Implicit NULL backbone LSP pushes only [vpn] directly without Implicit NULL label 3 or IP encapsulation.
func TestRFC4659ImplicitNULLBackboneLSPPushesVPNLabelOnly(t *testing.T) {
	ids := registerLDPBindingTestProtocols(t)
	const (
		vrfPrefix         = "2001:db8:406::/48"
		peLoopback        = "192.0.2.65/32"
		linkSubnet        = "172.16.35.0/24"
		vpnLabel   uint32 = 80065
	)
	igpNH := netip.MustParseAddr("172.16.35.2")

	rib := locrib.NewRIB()
	rib.Insert(family.IPv4Unicast, netip.MustParsePrefix(linkSubnet), locrib.Path{Source: ids.connected, Interface: rfc4659V4CoreDev})
	rib.Insert(family.IPv4Unicast, netip.MustParsePrefix(peLoopback), locrib.Path{
		Source:  ids.ospf,
		NextHop: igpNH,
		Labels:  []uint32{mplsImplicitNullLabel},
	})
	res := newNHResolver(rib).ResolveWithTransport(netip.MustParseAddr("::ffff:192.0.2.65"), nil)
	require.True(t, res.Resolved)
	require.Empty(t, res.TransportLabels)

	forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
		f.insert(t, mainTable, linkSubnet, locrib.Path{Source: ids.connected, Interface: rfc4659V4CoreDev})
		f.insert(t, mainTable, peLoopback, locrib.Path{
			Source:  ids.ospf,
			NextHop: igpNH,
			Labels:  []uint32{mplsImplicitNullLabel},
		})
		f.await(t, mainTable, peLoopback, overDevice(rfc4659V4CoreDev))

		f.insert(t, l3vpnTable, vrfPrefix, locrib.Path{
			Source:         ids.bgp,
			NextHop:        netip.MustParseAddr("::ffff:192.0.2.65"),
			NextHopTableID: mainTable,
			Labels:         []uint32{vpnLabel},
		})
		entry := f.await(t, l3vpnTable, vrfPrefix, overDevice(rfc4659V4CoreDev))
		assert.Equal(t, []uint32{vpnLabel}, entry.Labels)
		assert.False(t, slices.Contains(entry.Labels, mplsImplicitNullLabel))
		assert.False(t, entry.SRv6SID.IsValid())
	})
}

// VALIDATES: IPv6 VPN route over an IPv4 PE next hop with an LDP FEC binding stacks [ldp, vpn].
// PREVENTS: IPv6 VPN routes ignoring LDP FEC bindings when tunneling over an IPv4 LDP core.
//
// RFC requirement: RFC4659-4-7 positive — IPv6 VPN route over IPv4 PE next hop with LDP FEC binding stacks the LDP LSP label above the VPN label.
func TestRFC4659IPv6VPNUsesLDPEstablishedLSP(t *testing.T) {
	ids := registerLDPBindingTestProtocols(t)
	const (
		vrfPrefix         = "2001:db8:407::/48"
		peLoopback        = "192.0.2.66/32"
		linkSubnet        = "172.16.36.0/24"
		ldpLabel   uint32 = 24066
		vpnLabel   uint32 = 80066
	)
	igpNH := netip.MustParseAddr("172.16.36.2")

	forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
		f.insert(t, mainTable, linkSubnet, locrib.Path{Source: ids.connected, Interface: rfc4659V4CoreDev})
		f.insert(t, mainTable, peLoopback, locrib.Path{
			Source:  ids.ospf,
			NextHop: igpNH,
		})
		f.await(t, mainTable, peLoopback, overDevice(rfc4659V4CoreDev))

		require.NoError(t, f.client.HandleEvent(makeLabelBindingEnvelope(t, mplsfib.LabelBindingBatch{
			Bindings: []mplsfib.LabelBinding{{
				Action:   mplsfib.LabelBindingAdd,
				FEC:      netip.MustParsePrefix(peLoopback),
				PeerID:   "192.0.2.66",
				NextHops: []netip.Addr{igpNH},
				Label:    ldpLabel,
			}},
		})))
		f.await(t, mainTable, peLoopback, labeled(ldpLabel))

		f.insert(t, l3vpnTable, vrfPrefix, locrib.Path{
			Source:         ids.bgp,
			NextHop:        netip.MustParseAddr("::ffff:192.0.2.66"),
			NextHopTableID: mainTable,
			Labels:         []uint32{vpnLabel},
		})
		entry := f.await(t, l3vpnTable, vrfPrefix, overDevice(rfc4659V4CoreDev))
		assert.Equal(t, []uint32{ldpLabel, vpnLabel}, entry.Labels)
		assert.Equal(t, igpNH, entry.NextHop)
		assert.Equal(t, rfc4659V4CoreDev, entry.Interface)
	})
}

// VALIDATES: withdrawing the LDP FEC binding removes the LDP tunnel label from dependent VRF IPv6 VPN routes.
// PREVENTS: stale LDP transport labels remaining pushed on VRF IPv6 VPN routes after LDP withdrawal.
//
// RFC requirement: RFC4659-4-7 negative — withdrawing the LDP FEC binding removes the LDP tunnel label from the VRF IPv6 VPN route.
func TestRFC4659LDPBindingWithdrawalRemovesLDPTunnelLabel(t *testing.T) {
	ids := registerLDPBindingTestProtocols(t)
	const (
		vrfPrefix         = "2001:db8:408::/48"
		peLoopback        = "192.0.2.67/32"
		linkSubnet        = "172.16.37.0/24"
		ldpLabel   uint32 = 24067
		vpnLabel   uint32 = 80067
	)
	igpNH := netip.MustParseAddr("172.16.37.2")

	forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
		f.insert(t, mainTable, linkSubnet, locrib.Path{Source: ids.connected, Interface: rfc4659V4CoreDev})
		f.insert(t, mainTable, peLoopback, locrib.Path{
			Source:  ids.ospf,
			NextHop: igpNH,
		})
		f.await(t, mainTable, peLoopback, overDevice(rfc4659V4CoreDev))

		require.NoError(t, f.client.HandleEvent(makeLabelBindingEnvelope(t, mplsfib.LabelBindingBatch{
			Bindings: []mplsfib.LabelBinding{{
				Action:   mplsfib.LabelBindingAdd,
				FEC:      netip.MustParsePrefix(peLoopback),
				PeerID:   "192.0.2.67",
				NextHops: []netip.Addr{igpNH},
				Label:    ldpLabel,
			}},
		})))
		f.await(t, mainTable, peLoopback, labeled(ldpLabel))

		f.insert(t, l3vpnTable, vrfPrefix, locrib.Path{
			Source:         ids.bgp,
			NextHop:        netip.MustParseAddr("::ffff:192.0.2.67"),
			NextHopTableID: mainTable,
			Labels:         []uint32{vpnLabel},
		})
		f.await(t, l3vpnTable, vrfPrefix, labeled(ldpLabel, vpnLabel))

		require.NoError(t, f.client.HandleEvent(makeLabelBindingEnvelope(t, mplsfib.LabelBindingBatch{
			Bindings: []mplsfib.LabelBinding{{
				Action: mplsfib.LabelBindingWithdraw,
				FEC:    netip.MustParsePrefix(peLoopback),
				PeerID: "192.0.2.67",
			}},
		})))
		f.await(t, mainTable, peLoopback, labeled())
		entry := f.await(t, l3vpnTable, vrfPrefix, labeled(vpnLabel))
		assert.Equal(t, []uint32{vpnLabel}, entry.Labels)
		assert.False(t, slices.Contains(entry.Labels, ldpLabel))
	})
}
