// VALIDATES: the perf-samples site producer publishes /performance/samples/
// (HTML + Markdown mirror) and data/perf-samples.json from committed NDJSON
// history, renders baseline runs cleanly, and draws inline SVG sparklines and
// regression badges when multiple runs exist.
// PREVENTS: a broken performance-samples website report, an unlinked named
// artifact, or silent omission of regressions on the public site.
package site

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/perf"
)

func TestPerfSamplesProducerIsRegisteredAndArtifactIsNamed(t *testing.T) {
	foundProducer := false
	for _, p := range registeredProducers {
		if p.Name == perfSamplesProducerName {
			foundProducer = true
			break
		}
	}
	if !foundProducer {
		t.Fatalf("%s is not registered in registeredProducers", perfSamplesProducerName)
	}
	if !slices.Contains(namedArtifacts, perfSamplesDataFile) {
		t.Fatalf("%s is not listed in namedArtifacts", perfSamplesDataFile)
	}
}

func TestRenderPerfSamplesPublishesBaselineAndMultiRunTrends(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "website")
	output := filepath.Join(root, "out")
	writeFixtureFile(t, filepath.Join(source, "data", "page-links.json"), `{}`)

	historyPath := filepath.Join(root, filepath.FromSlash(perfSamplesHistoryRel))
	first := perf.SampleRecord{
		Timestamp: "2026-11-28T00:00:00Z",
		Commit:    "111111111111",
		GoVersion: "go1.27.4",
		GOOS:      "darwin",
		GOARCH:    "arm64",
		CPU:       "Apple M4 Max",
		Benchtime: "5000x",
		Count:     6,
		Benchmarks: []perf.SampleMeasurement{
			{Name: "BenchmarkNewWireUpdate", NsPerOpMedian: 10.0, NsPerOpMin: 9.5, NsPerOpMax: 10.5, BytesPerOp: 0, AllocsPerOp: 0},
			{Name: "BenchmarkForwardDirect", NsPerOpMedian: 2000.0, NsPerOpMin: 1900.0, NsPerOpMax: 2100.0, BytesPerOp: 2000, AllocsPerOp: 7},
		},
	}
	if err := perf.AppendSampleHistory(historyPath, &first); err != nil {
		t.Fatal(err)
	}

	paths := Paths{Repository: root, Source: source, Output: output}
	routes, err := renderPerfSamples(paths)
	if err != nil {
		t.Fatalf("render baseline: %v", err)
	}
	if !slices.Equal(routes, []string{perfSamplesRoute}) {
		t.Fatalf("routes = %v, want [%s]", routes, perfSamplesRoute)
	}

	pageHTML := readArtifact(t, output, perfSamplesDest)
	if !strings.Contains(pageHTML, "Performance samples.") {
		t.Fatalf("baseline HTML missing hero title")
	}
	if !strings.Contains(pageHTML, "111111111111") || !strings.Contains(pageHTML, "Apple M4 Max") {
		t.Fatalf("baseline HTML missing latest run metadata")
	}
	if !strings.Contains(pageHTML, "Only one baseline run is recorded so far") {
		t.Fatalf("single-run page should explain baseline state")
	}

	// Add a second run with a timing regression on BenchmarkForwardDirect.
	second := first
	second.Timestamp = "2026-11-29T00:00:00Z"
	second.Commit = "222222222222"
	second.Benchmarks = []perf.SampleMeasurement{
		{Name: "BenchmarkNewWireUpdate", NsPerOpMedian: 10.2, NsPerOpMin: 9.8, NsPerOpMax: 10.6, BytesPerOp: 0, AllocsPerOp: 0},
		{Name: "BenchmarkForwardDirect", NsPerOpMedian: 2600.0, NsPerOpMin: 2500.0, NsPerOpMax: 2700.0, BytesPerOp: 2000, AllocsPerOp: 7},
	}
	if err := perf.AppendSampleHistory(historyPath, &second); err != nil {
		t.Fatal(err)
	}

	if _, err := renderPerfSamples(paths); err != nil {
		t.Fatalf("render multi-run: %v", err)
	}
	multiHTML := readArtifact(t, output, perfSamplesDest)
	if !strings.Contains(multiHTML, `<svg class="ps-spark"`) {
		t.Fatalf("multi-run HTML missing inline SVG sparklines")
	}
	if !strings.Contains(multiHTML, "+30.0%") || !strings.Contains(multiHTML, perfStatusRegressed) {
		t.Fatalf("multi-run HTML did not flag +30.0%% regression")
	}
	if strings.Contains(multiHTML, "Only one baseline run is recorded so far") {
		t.Fatalf("multi-run HTML should not show single-baseline note")
	}

	mirror := readArtifact(t, output, "performance/samples/"+pageMirrorFile)
	if !strings.Contains(mirror, "BenchmarkForwardDirect") || !strings.Contains(mirror, "222222222222") {
		t.Fatalf("markdown mirror missing expected content:\n%s", mirror)
	}

	rawJSON := readArtifact(t, output, perfSamplesDataFile)
	var decoded perfSamplesPayload
	if err := json.Unmarshal([]byte(rawJSON), &decoded); err != nil {
		t.Fatalf("decode %s: %v", perfSamplesDataFile, err)
	}
	if len(decoded.Runs) != 2 || len(decoded.Catalog) != len(perf.PerfSamples) {
		t.Fatalf("payload runs=%d catalog=%d, want 2 and %d", len(decoded.Runs), len(decoded.Catalog), len(perf.PerfSamples))
	}
}
