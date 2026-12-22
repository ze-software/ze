// Design: docs/architecture/behavior/fsm.md — RFC 4271 DelayOpen wire lifecycle.
// Related: session_filter_wait.go -- the wait for a filter's data, which holds the OPEN the same way
package reactor

import "github.com/ze-software/ze/internal/component/bgp/fsm"

// delayOpenExpired owns Event 12's wire action. openMu orders it against OPEN
// receipt and collision retirement, so a canceled callback cannot send a second
// OPEN or resurrect a closed session.
func (s *Session) delayOpenExpired() {
	s.openMu.Lock()
	defer s.unlockOpen()
	if !s.holdsOpen() {
		return
	}
	if s.filterHoldActiveLocked() {
		// This expiry belongs to a timer that was armed again while the
		// callback waited for openMu: a waiting connection sends no OPEN.
		return
	}
	if s.tearingDown.Load() {
		return
	}
	conn := s.Conn()
	if conn == nil {
		return
	}
	// RFC 4271 Section 8.2.2: "If the DelayOpenTimer_Expires event (Event 12) occurs in the
	// Connect state, the local system:
	// - sends an OPEN message to its peer,
	// - sets the HoldTimer to a large value, and
	// - changes its state to OpenSent."
	if err := s.sendOpen(conn); err != nil {
		s.setCloseReason(err)
		s.handleConnectionCloseLocked()
		return
	}
	s.timers.SetHoldTime(openWaitTime())
	s.timers.StartHoldTimer()
	s.logFSMEvent(fsm.EventDelayOpenTimerExpires)
}

// holdsOpen reports a connected DelayOpen wait, not a configured preference.
// A caller closing the connection MUST recheck under openMu; the accept gate
// only uses this snapshot to select the bounded pending-connection slot.
func (s *Session) holdsOpen() bool {
	state := s.fsm.State()
	if state != fsm.StateConnect && state != fsm.StateActive {
		return false
	}
	return s.timers.IsDelayOpenTimerRunning()
}

// closeHeldForCollision retires an OPEN-less connection when a competing OPEN
// arrives. RFC 4271 Section 8.2.2 Event 23 sends no NOTIFICATION in Connect or
// Active. A false answer means the caller MUST re-run Section 6.8 arbitration.
func (s *Session) closeHeldForCollision() bool {
	s.openMu.Lock()
	defer s.unlockOpen()
	if !s.holdsOpen() {
		return false
	}
	s.closeCollision(0, 0, false)
	return true
}

// retireSessionTimers is Run's exit timer retire. Run MUST call it on exit. It
// never waits for openMu (see handleConnectionClose): with the lock held, the
// retire is owed and the holder runs it as it releases, after its action
// list. The retire seals the timers, so neither that action list nor a later
// openMu holder can rearm one. Transport closure alone preserves the DelayOpen
// flag until the failure owner delivers Event 18, which an owed pass runs
// before the retire.
func (s *Session) retireSessionTimers() {
	s.retireOwed.Store(true)
	s.runOwedOpenWork()
}

// retireTimers stops every session timer, the RFC 9687 Send Hold Timer
// included, and seals them all: no arm path starts one afterwards. The caller
// MUST hold openMu, so the retire lands after any in-flight OPEN-path action
// list that could arm a timer. The read loop stores closeOwed before it owes
// retirement or returns, so a retirement that observes either must drain the
// preceding failure even when its holder's earlier closeOwed check missed it.
func (s *Session) retireTimers() {
	if s.closeOwed.Swap(false) {
		// RFC 4271 Section 8.2.2: deliver Event 18 before clearing DelayOpen.
		s.handleConnectionCloseLocked()
	}
	s.endFilterHoldLocked()
	s.timers.Retire()
	s.retireSendHoldTimer()
}

// stopSessionTimers joins any in-flight initial OPEN work, runs the Event 18
// and retire the read loop left owed, and retires the timers; no callback can
// rearm a timer after this finalizer returns. The Peer that owns the session
// MUST call it only after the negotiated publication is joined
// (endNegotiatedSession): that publication can hold openMu until it returns.
// The caller MUST NOT hold openMu or Peer.mu: the goroutine of a wait for a
// filter's data takes both, and is joined here.
func (s *Session) stopSessionTimers() {
	s.retireTimersOwned()
	s.joinFilterHold()
}

func (s *Session) retireTimersOwned() {
	s.openMu.Lock()
	defer s.unlockOpen()
	s.retireTimers()
}
