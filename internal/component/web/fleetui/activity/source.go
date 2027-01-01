// Design: docs/architecture/fleet-interface.md -- the hub-backed ActivityPart for alarms, alarm history, and tasks
// Related: register.go -- registers this part at init
// Related: ../source_activity.go -- the fleetui.ActivityPart contract
//
// Package activity implements fleetui.ActivityPart against the hub's own
// operational commands (show fleet alarm, show fleet alarm history, show fleet
// task, request fleet task cancel/retry, and request fleet tool run). It holds
// no account and no dispatcher: every call reads the caller's Viewer from ctx
// and dispatches as that identity.

package activity

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/web/fleetui"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	alarmsCommand       = "show fleet alarm"
	alarmHistoryCommand = "show fleet alarm history | limit name "
	tasksCommand        = "show fleet task"
	taskCommandPrefix   = "show fleet task | limit id "
	taskCancelPrefix    = "request fleet task id "
	toolRunPrefix       = "request fleet tool id "
	doctorFix           = "ze show doctor"
)

// Part is the live hub ActivityPart. It holds no state and no credentials, so
// it is safe for concurrent use across independent viewer requests.
type Part struct{}

// New answers a live hub ActivityPart.
func New() Part {
	return Part{}
}

type activityViewer interface {
	Identity() plugin.CallerIdentity
	Dispatch(ctx context.Context, line string) (*plugin.Response, error)
}

// Alarms answers one page of open alarms at cursor, at most fleetui.AlarmsMax
// rows and snapshot totals.
func (Part) Alarms(ctx context.Context, cursor string) (fleetui.AlarmPage, error) {
	viewer, err := fleetui.ViewerOf(ctx)
	if err != nil {
		return fleetui.AlarmPage{}, err
	}

	return alarmsFor(ctx, viewer, cursor)
}

// AlarmHistory answers the alarms that opened on device over the retention period.
func (Part) AlarmHistory(ctx context.Context, device string) (fleetui.AlarmHistory, error) {
	viewer, err := fleetui.ViewerOf(ctx)
	if err != nil {
		return fleetui.AlarmHistory{}, err
	}

	return alarmHistoryFor(ctx, viewer, device)
}

// Tasks answers every task the hub keeps, bounded by fleetui.TasksMax.
func (Part) Tasks(ctx context.Context) (fleetui.TasksAnswer, error) {
	viewer, err := fleetui.ViewerOf(ctx)
	if err != nil {
		return fleetui.TasksAnswer{}, err
	}

	return tasksFor(ctx, viewer)
}

// Task answers one task with one page of its per-device results.
func (Part) Task(ctx context.Context, id, cursor string) (fleetui.TaskDetail, error) {
	viewer, err := fleetui.ViewerOf(ctx)
	if err != nil {
		return fleetui.TaskDetail{}, err
	}

	return taskFor(ctx, viewer, id, cursor)
}

// CanCancelTask reports whether the viewer may cancel tasks per local profiles.
func (Part) CanCancelTask(ctx context.Context) (bool, error) {
	viewer, err := fleetui.ViewerOf(ctx)
	if err != nil {
		return false, err
	}

	return mayRunTaskAction(viewer.Identity(), "fleet", "task", "id", "task-1", "cancel"), nil
}

// CancelTask stops outstanding work for a cancellable task and returns it.
func (Part) CancelTask(ctx context.Context, id string) (fleetui.Task, error) {
	viewer, err := fleetui.ViewerOf(ctx)
	if err != nil {
		return fleetui.Task{}, err
	}

	return cancelTaskFor(ctx, viewer, id)
}

// CanRetryTask reports whether the viewer may retry tasks per local profiles.
func (Part) CanRetryTask(ctx context.Context) (bool, error) {
	viewer, err := fleetui.ViewerOf(ctx)
	if err != nil {
		return false, err
	}

	return mayRunTaskAction(viewer.Identity(), "fleet", "task", "id", "task-1", "retry"), nil
}

// RetryTask starts a child task over failed targets and returns it.
func (Part) RetryTask(ctx context.Context, id string) (fleetui.TaskActionResult, error) {
	viewer, err := fleetui.ViewerOf(ctx)
	if err != nil {
		return fleetui.TaskActionResult{}, err
	}

	return retryTaskFor(ctx, viewer, id)
}

// DiagnosticTools answers the read-only diagnostic tools the viewer may run.
func (Part) DiagnosticTools(ctx context.Context) ([]fleetui.DiagnosticTool, error) {
	viewer, err := fleetui.ViewerOf(ctx)
	if err != nil {
		return nil, err
	}

	schema, err := config.YANGSchema()
	if err != nil {
		return nil, err
	}

	return diagnosticToolsFromSchema(schema, viewer.Identity()), nil
}

type schemaChildLister interface {
	Children() []string
	Get(string) config.Node
}

func isDeviceWideRelatedClass(class config.RelatedClass) bool {
	return class == config.RelatedClassInspect || class == config.RelatedClassDiagnose
}

func diagnosticToolsFromSchema(root schemaChildLister, identity plugin.CallerIdentity) []fleetui.DiagnosticTool {
	if root == nil {
		return nil
	}
	byID := make(map[string]fleetui.DiagnosticTool)
	conflicted := make(map[string]struct{})
	visitDiagnosticSchemaChildren(root, byID, conflicted)

	for id := range conflicted {
		delete(byID, id)
	}

	tools := make([]fleetui.DiagnosticTool, 0, len(byID))
	for _, tool := range byID {
		if !mayRunTaskAction(identity, "fleet", "tool", "id", tool.ID, "run") {
			continue
		}
		tools = append(tools, tool)
	}
	slices.SortFunc(tools, func(a, b fleetui.DiagnosticTool) int {
		return strings.Compare(a.ID, b.ID)
	})

	return tools
}

func visitDiagnosticSchemaChildren(
	lister schemaChildLister,
	byID map[string]fleetui.DiagnosticTool,
	conflicted map[string]struct{},
) {
	if lister == nil {
		return
	}
	names := slices.Clone(lister.Children())
	slices.Sort(names)
	for _, name := range names {
		child := lister.Get(name)
		if child == nil {
			continue
		}
		visitDiagnosticSchemaNode(child, byID, conflicted)
	}
}

func visitDiagnosticSchemaNode(
	node config.Node,
	byID map[string]fleetui.DiagnosticTool,
	conflicted map[string]struct{},
) {
	switch typed := node.(type) {
	case *config.ContainerNode:
		recordDiagnosticRelatedTools(typed.Related, byID, conflicted)
		visitDiagnosticSchemaChildren(typed, byID, conflicted)
	case *config.ListNode:
		recordDiagnosticRelatedTools(typed.Related, byID, conflicted)
		visitDiagnosticSchemaChildren(typed, byID, conflicted)
	case *config.LeafNode:
		recordDiagnosticRelatedTools(typed.Related, byID, conflicted)
	}
}

func recordDiagnosticRelatedTools(
	related []*config.RelatedTool,
	byID map[string]fleetui.DiagnosticTool,
	conflicted map[string]struct{},
) {
	for _, rt := range related {
		if rt == nil {
			continue
		}
		if !isDeviceWideRelatedClass(rt.Class) {
			continue
		}
		if strings.Contains(rt.Command, "${") {
			continue
		}
		if _, isConflict := conflicted[rt.ID]; isConflict {
			continue
		}
		if existing, exists := byID[rt.ID]; exists {
			if existing.Command != rt.Command {
				conflicted[rt.ID] = struct{}{}
			}
			continue
		}
		label := rt.Label
		if label == "" {
			label = rt.ID
		}
		byID[rt.ID] = fleetui.DiagnosticTool{
			ID:      rt.ID,
			Label:   label,
			Command: rt.Command,
		}
	}
}

// RunDiagnostic starts a diagnostic tool task over devices and returns it.
func (Part) RunDiagnostic(ctx context.Context, tool string, devices []string) (fleetui.Task, error) {
	viewer, err := fleetui.ViewerOf(ctx)
	if err != nil {
		return fleetui.Task{}, err
	}

	return runDiagnosticFor(ctx, viewer, tool, devices)
}

func mayRunTaskAction(identity plugin.CallerIdentity, args ...string) bool {
	if identity.Authorizer == nil {
		return true
	}
	allowed, supported := aaa.AuthorizeLocalScope(identity.Authorizer, identity.Username, "request", args, false)
	if supported {
		return allowed
	}

	return true
}

type alarmRowWire struct {
	ID           string    `json:"id"`
	Kind         string    `json:"kind"`
	Severity     string    `json:"severity"`
	Scope        string    `json:"scope"`
	Device       string    `json:"device"`
	Subject      string    `json:"subject"`
	Summary      string    `json:"summary"`
	Detail       string    `json:"detail"`
	Since        time.Time `json:"since"`
	HiddenBehind string    `json:"hidden-behind"`
}

type alarmCountsWire struct {
	Total         int `json:"total"`
	Critical      int `json:"critical"`
	Warning       int `json:"warning"`
	Informational int `json:"informational"`
	Visible       int `json:"visible"`
	Hidden        int `json:"hidden"`
}

type alarmListWire struct {
	Alarms         []alarmRowWire  `json:"alarms"`
	Total          int             `json:"total"`
	Counts         alarmCountsWire `json:"counts"`
	Cursor         string          `json:"cursor"`
	HasMore        bool            `json:"has-more"`
	Degraded       bool            `json:"degraded"`
	DegradedReason string          `json:"degraded-reason"`
}

type alarmHistoryEventWire struct {
	Kind          string    `json:"kind"`
	Severity      string    `json:"severity"`
	Summary       string    `json:"summary"`
	Opened        time.Time `json:"opened"`
	Cleared       bool      `json:"cleared"`
	ClearedAt     time.Time `json:"cleared-at"`
	Hidden        bool      `json:"hidden"`
	HiddenUnknown bool      `json:"hidden-unknown"`
}

type alarmHistoryWire struct {
	Events         []alarmHistoryEventWire `json:"events"`
	RetainedSince  time.Time               `json:"retained-since"`
	Truncated      bool                    `json:"truncated"`
	Degraded       bool                    `json:"degraded"`
	DegradedReason string                  `json:"degraded-reason"`
}

type taskStateCountsWire struct {
	Pending      int `json:"pending"`
	Running      int `json:"running"`
	Waiting      int `json:"waiting"`
	Succeeded    int `json:"succeeded"`
	Failed       int `json:"failed"`
	Canceled     int `json:"canceled"`
	PartlyFailed int `json:"partly-failed"`
}

type taskRowCountsWire struct {
	Failed   int `json:"failed"`
	Unknown  int `json:"unknown"`
	Waiting  int `json:"waiting"`
	Finished int `json:"finished"`
}

type taskRowWire struct {
	ID             string            `json:"id"`
	Kind           string            `json:"kind"`
	KindLabel      string            `json:"kind-label"`
	State          string            `json:"state"`
	Actor          string            `json:"actor"`
	Node           string            `json:"node"`
	Summary        string            `json:"summary"`
	LabelMasked    bool              `json:"label-masked"`
	LabelTruncated bool              `json:"label-truncated"`
	CanCancel      bool              `json:"can-cancel"`
	CanRetry       bool              `json:"can-retry"`
	Devices        []string          `json:"devices"`
	RetryOf        string            `json:"retry-of"`
	Partial        bool              `json:"partial"`
	Queued         int               `json:"queued"`
	Counts         taskRowCountsWire `json:"counts"`
	StartedAt      string            `json:"started-at"`
	EndedAt        string            `json:"ended-at"`
}

type taskListWire struct {
	Total          int                 `json:"total"`
	Running        int                 `json:"running"`
	Counts         taskStateCountsWire `json:"counts"`
	Truncated      bool                `json:"truncated"`
	Degraded       bool                `json:"degraded"`
	DegradedReason string              `json:"degraded-reason"`
	Tasks          []taskRowWire       `json:"tasks"`
}

type taskTargetRowWire struct {
	Device          string   `json:"device"`
	State           string   `json:"state"`
	Reason          string   `json:"reason"`
	Answer          string   `json:"answer"`
	AnswerNote      string   `json:"answer-note"`
	AnswerTruncated bool     `json:"answer-truncated"`
	AnswerDropped   bool     `json:"answer-dropped"`
	DurationMS      int64    `json:"duration-ms"`
	AuditIDs        []string `json:"audit-ids"`
	Writer          string   `json:"writer"`
}

type taskDetailWire struct {
	taskRowWire
	ResultsTotal int                 `json:"results-total"`
	HasMore      bool                `json:"has-more"`
	Cursor       string              `json:"cursor"`
	Results      []taskTargetRowWire `json:"results"`
}

type taskCancelWire struct {
	ID      string   `json:"id"`
	State   string   `json:"state"`
	Devices []string `json:"devices"`
}

type taskRetryLeftOutWire struct {
	Device string `json:"device"`
	Reason string `json:"reason"`
}

type taskRetryWire struct {
	ID      string                 `json:"id"`
	RetryOf string                 `json:"retry-of"`
	State   string                 `json:"state"`
	Devices []string               `json:"devices"`
	LeftOut []taskRetryLeftOutWire `json:"left-out"`
}

type toolRunWire struct {
	ID                string   `json:"id"`
	Tool              string   `json:"tool"`
	Command           string   `json:"command"`
	State             string   `json:"state"`
	Targets           int      `json:"targets"`
	Devices           []string `json:"devices"`
	FailedWithoutRead []string `json:"failed-without-read"`
}

func alarmsFor(ctx context.Context, viewer activityViewer, cursor string) (fleetui.AlarmPage, error) {
	line := alarmsCommand
	if cursor != "" {
		line = textbuf.New().Str(alarmsCommand).Str(" | limit cursor ").Str(configtext.QuoteCommandWord(cursor)).Slice()
	}
	text, err := runCommand(ctx, viewer, line)
	if err != nil {
		return fleetui.AlarmPage{}, err
	}

	var doc alarmListWire
	if err := json.Unmarshal([]byte(text), &doc); err != nil {
		return fleetui.AlarmPage{}, answerUnreadable(line, err)
	}
	if doc.Alarms == nil {
		return fleetui.AlarmPage{}, answerUnreadable(line, errors.New("the answer holds no alarm list"))
	}

	alarms := make([]fleetui.Alarm, 0, len(doc.Alarms))
	byID := make(map[string]int, len(doc.Alarms))
	for i := range doc.Alarms {
		row := &doc.Alarms[i]
		sev, ok := fleetui.ParseAlarmSeverity(row.Severity)
		if !ok {
			return fleetui.AlarmPage{}, answerUnreadable(line, errors.New("unknown alarm severity: "+row.Severity))
		}
		alarm := fleetui.Alarm{
			ID:             row.ID,
			Kind:           row.Kind,
			Severity:       sev,
			Device:         row.Device,
			Summary:        row.Summary,
			Detail:         row.Detail,
			Since:          row.Since,
			HiddenBehindID: row.HiddenBehind,
		}
		byID[alarm.ID] = len(alarms)
		alarms = append(alarms, alarm)
	}
	fillCauseDetails(alarms, byID)

	shown := doc.Counts.Visible
	if shown == 0 && doc.Counts.Hidden == 0 {
		shown = doc.Total
	}

	return fleetui.AlarmPage{
		Alarms:         alarms,
		Total:          doc.Total,
		Shown:          shown,
		Hidden:         doc.Counts.Hidden,
		HasMore:        doc.HasMore,
		Cursor:         doc.Cursor,
		Degraded:       doc.Degraded,
		DegradedReason: doc.DegradedReason,
	}, nil
}

func fillCauseDetails(alarms []fleetui.Alarm, byID map[string]int) {
	for i := range alarms {
		if alarms[i].HiddenBehindID == "" {
			continue
		}
		causeIdx, ok := byID[alarms[i].HiddenBehindID]
		if !ok {
			continue
		}
		alarms[i].HiddenBehindKind = alarms[causeIdx].Kind
		alarms[i].HiddenBehindSummary = alarms[causeIdx].Summary
	}
}

func alarmHistoryFor(ctx context.Context, viewer activityViewer, device string) (fleetui.AlarmHistory, error) {
	line := textbuf.New().Str(alarmHistoryCommand).Str(configtext.QuoteCommandWord(device)).Slice()
	text, err := runCommand(ctx, viewer, line)
	if err != nil {
		return fleetui.AlarmHistory{}, err
	}

	var doc alarmHistoryWire
	if err := json.Unmarshal([]byte(text), &doc); err != nil {
		return fleetui.AlarmHistory{}, answerUnreadable(line, err)
	}
	if doc.Events == nil {
		return fleetui.AlarmHistory{}, answerUnreadable(line, errors.New("the answer holds no history event list"))
	}

	limit := min(len(doc.Events), fleetui.AlarmHistoryMax)
	events := make([]fleetui.AlarmEvent, 0, limit)
	for i := range limit {
		row := &doc.Events[i]
		sev, ok := fleetui.ParseAlarmSeverity(row.Severity)
		if !ok {
			return fleetui.AlarmHistory{}, answerUnreadable(line, errors.New("unknown alarm severity: "+row.Severity))
		}
		events = append(events, fleetui.AlarmEvent{
			Kind:      row.Kind,
			Severity:  sev,
			Summary:   row.Summary,
			Opened:    row.Opened,
			Cleared:   row.Cleared,
			ClearedAt: row.ClearedAt,
			Hidden:    historyHiddenState(row.Hidden, row.HiddenUnknown),
		})
	}

	return fleetui.AlarmHistory{
		Events:         events,
		RetainedSince:  doc.RetainedSince,
		Truncated:      doc.Truncated,
		Degraded:       doc.Degraded,
		DegradedReason: doc.DegradedReason,
	}, nil
}

func historyHiddenState(hidden, unknown bool) fleetui.AlarmHiddenState {
	if unknown {
		return fleetui.AlarmHiddenUnknown
	}
	if hidden {
		return fleetui.AlarmHiddenYes
	}

	return fleetui.AlarmHiddenNo
}

func tasksFor(ctx context.Context, viewer activityViewer) (fleetui.TasksAnswer, error) {
	text, err := runCommand(ctx, viewer, tasksCommand)
	if err != nil {
		return fleetui.TasksAnswer{}, err
	}

	var doc taskListWire
	if err := json.Unmarshal([]byte(text), &doc); err != nil {
		return fleetui.TasksAnswer{}, answerUnreadable(tasksCommand, err)
	}
	if doc.Tasks == nil {
		return fleetui.TasksAnswer{}, answerUnreadable(tasksCommand, errors.New("the answer holds no task list"))
	}

	limit := min(len(doc.Tasks), fleetui.TasksMax)
	tasks := make([]fleetui.Task, 0, limit)
	for i := range limit {
		task, err := taskFromWire(tasksCommand, &doc.Tasks[i])
		if err != nil {
			return fleetui.TasksAnswer{}, err
		}
		tasks = append(tasks, task)
	}

	return fleetui.TasksAnswer{
		Tasks:          tasks,
		Total:          doc.Total,
		Running:        doc.Running,
		ByState:        taskCountsMap(doc.Counts),
		Truncated:      doc.Truncated,
		Degraded:       doc.Degraded,
		DegradedReason: doc.DegradedReason,
	}, nil
}

func taskCountsMap(c taskStateCountsWire) map[fleetui.TaskState]int {
	return map[fleetui.TaskState]int{
		fleetui.TaskStatePending:      c.Pending,
		fleetui.TaskStateRunning:      c.Running,
		fleetui.TaskStateWaiting:      c.Waiting,
		fleetui.TaskStateSucceeded:    c.Succeeded,
		fleetui.TaskStateFailed:       c.Failed,
		fleetui.TaskStateCanceled:     c.Canceled,
		fleetui.TaskStatePartlyFailed: c.PartlyFailed,
	}
}

func taskFromWire(line string, row *taskRowWire) (fleetui.Task, error) {
	state, ok := fleetui.ParseTaskState(row.State)
	if !ok {
		return fleetui.Task{}, answerUnreadable(line, errors.New("unknown task state: "+row.State))
	}
	started, err := parseOptionalTime(line, row.StartedAt)
	if err != nil {
		return fleetui.Task{}, err
	}
	ended, err := parseOptionalTime(line, row.EndedAt)
	if err != nil {
		return fleetui.Task{}, err
	}
	kindWords := row.KindLabel
	if kindWords == "" {
		kindWords = row.Kind
	}
	target := row.Node
	if target == "" {
		target = row.Summary
	}

	return fleetui.Task{
		ID:        row.ID,
		Kind:      row.Kind,
		KindWords: kindWords,
		Actor:     row.Actor,
		Target:    target,
		Devices:   slices.Clone(row.Devices),
		State:     state,
		Finished:  row.Counts.Finished,
		Failed:    row.Counts.Failed,
		Unknown:   row.Counts.Unknown,
		Waiting:   row.Counts.Waiting,
		Queued:    row.Queued,
		CanCancel: row.CanCancel,
		CanRetry:  row.CanRetry,
		Partial:   row.Partial,
		RetryOf:   row.RetryOf,
		Started:   started,
		Ended:     ended,
	}, nil
}

func parseOptionalTime(line, raw string) (time.Time, error) {
	if raw == "" {
		return time.Time{}, nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return time.Time{}, answerUnreadable(line, err)
	}

	return parsed, nil
}

func taskFor(ctx context.Context, viewer activityViewer, id, cursor string) (fleetui.TaskDetail, error) {
	buf := textbuf.New().Str(taskCommandPrefix).Str(configtext.QuoteCommandWord(id))
	if cursor != "" {
		buf.Str(" | limit cursor ").Str(configtext.QuoteCommandWord(cursor))
	}
	line := buf.Slice()

	text, err := runCommand(ctx, viewer, line)
	if err != nil {
		return fleetui.TaskDetail{}, err
	}

	var doc taskDetailWire
	if err := json.Unmarshal([]byte(text), &doc); err != nil {
		return fleetui.TaskDetail{}, answerUnreadable(line, err)
	}
	if doc.Results == nil {
		return fleetui.TaskDetail{}, answerUnreadable(line, errors.New("the answer holds no result list"))
	}

	task, err := taskFromWire(line, &doc.taskRowWire)
	if err != nil {
		return fleetui.TaskDetail{}, err
	}

	results, taskAuditIDs, err := taskResultsFromWire(line, doc.Results)
	if err != nil {
		return fleetui.TaskDetail{}, err
	}

	// A result that is not on this page stands on another one while more pages
	// follow, and when this page was read at a cursor.
	omitted := 0
	if cursor == "" && !doc.HasMore {
		omitted = max(0, doc.ResultsTotal-len(results))
	}

	return fleetui.TaskDetail{
		Task:           task,
		Results:        results,
		AuditIDs:       taskAuditIDs,
		HasMore:        doc.HasMore,
		Cursor:         doc.Cursor,
		OmittedResults: omitted,
	}, nil
}

func taskResultsFromWire(line string, wireRows []taskTargetRowWire) ([]fleetui.TaskResult, []string, error) {
	limit := min(len(wireRows), fleetui.TaskResultsMax)
	results := make([]fleetui.TaskResult, 0, limit)
	auditSeen := make(map[string]struct{})
	var taskAuditIDs []string

	for i := range limit {
		row := &wireRows[i]
		state, ok := fleetui.ParseTaskState(row.State)
		if !ok {
			return nil, nil, answerUnreadable(line, errors.New("unknown task result state: "+row.State))
		}
		answer := row.Answer
		if answer == "" {
			answer = row.AnswerNote
		}
		if answer == "" {
			answer = row.Reason
		}
		truncated := row.AnswerTruncated
		if row.AnswerDropped {
			truncated = true
		}
		for _, auditID := range row.AuditIDs {
			if _, seen := auditSeen[auditID]; seen {
				continue
			}
			auditSeen[auditID] = struct{}{}
			taskAuditIDs = append(taskAuditIDs, auditID)
		}
		results = append(results, fleetui.TaskResult{
			Device:    row.Device,
			State:     state,
			Answer:    answer,
			Truncated: truncated,
			Duration:  time.Duration(row.DurationMS) * time.Millisecond,
			AuditIDs:  slices.Clone(row.AuditIDs),
			Writer:    row.Writer,
		})
	}

	return results, taskAuditIDs, nil
}

func cancelTaskFor(ctx context.Context, viewer activityViewer, id string) (fleetui.Task, error) {
	line := textbuf.New().Str(taskCancelPrefix).Str(configtext.QuoteCommandWord(id)).Str(" cancel").Slice()
	text, err := runCommand(ctx, viewer, line)
	if err != nil {
		return fleetui.Task{}, err
	}

	var doc taskCancelWire
	if err := json.Unmarshal([]byte(text), &doc); err != nil {
		return fleetui.Task{}, answerUnreadable(line, err)
	}
	if detail, err := taskFor(ctx, viewer, doc.ID, ""); err == nil {
		return detail.Task, nil
	}
	state, ok := fleetui.ParseTaskState(doc.State)
	if !ok {
		return fleetui.Task{}, answerUnreadable(line, errors.New("unknown task state: "+doc.State))
	}

	return fleetui.Task{
		ID:      doc.ID,
		State:   state,
		Devices: slices.Clone(doc.Devices),
	}, nil
}

func retryTaskFor(ctx context.Context, viewer activityViewer, id string) (fleetui.TaskActionResult, error) {
	line := textbuf.New().Str(taskCancelPrefix).Str(configtext.QuoteCommandWord(id)).Str(" retry").Slice()
	text, err := runCommand(ctx, viewer, line)
	if err != nil {
		return fleetui.TaskActionResult{}, err
	}

	var doc taskRetryWire
	if err := json.Unmarshal([]byte(text), &doc); err != nil {
		return fleetui.TaskActionResult{}, answerUnreadable(line, err)
	}
	state, ok := fleetui.ParseTaskState(doc.State)
	if !ok {
		return fleetui.TaskActionResult{}, answerUnreadable(line, errors.New("unknown task state: "+doc.State))
	}

	task := fleetui.Task{
		ID:      doc.ID,
		RetryOf: doc.RetryOf,
		State:   state,
		Devices: slices.Clone(doc.Devices),
	}
	if detail, err := taskFor(ctx, viewer, doc.ID, ""); err == nil {
		task = detail.Task
	}

	skipped := make([]fleetui.TaskActionSkip, 0, len(doc.LeftOut))
	for i := range doc.LeftOut {
		skipped = append(skipped, fleetui.TaskActionSkip{
			Device: doc.LeftOut[i].Device,
			Reason: doc.LeftOut[i].Reason,
		})
	}

	return fleetui.TaskActionResult{
		Task:    task,
		Skipped: skipped,
	}, nil
}

func runDiagnosticFor(ctx context.Context, viewer activityViewer, tool string, devices []string) (fleetui.Task, error) {
	buf := textbuf.New().Str(toolRunPrefix).Str(configtext.QuoteCommandWord(tool)).Str(" run")
	if len(devices) > 0 {
		words := make([]string, len(devices))
		for i, dev := range devices {
			words[i] = configtext.QuoteCommandWord(dev)
		}
		buf.Byte(' ').Str(configtext.QuoteCommandWord(strings.Join(words, " ")))
	}
	line := buf.Slice()

	text, err := runCommand(ctx, viewer, line)
	if err != nil {
		return fleetui.Task{}, err
	}

	var doc toolRunWire
	if err := json.Unmarshal([]byte(text), &doc); err != nil {
		return fleetui.Task{}, answerUnreadable(line, err)
	}
	if doc.ID != "" {
		if detail, err := taskFor(ctx, viewer, doc.ID, ""); err == nil {
			return detail.Task, nil
		}
	}
	state, ok := fleetui.ParseTaskState(doc.State)
	if !ok {
		return fleetui.Task{}, answerUnreadable(line, errors.New("unknown task state: "+doc.State))
	}
	target := doc.Tool
	if doc.Command != "" {
		target = doc.Command
	}

	return fleetui.Task{
		ID:        doc.ID,
		Kind:      "diagnostic-run",
		KindWords: "Diagnostic run",
		Target:    target,
		Devices:   slices.Clone(doc.Devices),
		State:     state,
	}, nil
}

func runCommand(ctx context.Context, viewer activityViewer, line string) (string, error) {
	response, err := viewer.Dispatch(ctx, line)
	if err != nil {
		if rendered, ok := errors.AsType[*opererr.Error](err); ok {
			return "", classifyRefusal(rendered)
		}
		return "", commandFailed(line, err)
	}
	if response == nil {
		return "", commandFailed(line, errors.New("the hub gave no answer"))
	}
	if response.Status == plugin.StatusError {
		refusal, err := opererr.FromRendered(response.Error)
		if err != nil {
			return "", commandFailed(line, errors.New(response.Error))
		}
		return "", classifyRefusal(refusal)
	}

	text, err := plugin.ResponseJSON(response, nil)
	if err != nil {
		return "", answerUnreadable(line, err)
	}

	return text, nil
}

func classifyRefusal(refusal *opererr.Error) error {
	problem := refusal.Problem()
	if strings.HasPrefix(problem, "unknown fleet task ") {
		return opererr.Wrap(fleetui.ErrObjectUnknown, problem, refusal.Why(), refusal.Fix())
	}
	if strings.Contains(problem, "alarm continuation snapshot has expired") {
		return opererr.Wrap(fleetui.ErrSnapshotExpired, problem, refusal.Why(), refusal.Fix())
	}

	return refusal
}

func commandFailed(line string, cause error) error {
	return opererr.Wrap(cause, "The hub could not run the command "+line+".",
		"The fleet pages read activity from this command, so what it holds is not shown until it answers.",
		doctorFix)
}

func answerUnreadable(line string, cause error) error {
	return opererr.Wrap(cause, "The fleet pages cannot read the answer of "+line+".",
		"The answer does not match the format this release expects.",
		doctorFix)
}
