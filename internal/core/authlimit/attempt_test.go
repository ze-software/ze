// Design: docs/architecture/api/architecture.md -- shared refused-login rate limiter
// Related: limiter.go -- Begin, Attempt.Fail, Attempt.Release

package authlimit

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	attemptClient = "192.0.2.10:4000"
	attemptOther  = "192.0.2.11:4000"
	attemptThird  = "192.0.2.12:4000"
)

// startLogin starts a login of remote that must be allowed.
func startLogin(t *testing.T, limiter *Limiter, remote string, now time.Time) *Attempt {
	t.Helper()
	attempt, refusal := limiter.Begin(t.Context(), remote, now)
	require.Nil(t, refusal)
	return attempt
}

// TestAttemptsInFlightHoldTheBudget starts a whole budget of logins and finishes
// none, then one ends well, then the rest are refused.
//
// VALIDATES: a login takes its slot before its credential is checked, a refusal
// that attempts in flight cause says so and asks for a short wait, and a login
// that ends well makes room.
// PREVENTS: overlapping logins that all pass the check before any is counted.
func TestAttemptsInFlightHoldTheBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limiter := NewDefault()
		attempts := make([]*Attempt, 0, DefaultMaxFailures)
		for range DefaultMaxFailures {
			attempts = append(attempts, startLogin(t, limiter, attemptClient, clientTestBase))
		}
		_, refusal := limiter.Begin(t.Context(), attemptClient, clientTestBase)
		require.NotNil(t, refusal)
		assert.Equal(t, Refusal{RetryAfter: InFlightWait, InFlight: true}, *refusal)
		assert.Equal(t, "too many login attempts at once", refusal.Problem("login"))

		attempts[0].Release()
		attempts[0] = startLogin(t, limiter, attemptClient, clientTestBase)
		for _, attempt := range attempts {
			attempt.Fail(clientTestBase)
		}
		_, refusal = limiter.Begin(t.Context(), attemptClient, clientTestBase.Add(time.Second))
		require.NotNil(t, refusal)
		assert.Equal(t, Refusal{RetryAfter: DefaultWindow - time.Second}, *refusal)
		assert.Equal(t, "too many failed login attempts", refusal.Problem("login"))
	})
}

// TestAcceptedLoginsLeaveNothingBehind finishes a login well.
//
// VALIDATES: a client with no refused login and no attempt in flight is not
// tracked.
// PREVENTS: memory that grows with every client that ever logged in.
func TestAcceptedLoginsLeaveNothingBehind(t *testing.T) {
	limiter := NewDefault()
	startLogin(t, limiter, attemptClient, clientTestBase).Release()
	assert.Empty(t, limiter.clients)
}

// TestLateFailureKeepsTheBudget finishes a login that began before the window
// did, with the time of its start.
//
// VALIDATES: a failure whose time is before the window's start is counted with
// the others.
// PREVENTS: one slow check giving the client a fresh budget.
func TestLateFailureKeepsTheBudget(t *testing.T) {
	limiter := NewDefault()
	slow := startLogin(t, limiter, attemptClient, clientTestBase)
	for range DefaultMaxFailures - 1 {
		refuseLogin(limiter, attemptClient, clientTestBase.Add(10*time.Second))
	}
	slow.Fail(clientTestBase)
	allowed, wait := tryLogin(limiter, attemptClient, clientTestBase.Add(11*time.Second))
	assert.False(t, allowed)
	assert.Equal(t, DefaultWindow-11*time.Second, wait)
}

// TestWindowEndKeepsAttemptsInFlight ends a window that holds refused logins and
// attempts in flight.
//
// VALIDATES: the window forgets the refused logins and keeps the attempts, which
// still count when they fail.
// PREVENTS: a client that holds its checks open past a window checking more than
// a budget at once.
func TestWindowEndKeepsAttemptsInFlight(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const inFlight = 4
		limiter := NewDefault()
		for range DefaultMaxFailures - inFlight {
			refuseLogin(limiter, attemptClient, clientTestBase)
		}
		held := make([]*Attempt, 0, inFlight)
		for range inFlight {
			held = append(held, startLogin(t, limiter, attemptClient, clientTestBase))
		}

		next := clientTestBase.Add(DefaultWindow)
		for range DefaultMaxFailures - inFlight {
			refuseLogin(limiter, attemptClient, next)
		}
		_, refusal := limiter.Begin(t.Context(), attemptClient, next)
		require.NotNil(t, refusal, "the attempts of the window before still hold their slots")
		assert.True(t, refusal.InFlight)

		for _, attempt := range held {
			attempt.Fail(next)
		}
		_, refusal = limiter.Begin(t.Context(), attemptClient, next)
		require.NotNil(t, refusal)
		assert.Equal(t, Refusal{RetryAfter: DefaultWindow}, *refusal)
	})
}

// TestPanicReleasesTheSlot panics in more checks than the budget holds.
//
// VALIDATES: the deferred Release gives the slot back.
// PREVENTS: a check that panics locking its client out for ever.
func TestPanicReleasesTheSlot(t *testing.T) {
	limiter := NewDefault()
	check := func() {
		defer func() { _ = recover() }()
		attempt := startLogin(t, limiter, attemptClient, clientTestBase)
		defer attempt.Release()
		panic("the check failed")
	}
	for range 2 * DefaultMaxFailures {
		check()
	}
	assert.Empty(t, limiter.clients)
}

// TestAttemptFinishesOnce finishes attempts twice, in both orders.
//
// VALIDATES: the first of Fail and Release decides.
// PREVENTS: a deferred Release that takes back a refused login, or gives back a
// slot another login holds.
func TestAttemptFinishesOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limiter := NewDefault()
		refused := startLogin(t, limiter, attemptClient, clientTestBase)
		refused.Fail(clientTestBase)
		refused.Release()
		refused.Fail(clientTestBase)
		assert.Equal(t, 1, limiter.clients[extractClientKey(attemptClient)].failures)

		accepted := startLogin(t, limiter, attemptOther, clientTestBase)
		for range DefaultMaxFailures - 1 {
			startLogin(t, limiter, attemptOther, clientTestBase)
		}
		accepted.Release()
		accepted.Release()
		accepted.Fail(clientTestBase)
		startLogin(t, limiter, attemptOther, clientTestBase)
		_, refusal := limiter.Begin(t.Context(), attemptOther, clientTestBase)
		assert.NotNil(t, refusal, "one login ended, so one slot was free")
	})
}

// TestEvictionKeepsAttemptsInFlight fills a table of two clients.
//
// VALIDATES: a client with an attempt in flight is never evicted, even the
// oldest one, and a table full of them refuses a new client and does not grow.
// PREVENTS: a client that escapes its count by filling the table while its
// checks run.
func TestEvictionKeepsAttemptsInFlight(t *testing.T) {
	for _, tc := range []struct {
		name     string
		after    time.Duration
		failures int // of the oldest client once its attempt fails
	}{
		{name: "the oldest entry", after: 2 * time.Second, failures: 2},
		{name: "an expired entry", after: 2 * DefaultWindow, failures: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			limiter := New(DefaultMaxFailures, DefaultWindow, 2)
			refuseLogin(limiter, attemptClient, clientTestBase)
			oldest := startLogin(t, limiter, attemptClient, clientTestBase)
			refuseLogin(limiter, attemptOther, clientTestBase.Add(time.Second))

			now := clientTestBase.Add(tc.after)
			third := startLogin(t, limiter, attemptThird, now)
			assert.Contains(t, limiter.clients, extractClientKey(attemptClient))
			assert.NotContains(t, limiter.clients, extractClientKey(attemptOther))

			_, refusal := limiter.Begin(t.Context(), attemptOther, now)
			require.NotNil(t, refusal, "every tracked client has an attempt in flight")
			assert.Equal(t, Refusal{RetryAfter: InFlightWait, InFlight: true}, *refusal)
			assert.Len(t, limiter.clients, 2)

			oldest.Fail(now)
			assert.Equal(t, tc.failures, limiter.clients[extractClientKey(attemptClient)].failures)
			third.Release()
			allowed, _ := tryLogin(limiter, attemptOther, now)
			assert.True(t, allowed)
		})
	}
}

// TestClockStepBackEndsTheWait spends the budget and moves the clock back a day.
//
// VALIDATES: the client is still refused, and for one window at most.
// PREVENTS: a clock correction that locks a client out for a day, or that gives
// it a fresh budget.
func TestClockStepBackEndsTheWait(t *testing.T) {
	limiter := NewDefault()
	spendBudget(limiter, attemptClient)
	stepped := clientTestBase.Add(-24 * time.Hour)
	allowed, wait := tryLogin(limiter, attemptClient, stepped)
	assert.False(t, allowed)
	assert.Equal(t, DefaultWindow, wait)
	allowed, _ = tryLogin(limiter, attemptClient, stepped.Add(DefaultWindow))
	assert.True(t, allowed)
}
