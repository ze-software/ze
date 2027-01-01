// VALIDATES: a retry judges its devices with the task store unlocked and reads the
// task again afterwards, keeps to 200 devices for a relayed command, survives a hub
// restart for a divergence decision, and delivers the configuration the hub serves now.
// PREVENTS: a slow authorizer stopping every task of the hub, two retries of one
// device, and a retry that worked being shown as canceled.

package hub

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/test/sim"
)

const retryTestKind = "test-op"

func newRetryTestStore(t *testing.T, targets ...FleetTaskTargetInput) (*ManagedTaskStore, *sim.FakeClock, FleetTask) {
	t.Helper()
	s, clk := newMemoryTaskStoreForTest(t, 200)
	s.RegisterKind(FleetTaskKindSpec{Kind: retryTestKind, Label: "Test op", CanCancel: true, CanRetry: true})
	orig, err := s.StartOperatorTask(FleetTaskStartSpec{Kind: retryTestKind, Actor: "alice", Targets: targets})
	require.NoError(t, err)
	return s, clk, orig
}

// requireTaskStoreUnlocked stops the test rather than let it block for ever when a
// callback of the store runs under the store lock.
func requireTaskStoreUnlocked(t *testing.T, s *ManagedTaskStore) {
	t.Helper()
	free := s.mu.TryLock()
	if free {
		s.mu.Unlock()
	}
	require.True(t, free, "the device was judged while the task store was locked")
}

func TestRetryJudgesDevicesWithTheStoreUnlocked(t *testing.T) {
	s, _, orig := newRetryTestStore(t,
		FleetTaskTargetInput{Device: "d1", State: TaskTargetFailed},
		FleetTaskTargetInput{Device: "d2", State: TaskTargetFailed},
	)
	judged := 0
	res, err := s.RetryTask(FleetTaskRetryRequest{
		TaskID: orig.ID,
		Actor:  "bob",
		RightCheck: func(string) (bool, string) {
			requireTaskStoreUnlocked(t, s)
			judged++
			return true, ""
		},
	})
	require.NoError(t, err)
	require.Equal(t, 2, judged)
	require.Len(t, res.Task.Targets, 2)
}

func TestRetryReadsTheTaskAgainAfterTheJudgement(t *testing.T) {
	t.Run("another retry took the device", func(t *testing.T) {
		s, _, orig := newRetryTestStore(t, FleetTaskTargetInput{Device: "d1", State: TaskTargetFailed})
		var other FleetTaskRetryResult
		_, err := s.RetryTask(FleetTaskRetryRequest{
			TaskID: orig.ID,
			Actor:  "alice",
			RightCheck: func(string) (bool, string) {
				requireTaskStoreUnlocked(t, s)
				var otherErr error
				other, otherErr = s.RetryTask(FleetTaskRetryRequest{TaskID: orig.ID, Actor: "bob"})
				require.NoError(t, otherErr)
				return true, ""
			},
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), other.Task.ID)
		require.Len(t, s.ListTasks().Tasks, 2)
	})

	t.Run("the task was dropped", func(t *testing.T) {
		s, clk, orig := newRetryTestStore(t, FleetTaskTargetInput{Device: "d1", State: TaskTargetFailed})
		_, err := s.RetryTask(FleetTaskRetryRequest{
			TaskID: orig.ID,
			Actor:  "alice",
			RightCheck: func(string) (bool, string) {
				requireTaskStoreUnlocked(t, s)
				clk.Add(time.Second)
				_, startErr := s.StartOperatorTask(FleetTaskStartSpec{
					Kind:    retryTestKind,
					Actor:   "alice",
					Targets: []FleetTaskTargetInput{{Device: "d2", State: TaskTargetSucceeded}},
				})
				require.NoError(t, startErr)
				require.NoError(t, s.SetMaxFinished(1))
				return true, ""
			},
		})
		require.ErrorIs(t, err, ErrTaskNotFound)
		require.Len(t, s.ListTasks().Tasks, 1)
	})

	t.Run("a device nobody judged is left out and named", func(t *testing.T) {
		s, _, orig := newRetryTestStore(t,
			FleetTaskTargetInput{Device: "d1", State: TaskTargetFailed},
			FleetTaskTargetInput{Device: "d2", State: TaskTargetFailed},
		)
		first, err := s.RetryTask(FleetTaskRetryRequest{
			TaskID:     orig.ID,
			Actor:      "bob",
			RightCheck: func(device string) (bool, string) { return device == "d1", "no right" },
		})
		require.NoError(t, err)

		res, err := s.RetryTask(FleetTaskRetryRequest{
			TaskID: orig.ID,
			Actor:  "alice",
			RightCheck: func(device string) (bool, string) {
				requireTaskStoreUnlocked(t, s)
				require.Equal(t, "d2", device)
				_, cancelErr := s.CancelTask(first.Task.ID, "bob")
				require.NoError(t, cancelErr)
				return true, ""
			},
		})
		require.NoError(t, err)
		require.Len(t, res.Task.Targets, 1)
		require.Equal(t, "d2", res.Task.Targets[0].Device)
		require.Len(t, res.LeftOut, 1)
		require.Equal(t, "d1", res.LeftOut[0].Device)
		require.Contains(t, res.LeftOut[0].Reason, "retry the task again")
	})

	t.Run("a device that failed meanwhile is not blamed on another retry", func(t *testing.T) {
		s, _, orig := newRetryTestStore(t,
			FleetTaskTargetInput{Device: "d1", State: TaskTargetFailed},
			FleetTaskTargetInput{Device: "d2", State: TaskTargetWaiting},
		)
		res, err := s.RetryTask(FleetTaskRetryRequest{
			TaskID: orig.ID,
			Actor:  "alice",
			RightCheck: func(string) (bool, string) {
				requireTaskStoreUnlocked(t, s)
				require.NoError(t, s.UpdateTarget(orig.ID, "d2", FleetTaskTargetUpdate{State: TaskTargetFailed}))
				return true, ""
			},
		})
		require.NoError(t, err)
		require.Len(t, res.LeftOut, 1)
		require.Equal(t, "d2", res.LeftOut[0].Device)
		require.NotContains(t, res.LeftOut[0].Reason, "another retry")
		require.Contains(t, res.LeftOut[0].Reason, "retry the task again")
	})
}

// A relayed command may start on every device of a label, and is retried on at most 200.
func TestRelayedCommandRetryKeepsToItsDeviceBound(t *testing.T) {
	s, _ := newMemoryTaskStoreForTest(t, 200)
	orig, err := s.StartOperatorTask(FleetTaskStartSpec{
		Kind:    TaskKindRelayedCommand,
		Actor:   "alice",
		Targets: makeTargets("d", FleetTaskToolDevicesMax+50, TaskTargetFailed),
	})
	require.NoError(t, err)

	judged := 0
	_, err = s.RetryTask(FleetTaskRetryRequest{
		TaskID:     orig.ID,
		Actor:      "alice",
		RightCheck: func(string) (bool, string) { judged++; return true, "" },
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "200")
	require.Equal(t, FleetTaskToolDevicesMax+1, judged, "the authorizer is not asked past the bound")
	require.Len(t, s.ListTasks().Tasks, 1)

	allowed := 0
	res, err := s.RetryTask(FleetTaskRetryRequest{
		TaskID: orig.ID,
		Actor:  "alice",
		RightCheck: func(string) (bool, string) {
			if allowed == FleetTaskToolDevicesMax {
				return false, "no right"
			}
			allowed++
			return true, ""
		},
	})
	require.NoError(t, err)
	require.Len(t, res.Task.Targets, FleetTaskToolDevicesMax)
}

func TestDivergenceDecisionIsRetriedAfterARestart(t *testing.T) {
	clk := sim.NewFakeClock(time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC))
	mem := storage.CreateMemory()
	s1, err := NewManagedTaskStore(ManagedTaskStoreConfig{Store: mem, Now: clk.Now})
	require.NoError(t, err)
	require.NoError(t, s1.LoadFromStore())
	decision, err := s1.StartDivergenceDecisionTask(DivergenceDecisionSpec{
		Device:        "edge-01",
		Actor:         "alice",
		Action:        DivergenceActionRevert,
		DeviceVersion: "1111111111111111",
		HubVersion:    "2222222222222222",
		WantedVersion: "2222222222222222",
		Connected:     true,
	})
	require.NoError(t, err)
	require.NoError(t, s1.UpdateTarget(decision.ID, "edge-01", FleetTaskTargetUpdate{State: TaskTargetFailed, Reason: "timeout"}))
	require.NoError(t, s1.Flush(t.Context()))

	s2, err := NewManagedTaskStore(ManagedTaskStoreConfig{Store: mem, Now: clk.Now})
	require.NoError(t, err)
	require.NoError(t, s2.LoadFromStore())
	requireDecision := func(task *FleetTask) {
		t.Helper()
		require.Equal(t, DivergenceActionRevert, task.DivergenceAction)
		require.Equal(t, "1111111111111111", task.DivergenceDeviceVersion)
		require.Equal(t, "2222222222222222", task.DivergenceHubVersion)
	}
	loaded, err := s2.GetTask(decision.ID)
	require.NoError(t, err)
	requireDecision(&loaded)

	// The retry names the decision too, so it can be retried in its turn.
	res, err := s2.RetryTask(FleetTaskRetryRequest{TaskID: decision.ID, Actor: "alice"})
	require.NoError(t, err)
	requireDecision(&res.Task)
}

func TestConfigPushRetryDeliversWhatTheHubServesNow(t *testing.T) {
	clk := sim.NewFakeClock(time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC))
	srv, reader := newPushTestServer(t, clk, []string{"edge-01", "edge-02", "edge-03"}, nil)

	failPush := func(device string) string {
		t.Helper()
		version := reader.Set(device, device+" v1")
		require.NoError(t, srv.tasks.ApplyPushWrite(PushWriteEvent{
			Device: device, Version: version, VersionKnown: true, Connected: true, WriteAt: clk.Now(),
		}, PushDeviceFact{}, srv.currentHubVersionForTask))
		require.NoError(t, srv.tasks.ApplyPushAnswer(PushAnswerEvent{
			Device: device, Version: version, Reason: "bad asn", At: clk.Now(),
		}, srv.currentHubVersionForTask))
		task, target := findOnlyPushTarget(t, srv.tasks, device)
		require.Equal(t, TaskTargetFailed, target.State)
		return task.ID
	}

	first := failPush("edge-01")
	fixed := reader.Set("edge-01", "edge-01 v2")
	clk.Add(time.Minute)
	res, err := srv.tasks.RetryTask(FleetTaskRetryRequest{TaskID: first, Actor: "bob"})
	require.NoError(t, err)
	require.Equal(t, fixed, res.Task.Targets[0].WantedVersion)

	// An answer from before the retry does not settle it. The one after it does.
	require.NoError(t, srv.tasks.ApplyPushAnswer(PushAnswerEvent{
		Device: "edge-01", OK: true, Version: fixed, At: clk.Now().Add(-time.Second),
	}, srv.currentHubVersionForTask))
	got, err := srv.tasks.GetTask(res.Task.ID)
	require.NoError(t, err)
	require.Equal(t, TaskTargetPending, got.Targets[0].State)
	require.NoError(t, srv.tasks.ApplyPushAnswer(PushAnswerEvent{
		Device: "edge-01", OK: true, Version: fixed, At: clk.Now(),
	}, srv.currentHubVersionForTask))
	got, err = srv.tasks.GetTask(res.Task.ID)
	require.NoError(t, err)
	require.Equal(t, TaskStateSucceeded, got.State)

	// A device the hub has nothing to send, or cannot read, is left out with the reason.
	for device, row := range map[string]struct {
		readErr error
		reason  string
	}{
		"edge-02": {readErr: ErrClientConfigNotFound, reason: "no configuration for this device"},
		"edge-03": {readErr: errors.New("input/output error"), reason: "cannot read the configuration"},
	} {
		failed := failPush(device)
		reader.SetErr(device, row.readErr)
		refused, retryErr := srv.tasks.RetryTask(FleetTaskRetryRequest{TaskID: failed, Actor: "bob"})
		require.Error(t, retryErr)
		require.Len(t, refused.LeftOut, 1)
		require.Equal(t, device, refused.LeftOut[0].Device)
		require.Contains(t, refused.LeftOut[0].Reason, row.reason)
	}
}
