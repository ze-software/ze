package fleetui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/web"
	"github.com/ze-software/ze/internal/core/opererr"
)

// activityTask is one task of the activity tests with what each of its
// devices answered.
type activityTask struct {
	task    Task
	results []TaskResult
}

// activityTasks answers the tasks of the activity tests, newest first, one in
// each state a task can be in:
//
//	t1  running        edge-lon-01 (succeeded), edge-lon-02 (waiting)
//	t2  succeeded      core-lon-01
//	t3  partly failed  core-lon-01 (succeeded), rs-ams-01 (failed)
//	t4  failed         cpe-0113 (failed, answer cut)
//	t5  pending        edge-lon-02
//	t6  canceled       core-ams-01
func activityTasks() []activityTask {
	minutes := func(count int) time.Time { return testNow.Add(-time.Duration(count) * time.Minute) }
	done := func(device string, state TaskState, answer string) TaskResult {
		return TaskResult{Device: device, State: state, Answer: answer, Duration: 4 * time.Second}
	}

	return []activityTask{
		{task: Task{
			ID: "t1", Kind: "config-push", KindWords: "Config push", Actor: "thomas", Target: "site=lon role=edge", State: TaskStateRunning,
			CanCancel: true, Devices: []string{edgeLon01, edgeLon02}, Finished: 1, Started: minutes(5),
		}, results: []TaskResult{done(edgeLon01, TaskStateSucceeded, "configuration applied")}},
		{task: Task{
			ID: "t2", Kind: "diagnostic-run", KindWords: "Diagnostic run", Actor: "hub", Target: coreLon01, State: TaskStateSucceeded,
			Devices: []string{coreLon01}, Finished: 1, Started: minutes(60), Ended: minutes(59),
		}, results: []TaskResult{done(coreLon01, TaskStateSucceeded, "all checks passed")}},
		{task: Task{
			ID: "t3", Kind: "config-push", KindWords: "Config push", Actor: "thomas", Target: "selection of 2 devices", State: TaskStatePartlyFailed,
			CanRetry: true, Devices: []string{coreLon01, rsAms01}, Finished: 2, Failed: 1, Started: minutes(130), Ended: minutes(120),
		}, results: []TaskResult{
			done(coreLon01, TaskStateSucceeded, "configuration applied"),
			done(rsAms01, TaskStateFailed, "refused: the configuration was edited on the device"),
		}},
		{task: Task{
			ID: "t4", Kind: "software-update", KindWords: "Software update", Actor: "thomas", Target: cpe0113, State: TaskStateFailed,
			CanRetry: true, Devices: []string{cpe0113}, Finished: 1, Failed: 1, Started: minutes(300), Ended: minutes(290),
		}, results: []TaskResult{{
			Device: cpe0113, State: TaskStateFailed, Answer: "disk full", Truncated: true, Duration: time.Minute,
		}}},
		{task: Task{
			ID: "t5", Kind: "command-batch", KindWords: "Command batch", Actor: "thomas", Target: edgeLon02, State: TaskStatePending,
			CanCancel: true, Devices: []string{edgeLon02}, Started: minutes(1),
		}},
		{task: Task{
			ID: "t6", Kind: "diagnostic-run", KindWords: "Diagnostic run", Actor: "thomas", Target: coreAms01, State: TaskStateCanceled,
			Devices: []string{coreAms01}, Started: minutes(600), Ended: minutes(590),
		}},
	}
}

// activitySource is the test source of the activity pages. Over the shell's
// test source it holds the tasks of activityTasks and answers the two
// questions only these pages ask: one task with its per-device results, and
// a device's alarm history.
type activitySource struct {
	*testSource
	details    []activityTask
	denyCancel bool
	denyRetry  bool
}

// newActivitySource answers a source over the test estate with the tasks of
// activityTasks.
func newActivitySource() *activitySource {
	details := activityTasks()

	source := &activitySource{testSource: newTestSource(), details: details}
	source.tasks = make([]Task, 0, len(details))
	for index := range details {
		source.tasks = append(source.tasks, details[index].task)
	}

	return source
}

func (source *activitySource) CanCancelTask(context.Context) (bool, error) {
	return !source.denyCancel, nil
}

func (source *activitySource) CancelTask(_ context.Context, id string) (Task, error) {
	if source.denyCancel {
		return Task{}, opererr.Wrap(ErrUnauthorized, "Your profile denies cancel.", "No task was stopped.", "request fleet task id cancel")
	}
	for i := range source.details {
		if source.details[i].task.ID != id {
			continue
		}
		canceled := source.details[i].task
		canceled.State = TaskStateCanceled
		canceled.CanCancel = false
		canceled.Ended = testNow
		source.details[i].task = canceled
		source.tasks[i] = canceled
		return canceled, nil
	}
	return Task{}, opererr.Wrap(ErrObjectUnknown, "No task is named "+id+".", "The test estate keeps no such task.", "ask for a task")
}

func (source *activitySource) CanRetryTask(context.Context) (bool, error) {
	return !source.denyRetry, nil
}

func (source *activitySource) RetryTask(_ context.Context, id string) (TaskActionResult, error) {
	if source.denyRetry {
		return TaskActionResult{}, opererr.Wrap(ErrUnauthorized, "Your profile denies retry.", "No child task was started.", "request fleet task id retry")
	}
	for i := range source.details {
		if source.details[i].task.ID != id {
			continue
		}
		orig := source.details[i].task
		var failed []string
		for _, res := range source.details[i].results {
			if res.State == TaskStateFailed {
				failed = append(failed, res.Device)
			}
		}
		child := Task{
			ID:        id + "-retry",
			Kind:      orig.Kind,
			KindWords: orig.KindWords,
			Actor:     orig.Actor,
			Target:    strings.Join(failed, ", "),
			Devices:   failed,
			RetryOf:   id,
			State:     TaskStateRunning,
			CanCancel: true,
			Started:   testNow,
		}
		return TaskActionResult{Task: child}, nil
	}
	return TaskActionResult{}, opererr.Wrap(ErrObjectUnknown, "No task is named "+id+".", "The test estate keeps no such task.", "ask for a task")
}

func (source *activitySource) Task(_ context.Context, id, _ string) (TaskDetail, error) {
	for index := range source.details {
		held := &source.details[index]
		if held.task.ID == id {
			return TaskDetail{Task: held.task, Results: held.results, AuditIDs: []string{"audit-" + id}}, nil
		}
	}

	return TaskDetail{}, opererr.Wrap(ErrObjectUnknown, "No task is named "+id+".",
		"The test estate keeps no such task.", "ask for a task of activityTasks")
}

// AlarmHistory answers three alarms of every device: one open, one that
// cleared three days ago, and one that cleared ten days ago, which is older
// than the week the side panel shows.
func (source *activitySource) AlarmHistory(context.Context, string) (AlarmHistory, error) {
	days := func(count int) time.Time { return testNow.Add(-time.Duration(count) * 24 * time.Hour) }

	return AlarmHistory{
		Events: []AlarmEvent{
			{Kind: "component-down", Severity: AlarmSeverityCritical, Summary: "bgp is down", Opened: testNow.Add(-2 * time.Hour), Hidden: AlarmHiddenNo},
			{
				Kind: "resource-high", Severity: AlarmSeverityWarning, Summary: "memory above 90%",
				Opened: days(4), Cleared: true, ClearedAt: days(3), Hidden: AlarmHiddenNo,
			},
			{
				Kind: "config-rejected", Severity: AlarmSeverityWarning, Summary: "an old rejection",
				Opened: days(11), Cleared: true, ClearedAt: days(10), Hidden: AlarmHiddenNo,
			},
		},
		RetainedSince: days(7),
	}, nil
}

// steppedSource is an activity source whose events follow a script, as the
// sample source's do.
type steppedSource struct {
	*activitySource
}

func (steppedSource) Step() (Event, error) {
	return Event{Kind: EventDeviceChanged, Devices: []string{edgeLon01}}, nil
}

func (steppedSource) Hold() {}

// activityFragment asks for one fragment of the activity pages, registered
// as this build registers them, over source, and answers its markup.
func activityFragment(t *testing.T, source everyPart, target string) string {
	t.Helper()

	handler := newFleetHandler(partsOf(source))
	answer := getFleet(t, http.HandlerFunc(handler.serveFragment), target)
	require.Equal(t, http.StatusOK, answer.Code, "the fragment %s must answer", target)

	return answer.Body.String()
}

// postAction posts form to the action at target and answers the body.
func postAction(t *testing.T, source everyPart, target string, form url.Values) string {
	t.Helper()

	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, target, strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	recorder := httptest.NewRecorder()
	newActionHandler(partsOf(source)).ServeHTTP(recorder, request)
	require.Equal(t, http.StatusOK, recorder.Code, "the action %s must answer", target)

	return recorder.Body.String()
}

// withFilter answers path asked with the filter q.
func withFilter(path, filter string) string {
	if filter == "" {
		return path
	}

	return path + "?" + url.Values{paramFilter: {filter}}.Encode()
}

// taskRows counts the task and event rows of markup.
func taskRows(markup string) int {
	return strings.Count(markup, `<li class="fleet-task-row">`)
}

// TestTasksTabListsEveryTaskWithItsState asks for the estate's Tasks tab.
//
// VALIDATES: the estate's Tasks tab lists one row per task the hub keeps,
// each with the word of its state.
// PREVENTS: a task in a state the table forgets, and a tab that lists the
// header panel's running tasks only.
func TestTasksTabListsEveryTaskWithItsState(t *testing.T) {
	body := activityFragment(t, newActivitySource(), "/fleet/fragment/content/estate/tasks/")

	assert.Equal(t, len(activityTasks()), taskRows(body))

	// The assisted filter menu above the list names every state too, so the
	// words are looked for in the list alone.
	_, list, found := strings.Cut(body, `class="fleet-task-list"`)
	require.True(t, found, "the answer carries the task list")
	for _, word := range []string{"Running", "Succeeded", "Partly failed", "Failed", "Pending", "Canceled"} {
		assert.Contains(t, list, `<span class="fleet-state-word">`+word+"</span>", "the state word %s", word)
	}
	assert.Contains(t, body, "6 of 6 tasks")
}

// TestTaskPanelCountsEqualTheRows compares each tab of the header task panel
// with the task list filtered to the same states.
//
// VALIDATES: the count on each of the four tabs (Running, Succeeded, Failed,
// All) equals the rows the task list shows for those states.
// PREVENTS: a panel count and a table that disagree about the same tasks.
func TestTaskPanelCountsEqualTheRows(t *testing.T) {
	source := newActivitySource()

	request, err := NewPageRequest(context.Background(), partsOf(source), testAddress(t, pathEstate), testUser)
	require.NoError(t, err)
	panel := taskPanelTab(context.Background(), request, taskTabAll, true)
	require.Nil(t, panel.List.Missing, "the part answered the results of every task")

	filters := map[string]string{
		"Running":   "state:pending,running",
		"Succeeded": "state:succeeded",
		"Failed":    "state:failed,partly-failed",
		"All":       "",
	}
	require.Len(t, panel.Tabs, len(filters))

	for _, tab := range panel.Tabs {
		filter, known := filters[tab.Label]
		require.True(t, known, "the panel tab %s", tab.Label)

		body := activityFragment(t, source, withFilter("/fleet/fragment/content/tasks/", filter))
		assert.Equal(t, tab.Count, Own(countText(taskRows(body))), "the %s tab counts the rows of %q", tab.Label, filter)
	}
}

// TestDeviceTasksTabHoldsItsTasksOnly asks for the Tasks tab of one device.
//
// VALIDATES: a device's Tasks tab lists the tasks that targeted it and no
// other.
// PREVENTS: a device tab that shows the estate's tasks.
func TestDeviceTasksTabHoldsItsTasksOnly(t *testing.T) {
	body := activityFragment(t, newActivitySource(), "/fleet/fragment/content/device/"+edgeLon02+"/tasks/")

	assert.Equal(t, 2, taskRows(body))
	assert.Contains(t, body, `href="/fleet/device/`+edgeLon02+`/tasks/?id=t1"`)
	assert.Contains(t, body, `href="/fleet/device/`+edgeLon02+`/tasks/?id=t5"`)
	for _, other := range []string{"t2", "t3", "t4", "t6"} {
		assert.NotContains(t, body, "?id="+other+`"`, "the task %s did not target %s", other, edgeLon02)
	}
}

// TestTaskSidePanelShowsEachDeviceResult opens a partly failed task in the
// side panel of the task list.
//
// VALIDATES: the side panel of a task shows its state and, for each device,
// its result and its answer; a partly failed task offers Retry over its
// failed device only, behind the confirm dialog.
// PREVENTS: a side panel that shows the task without what each device said.
func TestTaskSidePanelShowsEachDeviceResult(t *testing.T) {
	body := activityFragment(t, newActivitySource(), "/fleet/fragment/panel/tasks/?id=t3")

	assert.Contains(t, body, `<span class="fleet-state-word">Partly failed</span>`)
	assert.Contains(t, body, ">"+coreLon01+"</h3>")
	assert.Contains(t, body, ">"+rsAms01+"</h3>")
	assert.Contains(t, body, "configuration applied")
	assert.Contains(t, body, "refused: the configuration was edited on the device")
	assert.Contains(t, body, `data-confirm-action="Retry the task t3"`)
	assert.Contains(t, body, `data-confirm-targets="The failed devices only: `+rsAms01+`"`)
	assert.Contains(t, body, `value="retry t3"`, "the form the Retry control submits")
	assert.NotContains(t, body, `value="cancel t3"`, "a task that ended cannot be canceled")
}

// TestTaskActionsCancelAndRetry confirms Cancel on a running task and Retry
// on a partly failed one, verifying real CancelTask / RetryTask behavior and
// confirmation toasts.
func TestTaskActionsCancelAndRetry(t *testing.T) {
	cancelBody := postAction(t, newActivitySource(), "/fleet/action/task/tasks/", url.Values{paramItem: {"cancel t1"}})
	assert.Contains(t, cancelBody, "fleet-toast--info")
	assert.Contains(t, cancelBody, "Canceled Config push t1.")
	assert.Contains(t, cancelBody, `href="/fleet/tasks/?id=t1"`)

	retryBody := postAction(t, newActivitySource(), "/fleet/action/task/tasks/", url.Values{paramItem: {"retry t3"}})
	assert.Contains(t, retryBody, "fleet-toast--success")
	assert.Contains(t, retryBody, "Started retry task t3-retry.")
	assert.Contains(t, retryBody, `href="/fleet/tasks/?id=t3-retry"`)
}

// TestTaskControlsHiddenWithoutRight verifies that Cancel and Retry controls
// are rendered only when the viewer holds the permission, and that posting an
// unauthorized action is still refused by the server.
func TestTaskControlsHiddenWithoutRight(t *testing.T) {
	allowed := newActivitySource()
	runningAllowed := activityFragment(t, allowed, "/fleet/fragment/panel/tasks/?id=t1")
	assert.Contains(t, runningAllowed, `value="cancel t1"`)

	deniedCancel := newActivitySource()
	deniedCancel.denyCancel = true
	runningDenied := activityFragment(t, deniedCancel, "/fleet/fragment/panel/tasks/?id=t1")
	assert.NotContains(t, runningDenied, `value="cancel t1"`)
	cancelRefusal := postAction(t, deniedCancel, "/fleet/action/task/tasks/", url.Values{paramItem: {"cancel t1"}})
	assert.Contains(t, cancelRefusal, "fleet-toast--error")

	failedAllowed := activityFragment(t, allowed, "/fleet/fragment/panel/tasks/?id=t3")
	assert.Contains(t, failedAllowed, `value="retry t3"`)

	deniedRetry := newActivitySource()
	deniedRetry.denyRetry = true
	failedDenied := activityFragment(t, deniedRetry, "/fleet/fragment/panel/tasks/?id=t3")
	assert.NotContains(t, failedDenied, `value="retry t3"`)
	retryRefusal := postAction(t, deniedRetry, "/fleet/action/task/tasks/", url.Values{paramItem: {"retry t3"}})
	assert.Contains(t, retryRefusal, "fleet-toast--error")

	renderDevicesWithAuth := func(src *activitySource, auth aaa.Authorizer) (tableHTML, panelHTML string) {
		handler := newFleetHandler(partsOf(src))
		protected := web.AccountMiddleware(testUser, withViewer(web.RouteDeps{Authorizer: auth}, http.HandlerFunc(handler.serveFragment)))
		tableRec := getFleet(t, protected, "/fleet/fragment/content/estate/devices/?id="+edgeLon01)
		require.Equal(t, http.StatusOK, tableRec.Code)
		panelRec := getFleet(t, protected, "/fleet/fragment/panel/estate/devices/?id="+edgeLon01)
		require.Equal(t, http.StatusOK, panelRec.Code)
		return tableRec.Body.String(), panelRec.Body.String()
	}

	// No registered tools: omit Run diagnostic and empty More menu.
	noTools := newActivitySource()
	noTools.noDiagnosticTools = true
	tableNoTools, panelNoTools := renderDevicesWithAuth(noTools, nil)
	assert.NotContains(t, tableNoTools, `value="diagnostic"`)
	assert.NotContains(t, tableNoTools, ">More<")
	assert.NotContains(t, panelNoTools, `value="diagnostic"`)

	// Local profile denies request fleet tool id <tool> run -> hidden, never calling remote Authorize.
	denyToolAuthz := &activityDiagAuthz{denyTool: true}
	tableDenyTool, panelDenyTool := renderDevicesWithAuth(newActivitySource(), denyToolAuthz)
	assert.NotContains(t, tableDenyTool, `value="diagnostic"`)
	assert.NotContains(t, panelDenyTool, `value="diagnostic"`)
	assert.Zero(t, denyToolAuthz.remoteCalls)

	// Local profile denies relay read class -> hidden, never calling remote Authorize.
	denyRelayAuthz := &activityDiagAuthz{denyRelayRead: true}
	tableDenyRelay, panelDenyRelay := renderDevicesWithAuth(newActivitySource(), denyRelayAuthz)
	assert.NotContains(t, tableDenyRelay, `value="diagnostic"`)
	assert.NotContains(t, panelDenyRelay, `value="diagnostic"`)
	assert.Zero(t, denyRelayAuthz.remoteCalls)

	// Local profile denies request fleet command device <dev> run <cmd> -> hidden, never calling remote Authorize.
	denyCmdAuthz := &activityDiagAuthz{denyCmd: true}
	tableDenyCmd, panelDenyCmd := renderDevicesWithAuth(newActivitySource(), denyCmdAuthz)
	assert.NotContains(t, tableDenyCmd, `value="diagnostic"`)
	assert.NotContains(t, panelDenyCmd, `value="diagnostic"`)
	assert.Zero(t, denyCmdAuthz.remoteCalls)

	// Allowed viewer renders Run diagnostic in More and row/panel devicesMenu without calling remote Authorize.
	allowAllAuthz := &activityDiagAuthz{}
	tableAllowed, panelAllowed := renderDevicesWithAuth(newActivitySource(), allowAllAuthz)
	assert.Contains(t, tableAllowed, `value="diagnostic"`)
	assert.Contains(t, panelAllowed, `value="diagnostic"`)
	assert.Zero(t, allowAllAuthz.remoteCalls)
}

type activityDiagAuthz struct {
	denyTool      bool
	denyRelayRead bool
	denyCmd       bool
	remoteCalls   int
}

func (a *activityDiagAuthz) Authorize(_, _, command string, _ bool) bool {
	if strings.HasPrefix(command, "request fleet ") || strings.HasPrefix(command, aaa.FleetRelayCommandBase) {
		a.remoteCalls++
		return false
	}
	return true
}

func (a *activityDiagAuthz) AuthorizeLocalScope(_, cmd string, args []string, _ bool) bool {
	if cmd == aaa.FleetRelayCommandBase && len(args) == 2 && args[1] == "run" {
		return !a.denyRelayRead
	}
	if cmd != "request" {
		return true
	}
	if len(args) >= 4 && args[0] == "fleet" && args[1] == "tool" {
		return !a.denyTool
	}
	if len(args) >= 5 && args[0] == "fleet" && args[1] == "command" && args[2] == "device" {
		return !a.denyCmd
	}
	return true
}

var _ aaa.LocalScopeAuthorizer = (*activityDiagAuthz)(nil)

// TestRunDiagnosticStartsOneTask verifies bulk and single-device diagnostic
// submissions through POST /fleet/action/devices/... including tool-only input,
// 200-device cap, QuoteCommandWord skipping, error handling, and selection state.
func TestRunDiagnosticStartsOneTask(t *testing.T) {
	src := newActivitySource()
	var (
		calls      int
		gotTool    string
		gotDevices []string
		runErr     error
	)
	src.runDiagnostic = func(_ context.Context, tool string, devices []string) (Task, error) {
		calls++
		gotTool = tool
		gotDevices = append([]string(nil), devices...)
		if runErr != nil {
			return Task{}, runErr
		}
		return Task{
			ID:      "T-diag-99",
			Kind:    "diagnostic",
			Target:  tool,
			Devices: devices,
			State:   TaskStateRunning,
		}, nil
	}

	post := func(form url.Values) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, actionPath+devicesActionName+"/estate/devices/", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		newActionHandler(partsOf(src)).ServeHTTP(rec, req)
		return rec
	}

	// 1. Ticked rows start one task with tool ID only and clear selection.
	rec := post(url.Values{
		devicesFieldAction: {devicesActionDiagnostic},
		devicesFieldTool:   {"system-version"},
		devicesFieldRow:    {edgeLon01, coreLon01},
		"command":          {"show should-be-ignored"},
	})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, 1, calls)
	assert.Equal(t, "system-version", gotTool)
	assert.Equal(t, []string{edgeLon01, coreLon01}, gotDevices)
	assert.Contains(t, rec.Body.String(), "Started task T-diag-99.")
	assert.Contains(t, rec.Body.String(), "/fleet/tasks/?id=T-diag-99")
	assert.Equal(t, "true", rec.Header().Get(actionSelectionDoneHeader))

	// 2. Single-device panel/row submission targets only device and keeps table rows ticked.
	calls = 0
	singleRec := post(url.Values{
		devicesFieldAction: {devicesActionDiagnostic},
		devicesFieldTool:   {"system-health"},
		devicesFieldDevice: {edgeLon01},
		devicesFieldRow:    {coreLon01},
	})
	require.Equal(t, http.StatusOK, singleRec.Code)
	assert.Equal(t, 1, calls)
	assert.Equal(t, "system-health", gotTool)
	assert.Equal(t, []string{edgeLon01}, gotDevices)
	assert.Contains(t, singleRec.Body.String(), "Started task T-diag-99.")
	assert.Empty(t, singleRec.Header().Get(actionSelectionDoneHeader))

	// 3. Error from ActivityPart keeps ticked rows.
	calls = 0
	runErr = opererr.New("relay denied", "hub refused show version", "request fleet command")
	errRec := post(url.Values{
		devicesFieldAction: {devicesActionDiagnostic},
		devicesFieldTool:   {"system-version"},
		devicesFieldRow:    {edgeLon01},
	})
	require.Equal(t, http.StatusOK, errRec.Code)
	assert.Contains(t, errRec.Body.String(), "fleet-toast--error")
	assert.Contains(t, errRec.Body.String(), "relay denied")
	assert.Empty(t, errRec.Header().Get(actionSelectionDoneHeader))
	runErr = nil

	// 4. Device names requiring QuoteCommandWord are skipped and named.
	baseDevices, _ := src.Devices(t.Context())
	spacedDevices := append(append([]Device(nil), baseDevices...), testConnected("bad name", "1.4.2", 5, 5))
	src.customDevices = spacedDevices

	calls = 0
	allSpaced := post(url.Values{
		devicesFieldAction: {devicesActionDiagnostic},
		devicesFieldTool:   {"system-version"},
		devicesFieldRow:    {"bad name"},
	})
	require.Equal(t, http.StatusOK, allSpaced.Code)
	assert.Zero(t, calls)
	assert.Contains(t, allSpaced.Body.String(), "bad name")
	assert.Contains(t, allSpaced.Body.String(), "request fleet command device")
	assert.Empty(t, allSpaced.Header().Get(actionSelectionDoneHeader))

	calls = 0
	mixedSpaced := post(url.Values{
		devicesFieldAction: {devicesActionDiagnostic},
		devicesFieldTool:   {"system-version"},
		devicesFieldRow:    {"bad name", edgeLon01},
	})
	require.Equal(t, http.StatusOK, mixedSpaced.Code)
	assert.Equal(t, 1, calls)
	assert.Equal(t, []string{edgeLon01}, gotDevices)
	assert.Contains(t, mixedSpaced.Body.String(), "bad name")
	assert.Equal(t, "true", mixedSpaced.Header().Get(actionSelectionDoneHeader))

	// 5. >200 devices refused without dropping any target.
	many := make([]Device, 0, 205)
	for i := range 205 {
		many = append(many, testConnected("dev-"+strings.ReplaceAll(time.Duration(i).String(), "ns", ""), "1.4.2", 5, 5))
	}
	src.customDevices = many
	calls = 0
	tooMany := post(url.Values{
		devicesFieldAction: {devicesActionDiagnostic},
		devicesFieldTool:   {"system-version"},
		devicesFieldAll:    {devicesAllMatches},
		paramFilter:        {""},
		"drawn":            {drawnOf(t, partsOf(src), "/fleet/estate/devices/")},
	})
	require.Equal(t, http.StatusOK, tooMany.Code)
	assert.Zero(t, calls)
	assert.Contains(t, tooMany.Body.String(), "205")
	assert.Contains(t, tooMany.Body.String(), "request fleet command label")
	assert.Empty(t, tooMany.Header().Get(actionSelectionDoneHeader))
}

// TestTaskActionRefusedByState asks to cancel a task that already ended.
//
// VALIDATES: an action the task's state does not allow answers an error
// toast that says why and how to go on.
// PREVENTS: a prototype toast for an action the real hub would refuse.
func TestTaskActionRefusedByState(t *testing.T) {
	body := postAction(t, newActivitySource(), "/fleet/action/task/tasks/", url.Values{paramItem: {"cancel t2"}})

	assert.Contains(t, body, "fleet-toast--error")
	assert.Contains(t, body, "The task t2 cannot be canceled, because its state is Succeeded.")
}

// alarmOrder answers the alarm identifiers in the order the eyes of markup
// open them. A NavLink carries its address twice, as href and as hx-get, so
// only the href is read: one identifier per row.
func alarmOrder(markup string) []string {
	matches := regexp.MustCompile(`href="/fleet/estate/alarms/\?id=(a\d+)`).FindAllStringSubmatch(markup, -1)

	order := make([]string, 0, len(matches))
	for _, match := range matches {
		order = append(order, match[1])
	}

	return order
}

// TestAlarmsTabOrdersBySeverityThenAge asks for the estate's Alarms tab.
//
// VALIDATES: the alarms are listed the most severe first and, within a
// severity, the oldest first; the count is the source's open alarms.
// PREVENTS: a table in the source's order, and a count that drops the
// alarms of a page or of the hub.
func TestAlarmsTabOrdersBySeverityThenAge(t *testing.T) {
	body := activityFragment(t, newActivitySource(), "/fleet/fragment/content/estate/alarms/")

	assert.Equal(t, []string{"a3", "a1", "a2"}, alarmOrder(body))
	assert.Contains(t, body, "3 of 3 alarms")
	assert.Contains(t, body, "1 - 3 of 3 alarms")
}

// TestAlarmsDeviceFilterNarrows filters the estate's Alarms tab to one
// device, which is how a device's alarms are listed.
//
// VALIDATES: device:<name> keeps the alarms of that device and no other.
// PREVENTS: a filter field that is registered and matches nothing.
func TestAlarmsDeviceFilterNarrows(t *testing.T) {
	body := activityFragment(t, newActivitySource(),
		withFilter("/fleet/fragment/content/estate/alarms/", "device:"+coreLon01))

	assert.Equal(t, []string{"a1", "a2"}, alarmOrder(body))
	assert.Contains(t, body, "2 of 3 alarms")
}

// TestAlarmSidePanelShowsTheWeek opens an alarm in the side panel.
//
// VALIDATES: the side panel shows the alarm's history on its device over the
// last week, leaves out what cleared before it, and links to the device tab
// registered for the alarm's kind.
// PREVENTS: a history of the whole retention period under a title that says
// a week, and a link to a tab where the condition is not shown.
func TestAlarmSidePanelShowsTheWeek(t *testing.T) {
	body := activityFragment(t, newActivitySource(), "/fleet/fragment/panel/estate/alarms/?id=a1")

	assert.Contains(t, body, "History on "+coreLon01+" over the last week")
	assert.Contains(t, body, "memory above 90%, cleared after 1 day")
	assert.Contains(t, body, "bgp is down, still open")
	assert.NotContains(t, body, "an old rejection")
	assert.Contains(t, body, `href="/fleet/device/`+coreLon01+`/system/"`)
}

// galleryTitles answers the title of every group the gallery draws.
func galleryTitles(t *testing.T) []string {
	t.Helper()

	gallery := componentMarkup(t, ComponentGallery(NewGalleryView()))
	matches := regexp.MustCompile(`<h2 class="fleet-gallery-title">([^<]+)</h2>`).FindAllStringSubmatch(gallery, -1)
	require.NotEmpty(t, matches, "the gallery draws its groups under titles")

	titles := make([]string, 0, len(matches))
	for _, match := range matches {
		titles = append(titles, match[1])
	}

	return titles
}

// TestStatesPageRendersEveryGallerySection asks for the states page over a
// source that follows a script.
//
// VALIDATES: the states page draws every group of the gallery under its
// title, the two script controls posting to the prototype routes, and one
// toast control per level.
// PREVENTS: a states page that leaves out a component's states, or whose
// controls post nowhere.
func TestStatesPageRendersEveryGallerySection(t *testing.T) {
	body := activityFragment(t, steppedSource{newActivitySource()}, "/fleet/fragment/content/admin/states/")

	for _, title := range galleryTitles(t) {
		assert.Contains(t, body, `<h2 class="fleet-gallery-title">`+title+`</h2>`)
	}
	assert.Contains(t, body, `hx-post="`+stepPath+`"`)
	assert.Contains(t, body, `hx-post="`+holdPath+`"`)
	assert.Contains(t, body, "Advance the sample script by one event")
	assert.Contains(t, body, "Hold the sample script")
	for _, level := range toastDemoLevels {
		assert.Contains(t, body, "/fleet/fragment/"+fragmentToastDemo+"/admin/states/?item="+level.Key())
	}
}

// TestStatesPageWithoutScript asks for the states page over a source that
// follows no script.
//
// VALIDATES: the script controls are replaced by a sentence saying why.
// PREVENTS: controls that post to routes a source without a script never
// mounts.
func TestStatesPageWithoutScript(t *testing.T) {
	body := activityFragment(t, newActivitySource(), "/fleet/fragment/content/admin/states/")

	assert.NotContains(t, body, `hx-post="`+stepPath+`"`)
	assert.Contains(t, body, "This data source follows no script")
}

// TestToastDemoAnswersEachLevel asks the toast demonstration for each level,
// then for one that does not exist.
//
// VALIDATES: each level answers its toast, with the lifetime of its level;
// an unknown level answers an error toast naming the levels.
// PREVENTS: a demonstration that shows one level for all four.
func TestToastDemoAnswersEachLevel(t *testing.T) {
	for _, level := range toastDemoLevels {
		body := activityFragment(t, newActivitySource(),
			"/fleet/fragment/"+fragmentToastDemo+"/admin/states/?item="+level.Key())

		assert.Contains(t, body, "fleet-toast--"+level.Key())
		assert.Contains(t, body, `data-toast-lifetime="`+textLifetime(level)+`"`)
	}

	body := activityFragment(t, newActivitySource(), "/fleet/fragment/"+fragmentToastDemo+"/admin/states/?item=loud")
	assert.Contains(t, body, "fleet-toast--error")
	assert.Contains(t, body, "ask for one of: info, success, warning, error")
}

// textLifetime answers the lifetime of a level as the toast's attribute
// writes it.
func textLifetime(level ToastLevel) string {
	return map[ToastLevel]string{ToastInformational: "6", ToastSuccess: "6", ToastWarning: "0", ToastError: "0"}[level]
}

// TestTaskActionQuotesAtMostAnEcho asks for a task action whose item is far
// longer than a toast quotes.
//
// VALIDATES: the refusal quotes the item cut by echoText, and an id longer
// than echoMax characters is refused without asking the source.
// PREVENTS: a toast that echoes the whole posted item.
func TestTaskActionQuotesAtMostAnEcho(t *testing.T) {
	long := strings.Repeat("x", 4096)
	echo := strings.Repeat("x", echoMax) + echoEllipsis

	refusal := refusalOf(taskActionUnknown(long))
	assert.Contains(t, refusal.Problem(), echo)
	assert.NotContains(t, refusal.Problem(), echo[:echoMax]+"x")

	// The test source refuses a task it does not hold by quoting the id
	// whole, so an id that reached it would be echoed in full.
	request := &PageRequest{Address: Address{Kind: ObjectTasks}, Source: partsOf(newTestSource()), Username: testUser}
	// The toast quotes the whole posted item, verb included, cut by echoText.
	posted := taskVerbCancel + taskItemSeparator + long
	toast := taskActionToast(t.Context(), request, posted)
	assert.Contains(t, toast.Message+toast.Detail, echoText(posted))
	assert.NotContains(t, toast.Message+toast.Detail, posted[:echoMax+1])
}

// TestAlarmsShowAFilterAndASortRefusalTogether asks the alarm table for a
// filter and a sort it refuses at once.
//
// VALIDATES: both refusals are shown, each with its fix.
// PREVENTS: a sort refusal that replaces the filter refusal, leaving the
// rows unfiltered with no word why.
func TestAlarmsShowAFilterAndASortRefusalTogether(t *testing.T) {
	const content = "/fleet/fragment/content/estate/alarms/"
	both := url.Values{paramFilter: {"nosuchfield:x"}, paramSort: {"nosuchcolumn"}}.Encode()

	base := strings.Count(activityFragment(t, newActivitySource(), content), "Fix: ")
	refused := activityFragment(t, newActivitySource(), content+"?"+both)

	assert.Equal(t, base+2, strings.Count(refused, "Fix: "))
	assert.Contains(t, refused, "nosuchfield")
	assert.Contains(t, refused, "nosuchcolumn")
}

type pagedAlarmsStub struct {
	ActivityPart
	alarms func(ctx context.Context, cursor string) (AlarmPage, error)
}

func (s *pagedAlarmsStub) Alarms(ctx context.Context, cursor string) (AlarmPage, error) {
	return s.alarms(ctx, cursor)
}

func TestReadAllAlarmsPaginationAndExpiredRetry(t *testing.T) {
	t.Run("paginates and merges degraded", func(t *testing.T) {
		var cursors []string
		stub := &pagedAlarmsStub{
			alarms: func(_ context.Context, cursor string) (AlarmPage, error) {
				cursors = append(cursors, cursor)
				if cursor == "" {
					return AlarmPage{
						Alarms:  []Alarm{{ID: "a1"}, {ID: "a2", HiddenBehindID: "a1"}},
						Total:   3,
						Shown:   2,
						Hidden:  1,
						HasMore: true,
						Cursor:  "p2",
					}, nil
				}
				return AlarmPage{
					Alarms:         []Alarm{{ID: "a3"}},
					Degraded:       true,
					DegradedReason: "store degraded",
				}, nil
			},
		}
		got, err := ReadAllAlarms(t.Context(), stub)
		require.NoError(t, err)
		assert.Equal(t, []string{"", "p2"}, cursors)
		require.Len(t, got.Alarms, 3)
		assert.Equal(t, 3, got.Total)
		assert.Equal(t, 2, got.Shown)
		assert.Equal(t, 1, got.Hidden)
		assert.True(t, got.Degraded)
		assert.Equal(t, "store degraded", got.DegradedReason)
	})

	t.Run("restarts once on expired snapshot", func(t *testing.T) {
		calls := 0
		stub := &pagedAlarmsStub{
			alarms: func(_ context.Context, cursor string) (AlarmPage, error) {
				calls++
				if calls == 1 {
					return AlarmPage{Alarms: []Alarm{{ID: "stale"}}, HasMore: true, Cursor: "c1"}, nil
				}
				if calls == 2 {
					return AlarmPage{}, opererr.Wrap(ErrSnapshotExpired, "expired", "rotated", "retry")
				}
				if cursor == "" {
					return AlarmPage{Alarms: []Alarm{{ID: "fresh"}}, Total: 1, Shown: 1}, nil
				}
				return AlarmPage{}, nil
			},
		}
		got, err := ReadAllAlarms(t.Context(), stub)
		require.NoError(t, err)
		assert.Equal(t, 3, calls)
		require.Len(t, got.Alarms, 1)
		assert.Equal(t, "fresh", got.Alarms[0].ID)
	})

	t.Run("fails when second attempt also expires", func(t *testing.T) {
		stub := &pagedAlarmsStub{
			alarms: func(_ context.Context, _ string) (AlarmPage, error) {
				return AlarmPage{}, opererr.Wrap(ErrSnapshotExpired, "expired", "rotated", "retry")
			},
		}
		_, err := ReadAllAlarms(t.Context(), stub)
		require.ErrorIs(t, err, ErrSnapshotExpired)
	})

	t.Run("refuses repeating cursor", func(t *testing.T) {
		stub := &pagedAlarmsStub{
			alarms: func(_ context.Context, _ string) (AlarmPage, error) {
				return AlarmPage{Alarms: []Alarm{{ID: "a1"}}, HasMore: true, Cursor: "same"}, nil
			},
		}
		_, err := ReadAllAlarms(t.Context(), stub)
		require.Error(t, err)
	})
}

type unreportedSettingsStub struct {
	*manageSource
}

func (unreportedSettingsStub) Settings(context.Context) (Settings, error) {
	return Settings{
		OfflineAlarmDelay: Given(5 * time.Minute),
		CPUAlarmPercent:   Given(90.0),
	}, nil
}

func TestAdminSettingsRendersUnreportedThresholds(t *testing.T) {
	req := manageRequest(t, "/fleet/admin/settings/")
	req.Source = partsOf(unreportedSettingsStub{manageSource: newManageSource()})
	comp, err := adminSettingsContent(t.Context(), req)
	require.NoError(t, err)
	body := renderMarkup(t, comp)
	assert.Contains(t, body, "CPU alarm threshold")
	assert.Contains(t, body, "Memory alarm threshold")
	assert.Contains(t, body, "Storage alarm threshold")
	assert.Contains(t, body, "Not reported")
}

// TestTaskSideControlsFollowCanCancelAndCanRetry verifies that live-hub tasks
// with CanCancel=false in Pending state hide Cancel and non-partial failed
// tasks with CanRetry=false hide Retry.
func TestTaskSideControlsFollowCanCancelAndCanRetry(t *testing.T) {
	src := newActivitySource()
	src.details = append(src.details,
		activityTask{
			task: Task{
				ID: "t-push-pending", Kind: "config-push", KindWords: "Config push",
				Actor: "hub", Target: edgeLon01, State: TaskStatePending,
				CanCancel: false, Devices: []string{edgeLon01}, Started: testNow,
			},
		},
		activityTask{
			task: Task{
				ID: "t-label-masked", Kind: "relayed-command", KindWords: "Relayed command",
				Actor: "thomas", Target: "show secret", State: TaskStateFailed,
				CanRetry: false, Partial: false, Devices: []string{edgeLon01},
				Finished: 1, Failed: 1, Started: testNow.Add(-time.Minute), Ended: testNow,
			},
		},
	)

	pendingBody := activityFragment(t, src, "/fleet/fragment/panel/tasks/?id=t-push-pending")
	assert.NotContains(t, pendingBody, `value="cancel t-push-pending"`)

	maskedBody := activityFragment(t, src, "/fleet/fragment/panel/tasks/?id=t-label-masked")
	assert.NotContains(t, maskedBody, `value="retry t-label-masked"`)
}
