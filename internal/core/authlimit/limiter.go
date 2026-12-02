// Design: docs/architecture/api/architecture.md -- shared refused-login rate limiter

// Package authlimit provides a stdlib-only, fixed-window refused-login rate
// limiter keyed by client IP address with bounded memory.
package authlimit

import (
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultMaxFailures is the maximum number of refused logins allowed per
	// client IP within DefaultWindow before subsequent attempts are rejected.
	DefaultMaxFailures = 10

	// DefaultWindow is the fixed window duration over which refused logins are
	// counted for a client IP.
	DefaultWindow = time.Minute

	// MaxTrackedClients bounds the number of distinct client IPs retained in
	// memory at one time so an attacker rotating source addresses cannot cause
	// unbounded map growth.
	MaxTrackedClients = 4096
)

type clientBucket struct {
	windowStart time.Time
	failures    int
	seq         uint64
}

// Limiter tracks refused login attempts per client IP over a fixed time window
// with bounded memory. Callers invoke Allow before running authentication and
// RecordFailure only when a login attempt is refused; successful logins do not
// consume failure budget.
//
// Safe for concurrent use.
type Limiter struct {
	mu          sync.Mutex
	maxFailures int
	window      time.Duration
	maxClients  int
	seq         uint64
	clients     map[string]*clientBucket
}

// New creates a Limiter with the supplied failure budget, window duration, and
// maximum tracked client IP count. Non-positive values fall back to
// DefaultMaxFailures, DefaultWindow, and MaxTrackedClients respectively.
func New(maxFailures int, window time.Duration, maxClients int) *Limiter {
	if maxFailures <= 0 {
		maxFailures = DefaultMaxFailures
	}
	if window <= 0 {
		window = DefaultWindow
	}
	if maxClients <= 0 {
		maxClients = MaxTrackedClients
	}
	return &Limiter{
		maxFailures: maxFailures,
		window:      window,
		maxClients:  maxClients,
		clients:     make(map[string]*clientBucket),
	}
}

// NewDefault creates a Limiter using DefaultMaxFailures, DefaultWindow, and
// MaxTrackedClients.
func NewDefault() *Limiter {
	return New(DefaultMaxFailures, DefaultWindow, MaxTrackedClients)
}

// Allow reports whether remoteAddr may attempt authentication at now.
// When blocked, Allow returns false and the remaining duration until the
// current fixed window expires.
func (l *Limiter) Allow(remoteAddr string, now time.Time) (bool, time.Duration) {
	if now.IsZero() {
		now = time.Now()
	}
	key := extractClientKey(remoteAddr)

	l.mu.Lock()
	defer l.mu.Unlock()

	if bucket, ok := l.clients[key]; ok {
		if now.Before(bucket.windowStart) {
			delete(l.clients, key)
			return true, 0
		}
		elapsed := now.Sub(bucket.windowStart)
		if elapsed >= l.window {
			delete(l.clients, key)
			return true, 0
		}
		if bucket.failures >= l.maxFailures {
			return false, l.window - elapsed
		}
	}
	return true, 0
}

// RecordFailure records one refused authentication attempt for remoteAddr at
// now. Expired buckets start a fresh window; when the client table reaches its
// capacity bound, expired entries are swept first and the oldest active entry
// is evicted so memory remains bounded.
func (l *Limiter) RecordFailure(remoteAddr string, now time.Time) {
	if now.IsZero() {
		now = time.Now()
	}
	key := extractClientKey(remoteAddr)

	l.mu.Lock()
	defer l.mu.Unlock()

	if bucket, ok := l.clients[key]; ok {
		if now.Before(bucket.windowStart) {
			l.seq++
			bucket.windowStart = now
			bucket.failures = 1
			bucket.seq = l.seq
			return
		}
		if now.Sub(bucket.windowStart) >= l.window {
			l.seq++
			bucket.windowStart = now
			bucket.failures = 1
			bucket.seq = l.seq
			return
		}
		bucket.failures++
		return
	}

	if len(l.clients) >= l.maxClients {
		l.evictLocked(now)
	}
	l.seq++
	l.clients[key] = &clientBucket{
		windowStart: now,
		failures:    1,
		seq:         l.seq,
	}
}

// evictLocked frees at least one slot in l.clients by purging expired entries
// first and, if the map is still at capacity, removing the oldest active entry
// (earliest windowStart, tie-broken by insertion order).
func (l *Limiter) evictLocked(now time.Time) {
	for k, b := range l.clients {
		if now.Before(b.windowStart) {
			continue
		}
		if now.Sub(b.windowStart) >= l.window {
			delete(l.clients, k)
		}
	}
	if len(l.clients) < l.maxClients {
		return
	}

	var oldestKey string
	var oldest *clientBucket
	for k, b := range l.clients {
		if oldest == nil {
			oldestKey = k
			oldest = b
			continue
		}
		if b.windowStart.Before(oldest.windowStart) {
			oldestKey = k
			oldest = b
			continue
		}
		if b.windowStart.Equal(oldest.windowStart) {
			if b.seq < oldest.seq {
				oldestKey = k
				oldest = b
			}
		}
	}
	if oldest != nil {
		delete(l.clients, oldestKey)
	}
}

// extractClientKey normalizes remoteAddr to a canonical host IP string,
// stripping any ephemeral port so repeated connections from one host share one
// failure bucket.
func extractClientKey(remoteAddr string) string {
	raw := strings.TrimSpace(remoteAddr)
	if host, _, err := net.SplitHostPort(raw); err == nil {
		raw = host
	}
	raw = strings.TrimPrefix(raw, "[")
	raw = strings.TrimSuffix(raw, "]")
	if addr, err := netip.ParseAddr(raw); err == nil {
		return addr.Unmap().String()
	}
	return raw
}
