package fixture

import (
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestPluginProcessID pins which row of `show system subsystem list | json`
// gives a pid to signal.
//
// PREVENTS: a signal sent to the daemon itself, to init, to a process group
// (kill with 0 or a negative pid), or to the plugin of another endpoint.
func TestPluginProcessID(t *testing.T) {
	const answer = `{"count": 4, "subsystems": [
		{"name": "inside", "process-mode": "internal", "running": true},
		{"name": "no-pid", "process-mode": "external", "running": false},
		{"name": "init", "process-mode": "external", "pid": 1},
		{"name": "probe", "process-mode": "external", "pid": 4242}]}`
	pid, err := pluginProcessID(answer, "probe")
	require.NoError(t, err)
	assert.Equal(t, 4242, pid)

	for name, cause := range map[string]string{
		"inside": `process-mode is "internal"`,
		"no-pid": "pid is 0",
		"init":   "pid is 1",
		"prob":   "the daemon lists no plugin prob",
	} {
		_, err := pluginProcessID(answer, name)
		require.ErrorContains(t, err, cause, name)
	}
	_, err = pluginProcessID("not json", "probe")
	require.ErrorContains(t, err, "decode the answer")
}

// startSignalTarget starts a process a test signals, and a `ze` on PATH that
// reports it as the external plugin probe. It answers the pid and the path of
// the argument lines that ze received.
func startSignalTarget(t *testing.T) (pid int, argv string) {
	t.Helper()
	target := exec.CommandContext(t.Context(), "sleep", "60")
	require.NoError(t, target.Start())
	t.Cleanup(func() {
		_ = target.Process.Kill() //nolint:errcheck // the test may have ended it already
		_ = target.Wait()         //nolint:errcheck // the signal is its end
	})
	pid = target.Process.Pid
	argv = installAwaitAnswerZe(t,
		`echo '{"count":1,"subsystems":[{"name":"probe","process-mode":"external","pid":`+strconv.Itoa(pid)+`}]}'`)
	return pid, argv
}

// awaitTargetState polls until the target's state letter is, or is not, letter.
func awaitTargetState(t *testing.T, pid int, letter string, want bool) {
	t.Helper()
	var state string
	require.True(t, Poll(t.Context(), 200, 20*time.Millisecond, func() bool {
		var err error
		state, err = daemonProcessState(t.Context(), pid)
		return err == nil && strings.HasPrefix(state, letter) == want
	}), "state %q", state)
}

// TestSignalPlugin signals a real process through the pid a daemon reports.
//
// VALIDATES: KILL returns only once the process ended, a zombie counted as
// ended; STOP suspends it and CONT resumes it; the pid is read from the daemon
// once.
// PREVENTS: a step after KILL that still meets a running plugin.
func TestSignalPlugin(t *testing.T) {
	t.Run("kill", func(t *testing.T) {
		pid, argv := startSignalTarget(t)
		require.NoError(t, signalPlugin(t.Context(), []string{"probe", "KILL"}))
		state, err := daemonProcessState(t.Context(), pid)
		require.NoError(t, err)
		assert.True(t, strings.HasPrefix(state, "Z"), "the target still runs: state %q", state)
		assert.Equal(t, []string{"cli -c show system subsystem list | json"}, awaitAnswerCalls(t, argv))
	})
	t.Run("stop and continue", func(t *testing.T) {
		pid, _ := startSignalTarget(t)
		require.NoError(t, signalPlugin(t.Context(), []string{"probe", "STOP"}))
		awaitTargetState(t, pid, "T", true)
		require.NoError(t, signalPlugin(t.Context(), []string{"probe", "CONT"}))
		awaitTargetState(t, pid, "T", false)
	})
	t.Run("refused", func(t *testing.T) {
		pid, argv := startSignalTarget(t)
		require.ErrorContains(t, signalPlugin(t.Context(), []string{"probe", "TERM"}), `signal "TERM"`)
		assert.NoFileExists(t, argv, "an unknown signal must be refused before the daemon is asked")
		require.ErrorContains(t, signalPlugin(t.Context(), []string{"other", "KILL"}), "the daemon lists no plugin other")
		require.ErrorContains(t, signalPlugin(t.Context(), []string{"probe"}), signalPluginUsage)
		awaitTargetState(t, pid, "Z", false)
	})
	t.Run("client fails", func(t *testing.T) {
		installAwaitAnswerZe(t, `echo "connection refused" >&2; exit 1`)
		require.ErrorContains(t, signalPlugin(t.Context(), []string{"probe", "KILL"}), "connection refused")
	})
}
