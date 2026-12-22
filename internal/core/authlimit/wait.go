// Design: docs/architecture/api/architecture.md -- shared refused-login rate limiter
// Overview: limiter.go -- Begin, Attempt.Fail and Attempt.Release, which use the queue

package authlimit

import (
	"context"
	"slices"
	"time"
)

const (
	// slotWait is how long an attempt waits for a slot that attempts still
	// being checked hold. A password hash takes well under a second to check,
	// so correct logins that overlap find room inside it.
	slotWait = 2 * time.Second

	// maxClientWaiters bounds the attempts of one client that wait, and
	// maxWaiters those of every client together. Each waiting attempt holds its
	// connection open.
	maxClientWaiters = 64
	maxWaiters       = 1024
)

// waiter is one attempt that asked for a slot. The limiter answers it once,
// with an attempt or a refusal, under limiter.mu.
type waiter struct {
	bucket   *clientBucket // nil for a client that found no place in the table
	answered chan struct{} // closed once attempt or refusal is set
	attempt  *Attempt
	refusal  *Refusal
}

// refuse answers w with refusal. Caller holds limiter.mu.
func (w *waiter) refuse(refusal *Refusal) {
	w.refusal = refusal
	close(w.answered)
}

// isAnswered reports whether w has its answer. Caller holds limiter.mu.
func (w *waiter) isAnswered() bool {
	if w.attempt != nil {
		return true
	}
	return w.refusal != nil
}

// queueLocked gives w a slot, or leaves it queued for one, or refuses it when
// too many attempts wait already. Caller holds l.mu.
func (l *Limiter) queueLocked(w *waiter) {
	w.bucket.waiters = append(w.bucket.waiters, w)
	l.waiting++
	l.grantLocked(w.bucket)
	if w.isAnswered() {
		return
	}
	if len(w.bucket.waiters) > maxClientWaiters {
		l.giveUpLocked(w)
		return
	}
	if l.waiting > maxWaiters {
		l.giveUpLocked(w)
	}
}

// grantLocked gives the free slots of the client's budget to its waiting
// attempts, oldest first. Each takes its slot here and not when it wakes, so no
// other attempt can take it in between. Caller holds l.mu.
func (l *Limiter) grantLocked(bucket *clientBucket) {
	for len(bucket.waiters) > 0 {
		if bucket.failures+bucket.inFlight >= l.maxFailures {
			return
		}
		w := bucket.waiters[0]
		bucket.waiters = slices.Delete(bucket.waiters, 0, 1)
		l.waiting--
		bucket.inFlight++
		w.attempt = &Attempt{limiter: l, bucket: bucket}
		close(w.answered)
	}
}

// refuseWaitersLocked refuses every waiting attempt of a client whose refused
// logins just spent its budget. Caller holds l.mu.
func (l *Limiter) refuseWaitersLocked(bucket *clientBucket, now time.Time) {
	for _, w := range bucket.waiters {
		w.refuse(l.spentLocked(bucket, now))
	}
	l.waiting -= len(bucket.waiters)
	bucket.waiters = nil
}

// giveUpLocked takes w out of its queue and refuses it. Caller holds l.mu, and
// w is queued.
func (l *Limiter) giveUpLocked(w *waiter) {
	at := slices.Index(w.bucket.waiters, w)
	w.bucket.waiters = slices.Delete(w.bucket.waiters, at, at+1)
	l.waiting--
	w.refuse(&Refusal{RetryAfter: InFlightWait, InFlight: true})
}

// await returns the answer of w, which asked for its slot at now. It blocks
// until the limiter answers, ctx ends or slotWait passes.
//
// The answer may arrive together with the end of ctx or of the wait. It is then
// used, so a slot already given is never lost.
func (l *Limiter) await(ctx context.Context, w *waiter, now time.Time) (*Attempt, *Refusal) {
	asked := time.Now()
	limit := time.NewTimer(slotWait)
	defer limit.Stop()
	select {
	case <-w.answered:
	case <-ctx.Done():
	case <-limit.C:
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	if w.isAnswered() {
		return w.attempt, w.refusal
	}
	// The window may have ended during the wait, which frees slots and wakes
	// nobody.
	l.rollLocked(w.bucket, now.Add(time.Since(asked)))
	l.grantLocked(w.bucket)
	if !w.isAnswered() {
		l.giveUpLocked(w)
	}
	return w.attempt, w.refusal
}
