// Design: docs/architecture/core-design.md — session connect, accept, teardown
// Overview: session.go — BGP session struct and lifecycle
// Related: session_read.go — inbound message reading
// Related: session_write.go — wire write primitives

package reactor

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/report"
)

// socketRecvBufSize is the SO_RCVBUF size for BGP sessions (256KB).
// Sized at 4x the default bufio.Reader size (64KB) to absorb burst traffic
// while the application drains the kernel buffer.
const socketRecvBufSize = 262144

// socketSendBufSize is the SO_SNDBUF size for BGP sessions (64KB).
// Sized at 4x the default bufio.Writer size (16KB) to allow write batching
// without blocking on kernel buffer space.
const socketSendBufSize = 65536

// Connect initiates an outgoing TCP connection.
// If LocalAddress is configured, binds to it for outgoing connections.
// This ensures consistent source address for next-hop self resolution.
//
// This is the one rail that OWNS the connection it hands to
// connectionEstablished: it dialed it, and runOnce -- its only production caller
// (peer_run.go) -- never sees the socket and cannot close it. Every installation
// failure therefore releases it here. Accepted sockets remain owned by their
// callers until installation succeeds.
func (s *Session) Connect(ctx context.Context) error {
	s.mu.Lock()
	if s.conn != nil {
		s.mu.Unlock()
		return ErrAlreadyConnected
	}
	s.mu.Unlock()

	addr := net.JoinHostPort(s.settings.Address.String(), strconv.Itoa(int(s.settings.Port)))

	conn, err := s.dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		if s.onDialFailure != nil && ctx.Err() == nil {
			s.onDialFailure(err)
		}
		s.logFSMEvent(fsm.EventTCPConnectionFails)
		return fmt.Errorf("connect to %s: %w", addr, err)
	}

	if err := s.installConnection(conn, true); err != nil {
		closeConnQuietly(conn)
		return err
	}
	return nil
}

// awaitInstallSettled blocks until any in-flight installConnection holding
// openMu finishes transitioning the FSM (to OpenSent, DelayOpen, or teardown).
// Callers MUST NOT hold s.openMu, s.mu, s.writeMu, or Peer.mu.
func (s *Session) awaitInstallSettled() {
	s.openMu.Lock()
	s.unlockOpen()
}

// Accept accepts an incoming TCP connection.
//
// A sealed session is refused here rather than reused. The seal is one-way (see
// seal below), so this is the cheap early answer and connectionEstablished holds
// the authoritative one, under the lock that publishes s.conn.
//
// Refusing is not losing the connection, and that holds at BOTH answers: neither
// this check nor connectionEstablished's closes conn. The caller keeps it.
// acceptOrReject buffers it on ErrSessionTearingDown for a passive peer
// (reactor_connection.go) and runOnce offers it to the NEXT cycle's session,
// which is a new Session value (peer_run.go). That buffer is what reuse after a
// teardown runs on; the session value itself is never reused.
func (s *Session) Accept(conn net.Conn) error {
	if s.tearingDown.Load() {
		return ErrSessionTearingDown
	}

	s.mu.Lock()
	if s.conn != nil {
		s.mu.Unlock()
		return ErrAlreadyConnected
	}
	s.mu.Unlock()

	// Drain any stale errors from previous teardown.
	// If a teardown was queued but a new connection arrives before Run() exits,
	// the old ErrTeardown would incorrectly terminate the new session.
	// Drain all buffered errors (channel has buffer size 2).
drainLoop:
	for {
		select {
		case <-s.errChan: //nolint:errcheck // discarding stale errors from a previous teardown
		default:
			break drainLoop
		}
	}

	err := s.connectionEstablished(conn)
	if err != nil {
		return err
	}

	// Drain errChan again after connection setup.
	// A concurrent Teardown() may have sent ErrTeardown between our first
	// drain and connectionEstablished(). This second drain catches it.
drainLoop2:
	for {
		select {
		case <-s.errChan: //nolint:errcheck // discarding stale teardown error racing with new connection setup
		default:
			break drainLoop2
		}
	}

	return nil
}

// acceptWithOpen accepts a connection and processes a pre-received OPEN.
// Peer.consumeInbound calls it for a bufferedIncoming receipt, which only tests
// build. A second inbound connection keeps its own Session instead, and its OPEN
// is admitted before RFC 4271 Section 6.8 collision resolution (incomingCandidate).
func (s *Session) acceptWithOpen(conn net.Conn, peerOpen *message.Open, wire []byte) error {
	s.mu.Lock()
	if s.conn != nil {
		s.mu.Unlock()
		return ErrAlreadyConnected
	}
	s.mu.Unlock()

	// Establish connection (sends our OPEN)
	if err := s.connectionEstablished(conn); err != nil {
		return err
	}
	s.observeReceivedFrame(msgtype.TypeOPEN, wire)

	// Process the pre-received OPEN
	return s.processOpen(peerOpen)
}

// processOpen handles a pre-parsed OPEN message for acceptWithOpen. A session
// that waits for a filter's data answers it from Run (advanceOrHand).
func (s *Session) processOpen(open *message.Open) error {
	admitted, err := s.admitParsedOpen(open)
	if err != nil {
		return err
	}
	return admitted.advanceOrHand()
}

func (s *Session) tuneTCPConnection(tcp *net.TCPConn) error {
	return tuneTCPConnectionForSettings(tcp, s.settings)
}

func tuneTCPConnectionForSettings(tcp *net.TCPConn, settings *PeerSettings) error {
	_ = tcp.SetNoDelay(true)

	addr, ok := unwrapTCPAddr(tcp.RemoteAddr())
	if !ok {
		return nil
	}
	raw, err := tcp.SyscallConn()
	if err != nil {
		if settings.MinTTL != 0 {
			return fmt.Errorf("tcp raw conn: %w", err)
		}
		return nil
	}

	var sysErr error
	if err := raw.Control(func(fd uintptr) {
		intFD := int(fd)
		if addr.IP.To4() != nil {
			_ = syscall.SetsockoptInt(intFD, syscall.IPPROTO_IP, syscall.IP_TOS, 0xC0)
		} else {
			_ = syscall.SetsockoptInt(intFD, syscall.IPPROTO_IPV6, syscall.IPV6_TCLASS, 0xC0)
		}
		if settings.OutTTL != 0 {
			if err := network.SetIPTTL(intFD, addr.IP, settings.OutTTL); err != nil {
				if !network.IsIPTTLUnsupported(err) {
					sysErr = err
					return
				}

				sessionLogger().Debug("GTSM outbound TTL not supported on this platform", "peer", settings.Name, "err", err)
			}
		}
		if settings.MinTTL != 0 {
			if err := network.SetIPMinTTL(intFD, addr.IP, settings.MinTTL); err != nil {
				if !network.IsIPTTLUnsupported(err) {
					sysErr = err
					return
				}

				sessionLogger().Debug("GTSM inbound TTL gate not supported on this platform", "peer", settings.Name, "err", err)
			}
		}
		// Set socket buffers for BGP burst throughput.
		// refuse-by-default: guards socketRecvBufSize -- OS kernel buffer caps are non-fatal; BGP keeps using the kernel default receive buffer
		if err := syscall.SetsockoptInt(intFD, syscall.SOL_SOCKET, syscall.SO_RCVBUF, socketRecvBufSize); err != nil {
			sessionLogger().Debug("SO_RCVBUF not set, using OS default", "err", err)
		}
		// refuse-by-default: guards socketSendBufSize -- OS kernel buffer caps are non-fatal; BGP keeps using the kernel default send buffer
		if err := syscall.SetsockoptInt(intFD, syscall.SOL_SOCKET, syscall.SO_SNDBUF, socketSendBufSize); err != nil {
			sessionLogger().Debug("SO_SNDBUF not set, using OS default", "err", err)
		}
	}); err != nil {
		return fmt.Errorf("tcp raw conn control: %w", err)
	}
	if sysErr != nil {
		return sysErr
	}
	return nil
}

// connectionEstablished handles a new TCP connection that the peer opened.
func (s *Session) connectionEstablished(conn net.Conn) error {
	return s.installConnection(conn, false)
}

// installConnection handles a new TCP connection. dial is true for one Ze
// opened, whose peer the run loop asked about just before (peer_readiness.go).
func (s *Session) installConnection(conn net.Conn, dial bool) error {
	// Asked with no lock held: the answer reads the Peer under its own lock.
	hold := s.filterHolds != nil && s.filterHolds(dial)
	s.openMu.Lock()
	defer s.unlockOpen()
	// Tune TCP socket for BGP:
	// - TCP_NODELAY: BGP messages are application-framed and flushed
	//   explicitly via bufio.Writer, so Nagle only adds latency.
	// - IP_TOS/IPV6_TCLASS = 0xC0 (DSCP CS6, Internet Control):
	//   RFC 4271 Appendix E: BGP's TCP connection SHOULD be opened with
	//   DSCP bits 0-2 set to 110. Network devices with QoS policies
	//   prioritize CS6 traffic over regular data, reducing hold timer
	//   expiry risk under network congestion.
	// - IP_MINTTL/IPV6_MINHOPCOUNT: RFC 5082 GTSM receive-side filtering
	//   drops packets below the configured minimum TTL or Hop Limit.
	if tcp, ok := unwrapTCPConn(conn); ok {
		if err := s.tuneTCPConnection(tcp); err != nil {
			return err
		}
	}

	// INVARIANT: s.conn, s.bufReader and s.bufWriter are assigned in the same
	// critical section so that readers capturing them under s.mu.RLock() (see
	// Run loop in session.go and ReadAndProcess in session_read.go) always see
	// a consistent triple. Do not split these assignments across lock
	// acquisitions -- doing so would let a reader see "conn != nil but
	// bufReader == nil" or similar and crash on io.ReadFull.
	//
	// s.mu is nested inside s.writeMu (the lock hierarchy of Session), because
	// senders read s.bufWriter under s.writeMu and the read loop reads its
	// fields under s.mu. The wait for the write path comes first, with s.mu
	// free: a writer can hold that path while its callback wants r.mu, and the
	// holder of r.mu can want s.mu. Both are released before sendOpen below,
	// which takes s.writeMu again.
	//
	// This assignment is one of the two places a conn becomes a session, the
	// other being p.session in Peer.runOnce (peer_run.go). A sealed session never
	// gets one, and the check sits INSIDE the critical section that publishes
	// the conn because that is what decides the order against a concurrent seal
	// rather than racing it. seal stores true and teardown then reads s.conn
	// under this same s.mu (see below), so either this section runs first --
	// teardown sees the conn and the Cease goes out on it -- or teardown's read
	// runs first, in which case its store happened-before this lock and the load
	// below returns true.
	//
	// The seal is one-way: seal and endUnconnected are the only writers of
	// s.tearingDown and only ever write true. Nothing clears it, and Session.Accept must not -- it did
	// until 2026-08-11, between its own entry check and this one, which made
	// this gate read a flag the accept rail had just erased.
	//
	// What that closes is every route a stopping daemon has to a live session:
	// an inbound conn for a CONFIGURED peer (acceptOrReject -> acceptConnection
	// -> Accept), a conn a Listener had already accepted when Reactor.stop took
	// r.mu, and a dial that was in flight when the seal landed. Each would send
	// an OPEN the cancel then closes in silence (RFC 4271 Section 8.2.2,
	// ManualStop). Connect, Accept and acceptWithOpen reach the wire only
	// through here, so one gate covers all three.
	//
	// The refusal does NOT close conn, because this function does not own it on
	// two of those three rails. Accept's caller is acceptOrReject, which buffers
	// the connection on ErrSessionTearingDown for a passive peer and offers it to
	// the next cycle (reactor_connection.go); acceptWithOpen's caller is the
	// Peer run loop, which closes refused sockets itself. Closing here left both
	// holding a dead socket -- the buffered one costs the peer a whole backoff
	// when the next cycle accepts it. Connect is the one rail that owns what it
	// hands in, and it closes its own dial on this error (see Connect above).
	s.writeMu.Lock()
	s.mu.Lock()
	if s.tearingDown.Load() {
		s.mu.Unlock()
		s.writeMu.Unlock()
		return ErrSessionTearingDown
	}
	if s.conn != nil {
		s.mu.Unlock()
		s.writeMu.Unlock()
		return ErrAlreadyConnected
	}
	s.conn = conn
	s.transport.Store(connectedTransport(conn))
	readBufSize := max(env.GetInt("ze.buf.read.size", 65536), 4096)
	writeBufSize := max(env.GetInt("ze.buf.write.size", 16384), 4096)
	s.bufReader = bufio.NewReaderSize(conn, readBufSize)
	s.wireWriter = &observedBGPWriter{writer: conn, session: s, transport: s.transport.Load()}
	s.bufWriter = bufio.NewWriterSize(s.wireWriter, writeBufSize)
	s.mu.Unlock()
	s.writeMu.Unlock()
	// The tables are read only now, once address events can reach the connection.
	// openMu is held and no OPEN was exchanged, so no UPDATE is judged before.
	if err := s.rereadNextHopScope(conn); err != nil {
		s.closeConn()
		return err
	}

	if s.onTCPConnected != nil {
		s.onTCPConnected()
	}

	// Prepare the local proposal without publishing bytes while DelayOpen, or
	// the wait for a filter's data, holds. Both OPEN receive rails negotiate
	// against this exact proposal.
	if hold || s.settings.DelayOpen != 0 {
		if err := s.prepareOpen(); err != nil {
			s.closeConn()
			return err
		}
	}

	// Signal FSM.
	unsent, err := s.connectedLocked(hold)
	if err != nil {
		return err
	}
	if unsent {
		return nil
	}

	// Send OPEN message.
	if err := s.sendOpen(conn); err != nil {
		s.closeConn()
		return err
	}

	// Arm the OPEN-wait bound. ze.bgp.openwait (default 120s) is the maximum
	// time we wait for the peer's OPEN message. RFC 4271 §8.2.2 suggests "a
	// large value" for the OpenSent hold timer; we borrow the hold-timer
	// plumbing to enforce openwait. processOpen/Established state resets the
	// hold timer to the negotiated value once the peer's OPEN arrives.
	s.timers.SetHoldTime(openWaitTime())
	s.timers.StartHoldTimer()

	return nil
}

// CloseWithNotification closes the session with a specific NOTIFICATION.
// RFC 4271 §6.8: Used for collision detection to close with Cease/Connection Collision.
//
// It fires RFC 4271 Event 23 (OpenCollisionDump), not Event 2 (ManualStop),
// because the collision resolution is the local system's decision and not the
// operator's. The two events reach Idle alike; they differ on the
// ConnectRetryCounter, which §8.2.2 has Event 23 INCREMENT and Event 2 zero
// (fsm/connect_retry_counter.go). A connection lost to a collision is an
// attempt that failed, so zeroing there would erase a real retry history.
func (s *Session) CloseWithNotification(code message.NotifyErrorCode, subcode uint8) error {
	s.openMu.Lock()
	defer s.unlockOpen()
	// A terminal OPEN error or original timer expiry may already have won
	// while the collision owner waited. Its reason and event remain final.
	if s.tearingDown.Load() {
		return nil
	}
	s.closeCollision(code, subcode, true)
	return nil
}

// closeCollision owns the shared Event 23 retirement. The caller MUST hold
// openMu; notify is false only for an OPEN-less Connect/Active connection.
func (s *Session) closeCollision(code message.NotifyErrorCode, subcode uint8, notify bool) {
	s.setCloseReason(ErrCollisionDump)

	s.mu.Lock()
	conn := s.conn
	s.mu.Unlock()

	if notify {
		if conn != nil {
			s.logNotifyErr(conn, code, subcode, nil)
		}
	}

	// RFC 4271 Section 8.2.2 (OpenSent, Event 23): "releases all BGP resources".
	// The reason is set before NOTIFICATION I/O: a failed write can close the
	// transport before closeConn runs. Run must still identify the collision,
	// including when it reaches the nil-connection branch between reads.
	s.logFSMEvent(fsm.EventOpenCollisionDump)
	s.timers.StopAll()
	s.closeConn()

	select {
	case s.errChan <- ErrCollisionDump:
	default: // errChan full: the cancel goroutine already holds a signal
	}
}

// ErrCollisionDump is the close reason of a session that collision resolution
// chose to close (CloseWithNotification, RFC 4271 Event 23). Unlike ErrTeardown
// it takes the ordinary reconnect backoff: the connection was a failed attempt.
var ErrCollisionDump = errors.New("session closed by collision resolution")

// Teardown sends a Cease NOTIFICATION with the given subcode and closes.
// RFC 4486 defines Cease subcodes: 1=MaxPrefixes, 2=AdminShutdown, 3=PeerDeconfigured,
// 4=AdminReset, 5=ConnectionRejected, 6=OtherConfigChange, 7=Collision, 8=OutOfResources.
// RFC 8203 specifies that subcodes 2/4 may include a shutdown communication message.
// If shutdownMsg is non-empty and subcode is 2 or 4, it is included per RFC 8203.
// If shutdownMsg is empty, the subcode name is used as a default message.
func (s *Session) Teardown(subcode uint8, shutdownMsg string) error {
	return s.teardown(subcode, shutdownMsg, fsm.EventManualStop)
}

// teardownAutomatic is Teardown for a stop the LOCAL SYSTEM chose rather than
// the operator: a BFD session going down (peer_bfd.go), a forward-pool
// out-of-resources drop (forward_pool_congestion.go).
//
// It differs from Teardown in the FSM event alone, and that difference is
// RFC 4271 §8.2.2's: Event 8 (AutomaticStop) increments the
// ConnectRetryCounter where Event 2 (ManualStop) zeroes it. §8.1.2 defines
// Event 8 as "Local system automatically stops the BGP connection", and gives
// a prefix maximum as its example. Everything else about the teardown -- the
// Cease NOTIFICATION, the RFC 8203 shutdown communication, the close reason,
// the errChan signal -- is identical.
func (s *Session) teardownAutomatic(subcode uint8, shutdownMsg string) error {
	return s.teardown(subcode, shutdownMsg, fsm.EventAutomaticStop)
}

// seal writes s.tearingDown, as endUnconnected does before it comes here, and
// neither ever writes anything but true, so a sealed session stays sealed for
// the rest of its life. That is what lets
// connectionEstablished answer "no conn is published on this session" once,
// instead of once per rail that can reach it.
//
// Teardown seals on its way to the wire. A queued teardown seals under the peer
// lock before discarding its old unsent operations, so new API input cannot be
// discarded with them. Reactor.stop also seals every live session as part of
// the stop's own seal (peer.go, sealSession): StopForRestart notifies nobody,
// so it cannot rely on notified teardown to seal those sessions.
func (s *Session) seal() {
	s.tearingDown.Store(true)
	s.cancelSession()
	// Every teardown path seals, so every one of them stops the recovery
	// worker; stop never waits. runOnce's defer joins it.
	s.stopRecovery()
}

// endUnconnected ends a session that has no connection, with no NOTIFICATION,
// because nobody is there to read one. It reports false and changes nothing when
// a connection is up, or when another teardown came first.
//
// It decides under the s.mu hold that installConnection publishes a connection
// in. So a connection that arrives meanwhile either is up first, and the session
// keeps it, or meets the seal: installConnection then answers
// ErrSessionTearingDown and leaves it open for the peer's next cycle.
//
// Run's own goroutine calls it, and MUST hold no session lock.
func (s *Session) endUnconnected() bool {
	s.mu.Lock()
	if s.conn != nil {
		s.mu.Unlock()
		return false
	}
	if s.tearingDown.Load() {
		s.mu.Unlock()
		return false
	}
	s.tearingDown.Store(true)
	s.mu.Unlock()

	// RFC 4271 Section 8.1.2, Event 8: "Local system automatically stops the BGP
	// connection." teardownSession always answers nil.
	_ = s.teardownSession(nil, fsm.EventAutomaticStop)
	return true
}

// cancelSession cancels the session's lifecycle context, if initialized.
func (s *Session) cancelSession() {
	if s != nil && s.sessionCancel != nil {
		s.sessionCancel()
	}
}

func (s *Session) teardown(subcode uint8, shutdownMsg string, stopEvent fsm.Event) error {
	return s.teardownWith(ceaseNotice(subcode, shutdownMsg), stopEvent)
}

// teardownNotice is the NOTIFICATION a teardown sends: the code, the subcode
// and the Data field, already built. A queued teardown carries it whole, so
// the octets an operator asked for are the octets the drain sends.
type teardownNotice struct {
	code    message.NotifyErrorCode
	subcode uint8
	data    []byte
}

// ceaseNotice is the Cease every teardown Ze decides on itself sends.
// BuildCeaseData carries the Shutdown Communication only under subcodes 2 and
// 4 (RFC 9003 Section 2). When no message is given Ze sends the subcode's name
// as the communication: that is Ze's choice, so a peer's log says why the
// session ended; the RFC only says a zero length means no communication.
func ceaseNotice(subcode uint8, shutdownMsg string) teardownNotice {
	msg := shutdownMsg
	if msg == "" {
		msg = message.CeaseSubcodeString(subcode)
	}
	return teardownNotice{code: message.NotifyCease, subcode: subcode, data: message.BuildCeaseData(subcode, msg)}
}

// operatorNotice is the NOTIFICATION an operator's teardown names: any code
// and subcode, and data as the Data field, octet for octet, so nil means an
// empty Data field. Data that does not fit is refused, never cut: the command
// handler checks it first, and this is the second check. The notice keeps its
// own copy, because a queued teardown outlives the caller's slice.
func operatorNotice(code, subcode uint8, data []byte) (teardownNotice, error) {
	// RFC 4271 Section 4.1: "The maximum message size is 4096 octets." The
	// header and the two code octets leave MaxNotificationDataLen for the Data.
	if err := message.CheckNotificationData(data); err != nil {
		return teardownNotice{}, err
	}
	return teardownNotice{code: message.NotifyErrorCode(code), subcode: subcode, data: slices.Clone(data)}, nil
}

// teardownWith ends the session with notice as its NOTIFICATION.
func (s *Session) teardownWith(notice teardownNotice, stopEvent fsm.Event) error {
	return s.teardownSession(&notice, stopEvent)
}

// teardownSession owns cleanup for both notified closes and the silent
// Connect/Active strict-mode configuration-change clauses. A nil notice means
// the protocol explicitly calls for dropping TCP without a NOTIFICATION.
func (s *Session) teardownSession(notice *teardownNotice, stopEvent fsm.Event) error {
	conn := s.beginTeardown(stopEvent)

	if conn != nil && notice != nil {
		s.logNotifyErr(conn, notice.code, notice.subcode, notice.data)
	}

	// The close comes BEFORE the stop event. The event runs the Peer's leave
	// arm on this goroutine, and the arm can be held for as long as the
	// session's buffered UPDATEs take to publish; a close behind it would
	// leave the socket open and Run in its read for that long. The close holds
	// no session lock, so the read loop and Run can reach the FSM ahead of
	// this goroutine: they deliver the stop event beginTeardown recorded, never
	// Event 18 (endEvent), and the event below then finds Idle, where the FSM
	// ignores a stop (fsm.handleIdle).
	s.closeConn()
	s.endTeardown(stopEvent)
	return nil
}

// endEvent is the FSM event a goroutine delivers when it finds the session's
// connection gone and no teardown of its own: the read loop on a closed
// connection, and the Peer's session end when Run returned with the FSM still
// in Established. It is the stop event of the teardown that began, when one
// did, because that teardown is why the connection went, and Event 18
// (TcpConnectionFails) otherwise. Safe for concurrent use.
func (s *Session) endEvent() fsm.Event {
	if stop := s.stopEvent.Load(); stop != nil {
		return *stop
	}
	return fsm.EventTCPConnectionFails
}

// ceaseAfterPanic ends the session after a panic boundary recovered a panic:
// the one of its read task (Session.Run), and the forward worker's
// (teardownPeerAfterForwardPanic). It MUST NOT block: the write path may be
// held by a writer that is itself stuck, so it waits for writeMu no longer
// than holdExpiryNotifyDeadline (tryNotificationWithin), and when the path
// stays held the close routine closes the socket without the NOTIFICATION and
// says so (closeConnWithin).
//
// It MUST NOT panic either: it runs inside its caller's recovery, where a
// second panic ends the daemon. The NOTIFICATION and the close go through the
// write path that may be the one that panicked, so each has a boundary of its
// own (ceaseNotifyAfterPanic, closeAfterPanic in session_panic_teardown.go).
func (s *Session) ceaseAfterPanic() {
	conn := s.beginTeardown(fsm.EventAutomaticStop)
	if conn == nil {
		s.endTeardown(fsm.EventAutomaticStop)
		return
	}
	s.ceaseNotifyAfterPanic(conn)
	s.closeAfterPanic(conn, holdExpiryNotifyDeadline)
	s.endTeardown(fsm.EventAutomaticStop)
}

// ceaseNotifyAfterPanic sends the Cease / Unspecific of ceaseAfterPanic. A
// panic in the write stops here (containNotifyPanic).
func (s *Session) ceaseNotifyAfterPanic(conn net.Conn) {
	defer s.containNotifyPanic()

	// A recovered panic is a Ze defect, not one of the fatal errors of RFC 4271
	// Section 6, so the session ends with a Cease, as Event 8 (AutomaticStop).
	// RFC 4271 Section 6.7: "In the absence of any fatal errors (that are
	// indicated in this section), a BGP peer MAY choose, at any given time, to
	// close its BGP connection by sending the NOTIFICATION message with the
	// Error Code Cease."
	// RFC 4486 Section 4 names no subcode for an internal failure, so:
	// RFC 4271 Section 4.5: "If no appropriate Error Subcode is defined, then a
	// zero (Unspecific) value is used for the Error Subcode field."
	err := s.tryNotificationWithin(conn, message.NotifyCease, message.NotifyCeaseUnspecific,
		holdExpiryNotifyDeadline)
	// A busy write path is not logged here: the sender left its mark, and the
	// close that follows reports that no NOTIFICATION was sent and interrupts
	// the writer without waiting for the path again.
	if err != nil {
		if !errors.Is(err, errWritePathBusy) {
			sessionLogger().Warn("notification send failed",
				"peer", s.settings.Address,
				"notify-code", message.NotifyCease,
				"code", codeDoctorBGPSessionDropped,
				"subcode", notifySubcodeValue(message.NotifyCease, message.NotifyCeaseUnspecific),
				"error", err,
			)
		}
	}
}

// beginTeardown seals the session, records stopEvent as the event that ends it
// and ErrTeardown as the close reason, and stops the timers, then answers the
// connection the NOTIFICATION goes to, nil when none is up. The stop event is
// recorded first, before anything can close the connection, so that whichever
// goroutine tells the FSM the session ended tells it this event (endEvent).
// Every teardown MUST call endTeardown with the same event after it.
func (s *Session) beginTeardown(stopEvent fsm.Event) net.Conn {
	// The first teardown wins, as the first close reason does.
	s.stopEvent.CompareAndSwap(nil, &stopEvent)

	// Recorded before the seal, which cancels the session's context: Run can wait
	// on that context for a filter's data, and reads the reason when it wakes
	// (awaitEnd).
	s.setCloseReason(ErrTeardown)
	// Sealed before the connection is read: a conn published after this point
	// would carry a session the caller believes it has just ended.
	s.seal()

	s.timers.StopAll()

	s.mu.Lock()
	conn := s.conn
	s.mu.Unlock()
	return conn
}

// endTeardown delivers stopEvent to the FSM and wakes Run's cancel goroutine.
// It MUST be called after beginTeardown and after the connection is closed.
// The event finds Idle, and changes nothing, when the read loop or the Peer's
// session end delivered it first (endEvent).
func (s *Session) endTeardown(stopEvent fsm.Event) {
	s.logFSMEvent(stopEvent)

	// Signal errChan so the cancel goroutine in Run() exits cleanly.
	// Non-blocking: channel may be full if cancel goroutine already consumed
	// a signal, or Run() may have already exited.
	select {
	case s.errChan <- ErrTeardown:
	default: // errChan full or closed — cancel goroutine already processed a signal
	}
}

// closeClearWait is how long a close waits, once the socket is closed, for a
// write path it could not take: a writer blocked on that socket has failed and
// let go by then. Only a writer that waits on something else outlasts it.
const closeClearWait = time.Second

// closeFlushBudget is the write budget of a close's final flush: what
// bufWriter still holds, a NOTIFICATION included, has this long to leave.
const closeFlushBudget = time.Second

// closeDrainWait is how long a close reads what the peer still sends after
// the FIN, so that Close sends a FIN and no RST.
const closeDrainWait = 100 * time.Millisecond

// closeClaimWait is how long a close waits for another close of the same
// connection that holds the claim on its socket (awaitClaimedClose). It
// outlasts the longest a claimant legitimately takes from its claim to its
// end. With the write path, that is its flush to a peer that reads nothing
// (closeFlushBudget), its drain (closeDrainWait) and then its wait for a
// writer that took the path meanwhile, before it clears the fields
// (closeClearWait): 2.1 seconds. Behind a held path it is closeClearWait
// alone. One more closeDrainWait covers the scheduling between the claimant's
// steps, which makes 2.2 seconds.
const closeClaimWait = closeFlushBudget + closeDrainWait + closeClearWait + closeDrainWait

// writePathHeldFix is what an operator does about a close behind a held write
// path. The usual cause is on the peer, so no ze command clears it. The other
// cause is a writer that waits on a plugin. The doctor has rows for a plugin
// that stopped, crashed, or whose event batches failed or took over
// process.DeliverySlowThreshold (doctor-plugin-delivery-failed), each with
// its own fix. It has no row for a plugin that is still holding one batch:
// that row appears when the batch ends. So the step names what the doctor
// does show, and promises no row. It fits report.FixMax.
const writePathHeldFix = "on the peer, find why its BGP process stopped reading (CPU load, a stalled process); " +
	"ze connects to it again by itself. If the peer reads normally, look for a plugin that stopped, crashed " +
	"or is slow to take events: run `ze show doctor`"

// closeConn closes the session's connection through the one close routine
// (closeConnWithin), waiting for the write path no longer than closeWait.
// Safe for concurrent use. A second close of one connection closes nothing
// and reports no held path, and returns once the first has finished, so a
// close that returned means the connection is no longer installed. It still
// writes the line of a NOTIFICATION that found the path busy, when it took
// that mark and no close reported a held path (reportUnsentNotification).
// The one exception is a writer that keeps the path while it waits on a
// plugin: the fields stay set on a closed socket, and a later close of that
// connection returns at once. The caller MUST NOT hold s.mu or the write
// path.
func (s *Session) closeConn() {
	s.closeConnWithin(s.closeWait())
}

// closeWait is how long a close may wait for the write path: one second when
// a hold timer or a Send Hold Timer expiry ended the session, because the
// timer has already waited the peer out, and the control budget for every
// other close, so a healthy session whose write path is busy for a moment
// still gets its final flush.
func (s *Session) closeWait() time.Duration {
	if reason := s.closeReason.Load(); reason != nil {
		if errors.Is(*reason, ErrHoldTimerExpired) {
			return holdExpiryNotifyDeadline
		}
		if errors.Is(*reason, ErrSendHoldTimerExpired) {
			return holdExpiryNotifyDeadline
		}
	}
	return s.controlWriteDeadline()
}

// closeConnWithin is the one close routine of a session connection. No close
// waits on a writer that the close itself would unblock:
//
//  1. It stops the Send Hold Timer.
//  2. It reads the connection under s.mu and lets s.mu go. No connection is
//     nothing to do. One another close already claimed (claimSocket) is
//     nothing to close or report: this close only waits, no longer than
//     closeClaimWait, for the claimant to finish, and clears the fields if
//     the claimant could not (awaitClaimedClose). The close is
//     idempotent per connection, and it never seals the session, because an
//     unsealed Session takes a second connection (a passive peer's Run and
//     Accept). A close that leaves here, or at the lost claim of step 4,
//     holding the mark of a NOTIFICATION that found the path held, says so
//     itself when no close reported a held path (reportUnsentNotification):
//     the claimant did not hold the mark, and the sender logged nothing.
//  3. It waits for the write path no longer than wait, with no session lock
//     held. It does not wait at all when the NOTIFICATION sent just before
//     already found the path held (notifyMetBusyPath): a holder of openMu
//     then waits once behind a writer that was already stuck when the
//     NOTIFICATION asked for the path.
//  4. The path came free: the close claims the socket under the path
//     (claimSocketWithPath), and closeFlushed flushes what bufWriter holds,
//     sends the FIN, drains and closes, so the peer reads a NOTIFICATION
//     that was written. The claim's done channel is closed by a defer
//     registered before the flush, the drop and every report, so a panic in
//     one of them does not leave the other closes waiting closeClaimWait.
//     The path stayed held: the close claims
//     the socket, the log says what the peer was not sent, and dropConn fails
//     the writer's socket write and closes the socket. A close that finds the
//     claim taken, because another close of this connection got there while
//     it waited, reports no held path and closes nothing, and leaves as in
//     step 2.
//  5. It clears the connection fields under s.mu and the write path, taking
//     the path under s.mu only when it is free (clearClosedConn). When the
//     path is still held it waits for it closeClearWait with no lock held and
//     tries once more. A writer that waits on a plugin outlasts that: the
//     fields then stay set, socketClosed names the connection, and every
//     reader of s.conn meets a closed socket.
//
// Safe for concurrent use. The caller MUST NOT hold s.mu or the write path.
func (s *Session) closeConnWithin(wait time.Duration) {
	// Run and standalone readers share this terminal-completion wake. It is
	// deferred first, so it runs last and no admission waiter wakes under a
	// session lock.
	defer s.stopAdmission()
	// The Send Hold Timer takes sendHoldMu, which no step below holds.
	s.stopSendHoldTimer()
	// Do not clear DelayOpen here: the cancel goroutine can close a failed
	// writer's socket before Event 18 is delivered. Its failure owner must
	// still see the running timer. Run's retireSessionTimers and the Peer's
	// stopSessionTimers stop all protocol timers when the Session finishes.

	// Taken whether or not a connection is installed, so the mark never
	// outlives the close it was left for.
	notifyMissed := s.notifyMetBusyPath.Swap(false)

	s.mu.RLock()
	conn := s.conn
	s.mu.RUnlock()
	if conn == nil {
		// Another close finished with the connection the NOTIFICATION was for.
		s.reportUnsentNotification(wait, notifyMissed)
		return
	}
	if s.socketClosedIs(conn) {
		// Another close claimed this socket: it closed it behind a held write
		// path, or it is closing it under the path now. This close closes
		// nothing and reports no held path, and it still does not return with
		// the connection installed: it waits for the claimant to finish.
		s.awaitClaimedClose(conn)
		s.reportUnsentNotification(wait, notifyMissed)
		return
	}

	pathWait := wait
	if notifyMissed {
		pathWait = 0
	}
	pathFree := s.writeMu.LockWithin(s.clock, pathWait)
	var claim *socketClaim
	if pathFree {
		// Claimed here and not inside the flush, so the defer below that lets
		// the other closes go is registered before anything that can panic.
		claim = s.claimSocketWithPath(conn)
		if claim == nil {
			s.writeMu.Unlock()
		}
	} else {
		// Claimed before anything is reported or closed. Another close can
		// have taken this connection while this one waited: it dropped the
		// socket, or it holds the path for its own flush and drain, which a
		// wait as short as holdExpiryNotifyDeadline does not outlast. Either
		// way the socket is that close's, the path was not held by a stuck
		// writer for this close to report, and one close gives one line and
		// one event. The read loop, which wakes on the closed socket and
		// closes too, finds the claim the same way.
		claim = s.claimSocketForDrop(conn)
	}
	if claim == nil {
		// Another close finished with this connection or holds its socket.
		s.awaitClaimedClose(conn)
		s.reportUnsentNotification(wait, notifyMissed)
		return
	}
	// Every other close of this connection waits for this one to finish, its
	// attempt to clear the fields included. Deferred before the flush, the
	// drop and the report, so a panic in any of them still lets them go.
	defer close(claim.done)

	if pathFree {
		s.closeFlushed(conn)
		// The close that closes the socket is the one that says a NOTIFICATION
		// was due and not sent, once the socket is closed.
		if notifyMissed {
			s.reportWritePathHeld(wait, notifyMissed)
		}
	} else {
		// RFC 4271 Section 8.2.2, Event 10: "sends a NOTIFICATION message
		// with the Error Code Hold Timer Expired,"
		// Behind a held write path that action is not performed, here and for
		// every other close that owes a NOTIFICATION. The sender waited for the
		// path (one second for a hold timer, the control budget otherwise) and
		// the writer that holds it is blocked on a peer that accepts no data,
		// or on a plugin, so no octet of the NOTIFICATION can be put on this
		// connection behind what that writer has half written. The actions
		// that follow do not wait for it: "drops the TCP connection," is
		// dropConn below.
		//
		// Reported before the socket closes: the line is the only record of
		// what the peer was not sent.
		s.reportWritePathHeld(wait, notifyMissed)
		dropConn(conn)
	}

	// A writer blocked on the socket this close just closed fails and lets go
	// within closeClearWait.
	s.clearClosedConnWithin(conn, closeClearWait)
}

// reportUnsentNotification is the record of a NOTIFICATION that found the
// write path held, made by the close that took its mark (notifyMetBusyPath)
// and then closed nothing, because another close of that connection claimed
// the socket or had finished with it. The sender logged nothing
// (logNotifyOutcome) and the other close did not hold the mark, so without
// this line nothing says the peer was not told why the session ended. One
// close takes the mark, so the line is written once. It is not written when
// a close of this session already reported a held write path
// (writePathHeldReported): that line names the same cause. The caller MUST
// call it after it waited for the claimant (awaitClaimedClose), whose own
// report is made by then.
func (s *Session) reportUnsentNotification(wait time.Duration, notifyMissed bool) {
	if !notifyMissed {
		return
	}
	if s.writePathHeldReported.Load() {
		return
	}
	s.reportWritePathHeld(wait, true)
}

// clearClosedConnWithin is the last step of the close that claimed conn's
// socket: it clears the connection fields that name conn, waiting for the
// write path no longer than wait when it is held. No session lock is held
// across the wait. Only the claimant calls it, so nothing else probes the path
// between its wait and its clear; every other close waits for the claimant
// (awaitClaimedClose). The claimant therefore returns with the connection no
// longer installed, with one exception: a holder of the path that outlasts
// wait. That is a writer waiting on something else than the socket (a plugin
// that does not take its events). The fields then stay set: the socket is
// closed, so every later write and read on it fails. The caller MUST NOT hold
// s.mu or the write path.
func (s *Session) clearClosedConnWithin(conn net.Conn, wait time.Duration) {
	if s.clearClosedConn(conn) {
		return
	}
	if !s.writeMu.LockWithin(s.clock, wait) {
		return
	}
	s.writeMu.Unlock()
	s.clearClosedConn(conn)
}

// closeFlushed closes conn the way that lets the peer read what was written
// to it: flush, FIN, drain, close. The caller MUST hold the write path and the
// claim on conn's socket (claimSocketWithPath), and MUST NOT hold s.mu.
// closeFlushed releases the path, by defer, so a panic in the flush cannot
// leave it held for every later writer of this session.
//
// The caller took the claim before this flush, so a close that gives up on
// the path while this one holds it for the flush and the drain finds the
// claim, reports no held path and does not cut the flush short
// (closeConnWithin).
func (s *Session) closeFlushed(conn net.Conn) {
	defer s.writeMu.Unlock()
	// The claim keeps every later close away from this socket, so this call
	// closes it on every way out, a panic in the flush included. Deferred
	// after the unlock above, it runs before it: the socket is closed under
	// the write path.
	// RFC 4271 Section 8.2.2: "drops the TCP connection"
	defer closeConnQuietly(conn)

	if s.bufWriter != nil {
		if s.bufWriter.Buffered() > 0 {
			// A socket that refuses the budget is closed: nothing can be
			// flushed to it. The flush is the last write before the FIN, and
			// the connection closes whatever it answers.
			if s.armWriteBudget(closeFlushBudget) == nil {
				_ = s.bufWriter.Flush()
			}
		}
		s.commitAIGPWrites(false)
	}
	// Graceful close: send FIN (not RST) so the remote side can read any
	// pending NOTIFICATION before the connection is torn down. A plain Close
	// sends RST when unread data is in the receive buffer, which can cause the
	// remote kernel to discard our outbound data before the application reads
	// it.
	if tcp, ok := unwrapTCPConn(conn); ok {
		if cwErr := tcp.CloseWrite(); cwErr == nil {
			// FIN sent. Drain unread data so Close sends FIN instead of RST.
			// A refused read deadline ends the drain at once.
			_ = tcp.SetReadDeadline(s.clock.Now().Add(closeDrainWait))
			// The drain ends on its deadline or on a reset: its error is how
			// it ends, and the close goes on either way.
			_, _ = io.Copy(io.Discard, tcp)
		}
		// If CloseWrite failed, the socket is already broken: skip the drain.
	}
	// The deferred close ends the socket, and with it the budget the flush
	// armed: there is no deadline left for releaseWrites to clear, and none
	// for the next taker to meet. A socket that a failed write already closed
	// answers an error to that close, and is closed either way.
	s.writeBudgetArmed = false
	// bufReader is NOT nilled: Run may have captured conn before this close
	// and will read next. The stale bufReader wrapping the closed conn returns
	// a read error, which readAndProcessMessage handles as ErrConnectionClosed.
	// connectionEstablished replaces bufReader and bufWriter on reconnection.
}

// writeDeadlinePassed is a write deadline in the past whatever clock a session
// runs on: setting it fails a write blocked in the kernel on that socket.
var writeDeadlinePassed = time.Unix(1, 0)

// dropConn closes conn without the write path: the close step of a close
// that found the path held by another writer, and of a writer that gives up
// its own connection with a partial frame on it (sendUpdateCounted). It
// expires the socket's write deadline first, which fails a write blocked in
// the kernel on this socket, so that writer retires and lets the path go.
// Nothing is flushed and no NOTIFICATION is sent. Safe for concurrent use.
func dropConn(conn net.Conn) {
	// RFC 9687 Section 5: "If the local system does not send any BGP messages
	// within the period specified in SendHoldTime, then a NOTIFICATION message
	// with the "Send Hold Timer Expired" Error Code MAY be sent and the BGP
	// connection MUST be closed."
	// The MAY is not taken here: the writer that holds the path is the reason
	// nothing can be sent, and the MUST does not wait for it. A socket that
	// refuses the deadline is closed already, which is the aim.
	_ = conn.SetWriteDeadline(writeDeadlinePassed)
	// RFC 4271 Section 8.2.2: "drops the TCP connection"
	closeConnQuietly(conn)
}

// claimSocket makes the caller the one close that closes conn's socket. It
// answers the claim it took, and nil when another close of this connection
// holds the claim: that close dropped the socket, or is flushing and closing
// it under the write path right now. One connection therefore gets one close
// step and one held-path report, however many closes race for it.
//
// The caller MUST hold s.mu or the write path and have read s.conn == conn
// under it, so the claim cannot land on a connection whose fields a finished
// close has cleared (clearClosedConn clears s.conn and the claim together,
// under both locks). The loop ends: a swap fails only when another close
// stored its claim in between, and the next pass reads that claim.
//
// The claimant MUST close the claim's done channel once it has finished with the
// connection, its attempt to clear the fields included: that is what every
// other close of the connection waits for (awaitClaimedClose).
func (s *Session) claimSocket(conn net.Conn) *socketClaim {
	claim := &socketClaim{conn: conn, done: make(chan struct{})}
	for {
		claimed := s.socketClosed.Load()
		if claimed != nil {
			if claimed.conn == conn {
				s.captureSelectedRefreshClose(claimed)
				return nil
			}
		}
		if s.socketClosed.CompareAndSwap(claimed, claim) {
			s.captureSelectedRefreshClose(claim)
			return claim
		}
	}
}

// socketClaim is one close's claim on a connection's socket (claimSocket).
type socketClaim struct {
	conn net.Conn
	// done is closed by the claimant when it has finished with conn: the
	// socket is closed and the fields were cleared, or could not be because a
	// writer kept the write path past closeClearWait.
	done chan struct{}
}

// claimSocketWithPath is claimSocket for a close that holds the write path:
// it reads s.conn under that path, one of the two locks it is written under.
// It answers nil, with nothing claimed, when another close finished with conn
// or claimed it while this one waited for the path. The caller MUST hold the
// write path, keeps it on either answer, and MUST close the done channel of
// the claim it gets (closeConnWithin).
func (s *Session) claimSocketWithPath(conn net.Conn) *socketClaim {
	if s.conn != conn {
		// No claim: another close finished with conn. closeConnWithin reads a
		// nil claim as "not this close's socket" and closes nothing.
		return nil
	}
	return s.claimSocket(conn)
}

// claimSocketForDrop is claimSocket for a close that does not hold the write
// path: it reads s.conn under s.mu. The caller MUST NOT hold s.mu.
func (s *Session) claimSocketForDrop(conn net.Conn) *socketClaim {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.conn != conn {
		// No claim: another close finished with conn. closeConnWithin reads a
		// nil claim as "not this close's socket" and reports no held path.
		return nil
	}
	return s.claimSocket(conn)
}

// awaitClaimedClose is what a close does with a connection whose socket
// another close has claimed. It closes and reports nothing. It waits for the
// claimant to finish, no longer than closeClaimWait and with no lock held, so
// that it does not return over a connection that is still installed: Accept,
// Connect and the Peer's next attempt read that (ErrAlreadyConnected,
// Conn() == nil). It waits on the claim and never on the write path: two
// closes that both probed the path could each find it taken by the other's
// probe and each leave the fields set.
//
// When the claimant has finished and the fields still name conn, a writer kept
// the path past the claimant's own wait (a writer that waits on a plugin). One
// more attempt to clear is made, and the fields stay set if it still holds
// the path: the socket is closed, so every later write and read on it fails.
// A claim whose close already finished costs no wait. The caller MUST NOT hold
// s.mu or the write path.
func (s *Session) awaitClaimedClose(conn net.Conn) {
	if claim := s.socketClosed.Load(); claim != nil {
		if claim.conn == conn {
			s.awaitClaim(claim)
		}
	}
	s.clearClosedConn(conn)
}

// awaitClaim waits for claim's close to finish, no longer than closeClaimWait.
// A finished claim costs no timer.
func (s *Session) awaitClaim(claim *socketClaim) {
	select {
	case <-claim.done:
		return
	default: // Still at work: wait for it below.
	}
	timer := s.clock.NewTimer(closeClaimWait)
	defer timer.Stop()
	select {
	case <-claim.done:
	case <-timer.C():
	}
}

// socketClosedIs reports whether a close already claimed conn's socket
// (claimSocket): the socket is closed, or is being closed under the write
// path. Safe for concurrent use.
func (s *Session) socketClosedIs(conn net.Conn) bool {
	closed := s.socketClosed.Load()
	if closed == nil {
		return false
	}
	return closed.conn == conn
}

// clearClosedConn clears the connection fields that name conn, whose socket is
// closed, under s.mu and the write path. It takes them against the lock
// hierarchy of Session, which is safe because it only tries the path: nothing
// waits for the path under s.mu. It reports whether the fields no longer name
// conn. The caller MUST NOT hold s.mu or the write path.
func (s *Session) clearClosedConn(conn net.Conn) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn != conn {
		return true
	}
	if !s.writeMu.TryLock() {
		return false
	}
	s.conn = nil
	s.transport.Store(nil)
	s.socketClosed.Store(nil)
	s.clearReplayStateLocked()
	s.writeMu.Unlock()
	return true
}

// reportWritePathHeld tells the operator a close met a write path another
// writer held: one ERROR line and the same problem as an error event on the
// report bus, which `show doctor` and `show errors` print. notifyMissed says a
// NOTIFICATION was due and could not be sent for that reason; otherwise the
// close itself waited wait for the path and gave up.
func (s *Session) reportWritePathHeld(wait time.Duration, notifyMissed bool) {
	s.writePathHeldReported.Store(true)
	peerAddr := s.settings.Address.String()
	if notifyMissed {
		sessionLogger().Error("no NOTIFICATION was sent to the peer: another writer held the "+
			"session's write path, so the connection is closed without one",
			"peer", peerAddr,
			"fix", writePathHeldFix, "code", codeDoctorBGPWritePathHeld)
		report.RaiseErrorFix(reportSourceBGP, codeDoctorBGPWritePathHeld, peerAddr,
			"BGP session closed: no NOTIFICATION was sent to peer "+peerAddr+
				", another writer held the session's write path",
			writePathHeldFix, map[string]any{"notification": "not-sent"})
		return
	}
	sessionLogger().Error("BGP connection closed while another writer held the session's write path: "+
		"what that writer had not sent to the peer is dropped",
		"peer", peerAddr, "waited", wait,
		"fix", writePathHeldFix, "code", codeDoctorBGPWritePathHeld)
	report.RaiseErrorFix(reportSourceBGP, codeDoctorBGPWritePathHeld, peerAddr,
		"BGP session closed: another writer held the write path of the session to peer "+peerAddr+
			" for "+wait.String()+"; what it had not sent is dropped",
		writePathHeldFix, map[string]any{"waited": wait.String()})
}

// setCloseReason atomically stores why the connection is being closed.
// Only the first reason wins — subsequent calls are no-ops. A teardown owner
// must record its cause before NOTIFICATION I/O: a failed write retires the
// transport and wakes Run, which must not mistake that consequence for its cause.
// It reports whether err became the reason: a caller that reports the close to
// the operator does so only when its reason won (recordWriteFailure).
func (s *Session) setCloseReason(err error) bool {
	return s.closeReason.CompareAndSwap(nil, &err)
}

// sessionTransport keeps the connection's socket identity and actual local OPEN
// identity, never mutable configuration or the identity of a replacement epoch.
type sessionTransport struct {
	local                 netip.Addr
	localString           string
	localPort, remotePort uint16
	// sendOpen MUST publish the built OPEN's ASN before writing its first byte.
	// Observers MUST load this once-set value instead of configured LocalAS.
	localAS atomic.Uint32
}

// connectedLocalAddress answers the local endpoint of session's TCP connection,
// the address the peer reaches this speaker on, when a next hop can carry it.
// It answers the zero Addr, which every caller tests with IsValid, for a nil
// session, a session not yet connected, and an unspecified or multicast
// endpoint. Next-hop self reads it on the announce rail (resolveNextHop) and
// on both forward rails (precomputeNextHop), so the rails send one address.
func connectedLocalAddress(session *Session) netip.Addr {
	if session == nil {
		return netip.Addr{}
	}
	transport := session.transport.Load()
	if transport == nil {
		return netip.Addr{}
	}
	local := transport.local
	if !local.IsValid() {
		return netip.Addr{}
	}
	if local.IsUnspecified() {
		return netip.Addr{}
	}
	if local.IsMulticast() {
		return netip.Addr{}
	}
	return local
}

func connectedTransport(conn net.Conn) *sessionTransport {
	endpoints := &sessionTransport{}
	if addr, ok := unwrapTCPAddr(conn.LocalAddr()); ok {
		local := addr.AddrPort()
		endpoints.local = local.Addr().Unmap()
		endpoints.localString = endpoints.local.String()
		endpoints.localPort = local.Port()
	}
	if addr, ok := unwrapTCPAddr(conn.RemoteAddr()); ok {
		endpoints.remotePort = addr.AddrPort().Port()
	}
	return endpoints
}
