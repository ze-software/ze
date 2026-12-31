// Design: docs/architecture/aaa-tacacs.md -- long-lived authorization right cache for streams
// Related: login_profiles.go -- SetAcceptedLocalUsers and SetAcceptedLoginSets

package aaa

import (
	"sync"
	"sync/atomic"
	"time"
)

// StandingRightMaxAge is how long a positive StandingRight decision stays cached
// before the underlying authorizer is asked again.
const StandingRightMaxAge = 5 * time.Minute

// loginChanges counts transitions of accepted local identities or installed AAA
// bundles. Setters never move this counter: callers advance it only after both
// setters and the accepted identity/bundle store complete.
var loginChanges atomic.Uint64

// LoginChangeCount returns the current monotonic login/bundle change counter.
func LoginChangeCount() uint64 {
	return loginChanges.Load()
}

// NotifyLoginChanged increments and returns the monotonic login/bundle change
// counter after a new identity or AAA bundle is stored.
func NotifyLoginChanged() uint64 {
	return loginChanges.Add(1)
}

// StandingRight caches one command authorization decision across repeated
// checks on a long-lived stream, asking the authorizer directly (and never the
// command dispatcher, so it writes no accounting record) at open, whenever
// LoginChangeCount moves, or when StandingRightMaxAge passes. A refusal is
// final for the lifetime of the StandingRight.
//
// Safe for concurrent use.
type StandingRight struct {
	authorizer Authorizer
	username   string
	remoteAddr string
	command    string
	isReadOnly bool
	now        func() time.Time

	mu         sync.Mutex
	checked    bool
	allowed    bool
	refused    bool
	loginCount uint64
	checkedAt  time.Time
}

// NewStandingRight constructs a StandingRight evaluated against time.Now.
func NewStandingRight(authorizer Authorizer, username, remoteAddr, command string, isReadOnly bool) *StandingRight {
	return NewStandingRightWithClock(authorizer, username, remoteAddr, command, isReadOnly, time.Now)
}

// NewStandingRightWithClock constructs a StandingRight using now as its clock.
func NewStandingRightWithClock(authorizer Authorizer, username, remoteAddr, command string, isReadOnly bool, now func() time.Time) *StandingRight {
	if now == nil {
		now = time.Now
	}
	return &StandingRight{
		authorizer: authorizer,
		username:   username,
		remoteAddr: remoteAddr,
		command:    command,
		isReadOnly: isReadOnly,
		now:        now,
	}
}

// Check reports whether the command right still holds. Once refused (or if
// authorizer refuses), subsequent calls return false without asking again.
func (r *StandingRight) Check() bool {
	if r == nil {
		return false
	}

	r.mu.Lock()
	// refuse-by-default: guards StandingRight.Check -- once refused, never re-ask or allow again.
	if r.refused {
		r.mu.Unlock()
		return false
	}
	countBefore := LoginChangeCount()
	now := r.now()
	if r.checked && r.loginCount == countBefore && now.Sub(r.checkedAt) < StandingRightMaxAge {
		allowed := r.allowed
		r.mu.Unlock()
		return allowed
	}
	authorizer := r.authorizer
	username := r.username
	remoteAddr := r.remoteAddr
	command := r.command
	isReadOnly := r.isReadOnly
	clockFn := r.now
	r.mu.Unlock()

	allowed := true
	if authorizer != nil {
		allowed = authorizer.Authorize(username, remoteAddr, command, isReadOnly)
	}

	checkedAt := clockFn()

	r.mu.Lock()
	defer r.mu.Unlock()

	// refuse-by-default: guards StandingRight.Check -- preserve concurrent terminal refusal.
	if r.refused {
		return false
	}
	r.checked = true
	r.loginCount = countBefore
	r.checkedAt = checkedAt
	r.allowed = allowed
	if !allowed {
		r.refused = true
	}
	return allowed
}
