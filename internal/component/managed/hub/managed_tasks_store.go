// Design: docs/architecture/fleet-config.md -- durable fleet task storage and high-water numbering
// Related: managed_tasks.go -- in-memory task model, bounds, cancel and retry
// Related: ../../../pkg/zefs/keys.go -- KeyFleetTask* definitions and byte limits

package hub

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/zefs"
)

// ManagedTaskStoreConfig configures a ManagedTaskStore instance.
type ManagedTaskStoreConfig struct {
	Store         storage.Storage
	MaxFinished   int
	Now           func() time.Time
	BatchWindow   time.Duration
	Rand          io.Reader
	OnChange      func(ManagedTaskChange)
	ChangesActive func() bool
	// HubVersion answers the configuration version the hub serves a device now,
	// and false when it holds none. It reads storage, so the task store calls it
	// unlocked. Nil leaves a retried push on the version of the first one.
	HubVersion func(device string) (string, bool, error)
}

// ManagedTaskStore owns the hub's bounded in-memory fleet task model and its
// durable persistence under meta/fleet/task/.
type ManagedTaskStore struct {
	store         storage.Storage
	now           func() time.Time
	batchWindow   time.Duration
	randReader    io.Reader
	onChange      func(ManagedTaskChange)
	changesActive func() bool
	hubVersion    func(device string) (string, bool, error)

	kindsMu sync.RWMutex
	kinds   map[string]FleetTaskKindSpec

	mu                sync.Mutex
	tasks             map[string]*FleetTask
	order             []*FleetTask
	retryingTargets   map[string]string
	maxFinished       int
	archivedTruncated bool
	health            ManagedTaskHealth

	markKnown   bool
	highWater   uint64
	reservedEnd uint64
	nextSeq     uint64
	orderSeq    uint64

	stagedUpdates []stagedTargetUpdate
	dirtyHeader   map[string]struct{}
	dirtyAllPages map[string]struct{}
	dirtyTargets  map[string]map[string]struct{} // taskID -> set of device keys needing answer rewrite
	pendingDelete []*FleetTask
	needMarkFill  bool

	writerRunning bool
	wakeCh        chan struct{}
	ctrlCh        chan taskStoreCtrl
	stopCh        chan struct{}
	doneCh        chan struct{}
	startOnce     sync.Once
	stopOnce      sync.Once
	wg            sync.WaitGroup
}

type stagedTargetUpdate struct {
	taskID string
	device string
	upd    FleetTaskTargetUpdate
	at     time.Time
}

type taskStoreCtrl struct {
	flush chan error
	fn    func() error
}

type persistedTaskMark struct {
	Version   int    `json:"version"`
	HighWater uint64 `json:"high-water"`
}

type persistedTaskHeader struct {
	Version                 int                 `json:"version"`
	ID                      string              `json:"id"`
	Kind                    string              `json:"kind"`
	Actor                   string              `json:"actor"`
	ActorHash               string              `json:"actor-hash,omitempty"`
	Node                    string              `json:"node,omitempty"`
	Summary                 string              `json:"summary,omitempty"`
	Reason                  string              `json:"reason,omitempty"`
	ToolID                  string              `json:"tool-id,omitempty"`
	LabelLine               string              `json:"label-line,omitempty"`
	LabelMasked             bool                `json:"label-masked,omitempty"`
	LabelTruncated          bool                `json:"label-truncated,omitempty"`
	RetryOf                 string              `json:"retry-of,omitempty"`
	DivergenceAction        string              `json:"divergence-action,omitempty"`
	DivergenceDeviceVersion string              `json:"divergence-device-version,omitempty"`
	DivergenceHubVersion    string              `json:"divergence-hub-version,omitempty"`
	State                   FleetTaskState      `json:"state"`
	IsPush                  bool                `json:"is-push,omitempty"`
	ClosedToNew             bool                `json:"closed-to-new,omitempty"`
	InterruptedOnRestart    bool                `json:"interrupted-on-restart,omitempty"`
	CanceledByOperator      bool                `json:"canceled-by-operator,omitempty"`
	CreatedSeq              uint64              `json:"created-seq"`
	StartedAt               time.Time           `json:"started-at"`
	UpdatedAt               time.Time           `json:"updated-at"`
	WaitingSince            time.Time           `json:"waiting-since,omitzero"`
	EndedAt                 time.Time           `json:"ended-at,omitzero"`
	TargetPages             int                 `json:"target-pages"`
	TotalTargets            int                 `json:"total-targets"`
	DroppedCounts           DroppedTargetCounts `json:"dropped-counts,omitzero"`
}

type persistedTaskTargetsPage struct {
	Version int               `json:"version"`
	TaskID  string            `json:"task-id"`
	Page    int               `json:"page"`
	Targets []FleetTaskTarget `json:"targets"`
}

type persistedTaskAnswer struct {
	Version   int    `json:"version"`
	TaskID    string `json:"task-id"`
	Device    string `json:"device"`
	DeviceKey string `json:"device-hash"`
	Answer    string `json:"answer"`
	Truncated bool   `json:"truncated,omitempty"`
}

// NewManagedTaskStore builds a ManagedTaskStore with cfg. When cfg.Store is nil,
// the store operates purely in memory for unit tests.
func NewManagedTaskStore(cfg ManagedTaskStoreConfig) (*ManagedTaskStore, error) {
	maxFinished := cfg.MaxFinished
	if maxFinished == 0 {
		maxFinished = FleetTaskFinishedDefault
	}
	if err := ValidateHubTasksMaxFinished(maxFinished); err != nil {
		return nil, err
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	batchWindow := cfg.BatchWindow
	if batchWindow <= 0 {
		batchWindow = FleetTaskResultBatchWindow
	}
	randReader := cfg.Rand
	if randReader == nil {
		randReader = rand.Reader
	}
	kinds := make(map[string]FleetTaskKindSpec, len(defaultTaskKinds))
	for _, spec := range defaultTaskKinds {
		kinds[spec.Kind] = spec
	}
	return &ManagedTaskStore{
		store:           cfg.Store,
		now:             nowFn,
		batchWindow:     batchWindow,
		randReader:      randReader,
		onChange:        cfg.OnChange,
		changesActive:   cfg.ChangesActive,
		hubVersion:      cfg.HubVersion,
		kinds:           kinds,
		tasks:           make(map[string]*FleetTask),
		retryingTargets: make(map[string]string),
		maxFinished:     maxFinished,
		markKnown:       true,
		nextSeq:         1,
		dirtyHeader:     make(map[string]struct{}),
		dirtyAllPages:   make(map[string]struct{}),
		dirtyTargets:    make(map[string]map[string]struct{}),
		wakeCh:          make(chan struct{}, 1),
		ctrlCh:          make(chan taskStoreCtrl, 16),
		stopCh:          make(chan struct{}),
		doneCh:          make(chan struct{}),
		health: ManagedTaskHealth{
			MaxFinished: maxFinished,
		},
	}, nil
}

func (s *ManagedTaskStore) currentTime() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// Health returns a snapshot of the task store's durability and recovery health for ze doctor.
func (s *ManagedTaskStore) Health() ManagedTaskHealth {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.health
}

// LoadFromStore reads the task high-water mark, headers, targets pages, and answers from storage.
// Active tasks persisted before a hub restart are transitioned to Failed ("hub restarted"),
// with Pending targets marked Failed and Running targets marked Outcome Unknown.
func (s *ManagedTaskStore) LoadFromStore() (result error) {
	// refuse-by-default: guards NewManagedTaskStore -- nil storage runs an in-memory task store for unit tests.
	if s.store == nil {
		return nil
	}
	guard, err := s.store.AcquireLock(FleetTaskLockKey)
	if err != nil {
		return errors.New("lock fleet task store: " + err.Error())
	}
	defer func() {
		result = errors.Join(result, guard.Release())
	}()

	now := s.currentTime().UTC()
	headerKeys, err := guard.ListKeys(zefs.FleetTaskHeaderPrefix)
	if err != nil {
		return errors.New("list fleet task headers: " + err.Error())
	}
	targetKeys, err := guard.ListKeys(zefs.FleetTaskTargetsPrefix)
	if err != nil {
		return errors.New("list fleet task target pages: " + err.Error())
	}
	answerKeys, err := guard.ListKeys(zefs.FleetTaskAnswerPrefix)
	if err != nil {
		return errors.New("list fleet task answers: " + err.Error())
	}

	s.loadMarkLocked(guard, len(headerKeys) > 0 || len(targetKeys) > 0 || len(answerKeys) > 0, now)

	targetsByTask := groupKeysByTaskID(targetKeys, zefs.FleetTaskTargetsPrefix)
	answersByTask := groupKeysByTaskID(answerKeys, zefs.FleetTaskAnswerPrefix)

	var loaded []*FleetTask
	corruptTasks := make(map[string]struct{})
	seenHeaders := make(map[string]struct{}, len(headerKeys))
	var maxLoadedSeq uint64

	for _, hKey := range headerKeys {
		taskID := strings.TrimPrefix(hKey, zefs.FleetTaskHeaderPrefix)
		if taskID == "" {
			continue
		}
		seenHeaders[taskID] = struct{}{}
		rawHeader, readErr := guard.ReadKey(hKey)
		if readErr != nil {
			corruptTasks[taskID] = struct{}{}
			s.recordUnreadable(now, "read fleet task header "+taskID+": "+readErr.Error())
			continue
		}
		hdr, decErr := decodeTaskHeader(rawHeader)
		if decErr != nil {
			corruptTasks[taskID] = struct{}{}
			s.recordUnreadable(now, "decode fleet task header "+taskID+": "+decErr.Error())
			continue
		}

		targets, pageErr := loadTaskTargetPages(guard, hdr.ID, hdr.TargetPages, hdr.TotalTargets, targetsByTask[hdr.ID])
		if pageErr != nil {
			corruptTasks[hdr.ID] = struct{}{}
			s.recordUnreadable(now, "read fleet task targets "+hdr.ID+": "+pageErr.Error())
			continue
		}

		answers, ansErr := loadTaskAnswers(guard, answersByTask[hdr.ID])
		if ansErr != nil {
			corruptTasks[hdr.ID] = struct{}{}
			s.recordUnreadable(now, "read fleet task answers "+hdr.ID+": "+ansErr.Error())
			continue
		}

		task := hydrateLoadedTask(&hdr, targets, answers)
		if task.CreatedSeq > maxLoadedSeq {
			maxLoadedSeq = task.CreatedSeq
		}
		wasActive := hdr.State.IsActive() || hasActiveTarget(task.Targets)
		if wasActive {
			markTaskInterruptedOnRestart(task, now)
			if writeErr := writeFullTaskLocked(guard, task); writeErr != nil {
				s.recordWriteFailure(now, writeErr)
				task.NotSaved = true
				for _, target := range task.Targets {
					target.NotSaved = true
				}
			}
		}
		loaded = append(loaded, task)
	}

	s.cleanOrphanKeysLocked(guard, targetKeys, zefs.FleetTaskTargetsPrefix, seenHeaders, corruptTasks)
	s.cleanOrphanKeysLocked(guard, answerKeys, zefs.FleetTaskAnswerPrefix, seenHeaders, corruptTasks)

	slices.SortFunc(loaded, func(a, b *FleetTask) int {
		if a.CreatedSeq != b.CreatedSeq {
			if a.CreatedSeq < b.CreatedSeq {
				return -1
			}
			return 1
		}
		if !a.StartedAt.Equal(b.StartedAt) {
			if a.StartedAt.Before(b.StartedAt) {
				return -1
			}
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})

	s.mu.Lock()
	s.tasks = make(map[string]*FleetTask, len(loaded))
	s.order = make([]*FleetTask, 0, len(loaded))
	for _, task := range loaded {
		s.tasks[task.ID] = task
		s.order = append(s.order, task)
	}
	s.orderSeq = maxLoadedSeq
	evicted, modified := s.enforceBoundsLocked(now)
	s.mu.Unlock()

	for _, task := range evicted {
		if delErr := deleteTaskKeysLocked(guard, task.ID, nil); delErr != nil {
			s.recordWriteFailure(now, delErr)
		}
	}
	for _, modID := range modified {
		if task := s.tasks[modID]; task != nil {
			_ = writeFullTaskLocked(guard, task)
		}
	}
	return nil
}

func (s *ManagedTaskStore) loadMarkLocked(guard storage.WriteGuard, hasExistingKeys bool, now time.Time) {
	rawMark, err := guard.ReadKey(zefs.KeyFleetTaskMark.Pattern)
	if errors.Is(err, fs.ErrNotExist) {
		if hasExistingKeys {
			s.markInvalidStoreLocked(now, "fleet task high-water mark is missing while task records exist")
			return
		}
		s.mu.Lock()
		s.markKnown = true
		s.highWater = 0
		s.reservedEnd = 0
		s.nextSeq = 1
		s.mu.Unlock()
		return
	}
	if err != nil {
		s.markInvalidStoreLocked(now, "read fleet task mark: "+err.Error())
		return
	}
	mark, decErr := decodeTaskMark(rawMark)
	if decErr != nil {
		s.markInvalidStoreLocked(now, "decode fleet task mark: "+decErr.Error())
		return
	}
	s.mu.Lock()
	s.markKnown = true
	s.highWater = mark.HighWater
	s.reservedEnd = mark.HighWater
	s.nextSeq = mark.HighWater + 1
	s.mu.Unlock()
}

func (s *ManagedTaskStore) markInvalidStoreLocked(now time.Time, msg string) {
	s.mu.Lock()
	s.markKnown = false
	s.health.MarkInvalid = true
	s.health.MarkError = msg
	s.mu.Unlock()
	s.recordUnreadable(now, msg)
}

func (s *ManagedTaskStore) cleanOrphanKeysLocked(
	guard storage.WriteGuard,
	keys []string,
	prefix string,
	seenHeaders map[string]struct{},
	corruptTasks map[string]struct{},
) {
	for _, key := range keys {
		rest := strings.TrimPrefix(key, prefix)
		taskID, _, _ := strings.Cut(rest, "/")
		if taskID == "" {
			continue
		}
		if _, hasHeader := seenHeaders[taskID]; hasHeader {
			continue
		}
		if _, isCorrupt := corruptTasks[taskID]; isCorrupt {
			continue
		}
		_ = guard.RemoveKey(key)
	}
}

// Start launches the task store's single background writer goroutine and, when backed by a healthy
// mark, reserves an initial number block so starts never block on mark reservation.
func (s *ManagedTaskStore) Start(ctx context.Context) {
	if s.store == nil {
		return
	}
	s.startOnce.Do(func() {
		s.mu.Lock()
		needsInitial := s.markKnown && s.nextSeq > s.reservedEnd
		s.writerRunning = true
		s.mu.Unlock()
		if needsInitial {
			if err := s.reserveBlockSync(); err != nil {
				s.recordWriteFailure(s.currentTime().UTC(), err)
			}
		}
		s.wg.Go(func() {
			s.runWriter(ctx)
		})
	})
}

// Stop flushes any remaining staged results and stops the background writer goroutine.
func (s *ManagedTaskStore) Stop() {
	if s.store == nil {
		return
	}
	s.stopOnce.Do(func() {
		close(s.stopCh)
		<-s.doneCh
		s.wg.Wait()
	})
}

// Flush blocks until all previously queued task writes, staged target updates, and deletes finish.
func (s *ManagedTaskStore) Flush(ctx context.Context) error {
	if s.store == nil {
		return nil
	}
	s.mu.Lock()
	running := s.writerRunning
	s.mu.Unlock()
	if !running {
		return s.flushPendingSync()
	}
	ch := make(chan error, 1)
	req := taskStoreCtrl{flush: ch}
	select {
	case s.ctrlCh <- req:
	case <-ctx.Done():
		return ctx.Err()
	case <-s.doneCh:
		return s.flushPendingSync()
	}
	select {
	case err := <-ch:
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-s.doneCh:
		return nil
	}
}

func (s *ManagedTaskStore) runWriter(ctx context.Context) {
	defer close(s.doneCh)
	var batchTimer *time.Timer
	var timerCh <-chan time.Time

	stopTimer := func() {
		if batchTimer != nil {
			if !batchTimer.Stop() {
				select {
				case <-batchTimer.C:
				default:
				}
			}
			batchTimer = nil
			timerCh = nil
		}
	}
	defer stopTimer()

	for {
		select {
		case <-s.stopCh:
			_ = s.flushPendingSync()
			return
		case <-ctx.Done():
			_ = s.flushPendingSync()
			return
		case req := <-s.ctrlCh:
			if req.fn != nil {
				req.flush <- req.fn()
			} else {
				stopTimer()
				req.flush <- s.flushPendingSync()
			}
		case <-s.wakeCh:
			if s.hasImmediateWork() {
				stopTimer()
				_ = s.flushPendingSync()
				continue
			}
			if batchTimer == nil {
				batchTimer = time.NewTimer(s.batchWindow)
				timerCh = batchTimer.C
			}
		case <-timerCh:
			stopTimer()
			_ = s.flushPendingSync()
		}
	}
}

func (s *ManagedTaskStore) hasImmediateWork() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.pendingDelete) > 0 {
		return true
	}
	if s.needMarkFill {
		return true
	}
	if len(s.dirtyHeader) > 0 {
		return true
	}
	return len(s.dirtyAllPages) > 0
}

func formatTaskID(n uint64) string {
	var buf textbuf.Buffer
	buf.Str("task-").Uint(n)
	return buf.String()
}

func formatIntString(v int) string {
	var buf textbuf.Buffer
	buf.Int(int64(v))
	return buf.String()
}

func (s *ManagedTaskStore) allocateIDLocked() (string, uint64) {
	s.orderSeq++
	seq := s.orderSeq
	if s.store == nil {
		n := s.nextSeq
		s.nextSeq++
		return formatTaskID(n), seq
	}
	if s.markKnown && s.nextSeq <= s.reservedEnd {
		n := s.nextSeq
		s.nextSeq++
		remaining := int(s.reservedEnd - n)
		if remaining <= FleetTaskNumberRefillThreshold {
			s.needMarkFill = true
			s.wakeWriterLocked()
		}
		return formatTaskID(n), seq
	}
	if s.markKnown {
		s.needMarkFill = true
		s.wakeWriterLocked()
	}
	return s.newRandomTaskIDLocked(), seq
}

func (s *ManagedTaskStore) newRandomTaskIDLocked() string {
	var raw [16]byte
	for {
		_, err := io.ReadFull(s.randReader, raw[:])
		if err != nil {
			now := uint64(s.currentTime().UnixNano())
			for i := range 8 {
				raw[i] = byte(now >> (i * 8))
			}
		}
		id := "task-x" + hex.EncodeToString(raw[:])
		if s.tasks[id] == nil {
			return id
		}
	}
}

func (s *ManagedTaskStore) wakeWriterLocked() {
	select {
	case s.wakeCh <- struct{}{}:
	default:
	}
}

func (s *ManagedTaskStore) queueDirtyTask(taskID string, allPages bool) {
	if s.store == nil {
		return
	}
	s.mu.Lock()
	s.dirtyHeader[taskID] = struct{}{}
	if allPages {
		s.dirtyAllPages[taskID] = struct{}{}
	}
	s.wakeWriterLocked()
	s.mu.Unlock()
}

func (s *ManagedTaskStore) queueDeleteTasks(tasks []*FleetTask) {
	if s.store == nil {
		return
	}
	if len(tasks) == 0 {
		return
	}
	s.mu.Lock()
	s.pendingDelete = append(s.pendingDelete, tasks...)
	s.wakeWriterLocked()
	s.mu.Unlock()
}

func (s *ManagedTaskStore) stageTargetUpdate(taskID, device string, upd FleetTaskTargetUpdate, now time.Time) error {
	s.mu.Lock()
	task := s.tasks[taskID]
	if task == nil {
		s.mu.Unlock()
		return ErrTaskNotFound
	}
	if _, ok := task.lookupTargetIndex(device); !ok {
		s.mu.Unlock()
		return errors.New("target device not in fleet task: " + device)
	}
	s.stagedUpdates = append(s.stagedUpdates, stagedTargetUpdate{
		taskID: taskID,
		device: device,
		upd:    upd,
		at:     now,
	})
	s.wakeWriterLocked()
	s.mu.Unlock()
	return nil
}

func (s *ManagedTaskStore) runInWriter(fn func() error) error {
	s.mu.Lock()
	running := s.writerRunning
	s.mu.Unlock()
	if !running {
		return fn()
	}
	ch := make(chan error, 1)
	req := taskStoreCtrl{flush: ch, fn: fn}
	select {
	case s.ctrlCh <- req:
		return <-ch
	case <-s.doneCh:
		return fn()
	}
}

func (s *ManagedTaskStore) persistTaskStartSync(task *FleetTask, now time.Time) error {
	return s.runInWriter(func() error {
		if err := s.reserveIfNeededForSync(); err != nil {
			s.recordWriteFailure(now, err)
		}
		guard, err := s.store.AcquireLock(FleetTaskLockKey)
		if err != nil {
			s.recordWriteFailure(now, err)
			return err
		}
		defer func() { _ = guard.Release() }()
		if err := writeFullTaskLocked(guard, task); err != nil {
			s.recordWriteFailure(now, err)
			return err
		}
		s.recordWriteOK(now)
		return nil
	})
}

func (s *ManagedTaskStore) reserveIfNeededForSync() error {
	s.mu.Lock()
	need := s.markKnown && s.nextSeq > s.reservedEnd
	s.mu.Unlock()
	if !need {
		return nil
	}
	return s.reserveBlockSync()
}

func (s *ManagedTaskStore) reserveBlockSync() error {
	s.mu.Lock()
	if !s.markKnown {
		s.mu.Unlock()
		return nil
	}
	currentHigh := max(s.highWater, s.reservedEnd)
	newHigh := currentHigh + FleetTaskNumberBlockSize
	s.mu.Unlock()

	raw, err := encodeTaskMark(persistedTaskMark{
		Version:   FleetTaskStoreFormatVersion,
		HighWater: newHigh,
	})
	if err != nil {
		return err
	}
	guard, err := s.store.AcquireLock(FleetTaskLockKey)
	if err != nil {
		return err
	}
	defer func() { _ = guard.Release() }()
	if err := guard.WriteKey(zefs.KeyFleetTaskMark.Pattern, raw); err != nil {
		return err
	}

	s.mu.Lock()
	if s.markKnown && newHigh > s.reservedEnd {
		s.highWater = newHigh
		s.reservedEnd = newHigh
	}
	s.needMarkFill = false
	s.mu.Unlock()
	return nil
}

func (s *ManagedTaskStore) cancelTaskDevicesStored(taskID, _ string, now time.Time, allowed map[string]bool) (FleetTask, []string, error) {
	var out FleetTask
	var canceled []string
	err := s.runInWriter(func() error {
		_ = s.flushPendingUnlocked()
		s.mu.Lock()
		task, canceledDevs, cancelErr := s.applyCancelDevicesLocked(taskID, now, allowed)
		if cancelErr != nil {
			s.mu.Unlock()
			return cancelErr
		}
		canceled = canceledDevs
		snapshot := task.clone()
		evicted, modified := s.enforceBoundsLocked(now)
		s.mu.Unlock()

		guard, lockErr := s.store.AcquireLock(FleetTaskLockKey)
		// refuse-by-default: guards ManagedTaskStore.CancelTask -- cancel ends active targets in memory with NotSaved set when storage refuses persistence and records the write failure for doctor.
		if lockErr != nil {
			s.markTaskNotSaved(taskID, now, lockErr)
			out = s.snapshotOrDefault(taskID, &snapshot)
			return nil
		}
		defer func() { _ = guard.Release() }()

		if writeErr := writeFullTaskLocked(guard, &snapshot); writeErr != nil {
			s.markTaskNotSaved(taskID, now, writeErr)
		} else {
			s.recordWriteOK(now)
		}
		for _, dead := range evicted {
			if delErr := deleteTaskKeysLocked(guard, dead.ID, dead.Targets); delErr != nil {
				s.recordWriteFailure(now, delErr)
			}
		}
		for _, modID := range modified {
			s.mu.Lock()
			modTask := s.tasks[modID]
			var modSnap *FleetTask
			if modTask != nil {
				cp := modTask.clone()
				modSnap = &cp
			}
			s.mu.Unlock()
			if modSnap != nil {
				_ = writeFullTaskLocked(guard, modSnap)
			}
		}
		out = s.snapshotOrDefault(taskID, &snapshot)
		return nil
	})
	return out, canceled, err
}

func (s *ManagedTaskStore) markTaskNotSaved(taskID string, now time.Time, err error) {
	s.recordWriteFailure(now, err)
	s.mu.Lock()
	if task := s.tasks[taskID]; task != nil {
		task.NotSaved = true
		for _, target := range task.Targets {
			if target.State == TaskTargetCanceled {
				target.NotSaved = true
			}
		}
	}
	s.mu.Unlock()
}

func (s *ManagedTaskStore) snapshotOrDefault(taskID string, fallback *FleetTask) FleetTask {
	s.mu.Lock()
	defer s.mu.Unlock()
	if task := s.tasks[taskID]; task != nil {
		return task.clone()
	}
	return fallback.clone()
}

func (s *ManagedTaskStore) flushPendingSync() error {
	return s.flushPendingUnlocked()
}

func (s *ManagedTaskStore) flushPendingUnlocked() error {
	now := s.currentTime().UTC()
	s.mu.Lock()
	updates := s.stagedUpdates
	s.stagedUpdates = nil
	dirtyHeaders := maps.Clone(s.dirtyHeader)
	dirtyPages := maps.Clone(s.dirtyAllPages)
	deletes := s.pendingDelete
	s.dirtyHeader = make(map[string]struct{})
	s.dirtyAllPages = make(map[string]struct{})
	s.pendingDelete = nil
	needMark := s.needMarkFill || (s.markKnown && s.nextSeq > s.reservedEnd)

	// Build working clones of tasks touched by staged updates or dirty headers so storage writes
	// run without holding s.mu and published progress advances only after storage attempts finish.
	working := make(map[string]*FleetTask)
	dirtyAnswerDevices := make(map[string]map[string]struct{})
	for i := range updates {
		u := &updates[i]
		task := working[u.taskID]
		if task == nil {
			orig := s.tasks[u.taskID]
			if orig == nil {
				continue
			}
			cp := orig.clone()
			task = &cp
			task.rebuildIndexes()
			working[u.taskID] = task
		}
		idx, ok := task.lookupTargetIndex(u.device)
		if !ok {
			continue
		}
		applyTargetUpdate(task, task.Targets[idx], u.upd, u.at, false)
		dirtyHeaders[u.taskID] = struct{}{}
		dirtyPages[u.taskID] = struct{}{}
		if u.upd.HasAnswer {
			if dirtyAnswerDevices[u.taskID] == nil {
				dirtyAnswerDevices[u.taskID] = make(map[string]struct{})
			}
			dirtyAnswerDevices[u.taskID][u.device] = struct{}{}
		}
	}
	for id := range dirtyHeaders {
		if working[id] != nil {
			continue
		}
		if orig := s.tasks[id]; orig != nil {
			cp := orig.clone()
			cp.rebuildIndexes()
			working[id] = &cp
		}
	}
	s.mu.Unlock()

	if len(working) == 0 {
		if len(deletes) == 0 {
			if !needMark {
				return nil
			}
		}
	}

	if needMark {
		if err := s.reserveBlockSync(); err != nil {
			s.recordWriteFailure(now, err)
		}
	}

	guard, err := s.store.AcquireLock(FleetTaskLockKey)
	if err != nil {
		s.recordWriteFailure(now, err)
		s.commitStagedToPublished(updates, working, true, now)
		return err
	}
	defer func() { _ = guard.Release() }()

	var firstWriteErr error
	for _, dead := range deletes {
		if delErr := deleteTaskKeysLocked(guard, dead.ID, dead.Targets); delErr != nil && firstWriteErr == nil {
			firstWriteErr = delErr
		}
	}

	failedTasks := make(map[string]bool)
	for id, task := range working {
		var wErr error
		if _, full := dirtyPages[id]; full {
			wErr = writeHeaderAndTargetsLocked(guard, task, dirtyAnswerDevices[id])
		} else {
			wErr = writeTaskHeaderLocked(guard, task)
		}
		if wErr != nil {
			failedTasks[id] = true
			if firstWriteErr == nil {
				firstWriteErr = wErr
			}
		}
	}

	if firstWriteErr != nil {
		s.recordWriteFailure(now, firstWriteErr)
	} else {
		s.recordWriteOK(now)
	}
	s.commitStagedWithFailures(updates, failedTasks, now)
	return firstWriteErr
}

func (s *ManagedTaskStore) commitStagedToPublished(updates []stagedTargetUpdate, working map[string]*FleetTask, allFailed bool, now time.Time) {
	failed := make(map[string]bool, len(working))
	if allFailed {
		for id := range working {
			failed[id] = true
		}
	}
	s.commitStagedWithFailures(updates, failed, now)
}

func (s *ManagedTaskStore) commitStagedWithFailures(updates []stagedTargetUpdate, failed map[string]bool, now time.Time) {
	if len(updates) == 0 && len(failed) == 0 {
		return
	}
	s.mu.Lock()
	for i := range updates {
		u := &updates[i]
		task := s.tasks[u.taskID]
		if task == nil {
			continue
		}
		idx, ok := task.lookupTargetIndex(u.device)
		if !ok {
			continue
		}
		wasEnded := task.State.IsEnded()
		if applyTargetUpdate(task, task.Targets[idx], u.upd, u.at, failed[u.taskID]) {
			s.notifyTaskUpdateLocked(task, []string{u.device}, wasEnded, u.at)
		}
	}
	for id, isFailed := range failed {
		if !isFailed {
			continue
		}
		if task := s.tasks[id]; task != nil {
			task.NotSaved = true
		}
	}
	evicted, modified := s.enforceBoundsLocked(now)
	s.mu.Unlock()
	s.schedulePersistenceEffects(evicted, modified)
}

func (s *ManagedTaskStore) recordUnreadable(now time.Time, msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.health.Degraded = true
	s.health.Unreadable = true
	s.health.UnreadableCount++
	s.health.LastUnreadableAt = now
	s.health.LastUnreadableError = msg
}

func (s *ManagedTaskStore) recordWriteFailure(now time.Time, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.health.WriteFailed = true
	s.health.WriteFailCount++
	s.health.LastWriteFailAt = now
	if err != nil {
		s.health.LastWriteError = err.Error()
	}
}

func (s *ManagedTaskStore) recordWriteOK(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.health.WriteFailed = false
	s.health.LastWriteOKAt = now
}

func writeFullTaskLocked(guard storage.WriteGuard, task *FleetTask) error {
	allAnswers := make(map[string]struct{}, len(task.Targets))
	for _, target := range task.Targets {
		if target.Answer != "" {
			allAnswers[target.Device] = struct{}{}
		}
	}
	return writeHeaderAndTargetsLocked(guard, task, allAnswers)
}

func writeHeaderAndTargetsLocked(guard storage.WriteGuard, task *FleetTask, answerDevices map[string]struct{}) error {
	for _, target := range task.Targets {
		if _, wanted := answerDevices[target.Device]; !wanted {
			continue
		}
		rawAns, err := encodeTaskAnswer(task.ID, target)
		if err != nil {
			return err
		}
		key := zefs.KeyFleetTaskAnswer.Key(task.ID, targetKeyHash(target.Device))
		if err := guard.WriteKey(key, rawAns); err != nil {
			return err
		}
	}
	pages := taskPagesCount(len(task.Targets))
	for pageIdx := range pages {
		start := pageIdx * FleetTaskTargetsPageSize
		end := min(start+FleetTaskTargetsPageSize, len(task.Targets))
		rawPage, err := encodeTaskTargetsPage(task.ID, pageIdx, task.Targets[start:end])
		if err != nil {
			return err
		}
		key := zefs.KeyFleetTaskTargets.Key(task.ID, formatPageIndex(pageIdx))
		if err := guard.WriteKey(key, rawPage); err != nil {
			return err
		}
	}
	return writeTaskHeaderLocked(guard, task)
}

func writeTaskHeaderLocked(guard storage.WriteGuard, task *FleetTask) error {
	rawHdr, err := encodeTaskHeader(task)
	if err != nil {
		return err
	}
	return guard.WriteKey(zefs.KeyFleetTaskHeader.Key(task.ID), rawHdr)
}

// deleteTaskKeysLocked removes header/{task} first and its targets/answers after it per durability spec.
func deleteTaskKeysLocked(guard storage.WriteGuard, taskID string, targets []*FleetTaskTarget) error {
	var firstErr error
	if err := guard.RemoveKey(zefs.KeyFleetTaskHeader.Key(taskID)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		firstErr = err
	}
	if len(targets) > 0 {
		pages := taskPagesCount(len(targets))
		for pageIdx := range pages {
			key := zefs.KeyFleetTaskTargets.Key(taskID, formatPageIndex(pageIdx))
			if err := guard.RemoveKey(key); err != nil && !errors.Is(err, fs.ErrNotExist) && firstErr == nil {
				firstErr = err
			}
		}
		for _, target := range targets {
			if target.Answer == "" {
				continue
			}
			key := zefs.KeyFleetTaskAnswer.Key(taskID, targetKeyHash(target.Device))
			if err := guard.RemoveKey(key); err != nil && !errors.Is(err, fs.ErrNotExist) && firstErr == nil {
				firstErr = err
			}
		}
		return firstErr
	}
	if keys, err := guard.ListKeys(zefs.FleetTaskTargetsPrefix + taskID + "/"); err == nil {
		for _, k := range keys {
			_ = guard.RemoveKey(k)
		}
	}
	if keys, err := guard.ListKeys(zefs.FleetTaskAnswerPrefix + taskID + "/"); err == nil {
		for _, k := range keys {
			_ = guard.RemoveKey(k)
		}
	}
	return firstErr
}

func encodeTaskMark(mark persistedTaskMark) ([]byte, error) {
	raw, err := json.Marshal(mark)
	if err != nil {
		return nil, err
	}
	if len(raw) > zefs.FleetTaskMarkValueMax {
		return nil, errors.New("fleet task mark exceeds storage limit")
	}
	return raw, nil
}

func decodeTaskMark(raw []byte) (persistedTaskMark, error) {
	var mark persistedTaskMark
	if err := decodeStrictJSON(raw, &mark); err != nil {
		return persistedTaskMark{}, err
	}
	if mark.Version != FleetTaskStoreFormatVersion {
		return persistedTaskMark{}, errors.New("unsupported fleet task mark version " + formatIntString(mark.Version))
	}
	return mark, nil
}

func encodeTaskHeader(task *FleetTask) ([]byte, error) {
	actor, actorCut := boundJSONText(task.Actor, FleetTaskTextJSONMax)
	var actorHash string
	if actorCut {
		actorHash = targetKeyHash(task.Actor)
	}
	node, _ := boundJSONText(task.Node, FleetTaskTextJSONMax)
	summary, _ := boundJSONText(task.Summary, FleetTaskTextJSONMax)
	reason, _ := boundJSONText(task.Reason, FleetTaskTextJSONMax)
	labelLine, labelCut := boundJSONText(task.LabelLine, FleetTaskLabelLineJSONMax)
	toolID := task.ToolID
	if len(toolID) > FleetTaskToolIDMax {
		return nil, errors.New("tool identifier exceeds max bytes")
	}
	hdr := persistedTaskHeader{
		Version:                 FleetTaskStoreFormatVersion,
		ID:                      task.ID,
		Kind:                    task.Kind,
		Actor:                   actor,
		ActorHash:               actorHash,
		Node:                    node,
		Summary:                 summary,
		Reason:                  reason,
		ToolID:                  toolID,
		LabelLine:               labelLine,
		LabelMasked:             task.LabelMasked,
		LabelTruncated:          task.LabelTruncated || labelCut,
		RetryOf:                 task.RetryOf,
		DivergenceAction:        task.DivergenceAction,
		DivergenceDeviceVersion: task.DivergenceDeviceVersion,
		DivergenceHubVersion:    task.DivergenceHubVersion,
		State:                   task.State,
		IsPush:                  task.IsPush,
		ClosedToNew:             task.ClosedToNew,
		InterruptedOnRestart:    task.InterruptedOnRestart,
		CanceledByOperator:      task.CanceledByOperator,
		CreatedSeq:              task.CreatedSeq,
		StartedAt:               task.StartedAt,
		UpdatedAt:               task.UpdatedAt,
		WaitingSince:            task.WaitingSince,
		EndedAt:                 task.EndedAt,
		TargetPages:             taskPagesCount(len(task.Targets)),
		TotalTargets:            len(task.Targets),
		DroppedCounts:           task.DroppedCounts,
	}
	raw, err := json.Marshal(hdr)
	if err != nil {
		return nil, err
	}
	if len(raw) > zefs.FleetTaskHeaderValueMax {
		return nil, errors.New("fleet task header exceeds 8 KiB storage bound")
	}
	return raw, nil
}

func decodeTaskHeader(raw []byte) (persistedTaskHeader, error) {
	if len(raw) > zefs.FleetTaskHeaderValueMax {
		return persistedTaskHeader{}, errors.New("fleet task header exceeds byte bound")
	}
	var hdr persistedTaskHeader
	if err := decodeStrictJSON(raw, &hdr); err != nil {
		return persistedTaskHeader{}, err
	}
	if hdr.Version != FleetTaskStoreFormatVersion {
		return persistedTaskHeader{}, errors.New("unsupported fleet task header version " + formatIntString(hdr.Version))
	}
	if hdr.ID == "" {
		return persistedTaskHeader{}, errors.New("fleet task header missing id")
	}
	if hdr.TotalTargets < 0 {
		return persistedTaskHeader{}, errors.New("fleet task header has negative target count")
	}
	if hdr.TargetPages != taskPagesCount(hdr.TotalTargets) {
		return persistedTaskHeader{}, errors.New("fleet task header page count mismatch")
	}
	return hdr, nil
}

func encodeTaskTargetsPage(taskID string, pageIdx int, targets []*FleetTaskTarget) ([]byte, error) {
	page := persistedTaskTargetsPage{
		Version: FleetTaskStoreFormatVersion,
		TaskID:  taskID,
		Page:    pageIdx,
		Targets: make([]FleetTaskTarget, 0, len(targets)),
	}
	for _, src := range targets {
		page.Targets = append(page.Targets, persistableTargetCopy(src))
	}
	raw, err := json.Marshal(page)
	if err != nil {
		return nil, err
	}
	if len(raw) > zefs.FleetTaskTargetsValueMax {
		return nil, errors.New("fleet task targets page exceeds 256 KiB storage bound")
	}
	return raw, nil
}

func persistableTargetCopy(src *FleetTaskTarget) FleetTaskTarget {
	cp := *src
	cp.Answer = ""
	boundedDev, _ := boundJSONText(src.Device, FleetTaskTextJSONMax)
	cp.Device = boundedDev
	if cp.DeviceHash == "" {
		cp.DeviceHash = targetKeyHash(src.Device)
	}
	boundedWriter, writerCut := boundJSONText(src.Writer, FleetTaskTextJSONMax)
	cp.Writer = boundedWriter
	if writerCut && cp.WriterHash == "" {
		cp.WriterHash = targetKeyHash(src.Writer)
	}
	boundedReason, _ := boundJSONText(src.Reason, FleetTaskReasonJSONMax)
	cp.Reason = boundedReason
	return cp
}

func encodeTaskAnswer(taskID string, target *FleetTaskTarget) ([]byte, error) {
	boundedDev, _ := boundJSONText(target.Device, FleetTaskTextJSONMax)
	ans := target.Answer
	truncated := target.AnswerTruncated
	if len(ans) > FleetTaskAnswerBytesMax {
		ans, truncated = cutAnswerBytes(ans, FleetTaskAnswerBytesMax)
	}
	rec := persistedTaskAnswer{
		Version:   FleetTaskStoreFormatVersion,
		TaskID:    taskID,
		Device:    boundedDev,
		DeviceKey: targetKeyHash(target.Device),
		Answer:    ans,
		Truncated: truncated,
	}
	raw, err := json.Marshal(rec)
	if err != nil {
		return nil, err
	}
	if len(raw) > zefs.FleetTaskAnswerValueMax {
		return nil, errors.New("fleet task answer exceeds 100 KiB storage bound")
	}
	return raw, nil
}

func loadTaskTargetPages(guard storage.WriteGuard, taskID string, expectedPages, totalTargets int, keys []string) ([]*FleetTaskTarget, error) {
	if expectedPages == 0 && len(keys) == 0 {
		if totalTargets != 0 {
			return nil, errors.New("fleet task target count mismatch")
		}
		return nil, nil
	}
	var out []*FleetTaskTarget
	for pageIdx := range expectedPages {
		key := zefs.KeyFleetTaskTargets.Key(taskID, formatPageIndex(pageIdx))
		raw, err := guard.ReadKey(key)
		if err != nil {
			return nil, err
		}
		if len(raw) > zefs.FleetTaskTargetsValueMax {
			return nil, errors.New("targets page exceeds byte bound")
		}
		var page persistedTaskTargetsPage
		if err := decodeStrictJSON(raw, &page); err != nil {
			return nil, err
		}
		if page.Version != FleetTaskStoreFormatVersion {
			return nil, errors.New("unsupported targets page version " + formatIntString(page.Version))
		}
		if page.TaskID != taskID {
			return nil, errors.New("targets page task identity mismatch")
		}
		if page.Page != pageIdx {
			return nil, errors.New("targets page index mismatch")
		}
		for i := range page.Targets {
			t := page.Targets[i]
			out = append(out, &t)
		}
	}
	if len(out) != totalTargets {
		return nil, errors.New("loaded target count mismatch")
	}
	return out, nil
}

func loadTaskAnswers(guard storage.WriteGuard, keys []string) (map[string]persistedTaskAnswer, error) {
	out := make(map[string]persistedTaskAnswer, len(keys))
	for _, key := range keys {
		raw, err := guard.ReadKey(key)
		if err != nil {
			return nil, err
		}
		if len(raw) > zefs.FleetTaskAnswerValueMax {
			return nil, errors.New("answer record exceeds byte bound")
		}
		var ans persistedTaskAnswer
		if err := decodeStrictJSON(raw, &ans); err != nil {
			return nil, err
		}
		if ans.Version != FleetTaskStoreFormatVersion {
			return nil, errors.New("unsupported answer record version " + formatIntString(ans.Version))
		}
		out[ans.DeviceKey] = ans
	}
	return out, nil
}

func hydrateLoadedTask(hdr *persistedTaskHeader, targets []*FleetTaskTarget, answers map[string]persistedTaskAnswer) *FleetTask {
	for _, target := range targets {
		keyHash := target.DeviceHash
		if keyHash == "" {
			keyHash = targetKeyHash(target.Device)
			target.DeviceHash = keyHash
		}
		if ans, ok := answers[keyHash]; ok {
			target.Answer = ans.Answer
			target.AnswerTruncated = target.AnswerTruncated || ans.Truncated
		}
	}
	task := &FleetTask{
		ID:                      hdr.ID,
		Kind:                    hdr.Kind,
		Actor:                   hdr.Actor,
		Node:                    hdr.Node,
		Summary:                 hdr.Summary,
		Reason:                  hdr.Reason,
		ToolID:                  hdr.ToolID,
		LabelLine:               hdr.LabelLine,
		LabelMasked:             hdr.LabelMasked,
		LabelTruncated:          hdr.LabelTruncated,
		RetryOf:                 hdr.RetryOf,
		DivergenceAction:        hdr.DivergenceAction,
		DivergenceDeviceVersion: hdr.DivergenceDeviceVersion,
		DivergenceHubVersion:    hdr.DivergenceHubVersion,
		State:                   hdr.State,
		IsPush:                  hdr.IsPush,
		ClosedToNew:             hdr.ClosedToNew,
		InterruptedOnRestart:    hdr.InterruptedOnRestart,
		CanceledByOperator:      hdr.CanceledByOperator,
		CreatedSeq:              hdr.CreatedSeq,
		StartedAt:               hdr.StartedAt,
		UpdatedAt:               hdr.UpdatedAt,
		WaitingSince:            hdr.WaitingSince,
		EndedAt:                 hdr.EndedAt,
		DroppedCounts:           hdr.DroppedCounts,
		Targets:                 targets,
	}
	task.rebuildIndexes()
	return task
}

func hasActiveTarget(targets []*FleetTaskTarget) bool {
	for _, target := range targets {
		if target.State.IsActive() {
			return true
		}
	}
	return false
}

func markTaskInterruptedOnRestart(task *FleetTask, now time.Time) {
	task.InterruptedOnRestart = true
	for _, target := range task.Targets {
		switch target.State {
		case TaskTargetPending:
			target.State = TaskTargetFailed
			target.Reason = "not sent: the hub restarted"
			target.UpdatedAt = now
			target.EndedAt = now
		case TaskTargetRunning:
			target.State = TaskTargetUnknown
			target.Reason = "Unknown: the hub restarted while this device was working"
			target.UpdatedAt = now
			target.EndedAt = now
		case TaskTargetWaiting, TaskTargetSucceeded, TaskTargetFailed, TaskTargetUnknown,
			TaskTargetReplaced, TaskTargetSkipped, TaskTargetCanceled:
			// Waiting and terminal targets survive hub restart unchanged.
		}
	}
	task.UpdatedAt = now
	task.EndedAt = now
	task.recomputeStateAndCounts()
}

func groupKeysByTaskID(keys []string, prefix string) map[string][]string {
	out := make(map[string][]string)
	for _, key := range keys {
		rest := strings.TrimPrefix(key, prefix)
		taskID, _, _ := strings.Cut(rest, "/")
		if taskID == "" {
			continue
		}
		out[taskID] = append(out[taskID], key)
	}
	return out
}

func taskPagesCount(targetCount int) int {
	if targetCount <= 0 {
		return 0
	}
	return (targetCount + FleetTaskTargetsPageSize - 1) / FleetTaskTargetsPageSize
}

func formatPageIndex(page int) string {
	num := formatIntString(page)
	if len(num) >= 4 {
		return num
	}
	var pad textbuf.Buffer
	for i := len(num); i < 4; i++ {
		pad.Byte('0')
	}
	pad.Str(num)
	return pad.String()
}

// boundJSONText cuts s at a UTF-8 rune boundary so its JSON string content
// (without surrounding quotes, accounting for JSON escapes) is at most maxJSONBytes.
func boundJSONText(s string, maxJSONBytes int) (string, bool) {
	if maxJSONBytes <= 0 {
		return "", s != ""
	}
	if len(s) <= maxJSONBytes {
		if jsonContentLen(s) <= maxJSONBytes {
			return s, false
		}
	}
	suffix := fleetTaskAnswerTruncatedSuffix
	suffixLen := jsonContentLen(suffix)
	limit := maxJSONBytes - suffixLen
	if limit <= 0 {
		limit = maxJSONBytes
		suffix = ""
	}
	// JSON never makes a text shorter, so the cut lies within maxJSONBytes bytes.
	lo, hi := 0, min(len(s), maxJSONBytes)
	best := 0
	for lo <= hi {
		mid := (lo + hi) / 2
		pos := mid
		for pos > 0 && !utf8.RuneStart(s[pos]) {
			pos--
		}
		if jsonContentLen(s[:pos]) <= limit {
			best = pos
			lo = mid + 1
		} else {
			if pos == 0 {
				break
			}
			hi = pos - 1
		}
	}
	return s[:best] + suffix, true
}

func jsonContentLen(s string) int {
	raw, err := json.Marshal(s)
	if err != nil {
		return len(s) * 6
	}
	if len(raw) < 2 {
		return len(s) * 6
	}
	return len(raw) - 2
}
