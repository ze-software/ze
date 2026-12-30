// Design: docs/architecture/plugin/rib-storage-design.md -- live changes beside a replay.
// Related: forward_queue.go -- the lane of a source
// Related: forward_ended_source_test.go -- the same lane behind the event handler of the plugin
// Related: replay_retry.go -- oweReplay, which ends the use of lanes and tells a first failure from a repeat
// Related: replay_budget_test.go -- replayRig, the scripted engine and receive store
package rr

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: a lane that exists takes every UPDATE of its source at once, both while the
// first replay of a client runs and after it. The engine gets every UPDATE once and in its
// order. A lane that emptied is gone.
// PREVENTS: an event goroutine that waits for a lane, which waits for a client. The caller
// here is the only goroutine of the bubble that could let the worker go, so a call that
// waits ends the test as a deadlock.
func TestForwardLaneNeverHoldsItsCaller(t *testing.T) {
	const last = uint64(200)
	for _, test := range []struct {
		name string
		held bool
	}{
		{name: "the first replay of a client runs", held: true},
		{name: "no first replay runs", held: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				written := make(chan struct{})
				var forwarded []uint64
				d := newRRForwardDispatcher(func(task rrForwardTask) {
					<-written
					forwarded = append(forwarded, task.msgID)
				})
				source := rrOriginalFixture(t, "192.0.2.1", 701, 41)
				require.True(t, d.enqueueIf(rrForwardTask{source: source, msgID: 1}, true))
				synctest.Wait() // The worker took it, and waits for the slow client.
				for id := uint64(2); id <= last; id++ {
					require.True(t, d.enqueueIf(rrForwardTask{source: source, msgID: id}, test.held))
				}
				require.Empty(t, forwarded, "control: the first UPDATE still waits for its client")

				close(written)
				synctest.Wait()
				want := make([]uint64, 0, last)
				for id := uint64(1); id <= last; id++ {
					want = append(want, id)
				}
				require.Equal(t, want, forwarded)
				require.False(t, d.enqueueIf(rrForwardTask{source: source, msgID: last + 1}, false), "the caller forwards it itself again")
				d.stop()
			})
		})
	}
}

// VALIDATES: from the stop on, a lane that still works takes no UPDATE and the caller
// keeps it. The stop returns when the lane has handed over what it had taken.
// PREVENTS: a stop that never ends because its source goes on, and an UPDATE whose place
// in the forward gate nobody leaves.
// The stop during a forward of the event goroutine: TestStopEndsTheForwardOfAnEvent.
func TestStoppedLaneTakesNoForward(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		written := make(chan struct{})
		forwarded := 0
		d := newRRForwardDispatcher(func(rrForwardTask) {
			<-written
			forwarded++
		})
		source := rrOriginalFixture(t, "192.0.2.1", 701, 41)
		require.True(t, d.enqueueIf(rrForwardTask{source: source, msgID: 1}, true))
		require.True(t, d.enqueueIf(rrForwardTask{source: source, msgID: 2}, false))
		stopped := false
		go func() {
			d.stop()
			stopped = true
		}()
		synctest.Wait()
		require.False(t, stopped, "the lane still has two UPDATEs")
		require.False(t, d.enqueueIf(rrForwardTask{source: source, msgID: 3}, true), "the caller keeps the UPDATE")
		close(written)
		synctest.Wait()
		require.True(t, stopped)
		require.Equal(t, 2, forwarded)
	})
}

// VALIDATES: the first run of a replay ends the use of lanes also when it failed, with a
// repeat owed or without one. The failed read stays in the doctor check.
// PREVENTS: a client for which every live change goes through a lane until its session
// ends, because its replay is never reported.
func TestFailedReplayLeavesNoLane(t *testing.T) {
	refused := errors.New("the receive store refused")
	for _, test := range []struct {
		name  string
		owed  bool
		setup func(rig *replayRig)
	}{
		{name: "page refused, not repeated", setup: func(rig *replayRig) {
			rig.pages = []replayRigPage{{refusal: refused}}
		}},
		{name: "eligibility refused, repeat owed", owed: true, setup: func(rig *replayRig) {
			rig.gateColdRoutes()
			rig.pages = []replayRigPage{{routes: []rpc.StoredRoute{rig.cold}}}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				rig := newReplayRig(t)
				test.setup(rig)
				_, held := rig.rr.targetsWithHold(rig.source, family.Family{})
				require.True(t, held, "control: the peer-up owes a report")
				rig.replay(t)
				targets, held := rig.rr.targetsWithHold(rig.source, family.Family{})
				require.Len(t, targets, 1, "the client still gets the live changes")
				require.False(t, held)
				require.Equal(t, test.owed, rig.rr.peers[rig.client].replayDebt != nil)
				rows, err := rig.rr.replayDoctorCheck(replayDoctorName)
				require.NoError(t, err)
				require.Len(t, rows, 1)
				require.Contains(t, rows[0].Message, "the receive store refused")
			})
		})
	}
}

// VALIDATES: a replay that is owed raises one error at its first failure and none at the
// repeats that fail again, whether a read, a written route or the report failed. The
// doctor row has the cause of the last run. A new problem after a success is raised.
// PREVENTS: an error and a log line for each received UPDATE while a store refuses.
func TestRepeatedFailureIsReportedOnce(t *testing.T) {
	cause := "the first refusal"
	refuse := func() error { return errors.New(cause) }
	for _, test := range []struct {
		name string
		code string
		fail func(rig *replayRig, failing *bool)
	}{
		{name: "read", code: replayDoctorCode, fail: func(rig *replayRig, failing *bool) {
			rig.question = func(context.Context) (bool, error) {
				if *failing {
					return false, refuse()
				}
				return true, nil
			}
		}},
		{name: "End-of-RIB request", code: replayDoctorCode, fail: failFinalStep("eor", refuse)},
		{name: "report", code: codeDoctorBGPSessionReadyFailed, fail: failFinalStep("ready", refuse)},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				rig := newReplayRig(t)
				published, queue := startRRDoctorQueue(t, rig.rr)
				raised := func() int {
					queue.Flush()
					count := 0
					for _, issue := range published.snapshot() {
						if issue.Code == test.code {
							count++
						}
					}
					return count
				}
				cause = "the first refusal"
				failing := true
				test.fail(rig, &failing)
				rig.replay(t)
				require.Equal(t, 1, raised())
				cause = "the last refusal"
				for range 3 {
					rig.repeat(t)
				}
				require.Equal(t, 1, raised(), "a repeat that fails again raises nothing")
				debt := rig.rr.peers[rig.client].replayDebt
				require.NotNil(t, debt)
				require.ErrorContains(t, debt.cause, "the last refusal")

				failing = false
				rig.repeat(t)
				require.Nil(t, rig.rr.peers[rig.client].replayDebt)
				failing = true
				rig.rr.captureReplaySources(rig.target())
				rig.rr.replayForPeer(t.Context(), rig.target(), 17, make(chan struct{}))
				require.Equal(t, 2, raised(), "a failure after a success is a new one")
			})
		})
	}
}

// failFinalStep refuses one of the last two steps of a replay while failing is true.
func failFinalStep(refused string, refuse func() error) func(*replayRig, *bool) {
	return func(rig *replayRig, failing *bool) {
		rig.store = (&replayRigStore{rows: []rpc.StoredRoute{rig.member}, position: ptrTo(replayRigPosition), read: func() {}}).page
		rig.final = func(_ context.Context, step string) (json.RawMessage, error) {
			if step != refused {
				return nil, nil
			}
			if *failing {
				return nil, refuse()
			}
			return nil, nil
		}
	}
}

func ptrTo(value uint64) *uint64 { return &value }
