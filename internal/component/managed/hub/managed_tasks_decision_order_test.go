// VALIDATES: spec-fleet-ui-9 -- a divergence decision is newer than every
// configuration write queued before it, and older than one written after it.
// PREVENTS: a decision the device took being shown to the operator as canceled
// because an earlier write reached the task model late.

package hub

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/test/sim"
)

const decisionOrderDevice = "edge-01"

func decisionOrderTask(t *testing.T, srv *ManagedServer, id string) FleetTask {
	t.Helper()
	require.NotEmpty(t, id)
	task, err := srv.tasks.GetTask(id)
	require.NoError(t, err)
	require.Len(t, task.Targets, 1)
	return task
}

// The server is never started, so no worker empties the queue: the write is
// still queued when the decision is recorded, on every run.
func TestRevertDecisionFollowsTheWriteQueuedBeforeIt(t *testing.T) {
	clk := sim.NewFakeClock(time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC))
	srv, reader := newPushTestServer(t, clk, []string{decisionOrderDevice}, map[string][]byte{
		decisionOrderDevice: []byte("v0"),
	})
	served := reader.Set(decisionOrderDevice, "v1")
	srv.observeClientConfigWrite(ClientConfigKey(decisionOrderDevice))

	id := srv.RecordDivergenceRevertTask(decisionOrderDevice, "bob", "held-version", served)
	srv.drainPushTaskQueue()

	decision := decisionOrderTask(t, srv, id)
	require.Equal(t, TaskStateWaiting, decision.State)
	require.Equal(t, TaskTargetWaiting, decision.Targets[0].State)
	_, push := findOnlyPushTarget(t, srv.tasks, decisionOrderDevice)
	require.Equal(t, TaskTargetReplaced, push.State)
	require.Equal(t, id, push.ReplacedByTask)

	require.NoError(t, srv.tasks.ApplyPushAnswer(PushAnswerEvent{
		Device: decisionOrderDevice, OK: true, Version: served, At: clk.Now(),
	}, srv.currentHubVersionForTask))
	require.Equal(t, TaskStateSucceeded, decisionOrderTask(t, srv, id).State)
}

func TestAdoptDecisionFollowsTheWriteQueuedBeforeIt(t *testing.T) {
	clk := sim.NewFakeClock(time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC))
	srv, reader := newPushTestServer(t, clk, []string{decisionOrderDevice}, map[string][]byte{
		decisionOrderDevice: []byte("v0"),
	})
	reader.Set(decisionOrderDevice, "v1")
	srv.observeClientConfigWrite(ClientConfigKey(decisionOrderDevice))

	id, err := srv.RunDivergenceAdopt(decisionOrderDevice, "alice", "cli", func() (string, error) {
		adopted := reader.Set(decisionOrderDevice, "v2-adopted")
		srv.observeClientConfigWrite(ClientConfigKey(decisionOrderDevice))
		return adopted, nil
	})
	require.NoError(t, err)
	srv.drainPushTaskQueue()

	decision := decisionOrderTask(t, srv, id)
	require.Equal(t, TaskStateWaiting, decision.State)
	_, push := findOnlyPushTarget(t, srv.tasks, decisionOrderDevice)
	require.Equal(t, TaskTargetReplaced, push.State)
	require.Equal(t, id, push.ReplacedByTask)
}

func TestWriteAfterAdoptReplacesTheDecision(t *testing.T) {
	clk := sim.NewFakeClock(time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC))
	srv, reader := newPushTestServer(t, clk, []string{decisionOrderDevice}, map[string][]byte{
		decisionOrderDevice: []byte("v0"),
	})
	var newer string
	id, err := srv.RunDivergenceAdopt(decisionOrderDevice, "alice", "cli", func() (string, error) {
		adopted := reader.Set(decisionOrderDevice, "v1-adopted")
		srv.observeClientConfigWrite(ClientConfigKey(decisionOrderDevice))
		// Another writer commits before the adopt returns.
		newer = reader.Set(decisionOrderDevice, "v2-newer")
		srv.observeClientConfigWrite(ClientConfigKey(decisionOrderDevice))
		return adopted, nil
	})
	require.NoError(t, err)
	srv.drainPushTaskQueue()

	decision := decisionOrderTask(t, srv, id)
	require.Equal(t, TaskStateCanceled, decision.State)
	require.Equal(t, TaskTargetReplaced, decision.Targets[0].State)
	_, push := findOnlyPushTarget(t, srv.tasks, decisionOrderDevice)
	require.Equal(t, newer, push.WantedVersion)
	require.Equal(t, TaskTargetWaiting, push.State)
}
