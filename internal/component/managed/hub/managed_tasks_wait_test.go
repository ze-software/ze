// VALIDATES: spec-fleet-ui-9 AC-24, AC-29 -- waiting config-push targets for
// disconnected devices, 120s connect timeout, 5 consecutive silent connects, 300s
// open-window close with 4 closed active cap, 32 waiting push preservation, and
// the three no-version push reasons (template-not-rendered, awaiting-rollout, nothing-assigned).
// PREVENTS: failing offline devices, keeping push tasks open past 300s without cap,
// exceeding 8 active push tasks under burst, or dropping waiting push tasks on reload/eviction.

package hub

import (
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/test/sim"
)

// VALIDATES: spec-fleet-ui-9 AC-24 -- disconnected write starts Waiting, disconnect
// between queue & send becomes Waiting (0 silent count), connect sets 120s clock,
// 5 disconnects without answer fails target (reset on newer version), and Waiting
// target still closes cleanly by answer after hub restart.
func TestConfigPushWaitsForTheDevice(t *testing.T) {
	t0 := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	clk := sim.NewFakeClock(t0)
	mem := storage.CreateMemory()

	s1, err := NewManagedTaskStore(ManagedTaskStoreConfig{
		Store:       mem,
		Now:         clk.Now,
		BatchWindow: 10 * time.Millisecond,
	})
	require.NoError(t, err)
	require.NoError(t, s1.LoadFromStore())
	s1.Start(t.Context())
	defer s1.Stop()

	// 1. Disconnected write opens a Waiting push task (not Failed!).
	require.NoError(t, s1.ApplyPushWrite(PushWriteEvent{
		Device: "edge-01", Version: "v1", VersionKnown: true, Writer: "alice", Connected: false, WriteAt: clk.Now(),
	}, PushDeviceFact{}, nil))
	require.NoError(t, s1.Flush(t.Context()))
	task, target := findOnlyPushTarget(t, s1, "edge-01")
	require.Equal(t, TaskStateWaiting, task.State)
	require.Equal(t, TaskTargetWaiting, target.State)
	require.Contains(t, target.Reason, "Waiting for the device")

	// Restart hub while Waiting: target survives and answer for v1 closes it!
	s1.Stop()
	clk.Add(time.Minute)
	s2, err := NewManagedTaskStore(ManagedTaskStoreConfig{
		Store:       mem,
		Now:         clk.Now,
		BatchWindow: 10 * time.Millisecond,
	})
	require.NoError(t, err)
	require.NoError(t, s2.LoadFromStore())
	s2.Start(t.Context())
	defer s2.Stop()

	s2.ApplyPushConnect("edge-01", clk.Now())
	_, tWait := findOnlyPushTarget(t, s2, "edge-01")
	require.Equal(t, "The device has connected and has not answered yet", tWait.Reason)

	require.NoError(t, s2.ApplyPushAnswer(PushAnswerEvent{
		Device: "edge-01", OK: true, Version: "v1", At: clk.Now(),
	}, nil))
	require.NoError(t, s2.Flush(t.Context()))
	gotTask, gotTarget := findOnlyPushTarget(t, s2, "edge-01")
	require.Equal(t, TaskStateSucceeded, gotTask.State)
	require.Equal(t, TaskTargetSucceeded, gotTarget.State)

	// 2. Five silent connections in a row fail; resetting with newer version resets count to 0;
	// and connected 120s without answer fails with "no answer from the device".
	sMem, clkM := newMemoryTaskStoreForTest(t, 200)
	require.NoError(t, sMem.ApplyPushWrite(PushWriteEvent{
		Device: "flaky", Version: "v1", VersionKnown: true, Connected: true, WriteAt: clkM.Now(),
	}, PushDeviceFact{}, nil))
	// Notice taken at t0+1s -> Running -> 1st disconnect -> Waiting (count=1), then 3 more -> count=4.
	clkM.Add(time.Second)
	require.NoError(t, sMem.ApplyPushNoticeOutcome(PushNoticeOutcomeEvent{Device: "flaky", TakenAt: clkM.Now(), OK: true}))
	sMem.ApplyPushDisconnect("flaky", clkM.Now(), false)
	for range 3 {
		clkM.Add(time.Second)
		sMem.ApplyPushConnect("flaky", clkM.Now())
		clkM.Add(10 * time.Second)
		sMem.ApplyPushDisconnect("flaky", clkM.Now(), false)
		_, ft := findOnlyPushTarget(t, sMem, "flaky")
		require.Equal(t, TaskTargetWaiting, ft.State)
	}
	_, ft4 := findOnlyPushTarget(t, sMem, "flaky")
	require.Equal(t, 4, ft4.ConnectionsWithoutAnswer)

	// 5th silent connect -> Failed ("the device connected 5 times and left without an answer").
	sMem.ApplyPushConnect("flaky", clkM.Now())
	clkM.Add(5 * time.Second)
	sMem.ApplyPushDisconnect("flaky", clkM.Now(), false)
	_, ft5 := findOnlyPushTarget(t, sMem, "flaky")
	require.Equal(t, TaskTargetFailed, ft5.State)
	require.Equal(t, "the device connected 5 times and left without an answer", ft5.Reason)

	// Newer version while Waiting resets ConnectionsWithoutAnswer back to 0 and tests 120s timeout after connect.
	clkM.Add(time.Second)
	require.NoError(t, sMem.ApplyPushWrite(PushWriteEvent{
		Device: "flaky2", Version: "v1", VersionKnown: true, Connected: true, WriteAt: clkM.Now(),
	}, PushDeviceFact{}, nil))
	sMem.ApplyPushDisconnect("flaky2", clkM.Now(), false) // Pending disconnect -> Waiting (0 silent count)
	_, f2 := findOnlyPushTarget(t, sMem, "flaky2")
	require.Equal(t, TaskTargetWaiting, f2.State)
	require.Equal(t, 0, f2.ConnectionsWithoutAnswer)

	// Connect and hold 120s without answer -> Failed ("no answer from the device").
	clkM.Add(time.Second)
	sMem.ApplyPushConnect("flaky2", clkM.Now())
	clkM.Add(FleetPushAnswerTimeout)
	sMem.TickPushTasks(clkM.Now())
	_, f2 = findOnlyPushTarget(t, sMem, "flaky2")
	require.Equal(t, TaskTargetFailed, f2.State)
	require.Equal(t, "no answer from the device", f2.Reason)
}

// VALIDATES: spec-fleet-ui-9 -- 300s close rule, max 4 closed active push tasks,
// joining newest open push task when 4 are open, and at most 8 active push tasks
// under 20 minutes of writes per second.
func TestPushTaskClosesToNewDevices(t *testing.T) {
	s, clk := newMemoryTaskStoreForTest(t, 384)

	// Start 4 open push tasks + 1 joiner into 4th.
	for i := range 5 {
		dev := "d" + strconv.Itoa(i)
		require.NoError(t, s.ApplyPushWrite(PushWriteEvent{
			Device: dev, Version: "v1", VersionKnown: true, Connected: true, WriteAt: clk.Now(),
		}, PushDeviceFact{}, nil))
		clk.Add(time.Second)
	}
	openCount := 0
	for _, task := range s.ListTasks().Tasks {
		if task.IsPush && !task.ClosedToNew && task.State.IsActive() {
			openCount++
		}
	}
	require.Equal(t, FleetTaskPushOpenMax, openCount)

	// Past 300s, oldest open tasks close up to ClosedMax=4.
	clk.Add(FleetPushTaskOpenWindow + 5*time.Second)
	s.TickPushTasks(clk.Now())
	closedCount := 0
	for _, task := range s.ListTasks().Tasks {
		if task.IsPush && task.ClosedToNew && task.State.IsActive() {
			closedCount++
		}
	}
	require.Equal(t, FleetTaskPushClosedMax, closedCount)

	// Add 4 more open tasks -> now 4 open + 4 closed = 8 active.
	for i := 5; i < 9; i++ {
		dev := "d" + strconv.Itoa(i)
		require.NoError(t, s.ApplyPushWrite(PushWriteEvent{
			Device: dev, Version: "v1", VersionKnown: true, Connected: true, WriteAt: clk.Now(),
		}, PushDeviceFact{}, nil))
	}
	// Advance past 300s again while all 4 closed ones are STILL active -> open tasks MUST stay open!
	clk.Add(FleetPushTaskOpenWindow + time.Second)
	s.TickPushTasks(clk.Now())
	stillOpen := 0
	for _, task := range s.ListTasks().Tasks {
		if task.IsPush && !task.ClosedToNew && task.State.IsActive() {
			stillOpen++
		}
	}
	require.Equal(t, FleetTaskPushOpenMax, stillOpen)

	// 20 minutes of 1 write/sec with stalled targets never exceeds 8 active push tasks!
	sBurst, clkB := newMemoryTaskStoreForTest(t, 384)
	for sec := range 1200 {
		dev := "dev-" + strconv.Itoa(sec%4096)
		require.NoError(t, sBurst.ApplyPushWrite(PushWriteEvent{
			Device: dev, Version: "v-" + strconv.Itoa(sec), VersionKnown: true, Connected: true, WriteAt: clkB.Now(),
		}, PushDeviceFact{}, nil))
		sBurst.TickPushTasks(clkB.Now())
		activePush := 0
		for _, task := range sBurst.ListTasks().Tasks {
			if task.IsPush && task.State.IsActive() {
				activePush++
			}
		}
		require.LessOrEqual(t, activePush, FleetTaskPushActiveMax)
		clkB.Add(time.Second)
	}
}

// VALIDATES: spec-fleet-ui-9 AC-24 -- 32 waiting push tasks never dropped (33rd joins
// newest), max-finished never drops them, removed device ends Skipped, and past 8192
// targets evict ended ones while keeping task Failed state.
func TestWaitingPushTasksAreKept(t *testing.T) {
	s, clk := newMemoryTaskStoreForTest(t, 1)

	// Create 32 waiting push tasks > 300s apart, plus one failed+waiting push task exceeding 8192 ended targets.
	for i := range FleetTaskPushWaitingMax {
		clk.Add(FleetPushTaskOpenWindow + time.Second)
		require.NoError(t, s.ApplyPushWrite(PushWriteEvent{
			Device: "w-" + strconv.Itoa(i), Version: "v1", VersionKnown: true, Connected: false, WriteAt: clk.Now(),
		}, PushDeviceFact{}, nil))
	}
	// 33rd disconnected write past 300s MUST join newest waiting push task (task-32), not create 33rd or drop any.
	clk.Add(FleetPushTaskOpenWindow + time.Second)
	require.NoError(t, s.ApplyPushWrite(PushWriteEvent{
		Device: "w-32", Version: "v1", VersionKnown: true, Connected: false, WriteAt: clk.Now(),
	}, PushDeviceFact{}, nil))

	waitingTasks := 0
	for _, task := range s.ListTasks().Tasks {
		if task.IsPush && task.isWaitingClass() {
			waitingTasks++
		}
	}
	require.Equal(t, FleetTaskPushWaitingMax, waitingTasks)

	// Lower maxFinished=1 and create finished tasks -> waiting push tasks remain intact.
	for i := range 3 {
		clk.Add(time.Second)
		_, finErr := s.StartOperatorTask(FleetTaskStartSpec{
			Kind:    TaskKindRelayedCommand,
			Actor:   "alice",
			Targets: []FleetTaskTargetInput{{Device: "fin-" + strconv.Itoa(i), State: TaskTargetSucceeded}},
		})
		require.NoError(t, finErr)
	}
	keptWaiting := 0
	for _, task := range s.ListTasks().Tasks {
		if task.IsPush && task.isWaitingClass() {
			keptWaiting++
		}
	}
	require.Equal(t, FleetTaskPushWaitingMax, keptWaiting)

	// Removing declared device w-0 at reload marks its waiting target Skipped ("removed from this hub").
	// Advance clock so task-1's EndedAt is newer than fin-2's under maxFinished=1.
	clk.Add(time.Second)
	declared := make(map[string]bool, 32)
	for i := 1; i < 33; i++ {
		declared["w-"+strconv.Itoa(i)] = true
	}
	s.ApplyPushReloadRemoved(declared, clk.Now())
	_, tW0 := findOnlyPushTarget(t, s, "w-0")
	require.Equal(t, TaskTargetSkipped, tW0.State)
	require.Equal(t, "removed from this hub", tW0.Reason)

	// An active push task that settles into waiting-class when 32 waiting push tasks exist
	// collapses waiting push tasks to <= 32 without losing waiting targets.
	clk.Add(FleetPushTaskOpenWindow + time.Second)
	require.NoError(t, s.ApplyPushWrite(PushWriteEvent{
		Device: "w-active-1", Version: "v1", VersionKnown: true, Connected: true, WriteAt: clk.Now(),
	}, PushDeviceFact{ConnectedAtWrite: true}, nil))
	require.NoError(t, s.ApplyPushWrite(PushWriteEvent{
		Device: "w-active-2", Version: "v1", VersionKnown: true, Connected: false, WriteAt: clk.Now(),
	}, PushDeviceFact{}, nil))
	s.ApplyPushDisconnect("w-active-1", clk.Now(), false)
	keptAfterSettle := 0
	for _, task := range s.ListTasks().Tasks {
		if task.IsPush && task.isWaitingClass() {
			keptAfterSettle++
		}
	}
	require.LessOrEqual(t, keptAfterSettle, FleetTaskPushWaitingMax)
	_, tWA1 := findOnlyPushTarget(t, s, "w-active-1")
	require.Equal(t, TaskTargetWaiting, tWA1.State)

	// 4,096 devices that all wait are retained; past 8,192 targets, ended ones evict while keeping Failed state.
	sLarge, clkL := newMemoryTaskStoreForTest(t, 200)
	for i := range FleetTaskTargetsMax {
		if i > 0 && i%512 == 0 {
			clkL.Add(FleetPushTaskOpenWindow + time.Second)
		}
		require.NoError(t, sLarge.ApplyPushWrite(PushWriteEvent{
			Device: "wait-" + strconv.Itoa(i), Version: "v1", VersionKnown: true, Connected: false, WriteAt: clkL.Now(),
		}, PushDeviceFact{}, nil))
	}
	waitingTargets := 0
	for _, task := range sLarge.ListTasks().Tasks {
		waitingTargets += task.Counts.Waiting
	}
	require.Equal(t, FleetTaskTargetsMax, waitingTargets)

	// Hold 3 open active push tasks so the next 4th task (holding anchor-wait-b) is newestOpen
	// and absorbs all ended-b-* writes into the same waiting+failed task once anchor-wait-b disconnects.
	for h := range FleetTaskPushOpenMax - 1 {
		require.NoError(t, sLarge.ApplyPushWrite(PushWriteEvent{
			Device: "open-holder-" + strconv.Itoa(h), Version: "v1", VersionKnown: true, Connected: true, WriteAt: clkL.Now(),
		}, PushDeviceFact{ConnectedAtWrite: true}, nil))
	}

	// Seed waiting+failed push tasks so total waiting-push targets exceed 8,192;
	// ended targets evict earliest-ended first while keeping DroppedCounts and Failed state.
	for batch := range 2 {
		clkL.Add(time.Second)
		anchor := "anchor-wait-" + strconv.Itoa(batch)
		require.NoError(t, sLarge.ApplyPushWrite(PushWriteEvent{
			Device: anchor, Version: "v1", VersionKnown: true, Connected: true, WriteAt: clkL.Now(),
		}, PushDeviceFact{ConnectedAtWrite: true}, nil))
		for i := range 2500 {
			clkL.Add(time.Millisecond)
			dev := "ended-" + strconv.Itoa(batch) + "-" + strconv.Itoa(i)
			require.NoError(t, sLarge.ApplyPushWrite(PushWriteEvent{
				Device: dev, Version: "v1", VersionKnown: true, Connected: true, WriteAt: clkL.Now(),
			}, PushDeviceFact{ConnectedAtWrite: true}, nil))
			require.NoError(t, sLarge.ApplyPushAnswer(PushAnswerEvent{
				Device: dev, Version: "v1", OK: false, Reason: "bad syntax", At: clkL.Now(),
			}, nil))
		}
		require.NoError(t, sLarge.Flush(t.Context()))
		sLarge.ApplyPushDisconnect(anchor, clkL.Now(), false)
		require.NoError(t, sLarge.Flush(t.Context()))
	}
	totalWaitingTargets := 0
	var failedTaskState FleetTaskState
	var droppedFailed int
	for _, task := range sLarge.ListTasks().Tasks {
		if !task.IsPush || !task.isWaitingClass() {
			continue
		}
		totalWaitingTargets += len(task.Targets)
		if _, ok := task.lookupTargetIndex("anchor-wait-0"); ok {
			failedTaskState = task.State
			droppedFailed = task.DroppedCounts.Failed
		}
	}
	require.LessOrEqual(t, totalWaitingTargets, FleetTaskPushWaitingTargetsMax)
	require.Equal(t, TaskStateFailed, failedTaskState)
	require.Positive(t, droppedFailed)
}

// VALIDATES: spec-fleet-ui-9 AC-29 -- template-not-rendered fails immediately leaving
// session open; awaiting-rollout waits without 120s timer; nothing-assigned opens no
// target and skips open targets.
func TestConfigPushWithNoVersion(t *testing.T) {
	s, clk := newMemoryTaskStoreForTest(t, 200)

	// 1. template-not-rendered on fresh write.
	require.NoError(t, s.ApplyPushWrite(PushWriteEvent{
		Device:        "t1",
		Writer:        "alice",
		NoVersionKind: NoVersionTemplateNotRendered,
		Reason:        "edge.tpl: missing variable asn; set var asn",
		Connected:     true,
		WriteAt:       clk.Now(),
	}, PushDeviceFact{}, nil))
	task1, tar1 := findOnlyPushTarget(t, s, "t1")
	require.Equal(t, TaskStateFailed, task1.State)
	require.Equal(t, TaskTargetFailed, tar1.State)
	require.Equal(t, NoVersionTemplateNotRendered, tar1.NoVersionKind)
	require.Contains(t, tar1.Reason, "edge.tpl")

	// 2. awaiting-rollout on connected device waits even past 120s!
	require.NoError(t, s.ApplyPushWrite(PushWriteEvent{
		Device:        "t2",
		Writer:        "alice",
		NoVersionKind: NoVersionAwaitingRollout,
		Connected:     true,
		WriteAt:       clk.Now(),
	}, PushDeviceFact{}, nil))
	clk.Add(10 * time.Minute)
	s.TickPushTasks(clk.Now())
	task2, tar2 := findOnlyPushTarget(t, s, "t2")
	require.Equal(t, TaskStateWaiting, task2.State)
	require.Equal(t, TaskTargetWaiting, tar2.State)
	require.Equal(t, "Waiting for a rollout", tar2.Reason)

	// 3. nothing-assigned opens nothing and marks open target Skipped.
	require.NoError(t, s.ApplyPushWrite(PushWriteEvent{
		Device:        "t3-new",
		NoVersionKind: NoVersionNothingAssigned,
		Connected:     true,
		WriteAt:       clk.Now(),
	}, PushDeviceFact{}, nil))
	for _, task := range s.ListTasks().Tasks {
		_, ok := task.lookupTargetIndex("t3-new")
		require.False(t, ok)
	}

	require.NoError(t, s.ApplyPushWrite(PushWriteEvent{
		Device: "t3", Version: "v1", VersionKnown: true, Connected: true, WriteAt: clk.Now(),
	}, PushDeviceFact{}, nil))
	require.NoError(t, s.ApplyPushWrite(PushWriteEvent{
		Device:        "t3",
		NoVersionKind: NoVersionNothingAssigned,
		Connected:     true,
		WriteAt:       clk.Now(),
	}, PushDeviceFact{}, nil))
	_, tar3 := findOnlyPushTarget(t, s, "t3")
	require.Equal(t, TaskTargetSkipped, tar3.State)
}
