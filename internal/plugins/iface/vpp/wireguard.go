// Design: docs/features/interfaces.md -- WireGuard on the VPP dataplane
// Overview: ifacevpp.go -- vppBackendImpl
// Related: wireguard_routes.go -- the route in VPP to each peer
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
	"bytes"
	"errors"
	"fmt"
	"net/netip"
	"slices"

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
// private key and listen port; subsequent calls remove the peers VPP holds that
// the spec has not, and add the ones VPP lacks. A peer that changed is removed
// and added, because VPP cannot change one. VPP itself says which peers it
// holds, because an earlier Ze can have added them.
//
// The routes to a peer go before it does and are added after it, so that VPP
// ties each next hop to a peer it has (wireguard_routes.go).
func (b *vppBackendImpl) ConfigureWireguardDevice(spec iface.WireguardSpec) error {
	if spec.FirewallMark != 0 {
		return fmt.Errorf("ifacevpp: wireguard %q: fwmark %d is not supported on VPP backend", spec.Name, spec.FirewallMark)
	}
	b.opMu.Lock()
	defer b.opMu.Unlock()
	idx, err := b.ensureWireguardInterfaceLocked(spec)
	if err != nil {
		return err
	}
	missing, err := wantedPeers(&spec, idx, b.MainTableID())
	if err != nil {
		return err
	}
	held, err := b.wireguardPeersOf(spec.Name, idx)
	if err != nil {
		return err
	}
	leaving := slices.DeleteFunc(held, func(peer wireguard.WireguardPeer) bool {
		same := slices.IndexFunc(missing, func(wanted wantedPeer) bool { return samePeer(&peer, &wanted.peer) })
		if same < 0 {
			return false
		}
		missing = slices.Delete(missing, same, same+1)
		return true
	})
	if err := b.withdrawPeerRoutes(spec.Name, idx, leaving); err != nil {
		return b.settleAfter(spec.Name, idx, err)
	}
	for i := range leaving {
		if err := b.removeWireguardPeer(spec.Name, leaving[i].PeerIndex); err != nil {
			return b.settleAfter(spec.Name, idx, err)
		}
	}
	for i := range missing {
		if err := b.addWireguardPeer(spec.Name, &missing[i]); err != nil {
			return b.settleAfter(spec.Name, idx, err)
		}
	}
	return b.settleWireguardRoutes(spec.Name, idx)
}

// wantedPeer is an enabled peer of a spec as VPP takes it. name is its label in
// the config, which VPP never sees.
type wantedPeer struct {
	name string
	peer wireguard.WireguardPeer
}

// wantedPeers answers the enabled peers of spec for the interface at idx.
func wantedPeers(spec *iface.WireguardSpec, idx interface_types.InterfaceIndex, tableID uint32) ([]wantedPeer, error) {
	wanted := make([]wantedPeer, 0, len(spec.Peers))
	for i := range spec.Peers {
		if spec.Peers[i].Disable {
			continue
		}
		peer, err := toVPPPeer(spec.Name, idx, &spec.Peers[i], tableID)
		if err != nil {
			return nil, err
		}
		wanted = append(wanted, wantedPeer{name: spec.Peers[i].Name, peer: peer})
	}
	return wanted, nil
}

// samePeer reports whether held, a peer VPP has, is wanted. A peer that VPP
// learned another endpoint for differs. So does one whose allowed-ips or
// endpoint cannot be read, and it is then replaced.
func samePeer(held, wanted *wireguard.WireguardPeer) bool {
	if !bytes.Equal(held.PublicKey, wanted.PublicKey) {
		return false
	}
	if held.Port != wanted.Port {
		return false
	}
	if held.PersistentKeepalive != wanted.PersistentKeepalive {
		return false
	}
	if held.TableID != wanted.TableID {
		return false
	}
	if !sameEndpoint(held.Endpoint, wanted.Endpoint) {
		return false
	}
	heldAllowed, heldErr := allowedPrefixesOf([]wireguard.WireguardPeer{*held})
	wantedAllowed, wantedErr := allowedPrefixesOf([]wireguard.WireguardPeer{*wanted})
	return heldErr == nil && wantedErr == nil && slices.Equal(heldAllowed, wantedAllowed)
}

// sameEndpoint compares two endpoints. The unspecified address of either family
// means that the peer has none.
func sameEndpoint(held, wanted ip_types.Address) bool {
	left, leftErr := vppAddrToNetip(held)
	// refuse-by-default: guards samePeer -- an endpoint that cannot be read counts as another one, so the peer is written again
	if leftErr != nil {
		return false
	}
	right, rightErr := vppAddrToNetip(wanted)
	// refuse-by-default: guards samePeer -- an endpoint that cannot be read counts as another one, so the peer is written again
	if rightErr != nil {
		return false
	}
	if left.IsUnspecified() {
		return right.IsUnspecified()
	}
	return left == right
}

// removeWireguardPeer removes the peer that VPP calls index.
func (b *vppBackendImpl) removeWireguardPeer(ifaceName string, index uint32) error {
	reply := &wireguard.WireguardPeerRemoveReply{}
	if err := b.ch.SendRequest(&wireguard.WireguardPeerRemove{PeerIndex: index}).ReceiveReply(reply); err != nil {
		return fmt.Errorf("ifacevpp: wireguard %q peer remove: %w", ifaceName, err)
	}
	if reply.Retval != 0 {
		return fmt.Errorf("ifacevpp: wireguard %q peer remove retval=%d", ifaceName, reply.Retval)
	}
	return nil
}

// ensureWireguardInterfaceLocked returns the verified SwIfIndex for spec.Name,
// creating the VPP wireguard interface on first use. The private key, the
// listen port and the source address are set at create time (VPP has no update
// path), so an interface that holds other ones is deleted and made again. A
// per-name deleter is recorded so DeleteInterface tears the interface down
// with wireguard_interface_delete. The caller MUST hold opMu.
func (b *vppBackendImpl) ensureWireguardInterfaceLocked(spec iface.WireguardSpec) (interface_types.InterfaceIndex, error) {
	// VPP sends from the address it was given, and from 0.0.0.0 when that was
	// none. The validator refuses such a config. This is its pair on the apply.
	if !spec.SourceAddress.IsValid() {
		return 0, fmt.Errorf("ifacevpp: wireguard %q: source-address is required", spec.Name)
	}
	source, err := ip_types.ParseAddress(spec.SourceAddress.String())
	if err != nil {
		return 0, fmt.Errorf("ifacevpp: wireguard %q source-address: %w", spec.Name, err)
	}
	if err := b.ensureChannel(); err != nil {
		return 0, err
	}
	if _, ok := b.names.lookupIndex(spec.Name); ok {
		existing, held, err := b.getWireguardDeviceWithIndexLocked(spec.Name)
		if err != nil && !errors.Is(err, iface.ErrInterfaceNotFound) {
			return 0, err
		}
		if err == nil {
			if held.PrivateKey == spec.PrivateKey && held.SourceAddress == spec.SourceAddress && (!spec.ListenPortSet || held.ListenPort == spec.ListenPort) {
				b.trackWireguard(existing)
				return existing, nil
			}
			if !b.madeByZe(spec.Name) {
				return 0, fmt.Errorf("ifacevpp: wireguard %q: VPP already has an interface of that name, which Ze did not make; delete it in VPP, or give this one another name", spec.Name)
			}
			if err := b.deleteInterfaceLocked(spec.Name); err != nil {
				return 0, err
			}
		}
	}
	req := &wireguard.WireguardInterfaceCreate{
		GenerateKey: false,
		Interface: wireguard.WireguardInterface{
			UserInstance: ^uint32(0), // let VPP assign the instance number
			PrivateKey:   append([]byte(nil), spec.PrivateKey[:]...),
			Port:         spec.ListenPort,
			SrcIP:        source,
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
	b.recordDeleter(name, func(on *vppBackendImpl, verified interface_types.InterfaceIndex) error {
		return on.deleteWireguard(name, verified)
	})
	// The interface exists from here. The peer set ConfigureWireguardDevice
	// installs next is configuration it reconciles on every apply, not part of
	// the create, and a peer that fails leaves this interface in place.
	if err := b.finishCreateLocked(name, vppDevTypeWireguard, idx); err != nil {
		return 0, err
	}
	return idx, b.trackNewWireguard(idx)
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

// toVPPPeer answers p as VPP takes it. A preshared key is rejected: this API
// revision has no field for it, so accepting it would silently weaken the
// tunnel.
func toVPPPeer(ifaceName string, idx interface_types.InterfaceIndex, p *iface.WireguardPeerSpec, tableID uint32) (wireguard.WireguardPeer, error) {
	if p.HasPresharedKey {
		return wireguard.WireguardPeer{}, fmt.Errorf("ifacevpp: wireguard %q peer %q: preshared key not supported on VPP backend (wireguard_peer API has no field)", ifaceName, p.Name)
	}
	peer := wireguard.WireguardPeer{
		PublicKey:           append([]byte(nil), p.PublicKey[:]...),
		Port:                p.EndpointPort,
		PersistentKeepalive: p.PersistentKeepalive,
		SwIfIndex:           idx,
		TableID:             tableID,
	}
	if p.EndpointIP != "" {
		endpoint, err := ip_types.ParseAddress(p.EndpointIP)
		if err != nil {
			return wireguard.WireguardPeer{}, fmt.Errorf("ifacevpp: wireguard %q peer %q endpoint %q: %w", ifaceName, p.Name, p.EndpointIP, err)
		}
		peer.Endpoint = endpoint
	}
	allowed, err := allowedIPsToPrefixes(p.AllowedIPs)
	if err != nil {
		return wireguard.WireguardPeer{}, fmt.Errorf("ifacevpp: wireguard %q peer %q: %w", ifaceName, p.Name, err)
	}
	peer.AllowedIps = allowed
	peer.NAllowedIps = uint8(len(allowed))
	return peer, nil
}

// addWireguardPeer installs one peer via wireguard_peer_add.
func (b *vppBackendImpl) addWireguardPeer(ifaceName string, wanted *wantedPeer) error {
	reply := &wireguard.WireguardPeerAddReply{}
	if err := b.ch.SendRequest(&wireguard.WireguardPeerAdd{Peer: wanted.peer}).ReceiveReply(reply); err != nil {
		return fmt.Errorf("ifacevpp: WireguardPeerAdd %q/%q: %w", ifaceName, wanted.name, err)
	}
	if reply.Retval != 0 {
		return fmt.Errorf("ifacevpp: WireguardPeerAdd %q/%q retval=%d", ifaceName, wanted.name, reply.Retval)
	}
	return nil
}

// GetWireguardDevice reads the current VPP state for the named wireguard
// interface and maps it back to an iface.WireguardSpec (interface key/port plus
// the peer set), so reconciliation can compare desired against current.
func (b *vppBackendImpl) GetWireguardDevice(name string) (iface.WireguardSpec, error) {
	b.opMu.Lock()
	defer b.opMu.Unlock()
	_, spec, err := b.getWireguardDeviceWithIndexLocked(name)
	return spec, err
}

func (b *vppBackendImpl) getWireguardDeviceWithIndexLocked(name string) (interface_types.InterfaceIndex, iface.WireguardSpec, error) {
	idx, _, err := b.resolveVerifiedLocked(name)
	if err != nil {
		return 0, iface.WireguardSpec{}, err
	}
	spec := iface.WireguardSpec{Name: name}

	ifCtx := b.ch.SendMultiRequest(&wireguard.WireguardInterfaceDump{SwIfIndex: idx, ShowPrivateKey: true})
	for {
		d := &wireguard.WireguardInterfaceDetails{}
		last, err := ifCtx.ReceiveReply(d)
		if err != nil {
			return 0, iface.WireguardSpec{}, fmt.Errorf("ifacevpp: WireguardInterfaceDump %q: %w", name, err)
		}
		if last {
			break
		}
		spec.ListenPort = d.Interface.Port
		spec.ListenPortSet = d.Interface.Port != 0
		copy(spec.PrivateKey[:], d.Interface.PrivateKey)
		source, err := vppAddrToNetip(d.Interface.SrcIP)
		if err != nil {
			return 0, iface.WireguardSpec{}, fmt.Errorf("ifacevpp: WireguardInterfaceDump %q source: %w", name, err)
		}
		if !source.IsUnspecified() {
			spec.SourceAddress = source
		}
	}

	peers, err := b.wireguardPeersOf(name, idx)
	if err != nil {
		return 0, iface.WireguardSpec{}, err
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
	return idx, spec, nil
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
