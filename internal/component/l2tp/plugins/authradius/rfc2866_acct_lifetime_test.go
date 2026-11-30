package l2tpauthradius

import (
	"encoding/binary"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	subevents "github.com/ze-software/ze/internal/component/l2tp/subscriber/events"
	"github.com/ze-software/ze/internal/component/radius"
)

// RFC requirement: RFC2866-5.5-2 positive -- IPv4 and IPv6 notifications for
// one network lifetime produce one Start and a Stop with the same session ID.
// RFC requirement: RFC2866-4.1-1 positive -- the Stop reports the negotiated
// IPv4 address regardless of which address family completed first.
func TestAccountingAddressFamiliesShareLifetime(t *testing.T) {
	for _, firstIPv6 := range []bool{false, true} {
		name := "IPv4-first"
		if firstIPv6 {
			name = "IPv6-first"
		}
		t.Run(name, func(t *testing.T) {
			sharedKey := []byte("network-lifetime")
			capture := newAcctCapture()
			conn, addr := startAcctServer(t, sharedKey, capture)
			defer conn.Close() //nolint:errcheck // test cleanup
			client, err := radius.NewClient(radius.ClientConfig{
				Servers: []radius.Server{{Address: addr, SharedKey: sharedKey}},
				Timeout: 2 * time.Second, Retries: 1,
			})
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close() //nolint:errcheck // test cleanup
			acct := newRADIUSAcct()
			acct.setClient(client, "lns1", 300*time.Second, addr, nil, "")
			defer acct.Stop()

			session := subscriber.Session{
				ID: "l2tp-2029-48", AccessType: subscriber.AccessL2TP,
				TunnelID: 2029, SessionID: 48, Username: "alice",
			}
			v4 := subevents.SessionIPAssignedPayload{
				Session: session, Address: netip.MustParseAddr("198.51.100.23"),
			}
			v6session := session
			v6session.IPv6InterfaceID = [8]byte{2, 0, 0, 0, 0, 0, 0, 8}
			v6 := subevents.SessionIPAssignedPayload{Session: v6session}
			first, second := &v4, &v6
			if firstIPv6 {
				first, second = second, first
			}
			acct.onSessionIPAssigned(first)
			start := capture.waitN(t, 1)[0]
			if start.statusType != radius.AcctStatusStart || start.sessionID == "" {
				t.Fatalf("first record = %+v, want Accounting-Start with an identity", start)
			}
			acct.onSessionIPAssigned(second)
			acct.onSessionDown(&subevents.SessionDownPayload{Session: session})
			packets := capture.waitN(t, 1)
			if len(packets) != 2 {
				t.Fatalf("one lifetime emitted %d records, want exactly Start and Stop: %+v", len(packets), packets)
			}
			stop := packets[1]
			if stop.statusType != radius.AcctStatusStop || stop.sessionID != start.sessionID || stop.peerAddr != v4.Address.String() {
				t.Fatalf("Stop = %+v, want identity %q and IPv4 %s", stop, start.sessionID, v4.Address)
			}

			// The same transport can authenticate a replacement network lifetime.
			v4.Session.Username = "bob"
			v4.Address = netip.MustParseAddr("198.51.100.24")
			acct.onSessionIPAssigned(&v4)
			packets = capture.waitN(t, 1)
			replacement := packets[len(packets)-1]
			if replacement.statusType != radius.AcctStatusStart || replacement.username != "bob" || replacement.peerAddr != v4.Address.String() || replacement.sessionID == start.sessionID {
				t.Fatalf("replacement Start retained the old lifetime: %+v", replacement)
			}
			acct.onSessionDown(&subevents.SessionDownPayload{Session: session})
			packets = capture.waitN(t, 1)
			stop = packets[len(packets)-1]
			if len(packets) != 4 || stop.statusType != radius.AcctStatusStop || stop.sessionID != replacement.sessionID {
				t.Fatalf("replacement lifetime did not emit its own Start/Stop pair: %+v", packets)
			}
		})
	}
}

// TestAcctSessionTimeStopsAtTheEndOfService ends a session whose accounting
// has run 90 s while its Accounting-Start is still held at the server, then
// ages its start instant by 1000 s more before the server answers, so the
// Stop is built long after the end of service.
// VALIDATES: the Stop's Acct-Session-Time is the service time at the end of
// service, taken when the session ended.
// PREVENTS: a Stop delayed behind an unacknowledged record billing the
// seconds between the end of service and the instant it was sent.
//
// RFC requirement: RFC2866-5.7-1 negative -- an L2TP session that had run 90
// seconds when it ended, whose Stop is built only after its start instant was
// aged 1000 s further, reports an Acct-Session-Time of at least 90 and below
// 1000: the seconds after the end of service are not counted.
func TestAcctSessionTimeStopsAtTheEndOfService(t *testing.T) {
	acct, server := newOrderedAccounting(t, radius.AcctStatusStart, time.Hour)
	assigned := orderedAccountingAssignment(t, "service-time-end")
	acct.onSessionIPAssigned(assigned)
	server.waitHeld(t)

	acct.mu.Lock()
	held := acct.sessions[assigned.Session.ID]
	if held == nil {
		acct.mu.Unlock()
		t.Fatal("the assignment started no accounting session")
	}
	held.startTime = held.startTime.Add(-90 * time.Second) // the session has run 90 s
	acct.mu.Unlock()

	done := orderedAccountingEnd(t, acct, orderedAccountingDown(assigned), server)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("SessionDown waited for the held Accounting-Start")
	}
	acct.mu.Lock()
	held.startTime = held.startTime.Add(-1000 * time.Second) // 1000 s pass after the end
	acct.mu.Unlock()
	server.release()

	stop := server.capture.waitForCounterRecord(t, "the Stop sent after the held Start", func(packet capturedAcct) bool {
		return packet.statusType == radius.AcctStatusStop
	})
	got := sessionTimeOf(t, stop)
	if got < 90 {
		t.Fatalf("Acct-Session-Time = %d, want at least the 90 s served before the end", got)
	}
	if got >= 1000 {
		t.Fatalf("Acct-Session-Time = %d, want the service time at the end, not at the send", got)
	}
}

// sessionTimeOf answers the Acct-Session-Time packet carries, and fails the
// test when it carries none.
func sessionTimeOf(t *testing.T, packet capturedAcct) uint32 {
	t.Helper()
	value, present := packet.numericAttrs[radius.AttrAcctSessionTime]
	if !present || len(value) != 4 {
		t.Fatalf("record %d of %s carries no Acct-Session-Time", packet.statusType, packet.sessionID)
	}
	return binary.BigEndian.Uint32(value)
}

// VALIDATES: AC-7 -- across an established session's renegotiation (each
// family's release, then its reassignment on the same network lifetime) the
// Acct-Session-Id stays and Acct-Session-Time keeps counting from the first
// activation, with no second Start.
// PREVENTS: a renegotiation restarting the accounting session.
//
// RFC requirement: RFC2866-5.7-1 positive -- a PPPoE session whose accounting
// has run 90 s keeps counting across a renegotiation's release and
// reassignment of its IPv4 address on the same network lifetime: its Stop
// carries the Start's Acct-Session-Id and an Acct-Session-Time of at least 90
// seconds, and the session sent one Accounting-Start.
func TestAcctSessionTimeSurvivesRenegotiation(t *testing.T) {
	unit := newAcctUnitCapture(fixedAcctUnit(unitCounters(0, 0, 0, 0), nil))
	var binds atomic.Int32
	useCounterSource(t, subscriber.AccessPPPoE, fixedCounterSource(unit, &binds))
	acct, capture, bus := subscribedAccounting(t, time.Hour)
	sess := pppoeAcctSession(3, "eth3", 7, "pppoe-reneg")
	network := firstNetworkLifetime(t)
	assigned := &subevents.SessionIPAssignedPayload{
		Session: sess, Address: acctFixtureAddress, NetworkLifetime: network,
		BaselineCounters: measuredSample(0, 0, 0, 0),
	}
	emitAssigned(t, bus, assigned)
	start := waitSourceRecord(t, capture, radius.AcctStatusStart, "pppoe-reneg")
	acct.mu.Lock()
	held := acct.sessions[sess.ID]
	held.startTime = held.startTime.Add(-90 * time.Second) // the session has run 90 s
	acct.mu.Unlock()

	if _, err := subevents.SessionIPReleased.Emit(bus, &subevents.SessionIPReleasedPayload{
		Session: sess, Family: l2tpevents.AddressFamilyIPv4, NetworkLifetime: network,
	}); err != nil {
		t.Fatal(err)
	}
	emitAssigned(t, bus, assigned)
	unit.measure(measuredSample(0, 0, 0, 0))
	emitDown(t, bus, &sess, l2tpevents.TerminateCauseUserRequest, network)
	stop := waitSourceRecord(t, capture, radius.AcctStatusStop, "pppoe-reneg")
	if stop.sessionID != start.sessionID {
		t.Fatalf("Stop Acct-Session-Id %q, want the Start's %q", stop.sessionID, start.sessionID)
	}
	if got := sessionTimeOf(t, stop); got < 90 {
		t.Fatalf("Acct-Session-Time = %d, want at least 90 s counted from the first activation", got)
	}
	if got := countStatus(capture, start.sessionID, radius.AcctStatusStart); got != 1 {
		t.Fatalf("%d Accounting-Start records, want exactly 1", got)
	}
}
