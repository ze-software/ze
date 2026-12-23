// Design: docs/architecture/bgp/egress-attribute-rules.md -- non-transitive extended communities at the AS boundary
// Design: docs/architecture/wire/attributes.md -- EXTENDED_COMMUNITIES and IPV6_EXTENDED_COMMUNITIES on send
// RFC: standards/rfc/short/rfc4360.md, standards/rfc/short/rfc5701.md, standards/rfc/short/rfc7947.md, standards/rfc/short/rfc8097.md
// Overview: session_write.go -- writeUpdateBodyWithOptions, the writer every UPDATE funnels through
// Related: session_egress_normalize.go -- normalizeTransmittedUpdateAt, the walk that calls communityBoundary.filter
// Related: session_origin_validation.go -- originValidationStateSendAllowedTo, the rule for 0x43/0x00 alone
// Related: sent_prepolicy.go -- prePolicyWrite, the export input the output is compared with
// Related: drain.go -- drainProvenance, which says whether Ze originates the route written

package reactor

import (
	"bytes"

	"github.com/ze-software/ze/internal/component/bgp/drainverdict"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/family"
)

const (
	// extCommunityNonTransitive is the T bit of an extended community's first
	// octet. It is the same bit in both attributes.
	//
	// RFC 4360 Section 2: "Value 1: The community is non-transitive across ASes"
	extCommunityNonTransitive = 0x40
	// ipv6ExtCommunityOctets is the RFC 5701 Section 2 wire length of one IPv6
	// Address Specific Extended Community.
	ipv6ExtCommunityOctets = 20
)

// communityBoundary decides which extended communities of one UPDATE leave on a
// session. The zero value is an internal session, which keeps every community.
//
// With writer set, the filter asks the write in progress what it exempts, and
// only once a non-transitive community is found, so an UPDATE that carries none
// pays one scan of its communities. With writer nil, exempt is the answer.
type communityBoundary struct {
	external             bool
	sendOriginValidation bool
	raw                  bool
	writer               *Session
	ownership            *adjOutWrite
	exempt               boundaryExemption
}

// boundaryExemption names the non-transitive communities that still cross an
// external boundary. every keeps them all. Otherwise a recorded input keeps the
// ones it does not hold, which are the ones export policy added.
type boundaryExemption struct {
	every bool
	input prePolicyWrite
}

// communityBoundaryHeld answers the boundary of the write in progress.
// Caller MUST hold writeMu and an open beginAdjOut section.
func (s *Session) communityBoundaryHeld(ownership *adjOutWrite, raw bool) communityBoundary {
	return communityBoundary{
		external:             s.sessionIsEBGPHeld(),
		sendOriginValidation: s.originValidationStateSendAllowedHeld(),
		raw:                  raw,
		writer:               s,
		ownership:            ownership,
	}
}

// extendedCommunityOctets answers the length of one community of attribute
// code, and zero for an attribute that carries no extended communities.
func extendedCommunityOctets(code attribute.AttributeCode) int {
	if code == attribute.AttrExtCommunity {
		return extCommunityOctets
	}
	if code == attribute.AttrIPv6ExtCommunity {
		return ipv6ExtCommunityOctets
	}
	return 0
}

// filter removes from value, in place and keeping the order of the others, the
// communities that must not cross this boundary, and returns the octets kept.
// value is the whole value of attribute code inside body, a multiple of octets
// long. It allocates nothing for a value with no non-transitive community.
//
// Ze has no confederation setting. A peer in another member AS of the same
// confederation is an external peer like any other, so the exception RFC 4360
// makes for a confederation boundary is not applied.
//
// RFC 4360 Section 6: "If a route has a non-transitivity extended community, then before
// advertising the route across the Autonomous System boundary the
// community SHOULD be removed from the route.  However, the community
// SHOULD NOT be removed when advertising the route across the BGP
// Confederation boundary."
//
// RFC 5701 Section 2: "The first high-order octet indicates whether a particular sub-type of
// this community is transitive across Autonomous Systems (ASes) (0x00),
// or not (0x40)."
//
// The RPKI origin validation state follows its own setting and no exemption.
//
// RFC 8097 Section 2: "Similarly, by default, an implementation SHOULD NOT send
// the community to EBGP peers."
func (b communityBoundary) filter(body, value []byte, code attribute.AttributeCode, octets int) int {
	eightOctet := code == attribute.AttrExtCommunity
	if !b.external {
		if eightOctet {
			// RFC 8097 Section 2: "The Reserved field MUST be set to 0
			// and ignored upon the receipt of this community."
			attribute.ZeroOriginValidationStateReservedBytes(value)
		}
		return len(value)
	}
	if !holdsNonTransitive(value, octets) {
		return len(value)
	}
	exempt := b.exempt
	if b.writer != nil {
		exempt = b.writer.boundaryExemptionHeld(b.ownership, body, b.raw)
	}
	search := exempt.search(code)
	kept := 0
	for off := 0; off+octets <= len(value); off += octets {
		community := value[off : off+octets]
		switch {
		case community[0]&extCommunityNonTransitive == 0:
		case eightOctet && isOriginValidationState(community):
			if !b.sendOriginValidation {
				continue
			}
			attribute.ZeroOriginValidationStateReservedBytes(community)
		case !search.keeps(community):
			continue
		}
		if kept != off {
			copy(value[kept:], community)
		}
		kept += octets
	}
	return kept
}

// isOriginValidationState reports whether an 8-octet community is the RFC 8097
// Origin Validation State.
func isOriginValidationState(community []byte) bool {
	if community[0] != attribute.ExtCommTypeNonTransOpaque {
		return false
	}
	return community[1] == attribute.ExtCommSubTypeOriginValidation
}

// holdsNonTransitive reports whether any community of value has the T bit set.
func holdsNonTransitive(value []byte, octets int) bool {
	for off := 0; off+octets <= len(value); off += octets {
		if value[off]&extCommunityNonTransitive != 0 {
			return true
		}
	}
	return false
}

// communitySearch applies one exemption to the communities of one attribute, in
// the order they are written.
type communitySearch struct {
	every    bool
	recorded bool
	received []byte
	// next is the offset in received after the last match. Export policy keeps
	// the received order, so the next community is normally found there and a
	// long list costs one pass instead of one pass for each community.
	next int
}

// search prepares the exemption for the communities of attribute code. A
// recorded input without the attribute held none of them.
func (e boundaryExemption) search(code attribute.AttributeCode) communitySearch {
	if e.every {
		return communitySearch{every: true}
	}
	// refuse-by-default: guards communityBoundary.filter -- with no input, nothing shows that policy added the community
	if e.input.rail == wireu.PrePolicyRailUnspecified {
		return communitySearch{}
	}
	_, _, received, found := attribute.AttrFind(e.input.attributes, code)
	if !found {
		return communitySearch{recorded: true}
	}
	return communitySearch{recorded: true, received: received}
}

// keeps reports whether a non-transitive community crosses the boundary. With
// an input recorded, a community the input does not hold was written by export
// policy, which is the operator's own choice for this peer. One the input
// already held is removed, because the output cannot say whether the policy
// wrote it as well.
func (c *communitySearch) keeps(community []byte) bool {
	if c.every {
		return true
	}
	// refuse-by-default: guards communityBoundary.filter -- a write that recorded no input keeps nothing
	if !c.recorded {
		return false
	}
	return !c.holds(community)
}

// holds reports whether the received list holds community. It reads the list
// from the last match to the end, then from the start to the last match.
func (c *communitySearch) holds(community []byte) bool {
	start := c.next
	if c.holdsWithin(community, start, len(c.received)) {
		return true
	}
	return c.holdsWithin(community, 0, start)
}

// holdsWithin looks for community between two offsets of the received list, and
// moves next past the match.
func (c *communitySearch) holdsWithin(community []byte, from, to int) bool {
	for off := from; off+len(community) <= to; off += len(community) {
		if bytes.Equal(c.received[off:off+len(community)], community) {
			c.next = off + len(community)
			return true
		}
	}
	return false
}

// boundaryExemptionHeld answers what the write in progress exempts.
//
// A raw injection exempts nothing. A route Ze originates keeps every community:
// the operator wrote them in the configuration, or a program announced them
// through the API, and Ze treats an API announcement as the operator's own. Ze
// does not check where that program got a community from. A route received from a
// peer keeps only what export policy added, unless a route server passes it
// between two of its clients.
// Caller MUST hold writeMu and an open beginAdjOut section.
func (s *Session) boundaryExemptionHeld(ownership *adjOutWrite, body []byte, raw bool) boundaryExemption {
	if raw {
		return boundaryExemption{}
	}
	item := s.sentForward
	if item != nil && item.boundaryJudged {
		return boundaryExemption{every: true}
	}
	if s.writesOriginatedRoute(ownership, item, body) {
		return boundaryExemption{every: true}
	}
	if item == nil {
		return boundaryExemption{input: s.prePolicy}
	}
	if s.restatesJudgedRoute(ownership, item, body) {
		return boundaryExemption{every: true}
	}
	if s.settings.RSClient {
		if betweenRouteServerClients(s.settings, announcedSource(ownership, item, body)) {
			return boundaryExemption{every: true}
		}
	}
	// The recorded input comes first. A peer-up replay runs export policy again
	// over the attributes sent before, so s.prePolicy then holds what that policy
	// added at the first send, and may lack what this boundary removed.
	input := item.judgedInput
	if input.rail == wireu.PrePolicyRailUnspecified {
		input = s.prePolicy
	}
	if input.rail == wireu.PrePolicyRailUnspecified {
		input = item.prePolicy.input
	}
	return boundaryExemption{input: input}
}

// writesOriginatedRoute reports whether Ze originates the route of the write in
// progress. drainProvenance answers it for every write that names its route.
// Caller MUST hold writeMu and an open beginAdjOut section.
func (s *Session) writesOriginatedRoute(ownership *adjOutWrite, item *fwdItem, body []byte) bool {
	// refuse-by-default: guards communityBoundary.filter -- a stale re-advertisement without a sent receipt names no route, so its source is unknown
	if item != nil && item.forbidWithdrawals {
		return false
	}
	return s.drainProvenance(ownership, body) == drainverdict.ProvenanceOriginated
}

// restatesJudgedRoute reports whether item is a drain replay of a received route
// this session holds. Such a write restates the attributes that already passed
// this boundary and names no export input, so it needs no second judgment.
func (s *Session) restatesJudgedRoute(ownership *adjOutWrite, item *fwdItem, body []byte) bool {
	if item.authority != adjOutExpected {
		return false
	}
	if metaReplayKind(s.sentMeta) != bgptypes.ReplayDrain {
		return false
	}
	// A route this session does not hold was never judged here.
	return heldExpectedRoute(ownership, item, body) != nil
}

// betweenRouteServerClients reports whether a route received from source goes to
// a route-server client from another one. Such a route keeps its non-transitive
// communities: RFC 7947 names them, and it speaks of the UPDATE a client sent to
// the route server. RFC 4360 still applies to a route Ze learned from any other
// peer, and to a client's route sent to an ordinary external peer.
//
// The answer comes from the source's settings, not from its forward facts: a
// refresh or a stale re-advertisement can send a route after its source's
// session ended, and the facts end with the session. No code writes RSClient
// after a peer starts (Peer.Settings lists what is written), and a peer that
// never started is the source of no route, so the read needs no lock.
//
// RFC 7947 Section 2.2.4: "Transitive as well as non-transitive Communities
// attributes applied to an NLRI UPDATE sent to a route server SHOULD
// NOT be modified, processed, or removed, except as defined by local
// policy."
func betweenRouteServerClients(destination *PeerSettings, source *Peer) bool {
	if !destination.RSClient {
		return false
	}
	// refuse-by-default: guards communityBoundary.filter -- an unknown source is not a route-server client
	if source == nil {
		return false
	}
	return source.settings.RSClient
}

// announcedSource answers the peer the routes of body were received from, nil
// for a route Ze originates and for a source the item cannot name.
func announcedSource(ownership *adjOutWrite, item *fwdItem, body []byte) *Peer {
	if !item.originated {
		return forwardedSource(ownership, item, body)
	}
	if item.authority == adjOutExpected {
		entry := heldExpectedRoute(ownership, item, body)
		// refuse-by-default: guards betweenRouteServerClients -- a route this session does not hold names no source
		if entry == nil {
			return nil
		}
		return entry.owner.source
	}
	if item.authority != adjOutInitial {
		return nil
	}
	if item.initialLocal {
		return nil
	}
	return item.receivedPeer
}

// forwardedSource answers the peer a forwarded item's first announced route was
// received from, nil when the item cannot name it. One forwarded UPDATE has one
// source.
func forwardedSource(ownership *adjOutWrite, item *fwdItem, body []byte) *Peer {
	if item.provenance == nil {
		return item.receivedPeer
	}
	var source *Peer
	_ = walkAnnouncedNLRI(body, ownership.encoding, func(fam family.Family, raw []byte, multiprotocol bool, occurrence int) bool {
		if owner, err := item.writePath(fam, raw, false, multiprotocol, occurrence); err == nil {
			source = owner.source
		}
		return false
	})
	return source
}

// heldExpectedRoute answers the Adj-RIB-Out slot an adjOutExpected write
// restates: the first announced route of body this session still holds under the
// sent receipt the item names, nil when it holds none.
func heldExpectedRoute(ownership *adjOutWrite, item *fwdItem, body []byte) *adjRIBOutRoute {
	var held *adjRIBOutRoute
	_ = walkAnnouncedNLRI(body, ownership.encoding, func(fam family.Family, raw []byte, multiprotocol bool, occurrence int) bool {
		key, err := adjOutKeyFor(ownership.encoding, fam, raw, false, ownership.keyScratch[:])
		if err != nil {
			return true
		}
		path, err := item.writePath(fam, raw, false, multiprotocol, occurrence)
		if err != nil {
			return true
		}
		if path.revision == 0 {
			return true
		}
		entry := ownership.table.routes[key]
		if entry == nil {
			return true
		}
		if entry.revision != path.revision {
			return true
		}
		held = entry
		return false
	})
	return held
}

// settleReplayBoundary applies this session's boundary to the candidate of a
// transactional replay while its export input is at hand, and returns the
// candidate, possibly shorter. The settlement register keeps no route bytes, so
// the later commit cannot compare the candidate with that input. A withdrawal
// carries no communities and is returned as it is.
//
// candidate MUST be the caller's private copy, taken before its hash is.
// source is the peer the route was received from. The caller MUST NOT settle a
// route Ze originates: that route keeps every community.
// Safe for concurrent use; the caller MUST NOT hold the session's mu.
func (s *Session) settleReplayBoundary(candidate []byte, source *Peer, input prePolicyWrite) []byte {
	if !bodyIsReachable(candidate) {
		return candidate
	}
	external := s.sessionIsEBGP()
	boundary := communityBoundary{
		external:             external,
		sendOriginValidation: originValidationStateSendAllowedTo(external, s.settings),
		exempt: boundaryExemption{
			every: betweenRouteServerClients(s.settings, source),
			input: input,
		},
	}
	return candidate[:normalizeTransmittedUpdateAt(candidate, s.publishedSendContext(), boundary)]
}

// publishedSendContext answers the send context the peer of this session
// published, nil for a session that no peer runs. The session's own copy needs
// writeMu, which a replay does not hold while it builds its candidate.
// Safe for concurrent use.
func (s *Session) publishedSendContext() *bgpctx.EncodingContext {
	if s.doctorPeer == nil {
		return nil
	}
	return s.doctorPeer.sendCtx.Load()
}

// announceExportInput answers the export input recorded at the first send of the
// route a replayed batch restates, zero for a batch that restates none.
func announceExportInput(input wireu.PrePolicyInput) prePolicyWrite {
	return prePolicyWrite{rail: input.Rail, asn4: input.ASN4, attributes: input.Attributes}
}
