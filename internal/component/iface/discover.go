// Design: docs/features/interfaces.md — OS interface discovery
// Overview: iface.go — shared types and topic constants
// Related: validators.go -- MAC address CompleteFn for config validator registry

package iface

import (
	"slices"
	"sort"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// Ze interface type names matching the YANG schema list/container names.
//
// TypeBridge, TypeVeth and TypeDummy are exported because they are the types an
// operator can ask Ze to CREATE, so the `create interface` command names them
// too. Its CLI dispatcher reads them from here: a second spelling in the CLI
// package drifts from this one, and the CLI is where an operator meets the
// difference. TestCreatableTypesMatchTheModel holds those three to the types
// the command declares.
const (
	zeTypeEthernet  = "ethernet"
	TypeBond        = "bond"
	TypeBridge      = "bridge"
	TypeVeth        = "veth"
	TypeDummy       = "dummy"
	zeTypeLoopback  = "loopback"
	zeTypeTunnel    = "tunnel"
	zeTypeWireguard = "wireguard"
	zeTypeXFRM      = "xfrm"
	// zeTypeMacvlan is the kernel link type for macvlan devices. It is
	// deliberately NOT a YANG-configurable interface type and NOT in
	// zeManageable (config_apply.go): macvlans are plugin-owned devices
	// (device_owner.go), created/deleted via the owned-device registry and
	// guarded by the "ze:owned:" alias marker, never by the Phase 4 prune.
	zeTypeMacvlan = "macvlan"
	// linkTypeVLAN is the link type of the subinterface a VLAN unit creates.
	// The configuration has no list of that name: a VLAN is a unit of its
	// parent.
	linkTypeVLAN = "vlan"
	// TypeVLAN is the exported Ze link type name for a VLAN sub-interface.
	TypeVLAN = linkTypeVLAN
	// linkTypePPP is the link type of a PPP session device, the interface of a
	// `pppoe-client` entry included: Ze creates it with the rtnetlink kind
	// "ppp" (originalPPPUnitRequest, l2tp/ppp/kernel/created_unit_linux.go).
	linkTypePPP = "ppp"
	// linkTypeVRF is the link type of the device of a named network instance. The
	// configuration has no interface list of that name: `network instance` makes it.
	linkTypeVRF = "vrf"
)

// SupportedTypes returns the canonical list of Ze interface type names: the
// lists of the interface section of the YANG schema and its loopback container,
// except `pppoe-client`, which has a command of its own (`show interface
// pppoe-client`). Used by UI components that need to enumerate interface types
// without hardcoding the list. TestSupportedTypesAreTheSchemaKinds compares it
// with the schema.
func SupportedTypes() []string {
	return registeredSupportedTypes()
}

// kernelTunnelKinds is the set of Linux netlink link types reported by the
// kernel for the tunnel encapsulation kinds Ze supports. Used to map kernel
// types into the single "tunnel" zeType (the YANG list is one tunnel list
// regardless of encapsulation), and by zeManageable (config_apply.go) to say
// which link types Ze creates and deletes.
//
// It must hold every value of kernelLinkTypes (tunnel.go), which is the same
// mapping the other way. TestKernelTunnelKindsCoversEveryModeledKind pins the
// two together: "vxlan" was missing here from the day the kind was modeled, so
// Ze created a vxlan and then refused to delete it, and a vxlan on the host was
// classified as ethernet by the MAC fallback at the end of infoToZeType.
var kernelTunnelKinds = map[string]bool{
	kernelLinkGRE:       true,
	kernelLinkGRETap:    true,
	kernelLinkIP6GRE:    true,
	kernelLinkIP6GRETap: true,
	kernelLinkIPIP:      true,
	kernelLinkSIT:       true,
	kernelLinkIP6Tnl:    true,
	kernelLinkVxlan:     true,
}

// KnownInterfaceTypes answers every interface type word Ze knows whatever the
// host holds, sorted, once each: the types its configuration names
// (SupportedTypes), and the link types of what it creates under another name:
// each tunnel encapsulation, a VLAN unit, a PPP session, the device of a network
// instance, and the macvlan of a plugin. A word of this list names a type on a host with no interface of it
// too.
func KnownInterfaceTypes() []string {
	types := append(SupportedTypes(), zeTypeMacvlan, linkTypeVLAN, linkTypePPP, linkTypeVRF)
	for kind := range kernelTunnelKinds {
		types = append(types, kind)
	}
	slices.Sort(types)
	return slices.Compact(types)
}

// HasInterfaceType reports whether info is an interface of the type wanted,
// without regard to case. An interface has two type words: the link type its
// backend reports, which on Linux is the rtnetlink kind ("device" for a
// physical port, which has no kind), and the type Ze's configuration gives that
// link ("ethernet" for the same port). An operator types either.
//
// A VLAN and a macvlan have no second word. CanonicalInterfaceType answers
// "ethernet" for any link it does not know that has a MAC, and both carry one,
// so they are answered before it is asked. A VLAN is told by its id too,
// for a backend that gives its subinterface another link type.
func HasInterfaceType(info *InterfaceInfo, wanted string) bool {
	if wanted == "" {
		return false
	}
	if strings.EqualFold(info.Type, wanted) {
		return true
	}
	if info.VlanID > 0 {
		return strings.EqualFold(linkTypeVLAN, wanted)
	}
	if info.Type == linkTypeVLAN {
		return false
	}
	if info.Type == zeTypeMacvlan {
		return false
	}
	return strings.EqualFold(CanonicalInterfaceType(info), wanted)
}

// DiscoverInterfaces enumerates OS network interfaces and classifies them
// by Ze interface type. Returns only types supported by Ze's YANG schema
// (ethernet, bridge, veth, dummy, loopback), sorted by type then name.
//
// On Linux, interface types are determined from netlink link types.
// On other platforms, loopback is detected by flags; all other interfaces
// with a MAC address are classified as ethernet.
func DiscoverInterfaces() ([]DiscoveredInterface, error) {
	b := GetBackend()
	if b == nil {
		return nil, ErrNoBackendLoaded
	}
	infos, err := b.ListInterfaces()
	if err != nil {
		return nil, err
	}

	// names maps each listed device's index to its name, so a member names
	// the bridge or bond it belongs to even when that is a kind discovery
	// does not keep.
	names := make(map[int]string, len(infos))
	for i := range infos {
		names[infos[i].Index] = infos[i].Name
	}

	var result []DiscoveredInterface
	for i := range infos {
		zeType := infoToZeType(&infos[i])
		if zeType == "" {
			continue
		}
		if zeType == linkTypeVRF {
			// ze init claims each device it finds, whatever its kind, and it has no
			// entry for a VRF device but that of an Ethernet port.
			zeType = zeTypeEthernet
		}
		di := DiscoveredInterface{
			Name:         infos[i].Name,
			Type:         zeType,
			MAC:          infos[i].MAC,
			PermanentMAC: infos[i].PermanentMAC,
			Master:       masterName(names, infos[i].MasterIndex),
			Alias:        infos[i].Alias,
		}
		if zeType == zeTypeWireguard {
			// Read per-device state via wgctrl so ze init can emit a
			// complete wireguard config block for a manually-created
			// netdev. Errors (missing wireguard module, insufficient
			// perms) are non-fatal: the entry is still discovered, the
			// emitter simply falls back to a skeleton with just the
			// interface name.
			if spec, specErr := b.GetWireguardDevice(infos[i].Name); specErr == nil {
				s := spec
				di.Wireguard = &s
			}
		}
		if zeType == zeTypeXFRM {
			if info, infoErr := b.GetXFRMInfo(infos[i].Name); infoErr == nil {
				di.XFRM = &info
			}
		}
		result = append(result, di)
	}

	sort.Slice(result, func(i, j int) bool {
		if result[i].Type != result[j].Type {
			return result[i].Type < result[j].Type
		}
		return result[i].Name < result[j].Name
	})

	return result, nil
}

// masterName answers the name of the device at index, from names: empty when
// index is zero (a member of none), and "ifindex <n>" when no listed device
// carries that index, so a membership is never reported as none.
func masterName(names map[int]string, index int) string {
	if index == 0 {
		return ""
	}
	if name, ok := names[index]; ok {
		return name
	}
	var b textbuf.Buffer
	return b.Str("ifindex ").Int(int64(index)).String()
}

// CanonicalInterfaceType maps an InterfaceInfo to a Ze/YANG interface type, and the
// device of a network instance, which has no interface list, to "vrf".
// It returns "" for link types not represented by Ze's interface schema.
func CanonicalInterfaceType(info *InterfaceInfo) string {
	return infoToZeType(info)
}

// infoToZeType maps an InterfaceInfo to a Ze interface type string, or to "vrf".
// Returns "" for link types not supported by Ze's YANG schema.
func infoToZeType(info *InterfaceInfo) string {
	// Non-Linux: show_other.go sets Type="loopback" explicitly.
	if info.Type == zeTypeLoopback {
		return zeTypeLoopback
	}
	// Linux: loopback is rtnetlink type "device" with name "lo".
	if info.Type == "device" && info.Name == "lo" {
		return zeTypeLoopback
	}
	if name, ok := kindNameForKernelLink(info.Type); ok {
		return name
	}
	// A VRF device has a MAC as a port has, and is none.
	if info.Type == linkTypeVRF {
		return linkTypeVRF
	}
	// Non-Linux fallback: interface with a real MAC is likely ethernet.
	if info.MAC != "" && info.MAC != "00:00:00:00:00:00" {
		return zeTypeEthernet
	}
	return "" // unsupported or indeterminate type
}
