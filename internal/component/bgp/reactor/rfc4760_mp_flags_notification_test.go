// Design: docs/architecture/wire/messages.md -- NOTIFICATION for an incorrect MP attribute
// RFC: standards/rfc/short/rfc4760.md -- Section 7, the reset's code and subcode
// Related: rfc4760_section7_test.go -- the same reset for unparseable NLRI

package reactor

import (
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
)

// mpFlagsReachValue announces 10.0.0.0/24 via 192.0.2.1 and mpFlagsUnreachValue
// withdraws it, both IPv4 unicast and well formed.
var (
	mpFlagsReachValue   = []byte{0, 1, 1, 4, 192, 0, 2, 1, 0, 24, 10, 0, 0}
	mpFlagsUnreachValue = []byte{0, 1, 1, 24, 10, 0, 0}
)

// notificationForUpdate sends one UPDATE into an Established session that must
// reset over it, and returns the body of the NOTIFICATION the peer reads.
func notificationForUpdate(t *testing.T, update []byte) []byte {
	t.Helper()
	session, client, delivered, cleanup := setupEstablishedSessionEBGP(t)
	defer cleanup()

	type reply struct {
		packet []byte
		err    error
	}
	done := make(chan reply, 1)
	go func(conn net.Conn) {
		if _, err := conn.Write(buildUpdateMsg(update)); err != nil {
			done <- reply{err: err}
			return
		}
		buf := make([]byte, 4096)
		n, err := conn.Read(buf)
		done <- reply{packet: buf[:n], err: err}
	}(client)

	require.Error(t, session.ReadAndProcess(), "the UPDATE must reset the session")
	require.Equal(t, fsm.StateIdle, session.State())
	require.Zero(t, *delivered, "the UPDATE must reach no plugin")

	select {
	case got := <-done:
		require.NoError(t, got.err)
		require.GreaterOrEqual(t, len(got.packet), message.HeaderLen)
		header, err := message.ParseHeader(got.packet[:message.HeaderLen])
		require.NoError(t, err)
		require.Equal(t, msgtype.TypeNOTIFICATION, header.Type)
		return got.packet[message.HeaderLen:]
	case <-time.After(5 * time.Second):
		t.Fatal("no NOTIFICATION reached the peer")
		return nil
	}
}

// TestRFC4760FlagConflictNotification sends MP attributes whose only fault is an
// Optional or Transitive bit that disagrees with RFC 4760, which defines both
// attributes as optional non-transitive.
//
// RFC 4760 Section 7: "The session SHOULD be terminated with the Notification
// message code/subcode indicating "UPDATE Message Error"/"Optional Attribute
// Error"."
//
// VALIDATES: the NOTIFICATION is exactly 3, 9 and the whole attribute as sent:
// flags, type code, length and value (RFC 4271 Section 6.3).
// PREVENTS: this reset falling back to 3/1 with no Data.
// RFC requirement: RFC4760-7-3 positive -- an MP_REACH_NLRI or MP_UNREACH_NLRI with flags 0xC0, 0x40 or 0x00 ends the session with a NOTIFICATION of code 3, subcode 9, whose Data is that whole attribute.
func TestRFC4760FlagConflictNotification(t *testing.T) {
	for _, tc := range []struct {
		name  string
		flags byte
		code  byte
		value []byte
	}{
		{"mp_reach transitive", 0xC0, 14, mpFlagsReachValue},
		{"mp_reach well-known transitive", 0x40, 14, mpFlagsReachValue},
		{"mp_reach well-known non-transitive", 0x00, 14, mpFlagsReachValue},
		{"mp_unreach transitive", 0xC0, 15, mpFlagsUnreachValue},
		{"mp_unreach well-known transitive", 0x40, 15, mpFlagsUnreachValue},
		{"mp_unreach well-known non-transitive", 0x00, 15, mpFlagsUnreachValue},
	} {
		t.Run(tc.name, func(t *testing.T) {
			attr := mpAttr(tc.code, tc.value)
			attr[0] = tc.flags
			attrs := append(append([]byte{}, validPathAttrs...), attr...)
			require.Equal(t, append([]byte{3, 9}, attr...), notificationForUpdate(t, egressBody(attrs, nil)))
		})
	}
}

// TestRFC4760RepeatedFlagConflictNotification sends the same faulty attribute twice.
//
// RFC 7606 Section 3 (g): "If the MP_REACH_NLRI attribute or the MP_UNREACH_NLRI
// [RFC4760] attribute appears more than once in the UPDATE message, then a
// NOTIFICATION message MUST be sent with the Error Subcode "Malformed Attribute
// List"."
//
// VALIDATES: the NOTIFICATION is exactly 3, 1 with no Data.
// PREVENTS: the RFC 4760 Section 7 subcode replacing the one Section 3 (g) fixes.
func TestRFC4760RepeatedFlagConflictNotification(t *testing.T) {
	attr := mpAttr(14, mpFlagsReachValue)
	attr[0] = 0xC0
	attrs := append(append(append([]byte{}, validPathAttrs...), attr...), attr...)
	require.Equal(t, []byte{3, 1}, notificationForUpdate(t, egressBody(attrs, nil)))
}
