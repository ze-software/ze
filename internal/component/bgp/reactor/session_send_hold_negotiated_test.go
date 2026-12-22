// Design: docs/architecture/core-design.md — BGP session send-side liveness
// Related: session_write.go — sendHoldDuration, startSendHoldTimer, resetSendHoldTimer
// Related: rfc9687_test.go — rfc9687PeerOpen, rfc9687Run

package reactor

import (
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/test/sim"
)

// TestSendHoldTimerUsesTheNegotiatedHoldTime opens a real session for each pair
// of proposed hold times and reads the deadline the armed timer holds, first as
// armed and then as a flush reset it.
//
// VALIDATES: with no send-hold-time configured, the timer runs for the greater
// of 8 minutes and twice the NEGOTIATED hold time, and a flush reuses that
// duration.
// PREVENTS: twice the locally configured hold time being used, which armed a
// two-hour timer on a session that had negotiated 90 seconds.
func TestSendHoldTimerUsesTheNegotiatedHoldTime(t *testing.T) {
	cases := []struct {
		name      string
		localHold time.Duration
		peerHold  uint16
		want      time.Duration
	}{
		{"peer lower, 8 minutes is greater", 3600 * time.Second, 90, 8 * time.Minute},
		{"peer lower, twice negotiated is greater", 3600 * time.Second, 600, 1200 * time.Second},
		{"local lower", 300 * time.Second, 3600, 600 * time.Second},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			settings := NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65001, 65002, 0x01020301)
			settings.Connection = ConnectionPassive
			settings.ReceiveHoldTime = tc.localHold
			settings.SendHoldTime = 0
			settings.Capabilities = []capability.Capability{
				&capability.ASN4{ASN: 65001},
				&capability.Multiprotocol{AFI: capability.AFIIPv4, SAFI: capability.SAFIUnicast},
			}

			session := NewSession(settings)
			fc := sim.NewFakeClock(time.Now())
			session.SetClock(fc)
			require.NoError(t, session.Start())

			server, client := net.Pipe()
			_ = acceptWithReader(t, session, server, client)
			_, _ = startDrain(t, client)
			_ = rfc9687Run(t, session)

			// net.Pipe is synchronous, so each write needs its own goroutine, and
			// the state each one reaches sequences the two.
			go func() { _, _ = client.Write(rfc9687PeerOpen(tc.peerHold)) }()
			require.Eventually(t, func() bool { return session.State() == fsm.StateOpenConfirm },
				runExitDeadline, 5*time.Millisecond, "precondition: ze did not reach OpenConfirm")
			require.Zero(t, session.sendHoldDeadline.Load(),
				"the timer must not be armed before the session is established")

			go func() { _, _ = client.Write(message.PackTo(message.NewKeepalive(), nil)) }()
			require.Eventually(t, func() bool {
				return session.State() == fsm.StateEstablished && session.sendHoldDeadline.Load() != 0
			}, runExitDeadline, 5*time.Millisecond, "precondition: the timer was never armed")

			assert.Equal(t, tc.want, sendHoldRemaining(session, fc), "duration the timer was armed with")

			// Ten seconds cross no other timer: the shortest is the keepalive
			// interval, a third of the hold time.
			fc.Add(10 * time.Second)
			require.Equal(t, tc.want-10*time.Second, sendHoldRemaining(session, fc),
				"precondition: nothing was written while the clock advanced")

			require.NoError(t, session.SendRawMessage(uint8(msgtype.TypeKEEPALIVE), nil))
			assert.Equal(t, tc.want, sendHoldRemaining(session, fc), "duration a flush reset the timer to")
		})
	}
}

// sendHoldRemaining is the time left before the armed Send Hold Timer expires.
func sendHoldRemaining(session *Session, fc *sim.FakeClock) time.Duration {
	return time.Duration(session.sendHoldDeadline.Load() - fc.Now().UnixNano())
}

// TestSendHoldTimeFloorIsNamedAsZesOwn reads the refusal of a send-hold-time
// below 480 seconds.
//
// VALIDATES: the refusal names Ze as the source of the 480-second minimum and
// the values an operator can set.
// PREVENTS: the minimum being credited to RFC 9687, which states none.
func TestSendHoldTimeFloorIsNamedAsZesOwn(t *testing.T) {
	tree := map[string]any{
		"connection": map[string]any{"remote": map[string]any{"ip": "192.0.2.1"}, "local": map[string]any{"ip": "auto"}},
		"session":    map[string]any{"asn": map[string]any{"remote": "65001"}},
		"timer":      map[string]any{"receive-hold-time": "90", "send-hold-time": "479"},
	}
	_, err := parsePeerFromTree("peer1", tree, 65000, 0)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid send-hold-time 479: Ze's minimum is 480 seconds")
	assert.Contains(t, err.Error(), "set timer send-hold-time to 0 (automatic) or 480..65535")
	assert.NotContains(t, err.Error(), "RFC 9687")
}
