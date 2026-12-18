// Design: docs/contributing/testing.md -- whether a stopped process can still run

package testcond

import (
	"os/exec"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// VALIDATES: a running process has not exited, a killed process nobody reaped
// has, and so has one its parent reaped.
// PREVENTS: a test that waits for a stopped process reading a zombie as a
// process that still runs, which fails wherever the host's init reaps late.
//
// The goal is the zombie. The method starts a child of this test, kills it and
// does not wait for it, so the child stays a zombie for as long as the test
// wants. Signal 0 still succeeds at that point, which is the answer the helper
// must not repeat.
func TestProcessExitedCountsAZombieAsExited(t *testing.T) {
	RequireOS(t, "linux")

	child := exec.Command("sleep", "60") //nolint:noctx // the test kills and reaps it
	require.NoError(t, child.Start())
	pid := child.Process.Pid
	reaped := false
	t.Cleanup(func() {
		if reaped {
			return
		}
		_ = child.Process.Kill() //nolint:errcheck // already killed on the passing path
		_ = child.Wait()         //nolint:errcheck // the kill is its exit status
	})

	exited, err := ProcessExited(pid)
	require.NoError(t, err)
	require.False(t, exited, "a sleeping child has not exited")

	require.NoError(t, child.Process.Kill())
	deadline := time.Now().Add(5 * time.Second)
	for !exited {
		require.True(t, time.Now().Before(deadline), "the killed child never counted as exited")
		time.Sleep(5 * time.Millisecond)
		exited, err = ProcessExited(pid)
		require.NoError(t, err)
	}
	require.NoError(t, syscall.Kill(pid, 0), "the child must still be a zombie, or this test proves nothing")

	waitErr := child.Wait()
	reaped = true
	var status *exec.ExitError
	require.ErrorAs(t, waitErr, &status, "the child must have died from the kill")
	require.ErrorIs(t, syscall.Kill(pid, 0), syscall.ESRCH)
	exited, err = ProcessExited(pid)
	require.NoError(t, err)
	require.True(t, exited, "a reaped child has exited")
}
