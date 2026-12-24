// Design: docs/architecture/doctor-and-health-checks.md -- a cache is down once an attempt finished or ran too long.
// Related: doctor_runtime.go -- firstAttemptSettled

package rpki

import (
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDoctorRuntimeRPKIFirstAttemptPending asks for the report between the start
// of a session group and the end of its first attempt.
//
// VALIDATES: AC-64: an active group whose caches have neither answered nor
// failed yet draws no doctor-rpki-cache-down row, and the first failed attempt
// draws it.
// PREVENTS: an error for a cache nothing is wrong with, each time Ze starts.
func TestDoctorRuntimeRPKIFirstAttemptPending(t *testing.T) {
	stopCh := make(chan struct{})
	t.Cleanup(func() { close(stopCh) })
	cache := newROACache()
	aspa := newASPACache()
	lease := newRTRDataLease(cache, aspa, nil, nil)
	t.Cleanup(lease.stop)

	first := newRTRSession("192.0.2.1", 323, 1, "", cache, aspa, stopCh)
	first.dataLease = lease
	second := newRTRSession("192.0.2.2", 324, 2, "", cache, aspa, stopCh)
	second.dataLease = lease
	rp := &rPKIPlugin{
		cache:         cache,
		aspaCache:     aspa,
		aspaTracker:   newASPATracker(),
		originTracker: newOriginTracker(),
		dataLease:     lease,
		sessions:      []*RTRSession{first, second},
	}
	rp.active.Store(true)
	assert.Empty(t, rp.runtimeDoctorCheck(), "no attempt has finished")

	first.markSyncFailed(time.Date(2026, 6, 1, 12, 10, 0, 0, time.UTC))
	rows := rp.runtimeDoctorCheck()
	require.Len(t, rows, 1)
	assert.Equal(t, codeDoctorRPKICacheDown, rows[0].Code)
}

// TestDoctorRuntimeRPKISilentCache asks for the report while the first attempt is
// still open against a cache that accepts the connection and never answers.
//
// VALIDATES: AC-64: the row is drawn once the attempt has run past
// firstAttemptMax and not before, although the attempt has not ended.
// PREVENTS: two hours of silence about a hung cache, the length of the read
// deadline that ends such an attempt.
func TestDoctorRuntimeRPKISilentCache(t *testing.T) {
	var listenConfig net.ListenConfig
	listener, err := listenConfig.Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, listener.Close()) })
	host, portText, err := net.SplitHostPort(listener.Addr().String())
	require.NoError(t, err)
	port, err := strconv.ParseUint(portText, 10, 16)
	require.NoError(t, err)

	stopCh := make(chan struct{})
	session := newRTRSession(host, uint16(port), 1, "auto", newROACache(), newASPACache(), stopCh)
	group := newCacheGroup([]*RTRSession{session}, stopCh)
	done := make(chan struct{})
	go func() {
		defer close(done)
		group.Run()
	}()
	t.Cleanup(func() {
		close(stopCh)
		session.close()
		<-done
	})

	// The accept proves the attempt connected. Nothing is ever sent back.
	tcpListener, ok := listener.(*net.TCPListener)
	require.True(t, ok)
	require.NoError(t, tcpListener.SetDeadline(time.Now().Add(10*time.Second)))
	conn, err := listener.Accept()
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, conn.Close()) })

	snap := session.Snapshot()
	require.False(t, snap.FirstAttempt.IsZero(), "the attempt has started")
	require.True(t, snap.NextRetry.IsZero(), "the attempt has not ended")
	snaps := []SessionSnapshot{snap}
	assert.False(t, firstAttemptSettled(snaps, snap.FirstAttempt.Add(firstAttemptMax)))
	assert.True(t, firstAttemptSettled(snaps, snap.FirstAttempt.Add(firstAttemptMax+time.Second)))

	rp := &rPKIPlugin{sessions: []*RTRSession{session}}
	rp.active.Store(true)
	assert.Empty(t, rp.runtimeDoctorCheck(), "the attempt is young")

	session.mu.Lock()
	session.firstAttempt = time.Now().Add(-2 * firstAttemptMax)
	session.mu.Unlock()
	rows := rp.runtimeDoctorCheck()
	require.Len(t, rows, 1)
	assert.Equal(t, codeDoctorRPKICacheDown, rows[0].Code)
}
