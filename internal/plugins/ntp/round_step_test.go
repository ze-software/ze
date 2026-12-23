// VALIDATES: a step of the system clock by another program, after one server
// replied and before the round ends, changes neither the time Ze sets nor the time
// it trusts and saves. Method: the worker runs one round with three servers, and the
// clock is stepped while the second one is silent.
// PREVENTS: an offset measured before the step being added to a clock read after
// it.

package ntp

import (
	"context"
	"testing"
	"time"
	"unsafe"

	"github.com/beevik/ntp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/clock"
)

// steppedClock is a clock that somebody can step. Its readings have a monotonic
// part, which a step leaves alone, as those of the real clock do. The jitter before
// a round takes no time, and the wait after it calls onWait and does not end.
//
// NOT safe for concurrent use: a test runs the worker inline.
type steppedClock struct {
	clock.RealClock

	start   time.Time     // MUST have a monotonic part
	elapsed time.Duration // the time that has passed since start
	step    time.Duration // how far the system clock was stepped; whole seconds, forward
	onWait  func()
}

func (c *steppedClock) Now() time.Time {
	now := c.start.Add(c.elapsed)
	// No function of the time package changes what a time says and keeps its
	// monotonic part. The first word of a time.Time that has one holds the seconds
	// above 30 bits of nanoseconds. The test checks that this step worked.
	*(*uint64)(unsafe.Pointer(&now)) += uint64(c.step/time.Second) << 30
	return now
}

func (c *steppedClock) NewTimer(d time.Duration) clock.Timer {
	if d < time.Second {
		return c.RealClock.NewTimer(0)
	}
	c.onWait()
	return c.RealClock.NewTimer(time.Hour)
}

func TestAClockStepDuringARoundDoesNotMoveTheTime(t *testing.T) {
	const (
		step      = 10 * time.Minute
		queryTime = 4 * time.Second // what the second query takes
	)
	for _, tc := range []struct {
		name   string
		offset time.Duration        // of the first server, measured before the step
		third  func() *ntp.Response // the reply that comes after the step; nil is silence
		source string
	}{
		{"an offset Ze steps", 500 * time.Second, nil, "first"},
		{"an offset Ze would slew", 5 * time.Millisecond, nil, "first"},
		// Both servers agree on the time to 5 ms. The third one asks for the
		// smaller correction of the stepped clock, so it is the one Ze selects.
		{"a server that replies after the step", 5 * time.Millisecond, func() *ntp.Response {
			return validNTPResponse(10*time.Millisecond - step)
		}, "third"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, calls := newRoundWorker(t, ntpConfig{
				Servers: []string{"first", "second", "third"}, IntervalSec: 3600, MaxStepSec: 3600, SlewThresholdMs: 128,
			})
			c := &steppedClock{start: time.Now(), onWait: w.requestStop}
			w.clock = c
			store := newTimeStore(t)
			w.state = store
			var set []time.Time
			setClockFn = func(to time.Time) error { set = append(set, to); return nil }

			before := c.Now()
			ntpQueryFn = func(addr string) (*ntp.Response, error) {
				switch {
				case addr == "first":
					return validNTPResponse(tc.offset), nil
				case addr == "second":
					c.elapsed += queryTime
					c.step = step
				case tc.third != nil:
					return tc.third(), nil
				}
				return nil, errTestUnreachable
			}
			w.run()

			// The premise: the clock was stepped, and its monotonic part was not.
			after := c.Now()
			require.Equal(t, queryTime, after.Sub(before))
			require.Equal(t, queryTime+step, after.Round(0).Sub(before.Round(0)))

			right := before.Add(tc.offset + queryTime)
			if tc.source == "third" {
				right = before.Add(10*time.Millisecond + queryTime)
			}
			right = right.Round(0).UTC()
			assert.Zero(t, calls.slews, "a slew cannot correct the step")
			require.Len(t, set, 1)
			assert.Equal(t, right, set[0].Round(0).UTC(), "the time Ze set")

			trusted, ok := w.session.trustedNow(after)
			require.True(t, ok)
			assert.Equal(t, right, trusted.Round(0).UTC(), "the time Ze trusts")
			saved, err := loadTime(context.Background(), store)
			require.NoError(t, err)
			assert.Equal(t, right, saved.UTC(), "the time Ze saved")

			st := loadState()
			require.NotNil(t, st)
			assert.True(t, st.Synced)
			assert.Equal(t, tc.source, st.Source)
			assert.Equal(t, right.Sub(after.Round(0)), st.Offset, "the correction the status shows")
		})
	}
}

// VALIDATES: a step of the system clock while Ze waits for a reply makes Ze drop
// that reply, name the step and ask again as after a lost reply.
// PREVENTS: the library's offset, which holds half of the step, moving the clock.
func TestAClockStepDuringAQueryDropsTheReply(t *testing.T) {
	w, _ := newRoundWorker(t, ntpConfig{
		Servers: []string{"only"}, IntervalSec: 3600, MaxStepSec: 3600, SlewThresholdMs: 128,
	})
	c := &steppedClock{start: time.Now(), onWait: w.requestStop}
	w.clock = c
	var set []time.Time
	setClockFn = func(to time.Time) error { set = append(set, to); return nil }

	const step = 10 * time.Minute
	ntpQueryFn = func(string) (*ntp.Response, error) {
		c.elapsed += 20 * time.Millisecond
		c.step = step
		return validNTPResponse(-step / 2), nil // the clock was right before the step
	}
	w.run()

	assert.Empty(t, set, "the clock was moved by half of the step")
	_, ok := w.session.trustedNow(c.Now())
	assert.False(t, ok, "Ze trusts a time computed over the step")
	assert.Equal(t, burstInterval, w.poll.wait, "Ze asks again as after a lost reply")
	st := loadState()
	require.NotNil(t, st)
	require.Len(t, st.Servers, 1)
	assert.Equal(t, errClockSteppedInQuery.Error(), st.Servers[0].LastError)
}
