// Design: docs/architecture/flowexport/flow-export-2-flow-records.md -- the export epoch is the host's boot
// Related: exporter.go -- exportEpoch, which reports this refusal and keeps the exporter's start

//go:build !linux

package flowexport

import (
	"errors"
	"time"
)

// errHostBootClockUnavailable is the answer of every build but Linux: Ze reads
// the host's boot from Linux CLOCK_BOOTTIME, and production is Linux.
var errHostBootClockUnavailable = errors.New("the host boot clock (CLOCK_BOOTTIME) is read only on Linux")

// hostBootClock refuses on this platform rather than answer a zero uptime,
// which would read as a host that has just booted.
func hostBootClock() (time.Duration, error) {
	return 0, errHostBootClockUnavailable
}
