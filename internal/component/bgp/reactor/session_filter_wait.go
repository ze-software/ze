// Design: docs/architecture/behavior/peer-lifecycle.md -- the wait for an import filter's data
// Related: peer_readiness.go -- holdsForFilterData and awaitSessionFilterData, which ask the plugins
// Related: session_delay_open.go -- the DelayOpen states a held connection stays in
// Related: session_open_admission.go -- advance, which waits before it answers an OPEN
// RFC 4271 Sections 8.1.2 and 8.2.2 -- see standards/rfc/short/rfc4271.md.
package reactor

import (
	"context"
	"fmt"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/taskguard"
)

const (
	// filterHoldMax bounds the wait once the peer's OPEN arrived.
	filterHoldMax = 30 * time.Second
	// filterHoldMargin is how much longer than the wait the DelayOpen timer
	// runs, so Event 12 cannot send the OPEN of a connection that still waits.
	// The plugins are asked in turn while it runs, for validate-open and for
	// peer-ready, and each has 5 seconds per question: the margin covers 60
	// plugins that all answer both questions as late as they may.
	filterHoldMargin = 10 * time.Minute
)

// filterHold keeps a connected session from sending its OPEN while an import
// filter lacks the data to judge the peer's routes. The session stays in
// Connect or Active with the DelayOpen timer running, so the collision and
// strict-BFD code sees an ordinary held connection. Every field but stop and
// done, which never change, is guarded by Session.openMu.
type filterHold struct {
	since time.Time
	// timer ends the wait. It is never the DelayOpen timer, whose expiry sends
	// an OPEN.
	timer       clock.Timer
	openArrived bool
	over        bool
	// stop ends watchFilterHold, and done is closed when it returned.
	stop context.CancelFunc
	done chan struct{}
}

// filterHoldBound is how long Ze keeps a peer waiting after its OPEN: half the
// hold time that OPEN offers, because the peer hears nothing meanwhile, and
// never more than filterHoldMax. A peer that offers no hold time gets
// filterHoldMax.
func filterHoldBound(open *message.Open) time.Duration {
	if open.HoldTime == 0 {
		return filterHoldMax
	}
	return min(time.Duration(open.HoldTime)*time.Second/2, filterHoldMax)
}

// openWaitTime is how long Ze waits for the peer's OPEN.
func openWaitTime() time.Duration {
	return env.GetDuration("ze.bgp.openwait", 120*time.Second)
}

// filterHoldActiveLocked reports whether the session still holds its OPEN for a
// filter's data. The caller MUST hold openMu.
func (s *Session) filterHoldActiveLocked() bool {
	return s.filterHold != nil && !s.filterHold.over
}

// confirmConnectionLocked delivers the TCP-connected event. With hold set, the
// event arms the DelayOpen timer for the whole first bound of the wait, whatever
// delay the peer is configured with. The caller MUST hold openMu.
func (s *Session) confirmConnectionLocked(hold bool) error {
	if hold {
		s.timers.SetDelayOpenTime(openWaitTime() + filterHoldMargin)
		defer s.timers.SetDelayOpenTime(s.settings.DelayOpen)
	}
	return s.fsm.Event(fsm.EventTCPConnectionConfirmed)
}

// armDelayOpenLocked runs the DelayOpen timer again, for d. The caller MUST hold
// openMu.
func (s *Session) armDelayOpenLocked(d time.Duration) {
	s.timers.SetDelayOpenTime(d)
	s.timers.StartDelayOpenTimer()
	s.timers.SetDelayOpenTime(s.settings.DelayOpen)
}

// beginFilterHoldLocked starts the wait on a connection whose DelayOpen timer
// already runs. stopSessionTimers joins the goroutine it starts. The caller MUST
// hold openMu.
func (s *Session) beginFilterHoldLocked() {
	ctx, stop := context.WithCancel(s.sessionCtx)
	h := &filterHold{since: s.clock.Now(), stop: stop, done: make(chan struct{})}
	h.timer = s.clock.AfterFunc(openWaitTime(), func() { s.filterHoldExpired(h, false) })
	s.filterHold = h
	go s.watchFilterHold(ctx, h)
}

// watchFilterHold waits for the filters of a held connection until the peer's
// OPEN arrives. One runs per held connection, and ctx ends it: h.stop, or the
// end of the session.
func (s *Session) watchFilterHold(ctx context.Context, h *filterHold) {
	defer close(h.done)
	defer bgpPanics().cancel.Contain(s.describeCancel, func(*taskguard.Panic) { s.closeConn() })
	if !s.filterAwait(ctx, 0) {
		return
	}
	if s.releaseFilterHold(h) {
		s.delayOpenExpired()
	}
}

// endFilterHoldLocked ends the wait, if one runs. It does not join
// watchFilterHold, which may want openMu. The caller MUST hold openMu.
func (s *Session) endFilterHoldLocked() {
	if !s.filterHoldActiveLocked() {
		return
	}
	s.filterHold.over = true
	s.filterHold.timer.Stop()
	s.filterHold.stop()
}

// joinFilterHold stops watchFilterHold and waits until it returned. The caller
// MUST NOT hold openMu or Peer.mu.
func (s *Session) joinFilterHold() {
	s.openMu.Lock()
	h := s.filterHold
	s.unlockOpen()
	if h != nil {
		h.stop()
		<-h.done
	}
}

// releaseFilterHold ends h once the filters have their data, when the peer has
// not sent its OPEN yet, and reports whether Ze's OPEN is due now. It is due
// later when the configured delay-open has not passed since the connection was
// made: the DelayOpen timer then runs for what is left. Event 12 sends the OPEN
// either way, as it does without a wait. A commit can have come after the answer:
// the last question before Established is about the new configuration.
func (s *Session) releaseFilterHold(h *filterHold) (due bool) {
	s.openMu.Lock()
	defer s.unlockOpen()
	if h.over {
		return false
	}
	if h.openArrived {
		// advance answers the peer's OPEN, and asks again with its AS number.
		return false
	}
	if s.tearingDown.Load() {
		return false
	}
	if !s.holdsOpen() {
		return false
	}
	if s.pluginOfferChangedLocked() {
		return false
	}
	s.endFilterHoldLocked()
	left := s.settings.DelayOpen - s.clock.Now().Sub(h.since)
	if left <= 0 {
		return true
	}
	s.armDelayOpenLocked(left)
	return false
}

// filterHoldOpenArrivedLocked moves the wait to its second bound when the peer's
// OPEN arrives. The DelayOpen timer is armed again before any plugin is asked
// about that OPEN. The caller MUST hold openMu.
func (s *Session) filterHoldOpenArrivedLocked() {
	if !s.filterHoldActiveLocked() {
		return
	}
	s.filterHold.openArrived = true
	s.filterHold.timer.Stop()
	s.armDelayOpenLocked(filterHoldMax + filterHoldMargin)
}

// boundFilterHoldLocked starts the second bound, once the peer's OPEN passed
// every check. It starts here and not in advance, because a connection that won
// a collision waits for the run loop first. The caller MUST hold openMu.
func (s *Session) boundFilterHoldLocked(open *message.Open) {
	if !s.filterHoldActiveLocked() {
		return
	}
	h := s.filterHold
	h.timer = s.clock.AfterFunc(filterHoldBound(open), func() { s.filterHoldExpired(h, true) })
}

// filterHoldExpired closes a connection that waited its whole bound. afterOpen
// names the bound the timer was started for, because the callback of the first
// can still wait for openMu when the peer's OPEN stops it.
//
// RFC 4271 Section 8.1.2, Event 8: "Local system automatically stops the BGP
// connection."
func (s *Session) filterHoldExpired(h *filterHold, afterOpen bool) {
	s.openMu.Lock()
	defer s.unlockOpen()
	if h.over {
		return
	}
	if h.openArrived != afterOpen {
		return
	}
	if s.tearingDown.Load() {
		return
	}
	if s.Conn() == nil {
		return
	}
	sessionLogger().Info("connection closed: an import filter still has no data for this peer",
		"peer", s.settings.Address, "open-received", afterOpen)
	s.closeSilentlyLocked()
}

// closeSilentlyLocked ends a held connection with no NOTIFICATION. The caller
// MUST hold openMu.
//
// RFC 4271 Section 8.2.2, Connect: "In response to any other events (Events 8,
// 10-11, 13, 19, 23, 25-28), the local system: - if the ConnectRetryTimer is
// running, stops and resets the ConnectRetryTimer (sets to zero), - if the
// DelayOpenTimer is running, stops and resets the DelayOpenTimer (sets to zero),
// - releases all BGP resources, - drops the TCP connection, - increments the
// ConnectRetryCounter by 1".
// RFC 4271 Section 8.2.2, Active: "In response to any other event (Events 8,
// 10-11, 13, 19, 23, 25-28), the local system: - sets the ConnectRetryTimer to
// zero, - releases all BGP resources, - drops the TCP connection, - increments
// the ConnectRetryCounter by one". Neither list sends a NOTIFICATION.
func (s *Session) closeSilentlyLocked() {
	s.endFilterHoldLocked()
	// teardownSession always answers nil.
	_ = s.teardownSession(nil, fsm.EventAutomaticStop)
}

// pluginOfferChangedLocked reports whether a plugin changed the capabilities it
// offers since the held OPEN was prepared, and closes the connection when one
// did: the next connection prepares an OPEN with the new offer. No NOTIFICATION
// goes out, because the peer did nothing wrong. The caller MUST hold openMu.
func (s *Session) pluginOfferChangedLocked() bool {
	if s.pluginCapabilitiesKept() {
		return false
	}
	s.closeForChangedOfferLocked()
	return true
}

func (s *Session) closeForChangedOfferLocked() {
	sessionLogger().Info("connection closed: a plugin changed its capabilities while the peer waited",
		"peer", s.settings.Address)
	s.closeSilentlyLocked()
}

// closeHeldForChangedOffer is closeForChangedOfferLocked for a session that
// waits for a filter's data, and reports whether it did. Any other session is
// left alone. The caller MUST hold neither openMu nor Peer.mu.
func (s *Session) closeHeldForChangedOffer() bool {
	s.openMu.Lock()
	defer s.unlockOpen()
	if !s.filterHoldActiveLocked() {
		return false
	}
	s.closeForChangedOfferLocked()
	return true
}

// refuseChangedOfferLocked ends a connection the peer opened whose plugin offer
// changed before it was selected, and answers why. A connection that waits for a
// filter's data closes with no message and owes no backoff. Any other gets the
// NOTIFICATION of refuseStalePluginOffer. The caller MUST hold openMu.
func (s *Session) refuseChangedOfferLocked() error {
	if s.filterHoldActiveLocked() {
		s.closeForChangedOfferLocked()
		return s.endReason()
	}
	s.refuseStalePluginOffer()
	return ErrNotConnected
}

// finishFilterHoldLocked ends the wait after the filters have their data, so
// that the caller answers the peer's OPEN as Event 20. An error means that the
// connection was closed instead. The caller MUST hold openMu.
func (s *Session) finishFilterHoldLocked() error {
	if !s.filterHoldActiveLocked() {
		return nil
	}
	if s.pluginOfferChangedLocked() {
		return s.endReason()
	}
	s.endFilterHoldLocked()
	return nil
}

// notConnectedLocked answers why a retained connection is gone when the run loop
// takes it. A connection that waited for a filter's data, with its OPEN or with
// the peer's KEEPALIVE, ended for a reason that can owe no backoff, such as the
// end of its bound. Any other is just not connected. The caller MUST hold openMu.
func (s *Session) notConnectedLocked() error {
	if s.filterHold == nil && !s.filterKeepalive.Load() {
		return ErrNotConnected
	}
	return s.endReason()
}

// notConnected is notConnectedLocked for a caller that MUST NOT hold openMu.
func (s *Session) notConnected() error {
	s.openMu.Lock()
	defer s.unlockOpen()
	return s.notConnectedLocked()
}

// endReason answers why the session ended, ErrNotConnected when nothing said.
func (s *Session) endReason() error {
	if reason := s.closeReason.Load(); reason != nil {
		return *reason
	}
	return ErrNotConnected
}

// holdKeepaliveForFilterLocked holds the KEEPALIVE that would move the session
// to Established while an import filter that waits for data is asked the last
// question, and reports whether it did. resumeAfterRecheck or endUnfiltered acts
// on the answer. It blocks on nothing: a read loop and a BFD callback both enter
// here. The caller MUST hold openMu.
func (s *Session) holdKeepaliveForFilterLocked() bool {
	if s.filterMustAnswer == nil {
		return false
	}
	if s.filterAnswered {
		return false
	}
	if !s.filterMustAnswer() {
		return false
	}
	s.filterKeepalive.Store(true)
	s.bfdMayHoldReader.Store(true)
	// BFD can leave Up and come back meanwhile, so the release reads its Up time again.
	s.bfdHoldDownObserved.Store(false)
	sessionLogger().Debug("session waits in OpenConfirm for the last answer of its import filters",
		"peer", s.settings.Address)
	// After the flag, by which the worker finds this session.
	s.filterAsk()
	return true
}

// resumeAfterRecheck acts on the KEEPALIVE the session holds, after the filters
// answered ready. stands is asked under openMu. False means that the
// configuration changed since the question, so the caller MUST ask again. A BFD
// hold-down can still keep the session in OpenConfirm: its end leads to another
// question. The caller MUST hold no lock.
func (s *Session) resumeAfterRecheck(stands func() bool) bool {
	s.openMu.Lock()
	defer s.unlockOpen()
	if s.tearingDown.Load() {
		// The close of that teardown wakes the read loop. Released here, the loop
		// could read an UPDATE in OpenConfirm and send an FSM Error beside the Cease.
		return true
	}
	if s.fsm.State() != fsm.StateOpenConfirm {
		s.releaseFilterKeepaliveLocked()
		return true
	}
	if !stands() {
		return false
	}
	if !s.filterKeepalive.Load() {
		return true
	}
	s.filterAnswered = true
	// refuse-by-default: guards Session.confirmKeepaliveLocked -- the recheck worker cannot propagate an error of a session that closed concurrently
	if err := s.confirmKeepaliveLocked(); err != nil {
		sessionLogger().Debug("held keepalive release failed", "peer", s.settings.Address, "err", err)
	}
	s.filterAnswered = false
	s.releaseFilterKeepaliveLocked()
	return true
}

// releaseFilterKeepaliveLocked ends the hold of the read loop. It MUST run after
// the transition and its callback, for the reason releaseHeldReader gives. The
// caller MUST hold openMu.
func (s *Session) releaseFilterKeepaliveLocked() {
	s.filterKeepalive.Store(false)
	s.pauseMu.Lock()
	s.signalAdmissionLocked()
	s.pauseMu.Unlock()
}

// endUnfiltered ends a session that is not Established yet with Cease, Other
// Configuration Change, because an import filter has no data for the peer, and
// reports whether it did. One that reached Established meanwhile stays up: a
// running session is never stopped for a missing list. The caller MUST hold no
// lock.
func (s *Session) endUnfiltered() bool {
	s.openMu.Lock()
	defer s.unlockOpen()
	if s.fsm.State() == fsm.StateEstablished {
		s.releaseFilterKeepaliveLocked()
		return false
	}
	if s.tearingDown.Load() {
		return false
	}
	sessionLogger().Info("connection closed: an import filter has no data for this peer any more",
		"peer", s.settings.Address)
	// RFC 4271 Section 8.2.2, OpenConfirm: "In response to the AutomaticStop
	// event initiated by the system (Event 8), the local system: - sends the
	// NOTIFICATION message with a Cease,". Ze decides this end, not the operator.
	// RFC 4486 Section 4: subcode 6 "Other Configuration Change".
	// teardownWith reports its write failures and always answers nil.
	_ = s.teardownWith(ceaseNotice(message.NotifyCeaseOtherConfigChange, ""), fsm.EventAutomaticStop)
	return true
}

// shutDownHeld ends a session that waits for a filter's data, with its OPEN or
// with the peer's KEEPALIVE, and sends Cease, Administrative Shutdown and
// shutdownMsg. Any other session is left alone. Disable and filterRecheckWorker
// can both call it for one session, which gets one Cease. The caller MUST hold no
// lock.
func (s *Session) shutDownHeld(shutdownMsg string) {
	s.openMu.Lock()
	defer s.unlockOpen()
	if !s.filterHoldActiveLocked() {
		if !s.filterKeepalive.Load() {
			return
		}
		if s.tearingDown.Load() {
			// filterKeepalive outlives a teardown, which sends its own NOTIFICATION.
			return
		}
	}
	s.endFilterHoldLocked()
	// RFC 4486 Section 4: subcode 2 "Administrative Shutdown".
	// RFC 9003 Section 2 (ceaseNotice carries the communication).
	// teardownWith reports its write failures and always answers nil.
	_ = s.teardownWith(ceaseNotice(message.NotifyCeaseAdminShutdown, shutdownMsg), fsm.EventManualStop)
}

// awaitEnd blocks until the connection of a session that is over was closed, and
// answers why it ended. Whoever ends a waiting session cancels its context first
// and sends the NOTIFICATION after that. Run closes the connection when it
// returns, so returning at once would cut that NOTIFICATION off. The caller MUST
// hold no lock.
func (s *Session) awaitEnd() error {
	// A failed write closes the socket under the write path, and leaves the rest
	// of the close to Run.
	s.writeMu.Lock()
	failed := s.writeFailed != nil
	s.writeMu.Unlock()
	if failed {
		return s.endReason()
	}
	s.pauseMu.Lock()
	defer s.pauseMu.Unlock()
	for !s.admissionClosed {
		changed := s.admissionChangedLocked()
		s.pauseMu.Unlock()
		<-changed
		s.pauseMu.Lock()
	}
	return s.endReason()
}

// answerPendingOpen answers the OPEN advanceOrHand left to Run.
func (s *Session) answerPendingOpen() error {
	pending := s.pendingOpen
	// refuse-by-default: guards Run -- most sessions hold no OPEN, and the read loop answers theirs.
	if pending == nil {
		return nil
	}
	s.pendingOpen = nil
	return pending.advance()
}

// held reports whether a's session still waits for a filter's data.
func (a *openAdmission) held() bool { return a.session.holdsOpenForFilter() }

// holdsOpenForFilter is filterHoldActiveLocked for a caller that MUST NOT hold
// openMu or Peer.mu.
func (s *Session) holdsOpenForFilter() bool {
	s.openMu.Lock()
	defer s.unlockOpen()
	return s.filterHoldActiveLocked()
}

// awaitFilterHold blocks until the filters have their data, on a session that
// still holds its OPEN, and returns at once on any other. It asks again even
// when the peer was asked about before, because only now is its AS number known.
// An error means the session is over. The caller MUST hold no lock.
func (a *openAdmission) awaitFilterHold() error {
	if !a.held() {
		return nil
	}
	a.waited = true
	s := a.session
	s.joinFilterHold()
	if s.filterAwait(s.sessionCtx, a.proposal.judgedPeerAS(a.open)) {
		return nil
	}
	return s.awaitEnd()
}

// advanceOrHand answers a's OPEN, or leaves it to Run when the answer has to
// wait: the wait can last filterHoldMax, and only Run's cancel goroutine closes
// the connection when the peer stops meanwhile. The caller MUST be the goroutine
// that calls Run.
func (a *openAdmission) advanceOrHand() error {
	if a.held() {
		a.session.pendingOpen = a
		return nil
	}
	return a.advance()
}

// connectedLocked handles a connection just installed: it holds the OPEN of one
// that waits for a filter's data, and reports whether the OPEN stays unsent. The
// caller MUST hold openMu and MUST have prepared the OPEN when hold is set.
func (s *Session) connectedLocked(hold bool) (unsent bool, err error) {
	if err := s.confirmConnectionLocked(hold); err != nil {
		return false, err
	}
	held := s.timers.IsDelayOpenTimerRunning()
	if !hold {
		return held, nil
	}
	if !held {
		// Only a session that already ended does not arm the timer. Sending the
		// OPEN here would start the session unfiltered.
		s.closeConn()
		return false, fmt.Errorf("%w: the session ended before it could wait for a filter's data", ErrInvalidState)
	}
	s.beginFilterHoldLocked()
	return true, nil
}
