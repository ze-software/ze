package fleetui

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/fleet"
)

// The addresses the dashboard tests ask for.
const (
	pathDashboardGroup   = "/fleet/group/site=lon/dashboard/"
	pathDashboardOffline = "/fleet/device/" + coreAms01 + "/dashboard/"
	pathChartEstate      = "/fleet/fragment/" + fragmentDashboardChart + "/estate/dashboard/"
)

// dashboardTestInterval is the time between two samples of the test history.
const dashboardTestInterval = 5 * time.Minute

// The hole in the test history: no device reported between these two ages.
const (
	dashboardGapFrom = 3 * time.Hour
	dashboardGapTo   = 2 * time.Hour
)

// dashboardTestSource is the test source with the answers a dashboard asks
// beyond the shell's: the rollouts, the audit trail, a divergence and the
// history. rolloutsErr makes the rollouts fail, as one card's source does.
type dashboardTestSource struct {
	*testSource
	rollouts    []Rollout
	rolloutsErr error
}

// newDashboardSource answers the dashboard test source: one paused rollout
// and one complete.
func newDashboardSource() *dashboardTestSource {
	return &dashboardTestSource{
		testSource: newTestSource(),
		rollouts: []Rollout{
			{Name: "edge-refresh", State: RolloutStatePaused, Started: testNow.Add(-time.Hour), BatchesTotal: 5, BatchesDone: 2},
			{Name: "core-timers", State: RolloutStateComplete, Started: testNow.Add(-48 * time.Hour), BatchesTotal: 2, BatchesDone: 2},
		},
	}
}

func (source *dashboardTestSource) Rollouts(context.Context) ([]Rollout, error) {
	if source.rolloutsErr != nil {
		return nil, source.rolloutsErr
	}

	return source.rollouts, nil
}

func (source *dashboardTestSource) AuditEntries(_ context.Context, _ AuditQuery) (AuditPage, error) {
	return AuditPage{Entries: []AuditEntry{
		{ID: "e1", At: testNow.Add(-10 * time.Minute), Actor: "thomas", Summary: "pushed the configuration", Devices: 4},
		{ID: "e2", At: testNow.Add(-time.Hour), Actor: "alice", Event: "label", Target: edgeLon01, Devices: 1},
	}}, nil
}

func (source *dashboardTestSource) Divergence(_ context.Context, device string) (Divergence, error) {
	return Divergence{Device: device, Changes: Given(3), EditedAt: testNow.Add(-time.Hour)}, nil
}

func (source *dashboardTestSource) SetSeries(_ context.Context, _ DeviceSet, metric Metric, span TimeSpan, maxPoints int) (Series, error) {
	buckets, err := Reduce(dashboardTestPoints(span, 10), span, dashboardTestInterval, min(max(maxPoints, 1), ReduceBudgetMax))
	if err != nil {
		return Series{}, err
	}
	for index := range buckets {
		if buckets[index].Gap() {
			buckets[index].Missing = 7
		} else {
			buckets[index].Whole = 7
		}
		if metric == MetricDevicesReporting {
			buckets[index].HasMaximum = false
			buckets[index].Maximum = 0
		}
	}

	return Series{Metric: metric, Interval: dashboardTestInterval, Buckets: buckets}, nil
}

// DeviceSeries answers no sample for the device that never reported one.
func (source *dashboardTestSource) DeviceSeries(_ context.Context, device string, metric Metric, span TimeSpan, maxPoints int) (Series, error) {
	if device == cpe0200 {
		return Series{Metric: metric, Interval: dashboardTestInterval}, nil
	}
	buckets, err := Reduce(dashboardTestPoints(span, 20), span, dashboardTestInterval, min(max(maxPoints, 1), ReduceBudgetMax))
	if err != nil {
		return Series{}, err
	}

	return Series{Metric: metric, Interval: dashboardTestInterval, Buckets: buckets}, nil
}

// dashboardTestPoints answers one sample every interval over the last week,
// inside span, except in the hole between dashboardGapFrom and dashboardGapTo
// ago.
func dashboardTestPoints(span TimeSpan, value float64) []Point {
	points := make([]Point, 0, 7*24*12)
	holeFrom, holeTo := testNow.Add(-dashboardGapFrom), testNow.Add(-dashboardGapTo)
	for at := testNow.Add(-7 * 24 * time.Hour); at.Before(testNow); at = at.Add(dashboardTestInterval) {
		if !at.Before(holeFrom) && at.Before(holeTo) {
			continue
		}
		if at.Before(span.From) || !at.Before(span.To) {
			continue
		}
		points = append(points, Point{At: at, Value: value})
	}

	return points
}

// dashboardRequest builds the request of the page at target over source.
func dashboardRequest(t *testing.T, source everyPart, target string) *PageRequest {
	t.Helper()

	request, err := NewPageRequest(context.Background(), partsOf(source), testAddress(t, target), testUser)
	require.NoError(t, err)

	return request
}

// dashboardScopeFor answers the scope of the dashboard at target.
func dashboardScopeFor(t *testing.T, request *PageRequest) *dashboardScope {
	t.Helper()

	scope, err := dashboardScopeOf(request)
	require.NoError(t, err)

	return &scope
}

// dashboardRowsBehind answers how many rows the devices table shows for the
// address href: the devices of the address's object, kept by the filter it
// carries, through the same functions the table uses.
func dashboardRowsBehind(t *testing.T, request *PageRequest, href string) int {
	t.Helper()

	address := testAddress(t, href)
	require.Equal(t, dashTabDevices, address.Tab, "the link %s must open the devices table", href)

	views := request.Snapshot.Views
	if address.Kind == ObjectGroup {
		grouped, err := GroupDevices(views, address.Group)
		require.NoError(t, err)
		views = grouped
	}

	filter, err := DeviceFilters().Parse(address.View.Filter, LabelKeys(request.Snapshot.Views))
	require.NoError(t, err, "the link %s must carry a filter the table accepts", href)

	return len(filter.Apply(views))
}

// requireSegmentsEqualTheirRows asserts that every segment of every donut of
// a card counts the rows its link opens, and that any last-reported health
// note line with a link matches its filtered rows too.
func requireSegmentsEqualTheirRows(t *testing.T, request *PageRequest, card DonutCardView) {
	t.Helper()

	for _, donut := range card.Donuts {
		for _, segment := range donut.Segments {
			require.Equal(t, segment.Count, OwnNumber(dashboardRowsBehind(t, request, segment.Href)),
				"the %s segment %q of %s", card.Card.Title, segment.Word, segment.Href)
		}
		for _, note := range donut.Notes {
			if _, given := note.Count.Value(); given && note.Href != "" {
				require.Equal(t, note.Count, OwnNumber(dashboardRowsBehind(t, request, note.Href)),
					"the %s note %q of %s", card.Card.Title, note.Word, note.Href)
			}
		}
	}
}

// dashboardHandler answers the fleet handler over source, with the pages
// this build registers, as the hub mounts it.
func dashboardHandler(source everyPart) *fleetHandler {
	return &fleetHandler{source: partsOf(source), pages: &registeredPages}
}

// TestDashboardDonutCountsEqualTheirRows checks the first row of the estate.
//
// VALIDATES: AC-1 for the three donuts: each segment of Devices,
// Configuration and Software, the not-reported version included, counts
// exactly the rows of the devices table its link opens.
// PREVENTS: a count and a filtered table that disagree.
func TestDashboardDonutCountsEqualTheirRows(t *testing.T) {
	request := dashboardRequest(t, newDashboardSource(), pathEstate)
	scope := dashboardScopeFor(t, request)

	requireSegmentsEqualTheirRows(t, request, devicesCardView(scope, CardView{Title: titleDevices}))
	requireSegmentsEqualTheirRows(t, request, configCardView(scope, CardView{Title: titleConfiguration}))

	software := softwareCardView(scope, CardView{Title: titleSoftware})
	requireSegmentsEqualTheirRows(t, request, software)
	require.Equal(t, len(scope.views), DonutTotal(software.Donuts[0].Segments), "the Software card counts every device once")

	t.Run("with offline degraded and diverged down devices", func(t *testing.T) {
		devs := testDevices()
		// Make offline coreAms01 last-reported degraded, and diverged rsAms01 last-reported down.
		devs[3].Health = []HealthComponent{{Name: "disk", State: HealthStateDegraded}}
		devs[4].Health = []HealthComponent{{Name: "bgp", State: HealthStateDown}}
		mixedReq := dashboardRequest(t, newSampledSource(devs...), pathEstate)
		mixedScope := dashboardScopeFor(t, mixedReq)

		devices := devicesCardView(mixedScope, CardView{Title: titleDevices})
		require.Len(t, devices.Donuts[0].Notes, 2)
		requireSegmentsEqualTheirRows(t, mixedReq, devices)
	})
}

// TestDashboardAttentionCountsEqualTheirRows checks Needs attention.
//
// VALIDATES: AC-1 for each line: a device line counts the rows of the
// devices table its filter keeps, and the paused rollouts line counts the
// paused rollouts and opens the rollouts table.
// PREVENTS: a line that promises more or fewer rows than it opens.
func TestDashboardAttentionCountsEqualTheirRows(t *testing.T) {
	source := newDashboardSource()
	request := dashboardRequest(t, source, pathEstate)
	scope := dashboardScopeFor(t, request)

	lines, err := NeedsAttention(scope.views, Given(source.rollouts))
	require.NoError(t, err)
	view := attentionCardView(scope, lines, CardView{Title: titleAttention})
	require.NotEmpty(t, view.Lines)

	for index, line := range view.Lines {
		if lines[index].Kind == AttentionRolloutPaused {
			address := testAddress(t, line.Href)
			require.Equal(t, dashTabRollouts, address.Tab)
			require.Equal(t, 1, line.Count, "one test rollout is paused")

			continue
		}
		require.Equal(t, line.Count, dashboardRowsBehind(t, request, line.Href), "the line %q", line.Text)
	}
}

// TestDashboardEstateFiguresLinkTheirRows checks the Estate card.
//
// VALIDATES: the Devices figure counts the rows of the devices table it
// opens, and the open alarms figure counts the estate's open alarms and
// opens the alarms tab.
// PREVENTS: a figure whose link opens another set than it counts.
func TestDashboardEstateFiguresLinkTheirRows(t *testing.T) {
	request := dashboardRequest(t, newDashboardSource(), pathEstate)
	scope := dashboardScopeFor(t, request)

	figures := estateFigures(request, scope)
	require.Equal(t, Own("7"), figures[0].Value)
	require.Equal(t, 7, dashboardRowsBehind(t, request, figures[0].Href))

	alarms := figures[len(figures)-1]
	require.Equal(t, Own("3"), alarms.Value)
	require.Equal(t, dashTabAlarms, testAddress(t, alarms.Href).Tab)
}

// TestDashboardGroupCountsOnlyItsDevices checks the group node dashboard.
//
// VALIDATES: the Devices donut of the node site=lon totals its three
// devices, each segment opens the node's own devices table and counts its
// rows, and the Group card names the label that defines the node.
// PREVENTS: a group dashboard that counts the whole estate.
func TestDashboardGroupCountsOnlyItsDevices(t *testing.T) {
	request := dashboardRequest(t, newDashboardSource(), pathDashboardGroup)
	scope := dashboardScopeFor(t, request)

	devices := devicesCardView(scope, CardView{Title: titleDevices})
	require.Equal(t, 3, DonutTotal(devices.Donuts[0].Segments))
	for _, segment := range devices.Donuts[0].Segments {
		require.Equal(t, ObjectGroup, testAddress(t, segment.Href).Kind, "the segment %q opens the node's table", segment.Word)
	}
	requireSegmentsEqualTheirRows(t, request, devices)

	group := groupCardView(request, scope, CardView{Title: "Group"})
	require.Equal(t, []TagView{{Key: "site", Value: Own("lon")}}, group.Labels)
	require.Equal(t, Own("3"), group.Figures[0].Value)
}

// TestDashboardEmptyAlarmsShowGoodNews checks the Alarms card of a node
// with no open alarm.
//
// VALIDATES: the card lists no row, counts zero beside its title and draws
// the good-news state.
// PREVENTS: an empty card that reads as a failure.
func TestDashboardEmptyAlarmsShowGoodNews(t *testing.T) {
	request := dashboardRequest(t, newDashboardSource(), "/fleet/group/site=lon/role=edge/dashboard/")
	scope := dashboardScopeFor(t, request)

	view := alarmsCardView(request, scope, CardView{Title: titleAlarms})
	require.Empty(t, view.List.Rows)
	require.Zero(t, view.Card.Count)

	var page bytes.Buffer
	require.NoError(t, dashboardAlarms(view).Render(context.Background(), &page))
	require.Contains(t, page.String(), "No open alarms.")
}

// TestDashboardEstatePageRendersEveryCard checks the estate dashboard at its
// real entry point.
//
// VALIDATES: /fleet/ answers 200 with a slot for every registered card of
// the estate, in registration order, and the range selector.
// PREVENTS: a card registered but never drawn.
func TestDashboardEstatePageRendersEveryCard(t *testing.T) {
	answer := getFleet(t, dashboardHandler(newDashboardSource()), pathEstate)
	require.Equal(t, http.StatusOK, answer.Code)

	body := answer.Body.String()
	require.Contains(t, body, `aria-label="Chart range"`)

	last := -1
	for _, card := range dashboardCards.of(ObjectEstate) {
		at := strings.Index(body, `id="`+dashboardSlotPrefix+card.Name+`"`)
		require.Greater(t, at, last, "the card %s is drawn after the one before it", card.Name)
		last = at
	}

	allOffline := func() everyPart {
		devs := testDevices()
		for i := range devs {
			devs[i].Connection = Connection{
				EverConnected: true,
				LastSeen:      testNow.Add(-10 * time.Minute),
			}
			devs[i].Latest = LatestSample{}
		}
		return newSampledSource(devs...)
	}

	t.Run("every device offline on estate", func(t *testing.T) {
		rec := getFleet(t, dashboardHandler(allOffline()), pathEstate)
		require.Equal(t, http.StatusOK, rec.Code)
		page := rec.Body.String()
		require.NotContains(t, page, "fleet-hero--failed")
		prev := -1
		for _, card := range dashboardCards.of(ObjectEstate) {
			at := strings.Index(page, `id="`+dashboardSlotPrefix+card.Name+`"`)
			require.Greater(t, at, prev, "card %s drawn in order", card.Name)
			prev = at
		}
		assert.Contains(t, page, `Offline</span> <span class="fleet-legend-count">7`)
		assert.Contains(t, page, wordNotReported)
	})

	t.Run("every device offline on group node", func(t *testing.T) {
		rec := getFleet(t, dashboardHandler(allOffline()), pathDashboardGroup)
		require.Equal(t, http.StatusOK, rec.Code)
		page := rec.Body.String()
		require.NotContains(t, page, "fleet-hero--failed")
		prev := -1
		for _, card := range dashboardCards.of(ObjectGroup) {
			at := strings.Index(page, `id="`+dashboardSlotPrefix+card.Name+`"`)
			require.Greater(t, at, prev, "card %s drawn in order", card.Name)
			prev = at
		}
		assert.Contains(t, page, `Offline</span> <span class="fleet-legend-count">3`)
		assert.Contains(t, page, wordNotReported)
	})
}

// TestDashboardFailingCardKeepsThePage checks one card's failure.
//
// VALIDATES: AC-5: when the rollouts cannot be read, the estate dashboard
// still answers 200, the Rollouts card shows the failed state with a retry
// of that card alone, and the Devices card renders its donut.
// PREVENTS: one failing source blanking the whole dashboard.
func TestDashboardFailingCardKeepsThePage(t *testing.T) {
	source := newDashboardSource()
	source.rolloutsErr = opererr.New("The rollouts could not be read.", "The rollout store did not answer.", "ze show fleet rollouts")

	answer := getFleet(t, dashboardHandler(source), pathEstate)
	require.Equal(t, http.StatusOK, answer.Code)

	body := answer.Body.String()
	_, rollouts, found := strings.Cut(body, `id="`+dashboardSlotPrefix+cardRollouts+`"`)
	require.True(t, found, "the page carries the rollouts card")
	require.Contains(t, rollouts, "The rollouts could not be read.")
	require.Contains(t, rollouts, "fleet-hero--failed")
	require.Contains(t, rollouts, "Retry this card")
	require.Contains(t, rollouts, `hx-get="/fleet/fragment/`+fragmentDashboardCard+`/estate/dashboard/?item=`+cardRollouts+`"`)

	_, devices, found := strings.Cut(body, `id="`+dashboardSlotPrefix+cardDevices+`"`)
	require.True(t, found, "the page carries the devices card")
	devicesCard, _, found := strings.Cut(devices, `id="`+dashboardSlotPrefix+cardConfiguration+`"`)
	require.True(t, found, "the configuration card follows the devices card")
	require.Contains(t, devicesCard, "fleet-legend")
}

// TestDashboardCardFragmentAnswersOneCard checks a card fetched alone.
//
// VALIDATES: the card fragment answers the card in its slot, and a card the
// dashboard does not have answers the not-found state under 200.
// PREVENTS: a retry that fetches nothing.
func TestDashboardCardFragmentAnswersOneCard(t *testing.T) {
	fragments := http.HandlerFunc(dashboardHandler(newDashboardSource()).serveFragment)
	base := "/fleet/fragment/" + fragmentDashboardCard + "/estate/dashboard/?item="

	answer := getFleet(t, fragments, base+cardDevices)
	require.Equal(t, http.StatusOK, answer.Code)
	require.Contains(t, answer.Body.String(), `id="`+dashboardSlotPrefix+cardDevices+`"`)

	missing := getFleet(t, fragments, base+"no-such-card")
	require.Equal(t, http.StatusOK, missing.Code)
	require.Contains(t, missing.Body.String(), "no-such-card")
}

// TestDashboardCardFragmentAnswersTheOfflineState checks the slot of the
// offline state fetched alone.
//
// VALIDATES: the address the offline state carries answers that state while the
// device is offline, and names no card of a connected device.
// PREVENTS: a page that carries an address the interface refuses.
func TestDashboardCardFragmentAnswersTheOfflineState(t *testing.T) {
	fragments := http.HandlerFunc(dashboardHandler(newDashboardSource()).serveFragment)
	slot := `id="` + dashboardSlotPrefix + dashboardOfflineName + `"`
	address := func(device string) string {
		return "/fleet/fragment/" + fragmentDashboardCard + "/device/" + device + "/dashboard/?item=" + dashboardOfflineName
	}

	offline := getFleet(t, fragments, address(coreAms01))
	require.Equal(t, http.StatusOK, offline.Code)
	require.Contains(t, offline.Body.String(), slot)

	connected := getFleet(t, fragments, address(rsAms01))
	require.Equal(t, http.StatusOK, connected.Code)
	require.NotContains(t, connected.Body.String(), slot)
	require.Contains(t, connected.Body.String(), "This dashboard has no card named")
}

// TestDashboardOfflineDeviceShowsTheOfflineState checks AC-6.
//
// VALIDATES: the dashboard of the offline core-ams-01 shows Quick info, the
// offline state naming when it was last seen, and the four charts, and
// none of its live cards.
// PREVENTS: an offline device's last values shown as current.
func TestDashboardOfflineDeviceShowsTheOfflineState(t *testing.T) {
	answer := getFleet(t, dashboardHandler(newDashboardSource()), pathDashboardOffline)
	require.Equal(t, http.StatusOK, answer.Code)

	body := answer.Body.String()
	require.Contains(t, body, `id="`+dashboardSlotPrefix+cardQuickInfo+`"`)
	require.Contains(t, body, `id="`+dashboardSlotPrefix+dashboardOfflineName+`"`)
	require.Contains(t, body, "fleet-hero--offline")
	require.Contains(t, body, coreAms01+" is offline.")
	require.Contains(t, body, "6 days ago")

	for _, card := range dashboardCards.of(ObjectDevice) {
		slot := `id="` + dashboardSlotPrefix + card.Name + `"`
		if card.Live {
			require.NotContains(t, body, slot, "the live card %s is left out", card.Name)
			continue
		}
		require.Contains(t, body, slot, "the card %s stays", card.Name)
	}
}

// TestDashboardConnectedDeviceShowsItsLiveCards checks the device dashboard
// of a diverged, connected device.
//
// VALIDATES: every card of the device dashboard is drawn, the Configuration
// card carries the divergence callout with the count of changes, and no
// offline state is drawn.
// PREVENTS: the offline rule hiding the cards of a connected device.
func TestDashboardConnectedDeviceShowsItsLiveCards(t *testing.T) {
	answer := getFleet(t, dashboardHandler(newDashboardSource()), "/fleet/device/"+rsAms01+"/dashboard/")
	require.Equal(t, http.StatusOK, answer.Code)

	body := answer.Body.String()
	for _, card := range dashboardCards.of(ObjectDevice) {
		require.Contains(t, body, `id="`+dashboardSlotPrefix+card.Name+`"`)
	}
	require.NotContains(t, body, `id="`+dashboardSlotPrefix+dashboardOfflineName+`"`)
	require.Contains(t, body, "3 changes")
}

// dashboardChartAnswer asks the chart fragment for target and decodes it,
// once as the documented keys and once as the typed answer.
func dashboardChartAnswer(t *testing.T, target string) (map[string]json.RawMessage, chartData) {
	t.Helper()

	fragments := http.HandlerFunc(dashboardHandler(newDashboardSource()).serveFragment)
	answer := getFleet(t, fragments, target)
	require.Equal(t, http.StatusOK, answer.Code)

	var keys map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(answer.Body.Bytes(), &keys), "the chart answers JSON: %s", answer.Body.String())

	var data chartData
	require.NoError(t, json.Unmarshal(answer.Body.Bytes(), &data))

	return keys, data
}

// TestDashboardChartAnswersTheDocumentedShape checks the traffic chart of
// the estate over the default day.
//
// VALIDATES: the answer holds the keys the head of fleet-chart.js documents,
// two series named as the legend names them, one value per timestamp, a
// null where the history has its hole and a value either side of it.
// PREVENTS: AC-7 broken: a period with no sample joined by a line.
func TestDashboardChartAnswersTheDocumentedShape(t *testing.T) {
	keys, data := dashboardChartAnswer(t, pathChartEstate+"?item="+chartTraffic)

	for _, key := range []string{"unit", "timestamps", "series", "empty", "refresh"} {
		require.Contains(t, keys, key)
	}
	require.False(t, data.Empty)
	require.Equal(t, metricUnitRate, data.Unit)
	require.LessOrEqual(t, len(data.Timestamps), dashboardChartBudget)
	require.Len(t, data.Series, 2)
	require.Equal(t, MetricTrafficIn.String(), data.Series[0].Name)
	require.Equal(t, MetricTrafficOut.String(), data.Series[1].Name)

	inHole := dashboardTimestampIndex(t, data, testNow.Add(-(dashboardGapFrom+dashboardGapTo)/2))
	beforeHole := dashboardTimestampIndex(t, data, testNow.Add(-4*time.Hour))
	for _, series := range data.Series {
		require.Len(t, series.Average, len(data.Timestamps))
		require.Nil(t, series.Average[inHole], "the hole is a null")
		require.NotNil(t, series.Average[beforeHole], "a sampled period holds a value")
	}
	require.Contains(t, string(keys["series"]), "null")
}

// dashboardTimestampIndex answers the index of the period that holds at.
func dashboardTimestampIndex(t *testing.T, data chartData, at time.Time) int {
	t.Helper()

	found := -1
	for index, stamp := range data.Timestamps {
		if stamp <= at.Unix() {
			found = index
		}
	}
	require.GreaterOrEqual(t, found, 0, "a period holds %s", at)

	return found
}

// TestDashboardChartHonoursTheRange checks the range parameter.
//
// VALIDATES: AC-4 at the data: the chart's first period starts one hour,
// one day or one week before the hub's clock as the address's range says,
// and the default is the day.
// PREVENTS: a range selector whose charts keep the old period.
func TestDashboardChartHonoursTheRange(t *testing.T) {
	cases := []struct {
		query string
		span  time.Duration
	}{
		{"&range=hour", time.Hour},
		{"", 24 * time.Hour},
		{"&range=week", 7 * 24 * time.Hour},
	}
	for _, each := range cases {
		_, data := dashboardChartAnswer(t, pathChartEstate+"?item="+chartDevicesReporting+each.query)
		require.NotEmpty(t, data.Timestamps)
		require.Equal(t, testNow.Add(-each.span).Unix(), data.Timestamps[0], "the range %q", each.query)
		require.LessOrEqual(t, len(data.Timestamps), dashboardChartBudget)
	}
}

// TestDashboardChartWithoutSamples checks a device that never reported.
//
// VALIDATES: the chart answers empty, the "No samples" message and when the
// first sample is expected, with no line.
// PREVENTS: an empty history drawn as a flat line at zero.
func TestDashboardChartWithoutSamples(t *testing.T) {
	_, data := dashboardChartAnswer(t, "/fleet/fragment/"+fragmentDashboardChart+"/device/"+cpe0200+"/dashboard/?item="+chartCPU)

	require.True(t, data.Empty)
	require.Equal(t, chartNoSamples, data.Message)
	require.Equal(t, "The first is expected at 12:05 UTC", data.Expected)
	require.Empty(t, data.Series)
}

// TestDashboardChartWithoutSamplesInThePeriod asks for the charts of devices
// that reported a sample, over a period that holds none of them, and of a device
// whose last sample the hub cannot tell.
//
// VALIDATES: the message says that the period holds no sample, and no first
// sample is expected.
// PREVENTS: "No samples have been reported yet" on a device that reported before
// the period, or on one nobody can tell that about.
func TestDashboardChartWithoutSamplesInThePeriod(t *testing.T) {
	device := "/fleet/fragment/" + fragmentDashboardChart + "/device/"
	query := "/dashboard/?item=" + chartCPU

	for _, tc := range []struct {
		name    string
		address string
		untold  bool
	}{
		{name: "an estate that reported", address: pathChartEstate + "?item=" + chartTraffic},
		{name: "a device that reported", address: device + edgeLon01 + query},
		{name: "a hub without the latest samples", address: device + cpe0200 + query, untold: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parts := partsOf(newDashboardSource())
			parts.HistoryPart = &recordingSetHistory{}
			if tc.untold {
				parts.LatestSamplePart = nil
			}
			recorder := getFleet(t, NewRoutes(parts, "insecure"), tc.address)
			require.Equal(t, http.StatusOK, recorder.Code)

			var data chartData
			require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &data))
			require.True(t, data.Empty)
			require.Equal(t, "No samples were reported in this period", data.Message)
			require.Empty(t, data.Expected)
			require.False(t, data.Failed)
			require.Zero(t, data.Retry)
			require.Equal(t, 60, data.Refresh, "the chart asks again")
		})
	}
}

// TestDashboardRangeSelectorMarksTheCurrentRange checks the range links.
//
// VALIDATES: the selector lists hour, day and week, marks the address's
// range, and every chart card's data address and subtitle carry it.
// PREVENTS: charts beside each other showing different periods.
func TestDashboardRangeSelectorMarksTheCurrentRange(t *testing.T) {
	request := dashboardRequest(t, newDashboardSource(), pathEstate+"?range=week")

	view := dashboardView(request)
	require.Len(t, view.Ranges, 3)
	for index, chartRange := range ChartRanges() {
		require.Equal(t, chartRange == ChartRangeWeek, view.Ranges[index].Current)
		require.Equal(t, chartRange, testAddress(t, view.Ranges[index].Href).View.Range)
	}

	chart, held := lookupChart(chartTraffic)
	require.True(t, held)
	card := chartCardView(request, chart, &dashboardScope{}, CardView{Title: "Traffic"})
	require.Equal(t, "Last week", card.Period)
	require.Contains(t, card.URL, "range=week")
	require.Equal(t, []ChartSeriesView{{Name: "Traffic in", Color: 1, Maximum: true}, {Name: "Traffic out", Color: 3, Maximum: true}}, card.Series)
}

// TestDashboardBusiestRanksByTheAddressChoice checks Busiest devices.
//
// VALIDATES: the sort parameter chooses the metric, the busiest device of
// that metric comes first and its choice is marked; an unknown metric is
// refused with the ranking error.
// PREVENTS: a ranking choice that the address does not reproduce.
func TestDashboardBusiestRanksByTheAddressChoice(t *testing.T) {
	request := dashboardRequest(t, newDashboardSource(), pathEstate+"?sort=memory")
	scope := dashboardScopeFor(t, request)

	view, err := busiestCardView(request, scope, CardView{Title: titleBusiest})
	require.NoError(t, err)
	require.Equal(t, edgeLon02, view.Rows[0].Device)
	require.Equal(t, OwnNumber(91), view.Rows[0].Bar.Percent)
	for _, choice := range view.Choices {
		require.Equal(t, choice.Label == MetricMemory.String(), choice.Current)
	}

	refused := dashboardRequest(t, newDashboardSource(), pathEstate+"?sort=bogus")
	_, err = busiestCardView(refused, dashboardScopeFor(t, refused), CardView{Title: titleBusiest})
	require.ErrorIs(t, err, ErrRankRefused)
}

// TestDashboardChartRefusalsNameTheirFix asks for a chart no chart
// registered.
//
// VALIDATES: the chart's message holds the problem, why and fix.
// PREVENTS: a chart message that names the problem and not what to do.
func TestDashboardChartRefusalsNameTheirFix(t *testing.T) {
	unknown := chartAnswer(t.Context(), nil, "nosuchchart")
	assert.True(t, unknown.Empty)
	assert.Contains(t, unknown.Message, `"nosuchchart"`)
	assert.Contains(t, unknown.Message, "Fix: reload the page")

	failed := chartFailed(ErrDeadline)
	assert.Contains(t, failed.Message, "Fix: ze show doctor")
}

type bucketSeriesHistory struct {
	series Series
}

func (h bucketSeriesHistory) DeviceSeries(_ context.Context, _ string, _ Metric, _ TimeSpan, _ int) (Series, error) {
	return h.series, nil
}

func (h bucketSeriesHistory) SetSeries(_ context.Context, _ DeviceSet, _ Metric, _ TimeSpan, _ int) (Series, error) {
	return h.series, nil
}

func (h bucketSeriesHistory) HistoryUsage(context.Context) (HistoryUsage, error) {
	return HistoryUsage{}, nil
}

// TestDashboardChartAnswersBuckets verifies AC-10/AC-23 bucket mapping.
//
// VALIDATES: chartAnswer maps pre-reduced Buckets directly (Ends, nullable
// Maximum when HasMaximum is false, and Whole/Part/Missing set counts).
// PREVENTS: chartAnswer re-reducing buckets or fabricating a maximum on a
// partial set period.
func TestDashboardChartAnswersBuckets(t *testing.T) {
	source := newDashboardSource()
	part := bucketSeriesHistory{
		series: Series{
			Metric:   MetricTrafficIn,
			Interval: 5 * time.Minute,
			Buckets: []Bucket{
				{
					At: testNow.Add(-10 * time.Minute), End: testNow.Add(-5 * time.Minute),
					HasAverage: true, Average: 300, HasMaximum: true, Maximum: 350,
					Whole: 3, Part: 0, Missing: 0,
				},
				{
					At: testNow.Add(-5 * time.Minute), End: testNow,
					HasAverage: true, Average: 250, HasMaximum: false,
					Whole: 2, Part: 1, Missing: 0,
				},
			},
		},
	}
	parts := partsOf(source)
	parts.HistoryPart = part
	fragments := http.HandlerFunc((&fleetHandler{source: parts, pages: &registeredPages}).serveFragment)
	answer := getFleet(t, fragments, pathChartEstate+"?item="+chartTraffic)
	require.Equal(t, http.StatusOK, answer.Code)

	var data chartData
	require.NoError(t, json.Unmarshal(answer.Body.Bytes(), &data))

	require.False(t, data.Empty)
	require.Equal(t, []int64{testNow.Add(-10 * time.Minute).Unix(), testNow.Add(-5 * time.Minute).Unix()}, data.Timestamps)
	require.Equal(t, []int64{testNow.Add(-5 * time.Minute).Unix(), testNow.Unix()}, data.Ends)
	require.Len(t, data.Series, 2)
	require.Equal(t, []int{3, 2}, data.Series[0].Whole)
	require.Equal(t, []int{0, 1}, data.Series[0].Part)
	require.Equal(t, []int{0, 0}, data.Series[0].Missing)
	require.NotNil(t, data.Series[0].Maximum[0])
	require.InDelta(t, 350, *data.Series[0].Maximum[0], 0)
	require.Nil(t, data.Series[0].Maximum[1], "partial period has no maximum")
}

type failingHistoryPart struct {
	err error
}

func (f failingHistoryPart) DeviceSeries(context.Context, string, Metric, TimeSpan, int) (Series, error) {
	return Series{}, f.err
}

func (f failingHistoryPart) SetSeries(context.Context, DeviceSet, Metric, TimeSpan, int) (Series, error) {
	return Series{}, f.err
}

func (f failingHistoryPart) HistoryUsage(context.Context) (HistoryUsage, error) {
	return HistoryUsage{}, f.err
}

// TestChartAnswerNamesTheMissingPart proves AC-22 for the dashboard-chart data
// fragment across estate, group node, and device scopes.
//
// VALIDATES: every chart of estate, group, and device scopes answers HTTP 200
// JSON naming "Not available on this hub yet." when HistoryPart is absent and
// the error with its fix when HistoryPart fails, with empty Series, empty
// Expected, and without "No samples have been reported yet". Also verifies
// chart cards emit no data-chart-url when HistoryPart is absent and a working
// part with no samples still answers chartNoSamples.
// PREVENTS: missing or failing history parts pretending no samples were sent.
func TestChartAnswerNamesTheMissingPart(t *testing.T) {
	chartAddresses := []string{
		pathChartEstate + "?item=" + chartDevicesReporting,
		pathChartEstate + "?item=" + chartTraffic,
		"/fleet/fragment/" + fragmentDashboardChart + "/group/site=lon/dashboard/?item=" + chartDevicesReporting,
		"/fleet/fragment/" + fragmentDashboardChart + "/group/site=lon/dashboard/?item=" + chartTraffic,
		"/fleet/fragment/" + fragmentDashboardChart + "/device/" + edgeLon01 + "/dashboard/?item=" + chartCPU,
		"/fleet/fragment/" + fragmentDashboardChart + "/device/" + edgeLon01 + "/dashboard/?item=" + chartMemory,
		"/fleet/fragment/" + fragmentDashboardChart + "/device/" + edgeLon01 + "/dashboard/?item=" + chartTraffic,
		"/fleet/fragment/" + fragmentDashboardChart + "/device/" + edgeLon01 + "/dashboard/?item=" + chartLoad,
	}

	assertMissingAnswers := func(t *testing.T, part HistoryPart, wantFragments []string) {
		t.Helper()
		parts := partsOf(newDashboardSource())
		parts.HistoryPart = part
		handler := newFleetHandler(parts)
		fragments := http.HandlerFunc(handler.serveFragment)

		for _, address := range chartAddresses {
			recorder := getFleet(t, fragments, address)
			require.Equal(t, http.StatusOK, recorder.Code, address)
			require.Equal(t, "application/json", recorder.Header().Get("Content-Type"), address)
			body := recorder.Body.String()
			assert.NotContains(t, body, chartNoSamples, address)

			var data chartData
			require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &data), address)
			assert.True(t, data.Empty, address)
			assert.Empty(t, data.Expected, address)
			assert.Empty(t, data.Series, address)
			for _, want := range wantFragments {
				assert.Contains(t, data.Message, want, address)
			}
		}
	}

	t.Run("history part absent", func(t *testing.T) {
		assertMissingAnswers(t, nil, []string{wordNotAvailable})

		parts := partsOf(newDashboardSource())
		parts.HistoryPart = nil
		routes := NewRoutes(parts, "insecure")
		for _, pageAddr := range []string{pathEstate, pathDashboardGroup, "/fleet/device/" + edgeLon01 + "/dashboard/"} {
			recorder := getFleet(t, routes, pageAddr)
			require.Equal(t, http.StatusOK, recorder.Code, pageAddr)
			body := recorder.Body.String()
			assert.Contains(t, body, "fleet-not-available-history", pageAddr)
			assert.Contains(t, body, wordNotAvailable, pageAddr)
			assert.NotContains(t, body, "data-chart-url", pageAddr)
		}
	})

	t.Run("history part failing", func(t *testing.T) {
		assertMissingAnswers(t, failingHistoryPart{err: ErrDeadline}, []string{"Fix: ze show doctor"})
	})

	t.Run("history part answers with no sample", func(t *testing.T) {
		_, data := dashboardChartAnswer(t, "/fleet/fragment/"+fragmentDashboardChart+"/device/"+cpe0200+"/dashboard/?item="+chartCPU)
		assert.True(t, data.Empty)
		assert.Equal(t, chartNoSamples, data.Message)
	})
}

// TestChartAnswerSaysThatItFailed asks for a chart while its part fails, is
// busy, is missing and holds no sample.
//
// VALIDATES: AC-5: the answer of a part that failed is marked failed, which is
// what makes the card offer its retry, and the card carries that retry, hidden
// until the script shows it.
// PREVENTS: a failed chart that reads as one with no sample and offers nothing,
// and a retry on a state that asking again does not change.
func TestChartAnswerSaysThatItFailed(t *testing.T) {
	answer := func(t *testing.T, part HistoryPart, item string) chartData {
		t.Helper()
		parts := partsOf(newDashboardSource())
		parts.HistoryPart = part
		recorder := getFleet(t, NewRoutes(parts, "insecure"), pathChartEstate+"?item="+item)
		require.Equal(t, http.StatusOK, recorder.Code)

		var data chartData
		require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &data))
		require.True(t, data.Empty)

		return data
	}

	assert.True(t, answer(t, failingHistoryPart{err: ErrDeadline}, chartTraffic).Failed)

	busy := answer(t, failingHistoryPart{err: ErrHistoryBusy}, chartTraffic)
	assert.False(t, busy.Failed)
	assert.Positive(t, busy.Retry, "a busy hub names its own retry")

	assert.False(t, answer(t, nil, chartTraffic).Failed, "a part this hub does not have")
	assert.False(t, answer(t, &recordingSetHistory{}, chartTraffic).Failed, "no sample yet")
	assert.False(t, answer(t, &recordingSetHistory{}, "no-such-chart").Failed, "a chart nobody draws")

	var card bytes.Buffer
	require.NoError(t, ChartCard(ChartCardView{Card: CardView{Title: "CPU"}, URL: "/chart"}).Render(t.Context(), &card))
	assert.Contains(t, card.String(), `data-chart-retry="true" hidden`)
	assert.Contains(t, card.String(), retryCardLabel)
}

type recordedSetCall struct {
	set    DeviceSet
	metric Metric
}

type recordingSetHistory struct {
	calls []recordedSetCall
}

func (h *recordingSetHistory) DeviceSeries(context.Context, string, Metric, TimeSpan, int) (Series, error) {
	return Series{Interval: time.Minute}, nil
}

func (h *recordingSetHistory) SetSeries(_ context.Context, set DeviceSet, metric Metric, _ TimeSpan, _ int) (Series, error) {
	h.calls = append(h.calls, recordedSetCall{set: set, metric: metric})
	return Series{Interval: time.Minute}, nil
}

func (h *recordingSetHistory) HistoryUsage(context.Context) (HistoryUsage, error) {
	return HistoryUsage{}, nil
}

// TestDashboardChartsOfAGroupNode checks AC-9, AC-10, AC-13, and AC-14 on
// group node dashboards: selectable nodes build DeviceSet queries with info
// marks and "of N declared", unchartable nodes show their reason without
// sending any history query, absent tree parts hold their state without a query,
// and ErrHistoryBusy carries the retry delay in chart JSON.
func TestDashboardChartsOfAGroupNode(t *testing.T) {
	t.Run("selectable group nodes query exact DeviceSet", func(t *testing.T) {
		for _, tc := range []struct {
			name        string
			groupSeg    string
			wantSet     DeviceSet
			wantInitial string
		}{
			{
				name:        "label value",
				groupSeg:    "site=lon",
				wantSet:     DeviceSet{Labels: []Label{{Key: "site", Value: "lon"}}},
				wantInitial: "of 3 declared",
			},
			{
				name:        "missing label",
				groupSeg:    "site",
				wantSet:     DeviceSet{LabelsAbsent: []string{"site"}},
				wantInitial: "of 2 declared",
			},
			{
				name:        "software version",
				groupSeg:    "version=1.4.2",
				wantSet:     DeviceSet{Version: "1.4.2"},
				wantInitial: "of 3 declared",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				hist := &recordingSetHistory{}
				parts := partsOf(newDashboardSource())
				parts.HistoryPart = hist
				routes := NewRoutes(parts, "insecure")

				pageAddr := "/fleet/group/" + tc.groupSeg + "/dashboard/"
				rec := getFleet(t, routes, pageAddr)
				require.Equal(t, http.StatusOK, rec.Code)
				body := rec.Body.String()
				assert.Contains(t, body, "fleet-info-mark")
				assert.Contains(t, body, tc.wantInitial)
				assert.Contains(t, body, "data-chart-url")
				assert.Empty(t, hist.calls)

				fragAddr := "/fleet/fragment/" + fragmentDashboardChart + "/group/" + tc.groupSeg + "/dashboard/?item=" + chartTraffic
				fragRec := getFleet(t, routes, fragAddr)
				require.Equal(t, http.StatusOK, fragRec.Code)
				require.Len(t, hist.calls, 2)
				assert.Equal(t, tc.wantSet, hist.calls[0].set)
				assert.Equal(t, MetricTrafficIn, hist.calls[0].metric)
				assert.Equal(t, MetricTrafficOut, hist.calls[1].metric)
			})
		}
	})

	t.Run("unchartable group nodes explain why and send no query", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			groupSeg string
			wantText string
		}{
			{
				name:     "state node",
				groupSeg: "state=degraded",
				wantText: "The hub cannot chart devices chosen by state.",
			},
			{
				name:     "configuration group node",
				groupSeg: "group=edge",
				wantText: "The hub cannot chart devices chosen by group.",
			},
			{
				name:     "missing version node",
				groupSeg: "version",
				wantText: "The hub cannot chart devices chosen by a missing version.",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				hist := &recordingSetHistory{}
				parts := partsOf(newDashboardSource())
				parts.HistoryPart = hist
				routes := NewRoutes(parts, "insecure")

				pageAddr := "/fleet/group/" + tc.groupSeg + "/dashboard/"
				rec := getFleet(t, routes, pageAddr)
				require.Equal(t, http.StatusOK, rec.Code)
				body := rec.Body.String()
				assert.Contains(t, body, tc.wantText)
				assert.NotContains(t, body, "data-chart-url")
				assert.Empty(t, hist.calls)

				fragAddr := "/fleet/fragment/" + fragmentDashboardChart + "/group/" + tc.groupSeg + "/dashboard/?item=" + chartTraffic
				fragRec := getFleet(t, routes, fragAddr)
				require.Equal(t, http.StatusOK, fragRec.Code)
				var data chartData
				require.NoError(t, json.Unmarshal(fragRec.Body.Bytes(), &data))
				assert.True(t, data.Empty)
				assert.Equal(t, tc.wantText, data.Message)
				assert.Empty(t, hist.calls)
			})
		}
	})

	t.Run("absent level part holds its state and sends no history query", func(t *testing.T) {
		hist := &recordingSetHistory{}
		parts := partsOf(newDashboardSource())
		parts.HistoryPart = hist
		parts.InventoryHealthPart = nil
		routes := NewRoutes(parts, "insecure")

		for _, tc := range []struct {
			name     string
			groupSeg string
			wantMsg  string
		}{
			{
				name:     "missing level node",
				groupSeg: "version",
				wantMsg:  "not available on this hub yet",
			},
			{
				name:     "valued level node",
				groupSeg: "version=1.4.2",
				wantMsg:  "inventory and health, which are not available on this hub yet",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				pageAddr := "/fleet/group/" + tc.groupSeg + "/dashboard/"
				rec := getFleet(t, routes, pageAddr)
				require.Equal(t, http.StatusOK, rec.Code)
				body := rec.Body.String()
				assert.Contains(t, body, wordNotAvailable)
				assert.NotContains(t, body, "data-chart-url")
				assert.Empty(t, hist.calls)

				fragAddr := "/fleet/fragment/" + fragmentDashboardChart + "/group/" + tc.groupSeg + "/dashboard/?item=" + chartTraffic
				fragRec := getFleet(t, routes, fragAddr)
				require.Equal(t, http.StatusOK, fragRec.Code)
				var data chartData
				require.NoError(t, json.Unmarshal(fragRec.Body.Bytes(), &data))
				assert.True(t, data.Empty)
				assert.Contains(t, data.Message, tc.wantMsg)
				assert.Empty(t, hist.calls)
			})
		}
	})

	t.Run("busy history part answers retry delay", func(t *testing.T) {
		parts := partsOf(newDashboardSource())
		parts.HistoryPart = failingHistoryPart{
			err: opererr.Wrap(ErrHistoryBusy,
				fleet.SampleHistoryBusyProblem,
				"two set queries are running",
				"ask again in 10 seconds"),
		}
		routes := NewRoutes(parts, "insecure")

		fragRec := getFleet(t, routes, "/fleet/fragment/"+fragmentDashboardChart+"/estate/dashboard/?item="+chartTraffic)
		require.Equal(t, http.StatusOK, fragRec.Code)
		var data chartData
		require.NoError(t, json.Unmarshal(fragRec.Body.Bytes(), &data))
		assert.True(t, data.Empty)
		assert.Equal(t, fleet.SampleHistoryBusyRetrySeconds, data.Retry)
		assert.Contains(t, data.Message, fleet.SampleHistoryBusyProblem)
	})
}

type intervalHistoryPart struct {
	interval time.Duration
}

func (p intervalHistoryPart) DeviceSeries(context.Context, string, Metric, TimeSpan, int) (Series, error) {
	return Series{
		Interval: p.interval,
		Buckets:  []Bucket{{At: testNow.Add(-time.Minute), End: testNow, HasAverage: true, Average: 10}},
	}, nil
}

func (p intervalHistoryPart) SetSeries(context.Context, DeviceSet, Metric, TimeSpan, int) (Series, error) {
	return Series{
		Interval: p.interval,
		Buckets:  []Bucket{{At: testNow.Add(-time.Minute), End: testNow, HasAverage: true, Average: 10, Whole: 1}},
	}, nil
}

func (p intervalHistoryPart) HistoryUsage(context.Context) (HistoryUsage, error) {
	return HistoryUsage{}, nil
}

// TestDashboardChartRefreshFloorAndMaximum proves the refresh floor (60s when
// sampling is on, 0 when off, unchanged above 60s) and that Maximum is enabled
// for peak-carrying metrics and disabled for ratio/reporting metrics.
func TestDashboardChartRefreshFloorAndMaximum(t *testing.T) {
	for _, tc := range []struct {
		name     string
		interval time.Duration
		want     int
	}{
		{name: "1s clamps to 60s", interval: time.Second, want: 60},
		{name: "60s stays 60s", interval: 60 * time.Second, want: 60},
		{name: "3600s stays 3600s", interval: time.Hour, want: 3600},
		{name: "0s sampling off stays 0", interval: 0, want: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parts := partsOf(newDashboardSource())
			parts.HistoryPart = intervalHistoryPart{interval: tc.interval}
			routes := NewRoutes(parts, "insecure")

			rec := getFleet(t, routes, "/fleet/fragment/"+fragmentDashboardChart+"/estate/dashboard/?item="+chartTraffic)
			require.Equal(t, http.StatusOK, rec.Code)
			var data chartData
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &data))
			assert.Equal(t, tc.want, data.Refresh)
		})
	}

	estateReq := dashboardRequest(t, newDashboardSource(), pathEstate)
	estateScope := dashboardScopeFor(t, estateReq)

	trafficChart, ok := lookupChart(chartTraffic)
	require.True(t, ok)
	trafficCard := chartCardView(estateReq, trafficChart, estateScope, CardView{Title: "Traffic"})
	assert.Equal(t, []bool{true, true}, []bool{trafficCard.Series[0].Maximum, trafficCard.Series[1].Maximum})

	reportingChart, ok := lookupChart(chartDevicesReporting)
	require.True(t, ok)
	reportingCard := chartCardView(estateReq, reportingChart, estateScope, CardView{Title: "Devices reporting"})
	assert.False(t, reportingCard.Series[0].Maximum)

	deviceReq := dashboardRequest(t, newDashboardSource(), pathDevice)
	deviceScope := dashboardScopeFor(t, deviceReq)
	memoryChart, ok := lookupChart(chartMemory)
	require.True(t, ok)
	memoryCard := chartCardView(deviceReq, memoryChart, deviceScope, CardView{Title: "Memory"})
	assert.False(t, memoryCard.Series[0].Maximum)
}

// TestDashboardChartBusyCustomRetryAndTotalAttr proves data-chart-total on
// set-total charts (omitted on Devices reporting and single-device charts),
// custom busy retry delays via HistoryBusyRetryError, and gallery partial words.
func TestDashboardChartBusyCustomRetryAndTotalAttr(t *testing.T) {
	estateBody := getFleet(t, NewRoutes(partsOf(newDashboardSource()), "insecure"), pathEstate).Body.String()
	assert.Contains(t, estateBody, `data-chart-title="Traffic, estate total" data-chart-total`)
	assert.NotContains(t, estateBody, `data-chart-title="Devices reporting" data-chart-total`)

	groupBody := getFleet(t, NewRoutes(partsOf(newDashboardSource()), "insecure"), pathDashboardGroup).Body.String()
	assert.Contains(t, groupBody, `data-chart-title="Traffic, group total" data-chart-total`)

	deviceBody := getFleet(t, NewRoutes(partsOf(newDashboardSource()), "insecure"), pathDevice).Body.String()
	assert.NotContains(t, deviceBody, `data-chart-total`)

	t.Run("custom retry delay via HistoryBusyRetryError", func(t *testing.T) {
		parts := partsOf(newDashboardSource())
		parts.HistoryPart = failingHistoryPart{
			err: opererr.Wrap(HistoryBusyRetryError{Seconds: 3},
				fleet.SampleHistoryBusyProblem,
				"two set queries are running",
				"wait 3 seconds"),
		}
		rec := getFleet(t, NewRoutes(parts, "insecure"), "/fleet/fragment/"+fragmentDashboardChart+"/estate/dashboard/?item="+chartTraffic)
		require.Equal(t, http.StatusOK, rec.Code)
		var data chartData
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &data))
		assert.True(t, data.Empty)
		assert.Equal(t, 3, data.Retry)
	})

	t.Run("plain ErrHistoryBusy keeps default 10s retry", func(t *testing.T) {
		parts := partsOf(newDashboardSource())
		parts.HistoryPart = failingHistoryPart{
			err: opererr.Wrap(ErrHistoryBusy,
				fleet.SampleHistoryBusyProblem,
				"two set queries are running",
				"ask again in 10 seconds"),
		}
		rec := getFleet(t, NewRoutes(parts, "insecure"), "/fleet/fragment/"+fragmentDashboardChart+"/estate/dashboard/?item="+chartTraffic)
		require.Equal(t, http.StatusOK, rec.Code)
		var data chartData
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &data))
		assert.True(t, data.Empty)
		assert.Equal(t, fleet.SampleHistoryBusyRetrySeconds, data.Retry)
	})

	t.Run("gallery renders partial-period words", func(t *testing.T) {
		var rendered bytes.Buffer
		require.NoError(t, ComponentGallery(NewGalleryView()).Render(t.Context(), &rendered))
		html := rendered.String()
		assert.Contains(t, html, "Not every device reported")
		assert.Contains(t, html, "A total can then be lower than the real traffic.")
	})
}

type samplingOffHistoryPart struct {
	interval   time.Duration
	hasSamples bool
}

func (p samplingOffHistoryPart) DeviceSeries(_ context.Context, _ string, metric Metric, _ TimeSpan, _ int) (Series, error) {
	if !p.hasSamples {
		return Series{Metric: metric, Interval: p.interval}, nil
	}
	return Series{
		Metric:   metric,
		Interval: p.interval,
		Buckets:  []Bucket{{At: testNow.Add(-time.Minute), End: testNow, HasAverage: true, Average: 42}},
	}, nil
}

func (p samplingOffHistoryPart) SetSeries(_ context.Context, _ DeviceSet, metric Metric, _ TimeSpan, _ int) (Series, error) {
	if !p.hasSamples {
		return Series{Metric: metric, Interval: p.interval}, nil
	}
	return Series{
		Metric:   metric,
		Interval: p.interval,
		Buckets:  []Bucket{{At: testNow.Add(-time.Minute), End: testNow, HasAverage: true, Average: 42, Whole: 7}},
	}, nil
}

func (samplingOffHistoryPart) HistoryUsage(context.Context) (HistoryUsage, error) {
	return HistoryUsage{}, nil
}

func dashboardRequestWithInterval(t *testing.T, source everyPart, target string, tree *config.Tree) *PageRequest {
	t.Helper()

	request := dashboardRequest(t, source, target)
	request.viewer = &Viewer{
		accepted: func() *config.Tree { return tree },
	}
	return request
}

func treeWithHubInterval(seconds int) *config.Tree {
	tree := config.NewTree()
	bus := config.NewTree()
	hub := config.NewTree()
	history := config.NewTree()
	history.Set("interval", strconv.Itoa(seconds))
	hub.SetContainer("history", history)
	bus.SetContainer("hub", hub)
	tree.SetContainer("bus", bus)
	return tree
}

// TestLatestFigureShowsItsAge proves AC-3: latest figures are marked when
// older than three sample intervals or when the sample interval is 0 or
// unreadable, and negative clock skew renders as zero age.
func TestLatestFigureShowsItsAge(t *testing.T) {
	t.Run("SampleAge boundary against three intervals and clock skew", func(t *testing.T) {
		interval := 60 * time.Second

		below := testSample(10, 10)
		below.At = testNow.Add(-179 * time.Second)
		_, marked := SampleAge(&below, testNow, interval)
		assert.False(t, marked)

		at := testSample(10, 10)
		at.At = testNow.Add(-180 * time.Second)
		_, marked = SampleAge(&at, testNow, interval)
		assert.False(t, marked)

		above := testSample(10, 10)
		above.At = testNow.Add(-181 * time.Second)
		age, marked := SampleAge(&above, testNow, interval)
		assert.True(t, marked)
		assert.Equal(t, 181*time.Second, age)

		ahead := testSample(10, 10)
		ahead.At = testNow.Add(5 * time.Minute)
		age, marked = SampleAge(&ahead, testNow, 0)
		assert.True(t, marked)
		assert.Equal(t, time.Duration(0), age)
	})

	t.Run("device cards, Busiest devices, and Peers up render age marks", func(t *testing.T) {
		devs := testDevices()
		// edgeLon01: 4m old (marked at 60s), connected, has peer counts.
		devs[0].Latest.At = testNow.Add(-4 * time.Minute)
		// edgeLon02: at exact boundary 3m (180s, NOT marked at 60s).
		devs[1].Latest.At = testNow.Add(-3 * time.Minute)
		// coreLon01: 12m old (marked at 60s), connected, has peer counts.
		devs[2].Latest.At = testNow.Add(-12 * time.Minute)
		source := newSampledSource(devs...)

		tree60 := treeWithHubInterval(60)
		tree0 := treeWithHubInterval(0)

		// Device at boundary (3m at 60s) is unmarked.
		reqFresh := dashboardRequestWithInterval(t, source, "/fleet/device/"+edgeLon02+"/dashboard/", tree60)
		freshBody := renderDashboardBody(t, reqFresh)
		assert.NotContains(t, freshBody, "Reported ")

		// Device above boundary (4m at 60s) is marked across Peers, Interfaces, Memory, Storage.
		reqOld := dashboardRequestWithInterval(t, source, "/fleet/device/"+edgeLon01+"/dashboard/", tree60)
		oldBody := renderDashboardBody(t, reqOld)
		assert.Equal(t, 4, strings.Count(oldBody, "Reported 4 minutes ago"))

		// Interval 0 or unreadable nil tree marks even recent or clock-ahead samples with 0 age.
		skewDevs := testDevices()
		skewDevs[0].Latest.At = testNow.Add(-10 * time.Second)
		reqZero := dashboardRequestWithInterval(t, newSampledSource(skewDevs...), "/fleet/device/"+edgeLon01+"/dashboard/", tree0)
		zeroBody := renderDashboardBody(t, reqZero)
		assert.Equal(t, 4, strings.Count(zeroBody, "Reported 10 seconds ago"))

		skewDevs2 := testDevices()
		skewDevs2[0].Latest.At = testNow.Add(2 * time.Minute)
		sourceSkew := newSampledSource(skewDevs2...)
		reqNilTree := dashboardRequestWithInterval(t, sourceSkew, "/fleet/device/"+edgeLon01+"/dashboard/", nil)
		nilBody := renderDashboardBody(t, reqNilTree)
		assert.Equal(t, 4, strings.Count(nilBody, "Reported 0 seconds ago"))
		assert.NotContains(t, nilBody, "Reported -")

		// Estate dashboard: Peers up names 2 old readings (oldest 12 minutes ago) and Busiest marks 12m and 4m only.
		reqEstate := dashboardRequestWithInterval(t, source, pathEstate, tree60)
		estateBody := renderDashboardBody(t, reqEstate)
		assert.Contains(t, estateBody, "2 readings are old, oldest 12 minutes ago.")
		assert.Contains(t, estateBody, `<span class="fleet-dashboard-row-detail fleet-dashboard-row-age">12 minutes ago</span>`)
		assert.Contains(t, estateBody, `<span class="fleet-dashboard-row-detail fleet-dashboard-row-age">4 minutes ago</span>`)
		assert.NotContains(t, estateBody, `<span class="fleet-dashboard-row-detail fleet-dashboard-row-age">3 minutes ago</span>`)

		// Singular reading phrasing ("1 reading is old") and group node coverage.
		oneOldDevs := testDevices()
		oneOldDevs[0].Latest.At = testNow.Add(-5 * time.Minute)
		reqGroup := dashboardRequestWithInterval(t, newSampledSource(oneOldDevs...), pathDashboardGroup, tree60)
		groupBody := renderDashboardBody(t, reqGroup)
		assert.Contains(t, groupBody, "1 reading is old, oldest 5 minutes ago.")

		// Clock-ahead on interval 0 produces "oldest 0 seconds ago." (never negative).
		reqSkewEstate := dashboardRequestWithInterval(t, sourceSkew, pathEstate, tree0)
		skewEstateBody := renderDashboardBody(t, reqSkewEstate)
		assert.Contains(t, skewEstateBody, "oldest 0 seconds ago.")
		assert.Contains(t, skewEstateBody, `<span class="fleet-dashboard-row-detail fleet-dashboard-row-age">0 seconds ago</span>`)
	})
}

func renderDashboardBody(t *testing.T, req *PageRequest) string {
	t.Helper()

	comp, err := dashboardContent(t.Context(), req)
	require.NoError(t, err)
	return renderMarkup(t, comp)
}

// TestChartWithoutSamplesNamesTheSetting proves AC-19: a hub whose sample
// interval is 0 shows a message naming bus hub history interval with no
// expected time when no sample is held, while still drawing held samples.
func TestChartWithoutSamplesNamesTheSetting(t *testing.T) {
	t.Run("sampling off with no held samples names setting and omits expected", func(t *testing.T) {
		parts := partsOf(newDashboardSource())
		parts.HistoryPart = samplingOffHistoryPart{interval: 0, hasSamples: false}
		rec := getFleet(t, NewRoutes(parts, "insecure"), "/fleet/fragment/"+fragmentDashboardChart+"/estate/dashboard/?item="+chartTraffic)
		require.Equal(t, http.StatusOK, rec.Code)

		var data chartData
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &data))
		assert.True(t, data.Empty)
		assert.Contains(t, data.Message, "takes no samples")
		assert.Contains(t, data.Message, "bus hub history interval")
		assert.Empty(t, data.Expected)
		assert.Equal(t, 0, data.Refresh)
	})

	t.Run("sampling off with held samples still draws them", func(t *testing.T) {
		parts := partsOf(newDashboardSource())
		parts.HistoryPart = samplingOffHistoryPart{interval: 0, hasSamples: true}
		rec := getFleet(t, NewRoutes(parts, "insecure"), "/fleet/fragment/"+fragmentDashboardChart+"/estate/dashboard/?item="+chartTraffic)
		require.Equal(t, http.StatusOK, rec.Code)

		var data chartData
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &data))
		assert.False(t, data.Empty)
		assert.Len(t, data.Timestamps, 1)
		assert.Equal(t, 0, data.Refresh)
	})

	t.Run("sampling on with no sample ever keeps expected time", func(t *testing.T) {
		parts := partsOf(newDashboardSource())
		parts.HistoryPart = samplingOffHistoryPart{interval: 60 * time.Second, hasSamples: false}
		rec := getFleet(t, NewRoutes(parts, "insecure"), "/fleet/fragment/"+fragmentDashboardChart+"/device/"+cpe0200+"/dashboard/?item="+chartCPU)
		require.Equal(t, http.StatusOK, rec.Code)

		var data chartData
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &data))
		assert.True(t, data.Empty)
		assert.Equal(t, chartNoSamples, data.Message)
		assert.NotEmpty(t, data.Expected)
		assert.Equal(t, 60, data.Refresh)
	})
}

// TestDevicesCardCountsDegraded proves AC-1 and AC-8 for the Devices card and
// Quick info: connected degraded devices count in the Degraded segment linking
// to state:degraded, offline and diverged devices keep their last-reported
// health counts on "Last reported degraded: N" / "Last reported down: N"
// linking to health:degraded / health:down and in Quick info ("Last reported
// health"), and missing or failing InventoryHealthPart renders the part state
// instead of 0 or nothing.
func TestDevicesCardCountsDegraded(t *testing.T) {
	t.Run("connected, offline degraded, and diverged down devices", func(t *testing.T) {
		devs := testDevices()
		// Make offline coreAms01 (site=ams) last-reported degraded, and diverged rsAms01 (site=ams) last-reported down.
		devs[3].Health = []HealthComponent{{Name: "disk", State: HealthStateDegraded}}
		devs[4].Health = []HealthComponent{{Name: "bgp", State: HealthStateDown}}
		// Make connected coreLon01 healthy so only rsAms01 holds last-reported down.
		devs[2].Health = []HealthComponent{{Name: "bgp", State: HealthStateHealthy}}
		source := newSampledSource(devs...)

		estateReq := dashboardRequest(t, source, pathEstate)
		estateCard := mustCardMarkup(t, estateReq, cardDevices)
		// Segment Degraded holds only connected cpe0113 (1); total last-reported degraded is 2 (cpe0113 + coreAms01).
		assert.Contains(t, estateCard, `<span class="fleet-legend-word">Last reported degraded:</span>`)
		assert.Contains(t, estateCard, `health%3Adegraded`)
		assert.Contains(t, estateCard, `<span class="fleet-legend-word">Last reported down:</span>`)
		assert.Contains(t, estateCard, `health%3Adown`)
		estateScope := dashboardScopeFor(t, estateReq)
		estateDonut := devicesCardView(estateScope, CardView{Title: titleDevices})
		require.Len(t, estateDonut.Donuts[0].Notes, 2)
		assert.Equal(t, OwnNumber(2), estateDonut.Donuts[0].Notes[0].Count)
		assert.Equal(t, OwnNumber(1), estateDonut.Donuts[0].Notes[1].Count)
		requireSegmentsEqualTheirRows(t, estateReq, estateDonut)

		// Group node site=ams holds offline degraded coreAms01 and diverged down rsAms01.
		groupReq := dashboardRequest(t, source, "/fleet/group/site=ams/dashboard/")
		groupScope := dashboardScopeFor(t, groupReq)
		groupDonut := devicesCardView(groupScope, CardView{Title: titleDevices})
		require.Len(t, groupDonut.Donuts[0].Notes, 2)
		assert.Equal(t, OwnNumber(1), groupDonut.Donuts[0].Notes[0].Count)
		assert.Equal(t, OwnNumber(1), groupDonut.Donuts[0].Notes[1].Count)
		requireSegmentsEqualTheirRows(t, groupReq, groupDonut)

		// Connected degraded device (cpe0113): Quick info shows Degraded via State and omits "Last reported health".
		connectedQuick := mustCardMarkup(t, dashboardRequest(t, source, "/fleet/device/"+cpe0113+"/dashboard/"), cardQuickInfo)
		assert.Contains(t, connectedQuick, `<span class="fleet-state-word">Degraded</span>`)
		assert.NotContains(t, connectedQuick, "Last reported health")

		// Offline degraded device (coreAms01): Quick info shows Offline and "Last reported health: Degraded".
		offlineQuick := mustCardMarkup(t, dashboardRequest(t, source, "/fleet/device/"+coreAms01+"/dashboard/"), cardQuickInfo)
		assert.Contains(t, offlineQuick, `<span class="fleet-state-word">Offline</span>`)
		assert.Contains(t, offlineQuick, `<dt class="fleet-kv-label">Last reported health</dt><dd class="fleet-kv-value"><span class="fleet-state"><span class="fleet-state-mark fleet-tone--warning">`)
		assert.Contains(t, offlineQuick, `<span class="fleet-state-word">Degraded</span>`)

		// Diverged down device (rsAms01): Quick info shows Diverged and "Last reported health: Down".
		divergedQuick := mustCardMarkup(t, dashboardRequest(t, source, "/fleet/device/"+rsAms01+"/dashboard/"), cardQuickInfo)
		assert.Contains(t, divergedQuick, `<span class="fleet-state-word">Diverged</span>`)
		assert.Contains(t, divergedQuick, `<dt class="fleet-kv-label">Last reported health</dt><dd class="fleet-kv-value"><span class="fleet-state"><span class="fleet-state-mark fleet-tone--error">`)
		assert.Contains(t, divergedQuick, `<span class="fleet-state-word">Down</span>`)

		// Offline healthy device omits "Last reported health".
		devs[3].Health = []HealthComponent{{Name: "bgp", State: HealthStateHealthy}}
		healthyOfflineQuick := mustCardMarkup(t, dashboardRequest(t, newSampledSource(devs...), "/fleet/device/"+coreAms01+"/dashboard/"), cardQuickInfo)
		assert.NotContains(t, healthyOfflineQuick, "Last reported health")
	})

	t.Run("missing or failing inventory-health part shows part state on health lines and refuses health filter", func(t *testing.T) {
		for _, tc := range withoutInventory {
			t.Run(tc.name, func(t *testing.T) {
				parts := partsOf(newDashboardSource())
				parts.InventoryHealthPart = tc.part

				devicesCard := inventoryCard(t, parts, pathEstate, cardDevices)
				assert.Contains(t, sampledText(devicesCard), "Last reported degraded: "+tc.words)
				assert.Contains(t, sampledText(devicesCard), "Last reported down: "+tc.words)
				assert.NotContains(t, devicesCard, `health%3Adegraded`)
				assert.NotContains(t, devicesCard, `health%3Adown`)
				// 1 missing class in Unknown legend explanation + 2 in the last-reported health lines = 3.
				assert.Equal(t, 3, strings.Count(devicesCard, tc.class))

				offlineQuick := inventoryCard(t, parts, deviceTarget(coreAms01, TabDashboard), cardQuickInfo)
				assert.Contains(t, sampledText(offlineQuick), "Last reported health "+tc.words)

				divergedQuick := inventoryCard(t, parts, deviceTarget(rsAms01, TabDashboard), cardQuickInfo)
				assert.Contains(t, sampledText(divergedQuick), "Last reported health "+tc.words)

				page := bodyOver(t, parts, "/fleet/estate/devices/?q=health%3Adegraded")
				assert.Contains(t, page, wantInventory)
				assert.Contains(t, page, tc.words)
			})
		}
	})
}

func mustCardMarkup(t *testing.T, req *PageRequest, name string) string {
	t.Helper()

	card, err := dashboardCardFragment(t.Context(), req, name)
	require.NoError(t, err)
	return renderMarkup(t, card)
}

type mutableDashboardSource struct {
	*dashboardTestSource
	mu      sync.Mutex
	devices []Device
}

func newMutableDashboardSource() *mutableDashboardSource {
	src := &mutableDashboardSource{
		dashboardTestSource: newDashboardSource(),
		devices:             testDevices(),
	}
	src.facts = src.Devices
	return src
}

func (source *mutableDashboardSource) Devices(context.Context) ([]Device, error) {
	source.mu.Lock()
	defer source.mu.Unlock()

	return slices.Clone(source.devices), nil
}

// TestDashboardCardsFollowADeviceEvent proves AC-2 for the Devices card,
// Needs attention card, and estate tree: when a device diverges, its event
// marks the tree and content regions stale on the estate stream, and fetching
// those two fragments answers the updated counts and device state.
func TestDashboardCardsFollowADeviceEvent(t *testing.T) {
	source := newMutableDashboardSource()
	parts := partsOf(source)
	routes := NewRoutes(parts, "insecure")

	ticks := make(chan time.Time)
	streamHandler := newEventStream(parts)
	streamHandler.ticker = func() (<-chan time.Time, func()) { return ticks, func() {} }
	streamServer := httptest.NewServer(streamHandler)
	t.Cleanup(streamServer.Close)

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, streamServer.URL+EventsPath+"?scope=%2Ffleet%2F", http.NoBody)
	require.NoError(t, err)
	resp, err := streamServer.Client().Do(req)
	require.NoError(t, err)
	t.Cleanup(func() { _ = resp.Body.Close() })
	reader := bufio.NewReader(resp.Body)
	openLine, err := reader.ReadString('\n')
	require.NoError(t, err)
	blankLine, err := reader.ReadString('\n')
	require.NoError(t, err)
	require.Equal(t, frameOpen, openLine+blankLine)

	contentBefore := getFleet(t, routes, "/fleet/fragment/content/estate/dashboard/").Body.String()
	assert.Contains(t, contentBefore, `<span class="fleet-legend-word">Healthy</span> <span class="fleet-legend-count">2</span>`)
	assert.Contains(t, contentBefore, `<span class="fleet-legend-word">Diverged</span> <span class="fleet-legend-count">1</span>`)
	assert.Contains(t, contentBefore, `<span class="fleet-pill fleet-dashboard-line-count">1</span> <span class="fleet-dashboard-line-text" title="device diverged">device diverged</span>`)

	treeBefore := getFleet(t, routes, "/fleet/fragment/tree/estate/dashboard/?item="+edgeLon01).Body.String()
	assert.Contains(t, treeBefore, edgeLon01)
	assert.Contains(t, treeBefore, "Healthy")

	source.mu.Lock()
	source.devices[0].Config.State = ConfigStateDiverged
	source.mu.Unlock()
	source.feed.Publish(Event{Kind: EventDeviceChanged, At: testNow, Devices: []string{edgeLon01}})
	ticks <- time.Time{}

	var frame strings.Builder
	for {
		line, readErr := reader.ReadString('\n')
		require.NoError(t, readErr)
		frame.WriteString(line)
		if line == "\n" {
			break
		}
	}
	require.Equal(t, frameTreeContent, frame.String())

	contentAfter := getFleet(t, routes, "/fleet/fragment/content/estate/dashboard/").Body.String()
	assert.Contains(t, contentAfter, `<span class="fleet-legend-word">Healthy</span> <span class="fleet-legend-count">1</span>`)
	assert.Contains(t, contentAfter, `<span class="fleet-legend-word">Diverged</span> <span class="fleet-legend-count">2</span>`)
	assert.Contains(t, contentAfter, `<span class="fleet-pill fleet-dashboard-line-count">2</span> <span class="fleet-dashboard-line-text" title="device diverged">device diverged</span>`)

	treeAfter := getFleet(t, routes, "/fleet/fragment/tree/estate/dashboard/?item="+edgeLon01).Body.String()
	assert.Contains(t, treeAfter, edgeLon01)
	assert.Contains(t, treeAfter, "Diverged")
}
