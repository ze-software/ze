// Design: docs/architecture/behavior/peer-lifecycle.md -- why a session left Established
// RFC: standards/rfc/short/rfc4724.md
// RFC: standards/rfc/short/rfc7854.md
// Related: peer_run.go -- the FSM callback that derives the close from its transition
// Related: reactor_api.go -- apiStateObserver, which hands the close to the plugins

package reactor

import (
	"errors"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// sessionClose says why an Established session closed, once, for every
// consumer of the down: the reason the plugins read (one of the rpc.Reason*
// constants) and the RFC 4271 Section 8.1 number of the FSM event that closed
// the session. fsmEvent is zero for a close no FSM event made, such as a peer
// removed from the configuration, which is the value RFC 7854 Section 4.9
// gives "no relevant Event code".
type sessionClose struct {
	reason   string
	fsmEvent uint16
	// notification is the NOTIFICATION that closed the session, set only when
	// reason is rpc.ReasonNotification (Peer.closingNotification).
	notification plugin.CloseNotification
	// generation is the peer's forward generation when the session ended,
	// read by the goroutine ending it before the next session can reach
	// Established, so it is at least the generation every path the session
	// wrote carries and below every later session's. Plugins receive it as
	// session-generation (plugin.PeerInfo.SessionGeneration).
	generation uint64
	// destinationSession is read from the ended Session, never the peer's
	// current connection. A delayed DOWN cannot retire a replacement worker.
	destinationSession uint64
	connectionID       uint64 // original ended Session, never a replacement
	// negotiatedOnly says the session ended before it came up
	// (endNegotiatedSession). Plugins receive it as plugin.PeerInfo.NegotiatedOnly.
	negotiatedOnly bool
	// receipt is the ended session's source receipt, nil when it had none. The
	// down event carries it to deliverPeerState (plugin.PeerInfo.PeerDownReceipt).
	receipt *liveSourceReceipt
}

// closeCause returns the first close reason recorded on session
// (Session.setCloseReason), or nil when nothing recorded one.
func closeCause(session *Session) error {
	cause := session.closeReason.Load()
	if cause == nil {
		return nil
	}
	return *cause
}

// ErrWritePathHeld marks the cause of a session whose close met a write path
// another writer held, and reported it under its own code
// (Session.reportWritePathHeld).
var ErrWritePathHeld = errors.New("the session closed while another writer held its write path")

// leaveCause answers cause, the close reason the leave recorded at its FSM
// transition, joined with ErrWritePathHeld when a close of session reported a
// held write path, so errors.Is answers for both. sessionDroppedOwed reads it.
// It MUST be read after Session.Run returned: the close that reports a held
// path runs after the transition (the hold timer fires its event first).
func leaveCause(session *Session, cause error) error {
	if !session.writePathHeldReported.Load() {
		return cause
	}
	if cause == nil {
		return ErrWritePathHeld
	}
	return errors.Join(cause, ErrWritePathHeld)
}

// sessionCloseFor derives the close of a session that left Established on
// event. notified is true when a NOTIFICATION crossed the wire on this session,
// in either direction (Peer.notificationExchanged). publicationFailed is true
// when the session's received UPDATEs could not all be published to the
// plugins (receivePublication.failed), read once the delivery worker exited.
// cause is the session's recorded close reason (closeCause), nil when none
// was recorded.
//
// The NOTIFICATION decides first, because two RFCs make it the deciding fact.
// RFC 4724 Section 4: "the normal BGP procedures MUST be followed when the
// TCP session terminates due to the sending or receiving of a BGP NOTIFICATION
// message." RFC 8538 relaxes that only when the "N" bit has been exchanged,
// and ze never advertises it (peer_gr_flags.go sets the R and F bits alone),
// so every NOTIFICATION here takes the normal procedures.
//
// Without a NOTIFICATION, a failed publication decides next. The delivery
// worker tears the session down with a Cease when it cannot publish, and
// when that Cease is delivered the NOTIFICATION already decided. When it was
// not written, or the session had ended before the failure, nothing on the
// wire says the session's Adj-RIB-In is invalid, yet it is: the plugins never
// saw some of its UPDATEs. The reason says so, rpc.ReasonAdjRIBInInvalid,
// rather than claiming a NOTIFICATION, and Graceful Restart retains nothing
// for it (rpc.ReasonForbidsRetention).
//
// Without either, the transport failing is its own cause. RFC 7854
// Section 4.9: "Reason 4: The remote system closed the session without a
// notification message.  This includes any unexpected termination of the
// transport session, so in some cases both the local and remote systems might
// consider this to apply." Event 18 is that termination.
//
// The GR-aware congestion teardown (forward_pool_congestion.go) also fires
// Event 18, so the GR state machine runs the procedure a transport loss runs,
// but nothing failed: ze closed the transport itself, with no NOTIFICATION.
// It records ErrCongestionTeardown as the session's close reason first, and
// that close is reported as a local close carrying Event 18. RFC 7854 Section
// 4.9: "Reason 2: The local system closed the session.  No notification
// message was sent." Graceful Restart still retains routes for it, because
// only a NOTIFICATION takes the normal procedures.
//
// Any other event is ze closing the session with no NOTIFICATION reaching the
// peer, typically a Cease that could not be written.
func sessionCloseFor(notified, publicationFailed bool, event fsm.Event, cause error) sessionClose {
	// RFC 7854 Section 4.9: "Two bytes both set to 0 are used to indicate
	// that no relevant Event code is defined." An event with no registered
	// number gets that answer rather than ze's internal ordinal.
	number, registered := event.Number()
	if !registered {
		number = 0
	}

	// RFC 4724 Section 4: "It is noted that the normal BGP procedures MUST be
	// followed when the TCP session terminates due to the sending or
	// receiving of a BGP NOTIFICATION message."
	if notified {
		return sessionClose{reason: rpc.ReasonNotification, fsmEvent: number}
	}
	if publicationFailed {
		return sessionClose{reason: rpc.ReasonAdjRIBInInvalid, fsmEvent: number}
	}
	if event != fsm.EventTCPConnectionFails {
		return sessionClose{reason: rpc.ReasonLocalClose, fsmEvent: number}
	}
	// RFC 7854 Section 4.9: "Reason 2: The local system closed the session.
	// No notification message was sent."
	if errors.Is(cause, ErrCongestionTeardown) {
		return sessionClose{reason: rpc.ReasonLocalClose, fsmEvent: number}
	}
	return sessionClose{reason: rpc.ReasonTCPFailure, fsmEvent: number}
}

// sessionDroppedOwed reports whether the end of an Established session owes
// the session-dropped event on the report bus. notified and cause are the
// inputs sessionCloseFor reads. The event stands for a close nothing else
// reported, so three closes owe none: one where a NOTIFICATION crossed the
// wire, which raised its own event, one whose recorded cause is a write budget
// expiry, which the session reported under its own code when it happened
// (Session.reportWriteBudgetExpiry), and one that met a held write path, which
// the close routine reported under its own code (Session.reportWritePathHeld,
// carried here by leaveCause). One close gives one event.
func sessionDroppedOwed(notified bool, cause error) bool {
	if notified {
		return false
	}
	if errors.Is(cause, ErrWritePathHeld) {
		return false
	}
	return !errors.Is(cause, ErrWriteBudgetExpired)
}
