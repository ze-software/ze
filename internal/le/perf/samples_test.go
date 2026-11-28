// VALIDATES: `le perf samples` enforces macOS-only timing recording, checks
// allocs/op and B/op ceilings, renders recorded history trends and regressions,
// and verifies that every registered sample benchmark compiles and exists.
// PREVENTS: measuring timing on an unknown host, missing a memory ceiling
// regression, or letting a renamed benchmark break the sample suite silently.
package perf

import (
	"path/filepath"
	"strings"
	"testing"

	lepath "github.com/ze-software/ze/internal/le/le/path"
	"github.com/ze-software/ze/internal/perf"
)

func TestSamplesRecordRefusedOffMac(t *testing.T) {
	for _, goos := range []string{"linux", "freebsd"} {
		var report SamplesReport
		var code int
		captureStderr(t, func() {
			report, code = samplesRecordHere(t.TempDir(), goos)
		})
		if code != 1 {
			t.Fatalf("record on %s exited %d, want 1", goos, code)
		}
		if !strings.Contains(report.Error, "runs only on macOS") {
			t.Fatalf("record on %s error = %q, want macOS host refusal", goos, report.Error)
		}
	}
}

func TestSamplesCheckEnforcesAllocsAndBytesCeilings(t *testing.T) {
	samples := []perf.PerfSample{
		{Name: "BenchmarkOK", Package: "./p", MaxAllocsPerOp: 0, MaxBytesPerOp: 0},
		{Name: "BenchmarkBloat", Package: "./p", MaxAllocsPerOp: 1, MaxBytesPerOp: 64},
	}
	output := "BenchmarkOK-8     300  10.0 ns/op    0 B/op  0 allocs/op\n" +
		"BenchmarkBloat-8  300  20.0 ns/op  256 B/op  1 allocs/op\n"

	report, code := evaluateSampleCheck(SamplesReport{Action: samplesVerb, Mode: samplesModeCheck}, output, samples)
	if code != 1 {
		t.Fatalf("expected non-zero exit on B/op regression, got %d", code)
	}
	text := report.Text()
	if !strings.Contains(text, "[FAIL] BenchmarkBloat") {
		t.Fatalf("check output did not flag BenchmarkBloat:\n%s", text)
	}
}

func TestSamplesReportLoadsHistoryAndFlagsRegression(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "samples.ndjson")

	// Missing history fails with an actionable operator error.
	var missingCode int
	captureStderr(t, func() {
		_, missingCode = loadSamplesReport(path, "test/perf/history/samples.ndjson")
	})
	if missingCode != 1 {
		t.Fatalf("missing history exited %d, want 1", missingCode)
	}

	first := perf.SampleRecord{
		Timestamp: "2026-11-28T00:00:00Z",
		Commit:    "aaaa1111",
		GoVersion: "go1.26.0",
		GOOS:      "darwin",
		GOARCH:    "arm64",
		Count:     6,
		Benchmarks: []perf.SampleMeasurement{
			{Name: "BenchmarkSample", NsPerOpMedian: 100.0, NsPerOpMin: 98.0, NsPerOpMax: 102.0, BytesPerOp: 0, AllocsPerOp: 0},
		},
	}
	if err := perf.AppendSampleHistory(path, &first); err != nil {
		t.Fatal(err)
	}

	// Single baseline entry succeeds and renders baseline output.
	baseReport, baseCode := loadSamplesReport(path, "test/perf/history/samples.ndjson")
	if baseCode != 0 {
		t.Fatalf("single baseline exited %d, want 0", baseCode)
	}
	if !strings.Contains(baseReport.Text(), "baseline measurements") {
		t.Fatalf("single baseline text unexpected:\n%s", baseReport.Text())
	}

	// Second entry with a 40% slowdown flags a regression and exits 1.
	second := first
	second.Commit = "bbbb2222"
	second.Benchmarks = []perf.SampleMeasurement{
		{Name: "BenchmarkSample", NsPerOpMedian: 140.0, NsPerOpMin: 138.0, NsPerOpMax: 142.0, BytesPerOp: 0, AllocsPerOp: 0},
	}
	if err := perf.AppendSampleHistory(path, &second); err != nil {
		t.Fatal(err)
	}
	regReport, regCode := loadSamplesReport(path, "test/perf/history/samples.ndjson")
	if regCode != 1 || regReport.Regressions != 1 {
		t.Fatalf("regressed history answered code=%d regressions=%d, want 1/1", regCode, regReport.Regressions)
	}
	if !strings.Contains(regReport.Text(), "REGRESSED") {
		t.Fatalf("regressed report text lacks REGRESSED:\n%s", regReport.Text())
	}
}

func TestSamplesListCompilesAndFindsEverySample(t *testing.T) {
	if testing.Short() {
		t.Skip("compiles benchmark packages")
	}
	root, err := lepath.Root()
	if err != nil {
		t.Fatal(err)
	}
	if err := listSamples(root, groupSamples(perf.PerfSamples)); err != nil {
		t.Fatal(err)
	}
}
