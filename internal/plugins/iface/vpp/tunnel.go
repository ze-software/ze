// Design: docs/features/interfaces.md -- Tunnel interface creation on the VPP dataplane
// Overview: ifacevpp.go -- vppBackendImpl, recordDeleter, naming
//
// CreateTunnel programs GRE (L3), GRETAP (L2/TEB), IPIP, and VXLAN tunnels on
// the VPP dataplane via the GoVPP binary API. The kernel backend's
// tunnel_linux.go is the parity reference. The other tunnel kinds (ip6gre*,
// sit, ip6tnl, ipip6) remain kernel-only; the ze:backend commit gate rejects
// them under the vpp backend before they reach this method, and the
// exact-or-reject default below is defense in depth.

package ifacevpp

import (
	"errors"
	"fmt"
	"net/netip"

	"go.fd.io/govpp/adapter"
	"go.fd.io/govpp/binapi/gre"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/ipip"
	"go.fd.io/govpp/binapi/tunnel_types"
	"go.fd.io/govpp/binapi/vxlan"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// vppAutoInstance lets VPP choose the instance number of a new tunnel. Any other
// value, 0 included, asks for that number, and VPP refuses one that is in use.
const vppAutoInstance = ^uint32(0)

// CreateTunnel dispatches on the tunnel kind. VPP supports the v4-underlay
// point-to-point kinds gre/gretap/ipip plus vxlan (a distinct message family,
// see vxlan.go); every other kind is rejected so a widened ze:backend
// annotation can never silently no-op an unsupported kind. A tunnel VPP already
// holds with the same endpoints is kept (kept.go).
func (b *vppBackendImpl) CreateTunnel(spec iface.TunnelSpec) error {
	b.opMu.Lock()
	defer b.opMu.Unlock()
	if err := b.ensureChannel(); err != nil {
		return err
	}
	switch spec.Kind {
	case iface.TunnelKindGRE:
		return b.createGRETunnelLocked(spec, gre.GRE_API_TUNNEL_TYPE_L3)
	case iface.TunnelKindGRETap:
		return b.createGRETunnelLocked(spec, gre.GRE_API_TUNNEL_TYPE_TEB)
	case iface.TunnelKindIPIP:
		return b.createIPIPTunnelLocked(spec)
	case iface.TunnelKindVxlan:
		return b.createVxlanTunnelLocked(spec)
	case iface.TunnelKindUnknown, iface.TunnelKindIP6GRE, iface.TunnelKindIP6GRETap,
		iface.TunnelKindSIT, iface.TunnelKindIP6Tnl, iface.TunnelKindIPIP6:
		// These named kinds retain the unsupported-kind error below.
	default:
		// Backend callers can bypass config validation; reject unknown kinds.
	}
	var tb textbuf.Buffer
	return errNotSupported(tb.Str("CreateTunnel kind ").Str(spec.Kind.String()).Str(" (kernel-only on this backend)").String())
}

// tunnelEndpoints resolves the local/remote endpoint addresses shared by the
// gre and ipip families. VPP terminates tunnels on an address, not on a
// parent ifindex, so a local-interface source (valid on kernel) is rejected
// with a clear error rather than silently ignored.
func (b *vppBackendImpl) tunnelEndpoints(spec iface.TunnelSpec) (src, dst ip_types.Address, err error) {
	if spec.LocalInterface != "" {
		return src, dst, fmt.Errorf("ifacevpp: tunnel %q: local-interface source not supported on VPP backend (use local ip)", spec.Name)
	}
	if spec.LocalAddress == "" {
		return src, dst, fmt.Errorf("ifacevpp: tunnel %q: local ip is required on VPP backend", spec.Name)
	}
	src, err = ip_types.ParseAddress(spec.LocalAddress)
	if err != nil {
		return src, dst, fmt.Errorf("ifacevpp: tunnel %q local %q: %w", spec.Name, spec.LocalAddress, err)
	}
	// RFC 4213 Section 3.6. Config verify already refused an unparsable or
	// unspecified remote through the same check; this is its pair on the
	// backend path, as the kernel backend's parseTunnelRemote does.
	if err = spec.CheckRemote(); err != nil {
		return src, dst, fmt.Errorf("ifacevpp: tunnel %q: %w", spec.Name, err)
	}
	dst, err = ip_types.ParseAddress(spec.RemoteAddress)
	if err != nil {
		return src, dst, fmt.Errorf("ifacevpp: tunnel %q remote %q: %w", spec.Name, spec.RemoteAddress, err)
	}
	return src, dst, nil
}

// createGRETunnelLocked programs a gre_tunnel_add_del for the gre (L3) or
// gretap (TEB) kind. The v0.13.0 gre_tunnel API carries no GRE key field, so a
// configured key is rejected rather than silently dropped. The caller MUST
// hold opMu.
func (b *vppBackendImpl) createGRETunnelLocked(spec iface.TunnelSpec, typ gre.GreTunnelType) error {
	if spec.KeySet {
		return fmt.Errorf("ifacevpp: tunnel %q: GRE key not supported on VPP backend (gre_tunnel API has no key field)", spec.Name)
	}
	src, dst, err := b.tunnelEndpoints(spec)
	if err != nil {
		return err
	}
	kept, err := b.keepTunnelLocked(&spec, src, dst)
	if err != nil {
		return err
	}
	if kept {
		return nil
	}
	tun := gre.GreTunnel{
		Type:         typ,
		Mode:         tunnel_types.TUNNEL_API_MODE_P2P,
		Instance:     vppAutoInstance,
		OuterTableID: b.MainTableID(),
		Src:          src,
		Dst:          dst,
	}
	reply := &gre.GreTunnelAddDelReply{}
	if err := b.ch.SendRequest(&gre.GreTunnelAddDel{IsAdd: true, Tunnel: tun}).ReceiveReply(reply); err != nil {
		return fmt.Errorf("ifacevpp: GreTunnelAddDel %q: %w", spec.Name, err)
	}
	if reply.Retval != 0 {
		return fmt.Errorf("ifacevpp: GreTunnelAddDel %q retval=%d", spec.Name, reply.Retval)
	}
	b.names.Add(spec.Name, uint32(reply.SwIfIndex), spec.Name)
	delTun := tun
	name := spec.Name
	b.recordDeleter(name, func(on *vppBackendImpl, verified interface_types.InterfaceIndex) error {
		t := delTun
		t.SwIfIndex = verified
		return on.deleteGRE(name, t)
	})
	return b.finishCreateLocked(name, spec.Kind.String(), reply.SwIfIndex)
}

// deleteGRE deletes tun, which VPP finds by its type and endpoints.
func (b *vppBackendImpl) deleteGRE(name string, tun gre.GreTunnel) error {
	r := &gre.GreTunnelAddDelReply{}
	if err := b.ch.SendRequest(&gre.GreTunnelAddDel{IsAdd: false, Tunnel: tun}).ReceiveReply(r); err != nil {
		return fmt.Errorf("ifacevpp: GreTunnelAddDel delete %q: %w", name, err)
	}
	if r.Retval != 0 {
		return fmt.Errorf("ifacevpp: GreTunnelAddDel delete %q retval=%d", name, r.Retval)
	}
	return nil
}

// deleteKeptGRE deletes the GRE tunnel at idx, which an earlier Ze made.
func (b *vppBackendImpl) deleteKeptGRE(name string, idx interface_types.InterfaceIndex) error {
	tun, found, err := b.greTunnelAt(name, idx)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("ifacevpp: delete %q: VPP holds no GRE tunnel at index %d", name, idx)
	}
	return b.deleteGRE(name, tun)
}

// createIPIPTunnelLocked programs an ipip_add_tunnel (RFC 2003 IPv4-in-IPv4).
// Delete uses ipip_del_tunnel keyed on the verified sw_if_index. The caller
// MUST hold opMu.
func (b *vppBackendImpl) createIPIPTunnelLocked(spec iface.TunnelSpec) error {
	src, dst, err := b.tunnelEndpoints(spec)
	if err != nil {
		return err
	}
	kept, err := b.keepTunnelLocked(&spec, src, dst)
	if err != nil {
		return err
	}
	if kept {
		return nil
	}
	reply := &ipip.IpipAddTunnelReply{}
	req := &ipip.IpipAddTunnel{Tunnel: ipip.IpipTunnel{
		Instance: vppAutoInstance,
		TableID:  b.MainTableID(),
		Src:      src,
		Dst:      dst,
		Mode:     tunnel_types.TUNNEL_API_MODE_P2P,
	}}
	if err := b.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("ifacevpp: IpipAddTunnel %q: %w", spec.Name, err)
	}
	if reply.Retval != 0 {
		return fmt.Errorf("ifacevpp: IpipAddTunnel %q retval=%d", spec.Name, reply.Retval)
	}
	b.names.Add(spec.Name, uint32(reply.SwIfIndex), spec.Name)
	idx := reply.SwIfIndex
	name := spec.Name
	b.recordDeleter(name, func(on *vppBackendImpl, verified interface_types.InterfaceIndex) error {
		return on.deleteIPIP(name, verified)
	})
	return b.finishCreateLocked(name, spec.Kind.String(), idx)
}

// deleteIPIP deletes the IPIP tunnel at idx.
func (b *vppBackendImpl) deleteIPIP(name string, idx interface_types.InterfaceIndex) error {
	r := &ipip.IpipDelTunnelReply{}
	if err := b.ch.SendRequest(&ipip.IpipDelTunnel{SwIfIndex: idx}).ReceiveReply(r); err != nil {
		return fmt.Errorf("ifacevpp: IpipDelTunnel %q: %w", name, err)
	}
	if r.Retval != 0 {
		return fmt.Errorf("ifacevpp: IpipDelTunnel %q retval=%d", name, r.Retval)
	}
	return nil
}

// GetTunnelInfo reads live encapsulation state for the named VPP tunnel
// interface via VPP's GRE, IPIP, and VXLAN dump APIs. Returns an error when
// the interface does not exist or is not one of VPP's supported tunnel kinds.
func (b *vppBackendImpl) GetTunnelInfo(name string) (iface.TunnelInfo, error) {
	b.opMu.Lock()
	defer b.opMu.Unlock()
	idx, _, err := b.resolveVerifiedLocked(name)
	if err != nil {
		return iface.TunnelInfo{}, err
	}
	info, found, err := b.dumpGRETunnelInfo(name, idx)
	if err != nil {
		return iface.TunnelInfo{}, err
	}
	if found {
		return info, nil
	}
	info, found, err = b.dumpIPIPTunnelInfo(name, idx)
	if err != nil {
		return iface.TunnelInfo{}, err
	}
	if found {
		return info, nil
	}
	info, found, err = b.dumpVxlanTunnelInfo(name, idx)
	if err != nil {
		return iface.TunnelInfo{}, err
	}
	if found {
		return info, nil
	}
	return iface.TunnelInfo{}, fmt.Errorf("ifacevpp: %q is not a VPP tunnel interface", name)
}

// tunnelPluginAbsent answers whether a dump failed because the running VPP
// holds no such message, which is how GoVPP reports an API whose plugin is not
// loaded. A VPP without the plugin holds no tunnel of that kind, so the dump
// answers "none" and the next kind is asked: only the plugins of the configured
// kinds are loaded, and a missing GRE plugin says nothing about a VXLAN tunnel.
func tunnelPluginAbsent(err error) bool {
	_, unknown := errors.AsType[*adapter.UnknownMsgError](err)
	return unknown
}

// greTunnelAt reads the GRE tunnel VPP holds at idx.
func (b *vppBackendImpl) greTunnelAt(name string, idx interface_types.InterfaceIndex) (gre.GreTunnel, bool, error) {
	ctx := b.ch.SendMultiRequest(&gre.GreTunnelDump{SwIfIndex: idx})
	var found bool
	var tun gre.GreTunnel
	// Bounded by VPP: the dump ends with its last-reply marker.
	for {
		d := &gre.GreTunnelDetails{}
		last, err := ctx.ReceiveReply(d)
		if err != nil {
			if tunnelPluginAbsent(err) {
				return gre.GreTunnel{}, false, nil
			}
			return gre.GreTunnel{}, false, fmt.Errorf("ifacevpp: GreTunnelDump %q: %w", name, err)
		}
		if last {
			return tun, found, nil
		}
		if d.Tunnel.SwIfIndex == idx {
			tun, found = d.Tunnel, true
		}
	}
}

func (b *vppBackendImpl) dumpGRETunnelInfo(name string, idx interface_types.InterfaceIndex) (iface.TunnelInfo, bool, error) {
	tun, found, err := b.greTunnelAt(name, idx)
	if err != nil {
		return iface.TunnelInfo{}, false, err
	}
	if !found {
		return iface.TunnelInfo{}, false, nil
	}
	kind, err := vppGRETunnelKind(tun.Type)
	if err != nil {
		return iface.TunnelInfo{}, false, fmt.Errorf("ifacevpp: GreTunnelDump %q: %w", name, err)
	}
	flowBased, err := vppTunnelModeFlowBased(tun.Mode)
	if err != nil {
		return iface.TunnelInfo{}, false, fmt.Errorf("ifacevpp: GreTunnelDump %q: %w", name, err)
	}
	local, err := vppAddrToNetip(tun.Src)
	if err != nil {
		return iface.TunnelInfo{}, false, fmt.Errorf("ifacevpp: GreTunnelDump %q src: %w", name, err)
	}
	remote, err := vppAddrToNetip(tun.Dst)
	if err != nil {
		return iface.TunnelInfo{}, false, fmt.Errorf("ifacevpp: GreTunnelDump %q dst: %w", name, err)
	}
	if err := requireIPv4VPPEndpoints(name, kind.String(), local, remote); err != nil {
		return iface.TunnelInfo{}, false, err
	}
	return iface.TunnelInfo{
		Kind:      kind,
		Local:     local,
		Remote:    remote,
		FlowBased: flowBased,
	}, true, nil
}

// ipipTunnelAt reads the IPIP tunnel VPP holds at idx.
func (b *vppBackendImpl) ipipTunnelAt(name string, idx interface_types.InterfaceIndex) (ipip.IpipTunnel, bool, error) {
	ctx := b.ch.SendMultiRequest(&ipip.IpipTunnelDump{SwIfIndex: idx})
	var found bool
	var tun ipip.IpipTunnel
	// Bounded by VPP: the dump ends with its last-reply marker.
	for {
		d := &ipip.IpipTunnelDetails{}
		last, err := ctx.ReceiveReply(d)
		if err != nil {
			return ipip.IpipTunnel{}, false, fmt.Errorf("ifacevpp: IpipTunnelDump %q: %w", name, err)
		}
		if last {
			return tun, found, nil
		}
		if d.Tunnel.SwIfIndex == idx {
			tun, found = d.Tunnel, true
		}
	}
}

func (b *vppBackendImpl) dumpIPIPTunnelInfo(name string, idx interface_types.InterfaceIndex) (iface.TunnelInfo, bool, error) {
	tun, found, err := b.ipipTunnelAt(name, idx)
	if err != nil {
		return iface.TunnelInfo{}, false, err
	}
	if !found {
		return iface.TunnelInfo{}, false, nil
	}
	flowBased, err := vppTunnelModeFlowBased(tun.Mode)
	if err != nil {
		return iface.TunnelInfo{}, false, fmt.Errorf("ifacevpp: IpipTunnelDump %q: %w", name, err)
	}
	local, err := vppAddrToNetip(tun.Src)
	if err != nil {
		return iface.TunnelInfo{}, false, fmt.Errorf("ifacevpp: IpipTunnelDump %q src: %w", name, err)
	}
	remote, err := vppAddrToNetip(tun.Dst)
	if err != nil {
		return iface.TunnelInfo{}, false, fmt.Errorf("ifacevpp: IpipTunnelDump %q dst: %w", name, err)
	}
	if err := requireIPv4VPPEndpoints(name, iface.TunnelKindIPIP.String(), local, remote); err != nil {
		return iface.TunnelInfo{}, false, err
	}
	return iface.TunnelInfo{
		Kind:      iface.TunnelKindIPIP,
		Local:     local,
		Remote:    remote,
		FlowBased: flowBased,
	}, true, nil
}

func vppTunnelModeFlowBased(mode tunnel_types.TunnelMode) (bool, error) {
	switch mode {
	case tunnel_types.TUNNEL_API_MODE_P2P:
		return false, nil
	case tunnel_types.TUNNEL_API_MODE_MP:
		return true, nil
	default:
		// VPP tunnel modes are open; refuse any mode we cannot interpret safely.
		return false, fmt.Errorf("unsupported VPP tunnel mode %d", mode)
	}
}

func requireIPv4VPPEndpoints(name, kind string, local, remote netip.Addr) error {
	if local.IsValid() && local.Is6() {
		return errNotSupported("IPv6-underlay VPP " + kind + " tunnel " + name)
	}
	if remote.IsValid() && remote.Is6() {
		return errNotSupported("IPv6-underlay VPP " + kind + " tunnel " + name)
	}
	return nil
}

// vxlanTunnelAt reads the VXLAN tunnel VPP holds at idx.
func (b *vppBackendImpl) vxlanTunnelAt(name string, idx interface_types.InterfaceIndex) (vxlan.VxlanTunnelV2Details, bool, error) {
	ctx := b.ch.SendMultiRequest(&vxlan.VxlanTunnelV2Dump{SwIfIndex: idx})
	var found bool
	var tun vxlan.VxlanTunnelV2Details
	// Bounded by VPP: the dump ends with its last-reply marker.
	for {
		d := &vxlan.VxlanTunnelV2Details{}
		last, err := ctx.ReceiveReply(d)
		if err != nil {
			if tunnelPluginAbsent(err) {
				return vxlan.VxlanTunnelV2Details{}, false, nil
			}
			return vxlan.VxlanTunnelV2Details{}, false, fmt.Errorf("ifacevpp: VxlanTunnelV2Dump %q: %w", name, err)
		}
		if last {
			return tun, found, nil
		}
		if d.SwIfIndex == idx {
			tun, found = *d, true
		}
	}
}

func (b *vppBackendImpl) dumpVxlanTunnelInfo(name string, idx interface_types.InterfaceIndex) (iface.TunnelInfo, bool, error) {
	tun, found, err := b.vxlanTunnelAt(name, idx)
	if err != nil {
		return iface.TunnelInfo{}, false, err
	}
	if !found {
		return iface.TunnelInfo{}, false, nil
	}
	local, err := vppAddrToNetip(tun.SrcAddress)
	if err != nil {
		return iface.TunnelInfo{}, false, fmt.Errorf("ifacevpp: VxlanTunnelV2Dump %q src: %w", name, err)
	}
	remote, err := vppAddrToNetip(tun.DstAddress)
	if err != nil {
		return iface.TunnelInfo{}, false, fmt.Errorf("ifacevpp: VxlanTunnelV2Dump %q dst: %w", name, err)
	}
	return iface.TunnelInfo{
		Kind:   iface.TunnelKindVxlan,
		Local:  local,
		Remote: remote,
		VNI:    tun.Vni,
	}, true, nil
}

func vppGRETunnelKind(typ gre.GreTunnelType) (iface.TunnelKind, error) {
	switch typ {
	case gre.GRE_API_TUNNEL_TYPE_L3:
		return iface.TunnelKindGRE, nil
	case gre.GRE_API_TUNNEL_TYPE_TEB:
		return iface.TunnelKindGRETap, nil
	case gre.GRE_API_TUNNEL_TYPE_ERSPAN:
		return iface.TunnelKindUnknown, fmt.Errorf("unsupported GRE tunnel type %s", typ)
	default:
		// VPP's GreTunnelType set is open; reject unknown types.
		return iface.TunnelKindUnknown, fmt.Errorf("unknown GRE tunnel type %d", typ)
	}
}

// vppAddrToNetip converts a VPP ip_types.Address into a netip.Addr. The
// address family comes from VPP (an open set): an unknown family returns an
// error instead of a zero address.
func vppAddrToNetip(a ip_types.Address) (netip.Addr, error) {
	switch a.Af {
	case ip_types.ADDRESS_IP4:
		return netip.AddrFrom4(a.Un.GetIP4()), nil
	case ip_types.ADDRESS_IP6:
		return netip.AddrFrom16(a.Un.GetIP6()), nil
	default:
		// VPP's AddressFamily set is open; refuse unknown values.
		return netip.Addr{}, fmt.Errorf("unknown VPP address family %d", a.Af)
	}
}
