//go:build linux

// Design: docs/architecture/iface/management.md -- the addresses and IPv6 sysctls Ze installs, and what the kernel does with them
// Related: nd_bench_integration_linux_test.go -- the link, the capture and the message builders
//
// RFC 4861 Sections 4.3, 4.4, 4.6 and 7.1: the Neighbor Solicitations the
// kernel sends for the addresses Ze installs, and which Neighbor Solicitations
// and Neighbor Advertisements it takes, refuses, or takes in part.

package iface

import (
	"bytes"
	"net"
	"net/netip"
	"testing"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/test/userns"
)

// ndForeignNet is a prefix only a misplaced Prefix Information option names.
var ndForeignNet = netip.MustParsePrefix("2001:db8:bad::/64")

// ndForeignMTU is a link MTU only a misplaced MTU option names.
const ndForeignMTU = 1300

// requireInert fails when an option of the wrong message had an effect: a
// cached link-layer address, an on-link prefix, an address, or a link MTU.
func (b *ndBench) requireInert(when string) {
	b.t.Helper()
	b.requireMACUnused(when, ndOtherMAC)
	if b.prefixOnLink(ndForeignNet) {
		b.t.Errorf("%s: the kernel took %s as on-link", when, ndForeignNet)
	}
	if _, ok := b.addressFlags(b.autoconfigured(ndForeignNet)); ok {
		b.t.Errorf("%s: the kernel formed an address in %s", when, ndForeignNet)
	}
	if got := b.setting(ndConfMTU); got != "1500" {
		b.t.Errorf("%s: the IPv6 MTU is %s, want 1500", when, got)
	}
}

// ndNode is neighbor number i of the /64 Ze's address is in.
func ndNode(i int) ndStation {
	addr := ndGlobalNet.Addr().As16()
	addr[14], addr[15] = 1, byte(i)
	return ndStation{netip.AddrFrom16(addr), net.HardwareAddr{2, 0, 0, 0, 1, byte(i)}}
}

// VALIDATES: the Neighbor Solicitation the kernel sends to resolve a neighbor
// of an address Ze installed with AddAddress.
// PREVENTS: reading a solicitation another field of which is wrong as proof.
//
// The first datagram to an unresolved neighbor draws the solicitation. A
// datagram to a group then leaves with none, on the same socket family.
func TestRFC4861SolicitationSent(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4861-4.3-1 positive -- the Neighbor Solicitation the kernel sends to resolve a neighbor has a Reserved field of zero, and a Neighbor Solicitation received with every Reserved bit set is answered with a Neighbor Advertisement
	// RFC requirement: RFC4861-4.3-2 positive -- the Target Address of the Neighbor Solicitation sent for a unicast neighbor is that unicast address, and a datagram to a multicast group leaves for the group's Ethernet address with no Neighbor Solicitation that has a multicast Target Address
	// RFC requirement: RFC4861-4.3-4 positive -- the multicast Neighbor Solicitation sent to resolve a neighbor carries a Source Link-Layer Address option holding the interface's Ethernet address
	// RFC requirement: RFC4861-7.2.2-1 positive -- the Neighbor Solicitation sent to the neighbor's solicited-node multicast address carries a Source Link-Layer Address option holding the interface's Ethernet address
	b := newNDBench(t, ndRoleHost, nil)
	b.addAddress(ndGlobalCIDR)

	ns := b.solicitationFor("resolution", ndNeighbor.addr)
	if want := ndSolicitedNode(ndNeighbor.addr); ns.dst != want {
		t.Errorf("the solicitation went to %s, want the solicited-node group %s", ns.dst, want)
	}
	if want := ndMulticastMAC(ns.dst); !bytes.Equal(ns.ethDst, want) {
		t.Errorf("the solicitation went to Ethernet address %s, want %s", ns.ethDst, want)
	}
	if ns.src != ndGlobal {
		t.Errorf("the solicitation came from %s, want %s", ns.src, ndGlobal)
	}
	if !bytes.Equal(ns.payload[4:8], []byte{0, 0, 0, 0}) {
		t.Errorf("the solicitation's Reserved field is % x, want zero", ns.payload[4:8])
	}
	b.requireLinkLayer("the multicast solicitation", &ns, ndOptSourceLLA, b.mac)

	group := netip.MustParseAddr("ff0e::1234")
	b.drain()
	b.write(b.dial(group))
	frames := b.settle()
	sent := ndSelect(frames, ndDatagramTo(group))
	if len(sent) != 1 {
		t.Fatalf("%d datagrams left for %s, want 1", len(sent), group)
	}
	if want := ndMulticastMAC(group); !bytes.Equal(sent[0].ethDst, want) {
		t.Errorf("the datagram to %s left for %s, want %s", group, sent[0].ethDst, want)
	}
	if bad := ndSelect(frames, func(f *ndFrame) bool {
		return f.is(ndTypeNeighborSolicit) && f.target().IsMulticast()
	}); len(bad) != 0 {
		t.Errorf("%d solicitations have a multicast Target Address, the first %s", len(bad), bad[0].target())
	}

	ask := ndNode(1)
	b.send(b.packet(ask, ndSolicitedNode(ndGlobal),
		ndReserve(ndSolicit(ndGlobal, ndLinkLayer(ndOptSourceLLA, ask.mac)), 0)))
	b.await("advertisement for a solicitation with its Reserved field set", func(f *ndFrame) bool {
		return f.concerns(ndTypeNeighborAdvert, ndGlobal) && f.dst == ask.addr
	})
}

// VALIDATES: the solicitations of Duplicate Address Detection, for the
// link-local address and for an address Ze installs.
// PREVENTS: a probe from the unspecified address that names a link-layer
// address, which every receiver discards.
func TestRFC4861DuplicateAddressProbeHasNoSourceLinkLayer(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4861-4.3-3 positive -- the Neighbor Solicitations the kernel sends from the unspecified address, one for the link-local address and one for the address AddAddress installs, carry no Source Link-Layer Address option
	b := newNDBench(t, ndRoleHost, map[string]string{ndConfAcceptDAD: "1", ndConfSolicitDelay: "0"})
	b.addAddress(ndGlobalCIDR)

	frames := b.collect(0)
	for _, addr := range []netip.Addr{b.lla, ndGlobal} {
		probes := ndSelect(frames, func(f *ndFrame) bool {
			return f.src.IsUnspecified() && f.concerns(ndTypeNeighborSolicit, addr)
		})
		if len(probes) == 0 {
			t.Errorf("no Duplicate Address Detection probe for %s", addr)
		}
		for i := range probes {
			if option, ok := probes[i].option(ndOptSourceLLA); ok {
				t.Errorf("the probe for %s carries a Source Link-Layer Address option: % x", addr, option)
			}
		}
	}
}

// VALIDATES: the validity checks of RFC 4861 Section 7.1.1, one flaw at a time
// over one valid solicitation for the address Ze installed.
// PREVENTS: an answer, or a cache entry, drawn from an invalid solicitation.
//
// Each refusal is silence, so the interface answers a valid solicitation after
// each flaw (settle), and the unflawed messages are answered at the end.
func TestRFC4861InvalidSolicitationDiscarded(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4861-7.1.1-1 positive -- a Neighbor Solicitation for the address AddAddress installed draws no Neighbor Advertisement and creates no Neighbor Cache entry when its Hop Limit is not 255, its checksum is wrong, its Code is not 0, it is shorter than 24 octets, its Target Address is multicast, an option has length zero, or its source is unspecified and it is not sent to a solicited-node address or carries a Source Link-Layer Address option, while the same solicitation without the flaw is answered
	b := newNDBench(t, ndRoleHost, nil)
	b.addAddress(ndGlobalCIDR)
	group := ndSolicitedNode(ndGlobal)

	solicitation := func() ndPacket {
		return b.packet(ndNeighbor, group, ndSolicit(ndGlobal, ndLinkLayer(ndOptSourceLLA, ndNeighbor.mac)))
	}
	probe := func() ndPacket { return b.packet(ndNameless, group, ndSolicit(ndGlobal)) }

	flaws := append(ndCommonFlaws(24),
		ndFlaw{"multicast Target Address", func(p *ndPacket) {
			p.icmp = ndSolicit(ndAllNodes, ndLinkLayer(ndOptSourceLLA, ndNeighbor.mac))
		}},
		ndFlaw{"unspecified source to all nodes", func(p *ndPacket) {
			*p = b.packet(ndNameless, ndAllNodes, ndSolicit(ndGlobal))
		}},
		ndFlaw{"unspecified source with a Source Link-Layer Address option", func(p *ndPacket) {
			*p = b.packet(ndNameless, group, ndSolicit(ndGlobal, ndLinkLayer(ndOptSourceLLA, ndNeighbor.mac)))
		}},
	)
	for _, flaw := range flaws {
		b.drain()
		p := solicitation()
		flaw.apply(&p)
		b.send(p)
		answers := ndSelect(b.settle(), func(f *ndFrame) bool {
			return f.is(ndTypeNeighborAdvert) && f.target() != b.lla
		})
		if len(answers) != 0 {
			t.Errorf("%s: %d Neighbor Advertisements for %s, want none", flaw.name, len(answers), answers[0].target())
		}
		b.requireMACUnused(flaw.name, ndNeighbor.mac)
		b.requireNoNeighbor(flaw.name, ndNeighbor.addr)
	}

	b.send(solicitation())
	b.await("answer to the valid solicitation", func(f *ndFrame) bool {
		return f.concerns(ndTypeNeighborAdvert, ndGlobal) && f.dst == ndNeighbor.addr
	})
	b.send(probe())
	b.await("answer to the valid probe", func(f *ndFrame) bool {
		return f.concerns(ndTypeNeighborAdvert, ndGlobal) && f.dst == ndAllNodes
	})
}

// VALIDATES: a solicitation is processed whatever its Reserved field, its
// unknown options and the options of other messages hold.
// PREVENTS: a future option, or a misplaced one, stopping address resolution,
// and a misplaced option taking the effect it has in its own message.
//
// Each case puts the extra content before the Source Link-Layer Address option,
// so the option after it being used shows the walk went on.
func TestRFC4861SolicitationContentsIgnored(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4861-4.3-5 positive -- a Neighbor Solicitation with an unrecognized option is answered, and the Source Link-Layer Address option after it is cached
	// RFC requirement: RFC4861-7.1.1-2 positive -- a Neighbor Solicitation with every Reserved bit set, and one with an unrecognized option, are each answered and their Source Link-Layer Address option is cached
	// RFC requirement: RFC4861-7.1.1-3 positive -- a Neighbor Solicitation carrying a Target Link-Layer Address, a Prefix Information, a Redirected Header or an MTU option is answered as normal, and the option has no effect: no link-layer address, on-link prefix, address or MTU is taken from it
	// RFC requirement: RFC4861-4.6.1-1 positive -- the Target Link-Layer Address option of a Neighbor Solicitation is not cached for any neighbor, while the Source Link-Layer Address option beside it is
	// RFC requirement: RFC4861-4.6.2-7 positive -- a Prefix Information option with the L and A flags in a Neighbor Solicitation gives the host neither an on-link prefix nor an address, and the solicitation is answered
	// RFC requirement: RFC4861-4.6.3-2 positive -- a Neighbor Solicitation carrying a Redirected Header option is answered as normal
	// RFC requirement: RFC4861-4.6.4-2 positive -- an MTU option of 1300 in a Neighbor Solicitation leaves the interface's IPv6 MTU at 1500, and the solicitation is answered
	b := newNDBench(t, ndRoleHost, nil)
	b.addAddress(ndGlobalCIDR)

	for i, c := range []struct {
		name    string
		reserve bool
		extra   []byte
	}{
		{name: "Reserved field set", reserve: true},
		{name: "unrecognized option", extra: ndUnknown()},
		{name: "Target Link-Layer Address option", extra: ndLinkLayer(ndOptTargetLLA, ndOtherMAC)},
		{name: "Prefix Information option", extra: ndPrefixInfo(ndForeignNet, ndPrefixOnLink|ndPrefixAuto, 7200, 3600)},
		{name: "Redirected Header option", extra: ndRedirected(ndGlobal, ndOffLink)},
		{name: "MTU option", extra: ndMTU(ndForeignMTU)},
	} {
		node := ndNode(i + 1)
		icmp := ndSolicit(ndGlobal, c.extra, ndLinkLayer(ndOptSourceLLA, node.mac))
		if c.reserve {
			icmp = ndReserve(icmp, 0)
		}
		b.send(b.packet(node, ndSolicitedNode(ndGlobal), icmp))
		answer := b.await(c.name+": answer", func(f *ndFrame) bool {
			return f.concerns(ndTypeNeighborAdvert, ndGlobal) && f.dst == node.addr
		})
		if !bytes.Equal(answer.ethDst, node.mac) {
			t.Errorf("%s: the answer left for %s, want the Source Link-Layer Address %s", c.name, answer.ethDst, node.mac)
		}
		b.requireInert(c.name)
	}
}

// VALIDATES: the validity checks of RFC 4861 Section 7.1.2, one flaw at a time
// over one advertisement that would move a cached neighbor to another address.
// PREVENTS: an off-link or malformed advertisement rewriting the cache.
func TestRFC4861InvalidAdvertisementDiscarded(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4861-7.1.2-1 positive -- a Neighbor Advertisement with the Override flag leaves the Neighbor Cache as it was when its Hop Limit is not 255, its checksum is wrong, its Code is not 0, it is shorter than 24 octets, its Target Address is multicast, it is sent to a multicast address with the Solicited flag set, or an option has length zero, while the same advertisement without the flaw changes the cached link-layer address
	b := newNDBench(t, ndRoleHost, nil)
	b.addAddress(ndGlobalCIDR)
	moved := ndNeighbor.at(ndOtherMAC)
	const flags = ndFlagSolicited | ndFlagOverride
	advertisement := func() ndPacket {
		return b.packet(ndNeighbor, ndGlobal, ndAdvert(flags, ndNeighbor.addr, ndLinkLayer(ndOptTargetLLA, moved.mac)))
	}

	b.cache(ndNeighbor, netlink.NUD_STALE, false)
	for _, flaw := range append(ndCommonFlaws(24),
		ndFlaw{"multicast Target Address", func(p *ndPacket) {
			p.icmp = ndAdvert(flags, ndAllNodes, ndLinkLayer(ndOptTargetLLA, moved.mac))
		}},
		ndFlaw{"Solicited flag to a multicast address", func(p *ndPacket) {
			p.dst, p.ethDst = ndAllNodes, ndMulticastMAC(ndAllNodes)
		}},
	) {
		p := advertisement()
		flaw.apply(&p)
		b.send(p)
		b.settle()
		b.requireNeighbor(flaw.name, ndNeighbor, netlink.NUD_STALE, false)
		b.requireMACUnused(flaw.name, moved.mac)
	}

	b.send(advertisement())
	b.settle()
	b.requireNeighbor("the valid advertisement", moved, netlink.NUD_REACHABLE, false)
}

// VALIDATES: an advertisement completes address resolution whatever its
// Reserved field, its unknown options and the options of other messages hold.
// PREVENTS: the same as TestRFC4861SolicitationContentsIgnored, on the message
// that answers.
func TestRFC4861AdvertisementContentsIgnored(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4861-4.4-6 positive -- a Neighbor Advertisement with an unrecognized option completes address resolution: the waiting datagram leaves for the address in the Target Link-Layer Address option after it
	// RFC requirement: RFC4861-7.1.2-2 positive -- a Neighbor Advertisement with every Reserved bit set, and one with an unrecognized option, each complete address resolution
	// RFC requirement: RFC4861-7.1.2-3 positive -- a Neighbor Advertisement carrying a Source Link-Layer Address, a Prefix Information, a Redirected Header or an MTU option completes address resolution as normal, and the option has no effect: no link-layer address, on-link prefix, address or MTU is taken from it
	// RFC requirement: RFC4861-4.6.1-1 positive -- the Source Link-Layer Address option of a Neighbor Advertisement is not cached for any neighbor, while the Target Link-Layer Address option beside it is used
	b := newNDBench(t, ndRoleHost, nil)
	b.addAddress(ndGlobalCIDR)

	for i, c := range []struct {
		name    string
		reserve bool
		extra   []byte
	}{
		{name: "Reserved field set", reserve: true},
		{name: "unrecognized option", extra: ndUnknown()},
		{name: "Source Link-Layer Address option", extra: ndLinkLayer(ndOptSourceLLA, ndOtherMAC)},
		{name: "Prefix Information option", extra: ndPrefixInfo(ndForeignNet, ndPrefixOnLink|ndPrefixAuto, 7200, 3600)},
		{name: "Redirected Header option", extra: ndRedirected(ndGlobal, ndOffLink)},
		{name: "MTU option", extra: ndMTU(ndForeignMTU)},
	} {
		node := ndNode(i + 1)
		b.solicitationFor(c.name, node.addr)
		icmp := ndAdvert(ndFlagSolicited|ndFlagOverride, node.addr, c.extra, ndLinkLayer(ndOptTargetLLA, node.mac))
		if c.reserve {
			icmp = ndReserve(icmp, ndFlagRouter|ndFlagSolicited|ndFlagOverride)
		}
		b.send(b.packet(node, ndGlobal, icmp))
		waiting := b.await(c.name+": the datagram that waited for the answer", ndDatagramTo(node.addr))
		if !bytes.Equal(waiting.ethDst, node.mac) {
			t.Errorf("%s: the datagram left for %s, want the Target Link-Layer Address %s", c.name, waiting.ethDst, node.mac)
		}
		b.requireInert(c.name)
	}
}
