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
	return AddressInDetectionInInstance("", addr)
}

// AddressInDetectionInInstance reports whether an interface of instance holds
// addr with IPv6 duplicate address detection still running. An empty instance
// or networkinstance.DefaultName checks the default instance; a named instance
// checks only that Ze-owned VRF device and its enslaved members. An unknown or
// absent named instance returns false without falling back to default.
func AddressInDetectionInInstance(instance string, addr netip.Addr) (bool, error) {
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
	var keep func(linkIndex int) bool
	if isDefaultInstance(instance) {
		inside, err := vrfnet.InstanceLinks()
		if err != nil {
			return false, err
		}
		keep = func(linkIndex int) bool {
			_, isInside := inside[linkIndex]
			return !isInside
		}
	} else {
		members, err := instanceLinkSet(instance)
		if err != nil {
			return false, err
		}
		if len(members) == 0 {
			return false, nil
		}
		keep = func(linkIndex int) bool {
			_, isMember := members[linkIndex]
			return isMember
		}
	}
	held, err := nldump.Complete(func() ([]netlink.Addr, error) {
		return netlink.AddrList(nil, netlink.FAMILY_V6)
	})
	if err != nil {
		return false, fmt.Errorf("list IPv6 interface addresses: %w", err)
	}
	return detectionRunsForLinks(held, keep, addr.WithZone(""), link), nil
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
	return detectionRunsForLinks(held, func(linkIndex int) bool {
		_, isInside := inside[linkIndex]
		return !isInside
	}, addr, link)
}

// detectionRunsInInstance reports whether held has addr in a running detection
// on one of members (the VRF device and enslaved links of a named instance).
func detectionRunsInInstance(held []netlink.Addr, members map[int]struct{}, addr netip.Addr, link int) bool {
	return detectionRunsForLinks(held, func(linkIndex int) bool {
		_, isMember := members[linkIndex]
		return isMember
	}, addr, link)
}

func detectionRunsForLinks(held []netlink.Addr, keep func(linkIndex int) bool, addr netip.Addr, link int) bool {
	for i := range held {
		candidate := &held[i]
		if !keep(candidate.LinkIndex) {
			continue
		}
		if link != 0 {
			if candidate.LinkIndex != link {
				continue
			}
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
