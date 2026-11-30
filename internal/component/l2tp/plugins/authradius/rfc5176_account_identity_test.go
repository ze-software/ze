package l2tpauthradius

import (
	"testing"

	"github.com/ze-software/ze/internal/component/l2tp"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	"github.com/ze-software/ze/internal/component/radius"
	"github.com/ze-software/ze/internal/core/subscriberid"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// coaIncarnationFixture publishes the same live tuple through the subscriber
// registry and the L2TP snapshot, with the exact full accounting id of its new
// incarnation. The real shaper owns the snapshot's PPP interface.
func coaIncarnationFixture(t *testing.T) (string, []byte, *coaApplyBackend) {
	t.Helper()
	addr, secret, backend := coaAppliedFixture(t)
	session, found := subscriber.DefaultRegistry.LookupByAcctSessionID("10-20-1")
	if !found {
		t.Fatal("fixture has no live subscriber")
	}
	if !subscriber.DefaultRegistry.SetAcctSessionID(session.ID, "10-20-new") {
		t.Fatal("fixture subscriber left the registry")
	}
	service := oneSessionService(t)
	service.snap.Tunnels[0].Sessions[0].Birth = session.L2TPBirth
	service.snap.Tunnels[0].Sessions[0].SubscriberID = session.ID
	service.snap.Tunnels[0].Sessions[0].PppInterface = session.PppInterface
	l2tp.PublishService(service)
	return addr, secret, backend
}

// TestCoAOldAccountingIdentityCannotSelectNewIncarnation sends a signed request
// whose numeric tuple and other selectors match a live session but whose full
// accounting id belongs to its old incarnation. The snapshot fallback must not
// reinterpret that complete id as a tuple prefix.
// RFC requirement: RFC5176-3.3-1 negative -- an old complete accounting id cannot
// select the live registry and L2TP snapshot's new incarnation of the same
// numeric tuple: signed CoA-NAK 503 leaves both backend rate directions unchanged.
func TestCoAOldAccountingIdentityCannotSelectNewIncarnation(t *testing.T) {
	addr, secret, backend := coaIncarnationFixture(t)
	response := sendAppliedCoA(t, addr, radius.CodeCoARequest, secret, []radius.Attr{
		{Type: radius.AttrAcctSessionID, Value: radius.AttrString("10-20-old")},
		{Type: radius.AttrUserName, Value: radius.AttrString("alice")},
		{Type: radius.AttrNASPort, Value: radius.AttrUint32(20)},
		{Type: radius.AttrFilterID, Value: radius.AttrString("20mbit")},
	})
	wantNAK(t, response, radius.CodeCoANAK, radius.ErrorCauseSessionNotFound)
	wantCoAInitialRate(t, backend)
	qos, err := backend.ListQdiscs("ppp-coa-apply")
	if err != nil {
		t.Fatal(err)
	}
	if qos.Ingress.RateBps != 5_000_000 {
		t.Errorf("old accounting identity changed the upload policer: %+v", qos.Ingress)
	}
}

// TestDisconnectOldAccountingIdentityCannotTerminateNewIncarnation keeps the
// same exact-identity guard on Disconnect's L2TP snapshot route.
// RFC requirement: RFC5176-3.3-1 negative -- an old complete accounting id cannot
// terminate the new incarnation of the same L2TP tuple: signed Disconnect-NAK 503
// leaves the actual session teardown count at zero.
func TestDisconnectOldAccountingIdentityCannotTerminateNewIncarnation(t *testing.T) {
	addr, secret, backend := coaIncarnationFixture(t)
	service, valid := l2tp.LookupService().(*fakeL2TPService)
	if !valid {
		t.Fatal("fixture has no published L2TP snapshot")
	}
	response := sendAppliedCoA(t, addr, radius.CodeDisconnectRequest, secret, []radius.Attr{
		{Type: radius.AttrAcctSessionID, Value: radius.AttrString("10-20-old")},
		{Type: radius.AttrUserName, Value: radius.AttrString("alice")},
		{Type: radius.AttrNASPort, Value: radius.AttrUint32(20)},
	})
	wantNAK(t, response, radius.CodeDisconnectNAK, radius.ErrorCauseSessionNotFound)
	wantCoAInitialRate(t, backend)
	if got := service.teardowns.Load(); got != 0 {
		t.Errorf("old accounting identity terminated %d current sessions", got)
	}
}

// TestCoALiveAccountingIdentityStillApplies proves the exact current identity
// can select the same live tuple and install the requested rate.
func TestCoALiveAccountingIdentityStillApplies(t *testing.T) {
	addr, secret, backend := coaIncarnationFixture(t)
	response := sendAppliedCoA(t, addr, radius.CodeCoARequest, secret, []radius.Attr{
		{Type: radius.AttrAcctSessionID, Value: radius.AttrString("10-20-new")},
		{Type: radius.AttrUserName, Value: radius.AttrString("alice")},
		{Type: radius.AttrNASPort, Value: radius.AttrUint32(20)},
		{Type: radius.AttrFilterID, Value: radius.AttrString("20mbit")},
	})
	if response.Code != radius.CodeCoAACK {
		t.Fatalf("live accounting identity response: got %d, want CoA-ACK", response.Code)
	}
	qos, err := backend.ListQdiscs("ppp-coa-apply")
	if err != nil {
		t.Fatal(err)
	}
	if qos.Qdisc.RateBps != 20_000_000 {
		t.Errorf("live identity ACK lacks the requested rate: %+v", qos.Qdisc)
	}
}

// TestCoAIssuedAccountingIdentitySelectsL2TPSession records the complete id the
// accountant issued on the session's registry entry, as acct.go does before the
// Start, and names the session by it with User-Name and NAS-Port.
// RFC requirement: RFC5176-3.3-1 positive -- the complete issued id the
// registry entry holds, User-Name and NAS-Port select a live L2TP session;
// signed CoA-ACK accompanies an installed 20M download rate.
func TestCoAIssuedAccountingIdentitySelectsL2TPSession(t *testing.T) {
	addr, secret, backend := coaIncarnationFixture(t)
	seedCoAAccountingIdentity(t, l2tp.LookupService().Snapshot().Tunnels[0].Sessions[0].Birth,
		10, 20, "alice", "10-20-radius-current")
	response := sendAppliedCoA(t, addr, radius.CodeCoARequest, secret, []radius.Attr{
		{Type: radius.AttrAcctSessionID, Value: radius.AttrString("10-20-radius-current")},
		{Type: radius.AttrUserName, Value: radius.AttrString("alice")},
		{Type: radius.AttrNASPort, Value: radius.AttrUint32(20)},
		{Type: radius.AttrFilterID, Value: radius.AttrString("20mbit")},
	})
	if response.Code != radius.CodeCoAACK {
		t.Fatalf("issued accounting identity response: got %d, want CoA-ACK", response.Code)
	}
	qos, err := backend.ListQdiscs("ppp-coa-apply")
	if err != nil {
		t.Fatal(err)
	}
	if qos.Qdisc.RateBps != 20_000_000 {
		t.Errorf("issued identity ACK lacks the requested rate: %+v", qos.Qdisc)
	}
}

// seedCoAAccountingIdentity records an explicit complete issued id for the L2TP
// session birth names, as production does: the L2TP bridge holds a registry
// entry for the session (made here when the fixture has none) and the
// accountant records the id it issued on that entry through
// Registry.SetAcctSessionID. The entry's ID is the session's subscriber ID, an
// L2TP Birth's text, which the fixture snapshot rows carry as SubscriberID.
// Cleanup restores the entry's previous id, or removes the entry it made. It
// never teaches production to derive an id from a tuple.
func seedCoAAccountingIdentity(t *testing.T, birth subscriberid.L2TPBirth, tunnelID, sessionID uint16, username, acctSessID string) {
	t.Helper()
	if !birth.IsValid() {
		t.Fatal("a seeded L2TP accounting identity needs the session's Birth")
	}
	registry := subscriber.DefaultRegistry
	id := birth.String()
	previous, held := registry.Get(id)
	if !held {
		registry.Add(&subscriber.Session{
			ID: id, AccessType: subscriber.AccessL2TP, L2TPBirth: birth, State: subscriber.StateActive,
			TunnelID: tunnelID, SessionID: sessionID, Username: username,
		})
	}
	// The accountant issues each id once, so production never holds two live
	// entries with one id. An earlier fixture's entry still holding it stands
	// for a session whose accounting ended: clear it, or LookupByAcctSessionID
	// answers either entry in map order. Each pass clears one entry, so the
	// loop ends within the registry's size.
	for {
		holder, found := registry.LookupByAcctSessionID(acctSessID)
		if !found {
			break
		}
		registry.SetAcctSessionID(holder.ID, "")
	}
	if !registry.SetAcctSessionID(id, acctSessID) {
		t.Fatalf("registry lost the entry of %s before its issued id was recorded", id)
	}
	t.Cleanup(func() {
		if !held {
			registry.Remove(id)
			return
		}
		registry.SetAcctSessionID(id, previous.AcctSessionID)
	})
}

// retireCoAServiceAccounting removes the registry entry of every session the
// service holds, as the L2TP bridge does when a session ends. A fixture that
// publishes one service after another inside one test MUST call it before the
// next service is seeded: seedCoAAccountingIdentity's cleanup runs only when
// the test ends, and two live entries holding one issued id make
// Registry.LookupByAcctSessionID answer either, which production never
// produces because the accountant issues each id once.
func retireCoAServiceAccounting(service l2tp.Service) {
	snapshot := service.Snapshot()
	for i := range snapshot.Tunnels {
		for j := range snapshot.Tunnels[i].Sessions {
			subscriber.DefaultRegistry.Remove(snapshot.Tunnels[i].Sessions[j].SubscriberID)
		}
	}
}

// seedCoAServiceAccounting supplies the explicit complete ids used by the
// legacy socket fixtures, including Disconnect fixtures that need no shaper.
// The snapshots alone never supply this authority to production code.
func seedCoAServiceAccounting(t *testing.T) {
	t.Helper()
	service := l2tp.LookupService()
	if service == nil {
		return
	}
	snapshot := service.Snapshot()
	for i := range snapshot.Tunnels {
		for j := range snapshot.Tunnels[i].Sessions {
			session := &snapshot.Tunnels[i].Sessions[j]
			var id textbuf.Buffer
			seedCoAAccountingIdentity(t, session.Birth, snapshot.Tunnels[i].LocalTID, session.LocalSID, session.Username,
				id.Uint16(snapshot.Tunnels[i].LocalTID).Byte('-').Uint16(session.LocalSID).Str("-1").String())
		}
	}
}
