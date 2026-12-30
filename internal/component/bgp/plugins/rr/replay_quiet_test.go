// Design: docs/architecture/plugin/rib-storage-design.md -- current replay obligations.
// Related: replay_retry.go -- repeatOwed, under test
// Related: replay_run.go -- failed, under test
// Related: replay_budget_test.go -- replayRig, the scripted engine and receive store
package rr

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: a replay that is owed is repeated by the plugin itself, with no UPDATE and
// no settlement after the failure, until it is complete and reported.
// PREVENTS: a healthy client that misses its table for as long as the network is quiet.
func TestOwedReplayRepeatsItselfInAQuietNetwork(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newReplayRig(t)
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		rig.rr.downCtx = ctx
		rig.rr.receiveGate = replayRigGate
		asked := 0
		rig.eligible = func(context.Context) (json.RawMessage, error) {
			asked++
			if asked == 1 {
				return nil, errors.New("the receive store refused")
			}
			return json.RawMessage(`{"answers":[true]}`), nil
		}
		rig.pages = []replayRigPage{{routes: []rpc.StoredRoute{rig.cold}}, {routes: []rpc.StoredRoute{rig.cold}}}
		rig.replay(t)
		require.NotContains(t, rig.sent(), "ready")

		time.Sleep(5 * time.Second)
		synctest.Wait()
		require.Contains(t, rig.sent(), "ready")
		rig.rr.mu.RLock()
		defer rig.rr.mu.RUnlock()
		require.Nil(t, rig.rr.peers[rig.client].replayDebt)
	})
}

// VALIDATES: a client that comes up while the import policy of a source is being changed
// is sent its table, that source included, once the change is decided. A change that
// outlasts the budget of the replay leaves the replay owed.
// PREVENTS: a table that lacks a source and is reported as complete, and a replay that is
// given up although the change ends on its own.
func TestReplayDuringAPolicyChange(t *testing.T) {
	for name, test := range map[string]struct {
		decided time.Duration
		want    []string
	}{
		"decided soon":            {decided: 5 * time.Second, want: []string{"page", "rule", "eor", "ready"}},
		"outlasts the time limit": {decided: time.Hour, want: []string{"rule"}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				rig := newReplayRig(t)
				position := replayRigPosition
				rig.store = func(args []string) ribevents.ReplayPage {
					page := ribevents.ReplayPage{Routes: []rpc.StoredRoute{}, IngestedMsgID: &position}
					if time.Since(rig.start) < test.decided {
						page.Undecided = rig.source.address.String()
						return page
					}
					if args[1] == "0" {
						page.Routes, page.LastIndex = []rpc.StoredRoute{rig.member}, 1
					}
					return page
				}
				rig.replay(t)
				require.Equal(t, test.want, rig.sent())
				debt := rig.rr.peers[rig.client].replayDebt
				if test.decided < ribevents.ReplayTimeBudget {
					require.Nil(t, debt)
					return
				}
				require.NotNil(t, debt)
				require.ErrorContains(t, debt.cause, "the import policy of peer 192.0.2.1 is being changed")
			})
		})
	}
}
