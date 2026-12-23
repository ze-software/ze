// Design: docs/architecture/bgp/interface-event-reactions.md -- the addresses of the default network instance
// Overview: connected.go -- InterfacePrefixes, which reads these addresses

package network

import (
	"fmt"
	"net"

	"github.com/vishvananda/netlink"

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
	inside, err := vrfnet.InstanceLinks()
	if err != nil {
		return nil, err
	}
	if len(inside) == 0 {
		return net.InterfaceAddrs()
	}
	// One dump that gives the link of each address. net.Interface.Addrs would ask
	// for the whole table once for each interface.
	addresses, err := nldump.Complete(func() ([]netlink.Addr, error) {
		return netlink.AddrList(nil, netlink.FAMILY_ALL)
	})
	if err != nil {
		return nil, fmt.Errorf("list interface addresses: %w", err)
	}
	out := make([]net.Addr, 0, len(addresses))
	for i := range addresses {
		address := &addresses[i]
		if _, isInside := inside[address.LinkIndex]; isInside {
			continue
		}
		if address.IPNet == nil {
			continue
		}
		mask := address.Mask
		// The netlink library puts the prefix length of a point-to-point address on
		// its peer, and net.InterfaceAddrs on the local address.
		if address.Peer != nil {
			mask = address.Peer.Mask
		}
		out = append(out, &net.IPNet{IP: address.IP, Mask: mask})
	}
	return out, nil
}
