// Design: docs/architecture/bgp/interface-event-reactions.md -- receiving-interface link-local scope
// RFC: standards/rfc/short/rfc2545.md -- Section 3 common-subnet link-local condition
// RFC: standards/rfc/short/draft-ietf-idr-linklocal-capability.md -- Section 4 same-interface relay scope
// Related: link_scope.go -- linkScope.sharesReceivingSegment, sameLinkLayerSegment
// Related: forward_next_hop.go -- applyEgressNextHopScope, egressNextHopRelayedLinkLocalDifferentSegment

package reactor

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/family"
)

// TestLinkScopeSharesReceivingSegment checks the receiving-interface segment
// predicate directly on linkScope: both advertiser and destination must sit in
// ONE non-link-local connected prefix.
//
// VALIDATES: AC-3 — peerOnLink alone is not enough when the speaker has more
// than one connected subnet; fe80::/64 never proves two peers share a segment.
func TestLinkScopeSharesReceivingSegment(t *testing.T) {
	twoSubnets := []netip.Prefix{
		netip.MustParsePrefix("2001:db8:1::/64"),
		netip.MustParsePrefix("2001:db8:2::/64"),
		netip.MustParsePrefix("fe80::/64"),
	}
	advertiser := netip.MustParseAddr("2001:db8:1::1")

	sameSubnet := newLinkScopeWith(twoSubnets, neighborView{}, netip.MustParseAddr("2001:db8:1::3"))
	otherSubnet := newLinkScopeWith(twoSubnets, neighborView{}, netip.MustParseAddr("2001:db8:2::2"))
	offLink := newLinkScopeWith(twoSubnets, neighborView{}, netip.MustParseAddr("2001:db8:ff::9"))
	linkLocalPeer := newLinkScopeWith(twoSubnets, neighborView{}, netip.MustParseAddr("fe80::2%eth1"))

	require.True(t, sameSubnet.peerOnLink)
	require.True(t, otherSubnet.peerOnLink)
	require.False(t, offLink.peerOnLink)
	require.True(t, linkLocalPeer.peerOnLink)

	assert.True(t, sameSubnet.sharesReceivingSegment(advertiser),
		"destination on the advertiser's connected subnet shares the receiving segment")
	assert.False(t, otherSubnet.sharesReceivingSegment(advertiser),
		"destination on a different connected subnet must not pass sharesReceivingSegment")
	assert.False(t, offLink.sharesReceivingSegment(advertiser),
		"multihop destination must not pass sharesReceivingSegment")
	assert.False(t, linkLocalPeer.sharesReceivingSegment(netip.MustParseAddr("fe80::1")),
		"fe80::/64 must never serve as evidence that two peers share one interface")
	assert.False(t, (*linkScope)(nil).sharesReceivingSegment(advertiser),
		"nil linkScope proves no shared subnet")
}

// TestRelayedLinkLocalOnlyWithheldAcrossConnectedSubnets proves that a
// non-reflected internal peer (eBGP->iBGP or non-RR iBGP) AND an IPv6 external
// peer sitting on a DIFFERENT connected subnet of this speaker do NOT receive a
// relayed 16-octet Link-Local-only next hop received on another interface.
//
// VALIDATES: AC-3 / draft-ietf-idr-linklocal-capability Section 4 — a relayed
// Link-Local-only next hop is kept only for a peer sharing the receiving peer's
// connected subnet, and withheld (withdrawn) for a peer on another connected
// subnet even though destOnLink(dest) is true for both.
func TestRelayedLinkLocalOnlyWithheldAcrossConnectedSubnets(t *testing.T) {
	payload, withdrawal := llnhLinkLocalOnlyPayload(t)
	connected := []netip.Prefix{
		netip.MustParsePrefix("2001:db8:1::/64"),
		netip.MustParsePrefix("2001:db8:9::/64"),
	}

	for _, internal := range []bool{true, false} {
		kind := "external"
		if internal {
			kind = "internal"
		}
		t.Run(kind, func(t *testing.T) {
			sameSubnet := llnhExternalPeer(t, llnhOnSegmentAddr, connected, policychain.BuiltinNextHopUnchanged)
			otherSubnet := llnhExternalPeer(t, llnhOffSegmentAddr, connected, policychain.BuiltinNextHopUnchanged)
			if internal {
				for _, p := range []*Peer{sameSubnet, otherSubnet} {
					p.settings.PeerAS = 65000
					p.refreshForwardFacts()
					p.llScope.Store(newLinkScopeFrom(connected, p.settings.Address))
				}
			}
			// Both peers are directly attached to the speaker, on different interfaces.
			require.True(t, destOnLink(sameSubnet))
			require.True(t, destOnLink(otherSubnet))

			got := llnhForwardWritten(t, payload, llnhExternalSource, sameSubnet, otherSubnet)

			other, written := got[netip.MustParseAddr(llnhOffSegmentAddr)]
			require.True(t, written, "%s: destination on another connected subnet receives withdrawal", kind)
			assert.Nil(t, other.nextHop, "%s: unreachable Link-Local must not cross interfaces", kind)
			assert.Equal(t, withdrawal, other.unreach, "%s: route is withdrawn on the other subnet", kind)

			same, written := got[netip.MustParseAddr(llnhOnSegmentAddr)]
			require.True(t, written, "%s: destination on the receiving subnet receives the route", kind)
			assert.Equal(t, netip.MustParseAddr("fe80::1").AsSlice(), same.nextHop,
				"%s: destination sharing the receiving subnet keeps the relayed Link-Local", kind)
			assert.Nil(t, same.unreach)
		})
	}
}

// TestRelayedPairStrippedAcrossConnectedSubnets proves that a relayed 32-octet
// Global+Link-Local next hop received on one connected subnet is stripped to
// 16-octet Global-only for a destination on a different connected subnet, while
// a destination on the same connected subnet keeps the 32-octet pair.
//
// VALIDATES: AC-3 / RFC 2545 Section 3 — two connected subnets never satisfy
// the joint common-subnet condition; the Link-Local half is stripped to
// global-only (length 16) toward the peer on the other interface.
func TestRelayedPairStrippedAcrossConnectedSubnets(t *testing.T) {
	connected := []netip.Prefix{
		netip.MustParsePrefix("2001:db8:1::/64"),
		netip.MustParsePrefix("2001:db8:9::/64"),
	}
	sameSubnet := llnhExternalPeer(t, llnhOnSegmentAddr, connected, policychain.BuiltinNextHopUnchanged)
	otherSubnet := llnhExternalPeer(t, llnhOffSegmentAddr, connected, policychain.BuiltinNextHopUnchanged)
	for _, p := range []*Peer{sameSubnet, otherSubnet} {
		p.settings.PeerAS = 65000
		p.refreshForwardFacts()
		p.llScope.Store(newLinkScopeFrom(connected, p.settings.Address))
	}
	require.True(t, destOnLink(sameSubnet))
	require.True(t, destOnLink(otherSubnet))

	got := llnhForwardWritten(t, llnhReceivedPairPayload(), llnhExternalSource, sameSubnet, otherSubnet)

	global := netip.MustParseAddr(llnhAdvertiserAddr).As16()
	linkLocal := netip.MustParseAddr("fe80::9").As16()
	assert.Equal(t, append(global[:], linkLocal[:]...), got[netip.MustParseAddr(llnhOnSegmentAddr)].nextHop,
		"destination sharing the receiving subnet keeps the 32-octet Global+Link-Local pair")
	assert.Equal(t, global[:], got[netip.MustParseAddr(llnhOffSegmentAddr)].nextHop,
		"destination on another connected subnet receives the 16-octet Global alone")
	assert.Nil(t, got[netip.MustParseAddr(llnhOffSegmentAddr)].unreach,
		"stripping Link-Local to global-only keeps the route announced")
}

// TestRelayedLinkLocalGateAllowsExplicitMPRewrite ensures an explicit MP next-hop
// rewrite in mods (e.g., export policy or next-hop-self writing a Link-Local on
// the destination's own interface) is not misclassified as a relayed Link-Local
// from the receiving interface.
func TestRelayedLinkLocalGateAllowsExplicitMPRewrite(t *testing.T) {
	connected := []netip.Prefix{
		netip.MustParsePrefix("2001:db8:1::/64"),
		netip.MustParsePrefix("2001:db8:9::/64"),
	}
	otherSubnet := llnhExternalPeer(t, llnhOffSegmentAddr, connected, policychain.BuiltinNextHopUnchanged)
	otherSubnet.settings.PeerAS = 65000
	otherSubnet.refreshForwardFacts()
	otherSubnet.llScope.Store(newLinkScopeFrom(connected, otherSubnet.settings.Address))
	facts := otherSubnet.forwardFacts()

	advertiser := netip.MustParseAddr(llnhAdvertiserAddr)
	base := nextHopValue{
		mp:        netip.MustParseAddr("fe80::1"),
		mpFamily:  family.IPv6Unicast,
		mpIPv6:    true,
		mpWireLen: 16,
	}

	var emptyMods filterapi.ModAccumulator
	assert.Equal(t, withholdLinkLocalOnlyDifferentSegment,
		egressNextHopWithheld(otherSubnet, facts, &emptyMods, base, false, advertiser),
		"relayed Link-Local without an MP rewrite must be withheld across subnets")

	var rewrittenMods filterapi.ModAccumulator
	rewrittenMods.Op(uint8(attribute.AttrMPReachNLRI), filterapi.AttrModSet, netip.MustParseAddr("fe80::99").AsSlice())
	assert.Equal(t, withholdNone,
		egressNextHopWithheld(otherSubnet, facts, &rewrittenMods, base, false, advertiser),
		"explicit MP next-hop rewrite for the attached destination is not a relayed Link-Local")
}
