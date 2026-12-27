// Design: docs/features/interfaces.md -- VPP tunnel and WireGuard underlay table separation
// Related: tunnel.go -- createGRETunnelLocked, createIPIPTunnelLocked
// Related: vxlan.go -- createVxlanTunnelLocked, deleteKeptVxlan
// Related: wireguard.go -- ConfigureWireguardDevice, wantedPeers, samePeer
// Related: kept.go -- isTunnelOf

package ifacevpp

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.fd.io/govpp/binapi/gre"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/ipip"
	"go.fd.io/govpp/binapi/vxlan"
	"go.fd.io/govpp/binapi/wireguard"

	"github.com/ze-software/ze/internal/component/iface"
)

// TestVPPTunnelUnderlaySeparationAndFWMarkRefused verifies AC-6: GRE, IPIP,
// VXLAN, and WireGuard peers use b.MainTableID() for underlay encapsulation even
// when MainTableID() != 0 (e.g., separated from named VRF overlay tables),
// kept-tunnel comparison rejects tunnels left in table 0, and non-zero
// WireGuard fwmark is refused on the VPP backend before sending VPP API calls.
//
// VALIDATES: AC-6 -- underlay MainTableID() encoding and WireGuard fwmark refusal.
func TestVPPTunnelUnderlaySeparationAndFWMarkRefused(t *testing.T) {
	const mainTable uint32 = 10

	t.Run("GRE OuterTableID uses MainTableID", func(t *testing.T) {
		ch := &progChannel{swIfIndex: 7}
		b := newTunnelBackend(ch)
		b.SetMainTableID(mainTable)

		err := b.CreateTunnel(iface.TunnelSpec{
			Kind:          iface.TunnelKindGRE,
			Name:          "gre0",
			LocalAddress:  "192.0.2.1",
			RemoteAddress: "192.0.2.2",
		})
		require.NoError(t, err)
		req, ok := ch.requests[0].(*gre.GreTunnelAddDel)
		require.True(t, ok)
		assert.Equal(t, mainTable, req.Tunnel.OuterTableID)

		// A kept GRE tunnel in table 0 must not match when MainTableID is 10.
		src, _ := ip_types.ParseAddress("192.0.2.1")
		dst, _ := ip_types.ParseAddress("192.0.2.2")
		ch.greDetails = []gre.GreTunnelDetails{{Tunnel: gre.GreTunnel{
			Type:         gre.GRE_API_TUNNEL_TYPE_L3,
			SwIfIndex:    7,
			OuterTableID: 0,
			Src:          src,
			Dst:          dst,
		}}}
		spec := iface.TunnelSpec{
			Kind:          iface.TunnelKindGRE,
			Name:          "gre0",
			LocalAddress:  "192.0.2.1",
			RemoteAddress: "192.0.2.2",
		}
		same, err := b.isTunnelOf(&spec, src, dst, 7)
		require.NoError(t, err)
		assert.False(t, same, "tunnel in table 0 must not match MainTableID 10")
	})

	t.Run("IPIP TableID uses MainTableID", func(t *testing.T) {
		ch := &progChannel{swIfIndex: 8}
		b := newTunnelBackend(ch)
		b.SetMainTableID(mainTable)

		err := b.CreateTunnel(iface.TunnelSpec{
			Kind:          iface.TunnelKindIPIP,
			Name:          "ipip0",
			LocalAddress:  "192.0.2.1",
			RemoteAddress: "192.0.2.2",
		})
		require.NoError(t, err)
		req, ok := ch.requests[0].(*ipip.IpipAddTunnel)
		require.True(t, ok)
		assert.Equal(t, mainTable, req.Tunnel.TableID)

		src, _ := ip_types.ParseAddress("192.0.2.1")
		dst, _ := ip_types.ParseAddress("192.0.2.2")
		ch.ipipDetails = []ipip.IpipTunnelDetails{{Tunnel: ipip.IpipTunnel{
			SwIfIndex: 8,
			TableID:   0,
			Src:       src,
			Dst:       dst,
		}}}
		spec := iface.TunnelSpec{
			Kind:          iface.TunnelKindIPIP,
			Name:          "ipip0",
			LocalAddress:  "192.0.2.1",
			RemoteAddress: "192.0.2.2",
		}
		same, err := b.isTunnelOf(&spec, src, dst, 8)
		require.NoError(t, err)
		assert.False(t, same)
	})

	t.Run("VXLAN EncapVrfID uses MainTableID and preserves on delete", func(t *testing.T) {
		ch := &progChannel{swIfIndex: 9}
		b := newTunnelBackend(ch)
		b.SetMainTableID(mainTable)

		err := b.CreateTunnel(iface.TunnelSpec{
			Kind:          iface.TunnelKindVxlan,
			Name:          "vxlan0",
			LocalAddress:  "192.0.2.1",
			RemoteAddress: "192.0.2.2",
			VNI:           42,
			VNISet:        true,
			Port:          4789,
			PortSet:       true,
		})
		require.NoError(t, err)
		var createReq *vxlan.VxlanAddDelTunnelV3
		for _, m := range ch.requests {
			if r, ok := m.(*vxlan.VxlanAddDelTunnelV3); ok {
				createReq = r
			}
		}
		require.NotNil(t, createReq)
		assert.Equal(t, mainTable, createReq.EncapVrfID)

		src, _ := ip_types.ParseAddress("192.0.2.1")
		dst, _ := ip_types.ParseAddress("192.0.2.2")
		ch.vxlanDetails = []vxlan.VxlanTunnelV2Details{{
			SwIfIndex:      9,
			EncapVrfID:     mainTable,
			SrcAddress:     src,
			DstAddress:     dst,
			DstPort:        4789,
			DecapNextIndex: fakeEthernetInputNext,
			Vni:            42,
		}}
		require.NoError(t, b.deleteKeptVxlan("vxlan0", interface_types.InterfaceIndex(9)))
		last, ok := ch.requests[len(ch.requests)-1].(*vxlan.VxlanAddDelTunnelV3)
		require.True(t, ok)
		assert.False(t, last.IsAdd)
		assert.Equal(t, mainTable, last.EncapVrfID)
	})

	t.Run("WireGuard peer TableID uses MainTableID and samePeer tracks TableID", func(t *testing.T) {
		ch := &progChannel{swIfIndex: 11, peerIndex: 3}
		b := newWireguardBackend(ch)
		b.SetMainTableID(mainTable)

		spec := iface.WireguardSpec{
			Name:          "wg0",
			PrivateKey:    wgKey(0x11),
			SourceAddress: netip.MustParseAddr("192.0.2.1"),
			ListenPort:    51820,
			ListenPortSet: true,
			Peers: []iface.WireguardPeerSpec{{
				Name:       "peer1",
				PublicKey:  wgKey(0x22),
				AllowedIPs: []string{"10.0.0.0/24"},
			}},
		}
		require.NoError(t, b.ConfigureWireguardDevice(spec))

		var peerAdd *wireguard.WireguardPeerAdd
		for _, m := range ch.requests {
			if p, ok := m.(*wireguard.WireguardPeerAdd); ok {
				peerAdd = p
			}
		}
		require.NotNil(t, peerAdd)
		assert.Equal(t, mainTable, peerAdd.Peer.TableID)

		held := ch.wgPeerDetails[0].Peer
		held.TableID = 0
		wanted, err := wantedPeers(&spec, 11, mainTable)
		require.NoError(t, err)
		assert.False(t, samePeer(&held, &wanted[0].peer), "samePeer must compare TableID")
	})

	t.Run("ConfigureWireguardDevice refuses non-zero FirewallMark", func(t *testing.T) {
		ch := &progChannel{swIfIndex: 12}
		b := newWireguardBackend(ch)

		err := b.ConfigureWireguardDevice(iface.WireguardSpec{
			Name:          "wg0",
			PrivateKey:    wgKey(0x11),
			SourceAddress: netip.MustParseAddr("192.0.2.1"),
			FirewallMark:  51820,
		})
		require.Error(t, err)
		assert.True(t, strings.Contains(err.Error(), "fwmark"))
		assert.Empty(t, ch.requests, "fwmark refusal must send no VPP API requests")
	})
}
