// Design: website/AI.md -- the ring of the last year around the mascot
package site

import (
	"math"
	"strings"
	"testing"
	"time"

	reporewrite "github.com/ze-software/ze/internal/le/repo/rewrite"
)

// yearRingFixture is the 365 days that end on 26 December 2026, one commit on
// each, and 40 more on 10 October 2026.
func yearRingFixture() *reporewrite.ActivityYear {
	year := &reporewrite.ActivityYear{
		Start:   time.Date(2025, time.December, 27, 0, 0, 0, 0, time.UTC),
		Commits: make([]int, reporewrite.ActivityYearDays),
	}
	for index := range year.Commits {
		year.Commits[index] = 1
	}
	october := time.Date(2026, time.October, 10, 0, 0, 0, 0, time.UTC)
	year.Commits[int(october.Sub(year.Start).Hours()/24)] += 40
	return year
}

// VALIDATES: the ruling on the ring's layout. Each month starts on its
// hour of a clock, January at 12 and December at 11, and ends before the next.
// PREVENTS: the months turning with the day the page was built.
func TestTheYearRingPlacesMonthsLikeClockHours(t *testing.T) {
	for month := time.January; month <= time.December; month++ {
		first := yearDayAngle(time.Date(2026, month, 1, 0, 0, 0, 0, time.UTC))
		last := yearDayAngle(time.Date(2026, month+1, 0, 0, 0, 0, 0, time.UTC))
		hour := float64(month-time.January) * 30
		if math.Abs(first-hour) > 0.001 {
			t.Errorf("%s starts at %.3f degrees, want %.0f", month, first, hour)
		}
		if last <= hour+28 || last >= hour+30 {
			t.Errorf("%s ends at %.2f degrees, want just before %.0f", month, last, hour+30)
		}
	}

	page := yearRingHTML(yearRingFixture(), nil)
	for name, place := range map[string]string{
		"Jan": `x="285.0" y="151.0"`, "Apr": `x="419.0" y="285.0"`,
		"Jul": `x="285.0" y="419.0"`, "Oct": `x="151.0" y="285.0"`,
	} {
		if !strings.Contains(page, place+` dy="4">`+name+`</text>`) {
			t.Errorf("%s does not stand at %s", name, place)
		}
	}
	if lines := strings.Count(page, "<line "); lines != reporewrite.ActivityYearDays {
		t.Errorf("the ring draws %d days, want %d", lines, reporewrite.ActivityYearDays)
	}
	if !strings.Contains(page, "The arrow marks the latest, 26 December 2026.") {
		t.Error("the ring does not name its latest day")
	}
}

// VALIDATES: the ruling on the month summaries. A month says its commits and
// its landmarks, oldest first; the running month also names the days of the
// year before that stand beside it.
// PREVENTS: a month that shows a number with nothing about what was done.
func TestAYearRingMonthSaysWhatLanded(t *testing.T) {
	year := yearRingFixture()
	landmarks := []milestone{
		{Date: "2026-10-25", Title: "Shared route policy"},
		{Date: "2026-10-05", Title: "Ze appliance kernel"},
		{Date: "2026-11-09", Title: "BGP route aggregation"},
		{Date: "2025-12-15", Title: "BGP engine"},
	}
	for month, want := range map[time.Month]string{
		time.October:  "October 2026: 71 commits. New: Ze appliance kernel; Shared route policy.",
		time.November: "November 2026: 30 commits. New: BGP route aggregation.",
		time.February: "February 2026: 28 commits.",
		time.December: "December 2026: 26 commits so far. 27 to 31 December 2025: 5 commits.",
	} {
		if got := yearMonthText(year, month, landmarks); got != want {
			t.Errorf("%s says %q, want %q", month, got, want)
		}
	}
	if !strings.Contains(yearRingHTML(year, landmarks), `aria-label="October 2026: 71 commits. New: Ze appliance kernel; Shared route policy."`) {
		t.Error("the ring's October does not carry its summary")
	}
}

// VALIDATES: the homepage draws the ring around the mascot in the first-year
// section, with the milestones file's landmarks.
// PREVENTS: the ring leaving the homepage while its own tests stay green.
func TestHomepageDrawsTheYearRingAroundTheMascot(t *testing.T) {
	page, _ := renderHomeFixture(t)
	project := sliceBetween(t, page, `<div class="year-ring">`, "</section>")
	ring, mascot := strings.Index(project, `class="year-days"`), strings.Index(project, `class="hero-mascot"`)
	if ring < 0 || mascot < ring {
		t.Fatalf("the ring stands at %d and the mascot at %d, want the mascot inside the ring's box, after it", ring, mascot)
	}
	if months := strings.Count(project, `<text tabindex="0" role="img" aria-label="`); months != 12 {
		t.Errorf("the ring names %d months, want 12", months)
	}
}
