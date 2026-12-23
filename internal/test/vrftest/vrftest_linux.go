// Design: docs/architecture/iface/management.md -- VRF devices and their members
//
// Package vrftest makes VRF devices and their members for a test. The test MUST be in
// a network namespace of its own (internal/test/userns).
package vrftest

import (
	"errors"
	"net"
	"testing"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"
)

// AddDevice makes a VRF device that is up, with this routing table and this interface
// alias. An empty alias sets none. A kernel without the VRF driver skips the test.
func AddDevice(t *testing.T, name string, table uint32, alias string) netlink.Link {
	t.Helper()
	attributes := netlink.NewLinkAttrs()
	attributes.Name = name
	link := &netlink.Vrf{LinkAttrs: attributes, Table: table}
	err := netlink.LinkAdd(link)
	if errors.Is(err, unix.EOPNOTSUPP) {
		t.Skip("this kernel has no VRF driver (CONFIG_NET_VRF)")
	}
	if err != nil {
		t.Fatalf("add VRF device %s: %v", name, err)
	}
	if alias != "" {
		if err := netlink.LinkSetAlias(link, alias); err != nil {
			t.Fatalf("set the alias of %s: %v", name, err)
		}
	}
	if err := netlink.LinkSetUp(link); err != nil {
		t.Fatalf("set %s up: %v", name, err)
	}
	return link
}

// AddDummy makes a dummy interface that is up and has these addresses, each with its
// prefix length. A nil master leaves it in the default network instance.
func AddDummy(t *testing.T, name string, master netlink.Link, addresses ...string) netlink.Link {
	t.Helper()
	attributes := netlink.NewLinkAttrs()
	attributes.Name = name
	link := &netlink.Dummy{LinkAttrs: attributes}
	if err := netlink.LinkAdd(link); err != nil {
		t.Fatalf("add dummy %s: %v", name, err)
	}
	// The master comes first: a join takes the interface down, and with it its IPv6
	// addresses.
	if master != nil {
		if err := netlink.LinkSetMaster(link, master); err != nil {
			t.Fatalf("put %s in %s: %v", name, master.Attrs().Name, err)
		}
	}
	if err := netlink.LinkSetUp(link); err != nil {
		t.Fatalf("set %s up: %v", name, err)
	}
	for _, address := range addresses {
		AddAddress(t, link, address)
	}
	return link
}

// AddAddress gives link one address with its prefix length, ready for use at once.
func AddAddress(t *testing.T, link netlink.Link, address string) {
	t.Helper()
	ip, network, err := net.ParseCIDR(address)
	if err != nil {
		t.Fatal(err)
	}
	entry := &netlink.Addr{IPNet: &net.IPNet{IP: ip, Mask: network.Mask}}
	if ip.To4() == nil {
		entry.Flags = unix.IFA_F_NODAD
	}
	if err := netlink.AddrAdd(link, entry); err != nil {
		t.Fatalf("add %s to %s: %v", address, link.Attrs().Name, err)
	}
}
