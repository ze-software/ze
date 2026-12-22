// Design: docs/architecture/behavior/fsm.md -- the Open Wait Timer and the Hold Timer.
// Related: timer.go -- ResetHoldTimer
// RFC: standards/rfc/short/rfc4271.md -- Section 8.2.2
package fsm

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/test/sim"
)

// TestResetHoldTimerStopsTheOpenWaitAtHoldTimeZero negotiates a hold time of zero
// while the timer that guards the wait for the OPEN still runs.
//
// RFC 4271 Section 8.2.2: "If the negotiated hold time value is zero, then the
// HoldTimer and KeepaliveTimer are not started."
//
// VALIDATES: the reset stops the timer, and it never fires. A nonzero hold time
// starts it again for the negotiated value.
// PREVENTS: a session without hold timer that closes with Hold Timer Expired two
// minutes after its connection opened.
// MUTATION: return from ResetHoldTimer at hold time zero without stopping it.
func TestResetHoldTimerStopsTheOpenWaitAtHoldTimeZero(t *testing.T) {
	const openWait = 120 * time.Second
	for _, tc := range []struct {
		name       string
		negotiated time.Duration
		running    bool
		fired      int
	}{
		{"zero", 0, false, 0},
		{"nonzero", 90 * time.Second, true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fc := sim.NewFakeClock(time.Now())
			timers := NewTimers()
			timers.SetClock(fc)
			t.Cleanup(timers.StopAll)
			fired := 0
			timers.OnHoldTimerExpires(func() { fired++ })
			timers.SetHoldTime(openWait)
			timers.StartHoldTimer()
			fc.Add(time.Second)

			timers.SetHoldTime(tc.negotiated)
			timers.ResetHoldTimer()
			require.Equal(t, tc.running, timers.IsHoldTimerRunning())
			fc.Add(openWait)
			require.Equal(t, tc.fired, fired)
		})
	}
}
