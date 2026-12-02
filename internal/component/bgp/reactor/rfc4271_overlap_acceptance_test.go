// Design: docs/architecture/core-design.md -- the ingress filter pass before RIB dispatch
// RFC: standards/rfc/short/rfc4271.md
// Related: reactor_notify.go -- notifyMessageReceiver, the ingress loop and the dispatch
// Related: filter_ordered.go -- runIngressPolicyChain, the configured acceptance policy
// Overview: ../plugins/rib/rfc4271_receive_decision_test.go -- the RIB half: both accepted routes installed
//
// RFC 4271 Section 9.1.4: "If a BGP speaker receives overlapping routes, the
// Decision Process MUST consider both routes based on the configured acceptance
// policy." Ze applies the configured acceptance policy (the peer's import filter
// chain) in the reactor, before the UPDATE is dispatched to the RIB plugin that
// runs the Decision Process. These tests receive two overlapping routes from one
// peer and read what the RIB plugin is handed, so the acceptance policy, and not
// the overlap, is what decides which routes the Decision Process considers. A
// route the policy accepts is handed over as its UPDATE's NLRI; a route it
// rejects is handed over only as the withdrawal of that NLRI, an UPDATE with
// no NLRI (RFC 4271 Section 9: the rejected route replaced any version of it
// the peer sent earlier, and that version leaves service).
package reactor

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// overlapLessSpecific and overlapMoreSpecific overlap: the /24 is inside the /8.
var (
	overlapLessSpecific = []byte{8, 10}
	overlapMoreSpecific = []byte{24, 10, 1, 0}
)

// overlapDispatch is one UPDATE the reactor dispatched to the RIB plugin: its
// NLRI field (the routes it announces) and its Withdrawn Routes field, each
// nil when the field is empty.
type overlapDispatch struct {
	nlri, withdrawn []byte
}

// receiveOverlappingRoutes is receiveOverlappingUpdates reduced to the NLRI
// field: one entry per UPDATE the reactor dispatched to the RIB plugin, in
// order, nil for an UPDATE that announces nothing (the withdrawal a rejected
// route is dispatched as).
func receiveOverlappingRoutes(t *testing.T, decide func(input rpc.FilterUpdateInput) rpc.FilterUpdateOutput) [][]byte {
	t.Helper()
	updates := receiveOverlappingUpdates(t, decide)
	routes := make([][]byte, 0, len(updates))
	for _, update := range updates {
		routes = append(routes, update.nlri)
	}
	return routes
}

// receiveOverlappingUpdates receives the /8 and then the /24 from the external
// peer 203.0.113.9 through notifyMessageReceiver, with an import policy that
// answers decide(input) for each UPDATE (its filter reads the prefix), and
// returns the NLRI and the Withdrawn Routes of every UPDATE the reactor
// dispatched to the RIB plugin, in order. A route the policy accepts is
// dispatched as its UPDATE's NLRI; a route it rejects is dispatched only as an
// UPDATE that carries no NLRI and withdraws it (RFC 4271 Section 9).
func receiveOverlappingUpdates(t *testing.T, decide func(input rpc.FilterUpdateInput) rpc.FilterUpdateOutput) []overlapDispatch {
	t.Helper()
	addr := netip.MustParseAddr("203.0.113.9")
	source := NewPeer(&PeerSettings{
		Connection:    ConnectionBoth,
		Address:       addr,
		LocalAS:       65000,
		GlobalLocalAS: 65000,
		PeerAS:        65001,
		RouterID:      0xcb007109,
		ImportPolicy:  answerPolicy(t, routepolicy.FinalAccept, "acceptance"),
	})
	source.state.Store(int32(PeerStateEstablished))

	var dispatched []overlapDispatch
	r := &Reactor{
		clock:           source.clock,
		config:          &Config{LocalAS: 65000},
		peers:           map[netip.AddrPort]*Peer{source.Settings().PeerKey(): source},
		recentUpdates:   newRecentUpdateCache(100),
		attrModHandlers: attrModHandlersWithDefaults(),
		messageReceiver: &testDeliveryReceiver{consumerCount: 1, onReceived: func(_ plugin.PeerInfo, msg bgptypes.RawMessage) {
			require.NotNil(t, msg.WireUpdate)
			nlriBytes, err := msg.WireUpdate.NLRI()
			require.NoError(t, err)
			withdrawnBytes, err := msg.WireUpdate.Withdrawn()
			require.NoError(t, err)
			dispatched = append(dispatched, overlapDispatch{
				nlri:      append([]byte(nil), nlriBytes...),
				withdrawn: append([]byte(nil), withdrawnBytes...),
			})
		}},
		filterTransportSeam: &answerTransport{reads: []string{"prefix"}, answer: decide},
		orderedIngressSteps: []orderedIngressStep{{name: policyChainStepName, policyChain: true}},
	}

	attrs := []byte{
		0x40, 0x01, 0x01, 0x00, // ORIGIN igp
		0x40, 0x02, 0x06, 0x02, 0x01, 0, 0, 0xFD, 0xE9, // AS_PATH [65001]
		0x40, 0x03, 0x04, 203, 0, 113, 9, // NEXT_HOP
	}
	// The session's receive context: the filter's prefix read decodes the
	// NLRI under it, as every received UPDATE carries one.
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)
	for _, prefix := range [][]byte{overlapLessSpecific, overlapMoreSpecific} {
		body := buildUpdatePayload(attrs, prefix)
		wu := wireu.NewWireUpdate(body, ctxID)
		wu.SetSourceID(source.SourceID())
		r.notifyMessageReceiver(addr, msgtype.TypeUPDATE, body, wu, 0, rpc.DirectionReceived, BufHandle{ID: noPoolBufID, Buf: body}, nil, "", 0)
	}
	return dispatched
}

// TestRFC4271OverlappingRoutesAcceptedByPolicyBothReachTheDecisionProcess drives
// two overlapping routes through an acceptance policy that accepts both.
//
// VALIDATES: the /8 and the /24 are each dispatched to the RIB plugin, so the
// overlap removes neither from the Decision Process's input.
// PREVENTS: an overlap check ahead of the RIB that drops the less or the more
// specific route the configured policy accepted.
//
// RFC requirement: RFC4271-9.2-4 positive -- two overlapping routes (10.0.0.0/8 and 10.1.0.0/24) received from one peer and both accepted by its configured import policy are each dispatched to the RIB plugin that runs the Decision Process, in arrival order.
func TestRFC4271OverlappingRoutesAcceptedByPolicyBothReachTheDecisionProcess(t *testing.T) {
	var seen []rpc.FilterUpdateInput
	dispatched := receiveOverlappingRoutes(t, func(input rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
		seen = append(seen, input)
		return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
	})

	require.Len(t, seen, 2, "the acceptance policy is asked about each overlapping route")
	assert.Equal(t, [][]byte{overlapLessSpecific, overlapMoreSpecific}, dispatched,
		"both overlapping routes the policy accepted reach the Decision Process")
}

// TestRFC4271OverlappingRouteRejectedByPolicyIsNotConsidered is the other
// polarity: the policy accepts the /8 and rejects the /24.
//
// VALIDATES: only the /8 is dispatched to the RIB plugin as NLRI, and the
// UPDATE dispatched for the /24 the policy rejected carries no NLRI and
// withdraws the /24, so the rejected route never reaches the Decision Process
// as a route, and the /8 is still considered although a more specific route
// overlapping it arrived.
// PREVENTS: a Decision Process fed by the overlap rather than by the configured
// acceptance policy (the rejected route considered anyway, or the accepted one
// displaced by it), and a rejection that leaves a /24 the peer sent earlier in
// service.
//
// RFC requirement: RFC4271-9.2-4 negative -- when the configured import policy rejects the more specific of two overlapping routes (10.1.0.0/24) and accepts the less specific (10.0.0.0/8), only 10.0.0.0/8 is dispatched to the RIB plugin as NLRI, and the UPDATE dispatched for 10.1.0.0/24 carries no NLRI and withdraws 10.1.0.0/24: the rejected route is not considered by the Decision Process.
func TestRFC4271OverlappingRouteRejectedByPolicyIsNotConsidered(t *testing.T) {
	dispatched := receiveOverlappingUpdates(t, func(input rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
		if answerFieldsContain(input, "10.1.0.0/24") {
			return rpc.FilterUpdateOutput{Action: rpc.FilterReject}
		}
		return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
	})

	// The rejected /24 is dispatched as its withdrawal, not dropped. RFC 4271
	// Section 9: "if the NLRI of the new route is identical to the one the route
	// currently has stored in the Adj-RIB-In, then the new route SHALL replace
	// the older route in the Adj-RIB-In, thus implicitly withdrawing the older
	// route from service." The old expectation, a single dispatch holding only
	// the /8, asserted the defect: the RIB plugin was never told that a /24 the
	// peer sent earlier had been replaced, so that version stayed selectable.
	assert.Equal(t, []overlapDispatch{
		{nlri: overlapLessSpecific},
		{withdrawn: overlapMoreSpecific},
	}, dispatched,
		"only the route the acceptance policy accepted reaches the Decision Process as NLRI; the rejected one is dispatched only as its withdrawal")
}
