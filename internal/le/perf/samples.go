// Design: docs/functional-tests.md -- curated hot-path Go performance samples
// Related: actions.go -- the samples action's row in the perf table
// Related: filter.go -- the macOS-only measurement convention shared with filter
//
// samples.go drives `le perf samples [check|record|report]` over the curated
// Go benchmark loops registered in internal/perf/samples.go.
//
// Bare, it compiles each sample package and verifies every registered benchmark
// exists without measuring. `check` enforces the deterministic allocs/op and
// B/op ceilings on any host. `record` runs on macOS only (the known hardware
// host), appends ns/op, B/op and allocs/op to test/perf/history/samples.ndjson,
// and reports deltas against the previous entry. `report` renders the history
// trend and flags regressions.
package perf

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/gitenv"
	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	"github.com/ze-software/ze/internal/perf"
)

const (
	samplesVerb       = "samples"
	samplesMode       = "mode"
	samplesModeCheck  = "check"
	samplesModeRecord = "record"
	samplesModeReport = "report"

	samplesRecordHost     = "darwin"
	samplesHistoryRelPath = "test/perf/history/samples.ndjson"
	samplesCheckBenchtime = "300x"
	// Count-based benchtime keeps recording fast and bounded:
	// BenchmarkCheckPrefixLimitsOffered caps at 1,000,000 offered prefixes and
	// BenchmarkForwardDirect sizes recentUpdateCache(b.N + 100), so a time-based
	// benchtime can overrun both limits on fast CPUs.
	samplesRecordBenchtime = "5000x"
	samplesRecordCount     = 6
)

// errSamplesRecordHost refuses a timing recording off the owner's Mac.
var errSamplesRecordHost = opererr.New(
	"le perf samples record runs only on macOS",
	"timing is measured on the owner's Mac alone, whose hardware is known",
	"run `./le perf samples record` on macOS, or `./le perf samples check` here to enforce allocs/op and B/op ceilings",
)

// sampleGroup bundles every sample defined in one package so go test runs once
// per package with an exact -bench regex.
type sampleGroup struct {
	Package   string   `json:"package"`
	Names     []string `json:"names"`
	BaseNames []string `json:"-"`
}

// SamplesReport answers `le perf samples [check|record|report]`.
type SamplesReport struct {
	Action       string               `json:"action"`
	Mode         string               `json:"mode"`
	HistoryPath  string               `json:"history-path,omitempty"`
	Samples      []sampleGroup        `json:"samples,omitempty"`
	Verdicts     []perf.SampleVerdict `json:"verdicts,omitempty"`
	Record       *perf.SampleRecord   `json:"record,omitempty"`
	Previous     *perf.SampleRecord   `json:"previous,omitempty"`
	Deltas       []perf.SampleDelta   `json:"deltas,omitempty"`
	HistoryCount int                  `json:"history-count,omitempty"`
	Regressions  int                  `json:"regressions,omitempty"`
	Error        string               `json:"error,omitempty"`
	Code         int                  `json:"-"`
}

// Text renders a human-readable summary table for `le perf samples`.
func (r SamplesReport) Text() string {
	if r.Error != "" {
		return ""
	}
	var tb textbuf.Buffer
	switch r.Mode {
	case "":
		tb.Str("perf samples: verified ").Int(int64(len(perf.PerfSamples))).
			Str(" registered benchmarks across ").Int(int64(len(r.Samples))).Str(" package(s)\n")
		for _, group := range r.Samples {
			tb.Str("  ").Str(group.Package).Str(": ").Str(strings.Join(group.Names, ", ")).Byte('\n')
		}
		tb.Str("  check ceilings: ./le perf samples check\n")
		tb.Str("  record timing (macOS): ./le perf samples record\n")
		return tb.String()

	case samplesModeCheck:
		passed := 0
		for _, v := range r.Verdicts {
			if v.Passed {
				passed++
			}
		}
		tb.Str("perf samples check: ").Int(int64(passed)).Byte('/').Int(int64(len(r.Verdicts))).Str(" passed\n")
		for _, v := range r.Verdicts {
			status := "ok"
			if !v.Passed {
				status = "FAIL"
			}
			tb.Str("  [").Str(status).Str("] ").Str(v.Name).
				Str("  allocs/op=").Int(int64(v.AllocsPerOp)).Byte('/').Int(int64(v.AllocsCeiling)).
				Str("  B/op=").Int(v.BytesPerOp).Byte('/').Int(v.BytesCeiling).Byte('\n')
			if v.Message != "" {
				tb.Str("        ").Str(v.Message).Byte('\n')
			}
		}
		return tb.String()

	case samplesModeRecord, samplesModeReport:
		return formatSampleTrend(&r)
	}
	return ""
}

func formatSampleTrend(r *SamplesReport) string {
	if r.Record == nil {
		return "perf samples: no recorded runs\n"
	}
	var tb textbuf.Buffer
	tb.Str("perf samples ").Str(r.Mode).Str(": ").Int(int64(r.HistoryCount)).
		Str(" run(s) in ").Str(r.HistoryPath).Str(" (latest ").Str(r.Record.Commit).
		Str(" @ ").Str(r.Record.Timestamp).Str(", ").Str(r.Record.GOOS).
		Byte('/').Str(r.Record.GOARCH).Str(", ").Str(r.Record.GoVersion).Str(")\n")

	if len(r.Deltas) > 0 && r.Previous != nil {
		tb.Str("comparing against previous commit ").Str(r.Previous.Commit).Str(":\n")
		for _, d := range r.Deltas {
			status := "ok       "
			if d.Regressed {
				status = "REGRESSED"
			}
			tb.Str("  [").Str(status).Str("] ").Str(d.Name).
				Str("  ns/op: ").Float(d.NsPrev, 1).Str(" -> ").Float(d.NsCurr, 1).Str(" (")
			if d.NsDeltaPct >= 0 {
				tb.Byte('+')
			}
			tb.Float(d.NsDeltaPct, 1).Str("%)  B/op: ").Int(d.BytesPrev).Str(" -> ").Int(d.BytesCurr).
				Str("  allocs: ").Int(int64(d.AllocsPrev)).Str(" -> ").Int(int64(d.AllocsCurr)).Byte('\n')
			if d.Reason != "" {
				tb.Str("              reason: ").Str(d.Reason).Byte('\n')
			}
		}
	} else {
		tb.Str("baseline measurements (first recorded run):\n")
		for _, m := range r.Record.Benchmarks {
			tb.Str("  ").Str(m.Name).
				Str("  ns/op: ").Float(m.NsPerOpMedian, 1).
				Str(" (min ").Float(m.NsPerOpMin, 1).Str(", max ").Float(m.NsPerOpMax, 1).
				Str(")  B/op: ").Int(m.BytesPerOp).Str("  allocs: ").Int(int64(m.AllocsPerOp)).Byte('\n')
		}
	}
	for _, v := range r.Verdicts {
		if !v.Passed {
			tb.Str("  [CEILING  ] ").Str(v.Message).Byte('\n')
		}
	}
	return tb.String()
}

func reportSamplesError(report SamplesReport, err error, what, why, fix string) (SamplesReport, int) {
	opErr := opererr.Wrap(err, what, why, fix)
	leaction.ReportError(opererr.Wrap(err, what, why, fix))
	report.Error = opErr.Error()
	report.Code = 1
	return report, 1
}

// samplesHere is the `le perf samples [check|record|report]` action.
func samplesHere(args leaction.Arguments) (any, int) {
	root, err := lepath.Root()
	if err != nil {
		return reportSamplesError(
			SamplesReport{Action: samplesVerb},
			err,
			"cannot locate repository root",
			"checkout markers were not found",
			"run `./le perf samples` from inside the Ze repository checkout",
		)
	}
	mode := args.One(samplesMode)
	switch mode {
	case "":
		return samplesListHere(root)
	case samplesModeCheck:
		return samplesCheckHere(root)
	case samplesModeRecord:
		return samplesRecordHere(root, runtime.GOOS)
	case samplesModeReport:
		return samplesReportHere(root)
	}
	panic("BUG: perf: a declared samples mode has no answer: " + mode)
}

func groupSamples(samples []perf.PerfSample) []sampleGroup {
	byPkg := make(map[string]int, len(samples))
	var groups []sampleGroup
	for _, sample := range samples {
		idx, ok := byPkg[sample.Package]
		if !ok {
			idx = len(groups)
			byPkg[sample.Package] = idx
			groups = append(groups, sampleGroup{Package: sample.Package})
		}
		groups[idx].Names = append(groups[idx].Names, sample.Name)
		baseName, _, _ := strings.Cut(sample.Name, "/")
		if !slices.Contains(groups[idx].BaseNames, baseName) {
			groups[idx].BaseNames = append(groups[idx].BaseNames, baseName)
		}
	}
	return groups
}

func sampleBenchPattern(baseNames []string) string {
	return "^(" + strings.Join(baseNames, "|") + ")$"
}

func samplesListHere(root string) (SamplesReport, int) {
	groups := groupSamples(perf.PerfSamples)
	report := SamplesReport{Action: samplesVerb, Mode: "", Samples: groups}
	if err := listSamples(root, groups); err != nil {
		return reportSamplesError(
			report,
			err,
			"performance sample listing failed",
			"a registered sample package failed to build or dropped a benchmark",
			"fix the failing package build or update PerfSamples in internal/perf/samples.go",
		)
	}
	return report, 0
}

func listSamples(root string, groups []sampleGroup) error {
	chain, err := gotoolchain.New(root)
	if err != nil {
		return err
	}
	env := chain.Environment(gotoolchain.EnvOptions{Test: true, Procs: true})
	for _, group := range groups {
		pattern := sampleBenchPattern(group.BaseNames)
		argv := chain.GoTest(gotoolchain.TestOptions{}, "-list", pattern, group.Package)
		cmd := exec.CommandContext(context.Background(), argv[0], argv[1:]...) //nolint:gosec // toolchain binary and registered package
		cmd.Dir = root
		cmd.Env = env
		out, runErr := cmd.CombinedOutput()
		if runErr != nil {
			return fmt.Errorf("perf samples: %s does not build its benchmarks: %w\n%s", group.Package, runErr, out)
		}
		listed := strings.Fields(string(out))
		for _, baseName := range group.BaseNames {
			if !slices.Contains(listed, baseName) {
				return fmt.Errorf("perf samples: %s holds no %s; update PerfSamples in internal/perf/samples.go",
					group.Package, baseName)
			}
		}
	}
	return nil
}

func runSampleBenchmarks(root string, groups []sampleGroup, benchtime string, count int, stream io.Writer) (string, error) {
	chain, err := gotoolchain.New(root)
	if err != nil {
		return "", err
	}
	env := chain.Environment(gotoolchain.EnvOptions{Test: true, Procs: true})
	var captured bytes.Buffer
	var out io.Writer = &captured
	if stream != nil {
		out = io.MultiWriter(stream, &captured)
	}
	for _, group := range groups {
		pattern := sampleBenchPattern(group.BaseNames)
		args := []string{
			"-run", "^$",
			"-bench", pattern,
			"-benchmem",
			"-benchtime=" + benchtime,
		}
		if count > 1 {
			var countFlag textbuf.Buffer
			args = append(args, countFlag.Str("-count=").Int(int64(count)).String())
		}
		args = append(args, group.Package)
		argv := chain.GoTest(gotoolchain.TestOptions{}, args...)
		cmd := exec.CommandContext(context.Background(), argv[0], argv[1:]...) //nolint:gosec // toolchain binary and registered package
		cmd.Dir = root
		cmd.Env = env
		cmd.Stdout = out
		cmd.Stderr = os.Stderr
		if runErr := cmd.Run(); runErr != nil {
			return captured.String(), fmt.Errorf("perf samples: %s failed: %w", group.Package, runErr)
		}
	}
	return captured.String(), nil
}

func samplesCheckHere(root string) (SamplesReport, int) {
	groups := groupSamples(perf.PerfSamples)
	report := SamplesReport{Action: samplesVerb, Mode: samplesModeCheck, Samples: groups}
	output, err := runSampleBenchmarks(root, groups, samplesCheckBenchtime, 1, os.Stdout)
	if err != nil {
		return reportSamplesError(
			report,
			err,
			"performance sample benchmark run failed",
			"go test returned a non-zero status while running the sample benchmarks",
			"run `./le perf samples` to check which package failed to build, then rerun `./le perf samples check`",
		)
	}
	return evaluateSampleCheck(report, output, perf.PerfSamples)
}

func evaluateSampleCheck(report SamplesReport, output string, samples []perf.PerfSample) (SamplesReport, int) {
	verdicts := perf.CheckSampleCeilings(output, samples)
	report.Verdicts = verdicts
	for _, v := range verdicts {
		if !v.Passed {
			report.Code = 1
		}
	}
	return report, report.Code
}

func samplesRecordHere(root, goos string) (SamplesReport, int) {
	report := SamplesReport{
		Action:      samplesVerb,
		Mode:        samplesModeRecord,
		HistoryPath: samplesHistoryRelPath,
	}
	if goos != samplesRecordHost {
		leaction.ReportError(opererr.New(
			"le perf samples record runs only on macOS",
			"timing is measured on the owner's Mac alone, whose hardware is known",
			"run `./le perf samples record` on macOS, or `./le perf samples check` here to enforce allocs/op and B/op ceilings",
		))
		report.Error = errSamplesRecordHost.Error()
		report.Code = 1
		return report, 1
	}

	groups := groupSamples(perf.PerfSamples)
	report.Samples = groups
	output, err := runSampleBenchmarks(root, groups, samplesRecordBenchtime, samplesRecordCount, os.Stdout)
	if err != nil {
		return reportSamplesError(
			report,
			err,
			"performance sample recording failed",
			"go test returned a non-zero status while measuring the sample benchmarks",
			"run `./le perf samples` to verify the benchmark packages build, then rerun `./le perf samples record`",
		)
	}

	parsed := perf.ParseBenchmarkOutput(output)
	measurements, err := perf.AggregateSamples(parsed, perf.PerfSamples)
	if err != nil {
		return reportSamplesError(
			report,
			err,
			"performance sample output is incomplete",
			"one or more registered benchmarks did not emit measurements",
			"update PerfSamples in internal/perf/samples.go or restore the missing benchmark, then rerun `./le perf samples record`",
		)
	}
	verdicts := perf.CheckSampleCeilings(output, perf.PerfSamples)
	report.Verdicts = verdicts

	commit := readHeadCommit(root)
	rec := perf.SampleRecord{
		Timestamp:  time.Now().UTC().Format(time.RFC3339),
		Commit:     commit,
		GoVersion:  runtime.Version(),
		GOOS:       runtime.GOOS,
		GOARCH:     runtime.GOARCH,
		CPU:        perf.ParseBenchmarkCPU(output),
		Benchtime:  samplesRecordBenchtime,
		Count:      samplesRecordCount,
		Benchmarks: measurements,
	}

	historyPath := filepath.Join(root, samplesHistoryRelPath)
	previousRecords, loadErr := perf.LoadSampleHistory(historyPath)
	if loadErr != nil && !errors.Is(loadErr, os.ErrNotExist) {
		return reportSamplesError(
			report,
			loadErr,
			"cannot read existing performance sample history",
			samplesHistoryRelPath+" could not be parsed as NDJSON",
			"repair or remove the malformed line in "+samplesHistoryRelPath+", then rerun `./le perf samples record`",
		)
	}

	if err := perf.AppendSampleHistory(historyPath, &rec); err != nil {
		return reportSamplesError(
			report,
			err,
			"cannot append performance sample record",
			"writing the new entry to "+samplesHistoryRelPath+" failed",
			"check write permissions on "+samplesHistoryRelPath+" and rerun `./le perf samples record`",
		)
	}

	report.Record = &rec
	report.HistoryCount = len(previousRecords) + 1
	if len(previousRecords) > 0 {
		prev := previousRecords[len(previousRecords)-1]
		report.Previous = &prev
		report.Deltas = perf.CompareSampleRecords(&rec, &prev, perf.DefaultSampleNsThresholdPct)
		for _, d := range report.Deltas {
			if d.Regressed {
				report.Regressions++
			}
		}
	}

	for _, v := range verdicts {
		if !v.Passed {
			report.Code = 1
		}
	}
	return report, report.Code
}

func samplesReportHere(root string) (SamplesReport, int) {
	return loadSamplesReport(filepath.Join(root, samplesHistoryRelPath))
}

func loadSamplesReport(historyPath string) (SamplesReport, int) {
	report := SamplesReport{
		Action:      samplesVerb,
		Mode:        samplesModeReport,
		HistoryPath: samplesHistoryRelPath,
	}
	records, err := perf.LoadSampleHistory(historyPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			opErr := opererr.New(
				"no performance sample history exists yet",
				samplesHistoryRelPath+" has not been created",
				"run `./le perf samples record` on macOS to record the first baseline",
			)
			leaction.ReportError(opErr)
			report.Error = opErr.Error()
			report.Code = 1
			return report, 1
		}
		return reportSamplesError(
			report,
			err,
			"cannot load performance sample history",
			samplesHistoryRelPath+" could not be read or parsed",
			"repair "+samplesHistoryRelPath+" or record a fresh baseline with `./le perf samples record` on macOS",
		)
	}
	if len(records) == 0 {
		opErr := opererr.New(
			"performance sample history is empty",
			samplesHistoryRelPath+" contains no recorded entries",
			"run `./le perf samples record` on macOS to record a baseline",
		)
		leaction.ReportError(opErr)
		report.Error = opErr.Error()
		report.Code = 1
		return report, 1
	}

	latest := records[len(records)-1]
	report.Record = &latest
	report.HistoryCount = len(records)
	if len(records) >= 2 {
		prev := records[len(records)-2]
		report.Previous = &prev
		report.Deltas = perf.CompareSampleRecords(&latest, &prev, perf.DefaultSampleNsThresholdPct)
		for _, d := range report.Deltas {
			if d.Regressed {
				report.Regressions++
			}
		}
	}
	if report.Regressions > 0 {
		report.Code = 1
	}
	return report, report.Code
}

func readHeadCommit(root string) string {
	cmd := exec.CommandContext(context.Background(), "git", "rev-parse", "--short=12", "HEAD")
	cmd.Dir = root
	cmd.Env = gitenv.ReadOnly(os.Environ())
	out, err := cmd.Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(out))
}
