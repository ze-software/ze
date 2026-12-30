// Design: docs/architecture/plugin/rib-storage-design.md -- current replay obligations.
// Related: replay_run.go -- how a run ends: nothingStored, endFailedRead
// Related: replay_budget_test.go -- replayRig, the scripted engine and receive store
package rr

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	replayRigClientReset = "ze request peer 192.0.2.2 teardown 4"
	replayRigStoreGone   = `the command "` + ribevents.ReplayRoutesCommand + `" is not available: plugin "bgp-adj-rib-in" serves it and is not running (stopped, failed, or still starting)`
)

// gateColdRoutes makes the store refuse the eligibility of every route but
// rig.member until the returned function is called. A replay that meets such a route
// before the call fails and is owed.
func (rig *replayRig) gateColdRoutes() (allow func()) {
	rig.rr.receiveGate = replayRigGate
	allowed := false
	rig.eligible = func(context.Context) (json.RawMessage, error) {
		if allowed {
			return json.RawMessage(`{"answers":[true]}`), nil
		}
		return nil, errors.New("the receive store refused")
	}
	return func() { allowed = true }
}

// VALIDATES: a repeat that finds no store after stored routes reached the client is a
// failed replay that is not repeated: no End-of-RIB request, no report, no debt, and
// an error that names the client's reset. When no stored route reached the client,
// the same repeat has nothing to send and reports.
// PREVENTS: a part of a table that is reported as the whole one.
func TestRepeatAfterTheStoreWentAway(t *testing.T) {
	for _, test := range []struct {
		name     string
		partial  bool
		want     []string
		severity string
		fix      string
	}{
		{name: "a page was written", partial: true, want: []string{"page", "rule"}, severity: statusError, fix: replayRigClientReset},
		{name: "no page was written", want: []string{"rule", "eor", "ready"}, severity: doctorSeverityWarning, fix: "ze request plugin restart bgp-adj-rib-in"},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				rig := newReplayRig(t)
				rig.gateColdRoutes()
				if test.partial {
					rig.pages = append(rig.pages, replayRigPage{routes: []rpc.StoredRoute{rig.member}, more: true})
				}
				rig.pages = append(rig.pages, replayRigPage{routes: []rpc.StoredRoute{rig.cold}})
				rig.replay(t)
				require.NotNil(t, rig.rr.peers[rig.client].replayDebt, "the first run leaves a repeat owed")

				rig.pages = []replayRigPage{{refusal: errors.New(replayRigStoreGone)}}
				rig.repeat(t)
				require.Equal(t, test.want, rig.sent())
				require.Nil(t, rig.rr.peers[rig.client].replayDebt, "nothing is repeated")
				rows, err := rig.rr.replayDoctorCheck(replayDoctorName)
				require.NoError(t, err)
				require.Len(t, rows, 1)
				require.Equal(t, test.severity, rows[0].Severity)
				require.Equal(t, test.fix, rows[0].Fix)
			})
		})
	}
}

// VALIDATES: the event and the doctor row of a failed read that is not repeated say
// that the client misses stored routes and that nothing repeats the replay, and give
// the command that starts a whole one.
// PREVENTS: a report that sends the operator back to the command that printed it.
func TestUnrepeatedReplayNamesItsRepair(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newReplayRig(t)
		rig.pages = []replayRigPage{{refusal: errors.New("the receive store refused")}}
		rig.replay(t)
		rows, err := rig.rr.replayDoctorCheck(replayDoctorName)
		require.NoError(t, err)
		require.Len(t, rows, 1)
		require.Equal(t, statusError, rows[0].Severity)
		require.Len(t, rig.issues, 1)
		for _, message := range []string{rows[0].Message, rig.issues[0].Message} {
			require.Contains(t, message, "the peer misses stored routes")
			require.Contains(t, message, "bgp-rr does not repeat this replay")
			require.Contains(t, message, "the receive store refused")
		}
		require.Equal(t, replayRigClientReset, rows[0].Fix)
		require.Equal(t, replayRigClientReset, rig.issues[0].Fix)
	})
}

// VALIDATES: a store whose position does not move has reached the cut when it
// confirmed the source that sent the last UPDATE. It has not when a source that ended
// sent that UPDATE, because nobody asks the store about that one.
// PREVENTS: a replay that fails five seconds after the store said that it holds
// everything, and a report for a replay that lacks an ended source's last UPDATE.
func TestSourceAnswerReachesTheCut(t *testing.T) {
	for _, test := range []struct {
		name          string
		lastProcessed uint64
		want          []string
	}{
		{name: "sent by the confirmed source", lastProcessed: 80, want: []string{"page", "rule", "eor", "ready"}},
		{name: "sent by a source that ended", lastProcessed: 90, want: []string{"page", "rule"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				rig := newReplayRig(t)
				rig.question = rig.caughtUpAfter(0)
				rig.rr.lastProcessedMsgID = test.lastProcessed
				unmoved := uint64(0)
				store := &replayRigStore{rows: []rpc.StoredRoute{rig.member}, position: &unmoved, read: func() {}}
				rig.store = store.page
				rig.replay(t)
				require.Equal(t, test.want, rig.sent())
			})
		})
	}
}
