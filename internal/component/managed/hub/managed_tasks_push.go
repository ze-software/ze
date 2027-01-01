// Design: docs/architecture/fleet-config.md -- config-push task kind, writer attribution, push outcomes, version rules
// Related: managed_tasks.go -- task model states and bounds
// Related: managed_tasks_wait.go -- waiting push tasks, 300s/120s clocks, 5 silent connections, and no-version reasons
// Related: managed_serve.go -- ManagedServer write observer, notice queue, and ACK handling

package hub

import (
	"context"
	"errors"
	"io/fs"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/fleet"
)

// Configuration push and waiting push task timing and bound constants.
const (
	FleetPushTaskOpenWindow = 300 * time.Second
	FleetPushAnswerTimeout  = 120 * time.Second
	FleetPushMaxSilentConns = 5
)

// Push reasons passed when the hub holds no configuration version to send to a device,
// or when an open push target is replaced or waiting for a reconnect.
const (
	NoVersionTemplateNotRendered = "template-not-rendered"
	NoVersionAwaitingRollout     = "awaiting-rollout"
	NoVersionNothingAssigned     = "nothing-assigned"

	reasonReplacedByNewer  = "Replaced by a newer version"
	reasonWaitingForDevice = "Waiting for the device: it takes this version when it connects"
)

type managedWriterMark struct {
	id      uint64
	account string
	surface string
}

type managedWriteNotice struct {
	version      string
	versionKnown bool
	connected    bool
	writeAt      time.Time
}

type managedPushAnswer struct {
	isCurrent  bool
	isFetchErr bool
	ok         bool
	holding    bool
	uncompared bool
	version    string
	reason     string
	at         time.Time
}

// PushWriteEvent describes one configuration write observed for a managed device.
type PushWriteEvent struct {
	Device        string
	Version       string
	VersionKnown  bool
	Writer        string
	NoVersionKind string
	Reason        string
	Connected     bool
	WriteAt       time.Time
}

// PushNoticeOutcomeEvent describes the end of one notifyWorker attempt on a device session.
type PushNoticeOutcomeEvent struct {
	Device                 string
	NoticeVersion          string
	TakenAt                time.Time
	OK                     bool
	DisconnectedBeforeSend bool
	ServerStopping         bool
	NotifyDroppedCause     string
	SendErr                string
	CloseErr               string
}

// PushAnswerEvent describes an ACK or config-fetch outcome received from a device.
type PushAnswerEvent struct {
	Device     string
	IsCurrent  bool
	IsFetchErr bool
	OK         bool
	Holding    bool
	Uncompared bool
	Version    string
	Reason     string
	At         time.Time
}

// PushDeviceFact captures the in-memory device record facts read once after opening a push target.
type PushDeviceFact struct {
	LastWriteAt      time.Time
	ConnectedAtWrite bool
	LastNoticeSentAt time.Time
	LastAnswer       *managedPushAnswer
}

type pushTaskEventKind uint8

const (
	pushEventWrite pushTaskEventKind = iota + 1
	pushEventNoticeOutcome
	pushEventAnswer
	pushEventConnect
	pushEventDisconnect
	pushEventReloadRemoved
	pushEventTick
)

type pushTaskEvent struct {
	kind     pushTaskEventKind
	write    PushWriteEvent
	outcome  PushNoticeOutcomeEvent
	answer   PushAnswerEvent
	device   string
	at       time.Time
	stopping bool
	declared map[string]bool
	flushCh  chan error
}

// CommitDeviceConfig is the one commit entry point for writing a device's configuration.
// It refuses an empty account before setting any writer mark or calling writeFn, sets a
// unique mark under ManagedServer.mu (never the task model lock), and attributes any
// resulting push target to account even with concurrent writers on the same device.
func (s *ManagedServer) CommitDeviceConfig(name, account, surface string, writeFn func() (string, error)) (string, error) {
	if s == nil {
		return "", ErrManagedNotServing
	}
	if name == "" {
		return "", errors.New("device name cannot be empty")
	}
	if account == "" {
		return "", errors.New("commit entry point requires a non-empty writer account")
	}
	if writeFn == nil {
		return "", errors.New("write function cannot be nil")
	}

	s.mu.Lock()
	s.nextWriterMarkID++
	markID := s.nextWriterMarkID
	s.writerMarks[name] = append(s.writerMarks[name], &managedWriterMark{
		id:      markID,
		account: account,
		surface: surface,
	})
	s.mu.Unlock()

	writtenVersion := ""
	var writeErr error
	defer func() {
		s.finishWriterMark(name, markID, account, writtenVersion, writeErr)
	}()

	writtenVersion, writeErr = writeFn()
	return writtenVersion, writeErr
}

func (s *ManagedServer) finishWriterMark(name string, markID uint64, account, writtenVersion string, writeErr error) {
	var emit *pushTaskEvent

	s.mu.Lock()
	marks := s.writerMarks[name]
	for i, m := range marks {
		if m.id == markID {
			marks = slices.Delete(marks, i, i+1)
			break
		}
	}
	if len(marks) == 0 {
		delete(s.writerMarks, name)
	} else {
		s.writerMarks[name] = marks
	}

	if notice := s.pendingNotices[name]; notice != nil {
		matched := false
		if writeErr == nil {
			if notice.versionKnown && writtenVersion != "" && notice.version == writtenVersion {
				matched = true
			}
			if !notice.versionKnown && writtenVersion != "" {
				notice.version = writtenVersion
				notice.versionKnown = true
				matched = true
			}
		}
		if matched {
			delete(s.pendingNotices, name)
			emit = &pushTaskEvent{
				kind: pushEventWrite,
				write: PushWriteEvent{
					Device:       name,
					Version:      notice.version,
					VersionKnown: notice.versionKnown,
					Writer:       account,
					Connected:    notice.connected,
					WriteAt:      notice.writeAt,
				},
			}
		} else if len(marks) == 0 {
			delete(s.pendingNotices, name)
			emit = &pushTaskEvent{
				kind: pushEventWrite,
				write: PushWriteEvent{
					Device:       name,
					Version:      notice.version,
					VersionKnown: notice.versionKnown,
					Writer:       "",
					Connected:    notice.connected,
					WriteAt:      notice.writeAt,
				},
			}
		}
	}
	if emit != nil {
		s.enqueuePushTaskEventLocked(emit)
	}
	s.mu.Unlock()
}

// NotifyDeviceConfigWithNoVersion informs the push task model that a device has
// no renderable configuration, awaits a rollout, or has nothing assigned.
func (s *ManagedServer) NotifyDeviceConfigWithNoVersion(name, account, _, noVersionKind, reason string) {
	if s == nil {
		return
	}
	if name == "" {
		return
	}
	now := s.currentTime().UTC()
	s.mu.Lock()
	device := s.devices[name]
	connected := device != nil && device.conn != nil
	if device != nil {
		device.lastWriteAt = now
		device.connectedAtWrite = connected
	}
	s.enqueuePushTaskEventLocked(&pushTaskEvent{
		kind: pushEventWrite,
		write: PushWriteEvent{
			Device:        name,
			Writer:        account,
			NoVersionKind: noVersionKind,
			Reason:        reason,
			Connected:     connected,
			WriteAt:       now,
		},
	})
	s.mu.Unlock()
}

func (s *ManagedServer) recordConfigWriteNotice(name string) {
	if s.tasks == nil {
		return
	}
	var version string
	var versionKnown bool
	if s.svc != nil && s.svc.readConfig != nil {
		if data, err := s.svc.readConfig(name); err == nil {
			version = fleet.VersionHash(data)
			versionKnown = true
		}
	}

	s.mu.Lock()
	device := s.devices[name]
	if device == nil {
		s.mu.Unlock()
		return
	}
	writeAt := device.lastWriteAt
	if writeAt.IsZero() {
		writeAt = s.currentTime().UTC()
	}
	connected := device.connectedAtWrite
	if len(s.writerMarks[name]) > 0 {
		s.pendingNotices[name] = &managedWriteNotice{
			version:      version,
			versionKnown: versionKnown,
			connected:    connected,
			writeAt:      writeAt,
		}
		s.mu.Unlock()
		return
	}
	s.enqueuePushTaskEventLocked(&pushTaskEvent{
		kind: pushEventWrite,
		write: PushWriteEvent{
			Device:       name,
			Version:      version,
			VersionKnown: versionKnown,
			Writer:       "",
			Connected:    connected,
			WriteAt:      writeAt,
		},
	})
	s.mu.Unlock()
}

func (s *ManagedServer) recordDevicePushAnswer(name string, ans PushAnswerEvent) {
	s.mu.Lock()
	if s.devices[name] != nil {
		if s.pushAnswers == nil {
			s.pushAnswers = make(map[string]*managedPushAnswer)
		}
		cp := managedPushAnswer{
			isCurrent:  ans.IsCurrent,
			isFetchErr: ans.IsFetchErr,
			ok:         ans.OK,
			holding:    ans.Holding,
			uncompared: ans.Uncompared,
			version:    ans.Version,
			reason:     ans.Reason,
			at:         ans.At,
		}
		s.pushAnswers[name] = &cp
	}
	s.enqueuePushTaskEventLocked(&pushTaskEvent{
		kind:   pushEventAnswer,
		answer: ans,
	})
	s.mu.Unlock()
}

func (s *ManagedServer) enqueuePushTaskEventLocked(ev *pushTaskEvent) {
	if s.tasks == nil {
		return
	}
	if ev == nil {
		return
	}
	s.pushTaskQueue = append(s.pushTaskQueue, ev)
	select {
	case s.pushTaskWake <- struct{}{}:
	default:
	}
}

func (s *ManagedServer) enqueuePushTaskEvent(ev *pushTaskEvent) {
	if s.tasks == nil {
		return
	}
	s.mu.Lock()
	s.enqueuePushTaskEventLocked(ev)
	s.mu.Unlock()
}

func (s *ManagedServer) readDevicePushFact(device string) PushDeviceFact {
	s.mu.Lock()
	defer s.mu.Unlock()
	var fact PushDeviceFact
	if d := s.devices[device]; d != nil {
		fact.LastWriteAt = d.lastWriteAt
		fact.ConnectedAtWrite = d.connectedAtWrite
		fact.LastNoticeSentAt = d.lastNoticeSentAt
	}
	if ans := s.pushAnswers[device]; ans != nil {
		cp := *ans
		fact.LastAnswer = &cp
	}
	return fact
}

func (s *ManagedServer) pushTaskWorker() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		s.drainPushTaskQueue()
		select {
		case <-s.pushTaskWake:
		case <-ticker.C:
			s.enqueuePushTaskEvent(&pushTaskEvent{
				kind: pushEventTick,
				at:   s.currentTime().UTC(),
			})
		case <-s.ctx.Done():
			s.drainPushTaskQueue()
			return
		}
	}
}

func (s *ManagedServer) drainPushTaskQueue() {
	s.pushDrainMu.Lock()
	defer s.pushDrainMu.Unlock()
	s.drainPushTaskQueueLocked()
}

// drainPushTaskQueueLocked applies every queued event in queue order. The
// caller MUST hold pushDrainMu and MUST NOT hold mu.
func (s *ManagedServer) drainPushTaskQueueLocked() {
	for {
		s.mu.Lock()
		if len(s.pushTaskQueue) == 0 {
			s.mu.Unlock()
			return
		}
		batch := s.pushTaskQueue
		s.pushTaskQueue = nil
		s.mu.Unlock()

		for _, ev := range batch {
			if ev.flushCh != nil {
				ev.flushCh <- nil
				continue
			}
			s.processPushTaskEvent(ev)
		}
	}
}

// FlushPushTasks waits until all queued push-task events and task store persistence finish.
func (s *ManagedServer) FlushPushTasks(ctx context.Context) error {
	if s == nil {
		return nil
	}
	if s.tasks == nil {
		return nil
	}
	s.drainPushTaskQueue()
	ch := make(chan error, 1)
	s.enqueuePushTaskEvent(&pushTaskEvent{flushCh: ch})
	if s.ctx == nil {
		s.drainPushTaskQueue()
	}
	select {
	case flushErr := <-ch:
		_ = flushErr
	case <-ctx.Done():
		return ctx.Err()
	case <-s.stopCh:
		s.drainPushTaskQueue()
	}
	return s.tasks.Flush(ctx)
}

func (s *ManagedServer) processPushTaskEvent(ev *pushTaskEvent) {
	if s.tasks == nil {
		return
	}
	hubVersionFn := s.currentHubVersionForTask
	switch ev.kind {
	case pushEventWrite:
		writeEv := ev.write
		if writeEv.NoVersionKind == "" && !writeEv.VersionKnown && s.svc != nil && s.svc.readConfig != nil {
			if data, err := s.svc.readConfig(writeEv.Device); err == nil {
				writeEv.Version = fleet.VersionHash(data)
				writeEv.VersionKnown = true
			}
		}
		fact := s.readDevicePushFact(writeEv.Device)
		_ = s.tasks.ApplyPushWrite(writeEv, fact, hubVersionFn)
	case pushEventNoticeOutcome:
		_ = s.tasks.ApplyPushNoticeOutcome(ev.outcome)
	case pushEventAnswer:
		_ = s.tasks.ApplyPushAnswer(ev.answer, hubVersionFn)
	case pushEventConnect:
		s.tasks.ApplyPushConnect(ev.device, ev.at)
	case pushEventDisconnect:
		s.tasks.ApplyPushDisconnect(ev.device, ev.at, ev.stopping)
	case pushEventReloadRemoved:
		s.tasks.ApplyPushReloadRemoved(ev.declared, ev.at)
	case pushEventTick:
		s.tasks.TickPushTasks(ev.at)
	}
}

func (s *ManagedServer) currentHubVersionForTask(name string) (string, bool, error) {
	if s.svc == nil {
		return "", false, errors.New("no config service")
	}
	if s.svc.readConfig == nil {
		return "", false, errors.New("no config reader")
	}
	data, err := s.svc.readConfig(name)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", false, nil
		}
		if errors.Is(err, ErrClientConfigNotFound) {
			return "", false, nil
		}
		return "", false, err
	}
	return fleet.VersionHash(data), true, nil
}

// ApplyPushWrite creates, joins, or updates a config-push target in response to a device write.
func (s *ManagedTaskStore) ApplyPushWrite(
	ev PushWriteEvent,
	fact PushDeviceFact,
	hubVersionFn func(name string) (string, bool, error),
) error {
	if ev.Device == "" {
		return errors.New("device name cannot be empty")
	}
	now := ev.WriteAt
	if now.IsZero() {
		now = s.currentTime().UTC()
	}

	s.mu.Lock()
	var touched []string
	var replacedTaskID string

	switch ev.NoVersionKind {
	case NoVersionNothingAssigned:
		s.closeOpenTargetsLocked(ev.Device, TaskTargetSkipped, "nothing assigned", "", now, &touched)
		s.schedulePushDirtyLocked(touched)
		evicted, modified := s.enforceBoundsLocked(now)
		s.mu.Unlock()
		s.schedulePersistenceEffects(evicted, modified)
		return nil

	case NoVersionTemplateNotRendered:
		reason := ev.Reason
		if reason == "" {
			reason = "template cannot be rendered"
		}
		task, target := s.placeConnectedNoVersionFailedLocked(ev.Device, ev.Writer, reason, now, &touched)
		_ = target
		replacedTaskID = task.ID
		s.closeOtherOpenTargetsLocked(ev.Device, task.ID, reasonReplacedByNewer, replacedTaskID, now, &touched)
		s.schedulePushDirtyLocked(touched)
		evicted, modified := s.enforceBoundsLocked(now)
		s.mu.Unlock()
		s.schedulePersistenceEffects(evicted, modified)
		return nil
	}

	waitingTarget := ev.NoVersionKind == NoVersionAwaitingRollout
	if !ev.Connected {
		waitingTarget = true
	}
	if waitingTarget {
		targetTask := s.placeWaitingPushTargetLocked(ev, now, &touched)
		if targetTask != nil {
			s.closeOtherWaitingOrOpenTargetsLocked(ev.Device, targetTask.ID, ev.Connected, now, &touched)
		}
		s.schedulePushDirtyLocked(touched)
		evicted, modified := s.enforceBoundsLocked(now)
		s.mu.Unlock()
		s.schedulePersistenceEffects(evicted, modified)
		return nil
	}

	// Connected device with a configuration version:
	// First check if an open push task already holds a Pending or Running target for this device.
	targetTask, target := s.openOrJoinConnectedPushLocked(ev, now, &touched)
	if targetTask != nil {
		s.closeNonOpenPushOpenTargetsLocked(ev.Device, targetTask.ID, now, &touched)
		if !fact.LastNoticeSentAt.IsZero() && !fact.LastNoticeSentAt.Before(now) {
			if target.State == TaskTargetPending {
				wasEnded := targetTask.State.IsEnded()
				target.State = TaskTargetRunning
				target.NoticeSentAt = fact.LastNoticeSentAt
				target.UpdatedAt = fact.LastNoticeSentAt
				targetTask.recomputeStateAndCounts()
				s.notifyTaskUpdateLocked(targetTask, []string{ev.Device}, wasEnded, fact.LastNoticeSentAt)
			}
		}
	}
	s.schedulePushDirtyLocked(touched)
	evicted, modified := s.enforceBoundsLocked(now)
	s.mu.Unlock()
	s.schedulePersistenceEffects(evicted, modified)

	if fact.LastAnswer != nil && !fact.LastAnswer.at.Before(now) {
		ansEv := PushAnswerEvent{
			Device:     ev.Device,
			IsCurrent:  fact.LastAnswer.isCurrent,
			IsFetchErr: fact.LastAnswer.isFetchErr,
			OK:         fact.LastAnswer.ok,
			Holding:    fact.LastAnswer.holding,
			Uncompared: fact.LastAnswer.uncompared,
			Version:    fact.LastAnswer.version,
			Reason:     fact.LastAnswer.reason,
			At:         fact.LastAnswer.at,
		}
		_ = s.ApplyPushAnswer(ansEv, hubVersionFn)
	}
	return nil
}

func (s *ManagedTaskStore) placeConnectedNoVersionFailedLocked(
	device, writer, reason string,
	now time.Time,
	touched *[]string,
) (*FleetTask, *FleetTaskTarget) {
	openTask := s.newestOpenPushTaskLocked()
	if openTask != nil {
		if idx, ok := openTask.lookupTargetIndex(device); ok {
			t := openTask.Targets[idx]
			replaceable := t.State.IsActive()
			if t.State.IsWaiting() {
				replaceable = true
			}
			if replaceable {
				wasEnded := openTask.State.IsEnded()
				t.Writer = writer
				t.State = TaskTargetFailed
				t.NoVersionKind = NoVersionTemplateNotRendered
				t.Reason = reason
				t.WriteAt = now
				t.UpdatedAt = now
				t.EndedAt = now
				openTask.UpdatedAt = now
				openTask.recomputeStateAndCounts()
				if !openTask.State.IsActive() && !openTask.isWaitingClass() {
					openTask.EndedAt = now
				}
				s.notifyTaskUpdateLocked(openTask, []string{device}, wasEnded, now)
				*touched = appendUnique(*touched, openTask.ID)
				return openTask, t
			}
		}
	}

	task := s.newPushTaskLocked([]FleetTaskTargetInput{{
		Device:        device,
		Writer:        writer,
		State:         TaskTargetFailed,
		NoVersionKind: NoVersionTemplateNotRendered,
		Reason:        reason,
	}}, now)
	task.Targets[0].WriteAt = now
	s.insertTaskLocked(task)
	*touched = appendUnique(*touched, task.ID)
	return task, task.Targets[0]
}

func (s *ManagedTaskStore) openOrJoinConnectedPushLocked(
	ev PushWriteEvent,
	now time.Time,
	touched *[]string,
) (*FleetTask, *FleetTaskTarget) {
	// 1. Reuse existing Pending/Running target in any open active push task.
	for _, task := range slices.Backward(s.order) {
		if !task.IsPush {
			continue
		}
		if task.ClosedToNew {
			continue
		}
		if !task.State.IsActive() {
			continue
		}
		idx, ok := task.lookupTargetIndex(ev.Device)
		if !ok {
			continue
		}
		t := task.Targets[idx]
		if !t.State.IsActive() {
			continue
		}
		if t.WantedVersion == ev.Version && t.State == TaskTargetPending {
			if ev.Writer != "" {
				t.Writer = ev.Writer
			}
			t.WriteAt = now
			t.UpdatedAt = now
			*touched = appendUnique(*touched, task.ID)
			return task, t
		}
		t.WantedVersion = ev.Version
		t.Writer = ev.Writer
		t.State = TaskTargetPending
		t.AckVersion = ""
		t.Reason = ""
		t.NoVersionKind = ""
		t.NoticeSentAt = time.Time{}
		t.ConnectedWaitSince = time.Time{}
		t.ConnectionsWithoutAnswer = 0
		wasEnded := task.State.IsEnded()
		t.WriteAt = now
		t.UpdatedAt = now
		t.EndedAt = time.Time{}
		task.UpdatedAt = now
		task.recomputeStateAndCounts()
		s.notifyTaskUpdateLocked(task, []string{ev.Device}, wasEnded, now)
		*touched = appendUnique(*touched, task.ID)
		return task, t
	}

	// 2. Count open active push tasks. While fewer than 4 are open, start a new push task.
	openCount := 0
	var newestOpen *FleetTask
	for _, task := range slices.Backward(s.order) {
		if task.IsPush && !task.ClosedToNew && task.State.IsActive() {
			openCount++
			if newestOpen == nil {
				newestOpen = task
			}
		}
	}

	if openCount < FleetTaskPushOpenMax {
		closedCount := s.countClosedActivePushLocked()
		activePush := openCount + closedCount
		if activePush < FleetTaskPushActiveMax {
			task := s.newPushTaskLocked([]FleetTaskTargetInput{{
				Device:        ev.Device,
				Writer:        ev.Writer,
				State:         TaskTargetPending,
				WantedVersion: ev.Version,
			}}, now)
			task.Targets[0].WriteAt = now
			s.insertTaskLocked(task)
			*touched = appendUnique(*touched, task.ID)
			return task, task.Targets[0]
		}
	}

	// 3. Otherwise join newest open active push task.
	if newestOpen != nil {
		if idx, ok := newestOpen.lookupTargetIndex(ev.Device); ok {
			t := newestOpen.Targets[idx]
			t.WantedVersion = ev.Version
			t.Writer = ev.Writer
			t.State = TaskTargetPending
			t.AckVersion = ""
			t.Reason = ""
			t.NoVersionKind = ""
			t.NoticeSentAt = time.Time{}
			t.ConnectedWaitSince = time.Time{}
			t.ConnectionsWithoutAnswer = 0
			wasEnded := newestOpen.State.IsEnded()
			t.WriteAt = now
			t.UpdatedAt = now
			t.EndedAt = time.Time{}
			newestOpen.UpdatedAt = now
			newestOpen.recomputeStateAndCounts()
			s.notifyTaskUpdateLocked(newestOpen, []string{ev.Device}, wasEnded, now)
			*touched = appendUnique(*touched, newestOpen.ID)
			return newestOpen, t
		}
		target := &FleetTaskTarget{
			Device:        ev.Device,
			DeviceHash:    targetKeyHash(ev.Device),
			Writer:        ev.Writer,
			State:         TaskTargetPending,
			WantedVersion: ev.Version,
			StartedAt:     now,
			UpdatedAt:     now,
			WriteAt:       now,
		}
		newestOpen.Targets = append(newestOpen.Targets, target)
		newestOpen.UpdatedAt = now
		newestOpen.rebuildIndexes()
		*touched = appendUnique(*touched, newestOpen.ID)
		return newestOpen, target
	}

	// Fallback if 8 closed/saturated push tasks exist without an open one: create one with ClosedToNew or return nil.
	return nil, nil
}

func (s *ManagedTaskStore) newPushTaskLocked(targets []FleetTaskTargetInput, now time.Time) *FleetTask {
	kindSpec, ok := s.LookupKind(TaskKindConfigPush)
	if !ok {
		kindSpec = FleetTaskKindSpec{
			Kind:             TaskKindConfigPush,
			Label:            "Configuration push",
			IsPush:           true,
			CanRetry:         true,
			AnswerVisibility: TaskAnswerVisibilityDeviceReader,
		}
	}
	task, _ := s.buildTaskFromSpec(FleetTaskStartSpec{
		Kind:    TaskKindConfigPush,
		Actor:   "",
		Targets: targets,
	}, kindSpec, now)
	id, seq := s.allocateIDLocked()
	task.ID = id
	task.CreatedSeq = seq
	return task
}

func (s *ManagedTaskStore) countClosedActivePushLocked() int {
	n := 0
	for _, task := range s.order {
		if task.IsPush && task.ClosedToNew && task.State.IsActive() {
			n++
		}
	}
	return n
}

func (s *ManagedTaskStore) newestOpenPushTaskLocked() *FleetTask {
	for _, task := range slices.Backward(s.order) {
		if task.IsPush && !task.ClosedToNew && task.State.IsActive() {
			return task
		}
	}
	return nil
}

func (s *ManagedTaskStore) closeOpenTargetsLocked(
	device string,
	state FleetTaskTargetState,
	reason, replacedBy string,
	now time.Time,
	touched *[]string,
) {
	for _, task := range s.order {
		if !isVersionTrackedTask(task) {
			continue
		}
		idx, ok := task.lookupTargetIndex(device)
		if !ok {
			continue
		}
		t := task.Targets[idx]
		if !t.State.IsActive() && !t.State.IsWaiting() {
			continue
		}
		wasEnded := task.State.IsEnded()
		t.State = state
		t.Reason = reason
		t.ReplacedByTask = replacedBy
		t.UpdatedAt = now
		t.EndedAt = now
		task.UpdatedAt = now
		task.recomputeStateAndCounts()
		if !task.State.IsActive() && !task.isWaitingClass() {
			task.EndedAt = now
		}
		s.notifyTaskUpdateLocked(task, []string{device}, wasEnded, now)
		*touched = appendUnique(*touched, task.ID)
	}
}

func (s *ManagedTaskStore) closeOtherOpenTargetsLocked(
	device, keepTaskID, reason, replacedBy string,
	now time.Time,
	touched *[]string,
) {
	for _, task := range s.order {
		if task.ID == keepTaskID {
			continue
		}
		if !isVersionTrackedTask(task) {
			continue
		}
		idx, ok := task.lookupTargetIndex(device)
		if !ok {
			continue
		}
		t := task.Targets[idx]
		if !t.State.IsActive() && !t.State.IsWaiting() {
			continue
		}
		wasEnded := task.State.IsEnded()
		t.State = stateReplacedTarget()
		t.Reason = reason
		t.ReplacedByTask = replacedBy
		t.UpdatedAt = now
		t.EndedAt = now
		task.UpdatedAt = now
		task.recomputeStateAndCounts()
		if !task.State.IsActive() && !task.isWaitingClass() {
			task.EndedAt = now
		}
		s.notifyTaskUpdateLocked(task, []string{device}, wasEnded, now)
		*touched = appendUnique(*touched, task.ID)
	}
}

func stateReplacedTarget() FleetTaskTargetState {
	return TaskTargetReplaced
}

func (s *ManagedTaskStore) closeNonOpenPushOpenTargetsLocked(
	device, newPushTaskID string,
	now time.Time,
	touched *[]string,
) {
	for _, task := range s.order {
		if task.ID == newPushTaskID {
			continue
		}
		if !isVersionTrackedTask(task) {
			continue
		}
		if task.IsPush && !task.ClosedToNew && task.State.IsActive() {
			continue
		}
		idx, ok := task.lookupTargetIndex(device)
		if !ok {
			continue
		}
		t := task.Targets[idx]
		if !t.State.IsActive() && !t.State.IsWaiting() {
			continue
		}
		wasEnded := task.State.IsEnded()
		t.State = TaskTargetReplaced
		t.Reason = reasonReplacedByNewer
		t.ReplacedByTask = newPushTaskID
		t.UpdatedAt = now
		t.EndedAt = now
		task.UpdatedAt = now
		task.recomputeStateAndCounts()
		if !task.State.IsActive() && !task.isWaitingClass() {
			task.EndedAt = now
		}
		s.notifyTaskUpdateLocked(task, []string{device}, wasEnded, now)
		*touched = appendUnique(*touched, task.ID)
	}
}

func (s *ManagedTaskStore) schedulePushDirtyLocked(taskIDs []string) {
	if s.store == nil {
		return
	}
	for _, id := range taskIDs {
		s.dirtyHeader[id] = struct{}{}
		s.dirtyAllPages[id] = struct{}{}
	}
	if len(taskIDs) > 0 {
		s.wakeWriterLocked()
	}
}

func appendUnique(items []string, item string) []string {
	if item == "" {
		return items
	}
	if slices.Contains(items, item) {
		return items
	}
	return append(items, item)
}

// ApplyPushNoticeOutcome transitions open config-push targets after a notifyWorker
// attempt, preserving newer-write targets per "A push that fails after a newer write".
func (s *ManagedTaskStore) ApplyPushNoticeOutcome(ev PushNoticeOutcomeEvent) error {
	now := s.currentTime().UTC()
	s.mu.Lock()
	var touched []string
	var stageList []stagedTargetUpdate

	for _, task := range s.order {
		if !isVersionTrackedTask(task) {
			continue
		}
		idx, ok := task.lookupTargetIndex(ev.Device)
		if !ok {
			continue
		}
		t := task.Targets[idx]
		if t.State != TaskTargetPending && t.State != TaskTargetRunning {
			continue
		}
		newerWrite := !t.WriteAt.IsZero() && ev.TakenAt.Before(t.WriteAt)
		if newerWrite {
			switch {
			case ev.OK:
				// The device took the earlier notice; target remains Pending for its newer notice.
			case ev.NotifyDroppedCause != "":
				// Cannot build notice while connection remains open -> target stays Pending.
			case ev.CloseErr != "":
				// Hub could not close connection -> stays Pending while connected.
			case ev.DisconnectedBeforeSend, ev.SendErr != "":
				// Connection closed after failing/disconnect -> Waiting until reconnect.
				s.applyOrStagePushLocked(task, t, FleetTaskTargetUpdate{
					State:      TaskTargetWaiting,
					Reason:     reasonWaitingForDevice,
					ForWriteAt: t.WriteAt,
				}, now, false, &touched, &stageList)
			}
			continue
		}

		if ev.OK {
			s.applyOrStagePushLocked(task, t, FleetTaskTargetUpdate{
				State:        TaskTargetRunning,
				NoticeSentAt: ev.TakenAt,
				ForWriteAt:   t.WriteAt,
			}, now, false, &touched, &stageList)
			continue
		}
		if ev.ServerStopping {
			continue
		}
		if ev.DisconnectedBeforeSend {
			s.applyOrStagePushLocked(task, t, FleetTaskTargetUpdate{
				State:      TaskTargetWaiting,
				Reason:     reasonWaitingForDevice,
				ForWriteAt: t.WriteAt,
			}, now, false, &touched, &stageList)
			continue
		}
		if ev.NotifyDroppedCause != "" {
			var msg textbuf.Buffer
			msg.Str(ev.NotifyDroppedCause).Str("; the device was not told: it takes this version at its next fetch")
			s.applyOrStagePushLocked(task, t, FleetTaskTargetUpdate{
				State:      TaskTargetFailed,
				Reason:     msg.String(),
				ForWriteAt: t.WriteAt,
			}, now, true, &touched, &stageList)
			continue
		}
		if ev.SendErr != "" {
			var msg textbuf.Buffer
			msg.Str(ev.SendErr)
			if ev.CloseErr == "" {
				msg.Str("; the device fetches this version when it reconnects")
			} else {
				msg.Str("; close failed: ").Str(ev.CloseErr)
			}
			s.applyOrStagePushLocked(task, t, FleetTaskTargetUpdate{
				State:      TaskTargetFailed,
				Reason:     msg.String(),
				ForWriteAt: t.WriteAt,
			}, now, true, &touched, &stageList)
		}
	}

	s.enqueueStagedAndDirtyLocked(touched, stageList)
	evicted, modified := s.enforceBoundsLocked(now)
	s.mu.Unlock()
	s.schedulePersistenceEffects(evicted, modified)
	return nil
}

// ApplyPushAnswer evaluates a config-ack or config-fetch outcome against every open
// target of ev.Device that waits for a configuration version, according to "Which
// version an answer is about".
func (s *ManagedTaskStore) ApplyPushAnswer(
	ev PushAnswerEvent,
	hubVersionFn func(name string) (string, bool, error),
) error {
	now := ev.At
	if now.IsZero() {
		now = s.currentTime().UTC()
	}

	var hubVersion string
	var hasHubVersion bool
	var hubErr error
	queriedHub := false
	readHubVersion := func() (string, bool, error) {
		if queriedHub {
			return hubVersion, hasHubVersion, hubErr
		}
		queriedHub = true
		if hubVersionFn != nil {
			hubVersion, hasHubVersion, hubErr = hubVersionFn(ev.Device)
		}
		return hubVersion, hasHubVersion, hubErr
	}

	// Pre-check hub version outside s.mu when version differs, or read lazily inside lock?
	// Never run storage I/O under s.mu: check first if any open target mismatches ev.Version.
	s.mu.Lock()
	needsHubLookup := false
	for _, task := range s.order {
		if !isVersionTrackedTask(task) {
			continue
		}
		idx, ok := task.lookupTargetIndex(ev.Device)
		if !ok {
			continue
		}
		t := task.Targets[idx]
		if !t.State.IsActive() && !t.State.IsWaiting() {
			continue
		}
		if ev.Version != "" && ev.Version != t.WantedVersion {
			needsHubLookup = true
			break
		}
	}
	s.mu.Unlock()

	if needsHubLookup {
		_, _, _ = readHubVersion()
	}

	s.mu.Lock()
	var touched []string
	var stageList []stagedTargetUpdate

	for _, task := range s.order {
		if !isVersionTrackedTask(task) {
			continue
		}
		idx, ok := task.lookupTargetIndex(ev.Device)
		if !ok {
			continue
		}
		t := task.Targets[idx]
		if !t.State.IsActive() && !t.State.IsWaiting() {
			continue
		}
		if !t.WriteAt.IsZero() && now.Before(t.WriteAt) {
			continue // Answer from before this write is never read for this target.
		}

		if ev.IsFetchErr {
			s.applyOrStagePushLocked(task, t, FleetTaskTargetUpdate{
				Reason:     ev.Reason,
				ForWriteAt: t.WriteAt,
			}, now, false, &touched, &stageList)
			continue
		}

		noVersion := ev.Uncompared
		if ev.Version == "" {
			noVersion = true
		}
		if noVersion {
			if ev.Reason != "" {
				s.applyOrStagePushLocked(task, t, FleetTaskTargetUpdate{
					Reason:     ev.Reason,
					ForWriteAt: t.WriteAt,
				}, now, false, &touched, &stageList)
			}
			continue
		}

		if ev.IsCurrent {
			if ev.Holding {
				continue // Still holding with chain mismatch sends nothing; wait for timeout or ack.
			}
			if ev.Version == t.WantedVersion {
				s.applyOrStagePushLocked(task, t, FleetTaskTargetUpdate{
					State:      TaskTargetSucceeded,
					AckVersion: ev.Version,
					Reason:     "the device already runs this version",
					ForWriteAt: t.WriteAt,
				}, now, true, &touched, &stageList)
				continue
			}
			if hasHubVersion && hubErr == nil && ev.Version == hubVersion {
				s.applyOrStagePushLocked(task, t, FleetTaskTargetUpdate{
					State:      TaskTargetReplaced,
					AckVersion: ev.Version,
					Reason:     reasonReplacedByNewer,
					ForWriteAt: t.WriteAt,
				}, now, true, &touched, &stageList)
			}
			continue
		}

		// Explicit config-ack with version:
		if ev.Version == t.WantedVersion {
			if ev.OK {
				s.applyOrStagePushLocked(task, t, FleetTaskTargetUpdate{
					State:      TaskTargetSucceeded,
					AckVersion: ev.Version,
					ForWriteAt: t.WriteAt,
				}, now, true, &touched, &stageList)
				continue
			}
			// Refused or holding for the wanted version:
			if ev.Holding && task.Kind == TaskKindDivergenceResolution {
				// Revert keeps Running when the device held just before the decision reached it.
				continue
			}
			reason := ev.Reason
			if reason == "" {
				reason = "device refused configuration"
			}
			s.applyOrStagePushLocked(task, t, FleetTaskTargetUpdate{
				State:      TaskTargetFailed,
				AckVersion: ev.Version,
				Reason:     reason,
				ForWriteAt: t.WriteAt,
			}, now, true, &touched, &stageList)
			continue
		}

		// Answer names ANOTHER version:
		if hubErr != nil {
			continue // Hub version unreadable -> stays open.
		}
		if hasHubVersion && ev.Version == hubVersion {
			s.applyOrStagePushLocked(task, t, FleetTaskTargetUpdate{
				State:      TaskTargetReplaced,
				AckVersion: ev.Version,
				Reason:     reasonReplacedByNewer,
				ForWriteAt: t.WriteAt,
			}, now, true, &touched, &stageList)
		}
	}

	s.enqueueStagedAndDirtyLocked(touched, stageList)
	evicted, modified := s.enforceBoundsLocked(now)
	s.mu.Unlock()
	s.schedulePersistenceEffects(evicted, modified)
	return nil
}

func (s *ManagedTaskStore) applyOrStagePushLocked(
	task *FleetTask,
	target *FleetTaskTarget,
	upd FleetTaskTargetUpdate,
	now time.Time,
	isResult bool,
	touched *[]string,
	stageList *[]stagedTargetUpdate,
) {
	if s.store == nil {
		applyTargetUpdate(task, target, upd, now, false)
		*touched = appendUnique(*touched, task.ID)
		return
	}
	if !isResult {
		applyTargetUpdate(task, target, upd, now, false)
		*touched = appendUnique(*touched, task.ID)
		return
	}
	*stageList = append(*stageList, stagedTargetUpdate{
		taskID: task.ID,
		device: target.Device,
		upd:    upd,
		at:     now,
	})
}

func (s *ManagedTaskStore) enqueueStagedAndDirtyLocked(touched []string, stageList []stagedTargetUpdate) {
	if s.store == nil {
		return
	}
	for _, id := range touched {
		s.dirtyHeader[id] = struct{}{}
		s.dirtyAllPages[id] = struct{}{}
	}
	if len(stageList) > 0 {
		s.stagedUpdates = append(s.stagedUpdates, stageList...)
	}
	if len(touched) > 0 || len(stageList) > 0 {
		s.wakeWriterLocked()
	}
}
