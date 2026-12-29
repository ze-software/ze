// Design: docs/architecture/l2tp/bng-5-pppoe.md -- operator PPPoE session teardown
package pppoe

import (
	"context"
	"net"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	subevents "github.com/ze-software/ze/internal/component/l2tp/subscriber/events"
)

func seedClearFixture(t *testing.T, sub *Subsystem, ifIndex int, ifName string, sid uint16, user, addr string) (*fixtureCurrentPPP, *atomic.Int32) {
	t.Helper()
	if _, exists := sub.servers[ifIndex]; !exists {
		sub.servers[ifIndex] = &InterfaceServer{
			ifName:   ifName,
			ifIndex:  ifIndex,
			sessions: newSessionTable(ifName, 0),
			acName:   "ze-test",
			discFD:   -1,
			logger:   sub.logger,
		}
	}
	srv := sub.servers[ifIndex]
	var padts atomic.Int32
	srv.sendFrameFn = func([]byte) { padts.Add(1) }
	mac := net.HardwareAddr{0xaa, 0xbb, 0xcc, 0xdd, byte(ifIndex), byte(sid)}
	if err := srv.sessions.Add(&Session{SID: sid, MAC: mac, IfName: ifName, Opened: fixtureOpened(t, "ppp-clr-"+ifName)}); err != nil {
		t.Fatal(err)
	}
	id := pppoeSessionID(ifIndex, sid)
	owner := fixtureCurrentStart(t, srv, srv.sessions.Lookup(sid), &fixtureCurrentStartConfig{method: ppp.AuthMethodNone, dual: false})
	owner.authenticate(t, &fixtureCurrentAuthConfig{username: user})
	sub.handlePPPEvent(owner.up(t))
	reg, ok := subscriber.DefaultRegistry.Get(id)
	if !ok {
		t.Fatal("missing registry entry")
	}
	reg.Username = user
	if addr != "" {
		reg.IPv4Addr = netip.MustParseAddr(addr)
	}
	subscriber.DefaultRegistry.Add(&reg)
	t.Cleanup(func() { subscriber.DefaultRegistry.Remove(id) })
	return owner, &padts
}

func TestClearSessionByIDUserAndAddress(t *testing.T) {
	t.Run("clear by id with interface disambiguates shared sid", func(t *testing.T) {
		bus := newRecordBus()
		sub := newTestSubsystem(t, bus, 61)
		sub.servers[61].ifName = "eth0"
		owner0, padt0 := seedClearFixture(t, sub, 61, "eth0", 7, "alice", "192.0.2.10")
		owner1, _ := seedClearFixture(t, sub, 62, "eth1", 7, "bob", "192.0.2.11")
		defer owner1.session.Attempt.Cancel()

		downs := make(chan *subevents.SessionDownPayload, 2)
		subevents.SessionDown.Subscribe(bus, func(p *subevents.SessionDownPayload) { downs <- p })

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		// Omitting interface when two interfaces share sid=7 refuses with disambiguation fixes.
		_, err := sub.ClearSessionByID(ctx, 7, "", l2tpevents.TerminateCauseAdminReset, "ambiguous")
		if err == nil || !strings.Contains(err.Error(), "clear pppoe session id 7 interface eth0") || !strings.Contains(err.Error(), "clear pppoe session id 7 interface eth1") {
			t.Fatalf("expected ambiguity refusal naming both interfaces, got %v", err)
		}

		// Clearing eth0 sid=7 ends eth0 and leaves eth1 untouched.
		done := make(chan error, 1)
		var res ClearResult
		go func() {
			var clearErr error
			res, clearErr = sub.ClearSessionByID(ctx, 7, "eth0", l2tpevents.TerminateCauseAdminReset, "maintenance")
			done <- clearErr
		}()
		down := <-owner0.driver.EventsOut()
		downEv, ok := down.(ppp.EventSessionDown)
		if !ok {
			t.Fatalf("expected EventSessionDown, got %T", down)
		}
		sub.handlePPPEvent(downEv)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if res.SID != 7 || res.Interface != "eth0" || res.Reason != "maintenance" {
			t.Fatalf("unexpected ClearResult: %+v", res)
		}
		if padt0.Load() != 1 {
			t.Fatalf("expected 1 PADT, got %d", padt0.Load())
		}
		pub := <-downs
		if pub.Cause != l2tpevents.TerminateCauseAdminReset {
			t.Fatalf("cause = %v, want Admin Reset", pub.Cause)
		}
		if sub.servers[62].sessions.Lookup(7) == nil {
			t.Fatal("eth1 sid=7 was removed unexpectedly")
		}
	})

	t.Run("clear by user and address", func(t *testing.T) {
		bus := newRecordBus()
		sub := newTestSubsystem(t, bus, 63)
		sub.servers[63].ifName = "eth2"
		ownerUser, _ := seedClearFixture(t, sub, 63, "eth2", 8, "charlie@example.net", "192.0.2.20")
		ownerAddr, _ := seedClearFixture(t, sub, 64, "eth3", 9, "dave@example.net", "192.0.2.21")

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		doneUser := make(chan error, 1)
		go func() {
			_, err := sub.ClearSessionByUser(ctx, "charlie@example.net", l2tpevents.TerminateCauseAdminReset, "user-clear")
			doneUser <- err
		}()
		downUser, ok := (<-ownerUser.driver.EventsOut()).(ppp.EventSessionDown)
		if !ok {
			t.Fatal("expected EventSessionDown for cleared user")
		}
		sub.handlePPPEvent(downUser)
		if err := <-doneUser; err != nil {
			t.Fatal(err)
		}

		doneAddr := make(chan error, 1)
		go func() {
			_, err := sub.ClearSessionByAddress(ctx, netip.MustParseAddr("192.0.2.21"), l2tpevents.TerminateCauseAdminReset, "addr-clear")
			doneAddr <- err
		}()
		downAddr, ok := (<-ownerAddr.driver.EventsOut()).(ppp.EventSessionDown)
		if !ok {
			t.Fatal("expected EventSessionDown for cleared address")
		}
		sub.handlePPPEvent(downAddr)
		if err := <-doneAddr; err != nil {
			t.Fatal(err)
		}

		if _, err := sub.ClearSessionByID(ctx, 999, "", 0, ""); err == nil {
			t.Fatal("clearing absent sid succeeded")
		}
		if _, err := sub.ClearSessionByUser(ctx, "nobody", 0, ""); err == nil {
			t.Fatal("clearing absent user succeeded")
		}
		if _, err := sub.ClearSessionByAddress(ctx, netip.MustParseAddr("192.0.2.99"), 0, ""); err == nil {
			t.Fatal("clearing absent address succeeded")
		}
	})

	t.Run("clear by id terminates relayed non-transferred session without blocking", func(t *testing.T) {
		bus := newRecordBus()
		sub := newTestSubsystem(t, bus, 65)
		srv := sub.servers[65]
		srv.ifName = "eth4"
		var padts atomic.Int32
		srv.sendFrameFn = func([]byte) { padts.Add(1) }

		opened := fixtureOpened(t, "ppp-clr-relay")
		mac := net.HardwareAddr{0xaa, 0xbb, 0xcc, 0xdd, 65, 10}
		if err := srv.sessions.Add(&Session{
			SID:           10,
			MAC:           mac,
			IfName:        "eth4",
			SubscriberID:  pppoeSessionID(65, 10),
			AccessIfIndex: 65,
			State:         StateSession,
			Opened:        opened,
		}); err != nil {
			t.Fatal(err)
		}
		if relay := srv.beginServiceRelay(10, opened); relay == nil {
			t.Fatal("beginServiceRelay returned nil")
		}

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		res, err := sub.ClearSessionByID(ctx, 10, "eth4", l2tpevents.TerminateCauseAdminReset, "relay-clear")
		if err != nil {
			t.Fatalf("ClearSessionByID on relayed session failed: %v", err)
		}
		if res.SID != 10 || res.Interface != "eth4" {
			t.Fatalf("unexpected ClearResult: %+v", res)
		}
		if padts.Load() != 1 {
			t.Fatalf("expected 1 PADT, got %d", padts.Load())
		}
		if srv.sessions.Lookup(10) != nil {
			t.Fatal("relayed session still in table after clear")
		}
	})
}
