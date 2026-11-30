// Goal: prove RADIUS accounting stops reporting an IPv4 address the session
// released while it stays up, and reports it again after the reinstall.
// Method: a tracked accounting session receives (subscriber,
// session-ip-released) and then (subscriber, session-ip-assigned) through the
// handlers the bus
// subscription calls, and buildAcctPacket, the producer of every record,
// builds an Interim-Update after each.

package l2tpauthradius

import (
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	subevents "github.com/ze-software/ze/internal/component/l2tp/subscriber/events"
	"github.com/ze-software/ze/internal/component/radius"
	"github.com/ze-software/ze/internal/core/subscriberid"
)

// TestAcctInterimOmitsReleasedIPv4 (AC-4, AC-8). RFC 2866 Section 4.1: the
// Framed-IP-Address "MUST contain the actual IP address assigned or
// negotiated." Fails before the release handler: peerAddr kept the address.
func TestAcctInterimOmitsReleasedIPv4(t *testing.T) {
	acct := newRADIUSAcct()
	birth, err := subscriberid.NewL2TPBirth()
	if err != nil {
		t.Fatalf("birth: %v", err)
	}
	key := birth.String()
	sess := &acctSession{
		subscriber: subscriber.Session{AccessType: subscriber.AccessL2TP, L2TPBirth: birth, ID: key, TunnelID: 1, SessionID: 2},
		tunnelID:   1, sessionID: 2, username: "alice", acctSessID: "1-2-1", peerAddr: "10.100.0.2",
	}
	acct.mu.Lock()
	acct.sessions[key] = sess
	acct.accepting = true
	acct.endpoint = &acctEndpoint{}
	acct.mu.Unlock()
	framed := func() [][]byte {
		return acct.buildAcctPacket(sess, "lns1", nil, radius.AcctStatusInterimUpdate, 0).FindAllAttr(radius.AttrFramedIPAddress)
	}

	acct.onSessionIPReleased(&subevents.SessionIPReleasedPayload{
		Session: subscriber.Session{AccessType: subscriber.AccessL2TP, L2TPBirth: birth, ID: birth.String(), TunnelID: 1, SessionID: 2},
		Family:  events.AddressFamilyIPv6,
	})
	if got := framed(); len(got) != 1 {
		t.Fatalf("after an IPv6 release: Framed-IP-Address count %d, want 1", len(got))
	}

	acct.onSessionIPReleased(&subevents.SessionIPReleasedPayload{
		Session: subscriber.Session{AccessType: subscriber.AccessL2TP, L2TPBirth: birth, ID: birth.String(), TunnelID: 1, SessionID: 2},
		Family:  events.AddressFamilyIPv4,
	})
	if got := framed(); len(got) != 0 {
		t.Fatalf("after an IPv4 release: Framed-IP-Address count %d, want 0", len(got))
	}

	acct.onSessionIPAssigned(&subevents.SessionIPAssignedPayload{
		Session: subscriber.Session{AccessType: subscriber.AccessL2TP, L2TPBirth: birth, ID: birth.String(), TunnelID: 1, SessionID: 2},
		Address: netip.MustParseAddr("10.100.0.2"),
	})
	got := framed()
	if len(got) != 1 {
		t.Fatalf("after the reinstall: Framed-IP-Address count %d, want 1", len(got))
	}
	if addr := net.IP(got[0]).String(); addr != "10.100.0.2" {
		t.Fatalf("after the reinstall: Framed-IP-Address = %s, want 10.100.0.2", addr)
	}
}

// TestAcctRetirementClearsRegistryAcctSessionID retires the accounting of a
// live L2TP session (the accountant stopping, as at shutdown or the removal of
// the RADIUS configuration) and names the session by the id it retired.
//
// VALIDATES: AC-29, R-18: after Stop, the session's registry entry is still
// held (retiring accounting does not end the session) and holds no
// Acct-Session-Id; a signed CoA-Request and a Disconnect-Request naming the
// retired id each draw NAK 503, with no authorization owner reached, the
// installed rate unchanged and no teardown.
// PREVENTS: a CoA or Disconnect-Request acting on a session through an id
// that belongs to no accounting session any more.
// Red when detach (acct.go) stops clearing the id of the sessions it retires:
// the entry keeps it, and the CoA is CoA-ACKed with the 20M rate installed.
func TestAcctRetirementClearsRegistryAcctSessionID(t *testing.T) {
	f := newCoARouteFixture(t)
	sess := f.entry(t, f.l2tpID)
	acct, capture := newCounterAccounting(t, time.Hour)
	retired := f.issueAcctSessionID(t, acct, capture, &sess, "198.51.100.20")

	acct.Stop()
	if held := f.entry(t, f.l2tpID).AcctSessionID; held != "" {
		t.Fatalf("after retirement the registry entry still holds Acct-Session-Id %q", held)
	}

	response := f.send(t, radius.CodeCoARequest,
		radius.Attr{Type: radius.AttrAcctSessionID, Value: radius.AttrString(retired)},
		radius.Attr{Type: radius.AttrFilterID, Value: radius.AttrString("20mbit")})
	wantNAK(t, response, radius.CodeCoANAK, radius.ErrorCauseSessionNotFound)
	response = f.send(t, radius.CodeDisconnectRequest,
		radius.Attr{Type: radius.AttrAcctSessionID, Value: radius.AttrString(retired)})
	wantNAK(t, response, radius.CodeDisconnectNAK, radius.ErrorCauseSessionNotFound)
	f.wantNothingChanged(t)
	f.wantRate(t, coaRouteL2TPInterface, coaRouteInitialRate)
	if got := f.service.teardowns.Load(); got != 0 {
		t.Errorf("a retired id tore down %d sessions, want none", got)
	}
}
