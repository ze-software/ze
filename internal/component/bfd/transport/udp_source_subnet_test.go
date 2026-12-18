// VALIDATES: Send refuses a single-hop packet whose local address is in no
// subnet its interface shares with the peer (RFC 5881 Section 6: "On a
// multiaccess network, BFD Control packets MUST be transmitted with source and
// destination addresses that are part of the subnet"), egressLink.sources keeps
// the two exemptions the destination check has, and a loopback interface, which
// is no multiaccess network, takes any address it holds.
// PREVENTS: a session pinned to an address of another link, a loopback address
// for one, sending from it on this link: the neighbor hears a source that is on
// none of its subnets. And a session between two /128 addresses of a loopback
// refused every packet, which TestRFC5881EachProtocolSessionEncapsulatedInItsProtocol
// runs on Linux.
package transport

import (
	"errors"
	"net"
	"net/netip"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/bfd/api"
)

func TestSourceMustShareTheSubnetWithThePeer(t *testing.T) {
	cases := []struct {
		name, local, peer string
		pointToLink       bool
		loopback          bool
		want              bool
	}{
		{name: "in the peer's subnet", local: "10.58.1.1", peer: "10.58.1.2", want: true},
		{name: "on no subnet of the link", local: "192.0.2.1", peer: "10.58.1.2"},
		{name: "in another subnet of the link", local: "10.58.2.1", peer: "10.58.1.2"},
		{name: "off subnet on a point-to-point link", local: "192.0.2.1", peer: "10.58.1.2", pointToLink: true, want: true},
		{name: "IPv6 link-local pair", local: "fe80::1", peer: "fe80::2", want: true},
		{name: "global IPv6 of the link to a link-local peer", local: "fd00:5881:1::1", peer: "fe80::2", want: true},
		{name: "global IPv6 off the link to a link-local peer", local: "2001:db8::1", peer: "fe80::2"},
		{name: "none, the kernel chooses", peer: "10.58.1.2", want: true},
		{name: "two /128 of a loopback", local: "fd00:5881::1", peer: "fd00:5881::2", loopback: true, want: true},
		{name: "two /128 of a multiaccess link", local: "fd00:5881::1", peer: "fd00:5881::2"},
		{name: "an address the loopback does not hold", local: "192.0.2.1", peer: "10.58.1.2", loopback: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			link := subnetExemptionLink(tc.pointToLink)
			link.loopback = tc.loopback
			link.subnets = append(link.subnets, netip.MustParsePrefix("10.58.2.0/24"),
				netip.MustParsePrefix("fd00:5881::1/128"), netip.MustParsePrefix("fd00:5881::2/128"))
			var local netip.Addr
			if tc.local != "" {
				local = netip.MustParseAddr(tc.local)
			}
			if got := link.sources(local, netip.MustParseAddr(tc.peer)); got != tc.want {
				t.Errorf("sources(%s, %s) = %v, want %v", local, tc.peer, got, tc.want)
			}
		})
	}
}

// hostLoopback answers the name of the host's loopback interface.
func hostLoopback(t *testing.T) string {
	t.Helper()
	links, err := net.Interfaces()
	if err != nil {
		t.Fatalf("Interfaces: %v", err)
	}
	for i := range links {
		if links[i].Flags&net.FlagLoopback != 0 {
			return links[i].Name
		}
	}
	t.Fatal("the host has no loopback interface")
	return ""
}

// TestEgressLinkKnowsTheHostLoopback ties the loopback case of the table above
// to what egressLinkOf reads from the host.
func TestEgressLinkKnowsTheHostLoopback(t *testing.T) {
	loopback := hostLoopback(t)
	link, err := (&UDP{}).egressLinkOf(loopback)
	if err != nil {
		t.Fatalf("egressLinkOf(%s): %v", loopback, err)
	}
	if !link.loopback {
		t.Errorf("egressLinkOf(%s) does not say the interface is a loopback", loopback)
	}
}

// TestSendRefusesASourceOffTheSubnet sends over the host's loopback interface,
// whose 127.0.0.0/8 holds the peer and not the local address.
func TestSendRefusesASourceOffTheSubnet(t *testing.T) {
	loopback := hostLoopback(t)
	u := &UDP{Bind: netip.MustParseAddrPort("127.0.0.1:0"), Mode: api.SingleHop}
	if err := u.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { u.Stop() }) //nolint:errcheck // Test cleanup; the transport is discarded.

	out := Outbound{
		To: netip.MustParseAddr("127.0.0.1"), Local: netip.MustParseAddr("192.0.2.77"),
		Interface: loopback, Mode: api.SingleHop, Bytes: make([]byte, 24),
	}
	err := u.Send(out)
	if !errors.Is(err, errUDPSourceOffSubnet) {
		t.Fatalf("Send from 192.0.2.77 on %s: err = %v, want errUDPSourceOffSubnet", loopback, err)
	}
	for _, want := range []string{"local 192.0.2.77", "peer 127.0.0.1", "interface " + loopback} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal %q does not say %q", err, want)
		}
	}
}
