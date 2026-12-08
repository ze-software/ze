// Design: docs/architecture/behavior/peer-lifecycle.md -- panic recovery, a panic inside a recovery's own teardown
// Related: session_connection.go -- ceaseAfterPanic, the teardown of the read loop's and the forward worker's recoveries
// Related: peer_initial_sync.go -- endSessionAfterSyncPanic, the initial sync's recovery
// Related: forward_pool.go -- safeBatchHandle, teardownPeerAfterForwardPanic
// Related: session_write_interrupted.go -- discardInterruptedWrite, what the unwind drops before these steps run

package reactor

import (
	"net"
	"runtime"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// The steps of a teardown made from a panic recovery, as the log names the one
// that panicked.
const (
	teardownStepNotify = "sending the NOTIFICATION"
	teardownStepClose  = "closing the connection"
)

// A teardown made from a panic recovery runs on the goroutine that recovered,
// inside its deferred call. Nothing stands behind that call: a second panic
// there leaves the goroutine and ends the daemon, for every peer. And a second
// panic is the likely outcome when the first came from the write path, because
// the NOTIFICATION and the close's final flush go through the same socket
// boundary that just panicked. So the two steps that touch the socket each
// have a boundary of their own (containNotifyPanic, containClosePanic). The
// first panic is already logged, counted and reported by the recovery that
// called; these log the second one beside it and let the teardown finish.
//
// The stop event is not behind either boundary. It runs the FSM and the Peer's
// leave arm, never the socket, and it is delivered once whatever the socket
// steps did.

// teardownAfterPanic ends the session with notice as an automatic stop, for a
// recovery that owns a notice of its own (endSessionAfterSyncPanic). It is the
// sequence of teardownSession, NOTIFICATION, close, then Event 8
// (AutomaticStop), with the budgets teardownSession gives them, and with each
// socket step behind its boundary.
//
// As in teardownSession, only the NOTIFICATION needs a connection. The close
// runs with none too: the close routine stops admission and the Send Hold
// Timer, and writes the line of a NOTIFICATION that found the write path busy
// when another close finished with its connection (closeConnWithin).
//
// The caller MUST NOT hold s.mu or the write path.
func (s *Session) teardownAfterPanic(notice teardownNotice) {
	conn := s.beginTeardown(fsm.EventAutomaticStop)
	if conn != nil {
		s.notifyAfterPanic(conn, notice)
	}
	s.closeAfterPanic(conn, s.closeWait())
	s.endTeardown(fsm.EventAutomaticStop)
}

// notifyAfterPanic sends notice to the peer and logs the outcome as every
// teardown does (logNotifyErr). A panic in the write stops here.
func (s *Session) notifyAfterPanic(conn net.Conn, notice teardownNotice) {
	defer s.containNotifyPanic()
	s.logNotifyErr(conn, notice.code, notice.subcode, notice.data)
}

// closeAfterPanic closes the session's connection, waiting for the write path
// no longer than wait (closeConnWithin). conn is the connection beginTeardown
// answered, nil when none was up. A panic in the close stops here, and conn's
// socket, when there is one, is closed on that way out too.
func (s *Session) closeAfterPanic(conn net.Conn, wait time.Duration) {
	defer s.containClosePanic(conn)
	s.closeConnWithin(wait)
}

// containNotifyPanic is the boundary of the NOTIFICATION step. It MUST be
// deferred directly, because recover only stops a panic when the deferred
// function itself calls it. The writer's own deferred release gave the write
// path back during the unwind (releaseWrites), so the close that follows finds
// it free.
func (s *Session) containNotifyPanic() {
	value := recover()
	if value == nil {
		return
	}
	s.reportTeardownPanic(value, teardownStepNotify)
}

// containClosePanic is the boundary of the close step. It MUST be deferred
// directly, as containNotifyPanic. The close routine closes the socket it
// claimed on every way out and lets the other closes go (closeConnWithin,
// closeFlushed); a panic before its claim leaves the socket open, so conn is
// dropped here whichever it was. Dropping a closed socket changes nothing. A
// nil conn is a teardown that found no connection up: there is no socket to
// drop, and dropConn on it would panic inside this boundary.
//
// The connection fields can stay set after a contained close panic. That is
// the state closeConnWithin documents for a write path it could not clear:
// the socket is closed, so every later write and read on it fails, and the
// close Run defers finds the claim and flushes nothing.
func (s *Session) containClosePanic(conn net.Conn) {
	value := recover()
	if value == nil {
		return
	}
	s.reportTeardownPanic(value, teardownStepClose)
	if conn != nil {
		dropConn(conn)
	}
}

// reportTeardownPanic tells the operator that the teardown a panic recovery
// made panicked as well: one ERROR line with the stack under the
// internal-defect doctor code, and the same defect on the report bus. Cold
// path: at most twice per session.
func (s *Session) reportTeardownPanic(value any, step string) {
	buf := make([]byte, 4096)
	n := runtime.Stack(buf, false)
	reportEngineDefect("session teardown after a panic",
		"A BGP session was being ended after an internal failure and its teardown failed as well. "+
			"The connection was closed, and the peer may not have received a NOTIFICATION.")
	sessionLogger().Error("session teardown panic after a recovered panic",
		"code", diagnostic.CodeDoctorInternalDefect,
		"peer", s.settings.Address,
		"step", step,
		"panic", value,
		"stack", string(buf[:n]),
	)
}
