// Design: docs/architecture/api/process-protocol.md -- what a plugin's refusal of an OPEN sends to the peer.
// Related: rfc4271_open_errors_all_classes_proof_test.go -- installOpenAnswerPlugin, and the OPEN errors Ze finds itself.
// RFC: standards/rfc/short/rfc4271.md -- Section 6.2.
package reactor

import (
	"io"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// refusedOpenNotification sends a valid OPEN to a session whose plugin gives answer,
// and returns the Error Code, the Error Subcode and the Data that the peer reads. It
// requires one NOTIFICATION, and then the end of the connection.
func refusedOpenNotification(t *testing.T, answer sdk.ValidateOpenOutput) []byte {
	t.Helper()
	settings := NewPeerSettings(netip.MustParseAddr("127.0.0.1"), 65000, 65001, 0x01010101)
	settings.Connection = ConnectionPassive
	r := New(&Config{})
	r.clock = clock.RealClock{}
	peer := NewPeer(settings)
	peer.reactor = r
	installOpenAnswerPlugin(t, r, answer)

	session := peer.newSession()
	t.Cleanup(func() {
		session.closeConn()
		session.stopSessionTimers()
	})
	require.NoError(t, session.Start())
	remote, local := collisionProofTCPPair(t)
	require.NoError(t, session.Accept(local))
	delayOpenReadType(t, remote, 1)
	delayOpenWrite(t, remote, delayOpenRemote(0x02020202))

	require.Error(t, session.ReadAndProcess(), "the plugin refused the OPEN")
	reply := delayOpenReadType(t, remote, 3)
	var tail [1]byte
	_, err := remote.Read(tail[:])
	require.ErrorIs(t, err, io.EOF, "the connection closes after the NOTIFICATION")
	return reply[message.HeaderLen:]
}

// TestRFC4271OpenRefusalWithoutACodeIsAnOpenMessageError has a running plugin refuse
// a valid OPEN, and reads the NOTIFICATION from the far end of the TCP connection.
//
// VALIDATES: a refusal that names no Error Code, with or without a subcode, reaches
// the peer as 2/0.
// PREVENTS: Error Code 0 on the wire, which RFC 4271 does not define, and a subcode
// sent under a code that the plugin did not choose.
//
// RFC requirement: RFC4271-6.2-3 positive -- an OPEN that a plugin refuses without an Error Code, with or without a subcode, is answered by one NOTIFICATION with Error Code 2 (OPEN Message Error), subcode 0 and no Data, and the connection closes.
func TestRFC4271OpenRefusalWithoutACodeIsAnOpenMessageError(t *testing.T) {
	for _, tc := range []struct {
		name   string
		answer sdk.ValidateOpenOutput
	}{
		{name: "no code", answer: sdk.ValidateOpenOutput{Reason: "refused by the test"}},
		{name: "a subcode alone", answer: sdk.ValidateOpenOutput{NotifySubcode: 11, Reason: "refused by the test"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, []byte{2, 0}, refusedOpenNotification(t, tc.answer), "Error Code OPEN Message Error, subcode Unspecific")
		})
	}
}

// TestOpenRefusalKeepsTheCodeThePluginNames has a running plugin refuse a valid OPEN
// with Cease / Connection Rejected (RFC 4486), its own policy answer.
//
// VALIDATES: the peer reads 6/5, as the plugin named it.
// PREVENTS: a default for a refusal without a code that replaces a code the plugin chose.
func TestOpenRefusalKeepsTheCodeThePluginNames(t *testing.T) {
	answer := sdk.ValidateOpenOutput{NotifyCode: 6, NotifySubcode: 5, Reason: "refused by the test"}
	require.Equal(t, []byte{6, 5}, refusedOpenNotification(t, answer), "Error Code Cease, subcode Connection Rejected")
}
