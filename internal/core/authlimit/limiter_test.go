// Design: docs/architecture/api/architecture.md -- refused-login rate limiter unit tests
// Related: limiter.go -- Limiter under test

package authlimit

import (
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// TestAuthLimiterFixedWindowEvictionAndRetryAfter verifies the fixed-window
// boundary (10 failures allowed, 11th rejected with accurate retryAfter),
// port-stripping IP bucketing across IPv4/IPv6/IPv4-mapped forms, successes
// not consuming budget, window reset on expiry, and bounded 4096-IP eviction.
//
// VALIDATES: AC-13 -- 10 failures allowed per IP per 1m window, 11th rejected
// with retryAfter, separate buckets per IP ignoring port, bounded 4096-entry
// map eviction, and successful logins consuming no failure budget.
// PREVENTS: brute-force attempts bypassing rate limits via ephemeral ports,
// premature blocking before 10 failures, successful logins starving the
// budget, or unbounded memory growth under rotating source IPs.
func TestAuthLimiterFixedWindowEvictionAndRetryAfter(t *testing.T) {
	base := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)

	t.Run("boundary 10 failures allowed, 11th rejected with retryAfter, resets after window", func(t *testing.T) {
		limiter := NewDefault()

		// Zero prior failures: allowed with zero retryAfter.
		allowed, retryAfter := limiter.Allow("198.51.100.10:10000", base)
		assert.True(t, allowed)
		assert.Zero(t, retryAfter)

		// 10 failures across distinct ephemeral ports on the same IP all pass Allow
		// before RecordFailure increments the count.
		for i := range DefaultMaxFailures {
			var addrBuf textbuf.Buffer
			addr := addrBuf.Str("198.51.100.10:").Int(int64(20000 + i)).String()
			now := base.Add(time.Duration(i) * time.Second)
			ok, wait := limiter.Allow(addr, now)
			require.True(t, ok, "attempt %d must be allowed before reaching %d failures", i+1, DefaultMaxFailures)
			assert.Zero(t, wait)
			limiter.RecordFailure(addr, now)
		}

		// 11th attempt within the same 1m window is rejected with remaining window time.
		checkTime := base.Add(15 * time.Second)
		allowed, retryAfter = limiter.Allow("198.51.100.10:55555", checkTime)
		assert.False(t, allowed, "11th attempt within 1m window must be rejected")
		assert.Equal(t, DefaultWindow-15*time.Second, retryAfter)

		// IPv4-mapped IPv6 form resolves to the same bucket.
		allowed, retryAfter = limiter.Allow("[::ffff:198.51.100.10]:60000", checkTime)
		assert.False(t, allowed, "IPv4-mapped IPv6 address must share the IPv4 bucket")
		assert.Equal(t, DefaultWindow-15*time.Second, retryAfter)

		// A different IP has its own independent bucket.
		allowed, retryAfter = limiter.Allow("198.51.100.11:55555", checkTime)
		assert.True(t, allowed, "distinct IP must not be affected by another IP's failures")
		assert.Zero(t, retryAfter)

		// IPv6 canonicalization shares one bucket across ports and textual forms.
		for i := range DefaultMaxFailures {
			var addrBuf textbuf.Buffer
			addr := addrBuf.Str("[2001:db8:0:0::1]:").Int(int64(30000 + i)).String()
			limiter.RecordFailure(addr, base)
		}
		allowed, retryAfter = limiter.Allow("[2001:db8::1]:44444", base.Add(20*time.Second))
		assert.False(t, allowed, "canonical IPv6 form must share bucket with expanded form")
		assert.Equal(t, DefaultWindow-20*time.Second, retryAfter)

		// At exact window expiry (base + 1m), the IP is allowed again.
		allowed, retryAfter = limiter.Allow("198.51.100.10:55555", base.Add(DefaultWindow))
		assert.True(t, allowed, "client must be allowed once the 1m fixed window expires")
		assert.Zero(t, retryAfter)
	})

	t.Run("successful logins do not consume failure budget", func(t *testing.T) {
		limiter := NewDefault()

		// Repeated Allow calls without RecordFailure (modeling successful logins)
		// never trigger a block.
		for i := range DefaultMaxFailures * 3 {
			ok, wait := limiter.Allow("203.0.113.5:1234", base.Add(time.Duration(i)*time.Millisecond))
			require.True(t, ok)
			assert.Zero(t, wait)
		}

		// Record 9 failures, interleave successful Allow calls, then 10th attempt still allowed.
		for range DefaultMaxFailures - 1 {
			ok, _ := limiter.Allow("203.0.113.5:1234", base)
			require.True(t, ok)
			limiter.RecordFailure("203.0.113.5:1234", base)
		}
		for range 5 {
			ok, wait := limiter.Allow("203.0.113.5:9999", base.Add(time.Second))
			require.True(t, ok, "successful logins must not consume the remaining failure slot")
			assert.Zero(t, wait)
		}
		limiter.RecordFailure("203.0.113.5:1234", base.Add(2*time.Second))
		ok, wait := limiter.Allow("203.0.113.5:1234", base.Add(3*time.Second))
		assert.False(t, ok, "11th attempt after 10 actual failures must be rejected")
		assert.Equal(t, DefaultWindow-3*time.Second, wait)
	})

	t.Run("bounded 4096-IP capacity evicts expired then oldest entry", func(t *testing.T) {
		limiter := NewDefault()
		ipFor := func(idx int) string {
			b2 := byte(idx / 256)
			b3 := byte(idx % 256)
			return netip.AddrFrom4([4]byte{10, 0, b2, b3}).String() + ":40000"
		}

		// Fill to exact capacity: 4096 distinct IPs.
		for i := range MaxTrackedClients {
			limiter.RecordFailure(ipFor(i), base)
		}
		assert.Len(t, limiter.clients, MaxTrackedClients)

		// Exhaust IP 0 so we can observe its deterministic eviction as the oldest entry.
		for range DefaultMaxFailures - 1 {
			limiter.RecordFailure(ipFor(0), base)
		}
		allowed, _ := limiter.Allow(ipFor(0), base.Add(time.Second))
		require.False(t, allowed, "IP 0 must be blocked before eviction")

		// 4097th distinct IP must evict the oldest entry (IP 0) and keep size == 4096.
		limiter.RecordFailure("192.0.2.250:40000", base.Add(time.Second))
		assert.Len(t, limiter.clients, MaxTrackedClients, "map size must never exceed MaxTrackedClients")

		// IP 0 was evicted, while IP 1 (second oldest) remains tracked.
		allowed, _ = limiter.Allow(ipFor(0), base.Add(2*time.Second))
		assert.True(t, allowed, "oldest entry (IP 0) must have been evicted on 4097th IP")
		_, ip1Present := limiter.clients[extractClientKey(ipFor(1))]
		assert.True(t, ip1Present, "non-oldest entry (IP 1) must remain retained")

		// After the original base-time window expires while 192.0.2.250 (recorded at base+1s)
		// is still active, inserting a new IP sweeps expired entries without evicting 192.0.2.250.
		afterExpiry := base.Add(DefaultWindow + 500*time.Millisecond)
		limiter.RecordFailure("192.0.2.251:40000", afterExpiry)
		assert.Len(t, limiter.clients, 2, "expired entries must be swept before evicting active entries")
	})
}
