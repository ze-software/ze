// Design: docs/contributing/gh-pages.md -- the homepage scenario card.
// Related: home_interop_history.go -- the per-day history the card's graphs draw
// Related: home_interop_areas.go -- the label, family and sentence of each area
// Related: historyview.go -- the markers the card carries and their fill
// Related: home_release_view.go -- the countdown, whose card this one is shaped like
//
// The section "Where the scenarios are defined" is one card, with no panel
// around another: homeTemplate writes its eyebrow, its heading and its lab
// link, and this file the rest. It shows the scenario
// inventory the way the countdown shows the release: a large total, three
// tiles, then one row per area, most scenarios first. Each row has a box
// holding the area's name and its count over a graph of that count on each day
// of the quarter, beside what the area's cases cover. A box takes the color of
// its area's family: a scenario count has no target, so nothing on the card
// uses the countdown's far-to-near completion scale. Below the tiles the card
// lists the test images the scenarios run against, says how they are reused
// and what the counts do not say, and links the peer checks.
//
// Each value has one home. The total, the suite count and each area's count
// are values of data/site-facts.json and keep their data-ze-stat markers. What
// the quarter's history adds (the graphs, the scenarios added) is computed
// here into the view section of data/interop-history.json
// and placed through data-ze-history markers.

package site

import (
	"fmt"
	"html"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	sitefacts "github.com/ze-software/ze/internal/le/site/facts"
)

// interopHistoryArtifact publishes the scenarios defined on each day since the
// quarter began, by area, and the view of them the homepage card shows.
const interopHistoryArtifact = "data/interop-history.json"

// The subjects of the scenario card's view, which its markers name.
const (
	interopSubjectCard  = "card"
	interopSubjectAreas = "areas"
)

// The site-facts keys the card reads its counts from.
const (
	interopFactScenarios = "interop.scenarios"
	interopFactSuites    = "interop.suite_count"
	interopFactImages    = "interop.target_display"
	interopFactProtocols = "interop.protocols."
)

// interopTestImages are the test images the card lists, the recorded set of
// the main shared suite that interop.target_display counts.
var interopTestImages = [...]string{
	"BIRD", "FRR", "GoBGP", "OpenBGPD", "freeRtr", "RustyBGP", "rustbgpd", "StayRTR",
	"keepalived", "dnsmasq", "Kea", "Knot DNS", "Unbound",
}

// interopView is the view section of data/interop-history.json. Every value
// is a string, the text the page prints.
type interopView struct {
	Card interopViewCard `json:"card"`
	// Areas holds one entry per area of the partition, keyed by its id.
	Areas map[string]interopViewArea `json:"areas"`
}

// interopViewCard is the tiles and the sentence that dates the graphs.
type interopViewCard struct {
	// AreaCount counts the areas holding at least one scenario.
	AreaCount string `json:"area-count"`
	// Added counts the scenarios present on the last day of the graphs and
	// absent the day before the quarter began.
	Added      string `json:"added"`
	QuarterDay string `json:"quarter-day"`
	// Span says which days the graphs cover, and says so when the committed
	// facts describe none of them.
	Span string `json:"span"`
}

// interopViewArea is the graph in one area's box: the two paths of its
// scenario count on each day, empty when no day is known. It carries no
// color: a scenario count has no target, so a box takes its family's color
// from the stylesheet and never a color of the countdown's completion scale.
type interopViewArea struct {
	Area string `json:"area"`
	Line string `json:"line"`
}

// interopRow is one area of the card with the count the committed facts state.
type interopRow struct {
	area  *interopArea
	count int
}

// homeInteropScenarios renders the homepage scenario card and publishes
// data/interop-history.json. The counts are the published snapshot's, and the
// history is derived from the committed tree of each day since the quarter the
// countdown measures from.
func homeInteropScenarios(paths Paths, snapshot siteFactSnapshot) (string, error) {
	areas, err := readInteropAreas(paths.Source)
	if err != nil {
		return "", err
	}
	components, err := readReleaseCatalog(paths.Source)
	if err != nil {
		return "", err
	}
	recorded, err := interopSnapshotCounts(snapshot)
	if err != nil {
		return "", err
	}
	history, err := collectInteropHistory(paths.Repository, components.Quarter, &recorded)
	if err != nil {
		return "", fmt.Errorf("homepage scenario history: %w", err)
	}
	rows := interopRows(&areas, &recorded)
	view := interopViewOf(&history, rows)
	history.View = &view
	encoded, err := encodeInteropHistory(&history)
	if err != nil {
		return "", err
	}
	if err := writeNamedArtifact(paths.Output, interopHistoryArtifact, encoded); err != nil {
		return "", err
	}
	published, err := readHistoryView(paths.Output, interopHistoryArtifact)
	if err != nil {
		return "", err
	}
	markup, err := interopMarkup(&areas, rows, snapshot)
	if err != nil {
		return "", err
	}
	return published.fillHTML(markup)
}

// interopSnapshotCounts answers the scenario total and partition the published
// snapshot states, the population every figure of the card describes. A
// snapshot older than the area of unreviewed cases omits that one key, and
// then holds no such case.
func interopSnapshotCounts(snapshot siteFactSnapshot) (factsInterop, error) {
	total, err := interopFactCount(snapshot, interopFactScenarios)
	if err != nil {
		return factsInterop{}, err
	}
	recorded := factsInterop{Scenarios: total, Protocols: map[string]int{}}
	for _, key := range sitefacts.InteropProtocolKeys() {
		if key == sitefacts.InteropProtocolOther {
			if _, published := snapshot.value(interopFactProtocols + key); !published {
				recorded.Protocols[key] = 0
				continue
			}
		}
		count, err := interopFactCount(snapshot, interopFactProtocols+key)
		if err != nil {
			return factsInterop{}, err
		}
		recorded.Protocols[key] = count
	}
	return recorded, nil
}

// interopFactCount answers one scenario count of the published snapshot,
// refusing a key it does not hold and a value that is not a count.
func interopFactCount(snapshot siteFactSnapshot, key string) (int, error) {
	value, found := snapshot.value(key)
	if !found {
		return 0, fmt.Errorf("the published site facts hold no %s, so the homepage scenario card cannot count that area; "+
			"run ./le site facts update, then ./le site build", key)
	}
	count, err := strconv.Atoi(value)
	if err != nil {
		return 0, fmt.Errorf("%s is not a scenario count: %w", key, err)
	}
	if count < 0 {
		return 0, fmt.Errorf("%s is negative, and a scenario count cannot be", key)
	}
	return count, nil
}

// interopRows answers the areas the card shows, most scenarios first and then
// by label. The area of cases nobody reviewed into a named one is shown only
// while it holds a scenario.
func interopRows(areas *interopAreas, recorded *factsInterop) []interopRow {
	rows := make([]interopRow, 0, len(areas.Areas))
	for index := range areas.Areas {
		area := &areas.Areas[index]
		count := recorded.Protocols[area.ID]
		if area.ID == sitefacts.InteropProtocolOther {
			if count == 0 {
				continue
			}
		}
		rows = append(rows, interopRow{area: area, count: count})
	}
	slices.SortStableFunc(rows, func(a, b interopRow) int {
		if a.count != b.count {
			return b.count - a.count
		}
		return strings.Compare(a.area.Label, b.area.Label)
	})
	return rows
}

// interopViewOf computes what the quarter's history adds to the card: the
// tiles' two figures, the sentence that dates the graphs, and each area's
// graph.
func interopViewOf(history *interopHistory, rows []interopRow) interopView {
	view := interopView{Areas: make(map[string]interopViewArea, len(history.Areas))}
	holding := 0
	for _, row := range rows {
		if row.count > 0 {
			holding++
		}
	}
	for id, series := range history.Areas {
		area, line := interopSparkline(series)
		view.Areas[id] = interopViewArea{Area: area, Line: line}
	}
	quarter := releaseDay(history.Quarter)
	view.Card = interopViewCard{AreaCount: strconv.Itoa(holding), Added: strconv.Itoa(len(history.Added)), QuarterDay: quarter}
	// The collector always records a day: a quarter with none is refused there.
	// A history built by hand with none dates its graphs from the quarter alone.
	last := quarter
	if len(history.Days) > 0 {
		last = releaseDay(history.Days[len(history.Days)-1])
	}
	view.Card.Span = "Each box graphs its area's scenarios per day, from " + quarter + " to " + last + "."
	if history.Through == nil {
		// The series ends visibly, not by refusing the build: the committed facts
		// describe no day of the quarter, so the counts and the graphs differ.
		view.Card.Span += " The counts were recorded on a day the graphs do not show, so a graph can end on another figure."
	}
	return view
}

// interopSparkline answers the two paths of an area's scenario count, day by
// day: the area under the curve and the curve, on the area's own scale from
// zero to its highest day. A day whose areas are unknown breaks both paths; it
// is never drawn at zero.
func interopSparkline(series []*int) (area, line string) {
	return countSparkline(series, 0)
}

// countSparkline answers the two paths of a count, day by day: the area under
// the curve and the curve, on a scale from floor to the highest day. floor
// MUST be at most every count of the series: zero draws the count itself, and
// the lowest day draws the change alone (the test layer cards). A day with no
// count breaks both paths; it is never drawn at the floor. A series that never
// leaves a floor above zero is drawn at mid-height, so it does not read as
// zero.
func countSparkline(series []*int, floor int) (area, line string) {
	highest := floor
	for _, count := range series {
		if count != nil {
			highest = max(highest, *count)
		}
	}
	x := func(index int) float64 {
		if len(series) < 2 {
			return 100
		}
		return 100 * float64(index) / float64(len(series)-1)
	}
	y := func(count int) float64 {
		if highest == floor {
			if floor == 0 {
				return 30
			}
			return 16
		}
		return 30 - 28*float64(count-floor)/float64(highest-floor)
	}
	var areaPath, linePath textbuf.Buffer
	drawing := false
	for index, count := range series {
		if count == nil {
			if drawing {
				areaPath.Str(" L").Float(x(index-1), 1).Str(",30 Z ")
				linePath.Str(" ")
			}
			drawing = false
			continue
		}
		if !drawing {
			// A run opens on the baseline under its first day, so the area closes
			// on itself. A run of one day has no width and draws nothing.
			areaPath.Str("M").Float(x(index), 1).Str(",30")
			linePath.Str("M").Float(x(index), 1).Str(",").Float(y(*count), 1)
			drawing = true
		}
		areaPath.Str(" L").Float(x(index), 1).Str(",").Float(y(*count), 1)
		linePath.Str(" L").Float(x(index), 1).Str(",").Float(y(*count), 1)
	}
	if drawing {
		areaPath.Str(" L").Float(x(len(series)-1), 1).Str(",30 Z")
	}
	return strings.TrimSpace(areaPath.String()), strings.TrimSpace(linePath.String())
}

// interopMarkup writes the card: the snapshot's counts in their data-ze-stat
// markers, and a history marker for every value of the view.
func interopMarkup(areas *interopAreas, rows []interopRow, snapshot siteFactSnapshot) (string, error) {
	fact := func(key string) (string, error) {
		value, found := snapshot.value(key)
		if !found {
			return "", fmt.Errorf("the published site facts hold no %s, so the homepage scenario card cannot show it; "+
				"run ./le site facts update, then ./le site build", key)
		}
		return markedFact(key, value), nil
	}
	total, err := fact(interopFactScenarios)
	if err != nil {
		return "", err
	}
	suites, err := fact(interopFactSuites)
	if err != nil {
		return "", err
	}
	images, err := fact(interopFactImages)
	if err != nil {
		return "", err
	}
	card := func(field string) string { return historyValueHTML(interopSubjectCard, field) }
	var b textbuf.Buffer
	b.Str("<div class=\"scenario-card\"").Str(historyFileHTML(interopHistoryArtifact)).Str(">\n")
	b.Str("                        <div class=\"release-card-top\">\n")
	// The section's own eyebrow and heading, in homeTemplate, open the card: it
	// states no second title above its total.
	b.Str("                            <div class=\"release-hero\"><p class=\"release-big\">").Str(total).Str("</p></div>\n")
	b.Str("                            <dl class=\"release-stats scenario-stats\">\n")
	b.Str("                                <div><dd>").Str(suites).Str("</dd><dt>lab suites</dt></div>\n")
	b.Str("                                <div><dd>").Str(card("area-count")).Str("</dd><dt>protocols and test areas</dt></div>\n")
	b.Str("                                <div><dd>+").Str(card("added")).Str("</dd><dt>scenarios added since ").Str(card("quarter-day")).Str("</dt></div>\n")
	b.Str("                            </dl>\n")
	b.Str("                        </div>\n")
	// What the "Interoperability scenarios" card carried and this card did not:
	// the listed test images, how they are reused, what the counts do not say,
	// and the link to the peer checks.
	b.Str("                        <div class=\"scenario-images\">\n")
	b.Str("                            <p class=\"scenario-images-title\"><b>").Str(images).
		Str("</b> test images listed for <code>test/interop/</code></p>\n")
	b.Str("                            <div class=\"index4-image-list\" aria-label=\"Listed test images\">")
	for _, image := range interopTestImages {
		b.Str("<span>").Str(html.EscapeString(image)).Str("</span>")
	}
	b.Str("</div>\n")
	b.Str("                            <p class=\"scenario-note\">These test images are reused across many scenarios. " +
		"Other labs and tools use additional images, including pmacct. " +
		"<a href=\"#interop-targets\">See the interoperability targets</a>.</p>\n")
	b.Str("                            <p class=\"scenario-note\">A scenario can contain many checks, and many scenarios reuse the same peer implementation. " +
		"These counts describe the inventory, not current passing runs or individual assertions.</p>\n")
	b.Str("                            <a class=\"index4-evidence-link\" href=\"quality/qemu-interop-release/#docker-interop\">Docker scenarios and peer checks →</a>\n")
	b.Str("                        </div>\n")
	b.Str("                        <p class=\"scenario-caption\">Scenario inventory across ").Str(suites).
		Str(" lab suites. The shared suite is split by primary protocol; the two RADIUS suites are combined.</p>\n")
	b.Str("                        <p class=\"scenario-caption\">").Str(card("span")).Str("</p>\n")
	b.Str("                        <ul class=\"scenario-legend\" aria-label=\"Families of protocols and test areas\">")
	for _, family := range areas.Families {
		b.Str("<li class=\"scenario-family-").Str(html.EscapeString(family.ID)).Str("\">").Str(html.EscapeString(family.Label)).Str("</li>")
	}
	b.Str("</ul>\n")
	b.Str("                        <p class=\"scenario-columns\"><span>Protocol or test area</span><span>Scenarios</span><span>What the cases cover</span></p>\n")
	b.Str("                        <ol class=\"scenario-areas\">\n")
	for _, row := range rows {
		count, err := fact(interopFactProtocols + row.area.ID)
		if err != nil {
			return "", err
		}
		subject := interopSubjectAreas + "." + row.area.ID
		family := row.area.Family
		if family == "" {
			family = sitefacts.InteropProtocolOther
		}
		b.Str("                            <li class=\"scenario-area scenario-family-").Str(html.EscapeString(family)).Str("\">")
		// The graph comes first, so the name and the count lie over it.
		b.Str("<div class=\"scenario-box\">")
		b.Str("<svg class=\"scenario-box-spark\" viewBox=\"0 0 100 30\" preserveAspectRatio=\"none\" aria-hidden=\"true\"><path class=\"scenario-spark-area\"").
			Str(historyAttributeHTML("d", subject, "area")).Str("></path><path class=\"scenario-spark-line\"").
			Str(historyAttributeHTML("d", subject, "line")).Str("></path></svg>")
		b.Str("<span class=\"scenario-box-name\">").Str(html.EscapeString(row.area.Label)).Str("</span>")
		b.Str("<span class=\"scenario-box-count\">").Str(count).Str("</span>")
		b.Str("</div>")
		b.Str("<p class=\"scenario-covers\">").Str(html.EscapeString(row.area.Covers)).Str("</p></li>\n")
	}
	b.Str("                        </ol>\n")
	b.Str("                        <p class=\"scenario-total\"><strong>All scenarios</strong> <span class=\"scenario-total-count\">").Str(total).
		Str("</span> Each scenario counts toward one category only. If it tests several protocols, we group it only under the main one it tests.</p>\n")
	b.Str("                    </div>")
	return b.String(), nil
}
