// Design: docs/architecture/edge-cases/extended-message.md -- the size of a NOTIFICATION Ze sends.
// Related: session_write.go -- notificationWithinPeerLimit
// Related: rfc8654_notification_limit_test.go -- the size on the wire

package reactor

import (
	"log/slog"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
)

// TestNotificationCutNamesTheLimitThatApplied cuts a NOTIFICATION at each of the
// two limits and reads what the operator is told.
//
// VALIDATES: the warning and the event name the limit that cut the Data.
// PREVENTS: a peer that advertised Extended Message being reported as one that did not.
// MUTATION: drop the peerExtended branch in notificationWithinPeerLimit.
func TestNotificationCutNamesTheLimitThatApplied(t *testing.T) {
	const notAdvertised = "did not advertise Extended Message"
	for _, tc := range []struct {
		peerExtended bool
		limit        int
	}{
		{peerExtended: false, limit: message.MaxMsgLen},
		{peerExtended: true, limit: message.ExtMsgLen},
	} {
		t.Run("peer-extended="+strconv.FormatBool(tc.peerExtended), func(t *testing.T) {
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)
			logged := captureSessionLog(t, slog.LevelWarn)
			session := rfc7606DiagSession()
			session.negotiated = &capability.Negotiated{ExtendedMessageSend: tc.peerExtended}
			session.writeBuf = wire.NewSessionBuffer(tc.peerExtended)

			sent := session.notificationWithinPeerLimit(&message.Notification{
				ErrorCode:    message.NotifyUpdateMessage,
				ErrorSubcode: message.NotifyUpdateOptionalAttr,
				Data:         make([]byte, tc.limit),
			})
			require.Equal(t, tc.limit, sent.Len(nil))

			events := sessionProblemEvents(diagnostic.CodeDoctorRecentEvents)
			require.Len(t, events, 1)
			require.Contains(t, events[0].Message, strconv.Itoa(tc.limit)+" octets")
			require.Equal(t, notificationDataCutFix, events[0].Fix)
			require.Contains(t, logged.String(), strconv.Itoa(tc.limit)+" octets")

			if tc.peerExtended {
				require.NotContains(t, logged.String(), notAdvertised)
				require.NotContains(t, events[0].Message, "without Extended Message")
				return
			}
			require.Contains(t, logged.String(), notAdvertised)
			require.Contains(t, events[0].Message, "without Extended Message")
		})
	}
}
