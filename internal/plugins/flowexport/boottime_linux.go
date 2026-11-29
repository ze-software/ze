// Design: docs/architecture/flowexport/flow-export-2-flow-records.md -- the export epoch is the host's boot
// Related: exporter.go -- exportEpoch, the one reader of the host boot clock

//go:build linux

package flowexport

import (
	"fmt"
	"time"

	"golang.org/x/sys/unix"
)

// hostBootClock answers how long ago the host booted, read from Linux
// CLOCK_BOOTTIME: a clock that cannot be set and counts from the system's boot,
// suspended time included (clock_gettime(2), Linux 2.6.39 and later). It is the
// uptime itself, so no wall-clock instant has to be turned back into one.
func hostBootClock() (time.Duration, error) {
	var reading unix.Timespec
	if err := unix.ClockGettime(unix.CLOCK_BOOTTIME, &reading); err != nil {
		return 0, fmt.Errorf("clock_gettime(CLOCK_BOOTTIME): %w", err)
	}
	return time.Duration(reading.Nano()), nil
}
