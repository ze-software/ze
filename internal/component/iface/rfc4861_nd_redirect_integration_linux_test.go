//go:build linux

// Design: docs/architecture/iface/management.md -- the addresses and IPv6 sysctls Ze installs, and what the kernel does with them
// Related: nd_bench_integration_linux_test.go -- the link, the capture and the message builders
//
// RFC 4861 Sections 4.5, 8 and 9: the Redirects the kernel sends on an
// interface Ze made a router, and what a host interface does with one.

package iface

import (
	"bytes"
	"net/netip"
	"testing"
	"time"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/internal/test/rfcgap"
	"github.com/ze-software/ze/internal/test/userns"
)

// addOffLinkRoute routes ndOffLinkCIDR through router, as Ze installs a route.
func (b *ndBench) addOffLinkRoute(router ndStation) {
	b.t.Helper()
	if err := AddRoute(ndDevice, ndOffLinkCIDR, router.addr.String(), 100, rtproto.Iface); err != nil {
		b.t.Fatalf("AddRoute %s via %s: %v", ndOffLinkCIDR, router.addr, err)
	}
}

// newNDRedirectBench is a link on which ndNeighbor sends through Ze's
// interface what it should send straight to ndRouterTwo or ndNeighborTwo.
func newNDRedirectBench(t *testing.T, role ndRole) *ndBench {
	t.Helper()
	b := newNDBench(t, role, nil)
	b.addAddress(ndGlobalCIDR)
	b.addOffLinkRoute(ndRouterTwo)
	b.cache(ndNeighbor, netlink.NUD_STALE, false)
	b.cache(ndNeighborTwo, netlink.NUD_STALE, false)
	b.cache(ndRouterTwo, netlink.NUD_STALE, true)
	return b
}

// transit sends one datagram of size payload octets from ndNeighbor to dst,
// through Ze's interface.
func (b *ndBench) transit(dst netip.Addr, size int) {
	b.t.Helper()
	b.sendIPv6(ndNeighbor, ndStation{dst, b.mac}, ndProtoUDP, 64, ndDatagram(ndNeighbor.addr, dst, 9, make([]byte, size)))
}

func ndRedirectSent(f *ndFrame) bool { return f.is(ndTypeRedirect) }

// VALIDATES: every field of the Redirect the kernel sends when a packet leaves
// by the interface it came in on, toward a better router and toward the
// destination itself.
// PREVENTS: a Redirect a host must discard, or one that names a router by an
// address the host cannot know it by.
//
// The second pass turns multicast off on the interface, which makes it a
// multi-access link with no multicast: a host there has no other way to learn
// the target's link-layer address.
func TestRFC4861RedirectSent(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4861-4.5-1 positive -- the Redirect's IP Source Address is the link-local address of the interface it leaves by
	// RFC requirement: RFC4861-4.5-2 positive -- the Reserved field of a Redirect the kernel sends is zero
	// RFC requirement: RFC4861-4.5-3 positive -- for a destination that is a neighbor, the Redirect's Target Address equals its Destination Address
	// RFC requirement: RFC4861-4.5-4 positive -- for a destination behind another router, the Redirect's Target Address is that router's link-local address
	// RFC requirement: RFC4861-4.5-5 positive -- with multicast off on the interface, the Redirect carries a Target Link-Layer Address option holding the target's cached link-layer address, for a router and for a neighbor
	// RFC requirement: RFC4861-4.6.3-1 positive -- the Reserved fields of the Redirected Header option in a Redirect the kernel sends are zero
	// RFC requirement: RFC4861-8-1 positive -- a router whose route names the neighboring router by its link-local address sends a Redirect that identifies that router by the same link-local address
	// RFC requirement: RFC4861-8.2-1 positive -- when the better first hop is a router, the Redirect's Target Address is that router's link-local address
	// RFC requirement: RFC4861-8.2-2 positive -- when the target is a host, the Redirect's Target Address equals its Destination Address
	b := newNDRedirectBench(t, ndRoleRouter)
	for _, link := range []string{"multicast link", "link without multicast"} {
		if link == "link without multicast" {
			if err := netlink.LinkSetMulticastOff(b.link); err != nil {
				t.Fatalf("turn multicast off on %s: %v", ndDevice, err)
			}
		}
		for _, c := range []struct {
			name        string
			destination netip.Addr
			target      ndStation
		}{
			{"to a router", ndOffLink, ndRouterTwo},
			{"to a neighbor", ndNeighborTwo.addr, ndNeighborTwo},
		} {
			name := link + ", " + c.name
			b.drain()
			b.transit(c.destination, 16)
			redirect := b.await(name+": Redirect", ndRedirectSent)
			if redirect.src != b.lla {
				t.Errorf("%s: the Redirect came from %s, want %s", name, redirect.src, b.lla)
			}
			if redirect.dst != ndNeighbor.addr {
				t.Errorf("%s: the Redirect went to %s, want the sender %s", name, redirect.dst, ndNeighbor.addr)
			}
			if !bytes.Equal(redirect.payload[4:8], make([]byte, 4)) {
				t.Errorf("%s: the Reserved field is % x, want zero", name, redirect.payload[4:8])
			}
			if redirect.target() != c.target.addr {
				t.Errorf("%s: the Target Address is %s, want %s", name, redirect.target(), c.target.addr)
			}
			if redirect.destination() != c.destination {
				t.Errorf("%s: the Destination Address is %s, want %s", name, redirect.destination(), c.destination)
			}
			b.requireLinkLayer(name+": the Redirect", &redirect, ndOptTargetLLA, c.target.mac)
			header, ok := redirect.option(ndOptRedirected)
			if !ok {
				t.Errorf("%s: the Redirect carries no Redirected Header option", name)
				continue
			}
			if !bytes.Equal(header[2:8], make([]byte, 6)) {
				t.Errorf("%s: the Redirected Header's Reserved fields are % x, want zero", name, header[2:8])
			}
		}
	}
}

// VALIDATES: a host that goes on sending the wrong way does not draw a Redirect
// for each packet, and still has its packets forwarded.
// PREVENTS: a Redirect storm toward a host that ignores them.
func TestRFC4861RedirectRateLimited(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4861-8.2-3 positive -- of 60 packets sent through the wrong router at once, all 60 are forwarded and at least one Redirect is sent, but no more than a burst of seven and one per second of the run
	b := newNDRedirectBench(t, ndRoleRouter)
	b.drain()
	const packets = 60
	started := time.Now()
	for range packets {
		b.transit(ndOffLink, 16)
	}
	frames := b.settle()
	elapsed := int(time.Since(started) / time.Second)
	if forwarded := len(ndSelect(frames, ndDatagramTo(ndOffLink))); forwarded != packets {
		t.Errorf("%d of %d packets were forwarded", forwarded, packets)
	}
	redirects := len(ndSelect(frames, ndRedirectSent))
	if redirects == 0 {
		t.Error("no Redirect was sent")
	}
	if limit := 7 + elapsed; redirects > limit {
		t.Errorf("%d Redirects for %d packets, want at most %d", redirects, packets, limit)
	}
}

// VALIDATES: a Redirect about a large packet holds only as much of it as fits.
// PREVENTS: a Redirect a link of the minimum MTU cannot carry.
func TestRFC4861RedirectFitsMinimumMTU(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4861-9-6 positive -- the Redirect about a packet of 1448 octets has at most 1280 octets, IPv6 header included, and holds the start of that packet cut short
	b := newNDRedirectBench(t, ndRoleRouter)
	const payload = 1400
	const packet = 40 + 8 + payload
	b.transit(ndOffLink, payload)
	redirect := b.await("Redirect", ndRedirectSent)
	if redirect.size > 1280 {
		t.Errorf("the Redirect has %d octets, want at most 1280", redirect.size)
	}
	header, ok := redirect.option(ndOptRedirected)
	if !ok {
		t.Fatal("the Redirect carries no Redirected Header option")
	}
	held := len(header) - 8
	if held <= 40 {
		t.Errorf("the option holds %d octets of the packet, want more than its header", held)
	}
	if held >= packet {
		t.Errorf("the option holds %d octets, the whole packet of %d", held, packet)
	}
}

// VALIDATES: the same Redirect, for the same route Ze installed, moves a host's
// traffic and leaves a router's alone.
// PREVENTS: a host on the link rewriting what a router forwards by.
func TestRFC4861RouterIgnoresRedirect(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4861-8.2-4 positive -- on an interface Ze made a router, a valid Redirect from the gateway of a route leaves the route's datagrams going to that gateway and adds no Neighbor Cache entry for the target, while on a host interface the same Redirect moves them
	for _, c := range []struct {
		name string
		role ndRole
		want ndStation
	}{
		{"router", ndRoleRouter, ndRouterOne},
		{"host", ndRoleHost, ndRouterTwo},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := newNDBench(t, c.role, nil)
			b.addAddress(ndGlobalCIDR)
			b.addOffLinkRoute(ndRouterOne)
			b.cache(ndRouterOne, netlink.NUD_STALE, true)
			b.requireFirstHop("before the Redirect", ndOffLink, ndRouterOne.mac)

			b.send(b.packet(ndRouterOne, ndGlobal,
				ndRedirect(ndRouterTwo.addr, ndOffLink, ndLinkLayer(ndOptTargetLLA, ndRouterTwo.mac))))
			b.settle()
			if c.role == ndRoleRouter {
				b.requireNoNeighbor("a router's Redirect", ndRouterTwo.addr)
			}
			b.requireFirstHop("after the Redirect", ndOffLink, c.want.mac)
		})
	}
}

// VALIDATES: the validity checks of RFC 4861 Section 8.1, one flaw at a time
// over one Redirect from the host's first-hop router.
// PREVENTS: another node on the link, or off it, steering the host's traffic.
func TestRFC4861InvalidRedirectDiscarded(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4861-8.1-1 positive -- a Redirect changes neither the first hop of its destination nor the Neighbor Cache when its source is not link-local or is not the destination's first-hop router, its Hop Limit is not 255, its checksum is wrong, its Code is not 0, it is shorter than 40 octets, its Destination Address is multicast, its Target Address is neither link-local nor the destination, or an option has length zero, while the same Redirect without the flaw moves the destination
	b := newNDBench(t, ndRoleHost, nil)
	b.addAddress(ndGlobalCIDR)
	b.learnRouter(ndRouterOne)
	option := ndLinkLayer(ndOptTargetLLA, ndRouterTwo.mac)
	redirect := func() ndPacket {
		return b.packet(ndRouterOne, ndGlobal, ndRedirect(ndRouterTwo.addr, ndOffLink, option))
	}

	for _, flaw := range append(ndCommonFlaws(40),
		ndFlaw{"source address not link-local", func(p *ndPacket) { p.src = ndNeighbor.addr }},
		ndFlaw{"source that is not the first-hop router", func(p *ndPacket) { p.src = ndRouterNumber(9).addr }},
		ndFlaw{"multicast Destination Address", func(p *ndPacket) {
			p.icmp = ndRedirect(ndRouterTwo.addr, netip.MustParseAddr("ff0e::77"), option)
		}},
		ndFlaw{"global Target Address other than the destination", func(p *ndPacket) {
			p.icmp = ndRedirect(ndNeighborTwo.addr, ndOffLink, option)
		}},
	) {
		p := redirect()
		flaw.apply(&p)
		b.send(p)
		b.settle()
		b.requireMACUnused(flaw.name, ndRouterTwo.mac)
		b.requireFirstHop(flaw.name, ndOffLink, ndRouterOne.mac)
	}

	b.send(redirect())
	b.settle()
	b.requireFirstHop("the valid Redirect", ndOffLink, ndRouterTwo.mac)
}

// VALIDATES: a Redirect is followed whatever its Reserved fields, its unknown
// options and the options of other messages hold.
// PREVENTS: a misplaced option taking the effect it has in its own message.
//
// Each case redirects a destination of its own.
func TestRFC4861RedirectContentsIgnored(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4861-4.5-2 positive -- a Redirect received with every Reserved bit set is followed
	// RFC requirement: RFC4861-4.6.3-1 positive -- a Redirect whose Redirected Header option has every Reserved bit set is followed
	// RFC requirement: RFC4861-8.1-2 positive -- a Redirect with every Reserved bit set, and one with an unrecognized option, are each followed: the destination's datagrams leave for the target
	// RFC requirement: RFC4861-8.1-3 positive -- a Redirect carrying a Source Link-Layer Address, a Prefix Information or an MTU option is followed as normal, and the option has no effect: no link-layer address, on-link prefix, address or MTU is taken from it
	b := newNDBench(t, ndRoleHost, nil)
	b.addAddress(ndGlobalCIDR)
	b.learnRouter(ndRouterOne)

	for i, c := range []struct {
		name     string
		reserve  bool
		redirect bool
		extra    []byte
	}{
		{name: "Reserved field set", reserve: true},
		{name: "unrecognized option", extra: ndUnknown()},
		{name: "Source Link-Layer Address option", extra: ndLinkLayer(ndOptSourceLLA, ndOtherMAC)},
		{name: "Prefix Information option", extra: ndPrefixInfo(ndForeignNet, ndPrefixOnLink|ndPrefixAuto, 7200, 3600)},
		{name: "MTU option", extra: ndMTU(ndForeignMTU)},
		{name: "Redirected Header option with its Reserved fields set", redirect: true},
	} {
		raw := ndOffLink.As16()
		raw[15] = byte(0x10 + i)
		destination := netip.AddrFrom16(raw)
		b.requireFirstHop(c.name+", before", destination, ndRouterOne.mac)

		extra := c.extra
		if c.redirect {
			extra = ndRedirected(ndGlobal, destination)
			copy(extra[2:8], []byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff})
		}
		icmp := ndRedirect(ndRouterTwo.addr, destination, extra, ndLinkLayer(ndOptTargetLLA, ndRouterTwo.mac))
		if c.reserve {
			icmp = ndReserve(icmp, 0)
		}
		b.send(b.packet(ndRouterOne, ndGlobal, icmp))
		b.settle()
		b.requireFirstHop(c.name, destination, ndRouterTwo.mac)
		b.requireInert(c.name)
	}
}

// VALIDATES: the cache entry and the on-link decision a host takes from a
// valid Redirect.
// PREVENTS: a target trusted before it is verified, a router the host takes for
// a host, and a neighbor reached through a router.
func TestRFC4861RedirectFollowed(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4861-8.3-1 positive -- the Neighbor Cache entry a Redirect creates for its target is STALE
	// RFC requirement: RFC4861-8.3-2 positive -- a Redirect whose Target Link-Layer Address differs from the cached one replaces it and moves the target's entry from REACHABLE to STALE
	// RFC requirement: RFC4861-8.3-4 positive -- a Redirect whose Target Address differs from its Destination Address sets the IsRouter flag of the target's entry, new or already cached with the flag clear
	// RFC requirement: RFC4861-8.1-4 positive -- a Redirect whose Target Address is in none of the link's prefixes is followed
	// RFC requirement: RFC4861-D-1 positive -- a Redirect whose Target Address is its Destination Address leaves the IsRouter flag of the target's entry set when it was set and clear when it was clear
	b := newNDBench(t, ndRoleHost, nil)
	b.addAddress(ndGlobalCIDR)
	b.learnRouter(ndRouterOne)
	redirect := func(target ndStation, destination netip.Addr, options ...[]byte) {
		t.Helper()
		b.send(b.packet(ndRouterOne, ndGlobal, ndRedirect(target.addr, destination, options...)))
		b.settle()
	}

	b.requireNoNeighbor("before the Redirect", ndRouterTwo.addr)
	redirect(ndRouterTwo, ndOffLink, ndLinkLayer(ndOptTargetLLA, ndRouterTwo.mac))
	b.requireNeighbor("a new target", ndRouterTwo, netlink.NUD_STALE, true)

	known := ndRouterNumber(1)
	moved := known.at(ndOtherMAC)
	b.cache(known, netlink.NUD_REACHABLE, false)
	redirect(moved, ndHostIn(ndPrefixOne), ndLinkLayer(ndOptTargetLLA, moved.mac))
	b.requireNeighbor("a target that moved", moved, netlink.NUD_STALE, true)

	// This is what RFC4861-8.3-3 asks, and the row is not tagged here: Linux does
	// it only while the router's route has no MTU of its own, as here
	// (TestRFC4861RedirectOnLinkAfterMTUOption).
	//
	// ndPrefixTwo is in none of the prefixes the host holds on-link.
	onLink := ndHostIn(ndPrefixTwo)
	b.requireFirstHop("before the Redirect", onLink, ndRouterOne.mac)
	redirect(ndStation{addr: onLink}, onLink)
	b.solicitationFor("a destination that is its own target", onLink)

	for i, router := range []bool{true, false} {
		raw := ndPrefixThree.Addr().As16()
		raw[15] = byte(i + 1)
		target := ndStation{netip.AddrFrom16(raw), ndNode(i + 1).mac}
		b.cache(target, netlink.NUD_REACHABLE, router)
		redirect(target, target.addr, ndLinkLayer(ndOptTargetLLA, target.mac))
		b.requireNeighbor("a destination that is its own target", target, netlink.NUD_REACHABLE, router)
		b.requireFirstHop("a destination that is its own target", target.addr, target.mac)
	}
}

// VALIDATES: a host whose router advertised an MTU sends straight to a
// destination that a Redirect says is on-link.
// PREVENTS: RFC4861-8.3-3 read as met because it is met without the MTU option.
//
// The Redirect is valid and the host takes it, which the target's new Neighbor
// Cache entry shows. Only its effect on the route is missing.
func TestRFC4861RedirectOnLinkAfterMTUOption(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4861-8.3-3 gap -- after a Router Advertisement with an MTU option of 1400, a Redirect whose Target Address is its Destination Address makes the host send to that destination directly
	b := newNDBench(t, ndRoleHost, nil)
	b.addAddress(ndGlobalCIDR)
	b.advertise(ndRouterOne, ndRouterFields{lifetime: 1800}, ndLinkLayer(ndOptSourceLLA, ndRouterOne.mac), ndMTU(1400))
	if got := b.setting(ndConfMTU); got != "1400" {
		t.Fatalf("the IPv6 MTU is %s after the MTU option, want 1400", got)
	}
	target := ndStation{ndHostIn(ndPrefixTwo), ndNeighborTwo.mac}
	b.requireFirstHop("before the Redirect", target.addr, ndRouterOne.mac)
	b.requireNoNeighbor("before the Redirect", target.addr)
	b.send(b.packet(ndRouterOne, ndGlobal, ndRedirect(target.addr, target.addr, ndLinkLayer(ndOptTargetLLA, target.mac))))
	b.settle()
	b.requireNeighbor("the Redirect's target", target, netlink.NUD_STALE, false)
	sent := b.datagramTo(target.addr)

	rfcgap.Demonstrate(t, "RFC4861-8.3-3", func(tb testing.TB) {
		if !bytes.Equal(sent.ethDst, target.mac) {
			tb.Errorf("a datagram to the on-link destination %s left for %s, want the destination itself, %s", target.addr, sent.ethDst, target.mac)
		}
	})
}

// VALIDATES: an interface Ze left a host sends no Redirect for a packet that
// would draw one from a router.
// PREVENTS: a host speaking for the routers of its link.
//
// The interface then becomes a router through Ze, and the same packet draws a
// Redirect, so the silence was the role's and not the packet's.
func TestRFC4861HostSendsNoRedirect(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4861-8.3-5 positive -- a packet for a destination behind another router, sent to a host interface, draws no Redirect, and draws one once Ze turns forwarding on
	b := newNDRedirectBench(t, ndRoleHost)
	b.drain()
	b.transit(ndOffLink, 16)
	b.transit(ndNeighborTwo.addr, 16)
	if sent := ndSelect(b.settle(), ndRedirectSent); len(sent) != 0 {
		t.Errorf("a host sent %d Redirects, want none", len(sent))
	}

	b.applyRole(ndRoleRouter)
	b.transit(ndOffLink, 16)
	b.await("Redirect from the same interface as a router", ndRedirectSent)
}

// VALIDATES: each option RFC 4861 defines has its effect in a message it
// belongs to.
// PREVENTS: an option the kernel walks past.
func TestRFC4861EveryOptionRecognized(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4861-9-2 positive -- a Source Link-Layer Address option in a Neighbor Solicitation and a Target Link-Layer Address option in a Neighbor Advertisement are cached, a Prefix Information option makes its prefix on-link, an MTU option sets the link MTU, and a Redirect with a Redirected Header option for the redirected packet is followed
	b := newNDBench(t, ndRoleHost, nil)
	b.addAddress(ndGlobalCIDR)

	b.ask(ndNeighbor, ndGlobal)
	b.requireFirstHop("the Source Link-Layer Address option", ndNeighbor.addr, ndNeighbor.mac)

	b.solicitationFor("the Target Link-Layer Address option", ndNeighborTwo.addr)
	b.send(b.packet(ndNeighborTwo, ndGlobal,
		ndAdvert(ndFlagSolicited|ndFlagOverride, ndNeighborTwo.addr, ndLinkLayer(ndOptTargetLLA, ndNeighborTwo.mac))))
	b.settle()
	b.requireNeighbor("the Target Link-Layer Address option", ndNeighborTwo, netlink.NUD_REACHABLE, false)

	routerLLA := ndLinkLayer(ndOptSourceLLA, ndRouterOne.mac)
	b.advertise(ndRouterOne, ndRouterFields{lifetime: 1800}, routerLLA,
		ndPrefixInfo(ndPrefixOne, ndPrefixOnLink, 7200, 3600))
	if !b.prefixOnLink(ndPrefixOne) {
		t.Errorf("the Prefix Information option did not make %s on-link", ndPrefixOne)
	}

	b.requireFirstHop("before the Redirect", ndOffLink, ndRouterOne.mac)
	b.send(b.packet(ndRouterOne, ndGlobal, ndRedirect(ndRouterTwo.addr, ndOffLink,
		ndLinkLayer(ndOptTargetLLA, ndRouterTwo.mac), ndRedirected(ndGlobal, ndOffLink))))
	b.settle()
	b.requireFirstHop("the Redirected Header option", ndOffLink, ndRouterTwo.mac)

	// The MTU option comes last. An option that changes the link MTU also sets
	// it on the router's default route, and Linux then follows no Redirect for a
	// destination of that route: rt6_insert_exception (net/ipv6/route.c) refuses
	// a cached route whose own MTU is not below the MTU of the route it is from.
	b.advertise(ndRouterOne, ndRouterFields{lifetime: 1800}, routerLLA, ndMTU(1400))
	if got := b.setting(ndConfMTU); got != "1400" {
		t.Errorf("the IPv6 MTU is %s after the MTU option, want 1400", got)
	}
}
