//go:build linux

// Design: docs/research/vpp-deployment-reference.md -- Linux pidfd signal-0 capability probing.

package vpp

import (
	"errors"
	"os"
	"testing"

	"golang.org/x/sys/unix"
)

// VALIDATES: A-5: signal 0 through the retained pidfd succeeds for our own
// process and surfaces EPERM as an error when signaling is refused.
// PREVENTS: silently treating an unpermitted pidfd kill handle as usable.
func TestSignalProbeReportsPermission(t *testing.T) {
	fd, err := unix.PidfdOpen(os.Getpid(), 0)
	if err != nil {
		t.Skipf("pidfd_open unavailable on this kernel: %v", err)
	}
	witness, err := processWitnessForPIDFD(fd)
	if err != nil {
		t.Fatalf("processWitnessForPIDFD: %v", err)
	}
	t.Cleanup(func() {
		if relErr := witness.release(); relErr != nil {
			t.Error(relErr)
		}
	})

	lease, err := witness.retain()
	if err != nil {
		// retain requires a published generation on witness; test via direct probe
		// once bound, or bind a synthetic generation here.
		if bindErr := witness.bind(nextConnectorIdentity(), 1, processObservers.peerSlots); bindErr != nil {
			t.Fatalf("witness.bind: %v", bindErr)
		}
		lease, err = witness.retain()
		if err != nil {
			t.Fatalf("witness.retain: %v", err)
		}
	}
	t.Cleanup(func() {
		if closeErr := lease.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})

	if err := lease.ProbeSignal(); err != nil {
		t.Fatalf("ProbeSignal on self returned error: %v", err)
	}

	prevSend := pidfdSendSignalFn
	t.Cleanup(func() { pidfdSendSignalFn = prevSend })
	pidfdSendSignalFn = func(int, unix.Signal, *unix.Siginfo, int) error {
		return unix.EPERM
	}
	if err := lease.ProbeSignal(); !errors.Is(err, unix.EPERM) {
		t.Fatalf("ProbeSignal EPERM = %v, want EPERM", err)
	}
}
