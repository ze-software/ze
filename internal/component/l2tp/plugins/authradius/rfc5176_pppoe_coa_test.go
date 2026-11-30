// Design: docs/guide/l2tp.md -- confirmed, atomic dynamic authorization
// Related: coa_transaction.go -- confirmCoA, the owner transaction the CoA tests drive
// Related: coa_disconnect.go -- handleDisconnect and disconnectSubscriber, the PPPoE Disconnect route
// Related: coa_test.go -- the route fixture these tests share
// Related: coa_disconnect_test.go -- the fake PPPoE DisconnectHandler

package l2tpauthradius

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	subevents "github.com/ze-software/ze/internal/component/l2tp/subscriber/events"
	"github.com/ze-software/ze/internal/component/radius"
)

// VALIDATES: AC-4, AC-3 (D-3), RFC 5176 Section 2.3 -- a CoA-Request naming a
// live PPPoE session by its Acct-Session-Id reaches the real shaper owner by
// the session's canonical subscriber ID: a change the owner cannot apply is
// answered CoA-NAK 506 with the prior rate restored and no rate-change event,
// and the same change against a working backend is answered CoA-ACK only once
// the new rate is installed.
// PREVENTS: a PPPoE CoA whose owner had no record of the session, or whose
// failed apply still drew an ACK or notified observers.
// RFC requirement: RFC5176-2.3-5 negative -- a CoA-Request naming a live PPPoE
// session by its issued Acct-Session-Id, whose rate change the shaper owner
// cannot carry out because the backend refuses it, is answered CoA-NAK with
// Error-Cause 506.
// RFC requirement: RFC5176-2.3-6 negative -- after that CoA-NAK the requested
// change is not made: the PPPoE session's interface carries its prior 10000000
// bit/s rate again and no rate-change event was emitted.
func TestCoAUnappliedAnswersNAK(t *testing.T) {
	bus, backend, bridge := startCoARateOwner(t)
	var noticesMu sync.Mutex
	var notices []*subevents.SessionRateChangePayload
	bus.Subscribe(subevents.Namespace, subevents.SessionRateChangeEvent, func(payload any) {
		notice, ok := payload.(*subevents.SessionRateChangePayload)
		if !ok {
			t.Errorf("rate-change payload is %T", payload)
			return
		}
		noticesMu.Lock()
		defer noticesMu.Unlock()
		notices = append(notices, notice)
	})
	rateNotices := func() []*subevents.SessionRateChangePayload {
		noticesMu.Lock()
		defer noticesMu.Unlock()
		return append([]*subevents.SessionRateChangePayload(nil), notices...)
	}

	session := &subscriber.Session{
		ID:         subscriber.SessionID(subscriber.AccessPPPoE, 4, 9),
		AccessType: subscriber.AccessPPPoE, State: subscriber.StateActive,
		Username: "carol", PPPoESID: 9, AccessIfIndex: 4, AccessInterface: "eth4",
		PppInterface: "ppp-coa-pppoe",
	}
	if _, err := subevents.SessionUp.Emit(bus, &subevents.SessionUpPayload{Session: *session}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := subevents.SessionDown.Emit(bus, &subevents.SessionDownPayload{Session: *session}); err != nil {
			t.Error(err)
		}
	})
	if qos, _ := backend.ListQdiscs("ppp-coa-pppoe"); qos.Qdisc.RateBps != 10_000_000 {
		t.Fatalf("PPPoE session-up installed %+v, want the configured 10mbit", qos)
	}
	subscriber.DefaultRegistry.Add(session)
	t.Cleanup(func() { subscriber.DefaultRegistry.Remove(session.ID) })
	// The accountant records the id its Start carried; Add never takes one.
	if !subscriber.DefaultRegistry.SetAcctSessionID(session.ID, "4-9-1") {
		t.Fatal("fixture subscriber left the registry")
	}

	secret := []byte("test-coa-pppoe-unapplied")
	cl, err := newCoAListener(coaListenerConfig{
		AllowedSources: coaLoopbackSources(), DefaultSecret: secret, Bus: bus,
		Dispatch: func(ctx context.Context, command string, args []string, peer string) (string, json.RawMessage, error) {
			out, err := bridge.ExecuteCommand(ctx, "coa-pppoe", command, args, peer, nil)
			if err != nil {
				return "error", nil, err
			}
			return out.Status, out.Data, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cl.Close() })
	addr := cl.conn.LocalAddr().String()
	change := []radius.Attr{
		{Type: radius.AttrAcctSessionID, Value: radius.AttrString("4-9-1")},
		{Type: radius.AttrFilterID, Value: radius.AttrString("20mbit")},
	}

	backend.mu.Lock()
	backend.fail = true
	backend.mu.Unlock()
	wantNAK(t, sendAppliedCoA(t, addr, radius.CodeCoARequest, secret, change),
		radius.CodeCoANAK, radius.ErrorCauseResourcesUnavailable)
	if qos, _ := backend.ListQdiscs("ppp-coa-pppoe"); qos.Qdisc.RateBps != 10_000_000 {
		t.Fatalf("the unapplied CoA left %d installed, want the prior 10000000 restored", qos.Qdisc.RateBps)
	}
	if got := rateNotices(); len(got) != 0 {
		t.Fatalf("the unapplied CoA notified %d rate changes, want none", len(got))
	}

	backend.mu.Lock()
	backend.fail = false
	backend.mu.Unlock()
	resp := sendAppliedCoA(t, addr, radius.CodeCoARequest, secret, change)
	if resp.Code != radius.CodeCoAACK {
		t.Fatalf("the applicable PPPoE CoA answered %d, want CoA-ACK", resp.Code)
	}
	if qos, _ := backend.ListQdiscs("ppp-coa-pppoe"); qos.Qdisc.RateBps != 20_000_000 {
		t.Fatalf("CoA-ACK preceded the install: %d, want 20000000", qos.Qdisc.RateBps)
	}
	got := rateNotices()
	if len(got) != 1 || got[0].SessionID != session.ID {
		t.Fatalf("rate-change notices = %+v, want one naming %s", got, session.ID)
	}
}

// VALIDATES: AC-15 -- a Disconnect-Request naming a live PPPoE session whose
// transport cannot end it (the DisconnectHandler answers an error) is answered
// Disconnect-NAK with Error-Cause 504 (Session Context Not Removable), after the
// handler was asked once with Admin Reset; the session stays registered and the
// failure is logged under doctor-radius-coa-apply.
// PREVENTS: a Disconnect-ACK for a session that is still up (RFC 5176 Section
// 2.3: "a NAS MUST send a Disconnect-NAK in reply if any of the matching
// sessions cannot be successfully terminated"), or a 503 for a session the NAS
// located. Red when disconnectSubscriber ignores the handler's error (ACK), or
// answers it with ErrorCauseSessionNotFound.
// RFC requirement: RFC5176-2.3-6 negative -- a Disconnect-Request naming a
// live PPPoE session by its issued Acct-Session-Id, whose PPPoE
// DisconnectHandler answers that it cannot end the session, is answered
// Disconnect-NAK with Error-Cause 504 after one handler call, and the session
// stays in the subscriber registry.
func TestPPPoEDisconnectUnremovableAnswersNAK(t *testing.T) {
	f := newCoARouteFixture(t)
	ends := registerPPPoEDisconnect(t, errors.New("pppoe: the session is no longer admitted on its access interface"))
	sess, issued := f.issuedPPPoE(t)

	response := f.send(t, radius.CodeDisconnectRequest,
		radius.Attr{Type: radius.AttrAcctSessionID, Value: radius.AttrString(issued)})
	wantNAK(t, response, radius.CodeDisconnectNAK, radius.ErrorCauseSessionNotRemovable)
	if got := ends.count(); got != 1 {
		t.Fatalf("PPPoE disconnect handler calls: got %d, want 1", got)
	}
	if ended, cause := ends.last(); ended != sess.ID || cause != l2tpevents.TerminateCauseAdminReset {
		t.Errorf("PPPoE disconnect handler asked to end %q with cause %d, want %q with Admin Reset", ended, cause, sess.ID)
	}
	if _, found := subscriber.DefaultRegistry.Get(sess.ID); !found {
		t.Error("a session the transport could not end left the registry")
	}
	if !f.logs.contains(codeDoctorRADIUSCoAApply) {
		t.Errorf("the failed Disconnect logged no %s warning: %s", codeDoctorRADIUSCoAApply, f.logs.text())
	}
	if got := f.service.teardowns.Load(); got != 0 {
		t.Fatalf("a PPPoE Disconnect-Request tore down %d L2TP sessions", got)
	}
}

// TestCoAMatchesIssuedAcctSessionID names a live PPPoE and a live L2TP session
// by the Acct-Session-Id each one's Accounting-Start carried, after the real
// accountant issued it.
//
// VALIDATES: AC-3, AC-15, RFC 5176 Section 3: the id the accountant recorded
// on the registry entry before the Start selects that session alone. A CoA
// rate change named by it is CoA-ACKed with the rate installed on that
// session's interface and not on the other's; an L2TP Disconnect-Request named
// by it tears the session down with Disconnect-ACK; a PPPoE Disconnect-Request
// named by it is located on the registry and ended through the DisconnectHandler
// registered for PPPoE, once, with cause Admin Reset, and answered Disconnect-ACK
// with the session gone from the registry and no L2TP session torn down. The
// canonical subscriber ID of either session, and an id Ze never issued, match
// nothing: NAK 503, no rate change, no teardown, no owner or disconnect handler
// reached.
// PREVENTS: CoA matching an id no RADIUS server holds (the canonical subscriber
// ID the transports once wrote on the entry), or missing the one it does hold.
// Red when recordIssuedID (acct.go) records nothing: every issued id draws 503
// and issueAcctSessionID fails first. Red when findSubscriberSession reads the
// entry by its registry key rather than by its Acct-Session-Id: the canonical
// PPPoE ID then draws CoA-ACK. Red when handleDisconnect answers a PPPoE
// registry hit without its registered DisconnectHandler (the NAK 504 it gave
// before AC-15), or sends it down the L2TP walk (503).
// RFC requirement: RFC5176-2.3-6 positive -- a CoA-Request naming a live PPPoE
// session by its issued Acct-Session-Id is answered CoA-ACK with its requested
// 30000000 bit/s rate installed on that session's interface, and a
// Disconnect-Request naming it is answered Disconnect-ACK after its PPPoE
// DisconnectHandler ended it once with Admin Reset and it left the subscriber
// registry.
func TestCoAMatchesIssuedAcctSessionID(t *testing.T) {
	f := newCoARouteFixture(t)
	l2tpSess := f.entry(t, f.l2tpID)
	pppoeSess := f.addPPPoE(t)
	pppoeEnds := registerPPPoEDisconnect(t, nil)
	acct, capture := newCounterAccounting(t, time.Hour)
	l2tpIssued := f.issueAcctSessionID(t, acct, capture, &l2tpSess, "198.51.100.20")
	pppoeIssued := f.issueAcctSessionID(t, acct, capture, &pppoeSess, "198.51.100.21")

	for _, unissued := range []string{l2tpSess.ID, pppoeSess.ID, "10-20-000000000000000000000000-999"} {
		response := f.send(t, radius.CodeCoARequest,
			radius.Attr{Type: radius.AttrAcctSessionID, Value: radius.AttrString(unissued)},
			radius.Attr{Type: radius.AttrFilterID, Value: radius.AttrString("20mbit")})
		wantNAK(t, response, radius.CodeCoANAK, radius.ErrorCauseSessionNotFound)
		response = f.send(t, radius.CodeDisconnectRequest,
			radius.Attr{Type: radius.AttrAcctSessionID, Value: radius.AttrString(unissued)})
		wantNAK(t, response, radius.CodeDisconnectNAK, radius.ErrorCauseSessionNotFound)
	}
	f.wantNothingChanged(t)
	f.wantRate(t, coaRouteL2TPInterface, coaRouteInitialRate)
	f.wantRate(t, coaRoutePPPoEInterface, coaRouteInitialRate)
	if got := f.service.teardowns.Load(); got != 0 {
		t.Fatalf("an id Ze never issued tore down %d sessions", got)
	}
	if got := pppoeEnds.count(); got != 0 {
		t.Fatalf("an id Ze never issued reached the PPPoE disconnect handler %d times", got)
	}

	response := f.send(t, radius.CodeCoARequest,
		radius.Attr{Type: radius.AttrAcctSessionID, Value: radius.AttrString(l2tpIssued)},
		radius.Attr{Type: radius.AttrFilterID, Value: radius.AttrString("20mbit")})
	if response.Code != radius.CodeCoAACK {
		t.Fatalf("CoA naming the L2TP session's issued id: got code %d, want CoA-ACK", response.Code)
	}
	f.wantRate(t, coaRouteL2TPInterface, 20_000_000)
	f.wantRate(t, coaRoutePPPoEInterface, coaRouteInitialRate)

	response = f.send(t, radius.CodeCoARequest,
		radius.Attr{Type: radius.AttrAcctSessionID, Value: radius.AttrString(pppoeIssued)},
		radius.Attr{Type: radius.AttrFilterID, Value: radius.AttrString("30mbit")})
	if response.Code != radius.CodeCoAACK {
		t.Fatalf("CoA naming the PPPoE session's issued id: got code %d, want CoA-ACK", response.Code)
	}
	f.wantRate(t, coaRoutePPPoEInterface, 30_000_000)
	f.wantRate(t, coaRouteL2TPInterface, 20_000_000)

	response = f.send(t, radius.CodeDisconnectRequest,
		radius.Attr{Type: radius.AttrAcctSessionID, Value: radius.AttrString(pppoeIssued)})
	if response.Code != radius.CodeDisconnectACK {
		t.Fatalf("Disconnect naming the PPPoE session's issued id: got code %d, want Disconnect-ACK", response.Code)
	}
	if got := pppoeEnds.count(); got != 1 {
		t.Fatalf("PPPoE disconnect handler calls after its Disconnect-ACK: got %d, want 1", got)
	}
	if ended, cause := pppoeEnds.last(); ended != pppoeSess.ID || cause != l2tpevents.TerminateCauseAdminReset {
		t.Errorf("PPPoE disconnect handler ended %q with cause %d, want %q with Admin Reset", ended, cause, pppoeSess.ID)
	}
	if _, found := subscriber.DefaultRegistry.Get(pppoeSess.ID); found {
		t.Error("the PPPoE session is still registered after its Disconnect-ACK")
	}
	if got := f.service.teardowns.Load(); got != 0 {
		t.Fatalf("a PPPoE Disconnect-Request tore down %d L2TP sessions", got)
	}

	response = f.send(t, radius.CodeDisconnectRequest,
		radius.Attr{Type: radius.AttrAcctSessionID, Value: radius.AttrString(l2tpIssued)})
	if response.Code != radius.CodeDisconnectACK {
		t.Fatalf("Disconnect naming the L2TP session's issued id: got code %d, want Disconnect-ACK", response.Code)
	}
	if got := f.service.teardowns.Load(); got != 1 {
		t.Errorf("L2TP teardowns after its Disconnect-ACK: got %d, want 1", got)
	}
}
