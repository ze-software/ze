// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- the interfaces of VPP after it came back
// Related: restored_linux.go -- restoredFollower.settled
// Related: backend_linux.go -- backend.InterfacesSettled
// Related: restored_linux_test.go -- fwAdoptedTestBus

//go:build linux

package firewallvpp

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
)

// VALIDATES: the interfaces of VPP are settled while it is connected, not while it is away, and
// after it came back only once the firewall was applied to the restored interfaces. A backend
// that loads while VPP is connected starts settled.
// PREVENTS: a tunnel that VPP has not made again yet taken for one that is gone, and a worker of
// the firewall that never looks because its backend loaded after the last restore.
// MUTATION: storing restoredFor before runReapply turns the check during the apply red.
func TestInterfacesAreSettledAfterTheRestore(t *testing.T) {
	var connection atomic.Uint64
	connection.Store(3)
	applying, release := make(chan struct{}), make(chan struct{})
	bus := newFWAdoptedTestBus()
	b := newOpsBackend()
	b.restored = newRestoredFollower(bus, nil, nil, func() error {
		close(applying)
		<-release
		return errScripted
	}, reapplyRetryInterval, newFakeNATClock().newTimer, connection.Load)
	t.Cleanup(func() {
		b.restored.Stop()
		b.restored.Wait()
	})
	assert.True(t, b.InterfacesSettled(), "VPP was connected when the backend loaded")

	connection.Store(noConnection)
	assert.False(t, b.InterfacesSettled(), "VPP is away")

	connection.Store(5)
	assert.False(t, b.InterfacesSettled(), "VPP is back, and its interfaces are not")

	_, err := bus.Emit(vppevents.Namespace, vppevents.EventReconnected, "")
	require.NoError(t, err)
	<-applying
	assert.False(t, b.InterfacesSettled(), "the firewall is not in yet")
	close(release)
	require.Eventually(t, b.InterfacesSettled, 10*time.Second, time.Millisecond,
		"the interfaces are there, also when VPP refused the tables")
}

// VALIDATES: a backend without an event bus is settled while VPP is connected.
func TestInterfacesAreSettledWithoutABus(t *testing.T) {
	b := newOpsBackend()
	connected := true
	b.connectedFn = func() bool { return connected }
	assert.True(t, b.InterfacesSettled())
	connected = false
	assert.False(t, b.InterfacesSettled())
	assert.Equal(t, noConnection, b.connectionGeneration(), "the backend has no connector")
}
