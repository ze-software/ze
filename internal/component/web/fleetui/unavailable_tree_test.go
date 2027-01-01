// Design: docs/architecture/fleet-interface.md -- a tree level whose part gave no answer has one node that says so
// Related: unavailable_test.go -- the helpers these tests open a page with
// Related: unavailable_filter_test.go -- the same rule for a filter, a sort and a bulk action
// Related: tree_test.go -- the tree while every part answers

package fleetui

import (
	"context"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The tree views untoldViews declares.
const (
	viewByVersion = "by-version"
	viewByGroup   = "by-group"
	viewByBoth    = "by-both"
)

// untoldViews is a views part that declares a view over each level whose part
// can be missing, with the site below it, and one over both.
type untoldViews struct{ ViewsPart }

func (untoldViews) TreeViews(context.Context) ([]TreeView, error) {
	return []TreeView{
		{Name: viewByVersion, Title: "By version", Levels: []string{fieldVersion, labelSite}},
		{Name: viewByGroup, Title: "By group", Levels: []string{fieldGroup, labelSite}},
		{Name: viewByBoth, Title: "By version and group", Levels: []string{fieldVersion, fieldGroup}},
	}, nil
}

// untoldLevel is one level whose part gives no answer: what a page then draws,
// and how to make it so.
type untoldLevel struct {
	name  string
	key   string
	view  string
	value string
	facts string
	class string
	words string
	// title is what a place that holds text alone says.
	title string
	leave func(parts *Parts)
}

// untoldLevels answers the version and the group level, each with its part left
// out, failing, and refusing the account.
func untoldLevels() []untoldLevel {
	levels := []untoldLevel{}
	for _, tc := range withoutInventory {
		levels = append(levels, untoldLevel{
			name: "version, " + tc.name, key: fieldVersion, view: viewByVersion, value: "1.4.2", facts: wantInventory,
			class: tc.class, words: tc.words, title: untoldTitle(fieldVersion, tc.words),
			leave: func(parts *Parts) { parts.InventoryHealthPart = tc.part },
		})
	}
	for _, tc := range withoutAssignments {
		levels = append(levels, untoldLevel{
			name: "group, " + tc.name, key: fieldGroup, view: viewByGroup, value: "edge", facts: wantAssignments,
			class: tc.class, words: tc.words, title: untoldTitle(fieldGroup, tc.words),
			leave: func(parts *Parts) { parts.AssignmentPart = tc.part },
		})
	}

	return levels
}

// untoldTitle answers the words of a title: the sentence goes on after the key,
// and an error keeps its own words.
func untoldTitle(key, words string) string {
	if words == "Not available on this hub yet." {
		return key + ", not available on this hub yet"
	}

	return key + ", " + words
}

// untoldParts answers the test estate with the declared views of untoldViews.
func untoldParts() *Parts {
	parts := partsOf(newDashboardSource())
	parts.ViewsPart = untoldViews{parts.ViewsPart}

	return parts
}

// parts answers the test estate without the answer of the part of the level.
func (level *untoldLevel) parts() *Parts {
	parts := untoldParts()
	level.leave(parts)

	return parts
}

// mark matches the title of the level as an element draws it: the key, then a
// dash whose tooltip and hidden text are the state.
func (level *untoldLevel) mark() string {
	words := regexp.QuoteMeta(html.EscapeString(level.words))

	return level.key + `\s*<span class="fleet-absent ` + level.class + `" title="` + words + `">\s*` +
		`<span aria-hidden="true">-</span>\s*<span class="fleet-visually-hidden">` + words + `</span>`
}

// node answers the address of a tab of the node of the level.
func (level *untoldLevel) node(tab string) string {
	return "/fleet/group/" + level.key + "/" + tab + "/"
}

// valued answers the address of a tab of the value of the level.
func (level *untoldLevel) valued(tab string) string {
	return "/fleet/group/" + level.key + "=" + level.value + "/" + tab + "/"
}

// problem answers the sentence that refuses the value of the level.
func (level *untoldLevel) problem() string {
	return `The group "` + level.key + "=" + level.value + `" needs ` + level.facts + ", which "
}

// testEstateNames holds every device of the test estate, in name order.
var testEstateNames = []string{coreAms01, coreLon01, cpe0113, cpe0200, edgeLon01, edgeLon02, rsAms01}

// TestAbsentLevelTitleCrumbAndCard opens the node of a tree level, and a device
// under it, while the part of the level is left out, fails, and refuses the
// account.
//
// VALIDATES: the level has one node with every device, and the levels below it go
// on. Its row, its header, the breadcrumb of the node and that of a device each
// read the key of the level and a dash that holds the state. The title of the
// browser tab and the names of the tab row and of the tree control say the
// key and the state, and the tag of the Group card holds the state.
// PREVENTS: "(no version)", "(no group)" and "(none)", which say that the devices
// lack what nobody could read.
func TestAbsentLevelTitleCrumbAndCard(t *testing.T) {
	cases := untoldLevels()
	for index := range cases {
		level := &cases[index]
		t.Run(level.name, func(t *testing.T) {
			parts := level.parts()
			view := "?view=" + level.view
			page := bodyOver(t, parts, level.node("dashboard")+view)

			assert.Regexp(t, `data-fleet-key="group/`+level.key+`/dashboard/"[\s\S]*?<span class="fleet-tree-name">\s*`+level.mark(), page, "the row of the tree")
			assert.Regexp(t, `<h1 class="fleet-object-name">\s*`+level.mark(), page, "the object header")
			assert.Regexp(t, `<span class="fleet-breadcrumb-current" aria-current="page">\s*`+level.mark(), page, "the breadcrumb of the node")
			assert.Contains(t, page, "<title>"+html.EscapeString(level.title)+" - Ze Fleet</title>", "the title of the browser tab")
			assert.Contains(t, page, `aria-label="`+html.EscapeString(level.title)+` tabs"`, "the name of the tab row")
			assert.Contains(t, page, `aria-label="Expand or collapse `+html.EscapeString(level.title)+`"`, "the name of the control of the row")
			assert.Contains(t, page, `title="`+level.key+"="+html.EscapeString(level.words)+`"`, "the tag of the Group card")

			assert.Contains(t, page, `title="Connected devices over all devices">6/7</span>`)
			assert.Contains(t, page, `data-fleet-key="group/`+level.key+`/site=lon/dashboard/"`, "the tree goes on by the next level")
			assert.Contains(t, page, "(no site)", "the estate part answered the labels")

			device := bodyOver(t, parts, "/fleet/device/"+edgeLon01+"/dashboard/"+view)
			assert.Regexp(t, `<a class="fleet-breadcrumb-link" href="/fleet/group/`+level.key+`/dashboard/\?view=`+level.view+`"[^>]*>\s*`+level.mark(),
				device, "the breadcrumb of a device links to the node")

			for _, body := range []string{page, device} {
				assert.NotContains(t, body, "(no "+level.key+")")
				assert.NotContains(t, body, "(none)")
			}

			assert.Equal(t, testEstateNames, devicesRows(bodyOver(t, parts, level.node("devices")+view)), "the node holds every device")
		})
	}
}

// TestAbsentLevelValueAddress opens each tab of the address of a value, such as
// version=1.4.2, while the part of the level gives no answer.
//
// VALIDATES: the page answers 200 with its header, its tabs and the state of the
// part in place of the content, names no device, and links to the node of the
// level. The rows under a tree row drawn earlier hold the state too. A path the
// other levels rule out, and one that names no level, are not found as before.
// PREVENTS: "No device of the estate is in the group", which nobody knows, and a
// page that shows every device as a member of the value.
func TestAbsentLevelValueAddress(t *testing.T) {
	cases := untoldLevels()
	for index := range cases {
		level := &cases[index]
		t.Run(level.name, func(t *testing.T) {
			parts := level.parts()

			for _, tab := range []string{"dashboard", "devices", "tasks", "alarms"} {
				page := bodyOver(t, parts, level.valued(tab))
				assert.Regexp(t, `<h1 class="fleet-object-name">\s*`+level.mark(), page, "%s", tab)
				assert.Contains(t, page, `href="`+level.valued("devices")+`"`, "%s keeps the tabs of the address", tab)

				content := html.UnescapeString(bodyOver(t, parts, "/fleet/fragment/content"+level.valued(tab)[len("/fleet"):]))
				assert.Contains(t, content, level.problem(), "%s", tab)
				assert.Contains(t, content, level.class, "%s", tab)
				assert.Contains(t, content, "nobody can tell which devices are in the group, so none is shown", "%s", tab)
				assert.Contains(t, content, `href="`+level.node(tab)+`"`, "%s links to the node", tab)
				assert.NotContains(t, html.UnescapeString(page), "No device of the estate is in the group", "%s", tab)
				for _, name := range testEstateNames {
					assert.NotContains(t, content, name, "%s names no device", tab)
				}
			}

			estate := testAddress(t, "/fleet/estate/dashboard/?view="+level.view)
			branch := bodyOver(t, parts, FragmentLink(fragmentTreeBranch, estate, "group/"+level.key+"="+level.value+"/dashboard/"))
			assert.Contains(t, html.UnescapeString(branch), level.problem())

			ruledOut := html.UnescapeString(bodyOver(t, parts, FragmentLink(fragmentTreeBranch, estate, "group/site=par/"+level.key+"="+level.value+"/dashboard/")))
			assert.Contains(t, ruledOut, `No device of the estate is in the group "site=par, `+level.key+"="+level.value+`".`, "the rows answer as the page does")
			assert.NotContains(t, ruledOut, "nobody can tell which devices are in the group")

			for _, target := range []string{
				"/fleet/group/site=par/" + level.key + "=" + level.value + "/dashboard/",
				"/fleet/group/no-such-level=1/dashboard/",
			} {
				answer := getFleet(t, newFleetHandler(parts), target)
				assert.Equal(t, http.StatusNotFound, answer.Code, "%s", target)
				assert.Contains(t, answer.Body.String(), "No device of the estate is in the group", "%s", target)
			}
		})
	}
}

// TestAbsentLevelValueBulkAction posts a bulk action from the devices table of a
// value while the part of the level gives no answer: over every match, over
// checked rows, and to save the filter. It then posts one from the node.
//
// VALIDATES: each action on the value is refused with an error that names the
// group and the part, names no device and keeps the selection. An action on the
// node goes ahead, because the node does hold every device.
// PREVENTS: a push of configuration to the whole estate from the page of one
// version.
func TestAbsentLevelValueBulkAction(t *testing.T) {
	cases := untoldLevels()
	for index := range cases {
		level := &cases[index]
		t.Run(level.name, func(t *testing.T) {
			parts := level.parts()
			action := "/fleet/action/devices" + level.valued("devices")[len("/fleet"):]

			for _, form := range []url.Values{
				{devicesFieldAction: {devicesActionDiagnostic}, devicesFieldTool: {"system-version"}, devicesFieldAll: {devicesAllMatches}, paramFilter: {""}},
				{devicesFieldAction: {devicesActionDiagnostic}, devicesFieldTool: {"system-version"}, devicesFieldRow: {edgeLon01, coreLon01}, paramFilter: {""}},
				{devicesFieldAction: {devicesActionFilterSave}, paramFilter: {"site:lon"}},
			} {
				answer, toast := postActionOver(t, parts, action, form)
				assert.Contains(t, toast, "fleet-toast--"+ToastError.Key(), "%v", form)
				assert.Contains(t, toast, level.problem(), "%v", form)
				assert.Contains(t, toast, "nothing was done", "%v", form)
				assert.Contains(t, toast, "Fix: open "+level.node("dashboard"), "%v", form)
				assert.NotContains(t, toast, devicesPrototypeWord, "%v", form)
				assert.NotContains(t, toast, devicesFilterNotSaved, "%v", form)
				assert.NotContains(t, toast, edgeLon01, "%v", form)
				assert.Empty(t, answer.Header().Get(actionSelectionDoneHeader), "%v", form)
			}

			_, toast := postActionOver(t, parts, "/fleet/action/devices"+level.node("devices")[len("/fleet"):], everyMatchOf(t, parts, level.node("devices")))
			assert.Contains(t, toast, "Started task ")
			assert.Contains(t, toast, "Started system-version on 7 devices: ")
			assert.NotContains(t, toast, level.problem())
		})
	}
}

// untoldPosted finds each level the bulk form of a table says nobody could tell.
var untoldPosted = regexp.MustCompile(`<input type="hidden" name="untold" value="([^"]*)"`)

// drawnPosted finds the mark of the devices that matched when a table was drawn.
var drawnPosted = regexp.MustCompile(`<input type="hidden" name="drawn" value="([^"]*)"`)

// drawnOf answers the mark of the devices that matched, as the table at target over
// parts posts it, or the empty text when it posts none.
func drawnOf(t *testing.T, parts *Parts, target string) string {
	t.Helper()

	found := drawnPosted.FindStringSubmatch(bodyOver(t, parts, target))
	if found == nil {
		return ""
	}

	return found[1]
}

// everyMatchOf answers what the bulk form of the devices table at target posts for
// a push of configuration to every match, as the page over parts draws the form.
func everyMatchOf(t *testing.T, parts *Parts, target string) url.Values {
	t.Helper()

	page := bodyOver(t, parts, target)
	filter := bulkFilterPosted.FindStringSubmatch(page)
	require.Len(t, filter, 2, "the bulk form of %s posts a filter", target)

	form := url.Values{
		devicesFieldAction: {devicesActionDiagnostic}, devicesFieldTool: {"system-version"}, devicesFieldAll: {devicesAllMatches}, paramFilter: {html.UnescapeString(filter[1])},
	}
	for _, found := range untoldPosted.FindAllStringSubmatch(page, -1) {
		form.Add(devicesFieldUntold, html.UnescapeString(found[1]))
	}
	if drawn := drawnPosted.FindStringSubmatch(page); drawn != nil {
		form.Set("drawn", drawn[1])
	}

	return form
}

// requireEveryMatchRefused posts form to the action of the table at target over
// parts, and asserts that it is refused because the group, which name names, means
// other devices now. It answers the toast.
func requireEveryMatchRefused(t *testing.T, parts *Parts, target, name string, form url.Values) string {
	t.Helper()

	answer, toast := postActionOver(t, parts, "/fleet/action/devices"+target[len("/fleet"):], form)
	assert.Contains(t, toast, "fleet-toast--"+ToastError.Key(), "%v", form)
	assert.Contains(t, toast, `Every match in the group "`+name+`" may no longer be the devices this table listed.`, "%v", form)
	assert.Contains(t, toast, "Nothing was done.", "%v", form)
	assert.Contains(t, toast, "Fix: reload the page, check the devices it lists, then select every match and choose the action again", "%v", form)
	assert.NotContains(t, toast, devicesPrototypeWord, "%v", form)
	assert.Empty(t, answer.Header().Get(actionSelectionDoneHeader), "%v keeps the selection", form)

	return toast
}

// TestAbsentLevelEveryMatchAsDrawn draws the devices table of the node of a level,
// and of that node under a label, while the part of the level answers and while it
// does not. It then posts every match while the part does the one and the other.
//
// VALIDATES: the action goes ahead only when the hub can tell the level as it could
// when the table was drawn. It is refused in both directions, with the reason and a
// fix, and so is a form that does not say what was untold while the level is. Rows
// ticked by name are acted on in every case.
// PREVENTS: a push to the whole estate chosen over the one device with no version,
// because the part failed between the page and the action.
func TestAbsentLevelEveryMatchAsDrawn(t *testing.T) {
	cases := untoldLevels()
	for index := range cases {
		level := &cases[index]
		t.Run(level.name, func(t *testing.T) {
			whole, untold := untoldParts(), level.parts()

			for _, group := range []struct{ target, name string }{
				{target: level.node("devices"), name: level.key},
				{target: "/fleet/group/role=cpe/" + level.key + "/devices/", name: "role=cpe, " + level.key},
			} {
				action := "/fleet/action/devices" + group.target[len("/fleet"):]
				told, unsaid := everyMatchOf(t, whole, group.target), everyMatchOf(t, untold, group.target)
				assert.Empty(t, told[devicesFieldUntold], "%s: the part answers", group.target)
				assert.Equal(t, []string{level.key}, unsaid[devicesFieldUntold], "%s", group.target)

				for _, same := range []struct {
					parts *Parts
					form  url.Values
				}{{parts: whole, form: told}, {parts: untold, form: unsaid}} {
					_, toast := postActionOver(t, same.parts, action, same.form)
					assert.Contains(t, toast, "Started task ", "%s", group.target)
				}

				toast := requireEveryMatchRefused(t, untold, group.target, group.name, told)
				assert.Contains(t, toast, "The hub cannot tell the "+level.key+" of any device now, so the group holds every device it could hold")
				toast = requireEveryMatchRefused(t, whole, group.target, group.name, unsaid)
				assert.Contains(t, toast, "The hub could not tell the "+level.key+" of any device when the table was read, and it can now")

				for _, parts := range []*Parts{whole, untold} {
					_, toast = postActionOver(t, parts, action, url.Values{
						devicesFieldAction: {devicesActionDiagnostic}, devicesFieldTool: {"system-version"}, devicesFieldRow: {cpe0200}, paramFilter: {""},
					})
					assert.Contains(t, toast, "Started system-version on 1 device: "+cpe0200+".", "%s: a row ticked by name", group.target)
				}
			}
		})
	}
}

// TestTwoAbsentLevelsEveryMatchAsDrawn posts every match of the devices with no
// version and no group, drawn while neither part, one of them, or both give no
// answer, and posted while each of the four holds.
//
// VALIDATES: the action goes ahead only when the same levels were untold when the
// table was drawn.
// PREVENTS: one level that comes back while the other goes, taken for no change.
func TestTwoAbsentLevelsEveryMatchAsDrawn(t *testing.T) {
	const target = "/fleet/group/version/group/devices/"

	without := func(inventory, assignment bool) *Parts {
		parts := untoldParts()
		if inventory {
			parts.InventoryHealthPart = nil
		}
		if assignment {
			parts.AssignmentPart = nil
		}

		return parts
	}
	states := []struct {
		parts  *Parts
		untold []string
	}{
		{parts: without(false, false)},
		{parts: without(true, false), untold: []string{fieldVersion}},
		{parts: without(false, true), untold: []string{fieldGroup}},
		{parts: without(true, true), untold: []string{fieldVersion, fieldGroup}},
	}

	for drawn := range states {
		form := everyMatchOf(t, states[drawn].parts, target)
		assert.Equal(t, states[drawn].untold, form[devicesFieldUntold])

		for now := range states {
			if now != drawn {
				requireEveryMatchRefused(t, states[now].parts, target, "version, group", form)
				continue
			}
			_, toast := postActionOver(t, states[now].parts, "/fleet/action/devices"+target[len("/fleet"):], form)
			assert.Contains(t, toast, "Started task ", "%v", form)
		}
	}
}

// TestTwoAbsentLevelsStayApart opens a device under a view of the version and
// then the group, while neither part answers.
//
// VALIDATES: each level has its one node, one inside the other, and the row and
// the breadcrumb of each name its own key and its own part.
// PREVENTS: two titles that both read "Not available on this hub yet.", which
// tell nobody what is missing.
func TestTwoAbsentLevelsStayApart(t *testing.T) {
	parts := untoldParts()
	parts.InventoryHealthPart, parts.AssignmentPart = nil, nil

	version := &untoldLevel{key: fieldVersion, class: withoutInventory[0].class, words: withoutInventory[0].words}
	group := &untoldLevel{key: fieldGroup, class: withoutAssignments[0].class, words: withoutAssignments[0].words}

	page := bodyOver(t, parts, "/fleet/device/"+edgeLon01+"/dashboard/?view="+viewByBoth)
	assert.Regexp(t, `data-fleet-key="group/version/dashboard/"[\s\S]*?<span class="fleet-tree-name">\s*`+version.mark(), page)
	assert.Regexp(t, `data-fleet-key="group/version/group/dashboard/"[\s\S]*?<span class="fleet-tree-name">\s*`+group.mark(), page)
	assert.Regexp(t, `href="/fleet/group/version/dashboard/\?view=by-both"[^>]*>\s*`+version.mark(), page)
	assert.Regexp(t, `href="/fleet/group/version/group/dashboard/\?view=by-both"[^>]*>\s*`+group.mark(), page)
	assert.Equal(t, testEstateNames, devicesRows(bodyOver(t, parts, "/fleet/group/version/group/devices/")))
}

// TestAbsentLevelComesBack asks for the same addresses before and after the part
// of the version level answers.
//
// VALIDATES: the address of the node then shows the one device that reported no
// version, as "(no version)" and "(none)", and the address of a value shows its
// devices. The key the browser keeps the expanded row under stays the same.
// PREVENTS: a page that keeps the state of a part that answers, and a node whose
// address dies when it does.
func TestAbsentLevelComesBack(t *testing.T) {
	const (
		node  = "/fleet/group/version/dashboard/?view=" + viewByVersion
		table = "/fleet/group/version/devices/"
		value = "/fleet/group/version=1.4.2/devices/"
		key   = `data-fleet-key="group/version/dashboard/"`
	)
	parts := untoldParts()
	answering := parts.InventoryHealthPart

	parts.InventoryHealthPart = nil
	before := bodyOver(t, parts, node)
	assert.Contains(t, before, key)
	assert.NotContains(t, before, "(no version)")
	assert.Equal(t, testEstateNames, devicesRows(bodyOver(t, parts, table)))
	assert.Empty(t, devicesRows(bodyOver(t, parts, value)))

	parts.InventoryHealthPart = answering
	after := bodyOver(t, parts, node)
	assert.Contains(t, after, key)
	assert.Contains(t, after, "<title>(no version) - Ze Fleet</title>")
	assert.Contains(t, after, `title="version=(none)"`)
	assert.Equal(t, []string{cpe0200}, devicesRows(bodyOver(t, parts, table)))
	assert.Equal(t, []string{cpe0113, edgeLon01, edgeLon02}, devicesRows(bodyOver(t, parts, value)))
}

// TestAbsentLevelTreeFilter narrows the tree by a text while the part of its
// level gives no answer.
//
// VALIDATES: the filter reads names and labels, so it still works: the node of
// the level holds the devices that match and keeps its state.
// PREVENTS: a filtered tree that says "(no version)".
func TestAbsentLevelTreeFilter(t *testing.T) {
	cases := untoldLevels()
	for index := range cases {
		level := &cases[index]
		t.Run(level.name, func(t *testing.T) {
			estate := testAddress(t, "/fleet/estate/dashboard/?view="+level.view)
			tree := bodyOver(t, level.parts(), FragmentLink(fragmentTree, estate, "edge-lon"))

			assert.Regexp(t, `<span class="fleet-tree-name">\s*`+level.mark(), tree)
			assert.Contains(t, tree, `data-fleet-key="device/`+edgeLon01+`"`)
			assert.NotContains(t, tree, `data-fleet-key="device/`+coreLon01+`"`)
			assert.NotContains(t, tree, "(no "+level.key+")")
		})
	}
}

// TestAbsentLevelRolloutTargets opens the new rollout form under a view whose
// first level has no answer, and then with every part.
//
// VALIDATES: the list of targets offers no group and holds the state of the part
// after the name of the level, and "Every device" stays.
// PREVENTS: a rollout to a group nobody knows, and a list that lost its groups
// with no word why.
func TestAbsentLevelRolloutTargets(t *testing.T) {
	cases := untoldLevels()
	for index := range cases {
		level := &cases[index]
		t.Run(level.name, func(t *testing.T) {
			target := "/fleet/estate/rollouts/?sub=" + newRolloutSub + "&view=" + level.view
			state := `<li>Groups by ` + level.key + `:\s*<span class="fleet-absent ` + level.class + `">` + regexp.QuoteMeta(level.words) + `</span></li>`

			whole := bodyOver(t, untoldParts(), target)
			assert.Contains(t, whole, "Group: "+level.value)
			assert.NotContains(t, whole, "Groups by ")

			form := bodyOver(t, level.parts(), target)
			assert.Regexp(t, state, form)
			assert.Contains(t, form, "Every device")
			assert.NotContains(t, form, "Group: ")
		})
	}
}

// TestAbsentLevelEventScope follows the page of a value while the part of the
// level gives no answer, then answers, then gives none again.
//
// VALIDATES: the stream opens. A change of any device makes the tree stale, and
// the content once the hub starts to tell the members and once it stops.
// PREVENTS: a page that shows the state of the part until the operator reloads
// it, and one fetched again for each change while nothing it shows changed.
func TestAbsentLevelEventScope(t *testing.T) {
	ctx := t.Context()
	parts := partsOf(newTestSource())
	answering := parts.InventoryHealthPart
	changed := Event{Kind: EventDeviceChanged, Devices: []string{coreAms01}}

	parts.InventoryHealthPart = nil
	scope, err := newEventScope(ctx, parts, testAddress(t, "/fleet/group/version=1.4.2/dashboard/"))
	require.NoError(t, err)
	assert.Empty(t, scope.members, "no device is taken for a member")
	assert.Equal(t, regionTree, scope.stale(changed))
	assert.Zero(t, scope.settle(ctx, parts), "nobody can tell the members, as before")

	parts.InventoryHealthPart = answering
	assert.Equal(t, regionTree, scope.stale(changed))
	assert.Equal(t, regionContent, scope.settle(ctx, parts), "the part answers now")
	assert.Equal(t, map[string]struct{}{cpe0113: {}, edgeLon01: {}, edgeLon02: {}}, scope.members)

	parts.InventoryHealthPart = nil
	assert.Equal(t, regionTree, scope.stale(changed))
	assert.Equal(t, regionContent, scope.settle(ctx, parts), "the part stopped answering")
	assert.Empty(t, scope.members)
}

// TestAbsentLevelEventScopeAfterAMember has the part of the level stop, then an
// event that makes the page fetch its content again, then the part answer, and then
// the change of a device outside the group.
//
// VALIDATES: the first event tells the scope that the part stopped, whether it is
// the change of a member, a task or a change of the registry, so the last one makes
// the content stale. An estate that could not be read for one event is told in the
// same way. The change of a member that changes nothing else fetches the content
// once.
// PREVENTS: a page that keeps the state of a part that answers again.
func TestAbsentLevelEventScopeAfterAMember(t *testing.T) {
	ctx := t.Context()
	outside := Event{Kind: EventDeviceChanged, Devices: []string{coreAms01}}
	members := map[string]struct{}{cpe0113: {}, edgeLon01: {}, edgeLon02: {}}

	for _, first := range []Event{
		{Kind: EventDeviceChanged, Devices: []string{edgeLon01}},
		{Kind: EventAlarmOpened, Devices: []string{edgeLon01}},
		{Kind: EventTaskEnded},
		{Kind: EventRegistryChanged},
	} {
		t.Run(first.Kind.String(), func(t *testing.T) {
			parts := partsOf(newTestSource())
			answering := parts.InventoryHealthPart
			scope, err := newEventScope(ctx, parts, testAddress(t, "/fleet/group/version=1.4.2/dashboard/"))
			require.NoError(t, err)

			assert.NotZero(t, scope.stale(first)&regionContent, "the page fetches its content again")
			assert.Zero(t, scope.settle(ctx, parts), "the members are the same")

			parts.InventoryHealthPart = nil
			assert.NotZero(t, scope.stale(first)&regionContent)
			assert.Equal(t, regionContent, scope.settle(ctx, parts), "the part stopped answering")

			parts.InventoryHealthPart = answering
			assert.Equal(t, regionTree, scope.stale(outside))
			assert.Equal(t, regionContent, scope.settle(ctx, parts), "the part answers again")
			assert.Equal(t, members, scope.members)
			assert.Equal(t, regionTree, scope.stale(outside))
			assert.Zero(t, scope.settle(ctx, parts), "nothing the page shows changed")
		})
	}

	t.Run("an estate that could not be read", func(t *testing.T) {
		parts := partsOf(newTestSource())
		scope, err := newEventScope(ctx, parts, testAddress(t, "/fleet/group/version=1.4.2/dashboard/"))
		require.NoError(t, err)

		unread := partsOf(&unreachableDevicesSource{testSource: newTestSource(), err: failingPart("The devices cannot be read.")})
		assert.Equal(t, regionTree, scope.stale(outside))
		assert.Equal(t, regionContent, scope.settle(ctx, unread))

		assert.Equal(t, regionTree, scope.stale(outside))
		assert.Equal(t, regionContent, scope.settle(ctx, parts), "the estate is read again")
		assert.Equal(t, members, scope.members)
	})
}

// TestStateLevelIsNeverAbsent groups the estate by state while the
// inventory-health part gives no answer.
//
// VALIDATES: the level keeps its nodes. A connected device that has not diverged
// is Unknown, which is a state and no missing value.
// PREVENTS: a tree by state that hides which devices are offline because nobody
// can read their health.
func TestStateLevelIsNeverAbsent(t *testing.T) {
	parts := partsOf(newTestSource())
	parts.InventoryHealthPart = nil
	snapshot, err := ReadSnapshot(t.Context(), parts)
	require.NoError(t, err)

	tree, err := BuildTree("hub", builtinView(t, fieldState), snapshot.Views)
	require.NoError(t, err)

	titles := []string{}
	for index := range tree.Root.Children {
		assert.Nil(t, tree.Root.Children[index].Missing)
		titles = append(titles, tree.Root.Children[index].Title)
	}
	assert.Equal(t, []string{"Offline", "Diverged", "Unknown"}, titles)
}

// TestAbsentLevelOfAnEmptyEstate groups an estate with no device by version.
//
// VALIDATES: the tree has no node, and no version has a device, which is true
// whatever became of the part.
// PREVENTS: a node of a level over no device at all.
func TestAbsentLevelOfAnEmptyEstate(t *testing.T) {
	tree, err := BuildTree("hub", builtinView(t, fieldVersion), nil)
	require.NoError(t, err)
	assert.Empty(t, tree.Root.Children)
	assert.Zero(t, tree.Root.Total)

	_, err = GroupDevices(nil, []GroupLevel{{Key: fieldVersion, Value: "1.4.2"}})
	requireRefusal(t, err, ErrObjectUnknown)
}
