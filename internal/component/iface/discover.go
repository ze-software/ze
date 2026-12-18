// Design: docs/features/interfaces.md — OS interface discovery
// Overview: iface.go — shared types and topic constants
// Related: validators.go -- MAC address CompleteFn for config validator registry

package iface

import (
	"sort"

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
)

// SupportedTypes returns the canonical list of Ze interface type names
// matching the YANG schema list/container names. Used by UI components
// that need to enumerate interface types without hardcoding the list.
func SupportedTypes() []string {
	return []string{
		zeTypeEthernet,
		TypeBridge,
		TypeVeth,
		TypeDummy,
		zeTypeTunnel,
		zeTypeWireguard,
		zeTypeXFRM,
		zeTypeLoopback,
	}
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

// CanonicalInterfaceType maps an InterfaceInfo to a Ze/YANG interface type.
// It returns "" for link types not represented by Ze's interface schema.
func CanonicalInterfaceType(info *InterfaceInfo) string {
	return infoToZeType(info)
}

// infoToZeType maps an InterfaceInfo to a Ze interface type string.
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
	if kernelTunnelKinds[info.Type] {
		return zeTypeTunnel
	}
	if info.Type == zeTypeWireguard {
		return zeTypeWireguard
	}
	if info.Type == zeTypeXFRM {
		return zeTypeXFRM
	}
	switch info.Type {
	case "device":
		return zeTypeEthernet
	case TypeBridge:
		return TypeBridge
	case TypeVeth:
		return TypeVeth
	case TypeDummy:
		return TypeDummy
	}
	// Non-Linux fallback: interface with a real MAC is likely ethernet.
	if info.MAC != "" && info.MAC != "00:00:00:00:00:00" {
		return zeTypeEthernet
	}
	return "" // unsupported or indeterminate type
}
