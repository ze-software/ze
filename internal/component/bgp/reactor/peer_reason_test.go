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
	session.transport.Store(nil)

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

// VALIDATES: Once TCP connects on the selected session, an earlier
// connect-refused dial failure is suppressed while connected and cleared by
// clearDialFailure / session.onTCPConnected.
// PREVENTS: A peer that has already connected TCP and entered OpenSent from
// displaying a stale connect-refused reason from a previous attempt.
func TestDialFailureClearedOnTCPConnect(t *testing.T) {
	t.Run("connected transport suppresses stale dial failure and clearDialFailure clears it", func(t *testing.T) {
		settings := NewPeerSettings(mustParseAddr("192.0.2.2"), 65000, 65001, 0x01010101)
		peer := NewPeer(settings)
		adapter := peerReasonAdapter(peer)

		session := peer.newSession()
		t.Cleanup(session.timers.StopAll)
		peer.session = session
		require.NoError(t, session.Start())

		peer.recordDialFailure(session, syscall.ECONNREFUSED)
		info := onlyPeerReason(t, adapter)
		assert.Equal(t, plugin.PeerStateReasonConnectRefused, info.StateReason)
		assert.Equal(t, syscall.ECONNREFUSED.Error(), info.ReasonDetail)

		// A candidate session's clearDialFailure must not touch the selected session's record.
		candidate := peer.newIncomingSession()
		t.Cleanup(candidate.timers.StopAll)
		peer.clearDialFailure(candidate)
		info = onlyPeerReason(t, adapter)
		assert.Equal(t, plugin.PeerStateReasonConnectRefused, info.StateReason)

		// While the selected session holds a connected transport in OpenSent,
		// stateReasonLocked suppresses any stale dialFailure even before clear runs.
		session.transport.Store(&sessionTransport{})
		require.NoError(t, session.fsm.Event(fsm.EventTCPConnectionConfirmed))
		info = onlyPeerReason(t, adapter)
		assert.Equal(t, fsm.StateOpenSent, info.FSMState)
		assert.Equal(t, plugin.PeerStateReasonNone, info.StateReason)
		assert.Empty(t, info.ReasonDetail)

		peer.clearDialFailure(session)
		peer.mu.RLock()
		dialFailure := peer.dialFailure
		peer.mu.RUnlock()
		assert.True(t, dialFailure.at.IsZero())
		assert.Empty(t, dialFailure.detail)
	})

	t.Run("Connect callback clears earlier dial failure on TCP connect", func(t *testing.T) {
		settings := NewPeerSettings(mustParseAddr("192.0.2.3"), 65000, 65001, 0x01010101)
		peer := NewPeer(settings)
		adapter := peerReasonAdapter(peer)

		local, remote := net.Pipe()
		t.Cleanup(func() { local.Close() })  //nolint:errcheck // test cleanup
		t.Cleanup(func() { remote.Close() }) //nolint:errcheck // test cleanup
		// Drain the local OPEN written during Connect so net.Pipe does not block.
		go func() {
			buf := make([]byte, 512)
			for {
				if _, err := remote.Read(buf); err != nil {
					return
				}
			}
		}()

		session := peer.newSession()
		t.Cleanup(session.timers.StopAll)
		peer.session = session
		require.NoError(t, session.Start())

		peer.recordDialFailure(session, syscall.ECONNREFUSED)
		require.Equal(t, plugin.PeerStateReasonConnectRefused, onlyPeerReason(t, adapter).StateReason)

		session.SetDialer(reasonDialer(func(context.Context) (net.Conn, error) { return local, nil }))
		require.NoError(t, session.Connect(t.Context()))

		info := onlyPeerReason(t, adapter)
		assert.Equal(t, fsm.StateOpenSent, info.FSMState)
		assert.Equal(t, plugin.PeerStateReasonNone, info.StateReason)
		assert.Empty(t, info.ReasonDetail)
		peer.mu.RLock()
		dialFailure := peer.dialFailure
		peer.mu.RUnlock()
		assert.True(t, dialFailure.at.IsZero())
		assert.Empty(t, dialFailure.detail)
	})

	t.Run("passive state with nil session does not panic", func(t *testing.T) {
		settings := NewPeerSettings(mustParseAddr("192.0.2.4"), 65000, 65001, 0x01010101)
		settings.Connection = ConnectionPassive
		peer := NewPeer(settings)
		peer.mu.RLock()
		reason, detail, retry := peer.stateReasonLocked(PeerStatePassive, fsm.StateActive, "", &PeerStats{})
		peer.mu.RUnlock()
		assert.Equal(t, plugin.PeerStateReasonNone, reason)
		assert.Empty(t, detail)
		assert.True(t, retry.IsZero())
	})
}

// VALIDATES: DelayOpen strict BFD-pending sub-states in Connect and Active
// report bfd-wait with the exact sub-state name.
// PREVENTS: A DelayOpen peer waiting on strict BFD Up from reporting none or
// passive-wait instead of bfd-wait.
func TestPeerReasonBFDWaitInDelayOpenStates(t *testing.T) {
	cases := []struct {
		name       string
		connection ConnectionMode
		peerState  PeerState
		wantFSM    fsm.State
		wantSub    string
	}{
		{
			name:       "Connect DelayOpen BFD pending",
			connection: ConnectionActive,
			peerState:  PeerStateConnecting,
			wantFSM:    fsm.StateConnect,
			wantSub:    "CONNECT-DELAYOPEN-BFD-UP-PENDING",
		},
		{
			name:       "Active DelayOpen BFD pending",
			connection: ConnectionPassive,
			peerState:  PeerStatePassive,
			wantFSM:    fsm.StateActive,
			wantSub:    "ACTIVE-DELAYOPEN-BFD-UP-PENDING",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			settings := NewPeerSettings(mustParseAddr("192.0.2.5"), 65000, 65001, 0x01010101)
			settings.Connection = tc.connection
			settings.DelayOpen = 30 * time.Second
			settings.BFD = &BFDSettings{Enabled: true, Strict: true}
			peer := NewPeer(settings)
			adapter := peerReasonAdapter(peer)

			session := peer.newSession()
			t.Cleanup(session.timers.StopAll)
			peer.session = session
			peer.setState(tc.peerState)
			require.NoError(t, session.Start())
			session.fsm.SetBFDStrict(true)
			require.NoError(t, session.fsm.Event(fsm.EventTCPConnectionConfirmed))
			require.NoError(t, session.fsm.EnterDelayOpenBfdUpPending())

			info := onlyPeerReason(t, adapter)
			assert.Equal(t, tc.wantFSM, info.FSMState)
			assert.Equal(t, tc.wantSub, info.BFDSubState)
			assert.Equal(t, plugin.PeerStateReasonBFDWait, info.StateReason)
			assert.Equal(t, tc.wantSub, info.ReasonDetail)
		})
	}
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
