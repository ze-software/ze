// Design: docs/architecture/l2tp/subscriber-session-model.md -- ends a transport starts: Disconnect-Request and RADIUS timers
// Related: subscriber_accounting.go -- recordEndCause, the cause onSessionDown publishes
// Related: subsystem.go -- onSessionUp arms the timers, withdrawSubscriber stops them
// Related: server.go -- handleSessionDown sends the PADT once PPP stopped

package pppoe

import (
	"context"
	"errors"

	"github.com/ze-software/ze/internal/component/l2tp"
	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
)

// errDisconnectSessionGone answers a Disconnect-Request for a registry entry
// whose PPPoE admission this subsystem no longer holds, or is already ending.
var errDisconnectSessionGone = errors.New("pppoe: the session is no longer admitted on its access interface")

// errDisconnectNotStarted answers a Disconnect-Request whose admission holds no
// PPP attempt this subsystem can stop.
var errDisconnectNotStarted = errors.New("pppoe: the session holds no PPP attempt to stop")

// disconnectSubscriber is the PPPoE DisconnectHandler, registered under
// subscriber.AccessPPPoE while the subsystem runs. It ends the admission sess
// names with cause, by the route every end the subsystem starts takes
// (endAdmission): PPP stops, onSessionDown publishes the session-down with
// cause, and handleSessionDown sends the PADT and closes the admission. It
// answers nil once the admission is closed, and an error when the session is
// not admitted, or when ctx ends first.
//
// RFC 2516 Section 5.5: "This packet may be sent anytime after a session is
// established to indicate that a PPPoE session has been terminated."
func (s *Subsystem) disconnectSubscriber(ctx context.Context, sess *subscriber.Session, cause l2tpevents.TerminateCause, reason string) error {
	server, session, found := s.admittedSubscriber(sess)
	if !found {
		return errDisconnectSessionGone
	}
	s.logger.Info("pppoe: ending session", "subscriber-id", sess.ID, "pppoe-session", sess.PPPoESID,
		"interface", sess.AccessInterface, "reason", reason, "cause", cause)
	if !s.endAdmission(server, session, cause) {
		return errDisconnectNotStarted
	}
	return s.waitAdmission(ctx, server, session)
}

// admittedSubscriber answers the live admission of the registry entry sess:
// the session ID it was admitted under on its access interface, holding the
// same subscriber ID and not already ending.
func (s *Subsystem) admittedSubscriber(sess *subscriber.Session) (*InterfaceServer, *Session, bool) {
	s.mu.Lock()
	server := s.servers[sess.AccessIfIndex]
	s.mu.Unlock()
	if server == nil {
		return nil, nil, false
	}
	st := server.sessions
	st.mu.Lock()
	defer st.mu.Unlock()
	session := st.sessions[sess.PPPoESID]
	if session == nil {
		return nil, nil, false
	}
	if session.SubscriberID != sess.ID {
		return nil, nil, false
	}
	if session.State == StateTeardown {
		return nil, nil, false
	}
	return server, session, true
}

// endAdmission ends session's PPP with cause recorded first: PPP names every
// stop it is asked for NAS Request, and onSessionDown publishes the recorded
// cause in its place (R-15). It answers false when the admission holds no PPP
// attempt to stop.
func (s *Subsystem) endAdmission(server *InterfaceServer, session *Session, cause l2tpevents.TerminateCause) bool {
	server.sessions.recordEndCause(session, cause)
	owner := server.sessions.admissionControl(session)
	return owner.attempt.Cancel()
}

// armRADIUSTimers arms the RADIUS timers of session's first activation, once:
// a session that already holds them keeps them, so Session-Timeout counts from
// the first activation. id is the canonical subscriber ID the Access-Accept
// metadata is stored under, and pppIface the pppN whose receive counter the
// Idle-Timeout timer reads through readRX (onSessionUp passes
// l2tp.ReadIfaceRXBytes). The timers take the table's lock, which
// stopRADIUSTimers and completeAdmissionClose hold as they stop them.
func (s *Subsystem) armRADIUSTimers(server *InterfaceServer, session *Session, id, pppIface string,
	readRX func(iface string) (uint64, error),
) {
	st := server.sessions
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.sessions[session.SID] != session {
		return
	}
	if session.radiusTimers.Armed() {
		return
	}
	logger := s.logger.With("subscriber-id", id, "pppoe-session", session.SID, "access-interface", session.IfName)
	session.radiusTimers = l2tp.StartSubscriberTimeouts(id, pppIface, readRX, &st.mu, logger, func(timer context.Context, cause l2tpevents.TerminateCause) bool {
		if !st.holdsRADIUSTimer(session, timer) {
			return false
		}
		return s.endAdmission(server, session, cause)
	})
}

// holdsRADIUSTimer reports whether expected is still admitted, not ending, and
// holds timer, so a timer stopped before it fired ends nothing. Safe for
// concurrent use.
func (st *SessionTable) holdsRADIUSTimer(expected *Session, timer context.Context) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.sessions[expected.SID] != expected {
		return false
	}
	if expected.State == StateTeardown {
		return false
	}
	return expected.radiusTimers.Holds(timer)
}

// stopRADIUSTimers stops expected's RADIUS timers: its subscriber session was
// withdrawn, and the next activation arms its own. Safe for concurrent use.
func (st *SessionTable) stopRADIUSTimers(expected *Session) {
	st.mu.Lock()
	defer st.mu.Unlock()
	expected.radiusTimers.Stop()
}
