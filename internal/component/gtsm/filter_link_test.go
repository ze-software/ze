// Design: docs/architecture/gtsm.md -- the rules of a link-local peer and the link they are on
// Overview: gtsm.go -- fromLink, claimTerm and rangeTerm, the code under test
// Related: filter_link_linux_test.go -- the same rules in a real kernel
//
// These tests read the rules as Ze writes them. They do not prove that a kernel
// drops a packet on one link and lets it through on the other:
// TestKernelJudgesALinkLocalPeerOnItsOwnLink does.

package gtsm

import (
	"net/netip"
	"reflect"
	"testing"

	"github.com/ze-software/ze/internal/component/firewall"
)

// linkTerm is what these tests compare of a term: its name, the interface it
// matches ("" for every one), and whether it drops.
type linkTerm struct {
	name, link string
	drops      bool
}

func linkTerms(t *testing.T, peers []Peer, ranges []Range) []linkTerm {
	t.Helper()
	tables := FilterTables(peers, ranges)
	if err := firewall.ValidateTables(tables); err != nil {
		t.Fatalf("the firewall component refuses the table: %v", err)
	}
	var got []linkTerm
	for _, table := range tables {
		for _, term := range table.Chains[0].Terms {
			if err := firewall.ValidateName(term.Name); err != nil {
				t.Errorf("the name of a rule is not valid: %v", err)
			}
			read := linkTerm{name: term.Name}
			for _, match := range term.Matches {
				if in, ok := match.(firewall.MatchInputInterface); ok {
					read.link = in.Name
				}
			}
			_, read.drops = term.Actions[0].(firewall.Drop)
			got = append(got, read)
		}
	}
	return got
}

func assertLinkTerms(t *testing.T, got, want []linkTerm) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("rules = %+v, want %+v", got, want)
	}
}

func floorPeer(addr string, floor uint8) Peer {
	return Peer{Addr: netip.MustParseAddr(addr), Port: 179, HopLimit: 255, Floor: floor}
}

// TestLinkLocalPeersHaveTheirOwnRule builds the rules of two peers with one
// address on two interfaces and with two floors.
//
// VALIDATES: each rule matches the interface of its peer, and the two names differ.
// PREVENTS: the rule of one peer dropping the packets of the other, and a doctor
// that takes the rule of one for the rule of the other.
func TestLinkLocalPeersHaveTheirOwnRule(t *testing.T) {
	first, second := floorPeer("fe80::1%eth0", 255), floorPeer("fe80::1%eth1", 253)
	assertLinkTerms(t, linkTerms(t, []Peer{first, second}, nil), []linkTerm{
		{name: "dangerous-fe80--1-listen_eth0", link: "eth0", drops: true},
		{name: "dangerous-fe80--1-listen_eth1", link: "eth1", drops: true},
	})
	want := []firewall.Match{
		firewall.MatchProtocol{Protocol: "tcp"}, // first, for the IKE fast path (listenPortTerm)
		firewall.MatchInputInterface{Name: "eth1"},
		firewall.MatchSourceAddress{Prefixes: []netip.Prefix{netip.MustParsePrefix("fe80::1/128")}},
		firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 179, Hi: 179}}},
		firewall.MatchIPv6HopLimitBelow{Floor: 253},
	}
	if got := peerTerms(second)[0].Matches; !reflect.DeepEqual(got, want) {
		t.Errorf("matches = %+v, want %+v", got, want)
	}
}

// TestLinkLocalPeerWithoutALinkHasNoRule builds the rules of a GTSM peer that
// names no interface, inside a GTSM range.
//
// VALIDATES: the peer has no drop and no claim, and the range keeps its rule.
// PREVENTS: a rule for a session that cannot exist that drops the packets of a
// peer without GTSM on some interface, or that opens the range for its address.
func TestLinkLocalPeerWithoutALinkHasNoRule(t *testing.T) {
	group := Range{Prefix: netip.MustParsePrefix("fe80::/10"), Port: 179, Floor: 255}
	assertLinkTerms(t, linkTerms(t, []Peer{floorPeer("fe80::1", 255)}, []Range{group}), []linkTerm{
		{name: "dangerous-fe80---10-listen", drops: true},
	})
}

// TestOtherPeersKeepTheirRules builds the rules of peers whose address is not an
// IPv6 link-local one, two of them with a zone or on an IPv4 link-local address.
//
// VALIDATES: no rule matches an interface, and the names are the ones of before.
// PREVENTS: a change for a peer that has one path on every interface: its packets
// can arrive on an interface that its configuration does not name.
func TestOtherPeersKeepTheirRules(t *testing.T) {
	for addr, name := range map[string]string{
		"192.0.2.1":       "dangerous-192-0-2-1-listen",
		"169.254.0.1":     "dangerous-169-254-0-1-listen",
		"2001:db8::1":     "dangerous-2001-db8--1-listen",
		"2001:db8::1%eth": "dangerous-2001-db8--1-listen",
	} {
		t.Run(addr, func(t *testing.T) {
			terms := linkTerms(t, []Peer{floorPeer(addr, 255)}, nil)
			if len(terms) == 0 {
				t.Fatal("the peer has no rule")
			}
			if terms[0].name != name {
				t.Errorf("the first rule is %q, want %q", terms[0].name, name)
			}
			for _, term := range terms {
				if term.link != "" {
					t.Errorf("rule %q matches the interface %q, want none", term.name, term.link)
				}
			}
		})
	}
}

// TestRangeSparesALinkLocalPeerOnItsLink has a GTSM range over every link-local
// address, a peer without GTSM on one interface, and a GTSM peer on another.
//
// VALIDATES: each claim is on the interface of its peer.
// PREVENTS: a claim on every interface, which takes the protection of the range
// from a member with the same address on another link.
func TestRangeSparesALinkLocalPeerOnItsLink(t *testing.T) {
	group := Range{Prefix: netip.MustParsePrefix("fe80::/10"), Port: 179, Floor: 255}
	plain := Range{Prefix: netip.MustParsePrefix("fe80::1/128"), Link: "eth1", Port: 179}
	assertLinkTerms(t, linkTerms(t, []Peer{floorPeer("fe80::1%eth0", 253)}, []Range{group, plain}), []linkTerm{
		{name: "dangerous-fe80--1-listen_eth0", link: "eth0", drops: true},
		{name: "claimed-fe80--1-listen_eth0", link: "eth0"},
		{name: "claimed-fe80--1-listen_eth1", link: "eth1"},
		{name: "dangerous-fe80---10-listen", drops: true},
	})
}

// TestRangesOnTwoLinks has groups that listen on link-local addresses.
//
// VALIDATES: a range on one link owes no claim against the same prefix on another
// link. Against the same prefix on every link it owes one, ahead of that drop, and
// so does a longer prefix on every link against a shorter one on one link.
// PREVENTS: a group without GTSM whose SYNs the rule of another group drops.
func TestRangesOnTwoLinks(t *testing.T) {
	all := netip.MustParsePrefix("fe80::/10")
	guarded := Range{Prefix: all, Link: "eth0", Port: 179, Floor: 255}
	t.Run("two links", func(t *testing.T) {
		plain := Range{Prefix: all, Link: "eth1", Port: 179}
		assertLinkTerms(t, linkTerms(t, nil, []Range{plain, guarded}), []linkTerm{
			{name: "dangerous-fe80---10-listen_eth0", link: "eth0", drops: true},
		})
	})
	t.Run("one link and every link", func(t *testing.T) {
		everywhere := Range{Prefix: all, Port: 179, Floor: 254}
		assertLinkTerms(t, linkTerms(t, nil, []Range{everywhere, guarded}), []linkTerm{
			{name: "dangerous-fe80---10-listen_eth0", link: "eth0", drops: true},
			{name: "claimed-fe80---10-listen_eth0", link: "eth0"},
			{name: "dangerous-fe80---10-listen", drops: true},
		})
	})
	t.Run("a longer prefix on every link", func(t *testing.T) {
		longer := Range{Prefix: netip.MustParsePrefix("fe80::/64"), Port: 179}
		assertLinkTerms(t, linkTerms(t, nil, []Range{longer, guarded}), []linkTerm{
			{name: "claimed-fe80---64-listen"},
			{name: "dangerous-fe80---10-listen_eth0", link: "eth0", drops: true},
		})
	})
}

// TestRuleNamesOfLinksAreUnique names rules after interfaces whose names hold what
// a rule name refuses, or what the name itself uses to end an address.
//
// VALIDATES: every name is valid, at most 255 bytes, unique, and the same for the
// same peer at the next reload.
// PREVENTS: two peers that share a rule name, so the doctor finds the rule of one
// and reports nothing about the other.
func TestRuleNamesOfLinksAreUnique(t *testing.T) {
	seen := map[string]string{}
	for _, addr := range []string{
		"fe80::1%eth0.1", "fe80::1%eth0-1", "fe80::1%eth0_1", "fe80::1%eth0_2e1", "fe80::1%eth0+1",
		"fe80::1%2", "fe80::1:2%eth0", "fe80::1%-", "fe80::1%caf\u00e9", "fe80::1%++++++++++++++",
		"fe80:1111:2222:3333:4444:5555:6666:7777%+++++++++++++++",
	} {
		p := floorPeer(addr, 255)
		terms := linkTerms(t, []Peer{p}, nil) // it checks each name
		if len(terms) != 1 {
			t.Fatalf("%s has %d rules, want 1", addr, len(terms))
		}
		if earlier, taken := seen[terms[0].name]; taken {
			t.Errorf("%s and %s share the rule name %q", earlier, addr, terms[0].name)
		}
		seen[terms[0].name] = addr
		if again := linkTerms(t, []Peer{p}, nil); again[0] != terms[0] {
			t.Errorf("the rule of %s changed from %+v to %+v", addr, terms[0], again[0])
		}
	}
}
