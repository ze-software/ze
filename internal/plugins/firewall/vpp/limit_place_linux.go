// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- the interfaces a rate limit can apply to
// Related: classify_linux.go -- addLimits, which asks for these interfaces
// Upstream: https://github.com/FDio/vpp/tree/v26.06, src/plugins/policer/policer_node.c,
// src/plugins/dpdk/device/node.c, src/plugins/af_packet/node.c, src/vnet/bonding/node.c,
// src/plugins/vxlan/decap.c and src/vnet/gre/node.c.

//go:build linux

package firewallvpp

import (
	"maps"
	"slices"
	"strings"

	"go.fd.io/govpp/binapi/ethernet_types"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"

	"github.com/ze-software/ze/internal/core/opererr"
)

// localInterface is the interface VPP makes for itself. No packet arrives on it.
const localInterface = "local0"

// limitInterface is an interface that limits apply to.
type limitInterface struct {
	name      string
	swIfIndex interface_types.InterfaceIndex
	ipOffset  uint8
}

// limitInterfaces answers every interface a packet can arrive on, in the order
// of their names. It refuses one where a limit would compare the wrong octets or
// see other packets than the ACLs do.
//
// The ACLs see a packet of a switched interface on the layer 2 path
// (acl-plugin-in-ip4-l2), which has no ip4-policer-classify. And the NAT nodes
// name no order against that node, only one behind the ACLs, so they can change
// the addresses and the ports before the policer reads them.
func limitInterfaces(ops vppOps, nameIndex map[string]interface_types.InterfaceIndex) ([]limitInterface, error) {
	offsets, err := ops.ipOffsets()
	if err != nil {
		return nil, err
	}
	translated, err := ops.natInterfaces()
	if err != nil {
		return nil, err
	}
	switched, err := ops.switchedInterfaces()
	if err != nil {
		return nil, err
	}
	var ifaces []limitInterface
	for _, name := range slices.Sorted(maps.Keys(nameIndex)) {
		if name == localInterface {
			continue
		}
		if translated[nameIndex[name]] {
			return nil, opererr.New(
				"backend vpp cannot apply limit-rate to interface "+name+", where VPP does NAT44",
				"VPP can change the addresses and ports of a packet after the ACLs accepted it and before the limit reads them. An earlier firewall config or another program turned this NAT on, and VPP keeps it",
				"run vppctl nat44 plugin disable if nothing needs NAT44, which ends its translations, and apply again, or delete the limit-rate terms, or "+kernelFix)
		}
		if switched[nameIndex[name]] {
			return nil, opererr.New(
				"backend vpp cannot apply limit-rate to interface "+name+", which is in a VPP bridge domain or cross-connect",
				"VPP forwards the frames of such an interface at layer 2, where the ACLs see them and the limits do not",
				"take interface "+name+" out of the bridge or cross-connect, or delete the limit-rate terms, or "+kernelFix)
		}
		offset, known := offsets[nameIndex[name]]
		if !known {
			return nil, opererr.New(
				"backend vpp cannot apply limit-rate to interface "+name,
				"VPP looks for the packets of a limit at a fixed place in the packet buffer, and Ze knows that place only for DPDK, AF_PACKET, TAP and bond interfaces, and for the VLANs on them that match one VLAN id exactly. After a tunnel or a loopback the buffer can hold other headers there, and any other VLAN gets frames of different forms",
				"delete the limit-rate terms, or delete interface "+name+", or "+kernelFix)
		}
		ifaces = append(ifaces, limitInterface{name: name, swIfIndex: nameIndex[name], ipOffset: offset})
	}
	return ifaces, nil
}

// ipHeaderOffset answers where the IP header starts in the packet buffers of an
// interface, and false for an interface where Ze does not know it. A main
// interface also gets frames with one tag of VLAN id 0, whose header starts four
// octets later: frameLayouts holds both forms.
//
// The policer-classify node reads from the first octet of the buffer (b0->data
// in policer_classify_inline), wherever the current header is. The device types
// below put the received frame there: dpdk, af-packet and tap in their input
// nodes. A bond passes on the buffers of its members.
//
// Every other type is refused. A VXLAN or GRE interface moves the current header
// past the outer packet, which stays at the start of the buffer. An IPIP or
// WireGuard interface has no Ethernet header. A loopback gets the buffer of the
// interface the packet came from, a tunnel or a VLAN included.
//
// A sub-interface has the device type of its parent, so a VLAN on a VXLAN
// interface is refused too. VPP sends the number of VLAN tags for a
// sub-interface, and a MAC address for an Ethernet interface only
// (send_sw_interface_details).
func ipHeaderOffset(d *interfaces.SwInterfaceDetails) (uint8, bool) {
	device, _, _ := strings.Cut(d.InterfaceDevType, "\x00")
	if !slices.Contains([]string{"dpdk", "af-packet", "tap", "bond"}, device) {
		return 0, false
	}
	if d.Type == interface_types.IF_API_TYPE_SUB {
		return ethernetHeaderOctets + vlanTagOctets*d.SubNumberOfTags, holdsOneTagCount(d)
	}
	if d.Type != interface_types.IF_API_TYPE_HARDWARE {
		return 0, false
	}
	return ethernetHeaderOctets, d.L2Address != (ethernet_types.MacAddress{})
}

// holdsOneTagCount reports whether every frame of a sub-interface has the number
// of VLAN tags that VPP sends for it (eth_identify_subint). An exact one gets
// frames of its own number of tags alone. One that is not exact also gets frames
// with more tags, and the default one gets every frame no other sub-interface
// takes. VPP looks up a frame with one tag of VLAN id 0 among the sub-interfaces
// of outer VLAN 0, those with two tags included, so an outer VLAN id of 0 is
// refused as well. VPP sends 0 for any outer VLAN too. The sub-interfaces that Ze
// makes are exact, with one tag of id 1 to 4095 (create_vlan_subif).
func holdsOneTagCount(d *interfaces.SwInterfaceDetails) bool {
	if d.SubNumberOfTags == 0 {
		return false
	}
	if d.SubIfFlags&interface_types.SUB_IF_API_FLAG_EXACT_MATCH == 0 {
		return false
	}
	if d.SubIfFlags&interface_types.SUB_IF_API_FLAG_DEFAULT != 0 {
		return false
	}
	return d.SubOuterVlanID != 0
}
