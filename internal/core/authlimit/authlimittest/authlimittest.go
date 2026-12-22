// Design: docs/architecture/api/architecture.md -- shared refused-login rate limiter
// Related: ../limiter.go -- Limiter.Begin, whose use at each login surface these helpers prove

// Package authlimittest proves that a login surface takes its slot of the
// refused-login budget before it checks a credential.
//
// It is for tests only, and nothing in a shipped program imports it.
package authlimittest

import (
	"sync"
	"testing"

	"github.com/ze-software/ze/internal/core/authlimit"
)

// overlappingLogins is how many logins Overlap starts at once.
const overlappingLogins = 3 * authlimit.DefaultMaxFailures

// Gate is a credential check that does not end until the gate opens. Safe for
// concurrent use.
type Gate struct {
	entered chan struct{}
	opened  chan struct{}
	open    func()
}

// NewGate answers a closed gate. The end of the test opens it, so a failed test
// leaves no login waiting.
func NewGate(t testing.TB) *Gate {
	gate := &Gate{
		entered: make(chan struct{}, overlappingLogins),
		opened:  make(chan struct{}),
	}
	gate.open = sync.OnceFunc(func() { close(gate.opened) })
	t.Cleanup(gate.open)
	return gate
}

// Check stands in for the credential check of a surface: it reports that a
// credential reached the check, and returns once the gate opens. The caller
// then refuses the credential.
func (g *Gate) Check() {
	g.entered <- struct{}{}
	<-g.opened
}

// answerLogin makes one login and sends its answer. It ends when login does,
// and login waits for nothing but the gate, which the end of the test opens.
func answerLogin(login func() bool, answers chan<- bool) { answers <- login() }

// Overlap starts more logins at once than the budget holds, and fails the test
// unless exactly the budget reaches the check behind gate while every other one
// is limited. Once it returns, the budget is spent by refused logins.
//
// login makes one login of one client, whose credential gate then refuses, and
// reports whether it was answered as limited.
func Overlap(t testing.TB, gate *Gate, login func() (limited bool)) {
	t.Helper()
	answers := make(chan bool, overlappingLogins)
	for range overlappingLogins {
		go answerLogin(login, answers)
	}

	checked, limited := 0, 0
	for checked+limited < overlappingLogins {
		select {
		case <-gate.entered:
			checked++
		case wasLimited := <-answers:
			if !wasLimited {
				t.Fatal("a login was answered before its credential was checked, and not as limited")
			}
			limited++
		}
		if checked > authlimit.DefaultMaxFailures {
			t.Fatalf("%d credentials are checked at once, want no more than the budget of %d",
				checked, authlimit.DefaultMaxFailures)
		}
	}
	if checked != authlimit.DefaultMaxFailures {
		t.Fatalf("%d credentials were checked, want the whole budget of %d", checked, authlimit.DefaultMaxFailures)
	}

	gate.open()
	for range checked {
		if wasLimited := <-answers; wasLimited {
			t.Fatal("a login whose credential was checked was answered as limited")
		}
	}
	if !login() {
		t.Fatal("the refused logins that overlapped did not spend the budget")
	}
}
