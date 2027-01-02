// VALIDATES: spec-fleet-ui-9 -- a divergence decision is newer than every
// configuration write queued before it, and older than one written after it.
// PREVENTS: a decision the device took being shown to the operator as canceled
// because an earlier write reached the task model late.

package hub

import (
	"errors"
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

// VALIDATES: ManagedSuppressAdoptPush checks notice.version == ver and flushes
// buffered pendingNotices to pushTaskQueue both when a newer write arrived
// during fn and when fn fails.
// PREVENTS: losing a concurrent config-push notice on version mismatch or retry
// failure during divergence-adopt retry suppression.
func TestManagedSuppressAdoptPushVersionMismatchAndError(t *testing.T) {
	clk := sim.NewFakeClock(time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC))
	srv, reader := newPushTestServer(t, clk, []string{decisionOrderDevice}, map[string][]byte{
		decisionOrderDevice: []byte("v0"),
	})
	prev := managedDoctorSource.Swap(srv)
	t.Cleanup(func() { managedDoctorSource.CompareAndSwap(srv, prev) })

	// Case 1: fn commits v1-retry, but another writer commits v2-newer before fn returns.
	var newerVer string
	err := ManagedSuppressAdoptPush(decisionOrderDevice, "alice", func() (string, error) {
		retried := reader.Set(decisionOrderDevice, "v1-retry")
		srv.observeClientConfigWrite(ClientConfigKey(decisionOrderDevice))
		newerVer = reader.Set(decisionOrderDevice, "v2-newer")
		srv.observeClientConfigWrite(ClientConfigKey(decisionOrderDevice))
		return retried, nil
	})
	require.NoError(t, err)
	srv.drainPushTaskQueue()

	pushTask, pushTarget := findOnlyPushTarget(t, srv.tasks, decisionOrderDevice)
	require.Equal(t, newerVer, pushTarget.WantedVersion, "version mismatch during ManagedSuppressAdoptPush must flush the newer push notice")
	require.Equal(t, TaskTargetWaiting, pushTarget.State)

	// Clear waiting task before testing Case 2.
	require.NoError(t, srv.tasks.UpdateTarget(pushTask.ID, decisionOrderDevice, FleetTaskTargetUpdate{
		State: TaskTargetSucceeded,
	}))
	require.NoError(t, srv.tasks.Flush(t.Context()))

	// Case 2: fn returns an error after another writer queued v3-during-fail; must flush v3-during-fail.
	var failVer string
	err = ManagedSuppressAdoptPush(decisionOrderDevice, "alice", func() (string, error) {
		failVer = reader.Set(decisionOrderDevice, "v3-during-fail")
		srv.observeClientConfigWrite(ClientConfigKey(decisionOrderDevice))
		return "", errors.New("adopt write aborted")
	})
	require.Error(t, err)
	srv.drainPushTaskQueue()

	tasks := srv.tasks.ListTasks()
	var latestPushWanted string
	for _, task := range tasks.Tasks {
		if task.Kind == TaskKindConfigPush && task.State == TaskStateWaiting && len(task.Targets) > 0 && task.Targets[0].Device == decisionOrderDevice {
			latestPushWanted = task.Targets[0].WantedVersion
			break
		}
	}
	require.Equal(t, failVer, latestPushWanted, "fn error in ManagedSuppressAdoptPush must flush buffered push notice")

	// Case 3: ManagedDrainPushTaskQueue drains any queued push event immediately.
	require.NoError(t, srv.tasks.UpdateTarget(pushTask.ID, decisionOrderDevice, FleetTaskTargetUpdate{
		State: TaskTargetSucceeded,
	}))
	queuedVer := reader.Set(decisionOrderDevice, "v4-queued")
	srv.observeClientConfigWrite(ClientConfigKey(decisionOrderDevice))
	ManagedDrainPushTaskQueue()
	_, drainedPush := findOnlyPushTarget(t, srv.tasks, decisionOrderDevice)
	require.Equal(t, queuedVer, drainedPush.WantedVersion)
}
