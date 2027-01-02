// Design: docs/architecture/core-design.md -- the stale readvertise rail
// RFC: standards/rfc/short/rfc7947.md -- Section 2.2.2.1, the AS_PATH a route server sends its clients
// Related: stale_readvertise_chain.go -- evaluateStaleForwardWholeChain, the run after a policy change
// Related: replay_transition.go -- handleReplayOffer and planOriginatedReplay, the run with the policy unchanged
// Related: non_transitive_replay_test.go -- ntStaleTransport and ntOfferAndCommit, the same offer for communities
// Related: rfc7947_forward_rs_test.go -- the same rule when the route is first forwarded

package reactor

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// heldRoute is a route received from the external peer AS 65001 that a neighbor was
// sent by a real forward. Ze is AS 65000.
type heldRoute struct {
	f     *ownershipRailFixture
	fam   family.Family
	raw   []byte
	sent  []byte // the body of the first send, read from the neighbor's connection
	first sentPrePolicyRecord
}

// staleFilterAnswer stands for bgp-gr's llgr-egress, the filter that opts into the
// stale rail. It answers as llgr-egress does for a neighbor that has LLGR: a route
// below stale level 2 passes, and a long-lived stale one passes with LLGR_STALE.
func staleFilterAnswer(input rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
	if strings.Contains(string(input.Fields), `"stale":2`) {
		return rpc.FilterUpdateOutput{Action: rpc.FilterModify, Sets: []rpc.FilterSet{
			intentSet("community", rpc.FilterSetActionAdd, `"65535:6"`)}}
	}
	return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
}

// holdReceivedRoute forwards received, one route raw of fam, on rail ("general" or
// "route-server") to a neighbor that neighbor describes. The neighbor's export
// policy is the filter "stale" alone. Each filter of a later policy is answered by
// answers, and accepts when that names none.
func holdReceivedRoute(t *testing.T, rail string, fam family.Family, raw, received []byte, neighbor func(*PeerSettings), answers map[string]rpc.FilterUpdateOutput) *heldRoute {
	t.Helper()
	f := ownershipRailNew(t, nil)
	f.r.orderedEgressSteps = buildOrderedEgressSteps()
	f.r.filterTransportSeam = &ntStaleTransport{answerTransport: &answerTransport{
		reads: []string{metaStaleKey, "as-path"}, sets: []string{"as-path", "community"},
		answer: func(input rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
			if input.Filter == "stale" {
				return staleFilterAnswer(input)
			}
			if answer, named := answers[input.Filter]; named {
				return answer
			}
			return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
		}}}
	peer, session := f.destination, f.destination.session
	peer.settings.GlobalLocalAS = 65000
	neighbor(peer.settings)
	f.source.settings.GlobalLocalAS = 65000
	// A client is offered the route of another client.
	f.source.settings.RSClient = peer.settings.RSClient
	f.source.refreshForwardFacts()
	peer.settings.ExportPolicy = answerPolicyAt(t, "bgp export", routepolicy.FinalAccept, "stale")
	peer.negotiated.Load().families[fam] = true
	session.negotiated = forwardFixtureNegotiation(peer)
	peer.refreshForwardFacts()

	records := recordSentPrePolicy(session)
	forwardPrePolicyRail(t, f, rail, received, nil)
	first := awaitSentPrePolicy(t, records)
	f.flush(t)
	bodies := updateBodies(t, f.conn.written())
	require.Len(t, bodies, 1, "the first send is one UPDATE")
	return &heldRoute{f: f, fam: fam, raw: raw, sent: bodies[0], first: first}
}

// offerAgain offers the route at a stale level through the replay transaction of
// bgp-rib, commits the offer, and answers the one UPDATE body the neighbor is then
// sent. A reload gives the neighbor the export policy next first, unless that is nil.
//
// The policy decides which of two runs Ze makes: the whole chain over the route as
// it was received, after a change, or the filter that opts in over the route as it
// was sent. The helper checks the two facts that select the run.
func (h *heldRoute) offerAgain(t *testing.T, stale uint8, next *filterapi.Policy) []byte {
	t.Helper()
	f, peer, session := h.f, h.f.destination, h.f.destination.session
	batch := forwardReplayBatch(t, f, h.fam, h.raw, h.first)
	batch.DestinationOwner = peer.sourceOwner
	batch.Stale = stale
	if next != nil {
		mustApplyHotSwappableSettings(t, peer, &PeerSettings{ExportPolicy: *next}, exportPolicySwap)
		peer.refreshForwardFacts()
	}
	chain := staleChainFor(peer, batch.SentOwnerMessage)
	require.Equal(t, next != nil, chain.judgeAll, "the whole chain runs exactly when the policy changed after the first send")
	require.True(t, f.r.readvertises(chain), "a filter opts into the stale rail")
	source := sourceReceipts.recoverySource(f.source.currentSession().sourceReceiptID(), f.source.sourceOwner)
	require.EqualValues(t, 65000, source.info.globalLocalAS, "the source is a peer of the same speaker")

	if session.initialReplay.Load() == 0 {
		session.initialReplay.Store(71)
	}
	peer.establishedSession.Store(session)
	sender, err := plugin.OperatorSender().WithDestination(peer.sourceOwner, session.initialReplay.Load())
	require.NoError(t, err)
	before := len(f.conn.written())
	ntOfferAndCommit(t.Context(), t, &reactorAPIAdapter{r: f.r}, selector.Addr(peer.Settings().Address), &batch, sender)
	bodies := updateBodies(t, f.conn.written()[before:])
	require.Len(t, bodies, 1, "the offer is one UPDATE")
	return bodies[0]
}

// attributesOnce answers the attributes of an UPDATE body by type code, and fails
// when one of them is there twice. An attribute with no octets has an entry.
func attributesOnce(t *testing.T, body []byte) map[attribute.AttributeCode][]byte {
	t.Helper()
	once := map[attribute.AttributeCode][]byte{}
	for rest := receivedAttributes(t, body); len(rest) != 0; {
		_, code, length, header, err := attribute.ParseHeader(rest)
		require.NoError(t, err)
		end := header + int(length)
		require.LessOrEqual(t, end, len(rest))
		require.NotContains(t, once, code, "an attribute is sent once")
		once[code] = rest[header:end]
		rest = rest[end:]
	}
	return once
}

// pathSegments answers the AS_PATH of an UPDATE body.
func pathSegments(t *testing.T, body []byte) []attribute.ASPathSegment {
	t.Helper()
	attrs := attributesOnce(t, body)
	require.Contains(t, attrs, attribute.AttrASPath)
	path, err := attribute.ParseASPath(attrs[attribute.AttrASPath], true)
	require.NoError(t, err)
	return path.Segments
}

// staleOfferRoute is 198.51.100.0/24.
var staleOfferRoute = []byte{24, 198, 51, 100}

// staleOfferBody is staleOfferRoute as AS 65001 sends it, with the AS_PATH path.
func staleOfferBody(path ...uint32) []byte {
	return prePolicyRailBody(staleOfferRoute, prePolicyRailOrigin,
		makeAttr(0x40, byte(attribute.AttrASPath), asSequence4(path...)), prePolicyRailNextHop)
}

// offeredStalePaths forwards a route with the AS_PATH 65001 64999 to the external
// neighbor AS 65003, a client of the route server when client is set, and offers it
// again at stale level 1. It answers the AS_PATH as received, as first sent, and as
// offered. With policyChanged, a reload puts one more filter in the neighbor's
// export policy between the two sends. That filter changes nothing.
func offeredStalePaths(t *testing.T, client, policyChanged bool) (received, first, offered []attribute.ASPathSegment) {
	t.Helper()
	body := staleOfferBody(65001, 64999)
	held := holdReceivedRoute(t, "general", family.IPv4Unicast, staleOfferRoute, body, func(s *PeerSettings) {
		s.PeerAS, s.RSClient = 65003, client
	}, nil)
	var next *filterapi.Policy
	if policyChanged {
		next = new(answerPolicyAt(t, "bgp export", routepolicy.FinalAccept, "passes", "stale"))
	}
	again := held.offerAgain(t, 1, next)
	require.Equal(t, updatePrefixes(t, body, false), updatePrefixes(t, again, false), "the offered route")
	return pathSegments(t, body), pathSegments(t, held.sent), pathSegments(t, again)
}

// behindLocalAS answers path, one AS_SEQUENCE, with Ze's AS once in front.
func behindLocalAS(t *testing.T, path []attribute.ASPathSegment) []attribute.ASPathSegment {
	t.Helper()
	require.Len(t, path, 1)
	require.NotContains(t, path[0].ASNs, uint32(65000))
	return []attribute.ASPathSegment{{Type: path[0].Type, ASNs: append([]uint32{65000}, path[0].ASNs...)}}
}

// TestRFC7947StaleOfferAfterPolicyChangeKeepsClientPath offers a stale received
// route again to a client of the route server whose export policy changed since the
// route was sent. Ze then runs the forwarding transformation again over the route
// as it was received (evaluateStaleForwardWholeChain).
//
// RFC 7947 Section 2.2.2.1: "the route server SHOULD NOT prepend its own AS number
// to the AS_PATH segment nor modify the AS_PATH segment in any other way."
//
// VALIDATES: spec-rfc-weak-verdict-proof-gaps AC-12: the AS_PATH on the client's
// connection is the received one, segment for segment.
// PREVENTS: a policy reload putting the route server's AS in front of every route
// that a client holds from a restarting peer.
//
// RFC requirement: RFC7947-x-1 positive -- a received route at stale level 1, the conventional graceful restart period, offered again to a client of the route server after the client's export policy changed leaves with the AS_PATH it was received with, AS_SEQUENCE 65001 64999, without the route server's AS 65000.
func TestRFC7947StaleOfferAfterPolicyChangeKeepsClientPath(t *testing.T) {
	received, _, offered := offeredStalePaths(t, true, true)
	require.Equal(t, received, offered, "RFC 7947 S2.2.2.1: a client is offered the AS_PATH as it was received")
}

// TestRFC7947StaleOfferAfterPolicyChangePrependsTowardOrdinaryPeer makes the same
// offer to an external neighbor that is not a client. RFC 4271 Section 5.1.2 asks
// for Ze's own AS in front of the path there.
//
// VALIDATES: spec-rfc-weak-verdict-proof-gaps AC-12: Ze's AS once, then the
// received path.
// PREVENTS: the transparency of a client reaching every external neighbor after a
// policy reload.
//
// RFC requirement: RFC7947-x-1 negative -- the transparency is confined to clients: a received route at stale level 1, the conventional graceful restart period, offered again to an external neighbor that is not a client, after its export policy changed, leaves with Ze's AS 65000 once in front of the received 65001 64999.
func TestRFC7947StaleOfferAfterPolicyChangePrependsTowardOrdinaryPeer(t *testing.T) {
	received, _, offered := offeredStalePaths(t, false, true)
	require.Equal(t, behindLocalAS(t, received), offered,
		"RFC 4271 S5.1.2: an ordinary external neighbor is offered Ze's AS, then the received path")
}

// TestRFC7947StaleOfferUnchangedPolicyKeepsClientPath offers a stale received route
// again to a client whose export policy did not change. Ze then builds the offer
// from the route as the client was sent it (planOriginatedReplay, planBatchAttrs).
//
// RFC 7947 Section 2.2.2.1: "the route server SHOULD NOT prepend its own AS number
// to the AS_PATH segment nor modify the AS_PATH segment in any other way."
//
// VALIDATES: spec-rfc-weak-verdict-proof-gaps AC-12: the AS_PATH on the client's
// connection is the received one, segment for segment.
// PREVENTS: the originate builder, which this rail borrows, treating a client's
// route as one that Ze announces to an ordinary external neighbor.
//
// RFC requirement: RFC7947-x-1 positive -- a received route at stale level 1, the conventional graceful restart period, offered again to a client of the route server under an unchanged export policy leaves with the AS_PATH it was received with, AS_SEQUENCE 65001 64999, without the route server's AS 65000.
func TestRFC7947StaleOfferUnchangedPolicyKeepsClientPath(t *testing.T) {
	received, _, offered := offeredStalePaths(t, true, false)
	require.Equal(t, received, offered, "RFC 7947 S2.2.2.1: a client is offered the AS_PATH as it was received")
}

// TestRFC7947StaleOfferUnchangedPolicyKeepsOneLocalASTowardOrdinaryPeer makes the
// same offer to an external neighbor that is not a client. The route it was first
// sent starts with Ze's AS already.
//
// VALIDATES: spec-rfc-weak-verdict-proof-gaps AC-12: the offer carries Ze's AS
// exactly once, then the received path.
// PREVENTS: a second prepend each time a stale route is offered again, which makes
// the path longer for a route that nothing changed.
//
// RFC requirement: RFC7947-x-1 negative -- the transparency is confined to clients: a received route at stale level 1, the conventional graceful restart period, offered again to an external neighbor that is not a client, under an unchanged export policy, leaves with Ze's AS 65000 exactly once in front of the received 65001 64999.
func TestRFC7947StaleOfferUnchangedPolicyKeepsOneLocalASTowardOrdinaryPeer(t *testing.T) {
	received, first, offered := offeredStalePaths(t, false, false)
	require.Equal(t, behindLocalAS(t, received), first, "precondition: the neighbor holds the route with Ze's AS in front")
	require.Equal(t, behindLocalAS(t, received), offered,
		"an ordinary external neighbor is offered Ze's AS once, then the received path")
}
