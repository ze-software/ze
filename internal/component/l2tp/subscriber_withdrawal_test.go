// Design: docs/architecture/l2tp/subscriber-session-model.md -- one subscriber session-down per ended network lifetime
// Related: subscriber_lifetime_linux_test.go -- an LCP-down ends the network lifetime and keeps the transport
// Related: session_event_order_test.go -- the reactor, bus and tunnel fixtures used here

package l2tp

import (
	"log/slog"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	subevents "github.com/ze-software/ze/internal/component/l2tp/subscriber/events"
)

// withdrawalChain is a reactor, the subscriber bridge and the readers that
// record what each of the two session-down topics published.
type withdrawalChain struct {
	reactor  *l2tpReactor
	registry *subscriber.Registry
	// transport holds NetworkWithdrawn of every (l2tp, session-down), in order.
	transport []bool
	// down holds the session of every (subscriber, session-down), in order.
	down []subscriber.Session
}

func newWithdrawalChain(t *testing.T) *withdrawalChain {
	t.Helper()
	bus := newSessionOrderBus()
	chain := &withdrawalChain{registry: subscriber.NewRegistry()}
	bridge := newSubscriberBridge(chain.registry, bus, slog.Default())
	t.Cleanup(bridge.stop)
	l2tpevents.SessionDown.Subscribe(bus, func(p *l2tpevents.SessionDownPayload) {
		chain.transport = append(chain.transport, p.NetworkWithdrawn)
	})
	subevents.SessionDown.Subscribe(bus, func(p *subevents.SessionDownPayload) {
		chain.down = append(chain.down, p.Session)
	})
	chain.reactor = newReactorForEventOrder(t, bus)
	insertEstablishedTunnel(t, chain.reactor, orderTestTID, 22, orderTestPeer, orderTestSession(orderTestSID, "ppp7"))
	return chain
}

func (chain *withdrawalChain) holdsSession() bool {
	r := chain.reactor
	r.tunnelsMu.Lock()
	defer r.tunnelsMu.Unlock()
	return r.tunnelsByLocalID[orderTestTID].lookupSession(orderTestSID) != nil
}

// VALIDATES: an L2TP session whose LCP-down ended its network lifetime, and
// which then ends with LCP not opened again, publishes one subscriber
// session-down: the LCP-down's. Its removal still publishes the (l2tp,
// session-down) the transport readers key their cleanup on.
// PREVENTS: the subscriber bridge building a bare session on the registry
// miss of the removal's down and publishing a second subscriber session-down
// for a network lifetime the LCP-down already ended.
//
// Method: the actual PPP driver establishes the session through the reactor
// and the bridge; the peer's Terminate-Request yields the LCP-down, then the
// terminal session-down.
//
// MUTATION: remove the NetworkWithdrawn return from
// subscriberBridge.onSessionDown (subscriber_bridge.go): the removal's down
// is published as a second, bare subscriber session-down.
func TestL2TPEndedLifetimePublishesOneSubscriberSessionDown(t *testing.T) {
	chain := newWithdrawalChain(t)
	r := chain.reactor
	wire := newCurrentCoreWire(t, r, &currentCoreSessionIDs{tunnelID: orderTestTID, sessionID: orderTestSID})
	id := wire.startSession.SubscriberID

	r.handlePPPEvent(wire.assignment)
	r.handlePPPEvent(wire.nextUp(t))
	_, registered := chain.registry.Get(id)
	require.True(t, registered, "the established session must be a registered subscriber")

	withdrawal := wire.beginTerminate(t)
	require.True(t, withdrawal.NetworkPhase)
	r.handlePPPEvent(withdrawal)
	require.Len(t, chain.down, 1, "the LCP-down must publish the network lifetime's subscriber session-down")
	require.Equal(t, id, chain.down[0].ID)
	require.Equal(t, netip.MustParseAddr("192.0.2.7"), chain.down[0].IPv4Addr)
	require.True(t, chain.holdsSession(), "the LCP-down must keep the transport")

	r.handlePPPEvent(wire.finishTerminate(t))
	require.False(t, chain.holdsSession(), "the terminal session-down must remove the session")
	require.Equal(t, []bool{false, true}, chain.transport,
		"the removal must still publish its (l2tp, session-down), marked as following the LCP-down's")
	require.Len(t, chain.down, 1,
		"one ended network lifetime must publish one subscriber session-down, not a second for the session's removal")
}

// VALIDATES: after an LCP-down withdrew the first network lifetime, LCP opens
// again; the session then ends before any NCP of the replacement lifetime
// completes, and that end publishes the subscriber session-down the pool
// releases an address requested under the reopened LCP on.
// PREVENTS: the one-session-down-per-lifetime rule suppressing the
// session-down a reopened lifetime owes, which would leave the pool holding
// an address for a subscriber that is gone.
//
// Method: the peer restarts LCP before the session is established, the
// reactor receives the withdrawal and the reopened LCP-up, and an operator
// clear then ends the session while the registry holds no subscriber.
//
// MUTATION: remove the networkWithdrawn clear from handleLCPUp
// (reactor_kernel.go): the clear publishes no second subscriber session-down.
func TestL2TPReopenedLifetimeEndPublishesSessionDown(t *testing.T) {
	chain := newWithdrawalChain(t)
	r := chain.reactor
	wire := newCurrentCoreDualStackWire(t, r, &currentCoreSessionIDs{tunnelID: orderTestTID, sessionID: orderTestSID})
	id := wire.startSession.SubscriberID

	r.handlePPPEvent(wire.assignment)
	withdrawal := wire.beginRestart(t)
	require.True(t, withdrawal.NetworkPhase)
	r.handlePPPEvent(withdrawal)
	require.Len(t, chain.down, 1, "the LCP-down must withdraw the first network lifetime")
	require.Equal(t, id, chain.down[0].ID)

	wire.finishRestart(t)
	r.handlePPPEvent(wire.opened)
	_, registered := chain.registry.Get(id)
	require.False(t, registered, "no NCP of the reopened lifetime completed, so the registry holds no subscriber")

	require.NoError(t, r.teardownSessionOnTunnel(orderTestTID, orderTestSID))
	require.Equal(t, []bool{false, false}, chain.transport,
		"a reopened LCP must clear the withdrawn-network mark the removal's down carries")
	require.Len(t, chain.down, 2, "the end of a reopened lifetime must publish its subscriber session-down")
	require.Equal(t, id, chain.down[1].ID, "the session-down must name the subscriber the pool releases")
	tunnelID, sessionID := chain.down[1].PPPKey()
	require.Equal(t, orderTestTID, tunnelID)
	require.Equal(t, orderTestSID, sessionID)
}
