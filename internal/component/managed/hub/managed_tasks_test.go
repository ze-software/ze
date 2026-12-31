// VALIDATES: spec-fleet-ui-9 AC-2, AC-18, AC-19 -- task model state table,
// bounds, waiting push target moves, answer size caps, cancel, and safe retry.
// PREVENTS: over-capacity task classes, stale task state derivation, hanging
// canceled tasks, or duplicate concurrent retries.

package hub

import (
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/test/sim"
)

func newMemoryTaskStoreForTest(t *testing.T, maxFinished int) (*ManagedTaskStore, *sim.FakeClock) {
	t.Helper()
	t0 := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	clk := sim.NewFakeClock(t0)
	s, err := NewManagedTaskStore(ManagedTaskStoreConfig{
		MaxFinished: maxFinished,
		Now:         clk.Now,
	})
	require.NoError(t, err)
	return s, clk
}

func makeTargets(prefix string, count int, state FleetTaskTargetState) []FleetTaskTargetInput {
	out := make([]FleetTaskTargetInput, 0, count)
	for i := range count {
		out = append(out, FleetTaskTargetInput{
			Device: prefix + "-" + strconv.Itoa(i),
			Writer: "alice",
			State:  state,
		})
	}
	return out
}

// VALIDATES: spec-fleet-ui-9 -- every row of the task state derivation table,
// pairwise target combinations, and a waiting target settling after another failed.
func TestTaskStateFollowsItsTargets(t *testing.T) {
	s, clk := newMemoryTaskStoreForTest(t, 200)
	s.RegisterKind(FleetTaskKindSpec{Kind: "test-op", Label: "Test op", CanCancel: true, CanRetry: true})

	// All Pending -> Pending.
	tPending, err := s.StartOperatorTask(FleetTaskStartSpec{
		Kind:    "test-op",
		Actor:   "alice",
		Targets: makeTargets("dev", 2, TaskTargetPending),
	})
	require.NoError(t, err)
	require.Equal(t, TaskStatePending, tPending.State)

	// One Running + one Pending -> Running.
	require.NoError(t, s.UpdateTarget(tPending.ID, "dev-0", FleetTaskTargetUpdate{State: TaskTargetRunning}))
	got, err := s.GetTask(tPending.ID)
	require.NoError(t, err)
	require.Equal(t, TaskStateRunning, got.State)

	// Running + Succeeded -> Running.
	require.NoError(t, s.UpdateTarget(tPending.ID, "dev-0", FleetTaskTargetUpdate{State: TaskTargetSucceeded}))
	require.NoError(t, s.UpdateTarget(tPending.ID, "dev-1", FleetTaskTargetUpdate{State: TaskTargetRunning}))
	got, err = s.GetTask(tPending.ID)
	require.NoError(t, err)
	require.Equal(t, TaskStateRunning, got.State)

	// Succeeded + Failed -> Partly failed.
	require.NoError(t, s.UpdateTarget(tPending.ID, "dev-1", FleetTaskTargetUpdate{State: TaskTargetFailed, Reason: "refused"}))
	got, err = s.GetTask(tPending.ID)
	require.NoError(t, err)
	require.Equal(t, TaskStatePartlyFailed, got.State)

	// Succeeded + Skipped/Replaced -> Succeeded.
	tSkipOk, err := s.StartOperatorTask(FleetTaskStartSpec{
		Kind:  "test-op",
		Actor: "alice",
		Targets: []FleetTaskTargetInput{
			{Device: "s1", State: TaskTargetSucceeded},
			{Device: "s2", State: TaskTargetSkipped, Reason: "undeclared"},
			{Device: "s3", State: TaskTargetReplaced, Reason: "Replaced by a newer version"},
		},
	})
	require.NoError(t, err)
	require.Equal(t, TaskStateSucceeded, tSkipOk.State)

	// All Skipped/Replaced -> Canceled with the reason of its targets.
	tAllSkipped, err := s.StartOperatorTask(FleetTaskStartSpec{
		Kind:  "test-op",
		Actor: "alice",
		Targets: []FleetTaskTargetInput{
			{Device: "x1", State: TaskTargetSkipped, Reason: "not declared"},
			{Device: "x2", State: TaskTargetReplaced, Reason: "Moved"},
		},
	})
	require.NoError(t, err)
	require.Equal(t, TaskStateCanceled, tAllSkipped.State)
	require.Equal(t, "not declared", tAllSkipped.Reason)

	// Failed + Waiting -> Task state Failed while still in waiting class;
	// when the waiting target later Succeeds, task transitions to Partly failed in finished class.
	clk.Add(time.Second)
	tWaitFail, err := s.StartOperatorTask(FleetTaskStartSpec{
		Kind:  "test-op",
		Actor: "alice",
		Targets: []FleetTaskTargetInput{
			{Device: "w1", State: TaskTargetFailed, Reason: "error"},
			{Device: "w2", State: TaskTargetWaiting},
		},
	})
	require.NoError(t, err)
	require.Equal(t, TaskStateFailed, tWaitFail.State)
	require.Equal(t, 1, tWaitFail.Counts.Waiting)

	clk.Add(time.Minute)
	require.NoError(t, s.UpdateTarget(tWaitFail.ID, "w2", FleetTaskTargetUpdate{State: TaskTargetSucceeded}))
	got, err = s.GetTask(tWaitFail.ID)
	require.NoError(t, err)
	require.Equal(t, TaskStatePartlyFailed, got.State)
	require.Equal(t, 0, got.Counts.Waiting)

	// Waiting + Succeeded -> Waiting.
	tWaitOk, err := s.StartOperatorTask(FleetTaskStartSpec{
		Kind:  "test-op",
		Actor: "alice",
		Targets: []FleetTaskTargetInput{
			{Device: "wo1", State: TaskTargetSucceeded},
			{Device: "wo2", State: TaskTargetWaiting},
		},
	})
	require.NoError(t, err)
	require.Equal(t, TaskStateWaiting, tWaitOk.State)

	// Direct derive check for interruptedOnRestart and Unknown.
	st, rsn := DeriveTaskState(true, false, FleetTaskTargetCounts{Total: 2, Succeeded: 1, Unknown: 1}, "")
	require.Equal(t, TaskStateFailed, st)
	require.Equal(t, "hub restarted", rsn)
	st2, _ := DeriveTaskState(false, false, FleetTaskTargetCounts{Total: 2, Unknown: 2}, "")
	require.Equal(t, TaskStateFailed, st2)
	st3, _ := DeriveTaskState(false, true, FleetTaskTargetCounts{Total: 2, Canceled: 1, Succeeded: 1}, "")
	require.Equal(t, TaskStateCanceled, st3)
}

// VALIDATES: spec-fleet-ui-9 AC-18 -- every capacity, target, answer, and retention
// bound, including moving waiting targets instead of dropping waiting push tasks.
func TestTaskBoundsRefuseOrJoin(t *testing.T) {
	// ValidateHubTasksMaxFinished range 1..384.
	require.NoError(t, ValidateHubTasksMaxFinished(1))
	require.NoError(t, ValidateHubTasksMaxFinished(384))
	require.Error(t, ValidateHubTasksMaxFinished(0))
	require.Error(t, ValidateHubTasksMaxFinished(385))

	// 1. Operator active max = 24; 25th refused naming bound and show fleet task.
	s, _ := newMemoryTaskStoreForTest(t, 200)
	var activeIDs []string
	for i := range FleetTaskOperatorActiveMax {
		task, err := s.StartOperatorTask(FleetTaskStartSpec{
			Kind:    TaskKindRelayedCommand,
			Actor:   "alice",
			Targets: []FleetTaskTargetInput{{Device: "d-" + strconv.Itoa(i), State: TaskTargetRunning}},
		})
		require.NoError(t, err)
		activeIDs = append(activeIDs, task.ID)
	}
	_, err := s.StartOperatorTask(FleetTaskStartSpec{
		Kind:    TaskKindRelayedCommand,
		Actor:   "alice",
		Targets: []FleetTaskTargetInput{{Device: "d-25", State: TaskTargetRunning}},
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "24")
	require.Contains(t, err.Error(), "show fleet task")

	// Finishing one frees an active slot.
	require.NoError(t, s.UpdateTarget(activeIDs[0], "d-0", FleetTaskTargetUpdate{State: TaskTargetSucceeded}))
	_, err = s.StartOperatorTask(FleetTaskStartSpec{
		Kind:    TaskKindRelayedCommand,
		Actor:   "alice",
		Targets: []FleetTaskTargetInput{{Device: "d-25", State: TaskTargetRunning}},
	})
	require.NoError(t, err)

	// 2. Operator task > 4096 targets refused; diagnostic-run > 200 targets refused.
	_, err = s.StartOperatorTask(FleetTaskStartSpec{
		Kind:    TaskKindRelayedCommand,
		Actor:   "alice",
		Targets: makeTargets("too-many", FleetTaskTargetsMax+1, TaskTargetPending),
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "4096")

	_, err = s.StartOperatorTask(FleetTaskStartSpec{
		Kind:    TaskKindDiagnosticRun,
		Actor:   "alice",
		ToolID:  "system-version",
		Targets: makeTargets("diag", FleetTaskToolDevicesMax+1, TaskTargetPending),
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "200")

	// 3. Operator active target records bound = 32768 (8 tasks x 4096).
	sOpTargets, _ := newMemoryTaskStoreForTest(t, 200)
	for i := range 8 {
		_, startErr := sOpTargets.StartOperatorTask(FleetTaskStartSpec{
			Kind:    TaskKindRelayedCommand,
			Actor:   "alice",
			Targets: makeTargets("t"+strconv.Itoa(i), FleetTaskTargetsMax, TaskTargetRunning),
		})
		require.NoError(t, startErr)
	}
	_, err = sOpTargets.StartOperatorTask(FleetTaskStartSpec{
		Kind:    TaskKindRelayedCommand,
		Actor:   "alice",
		Targets: []FleetTaskTargetInput{{Device: "overflow-1", State: TaskTargetRunning}},
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "32768")

	// 4. Hub push active bounds: 4 open + 4 closed = 8 active max.
	sPush, _ := newMemoryTaskStoreForTest(t, 200)
	for i := range FleetTaskPushOpenMax {
		_, startErr := sPush.StartPushTask(FleetTaskStartSpec{
			Kind:    TaskKindConfigPush,
			Actor:   "hub",
			Targets: []FleetTaskTargetInput{{Device: "open-" + strconv.Itoa(i), State: TaskTargetRunning}},
		})
		require.NoError(t, startErr)
	}
	_, err = sPush.StartPushTask(FleetTaskStartSpec{
		Kind:    TaskKindConfigPush,
		Actor:   "hub",
		Targets: []FleetTaskTargetInput{{Device: "open-5", State: TaskTargetRunning}},
	})
	require.Error(t, err)

	for i := range FleetTaskPushClosedMax {
		_, startErr := sPush.StartPushTask(FleetTaskStartSpec{
			Kind:        TaskKindConfigPush,
			Actor:       "hub",
			ClosedToNew: true,
			Targets:     []FleetTaskTargetInput{{Device: "closed-" + strconv.Itoa(i), State: TaskTargetRunning}},
		})
		require.NoError(t, startErr)
	}
	_, err = sPush.StartPushTask(FleetTaskStartSpec{
		Kind:        TaskKindConfigPush,
		Actor:       "hub",
		ClosedToNew: true,
		Targets:     []FleetTaskTargetInput{{Device: "closed-5", State: TaskTargetRunning}},
	})
	require.Error(t, err)

	// 5. Waiting push tasks bound = 32: 33rd moves waiting targets into newest without dropping tasks;
	// and > 8192 waiting push targets evicts oldest ended targets into DroppedCounts preserving Failed state.
	sWaitPush, clkWait := newMemoryTaskStoreForTest(t, 200)
	for i := range 33 {
		clkWait.Add(time.Second)
		_, startErr := sWaitPush.StartPushTask(FleetTaskStartSpec{
			Kind:    TaskKindConfigPush,
			Actor:   "hub",
			Targets: []FleetTaskTargetInput{{Device: "wp-" + strconv.Itoa(i), State: TaskTargetWaiting}},
		})
		require.NoError(t, startErr)
	}
	list := sWaitPush.ListTasks()
	waitingCount := 0
	for _, task := range list.Tasks {
		if task.isWaitingClass() {
			waitingCount++
		}
	}
	require.Equal(t, FleetTaskPushWaitingMax, waitingCount)
	// First task was not deleted; its waiting target moved to task-33 ("Moved").
	t1, err := sWaitPush.GetTask("task-1")
	require.NoError(t, err)
	require.Equal(t, TaskStateCanceled, t1.State)
	require.Equal(t, "Moved", t1.Reason)
	require.Equal(t, "task-33", t1.Targets[0].ReplacedByTask)

	// Now create one failed + waiting push task and other push tasks totaling > 8192 targets;
	// evicting oldest ended Failed target preserves TaskStateFailed via DroppedCounts.
	sWaitCap, clkCap := newMemoryTaskStoreForTest(t, 200)
	tFirst, err := sWaitCap.StartPushTask(FleetTaskStartSpec{
		Kind:    TaskKindConfigPush,
		Actor:   "hub",
		Targets: append([]FleetTaskTargetInput{{Device: "keep-wait", State: TaskTargetWaiting}}, makeTargets("ended-fail", 3000, TaskTargetFailed)...),
	})
	require.NoError(t, err)
	clkCap.Add(time.Second)
	_, err = sWaitCap.StartPushTask(FleetTaskStartSpec{
		Kind:    TaskKindConfigPush,
		Actor:   "hub",
		Targets: append([]FleetTaskTargetInput{{Device: "keep-wait-2", State: TaskTargetWaiting}}, makeTargets("ended-ok-1", 3000, TaskTargetSucceeded)...),
	})
	require.NoError(t, err)
	clkCap.Add(time.Second)
	_, err = sWaitCap.StartPushTask(FleetTaskStartSpec{
		Kind:    TaskKindConfigPush,
		Actor:   "hub",
		Targets: append([]FleetTaskTargetInput{{Device: "keep-wait-3", State: TaskTargetWaiting}}, makeTargets("ended-ok-2", 3000, TaskTargetSucceeded)...),
	})
	require.NoError(t, err)
	gotFirst, err := sWaitCap.GetTask(tFirst.ID)
	require.NoError(t, err)
	require.Equal(t, TaskStateFailed, gotFirst.State)
	require.Greater(t, gotFirst.DroppedCounts.Failed, 0)
	totalWaitingTargets := 0
	for _, task := range sWaitCap.ListTasks().Tasks {
		if task.isWaitingClass() {
			totalWaitingTargets += len(task.Targets)
		}
	}
	require.LessOrEqual(t, totalWaitingTargets, FleetTaskPushWaitingTargetsMax)

	// 6. Per-answer 16 KiB limit + per-task 4 MiB limit -> 1 KiB cap.
	sBig, _ := newMemoryTaskStoreForTest(t, 200)
	tBig, err := sBig.StartOperatorTask(FleetTaskStartSpec{
		Kind:    TaskKindRelayedCommand,
		Actor:   "alice",
		Targets: makeTargets("ans", 270, TaskTargetRunning),
	})
	require.NoError(t, err)
	over16K := strings.Repeat("A", FleetTaskAnswerBytesMax+100)
	require.NoError(t, sBig.UpdateTarget(tBig.ID, "ans-0", FleetTaskTargetUpdate{
		State:     TaskTargetSucceeded,
		HasAnswer: true,
		Answer:    over16K,
	}))
	gotBig, err := sBig.GetTask(tBig.ID)
	require.NoError(t, err)
	require.Len(t, gotBig.Targets[0].Answer, FleetTaskAnswerBytesMax)
	require.True(t, gotBig.Targets[0].AnswerTruncated)

	// Fill 4 MiB across 256 targets of 16 KiB each, then 257th gets cut to 1 KiB.
	exact16K := strings.Repeat("B", FleetTaskAnswerBytesMax)
	for i := 1; i < 257; i++ {
		require.NoError(t, sBig.UpdateTarget(tBig.ID, "ans-"+strconv.Itoa(i), FleetTaskTargetUpdate{
			State:     TaskTargetSucceeded,
			HasAnswer: true,
			Answer:    exact16K,
		}))
	}
	gotBig, err = sBig.GetTask(tBig.ID)
	require.NoError(t, err)
	require.LessOrEqual(t, len(gotBig.Targets[256].Answer), FleetTaskAnswerExcessBytesMax)
	require.True(t, gotBig.Targets[256].AnswerTruncated)

	// 7. Waiting operator max = 64 drops oldest waiting operator task.
	sWaitOp, clkWaitOp := newMemoryTaskStoreForTest(t, 200)
	for i := range FleetTaskOperatorWaitingMax + 2 {
		clkWaitOp.Add(time.Second)
		_, startErr := sWaitOp.StartOperatorTask(FleetTaskStartSpec{
			Kind:    TaskKindDivergenceResolution,
			Actor:   "alice",
			Targets: []FleetTaskTargetInput{{Device: "wop-" + strconv.Itoa(i), State: TaskTargetWaiting}},
		})
		require.NoError(t, startErr)
	}
	require.Len(t, sWaitOp.ListTasks().Tasks, FleetTaskOperatorWaitingMax)
	_, err = sWaitOp.GetTask("task-1")
	require.ErrorIs(t, err, ErrTaskNotFound)

	// 8. Finished task retention & 65536 archived target limit sets Truncated and drops finished before waiting operator.
	sFin, clkFin := newMemoryTaskStoreForTest(t, 5)
	for i := range 7 {
		clkFin.Add(time.Second)
		_, startErr := sFin.StartOperatorTask(FleetTaskStartSpec{
			Kind:    TaskKindRelayedCommand,
			Actor:   "alice",
			Targets: []FleetTaskTargetInput{{Device: "fin-" + strconv.Itoa(i), State: TaskTargetSucceeded}},
		})
		require.NoError(t, startErr)
	}
	require.Len(t, sFin.ListTasks().Tasks, 5)
	require.NoError(t, sFin.SetMaxFinished(2))
	require.Len(t, sFin.ListTasks().Tasks, 2)

	// Archived 65536 target cap keeps waiting operator until no finished remain.
	sArch, clkArch := newMemoryTaskStoreForTest(t, 384)
	wOp, err := sArch.StartOperatorTask(FleetTaskStartSpec{
		Kind:    TaskKindDivergenceResolution,
		Actor:   "alice",
		Targets: []FleetTaskTargetInput{{Device: "keep-wop", State: TaskTargetWaiting}},
	})
	require.NoError(t, err)
	for i := range 17 {
		clkArch.Add(time.Second)
		_, startErr := sArch.StartOperatorTask(FleetTaskStartSpec{
			Kind:    TaskKindRelayedCommand,
			Actor:   "alice",
			Targets: makeTargets("arch-"+strconv.Itoa(i), FleetTaskTargetsMax, TaskTargetSucceeded),
		})
		require.NoError(t, startErr)
	}
	archList := sArch.ListTasks()
	require.True(t, archList.Truncated)
	_, err = sArch.GetTask(wOp.ID)
	require.NoError(t, err)

	// 9. Waiting push answer cap 16 MiB clears oldest ended answer while preserving state.
	sWaitAns, clkWaitAns := newMemoryTaskStoreForTest(t, 200)
	ansTargets := make([]FleetTaskTargetInput, 0, 251)
	ansTargets = append(ansTargets, FleetTaskTargetInput{Device: "still-waiting", State: TaskTargetWaiting})
	for i := range 250 {
		ansTargets = append(ansTargets, FleetTaskTargetInput{Device: "done-" + strconv.Itoa(i), State: TaskTargetRunning})
	}
	wpAnsTask, err := sWaitAns.StartPushTask(FleetTaskStartSpec{
		Kind:    TaskKindConfigPush,
		Actor:   "hub",
		Targets: ansTargets,
	})
	require.NoError(t, err)
	chunk16K := strings.Repeat("Z", FleetTaskAnswerBytesMax)
	// First finish enough targets cleanly across 5 separate tasks so total waiting-push answers pass 16 MiB.
	for i := range 250 {
		clkWaitAns.Add(time.Millisecond)
		require.NoError(t, sWaitAns.UpdateTarget(wpAnsTask.ID, "done-"+strconv.Itoa(i), FleetTaskTargetUpdate{
			State:     TaskTargetSucceeded,
			HasAnswer: true,
			Answer:    chunk16K,
		}))
	}
	for b := range 4 {
		bTargets := make([]FleetTaskTargetInput, 0, 260)
		bTargets = append(bTargets, FleetTaskTargetInput{Device: "bwait-" + strconv.Itoa(b), State: TaskTargetWaiting})
		for i := range 256 {
			bTargets = append(bTargets, FleetTaskTargetInput{Device: "b-" + strconv.Itoa(b) + "-" + strconv.Itoa(i), State: TaskTargetRunning})
		}
		bt, btErr := sWaitAns.StartPushTask(FleetTaskStartSpec{
			Kind:    TaskKindConfigPush,
			Actor:   "hub",
			Targets: bTargets,
		})
		require.NoError(t, btErr)
		for i := range 256 {
			clkWaitAns.Add(time.Millisecond)
			require.NoError(t, sWaitAns.UpdateTarget(bt.ID, "b-"+strconv.Itoa(b)+"-"+strconv.Itoa(i), FleetTaskTargetUpdate{
				State:     TaskTargetSucceeded,
				HasAnswer: true,
				Answer:    chunk16K,
			}))
		}
	}
	gotWpAns, err := sWaitAns.GetTask(wpAnsTask.ID)
	require.NoError(t, err)
	require.True(t, gotWpAns.Targets[1].AnswerDropped)
	require.Equal(t, TaskTargetSucceeded, gotWpAns.Targets[1].State)
	require.Empty(t, gotWpAns.Targets[1].Answer)
}

// VALIDATES: spec-fleet-ui-9 AC-2 -- partly failed task retries only failed/unknown
// targets and honors per-device right checks leaving out unauthorized targets.
func TestTaskPartlyFailedRetriesFailedOnly(t *testing.T) {
	s, _ := newMemoryTaskStoreForTest(t, 200)
	s.RegisterKind(FleetTaskKindSpec{
		Kind:             "test-op",
		Label:            "Test op",
		CanCancel:        true,
		CanRetry:         true,
		AnswerVisibility: TaskAnswerVisibilityRelayRead,
	})

	orig, err := s.StartOperatorTask(FleetTaskStartSpec{
		Kind:  "test-op",
		Actor: "alice",
		Targets: []FleetTaskTargetInput{
			{Device: "edge-01", State: TaskTargetSucceeded},
			{Device: "edge-02", State: TaskTargetFailed, Reason: "refused"},
			{Device: "edge-03", State: TaskTargetUnknown, Reason: "Unknown: the hub restarted while this device was working"},
		},
	})
	require.NoError(t, err)
	require.Equal(t, TaskStatePartlyFailed, orig.State)

	// Bob may act on edge-02 only, not edge-03.
	res, err := s.RetryTask(FleetTaskRetryRequest{
		TaskID: orig.ID,
		Actor:  "bob",
		RightCheck: func(device string) (bool, string) {
			if device == "edge-03" {
				return false, "no right on edge-03"
			}
			return true, ""
		},
	})
	require.NoError(t, err)
	require.Equal(t, orig.ID, res.Task.RetryOf)
	require.Len(t, res.Task.Targets, 1)
	require.Equal(t, "edge-02", res.Task.Targets[0].Device)
	require.Equal(t, TaskTargetPending, res.Task.Targets[0].State)
	require.Len(t, res.LeftOut, 1)
	require.Equal(t, "edge-03", res.LeftOut[0].Device)
}

// VALIDATES: spec-fleet-ui-9 AC-19 -- concurrent retry creates one task and refuses
// the second naming it, plus all rows of "Retry is safe to press twice".
func TestTaskRetryTwiceStartsOne(t *testing.T) {
	store := newTaskFailStore()
	t0 := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	clk := sim.NewFakeClock(t0)
	s, err := NewManagedTaskStore(ManagedTaskStoreConfig{
		Store:       store,
		MaxFinished: 10,
		Now:         clk.Now,
	})
	require.NoError(t, err)
	s.RegisterKind(FleetTaskKindSpec{Kind: "test-op", Label: "Test op", CanCancel: true, CanRetry: true})

	orig, err := s.StartOperatorTask(FleetTaskStartSpec{
		Kind:  "test-op",
		Actor: "alice",
		Targets: []FleetTaskTargetInput{
			{Device: "d1", State: TaskTargetFailed, Reason: "timeout"},
		},
	})
	require.NoError(t, err)

	// Block the first retry write inside the store so a second goroutine races directly against it.
	store.blockOnKeyPrefix(store.PrefixHeader(), nil)
	firstEntered := make(chan struct{})
	releaseFirst := make(chan struct{})
	store.setWriteHook(func(key string) error {
		if strings.HasPrefix(key, store.PrefixHeader()) {
			select {
			case <-firstEntered:
			default:
				close(firstEntered)
			}
			<-releaseFirst
		}
		return nil
	})

	var wg sync.WaitGroup
	var res1, res2 FleetTaskRetryResult
	var err1, err2 error
	wg.Go(func() {
		res1, err1 = s.RetryTask(FleetTaskRetryRequest{TaskID: orig.ID, Actor: "alice"})
	})
	<-firstEntered

	wg.Go(func() {
		res2, err2 = s.RetryTask(FleetTaskRetryRequest{TaskID: orig.ID, Actor: "bob"})
	})
	// Give second goroutine time to enter lock and be rejected before releasing first write.
	time.Sleep(15 * time.Millisecond)
	close(releaseFirst)
	wg.Wait()
	store.setWriteHook(nil)

	require.NoError(t, err1)
	require.Error(t, err2)
	require.Contains(t, err2.Error(), res1.Task.ID)
	_ = res2

	// While retry is active, another retry refuses naming it.
	_, err = s.RetryTask(FleetTaskRetryRequest{TaskID: orig.ID, Actor: "alice"})
	require.Error(t, err)
	require.Contains(t, err.Error(), res1.Task.ID)

	// Cancel the retry BEFORE it started -> original can be retried again.
	_, err = s.CancelTask(res1.Task.ID, "alice")
	require.NoError(t, err)
	resAfterCancel, err := s.RetryTask(FleetTaskRetryRequest{TaskID: orig.ID, Actor: "alice"})
	require.NoError(t, err)

	// When retry ends with a result (e.g. Failed), retrying ORIGINAL is refused naming the retry.
	require.NoError(t, s.UpdateTarget(resAfterCancel.Task.ID, "d1", FleetTaskTargetUpdate{
		State:  TaskTargetFailed,
		Reason: "still down",
	}))
	require.NoError(t, s.Flush(t.Context()))
	_, err = s.RetryTask(FleetTaskRetryRequest{TaskID: orig.ID, Actor: "alice"})
	require.Error(t, err)
	require.Contains(t, err.Error(), resAfterCancel.Task.ID)

	// Evict newer retries via finished retention (MaxFinished=2) while keeping original.
	sEvict, clkEvict := newMemoryTaskStoreForTest(t, 2)
	sEvict.RegisterKind(FleetTaskKindSpec{Kind: "test-op", Label: "Test op", CanCancel: true, CanRetry: true})
	orig2, err := sEvict.StartOperatorTask(FleetTaskStartSpec{
		Kind:  "test-op",
		Actor: "alice",
		Targets: []FleetTaskTargetInput{
			{Device: "a", State: TaskTargetFailed, Reason: "err"},
			{Device: "b", State: TaskTargetWaiting},
		},
	})
	require.NoError(t, err)
	rEvict, err := sEvict.RetryTask(FleetTaskRetryRequest{TaskID: orig2.ID, Actor: "alice"})
	require.NoError(t, err)
	require.NoError(t, sEvict.UpdateTarget(rEvict.Task.ID, "a", FleetTaskTargetUpdate{State: TaskTargetFailed, Reason: "err"}))

	// Create 3 newer finished tasks so rEvict (finished) is evicted past MaxFinished=2 while orig2 (waiting) remains.
	for i := range 3 {
		clkEvict.Add(time.Second)
		_, fErr := sEvict.StartOperatorTask(FleetTaskStartSpec{
			Kind:    "test-op",
			Actor:   "alice",
			Targets: []FleetTaskTargetInput{{Device: "other-" + strconv.Itoa(i), State: TaskTargetSucceeded}},
		})
		require.NoError(t, fErr)
	}
	_, err = sEvict.GetTask(rEvict.Task.ID)
	require.ErrorIs(t, err, ErrTaskNotFound)

	// Now orig2 can be retried again because its newest retry was evicted.
	resAgain, err := sEvict.RetryTask(FleetTaskRetryRequest{TaskID: orig2.ID, Actor: "alice"})
	require.NoError(t, err)
	require.Equal(t, orig2.ID, resAgain.Task.RetryOf)
}

// VALIDATES: spec-fleet-ui-9 -- canceling an active task immediately settles Pending
// and Running targets while keeping finished results, and push tasks refuse cancel.
func TestTaskCancelAlwaysEnds(t *testing.T) {
	s, _ := newMemoryTaskStoreForTest(t, 200)
	s.RegisterKind(FleetTaskKindSpec{Kind: "test-op", Label: "Test op", CanCancel: true, CanRetry: true})

	task, err := s.StartOperatorTask(FleetTaskStartSpec{
		Kind:  "test-op",
		Actor: "alice",
		Targets: []FleetTaskTargetInput{
			{Device: "done", State: TaskTargetSucceeded},
			{Device: "hung", State: TaskTargetRunning},
			{Device: "queued", State: TaskTargetPending},
		},
	})
	require.NoError(t, err)

	canceled, err := s.CancelTask(task.ID, "bob")
	require.NoError(t, err)
	require.Equal(t, TaskStateCanceled, canceled.State)
	require.Equal(t, TaskTargetSucceeded, canceled.Targets[0].State)
	require.Equal(t, TaskTargetCanceled, canceled.Targets[1].State)
	require.Equal(t, TaskTargetCanceled, canceled.Targets[2].State)
	require.Equal(t, "Canceled before it started", canceled.Targets[2].Reason)

	// A late answer from the hung device cannot reopen or alter the canceled task.
	require.NoError(t, s.UpdateTarget(task.ID, "hung", FleetTaskTargetUpdate{State: TaskTargetSucceeded}))
	got, err := s.GetTask(task.ID)
	require.NoError(t, err)
	require.Equal(t, TaskStateCanceled, got.State)
	require.Equal(t, TaskTargetCanceled, got.Targets[1].State)

	// Push task kind refuses Cancel.
	pushTask, err := s.StartPushTask(FleetTaskStartSpec{
		Kind:    TaskKindConfigPush,
		Actor:   "hub",
		Targets: []FleetTaskTargetInput{{Device: "p1", State: TaskTargetRunning}},
	})
	require.NoError(t, err)
	_, err = s.CancelTask(pushTask.ID, "alice")
	require.ErrorIs(t, err, ErrTaskCancelRefused)
}
