// Design: docs/architecture/cli/README.md -- the client's end of the heartbeat of commit monitored
// Related: heartbeat_wire.go -- the two requests and their payloads
// Related: answer.go -- dialDaemonHeartbeat, which starts the responder; connectDaemon, the login it repeats

package sshclient

import (
	"context"
	"errors"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/ze-software/ze/internal/core/opererr"
)

// refusedLoginsMax is how many refused logins the client makes for one apply.
// The router refuses every login from an address after 10 refused ones in a
// minute (docs/guide/authentication.md, "Refused-login rate limiting"), so a
// client that went on would keep the operator out after the rollback.
const refusedLoginsMax = 3

// HeartbeatLink says what the client knows of the heartbeats of its connection.
type HeartbeatLink uint8

const (
	// HeartbeatLinkUnspecified is the zero value; no state holds it.
	HeartbeatLinkUnspecified HeartbeatLink = iota
	// HeartbeatLinkSilent says that no heartbeat has ever arrived.
	HeartbeatLinkSilent
	// HeartbeatLinkAnswering says that the last heartbeat arrived in time.
	HeartbeatLinkAnswering
	// HeartbeatLinkLosing says that heartbeats are missing. Losses counts them.
	HeartbeatLinkLosing
)

// HeartbeatState is one reading of a HeartbeatResponder.
//
// The router sends heartbeats only while a monitored commit is open, and it does
// not say on this path when that ends. A window that ended therefore reads as
// HeartbeatLinkLosing, and the reader MUST take from the daemon's window status
// whether a monitored commit is open.
type HeartbeatState struct {
	Link HeartbeatLink
	// Losses counts the intervals that ended with no heartbeat, at most the loss
	// limit. It is 0 unless Link is HeartbeatLinkLosing.
	Losses uint8
	// Timing and Apply are those of the last heartbeat. They are zero while Link
	// is HeartbeatLinkSilent.
	Timing HeartbeatTiming
	Apply  uint64
	// LoginWorked says that a new login made for Apply has worked.
	LoginWorked bool
	// LoginFailure is why the last new login for Apply did not work, or nil when
	// none has failed.
	LoginFailure error
}

// loginAttempt is one new login. It belongs to one apply, and its result counts
// for no other. end MUST be called when the attempt is over or replaced.
type loginAttempt struct {
	apply  uint64
	ctx    context.Context
	cancel context.CancelFunc
	// silence cancels the attempt when no heartbeat came for one loss time.
	silence *time.Timer
}

func (a *loginAttempt) end() {
	a.silence.Stop()
	a.cancel()
}

// HeartbeatResponder answers the heartbeats of one SSH connection, and logs in
// again once for each apply that they name.
//
// Its lifetime is the connection's: serve runs until the connection closes, and
// it then stops the login worker and waits for it. Nobody closes a responder.
// Safe for concurrent use.
type HeartbeatResponder struct {
	// login makes one new login and closes it. It MUST return soon after its
	// context ends.
	login func(ctx context.Context) error
	now   func() time.Time
	// done is closed when serve has ended, the login worker included.
	done chan struct{}

	// wake and workerDone belong to the goroutine of serve. They are nil until
	// the first new login, so a connection that hears no heartbeat has no worker.
	wake       chan struct{}
	workerDone chan struct{}

	mu sync.Mutex
	// message is the last heartbeat. Its apply number is 0 until one arrives,
	// because a parsed message never carries 0.
	message      HeartbeatMessage
	heardAt      time.Time
	loginWorked  bool
	loginFailure error
	// loginsRefused counts the *LoginRefused answers for message's apply.
	loginsRefused int
	// attempt is the newest login that has not ended. pending is the same one
	// until the worker takes it.
	attempt *loginAttempt
	pending *loginAttempt
}

// newHeartbeatResponder builds a responder. The caller MUST run serve over the
// global requests of the connection.
func newHeartbeatResponder(login func(ctx context.Context) error) *HeartbeatResponder {
	return &HeartbeatResponder{login: login, now: time.Now, done: make(chan struct{})}
}

// serve answers every global request of the connection, and returns when the
// connection closes.
//
// It gives each name other than the heartbeat the failure that the SSH library
// gives, rather than passing the request on to the library.
// RFC 4254 Section 4: "replies to SSH_MSG_GLOBAL_REQUESTS MUST be sent in the same order as the corresponding request messages"
// Two goroutines that answer side by side could not promise that order.
func (r *HeartbeatResponder) serve(requests <-chan *ssh.Request) {
	defer close(r.done)
	for request := range requests {
		r.answer(request)
	}
	r.stopLogins()
}

func (r *HeartbeatResponder) answer(request *ssh.Request) {
	if request.Type != HeartbeatRequestName {
		request.Reply(false, nil) //nolint:errcheck,gosec // a reply that cannot be sent means that the connection closed, which ends serve
		return
	}
	message, err := ParseHeartbeatMessage(request.Payload)
	if err != nil {
		// The router reads the failure as a heartbeat with no answer.
		request.Reply(false, nil) //nolint:errcheck,gosec // as above
		return
	}
	if err := request.Reply(true, r.hear(message).Payload()); err != nil {
		// The connection closed, so nobody could read how a login ended.
		return
	}
	r.startLogin()
}

// hear records one heartbeat and builds its answer. A new apply number ends the
// login made for the earlier one and forgets its result.
func (r *HeartbeatResponder) hear(message HeartbeatMessage) HeartbeatAnswer {
	r.mu.Lock()
	defer r.mu.Unlock()
	if message.apply != r.message.apply {
		r.endAttemptLocked()
		r.loginWorked = false
		r.loginFailure = nil
		r.loginsRefused = 0
	}
	r.message = message
	r.heardAt = r.now()
	if r.attempt != nil {
		r.attempt.silence.Reset(message.timing.LossTime())
	}
	return HeartbeatAnswer{Apply: message.apply, LoginWorked: r.loginWorked}
}

// startLogin hands the worker a new login for the apply of the last heartbeat,
// unless one worked, one still runs, or the router refused enough of them. Only
// the goroutine of serve calls it, after each answered heartbeat, so the
// heartbeats drive every retry.
func (r *HeartbeatResponder) startLogin() {
	if !r.queueLogin() {
		return
	}
	if r.wake == nil {
		r.wake = make(chan struct{}, 1)
		r.workerDone = make(chan struct{})
		go r.runLogins(r.wake, r.workerDone)
	}
	select {
	case r.wake <- struct{}{}:
	default: // A signal is waiting already, and the worker takes the newest login.
	}
}

// queueLogin makes the next login the pending one, and answers whether the
// worker has one to run.
func (r *HeartbeatResponder) queueLogin() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.loginWorked {
		return false
	}
	if r.loginsRefused >= refusedLoginsMax {
		return false
	}
	if r.attempt != nil && r.attempt.ctx.Err() == nil {
		return false
	}
	r.endAttemptLocked()
	ctx, cancel := context.WithCancel(context.Background())
	attempt := &loginAttempt{
		apply:   r.message.apply,
		ctx:     ctx,
		cancel:  cancel,
		silence: time.AfterFunc(r.message.timing.LossTime(), cancel),
	}
	r.attempt, r.pending = attempt, attempt
	return true
}

// endAttemptLocked ends the newest login, when there is one. The caller MUST
// hold mu.
func (r *HeartbeatResponder) endAttemptLocked() {
	if r.attempt == nil {
		return
	}
	r.attempt.end()
	r.attempt, r.pending = nil, nil
}

// runLogins is the one login worker of the connection. It ends when stopLogins
// closes wake.
func (r *HeartbeatResponder) runLogins(wake <-chan struct{}, done chan<- struct{}) {
	defer close(done)
	for range wake {
		attempt := r.takeLogin()
		if attempt == nil {
			continue
		}
		r.finishLogin(attempt, r.login(attempt.ctx))
	}
}

func (r *HeartbeatResponder) takeLogin() *loginAttempt {
	r.mu.Lock()
	defer r.mu.Unlock()
	attempt := r.pending
	r.pending = nil
	return attempt
}

// finishLogin records how attempt ended. A result for an earlier apply says
// nothing about the change under test, so it is dropped.
func (r *HeartbeatResponder) finishLogin(attempt *loginAttempt, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	attempt.end()
	if r.attempt == attempt {
		r.attempt = nil
	}
	if attempt.apply != r.message.apply {
		return
	}
	if err == nil {
		r.loginWorked = true
		r.loginFailure = nil
		return
	}
	r.loginFailure = err
	if _, refused := errors.AsType[*LoginRefused](err); refused {
		r.loginsRefused++
	}
}

// stopLogins ends the running login and waits for the worker.
func (r *HeartbeatResponder) stopLogins() {
	r.mu.Lock()
	r.endAttemptLocked()
	r.mu.Unlock()
	if r.wake == nil {
		return
	}
	close(r.wake)
	<-r.workerDone
}

// State answers what the client knows now. It counts the losses itself from the
// time since the last heartbeat, so it stays right while the connection carries
// nothing. A reader that draws it MUST ask again at each redraw.
func (r *HeartbeatResponder) State() HeartbeatState {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.message.apply == 0 {
		return HeartbeatState{Link: HeartbeatLinkSilent}
	}
	state := HeartbeatState{
		Link:         HeartbeatLinkAnswering,
		Timing:       r.message.timing,
		Apply:        r.message.apply,
		LoginWorked:  r.loginWorked,
		LoginFailure: r.loginFailure,
	}
	if losses := heartbeatLosses(r.message.timing, r.now().Sub(r.heardAt)); losses > 0 {
		state.Link = HeartbeatLinkLosing
		state.Losses = losses
	}
	return state
}

// heartbeatLosses counts the losses that silence, the time since the last
// heartbeat, amounts to. The next heartbeat is due after one interval, and the
// router counts it as lost one interval later, so the first loss is at two
// intervals.
func heartbeatLosses(timing HeartbeatTiming, silence time.Duration) uint8 {
	intervals := int64(silence / timing.Interval())
	return uint8(min(max(intervals-1, 0), int64(timing.lossLimit))) //nolint:gosec // bounded by the loss limit, a uint8
}

// announceClient tells the router that this client answers heartbeats, and the
// operator's own values. It waits for the reply, so the router has the
// announcement before the session opens. A router that does not know the request
// answers a failure and has no monitored commit, so a failure is no error. On an
// error the caller MUST close client.
func announceClient(ctx context.Context, client *ssh.Client, heartbeat OperatorHeartbeat) error {
	replyCtx, cancel := context.WithTimeout(ctx, handshakeTimeout())
	defer cancel()
	stopClose := context.AfterFunc(replyCtx, func() {
		client.Close() //nolint:errcheck,gosec // the time is over; unblock SendRequest
	})
	_, _, err := client.SendRequest(ClientRequestName, true, heartbeat.Payload())
	if !stopClose() {
		// The close won, so the connection is gone even if the reply came too.
		err = replyCtx.Err()
	}
	if err == nil {
		return nil
	}
	return opererr.Wrap(err,
		"the router accepted the login, then did not answer",
		"Ze tells the router which client it is before it opens the session, and the connection ended or the time ran out before the reply",
		"ze doctor   (on the router, then connect again)")
}
