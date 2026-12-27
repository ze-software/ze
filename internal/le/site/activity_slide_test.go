// VALIDATES: the calendar a talk deck embeds keeps its own drawing.
// PREVENTS: a change to the published activity page that reaches a slide.
package site

import (
	"strings"
	"testing"

	reporewrite "github.com/ze-software/ze/internal/le/repo/rewrite"
)

// TestTheSlideKeepsItsAddedLineCalendar proves the talk slide draws the grid
// without deleted lines and ships the tooltip wording it always shipped.
// Method: give the window's two grids different markers and read which one the
// slide draws.
//
// VALIDATES: the slide counts added lines alone, in its grid and its tooltip.
func TestTheSlideKeepsItsAddedLineCalendar(t *testing.T) {
	window := reporewrite.ActivityWindow{Cells: "<!-- added-only grid -->", CellsWithDeleted: "<!-- grid with deleted lines -->"}
	slide := activityBody(&window)
	if !strings.Contains(slide, "<!-- added-only grid -->") || strings.Contains(slide, "deleted") {
		t.Error("the slide draws deleted lines, so its output changed")
	}
	if strings.Contains(slide, "third-party") || strings.Contains(slide, "thirdParty") {
		t.Error("the slide carries third-party lines, so its output changed")
	}
	if !strings.Contains(slide, `return cell.dataset.linesDisplay + " " + plural(value, "line", "lines") + " added";`+"\n}\n") {
		t.Error("the slide's tooltip no longer ships its added-line wording")
	}
}

func TestActivitySlideKeepsCalendarRepresentation(t *testing.T) {
	window := reporewrite.ActivityWindow{}
	body := activityBody(&window)
	if strings.Contains(body, `role="tab"`) {
		t.Error("slide embed must retain its existing calendar without page tabs")
	}
	if !strings.Contains(body, `class="activity-grid"`) {
		t.Error("slide embed lost its calendar grid")
	}
}
