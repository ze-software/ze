// Design: docs/architecture/rib/unified-locrib.md -- RFC 4364 Section 4.3.2 LDP transport label stacking for L3VPN
// RFC: standards/rfc/short/rfc4364.md -- RFC4364-4.3.2-1 proof tests
// Related: sysrib.go -- crossTableL3VPNTransport and resolveMemberChecked
// Related: nhresolver.go -- ResolveWithTransport

package sysrib

import (
	"net/netip"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/rib/locrib"
)

const rfc4364CoreDev = "eth0"

// VALIDATES: cross-table L3VPN VRF route resolves PE next hop through an LDP FEC binding and stacks [ldp, vpn] labels.
// PREVENTS: VRF VPN routes missing the outer LDP transport label when forwarded across an MPLS core.
//
// RFC requirement: RFC4364-4.3.2-1 positive — cross-table L3VPN VRF route resolves PE next hop through LDP FEC binding and stacks [ldp, vpn] MPLS labels.
func TestRFC4364CrossTableL3VPNStacksLDPTransportLabel(t *testing.T) {
	ids := registerLDPBindingTestProtocols(t)
	const (
		vrfPrefix         = "10.100.0.0/24"
		peLoopback        = "192.0.2.50/32"
		linkSubnet        = "172.16.20.0/24"
		ldpLabel   uint32 = 24050
		vpnLabel   uint32 = 80050
	)
	igpNH := netip.MustParseAddr("172.16.20.2")

	forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
		f.insert(t, mainTable, linkSubnet, locrib.Path{Source: ids.connected, Interface: rfc4364CoreDev})
		f.insert(t, mainTable, peLoopback, locrib.Path{
			Source:  ids.ospf,
			NextHop: igpNH,
		})
		f.await(t, mainTable, peLoopback, overDevice(rfc4364CoreDev))

		require.NoError(t, f.client.HandleEvent(makeLabelBindingEnvelope(t, mplsfib.LabelBindingBatch{
			Bindings: []mplsfib.LabelBinding{{
				Action:   mplsfib.LabelBindingAdd,
				FEC:      netip.MustParsePrefix(peLoopback),
				PeerID:   "192.0.2.50",
				NextHops: []netip.Addr{igpNH},
				Label:    ldpLabel,
			}},
		})))
		f.await(t, mainTable, peLoopback, labeled(ldpLabel))

		f.insert(t, l3vpnTable, vrfPrefix, locrib.Path{
			Source:         ids.bgp,
			NextHop:        netip.MustParseAddr("192.0.2.50"),
			NextHopTableID: mainTable,
			Labels:         []uint32{vpnLabel},
		})
		entry := f.await(t, l3vpnTable, vrfPrefix, overDevice(rfc4364CoreDev))
		assert.Equal(t, []uint32{ldpLabel, vpnLabel}, entry.Labels)
		assert.Equal(t, igpNH, entry.NextHop)
		assert.Equal(t, rfc4364CoreDev, entry.Interface)
		assert.Equal(t, mainTable, entry.NextHopTableID)
	})
}

// VALIDATES: cross-table L3VPN VRF route without a matching LDP FEC binding retains only the VPN label.
// PREVENTS: fabricating or borrowing an unrelated LDP label when no binding covers the PE next hop.
//
// RFC requirement: RFC4364-4.3.2-1 negative — when no LDP binding covers the PE next hop, cross-table L3VPN VRF route installs only the VPN label without fabricating an LDP label.
func TestRFC4364CrossTableL3VPNWithoutLDPBindingKeepsVPNLabelOnly(t *testing.T) {
	ids := registerLDPBindingTestProtocols(t)
	const (
		vrfPrefix            = "10.101.0.0/24"
		peLoopback           = "192.0.2.51/32"
		otherFEC             = "192.0.2.99/32"
		linkSubnet           = "172.16.21.0/24"
		otherLDPLabel uint32 = 24099
		vpnLabel      uint32 = 80051
	)
	igpNH := netip.MustParseAddr("172.16.21.2")

	forEachPlacement(t, func(t *testing.T, f *tablesFixture) {
		f.insert(t, mainTable, linkSubnet, locrib.Path{Source: ids.connected, Interface: rfc4364CoreDev})
		f.insert(t, mainTable, peLoopback, locrib.Path{
			Source:  ids.ospf,
			NextHop: igpNH,
		})
		f.await(t, mainTable, peLoopback, overDevice(rfc4364CoreDev))

		require.NoError(t, f.client.HandleEvent(makeLabelBindingEnvelope(t, mplsfib.LabelBindingBatch{
			Bindings: []mplsfib.LabelBinding{{
				Action:   mplsfib.LabelBindingAdd,
				FEC:      netip.MustParsePrefix(otherFEC),
				PeerID:   "192.0.2.99",
				NextHops: []netip.Addr{igpNH},
				Label:    otherLDPLabel,
			}},
		})))

		f.insert(t, l3vpnTable, vrfPrefix, locrib.Path{
			Source:         ids.bgp,
			NextHop:        netip.MustParseAddr("192.0.2.51"),
			NextHopTableID: mainTable,
			Labels:         []uint32{vpnLabel},
		})
		entry := f.await(t, l3vpnTable, vrfPrefix, overDevice(rfc4364CoreDev))
		assert.Equal(t, []uint32{vpnLabel}, entry.Labels)
		assert.False(t, slices.Contains(entry.Labels, otherLDPLabel))
		assert.Equal(t, igpNH, entry.NextHop)
		assert.Equal(t, rfc4364CoreDev, entry.Interface)
	})
}
