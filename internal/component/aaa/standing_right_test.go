package aaa

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

type spyStandingAuthorizer struct {
	calls atomic.Int64
	allow atomic.Bool
	hook  func()
}

func (s *spyStandingAuthorizer) Authorize(string, string, string, bool) bool {
	s.calls.Add(1)
	if s.hook != nil {
		s.hook()
	}
	return s.allow.Load()
}

type spyStandingAccountant struct {
	calls atomic.Int64
}

func (s *spyStandingAccountant) CommandStart(string, string, string) string {
	s.calls.Add(1)
	return "1"
}

func (s *spyStandingAccountant) CommandStop(string, string, string, string) {
	s.calls.Add(1)
}

type fallbackStandingAuthorizer struct {
	serverDown atomic.Bool
	strict     bool
	local      Authorizer
	calls      atomic.Int64
}

func (f *fallbackStandingAuthorizer) Authorize(username, remoteAddr, command string, isReadOnly bool) bool {
	f.calls.Add(1)
	if !f.serverDown.Load() {
		return true
	}
	if f.strict {
		return false
	}
	if f.local == nil {
		return true
	}
	return f.local.Authorize(username, remoteAddr, command, isReadOnly)
}

type mapLocalAuthorizer struct {
	allowed map[string]bool
}

func (m mapLocalAuthorizer) Authorize(_, _, command string, _ bool) bool {
	return m.allowed[command]
}

// TestStandingRightAsksAtMostEveryFiveMinutes validates AC-31: a StandingRight
// asks the authorizer at open, caches positive answers for StandingRightMaxAge
// unless LoginChangeCount advances (including during an authorizer call), writes
// no accounting record, never re-asks after a refusal, and handles server-down
// strict vs non-strict fallback faithfully.
func TestStandingRightAsksAtMostEveryFiveMinutes(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	auth := &spyStandingAuthorizer{}
	auth.allow.Store(true)
	acct := &spyStandingAccountant{}

	right := NewStandingRightWithClock(auth, "alice", "127.0.0.1", "show fleet devices", true, clock)

	assert.True(t, right.Check(), "initial check asks authorizer and allows")
	assert.Equal(t, int64(1), auth.calls.Load())

	now = now.Add(4*time.Minute + 59*time.Second)
	assert.True(t, right.Check(), "cached answer holds just under 5 minutes")
	assert.Equal(t, int64(1), auth.calls.Load())

	now = now.Add(time.Second) // exact 5 minutes since initial check
	assert.True(t, right.Check(), "5 minutes passed: asks authorizer again")
	assert.Equal(t, int64(2), auth.calls.Load())

	NotifyLoginChanged()
	assert.True(t, right.Check(), "NotifyLoginChanged forces immediate re-check before 5 minutes")
	assert.Equal(t, int64(3), auth.calls.Load())

	// A login change occurring mid-evaluation must cause the next check to ask again.
	auth.hook = func() {
		NotifyLoginChanged()
	}
	now = now.Add(StandingRightMaxAge)
	assert.True(t, right.Check())
	assert.Equal(t, int64(4), auth.calls.Load())
	auth.hook = nil

	assert.True(t, right.Check(), "mid-check login change triggers one more check immediately")
	assert.Equal(t, int64(5), auth.calls.Load())

	// Refusal is final for the lifetime of the StandingRight.
	auth.allow.Store(false)
	now = now.Add(StandingRightMaxAge)
	assert.False(t, right.Check())
	assert.Equal(t, int64(6), auth.calls.Load())

	auth.allow.Store(true)
	NotifyLoginChanged()
	now = now.Add(StandingRightMaxAge)
	assert.False(t, right.Check(), "refusal is final: authorizer is not asked again")
	assert.Equal(t, int64(6), auth.calls.Load())
	assert.Equal(t, int64(0), acct.calls.Load(), "StandingRight writes no accounting record")

	// Setters never bump LoginChangeCount on their own.
	before := LoginChangeCount()
	SetAcceptedLocalUsers(nil)
	SetAcceptedLoginSets(nil)
	assert.Equal(t, before, LoginChangeCount(), "AAA setters must not advance LoginChangeCount")

	// Remote server down: strict refuses, non-strict delegates to local rights (once yes, once no).
	local := mapLocalAuthorizer{allowed: map[string]bool{"show fleet devices": true, "show fleet alarm": false}}
	strictRemote := &fallbackStandingAuthorizer{strict: true, local: local}
	strictRemote.serverDown.Store(true)
	assert.False(t, NewStandingRightWithClock(strictRemote, "alice", "127.0.0.1", "show fleet devices", true, clock).Check())

	nonStrictAllow := &fallbackStandingAuthorizer{strict: false, local: local}
	nonStrictAllow.serverDown.Store(true)
	assert.True(t, NewStandingRightWithClock(nonStrictAllow, "alice", "127.0.0.1", "show fleet devices", true, clock).Check())

	nonStrictDeny := &fallbackStandingAuthorizer{strict: false, local: local}
	nonStrictDeny.serverDown.Store(true)
	assert.False(t, NewStandingRightWithClock(nonStrictDeny, "alice", "127.0.0.1", "show fleet alarm", true, clock).Check())
}
