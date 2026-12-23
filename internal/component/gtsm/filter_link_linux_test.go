//go:build linux

// Design: docs/architecture/gtsm.md -- the rules of a link-local peer and the link they are on
// Overview: gtsm.go -- fromLink and unnamedLink; link_local_linux.go -- peerOnLink, the code under test
// Related: filter_link_test.go -- the text of the same rules
// Related: rfc5082_listener_integration_linux_test.go -- listenTCP, publishGTSMPeers and synACK
//
// The TestKernel tests are the proof that a packet is dropped on one link and not
// on the other. Each runs in a user and network namespace of its own.

package gtsm

import (
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/test/userns"
)

// receiveOnlyPeer has a floor and no hop limit, as `ttl min` gives it. It has no
// host route, so no error about a route can stand in for one about its rule.
func receiveOnlyPeer(addr string) Peer {
	p := linkLocalPeer(addr)
	p.HopLimit = 0
	return p
}

// TestIndexOfALinkBecomesItsName publishes a peer and a range whose interface is
// given by its index, before that interface exists and after.
//
// VALIDATES: the first publication names both in its error. The same set, published
// again, reaches the kernel with the name of the interface and gives no error.
// PREVENTS: a rule that compares the name of the interface with its index, which
// no packet matches, so the peer has no protection and nothing says so.
func TestIndexOfALinkBecomesItsName(t *testing.T) {
	seams := captureSeams(t)
	peers := []Peer{receiveOnlyPeer("fe80::1%3")}
	ranges := []Range{{Prefix: netip.MustParsePrefix("fe80::/10"), Link: "3", Port: 179, Floor: 255}}

	standInLinks(t, "eth1") // it has the index 2
	err := SetPeers(peers, ranges)
	if err == nil || !strings.Contains(err.Error(), "fe80::1%3") || !strings.Contains(err.Error(), "fe80::/10 on interface 3") {
		t.Fatalf("SetPeers = %v, want an error that names the peer and the range", err)
	}

	standInLinks(t, "eth1", "eth2")
	if err := SetPeers(peers, ranges); err != nil {
		t.Fatalf("SetPeers with the interface: %v", err)
	}
	if len(seams.tables) != 2 {
		t.Fatalf("the filter was published %d times, want 2", len(seams.tables))
	}
	held, heldRanges, _ := publishedPeers()
	for _, term := range linkTerms(t, held, heldRanges) {
		if term.link != "eth2" {
			t.Errorf("rule %q matches the interface %q, want eth2", term.name, term.link)
		}
	}
	if peers[0].Addr.Zone() != "3" || ranges[0].Link != "3" {
		t.Error("the publication changed the slices of its caller")
	}
}

// TestPublicationOfAPeerWithoutItsLink publishes a peer that names no interface,
// and one that names an interface the kernel does not have.
//
// VALIDATES: the first has no rule, and the error says so. The second has its rule,
// which waits for the interface, and no error.
// PREVENTS: a peer that lost its rule in silence.
func TestPublicationOfAPeerWithoutItsLink(t *testing.T) {
	captureSeams(t)
	standInLinks(t, "eth1")
	err := SetPeers([]Peer{receiveOnlyPeer("fe80::1")}, nil)
	if err == nil || !strings.Contains(err.Error(), "no rule protects fe80::1: ") {
		t.Errorf("SetPeers = %v, want an error that says the peer has no rule", err)
	}
	absent := []Peer{receiveOnlyPeer("fe80::1%eth9")}
	if err := SetPeers(absent, nil); err != nil {
		t.Errorf("SetPeers for an interface that is not there yet: %v", err)
	}
	assertLinkTerms(t, linkTerms(t, current, nil), []linkTerm{
		{name: "dangerous-fe80--1-listen_eth9", link: "eth9", drops: true},
	})
}

// TestGTSMDoctorTellsTheLinkOfARule has the rule of one of two peers with one
// address, and no rule of a range on one link.
//
// VALIDATES: the findings name the other peer with its interface, and the range
// with its interface.
// PREVENTS: a doctor that takes the rule of one peer for the rule of the other.
func TestGTSMDoctorTellsTheLinkOfARule(t *testing.T) {
	standInLinks(t, "eth1", "eth2")
	first, second := receiveOnlyPeer("fe80::1%eth1"), receiveOnlyPeer("fe80::1%eth2")
	publishedInThisProcess(t, first, second)
	currentRanges = []Range{{Prefix: netip.MustParsePrefix("fe80::/64"), Link: "eth1", Port: 179, Floor: 255}}
	standInKernel(t, &kernelStandIn{tables: FilterTables([]Peer{first}, nil)})

	diags := registeredKernelStateCheck(t).Check(diagnostic.DoctorCheckContext{Tree: bgpTree()})
	if len(diags) != 2 {
		t.Fatalf("diagnostics = %+v, want one for %s and one for the range", diags, second.Addr)
	}
	if diags[0].Path != "fe80::1%eth2" || !strings.Contains(diags[0].Message, "dangerous-fe80--1-listen_eth2") {
		t.Errorf("the first finding is %+v, want the peer on eth2 and its rule", diags[0])
	}
	if diags[1].Path != "fe80::/64 on interface eth1" {
		t.Errorf("the second finding is %+v, want the range on eth1", diags[1])
	}
}

// TestGTSMDoctorReportsAPeerWithoutARule has a peer with no interface, one with an
// index that no interface has, and one whose index got its interface after the
// publication. The kernel holds every rule that Ze published.
//
// VALIDATES: each peer has one finding, with its cause and a command.
// PREVENTS: a healthy answer because no published rule is missing, while no rule
// protects the peer.
func TestGTSMDoctorReportsAPeerWithoutARule(t *testing.T) {
	for addr, cause := range map[string]string{
		"fe80::1":   "names no interface",
		"fe80::1%9": "no interface 9",
		"fe80::1%3": "interface eth2, which has the index 3, was not there",
	} {
		t.Run(addr, func(t *testing.T) {
			standInLinks(t, "eth1", "eth2")
			p := receiveOnlyPeer(addr)
			publishedInThisProcess(t, p)
			standInKernel(t, &kernelStandIn{tables: FilterTables([]Peer{p}, nil)})

			diags := registeredKernelStateCheck(t).Check(diagnostic.DoctorCheckContext{Tree: bgpTree()})
			if len(diags) != 1 {
				t.Fatalf("diagnostics = %+v, want one", diags)
			}
			if diags[0].Path != addr || diags[0].Fix != "ip link show" || !strings.Contains(diags[0].Message, cause) {
				t.Errorf("the finding is %+v, want %s with the cause %q", diags[0], addr, cause)
			}
		})
	}
}

// TestGTSMDoctorReportsARangeWithoutARule has a range on an interface given by an
// index that no interface has. The addresses of the range are not link-local, as for
// a group that listens on a link-local address. The kernel holds every rule that Ze
// published, or its rules cannot be read.
//
// VALIDATES: the range has one finding of its own, with its cause, a command, and
// what follows from a missing drop or a missing claim.
// PREVENTS: a healthy answer while no packet matches the rule of the range.
func TestGTSMDoctorReportsARangeWithoutARule(t *testing.T) {
	for floor, effect := range map[uint8]string{255: noTermEffect, 0: "a neighbor with no TTL security can be blocked"} {
		t.Run(effect, func(t *testing.T) {
			standInLinks(t, "eth1", "eth2")
			publishedInThisProcess(t)
			currentRanges = []Range{{
				Prefix: netip.MustParsePrefix("2001:db8::/32"), Local: netip.MustParseAddr("fe80::a"), Link: "9", Port: 179, Floor: floor,
			}}
			standInKernel(t, &kernelStandIn{tables: FilterTables(nil, currentRanges)})

			diags := registeredKernelStateCheck(t).Check(diagnostic.DoctorCheckContext{Tree: bgpTree()})
			if len(diags) != 1 {
				t.Fatalf("diagnostics = %+v, want one", diags)
			}
			const path = "2001:db8::/32 to fe80::a on interface 9"
			if diags[0].Path != path || diags[0].Fix != "ip link show" {
				t.Errorf("the finding is %+v, want %s with the command ip link show", diags[0], path)
			}
			for _, part := range []string{"no interface 9", effect} {
				if !strings.Contains(diags[0].Message, part) {
					t.Errorf("message = %q, want %q in it", diags[0].Message, part)
				}
			}
		})
	}
}

// TestIndexOfALinkBecomesItsNameForAnyRange publishes a range of addresses that are
// not link-local, on an interface given by its index.
//
// VALIDATES: the rule names the interface, and the publication gives no error.
// PREVENTS: a lookup by the prefix of the range, which has no interface unless it is
// link-local: the rule then compares the name of the interface with its index.
func TestIndexOfALinkBecomesItsNameForAnyRange(t *testing.T) {
	captureSeams(t)
	standInLinks(t, "eth1", "eth2")
	group := Range{Prefix: netip.MustParsePrefix("2001:db8::/32"), Local: netip.MustParseAddr("fe80::a"), Link: "3", Port: 179, Floor: 255}
	if err := SetPeers(nil, []Range{group}); err != nil {
		t.Fatalf("SetPeers: %v", err)
	}
	assertLinkTerms(t, linkTerms(t, nil, currentRanges), []linkTerm{
		{name: "dangerous-2001-db8---32-listen__to-fe80--a_eth2", link: "eth2", to: "fe80::a", drops: true},
	})
}

// TestFirstRangeHoldsALinkWrittenTwoWays publishes the ranges of two groups on one
// interface. One names it, the other gives its index, and their floors differ.
//
// VALIDATES: only the range that comes first has a rule, with its own floor. A first
// range without GTSM leaves no rule at all.
// PREVENTS: the floor of the second group dropping the SYNs that the listener gives to
// the first. RFC 5082 Section 3: "MUST NOT drop (as part of GTSM processing) packets
// classified as Trusted or Unknown."
//
// MUTATION: append every range in sortedRanges, without the sameSource test: the
// publication holds two ranges.
func TestFirstRangeHoldsALinkWrittenTwoWays(t *testing.T) {
	captureSeams(t)
	standInLinks(t, "eth1", "eth2")
	named := Range{Prefix: netip.MustParsePrefix("fe80::/10"), Local: netip.MustParseAddr("fe80::a"), Link: "eth2", Port: 179, Floor: 253}
	indexed := named
	indexed.Prefix, indexed.Link, indexed.Floor = netip.MustParsePrefix("fe80::9/10"), "3", 255
	plain := named
	plain.Floor = 0
	for _, tc := range []struct {
		name   string
		ranges []Range
		floors []uint8
	}{
		{"the name first", []Range{named, indexed}, []uint8{253}},
		{"the index first", []Range{indexed, named}, []uint8{255}},
		{"no GTSM first", []Range{plain, indexed}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := SetPeers(nil, tc.ranges); err != nil {
				t.Fatalf("SetPeers: %v", err)
			}
			var floors []uint8
			for _, r := range currentRanges {
				if r.Link != "eth2" {
					t.Errorf("the range is on %q, want eth2", r.Link)
				}
				floors = append(floors, r.Floor)
			}
			if !slices.Equal(floors, tc.floors) {
				t.Errorf("the published floors are %v, want %v", floors, tc.floors)
			}
		})
	}
}

// TestKernelJudgesAGroupAtItsLocalAddress has two groups with one range and one port
// on two local addresses of Ze, in a real kernel. The first has GTSM.
//
// VALIDATES: a SYN below the floor is dropped at the address of the first group and
// answered at the address of the second, also at TTL 1.
// PREVENTS: the floor of one group that drops the packets of another. RFC 5082
// Section 3: "MUST NOT drop (as part of GTSM processing) packets classified as
// Trusted or Unknown."
func TestKernelJudgesAGroupAtItsLocalAddress(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	bed := newTestbed(t)
	link, err := netlink.LinkByIndex(bed.zeIndex)
	if err != nil {
		t.Fatalf("find the interface of Ze: %v", err)
	}
	second := netip.MustParseAddr("192.0.2.9")
	bed.addAddress(link, second, 24)
	listenTCP(t, zeV4, bgpPort)
	listenTCP(t, second, bgpPort)
	group := netip.MustParsePrefix("192.0.2.0/24")
	if err := SetPeers(nil, []Range{
		{Prefix: group, Local: zeV4, Port: bgpPort, Floor: 255},
		{Prefix: group, Local: second, Port: bgpPort},
	}); err != nil {
		t.Fatalf("SetPeers: %v", err)
	}
	t.Cleanup(func() {
		current = nil
		currentRanges = nil
		if err := firewall.RegisterTables(filterOwner, nil); err != nil {
			t.Errorf("withdraw the table registration: %v", err)
		}
	})
	const rule = "dangerous-192-0-2-0-24-listen__to-192-0-2-1"

	bed.injectTCP(peerV4, zeV4, 254, tcpSegment(peerV4, zeV4, 43001, bgpPort, 1000, 0, tcpFlagSYN))
	if _, answered := bed.synACK(zeV4, peerV4, 43001, noAnswerWait); answered {
		t.Fatal("the kernel answered a SYN at 254 to the group with the floor 255")
	}
	if got := listenTermPackets(t, rule); got != 1 {
		t.Fatalf("%s matched %d packets, want the one SYN", rule, got)
	}
	for i, tc := range []struct {
		local netip.Addr
		ttl   uint8
	}{{zeV4, 255}, {second, 254}, {second, 1}} {
		sourcePort := uint16(43002 + i) //nolint:gosec // i is 0 to 2
		bed.injectTCP(peerV4, tc.local, tc.ttl, tcpSegment(peerV4, tc.local, sourcePort, bgpPort, 1000, 0, tcpFlagSYN))
		if _, answered := bed.synACK(tc.local, peerV4, sourcePort, captureWait); !answered {
			t.Fatalf("the kernel sent no SYN-ACK to a SYN at %d to %s", tc.ttl, tc.local)
		}
	}
	if got := listenTermPackets(t, rule); got != 1 {
		t.Fatalf("%s matched %d packets, want only the SYN at 254", rule, got)
	}
}

// The one address that both peers of the kernel tests have, and Ze's own address,
// which is also the same on both links.
var (
	sharedPeer = netip.MustParseAddr("fe80::1")
	sharedZe   = netip.MustParseAddr("fe80::2")
)

// linkEnd is one veth pair of a test: Ze's end, and the index of the far end that
// the frames of the peer leave from.
type linkEnd struct {
	*testbed
	far int
}

// linkLocalEnd gives Ze's end of a pair the shared addresses. It makes the pair
// first when the namespace does not have it.
func linkLocalEnd(bed *testbed, near, far string) linkEnd {
	bed.t.Helper()
	if _, err := netlink.LinkByName(near); err != nil {
		if err := netlink.LinkAdd(&netlink.Veth{Name: near, PeerName: far}); err != nil {
			bed.t.Fatalf("create the veth pair %s/%s: %v", near, far, err)
		}
	}
	links := make([]netlink.Link, 0, 2)
	for _, name := range []string{near, far} {
		link, err := netlink.LinkByName(name)
		if err != nil {
			bed.t.Fatalf("find %s: %v", name, err)
		}
		if err := netlink.LinkSetUp(link); err != nil {
			bed.t.Fatalf("link up %s: %v", name, err)
		}
		links = append(links, link)
	}
	end := linkEnd{
		testbed: &testbed{t: bed.t, zeIndex: links[0].Attrs().Index, zeMAC: links[0].Attrs().HardwareAddr},
		far:     links[1].Attrs().Index,
	}
	end.captureFD = end.openPacketSocket(end.zeIndex)
	end.injectFD = end.openPacketSocket(end.far)
	end.addAddress(links[0], sharedZe, 64)
	end.addNeighbor(links[0], sharedPeer)
	end.waitForIPv6(sharedZe)
	return end
}

// syn sends a SYN of the shared peer address to the BGP port of Ze on this link.
// testbed.inject always sends on the first pair, so it cannot do this.
func (l linkEnd) syn(hopLimit uint8, sourcePort uint16) {
	l.t.Helper()
	segment := tcpSegment(sharedPeer, sharedZe, sourcePort, bgpPort, 1000, 0, tcpFlagSYN)
	packet := ipv6Packet(sharedPeer, sharedZe, hopLimit, unix.IPPROTO_TCP, segment)
	to := &unix.SockaddrLinklayer{Protocol: allEtherTypes, Ifindex: l.far, Halen: 6}
	copy(to.Addr[:], l.zeMAC)
	if err := unix.Sendto(l.injectFD, ethernetFrame(l.zeMAC, peerMAC, ethertypeIPv6, packet), 0, to); err != nil {
		l.t.Fatalf("send a SYN on the interface %d: %v", l.far, err)
	}
}

// requireDropped sends a SYN and requires that the named rule drops it.
func (l linkEnd) requireDropped(hopLimit uint8, sourcePort uint16, term string) {
	l.t.Helper()
	before := listenTermPackets(l.t, term)
	l.syn(hopLimit, sourcePort)
	if _, answered := l.synACK(sharedZe, sharedPeer, sourcePort, noAnswerWait); answered {
		l.t.Fatalf("the kernel answered a SYN at %d, want it dropped by %s", hopLimit, term)
	}
	if got := listenTermPackets(l.t, term) - before; got != 1 {
		l.t.Fatalf("%s matched %d packets, want the one SYN", term, got)
	}
}

// requireAnswered sends a SYN and requires that TCP answers it on this link.
func (l linkEnd) requireAnswered(hopLimit uint8, sourcePort uint16) {
	l.t.Helper()
	l.syn(hopLimit, sourcePort)
	if _, answered := l.synACK(sharedZe, sharedPeer, sourcePort, captureWait); !answered {
		l.t.Fatalf("the kernel sent no SYN-ACK to a SYN at %d on the interface %d; rules that matched: %q",
			hopLimit, l.zeIndex, termsMatched(l.t))
	}
}

// TestKernelJudgesALinkLocalPeerOnItsOwnLink has two peers with one link-local
// address on two links, in a real kernel. The first has GTSM. The second has none,
// and then has it with another hop count.
//
// VALIDATES: a SYN below the floor of the first is dropped on its link and answered
// on the other, and each peer is judged by its own floor.
// PREVENTS: GTSM of one peer that drops the packets of another. RFC 5082 Section 3:
// "MUST NOT drop (as part of GTSM processing) packets classified as Trusted or
// Unknown."
func TestKernelJudgesALinkLocalPeerOnItsOwnLink(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	bed := newTestbed(t)
	one := linkLocalEnd(bed, "zegtsm0", "zegtsm1")
	two := linkLocalEnd(bed, "zegtsm2", "zegtsm3")
	listenTCP(t, netip.IPv6Unspecified(), bgpPort)
	const ruleOne, ruleTwo = "dangerous-fe80--1-listen_zegtsm0", "dangerous-fe80--1-listen_zegtsm2"
	first := linkLocalPeer("fe80::1%zegtsm0")

	publishGTSMPeers(t, first)
	one.requireDropped(254, 41001, ruleOne)
	one.requireAnswered(255, 41002)
	two.requireAnswered(254, 41003)
	two.requireAnswered(1, 41004)

	second := linkLocalPeer("fe80::1%zegtsm2")
	second.Floor = 253
	publishGTSMPeers(t, first, second)
	two.requireAnswered(253, 41005)
	two.requireDropped(252, 41006, ruleTwo)
	one.requireDropped(253, 41007, ruleOne)
}

// TestKernelAppliesARuleToALaterLink publishes a peer whose interface does not
// exist, makes the interface, removes it and makes it again. Nothing is published
// in between.
//
// VALIDATES: the kernel takes the rule, and drops a SYN below the floor each time
// the interface is there.
// PREVENTS: a match on the index of the interface, which the kernel refuses or which
// no longer matches the interface that comes back.
func TestKernelAppliesARuleToALaterLink(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	bed := newTestbed(t)
	listenTCP(t, netip.IPv6Unspecified(), bgpPort)
	publishGTSMPeers(t, receiveOnlyPeer("fe80::1%zegtsm2"))

	for i := range uint16(2) {
		end := linkLocalEnd(bed, "zegtsm2", "zegtsm3")
		end.requireDropped(254, 42001+2*i, "dangerous-fe80--1-listen_zegtsm2")
		end.requireAnswered(255, 42002+2*i)
		link, err := netlink.LinkByName("zegtsm2")
		if err != nil {
			t.Fatalf("find zegtsm2: %v", err)
		}
		if err := netlink.LinkDel(link); err != nil {
			t.Fatalf("remove zegtsm2: %v", err)
		}
	}
}
