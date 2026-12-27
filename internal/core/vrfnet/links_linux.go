// Design: docs/architecture/iface/management.md -- VRF devices, their members and sockets
// Overview: vrfnet.go -- OwnedAliasPrefix, the mark this file reads
// Related: members.go -- LinksInside, which tells the members in a list of links
// Related: links_other.go -- the answer on other systems

package vrfnet

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/core/nldump"
)

// InstanceLinks answers the kernel index of each link that belongs to a named network
// instance: the VRF devices that carry Ze's mark, and the links whose master is one
// of them. The map is empty on a router with no instance. A VRF device without the
// mark is no instance, so its links stay links of the default instance.
//
// The answer is the state of the kernel at the time of the call. A link that joins or
// leaves an instance later is not in it.
//
// Every reader asks here, so that a router with no instance pays little: the link table
// can be large, and it changes with every subscriber session that comes or goes. While a
// watcher has seen no instance (PresenceNone), the kernel is asked nothing. With no
// watcher, a router that has no l3mdev rule has no instance either.
func InstanceLinks() (map[int]struct{}, error) {
	return readInstanceLinks(
		CurrentPresence(),
		func() ([]iprule.Installed, error) { return iprule.List(unix.AF_INET) },
		func() ([]netlink.Link, error) { return nldump.Complete(netlink.LinkList) },
	)
}

// InstanceLinkNames answers the network instance name of each kernel link index
// that belongs to a named network instance: the Ze-marked VRF devices and the
// links whose master is one of them. Links of the default instance are omitted.
func InstanceLinkNames() (map[int]string, error) {
	return readInstanceLinkNames(
		CurrentPresence(),
		func() ([]iprule.Installed, error) { return iprule.List(unix.AF_INET) },
		func() ([]netlink.Link, error) { return nldump.Complete(netlink.LinkList) },
	)
}

func readInstanceLinks(presence Presence, rules func() ([]iprule.Installed, error), links func() ([]netlink.Link, error)) (map[int]struct{}, error) {
	switch presence {
	case PresenceInUse:
		// Somebody can have deleted the l3mdev rule. The members stay members.
	case PresenceNone:
		return map[int]struct{}{}, nil
	case PresenceUnspecified, PresenceUnknown:
		found, err := hasL3mdevRule(rules)
		if err != nil {
			return nil, err
		}
		if !found {
			return map[int]struct{}{}, nil
		}
	}
	all, err := links()
	if err != nil {
		return nil, fmt.Errorf("list the links of network instances: %w", err)
	}
	return InstanceLinksIn(all), nil
}

func readInstanceLinkNames(presence Presence, rules func() ([]iprule.Installed, error), links func() ([]netlink.Link, error)) (map[int]string, error) {
	switch presence {
	case PresenceInUse:
		// Somebody can have deleted the l3mdev rule. The members stay members.
	case PresenceNone:
		return map[int]string{}, nil
	case PresenceUnspecified, PresenceUnknown:
		found, err := hasL3mdevRule(rules)
		if err != nil {
			return nil, err
		}
		if !found {
			return map[int]string{}, nil
		}
	}
	all, err := links()
	if err != nil {
		return nil, fmt.Errorf("list the links of network instances: %w", err)
	}
	return InstanceLinkNamesIn(all), nil
}

// hasL3mdevRule reports whether the kernel holds the l3mdev rule. It adds the one of both
// families with the first VRF device, and without it no packet reaches the table of an
// instance.
func hasL3mdevRule(rules func() ([]iprule.Installed, error)) (bool, error) {
	installed, err := rules()
	if hasNoRuleSupport(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("look for network instances: %w", err)
	}
	return slices.ContainsFunc(installed, func(rule iprule.Installed) bool { return rule.L3mdev }), nil
}

// hasNoRuleSupport reports whether err says that the kernel was built without routing
// rules (EOPNOTSUPP), or without them for the family (EAFNOSUPPORT). A VRF device needs
// them, so such a kernel has no instance.
func hasNoRuleSupport(err error) bool {
	return errors.Is(err, unix.EOPNOTSUPP) || errors.Is(err, unix.EAFNOSUPPORT)
}

// InstanceTable answers the route table of the network instance whose device link is,
// and false for any other link, a VRF device without Ze's mark included. It says
// nothing about the instance a member is in: ask it about the member's master.
func InstanceTable(link netlink.Link) (uint32, bool) {
	device, isVRF := link.(*netlink.Vrf)
	if !isVRF {
		return 0, false
	}
	if !strings.HasPrefix(device.Alias, OwnedAliasPrefix) {
		return 0, false
	}
	return device.Table, true
}

// InstanceLinksIn is InstanceLinks for a reader that has listed the links itself, from a
// netlink socket of its own for instance. It asks the kernel nothing, so it does not look
// for the l3mdev rule.
func InstanceLinksIn(links []netlink.Link) map[int]struct{} {
	return LinksInside(netlinkLinksToLinks(links))
}

// InstanceLinkNamesIn is InstanceLinkNames for a reader that has listed the
// links itself. It asks the kernel nothing.
func InstanceLinkNamesIn(links []netlink.Link) map[int]string {
	return LinkInstances(netlinkLinksToLinks(links))
}

func netlinkLinksToLinks(links []netlink.Link) []Link {
	read := make([]Link, 0, len(links))
	for _, link := range links {
		attributes := link.Attrs()
		read = append(read, Link{
			Index:  attributes.Index,
			Master: attributes.MasterIndex,
			Name:   attributes.Name,
			Kind:   link.Type(),
			Alias:  attributes.Alias,
		})
	}
	return read
}
