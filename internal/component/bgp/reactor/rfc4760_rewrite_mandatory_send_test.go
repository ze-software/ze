// RFC: standards/rfc/short/rfc4760.md -- Section 3, what an UPDATE with MP_REACH_NLRI carries beside it
// Related: forward_body.go -- fwdUpdateForDestination, forwardOpaquePayload
// Related: session_aigp.go -- stripAIGPBody
// Related: session_egress_normalize.go -- normalizeTransmittedUpdateAt, which normalizeTransmittedUpdateWith calls
// Related: session_validation_nlritype.go -- rewriteMPNLRISections
// Related: drain.go -- buildSectionBody
// Related: rfc4760_session_rails_test.go -- the same requirement on whole sessions, and railsReach

package reactor

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/drainverdict"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/family"
)

// unknownAttrCode is an attribute type that Ze does not know.
const unknownAttrCode attribute.AttributeCode = 250

// rewritePlace is one function that writes the attributes of an UPDATE again.
type rewritePlace struct {
	received []byte
	// write runs the function on received, and answers the UPDATE body it makes.
	write func(t *testing.T, received []byte) []byte
	// ran fails unless the function did the work that it exists for.
	ran func(t *testing.T, sent []byte, once map[attribute.AttributeCode][]byte)
	// path is the AS_PATH that is due, and nil for 65001 in four octets.
	path []byte
}

// firstCode is the type of the first attribute of a body that withdraws nothing.
func firstCode(body []byte) attribute.AttributeCode { return attribute.AttributeCode(body[5]) }

// forwardedTo re-encodes a body, received with four-octet AS numbers and without
// ADD-PATH, for a neighbor with the encoding context to.
func forwardedTo(t *testing.T, received []byte, to *bgpctx.EncodingContext) []byte {
	t.Helper()
	sourceID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)
	neighborID, err := bgpctx.Registry.Register(to)
	require.NoError(t, err)
	require.NotEqual(t, sourceID, neighborID, "precondition: the two sessions encode differently")
	update, err := message.UnpackUpdate(received)
	require.NoError(t, err)
	sent, handle, err := fwdUpdateForDestination(update, sourceID, neighborID,
		fwdPathOrigin{source: fwdPathSource{sourceID: 0, peerOwner: 1}, connectionID: 41, messageID: 1})
	require.NoError(t, err)
	defer returnReadBuffer(handle)
	return prePolicyRailBody(nil, sent.PathAttributes) // a copy
}

// rewritePlaces answers each place by name. Each received body has the IPv6 route of
// railsReach, ORIGIN INCOMPLETE and AS_PATH 65001, and what makes the function act.
func rewritePlaces(t *testing.T) map[string]rewritePlace {
	t.Helper()
	reach, _ := prePolicyRailMPReach(family.IPv6Unicast, railsReach(t)[4:20], railsNLRI)
	twoPrefixes, _ := prePolicyRailMPReach(family.IPv6Unicast, railsReach(t)[4:20],
		append(bytes.Clone(railsNLRI), 32, 0x20, 0x01, 0x0d, 0xb9))
	origin := makeAttr(0x40, byte(attribute.AttrOrigin), []byte{byte(attribute.OriginIncomplete)})
	path := prePolicyRailPath
	med := makeAttr(0x80, byte(attribute.AttrMED), []byte{0, 0, 0, 7})
	gone := func(code attribute.AttributeCode) func(*testing.T, []byte, map[attribute.AttributeCode][]byte) {
		return func(t *testing.T, _ []byte, once map[attribute.AttributeCode][]byte) {
			require.NotContains(t, once, code, "ran: the attribute is gone")
		}
	}
	reachFirst := func(t *testing.T, sent []byte, _ map[attribute.AttributeCode][]byte) {
		require.Equal(t, attribute.AttrMPReachNLRI, firstCode(sent), "ran: MP_REACH_NLRI, received last, is first")
	}

	return map[string]rewritePlace{
		"relay to a neighbor with two-octet AS numbers": {
			received: prePolicyRailBody(nil, reach, origin, path),
			write: func(t *testing.T, received []byte) []byte {
				return forwardedTo(t, received, bgpctx.EncodingContextForASN4(false))
			},
			ran: func(t *testing.T, _ []byte, once map[attribute.AttributeCode][]byte) {
				require.Len(t, once[attribute.AttrASPath], 4, "ran: the AS number has two octets")
			},
			path: prePolicyRailPathTwo[3:],
		},
		"relay to a neighbor with ADD-PATH": {
			received: prePolicyRailBody(nil, reach, origin, path),
			write: func(t *testing.T, received []byte) []byte {
				return forwardedTo(t, received,
					bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{family.IPv6Unicast: true}))
			},
			ran: func(t *testing.T, _ []byte, once map[attribute.AttributeCode][]byte) {
				require.Len(t, once[attribute.AttrMPReachNLRI], len(railsReach(t))+4, "ran: the prefix has a Path Identifier")
			},
		},
		"AIGP that the neighbor is not sent": {
			received: prePolicyRailBody(nil, reach, origin, path,
				makeAttr(0x80, byte(attribute.AttrAIGP), []byte{1, 0, 11, 0, 0, 0, 0, 0, 0, 0, 9})),
			write: func(t *testing.T, received []byte) []byte {
				sent, err := stripAIGPBody(make([]byte, len(received)), received)
				require.NoError(t, err)
				return sent
			},
			ran: gone(attribute.AttrAIGP),
		},
		"unknown attribute that is not transitive": {
			received: prePolicyRailBody(nil, reach, origin, path, makeAttr(0x80, byte(unknownAttrCode), []byte{1})),
			write: func(t *testing.T, received []byte) []byte {
				sent, handle, err := forwardOpaquePayload(received, false)
				require.NoError(t, err)
				defer returnReadBuffer(handle)
				require.NotNil(t, sent, "ran: the body is written again")
				return bytes.Clone(sent)
			},
			ran: gone(unknownAttrCode),
		},
		"MP_REACH_NLRI moved to the front": {
			received: prePolicyRailBody(nil, origin, path, reach),
			write: func(t *testing.T, received []byte) []byte {
				attrs := receivedAttributes(t, received)
				ordered := make([]byte, len(attrs))
				return prePolicyRailBody(nil, ordered[:message.WriteMPAttributesFirst(ordered, attrs)])
			},
			ran: reachFirst,
		},
		"community that does not leave the AS": {
			received: prePolicyRailBody(nil, reach,
				makeAttr(0xc0, byte(attribute.AttrExtCommunity), []byte{0x43, 0, 0, 0, 0, 0, 0, 0}), origin, path),
			write: func(_ *testing.T, received []byte) []byte {
				sent := bytes.Clone(received)
				return sent[:normalizeTransmittedUpdateWith(sent, true)]
			},
			ran: gone(attribute.AttrExtCommunity),
		},
		"stop-drain section that is sent alone": {
			received: prePolicyRailBody(nil, origin, path, reach),
			write: func(t *testing.T, received []byte) []byte {
				value := railsReach(t)
				prefixAt := len(value) - len(railsNLRI)
				sent := make([]byte, len(received))
				n, err := buildSectionBody(sent, receivedAttributes(t, received), drainSecMPReach, value[:prefixAt], value[prefixAt:])
				require.NoError(t, err)
				return sent[:n]
			},
			ran: reachFirst,
		},
		"stop-drain GRACEFUL_SHUTDOWN": {
			received: prePolicyRailBody(nil, reach, origin, path),
			write: func(t *testing.T, received []byte) []byte {
				sent := make([]byte, len(received)+7)
				n, _, ok := drainverdict.Rewrite(sent, received, drainverdict.ActionTag)
				require.True(t, ok)
				return sent[:n]
			},
			ran: func(t *testing.T, _ []byte, once map[attribute.AttributeCode][]byte) {
				require.Equal(t, []byte{0xff, 0xff, 0, 0}, once[attribute.AttrCommunity], "ran: the community is there")
			},
		},
		"received from a neighbor with two-octet AS numbers": {
			received: prePolicyRailBody(nil, reach, origin, prePolicyRailPathTwo),
			write: func(t *testing.T, received []byte) []byte {
				kept := make([]byte, wireu.CollapseAS4FamilySize(received))
				n, _, err := wireu.CollapseAS4Family(kept, received, false)
				require.NoError(t, err)
				require.NotZero(t, n, "ran: the body is written again")
				return kept[:n]
			},
			ran: func(t *testing.T, _ []byte, once map[attribute.AttributeCode][]byte) {
				require.Len(t, once[attribute.AttrASPath], 6, "ran: the AS number has four octets")
			},
		},
		"received with two attributes to discard": {
			received: prePolicyRailBody(nil, reach, origin, path,
				makeAttr(0xc0, byte(attribute.AttrAggregator), []byte{1, 2, 3}),
				makeAttr(0x40, byte(attribute.AttrAtomicAggregate), []byte{1})),
			write: func(t *testing.T, received []byte) []byte {
				kept, rebuilt := message.ApplyAttrDiscard(receivedAttributes(t, received), []message.DiscardEntry{
					{Code: uint8(attribute.AttrAggregator), Reason: 1}, {Code: uint8(attribute.AttrAtomicAggregate), Reason: 1},
				})
				require.True(t, rebuilt, "ran: the block is written again")
				return prePolicyRailBody(nil, kept)
			},
			ran: func(t *testing.T, sent []byte, once map[attribute.AttributeCode][]byte) {
				gone(attribute.AttrAggregator)(t, sent, once)
				gone(attribute.AttrAtomicAggregate)(t, sent, once)
			},
		},
		"received with an attribute twice": {
			received: prePolicyRailBody(nil, reach, med, med, origin, path),
			write: func(t *testing.T, received []byte) []byte {
				second := len(reach) + len(med)
				return prePolicyRailBody(nil, message.StripAttrRanges(receivedAttributes(t, received),
					[]message.AttrRange{{Start: second, End: second + len(med)}}))
			},
			ran: func(t *testing.T, _ []byte, once map[attribute.AttributeCode][]byte) {
				// attributesOnce refuses a body that still has both.
				require.Contains(t, once, attribute.AttrMED, "ran: one of the two stays")
			},
		},
		"received with a prefix to discard": {
			received: prePolicyRailBody(nil, twoPrefixes, origin, path),
			write: func(t *testing.T, received []byte) []byte {
				return prePolicyRailBody(nil, rewriteMPNLRISections(receivedAttributes(t, received),
					[]mpNLRIEdit{{code: uint8(attribute.AttrMPReachNLRI), nlri: railsNLRI}}))
			},
			ran: func(t *testing.T, _ []byte, once map[attribute.AttributeCode][]byte) {
				require.Equal(t, railsReach(t), once[attribute.AttrMPReachNLRI], "ran: one of the two prefixes is left")
			},
		},
	}
}

// TestRFC4760RewrittenUpdateKeepsOriginAndASPath gives an UPDATE body to each function
// of the relay, of the stop-drain and of the reception that writes path attributes
// again for a reason that has nothing to do with ORIGIN. Each of them copies what it
// does not change, by type code or by position, and no later step adds an ORIGIN.
//
// RFC 4760 Section 3: "An UPDATE message that carries the MP_REACH_NLRI MUST also
// carry the ORIGIN and the AS_PATH attributes (both in EBGP and in IBGP
// exchanges)."
//
// VALIDATES: spec-rfc-weak-verdict-proof-gaps AC-12: the body written again has
// MP_REACH_NLRI, ORIGIN INCOMPLETE and AS_PATH 65001, each once, after the function
// did its own work.
// PREVENTS: a rewrite that drops one of the two with what it has to remove.
//
// RFC requirement: RFC4760-3-3 positive -- an UPDATE body with an IPv6 route in MP_REACH_NLRI, ORIGIN INCOMPLETE and AS_PATH 65001 still holds the three, each once and with those values of ORIGIN and AS_PATH, after each of these twelve rewrites: for a neighbor with two-octet AS numbers, for a neighbor with ADD-PATH, without AIGP, without an unknown non-transitive attribute, with MP_REACH_NLRI moved to the front, without an extended community that stays in the AS, as a stop-drain section of its own, with GRACEFUL_SHUTDOWN, and, as received, from a neighbor with two-octet AS numbers, without two discarded attributes, without a second copy of an attribute, and without a discarded prefix. Each function is called with a body; no session sends it.
func TestRFC4760RewrittenUpdateKeepsOriginAndASPath(t *testing.T) {
	for name, place := range rewritePlaces(t) {
		t.Run(name, func(t *testing.T) {
			sent := place.write(t, place.received)
			once := attributesOnce(t, sent)
			place.ran(t, sent, once)
			require.Contains(t, once, attribute.AttrMPReachNLRI, "the route is in MP_REACH_NLRI")
			path := place.path
			if path == nil {
				path = asSequence4(65001)
			}
			assert.Equal(t, path, once[attribute.AttrASPath], "AS_PATH as received")
			assert.Equal(t, []byte{byte(attribute.OriginIncomplete)}, once[attribute.AttrOrigin], "ORIGIN as received")
		})
	}
}
