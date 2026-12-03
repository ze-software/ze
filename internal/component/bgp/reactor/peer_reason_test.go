// Design: docs/architecture/behavior/peer-lifecycle.md — current state reasons.
// Related: peer_reason.go — reason precedence and dial failure classification.

package reactor

import (
	"context"
	"errors"
	"net"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/test/sim"
)

// VALIDATES: The peer snapshot selects one current reason even when several
// records apply. A fixed local close supplies last-error separately.
func TestPeerReasonPrecedence(t *testing.T) {
	settings := NewPeerSettings(mustParseAddr("192.0.2.1"), 65000, 65001, 0x01010101)
	settings.Connection = ConnectionPassive
	peer := NewPeer(settings)
	clk := sim.NewFakeClock(time.Unix(1, 0))
	peer.SetClock(clk)
	adapter := peerReasonAdapter(peer)
	check := func(reason plugin.PeerStateReason, detail string, deadline time.Time) {
		t.Helper()
		info := onlyPeerReason(t, adapter)
		assert.Equal(t, reason, info.StateReason)
		assert.Equal(t, detail, info.ReasonDetail)
		assert.Equal(t, deadline, info.NextRetry)
	}
	check(plugin.PeerStateReasonNone, "", time.Time{})

	session := peer.newSession()
	t.Cleanup(session.timers.StopAll)
	peer.session = session
	peer.setState(PeerStatePassive)
	require.NoError(t, session.Start())
	info := onlyPeerReason(t, adapter)
	assert.Equal(t, fsm.StateActive, info.FSMState)
	assert.Equal(t, plugin.PeerStatePassive, info.State)
	check(plugin.PeerStateReasonPassiveWait, "", time.Time{})
	session.transport.Store(&sessionTransport{})
	check(plugin.PeerStateReasonNone, "", time.Time{})

	peer.recordDialFailure(session, syscall.ECONNREFUSED)
	check(plugin.PeerStateReasonConnectRefused, syscall.ECONNREFUSED.Error(), time.Time{})

	code, subcode := message.NotifyCease, message.NotifyCeaseAdminReset
	notification := message.Notification{ErrorCode: code, ErrorSubcode: subcode}
	detail := notification.String()
	peer.recordNotification(uint8(code), subcode, plugin.NotifReceived)
	check(plugin.PeerStateReasonNotificationReceived, detail, time.Time{})
	peer.recordNotification(uint8(code), subcode, plugin.NotifSent)
	check(plugin.PeerStateReasonNotificationSent, detail, time.Time{})
	peer.recordNotification(uint8(code), subcode, plugin.NotifSendFailed)
	peer.recordWriteBudgetClose()
	info = onlyPeerReason(t, adapter)
	require.Equal(t, plugin.CloseCauseWriteBudget, info.LastCloseCause)
	require.True(t, info.LastCloseCauseTime.Equal(info.LastNotifTime))
	check(plugin.PeerStateReasonNotificationSent, detail+" (not sent)", time.Time{})

	clk.Add(time.Second)
	peer.recordDialFailure(session, syscall.ETIMEDOUT)
	check(plugin.PeerStateReasonConnectTimeout, syscall.ETIMEDOUT.Error(), time.Time{})
	peer.recordNotification(uint8(code), subcode, plugin.NotifReceived)
	check(plugin.PeerStateReasonNotificationReceived, detail, time.Time{})

	require.NoError(t, session.fsm.Event(fsm.EventTCPConnectionConfirmed))
	require.NoError(t, session.fsm.EnterBfdUpPending())
	check(plugin.PeerStateReasonBFDWait, "OPENSENT-BFD-UP-PENDING", time.Time{})

	const family = "ipv4/unicast"
	prefix := &prefixLimitError{Family: family}
	deadline := clk.Now().Add(time.Minute)
	peer.startRetryWait(time.Minute, prefix)
	check(plugin.PeerStateReasonPrefixLimit, family, deadline)
	// A retry due now is the boundary. Skip any past deadline, even if the
	// peer loop has not yet resumed to clear the wait.
	clk.Add(time.Minute)
	check(plugin.PeerStateReasonPrefixLimit, family, deadline)
	clk.Add(time.Nanosecond)
	check(plugin.PeerStateReasonPrefixLimit, family, time.Time{})
	peer.clearRetryWait()
	check(plugin.PeerStateReasonBFDWait, "OPENSENT-BFD-UP-PENDING", time.Time{})

	peer.session = nil
	peer.setState(PeerStateIdleHold)
	peer.prefixHold.Store(prefix)
	check(plugin.PeerStateReasonPrefixLimit, family, time.Time{})
	const shutdownMessage = "draining for maintenance"
	require.NoError(t, peer.Disable(shutdownMessage))
	check(plugin.PeerStateReasonOperatorShutdown, shutdownMessage, time.Time{})
	peer.Enable()
	check(plugin.PeerStateReasonPrefixLimit, family, time.Time{})
}

// VALIDATES: Only an error returned by DialContext records a TCP failure.
func TestDialErrorClassification(t *testing.T) {
	longError := errors.New(strings.Repeat("€", dialErrorDetailBytesMax))
	cases := []struct {
		name string
		err  error
		want plugin.PeerStateReason
	}{
		{"refused", syscall.ECONNREFUSED, plugin.PeerStateReasonConnectRefused},
		{"timeout", syscall.ETIMEDOUT, plugin.PeerStateReasonConnectTimeout},
		{"context deadline", context.DeadlineExceeded, plugin.PeerStateReasonConnectTimeout},
		{"OS deadline", os.ErrDeadlineExceeded, plugin.PeerStateReasonConnectTimeout},
		{"host unreachable", syscall.EHOSTUNREACH, plugin.PeerStateReasonConnectUnreachable},
		{"network unreachable", syscall.ENETUNREACH, plugin.PeerStateReasonConnectUnreachable},
		{"other", syscall.EADDRNOTAVAIL, plugin.PeerStateReasonConnectFailed},
		{"long UTF-8 detail", longError, plugin.PeerStateReasonConnectFailed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			settings := NewPeerSettings(mustParseAddr("192.0.2.1"), 65000, 65001, 0x01010101)
			peer := NewPeer(settings)
			osError := &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", tc.err)}
			peer.SetDialer(reasonDialer(func(context.Context) (net.Conn, error) { return nil, osError }))
			peer.session = peer.newSession()
			t.Cleanup(peer.session.timers.StopAll)
			require.NoError(t, peer.session.Start())
			err := peer.session.Connect(t.Context())
			require.ErrorIs(t, err, osError)
			assert.ErrorContains(t, err, osError.Error())
			info := onlyPeerReason(t, peerReasonAdapter(peer))
			assert.Equal(t, tc.want, info.StateReason)
			assert.LessOrEqual(t, len(info.ReasonDetail), dialErrorDetailBytesMax)
			assert.True(t, utf8.ValidString(info.ReasonDetail))
			if tc.name == "long UTF-8 detail" {
				assert.True(t, strings.HasPrefix(osError.Error(), info.ReasonDetail))
			} else {
				assert.Equal(t, osError.Error(), info.ReasonDetail)
			}
		})
	}

	t.Run("successful dial with refused socket installation", func(t *testing.T) {
		settings := NewPeerSettings(mustParseAddr("192.0.2.1"), 65000, 65001, 0x01010101)
		peer := NewPeer(settings)
		local, remote := net.Pipe()
		t.Cleanup(func() { local.Close() })  //nolint:errcheck // test cleanup
		t.Cleanup(func() { remote.Close() }) //nolint:errcheck // test cleanup
		peer.SetDialer(reasonDialer(func(context.Context) (net.Conn, error) { return local, nil }))
		peer.session = peer.newSession()
		peer.session.seal()
		require.ErrorIs(t, peer.session.Connect(t.Context()), ErrSessionTearingDown)
		info := onlyPeerReason(t, peerReasonAdapter(peer))
		assert.Equal(t, plugin.PeerStateReasonNone, info.StateReason)
		assert.Empty(t, info.ReasonDetail)
	})
}

type reasonDialer func(context.Context) (net.Conn, error)

func (d reasonDialer) DialContext(ctx context.Context, _, _ string) (net.Conn, error) {
	return d(ctx)
}

func peerReasonAdapter(peer *Peer) *reactorAPIAdapter {
	r := New(&Config{})
	r.peers[peer.settings.PeerKey()] = peer
	return &reactorAPIAdapter{r: r}
}

func onlyPeerReason(t *testing.T, adapter *reactorAPIAdapter) plugin.PeerInfo {
	t.Helper()
	peers := adapter.Peers()
	require.Len(t, peers, 1)
	return peers[0]
}
