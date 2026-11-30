// Design: docs/architecture/l2tp/bng-1-radius-attributes.md -- RADIUS session/idle timeout
// Related: session_timeout.go -- the L2TP reactor arms the same timers per network lifetime
// Related: session_metadata.go -- AuthMetadata carries the timeout values

package l2tp

import (
	"context"
	"log/slog"
	"sync"
	"time"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
)

// SubscriberTimeoutEnd ends the session whose RADIUS timer expired, with cause
// as its Acct-Terminate-Cause. timer is the context of the timer that expired:
// the transport MUST refuse the end when timer is done, or when it no longer
// holds that timer for the session, so a timer already selected before it was
// stopped cannot end a later session. It answers false when it ended nothing.
type SubscriberTimeoutEnd func(timer context.Context, cause l2tpevents.TerminateCause) bool

// SubscriberTimeouts holds the RADIUS Session-Timeout and Idle-Timeout timers
// of one subscriber session, armed by StartSubscriberTimeouts for a transport
// that keeps no timer state of its own (PPPoE). The zero value holds no timer.
// It is NOT safe for concurrent use: the transport guards it with the lock it
// passed to StartSubscriberTimeouts.
type SubscriberTimeouts struct {
	subscriberID  string
	sessionTimer  context.Context
	sessionCancel context.CancelFunc
	idleTimer     context.Context
	idleCancel    context.CancelFunc
}

// StartSubscriberTimeouts arms the RADIUS timers the Access-Accept stored for
// subscriberID and answers them. A session whose metadata carries no timer
// arms none and starts no goroutine. iface is the session's pppN, whose
// receive counter the Idle-Timeout timer reads through readRX: a transport
// passes ReadIfaceRXBytes, and a test passes a reader it controls. lock is the lock the transport
// holds while it calls Stop; the idle timer takes it to raise or clear its
// counter warning. logger names the session in its lines. The caller MUST
// call Stop, holding lock, when the session ends, and MUST call
// StartSubscriberTimeouts once per session activation: Ze counts
// Session-Timeout from the first activation, so a later event on the same
// session keeps the timers it holds.
//
// The timers are the ones the L2TP reactor runs: expireSessionTimeout and
// watchIdleTimeout. RFC 2865 Section 5.27: "This Attribute sets the maximum
// number of seconds of service to be provided to the user before termination
// of the session or prompt." RFC 2865 Section 5.28: "This Attribute sets the
// maximum number of consecutive seconds of idle connection allowed to the user
// before termination of the session or prompt."
func StartSubscriberTimeouts(subscriberID, iface string, readRX func(iface string) (uint64, error), lock sync.Locker,
	logger *slog.Logger, end SubscriberTimeoutEnd,
) SubscriberTimeouts {
	meta := LoadSessionMetadata(subscriberID)
	if meta == nil {
		return SubscriberTimeouts{}
	}
	timeouts := SubscriberTimeouts{subscriberID: subscriberID}
	if meta.SessionTimeout > 0 {
		timer, cancel := context.WithCancel(context.Background())
		timeouts.sessionTimer, timeouts.sessionCancel = timer, cancel
		go expireSessionTimeout(timer, logger, time.Duration(meta.SessionTimeout)*time.Second, end)
	}
	if meta.IdleTimeout > 0 {
		timer, cancel := context.WithCancel(context.Background())
		timeouts.idleTimer, timeouts.idleCancel = timer, cancel
		counter := &idleCounter{lock: lock, timer: timer, logger: logger, subject: subscriberID, iface: iface, read: readRX}
		go watchIdleTimeout(counter, time.Duration(meta.IdleTimeout)*time.Second, systemIdleClock{}, end)
	}
	return timeouts
}

// Armed reports whether any timer is running.
func (t *SubscriberTimeouts) Armed() bool {
	return t.sessionCancel != nil || t.idleCancel != nil
}

// IdleArmed reports whether the Idle-Timeout timer is running.
func (t *SubscriberTimeouts) IdleArmed() bool {
	return t.idleCancel != nil
}

// Holds reports whether timer is one of the timers t holds and has not been
// stopped. A SubscriberTimeoutEnd MUST answer false when it does not.
func (t *SubscriberTimeouts) Holds(timer context.Context) bool {
	if timer == nil {
		return false
	}
	if timer.Err() != nil {
		return false
	}
	return t.sessionTimer == timer || t.idleTimer == timer
}

// Stop ends every timer t holds and forgets them, and clears the warning the
// idle timer raised for a receive counter it could not read: the session it
// named has ended. The caller MUST hold the lock it passed to
// StartSubscriberTimeouts. It is safe on the zero value and on stopped timers,
// and it never waits for a timer goroutine.
func (t *SubscriberTimeouts) Stop() {
	if t.sessionCancel != nil {
		t.sessionCancel()
	}
	if t.idleCancel != nil {
		t.idleCancel()
		clearIdleCounterUnread(t.subscriberID)
	}
	*t = SubscriberTimeouts{}
}

// expireSessionTimeout waits timeout, then ends the session through end with
// cause Session-Timeout. It returns early, ending nothing, once timer is done:
// the session ended by other means. Both transports run it, one goroutine per
// armed timer, owned by the session that armed it.
func expireSessionTimeout(timer context.Context, logger *slog.Logger, timeout time.Duration, end SubscriberTimeoutEnd) {
	expiry := time.NewTimer(timeout)
	defer expiry.Stop()
	select {
	case <-expiry.C:
		logger.Info("subscriber: session-timeout expired; ending session", "timeout", timeout)
		// RFC 2866 Section 5.10 value 5: "Maximum session length timer
		// expired."
		if !end(timer, l2tpevents.TerminateCauseSessionTimeout) {
			logger.Debug("subscriber: session-timeout end found no session (it may already be gone)")
		}
	case <-timer.Done():
	}
}
