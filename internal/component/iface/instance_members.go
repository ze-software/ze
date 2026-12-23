// Design: docs/architecture/iface/management.md -- which interfaces are in the default network instance
// Related: dispatch.go -- ListInterfaces, the list this file takes interfaces from

package iface

import "github.com/ze-software/ze/internal/core/vrfnet"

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
