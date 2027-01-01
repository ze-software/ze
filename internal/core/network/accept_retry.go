// Design: docs/architecture/behavior/peer-lifecycle.md — an accept loop outlives a shortage of descriptors
// Related: network.go — Listen, whose listeners these loops accept from

package network

import (
	"errors"
	"syscall"
	"time"
)

const (
	acceptRetryMin = 5 * time.Millisecond
	acceptRetryMax = time.Second
)

// AcceptRetry spaces the attempts of an accept loop whose Accept fails. When the
// process or the system has no free descriptor, Accept fails at once for as long
// as a connection waits, so a loop with no pause takes a whole CPU and writes a
// log line for each turn. The zero value is ready. One accept loop owns it.
type AcceptRetry struct {
	delay time.Duration
}

// Wait pauses before the next Accept: a few milliseconds after the first failure,
// twice as long after each one that follows, and a second at most. It answers
// false when stop closed.
func (r *AcceptRetry) Wait(stop <-chan struct{}) bool {
	r.delay = min(max(2*r.delay, acceptRetryMin), acceptRetryMax)
	timer := time.NewTimer(r.delay)
	defer timer.Stop()
	select {
	case <-stop:
		return false
	case <-timer.C:
		return true
	}
}

// Accepted ends a series of failures. The loop calls it for each connection.
func (r *AcceptRetry) Accepted() { r.delay = 0 }

// AcceptCanRecover reports whether a failed Accept says nothing against its
// listener: the client left first, or the process or the system is short of
// descriptors or memory for now.
func AcceptCanRecover(err error) bool {
	for _, passing := range []error{
		syscall.ECONNABORTED, syscall.EMFILE, syscall.ENFILE, syscall.ENOBUFS, syscall.ENOMEM,
	} {
		if errors.Is(err, passing) {
			return true
		}
	}
	return false
}
