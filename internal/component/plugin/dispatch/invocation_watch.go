// Design: docs/architecture/api/commands.md -- when an invocation that outlived its bound really ends
// Related: command_timeout.go -- invokeHandlerBounded, which reports each handler call
// Related: plugin_call_watch.go -- the two forwarded plugin calls, which report the plugin's real answer
// Related: panic_guard.go -- the boundary that lets a handler that panicked be reported as returned

package dispatch

import (
	"context"
	"errors"
	"sync"
	"time"
)

// InvocationLimit names an execution limit that expired before the call it
// bounds had returned, or before the rows it answered were read.
type InvocationLimit struct {
	// Command is the registered name of the command the limit belongs to.
	Command string
	// Plugin is the endpoint of the plugin that declared the limit for its
	// command. It is empty for the dispatcher's own limit on a builtin handler.
	Plugin string
	// Limit is the time the call was given.
	Limit time.Duration
}

// InvocationWatch tells the caller of a dispatch when the work it started has
// really ended. The dispatcher answers 100 ms after a cancellation or an
// expired limit whether or not the handler returned, so that answer alone does
// not say it.
//
// It counts each builtin handler call and each plugin command forwarded under
// the context that carries it, nested dispatches included. A handler counts
// until it returned or its panic was contained. A forwarded command counts
// until its plugin answered it or the plugin's connection ended.
//
// One case ends the count earlier. The connection of an external plugin gives
// up on an answer when it cannot read a line of it, or when the caller stopped
// taking rows without leaving and the rows that wait for it fill the answer's
// queue (rpc.ErrAnswerQueueFull). The answer ends there with an error, and the
// watch can read idle while the plugin still writes the rest, which is
// discarded.
//
// The caller MUST read Running and Idle after its own dispatch returned and
// after it read a streamed answer to its end or stopped reading it. Work that
// is still running can start more, and is counted until it ends itself.
//
// The zero value is ready to use. One watch serves one operation, because
// ExpiredLimit keeps the first limit it is told of. Safe for concurrent use.
type InvocationWatch struct {
	mu      sync.Mutex
	running int
	// idle is closed when running falls to zero. It is nil while nothing runs.
	idle         chan struct{}
	expired      InvocationLimit
	limited      bool
	hungReported bool
}

// alwaysIdle is the channel Idle answers while nothing runs.
var alwaysIdle = func() chan struct{} {
	closed := make(chan struct{})
	close(closed)
	return closed
}()

// Running answers how many handlers and forwarded plugin commands have started
// and not ended.
func (w *InvocationWatch) Running() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.running
}

// Idle answers a channel that is closed once nothing is running. It is closed
// already when nothing runs. Work that starts after it closed is on the channel
// of a later call.
func (w *InvocationWatch) Idle() <-chan struct{} {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.idle == nil {
		return alwaysIdle
	}
	return w.idle
}

// ExpiredLimit answers the first execution limit that expired under this
// watch, and false when none did. It says that the limit passed before the
// call returned or its rows were read, not that the answer is a failure: a
// handler can still answer after its limit.
func (w *InvocationWatch) ExpiredLimit() (InvocationLimit, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.expired, w.limited
}

// HungReported reports whether the dispatcher already raised a hung-handler
// report for an invocation under this watch.
func (w *InvocationWatch) HungReported() bool {
	if w == nil {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.hungReported
}

// noteHungReported records that the dispatcher raised a hung-handler report
// for a builtin handler under this watch.
func (w *InvocationWatch) noteHungReported() {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.hungReported = true
}

// begin counts one call and answers the function that reports its real end.
// The caller MUST call that function on every path. Calls after the first do
// nothing, so one call is never released twice. A nil watch counts nothing.
func (w *InvocationWatch) begin() (end func()) {
	if w == nil {
		return func() {}
	}
	w.mu.Lock()
	if w.running == 0 {
		w.idle = make(chan struct{})
	}
	w.running++
	w.mu.Unlock()
	return sync.OnceFunc(w.end)
}

func (w *InvocationWatch) end() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.running--
	if w.running == 0 {
		close(w.idle)
		w.idle = nil
	}
}

// noteExpiry keeps the execution limit that ended ctx, which it reads from the
// cause of ctx. That can be the limit of a call around the one that asks: a
// builtin that hands on a plugin's rows can reach its own limit before the
// plugin's while they are read. Any other end (a caller that left, a caller's
// own deadline) is no execution limit, and is not kept. A nil watch keeps
// nothing.
func (w *InvocationWatch) noteExpiry(ctx context.Context) {
	if w == nil {
		return
	}
	limit, reached := errors.AsType[*limitCause](context.Cause(ctx))
	if !reached {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.limited {
		return
	}
	w.expired = limit.InvocationLimit
	w.limited = true
}

// limitCause is the cause of a context that an execution limit ended. A context
// under that one ends with the same cause, so a call at any depth reads which
// limit it was, and never takes it for its own. It reads as
// context.DeadlineExceeded, which is the cause of such a context without it.
type limitCause struct{ InvocationLimit }

func (*limitCause) Error() string { return context.DeadlineExceeded.Error() }

func (*limitCause) Unwrap() error { return context.DeadlineExceeded }

// Timeout answers true, as context.DeadlineExceeded does for the callers that
// ask an error whether it is a timeout.
func (*limitCause) Timeout() bool { return true }

type invocationWatchKey struct{}

// WithInvocationWatch answers ctx carrying watch, so that a dispatch under it
// reports to watch. A nil watch answers ctx unchanged.
func WithInvocationWatch(ctx context.Context, watch *InvocationWatch) context.Context {
	if watch == nil {
		return ctx
	}
	return context.WithValue(ctx, invocationWatchKey{}, watch)
}

// invocationWatchOf answers the watch ctx carries, or nil when the caller asked
// for none. Every method the dispatcher reports through takes a nil watch.
func invocationWatchOf(ctx context.Context) *InvocationWatch {
	watch, _ := ctx.Value(invocationWatchKey{}).(*InvocationWatch)
	return watch
}
