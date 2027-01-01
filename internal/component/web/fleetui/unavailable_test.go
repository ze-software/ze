// Design: docs/architecture/fleet-interface.md -- what an operator reads while a part is missing or fails
// Related: absent_walk_test.go -- the registry walk, which judges every place of a page
// Related: source_parts_test.go -- the views and the access part, missing or refused

package fleetui

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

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

func (part failingActivity) Alarms(context.Context, string) (AlarmPage, error) {
	return AlarmPage{}, part.err()
}

func (part failingActivity) Tasks(context.Context) (TasksAnswer, error) {
	return TasksAnswer{}, part.err()
}

func (part failingActivity) Task(context.Context, string, string) (TaskDetail, error) {
	return TaskDetail{}, part.err()
}

func (part failingActivity) DiagnosticTools(context.Context) ([]DiagnosticTool, error) {
	return nil, part.err()
}

func (part failingActivity) RunDiagnostic(context.Context, string, []string) (Task, error) {
	return Task{}, part.err()
}

// refusedActivityWords is the problem refusingActivity answers.
const refusedActivityWords = "Your authorization profile does not allow reading the alarms and the tasks."

// refusingActivity is an activity part that refuses the account every question.
type refusingActivity struct{}

func (refusingActivity) err() error {
	return opererr.Wrap(ErrUnauthorized, refusedActivityWords, "The hub denied the command.", "ask an administrator")
}

func (part refusingActivity) Alarms(context.Context, string) (AlarmPage, error) {
	return AlarmPage{}, part.err()
}

func (part refusingActivity) AlarmHistory(context.Context, string) (AlarmHistory, error) {
	return AlarmHistory{}, part.err()
}

func (part refusingActivity) Tasks(context.Context) (TasksAnswer, error) {
	return TasksAnswer{}, part.err()
}

func (part refusingActivity) Task(context.Context, string, string) (TaskDetail, error) {
	return TaskDetail{}, part.err()
}

func (part refusingActivity) CanCancelTask(context.Context) (bool, error) { return false, part.err() }

func (part refusingActivity) CancelTask(context.Context, string) (Task, error) {
	return Task{}, part.err()
}

func (part refusingActivity) CanRetryTask(context.Context) (bool, error) { return false, part.err() }

func (part refusingActivity) RetryTask(context.Context, string) (TaskActionResult, error) {
	return TaskActionResult{}, part.err()
}

func (part refusingActivity) DiagnosticTools(context.Context) ([]DiagnosticTool, error) {
	return nil, part.err()
}

func (part refusingActivity) RunDiagnostic(context.Context, string, []string) (Task, error) {
	return Task{}, part.err()
}

// failingConfigHistory is a config-history part whose audit trail fails.
type failingConfigHistory struct{ ConfigHistoryPart }

func (failingConfigHistory) AuditEntries(context.Context, AuditQuery) (AuditPage, error) {
	return AuditPage{}, opererr.New(failingHistoryWords, "The store is closed.", "ze show doctor")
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

// The problems the device-fact parts of these tests answer.
const (
	failingSampleWords = "The samples cannot be read."
	refusedSampleWords = "Your authorization profile does not allow reading the samples."
	failingGrantWords  = "The relay grants cannot be read."
	refusedGrantWords  = "Your authorization profile does not allow reading the relay grants."
)

// refusingPart answers the error of a part that refuses the account with
// problem.
func refusingPart(problem string) error {
	return opererr.Wrap(ErrUnauthorized, problem, "The hub denied the command.", "ask an administrator")
}

// failingSamples is a latest-sample part that answers err to every question.
type failingSamples struct{ err error }

func (part failingSamples) LatestSamples(context.Context) (map[string]LatestSample, error) {
	return nil, part.err
}

func (part failingSamples) LatestSampleOf(context.Context, string) (LatestSample, error) {
	return LatestSample{}, part.err
}

// withoutSamples holds the three ways a set has no answer of the latest-sample
// part, and what a page draws for each.
var withoutSamples = []struct {
	name  string
	part  LatestSamplePart
	class string
	words string
}{
	{name: "left out", class: "fleet-not-available-latest-sample", words: "Not available on this hub yet."},
	{
		name: "failing", part: failingSamples{err: failingPart(failingSampleWords)},
		class: "fleet-failed-latest-sample", words: failingSampleWords + " The store is closed. Fix: ze show doctor",
	},
	{
		name: "refusing", part: failingSamples{err: refusingPart(refusedSampleWords)},
		class: "fleet-failed-latest-sample",
		words: refusedSampleWords + " The hub denied the command. Fix: ask an administrator",
	},
}

// bodyOver answers the page at target over parts, or the fragment when target
// is the address of one. The answer MUST be 200.
func bodyOver(t *testing.T, parts *Parts, target string) string {
	t.Helper()

	handler := newFleetHandler(parts)
	serve := http.Handler(handler)
	if strings.HasPrefix(target, "/fleet/fragment/") {
		serve = http.HandlerFunc(handler.serveFragment)
	}
	answer := getFleet(t, serve, target)
	require.Equal(t, http.StatusOK, answer.Code, "%s", target)

	return answer.Body.String()
}

// TestLatestSampleMissing opens each place that shows a figure of a last sample
// while the latest-sample part answers, is left out, fails, and refuses the
// account.
//
// VALIDATES: without an answer, the CPU, Memory and Uptime cells of the devices
// table, the Now section, the usage, Peers and Interfaces cards, the uptime of
// the Quick info card and of the System tab, "Peers up" and the ranking each
// hold the state of the part. The figures of the other parts stay. A device
// that never sent a sample reads "has not reported a sample yet" only when the
// part answered. An offline device has no uptime, whatever became of the part.
// PREVENTS: a device said to have sent no sample because nobody could read the
// samples, and an estate whose peers read as not reported for the same reason.
func TestLatestSampleMissing(t *testing.T) {
	const (
		missingLine = `<p class="fleet-list-missing">`
		noSample    = "This device has not reported a sample yet."
		ranking     = `aria-label="Rank by"`
		ranked      = "fleet-dashboard-rows"
	)
	card := func(page, name string) string {
		return FragmentLink(fragmentDashboardCard, testAddress(t, page), name)
	}
	deviceCard := func(device, name string) string {
		return card(deviceTarget(device, TabDashboard), name)
	}
	row := func(body, name string) string {
		for _, markup := range sampledRowMarkup.FindAllString(body, -1) {
			if strings.Contains(markup, `name="row" value="`+name+`"`) {
				return markup
			}
		}
		require.Fail(t, "the devices table has no row", name)

		return ""
	}
	figureCards := []string{cardPeers, cardInterfaces, cardMemory, cardStorage}

	whole := partsOf(newDashboardSource())
	for _, name := range figureCards {
		assert.Contains(t, bodyOver(t, whole, deviceCard(cpe0200, name)), noSample, "%s: the part answered", name)
		assert.NotContains(t, bodyOver(t, whole, deviceCard(edgeLon01, name)), noSample, "%s", name)
	}
	assert.Contains(t, sampledText(bodyOver(t, whole, deviceCard(cpe0200, cardQuickInfo))), "Uptime Not reported")
	assert.Contains(t, sampledText(bodyOver(t, whole, deviceCard(coreAms01, cardQuickInfo))), "Uptime - ")
	assert.Contains(t, bodyOver(t, whole, card(pathEstate, cardBusiest)), ranked)

	for _, tc := range withoutSamples {
		t.Run(tc.name, func(t *testing.T) {
			parts := partsOf(newDashboardSource())
			parts.LatestSamplePart = tc.part

			t.Run("devices table", func(t *testing.T) {
				line := row(bodyOver(t, parts, devicesTestPath), edgeLon01)
				cells := sampledCellMarkup.FindAllString(line, -1)
				require.Greater(t, len(cells), sampledUptimeCell+3)
				// The Last seen cell stands between the uptime and the CPU.
				for _, at := range []int{sampledUptimeCell, sampledUptimeCell + 2, sampledUptimeCell + 3} {
					assert.Contains(t, cells[at], tc.class, "cell %d", at)
					assert.Contains(t, cells[at], tc.words, "cell %d", at)
				}
				assert.Equal(t, 3, strings.Count(line, tc.class), "no other cell is of the part")
				assert.Contains(t, line, "1.4.2", "the version is of another part")
			})

			t.Run("side panel", func(t *testing.T) {
				now := sampledNowMarkup.FindString(bodyOver(t, parts, devicesTestPath+"?id="+edgeLon01))
				require.NotEmpty(t, now)
				assert.Equal(t, 5, strings.Count(now, tc.class), "the time of the sample, three usage bars and the uptime")
				assert.Contains(t, sampledText(now), "Uptime "+tc.words)
				assert.NotContains(t, now, "ot reported")

				away := sampledNowMarkup.FindString(bodyOver(t, parts, devicesTestPath+"?id="+coreAms01))
				assert.Contains(t, sampledText(away), "Uptime -", "an offline device has no uptime")
			})

			t.Run("device cards", func(t *testing.T) {
				for _, device := range []string{edgeLon01, cpe0200} {
					for _, name := range figureCards {
						markup := bodyOver(t, parts, deviceCard(device, name))
						assert.Contains(t, markup, missingLine, "%s of %s", name, device)
						assert.Contains(t, markup, tc.class, "%s of %s", name, device)
						assert.Contains(t, sampledText(markup), tc.words, "%s of %s", name, device)
						assert.NotContains(t, markup, noSample, "%s of %s", name, device)
						assert.NotContains(t, markup, "Not reported", "%s of %s", name, device)
					}
					assert.Contains(t, sampledText(bodyOver(t, parts, deviceCard(device, cardQuickInfo))), "Uptime "+tc.words, "%s", device)
				}

				away := bodyOver(t, parts, deviceCard(coreAms01, cardQuickInfo))
				assert.Contains(t, sampledText(away), "Uptime - ", "an offline device has no uptime")
				assert.NotContains(t, away, tc.class)
			})

			t.Run("System tab", func(t *testing.T) {
				system := partsOf(newDeviceTestSource())
				system.LatestSamplePart = tc.part
				body := bodyOver(t, system, deviceTarget(edgeLon01, tabDeviceSystem))
				assert.Contains(t, sampledText(body), "Uptime "+tc.words)
				assert.Contains(t, body, "ZE1000-0001", "the inventory is of another part")
			})

			t.Run("estate and group cards", func(t *testing.T) {
				for page, name := range map[string]string{pathEstate: cardEstate, pathDashboardGroup: cardGroup} {
					markup := bodyOver(t, parts, card(page, name))
					assert.Contains(t, sampledText(markup), "Peers up "+tc.words, "%s", name)
					assert.Equal(t, 1, strings.Count(markup, tc.class), "%s: no other figure is of the part", name)

					busiest := bodyOver(t, parts, card(page, cardBusiest))
					assert.Contains(t, busiest, missingLine, "%s", name)
					assert.Contains(t, busiest, tc.class, "%s", name)
					assert.Contains(t, sampledText(busiest), tc.words, "%s", name)
					assert.Contains(t, busiest, ranking, "%s: the choices stay, each with the state in place of its link", name)
					assert.NotContains(t, busiest, "fleet-dashboard-choice-link", "%s: no choice leads to a sort", name)
					assert.Contains(t, busiest, `aria-current="true"`, "%s: the choice in use is marked", name)
					for _, metric := range dashboardRankMetrics {
						assert.Contains(t, sampledText(busiest), metric.String()+" - "+tc.words, "%s", name)
					}
					assert.NotContains(t, busiest, "sort=", "%s: the title opens the table unsorted", name)
					assert.NotContains(t, busiest, ranked, "%s", name)
					assert.NotContains(t, busiest, "Not reported", "%s", name)
				}
			})
		})
	}
}

// answeringGrants is a relay-grant part that answers grants, or err when it is
// set.
type answeringGrants struct {
	grants map[string]RelayGrant
	err    error
}

func (part answeringGrants) RelayGrants(context.Context) (map[string]RelayGrant, error) {
	return part.grants, part.err
}

func (part answeringGrants) RelayGrantOf(_ context.Context, name string) (RelayGrant, error) {
	return part.grants[name], part.err
}

// countingConsole is a device view part that counts the commands it is sent.
type countingConsole struct {
	DeviceViewPart
	asked int
}

func (part *countingConsole) Console(ctx context.Context, device, command string) (ConsoleAnswer, error) {
	part.asked++

	return part.DeviceViewPart.Console(ctx, device, command)
}

// The words of a device that grants no profile.
const (
	relayRefusedRow     = "None: the device refuses relayed commands"
	relayRefusedConsole = "none granted"
)

// TestRelayGrantNotReported opens the side panel, the System tab and the Console
// tab of cpe-0113, which refuses a relayed command, while its grant is not
// reported, cannot be read, or names no profile.
//
// VALIDATES: each place says what became of the grant and none says that the
// device refuses. The Console keeps its terminal and its suggestions, and sends
// the device nothing. A posted command still reaches the device, which judges
// it. A grant the device refused is told as a refusal, and is the one the
// Console sends its probe for, once. Without the device view part, the Console
// shows the state of that part and nothing of the grant.
// PREVENTS: a device said to refuse commands because nobody reported or could
// read its grant, and a console closed on that ground.
func TestRelayGrantNotReported(t *testing.T) {
	const (
		terminal   = `data-terminal-url="/fleet/console/` + cpe0113 + `"`
		suggestion = "data-terminal-fill"
		rowLabel   = "Relay profile granted "
	)
	panel := devicesTestPath + "?id=" + cpe0113
	system := deviceTarget(cpe0113, tabDeviceSystem)
	console := deviceTarget(cpe0113, tabDeviceConsole)

	over := func(part RelayGrantPart) (*Parts, *countingConsole) {
		source := newDeviceTestSource()
		counter := &countingConsole{DeviceViewPart: source}
		parts := partsOf(source)
		parts.RelayGrantPart, parts.DeviceViewPart = part, counter

		return parts, counter
	}

	for _, tc := range []struct {
		name  string
		part  RelayGrantPart
		class string
		words string
	}{
		{
			name: "not reported", words: "Not reported",
			part: answeringGrants{grants: map[string]RelayGrant{cpe0113: {RelayGranted: true, RelayProfile: testRelayProfile}}},
		},
		{name: "not in the answer", part: answeringGrants{}, words: "Not reported"},
		{
			name: "granted with no name", words: "granted, with no profile name reported",
			part: answeringGrants{grants: map[string]RelayGrant{cpe0113: {Reported: true, RelayGranted: true}}},
		},
		{name: "left out", class: "fleet-not-available-relay-grant", words: "Not available on this hub yet."},
		{
			name: "failing", part: answeringGrants{err: failingPart(failingGrantWords)},
			class: "fleet-failed-relay-grant", words: failingGrantWords + " The store is closed. Fix: ze show doctor",
		},
		{
			name: "refusing", part: answeringGrants{err: refusingPart(refusedGrantWords)},
			class: "fleet-failed-relay-grant",
			words: refusedGrantWords + " The hub denied the command. Fix: ask an administrator",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parts, counter := over(tc.part)

			for _, target := range []string{panel, system} {
				body := bodyOver(t, parts, target)
				assert.Contains(t, sampledText(body), rowLabel+tc.words, "%s", target)
				assert.Contains(t, body, tc.class, "%s", target)
				assert.NotContains(t, body, relayRefusedRow, "%s", target)
			}

			body := bodyOver(t, parts, console)
			assert.Contains(t, sampledText(body), "Profile "+tc.words)
			assert.Contains(t, body, tc.class)
			requireAll(t, body, terminal, suggestion)
			assert.NotContains(t, body, relayRefusedConsole)
			assert.NotContains(t, body, testRefusal)
			assert.Zero(t, counter.asked, "the tab sends the device nothing")

			assert.Contains(t, consoleAnswerOver(t, parts, "show version"), testVersionLine)
			assert.Equal(t, 1, counter.asked, "a posted command reaches the device")

			parts.DeviceViewPart = nil
			body = bodyOver(t, parts, console)
			assert.Contains(t, body, "fleet-not-available-device-view")
			assert.NotContains(t, body, "relay-grant")
			assert.NotContains(t, body, "fleet-terminal-who", "no header, so no profile")
		})
	}

	t.Run("refused", func(t *testing.T) {
		parts, counter := over(answeringGrants{grants: map[string]RelayGrant{cpe0113: {Reported: true}}})

		for _, target := range []string{panel, system} {
			assert.Contains(t, sampledText(bodyOver(t, parts, target)), rowLabel+relayRefusedRow, "%s", target)
		}
		require.Zero(t, counter.asked, "only the Console sends the probe")

		body := bodyOver(t, parts, console)
		assert.Contains(t, sampledText(body), "Profile "+relayRefusedConsole)
		requireAll(t, body, testRefusal, testGrantLine)
		assert.NotContains(t, body, suggestion)
		assert.Equal(t, 1, counter.asked)
	})
}

// failingTaskResults is an activity part that answers the list of tasks and
// fails for the results of each.
type failingTaskResults struct{ ActivityPart }

func (failingTaskResults) Task(context.Context, string, string) (TaskDetail, error) {
	return TaskDetail{}, failingActivity{}.err()
}

// stagingLabels is a label edit part that counts the edits it is asked for.
type stagingLabels struct {
	LabelEditPart
	asked int
}

func (part *stagingLabels) SetLabel(context.Context, []string, Label) (LabelEdit, error) {
	part.asked++

	return LabelEdit{}, nil
}

func (part *stagingLabels) RemoveLabel(context.Context, []string, string) (LabelEdit, error) {
	part.asked++

	return LabelEdit{}, nil
}

// TestLabelActionWithoutKeyRefused posts both label actions with missing key
// or value inputs over checked rows on a hub that can stage them.
//
// VALIDATES: each is refused naming the missing label field, the rows stay
// ticked, and the part is not asked for an edit.
// PREVENTS: a page that says a label edit was carried out when it named no
// label key or value, and an edit under an empty key.
// MUTATION: the labelKey/labelValue checks removed from devicesLabelToast.
func TestLabelActionWithoutKeyRefused(t *testing.T) {
	for _, action := range []string{"label-add", "label-remove"} {
		part := &stagingLabels{}
		parts := partsOf(newTestSource())
		parts.LabelEditPart = part

		answer, body := postActionOver(t, parts, actionPath+devicesActionName+"/estate/devices/", url.Values{
			devicesFieldAction: {action}, devicesFieldRow: {edgeLon01},
		})
		assert.Contains(t, body, "fleet-toast--"+ToastError.Key(), action)
		assert.Contains(t, body, "No label key was named.", action)
		assert.Contains(t, body, "choose Add label or Remove label", action)
		assert.NotContains(t, body, devicesPrototypeWord, action)
		assert.Empty(t, answer.Header().Get(actionSelectionDoneHeader), action)

		_, body = postActionOver(t, parts, actionPath+devicesActionName+"/estate/devices/", url.Values{
			devicesFieldAction: {action},
		})
		assert.Contains(t, body, "No device was selected.", action)
		assert.Zero(t, part.asked, action)
	}

	part := &stagingLabels{}
	parts := partsOf(newTestSource())
	parts.LabelEditPart = part
	answer, body := postActionOver(t, parts, actionPath+devicesActionName+"/estate/devices/", url.Values{
		devicesFieldAction: {"label-add"}, devicesFieldRow: {edgeLon01}, devicesFieldLabelKey: {"site"},
	})
	assert.Contains(t, body, "fleet-toast--"+ToastError.Key())
	assert.Contains(t, body, "No label value was named.")
	assert.Empty(t, answer.Header().Get(actionSelectionDoneHeader))
	assert.Zero(t, part.asked)
}

// TestTaskListKeepsItsRowsWithoutResults asks for the Tasks page while the hub
// answers its tasks but fails per-device results on demand.
//
// VALIDATES: every task keeps its row linking to its on-demand results fragment,
// and expanding that row says once why the results are missing rather than
// claiming no device answered.
// PREVENTS: a task list lost because one question about a task failed, and an
// expanded row with a failing result read that looks like no result yet.
func TestTaskListKeepsItsRowsWithoutResults(t *testing.T) {
	const (
		target        = "/fleet/fragment/content/tasks/"
		resultsTarget = "/fleet/fragment/task-results/tasks/?item=t1"
	)

	source := newActivitySource()
	whole := activityFragment(t, source, target)
	require.Positive(t, taskRows(whole))
	require.NotContains(t, whole, failingActivityWords)
	wholeResults := activityFragment(t, source, resultsTarget)
	require.Contains(t, wholeResults, edgeLon01)
	require.NotContains(t, wholeResults, failingActivityWords)

	parts := partsOf(source)
	parts.ActivityPart = failingTaskResults{ActivityPart: source}
	answer := getFleet(t, http.HandlerFunc(newFleetHandler(parts).serveFragment), target)
	require.Equal(t, http.StatusOK, answer.Code)

	body := answer.Body.String()
	assert.Equal(t, taskRows(whole), taskRows(body), "every task keeps its row")
	assert.Contains(t, body, `data-fleet-task-results="`+resultsTarget+`"`, "row links to on-demand results")
	assert.NotContains(t, body, failingActivityWords)

	resultsAnswer := getFleet(t, http.HandlerFunc(newFleetHandler(parts).serveFragment), resultsTarget)
	require.Equal(t, http.StatusOK, resultsAnswer.Code)
	resultsBody := resultsAnswer.Body.String()
	assert.Equal(t, 1, strings.Count(resultsBody, `class="fleet-list-missing"`), "the expanded results say why once")
	assert.Contains(t, resultsBody, failingActivityWords)
	assert.NotContains(t, resultsBody, "No per-device results yet.")
}

type emptyEstatePart struct {
	EstatePart
}

func (emptyEstatePart) Now(context.Context) (time.Time, error) { return testNow, nil }
func (emptyEstatePart) Estate(context.Context) (Estate, error) { return Estate{Name: "empty-hub"}, nil }
func (emptyEstatePart) Devices(context.Context) ([]Device, error) {
	return nil, nil
}
func (emptyEstatePart) Device(_ context.Context, name string) (Device, error) {
	return Device{}, DeviceUnknownError(name)
}
func (emptyEstatePart) StagedGroups(context.Context) ([]string, error) { return nil, nil }
func (emptyEstatePart) GroupHasHiddenDevices(context.Context, string) (bool, error) {
	return false, nil
}

type failingBatchParts struct{}

func (failingBatchParts) InventoryHealth(context.Context) (map[string]InventoryHealth, error) {
	return nil, opererr.New("Inventory failed.", "The store is closed.", "ze show doctor")
}
func (failingBatchParts) InventoryHealthOf(context.Context, string) (InventoryHealth, error) {
	return InventoryHealth{}, nil
}
func (failingBatchParts) LatestSamples(context.Context) (map[string]LatestSample, error) {
	return nil, opererr.New("Samples failed.", "The store is closed.", "ze show doctor")
}
func (failingBatchParts) LatestSampleOf(context.Context, string) (LatestSample, error) {
	return LatestSample{}, nil
}
func (failingBatchParts) RelayGrants(context.Context) (map[string]RelayGrant, error) {
	return nil, opererr.New("Grants failed.", "The store is closed.", "ze show doctor")
}
func (failingBatchParts) RelayGrantOf(context.Context, string) (RelayGrant, error) {
	return RelayGrant{}, nil
}
func (failingBatchParts) Assignments(context.Context) (map[string]Assignment, error) {
	return nil, opererr.New("Assignments failed.", "The store is closed.", "ze show doctor")
}
func (failingBatchParts) AssignmentOf(context.Context, string) (Assignment, error) {
	return Assignment{}, nil
}

// TestSnapshotCarriesBatchPartStatesWhenEstateEmpty reads a Snapshot and its
// derived controls on an estate with zero devices, both when device-fact and
// activity parts are absent and when they fail.
//
// VALIDATES: Decision 2A -- Snapshot stores InventoryHealth, LatestSample,
// RelayGrant and Assignment directly, so headers, menus, filters, sorts and
// dashboard cards still reflect missing/failed batch parts on an empty estate
// without peeking at Views[0].
// PREVENTS: an empty estate silently showing not-available or failing columns
// as sortable, filters as matching 0 rows, or dashboard cards as healthy/idle.
func TestSnapshotCarriesBatchPartStatesWhenEstateEmpty(t *testing.T) {
	absent := &Parts{EstatePart: emptyEstatePart{}}
	failing := &Parts{
		EstatePart:          emptyEstatePart{},
		InventoryHealthPart: failingBatchParts{},
		LatestSamplePart:    failingBatchParts{},
		RelayGrantPart:      failingBatchParts{},
		AssignmentPart:      failingBatchParts{},
		ActivityPart:        failingActivity{},
	}

	for _, tc := range []struct {
		name          string
		parts         *Parts
		invWords      string
		sampleWords   string
		grantWords    string
		assignWords   string
		activityWords string
	}{
		{
			name:          "absent",
			parts:         absent,
			invWords:      wordNotAvailable,
			sampleWords:   wordNotAvailable,
			grantWords:    wordNotAvailable,
			assignWords:   wordNotAvailable,
			activityWords: wordNotAvailable,
		},
		{
			name:          "failing",
			parts:         failing,
			invWords:      "Inventory failed.",
			sampleWords:   "Samples failed.",
			grantWords:    "Grants failed.",
			assignWords:   "Assignments failed.",
			activityWords: failingActivityWords,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snapshot, err := ReadSnapshot(t.Context(), tc.parts)
			require.NoError(t, err)
			require.Empty(t, snapshot.Views)

			require.NotNil(t, snapshot.InventoryHealth.missing())
			assert.Contains(t, snapshot.InventoryHealth.missing().Words(), tc.invWords)
			require.NotNil(t, snapshot.LatestSample.missing())
			assert.Contains(t, snapshot.LatestSample.missing().Words(), tc.sampleWords)
			require.NotNil(t, snapshot.RelayGrant.missing())
			assert.Contains(t, snapshot.RelayGrant.missing().Words(), tc.grantWords)
			require.NotNil(t, snapshot.Assignment.missing())
			assert.Contains(t, snapshot.Assignment.missing().Words(), tc.assignWords)

			req := &PageRequest{
				Address:  Address{Kind: ObjectEstate, Tab: TabDashboard},
				Source:   tc.parts,
				Snapshot: snapshot,
			}

			headers := devicesHeaders(req, snapshot.Views, ViewParams{})
			missingByLabel := map[string]*Shown{}
			for i := range headers {
				missingByLabel[headers[i].Label] = headers[i].Missing
			}
			require.NotNil(t, missingByLabel[devicesWordVersion])
			assert.Contains(t, missingByLabel[devicesWordVersion].Words(), tc.invWords)
			require.NotNil(t, missingByLabel[devicesWordCPU])
			assert.Contains(t, missingByLabel[devicesWordCPU].Words(), tc.sampleWords)
			require.NotNil(t, missingByLabel[devicesWordAlarms])
			assert.Contains(t, missingByLabel[devicesWordAlarms].Words(), tc.activityWords)

			versionMenu := devicesVersionMenu(req, snapshot.Views, ViewParams{})
			require.NotNil(t, versionMenu.Missing)
			assert.Contains(t, versionMenu.Missing.Words(), tc.invWords)

			for _, term := range []string{"version:1.4.2", "cpu:>10", "group:edge", "has:alarm"} {
				_, filterErr := deviceFilterIn(snapshot, snapshot.Views, term)
				require.ErrorIs(t, filterErr, ErrFilterRefused, term)
			}

			table, tableErr := queryDevicesTable(snapshot, snapshot.Views, ViewParams{Filter: "version:1.4.2"})
			require.NoError(t, tableErr)
			assert.True(t, table.unfiltered)
			assert.Contains(t, table.refusal, "the inventory and health")

			scope, err := dashboardScopeOf(req)
			require.NoError(t, err)

			figs := figuresIn(snapshot, scope.views, scope.alarms, dashboardSiteKey)
			require.NotNil(t, figs.Peers.missing())
			assert.Contains(t, figs.Peers.missing().Words(), tc.sampleWords)

			devCard := devicesCardView(&scope, CardView{Title: "Devices", Span: 4})
			unknownSeg := devCard.Donuts[0].Segments[len(devCard.Donuts[0].Segments)-1]
			require.Equal(t, DisplayStateUnknown.String(), unknownSeg.Word)
			require.NotNil(t, unknownSeg.InfoMissing)
			assert.Contains(t, unknownSeg.InfoMissing.Words(), tc.invWords)

			busiest, err := busiestCardView(req, &scope, CardView{Title: "Busiest", Span: 6})
			require.NoError(t, err)
			require.NotNil(t, busiest.Missing)
			assert.Contains(t, busiest.Missing.Words(), tc.sampleWords)

			attn, err := needsAttentionIn(snapshot, scope.views, Given([]Rollout{}))
			require.NoError(t, err)
			require.Len(t, attn, 1)
			assert.Equal(t, AttentionSoftwareBehind, attn[0].Kind)
			require.NotNil(t, attn[0].Count.missing())
			assert.Contains(t, attn[0].Count.missing().Words(), tc.invWords)
		})
	}
}
