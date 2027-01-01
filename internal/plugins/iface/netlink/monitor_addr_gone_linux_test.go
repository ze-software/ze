//go:build linux

// Design: docs/features/interfaces.md -- Bus Topics: the address events of the network instances
// Related: monitor_instance_linux.go -- followLink, goneBeforeMove, linkAddresses

package ifacenetlink

import (
	"net"
	"net/netip"
	"testing"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/report"
)

// VALIDATES: an address that the kernel removed from a member before it took the member out
// of its instance is never announced in the default instance, when the message of the move is
// read first. Its removal then names the table of its addition. An address that the member
// keeps moves all the same.
// PREVENTS: a connected route, a router ID or a BGP next hop taken for a moment from an
// address of a member that a refused commit takes back.
// METHOD: the link message is given to the monitor before the address message, which is the
// order that two sockets allow.
//
// MUTATION: make goneBeforeMove answer nil.
func TestAddressRemovedBeforeItsInterfaceMoves(t *testing.T) {
	m, bus, kernel := newInstanceMonitor(redIndex)
	tellLink(m, unix.RTM_NEWLINK, kernel[redIndex])
	tellLink(m, unix.RTM_NEWLINK, kernel[memberIndex])
	m.handleAddrUpdate(gatewayAddr())
	kept := gatewayAddr()
	kept.LinkAddress = net.IPNet{IP: net.IPv4(192, 0, 2, 9).To4(), Mask: net.CIDRMask(24, 32)}
	m.handleAddrUpdate(kept)

	// The kernel removed the first address, then took member0 out of red.
	kernel[memberIndex] = memberLink(0)
	m.linkAddresses = func(int) (map[netip.Prefix]bool, error) {
		return map[netip.Prefix]bool{netip.MustParsePrefix("192.0.2.9/24"): true}, nil
	}
	tellLink(m, unix.RTM_NEWLINK, kernel[memberIndex])
	removal := gatewayAddr()
	removal.NewAddr = false
	m.handleAddrUpdate(removal)

	requireAddressEvents(t, bus,
		"instance-addr-added "+memberAddress+" 1001",
		"instance-addr-added 192.0.2.9 1001",
		"instance-addr-removed 192.0.2.9 1001",
		"addr-added 192.0.2.9 0",
		"instance-addr-removed "+memberAddress+" 1001",
	)
}

// VALIDATES: when the kernel does not say which addresses an interface has, they all move as
// the link message says.
// PREVENTS: the addresses of a member left in the table of an instance that it has left,
// because one netlink request failed.
//
// MUTATION: make goneBeforeMove count every address as gone after an error.
func TestAddressesMoveWhenTheKernelDoesNotListThem(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	m, bus, kernel := newInstanceMonitor(redIndex)
	tellLink(m, unix.RTM_NEWLINK, kernel[redIndex])
	tellLink(m, unix.RTM_NEWLINK, kernel[memberIndex])
	m.handleAddrUpdate(gatewayAddr())
	kernel[memberIndex] = memberLink(0)
	m.linkAddresses = func(int) (map[netip.Prefix]bool, error) { return nil, unix.ENOBUFS }
	tellLink(m, unix.RTM_NEWLINK, kernel[memberIndex])
	requireAddressEvents(t, bus,
		"instance-addr-added "+memberAddress+" 1001",
		"instance-addr-removed "+memberAddress+" 1001",
		"addr-added "+memberAddress+" 0",
	)
}

// VALIDATES: linkAddresses names the addresses of a real interface as the monitor does.
// PREVENTS: every address of an interface counting as gone because the two forms differ,
// so that none follows its interface into another instance.
// METHOD: each address of the loopback is given to handleAddrUpdate as the kernel sends it,
// and the key that the monitor keeps must be in the answer.
func TestLinkAddressesHasTheFormOfTheMonitor(t *testing.T) {
	loopback, err := netlink.LinkByName("lo")
	if err != nil {
		t.Fatal(err)
	}
	listed, err := netlink.AddrList(loopback, netlink.FAMILY_ALL)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) == 0 {
		t.Skip("the loopback of this network namespace has no address")
	}
	index := loopback.Attrs().Index
	m, _ := newTestMonitor()
	m.linkNames.Store(index, "lo")
	for i := range listed {
		m.handleAddrUpdate(netlink.AddrUpdate{LinkIndex: index, LinkAddress: *listed[i].IPNet, Flags: listed[i].Flags, NewAddr: true})
	}
	present, err := linkAddresses(index)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.addresses) == 0 {
		t.Fatalf("the monitor kept none of %v", listed)
	}
	for key := range m.addresses {
		if !present[key.prefix] {
			t.Errorf("linkAddresses does not have %s, which the monitor holds; it answered %v", key.prefix, present)
		}
	}
}
