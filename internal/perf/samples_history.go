// Design: docs/functional-tests.md -- performance sample time-series history and regression tracking
// Related: samples.go -- sample registry and go test -benchmem parser
//
// samples_history.go aggregates repeated Go benchmark runs into per-commit
// records stored as NDJSON in test/perf/history/samples.ndjson and compares
// records across time for ns/op, B/op, and allocs/op regressions.
package perf

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// DefaultSampleNsThresholdPct is the percentage slowdown in median ns/op
	// above which CompareSampleRecords flags a timing regression.
	DefaultSampleNsThresholdPct = 15.0

	// sampleNsNoiseFloor is the minimum absolute slowdown in ns/op required
	// before a timing regression is flagged, preventing sub-nanosecond clock
	// jitter from producing false positives on sub-5ns loops.
	sampleNsNoiseFloor = 5.0
)

// SampleMeasurement stores aggregated metrics for one benchmark in a recorded
// run. Timing uses median/min/max across repetitions; memory uses the worst
// observed value so no allocation spike is averaged away.
type SampleMeasurement struct {
	Name          string  `json:"name"`
	NsPerOpMedian float64 `json:"ns-per-op-median"`
	NsPerOpMin    float64 `json:"ns-per-op-min"`
	NsPerOpMax    float64 `json:"ns-per-op-max"`
	BytesPerOp    int64   `json:"bytes-per-op"`
	AllocsPerOp   int     `json:"allocs-per-op"`
}

// SampleRecord is one NDJSON entry in the performance sample history file.
type SampleRecord struct {
	Timestamp  string              `json:"timestamp"`
	Commit     string              `json:"commit"`
	GoVersion  string              `json:"go-version"`
	GOOS       string              `json:"goos"`
	GOARCH     string              `json:"goarch"`
	CPU        string              `json:"cpu,omitempty"`
	Benchtime  string              `json:"benchtime,omitempty"`
	Count      int                 `json:"count"`
	Benchmarks []SampleMeasurement `json:"benchmarks"`
}

// SampleDelta describes the change for one benchmark between two recorded runs.
type SampleDelta struct {
	Name       string  `json:"name"`
	NsPrev     float64 `json:"ns-prev"`
	NsCurr     float64 `json:"ns-curr"`
	NsDeltaPct float64 `json:"ns-delta-pct"`
	BytesPrev  int64   `json:"bytes-prev"`
	BytesCurr  int64   `json:"bytes-curr"`
	AllocsPrev int     `json:"allocs-prev"`
	AllocsCurr int     `json:"allocs-curr"`
	Regressed  bool    `json:"regressed"`
	Reason     string  `json:"reason,omitempty"`
}

// AggregateSamples groups raw benchmark results by registered sample name,
// returning one sorted SampleMeasurement per sample. Missing samples fail
// closed with an error.
func AggregateSamples(results []BenchmarkResult, samples []PerfSample) ([]SampleMeasurement, error) {
	byName := make(map[string][]BenchmarkResult, len(samples))
	for _, res := range results {
		byName[res.Name] = append(byName[res.Name], res)
	}

	sorted := slices.Clone(samples)
	slices.SortFunc(sorted, func(a, b PerfSample) int {
		return strings.Compare(a.Name, b.Name)
	})

	measurements := make([]SampleMeasurement, 0, len(sorted))
	var missing []string
	for _, sample := range sorted {
		rows := byName[sample.Name]
		if len(rows) == 0 {
			missing = append(missing, sample.Name)
			continue
		}
		nsValues := make([]float64, 0, len(rows))
		var worstBytes int64
		var worstAllocs int
		for _, row := range rows {
			if row.HasNs {
				nsValues = append(nsValues, row.NsPerOp)
			}
			if row.HasBytes && row.BytesPerOp > worstBytes {
				worstBytes = row.BytesPerOp
			}
			if row.HasAllocs && row.AllocsPerOp > worstAllocs {
				worstAllocs = row.AllocsPerOp
			}
		}
		if len(nsValues) == 0 {
			missing = append(missing, sample.Name)
			continue
		}
		slices.Sort(nsValues)
		measurements = append(measurements, SampleMeasurement{
			Name:          sample.Name,
			NsPerOpMedian: medianFloat64(nsValues),
			NsPerOpMin:    nsValues[0],
			NsPerOpMax:    nsValues[len(nsValues)-1],
			BytesPerOp:    worstBytes,
			AllocsPerOp:   worstAllocs,
		})
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("sample output missing %d benchmark(s): %s", len(missing), strings.Join(missing, ", "))
	}
	return measurements, nil
}

// LoadSampleHistory reads every non-empty NDJSON record from path.
func LoadSampleHistory(path string) ([]SampleRecord, error) {
	file, err := os.Open(path) //nolint:gosec // history path comes from repository root or caller CLI argument
	if err != nil {
		return nil, err
	}
	defer func() {
		//nolint:errcheck // read-only history file
		_ = file.Close()
	}()

	var records []SampleRecord
	scanner := bufio.NewScanner(file)
	// Allow large records when the sample catalog grows.
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	lineNumber := 0
	for scanner.Scan() {
		lineNumber++
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var rec SampleRecord
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			return nil, fmt.Errorf("parse sample history %s line %d: %w", path, lineNumber, err)
		}
		records = append(records, rec)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read sample history %s: %w", path, err)
	}
	return records, nil
}

// AppendSampleHistory appends rec as a single NDJSON line to path, creating
// parent directories when needed.
func AppendSampleHistory(path string, rec *SampleRecord) error {
	if rec == nil {
		return errors.New("sample record is nil")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return fmt.Errorf("create sample history directory: %w", err)
	}
	encoded, err := json.Marshal(rec)
	if err != nil {
		return fmt.Errorf("marshal sample record: %w", err)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600) //nolint:gosec // repository history file
	if err != nil {
		return fmt.Errorf("open sample history %s: %w", path, err)
	}
	if _, err := file.Write(append(encoded, '\n')); err != nil {
		_ = file.Close()
		return fmt.Errorf("write sample history %s: %w", path, err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close sample history %s: %w", path, err)
	}
	return nil
}

// CompareSampleRecords compares current against previous and returns one
// SampleDelta per benchmark present in both records, sorted by name. A
// benchmark is flagged as regressed when allocs/op increases, B/op increases,
// or median ns/op increases by more than nsThresholdPct (and at least
// sampleNsNoiseFloor ns/op).
func CompareSampleRecords(current, previous *SampleRecord, nsThresholdPct float64) []SampleDelta {
	if current == nil {
		return nil
	}
	if previous == nil {
		return nil
	}
	prevByName := make(map[string]SampleMeasurement, len(previous.Benchmarks))
	for _, b := range previous.Benchmarks {
		prevByName[b.Name] = b
	}
	var tb textbuf.Buffer
	var deltas []SampleDelta
	for _, curr := range current.Benchmarks {
		prev, ok := prevByName[curr.Name]
		if !ok {
			continue
		}
		var pct float64
		if prev.NsPerOpMedian > 0 {
			pct = (curr.NsPerOpMedian - prev.NsPerOpMedian) / prev.NsPerOpMedian * 100.0
		}
		delta := SampleDelta{
			Name:       curr.Name,
			NsPrev:     prev.NsPerOpMedian,
			NsCurr:     curr.NsPerOpMedian,
			NsDeltaPct: pct,
			BytesPrev:  prev.BytesPerOp,
			BytesCurr:  curr.BytesPerOp,
			AllocsPrev: prev.AllocsPerOp,
			AllocsCurr: curr.AllocsPerOp,
		}
		var reasons []string
		if curr.AllocsPerOp > prev.AllocsPerOp {
			reasons = append(reasons, tb.Reset().Str("allocs/op ").Int(int64(prev.AllocsPerOp)).
				Str(" -> ").Int(int64(curr.AllocsPerOp)).String())
		}
		if curr.BytesPerOp > prev.BytesPerOp {
			reasons = append(reasons, tb.Reset().Str("B/op ").Int(prev.BytesPerOp).
				Str(" -> ").Int(curr.BytesPerOp).String())
		}
		nsIncrease := curr.NsPerOpMedian - prev.NsPerOpMedian
		if prev.NsPerOpMedian > 0 && pct > nsThresholdPct && nsIncrease >= sampleNsNoiseFloor {
			reasons = append(reasons, tb.Reset().Str("ns/op ").Float(prev.NsPerOpMedian, 1).
				Str(" -> ").Float(curr.NsPerOpMedian, 1).Str(" (+").Float(pct, 1).Str("%)").String())
		}
		if len(reasons) > 0 {
			delta.Regressed = true
			delta.Reason = strings.Join(reasons, "; ")
		}
		deltas = append(deltas, delta)
	}
	slices.SortFunc(deltas, func(a, b SampleDelta) int {
		return strings.Compare(a.Name, b.Name)
	})
	return deltas
}

func medianFloat64(sorted []float64) float64 {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	mid := n / 2
	if n%2 == 1 {
		return sorted[mid]
	}
	return (sorted[mid-1] + sorted[mid]) / 2.0
}
