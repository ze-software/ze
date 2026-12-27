// Design: docs/architecture/iface/management.md -- VRF devices, their members and sockets
// Overview: vrfnet.go -- OwnedAliasPrefix, the mark this file reads
// Related: links_linux.go -- InstanceLinks, which lists the links of the kernel itself

package vrfnet

import "strings"

// LinkKindVRF is the kernel's name for the kind of a VRF device.
const LinkKindVRF = "vrf"

// Link is what tells whether a link belongs to a named network instance. Index and Master
// are of one numbering, that of the list the link comes from. Master is 0 for a link with
// no master. Name is the kernel interface name of the link (the network instance name for
// a Ze-owned VRF device).
type Link struct {
	Index  int
	Master int
	Name   string
	Kind   string
	Alias  string
}

// LinkInstances answers the network instance name of each link that belongs to
// a named network instance: the VRF devices that carry Ze's mark, and the links
// whose master is one of them. Links of the default instance (including members
// of an unmarked VRF device) are absent from the returned map.
//
// It is for a reader that has the list of links already. It asks the kernel
// nothing, and the answer is as old as the list.
func LinkInstances(links []Link) map[int]string {
	devices := make(map[int]string)
	for i := range links {
		if links[i].isInstance() {
			devices[links[i].Index] = links[i].Name
		}
	}
	if len(devices) == 0 {
		return devices
	}
	instances := make(map[int]string, len(devices))
	for i := range links {
		if name, isDevice := devices[links[i].Index]; isDevice {
			instances[links[i].Index] = name
			continue
		}
		if name, isMember := devices[links[i].Master]; isMember {
			instances[links[i].Index] = name
		}
	}
	return instances
}

// LinksInside answers the index of each link that belongs to a named network instance:
// the VRF devices that carry Ze's mark, and the links whose master is one of them. The
// map is empty when links hold no such device. A VRF device without the mark is no
// instance, so its links stay links of the default instance.
//
// It is for a reader that has the list of links already. It asks the kernel nothing, and
// the answer is as old as the list.
func LinksInside(links []Link) map[int]struct{} {
	devices := make(map[int]struct{})
	for i := range links {
		if links[i].isInstance() {
			devices[links[i].Index] = struct{}{}
		}
	}
	if len(devices) == 0 {
		return devices
	}
	inside := make(map[int]struct{}, len(devices))
	for i := range links {
		_, isDevice := devices[links[i].Index]
		_, isMember := devices[links[i].Master]
		if isDevice || isMember {
			inside[links[i].Index] = struct{}{}
		}
	}
	return inside
}

func (l *Link) isInstance() bool {
	if l.Kind != LinkKindVRF {
		return false
	}
	return strings.HasPrefix(l.Alias, OwnedAliasPrefix)
}
