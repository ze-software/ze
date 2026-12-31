// Design: docs/architecture/api/ipc_protocol.md -- one caller's expiry on a shared connection.
// Related: conn.go -- the write mutex spans armWriteCancellation, the write and finishWrite.
package rpc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

type cancellableWriteKey struct{}

type cancellableWrite struct {
	begun    atomic.Bool
	finished atomic.Bool
}

// NotSentError reports a message that was never written, because the context of
// its caller ended first. It says nothing against the connection, which can carry
// the next message. After any other context error of a call, the message was sent
// or its write failed. CallRPCCancellable and CallCachedWrite have errors of their
// own (CancellationUnsettledError, CachedWriteNotDispatchedError).
//
// errors.Is still finds the context error.
type NotSentError struct{ cause error }

func (e *NotSentError) Error() string { return "message not sent: " + e.cause.Error() }
func (e *NotSentError) Unwrap() error { return e.cause }

// BatchCutError reports a batch that needed several frames (CallBatchRPC) and stopped
// between two of them. The first Sent events were written. The rest were never written,
// and the connection is good for them, so a caller that drops them leaves the peer
// without them. The caller MUST NOT send the whole batch again, so errors.As finds no
// *NotSentError here.
//
// errors.Is and errors.As still find Failure, or the context error when it is nil.
type BatchCutError struct {
	Sent int // How many events of the batch were written, never 0.
	// Failure says that the peer did not confirm the last frame that was written: it is
	// the refusal of the peer, or the context error of a caller that ended before the
	// answer came. It is nil when the peer accepted every written event, and the context
	// of the caller ended before the next frame was written.
	Failure error
	cause   error // The context error while Failure is nil.
}

func (e *BatchCutError) Error() string {
	var message textbuf.Buffer
	return message.Str("only the first ").Int(int64(e.Sent)).
		Str(" events of the batch were sent: ").Err(e.Unwrap()).String()
}

func (e *BatchCutError) Unwrap() error {
	if e.Failure != nil {
		return e.Failure
	}
	return e.cause
}

// splitBatchError is the answer of a split batch whose next frame failed with err,
// after the peer accepted the first sent events. Only a frame that was never written
// makes a *BatchCutError here: a failed write leaves nothing to go on with.
func splitBatchError(err error, sent int) error {
	if sent == 0 {
		return err
	}
	unsent, refused := errors.AsType[*NotSentError](err)
	if !refused {
		return err
	}
	return &BatchCutError{Sent: sent, cause: unsent.cause}
}

// writeInterruptGrace is the least time an ordinary write that has begun keeps,
// however near its caller's deadline is. A peer that reads takes the line well
// within it. On a transport with write deadlines the write ends no later than this
// past its caller's deadline. The caller can wait longer than that: the wait for
// the writes of other callers comes first. Each of those ends within WriteTimeMax,
// and nothing here bounds how many there are.
//
// A cancellable write is interrupted at once instead. A deadline normally wakes
// its Write immediately, so there the grace bounds only a transport that
// accepted the deadline and stayed blocked. The separate remote settlement
// timeout starts only once Write returns.
const writeInterruptGrace = time.Second

type writeGuard struct {
	deadliner writeDeadliner
	join      func(error)
}

// writeEnd is what finishWrite learned about a write that has returned.
type writeEnd struct {
	watchdogFired bool // The watchdog closed the connection under this write.
	streamClosed  bool // finishWrite closed the connection after this ordinary write.
}

// callEnded returns why a call may not begin its write: its context has ended,
// or its deadline has passed and the context's own timer has not run yet. Its
// error is a *NotSentError.
func callEnded(ctx context.Context, now time.Time) error {
	if err := ctx.Err(); err != nil {
		return &NotSentError{cause: err}
	}
	if deadline, bounded := ctx.Deadline(); bounded {
		if !now.Before(deadline) {
			return &NotSentError{cause: context.DeadlineExceeded}
		}
	}
	return nil
}

// armWriteCancellation admits one write and bounds it. It and finishWrite run
// under Conn.mu.
//
// The caller can have waited for that lock behind another writer, so a call that
// has ended is refused here, before anything is written.
//
// The connection outlives the call, and crypto/tls never recovers from a write
// that timed out. So the write deadline of an ordinary call is its context's
// deadline or writeInterruptGrace from now, whichever is later.
//
// No write gets more than WriteTimeMax, whatever time its caller has. A caller can
// have minutes for the answer (a config callback), and its write holds the connection
// of every other caller. An opt-in write is bounded the same way. It holds the same
// lock, and its caller learns the same (CancellationUnsettledError) from a write that
// ran out of time here as from one that reached its own deadline.
//
// Set that deadline before arming cancellation so it cannot overwrite an
// interrupt. Only an opt-in call needs a callback. An ordinary write uses just
// its deadline or watchdog.
func (c *Conn) armWriteCancellation(ctx context.Context) (writeGuard, error) {
	now := time.Now()
	if err := callEnded(ctx, now); err != nil {
		return writeGuard{}, err
	}
	deadline := now.Add(WriteTimeMax)
	if end, bounded := ctx.Deadline(); bounded && end.Before(deadline) {
		deadline = end
	}
	write, marked := ctx.Value(cancellableWriteKey{}).(*cancellableWrite)
	if marked {
		write.begun.Store(true)
	} else if floor := now.Add(writeInterruptGrace); deadline.Before(floor) {
		deadline = floor
	}
	var guard writeGuard
	if writer, ok := c.writeCloser.(writeDeadliner); ok {
		if err := writer.SetWriteDeadline(deadline); err != nil {
			if cause := c.CloseCause(); cause != nil {
				return writeGuard{}, fmt.Errorf("set write deadline: %w (%s)", err, cause.Error())
			}
			return writeGuard{}, fmt.Errorf("set write deadline: %w", err)
		}
		guard.deadliner = writer
	} else {
		c.armWatchdogLocked()
	}
	if marked {
		guard.join = c.installWriteInterrupt(ctx, write, guard.deadliner)
	}
	return guard, nil
}

// installWriteInterrupt returns the join function for one opt-in write.
// The peer may already have read the complete frame while Write is
// returning. Interrupt a blocked write without losing the connection
// needed to send cancel-request if the write succeeded.
func (c *Conn) installWriteInterrupt(ctx context.Context, write *cancellableWrite, writer writeDeadliner) func(error) {
	returned := make(chan struct{})
	done := make(chan struct{})
	aborted := false
	stop := context.AfterFunc(ctx, func() {
		defer close(done)
		if writer != nil && writer.SetWriteDeadline(time.Now()) == nil {
			select {
			case <-returned:
				return
			case <-time.After(writeInterruptGrace):
			}
		}
		// A timer and the return of Write can become ready together. Only
		// the side that wins this race can end the stream for cancellation.
		if !write.finished.Swap(true) {
			c.abortRequestStream(os.ErrDeadlineExceeded)
			aborted = true
		}
	})
	return func(writeErr error) {
		write.finished.Store(true)
		if !stop() {
			close(returned)
			<-done
		}
		if writeErr != nil && !aborted {
			c.abortRequestStream(writeErr)
		}
	}
}

// finishWrite joins any interrupt before clearing the deadline. When the write
// left a stream no later message can use, it closes both sides before another
// writer can take the lock and append bytes to that stream.
//
// Every failed opt-in write counts as one, because its caller must not claim
// that the remote work joined. An ordinary write counts when it stopped part-way
// through its frame (partial) or timed out: on TLS every later write would
// return that same timeout. An ordinary write that failed in another way leaves
// the connection to its reader, which can still hold the peer's last response.
func (c *Conn) finishWrite(guard writeGuard, writeErr error, partial bool) writeEnd {
	if guard.join != nil {
		guard.join(writeErr)
	}
	var end writeEnd
	if guard.deadliner != nil {
		_ = guard.deadliner.SetWriteDeadline(time.Time{})
	} else {
		end.watchdogFired = c.disarmWatchdogLocked()
	}
	if guard.join != nil {
		return end
	}
	if partial || errors.Is(writeErr, os.ErrDeadlineExceeded) {
		c.abortRequestStream(writeErr)
		end.streamClosed = true
	}
	return end
}

// abortRequestStream closes both sides of a stream that can carry no later
// message after writeErr. The write failure is reported to the caller, so the
// close errors are dropped. Only a timeout is kept as the close cause: any other
// failure can be the peer's own close, which is how the engine stops a plugin.
func (c *Conn) abortRequestStream(writeErr error) {
	if errors.Is(writeErr, os.ErrDeadlineExceeded) {
		c.keepCloseCause(writeErr)
	}
	closeWithoutAlert(c.readCloser)
	closeWithoutAlert(c.writeCloser)
}

// keepCloseCause records the write timeout that makes this side close the
// connection. The caller MUST close it afterwards, so that whoever sees the end
// also finds the cause. The first cause stands.
func (c *Conn) keepCloseCause(writeErr error) {
	cause := fmt.Errorf("the connection was closed, because a write did not end in time: %w", writeErr)
	c.closeCause.CompareAndSwap(nil, &cause)
}

// CloseCause returns the write timeout that made this side close the connection,
// or nil while it did not. It wraps os.ErrDeadlineExceeded. A reader that finds the
// connection ended asks it whether the peer ended it. Safe for concurrent use.
func (c *Conn) CloseCause() error {
	if cause := c.closeCause.Load(); cause != nil {
		return *cause
	}
	return nil
}

// closeWithoutAlert closes the transport under a TLS connection before the
// connection itself. tls.Conn.Close first writes a close alert, and it waits
// five seconds for a peer that does not read, which is the peer a write timed
// out on. An alert would also tell the peer that a cut stream ended cleanly.
func closeWithoutAlert(stream io.Closer) {
	if layered, ok := stream.(interface{ NetConn() net.Conn }); ok {
		_ = layered.NetConn().Close() //nolint:errcheck // see abortRequestStream
	}
	_ = stream.Close() //nolint:errcheck // see abortRequestStream
}
