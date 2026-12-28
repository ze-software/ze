// Design: docs/architecture/fleet-interface.md -- the faults the judgment of the registry walk is proved with
// Related: absent_walk_judge_test.go -- the judgment
// Related: absent_walk_test.go -- newTestWalk and walkTestMarkup, which serve a page of a test

package fleetui_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/net/html"

	"github.com/ze-software/ze/internal/component/web/fleetui"
)

// walkFound reports whether a finding of run is about a place whose name ends
// with place.
func walkFound(findings []walkFinding, run, place string) bool {
	return slices.ContainsFunc(findings, func(finding walkFinding) bool {
		return finding.run == run && strings.HasSuffix(finding.place, place)
	})
}

// walkTestParse answers the places of markup.
func walkTestParse(t *testing.T, markup string) walkPlaces {
	t.Helper()

	document, err := html.Parse(strings.NewReader(markup))
	require.NoError(t, err)

	return walkMarkup(document)
}

// TestAbsentPartWalkJudgesTheWholePlace walks pages that show the state of a
// missing part, each correct once and with a fault beside the state once.
//
// VALIDATES: the walk refuses a place that says something else of the part
// beside its state, in the head of the console, a pane state, the tree view
// menu, and a card whose rows the part names. It refuses a place only the
// second whole run has, and a mark that is drawn without the part. It accepts
// the state in a row that took the place of the part's rows, in the title of
// the document, and the word Unknown in the icon of a tree row. The icon of the
// estate or of a group may say nothing without the activity part, and that of a
// device may not.
// PREVENTS: one state mark that clears everything around it, and a walk that
// refuses a correct page.
func TestAbsentPartWalkJudgesTheWholePlace(t *testing.T) {
	both := []string{walkRunLeftOut, walkRunFailing}

	for class, place := range map[string]string{
		"fleet-terminal-head": " > console-head", "fleet-hero": " > hero", "fleet-tree-view": ` > menu "Profile"`,
	} {
		t.Run("other words in "+class, func(t *testing.T) {
			page := func(other string) fleetui.Page {
				return walkTestMarkup(func(actor, state string, _ int) string {
					beside := other
					if actor != "" {
						beside = ""
					}

					return `<div class="` + class + `"><b>Profile</b><i>` + actor + `</i>` + state + beside + `</div>`
				})
			}

			walk, _, _ := newTestWalk(t, page(""))
			assert.Empty(t, walk.checkPart(t.Context(), walkTestPart))

			walk, _, _ = newTestWalk(t, page("<i>none granted</i>"))
			findings := walk.checkPart(t.Context(), walkTestPart)
			for _, run := range both {
				assert.True(t, walkFound(findings, run, place), "%s: %v", run, findings)
			}
		})
	}

	t.Run("rows the part names", func(t *testing.T) {
		page := func(other string) fleetui.Page {
			return walkTestMarkup(func(actor, state string, _ int) string {
				row := `<div class="fleet-kv-row"><dt>` + actor + `</dt><dd>open</dd></div>`
				if actor == "" {
					row = `<div class="fleet-kv-row"><dt>Alarms</dt><dd>` + state + `</dd></div>` + other
				}

				return `<section class="fleet-panel-card" aria-label="Rows">` + row + `</section>`
			})
		}

		walk, _, _ := newTestWalk(t, page(""))
		assert.Empty(t, walk.checkPart(t.Context(), walkTestPart))

		walk, _, _ = newTestWalk(t, page(`<div class="fleet-kv-row"><dt>Count</dt><dd>none</dd></div>`))
		findings := walk.checkPart(t.Context(), walkTestPart)
		for _, run := range both {
			assert.True(t, walkFound(findings, run, ` > card "Rows"`), "%s: %v", run, findings)
		}
	})

	t.Run("a place only the second whole run has", func(t *testing.T) {
		walk, _, _ := newTestWalk(t, walkTestMarkup(func(_, _ string, devices int) string {
			row := ""
			if devices > 0 {
				row = `<div class="fleet-kv-row"><dt>Late</dt><dd>shown</dd></div>`
			}

			return `<section class="fleet-card" aria-label="Once">` + row + `</section>`
		}))
		findings := walk.checkPart(t.Context(), walkTestPart)
		for _, run := range both {
			assert.True(t, walkFound(findings, run, ` > card "Once"`), "%s: %v", run, findings)
		}
	})

	t.Run("a mark drawn without the part", func(t *testing.T) {
		page := func(without string) fleetui.Page {
			return walkTestMarkup(func(actor, state string, _ int) string {
				mark := without
				if actor != "" {
					mark = `<p class="fleet-dashboard-line">3</p>`
				}

				return `<div class="fleet-terminal-head">` + actor + state + `</div>` + mark
			})
		}
		gone := []walkExemption{{part: walkTestPart, kind: walkLine, gone: true, reason: "the test page"}}

		walk, _, _ := newTestWalk(t, page(""))
		walk.exempt = gone
		assert.Empty(t, walk.checkPart(t.Context(), walkTestPart))
		assert.Empty(t, walk.unusedExemptions())

		walk, _, _ = newTestWalk(t, page(`<p class="fleet-dashboard-line">0</p>`))
		walk.exempt = gone
		findings := walk.checkPart(t.Context(), walkTestPart)
		for _, run := range both {
			assert.True(t, walkFound(findings, run, " > attention-line"), "%s: %v", run, findings)
		}
	})

	t.Run("the title of the document", func(t *testing.T) {
		const title = "page > document"
		assert.True(t, walkTestParse(t, "<title>version, not available on this hub yet</title>")[title].holds(walkTestPart, false))
		assert.False(t, walkTestParse(t, "<title>(no version)</title>")[title].holds(walkTestPart, false))
	})

	t.Run("the icon of a tree row", func(t *testing.T) {
		const icon = "page > state"
		walk := &absentWalk{exempt: walkExemptions, excused: map[int]bool{}}
		for word, excused := range map[string]bool{"Unknown": true, "Healthy": false} {
			places := walkTestParse(t, `<span class="fleet-tree-icon"><span class="fleet-object-icon"><i>`+word+`</i></span></span>`)
			require.Contains(t, places, icon)
			assert.Equal(t, []string{word}, places[icon].words)
			assert.Equal(t, excused, walk.excuses("inventory-health", walkState, icon, places[icon].words), word)
		}
	})

	t.Run("the icon of a row with no state", func(t *testing.T) {
		walk := &absentWalk{exempt: walkExemptions, excused: map[int]bool{}}
		for _, tc := range []struct {
			key, text string
			excused   bool
		}{
			{key: "estate", excused: true},
			{key: "group/site=lon/dashboard/", excused: true},
			{key: "estate", text: "A task is running."},
			{key: "group/site=lon/dashboard/", text: "A task is running."},
			{key: "device/edge-lon-01"},
		} {
			places := walkTestParse(t, `<ul><li class="fleet-tree-item" data-fleet-key="group/role=edge/dashboard/">`+
				`<ul><li class="fleet-tree-item" data-fleet-key="`+tc.key+`"><span class="fleet-tree-icon">`+tc.text+`</span></li></ul></li></ul>`)
			icon := `page > level "group/role=edge/dashboard/" > level "` + tc.key + `" > state`
			require.Contains(t, places, icon)
			assert.Equal(t, tc.excused, walk.excuses("activity", walkState, icon, places[icon].words), "%s says %q", tc.key, tc.text)
		}
	})
}
