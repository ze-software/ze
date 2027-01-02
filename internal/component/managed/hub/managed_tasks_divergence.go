// Design: docs/architecture/fleet-config.md -- divergence-resolution task kind and adopt mark
// Related: managed_tasks_push.go -- writer marks and notice queue
// Related: managed_tasks_wait.go -- waiting targets, timeouts, and silent connections

package hub

import (
	"errors"
	"slices"
	"time"
)

const (
	DivergenceActionAdopt  = "adopt"
	DivergenceActionRevert = "revert"

	reasonWaitingOperatorSlot = "Waiting for an active task slot"
)

// DivergenceDecisionSpec describes one divergence adopt or revert decision task.
type DivergenceDecisionSpec struct {
	Device        string
	Actor         string
	Action        string
	DeviceVersion string
	HubVersion    string
	WantedVersion string
	Connected     bool
	WriteAt       time.Time
}

// isVersionTrackedTask reports whether the targets of task wait for a device to
// take a configuration version. Only such a target may be closed by a
// configuration write, by a device's answer to one, or by the end of its
// declaration: a diagnostic run or a relayed command ends with its own result.
func isVersionTrackedTask(task *FleetTask) bool {
	if task == nil {
		return false
	}
	if task.IsPush {
		return true
	}
	if task.Kind == TaskKindConfigPush {
		return true
	}
	return task.Kind == TaskKindDivergenceResolution
}

// StartDivergenceDecisionTask records a divergence decision task. A decision
// task is never refused due to active operator bounds: if the device is
// disconnected or 24 active operator tasks are already open, the target begins
// in Waiting (consuming one of the 64 waiting-operator slots).
func (s *ManagedTaskStore) StartDivergenceDecisionTask(spec DivergenceDecisionSpec) (FleetTask, error) {
	if spec.Device == "" {
		return FleetTask{}, errors.New("divergence decision task requires a device")
	}
	if spec.WantedVersion == "" {
		return FleetTask{}, errors.New("divergence decision task requires a wanted version")
	}
	kindSpec, ok := s.LookupKind(TaskKindDivergenceResolution)
	if !ok {
		return FleetTask{}, errors.New("unknown fleet task kind: " + TaskKindDivergenceResolution)
	}

	now := s.currentTime().UTC()
	writeAt := spec.WriteAt
	if writeAt.IsZero() {
		writeAt = now
	}

	s.mu.Lock()
	// Supersede prior Waiting or active targets for the same device so stale
	// decisions or pushes never close out of order against the new decision.
	var touched []string
	activeOp := s.countActiveOperatorLocked()
	startWaiting := !spec.Connected
	reason := ""
	if startWaiting {
		reason = reasonWaitingForDevice
	} else if activeOp >= FleetTaskOperatorActiveMax {
		startWaiting = true
		reason = reasonWaitingOperatorSlot
	}
	initState := TaskTargetPending
	if startWaiting {
		initState = TaskTargetWaiting
	}

	startSpec := FleetTaskStartSpec{
		Kind:                    TaskKindDivergenceResolution,
		Actor:                   spec.Actor,
		DivergenceAction:        spec.Action,
		DivergenceDeviceVersion: spec.DeviceVersion,
		DivergenceHubVersion:    spec.HubVersion,
		Targets: []FleetTaskTargetInput{{
			Device:        spec.Device,
			Writer:        spec.Actor,
			State:         initState,
			WantedVersion: spec.WantedVersion,
			Reason:        reason,
		}},
	}
	task, err := s.buildTaskFromSpec(startSpec, kindSpec, now)
	if err != nil {
		s.mu.Unlock()
		return FleetTask{}, err
	}
	task.Targets[0].WriteAt = writeAt
	id, seq := s.allocateIDLocked()
	task.ID = id
	task.CreatedSeq = seq
	s.closeOtherWaitingOrOpenTargetsLocked(spec.Device, task.ID, spec.Connected, now, &touched)
	s.insertTaskLocked(task)
	s.schedulePushDirtyLocked(appendUnique(touched, task.ID))
	evicted, modified := s.enforceBoundsLocked(now)
	out := task.clone()
	s.mu.Unlock()

	if s.store != nil {
		if persistErr := s.persistTaskStartSync(task, now); persistErr != nil {
			s.mu.Lock()
			task.NotSaved = true
			task.Targets[0].NotSaved = true
			out = task.clone()
			s.mu.Unlock()
		}
	}
	s.schedulePersistenceEffects(evicted, modified)
	return out, nil
}

// RunDivergenceAdopt runs an adopt write under an exclusive mark on device's
// notice queue. If fn succeeds, any matching config-changed notice written during
// fn is absorbed into one divergence-resolution task with account as actor so no
// duplicate config-push task is created; if fn errors, only this mark is removed
// and any already-written notice falls back to a hub config-push task.
func (s *ManagedServer) RunDivergenceAdopt(
	device, account, _ string,
	fn func() (adoptedVersion string, err error),
) (string, error) {
	if fn == nil {
		return "", errors.New("adopt function cannot be nil")
	}
	if s == nil {
		_, err := fn()
		return "", err
	}
	if s.tasks == nil {
		_, err := fn()
		return "", err
	}
	if device == "" {
		_, err := fn()
		return "", err
	}

	s.mu.Lock()
	s.nextWriterMarkID++
	markID := s.nextWriterMarkID
	s.writerMarks[device] = append(s.writerMarks[device], &managedWriterMark{
		id:      markID,
		account: account,
		surface: "divergence-adopt",
	})
	s.mu.Unlock()

	adoptedVersion, fnErr := fn()
	taskID := s.finishAdoptMark(device, markID, account, adoptedVersion, fnErr)
	return taskID, fnErr
}

// finishAdoptMark ends the mark of one adopt write and records its decision.
// Writes queued before the adopt reach the task model first, so none of them
// replaces the decision. A newer write found behind the mark is queued here and
// applied after the decision, which it does replace.
func (s *ManagedServer) finishAdoptMark(
	device string,
	markID uint64,
	account string,
	adoptedVersion string,
	fnErr error,
) string {
	s.pushDrainMu.Lock()
	defer s.pushDrainMu.Unlock()
	s.drainPushTaskQueueLocked()

	s.mu.Lock()
	writeAt, connected, createTask := s.finishWriterMarkLocked(device, markID, adoptedVersion, fnErr)
	if !createTask {
		s.mu.Unlock()
		return ""
	}
	if d := s.devices[device]; d != nil {
		d.lastWriteAt = writeAt
		d.connectedAtWrite = connected
	}
	s.mu.Unlock()

	task, err := s.tasks.StartDivergenceDecisionTask(DivergenceDecisionSpec{
		Device:        device,
		Actor:         account,
		Action:        DivergenceActionAdopt,
		DeviceVersion: adoptedVersion,
		HubVersion:    adoptedVersion,
		WantedVersion: adoptedVersion,
		Connected:     connected,
		WriteAt:       writeAt,
	})
	// refuse-by-default: guards RunDivergenceAdopt -- adopt already committed on disk; WARN logged and empty task ID returned
	if err != nil {
		managedLogger().Warn("failed to record divergence adopt task",
			"code", CodeDoctorManagedTaskWriteFailed,
			"device", device,
			"error", err,
		)
		return ""
	}
	return task.ID
}

// finishWriterMarkLocked removes markID for device and consumes or flushes any
// buffered push notice. Caller MUST hold s.pushDrainMu (after draining
// pushTaskQueue) and s.mu.
func (s *ManagedServer) finishWriterMarkLocked(
	device string,
	markID uint64,
	committedVersion string,
	fnErr error,
) (writeAt time.Time, connected, committed bool) {
	marks := s.writerMarks[device]
	for i, m := range marks {
		if m.id == markID {
			marks = slices.Delete(marks, i, i+1)
			break
		}
	}
	if len(marks) == 0 {
		delete(s.writerMarks, device)
	} else {
		s.writerMarks[device] = marks
	}

	if d := s.devices[device]; d != nil {
		connected = d.conn != nil
	}

	var pushEmit *pushTaskEvent
	notice := s.pendingNotices[device]
	if fnErr == nil && committedVersion != "" {
		committed = true
		writeAt = s.currentTime().UTC()
		if notice != nil {
			versionMatches := !notice.versionKnown || notice.version == committedVersion
			if versionMatches {
				delete(s.pendingNotices, device)
				writeAt = notice.writeAt
				connected = notice.connected
			} else if len(marks) == 0 {
				delete(s.pendingNotices, device)
				pushEmit = &pushTaskEvent{
					kind: pushEventWrite,
					write: PushWriteEvent{
						Device:       device,
						Version:      notice.version,
						VersionKnown: notice.versionKnown,
						Writer:       "",
						Connected:    notice.connected,
						WriteAt:      notice.writeAt,
					},
				}
			}
		}
	} else if notice != nil && len(marks) == 0 {
		delete(s.pendingNotices, device)
		pushEmit = &pushTaskEvent{
			kind: pushEventWrite,
			write: PushWriteEvent{
				Device:       device,
				Version:      notice.version,
				VersionKnown: notice.versionKnown,
				Writer:       "",
				Connected:    notice.connected,
				WriteAt:      notice.writeAt,
			},
		}
	}
	if pushEmit != nil {
		s.enqueuePushTaskEventLocked(pushEmit)
	}
	return writeAt, connected, committed
}

// RecordDivergenceRevertTask records one divergence-resolution task for a
// revert decision with account as actor, wanting hubVersion. Writes queued
// before the decision reach the task model first: one applied afterwards would
// read as newer and show the operator a canceled decision that the device took.
func (s *ManagedServer) RecordDivergenceRevertTask(device, account, deviceVersion, hubVersion string) string {
	if s == nil {
		return ""
	}
	if s.tasks == nil {
		return ""
	}
	if device == "" {
		return ""
	}
	s.pushDrainMu.Lock()
	defer s.pushDrainMu.Unlock()
	s.drainPushTaskQueueLocked()

	now := s.currentTime().UTC()
	s.mu.Lock()
	var connected bool
	if d := s.devices[device]; d != nil {
		connected = d.conn != nil
		d.lastWriteAt = now
		d.connectedAtWrite = connected
	}
	s.mu.Unlock()

	task, err := s.tasks.StartDivergenceDecisionTask(DivergenceDecisionSpec{
		Device:        device,
		Actor:         account,
		Action:        DivergenceActionRevert,
		DeviceVersion: deviceVersion,
		HubVersion:    hubVersion,
		WantedVersion: hubVersion,
		Connected:     connected,
		WriteAt:       now,
	})
	// refuse-by-default: guards ManagedRecordDivergenceRevertTask -- revert already committed on disk; WARN logged and empty task ID returned
	if err != nil {
		managedLogger().Warn("failed to record divergence revert task",
			"code", CodeDoctorManagedTaskWriteFailed,
			"device", device,
			"error", err,
		)
		return ""
	}
	return task.ID
}

// ManagedRunDivergenceAdopt delegates to the active ManagedServer when serving,
// or executes fn directly when no hub server is active.
func ManagedRunDivergenceAdopt(
	device, account, surface string,
	fn func() (adoptedVersion string, err error),
) (string, error) {
	managedRegistryReaders.RLock()
	s := managedDoctorSource.Load()
	managedRegistryReaders.RUnlock()
	if s == nil {
		_, err := fn()
		return "", err
	}
	return s.RunDivergenceAdopt(device, account, surface, fn)
}

// ManagedRecordDivergenceRevertTask records a revert task on the active
// ManagedServer when serving.
func ManagedRecordDivergenceRevertTask(device, account, deviceVersion, hubVersion string) string {
	managedRegistryReaders.RLock()
	s := managedDoctorSource.Load()
	managedRegistryReaders.RUnlock()
	if s == nil {
		return ""
	}
	return s.RecordDivergenceRevertTask(device, account, deviceVersion, hubVersion)
}

// ManagedDrainPushTaskQueue drains any queued push-task events on the active
// ManagedServer so pending writes reach the task store before retry planning.
func ManagedDrainPushTaskQueue() {
	managedRegistryReaders.RLock()
	s := managedDoctorSource.Load()
	managedRegistryReaders.RUnlock()
	if s == nil {
		return
	}
	s.pushDrainMu.Lock()
	defer s.pushDrainMu.Unlock()
	s.drainPushTaskQueueLocked()
}

// ManagedSuppressAdoptPush runs fn while suppressing duplicate config-push
// task creation for device on the running hub (used when retrying an existing
// divergence-adopt task that already owns the push).
func ManagedSuppressAdoptPush(device, account string, fn func() (string, error)) error {
	if fn == nil {
		return nil
	}
	managedRegistryReaders.RLock()
	s := managedDoctorSource.Load()
	managedRegistryReaders.RUnlock()
	if s == nil {
		_, err := fn()
		return err
	}
	if s.tasks == nil {
		_, err := fn()
		return err
	}
	if device == "" {
		_, err := fn()
		return err
	}
	s.mu.Lock()
	s.nextWriterMarkID++
	markID := s.nextWriterMarkID
	s.writerMarks[device] = append(s.writerMarks[device], &managedWriterMark{
		id:      markID,
		account: account,
		surface: "divergence-adopt-retry",
	})
	s.mu.Unlock()

	ver, fnErr := fn()

	s.pushDrainMu.Lock()
	defer s.pushDrainMu.Unlock()
	s.drainPushTaskQueueLocked()

	s.mu.Lock()
	s.finishWriterMarkLocked(device, markID, ver, fnErr)
	s.mu.Unlock()
	return fnErr
}
