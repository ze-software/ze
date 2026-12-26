// Design: docs/research/vpp-deployment-reference.md -- the interfaces Ze finds when it connects

package ifacevpp

import (
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/gre"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/ipip"
	"go.fd.io/govpp/binapi/lcp"
	"go.fd.io/govpp/binapi/tunnel_types"
	"go.fd.io/govpp/binapi/vxlan"
	"go.fd.io/govpp/binapi/wireguard"

	"github.com/ze-software/ze/internal/component/iface"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
)

func keptAddress(t *testing.T, text string) ip_types.Address {
	t.Helper()
	address, err := ip_types.ParseAddress(text)
	if err != nil {
		t.Fatalf("ParseAddress(%q): %v", text, err)
	}
	return address
}

// keptDataplane is a VPP that an earlier Ze configured: one interface of each
// kind, under VPP's names, with Ze's names in the tags. gre1 is not Ze's.
func keptDataplane(t *testing.T) *progChannel {
	t.Helper()
	src, dst := keptAddress(t, "192.0.2.1"), keptAddress(t, "192.0.2.2")
	// VPP fills only the first four bytes of an IPv4 address in these details.
	src.Un.XXX_UnionData[9], dst.Un.XXX_UnionData[15] = 0xaa, 0xbb
	private := wgKey(0x11)
	return &progChannel{
		swIfIndex: 40, loopbackIndex: 41, peerIndex: 5,
		swDetails: []interfaces.SwInterfaceDetails{
			{SwIfIndex: 1, InterfaceName: "loop0", InterfaceDevType: "Loopback", Tag: "ze:dum0"},
			{SwIfIndex: 2, InterfaceName: "gre0", InterfaceDevType: "GRE tunnel device", Tag: "ze:tun0"},
			{SwIfIndex: 3, InterfaceName: "ipip0", InterfaceDevType: "IPIP tunnel device", Tag: "ze:tun1"},
			{SwIfIndex: 4, InterfaceName: "vxlan_tunnel0", InterfaceDevType: "VXLAN", Tag: "ze:tun2"},
			{SwIfIndex: 7, SupSwIfIndex: 4, Type: interface_types.IF_API_TYPE_SUB, InterfaceName: "vxlan_tunnel0.100", InterfaceDevType: "VXLAN", Tag: "ze:tun2.100"},
			{SwIfIndex: 5, InterfaceName: "wg0", InterfaceDevType: "Wireguard Tunnel", Tag: "ze:vpn0"},
			{SwIfIndex: 6, InterfaceName: "gre1", InterfaceDevType: "GRE tunnel device", Tag: "operator"},
		},
		greDetails: []gre.GreTunnelDetails{
			{Tunnel: gre.GreTunnel{Type: gre.GRE_API_TUNNEL_TYPE_L3, Mode: tunnel_types.TUNNEL_API_MODE_P2P, SwIfIndex: 2, Src: src, Dst: dst}},
			{Tunnel: gre.GreTunnel{Type: gre.GRE_API_TUNNEL_TYPE_L3, Mode: tunnel_types.TUNNEL_API_MODE_P2P, SwIfIndex: 6, Src: dst, Dst: src}},
		},
		ipipDetails:  []ipip.IpipTunnelDetails{{Tunnel: ipip.IpipTunnel{SwIfIndex: 3, Src: src, Dst: dst}}},
		vxlanDetails: []vxlan.VxlanTunnelV2Details{{SwIfIndex: 4, SrcAddress: src, DstAddress: dst, DstPort: vxlanDefaultPort, DecapNextIndex: fakeEthernetInputNext, Vni: 100}},
		wgIfaceDetails: []wireguard.WireguardInterfaceDetails{
			{Interface: wireguard.WireguardInterface{SwIfIndex: 5, PrivateKey: private[:], Port: 51820, SrcIP: keptAddress(t, wgSource.String())}},
		},
		wgPeerDetails: []wireguard.WireguardPeersDetails{{Peer: wireguard.WireguardPeer{SwIfIndex: 5, PeerIndex: 9}}},
	}
}

// changes answers the requests that change VPP and forgets every request so far.
// add_node_next asks for a number, and answers the same one each time.
func (c *progChannel) changes() []api.Message {
	made := slices.DeleteFunc(slices.Clone(c.requests), func(request api.Message) bool {
		return strings.HasSuffix(request.GetMessageName(), "_dump") || request.GetMessageName() == "add_node_next"
	})
	c.requests = nil
	return made
}

// messageNames answers the names of requests, for a comparison and a message.
func messageNames(requests []api.Message) []string {
	names := make([]string, 0, len(requests))
	for _, request := range requests {
		names = append(names, request.GetMessageName())
	}
	return names
}

func keptTunnelSpec(name string, kind iface.TunnelKind) iface.TunnelSpec {
	spec := iface.TunnelSpec{Name: name, Kind: kind, LocalAddress: "192.0.2.1", RemoteAddress: "192.0.2.2"}
	if kind == iface.TunnelKindVxlan {
		spec.VNI, spec.VNISet = 100, true
	}
	return spec
}

// TestApplyKeepsTheInterfacesOfAnEarlierZe covers a Ze that starts beside a VPP
// that kept running.
//
// VALIDATES: spec-tunnel-outer-ttl-on-the-vpp-backend AC-1: an apply of the same
// config sends no create, whatever names VPP gave the interfaces.
// PREVENTS: a second loopback with the same addresses, and a tunnel create that
// VPP refuses, which fails the whole interface configuration.
func TestApplyKeepsTheInterfacesOfAnEarlierZe(t *testing.T) {
	ch := keptDataplane(t)
	b := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}

	if err := b.CreateDummy("dum0"); !errors.Is(err, iface.ErrInterfaceExists) {
		t.Errorf("CreateDummy = %v, want ErrInterfaceExists", err)
	}
	for name, kind := range map[string]iface.TunnelKind{"tun0": iface.TunnelKindGRE, "tun1": iface.TunnelKindIPIP, "tun2": iface.TunnelKindVxlan} {
		if err := b.CreateTunnel(keptTunnelSpec(name, kind)); err != nil {
			t.Errorf("CreateTunnel(%s): %v", name, err)
		}
	}
	if made := messageNames(ch.changes()); len(made) != 0 {
		t.Fatalf("the apply changed VPP: %v", made)
	}
}

// TestAKeptVxlanThatDropsItsPacketsIsMadeAgain covers a VPP whose tunnel was
// made by a Ze that named no next node.
//
// VALIDATES: spec-bgp-netns AC-17 after an upgrade of Ze beside a running VPP.
// PREVENTS: the tunnel being kept, and still receiving nothing.
func TestAKeptVxlanThatDropsItsPacketsIsMadeAgain(t *testing.T) {
	ch := keptDataplane(t)
	ch.vxlanDetails[0].DecapNextIndex = 0
	b := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}
	if err := b.CreateTunnel(keptTunnelSpec("tun2", iface.TunnelKindVxlan)); err != nil {
		t.Fatalf("CreateTunnel: %v", err)
	}
	want := []string{"vxlan_add_del_tunnel_v3", "vxlan_add_del_tunnel_v3", "sw_interface_tag_add_del"}
	if made := messageNames(ch.changes()); !slices.Equal(made, want) {
		t.Fatalf("requests = %v, want the delete, the create and the name: %v", made, want)
	}
}

// TestDeleteOfAKeptInterfaceUsesTheMessageOfItsKind covers an interface that the
// config no longer has.
//
// VALIDATES: each kind is deleted with its own message, and its name is free.
// PREVENTS: delete_loopback sent for a tunnel, which VPP refuses.
func TestDeleteOfAKeptInterfaceUsesTheMessageOfItsKind(t *testing.T) {
	ch := keptDataplane(t)
	b := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}
	for name, message := range map[string]string{
		"tun0": "gre_tunnel_add_del", "tun1": "ipip_del_tunnel", "tun2": "vxlan_add_del_tunnel_v3", "vpn0": "wireguard_interface_delete",
	} {
		if err := b.DeleteInterface(name); err != nil {
			t.Errorf("DeleteInterface(%s): %v", name, err)
			continue
		}
		sent := ch.changes()
		if names := messageNames(sent); !slices.Equal(names, []string{message}) {
			t.Errorf("DeleteInterface(%s) sent %v, want one %s", name, names, message)
			continue
		}
		if request, ok := sent[0].(*gre.GreTunnelAddDel); ok && (request.IsAdd || !sameAddress(request.Tunnel.Dst, keptAddress(t, "192.0.2.2"))) {
			t.Errorf("DeleteInterface(%s) sent %+v, want the delete of the tunnel to 192.0.2.2", name, request)
		}
		if _, held := b.names.lookupIndex(name); held {
			t.Errorf("%s keeps its name after its delete", name)
		}
	}
	if _, held := b.names.lookupIndex("tun2.100"); held {
		t.Error("tun2.100 keeps its name after VPP deleted it with tun2")
	}
}

// TestReportOfADeleteKeepsTheNextInterface covers VPP giving the index of a
// deleted interface to the next one before it reports the deletion.
//
// VALIDATES: the report of Ze's own delete leaves the new interface its name,
// and a deletion somebody else made drops the name.
func TestReportOfADeleteKeepsTheNextInterface(t *testing.T) {
	names := newNameMap()
	names.Add("vpn0", 5, "wg0")
	names.release(5)
	names.Add("vpn0", 5, "wg0")
	_, wasReleased := names.removeReported(5)
	if !wasReleased {
		t.Fatal("the report of the first delete was not marked released")
	}
	if _, held := names.lookupIndex("vpn0"); !held {
		t.Fatal("the report of the first delete dropped the interface made after it")
	}
	_, wasReleased = names.removeReported(5)
	if wasReleased {
		t.Fatal("an external delete was marked as Ze's own release")
	}
	if _, held := names.lookupIndex("vpn0"); held {
		t.Error("an interface that somebody else deleted keeps its name")
	}
}

// TestInterfaceOfSomebodyElseIsNotReplaced covers a name that an interface of
// VPP already has.
//
// VALIDATES: a WireGuard interface with another key is refused, and stays.
func TestInterfaceOfSomebodyElseIsNotReplaced(t *testing.T) {
	ch := keptDataplane(t)
	for i := range ch.swDetails {
		ch.swDetails[i].Tag = ""
	}
	b := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}
	if err := b.ConfigureWireguardDevice(iface.WireguardSpec{Name: "wg0", PrivateKey: wgKey(0x33), SourceAddress: wgSource}); err == nil {
		t.Error("ConfigureWireguardDevice took over an interface that Ze did not make")
	}
	if made := messageNames(ch.changes()); len(made) != 0 {
		t.Errorf("the refusal changed VPP: %v", made)
	}
}

// TestKeptTunnelWithOtherEndpointsIsMadeAgain covers a config edited while Ze
// was stopped.
//
// VALIDATES: the old tunnel goes and the new one is made and recorded; a tunnel
// that Ze did not make is refused and stays.
func TestKeptTunnelWithOtherEndpointsIsMadeAgain(t *testing.T) {
	ch := keptDataplane(t)
	b := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}

	spec := keptTunnelSpec("tun0", iface.TunnelKindGRE)
	spec.RemoteAddress = "192.0.2.9"
	if err := b.CreateTunnel(spec); err != nil {
		t.Fatalf("CreateTunnel: %v", err)
	}
	sent := ch.changes()
	if want := []string{"gre_tunnel_add_del", "gre_tunnel_add_del", "sw_interface_tag_add_del"}; !slices.Equal(messageNames(sent), want) {
		t.Fatalf("VPP got %v, want %v", messageNames(sent), want)
	}
	removed, first := sent[0].(*gre.GreTunnelAddDel)
	added, second := sent[1].(*gre.GreTunnelAddDel)
	tagged, third := sent[2].(*interfaces.SwInterfaceTagAddDel)
	if !first || !second || !third || removed.IsAdd || !added.IsAdd {
		t.Fatalf("VPP got %+v, want a delete, a create and a tag", sent)
	}
	if tagged.Tag != "ze:tun0" || tagged.SwIfIndex != 40 || !tagged.IsAdd {
		t.Errorf("tag request = %+v, want ze:tun0 on index 40", tagged)
	}

	if err := b.CreateTunnel(keptTunnelSpec("gre1", iface.TunnelKindGRE)); err == nil {
		t.Error("CreateTunnel took over a tunnel that Ze did not make")
	}
	if made := messageNames(ch.changes()); len(made) != 0 {
		t.Errorf("the refusal changed VPP: %v", made)
	}
}

// TestKeptWireguardTakesTheConfiguredPeersAndKey covers a WireGuard interface of
// an earlier Ze.
//
// VALIDATES: the peers VPP holds are replaced, and another private key makes the
// interface again, because VPP cannot change the key of one.
// PREVENTS: a peer that the config no longer has staying accepted.
func TestKeptWireguardTakesTheConfiguredPeersAndKey(t *testing.T) {
	ch := keptDataplane(t)
	b := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}
	spec := iface.WireguardSpec{Name: "vpn0", PrivateKey: wgKey(0x11), SourceAddress: wgSource, ListenPort: 51820, ListenPortSet: true,
		Peers: []iface.WireguardPeerSpec{{Name: "p", PublicKey: wgKey(0x02)}}}
	if err := b.ConfigureWireguardDevice(spec); err != nil {
		t.Fatalf("ConfigureWireguardDevice: %v", err)
	}
	sent := ch.changes()
	if want := []string{"wireguard_peer_remove", "wireguard_peer_add"}; !slices.Equal(messageNames(sent), want) {
		t.Fatalf("VPP got %v, want %v", messageNames(sent), want)
	}
	if removed, ok := sent[0].(*wireguard.WireguardPeerRemove); !ok || removed.PeerIndex != 9 {
		t.Errorf("first request = %+v, want the removal of peer 9", sent[0])
	}

	spec.PrivateKey = wgKey(0x12)
	if err := b.ConfigureWireguardDevice(spec); err != nil {
		t.Fatalf("ConfigureWireguardDevice with another key: %v", err)
	}
	want := []string{"wireguard_interface_delete", "wireguard_interface_create", "sw_interface_tag_add_del", "wireguard_peer_add"}
	if made := messageNames(ch.changes()); !slices.Equal(made, want) {
		t.Errorf("VPP got %v, want %v", made, want)
	}
}

// TestWireguardSourceOnVPP covers the address that VPP sends from.
//
// VALIDATES: another source address makes the interface again, because VPP
// cannot change it, and a config with none is refused before any request.
// PREVENTS: an interface that sends from 0.0.0.0, whose handshakes no peer
// answers.
// MUTATION: red when ensureWireguardInterface does not compare SourceAddress.
func TestWireguardSourceOnVPP(t *testing.T) {
	ch := keptDataplane(t)
	b := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}
	spec := iface.WireguardSpec{Name: "vpn0", PrivateKey: wgKey(0x11), ListenPort: 51820, ListenPortSet: true}
	err := b.ConfigureWireguardDevice(spec)
	if err == nil {
		t.Fatal("ConfigureWireguardDevice accepted a config with no source address")
	}
	if !strings.Contains(err.Error(), "source-address") {
		t.Errorf("the refusal %q does not name the leaf", err)
	}
	if made := messageNames(ch.changes()); len(made) != 0 {
		t.Errorf("the refusal changed VPP: %v", made)
	}

	held, err := b.GetWireguardDevice("vpn0")
	if err != nil {
		t.Fatalf("GetWireguardDevice: %v", err)
	}
	if held.SourceAddress != wgSource {
		t.Errorf("read back the source %s, want %s", held.SourceAddress, wgSource)
	}

	spec.SourceAddress = netip.MustParseAddr("2001:db8::1")
	if err := b.ConfigureWireguardDevice(spec); err != nil {
		t.Fatalf("ConfigureWireguardDevice with another source: %v", err)
	}
	sent := ch.changes()
	if want := []string{"wireguard_interface_delete", "wireguard_interface_create", "sw_interface_tag_add_del"}; !slices.Equal(messageNames(sent), want) {
		t.Fatalf("VPP got %v, want %v", messageNames(sent), want)
	}
	created, ok := sent[1].(*wireguard.WireguardInterfaceCreate)
	if !ok {
		t.Fatalf("second request = %T, want a create", sent[1])
	}
	if got := created.Interface.SrcIP.ToIP().String(); got != "2001:db8::1" {
		t.Errorf("VPP got the source %s, want 2001:db8::1", got)
	}
}

// TestConnectRestoresPairRecord covers a Ze that starts beside a VPP whose
// interfaces have their Linux devices.
//
// VALIDATES: AC-10 -- Ze knows the pairs of the interfaces it finds, so a bond
// refuses a paired member and a delete removes the pair first.
// PREVENTS: a TAP that stays when its dummy leaves the configuration.
// MUTATION: red when populateNameMap does not call setUnread.
func TestConnectRestoresPairRecord(t *testing.T) {
	withLCPSettings(t, vppcomp.LCPSettings{Enabled: true})
	openLCPDump(t, &lcp.LcpItfPairDetails{PhySwIfIndex: 1, HostSwIfIndex: 9, VifIndex: 42, HostIfName: "dum0"},
		&lcp.LcpItfPairGetReply{Cursor: ^uint32(0)})
	ch := keptDataplane(t)
	b := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}
	if err := b.ensureChannel(); err != nil {
		t.Fatalf("ensureChannel: %v", err)
	}
	if err := b.BondAddMember("bond0", "dum0", iface.BondSpec{}); err == nil || !strings.Contains(err.Error(), "holds an LCP host pair") {
		t.Errorf("BondAddMember = %v, want the refusal of a paired interface", err)
	}
	ch.requests = nil
	if err := b.DeleteInterface("dum0"); err != nil {
		t.Fatalf("DeleteInterface: %v", err)
	}
	sent := messageNames(ch.changes())
	// deleteByKind asks as for a VLAN first, and this VPP takes that request.
	pair, dummy := slices.Index(sent, "lcp_itf_pair_add_del"), slices.Index(sent, "delete_subif")
	if pair < 0 || pair > dummy {
		t.Errorf("VPP got %v, want the delete of the pair before that of the dummy", sent)
	}
}

// TestCreateFailsWhenVPPDoesNotRecordTheName covers a tag that VPP refuses.
//
// VALIDATES: the create fails and leaves no interface and no name behind.
func TestCreateFailsWhenVPPDoesNotRecordTheName(t *testing.T) {
	ch := &progChannel{loopbackIndex: 7, tagRetval: int32(api.INVALID_SW_IF_INDEX)}
	b := newLCPBackend(ch)
	if err := b.CreateDummy("dum0"); err == nil {
		t.Fatal("CreateDummy succeeded without its name recorded")
	}
	if _, held := b.names.lookupIndex("dum0"); held {
		t.Error("the failed create keeps its name")
	}
	if last := ch.requests[len(ch.requests)-1].GetMessageName(); last != "delete_subif" {
		t.Errorf("last request = %s, want the delete of the interface", last)
	}
}
