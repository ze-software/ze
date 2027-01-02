// Design: docs/architecture/plugin/rib-storage-design.md -- "How bgp-rib stores a received route"
// RFC: standards/rfc/short/rfc4760.md -- Section 3, what an UPDATE with MP_REACH_NLRI carries beside it
// Related: storage/attributes.go -- EachAttribute, which reads the parts of a stored route
// Related: storage/familyrib.go -- ToWireBytes, which writes them as one block again
// Related: rib_advertise_capture.go -- advertiseSnapshot, the routes selected for sending
// Related: rib_recovery.go -- recoveryRoutes, the replacement of a withdrawn route
// Related: rib_flowspec_validation.go -- flowSpecPath, the attributes of a stored FlowSpec rule
// Related: rib_sent_lifecycle.go -- attachSentCommunity, which writes the recorded blocks of a sent route again
// Related: ../../reactor/rfc4760_session_rails_test.go -- the same requirement on the session

package rib

import (
	"net/netip"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
)

var (
	// rebuiltNLRI is 2001:db8:7::/64 on the wire.
	rebuiltNLRI = []byte{64, 0x20, 0x01, 0x0d, 0xb8, 0x00, 0x07, 0x00, 0x00}
	// rebuiltAttrs are ORIGIN INCOMPLETE and AS_PATH 65001.
	rebuiltAttrs = []byte{
		0x40, 1, 1, 2,
		0x40, 2, 6, 2, 1, 0, 0, 0xFD, 0xE9,
	}
	// rebuiltPath is the value of that AS_PATH: one AS_SEQUENCE of one AS number.
	rebuiltPath = []byte{2, 1, 0, 0, 0xFD, 0xE9}

	// rebuiltHop is the next hop that flowValidationReceive gives an IPv6 route.
	rebuiltHop       = netip.MustParseAddr("2001:db8::ffff")
	rebuiltPeer      = netip.MustParseAddr("192.0.2.1")
	rebuiltOtherPeer = netip.MustParseAddr("192.0.2.2")
)

// blockOnce answers the attributes of a block by type code, and fails when one of
// them is there twice, or when the block does not end with an attribute.
func blockOnce(t *testing.T, block []byte) map[attribute.AttributeCode][]byte {
	t.Helper()
	once := map[attribute.AttributeCode][]byte{}
	iter := attribute.NewAttrIterator(block)
	for code, _, value, ok := iter.Next(); ok; code, _, value, ok = iter.Next() {
		require.NotContains(t, once, code, "an attribute is there once")
		once[code] = value
	}
	require.Zero(t, iter.Remaining(), "the block is whole")
	return once
}

// rebuiltRIB is a bgp-rib that can reach rebuiltHop.
func rebuiltRIB(t *testing.T) *RIBManager {
	t.Helper()
	r, _ := sourceLeaseTestRIB(t, true)
	electionFixtureLocRIB(t, r, rebuiltHop)
	return r
}

// selectedFrom answers the attributes of the one route selected for sending, and
// fails when another neighbor than source sent it.
func selectedFrom(t *testing.T, r *RIBManager, source netip.Addr) []byte {
	t.Helper()
	selected, err := r.advertiseSnapshot()
	require.NoError(t, err)
	require.Len(t, selected, 1, "the received route is selected for sending")
	require.Equal(t, source, selected[0].route.Source)
	require.Equal(t, rebuiltNLRI, selected[0].route.NLRI)
	return selected[0].route.Attributes
}

// rebuiltSelected receives the route from one neighbor, and answers the attributes
// of the route selected for sending.
func rebuiltSelected(t *testing.T) []byte {
	t.Helper()
	r := rebuiltRIB(t)
	flowValidationReceive(t, r, 1, rebuiltPeer, 65001, 1, family.IPv6Unicast, rebuiltNLRI, rebuiltAttrs, false)
	return selectedFrom(t, r, rebuiltPeer)
}

// rebuiltReplacement receives the route from two neighbors. The one of the other
// neighbor is better by its ORIGIN IGP, and is then withdrawn. It answers the
// attributes of the replacement.
func rebuiltReplacement(t *testing.T) []byte {
	t.Helper()
	r := rebuiltRIB(t)
	flowValidationReceive(t, r, 1, rebuiltPeer, 65001, 1, family.IPv6Unicast, rebuiltNLRI, rebuiltAttrs, false)
	flowValidationReceive(t, r, 2, rebuiltOtherPeer, 65002, 2, family.IPv6Unicast, rebuiltNLRI,
		[]byte{0x40, 1, 1, 0, 0x40, 2, 6, 2, 1, 0, 0, 0xFD, 0xEA}, false)
	selectedFrom(t, r, rebuiltOtherPeer)
	flowValidationReceive(t, r, 2, rebuiltOtherPeer, 65002, 3, family.IPv6Unicast, rebuiltNLRI, nil, true)

	outcomes, err := r.recoveryRoutes(ribevents.RecoveryRequest{
		Destination: netip.MustParseAddr("192.0.2.20"), DestinationOwner: 201,
		Family: family.IPv6Unicast, Keys: []ribevents.RecoveryKey{recoveryKey(rebuiltNLRI)},
	})
	require.NoError(t, err)
	require.Len(t, outcomes, 1)
	require.Equal(t, []netip.Addr{rebuiltPeer}, recoverySources(outcomes[0]), "the other route replaces it")
	return outcomes[0].Survivors[0].Attributes
}

// rebuiltFlowSpec receives a FlowSpec rule, and answers the attributes that
// bgp-rib gives a plugin that sends the stored rule.
func rebuiltFlowSpec(t *testing.T) []byte {
	t.Helper()
	r := rebuiltRIB(t)
	rule := flowspecNLRI(24, 10, 77, 0)
	event := flowValidationReceive(t, r, 1, rebuiltPeer, 65001, 1, flowspecFamily, rule, rebuiltAttrs, false)
	path, found := r.flowSpecPath(ribevents.ValidationRoute{
		Peer: rebuiltPeer, PeerOwner: 1, ConnectionID: event.ConnectionID, Family: flowspecFamily, NLRI: string(rule),
	})
	require.True(t, found, "the rule is stored")
	return path.Attributes
}

// TestRFC4760StoredRouteCarriesOriginAndASPath receives a route in MP_REACH_NLRI.
// bgp-rib stores ORIGIN and AS_PATH apart from each other and from the rest, and
// this reads the attribute block that it builds again from those parts.
//
// RFC 4760 Section 3: "An UPDATE message that carries the MP_REACH_NLRI MUST also
// carry the ORIGIN and the AS_PATH attributes (both in EBGP and in IBGP
// exchanges)."
//
// VALIDATES: spec-rfc-weak-verdict-proof-gaps AC-12: each block holds MP_REACH_NLRI,
// the received ORIGIN INCOMPLETE and the received AS_PATH 65001.
// PREVENTS: a stored route that lost one of the two. The relay that sends the block
// adds no ORIGIN that is missing from it.
//
// RFC requirement: RFC4760-3-3 positive -- a route received in MP_REACH_NLRI with ORIGIN INCOMPLETE and AS_PATH 65001 and stored by bgp-rib comes back out of that store as an attribute block that holds MP_REACH_NLRI, ORIGIN INCOMPLETE and AS_PATH 65001, each once: for an IPv6 route selected for sending, for the IPv6 route that replaces a withdrawn one, and for a stored FlowSpec rule. The test reads the block that bgp-rib hands to the sending side, not an UPDATE on a connection.
func TestRFC4760StoredRouteCarriesOriginAndASPath(t *testing.T) {
	for name, rebuild := range map[string]func(*testing.T) []byte{
		"selected":    rebuiltSelected,
		"replacement": rebuiltReplacement,
		"flowspec":    rebuiltFlowSpec,
	} {
		t.Run(name, func(t *testing.T) {
			once := blockOnce(t, rebuild(t))
			require.Contains(t, once, attribute.AttrMPReachNLRI, "the route is in MP_REACH_NLRI")
			assert.Equal(t, rebuiltPath, once[attribute.AttrASPath], "AS_PATH as received")
			assert.Equal(t, []byte{byte(attribute.OriginIncomplete)}, once[attribute.AttrOrigin], "ORIGIN as received")
		})
	}
}

// TestRFC4760StaleCopyKeepsOriginAndASPath records an IPv6 route that was sent to a
// neighbor, as the engine reports it: the attributes as export policy read them, and
// the next hop of MP_REACH_NLRI beside them. bgp-rib then attaches LLGR_STALE, which
// writes the recorded attributes again. The stale forward rail of the engine builds
// the next UPDATE of the route from them.
//
// RFC 4760 Section 3: "An UPDATE message that carries the MP_REACH_NLRI MUST also
// carry the ORIGIN and the AS_PATH attributes (both in EBGP and in IBGP
// exchanges)."
//
// VALIDATES: spec-rfc-weak-verdict-proof-gaps AC-12: the block written again holds
// LLGR_STALE, ORIGIN INCOMPLETE and AS_PATH 65001.
// PREVENTS: a community that is added at the cost of an attribute before it. The
// stale forward rail adds no ORIGIN that is missing from this block.
//
// RFC requirement: RFC4760-3-3 positive -- bgp-rib records the export input of an IPv6 route that was sent in MP_REACH_NLRI to an external neighbor: ORIGIN INCOMPLETE and AS_PATH 65001, and no COMMUNITIES. After it attaches LLGR_STALE to that record, the recorded attribute block holds LLGR_STALE, ORIGIN INCOMPLETE and AS_PATH 65001, each once. The engine's stale forward rail builds the next UPDATE of the route from this block. The test reads the block, not an UPDATE on a connection.
func TestRFC4760StaleCopyKeepsOriginAndASPath(t *testing.T) {
	llgrStale := []byte{0xff, 0xff, 0x00, 0x06}
	nextHop := append([]byte{0, 2, 1, 16}, rebuiltHop.AsSlice()...)
	value := slices.Concat(nextHop, []byte{0}, rebuiltNLRI)
	reach := append([]byte{0x80, 14, byte(len(value))}, value...)
	received := slices.Concat(rebuiltAttrs, reach)
	// The neighbor is external, so Ze sent AS_PATH 65000 65001.
	sentSection := slices.Concat([]byte{
		0x40, 1, 1, 2,
		0x40, 2, 10, 2, 2, 0, 0, 0xFD, 0xE8, 0, 0, 0xFD, 0xE9,
	}, reach)
	sent, err := pool.StoreSent(sentSection)
	require.NoError(t, err)
	defer pool.ReleaseSent(sent)
	exported, err := wireu.NewPrePolicyInput(wireu.PrePolicyRailForward, true, received, sentSection)
	require.NoError(t, err)
	input := newTestRIBManager(t).newSentInput("192.0.2.20", exported, false, nil)
	defer input.release()
	entry := ribOutEntry{AttrHandle: sent}
	input.stamp(&entry, family.IPv6Unicast)
	entry.addRefs()
	defer func() { entry.release() }()
	require.Equal(t, ribOutInputDistinct, entry.InputKind, "precondition: the record has a block of its own")
	require.Equal(t, string(nextHop), entry.InputMPNextHop, "precondition: the route is sent in MP_REACH_NLRI")

	require.True(t, attachSentCommunity(&entry, llgrStale))

	block, readable := entry.prePolicyAttributes()
	require.True(t, readable)
	once := blockOnce(t, block)
	require.Equal(t, llgrStale, once[attribute.AttrCommunity], "the block was written again")
	assert.Equal(t, rebuiltPath, once[attribute.AttrASPath], "AS_PATH as received")
	assert.Equal(t, []byte{byte(attribute.OriginIncomplete)}, once[attribute.AttrOrigin], "ORIGIN as received")
}
