// Design: docs/architecture/fleet-interface.md -- what an operator reads while a part is missing or fails
// Related: absent_walk_test.go -- the registry walk, which judges every place of a page
// Related: source_parts_test.go -- the views and the access part, missing or refused

package fleetui

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/opererr"
)

// The problems the failing parts of these tests answer.
const (
	failingActivityWords = "The alarms and the tasks cannot be read."
	failingHistoryWords  = "The audit trail cannot be read."
	failingRolloutWords  = "The rollouts cannot be read."
)

// failingActivity is an activity part that answers an error to the questions of
// the snapshot and to the one about a task.
type failingActivity struct{ ActivityPart }

func (failingActivity) err() error {
	return opererr.New(failingActivityWords, "The store is closed.", "ze show doctor")
}

func (part failingActivity) Alarms(context.Context) ([]Alarm, error) { return nil, part.err() }

func (part failingActivity) Tasks(context.Context) ([]Task, error) { return nil, part.err() }

func (part failingActivity) Task(context.Context, string) (TaskDetail, error) {
	return TaskDetail{}, part.err()
}

// refusedActivityWords is the problem refusingActivity answers.
const refusedActivityWords = "Your authorization profile does not allow reading the alarms and the tasks."

// refusingActivity is an activity part that refuses the account every question.
type refusingActivity struct{}

func (refusingActivity) err() error {
	return opererr.Wrap(ErrUnauthorized, refusedActivityWords, "The hub denied the command.", "ask an administrator")
}

func (part refusingActivity) Alarms(context.Context) ([]Alarm, error) { return nil, part.err() }

func (part refusingActivity) AlarmHistory(context.Context, string) ([]AlarmEvent, error) {
	return nil, part.err()
}

func (part refusingActivity) Tasks(context.Context) ([]Task, error) { return nil, part.err() }

func (part refusingActivity) Task(context.Context, string) (TaskDetail, error) {
	return TaskDetail{}, part.err()
}

// failingConfigHistory is a config-history part whose audit trail fails.
type failingConfigHistory struct{ ConfigHistoryPart }

func (failingConfigHistory) AuditEntries(context.Context) ([]AuditEntry, error) {
	return nil, opererr.New(failingHistoryWords, "The store is closed.", "ze show doctor")
}

// failingRollouts is a rollout part that answers an error to every question.
type failingRollouts struct{ RolloutPart }

func (failingRollouts) Rollouts(context.Context) ([]Rollout, error) {
	return nil, opererr.New(failingRolloutWords, "The store is closed.", "ze show doctor")
}

func (failingRollouts) Rollout(context.Context, string) (RolloutDetail, error) {
	return RolloutDetail{}, opererr.New(failingRolloutWords, "The store is closed.", "ze show doctor")
}

// withoutActivity holds the two ways a set has no answer of the activity part,
// and what a page draws for each.
var withoutActivity = []struct {
	name  string
	part  ActivityPart
	class string
	words string
}{
	{name: "left out", class: "fleet-not-available-activity", words: wordNotAvailable},
	{name: "failing", part: failingActivity{}, class: "fleet-failed-activity", words: failingActivityWords},
}

// TestReadSnapshotMarksAbsentActivity reads the snapshot and asks for a device
// with open alarms and for one with a running task, while the activity part
// answers, is left out, and fails.
//
// VALIDATES: the snapshot stands, and its alarms, its tasks and the two counts
// of every device hold the state of the part. The page answers 200 with no alarm
// badge and no spinner, and the Tasks button carries no number and says why in
// its name.
// PREVENTS: every fleet page failing with the activity part, and a device whose
// alarms nobody could read counted as one with no alarm.
func TestReadSnapshotMarksAbsentActivity(t *testing.T) {
	const (
		badge   = `class="fleet-tree-alarms"`
		spinner = `class="fleet-spinner`
		number  = `class="fleet-tasks-count"`
		alarmed = "/fleet/device/" + coreLon01 + "/dashboard/"
		busy    = "/fleet/device/" + edgeLon01 + "/dashboard/"
	)
	page := func(t *testing.T, parts *Parts, target string) string {
		t.Helper()

		answer := getFleet(t, &fleetHandler{source: parts, pages: &pageRegistry{}}, target)
		require.Equal(t, http.StatusOK, answer.Code, "%s", target)

		return answer.Body.String()
	}

	whole := partsOf(newTestSource())
	require.Contains(t, page(t, whole, alarmed), badge)
	require.Contains(t, page(t, whole, busy), spinner)
	require.Contains(t, page(t, whole, busy), number)

	for _, tc := range withoutActivity {
		t.Run(tc.name, func(t *testing.T) {
			parts := partsOf(newTestSource())
			parts.ActivityPart = tc.part

			snapshot, err := ReadSnapshot(t.Context(), parts)
			require.NoError(t, err)
			require.NotNil(t, snapshot.Alarms.missing())
			assert.Contains(t, snapshot.Alarms.missing().Words(), tc.words)
			require.NotNil(t, snapshot.Tasks.missing())
			assert.Contains(t, snapshot.Tasks.missing().Words(), tc.words)

			require.Len(t, snapshot.Views, len(testDevices()))
			for index := range snapshot.Views {
				view := &snapshot.Views[index]
				require.NotNil(t, view.AlarmsOpen.missing(), view.Device.Name)
				assert.Contains(t, view.AlarmsOpen.missing().Words(), tc.words)
				require.NotNil(t, view.TasksActive.missing(), view.Device.Name)
				assert.Contains(t, view.TasksActive.missing().Words(), tc.words)
			}

			for _, target := range []string{alarmed, busy} {
				body := page(t, parts, target)
				assert.NotContains(t, body, badge, "%s", target)
				assert.NotContains(t, body, spinner, "%s", target)
				assert.NotContains(t, body, number, "%s", target)
				assert.Contains(t, body, `aria-label="Tasks. `+tc.words, "the Tasks button of %s says why", target)
				assert.Contains(t, body, tc.class, "%s", target)
			}
		})
	}
}

// TestRefusedActivityPartAnswersThePage asks for pages that show the alarms and
// the tasks while the activity part answers, and while it refuses the account.
//
// VALIDATES: each page answers 200, and the words of the refusal stand in the
// place of the alarms or the tasks and in the name of the Tasks button. Each
// trace of an alarm, of a task or of a count of them that a page shows with the
// part is on none of the pages without it.
// PREVENTS: a part that refuses one account taking the whole page with it, and
// an account that reads alarms or tasks its profile denies, or a 0 in their
// place.
func TestRefusedActivityPartAnswersThePage(t *testing.T) {
	const (
		alarmRow   = `<li class="fleet-alarm-row">`
		alarmKind  = `component-degraded`
		alarmBadge = `class="fleet-tree-alarms"`
		alarmCard  = `aria-label="Alarms"><header class="fleet-card-head"><h2 [^>]*><a [^>]*>Alarms</a></h2>\s*<span class="fleet-count-badge">\d`
		alarmTotal = `>Open alarms</dt>\s*<dd [^>]*>\s*(<a [^>]*>)?\s*\d`
		alarmCount = `\d+ alarms`
		taskRow    = `<li class="fleet-task-row">`
		taskKind   = `Config push`
		taskCount  = `\d+ tasks`
		taskButton = `class="fleet-tasks-count">\d`
		taskTab    = `<span class="fleet-pill">\s*\d`
		spinner    = `class="fleet-spinner`

		// missing matches the state of the part where a list or a table draws it.
		missing = `\s*<span class="[^"]*fleet-failed-activity">`
	)
	traces := []string{
		alarmRow, alarmKind, alarmBadge, alarmCard, alarmTotal, alarmCount,
		taskRow, taskKind, taskCount, taskButton, taskTab, spinner, `No open alarms`,
	}

	require.Equal(t, http.StatusForbidden, refusalStatus(refusingActivity{}.err()), "the error is a refusal of the account")

	for _, tc := range []struct {
		target string
		source everyPart
		shown  []string
		place  string
	}{
		{
			target: pathEstate, source: newDashboardSource(),
			shown: []string{alarmRow, alarmKind, alarmCard, alarmTotal},
			place: `<div class="fleet-card-body">\s*<p class="fleet-list-missing">`,
		},
		{
			target: "/fleet/device/" + coreLon01 + "/dashboard/", source: newDashboardSource(),
			shown: []string{alarmRow, alarmKind, alarmBadge, alarmCard},
			place: `<div class="fleet-card-body">\s*<p class="fleet-list-missing">`,
		},
		{
			target: "/fleet/estate/alarms/", source: newActivitySource(),
			shown: []string{alarmKind, alarmCount},
			place: `<td class="fleet-table-missing"[^>]*>`,
		},
		{
			// The list of the page follows the pager, and that of the task panel
			// opens the body of the panel.
			target: "/fleet/tasks/", source: newActivitySource(),
			shown: []string{taskCount},
			place: `</div>\s*<p class="fleet-list-missing">`,
		},
	} {
		t.Run(tc.target, func(t *testing.T) {
			whole := getFleet(t, newFleetHandler(partsOf(tc.source)), tc.target)
			require.Equal(t, http.StatusOK, whole.Code)
			require.NotContains(t, whole.Body.String(), refusedActivityWords)
			// Every page has the header, the task panel and the tree.
			for _, trace := range append([]string{taskRow, taskKind, taskButton, taskTab, spinner}, tc.shown...) {
				require.Regexp(t, trace, whole.Body.String(), "with the part, the page shows it")
			}

			parts := partsOf(tc.source)
			parts.ActivityPart = refusingActivity{}
			refused := getFleet(t, newFleetHandler(parts), tc.target)
			require.Equal(t, http.StatusOK, refused.Code)

			body := refused.Body.String()
			assert.Regexp(t, tc.place+missing+refusedActivityWords, body, "the refusal stands where the answer stood")
			assert.Contains(t, body, `aria-label="Tasks. `+refusedActivityWords)
			for _, trace := range traces {
				assert.NotRegexp(t, trace, body)
			}
		})
	}
}

// TestAbsentPartOffThePages asks for what an operator reaches outside a page
// while the part behind it is left out, and while it fails.
//
// VALIDATES: the audit export is refused with 503 and an operator error that
// says what is wrong and what fixes it, and nothing is offered for download. The
// audit page answers 200 with the state of the part and no link to the export. A
// task action answers an error toast. A console command answers a terminal entry
// that holds the reason and no output of a device. The event stream answers 503,
// and a page names the stream only when the hub has the part.
// PREVENTS: an empty audit file, which reads as "nothing happened", and a task
// action, a command or a stream that panics on a hub without its part. A page
// that says its updates stopped on a hub that never had any.
func TestAbsentPartOffThePages(t *testing.T) {
	const auditPage = "/fleet/admin/audit/"

	t.Run("export", func(t *testing.T) {
		require.Contains(t, getFleet(t, manageHandler(), auditPage).Body.String(), AuditExportPath,
			"with the part, the page links the export")

		for _, tc := range []struct {
			name  string
			part  ConfigHistoryPart
			class string
			page  string
			words []string
		}{
			{
				name: "left out", class: "fleet-not-available-config-history", page: wordNotAvailable,
				words: []string{"The audit export is not available on this hub yet.", "upgrade the hub"},
			},
			{
				name: "failing", part: failingConfigHistory{}, class: "fleet-failed-config-history", page: failingHistoryWords,
				words: []string{failingHistoryWords, "ze show doctor"},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				handler := manageHandler()
				handler.source.ConfigHistoryPart = tc.part

				for _, format := range []string{auditFormatCSV, auditFormatJSON} {
					answer := getFleet(t, newAuditExportHandler(handler.source), AuditExportPath+"?format="+format)
					assert.Equal(t, http.StatusServiceUnavailable, answer.Code, "%s", format)
					assert.Empty(t, answer.Header().Get("Content-Disposition"), "%s: nothing to download", format)
					for _, words := range tc.words {
						assert.Contains(t, answer.Body.String(), words, "%s", format)
					}
				}

				page := getFleet(t, handler, auditPage)
				assert.Equal(t, http.StatusOK, page.Code)
				assert.Contains(t, page.Body.String(), tc.class)
				assert.Contains(t, page.Body.String(), tc.page)
				assert.NotContains(t, page.Body.String(), AuditExportPath)
				assert.NotContains(t, page.Body.String(), "0 of 0 entries")
			})
		}
	})

	t.Run("task action", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			part  ActivityPart
			words string
		}{
			{name: "left out", words: "The task action is not available on this hub yet."},
			{name: "failing", part: failingActivity{}, words: failingActivityWords},
		} {
			t.Run(tc.name, func(t *testing.T) {
				parts := partsOf(newTestSource())
				parts.ActivityPart = tc.part
				request := &PageRequest{Address: Address{Kind: ObjectTasks}, Source: parts, Username: testUser}

				toast := taskActionToast(t.Context(), request, taskVerbCancel+taskItemSeparator+"t1")
				assert.Equal(t, ToastError, toast.Level)
				assert.Contains(t, toast.Message, tc.words)
			})
		}
	})

	t.Run("console", consoleWithoutPart)
	t.Run("events", eventsWithoutPart)
}

// TestAttentionCardSaysMissingRollouts draws the Needs attention card of the
// estate while the rollout part answers, is left out, and fails.
//
// VALIDATES: without the rollouts, a line names the paused rollouts, holds the
// state of the part and shows no count, and every line about devices stays.
// PREVENTS: a card that lists no paused rollout, or says that nothing needs
// attention, because nobody could read the rollouts.
func TestAttentionCardSaysMissingRollouts(t *testing.T) {
	const target = "/fleet/fragment/" + fragmentDashboardCard + "/estate/dashboard/?item=" + cardAttention

	card := func(t *testing.T, change func(*Parts)) string {
		t.Helper()

		handler := dashboardHandler(newDashboardSource())
		change(handler.source)
		answer := getFleet(t, http.HandlerFunc(handler.serveFragment), target)
		require.Equal(t, http.StatusOK, answer.Code)

		return answer.Body.String()
	}
	whole := card(t, func(*Parts) {})
	require.Contains(t, whole, AttentionRolloutPaused.String())
	require.Contains(t, whole, AttentionDeviceDiverged.String())

	for _, tc := range []struct {
		name  string
		part  RolloutPart
		class string
		words string
	}{
		{name: "left out", class: "fleet-not-available-rollout", words: wordNotAvailable},
		{name: "failing", part: failingRollouts{}, class: "fleet-failed-rollout", words: failingRolloutWords},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := card(t, func(parts *Parts) { parts.RolloutPart = tc.part })
			assert.Contains(t, body, AttentionRolloutPaused.String())
			assert.Contains(t, body, tc.class)
			assert.Contains(t, body, tc.words)
			assert.Contains(t, body, AttentionDeviceDiverged.String(), "the lines about devices stay")
		})
	}
}

// failingTaskResults is an activity part that answers the list of tasks and
// fails for the results of each.
type failingTaskResults struct{ ActivityPart }

func (failingTaskResults) Task(context.Context, string) (TaskDetail, error) {
	return TaskDetail{}, failingActivity{}.err()
}

// TestTaskListKeepsItsRowsWithoutResults asks for the Tasks page while the hub
// answers its tasks but not their results.
//
// VALIDATES: every task keeps its row, and the list says once why the results
// are missing.
// PREVENTS: a task list lost because one question about a task failed, and a
// row with no result that reads as a task no device answered.
func TestTaskListKeepsItsRowsWithoutResults(t *testing.T) {
	const target = "/fleet/fragment/content/tasks/"

	source := newActivitySource()
	whole := activityFragment(t, source, target)
	require.Positive(t, taskRows(whole))
	require.NotContains(t, whole, failingActivityWords)

	parts := partsOf(source)
	parts.ActivityPart = failingTaskResults{ActivityPart: source}
	answer := getFleet(t, http.HandlerFunc(newFleetHandler(parts).serveFragment), target)
	require.Equal(t, http.StatusOK, answer.Code)

	body := answer.Body.String()
	assert.Equal(t, taskRows(whole), taskRows(body), "every task keeps its row")
	assert.Equal(t, 1, strings.Count(body, `class="fleet-list-missing"`), "the list says it once")
	assert.Contains(t, body, failingActivityWords)
}
