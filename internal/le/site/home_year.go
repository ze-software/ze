// Design: website/AI.md -- the ring of the last year around the mascot
// Detail: website/assets/js/home-visuals.js says what the day or month under the pointer holds.
// Related: internal/le/repo/rewrite/activityyear.go counts the commits
package site

import (
	"html"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	reporewrite "github.com/ze-software/ze/internal/le/repo/rewrite"
)

// The ring's geometry, in the units of its viewBox. home-visuals.js reads the
// center and the radius from the page.
const (
	yearRingWidth     = 570
	yearRingMinHeight = 505
	yearRingCenter    = 285
	yearRingRadius    = 158
	yearRingLength    = 100 // the line of the busiest day
	yearRingNames     = 134 // the radius the month names stand on
)

// yearRingLevels are the fewest commits of the second to the fifth color. A day
// with any commit has at least the first, and a day without one has none.
var yearRingLevels = [...]int{15, 35, 80, 180}

func yearRingLevel(commits int) int {
	if commits == 0 {
		return 0
	}
	level := 1
	for _, fewest := range yearRingLevels {
		if commits >= fewest {
			level++
		}
	}
	return level
}

// yearRingPoint answers the point at radius and angle, in degrees clockwise
// from the top of the ring.
func yearRingPoint(radius, angle float64) (x, y float64) {
	sin, cos := math.Sincos(angle * math.Pi / 180)
	return yearRingCenter + radius*sin, yearRingCenter - radius*cos
}

// yearDayAngle places a day the way a clock's hour hand places a time: each month
// starts on its own hour and runs to the next, with January at 12 and February
// at 1. A day keeps its place whichever year it is in.
func yearDayAngle(day time.Time) float64 {
	const hour = 30
	length := time.Date(day.Year(), day.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
	return (float64(day.Month()-time.January) + float64(day.Day()-1)/float64(length)) * hour
}

// homeYearRing draws one line per day of the last full year, as long as the
// day's commits, the names of its months, an arrow at the latest day, and the
// sentence under it. The picture needs no script; the script only replaces the
// sentence with the day or the month the reader points at. A month's sentence
// is also its accessible name, so a screen reader and a pointer get the same
// words.
func homeYearRing(paths Paths) (string, error) {
	var landmarks milestoneData
	if err := readSourceJSON(paths.Source, milestonesDataFile, &landmarks); err != nil {
		return "", err
	}
	year, err := reporewrite.MeasureLastYear(paths.Repository, buildClock())
	if err != nil {
		return "", err
	}
	return yearRingHTML(&year, landmarks.Milestones), nil
}

func yearRingHTML(year *reporewrite.ActivityYear, landmarks []milestone) string {
	total, active, busiest := 0, 0, 0
	for index, commits := range year.Commits {
		total += commits
		if commits > 0 {
			active++
		}
		if commits > year.Commits[busiest] {
			busiest = index
		}
	}
	const sayDay = "2 January 2006"
	day := func(index int) time.Time { return year.Start.AddDate(0, 0, index) }
	number := func(value float64) string { return strconv.FormatFloat(value, 'f', 1, 64) }

	var marks textbuf.Buffer
	marks.Reset()
	lowest := float64(yearRingMinHeight)
	for index, commits := range year.Commits {
		length := 3 + yearRingLength*float64(commits)/float64(max(1, year.Commits[busiest]))
		x1, y1 := yearRingPoint(yearRingRadius, yearDayAngle(day(index)))
		x2, y2 := yearRingPoint(yearRingRadius+length, yearDayAngle(day(index)))
		lowest = max(lowest, y2+4)
		marks.Str(`<line class="year-`).Int(int64(yearRingLevel(commits))).Str(`" data-n="`).Int(int64(commits)).
			Str(`" x1="`).Str(number(x1)).Str(`" y1="`).Str(number(y1)).
			Str(`" x2="`).Str(number(x2)).Str(`" y2="`).Str(number(y2)).Str(`"/>`)
	}
	for month := time.January; month <= time.December; month++ {
		x, y := yearRingPoint(yearRingNames, float64(month-time.January)*30)
		marks.Str(`<text tabindex="0" role="img" aria-label="`).
			Str(html.EscapeString(yearMonthText(year, month, landmarks))).
			Str(`" x="`).Str(number(x)).Str(`" y="`).Str(number(y)).Str(`" dy="4">`).Str(month.String()[:3]).Str(`</text>`)
	}
	latest := day(len(year.Commits) - 1)
	marks.Str(`<path class="year-latest" d="`)
	for index, corner := range [...][2]float64{{-4, 0}, {-12, -2}, {-12, 2}} {
		x, y := yearRingPoint(yearRingRadius+corner[0], yearDayAngle(latest)+corner[1])
		marks.Str([...]string{"M", "L", "L"}[index]).Str(number(x)).Str(` `).Str(number(y))
	}
	marks.Str(`Z"/>`)

	var out textbuf.Buffer
	out.Reset().Str(`<svg class="year-days" viewBox="0 0 `).Int(yearRingWidth).Str(` `).Int(int64(math.Ceil(lowest))).
		Str(`" data-first="`).Str(year.Start.Format("2006-01-02")).
		Str(`" data-center="`).Int(yearRingCenter).Str(`" data-radius="`).Int(yearRingRadius).
		Str(`" role="group" aria-label="Commits to Ze on each day of the last year. The busiest day was `).
		Str(day(busiest).Format(sayDay)).Str(`, with `).Int(int64(year.Commits[busiest])).Str(` commits.">`).
		Str(marks.String()).Str("</svg>\n").
		Str(`<p class="year-note"><span data-vis-idle><strong>`).Str(groupThousands(total)).Str(` commits</strong>`)
	if active == len(year.Commits) {
		out.Str(` in the last `).Int(int64(active)).Str(` days, with at least one every day.`)
	} else {
		out.Str(` on `).Int(int64(active)).Str(` of the last `).Int(int64(len(year.Commits))).Str(` days.`)
	}
	out.Str(` One line is one day. The arrow marks the latest, `).Str(latest.Format(sayDay)).
		Str(`.</span><span data-vis-live hidden aria-hidden="true"></span></p>`)
	return out.String()
}

// yearMonthText says what one month of the ring holds: its commits, then the
// landmarks dated in it, oldest first.
//
// The month still running stands beside the end of the same month a year
// before, so it gets a second sentence that names those days.
func yearMonthText(year *reporewrite.ActivityYear, month time.Month, landmarks []milestone) string {
	var parts []string
	for from := 0; from < len(year.Commits); from++ {
		start := year.Start.AddDate(0, 0, from)
		if start.Month() != month {
			continue
		}
		commits, to := 0, from
		for ; to < len(year.Commits) && year.Start.AddDate(0, 0, to).Month() == month; to++ {
			commits += year.Commits[to]
		}
		parts = append(parts, yearMonthPart(start, year.Start.AddDate(0, 0, to-1), commits, landmarks))
		from = to
	}
	slices.Reverse(parts) // the latest first
	return strings.Join(parts, " ")
}

// yearMonthPart says what the days from start to end, inside one month, hold.
func yearMonthPart(start, end time.Time, commits int, landmarks []milestone) string {
	var out textbuf.Buffer
	out.Reset()
	running := end.AddDate(0, 0, 1).Day() != 1
	if start.Day() != 1 {
		out.Int(int64(start.Day()))
		if start.Day() != end.Day() {
			out.Str(` to `).Int(int64(end.Day()))
		}
		out.Str(` `)
	}
	out.Str(end.Format("January 2006")).Str(`: `).Str(groupThousands(commits)).Str(` commit`)
	if commits != 1 {
		out.Str(`s`)
	}
	if running {
		out.Str(` so far`)
	}
	out.Str(`.`)

	const isoDay = "2006-01-02"
	var landed []milestone
	for _, landmark := range landmarks {
		if landmark.Date >= start.Format(isoDay) && landmark.Date <= end.Format(isoDay) {
			landed = append(landed, landmark)
		}
	}
	slices.SortStableFunc(landed, func(a, b milestone) int { return strings.Compare(a.Date, b.Date) })
	for index, landmark := range landed {
		separator := `; `
		if index == 0 {
			separator = ` New: `
		}
		out.Str(separator).Str(landmark.Title)
	}
	if len(landed) > 0 {
		out.Str(`.`)
	}
	return out.String()
}
