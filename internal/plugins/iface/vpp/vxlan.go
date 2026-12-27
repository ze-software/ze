// Design: docs/features/interfaces.md -- VXLAN overlay on the VPP dataplane
// Overview: tunnel.go -- CreateTunnel kind dispatch calls createVxlanTunnel
//
// VXLAN is a new tunnel kind landed in both backends: L2 Ethernet frames over
// a UDP/IPv4 underlay, discriminated by a 24-bit VNI. The VPP half programs
// vxlan_add_del_tunnel_v3; the kernel half builds a netlink.Vxlan link (see
// internal/plugins/iface/netlink/tunnel_linux.go).
//
// VPP drops every packet it takes out of a tunnel whose request names no next
// graph node. Its default node takes only the frames of a bridge or a
// cross-connect. ethernet-input takes both those and the packets for an address
// of the tunnel.

package ifacevpp

import (
	"fmt"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/vlib"
	"go.fd.io/govpp/binapi/vxlan"

	"github.com/ze-software/ze/internal/component/iface"
)

// vxlanMaxVNI is the largest valid 24-bit VXLAN Network Identifier.
const vxlanMaxVNI = 16777215

// vxlanDefaultPort is the IANA-assigned VXLAN UDP destination port (RFC 7348).
const vxlanDefaultPort = 4789

// createVxlanTunnelLocked programs a vxlan_add_del_tunnel_v3. VNI is validated
// backend-side (1..16777215) as defense in depth behind the YANG range, and
// the UDP destination port defaults to 4789 when the operator omits it. The
// caller MUST hold opMu.
func (b *vppBackendImpl) createVxlanTunnelLocked(spec iface.TunnelSpec) error {
	if !spec.VNISet {
		return fmt.Errorf("ifacevpp: vxlan %q: vni is required (1..%d)", spec.Name, vxlanMaxVNI)
	}
	if spec.VNI == 0 {
		return fmt.Errorf("ifacevpp: vxlan %q: vni is required (1..%d)", spec.Name, vxlanMaxVNI)
	}
	if spec.VNI > vxlanMaxVNI {
		return fmt.Errorf("ifacevpp: vxlan %q: vni %d out of range (1..%d)", spec.Name, spec.VNI, vxlanMaxVNI)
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
	decap, err := b.vxlanDecapNext(spec.Name, dst)
	if err != nil {
		return err
	}
	req := &vxlan.VxlanAddDelTunnelV3{
		IsAdd:          true,
		Instance:       vppAutoInstance,
		EncapVrfID:     b.MainTableID(),
		SrcAddress:     src,
		DstAddress:     dst,
		DstPort:        vxlanPort(&spec),
		DecapNextIndex: decap,
		Vni:            spec.VNI,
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
	name := spec.Name
	b.recordDeleter(name, func(on *vppBackendImpl, verified interface_types.InterfaceIndex) error {
		d := del
		d.Instance = uint32(verified)
		return on.deleteVxlan(name, &d)
	})
	return b.finishCreateLocked(name, spec.Kind.String(), reply.SwIfIndex)
}

// vxlanDecapNext answers the number by which the VXLAN input node of the family
// of dst knows ethernet-input. The nodes number their successors on their own,
// and VPP answers the same number each time it is asked.
func (b *vppBackendImpl) vxlanDecapNext(name string, dst ip_types.Address) (uint32, error) {
	node := "vxlan4-input"
	if dst.Af == ip_types.ADDRESS_IP6 {
		node = "vxlan6-input"
	}
	reply := &vlib.AddNodeNextReply{}
	if err := b.ch.SendRequest(&vlib.AddNodeNext{NodeName: node, NextName: "ethernet-input"}).ReceiveReply(reply); err != nil {
		return 0, fmt.Errorf("ifacevpp: vxlan %q: AddNodeNext %s: %w", name, node, err)
	}
	if err := api.RetvalToVPPApiError(reply.Retval); err != nil {
		return 0, fmt.Errorf("ifacevpp: vxlan %q: AddNodeNext %s: %w", name, node, err)
	}
	return reply.NextIndex, nil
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
		EncapVrfID: tun.EncapVrfID,
		SrcAddress: tun.SrcAddress,
		DstAddress: tun.DstAddress,
		DstPort:    tun.DstPort,
		Vni:        tun.Vni,
	})
}
