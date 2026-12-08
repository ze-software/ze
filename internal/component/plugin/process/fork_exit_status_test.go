// Design: docs/architecture/api/process-protocol.md -- forked plugin non-zero exit warning.
// Related: process.go -- monitorCmd mirrors startInternal's non-zero exit WARN line.
// Related: exit_grace_norace.go, exit_grace_race.go -- production and race exit-grace bounds.
// Related: internal_runner_status_test.go -- internal runner exit status recording.
package process

import (
	"context"
	"math"
	"os/exec"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// TestMonitorCmdLogsNonZeroExitWarning verifies that monitorCmd logs a WARN
// line carrying CodeDoctorPluginCrashed when a forked child exits non-zero. It
// also verifies that a clean exit 0 emits no warning.
//
// VALIDATES: forked non-zero exits surface the same diagnostic warning contract
// as startInternal so operators and the smoke harness observe unclean exits.
// PREVENTS: a forked plugin exiting non-zero silently without a WARN line.
func TestMonitorCmdLogsNonZeroExitWarning(t *testing.T) {
	runMonitoredChild := func(t *testing.T, name, script string) (*Process, string) {
		t.Helper()
		logs := captureProcessWarnLogs(t)

		p := NewProcess(plugin.PluginConfig{Name: name})
		p.ctx, p.cancel = context.WithCancel(t.Context())
		defer p.cancel()

		cmd := exec.CommandContext(t.Context(), "/bin/sh", "-c", script) //nolint:gosec // fixed argv, no user input
		read, write, err := attachStderrRelay(cmd)
		require.NoError(t, err)
		if startErr := cmd.Start(); startErr != nil {
			write.Close() //nolint:errcheck,gosec // test cleanup
			read.Close()  //nolint:errcheck,gosec // test cleanup
			t.Fatalf("cmd.Start: %v", startErr)
		}
		require.NoError(t, write.Close())

		p.isExternal.Store(true)
		if cmd.Process.Pid <= 0 {
			t.Fatalf("unexpected child pid %d", cmd.Process.Pid)
		}
		if cmd.Process.Pid > math.MaxInt32 {
			t.Fatalf("unexpected child pid %d", cmd.Process.Pid)
		}
		p.pid.Store(int32(cmd.Process.Pid)) //nolint:gosec // G115: checked above
		p.running.Store(true)
		p.externalDone = make(chan struct{})

		relayDone := make(chan struct{})
		reaped := make(chan struct{})
		relayRead := newStderrRelayReader(read, stderrDrainGrace)
		go func() {
			defer close(relayDone)
			p.relayStderrFrom(relayRead)
		}()

		pg := &pluginGroup{name: p.config.Name, pid: cmd.Process.Pid}
		p.monitorCmd(cmd, relayDone, relayRead, reaped, pg, nil)
		<-p.externalDone

		return p, logs.String()
	}

	t.Run("non-zero exit warns with doctor code", func(t *testing.T) {
		p, gotLog := runMonitoredChild(t, "ext-exit-nonzero", "printf 'cause line\\n' >&2; exit 7")
		require.Equal(t, ExitedWith("exit status 7"), p.ExitStatus())
		require.Contains(t, gotLog, "level=WARN")
		require.Contains(t, gotLog, "forked plugin exited with a non-zero status; read its log lines above for the cause")
		require.Contains(t, gotLog, "plugin=ext-exit-nonzero")
		require.Contains(t, gotLog, `status="exit status 7"`)
		require.Contains(t, gotLog, "code="+diagnostic.CodeDoctorPluginCrashed)
	})

	t.Run("zero exit stays silent", func(t *testing.T) {
		p, gotLog := runMonitoredChild(t, "ext-exit-zero", "exit 0")
		require.Equal(t, ExitedWith("exit status 0"), p.ExitStatus())
		require.Empty(t, gotLog, "clean exit 0 must not emit a WARN log")
	})
}

// TestPluginStopGraceExceedsExitGrace verifies the shutdown grace invariants
// under both production (!race) and race-instrumented (-race) builds.
//
// VALIDATES: pluginStopGrace is strictly greater than pluginExitGrace and
// pluginExitGrace is at least one second under both build modes.
// PREVENTS: a widened exit grace exceeding StopInOrder's stop budget and
// reporting false doctor-plugin-stop-cleanup-late failures.
func TestPluginStopGraceExceedsExitGrace(t *testing.T) {
	require.GreaterOrEqual(t, pluginExitGrace, time.Second,
		"pluginExitGrace must stay at least 1s so orderly stderr flushes finish")
	require.Greater(t, pluginStopGrace, pluginExitGrace,
		"pluginStopGrace must exceed pluginExitGrace so StopInOrder does not report late cleanup prematurely")
}
