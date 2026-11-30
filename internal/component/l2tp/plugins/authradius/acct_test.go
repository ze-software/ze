// Goal: prove RADIUS accounting stops reporting an IPv4 address the session
// released while it stays up, and reports it again after the reinstall.
// Method: a tracked accounting session receives (subscriber,
// session-ip-released) and then (subscriber, session-ip-assigned) through the
// handlers the bus
// subscription calls, and buildAcctPacket, the producer of every record,
// builds an Interim-Update after each.

package l2tpauthradius

import (
	"encoding/binary"
	"net"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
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

// accessRequestLabels answers the NAS-Port and NAS-Port-Id of the
// Access-Request handler.go builds for a PAP login carrying these two labels,
// under the NAS-Identifier nasID and the template portIDFormat, and fails
// unless it carries NAS-Port-Type Virtual and a four-octet NAS-Port.
func accessRequestLabels(t *testing.T, tunnelID, sessionID uint16, nasID, portIDFormat string) (uint32, string) {
	t.Helper()
	req := ppp.EventAuthRequest{TunnelID: tunnelID, SessionID: sessionID, Username: "labels", Method: ppp.AuthMethodPAP}
	attrs, ok := buildAccessRequestAttrs(req, nasID, nil, attributePolicy{nasPortIDFormat: portIDFormat})
	if !ok {
		t.Fatal("a PAP login built no Access-Request")
	}
	pkt := &radius.Packet{Code: radius.CodeAccessRequest, Attrs: attrs}
	portType := pkt.FindAttr(radius.AttrNASPortType)
	if len(portType) != 4 {
		t.Fatalf("Access-Request NAS-Port-Type = %v, want four octets", portType)
	}
	if got := binary.BigEndian.Uint32(portType); got != radius.NASPortTypeVirtual {
		t.Fatalf("Access-Request NAS-Port-Type = %d, want Virtual (%d)", got, radius.NASPortTypeVirtual)
	}
	port := pkt.FindAttr(radius.AttrNASPort)
	if len(port) != 4 {
		t.Fatalf("Access-Request NAS-Port = %v, want four octets", port)
	}
	return binary.BigEndian.Uint32(port), string(pkt.FindAttr(radius.AttrNASPortID))
}

// assertAcctLabels fails unless record carries the Acct-Session-Id
// acctSessID, the NAS-Port port and the NAS-Port-Id portID.
func assertAcctLabels(t *testing.T, record capturedAcct, acctSessID string, port uint32, portID string) {
	t.Helper()
	if record.sessionID != acctSessID {
		t.Fatalf("record %d Acct-Session-Id %q, want %q", record.statusType, record.sessionID, acctSessID)
	}
	if len(record.nasPort) != 4 {
		t.Fatalf("record %d NAS-Port = %v, want four octets", record.statusType, record.nasPort)
	}
	if got := binary.BigEndian.Uint32(record.nasPort); got != port {
		t.Fatalf("record %d NAS-Port = %d, want the Access-Request's %d", record.statusType, got, port)
	}
	if record.nasPortID != portID {
		t.Fatalf("record %d NAS-Port-Id = %q, want the Access-Request's %q", record.statusType, record.nasPortID, portID)
	}
}

// TestAcctPPPoELabelsMatchAccessRequest runs accounting under nas-identifier
// bng1 and nas-port-id-format "{nas-id}:{tunnel-id}.{session-id}" (AC-28).
//
// VALIDATES: a PPPoE session on ifindex 3 with PPPoE session ID 7 sends its
// Start, an Interim-Update and its Stop under one Acct-Session-Id opening
// 3-7-, each carrying the NAS-Port (7) and NAS-Port-Id (bng1:3.7) of the
// Access-Request handler.go builds from the labels pppoe/server.go gives PPP
// (the access ifindex, truncated to 16 bits, and the PPPoE session ID); a
// session on ifindex 65539 opens with the same 3-7- labels its Access-Request
// carries, under a distinct Acct-Session-Id; an L2TP session's labels stay its
// tunnel and session IDs.
// PREVENTS: a PPPoE record labeled from the L2TP tuple, whose zero tunnel and
// session IDs send NAS-Port 0 and NAS-Port-Id bng1:0.0, so the RADIUS server
// cannot join the records to the session its Access-Request named.
// MUTATION: onSessionIPAssigned (acct.go) taking its labels from
// payload.Session.TunnelID and SessionID instead of PPPKey() turns the Start's
// prefix red (0-0-).
//
// RFC requirement: RFC2865-5.5-1 positive -- a PPPoE session's Access-Request
// carries NAS-Port-Type Virtual and NAS-Port 7, its PPPoE session ID, and its
// Start, Interim-Update and Stop each carry the same NAS-Port.
// RFC requirement: RFC2869-5.17-1 positive -- a PPPoE session's Access-Request
// carries the NAS-Port-Id bng1:3.7 that nas-port-id-format resolves, and its
// Start, Interim-Update and Stop each carry the same NAS-Port-Id.
func TestAcctPPPoELabelsMatchAccessRequest(t *testing.T) {
	const nasID, portIDFormat = "bng1", "{nas-id}:{tunnel-id}.{session-id}"
	pppoeUnit := newAcctUnitCapture(fixedAcctUnit(unitCounters(1100, 2200, 11, 22), nil))
	l2tpUnit := newAcctUnitCapture(fixedAcctUnit(unitCounters(1100, 2200, 11, 22), nil))
	var pppoeBinds, l2tpBinds atomic.Int32
	useCounterSource(t, subscriber.AccessPPPoE, fixedCounterSource(pppoeUnit, &pppoeBinds))
	useCounterSource(t, subscriber.AccessL2TP, fixedCounterSource(l2tpUnit, &l2tpBinds))
	acct, capture := newNamedAccounting(t, 200*time.Millisecond, nasID, portIDFormat)
	bus := newAcctBus()
	t.Cleanup(acct.subscribeEventBus(bus))

	accessPort, accessPortID := accessRequestLabels(t, 3, 7, nasID, portIDFormat)
	if accessPort != 7 {
		t.Fatalf("PPPoE Access-Request NAS-Port = %d, want the PPPoE session ID 7", accessPort)
	}
	if accessPortID != "bng1:3.7" {
		t.Fatalf("PPPoE Access-Request NAS-Port-Id = %q, want bng1:3.7", accessPortID)
	}
	sess := pppoeAcctSession(3, "eth3", 7, "pppoe-labels")
	network := firstNetworkLifetime(t)
	emitAssigned(t, bus, &subevents.SessionIPAssignedPayload{
		Session: sess, Address: acctFixtureAddress, NetworkLifetime: network,
		BaselineCounters: measuredSample(100, 200, 1, 2),
	})
	start := waitSourceRecord(t, capture, radius.AcctStatusStart, "pppoe-labels")
	if !strings.HasPrefix(start.sessionID, "3-7-") {
		t.Fatalf("Acct-Session-Id %q, want the Access-Request's labels 3-7-", start.sessionID)
	}
	interim := capture.waitForCounterRecord(t, "an Interim-Update of the PPPoE session", func(p capturedAcct) bool {
		return p.statusType == radius.AcctStatusInterimUpdate && p.sessionID == start.sessionID
	})
	pppoeUnit.measure(measuredSample(1100, 2200, 11, 22))
	emitDown(t, bus, &sess, events.TerminateCauseUserRequest, network)
	stop := waitSourceRecord(t, capture, radius.AcctStatusStop, "pppoe-labels")
	for _, record := range []capturedAcct{start, interim, stop} {
		assertAcctLabels(t, record, start.sessionID, accessPort, accessPortID)
	}

	// An ifindex past 65535 shows its low 16 bits, as the Access-Request
	// does; only the boot tag and sequence keep the two ids apart.
	const wideIfIndex = 65539
	widePort, widePortID := accessRequestLabels(t, wideIfIndex&0xffff, 7, nasID, portIDFormat)
	if widePort != 7 {
		t.Fatalf("ifindex %d Access-Request NAS-Port = %d, want 7", wideIfIndex, widePort)
	}
	if widePortID != "bng1:3.7" {
		t.Fatalf("ifindex %d Access-Request NAS-Port-Id = %q, want bng1:3.7", wideIfIndex, widePortID)
	}
	wide := pppoeAcctSession(wideIfIndex, "eth65539", 7, "pppoe-wide")
	emitAssigned(t, bus, &subevents.SessionIPAssignedPayload{
		Session: wide, Address: acctFixtureAddress.Next(), NetworkLifetime: firstNetworkLifetime(t),
		BaselineCounters: measuredSample(100, 200, 1, 2),
	})
	wideStart := waitSourceRecord(t, capture, radius.AcctStatusStart, "pppoe-wide")
	if !strings.HasPrefix(wideStart.sessionID, "3-7-") {
		t.Fatalf("ifindex %d Acct-Session-Id %q, want the Access-Request's labels 3-7-", wideIfIndex, wideStart.sessionID)
	}
	if wideStart.sessionID == start.sessionID {
		t.Fatalf("ifindex 3 and ifindex %d share Acct-Session-Id %q", wideIfIndex, start.sessionID)
	}
	assertAcctLabels(t, wideStart, wideStart.sessionID, widePort, widePortID)

	l2tpPort, l2tpPortID := accessRequestLabels(t, 5, 9, nasID, portIDFormat)
	if l2tpPort != 9 {
		t.Fatalf("L2TP Access-Request NAS-Port = %d, want the session ID 9", l2tpPort)
	}
	if l2tpPortID != "bng1:5.9" {
		t.Fatalf("L2TP Access-Request NAS-Port-Id = %q, want bng1:5.9", l2tpPortID)
	}
	l2tpSess := l2tpAcctSession("l2tp-000102030405060708090a0b0c0d0e0f", 5, 9, "l2tp-labels")
	emitAssigned(t, bus, &subevents.SessionIPAssignedPayload{
		Session: l2tpSess, Address: acctFixtureAddress.Next().Next(), NetworkLifetime: firstNetworkLifetime(t),
		BaselineCounters: measuredSample(100, 200, 1, 2),
	})
	l2tpStart := waitSourceRecord(t, capture, radius.AcctStatusStart, "l2tp-labels")
	if !strings.HasPrefix(l2tpStart.sessionID, "5-9-") {
		t.Fatalf("L2TP Acct-Session-Id %q, want its tunnel and session 5-9-", l2tpStart.sessionID)
	}
	assertAcctLabels(t, l2tpStart, l2tpStart.sessionID, l2tpPort, l2tpPortID)
}
