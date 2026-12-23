// VALIDATES: a slew moves the real system clock, and a step ends a slew. The
// clock is compared with CLOCK_MONOTONIC_RAW, which no adjustment moves.
// PREVENTS: a slew call the kernel accepts and ignores, which is what
// ADJ_OFFSET without STA_PLL does.
//
// Needs CAP_SYS_TIME, and is skipped without it. The slew test asks for 100 ms
// and cancels what is left, so it moves the clock by about a millisecond.

//go:build integration && linux

package ntp

import (
	"errors"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// realMinusRaw returns the system clock less the raw monotonic clock.
func realMinusRaw(t *testing.T) time.Duration {
	t.Helper()
	var realTime, raw unix.Timespec
	if err := unix.ClockGettime(unix.CLOCK_REALTIME, &realTime); err != nil {
		t.Fatalf("CLOCK_REALTIME: %v", err)
	}
	if err := unix.ClockGettime(unix.CLOCK_MONOTONIC_RAW, &raw); err != nil {
		t.Fatalf("CLOCK_MONOTONIC_RAW: %v", err)
	}
	return time.Duration(realTime.Nano() - raw.Nano())
}

// skipWithoutClockPrivilege skips when err says the process may not move the clock.
func skipWithoutClockPrivilege(t *testing.T, err error) {
	t.Helper()
	if errors.Is(err, unix.EPERM) {
		t.Skipf("needs CAP_SYS_TIME: %v", err)
	}
	if errors.Is(err, unix.EACCES) {
		t.Skipf("needs CAP_SYS_TIME: %v", err)
	}
}

func TestSlewMovesTheRealClock(t *testing.T) {
	const sample = 3 * time.Second

	// The clock can already drift against the raw clock, so measure that first.
	skipWithoutClockPrivilege(t, startSlew(0))
	start := realMinusRaw(t)
	time.Sleep(sample)
	drift := realMinusRaw(t) - start

	if err := slewClock(100 * time.Millisecond); err != nil {
		t.Fatalf("slewClock: %v", err)
	}
	t.Cleanup(func() {
		if err := startSlew(0); err != nil {
			t.Errorf("cancel the slew: %v", err)
		}
	})
	start = realMinusRaw(t)
	time.Sleep(sample)
	moved := realMinusRaw(t) - start - drift

	left, err := pendingSlew()
	if err != nil {
		t.Fatalf("pendingSlew: %v", err)
	}
	t.Logf("moved %s in %s beyond a drift of %s, %d us left", moved, sample, drift, left)
	if left <= 0 {
		t.Errorf("left = %d us, want some of the slew still to do", left)
	}
	if left >= 100_000 {
		t.Errorf("left = %d us, want less than was asked", left)
	}
	// The part the kernel says is done must be the part the clock moved.
	done := time.Duration(100_000-left) * time.Microsecond
	if moved < done/2 {
		t.Errorf("the clock moved %s, the kernel reports %s done", moved, done)
	}
}

func TestStepEndsTheRealSlew(t *testing.T) {
	err := slewClock(100 * time.Millisecond)
	skipWithoutClockPrivilege(t, err)
	if err != nil {
		t.Fatalf("slewClock: %v", err)
	}
	t.Cleanup(func() {
		if cancelErr := startSlew(0); cancelErr != nil {
			t.Errorf("cancel the slew: %v", cancelErr)
		}
	})
	if err := setClock(time.Now()); err != nil {
		t.Fatalf("setClock: %v", err)
	}
	left, err := pendingSlew()
	if err != nil {
		t.Fatalf("pendingSlew: %v", err)
	}
	if left != 0 {
		t.Errorf("left = %d us after a step, want 0", left)
	}
}
