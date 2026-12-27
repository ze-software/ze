// Design: website/AI.md -- the commit calendar a talk deck embeds
// Detail: activityslidestyle.go dresses the slide, and activityscript.go drives it.
// Related: presentations.go writes the slide's document around this body.
// Related: drawn_activity.go is the published activity page, which draws its own calendar.
// Related: internal/le/repo/rewrite/activitymeasure.go measures the history.
package site

import (
	"encoding/json"
	"html"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	reporewrite "github.com/ze-software/ze/internal/le/repo/rewrite"
)

// activityMetric is one series as the slide's summary cards and its script read
// it: four labeled strings, and nothing the reader cannot see.
//
// The standalone dashboard names the peak day inside its own peak label. The
// slide does not, because its grid already shows which square the peak is.
type activityMetric struct {
	TotalLabel     string `json:"totalLabel"`
	TotalValue     string `json:"totalValue"`
	ActiveLabel    string `json:"activeLabel"`
	ActiveValue    string `json:"activeValue"`
	PeakLabel      string `json:"peakLabel"`
	PeakValue      string `json:"peakValue"`
	ThresholdLabel string `json:"thresholdLabel"`
	ThresholdValue string `json:"thresholdValue"`
}

// activityBody renders the slide's document body from the calendar
// measurement: the widget with the summary cards, the calendar, the working
// tree's Go inventory and the tooltip, then the script that switches the cards
// and the grid between the two metrics.
//
// It is one standalone document sized to the iframe a deck shows it in, with no
// heading to spend the slide's height on.
func activityBody(window *reporewrite.ActivityWindow) string {
	var body textbuf.Buffer
	body.Reset()
	body.Str(`        <main class="activity-slide">`).Byte('\n')
	body.Str(activitySlideWidgetHTML(window))
	body.Str("        </main>\n")
	body.Str(activityScriptHTML(activityLineMetric(window), activityCommitMetric(window)))
	return body.String()
}

// activitySlideWidgetHTML renders the deck's widget: the summary cards, the
// calendar, the working tree's Go inventory and the tooltip. The slide
// carries neither the site's reveal script nor a scroll, so it does not claim
// the reveal class.
func activitySlideWidgetHTML(window *reporewrite.ActivityWindow) string {
	var out textbuf.Buffer
	out.Reset().Str(`                <div class="activity-widget" aria-label="Activity heatmap">`).Byte('\n')
	out.Str(activitySummaryHTML(activityLineMetric(window), activityRangeText(window), activityDaysShown(window)))
	out.Str(`                    <div class="dashboard-grid">`).Byte('\n')
	out.Str(`                        <div class="left-stack">`).Byte('\n')
	out.Str(activityChartHTML(window))
	out.Str(activityGoPanelHTML(window.Go))
	out.Str("                        </div>\n")
	out.Str("                    </div>\n")
	out.Str(activityTooltipHTML)
	out.Str("                </div>\n")
	return out.String()
}

// activityLineMetric labels the added-line series, which the calendar opens on.
func activityLineMetric(window *reporewrite.ActivityWindow) activityMetric {
	return activityMetric{
		TotalLabel: "Total added lines", TotalValue: groupThousands(window.Lines.Total),
		ActiveLabel: "Days with added lines", ActiveValue: groupThousands(window.Lines.ActiveDays),
		PeakLabel: "Peak line day", PeakValue: groupThousands(window.Lines.Peak),
		ThresholdLabel: "Line thresholds", ThresholdValue: activityThresholdText(window.Lines),
	}
}

// activityCommitMetric labels the commit series, which the metric switch moves
// the same four cards onto.
func activityCommitMetric(window *reporewrite.ActivityWindow) activityMetric {
	return activityMetric{
		TotalLabel: "Total commits", TotalValue: groupThousands(window.Commits.Total),
		ActiveLabel: "Days with commits", ActiveValue: groupThousands(window.Commits.ActiveDays),
		PeakLabel: "Peak commit day", PeakValue: groupThousands(window.Commits.Peak),
		ThresholdLabel: "Commit thresholds", ThresholdValue: activityThresholdText(window.Commits),
	}
}

// activityThresholdText lists the four heat-level boundaries the way the slide
// prints every other number on it.
func activityThresholdText(series reporewrite.ActivitySeries) string {
	text := make([]string, len(series.Thresholds))
	for index, value := range series.Thresholds {
		text[index] = groupThousands(value)
	}
	return strings.Join(text, ", ")
}

// activityRangeText names the measured window the way the pill beside the
// metric switch shows it.
func activityRangeText(window *reporewrite.ActivityWindow) string {
	const dayLayout = "2006-01-02"
	return window.Start.Format(dayLayout) + " to " + window.End.Format(dayLayout)
}

// activityDaysShown counts the measured days the way the slide's summary card
// and the published page state them.
//
// It is derived from the window rather than restated as a constant here,
// because the measurement chooses the span: a number written twice is a page
// that can disagree with the calendar beside it. Both bounds are inclusive, so
// the count is one more than the days between them.
func activityDaysShown(window *reporewrite.ActivityWindow) int {
	const day = 24 * time.Hour
	return int(window.End.Sub(window.Start)/day) + 1
}

// activitySummaryHTML renders the four cards and the metric switch, with the
// window's range beside the switch.
//
// The cards carry the ids the script writes into, and they open on the values
// of added lines, the metric whose button ships pressed, so a reader with no
// JavaScript still reads a complete summary of the grid. The script reads the
// pressed button to learn which metric it opens on.
func activitySummaryHTML(opening activityMetric, rangeText string, days int) string {
	var out textbuf.Buffer
	out.Reset().Str(`<section class="stats" aria-label="Summary">`).Byte('\n')
	out.Str(activityStatHTML("total", opening.TotalLabel, opening.TotalValue))
	out.Str(activityStatHTML("active", opening.ActiveLabel, opening.ActiveValue))
	out.Str(activityStatHTML("peak", opening.PeakLabel, opening.PeakValue))
	out.Str(`        <div class="stat"><span>Days shown</span><strong>`).
		Str(groupThousands(days)).Str("</strong></div>\n")
	out.Str(`        <div class="metric-control">`).Byte('\n')
	out.Str(`            <div class="metric-switch" aria-label="Activity metric">`).Byte('\n')
	out.Str(`                <button type="button" data-metric="lines" aria-pressed="true">Added Lines</button>`).Byte('\n')
	out.Str(`                <button type="button" data-metric="commits" aria-pressed="false">Commits</button>`).Byte('\n')
	out.Str("            </div>\n")
	out.Str(`            <div class="pill">`).Str(html.EscapeString(rangeText)).Str("</div>\n")
	out.Str("        </div>\n")
	out.Str("    </section>\n")
	return out.String()
}

// activityStatHTML renders one summary card. The name is the id prefix the
// script addresses the card's two halves by.
func activityStatHTML(name, label, value string) string {
	return `        <div class="stat"><span id="` + name + `-label">` + html.EscapeString(label) +
		`</span><strong id="` + name + `-value">` + html.EscapeString(value) + "</strong></div>\n"
}

// activityChartHTML renders the calendar: the month row, the weekday column,
// the grid of day cells, and the level legend under them.
//
// The grid is one image to a screen reader rather than a year of focusable
// squares with no shared meaning, so it states role="img" and a label naming
// the span it covers.
func activityChartHTML(window *reporewrite.ActivityWindow) string {
	var out textbuf.Buffer
	out.Reset().Str(`<div class="chart-scroll">`).Byte('\n')
	out.Str(`            <div class="chart">`).Byte('\n')
	out.Str(`                <div class="months" aria-hidden="true">`).Byte('\n')
	out.Str(window.MonthLabels)
	out.Str("                </div>\n")
	out.Str(`                <div class="chart-body">`).Byte('\n')
	out.Str(`                    <div class="weekday-labels" aria-hidden="true">`).
		Str(`<span></span><span>Mon</span><span></span><span>Wed</span><span></span>`).
		Str(`<span>Fri</span><span></span></div>`).Byte('\n')
	out.Str(`                    <div class="activity-grid" role="img" aria-label="Daily activity from `).
		Str(html.EscapeString(activityRangeText(window))).Str(`">`).Byte('\n')
	out.Str(window.Cells)
	out.Str("                    </div>\n")
	out.Str("                </div>\n")
	out.Str("            </div>\n")
	out.Str("        </div>\n")
	out.Str(activityLegendHTML)
	return out.String()
}

// activityLegendHTML is the five-step color key under the grid. Its squares
// are decoration beside the words that bound them, so they carry no data.
const activityLegendHTML = `        <div class="legend"><span>Less</span>` +
	`<span class="day-cell" data-level="0"></span><span class="day-cell" data-level="1"></span>` +
	`<span class="day-cell" data-level="2"></span><span class="day-cell" data-level="3"></span>` +
	`<span class="day-cell" data-level="4"></span><span class="day-cell" data-level="5"></span>` +
	`<span>More</span></div>` + "\n"

// activityGoPanelHTML renders the four buckets of the Go source inventory.
func activityGoPanelHTML(inventory reporewrite.ActivityGo) string {
	var out textbuf.Buffer
	out.Reset().Str(`<section class="panel go-panel" aria-label="Go code stats">`).Byte('\n')
	out.Str("        <h2>Go code composition</h2>\n")
	out.Str(`        <div class="go-breakdown">`).Byte('\n')
	out.Str(activityGoBucketHTML("Total Code", inventory.Total, ""))
	out.Str(activityGoBucketHTML("Production", inventory.Code, ""))
	out.Str(activityGoBucketHTML("Test", inventory.Tests, ""))
	out.Str(activityGoBucketHTML("Dependencies", inventory.Vendor,
		`                <div class="stat"><span>Modules</span><strong>`+
			groupThousands(inventory.VendorModules)+"</strong></div>\n"))
	out.Str("        </div>\n")
	out.Str("    </section>\n")
	return out.String()
}

// activityGoBucketHTML renders one bucket: five counts, then whatever extra
// card that bucket alone carries. Only the vendored bucket has one, the module
// count, so extraCard is empty for the other three.
func activityGoBucketHTML(title string, bucket reporewrite.ActivityGoBucket, extraCard string) string {
	var out textbuf.Buffer
	out.Reset().Str(`<div class="go-bucket">`).Byte('\n')
	out.Str("            <h3>").Str(html.EscapeString(title)).Str("</h3>\n")
	out.Str(`            <div class="go-stats">`).Byte('\n')
	out.Str(activityGoStatHTML("Files", bucket.Files))
	out.Str(activityGoStatHTML("Total lines", bucket.TotalLines))
	out.Str(activityGoStatHTML("Code", bucket.CodeLines))
	out.Str(activityGoStatHTML("Blank", bucket.BlankLines))
	out.Str(activityGoStatHTML("Comments", bucket.CommentLines))
	out.Str(extraCard)
	out.Str("            </div>\n")
	out.Str("        </div>\n")
	return out.String()
}

// activityGoStatHTML renders one count of one bucket.
func activityGoStatHTML(label string, count int) string {
	return `<div class="stat"><span>` + html.EscapeString(label) + "</span><strong>" +
		groupThousands(count) + "</strong></div>\n"
}

// activityTooltipHTML is the hover and focus readout. It ships hidden and
// empty: the script fills it from the cell the reader is on, so a reader with
// no JavaScript meets nothing rather than an empty box.
const activityTooltipHTML = `<div id="activity-tooltip" class="activity-tooltip" role="tooltip" hidden>
    <span class="tooltip-date"></span>
    <div class="tooltip-gap"></div>
    <span class="tooltip-value tooltip-primary"></span>
    <span class="tooltip-value tooltip-secondary"></span>
</div>
`

// activityScriptHTML writes the slide's two metrics, then the script that reads
// them.
//
// The numbers are the slide's own and the code is the same on every render, so
// the code is a constant and only the numbers are composed here. The encoder is
// given the same escaping the config browser's payload takes, because a
// "</script>" inside the JSON would close the element early.
func activityScriptHTML(lines, commits activityMetric) string {
	payload, err := json.Marshal(map[string]activityMetric{"lines": lines, activityCommits: commits})
	if err != nil {
		// Every field of activityMetric is a string, so the encoder has no
		// value it can refuse. A failure here is a Ze defect rather than an
		// operating error.
		panic("BUG: site.activityScriptHTML: the metric summaries do not encode: " + err.Error())
	}
	return "<script>\nconst metricSummaries = " + escapeEmbeddedJSON(payload) + ";\n" + activityScript
}
