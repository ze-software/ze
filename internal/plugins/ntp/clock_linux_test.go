// VALIDATES: the exact fields slewClock and setClock give the kernel, and that a
// slew the kernel does not hold is an error. Method: the two system calls are
// replaced by a recorder, so the clock of the host is never touched.
// PREVENTS: ADJ_OFFSET without STA_PLL, which the kernel accepts and ignores,
// being reported as a synchronized clock.

//go:build linux

package ntp

import (
	"bytes"
	"errors"
	"log/slog"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

// recordClockCalls replaces the two clock system calls. remaining is what the
// kernel answers when asked what is left of a slew.
func recordClockCalls(t *testing.T, remaining int64) (adjusts *[]unix.Timex, order *[]string) {
	t.Helper()
	origAdjust, origSet := adjtimexFn, settimeofdayFn
	t.Cleanup(func() { adjtimexFn, settimeofdayFn = origAdjust, origSet })

	adjusts, order = &[]unix.Timex{}, &[]string{}
	adjtimexFn = func(tx *unix.Timex) (int, error) {
		*adjusts = append(*adjusts, *tx)
		*order = append(*order, "adjtimex")
		if tx.Modes == unix.ADJ_OFFSET_SS_READ {
			tx.Offset = remaining
		}
		return 0, nil
	}
	settimeofdayFn = func(*syscall.Timeval) error {
		*order = append(*order, "settimeofday")
		return nil
	}
	return adjusts, order
}

func TestSlewClockFields(t *testing.T) {
	for _, tc := range []struct {
		name      string
		offset    time.Duration
		remaining int64
	}{
		{"ahead", 50 * time.Millisecond, 49_900},
		{"behind", -50 * time.Millisecond, -50_000},
		{"the largest slew-threshold", time.Second, 1_000_000},
		{"zero", 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			adjusts, _ := recordClockCalls(t, tc.remaining)
			require.NoError(t, slewClock(tc.offset))
			assert.Equal(t, []unix.Timex{
				{Modes: 0x8001, Offset: tc.offset.Microseconds()},
				{Modes: 0xa001},
			}, *adjusts)
		})
	}
}

func TestSlewClockThatDidNothingIsAnError(t *testing.T) {
	for _, tc := range []struct {
		name      string
		remaining int64
	}{
		{"nothing left to correct", 0},
		{"the other direction", -50_000},
		{"more than was asked", 50_001},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recordClockCalls(t, tc.remaining)
			assert.ErrorIs(t, slewClock(50*time.Millisecond), errSlewNotApplied)
		})
	}
}

func TestSlewClockAboveMaximumCallsNothing(t *testing.T) {
	adjusts, _ := recordClockCalls(t, 0)
	assert.Error(t, slewClock(time.Second+time.Microsecond))
	assert.Error(t, slewClock(-time.Second-time.Microsecond))
	assert.Empty(t, *adjusts)
}

func TestSetClockCancelsThePendingSlew(t *testing.T) {
	adjusts, order := recordClockCalls(t, 0)
	require.NoError(t, setClock(time.Unix(1_800_000_000, 0)))
	assert.Equal(t, []string{"adjtimex", "settimeofday"}, *order)
	assert.Equal(t, []unix.Timex{{Modes: 0x8001}}, *adjusts)
}

// VALIDATES: a cancel the kernel refuses is logged with its cause, and the clock
// is still set, once.
// PREVENTS: the step that doSync falls back to after a refused slew being
// refused as well, which leaves the whole offset in place.
func TestSetClockStepsWhenTheSlewCannotBeCanceled(t *testing.T) {
	_, order := recordClockCalls(t, 0)
	adjtimexFn = func(*unix.Timex) (int, error) { return 0, errors.New("test: adjtimex refused") }
	previous := loggerPtr.Load()
	t.Cleanup(func() { loggerPtr.Store(previous) })
	var logged bytes.Buffer
	loggerPtr.Store(slog.New(slog.NewTextHandler(&logged, nil)))

	require.NoError(t, setClock(time.Unix(1_800_000_000, 0)))
	assert.Equal(t, []string{"settimeofday"}, *order)
	assert.Contains(t, logged.String(), "level=WARN")
	assert.Contains(t, logged.String(), "could not cancel the clock slew")
	assert.Contains(t, logged.String(), "test: adjtimex refused")
	assert.Contains(t, logged.String(), codeNTPClockPrivilege)
}
