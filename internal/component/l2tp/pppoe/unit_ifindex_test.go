// Design: docs/architecture/l2tp/bng-5-pppoe.md -- PPPoE original created unit ifindex propagation

package pppoe

import (
	"net"
	"testing"

	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	subevents "github.com/ze-software/ze/internal/component/l2tp/subscriber/events"
)

// VALIDATES: PPPoE subscriberSession and onSessionUp preserve the created PPP
// unit's immutable NativeIndex in subscriber.Session.PppIfIndex and publish it
// on subevents.SessionUp.
func TestPPPoESessionUpPropagatesPppIfIndex(t *testing.T) {
	const (
		ifIndex = 17
		sid     = uint16(9)
		unitIdx = uint32(77)
	)
	bus := newRecordBus()
	sub := newTestSubsystem(t, bus, ifIndex)
	server := sub.servers[ifIndex]
	id := pppoeSessionID(ifIndex, sid)
	t.Cleanup(func() { subscriber.DefaultRegistry.Remove(id) })

	handle := &fixtureSessionHandle{identity: ppp.SessionIdentity{InterfaceName: "ppp77", NativeIndex: unitIdx}}
	opened, err := dataplane.NewOpenedSession(&fixtureFrames{}, handle, fixtureEmptyTransport{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = opened.Dataplane().Close(); _ = opened.CloseTransport() })

	mac := net.HardwareAddr{0xaa, 0xbb, 0xcc, 0xdd, 0xee, byte(ifIndex)}
	if err := server.sessions.Add(&Session{SID: sid, SubscriberID: id, AccessIfIndex: ifIndex, MAC: mac, IfName: "eth0", Opened: opened}); err != nil {
		t.Fatalf("seed session table: %v", err)
	}

	var published *subevents.SessionUpPayload
	subevents.SessionUp.Subscribe(bus, func(p *subevents.SessionUpPayload) {
		published = p
	})

	owner := fixtureCurrentStart(t, server, server.sessions.Lookup(sid), &fixtureCurrentStartConfig{method: ppp.AuthMethodNone})
	owner.authenticate(t, &fixtureCurrentAuthConfig{username: ""})
	sub.handlePPPEvent(owner.up(t))

	if published == nil {
		t.Fatal("subscriber session-up event not published")
	}
	if published.Session.PppInterface != "ppp77" {
		t.Fatalf("published PppInterface = %q, want ppp77", published.Session.PppInterface)
	}
	if published.Session.PppIfIndex != unitIdx {
		t.Fatalf("published PppIfIndex = %d, want %d", published.Session.PppIfIndex, unitIdx)
	}

	regSess, ok := subscriber.DefaultRegistry.Get(id)
	if !ok {
		t.Fatal("session missing from subscriber registry")
	}
	if regSess.PppIfIndex != unitIdx {
		t.Fatalf("registry PppIfIndex = %d, want %d", regSess.PppIfIndex, unitIdx)
	}
}
