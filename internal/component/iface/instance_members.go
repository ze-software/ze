// Design: docs/architecture/iface/management.md -- which interfaces belong to the default or a named network instance
// Related: dispatch.go -- ListInterfaces, the list this file takes interfaces from

package iface

import (
	"net/netip"
	"strings"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/vrfnet"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// ListDefaultInstanceInterfaces is ListInterfaces without the interfaces of the named
// network instances: the device of each instance, and its members. An interface in a VRF
// device that Ze did not make stays in the list. A feature of the default instance that
// chooses or checks an address of this router MUST read this list, because an address
// that only a member of an instance holds is not reached from the default one.
//
// The list itself tells which interfaces those are. vrfnet.InstanceLinks answers indexes
// of the kernel, and an index of the VPP backend can be equal to one of another device.
func ListDefaultInstanceInterfaces() ([]InterfaceInfo, error) {
	infos, err := ListInterfaces()
	if err != nil {
		return nil, err
	}
	links := make([]vrfnet.Link, len(infos))
	for i := range infos {
		links[i] = vrfnet.Link{
			Index: infos[i].Index, Master: infos[i].MasterIndex, Kind: infos[i].Type, Alias: infos[i].Alias,
		}
	}
	inside := vrfnet.LinksInside(links)
	if len(inside) == 0 {
		return infos, nil
	}
	out := make([]InterfaceInfo, 0, len(infos))
	for i := range infos {
		if _, isInside := inside[infos[i].Index]; !isInside {
			out = append(out, infos[i])
		}
	}
	return out, nil
}

// ListInstanceInterfaces returns the interfaces belonging to the network instance
// named by name. An empty name or networkinstance.DefaultName returns
// ListDefaultInstanceInterfaces. For a named instance it returns the Ze-owned VRF
// device with that name and every interface enslaved to it (never default-instance
// interfaces, another instance's interfaces, or a VRF device Ze did not create).
// When no Ze-owned VRF device named name exists, it returns nil, nil.
func ListInstanceInterfaces(name string) ([]InterfaceInfo, error) {
	if name == "" {
		return ListDefaultInstanceInterfaces()
	}
	if name == networkinstance.DefaultName {
		return ListDefaultInstanceInterfaces()
	}
	infos, err := ListInterfaces()
	if err != nil {
		return nil, err
	}
	vrfIndex := -1
	for i := range infos {
		if infos[i].Name != name {
			continue
		}
		if infos[i].Type != vrfnet.LinkKindVRF {
			continue
		}
		if !strings.HasPrefix(infos[i].Alias, vrfnet.OwnedAliasPrefix) {
			continue
		}
		vrfIndex = infos[i].Index
		break
	}
	if vrfIndex < 0 {
		return nil, nil
	}
	out := make([]InterfaceInfo, 0, len(infos))
	for i := range infos {
		if infos[i].Index == vrfIndex || infos[i].MasterIndex == vrfIndex {
			out = append(out, infos[i])
		}
	}
	return out, nil
}

// ConfiguredInstanceInterfaces parses the interface section among sections and
// returns one InterfaceInfo per enabled configured interface whose OS device
// name appears in members, carrying its configured IPv4 and IPv6 prefixes.
// Protocols that derive an instance-scoped address during offline validation or
// before the kernel VRF device exists (such as OSPF Router ID derivation) use
// this so candidate member addresses stay strictly isolated to members.
func ConfiguredInstanceInterfaces(sections []sdk.ConfigSection, members []string) ([]InterfaceInfo, error) {
	if len(members) == 0 {
		return nil, nil
	}
	cfg, err := parseIfaceSections(sections)
	if err != nil {
		return nil, err
	}
	want := make(map[string]struct{}, len(members))
	for _, m := range members {
		want[m] = struct{}{}
	}
	var out []InterfaceInfo
	for _, e := range allIfaceEntries(cfg) {
		if e.Disable {
			continue
		}
		device := e.Name
		if e.OSName != "" {
			device = e.OSName
		}
		for i := range e.Units {
			u := &e.Units[i]
			if u.Disable {
				continue
			}
			osName := unitOSName(device, u)
			if _, ok := want[osName]; !ok {
				continue
			}
			info := InterfaceInfo{Name: osName, Type: linkTypeDevice, AddressesRead: true}
			for _, cidr := range u.Addresses {
				p, parseErr := netip.ParsePrefix(cidr)
				if parseErr != nil {
					continue
				}
				fam := neighborTokenIPv6
				if p.Addr().Is4() {
					fam = neighborTokenIPv4
				}
				info.Addresses = append(info.Addresses, AddrInfo{
					Address:      p.Addr().String(),
					PrefixLength: p.Bits(),
					Family:       fam,
				})
			}
			out = append(out, info)
		}
	}
	return out, nil
}
