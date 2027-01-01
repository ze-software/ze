// VALIDATES: a retry that is refused as a whole creates no task and asks about no
// further device.
// PREVENTS: a refused retry leaving a canceled task in the list, which would also
// cover the devices of the first task.

package hub

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRefusedRetryCreatesNoTask(t *testing.T) {
	s, _, orig := newRetryTestStore(t,
		FleetTaskTargetInput{Device: "d1", State: TaskTargetFailed},
		FleetTaskTargetInput{Device: "d2", State: TaskTargetFailed},
		FleetTaskTargetInput{Device: "d3", State: TaskTargetFailed},
	)
	errDenied := errors.New("the authorizer refused d2")
	var refusal error
	var judged []string
	_, err := s.RetryTask(FleetTaskRetryRequest{
		TaskID: orig.ID,
		Actor:  "bob",
		RightCheck: func(device string) (bool, string) {
			judged = append(judged, device)
			if device == "d2" {
				refusal = errDenied
				return false, "refused"
			}
			return true, ""
		},
		Refuse: func() error { return refusal },
	})
	require.ErrorIs(t, err, errDenied)
	require.Equal(t, []string{"d1", "d2"}, judged)
	require.Len(t, s.ListTasks().Tasks, 1)

	// The refusal covers nothing: the next retry takes all three devices.
	res, err := s.RetryTask(FleetTaskRetryRequest{TaskID: orig.ID, Actor: "alice"})
	require.NoError(t, err)
	require.Len(t, res.Task.Targets, 3)
}
