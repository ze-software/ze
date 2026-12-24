package network

import (
	"net"
	"net/netip"
	"testing"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"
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
