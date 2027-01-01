// Related: accept_retry.go — the pause these tests measure

package network

import (
	"context"
	"errors"
	"net"
	"os"
	"syscall"
	"testing"
	"time"
)

// VALIDATES: each failed Accept doubles the pause up to a second, a connection
// ends the series, and a canceled context ends the wait.
// PREVENTS: an accept loop taking a CPU while the daemon has no free descriptor.
func TestAcceptRetryPausesLonger(t *testing.T) {
	var retry AcceptRetry
	start := time.Now()
	for range 4 {
		if !retry.Wait(t.Context().Done()) {
			t.Fatal("the wait ended with a live context")
		}
	}
	if got, want := time.Since(start), 15*acceptRetryMin; got < want {
		t.Errorf("four failures paused %s, want at least %s", got, want)
	}
	retry.Accepted()
	if retry.delay != 0 {
		t.Errorf("a connection left the pause at %s", retry.delay)
	}

	retry.delay = 10 * acceptRetryMax
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if retry.Wait(canceled.Done()) {
		t.Error("the wait outlived its context")
	}
	if retry.delay != acceptRetryMax {
		t.Errorf("the pause is %s, want at most %s", retry.delay, acceptRetryMax)
	}
}

// VALIDATES: a shortage of descriptors is a passing failure, and a closed socket
// is not.
func TestAcceptCanRecover(t *testing.T) {
	shortage := &net.OpError{Op: "accept", Net: "tcp", Err: os.NewSyscallError("accept4", syscall.EMFILE)}
	if !AcceptCanRecover(shortage) {
		t.Errorf("%v is not a passing failure", shortage)
	}
	for _, lasting := range []error{net.ErrClosed, errors.New("unknown"), syscall.EBADF} {
		if AcceptCanRecover(lasting) {
			t.Errorf("%v is a passing failure", lasting)
		}
	}
}
