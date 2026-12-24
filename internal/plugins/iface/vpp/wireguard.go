// Design: docs/features/interfaces.md -- WireGuard on the VPP dataplane
// Overview: ifacevpp.go -- vppBackendImpl
//
// WireGuard on VPP is programmed through the wireguard plugin binary API. The
// kernel backend (wireguard_linux.go) creates the netdev via rtnetlink and
// then configures keys/port/peers via the wgctrl genetlink protocol. VPP's API
// is shaped differently and forces three design choices:
//
//  1. wireguard_interface_create takes the private key, listen port, and
//     underlay source in one message; there is no "set private key" update.
//     Backend.CreateWireguardDevice only receives the name (no key), so the
//     real interface creation happens in ConfigureWireguardDevice, which
//     carries the full WireguardSpec. CreateWireguardDevice is a no-op.
//  2. The plugin must be loaded at VPP start (plugin default { disable }); the
//     doctor check (doctor.go) and the vpp.plugins.wireguard startup.conf toggle
//     make that dependency visible instead of failing silently at apply.
//  3. This wireguard API revision (VPP 25.10 bindings) has no preshared-key
//     field on wireguard_peer, so a spec with a preshared key is rejected
//     rather than silently dropped (same honesty as the GRE-key rejection).

package ifacevpp

import (
	"fmt"
	"net/netip"

	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/wireguard"

	"github.com/ze-software/ze/internal/component/iface"
)

// CreateWireguardDevice is a deliberate no-op on VPP: wireguard_interface_create
// needs the private key, which this method is not given. The interface is
// created in ConfigureWireguardDevice (which has the full spec). Returning nil
// keeps the config-apply create-then-configure flow intact.
func (b *vppBackendImpl) CreateWireguardDevice(name string) error {
	if err := iface.ValidateIfaceName(name); err != nil {
		return fmt.Errorf("ifacevpp: create wireguard %q: %w", name, err)
	}
	if err := b.ensureChannel(); err != nil {
		return err
	}
	return nil
}

// ConfigureWireguardDevice applies the full desired state of the named
// wireguard interface. On first call it creates the VPP interface with the
// private key and listen port; subsequent calls reconcile the peer set with
// ReplacePeers semantics (remove the peers VPP holds, then add the spec's
// peers). VPP itself says which peers it holds, because an earlier Ze can have
// added them.
func (b *vppBackendImpl) ConfigureWireguardDevice(spec iface.WireguardSpec) error {
	idx, err := b.ensureWireguardInterface(spec)
	if err != nil {
		return err
	}
	held, err := b.wireguardPeersOf(spec.Name, idx)
	if err != nil {
		return err
	}
	for i := range held {
		r := &wireguard.WireguardPeerRemoveReply{}
		if err := b.ch.SendRequest(&wireguard.WireguardPeerRemove{PeerIndex: held[i].PeerIndex}).ReceiveReply(r); err != nil {
			return fmt.Errorf("ifacevpp: wireguard %q peer remove: %w", spec.Name, err)
		}
		if r.Retval != 0 {
			return fmt.Errorf("ifacevpp: wireguard %q peer remove retval=%d", spec.Name, r.Retval)
		}
	}
	for i := range spec.Peers {
		p := &spec.Peers[i]
		if p.Disable {
			continue
		}
		if err := b.addWireguardPeer(spec.Name, idx, p); err != nil {
			return err
		}
	}
	return nil
}

// ensureWireguardInterface returns the SwIfIndex for spec.Name, creating the
// VPP wireguard interface on first use. The private key and listen port are set
// at create time (VPP has no update path), so an interface that holds other
// ones is deleted and made again. The underlay source address is left
// unspecified; VPP selects it via the FIB. A per-name deleter is recorded so
// DeleteInterface tears the interface down with wireguard_interface_delete.
func (b *vppBackendImpl) ensureWireguardInterface(spec iface.WireguardSpec) (interface_types.InterfaceIndex, error) {
	if err := b.ensureChannel(); err != nil {
		return 0, err
	}
	if existing, ok := b.names.lookupIndex(spec.Name); ok {
		held, err := b.GetWireguardDevice(spec.Name)
		if err != nil {
			return 0, err
		}
		if held.PrivateKey == spec.PrivateKey && (!spec.ListenPortSet || held.ListenPort == spec.ListenPort) {
			return interface_types.InterfaceIndex(existing), nil
		}
		if !b.madeByZe(spec.Name) {
			return 0, fmt.Errorf("ifacevpp: wireguard %q: VPP already has an interface of that name, which Ze did not make; delete it in VPP, or give this one another name", spec.Name)
		}
		if err := b.DeleteInterface(spec.Name); err != nil {
			return 0, err
		}
	}
	req := &wireguard.WireguardInterfaceCreate{
		GenerateKey: false,
		Interface: wireguard.WireguardInterface{
			UserInstance: ^uint32(0), // let VPP assign the instance number
			PrivateKey:   append([]byte(nil), spec.PrivateKey[:]...),
			Port:         spec.ListenPort,
		},
	}
	reply := &wireguard.WireguardInterfaceCreateReply{}
	if err := b.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return 0, fmt.Errorf("ifacevpp: WireguardInterfaceCreate %q: %w", spec.Name, err)
	}
	if reply.Retval != 0 {
		return 0, fmt.Errorf("ifacevpp: WireguardInterfaceCreate %q retval=%d", spec.Name, reply.Retval)
	}
	idx := reply.SwIfIndex
	b.names.Add(spec.Name, uint32(idx), spec.Name)
	name := spec.Name
	b.recordDeleter(name, func(on *vppBackendImpl) error { return on.deleteWireguard(name, idx) })
	// The interface exists from here. The peer set ConfigureWireguardDevice
	// installs next is configuration it reconciles on every apply, not part of
	// the create, and a peer that fails leaves this interface in place.
	return idx, b.finishCreate(name, vppDevTypeWireguard, idx)
}

// deleteWireguard deletes the WireGuard interface at idx, its peers included.
func (b *vppBackendImpl) deleteWireguard(name string, idx interface_types.InterfaceIndex) error {
	r := &wireguard.WireguardInterfaceDeleteReply{}
	if err := b.ch.SendRequest(&wireguard.WireguardInterfaceDelete{SwIfIndex: idx}).ReceiveReply(r); err != nil {
		return fmt.Errorf("ifacevpp: WireguardInterfaceDelete %q: %w", name, err)
	}
	if r.Retval != 0 {
		return fmt.Errorf("ifacevpp: WireguardInterfaceDelete %q retval=%d", name, r.Retval)
	}
	return nil
}

// addWireguardPeer installs one peer via wireguard_peer_add. A preshared key is rejected: this API revision has no
// field for it, so accepting it would silently weaken the tunnel.
func (b *vppBackendImpl) addWireguardPeer(ifaceName string, idx interface_types.InterfaceIndex, p *iface.WireguardPeerSpec) error {
	if p.HasPresharedKey {
		return fmt.Errorf("ifacevpp: wireguard %q peer %q: preshared key not supported on VPP backend (wireguard_peer API has no field)", ifaceName, p.Name)
	}
	peer := wireguard.WireguardPeer{
		PublicKey:           append([]byte(nil), p.PublicKey[:]...),
		Port:                p.EndpointPort,
		PersistentKeepalive: p.PersistentKeepalive,
		SwIfIndex:           idx,
	}
	if p.EndpointIP != "" {
		endpoint, err := ip_types.ParseAddress(p.EndpointIP)
		if err != nil {
			return fmt.Errorf("ifacevpp: wireguard %q peer %q endpoint %q: %w", ifaceName, p.Name, p.EndpointIP, err)
		}
		peer.Endpoint = endpoint
	}
	allowed, err := allowedIPsToPrefixes(p.AllowedIPs)
	if err != nil {
		return fmt.Errorf("ifacevpp: wireguard %q peer %q: %w", ifaceName, p.Name, err)
	}
	peer.AllowedIps = allowed
	peer.NAllowedIps = uint8(len(allowed))

	reply := &wireguard.WireguardPeerAddReply{}
	if err := b.ch.SendRequest(&wireguard.WireguardPeerAdd{Peer: peer}).ReceiveReply(reply); err != nil {
		return fmt.Errorf("ifacevpp: WireguardPeerAdd %q/%q: %w", ifaceName, p.Name, err)
	}
	if reply.Retval != 0 {
		return fmt.Errorf("ifacevpp: WireguardPeerAdd %q/%q retval=%d", ifaceName, p.Name, reply.Retval)
	}
	return nil
}

// GetWireguardDevice reads the current VPP state for the named wireguard
// interface and maps it back to an iface.WireguardSpec (interface key/port plus
// the peer set), so reconciliation can compare desired against current.
func (b *vppBackendImpl) GetWireguardDevice(name string) (iface.WireguardSpec, error) {
	idx, err := b.resolveIndex(name)
	if err != nil {
		return iface.WireguardSpec{}, err
	}
	spec := iface.WireguardSpec{Name: name}

	ifCtx := b.ch.SendMultiRequest(&wireguard.WireguardInterfaceDump{SwIfIndex: idx, ShowPrivateKey: true})
	for {
		d := &wireguard.WireguardInterfaceDetails{}
		last, err := ifCtx.ReceiveReply(d)
		if err != nil {
			return iface.WireguardSpec{}, fmt.Errorf("ifacevpp: WireguardInterfaceDump %q: %w", name, err)
		}
		if last {
			break
		}
		spec.ListenPort = d.Interface.Port
		spec.ListenPortSet = d.Interface.Port != 0
		copy(spec.PrivateKey[:], d.Interface.PrivateKey)
	}

	peers, err := b.wireguardPeersOf(name, idx)
	if err != nil {
		return iface.WireguardSpec{}, err
	}
	for i := range peers {
		ps := iface.WireguardPeerSpec{
			EndpointPort:        peers[i].Port,
			PersistentKeepalive: peers[i].PersistentKeepalive,
		}
		copy(ps.PublicKey[:], peers[i].PublicKey)
		ps.Name = ps.PublicKey.String()
		if ep := peers[i].Endpoint.ToIP(); ep != nil && !ep.IsUnspecified() {
			ps.EndpointIP = ep.String()
		}
		for j := range peers[i].AllowedIps {
			ps.AllowedIPs = append(ps.AllowedIPs, peers[i].AllowedIps[j].String())
		}
		spec.Peers = append(spec.Peers, ps)
	}
	return spec, nil
}

// wireguardPeersOf reads the peers VPP holds on the interface at idx.
func (b *vppBackendImpl) wireguardPeersOf(name string, idx interface_types.InterfaceIndex) ([]wireguard.WireguardPeer, error) {
	ctx := b.ch.SendMultiRequest(&wireguard.WireguardPeersDump{PeerIndex: ^uint32(0)})
	var peers []wireguard.WireguardPeer
	// Bounded by VPP: the dump ends with its last-reply marker.
	for {
		d := &wireguard.WireguardPeersDetails{}
		last, err := ctx.ReceiveReply(d)
		if err != nil {
			return nil, fmt.Errorf("ifacevpp: WireguardPeersDump %q: %w", name, err)
		}
		if last {
			return peers, nil
		}
		if d.Peer.SwIfIndex == idx {
			peers = append(peers, d.Peer)
		}
	}
}

// allowedIPsToPrefixes converts CIDR strings into VPP ip_types.Prefix values.
func allowedIPsToPrefixes(cidrs []string) ([]ip_types.Prefix, error) {
	out := make([]ip_types.Prefix, 0, len(cidrs))
	for _, cidr := range cidrs {
		p, err := netip.ParsePrefix(cidr)
		if err != nil {
			return nil, fmt.Errorf("allowed-ips %q: %w", cidr, err)
		}
		addr, err := ip_types.ParseAddress(p.Addr().String())
		if err != nil {
			return nil, fmt.Errorf("allowed-ips %q: %w", cidr, err)
		}
		out = append(out, ip_types.Prefix{Address: addr, Len: uint8(p.Bits())})
	}
	return out, nil
}
