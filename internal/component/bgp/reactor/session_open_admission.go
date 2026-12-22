// Design: docs/architecture/behavior/peer-lifecycle.md -- validated OPEN ownership.
// Related: session_handlers.go -- the only semantic OPEN constructor.
// Related: session_filter_wait.go -- the wait for a filter's data before the answer
// RFC 4271 Sections 6.2 and 8.2.2 -- collision arbitration requires a valid OPEN.
package reactor

import (
	"errors"
	"net"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/bgp/capability"
)

// openAdmission owns a validated remote OPEN and its negotiated result. The
// Session retains that admitted OPEN for reload probes. Its owner MUST advance
// it once, or retire its Session; construction makes no wire transition and
// begins no selected Peer resource generation.
type openAdmission struct {
	session    *Session
	proposal   *preparedOpen
	conn       net.Conn
	open       *message.Open
	negotiated *capability.Negotiated
	localCaps  []capability.Capability
	// waited says advance waited for a filter's data. Only advance uses it.
	waited bool
}

// advance publishes the negotiation and answers the OPEN. It first waits, with no
// lock held, while an import filter lacks its data (session_filter_wait.go), so
// a held session answers with OPEN and KEEPALIVE only once it has them.
//
// RFC 4271 Section 8.2.2, Connect: "If an OPEN message is received while the
// DelayOpenTimer is running (Event 20), the local system:" includes "stops and
// clears the DelayOpenTimer (sets the value to zero), - sends an OPEN message,
// - sends a KEEPALIVE message,". Active asks for the same. Ze delivers the event
// when the wait ends, and its checks of Section 6.2 ran before the wait.
func (a *openAdmission) advance() error {
	if err := a.awaitFilterHold(); err != nil {
		return err
	}
	err := a.answer()
	if !errors.Is(err, ErrNotConnected) {
		return err
	}
	if a.waited {
		// The wait ended with the session, just before answer looked.
		return a.session.awaitEnd()
	}
	// Or it ended before advance, during the handoff to the run loop.
	return a.session.notConnected()
}

// answer is the part of advance that follows the wait.
func (a *openAdmission) answer() error {
	s := a.session
	s.openMu.Lock()
	defer s.unlockOpen()
	// RFC 4271 Section 8.2.2, Event10: negotiation cannot reset an expired wait.
	if s.rejectExpiredHold() {
		return ErrHoldTimerExpired
	}
	if s.tearingDown.Load() {
		return ErrNotConnected
	}
	if s.socketClosedIs(a.conn) {
		return ErrNotConnected
	}
	if s.Conn() != a.conn {
		return ErrNotConnected
	}
	if err := s.finishFilterHoldLocked(); err != nil {
		return err
	}
	s.publishNegotiation(a.proposal, a.open, a.localCaps, a.negotiated)
	s.applyBFDStrictNegotiation()
	return s.advanceAfterOpen(a.conn)
}

// negotiationEpoch separates a private connection's negotiated wire inputs
// from the selected Peer epoch. Every constructor chooses a sealed variant.
type negotiationEpoch interface {
	begin(*Session, bool)
	negotiationEpoch()
}

type localNegotiationEpoch struct{}
type selectedNegotiationEpoch struct{}

func (localNegotiationEpoch) negotiationEpoch()            {}
func (selectedNegotiationEpoch) negotiationEpoch()         {}
func (*privateNegotiationEpoch) negotiationEpoch()         {}
func (localNegotiationEpoch) begin(s *Session, gr bool)    { s.heldTypedNLRI().beginSession(gr) }
func (selectedNegotiationEpoch) begin(s *Session, gr bool) { s.heldTypedNLRI().beginSession(gr) }
func (*privateNegotiationEpoch) begin(*Session, bool)      {}

// selectNegotiationEpoch MUST run after joining the private reader, under
// openMu, after incumbent cleanup. The transition begins the selected hold
// once if private negotiation already completed; otherwise publication does.
// The retained OPEN is checked as selected before resources begin. A failed
// callback or an elapsed original deadline MUST prevent adoption.
func (s *Session) selectNegotiationEpoch() error {
	privateEpoch, private := s.negotiationEpoch.(*privateNegotiationEpoch)
	// refuse-by-default: guards adoptIncoming -- local and already-selected epochs have no private OPEN to publish.
	if !private {
		return nil
	}
	if !s.pluginCapabilitiesKept() {
		return s.refuseChangedOfferLocked()
	}
	s.mu.RLock()
	remote := s.peerOpen
	s.mu.RUnlock()
	s.negotiationEpoch = selectedNegotiationEpoch{}
	if remote != nil {
		if err := s.runOpenValidator(remote); err != nil {
			return err
		}
	}
	if err := s.selectedOpenReady(); err != nil {
		return err
	}
	for _, event := range privateEpoch.selectMessages() {
		if err := event.publish(s); err != nil {
			return err
		}
		// Decoded delivery may block too. Recheck the original budget and
		// connection before publishing another observation or peer-up.
		if err := s.selectedOpenReady(); err != nil {
			return err
		}
	}
	if neg := s.Negotiated(); neg != nil {
		s.negotiationEpoch.begin(s, neg.GracefulRestart != nil)
	}
	return nil
}

// selectedOpenReady preserves the original admission budget across a blocking
// validator or decoded OPEN observer. The caller MUST hold openMu.
func (s *Session) selectedOpenReady() error {
	if s.rejectExpiredHold() {
		return ErrHoldTimerExpired
	}
	if s.tearingDown.Load() {
		return s.notConnectedLocked()
	}
	if s.State() == fsm.StateIdle {
		return s.notConnectedLocked()
	}
	if s.Conn() == nil {
		return s.notConnectedLocked()
	}
	if !s.pluginCapabilitiesKept() {
		return s.refuseChangedOfferLocked()
	}
	return nil
}
