// Design: docs/architecture/l2tp/subscriber-session-model.md -- PPPoE accounting on subscriber events
// Related: subsystem.go -- onSessionIPAssigned captures the receipt, onSessionDown publishes the cause
// Related: server.go -- handlePADT records User Request before it stops PPP

package pppoe

import (
	"context"
	"errors"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
)

// errCounterSessionGone answers a counter-source bind for a session this
// subsystem no longer admits under that ID.
var errCounterSessionGone = errors.New("pppoe: the session is no longer admitted on its access interface")

// errCounterNetworkMismatch answers a bind for a network lifetime the session
// did not open, or before its first assignment retained a receipt.
var errCounterNetworkMismatch = errors.New("pppoe: the session holds no counter receipt for that network lifetime")

// recordEndCause records why the subsystem itself is ending expected's
// session, before it stops PPP. The first recorded cause wins: a later stop of
// the same admission does not rename an end already under way. A row the
// table no longer holds records nothing. Safe for concurrent use.
func (st *SessionTable) recordEndCause(expected *Session, cause l2tpevents.TerminateCause) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if expected == nil {
		return
	}
	if st.sessions[expected.SID] != expected {
		return
	}
	if expected.endCause != l2tpevents.TerminateCauseUnspecified {
		return
	}
	expected.endCause = cause
}

// endCauseOf answers the cause recordEndCause stored for expected, and false
// when the subsystem started no end of its own for it. Safe for concurrent use.
func (st *SessionTable) endCauseOf(expected *Session) (l2tpevents.TerminateCause, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	cause := expected.endCause
	return cause, cause != l2tpevents.TerminateCauseUnspecified
}

// heldCounterNetwork reports whether expected already retains the receipt of
// network, so a second family's assignment, or an established session's
// renegotiated one, on the same lifetime captures nothing again.
func (st *SessionTable) heldCounterNetwork(expected *Session, network l2tpevents.NetworkLifetime) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	return expected.counterReceipt.IsValid() && expected.counterNetwork == network
}

// retainCounterReceipt keeps receipt as the measurement of network, the
// lifetime expected's first assignment opened. It MUST be called before that
// assignment is published, so the accountant binding it finds the receipt.
// Safe for concurrent use.
func (st *SessionTable) retainCounterReceipt(expected *Session, network l2tpevents.NetworkLifetime, receipt ppp.NetworkCounterReceipt) {
	st.mu.Lock()
	defer st.mu.Unlock()
	expected.counterNetwork = network
	expected.counterReceipt = receipt
}

// counterCaptureFor binds the capture of the session admitted under sid and
// subscriber ID id for network. Safe for concurrent use.
func (st *SessionTable) counterCaptureFor(sid uint16, id string, network l2tpevents.NetworkLifetime) (subscriber.CounterCapture, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	session := st.sessions[sid]
	if session == nil {
		return nil, errCounterSessionGone
	}
	if session.SubscriberID != id {
		return nil, errCounterSessionGone
	}
	if !session.counterReceipt.IsValid() {
		return nil, errCounterNetworkMismatch
	}
	if session.counterNetwork != network {
		return nil, errCounterNetworkMismatch
	}
	return pppoeCounterCapture{control: session.Control, receipt: session.counterReceipt}, nil
}

// pppoeCounterCapture measures one network lifetime of one PPPoE session: the
// live reading through the session's PPP control, which answers an error once
// the session is gone, and the terminal sample through the receipt captured at
// the network's first assignment, which stays readable after it. It owns no
// resource. Safe for concurrent use.
type pppoeCounterCapture struct {
	control ppp.SessionControl
	receipt ppp.NetworkCounterReceipt
}

var _ subscriber.CounterCapture = pppoeCounterCapture{}

// Counters answers the PPP driver's live reading of the session's unit.
func (capture pppoeCounterCapture) Counters() (ppp.SessionCounters, error) {
	return capture.control.Counters()
}

// TerminalCounters awaits the sample PPP took when the network ended. The
// caller MUST bound ctx and MUST NOT await it on a publication callback.
func (capture pppoeCounterCapture) TerminalCounters(ctx context.Context) (l2tpevents.TrafficSample, error) {
	return capture.receipt.TerminalCounters(ctx)
}

// counterCapture is the PPPoE counter source registered under
// subscriber.AccessPPPoE while the subsystem runs. It binds sess's capture
// for network through the access interface the session was admitted on.
func (s *Subsystem) counterCapture(sess *subscriber.Session, network l2tpevents.NetworkLifetime) (subscriber.CounterCapture, error) {
	s.mu.Lock()
	server := s.servers[sess.AccessIfIndex]
	s.mu.Unlock()
	if server == nil {
		return nil, errCounterSessionGone
	}
	return server.sessions.counterCaptureFor(sess.PPPoESID, sess.ID, network)
}
