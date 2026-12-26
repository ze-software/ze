package network

import (
	"net"
	"net/netip"
	"testing"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/vrfnet"
)

// TestAddressInDetectionReadsTheFlags checks which rows of the kernel address
// table say that an address is in duplicate address detection.
//
// VALIDATES: spec-bgp-netns AC-13 -- a running detection is told from one that
// ended or failed, and only links of the default instance count.
// PREVENTS: a BGP listener that waits for an address another host has, or for
// one that a named network instance holds.
//
// MUTATION: drop the IFA_F_DADFAILED test and the failed row answers true.
func TestAddressInDetectionReadsTheFlags(t *testing.T) {
	const wanted = "2001:db8::1"
	row := func(address string, link, flags int) netlink.Addr {
		return netlink.Addr{
			IPNet:     &net.IPNet{IP: net.ParseIP(address), Mask: net.CIDRMask(64, 128)},
			LinkIndex: link,
			Flags:     flags,
		}
	}
	inside := map[int]struct{}{7: {}}
	tests := map[string]struct {
		held []netlink.Addr
		link int
		want bool
	}{
		"running":           {held: []netlink.Addr{row(wanted, 2, unix.IFA_F_TENTATIVE)}, want: true},
		"ended":             {held: []netlink.Addr{row(wanted, 2, unix.IFA_F_PERMANENT)}},
		"failed":            {held: []netlink.Addr{row(wanted, 2, unix.IFA_F_TENTATIVE|unix.IFA_F_DADFAILED)}},
		"another address":   {held: []netlink.Addr{row("2001:db8::2", 2, unix.IFA_F_TENTATIVE)}},
		"in an instance":    {held: []netlink.Addr{row(wanted, 7, unix.IFA_F_TENTATIVE)}},
		"on the named link": {held: []netlink.Addr{row(wanted, 2, unix.IFA_F_TENTATIVE)}, link: 2, want: true},
		"on another link":   {held: []netlink.Addr{row(wanted, 3, unix.IFA_F_TENTATIVE)}, link: 2},
		"no rows":           {},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			got := detectionRuns(test.held, inside, netip.MustParseAddr(wanted), test.link)
			if got != test.want {
				t.Fatalf("detectionRuns = %v, want %v", got, test.want)
			}
		})
	}
}

// TestInstanceMemberLinksAndDADIsolation checks pure link-set extraction,
// address filtering, and DAD checks across default, named VRFs, hand-made VRFs,
// and unknown instances without requiring kernel namespaces.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine AC-40 -- named instance readers see
// only that Ze-owned VRF device and its enslaved members; unknown or unowned
// VRFs fail closed.
// PREVENTS: Cross-VRF address or DAD bleed between VRFs or fallback to default.
func TestInstanceMemberLinksAndDADIsolation(t *testing.T) {
	makeDummy := func(idx, master int, name string) *netlink.Dummy {
		d := &netlink.Dummy{}
		d.Index = idx
		d.MasterIndex = master
		d.Name = name
		return d
	}
	makeVRF := func(idx int, name, alias string, table uint32) *netlink.Vrf {
		v := &netlink.Vrf{Table: table}
		v.Index = idx
		v.Name = name
		v.Alias = alias
		return v
	}
	links := []netlink.Link{
		makeDummy(2, 0, "eth0"),
		makeVRF(10, "red", vrfnet.OwnedAliasPrefix+"red", 1001),
		makeDummy(11, 10, "eth1"),
		makeVRF(20, "blue", vrfnet.OwnedAliasPrefix+"blue", 1002),
		makeDummy(21, 20, "eth2"),
		makeVRF(30, "hand", "manual", 900),
		makeDummy(31, 30, "eth3"),
	}

	redLinks := instanceMemberLinks(links, "red")
	if len(redLinks) != 2 {
		t.Fatalf("red links = %v, want indices 10 and 11", redLinks)
	}
	if _, ok := redLinks[10]; !ok {
		t.Fatal("red VRF device missing from redLinks")
	}
	if _, ok := redLinks[11]; !ok {
		t.Fatal("red member eth1 missing from redLinks")
	}

	if got := instanceMemberLinks(links, "hand"); len(got) != 0 {
		t.Fatalf("unowned VRF hand returned %v, want empty", got)
	}
	if got := instanceMemberLinks(links, "missing"); len(got) != 0 {
		t.Fatalf("unknown VRF missing returned %v, want empty", got)
	}

	row := func(address string, link, flags int) netlink.Addr {
		return netlink.Addr{
			IPNet:     &net.IPNet{IP: net.ParseIP(address), Mask: net.CIDRMask(64, 128)},
			LinkIndex: link,
			Flags:     flags,
		}
	}
	const sharedV6 = "2001:db8::1"
	held := []netlink.Addr{
		row(sharedV6, 2, unix.IFA_F_PERMANENT),
		row(sharedV6, 11, unix.IFA_F_TENTATIVE),
		row(sharedV6, 21, unix.IFA_F_TENTATIVE|unix.IFA_F_DADFAILED),
	}
	target := netip.MustParseAddr(sharedV6)
	inside := vrfnet.InstanceLinksIn(links)
	blueLinks := instanceMemberLinks(links, "blue")

	if detectionRuns(held, inside, target, 0) {
		t.Fatal("default instance reported DAD running for address tentative only in red")
	}
	if !detectionRunsInInstance(held, redLinks, target, 0) {
		t.Fatal("red did not report DAD running on its member eth1")
	}
	if detectionRunsInInstance(held, blueLinks, target, 0) {
		t.Fatal("blue reported DAD running for DADFAILED address")
	}
	if detectionRunsInInstance(held, nil, target, 0) {
		t.Fatal("absent VRF reported DAD running")
	}

	redAddrs := netAddrsFromNetlink(held, func(linkIndex int) bool {
		_, ok := redLinks[linkIndex]
		return ok
	})
	if len(redAddrs) != 1 {
		t.Fatalf("redAddrs = %v, want 1 address", redAddrs)
	}
}
