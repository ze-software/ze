// Design: docs/contributing/gh-pages.md -- the homepage countdown to the first release.
// Related: roadmap.go -- the same roadmap snapshot, published as the release roadmap page.
package site

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/spec/roadmap"
)

// releaseComponentsFile declares the components shown on the homepage, their
// order, and which spec belongs to which. It is the one place a component is
// named; the counts come from the specs themselves.
const releaseComponentsFile = "release-components.json"

// releaseHistoryArtifact publishes, per day since the quarter began, the
// release specs open, closed and added, derived from the history at each build.
const releaseHistoryArtifact = "data/release-history.json"

const releasePlanPrefix = "plan/release/"

type releaseComponent struct {
	ID    string   `json:"id"`
	Short string   `json:"short"`
	Title string   `json:"title"`
	Note  string   `json:"note,omitempty"`
	Specs []string `json:"specs"`
}

type releaseComponents struct {
	// Quarter is the day the countdown's history begins, YYYY-MM-DD.
	Quarter string             `json:"quarter"`
	Release []releaseComponent `json:"release"`
	After   []releaseComponent `json:"after"`
}

type releaseHistoryDay struct {
	Date   string `json:"date"`
	Open   int    `json:"open"`
	Closed int    `json:"closed"`
	Added  int    `json:"added"`
}

type releaseClosed struct {
	Date      string `json:"date"`
	Name      string `json:"name"`
	Component string `json:"component"`
}

type releaseHistory struct {
	Quarter string              `json:"quarter"`
	Days    []releaseHistoryDay `json:"days"`
	Closed  []releaseClosed     `json:"closed"`
	// Start counts the release specs open when the quarter began, Added the
	// specs written or moved into the release since, MovedOut the specs moved
	// out of it.
	Start    int `json:"start"`
	Added    int `json:"added"`
	MovedOut int `json:"moved_out"`
	// Components holds, per component, the specs closed since the quarter
	// began, counted up to each recorded day.
	Components map[string][]int `json:"components"`
}

// releaseStageNames names each stage once. The section is a countdown: a
// closed spec leaves the plan tree, so its square leaves the tile and the
// counts only go down.
var releaseStageNames = [...]string{"ready", "designed", "outlined", "blocked"}

const (
	stageReady = iota
	stageDesigned
	stageOutlined
	stageBlocked
)

// releaseStages counts the specs of one component by stage.
type releaseStages [len(releaseStageNames)]int

func (s releaseStages) total() int {
	sum := 0
	for _, count := range s {
		sum += count
	}
	return sum
}

// releaseStageOf places every Status a spec may declare (specstatus.Vocabulary)
// on a stage, and refuses any other. A spec marked done stays in the plan tree
// until its closing commit deletes it, and the history counts it open until
// then, so it is counted with the specs being worked.
func releaseStageOf(status string) (int, error) {
	switch status {
	case "ready", "in-progress", "verification", "done":
		return stageReady, nil
	case "design":
		return stageDesigned, nil
	case "skeleton":
		return stageOutlined, nil
	case "blocked", "deferred":
		return stageBlocked, nil
	}
	return 0, fmt.Errorf("spec status %q has no stage on the homepage road to the first release", status)
}

// releaseSpec is one open spec of a component. rank orders the specs from the
// most important to the least.
type releaseSpec struct {
	title    string
	priority string
	stage    int
	rank     int
}

// releaseDependsName finds the specs a Depends cell names, in any of the forms
// the cells use (a bare stem, a file name or a path).
var releaseDependsName = regexp.MustCompile(`spec-([a-z0-9][a-z0-9-]*[a-z0-9])`)

// releaseRanks answers, for every open release spec, its place in the order
// of work: the roadmap's own order (priority, then bucket, then status), with a
// spec placed after every open spec it depends on.
func releaseRanks(items []roadmap.Item) map[string]int {
	index := map[string]int{}
	for position := range items {
		if strings.HasPrefix(items[position].Path, releasePlanPrefix) {
			index[items[position].Name] = position
		}
	}
	ranks := make(map[string]int, len(index))
	visiting := map[string]bool{}
	var rank func(name string) int
	rank = func(name string) int {
		if known, ok := ranks[name]; ok {
			return known
		}
		// Positions are spaced so a spec placed right after a dependency never
		// ties with the spec the roadmap puts next.
		position := index[name] * len(items)
		if visiting[name] {
			return position // a dependency cycle: keep the roadmap's own place
		}
		visiting[name] = true
		result := position
		for _, match := range releaseDependsName.FindAllStringSubmatch(items[index[name]].Depends, -1) {
			if dependency := match[1]; dependency != name {
				if _, open := index[dependency]; open {
					result = max(result, rank(dependency)+1)
				}
			}
		}
		delete(visiting, name)
		ranks[name] = result
		return result
	}
	for name := range index {
		rank(name)
	}
	return ranks
}

type releaseRow struct {
	component *releaseComponent
	open      []releaseSpec
	closed    []string // specs of the component the quarter's history saw close
	delayed   int      // specs the component listed that moved after the first release
	stages    releaseStages
}

func (r *releaseRow) add(spec releaseSpec) {
	r.open = append(r.open, spec)
	r.stages[spec.stage]++
}

// homeReleaseProgress renders the homepage countdown to the first release.
func homeReleaseProgress(paths Paths) (string, error) {
	var components releaseComponents
	if err := readSourceJSON(paths.Source, releaseComponentsFile, &components); err != nil {
		return "", err
	}
	if len(components.Release) == 0 {
		return "", fmt.Errorf("data/%s lists no release component, so the homepage countdown would be empty", releaseComponentsFile)
	}
	history, err := collectReleaseHistory(paths.Repository, components.Quarter, &components)
	if err != nil {
		return "", fmt.Errorf("homepage countdown history: %w", err)
	}
	encoded, err := json.MarshalIndent(history, "", " ")
	if err != nil {
		return "", fmt.Errorf("encode the countdown history: %w", err)
	}
	if err := writeNamedArtifact(paths.Output, releaseHistoryArtifact, string(encoded)+"\n"); err != nil {
		return "", err
	}
	snapshot, err := roadmap.Collect(context.Background(), paths.Repository, "HEAD")
	if err != nil {
		return "", fmt.Errorf("homepage countdown to the first release: %w", err)
	}
	items := make(map[string]*roadmap.Item, len(snapshot.Items))
	for index := range snapshot.Items {
		items[snapshot.Items[index].Name] = &snapshot.Items[index]
	}
	ranks := releaseRanks(snapshot.Items)
	listed := map[string]bool{}
	rows := make([]releaseRow, 0, len(components.Release)+1)
	for index := range components.Release {
		row := releaseRow{component: &components.Release[index]}
		for _, name := range row.component.Specs {
			listed[name] = true
			item, open := items[name]
			if !open {
				// Gone from the plan tree. It counts as closed only when the
				// quarter's history saw it close, below: a misspelled name or a
				// spec closed before the quarter began closed nothing this quarter.
				continue
			}
			if !strings.HasPrefix(item.Path, releasePlanPrefix) {
				row.delayed++ // moved after the first release: neither done nor left
				continue
			}
			stage, err := releaseStageOf(item.Status)
			if err != nil {
				return "", fmt.Errorf("%s: %w", item.Path, err)
			}
			row.add(releaseSpec{title: item.Title, priority: item.Priority, stage: stage, rank: ranks[item.Name]})
		}
		rows = append(rows, row)
	}
	unassigned := releaseRow{component: &releaseComponent{Short: "Not yet assigned", Title: "Not yet assigned to a component"}}
	afterCounts := make([]int, len(components.After))
	afterOwner := map[string]int{}
	for index, component := range components.After {
		for _, name := range component.Specs {
			afterOwner[name] = index
		}
	}
	for index := range snapshot.Items {
		item := &snapshot.Items[index]
		if at, ok := afterOwner[item.Name]; ok {
			afterCounts[at]++
			continue
		}
		if listed[item.Name] {
			continue // its component's row counted it
		}
		if !strings.HasPrefix(item.Path, releasePlanPrefix) {
			continue // not a spec of the first release
		}
		stage, err := releaseStageOf(item.Status)
		if err != nil {
			return "", fmt.Errorf("%s: %w", item.Path, err)
		}
		unassigned.add(releaseSpec{title: item.Title, priority: item.Priority, stage: stage, rank: ranks[item.Name]})
	}
	if unassigned.stages.total() > 0 {
		rows = append(rows, unassigned)
	}
	for index := range rows {
		open := rows[index].open
		sort.SliceStable(open, func(a, b int) bool { return open[a].rank < open[b].rank })
		// A spec closed, written again and closed again is one spec closed.
		seen := map[string]bool{}
		for _, closed := range history.Closed {
			if closed.Component == rows[index].component.ID && !seen[closed.Name] {
				seen[closed.Name] = true
				rows[index].closed = append(rows[index].closed, closed.Name)
			}
		}
	}
	return renderReleaseProgress(&components, &history, rows, afterCounts)
}

func renderReleaseProgress(components *releaseComponents, history *releaseHistory, rows []releaseRow, afterCounts []int) (string, error) {
	if len(history.Days) < 2 {
		return "", fmt.Errorf("the history since %s holds %d days, and the trend needs two", history.Quarter, len(history.Days))
	}
	var all releaseStages
	for index := range rows {
		for stage, count := range rows[index].stages {
			all[stage] += count
		}
	}
	last := history.Days[len(history.Days)-1]
	var b textbuf.Buffer
	b.Str("<section id=\"release-progress\" class=\"home-section-panel home-section-panel-release\" aria-labelledby=\"release-title\">\n")
	b.Str("                <h2 id=\"release-title\" class=\"release-title reveal\">Road to the first release.</h2>\n")
	b.Str("                <div class=\"release-card reveal\">\n")
	b.Str("                    <div class=\"release-card-top\">\n")
	b.Str("                        <div class=\"release-hero\">\n")
	b.Str("                            <p class=\"release-eyebrow\">Specs to the first release · counting down</p>\n")
	b.Str("                            <p class=\"release-big\">").Int(int64(all.total())).Str("</p>\n")
	if len(history.Closed) > 0 {
		latest := history.Closed[0]
		b.Str("                            <p class=\"release-last\">Last closed on ").Str(html.EscapeString(releaseDay(latest.Date))).
			Str(": <button type=\"button\" class=\"release-last-open\" popovertarget=\"release-closed-log\"><strong>").Str(html.EscapeString(latest.Name)).
			Str("</strong><span>See all ").Int(int64(len(history.Closed))).Str(" closed since ").Str(html.EscapeString(releaseDay(history.Quarter))).Str(" →</span></button></p>\n")
	}
	b.Str("                        </div>\n")
	b.Str("                        <dl class=\"release-stats\">\n")
	quarter := releaseDay(history.Quarter)
	releaseStat(&b, strconv.Itoa(history.Start), "open on "+quarter)
	releaseStat(&b, "+"+strconv.Itoa(history.Added), "added since")
	releaseStat(&b, "−"+strconv.Itoa(last.Closed), "closed since")
	releaseStat(&b, "−"+strconv.Itoa(history.MovedOut), "moved after the release")
	b.Str("                        </dl>\n")
	b.Str("                    </div>\n")
	renderReleaseCells(&b, rows, history)
	renderReleaseTrend(&b, history)
	b.Str("                </div>\n")
	renderReleaseLog(&b, history, components)
	b.Str("                <p class=\"release-more\"><a href=\"project/roadmap/\">Every spec left, by priority, is on the release roadmap →</a></p>\n")
	for index := range components.After {
		component := &components.After[index]
		b.Str("                <a class=\"release-after reveal\" href=\"project/roadmap/\"><span class=\"release-after-tag\">After the first release · not counted</span>")
		b.Str("<strong>").Str(html.EscapeString(component.Short)).Str("</strong><span>").Str(html.EscapeString(component.Note)).Str("</span>")
		b.Str("<span class=\"release-after-count\">").Int(int64(afterCounts[index])).Str(" specs</span></a>\n")
	}
	b.Str("            </section>\n")
	return b.String(), nil
}

func releaseStat(b *textbuf.Buffer, value, label string) {
	b.Str("                            <div><dd>").Str(html.EscapeString(value)).Str("</dd><dt>").Str(html.EscapeString(label)).Str("</dt></div>\n")
}

// renderReleaseTrend draws, day by day since the quarter began, the share of
// the quarter's work still open: the specs open that day over those plus the
// specs closed since the quarter began. Specs keep being added, so the count
// left stays nearly flat; this share falls as work completes, whatever is added.
func renderReleaseTrend(b *textbuf.Buffer, history *releaseHistory) {
	days := history.Days
	share := func(day releaseHistoryDay) float64 {
		if day.Open+day.Closed == 0 {
			return 0
		}
		return 100 * float64(day.Open) / float64(day.Open+day.Closed)
	}
	x := func(index int) float64 { return 1000 * float64(index) / float64(len(days)-1) }
	y := func(percent float64) float64 { return 96 - 88*percent/100 }
	quarter := html.EscapeString(releaseDay(history.Quarter))
	last := days[len(days)-1]
	b.Str("                    <div class=\"release-trend\">\n")
	b.Str("                        <p><strong>").Int(int64(share(last) + 0.5)).Str("%</strong> of the work still open, down from 100% on ").Str(quarter).
		Str(" (").Int(int64(last.Open)).Str(" open, ").Int(int64(last.Closed)).Str(" closed, ").Int(int64(last.Added)).Str(" added since)</p>\n")
	b.Str("                        <svg viewBox=\"0 0 1000 100\" preserveAspectRatio=\"none\" role=\"img\" aria-label=\"Share of the work still open each day since ").Str(quarter).Str("\">\n")
	b.Str("                            <defs><linearGradient id=\"release-trend-gradient\" x1=\"0\" x2=\"1\" y1=\"0\" y2=\"0\"><stop offset=\"0\" class=\"release-stop-far\"></stop><stop offset=\"0.35\" class=\"release-stop-pink\"></stop><stop offset=\"0.65\" class=\"release-stop-violet\"></stop><stop offset=\"0.85\" class=\"release-stop-blue\"></stop><stop offset=\"1\" class=\"release-stop-near\"></stop></linearGradient></defs>\n")
	for _, grid := range []float64{100, 50} {
		b.Str("                            <line class=\"release-trend-grid\" x1=\"0\" x2=\"1000\" y1=\"").Float(y(grid), 1).Str("\" y2=\"").Float(y(grid), 1).Str("\"></line>\n")
	}
	b.Str("                            <path class=\"release-trend-area\" d=\"M0,100")
	for index, day := range days {
		b.Str(" L").Float(x(index), 1).Str(",").Float(y(share(day)), 1)
	}
	b.Str(" L1000,100 Z\"></path>\n")
	b.Str("                            <path class=\"release-trend-line\" d=\"M").Float(x(0), 1).Str(",").Float(y(share(days[0])), 1)
	for index, day := range days {
		b.Str(" L").Float(x(index), 1).Str(",").Float(y(share(day)), 1)
	}
	b.Str("\"></path>\n")
	width := 1000 / float64(len(days)-1)
	for index, day := range days {
		b.Str("                            <rect class=\"release-trend-hit\" x=\"").Float(x(index)-width/2, 1).Str("\" y=\"0\" width=\"").Float(width, 1).
			Str("\" height=\"100\"><title>").Str(html.EscapeString(releaseDay(day.Date))).Str(": ").Int(int64(share(day) + 0.5)).Str("% still open (").
			Int(int64(day.Open)).Str(" open, ").Int(int64(day.Closed)).Str(" closed)</title></rect>\n")
	}
	b.Str("                        </svg>\n")
	b.Str("                        <div class=\"release-trend-axis\"><span>").Str(quarter).Str("</span><span>").Str(html.EscapeString(releaseDay(last.Date))).Str("</span></div>\n")
	b.Str("                    </div>\n")
}

// renderReleaseLog writes the list of specs closed since the quarter began,
// newest first and grouped by day, as a popover the "Last closed" button
// opens: it takes no room on the page until a reader asks for it, and the
// browser closes it on Escape or a click outside.
func renderReleaseLog(b *textbuf.Buffer, history *releaseHistory, components *releaseComponents) {
	if len(history.Closed) == 0 {
		return
	}
	short := map[string]string{}
	for index := range components.Release {
		short[components.Release[index].ID] = components.Release[index].Short
	}
	b.Str("                <div id=\"release-closed-log\" class=\"release-log\" popover>\n")
	b.Str("                    <div class=\"release-log-head\"><h3>").Int(int64(len(history.Closed))).Str(" specs closed since ").Str(html.EscapeString(releaseDay(history.Quarter))).Str("</h3>")
	b.Str("<button type=\"button\" popovertarget=\"release-closed-log\" popovertargetaction=\"hide\" aria-label=\"Close\">×</button></div>\n")
	b.Str("                    <div class=\"release-log-body\">\n")
	for start := 0; start < len(history.Closed); {
		day := history.Closed[start].Date
		end := start
		for end < len(history.Closed) && history.Closed[end].Date == day {
			end++
		}
		b.Str("                        <h4>").Str(html.EscapeString(releaseDay(day))).Str(" <span>").Int(int64(end - start)).Str(" closed</span></h4><ul>")
		for _, closed := range history.Closed[start:end] {
			component := short[closed.Component]
			if component == "" {
				component = "Not yet assigned"
			}
			b.Str("<li><span class=\"release-log-component\">").Str(html.EscapeString(component)).Str("</span>").Str(html.EscapeString(closed.Name)).Str("</li>")
		}
		b.Str("</ul>\n")
		start = end
	}
	b.Str("                    </div>\n")
	b.Str("                </div>\n")
}

// renderReleaseCells shows each component as one cell: the share of its work
// closed since the quarter began, as a percentage and as a curve over the
// quarter. The work is what closed since then plus what is left today. Each
// cell is colored by its share closed, from far (orange) to near (green), and
// the cells run from the fewest specs left to the most.
func renderReleaseCells(b *textbuf.Buffer, rows []releaseRow, history *releaseHistory) {
	quarter := html.EscapeString(releaseDay(history.Quarter))
	b.Str("                    <p class=\"release-cells-label\">Work closed since ").Str(quarter).Str(", by component</p>\n")
	b.Str("                    <ol class=\"release-cells\">\n")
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
	for _, row := range order {
		closed, left := len(row.closed), len(row.open)
		work := closed + left
		percent := 100
		if work > 0 {
			percent = 100 * closed / work
		}
		b.Str("                        <li class=\"release-cell\" style=\"--c: ").Str(releaseCompletionColor(percent)).Str("\" title=\"").
			Str(html.EscapeString(row.component.Title)).Str(": ").Int(int64(closed)).Str(" closed since ").Str(quarter).Str(", ").Int(int64(left)).Str(" left\">")
		b.Str("<span class=\"release-cell-name\">").Str(html.EscapeString(row.component.Short)).Str("</span>")
		// A component at zero only because its specs moved after the release is
		// not done: its cell says post-release rather than 100%.
		if left == 0 && closed == 0 && row.delayed > 0 {
			b.Str("<span class=\"release-cell-pct release-cell-post\">Post-release</span>")
		} else {
			b.Str("<span class=\"release-cell-pct\">").Int(int64(percent)).Str("<small>%</small></span>")
		}
		if series := history.Components[row.component.ID]; len(series) > 1 && work > 0 {
			releaseSparkline(b, series, work)
		}
		b.Str("<span class=\"release-cell-left\">").Int(int64(left)).Str(" left · ").Int(int64(closed)).Str(" closed</span>")
		if row.delayed > 0 {
			b.Str("<span class=\"release-cell-delayed\">").Int(int64(row.delayed)).Str(" post-release</span>")
		}
		b.Str("</li>\n")
	}
	b.Str("                    </ol>\n")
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

// releaseSparkline draws a component's closed share, day by day.
func releaseSparkline(b *textbuf.Buffer, series []int, work int) {
	x := func(index int) float64 { return 100 * float64(index) / float64(len(series)-1) }
	y := func(value int) float64 { return 30 - 28*float64(value)/float64(work) }
	b.Str("<svg class=\"release-cell-spark\" viewBox=\"0 0 100 30\" preserveAspectRatio=\"none\" aria-hidden=\"true\"><path class=\"release-cell-area\" d=\"M0,30")
	for index, value := range series {
		b.Str(" L").Float(x(index), 1).Str(",").Float(y(value), 1)
	}
	b.Str(" L100,30 Z\"></path><path class=\"release-cell-line\" d=\"M0,").Float(y(series[0]), 1)
	for index, value := range series {
		b.Str(" L").Float(x(index), 1).Str(",").Float(y(value), 1)
	}
	b.Str("\"></path></svg>")
}

// releaseDay writes a recorded YYYY-MM-DD day as "1 October".
func releaseDay(raw string) string {
	parsed, err := time.Parse("2006-01-02", raw)
	if err != nil {
		return raw
	}
	return parsed.Format("2 January")
}
