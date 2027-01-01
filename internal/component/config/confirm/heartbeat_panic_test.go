package confirm

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/core/crashlog"
)

// defectiveHeartbeat meets a Ze defect in every heartbeat.
type defectiveHeartbeat struct{}

func (defectiveHeartbeat) Exchange(context.Context, uint64) (HeartbeatAnswer, error) {
	panic("boom: heartbeat defect")
}

// TestMonitoredWindowHeartbeatPanicReverts meets a Ze defect inside the first heartbeat.
//
// VALIDATES: spec-commit-monitored AC-11 for a connection that Ze can no longer use: the
// defect reads as a closed connection, the change goes back at once, the defect is
// counted, and the worker serves the next write.
// PREVENTS: a defect in the code of a session that ends the daemon, and a change that
// stays with nobody watching it.
func TestMonitoredWindowHeartbeatPanicReverts(t *testing.T) {
	t.Cleanup(crashlog.SetCrashDirForTest(t.TempDir()))
	before, declared := writeGuard.Panics(taskHeartbeat)
	require.True(t, declared, "the count exists before the first panic")
	monitoredTest(t, reachable, func(t *testing.T, f *monitoredFixture) {
		monitor := Monitor{Heartbeat: defectiveHeartbeat{}, Interval: time.Second, LossLimit: 3}
		require.NoError(t, f.window.Monitored("alice", time.Minute, false, monitor, f.daemon.commit("v2")))
		f.ended(10*time.Millisecond, "v1", contract.MonitoredClosed)
		require.NoError(t, WriteOutside(f.window, WriteChange, func() error { return nil }))
	})
	count, _ := writeGuard.Panics(taskHeartbeat)
	assert.Equal(t, before+1, count)
}
