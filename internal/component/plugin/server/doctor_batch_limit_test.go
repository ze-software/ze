// Design: docs/architecture/doctor-and-health-checks.md -- the limits of one plugin's batch of doctor checks
// Related: doctor_worker.go -- executeBatch and DoctorUncheckedError, the code under test
// Related: drift.go -- collectPluginDriftWithin, the same rule for the drift checks

package server

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/drift"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// uncheckedOutcome requires that outcome says its check has no answer.
func uncheckedOutcome(t *testing.T, outcome DoctorCheckOutcome) *DoctorUncheckedError {
	t.Helper()
	var unchecked *DoctorUncheckedError
	require.ErrorAs(t, outcome.Err, &unchecked, "check %s", outcome.Check)
	assert.Nil(t, outcome.Output, "check %s", outcome.Check)
	return unchecked
}

// TestDoctorHungPluginEndsItsBatchInOneLimit runs four checks of a plugin that
// answers the first one only.
//
// VALIDATES: the check that gets no answer takes one limit, the checks after it are
// not sent, and each of them says that it was not checked and which check is the cause.
// PREVENTS: a hung plugin with nine checks taking nine limits, which ends show doctor.
// Red when: executeBatch calls the plugin again after a check ran out of time.
func TestDoctorHungPluginEndsItsBatchInOneLimit(t *testing.T) {
	const limit = 100 * time.Millisecond
	var asked []string
	worker := newDoctorWorker("hung", func(ctx context.Context, check string) (*rpc.DoctorCheckOutput, error) {
		asked = append(asked, check)
		if check == "answers" {
			return &rpc.DoctorCheckOutput{}, nil
		}
		<-ctx.Done()
		return nil, ctx.Err()
	})

	checks := []string{"answers", "hangs", "third", "fourth"}
	outcomes, ok := worker.executeBatch(t.Context(), newDoctorCheckBatchRequest(checks, limit))

	require.True(t, ok)
	assert.Equal(t, []string{"answers", "hangs"}, asked, "the plugin was asked again after it hung")
	require.Len(t, outcomes, len(checks))
	for i, check := range checks {
		assert.Equal(t, check, outcomes[i].Check)
	}
	require.NoError(t, outcomes[0].Err)
	require.NotNil(t, outcomes[0].Output)

	hung := uncheckedOutcome(t, outcomes[1])
	assert.Equal(t, "not checked, because the plugin did not answer within 100ms", hung.Error())
	assert.False(t, hung.OutOfBatchTime)
	for _, outcome := range outcomes[2:] {
		skipped := uncheckedOutcome(t, outcome)
		assert.Equal(t, `not checked, because the plugin did not answer its check "hangs" in time`, skipped.Error())
		assert.False(t, skipped.OutOfBatchTime)
	}
}

// TestDoctorSlowChecksStopAtTheBatchLimit runs ten checks that each answer inside
// their own limit.
//
// VALIDATES: all the checks of a plugin share plugin.DoctorBatchChecks limits, and the
// ones left over say that the time of the plugin ran out, not that it hangs.
// PREVENTS: a slow plugin taking one limit for each check it declares.
// Red when: executeBatch bounds each check and not the batch: all ten are then asked.
func TestDoctorSlowChecksStopAtTheBatchLimit(t *testing.T) {
	const (
		limit  = 500 * time.Millisecond
		answer = 300 * time.Millisecond
	)
	asked := 0
	worker := newDoctorWorker("slow", func(ctx context.Context, _ string) (*rpc.DoctorCheckOutput, error) {
		asked++
		select {
		case <-time.After(answer):
			return &rpc.DoctorCheckOutput{}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})

	checks := []string{"c0", "c1", "c2", "c3", "c4", "c5", "c6", "c7", "c8", "c9"}
	outcomes, ok := worker.executeBatch(t.Context(), newDoctorCheckBatchRequest(checks, limit))

	require.True(t, ok)
	require.Len(t, outcomes, len(checks))
	require.NoError(t, outcomes[0].Err)
	// Each check takes 300ms or more, so at most four can start inside one second.
	assert.LessOrEqual(t, asked, 4, "the batch has no limit of its own")
	for _, outcome := range outcomes[4:] {
		unchecked := uncheckedOutcome(t, outcome)
		assert.Equal(t, "not checked, because the 1s for all the checks of the plugin ran out", unchecked.Error())
		assert.True(t, unchecked.OutOfBatchTime)
	}
}

// TestDriftSweepOutOfTimeBlamesNoPlugin sweeps a plugin with two subsystems when the
// time of the sweep is over, and when it ends during the first check.
//
// VALIDATES: each subsystem that was not asked says that the time for all the checks
// ran out.
// PREVENTS: a second subsystem that says its plugin did not answer an earlier check,
// when the plugin was never asked, or had less than the time of a check.
// Red when: collectPluginDriftWithin counts a plugin as silent because the sweep ended.
func TestDriftSweepOutOfTimeBlamesNoPlugin(t *testing.T) {
	s, _ := newLifecycleStartupServer(t)
	pm := process.NewProcessManager(nil)
	s.procManager.Store(pm)
	engineSide, pluginSide := net.Pipe()
	t.Cleanup(func() {
		_ = engineSide.Close()
		_ = pluginSide.Close()
	})
	conn := ipc.NewPluginConn(engineSide, engineSide)
	bridge := rpc.NewDirectBridge()
	t.Cleanup(bridge.CloseCallbacks)
	bridge.SetReady()
	conn.SetBridge(bridge)
	proc := process.NewProcess(plugin.PluginConfig{Name: "two", Internal: true})
	markProcessRunning(t, proc)
	proc.SetStage(plugin.StageRunning)
	proc.SetConn(conn)
	require.NoError(t, pm.Add("two", proc))
	require.NoError(t, s.registerPluginDriftSubsystems(proc, []string{"t-1", "t-2"}))

	const notAsked = "not checked, because the time for all the checks ran out"

	over, cancelOver := context.WithTimeout(t.Context(), 0)
	defer cancelOver()
	reports := s.collectPluginDriftWithin(over, "", time.Minute)
	require.Len(t, reports, 2)
	for _, report := range reports {
		assert.Equal(t, drift.StatusError, report.Status, report.Subsystem)
		assert.Equal(t, notAsked, report.Error, report.Subsystem)
	}
	assert.Empty(t, bridge.CallbackCh(), "a check was sent after the sweep was over")

	short, cancelShort := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancelShort()
	reports = s.collectPluginDriftWithin(short, "", time.Minute)
	require.Len(t, reports, 2)
	assert.Equal(t, "the time for all the checks ran out before the plugin answered", reports[0].Error)
	assert.Equal(t, notAsked, reports[1].Error)
	assert.Len(t, bridge.CallbackCh(), 1, "the second subsystem was asked after the sweep was over")
}
