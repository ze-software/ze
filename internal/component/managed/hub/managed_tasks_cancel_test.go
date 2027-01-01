// VALIDATES: a cancel of some devices of a task leaves its final state to the results
// of the others, in the stored task and in the notice of its end, and a list of tasks
// copies only what its reader selects.
// PREVENTS: one canceled device of 200 turning the outcome of the task into canceled.

package hub

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/storage"
)

func TestPartialCancelLeavesTheOutcomeToTheOtherDevices(t *testing.T) {
	cases := map[string]struct {
		allowed map[string]bool // nil cancels every device
		results map[string]FleetTaskTargetState
		want    FleetTaskState
	}{
		"the others succeed": {
			allowed: map[string]bool{"d1": true},
			results: map[string]FleetTaskTargetState{"d2": TaskTargetSucceeded, "d3": TaskTargetSucceeded},
			want:    TaskStateSucceeded,
		},
		"one of the others fails": {
			allowed: map[string]bool{"d1": true},
			results: map[string]FleetTaskTargetState{"d2": TaskTargetSucceeded, "d3": TaskTargetFailed},
			want:    TaskStatePartlyFailed,
		},
		"the others fail": {
			allowed: map[string]bool{"d1": true},
			results: map[string]FleetTaskTargetState{"d2": TaskTargetFailed, "d3": TaskTargetFailed},
			want:    TaskStateFailed,
		},
		"somebody who sees every device": {
			allowed: map[string]bool{"d1": true, "d2": true, "d3": true},
			want:    TaskStateCanceled,
		},
		"the whole task": {want: TaskStateCanceled},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			mem := storage.CreateMemory()
			var ended []FleetTaskState
			s, err := NewManagedTaskStore(ManagedTaskStoreConfig{
				Store: mem,
				OnChange: func(ch ManagedTaskChange) {
					if ch.Kind == ChangeTaskEnded {
						ended = append(ended, ch.EndedTask.State)
					}
				},
			})
			require.NoError(t, err)
			require.NoError(t, s.LoadFromStore())
			task, err := s.StartOperatorTask(FleetTaskStartSpec{
				Kind:  TaskKindDiagnosticRun,
				Actor: "alice",
				Targets: []FleetTaskTargetInput{
					{Device: "d1", State: TaskTargetRunning},
					{Device: "d2", State: TaskTargetRunning},
					{Device: "d3", State: TaskTargetRunning},
				},
			})
			require.NoError(t, err)
			_, _, err = s.CancelTaskForDevices(task.ID, "bob", tc.allowed)
			require.NoError(t, err)
			for device, state := range tc.results {
				require.NoError(t, s.UpdateTarget(task.ID, device, FleetTaskTargetUpdate{State: state}))
			}
			require.NoError(t, s.Flush(t.Context()))

			got, err := s.GetTask(task.ID)
			require.NoError(t, err)
			require.Equal(t, tc.want, got.State)
			require.Equal(t, []FleetTaskState{tc.want}, ended, "the notice of the end says the same, once")

			restarted, err := NewManagedTaskStore(ManagedTaskStoreConfig{Store: mem})
			require.NoError(t, err)
			require.NoError(t, restarted.LoadFromStore())
			got, err = restarted.GetTask(task.ID)
			require.NoError(t, err)
			require.Equal(t, tc.want, got.State)
		})
	}
}

// A copy of a task allocates once for each of its targets, so a read that allocates
// less often than the big task has targets did not copy it.
func TestTaskListCopiesOnlySelectedTasks(t *testing.T) {
	s, _ := newMemoryTaskStoreForTest(t, 200)
	_, err := s.StartOperatorTask(FleetTaskStartSpec{
		Kind:    TaskKindRelayedCommand,
		Actor:   "alice",
		Targets: makeTargets("hidden", FleetTaskTargetsMax, TaskTargetFailed),
	})
	require.NoError(t, err)
	small, err := s.StartOperatorTask(FleetTaskStartSpec{
		Kind:    TaskKindDiagnosticRun,
		Actor:   "alice",
		Targets: []FleetTaskTargetInput{{Device: "edge-01", State: TaskTargetFailed}},
	})
	require.NoError(t, err)

	everything := map[string]bool{"edge-01": true, "hidden-0": true}
	for name, filter := range map[string]FleetTaskFilter{
		"visible devices": {Visible: map[string]bool{"edge-01": true}},
		"kind":            {Visible: everything, Kind: TaskKindDiagnosticRun},
		"device":          {Visible: everything, Device: "edge-01"},
	} {
		t.Run(name, func(t *testing.T) {
			var listed FleetTaskListResult
			allocs := testing.AllocsPerRun(5, func() { listed = s.ListSelectedTasks(filter) })
			require.Len(t, listed.Tasks, 1)
			require.Equal(t, small.ID, listed.Tasks[0].ID)
			require.Less(t, allocs, float64(FleetTaskTargetsMax))
		})
	}
	require.Len(t, s.ListSelectedTasks(FleetTaskFilter{Visible: everything}).Tasks, 2)
	require.Empty(t, s.ListSelectedTasks(FleetTaskFilter{}).Tasks, "a reader who may see nothing gets nothing")
}
