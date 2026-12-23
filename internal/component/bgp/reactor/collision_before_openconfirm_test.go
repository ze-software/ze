// Design: docs/architecture/behavior/peer-lifecycle.md -- collision resolution while a session waits for an OPEN
// Related: collision_test.go -- the OpenConfirm, Established and Idle decisions
// Related: session.go -- detectCollision

package reactor

import (
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
)

// TestCollisionStatesBeforeOpenConfirm asks a session that has received no OPEN
// what to do with a second connection whose OPEN has arrived.
//
// RFC 4271 Section 6.8: "Note that a connection collision cannot be detected with connections
// that are in Idle, Connect, or Active states." For OpenSent the examination is a MAY, which Ze
// does not use. So no BGP Identifier is compared in these states: each case asks with a remote
// identifier below the local one and with one above it, and the answer is the same.
//
// The new connection is accepted. The existing session is closed only while its DelayOpenTimer
// runs, when it holds a TCP connection on which Ze has sent no OPEN. Section 8.2.2 lists Event 23
// (OpenCollisionDump) for Connect and Active, and it drops that TCP connection.
//
// VALIDATES: Connect, Active and OpenSent answer (accept, keep existing), and Connect or Active
// with the DelayOpenTimer running answers (accept, close existing), whatever the identifiers are.
// PREVENTS: an identifier comparison before OpenConfirm, and a held connection that stays open
// beside the one that replaces it.
func TestCollisionStatesBeforeOpenConfirm(t *testing.T) {
	const localID uint32 = 0x7F000001

	tests := []struct {
		name              string
		connection        ConnectionMode
		delayOpen         time.Duration
		connected         bool
		wantState         fsm.State
		wantCloseExisting bool
	}{
		{name: "Connect", connection: ConnectionActive, wantState: fsm.StateConnect},
		{name: "Active", connection: ConnectionPassive, wantState: fsm.StateActive},
		{name: "OpenSent", connection: ConnectionPassive, connected: true, wantState: fsm.StateOpenSent},
		{
			name: "Connect with the DelayOpenTimer running", connection: ConnectionActive,
			delayOpen: time.Minute, connected: true,
			wantState: fsm.StateConnect, wantCloseExisting: true,
		},
		{
			name: "Active with the DelayOpenTimer running", connection: ConnectionPassive,
			delayOpen: time.Minute, connected: true,
			wantState: fsm.StateActive, wantCloseExisting: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			settings := NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65001, 65002, localID)
			settings.Connection = tt.connection
			settings.DelayOpen = tt.delayOpen
			session := NewSession(settings)
			t.Cleanup(func() {
				session.timers.StopAll()
				session.stopSendHoldTimer()
				session.closeConn()
			})

			require.NoError(t, session.Start())
			if tt.connected {
				require.NoError(t, session.connectionEstablished(&recordingConn{}))
			}
			require.Equal(t, tt.wantState, session.State())
			require.Equal(t, tt.delayOpen != 0, session.timers.IsDelayOpenTimerRunning(),
				"precondition: the DelayOpenTimer runs only when DelayOpen is set")

			for _, remoteID := range []uint32{localID - 1, localID + 1} {
				accept, closeExisting := session.detectCollision(remoteID)
				assert.True(t, accept, "remote identifier %#x: the new connection is accepted", remoteID)
				assert.Equal(t, tt.wantCloseExisting, closeExisting,
					"remote identifier %#x: whether the existing connection is closed", remoteID)
			}
		})
	}
}
