// Design: docs/features/interfaces.md -- NTP system clock operations

//go:build linux

package ntp

import (
	"errors"
	"fmt"
	"os"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// The two system calls that move the clock. They are variables so a test sees
// the exact fields passed without moving the clock of its host; nothing else
// assigns them.
var (
	adjtimexFn     = unix.Adjtimex
	settimeofdayFn = syscall.Settimeofday
)

// slewOffsetMax is the largest offset slewClock takes. It is Ze's own bound,
// the largest slew-threshold: the caller steps a larger offset.
const slewOffsetMax = slewThresholdMsMax * time.Millisecond

// errSlewNotApplied reports that the kernel accepted a slew and does not hold it.
var errSlewNotApplied = errors.New("the kernel accepted the clock slew but is not applying it")

// setClock sets the system clock via Settimeofday.
// Requires CAP_SYS_TIME (gokrazy grants this to all processes).
//
// It cancels a slew still in progress first. That slew corrects an offset the
// step replaces, and no manual page says that settimeofday(2) ends it, so it
// could go on moving the clock away from the time set here.
//
// A cancel that fails does not stop the step. The step is what doSync falls back
// to when adjtimex(2) refuses a slew, and adjtimex(2) refuses the cancel too. A
// slew still running moves the clock by slewOffsetMax at most, and the next
// round measures that.
func setClock(t time.Time) error {
	if err := startSlew(0); err != nil {
		loggerPtr.Load().Warn("NTP could not cancel the clock slew in progress before it set the clock; the clock is set, and a slew still running can move it by up to one second until the next poll",
			"code", codeNTPClockPrivilege, "error", err, "fix", fixShowDoctor)
	}
	tv := syscall.NsecToTimeval(t.UnixNano())
	if err := settimeofdayFn(&tv); err != nil {
		return fmt.Errorf("settimeofday: %w", err)
	}
	return nil
}

// slewClock corrects the clock by offset gradually, with ADJ_OFFSET_SINGLESHOT.
//
// adjtimex(2), ADJ_OFFSET_SINGLESHOT: "Old-fashioned adjtime(3): (gradually)
// adjust time by value specified in buf.offset, which specifies an adjustment
// in microseconds."
//
// The other call that slews is ADJ_OFFSET, and it needs the status flag STA_PLL.
//
// adjtimex(2), STA_PLL: "Enable phase-locked loop (PLL) updates via ADJ_OFFSET."
// adjtimex(2), ADJ_OFFSET: "Since Linux 2.6.26, the supplied value is clamped
// to the range (-0.5s, +0.5s)."
//
// Ze measures one offset for each poll and wants that offset corrected once,
// which is what the single shot does. The PLL is a control loop: it wants a
// time constant that follows the poll interval, it changes the clock frequency
// too, and its status word has to be kept across calls. It also cuts an offset
// above 0.5 s without an error, and slew-threshold goes to 1 s.
//
// The manual page gives no upper limit for the single shot, so slewClock
// refuses an offset above slewOffsetMax rather than let it take hours.
//
// Success means that the kernel holds the slew: the remaining adjustment is
// read back, so a call that did nothing is an error and the caller steps.
func slewClock(offset time.Duration) error {
	if absDuration(offset) > slewOffsetMax {
		return fmt.Errorf("slew of %s is above the maximum of %s", offset, slewOffsetMax)
	}
	usec := offset.Microseconds()
	if err := startSlew(usec); err != nil {
		return err
	}
	remaining, err := pendingSlew()
	if err != nil {
		return err
	}
	if !slewHeld(usec, remaining) {
		return fmt.Errorf("%w: asked for %d us, %d us remain", errSlewNotApplied, usec, remaining)
	}
	return nil
}

// startSlew asks the kernel to correct the clock by usec microseconds. It
// replaces a slew still in progress, so 0 cancels one.
//
// adjtime(3), whose behavior the single shot has: "If a clock adjustment from an
// earlier adjtime() call is already in progress at the time of a later
// adjtime() call, and delta is not NULL for the later call, then the earlier
// adjustment is stopped, but any already completed part of that adjustment is
// not undone."
func startSlew(usec int64) error {
	tx := unix.Timex{Modes: unix.ADJ_OFFSET_SINGLESHOT, Offset: usec}
	if _, err := adjtimexFn(&tx); err != nil {
		return fmt.Errorf("adjtimex ADJ_OFFSET_SINGLESHOT: %w", err)
	}
	return nil
}

// pendingSlew returns the microseconds the kernel still has to correct.
//
// adjtimex(2), ADJ_OFFSET_SS_READ: "Return (in buf.offset) the remaining amount
// of time to be adjusted after an earlier ADJ_OFFSET_SINGLESHOT operation."
func pendingSlew() (int64, error) {
	tx := unix.Timex{Modes: unix.ADJ_OFFSET_SS_READ}
	if _, err := adjtimexFn(&tx); err != nil {
		return 0, fmt.Errorf("adjtimex ADJ_OFFSET_SS_READ: %w", err)
	}
	return tx.Offset, nil
}

// slewHeld reports whether remaining is what a slew of asked microseconds
// leaves just after it started: the same direction, not more than was asked,
// and not zero.
//
// A small slew can read as not held although the kernel did it. Linux takes up
// to about 500 us out of the remainder at each second boundary, so a slew of
// that size is finished when the boundary falls between the two calls. No manual
// page states that amount. The caller then steps the clock by the same offset
// again, so the clock is wrong by up to about 500 us until the next poll
// corrects it.
func slewHeld(asked, remaining int64) bool {
	if asked < 0 {
		return remaining < 0 && remaining >= asked
	}
	if asked > 0 {
		return remaining > 0 && remaining <= asked
	}
	return remaining == 0
}

// rtcTime matches the kernel's struct rtc_time (linux/rtc.h).
type rtcTime struct {
	sec   int32
	min   int32
	hour  int32
	mday  int32
	mon   int32
	year  int32
	wday  int32
	yday  int32
	isdst int32
}

// rtcSetTimeIOCTL is the RTC_SET_TIME ioctl number (from linux/rtc.h).
// Value: _IOW('p', 0x0a, struct rtc_time) = 0x40000000 | (36<<16) | ('p'<<8) | 10.
// struct rtc_time is 9 x int32 = 36 bytes on all architectures (Go int32 matches C int).
const rtcSetTimeIOCTL = 0x4024700a

// setRTC writes the given time to /dev/rtc0. Returns nil if the RTC
// device does not exist (common on VMs). Other errors are returned.
func setRTC(t time.Time) error {
	f, err := os.OpenFile("/dev/rtc0", os.O_WRONLY, 0)
	if err != nil {
		if os.IsNotExist(err) {
			return nil // No RTC device, not an error.
		}
		return fmt.Errorf("open /dev/rtc0: %w", err)
	}
	defer func() { _ = f.Close() }()

	utc := t.UTC()
	rt := rtcTime{
		sec:  int32(utc.Second()),
		min:  int32(utc.Minute()),
		hour: int32(utc.Hour()),
		mday: int32(utc.Day()),
		mon:  int32(utc.Month() - 1), // 0-based
		year: int32(utc.Year() - 1900),
	}

	if _, _, errno := syscall.Syscall(
		syscall.SYS_IOCTL,
		f.Fd(),
		rtcSetTimeIOCTL,
		uintptr(unsafe.Pointer(&rt)), //nolint:gosec // required for ioctl RTC_SET_TIME
	); errno != 0 {
		return fmt.Errorf("ioctl RTC_SET_TIME: %w", errno)
	}
	return nil
}
