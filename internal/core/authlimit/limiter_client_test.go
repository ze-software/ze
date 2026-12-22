// Design: docs/architecture/api/architecture.md -- shared refused-login rate limiter
// Related: limiter.go -- extractClientKey, NewRemoteOnly

package authlimit

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

var clientTestBase = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

// tryLogin starts a login of remote at now and gives its slot back, as an
// accepted login does. It answers whether the login may start, and the wait it
// is asked for otherwise.
func tryLogin(limiter *Limiter, remote string, now time.Time) (bool, time.Duration) {
	attempt, refusal := limiter.Begin(context.Background(), remote, now)
	if refusal != nil {
		return false, refusal.RetryAfter
	}
	attempt.Release()
	return true, 0
}

// refuseLogin makes one login of remote whose credential is refused at now.
func refuseLogin(limiter *Limiter, remote string, now time.Time) {
	if attempt, refusal := limiter.Begin(context.Background(), remote, now); refusal == nil {
		attempt.Fail(now)
	}
}

// spendBudget records a whole window's refusals from remote.
func spendBudget(limiter *Limiter, remote string) {
	for range DefaultMaxFailures {
		refuseLogin(limiter, remote, clientTestBase)
	}
}

// TestIPv6ClientIsItsPrefix spends the budget from one address and asks for
// another of the same /64, of the next /64, and of a link-local neighbor.
//
// VALIDATES: one IPv6 host has one budget whichever address it takes, and two
// hosts of one link stay apart.
// PREVENTS: a fresh budget with every address inside the host's own prefix.
func TestIPv6ClientIsItsPrefix(t *testing.T) {
	limiter := NewDefault()
	spendBudget(limiter, "[2001:db8:0:1::1]:4000")
	allowed, _ := tryLogin(limiter, "[2001:db8:0:1:ffff::9]:5000", clientTestBase)
	assert.False(t, allowed, "another address of the same /64 is the same client")
	allowed, _ = tryLogin(limiter, "[2001:db8:0:2::1]:4000", clientTestBase)
	assert.True(t, allowed, "the next /64 is another client")

	spendBudget(limiter, "[fe80::1%eth0]:4000")
	allowed, _ = tryLogin(limiter, "[fe80::1%eth0]:5000", clientTestBase)
	assert.False(t, allowed)
	allowed, _ = tryLogin(limiter, "[fe80::2%eth0]:4000", clientTestBase)
	assert.True(t, allowed, "every host of a link shares fe80::/64")
	allowed, _ = tryLogin(limiter, "[fe80::1%eth1]:4000", clientTestBase)
	assert.True(t, allowed, "the same link-local address on another link is another host")
}

// TestRemoteOnlyNeverLimitsLoopback spends the budget from each form of the
// loopback address and from a remote one.
//
// VALIDATES: NewRemoteOnly limits remote clients alone, and NewDefault limits
// both.
// PREVENTS: one local process keeping every local login out.
func TestRemoteOnlyNeverLimitsLoopback(t *testing.T) {
	for _, remote := range []string{"127.0.0.1:4000", "[::1]:4000", "[::ffff:127.0.0.1]:4000"} {
		limiter := NewRemoteOnly()
		spendBudget(limiter, remote)
		allowed, _ := tryLogin(limiter, remote, clientTestBase)
		assert.True(t, allowed, remote)

		strict := NewDefault()
		spendBudget(strict, remote)
		allowed, _ = tryLogin(strict, remote, clientTestBase)
		assert.False(t, allowed, remote)
	}
	limiter := NewRemoteOnly()
	spendBudget(limiter, "192.0.2.1:4000")
	allowed, wait := tryLogin(limiter, "192.0.2.1:5000", clientTestBase)
	assert.False(t, allowed)
	assert.Equal(t, DefaultWindow, wait)
}
