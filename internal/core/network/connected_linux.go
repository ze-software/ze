// Design: docs/architecture/bgp/interface-event-reactions.md -- the addresses of the default network instance
// Overview: connected.go -- InterfacePrefixes, which reads these addresses

package network

import (
	"fmt"
	"net"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/nldump"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// InterfaceAddrs is net.InterfaceAddrs for the default network instance: it leaves out
// the addresses of each interface of a named network instance, and those of the device
// of the instance. A feature that chooses or checks an address of this router MUST read
// this one, because an address that only a member of an instance holds is not reached
// from the default instance.
//
// A router with no named instance gets every address of the host. It pays for one listing
// of its routing rules while nothing watches its links, and for nothing more than the
// addresses otherwise (vrfnet.InstanceLinks). A read that fails is an error, never an empty list.
func InterfaceAddrs() ([]net.Addr, error) {
	return InterfaceAddrsInInstance("")
}

// InterfaceAddrsInInstance returns the interface addresses belonging to instance.
// An empty instance or networkinstance.DefaultName reads the default network
// instance (leaving out every Ze-owned VRF device and its enslaved members).
// A named instance reads only that Ze-owned VRF device and its enslaved member
// interfaces. When the named VRF does not exist in the kernel (or lacks Ze's
// ownership mark), it returns nil without falling back to the default instance.
func InterfaceAddrsInInstance(instance string) ([]net.Addr, error) {
	var keep func(linkIndex int) bool
	if isDefaultInstance(instance) {
		inside, err := vrfnet.InstanceLinks()
		if err != nil {
			return nil, err
		}
		if len(inside) == 0 {
			return net.InterfaceAddrs()
		}
		keep = func(linkIndex int) bool {
			_, isInside := inside[linkIndex]
			return !isInside
		}
	} else {
		members, err := instanceLinkSet(instance)
		if err != nil {
			return nil, err
		}
		if len(members) == 0 {
			return nil, nil
		}
		keep = func(linkIndex int) bool {
			_, isMember := members[linkIndex]
			return isMember
		}
	}
	// One dump that gives the link of each address. net.Interface.Addrs would ask
	// for the whole table once for each interface.
	addresses, err := nldump.Complete(func() ([]netlink.Addr, error) {
		return netlink.AddrList(nil, netlink.FAMILY_ALL)
	})
	if err != nil {
		return nil, fmt.Errorf("list interface addresses: %w", err)
	}
	return netAddrsFromNetlink(addresses, keep), nil
}

// interfaceAddressesInInstance returns the addresses InterfaceAddrsInInstance
// returns, each with the name of its interface. It reads the link table beside the
// address table, so a caller that needs no name MUST use InterfacePrefixesInInstance.
func interfaceAddressesInInstance(instance string) ([]InterfaceAddress, error) {
	keep, err := instanceLinkFilter(instance)
	if err != nil {
		return nil, err
	}
	links, err := net.Interfaces()
	if err != nil {
		return nil, fmt.Errorf("list interfaces: %w", err)
	}
	names := make(map[int]string, len(links))
	for i := range links {
		names[links[i].Index] = links[i].Name
	}
	addresses, err := nldump.Complete(func() ([]netlink.Addr, error) {
		return netlink.AddrList(nil, netlink.FAMILY_ALL)
	})
	if err != nil {
		return nil, fmt.Errorf("list interface addresses: %w", err)
	}
	out := make([]InterfaceAddress, 0, len(addresses))
	for i := range addresses {
		address := &addresses[i]
		if !keep(address.LinkIndex) {
			continue
		}
		name, known := names[address.LinkIndex]
		if !known {
			// The interface went away between the two reads, and its address with it.
			continue
		}
		ipNet, ok := netOfAddress(address)
		if !ok {
			continue
		}
		prefix, ok := prefixOfNet(ipNet)
		if !ok {
			continue
		}
		out = append(out, InterfaceAddress{
			Interface: name,
			Prefix:    prefix,
			Unusable:  address.Flags&(unix.IFA_F_TENTATIVE|unix.IFA_F_DADFAILED) != 0,
		})
	}
	return out, nil
}

// instanceLinkFilter answers the question whether a link belongs to instance.
// The links of the default instance are those of no named one. A named instance
// that is absent, or that Ze does not own, has no link.
func instanceLinkFilter(instance string) (func(linkIndex int) bool, error) {
	if isDefaultInstance(instance) {
		inside, err := vrfnet.InstanceLinks()
		if err != nil {
			return nil, err
		}
		return func(linkIndex int) bool {
			_, isInside := inside[linkIndex]
			return !isInside
		}, nil
	}
	members, err := instanceLinkSet(instance)
	if err != nil {
		return nil, err
	}
	return func(linkIndex int) bool {
		_, isMember := members[linkIndex]
		return isMember
	}, nil
}

// instanceLinkSet returns the kernel link indices belonging to the named Ze
// network instance (the Ze-owned VRF device and its enslaved member links).
// An unknown or unowned VRF returns an empty map and nil error.
func instanceLinkSet(instance string) (map[int]struct{}, error) {
	links, err := nldump.Complete(netlink.LinkList)
	if err != nil {
		return nil, fmt.Errorf("list links for network instance %q: %w", instance, err)
	}
	return instanceMemberLinks(links, instance), nil
}

// instanceMemberLinks extracts the kernel link indices of the named Ze-owned
// VRF device and every link enslaved to it from links. A VRF device without
// Ze's ownership mark (vrfnet.InstanceTable) is ignored.
func instanceMemberLinks(links []netlink.Link, instance string) map[int]struct{} {
	vrfIndex := 0
	found := false
	for _, link := range links {
		if link.Attrs().Name != instance {
			continue
		}
		if _, owned := vrfnet.InstanceTable(link); !owned {
			continue
		}
		vrfIndex = link.Attrs().Index
		found = true
		break
	}
	if !found {
		return nil
	}
	members := map[int]struct{}{vrfIndex: {}}
	for _, link := range links {
		attrs := link.Attrs()
		if attrs.MasterIndex == vrfIndex {
			members[attrs.Index] = struct{}{}
		}
	}
	return members
}

func netAddrsFromNetlink(addresses []netlink.Addr, keep func(linkIndex int) bool) []net.Addr {
	out := make([]net.Addr, 0, len(addresses))
	for i := range addresses {
		address := &addresses[i]
		if !keep(address.LinkIndex) {
			continue
		}
		ipNet, ok := netOfAddress(address)
		if !ok {
			continue
		}
		out = append(out, ipNet)
	}
	return out
}

// netOfAddress answers address as net.InterfaceAddrs would, false when the
// kernel gave it no local address.
func netOfAddress(address *netlink.Addr) (*net.IPNet, bool) {
	if address.IPNet == nil {
		return nil, false
	}
	mask := address.Mask
	// The netlink library puts the prefix length of a point-to-point address on
	// its peer, and net.InterfaceAddrs on the local address.
	if address.Peer != nil {
		mask = address.Peer.Mask
	}
	return &net.IPNet{IP: address.IP, Mask: mask}, true
}
