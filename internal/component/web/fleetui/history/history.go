// Design: docs/architecture/fleet-interface.md -- the hub-backed HistoryPart for device series, set series, and storage usage
// Related: register.go -- registers this part at init
// Related: ../source_history.go -- the fleetui.HistoryPart contract
//
// Package history implements fleetui.HistoryPart against the hub's own
// operational commands (show fleet sample series and show fleet sample storage).
// Like package estate, it holds no account and no dispatcher: every call
// reads the caller's Viewer from ctx and dispatches as that identity.

package history

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/web/fleetui"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/fleet"
)

const (
	seriesCommand  = "show fleet sample series"
	storageCommand = "show fleet sample storage"
	doctorFix      = "ze show doctor"
)

// Part is the live hub HistoryPart. It holds no state and no credentials, so it
// is safe for concurrent use across independent viewer requests.
type Part struct{}

// New answers a live hub HistoryPart.
func New() Part {
	return Part{}
}

// historyViewer is the subset of *fleetui.Viewer needed by this package,
// allowing deterministic unit tests with isolated viewer identities.
type historyViewer interface {
	Dispatch(ctx context.Context, line string) (*plugin.Response, error)
	AcceptedConfig() *config.Tree
}

// DeviceSeries answers reduced historical buckets for one metric on one device.
func (Part) DeviceSeries(ctx context.Context, device string, metric fleetui.Metric, span fleetui.TimeSpan, maxPoints int) (fleetui.Series, error) {
	viewer, err := fleetui.ViewerOf(ctx)
	if err != nil {
		return fleetui.Series{}, err
	}

	return deviceSeriesFor(ctx, viewer, device, metric, span, maxPoints)
}

// SetSeries answers reduced historical buckets over a device set. Until WP 6
// lands the set query command surface, it reports ErrPartNotAvailable so set
// charts render the unavailable-part state cleanly.
func (Part) SetSeries(ctx context.Context, _ fleetui.DeviceSet, _ fleetui.Metric, _ fleetui.TimeSpan, _ int) (fleetui.Series, error) {
	if _, err := fleetui.ViewerOf(ctx); err != nil {
		return fleetui.Series{}, err
	}

	return fleetui.Series{}, opererr.Wrap(fleetui.ErrPartNotAvailable,
		"Set metric history is not available on this hub yet.",
		"Aggregated set history queries are added in a later package.",
		"open a device dashboard to inspect per-device charts")
}

// HistoryUsage answers hub-wide storage usage and the top consumer devices
// visible to the viewer.
func (Part) HistoryUsage(ctx context.Context) (fleetui.HistoryUsage, error) {
	viewer, err := fleetui.ViewerOf(ctx)
	if err != nil {
		return fleetui.HistoryUsage{}, err
	}

	return historyUsageFor(ctx, viewer)
}

type metricFigureSpec struct {
	figure   string
	useRatio bool
}

func figureSpecFor(metric fleetui.Metric) (metricFigureSpec, error) {
	switch metric {
	case fleetui.MetricCPU:
		return metricFigureSpec{figure: fleet.FigureCPUUsed}, nil
	case fleetui.MetricLoad:
		return metricFigureSpec{figure: fleet.FigureLoad1m}, nil
	case fleetui.MetricTrafficIn:
		return metricFigureSpec{figure: fleet.FigureTrafficIn}, nil
	case fleetui.MetricTrafficOut:
		return metricFigureSpec{figure: fleet.FigureTrafficOut}, nil
	case fleetui.MetricPeersEstablished:
		return metricFigureSpec{figure: fleet.FigureBGPPeersEstablished}, nil
	case fleetui.MetricMemory:
		return metricFigureSpec{figure: fleet.FigureMemoryUsed, useRatio: true}, nil
	case fleetui.MetricStorage:
		return metricFigureSpec{figure: fleet.FigureStorageUsed, useRatio: true}, nil
	case fleetui.MetricUnspecified, fleetui.MetricDevicesReporting:
		return metricFigureSpec{}, opererr.New(
			"The metric is not a single-device history series.",
			"Only metrics reported per device can be requested for one device.",
			"select a device dashboard metric")
	default:
		return metricFigureSpec{}, opererr.New(
			"The metric is not recognized.",
			"The dashboard requested a metric outside the registered history vocabulary.",
			"reload the page to get current charts")
	}
}

func sampleInterval(viewer historyViewer) time.Duration {
	defaultInterval := time.Duration(fleet.DefaultSampleIntervalSeconds) * time.Second
	tree := viewer.AcceptedConfig()
	if tree == nil {
		return defaultInterval
	}
	bus := tree.GetContainer("bus")
	if bus == nil {
		return defaultInterval
	}
	if bus.GetContainer("hub") == nil {
		return defaultInterval
	}
	cfg, err := config.ExtractHubConfig(tree)
	if err != nil {
		return defaultInterval
	}
	if cfg.History.IntervalSeconds <= 0 {
		return 0
	}

	return time.Duration(cfg.History.IntervalSeconds) * time.Second
}

func seriesPointsBudget(span fleetui.TimeSpan, interval time.Duration, maxPoints int) int {
	slot := interval
	if slot <= 0 {
		slot = time.Duration(fleet.DefaultSampleIntervalSeconds) * time.Second
	}
	budget := maxPoints
	if budget <= 0 {
		budget = fleetui.SeriesBucketsMax
	}
	if budget > fleetui.SeriesBucketsMax {
		budget = fleetui.SeriesBucketsMax
	}
	spanLen := span.To.Sub(span.From)
	if spanLen <= 0 {
		return 1
	}
	points := int(spanLen / (2 * slot))
	if points < 1 {
		return 1
	}
	if points > budget {
		return budget
	}

	return points
}

func quoteSelectionValue(value string) (string, error) {
	if value == "" {
		return "", opererr.New(
			"The selection value is empty.",
			"A history query filter value cannot be empty.",
			"select a non-empty device or label")
	}
	for index := range len(value) {
		switch value[index] {
		case '\r', '\n', 0:
			return "", opererr.New(
				"The selection value contains control characters.",
				"A selection value with line breaks or NUL bytes cannot safely enter a command.",
				"rename the device or label without control characters")
		}
	}

	return configtext.QuoteCommandWord(value), nil
}

func formatDeviceSeriesCommand(device, figure string, span fleetui.TimeSpan, points int) (string, error) {
	quotedDevice, err := quoteSelectionValue(device)
	if err != nil {
		return "", err
	}
	quotedFigure, err := quoteSelectionValue(figure)
	if err != nil {
		return "", err
	}

	var cmd textbuf.Buffer
	cmd.Str(seriesCommand)
	cmd.Str(" | limit device ").Str(quotedDevice)
	cmd.Str(" | limit figure ").Str(quotedFigure)
	cmd.Str(" | limit from ").Str(span.From.UTC().Format(time.RFC3339Nano))
	cmd.Str(" | limit until ").Str(span.To.UTC().Format(time.RFC3339Nano))
	cmd.Str(" | points ").Str(strconv.Itoa(points))

	return cmd.String(), nil
}

func deviceSeriesFor(ctx context.Context, viewer historyViewer, device string, metric fleetui.Metric, span fleetui.TimeSpan, maxPoints int) (fleetui.Series, error) {
	spec, err := figureSpecFor(metric)
	if err != nil {
		return fleetui.Series{}, err
	}
	interval := sampleInterval(viewer)
	points := seriesPointsBudget(span, interval, maxPoints)
	line, err := formatDeviceSeriesCommand(device, spec.figure, span, points)
	if err != nil {
		return fleetui.Series{}, err
	}

	text, err := runCommand(ctx, viewer, line)
	if err != nil {
		return fleetui.Series{}, err
	}
	rows, err := decodeSeriesRows(line, text)
	if err != nil {
		return fleetui.Series{}, err
	}

	buckets := make([]fleetui.Bucket, 0, len(rows))
	for index := range rows {
		buckets = append(buckets, rowToBucket(&rows[index], spec))
	}

	return fleetui.Series{
		Metric:   metric,
		Interval: interval,
		Buckets:  buckets,
	}, nil
}

type seriesRow struct {
	Device       string    `json:"device,omitempty"`
	Figure       string    `json:"figure"`
	Start        time.Time `json:"start"`
	End          time.Time `json:"end"`
	Value        *float64  `json:"value,omitempty"`
	Max          *float64  `json:"max,omitempty"`
	Ratio        *float64  `json:"ratio,omitempty"`
	Gap          bool      `json:"gap"`
	Contributors int       `json:"contributors"`
	Missing      int       `json:"missing"`
}

func rowToBucket(row *seriesRow, spec metricFigureSpec) fleetui.Bucket {
	bucket := fleetui.Bucket{
		At:  row.Start.UTC(),
		End: row.End.UTC(),
	}
	if row.Gap {
		return bucket
	}
	if spec.useRatio {
		if row.Ratio == nil {
			return bucket
		}
		bucket.HasAverage = true
		bucket.Average = *row.Ratio * 100
		return bucket
	}
	if row.Value == nil {
		return bucket
	}
	bucket.HasAverage = true
	bucket.Average = *row.Value
	if row.Max != nil {
		bucket.HasMaximum = true
		bucket.Maximum = *row.Max
	}

	return bucket
}

func decodeSeriesRows(line, text string) ([]seriesRow, error) {
	trimmed := strings.TrimSpace(text)
	if strings.HasPrefix(trimmed, "{") {
		var envelope struct {
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal([]byte(trimmed), &envelope); err != nil {
			return nil, answerUnreadable(line, err)
		}
		if len(envelope.Data) == 0 {
			return nil, answerUnreadable(line, errors.New(`the answer has no "data"`))
		}
		trimmed = string(envelope.Data)
	}

	var rows []seriesRow
	if err := json.Unmarshal([]byte(trimmed), &rows); err != nil {
		return nil, answerUnreadable(line, err)
	}
	if rows == nil {
		return nil, answerUnreadable(line, errors.New("the answer holds no list"))
	}

	return rows, nil
}

type storageDeviceDoc struct {
	Device    string `json:"device"`
	UsedBytes int64  `json:"used-bytes"`
}

type storageDoc struct {
	ConfiguredRetentionDays   int                `json:"configured-retention-days"`
	EffectiveRetentionSeconds int64              `json:"effective-retention-seconds"`
	UsedBytes                 int64              `json:"used-bytes"`
	HubBudgetBytes            int64              `json:"hub-budget-bytes"`
	OldestSample              string             `json:"oldest-sample"`
	Devices                   []storageDeviceDoc `json:"devices"`
}

func historyUsageFor(ctx context.Context, viewer historyViewer) (fleetui.HistoryUsage, error) {
	text, err := runCommand(ctx, viewer, storageCommand)
	if err != nil {
		return fleetui.HistoryUsage{}, err
	}

	var doc storageDoc
	if err := json.Unmarshal([]byte(text), &doc); err != nil {
		return fleetui.HistoryUsage{}, answerUnreadable(storageCommand, err)
	}

	retention := time.Duration(doc.EffectiveRetentionSeconds) * time.Second
	if retention <= 0 && doc.ConfiguredRetentionDays > 0 {
		retention = time.Duration(doc.ConfiguredRetentionDays) * 24 * time.Hour
	}

	usage := fleetui.HistoryUsage{
		Retention: retention,
		SizeBytes: uint64(max(doc.UsedBytes, 0)),
		CapBytes:  uint64(max(doc.HubBudgetBytes, 0)),
	}
	if doc.OldestSample != "" {
		oldest, parseErr := time.Parse(time.RFC3339Nano, doc.OldestSample)
		if parseErr != nil {
			return fleetui.HistoryUsage{}, answerUnreadable(storageCommand, fmt.Errorf("parse oldest-sample: %w", parseErr))
		}
		usage.Oldest = oldest.UTC()
	}

	largest := make([]fleetui.HistoryDeviceUsage, 0, len(doc.Devices))
	for _, dev := range doc.Devices {
		largest = append(largest, fleetui.HistoryDeviceUsage{
			Device:    dev.Device,
			SizeBytes: uint64(max(dev.UsedBytes, 0)),
		})
	}
	slices.SortStableFunc(largest, func(a, b fleetui.HistoryDeviceUsage) int {
		if a.SizeBytes != b.SizeBytes {
			return cmp.Compare(b.SizeBytes, a.SizeBytes)
		}
		return cmp.Compare(a.Device, b.Device)
	})
	if len(largest) > fleetui.HistoryDevicesMax {
		largest = largest[:fleetui.HistoryDevicesMax]
	}
	usage.Largest = largest

	return usage, nil
}

func runCommand(ctx context.Context, viewer historyViewer, line string) (string, error) {
	response, err := viewer.Dispatch(ctx, line)
	if err != nil {
		if _, rendered := errors.AsType[*opererr.Error](err); rendered {
			return "", err
		}
		return "", commandFailed(line, err)
	}
	if response == nil {
		return "", commandFailed(line, errors.New("the hub gave no answer"))
	}
	if response.Status == plugin.StatusError {
		refusal, err := opererr.FromRendered(response.Error)
		if err != nil {
			return "", commandFailed(line, errors.New(response.Error))
		}
		return "", refusal
	}

	text, err := plugin.ResponseJSON(response, nil)
	if err != nil {
		return "", answerUnreadable(line, err)
	}

	return text, nil
}

func commandFailed(line string, cause error) error {
	return opererr.Wrap(cause, "The hub could not run the command "+line+".",
		"The fleet pages read metric history from this command, so it is not shown until it answers.",
		doctorFix)
}

func answerUnreadable(line string, cause error) error {
	return opererr.Wrap(cause, "The fleet pages cannot read the answer of "+line+".",
		"The answer does not match the format this release expects.",
		doctorFix)
}
