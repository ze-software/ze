// Design: docs/architecture/fleet-interface.md -- the alarm and task questions
// Overview: source.go -- the data source seam
// Related: state.go -- AlarmSeverity and TaskState

package fleetui

import (
	"context"
	"errors"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
)

// The bounds of the alarm and task answers.
const (
	// AlarmsMax is the size of one page of open alarms.
	AlarmsMax = 1024
	// AlarmHistoryMax bounds the alarm history of one device.
	AlarmHistoryMax = 512
	// TasksMax bounds the tasks the hub keeps.
	TasksMax = 512
	// TaskResultsMax bounds the per-device results in one Task page.
	TaskResultsMax = 128
	// TaskAnswerBytesMax bounds the answer of one device to one task. A
	// longer answer is cut and marked.
	TaskAnswerBytesMax = 16384
)

// ActivityPart answers what is wrong in the estate now and what the hub is
// doing to it.
type ActivityPart interface {
	// Alarms answers one page of open alarms at cursor, at most AlarmsMax rows
	// and snapshot totals, in no stated order: TopAlarms orders them.
	// Asked by: the alarms tabs, the alarms cards, the tree badges, the
	// device side panel. Answered by: fleet-ui-9.
	Alarms(ctx context.Context, cursor string) (AlarmPage, error)

	// AlarmHistory answers the alarms that opened on one device over the
	// retention period, at most AlarmHistoryMax, newest first.
	// Asked by: the side panel of an alarm row. Answered by: fleet-ui-9.
	AlarmHistory(ctx context.Context, device string) (AlarmHistory, error)

	// Tasks answers every task the hub keeps, at most TasksMax, newest
	// first, without the per-device results.
	// Asked by: the task panel, the tasks tabs, the tasks page, the header
	// count, the spinners of the tree and the object header.
	// Answered by: fleet-ui-9.
	Tasks(ctx context.Context) (TasksAnswer, error)

	// Task answers one task with one page of its per-device results. An
	// unknown identifier wraps ErrObjectUnknown.
	// Asked by: the expanded row of the task panel and the side panel of a
	// task row. Answered by: fleet-ui-9.
	Task(ctx context.Context, id, cursor string) (TaskDetail, error)

	// CanCancelTask reports whether the viewer may cancel tasks.
	CanCancelTask(ctx context.Context) (bool, error)
	// CancelTask stops outstanding work for a cancellable task and returns it.
	CancelTask(ctx context.Context, id string) (Task, error)
	// CanRetryTask reports whether the viewer may retry tasks.
	CanRetryTask(ctx context.Context) (bool, error)
	// RetryTask starts a child task over failed targets and returns it.
	RetryTask(ctx context.Context, id string) (TaskActionResult, error)
	// DiagnosticTools answers the read-only diagnostic tools the viewer may run.
	DiagnosticTools(ctx context.Context) ([]DiagnosticTool, error)
	// RunDiagnostic starts a diagnostic tool task over devices and returns it.
	RunDiagnostic(ctx context.Context, tool string, devices []string) (Task, error)
}

// AlarmHiddenState says whether a past alarm occurrence was hidden behind a
// cause while open.
type AlarmHiddenState uint8

const (
	// AlarmHiddenUnspecified is the invalid zero value.
	AlarmHiddenUnspecified AlarmHiddenState = iota
	// AlarmHiddenNo means the occurrence was shown.
	AlarmHiddenNo
	// AlarmHiddenYes means the occurrence was hidden behind a cause.
	AlarmHiddenYes
	// AlarmHiddenUnknown means the hub cannot tell whether the occurrence was
	// hidden.
	AlarmHiddenUnknown
)

var alarmHiddenWords = []string{
	enumWordUnspecified, "Not hidden", "Hidden", "Not known whether it was hidden",
}

// String answers the words shown for the hidden state.
func (state AlarmHiddenState) String() string {
	return enumText(alarmHiddenWords, state)
}

// Alarm is one condition that is true now and needs attention.
type Alarm struct {
	// ID identifies the alarm on the hub.
	ID string
	// Kind names the registered alarm kind, such as device-offline.
	Kind     string
	Severity AlarmSeverity
	// Device is the device the alarm is about. It is empty for an alarm of
	// the hub itself.
	Device  string
	Summary string
	Detail  string
	// Since is when the condition became true.
	Since time.Time
	// HiddenBehindID, HiddenBehindKind and HiddenBehindSummary describe the
	// cause hiding this alarm, when it is hidden.
	HiddenBehindID      string
	HiddenBehindKind    string
	HiddenBehindSummary string
}

// Hidden reports whether this open alarm is hidden behind a cause.
func (alarm *Alarm) Hidden() bool {
	return alarm.HiddenBehindID != ""
}

// AlarmPage is one page of open alarms read from an ActivityPart snapshot.
type AlarmPage struct {
	Alarms         []Alarm
	Total          int
	Shown          int
	Hidden         int
	HasMore        bool
	Cursor         string
	Degraded       bool
	DegradedReason string
}

// AlarmsAnswer is the complete list of open alarms collected across all pages
// of one snapshot.
type AlarmsAnswer struct {
	Alarms         []Alarm
	Total          int
	Shown          int
	Hidden         int
	Degraded       bool
	DegradedReason string
}

// ReadAllAlarms reads every page of open alarms from part for the same
// snapshot. If part reports ErrSnapshotExpired on a continuation page, it
// restarts once from the first page.
func ReadAllAlarms(ctx context.Context, part ActivityPart) (AlarmsAnswer, error) {
	for attempt := range 2 {
		list, err := readAllAlarmsOnce(ctx, part)
		if err == nil {
			return list, nil
		}
		if attempt > 0 {
			return AlarmsAnswer{}, err
		}
		if !errors.Is(err, ErrSnapshotExpired) {
			return AlarmsAnswer{}, err
		}
	}
	// unreachable because loop executes 2 attempts, returning on attempt 1.
	return AlarmsAnswer{}, nil
}

func readAllAlarmsOnce(ctx context.Context, part ActivityPart) (AlarmsAnswer, error) {
	var all AlarmsAnswer
	var cursor string
	seen := make(map[string]struct{})
	for {
		page, err := part.Alarms(ctx, cursor)
		if err != nil {
			return AlarmsAnswer{}, err
		}
		if len(all.Alarms) == 0 && cursor == "" {
			all.Total = page.Total
			all.Shown = page.Shown
			all.Hidden = page.Hidden
		}
		if page.Degraded {
			all.Degraded = true
			if all.DegradedReason == "" {
				all.DegradedReason = page.DegradedReason
			}
		}
		all.Alarms = append(all.Alarms, page.Alarms...)
		if !page.HasMore {
			enrichHiddenCauses(all.Alarms)
			return all, nil
		}
		if page.Cursor == "" {
			return AlarmsAnswer{}, opererr.New("The hub ended an alarm page without a next cursor.",
				"The hub answered that more alarms follow, without a cursor to read the next page.",
				"try loading the page again")
		}
		if _, repeated := seen[page.Cursor]; repeated {
			return AlarmsAnswer{}, opererr.New("The hub repeated an alarm page cursor.",
				"Reading the next page of alarms would repeat the same snapshot position.",
				"try loading the page again")
		}
		seen[page.Cursor] = struct{}{}
		cursor = page.Cursor
	}
}

func enrichHiddenCauses(alarms []Alarm) {
	byID := make(map[string]*Alarm, len(alarms))
	for i := range alarms {
		byID[alarms[i].ID] = &alarms[i]
	}
	for i := range alarms {
		alarm := &alarms[i]
		if alarm.HiddenBehindID == "" {
			continue
		}
		cause := byID[alarm.HiddenBehindID]
		if cause == nil {
			continue
		}
		if alarm.HiddenBehindKind == "" {
			alarm.HiddenBehindKind = cause.Kind
		}
		if alarm.HiddenBehindSummary == "" {
			alarm.HiddenBehindSummary = cause.Summary
		}
	}
}

// AlarmEvent is one past or present alarm of a device.
type AlarmEvent struct {
	Kind     string
	Severity AlarmSeverity
	Summary  string
	Opened   time.Time
	// Cleared reports whether the condition stopped being true.
	Cleared bool
	// ClearedAt is when it stopped. It means nothing while Cleared is false.
	ClearedAt time.Time
	// Hidden says whether the alarm was hidden behind a cause while open.
	Hidden AlarmHiddenState
}

// AlarmHistory is the alarm history of one device over the retention window.
type AlarmHistory struct {
	Events         []AlarmEvent
	RetainedSince  time.Time
	Truncated      bool
	Degraded       bool
	DegradedReason string
}

// TasksAnswer is the hub-held list of tasks returned by ActivityPart.Tasks.
type TasksAnswer struct {
	Tasks          []Task
	Total          int
	Running        int
	ByState        map[TaskState]int
	Truncated      bool
	Degraded       bool
	DegradedReason string
}

// TaskActionSkip records one device left out by RetryTask with its reason.
type TaskActionSkip struct {
	Device string
	Reason string
}

// TaskActionResult is the result of RetryTask, carrying the started child task
// and any devices skipped from the retry.
type TaskActionResult struct {
	Task    Task
	Skipped []TaskActionSkip
}

// DiagnosticTool describes one read-only diagnostic tool available to run.
type DiagnosticTool struct {
	ID      string
	Label   string
	Command string
}

// Task is one operation the hub performs on one or more devices, without its
// per-device results.
type Task struct {
	// ID identifies the task on the hub.
	ID string
	// Kind names the registered task kind, such as config-push.
	Kind string
	// KindWords is the operator-facing label supplied by the hub for Kind.
	KindWords string
	// Actor is the hub user who started the task, or the hub itself.
	Actor string
	// Target says what the devices were chosen from: the estate, a group
	// node or a selection.
	Target string
	// Devices names the devices targeted, at most DevicesMax.
	Devices []string
	State   TaskState
	// Finished counts the devices that have a result, and Failed those among
	// them that failed.
	Finished int
	Failed   int
	// Unknown counts the devices whose result the hub does not know. A retry
	// runs on them as on the failed ones.
	Unknown   int
	Waiting   int
	Queued    int
	CanCancel bool
	CanRetry  bool
	Partial   bool
	RetryOf   string
	Started   time.Time
	// Ended is when the task ended. It means nothing until State has ended.
	Ended time.Time
}

// TaskDetail is one task with one page of its per-device results.
type TaskDetail struct {
	Task Task
	// Results holds one result per device in this page.
	Results []TaskResult
	// AuditIDs names the audit entries the task wrote.
	AuditIDs []string
	HasMore  bool
	Cursor   string
	// OmittedResults counts the results the hub no longer keeps. It is zero while
	// HasMore is true or the page was read at a cursor: the other results then
	// stand on other pages.
	OmittedResults int
}

// TaskResult is what one device answered to a task.
type TaskResult struct {
	Device string
	State  TaskState
	// Answer is the device's answer or refusal, at most TaskAnswerBytesMax.
	Answer string
	// Truncated reports whether the answer was cut to fit.
	Truncated bool
	Duration  time.Duration
	AuditIDs  []string
	Writer    string
}
