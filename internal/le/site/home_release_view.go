// Design: docs/contributing/gh-pages.md -- the homepage countdown to the first release.
// Related: home_release.go -- the rows and the history this turns into a view
// Related: historyview.go -- the markers the section carries and their fill
//
// Every value the countdown shows is computed here, once, into the view
// section of data/release-history.json: each figure as the text the page
// prints, each curve as its path. The section's markup carries a history
// marker for each one and no value of its own. The build fills the markers from
// the file it has just published, and site.js fills them again from the file
// at load, so the page never holds a second copy of a figure.

package site

import (
	"encoding/json"
	"fmt"
	"html"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	specpath "github.com/ze-software/ze/internal/le/spec/path"
)

// The subjects of the countdown's view, which its markers name.
const (
	releaseSubjectCountdown = "countdown"
	releaseSubjectCells     = "cells"
	releaseSubjectTrend     = "trend"
	releaseSubjectDays      = "days"
	releaseSubjectLog       = "log"
	releaseSubjectLogSpecs  = "specs"
	releaseSubjectAfter     = "after"
)

// releaseComponentsPath is the catalog's path under website/, which a
// refusal names.
const releaseComponentsPath = "data/" + releaseComponentsFile

// releasePostRelease is what a cell reads in place of a percentage when its
// component is at zero only because its specs moved after the first release.
const releasePostRelease = "Post-release"

// releaseView is the view section of data/release-history.json. Every value is
// a string, the text the page prints.
type releaseView struct {
	Countdown releaseViewCountdown `json:"countdown"`
	// Cells holds one cell per component, in page order.
	Cells []releaseViewCell `json:"cells"`
	Trend *releaseViewTrend `json:"trend,omitempty"`
	// Days holds one entry per day the trend draws, oldest first.
	Days []releaseViewDay `json:"days,omitempty"`
	// Log holds the days a spec closed on, newest first.
	Log []releaseViewLogDay `json:"log"`
	// After holds one entry per component shown after the first release, in the
	// order the components file declares them.
	After []releaseViewAfter `json:"after"`
}

// releaseViewCountdown is the headline and the flow tiles. The last-closed
// values are empty while nothing has closed since the quarter began.
type releaseViewCountdown struct {
	Left           string `json:"left"`
	QuarterDay     string `json:"quarter-day"`
	Start          string `json:"start"`
	Added          string `json:"added"`
	Closed         string `json:"closed"`
	MovedOut       string `json:"moved-out"`
	ClosedCount    string `json:"closed-count"`
	LastClosedDay  string `json:"last-closed-day"`
	LastClosedName string `json:"last-closed-name"`
}

// releaseViewCell is one component's cell. A cell reads either Percent with
// Unit, or Post; the other values are then empty. Delayed is empty when no
// spec filed after the release names the component, and Area and Line are empty
// when the component has no curve to draw.
type releaseViewCell struct {
	Name         string `json:"name"`
	Title        string `json:"title"`
	Heading      string `json:"heading"`
	Summary      string `json:"summary"`
	Capabilities string `json:"capabilities"`
	Limitations  string `json:"limitations"`
	Features     string `json:"features"`
	Remaining    string `json:"remaining"`
	Style        string `json:"style"`
	Percent      string `json:"percent"`
	Unit         string `json:"unit"`
	Post         string `json:"post"`
	Left         string `json:"left"`
	Closed       string `json:"closed"`
	Delayed      string `json:"delayed"`
	Area         string `json:"area"`
	Line         string `json:"line"`
}

// releaseViewTrend is the share of the quarter's work still open: the sentence's
// figures and the curve's two paths.
type releaseViewTrend struct {
	Percent      string `json:"percent"`
	StartPercent string `json:"start-percent"`
	Open         string `json:"open"`
	Closed       string `json:"closed"`
	Added        string `json:"added"`
	Label        string `json:"label"`
	LastDay      string `json:"last-day"`
	Area         string `json:"area"`
	Line         string `json:"line"`
}

// releaseViewDay is what a reader pointing at one day of the trend reads.
type releaseViewDay struct {
	Title string `json:"title"`
}

// releaseViewLogDay is one day of the closed-spec list.
type releaseViewLogDay struct {
	Day   string               `json:"day"`
	Count string               `json:"count"`
	Specs []releaseViewLogSpec `json:"specs"`
}

// releaseViewLogSpec is one closed spec and the component it counted for.
type releaseViewLogSpec struct {
	Component string `json:"component"`
	Name      string `json:"name"`
}

// releaseViewAfter is the count of one component shown after the release.
type releaseViewAfter struct {
	Count string `json:"count"`
}

// publishReleaseProgress computes the countdown's view, publishes it with the
// history as data/release-history.json, and answers the section filled from
// the file it has just written.
func publishReleaseProgress(output string, components *releaseComponents, history *releaseHistory, rows []releaseRow, afterCounts []int) (string, error) {
	view, err := releaseViewOf(components, history, rows, afterCounts)
	if err != nil {
		return "", err
	}
	history.View = &view
	encoded, err := json.MarshalIndent(history, "", " ")
	if err != nil {
		return "", fmt.Errorf("encode the countdown history: %w", err)
	}
	if err := writeNamedArtifact(output, releaseHistoryArtifact, string(encoded)+"\n"); err != nil {
		return "", err
	}
	published, err := readHistoryView(output, releaseHistoryArtifact)
	if err != nil {
		return "", err
	}
	return published.fillHTML(releaseMarkup(&view, components))
}

// releaseViewOf computes every value the countdown shows.
func releaseViewOf(components *releaseComponents, history *releaseHistory, rows []releaseRow, afterCounts []int) (releaseView, error) {
	if len(history.Days) == 0 {
		return releaseView{}, fmt.Errorf("the release history since %s has no days to count", history.Quarter)
	}
	left := 0
	for index := range rows {
		left += rows[index].stages.total()
	}
	last := history.Days[len(history.Days)-1]
	quarter := releaseDay(history.Quarter)
	log, err := releaseViewLog(history, components)
	if err != nil {
		return releaseView{}, err
	}
	view := releaseView{
		Countdown: releaseViewCountdown{
			Left: strconv.Itoa(left), QuarterDay: quarter, Start: strconv.Itoa(history.Start), Added: strconv.Itoa(history.Added),
			Closed: strconv.Itoa(last.Closed), MovedOut: strconv.Itoa(history.MovedOut), ClosedCount: strconv.Itoa(len(history.Closed)),
		},
		Cells: releaseViewCells(rows, history),
		Log:   log,
		After: make([]releaseViewAfter, 0, len(afterCounts)),
	}
	if len(history.Closed) > 0 {
		view.Countdown.LastClosedDay = releaseDay(history.Closed[0].Date)
		view.Countdown.LastClosedName = history.Closed[0].Name
	}
	for _, count := range afterCounts {
		// The count carries its unit, so one spec reads "1 spec", never "1 specs".
		unit := " specs"
		if count == 1 {
			unit = " spec"
		}
		view.After = append(view.After, releaseViewAfter{Count: strconv.Itoa(count) + unit})
	}
	return view, nil
}

// addTrend prepares the optional quarter-wide graph and its daily hover text.
// The homepage leaves it disabled and publishes only the countdown and component curves.
func (view *releaseView) addTrend(history *releaseHistory) error {
	if len(history.Days) < 2 {
		return fmt.Errorf("the history since %s holds %d days, and the trend needs two", history.Quarter, len(history.Days))
	}
	trend := releaseViewTrendOf(history)
	view.Trend = &trend
	view.Days = make([]releaseViewDay, 0, len(history.Days))
	var title textbuf.Buffer
	for _, day := range history.Days {
		title.Reset().Str(releaseDay(day.Date)).Str(": ").Int(int64(releaseOpenShare(day) + 0.5)).Str("% still open (").
			Int(int64(day.Open)).Str(" open, ").Int(int64(day.Closed)).Str(" closed)")
		view.Days = append(view.Days, releaseViewDay{Title: title.String()})
	}
	return nil
}

// releaseOpenShare answers the share of the quarter's work still open on one
// day, as a percentage: the specs open that day over those plus the specs
// closed since the quarter began.
func releaseOpenShare(day releaseHistoryDay) float64 {
	if day.Open+day.Closed == 0 {
		return 0
	}
	return 100 * float64(day.Open) / float64(day.Open+day.Closed)
}

// releaseViewTrendOf draws, day by day since the quarter began, the share of
// the quarter's work still open among the open and closed specs.
func releaseViewTrendOf(history *releaseHistory) releaseViewTrend {
	days := history.Days
	x := func(index int) float64 { return 1000 * float64(index) / float64(len(days)-1) }
	y := func(percent float64) float64 { return 96 - 88*percent/100 }
	last := days[len(days)-1]
	var area, line textbuf.Buffer
	area.Str("M0,100")
	line.Str("M").Float(x(0), 1).Str(",").Float(y(releaseOpenShare(days[0])), 1)
	for index, day := range days {
		area.Str(" L").Float(x(index), 1).Str(",").Float(y(releaseOpenShare(day)), 1)
		line.Str(" L").Float(x(index), 1).Str(",").Float(y(releaseOpenShare(day)), 1)
	}
	area.Str(" L1000,100 Z")
	return releaseViewTrend{
		Percent: strconv.Itoa(int(releaseOpenShare(last) + 0.5)), StartPercent: "100",
		Open: strconv.Itoa(last.Open), Closed: strconv.Itoa(last.Closed), Added: strconv.Itoa(last.Added),
		Label:   "Share of the work still open each day since " + releaseDay(history.Quarter),
		LastDay: releaseDay(last.Date), Area: area.String(), Line: line.String(),
	}
}

// releaseViewCells shows each component as one cell: the share of its work
// closed since the quarter began, as a percentage and as a curve over the
// quarter. The work is what closed since then plus what is left today. Each
// cell is colored by its share closed, from far (orange) to near (green), and
// the cells run from the fewest specs left to the most.
func releaseViewCells(rows []releaseRow, history *releaseHistory) []releaseViewCell {
	quarter := releaseDay(history.Quarter)
	// Closest to done first: fewest specs left, then the larger share closed.
	order := make([]*releaseRow, 0, len(rows))
	for index := range rows {
		order = append(order, &rows[index])
	}
	sort.SliceStable(order, func(a, b int) bool {
		leftA, leftB := len(order[a].open), len(order[b].open)
		if leftA != leftB {
			return leftA < leftB
		}
		return len(order[a].closed) > len(order[b].closed)
	})
	cells := make([]releaseViewCell, 0, len(order))
	var text textbuf.Buffer
	for _, row := range order {
		closed, left := len(row.closed), len(row.open)
		work := closed + left
		percent := 100
		if work > 0 {
			percent = 100 * closed / work
		}
		cell := releaseViewCell{
			Name:         row.component.Short,
			Heading:      row.component.Title,
			Summary:      row.component.Summary,
			Capabilities: strings.Join(row.component.Capabilities, "\n"),
			Limitations:  row.component.Limitations,
			Features:     releaseFeatureLine(row.features),
			Remaining:    releaseRemainingLine(row),
			Style:        "--c: " + releaseCompletionColor(percent),
			Left:         strconv.Itoa(left),
			Closed:       strconv.Itoa(closed),
		}
		text.Reset().Str(row.component.Title).Str(": ").Int(int64(closed)).Str(" closed since ").Str(quarter).Str(", ").Int(int64(left)).Str(" left")
		cell.Title = text.String()
		// A component at zero only because the quarter moved its specs after
		// the release is not done: its cell says post-release in place of 100%.
		if releaseOnlyDelayed(row) {
			cell.Post = releasePostRelease
		} else {
			cell.Percent, cell.Unit = strconv.Itoa(percent), "%"
		}
		if row.delayed > 0 {
			cell.Delayed = strconv.Itoa(row.delayed) + " post-release"
		}
		if series := history.Components[row.component.ID]; len(series) > 1 {
			if work > 0 {
				cell.Area, cell.Line = releaseSparkline(series, work)
			}
		}
		cells = append(cells, cell)
	}
	return cells
}

// releaseFeatureLine formats one component's indexed feature declarations and
// test coverage for its hover overlay, or "" when no feature declaration names
// the component.
func releaseFeatureLine(summary releaseFeatureSummary) string {
	if summary.total == 0 {
		return ""
	}
	var b textbuf.Buffer
	b.Int(int64(summary.total))
	if summary.total == 1 {
		b.Str(" feature (")
		if summary.partial > 0 {
			b.Str("partial scope)")
		} else {
			b.Str("full scope)")
		}
	} else {
		b.Str(" features (")
		switch {
		case summary.partial == 0:
			b.Str("all full scope)")
		case summary.complete == 0:
			b.Str("all partial scope)")
		default:
			b.Int(int64(summary.complete)).Str(" full scope, ").Int(int64(summary.partial)).Str(" partial)")
		}
	}
	if summary.tests > 0 {
		b.Str(" · ").Int(int64(summary.tests))
		if summary.tests == 1 {
			b.Str(" real-path test")
		} else {
			b.Str(" real-path tests")
		}
	}
	if summary.interop > 0 {
		b.Str(" · ").Int(int64(summary.interop))
		if summary.interop == 1 {
			b.Str(" interop scenario")
		} else {
			b.Str(" interop scenarios")
		}
	}
	return b.String()
}

// releaseRemainingLine summarizes what kind of open release specs remain for
// one component (fixes, features, validation, delivery), never listing
// individual spec titles.
func releaseRemainingLine(row *releaseRow) string {
	if releaseOnlyDelayed(row) {
		return "Moved after the first release"
	}
	if len(row.open) == 0 {
		return "No open release specs"
	}
	counts := map[string]int{}
	for _, spec := range row.open {
		bucket := spec.bucket
		if bucket == "" {
			bucket = releaseSubjectLogSpecs
		}
		counts[bucket]++
	}
	order := []string{specpath.Fixes, specpath.ReleaseFeatures, specpath.Validation, specpath.Delivery}
	seen := map[string]bool{}
	var parts []string
	appendBucket := func(bucket string, n int) {
		if n == 0 {
			return
		}
		parts = append(parts, releaseBucketCount(bucket, n))
	}
	for _, bucket := range order {
		seen[bucket] = true
		appendBucket(bucket, counts[bucket])
	}
	var extras []string
	for bucket := range counts {
		if !seen[bucket] {
			extras = append(extras, bucket)
		}
	}
	slices.Sort(extras)
	for _, bucket := range extras {
		appendBucket(bucket, counts[bucket])
	}
	var b textbuf.Buffer
	for index, part := range parts {
		if index > 0 {
			b.Str(" · ")
		}
		b.Str(part)
	}
	return b.String()
}

func releaseBucketCount(bucket string, n int) string {
	var label string
	switch bucket {
	case specpath.Fixes:
		if n == 1 {
			label = "fix"
		} else {
			label = "fixes"
		}
	case specpath.ReleaseFeatures, specpath.Features:
		if n == 1 {
			label = "feature"
		} else {
			label = "features"
		}
	case specpath.Validation:
		label = "validation"
	case specpath.Delivery:
		label = "delivery"
	case "specs":
		if n == 1 {
			label = "spec"
		} else {
			label = "specs"
		}
	default:
		label = bucket
	}
	return strconv.Itoa(n) + " " + label
}

// releaseOnlyDelayed answers whether a component has nothing left and nothing
// closed because the quarter moved its release work after the release: at
// least one of its specs filed under plan/post-release/ left the release
// since the quarter began. A component whose release work closed before the
// quarter, with only later work filed after the release, is done and reads
// 100%.
func releaseOnlyDelayed(row *releaseRow) bool {
	if len(row.open) != 0 {
		return false
	}
	if len(row.closed) != 0 {
		return false
	}
	return row.movedOut > 0
}

// releaseCompletionColor places a share closed on the scale from far (orange)
// through pink, violet and blue to near completion (green).
func releaseCompletionColor(percent int) string {
	stops := []struct {
		at    int
		color string
	}{{0, "var(--release-far)"}, {35, "var(--release-pink)"}, {60, "var(--release-violet)"}, {80, "var(--release-blue)"}, {100, "var(--release-near)"}}
	for index := 1; index < len(stops); index++ {
		if percent <= stops[index].at {
			from, to := stops[index-1], stops[index]
			mix := 100 * (percent - from.at) / (to.at - from.at)
			return "color-mix(in oklab, " + to.color + " " + strconv.Itoa(mix) + "%, " + from.color + ")"
		}
	}
	return stops[len(stops)-1].color
}

// releaseSparkline answers the two paths of a component's closed share, day by
// day: the area under the curve and the curve.
func releaseSparkline(series []int, work int) (area, line string) {
	x := func(index int) float64 { return 100 * float64(index) / float64(len(series)-1) }
	y := func(value int) float64 { return 30 - 28*float64(value)/float64(work) }
	var areaPath, linePath textbuf.Buffer
	areaPath.Str("M0,30")
	linePath.Str("M0,").Float(y(series[0]), 1)
	for index, value := range series {
		areaPath.Str(" L").Float(x(index), 1).Str(",").Float(y(value), 1)
		linePath.Str(" L").Float(x(index), 1).Str(",").Float(y(value), 1)
	}
	areaPath.Str(" L100,30 Z")
	return areaPath.String(), linePath.String()
}

// releaseViewLog groups the specs closed since the quarter began by day,
// newest first, each with the short name of the component it counted for. A
// closed spec counted for a component the catalog does not declare is
// refused: the history resolves every closure to a declared component, so
// such a spec is a defect, and a list naming it under no component would hide
// it.
func releaseViewLog(history *releaseHistory, components *releaseComponents) ([]releaseViewLogDay, error) {
	short := map[string]string{}
	for index := range components.Release {
		short[components.Release[index].ID] = components.Release[index].Short
	}
	log := []releaseViewLogDay{}
	for start := 0; start < len(history.Closed); {
		day := history.Closed[start].Date
		end := start
		for end < len(history.Closed) {
			if history.Closed[end].Date != day {
				break
			}
			end++
		}
		entry := releaseViewLogDay{Day: releaseDay(day), Count: strconv.Itoa(end - start)}
		for _, closed := range history.Closed[start:end] {
			component, declared := short[closed.Component]
			if !declared {
				return nil, fmt.Errorf("the history closed the spec %s on %s for the component %q, which website/%s does not declare among its release components; "+
					"declare the component there, or give the spec a Subsystem row naming a declared one", closed.Name, closed.Date, closed.Component, releaseComponentsPath)
			}
			entry.Specs = append(entry.Specs, releaseViewLogSpec{Component: component, Name: closed.Name})
		}
		log = append(log, entry)
		start = end
	}
	return log, nil
}

// releaseDay writes a recorded YYYY-MM-DD day as "1 October".
func releaseDay(raw string) string {
	parsed, err := time.Parse("2006-01-02", raw)
	if err != nil {
		return raw
	}
	return parsed.Format("2 January")
}

// releaseRowSubject names row index of the list subject, or the row of its
// template when index is negative.
func releaseRowSubject(subject string, index int) string {
	if index < 0 {
		return subject + "." + historyRowPlaceholder
	}
	return subject + "." + strconv.Itoa(index)
}

// releaseMarkup writes the countdown section with a history marker for every
// value of view and none of the values: the fill writes them. The view decides
// only how many rows each list starts with, and whether the closed-spec list
// exists at all.
func releaseMarkup(view *releaseView, components *releaseComponents) string {
	figure := func(field string) string { return historyValueHTML(releaseSubjectCountdown, field) }
	var b textbuf.Buffer
	b.Str("<section id=\"release-progress\" class=\"home-section-panel home-section-panel-release\" aria-labelledby=\"release-title\"").
		Str(historyFileHTML(releaseHistoryArtifact)).Str(">\n")
	b.Str("                <h2 id=\"release-title\" class=\"release-title reveal\">Road to the first release.</h2>\n")
	b.Str("                <div class=\"release-card reveal\">\n")
	b.Str("                    <div class=\"release-card-top\">\n")
	b.Str("                        <div class=\"release-hero\">\n")
	b.Str("                            <p class=\"release-eyebrow\">Specs to the first release · counting down</p>\n")
	b.Str("                            <p class=\"release-big\">").Str(figure("left")).Str("</p>\n")
	if len(view.Log) > 0 {
		b.Str("                            <p class=\"release-last\">Last closed on ").Str(figure("last-closed-day")).
			Str(": <button type=\"button\" class=\"release-last-open\" popovertarget=\"release-closed-log\"><strong>").Str(figure("last-closed-name")).
			Str("</strong><span>See all ").Str(figure("closed-count")).Str(" closed since ").Str(figure("quarter-day")).Str(" →</span></button></p>\n")
	}
	b.Str("                        </div>\n")
	b.Str("                        <dl class=\"release-stats\">\n")
	b.Str("                            <div><dd>").Str(figure("start")).Str("</dd><dt>open on ").Str(figure("quarter-day")).Str("</dt></div>\n")
	b.Str("                            <div><dd>+").Str(figure("added")).Str("</dd><dt>added since</dt></div>\n")
	b.Str("                            <div><dd>−").Str(figure("closed")).Str("</dd><dt>closed since</dt></div>\n")
	b.Str("                            <div><dd>−").Str(figure("moved-out")).Str("</dd><dt>moved after the release</dt></div>\n")
	b.Str("                        </dl>\n")
	b.Str("                    </div>\n")
	b.Str("                    <p class=\"release-cells-label\">Work closed since ").Str(figure("quarter-day")).Str(", by component <span class=\"release-cells-hint\">· Hover or select a component for what works today</span></p>\n")
	b.Str("                    <ol class=\"release-cells\"").Str(historyListHTML(releaseSubjectCells)).Str(">")
	b.Str(historyTemplateOpen)
	releaseCellMarkup(&b, -1)
	b.Str(historyTemplateClose).Str("\n")
	for index := range view.Cells {
		b.Str("                        ")
		releaseCellMarkup(&b, index)
		b.Str("\n")
	}
	b.Str("                    </ol>\n")
	if view.Trend != nil {
		releaseTrendMarkup(&b, view)
	}
	b.Str("                </div>\n")
	if len(view.Log) > 0 {
		releaseLogMarkup(&b, view)
	}
	b.Str("                <p class=\"release-more\"><a href=\"project/roadmap/\">Every spec left, by priority, is on the release roadmap →</a></p>\n")
	// The work after the first release is one compact row: its label once,
	// then one chip per component with its note, when it has one, and its count.
	if len(view.After) > 0 {
		b.Str("                <div class=\"release-after-row reveal\"><span class=\"release-after-tag\">Planned for after the first release</span>\n")
		for index := range view.After {
			component := &components.After[index]
			b.Str("                    <a class=\"release-after\" href=\"project/roadmap/\"><strong>").Str(html.EscapeString(component.Short)).Str("</strong>")
			if component.Note != "" {
				b.Str("<span>").Str(html.EscapeString(component.Note)).Str("</span>")
			}
			b.Str("<span class=\"release-after-count\">").Str(historyValueHTML(releaseRowSubject(releaseSubjectAfter, index), "count")).Str("</span></a>\n")
		}
		b.Str("                </div>\n")
	}
	b.Str("            </section>\n")
	return b.String()
}

// releaseTrendMarkup renders the optional quarter-wide graph.
func releaseTrendMarkup(b *textbuf.Buffer, view *releaseView) {
	figure := func(field string) string { return historyValueHTML(releaseSubjectCountdown, field) }
	trend := func(field string) string { return historyValueHTML(releaseSubjectTrend, field) }
	b.Str("                    <div class=\"release-trend\">\n")
	b.Str("                        <p><strong>").Str(trend("percent")).Str("%</strong> of the work still open, down from ").Str(trend("start-percent")).
		Str("% on ").Str(figure("quarter-day")).Str(" (").Str(trend("open")).Str(" open, ").Str(trend("closed")).Str(" closed, ").
		Str(trend("added")).Str(" added since)</p>\n")
	b.Str("                        <div class=\"release-trend-plot\">\n")
	b.Str("                        <svg viewBox=\"0 0 1000 100\" preserveAspectRatio=\"none\" role=\"img\"").
		Str(historyAttributeHTML("aria-label", releaseSubjectTrend, "label")).Str(">\n")
	b.Str("                            <defs><linearGradient id=\"release-trend-gradient\" x1=\"0\" x2=\"1\" y1=\"0\" y2=\"0\"><stop offset=\"0\" class=\"release-stop-far\"></stop><stop offset=\"0.35\" class=\"release-stop-pink\"></stop><stop offset=\"0.65\" class=\"release-stop-violet\"></stop><stop offset=\"0.85\" class=\"release-stop-blue\"></stop><stop offset=\"1\" class=\"release-stop-near\"></stop></linearGradient></defs>\n")
	// The grid marks 100% and 50% of the work, on the curve's own scale.
	b.Str("                            <line class=\"release-trend-grid\" x1=\"0\" x2=\"1000\" y1=\"8.0\" y2=\"8.0\"></line>\n")
	b.Str("                            <line class=\"release-trend-grid\" x1=\"0\" x2=\"1000\" y1=\"52.0\" y2=\"52.0\"></line>\n")
	b.Str("                            <path class=\"release-trend-area\"").Str(historyAttributeHTML("d", releaseSubjectTrend, "area")).Str("></path>\n")
	b.Str("                            <path class=\"release-trend-line\"").Str(historyAttributeHTML("d", releaseSubjectTrend, "line")).Str("></path>\n")
	b.Str("                        </svg>\n")
	// One strip per day lies over the curve, so pointing at a day reads its
	// figures. The first and the last day are half as wide: a day's strip is
	// centered on its point, and the curve starts and ends on one.
	b.Str("                        <div class=\"release-trend-hits\"").Str(historyListHTML(releaseSubjectDays)).Str(">").Str(historyTemplateOpen)
	releaseDayMarkup(b, -1)
	b.Str(historyTemplateClose)
	for index := range view.Days {
		releaseDayMarkup(b, index)
	}
	b.Str("</div>\n")
	b.Str("                        </div>\n")
	b.Str("                        <div class=\"release-trend-axis\"><span>").Str(figure("quarter-day")).Str("</span><span>").Str(trend("last-day")).Str("</span></div>\n")
	b.Str("                    </div>\n")
}

// releaseCellMarkup writes one component's cell, or the cells' template when
// index is negative.
func releaseCellMarkup(b *textbuf.Buffer, index int) {
	subject := releaseRowSubject(releaseSubjectCells, index)
	figure := func(field string) string { return historyValueHTML(subject, field) }
	b.Str("<li class=\"release-cell\" tabindex=\"0\"").
		Str(historyAttributeHTML("style", subject, "style")).
		Str(historyAttributeHTML("title", subject, "title")).
		Str(historyAttributeHTML("data-release-heading", subject, "heading")).
		Str(historyAttributeHTML("data-release-summary", subject, "summary")).
		Str(historyAttributeHTML("data-release-capabilities", subject, "capabilities")).
		Str(historyAttributeHTML("data-release-limitations", subject, "limitations")).
		Str(historyAttributeHTML("data-release-features", subject, "features")).
		Str(historyAttributeHTML("data-release-remaining", subject, "remaining")).Str(">")
	b.Str("<span class=\"release-cell-name\">").Str(figure("name")).Str("</span>")
	b.Str("<span class=\"release-cell-pct\">").Str(figure("percent")).Str("<small>").Str(figure("unit")).Str("</small>").Str(figure("post")).Str("</span>")
	b.Str("<svg class=\"release-cell-spark\" viewBox=\"0 0 100 30\" preserveAspectRatio=\"none\" aria-hidden=\"true\"><path class=\"release-cell-area\"").
		Str(historyAttributeHTML("d", subject, "area")).Str("></path><path class=\"release-cell-line\"").
		Str(historyAttributeHTML("d", subject, "line")).Str("></path></svg>")
	b.Str("<span class=\"release-cell-left\">").Str(figure("left")).Str(" left · ").Str(figure("closed")).Str(" closed</span>")
	b.Str("<span class=\"release-cell-delayed\">").Str(figure("delayed")).Str("</span>")
	b.Str("</li>")
}

// releaseDayMarkup writes the strip of one day of the trend, or the strips'
// template when index is negative.
func releaseDayMarkup(b *textbuf.Buffer, index int) {
	b.Str("<span").Str(historyAttributeHTML("title", releaseRowSubject(releaseSubjectDays, index), "title")).Str("></span>")
}

// releaseLogMarkup writes the list of specs closed since the quarter began,
// newest first and grouped by day, as a popover the "Last closed" button
// opens: it takes no room on the page until a reader asks for it, and the
// browser closes it on Escape or a click outside.
func releaseLogMarkup(b *textbuf.Buffer, view *releaseView) {
	b.Str("                <div id=\"release-closed-log\" class=\"release-log\" popover>\n")
	b.Str("                    <div class=\"release-log-head\"><h3>").Str(historyValueHTML(releaseSubjectCountdown, "closed-count")).
		Str(" specs closed since ").Str(historyValueHTML(releaseSubjectCountdown, "quarter-day")).Str("</h3>")
	b.Str("<button type=\"button\" popovertarget=\"release-closed-log\" popovertargetaction=\"hide\" aria-label=\"Close\">×</button></div>\n")
	b.Str("                    <div class=\"release-log-body\"").Str(historyListHTML(releaseSubjectLog)).Str(">").Str(historyTemplateOpen)
	releaseLogDayMarkup(b, -1, 0)
	b.Str(historyTemplateClose).Str("\n")
	for index := range view.Log {
		b.Str("                        ")
		releaseLogDayMarkup(b, index, len(view.Log[index].Specs))
		b.Str("\n")
	}
	b.Str("                    </div>\n")
	b.Str("                </div>\n")
}

// releaseLogDayMarkup writes one day of the closed-spec list with specs rows,
// or the days' template when index is negative. A day carries the template of
// its own spec rows.
func releaseLogDayMarkup(b *textbuf.Buffer, index, specs int) {
	day := releaseRowSubject(releaseSubjectLog, index)
	list := day + "." + releaseSubjectLogSpecs
	b.Str("<h4>").Str(historyValueHTML(day, "day")).Str(" <span>").Str(historyValueHTML(day, "count")).Str(" closed</span></h4>")
	b.Str("<ul").Str(historyListHTML(list)).Str(">").Str(historyTemplateOpen)
	releaseLogSpecMarkup(b, list, -1)
	b.Str(historyTemplateClose)
	for spec := range specs {
		releaseLogSpecMarkup(b, list, spec)
	}
	b.Str("</ul>")
}

// releaseLogSpecMarkup writes one closed spec of a day, or the specs' template
// when index is negative.
func releaseLogSpecMarkup(b *textbuf.Buffer, list string, index int) {
	subject := releaseRowSubject(list, index)
	b.Str("<li><span class=\"release-log-component\">").Str(historyValueHTML(subject, "component")).Str("</span>").
		Str(historyValueHTML(subject, "name")).Str("</li>")
}
