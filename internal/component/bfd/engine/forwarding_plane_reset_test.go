// Design: docs/architecture/bfd.md -- forwarding plane reset on VPP restart.
// Related: engine.go -- (*Loop).ForwardingPlaneReset.

package engine

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bfd/packet"
)

// VALIDATES: spec-vpp-failure-lifecycle Phase 6a and RFC 5880 Section 6.8.15 --
// (*Loop).ForwardingPlaneReset transitions matched Up and Init sessions to Down
// with DiagForwardingPlaneReset (4) and transmits a Down Control packet with
// diagnostic 4 when a control socket is open, while leaving unmatched sessions,
// AdminDown sessions, and Down sessions untouched.
// PREVENTS: stale Up/Init BFD sessions after a forwarding-plane reset waiting
// for detection expiry instead of signaling Forwarding Plane Reset (4).
func TestLoopForwardingPlaneReset(t *testing.T) {
	clk := &steppedClock{now: time.Unix(1_000_000, 0)}
	l := NewReplaceableLoop(clk)
	stopAtEnd(t, l)
	socket := newTestSocket(false)
	mustOpen(t, l, socket, nil)

	reqUp := reqFor(addrB, addrA)
	reqUp.Interface = "vpp0"
	_, err := l.EnsureSession(reqUp)
	require.NoError(t, err)

	reqInit := reqFor("203.0.113.3", addrA)
	reqInit.Interface = "vpp1"
	_, err = l.EnsureSession(reqInit)
	require.NoError(t, err)

	reqAdminDown := reqFor("203.0.113.4", addrA)
	reqAdminDown.Interface = "vpp2"
	hAdminDown, err := l.EnsureSession(reqAdminDown)
	require.NoError(t, err)
	require.NoError(t, hAdminDown.Shutdown())

	reqUnmatched := reqFor("203.0.113.5", addrA)
	reqUnmatched.Interface = "kern0"
	_, err = l.EnsureSession(reqUnmatched)
	require.NoError(t, err)

	mUp := machineFor(t, l, reqUp.Key())
	mInit := machineFor(t, l, reqInit.Key())
	mAdminDown := machineFor(t, l, reqAdminDown.Key())
	mUnmatched := machineFor(t, l, reqUnmatched.Key())

	l.mu.Lock()
	require.NoError(t, mUp.Receive(packet.Control{
		Version:               packet.Version,
		State:                 packet.StateInit,
		DetectMult:            3,
		Length:                packet.MandatoryLen,
		MyDiscriminator:       11,
		YourDiscriminator:     mUp.LocalDiscriminator(),
		DesiredMinTxInterval:  100_000,
		RequiredMinRxInterval: 100_000,
	}))
	require.NoError(t, mInit.Receive(packet.Control{
		Version:               packet.Version,
		State:                 packet.StateDown,
		DetectMult:            3,
		Length:                packet.MandatoryLen,
		MyDiscriminator:       12,
		YourDiscriminator:     0,
		DesiredMinTxInterval:  100_000,
		RequiredMinRxInterval: 100_000,
	}))
	require.NoError(t, mUnmatched.Receive(packet.Control{
		Version:               packet.Version,
		State:                 packet.StateInit,
		DetectMult:            3,
		Length:                packet.MandatoryLen,
		MyDiscriminator:       13,
		YourDiscriminator:     mUnmatched.LocalDiscriminator(),
		DesiredMinTxInterval:  100_000,
		RequiredMinRxInterval: 100_000,
	}))
	l.mu.Unlock()

	require.Equal(t, packet.StateUp, mUp.State())
	require.Equal(t, packet.StateInit, mInit.State())
	require.Equal(t, packet.StateAdminDown, mAdminDown.State())
	require.Equal(t, packet.StateUp, mUnmatched.State())

	sentBefore, _ := socket.packets()
	count := l.ForwardingPlaneReset(func(k api.Key) bool {
		return k.Interface != "kern0"
	})
	assert.Equal(t, 2, count, "only matched Up and Init sessions must transition")

	assert.Equal(t, packet.StateDown, mUp.State())
	assert.Equal(t, packet.DiagForwardingPlaneReset, mUp.LocalDiag())
	assert.Equal(t, packet.StateDown, mInit.State())
	assert.Equal(t, packet.DiagForwardingPlaneReset, mInit.LocalDiag())
	assert.Equal(t, packet.StateAdminDown, mAdminDown.State())
	assert.Equal(t, packet.DiagAdminDown, mAdminDown.LocalDiag())
	assert.Equal(t, packet.StateUp, mUnmatched.State())
	assert.Equal(t, packet.DiagNone, mUnmatched.LocalDiag())

	sentAfter, late := socket.packets()
	assert.Zero(t, late)
	require.Equal(t, sentBefore+2, sentAfter, "ForwardingPlaneReset must transmit one Control packet per transitioned session")

	socket.mu.Lock()
	lastTwo := [][]byte{
		append([]byte(nil), socket.sent[len(socket.sent)-2]...),
		append([]byte(nil), socket.sent[len(socket.sent)-1]...),
	}
	socket.mu.Unlock()

	for _, raw := range lastTwo {
		ctrl, _, parseErr := packet.ParseControl(raw)
		require.NoError(t, parseErr)
		assert.Equal(t, packet.StateDown, ctrl.State)
		assert.Equal(t, packet.DiagForwardingPlaneReset, ctrl.Diag)
	}

	// Second call when matched sessions are already Down is a no-op and transmits nothing.
	countAgain := l.ForwardingPlaneReset(func(k api.Key) bool {
		return k.Interface != "kern0"
	})
	assert.Zero(t, countAgain)
	sentFinal, _ := socket.packets()
	assert.Equal(t, sentAfter, sentFinal)
}
