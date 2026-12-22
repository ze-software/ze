// Design: docs/architecture/api/architecture.md -- shared refused-login rate limiter
// Related: authlimittest/authlimittest.go -- the overlapping logins

package authlimit_test

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/ze-software/ze/internal/core/authlimit"
	"github.com/ze-software/ze/internal/core/authlimit/authlimittest"
)

// TestOverlappingLoginsStayWithinTheBudget runs concurrent logins against a
// check that blocks.
//
// VALIDATES: exactly the budget is checked, whatever overlaps.
// PREVENTS: a budget of 10 a minute that is 10 and whatever is in flight.
func TestOverlappingLoginsStayWithinTheBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limiter := authlimit.NewDefault()
		gate := authlimittest.NewGate(t)
		authlimittest.Overlap(t, gate, func() bool {
			attempt, refusal := limiter.Begin(t.Context(), "192.0.2.10:4000", time.Now())
			if refusal != nil {
				return true
			}
			defer attempt.Release()
			gate.Check()
			attempt.Fail(time.Now())
			return false
		})
	})
}
