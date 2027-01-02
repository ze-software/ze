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
// second whole run has, a mark that is drawn without the part, and a control
// whose confirm dialog would not show the state. It accepts
// the state in a row that took the place of the part's rows, in the title of
// the document, and the word Unknown in the icon of a tree row. The icon of the
// estate or of a group may say nothing without the activity part, and that of a
// device may not. A fact of another part may stand in place of the state only
// where an exemption names the card and every word, and with no other word. The
// Management card may lose its link without the inventory-health part, and may
// then say its heading alone. A card "Tasks" that a state replaced is judged by
// that state, and not by the task panel of the same name, and one that nothing
// replaced is refused. The title of the document holds the error of
// a part that failed, and one that hides it is refused.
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

	t.Run("a card with the name of the task panel", func(t *testing.T) {
		// Every page of the shell has the task panel, named "Tasks" too.
		page := func(marked bool) fleetui.Page {
			return walkTestMarkup(func(actor, state string, _ int) string {
				if actor != "" {
					return `<section class="fleet-card" aria-label="Tasks">` + actor + `</section>`
				}
				if marked {
					return `<div class="fleet-hero">` + state + `</div>`
				}

				return ""
			})
		}

		walk, _, _ := newTestWalk(t, page(true))
		assert.Empty(t, walk.checkPart(t.Context(), walkTestPart), "a state took the place of the card")

		walk, _, _ = newTestWalk(t, page(false))
		findings := walk.checkPart(t.Context(), walkTestPart)
		for _, run := range both {
			assert.True(t, walkFound(findings, run, `page > card "Tasks"`), "%s: %v", run, findings)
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

	t.Run("a control that is not drawn without the part", func(t *testing.T) {
		page := func(without string) fleetui.Page {
			return walkTestMarkup(func(actor, state string, _ int) string {
				control := without
				if actor != "" {
					control = `<button type="button" data-confirm-action="Save it">Save ` + actor + `</button>`
				}

				return `<div class="fleet-terminal-head">` + actor + state + `</div>` + control
			})
		}
		undrawn := []walkExemption{{part: walkTestPart, kind: walkConfirm, undrawn: true, reason: "the test page"}}

		walk, _, _ := newTestWalk(t, page(""))
		walk.exempt = undrawn
		assert.Empty(t, walk.checkPart(t.Context(), walkTestPart))
		assert.Empty(t, walk.unusedExemptions())

		walk, _, _ = newTestWalk(t, page(`<button type="button" data-confirm-action="Save it">Save old</button>`))
		walk.exempt = undrawn
		findings := walk.checkPart(t.Context(), walkTestPart)
		for _, run := range both {
			assert.True(t, walkFound(findings, run, `confirm "Save it"`), "%s: %v", run, findings)
		}
	})

	t.Run("a control that opens the confirm dialog", func(t *testing.T) {
		page := func(marked bool) fleetui.Page {
			return walkTestMarkup(func(actor, state string, _ int) string {
				attributes := ` title="` + actor + `"`
				if actor == "" {
					attributes = ""
				}
				if actor == "" && marked {
					class, _, _ := strings.Cut(strings.TrimPrefix(state, `<span class="`), `"`)
					attributes = ` data-confirm-missing="the state" data-confirm-missing-class="` + class + `"`
				}

				return `<button data-confirm-action="Push"` + attributes + `>Push</button>`
			})
		}

		walk, _, _ := newTestWalk(t, page(true))
		assert.Empty(t, walk.checkPart(t.Context(), walkTestPart))

		walk, _, _ = newTestWalk(t, page(false))
		findings := walk.checkPart(t.Context(), walkTestPart)
		for _, run := range both {
			assert.True(t, walkFound(findings, run, ` > confirm "Push"`), "%s: %v", run, findings)
		}
	})

	t.Run("a fact of another part", func(t *testing.T) {
		const fact = `<div class="fleet-kv-row"><dt>processor</dt><dd>8 cores</dd></div>`
		page := func(card, without string) fleetui.Page {
			return walkTestMarkup(func(actor, _ string, _ int) string {
				held := without
				if actor != "" {
					held = `<div class="fleet-hero">The device is offline.</div>`
				}

				return `<section class="fleet-card" aria-label="` + card + `">` + held + `</section>`
			})
		}
		exempt := []walkExemption{{
			part: walkTestPart, within: ` > card "Hardware"`, says: []string{"Hardware", "processor", "8 cores"}, reason: "the test page",
		}}

		walk, _, _ := newTestWalk(t, page("Hardware", fact))
		walk.exempt = exempt
		assert.Empty(t, walk.checkPart(t.Context(), walkTestPart))
		assert.Empty(t, walk.unusedExemptions())

		for name, fault := range map[string]struct{ card, without string }{
			"nothing":        {card: "Hardware"},
			"half the fact":  {card: "Hardware", without: `<div class="fleet-kv-row"><dt>processor</dt><dd></dd></div>`},
			"another word":   {card: "Hardware", without: fact + `<p>All good</p>`},
			"another card":   {card: "Resources", without: fact},
			"no fact at all": {card: "Hardware", without: `<p>edge-lon-01 reported no hardware.</p>`},
		} {
			walk, _, _ = newTestWalk(t, page(fault.card, fault.without))
			walk.exempt = exempt
			findings := walk.checkPart(t.Context(), walkTestPart)
			for _, run := range both {
				assert.True(t, walkFound(findings, run, ` > card "`+fault.card+`" > hero`), "%s, %s: %v", name, run, findings)
			}
		}
	})

	t.Run("the card that loses its link", func(t *testing.T) {
		walk := &absentWalk{exempt: walkExemptions, excused: map[int]bool{}}
		for _, tc := range []struct {
			name, card, held string
			excused          bool
		}{
			{name: "the heading alone", card: "Management", excused: true},
			{name: "the link", card: "Management", held: `<a href="https://192.0.2.1:443/">Open the device's own interface</a>`},
			{name: "another word", card: "Management", held: `<p>The device has no address.</p>`},
			{name: "another card", card: "Identity"},
		} {
			// The section of the System tab holds the card, and a fragment is the card.
			card := `<section class="fleet-card" aria-label="` + tc.card + `"><h2>` + tc.card + `</h2>` + tc.held + `</section>`
			for name, markup := range map[string]string{
				`page > card "` + tc.card + `"`:                          card,
				`page > card "` + tc.card + `" > card "` + tc.card + `"`: `<section class="fleet-device-section" aria-label="` + tc.card + `">` + card + `</section>`,
			} {
				places := walkTestParse(t, markup)
				require.Contains(t, places, name)
				assert.Equal(t, tc.excused, walk.excuses("inventory-health", walkCard, name, places[name].words), "%s: %s", tc.name, name)
			}
		}
	})

	t.Run("the title of the document", func(t *testing.T) {
		const title = "page > document"
		assert.True(t, walkTestParse(t, "<title>version, not available on this hub yet</title>")[title].holds(walkTestPart, false))
		assert.False(t, walkTestParse(t, "<title>(no version)</title>")[title].holds(walkTestPart, false))

		assert.True(t, walkTestParse(t, "<title>version, "+walkFailedWords+"</title>")[title].holds(walkTestPart, true))
		assert.False(t, walkTestParse(t, "<title>version, could not be read</title>")[title].holds(walkTestPart, true), "a title that hides the error")
		assert.False(t, walkTestParse(t, "<title>(no version)</title>")[title].holds(walkTestPart, true))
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
