//go:build linux

// Design: docs/architecture/iface/management.md -- the addresses and IPv6 sysctls Ze installs, and what the kernel does with them
// Related: nd_bench_integration_linux_test.go -- the link, the capture and the message builders
//
// RFC 4861 Sections 7.2 and 7.3: address resolution, the answers to it, and
// Neighbor Unreachability Detection, for the addresses Ze adds and removes.

package iface

import (
	"bytes"
	"encoding/binary"
	"errors"
	"maps"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/test/userns"
)

// ask multicasts a valid Neighbor Solicitation for target from node and
// answers the advertisement it draws.
func (b *ndBench) ask(node ndStation, target netip.Addr) ndFrame {
	b.t.Helper()
	b.send(b.packet(node, ndSolicitedNode(target), ndSolicit(target, ndLinkLayer(ndOptSourceLLA, node.mac))))
	return b.await("answer for "+target.String(), func(f *ndFrame) bool {
		return f.concerns(ndTypeNeighborAdvert, target) && f.dst == node.addr
	})
}

// cachedLinkLayer maps each cached neighbor to its link-layer address.
func (b *ndBench) cachedLinkLayer() map[string]string {
	b.t.Helper()
	entries := make(map[string]string)
	list := b.neighbors()
	for i := range list {
		entries[list[i].IP.String()] = list[i].HardwareAddr.String()
	}
	return entries
}

func (b *ndBench) removeAddress(cidr string) {
	b.t.Helper()
	if err := RemoveAddress(ndDevice, cidr); err != nil {
		b.t.Fatalf("RemoveAddress %s: %v", cidr, err)
	}
}

// VALIDATES: the solicited-node groups follow the addresses Ze adds with
// AddAddress and removes with RemoveAddress.
// PREVENTS: an address no neighbor can resolve, and a group left while another
// address still needs it.
//
// The membership is read from the kernel and proven on the wire: a solicitation
// sent to the group is answered only by a member.
func TestRFC4861SolicitedNodeGroupsFollowAddresses(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4861-7.2.1-1 positive -- once SetAdminUp enables the interface, it is a member of the all-nodes group, where it answers an echo request, and of the solicited-node groups of its link-local address and of the address AddAddress installs, where it answers Neighbor Solicitations
	// RFC requirement: RFC4861-7.2.1-2 positive -- AddAddress of an address makes the interface join that address's solicited-node group, and RemoveAddress makes it leave the group
	// RFC requirement: RFC4861-7.2.1-3 positive -- with two addresses in one solicited-node group, RemoveAddress of the first leaves the interface in the group, where a Neighbor Solicitation for the second is still answered, and RemoveAddress of the second makes it leave
	b := newNDBench(t, ndRoleHost, nil)
	if err := SetAdminDown(ndDevice); err != nil {
		t.Fatalf("SetAdminDown: %v", err)
	}
	b.until("departure from the link-local solicited-node group", func() bool {
		return !b.groupJoined(ndSolicitedNode(b.lla))
	})
	if err := SetAdminUp(ndDevice); err != nil {
		t.Fatalf("SetAdminUp: %v", err)
	}
	b.lla = b.awaitLinkLocal()
	b.addAddress(ndGlobalCIDR)
	for _, group := range []netip.Addr{ndAllNodes, ndSolicitedNode(b.lla), ndSolicitedNode(ndGlobal)} {
		if !b.groupJoined(group) {
			t.Errorf("the enabled interface is no member of %s", group)
		}
	}
	b.ask(ndNeighbor, b.lla)
	b.ask(ndNeighbor, ndGlobal)
	b.send(b.packet(ndNeighbor, ndAllNodes, ndEcho(1)))
	b.await("echo reply to a request to all nodes", func(f *ndFrame) bool {
		return f.is(ndTypeEchoReply) && f.dst == ndNeighbor.addr
	})

	const firstCIDR, secondCIDR = "2001:db8:1::12:3456/64", "2001:db8:2::12:3456/64"
	second := netip.MustParsePrefix(secondCIDR).Addr()
	group := ndSolicitedNode(second)
	if b.groupJoined(group) {
		t.Fatalf("the interface is in %s before it has an address there", group)
	}
	b.addAddress(firstCIDR)
	if !b.groupJoined(group) {
		t.Errorf("the interface did not join %s with its first address there", group)
	}
	b.addAddress(secondCIDR)

	b.removeAddress(firstCIDR)
	b.ask(ndNeighbor, second)
	if !b.groupJoined(group) {
		t.Errorf("the interface left %s while it still has %s", group, second)
	}
	b.removeAddress(secondCIDR)
	b.until("departure from "+group.String(), func() bool { return !b.groupJoined(group) })
}

// VALIDATES: a packet for an unresolved neighbor waits, and leaves when the
// neighbor answers, for each neighbor on its own.
// PREVENTS: the first packet of every conversation being lost.
func TestRFC4861PacketsWaitForResolution(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4861-7.2.2-2 positive -- datagrams to two unresolved neighbors do not leave while both are being solicited, and each leaves for its own neighbor's link-layer address when that neighbor's Neighbor Advertisement arrives
	// RFC requirement: RFC4861-7.2.2-3 positive -- the one datagram sent before a neighbor is resolved is kept and leaves once the neighbor has answered
	b := newNDBench(t, ndRoleHost, nil)
	b.addAddress(ndGlobalCIDR)
	neighbors := []ndStation{ndNeighborTwo, ndNeighbor}

	b.drain()
	for _, n := range neighbors {
		b.write(b.dial(n.addr))
	}
	frames := b.settle()
	for _, n := range neighbors {
		if len(ndSelect(frames, ndSolicitationFor(n.addr))) == 0 {
			t.Errorf("no Neighbor Solicitation for %s", n.addr)
		}
		if early := ndSelect(frames, ndDatagramTo(n.addr)); len(early) != 0 {
			t.Errorf("the datagram to %s left for %s before the neighbor answered", n.addr, early[0].ethDst)
		}
	}
	for _, n := range neighbors {
		b.send(b.packet(n, ndGlobal,
			ndAdvert(ndFlagSolicited|ndFlagOverride, n.addr, ndLinkLayer(ndOptTargetLLA, n.mac))))
		kept := b.await("the kept datagram", func(f *ndFrame) bool {
			return f.nextHeader == ndProtoUDP
		})
		if kept.dst != n.addr || !bytes.Equal(kept.ethDst, n.mac) {
			t.Errorf("after the answer of %s a datagram to %s left for %s, want its own at %s", n.addr, kept.dst, kept.ethDst, n.mac)
		}
	}
}

// VALIDATES: the kernel spaces its Neighbor Solicitations by the Retrans Timer
// an advertisement set, however fast traffic asks for the neighbor.
// PREVENTS: a solicitation per packet.
//
// The gaps are measured between the kernel's own receive times on the peer end,
// so the scheduling of the test does not enter them.
func TestRFC4861SolicitationsRateLimited(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4861-7.2.2-4 positive -- with a Retrans Timer of 500 ms, the solicitations retransmitted for a neighbor that never answers are at least 500 ms apart while a datagram asks for it every 100 ms
	// RFC requirement: RFC4861-7.3.3-1 positive -- with a Retrans Timer of 500 ms, all Neighbor Solicitations to one neighbor, the unicast probes of a cached neighbor included, are at least 500 ms apart
	const (
		retrans = 500 * time.Millisecond
		// jitter allows for the timer tick between arming the timer and the
		// first solicitation reaching the wire.
		jitter = 20 * time.Millisecond
	)
	b := newNDBench(t, ndRoleHost, map[string]string{ndNeighFirstProbe: "1"})
	b.addAddress(ndGlobalCIDR)
	b.advertise(ndRouterOne, ndRouterFields{lifetime: 1800, retrans: uint32(retrans.Milliseconds())},
		ndLinkLayer(ndOptSourceLLA, ndRouterOne.mac))
	b.cache(ndNeighborTwo, netlink.NUD_STALE, false)

	unresolved, cached := b.dial(ndNeighbor.addr), b.dial(ndNeighborTwo.addr)
	b.drain()
	var frames []ndFrame
	for range 40 {
		for _, conn := range []net.Conn{unresolved, cached} {
			// The kernel may report the failed resolution on the socket.
			if _, err := conn.Write([]byte("ze")); err != nil && !errors.Is(err, unix.EHOSTUNREACH) {
				t.Fatalf("send to %s: %v", conn.RemoteAddr(), err)
			}
		}
		frames = append(frames, b.collect(100*time.Millisecond)...)
	}

	probes := ndSelect(frames, func(f *ndFrame) bool {
		return f.concerns(ndTypeNeighborSolicit, ndNeighborTwo.addr) && f.dst == ndNeighborTwo.addr
	})
	if len(probes) < 2 {
		t.Errorf("%d unicast probes of the cached neighbor, want at least 2", len(probes))
	}
	for _, target := range []netip.Addr{ndNeighbor.addr, ndNeighborTwo.addr} {
		sent := ndSelect(frames, ndSolicitationFor(target))
		if len(sent) < 3 {
			t.Errorf("%d solicitations for %s, want at least 3", len(sent), target)
		}
		for i := 1; i < len(sent); i++ {
			if gap := sent[i].at.Sub(sent[i-1].at); gap+jitter < retrans {
				t.Errorf("solicitations %d and %d for %s are %s apart, want at least %s", i-1, i, target, gap, retrans)
			}
		}
	}
}

// VALIDATES: the sender of each packet that waited for a neighbor learns that
// resolution failed.
// PREVENTS: a packet dropped without a word when its neighbor is gone.
//
// Ze's interface is a router here, so the sender is a host on the link and the
// indication is a packet on the wire.
func TestRFC4861ResolutionFailureReported(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4861-7.2.2-5 positive -- two packets a router queued for a neighbor that never answers each draw an ICMPv6 Destination Unreachable with code 3 to their source, holding the packet it is about
	b := newNDBench(t, ndRoleRouter, map[string]string{ndNeighRetransTimer: "200"})
	b.addAddress(ndGlobalCIDR)
	b.cache(ndNeighbor, netlink.NUD_STALE, false)
	missing := ndNode(0x66).addr

	ports := map[uint16]bool{5001: true, 5002: true}
	for port := range ports {
		b.sendIPv6(ndNeighbor, ndStation{missing, b.mac}, ndProtoUDP, 64, ndDatagram(ndNeighbor.addr, missing, port, []byte("ze")))
	}
	for len(ports) != 0 {
		report := b.await("Destination Unreachable for each queued packet", func(f *ndFrame) bool {
			return f.is(ndTypeUnreachable) && f.dst == ndNeighbor.addr
		})
		if report.payload[1] != 3 {
			t.Errorf("the Destination Unreachable has code %d, want 3", report.payload[1])
		}
		if len(report.payload) < 8+40+8 {
			t.Fatalf("the Destination Unreachable holds %d octets, too few for the packet it is about", len(report.payload))
		}
		if about := report.addressAt(8 + 24); about != missing {
			t.Errorf("the Destination Unreachable is about %s, want %s", about, missing)
		}
		port := binary.BigEndian.Uint16(report.payload[8+40+2:])
		if !ports[port] {
			t.Fatalf("a second or unknown indication for port %d", port)
		}
		delete(ports, port)
	}
}

// VALIDATES: a valid solicitation for an address the interface does not have
// is discarded.
// PREVENTS: the interface claiming, or learning from, a question about another
// node.
func TestRFC4861SolicitationForAnotherNodeDiscarded(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4861-7.2.3-1 positive -- a valid Neighbor Solicitation for an address that is not assigned to the interface draws no Neighbor Advertisement and creates no Neighbor Cache entry, sent to the interface's own Ethernet address or to the solicited-node group it shares, while the same solicitation for the address AddAddress installed is answered
	b := newNDBench(t, ndRoleHost, nil)
	b.addAddress(ndGlobalCIDR)
	// The stranger shares the solicited-node group of Ze's address, so the
	// multicast solicitation reaches the interface's Neighbor Discovery code.
	stranger := netip.MustParseAddr("2001:db8:2::1")
	option := ndLinkLayer(ndOptSourceLLA, ndNeighbor.mac)

	b.drain()
	b.send(b.packet(ndNeighbor, ndSolicitedNode(stranger), ndSolicit(stranger, option)))
	b.send(b.packet(ndNeighbor, ndGlobal, ndSolicit(stranger, option)))
	if answers := ndSelect(b.settle(), ndAdvertisementFor(stranger)); len(answers) != 0 {
		t.Errorf("%d Neighbor Advertisements for %s, want none", len(answers), stranger)
	}
	b.requireNoNeighbor("a solicitation for another node", ndNeighbor.addr)
	b.ask(ndNeighbor, ndGlobal)
}

// VALIDATES: what a Neighbor Solicitation changes in the cache entry of its
// sender, and what it leaves alone.
// PREVENTS: a new link-layer address trusted before it is verified, and a
// router forgotten because it asked a question.
//
// The answer to the solicitation uses the entry at once and moves it on to
// DELAY, so the state the solicitation set is read from the kernel's own
// neighbor notification.
func TestRFC4861SolicitationUpdatesSenderEntry(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4861-7.2.3-2 positive -- a Neighbor Solicitation whose Source Link-Layer Address differs from the cached one replaces it, and the kernel reports the entry changed from REACHABLE to STALE with the new address
	// RFC requirement: RFC4861-7.2.3-3 positive -- a Neighbor Solicitation leaves the IsRouter flag of its sender's entry set when it was set and clear when it was clear
	// RFC requirement: RFC4861-7.2.3-4 positive -- a Neighbor Solicitation from the unspecified address is answered and leaves the Neighbor Cache as it was
	// RFC requirement: RFC4861-D-1 positive -- a Neighbor Solicitation, which does not say whether its sender is a router, does not change the IsRouter flag of the sender's entry
	b := newNDBench(t, ndRoleHost, nil)
	b.addAddress(ndGlobalCIDR)

	updates := make(chan netlink.NeighUpdate, 256)
	done := make(chan struct{})
	t.Cleanup(func() { close(done) })
	if err := netlink.NeighSubscribe(updates, done); err != nil {
		t.Fatalf("subscribe to neighbor notifications: %v", err)
	}
	for i, router := range []bool{true, false} {
		node := ndNode(i + 1)
		moved := node.at(net.HardwareAddr{2, 0, 0, 0, 3, byte(i)})
		b.cache(node, netlink.NUD_REACHABLE, router)
		b.ask(moved, ndGlobal)

		timeout := time.After(ndWait)
		for reported := false; !reported; {
			select {
			case update := <-updates:
				if !update.IP.Equal(net.IP(node.addr.AsSlice())) || !bytes.Equal(update.HardwareAddr, moved.mac) {
					continue
				}
				reported = true
				if update.State != netlink.NUD_STALE {
					t.Errorf("the entry took %s in state %#x, want STALE", moved.mac, update.State)
				}
			case <-timeout:
				t.Fatalf("the kernel reported no entry for %s at %s", node.addr, moved.mac)
			}
		}
		entry, ok := b.neighbor(node.addr)
		if !ok {
			t.Fatalf("no entry for %s", node.addr)
		}
		if got := entry.Flags&netlink.NTF_ROUTER != 0; got != router {
			t.Errorf("IsRouter of %s became %v, want it left at %v", node.addr, got, router)
		}
	}

	b.settle()
	before := b.cachedLinkLayer()
	b.send(b.packet(ndNameless, ndSolicitedNode(ndGlobal), ndSolicit(ndGlobal)))
	b.await("answer to the unnamed solicitation", ndAdvertisementFor(ndGlobal))
	if after := b.cachedLinkLayer(); !maps.Equal(before, after) {
		t.Errorf("a solicitation from the unspecified address changed the cache from %v to %v", before, after)
	}
}

// VALIDATES: a message without a link-layer address option neither gives the
// host a link-layer address nor touches the one it has.
// PREVENTS: an entry built from the Ethernet header, which RFC 4861 never uses.
func TestRFC4861MessageWithoutLinkLayerOption(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4861-7.2-1 positive -- without a link-layer address option, a multicast Neighbor Solicitation from an unknown neighbor creates no Neighbor Cache entry, and a Neighbor Solicitation, a Router Advertisement and a Redirect about known neighbors sent from another Ethernet address change neither the cached link-layer address nor a REACHABLE state, while the Neighbor Solicitation with the option creates the entry
	b := newNDBench(t, ndRoleHost, nil)
	b.addAddress(ndGlobalCIDR)

	b.send(b.packet(ndNeighbor, ndSolicitedNode(ndGlobal), ndSolicit(ndGlobal)))
	b.settle()
	b.requireNoNeighbor("a solicitation without the option", ndNeighbor.addr)
	b.ask(ndNeighbor, ndGlobal)
	if n, ok := b.neighbor(ndNeighbor.addr); !ok || !bytes.Equal(n.HardwareAddr, ndNeighbor.mac) {
		t.Errorf("a solicitation with the option left the entry %v, want %s", n, ndNeighbor.mac)
	}

	b.learnRouter(ndRouterOne)
	b.cache(ndNeighborTwo, netlink.NUD_REACHABLE, false)
	b.send(b.packet(ndNeighborTwo.at(ndOtherMAC), ndGlobal, ndSolicit(ndGlobal)))
	b.settle()
	b.requireNeighbor("a solicitation without the option", ndNeighborTwo, netlink.NUD_REACHABLE, false)

	b.cache(ndRouterOne, netlink.NUD_REACHABLE, true)
	b.advertise(ndRouterOne.at(ndOtherMAC), ndRouterFields{lifetime: 1800})
	b.requireNeighbor("a Router Advertisement without the option", ndRouterOne, netlink.NUD_REACHABLE, true)

	b.cache(ndRouterTwo, netlink.NUD_REACHABLE, true)
	b.send(b.packet(ndRouterOne.at(ndOtherMAC), ndGlobal, ndRedirect(ndRouterTwo.addr, ndOffLink)))
	b.settle()
	b.requireNeighbor("a Redirect without the option", ndRouterTwo, netlink.NUD_REACHABLE, true)
}

// VALIDATES: the Neighbor Advertisement the kernel answers with for an address
// Ze installed.
// PREVENTS: an answer the solicitor cannot use, or cannot tell from an
// unsolicited one.
func TestRFC4861SolicitedAdvertisementSent(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4861-4.4-4 positive -- the Neighbor Advertisement answering a multicast solicitation carries a Target Link-Layer Address option holding the interface's Ethernet address
	// RFC requirement: RFC4861-4.4-5 positive -- a neighbor with no entry for the interface, soliciting to the solicited-node group, is answered with a Target Link-Layer Address option in the first Neighbor Advertisement
	// RFC requirement: RFC4861-7.2.4-1 positive -- the answer to a solicitation whose IP Destination Address is multicast includes the Target Link-Layer Address option, for a named and for an unspecified source
	// RFC requirement: RFC4861-7.2.4-3 positive -- the answer to a solicitation from the unspecified address has the Solicited flag clear and goes to the all-nodes address
	// RFC requirement: RFC4861-7.2.4-4 positive -- the answers to a multicast and to a unicast solicitation from a neighbor's address have the Solicited flag set and go to that address, at the neighbor's link-layer address
	b := newNDBench(t, ndRoleHost, nil)
	b.addAddress(ndGlobalCIDR)

	requireSolicited := func(what string, na *ndFrame) {
		t.Helper()
		if na.payload[4]&ndFlagSolicited == 0 {
			t.Errorf("%s has the Solicited flag clear", what)
		}
		if na.dst != ndNeighbor.addr || !bytes.Equal(na.ethDst, ndNeighbor.mac) {
			t.Errorf("%s went to %s at %s, want %s at %s", what, na.dst, na.ethDst, ndNeighbor.addr, ndNeighbor.mac)
		}
	}
	multicast := b.ask(ndNeighbor, ndGlobal)
	requireSolicited("the answer to a multicast solicitation", &multicast)
	b.requireLinkLayer("the answer to a multicast solicitation", &multicast, ndOptTargetLLA, b.mac)

	b.send(b.packet(ndNeighbor, ndGlobal, ndSolicit(ndGlobal, ndLinkLayer(ndOptSourceLLA, ndNeighbor.mac))))
	unicast := b.await("answer to a unicast solicitation", ndAdvertisementFor(ndGlobal))
	requireSolicited("the answer to a unicast solicitation", &unicast)

	b.send(b.packet(ndNameless, ndSolicitedNode(ndGlobal), ndSolicit(ndGlobal)))
	unnamed := b.await("answer to an unnamed solicitation", ndAdvertisementFor(ndGlobal))
	if unnamed.payload[4]&ndFlagSolicited != 0 {
		t.Error("the answer to the unspecified address has the Solicited flag set")
	}
	if unnamed.dst != ndAllNodes || !bytes.Equal(unnamed.ethDst, ndMulticastMAC(ndAllNodes)) {
		t.Errorf("the answer to the unspecified address went to %s at %s, want all nodes", unnamed.dst, unnamed.ethDst)
	}
	b.requireLinkLayer("the answer to the unspecified address", &unnamed, ndOptTargetLLA, b.mac)
}

// VALIDATES: what each kind of Neighbor Advertisement does to a cached
// neighbor, over the address, the reachability state and the IsRouter flag.
// PREVENTS: a proxy's answer displacing the neighbor's own, and an unsolicited
// message passing for proof that packets arrive.
func TestRFC4861AdvertisementUpdatesCache(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4861-7.2.5-1 positive -- with a STALE entry, a Neighbor Advertisement with the Override flag clear and another link-layer address changes neither the address, the state nor the IsRouter flag, though it has the Solicited and Router flags set
	// RFC requirement: RFC4861-7.2.5-2 positive -- a solicited Neighbor Advertisement updates the entry in each of the three cases: the Override flag with another link-layer address, the cached address with the flag clear, and no Target Link-Layer Address option with the flag clear
	// RFC requirement: RFC4861-7.2.5-3 positive -- the address in the Target Link-Layer Address option of an overriding Neighbor Advertisement replaces the cached one
	// RFC requirement: RFC4861-7.2.5-4 positive -- a Neighbor Advertisement with the Solicited flag set moves a STALE entry to REACHABLE
	// RFC requirement: RFC4861-7.2.5-5 positive -- a Neighbor Advertisement with the Solicited flag clear that changes the link-layer address moves a REACHABLE entry to STALE
	// RFC requirement: RFC4861-7.2.5-6 positive -- the entry's IsRouter flag becomes set after an advertisement with the Router flag set, and clear after one with it clear
	// RFC requirement: RFC4861-7.3.1-1 positive -- a Neighbor Advertisement with the Solicited flag clear and a Router Advertisement, each with the cached link-layer address, leave a STALE entry STALE, while a solicited Neighbor Advertisement makes it REACHABLE
	b := newNDBench(t, ndRoleHost, nil)
	b.addAddress(ndGlobalCIDR)
	const stale, reachable = netlink.NUD_STALE, netlink.NUD_REACHABLE
	same, other := ndRouterOne.mac, ndOtherMAC

	for _, c := range []struct {
		name       string
		state      int
		router     bool
		flags      uint8
		mac        net.HardwareAddr // nil: no Target Link-Layer Address option
		wantMAC    net.HardwareAddr
		wantState  int
		wantRouter bool
	}{
		{"another address without Override", stale, false, ndFlagRouter | ndFlagSolicited, other, same, stale, false},
		{"another address with Override, solicited", stale, false, ndFlagOverride | ndFlagSolicited, other, other, reachable, false},
		{"another address with Override, unsolicited", reachable, false, ndFlagOverride, other, other, stale, false},
		{"cached address without Override, solicited", stale, false, ndFlagSolicited, same, same, reachable, false},
		{"no address option, solicited", stale, false, ndFlagSolicited, nil, same, reachable, false},
		{"cached address, unsolicited", stale, false, ndFlagOverride, same, same, stale, false},
		{"Router flag set", stale, false, ndFlagRouter | ndFlagSolicited, same, same, reachable, true},
		{"Router flag clear", stale, true, ndFlagSolicited, same, same, reachable, false},
	} {
		b.cache(ndRouterOne, c.state, c.router)
		var option []byte
		if c.mac != nil {
			option = ndLinkLayer(ndOptTargetLLA, c.mac)
		}
		b.send(b.packet(ndRouterOne, b.lla, ndAdvert(c.flags, ndRouterOne.addr, option)))
		b.settle()
		b.requireNeighbor(c.name, ndRouterOne.at(c.wantMAC), c.wantState, c.wantRouter)
	}

	b.cache(ndRouterOne, stale, false)
	b.advertise(ndRouterOne, ndRouterFields{lifetime: 1800}, ndLinkLayer(ndOptSourceLLA, same))
	b.requireNeighbor("a Router Advertisement with the cached address", ndRouterOne, stale, true)
}

// VALIDATES: a router that says it is one no longer is dropped, and the
// destinations behind it move.
// PREVENTS: traffic sent for good to a node that stopped forwarding.
func TestRFC4861RouterBecomesHost(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4861-7.2.5-7 positive -- a Neighbor Advertisement from a default router with the Router flag clear removes it from the default routers, and the next datagrams of a socket that was sending through it leave for the other router
	// RFC requirement: RFC4861-7.3.3-2 positive -- a Neighbor Advertisement from a default router with the Router flag set keeps it a default router, and one with the flag clear removes it, so the flag is compared with the recorded one
	// RFC requirement: RFC4861-7.3.3-3 positive -- once the router is seen to be a host, it is no default router and a socket that was sending through it sends through the other router
	b := newNDBench(t, ndRoleHost, nil)
	b.addAddress(ndGlobalCIDR)
	b.learnRouter(ndRouterOne)
	conn := b.dial(ndOffLink)
	b.write(conn)
	if f := b.await("datagram through the first router", ndDatagramTo(ndOffLink)); !bytes.Equal(f.ethDst, ndRouterOne.mac) {
		t.Fatalf("the datagram left for %s, want %s", f.ethDst, ndRouterOne.mac)
	}
	b.learnRouter(ndRouterTwo)

	say := func(flags uint8) {
		t.Helper()
		b.send(b.packet(ndRouterOne, b.lla, ndAdvert(flags|ndFlagSolicited|ndFlagOverride, ndRouterOne.addr,
			ndLinkLayer(ndOptTargetLLA, ndRouterOne.mac))))
		b.settle()
	}
	say(ndFlagRouter)
	if !b.hasDefaultRouter(ndRouterOne.addr) {
		t.Fatalf("%s is no default router after an advertisement that says it is a router", ndRouterOne.addr)
	}
	say(0)
	if b.hasDefaultRouter(ndRouterOne.addr) {
		t.Errorf("%s is still a default router after it said it is a host", ndRouterOne.addr)
	}
	b.requireNeighbor("the former router", ndRouterOne, netlink.NUD_REACHABLE, false)
	for i := range 3 {
		b.write(conn)
		if f := b.await("datagram after the change", ndDatagramTo(ndOffLink)); !bytes.Equal(f.ethDst, ndRouterTwo.mac) {
			t.Errorf("datagram %d left for %s, want the other router %s", i, f.ethDst, ndRouterTwo.mac)
		}
	}
}

// VALIDATES: a link that delivers in both directions does not make a neighbor
// reachable.
// PREVENTS: a carrier or a received frame passing for the end-to-end
// confirmation Neighbor Unreachability Detection needs.
func TestRFC4861LinkDeliveryIsNotReachability(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4861-7.3.3-4 positive -- the link delivers a datagram to a STALE neighbor and frames from it, with the carrier up, and the host still sends the neighbor a unicast Neighbor Solicitation and does not hold it REACHABLE until a solicited Neighbor Advertisement answers
	b := newNDBench(t, ndRoleHost, map[string]string{ndNeighFirstProbe: "1"})
	b.addAddress(ndGlobalCIDR)
	b.cache(ndNeighbor, netlink.NUD_STALE, false)
	b.requireFirstHop("a cached neighbor", ndNeighbor.addr, ndNeighbor.mac)

	b.sendIPv6(ndNeighbor, ndStation{ndGlobal, b.mac}, ndProtoUDP, 64, ndDatagram(ndNeighbor.addr, ndGlobal, 4789, []byte("ze")))
	b.settle()
	if n, ok := b.neighbor(ndNeighbor.addr); !ok || n.State == netlink.NUD_REACHABLE {
		t.Errorf("the neighbor's entry is in state %#x (present %v) after link traffic alone, want it unconfirmed", n.State, ok)
	}
	probe := b.await("unicast probe of the neighbor", ndSolicitationFor(ndNeighbor.addr))
	if probe.dst != ndNeighbor.addr || !bytes.Equal(probe.ethDst, ndNeighbor.mac) {
		t.Errorf("the probe went to %s at %s, want the cached neighbor", probe.dst, probe.ethDst)
	}
	b.send(b.packet(ndNeighbor, ndGlobal,
		ndAdvert(ndFlagSolicited|ndFlagOverride, ndNeighbor.addr, ndLinkLayer(ndOptTargetLLA, ndNeighbor.mac))))
	b.settle()
	b.requireNeighbor("the answered probe", ndNeighbor, netlink.NUD_REACHABLE, false)
}
