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

// runIdleTimeout periodically checks whether the session's pppN
// interface has seen traffic. If no new bytes have been received for
// the idle timeout duration, the session is torn down.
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
	watchIdleTimeout(&counter, idleTimeout, func(timer context.Context, cause l2tpevents.TerminateCause) bool {
		return r.teardownCapturedSession(tunnel, sess, timer, cdnResultAdministrative, cause)
	})
}

// watchIdleTimeout is the idle timer both transports run (the PPPoE one
// through StartSubscriberTimeouts): it reads counter every idleTimeout and
// ends the session through end with cause Idle-Timeout at the first good read
// equal to the last good one. It returns, ending nothing, once counter.timer
// is done. One goroutine per armed timer, owned by the session that armed it.
func watchIdleTimeout(counter *idleCounter, idleTimeout time.Duration, end SubscriberTimeoutEnd) {
	ctx, logger, iface := counter.timer, counter.logger, counter.iface
	lastRX, known := counter.sample()
	ticker := time.NewTicker(idleTimeout)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			// RFC 2865 Section 5.28: "This Attribute sets the maximum number
			// of consecutive seconds of idle connection allowed to the user
			// before termination of the session or prompt." A counter that
			// cannot be read shows no idle connection, so a failed read ends
			// nothing and only a good read equal to the last one is idle.
			currentRX, read := counter.sample()
			if !read {
				continue
			}
			if !known {
				lastRX, known = currentRX, true
				continue
			}
			if currentRX != lastRX {
				lastRX = currentRX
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
