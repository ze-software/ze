// Design: docs/architecture/storage-backends.md -- AC18 consumer restart evidence.
// Related: storage_consumer_clock_linux.go -- the Linux call this refusal stands in for

//go:build !linux

package fixture

import (
	"errors"
	"time"
)

// setFixtureClock refuses off Linux: the restart fixture moves the system clock
// of a disposable guest. test/plugin/storage-ntp-restart.ci declares
// needs-linux, so the runner skips it before this answers.
func setFixtureClock(time.Time) error {
	return errors.New("storage/consumer-restart ntp moves the system clock, which only the disposable Linux guest allows: run it there with ./le test qemu all test test/plugin/storage-ntp-restart.ci")
}
