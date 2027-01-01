// VALIDATES: show fleet task of one task copies no other task, and the limit on a
// retry reaches the operator as the limit, with a command that can be pasted.
// PREVENTS: every refresh of one task copying the whole store, and a refusal that
// says no device is eligible when too many are.

package managed

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/clock"
)

func failedTargets(count int) []managedhub.FleetTaskTargetInput {
	targets := make([]managedhub.FleetTaskTargetInput, 0, count)
	for i := range count {
		targets = append(targets, managedhub.FleetTaskTargetInput{
			Device: "dev-" + strconv.Itoa(i), State: managedhub.TaskTargetFailed, Reason: "timeout",
		})
	}
	return targets
}

// A copy of a task allocates once for each of its targets, so an answer to which a
// second task adds fewer allocations than that task has targets did not copy it.
func TestShowOneTaskCopiesNoOtherTask(t *testing.T) {
	srv, _ := startAuditCommandsServer(t, clock.RealClock{}, "edge-01")
	server := registryDispatcher(t)
	small, err := srv.Tasks().StartOperatorTask(managedhub.FleetTaskStartSpec{
		Kind: managedhub.TaskKindRelayedCommand, Actor: "alice", LabelLine: "show version",
		Targets: []managedhub.FleetTaskTargetInput{{Device: "edge-01", State: managedhub.TaskTargetSucceeded}},
	})
	require.NoError(t, err)

	var resp *plugin.Response
	show := func() {
		resp = dispatchTaskCommand(t, server, "alice", fleetTaskPath+" | limit id "+small.ID)
	}
	alone := testing.AllocsPerRun(5, show)
	_, err = srv.Tasks().StartOperatorTask(managedhub.FleetTaskStartSpec{
		Kind: managedhub.TaskKindRelayedCommand, Actor: "alice", LabelLine: "show version",
		Targets: failedTargets(managedhub.FleetTaskTargetsMax),
	})
	require.NoError(t, err)
	besideBigTask := testing.AllocsPerRun(5, show)
	var shown fleetTaskDetailDoc
	decodeAnswer(t, resp, &shown)
	require.Equal(t, small.ID, shown.ID)
	assert.Less(t, besideBigTask-alone, float64(managedhub.FleetTaskTargetsMax))
}

func TestRetryOverTheLimitSaysTheLimit(t *testing.T) {
	srv, _ := startAuditCommandsServer(t, clock.RealClock{}, "edge-01")
	server := registryDispatcher(t)
	task, err := srv.Tasks().StartOperatorTask(managedhub.FleetTaskStartSpec{
		Kind: managedhub.TaskKindRelayedCommand, Actor: "alice", LabelLine: "show version",
		Targets: failedTargets(managedhub.FleetTaskToolDevicesMax + 1),
	})
	require.NoError(t, err)

	resp := dispatchTaskCommand(t, server, "alice", "request fleet task id "+task.ID+" retry")
	require.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, "at most 200 devices")
	assert.NotContains(t, resp.Error, "no retryable target")
	assert.NotContains(t, resp.Error, "<", "the fix can be pasted")
	assert.Contains(t, resp.Error, "fix: "+fleetTaskPath+" "+task.ID)
	assert.Len(t, srv.Tasks().ListTasks().Tasks, 1)
}
