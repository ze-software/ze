// Design: docs/architecture/behavior/peer-lifecycle.md -- a panic inside a panic recovery's own teardown is contained
// Related: session_panic_teardown.go -- teardownAfterPanic, containNotifyPanic, containClosePanic
// Related: session_connection.go -- ceaseAfterPanic, ceaseNotifyAfterPanic
// Related: forward_pool.go -- safeBatchHandle, teardownPeerAfterForwardPanic
// Related: peer_initial_sync.go -- endSessionAfterSyncPanic

package reactor

import (
	"bufio"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
)

// teardownPanicConn is a connection whose every write panics, as a socket
// boundary with a Ze defect in it does: the write that panicked once panics
// again for the NOTIFICATION a recovery sends on the same connection.
type teardownPanicConn struct {
	recordingConn
	writes atomic.Int32
	closed atomic.Bool
}

func (c *teardownPanicConn) Write([]byte) (int, error) {
	c.writes.Add(1)
	panic("BUG: injected socket write failure that repeats")
}

func (c *teardownPanicConn) Close() error {
	c.closed.Store(true)
	return nil
}

// wireTeardownPanicConn connects session to conn. Through the socket boundary
// is what connectionEstablished builds: the unwind drops the staged octets, so
// only the NOTIFICATION write panics. Directly, the octets stay staged and the
// close's final flush panics as well.
func wireTeardownPanicConn(session *Session, conn *teardownPanicConn, throughBoundary bool) {
	if throughBoundary {
		wireThroughSocketBoundary(session, conn)
		return
	}
	session.conn = conn
	session.bufWriter = bufio.NewWriterSize(conn, 4096)
}

// teardownPanicLines counts the lines the containment of a teardown panic logs.
func teardownPanicLines(logged string) int {
	return strings.Count(logged, `msg="session teardown panic after a recovered panic"`)
}

// TestCeaseAfterPanicContainsTeardownWritePanic calls the teardown every BGP
// panic recovery ends a session with, on a connection whose writes all panic.
//
// VALIDATES: the panic of the recovery's own NOTIFICATION write, and of the
// close's final flush, stops inside ceaseAfterPanic: the socket is closed, the
// FSM gets its stop event, the write path is free and the defect is logged
// under the internal-defect doctor code with its stack.
// PREVENTS: a second panic on the write path that already panicked escaping the
// recovery that called ceaseAfterPanic and ending the daemon.
func TestCeaseAfterPanicContainsTeardownWritePanic(t *testing.T) {
	for _, throughBoundary := range []bool{true, false} {
		name := map[bool]string{true: "socket boundary", false: "staged octets kept"}[throughBoundary]
		t.Run(name, func(t *testing.T) {
			sink := warnSink(t)
			settings := NewPeerSettings(netip.MustParseAddr("192.0.2.45"), 65001, 65002, 0x0102032d)
			session := NewSession(settings)
			establishUpdateReadFixture(t, session)
			conn := &teardownPanicConn{}
			wireTeardownPanicConn(session, conn, throughBoundary)

			require.NotPanics(t, session.ceaseAfterPanic,
				"a panic in the recovery's own teardown must not leave ceaseAfterPanic")

			require.Positive(t, conn.writes.Load(), "the NOTIFICATION write must have been attempted")
			assert.True(t, conn.closed.Load(), "the connection whose write panicked must be closed")
			assert.Equal(t, fsm.StateIdle, session.State(), "the stop event must reach the FSM")
			if session.writeMu.TryLock() {
				session.writeMu.Unlock()
			} else {
				t.Error("the contained teardown panic left the write path held")
			}

			logged := sink.String()
			// The socket boundary drops what the interrupted write staged, so the
			// close has nothing to flush and only the NOTIFICATION write panics.
			// Without it the close's final flush offers the octets again.
			want := 1
			if !throughBoundary {
				want = 2
			}
			assert.Equal(t, want, teardownPanicLines(logged), "one line per contained panic:\n%s", logged)
			assert.Contains(t, logged, diagnostic.CodeDoctorInternalDefect)
			assert.Contains(t, logged, "injected socket write failure that repeats")
			assert.Contains(t, logged, "stack=")
		})
	}
}

// TestSafeBatchHandlePanicSurvivesPanickingTeardownWrite drives a forward
// worker whose batch handler panics for a peer whose connection panics on
// every write.
//
// VALIDATES: the forward worker's recovery ends the peer's session and the
// worker goes on: the item's done callback runs, the peer leaves Established,
// the FSM is Idle and the connection is closed. The teardown did panic again
// and its boundaries contained it: the NOTIFICATION write was attempted, and
// one internal-defect line is logged per contained panic.
// PREVENTS: one peer's writer ending the daemon from inside the forward pool's
// recovery, which is the isolation the per-peer worker exists to give; and a
// pass that proves nothing because the teardown skipped the write that panics.
func TestSafeBatchHandlePanicSurvivesPanickingTeardownWrite(t *testing.T) {
	sink := warnSink(t)
	settings := NewPeerSettings(netip.MustParseAddr("192.0.2.46"), 65001, 65002, 0x0102032e)
	peer := NewPeer(settings)
	session := NewSession(settings)
	establishUpdateReadFixture(t, session)
	conn := &teardownPanicConn{}
	wireTeardownPanicConn(session, conn, false)
	peer.mu.Lock()
	peer.session = session
	peer.mu.Unlock()
	peer.setState(PeerStateEstablished)

	settled := make(chan struct{})
	pool := newFwdPool(func(_ fwdKey, _ []fwdItem) {
		panic("injected forward batch panic")
	}, fwdPoolConfig{chanSize: 8, idleTimeout: time.Second})
	t.Cleanup(pool.Stop)

	key := fwdKey{peerAddr: settings.PeerKey()}
	require.True(t, pool.Dispatch(key, &fwdItem{
		peer:    peer,
		session: session,
		done:    func() { close(settled) },
	}))
	select {
	case <-settled:
	case <-time.After(5 * time.Second):
		t.Fatal("done callback did not run after the recovered forward panic")
	}

	// done runs after the recovery returned, so the teardown is complete.
	require.NotEqual(t, PeerStateEstablished, peer.State())
	require.Equal(t, fsm.StateIdle, session.State())
	require.True(t, conn.closed.Load(), "the connection whose write panicked must be closed")

	// The second panic happened and was contained, rather than skipped: the
	// NOTIFICATION reached the socket write, and the octets the interrupted
	// write left staged made the close's final flush panic as well, as in the
	// "staged octets kept" case of TestCeaseAfterPanicContainsTeardownWritePanic.
	require.Positive(t, conn.writes.Load(), "the NOTIFICATION write must have been attempted")
	logged := sink.String()
	assert.Equal(t, 2, teardownPanicLines(logged), "one line per contained panic:\n%s", logged)
	assert.Contains(t, logged, diagnostic.CodeDoctorInternalDefect)
}

// TestTeardownAfterPanicClosesWithoutConnection ends, through the initial
// sync's teardown, a session whose connection another close already took,
// after a NOTIFICATION of this session found the write path busy.
//
// VALIDATES: teardownAfterPanic runs the close routine with no connection up,
// as teardownSession does: admission is stopped, the line of the unsent
// NOTIFICATION is written, and the FSM gets its stop event.
// PREVENTS: the panic teardown skipping the close when the connection is gone,
// which leaves admission waiters asleep and the unsent NOTIFICATION unrecorded.
func TestTeardownAfterPanicClosesWithoutConnection(t *testing.T) {
	sink := warnSink(t)
	settings := NewPeerSettings(netip.MustParseAddr("192.0.2.47"), 65001, 65002, 0x0102032f)
	session := NewSession(settings)
	session.notifyMetBusyPath.Store(true)

	require.NotPanics(t, func() {
		session.teardownAfterPanic(ceaseNotice(message.NotifyCeaseUnspecific, ""))
	})

	session.pauseMu.Lock()
	admissionClosed := session.admissionClosed
	session.pauseMu.Unlock()
	assert.True(t, admissionClosed, "the close routine must stop admission with no connection up")
	assert.False(t, session.notifyMetBusyPath.Load(), "the close routine must take the busy-path mark")
	logged := sink.String()
	assert.Contains(t, logged, "no NOTIFICATION was sent to the peer",
		"the unsent NOTIFICATION must be recorded:\n%s", logged)
	assert.Equal(t, fsm.StateIdle, session.State())
	assert.Zero(t, teardownPanicLines(logged), "nothing panicked:\n%s", logged)
}

// TestContainClosePanicWithoutConnection panics inside the close step's
// boundary of a teardown that found no connection up.
//
// VALIDATES: containClosePanic contains the panic and logs it when its
// connection is nil, without trying to drop a socket that does not exist.
// PREVENTS: dropConn(nil) panicking inside the boundary, which would carry a
// second panic out of the recovery that called the teardown.
func TestContainClosePanicWithoutConnection(t *testing.T) {
	sink := warnSink(t)
	settings := NewPeerSettings(netip.MustParseAddr("192.0.2.48"), 65001, 65002, 0x01020330)
	session := NewSession(settings)

	require.NotPanics(t, func() {
		defer session.containClosePanic(nil)
		panic("BUG: injected close failure with no connection")
	})

	logged := sink.String()
	assert.Equal(t, 1, teardownPanicLines(logged), "one line for the contained panic:\n%s", logged)
	assert.Contains(t, logged, `step="`+teardownStepClose+`"`)
}

// TestInitialSyncPanicContainsTeardownWritePanic faults every socket write of
// an initial sync, the recovery's NOTIFICATION included.
//
// VALIDATES: the initial sync's recovery ends its session when the teardown it
// makes panics too: the connection is closed, and the queueing gate and the
// owed marker are cleared as after any recovered sync panic.
// PREVENTS: the NOTIFICATION write of endSessionAfterSyncPanic panicking out of
// the sync goroutine's recovery and ending the daemon.
func TestInitialSyncPanicContainsTeardownWritePanic(t *testing.T) {
	family.RegisterTestFamilies()
	sink := warnSink(t)
	fam := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpec}
	peer, _ := newInitialSyncPeer(t, true, fam)
	conn := &teardownPanicConn{}
	session := peer.session
	wireThroughSocketBoundary(session, conn)

	require.NotPanics(t, peer.runInitialSyncNow,
		"a panic in the sync recovery's own teardown must not leave the sync")

	assert.True(t, conn.closed.Load(), "the connection whose write panicked must be closed")
	assert.Zero(t, peer.testInitialSync().sendingInitialRoutes.Load(),
		"the recovery left the initial-sync queue gate closed")
	assert.False(t, peer.testInitialSync().initialSyncEOROwed.Load(),
		"the recovery left an End-of-RIB marker owed")
	if session.writeMu.TryLock() {
		session.writeMu.Unlock()
	} else {
		t.Error("the contained teardown panic left the write path held")
	}
	logged := sink.String()
	assert.Equal(t, 1, teardownPanicLines(logged), "one line for the contained panic:\n%s", logged)
	assert.Contains(t, logged, diagnostic.CodeDoctorInternalDefect)
}
