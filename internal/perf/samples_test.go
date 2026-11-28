// VALIDATES: performance sample parsing, memory ceiling enforcement (allocs/op
// and B/op), NDJSON time-series history persistence, regression comparison, and
// source-level existence of every benchmark registered in PerfSamples.
// PREVENTS: silent B/op or allocs/op regressions, a registered sample whose
// benchmark was renamed or deleted, or history drift going unnoticed.
package perf

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestParseBenchmarkOutputHandlesSubBenchmarksAndMBs(t *testing.T) {
	got := ParseBenchmarkOutput(sampleBenchOutput)
	if len(got) != len(PerfSamples) {
		t.Fatalf("parsed %d benchmarks, want %d", len(got), len(PerfSamples))
	}
	byName := make(map[string]BenchmarkResult, len(got))
	for _, r := range got {
		byName[r.Name] = r
	}
	if r, ok := byName["BenchmarkSplitCIDR/ipv4"]; !ok || !r.HasNs || !r.HasBytes || !r.HasAllocs || r.NsPerOp != 1200.0 {
		t.Fatalf("sub-benchmark parse wrong: %+v", r)
	}
	if r, ok := byName["BenchmarkBufferParseUpdLineBytes"]; !ok || r.BytesPerOp != 0 || r.AllocsPerOp != 0 || r.NsPerOp != 150.0 {
		t.Fatalf("benchmark with MB/s column parse wrong: %+v", r)
	}
	if cpu := ParseBenchmarkCPU(sampleBenchOutput); cpu != "AMD EPYC 7351 16-Core Processor" {
		t.Fatalf("ParseBenchmarkCPU = %q, want AMD EPYC 7351 16-Core Processor", cpu)
	}
}

func TestCheckSampleCeilingsEnforcesAllocsBytesAndMissing(t *testing.T) {
	samples := []PerfSample{
		{Name: "BenchmarkOK", Package: "./p", MaxAllocsPerOp: 1, MaxBytesPerOp: 64},
		{Name: "BenchmarkBytesOver", Package: "./p", MaxAllocsPerOp: 1, MaxBytesPerOp: 64},
		{Name: "BenchmarkAllocsOver", Package: "./p", MaxAllocsPerOp: 0, MaxBytesPerOp: 64},
		{Name: "BenchmarkMissing", Package: "./p", MaxAllocsPerOp: 0, MaxBytesPerOp: 0},
	}
	output := "BenchmarkOK-8          300   10.0 ns/op   64 B/op   1 allocs/op\n" +
		"BenchmarkBytesOver-8   300   10.0 ns/op   32 B/op   1 allocs/op\n" +
		"BenchmarkBytesOver-8   300   10.0 ns/op  128 B/op   1 allocs/op\n" +
		"BenchmarkAllocsOver-8  300   10.0 ns/op   16 B/op   2 allocs/op\n"

	verdicts := CheckSampleCeilings(output, samples)
	byName := make(map[string]SampleVerdict, len(verdicts))
	for _, v := range verdicts {
		byName[v.Name] = v
	}

	if !byName["BenchmarkOK"].Passed {
		t.Errorf("BenchmarkOK should pass: %+v", byName["BenchmarkOK"])
	}
	if byName["BenchmarkBytesOver"].Passed || byName["BenchmarkBytesOver"].BytesPerOp != 128 {
		t.Errorf("BenchmarkBytesOver should fail on worst B/op=128: %+v", byName["BenchmarkBytesOver"])
	}
	if byName["BenchmarkAllocsOver"].Passed || byName["BenchmarkAllocsOver"].AllocsPerOp != 2 {
		t.Errorf("BenchmarkAllocsOver should fail on allocs=2: %+v", byName["BenchmarkAllocsOver"])
	}
	if !byName["BenchmarkMissing"].Missing || byName["BenchmarkMissing"].Passed {
		t.Errorf("BenchmarkMissing should fail closed: %+v", byName["BenchmarkMissing"])
	}
}

func TestSampleHistoryRoundTripAndRegressionComparison(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history", "samples.ndjson")

	prev := SampleRecord{
		Timestamp: "2026-11-28T00:00:00Z",
		Commit:    "1111111",
		GoVersion: "go1.26.0",
		GOOS:      "darwin",
		GOARCH:    "arm64",
		Count:     6,
		Benchmarks: []SampleMeasurement{
			{Name: "BenchmarkFast", NsPerOpMedian: 100.0, NsPerOpMin: 95.0, NsPerOpMax: 105.0, BytesPerOp: 0, AllocsPerOp: 0},
			{Name: "BenchmarkTiny", NsPerOpMedian: 2.0, NsPerOpMin: 1.9, NsPerOpMax: 2.1, BytesPerOp: 0, AllocsPerOp: 0},
			{Name: "BenchmarkAlloc", NsPerOpMedian: 200.0, NsPerOpMin: 195.0, NsPerOpMax: 205.0, BytesPerOp: 64, AllocsPerOp: 1},
		},
	}
	curr := SampleRecord{
		Timestamp: "2026-11-28T01:00:00Z",
		Commit:    "2222222",
		GoVersion: "go1.26.0",
		GOOS:      "darwin",
		GOARCH:    "arm64",
		Count:     6,
		Benchmarks: []SampleMeasurement{
			// 25% slower and > 5ns increase -> regressed.
			{Name: "BenchmarkFast", NsPerOpMedian: 125.0, NsPerOpMin: 120.0, NsPerOpMax: 130.0, BytesPerOp: 0, AllocsPerOp: 0},
			// +50% on 2ns = +1ns (below 5ns noise floor) -> not regressed.
			{Name: "BenchmarkTiny", NsPerOpMedian: 3.0, NsPerOpMin: 2.8, NsPerOpMax: 3.2, BytesPerOp: 0, AllocsPerOp: 0},
			// Same time, B/op doubled -> regressed.
			{Name: "BenchmarkAlloc", NsPerOpMedian: 200.0, NsPerOpMin: 195.0, NsPerOpMax: 205.0, BytesPerOp: 128, AllocsPerOp: 1},
		},
	}

	if err := AppendSampleHistory(path, &prev); err != nil {
		t.Fatalf("append prev: %v", err)
	}
	if err := AppendSampleHistory(path, &curr); err != nil {
		t.Fatalf("append curr: %v", err)
	}
	loaded, err := LoadSampleHistory(path)
	if err != nil {
		t.Fatalf("load history: %v", err)
	}
	if len(loaded) != 2 || loaded[0].Commit != "1111111" || loaded[1].Commit != "2222222" {
		t.Fatalf("unexpected history records: %+v", loaded)
	}

	deltas := CompareSampleRecords(&loaded[1], &loaded[0], DefaultSampleNsThresholdPct)
	byName := make(map[string]SampleDelta, len(deltas))
	for _, d := range deltas {
		byName[d.Name] = d
	}
	if !byName["BenchmarkFast"].Regressed {
		t.Errorf("BenchmarkFast 25%% slowdown must regress: %+v", byName["BenchmarkFast"])
	}
	if byName["BenchmarkTiny"].Regressed {
		t.Errorf("BenchmarkTiny +1ns below noise floor must not regress: %+v", byName["BenchmarkTiny"])
	}
	if !byName["BenchmarkAlloc"].Regressed {
		t.Errorf("BenchmarkAlloc B/op 64 -> 128 must regress: %+v", byName["BenchmarkAlloc"])
	}
}

func TestPerfSamplesDefinedInDeclaredPackages(t *testing.T) {
	root := repoRootForTest(t)
	if len(AllocCeilings) != len(PerfSamples) {
		t.Fatalf("AllocCeilings has %d entries, PerfSamples has %d", len(AllocCeilings), len(PerfSamples))
	}
	for _, sample := range PerfSamples {
		if got, ok := AllocCeilings[sample.Name]; !ok || got != sample.MaxAllocsPerOp {
			t.Errorf("%s: AllocCeilings=%d (ok=%v), want %d", sample.Name, got, ok, sample.MaxAllocsPerOp)
		}
		dir := strings.TrimSuffix(strings.TrimPrefix(sample.Package, "./"), "/...")
		baseName, _, _ := strings.Cut(sample.Name, "/")
		if !benchmarkDefinedIn(t, filepath.Join(root, dir), baseName) {
			t.Errorf("sample %s: no `func %s(` in %s", sample.Name, baseName, dir)
		}
	}
}
