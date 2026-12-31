// Design: docs/architecture/core-design.md — wire write primitives and Send* methods
// RFC: standards/rfc/short/rfc9687.md — the Send Hold Timer, Sections 4.3 and 5
// Overview: session.go — BGP session struct and lifecycle
// Related: session_read.go — inbound message reading (symmetric counterpart)
// Related: session_connection.go — session connect, accept, teardown

package reactor

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"time"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"

	"github.com/ze-software/ze/internal/component/bgp/drainverdict"
	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// controlWriteDeadlineMin is the minimum write deadline for control messages.
const controlWriteDeadlineMin = 10 * time.Second

// metaKeyReplay marks a re-advertisement of an existing Adj-RIB-Out entry.
const metaKeyReplay = "replay"

// holdExpiryNotifyDeadline bounds the write of the RFC 4271 Section 8.2.2
// Event 10 NOTIFICATION (session.go, the OnHoldTimerExpires callback).
//
// The obligation is to send it, not to wait for a peer that will not read it.
// controlWriteDeadlineMin above would let a peer whose receive window is shut
// hold the teardown open for ten seconds ON TOP of the hold time, delaying the
// one thing the hold timer exists to do, for a peer that has already been
// silent for a full hold time and is now refusing bytes as well. One second is
// far beyond what a healthy socket needs for 21 octets, so conformance is
// unaffected wherever the peer can receive at all.
const holdExpiryNotifyDeadline = time.Second

// sendKeepalive sends a KEEPALIVE message.
func (s *Session) sendKeepalive(conn net.Conn) error {
	return s.writeMessage(conn, message.NewKeepalive())
}

// notifySubcodeValue renders a NOTIFICATION subcode for a log line: the RFC name when the
// message package exports a table for that error code, the wire number otherwise.
//
// Only Cease exports one (message.CeaseSubcodeString), and it is already the reactor's
// spelling for Cease subcodes at session_handlers.go:294 and session_connection.go:441, so
// this reads the same table rather than growing a second one. The header/OPEN/UPDATE/FSM/
// ROUTE-REFRESH subcode tables are unexported in message, and copying them here is exactly
// the duplicated enumeration ai/rules/evidence.md forbids -- those stay numeric
// until message exports a lookup.
//
// Cold path: at most one call per session teardown.
func notifySubcodeValue(code message.NotifyErrorCode, subcode uint8) any {
	if code == message.NotifyCease {
		return message.CeaseSubcodeString(subcode)
	}
	return subcode
}

// sendNotification sends a NOTIFICATION message.
// Increments the notification counter only after a successful write; the
// onNotifSent hook fires either way, because a refused write is still the
// reason this session ended.
func (s *Session) sendNotification(conn net.Conn, code message.NotifyErrorCode, subcode uint8, data []byte) error {
	return s.sendNotificationWithin(conn, code, subcode, data, s.controlWriteDeadline())
}

// sendNotificationWithin is sendNotification with a caller-chosen deadline,
// which bounds the wait for the write path and then the write. See
// writeMessageWithin. When the path stayed held it answers errWritePathBusy:
// nothing was sent, and the hook below still records the reason with
// delivered=false, as it does for a refused write. It also leaves the mark the
// close that follows takes (notifyMetBusyPath), so that close does not wait
// for the same writer a second time.
func (s *Session) sendNotificationWithin(conn net.Conn, code message.NotifyErrorCode, subcode uint8, data []byte, deadline time.Duration) error {
	s.beginNotification()
	notif := &message.Notification{
		ErrorCode:    code,
		ErrorSubcode: subcode,
		Data:         data,
	}
	err := s.writeMessageWithin(conn, notif, deadline)
	if errors.Is(err, errWritePathBusy) {
		s.notifyMetBusyPath.Store(true)
	}
	return s.notificationWritten(code, subcode, err)
}

// tryNotificationWithin is sendNotificationWithin for a caller that reports a
// busy write path itself: on errWritePathBusy it fires no hook and logs
// nothing. The panic guard of Session.Run is its caller, because the write path
// may belong to a writer that is itself stuck (ceaseAfterPanic).
func (s *Session) tryNotificationWithin(conn net.Conn, code message.NotifyErrorCode, subcode uint8, deadline time.Duration) error {
	s.beginNotification()
	notif := &message.Notification{ErrorCode: code, ErrorSubcode: subcode}
	err := s.writeMessageWithin(conn, notif, deadline)
	if errors.Is(err, errWritePathBusy) {
		// Nothing was attempted, so the peer-last-error hook below does not fire.
		// The mark tells the close that follows, which reports that no
		// NOTIFICATION was sent and does not wait for the path again.
		s.notifyMetBusyPath.Store(true)
		return err
	}
	return s.notificationWritten(code, subcode, err)
}

// beginNotification retires every timer and seals ordinary writers before
// acquiring the terminal writer. An already queued DelayOpen callback cannot
// append OPEN after refusal, even while the NOTIFICATION write is blocked.
func (s *Session) beginNotification() {
	s.seal()
	s.timers.Retire()
	s.retireSendHoldTimer()
	if s.beforeNotification != nil {
		s.beforeNotification()
	}
}

// notificationWritten logs and reports the outcome err of one NOTIFICATION
// write, and returns err.
func (s *Session) notificationWritten(code message.NotifyErrorCode, subcode uint8, err error) error {
	delivered := err == nil
	if delivered {
		// A NOTIFICATION is the only wire signal that ZE, rather than the peer or the
		// network, ended this session -- and it produced a counter, a Prometheus label and
		// a report-bus entry, but no log line at all. An operator tailing stderr saw the
		// session go down with no reason, and a test asserting "ze did not answer this
		// UPDATE with a NOTIFICATION" had nothing on stderr to match, so it could only
		// fail later by timeout (test/plugin/rfc7606-relay-one-field.ci).
		//
		// WARN because a NOTIFICATION is always an abnormal end, and cold enough to afford
		// it: at most one per session teardown. The code/subcode are the two fields that
		// say WHY, and `ze show diagnostic` has no entry for a raw BGP error code -- which is an
		// argument for emitting the name that DOES exist, not for `code=3`. Both are
		// logged as their RFC names (ai/rules/cli.md leg 2, the evidence;
		// ai/rules/evidence.md, since message already owns the tables).
		sessionLogger().Warn("notification sent",
			"peer", s.settings.Address,
			"notify-code", code,
			"subcode", notifySubcodeValue(code, subcode),
			"code", codeDoctorBGPNotificationSent,
			"fix", peerShowFix(s.settings.Address.String()),
		)
	}
	// RFC 9384 Section 4: "When there is a total loss of connectivity between
	// two BGP speakers, it may not have been possible for the Cease
	// NOTIFICATION message to have been sent.  Even so, BGP speakers SHOULD
	// provide this reason as part of their operational state."
	//
	// So the hook fires on a refused write as well, carrying delivered=false.
	// The peer records the reason under plugin.NotifSendFailed, counts no
	// message and raises no notification-sent report: the operator gets the
	// reason AND can tell it from a reason the peer was told.
	if s.onNotifSent != nil {
		s.onNotifSent(uint8(code), subcode, delivered)
	}
	return err
}

// writeMessage writes a BGP message directly into the session buffer.
// Always flushes immediately -- used for KEEPALIVE, OPEN, NOTIFICATION.
// The control-message budget bounds both its wait for the write path and its
// write (writeMessageWithin).
func (s *Session) writeMessage(conn net.Conn, msg message.Message) error {
	return s.writeMessageWithin(conn, msg, s.controlWriteDeadline())
}

// writeMessageWithin is writeMessage with the deadline chosen by the caller.
// The deadline is spent twice at most: once waiting for the write path, which
// answers errWritePathBusy with nothing written when another writer kept it
// that long, and once as the budget of the write itself. A control message
// therefore never queues without bound behind a writer that is stuck.
//
// Only a caller whose own deadline is tighter than the control-message budget
// passes one: the hold-expiry NOTIFICATION, which must not hold a teardown open
// for the ten seconds controlWriteDeadline allows a peer to accept 21 octets
// (holdExpiryNotifyDeadline, session.go).
func (s *Session) writeMessageWithin(conn net.Conn, msg message.Message, deadline time.Duration) error {
	if conn == nil {
		return ErrNotConnected
	}

	if err := s.acquireWriteWithin(deadline, deadline); err != nil {
		return err
	}
	defer s.releaseWrites()

	return s.writeMessageHeld(msg)
}

// errWritePathBusy is the write path acquisition's answer when another writer
// kept writeMu for as long as the caller was willing to wait: nothing was
// written (acquireWriteWithin, tryAcquireWrite).
var errWritePathBusy = errors.New("another writer held the session's write path for the whole deadline")

// writeMessageHeld is the body of writeMessageWithin. The caller MUST hold
// the write path through the acquisition, which armed the write budget.
func (s *Session) writeMessageHeld(msg message.Message) error {
	if s.tearingDown.Load() && msg.Type() != msgtype.TypeNOTIFICATION {
		return ErrNotConnected
	}
	if s.writeFailed != nil {
		return s.writeFailed
	}

	// The conn check above is half of a pair. connectionEstablished assigns s.conn,
	// s.bufReader and s.bufWriter together (session_connection.go), so a session that
	// has no bufWriter is a session that is not connected, and it owes the caller the
	// same answer. Without this the write below dereferences a nil *bufio.Writer and
	// takes the process down with an unlabelled segfault, which is the one thing a
	// method that already knows how to say ErrNotConnected must not do. Read under
	// writeMu because that is the lock the field is assigned under.
	if s.bufWriter == nil {
		return ErrNotConnected
	}

	// Every NOTIFICATION the session sends passes here (sendNotificationWithin,
	// tryNotificationWithin), so the size limit is applied once, at the write.
	if notif, ok := msg.(*message.Notification); ok {
		// RFC 8654 Section 5
		msg = s.notificationWithinPeerLimit(notif)
	}

	// Zero-allocation: write directly into session buffer.
	// Message types don't use context for basic encoding
	// (KEEPALIVE, OPEN, NOTIFICATION have fixed formats).
	s.writeBuf.Reset()
	n := msg.WriteTo(s.writeBuf.Buffer(), 0, nil)

	if msg.Type() == msgtype.TypeUPDATE {
		if n < message.HeaderLen {
			return errBuildRejected
		}
		if _, err := s.writeOriginatedRawUpdate(s.writeBuf.Buffer()[message.HeaderLen:n], false); err != nil {
			return err
		}
		if err := s.flushWrites(); err != nil {
			return err
		}
		return nil
	}

	written, err := s.bufWriter.Write(s.writeBuf.Buffer()[:n])
	if err == nil && written != n {
		err = io.ErrShortWrite
	}
	if err != nil {
		s.retireWrite(err)
		if s.prefixMetrics != nil {
			s.prefixMetrics.wireWriteErrors.With(s.settings.Address.String(), s.networkInstanceLabel()).Inc()
		}
		return err
	}
	if written != 0 {
		s.writePending = true
	}
	if err := s.flushWrites(); err != nil {
		return err
	}

	s.noteControlWritten(n)
	if n >= message.HeaderLen {
		s.publishControlSent(msg.Type(), s.writeBuf.Buffer()[message.HeaderLen:n])
	}

	return nil
}

// noteControlWritten accounts for one message other than an UPDATE, octets
// long, that Write and Flush both took: for a TCP socket the kernel holds it.
// The UPDATE writer does its own accounting. The caller MUST hold writeMu.
func (s *Session) noteControlWritten(octets int) {
	if s.prefixMetrics != nil {
		s.prefixMetrics.wireBytesSent.With(s.settings.Address.String(), s.networkInstanceLabel()).Add(float64(octets))
	}
	if s.onWrite != nil {
		s.onWrite()
	}
}

// publishControlSent tells the subscribers of sent messages about one message
// of kind that reached the socket. body is what follows the 19-octet header,
// borrowed for the call. The UPDATE writer publishes its own messages. The
// caller MUST hold writeMu, and MUST NOT hold the reactor's lock or the peer's,
// which the receiver takes (notifyOneMessage).
func (s *Session) publishControlSent(kind msgtype.MessageType, body []byte) {
	if s.onMessageReceived == nil {
		return
	}
	// s.sentSourcePeerStr is read here inside writeMu, its owning critical section
	// (session.go contract), and carried to notifyMessageReceiver as an argument so
	// the receiver never re-reads peer.session unlocked. "" for non-forward sends.
	_ = s.onMessageReceived(s, s.settings.Address, kind, body, nil, s.sendCtxID, rpc.DirectionSent, BufHandle{}, nil, s.sentSourcePeerStr, s.sentSourceMessageID)
}

// notificationDataCutFix is the command an operator runs after a NOTIFICATION's
// Data was shortened: the event list shows the peer and the reset beside it.
const notificationDataCutFix = "ze show errors"

// notificationWithinPeerLimit returns notif when it fits the largest
// NOTIFICATION the peer accepts, and otherwise a copy whose Data field keeps
// only the leading octets that fit. The caller MUST hold writeMu, the lock
// s.negotiated is published under (publishNegotiation).
//
// The limit is reachable, not theoretical. Ze's own advertisement of capability
// 6 lets the peer send it an UPDATE of up to 65,535 octets (RFC 8654 Section 6),
// whether or not the peer advertised the capability itself, and an error in such
// an UPDATE can copy a received attribute into the Data field: the RFC 4760
// Section 7 reset carries the whole MP attribute (MPAttributeErrorNotification).
// Sent whole to a peer that did not advertise capability 6, that NOTIFICATION
// would exceed 4,096 octets, and it would overrun writeBuf, which
// publishNegotiation sizes from the same advertisement.
//
// A peer that did advertise capability 6 reaches the higher limit: a
// NOTIFICATION that copies a whole received message is 21 octets longer than it,
// so the RFC 7313 Section 5 answer to a ROUTE-REFRESH of more than 65,514 octets
// (routeRefreshNotificationData) would exceed 65,535.
//
// Cutting the tail keeps the Error Code, the Error Subcode and the start of the
// Data, which for an attribute error is its flags, type code and length (RFC
// 4271 Section 6.3), so the peer still learns which attribute failed.
//
// RFC 8654 Section 5: "However, if a NOTIFICATION is to be sent to a BGP
// speaker that has not advertised the BGP Extended Message Capability, the
// size of the message MUST NOT exceed 4,096 octets."
//
// The NOTIFICATION this bounds (RFC 4271 Section 4.5), after the 19-octet
// header:
//
//	 0                   1                   2                   3
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	| Error code    | Error subcode |   Data (variable)             |
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	offset 19: Error code, 20: Error subcode, 21: Data, at most
//	limit - 21 octets, where limit is 4,096 unless the peer advertised
//	capability 6 and 65,535 when it did.
//
// Cold path: at most one NOTIFICATION per session.
func (s *Session) notificationWithinPeerLimit(notif *message.Notification) *message.Notification {
	peerExtended := s.negotiated != nil && s.negotiated.ExtendedMessageSend
	limit := int(message.MaxMessageLength(msgtype.TypeNOTIFICATION, peerExtended))
	// writeBuf is sized from the same advertisement, so this bound agrees with
	// the one above; it is kept so a NOTIFICATION can never overrun the buffer.
	limit = min(limit, len(s.writeBuf.Buffer()))
	if notif.Len(nil) <= limit {
		return notif
	}
	cut := *notif
	cut.Data = notif.Data[:limit-message.HeaderLen-2]
	why := "the peer did not advertise Extended Message, so RFC 8654 Section 5 limits the NOTIFICATION to 4096 octets"
	event := "BGP NOTIFICATION Data shortened to the 4096 octets a peer without Extended Message accepts"
	if peerExtended {
		// RFC 8654 Section 2: "BGP Extended Messages have a maximum message size of 65,535 octets."
		why = "with all its data the NOTIFICATION would exceed 65535 octets, the largest BGP message RFC 8654 Section 2 allows"
		event = "BGP NOTIFICATION Data shortened to fit 65535 octets, the largest BGP message"
	}
	sessionLogger().Warn("NOTIFICATION data shortened: "+why+"; the session is reset for the peer's "+
		"malformed message anyway, so correct the peer that sent it",
		"peer", s.settings.Address,
		"error-code", notif.ErrorCode,
		"error-subcode", notifySubcodeValue(notif.ErrorCode, notif.ErrorSubcode),
		"data-octets", len(notif.Data),
		"sent-octets", len(cut.Data),
		"fix", notificationDataCutFix,
		"code", diagnostic.CodeDoctorRecentEvents,
	)
	// A bounded report-bus append, as for the AS-zero event: it waits on no
	// peer or plugin while writeMu is held.
	report.RaiseErrorFix(reportSourceBGP, diagnostic.CodeDoctorRecentEvents, s.settings.Address.String(),
		event, notificationDataCutFix, map[string]any{"data-octets": len(notif.Data), "sent-octets": len(cut.Data)})
	return &cut
}

// controlWriteDeadline returns the write deadline for control messages
// (KEEPALIVE, OPEN, NOTIFICATION). Bounded by min(holdTime/3, 30s)
// with a minimum of 10s.
func (s *Session) controlWriteDeadline() time.Duration {
	holdTime := s.settings.ReceiveHoldTime
	if holdTime <= 0 {
		return fwdWriteDeadlineDefault
	}
	d := max(holdTime/3, controlWriteDeadlineMin)
	return min(d, fwdWriteDeadlineDefault)
}

// sendHoldDuration computes the SendHoldTime this session arms its timer with:
// the configured value when there is one, otherwise the automatic value.
//
// RFC 9687 Section 6: "The default value of SendHoldTime for a BGP connection
// SHOULD be the greater of:
//
// *  8 minutes or
//
// *  2 times the negotiated HoldTime"
//
// Timers.HoldTime is the negotiated value only once the OPEN exchange is over
// (startSendHoldTimer). It takes the timers' lock, so the write path never calls
// this: startSendHoldTimer stores the answer and resetSendHoldTimer reads it.
func (s *Session) sendHoldDuration() time.Duration {
	if s.settings.SendHoldTime > 0 {
		return s.settings.SendHoldTime
	}
	return max(sendHoldTimerMin, 2*s.timers.HoldTime())
}

// startSendHoldTimer starts the RFC 9687 Send Hold Timer.
// Called when session enters ESTABLISHED. The timer is reset on every
// successful write. On expiry, the session is torn down.
//
// RFC 9687 Section 4.3, added to the RFC 4271 Section 8.2.2 Established state:
// "Each time the local system sends a BGP message, it restarts the
// SendHoldTimer unless the SendHoldTime value is zero or the negotiated
// HoldTime value is zero, in which case the SendHoldTimer is stopped."
// Neither case may arm it here either: a timer this section stops on the first
// message sent must not run before that message.
//
// The negotiated zero is the case an operator reaches. RFC 4271 Section 4.2
// lets a speaker propose a Hold Time of zero, which stops KEEPALIVEs in both
// directions, so an idle session writes nothing at all. An armed SendHoldTimer
// would then expire and drop a session that is behaving exactly as configured.
// Timers.HoldTime is the negotiated value: negotiateWith stores min(local,
// peer) there before OpenConfirm can see a KEEPALIVE.
func (s *Session) startSendHoldTimer() {
	d := s.sendHoldDuration()
	if d == 0 || s.timers.HoldTime() == 0 {
		s.stopSendHoldTimer()
		return
	}
	s.sendHoldMu.Lock()
	defer s.sendHoldMu.Unlock()
	s.stopSendHoldTimerLocked()
	if s.sendHoldRetired {
		return
	}
	// The duration is stored before the deadline, so a writer that reads a
	// non-zero deadline (resetSendHoldTimer) always finds the duration too.
	s.sendHoldArmed.Store(int64(d))
	s.sendHoldDeadline.Store(s.clock.Now().Add(d).UnixNano())
	s.sendHoldTimer = s.clock.AfterFunc(d, s.sendHoldTimerCheck)
}

// resetSendHoldTimer resets the Send Hold Timer after successful emission and flush.
// Zero-allocation and lock-free: it stores the new deadline atomically, from the
// duration the timer was armed with. The timer callback checks the deadline on
// expiry and reschedules if writes pushed it forward.
func (s *Session) resetSendHoldTimer() {
	if s.sendHoldDeadline.Load() != 0 {
		s.sendHoldDeadline.Store(s.clock.Now().UnixNano() + s.sendHoldArmed.Load())
	}
}

// sendHoldTimerCheck is the timer callback. Checks whether the deadline was
// pushed forward by writes since the timer was last scheduled. If so,
// reschedules for the remaining time. If not, the timer has truly expired.
// Reset is safe here: the timer already fired, this is the only running
// instance of the callback, and reschedule under the mutex prevents races
// with stopSendHoldTimer.
func (s *Session) sendHoldTimerCheck() {
	deadline := s.sendHoldDeadline.Load()
	if deadline == 0 {
		return
	}
	now := s.clock.Now().UnixNano()
	remaining := deadline - now
	if remaining > 0 {
		s.sendHoldMu.Lock()
		if s.sendHoldTimer != nil {
			s.sendHoldTimer.Reset(time.Duration(remaining))
		}
		s.sendHoldMu.Unlock()
		return
	}
	s.sendHoldTimerExpired()
}

// stopSendHoldTimer stops the Send Hold Timer.
func (s *Session) stopSendHoldTimer() {
	s.sendHoldMu.Lock()
	defer s.sendHoldMu.Unlock()
	s.stopSendHoldTimerLocked()
}

// retireSendHoldTimer stops the Send Hold Timer and seals it: no later
// startSendHoldTimer arms it. The session's final timer stop (retireTimers)
// calls it; a session that is over sends nothing a timer could guard.
func (s *Session) retireSendHoldTimer() {
	s.sendHoldMu.Lock()
	defer s.sendHoldMu.Unlock()
	s.sendHoldRetired = true
	s.stopSendHoldTimerLocked()
}

func (s *Session) stopSendHoldTimerLocked() {
	s.sendHoldDeadline.Store(0)
	if s.sendHoldTimer != nil {
		s.sendHoldTimer.Stop()
		s.sendHoldTimer = nil
	}
}

// sendHoldTimerExpired is called when the RFC 9687 Send Hold Timer expires.
// This means the local side has been unable to send any data for the
// duration the timer was armed with. Try to send NOTIFICATION, then close.
//
// A writer is stuck by definition when this timer fires, and it usually holds
// the write path. So the NOTIFICATION and the close each take the one-second
// bound of the hold expiry, never the control budget, and the close does not
// wait again behind a writer the NOTIFICATION already waited for.
func (s *Session) sendHoldTimerExpired() {
	peerAddr := s.settings.Address.String()
	duration := time.Duration(s.sendHoldArmed.Load())
	sessionLogger().Warn("send hold timer expired (RFC 9687)",
		"peer", s.settings.Address,
		"duration", duration,
		"code", codeDoctorBGPSendHoldExpired,
		"fix", peerShowFix(peerAddr),
	)
	raiseSendHoldExpired(peerAddr, duration)

	// Stop the timer before attempting NOTIFICATION. Otherwise the
	// NOTIFICATION write (if it succeeds) resets the timer via
	// writeMessage -> flushWrites -> resetSendHoldTimer, creating a new timer that
	// closeConn immediately stops.
	s.stopSendHoldTimer()
	s.setCloseReason(ErrSendHoldTimerExpired)

	s.mu.RLock()
	conn := s.conn
	s.mu.RUnlock()

	// Try to send NOTIFICATION (may fail if TCP is stuck -- that's expected).
	// RFC 9687 Section 5
	if conn != nil {
		s.logNotifyErrWithin(conn,
			message.NotifySendHoldTimerExpired,
			0, // No subcode defined by RFC 9687
			nil,
			holdExpiryNotifyDeadline,
		)
	}

	// FSM.Event owns transition locking; callbacks may inspect s.Conn.
	// MUST fire without s.mu held.
	s.logFSMEvent(fsm.EventHoldTimerExpires)

	// RFC 9687 Section 5: the connection MUST be closed, NOTIFICATION or not
	// (closeConnWithin, dropConn).
	s.closeConnWithin(holdExpiryNotifyDeadline)

	select {
	case s.errChan <- ErrSendHoldTimerExpired:
	default: // errChan full -- cancel goroutine already has a signal
	}
}

// triggerHoldTimerExpiry triggers the hold timer expiry event.
// Exposed for testing.
func (s *Session) triggerHoldTimerExpiry() {
	s.timers.StopAll()
	s.logFSMEvent(fsm.EventHoldTimerExpires)
	s.closeConn()
}

// writeUpdate writes an UPDATE to bufWriter without locking or flushing, running
// the peer's export filter gate. Caller must hold writeMu.
//
// Use this for originated and injected routes, and for bgp-rib's `update text` /
// `update hex` replays -- anything that has NOT already been through the peer's
// export filter chain. Forwarded routes (including bgp-rs fast-path forwards)
// must use writeUpdatePreFiltered instead, and so does the bgp-adj-rib-in
// stored-route replay, which reaches the wire through forwardUpdateCore.
func (s *Session) writeUpdate(update *message.Update) error {
	return s.writeUpdateGated(update, true)
}

// writeUpdatePreFiltered writes an UPDATE whose required export evaluation has
// already run: the full forward chain or the stale readvertise rail's run. Caller
// MUST hold writeMu. Originated owners still receive non-policy admission.
//
// forwardUpdateCore runs the export chain on the ORIGINAL received wire and only
// then applies the RFC 4271 Section 9.1.2 EBGP local-AS prepend, so the wire the
// forward pool hands us is final. Re-running the gate here would apply every
// export filter a SECOND time, to a wire that already carries the local AS: a
// remove-private-as policy would then rewrite ze's OWN just-prepended local AS
// when that AS is itself private (RFC 6996), an as-path-prepend filter would
// prepend twice, and so on. The rawBodies half of the forward pool has always
// bypassed the gate via writeRawUpdateBody; this is the same exemption for the
// re-encode half.
func (s *Session) writeUpdatePreFiltered(update *message.Update) error {
	return s.writeUpdateGated(update, false)
}

// writeOriginatedBodyPreFiltered borrows queued stale bytes through the existing
// prefiltered writer. The caller MUST hold writeMu and install an originated
// sentForward owner; fwdBatchHandler MUST retain that owner through this call.
func (s *Session) writeOriginatedBodyPreFiltered(body []byte) error {
	sections, err := wire.ParseUpdateSections(body)
	if err != nil {
		return err
	}
	update := message.Update{WithdrawnRoutes: sections.Withdrawn(body),
		PathAttributes: sections.Attrs(body), NLRI: sections.NLRI(body)}
	return s.writeUpdatePreFiltered(&update)
}

// writeUpdateGated is the shared body of writeUpdate / writeUpdatePreFiltered.
// Caller must hold writeMu.
//
// gate selects the full export chain, not ownership. A stale readvertisement
// already ran its own chain members but remains originated for final next-hop,
// AIGP and message-size admission. Its existing sentForward owner carries that
// fact; forwarded owners keep their separate admission on the forward rails.
func (s *Session) writeUpdateGated(update *message.Update, gate bool) error {
	if s.writeFailed != nil {
		return s.writeFailed
	}
	if s.tearingDown.Load() {
		return errAdjOutSession
	}
	s.writeBuf.Reset()
	// RFC 8654 Section 4: "If the message is still too big, then it must not be
	// sent to the neighbor". The buffer holds one message of the size this peer
	// accepts, and WriteTo truncates one that is longer. The refusal condemns this
	// route alone (isRouteScopedSendError), so the caller can withdraw the version
	// the peer holds and keep the session.
	n, encodeErr := update.CheckedWriteTo(s.writeBuf.Buffer(), 0, nil) // nil ctx: UPDATE already has wire bytes
	if encodeErr != nil {
		return s.noteRefused(s.sentForward, update, message.ErrAttributesTooLarge, 0, nil)
	}

	// body is the bytes that will reach the peer. An export filter can replace it,
	// so every question about what goes on the wire is asked AFTER that.
	body := s.writeBuf.Buffer()[message.HeaderLen:n]

	originated := gate
	if s.sentForward != nil && s.sentForward.originated {
		originated = true
	}
	// Already-filtered originated output may be a raw rewrite. It still owes
	// the existing RFC 7606 Section 5.1 shaping without rerunning its policy.
	overridden := originated && !gate

	// Egress gate: originated and injected routes, and the bgp-rs `update text`
	// re-advertisement, honor the peer's export filter chain here. Forwarded routes
	// are filtered in forwardUpdateCore and written pre-filtered, and so is the
	// bgp-adj-rib-in stored-route replay. End-of-RIB markers of any family are
	// exempt: RFC 4724 graceful-restart signals are not routes.
	// The originate gate judges body, so body's attributes are this write's
	// export input. A filter may overwrite s.writeBuf through a nested write, so
	// the input is owned before the filter runs (prePolicyWrite.capture).
	var input prePolicyWrite
	if gate && !update.IsEndOfRIBAnyFamily() {
		input = s.capturePrePolicy(body, s.sendASN4())
	}
	var extraBodies [][]byte
	if gate && s.egressRouteFilter != nil && !update.IsEndOfRIBAnyFamily() {
		s.gateFailed = false
		s.gateUnbuilt = false
		s.gateExtraBodies = nil
		defer func() {
			s.gateGeneration = 0
			s.gateScopeGeneration = 0
			s.gateFailed = false
			s.gateUnbuilt = false
			s.gateExtraBodies = nil
		}() // the gate stamped it for this write alone
		suppress, override, follow := s.egressRouteFilter(body)
		failed, unbuilt := s.gateFailed, s.gateUnbuilt
		extraBodies = s.gateExtraBodies
		s.gateExtraBodies = nil
		if override != nil {
			body = override
			overridden = true
		}
		if len(follow) > 0 {
			// RFC 4271 Section 9.1.3: accepted source retirements survive
			// suppression or a later refusal of the retained main body.
			if err := s.writeOriginPolicyRemovals(follow); err != nil {
				return err
			}
		}
		if suppress {
			if unbuilt {
				// The policy answered, and its change cannot be built. The route is
				// refused, and its rail withdraws the version the peer holds. An UPDATE
				// that announces nothing has no route to refuse.
				if _, _, announces := refusedAnnouncement(update, 0); announces {
					return s.noteRefused(s.sentForward, update, errExportRewriteUnbuilt, 0, nil)
				}
			}
			if failed {
				if item := s.sentForward; item != nil {
					return s.noteUnanswered(item, update)
				}
				return nil
			}
			// Only actual withdrawals earn a SendHold restart.
			denied, err := s.withheldFrom(update, nil)
			if err != nil {
				return err
			}
			return s.settleDenied(denied)
		}
		if s.isConfiguredReconcile() && overridden && !bodyIsReachable(body) {
			s.sentForward.reconcileDenied = true
		}
	}
	// Installed after every nested write the gate made, and restored on
	// return, so a nested write never carries this write's input.
	defer s.installPrePolicy(input)()

	// Policy can also answer for some of the routes: it splits them into groups and
	// drops a denied one, or turns the announcement into its withdrawal.
	var denied [][]byte
	split := len(extraBodies) > 0
	if gate && (split || (overridden && !announcesSame(update, body))) {
		var err error
		if denied, err = s.withheldFrom(update, append([][]byte{body}, extraBodies...)); err != nil {
			return err
		}
	}
	settled := false // settleDenied stands in for each body that withdraws.
	if len(denied) > 0 {
		settled = s.denialReplaces(update)
		s.denialGivesBack(update)
	}
	var writeErr error
	if !settled || !withdrawsOnly(body) {
		writeErr = s.writePostPolicyUpdateBody(body, originated, overridden)
		if !overridden {
			// Such a body leaves whole or not at all. Its routes are read from update,
			// because body is in the write buffer, which the write has used.
			writeErr = s.noteRefused(s.sentForward, update, writeErr, 0, nil)
		}
	}
	for i, extra := range extraBodies {
		if writeErr != nil {
			for _, unsent := range extraBodies[i:] { // The body that failed named its own routes.
				writeErr = s.noteRefusedBody(unsent, writeErr)
			}
			break
		}
		if settled && withdrawsOnly(extra) {
			continue
		}
		writeErr = s.writePostPolicyUpdateBody(extra, originated, true)
	}
	if writeErr != nil && !isRouteScopedSendError(writeErr) {
		return writeErr
	}
	// A route that cannot be sent does not stop the settlement of one that was
	// denied in the same UPDATE. The caller settles the one that cannot be sent.
	if err := s.settleDenied(denied); err != nil {
		return err
	}
	return writeErr
}

// writePostPolicyUpdateBody validates and writes one post-policy UPDATE body
// under writeMu. Extracted so multi-prefix policy split groups execute the
// exact same RFC 2545/4271/7311/8950 guards as the primary body.
func (s *Session) writePostPolicyUpdateBody(body []byte, originated, overridden bool) error {
	var nextHop nextHopValue
	if originated {
		nextHop = payloadNextHop(body)
		profile := attribute.MPNextHopProfile(attribute.AFI(nextHop.mpFamily.AFI), attribute.SAFI(nextHop.mpFamily.SAFI))
		// RFC 2545 Section 3; RFC 8950 Sections 3 and 4; RFC 9830 Section 2.1.
		// Policy output must satisfy the field contract, not merely the input.
		err := message.ValidateMPNextHop(profile, int(nextHop.mpWireLen), nextHop.mp, nextHop.mpLL)
		extended := false
		if s.negotiated != nil {
			extended = s.negotiated.ExtendedNextHopAFI(capability.Family{
				AFI: nextHop.mpFamily.AFI, SAFI: nextHop.mpFamily.SAFI,
			}) == capability.AFIIPv6
		}
		if profile.ExtendedIPv6 && nextHop.mpIPv6 && !extended {
			err = message.ErrUnicastNextHopUnusable
		}
		if nextHop.linkLocalOnly() && (profile.IPv6Roles || profile.ExtendedIPv6) {
			if !attribute.LinkLocalOnlyNextHopPermitted(profile.ExtendedIPv6,
				s.negotiated != nil && s.negotiated.LinkLocalNextHop, extended) {
				err = message.ErrUnicastNextHopUnusable
			}
		}
		if err != nil {
			sessionLogger().Warn("withholding originated route: unusable final next hop",
				"code", codeDoctorBGPRouteNotSent, "fix", staticNextHopFix,
				"peer", s.settings.Address, "nextHop", nextHop.mp,
				"error", err, "action", "configure a usable next hop and negotiated address form")
			return s.noteRefusedBody(body, err)
		}
	}

	// RFC 4271 Section 5.1.3: "A route originated by a BGP speaker SHALL NOT be
	// advertised to a peer using an address of that peer as NEXT_HOP." Telling a
	// peer to reach a destination through itself is a blackhole: it resolves the
	// next hop to one of its own interfaces and the traffic never leaves it.
	//
	// WITHHELD RATHER THAN REWRITTEN, like the forward rails. The section states a
	// prohibition on advertising, so not advertising is the conformant act, and a
	// rewrite would invent a next hop the operator never configured.
	//
	// Asked after the export chain, so an export policy cannot grant what the RFC
	// refuses. Asked on `body`, so it reads the override when there is one.
	//
	// nil rather than an error: the caller's error paths tear the session down or
	// abandon the route queue, and one unusable route is neither. The refusal is
	// LOUD instead -- an operator who configured this next hop needs to hear that
	// the route is not being advertised.
	if originated && nextHop.has(s.settings.Address) {
		if s.doctorPeer != nil {
			s.doctorPeer.recordRefusal(routeNextHopFailed, s.announcedRouteCount(body), refusalDetail{fix: staticNextHopFix})
		}
		sessionLogger().Warn("withholding originated route: its next hop is this peer's own address",
			"code", codeDoctorBGPRouteNotSent, "fix", staticNextHopFix,
			"peer", s.settings.Address,
			"rfc", "RFC 4271 Section 5.1.3",
			"action", "route not advertised to this peer; configure a next hop this peer can reach")
		// RFC 4271 Section 9.1.3: "the previously advertised route in that
		// Adj-RIB-Out MUST be withdrawn from service by means of an UPDATE message
		// (see 9.2)." The peer can hold a version with another next hop.
		return s.refuseOwnNextHop(body)
	}

	// RFC 7606 Section 7.2: "An UPDATE message with a malformed AS_PATH attribute SHALL be
	// handled using the approach of "treat-as-withdraw"." The peer would drop the route,
	// so the route is refused here, and the version the peer holds is withdrawn.
	if originated && overridden && payloadASPathMalformed(body, s.sendASN4()) {
		return s.noteRefusedBody(body, errPolicyASPathMalformed)
	}

	stripAIGP := aigpPresent(body) && (!s.settings.AIGPEnabled() || originated && !s.aigpOriginAllowed(body))
	if originated {
		// writeMu MUST remain held through final sizing and ownership admission.
		// RFC 4271 Section 4.3; RFC 8654 Section 4; RFC 7311 Section 3.3.
		return s.writeOrdinaryUpdateBody(body, stripAIGP, overridden)
	}
	if stripAIGP {
		_, err := s.writeUpdateWithoutAIGP(body, false)
		return err
	}

	return s.writeRawUpdateBody(body)
}

// writeOrdinaryUpdateBody sizes the effective ordinary advertisement, not the
// pre-policy input. The caller MUST hold writeMu and flush successful writes.
// Split callbacks MUST consume their borrowed chunk before returning; they
// bypass policy but retain the final writer's ownership and admission.
//
// overridden MUST be true when an export filter replaced the body. Ze composes
// its own UPDATEs MP-first with one NLRI-bearing field, so an unreplaced body
// skips the RFC 7606 Section 5.1 shape walk; a replaced one is whatever the
// filter returned, and gets the order and the split the forward path gives a
// relayed UPDATE (reactor/forward_body.go buildFwdBody).
//
// RFC 8654 Section 4: "Applications generating information that might be
// encapsulated within BGP messages MUST limit the size of their payload to
// take the maximum message size into account."
//
// RFC 4271 Sections 4.1 and 4.3, complete UPDATE offsets:
//
//	[0:16] Marker | [16:18] Length | [18] Type | [19:21] Withdrawn length
//	[21:] Withdrawn | Attribute length(2) | Attributes | NLRI
func (s *Session) writeOrdinaryUpdateBody(body []byte, stripAIGP, overridden bool) error {
	maxSize := len(s.writeBuf.Buffer())
	fits := len(body)+message.HeaderLen <= maxSize
	if !stripAIGP && !overridden && fits {
		// RFC 4271 Section 4.3: retain the unchanged body without a copy.
		return s.writeRawUpdateBody(body)
	}

	// RFC 4271 Section 4.3.
	sections, err := wire.ParseUpdateSections(body)
	if err != nil {
		return err
	}
	update := message.Update{
		WithdrawnRoutes: sections.Withdrawn(body),
		PathAttributes:  sections.Attrs(body),
		NLRI:            sections.NLRI(body),
	}
	mixed := false
	if overridden {
		mixed = update.MixesNLRIFields()
		if message.MPAttributesTrail(update.PathAttributes) {
			// RFC 7606 Section 5.1: "The MP_REACH_NLRI or MP_UNREACH_NLRI attribute
			// (if present) SHALL be encoded as the very first path attribute in an
			// UPDATE message." Only the uint16-bounded attribute section moves.
			handle := getReadBuf(len(update.PathAttributes) > message.MaxMsgLen)
			defer s.returnReadBuffer(handle)
			ordered := handle.Buf[:len(update.PathAttributes)]
			message.WriteMPAttributesFirst(ordered, update.PathAttributes)
			update.PathAttributes = ordered
		} else if !stripAIGP && !mixed && fits {
			// RFC 4271 Section 4.3: a compliant override is written as returned.
			return s.noteRefusedBody(body, s.writeRawUpdateBody(body))
		}
	}
	if stripAIGP {
		// Only the uint16-bounded attribute section needs scratch. The logical
		// body can exceed even an extended read buffer before final splitting.
		handle := getReadBuf(len(update.PathAttributes) > message.MaxMsgLen)
		defer s.returnReadBuffer(handle)
		// RFC 7311 Section 3.3.
		update.PathAttributes = stripAIGPAttributes(handle.Buf, update.PathAttributes)
	}

	emitted := false
	written := 0
	// RFC 4271 Section 4.3; RFC 8654 Section 4; RFC 7911 Sections 3 and 5:
	// every final section uses its own family's negotiated send framing.
	emit := func(chunk *message.Update) error {
		emitted = true
		// An indivisible attribute-only chunk can survive the splitter. Refuse
		// it explicitly instead of letting WriteTo truncate into the buffer.
		// RFC 4271 Sections 4.1 and 4.3; RFC 8654 Section 6.
		n, err := chunk.CheckedWriteTo(s.writeBuf.Buffer(), 0, nil)
		if err != nil {
			return message.ErrAttributesTooLarge
		}
		// RFC 4271 Section 4.3: each final chunk owns its normal writer receipt.
		if err := s.writeRawUpdateBody(s.writeBuf.Buffer()[message.HeaderLen:n]); err != nil {
			return err
		}
		written++
		return nil
	}
	split := func(each func(*message.Update) error) error {
		splitter := message.GetSplitter()
		defer message.PutSplitter(splitter)
		addPath := bgpctx.Registry.Get(s.sendCtxID).AddPath
		if mixed {
			// RFC 7606 Section 5.1: "An UPDATE message MUST NOT contain more than one
			// of the following: non-empty Withdrawn Routes field, non-empty Network
			// Layer Reachability Information field, MP_REACH_NLRI attribute, and
			// MP_UNREACH_NLRI attribute." SplitCompliant also breaks up a mixed
			// override that fits; Split would emit it whole.
			return splitter.SplitCompliant(&update, maxSize, addPath, each)
		}
		return splitter.Split(&update, maxSize, addPath, each)
	}
	err = split(emit)
	if err == nil && !emitted {
		// An oversized attribute-only UPDATE cannot become silent suppression.
		err = message.ErrAttributesTooLarge
	}
	if err != nil {
		if s.writePending {
			// Earlier chunks have speculative ownership and may already have
			// reached TCP. Commit them before a route-scoped refusal returns.
			// A transport/flush failure retains its own error and retirement.
			if flushErr := s.flushWrites(); flushErr != nil {
				return flushErr
			}
		}
		if overridden { // writeUpdateGated names the routes of a body that is not.
			return s.noteRefused(s.sentForward, &update, err, written, split)
		}
	}
	return err
}

// writeRawUpdateBody writes a raw UPDATE body to bufWriter without locking or flushing.
// Caller must hold writeMu. Fires sent event callback with route metadata.
func (s *Session) writeRawUpdateBody(body []byte) error {
	_, err := s.writeUpdateBody(body, false)
	return err
}

// writeUpdateBody shares policy and ownership accounting without granting the
// managed writer a parse-error fallback. Only explicit raw injection may emit
// opaque bytes; its caller MUST flush and retire the Session before returning.
// RFC 4271 Section 4.3: "An UPDATE message is used to advertise feasible routes
// that share common path attributes to a peer, or to withdraw multiple
// unfeasible routes from service (see 3.1)".
func (s *Session) writeUpdateBody(body []byte, raw bool) (opaque bool, result error) {
	return s.writeUpdateBodyWithOptions(body, raw, false, drainWriteNormal, nil)
}

// writeUpdateBodyAllowASSet is writeUpdateBody with an explicit allowASSet flag
// for routes originated under a verified `ze exabgp plugin` bridge grant
// (RFC 9774 Section 3 operator transition exemption). Every non-bridge caller
// MUST use writeUpdateBody so allowASSet stays false.
func (s *Session) writeUpdateBodyAllowASSet(body []byte, raw, allowASSet bool) (opaque bool, result error) {
	return s.writeUpdateBodyWithOptions(body, raw, allowASSet, drainWriteNormal, nil)
}

func (s *Session) writeUpdateBodyWithDrain(body []byte, raw bool, mode drainWriteMode, refusalErr error) (opaque bool, result error) {
	return s.writeUpdateBodyWithOptions(body, raw, false, mode, refusalErr)
}

func (s *Session) writeUpdateBodyWithOptions(body []byte, raw, allowASSet bool, mode drainWriteMode, refusalErr error) (opaque bool, result error) {
	if s.writeFailed != nil {
		return false, s.writeFailed
	}
	// A pre-filtered forward can outlive the policy generation that admitted it.
	// This core-only check never repeats a filter or an attribute modification.
	// Raw diagnostics do not waive export admission.
	// RFC 8212 Section 3: "Routes SHALL NOT be added to an Adj-RIB-Out associated
	// with an EBGP peer if no explicit Export Policy has been applied."
	finalRejects := s.egressFinalAccepts != nil && !s.egressFinalAccepts(s.sentForward.exportKind())
	if finalRejects {
		s.noteForbidden(body) // No withdrawal of an announced route is written here in any case.
		body = policyWithdrawals(body)
		if body == nil {
			return false, nil
		}
	}
	// RFC 7607 Section 2: "A BGP speaker MUST NOT originate or propagate a
	// route with an AS number of zero in the AS_PATH, AS4_PATH, AGGREGATOR,
	// or AS4_AGGREGATOR attributes." Judge the final post-policy bytes on
	// every rail. A raw UPDATE Ze can parse is judged too, and no option waives
	// the rule. Raw bytes Ze cannot read as one UPDATE are not judged: they are
	// sent as given, and the session ends after them (writeUpdateBody).
	if code, found := s.transmittedASZeroAttribute(body); found {
		return false, s.writeASZeroAsWithdrawal(body, code, raw)
	}
	// RFC 9774 Section 3: "Unless explicitly configured by a network operator to do
	// otherwise (e.g., during a transition phase), BGP speakers: MUST NOT advertise
	// BGP UPDATE messages containing AS_SETs or AS_CONFED_SETs."
	// Ahead of the AIGP guard: the withdrawal carries no AIGP.
	// Two narrow owner-approved exemptions exist:
	//   - raw injection (owner, Q-4 (b), 2026-10-18): test instrument for operator bytes;
	//   - bridgeOriginASSet (owner, 2026-10-22, 2026-10-24): routes originated by a
	//     verified `ze exabgp plugin` process under the daemon-side process grant.
	// Every other non-raw UPDATE (relayed, static, non-bridge API/plugin, RIB replay)
	// leaves bridgeOriginASSet false and is written as its withdrawal.
	bridgeOriginASSet := allowASSet
	if !bridgeOriginASSet {
		if s.sentForward != nil && s.sentForward.originated && s.sentForward.allowASSet {
			bridgeOriginASSet = true
		}
	}
	if !raw && !bridgeOriginASSet && s.transmittedPathHoldsSet(body) {
		return false, s.writeUpdateAsWithdrawal(body)
	}
	// RFC 7311 Section 3.3: "The AIGP attribute MUST NOT be sent on any BGP
	// session for which AIGP_SESSION is disabled."
	if !s.settings.AIGPEnabled() && aigpPresent(body) {
		return s.writeUpdateWithoutAIGP(body, raw)
	}
	// Load the drain scope once per write inside writeMu, after the AIGP
	// re-entry branch and before beginAdjOut. Undrained idle writes pay only
	// this single atomic load and take no pool buffer.
	scope := s.loadDrainScope()
	drainActive := scope.Router || !scope.EqualsReplaced()

	ownership, err := s.beginAdjOut(raw)
	if err != nil {
		return false, err
	}
	written := false
	ownershipReleased := false
	var uHandle BufHandle
	defer func() {
		if result != nil && written {
			s.retireWrite(result)
		}
	}()
	defer func() {
		if uHandle.Buf != nil {
			s.returnReadBuffer(uHandle)
		}
		if !ownershipReleased {
			ownership.release()
		}
	}()

	// The session buffer is private; normalize before duplicate comparison.
	if len(body)+message.HeaderLen > len(s.writeBuf.Buffer()) {
		return false, wire.ErrUpdateTruncated
	}
	copy(s.writeBuf.Buffer()[message.HeaderLen:], body)
	body = s.writeBuf.Buffer()[message.HeaderLen : message.HeaderLen+len(body)]
	// RFC 4271 Section 4.3, RFC 8092 Section 3, RFC 8097 Section 2, RFC 8669
	// Section 3.1: on every write, the raw diagnostic one included (owner,
	// Q-3 (a), 2026-10-14). RFC 4760 Section 3 and RFC 8277 Section 2.4 as well,
	// in the same walk and for the same reason.
	//
	// RFC 4360 Section 6, not that ruling, is why the walk also removes
	// non-transitive extended communities, on a raw write too: "before
	// advertising the route across the Autonomous System boundary the
	// community SHOULD be removed from the route." RFC 5701 Section 2 marks
	// those of attribute 25. communityBoundary holds the exemptions.
	body = body[:normalizeTransmittedUpdateAt(body, ownership.encoding, s.communityBoundaryHeld(ownership, raw))]
	// RFC 7311 Section 3.4.3: a route withheld because its AIGP increment is
	// unknown stays owed to this recipient, and a later known distance
	// re-advertises it. The filter below drops the withdrawal of a key this
	// recipient was never advertised (RFC 4271 Section 3.1), so the recovery
	// record is taken from the unfiltered withdrawal, whether or not any of it
	// reaches the wire. flushWrites commits it, a failed write discards it,
	// and the commit never lets it replace another source's live record for
	// the key, as when the filter drops it because the recipient holds that
	// source's route (commitAIGPWrites).
	if !raw && s.sentAIGPCostWithheld {
		s.noteAIGPWrite(body, true)
	}

	var effectiveReplayKind bgptypes.ReplayKind
	var undrainedAttrs []byte
	sentUntaggedNoRoom := false
	if drainActive {
		if reachable, parsed := drainverdict.HasReachableNLRI(body); parsed && reachable {
			replayKind := metaReplayKind(s.sentMeta)
			effectiveReplayKind = replayKind
			if replayKind == bgptypes.ReplayDrain && scope.EqualsReplaced() {
				effectiveReplayKind = bgptypes.ReplayRefresh
			}
			prov := s.drainProvenance(ownership, body)
			if prov == drainverdict.ProvenanceNone {
				sessionLogger().Warn("bgp drain: UPDATE has unknown provenance; sent without graceful-shutdown attributes",
					"code", codeDoctorBGPDrainIncomplete,
					"peer", s.drainPeerName())
			} else {
				dest := s.drainDestClass()
				suppressStdComm := s.drainSuppressesStdCommunities()
				action := drainverdict.Judge(prov, dest, suppressStdComm, scope)
				if suppressStdComm && scope.Router && action == drainverdict.ActionUntouched && drainverdict.Judge(prov, dest, false, scope).AddsTag() {
					s.logDrainStdCommSuppressedOnce()
				}
				if mode != drainWriteForcedUntagged && effectiveReplayKind == bgptypes.ReplayDrain {
					if withhold, ok := drainverdict.WithholdReplay(body, prov, dest, suppressStdComm, scope); ok && withhold {
						if p := s.drainPeer(); p != nil {
							p.drainWithheld.Add(countAnnouncedNLRI(body, ownership.encoding))
						}
						return false, nil
					}
				}
				if action != drainverdict.ActionUntouched {
					g, gOK := drainverdict.Growth(body, action)
					switch {
					case mode == drainWriteForcedUntagged:
						s.logDrainNoRoom(action, refusalErr)
						sentUntaggedNoRoom = true
					case !gOK:
						s.logDrainNoRoom(action, message.ErrAttributesTooLarge)
						sentUntaggedNoRoom = true
					case g > 0 && message.HeaderLen+len(body)+g > len(s.writeBuf.Buffer()):
						if mode == drainWriteNormal {
							uHandle = getReadBuf(len(body) > message.MaxMsgLen-message.HeaderLen)
							uCopy := uHandle.Buf[:len(body)]
							copy(uCopy, body)
							ownership.release()
							ownershipReleased = true
							return false, s.splitAndWriteDrainUpdate(uCopy, g, raw)
						}
						s.logDrainNoRoom(action, refusalErr)
						sentUntaggedNoRoom = true
					default:
						if ch, chOK := drainverdict.EvalChange(body, action); chOK && ch.Any() {
							uHandle = getReadBuf(len(body) > message.MaxMsgLen-message.HeaderLen)
							uCopy := uHandle.Buf[:len(body)]
							copy(uCopy, body)
							if newLen, _, ok := drainverdict.Rewrite(s.writeBuf.Buffer()[message.HeaderLen:], uCopy, action); ok {
								body = s.writeBuf.Buffer()[message.HeaderLen : message.HeaderLen+newLen]
								if uSec, parseErr := wire.ParseUpdateSections(uCopy); parseErr == nil {
									undrainedAttrs = uSec.Attrs(uCopy)
								}
							}
						}
					}
				}
			}
		}
	}
	// RFC 4760 Section 8 / RFC 4659 Section 3.4: family admission applies to
	// parseable raw UPDATEs as well as managed writes (owner approval,
	// 2026-11-22), while duplicate suppression stays disabled for raw writes
	// (adjOutWrite.allow) and unparseable diagnostic bytes remain opaque.
	length, err := ownership.filter(nil, body)
	if err != nil {
		if !raw {
			return false, err
		}
		opaque = true
	} else {
		ownership.noteSuppressed()
		if length == 0 {
			// An all-owed or all-unnegotiated body never reaches record; its owes apply here.
			ownership.applyStaged()
			return false, nil
		}
		if ownership.removed != 0 {
			handle := getReadBuf(len(body) > message.MaxMsgLen-message.HeaderLen)
			defer s.returnReadBuffer(handle)
			ownership.removed, ownership.suppressed = 0, 0
			clear(ownership.owners)
			clear(ownership.withdrawn)
			ownership.clearStaged()
			length, err = ownership.filter(handle.Buf, body)
			if err != nil {
				return false, err
			}
			body = handle.Buf[:length]
		}
	}
	committed := false
	// pathsLimitCommitted is the journal of a committed PATHS-LIMIT admission,
	// read for the elections it owes; nil when no family is limited.
	var pathsLimitCommitted *pathsLimitChanges
	if len(s.pathsLimit) != 0 {
		handle := getReadBuf(len(body) > message.MaxMsgLen-message.HeaderLen)
		defer s.returnReadBuffer(handle)
		changes, _ := pathsLimitScratch.Get().(*pathsLimitChanges)
		pathsLimitCommitted = changes
		defer func() {
			if !committed {
				changes.rollback()
			}
			changes.release()
		}()
		n, dropped, err := s.pathsLimit.filter(handle.Buf, body, changes)
		if err != nil {
			return false, err
		}
		if dropped != 0 {
			sessionLogger().Debug("PATHS-LIMIT withheld additional paths",
				"peer", s.settings.Address, "paths", dropped)
		}
		if n != 0 {
			// A negotiated PATHS-LIMIT admits identifiers and records contested
			// paths before an equal selected slot can settle this attempt.
			// Only already-admitted selected output is walked a second time.
			ownership.selectedRepeat = ownership.ordinarySelectedRepeat()
			if ownership.selectedRepeat != nil {
				// PATHS-LIMIT wrote to handle, leaving the original Session
				// buffer available for the shorter final body.
				final := s.writeBuf.Buffer()[message.HeaderLen:]
				clear(ownership.owners)
				ownership.removed, ownership.suppressed = 0, 0
				n, err = ownership.filter(final, handle.Buf[:n])
				if err != nil {
					return false, err
				}
				ownership.noteSuppressed()
				body = final[:n]
			} else {
				body = handle.Buf[:n]
			}
		}
		if n == 0 {
			// A refusal or retained slot needs no wire bytes. The limit's
			// admissions and any contested-path elections still stand.
			committed = true
			if changes.n > 0 {
				ownership.table.outputCut++
			}
			// draft-abraitis-idr-addpath-paths-limit Section 1
			ownership.owePathsLimitElections(changes)
			ownership.applyStaged()
			return false, nil
		}
	}
	totalLen := message.HeaderLen + len(body)
	s.writeBuf.Reset()
	buf := s.writeBuf.Buffer()

	copy(buf[:message.MarkerLen], message.Marker[:])
	buf[16] = byte(totalLen >> 8)
	buf[17] = byte(totalLen)
	buf[18] = byte(msgtype.TypeUPDATE)
	copy(buf[message.HeaderLen:], body)
	body = buf[message.HeaderLen:totalLen]

	if raw && opaque && finalRejects {
		// The projection could not prove these are accountable withdrawals.
		// Refuse before ownership or bytes escape, not after diagnostic flush.
		return false, nil
	}

	written = true
	if !opaque {
		ownership.applyStaged()
		receipt := nextMsgID()
		s.sentReceipt.SetMessageID(receipt)
		if !raw {
			// An explicit raw injection was judged by no export chain, so it holds
			// no decision a reload can supersede: it keeps its receipt, ownership
			// and sent event and leaves the export watermark alone.
			s.noteExportWrite(receipt, body)
			s.noteLinkScopeWrite(body)
		}
		if err := ownership.record(body); err != nil {
			return false, err
		}
		s.sentReceipt.SetSourceID(0)
		if ownership.source != nil {
			s.sentReceipt.SetSourceID(ownership.source.sourceID)
		}
	}
	accepted, err := s.bufWriter.Write(buf[:totalLen])
	if err == nil && accepted != totalLen {
		err = io.ErrShortWrite
	}
	if err != nil {
		if s.prefixMetrics != nil {
			s.prefixMetrics.wireWriteErrors.With(s.settings.Address.String(), s.networkInstanceLabel()).Inc()
		}
		return opaque, err
	}
	s.writePending = true
	s.updateSendTotals.updates++
	s.updateSendTotals.announcedRoutes += ownership.announcedRoutes
	s.updateSendTotals.withdrawnRoutes += ownership.withdrawnRoutes
	if peer := s.drainPeer(); peer != nil && ownership.announcedRoutes > 0 {
		if sentUntaggedNoRoom {
			peer.drainSentUntagged.Add(ownership.announcedRoutes)
		} else if effectiveReplayKind == bgptypes.ReplayDrain && !scope.EqualsReplaced() {
			peer.drainReadvertised.Add(ownership.announcedRoutes)
		}
	}
	if !opaque {
		s.noteAIGPWrite(body, false)
	}
	committed = true
	if pathsLimitCommitted != nil {
		if pathsLimitCommitted.n > 0 {
			ownership.table.outputCut++
		}
		// draft-abraitis-idr-addpath-paths-limit Section 1
		ownership.owePathsLimitElections(pathsLimitCommitted)
	}
	// Asked only while the answer can still change, as above. This is the
	// zero-copy forwarding path and it runs for every relayed UPDATE, so an
	// armed connection pays one atomic load here rather than a walk of the body.
	if !opaque && !s.advertised.Load() {
		s.noteAdvertised(bodyIsReachable(body))
	}

	if s.prefixMetrics != nil {
		s.prefixMetrics.wireBytesSent.With(s.settings.Address.String(), s.networkInstanceLabel()).Add(float64(totalLen))
	}

	// Ownership is speculative until flush, but its receipt describes exactly
	// this final emitted body, after policy and PATHS-LIMIT.
	if !opaque && s.onMessageReceived != nil {
		sessionLogger().Debug("SendRawUpdateBody", "peer", s.settings.Address, "direction", "sent", "ctxID", s.sendCtxID, "bodyLen", len(body))
		// Forward-pool raw-body write: sentMeta and sentSourcePeerStr are set under
		// writeMu by fwdBatchHandler and read here in the same writeMu section.
		sourcePeer := s.sentSourcePeerStr
		if ownership.sourceSet {
			sourcePeer = ""
			if ownership.source != nil {
				sourcePeer = ownership.source.addrString
			}
		}
		s.sentOrigin = wireu.SentOrigin{
			Local:              ownership.sourceSet && ownership.source == nil,
			ConfigStatic:       s.sentConfigStatic,
			NextHopSelf:        s.sentNextHopSelf,
			Selected:           ownership.selected,
			DirectOrigin:       s.sentDirectOrigin,
			Paths:              ownership.pathSources,
			ReplayTransition:   s.activeReplayTransition(),
			ReplayPriorReceipt: s.activeReplayPriorReceipt(),
			UndrainedAttrs:     undrainedAttrs,
		}
		s.sentOrigin.SourcePolicyEpoch = ownership.policyEpoch
		s.sentOrigin.SourceReceipt = ownership.sourceReceipt
		if !raw {
			// An explicit raw injection was judged by no export policy, so it
			// names no export input even inside an originated write.
			input := s.prePolicy
			if input.rail == wireu.PrePolicyRailUnspecified && s.sentForward != nil {
				// No originate gate judged this write: a forwarded item's
				// input is the section its export chain judged ahead of the
				// writer (forwardPrePolicy). Every other item carries none.
				input = s.sentForward.prePolicy.input
			}
			s.sentOrigin.PrePolicyRail = input.rail
			s.sentOrigin.PrePolicyASN4 = input.asn4
			s.sentOrigin.PrePolicyAttributes = input.attributes
		}
		if ownership.source != nil {
			s.sentOrigin.SourceOwner = ownership.source.sourceOwner
			s.sentOrigin.SourceConnectionID = sourceReceipts.originalConnectionID(ownership.sourceReceipt, ownership.source.sourceOwner)
		}
		s.sentReceipt.SetSentOrigin(&s.sentOrigin)
		_ = s.onMessageReceived(s, s.settings.Address, msgtype.TypeUPDATE, body, &s.sentReceipt, s.sendCtxID, rpc.DirectionSent, BufHandle{}, s.sentMeta, sourcePeer, s.sentSourceMessageID)
		s.sentReceipt.SetSentOrigin(nil)
		s.sentOrigin = wireu.SentOrigin{}
		s.noteUpdatePublishedHeld(s.sentReceipt.MessageID())
	}

	if s.onWrite != nil {
		s.onWrite()
	}

	return opaque, nil
}

// flushWrites flushes bufWriter. The caller MUST hold writeMu, and every successful
// nonempty bufWriter.Write MUST set writePending before calling it.
// Increments wireWriteErrors on flush failure (TCP write error).
func (s *Session) flushWrites() error {
	if s.writeFailed != nil {
		return s.writeFailed
	}
	if err := s.bufWriter.Flush(); err != nil {
		s.retireWrite(err)
		if s.prefixMetrics != nil {
			s.prefixMetrics.wireWriteErrors.With(s.settings.Address.String(), s.networkInstanceLabel()).Inc()
		}
		return err
	}
	s.commitAIGPWrites(true)
	if s.adjOut != nil {
		s.adjOut.mu.Lock()
		if s.adjOut.session == s {
			s.adjOut.pending = false
		}
		s.adjOut.mu.Unlock()
	}
	// RFC 9687 Section 4.3 -- see rfc/short/rfc9687.md.
	// Suppression and stale batches can succeed without sending any message.
	// Buffered() alone misses complete writes that bufio sent directly.
	if s.writePending {
		s.writePending = false
		s.resetSendHoldTimer()
	}
	return nil
}

// retireWrite MUST run under writeMu. It seals and closes only this connection;
// closeConn cannot be called here because it acquires writeMu itself. The read
// loop and existing error channel own the ordinary FSM teardown afterwards.
//
// Every failed write ends here, so this is where a write that passed its
// budget is told apart from any other failure and reported to the operator
// (recordWriteFailure). A writer MUST NOT report the expiry itself.
func (s *Session) retireWrite(err error) {
	if s.writeFailed != nil {
		return
	}
	s.writeFailed = err
	s.writePending = false
	s.seal()
	s.recordWriteFailure(err)
	s.commitAIGPWrites(false)
	if s.adjOut != nil {
		s.adjOut.mu.Lock()
		if s.adjOut.session == s {
			s.adjOut.clearRoutes()
		}
		s.adjOut.mu.Unlock()
	}
	s.pathsLimit = nil
	s.clearReplayStateLocked()
	if s.conn != nil {
		closeConnQuietly(s.conn)
	}
	// Set once the routes are cleared and the socket is closed, and not before:
	// a selected call reads it as "this session holds nothing any more".
	s.writerRetired.Store(true)
	// closeConn is deliberately bypassed under writeMu. The socket retirement
	// above is complete, so wake both Run and standalone admission readers.
	s.stopAdmission()
	select {
	case s.errChan <- err:
	default: // The session reader already owns the pending failure.
	}
}

// fwdDirtyTarget is a destination the RS fast path wrote to without flushing:
// the session whose bufWriter holds the bytes, and the peer whose forward
// worker takes the flush over when that session's writeMu is contended.
type fwdDirtyTarget struct {
	peer    *Peer
	session *Session
}

// appendFwdDirty tracks a destination session that has unflushed RS fast path
// writes. Deduplicates so each session appears at most once per batch.
// Only called from this session's read goroutine (no synchronization needed).
func (s *Session) appendFwdDirty(peer *Peer, dst *Session) {
	for i := range s.fwdDirty {
		if s.fwdDirty[i].session == dst {
			return
		}
	}
	s.fwdDirty = append(s.fwdDirty, fwdDirtyTarget{peer: peer, session: dst})
}

// flushFwdDirty flushes all destination sessions that have pending RS fast
// path writes. Called when the source bufReader has no more data (natural
// batch boundary) or on read loop exit.
//
// For each dirty session: takes the write path without waiting
// (tryAcquireWrite), which arms the session's write budget, flushes bufWriter
// and releases the path, which clears the budget: the flush's own, and with it
// the one the fast path left standing for the batch (releaseFastPathWrites). A
// flush that fails retires the destination session (flushWrites), and a
// successful one that carried bytes resets its send hold timer.
//
// A destination this call does not flush itself keeps the fast path's budget
// standing until its next release: the forward worker's, when the flush was
// handed off, or the next writer's, when the session was retained or dropped.
// That deadline sits on a socket nobody is writing to and fails no later
// writer: every writer arms its own, and the fast path reads a standing
// budget's age before it trusts it (armFastPathBudget).
//
// A session whose writeMu is held is handed to its peer's forward worker
// (Peer.handOffForwardFlush), which waits for writeMu and flushes. It is not
// kept for "the next flush cycle": that cycle runs only when this source reads
// another message, and a source that has sent its last UPDATE never does. The
// holder is no substitute either, since a writer that refuses its own UPDATE or
// returns early releases writeMu without flushing, and the route sat in the
// bufWriter until shutdown (the FlowSpec redirect-check hang). Only when no
// worker can take it (no pool, or the pool stopped) is the session retained.
//
// A session no longer Established, or with no conn, is dropped: its connection
// is closing. The close flushes what bufWriter holds when it takes the write
// path within its wait (closeFlushed, under the path with s.mu released), and
// drops it unflushed when the path stays held (dropConn).
//
// A flush that waited out its write budget is logged once, by the coded line
// of the expiry (reportWriteBudgetExpiry); this function adds no second line
// for it.
func (s *Session) flushFwdDirty() {
	if len(s.fwdDirty) == 0 {
		return
	}
	budget := fwdWriteDeadline()
	kept := 0
	for _, target := range s.fwdDirty {
		dst := target.session
		dst.mu.RLock()
		conn := dst.conn
		state := dst.fsm.State()
		dst.mu.RUnlock()
		if state != fsm.StateEstablished || conn == nil {
			continue
		}
		err := dst.tryAcquireWrite(budget)
		if errors.Is(err, errWritePathBusy) {
			if target.peer.handOffForwardFlush(dst) {
				continue
			}
			s.fwdDirty[kept] = target
			kept++
			continue
		}
		if err == nil {
			// The path is held and the budget armed.
			err = dst.flushWrites()
			if err != nil {
				dst.retireWrite(err)
			}
			dst.releaseWrites()
		}
		// One line for both ways the flush fails, as before the acquisition
		// existed: the socket refused its write budget, so it is closed and
		// the acquisition retired the session (armWriteOrRetire), or the flush
		// itself failed and retired it above. A failure that is a write budget
		// expiry has its line already: retireWrite recorded it as the close
		// reason and reported it under its code (recordWriteFailure), and that
		// line names the peer, the budget and the fix.
		if err != nil {
			dst.forwardCondition.writeFailed.Store(true)
			if errors.Is(closeCause(dst), ErrWriteBudgetExpired) {
				continue
			}
			sessionLogger().Warn("forward flush failed; destination session retired",
				"code", codeDoctorBGPPeerCongested, "fix", peerShowFix(dst.settings.Address.String()),
				"peer", dst.settings.Address, "error", err)
		}
	}
	for i := kept; i < len(s.fwdDirty); i++ {
		s.fwdDirty[i] = fwdDirtyTarget{}
	}
	s.fwdDirty = s.fwdDirty[:kept]
}

// SendUpdate sends a pre-built BGP UPDATE message.
// Returns ErrInvalidState if the session is not established.
//
// Uses zero-allocation path via Update.WriteTo and session write buffer.
// Concurrent calls are serialized by writeMu.
func (s *Session) SendUpdate(update *message.Update) error {
	return s.sendUpdateCounted(context.Background(), update, nil, bgptypes.ReplayNone, nil, (*Session).writeUpdate)
}

// sendUpdateCounted captures this write's admission result while writeMu is
// held. Named commits must not count paths withheld by the session as sent.
// writeUpdate MUST consume the borrowed UPDATE synchronously under writeMu;
// sendUpdateOwnedWithSplit MUST keep owner alive through every such call.
func (s *Session) sendUpdateCounted(ctx context.Context, update *message.Update, counts *updateSendCounts, replay bgptypes.ReplayKind, owner *fwdItem, writeUpdate func(*Session, *message.Update) error) error {
	// The budget is the earlier of the request's deadline and the session
	// budget, so a background context is bounded like any other writer.
	if err := s.acquireWriteContext(ctx, fwdWriteDeadline()); err != nil {
		return err
	}
	defer s.releaseWrites()
	s.sentForward = owner
	if owner != nil {
		s.sentConfigStatic = owner.configStatic
		s.sentNextHopSelf = owner.nextHopSelf
		s.sentDirectOrigin = owner.directOrigin
		s.sentScopeGeneration = owner.scopeGeneration
	} else {
		s.sentConfigStatic = false
		s.sentNextHopSelf = false
		s.sentDirectOrigin = false
		s.sentScopeGeneration = 0
	}
	defer func() {
		s.sentForward = nil
		s.sentConfigStatic = false
		s.sentNextHopSelf = false
		s.sentDirectOrigin = false
		s.sentScopeGeneration = 0
	}()

	// Connection installation and clearing both hold writeMu. Reading it here
	// avoids acquiring mu while the write lock is held or waiting behind close.
	conn := s.conn
	state := s.fsm.State()

	if state != fsm.StateEstablished {
		return ErrInvalidState
	}

	if conn == nil {
		return ErrNotConnected
	}

	if ctx.Done() != nil {
		release, err := s.requestWriteDeadline(ctx, conn)
		if err != nil {
			return err
		}
		defer release()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if owner != nil && owner.authority == adjOutInitial {
		if err := s.checkInitialWrite(owner); err != nil {
			return err
		}
	}
	// A refresh or drain replay re-advertises an existing Adj-RIB-Out entry.
	// Preserve its replay kind and origin when the sent event returns to the
	// RIB plugin; it is not a new plugin-owned replacement of a config-static
	// route.
	if replay.IsReplay() {
		meta := map[string]any{metaKeyReplay: replay.MetaValue()}
		if owner != nil && owner.reconcile {
			meta[bgptypes.ReconcileMeta] = true
		}
		s.sentMeta = meta
		defer func() { s.sentMeta = nil }()
	}
	before := s.updateSendTotals

	err := writeUpdate(s, update)
	if err == nil {
		err = s.flushWrites()
	} else if s.writePending && isRouteScopedSendError(err) {
		// The refusal condemns one part of the UPDATE. The caller counts the parts
		// written before it as sent, so they do not wait for a later write.
		if flushErr := s.flushWrites(); flushErr != nil {
			err = flushErr
		}
	}
	if counts != nil {
		// Earlier chunks can be accepted even when a later section is refused.
		// These are the same buffered-acceptance facts as the sent callbacks.
		counts.announcedRoutes = s.updateSendTotals.announcedRoutes - before.announcedRoutes
		counts.withdrawnRoutes = s.updateSendTotals.withdrawnRoutes - before.withdrawnRoutes
		counts.updates = s.updateSendTotals.updates - before.updates
	}
	if err != nil {
		if canceled := ctx.Err(); canceled != nil {
			// A canceled write may have emitted only part of a BGP frame, or
			// left whole frames staged. Let the reader retire the connection
			// rather than reusing that stream. This writer holds the write
			// path, so it takes the close routine's own step for a path that
			// cannot be waited for; Run's close then finds the path free and
			// clears the fields. An UPDATE refused before any octet was staged
			// left the stream whole, and the connection stays.
			if s.writeFailed != nil || s.writePending {
				dropConn(conn)
			}
			return canceled
		}
		// The socket deadline can fire before the context timer goroutine.
		if deadline, ok := ctx.Deadline(); ok && !s.clock.Now().Before(deadline) {
			if s.writeFailed != nil || s.writePending {
				dropConn(conn)
			}
			return context.DeadlineExceeded
		}
		return err
	}
	return nil
}

// requestWriteDeadline binds a socket write to its request's cancellation after
// ownership has been acquired: a canceled request expires the socket's write
// deadline at once, which fails a write blocked in the kernel. The deadline
// itself was armed by acquireWriteContext, as the earlier of the request's
// deadline and the session budget.
//
// The caller MUST call the returned cleanup before releaseWrites. It joins an
// in-flight cancellation callback, so the callback cannot expire the deadline
// after releaseWrites cleared it and poison the next writer's.
func (s *Session) requestWriteDeadline(ctx context.Context, conn net.Conn) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	canceled := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		_ = conn.SetWriteDeadline(s.clock.Now())
		close(canceled)
	})
	return func() {
		if !stop() {
			<-canceled
		}
	}, nil
}

// holdWrites takes the write path for a run of messages the caller sends with
// sendUpdateHeld, shutting out every other writer so nothing interleaves: the
// RS fast path gives up on a held path, and the forward pool waits for it. It
// is the held form of the write path acquisition (session_write_mutex.go). It
// arms no budget of its own, because the hold writes nothing: sendUpdateHeld
// arms one for each message, so the budget bounds one message's write and
// flush, and a long, healthy hold is never cut by it. Caller MUST call
// releaseWrites when done and use sendUpdateHeld instead of SendUpdate.
func (s *Session) holdWrites() {
	s.writeMu.Lock()
}

// releaseWrites releases the write path taken by holdWrites or by any form of
// the write path acquisition (session_write_mutex.go). It MUST follow every
// holdWrites and every acquisition that answered nil, on every way out of the
// writer, a failed write and a panic included (callers defer it), and MUST NOT
// follow an acquisition that answered an error. It clears the socket's
// write deadline first, so the next taker never meets a budget another writer
// armed. It clears whatever is armed (writeBudgetArmed), its holder's budget or
// one the route-server fast path left standing (releaseFastPathWrites): a write
// that failed and retired the session still has its deadline cleared before the
// path is given back, and on a socket with no budget armed it leaves the socket
// alone. It is the one release that clears; the fast path's keeps.
func (s *Session) releaseWrites() {
	// Before the path is given back: a socket write a panic unwound through
	// leaves its octets staged for the next taker (discardInterruptedWrite).
	s.discardInterruptedWrite()
	if s.writeBudgetArmed {
		s.writeBudgetArmed = false
		if s.conn != nil {
			// A socket closed under the writer has no deadline left to clear.
			_ = s.conn.SetWriteDeadline(time.Time{})
		}
	}
	s.writeMu.Unlock()
}

// sendUpdateHeld sends an UPDATE while writeMu is already held by the caller
// via holdWrites. Calling without holdWrites is undefined.
//
// It arms the session's write budget for this message alone, before the write:
// the hold it runs under spans many messages, and a budget armed once for the
// hold would cut a long sync to a peer that reads every one of them.
//
// It takes no s.mu. A holder of s.mu that waited for the writeMu this caller
// holds once deadlocked the peer for good here. The lock hierarchy now forbids
// that wait (see the Session type), and the state read needs no s.mu: s.fsm is
// set once in NewSession and FSM.State takes the FSM's own lock.
//
// A held run does not outlast a teardown by more than the message in flight.
// The FSM stays Established until the teardown has closed the connection, so
// the state read below does not end the run; the seal does (beginTeardown):
// writeUpdate refuses a sealed session with errAdjOutSession and writes
// nothing, so every later message of the run returns at once, the hold is
// released, and the teardown's NOTIFICATION, which waits for the path no
// longer than the control budget, is written to a peer that still reads.
func (s *Session) sendUpdateHeld(update *message.Update) error {
	state := s.fsm.State()

	if state != fsm.StateEstablished {
		return ErrInvalidState
	}

	if err := s.armWriteBudget(fwdWriteDeadline()); err != nil {
		// A socket that refuses its deadline is closed: retire the session, as
		// the write to it would have.
		s.retireWrite(err)
		return err
	}
	if err := s.writeUpdate(update); err != nil {
		return err
	}
	if err := s.flushWrites(); err != nil {
		return err
	}
	return nil
}

// SendAnnounce sends a BGP UPDATE message for announcing a route.
// Eliminates large buffer allocations by writing directly to session buffer.
// Returns ErrInvalidState if the session is not established.
// Returns ErrNextHopUnencodable, with nothing sent, when the route's next hop or
// linkLocalNextHop cannot fill the Next Hop field the encoder declares
// (WriteAnnounceUpdate, reactor_wire.go).
//
// RFC 4271 Section 4.3 - UPDATE Message Format.
// RFC 4760 Section 3 - MP_REACH_NLRI for IPv6 routes.
// RFC 2545 Section 3 - linkLocalNextHop, when valid, is appended after the global
// address and takes the Next Hop length octet to 32. The caller decides it.
// RFC 7911 - ADD-PATH encoding when addPath is true.
// RFC 6793 - 4-byte AS encoding when asn4 is true.
//
// Concurrent calls are serialized by writeMu.
func (s *Session) SendAnnounce(route bgptypes.RouteSpec, linkLocalNextHop netip.Addr, localAS uint32, isIBGP, asn4, addPath bool) error {
	return s.sendAnnounceStamped(route, linkLocalNextHop, localAS, isIBGP, asn4, addPath, 0)
}

func (s *Session) sendAnnounceStamped(route bgptypes.RouteSpec, linkLocalNextHop netip.Addr, localAS uint32, isIBGP, asn4, addPath bool, scopeGen uint64) error {
	s.mu.RLock()
	conn := s.conn
	state := s.fsm.State()
	s.mu.RUnlock()

	if state != fsm.StateEstablished {
		return ErrInvalidState
	}

	if conn == nil {
		return ErrNotConnected
	}

	if err := s.acquireWrite(fwdWriteDeadline()); err != nil {
		return err
	}
	defer s.releaseWrites()
	s.sentScopeGeneration = scopeGen
	defer func() { s.sentScopeGeneration = 0 }()

	// The writer refuses a next hop it cannot encode by writing nothing and
	// reporting 0 (WriteAnnounceUpdate, reactor_wire.go). Asking for the reason
	// first is what turns that refusal into something an operator can act on: a
	// silent no-op would look exactly like a route nobody asked for.
	if err := validateAnnounceNextHop(route, linkLocalNextHop); err != nil {
		return err
	}

	// RFC 4271 Section 4.3 - Zero-allocation: write UPDATE directly to session buffer
	s.writeBuf.Reset()
	n := writeAnnounceUpdate(s.writeBuf.Buffer(), 0, route, linkLocalNextHop, localAS, isIBGP, asn4, addPath)

	// Egress gate: an announce is always a route (never an EOR), so it honors the
	// peer's export filter chain here.
	//
	// n is not re-checked against message.HeaderLen, and the slice below would panic
	// if it were zero. It cannot be: WriteAnnounceUpdate returns 0 only when
	// announceNextHopOctets refuses, and ValidateAnnounceNextHop above called that
	// same pure function with the same two arguments and returned its error. The
	// coupling is the reason the refusal lives in one function rather than two, and
	// it is what makes this slice safe -- anyone splitting them owes this check.
	body := s.writeBuf.Buffer()[message.HeaderLen:n]
	// The same originate export input writeUpdateGated records, owned before a
	// filter's nested write can reuse s.writeBuf.
	input := s.capturePrePolicy(body, asn4)
	var extraBodies [][]byte
	if s.egressRouteFilter != nil {
		s.gateFailed = false
		s.gateUnbuilt = false
		s.gateExtraBodies = nil
		defer func() {
			s.gateGeneration = 0
			s.gateScopeGeneration = 0
			s.gateFailed = false
			s.gateUnbuilt = false
			s.gateExtraBodies = nil
		}() // the gate stamped it for this write alone
		suppress, override, follow := s.egressRouteFilter(body)
		failed := s.gateFailed
		extraBodies = s.gateExtraBodies
		s.gateExtraBodies = nil
		if override != nil {
			body = override
		}
		if len(follow) > 0 {
			// RFC 4271 Section 9.1.3: the direct origin writer shares the
			// same source-retirement and final-framing contract.
			if err := s.writeOriginPolicyRemovals(follow); err != nil {
				return err
			}
		}
		if suppress {
			if failed {
				return nil
			}
			// A nested write can have reused the buffer, so the one route is laid out
			// again to name it.
			s.writeBuf.Reset()
			n = writeAnnounceUpdate(s.writeBuf.Buffer(), 0, route, linkLocalNextHop, localAS, isIBGP, asn4, addPath)
			announced := bytes.Clone(s.writeBuf.Buffer()[message.HeaderLen:n])
			if err := s.settleDenied([][]byte{announced}); err != nil {
				return err
			}
			return s.flushWrites()
		}
	}
	defer s.installPrePolicy(input)()

	if err := s.writeDirectOriginBody(body); err != nil {
		return err
	}
	for _, extra := range extraBodies {
		if err := s.writeDirectOriginBody(extra); err != nil {
			return err
		}
	}
	return s.flushWrites()
}

func (s *Session) writeDirectOriginBody(body []byte) error {
	// The same RFC 4271 Section 5.1.3 refusal writeUpdateGated makes, on the other
	// writer of an originated route. This rail encodes a RouteSpec straight into
	// the session buffer instead of going through writeUpdate, so the question has
	// to be asked again rather than inherited. Withheld, not rewritten, and asked
	// after the export chain, for the reasons given there.
	if originatedNextHopIsPeerOwn(body, s.settings.Address) {
		if s.doctorPeer != nil {
			s.doctorPeer.recordRefusal(routeNextHopFailed, s.announcedRouteCount(body), refusalDetail{fix: staticNextHopFix})
		}
		sessionLogger().Warn("withholding originated route: its next hop is this peer's own address",
			"code", codeDoctorBGPRouteNotSent, "fix", staticNextHopFix,
			"peer", s.settings.Address,
			"rfc", "RFC 4271 Section 5.1.3",
			"action", "route not advertised to this peer; configure a next hop this peer can reach")
		// The version the peer holds is withdrawn, as in writePostPolicyUpdateBody.
		return s.refuseOwnNextHop(body)
	}

	if aigpPresent(body) && !s.aigpOriginAllowed(body) {
		_, err := s.writeUpdateWithoutAIGP(body, false)
		return err
	}

	return s.writeRawUpdateBody(body)
}

// sendWithdraw sends a BGP UPDATE message for withdrawing a route.
// Eliminates large buffer allocations by writing directly to session buffer.
// Returns ErrInvalidState if the session is not established.
//
// RFC 4271 Section 4.3 - UPDATE Message Format (Withdrawn Routes for IPv4).
// RFC 4760 Section 4 - MP_UNREACH_NLRI for IPv6 withdrawals.
// RFC 7911 - ADD-PATH encoding when addPath is true.
//
// Concurrent calls are serialized by writeMu.
func (s *Session) sendWithdraw(prefix netip.Prefix, addPath bool) error {
	s.mu.RLock()
	conn := s.conn
	state := s.fsm.State()
	s.mu.RUnlock()

	if state != fsm.StateEstablished {
		return ErrInvalidState
	}

	if conn == nil {
		return ErrNotConnected
	}

	if err := s.acquireWrite(fwdWriteDeadline()); err != nil {
		return err
	}
	defer s.releaseWrites()

	// RFC 4271 Section 4.3 - Zero-allocation: write UPDATE directly to session buffer
	s.writeBuf.Reset()
	n := writeWithdrawUpdate(s.writeBuf.Buffer(), 0, prefix, addPath)
	if err := s.writeRawUpdateBody(s.writeBuf.Buffer()[message.HeaderLen:n]); err != nil {
		return err
	}
	if err := s.flushWrites(); err != nil {
		return err
	}
	return nil
}

// sendRawUpdateBody sends a pre-encoded UPDATE message body (without BGP header).
// Used for zero-copy forwarding when encoding contexts match.
// Prepends the BGP header with correct length.
// Returns ErrInvalidState if the session is not established.
// Concurrent calls are serialized by writeMu.
func (s *Session) sendRawUpdateBody(body []byte) error {
	s.mu.RLock()
	conn := s.conn
	state := s.fsm.State()
	s.mu.RUnlock()

	if state != fsm.StateEstablished {
		return ErrInvalidState
	}

	if conn == nil {
		return ErrNotConnected
	}

	if err := s.acquireWrite(fwdWriteDeadline()); err != nil {
		return err
	}
	defer s.releaseWrites()

	if err := s.writeRawUpdateBody(body); err != nil {
		return err
	}
	if err := s.flushWrites(); err != nil {
		return err
	}
	return nil
}

// SendRawMessage sends raw bytes to the peer.
// If msgType is 0, payload is a full BGP packet (user provides marker+header+body).
// If msgType is non-zero, payload is message body only (we add the header).
// Concurrent calls are serialized by writeMu in both modes. Raw UPDATEs are
// locally originated and MUST satisfy the session's export final and AIGP
// origination policy. Opaque diagnostics also require an accepting export final.
// RFC 8212 Section 3: "Routes SHALL NOT be added to an Adj-RIB-Out associated
// with an EBGP peer if no explicit Export Policy has been applied."
func (s *Session) SendRawMessage(msgType uint8, payload []byte) error {
	s.mu.RLock()
	conn := s.conn
	s.mu.RUnlock()

	if conn == nil {
		return ErrNotConnected
	}

	if msgType == 0 {
		// Full packet mode - send as-is through bufWriter
		if err := s.acquireWrite(fwdWriteDeadline()); err != nil {
			return err
		}
		defer s.releaseWrites()
		return s.writeRawPacketHeld(payload)
	}

	if err := s.acquireWrite(fwdWriteDeadline()); err != nil {
		return err
	}
	defer s.releaseWrites()
	if s.writeFailed != nil {
		return s.writeFailed
	}

	if msgType == uint8(msgtype.TypeUPDATE) {
		opaque, err := s.writeOriginatedRawUpdate(payload, true)
		if err != nil {
			return err
		}
		return s.finishRawWrite(opaque)
	}

	// Message body mode - write header + body into session buffer
	totalLen := message.HeaderLen + len(payload)
	s.writeBuf.Reset()
	buf := s.writeBuf.Buffer()
	if totalLen > len(buf) {
		return wire.ErrUpdateTruncated
	}

	// Marker (16 bytes of 0xFF)
	copy(buf[:message.MarkerLen], message.Marker[:])

	// Length (2 bytes, big-endian)
	buf[16] = byte(totalLen >> 8)
	buf[17] = byte(totalLen)

	// Type (1 byte)
	buf[18] = msgType

	// Body
	copy(buf[message.HeaderLen:], payload)

	opaque := !rawControlPacket(buf[:totalLen])
	// RFC 8212 Section 3: an unknown diagnostic type cannot waive admission.
	if opaque && s.egressFinalAccepts != nil && !s.egressFinalAccepts(s.sentForward.exportKind()) {
		return nil
	}

	written, err := s.bufWriter.Write(buf[:totalLen])
	if err == nil && written != totalLen {
		err = io.ErrShortWrite
	}
	if err != nil {
		s.retireWrite(err)
		return err
	}
	s.writePending = true
	if err := s.finishRawWrite(opaque); err != nil {
		return err
	}
	if !opaque {
		s.rawControlWritten(buf[:totalLen])
	}
	return nil
}

// writeRawPacketHeld writes payload, a full BGP packet, as it is and flushes it.
// The caller MUST hold the write path through an acquisition, and MUST have
// established that the session has a connection.
func (s *Session) writeRawPacketHeld(payload []byte) error {
	if s.writeFailed != nil {
		return s.writeFailed
	}

	if len(payload) >= message.HeaderLen && payload[18] == byte(msgtype.TypeUPDATE) {
		opaque, err := s.writeOriginatedRawUpdate(payload[message.HeaderLen:], true)
		if err != nil {
			return err
		}
		return s.finishRawWrite(opaque)
	}
	opaque := len(payload) != 0 && !rawControlPacket(payload)
	// RFC 8212 Section 3: uncertain framing can conceal UPDATEs.
	if opaque && s.egressFinalAccepts != nil && !s.egressFinalAccepts(s.sentForward.exportKind()) {
		return nil
	}
	// RFC 7313 Section 4: enforce GR EoR gate atomically under writeMu.
	if err := s.checkRawBoRRAllowedHeld(payload); err != nil {
		return err
	}
	if opaque && s.wireWriter != nil {
		// Keep earlier encoder-owned bytes attributable to their writer.
		// This full-packet diagnostic owns the remaining bytes of the
		// connection: both a failed write and finishRawWrite retire it.
		if s.bufWriter.Buffered() != 0 {
			if err := s.flushWrites(); err != nil {
				return err
			}
		}
		s.wireWriter.callerFramed = true
	}
	written, err := s.bufWriter.Write(payload)
	if err == nil && written != len(payload) {
		err = io.ErrShortWrite
	}
	if err != nil {
		s.retireWrite(err)
		return err
	}
	if written != 0 {
		s.writePending = true
	}
	if err := s.finishRawWrite(opaque); err != nil {
		return err
	}
	if !opaque {
		s.rawControlWritten(payload)
	}
	return nil
}

// rawControlWritten accounts for packet, one whole message other than an UPDATE
// that the raw writer put on the socket, and publishes it when it is a
// ROUTE-REFRESH. The caller MUST hold writeMu, and MUST NOT pass an opaque
// packet (rawControlPacket), whose write ended the session.
//
// A ROUTE-REFRESH is the one control message Ze sends of its own accord through
// the raw writer: the refresh commands, the queued BoRR and EoRR, and Ze's
// requests for a peer's routes (sendRouteRefresh). An OPEN, KEEPALIVE or
// NOTIFICATION comes here only from the raw command. It is not published,
// because it is not the session's own: Graceful Restart and BMP would take an
// injected OPEN for the one the session negotiated with.
func (s *Session) rawControlWritten(packet []byte) {
	if len(packet) == 0 {
		return
	}
	s.noteControlWritten(len(packet))
	if packet[message.HeaderLen-1] != byte(msgtype.TypeROUTEREFRESH) {
		return
	}
	// The raw command can send a ROUTE-REFRESH cut short of the one
	// <AFI, SAFI> it names (RFC 2918 Section 3), which no subscriber can read.
	body := packet[message.HeaderLen:]
	if _, err := message.UnpackRouteRefresh(body); err != nil {
		return
	}
	s.publishControlSent(msgtype.TypeROUTEREFRESH, body)
}

// sendRouteRefresh writes frame, one complete ROUTE-REFRESH message, on the
// connection the session is Established on, and on no other. When that
// connection is gone or its teardown began it writes nothing and answers
// ErrNotConnected, or the error of the write that ended the session.
//
// A Session can hold two connections, one after the other. When the neighbor
// closes the first, nothing seals the session, and while its down is announced
// the peer still holds it, so it takes the neighbor's next connection (Accept).
// That connection is still exchanging OPENs, where a ROUTE-REFRESH ends it
// (RFC 6608 Section 4, refreshTarget). The FSM state read under writeMu tells
// the two apart: a Session enters Established once, it is offered the next
// connection only after it left that state (acceptOrReject), and a connection
// is installed under writeMu.
//
// A caller that chose the session before it writes MUST use this method and
// never SendRawMessage, which writes in any state. The caller MUST NOT hold
// s.mu or the write path: the write can block on the socket. Safe for
// concurrent use.
func (s *Session) sendRouteRefresh(frame []byte) error {
	if err := s.acquireWrite(fwdWriteDeadline()); err != nil {
		return err
	}
	defer s.releaseWrites()
	return s.writeRouteRefreshHeld(frame)
}

// sendRouteRefreshWithin is sendRouteRefresh for a caller that MUST NOT queue
// behind another writer for longer than wait: it answers errWritePathBusy, with
// nothing written, when the path stayed held that long. Its own write has the
// budget of sendRouteRefresh's.
func (s *Session) sendRouteRefreshWithin(wait time.Duration, frame []byte) error {
	if err := s.acquireWriteWithin(wait, fwdWriteDeadline()); err != nil {
		return err
	}
	defer s.releaseWrites()
	return s.writeRouteRefreshHeld(frame)
}

// writeRouteRefreshHeld writes frame for the two senders above, under
// sendRouteRefresh's contract. The caller MUST hold the write path.
func (s *Session) writeRouteRefreshHeld(frame []byte) error {
	// A failed write sealed the session, and its error says why it ended.
	if s.writeFailed != nil {
		return s.writeFailed
	}
	if s.fsm.State() != fsm.StateEstablished {
		return ErrNotConnected
	}
	if s.tearingDown.Load() {
		return ErrNotConnected
	}
	if s.conn == nil {
		return ErrNotConnected
	}
	return s.writeRawPacketHeld(frame)
}

// finishRawWrite MUST follow a raw write under writeMu. Successful diagnostic
// emission is success even when Ze then resets its unaccountable session.
// The reset is a local safety policy, not an RFC 7606 receiver action.
func (s *Session) finishRawWrite(opaque bool) error {
	if err := s.flushWrites(); err != nil {
		return err
	}
	if opaque {
		sessionLogger().Warn("raw diagnostic bytes sent; retiring session with unaccountable outbound ownership",
			"code", codeDoctorBGPSessionDropped,
			"peer", s.settings.Address)
		s.retireWrite(errRawOwnership)
	}
	return nil
}

// rawControlPacket proves an unchanged full packet has no trailing UPDATE or
// uncertain framing. Opaque emission requires an accepting export final.
// RFC 4271 Section 4.1 defines the Marker, Length and Type header fields.
func rawControlPacket(packet []byte) bool {
	header, err := message.ParseHeader(packet)
	if err != nil {
		return false
	}
	if int(header.Length) != len(packet) {
		return false
	}
	switch header.Type {
	case msgtype.TypeOPEN, msgtype.TypeNOTIFICATION, msgtype.TypeKEEPALIVE, msgtype.TypeROUTEREFRESH:
		return true
	case msgtype.TypeUPDATE:
		return false
	default:
		// The diagnostic API admits unknown message types, whose effects are opaque.
		return false
	}
}

// noteAdvertised records that a message making a destination reachable has been
// written on this connection.
//
// reachable is FALSE for an End-of-RIB and for a pure withdrawal, which is the
// distinction the state exists to keep: neither advertises a route, so neither
// gives a later withdrawal a route to name (RFC 4271 Section 4.3,
// Session.advertised).
func (s *Session) noteAdvertised(reachable bool) {
	if !reachable {
		return
	}
	s.advertised.Store(true)
}

// bodyIsReachable reports whether a flat UPDATE body, the form the forwarding
// rails write, makes a destination reachable.
//
// RFC 4271 Section 4.3 carries an IPv4 unicast advertisement in the Network
// Layer Reachability Information field. RFC 4760 Section 3 carries every other
// family's in MP_REACH_NLRI. An UPDATE with neither carries only withdrawals,
// or is the End-of-RIB marker of RFC 4724 Section 2.
//
// A body it cannot parse answers FALSE. The state it feeds only ever PERMITS a
// withdrawal, so an unreadable body leaves the withdrawal withheld and named
// rather than sent on a guess (ai/rules/principles.md).
func bodyIsReachable(body []byte) bool {
	sections, err := wire.ParseUpdateSections(body)
	if err != nil {
		return false
	}
	if len(sections.NLRI(body)) > 0 {
		return true
	}
	_, _, _, found := attribute.AttrFind(sections.Attrs(body), attribute.AttrMPReachNLRI)
	return found
}
