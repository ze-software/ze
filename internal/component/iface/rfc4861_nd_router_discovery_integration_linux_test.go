//go:build linux

// Design: docs/architecture/iface/management.md -- the addresses and IPv6 sysctls Ze installs, and what the kernel does with them
// Related: nd_bench_integration_linux_test.go -- the link, the capture and the message builders
//
// RFC 4861 Sections 4.1, 4.2, 4.6 and 6: what the kernel does with Router
// Advertisements and Router Solicitations on an interface whose role Ze set
// through its accept-ra, autoconf and forwarding leaves.

package iface

import (
	"bytes"
	"maps"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/test/userns"
)

var (
	ndPrefixOne   = netip.MustParsePrefix("2001:db8:a1::/64")
	ndPrefixTwo   = netip.MustParsePrefix("2001:db8:a2::/64")
	ndPrefixThree = netip.MustParsePrefix("2001:db8:a3::/64")
)

// ndHostIn is an address in prefix no node of the link holds.
func ndHostIn(prefix netip.Prefix) netip.Addr {
	addr := prefix.Addr().As16()
	addr[15] = 0x99
	return netip.AddrFrom16(addr)
}

// ndRouterNumber is one more router on the link.
func ndRouterNumber(i int) ndStation {
	addr := netip.MustParseAddr("fe80::b0").As16()
	addr[15] += byte(i)
	return ndStation{netip.AddrFrom16(addr), net.HardwareAddr{2, 0, 0, 0, 2, byte(i)}}
}

// VALIDATES: the Router Solicitations a host interface sends from the moment
// IPv6 starts, Duplicate Address Detection included, and that they stop at the
// first Router Advertisement.
// PREVENTS: reading silence as desisting on an interface that never solicited:
// at least two solicitations come before the advertisement.
func TestRFC4861RouterSolicitationSent(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4861-4.1-2 positive -- from the moment IPv6 starts on the interface, no Router Solicitation leaves with both the unspecified source address and a Source Link-Layer Address option: each one captured comes from the link-local address and carries the option
	// RFC requirement: RFC4861-6.3.7-1 positive -- a host that solicits about once a second sends no Router Solicitation in the four seconds after a Router Advertisement with a Router Lifetime of 1800, on an interface that still answers
	b := newNDBench(t, ndRoleHost, map[string]string{
		ndConfAcceptDAD: "1", ndConfSolicits: "-1", ndConfSolicitDelay: "0",
		"conf/router_solicitation_interval": "1", "conf/router_solicitation_max_interval": "1",
	})

	solicits := func(f *ndFrame) bool { return f.is(ndTypeRouterSolicit) }
	for range 2 {
		rs := b.await("Router Solicitation", solicits)
		if rs.src.IsUnspecified() {
			if option, ok := rs.option(ndOptSourceLLA); ok {
				t.Errorf("a Router Solicitation from the unspecified address carries a Source Link-Layer Address option: % x", option)
			}
			continue
		}
		if rs.src != b.lla {
			t.Errorf("the Router Solicitation came from %s, want %s", rs.src, b.lla)
		}
		if rs.dst != ndAllRouters {
			t.Errorf("the Router Solicitation went to %s, want %s", rs.dst, ndAllRouters)
		}
		b.requireLinkLayer("the Router Solicitation", &rs, ndOptSourceLLA, b.mac)
	}

	b.learnRouter(ndRouterOne)
	// The interval is at most 1.1 seconds, so at least three would leave here.
	if late := ndSelect(b.collect(4*time.Second), solicits); len(late) != 0 {
		t.Errorf("%d Router Solicitations left after the Router Advertisement, want none", len(late))
	}
	b.settle()
}

// VALIDATES: the validity checks of RFC 4861 Section 6.1.2, one flaw at a time
// over one advertisement that names a router and a prefix.
// PREVENTS: an off-link or malformed advertisement giving the host a router.
func TestRFC4861InvalidRouterAdvertisementDiscarded(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4861-6.1.2-1 positive -- a Router Advertisement gives the host no default router, no Neighbor Cache entry, no on-link prefix and no address when its source is not link-local, its Hop Limit is not 255, its checksum is wrong, its Code is not 0, it is shorter than 16 octets, or an option has length zero, while the same advertisement without the flaw gives it all four
	b := newNDBench(t, ndRoleHost, nil)
	advertisement := func() ndPacket {
		return b.packet(ndRouterOne, ndAllNodes, ndRouterAdvert(ndRouterFields{lifetime: 1800},
			ndLinkLayer(ndOptSourceLLA, ndRouterOne.mac),
			ndPrefixInfo(ndPrefixOne, ndPrefixOnLink|ndPrefixAuto, 7200, 3600)))
	}
	formed := b.autoconfigured(ndPrefixOne)

	for _, flaw := range append(ndCommonFlaws(16),
		ndFlaw{"source address not link-local", func(p *ndPacket) { p.src = ndNeighbor.addr }},
	) {
		p := advertisement()
		flaw.apply(&p)
		b.send(p)
		b.settle()
		if routers := b.defaultRouters(); len(routers) != 0 {
			t.Errorf("%s: the host has default routers %v, want none", flaw.name, routers)
		}
		b.requireMACUnused(flaw.name, ndRouterOne.mac)
		if b.prefixOnLink(ndPrefixOne) {
			t.Errorf("%s: the host took %s as on-link", flaw.name, ndPrefixOne)
		}
		if _, ok := b.addressFlags(formed); ok {
			t.Errorf("%s: the host formed %s", flaw.name, formed)
		}
	}

	b.send(advertisement())
	b.settle()
	if !b.hasDefaultRouter(ndRouterOne.addr) {
		t.Errorf("the valid advertisement gave no default router, the host has %v", b.defaultRouters())
	}
	b.requireNeighbor("the valid advertisement", ndRouterOne, netlink.NUD_STALE, true)
	if !b.prefixOnLink(ndPrefixOne) {
		t.Errorf("the valid advertisement did not make %s on-link", ndPrefixOne)
	}
	b.awaitUsable(formed)
}

// VALIDATES: a Router Advertisement is processed whatever its Reserved bits,
// its unknown options and the options of other messages hold.
// PREVENTS: a misplaced option taking the effect it has in its own message.
//
// Each case puts the extra content before the options of the advertisement and
// comes from a router of its own, so each router and prefix proves one case.
func TestRFC4861RouterAdvertisementContentsIgnored(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4861-4.2-3 positive -- a Router Advertisement with an unrecognized option gives the host its default router, and the Source Link-Layer Address and Prefix Information options after it are used
	// RFC requirement: RFC4861-6.1.2-2 positive -- a Router Advertisement with the Reserved bits set, and one with an unrecognized option, each give the host their default router, its link-layer address and an on-link prefix
	// RFC requirement: RFC4861-6.1.2-3 positive -- a Router Advertisement carrying a Target Link-Layer Address option or a Redirected Header option is processed as normal, and the link-layer address in the Target Link-Layer Address option is cached for no neighbor
	b := newNDBench(t, ndRoleHost, nil)
	b.addAddress(ndGlobalCIDR)

	for i, c := range []struct {
		name  string
		flags uint8
		extra []byte
	}{
		// The three low bits are the ones RFC 4861 reserves and no other RFC
		// gave the kernel a use for: RFC 4191 took the two above them.
		{name: "Reserved bits set", flags: 0x07},
		{name: "unrecognized option", extra: ndUnknown()},
		{name: "Target Link-Layer Address option", extra: ndLinkLayer(ndOptTargetLLA, ndOtherMAC)},
		{name: "Redirected Header option", extra: ndRedirected(ndGlobal, ndOffLink)},
	} {
		router := ndRouterNumber(i)
		net6 := ndPrefixOne.Addr().As16()
		net6[7] = byte(i + 1)
		prefix := netip.PrefixFrom(netip.AddrFrom16(net6), 64)
		b.advertise(router, ndRouterFields{lifetime: 1800, flags: c.flags}, c.extra,
			ndLinkLayer(ndOptSourceLLA, router.mac), ndPrefixInfo(prefix, ndPrefixOnLink, 7200, 3600))
		if !b.hasDefaultRouter(router.addr) {
			t.Errorf("%s: %s is no default router, the host has %v", c.name, router.addr, b.defaultRouters())
		}
		b.requireNeighbor(c.name, router, netlink.NUD_STALE, true)
		if !b.prefixOnLink(prefix) {
			t.Errorf("%s: %s is not on-link", c.name, prefix)
		}
		b.requireInert(c.name)
	}
}

// VALIDATES: the MTU option is used whatever its Reserved field holds.
// PREVENTS: a receiver that refuses the option for a field it must ignore.
func TestRFC4861MTUOptionReservedIgnored(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4861-4.6.4-1 positive -- receiver half only: an MTU option whose Reserved field is all ones and whose value is 1400 sets the link MTU, and a datagram of 1400 payload octets then leaves in fragments of at most 1400 octets
	b := newNDBench(t, ndRoleHost, nil)
	b.addAddress(ndGlobalCIDR)
	b.cache(ndNeighbor, netlink.NUD_STALE, false)

	option := ndMTU(1400)
	option[2], option[3] = 0xff, 0xff
	b.advertise(ndRouterOne, ndRouterFields{lifetime: 1800}, option)
	if got := b.setting(ndConfMTU); got != "1400" {
		t.Errorf("the IPv6 MTU is %s after the advertisement, want 1400", got)
	}

	b.drain()
	if _, err := b.dial(ndNeighbor.addr).Write(make([]byte, 1400)); err != nil {
		t.Fatalf("send a datagram of 1400 octets: %v", err)
	}
	pieces := ndSelect(b.settle(), func(f *ndFrame) bool { return f.dst == ndNeighbor.addr })
	if len(pieces) != 2 {
		t.Errorf("the datagram left in %d packets, want 2 fragments", len(pieces))
	}
	for i := range pieces {
		if pieces[i].size > 1400 {
			t.Errorf("fragment %d has %d octets, want at most 1400", i, pieces[i].size)
		}
	}
}

// VALIDATES: what a Router Solicitation does to the Neighbor Cache of an
// interface Ze made a router.
// PREVENTS: a cache that keeps a soliciting host as a router, and one an
// unnamed sender can write.
func TestRFC4861RouterSolicitationUpdatesCache(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4861-6.2.6-5 positive -- a Router Solicitation from the unspecified address leaves every Neighbor Cache entry of the router as it was and adds none, while the same solicitation from a link-local address adds an entry
	// RFC requirement: RFC4861-6.2.6-6 positive -- a Router Solicitation whose Source Link-Layer Address differs from the cached one replaces it and moves the entry from REACHABLE to STALE
	// RFC requirement: RFC4861-6.2.6-7 positive -- a Router Solicitation from a neighbor whose IsRouter flag is set clears the flag, both with a Source Link-Layer Address option and without one
	b := newNDBench(t, ndRoleRouter, nil)
	host := ndRouterNumber(1)
	cached := func() map[string]string {
		entries := make(map[string]string)
		list := b.neighbors()
		for i := range list {
			entries[list[i].IP.String()] = list[i].HardwareAddr.String()
		}
		return entries
	}

	b.settle()
	before := cached()
	b.send(b.packet(ndNameless, ndAllRouters, ndRouterSolicit()))
	b.settle()
	if after := cached(); !maps.Equal(before, after) {
		t.Errorf("a solicitation from the unspecified address changed the cache from %v to %v", before, after)
	}

	b.send(b.packet(host, ndAllRouters, ndRouterSolicit(ndLinkLayer(ndOptSourceLLA, host.mac))))
	b.settle()
	b.requireNeighbor("a solicitation from a link-local address", host, netlink.NUD_STALE, false)

	b.cache(host, netlink.NUD_REACHABLE, true)
	b.send(b.packet(host, ndAllRouters, ndRouterSolicit()))
	b.settle()
	b.requireNeighbor("a solicitation without the option", host, netlink.NUD_REACHABLE, false)

	b.cache(host, netlink.NUD_REACHABLE, true)
	moved := host.at(ndOtherMAC)
	b.send(b.packet(moved, ndAllRouters, ndRouterSolicit(ndLinkLayer(ndOptSourceLLA, moved.mac))))
	b.settle()
	b.requireNeighbor("a solicitation from another link-layer address", moved, netlink.NUD_STALE, false)
}

// VALIDATES: the host keeps what one advertisement told it when the next, from
// another router or from the same one, says less.
// PREVENTS: the last advertisement replacing the union of all of them, and a
// zero field restoring a default.
func TestRFC4861AdvertisementsAccumulate(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4861-6.3.4-1 positive -- after a second router advertises another prefix, the host still has the first router as a default router, the first prefix on-link and the address it formed in it, beside what the second advertisement gave
	// RFC requirement: RFC4861-6.3.4-2 positive -- after advertisements whose Cur Hop Limit, Reachable Time and Retrans Timer are zero, from the second router and from the first, the host still uses the 42, 20000 and 2500 of the first advertisement: datagrams leave with Hop Limit 42 and the kernel's two timers keep their values
	// RFC requirement: RFC4861-6.3.4-3 positive -- the host holds both advertised routers as default routers, and when the first withdraws, a datagram leaves for the second with no new advertisement from it
	b := newNDBench(t, ndRoleHost, nil)
	b.addAddress(ndGlobalCIDR)
	first := ndLinkLayer(ndOptSourceLLA, ndRouterOne.mac)
	b.advertise(ndRouterOne, ndRouterFields{lifetime: 1800, hopLimit: 42, reachable: 20000, retrans: 2500},
		first, ndPrefixInfo(ndPrefixOne, ndPrefixOnLink|ndPrefixAuto, 7200, 3600))
	formed := b.autoconfigured(ndPrefixOne)
	b.awaitUsable(formed)

	requireTimers := func(when string) {
		t.Helper()
		for key, want := range map[string]string{
			"conf/hop_limit": "42", "neigh/base_reachable_time_ms": "20000", ndNeighRetransTimer: "2500",
		} {
			if got := b.setting(key); got != want {
				t.Errorf("%s: %s is %s, want %s", when, key, got, want)
			}
		}
		if frame := b.datagramTo(ndOffLink); frame.hopLimit != 42 {
			t.Errorf("%s: a datagram left with Hop Limit %d, want 42", when, frame.hopLimit)
		}
	}
	requireTimers("after the first advertisement")

	b.advertise(ndRouterTwo, ndRouterFields{lifetime: 1800}, ndLinkLayer(ndOptSourceLLA, ndRouterTwo.mac),
		ndPrefixInfo(ndPrefixTwo, ndPrefixOnLink|ndPrefixAuto, 7200, 3600))
	requireTimers("after the second router's zero fields")
	b.advertise(ndRouterOne, ndRouterFields{lifetime: 1800}, first)
	requireTimers("after the first router's zero fields")

	for _, router := range []ndStation{ndRouterOne, ndRouterTwo} {
		if !b.hasDefaultRouter(router.addr) {
			t.Errorf("%s is no default router, the host has %v", router.addr, b.defaultRouters())
		}
	}
	for _, prefix := range []netip.Prefix{ndPrefixOne, ndPrefixTwo} {
		if !b.prefixOnLink(prefix) {
			t.Errorf("%s is no longer on-link", prefix)
		}
		b.awaitUsable(b.autoconfigured(prefix))
	}

	b.advertise(ndRouterOne, ndRouterFields{}, first)
	b.requireFirstHop("after the first router withdrew", ndOffLink, ndRouterTwo.mac)
}

// VALIDATES: the Neighbor Cache entry a Router Advertisement leaves for the
// router that sent it.
// PREVENTS: a router the host cannot tell from a host later, and a
// link-layer address trusted before it is verified.
func TestRFC4861RouterNeighborEntry(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4861-6.3.4-4 positive -- a Router Advertisement with a Source Link-Layer Address option from an unknown router leaves an entry with that link-layer address and the IsRouter flag set
	// RFC requirement: RFC4861-6.3.4-5 positive -- a Router Advertisement without the option sets the IsRouter flag of an existing entry whose flag was clear
	// RFC requirement: RFC4861-6.3.4-6 positive -- the entry a Router Advertisement creates for its router is STALE
	// RFC requirement: RFC4861-6.3.4-7 positive -- a Router Advertisement with a link-layer address other than the cached one replaces it and moves the entry from REACHABLE to STALE
	b := newNDBench(t, ndRoleHost, nil)
	fields := ndRouterFields{lifetime: 1800}

	created := ndRouterNumber(1)
	b.requireNoNeighbor("before the advertisement", created.addr)
	b.advertise(created, fields, ndLinkLayer(ndOptSourceLLA, created.mac))
	b.requireNeighbor("an unknown router", created, netlink.NUD_STALE, true)

	known := ndRouterNumber(2)
	b.cache(known, netlink.NUD_REACHABLE, false)
	b.advertise(known, fields)
	b.requireNeighbor("no Source Link-Layer Address option", known, netlink.NUD_REACHABLE, true)

	b.cache(ndRouterOne, netlink.NUD_REACHABLE, false)
	moved := ndRouterOne.at(ndOtherMAC)
	b.advertise(moved, fields, ndLinkLayer(ndOptSourceLLA, moved.mac))
	b.requireNeighbor("another link-layer address", moved, netlink.NUD_STALE, true)
}

// VALIDATES: a Prefix Information option with the L flag clear says nothing
// about the prefix being on-link or off-link.
// PREVENTS: such an option taking back an earlier on-link indication, whether
// an advertisement gave it or the address Ze installed did.
//
// A default router is present throughout, so an address the host took for
// off-link would draw a datagram to the router and no solicitation.
func TestRFC4861PrefixWithoutOnLinkFlag(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4861-4.6.2-1 positive -- after a Prefix Information option with the L flag clear for the /64 of the address AddAddress installed, the host still resolves a neighbor in that prefix itself instead of sending to its default router
	// RFC requirement: RFC4861-4.6.2-2 positive -- after an option with the L flag set and then one with it clear for the same prefix, the host still resolves an address in that prefix itself
	// RFC requirement: RFC4861-6.3.4-8 positive -- an option with the L flag clear turns neither prefix off-link, and for a prefix with no other information the host goes on sending to its default router
	b := newNDBench(t, ndRoleHost, nil)
	b.addAddress(ndGlobalCIDR)
	b.learnRouter(ndRouterOne)
	prefixInfo := func(prefix netip.Prefix, flags uint8) {
		t.Helper()
		b.advertise(ndRouterOne, ndRouterFields{lifetime: 1800}, ndPrefixInfo(prefix, flags, 7200, 3600))
	}

	prefixInfo(ndGlobalNet, 0)
	b.solicitationFor("the prefix of Ze's address", ndNeighbor.addr)

	prefixInfo(ndPrefixOne, ndPrefixOnLink)
	prefixInfo(ndPrefixOne, 0)
	b.solicitationFor("a prefix advertised on-link before", ndHostIn(ndPrefixOne))

	b.requireFirstHop("an unknown prefix", ndHostIn(ndPrefixThree), ndRouterOne.mac)
	prefixInfo(ndPrefixThree, 0)
	b.requireFirstHop("the same prefix with the L flag clear", ndHostIn(ndPrefixThree), ndRouterOne.mac)
}

// VALIDATES: a destination in use moves to another router when its own leaves
// the Default Router list.
// PREVENTS: a socket whose cached route outlives the router it goes through.
func TestRFC4861RouterRemovedFromList(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4861-6.3.5-1 positive -- a connected socket sends through the first router, that router advertises a Router Lifetime of zero, and the next datagrams of the same socket all leave for the second router
	b := newNDBench(t, ndRoleHost, nil)
	b.addAddress(ndGlobalCIDR)
	b.learnRouter(ndRouterOne)

	conn := b.dial(ndOffLink)
	b.write(conn)
	before := b.await("datagram through the first router", ndDatagramTo(ndOffLink))
	if !bytes.Equal(before.ethDst, ndRouterOne.mac) {
		t.Fatalf("the datagram left for %s, want the first router %s", before.ethDst, ndRouterOne.mac)
	}

	b.learnRouter(ndRouterTwo)
	b.advertise(ndRouterOne, ndRouterFields{}, ndLinkLayer(ndOptSourceLLA, ndRouterOne.mac))
	if b.hasDefaultRouter(ndRouterOne.addr) {
		t.Errorf("%s is still a default router after a Router Lifetime of zero", ndRouterOne.addr)
	}
	for i := range 3 {
		b.write(conn)
		after := b.await("datagram after the router left", ndDatagramTo(ndOffLink))
		if !bytes.Equal(after.ethDst, ndRouterTwo.mac) {
			t.Errorf("datagram %d left for %s, want the second router %s", i, after.ethDst, ndRouterTwo.mac)
		}
	}
}
