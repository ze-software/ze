// Design: docs/architecture/storage-backends.md -- AC18 consumer restart evidence.
// Related: storage_consumer_restart.go -- the NTP restart that needs a clock behind the saved time

//go:build linux

package fixture

import (
	"syscall"
	"time"
)

// setFixtureClock sets the system clock of a disposable guest. The caller MUST
// have checked the ZE_STORAGE_CLOCK_TEST opt-in: it moves the clock of the host.
func setFixtureClock(t time.Time) error {
	tv := syscall.NsecToTimeval(t.UnixNano())
	return syscall.Settimeofday(&tv)
}
