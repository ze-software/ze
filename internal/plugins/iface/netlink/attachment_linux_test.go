// Design: docs/architecture/bgp/interface-event-reactions.md -- how a session learns whether its peer is behind a gateway
// Related: attachment_linux.go -- routeAttachment, attachmentOptions

//go:build linux

package ifacenetlink

import (
	"errors"
	"net"
	"net/netip"
	"slices"
	"testing"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/core/network"
)

// attachmentDevice names the interfaces of these routes: 2 is eth0, 3 is eth1.
func attachmentDevice(index int) (string, error) {
	name, ok := map[int]string{2: "eth0", 3: "eth1"}[index]
	if !ok {
		return "", errors.New("no such interface")
	}
	return name, nil
}

// TestRouteAttachment reads the route shapes the kernel answers for a peer.
//
// VALIDATES: a route with no gateway, or whose gateway is the peer itself, puts
// the peer on a link of this host, also when another path has a gateway. Every
// Link-Local gateway is answered with its device, whichever family the peer has.
// PREVENTS: the peer of a point-to-point /32 or unnumbered link read as more
// than one IP hop away, a Link-Local gateway the caller cannot compare, and an
// answer the kernel left incomplete read as "no gateway".
func TestRouteAttachment(t *testing.T) {
	remote := netip.MustParseAddr("10.0.0.2")
	peer, router := net.ParseIP("10.0.0.2"), net.ParseIP("192.0.2.1")
	via := &netlink.Via{AddrFamily: 10, Addr: net.ParseIP("fe80::2")}
	viaGlobal := &netlink.Via{AddrFamily: 10, Addr: net.ParseIP("2001:db8::2")}
	remote6, linkLocal := netip.MustParseAddr("2001:db8::2"), net.ParseIP("fe80::2")
	first := network.LinkLocalGateway{Address: netip.MustParseAddr("fe80::2"), Device: "eth0"}
	second := network.LinkLocalGateway{Address: netip.MustParseAddr("fe80::3"), Device: "eth1"}
	for _, tc := range []struct {
		name     string
		remote   netip.Addr
		route    netlink.Route
		want     network.Attachment
		gateways []network.LinkLocalGateway
	}{
		{"point-to-point or on-link route", remote, netlink.Route{LinkIndex: 2}, network.AttachmentOnLink, nil},
		{"gateway is the peer itself", remote, netlink.Route{LinkIndex: 2, Gw: peer}, network.AttachmentOnLink, nil},
		{"another router", remote, netlink.Route{LinkIndex: 2, Gw: router}, network.AttachmentGateway, nil},
		{"IPv4 link-local router", remote, netlink.Route{LinkIndex: 2, Gw: net.ParseIP("169.254.0.1")}, network.AttachmentGateway, nil},
		{"Link-Local gateway of the other family", remote, netlink.Route{LinkIndex: 2, Via: via}, network.AttachmentLinkLocalGateway, []network.LinkLocalGateway{first}},
		{"global gateway of the other family", remote, netlink.Route{LinkIndex: 2, Via: viaGlobal}, network.AttachmentAmbiguous, nil},
		{"one path on the link", remote, netlink.Route{MultiPath: []*netlink.NexthopInfo{{LinkIndex: 2, Gw: router}, {LinkIndex: 3}}}, network.AttachmentOnLink, nil},
		{"every path through a router", remote, netlink.Route{MultiPath: []*netlink.NexthopInfo{{LinkIndex: 2, Gw: router}, {LinkIndex: 3, Gw: router}}}, network.AttachmentGateway, nil},
		{"IPv6, Link-Local gateway", remote6, netlink.Route{LinkIndex: 2, Gw: linkLocal}, network.AttachmentLinkLocalGateway, []network.LinkLocalGateway{first}},
		{"IPv6, two Link-Local gateways", remote6, netlink.Route{MultiPath: []*netlink.NexthopInfo{{LinkIndex: 2, Gw: linkLocal}, {LinkIndex: 3, Gw: net.ParseIP("fe80::3")}}}, network.AttachmentLinkLocalGateway, []network.LinkLocalGateway{first, second}},
		{"IPv6, global gateway", remote6, netlink.Route{LinkIndex: 2, Gw: net.ParseIP("2001:db8:1::1")}, network.AttachmentGateway, nil},
		{"IPv6, on-link route", remote6, netlink.Route{LinkIndex: 2}, network.AttachmentOnLink, nil},
		{"IPv6, one path on the link", remote6, netlink.Route{MultiPath: []*netlink.NexthopInfo{{LinkIndex: 2, Gw: linkLocal}, {LinkIndex: 3}}}, network.AttachmentOnLink, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := routeAttachment(tc.remote, []netlink.Route{tc.route}, attachmentDevice)
			if err != nil {
				t.Fatal(err)
			}
			if got.Attachment != tc.want {
				t.Fatalf("attachment = %d, want %d", got.Attachment, tc.want)
			}
			if !slices.Equal(got.Gateways, tc.gateways) {
				t.Fatalf("gateways = %v, want %v", got.Gateways, tc.gateways)
			}
		})
	}
	for _, tc := range []struct {
		name   string
		routes []netlink.Route
	}{
		{"no route", nil},
		{"a path that names no interface", []netlink.Route{{}}},
		{"a gateway on an interface that is gone", []netlink.Route{{LinkIndex: 9, Via: via}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := routeAttachment(remote, tc.routes, attachmentDevice)
			if err == nil {
				t.Fatalf("answered attachment %d with no error", got.Attachment)
			}
			if got.Attachment != network.AttachmentUnspecified {
				t.Fatalf("an error came with attachment %d", got.Attachment)
			}
		})
	}
}

// TestAttachmentOfAnUndescribedPath asks a kernel that leaves the interface of a
// matched route out.
//
// VALIDATES: the reader asks once more, for the path the kernel picks and with the
// same source address, and answers what that path shows. A kernel that describes
// neither answers an error after two questions. A described route takes one.
// PREVENTS: a peer never judged, with one failed lookup per second for as long as
// its session lasts, and an undescribed path read as "on a link".
func TestAttachmentOfAnUndescribedPath(t *testing.T) {
	remote, source := netip.MustParseAddr("10.0.0.2"), net.IP{10, 0, 0, 1}
	undescribed := []netlink.Route{{}}
	behindRouter := []netlink.Route{{LinkIndex: 2, Gw: net.ParseIP("192.0.2.1")}}
	for _, tc := range []struct {
		name            string
		matched, picked []netlink.Route
		want            network.Attachment
		questions       int
	}{
		{"the picked path goes through a router", undescribed, behindRouter, network.AttachmentGateway, 2},
		{"the picked path is on a link", undescribed, []netlink.Route{{LinkIndex: 2}}, network.AttachmentOnLink, 2},
		{"neither answer names an interface", undescribed, undescribed, network.AttachmentUnspecified, 2},
		{"the matched route is described", behindRouter, nil, network.AttachmentGateway, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			questions := 0
			get := func(_ net.IP, options *netlink.RouteGetOptions) ([]netlink.Route, error) {
				questions++
				if !options.SrcAddr.Equal(source) {
					t.Errorf("question %d names source %v, want %v", questions, options.SrcAddr, source)
				}
				if options.FIBMatch {
					return tc.matched, nil
				}
				return tc.picked, nil
			}
			got, err := askAttachment(remote, &netlink.RouteGetOptions{FIBMatch: true, SrcAddr: source}, get, attachmentDevice)
			if answered := err == nil; answered != (tc.want != network.AttachmentUnspecified) {
				t.Fatalf("error = %v with want %d", err, tc.want)
			}
			if got.Attachment != tc.want {
				t.Errorf("attachment = %d, want %d", got.Attachment, tc.want)
			}
			if questions != tc.questions {
				t.Errorf("the kernel was asked %d times, want %d", questions, tc.questions)
			}
		})
	}
}

// TestAttachmentOptions builds the route request for one session.
//
// VALIDATES: the request asks for the whole matched route and names the session's
// own source address.
// PREVENTS: a peer reached over several paths judged on the one the kernel picked,
// and the main table read for a source a policy rule sends through another.
func TestAttachmentOptions(t *testing.T) {
	remote := netip.MustParseAddr("10.0.0.2")
	for _, tc := range []struct {
		name  string
		local netip.Addr
		want  net.IP
	}{
		{"session source", netip.MustParseAddr("10.0.0.1"), net.IP{10, 0, 0, 1}},
		{"mapped session source", netip.MustParseAddr("::ffff:10.0.0.1"), net.IP{10, 0, 0, 1}},
		{"no source", netip.Addr{}, nil},
		{"unspecified source", netip.MustParseAddr("0.0.0.0"), nil},
		{"source of the other family", netip.MustParseAddr("2001:db8::1"), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			options := attachmentOptions(tc.local, remote)
			if !options.FIBMatch {
				t.Fatal("the request does not ask for the matched route")
			}
			if !options.SrcAddr.Equal(tc.want) {
				t.Fatalf("source = %v, want %v", options.SrcAddr, tc.want)
			}
		})
	}
}
