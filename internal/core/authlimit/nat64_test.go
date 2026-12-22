// Design: docs/architecture/api/architecture.md -- shared refused-login rate limiter
// Related: limiter.go -- extractClientKey

package authlimit

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestNAT64ClientIsItsIPv4Address spends the budget from one address a NAT64
// translator made and asks for another.
//
// VALIDATES: each IPv4 client behind the translator has its own budget, shared
// with the same address reached over IPv4, and a prefix beside 64:ff9b::/96
// keeps the /64 rule.
// PREVENTS: one IPv4 client locking out every other one behind the translator.
func TestNAT64ClientIsItsIPv4Address(t *testing.T) {
	limiter := NewDefault()
	spendBudget(limiter, "[64:ff9b::192.0.2.10]:4000")
	allowed, _ := tryLogin(limiter, "[64:ff9b::192.0.2.10]:5000", clientTestBase)
	assert.False(t, allowed)
	allowed, _ = tryLogin(limiter, "192.0.2.10:5000", clientTestBase)
	assert.False(t, allowed, "the same client over IPv4")
	allowed, _ = tryLogin(limiter, "[64:ff9b::192.0.2.11]:4000", clientTestBase)
	assert.True(t, allowed, "another IPv4 client")

	spendBudget(limiter, "[64:ff9b:1::1]:4000")
	allowed, _ = tryLogin(limiter, "[64:ff9b:1::2]:4000", clientTestBase)
	assert.False(t, allowed, "64:ff9b:1::/48 is not the well-known prefix")
}

// TestNAT64LoopbackIsLimited logs in from a NAT64 address that holds a loopback
// address.
//
// VALIDATES: it is limited where loopback is not.
// PREVENTS: a remote client that writes 127.0.0.1 into its address escaping the
// limit.
func TestNAT64LoopbackIsLimited(t *testing.T) {
	const remote = "[64:ff9b::127.0.0.1]:4000"
	limiter := NewRemoteOnly()
	spendBudget(limiter, remote)
	allowed, _ := tryLogin(limiter, remote, clientTestBase)
	assert.False(t, allowed)
}
