// Design: docs/architecture/core-design.md — peer run loop and session lifecycle
// Overview: peer_admin.go — the administrative hold these tests drive

package reactor

import (
	"io"
	"net"
	"net/netip"
	"strconv"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
)

// countingListener accepts and closes every connection, counting them.
func countingListener(t *testing.T) (uint16, *atomic.Int32) {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { ln.Close() }) //nolint:errcheck // test cleanup
	var conns atomic.Int32
	go acceptAndCount(ln, &conns)
	_, portText, err := net.SplitHostPort(ln.Addr().String())
	require.NoError(t, err)
	port, err := strconv.ParseUint(portText, 10, 16)
	require.NoError(t, err)
	return uint16(port), &conns
}

func acceptAndCount(ln net.Listener, conns *atomic.Int32) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		conns.Add(1)
		c.Close() //nolint:errcheck // test: the count is all that matters
	}
}

// TestPeerShutdownContainerHoldsUntilEnable checks the hold end to end on the
// run loop: a peer configured with the shutdown container dials nothing, and
// Enable makes it dial. The positive half proves the silence was the hold and
// not a peer that never started.
func TestPeerShutdownContainerHoldsUntilEnable(t *testing.T) {
	port, conns := countingListener(t)

	settings := NewPeerSettings(mustParseAddr("127.0.0.1"), 65000, 65000, 0x01010101)
	settings.Port = port
	settings.Connection = ConnectionActive
	settings.AdminShutdown = AdminShutdown{Held: true, Message: "maintenance"}

	peer := NewPeer(settings)
	peer.setReconnectDelay(20*time.Millisecond, 40*time.Millisecond)
	stopPeer := startAndStop(t, peer)
	defer stopPeer()

	require.Eventually(t, func() bool { return peer.State() == PeerStateIdleHold },
		2*time.Second, 10*time.Millisecond, "a held peer names itself idle-hold")
	assert.Never(t, func() bool { return conns.Load() > 0 },
		300*time.Millisecond, 20*time.Millisecond, "a held peer must not dial")

	peer.Enable()
	require.Eventually(t, func() bool { return conns.Load() > 0 },
		2*time.Second, 10*time.Millisecond, "an enabled peer dials")

	require.NoError(t, peer.Disable("back soon"))
	assert.True(t, peer.AdminDown())
	require.Eventually(t, func() bool { return peer.State() == PeerStateIdleHold },
		2*time.Second, 10*time.Millisecond, "a disabled peer parks again")
	dialed := conns.Load()
	assert.Never(t, func() bool { return conns.Load() > dialed },
		300*time.Millisecond, 20*time.Millisecond, "a disabled peer must not dial")
}

// TestHoldAdminDownRejectsInboundWithCease checks that a connection reaching a
// held peer gets Cease, Connection Rejected (RFC 4486 Section 4) and that
// Enable ends the hold.
func TestHoldAdminDownRejectsInboundWithCease(t *testing.T) {
	settings := NewPeerSettings(mustParseAddr("192.0.2.7"), 65000, 65001, 0x01010101)
	settings.AdminShutdown.Held = true
	peer := NewPeer(settings)
	peer.ctx = t.Context()

	done := make(chan struct{})
	go func() {
		defer close(done)
		peer.holdAdminDown()
	}()

	client, server := net.Pipe()
	defer client.Close() //nolint:errcheck // test cleanup
	peer.setInboundConnection(server)

	require.NoError(t, client.SetReadDeadline(time.Now().Add(2*time.Second)))
	got, err := io.ReadAll(client)
	require.NoError(t, err)
	require.Len(t, got, message.HeaderLen+2, "one NOTIFICATION with no data")
	assert.Equal(t, byte(msgtype.TypeNOTIFICATION), got[18])
	assert.Equal(t, byte(message.NotifyCease), got[19])
	assert.Equal(t, message.NotifyCeaseConnectionRejected, got[20])

	peer.Enable()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Enable must end the hold")
	}
}

// TestParsePeerSettingsShutdownContainer checks that the presence container
// holds the peer and carries its message, and that its absence holds nothing.
func TestParsePeerSettingsShutdownContainer(t *testing.T) {
	ip := netip.MustParseAddr("192.0.2.1")
	conn := func() map[string]any {
		return map[string]any{"local": map[string]any{"ip": "auto"}}
	}
	held, err := parsePeerSettings("p", map[string]any{
		"connection": conn(),
		"shutdown":   map[string]any{"message": "back soon"},
	}, ip, 65001, 65000, 0x01010101)
	require.NoError(t, err)
	assert.Equal(t, AdminShutdown{Held: true, Message: "back soon"}, held.AdminShutdown)

	bare, err := parsePeerSettings("p", map[string]any{"connection": conn(), "shutdown": map[string]any{}}, ip, 65001, 65000, 0x01010101)
	require.NoError(t, err)
	assert.Equal(t, AdminShutdown{Held: true}, bare.AdminShutdown)

	free, err := parsePeerSettings("p", map[string]any{"connection": conn()}, ip, 65001, 65000, 0x01010101)
	require.NoError(t, err)
	assert.Equal(t, AdminShutdown{}, free.AdminShutdown)
}

// TestAdminShutdownChangeFollowsPresenceOnly checks the reload rule: adding the
// container holds, removing it releases, and an unchanged container leaves a
// runtime enable alone.
func TestAdminShutdownChangeFollowsPresenceOnly(t *testing.T) {
	peer := NewPeer(NewPeerSettings(mustParseAddr("192.0.2.8"), 65000, 65001, 0x01010101))
	peer.applyAdminShutdownChange(AdminShutdown{}, AdminShutdown{Held: true, Message: "x"})
	assert.True(t, peer.AdminDown(), "a commit adding the container holds the peer")

	peer.Enable()
	peer.applyAdminShutdownChange(AdminShutdown{Held: true}, AdminShutdown{Held: true, Message: "y"})
	assert.False(t, peer.AdminDown(), "an unchanged container must not undo a runtime enable")

	require.NoError(t, peer.Disable(""))
	peer.applyAdminShutdownChange(AdminShutdown{Held: true}, AdminShutdown{})
	assert.False(t, peer.AdminDown(), "a commit removing the container releases the peer")
}

// VALIDATES: A shutdown reason carries the message supplied when the hold
// began, and release clears it before any new connection attempt.
func TestAdminShutdownReasonCarriesActiveHoldMessage(t *testing.T) {
	settings := NewPeerSettings(mustParseAddr("192.0.2.8"), 65000, 65001, 0x01010101)
	startup := AdminShutdown{Held: true, Message: "startup maintenance"}
	settings.AdminShutdown = startup
	peer := NewPeer(settings)
	adapter := peerReasonAdapter(peer)
	check := func(reason plugin.PeerStateReason, message string) {
		t.Helper()
		info := onlyPeerReason(t, adapter)
		assert.Equal(t, reason, info.StateReason)
		assert.Equal(t, message, info.ReasonDetail)
		assert.True(t, info.NextRetry.IsZero())
	}
	check(plugin.PeerStateReasonOperatorShutdown, startup.Message)
	peer.Enable()
	check(plugin.PeerStateReasonNone, "")

	reload := AdminShutdown{Held: true, Message: "line card replacement"}
	peer.applyAdminShutdownChange(AdminShutdown{}, reload)
	check(plugin.PeerStateReasonOperatorShutdown, reload.Message)
	peer.applyAdminShutdownChange(reload, startup)
	check(plugin.PeerStateReasonOperatorShutdown, reload.Message)
	peer.applyAdminShutdownChange(startup, AdminShutdown{})
	check(plugin.PeerStateReasonNone, "")

	const runtimeMessage = " drain overnight "
	require.NoError(t, peer.Disable(runtimeMessage))
	check(plugin.PeerStateReasonOperatorShutdown, runtimeMessage)
	peer.Enable()
	require.NoError(t, peer.Disable(""))
	check(plugin.PeerStateReasonOperatorShutdown, "")
}

// VALIDATES: Disable followed by Enable discards any dial failure recorded
// before the administrative hold.
// PREVENTS: A re-enabled peer from reporting a stale connect-refused reason
// before its next outbound dial attempt completes.
func TestAdminEnableClearsStaleDialFailure(t *testing.T) {
	settings := NewPeerSettings(mustParseAddr("192.0.2.9"), 65000, 65001, 0x01010101)
	peer := NewPeer(settings)
	adapter := peerReasonAdapter(peer)

	session := peer.newSession()
	t.Cleanup(session.timers.StopAll)
	peer.session = session
	peer.recordDialFailure(session, syscall.ECONNREFUSED)

	info := onlyPeerReason(t, adapter)
	require.Equal(t, plugin.PeerStateReasonConnectRefused, info.StateReason)
	require.Equal(t, syscall.ECONNREFUSED.Error(), info.ReasonDetail)

	require.NoError(t, peer.Disable("maintenance"))
	info = onlyPeerReason(t, adapter)
	assert.Equal(t, plugin.PeerStateReasonOperatorShutdown, info.StateReason)
	assert.Equal(t, "maintenance", info.ReasonDetail)

	peer.Enable()
	info = onlyPeerReason(t, adapter)
	assert.Equal(t, plugin.PeerStateReasonNone, info.StateReason)
	assert.Empty(t, info.ReasonDetail)
	peer.mu.RLock()
	dialFailure := peer.dialFailure
	peer.mu.RUnlock()
	assert.True(t, dialFailure.at.IsZero(), "Enable must clear stored dialFailure")
	assert.Empty(t, dialFailure.detail)
}
