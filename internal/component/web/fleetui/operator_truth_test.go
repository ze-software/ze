// Design: docs/architecture/fleet-interface.md -- what a page says and does is what the operator was shown
// Related: handler_events_test.go -- the stream and its visible test source
// Related: activity_live_test.go -- the sources with an incomplete alarm or task list

package fleetui

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/web"
)

// TestMergedHubEventReachesALimitedViewer publishes one alarm event about the hub
// and about devices together, as the hub's collector merges the changes of a
// second.
//
// VALIDATES: a viewer who may not read the whole hub gets the event when it is
// also about a device he may read, and no frame when it is about others only.
// PREVENTS: an alarm of his own device that never reaches his page because a hub
// alarm changed in the same second.
func TestMergedHubEventReachesALimitedViewer(t *testing.T) {
	src := newVisibleTestSource()
	src.setReadable("west-op", edgeLon01)
	src.setHubScope("west-op", false)
	parts := partsOf(src.testSource)
	parts.EventPart = src

	live := openCustomStream(t, parts, func(next http.Handler) http.Handler {
		return web.AccountMiddleware("west-op", withViewer(web.RouteDeps{}, next))
	}, nil)

	src.feed.Publish(Event{Kind: EventAlarmOpened, At: testNow, HubScope: true, Devices: []string{coreAms01}})
	for range eventHeartbeatTicks {
		live.tick()
	}
	assert.Equal(t, frameHeartbeat, live.frame(t), "nothing tells him of the hub or of a device he may not read")

	src.feed.Publish(Event{Kind: EventAlarmOpened, At: testNow, HubScope: true, Devices: []string{coreAms01, edgeLon01}})
	// Enough ticks for a heartbeat, so a stream that dropped the event answers that.
	for range eventHeartbeatTicks {
		live.tick()
	}
	assert.Equal(t, frameTreeContentNotify, live.frame(t))
}

// countedDevicesSource counts how often the devices of the estate are read.
type countedDevicesSource struct {
	*testSource
	reads atomic.Int64
}

func (source *countedDevicesSource) Devices(ctx context.Context) ([]Device, error) {
	source.reads.Add(1)

	return source.testSource.Devices(ctx)
}

// TestGroupScopeReadsMembersOnlyAfterAnEvent settles the scope of a group page
// with and without an event before it.
//
// VALIDATES: the members are read once after one or more events, and never while
// nothing changed.
// PREVENTS: an open group page that runs show fleet devices each second.
func TestGroupScopeReadsMembersOnlyAfterAnEvent(t *testing.T) {
	source := &countedDevicesSource{testSource: newTestSource()}
	parts := partsOf(source)

	scope, err := newEventScope(t.Context(), parts,
		Address{Kind: ObjectGroup, Group: []GroupLevel{{Key: "site", Value: "lon"}}, Tab: TabDashboard})
	require.NoError(t, err)
	opened := source.reads.Load()

	for range 5 {
		assert.Zero(t, scope.settle(t.Context(), parts))
	}
	assert.Equal(t, opened, source.reads.Load(), "no event, no read")

	scope.stale(Event{Kind: EventDeviceChanged, Devices: []string{coreAms01}})
	scope.stale(Event{Kind: EventDeviceChanged, Devices: []string{edgeLon01}})
	for range 5 {
		assert.Zero(t, scope.settle(t.Context(), parts))
	}
	assert.Equal(t, opened+1, source.reads.Load(), "one read for the events of one second")
}

// TestIncompleteAlarmListIsNoGoodNews opens each place that has no alarm to show
// while the alarm list may be incomplete.
//
// VALIDATES: the table, with and without a filter, the card of the dashboard and
// the side panel of a device say that an alarm can be open, and not that all is
// well.
// PREVENTS: a hub that lost its alarms and says that every condition is as it
// should be.
func TestIncompleteAlarmListIsNoGoodNews(t *testing.T) {
	parts := partsOf(&degradedAlarmsSource{activitySource: newActivitySource(), degraded: true, reason: "alarm store corrupt", zeroRows: true})

	for target, good := range map[string]string{
		"/fleet/estate/alarms/":                                                "as it should be",
		"/fleet/estate/alarms/?q=severity%3Acritical":                          "none of the alarms open here",
		"/fleet/fragment/dashboard-card/estate/dashboard/?item=alarms":         "Every device is quiet",
		"/fleet/fragment/side-panel/estate/devices/?id=" + edgeLon01:           "No alarm open",
		"/fleet/fragment/content/device/" + edgeLon01 + "/alarms/":             "as it should be",
		"/fleet/fragment/content/group/site=lon/alarms/?q=severity%3Acritical": "none of the alarms open here",
	} {
		body := bodyOver(t, parts, target)
		assert.NotContains(t, body, good, target)
		assert.Contains(t, body, "an alarm that is not listed can be open", target)
	}
}

// TestIncompleteTaskListIsNoGoodNews opens the task table and the task panel with
// no task while the task list may be incomplete.
//
// VALIDATES: both say that a task can exist that is not listed.
// PREVENTS: "All quiet" over a task store nobody could read whole.
func TestIncompleteTaskListIsNoGoodNews(t *testing.T) {
	parts := partsOf(&degradedTasksSource{activitySource: newActivitySource(), degraded: true, reason: "task store corrupt", zeroRows: true})

	for _, target := range []string{
		"/fleet/fragment/content/estate/tasks/",
		"/fleet/fragment/tasks/estate/dashboard/?item=running",
	} {
		body := bodyOver(t, parts, target)
		assert.NotContains(t, body, "All quiet", target)
		assert.Contains(t, body, "a task that is not listed can exist", target)
	}
}

// oneTaskSource keeps one task.
type oneTaskSource struct {
	*activitySource
	detail TaskDetail
}

func (source *oneTaskSource) Tasks(context.Context) (TasksAnswer, error) {
	return TasksAnswer{Tasks: []Task{source.detail.Task}, Total: 1}, nil
}

func (source *oneTaskSource) Task(context.Context, string, string) (TaskDetail, error) {
	return source.detail, nil
}

// oneTaskPanel answers the side panel of the task of detail, and the content of
// the task list, as an operator reads them.
func oneTaskPanel(t *testing.T, detail *TaskDetail) (panel, list string) {
	t.Helper()

	parts := partsOf(&oneTaskSource{activitySource: newActivitySource(), detail: *detail})
	panel = html.UnescapeString(bodyOver(t, parts, "/fleet/fragment/side-panel/tasks/?id="+detail.Task.ID))
	list = html.UnescapeString(bodyOver(t, parts, "/fleet/fragment/content/tasks/"))

	return panel, list
}

// TestWaitingTaskSaysWhatItWaitsFor opens a task whose device waits for a rollout,
// and one whose devices wait for different things.
//
// VALIDATES: the panel gives the one reason of the devices, and points at them
// when they differ. Neither place says that the version arrives on connect.
// PREVENTS: an operator who waits for a device to connect while it waits for him to
// start the rollout.
func TestWaitingTaskSaysWhatItWaitsFor(t *testing.T) {
	task := Task{
		ID: "T-wait", Kind: "config-push", Actor: "operator", Target: "a selection",
		Devices: []string{edgeLon01, edgeLon02}, State: TaskStateWaiting, Waiting: 2, Started: testNow,
	}

	panel, list := oneTaskPanel(t, &TaskDetail{Task: task, Results: []TaskResult{
		{Device: edgeLon01, State: TaskStateWaiting, Answer: "Waiting for a rollout"},
		{Device: edgeLon02, State: TaskStateWaiting, Answer: "Waiting for a rollout"},
	}})
	assert.GreaterOrEqual(t, strings.Count(panel, "Waiting for a rollout"), 3, "the task and each device")
	assert.NotContains(t, panel, "when it connects")
	assert.NotContains(t, list, "when it connects")

	panel, _ = oneTaskPanel(t, &TaskDetail{Task: task, Results: []TaskResult{
		{Device: edgeLon01, State: TaskStateWaiting, Answer: "Waiting for a rollout"},
		{Device: edgeLon02, State: TaskStateWaiting},
	}})
	assert.NotContains(t, panel, "when it connects")
	assert.Contains(t, panel, "the result of each device says what it waits for")
}

// retryConfirmed finds what the confirm dialog of Retry says it runs on.
var retryConfirmed = regexp.MustCompile(`data-confirm-action="Retry the task [^"]*" data-confirm-targets="([^"]*)"`)

// TestRetryNamesOrCountsEveryDevice opens a failed task with more devices than one
// page of results holds, and one with a device whose result is not known.
//
// VALIDATES: the dialog of Retry gives the count of every device the retry runs on
// and how many of them it does not name, and it names a device whose result the hub
// does not know, because the hub retries those too. The panel says that the other
// results can be read, and not that they are gone or that their devices wait.
// PREVENTS: a retry confirmed over 128 named devices that runs on 130.
func TestRetryNamesOrCountsEveryDevice(t *testing.T) {
	names := make([]string, 130)
	results := make([]TaskResult, 0, TaskResultsMax)
	for index := range names {
		names[index] = fmt.Sprintf("dev-%03d", index)
		if index < TaskResultsMax {
			results = append(results, TaskResult{Device: names[index], State: TaskStateFailed, Answer: "refused"})
		}
	}
	task := Task{
		ID: "T-many", Kind: "config-push", Actor: "operator", Target: "a selection", Devices: names,
		State: TaskStateFailed, Finished: 130, Failed: 130, CanRetry: true, Started: testNow, Ended: testNow,
	}

	panel, _ := oneTaskPanel(t, &TaskDetail{Task: task, Results: results, HasMore: true, Cursor: "c1", OmittedResults: 2})
	confirmed := retryConfirmed.FindStringSubmatch(panel)
	require.Len(t, confirmed, 2)
	assert.Contains(t, confirmed[1], "130 devices")
	assert.Contains(t, confirmed[1], names[TaskResultsMax-1])
	assert.Contains(t, confirmed[1], "Not named here, because they stand on the later pages of results: 2")
	assert.Contains(t, panel, "The first 128 of 130 devices.")
	assert.NotContains(t, panel, "no longer listed")
	assert.NotContains(t, panel, "Waiting for an answer")

	task.Devices, task.Finished, task.Failed, task.State = names[:3], 3, 1, TaskStatePartlyFailed
	panel, _ = oneTaskPanel(t, &TaskDetail{Task: task, Results: []TaskResult{
		{Device: names[0], State: TaskStateFailed}, {Device: names[1], State: TaskStateUnknown}, {Device: names[2], State: TaskStateSucceeded},
	}})
	confirmed = retryConfirmed.FindStringSubmatch(panel)
	require.Len(t, confirmed, 2)
	assert.Contains(t, confirmed[1], names[0]+", "+names[1])
	assert.NotContains(t, confirmed[1], names[2])
}

// TestClearedDefaultFilterStaysCleared refreshes the devices table after the
// operator cleared the default filter, and reads the links of the dashboard.
//
// VALIDATES: the content fragment a live update fetches keeps every device, and
// each link of a card that stands for every device opens every device. The tab
// itself still opens the default filter.
// PREVENTS: a table that narrows itself a second after the filter was cleared, and
// a count of 7 that opens 3 rows.
func TestClearedDefaultFilterStaysCleared(t *testing.T) {
	source := newWritableViewsSource()
	source.filters = []SavedFilter{{Name: "London", Filter: "site:lon", Default: true}}
	parts := partsOf(source)

	assert.Len(t, devicesRows(bodyOver(t, parts, "/fleet/fragment/content/estate/devices/?q=")), 7)
	assert.Len(t, devicesRows(bodyOver(t, parts, "/fleet/fragment/content/estate/devices/")), 3)
	assert.Contains(t, bodyOver(t, parts, "/fleet/estate/devices/?prev_q=site%3Alon&q="),
		`data-fleet-address="/fleet/estate/devices/?q="`, "a reload and a live update ask for the cleared table")

	dashboard := partsOf(newDashboardSource())
	dashboard.ViewsPart = source
	cards := bodyOver(t, dashboard, "/fleet/fragment/content/estate/dashboard/")
	assert.NotContains(t, cards, `href="/fleet/estate/devices/"`)
	assert.NotContains(t, cards, `href="/fleet/estate/devices/?sort=`)
	require.Contains(t, cards, `href="/fleet/estate/devices/?q="`)
	assert.Len(t, devicesRows(bodyOver(t, parts, "/fleet/estate/devices/?q=")), 7)
}

// TestEveryMatchIsWhatTheTableListed selects every match of a filter that keeps three
// devices. Before the action arrives one of them stops to match and another device
// starts to.
//
// VALIDATES: the action runs on the two devices that were drawn and still match,
// names the third as skipped, and does not touch the fourth. A form that does not
// say what was drawn, or holds a name nobody can read, is refused.
// PREVENTS: an action on a device the operator never saw, and a selection on a
// changing filter that is refused for ever.
func TestEveryMatchIsWhatTheTableListed(t *testing.T) {
	const action = "/fleet/action/devices/estate/devices/"
	source := newTestSource()
	parts := partsOf(source)
	form := everyMatchOf(t, parts, "/fleet/estate/devices/?q=site%3Alon")

	_, toast := postActionOver(t, parts, action, form)
	assert.Contains(t, toast, "Started system-version on 3 devices: ")
	assert.NotContains(t, toast, "Skipped")

	moved := append(slices.Clone(testDevices()), testConnected("new-lon-09", "1.4.2", 5, 5, "site=lon"))
	for index := range moved {
		if moved[index].Name == coreLon01 {
			moved[index].Labels = testLabels("site=par")
		}
	}
	source.customDevices = moved
	_, toast = postActionOver(t, parts, action, form)
	assert.Contains(t, toast, "Started system-version on 2 devices: "+edgeLon01+", "+edgeLon02+".")
	assert.Contains(t, toast, "Skipped, because no longer in this table: "+coreLon01+".")
	assert.NotContains(t, toast, "new-lon-09")

	form.Set("drawn", "%zz")
	_, toast = postActionOver(t, parts, action, form)
	assert.Contains(t, toast, "holds a device name that cannot be read")
	form.Del("drawn")
	_, toast = postActionOver(t, parts, action, form)
	assert.Contains(t, toast, "does not say which devices the table listed")
	assert.NotContains(t, toast, "Started ")
}

// TestRefusedQueryKeepsTheClearedFilter types a bad filter, then opens a bad sort,
// after the operator cleared the default filter.
//
// VALIDATES: the address the page carries names the empty filter, and the content
// fetched again from it holds every device.
// PREVENTS: a live update that applies the default filter under the words "7
// devices, unfiltered".
func TestRefusedQueryKeepsTheClearedFilter(t *testing.T) {
	source := newWritableViewsSource()
	source.filters = []SavedFilter{{Name: "London", Filter: "site:lon", Default: true}}
	parts := partsOf(source)
	address := regexp.MustCompile(`data-fleet-address="/fleet/(estate/devices/[^"]*)"`)

	for _, query := range []string{"?q=nosuchfield%3Ax", "?q=&sort=nosuch"} {
		body := bodyOver(t, parts, "/fleet/estate/devices/"+query)
		assert.Len(t, devicesRows(body), 7, query)
		carried := address.FindStringSubmatch(body)
		require.Len(t, carried, 2, query)
		assert.Contains(t, carried[1], "q=", query)
		again := bodyOver(t, parts, "/fleet/fragment/content/"+html.UnescapeString(carried[1]))
		assert.Len(t, devicesRows(again), 7, query)
	}
}

// TestIncompleteAlarmListMarksTheFigure draws the Estate card while the alarm list
// may be incomplete.
//
// VALIDATES: the Open alarms figure says that an alarm can be open that is not
// counted.
// PREVENTS: a plain 0 over an alarm store nobody could read whole.
func TestIncompleteAlarmListMarksTheFigure(t *testing.T) {
	for _, degraded := range []bool{true, false} {
		source := &degradedAlarmsSource{activitySource: newActivitySource(), degraded: degraded, zeroRows: true}
		request, err := NewPageRequest(t.Context(), partsOf(source), testAddress(t, pathEstate), "operator")
		require.NoError(t, err)
		figures := estateFigures(request, dashboardScopeFor(t, request))
		alarms := figures[len(figures)-1]
		assert.Equal(t, Own("0"), alarms.Value)
		assert.Equal(t, degraded, strings.Contains(alarms.Info, "can be open"))
	}
}

// openTree answers the tree fragment of view with the rows keys drawn open.
func openTree(t *testing.T, parts *Parts, view string, keys ...string) string {
	t.Helper()

	query := url.Values{"view": {view}, "open": keys}

	return bodyOver(t, parts, "/fleet/fragment/tree/estate/dashboard/?"+query.Encode())
}

// TestTreeFragmentHoldsTheOpenRows asks the tree with rows of each kind open.
//
// VALIDATES: one answer holds the rows under an open row of the third level and
// under an open range row, neither of which loads on its own. A key that names no
// row opens nothing, and the rows drawn have a bound, past which a row stays
// closed.
// PREVENTS: one request over the whole estate for each open row, each time the
// estate changes.
func TestTreeFragmentHoldsTheOpenRows(t *testing.T) {
	const (
		role  = "group/role=edge/dashboard/"
		third = "group/site=lon/role=edge/dashboard/"
	)
	small := openTree(t, partsOf(newTestSource()), TreeViewDefault, third, "group/site=nowhere/dashboard/")
	assert.Contains(t, small, `data-fleet-key="device/`+edgeLon01+`"`)
	assert.NotContains(t, small, `data-fleet-key="device/`+coreLon01+`"`)
	assert.NotContains(t, small, url.QueryEscape(third), "the open row does not load on its own")

	source := newTestSource()
	source.customDevices = manyDevices(1600)
	parts := partsOf(source)
	body := openTree(t, parts, "role", role, role+"?page=2")
	drawn := treeDeviceKey.FindAllStringSubmatch(body, -1)
	require.Len(t, drawn, 100)
	assert.Equal(t, "dev-0100", drawn[0][1])
	assert.NotContains(t, body, url.QueryEscape(role+"?page=2"))
	assert.Contains(t, body, url.QueryEscape(role+"?page=3"), "a closed range still loads on expansion")

	all := []string{role}
	for page := 1; page <= 16; page++ {
		all = append(all, fmt.Sprintf("%s?page=%d", role, page))
	}
	assert.Len(t, treeDeviceKey.FindAllString(openTree(t, parts, "role", all...), -1), 900, "16 range rows and 9 ranges fit")
}

// TestRangeRowOfTheEstateOpensEveryDevice draws a tree with more rows under the
// estate than one row holds, for an account with a default filter.
//
// VALIDATES: the link of a range row of the estate clears the default filter, and
// the rows of the range load.
// PREVENTS: a range of 100 groups that opens a table the default filter narrowed.
func TestRangeRowOfTheEstateOpensEveryDevice(t *testing.T) {
	source := newWritableViewsSource()
	source.filters = []SavedFilter{{Name: "None", Filter: "site:nowhere", Default: true}}
	for index := range 150 {
		name := fmt.Sprintf("dev-%03d", index)
		source.customDevices = append(source.customDevices, testConnected(name, "1.4.2", 5, 5, "role=r-"+name, "site=lon"))
	}
	parts := partsOf(source)

	body := openTree(t, parts, "role")
	link := regexp.MustCompile(`data-fleet-key="estate/dashboard/\?page=2"[\s\S]*?href="(/fleet/estate/devices/[^"]*)"`).FindStringSubmatch(body)
	require.Len(t, link, 2)
	assert.Contains(t, bodyOver(t, parts, html.UnescapeString(link[1])), "150 of 150 devices")

	branch := bodyOver(t, parts, "/fleet/fragment/tree-branch/estate/dashboard/?view=role&item="+url.QueryEscape("estate/dashboard/?page=2"))
	assert.Contains(t, branch, `data-fleet-key="group/role=r-dev-149/dashboard/"`)
	assert.NotContains(t, branch, `data-fleet-key="group/role=r-dev-099/dashboard/"`)
}

// TestSavedFilterKeepsItsName saves and renames filters whose names are taken.
//
// VALIDATES: Save and Rename ask for a name in the confirm dialog. A name that
// holds another filter is refused and that filter stays, also when the name comes
// from the start of a long filter. A rename keeps the filter and its default mark.
// What one save or rename does to the store is tested where it is kept
// (estate/saved_filter_steps_test.go).
// PREVENTS: a save that replaces another filter in silence, and a Rename that can
// never succeed.
func TestSavedFilterKeepsItsName(t *testing.T) {
	const (
		save   = "/fleet/action/devices/estate/devices/"
		manage = "/fleet/action/manage/admin/filters/"
	)
	views := newWritableViewsSource()
	parts := partsOf(views)

	page := bodyOver(t, parts, "/fleet/estate/devices/?q=site%3Alon")
	assert.Contains(t, page, `data-confirm-input="filter-name" data-confirm-value="site:lon"`)

	first := "name:" + strings.Repeat("edge-lon-01,", 6) + "edge-lon-01"
	second := first + ",edge-lon-02"
	_, toast := postActionOver(t, parts, save, url.Values{devicesFieldAction: {devicesActionFilterSave}, paramFilter: {first}})
	assert.Contains(t, toast, "Filter saved.")
	_, toast = postActionOver(t, parts, save, url.Values{devicesFieldAction: {devicesActionFilterSave}, paramFilter: {second}})
	assert.Contains(t, toast, "You already have a saved filter named ")
	require.Len(t, views.filters, 1)
	assert.Equal(t, first, views.filters[0].Filter)

	views.filters = []SavedFilter{{Name: "London", Filter: "site:lon", Default: true}, {Name: "Paris", Filter: "site:par"}}
	assert.Contains(t, bodyOver(t, parts, "/fleet/admin/filters/"), `data-confirm-input="filter-name" data-confirm-value="London"`)
	_, toast = postActionOver(t, parts, manage, url.Values{paramItem: {"rename-filter:London"}, "name": {"Paris"}})
	assert.Contains(t, toast, "You already have a saved filter named ")
	assert.Equal(t, []SavedFilter{{Name: "London", Filter: "site:lon", Default: true}, {Name: "Paris", Filter: "site:par"}}, views.filters)

	_, toast = postActionOver(t, parts, manage, url.Values{paramItem: {"rename-filter:London"}, "name": {"Our London"}})
	assert.Contains(t, toast, "Saved filter renamed.")
	assert.Equal(t, []SavedFilter{{Name: "Our London", Filter: "site:lon", Default: true}, {Name: "Paris", Filter: "site:par"}}, views.filters)
}

var (
	treeDeviceKey = regexp.MustCompile(`data-fleet-key="device/([^"]+)"`)
	treeLazyLink  = regexp.MustCompile(`data-fleet-lazy="([^"]+)"`)
)

// manyDevices answers count connected devices of one role at one site.
func manyDevices(count int) []Device {
	devices := make([]Device, count)
	for index := range devices {
		devices[index] = testConnected(fmt.Sprintf("dev-%04d", index), "1.4.2", 5, 5, "role=edge", "site=lon")
	}

	return devices
}

// treeDrawn answers the devices an answer of the tree draws itself, and adds to
// found those of every answer it loads on expansion. No answer may draw more than
// the bound of one.
func treeDrawn(t *testing.T, parts *Parts, target string, found map[string]struct{}) int {
	t.Helper()

	const boundOfOneAnswer = 200
	body := bodyOver(t, parts, target)
	drawn := treeDeviceKey.FindAllStringSubmatch(body, -1)
	assert.LessOrEqual(t, len(drawn), boundOfOneAnswer, "%s", target)
	for _, match := range drawn {
		found[match[1]] = struct{}{}
	}
	for _, match := range treeLazyLink.FindAllStringSubmatch(body, -1) {
		treeDrawn(t, parts, html.UnescapeString(match[1]), found)
	}

	return len(drawn)
}

// TestTreeOfALargeEstateIsBounded draws the tree of 450 devices of one role, under
// each built-in view, and under a filter that keeps 100 of them.
//
// VALIDATES: no answer draws more than its bound of devices, expanding the rows
// reaches every device, and a filter that keeps few devices draws them at once.
// PREVENTS: a page of several megabytes for a view that puts the whole estate under
// one row.
func TestTreeOfALargeEstateIsBounded(t *testing.T) {
	source := newTestSource()
	source.customDevices = manyDevices(450)
	parts := partsOf(source)

	for _, view := range []string{"role", "version", "state", "site-role"} {
		found := map[string]struct{}{}
		assert.Zero(t, treeDrawn(t, parts, "/fleet/fragment/tree/estate/dashboard/?view="+view, found), view)
		assert.Len(t, found, 450, view)
	}

	found := map[string]struct{}{}
	assert.Equal(t, 100, treeDrawn(t, parts, "/fleet/fragment/tree/estate/dashboard/?view=role&item=dev-03", found),
		"a filter that keeps few devices draws them")
	require.Len(t, found, 100, "dev-0300 to dev-0399")
}

// TestTreeFilterIsCarriedToTheRowsThatLoad narrows a tree to more devices than it
// draws expanded, and opens the page of a device that stands in a range row.
//
// VALIDATES: the rows that load on expansion hold the devices the filter keeps and
// no other, and the range row of the selected device is drawn open.
// PREVENTS: a filtered tree whose rows load devices the filter dropped.
func TestTreeFilterIsCarriedToTheRowsThatLoad(t *testing.T) {
	source := newTestSource()
	source.customDevices = append(manyDevices(450), testConnected("other-01", "1.4.2", 5, 5, "role=edge", "site=lon"))
	parts := partsOf(source)

	found := map[string]struct{}{}
	treeDrawn(t, parts, "/fleet/fragment/tree/estate/dashboard/?view=role&item=dev", found)
	assert.Len(t, found, 450)
	assert.NotContains(t, found, "other-01")

	selected := bodyOver(t, parts, "/fleet/fragment/tree/device/dev-0250/dashboard/?view=role")
	assert.Contains(t, selected, `data-fleet-key="device/dev-0250"`)
	assert.Len(t, treeDeviceKey.FindAllString(selected, -1), 100)
}

// TestAdministrationDevicesArePaged opens the Devices page of the administration
// over 120 devices.
//
// VALIDATES: a page holds 50 rows and the pager, and the last page the last device.
// PREVENTS: an administration page that draws the whole estate.
func TestAdministrationDevicesArePaged(t *testing.T) {
	source := newTestSource()
	source.customDevices = manyDevices(120)
	parts := partsOf(source)

	first := bodyOver(t, parts, "/fleet/fragment/content/admin/devices/")
	assert.Contains(t, first, "1 - 50 of 120 devices")
	assert.Contains(t, first, "dev-0049")
	assert.NotContains(t, first, "dev-0050")

	last := bodyOver(t, parts, "/fleet/fragment/content/admin/devices/?page=3")
	assert.Contains(t, last, "101 - 120 of 120 devices")
	assert.Contains(t, last, "dev-0119")
	assert.NotContains(t, last, "dev-0049")
}
