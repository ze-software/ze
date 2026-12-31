// Design: docs/architecture/core-design.md — BGP message type handlers
// RFC: standards/rfc/short/rfc4271.md — message header errors, OPEN and UPDATE handling
// RFC: standards/rfc/short/rfc2918.md — the ROUTE-REFRESH message
// RFC: standards/rfc/short/rfc7313.md — Enhanced Route Refresh, BoRR and EoRR
// Overview: session.go — BGP session struct, constructor, accessors, run loop
// Related: session_prefix.go — prefix limit enforcement (RFC 4486)

package reactor

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"

	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/family"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/bgp/capability"
)

// handleUnknownType refuses a message header whose Type field ze does not
// recognize.
//
// RFC 4271 Section 6.1: "If the Type field of the message header is not
// recognized, then the Error Subcode MUST be set to Bad Message Type. The Data
// field MUST contain the erroneous Type field." Both halves are obligations, so
// the subcode is NotifyHeaderBadType and the Data is the one offending octet.
//
// It previously sent subcode 0 with a prose string, on the authority of a
// comment reading "ExaBGP format". That was wrong twice over: a peer's behavior
// is not an authority against the RFC (ai/rules/rfc-compliance.md), and ExaBGP
// itself now raises the conformant (1,3) from Message.unpack. A reader cannot
// parse prose out of the Data field, and the octet the RFC asks for was the one
// thing the old message did not carry.
func (s *Session) handleUnknownType(msgType msgtype.MessageType) error {
	s.mu.RLock()
	conn := s.conn
	s.mu.RUnlock()

	s.logNotifyErr(conn,
		message.NotifyMessageHeader,
		message.NotifyHeaderBadType,
		[]byte{byte(msgType)},
	)
	s.logFSMEvent(fsm.EventBGPHeaderErr)
	s.closeConn()

	return fmt.Errorf("%w: unknown type %d", ErrInvalidMessage, msgType)
}

// handleOpen processes a received OPEN message.
func (s *Session) handleOpen(body []byte) error {
	admitted, err := s.admitOpen(body)
	if err != nil {
		return err
	}
	return admitted.advance()
}

func (s *Session) admitOpen(body []byte) (*openAdmission, error) {
	s.openMu.Lock()
	defer s.unlockOpen()
	if err := s.checkOpenState(); err != nil {
		return nil, err
	}
	open, err := message.UnpackOpen(body)
	if err != nil {
		return nil, s.rejectOpenCapabilityError(err)
	}
	return s.validateOpenLocked(open)
}

func (s *Session) admitParsedOpen(open *message.Open) (*openAdmission, error) {
	s.openMu.Lock()
	defer s.unlockOpen()
	if err := s.checkOpenState(); err != nil {
		return nil, err
	}
	return s.validateOpenLocked(open)
}

// checkOpenState MUST run under openMu before decoding or validation. It counts
// the OPEN once the session state admits it.
// RFC 6608 Section 4: refuseUnexpectedOpenLocked owns the refusal.
func (s *Session) checkOpenState() error {
	if err := s.refuseUnexpectedOpenLocked(); err != nil {
		return err
	}
	if s.onOpenRecv != nil {
		s.onOpenRecv()
	}
	// Before the checks, which ask the plugins: a slow answer about this OPEN
	// must not run into the bound that only covers its arrival.
	s.filterHoldOpenArrivedLocked()
	return nil
}

// refuseUnexpectedOpen is the read loop's screen, before the OPEN reaches a
// plugin. The caller MUST NOT hold openMu.
// RFC 6608 Section 4: refuseUnexpectedOpenLocked owns the refusal.
func (s *Session) refuseUnexpectedOpen() error {
	s.openMu.Lock()
	defer s.unlockOpen()
	return s.refuseUnexpectedOpenLocked()
}

// refuseUnexpectedOpenLocked answers an OPEN the session is not waiting for with
// an FSM Error and ends the session. It MUST run under openMu.
func (s *Session) refuseUnexpectedOpenLocked() error {
	// An OPEN is only legitimate while we are WAITING for the peer's OPEN. Once
	// we have one, a further OPEN on the SAME connection must not be processed:
	// without this gate handleOpen runs the whole path again on a live session,
	// overwriting s.peerOpen and calling negotiateWith, so a peer could silently
	// change the negotiated capability set (families, AddPath, ASN4) mid-session
	// on an already-established peering.
	//
	// RFC 6608 Section 4 updates RFC 4271: an unexpected OPEN on this SAME
	// connection earns FSM Error subcode 2 in OpenConfirm or 3 in Established,
	// with the OPEN type as its one-octet Data. Collision resolution for an OPEN
	// on a DIFFERENT pending connection remains the RFC 4271 Section 6.8 path.
	// draft-ietf-idr-bgp-bfd-strict-mode Section 8.5.5 extends this gate to
	// OpenSent: "If the FSM is in the OpenSentBfdUpPending sub-state or the
	// OpenSentConfirmedBfdUpPending sub-state, the reception of a second OPEN
	// message is a FSM error." Without it a strict session, which STAYS in
	// OpenSent while it waits, re-runs negotiateWith on the second OPEN -- the
	// very mid-session re-negotiation this gate exists to stop -- and
	// EnterBfdUpPending demotes a Confirmed sub-state back to Pending, so the
	// next BFD Up lands in OpenConfirm against a peer that already confirmed.
	//
	// Sections 8.3.5 and 8.4.5 impose the same second-OPEN refusal in the
	// Connect/Active DelayOpen pending states. Their Event 20 catchall and
	// OpenSent's Event 19 arm apply the counter and Idle transition; none
	// may negotiate capabilities a second time.
	if pending := s.fsm.BfdSubState(); pending != fsm.SubStateNone {
		s.notifyFSMMessageError(s.fsm.State(), msgtype.TypeOPEN)
		event := fsm.EventBGPOpen
		if pending == fsm.SubStateConnectDelayOpenBfdUpPending ||
			pending == fsm.SubStateActiveDelayOpenBfdUpPending {
			event = fsm.EventBGPOpenWithDelayOpenTimer
		}
		s.logFSMEvent(event)
		s.closeConn()
		return fmt.Errorf("%w: second OPEN in the %s sub-state", ErrInvalidState, pending)
	}

	if state := s.fsm.State(); state == fsm.StateEstablished || state == fsm.StateOpenConfirm {
		// Counted at the refusal, not after the send: what an operator needs to
		// know is that this peer tried to re-negotiate mid-session, which is
		// true whether or not the NOTIFICATION made it onto a socket the peer may
		// already have abandoned.
		if s.prefixMetrics != nil {
			s.prefixMetrics.openInEstablished.With(s.addrLabel, s.networkInstanceLabel()).Inc()
		}
		s.notifyFSMMessageError(state, msgtype.TypeOPEN)
		// MUST fire the FSM event, not just close the socket. Section 8.2.2's
		// action list for terminating on Event 19 is not only the NOTIFICATION:
		// it also "deletes all routes associated with this connection",
		// "releases all BGP resources" and "changes its state to Idle". In this
		// reactor all three hang off the FSM transition, not off closeConn:
		// peer_run.go's `from == fsm.StateEstablished` branch (leaveSession)
		// releases BFD and closes the leave signal that runOnce's down
		// (sessionDown) waits on before raiseSessionDropped and
		// notifyPeerClosed, and notifyPeerClosed is the sole producer of the
		// SessionStateDown that makes adj_rib_in drop the peer's stored
		// routes and clear peerUp.
		// Returning here without it would leave a dead peer marked up with its
		// routes retained, and replay them on reconnect. EventBGPOpen lands in
		// the Established/OpenConfirm default arm, which changes state to Idle
		// and returns the ErrFSMError sentinel that logFSMEvent records.
		s.logFSMEvent(fsm.EventBGPOpen)
		s.closeConn()
		return fmt.Errorf("%w: OPEN received in %s", ErrInvalidState, state)
	}
	return nil
}

// validateOpenLocked MUST run under openMu after checkOpenState. It builds
// a negotiated result and retains the admitted OPEN for reload probes, without
// publishing negotiated capabilities, advancing the FSM or sending KEEPALIVE.
// Both wire and pre-parsed receipts use this one semantic policy.
func (s *Session) validateOpenLocked(open *message.Open) (*openAdmission, error) {

	// Validate version.
	if open.Version != 4 {
		s.mu.RLock()
		conn := s.conn
		s.mu.RUnlock()

		// RFC 4271 Section 6.2: "The Data field is a 2-octet unsigned integer, which
		// indicates the largest, locally-supported version number less than the version
		// the remote BGP peer bid ... or if the smallest, locally-supported version number
		// is greater than the version the remote BGP peer bid, then the smallest,
		// locally-supported version number." Ze supports version 4 alone, so both arms
		// answer 4, and it is sent on two octets as the sentence requires.
		s.logNotifyErr(conn,
			message.NotifyOpenMessage,
			message.NotifyOpenUnsupportedVersion,
			[]byte{0, 4},
		)
		s.logFSMEvent(fsm.EventBGPOpenMsgErr)
		s.closeConn()
		return nil, ErrUnsupportedVersion
	}

	// RFC 4271 Section 6.2: "An implementation MUST reject Hold Time values
	// of one or two seconds."
	if err := open.ValidateHoldTime(); err != nil {
		s.mu.RLock()
		conn := s.conn
		s.mu.RUnlock()

		// Send NOTIFICATION with the error (already a *Notification).
		if notif, ok := errors.AsType[*message.Notification](err); ok {
			s.logNotifyErr(conn, notif.ErrorCode, notif.ErrorSubcode, notif.Data)
		}
		s.logFSMEvent(fsm.EventBGPOpenMsgErr)
		s.closeConn()
		return nil, fmt.Errorf("invalid hold time %d: %w", open.HoldTime, err)
	}

	// RFC 7607 Section 2: abort the connection when the peer presents AS 0, with OPEN
	// Message Error / Bad Peer AS. It runs before the identifier check because the AS is
	// what scopes identifier uniqueness (RFC 6286 Section 2.1).
	peerCaps, err := s.validateOpenPeerAS(open)
	if err != nil {
		return nil, err
	}

	// RFC 6286 Section 2.2: reject a zero BGP Identifier, or this speaker's own identifier
	// from an internal peer, with OPEN Message Error / Bad BGP Identifier.
	if err := s.validateOpenIdentifier(open); err != nil {
		return nil, err
	}

	// Validate OPEN pair via the peer callback (plugins such as RFC 9234 Role, plus the
	// RFC 6286 Section 2.1 AS-wide identifier claim).
	// Called BEFORE negotiation — saves work if rejected.
	if err := s.runOpenValidator(open); err != nil {
		return nil, err
	}

	proposal, err := s.openProposal()
	if err != nil {
		return nil, err
	}

	// Peer capabilities were validated before checking AS identity.
	localCaps, err := capability.ParseFromOptionalParams(proposal.message.OptionalParams, proposal.message.ExtendedParams)
	if err != nil {
		return nil, fmt.Errorf("parse local OPEN capabilities: %w", err)
	}

	// Negotiate capabilities.
	negotiated := proposal.prepareNegotiation(open, localCaps, peerCaps)

	// Validate required families and capabilities are negotiated.
	s.mu.RLock()
	conn := s.conn
	neg := negotiated
	requiredFamilies := proposal.settings.RequiredFamilies
	requiredCaps := proposal.settings.RequiredCapabilities
	refusedCaps := proposal.settings.RefusedCapabilities
	s.mu.RUnlock()

	if len(requiredFamilies) > 0 && neg != nil {
		if missing := neg.CheckRequired(requiredFamilies); len(missing) > 0 {
			// Required families not negotiated - send NOTIFICATION and reject.
			// RFC 5492 Section 3: Use Unsupported Capability subcode.
			capData := buildUnsupportedCapabilityData(missing)
			s.logNotifyErr(conn,
				message.NotifyOpenMessage,
				message.NotifyOpenUnsupportedCapability,
				capData,
			)
			s.logFSMEvent(fsm.EventBGPOpenMsgErr)
			s.closeConn()
			return nil, fmt.Errorf("%w: required families not negotiated: %v", ErrInvalidState, missing)
		}
	}

	// RFC 5492 Section 3: Validate required/refused capability codes.
	if err := s.validateCapabilityModes(conn, neg, requiredCaps, refusedCaps, localCaps, peerCaps); err != nil {
		return nil, err
	}

	// Validate per-family ADD-PATH required/refused.
	if err := s.validateAddPathFamilyModes(conn, neg, proposal.settings.RequiredAddPathFamilies, proposal.settings.RefusedAddPathFamilies, localCaps, peerCaps); err != nil {
		return nil, err
	}

	if s.tearingDown.Load() {
		return nil, ErrNotConnected
	}
	if conn == nil {
		return nil, ErrNotConnected
	}
	if s.socketClosedIs(conn) {
		return nil, ErrNotConnected
	}
	if s.Conn() != conn {
		return nil, ErrNotConnected
	}
	// RFC 4271 Section 8.2.2, Event10: semantic validation grants no reprieve.
	if s.rejectExpiredHold() {
		return nil, ErrHoldTimerExpired
	}
	s.mu.Lock()
	s.peerOpen = open
	s.mu.Unlock()
	// RFC 4271 Section 6.2: "All errors detected while processing the OPEN
	// message MUST be indicated by sending the NOTIFICATION message with the
	// Error Code OPEN Message Error." So every check above ran, and answered a
	// bad OPEN, before the wait for a filter's data.
	s.boundFilterHoldLocked(open)
	return &openAdmission{session: s, conn: conn, proposal: proposal, open: open, negotiated: negotiated, localCaps: localCaps}, nil
}

func (s *Session) rejectOpenCapabilityError(err error) error {
	s.mu.RLock()
	conn := s.conn
	s.mu.RUnlock()

	// RFC 4271 Section 6.2: a recognized malformed Optional Parameter
	// "MUST be set to 0 (Unspecific)". Unsupported Capability describes a
	// failed capability requirement, not malformed capability encoding.
	subcode := uint8(0)
	if errors.Is(err, capability.ErrUnsupportedParameter) {
		subcode = message.NotifyOpenUnsupportedOptParam
	}

	s.logNotifyErr(conn, message.NotifyOpenMessage, subcode, nil)
	s.logFSMEvent(fsm.EventBGPOpenMsgErr)
	s.closeConn()
	return fmt.Errorf("%w: parse peer OPEN capabilities: %w", ErrInvalidMessage, err)
}

// handleKeepalive processes a received KEEPALIVE message.
// RFC 4271 §8.2.2 Event 26: the HoldTimer restart is done by the FSM
// inside handleOpenConfirm / handleEstablished when EventKeepaliveMsg
// fires. This function only drives the OpenConfirm -> Established
// side-effects (the BFD hold-down and the RFC 9687 Send Hold Timer) that
// the FSM layer deliberately does not own.
func (s *Session) handleKeepalive() error {
	// Callers MUST NOT hold openMu: the read dispatcher and the independent
	// hold-down callback enter here without it. A BFD release sends its
	// KEEPALIVE before changing state (draft Sections 8.3.1/8.4.1/8.5.1);
	// an immediate reply must wait for that complete action list.
	state := s.fsm.State()
	if state != fsm.StateEstablished {
		s.openMu.Lock()
		defer s.unlockOpen()
		state = s.fsm.State()
	}
	// Established is the steady-state fast path: no extra lock or State read.
	// A Session is retired, not reused, when that connection ends.
	if state == fsm.StateOpenConfirm {
		return s.confirmKeepaliveLocked()
	}

	return s.fsmMessageEvent(fsm.EventKeepaliveMsg, msgtype.TypeKEEPALIVE)
}

// confirmKeepaliveLocked acts on the peer's KEEPALIVE in OpenConfirm: it moves
// the session to Established, or holds the KEEPALIVE while a BFD hold-down or an
// import filter does not permit that yet. The caller MUST hold openMu.
func (s *Session) confirmKeepaliveLocked() error {
	// draft-ietf-idr-bgp-bfd-strict-mode Section 10: "the BGP state machine
	// is permitted to transition to the Established state from the
	// OpenConfirm state after the locally configured BFD hold-down interval
	// is observed". This is that transition, so this is where the interval
	// is served. The session stays in OpenConfirm, and RFC 4271 Section
	// 8.2.2 Event 26's "restarts the HoldTimer" is applied here rather than
	// by the FSM, because the FSM event is withheld with it.
	if s.bfdHoldDownPending() {
		s.bfdHoldDownKeepalive.Store(true)
		s.timers.ResetHoldTimer()
		sessionLogger().Info("bfd strict-mode: observing the hold-down interval before establishing",
			"peer", s.settings.Address, "hold-down", s.timers.BfdHoldDown())
		return nil
	}
	if s.holdKeepaliveForFilterLocked() {
		// RFC 4271 Section 8.2.2, Event 26: "restarts the HoldTimer".
		s.timers.ResetHoldTimer()
		return nil
	}
	// The KeepaliveTimer already runs: every path into OpenConfirm started
	// it. Starting it again here would put off the next KEEPALIVE.
	//
	// Start RFC 9687 Send Hold Timer: detects when we cannot send
	// any data to the peer (stuck TCP). Resets on every successful write.
	s.startSendHoldTimer()
	return s.fsmMessageEvent(fsm.EventKeepaliveMsg, msgtype.TypeKEEPALIVE)
}

// fsmMessageEvent fires the FSM event a received message stands for. When the
// FSM answers it with ErrFSMError in OpenSent, OpenConfirm or Established, this
// sends the Finite State Machine Error NOTIFICATION and closes the connection.
// The FSM has already counted the attempt and moved to Idle, and the error it
// returns ends the read loop, which is what releases the session.
//
// Connect and Active also answer ErrFSMError for their "any other event".
// DelayOpen and strict pending make received messages reachable there; those
// catchall clauses send no NOTIFICATION and Run retires the failed session.
// RFC 6608's diagnostic uses the receiving state, retained before Event moves it.
func (s *Session) fsmMessageEvent(event fsm.Event, received msgtype.MessageType) error {
	state := s.fsm.State()
	err := s.fsm.Event(event)
	if !errors.Is(err, fsm.ErrFSMError) {
		return err
	}
	if !fsmErrorNotifies(state) {
		return err
	}

	// RFC 4271 Section 8.2.2: "In response to any other event (Events 9,
	// 11-13, 20, 25-28), the local system: - sends the NOTIFICATION with the
	// Error Code Finite State Machine Error". OpenConfirm ("Events 9, 12-13,
	// 20, 27-28") and Established ("Events 9, 12-13, 20-22") open their lists
	// with the same action.
	s.notifyFSMMessageError(state, received)
	s.closeConn()
	return fmt.Errorf("%w: %s received in %s", err, event, state)
}

// fsmErrorNotifies answers whether RFC 4271 Section 8.2.2 opens the "any other
// event" list of state with a Finite State Machine Error NOTIFICATION.
func fsmErrorNotifies(state fsm.State) bool {
	// Predicate selecting only states whose FSM-error path sends a NOTIFICATION.
	//exhaustive:ignore
	switch state {
	case fsm.StateOpenSent, fsm.StateOpenConfirm, fsm.StateEstablished:
		return true
	}
	return false
}

// updateIsUnexpected keeps UPDATEs out of consumers before Established.
// RFC 4271 Section 9: "An UPDATE message may be received only in the
// Established state." The receiving state's existing event handling determines
// teardown or Idle's ignore.
func updateIsUnexpected(state fsm.State) bool {
	return state != fsm.StateEstablished
}

// handleNotification processes a received NOTIFICATION message.
// It logs one WARN line for it (logNotificationReceived), the RFC 9003 Shutdown
// Communication included.
func (s *Session) handleNotification(body []byte) error {
	s.openMu.Lock()
	defer s.unlockOpen()
	notif, err := message.UnpackNotification(body)
	if err != nil {
		s.logFSMEvent(fsm.EventNotifMsgVerErr)
		return fmt.Errorf("unpack NOTIFICATION: %w", err)
	}

	if s.onNotifRecv != nil {
		s.onNotifRecv(uint8(notif.ErrorCode), notif.ErrorSubcode)
	}

	s.noteASMigrationRejection(notif)

	s.logNotificationReceived(notif)

	// OpenSent files Event 25 under "any other event", so there the FSM
	// answers with a Finite State Machine Error and fsmMessageEvent writes it.
	// Event 24 is not on that list: OpenSent and OpenConfirm answer it with no
	// NOTIFICATION and no ConnectRetryCounter change.
	event := notificationEvent(notif)
	if fsmErr := s.fsmMessageEvent(event, msgtype.TypeNOTIFICATION); fsmErr != nil {
		sessionLogger().Warn("FSM event failed",
			"code", codeDoctorBGPSessionDropped,
			"peer", s.settings.Address, "event", event, "error", fsmErr)
	}
	s.timers.StopAll()
	s.closeConn()

	return fmt.Errorf("%w: %s", ErrNotificationRecv, notif.String())
}

// logNotificationReceived writes the one WARN line a received NOTIFICATION
// leaves, at the level an operator runs at by default: a peer that refuses
// Ze's OPEN answers with a NOTIFICATION, and this line is the only place the
// log says why the session never came up. It names the peer, the FSM state the
// NOTIFICATION arrived in, and the code and subcode as names and numbers.
func (s *Session) logNotificationReceived(notif *message.Notification) {
	log := sessionLogger()
	// RFC 9003 Section 2: the Shutdown Communication a Cease / Administrative
	// Shutdown or Administrative Reset NOTIFICATION carries rides in the same
	// line, so one NOTIFICATION is one line.
	msg, msgErr := notif.ShutdownMessage()
	if msgErr != nil {
		// RFC 9003 Section 4: "If a Shutdown Communication with an invalid
		// UTF-8 sequence is received, a message indicating this event SHOULD
		// be logged for the attention of the operator."
		log = log.With("message-error", msgErr.Error())
	} else if msg != "" {
		log = log.With("message", msg)
	}
	// The attribute order is the line docs/guide/operations.md shows and
	// test/plugin/open-refused-notification-warn.ci reads: the doctor code
	// follows the NOTIFICATION code it names, before the subcode.
	log.Warn("notification received",
		"peer", s.settings.Address, "state", s.fsm.State().String(),
		"notify-code", notif.ErrorCode.String(), "notify-code-number", uint8(notif.ErrorCode),
		"code", codeDoctorBGPNotificationReceived,
		"subcode", notif.SubcodeString(), "subcode-number", notif.ErrorSubcode)
}

// notificationEvent names the FSM event a received NOTIFICATION stands for.
//
// RFC 4271 Section 8.1.5: "Event 24: NotifMsgVerErr. Definition: An event is
// generated when a NOTIFICATION message with "version error" is received." and
// "Event 25: NotifMsg. Definition: An event is generated when a NOTIFICATION
// message is received and the error code is anything but "version error"."
// RFC 4271 Section 6.2 names that error: "If the version number in the Version
// field of the received OPEN message is not supported, then the Error Subcode
// MUST be set to Unsupported Version Number." So the version error is OPEN
// Message Error (2) with subcode Unsupported Version Number (1), and only that.
func notificationEvent(notif *message.Notification) fsm.Event {
	if notif.ErrorCode != message.NotifyOpenMessage {
		return fsm.EventNotifMsg
	}
	if notif.ErrorSubcode != message.NotifyOpenUnsupportedVersion {
		return fsm.EventNotifMsg
	}
	// RFC 4271 Section 8.2.2, OpenSent: "If a NOTIFICATION message is received
	// with a version error (Event 24), the local system: - sets the
	// ConnectRetryTimer to zero, - releases all BGP resources, - drops the TCP
	// connection, and - changes its state to Idle."
	return fsm.EventNotifMsgVerErr
}

// The geometry of a ROUTE-REFRESH body, from the two RFCs that define it.
const (
	// RFC 2918 Section 3: AFI (2) + Reserved (1) + SAFI (1).
	routeRefreshBodyLen = 4
	// RFC 2918 Section 3 puts the Reserved octet third, and RFC 7313 Section 3.2
	// redefines that same octet as the Message Subtype.
	routeRefreshSubtypeOffset = 2
)

// screenRouteRefresh decides whether a received ROUTE-REFRESH may reach any
// consumer. It is the one gate both call sites use: the read path before it
// delivers the message to onMessageReceived, and handleRouteRefresh. It reports
// ignore for a message ze MUST drop while keeping the session, and returns an
// error after validateRouteRefreshLength has sent the NOTIFICATION a bad length
// earns and closed the connection.
func (s *Session) screenRouteRefresh(body []byte) (bool, error) {
	state := s.fsm.State()
	// Preserve the existing ROUTE-REFRESH diagnostic's receiving states.
	//exhaustive:ignore
	switch state {
	case fsm.StateOpenSent, fsm.StateOpenConfirm:
		// RFC 6608 Section 4 diagnoses an unexpected ROUTE-REFRESH before
		// capability/family filtering can silently ignore it. RFC 2918 adds no
		// received-message event to the base FSM, so this local rejection uses
		// AutomaticStop to count the failed attempt and perform its teardown.
		s.notifyFSMMessageError(state, msgtype.TypeROUTEREFRESH)
		s.logFSMEvent(fsm.EventAutomaticStop)
		s.closeConn()
		return false, fmt.Errorf("%w: ROUTE-REFRESH received in %s", ErrInvalidState, state)
	}
	ignore, err := s.validateRouteRefreshLength(body)
	if err != nil {
		return false, err
	}
	if ignore {
		return true, nil
	}
	// RFC 7313 Section 5
	if s.routeRefreshSubtypeUnknown(body) {
		return true, nil
	}
	// RFC 2918 Section 4
	return s.routeRefreshFamilyUnadvertised(body), nil
}

// routeRefreshSubtypeUnknown reports whether a well-formed ROUTE-REFRESH carries
// a Message Subtype RFC 7313 does not assign, from a peer that sent capability
// 70. It logs the error RFC 7313 Section 5 asks for before it answers true.
//
// A peer that did not send capability 70 is still speaking RFC 2918, where the
// third octet is Reserved and "ignored by the receiver", so its value never
// decides anything and the answer is false. A body of another length never
// reaches here: validateRouteRefreshLength refuses or ignores it first.
func (s *Session) routeRefreshSubtypeUnknown(body []byte) bool {
	// RFC 7313 Section 5: "The error handling specified in this section is
	// applicable only when a BGP speaker has received the 'Enhanced Route
	// Refresh Capability' from a peer."
	if s.negotiated == nil {
		return false
	}
	if !s.negotiated.PeerAdvertised(capability.CodeEnhancedRouteRefresh) {
		return false
	}
	subtype := message.RouteRefreshSubtype(body[routeRefreshSubtypeOffset])
	switch subtype {
	case message.RouteRefreshNormal, message.RouteRefreshBoRR, message.RouteRefreshEoRR:
		return false
	default:
		// Peer-supplied subtype octets form an open set.
		// RFC 7313 Section 5: "When the BGP speaker receives a ROUTE-REFRESH
		// message with a 'Message Subtype' field other than 0, 1, or 2, it MUST
		// ignore the received ROUTE-REFRESH message. It SHOULD log an error for
		// further analysis."
		s.recordReceivedDisposition(malformedRefreshSubtype)
		sessionLogger().Error("ignoring route-refresh with unknown subtype",
			"code", codeDoctorBGPMalformedFromPeer, "fix", peerShowFix(s.settings.Address.String()),
			"peer", s.settings.Address,
			"subtype", uint8(subtype),
			"body-octets", len(body),
		)
		return true
	}
}

// routeRefreshFamilyUnadvertised reports whether a ROUTE-REFRESH names an
// <AFI, SAFI> outside the families this session negotiated, a set that excludes
// every family this speaker did not advertise in its OPEN.
//
// Before negotiation it answers false: handleRouteRefresh ignores such a message
// on its own, with its own log line. A body shorter than routeRefreshBodyLen
// never reaches here, because validateRouteRefreshLength refuses or ignores it.
func (s *Session) routeRefreshFamilyUnadvertised(body []byte) bool {
	if s.negotiated == nil {
		return false
	}
	if len(body) < routeRefreshBodyLen {
		return false
	}
	afi := capability.AFI(binary.BigEndian.Uint16(body[0:2]))
	safi := capability.SAFI(body[3])
	// RFC 2918 Section 4: "If a BGP speaker receives from its peer a ROUTE-REFRESH
	// message with the <AFI, SAFI> that the speaker didn't advertise to the peer
	// at the session establishment time via capability advertisement, the
	// speaker shall ignore such a message."
	if s.negotiated.SupportsFamily(capability.Family{AFI: afi, SAFI: safi}) {
		return false
	}
	sessionLogger().Debug("ignoring route-refresh for non-negotiated family",
		"peer", s.settings.Address, "afi", afi, "safi", safi)
	return true
}

// validateRouteRefreshLength decides what the receive path owes a ROUTE-REFRESH
// whose body is not the routeRefreshBodyLen octets RFC 2918 Section 3 defines.
//
// It reports ignore when RFC 7313 obliges ze to drop the message and keep the
// session. It returns an error after it has sent the NOTIFICATION the governing
// RFC names and closed the connection. A body of the defined length is not this
// function's business: it returns (false, nil) and the caller carries on.
//
// Which rule applies depends on the Message Subtype, and that subtype is an octet
// INSIDE the very body whose length is wrong. Two guards resolve the ordering.
// The capability is read first, from the peer's OPEN rather than from this
// message, because it decides whether the third octet is a subtype at all. The
// octet is read second, and only once the body is known to be long enough to hold
// it, so no branch here indexes past the end. A body of 0, 1 or 2 octets carries
// no Message Subtype field at all, RFC 7313's subtype-scoped rules therefore
// cannot reach it, and RFC 4271 Section 6.1 answers instead.
func (s *Session) validateRouteRefreshLength(body []byte) (bool, error) {
	if len(body) == routeRefreshBodyLen {
		return false, nil
	}

	// RFC 7313 Section 5: "The error handling specified in this section is
	// applicable only when a BGP speaker has received the 'Enhanced Route Refresh
	// Capability' from a peer." The test is what the PEER advertised, which is what
	// that sentence names, and a message that arrives before the peer's OPEN was
	// processed was preceded by no capability at all. RFC 2918 defines no error
	// handling of its own for a malformed ROUTE-REFRESH (Sections 3 and 4), so RFC
	// 4271 Section 6.1 governs such a peer.
	peerSentEnhanced := s.negotiated != nil &&
		s.negotiated.PeerAdvertised(capability.CodeEnhancedRouteRefresh)
	if !peerSentEnhanced {
		return false, s.refuseRouteRefreshBadLength(body)
	}

	if len(body) <= routeRefreshSubtypeOffset {
		return false, s.refuseRouteRefreshBadLength(body)
	}

	switch message.RouteRefreshSubtype(body[routeRefreshSubtypeOffset]) {
	case message.RouteRefreshBoRR, message.RouteRefreshEoRR:
		// RFC 7313 Section 5: "If the length, excluding the fixed-size message
		// header, of the received ROUTE-REFRESH message with Message Subtype 1 and 2
		// is not 4, then the BGP speaker MUST send a NOTIFICATION message with the
		// Error Code of 'ROUTE-REFRESH Message Error' and the subcode of 'Invalid
		// Message Length'."
		return false, s.refuseRouteRefreshInvalidLength(body)
	case message.RouteRefreshNormal:
		// The MUST above names Message Subtype 1 and 2. Subtype 0 is the RFC 2918
		// request, which RFC 7313 left where it found it, so RFC 4271 Section 6.1
		// answers for a malformed one even here.
		return false, s.refuseRouteRefreshBadLength(body)
	default:
		// Peer-supplied subtype octets form an open set.
		// RFC 7313 Section 5: "When the BGP speaker receives a ROUTE-REFRESH message
		// with a 'Message Subtype' field other than 0, 1, or 2, it MUST ignore the
		// received ROUTE-REFRESH message. It SHOULD log an error for further
		// analysis." That MUST carries no length condition, so it outranks a length
		// rule scoped to Subtype 1 and 2: an unknown subtype earns no NOTIFICATION,
		// whatever its body measures.
		s.recordReceivedDisposition(malformedRefreshSubtype)
		sessionLogger().Error("ignoring route-refresh with unknown subtype",
			"code", codeDoctorBGPMalformedFromPeer, "fix", peerShowFix(s.settings.Address.String()),
			"peer", s.settings.Address,
			"subtype", body[routeRefreshSubtypeOffset],
			"body-octets", len(body),
		)
		return true, nil
	}
}

// refuseRouteRefreshBadLength answers a malformed ROUTE-REFRESH under RFC 4271,
// which governs every one RFC 7313 Section 5 does not reach.
func (s *Session) refuseRouteRefreshBadLength(body []byte) error {
	// RFC 4271 Section 6.1: "All errors detected while processing the Message
	// Header MUST be indicated by sending the NOTIFICATION message with the Error
	// Code Message Header Error."
	// RFC 4271 Section 6.1: "then the Error Subcode MUST be set to Bad Message
	// Length. The Data field MUST contain the erroneous Length field."
	return s.refuseRouteRefresh(message.NotifyMessageHeader, message.NotifyHeaderBadLength,
		routeRefreshLengthFieldData(body), len(body))
}

// refuseRouteRefreshInvalidLength answers a malformed BoRR or EoRR with the error
// code RFC 7313 Section 5 invented for it.
func (s *Session) refuseRouteRefreshInvalidLength(body []byte) error {
	// RFC 7313 Section 5: "The Data field of the NOTIFICATION message MUST contain
	// the complete ROUTE-REFRESH message."
	return s.refuseRouteRefresh(message.NotifyRouteRefresh, message.NotifyRouteRefreshInvalidLength,
		routeRefreshNotificationData(body), len(body))
}

// refuseRouteRefresh sends one NOTIFICATION, closes the connection, and returns
// the error the read path reports. The caller picks the code, the subcode and the
// Data field, because the RFC that governs the message picks them.
func (s *Session) refuseRouteRefresh(code message.NotifyErrorCode, subcode uint8, data []byte, bodyLen int) error {
	s.mu.RLock()
	conn := s.conn
	s.mu.RUnlock()

	s.logNotifyErr(conn, code, subcode, data)
	s.logFSMEvent(fsm.EventBGPHeaderErr)
	s.closeConn()
	return fmt.Errorf("%w: ROUTE-REFRESH invalid length %d", ErrInvalidMessage, bodyLen)
}

// routeRefreshLengthFieldData renders the two octets RFC 4271 Section 6.1 asks
// for: "The Data field MUST contain the erroneous Length field." That field
// counts the fixed-size header, so the body is measured together with it.
func routeRefreshLengthFieldData(body []byte) []byte {
	data := make([]byte, 2)
	binary.BigEndian.PutUint16(data, uint16(message.HeaderLen+len(body))) //nolint:gosec // received BGP message length is uint16-bounded.
	return data
}

func routeRefreshNotificationData(body []byte) []byte {
	data := make([]byte, message.HeaderLen+len(body))
	header := message.Header{Length: uint16(len(data)), Type: msgtype.TypeROUTEREFRESH} //nolint:gosec // received BGP message length is uint16-bounded.
	header.WriteTo(data, 0)
	copy(data[message.HeaderLen:], body)
	return data
}

// handleRouteRefresh processes a received ROUTE-REFRESH message.
// RFC 2918 Section 4 obliges the speaker to "ignore such a message" when the
// <AFI, SAFI> is one it did not advertise at session establishment, and
// screenRouteRefresh applies that rule before any consumer sees the message.
// RFC 7313 adds the Enhanced Route Refresh BoRR and EoRR markers.
func (s *Session) handleRouteRefresh(body []byte) error {
	ignore, err := s.screenRouteRefresh(body)
	if err != nil {
		return err
	}
	if ignore {
		return nil
	}
	if s.onRefreshRecv != nil {
		s.onRefreshRecv()
	}

	rr, err := message.UnpackRouteRefresh(body)
	if err != nil {
		return fmt.Errorf("unpack ROUTE-REFRESH: %w", err)
	}

	// Cannot process ROUTE-REFRESH before capabilities are negotiated.
	if s.negotiated == nil {
		sessionLogger().Debug("ignoring route-refresh before negotiation complete",
			"peer", s.settings.Address)
		return nil
	}

	// RFC 2918 Section 2: the capability "conveys to the peer that the speaker is
	// capable of receiving and properly handling the ROUTE-REFRESH message", so
	// what ze advertised decides. The peer's own advertisement says what the peer
	// can receive (RFC 2918 Section 4), and does not limit what it may ask for.
	if !s.negotiated.LocalAdvertised(capability.CodeRouteRefresh) {
		sessionLogger().Debug("ignoring route-refresh: ze did not advertise the route refresh capability",
			"peer", s.settings.Address)
		return nil
	}

	// RFC 2918 Section 3 calls the third octet "Reserved (8 bit) field", and
	// ends the sentence "ignored by the receiver".
	//
	// RFC 7313 Section 3.2 redefines that octet as the Message Subtype. RFC 7313
	// Section 5 then scopes every rule that reads it: "The error handling
	// specified in this section is applicable only when a BGP speaker has
	// received the 'Enhanced Route Refresh Capability' from a peer." Section 4
	// scopes the operation half the same way. A peer that did not send
	// capability 70 is still speaking RFC 2918, so every well-formed message is
	// a normal ROUTE-REFRESH; from a peer that sent it, only subtype 0 is a
	// normal request (subtypes 1 and 2 are BoRR and EoRR). That answer is taken
	// once, before this handler runs: processValidatedMessage hands it the body
	// normalizeReceivedRouteRefresh made, whose third octet is 0 for a peer that
	// did not send the capability, so this handler tests no capability itself.
	if rr.Subtype != message.RouteRefreshNormal {
		return nil
	}

	// C-14: for a peer whose compiled bus filter sets `rib from disable`,
	// bgp-rib sends nothing, so the reactor answers a normal ROUTE-REFRESH
	// itself (configured routes + standing direct routes, bracketed with
	// BoRR/EoRR when Enhanced Route Refresh was negotiated). Subscribed
	// scripts still received the refresh event via deliverReceivedMessage.
	// RFC 2918 Section 4.
	if p := s.drainPeer(); p != nil && p.reactor != nil {
		if p.reactor.DeliveryGraph().PeerRIBFromDisabledAddrInInstance(p.networkInstance(), p.addrString) {
			fam := family.Family{AFI: rr.AFI, SAFI: rr.SAFI}
			_, _, resendErr := p.reactor.ResendDirectAndConfiguredForPeer(context.Background(), p, s, fam)
			// RFC 7313 Section 4: "For a BGP speaker that supports the BGP Graceful Restart, it MUST NOT send a BoRR for an <AFI, SAFI> to a neighbor before it sends the EoR for the <AFI, SAFI> to the neighbor."
			// The refresh is kept and reported, and the peer's worker answers it.
			if errors.Is(resendErr, errBoRRBeforeEOR) {
				return nil
			}
			if resendErr != nil {
				sessionLogger().Warn("route-refresh answer for rib-from-disable peer failed",
					"code", codeDoctorBGPRouteNotSent, "peer", s.settings.Address, "family", fam, "error", refreshAnswerError(p, fam, resendErr))
			}
		}
	}
	return nil
}

// shouldIgnoreFamily checks if UPDATE validation should be lenient for a family.
// Returns true if the family was configured with "ignore" mode.
func (s *Session) shouldIgnoreFamily(fam capability.Family) bool {
	for _, f := range s.settings.IgnoreFamilies {
		if f.AFI == fam.AFI && f.SAFI == fam.SAFI {
			return true
		}
	}
	return false
}
