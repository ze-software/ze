// Design: docs/architecture/api/commands.md -- show fleet task command, scoping, answer visibility, and paging
// Design: docs/architecture/fleet-config.md -- hub fleet task store and config-push task model
// Related: register.go -- init invokes registerTaskCommands
// Related: register_value_kinds.go -- fleet-task-id, fleet-task-state, fleet-task-kind value kinds
// Related: limit_keys.go -- limitKeySet declares keyed limit pipe keys

package managed

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/command"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	fleetTaskPath = "show fleet task"
	wireFleetTask = "ze-managed:show-fleet-task"

	pipeOpTaskID    = "id"
	pipeOpTaskState = "state"

	taskIDExample      = "task-1"
	fleetTaskPageMax   = 128
	taskCursorBytesMax = 512

	taskActorHub       = "the hub"
	taskActorSeveral   = "several"
	taskScopeFleetWord = "fleet"

	colTaskCounts    = "counts"
	colTaskTruncated = "truncated"
	colTaskReason    = "reason"
	colTaskStartedAt = "started-at"
	colTaskUpdatedAt = "updated-at"
	colTaskEndedAt   = "ended-at"
	colTaskNotSaved  = "not-saved"

	taskRelayAnswerHiddenNote  = "The answer, and a reason the device gave, need the right to run read commands on this device"
	taskRelayCommandHiddenNote = "The command needs the right to run read commands on these devices"
	taskUnspecifiedAnswerNote  = "This kind of task does not say who may read its answers and reasons"
)

type fleetTaskStateCounts struct {
	Pending      int `json:"pending"`
	Running      int `json:"running"`
	Waiting      int `json:"waiting"`
	Succeeded    int `json:"succeeded"`
	Failed       int `json:"failed"`
	Canceled     int `json:"canceled"`
	PartlyFailed int `json:"partly-failed"`
}

func (c *fleetTaskStateCounts) add(state managedhub.FleetTaskState) {
	switch state {
	case managedhub.TaskStatePending:
		c.Pending++
	case managedhub.TaskStateRunning:
		c.Running++
	case managedhub.TaskStateWaiting:
		c.Waiting++
	case managedhub.TaskStateSucceeded:
		c.Succeeded++
	case managedhub.TaskStateFailed:
		c.Failed++
	case managedhub.TaskStateCanceled:
		c.Canceled++
	case managedhub.TaskStatePartlyFailed:
		c.PartlyFailed++
	}
}

type fleetTaskRowCounts struct {
	Total     int `json:"total"`
	Pending   int `json:"pending"`
	Running   int `json:"running"`
	Waiting   int `json:"waiting"`
	Succeeded int `json:"succeeded"`
	Failed    int `json:"failed"`
	Canceled  int `json:"canceled"`
	Unknown   int `json:"unknown"`
	Replaced  int `json:"replaced"`
	Skipped   int `json:"skipped"`
	Finished  int `json:"finished"`
}

type fleetTaskRow struct {
	ID             string             `json:"id"`
	Kind           string             `json:"kind"`
	KindLabel      string             `json:"kind-label,omitempty"`
	State          string             `json:"state"`
	Actor          string             `json:"actor"`
	Node           string             `json:"node,omitempty"`
	Summary        string             `json:"summary,omitempty"`
	Reason         string             `json:"reason,omitempty"`
	ToolID         string             `json:"tool-id,omitempty"`
	Command        string             `json:"command,omitempty"`
	CommandNote    string             `json:"command-note,omitempty"`
	LabelMasked    bool               `json:"label-masked,omitempty"`
	LabelTruncated bool               `json:"label-truncated,omitempty"`
	CanCancel      bool               `json:"can-cancel,omitempty"`
	CanRetry       bool               `json:"can-retry,omitempty"`
	Devices        []string           `json:"devices,omitempty"`
	RetryOf        string             `json:"retry-of,omitempty"`
	Partial        bool               `json:"partial,omitempty"`
	Queued         int                `json:"queued"`
	Counts         fleetTaskRowCounts `json:"counts"`
	StartedAt      string             `json:"started-at"`
	UpdatedAt      string             `json:"updated-at"`
	EndedAt        string             `json:"ended-at,omitempty"`
	NotSaved       bool               `json:"not-saved,omitempty"`
}

type fleetTaskTargetRow struct {
	Device          string   `json:"device"`
	State           string   `json:"state"`
	Reason          string   `json:"reason,omitempty"`
	Answer          string   `json:"answer,omitempty"`
	AnswerNote      string   `json:"answer-note,omitempty"`
	AnswerTruncated bool     `json:"answer-truncated,omitempty"`
	AnswerDropped   bool     `json:"answer-dropped,omitempty"`
	WantedVersion   string   `json:"wanted-version,omitempty"`
	AckVersion      string   `json:"ack-version,omitempty"`
	Writer          string   `json:"writer,omitempty"`
	ReplacedByTask  string   `json:"replaced-by-task,omitempty"`
	DurationMS      int64    `json:"duration-ms,omitempty"`
	StartedAt       string   `json:"started-at,omitempty"`
	UpdatedAt       string   `json:"updated-at,omitempty"`
	EndedAt         string   `json:"ended-at,omitempty"`
	NotSaved        bool     `json:"not-saved,omitempty"`
	AuditIDs        []string `json:"audit-ids,omitempty"`
}

type fleetTaskListDoc struct {
	plugin.DataMarker
	Total          int                  `json:"total"`
	Running        int                  `json:"running"`
	Counts         fleetTaskStateCounts `json:"counts"`
	Truncated      bool                 `json:"truncated"`
	Degraded       bool                 `json:"degraded"`
	DegradedReason string               `json:"degraded-reason,omitempty"`
	Tasks          []fleetTaskRow       `json:"tasks"`
}

type fleetTaskDetailDoc struct {
	plugin.DataMarker
	fleetTaskRow
	Truncated      bool                 `json:"truncated"`
	Degraded       bool                 `json:"degraded"`
	DegradedReason string               `json:"degraded-reason,omitempty"`
	ResultsTotal   int                  `json:"results-total"`
	HasMore        bool                 `json:"has-more"`
	Cursor         string               `json:"cursor,omitempty"`
	Results        []fleetTaskTargetRow `json:"results"`
}

type fleetTaskQuery struct {
	ID     string
	State  string
	Kind   string
	Actor  string
	Device string
	Cursor string
}

type taskCursorPayload struct {
	TaskID string `json:"task-id"`
	Offset int    `json:"offset"`
}

var fleetTaskLimitKeys = newLimitKeySet(pipeOpTaskID,
	limitExample(pipeOpActor, command.ValueKindName, auditActorExample),
	limitKey{name: pipeOpCursor, kind: valueKindPageToken, fix: fleetTaskPath + " " + taskIDExample},
	limitExample(pipeOpDevice, command.ValueKindName, alarmDeviceExample),
	limitExample(pipeOpTaskID, valueKindFleetTaskID, taskIDExample),
	limitExample(pipeOpKind, valueKindFleetTaskKind, managedhub.TaskKindConfigPush),
	limitExample(pipeOpTaskState, valueKindFleetTaskState, string(managedhub.TaskStateRunning)),
)

func registerTaskCommands() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: wireFleetTask, Handler: handleFleetTask},
	)

	command.RegisterChildBoundary(fleetTaskPath)
	command.RegisterShape([]string{fleetTaskPath}, command.ShapeTab)
	command.RegisterAddressFields([]string{fleetTaskPath})
	command.RegisterColumns([]string{fleetTaskPath},
		command.ColumnOrder{
			colAlarmTotal, "running", colTaskCounts, colTaskTruncated, colAlarmDegraded, colAlarmDegradedReason, "tasks",
		},
		command.ColumnOrder{
			colAlarmID, pipeOpKind, "kind-label", pipeOpTaskState, pipeOpActor, "node", colAlarmSummary, colTaskReason,
			"tool-id", leafRelayCommand, "command-note", "label-masked", "label-truncated",
			"can-cancel", "can-retry", colFleetDevices, colTaskRetryOf,
			"partial", "queued", colTaskCounts, colTaskStartedAt, colTaskUpdatedAt, colTaskEndedAt, colTaskNotSaved,
		},
		command.ColumnOrder{
			colAlarmID, pipeOpKind, "kind-label", pipeOpTaskState, pipeOpActor, "node", colAlarmSummary, colTaskReason,
			"tool-id", leafRelayCommand, "command-note", "label-masked", "label-truncated",
			"can-cancel", "can-retry", colFleetDevices, colTaskRetryOf,
			"partial", "queued", colTaskCounts, colTaskStartedAt, colTaskUpdatedAt, colTaskEndedAt, colTaskNotSaved,
			colTaskTruncated, colAlarmDegraded, colAlarmDegradedReason,
			"results-total", colAlarmHasMore, pipeOpCursor, "results",
		},
		command.ColumnOrder{
			pipeOpDevice, pipeOpTaskState, colTaskReason, "answer", "answer-note", "answer-truncated", "answer-dropped",
			"wanted-version", "ack-version", "writer", "replaced-by-task", "duration-ms",
			colTaskStartedAt, colTaskUpdatedAt, colTaskEndedAt, colTaskNotSaved, "audit-ids",
		},
	)
	command.RegisterPipeFilters([]string{fleetTaskPath},
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Narrow fleet tasks by actor, cursor, device, id, kind, or state",
			Argument:    command.ArgText,
			Keys:        fleetTaskLimitKeys.names(),
			KeyKinds:    fleetTaskLimitKeys.kinds(),
		},
	)
	command.RegisterDefaultSelector([]string{fleetTaskPath}, command.SelectByKey(pipeOpTaskID))
	registerTaskActionCommands()
}

func handleFleetTask(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	query, refusal := parseTaskPipeQuery(validated.PipeOperations())
	if refusal != nil {
		return refusal, nil
	}

	store, queuedSet, err := managedhub.ManagedTasks()
	if err != nil {
		return taskQueryRefusal(fleetTaskPath, err), nil
	}

	scope := managedhub.ResolveFleetDeviceScope(ctx)
	if query.ID != "" {
		return handleFleetTaskDetail(ctx, store, queuedSet, scope, store.ListStatus(), query), nil
	}

	// The rights are judged first, because the store selects while it is locked.
	visible := make(map[string]bool)
	for device := range store.TargetDevices() {
		if scope.AllowsDevice(device) {
			visible[device] = true
		}
	}
	listRes := store.ListSelectedTasks(managedhub.FleetTaskFilter{
		Visible: visible, Kind: query.Kind, Device: query.Device,
	})
	rows := make([]fleetTaskRow, 0, len(listRes.Tasks))
	var stateCounts fleetTaskStateCounts
	for i := range listRes.Tasks {
		projected, ok := projectTaskRowForScope(ctx, store, &listRes.Tasks[i], queuedSet, scope, query)
		if !ok {
			continue
		}
		rows = append(rows, projected.row)
		stateCounts.add(projected.derivedState)
	}

	doc := fleetTaskListDoc{
		Total:          len(rows),
		Running:        stateCounts.Running,
		Counts:         stateCounts,
		Truncated:      listRes.Truncated,
		Degraded:       listRes.Degraded,
		DegradedReason: listRes.DegradedReason,
		Tasks:          rows,
	}
	return plugin.NewResponse(plugin.StatusDone, doc), nil
}

func handleFleetTaskDetail(
	cmdCtx *plugindispatch.CommandContext,
	store *managedhub.ManagedTaskStore,
	queuedSet map[string]struct{},
	scope managedhub.FleetDeviceScope,
	listRes managedhub.FleetTaskListResult,
	query fleetTaskQuery,
) *plugin.Response {
	task, err := store.GetTask(query.ID)
	if err != nil {
		return unknownFleetTaskRefusal(query.ID)
	}

	// Filter only by readable targets before evaluating extra filters so an
	// unreadable task gives the exact same unknown-task refusal.
	projected, ok := projectTaskForScope(cmdCtx, store, &task, queuedSet, scope)
	if !ok {
		return unknownFleetTaskRefusal(query.ID)
	}

	offset := 0
	if query.Cursor != "" {
		parsedOffset, cursorErr := decodeTaskCursor(query.Cursor, query.ID, len(projected.visible))
		if cursorErr != nil {
			return taskQueryRefusal(fleetTaskPath, cursorErr)
		}
		offset = parsedOffset
	}

	if !matchesTaskQuery(&projected, query) {
		return plugin.NewResponse(plugin.StatusDone, fleetTaskListDoc{
			Truncated:      listRes.Truncated,
			Degraded:       listRes.Degraded,
			DegradedReason: listRes.DegradedReason,
			Tasks:          []fleetTaskRow{},
		})
	}

	kindSpec, knownKind := store.LookupKind(task.Kind)
	visibility := managedhub.TaskAnswerVisibilityUnspecified
	if knownKind {
		visibility = kindSpec.AnswerVisibility
	}

	totalResults := len(projected.visible)
	end := min(offset+fleetTaskPageMax, totalResults)
	pageSlice := projected.visible[offset:end]
	auditIDs := collectTaskAuditIDs(scope, task.ID)
	results := make([]fleetTaskTargetRow, 0, len(pageSlice))
	for _, target := range pageSlice {
		row := buildTaskTargetRow(task.IsPush, visibility, scope, target)
		if ids := auditIDs[target.Device]; len(ids) > 0 {
			row.AuditIDs = ids
		}
		results = append(results, row)
	}

	hasMore := end < totalResults
	nextCursor := ""
	if hasMore {
		nextCursor = encodeTaskCursor(taskCursorPayload{
			TaskID: task.ID,
			Offset: end,
		})
	}

	doc := fleetTaskDetailDoc{
		fleetTaskRow:   projected.row,
		Truncated:      listRes.Truncated,
		Degraded:       listRes.Degraded,
		DegradedReason: listRes.DegradedReason,
		ResultsTotal:   totalResults,
		HasMore:        hasMore,
		Cursor:         nextCursor,
		Results:        results,
	}
	return plugin.NewResponse(plugin.StatusDone, doc)
}

type projectedFleetTask struct {
	row          fleetTaskRow
	visible      []*managedhub.FleetTaskTarget
	derivedState managedhub.FleetTaskState
}

func projectTaskRowForScope(
	cmdCtx *plugindispatch.CommandContext,
	store *managedhub.ManagedTaskStore,
	task *managedhub.FleetTask,
	queuedSet map[string]struct{},
	scope managedhub.FleetDeviceScope,
	query fleetTaskQuery,
) (projectedFleetTask, bool) {
	projected, ok := projectTaskForScope(cmdCtx, store, task, queuedSet, scope)
	if !ok {
		return projectedFleetTask{}, false
	}
	if !matchesTaskQuery(&projected, query) {
		return projectedFleetTask{}, false
	}
	return projected, true
}

func matchesTaskQuery(projected *projectedFleetTask, query fleetTaskQuery) bool {
	if query.State != "" {
		if projected.row.State != query.State {
			return false
		}
	}
	if query.Kind != "" {
		if projected.row.Kind != query.Kind {
			return false
		}
	}
	if query.Actor != "" {
		if projected.row.Actor != query.Actor {
			return false
		}
	}
	if query.Device != "" {
		found := false
		for _, target := range projected.visible {
			if target.Device == query.Device {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func projectTaskForScope(
	cmdCtx *plugindispatch.CommandContext,
	store *managedhub.ManagedTaskStore,
	task *managedhub.FleetTask,
	queuedSet map[string]struct{},
	scope managedhub.FleetDeviceScope,
) (projectedFleetTask, bool) {
	visible := make([]*managedhub.FleetTaskTarget, 0, len(task.Targets))
	for _, target := range task.Targets {
		if scope.AllowsDevice(target.Device) {
			visible = append(visible, target)
		}
	}
	if len(visible) == 0 {
		return projectedFleetTask{}, false
	}
	devices := make([]string, len(visible))
	for i, target := range visible {
		devices[i] = target.Device
	}

	var counts managedhub.FleetTaskTargetCounts
	var skippedOrReplacedReason string
	var startedAt, updatedAt, endedAt time.Time
	queued := 0
	notSaved := task.NotSaved

	for _, target := range visible {
		countTargetState(&counts, target.State, target.Reason, &skippedOrReplacedReason)
		if task.IsPush {
			if target.State == managedhub.TaskTargetPending {
				if _, inQueue := queuedSet[target.Device]; inQueue {
					queued++
				}
			}
		}
		if target.NotSaved {
			notSaved = true
		}
		if !target.StartedAt.IsZero() {
			if startedAt.IsZero() || target.StartedAt.Before(startedAt) {
				startedAt = target.StartedAt
			}
		}
		if !target.UpdatedAt.IsZero() {
			if target.UpdatedAt.After(updatedAt) {
				updatedAt = target.UpdatedAt
			}
		}
		if !target.EndedAt.IsZero() {
			if endedAt.IsZero() || target.EndedAt.After(endedAt) {
				endedAt = target.EndedAt
			}
		}
	}

	counts.Total = counts.Pending + counts.Running + counts.Waiting +
		counts.Succeeded + counts.Failed + counts.Unknown +
		counts.Replaced + counts.Skipped + counts.Canceled
	counts.Finished = counts.Succeeded + counts.Failed + counts.Unknown +
		counts.Replaced + counts.Skipped + counts.Canceled

	derivedState, derivedReason := managedhub.DeriveTaskState(
		task.InterruptedOnRestart,
		task.CanceledByOperator,
		counts,
		skippedOrReplacedReason,
	)

	partial := len(visible) < len(task.Targets)
	if task.DroppedCounts.Total() > 0 {
		partial = true
	}

	node := task.Node
	if partial {
		node = ""
	}

	actor := task.Actor
	if task.IsPush {
		actor = derivePushActor(visible)
	}

	reason := task.Reason
	if derivedReason != "" {
		reason = derivedReason
	}

	commandLine := ""
	commandNote := ""
	labelMasked := false
	labelTruncated := false
	summary := task.Summary
	if task.Kind == managedhub.TaskKindRelayedCommand {
		if hasAnyRelayRead(visible, scope) {
			commandLine = task.LabelLine
			if commandLine != "" {
				summary += ": " + commandLine
			}
			labelMasked = task.LabelMasked
			labelTruncated = task.LabelTruncated
		} else {
			commandNote = taskRelayCommandHiddenNote
			summary = taskRelayCommandHiddenNote
		}
	}

	if startedAt.IsZero() {
		startedAt = task.StartedAt
	}
	if updatedAt.IsZero() {
		updatedAt = task.UpdatedAt
	}
	if derivedState.IsActive() {
		endedAt = time.Time{}
	}
	if derivedState == managedhub.TaskStateWaiting {
		endedAt = time.Time{}
	}

	kindLabel, canCancel, canRetry := taskKindMetadata(cmdCtx, scope, store, task, visible, derivedState, counts.Failed+counts.Unknown)

	row := fleetTaskRow{
		ID:             task.ID,
		Kind:           task.Kind,
		KindLabel:      kindLabel,
		State:          string(derivedState),
		Actor:          actor,
		Node:           node,
		Summary:        summary,
		Reason:         reason,
		ToolID:         task.ToolID,
		Command:        commandLine,
		CommandNote:    commandNote,
		LabelMasked:    labelMasked,
		LabelTruncated: labelTruncated,
		CanCancel:      canCancel,
		CanRetry:       canRetry,
		Devices:        devices,
		RetryOf:        task.RetryOf,
		Partial:        partial,
		Queued:         queued,
		Counts: fleetTaskRowCounts{
			Total:     counts.Total,
			Pending:   counts.Pending,
			Running:   counts.Running,
			Waiting:   counts.Waiting,
			Succeeded: counts.Succeeded,
			Failed:    counts.Failed,
			Canceled:  counts.Canceled,
			Unknown:   counts.Unknown,
			Replaced:  counts.Replaced,
			Skipped:   counts.Skipped,
			Finished:  counts.Finished,
		},
		StartedAt: deviceTime(startedAt),
		UpdatedAt: deviceTime(updatedAt),
		EndedAt:   deviceTime(endedAt),
		NotSaved:  notSaved,
	}

	return projectedFleetTask{
		row:          row,
		visible:      visible,
		derivedState: derivedState,
	}, true
}

func taskKindMetadata(
	cmdCtx *plugindispatch.CommandContext,
	scope managedhub.FleetDeviceScope,
	store *managedhub.ManagedTaskStore,
	task *managedhub.FleetTask,
	visible []*managedhub.FleetTaskTarget,
	derivedState managedhub.FleetTaskState,
	retryableCount int,
) (kindLabel string, canCancel, canRetry bool) {
	kindLabel = task.Kind
	if store == nil {
		return kindLabel, false, false
	}
	spec, known := store.LookupKind(task.Kind)
	if !known {
		return kindLabel, false, false
	}
	if spec.Label != "" {
		kindLabel = spec.Label
	}
	active := derivedState.IsActive()
	canCancel = spec.CanCancel
	if !active {
		canCancel = false
	}
	canRetry = taskCanRetry(cmdCtx, scope, spec, task, visible, active, retryableCount)
	return kindLabel, canCancel, canRetry
}

func taskCanRetry(
	cmdCtx *plugindispatch.CommandContext,
	scope managedhub.FleetDeviceScope,
	spec managedhub.FleetTaskKindSpec,
	task *managedhub.FleetTask,
	visible []*managedhub.FleetTaskTarget,
	active bool,
	retryableCount int,
) bool {
	if !spec.CanRetry {
		return false
	}
	if active {
		return false
	}
	if retryableCount <= 0 {
		return false
	}
	toolCmd := ""
	switch task.Kind {
	case managedhub.TaskKindRelayedCommand:
		if task.LabelMasked {
			return false
		}
		if task.LabelTruncated {
			return false
		}
		toolCmd = task.LabelLine
	case managedhub.TaskKindDiagnosticRun:
		if lookupDiagnosticToolCommandFn == nil {
			return false
		}
		var ok bool
		toolCmd, ok = lookupDiagnosticToolCommandFn(task.ToolID)
		if !ok {
			return false
		}
	}

	return canRetryAnyVisibleTarget(cmdCtx, scope, task, visible, toolCmd)
}

func canRetryAnyVisibleTarget(
	cmdCtx *plugindispatch.CommandContext,
	scope managedhub.FleetDeviceScope,
	task *managedhub.FleetTask,
	visible []*managedhub.FleetTaskTarget,
	toolCmd string,
) bool {
	for _, target := range visible {
		if !target.State.IsRetryable() {
			continue
		}
		if canRetryVisibleTarget(cmdCtx, scope, task, target.Device, toolCmd) {
			return true
		}
	}
	return false
}

func canRetryVisibleTarget(
	cmdCtx *plugindispatch.CommandContext,
	scope managedhub.FleetDeviceScope,
	task *managedhub.FleetTask,
	device string,
	toolCmd string,
) bool {
	switch task.Kind {
	case managedhub.TaskKindConfigPush:
		return authorizeLocalForTaskShow(cmdCtx, "config", []string{"set", managedhub.ClientConfigKey(device)})
	case managedhub.TaskKindDivergenceResolution:
		switch task.DivergenceAction {
		case managedhub.DivergenceActionRevert:
			return authorizeLocalForTaskShow(cmdCtx, "request", []string{
				taskScopeFleetWord, "divergence", leafDivergenceName, device, "revert",
				leafDivergenceVersion, task.DivergenceDeviceVersion, leafDivergenceHubVersion, task.DivergenceHubVersion,
			})
		case managedhub.DivergenceActionAdopt:
			return authorizeLocalForTaskShow(cmdCtx, "update", []string{
				taskScopeFleetWord, "divergence", leafDivergenceName, device, "adopt",
				leafDivergenceVersion, task.DivergenceDeviceVersion,
			})
		default:
			return false
		}
	case managedhub.TaskKindRelayedCommand, managedhub.TaskKindDiagnosticRun:
		if !scope.AllowsRelayClass(device, managedhub.FleetRelayClassRead) {
			return false
		}
		return authorizeLocalForTaskShow(cmdCtx, "request", []string{
			taskScopeFleetWord, leafRelayCommand, "device", device, "run", toolCmd,
		})
	default:
		return true
	}
}

func authorizeLocalForTaskShow(cmdCtx *plugindispatch.CommandContext, cmd string, args []string) bool {
	if cmdCtx == nil {
		return false
	}
	auth, username, ok := cmdCtx.FleetScopeAuth()
	if !ok {
		return false
	}
	// refuse-by-default: guards authorizeLocalForTaskShow -- explicit no-RBAC installs run with nil authorizer.
	if auth == nil {
		return true
	}
	allowed, supported := aaa.AuthorizeLocalScope(auth, username, cmd, args, false)
	if supported {
		return allowed
	}
	// Remote-only authorizers (such as TACACS+ without local profiles) draw Retry and verify on POST.
	return true
}

func countTargetState(
	counts *managedhub.FleetTaskTargetCounts,
	state managedhub.FleetTaskTargetState,
	reason string,
	skippedOrReplacedReason *string,
) {
	switch state {
	case managedhub.TaskTargetPending:
		counts.Pending++
	case managedhub.TaskTargetRunning:
		counts.Running++
	case managedhub.TaskTargetWaiting:
		counts.Waiting++
	case managedhub.TaskTargetSucceeded:
		counts.Succeeded++
	case managedhub.TaskTargetFailed:
		counts.Failed++
	case managedhub.TaskTargetUnknown:
		counts.Unknown++
	case managedhub.TaskTargetReplaced:
		counts.Replaced++
		if *skippedOrReplacedReason == "" && reason != "" {
			*skippedOrReplacedReason = reason
		}
	case managedhub.TaskTargetSkipped:
		counts.Skipped++
		if *skippedOrReplacedReason == "" && reason != "" {
			*skippedOrReplacedReason = reason
		}
	case managedhub.TaskTargetCanceled:
		counts.Canceled++
		if *skippedOrReplacedReason == "" && reason != "" {
			*skippedOrReplacedReason = reason
		}
	}
}

func derivePushActor(targets []*managedhub.FleetTaskTarget) string {
	firstSet := false
	first := ""
	for _, target := range targets {
		w := target.Writer
		if !firstSet {
			first = w
			firstSet = true
			continue
		}
		if w != first {
			return taskActorSeveral
		}
	}
	if first == "" {
		return taskActorHub
	}
	return first
}

func hasAnyRelayRead(targets []*managedhub.FleetTaskTarget, scope managedhub.FleetDeviceScope) bool {
	for _, target := range targets {
		if scope.AllowsRelayClass(target.Device, managedhub.FleetRelayClassRead) {
			return true
		}
	}
	return false
}

func buildTaskTargetRow(
	isPush bool,
	visibility managedhub.FleetTaskAnswerVisibility,
	scope managedhub.FleetDeviceScope,
	target *managedhub.FleetTaskTarget,
) fleetTaskTargetRow {
	row := fleetTaskTargetRow{
		Device:         target.Device,
		State:          string(target.State),
		Reason:         target.Reason,
		WantedVersion:  target.WantedVersion,
		AckVersion:     target.AckVersion,
		ReplacedByTask: target.ReplacedByTask,
		StartedAt:      deviceTime(target.StartedAt),
		UpdatedAt:      deviceTime(target.UpdatedAt),
		EndedAt:        deviceTime(target.EndedAt),
		NotSaved:       target.NotSaved,
	}
	if !target.StartedAt.IsZero() && !target.EndedAt.IsZero() {
		if d := target.EndedAt.Sub(target.StartedAt); d >= 0 {
			row.DurationMS = d.Milliseconds()
		}
	}
	if isPush {
		if target.Writer == "" {
			row.Writer = taskActorHub
		} else {
			row.Writer = target.Writer
		}
	}

	switch visibility {
	case managedhub.TaskAnswerVisibilityDeviceReader:
		row.Answer = target.Answer
		row.AnswerTruncated = target.AnswerTruncated
		row.AnswerDropped = target.AnswerDropped
	case managedhub.TaskAnswerVisibilityRelayRead:
		if scope.AllowsRelayClass(target.Device, managedhub.FleetRelayClassRead) {
			row.Answer = target.Answer
			row.AnswerTruncated = target.AnswerTruncated
			row.AnswerDropped = target.AnswerDropped
		} else {
			row.AnswerNote = taskRelayAnswerHiddenNote
			if !hubWroteRelayReason(target.State) {
				row.Reason = ""
			}
		}
	case managedhub.TaskAnswerVisibilityUnspecified:
		row.AnswerNote = taskUnspecifiedAnswerNote
		row.Reason = ""
	}
	return row
}

// hubWroteRelayReason reports whether the reason of a relay target in state can
// only be a text of the hub. A relay execution ends a target as succeeded or
// failed, with the text of the device or of the hub, and the store does not keep
// which. Only the task store itself writes the other states.
func hubWroteRelayReason(state managedhub.FleetTaskTargetState) bool {
	switch state {
	case managedhub.TaskTargetPending, managedhub.TaskTargetRunning, managedhub.TaskTargetWaiting,
		managedhub.TaskTargetUnknown, managedhub.TaskTargetReplaced, managedhub.TaskTargetSkipped,
		managedhub.TaskTargetCanceled:
		return true
	case managedhub.TaskTargetSucceeded, managedhub.TaskTargetFailed:
		return false
	}
	return false
}

func parseTaskPipeQuery(ops []command.PipeOperation) (fleetTaskQuery, *plugin.Response) {
	var query fleetTaskQuery
	for _, op := range ops {
		if !strings.EqualFold(op.Name, pipeOpLimit) {
			return fleetTaskQuery{}, plugin.OperatorErrorResponse(opererr.New(
				"unknown fleet task pipe operation "+op.Name,
				"show fleet task supports | limit (actor, cursor, device, id, kind, state) filters",
				fleetTaskPath+" | "+pipeOpLimit+" "+pipeOpKind+" "+managedhub.TaskKindConfigPush,
			))
		}
		if refusal := applyTaskLimit(&query, op.Args); refusal != nil {
			return fleetTaskQuery{}, refusal
		}
	}
	if query.Cursor != "" {
		if query.ID == "" {
			return fleetTaskQuery{}, plugin.OperatorErrorResponse(opererr.New(
				fleetTaskPath+": limit cursor requires limit id",
				"a task cursor pages only a single task's result rows",
				fleetTaskPath+" "+taskIDExample,
			))
		}
	}
	return query, nil
}

func applyTaskLimit(query *fleetTaskQuery, args []string) *plugin.Response {
	key, raw, refusal := requireKeyedPipeArg(fleetTaskPath, args, fleetTaskLimitKeys)
	if refusal != nil {
		return refusal
	}
	switch key {
	case pipeOpTaskID:
		return setTaskFilter(&query.ID, pipeOpTaskID, raw)
	case pipeOpTaskState:
		return setTaskFilter(&query.State, pipeOpTaskState, raw)
	case pipeOpKind:
		return setTaskFilter(&query.Kind, pipeOpKind, raw)
	case pipeOpActor:
		return setTaskFilter(&query.Actor, pipeOpActor, raw)
	case pipeOpDevice:
		return setTaskFilter(&query.Device, pipeOpDevice, raw)
	case pipeOpCursor:
		if query.Cursor != "" {
			return plugin.OperatorErrorResponse(opererr.New(
				"cannot specify cursor more than once",
				"a fleet task query continues from a single page cursor",
				fleetTaskPath+" "+taskIDExample,
			))
		}
		query.Cursor = raw
	default:
		return plugin.OperatorErrorResponse(opererr.New(
			fleetTaskPath+": unknown limit key "+key,
			"show fleet task supports limit keys actor, cursor, device, id, kind, and state",
			fleetTaskPath+" | "+pipeOpLimit+" "+pipeOpKind+" "+managedhub.TaskKindConfigPush,
		))
	}
	return nil
}

func setTaskFilter(dst *string, name, val string) *plugin.Response {
	if *dst != "" && *dst != val {
		var what, why, fix textbuf.Buffer
		what.Str("conflicting fleet task ").Str(name).Str(" filters ").Str(*dst).Str(" and ").Str(val)
		why.Str(fleetTaskPath).Str(" accepts one ").Str(name).Str(" filter")
		fix.Str(fleetTaskPath).Str(" | ").Str(pipeOpLimit).Byte(' ').Str(name).Byte(' ').Str(val)
		return plugin.OperatorErrorResponse(opererr.New(what.String(), why.String(), fix.String()))
	}
	*dst = val
	return nil
}

func encodeTaskCursor(payload taskCursorPayload) string {
	raw, err := json.Marshal(payload)
	if err != nil {
		panic("BUG: managed: encode task cursor: " + err.Error())
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeTaskCursor(rawCursor, taskID string, totalResults int) (int, error) {
	const restartFix = "restart the task query without a cursor"
	if len(rawCursor) > taskCursorBytesMax {
		return 0, opererr.New(
			"invalid fleet task cursor",
			"the cursor exceeds the maximum length",
			restartFix,
		)
	}
	decoded, err := base64.RawURLEncoding.DecodeString(rawCursor)
	if err != nil {
		return 0, opererr.New(
			"invalid fleet task cursor",
			"the cursor is not valid base64url",
			restartFix,
		)
	}
	var payload taskCursorPayload
	dec := json.NewDecoder(strings.NewReader(string(decoded)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&payload); err != nil {
		return 0, opererr.New(
			"invalid fleet task cursor",
			"the cursor payload could not be decoded",
			restartFix,
		)
	}
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		return 0, opererr.New(
			"invalid fleet task cursor",
			"the cursor payload contains unexpected trailing data",
			restartFix,
		)
	}
	if payload.TaskID != taskID {
		return 0, opererr.New(
			"invalid fleet task cursor",
			"the cursor belongs to a different fleet task",
			restartFix,
		)
	}
	if payload.Offset <= 0 {
		return 0, opererr.New(
			"invalid fleet task cursor offset",
			"the cursor offset must be positive",
			restartFix,
		)
	}
	if payload.Offset >= totalResults {
		return 0, opererr.New(
			"invalid fleet task cursor offset",
			"the cursor offset lies past the end of readable results",
			restartFix,
		)
	}
	return payload.Offset, nil
}

func collectTaskAuditIDs(scope managedhub.FleetDeviceScope, taskID string) map[string][]string {
	entries, err := managedhub.ManagedAuditQuery(scope, managedhub.FleetAuditQuery{Task: taskID})
	// refuse-by-default: guards handleFleetTaskDetail -- unreadable audit retention leaves task detail readable without linked audit IDs
	if err != nil {
		return nil
	}
	if len(entries) == 0 {
		return nil
	}
	out := make(map[string][]string)
	for i := range entries {
		entry := &entries[i]
		if entry.Device == "" {
			continue
		}
		var tb textbuf.Buffer
		tb.Uint(entry.Seq)
		out[entry.Device] = append(out[entry.Device], tb.String())
	}
	return out
}

func unknownFleetTaskRefusal(taskID string) *plugin.Response {
	return plugin.OperatorErrorResponse(opererr.New(
		"unknown fleet task "+taskID,
		"the hub holds no retained fleet task with this identifier",
		fleetTaskPath,
	))
}

func taskQueryRefusal(path string, cause error) *plugin.Response {
	if opErr, ok := errors.AsType[*opererr.Error](cause); ok {
		return plugin.OperatorErrorResponse(opErr)
	}
	if errors.Is(cause, managedhub.ErrManagedNotServing) {
		return plugin.OperatorErrorResponse(opererr.Wrap(cause,
			path+": unable to read fleet tasks",
			"the hub is not serving managed devices",
			exampleShowDoctor,
		))
	}
	return plugin.OperatorErrorResponse(opererr.Wrap(cause,
		path+": unable to read fleet tasks",
		"the hub could not answer the fleet task query",
		exampleShowDoctor,
	))
}
