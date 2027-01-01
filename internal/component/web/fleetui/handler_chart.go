// Design: docs/architecture/fleet-interface.md -- the chart cards of a dashboard and the JSON they draw
// Related: handler_dashboard.go -- the dashboards the chart cards are registered on
// Related: summary.go -- Reduce, which fits a series to the width of a chart
// Related: assets/fleet-chart.js -- the script that fetches the JSON and draws it; its head states the shape
//
// A chart card names the address of its data: the dashboard-chart fragment of
// the dashboard's page, its item the chart's key, with the dashboard's range.
// The fragment answers JSON, already reduced on the hub, so the browser never
// receives more points than a chart can draw. A period with no sample is a
// null, which the script draws as a gap. The answer never fails as markup: a
// history part that cannot answer is an answer with no line, the refusal as its
// message and failed set, which the card shows in place of the plot, with its
// retry. On a hub without that
// part the card holds the state itself and asks for nothing.

package fleetui

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/a-h/templ"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/fleet"
)

// dashboardChartBudget is the most points of one series a chart is sent:
// about the width in pixels of the widest chart card.
const dashboardChartBudget = 300

// The keys of the charts, the item of their fragment address.
const (
	chartDevicesReporting = "devices-reporting"
	chartTraffic          = "traffic"
	chartCPU              = "cpu"
	chartMemory           = "memory"
	chartLoad             = "load"
)

// chartColors is the chart color of each series of a plot, in order: the
// second series is the third color, so two lines differ by more than a
// legend.
var chartColors = []int{1, 3, 2, 4}

// dashboardChart is one chart a dashboard can draw: its key and the metrics
// it plots, at most chartSeriesMax.
type dashboardChart struct {
	Key     string
	Metrics []Metric
}

// dashboardCharts holds every chart, by key.
var dashboardCharts = []dashboardChart{
	{Key: chartDevicesReporting, Metrics: []Metric{MetricDevicesReporting}},
	{Key: chartTraffic, Metrics: []Metric{MetricTrafficIn, MetricTrafficOut}},
	{Key: chartCPU, Metrics: []Metric{MetricCPU}},
	{Key: chartMemory, Metrics: []Metric{MetricMemory}},
	{Key: chartLoad, Metrics: []Metric{MetricLoad}},
}

// lookupChart answers the chart of key, or false.
func lookupChart(key string) (dashboardChart, bool) {
	for _, chart := range dashboardCharts {
		if chart.Key == key {
			return chart, true
		}
	}

	return dashboardChart{}, false
}

// dashboardChartCard answers the builder of the card of the chart of key.
// It panics on a key no chart has, which only a registration can name.
func dashboardChartCard(key string) dashboardCardBuilder {
	chart, held := lookupChart(key)
	if !held {
		panic("BUG: fleetui: a chart card names the chart " + key + ", which does not exist")
	}

	// The card asks the history part nothing, because the chart's JSON does.
	// Only a part this hub does not have can then be missing here.
	asksNothing := func(HistoryPart, context.Context) (struct{}, error) { return struct{}{}, nil }

	return func(ctx context.Context, request *PageRequest, scope *dashboardScope, frame CardView) (templ.Component, error) {
		if scope.device == nil {
			frame.Info = setChartInfo(chart.Key)
		}
		view := chartCardView(request, chart, scope, frame)
		if refusal, refused := chartNodeRefusal(request); refused {
			view.Missing = refusal
			return ChartCard(view), nil
		}
		view.Missing = partFact(ctx, request.Source.HistoryPart, partHistory, asksNothing).missing()

		return ChartCard(view), nil
	}
}

// setChartInfo answers the information-mark text explaining the set semantics
// and known sampling limits of an estate or group chart card.
func setChartInfo(key string) string {
	switch key {
	case chartDevicesReporting:
		return "Counts declared devices whose uptime sample arrived in each period. Connected devices that send no uptime sample are not counted. A partial period notes how many reported for only part of it."
	default:
		return "Partial or missing devices can lower a total, one forgiven missed slot can raise a total, and jitter near slot edges can leave two missed slots."
	}
}

// chartNodeRefusal rejects group nodes whose path holds a level with an absent
// backing part or a selection the hub history command cannot filter on.
func chartNodeRefusal(request *PageRequest) (*Shown, bool) {
	if len(request.Address.Group) == 0 {
		return nil, false
	}

	var views []DeviceView
	if request.Snapshot != nil {
		views = request.Snapshot.Views
	}
	for _, level := range request.Address.Group {
		treeLevel := levelOf(level.Key)
		if missing := treeLevel.missingIn(request.Snapshot, views); missing != nil {
			return missing, true
		}
	}

	for _, level := range request.Address.Group {
		var reason string
		switch level.Key {
		case fieldState:
			reason = "The hub cannot chart devices chosen by state."
		case fieldGroup:
			reason = "The hub cannot chart devices chosen by group."
		case fieldVersion:
			if level.Missing {
				reason = "The hub cannot chart devices chosen by a missing version."
			}
		}
		if reason != "" {
			shown := Own(reason)
			return &shown, true
		}
	}

	return nil, false
}

// chartCardView answers the card of one chart: its title, the period of the
// dashboard's range under it, the address of its data and its legend.
func chartCardView(request *PageRequest, chart dashboardChart, scope *dashboardScope, frame CardView) ChartCardView {
	series := make([]ChartSeriesView, 0, len(chart.Metrics))
	for index, metric := range chart.Metrics {
		entry := ChartSeriesView{
			Name:    metric.String(),
			Color:   chartColors[index%len(chartColors)],
			Maximum: metricHasMaximum(metric),
		}
		if metric == MetricDevicesReporting && scope.device == nil {
			entry.Initial = "of " + strconv.Itoa(len(scope.views)) + " declared"
		}
		series = append(series, entry)
	}

	return ChartCardView{
		Card:   frame,
		Period: dashboardRange(request).String(),
		URL:    FragmentLink(fragmentDashboardChart, request.Address, chart.Key),
		Unit:   chart.Metrics[0].Unit(),
		Total:  scope.device == nil && chart.Key != chartDevicesReporting,
		Series: series,
	}
}

func chartBusyRetrySeconds(err error) int {
	var custom HistoryBusyRetryError
	if errors.As(err, &custom) && custom.Seconds > 0 {
		return custom.Seconds
	}

	return fleet.SampleHistoryBusyRetrySeconds
}

func metricHasMaximum(metric Metric) bool {
	switch metric {
	case MetricCPU, MetricLoad, MetricTrafficIn, MetricTrafficOut, MetricPeersEstablished:
		return true
	case MetricUnspecified, MetricMemory, MetricStorage, MetricDevicesReporting:
		return false
	default:
		return false
	}
}

func chartRefreshSeconds(interval time.Duration) int {
	if interval <= 0 {
		return 0
	}

	return max(60, int(interval/time.Second))
}

// chartData is the JSON a chart is drawn from, in the shape the head of
// assets/fleet-chart.js states.
type chartData struct {
	Unit       string            `json:"unit"`
	Timestamps []int64           `json:"timestamps"`
	Ends       []int64           `json:"ends,omitempty"`
	Series     []chartDataSeries `json:"series"`
	Empty      bool              `json:"empty"`
	// Failed says that the data could not be read, so asking again can answer.
	// An empty answer without it is a state that a retry does not change.
	Failed   bool   `json:"failed,omitempty"`
	Message  string `json:"message,omitempty"`
	Expected string `json:"expected,omitempty"`
	Refresh  int    `json:"refresh,omitempty"`
	Retry    int    `json:"retry,omitempty"`
}

// chartDataSeries is one line of a chart. A nil value is a period with no
// sample: it is written null, and drawn as a gap.
type chartDataSeries struct {
	Name    string     `json:"name"`
	Average []*float64 `json:"average"`
	Maximum []*float64 `json:"maximum"`
	Whole   []int      `json:"whole,omitempty"`
	Part    []int      `json:"part,omitempty"`
	Missing []int      `json:"missing,omitempty"`
}

// The messages of a chart with nothing to draw.
const (
	// chartNoSamples is said only when no device of the chart ever sent a sample
	// (dashboardScope.neverSampled).
	chartNoSamples = "No samples have been reported yet"
	// chartNoSamplesInPeriod is true of every chart whose period holds no sample,
	// also of a device that reported before it.
	chartNoSamplesInPeriod = "No samples were reported in this period"
	chartSamplingOff       = "This hub takes no samples (bus hub history interval is 0)."
)

// dashboardChartFragment answers the JSON of the chart its item names, over
// the devices of the page's object and the page's range.
func dashboardChartFragment(ctx context.Context, request *PageRequest, item string) (templ.Component, error) {
	return fragmentJSON(chartAnswer(ctx, request, item)), nil
}

// chartAnswer answers the data of the chart key names from the reduced
// buckets returned by the history part.
func chartAnswer(ctx context.Context, request *PageRequest, key string) chartData {
	chart, held := lookupChart(key)
	if !held {
		return chartRefused(activityRefusalText(chartUnknown(key)))
	}

	scope, err := dashboardScopeOf(request)
	if err != nil {
		return chartFailed(err)
	}
	if refusal, refused := chartNodeRefusal(request); refused {
		return chartRefused(refusal.Words())
	}

	now := request.Snapshot.Now
	span := dashboardRange(request).Span(now)

	answers := make([]Series, 0, len(chart.Metrics))
	var interval time.Duration
	hasSamples := false
	for _, metric := range chart.Metrics {
		answer := chartSeries(ctx, request, &scope, metric, span)
		series, given := answer.Value()
		if !given {
			if errors.Is(answer.failed(), ErrHistoryBusy) {
				return chartBusy(answer.missing().Words(), chartBusyRetrySeconds(answer.failed()))
			}
			refused := chartRefused(answer.missing().Words())
			refused.Failed = answer.failed() != nil
			return refused
		}
		answers = append(answers, series)
		interval = max(interval, series.Interval)
		for index := range series.Buckets {
			if !series.Buckets[index].Gap() {
				hasSamples = true
				break
			}
		}
	}

	data := chartData{
		Unit:       chart.Metrics[0].Unit(),
		Timestamps: []int64{},
		Series:     []chartDataSeries{},
		Refresh:    chartRefreshSeconds(interval),
	}
	if !hasSamples {
		data.Empty = true
		switch {
		case interval <= 0:
			data.Message = chartSamplingOff
		case scope.neverSampled():
			data.Message = chartNoSamples
			data.Expected = chartExpected(now, interval)
		default:
			data.Message = chartNoSamplesInPeriod
		}

		return data
	}

	hasEnds := len(answers[0].Buckets) > 0 && !answers[0].Buckets[0].End.IsZero()
	if hasEnds {
		data.Ends = make([]int64, 0, len(answers[0].Buckets))
	}
	for index, series := range answers {
		if index == 0 {
			for bucketIndex := range series.Buckets {
				bucket := &series.Buckets[bucketIndex]
				data.Timestamps = append(data.Timestamps, bucket.At.Unix())
				if hasEnds {
					data.Ends = append(data.Ends, bucket.End.Unix())
				}
			}
		}
		data.Series = append(data.Series, chartLine(chart.Metrics[index], series.Buckets))
	}

	return data
}

// neverSampled reports whether no device of the scope ever sent a sample. It is
// false while the latest-sample part gives no answer, because nothing then says
// whether one did.
func (scope *dashboardScope) neverSampled() bool {
	if deviceFromSamples.missingIn(scope.snapshot, scope.views) != nil {
		return false
	}
	for index := range scope.views {
		if scope.views[index].Device.Latest.Reported {
			return false
		}
	}

	return true
}

// chartDeviceSet turns a group node path into the DeviceSet a set query selects
// on the hub.
func chartDeviceSet(levels []GroupLevel) DeviceSet {
	var set DeviceSet
	for _, level := range levels {
		switch level.Key {
		case fieldVersion:
			if !level.Missing {
				set.Version = level.Value
			}
		case fieldState, fieldGroup:
		default:
			if level.Missing {
				set.LabelsAbsent = append(set.LabelsAbsent, level.Key)
			} else {
				set.Labels = append(set.Labels, Label{Key: level.Key, Value: level.Value})
			}
		}
	}

	return set
}

// chartSeries asks the history for one metric over the scope: the device's
// own series on a device's dashboard, the set series over the scope's node
// otherwise.
func chartSeries(ctx context.Context, request *PageRequest, scope *dashboardScope, metric Metric, span TimeSpan) Fact[Series] {
	return partFact(ctx, request.Source.HistoryPart, partHistory, func(part HistoryPart, ctx context.Context) (Series, error) {
		if scope.device != nil {
			return part.DeviceSeries(ctx, scope.device.Device.Name, metric, span, dashboardChartBudget)
		}

		return part.SetSeries(ctx, chartDeviceSet(request.Address.Group), metric, span, dashboardChartBudget)
	})
}

// chartLine answers one line of a chart from its reduced buckets: the
// average and the maximum of each period, null where the period is a gap or
// has no maximum. Set coverage counts are carried when present.
func chartLine(metric Metric, buckets []Bucket) chartDataSeries {
	line := chartDataSeries{
		Name:    metric.String(),
		Average: make([]*float64, 0, len(buckets)),
		Maximum: make([]*float64, 0, len(buckets)),
	}
	hasCoverage := false
	for index := range buckets {
		bucket := &buckets[index]
		if bucket.Whole > 0 || bucket.Part > 0 || bucket.Missing > 0 {
			hasCoverage = true
		}
		if bucket.Gap() {
			line.Average = append(line.Average, nil)
			line.Maximum = append(line.Maximum, nil)
			continue
		}
		average := bucket.Average
		line.Average = append(line.Average, &average)
		if bucket.HasMaximum {
			maximum := bucket.Maximum
			line.Maximum = append(line.Maximum, &maximum)
		} else {
			line.Maximum = append(line.Maximum, nil)
		}
	}
	if hasCoverage {
		line.Whole = make([]int, 0, len(buckets))
		line.Part = make([]int, 0, len(buckets))
		line.Missing = make([]int, 0, len(buckets))
		for index := range buckets {
			line.Whole = append(line.Whole, buckets[index].Whole)
			line.Part = append(line.Part, buckets[index].Part)
			line.Missing = append(line.Missing, buckets[index].Missing)
		}
	}

	return line
}

// chartExpected answers when the first sample is expected: one interval
// from now. A series that names no interval says nothing.
func chartExpected(now time.Time, interval time.Duration) string {
	if interval <= 0 {
		return ""
	}

	return "The first is expected at " + now.Add(interval).UTC().Format(chartClockLayout) + " UTC"
}

// chartClockLayout is the layout of the time a chart expects its first
// sample at.
const chartClockLayout = "15:04"

// chartUnknown is the refusal of a chart key no chart registered.
func chartUnknown(key string) error {
	problem := textbuf.New().Str("This dashboard has no chart named ").Quoted(echoText(key)).Str(".").Slice()

	return opererr.New(problem,
		"The page asked for the data of a chart this build does not draw, so there is no line to show.",
		"reload the page to get its current charts")
}

// chartFailed answers a chart whose data could not be read: no line, and the
// refusal's own words, its problem, why and fix, as the message. The card offers
// its retry.
func chartFailed(err error) chartData {
	failed := chartRefused(activityRefusalText(err))
	failed.Failed = true

	return failed
}

// chartRefused answers a chart with no line and message in its place.
func chartRefused(message string) chartData {
	return chartData{Timestamps: []int64{}, Series: []chartDataSeries{}, Empty: true, Message: message}
}

// chartBusy answers a chart with no line, the hub's busy message, and its
// retry delay in seconds. The card offers its retry, and the script asks again
// by itself after the delay.
func chartBusy(message string, retrySeconds int) chartData {
	if retrySeconds <= 0 {
		retrySeconds = fleet.SampleHistoryBusyRetrySeconds
	}

	return chartData{
		Timestamps: []int64{},
		Series:     []chartDataSeries{},
		Empty:      true,
		Message:    message,
		Retry:      retrySeconds,
	}
}
