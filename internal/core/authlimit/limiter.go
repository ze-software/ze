// Design: docs/architecture/api/architecture.md -- shared refused-login rate limiter
// Detail: wait.go -- the queue of attempts that wait for a slot
// Related: report.go -- Limiter.LogRefusal, the log line of a refusal

// Package authlimit limits refused logins: a fixed window per client, with
// bounded memory. A client is one IPv4 address, also when a NAT64 translator
// carries it, or one IPv6 /64 (extractClientKey).
package authlimit

import (
	"context"
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultMaxFailures is the maximum number of refused logins allowed per
	// client within DefaultWindow before subsequent attempts are rejected.
	DefaultMaxFailures = 10

	// DefaultWindow is the fixed window duration over which refused logins are
	// counted for a client.
	DefaultWindow = time.Minute

	// MaxTrackedClients bounds the number of distinct clients retained in
	// memory at one time so an attacker rotating source addresses cannot cause
	// unbounded map growth.
	MaxTrackedClients = 4096

	// InFlightWait is the wait a refusal reports when the slots are held by
	// attempts still being checked. Nothing says when a check ends, and most
	// end well inside a second, so the client is asked to come back soon rather
	// than after a whole window.
	InFlightWait = time.Second
)

// clientBucket is one client's budget. The limiter holds one while the client
// has refused logins in its window or attempts in flight, and until another
// client needs its place once a refusal of the client was logged. It never
// evicts one with attempts in flight.
type clientBucket struct {
	key         string
	windowStart time.Time // when failures began to count; no meaning while failures is 0
	failures    int       // refused logins of this window
	inFlight    int       // attempts started and not finished, each holding a slot
	seq         uint64
	// waiters are the attempts that wait for a slot, oldest first. There are
	// some only while the budget is full and not spent, so an attempt is in
	// flight too.
	waiters []*waiter
	line    refusalLine // the client's last LogRefusal line
}

// Limiter limits refused logins per client over a fixed time window.
//
// An attempt takes a slot of the client's budget before its credential is
// checked (Begin), and keeps the slot only if the credential is refused
// (Attempt.Fail). Refused logins and attempts in flight together never pass the
// budget, so attempts that overlap cannot check more credentials than attempts
// made one after the other. A successful login gives its slot back, to the
// client's oldest waiting attempt when one waits.
//
// Safe for concurrent use.
type Limiter struct {
	mu          sync.Mutex
	maxFailures int
	window      time.Duration
	maxClients  int
	seq         uint64
	clients     map[string]*clientBucket
	waiting     int         // waiters of every client together
	untracked   refusalLine // the last LogRefusal line of any client not in clients
	remoteOnly  bool        // loopback clients are never limited (NewRemoteOnly)
}

// ipv6ClientBits is the prefix length that names one IPv6 client: the /64 a
// host picks its own addresses from.
const ipv6ClientBits = 64

// nat64Prefix is the well-known prefix of a NAT64 translator (RFC 6052 Section
// 2.1). The last 32 bits of an address inside it are the client's IPv4 address,
// so the whole IPv4 Internet shares one /64 there.
var nat64Prefix = netip.MustParsePrefix("64:ff9b::/96")

// NewRemoteOnly creates a NewDefault limiter that never limits a loopback
// client. Every process of the router and every tunnel into it shares the
// loopback address, and `ze cli` itself logs in over it, so limiting that one
// address would let any local process keep the operator out.
//
// gNMI and the looking glass use NewDefault and limit loopback like any other
// address (docs/guide/authentication.md). No reason for that is recorded.
func NewRemoteOnly() *Limiter {
	limiter := NewDefault()
	limiter.remoteOnly = true
	return limiter
}

// New creates a Limiter with the supplied failure budget, window duration, and
// maximum tracked client count. Non-positive values fall back to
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

// Refusal says why an attempt may not start and how long the client is asked
// to wait.
type Refusal struct {
	// RetryAfter is the time left of the client's window when its refused
	// logins spent the budget, and InFlightWait when InFlight is set.
	RetryAfter time.Duration
	// InFlight reports that attempts still being checked hold the slots, and
	// that none of them made room while this one waited.
	InFlight bool
}

// Problem names the refusal in an operator's words. login names what was tried,
// for example "login" or "gNMI login".
func (r *Refusal) Problem(login string) string {
	if r.InFlight {
		return "too many " + login + " attempts at once"
	}
	return "too many failed " + login + " attempts"
}

// Attempt is one login attempt that holds a slot of its client's budget. The
// caller MUST defer Release as soon as Begin returns it, and calls Fail when
// the credential is refused. The first of the two calls decides, and every
// later call does nothing, so the deferred Release also covers a panic, a
// canceled request and a check that could not answer.
//
// Safe for concurrent use.
type Attempt struct {
	limiter  *Limiter // nil for a client the limiter exempts, which holds no slot
	bucket   *clientBucket
	finished bool // guarded by limiter.mu
}

// Begin starts one login attempt of remoteAddr at now, before its credential is
// checked. It returns the attempt, or a refusal and no attempt.
//
// A client whose refused logins spent its budget is refused at once. When
// attempts in flight fill the rest of the budget, Begin blocks until one of
// them gives its slot to this attempt, and refuses once ctx ends or slotWait
// passes. It refuses at once when too many attempts wait already
// (maxClientWaiters, maxWaiters).
//
// A new client is also refused at once when the table is full of clients with
// attempts in flight: none of them may be forgotten, and the table may not grow.
//
// ctx MUST be non-nil.
func (l *Limiter) Begin(ctx context.Context, remoteAddr string, now time.Time) (*Attempt, *Refusal) {
	if now.IsZero() {
		now = time.Now()
	}
	key := extractClientKey(remoteAddr)
	if l.exempts(key) {
		return &Attempt{}, nil
	}
	return l.await(ctx, l.enter(key, now), now)
}

// enter answers the client's attempt at now, or queues it for a slot.
func (l *Limiter) enter(key string, now time.Time) *waiter {
	l.mu.Lock()
	defer l.mu.Unlock()

	w := &waiter{answered: make(chan struct{})}
	bucket, known := l.clients[key]
	if !known {
		if len(l.clients) >= l.maxClients {
			l.evictLocked(now)
		}
		if len(l.clients) >= l.maxClients {
			w.refuse(&Refusal{RetryAfter: InFlightWait, InFlight: true})
			return w
		}
		bucket = &clientBucket{key: key}
		l.clients[key] = bucket
	}
	w.bucket = bucket
	l.rollLocked(bucket, now)
	if bucket.failures >= l.maxFailures {
		w.refuse(l.spentLocked(bucket, now))
		return w
	}
	l.queueLocked(w)
	return w
}

// spentLocked is the refusal of a client whose refused logins spent its budget.
// Caller holds l.mu and has brought the window to now.
func (l *Limiter) spentLocked(bucket *clientBucket, now time.Time) *Refusal {
	return &Refusal{RetryAfter: l.window - now.Sub(bucket.windowStart)}
}

// Fail records that the credential was refused at now, the time of the refusal
// and not of the attempt's start. The attempt's slot becomes a refused login of
// the client's window. The one that spends the budget also refuses every
// attempt of the client that waits.
func (a *Attempt) Fail(now time.Time) {
	if a.limiter == nil {
		return
	}
	if now.IsZero() {
		now = time.Now()
	}
	l := a.limiter
	l.mu.Lock()
	defer l.mu.Unlock()
	if !a.finishLocked() {
		return
	}
	l.rollLocked(a.bucket, now)
	if a.bucket.failures == 0 {
		l.seq++
		a.bucket.windowStart = now
		a.bucket.seq = l.seq
	}
	a.bucket.failures++
	if a.bucket.failures >= l.maxFailures {
		l.refuseWaitersLocked(a.bucket, now)
		return
	}
	// This slot stays taken. A window that ended just now freed others.
	l.grantLocked(a.bucket)
}

// Release gives the attempt's slot back and counts nothing. It does nothing
// once the attempt is finished.
func (a *Attempt) Release() {
	if a.limiter == nil {
		return
	}
	l := a.limiter
	l.mu.Lock()
	defer l.mu.Unlock()
	if !a.finishLocked() {
		return
	}
	l.grantLocked(a.bucket)
	if a.bucket.inFlight > 0 {
		return
	}
	if a.bucket.failures > 0 {
		return
	}
	// A line keeps its window and its count until evictLocked needs the place.
	if !a.bucket.line.writtenAt.IsZero() {
		return
	}
	delete(l.clients, a.bucket.key)
}

// finishLocked takes the attempt out of flight and reports whether this call
// did it. Caller holds limiter.mu.
func (a *Attempt) finishLocked() bool {
	if a.finished {
		return false
	}
	a.finished = true
	a.bucket.inFlight--
	return true
}

// rollLocked brings the client's window to now. An expired window forgets its
// refused logins and keeps the attempts in flight.
//
// A time before the window began is a clock that stepped back, or two callers
// that read the clock in one order and took the lock in the other. The window
// then begins at that time and keeps its refused logins: the client gets no
// fresh budget, and it never waits longer than one window.
func (l *Limiter) rollLocked(bucket *clientBucket, now time.Time) {
	if bucket.failures == 0 {
		return
	}
	if now.Before(bucket.windowStart) {
		bucket.windowStart = now
		return
	}
	if now.Sub(bucket.windowStart) >= l.window {
		bucket.failures = 0
	}
}

// evictLocked makes room in l.clients by purging expired entries first and, if
// the map is still at capacity, removing the oldest entry (earliest
// windowStart, tie-broken by insertion order). An entry with attempts in flight
// is never removed, so no room may be left when every entry has some.
func (l *Limiter) evictLocked(now time.Time) {
	for k, b := range l.clients {
		if b.inFlight > 0 {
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
		if b.inFlight > 0 {
			continue
		}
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
//
// An IPv6 client is keyed by its /64, because a host chooses its own address
// inside that prefix: one bucket per address would give it a fresh failure
// budget with every address it takes. A link-local address keeps its full form
// and zone, since every host of a link shares fe80::/64. An address a NAT64
// translator made is keyed by the IPv4 address inside it.
func extractClientKey(remoteAddr string) string {
	raw := strings.TrimSpace(remoteAddr)
	if host, _, err := net.SplitHostPort(raw); err == nil {
		raw = host
	}
	raw = strings.TrimPrefix(raw, "[")
	raw = strings.TrimSuffix(raw, "]")
	addr, err := netip.ParseAddr(raw)
	if err != nil {
		return raw
	}
	addr = addr.Unmap()
	if addr.Is4() {
		return addr.String()
	}
	if addr.IsLoopback() {
		return addr.String()
	}
	if addr.IsLinkLocalUnicast() {
		return addr.String()
	}
	addr = addr.WithZone("")
	if nat64Prefix.Contains(addr) {
		octets := addr.As16()
		client := netip.AddrFrom4([4]byte(octets[12:]))
		// exempts leaves a loopback key unlimited, and no translator makes this
		// address from a real client, so it stays in the shared /64.
		if !client.IsLoopback() {
			return client.String()
		}
	}
	return netip.PrefixFrom(addr, ipv6ClientBits).Masked().String()
}

// exempts reports whether this limiter leaves the client at key unlimited.
func (l *Limiter) exempts(key string) bool {
	if !l.remoteOnly {
		return false
	}
	addr, err := netip.ParseAddr(key)
	if err != nil {
		return false
	}
	return addr.IsLoopback()
}
