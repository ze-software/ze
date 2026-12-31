// Design: docs/architecture/system-architecture.md -- cancellable TTY stdin polling verification

package sshclient

import (
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type ttyPollResult struct {
	ttyReady bool
	stopped  bool
	err      error
}

type ttyPollWaiter struct {
	ttyFd  int
	stopFd int
	resCh  chan ttyPollResult
}

func newTTYPollWaiter(ttyFd, stopFd int) *ttyPollWaiter {
	return &ttyPollWaiter{
		ttyFd:  ttyFd,
		stopFd: stopFd,
		resCh:  make(chan ttyPollResult, 1),
	}
}

func (w *ttyPollWaiter) run() {
	ttyReady, stopped, err := waitTTYReadableOrStop(w.ttyFd, w.stopFd)
	w.resCh <- ttyPollResult{ttyReady: ttyReady, stopped: stopped, err: err}
}

// VALIDATES: waitTTYReadableOrStop wakes immediately when stopW closes without
// reading from the open ttyR descriptor, and prefers stopFd over readable ttyFd.
// PREVENTS: Leaked SSH exec stdin goroutines stealing bytes from /dev/tty after
// Bubble Tea resumes terminal ownership.
func TestWaitTTYReadableOrStop(t *testing.T) {
	t.Run("wakes_immediately_on_stop_close_with_open_tty", func(t *testing.T) {
		ttyR, ttyW, err := os.Pipe()
		require.NoError(t, err)
		defer ttyW.Close() //nolint:errcheck // test cleanup
		defer ttyR.Close() //nolint:errcheck // test cleanup

		stopR, stopW, err := os.Pipe()
		require.NoError(t, err)
		defer stopR.Close() //nolint:errcheck // test cleanup

		waiter := newTTYPollWaiter(int(ttyR.Fd()), int(stopR.Fd()))
		go waiter.run()

		require.NoError(t, stopW.Close())

		select {
		case res := <-waiter.resCh:
			require.NoError(t, res.err)
			assert.False(t, res.ttyReady)
			assert.True(t, res.stopped)
		case <-time.After(2 * time.Second):
			t.Fatal("waitTTYReadableOrStop did not wake when stop pipe closed")
		}
	})

	t.Run("reports_tty_ready_on_input_and_prefers_stop_when_both_ready", func(t *testing.T) {
		ttyR, ttyW, err := os.Pipe()
		require.NoError(t, err)
		defer ttyW.Close() //nolint:errcheck // test cleanup
		defer ttyR.Close() //nolint:errcheck // test cleanup

		stopR, stopW, err := os.Pipe()
		require.NoError(t, err)
		defer stopR.Close() //nolint:errcheck // test cleanup

		_, err = ttyW.WriteString("a")
		require.NoError(t, err)

		ttyReady, stopped, err := waitTTYReadableOrStop(int(ttyR.Fd()), int(stopR.Fd()))
		require.NoError(t, err)
		assert.True(t, ttyReady)
		assert.False(t, stopped)

		// Without reading "a" from ttyR, closing stopW must take precedence.
		require.NoError(t, stopW.Close())
		ttyReady, stopped, err = waitTTYReadableOrStop(int(ttyR.Fd()), int(stopR.Fd()))
		require.NoError(t, err)
		assert.False(t, ttyReady)
		assert.True(t, stopped)
	})
}
