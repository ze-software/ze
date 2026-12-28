// Design: docs/architecture/fleet-interface.md -- what an operator reads while nobody can tell the group and the template of a device
// Related: unavailable_device_test.go -- the same for the other parts behind one device
// Related: absent_walk_test.go -- the registry walk, which judges every place of a page
// Related: manage_test.go -- the source of the Config tab and of the administration pages

package fleetui

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The problems the assignment parts of these tests answer.
const (
	failingAssignmentWords = "The groups and the templates cannot be read."
	refusedAssignmentWords = "Your authorization profile does not allow reading the groups."
)

// The group and the template of edge-lon-01 in these tests, and the addresses of
// the two administration pages that show them.
const (
	assignedGroup    = "edge-routers"
	assignedTemplate = "edge-base"
	adminDevicesPath = "/fleet/admin/devices/"
	templatePanel    = "/fleet/admin/templates/?id=" + assignedTemplate
	templateLink     = `href="` + templatePanel + `"`
)

// answeringAssignments is an assignment part that answers facts, or err when it
// is set.
type answeringAssignments struct {
	facts map[string]Assignment
	err   error
}

func (part answeringAssignments) Assignments(context.Context) (map[string]Assignment, error) {
	return part.facts, part.err
}

func (part answeringAssignments) AssignmentOf(_ context.Context, name string) (Assignment, error) {
	return part.facts[name], part.err
}

// someAssignments answers a part that knows two devices of the test estate:
// edge-lon-01 has a group and a template, and core-lon-01 has neither. Nobody
// reported the five others, of which core-ams-01 is offline.
func someAssignments() answeringAssignments {
	return answeringAssignments{facts: map[string]Assignment{
		edgeLon01: {Group: Given(assignedGroup), Template: Given(assignedTemplate)},
		coreLon01: {Group: None[string](), Template: None[string]()},
	}}
}

// withoutAssignments holds the three ways a set has no answer of the assignment
// part, and what a page draws for each.
var withoutAssignments = []struct {
	name  string
	part  AssignmentPart
	class string
	words string
}{
	{name: "left out", class: "fleet-not-available-assignment", words: "Not available on this hub yet."},
	{
		name: "failing", part: answeringAssignments{err: failingPart(failingAssignmentWords)},
		class: "fleet-failed-assignment", words: failingAssignmentWords + " The store is closed. Fix: ze show doctor",
	},
	{
		name: "refusing", part: answeringAssignments{err: refusingPart(refusedAssignmentWords)},
		class: "fleet-failed-assignment", words: refusedAssignmentWords + " The hub denied the command. Fix: ask an administrator",
	},
}

// assignmentRow answers the markup of the row labeled label in a list of values,
// or the empty text when there is none.
func assignmentRow(markup, label string) string {
	for _, row := range strings.Split(markup, `<div class="fleet-kv-row`)[1:] {
		if strings.Contains(row, ">"+label+"</dt>") {
			held, _, _ := strings.Cut(row, "</dd>")

			return held
		}
	}

	return ""
}

// assignmentCell answers the markup of the Group cell of the device named name on
// the Devices administration page.
func assignmentCell(t *testing.T, parts *Parts, name string) string {
	t.Helper()

	for _, row := range sampledRowMarkup.FindAllString(bodyOver(t, parts, adminDevicesPath), -1) {
		cells := sampledCellMarkup.FindAllString(row, -1)
		for index, cell := range cells {
			// The Group cell follows the name, which links to the device.
			if strings.Contains(cell, `href="`+deviceTarget(name, TabDashboard)+`"`) {
				require.Greater(t, len(cells), index+1)

				return cells[index+1]
			}
		}
	}
	require.Fail(t, "the Devices administration page has no row", name)

	return ""
}

// assignmentPlaces answers the markup of each place that shows the group or the
// template of the device named name over part, by the name of the place. The
// offline core-ams-01 has no Configuration card.
func assignmentPlaces(t *testing.T, part AssignmentPart, name string) map[string]string {
	t.Helper()

	manage, device, dashboard := partsOf(newManageSource()), partsOf(newDeviceTestSource()), partsOf(newDashboardSource())
	manage.AssignmentPart, device.AssignmentPart, dashboard.AssignmentPart = part, part, part

	state := assignmentState(t, manage, name)
	places := map[string]string{
		"Config tab, source":        assignmentRow(state, "Source"),
		"Config tab, group":         assignmentRow(state, devicesWordGroup),
		"System tab, group":         assignmentRow(inventorySection(t, device, fragmentDeviceLabels, name), "Configuration group"),
		"Devices page, Group cell":  assignmentCell(t, manage, name),
		"Devices page, Group panel": assignmentRow(bodyOver(t, manage, adminDevicesPath+"?id="+name), devicesWordGroup),
	}

	card := assignmentRow(inventoryCard(t, dashboard, deviceTarget(name, TabDashboard), cardConfiguration), "Template")
	if name == coreAms01 {
		assert.Empty(t, card, "the dashboard of an offline device has no live card")

		return places
	}
	places["Configuration card"] = card

	return places
}

// assignmentState answers the state line of the Config tab of the device named
// name.
func assignmentState(t *testing.T, parts *Parts, name string) string {
	t.Helper()

	return bodyOver(t, parts, FragmentLink(fragmentConfigState, testAddress(t, deviceTarget(name, tabDeviceConfig)), ""))
}

// templatePreview answers the side panel of the template edge-base over part, and
// the text of its Preview card.
func templatePreview(t *testing.T, part AssignmentPart) (panel, preview string) {
	t.Helper()

	parts := partsOf(newManageSource())
	parts.AssignmentPart = part
	panel = bodyOver(t, parts, templatePanel)
	_, after, found := strings.Cut(panel, `aria-label="Preview">`)
	require.True(t, found, "the side panel has a Preview card")
	card, _, _ := strings.Cut(after, "</section>")

	return panel, card
}

// TestAssignmentMissing opens each place the assignment part feeds while that
// part is left out, fails, and refuses the account.
//
// VALIDATES: the source and the group on the Config tab, the configuration group
// on the System tab, the template of the Configuration card, and the group of the
// Devices administration page and of its side panel hold the state of the part, for
// a device that has both and for one that has neither. The side panel of a template
// holds the state in place of the devices that use it, and the dialog of its change
// holds it in place of the count of connected ones.
// PREVENTS: a device said to have no group or its own configuration, and a template
// said to be used by no device, because nobody could read who uses it.
func TestAssignmentMissing(t *testing.T) {
	for _, tc := range withoutAssignments {
		t.Run(tc.name, func(t *testing.T) {
			for _, name := range []string{edgeLon01, coreLon01, coreAms01} {
				for place, markup := range assignmentPlaces(t, tc.part, name) {
					assert.Contains(t, markup, tc.class, "%s of %s", place, name)
					assert.Contains(t, markup, tc.words, "%s of %s", place, name)
					assert.NotContains(t, markup, "<a ", "%s of %s: there is no name to link to", place, name)
					assert.NotContains(t, markup, "Its own configuration", "%s of %s", place, name)
				}
			}

			panel, preview := templatePreview(t, tc.part)
			assert.Contains(t, sampledText(preview), "Devices "+tc.words)
			assert.Contains(t, preview, tc.class)
			assert.NotContains(t, preview, "Preview for")
			assert.Contains(t, panel, `data-confirm-missing="The hub cannot say which devices use this template. `+tc.words+`"`)
			assert.Contains(t, panel, `data-confirm-missing-class="`+tc.class+`"`)
			assert.NotContains(t, panel, "would receive a new configuration")
			assert.Contains(t, sampledText(panel), "Devices using it 2", "the count of the template part stays")
		})
	}
}

// TestAssignmentKnown opens the same places while the part answers: a device with
// a group and a template, one known to have neither, and one nobody reported.
//
// VALIDATES: the names are shown, and the source links to its template. A device
// known to have no template has its own configuration, and one known to have no
// group reads "No value". A device nobody reported reads "Not reported" in every
// place. No place holds a state of the part.
// PREVENTS: "Not reported" and "none" read as one, either way.
func TestAssignmentKnown(t *testing.T) {
	const noValue, notReported = `title="No value"`, "Not reported"

	t.Run("a group and a template", func(t *testing.T) {
		places := assignmentPlaces(t, someAssignments(), edgeLon01)
		assert.Contains(t, sampledText(places["Config tab, source"]), "Source Template "+assignedTemplate)
		assert.Contains(t, places["Config tab, source"], templateLink)
		assert.Contains(t, sampledText(places["Configuration card"]), "Template "+assignedTemplate)
		for _, place := range []string{
			"Config tab, group", "System tab, group", "Devices page, Group cell", "Devices page, Group panel",
		} {
			assert.Contains(t, places[place], assignedGroup, "%s", place)
		}
	})

	t.Run("no group and no template", func(t *testing.T) {
		places := assignmentPlaces(t, someAssignments(), coreLon01)
		assert.Contains(t, sampledText(places["Config tab, source"]), "Source Its own configuration")
		assert.Empty(t, places["Config tab, group"], "no group assigns a template")
		for _, place := range []string{
			"System tab, group", "Configuration card", "Devices page, Group cell", "Devices page, Group panel",
		} {
			assert.Contains(t, places[place], noValue, "%s", place)
			assert.NotContains(t, places[place], notReported, "%s", place)
		}
	})

	t.Run("nobody reported", func(t *testing.T) {
		for place, markup := range assignmentPlaces(t, someAssignments(), edgeLon02) {
			assert.Contains(t, markup, notReported, "%s", place)
			assert.NotContains(t, markup, noValue, "%s", place)
			assert.NotContains(t, markup, "Its own configuration", "%s", place)
			assert.NotContains(t, markup, "-assignment", "%s: the part answered", place)
		}
	})
}

// TestTemplatePanelCountsWhatIsKnown opens the side panel of a template while the
// part knows the template of two devices, and while it knows that none uses one.
//
// VALIDATES: the devices known to use the template are listed. The devices whose
// template nobody reported are counted beside them, and the dialog of the change
// gives its count as the least, with how many connected devices nobody reported.
// When every device is known, the count is exact and no line is about a missing one.
// PREVENTS: a change that reaches more devices than its dialog says.
func TestTemplatePanelCountsWhatIsKnown(t *testing.T) {
	t.Run("some nobody reported", func(t *testing.T) {
		panel, preview := templatePreview(t, someAssignments())
		assert.Contains(t, sampledText(preview), "Preview for "+edgeLon01)
		assert.Contains(t, sampledText(preview), "Devices whose template is not reported 5")
		assert.NotContains(t, preview, coreLon01, "it is known to use none")
		assert.Contains(t, panel, "At least 1 connected device would receive a new configuration")
		assert.Contains(t, panel, "Nobody reported the template of 4 connected devices.")
		assert.NotContains(t, panel, "data-confirm-missing")
	})

	t.Run("every one known", func(t *testing.T) {
		known := map[string]Assignment{}
		devices := testDevices()
		for index := range devices {
			known[devices[index].Name] = Assignment{Group: None[string](), Template: None[string]()}
		}

		panel, preview := templatePreview(t, answeringAssignments{facts: known})
		assert.NotContains(t, sampledText(preview), "Devices")
		assert.NotContains(t, preview, "Preview for")
		assert.Contains(t, panel, `data-confirm-detail="0 connected devices would receive a new configuration`)
		assert.NotContains(t, panel, "Nobody reported")
		assert.NotContains(t, panel, "data-confirm-missing")
	})
}
