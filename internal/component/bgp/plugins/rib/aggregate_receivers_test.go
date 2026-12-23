// Design: docs/architecture/plugin/rib-storage-design.md -- which peers take aggregates from this RIB
// Related: aggregate_peers.go -- takesAggregates, aggregateSends
// Related: rib.go -- applyPeerTransitionLocked records an attached observer
//
// VALIDATES: a live change sends the aggregate to no attached observer and to no
// peer with `rib from disable`, and withdraws it from one that still holds it,
// on both state rails.
// PREVENTS: a peer whose configuration takes no routes from the RIB being sent
// the aggregate when a contributor changes.

package rib

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	bgpformat "github.com/ze-software/ze/internal/component/bgp/format"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// aggReceiverState is one peer state event, delivered on either rail.
type aggReceiverState struct {
	owner, session uint64
	addr           netip.Addr
	state          rpc.SessionState
	reason         string
	ribFromDisable bool
}

const aggReceiverAS uint32 = 65050

func (s aggReceiverState) structured(_ *testing.T, r *RIBManager) {
	r.handleStructuredState(&rpc.StructuredEvent{
		EventType: rpc.EventKindState, State: s.state, Reason: s.reason, PeerAddress: s.addr.String(), PeerOwner: s.owner,
		ConnectionID: s.session, DestinationSession: s.session, RIBFromDisable: s.ribFromDisable,
		PeerAS: rpc.RemoteASOf(aggReceiverAS), LocalAS: aggTestLocalAS,
	})
}

func (s aggReceiverState) event(t *testing.T) *Event {
	t.Helper()
	info := plugin.PeerInfo{
		PeerOwner: s.owner, DestinationSession: s.session, Address: s.addr, AddressStr: s.addr.String(),
		LocalAddress: netip.MustParseAddr("192.0.2.254"), LocalAS: aggTestLocalAS,
		PeerAS: rpc.RemoteASOf(aggReceiverAS), RIBFromDisable: s.ribFromDisable,
	}
	return mustParseEvent(t, string(bgpformat.AppendStateChange(nil, &info, s.state, s.reason, nil, plugin.EncodingJSON)))
}

func (s aggReceiverState) text(t *testing.T, r *RIBManager) {
	t.Helper()
	r.handleState(s.event(t))
}

var aggReceiverRails = map[string]func(aggReceiverState, *testing.T, *RIBManager){
	"structured": aggReceiverState.structured,
	"text":       aggReceiverState.text,
}

// Every peer sends an UPDATE between its up and the change, because an UPDATE
// replaces the peer's metadata.
// Fails when aggregateSends does not ask takesAggregates, when
// applyPeerTransitionLocked does not record the observer, and when
// copyRefreshSessionLocked does not carry the record over an UPDATE.
func TestAggregateChangeIsSentOnlyToPeersThatTakeRoutes(t *testing.T) {
	for rail, deliver := range aggReceiverRails {
		t.Run(rail, func(t *testing.T) {
			r, _, _, log := newAggregatePeerTestRIB(t)
			ordinary, observer, disabled := netip.MustParseAddr("192.0.2.20"), netip.MustParseAddr("192.0.2.21"), netip.MustParseAddr("192.0.2.22")
			for _, up := range []aggReceiverState{
				{owner: 20, session: 1, addr: ordinary, state: rpc.SessionStateUp},
				{owner: 21, session: 1, addr: observer, state: rpc.SessionStateUp, reason: rpc.ReasonAttached},
				{owner: 22, session: 1, addr: disabled, state: rpc.SessionStateUp, ribFromDisable: true},
			} {
				deliver(up, t, r)
				r.peerMu.Lock()
				r.updatePeerMetadata(up.event(t), up.addr, aggReceiverAS)
				r.peerMu.Unlock()
			}

			contribute(t, r, aggTestContributor, aggTestPeerAS)
			verbs := log.verbs()
			require.Equal(t, []string{"add"}, verbs[ordinary.String()])
			require.NotContains(t, verbs, observer.String(), "an attached observer was sent the aggregate")
			require.NotContains(t, verbs, disabled.String(), "a peer with rib from disable was sent the aggregate")
		})
	}
}

// The peer was sent the aggregate in its first session and takes no routes in
// its second one.
// Fails when aggregateSends does not ask takesAggregates: the peer then counts
// as a holder that is still owed the aggregate, and is told nothing.
func TestAggregateChangeWithdrawsFromAPeerThatNoLongerTakesRoutes(t *testing.T) {
	peer := netip.MustParseAddr("192.0.2.20")
	for name, second := range map[string]aggReceiverState{
		"an attached observer": {reason: rpc.ReasonAttached},
		"rib from disable":     {ribFromDisable: true},
	} {
		for rail, deliver := range aggReceiverRails {
			t.Run(name+"/"+rail, func(t *testing.T) {
				r, _, _, log := newAggregatePeerTestRIB(t)
				deliver(aggReceiverState{owner: 20, session: 1, addr: peer, state: rpc.SessionStateUp}, t, r)
				contribute(t, r, aggTestContributor, aggTestPeerAS)
				require.Equal(t, []string{"add"}, log.verbs()[peer.String()])
				deliver(aggReceiverState{owner: 20, session: 1, addr: peer, state: rpc.SessionStateDown}, t, r)
				second.owner, second.session, second.addr, second.state = 20, 2, peer, rpc.SessionStateUp
				deliver(second, t, r)
				log.reset()

				contribute(t, r, aggTestSecond, aggTestPeerAS, 65020)
				require.Equal(t, []string{"del"}, log.verbs()[peer.String()])
				require.NotContains(t, r.aggregateHolders[aggTestPrefix], uint64(20))
			})
		}
	}
}
