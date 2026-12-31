// VALIDATES: spec-fleet-ui-9 AC-3, AC-26 -- durable task storage under
// meta/fleet/task/, restart transition to Failed/Unknown, corrupt & write
// failure handling, 250ms writer batching, and non-reused high-water numbering.
// PREVENTS: silent loss of task records, reused audit-linked task IDs, or
// over-sized JSON records exceeding ZeFS per-key limits.

package hub

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/test/sim"
	"github.com/ze-software/ze/pkg/zefs"
)

type taskFailStore struct {
	storage.Storage
	mu        sync.Mutex
	failWrite func(key string) error
	writeHook func(key string) error
	writes    atomic.Int64
}

func newTaskFailStore() *taskFailStore {
	return &taskFailStore{Storage: storage.CreateMemory()}
}

func (f *taskFailStore) PrefixHeader() string {
	return zefs.FleetTaskHeaderPrefix
}

func (f *taskFailStore) setFailWrite(fn func(key string) error) {
	f.mu.Lock()
	f.failWrite = fn
	f.mu.Unlock()
}

func (f *taskFailStore) setWriteHook(fn func(key string) error) {
	f.mu.Lock()
	f.writeHook = fn
	f.mu.Unlock()
}

func (f *taskFailStore) blockOnKeyPrefix(_ string, _ chan struct{}) {}

func (f *taskFailStore) AcquireLock(key string) (storage.WriteGuard, error) {
	guard, err := f.Storage.AcquireLock(key)
	if err != nil {
		return nil, err
	}
	return &taskFailGuard{WriteGuard: guard, parent: f}, nil
}

type taskFailGuard struct {
	storage.WriteGuard
	parent *taskFailStore
}

func (g *taskFailGuard) WriteKey(key string, data []byte) error {
	g.parent.mu.Lock()
	hook := g.parent.writeHook
	fn := g.parent.failWrite
	g.parent.mu.Unlock()
	if hook != nil {
		if err := hook(key); err != nil {
			return err
		}
	}
	if fn != nil {
		if err := fn(key); err != nil {
			return err
		}
	}
	g.parent.writes.Add(1)
	return g.WriteGuard.WriteKey(key, data)
}

// VALIDATES: spec-fleet-ui-9 AC-3 -- active tasks loaded on startup transition
// to Failed ("hub restarted") with Running->Unknown and Pending->Failed while
// preserving completed targets and keeping Waiting tasks untouched.
func TestTaskRunningAtRestartRecordedFailed(t *testing.T) {
	mem := newTaskFailStore()
	t0 := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	clk := sim.NewFakeClock(t0)

	s1, err := NewManagedTaskStore(ManagedTaskStoreConfig{
		Store:       mem,
		Now:         clk.Now,
		BatchWindow: 20 * time.Millisecond,
	})
	require.NoError(t, err)
	require.NoError(t, s1.LoadFromStore())
	s1.Start(t.Context())

	active, err := s1.StartOperatorTask(FleetTaskStartSpec{
		Kind:  TaskKindRelayedCommand,
		Actor: "alice",
		Targets: []FleetTaskTargetInput{
			{Device: "done-dev", State: TaskTargetSucceeded},
			{Device: "pend-dev", State: TaskTargetPending},
			{Device: "run-dev", State: TaskTargetRunning},
		},
	})
	require.NoError(t, err)

	waiting, err := s1.StartPushTask(FleetTaskStartSpec{
		Kind:  TaskKindConfigPush,
		Actor: "hub",
		Targets: []FleetTaskTargetInput{
			{Device: "away-dev", State: TaskTargetWaiting, WantedVersion: "v1"},
		},
	})
	require.NoError(t, err)
	require.NoError(t, s1.Flush(t.Context()))
	s1.Stop()

	clk.Add(2 * time.Minute)
	s2, err := NewManagedTaskStore(ManagedTaskStoreConfig{
		Store: mem,
		Now:   clk.Now,
	})
	require.NoError(t, err)
	require.NoError(t, s2.LoadFromStore())

	gotActive, err := s2.GetTask(active.ID)
	require.NoError(t, err)
	require.Equal(t, TaskStateFailed, gotActive.State)
	require.Equal(t, "hub restarted", gotActive.Reason)
	require.True(t, gotActive.InterruptedOnRestart)
	require.Equal(t, TaskTargetSucceeded, gotActive.Targets[0].State)
	require.Equal(t, TaskTargetFailed, gotActive.Targets[1].State)
	require.Equal(t, "not sent: the hub restarted", gotActive.Targets[1].Reason)
	require.Equal(t, TaskTargetUnknown, gotActive.Targets[2].State)
	require.Contains(t, gotActive.Targets[2].Reason, "Unknown: the hub restarted")

	gotWait, err := s2.GetTask(waiting.ID)
	require.NoError(t, err)
	require.Equal(t, TaskStateWaiting, gotWait.State)
	require.Equal(t, TaskTargetWaiting, gotWait.Targets[0].State)
}

// VALIDATES: spec-fleet-ui-9 AC-18 -- every row of Durability: operator refusal,
// async push NotSaved, 250ms batch grouping & progress barrier, restart failure
// still starting the hub, corrupt/unknown-version recovery, orphan cleanup, and
// worst-case escaped JSON byte bounds per key.
func TestTaskStoreFailures(t *testing.T) {
	// 1. Operator task refused when store refuses write -> nothing started/kept, doctor reports WriteFailed.
	store := newTaskFailStore()
	t0 := time.Date(2026, 12, 31, 11, 0, 0, 0, time.UTC)
	clk := sim.NewFakeClock(t0)
	s, err := NewManagedTaskStore(ManagedTaskStoreConfig{
		Store:       store,
		Now:         clk.Now,
		BatchWindow: 50 * time.Millisecond,
	})
	require.NoError(t, err)
	require.NoError(t, s.LoadFromStore())
	s.Start(t.Context())
	defer s.Stop()

	store.setFailWrite(func(key string) error {
		if strings.HasPrefix(key, zefs.FleetTaskHeaderPrefix) || strings.HasPrefix(key, zefs.FleetTaskTargetsPrefix) {
			return errors.New("disk full")
		}
		return nil
	})
	_, err = s.StartOperatorTask(FleetTaskStartSpec{
		Kind:    TaskKindRelayedCommand,
		Actor:   "alice",
		Targets: []FleetTaskTargetInput{{Device: "d1", State: TaskTargetPending}},
	})
	require.Error(t, err)
	require.Empty(t, s.ListTasks().Tasks)
	require.True(t, s.Health().WriteFailed)

	// 2. Push task proceeds in memory when store refuses write and marks NotSaved after flush.
	pushTask, err := s.StartPushTask(FleetTaskStartSpec{
		Kind:    TaskKindConfigPush,
		Actor:   "hub",
		Targets: []FleetTaskTargetInput{{Device: "p1", State: TaskTargetRunning}},
	})
	require.NoError(t, err)
	require.NoError(t, s.UpdateTarget(pushTask.ID, "p1", FleetTaskTargetUpdate{
		State:     TaskTargetSucceeded,
		HasAnswer: true,
		Answer:    "applied v1",
	}))
	// Flush fails write -> result STILL publishes with NotSaved=true and doctor records WriteFailed.
	_ = s.Flush(t.Context())
	gotPush, err := s.GetTask(pushTask.ID)
	require.NoError(t, err)
	require.True(t, gotPush.NotSaved)
	require.Equal(t, TaskStateSucceeded, gotPush.State)
	require.True(t, gotPush.Targets[0].NotSaved)
	require.True(t, s.Health().WriteFailed)

	// 3. Batch grouping within BatchWindow and progress held until persisted.
	store.setFailWrite(nil)
	opTask, err := s.StartOperatorTask(FleetTaskStartSpec{
		Kind:    TaskKindRelayedCommand,
		Actor:   "alice",
		Targets: makeTargets("batched", 3, TaskTargetRunning),
	})
	require.NoError(t, err)
	require.NoError(t, s.UpdateTarget(opTask.ID, "batched-0", FleetTaskTargetUpdate{
		State:     TaskTargetSucceeded,
		HasAnswer: true,
		Answer:    "ok0",
	}))
	require.NoError(t, s.UpdateTarget(opTask.ID, "batched-1", FleetTaskTargetUpdate{
		State:     TaskTargetSucceeded,
		HasAnswer: true,
		Answer:    "ok1",
	}))
	// Before BatchWindow/Flush completes, progress is still 0 (stored before shown).
	preFlush, err := s.GetTask(opTask.ID)
	require.NoError(t, err)
	require.Equal(t, 0, preFlush.Counts.Finished)

	writesBefore := store.writes.Load()
	require.NoError(t, s.Flush(t.Context()))
	postFlush, err := s.GetTask(opTask.ID)
	require.NoError(t, err)
	require.Equal(t, 2, postFlush.Counts.Finished)
	require.False(t, postFlush.NotSaved)
	// Both target updates wrote one shared header and one shared targets page (+ 2 answers).
	require.Equal(t, int64(4), store.writes.Load()-writesBefore)

	// 4. Worst-case escaped texts & longest device/actor/reason/64 targets/16KiB answer stay within ZeFS limits.
	allCtrlName := strings.Repeat("\x00", 600)
	allCtrlActor := strings.Repeat("\x01", 600)
	allCtrlReason := strings.Repeat("\x02", 600)
	allCtrlAnswer := strings.Repeat("\x00", FleetTaskAnswerBytesMax)
	var worstTargets []FleetTaskTargetInput
	worstTargets = append(worstTargets, FleetTaskTargetInput{
		Device:        allCtrlName,
		Writer:        allCtrlActor,
		State:         TaskTargetRunning,
		WantedVersion: strings.Repeat("a", 64),
		Reason:        allCtrlReason,
	})
	for i := 1; i < FleetTaskTargetsPageSize; i++ {
		worstTargets = append(worstTargets, FleetTaskTargetInput{
			Device:        strings.Repeat("\x03", 500) + "-" + strconv.Itoa(i),
			Writer:        allCtrlActor,
			State:         TaskTargetFailed,
			WantedVersion: strings.Repeat("b", 64),
			Reason:        allCtrlReason,
		})
	}
	tWorst, err := s.StartOperatorTask(FleetTaskStartSpec{
		Kind:      TaskKindRelayedCommand,
		Actor:     allCtrlActor,
		Node:      strings.Repeat("\x04", 500),
		Summary:   strings.Repeat("\x05", 500),
		Reason:    allCtrlReason,
		LabelLine: strings.Repeat("\x06", 1500),
		Targets:   worstTargets,
	})
	require.NoError(t, err)
	require.NoError(t, s.UpdateTarget(tWorst.ID, allCtrlName, FleetTaskTargetUpdate{
		State:     TaskTargetSucceeded,
		HasAnswer: true,
		Answer:    allCtrlAnswer,
	}))
	require.NoError(t, s.Flush(t.Context()))

	guard, err := store.Storage.AcquireLock(FleetTaskLockKey)
	require.NoError(t, err)
	rawH, err := guard.ReadKey(zefs.KeyFleetTaskHeader.Key(tWorst.ID))
	require.NoError(t, err)
	require.LessOrEqual(t, len(rawH), zefs.FleetTaskHeaderValueMax)
	rawP, err := guard.ReadKey(zefs.KeyFleetTaskTargets.Key(tWorst.ID, "0000"))
	require.NoError(t, err)
	require.LessOrEqual(t, len(rawP), zefs.FleetTaskTargetsValueMax)
	rawA, err := guard.ReadKey(zefs.KeyFleetTaskAnswer.Key(tWorst.ID, targetKeyHash(allCtrlName)))
	require.NoError(t, err)
	require.LessOrEqual(t, len(rawA), zefs.FleetTaskAnswerValueMax)

	// Inject corrupt header, unknown-version header, orphan targets page, and corrupt-header targets page.
	require.NoError(t, guard.WriteKey(zefs.KeyFleetTaskHeader.Key("task-9991"), []byte("{not-json")))
	require.NoError(t, guard.WriteKey(zefs.KeyFleetTaskTargets.Key("task-9991", "0000"), []byte("keep-for-corrupt-header")))
	badVer, err := json.Marshal(persistedTaskHeader{Version: 99, ID: "task-9992", Kind: TaskKindRelayedCommand})
	require.NoError(t, err)
	require.NoError(t, guard.WriteKey(zefs.KeyFleetTaskHeader.Key("task-9992"), badVer))
	require.NoError(t, guard.WriteKey(zefs.KeyFleetTaskTargets.Key("task-orphan", "0000"), []byte("{}")))
	require.NoError(t, guard.Release())

	// Reload even while store fails the restart write -> hub still starts, marks NotSaved, reports WriteFailed + Degraded.
	store.setFailWrite(func(key string) error {
		if key == zefs.KeyFleetTaskHeader.Key(opTask.ID) {
			return errors.New("restart write refused")
		}
		return nil
	})
	sRestart, err := NewManagedTaskStore(ManagedTaskStoreConfig{
		Store: store,
		Now:   clk.Now,
	})
	require.NoError(t, err)
	require.NoError(t, sRestart.LoadFromStore())

	h := sRestart.Health()
	require.True(t, h.Degraded)
	require.True(t, h.Unreadable)
	require.GreaterOrEqual(t, h.UnreadableCount, uint64(2))
	require.True(t, h.WriteFailed)
	require.True(t, sRestart.ListTasks().Degraded)

	// Restart-failed active task was transitioned in memory with NotSaved despite write refusal.
	gotOp, err := sRestart.GetTask(opTask.ID)
	require.NoError(t, err)
	require.Equal(t, TaskStateFailed, gotOp.State)
	require.True(t, gotOp.NotSaved)

	// Long escaped device name finds target after reload via DeviceHash.
	gotWorst, err := sRestart.GetTask(tWorst.ID)
	require.NoError(t, err)
	idx, ok := gotWorst.lookupTargetIndex(allCtrlName)
	require.True(t, ok)
	require.Equal(t, allCtrlAnswer, gotWorst.Targets[idx].Answer)

	// Genuine orphan was removed, corrupt task's target page preserved.
	store.setFailWrite(nil)
	guard2, err := store.Storage.AcquireLock(FleetTaskLockKey)
	require.NoError(t, err)
	_, err = guard2.ReadKey(zefs.KeyFleetTaskTargets.Key("task-orphan", "0000"))
	require.Error(t, err)
	_, err = guard2.ReadKey(zefs.KeyFleetTaskTargets.Key("task-9991", "0000"))
	require.NoError(t, err)
	require.NoError(t, guard2.Release())
}

// VALIDATES: spec-fleet-ui-9 AC-26 -- 256-number block reservation, 64-remaining refill,
// restart gap skipping unused remainder, missing/corrupt mark fallback to 128-bit random IDs,
// store write refusal retry, and never reusing an issued identifier.
func TestTaskNumbersAreNeverReused(t *testing.T) {
	store := newTaskFailStore()
	t0 := time.Date(2026, 12, 31, 13, 0, 0, 0, time.UTC)
	clk := sim.NewFakeClock(t0)

	s1, err := NewManagedTaskStore(ManagedTaskStoreConfig{
		Store:       store,
		MaxFinished: 384,
		Now:         clk.Now,
		BatchWindow: 15 * time.Millisecond,
	})
	require.NoError(t, err)
	require.NoError(t, s1.LoadFromStore())
	s1.Start(t.Context())

	seenIDs := make(map[string]struct{})
	// First task allocates task-1 after reserving mark=256.
	t1, err := s1.StartOperatorTask(FleetTaskStartSpec{
		Kind:    TaskKindRelayedCommand,
		Actor:   "alice",
		Targets: []FleetTaskTargetInput{{Device: "d0", State: TaskTargetSucceeded}},
	})
	require.NoError(t, err)
	require.Equal(t, "task-1", t1.ID)
	seenIDs[t1.ID] = struct{}{}

	// Confirm mark=256 is already persisted on disk before any task > 256 exists.
	guard, err := store.Storage.AcquireLock(FleetTaskLockKey)
	require.NoError(t, err)
	rawMark, err := guard.ReadKey(zefs.KeyFleetTaskMark.Pattern)
	require.NoError(t, err)
	m1, err := decodeTaskMark(rawMark)
	require.NoError(t, err)
	require.Equal(t, uint64(256), m1.HighWater)
	require.NoError(t, guard.Release())

	// Cross threshold (remaining <= 64 -> at 192+1) and ensure proactive refill bumps mark to 512.
	for i := 2; i <= 195; i++ {
		task, startErr := s1.StartOperatorTask(FleetTaskStartSpec{
			Kind:    TaskKindRelayedCommand,
			Actor:   "alice",
			Targets: []FleetTaskTargetInput{{Device: "d", State: TaskTargetSucceeded}},
		})
		require.NoError(t, startErr)
		require.NotContains(t, seenIDs, task.ID)
		seenIDs[task.ID] = struct{}{}
	}
	require.NoError(t, s1.Flush(t.Context()))
	guard2, err := store.Storage.AcquireLock(FleetTaskLockKey)
	require.NoError(t, err)
	rawMark2, err := guard2.ReadKey(zefs.KeyFleetTaskMark.Pattern)
	require.NoError(t, err)
	m2, err := decodeTaskMark(rawMark2)
	require.NoError(t, err)
	require.GreaterOrEqual(t, m2.HighWater, uint64(512))
	require.NoError(t, guard2.Release())
	s1.Stop()

	// Restart skips unused remainder of block and resumes at m2.HighWater + 1 = 513.
	s2, err := NewManagedTaskStore(ManagedTaskStoreConfig{
		Store:       store,
		MaxFinished: 384,
		Now:         clk.Now,
		BatchWindow: 15 * time.Millisecond,
	})
	require.NoError(t, err)
	require.NoError(t, s2.LoadFromStore())
	s2.Start(t.Context())

	tNext, err := s2.StartOperatorTask(FleetTaskStartSpec{
		Kind:    TaskKindRelayedCommand,
		Actor:   "alice",
		Targets: []FleetTaskTargetInput{{Device: "d", State: TaskTargetSucceeded}},
	})
	require.NoError(t, err)
	require.Equal(t, "task-"+strconv.FormatUint(m2.HighWater+1, 10), tNext.ID)
	require.NotContains(t, seenIDs, tNext.ID)
	seenIDs[tNext.ID] = struct{}{}

	// Fail mark reservation writes and exhaust current block -> falls back to task-x<32 hex>.
	store.setFailWrite(func(key string) error {
		if key == zefs.KeyFleetTaskMark.Pattern {
			return errors.New("mark write blocked")
		}
		return nil
	})
	gotRandom := false
	for range 260 {
		task, startErr := s2.StartOperatorTask(FleetTaskStartSpec{
			Kind:    TaskKindRelayedCommand,
			Actor:   "alice",
			Targets: []FleetTaskTargetInput{{Device: "d", State: TaskTargetSucceeded}},
		})
		require.NoError(t, startErr)
		require.NotContains(t, seenIDs, task.ID)
		seenIDs[task.ID] = struct{}{}
		require.True(t, IsValidTaskIDFormat(task.ID))
		if strings.HasPrefix(task.ID, "task-x") {
			gotRandom = true
			break
		}
	}
	require.True(t, gotRandom, "expected random task-x identifier once reserved block exhausted under failing mark write")

	// Restore mark writability; next write reserves a fresh block and sequential numbers resume strictly higher.
	store.setFailWrite(nil)
	require.NoError(t, s2.Flush(context.Background()))
	tResumed, err := s2.StartOperatorTask(FleetTaskStartSpec{
		Kind:    TaskKindRelayedCommand,
		Actor:   "alice",
		Targets: []FleetTaskTargetInput{{Device: "d", State: TaskTargetSucceeded}},
	})
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(tResumed.ID, "task-"))
	require.False(t, strings.HasPrefix(tResumed.ID, "task-x"))
	require.NotContains(t, seenIDs, tResumed.ID)
	s2.Stop()

	// Missing mark while task records exist -> refuses to guess sequential IDs, marks Invalid, uses task-x.
	guard3, err := store.Storage.AcquireLock(FleetTaskLockKey)
	require.NoError(t, err)
	require.NoError(t, guard3.RemoveKey(zefs.KeyFleetTaskMark.Pattern))
	require.NoError(t, guard3.Release())

	sMissingMark, err := NewManagedTaskStore(ManagedTaskStoreConfig{
		Store: store,
		Now:   clk.Now,
	})
	require.NoError(t, err)
	require.NoError(t, sMissingMark.LoadFromStore())
	require.True(t, sMissingMark.Health().MarkInvalid)
	require.True(t, sMissingMark.Health().Unreadable)

	tFallback, err := sMissingMark.StartOperatorTask(FleetTaskStartSpec{
		Kind:    TaskKindRelayedCommand,
		Actor:   "alice",
		Targets: []FleetTaskTargetInput{{Device: "d", State: TaskTargetSucceeded}},
	})
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(tFallback.ID, "task-x"))
	require.True(t, IsValidTaskIDFormat(tFallback.ID))
	require.NotContains(t, seenIDs, tFallback.ID)
}
