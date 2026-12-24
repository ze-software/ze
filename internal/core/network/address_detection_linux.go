// Design: docs/architecture/bgp/interface-event-reactions.md -- a listener waits for an address in duplicate address detection

package network

import (
	"fmt"
	"net"
	"net/netip"
	"strconv"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/nldump"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// AddressInDetection reports whether an interface of the default network
// instance holds addr and the kernel still runs duplicate address detection on
// it, so a bind is refused now and works once the detection ends. A detection
// that failed is over: another host has the address. IPv4 has no such state.
//
// The call reads the kernel address table, so it belongs at a session or
// configuration boundary, never on a per-message path.
func AddressInDetection(addr netip.Addr) (bool, error) {
	addr = addr.Unmap()
	if !addr.Is6() {
		return false, nil
	}
	link := 0
	if zone := addr.Zone(); zone != "" {
		index, err := zoneLink(zone)
		if err != nil {
			return false, err
		}
		link = index
	}
	inside, err := vrfnet.InstanceLinks()
	if err != nil {
		return false, err
	}
	held, err := nldump.Complete(func() ([]netlink.Addr, error) {
		return netlink.AddrList(nil, netlink.FAMILY_V6)
	})
	if err != nil {
		return false, fmt.Errorf("list IPv6 interface addresses: %w", err)
	}
	return detectionRuns(held, inside, addr.WithZone(""), link), nil
}

// zoneLink answers the kernel index of the link that zone names, which is a
// name or the index itself.
func zoneLink(zone string) (int, error) {
	if index, err := strconv.Atoi(zone); err == nil {
		return index, nil
	}
	link, err := net.InterfaceByName(zone)
	if err != nil {
		return 0, fmt.Errorf("find the interface %q of the address: %w", zone, err)
	}
	return link.Index, nil
}

// detectionRuns reports whether held has addr in a detection that is not over.
// inside is the links of named instances, whose addresses do not count. link
// is the one link to look at, or 0 for every link.
func detectionRuns(held []netlink.Addr, inside map[int]struct{}, addr netip.Addr, link int) bool {
	for i := range held {
		candidate := &held[i]
		if _, isInside := inside[candidate.LinkIndex]; isInside {
			continue
		}
		if link != 0 && candidate.LinkIndex != link {
			continue
		}
		if candidate.IPNet == nil {
			continue
		}
		ip, valid := netip.AddrFromSlice(candidate.IP)
		if !valid {
			continue
		}
		if ip != addr {
			continue
		}
		if candidate.Flags&unix.IFA_F_DADFAILED != 0 {
			continue
		}
		if candidate.Flags&unix.IFA_F_TENTATIVE != 0 {
			return true
		}
	}
	return false
}
