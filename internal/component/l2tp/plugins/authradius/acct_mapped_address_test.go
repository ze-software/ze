// Design: docs/architecture/l2tp/bng-1-radius-attributes.md -- Framed-IP-Address in accounting records
// Related: rfc2866_acct_address_test.go -- the encoding of the same address in buildAcctPacket

package l2tpauthradius

import (
	"net/netip"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	subevents "github.com/ze-software/ze/internal/component/l2tp/subscriber/events"
	"github.com/ze-software/ze/internal/component/radius"
)

// TestAcctIPv4MappedAssignmentReportsIPv4 validates that a session-ip-assigned
// whose Address is the IPv4-mapped form of an IPv4 address is reported as that
// IPv4 address, as subscriberIPv4 already treats the stored text.
// PREVENTS: an Accounting-Start with no Framed-IP-Address for a subscriber who
// holds an IPv4 address, because onSessionIPAssigned read only the unmapped
// form (Addr.Is4 is false for ::ffff:a.b.c.d).
func TestAcctIPv4MappedAssignmentReportsIPv4(t *testing.T) {
	acct, capture := newCounterAccounting(t, 300*time.Second)
	session := subscriber.Session{
		ID: "l2tp-77-5", AccessType: subscriber.AccessL2TP,
		TunnelID: 77, SessionID: 5, Username: "mapped",
	}
	acct.onSessionIPAssigned(&subevents.SessionIPAssignedPayload{
		Session: session, Address: netip.MustParseAddr("::ffff:198.51.100.9"),
	})
	start := capture.waitN(t, 1)[0]
	if start.statusType != radius.AcctStatusStart {
		t.Fatalf("first record status %d, want Accounting-Start", start.statusType)
	}
	if start.peerAddr != "198.51.100.9" {
		t.Fatalf("Accounting-Start Framed-IP-Address = %q, want 198.51.100.9", start.peerAddr)
	}
	acct.onSessionDown(&subevents.SessionDownPayload{Session: session})
	packets := capture.waitN(t, 1)
	if stop := packets[len(packets)-1]; stop.statusType != radius.AcctStatusStop || stop.peerAddr != "198.51.100.9" {
		t.Fatalf("Accounting-Stop = %+v, want Stop carrying 198.51.100.9", stop)
	}
}
