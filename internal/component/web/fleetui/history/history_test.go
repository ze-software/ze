package history

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/web"
	"github.com/ze-software/ze/internal/component/web/fleetui"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/fleet"
)

type testEstatePart struct{}

func (testEstatePart) Now(context.Context) (time.Time, error) {
	return time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC), nil
}

func (testEstatePart) Estate(context.Context) (fleetui.Estate, error) {
	return fleetui.Estate{Name: "test-hub"}, nil
}

func (testEstatePart) Devices(context.Context) ([]fleetui.Device, error) {
	return []fleetui.Device{{Name: "edge-01"}, {Name: "core-01"}}, nil
}

func (testEstatePart) Device(_ context.Context, name string) (fleetui.Device, error) {
	return fleetui.Device{Name: name}, nil
}

func (testEstatePart) StagedGroups(context.Context) ([]string, error) {
	return nil, nil
}

func (testEstatePart) GroupHasHiddenDevices(context.Context, string) (bool, error) {
	return false, nil
}

func init() {
	fleetui.MustRegisterEstatePart(testEstatePart{})
}

type fakeViewer struct {
	tree     *config.Tree
	dispatch func(ctx context.Context, line string) (*plugin.Response, error)
}

func (v fakeViewer) Dispatch(ctx context.Context, line string) (*plugin.Response, error) {
	return v.dispatch(ctx, line)
}

func (v fakeViewer) AcceptedConfig() *config.Tree {
	return v.tree
}

func treeWithSampleInterval(seconds int) *config.Tree {
	tree := config.NewTree()
	bus := config.NewTree()
	hub := config.NewTree()
	historyCfg := config.NewTree()
	historyCfg.Set("interval", strconv.Itoa(seconds))
	hub.SetContainer("history", historyCfg)
	bus.SetContainer("hub", hub)
	tree.SetContainer("bus", bus)
	return tree
}

// TestPointsOfARangeLongerThanTheRetention asks for a week of a device whose hub
// keeps less.
//
// VALIDATES: the points are two samples wide or more over the part of the range
// the hub still keeps.
// PREVENTS: points narrower than the sampling interval, which draw a healthy
// device with gaps.
func TestPointsOfARangeLongerThanTheRetention(t *testing.T) {
	to := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	week := fleetui.TimeSpan{From: to.Add(-7 * 24 * time.Hour), To: to}

	for _, tc := range []struct {
		name          string
		intervalSec   int
		retentionDays int
		points        string
	}{
		{name: "one day at 5 minutes", intervalSec: 300, retentionDays: 1, points: "144"},
		{name: "one day at one hour", intervalSec: 3600, retentionDays: 1, points: "12"},
		{name: "the whole week at one hour", intervalSec: 3600, retentionDays: 7, points: "84"},
		{name: "the whole week at one minute", intervalSec: 60, retentionDays: 7, points: "300"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tree := treeWithSampleInterval(tc.intervalSec)
			tree.GetContainer("bus").GetContainer("hub").GetContainer("history").Set("retention-days", strconv.Itoa(tc.retentionDays))
			var seen string
			viewer := fakeViewer{
				tree: tree,
				dispatch: func(_ context.Context, line string) (*plugin.Response, error) {
					seen = line
					return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON([]byte("[]"))), nil
				},
			}

			_, err := deviceSeriesFor(t.Context(), viewer, "edge-01", fleetui.MetricCPU, week, 300)
			require.NoError(t, err)
			assert.True(t, strings.HasSuffix(seen, "| points "+tc.points), seen)
		})
	}
}

// TestHistoryPartDrawsFleet8Series proves AC-9 for DeviceSeries across every
// device metric, missing ratios, absent maxima, points budget calculation, and
// dispatch refusals.
//
// VALIDATES: each single-device fleetui.Metric maps to the right fleet-8
// figure and unit scaling, gap and nil-ratio rows become gaps, nil maxima keep
// HasMaximum false, interval=0 falls back to 60s for points while preserving
// Interval=0, and refusals surface as operator errors.
// surface as operator errors.
// PREVENTS: zero-substitution on gaps/missing ratios or fabricated maxima.
func TestHistoryPartDrawsFleet8Series(t *testing.T) {
	span := fleetui.TimeSpan{
		From: time.Date(2026, 11, 24, 11, 0, 0, 0, time.UTC),
		To:   time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC),
	}

	t.Run("every single device metric", func(t *testing.T) {
		var seen []string
		viewer := fakeViewer{
			tree: treeWithSampleInterval(60),
			dispatch: func(_ context.Context, line string) (*plugin.Response, error) {
				seen = append(seen, line)
				var rows []seriesRow
				switch {
				case strings.Contains(line, fleet.FigureMemoryUsed), strings.Contains(line, fleet.FigureStorageUsed):
					rows = []seriesRow{
						{Start: span.From, End: span.From.Add(2 * time.Minute), Ratio: new(0.425), Max: new(1024.0)},
						{Start: span.From.Add(2 * time.Minute), End: span.From.Add(4 * time.Minute), Ratio: nil, Max: new(512.0)},
					}
				default:
					rows = []seriesRow{
						{Start: span.From, End: span.From.Add(2 * time.Minute), Value: new(25.5), Max: new(40.0)},
						{Start: span.From.Add(2 * time.Minute), End: span.From.Add(4 * time.Minute), Value: new(30.0), Max: nil},
						{Start: span.From.Add(4 * time.Minute), End: span.From.Add(6 * time.Minute), Gap: true},
					}
				}
				payload, err := json.Marshal(struct {
					Data []seriesRow `json:"data"`
				}{Data: rows})
				require.NoError(t, err)
				return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(payload)), nil
			},
		}

		for _, metric := range []fleetui.Metric{
			fleetui.MetricCPU,
			fleetui.MetricLoad,
			fleetui.MetricTrafficIn,
			fleetui.MetricTrafficOut,
			fleetui.MetricPeersEstablished,
		} {
			series, err := deviceSeriesFor(t.Context(), viewer, "edge-01", metric, span, 300)
			require.NoError(t, err, metric.String())
			assert.Equal(t, metric, series.Metric)
			assert.Equal(t, time.Minute, series.Interval)
			require.Len(t, series.Buckets, 3)

			assert.True(t, series.Buckets[0].HasAverage)
			assert.InDelta(t, 25.5, series.Buckets[0].Average, 0)
			assert.True(t, series.Buckets[0].HasMaximum)
			assert.InDelta(t, 40, series.Buckets[0].Maximum, 0)

			assert.True(t, series.Buckets[1].HasAverage)
			assert.InDelta(t, 30, series.Buckets[1].Average, 0)
			assert.False(t, series.Buckets[1].HasMaximum, "absent max must keep HasMaximum false")

			assert.True(t, series.Buckets[2].Gap())
			assert.False(t, series.Buckets[2].HasMaximum)
		}

		for _, metric := range []fleetui.Metric{fleetui.MetricMemory, fleetui.MetricStorage} {
			series, err := deviceSeriesFor(t.Context(), viewer, "edge-01", metric, span, 300)
			require.NoError(t, err, metric.String())
			require.Len(t, series.Buckets, 2)
			assert.True(t, series.Buckets[0].HasAverage)
			assert.InDelta(t, 42.5, series.Buckets[0].Average, 1e-9)
			assert.False(t, series.Buckets[0].HasMaximum, "ratio metric never copies byte max")
			assert.True(t, series.Buckets[1].Gap(), "missing ratio becomes explicit gap")
		}

		for _, line := range seen {
			assert.Contains(t, line, "| points 30", "1h / (2 * 60s) = 30 points")
		}
	})

	t.Run("points budget clamping and zero interval", func(t *testing.T) {
		var asked []string
		viewer := fakeViewer{
			tree: treeWithSampleInterval(0),
			dispatch: func(_ context.Context, line string) (*plugin.Response, error) {
				asked = append(asked, line)
				return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(`[]`)), nil
			},
		}

		series, err := deviceSeriesFor(t.Context(), viewer, "edge-01", fleetui.MetricCPU, span, 300)
		require.NoError(t, err)
		assert.Equal(t, time.Duration(0), series.Interval)
		require.Len(t, asked, 1)
		assert.Contains(t, asked[0], "| points 30", "interval=0 asks as for 60s")

		weekSpan := fleetui.TimeSpan{From: span.To.Add(-7 * 24 * time.Hour), To: span.To}
		_, err = deviceSeriesFor(t.Context(), viewer, "edge-01", fleetui.MetricCPU, weekSpan, 300)
		require.NoError(t, err)
		assert.Contains(t, asked[1], "| points 300", "capped at dashboard budget 300")

		fiveMinViewer := fakeViewer{
			tree: treeWithSampleInterval(300),
			dispatch: func(_ context.Context, line string) (*plugin.Response, error) {
				asked = append(asked, line)
				return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(`[]`)), nil
			},
		}
		_, err = deviceSeriesFor(t.Context(), fiveMinViewer, "edge-01", fleetui.MetricCPU, span, 300)
		require.NoError(t, err)
		assert.Contains(t, asked[2], "| points 6", "1h / (2 * 300s) = 6 points")
	})

	t.Run("refusal becomes operator error", func(t *testing.T) {
		viewer := fakeViewer{
			dispatch: func(context.Context, string) (*plugin.Response, error) {
				return plugin.OperatorErrorResponse(opererr.New("History unavailable.", "No archive.", "ze show doctor")), nil
			},
		}
		_, err := deviceSeriesFor(t.Context(), viewer, "edge-01", fleetui.MetricCPU, span, 300)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "ze show doctor")
	})
}

// TestHistoryPartRefusesARequestWithoutAViewer proves AC-17: without a viewer in
// context, every HistoryPart method refuses with ErrUnauthorized and dispatches
// no command.
func TestHistoryPartRefusesARequestWithoutAViewer(t *testing.T) {
	part := New()
	span := fleetui.TimeSpan{
		From: time.Date(2026, 11, 24, 11, 0, 0, 0, time.UTC),
		To:   time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC),
	}

	_, err := part.DeviceSeries(t.Context(), "edge-01", fleetui.MetricCPU, span, 300)
	require.ErrorIs(t, err, fleetui.ErrUnauthorized)

	_, err = part.SetSeries(t.Context(), fleetui.DeviceSet{}, fleetui.MetricTrafficIn, span, 300)
	require.ErrorIs(t, err, fleetui.ErrUnauthorized)

	_, err = part.HistoryUsage(t.Context())
	require.ErrorIs(t, err, fleetui.ErrUnauthorized)
}

// TestHistoryPartRunsAsItsViewer proves AC-17 under concurrency: two parallel
// viewer identities receive only their own device history and never share state.
func TestHistoryPartRunsAsItsViewer(t *testing.T) {
	const first, second = "alice", "bob"
	readyFirst := make(chan struct{})
	readySecond := make(chan struct{})
	var onceFirst, onceSecond sync.Once

	dispatch := func(ctx context.Context, caller plugin.CallerIdentity, line string) (*plugin.Response, error) {
		switch caller.Username {
		case first:
			onceFirst.Do(func() { close(readyFirst) })
			<-readySecond
			if !strings.Contains(line, "edge-01") {
				return plugin.OperatorErrorResponse(opererr.New("Denied.", "Wrong device.", "retry")), nil
			}
			return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(`[{"figure":"cpu-used","start":"2026-11-24T11:58:00Z","end":"2026-11-24T12:00:00Z","value":11.0,"max":12.0,"gap":false}]`)), nil
		case second:
			onceSecond.Do(func() { close(readySecond) })
			<-readyFirst
			if !strings.Contains(line, "core-01") {
				return plugin.OperatorErrorResponse(opererr.New("Denied.", "Wrong device.", "retry")), nil
			}
			return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(`[{"figure":"cpu-used","start":"2026-11-24T11:58:00Z","end":"2026-11-24T12:00:00Z","value":88.0,"max":90.0,"gap":false}]`)), nil
		default:
			return nil, errors.New("unexpected caller " + caller.Username)
		}
	}

	mux := http.NewServeMux()
	for _, route := range web.RegisteredWebRoutes() {
		_, path, _ := strings.Cut(route.Pattern, " ")
		if !strings.HasPrefix(path, "/fleet/fragment/") {
			continue
		}
		if route.Enabled != nil && !route.Enabled() {
			continue
		}
		mux.Handle(route.Pattern, route.Build(web.RouteDeps{Dispatch: dispatch}))
	}

	var wg sync.WaitGroup
	wg.Add(2)
	checkAccount := func(account, device string, want float64) {
		defer wg.Done()
		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet,
			"/fleet/fragment/dashboard-chart/device/"+device+"/dashboard/?item=cpu", http.NoBody)
		web.AccountMiddleware(account, mux).ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Code)

		var payload struct {
			Empty  bool `json:"empty"`
			Series []struct {
				Average []*float64 `json:"average"`
			} `json:"series"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &payload))
		require.False(t, payload.Empty)
		require.Len(t, payload.Series, 1)
		require.Len(t, payload.Series[0].Average, 1)
		require.NotNil(t, payload.Series[0].Average[0])
		assert.InDelta(t, want, *payload.Series[0].Average[0], 0)
	}

	go checkAccount(first, "edge-01", 11.0)
	go checkAccount(second, "core-01", 88.0)
	wg.Wait()
}

// TestHistoryPartQuotesSelections verifies that selection values containing
// spaces, quotes, or pipe characters are safely quoted as a single argument,
// while empty values and control characters are refused.
func TestHistoryPartQuotesSelections(t *testing.T) {
	span := fleetui.TimeSpan{
		From: time.Date(2026, 11, 24, 11, 0, 0, 0, time.UTC),
		To:   time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC),
	}

	for _, name := range []string{
		`edge west 01`,
		`edge"quoted`,
		`edge|piped`,
		`edge'single`,
	} {
		cmd, err := formatDeviceSeriesCommand(name, fleet.FigureCPUUsed, span, 30)
		require.NoError(t, err, name)
		quoted, err := quoteSelectionValue(name)
		require.NoError(t, err, name)
		assert.Contains(t, cmd, "limit device "+quoted+" ")
	}

	for _, bad := range []string{"", "edge\n01", "edge\r01", "edge\x0001"} {
		_, err := formatDeviceSeriesCommand(bad, fleet.FigureCPUUsed, span, 30)
		require.Error(t, err, bad)
	}
}

// TestHistoryUsageFromStorageAnswer verifies AC-9 mapping for HistoryUsage,
// empty OldestSample handling, descending top-device cap, and authorization
// refusals.
func TestHistoryUsageFromStorageAnswer(t *testing.T) {
	t.Run("full usage capped and sorted", func(t *testing.T) {
		wholeHub := true
		doc := storageDoc{
			WholeHub:                  &wholeHub,
			EffectiveRetentionSeconds: 7 * 24 * 3600,
			UsedBytes:                 4096,
			HubBudgetBytes:            1 << 20,
			OldestSample:              "2026-11-17T12:00:00Z",
			Devices: []storageDeviceDoc{
				{Device: "d01", UsedBytes: 10},
				{Device: "d02", UsedBytes: 120},
				{Device: "d03", UsedBytes: 20},
				{Device: "d04", UsedBytes: 110},
				{Device: "d05", UsedBytes: 30},
				{Device: "d06", UsedBytes: 100},
				{Device: "d07", UsedBytes: 40},
				{Device: "d08", UsedBytes: 90},
				{Device: "d09", UsedBytes: 50},
				{Device: "d10", UsedBytes: 80},
				{Device: "d11", UsedBytes: 60},
				{Device: "d12", UsedBytes: 70},
			},
		}
		raw, err := json.Marshal(doc)
		require.NoError(t, err)

		viewer := fakeViewer{
			dispatch: func(_ context.Context, line string) (*plugin.Response, error) {
				require.Equal(t, storageCommand, line)
				return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(raw)), nil
			},
		}

		usage, err := historyUsageFor(t.Context(), viewer)
		require.NoError(t, err)
		assert.Equal(t, 7*24*time.Hour, usage.Retention)
		assert.Equal(t, uint64(4096), usage.SizeBytes)
		assert.Equal(t, uint64(1<<20), usage.CapBytes)
		assert.Equal(t, time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC), usage.Oldest)
		require.Len(t, usage.Largest, fleetui.HistoryDevicesMax)
		assert.Equal(t, "d02", usage.Largest[0].Device)
		assert.Equal(t, uint64(120), usage.Largest[0].SizeBytes)
		assert.Equal(t, "d05", usage.Largest[9].Device)
	})

	t.Run("no oldest sample", func(t *testing.T) {
		viewer := fakeViewer{
			dispatch: func(context.Context, string) (*plugin.Response, error) {
				return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(`{"whole-hub":true,"configured-retention-days":7,"hub-budget-bytes":1024,"devices":[]}`)), nil
			},
		}
		usage, err := historyUsageFor(t.Context(), viewer)
		require.NoError(t, err)
		assert.Equal(t, 7*24*time.Hour, usage.Retention)
		assert.True(t, usage.Oldest.IsZero())
		assert.Empty(t, usage.Largest)
	})

	t.Run("refusal of storage right", func(t *testing.T) {
		viewer := fakeViewer{
			dispatch: func(context.Context, string) (*plugin.Response, error) {
				return plugin.OperatorErrorResponse(opererr.New("Storage usage denied.", "Missing permission.", "ask administrator")), nil
			},
		}
		_, err := historyUsageFor(t.Context(), viewer)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "Storage usage denied.")
	})
}

// TestHistoryUsageSaysWhatItCovers reads the storage answers of an account that
// sees the whole hub and of one that reads some devices, and an answer that does
// not say what it covers.
//
// VALIDATES: AC-9 -- the usage carries what the hub says its totals cover, and a
// cap only with the totals of the whole hub.
// PREVENTS: the page inferring the cover from a cap of 0, and an answer that says
// nothing of its cover being read as either.
func TestHistoryUsageSaysWhatItCovers(t *testing.T) {
	usageOf := func(t *testing.T, text string) (fleetui.HistoryUsage, error) {
		t.Helper()
		return historyUsageFor(t.Context(), fakeViewer{
			dispatch: func(context.Context, string) (*plugin.Response, error) {
				return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(text)), nil
			},
		})
	}

	whole, err := usageOf(t, `{"whole-hub":true,"configured-retention-days":7,"used-bytes":512,"hub-budget-bytes":1024,"devices":[]}`)
	require.NoError(t, err)
	assert.True(t, whole.WholeHub)
	assert.Equal(t, uint64(1024), whole.CapBytes)

	some, err := usageOf(t, `{"whole-hub":false,"configured-retention-days":7,"used-bytes":512,"hub-budget-bytes":0,"devices":[{"device":"edge-01","used-bytes":512}]}`)
	require.NoError(t, err)
	assert.False(t, some.WholeHub)
	assert.Equal(t, uint64(512), some.SizeBytes)
	assert.Zero(t, some.CapBytes)

	_, err = usageOf(t, `{"configured-retention-days":7,"used-bytes":512,"hub-budget-bytes":1024,"devices":[]}`)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "whole-hub")
}

// TestHistoryPartSelectsASet verifies AC-9, AC-10, AC-11, and AC-23 for
// SetSeries: declared-only filtering, label, label-absent, version, uptime ->
// Devices reporting, whole-period/part-period/missing coverage counts, and gaps.
func TestHistoryPartSelectsASet(t *testing.T) {
	base := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	span := fleetui.TimeSpan{From: base, To: base.Add(time.Hour)}

	t.Run("traffic set selects filters and decodes coverage", func(t *testing.T) {
		var seen string
		part1, err := json.Marshal([]map[string]any{
			{
				"figure":       fleet.FigureTrafficIn,
				"start":        base,
				"end":          base.Add(2 * time.Minute),
				"value":        350.0,
				"max":          500.0,
				"contributors": 3,
				"missing":      1,
				"whole-period": 2,
				"part-period":  1,
			},
			{
				"figure":       fleet.FigureTrafficIn,
				"start":        base.Add(2 * time.Minute),
				"end":          base.Add(4 * time.Minute),
				"gap":          true,
				"contributors": 0,
				"missing":      4,
				"whole-period": 0,
				"part-period":  0,
			},
		})
		require.NoError(t, err)

		viewer := fakeViewer{
			tree: treeWithSampleInterval(60),
			dispatch: func(_ context.Context, line string) (*plugin.Response, error) {
				seen = line
				return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(part1)), nil
			},
		}

		series, err := setSeriesFor(t.Context(), viewer, fleetui.DeviceSet{
			Labels:       []fleetui.Label{{Key: "site", Value: "lon"}},
			LabelsAbsent: []string{"role"},
			Version:      "1.4.2",
		}, fleetui.MetricTrafficIn, span, 300)
		require.NoError(t, err)

		assert.Contains(t, seen, "show fleet sample series")
		assert.Contains(t, seen, "| limit declared true")
		assert.Contains(t, seen, "| limit label site=lon")
		assert.Contains(t, seen, "| limit label-absent role")
		assert.Contains(t, seen, "| limit version 1.4.2")
		assert.Contains(t, seen, "| limit figure traffic-in")
		assert.Contains(t, seen, "| reduce")
		assert.Contains(t, seen, "| points 30")
		assert.Equal(t, time.Minute, series.Interval)
		require.Len(t, series.Buckets, 2)

		assert.False(t, series.Buckets[0].Gap())
		assert.Equal(t, 350.0, series.Buckets[0].Average)
		assert.True(t, series.Buckets[0].HasMaximum)
		assert.Equal(t, 500.0, series.Buckets[0].Maximum)
		assert.Equal(t, 2, series.Buckets[0].Whole)
		assert.Equal(t, 1, series.Buckets[0].Part)
		assert.Equal(t, 1, series.Buckets[0].Missing)

		assert.True(t, series.Buckets[1].Gap())
		assert.Equal(t, 0, series.Buckets[1].Whole)
		assert.Equal(t, 0, series.Buckets[1].Part)
		assert.Equal(t, 4, series.Buckets[1].Missing)
	})

	t.Run("devices reporting maps uptime contributors", func(t *testing.T) {
		var seen string
		raw, err := json.Marshal([]map[string]any{
			{
				"figure":       fleet.FigureUptime,
				"start":        base,
				"end":          base.Add(2 * time.Minute),
				"value":        86400.0,
				"contributors": 2,
				"missing":      1,
				"whole-period": 2,
				"part-period":  0,
			},
			{
				"figure":       fleet.FigureUptime,
				"start":        base.Add(2 * time.Minute),
				"end":          base.Add(4 * time.Minute),
				"gap":          true,
				"contributors": 0,
				"missing":      3,
				"whole-period": 0,
				"part-period":  0,
			},
		})
		require.NoError(t, err)

		viewer := fakeViewer{
			tree: treeWithSampleInterval(60),
			dispatch: func(_ context.Context, line string) (*plugin.Response, error) {
				seen = line
				return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(raw)), nil
			},
		}

		series, err := setSeriesFor(t.Context(), viewer, fleetui.DeviceSet{}, fleetui.MetricDevicesReporting, span, 300)
		require.NoError(t, err)
		assert.Contains(t, seen, "| limit declared true")
		assert.Contains(t, seen, "| limit figure uptime")
		assert.Contains(t, seen, "| reduce")
		require.Len(t, series.Buckets, 2)

		assert.False(t, series.Buckets[0].Gap())
		assert.Equal(t, 2.0, series.Buckets[0].Average)
		assert.False(t, series.Buckets[0].HasMaximum)
		assert.Equal(t, 2, series.Buckets[0].Whole)
		assert.Equal(t, 0, series.Buckets[0].Part)
		assert.Equal(t, 1, series.Buckets[0].Missing)
		assert.True(t, series.Buckets[1].Gap())
		assert.Equal(t, 3, series.Buckets[1].Missing)
	})
}

// TestHistoryPartEndsASetAtAWholeSlot asks for a set while a sampling slot is
// open, at intervals that are and are not whole minutes.
//
// VALIDATES: the query ends at the last completed slot of the hub, an interval
// rounded up to whole minutes and counted from 1970, and keeps its length.
// PREVENTS: an end inside a slot of the hub, whose last total then lacks the
// devices that have yet to report in it.
func TestHistoryPartEndsASetAtAWholeSlot(t *testing.T) {
	base := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	to := base.Add(10*time.Minute + 27*time.Second)
	from := to.Add(-time.Hour)

	for _, tc := range []struct {
		name        string
		intervalSec int
		wantEnd     time.Time
	}{
		{name: "active 60s interval", intervalSec: 60, wantEnd: base.Add(10 * time.Minute)},
		{name: "interval 0 falls back to 1m slots", intervalSec: 0, wantEnd: base.Add(10 * time.Minute)},
		{name: "45s has slots of 1m", intervalSec: 45, wantEnd: base.Add(10 * time.Minute)},
		{name: "90s has slots of 2m", intervalSec: 90, wantEnd: base.Add(10 * time.Minute)},
		// 12:04 is 29,925,364 minutes after 1970, a multiple of 7.
		{name: "420s has slots of 7m from 1970", intervalSec: 420, wantEnd: base.Add(4 * time.Minute)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var seen string
			viewer := fakeViewer{
				tree: treeWithSampleInterval(tc.intervalSec),
				dispatch: func(_ context.Context, line string) (*plugin.Response, error) {
					seen = line
					return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON([]byte("[]"))), nil
				},
			}

			_, err := setSeriesFor(t.Context(), viewer, fleetui.DeviceSet{}, fleetui.MetricTrafficIn, fleetui.TimeSpan{From: from, To: to}, 300)
			require.NoError(t, err)

			assert.Contains(t, seen, "| limit from "+tc.wantEnd.Add(-time.Hour).Format(time.RFC3339Nano)+" ")
			assert.Contains(t, seen, "| limit until "+tc.wantEnd.Format(time.RFC3339Nano)+" ")
		})
	}
}

// TestHistoryPartShowsABusyHub checks that the hub's history-busy refusal
// unwraps as ErrHistoryBusy while other refusals do not.
func TestHistoryPartShowsABusyHub(t *testing.T) {
	base := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	span := fleetui.TimeSpan{From: base, To: base.Add(time.Hour)}

	t.Run("busy refusal wraps ErrHistoryBusy", func(t *testing.T) {
		viewer := fakeViewer{
			tree: treeWithSampleInterval(60),
			dispatch: func(context.Context, string) (*plugin.Response, error) {
				return plugin.OperatorErrorResponse(opererr.New(
					fleet.SampleHistoryBusyProblem,
					"two set queries are already running",
					"ask again in 10 seconds",
				)), nil
			},
		}
		_, err := setSeriesFor(t.Context(), viewer, fleetui.DeviceSet{}, fleetui.MetricTrafficIn, span, 300)
		require.Error(t, err)
		assert.ErrorIs(t, err, fleetui.ErrHistoryBusy)
	})

	t.Run("other refusal does not match ErrHistoryBusy", func(t *testing.T) {
		viewer := fakeViewer{
			tree: treeWithSampleInterval(60),
			dispatch: func(context.Context, string) (*plugin.Response, error) {
				return plugin.OperatorErrorResponse(opererr.New(
					"permission denied",
					"the profile lacks show fleet sample series",
					"grant the command",
				)), nil
			},
		}
		_, err := setSeriesFor(t.Context(), viewer, fleetui.DeviceSet{}, fleetui.MetricTrafficIn, span, 300)
		require.Error(t, err)
		assert.NotErrorIs(t, err, fleetui.ErrHistoryBusy)
	})
}
