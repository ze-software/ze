// Design: docs/architecture/rib/unified-locrib.md -- RFC 4659 Section 3.2.1.2 IPv4-mapped IPv6 next-hop unmapping
// Related: nhresolver.go -- ResolveWithTransport unmaps ::ffff:a.b.c.d for table-254 transport lookup

package sysrib

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/rib/locrib"
)

// VALIDATES: spec-vrf-8b AC-1 / RFC 4659 Section 3.2.1.2, Section 4 --
// nhResolver.ResolveWithTransport and end-to-end sysrib VRF forwarding (both
// internal and forked placements) unmap ::ffff:a.b.c.d next hops to IPv4 for
// table-254 IGP/connected/LDP resolution, producing [ldp, vpn] stacked entries
// with IPv4 egress while leaving native IPv6 transport next hops (2001:db8::2)
// un-altered. Also covers unresolved-then-covered cascade via unmapped tracking.
// PREVENTS: ::ffff:a.b.c.d next hops failing IPv6 table-254 LPM lookup,
// missing IPv4 LDP transport labels, breaking native IPv6 transport, or
// leaking 4-in-6 gateways to FIB output validation.
func TestL3VPNIPv6OverIPv4MappedNextHopResolution(t *testing.T) {
	ids := registerLDPBindingTestProtocols(t)

	const (
		vpnLabelV4Mapped uint32 = 80010
		vpnLabelNativeV6 uint32 = 80020
		vpnLabelCascade  uint32 = 80030
		ldpLabelV4       uint32 = 24002
		srLabelV6        uint32 = 36002
	)

	mappedNH := netip.MustParseAddr("::ffff:192.0.2.2")
	unmappedNH := netip.MustParseAddr("192.0.2.2")
	nativeV6NH := netip.MustParseAddr("2001:db8::2")
	v4LinkSubnet := "172.16.10.0/24"
	v4LinkNH := netip.MustParseAddr("172.16.10.2")
	v4LoopbackFEC := "192.0.2.2/32"
	v6LinkSubnet := "2001:db8:ff::/64"
	v6LinkNH := netip.MustParseAddr("2001:db8:ff::2")
	v6LoopbackFEC := "2001:db8::2/128"

	t.Run("ResolveWithTransport unmaps ::ffff:192.0.2.2 and preserves native IPv6", func(t *testing.T) {
		rib := locrib.NewRIB()
		rib.Insert(family.IPv4Unicast, netip.MustParsePrefix(v4LinkSubnet), locrib.Path{
			Source:    ids.connected,
			Interface: "eth0",
		})
		rib.Insert(family.IPv4Unicast, netip.MustParsePrefix(v4LoopbackFEC), locrib.Path{
			Source:  ids.ospf,
			NextHop: v4LinkNH,
			Metric:  10,
		})
		rib.Insert(family.IPv6Unicast, netip.MustParsePrefix(v6LinkSubnet), locrib.Path{
			Source:    ids.connected,
			Interface: "eth1",
		})
		rib.Insert(family.IPv6Unicast, netip.MustParsePrefix(v6LoopbackFEC), locrib.Path{
			Source:  ids.ospf,
			NextHop: v6LinkNH,
			Metric:  20,
			Labels:  []uint32{srLabelV6},
		})

		resolver := newNHResolver(rib)
		ldpLookup := func(pfx netip.Prefix, nh netip.Addr) (uint32, bool) {
			if pfx == netip.MustParsePrefix(v4LoopbackFEC) && nh == v4LinkNH {
				return ldpLabelV4, true
			}
			return 0, false
		}

		resV4 := resolver.ResolveWithTransport(mappedNH, ldpLookup)
		require.True(t, resV4.Resolved)
		assert.True(t, resV4.DirectNH.Is4())
		assert.Equal(t, v4LinkNH, resV4.DirectNH)
		assert.Equal(t, "eth0", resV4.Interface)
		assert.Equal(t, uint32(10), resV4.Metric)
		assert.Equal(t, []uint32{ldpLabelV4}, resV4.TransportLabels)

		resV6 := resolver.ResolveWithTransport(nativeV6NH, ldpLookup)
		require.True(t, resV6.Resolved)
		assert.True(t, resV6.DirectNH.Is6())
		assert.False(t, resV6.DirectNH.Is4In6())
		assert.Equal(t, v6LinkNH, resV6.DirectNH)
		assert.Equal(t, "eth1", resV6.Interface)
		assert.Equal(t, uint32(20), resV6.Metric)
		assert.Equal(t, []uint32{srLabelV6}, resV6.TransportLabels)

		// Dependency tracking normalizes mapped next hops so IPv4 FEC changes
		// and cascades match tracked dependents.
		dep := nhDependent{table: l3vpnTable, prefix: netip.MustParsePrefix("2001:db8:100::/48")}
		resolver.Track(mappedNH, dep)
		assert.Equal(t, []netip.Addr{unmappedNH}, resolver.CoveredNHs(netip.MustParsePrefix(v4LoopbackFEC)))
		assert.Equal(t, []nhDependent{dep}, resolver.Dependents(mappedNH))
		assert.Equal(t, []nhDependent{dep}, resolver.Dependents(unmappedNH))
		resolver.Untrack(mappedNH, dep)
		assert.Empty(t, resolver.Dependents(unmappedNH))
	})

	t.Run("end-to-end VRF VPNv6 over ::ffff:192.0.2.2 in internal and forked placements", func(t *testing.T) {
		const vrfPrefix = "2001:db8:100::/48"
		forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
			f.insert(t, mainTable, v4LinkSubnet, locrib.Path{Source: ids.connected, Interface: "eth0"})
			f.insert(t, mainTable, v4LoopbackFEC, locrib.Path{
				Source:  ids.ospf,
				NextHop: v4LinkNH,
			})
			f.await(t, mainTable, v4LoopbackFEC, overDevice("eth0"))

			require.NoError(t, f.client.HandleEvent(makeLabelBindingEnvelope(t, mplsfib.LabelBindingBatch{
				Bindings: []mplsfib.LabelBinding{{
					Action:   mplsfib.LabelBindingAdd,
					FEC:      netip.MustParsePrefix(v4LoopbackFEC),
					PeerID:   "192.0.2.2",
					NextHops: []netip.Addr{v4LinkNH},
					Label:    ldpLabelV4,
				}},
			})))
			f.await(t, mainTable, v4LoopbackFEC, labeled(ldpLabelV4))

			f.insert(t, l3vpnTable, vrfPrefix, locrib.Path{
				Source:         ids.bgp,
				NextHop:        mappedNH,
				NextHopTableID: mainTable,
				Labels:         []uint32{vpnLabelV4Mapped},
			})
			entry := f.await(t, l3vpnTable, vrfPrefix, labeled(ldpLabelV4, vpnLabelV4Mapped))
			assert.True(t, entry.NextHop.Is4())
			assert.Equal(t, v4LinkNH, entry.NextHop)
			assert.Equal(t, "eth0", entry.Interface)
			assert.Equal(t, mainTable, entry.NextHopTableID)
		})
	})

	t.Run("end-to-end VRF VPNv6 over native 2001:db8::2 in internal and forked placements", func(t *testing.T) {
		const vrfPrefix = "2001:db8:200::/48"
		forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
			f.insert(t, mainTable, v6LinkSubnet, locrib.Path{Source: ids.connected, Interface: "eth1"})
			f.insert(t, mainTable, v6LoopbackFEC, locrib.Path{
				Source:  ids.ospf,
				NextHop: v6LinkNH,
				Labels:  []uint32{srLabelV6},
			})
			f.await(t, mainTable, v6LoopbackFEC, labeled(srLabelV6))

			f.insert(t, l3vpnTable, vrfPrefix, locrib.Path{
				Source:         ids.bgp,
				NextHop:        nativeV6NH,
				NextHopTableID: mainTable,
				Labels:         []uint32{vpnLabelNativeV6},
			})
			entry := f.await(t, l3vpnTable, vrfPrefix, labeled(srLabelV6, vpnLabelNativeV6))
			assert.True(t, entry.NextHop.Is6())
			assert.False(t, entry.NextHop.Is4In6())
			assert.Equal(t, v6LinkNH, entry.NextHop)
			assert.Equal(t, "eth1", entry.Interface)
			assert.Equal(t, mainTable, entry.NextHopTableID)
		})
	})

	t.Run("unresolved ::ffff:192.0.2.2 stays withheld until table-254 cascade", func(t *testing.T) {
		const vrfPrefix = "2001:db8:300::/48"
		forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
			f.insert(t, l3vpnTable, vrfPrefix, locrib.Path{
				Source:         ids.bgp,
				NextHop:        mappedNH,
				NextHopTableID: mainTable,
				Labels:         []uint32{vpnLabelCascade},
			})
			f.insert(t, mainTable, v4LinkSubnet, locrib.Path{Source: ids.connected, Interface: "eth0"})
			f.insert(t, mainTable, "198.51.100.254/32", locrib.Path{Source: ids.static, Interface: "eth0"})
			f.await(t, mainTable, "198.51.100.254/32", overDevice("eth0"))
			assert.Empty(t, f.published(l3vpnTable, vrfPrefix), "unresolved cross-table L3VPN route must not install before table 254 resolves")

			f.insert(t, mainTable, v4LoopbackFEC, locrib.Path{
				Source:  ids.ospf,
				NextHop: v4LinkNH,
			})
			f.await(t, mainTable, v4LoopbackFEC, overDevice("eth0"))

			require.NoError(t, f.client.HandleEvent(makeLabelBindingEnvelope(t, mplsfib.LabelBindingBatch{
				Bindings: []mplsfib.LabelBinding{{
					Action:   mplsfib.LabelBindingAdd,
					FEC:      netip.MustParsePrefix(v4LoopbackFEC),
					PeerID:   "192.0.2.2",
					NextHops: []netip.Addr{v4LinkNH},
					Label:    ldpLabelV4,
				}},
			})))

			upgraded := f.await(t, l3vpnTable, vrfPrefix, labeled(ldpLabelV4, vpnLabelCascade))
			assert.True(t, upgraded.NextHop.Is4())
			assert.Equal(t, v4LinkNH, upgraded.NextHop)
			assert.Equal(t, "eth0", upgraded.Interface)
			assert.Equal(t, mainTable, upgraded.NextHopTableID)
		})
	})
}
