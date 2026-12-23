// Design: docs/architecture/bgp/egress-attribute-rules.md -- non-transitive extended communities at the AS boundary
// RFC: standards/rfc/short/rfc4360.md, standards/rfc/short/rfc5701.md, standards/rfc/short/rfc7947.md
// Related: session_non_transitive.go -- communityBoundary, the filter these tests drive
// Related: session_egress_normalize.go -- normalizeTransmittedUpdateAt, the walk that calls it
// Related: rfc8097_origin_validation_state_test.go -- the session writer helpers shared here

package reactor

import (
	"bytes"
	"context"
	"net/netip"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

var (
	// ntRouteTarget is target:65000:9, transitive.
	ntRouteTarget = []byte{0x00, 0x02, 0xfd, 0xe8, 0, 0, 0, 9}
	// ntExperimental has the IANA authority bit set and the T bit clear, so it
	// is transitive: a filter that tested the whole high nibble would drop it.
	ntExperimental = []byte{0x80, 0x06, 0, 0, 0, 0, 0, 1}
	// ntLinkBandwidth is a non-transitive two-octet AS community.
	ntLinkBandwidth = []byte{0x40, 0x04, 0xfd, 0xe8, 0x49, 0x98, 0x96, 0x80}
	// ntInterfaceSet is a non-transitive FlowSpec interface-set.
	ntInterfaceSet = []byte{0x47, 0x02, 0xca, 0xfe, 0xee, 0x01, 0x40, 0x01}
	// ntOpaque shares its type octet with the origin validation state.
	ntOpaque = []byte{0x43, 0x01, 0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0x01}
	// ntValidation is the origin validation state "invalid", Reserved dirty.
	ntValidation = []byte{0x43, 0x00, 0x11, 0x22, 0x33, 0x44, 0x55, 2}
	// ntValidationSent is ntValidation as RFC 8097 has it sent.
	ntValidationSent = []byte{0x43, 0x00, 0, 0, 0, 0, 0, 2}

	ntIPv6Transitive    = append([]byte{0x00, 0x02}, bytes.Repeat([]byte{0x20}, 18)...)
	ntIPv6NonTransitive = append([]byte{0x40, 0x02}, bytes.Repeat([]byte{0x21}, 18)...)
)

// ntAttrs builds the EXTENDED_COMMUNITIES and IPV6_EXTENDED_COMMUNITIES
// attributes of the given communities. A nil list omits its attribute.
func ntAttrs(communities, ipv6 [][]byte) []byte {
	var attrs []byte
	if communities != nil {
		attrs = append(attrs, makeAttr(0xC0, byte(attribute.AttrExtCommunity), bytes.Join(communities, nil))...)
	}
	if ipv6 != nil {
		attrs = append(attrs, makeAttr(0xC0, byte(attribute.AttrIPv6ExtCommunity), bytes.Join(ipv6, nil))...)
	}
	return attrs
}

// ntBody is an UPDATE for egressNLRI with the communities before a MED, so a
// removal that moved the rest of the body wrongly is seen.
func ntBody(communities, ipv6 [][]byte) []byte {
	return buildRFC8097EgressUpdateBody(ntAttrs(communities, ipv6), makeAttr(0x80, byte(attribute.AttrMED), []byte{0, 0, 0, 7}))
}

func ntSettings(remoteAS uint32) *PeerSettings {
	return NewPeerSettings(netip.MustParseAddr("192.0.2.10"), 65000, remoteAS, 0x01020301)
}

// ntPeers says how one received route reaches its destination.
type ntPeers struct {
	fast                            bool
	sourceClient, destinationClient bool
	sendValidation                  bool
	// policy and policyIPv6, when set, are what the destination's export policy
	// adds to attribute 16 and to attribute 25.
	policy, policyIPv6 [][]byte
	// destinationAS is the destination's AS, 65003 when zero. When set, it MUST
	// be the local AS, 65000, which makes the destination an internal peer.
	destinationAS uint32
}

// ntForward sends a route received from an external peer, of AS 65001, to the
// destination peers names, through the general or the route-server rail to the
// socket, and answers the values of attributes 16 and 25 it left with. An absent
// attribute is nil.
func ntForward(t *testing.T, peers ntPeers, communities, ipv6 [][]byte) (got, gotIPv6 []byte) {
	t.Helper()
	f := newAIGPReplayFixture(t, nil)
	f.source.settings.RSClient = peers.sourceClient
	f.source.refreshForwardFacts()
	f.destination.settings.PeerAS = 65003
	if peers.destinationAS != 0 {
		f.destination.settings.PeerAS = peers.destinationAS
		// The fixture negotiated this session as an external one, and the filter
		// reads the negotiated identity (sessionIsEBGPFrom), not the settings.
		negotiateForwardTestFamilies(f.destination, family.IPv4Unicast)
		require.False(t, f.destination.session.sessionIsEBGP(), "destinationAS must make the destination an internal peer")
	}
	f.destination.settings.RSClient = peers.destinationClient
	f.destination.settings.SendOriginValidationState = peers.sendValidation
	f.destination.settings.ExportPolicy = setExportNextHopUnchanged(f.destination.settings.ExportPolicy)
	f.destination.refreshForwardFacts()

	attrs := makeAttr(0x40, byte(attribute.AttrOrigin), []byte{0})
	attrs = append(attrs, makeAttr(0x40, byte(attribute.AttrASPath), asSequence4(65001, 65002))...)
	attrs = append(attrs, makeAttr(0x40, byte(attribute.AttrNextHop), []byte{192, 0, 2, 254})...)
	if len(peers.policy)+len(peers.policyIPv6) > 0 {
		judged := buildUpdatePayload(append(bytes.Clone(attrs), ntAttrs(append(slices.Clone(communities), peers.policy...), append(slices.Clone(ipv6), peers.policyIPv6...))...), a2InlinePrefix)
		exportLibraryAnswer(t, f.r, func(string) rpc.FilterUpdateOutput {
			return rpc.FilterUpdateOutput{Action: rpc.FilterModify, Raw: judged}
		}, f.destination)
	}

	id := f.receive(t, buildUpdatePayload(append(bytes.Clone(attrs), ntAttrs(communities, ipv6)...), a2InlinePrefix))
	if peers.fast {
		update, ok := f.r.recentUpdates.Get(id)
		require.True(t, ok)
		skipped, sent := reactorForwardRS(f.r, update, id, f.source.Settings().Address, f.source)
		require.Empty(t, skipped)
		require.Equal(t, 1, sent)
		f.source.session.flushFwdDirty()
	} else {
		f.forward(t, id)
	}
	forwardSocketBarrier(t, f.r)

	bodies := aigpSocketBodies(t, f.conn)
	require.Len(t, bodies, 1)
	sections, err := wire.ParseUpdateSections(bodies[0])
	require.NoError(t, err)
	require.Equal(t, a2InlinePrefix, sections.NLRI(bodies[0]))
	if _, _, value, found := attribute.AttrFind(sections.Attrs(bodies[0]), attribute.AttrExtCommunity); found {
		got = value
	}
	if _, _, value, found := attribute.AttrFind(sections.Attrs(bodies[0]), attribute.AttrIPv6ExtCommunity); found {
		gotIPv6 = value
	}
	return got, gotIPv6
}

// ntValue is the attribute value of communities, nil for none: an attribute
// left empty is omitted.
func ntValue(communities [][]byte) []byte {
	if communities == nil {
		return nil
	}
	return bytes.Join(communities, nil)
}

// VALIDATES: with send-origin-validation-state false, a raw injection to an
// external peer, and a route received from an external peer and sent to another
// one on the general and on the route-server forwarding rail, neither peer a
// route-server client, leave with no community whose T bit is set, in attribute
// 16 or attribute 25, with every transitive one in its order, and with an
// attribute only while a community is left in it.
// PREVENTS: a non-transitive community leaving the AS on those rails, and a
// transitive one of an IANA-reserved type being removed.
//
// RFC requirement: RFC4360-6-2 positive -- with send-origin-validation-state false, a raw injection to an external peer, and a route received from an external peer and forwarded to another external peer on the general and on the route-server rail, neither peer a route-server client, leave without the non-transitive communities 0x40/0x04, 0x47/0x02, 0x43/0x01 and 0x43/0x00 they held, and without EXTENDED_COMMUNITIES when no other community is left.
// RFC requirement: RFC5701-2-4 positive -- on a raw injection to an external peer, and on a route received from an external peer and forwarded to another external peer on the general and on the route-server rail, neither peer a route-server client, a 20-octet community of type 0x40 is removed and one of type 0x00 is sent.
func TestNonTransitiveCommunitiesDoNotReachExternalPeer(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		communities, ipv6     [][]byte
		wantCommunities, want [][]byte
	}{
		{
			name:            "several types among transitive ones",
			communities:     [][]byte{ntLinkBandwidth, ntRouteTarget, ntInterfaceSet, ntOpaque, ntExperimental, ntValidation},
			wantCommunities: [][]byte{ntRouteTarget, ntExperimental},
		},
		{
			name:        "attribute 16 left empty is omitted",
			communities: [][]byte{ntLinkBandwidth, ntInterfaceSet},
		},
		{
			name: "attribute 25 mixed",
			ipv6: [][]byte{ntIPv6NonTransitive, ntIPv6Transitive, ntIPv6NonTransitive},
			want: [][]byte{ntIPv6Transitive},
		},
		{
			name: "attribute 25 left empty is omitted",
			ipv6: [][]byte{ntIPv6NonTransitive},
		},
		{
			name:            "both attributes",
			communities:     [][]byte{ntRouteTarget, ntLinkBandwidth},
			ipv6:            [][]byte{ntIPv6NonTransitive, ntIPv6Transitive},
			wantCommunities: [][]byte{ntRouteTarget},
			want:            [][]byte{ntIPv6Transitive},
		},
	} {
		t.Run(tc.name+"/raw", func(t *testing.T) {
			sent, event := writeRFC8097OnRail(t, ntSettings(65001), "raw", ntBody(tc.communities, tc.ipv6))
			require.Equal(t, ntBody(tc.wantCommunities, tc.want), sent)
			require.Equal(t, sent, event, "the sent event must hold the transmitted bytes")
		})
		for name, fast := range map[string]bool{"forwarded": false, "route server": true} {
			t.Run(tc.name+"/"+name, func(t *testing.T) {
				got, gotIPv6 := ntForward(t, ntPeers{fast: fast}, tc.communities, tc.ipv6)
				require.Equal(t, ntValue(tc.wantCommunities), got)
				require.Equal(t, ntValue(tc.want), gotIPv6)
			})
		}
	}
}

// VALIDATES: an internal peer receives every community the test sends, in its
// order, on the four session writers of egressRails, and on a route received
// from an external peer and forwarded on the general and on the route-server
// rail. Only the four session writers are given the origin validation state,
// 0x43/0x00, and they send it with its Reserved octets cleared. The forwarded
// route carries none, because Ze by default drops it when an external peer
// sends it.
// PREVENTS: removing a non-transitive community inside the AS, where it is
// meant to travel.
//
// RFC requirement: RFC4360-6-2 negative -- a raw injection, a parsed send, a filter override and a body written with no owner, each to an internal peer, and a route received from an external peer and forwarded to an internal peer on the general and on the route-server rail, cross no AS boundary and keep the non-transitive communities 0x40/0x04, 0x47/0x02 and 0x43/0x01; the four session writers, the only cases given 0x43/0x00, keep it too, with its Reserved octets cleared.
// RFC requirement: RFC5701-2-4 negative -- on the same four session writers to an internal peer, and on a route received from an external peer and forwarded to an internal peer on the general and on the route-server rail, a 20-octet community of type 0x40 is kept beside one of type 0x00.
func TestNonTransitiveCommunitiesReachInternalPeer(t *testing.T) {
	communities := [][]byte{ntLinkBandwidth, ntRouteTarget, ntInterfaceSet, ntOpaque}
	written := append(slices.Clone(communities), ntValidation)
	wantWritten := append(slices.Clone(communities), ntValidationSent)
	ipv6 := [][]byte{ntIPv6NonTransitive, ntIPv6Transitive}
	for _, rail := range egressRails {
		t.Run(rail, func(t *testing.T) {
			sent, _ := writeRFC8097OnRail(t, ntSettings(65000), rail, ntBody(written, ipv6))
			require.Equal(t, ntBody(wantWritten, ipv6), sent)
		})
	}
	for name, fast := range map[string]bool{"forwarded": false, "route server": true} {
		t.Run(name, func(t *testing.T) {
			got, gotIPv6 := ntForward(t, ntPeers{fast: fast, destinationAS: 65000}, communities, ipv6)
			require.Equal(t, ntValue(communities), got)
			require.Equal(t, ntValue(ipv6), gotIPv6)
		})
	}
}

// VALIDATES: on a raw injection and on a received route,
// send-origin-validation-state lets 0x43/0x00 reach an external peer and no
// other non-transitive community, not even one of the same type octet.
// PREVENTS: the opt-in for one community opening the boundary for all.
func TestOriginValidationOptInKeepsOnlyThatCommunity(t *testing.T) {
	communities := [][]byte{ntOpaque, ntValidation, ntLinkBandwidth, ntRouteTarget}
	want := [][]byte{ntValidationSent, ntRouteTarget}
	t.Run("raw", func(t *testing.T) {
		settings := ntSettings(65001)
		settings.SendOriginValidationState = true
		sent, _ := writeRFC8097OnRail(t, settings, "raw", ntBody(communities, [][]byte{ntIPv6NonTransitive}))
		require.Equal(t, ntBody(want, nil), sent)
	})
	for name, fast := range map[string]bool{"forwarded": false, "route server": true} {
		t.Run(name, func(t *testing.T) {
			got, gotIPv6 := ntForward(t, ntPeers{fast: fast, sendValidation: true}, communities, [][]byte{ntIPv6NonTransitive})
			require.Equal(t, ntValue(want), got)
			require.Nil(t, gotIPv6)
		})
	}
}

// VALIDATES: an attribute whose length is not a multiple of its entry length is
// sent as it is, and so is an empty one.
// PREVENTS: the filter reading entries across a malformed value, or taking
// attribute 25 in 8-octet steps.
func TestNonTransitiveFilterLeavesMalformedValues(t *testing.T) {
	for name, attr := range map[string][]byte{
		"attribute 16 of 12 octets": makeAttr(0xC0, byte(attribute.AttrExtCommunity), append(bytes.Clone(ntLinkBandwidth), 0x40, 0x04, 0, 0)),
		"attribute 16 empty":        makeAttr(0xC0, byte(attribute.AttrExtCommunity), nil),
		"attribute 25 of 24 octets": makeAttr(0xC0, byte(attribute.AttrIPv6ExtCommunity), append(bytes.Clone(ntIPv6NonTransitive), 0x40, 0x02, 0, 0)),
		"attribute 25 empty":        makeAttr(0xC0, byte(attribute.AttrIPv6ExtCommunity), nil),
	} {
		t.Run(name, func(t *testing.T) {
			in := buildRFC8097EgressUpdateBody(attr)
			body := bytes.Clone(in)
			n := normalizeTransmittedUpdateAt(body, nil, communityBoundary{external: true})
			require.Equal(t, in, body[:n])
		})
	}
}

// VALIDATES: a non-transitive community the destination's export policy adds to
// a received route is sent to the external peer; one the route already carried
// is removed from the same UPDATE, in attribute 16 and in attribute 25.
// PREVENTS: the RFC 4360 default overruling the operator's own policy, that
// policy opening the boundary for what the route brought, and attribute 25
// being compared with the received attribute 16.
func TestExportPolicyAddedNonTransitiveCommunityIsSent(t *testing.T) {
	// Differs from ntIPv6NonTransitive, which the route brings, in its value.
	added := append([]byte{0x40, 0x02}, bytes.Repeat([]byte{0x22}, 18)...)
	got, gotIPv6 := ntForward(t, ntPeers{policy: [][]byte{ntLinkBandwidth}, policyIPv6: [][]byte{added}},
		[][]byte{ntRouteTarget, ntOpaque}, [][]byte{ntIPv6NonTransitive, ntIPv6Transitive})
	require.Equal(t, ntValue([][]byte{ntRouteTarget, ntLinkBandwidth}), got)
	require.Equal(t, ntValue([][]byte{ntIPv6Transitive, added}), gotIPv6)
}

// VALIDATES: the origin validation state follows its own setting and no
// exemption. An external peer without send-origin-validation-state receives
// 0x43/0x01 and not 0x43/0x00 when Ze originates the route, when export policy
// adds both, and between two route-server clients.
// PREVENTS: an exemption from RFC 4360 Section 6 carrying the origin validation
// state across the AS boundary, against the RFC 8097 Section 2 default.
func TestOriginValidationStateFollowsNoExemption(t *testing.T) {
	want := [][]byte{ntRouteTarget, ntOpaque}

	t.Run("originated", func(t *testing.T) {
		input := ntBody([][]byte{ntRouteTarget}, nil)
		judged := ntBody([][]byte{ntRouteTarget, ntValidation, ntOpaque}, nil)
		s, conn, _ := setupRFC8097EgressSession(t, ntSettings(65001))
		s.egressRouteFilter = func([]byte) (bool, []byte, [][]byte) { return false, judged, nil }
		sections, err := wire.ParseUpdateSections(input)
		require.NoError(t, err)
		require.NoError(t, s.SendUpdate(&message.Update{PathAttributes: sections.Attrs(input), NLRI: sections.NLRI(input)}))
		require.Equal(t, ntBody(want, nil), conn.written()[message.HeaderLen:])
	})
	t.Run("added by export policy", func(t *testing.T) {
		got, _ := ntForward(t, ntPeers{policy: [][]byte{ntValidation, ntOpaque}}, [][]byte{ntRouteTarget}, nil)
		require.Equal(t, ntValue(want), got)
	})
	t.Run("between route-server clients", func(t *testing.T) {
		got, _ := ntForward(t, ntPeers{sourceClient: true, destinationClient: true}, [][]byte{ntRouteTarget, ntValidation, ntOpaque}, nil)
		require.Equal(t, ntValue(want), got)
	})
}

// VALIDATES: the candidate of a transactional replay is judged against its own
// export input: what policy added stays, what the route carried goes.
// PREVENTS: a route refresh losing the community export policy adds, or sending
// the one the first advertisement removed.
func TestReplayCandidateIsJudgedAgainstItsInput(t *testing.T) {
	input := ntBody([][]byte{ntRouteTarget, ntOpaque}, nil)
	sections, err := wire.ParseUpdateSections(input)
	require.NoError(t, err)
	candidate := ntBody([][]byte{ntRouteTarget, ntOpaque, ntLinkBandwidth}, nil)

	s, _, _ := setupRFC8097EgressSession(t, ntSettings(65001))
	got := s.settleReplayBoundary(bytes.Clone(candidate), nil,
		prePolicyWrite{rail: wireu.PrePolicyRailAnnounce, attributes: sections.Attrs(input)})
	require.Equal(t, ntBody([][]byte{ntRouteTarget, ntLinkBandwidth}, nil), got)

	unrecorded := s.settleReplayBoundary(bytes.Clone(candidate), nil, prePolicyWrite{})
	require.Equal(t, ntBody([][]byte{ntRouteTarget}, nil), unrecorded, "no recorded input must exempt nothing")

	internal, _, _ := setupRFC8097EgressSession(t, ntSettings(65000))
	require.Equal(t, candidate, internal.settleReplayBoundary(bytes.Clone(candidate), nil, prePolicyWrite{}))
}

// VALIDATES: the candidate of a transactional replay is normalized with the
// send context of the peer, so an ADD-PATH labeled withdrawal beside its
// announcement leaves with the Compatibility field set.
// PREVENTS: settleReplayBoundary framing that withdrawal without its path
// identifier and leaving the field as it was.
func TestReplayCandidateUsesTheSendContext(t *testing.T) {
	labeled := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIMPLSLabel}
	// AFI 1, SAFI 4, then path identifier 1, 48 bits, the field, 10.0.0/24.
	withdrawal := func(field byte) []byte {
		return makeAttr(0x80, byte(attribute.AttrMPUnreachNLRI), []byte{0, 1, 4, 0, 0, 0, 1, 48, field, 0, 0, 10, 0, 0})
	}
	s, _, _ := setupRFC8097EgressSession(t, ntSettings(65001))
	peer := NewPeer(s.settings)
	peer.sendCtx.Store(bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{labeled: true}))
	s.doctorPeer = peer
	got := s.settleReplayBoundary(buildRFC8097EgressUpdateBody(withdrawal(0)), nil, prePolicyWrite{})
	require.Equal(t, buildRFC8097EgressUpdateBody(withdrawal(0x80)), got)
}

// VALIDATES: a non-transitive community on a route Ze originates, configured or
// not, is sent to the external peer, and a later replay of the held route keeps
// it. A replay of a held route that came from a peer removes it, unless it is a
// drain replay, which restates what already passed this boundary.
// PREVENTS: an API or static route losing the communities the operator gave it,
// at the first send or at a route refresh, and a received route keeping them.
func TestOriginatedRouteKeepsItsNonTransitiveCommunity(t *testing.T) {
	body := ntBody([][]byte{ntRouteTarget, ntLinkBandwidth}, nil)
	sections, err := wire.ParseUpdateSections(body)
	require.NoError(t, err)
	stripped := ntBody([][]byte{ntRouteTarget}, nil)

	// rfc8097RailRelay is no relay: it writes a body with no owner
	// (Session.sendRawUpdateBody), which the boundary reads as originated.
	for name, rail := range map[string]string{"parsed": "parsed", "override": "override", "body with no owner": rfc8097RailRelay} {
		t.Run(name, func(t *testing.T) {
			sent, event := writeRFC8097OnRail(t, ntSettings(65001), rail, body)
			require.Equal(t, body, sent)
			require.Equal(t, sent, event)
		})
	}

	for _, tc := range []struct {
		name       string
		configured bool
		source     *Peer
		wantReplay []byte
	}{
		{name: "configured", configured: true, wantReplay: body},
		{name: "API", wantReplay: body},
		{name: "received", source: NewPeer(ntSettings(65002)), wantReplay: stripped},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, conn, _ := setupRFC8097EgressSession(t, ntSettings(65001))
			owner := fwdItem{session: s, originated: true, configStatic: tc.configured}
			update := &message.Update{PathAttributes: sections.Attrs(body), NLRI: sections.NLRI(body)}
			require.NoError(t, s.sendUpdateCounted(context.Background(), update, nil, bgptypes.ReplayNone, &owner, (*Session).writeUpdate))
			require.Equal(t, body, conn.written()[message.HeaderLen:])

			// The writer's view of a replay of that held route.
			const receipt = 7
			require.Len(t, s.adjOut.routes, 1)
			for _, entry := range s.adjOut.routes {
				entry.revision = receipt
				entry.owner.source = tc.source
			}
			require.NoError(t, s.acquireWriteContext(context.Background(), fwdWriteDeadline()))
			defer s.releaseWrites()
			s.sentForward = &fwdItem{session: s, originated: true, authority: adjOutExpected, expectedMessage: receipt}
			defer func() { s.sentForward = nil }()
			ownership, err := s.beginAdjOut(false)
			require.NoError(t, err)
			defer ownership.release()
			replay := bytes.Clone(body)
			n := normalizeTransmittedUpdateAt(replay, ownership.encoding, s.communityBoundaryHeld(ownership, false))
			require.Equal(t, tc.wantReplay, replay[:n])

			s.sentMeta = map[string]any{metaKeyReplay: bgptypes.ReplayDrain.MetaValue()}
			defer func() { s.sentMeta = nil }()
			drained := bytes.Clone(body)
			n = normalizeTransmittedUpdateAt(drained, ownership.encoding, s.communityBoundaryHeld(ownership, false))
			require.Equal(t, body, drained[:n])
		})
	}
}

// VALIDATES: through the forwarding rails to the socket, a non-transitive
// community survives only from one route-server client to another. A client's
// route sent to an ordinary external peer loses it, and so does an ordinary
// peer's route sent to a client. An export policy's own addition is sent.
// PREVENTS: a route server removing what RFC 7947 Section 2.2.4 has it leave
// alone, and the exception spreading to a session that is not a client's.
//
// RFC requirement: RFC7947-2.2.4-1 positive -- a route received from one route-server client and sent to another, on the general and on the route-server forwarding rail, leaves with the communities 0x00/0x02 and non-transitive 0x40/0x04 of attribute 16, and the 20-octet communities of types 0x40 and 0x00 of attribute 25, unchanged and in the order received.
// RFC requirement: RFC7947-2.2.4-1 negative -- the same route sent from a route-server client to an external peer that is not one, on the general and on the route-server forwarding rail, and sent from an ordinary external peer to a route-server client, on the general rail, leaves without the 0x40/0x04 community of attribute 16 and the type 0x40 community of attribute 25, and with the transitive ones.
func TestNonTransitiveCommunitiesAcrossRouteServer(t *testing.T) {
	received := [][]byte{ntRouteTarget, ntLinkBandwidth}
	receivedIPv6 := [][]byte{ntIPv6NonTransitive, ntIPv6Transitive}
	stripped := [][]byte{ntRouteTarget}
	strippedIPv6 := [][]byte{ntIPv6Transitive}

	for _, tc := range []struct {
		name                          string
		fast                          bool
		sourceClient, destinationClnt bool
		policy                        []byte
		want, wantIPv6                [][]byte
	}{
		{name: "client to client", sourceClient: true, destinationClnt: true, want: received, wantIPv6: receivedIPv6},
		{name: "client to client, fast path", fast: true, sourceClient: true, destinationClnt: true, want: received, wantIPv6: receivedIPv6},
		{name: "client to ordinary peer", sourceClient: true, want: stripped, wantIPv6: strippedIPv6},
		{name: "client to ordinary peer, fast path", fast: true, sourceClient: true, want: stripped, wantIPv6: strippedIPv6},
		{name: "ordinary peer to client", destinationClnt: true, want: stripped, wantIPv6: strippedIPv6},
		{name: "ordinary peers", want: stripped, wantIPv6: strippedIPv6},
		{name: "export policy addition", policy: ntInterfaceSet, want: [][]byte{ntRouteTarget, ntInterfaceSet}, wantIPv6: strippedIPv6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var policy [][]byte
			if tc.policy != nil {
				policy = [][]byte{tc.policy}
			}
			got, gotIPv6 := ntForward(t, ntPeers{fast: tc.fast, sourceClient: tc.sourceClient, destinationClient: tc.destinationClnt, policy: policy}, received, receivedIPv6)
			require.Equal(t, ntValue(tc.want), got)
			require.Equal(t, ntValue(tc.wantIPv6), gotIPv6)
		})
	}
}

// VALIDATES: a community policy added is found among thousands the route
// carried, and it alone is kept, with the output in the received order and in
// the reverse order.
// PREVENTS: the resumed search missing a received community and sending it.
func TestNonTransitiveFilterOnALongList(t *testing.T) {
	const routes = 8000
	received := make([]byte, 0, routes*extCommunityOctets)
	for i := range routes {
		received = append(received, 0x40, 0x04, 0, 0, 0, 0, byte(i>>8), byte(i))
	}
	reversed := make([]byte, 0, len(received))
	for off := len(received) - extCommunityOctets; off >= 0; off -= extCommunityOctets {
		reversed = append(reversed, received[off:off+extCommunityOctets]...)
	}
	boundary := communityBoundary{external: true, exempt: boundaryExemption{input: prePolicyWrite{
		rail: wireu.PrePolicyRailAnnounce, attributes: buildRFC8097ExtCommAttr(0xC0, true, received)}}}
	for name, list := range map[string][]byte{"in order": received, "reversed": reversed} {
		t.Run(name, func(t *testing.T) {
			value := append(bytes.Clone(list), ntInterfaceSet...)
			n := boundary.filter(nil, value, attribute.AttrExtCommunity, extCommunityOctets)
			require.Equal(t, ntInterfaceSet, value[:n])
		})
	}
}

// VALIDATES: the search for a received community starts after the last match.
// The list holds each community twice, in two halves, so a search that started
// at the beginning again would answer from the first half.
// PREVENTS: one full scan of the received list for each community sent, which
// is quadratic in a list a peer chooses the length of.
func TestNonTransitiveSearchResumesAfterTheLastMatch(t *testing.T) {
	const half = 100
	var received []byte
	for i := range 2 * half {
		received = append(received, 0x40, 0x04, 0, 0, 0, 0, 0, byte(i%half))
	}
	search := boundaryExemption{input: prePolicyWrite{rail: wireu.PrePolicyRailAnnounce,
		attributes: buildRFC8097ExtCommAttr(0xC0, true, received)}}.search(attribute.AttrExtCommunity)
	for off := 0; off < len(received); off += extCommunityOctets {
		require.False(t, search.keeps(received[off:off+extCommunityOctets]))
		require.Equal(t, off+extCommunityOctets, search.next)
	}
}

// VALIDATES: the filter allocates nothing, whether it removes or finds nothing.
// PREVENTS: a per-UPDATE cost on the forwarding hot path.
func TestNonTransitiveFilterAllocatesNothing(t *testing.T) {
	for name, in := range map[string][]byte{
		"nothing to remove": ntBody([][]byte{ntRouteTarget, ntExperimental}, [][]byte{ntIPv6Transitive}),
		"removal":           ntBody([][]byte{ntRouteTarget, ntLinkBandwidth}, [][]byte{ntIPv6NonTransitive}),
	} {
		t.Run(name, func(t *testing.T) {
			scratch := make([]byte, len(in))
			require.Zero(t, testing.AllocsPerRun(100, func() {
				copy(scratch, in)
				normalizeTransmittedUpdateAt(scratch, nil, communityBoundary{external: true})
			}))
		})
	}
}

// VALIDATES: with the boundary of a real write in progress, an UPDATE that
// carries no non-transitive community allocates nothing.
// PREVENTS: a per-UPDATE cost on the forwarding hot path that a filter called
// without a writer does not show.
func TestNonTransitiveFilterAllocatesNothingForAWriter(t *testing.T) {
	in := ntBody([][]byte{ntRouteTarget, ntExperimental}, [][]byte{ntIPv6Transitive})
	s, _, _ := setupRFC8097EgressSession(t, ntSettings(65001))
	require.NoError(t, s.acquireWriteContext(context.Background(), fwdWriteDeadline()))
	defer s.releaseWrites()
	source := NewPeer(ntSettings(65002))
	source.state.Store(int32(PeerStateEstablished))
	s.sentForward = &fwdItem{session: s, authority: adjOutForwarded, receivedPeer: source, receivedGeneration: source.forwardGeneration.Load()}
	defer func() { s.sentForward = nil }()
	ownership, err := s.beginAdjOut(false)
	require.NoError(t, err)
	defer ownership.release()
	scratch := make([]byte, len(in))
	require.Zero(t, testing.AllocsPerRun(100, func() {
		copy(scratch, in)
		normalizeTransmittedUpdateAt(scratch, ownership.encoding, s.communityBoundaryHeld(ownership, false))
	}))
}
