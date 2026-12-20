//go:build linux

// Design: docs/architecture/container/runtime.md -- Linux bounded health-check probe wait, process-group kill, and pipe drain
// Related: shell_linux.go -- waitHealthProbe, killProcessGroup

package container

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestHealthProbeLauncherKillsProcessGroupAndBoundsDrain validates AC-7 and
// R-1: waitHealthProbe kills -pgid on timeout or cancellation, refuses invalid
// pgid values or initPid in killProcessGroup, and bounds pipe draining so an
// open writer cannot stall probe return.
func TestHealthProbeLauncherKillsProcessGroupAndBoundsDrain(t *testing.T) {
	t.Run("killProcessGroup refuses unsafe targets", func(t *testing.T) {
		for _, unsafe := range []int{-1, 0, 1} {
			if err := killProcessGroup(unsafe, 42); err != nil {
				t.Errorf("killProcessGroup(%d, 42) returned %v, want nil", unsafe, err)
			}
		}
		if err := killProcessGroup(42, 42); err != nil {
			t.Errorf("killProcessGroup(42, 42) returned %v, want nil", err)
		}
	})

	t.Run("timeout kills pgid and bounds stuck pipe drain", func(t *testing.T) {
		outR, outW, err := os.Pipe()
		if err != nil {
			t.Fatalf("stdout pipe: %v", err)
		}
		defer closeFiles(outW)
		errR, errW, err := os.Pipe()
		if err != nil {
			closeFiles(outR)
			t.Fatalf("stderr pipe: %v", err)
		}
		defer closeFiles(errW)

		if _, err = outW.WriteString("partial"); err != nil {
			t.Fatalf("write partial stdout: %v", err)
		}

		killed := make(chan [2]int, 1)
		waitDone := make(chan struct{})
		killFn := func(pgid, initPid int) error {
			killed <- [2]int{pgid, initPid}
			close(waitDone)
			return nil
		}
		waitFn := func() (*os.ProcessState, error) {
			<-waitDone
			return nil, nil //nolint:nilnil // fake wait returns clean exit without a real os.ProcessState
		}

		ctx, cancel := context.WithTimeout(t.Context(), 40*time.Millisecond)
		defer cancel()

		start := time.Now()
		res := waitHealthProbe(ctx, waitFn, 9876, 1234, outR, errR, 80*time.Millisecond, killFn)
		elapsed := time.Since(start)

		if !res.timedOut {
			t.Fatalf("timedOut = false, want true (res=%+v)", res)
		}
		if res.canceled {
			t.Fatalf("canceled = true, want false")
		}
		if res.err == nil {
			t.Fatal("err = nil, want DeadlineExceeded")
		}
		select {
		case got := <-killed:
			if got != [2]int{9876, 1234} {
				t.Fatalf("killFn called with %v, want [9876 1234]", got)
			}
		default:
			t.Fatal("killFn was not called on timeout")
		}
		if res.stdout != "partial" {
			t.Errorf("stdout = %q, want %q", res.stdout, "partial")
		}
		if elapsed > 2*time.Second {
			t.Fatalf("waitHealthProbe took %v, expected bounded return near timeout+drainGrace", elapsed)
		}
	})

	t.Run("cancel sets canceled and bounds stuck pipe drain", func(t *testing.T) {
		outR, outW, err := os.Pipe()
		if err != nil {
			t.Fatalf("stdout pipe: %v", err)
		}
		defer closeFiles(outW)
		errR, errW, err := os.Pipe()
		if err != nil {
			closeFiles(outR)
			t.Fatalf("stderr pipe: %v", err)
		}
		defer closeFiles(errW)

		ctx, cancel := context.WithCancel(t.Context())
		waitDone := make(chan struct{})
		killCalled := false
		killFn := func(_, _ int) error {
			killCalled = true
			close(waitDone)
			return nil
		}
		waitFn := func() (*os.ProcessState, error) {
			<-waitDone
			return nil, nil //nolint:nilnil // fake wait returns clean exit without a real os.ProcessState
		}
		cancel()

		res := waitHealthProbe(ctx, waitFn, 4321, 1000, outR, errR, 50*time.Millisecond, killFn)
		if !res.canceled {
			t.Fatalf("canceled = false, want true (res=%+v)", res)
		}
		if res.timedOut {
			t.Fatalf("timedOut = true, want false")
		}
		if !killCalled {
			t.Fatal("killFn was not called on cancel")
		}
	})

	t.Run("normal exit captures output and returns exit status 0", func(t *testing.T) {
		outR, outW, err := os.Pipe()
		if err != nil {
			t.Fatalf("stdout pipe: %v", err)
		}
		errR, errW, err := os.Pipe()
		if err != nil {
			closeFiles(outR, outW)
			t.Fatalf("stderr pipe: %v", err)
		}
		if _, err = outW.WriteString("healthy\n"); err != nil {
			t.Fatalf("write stdout: %v", err)
		}
		if _, err = errW.WriteString("note\n"); err != nil {
			t.Fatalf("write stderr: %v", err)
		}
		closeFiles(outW, errW)

		res := waitHealthProbe(t.Context(), func() (*os.ProcessState, error) {
			return nil, nil //nolint:nilnil // fake wait returns clean exit without a real os.ProcessState
		}, 5555, 1000, outR, errR, 200*time.Millisecond, nil)
		if res.err != nil {
			t.Fatalf("err = %v, want nil", res.err)
		}
		if res.exitStatus == nil || *res.exitStatus != 0 {
			t.Fatalf("exitStatus = %v, want 0", res.exitStatus)
		}
		if res.stdout != "healthy\n" {
			t.Errorf("stdout = %q, want %q", res.stdout, "healthy\n")
		}
		if res.stderr != "note\n" {
			t.Errorf("stderr = %q, want %q", res.stderr, "note\n")
		}
	})
}
