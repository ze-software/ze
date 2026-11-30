// Design: docs/architecture/l2tp/bng-1-radius-attributes.md -- RADIUS session/idle timeout
// Related: reactor.go -- handleSessionUp starts timers, teardown cancels them
// Related: session.go -- L2TPSession holds cancel funcs
// Related: session_metadata.go -- AuthMetadata carries timeout values

package l2tp

import (
	"context"
	"log/slog"
	"sync"
	"time"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
)

// sessionTimeoutLifetime identifies one network lifetime on a retained PPP
// attempt. Its nonzero size gives each live allocation a distinct identity.
// A canceled lifetime cannot arm timers after its Up readers return.
type sessionTimeoutLifetime struct {
	_        byte
	network  l2tpevents.NetworkLifetime
	counters ppp.NetworkCounterReceipt
}

// startSessionTimeouts reads RADIUS metadata for the session and starts
// timeout goroutines if Session-Timeout or Idle-Timeout are present.
// Called from handleSessionUp after the session-up event is emitted.
// Caller MUST NOT hold tunnelsMu.
//
// RFC 2865 Section 5.27: Session-Timeout is the maximum session
// duration in seconds. The session is forcibly disconnected on expiry.
//
// RFC 2865 Section 5.28: Idle-Timeout is the maximum idle time in
// seconds. The session is disconnected when no traffic has been
// observed for this duration.
//
// Each timer is armed once per network lifetime. Section 5.27 names no start
// point, and Ze counts Session-Timeout from the session's first activation, so
// a repeated start for the same lifetime keeps the goroutine already running
// and its deadline rather than restarting the full duration: the session
// holds at most one timer of each kind. cancelSessionTimeouts ends both with
// the lifetime, and the next lifetime arms its own.
func (r *l2tpReactor) startSessionTimeouts(tunnel *L2TPTunnel, sess *L2TPSession, lifetime *sessionTimeoutLifetime) {
	r.tunnelsMu.Lock()
	defer r.tunnelsMu.Unlock()
	if tunnel == nil {
		return
	}
	if sess == nil {
		return
	}
	if r.tunnelsByLocalID[tunnel.localTID] != tunnel {
		return
	}
	if tunnel.lookupSession(sess.localSID) != sess {
		return
	}
	if lifetime == nil {
		return
	}
	if sess.timeoutLifetime != lifetime {
		return
	}
	meta := LoadSessionMetadata(sess.SubscriberID())
	if meta == nil {
		return
	}

	// A non-nil cancel func is the timer this lifetime already armed: only
	// cancelSessionTimeouts clears it, and it clears the lifetime with it.
	if meta.SessionTimeout > 0 {
		if sess.sessionTimeoutCancel == nil {
			ctx, cancel := context.WithCancel(context.Background())
			sess.sessionTimeoutCancel = cancel
			sess.sessionTimeoutContext = ctx
			go r.runSessionTimeout(tunnel, sess, time.Duration(meta.SessionTimeout)*time.Second, ctx)
		}
	}

	if meta.IdleTimeout > 0 {
		if sess.idleTimeoutCancel == nil {
			ctx, cancel := context.WithCancel(context.Background())
			sess.idleTimeoutCancel = cancel
			sess.idleTimeoutContext = ctx
			iface := sess.pppInterface
			go r.runIdleTimeout(tunnel, sess, time.Duration(meta.IdleTimeout)*time.Second, iface, ReadIfaceRXBytes, ctx)
		}
	}
}

// runSessionTimeout waits for the session timeout duration then tears
// down the session. Exits early if ctx is canceled (session torn down
// by other means).
// It is the timer expireSessionTimeout runs for a PPPoE session too
// (subscriber_timeout.go); the L2TP end is teardownCapturedSession, which
// refuses a timer this session no longer holds.
func (r *l2tpReactor) runSessionTimeout(tunnel *L2TPTunnel, sess *L2TPSession, timeout time.Duration, ctx context.Context) {
	logger := r.logger.With(reportFieldTunnelID, tunnel.localTID, reportFieldSessionID, sess.localSID)
	expireSessionTimeout(ctx, logger, timeout, func(timer context.Context, cause l2tpevents.TerminateCause) bool {
		return r.teardownCapturedSession(tunnel, sess, timer, cdnResultAdministrative, cause)
	})
}

// runIdleTimeout ends the session once its pppN interface has received
// nothing for idleTimeout, through watchIdleTimeout on the system clock.
//
// Traffic detection reads the interface's receive byte counter through
// readRX, which startSessionTimeouts passes as ReadIfaceRXBytes (Linux
// sysfs). A read that fails is no evidence of idleness: it ends nothing and
// keeps the last good reading, so the next good read compares against it,
// and only a good read ends the session. The first failed read of a run is
// logged and raised under doctor-l2tp-idle-counter-unread, and the run's end
// (the next good read, or the session's end in cancelSessionTimeouts) clears it.
func (r *l2tpReactor) runIdleTimeout(tunnel *L2TPTunnel, sess *L2TPSession, idleTimeout time.Duration, iface string,
	readRX func(iface string) (uint64, error), ctx context.Context,
) {
	tid, sid := tunnel.localTID, sess.localSID
	counter := idleCounter{lock: &r.tunnelsMu, timer: ctx, subject: sess.SubscriberID(), iface: iface, read: readRX,
		logger: r.logger.With(reportFieldTunnelID, tid, reportFieldSessionID, sid)}
	watchIdleTimeout(&counter, idleTimeout, systemIdleClock{}, func(timer context.Context, cause l2tpevents.TerminateCause) bool {
		return r.teardownCapturedSession(tunnel, sess, timer, cdnResultAdministrative, cause)
	})
}

// idleClock is the time an idle timer runs on. now answers the instant the
// timer is armed. ticks starts the instants of the timer's later reads, one
// interval apart, and answers them with the function that stops them, which
// the timer MUST call when it returns. Both transports arm their timers on
// systemIdleClock; a test passes a clock it drives.
type idleClock interface {
	now() time.Time
	ticks(interval time.Duration) (<-chan time.Time, func())
}

// systemIdleClock is the system clock. Its read instants are the ticks of a
// time.Ticker, which carry the instant each tick was due, so two of them are
// a whole number of intervals apart however late the timer receives them.
type systemIdleClock struct{}

func (systemIdleClock) now() time.Time { return time.Now() }

func (systemIdleClock) ticks(interval time.Duration) (<-chan time.Time, func()) {
	ticker := time.NewTicker(interval)
	return ticker.C, ticker.Stop
}

// idleReadIntervalMax is how often an idle timer reads its receive counter
// when its Idle-Timeout is two seconds or more.
const idleReadIntervalMax = time.Second

// idleReadInterval answers how often a timer of idleTimeout reads its
// counter: every second, or every half of idleTimeout when that is shorter
// (every half second for an Idle-Timeout of 1), so the limit always spans at
// least two reads and a counter that moves in every interval keeps the
// session. The interval is never below one nanosecond, because a ticker
// refuses a shorter one; only a test arms a timer that short.
func idleReadInterval(idleTimeout time.Duration) time.Duration {
	return max(min(idleReadIntervalMax, idleTimeout/2), time.Nanosecond)
}

// idleActivity is what an idle timer knows of its receive counter once it
// holds a good reading: that reading, the instant it was taken, and the start
// of the last read interval in which the counter moved. An interval runs from
// one good read to the next, so a failed read between them widens it. NOT
// safe for concurrent use: the timer goroutine owns it.
type idleActivity struct {
	rx        uint64
	readAt    time.Time
	movedFrom time.Time
}

// newIdleActivity starts the count at the timer's first good reading, taken
// at at: no instant before it, unread or before the timer was armed, counts
// as idle time.
func newIdleActivity(rx uint64, at time.Time) *idleActivity {
	return &idleActivity{rx: rx, readAt: at, movedFrom: at}
}

// observe records the good reading rx taken at at, and answers whether the
// connection has now been idle for idleTimeout.
//
// RFC 2865 Section 5.28: "This Attribute sets the maximum number of
// consecutive seconds of idle connection allowed to the user before
// termination of the session or prompt."
//
// A counter that moved since the previous good read moved somewhere in the
// interval between the two reads, so the idle time is counted from the start
// of that interval: a counter that has not moved since the previous good read
// is idle once idleTimeout has passed since the start of the last interval in
// which it moved. The answer comes at the first read at which that holds, so
// the connection has been idle at most idleTimeout, and at least idleTimeout
// less one interval, whatever instant inside that interval its last packet
// arrived at.
func (a *idleActivity) observe(rx uint64, at time.Time, idleTimeout time.Duration) bool {
	previous := a.readAt
	a.readAt = at
	if rx != a.rx {
		a.rx = rx
		a.movedFrom = previous
		return false
	}
	return at.Sub(a.movedFrom) >= idleTimeout
}

// watchIdleTimeout is the idle timer both transports run (the PPPoE one
// through StartSubscriberTimeouts): it reads counter once when armed and then
// at every interval idleReadInterval answers (every second, every half second
// for an Idle-Timeout of 1), on clock, and ends the session through end with
// cause Idle-Timeout at the first good read at which idleActivity.observe
// finds the connection idle for idleTimeout. It returns, ending nothing, once
// counter.timer is done. One goroutine per armed timer, owned by the session
// that armed it.
func watchIdleTimeout(counter *idleCounter, idleTimeout time.Duration, clock idleClock, end SubscriberTimeoutEnd) {
	ctx, logger, iface := counter.timer, counter.logger, counter.iface
	armedAt := clock.now()
	var activity *idleActivity
	if rx, read := counter.sample(); read {
		activity = newIdleActivity(rx, armedAt)
	}
	ticks, stop := clock.ticks(idleReadInterval(idleTimeout))
	defer stop()

	for {
		select {
		case at := <-ticks:
			// RFC 2865 Section 5.28: "This Attribute sets the maximum number
			// of consecutive seconds of idle connection allowed to the user
			// before termination of the session or prompt." A counter that
			// cannot be read shows no idle connection, so a failed read ends
			// nothing, and only a good read compared with the last good one
			// can find the connection idle.
			rx, read := counter.sample()
			if !read {
				continue
			}
			if activity == nil {
				activity = newIdleActivity(rx, at)
				continue
			}
			if !activity.observe(rx, at, idleTimeout) {
				continue
			}
			logger.Info("subscriber: idle-timeout expired; ending session",
				"idle-timeout", idleTimeout, "interface", iface)
			// RFC 2866 Section 5.10 value 4: "Idle timer expired."
			if !end(ctx, l2tpevents.TerminateCauseIdleTimeout) {
				logger.Debug("subscriber: idle-timeout end found no session (it may already be gone)")
			}
			return
		case <-ctx.Done():
			return
		}
	}
}

// idleCounter reads one idle timer's receive counter and reports a run of
// failed reads once: the first failed read logs a warning and raises it on the
// report bus, later failed reads of the same run add nothing, and the next good
// read logs the recovery and clears it. The session's end clears a warning
// still raised: the transport does it under lock as it stops the timer
// (cancelSessionTimeouts for L2TP), and the report and the recovery take lock
// and act only while timer is live, so a timer whose session ended can
// neither raise again nor clear the warning a later timer of the same session
// raised. NOT safe for concurrent use: the one timer goroutine that built it
// owns it.
type idleCounter struct {
	// lock is the lock the transport holds while it stops the timer.
	lock sync.Locker
	// timer is the idle timer's context, which the transport ends with the
	// session's timers.
	timer context.Context
	// logger names the session's transport identity in every line.
	logger *slog.Logger
	// subject is the session's subscriber ID, the report bus subject of its
	// warning.
	subject string
	iface   string
	read    func(iface string) (uint64, error)
	// failing is true while a run of failed reads is open.
	failing bool
}

// sample reads the counter once. It answers the reading and true for a good
// read, and false for a failed one, whose reading the caller MUST NOT use.
func (c *idleCounter) sample() (uint64, bool) {
	rx, err := c.read(c.iface)
	if err != nil {
		if !c.failing {
			c.failing = true
			c.reportUnread(err)
		}
		return 0, false
	}
	if c.failing {
		c.failing = false
		c.reportReadable()
	}
	return rx, true
}

// cancelSessionTimeouts cancels any active timeout goroutines for the
// session, and clears the warning an idle timer raised for a counter it could
// not read: the session it named has ended. Safe to call with nil cancel
// funcs. Called from session teardown paths while holding tunnelsMu.
func cancelSessionTimeouts(sess *L2TPSession) {
	sess.timeoutLifetime = nil
	sess.sessionTimeoutContext = nil
	sess.idleTimeoutContext = nil
	if sess.sessionTimeoutCancel != nil {
		sess.sessionTimeoutCancel()
		sess.sessionTimeoutCancel = nil
	}
	if sess.idleTimeoutCancel != nil {
		sess.idleTimeoutCancel()
		sess.idleTimeoutCancel = nil
		clearIdleCounterUnread(sess.SubscriberID())
	}
}
