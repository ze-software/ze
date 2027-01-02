// Design: docs/architecture/fleet-config.md -- hub fleet task model, states, bounds, cancel and retry
// Related: managed_tasks_store.go -- durable storage under meta/fleet/task/ and sequential numbering
// Related: managed_doctor.go -- task store write and corruption diagnostics for doctor

package hub

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Fleet task model capacity and truncation bounds defined by spec-fleet-ui-9.
const (
	FleetTasksMax                       = 512
	FleetTaskOperatorActiveMax          = 24
	FleetTaskPushActiveMax              = 8
	FleetTaskPushOpenMax                = 4
	FleetTaskPushClosedMax              = 4
	FleetTaskPushWaitingMax             = 32
	FleetTaskOperatorWaitingMax         = 64
	FleetTaskFinishedMin                = 1
	FleetTaskFinishedMax                = 384
	FleetTaskFinishedDefault            = 200
	FleetTaskTargetsMax                 = 4096
	FleetTaskToolDevicesMax             = 200
	FleetTaskOperatorActiveTargetsMax   = 32768
	FleetTaskPushActiveTargetsMax       = 32768
	FleetTaskPushWaitingTargetsMax      = 8192
	FleetTaskArchivedTargetsMax         = 65536
	FleetTaskAnswerBytesMax             = 16384
	FleetTaskAnswersTotalBytesMax       = 4 << 20
	FleetTaskAnswerExcessBytesMax       = 1024
	FleetTaskPushWaitingAnswersBytesMax = 16 << 20
	FleetTaskArchivedAnswersBytesMax    = 64 << 20
	FleetTaskNumberBlockSize            = 256
	FleetTaskNumberRefillThreshold      = 64
	FleetTaskResultBatchWindow          = 250 * time.Millisecond
	FleetTaskTextJSONMax                = 255
	FleetTaskToolIDMax                  = 64
	FleetTaskLabelLineJSONMax           = 1024
	FleetTaskReasonJSONMax              = 1024
	FleetTaskTargetsPageSize            = 64
	FleetTaskStoreFormatVersion         = 1
	FleetTaskLockKey                    = "meta/fleet/task"
	fleetTaskAnswerTruncatedSuffix      = " [truncated]"
)

// Built-in fleet task kind identifiers.
const (
	TaskKindConfigPush           = "config-push"
	TaskKindRolloutBatch         = "rollout-batch"
	TaskKindDiagnosticRun        = "diagnostic-run"
	TaskKindDivergenceResolution = "divergence-resolution"
	TaskKindRelayedCommand       = "relayed-command"
	TaskKindSoftwareUpdate       = "software-update"
)

// Sentinel errors returned by task model operations.
var (
	ErrTaskNotFound      = errors.New("fleet task not found")
	ErrTaskBoundsRefused = errors.New("fleet task bound reached")
	ErrTaskCancelRefused = errors.New("fleet task cannot be canceled")
	ErrTaskRetryRefused  = errors.New("fleet task cannot be retried")
)

// FleetTaskTargetState describes one target device's state within a task.
type FleetTaskTargetState string

const (
	TaskTargetPending   FleetTaskTargetState = "pending"
	TaskTargetRunning   FleetTaskTargetState = "running"
	TaskTargetWaiting   FleetTaskTargetState = "waiting"
	TaskTargetSucceeded FleetTaskTargetState = "succeeded"
	TaskTargetFailed    FleetTaskTargetState = "failed"
	TaskTargetUnknown   FleetTaskTargetState = "unknown"
	TaskTargetReplaced  FleetTaskTargetState = "replaced"
	TaskTargetSkipped   FleetTaskTargetState = "skipped"
	TaskTargetCanceled  FleetTaskTargetState = "canceled"
)

// IsActive reports whether the target is still Pending or Running.
func (s FleetTaskTargetState) IsActive() bool {
	return s == TaskTargetPending || s == TaskTargetRunning
}

// IsWaiting reports whether the target is waiting for a device connect or rollout.
func (s FleetTaskTargetState) IsWaiting() bool {
	return s == TaskTargetWaiting
}

// IsRetryable reports whether Retry may act on a target in this state.
func (s FleetTaskTargetState) IsRetryable() bool {
	return s == TaskTargetFailed || s == TaskTargetUnknown
}

// FleetTaskState describes the aggregate state of a fleet task.
type FleetTaskState string

const (
	TaskStatePending      FleetTaskState = "pending"
	TaskStateRunning      FleetTaskState = "running"
	TaskStateWaiting      FleetTaskState = "waiting"
	TaskStateSucceeded    FleetTaskState = "succeeded"
	TaskStateFailed       FleetTaskState = "failed"
	TaskStateCanceled     FleetTaskState = "canceled"
	TaskStatePartlyFailed FleetTaskState = "partly-failed"
)

// IsActive reports whether the task is Pending or Running.
func (s FleetTaskState) IsActive() bool {
	return s == TaskStatePending || s == TaskStateRunning
}

// IsEnded reports whether the task has reached a terminal outcome.
func (s FleetTaskState) IsEnded() bool {
	switch s {
	case TaskStateSucceeded, TaskStateFailed, TaskStateCanceled, TaskStatePartlyFailed:
		return true
	case TaskStatePending, TaskStateRunning, TaskStateWaiting:
		return false
	default:
		return false
	}
}

// ManagedTaskChange describes one task lifecycle change emitted while holding s.mu.
type ManagedTaskChange struct {
	Kind      ManagedChangeKind
	TaskID    string
	Devices   []string
	At        time.Time
	EndedTask *FleetTask
}

// FleetTaskAnswerVisibility declares who may read per-device answers of a task kind.
type FleetTaskAnswerVisibility uint8

const (
	TaskAnswerVisibilityUnspecified FleetTaskAnswerVisibility = iota
	TaskAnswerVisibilityDeviceReader
	TaskAnswerVisibilityRelayRead
)

// FleetTaskKindSpec defines the behavior and visibility policy of a registered task kind.
type FleetTaskKindSpec struct {
	Kind             string
	Label            string
	IsPush           bool
	CanCancel        bool
	CanRetry         bool
	MaxDevices       int
	RetryMaxDevices  int // Zero means a retry has the bound of a start.
	AnswerVisibility FleetTaskAnswerVisibility
}

// startDevicesMax answers how many devices one new task of this kind accepts.
func (k *FleetTaskKindSpec) startDevicesMax() int {
	if k.MaxDevices > 0 {
		return k.MaxDevices
	}
	return FleetTaskTargetsMax
}

// retryDevicesMax answers how many devices one retry of this kind accepts.
func (k *FleetTaskKindSpec) retryDevicesMax() int {
	if k.RetryMaxDevices > 0 {
		return k.RetryMaxDevices
	}
	return k.startDevicesMax()
}

// FleetTaskTargetInput describes one device target when starting a task.
type FleetTaskTargetInput struct {
	Device        string
	Writer        string
	State         FleetTaskTargetState
	WantedVersion string
	Reason        string
	NoVersionKind string
	NoticeSentAt  time.Time
}

// FleetTaskStartSpec describes a new task to create in ManagedTaskStore.
type FleetTaskStartSpec struct {
	Kind                    string
	Actor                   string
	Node                    string
	Summary                 string
	Reason                  string
	ToolID                  string
	LabelLine               string
	LabelMasked             bool
	LabelTruncated          bool
	RetryOf                 string
	DivergenceAction        string
	DivergenceDeviceVersion string
	DivergenceHubVersion    string
	ClosedToNew             bool
	Targets                 []FleetTaskTargetInput
}

// FleetTaskTarget records one device's progress, result, and bounded answer inside a task.
type FleetTaskTarget struct {
	Device                   string               `json:"device"`
	DeviceHash               string               `json:"device-hash,omitempty"`
	Writer                   string               `json:"writer,omitempty"`
	WriterHash               string               `json:"writer-hash,omitempty"`
	State                    FleetTaskTargetState `json:"state"`
	WantedVersion            string               `json:"wanted-version,omitempty"`
	AckVersion               string               `json:"ack-version,omitempty"`
	Reason                   string               `json:"reason,omitempty"`
	NoVersionKind            string               `json:"no-version-kind,omitempty"`
	ReplacedByTask           string               `json:"replaced-by-task,omitempty"`
	Answer                   string               `json:"-"`
	AnswerTruncated          bool                 `json:"answer-truncated,omitempty"`
	AnswerDropped            bool                 `json:"answer-dropped,omitempty"`
	NotSaved                 bool                 `json:"not-saved,omitempty"`
	ConnectionsWithoutAnswer int                  `json:"connections-without-answer,omitempty"`
	StartedAt                time.Time            `json:"started-at,omitzero"`
	UpdatedAt                time.Time            `json:"updated-at,omitzero"`
	EndedAt                  time.Time            `json:"ended-at,omitzero"`
	WaitingSince             time.Time            `json:"waiting-since,omitzero"`
	WriteAt                  time.Time            `json:"write-at,omitzero"`
	ConnectedWaitSince       time.Time            `json:"connected-wait-since,omitzero"`
	NoticeSentAt             time.Time            `json:"notice-sent-at,omitzero"`
}

func (t *FleetTaskTarget) clone() *FleetTaskTarget {
	if t == nil {
		return nil
	}
	cp := *t
	return &cp
}

// FleetTaskTargetUpdate describes a state/result update applied to one device target.
type FleetTaskTargetUpdate struct {
	State                    FleetTaskTargetState
	AckVersion               string
	Reason                   string
	NoVersionKind            string
	ReplacedByTask           string
	Answer                   string
	HasAnswer                bool
	NoticeSentAt             time.Time
	WriteAt                  time.Time
	ForWriteAt               time.Time
	ConnectedWaitSince       *time.Time
	ConnectionsWithoutAnswer *int
}

// DroppedTargetCounts tracks ended targets evicted from waiting push tasks past FleetTaskPushWaitingTargetsMax.
type DroppedTargetCounts struct {
	Succeeded int `json:"succeeded,omitempty"`
	Failed    int `json:"failed,omitempty"`
	Unknown   int `json:"unknown,omitempty"`
	Replaced  int `json:"replaced,omitempty"`
	Skipped   int `json:"skipped,omitempty"`
	Canceled  int `json:"canceled,omitempty"`
}

// Total returns the total number of dropped target records across all terminal states.
func (d DroppedTargetCounts) Total() int {
	return d.Succeeded + d.Failed + d.Unknown + d.Replaced + d.Skipped + d.Canceled
}

func (d *DroppedTargetCounts) add(state FleetTaskTargetState) {
	switch state {
	case TaskTargetPending, TaskTargetRunning, TaskTargetWaiting:
		// Active and waiting target states are not part of DroppedCounts.
	case TaskTargetSucceeded:
		d.Succeeded++
	case TaskTargetFailed:
		d.Failed++
	case TaskTargetUnknown:
		d.Unknown++
	case TaskTargetReplaced:
		d.Replaced++
	case TaskTargetSkipped:
		d.Skipped++
	case TaskTargetCanceled:
		d.Canceled++
	}
}

// FleetTaskTargetCounts summarizes target counts across all target states.
type FleetTaskTargetCounts struct {
	Total     int
	Pending   int
	Running   int
	Waiting   int
	Succeeded int
	Failed    int
	Unknown   int
	Replaced  int
	Skipped   int
	Canceled  int
	Finished  int
}

// FleetTask is the in-memory and snapshot representation of one managed fleet task.
type FleetTask struct {
	ID                      string                `json:"id"`
	Kind                    string                `json:"kind"`
	Actor                   string                `json:"actor"`
	Node                    string                `json:"node,omitempty"`
	Summary                 string                `json:"summary,omitempty"`
	Reason                  string                `json:"reason,omitempty"`
	ToolID                  string                `json:"tool-id,omitempty"`
	LabelLine               string                `json:"label-line,omitempty"`
	LabelMasked             bool                  `json:"label-masked,omitempty"`
	LabelTruncated          bool                  `json:"label-truncated,omitempty"`
	RetryOf                 string                `json:"retry-of,omitempty"`
	DivergenceAction        string                `json:"divergence-action,omitempty"`
	DivergenceDeviceVersion string                `json:"divergence-device-version,omitempty"`
	DivergenceHubVersion    string                `json:"divergence-hub-version,omitempty"`
	State                   FleetTaskState        `json:"state"`
	IsPush                  bool                  `json:"is-push,omitempty"`
	ClosedToNew             bool                  `json:"closed-to-new,omitempty"`
	InterruptedOnRestart    bool                  `json:"interrupted-on-restart,omitempty"`
	CanceledByOperator      bool                  `json:"canceled-by-operator,omitempty"` // The whole task, not some of its devices.
	NotSaved                bool                  `json:"not-saved,omitempty"`
	CreatedSeq              uint64                `json:"created-seq"`
	StartedAt               time.Time             `json:"started-at"`
	UpdatedAt               time.Time             `json:"updated-at"`
	WaitingSince            time.Time             `json:"waiting-since,omitzero"`
	EndedAt                 time.Time             `json:"ended-at,omitzero"`
	DroppedCounts           DroppedTargetCounts   `json:"dropped-counts,omitzero"`
	Targets                 []*FleetTaskTarget    `json:"-"`
	targetIndex             map[string]int        `json:"-"`
	hashIndex               map[string]int        `json:"-"`
	Counts                  FleetTaskTargetCounts `json:"-"`
	AnswerBytes             int                   `json:"-"`
}

func (t *FleetTask) clone() FleetTask {
	cp := *t
	cp.Targets = make([]*FleetTaskTarget, len(t.Targets))
	cp.targetIndex = nil
	cp.hashIndex = nil
	for i, target := range t.Targets {
		cp.Targets[i] = target.clone()
	}
	return cp
}

func (t *FleetTask) rebuildIndexes() {
	t.targetIndex = make(map[string]int, len(t.Targets))
	t.hashIndex = make(map[string]int, len(t.Targets))
	answerTotal := 0
	for i, target := range t.Targets {
		t.targetIndex[target.Device] = i
		h := targetKeyHash(target.Device)
		if target.DeviceHash != "" {
			h = target.DeviceHash
		}
		target.DeviceHash = h
		t.hashIndex[h] = i
		answerTotal += len(target.Answer)
	}
	t.AnswerBytes = answerTotal
	t.recomputeStateAndCounts()
}

func (t *FleetTask) lookupTargetIndex(device string) (int, bool) {
	if t.targetIndex != nil {
		if idx, ok := t.targetIndex[device]; ok {
			return idx, true
		}
		h := targetKeyHash(device)
		if idx, ok := t.hashIndex[h]; ok {
			return idx, true
		}
		return -1, false
	}
	h := targetKeyHash(device)
	for i, target := range t.Targets {
		if target.Device == device {
			return i, true
		}
		if target.DeviceHash == h {
			return i, true
		}
	}
	return -1, false
}

func (t *FleetTask) isWaitingClass() bool {
	if t.State.IsActive() {
		return false
	}
	return t.Counts.Waiting > 0
}

func (t *FleetTask) isFinishedClass() bool {
	if t.State.IsActive() {
		return false
	}
	return t.Counts.Waiting == 0
}

func (t *FleetTask) recomputeStateAndCounts() {
	var counts FleetTaskTargetCounts
	var skippedOrReplacedReason string
	for _, target := range t.Targets {
		switch target.State {
		case TaskTargetPending:
			counts.Pending++
		case TaskTargetRunning:
			counts.Running++
		case TaskTargetWaiting:
			counts.Waiting++
		case TaskTargetSucceeded:
			counts.Succeeded++
		case TaskTargetFailed:
			counts.Failed++
		case TaskTargetUnknown:
			counts.Unknown++
		case TaskTargetReplaced:
			counts.Replaced++
			if skippedOrReplacedReason == "" && target.Reason != "" {
				skippedOrReplacedReason = target.Reason
			}
		case TaskTargetSkipped:
			counts.Skipped++
			if skippedOrReplacedReason == "" && target.Reason != "" {
				skippedOrReplacedReason = target.Reason
			}
		case TaskTargetCanceled:
			counts.Canceled++
			if skippedOrReplacedReason == "" && target.Reason != "" {
				skippedOrReplacedReason = target.Reason
			}
		}
	}
	counts.Succeeded += t.DroppedCounts.Succeeded
	counts.Failed += t.DroppedCounts.Failed
	counts.Unknown += t.DroppedCounts.Unknown
	counts.Replaced += t.DroppedCounts.Replaced
	counts.Skipped += t.DroppedCounts.Skipped
	counts.Canceled += t.DroppedCounts.Canceled

	counts.Total = counts.Pending + counts.Running + counts.Waiting +
		counts.Succeeded + counts.Failed + counts.Unknown +
		counts.Replaced + counts.Skipped + counts.Canceled
	counts.Finished = counts.Succeeded + counts.Failed + counts.Unknown +
		counts.Replaced + counts.Skipped + counts.Canceled
	t.Counts = counts

	state, reason := DeriveTaskState(t.InterruptedOnRestart, t.CanceledByOperator, counts, skippedOrReplacedReason)
	t.State = state
	if reason != "" {
		t.Reason = reason
	}
}

// DeriveTaskState computes the aggregate FleetTaskState and summary reason from
// target counts and hub-lifecycle flags.
func DeriveTaskState(
	interruptedOnRestart bool,
	canceledByOperator bool,
	counts FleetTaskTargetCounts,
	skippedOrReplacedReason string,
) (FleetTaskState, string) {
	if counts.Total == 0 {
		return TaskStateCanceled, ""
	}
	if counts.Pending == counts.Total {
		return TaskStatePending, ""
	}
	if counts.Pending > 0 {
		return TaskStateRunning, ""
	}
	if counts.Running > 0 {
		return TaskStateRunning, ""
	}
	if interruptedOnRestart {
		return TaskStateFailed, "hub restarted"
	}
	if canceledByOperator {
		if counts.Canceled > 0 {
			return TaskStateCanceled, "canceled"
		}
	}
	hasFailure := counts.Failed > 0 || counts.Unknown > 0
	if hasFailure {
		if counts.Succeeded > 0 {
			return TaskStatePartlyFailed, ""
		}
		return TaskStateFailed, ""
	}
	if counts.Waiting > 0 {
		return TaskStateWaiting, ""
	}
	if counts.Succeeded > 0 {
		return TaskStateSucceeded, ""
	}
	if skippedOrReplacedReason != "" {
		return TaskStateCanceled, skippedOrReplacedReason
	}
	return TaskStateCanceled, ""
}

// FleetTaskRetryLeftOut names a failed target skipped during retry due to permissions.
type FleetTaskRetryLeftOut struct {
	Device string `json:"device"`
	Reason string `json:"reason"`
}

// FleetTaskRetryRequest describes a retry request for an existing failed or partly failed task.
// RightCheck and Refuse run with the task store unlocked.
type FleetTaskRetryRequest struct {
	TaskID  string
	Actor   string
	Summary string
	// ReadableDevice reports whether the caller may see device; when non-nil,
	// unreadable targets are skipped before checking blocking retries so
	// CoveredBy never leaks another device's blocking task ID.
	ReadableDevice func(device string) bool
	// RightCheck says whether the retry may take one device, and why not.
	RightCheck func(device string) (bool, string)
	// Refuse is asked after each device. An error refuses the whole retry:
	// RetryTask returns it, asks about no other device and creates no task.
	Refuse func() error
}

// FleetTaskRetryResult describes the outcome of RetryTask.
type FleetTaskRetryResult struct {
	Task      FleetTask
	LeftOut   []FleetTaskRetryLeftOut
	CoveredBy []string
}

// FleetTaskListResult holds tasks returned by ListTasks plus archive truncation and degradation metadata.
type FleetTaskListResult struct {
	Tasks             []FleetTask
	Truncated         bool
	Degraded          bool
	DegradedReason    string
	UnreadableRecords int
}

// ManagedTaskHealth summarizes task store persistence and recovery health for ze doctor.
type ManagedTaskHealth struct {
	MaxFinished         int       `json:"max-finished"`
	Degraded            bool      `json:"degraded,omitempty"`
	Unreadable          bool      `json:"unreadable,omitempty"`
	UnreadableCount     uint64    `json:"unreadable-count,omitempty"`
	LastUnreadableAt    time.Time `json:"last-unreadable-at,omitzero"`
	LastUnreadableError string    `json:"last-unreadable-error,omitempty"`
	MarkInvalid         bool      `json:"mark-invalid,omitempty"`
	MarkError           string    `json:"mark-error,omitempty"`
	WriteFailed         bool      `json:"write-failed,omitempty"`
	WriteFailCount      uint64    `json:"write-fail-count,omitempty"`
	LastWriteFailAt     time.Time `json:"last-write-fail-at,omitzero"`
	LastWriteOKAt       time.Time `json:"last-write-ok-at,omitzero"`
	LastWriteError      string    `json:"last-write-error,omitempty"`
}

var defaultTaskKinds = []FleetTaskKindSpec{
	{
		Kind:             TaskKindConfigPush,
		Label:            "Configuration push",
		IsPush:           true,
		CanCancel:        false,
		CanRetry:         true,
		AnswerVisibility: TaskAnswerVisibilityDeviceReader,
	},
	{
		Kind:             TaskKindRolloutBatch,
		Label:            "Rollout batch",
		IsPush:           false,
		CanCancel:        true,
		CanRetry:         true,
		AnswerVisibility: TaskAnswerVisibilityDeviceReader,
	},
	{
		Kind:             TaskKindDiagnosticRun,
		Label:            "Diagnostic run",
		IsPush:           false,
		CanCancel:        true,
		CanRetry:         true,
		MaxDevices:       FleetTaskToolDevicesMax,
		AnswerVisibility: TaskAnswerVisibilityRelayRead,
	},
	{
		Kind:             TaskKindDivergenceResolution,
		Label:            "Divergence resolution",
		IsPush:           false,
		CanCancel:        false,
		CanRetry:         true,
		AnswerVisibility: TaskAnswerVisibilityDeviceReader,
	},
	{
		Kind:             TaskKindRelayedCommand,
		Label:            "Relayed command batch",
		IsPush:           false,
		CanCancel:        true,
		CanRetry:         true,
		RetryMaxDevices:  FleetTaskToolDevicesMax,
		AnswerVisibility: TaskAnswerVisibilityRelayRead,
	},
	{
		Kind:             TaskKindSoftwareUpdate,
		Label:            "Software update",
		IsPush:           false,
		CanCancel:        true,
		CanRetry:         true,
		AnswerVisibility: TaskAnswerVisibilityDeviceReader,
	},
}

// ValidateHubTasksMaxFinished validates the configured finished-task retention count (1..384).
func ValidateHubTasksMaxFinished(maxFinished int) error {
	if maxFinished >= FleetTaskFinishedMin && maxFinished <= FleetTaskFinishedMax {
		return nil
	}
	return opererr.New(
		"invalid bus hub tasks max-finished value "+formatIntString(maxFinished),
		"bus hub tasks max-finished must be between "+formatIntString(FleetTaskFinishedMin)+
			" and "+formatIntString(FleetTaskFinishedMax),
		"set bus hub tasks max-finished to a value from 1 to 384 (default 200)",
	)
}

// StartOperatorTask validates bounds, allocates an identifier, persists synchronously if backed
// by storage, and creates a new operator-started task.
func (s *ManagedTaskStore) StartOperatorTask(spec FleetTaskStartSpec) (FleetTask, error) {
	return s.startTask(spec, false)
}

// StartPushTask creates a hub-started configuration push task immediately in memory and queues
// durable storage asynchronously so callers never block waiting for storage.
func (s *ManagedTaskStore) StartPushTask(spec FleetTaskStartSpec) (FleetTask, error) {
	return s.startTask(spec, true)
}

func (s *ManagedTaskStore) startTask(spec FleetTaskStartSpec, asPush bool) (FleetTask, error) {
	kindSpec, ok := s.LookupKind(spec.Kind)
	if !ok {
		return FleetTask{}, errors.New("unknown fleet task kind: " + spec.Kind)
	}
	if asPush {
		if !kindSpec.IsPush {
			return FleetTask{}, errors.New("task kind is not a push task: " + spec.Kind)
		}
	}
	if !asPush {
		if kindSpec.IsPush {
			if spec.RetryOf == "" {
				return FleetTask{}, errors.New("push task kind requires StartPushTask unless retrying")
			}
		}
	}

	limit := kindSpec.startDevicesMax()
	if len(spec.Targets) == 0 {
		return FleetTask{}, errors.New("cannot start a fleet task with no targets")
	}
	if len(spec.Targets) > limit {
		return FleetTask{}, opererr.New(
			"fleet task targets "+formatIntString(len(spec.Targets))+" devices, above the "+formatIntString(limit)+" limit",
			"one "+kindSpec.Label+" task accepts at most "+formatIntString(limit)+" target devices",
			"split the operation into batches of at most "+formatIntString(limit)+" devices, or inspect active tasks with show fleet task",
		)
	}

	now := s.currentTime().UTC()
	task, err := s.buildTaskFromSpec(spec, kindSpec, now)
	if err != nil {
		return FleetTask{}, err
	}

	if !asPush {
		return s.commitOperatorStart(task, now)
	}
	return s.commitPushStart(task, now)
}

func (s *ManagedTaskStore) buildTaskFromSpec(spec FleetTaskStartSpec, kindSpec FleetTaskKindSpec, now time.Time) (*FleetTask, error) {
	isPush := kindSpec.IsPush && spec.RetryOf == ""
	task := &FleetTask{
		Kind:                    spec.Kind,
		Actor:                   spec.Actor,
		Node:                    spec.Node,
		Summary:                 spec.Summary,
		Reason:                  spec.Reason,
		ToolID:                  spec.ToolID,
		LabelLine:               spec.LabelLine,
		LabelMasked:             spec.LabelMasked,
		LabelTruncated:          spec.LabelTruncated,
		RetryOf:                 spec.RetryOf,
		DivergenceAction:        spec.DivergenceAction,
		DivergenceDeviceVersion: spec.DivergenceDeviceVersion,
		DivergenceHubVersion:    spec.DivergenceHubVersion,
		IsPush:                  isPush,
		ClosedToNew:             spec.ClosedToNew,
		StartedAt:               now,
		UpdatedAt:               now,
		Targets:                 make([]*FleetTaskTarget, 0, len(spec.Targets)),
	}
	seen := make(map[string]struct{}, len(spec.Targets))
	for _, in := range spec.Targets {
		if in.Device == "" {
			return nil, errors.New("fleet task target device name cannot be empty")
		}
		if _, dup := seen[in.Device]; dup {
			return nil, errors.New("duplicate target device in task: " + in.Device)
		}
		seen[in.Device] = struct{}{}
		st := in.State
		if st == "" {
			st = TaskTargetPending
		}
		target := &FleetTaskTarget{
			Device:        in.Device,
			DeviceHash:    targetKeyHash(in.Device),
			Writer:        in.Writer,
			State:         st,
			WantedVersion: in.WantedVersion,
			Reason:        in.Reason,
			NoVersionKind: in.NoVersionKind,
			StartedAt:     now,
			UpdatedAt:     now,
			NoticeSentAt:  in.NoticeSentAt,
		}
		if st == TaskTargetWaiting {
			target.WaitingSince = now
			if task.WaitingSince.IsZero() {
				task.WaitingSince = now
			}
		} else if !st.IsActive() {
			target.EndedAt = now
		}
		task.Targets = append(task.Targets, target)
	}
	task.rebuildIndexes()
	if !task.State.IsActive() && !task.isWaitingClass() {
		task.EndedAt = now
	}
	return task, nil
}

func (s *ManagedTaskStore) commitOperatorStart(task *FleetTask, now time.Time) (FleetTask, error) {
	if s.store != nil {
		if err := s.reserveIfNeededForSync(); err != nil {
			s.recordWriteFailure(now, err)
		}
	}

	s.mu.Lock()
	if err := s.checkStartBoundsLocked(task); err != nil {
		s.mu.Unlock()
		return FleetTask{}, err
	}
	id, seq := s.allocateIDLocked()
	task.ID = id
	task.CreatedSeq = seq
	s.mu.Unlock()

	if s.store != nil {
		if err := s.persistTaskStartSync(task, now); err != nil {
			return FleetTask{}, err
		}
	}

	s.mu.Lock()
	if err := s.checkStartBoundsLocked(task); err != nil {
		s.mu.Unlock()
		if s.store != nil {
			s.queueDeleteTasks([]*FleetTask{task})
		}
		return FleetTask{}, err
	}
	s.insertTaskLocked(task)
	evicted, modified := s.enforceBoundsLocked(now)
	out := task.clone()
	s.mu.Unlock()

	s.schedulePersistenceEffects(evicted, modified)
	return out, nil
}

func (s *ManagedTaskStore) commitPushStart(task *FleetTask, now time.Time) (FleetTask, error) {
	s.mu.Lock()
	if err := s.checkPushBoundsLocked(task); err != nil {
		s.mu.Unlock()
		return FleetTask{}, err
	}
	id, seq := s.allocateIDLocked()
	task.ID = id
	task.CreatedSeq = seq
	s.insertTaskLocked(task)
	evicted, modified := s.enforceBoundsLocked(now)
	out := task.clone()
	s.mu.Unlock()

	s.schedulePersistenceEffects(evicted, modified)
	s.queueDirtyTask(id, true)
	return out, nil
}

func (s *ManagedTaskStore) schedulePersistenceEffects(evicted []*FleetTask, modified []string) {
	if len(evicted) > 0 {
		s.queueDeleteTasks(evicted)
	}
	for _, modID := range modified {
		s.queueDirtyTask(modID, true)
	}
}

func (s *ManagedTaskStore) countActiveOperatorLocked() int {
	activeCount := 0
	for _, existing := range s.order {
		if existing.IsPush {
			continue
		}
		if !existing.State.IsActive() {
			continue
		}
		activeCount++
	}
	return activeCount
}

func (s *ManagedTaskStore) checkStartBoundsLocked(task *FleetTask) error {
	if !task.State.IsActive() {
		return nil
	}
	activeCount := s.countActiveOperatorLocked()
	activeTargets := 0
	for _, existing := range s.order {
		if existing.IsPush {
			continue
		}
		if !existing.State.IsActive() {
			continue
		}
		activeTargets += len(existing.Targets)
	}
	if activeCount >= FleetTaskOperatorActiveMax {
		return opererr.New(
			"active operator tasks reached bound "+formatIntString(FleetTaskOperatorActiveMax),
			"at most "+formatIntString(FleetTaskOperatorActiveMax)+" operator-started tasks can be active at once",
			"wait for an active task to finish or cancel one after checking show fleet task",
		)
	}
	if activeTargets+len(task.Targets) > FleetTaskOperatorActiveTargetsMax {
		return opererr.New(
			"active operator task target records reached bound "+formatIntString(FleetTaskOperatorActiveTargetsMax),
			"active operator tasks already hold "+formatIntString(activeTargets)+" target records (max "+formatIntString(FleetTaskOperatorActiveTargetsMax)+")",
			"wait for active tasks to finish or cancel unneeded ones in show fleet task",
		)
	}
	return nil
}

func (s *ManagedTaskStore) checkPushBoundsLocked(task *FleetTask) error {
	if !task.State.IsActive() {
		return nil
	}
	activePush := 0
	openPush := 0
	closedPush := 0
	activePushTargets := 0
	for _, existing := range s.order {
		if !existing.IsPush {
			continue
		}
		if !existing.State.IsActive() {
			continue
		}
		activePush++
		activePushTargets += len(existing.Targets)
		if existing.ClosedToNew {
			closedPush++
		} else {
			openPush++
		}
	}
	if activePush >= FleetTaskPushActiveMax {
		return errors.New("active hub push tasks reached bound " + formatIntString(FleetTaskPushActiveMax))
	}
	if task.ClosedToNew {
		if closedPush >= FleetTaskPushClosedMax {
			return errors.New("closed active hub push tasks reached bound " + formatIntString(FleetTaskPushClosedMax))
		}
	}
	if !task.ClosedToNew {
		if openPush >= FleetTaskPushOpenMax {
			return errors.New("open active hub push tasks reached bound " + formatIntString(FleetTaskPushOpenMax))
		}
	}
	if activePushTargets+len(task.Targets) > FleetTaskPushActiveTargetsMax {
		return errors.New("active hub push task targets reached bound " + formatIntString(FleetTaskPushActiveTargetsMax))
	}
	return nil
}

func (s *ManagedTaskStore) insertTaskLocked(task *FleetTask) {
	s.tasks[task.ID] = task
	s.order = append(s.order, task)
	if !s.taskChangesEnabled() {
		return
	}
	devs := taskDeviceNames(task)
	s.onChange(ManagedTaskChange{
		Kind:    ChangeTaskCreated,
		TaskID:  task.ID,
		Devices: devs,
		At:      s.currentTime().UTC(),
	})
	if task.State.IsEnded() {
		endedCopy := task.clone()
		s.onChange(ManagedTaskChange{
			Kind:      ChangeTaskEnded,
			TaskID:    task.ID,
			Devices:   devs,
			At:        task.EndedAt,
			EndedTask: &endedCopy,
		})
	}
}

func (s *ManagedTaskStore) taskChangesEnabled() bool {
	if s.onChange == nil {
		return false
	}
	if s.changesActive != nil {
		return s.changesActive()
	}
	return true
}

func (s *ManagedTaskStore) notifyTaskUpdateLocked(task *FleetTask, changedDevices []string, wasEnded bool, at time.Time) {
	if !s.taskChangesEnabled() {
		return
	}
	if len(changedDevices) > 0 {
		s.onChange(ManagedTaskChange{
			Kind:    ChangeTaskProgressed,
			TaskID:  task.ID,
			Devices: slices.Clone(changedDevices),
			At:      at,
		})
	}
	if !wasEnded {
		if task.State.IsEnded() {
			endedCopy := task.clone()
			endAt := task.EndedAt
			if endAt.IsZero() {
				endAt = at
			}
			s.onChange(ManagedTaskChange{
				Kind:      ChangeTaskEnded,
				TaskID:    task.ID,
				Devices:   taskDeviceNames(task),
				At:        endAt,
				EndedTask: &endedCopy,
			})
		}
	}
}

func taskDeviceNames(task *FleetTask) []string {
	devs := make([]string, len(task.Targets))
	for i, target := range task.Targets {
		devs[i] = target.Device
	}
	return devs
}

// GetTask returns a snapshot copy of one task by identifier, or ErrTaskNotFound.
func (s *ManagedTaskStore) GetTask(id string) (FleetTask, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	task := s.tasks[id]
	if task == nil {
		return FleetTask{}, ErrTaskNotFound
	}
	return task.clone(), nil
}

// ListTasks returns all retained tasks in newest-first order together with truncation and
// degradation flags.
func (s *ManagedTaskStore) ListTasks() FleetTaskListResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listTasksLocked(func(*FleetTask) bool { return true })
}

// FleetTaskFilter selects the tasks a reader wants a copy of.
type FleetTaskFilter struct {
	// Visible holds the devices the reader may see, and a task with none of them
	// is not copied. It is data and no function, so that nothing asks an
	// authorizer while the store is locked.
	Visible map[string]bool
	Kind    string // Empty selects every kind.
	Device  string // Empty selects every device.
}

func (f *FleetTaskFilter) selects(task *FleetTask) bool {
	if f.Kind != "" {
		if task.Kind != f.Kind {
			return false
		}
	}
	if f.Device != "" {
		if _, ok := task.lookupTargetIndex(f.Device); !ok {
			return false
		}
	}
	return slices.ContainsFunc(task.Targets, func(target *FleetTaskTarget) bool {
		return f.Visible[target.Device]
	})
}

// ListSelectedTasks is ListTasks for the tasks that filter selects. It copies no other one.
func (s *ManagedTaskStore) ListSelectedTasks(filter FleetTaskFilter) FleetTaskListResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listTasksLocked(filter.selects)
}

// ListStatus answers the truncation and degradation flags of ListTasks and copies no task.
func (s *ManagedTaskStore) ListStatus() FleetTaskListResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listTasksLocked(func(*FleetTask) bool { return false })
}

// TargetDevices answers the name of every device that a retained task targets.
func (s *ManagedTaskStore) TargetDevices() map[string]struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	names := make(map[string]struct{})
	for _, task := range s.order {
		for _, target := range task.Targets {
			names[target.Device] = struct{}{}
		}
	}
	return names
}

func (s *ManagedTaskStore) listTasksLocked(selected func(*FleetTask) bool) FleetTaskListResult {
	out := []FleetTask{}
	for _, task := range slices.Backward(s.order) {
		if selected(task) {
			out = append(out, task.clone())
		}
	}
	return FleetTaskListResult{
		Tasks:             out,
		Truncated:         s.archivedTruncated,
		Degraded:          s.health.Degraded,
		DegradedReason:    s.health.LastUnreadableError,
		UnreadableRecords: int(s.health.UnreadableCount),
	}
}

// SetMaxFinished updates the configured finished-task retention limit and enforces bounds.
func (s *ManagedTaskStore) SetMaxFinished(maxFinished int) error {
	if err := ValidateHubTasksMaxFinished(maxFinished); err != nil {
		return err
	}
	now := s.currentTime().UTC()
	if s.store != nil {
		_ = s.runInWriter(func() error {
			_ = s.flushPendingUnlocked()
			return nil
		})
	}
	s.mu.Lock()
	s.maxFinished = maxFinished
	s.health.MaxFinished = maxFinished
	evicted, modified := s.enforceBoundsLocked(now)
	s.mu.Unlock()
	s.schedulePersistenceEffects(evicted, modified)
	return nil
}

// UpdateTarget updates one target of a task. When backed by storage, updates are staged and
// grouped by the batch writer within BatchWindow before appearing in published task progress.
func (s *ManagedTaskStore) UpdateTarget(taskID, device string, upd FleetTaskTargetUpdate) error {
	now := s.currentTime().UTC()
	if s.store != nil {
		return s.stageTargetUpdate(taskID, device, upd, now)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	task := s.tasks[taskID]
	if task == nil {
		return ErrTaskNotFound
	}
	idx, ok := task.lookupTargetIndex(device)
	if !ok {
		return errors.New("target device not in fleet task: " + device)
	}
	wasEnded := task.State.IsEnded()
	if applyTargetUpdate(task, task.Targets[idx], upd, now, false) {
		s.notifyTaskUpdateLocked(task, []string{device}, wasEnded, now)
	}
	s.enforceBoundsLocked(now)
	return nil
}

func applyTargetUpdate(task *FleetTask, target *FleetTaskTarget, upd FleetTaskTargetUpdate, now time.Time, notSaved bool) bool {
	if notSaved {
		target.NotSaved = true
		task.NotSaved = true
	}
	if !upd.ForWriteAt.IsZero() {
		if !target.WriteAt.Equal(upd.ForWriteAt) {
			return false // A newer write replaced or updated this target after the answer arrived.
		}
	}
	if !target.State.IsActive() {
		if !target.State.IsWaiting() {
			return false // Terminal targets keep their recorded outcome.
		}
	}
	if upd.State != "" {
		target.State = upd.State
	}
	if upd.AckVersion != "" {
		target.AckVersion = upd.AckVersion
	}
	if upd.Reason != "" {
		// A device can choose this text, so it is cut to what the store keeps.
		target.Reason, _ = boundJSONText(upd.Reason, FleetTaskReasonJSONMax)
	}
	if upd.NoVersionKind != "" {
		target.NoVersionKind = upd.NoVersionKind
	}
	if upd.ReplacedByTask != "" {
		target.ReplacedByTask = upd.ReplacedByTask
	}
	if !upd.NoticeSentAt.IsZero() {
		target.NoticeSentAt = upd.NoticeSentAt
	}
	if !upd.WriteAt.IsZero() {
		target.WriteAt = upd.WriteAt
	}
	if upd.ConnectedWaitSince != nil {
		target.ConnectedWaitSince = *upd.ConnectedWaitSince
	}
	if upd.ConnectionsWithoutAnswer != nil {
		target.ConnectionsWithoutAnswer = *upd.ConnectionsWithoutAnswer
	}
	if upd.HasAnswer {
		oldLen := len(target.Answer)
		remainingTaskBudget := FleetTaskAnswersTotalBytesMax - (task.AnswerBytes - oldLen)
		perAnswerMax := FleetTaskAnswerBytesMax
		if remainingTaskBudget <= 0 {
			perAnswerMax = FleetTaskAnswerExcessBytesMax
		}
		bounded, cut := cutAnswerBytes(upd.Answer, perAnswerMax)
		target.Answer = bounded
		target.AnswerTruncated = cut
		target.AnswerDropped = false
		task.AnswerBytes = task.AnswerBytes - oldLen + len(bounded)
	}
	target.UpdatedAt = now
	if target.State == TaskTargetWaiting {
		if target.WaitingSince.IsZero() {
			target.WaitingSince = now
		}
		if task.WaitingSince.IsZero() {
			task.WaitingSince = now
		}
	} else if !target.State.IsActive() {
		if target.EndedAt.IsZero() {
			target.EndedAt = now
		}
	}
	task.UpdatedAt = now
	task.recomputeStateAndCounts()
	if !task.State.IsActive() && !task.isWaitingClass() {
		if task.EndedAt.IsZero() || now.After(task.EndedAt) {
			task.EndedAt = now
		}
	}
	return true
}

func cutAnswerBytes(answer string, maxBytes int) (string, bool) {
	if maxBytes <= 0 {
		return "", answer != ""
	}
	if len(answer) <= maxBytes {
		return answer, false
	}
	suffix := fleetTaskAnswerTruncatedSuffix
	limit := maxBytes - len(suffix)
	if limit < 0 {
		limit = maxBytes
		suffix = ""
	}
	for limit > 0 && !utf8.RuneStart(answer[limit]) {
		limit--
	}
	return answer[:limit] + suffix, true
}

// CancelTask cancels an active task, marking every Pending or Running target as Canceled while
// preserving completed target results.
func (s *ManagedTaskStore) CancelTask(taskID, actor string) (FleetTask, error) {
	task, _, err := s.CancelTaskForDevices(taskID, actor, nil)
	return task, err
}

// CancelTaskForDevices cancels Pending or Running targets of taskID belonging to
// allowed (or all targets when allowed is nil), returning the updated task snapshot
// and the list of canceled device names.
func (s *ManagedTaskStore) CancelTaskForDevices(taskID, actor string, allowed map[string]bool) (FleetTask, []string, error) {
	now := s.currentTime().UTC()
	if s.store != nil {
		return s.cancelTaskDevicesStored(taskID, actor, now, allowed)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	task, canceled, err := s.applyCancelDevicesLocked(taskID, now, allowed)
	if err != nil {
		return FleetTask{}, nil, err
	}
	s.enforceBoundsLocked(now)
	return task.clone(), canceled, nil
}

func (s *ManagedTaskStore) applyCancelDevicesLocked(taskID string, now time.Time, allowed map[string]bool) (*FleetTask, []string, error) {
	task := s.tasks[taskID]
	if task == nil {
		return nil, nil, ErrTaskNotFound
	}
	kindSpec, ok := s.LookupKind(task.Kind)
	if ok {
		if !kindSpec.CanCancel {
			return nil, nil, ErrTaskCancelRefused
		}
	}
	if !task.State.IsActive() {
		return nil, nil, ErrTaskCancelRefused
	}
	var canceled []string
	wholeTask := true
	for _, target := range task.Targets {
		if allowed != nil && !allowed[target.Device] {
			wholeTask = false
			continue
		}
		switch target.State {
		case TaskTargetPending:
			target.State = TaskTargetCanceled
			target.Reason = "Canceled before it started"
			target.UpdatedAt = now
			target.EndedAt = now
			canceled = append(canceled, target.Device)
		case TaskTargetRunning:
			target.State = TaskTargetCanceled
			target.Reason = "Canceled while running"
			target.UpdatedAt = now
			target.EndedAt = now
			canceled = append(canceled, target.Device)
		case TaskTargetWaiting, TaskTargetSucceeded, TaskTargetFailed, TaskTargetUnknown,
			TaskTargetReplaced, TaskTargetSkipped, TaskTargetCanceled:
			// Already non-active targets keep their existing state on cancel.
		}
	}
	if len(canceled) == 0 {
		return nil, nil, ErrTaskCancelRefused
	}
	wasEnded := task.State.IsEnded()
	if wholeTask {
		// Somebody who cancels some of the devices leaves the task to the others:
		// their results decide how it ends.
		task.CanceledByOperator = true
	}
	task.UpdatedAt = now
	if allowed == nil {
		task.EndedAt = now
	}
	task.recomputeStateAndCounts()
	if !task.State.IsActive() {
		task.EndedAt = now
	}
	s.notifyTaskUpdateLocked(task, canceled, wasEnded, now)
	return task, canceled, nil
}

// ActiveTaskIDForDevice returns the identifier of the newest open (Pending,
// Running, or Waiting) config-push or divergence-resolution task targeting device.
func (s *ManagedTaskStore) ActiveTaskIDForDevice(device string) string {
	if s == nil {
		return ""
	}
	if device == "" {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, task := range slices.Backward(s.order) {
		if !isVersionTrackedTask(task) {
			continue
		}
		idx, ok := task.lookupTargetIndex(device)
		if !ok {
			continue
		}
		st := task.Targets[idx].State
		if st.IsActive() {
			return task.ID
		}
		if st.IsWaiting() {
			return task.ID
		}
	}
	return ""
}

// taskRetryPlan is what one look at an ended task says about retrying it. It
// holds copies only, so it stays readable after the store lock is released.
type taskRetryPlan struct {
	kindSpec  FleetTaskKindSpec
	spec      FleetTaskStartSpec // Targets holds every device the retry may take.
	coveredBy []string
}

// taskRetryVerdict is the judgement of one device of a retry.
type taskRetryVerdict struct {
	allowed       bool
	reason        string
	wantedVersion string
}

// planRetryLocked reads the targets of req.TaskID that no newer kept retry
// covers, or refuses a task that cannot be retried. The caller MUST hold s.mu.
func (s *ManagedTaskStore) planRetryLocked(req *FleetTaskRetryRequest) (taskRetryPlan, error) {
	orig := s.tasks[req.TaskID]
	if orig == nil {
		return taskRetryPlan{}, ErrTaskNotFound
	}
	kindSpec, ok := s.LookupKind(orig.Kind)
	if ok {
		if !kindSpec.CanRetry {
			return taskRetryPlan{}, ErrTaskRetryRefused
		}
	}
	if orig.State.IsActive() {
		return taskRetryPlan{}, ErrTaskRetryRefused
	}

	plan := taskRetryPlan{
		kindSpec: kindSpec,
		spec: FleetTaskStartSpec{
			Kind:                    orig.Kind,
			Actor:                   req.Actor,
			Node:                    orig.Node,
			Summary:                 req.Summary,
			ToolID:                  orig.ToolID,
			LabelLine:               orig.LabelLine,
			LabelMasked:             orig.LabelMasked,
			LabelTruncated:          orig.LabelTruncated,
			RetryOf:                 orig.ID,
			DivergenceAction:        orig.DivergenceAction,
			DivergenceDeviceVersion: orig.DivergenceDeviceVersion,
			DivergenceHubVersion:    orig.DivergenceHubVersion,
		},
	}
	if plan.spec.Summary == "" {
		plan.spec.Summary = "Retry of " + orig.ID
	}
	for _, target := range orig.Targets {
		if !target.State.IsRetryable() {
			continue
		}
		if req.ReadableDevice != nil && !req.ReadableDevice(target.Device) {
			continue
		}
		if blockerID, blocked := s.newestBlockingRetryLocked(orig.ID, target.Device); blocked {
			plan.coveredBy = appendUnique(plan.coveredBy, blockerID)
			continue
		}
		plan.spec.Targets = append(plan.spec.Targets, FleetTaskTargetInput{
			Device:        target.Device,
			Writer:        req.Actor,
			State:         TaskTargetPending,
			WantedVersion: target.WantedVersion,
		})
	}
	return plan, nil
}

// judgeRetry asks req about each device of plan, and reads the configuration
// version a configuration push has to deliver now. Both can take long (a remote
// authorizer, the store), so the caller MUST NOT hold s.mu. It stops as soon as
// the retry is refused or takes more devices than its kind allows.
func (s *ManagedTaskStore) judgeRetry(req *FleetTaskRetryRequest, plan *taskRetryPlan) (map[string]taskRetryVerdict, error) {
	limit := plan.kindSpec.retryDevicesMax()
	verdicts := make(map[string]taskRetryVerdict, len(plan.spec.Targets))
	allowedCount := 0
	for i := range plan.spec.Targets {
		target := &plan.spec.Targets[i]
		verdict := taskRetryVerdict{allowed: true, wantedVersion: target.WantedVersion}
		if req.RightCheck != nil {
			verdict.allowed, verdict.reason = req.RightCheck(target.Device)
		}
		if req.Refuse != nil {
			if err := req.Refuse(); err != nil {
				return nil, err
			}
		}
		if verdict.allowed && plan.spec.Kind == TaskKindConfigPush {
			verdict = s.judgePushRetryVersion(target)
		}
		verdicts[target.Device] = verdict
		if !verdict.allowed {
			continue
		}
		allowedCount++
		if allowedCount > limit {
			return nil, opererr.New(
				"the retry of "+req.TaskID+" takes more than "+formatIntString(limit)+" devices",
				"one retry of this kind of task accepts at most "+formatIntString(limit)+
					" devices: run the command again on a label that fewer devices carry. This command shows which devices failed",
				"show fleet task "+req.TaskID,
			)
		}
	}
	return verdicts, nil
}

// judgePushRetryVersion answers the version a retried push has to deliver: the
// one the hub serves the device now, because that is what the device fetches. A
// store built with no reader of hub versions keeps the version of the first push.
func (s *ManagedTaskStore) judgePushRetryVersion(target *FleetTaskTargetInput) taskRetryVerdict {
	if s.hubVersion == nil {
		return taskRetryVerdict{allowed: true, wantedVersion: target.WantedVersion}
	}
	version, known, err := s.hubVersion(target.Device)
	if err != nil {
		deviceConfigUnreadable(target.Device, err)
		return taskRetryVerdict{reason: "the hub cannot read the configuration it holds for this device: run show doctor"}
	}
	if !known {
		return taskRetryVerdict{reason: "the hub has no configuration for this device now: give it one, then retry"}
	}
	return taskRetryVerdict{allowed: true, wantedVersion: version}
}

// RetryTask creates a new task over the retryable targets of an ended task unless a
// newer kept retry already holds a target open or settled it with a non-canceled result.
// The devices are judged with the store unlocked, and the task is read again before the
// retry is created, so what changed meanwhile decides.
func (s *ManagedTaskStore) RetryTask(req FleetTaskRetryRequest) (FleetTaskRetryResult, error) {
	s.mu.Lock()
	plan, err := s.planRetryLocked(&req)
	s.mu.Unlock()
	if err != nil {
		return FleetTaskRetryResult{}, err
	}
	verdicts, err := s.judgeRetry(&req, &plan)
	if err != nil {
		return FleetTaskRetryResult{}, err
	}

	now := s.currentTime().UTC()
	if s.store != nil {
		if err := s.reserveIfNeededForSync(); err != nil {
			s.recordWriteFailure(now, err)
		}
	}

	s.mu.Lock()
	plan, err = s.planRetryLocked(&req)
	if err != nil {
		s.mu.Unlock()
		return FleetTaskRetryResult{}, err
	}
	coveredBy := plan.coveredBy
	var authorized []FleetTaskTargetInput
	var leftOut []FleetTaskRetryLeftOut
	for _, target := range plan.spec.Targets {
		verdict, judged := verdicts[target.Device]
		if !judged {
			verdict.reason = "this device could be retried only after the check of this retry began: retry the task again"
		}
		if !verdict.allowed {
			leftOut = append(leftOut, FleetTaskRetryLeftOut{Device: target.Device, Reason: verdict.reason})
			continue
		}
		target.WantedVersion = verdict.wantedVersion
		authorized = append(authorized, target)
	}
	if len(authorized) == 0 {
		s.mu.Unlock()
		return FleetTaskRetryResult{LeftOut: leftOut, CoveredBy: coveredBy}, buildRetryRefusalErr(coveredBy, leftOut)
	}

	plan.spec.Targets = authorized
	newTask, err := s.buildTaskFromSpec(plan.spec, plan.kindSpec, now)
	if err != nil {
		s.mu.Unlock()
		return FleetTaskRetryResult{}, err
	}
	if isVersionTrackedTask(newTask) {
		// An answer the device gave before the retry says nothing about it.
		for _, target := range newTask.Targets {
			target.WriteAt = now
		}
	}
	if err := s.checkStartBoundsLocked(newTask); err != nil {
		s.mu.Unlock()
		return FleetTaskRetryResult{}, err
	}
	id, seq := s.allocateIDLocked()
	newTask.ID = id
	newTask.CreatedSeq = seq
	if s.store == nil {
		s.insertTaskLocked(newTask)
		s.enforceBoundsLocked(now)
		res := FleetTaskRetryResult{Task: newTask.clone(), LeftOut: leftOut, CoveredBy: coveredBy}
		s.mu.Unlock()
		return res, nil
	}

	inflightKeys := make([]string, 0, len(authorized))
	for _, target := range authorized {
		key := retryTargetKey(req.TaskID, target.Device)
		inflightKeys = append(inflightKeys, key)
		s.retryingTargets[key] = newTask.ID
	}
	s.mu.Unlock()

	if persistErr := s.persistTaskStartSync(newTask, now); persistErr != nil {
		s.mu.Lock()
		for _, key := range inflightKeys {
			delete(s.retryingTargets, key)
		}
		s.mu.Unlock()
		return FleetTaskRetryResult{}, persistErr
	}

	s.mu.Lock()
	for _, key := range inflightKeys {
		delete(s.retryingTargets, key)
	}
	if err := s.checkStartBoundsLocked(newTask); err != nil {
		s.mu.Unlock()
		s.queueDeleteTasks([]*FleetTask{newTask})
		return FleetTaskRetryResult{}, err
	}
	s.insertTaskLocked(newTask)
	evicted, modified := s.enforceBoundsLocked(now)
	res := FleetTaskRetryResult{Task: newTask.clone(), LeftOut: leftOut, CoveredBy: coveredBy}
	s.mu.Unlock()
	s.schedulePersistenceEffects(evicted, modified)
	return res, nil
}

func retryTargetKey(origID, device string) string {
	return origID + "\x00" + device
}

func (s *ManagedTaskStore) newestBlockingRetryLocked(origID, device string) (string, bool) {
	if inflightID, pending := s.retryingTargets[retryTargetKey(origID, device)]; pending {
		return inflightID, true
	}
	for _, cand := range slices.Backward(s.order) {
		if cand.RetryOf != origID {
			continue
		}
		idx, ok := cand.lookupTargetIndex(device)
		if !ok {
			continue
		}
		target := cand.Targets[idx]
		if target.State == TaskTargetCanceled {
			if target.Reason == "Canceled before it started" {
				return "", false
			}
		}
		return cand.ID, true
	}
	return "", false
}

func buildRetryRefusalErr(coveredBy []string, leftOut []FleetTaskRetryLeftOut) error {
	if len(coveredBy) > 0 {
		var msg textbuf.Buffer
		msg.Str("every retryable target is already covered by ")
		for i, id := range coveredBy {
			if i > 0 {
				msg.Str(", ")
			}
			msg.Str(id)
		}
		return errors.New(msg.String())
	}
	if len(leftOut) > 0 {
		return errors.New("caller lacks permission to retry any failed target")
	}
	return ErrTaskRetryRefused
}

func (s *ManagedTaskStore) enforceBoundsLocked(now time.Time) ([]*FleetTask, []string) {
	// 1. Waiting push tasks: keep <= 32 waiting push tasks by moving oldest waiting
	// targets into the newest waiting push task (never dropping a waiting push task),
	// <= 8192 targets (evict ended target that ended first), and <= 16 MiB answers.
	modified := s.enforceWaitingPushBoundsLocked(now)

	// 2. Waiting operator tasks: max 64 (drop oldest WaitingSince first).
	waitingOpEvicted := s.enforceWaitingOperatorMaxLocked()

	// 3. Finished tasks: max maxFinished (drop oldest EndedAt first).
	finEvicted := s.enforceFinishedMaxLocked()

	// 4. Archived tasks (Finished + Waiting operator): max 65536 targets and 64 MiB answers.
	archEvicted := s.enforceArchiveLimitsLocked()

	evicted := make([]*FleetTask, 0, len(waitingOpEvicted)+len(finEvicted)+len(archEvicted))
	evicted = append(evicted, waitingOpEvicted...)
	evicted = append(evicted, finEvicted...)
	evicted = append(evicted, archEvicted...)
	return evicted, modified
}

func (s *ManagedTaskStore) enforceWaitingPushBoundsLocked(now time.Time) []string {
	var modified []string
	modSeen := make(map[string]struct{})
	markModified := func(id string) {
		if _, ok := modSeen[id]; !ok {
			modSeen[id] = struct{}{}
			modified = append(modified, id)
		}
	}

	waitingPush := make([]*FleetTask, 0)
	for _, task := range s.order {
		if !task.IsPush {
			continue
		}
		if task.isWaitingClass() {
			waitingPush = append(waitingPush, task)
		}
	}
	if len(waitingPush) > FleetTaskPushWaitingMax {
		newest := waitingPush[len(waitingPush)-1]
		excess := len(waitingPush) - FleetTaskPushWaitingMax
		for _, source := range waitingPush[:excess] {
			s.moveWaitingTargetsLocked(source, newest, now)
			markModified(source.ID)
			markModified(newest.ID)
		}
		waitingPush = waitingPush[excess:]
	}

	// Evict earliest-ended non-Waiting targets while total waiting-push targets > 8,192.
	for totalTargetsIn(waitingPush) > FleetTaskPushWaitingTargetsMax {
		changedID, evicted := evictOldestEndedPushTarget(waitingPush)
		if !evicted {
			break
		}
		markModified(changedID)
	}

	// Evict earliest-ended answers while total waiting-push answer bytes > 16 MiB.
	for totalAnswersIn(waitingPush) > FleetTaskPushWaitingAnswersBytesMax {
		changedID, dropped := dropOldestEndedPushAnswer(waitingPush)
		if !dropped {
			break
		}
		markModified(changedID)
	}
	return modified
}

func (s *ManagedTaskStore) moveWaitingTargetsLocked(source, newest *FleetTask, now time.Time) {
	if source == nil {
		return
	}
	if newest == nil {
		return
	}
	if source.ID == newest.ID {
		return
	}
	wasEnded := source.State.IsEnded()
	var movedDevices []string
	movedAny := false
	for _, target := range source.Targets {
		if target.State != TaskTargetWaiting {
			continue
		}
		movedDevices = append(movedDevices, target.Device)
		if _, exists := newest.lookupTargetIndex(target.Device); !exists {
			moved := target.clone()
			moved.UpdatedAt = now
			newest.Targets = append(newest.Targets, moved)
			if newest.WaitingSince.IsZero() {
				newest.WaitingSince = moved.WaitingSince
			}
			movedAny = true
		}
		target.State = TaskTargetReplaced
		target.Reason = "Moved"
		target.ReplacedByTask = newest.ID
		target.UpdatedAt = now
		target.EndedAt = now
	}
	if movedAny {
		newest.UpdatedAt = now
		newest.rebuildIndexes()
	}
	source.UpdatedAt = now
	source.recomputeStateAndCounts()
	if !source.State.IsActive() && !source.isWaitingClass() {
		source.EndedAt = now
	}
	s.notifyTaskUpdateLocked(source, movedDevices, wasEnded, now)
}

func totalTargetsIn(tasks []*FleetTask) int {
	total := 0
	for _, task := range tasks {
		total += len(task.Targets)
	}
	return total
}

func totalAnswersIn(tasks []*FleetTask) int {
	total := 0
	for _, task := range tasks {
		total += task.AnswerBytes
	}
	return total
}

func evictOldestEndedPushTarget(tasks []*FleetTask) (string, bool) {
	var bestTask *FleetTask
	bestIdx := -1
	var bestEnd time.Time
	for _, task := range tasks {
		for idx, target := range task.Targets {
			if target.State.IsActive() {
				continue
			}
			if target.State.IsWaiting() {
				continue
			}
			endAt := target.EndedAt
			if endAt.IsZero() {
				endAt = task.UpdatedAt
			}
			if bestTask == nil || endAt.Before(bestEnd) {
				bestTask = task
				bestIdx = idx
				bestEnd = endAt
			}
		}
	}
	if bestTask == nil {
		return "", false
	}
	removed := bestTask.Targets[bestIdx]
	bestTask.DroppedCounts.add(removed.State)
	bestTask.Targets = slices.Delete(bestTask.Targets, bestIdx, bestIdx+1)
	bestTask.rebuildIndexes()
	return bestTask.ID, true
}

func dropOldestEndedPushAnswer(tasks []*FleetTask) (string, bool) {
	var bestTask *FleetTask
	bestIdx := -1
	var bestEnd time.Time
	for _, task := range tasks {
		for idx, target := range task.Targets {
			if target.State.IsActive() {
				continue
			}
			if target.State.IsWaiting() {
				continue
			}
			if target.Answer == "" {
				continue
			}
			endAt := target.EndedAt
			if endAt.IsZero() {
				endAt = task.UpdatedAt
			}
			if bestTask == nil || endAt.Before(bestEnd) {
				bestTask = task
				bestIdx = idx
				bestEnd = endAt
			}
		}
	}
	if bestTask == nil {
		return "", false
	}
	target := bestTask.Targets[bestIdx]
	bestTask.AnswerBytes -= len(target.Answer)
	target.Answer = ""
	target.AnswerDropped = true
	return bestTask.ID, true
}

func (s *ManagedTaskStore) enforceWaitingOperatorMaxLocked() []*FleetTask {
	var evicted []*FleetTask
	for {
		var oldest *FleetTask
		count := 0
		for _, task := range s.order {
			if task.IsPush {
				continue
			}
			if !task.isWaitingClass() {
				continue
			}
			count++
			if oldest == nil || waitingSinceOf(task).Before(waitingSinceOf(oldest)) {
				oldest = task
			}
		}
		if count <= FleetTaskOperatorWaitingMax {
			return evicted
		}
		if oldest == nil {
			return evicted
		}
		delete(s.tasks, oldest.ID)
		s.removeFromOrderLocked(oldest.ID)
		evicted = append(evicted, oldest)
	}
}

func (s *ManagedTaskStore) enforceFinishedMaxLocked() []*FleetTask {
	var evicted []*FleetTask
	for {
		var oldest *FleetTask
		count := 0
		for _, task := range s.order {
			if !task.isFinishedClass() {
				continue
			}
			count++
			if oldest == nil || endedAtOf(task).Before(endedAtOf(oldest)) {
				oldest = task
			}
		}
		if count <= s.maxFinished {
			return evicted
		}
		if oldest == nil {
			return evicted
		}
		delete(s.tasks, oldest.ID)
		s.removeFromOrderLocked(oldest.ID)
		evicted = append(evicted, oldest)
	}
}

func (s *ManagedTaskStore) enforceArchiveLimitsLocked() []*FleetTask {
	var evicted []*FleetTask
	for {
		targetsTotal := 0
		answersTotal := 0
		var oldestFinished *FleetTask
		var oldestWaitingOp *FleetTask
		for _, task := range s.order {
			if task.State.IsActive() {
				continue
			}
			if task.IsPush {
				if task.isWaitingClass() {
					continue
				}
			}
			targetsTotal += len(task.Targets)
			answersTotal += task.AnswerBytes
			if task.isFinishedClass() {
				if oldestFinished == nil || endedAtOf(task).Before(endedAtOf(oldestFinished)) {
					oldestFinished = task
				}
			} else if !task.IsPush && task.isWaitingClass() {
				if oldestWaitingOp == nil || waitingSinceOf(task).Before(waitingSinceOf(oldestWaitingOp)) {
					oldestWaitingOp = task
				}
			}
		}
		if targetsTotal <= FleetTaskArchivedTargetsMax && answersTotal <= FleetTaskArchivedAnswersBytesMax {
			return evicted
		}
		victim := oldestFinished
		if victim == nil {
			victim = oldestWaitingOp
		}
		if victim == nil {
			return evicted
		}
		s.archivedTruncated = true
		delete(s.tasks, victim.ID)
		s.removeFromOrderLocked(victim.ID)
		evicted = append(evicted, victim)
	}
}

func (s *ManagedTaskStore) removeFromOrderLocked(id string) {
	for i, task := range s.order {
		if task.ID == id {
			s.order = slices.Delete(s.order, i, i+1)
			return
		}
	}
}

func endedAtOf(task *FleetTask) time.Time {
	if !task.EndedAt.IsZero() {
		return task.EndedAt
	}
	return task.StartedAt
}

func waitingSinceOf(task *FleetTask) time.Time {
	if !task.WaitingSince.IsZero() {
		return task.WaitingSince
	}
	return task.StartedAt
}

func targetKeyHash(device string) string {
	sum := sha256.Sum256([]byte(device))
	return hex.EncodeToString(sum[:])
}

// RegisterKind registers or updates a fleet task kind definition.
func (s *ManagedTaskStore) RegisterKind(spec FleetTaskKindSpec) {
	s.kindsMu.Lock()
	defer s.kindsMu.Unlock()
	s.kinds[spec.Kind] = spec
}

// LookupKind returns the registered definition for kind, if known.
func (s *ManagedTaskStore) LookupKind(kind string) (FleetTaskKindSpec, bool) {
	s.kindsMu.RLock()
	defer s.kindsMu.RUnlock()
	spec, ok := s.kinds[kind]
	return spec, ok
}

// KnownTaskKinds returns the built-in fleet task kind identifiers in stable order.
func KnownTaskKinds() []string {
	out := make([]string, 0, len(defaultTaskKinds))
	for i := range defaultTaskKinds {
		out = append(out, defaultTaskKinds[i].Kind)
	}
	return out
}

// AllTaskStates returns all canonical aggregate task state names in stable order.
func AllTaskStates() []string {
	return []string{
		string(TaskStatePending),
		string(TaskStateRunning),
		string(TaskStateWaiting),
		string(TaskStateSucceeded),
		string(TaskStateFailed),
		string(TaskStateCanceled),
		string(TaskStatePartlyFailed),
	}
}

// IsValidTaskIDFormat reports whether id matches task-<n> or task-x<32 hex>.
func IsValidTaskIDFormat(id string) bool {
	rest, ok := strings.CutPrefix(id, "task-")
	if !ok {
		return false
	}
	if rest == "" {
		return false
	}
	if hexPart, isRand := strings.CutPrefix(rest, "x"); isRand {
		if len(hexPart) != 32 {
			return false
		}
		for i := range len(hexPart) {
			if !isLowerHexDigit(hexPart[i]) {
				return false
			}
		}
		return true
	}
	if rest[0] < '1' {
		return false
	}
	if rest[0] > '9' {
		return false
	}
	for i := 1; i < len(rest); i++ {
		if rest[i] < '0' {
			return false
		}
		if rest[i] > '9' {
			return false
		}
	}
	return true
}

func isLowerHexDigit(b byte) bool {
	if b >= '0' && b <= '9' {
		return true
	}
	return b >= 'a' && b <= 'f'
}
