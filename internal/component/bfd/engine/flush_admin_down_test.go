// Design: docs/architecture/bfd.md -- synchronous AdminDown flush before stopping a VRF loop.
// Related: engine.go -- (*Loop).FlushAdminDown.

package engine

import (
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bfd/packet"
)

// VALIDATES: spec-vrf-5-dynamic Phase 3b and RFC 5880 Section 6.8.16 / Section 6.1-2 --
// (*Loop).FlushAdminDown transitions active sessions to AdminDown with the supplied
// diagnostic and synchronously sends one AdminDown Control packet before the loop stops,
// while leaving passive sessions with zero remote discriminator silent.
// PREVENTS: pre-teardown retire closing VRF sockets before peers hear AdminDown, causing
// detection-timer blackholes, or transmitting on a passive uninitiated session.
func TestLoopFlushAdminDown(t *testing.T) {
	t.Run("active session sends AdminDown synchronously", func(t *testing.T) {
		clk := &steppedClock{now: time.Unix(1_000_000, 0)}
		l := NewReplaceableLoop(clk)
		stopAtEnd(t, l)
		socket := newTestSocket(false)
		mustOpen(t, l, socket, nil)

		req := reqFor(addrB, addrA)
		_, err := l.EnsureSession(req)
		require.NoError(t, err)
		m := machineFor(t, l, req.Key())
		require.NotEqual(t, packet.StateAdminDown, m.State())

		sentBefore, _ := socket.packets()
		l.FlushAdminDown(packet.DiagAdminDown)

		assert.Equal(t, packet.StateAdminDown, m.State(), "session must transition to AdminDown")
		assert.Equal(t, packet.DiagAdminDown, m.LocalDiag(), "local diag must carry DiagAdminDown")

		sentAfter, late := socket.packets()
		assert.Zero(t, late)
		require.Equal(t, sentBefore+1, sentAfter, "FlushAdminDown must synchronously transmit one AdminDown Control packet")

		socket.mu.Lock()
		raw := append([]byte(nil), socket.sent[len(socket.sent)-1]...)
		socket.mu.Unlock()

		ctrl, _, err := packet.ParseControl(raw)
		require.NoError(t, err)
		assert.Equal(t, packet.StateAdminDown, ctrl.State)
		assert.Equal(t, packet.DiagAdminDown, ctrl.Diag)
	})

	t.Run("passive session with zero remote discriminator stays silent", func(t *testing.T) {
		clk := &steppedClock{now: time.Unix(1_000_000, 0)}
		l := NewReplaceableLoop(clk)
		stopAtEnd(t, l)
		socket := newTestSocket(false)
		mustOpen(t, l, socket, nil)

		req := reqFor("203.0.113.3", addrA)
		req.Peer = netip.MustParseAddr("203.0.113.3")
		req.Passive = true
		_, err := l.EnsureSession(req)
		require.NoError(t, err)
		m := machineFor(t, l, req.Key())
		require.Zero(t, m.RemoteDiscriminator())

		sentBefore, _ := socket.packets()
		l.FlushAdminDown(packet.DiagAdminDown)

		assert.Equal(t, packet.StateAdminDown, m.State(), "passive session must transition to AdminDown locally")
		sentAfter, _ := socket.packets()
		assert.Equal(t, sentBefore, sentAfter, "passive session with zero remote discriminator must stay silent (RFC 5880 §6.1-2)")
	})
}
