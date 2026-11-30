//go:build linux

// Design: docs/architecture/l2tp/subscriber-session-model.md -- one subscriber session-down per ended network lifetime
// Related: subscriber_lifetime_linux_test.go -- an LCP-down ends the network lifetime and keeps the SID
package pppoe

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/l2tp"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	subevents "github.com/ze-software/ze/internal/component/l2tp/subscriber/events"
)

// VALIDATES: after an LCP-down withdrew the first network lifetime, LCP opens
// again and the replacement lifetime's address requests are answered; the
// session then ends before any NCP of it completes, and that end publishes the
// subscriber session-down the pool releases those addresses on.
// PREVENTS: the one-session-down-per-lifetime rule (onSessionDown) suppressing
// the session-down a reopened lifetime owes, which would leave the pool
// holding an address for a subscriber that is gone.
func TestPPPoEReopenedLifetimeEndPublishesSessionDown(t *testing.T) {
	const ifIndex = 432
	bus := newRecordBus()
	sub := newTestSubsystem(t, bus, ifIndex)
	server := sub.servers[ifIndex]
	peerMAC := [EthALen]byte{2, 0, 0, 0, 4, 32}
	sid, _ := newPADTSessionWithIdentity(t, server, peerMAC, "ppp44")
	transport := server.sessions.Lookup(sid)
	transport.IfName = "eth0"
	id := pppoeSessionID(ifIndex, sid)
	t.Cleanup(func() { subscriber.DefaultRegistry.Remove(id) })
	t.Cleanup(func() { l2tp.ClearSessionMetadata(subscriber.SessionID(subscriber.AccessPPPoE, uint64(ifIndex), sid)) })
	server.sendFrameFn = func([]byte) {}
	var down []subscriber.Session
	subevents.SessionDown.Subscribe(bus, func(p *subevents.SessionDownPayload) {
		down = append(down, p.Session)
	})

	owner := fixtureCurrentStart(t, server, transport, &fixtureCurrentStartConfig{method: ppp.AuthMethodCHAPMD5, dual: true})
	owner.authenticate(t, &fixtureCurrentAuthConfig{username: "old-user"})
	first := ppp.EventSessionIPAssigned{
		TunnelID: ifIndex, SessionID: sid, Family: ppp.AddressFamilyIPv4, Username: "old-user",
		Peer: netip.MustParseAddr("192.0.2.45"),
	}
	owner.allocate(t, first)
	sub.handlePPPEvent(owner.assigned(t, first))
	sub.handlePPPEvent(owner.restart(t))
	require.Len(t, down, 1, "the LCP-down must withdraw the first network lifetime")
	require.Equal(t, id, down[0].ID)

	sub.handlePPPEvent(owner.reopen(t))
	owner.authenticate(t, &fixtureCurrentAuthConfig{username: "new-user"})
	owner.allocate(t, first)
	sub.handlePPPEvent(owner.down(t))
	require.Len(t, down, 2, "the end of a reopened lifetime whose address requests were answered must publish its session-down")
	require.Equal(t, id, down[1].ID, "the session-down must name the subscriber the pool released")
	tunnelID, sessionID := down[1].PPPKey()
	require.Equal(t, uint16(ifIndex), tunnelID)
	require.Equal(t, sid, sessionID)
}
