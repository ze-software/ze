// Design: docs/architecture/wire/messages.md -- message header validation and the error it reports
// RFC: standards/rfc/short/rfc4271.md -- Section 6.1, Message Header Error Handling
// Related: session_read.go -- readFrame, the reader of a second inbound connection
// Related: incoming_candidate.go -- handlePendingCollision, which owns that connection
// Related: rfc4271_header_error_peer_test.go -- headerOf, and the same errors on the first connection

package reactor

import (
	"io"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/clock"
)

// requireSecondConnectionHeaderError opens a second inbound connection to a peer
// whose first one is in OpenConfirm, reads Ze's OPEN there, and sends header. It
// requires that Ze then writes one message on it and closes it: a NOTIFICATION with
// Error Code 1 (Message Header Error), subcode and data. The first connection stays in
// OpenConfirm. The end of the connection is the fence, because nothing can follow it.
func requireSecondConnectionHeaderError(t *testing.T, header []byte, subcode uint8, data []byte) {
	t.Helper()
	session, existing, server := setupOpenConfirmSession(t, 0x0a000002)
	t.Cleanup(func() {
		session.timers.StopAll()
		require.NoError(t, existing.Close())
		require.NoError(t, server.Close())
	})
	peer := NewPeer(session.settings)
	peer.session = session
	client, pending := net.Pipe()
	require.NoError(t, client.SetDeadline(time.Now().Add(5*time.Second)))
	require.NoError(t, peer.setPendingConnection(pending))
	r := &Reactor{clock: clock.RealClock{}}
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		r.handlePendingCollision(peer, pending)
	}()
	t.Cleanup(func() {
		require.NoError(t, client.Close())
		require.NoError(t, pending.Close())
		select {
		case <-finished:
		case <-time.After(5 * time.Second):
			t.Error("the reader of the second connection did not stop")
		}
	})
	localOpen, err := core4271ReadMessage(client)
	require.NoError(t, err)
	require.Equal(t, byte(msgtype.TypeOPEN), localOpen[18], "precondition: Ze sends its OPEN first")

	_, err = client.Write(header)
	require.NoError(t, err)
	wire, err := io.ReadAll(client)
	require.NoError(t, err, "Ze closes the second connection: the read ends at EOF, not at the deadline")
	sent := splitWireMessages(t, wire)
	require.Len(t, sent, 1, "exactly one message before the end of the connection")
	require.Equal(t, byte(msgtype.TypeNOTIFICATION), sent[0][18], "it is a NOTIFICATION")
	require.Equal(t, append([]byte{byte(message.NotifyMessageHeader), subcode}, data...), sent[0][message.HeaderLen:],
		"Error Code Message Header Error, its subcode and its Data")
	require.Equal(t, fsm.StateOpenConfirm, session.State(), "the first connection stays")
}

// TestRFC4271SecondConnectionHeaderErrorIsReported sends, on a second inbound
// connection, a header that ParseHeader refuses: one whose last marker octet is 0xFE,
// and one with a Length of 18.
//
// RFC 4271 Section 6.1: "All errors detected while processing the Message Header MUST be
// indicated by sending the NOTIFICATION message with the Error Code Message Header
// Error."
//
// VALIDATES: spec-rfc-weak-verdict-proof-gaps AC-12: the bad marker draws 1/1 with no
// Data, and Length 18 draws 1/2 with Data 00 12. Each is the one message before the
// connection closes.
// PREVENTS: a second connection that closes with no reason given. readFrame reads it, and
// not the coalescing reader of the first connection, and reports the error by itself.
//
// RFC requirement: RFC4271-6.1-1 positive -- on a second inbound connection, a header with one 0xFE marker octet and a header of Length 18 are each answered by exactly one NOTIFICATION with Error Code 1 (Message Header Error) before the connection closes.
// RFC requirement: RFC4271-6.1-3 positive -- on a second inbound connection, a header Length of 18 is answered by exactly one NOTIFICATION 1/2 (Bad Message Length) whose Data is the received Length field, 00 12.
func TestRFC4271SecondConnectionHeaderErrorIsReported(t *testing.T) {
	marker := headerOf(message.MinOpenLen, byte(msgtype.TypeOPEN))
	marker[message.MarkerLen-1] = 0xFE
	t.Run("marker with one 0xFE octet", func(t *testing.T) {
		requireSecondConnectionHeaderError(t, marker, message.NotifyHeaderConnectionNotSync, nil)
	})
	t.Run("Length 18", func(t *testing.T) {
		requireSecondConnectionHeaderError(t, headerOf(message.HeaderLen-1, byte(msgtype.TypeKEEPALIVE)),
			message.NotifyHeaderBadLength, []byte{0x00, 0x12})
	})
}

// TestRFC4271SecondConnectionOverLengthIsReported sends, on a second inbound
// connection, an OPEN header with a Length of 4097. The length check of readFrame
// refuses it, after ParseHeader took the header.
//
// RFC 4271 Section 6.1, for a Length greater than 4096: "then the Error Subcode MUST be
// set to Bad Message Length. The Data field MUST contain the erroneous Length field."
//
// VALIDATES: spec-rfc-weak-verdict-proof-gaps AC-12: the one message before the
// connection closes is NOTIFICATION 1/2 with Data 10 01.
// PREVENTS: the NOTIFICATION that readFrame builds for this check naming another error,
// or leaving the Length out.
//
// RFC requirement: RFC4271-6.1-1 positive -- on a second inbound connection, an OPEN header of Length 4097 is answered by exactly one NOTIFICATION with Error Code 1 (Message Header Error) before the connection closes.
// RFC requirement: RFC4271-6.1-3 positive -- on a second inbound connection, an OPEN header of Length 4097 is answered by exactly one NOTIFICATION 1/2 (Bad Message Length) whose Data is the received Length field, 10 01.
func TestRFC4271SecondConnectionOverLengthIsReported(t *testing.T) {
	requireSecondConnectionHeaderError(t, headerOf(message.MaxMsgLen+1, byte(msgtype.TypeOPEN)),
		message.NotifyHeaderBadLength, []byte{0x10, 0x01})
}
