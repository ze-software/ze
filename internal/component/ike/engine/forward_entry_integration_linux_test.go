//go:build integration && linux

// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- the outbound forward entry and what it lets pass
// Related: child.go -- childOutboundForwardPolicy, the entry under test
// Related: ../dataplane/xfrm_linux.go -- xfrmPolicyFromParams, which gives the entry its optional template
// Related: forward_template_probe_integration_linux_test.go -- newForwardLab and forwardTemplateFate, the lab and what it reads
// Related: tunnel_hold_carry_integration_linux_test.go -- newHoldLab, which also sees whether a packet left in the clear
// Related: discard_between_tunnels_test.go -- the orders that a commit accepts
// RFC: standards/rfc/short/rfc4301.md -- Sections 4.4.1, 5.2 and 6.2

package engine

import (
	"testing"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/core/slogutil"
)

const (
	// The hub has forwardHubSide on its own side of each tunnel, and its spokes are spoke-a and
	// spoke-b.
	forwardHubSide = "10.0.0.0/8"
	forwardSpokeA  = "10.1.0.0/16"
	forwardSpokeB  = "10.2.0.0/16"
	forwardAnyNet  = "0.0.0.0/0"

	// forwardLANHost is a host of the hub's LAN, and forwardOfficeHost one of a head office.
	forwardLANHost    = "10.0.0.5"
	forwardOfficeHost = "10.9.0.5"

	// forwardOfficeRank is the policy-priority of the head office, behind both spokes.
	forwardOfficeRank = 3000
)

// wantFate sends one packet and requires its fate.
func (l *forwardTemplateLab) wantFate(t *testing.T, step, source, target string, sealed bool, want forwardTemplateFate) {
	t.Helper()
	got := l.fate(t, source, target, sealed)
	t.Logf("%s: %+v", step, got)
	if got != want {
		t.Errorf("%s: the packet moved %+v, want %+v", step, got, want)
	}
}

// TestPacketReachesATunnelThatRanksBeforeItsOwn proves, with packets on a real kernel, that
// what one tunnel brings for the network of another tunnel that is up goes into that one,
// whether its policy-priority is before or behind.
//
// Linux checks a forwarded packet in FWD before OUT. Behind, the packet meets the inbound
// entry of its own tunnel first. Before, it meets the forward entry of the other tunnel, which
// has to let a packet pass that came out of a tunnel.
//
// RFC 4301 Section 5.1, step 3a: "If there is a match, then process the packet as specified
// by the matching cache entry, i.e., BYPASS, DISCARD, or PROTECT using AH or ESP."
//
// Method: IPv4 in the lab of newHoldLab, whose tunnel is at 2000, with the other one at 3000
// and then at 1000. It reads the other tunnel's SA and the ingress of the host. IPv6 inside an
// IPv4 tunnel in the lab of newForwardTemplateLab6, with the other tunnel at 1000.
//
// MUTATION: no template on the forward entry (forwardEntryTemplates, dataplane) drops the
// packets at 1000 (XfrmInTmplMismatch) and carries the one at 3000.
//
//ze:guest-root
func TestPacketReachesATunnelThatRanksBeforeItsOwn(t *testing.T) {
	t.Run("IPv4", func(t *testing.T) {
		lab := newHoldLab(t, 0x7ec0)
		log := slogutil.DiscardLogger()
		for _, other := range []hubSpoke{
			{name: "behind, at 3000", outer: holdOtherOuter, local: forwardSpokeA, remote: forwardSpokeB, priority: 3000},
			{name: "before, at 1000", outer: holdOtherOuter, local: forwardSpokeA, remote: forwardSpokeB, priority: 1000},
		} {
			_, child := other.up(t, other.name, newInnerSelectorRegistry(), log)
			lab.want(t, other.name, child, holdWayOtherTunnel)
			removeChildSA(child, dataplane.Get(), log)
		}
	})
	t.Run("IPv6 inside IPv4", func(t *testing.T) {
		lab := newForwardTemplateLab6(t)
		lab.wantFate(t, "before, at 1000", forwardTemplateSource6, forwardTemplateHost6, true, forwardTemplateFate{carried: 1})
	})
}

// TestSpokeIsReachedBesideAHeadOffice proves, with packets on a real kernel, that the LAN of a
// hub and a head office that ranks behind the spokes both reach a spoke.
//
// Method: the first tunnel is the head office, from 10.0.0.0/8 to 0.0.0.0/0 at 3000, and the
// other one is spoke-b at 1000. The LAN host sends in the clear, and a host of the head office
// through its tunnel.
//
// The packet of the LAN passed before the forward entry had a template too. It guards against
// another repair, one late rank for every forward entry: the inbound entry of the head office
// names that packet as well, and would drop it.
//
// MUTATION: no template on the forward entry drops the packet of the head office. A rank of
// the forward entry behind 3000 drops the one of the LAN.
//
//ze:guest-root
func TestSpokeIsReachedBesideAHeadOffice(t *testing.T) {
	spoke := hubSpoke{name: "spoke-b", outer: holdOtherOuter, local: forwardHubSide, remote: forwardSpokeB, priority: 1000}
	lab := newForwardLab(t, func() *ChildSA { return forwardFirst(t, forwardHubSide, forwardAnyNet, forwardOfficeRank) }, &spoke, forwardLANHost)
	intoSpoke := forwardTemplateFate{carried: 1}
	lab.wantFate(t, "a host of the LAN", forwardLANHost, icmpForwardHost, false, intoSpoke)
	lab.wantFate(t, "a host of the head office", forwardOfficeHost, icmpForwardHost, true, intoSpoke)
}

// TestForwardEntryLetsNoForgedPacketIn proves, with packets on a real kernel, what the forward
// entry of a tunnel does not let pass: a packet in the clear with a source that only another
// tunnel brings, a packet in that tunnel with a source that its SA does not name, and what an
// operator `discard` before both tunnels names.
//
// RFC 4301 Section 5.2: "Then match the packet against the inbound selectors identified by
// the SAD entry to verify that the received packet is appropriate for the SA via which it was
// received."
//
// Method: the lab of the probe, with the entry as Ze installs it. Each refused packet stands
// beside one that passes. The `discard` is installed in each of its two directions, which the
// kernel tries in OUT and in FWD, and its own counter has to rise.
//
// MUTATION: no checkable scope on the SA (childStateScope) passes the packet with a foreign
// source. The `discard` at 1500, between the two tunnels, lets both of its packets pass.
//
//ze:guest-root
func TestForwardEntryLetsNoForgedPacketIn(t *testing.T) {
	lab := newForwardTemplateLab(t)
	passes := forwardTemplateFate{carried: 1}
	lab.wantFate(t, "brought by the first tunnel, for the other one", sadSelInnerRemote, icmpForwardHost, true, passes)
	lab.wantFate(t, "in the clear, from the network of the first tunnel to the LAN", sadSelInnerRemote, forwardTemplateFarHost, false, forwardTemplateFate{template: 1})
	lab.wantFate(t, "inside the first tunnel, from a source that it does not name", forwardTemplateStray, icmpForwardHost, true, forwardTemplateFate{state: 1})

	log := slogutil.DiscardLogger()
	for _, tc := range []struct {
		name          string
		dir           ipsec.SPDDirection
		local, remote string
		counter       string
	}{
		{"a discard with direction out", ipsec.SPDDirOut, forwardSpokeA, forwardSpokeB, holdStatOutBlock},
		{"a discard with direction in", ipsec.SPDDirIn, forwardSpokeB, forwardSpokeA, "XfrmInPolBlock"},
	} {
		entries := map[string]ipsec.SPDPolicy{"spokes-apart": {
			Name: "spokes-apart", Action: dataplane.SPActionDiscard, Order: 900, Direction: tc.dir,
			LocalPrefix: mustCIDRNet(t, tc.local), LocalPort: ipsec.AnyPort(),
			RemotePrefix: mustCIDRNet(t, tc.remote), RemotePort: ipsec.AnyPort(),
		}}
		if err := reconcileForTest(dataplane.Get(), nil, entries, log); err != nil {
			t.Fatalf("%s: install it: %v", tc.name, err)
		}
		before := sadSelStat(t, tc.counter)
		lab.wantFate(t, tc.name, sadSelInnerRemote, icmpForwardHost, true, forwardTemplateFate{})
		if sadSelStat(t, tc.counter) == before {
			t.Errorf("%s: %s did not rise: something else dropped the packet", tc.name, tc.counter)
		}
		removeSPDPolicies(dataplane.Get(), entries, log)
		lab.wantFate(t, tc.name+", taken out again", sadSelInnerRemote, icmpForwardHost, true, passes)
	}
}

// TestForwardEntryPassesAnICMPErrorThatFits proves, with packets on a real kernel, which ICMP
// error of one tunnel goes into another tunnel that names its addresses: one whose quoted
// packet fits the SA that brought it, with `icmp-error-check` on, and no other.
//
// RFC 4301 Section 6.2: "If the packet fails this check, the IPsec implementation MUST NOT
// forwarded the ICMP message to the destination."
//
// Method: a router 10.9.9.9, which the first tunnel does not name, answers a datagram of
// 10.2.0.2 with an error through that tunnel. The other tunnel is spoke-b at 1000, whose local
// side 10.0.0.0/8 has the router. One lab for each value of `icmp-error-check`.
//
// MUTATION: no template on the forward entry drops the error that fits (XfrmInTmplMismatch).
//
//ze:guest-root
func TestForwardEntryPassesAnICMPErrorThatFits(t *testing.T) {
	passes, refused := forwardTemplateFate{carried: 1}, forwardTemplateFate{state: 1}
	for _, tc := range []struct {
		name  string
		check bool
		fits  forwardTemplateFate
	}{
		{"icmp-error-check true", true, passes},
		{"icmp-error-check false", false, refused},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spoke := hubSpoke{name: "spoke-b", outer: holdOtherOuter, local: forwardHubSide, remote: forwardSpokeB, priority: 1000}
			lab := newForwardLab(t, func() *ChildSA { return icmpForwardChild(t, 0, tc.check) }, &spoke)
			for _, row := range []struct {
				name, quoted string
				id           uint16
				want         forwardTemplateFate
			}{
				{"the quoted packet fits the SA", sadSelInnerRemote, 0x7f81, tc.fits},
				{"the quoted packet does not fit", icmpForwardUnmatched, 0x7f82, refused},
			} {
				got := lab.fateOf(t, func() { lab.sender.sendEncap(t, icmpForwardPacket(row.quoted, row.id)) })
				t.Logf("%s: %+v", row.name, got)
				if got != row.want {
					t.Errorf("%s: the error moved %+v, want %+v", row.name, got, row.want)
				}
			}
		})
	}
}

// TestHeadOfficeSendsWithTheSourceOfASpoke shows, with packets on a real kernel, what the
// template of the forward entry lets in, and the numbers that stop it.
//
// RFC 4301 Section 4.4.1: "If the SPD is not decorrelated, caching is not allowed and an
// ordered search of SPD MUST be performed to verify that inbound traffic arriving on an SA is
// consistent with the access control policy expressed in the SPD." A head office with the
// remote side 10.0.0.0/8 sends to spoke-b with a source of spoke-a. In the order of the
// operator the entry of spoke-a names that source first. With spoke-b before spoke-a the
// forward entry of spoke-b answers earlier still, and the packet passes: Ze departs from the
// sentence there. With one number for both the packet is dropped.
//
// Method: the first tunnel is the head office, from 0.0.0.0/0 to 10.0.0.0/8 at 3000. spoke-a is
// up at 2000, and spoke-b at 1000 and then at 2000.
//
// MUTATION: no template on the forward entry drops the packet in the first step too.
//
//ze:guest-root
func TestHeadOfficeSendsWithTheSourceOfASpoke(t *testing.T) {
	spoke := hubSpoke{name: "spoke-b", outer: holdOtherOuter, local: forwardHubSide, remote: forwardSpokeB, priority: 1000}
	lab := newForwardLab(t, func() *ChildSA { return forwardFirst(t, forwardAnyNet, forwardHubSide, forwardOfficeRank) }, &spoke)
	forwardOther(t, &hubSpoke{name: "spoke-a", outer: "192.0.2.4", local: forwardHubSide, remote: forwardSpokeA, priority: 2000})
	lab.wantFate(t, "spoke-b before spoke-a", sadSelInnerRemote, icmpForwardHost, true, forwardTemplateFate{carried: 1})

	removeChildSA(lab.other, dataplane.Get(), slogutil.DiscardLogger())
	spoke.priority = 2000
	lab.other = forwardOther(t, &spoke)
	lab.wantFate(t, "both spokes at one number", sadSelInnerRemote, icmpForwardHost, true, forwardTemplateFate{template: 1})
}
