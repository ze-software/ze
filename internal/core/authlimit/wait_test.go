// Design: docs/architecture/api/architecture.md -- shared refused-login rate limiter
// Related: wait.go -- the queue under test

package authlimit

import (
	"context"
	"net/netip"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// slotAnswer is what one login that ran on its own goroutine was told.
type slotAnswer struct {
	refusal *Refusal
	waited  time.Duration
}

// askSlot starts one login of remote on its own goroutine, which keeps the slot
// it is given. The answer channel has room for the answer, so the goroutine
// ends once Begin returns.
func askSlot(ctx context.Context, limiter *Limiter, remote string) <-chan slotAnswer {
	answered := make(chan slotAnswer, 1)
	go sendSlot(ctx, limiter, remote, answered)
	return answered
}

func sendSlot(ctx context.Context, limiter *Limiter, remote string, answered chan<- slotAnswer) {
	asked := time.Now()
	_, refusal := limiter.Begin(ctx, remote, asked)
	answered <- slotAnswer{refusal: refusal, waited: time.Since(asked)}
}

// fillSlots starts a whole budget of logins of remote and finishes none.
func fillSlots(t *testing.T, limiter *Limiter, remote string) []*Attempt {
	t.Helper()
	held := make([]*Attempt, 0, DefaultMaxFailures)
	for range DefaultMaxFailures {
		held = append(held, startLogin(t, limiter, remote, time.Now()))
	}
	return held
}

// assertNobodyWaits fails the test when the limiter still holds a waiter.
func assertNobodyWaits(t *testing.T, limiter *Limiter) {
	t.Helper()
	limiter.mu.Lock()
	defer limiter.mu.Unlock()
	assert.Zero(t, limiter.waiting)
	for key, bucket := range limiter.clients {
		assert.Empty(t, bucket.waiters, key)
	}
}

// TestOverlappingAcceptedLoginsAllSucceed makes 20 logins of one client at once,
// each accepted after a check of 100ms.
//
// VALIDATES: the logins past the budget wait for the ones being checked, and
// none is refused.
// PREVENTS: a script that opens many correct sessions at once having some of
// them refused.
func TestOverlappingAcceptedLoginsAllSucceed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const check = 100 * time.Millisecond
		limiter := NewDefault()
		refusals := make(chan *Refusal, 2*DefaultMaxFailures)
		login := func() {
			attempt, refusal := limiter.Begin(t.Context(), attemptClient, time.Now())
			if refusal == nil {
				time.Sleep(check)
				attempt.Release()
			}
			refusals <- refusal
		}

		started := time.Now()
		for range cap(refusals) {
			go login()
		}
		for range cap(refusals) {
			assert.Nil(t, <-refusals)
		}
		assert.Equal(t, 2*check, time.Since(started), "no more than one budget is checked at once")
		assertNobodyWaits(t, limiter)
		assert.Empty(t, limiter.clients)
	})
}

// TestSpentBudgetRefusesItsWaiters queues logins behind a budget of checks that
// all refuse their credential.
//
// VALIDATES: the refused login that spends the budget refuses every waiting
// login at that moment, with the time left of the window, and the next login is
// refused without a wait.
// PREVENTS: a client over its limit holding connections open, or being told to
// come back in a second.
func TestSpentBudgetRefusesItsWaiters(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const check = 100 * time.Millisecond
		limiter := NewDefault()
		held := fillSlots(t, limiter, attemptClient)
		waiting := make([]<-chan slotAnswer, 0, 3)
		for range cap(waiting) {
			waiting = append(waiting, askSlot(t.Context(), limiter, attemptClient))
		}
		synctest.Wait()

		time.Sleep(check)
		for _, attempt := range held {
			attempt.Fail(time.Now())
		}
		for _, answered := range waiting {
			answer := <-answered
			require.NotNil(t, answer.refusal)
			assert.Equal(t, Refusal{RetryAfter: DefaultWindow}, *answer.refusal)
			assert.Equal(t, check, answer.waited)
		}
		assertNobodyWaits(t, limiter)

		next := <-askSlot(t.Context(), limiter, attemptClient)
		require.NotNil(t, next.refusal)
		assert.False(t, next.refusal.InFlight)
		assert.Zero(t, next.waited)
	})
}

// TestWaitEndsAfterItsLimit queues a login behind checks that do not end.
//
// VALIDATES: the login is refused after slotWait and leaves the queue, so the
// slot that comes free later goes to the next login.
// PREVENTS: a slot handed to a login that already gave up.
func TestWaitEndsAfterItsLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limiter := NewDefault()
		held := fillSlots(t, limiter, attemptClient)

		late := <-askSlot(t.Context(), limiter, attemptClient)
		require.NotNil(t, late.refusal)
		assert.Equal(t, Refusal{RetryAfter: InFlightWait, InFlight: true}, *late.refusal)
		assert.Equal(t, slotWait, late.waited)
		assertNobodyWaits(t, limiter)

		held[0].Release()
		next := <-askSlot(t.Context(), limiter, attemptClient)
		assert.Nil(t, next.refusal)
		assert.Zero(t, next.waited)
	})
}

// TestWaitEndsWithItsContext ends the request of a login that waits.
//
// VALIDATES: the login is refused at that moment and leaves the queue.
// PREVENTS: a client that hangs up keeping a place in the queue, or taking a
// slot nobody gives back.
func TestWaitEndsWithItsContext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const hangUp = 100 * time.Millisecond
		limiter := NewDefault()
		held := fillSlots(t, limiter, attemptClient)
		ctx, cancel := context.WithTimeout(t.Context(), hangUp)
		defer cancel()

		gone := <-askSlot(ctx, limiter, attemptClient)
		require.NotNil(t, gone.refusal)
		assert.True(t, gone.refusal.InFlight)
		assert.Equal(t, hangUp, gone.waited)
		assertNobodyWaits(t, limiter)

		held[0].Release()
		next := <-askSlot(t.Context(), limiter, attemptClient)
		assert.Nil(t, next.refusal)
		assert.Zero(t, next.waited)
	})
}

// TestFreeSlotGoesToTheOldestWaiter frees one slot while two logins wait.
//
// VALIDATES: the login that waited longest takes it, and the other waits on.
// PREVENTS: a login overtaken until its wait ends.
func TestFreeSlotGoesToTheOldestWaiter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limiter := NewDefault()
		held := fillSlots(t, limiter, attemptClient)
		first := askSlot(t.Context(), limiter, attemptClient)
		synctest.Wait()
		second := askSlot(t.Context(), limiter, attemptClient)
		synctest.Wait()

		held[0].Release()
		synctest.Wait()
		require.Len(t, first, 1)
		assert.Nil(t, (<-first).refusal)
		assert.Empty(t, second)

		held[1].Release()
		assert.Nil(t, (<-second).refusal)
	})
}

// TestWindowEndFreesAWaiter queues a login behind nine refused logins and one
// check that does not end, a second before the minute of the nine ends.
//
// VALIDATES: the login is allowed, because the window ended while it waited.
// PREVENTS: a login refused for refused logins that no longer count.
func TestWindowEndFreesAWaiter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limiter := NewDefault()
		for range DefaultMaxFailures - 1 {
			refuseLogin(limiter, attemptClient, time.Now())
		}
		startLogin(t, limiter, attemptClient, time.Now())
		time.Sleep(DefaultWindow - time.Second)

		answer := <-askSlot(t.Context(), limiter, attemptClient)
		assert.Nil(t, answer.refusal)
		assertNobodyWaits(t, limiter)
	})
}

// TestWaitersOfOneClientAreCapped queues as many logins of one client as may
// wait, then one more.
//
// VALIDATES: the one more is refused without a wait, and the others keep their
// place.
// PREVENTS: one client holding any number of connections open.
func TestWaitersOfOneClientAreCapped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limiter := NewDefault()
		fillSlots(t, limiter, attemptClient)
		waiting := make([]<-chan slotAnswer, 0, maxClientWaiters)
		for range maxClientWaiters {
			waiting = append(waiting, askSlot(t.Context(), limiter, attemptClient))
		}
		synctest.Wait()

		extra := <-askSlot(t.Context(), limiter, attemptClient)
		require.NotNil(t, extra.refusal)
		assert.Equal(t, Refusal{RetryAfter: InFlightWait, InFlight: true}, *extra.refusal)
		assert.Zero(t, extra.waited)
		for _, answered := range waiting {
			assert.Equal(t, slotWait, (<-answered).waited)
		}
		assertNobodyWaits(t, limiter)
	})
}

// TestWaitersOfAllClientsAreCapped queues as many logins as may wait, over many
// clients, then one of a client that has none waiting.
//
// VALIDATES: the one more is refused without a wait.
// PREVENTS: many clients together holding any number of connections open.
func TestWaitersOfAllClientsAreCapped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limiter := NewDefault()
		waiting := make([]<-chan slotAnswer, 0, maxWaiters)
		for client := range maxWaiters / maxClientWaiters {
			remote := netip.AddrFrom4([4]byte{198, 51, 100, byte(client)}).String()
			fillSlots(t, limiter, remote)
			for range maxClientWaiters {
				waiting = append(waiting, askSlot(t.Context(), limiter, remote))
			}
		}
		fillSlots(t, limiter, attemptClient)
		synctest.Wait()

		extra := <-askSlot(t.Context(), limiter, attemptClient)
		require.NotNil(t, extra.refusal)
		assert.Equal(t, Refusal{RetryAfter: InFlightWait, InFlight: true}, *extra.refusal)
		assert.Zero(t, extra.waited)
		for _, answered := range waiting {
			assert.Equal(t, slotWait, (<-answered).waited)
		}
		assertNobodyWaits(t, limiter)
	})
}
