// Design: docs/architecture/fleet-config.md -- waiting config-push targets, timeouts, and silent connects
// Related: managed_tasks_push.go -- open/join push rules and version answer evaluation
// Related: managed_tasks.go -- task model states and waiting-push bounds

package hub

import (
	"cmp"
	"slices"
	"time"
)

func (s *ManagedTaskStore) placeWaitingPushTargetLocked(
	ev PushWriteEvent,
	now time.Time,
	touched *[]string,
) *FleetTask {
	reason := reasonWaitingForDevice
	if ev.NoVersionKind == NoVersionAwaitingRollout {
		reason = "Waiting for a rollout"
	} else if ev.Reason != "" {
		reason = ev.Reason
	}

	var newestAny *FleetTask
	var newestRecent *FleetTask
	waitingCount := 0
	for _, task := range slices.Backward(s.order) {
		if !task.IsPush {
			continue
		}
		if !task.isWaitingClass() {
			continue
		}
		waitingCount++
		if newestAny == nil {
			newestAny = task
		}
		if newestRecent == nil && now.Sub(task.StartedAt) < FleetPushTaskOpenWindow {
			newestRecent = task
		}
	}

	targetTask := newestRecent
	if targetTask == nil && waitingCount >= FleetTaskPushWaitingMax {
		targetTask = newestAny
	}

	if targetTask != nil {
		if idx, ok := targetTask.lookupTargetIndex(ev.Device); ok {
			t := targetTask.Targets[idx]
			t.WantedVersion = ev.Version
			t.Writer = ev.Writer
			t.State = TaskTargetWaiting
			t.AckVersion = ""
			t.Reason = reason
			t.NoVersionKind = ev.NoVersionKind
			t.NoticeSentAt = time.Time{}
			t.ConnectedWaitSince = time.Time{}
			t.ConnectionsWithoutAnswer = 0
			wasEnded := targetTask.State.IsEnded()
			t.WaitingSince = now
			t.WriteAt = now
			t.UpdatedAt = now
			t.EndedAt = time.Time{}
			targetTask.UpdatedAt = now
			targetTask.recomputeStateAndCounts()
			s.notifyTaskUpdateLocked(targetTask, []string{ev.Device}, wasEnded, now)
			*touched = appendUnique(*touched, targetTask.ID)
			return targetTask
		}
		t := &FleetTaskTarget{
			Device:        ev.Device,
			DeviceHash:    targetKeyHash(ev.Device),
			Writer:        ev.Writer,
			State:         TaskTargetWaiting,
			WantedVersion: ev.Version,
			Reason:        reason,
			NoVersionKind: ev.NoVersionKind,
			StartedAt:     now,
			UpdatedAt:     now,
			WaitingSince:  now,
			WriteAt:       now,
		}
		targetTask.Targets = append(targetTask.Targets, t)
		targetTask.UpdatedAt = now
		targetTask.rebuildIndexes()
		*touched = appendUnique(*touched, targetTask.ID)
		return targetTask
	}

	task := s.newPushTaskLocked([]FleetTaskTargetInput{{
		Device:        ev.Device,
		Writer:        ev.Writer,
		State:         TaskTargetWaiting,
		WantedVersion: ev.Version,
		Reason:        reason,
		NoVersionKind: ev.NoVersionKind,
	}}, now)
	task.Targets[0].WriteAt = now
	s.insertTaskLocked(task)
	*touched = appendUnique(*touched, task.ID)
	return task
}

func (s *ManagedTaskStore) closeOtherWaitingOrOpenTargetsLocked(
	device, keepTaskID string,
	connected bool,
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
		closeIt := false
		switch {
		case t.State.IsWaiting():
			closeIt = true
		case !connected && task.IsPush && t.State.IsActive():
			closeIt = true
		case connected && t.State.IsActive():
			closeIt = true
		}
		if !closeIt {
			continue
		}
		wasEnded := task.State.IsEnded()
		t.State = TaskTargetReplaced
		t.Reason = reasonReplacedByNewer
		t.ReplacedByTask = keepTaskID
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

// ApplyPushConnect updates Waiting push targets when a device connects so the
// 120-second answer clock starts from connect time.
func (s *ManagedTaskStore) ApplyPushConnect(device string, at time.Time) {
	if device == "" {
		return
	}
	if at.IsZero() {
		at = s.currentTime().UTC()
	}
	s.mu.Lock()
	var touched []string
	for _, task := range s.order {
		if !isVersionTrackedTask(task) {
			continue
		}
		idx, ok := task.lookupTargetIndex(device)
		if !ok {
			continue
		}
		t := task.Targets[idx]
		if t.State != TaskTargetWaiting {
			continue
		}
		if t.NoVersionKind == NoVersionAwaitingRollout {
			continue
		}
		t.Reason = "The device has connected and has not answered yet"
		t.ConnectedWaitSince = at
		t.UpdatedAt = at
		task.UpdatedAt = at
		touched = appendUnique(touched, task.ID)
	}
	s.schedulePushDirtyLocked(touched)
	s.mu.Unlock()
}

// ApplyPushDisconnect transitions interrupted connected push targets to Waiting and increments
// the consecutive silent-connection counter, failing the target at 5 connections without answer.
func (s *ManagedTaskStore) ApplyPushDisconnect(device string, at time.Time, serverStopping bool) {
	if device == "" {
		return
	}
	if serverStopping {
		return
	}
	if at.IsZero() {
		at = s.currentTime().UTC()
	}
	s.mu.Lock()
	var touched []string
	var stageList []stagedTargetUpdate

	for _, task := range s.order {
		if !isVersionTrackedTask(task) {
			continue
		}
		idx, ok := task.lookupTargetIndex(device)
		if !ok {
			continue
		}
		t := task.Targets[idx]
		switch t.State {
		case TaskTargetPending:
			s.applyOrStagePushLocked(task, t, FleetTaskTargetUpdate{
				State:      TaskTargetWaiting,
				Reason:     reasonWaitingForDevice,
				ForWriteAt: t.WriteAt,
			}, at, false, &touched, &stageList)

		case TaskTargetRunning:
			count := t.ConnectionsWithoutAnswer + 1
			zero := time.Time{}
			if count >= FleetPushMaxSilentConns {
				s.applyOrStagePushLocked(task, t, FleetTaskTargetUpdate{
					State:                    TaskTargetFailed,
					Reason:                   "the device connected 5 times and left without an answer",
					ConnectionsWithoutAnswer: &count,
					ConnectedWaitSince:       &zero,
					ForWriteAt:               t.WriteAt,
				}, at, true, &touched, &stageList)
			} else {
				s.applyOrStagePushLocked(task, t, FleetTaskTargetUpdate{
					State:                    TaskTargetWaiting,
					Reason:                   reasonWaitingForDevice,
					ConnectionsWithoutAnswer: &count,
					ConnectedWaitSince:       &zero,
					ForWriteAt:               t.WriteAt,
				}, at, false, &touched, &stageList)
			}

		case TaskTargetWaiting:
			if t.NoVersionKind == NoVersionAwaitingRollout {
				continue
			}
			if t.ConnectedWaitSince.IsZero() {
				continue
			}
			count := t.ConnectionsWithoutAnswer + 1
			zero := time.Time{}
			if count >= FleetPushMaxSilentConns {
				s.applyOrStagePushLocked(task, t, FleetTaskTargetUpdate{
					State:                    TaskTargetFailed,
					Reason:                   "the device connected 5 times and left without an answer",
					ConnectionsWithoutAnswer: &count,
					ConnectedWaitSince:       &zero,
					ForWriteAt:               t.WriteAt,
				}, at, true, &touched, &stageList)
			} else {
				s.applyOrStagePushLocked(task, t, FleetTaskTargetUpdate{
					State:                    TaskTargetWaiting,
					Reason:                   reasonWaitingForDevice,
					ConnectionsWithoutAnswer: &count,
					ConnectedWaitSince:       &zero,
					ForWriteAt:               t.WriteAt,
				}, at, false, &touched, &stageList)
			}

		case TaskTargetSucceeded, TaskTargetFailed, TaskTargetUnknown,
			TaskTargetReplaced, TaskTargetSkipped, TaskTargetCanceled:
		}
	}

	s.enqueueStagedAndDirtyLocked(touched, stageList)
	evicted, modified := s.enforceBoundsLocked(at)
	s.mu.Unlock()
	s.schedulePersistenceEffects(evicted, modified)
}

// ApplyPushReloadRemoved closes active or waiting targets whose devices are no longer declared.
func (s *ManagedTaskStore) ApplyPushReloadRemoved(declared map[string]bool, now time.Time) {
	if now.IsZero() {
		now = s.currentTime().UTC()
	}
	s.mu.Lock()
	var touched []string
	var stageList []stagedTargetUpdate

	for _, task := range s.order {
		if !isVersionTrackedTask(task) {
			continue
		}
		for _, t := range task.Targets {
			if !t.State.IsActive() && !t.State.IsWaiting() {
				continue
			}
			if declared[t.Device] {
				continue
			}
			s.applyOrStagePushLocked(task, t, FleetTaskTargetUpdate{
				State:      TaskTargetSkipped,
				Reason:     "removed from this hub",
				ForWriteAt: t.WriteAt,
			}, now, true, &touched, &stageList)
		}
	}

	s.enqueueStagedAndDirtyLocked(touched, stageList)
	evicted, modified := s.enforceBoundsLocked(now)
	s.mu.Unlock()
	s.schedulePersistenceEffects(evicted, modified)
}

// TickPushTasks closes open push tasks past 300s (keeping at most 4 closed active push tasks)
// and expires Running or connected Waiting targets that received no answer within 120s.
func (s *ManagedTaskStore) TickPushTasks(now time.Time) {
	if now.IsZero() {
		now = s.currentTime().UTC()
	}
	s.mu.Lock()
	var touched []string
	var stageList []stagedTargetUpdate

	// 1. Close open active push tasks past 300s oldest first, only while < 4 closed active push tasks exist.
	closedActive := s.countClosedActivePushLocked()
	if closedActive < FleetTaskPushClosedMax {
		var closeCandidates []*FleetTask
		for _, task := range s.order {
			if !task.IsPush {
				continue
			}
			if task.ClosedToNew {
				continue
			}
			if !task.State.IsActive() {
				continue
			}
			if now.Sub(task.StartedAt) >= FleetPushTaskOpenWindow {
				closeCandidates = append(closeCandidates, task)
			}
		}
		slices.SortFunc(closeCandidates, func(a, b *FleetTask) int {
			return cmp.Compare(a.StartedAt.UnixNano(), b.StartedAt.UnixNano())
		})
		for _, task := range closeCandidates {
			if closedActive >= FleetTaskPushClosedMax {
				break
			}
			task.ClosedToNew = true
			task.UpdatedAt = now
			closedActive++
			touched = appendUnique(touched, task.ID)
		}
	}

	// 2. Time out Running targets (>=120s from NoticeSentAt) and connected Waiting targets (>=120s from ConnectedWaitSince).
	for _, task := range s.order {
		if !isVersionTrackedTask(task) {
			continue
		}
		for _, t := range task.Targets {
			timedOut := false
			if t.State == TaskTargetRunning && !t.NoticeSentAt.IsZero() && now.Sub(t.NoticeSentAt) >= FleetPushAnswerTimeout {
				timedOut = true
			} else if t.State == TaskTargetWaiting && t.NoVersionKind != NoVersionAwaitingRollout && !t.ConnectedWaitSince.IsZero() && now.Sub(t.ConnectedWaitSince) >= FleetPushAnswerTimeout {
				timedOut = true
			}
			if !timedOut {
				continue
			}
			reason := t.Reason
			if reason == "" || reason == "The device has connected and has not answered yet" ||
				reason == reasonWaitingForDevice {
				reason = "no answer from the device"
			}
			s.applyOrStagePushLocked(task, t, FleetTaskTargetUpdate{
				State:      TaskTargetFailed,
				Reason:     reason,
				ForWriteAt: t.WriteAt,
			}, now, true, &touched, &stageList)
		}
	}

	s.enqueueStagedAndDirtyLocked(touched, stageList)
	evicted, modified := s.enforceBoundsLocked(now)
	s.mu.Unlock()
	s.schedulePersistenceEffects(evicted, modified)
}
