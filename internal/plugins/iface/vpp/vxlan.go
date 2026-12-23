// Design: docs/features/interfaces.md -- VXLAN overlay on the VPP dataplane
// Overview: tunnel.go -- CreateTunnel kind dispatch calls createVxlanTunnel
//
// VXLAN is a new tunnel kind landed in both backends: L2 Ethernet frames over
// a UDP/IPv4 underlay, discriminated by a 24-bit VNI. The VPP half programs
// vxlan_add_del_tunnel_v3; the kernel half builds a netlink.Vxlan link (see
// internal/plugins/iface/netlink/tunnel_linux.go).

package ifacevpp

import (
	"fmt"

	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/vxlan"

	"github.com/ze-software/ze/internal/component/iface"
)

// vxlanMaxVNI is the largest valid 24-bit VXLAN Network Identifier.
const vxlanMaxVNI = 16777215

// vxlanDefaultPort is the IANA-assigned VXLAN UDP destination port (RFC 7348).
const vxlanDefaultPort = 4789

// vxlanAutoInstance lets VPP auto-assign the vxlan tunnel instance number.
const vxlanAutoInstance = ^uint32(0)

// createVxlanTunnel programs a vxlan_add_del_tunnel_v3. VNI is validated
// backend-side (1..16777215) as defense in depth behind the YANG range, and
// the UDP destination port defaults to 4789 when the operator omits it.
func (b *vppBackendImpl) createVxlanTunnel(spec iface.TunnelSpec) error {
	if !spec.VNISet || spec.VNI == 0 {
		return fmt.Errorf("ifacevpp: vxlan %q: vni is required (1..%d)", spec.Name, vxlanMaxVNI)
	}
	if spec.VNI > vxlanMaxVNI {
		return fmt.Errorf("ifacevpp: vxlan %q: vni %d out of range (1..%d)", spec.Name, spec.VNI, vxlanMaxVNI)
	}
	src, dst, err := b.tunnelEndpoints(spec)
	if err != nil {
		return err
	}
	kept, err := b.keepTunnel(&spec, src, dst)
	if err != nil {
		return err
	}
	if kept {
		return nil
	}
	req := &vxlan.VxlanAddDelTunnelV3{
		IsAdd:      true,
		Instance:   vxlanAutoInstance,
		SrcAddress: src,
		DstAddress: dst,
		DstPort:    vxlanPort(&spec),
		Vni:        spec.VNI,
	}
	reply := &vxlan.VxlanAddDelTunnelV3Reply{}
	if err := b.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("ifacevpp: VxlanAddDelTunnelV3 %q: %w", spec.Name, err)
	}
	if reply.Retval != 0 {
		return fmt.Errorf("ifacevpp: VxlanAddDelTunnelV3 %q retval=%d", spec.Name, reply.Retval)
	}
	b.names.Add(spec.Name, uint32(reply.SwIfIndex), spec.Name)
	del := *req
	del.IsAdd = false
	del.Instance = uint32(reply.SwIfIndex)
	name := spec.Name
	b.recordDeleter(name, func() error { return b.deleteVxlan(name, &del) })
	return b.finishCreate(name, spec.Kind.String(), reply.SwIfIndex)
}

// vxlanPort answers the UDP destination port of spec, or the default one.
func vxlanPort(spec *iface.TunnelSpec) uint16 {
	if spec.PortSet && spec.Port != 0 {
		return spec.Port
	}
	return vxlanDefaultPort
}

// deleteVxlan sends del, which names the tunnel by its endpoints, port and VNI.
func (b *vppBackendImpl) deleteVxlan(name string, del *vxlan.VxlanAddDelTunnelV3) error {
	r := &vxlan.VxlanAddDelTunnelV3Reply{}
	if err := b.ch.SendRequest(del).ReceiveReply(r); err != nil {
		return fmt.Errorf("ifacevpp: VxlanAddDelTunnelV3 delete %q: %w", name, err)
	}
	if r.Retval != 0 {
		return fmt.Errorf("ifacevpp: VxlanAddDelTunnelV3 delete %q retval=%d", name, r.Retval)
	}
	return nil
}

// deleteKeptVxlan deletes the VXLAN tunnel at idx, which an earlier Ze made.
func (b *vppBackendImpl) deleteKeptVxlan(name string, idx interface_types.InterfaceIndex) error {
	tun, found, err := b.vxlanTunnelAt(name, idx)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("ifacevpp: delete %q: VPP holds no VXLAN tunnel at index %d", name, idx)
	}
	return b.deleteVxlan(name, &vxlan.VxlanAddDelTunnelV3{
		Instance:   uint32(idx),
		SrcAddress: tun.SrcAddress,
		DstAddress: tun.DstAddress,
		DstPort:    tun.DstPort,
		Vni:        tun.Vni,
	})
}
