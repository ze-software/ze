// Design: docs/architecture/fleet-interface.md -- a filter, a sort, a bulk action and a rollout over a part with no answer are refused
// Related: unavailable_test.go -- what a page draws while a part is missing, and the parts of these tests that fail
// Related: devices_test.go -- how the devices table refuses text the grammar does not accept
// Related: rollout_form_test.go -- the new rollout form over a target that is accepted

package fleetui

import (
	"context"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The words a refusal names each part with. wantNoPart marks a field or a column
// that reads the estate part, which is never without an answer.
const (
	wantInventory   = "the inventory and health"
	wantSamples     = "the last samples"
	wantAssignments = "the groups and templates"
	wantActivity    = "the alarms and tasks"
	wantNoPart      = ""
)

// partTerms is what the tests expect of one registered field or flag: the part
// it reads, and terms that name it.
type partTerms struct {
	facts string
	terms []string
}

// wantFieldParts holds every registered field of the devices table. A new field
// needs a row here, or the tests below fail and name it.
var wantFieldParts = map[string]partTerms{
	"name":      {wantNoPart, []string{"name:edge-lon-01", "name:!edge-lon-01"}},
	"state":     {wantNoPart, []string{"state:offline", "state:!offline"}},
	"config":    {wantNoPart, []string{"config:in-sync", "config:!in-sync"}},
	"last-seen": {wantNoPart, []string{"last-seen:>1h", "last-seen:<1h"}},
	"version":   {wantInventory, []string{"version:1.4.2", "version:!1.4.2", "version:1.4.1,1.4.2", "version:!1.4.1,1.4.2"}},
	"model":     {wantInventory, []string{"model:x", "model:!x"}},
	"health":    {wantInventory, []string{"health:degraded", "health:!degraded", "health:degraded,down", "health:!degraded,down"}},
	"group":     {wantAssignments, []string{"group:edge", "group:!edge", "group:core,edge"}},
	"cpu":       {wantSamples, []string{"cpu:>80", "cpu:<80", "cpu:80"}},
	"memory":    {wantSamples, []string{"memory:>80", "memory:<80"}},
	"uptime":    {wantSamples, []string{"uptime:>30d", "uptime:<30d"}},
}

// wantFlagParts holds every registered flag of the devices table.
var wantFlagParts = map[string]partTerms{
	"alarm": {wantActivity, []string{"has:alarm"}},
	"task":  {wantActivity, []string{"has:task"}},
}

// wantColumnParts holds the part each sort column of the devices table reads.
var wantColumnParts = map[string]string{
	"name": wantNoPart, "state": wantNoPart, "config": wantNoPart, "last-seen": wantNoPart,
	"version": wantInventory, "uptime": wantSamples, "cpu": wantSamples, "memory": wantSamples, "alarms": wantActivity,
}

// registeredTerms answers what is expected of every field and flag the devices
// table registers, in registration order.
func registeredTerms(t *testing.T) []partTerms {
	t.Helper()

	all := []partTerms{}
	for _, name := range DeviceFilters().Fields() {
		want, held := wantFieldParts[name]
		require.True(t, held, "the field %s needs a row in wantFieldParts", name)
		all = append(all, want)
	}
	for _, name := range DeviceFilters().Flags() {
		want, held := wantFlagParts[name]
		require.True(t, held, "the flag %s needs a row in wantFlagParts", name)
		all = append(all, want)
	}

	return all
}

// unansweredPart is one part that gives no answer: how to make it so, and what a
// refusal then says.
type unansweredPart struct {
	name  string
	facts string
	// state completes "needs <facts>, ", and fix follows the fix of the term or
	// of the sort.
	state string
	fix   string
	leave func(parts *Parts)
}

// The ends of a refusal, for a part this hub does not have, one that fails and
// one that refuses the account.
const (
	wantAbsent      = "which are not available on this hub yet."
	wantFailed      = "which could not be read. "
	wantStoreClosed = " The store is closed."
	wantDenied      = " The hub denied the command."
	wantFixDoctor   = ", or clear the cause: ze show doctor"
	wantFixAdmin    = ", or clear the cause: ask an administrator"
)

// unansweredParts answers the four parts a filter or a sort reads, each left
// out, failing, and refusing the account.
func unansweredParts() []unansweredPart {
	return []unansweredPart{
		{"inventory left out", wantInventory, wantAbsent, "", func(parts *Parts) { parts.InventoryHealthPart = nil }},
		{
			"inventory failing", wantInventory, wantFailed + failingInventoryWords + wantStoreClosed, wantFixDoctor,
			func(parts *Parts) {
				parts.InventoryHealthPart = answeringInventory{err: failingPart(failingInventoryWords)}
			},
		},
		{
			"inventory refusing", wantInventory, wantFailed + refusedInventoryWords + wantDenied, wantFixAdmin,
			func(parts *Parts) {
				parts.InventoryHealthPart = answeringInventory{err: refusingPart(refusedInventoryWords)}
			},
		},
		{"samples left out", wantSamples, wantAbsent, "", func(parts *Parts) { parts.LatestSamplePart = nil }},
		{
			"samples failing", wantSamples, wantFailed + failingSampleWords + wantStoreClosed, wantFixDoctor,
			func(parts *Parts) { parts.LatestSamplePart = failingSamples{err: failingPart(failingSampleWords)} },
		},
		{
			"samples refusing", wantSamples, wantFailed + refusedSampleWords + wantDenied, wantFixAdmin,
			func(parts *Parts) { parts.LatestSamplePart = failingSamples{err: refusingPart(refusedSampleWords)} },
		},
		{"assignment left out", wantAssignments, wantAbsent, "", func(parts *Parts) { parts.AssignmentPart = nil }},
		{
			"assignment failing", wantAssignments, wantFailed + failingAssignmentWords + wantStoreClosed, wantFixDoctor,
			func(parts *Parts) {
				parts.AssignmentPart = answeringAssignments{err: failingPart(failingAssignmentWords)}
			},
		},
		{
			"assignment refusing", wantAssignments, wantFailed + refusedAssignmentWords + wantDenied, wantFixAdmin,
			func(parts *Parts) {
				parts.AssignmentPart = answeringAssignments{err: refusingPart(refusedAssignmentWords)}
			},
		},
		{"activity left out", wantActivity, wantAbsent, "", func(parts *Parts) { parts.ActivityPart = nil }},
		{
			"activity failing", wantActivity, wantFailed + failingActivityWords + wantStoreClosed, wantFixDoctor,
			func(parts *Parts) { parts.ActivityPart = failingActivity{} },
		},
		{
			"activity refusing", wantActivity, wantFailed + refusedActivityWords + wantDenied, wantFixAdmin,
			func(parts *Parts) { parts.ActivityPart = refusingActivity{} },
		},
	}
}

// parts answers the test estate without the answer of the part.
func (missing *unansweredPart) parts() *Parts {
	parts := partsOf(newTestSource())
	missing.leave(parts)

	return parts
}

// termProblemWant answers the sentence that names a refused term and its part.
func (missing *unansweredPart) termProblemWant(term string) string {
	return `The filter term "` + term + `" needs ` + missing.facts + ", " + missing.state
}

// termFixWant answers the fix of a refused term.
func (missing *unansweredPart) termFixWant(term string) string {
	return `Fix: remove the term "` + term + `" from the filter` + missing.fix
}

// postActionOver posts form to the action at target over parts, and answers the
// recorded response with its body as an operator reads it.
func postActionOver(t *testing.T, parts *Parts, target string, form url.Values) (*httptest.ResponseRecorder, string) {
	t.Helper()

	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, target, strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	newActionHandler(parts).ServeHTTP(recorder, request)
	require.Equal(t, http.StatusOK, recorder.Code, "%s", target)

	return recorder, html.UnescapeString(recorder.Body.String())
}

// tableRefusal answers the refusal the devices table shows at target, as an
// operator reads it, or the empty text, and the whole page.
func tableRefusal(t *testing.T, parts *Parts, target string) (refusal, body string) {
	t.Helper()

	body = bodyOver(t, parts, target)
	if found := devicesRefusal.FindStringSubmatch(body); found != nil {
		refusal = html.UnescapeString(found[1])
	}

	return refusal, body
}

// TestAbsentPartFilterAndSortRefused applies every registered field and flag as
// a filter, and every registered column as a sort, while each part gives no
// answer: to the devices table, to a bulk action over every match, and to the
// target of a rollout.
//
// VALIDATES: a term or a column that reads the part is refused with a message
// that names it and the part and says how to go on; the table counts no device
// as a match; the bulk action and the rollout are refused whole. Any other term
// and column still work.
// PREVENTS: group:!edge, version:!1.4.2 and model:!x that match every device
// while nobody can say the group, the version or the model, has:alarm that finds
// no alarm, and a sort that moves nothing with no word why.
func TestAbsentPartFilterAndSortRefused(t *testing.T) {
	terms := registeredTerms(t)
	columns := DeviceColumns().Keys()
	for _, column := range columns {
		require.Contains(t, wantColumnParts, column, "the column needs a row in wantColumnParts")
	}

	cases := unansweredParts()
	for index := range cases {
		missing := &cases[index]
		t.Run(missing.name, func(t *testing.T) {
			parts := missing.parts()
			snapshot, err := ReadSnapshot(t.Context(), parts)
			require.NoError(t, err)

			refused := 0
			for _, want := range terms {
				for _, term := range want.terms {
					if want.facts != missing.facts {
						_, err := QueryDevices(snapshot.Views, DeviceQuery{Filter: term})
						require.NoError(t, err, "%s reads another part", term)

						continue
					}
					refused++
					requireTermRefused(t, missing, parts, term)
				}
			}
			require.Positive(t, refused, "a term reads the part")

			sortable := slices.DeleteFunc(slices.Clone(columns), func(column string) bool {
				return wantColumnParts[column] == missing.facts
			})
			for _, column := range columns {
				if slices.Contains(sortable, column) {
					_, err := QueryDevices(snapshot.Views, DeviceQuery{Sort: SortSpec{Column: column}})
					require.NoError(t, err, "%s reads another part", column)

					continue
				}
				requireSortRefused(t, missing, parts, column, sortable)
			}
		})
	}
}

// requireTermRefused asks each reader of the filter grammar for term, alone and
// among other terms, while the part it reads gives no answer.
func requireTermRefused(t *testing.T, missing *unansweredPart, parts *Parts, term string) {
	t.Helper()

	problem, fix := missing.termProblemWant(term), missing.termFixWant(term)
	for _, filter := range []string{term, "site:lon " + term + " state:!down"} {
		query := "?q=" + url.QueryEscape(filter)

		refusal, body := tableRefusal(t, parts, "/fleet/estate/devices/"+query)
		assert.Equal(t, problem+" "+fix+". "+
			"The table below shows every device of this page, unfiltered: the page keeps no previous rows to show instead.",
			refusal, "the table filtered by %s", filter)
		assert.Contains(t, body, "7 devices, unfiltered")
		assert.NotContains(t, body, "7 of 7 devices</span> <p", "no count says that every device matches")
		assert.Contains(t, body, "Select every match (filter refused)")

		group, groupBody := tableRefusal(t, parts, "/fleet/group/site=lon/devices/"+query)
		assert.Contains(t, group, problem, "the table of a group node filtered by %s", filter)
		assert.Contains(t, groupBody, "3 devices, unfiltered")

		_, toast := postActionOver(t, parts, "/fleet/action/devices/estate/devices/", url.Values{
			devicesFieldAction: {devicesActionDiagnostic}, devicesFieldTool: {"system-version"}, devicesFieldAll: {devicesAllMatches}, paramFilter: {filter},
		})
		assert.Contains(t, toast, problem, "the bulk action over %s", filter)
		assert.Contains(t, toast, fix)
		assert.NotContains(t, toast, "Started system-version on ", "the toast names no device it acted on")

		requireTargetRefused(t, parts, filter, problem, fix)
	}
}

// requireTargetRefused opens the new rollout form over a refused target, asks
// its preview for another batch size, and posts its Start action.
func requireTargetRefused(t *testing.T, parts *Parts, filter, problem, fix string) {
	t.Helper()

	const start = `data-confirm-action="Start the rollout"`

	target := "/fleet/estate/rollouts/?sub=" + newRolloutSub + "&q=" + url.QueryEscape(filter)
	address := testAddress(t, target)

	form := bodyOver(t, parts, target)
	assert.Contains(t, html.UnescapeString(form), problem+" "+fix+".", "the rollout form over %s", filter)
	assert.Contains(t, form, "The target filter is refused, so it names no device.")
	assert.NotContains(t, form, "offline devices are skipped", "no count stands for a refused target")
	assert.NotContains(t, form, "No connected device matches the target")
	assert.NotContains(t, form, start)

	preview := bodyOver(t, parts, FragmentLink(fragmentRolloutPreview, address, "50"))
	assert.Contains(t, html.UnescapeString(preview), problem, "the rollout preview over %s", filter)
	assert.NotContains(t, preview, start)

	_, toast := postActionOver(t, parts, ActionAddress(manageActionName, address), url.Values{
		paramItem: {"start-rollout:The devices that match " + filter},
	})
	assert.Contains(t, toast, problem, "a Start posted from a page drawn earlier, over %s", filter)
	assert.Contains(t, toast, fix)
	assert.NotContains(t, toast, prototypeNothing)
}

// requireSortRefused sorts the devices table by column, in both directions,
// while the part it reads gives no answer.
func requireSortRefused(t *testing.T, missing *unansweredPart, parts *Parts, column string, sortable []string) {
	t.Helper()

	want := `The sort by "` + column + `" needs ` + missing.facts + ", " + missing.state +
		" Fix: sort by one of: " + strings.Join(sortable, ", ") + missing.fix + ". The table below is in its default order."
	byName := []string{coreAms01, coreLon01, cpe0113, cpe0200, edgeLon01, edgeLon02, rsAms01}

	for _, direction := range []string{"", "-"} {
		refusal, body := tableRefusal(t, parts, "/fleet/estate/devices/?sort="+direction+column)
		assert.Equal(t, want, refusal, "the table sorted by %s%s", direction, column)
		assert.Equal(t, byName, devicesRows(body))

		// No device matches the filter, and the sort is refused all the same.
		none, _ := tableRefusal(t, parts, "/fleet/estate/devices/?q=no-such-text&sort="+direction+column)
		assert.Equal(t, want, none)
	}
}

// TestAnsweredPartFilterAccepted applies the same terms and sorts while every
// part answers, while a part answers that it knows nothing of any device, and
// over an estate with no device.
//
// VALIDATES: nothing is refused. version:!1.4.2 finds the devices that reported
// no version, and a figure no device reported matches no comparison.
// PREVENTS: a refusal of a part that answered, for a device that reported
// nothing.
func TestAnsweredPartFilterAccepted(t *testing.T) {
	whole, err := ReadSnapshot(t.Context(), partsOf(newTestSource()))
	require.NoError(t, err)

	for _, want := range registeredTerms(t) {
		for _, term := range want.terms {
			_, err := QueryDevices(whole.Views, DeviceQuery{Filter: term})
			require.NoError(t, err, "every part answers %s", term)
		}
	}
	for _, column := range DeviceColumns().Keys() {
		_, err := QueryDevices(whole.Views, DeviceQuery{Sort: SortSpec{Column: column}})
		require.NoError(t, err, "every part answers the sort by %s", column)
	}

	parts := partsOf(newTestSource())
	parts.InventoryHealthPart = answeringInventory{}
	parts.LatestSamplePart = failingSamples{}
	silent, err := ReadSnapshot(t.Context(), parts)
	require.NoError(t, err)

	unreported, err := QueryDevices(silent.Views, DeviceQuery{Filter: "version:!1.4.2"})
	require.NoError(t, err)
	assert.Len(t, unreported.Rows, 7, "a device that reported no version is one that does not run 1.4.2")
	unmeasured, err := QueryDevices(silent.Views, DeviceQuery{Filter: "cpu:<80"})
	require.NoError(t, err)
	assert.Empty(t, unmeasured.Rows, "a figure nobody reported is below no bound")

	empty, err := QueryDevices(nil, DeviceQuery{Filter: "group:!edge", Sort: SortSpec{Column: fieldCPU}})
	require.NoError(t, err, "an estate with no device has no row that can match by mistake")
	assert.Empty(t, empty.Rows)
}

// TestFlagHasNoNegation writes a flag with the negation of a text field.
//
// VALIDATES: the grammar has no negated flag, so has:!alarm is refused as a flag
// the table does not know, whatever the activity part answers.
// PREVENTS: a negated flag that is read as every device while the part gives no
// answer.
func TestFlagHasNoNegation(t *testing.T) {
	for _, flag := range DeviceFilters().Flags() {
		_, err := deviceFilterOver(testViews(), "has:!"+flag)

		refusal := requireRefusalOf(t, err, ErrFilterRefused)
		assert.Contains(t, refusal.Problem(), `asks for "!`+flag+`"`)
	}
}

// bulkFilterPosted finds the filter the bulk form of a table posts.
var bulkFilterPosted = regexp.MustCompile(`data-fleet-bulk-form="true"><input type="hidden" name="q" value="([^"]*)"`)

// TestBulkActionOnAbsentPartFilterRefused opens the devices table over a filter
// whose part gives no answer, and posts what its bulk form posts: every match,
// checked rows, and the filter to save.
//
// VALIDATES: the form posts the filter the address holds, so each action is
// refused whole. The toast is an error that names the term and the part, no
// device is named and the selection is kept. The test source answers no label
// edit, so an action that staged one would panic.
// PREVENTS: a bulk action from that page over an empty filter, which is every
// device of the estate.
// MUTATION: the label refusal of devicesActionToast moved before devicesScope.
func TestBulkActionOnAbsentPartFilterRefused(t *testing.T) {
	const term = "group:!edge"

	actions := []string{}
	for index := range devicesActions {
		actions = append(actions, devicesActions[index].key)
	}

	post := func(t *testing.T, parts *Parts, form url.Values) (*httptest.ResponseRecorder, string) {
		t.Helper()

		page := bodyOver(t, parts, "/fleet/estate/devices/?q="+url.QueryEscape(term))
		posted := bulkFilterPosted.FindStringSubmatch(page)
		require.Len(t, posted, 2, "the bulk form posts a filter")
		form.Set(paramFilter, html.UnescapeString(posted[1]))
		if drawn := drawnPosted.FindStringSubmatch(page); drawn != nil {
			form.Set("drawn", drawn[1])
		}

		return postActionOver(t, parts, "/fleet/action/devices/estate/devices/", form)
	}

	// Not a label action: this source is no sample, and refuses one of its own.
	done, toast := post(t, partsOf(newTestSource()), url.Values{devicesFieldAction: {devicesActionDiagnostic}, devicesFieldTool: {"system-version"}, devicesFieldAll: {devicesAllMatches}})
	require.Contains(t, toast, "Started task ", "the action goes ahead while the part answers")
	require.NotEmpty(t, done.Header().Get(actionSelectionDoneHeader))

	cases := unansweredParts()
	for index := range cases {
		missing := &cases[index]
		if missing.facts != wantAssignments {
			continue
		}
		t.Run(missing.name, func(t *testing.T) {
			parts := missing.parts()
			forms := []url.Values{{devicesFieldAction: {devicesActionFilterSave}}}
			for _, action := range actions {
				allForm := url.Values{devicesFieldAction: {action}, devicesFieldAll: {devicesAllMatches}}
				rowForm := url.Values{devicesFieldAction: {action}, devicesFieldRow: {edgeLon01, coreLon01}}
				if action == devicesActionDiagnostic {
					allForm.Set(devicesFieldTool, "system-version")
					rowForm.Set(devicesFieldTool, "system-version")
				}
				forms = append(forms, allForm, rowForm)
			}
			for _, form := range forms {
				answer, toast := post(t, parts, form)
				assert.Contains(t, toast, "fleet-toast--"+ToastError.Key(), "%v", form)
				assert.Contains(t, toast, missing.termProblemWant(term), "%v", form)
				assert.Contains(t, toast, missing.termFixWant(term), "%v", form)
				assert.NotContains(t, toast, devicesPrototypeWord, "%v", form)
				assert.NotContains(t, toast, devicesFilterNotSaved, "%v", form)
				assert.NotContains(t, toast, edgeLon01, "%v names no device", form)
				assert.Empty(t, answer.Header().Get(actionSelectionDoneHeader), "%v keeps the selection", form)
			}
		})
	}
}

// TestBulkActionOnMalformedFilterRefused posts a bulk action from a table whose
// filter the grammar refuses.
//
// VALIDATES: the filter posted is the one the address holds, so the action is
// refused with the word of the grammar.
// PREVENTS: a typing error in the filter that makes "every match" every device.
func TestBulkActionOnMalformedFilterRefused(t *testing.T) {
	parts := partsOf(newTestSource())
	page := bodyOver(t, parts, "/fleet/estate/devices/?q="+url.QueryEscape("color:red"))
	posted := bulkFilterPosted.FindStringSubmatch(page)
	require.Len(t, posted, 2)

	_, toast := postActionOver(t, parts, "/fleet/action/devices/estate/devices/", url.Values{
		devicesFieldAction: {devicesActionDiagnostic}, devicesFieldTool: {"system-version"}, devicesFieldAll: {devicesAllMatches}, paramFilter: {html.UnescapeString(posted[1])},
	})
	assert.Contains(t, toast, `The filter term "color:red" names "color"`)
	assert.NotContains(t, toast, "Started task ")
}

// TestBulkActionOnEveryMatchNeedsAFilter posts every match by hand, without the
// filter field that the form of the page always posts.
//
// VALIDATES: the action is refused and names no device, with a filter in the
// address and with none, and an empty filter field still means every device.
// PREVENTS: a field left out of a request read as "every device".
func TestBulkActionOnEveryMatchNeedsAFilter(t *testing.T) {
	const action = "/fleet/action/devices/estate/devices/"
	parts := partsOf(newTestSource())

	for _, target := range []string{action, action + "?q=" + url.QueryEscape("group:!edge")} {
		answer, toast := postActionOver(t, parts, target, url.Values{
			devicesFieldAction: {devicesActionDiagnostic}, devicesFieldTool: {"system-version"}, devicesFieldAll: {devicesAllMatches},
		})
		assert.Contains(t, toast, "The action asks for every match, and names no filter.", "%s", target)
		assert.Contains(t, toast, `post the filter as the field "q", empty for every device of the table`, "%s", target)
		assert.NotContains(t, toast, edgeLon01, "%s", target)
		assert.Empty(t, answer.Header().Get(actionSelectionDoneHeader), "%s", target)
	}

	_, toast := postActionOver(t, parts, action, url.Values{
		devicesFieldAction: {devicesActionDiagnostic}, devicesFieldTool: {"system-version"}, devicesFieldAll: {devicesAllMatches}, paramFilter: {""},
		"drawn": {drawnOf(t, parts, "/fleet/estate/devices/")},
	})
	assert.Contains(t, toast, "Started system-version on 7 devices: ")
}

// failingAlarms is an activity part that fails for the alarms alone.
type failingAlarms struct{ ActivityPart }

func (failingAlarms) Alarms(context.Context, string) (AlarmPage, error) {
	return AlarmPage{}, failingActivity{}.err()
}

// failingTasks is an activity part that fails for the tasks alone.
type failingTasks struct{ ActivityPart }

func (failingTasks) Tasks(context.Context) (TasksAnswer, error) {
	return TasksAnswer{}, failingActivity{}.err()
}

// TestAlarmAndTaskFlagsRefusedApart applies both flags while the activity part
// answers one of its two questions and fails for the other.
//
// VALIDATES: only the flag, and the sort, that read the failed answer are refused.
// PREVENTS: a flag that reads the state of the other question.
func TestAlarmAndTaskFlagsRefusedApart(t *testing.T) {
	const page = "/fleet/estate/devices/"

	alarms, tasks := partsOf(newTestSource()), partsOf(newTestSource())
	alarms.ActivityPart = failingAlarms{alarms.ActivityPart}
	tasks.ActivityPart = failingTasks{tasks.ActivityPart}

	for _, tc := range []struct {
		name    string
		parts   *Parts
		query   string
		refused string
	}{
		{"alarms failing, alarm flag", alarms, "?q=has:alarm", `The filter term "has:alarm" needs the alarms and tasks`},
		{"alarms failing, task flag", alarms, "?q=has:task", ""},
		{"alarms failing, alarms sort", alarms, "?sort=alarms", `The sort by "alarms" needs the alarms and tasks`},
		{"tasks failing, task flag", tasks, "?q=has:task", `The filter term "has:task" needs the alarms and tasks`},
		{"tasks failing, alarm flag", tasks, "?q=has:alarm", ""},
		{"tasks failing, alarms sort", tasks, "?sort=alarms", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			refusal, _ := tableRefusal(t, tc.parts, page+tc.query)
			if tc.refused == "" {
				assert.Empty(t, refusal)

				return
			}
			assert.Contains(t, refusal, tc.refused)
		})
	}
}

// wantPartNames holds the name each part has in the class of its state.
var wantPartNames = map[string]string{
	wantInventory: "inventory-health", wantSamples: "latest-sample", wantAssignments: "assignment", wantActivity: "activity",
}

// words answers the state of the part as a page writes it in place of a value.
func (missing *unansweredPart) words() string {
	problem, failed := strings.CutPrefix(missing.state, wantFailed)
	if !failed {
		return wordNotAvailable
	}

	return problem + " Fix: " + strings.TrimPrefix(missing.fix, ", or clear the cause: ")
}

// class answers the class of the element that holds the state of the part.
func (missing *unansweredPart) class() string {
	if strings.HasPrefix(missing.state, wantFailed) {
		return "fleet-failed-" + wantPartNames[missing.facts]
	}

	return "fleet-not-available-" + wantPartNames[missing.facts]
}

// The header cells and the menus with a label of a page of the devices table.
var (
	controlHeaderMarkup = regexp.MustCompile(`(?s)<th scope="col" class="fleet-table-head.*?</th>`)
	controlMenuMarkup   = regexp.MustCompile(`(?s)<div class="fleet-menu" data-fleet-menu="true">.*?</ul>`)
)

// controlSortLink is the class of a header that sorts.
const controlSortLink = "fleet-table-sort"

// controlOf answers the markup find matches in body that holds label.
func controlOf(t *testing.T, find *regexp.Regexp, body, label string) string {
	t.Helper()

	for _, markup := range find.FindAllString(body, -1) {
		if strings.Contains(markup, ">"+label+"</span>") {
			return markup
		}
	}
	require.Fail(t, "the page has no such control", label)

	return ""
}

// TestAbsentPartControlsShowTheState opens the devices table of the estate, of a
// group and under a filter that keeps no row, while each part gives no answer.
//
// VALIDATES: the header of a column that reads the part is no link, and holds the
// words of the part after its label. Every other header still sorts. The Version
// menu offers no version without the inventory, and holds the words in their
// place, with the item that removes the term.
// PREVENTS: a header or a menu entry that looks usable and ends in a refusal.
func TestAbsentPartControlsShowTheState(t *testing.T) {
	versions := Versions(testViews())
	require.NotEmpty(t, versions)

	whole := bodyOver(t, partsOf(newTestSource()), devicesTestPath)
	for index := range devicesColumns {
		if column := &devicesColumns[index]; column.key != "" {
			require.Contains(t, controlOf(t, controlHeaderMarkup, whole, column.label), controlSortLink, "%s", column.label)
		}
	}
	for _, version := range versions {
		require.Contains(t, controlOf(t, controlMenuMarkup, whole, devicesWordVersion), version)
	}

	cases := unansweredParts()
	for index := range cases {
		missing := &cases[index]
		t.Run(missing.name, func(t *testing.T) {
			for _, target := range []string{devicesTestPath, "/fleet/group/site=lon/devices/", devicesTestPath + "?q=no-such-text"} {
				body := bodyOver(t, missing.parts(), target)
				for at := range devicesColumns {
					column := &devicesColumns[at]
					if column.key == "" {
						continue
					}
					header := controlOf(t, controlHeaderMarkup, body, column.label)
					if wantColumnParts[column.key] != missing.facts {
						assert.Contains(t, header, controlSortLink, "%s of %s reads another part", column.label, target)
						assert.NotContains(t, header, "fleet-absent", "%s of %s", column.label, target)

						continue
					}
					assert.NotContains(t, header, "<a ", "%s of %s", column.label, target)
					assert.Contains(t, header, missing.class(), "%s of %s", column.label, target)
					assert.Contains(t, html.UnescapeString(header), `title="`+missing.words(), "%s of %s", column.label, target)
					assert.Contains(t, html.UnescapeString(sampledText(header)), column.label+" - "+missing.words(), "%s", target)
				}

				menu := controlOf(t, controlMenuMarkup, body, devicesWordVersion)
				assert.Contains(t, menu, "Any version", "%s", target)
				if missing.facts != wantInventory {
					assert.NotContains(t, menu, "fleet-menu-missing", "%s", target)

					continue
				}
				assert.Contains(t, menu, missing.class(), "%s", target)
				assert.Contains(t, html.UnescapeString(sampledText(menu)), missing.words(), "%s", target)
				for _, version := range versions {
					assert.NotContains(t, menu, version, "%s", target)
				}
			}
		})
	}
}

// TestAlarmsHeaderFollowsTheAlarms opens the devices table while the activity
// part answers one of its two questions and fails for the other.
//
// VALIDATES: the Alarms header holds the state while the alarms fail, and still
// sorts while the tasks alone fail. A table with no device has no column without
// a sort, and a key that is no column is a defect.
// PREVENTS: a header that reads the state of the other question.
func TestAlarmsHeaderFollowsTheAlarms(t *testing.T) {
	alarms, tasks := partsOf(newTestSource()), partsOf(newTestSource())
	alarms.ActivityPart = failingAlarms{alarms.ActivityPart}
	tasks.ActivityPart = failingTasks{tasks.ActivityPart}

	header := controlOf(t, controlHeaderMarkup, bodyOver(t, alarms, devicesTestPath), devicesWordAlarms)
	assert.NotContains(t, header, "<a ")
	assert.Contains(t, header, "fleet-failed-activity")
	assert.Contains(t, sampledText(header), devicesWordAlarms+" - "+failingActivityWords)

	header = controlOf(t, controlHeaderMarkup, bodyOver(t, tasks, devicesTestPath), devicesWordAlarms)
	assert.Contains(t, header, controlSortLink)
	assert.NotContains(t, header, "fleet-failed-activity")

	for _, key := range DeviceColumns().Keys() {
		assert.Nil(t, DeviceColumns().missing(key, nil), "%s of a table with no device", key)
	}
	assert.Panics(t, func() { DeviceColumns().missing("speed", nil) })
}

// answeringDivergence is a divergence part that answers err.
type answeringDivergence struct{ err error }

func (part answeringDivergence) Divergence(context.Context, string) (Divergence, error) {
	return Divergence{}, part.err
}

// TestDivergenceResolutionNeedsBothSides posts a Keep and a Restore for a
// diverged device, for one that has not diverged and for one the estate does not
// hold, while the divergence part is left out, fails and refuses the account.
//
// VALIDATES: each answers an error toast that names the resolution, the device and
// what is missing, and says that nothing was done. While the part answers, both
// go ahead.
// PREVENTS: a side given up from a page drawn earlier, when nobody can read what
// would be lost.
func TestDivergenceResolutionNeedsBothSides(t *testing.T) {
	const refusedWords = "Your authorization profile does not allow the divergence."

	target := ActionAddress(manageActionName, testAddress(t, "/fleet/device/"+rsAms01+"/config/"))
	post := func(t *testing.T, part DivergencePart, key, device string) string {
		t.Helper()

		parts := partsOf(newManageSource())
		parts.DivergencePart = part
		_, toast := postActionOver(t, parts, target, url.Values{paramItem: {key + manageActionSep + device}})

		return toast
	}
	failure := "fleet-toast--" + ToastError.Key()

	for _, key := range []string{keepDeviceKey, restoreHubKey} {
		answered := post(t, newManageSource(), key, rsAms01)
		assert.Contains(t, answered, prototypeNothing, "%s goes ahead while the part answers", key)
		assert.NotContains(t, answered, failure)

		same := post(t, newManageSource(), key, edgeLon01)
		requireAll(t, same, failure, edgeLon01+" has not diverged.", "so nothing was done.")
		assert.NotContains(t, same, prototypeNothing)

		unknown := post(t, newManageSource(), key, "no-such-device")
		requireAll(t, unknown, failure, "The estate holds no device of this name.")
		assert.NotContains(t, unknown, prototypeNothing)

		for _, tc := range []struct {
			name, state, fix string
			part             DivergencePart
		}{
			{name: "left out", state: wantAbsent, fix: "Fix: upgrade the hub to a release that answers them, then try again"},
			{
				name: "failing", part: answeringDivergence{failingPart(failingDivergenceWords)},
				state: wantFailed + failingDivergenceWords + wantStoreClosed,
				fix:   "Fix: try again once the difference can be read" + wantFixDoctor,
			},
			{
				name: "refusing", part: answeringDivergence{refusingPart(refusedWords)},
				state: wantFailed + refusedWords + wantDenied,
				fix:   "Fix: try again once the difference can be read" + wantFixAdmin,
			},
		} {
			t.Run(key+" "+tc.name, func(t *testing.T) {
				toast := post(t, tc.part, key, rsAms01)
				requireAll(t, toast, failure, tc.fix, "so nothing was done.",
					`"`+manageActions[key]+`" on `+rsAms01+" needs both sides of the divergence, "+tc.state)
				assert.NotContains(t, toast, prototypeNothing)

				same := post(t, tc.part, key, edgeLon01)
				requireAll(t, same, failure, edgeLon01+" has not diverged.", "so nothing was done.")
				assert.NotContains(t, same, prototypeNothing)

				unknown := post(t, tc.part, key, "no-such-device")
				requireAll(t, unknown, failure, "The estate holds no device of this name.", "no-such-device")
				assert.NotContains(t, unknown, prototypeNothing)
			})
		}
	}
}

// TestFieldWithoutPartPanics registers a filter field, a filter flag and a sort
// column of the devices table, and a tree level, that name no part of the data
// source.
//
// VALIDATES: each registration panics with a message that names it, and leaves
// the table and the tree as they were.
// PREVENTS: a field whose part can be missing with nobody told, so its filter
// reads every device as empty, or its tree level says that every device lacks it.
func TestFieldWithoutPartPanics(t *testing.T) {
	const reason = " names no part of the data source"

	fields, flags, columns := DeviceFilters().Fields(), DeviceFilters().Flags(), DeviceColumns().Keys()

	assert.PanicsWithValue(t, `BUG: fleetui: the filter field "speed" of devices`+reason, func() {
		DeviceFilters().MustRegisterField(TextField("speed", nil, deviceName))
	})
	assert.PanicsWithValue(t, `BUG: fleetui: the filter flag "fast" of devices`+reason, func() {
		DeviceFilters().MustRegisterFlag("fast", (*DeviceView).busy)
	})
	assert.PanicsWithValue(t, `BUG: fleetui: the sort column "speed" of devices`+reason, func() {
		DeviceColumns().MustRegister(Column[DeviceView]{Key: "speed", Compare: func(_, _ *DeviceView) int { return 0 }})
	})
	assert.PanicsWithValue(t, `BUG: fleetui: the tree level "speed" of the estate tree`+reason, func() {
		MustRegisterTreeLevel(TreeLevel{Key: "speed", Value: func(*DeviceView) (string, bool) { return "", false }})
	})

	assert.False(t, levelRegistered("speed"))
	assert.Equal(t, fields, DeviceFilters().Fields())
	assert.Equal(t, flags, DeviceFilters().Flags())
	assert.Equal(t, columns, DeviceColumns().Keys())
}

// labeledEstate is an estate part whose edge-lon-01 carries two more labels: one
// with the name of a device field, and one with a value of two words.
type labeledEstate struct{ EstatePart }

func (part labeledEstate) Devices(ctx context.Context) ([]Device, error) {
	devices, err := part.EstatePart.Devices(ctx)
	if err != nil {
		return nil, err
	}
	for index := range devices {
		if devices[index].Name == edgeLon01 {
			devices[index].Labels = append(devices[index].Labels, testLabels("model=rack-one", "owner=two words")...)
		}
	}

	return devices, nil
}

// TestLabelCountsLinkToTheLabel opens the Labels page over a label with the name
// of a device field and over a value the filter grammar cannot carry, while the
// part the field reads is left out.
//
// VALIDATES: the count of the first links to a filter on the label, which the
// table answers with the device and without a refusal. The count of the second has
// no link, and an ordinary label keeps the short form.
// PREVENTS: a count that opens a filter on the model of the device, or one that is
// refused.
func TestLabelCountsLinkToTheLabel(t *testing.T) {
	const devices = "/fleet/estate/devices/?q="

	parts := partsOf(newManageSource())
	parts.EstatePart = labeledEstate{parts.EstatePart}
	parts.InventoryHealthPart = nil

	page := bodyOver(t, parts, "/fleet/admin/labels/")
	assert.Contains(t, page, `href="`+devices+url.QueryEscape("label:model=rack-one")+`"`)
	assert.Contains(t, page, `href="`+devices+url.QueryEscape("site:lon")+`"`)
	assert.Contains(t, page, "two words")
	assert.NotContains(t, page, "q="+url.QueryEscape("owner:"))
	assert.NotContains(t, page, "q="+url.QueryEscape("label:owner"))

	refusal, table := tableRefusal(t, parts, devices+url.QueryEscape("label:model=rack-one"))
	assert.Empty(t, refusal)
	assert.Contains(t, table, "1 of 7 devices")
}
