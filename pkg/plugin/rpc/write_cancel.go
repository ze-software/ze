// Design: docs/architecture/api/ipc_protocol.md -- cancellation of a partial request frame.
// Related: conn.go -- the write mutex spans this hook and its cancellation join.
package rpc

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"
)

type cancellableWriteKey struct{}

type cancellableWrite struct {
	begun    atomic.Bool
	finished atomic.Bool
}

// A deadline normally wakes Write immediately. Allow one second for the
// writer to return before closing a transport that accepted the deadline
// but stayed blocked. The separate remote settlement timeout starts only
// once Write returns.
const writeInterruptGrace = time.Second

type writeGuard struct {
	deadliner writeDeadliner
	join      func(error)
}

// armWriteCancellation and finishWrite run under Conn.mu. Set the ordinary
// deadline before arming cancellation so it cannot overwrite an interrupt.
// Only an opt-in call needs a callback. An ordinary write uses just its
// deadline or watchdog.
func (c *Conn) armWriteCancellation(ctx context.Context, deadline time.Time) (writeGuard, error) {
	write, marked := ctx.Value(cancellableWriteKey{}).(*cancellableWrite)
	if marked {
		if err := ctx.Err(); err != nil {
			return writeGuard{}, err
		}
		write.begun.Store(true)
	}
	var guard writeGuard
	if writer, ok := c.writeCloser.(writeDeadliner); ok {
		if err := writer.SetWriteDeadline(deadline); err != nil {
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
			c.abortRequestStream()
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
			c.abortRequestStream()
		}
	}
}

// finishWrite joins any interrupt before clearing the deadline. A failed
// opt-in write may have emitted a partial frame. Close both sides before
// another writer can take the lock and append bytes to that frame.
func (c *Conn) finishWrite(guard writeGuard, writeErr error) (watchdogFired bool) {
	if guard.join != nil {
		guard.join(writeErr)
	}
	if guard.deadliner != nil {
		_ = guard.deadliner.SetWriteDeadline(time.Time{})
	} else {
		watchdogFired = c.disarmWatchdogLocked()
	}
	return watchdogFired
}

func (c *Conn) abortRequestStream() {
	_ = c.readCloser.Close()  //nolint:errcheck // The write failure is reported to the caller.
	_ = c.writeCloser.Close() //nolint:errcheck // A partial frame makes the stream unusable.
}
