// Design: docs/guide/l2tp.md -- confirmed, atomic dynamic authorization
// Related: coa_transaction.go -- confirmCoA, the owner transaction this test drives

package l2tpauthradius

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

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
