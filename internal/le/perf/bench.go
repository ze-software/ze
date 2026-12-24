// Design: docs/architecture/core-design.md -- the perf benchmark, as three actions
// Detail: ../../test/perfrunner/run.go -- the multi-DUT Docker run these verbs drive
// Overview: actions.go -- the table these three verbs are declared in
//
// bench.go holds the three verbs that EXECUTE a benchmark, apart from the nudge
// that only reads the checkout. Each one is a chain, and the chain is what the
// retired Make targets carried: measure the DUTs under Docker, append each
// result to the committed NDJSON history, and check the history for a
// regression.
//
// No standalone benchmark program is built. The runner cross-builds a linux le
// for the sender container, and the le running this command renders the report
// and runs the regression check as `le perf compare` and `le perf track`.
package perf

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/gaterun"
	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	"github.com/ze-software/ze/internal/le/interoplab"
	"github.com/ze-software/ze/internal/le/interoplab/suites"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	"github.com/ze-software/ze/internal/le/linuxle"
	"github.com/ze-software/ze/internal/perf"
	perfreport "github.com/ze-software/ze/internal/perf/report"
	"github.com/ze-software/ze/internal/test/perfrunner"
)

const (
	// runVerb measures every DUT the runner knows, or the ones named.
	runVerb = "run"
	// historyVerb appends the results of the last measurement to the history.
	historyVerb = "record history"
	// evidenceVerb is the release gate: measure ze, record it, fail on a regression.
	evidenceVerb = "record evidence"

	// dutKeyword selects the DUTs a run measures.
	dutKeyword = "dut"
	// stepKeyword selects one step of a run: stepBuild or stepTest.
	stepKeyword = "step"
	// stepBuild builds the DUT images and measures nothing.
	stepBuild = "build"
	// stepTest measures with the images that exist.
	stepTest = "test"

	// resultsDir is where the runner writes one <dut>.json per measured DUT.
	// It is a build output and .gitignore excludes it.
	resultsDir = "test/perf/results"

	// historyDir holds the committed NDJSON history the regression check reads.
	historyDir = "test/perf/history"

	// zeDUT is the device under test the release evidence gate measures.
	zeDUT = "ze"

	// measureAction and checkAction are the headings a person watching a run
	// reads. gaterun.Run announces the check; the measurement runs in this
	// process, so its heading is announced here.
	measureAction = "perf measure"
	checkAction   = "perf regression check"

	// jsonSuffix and ndjsonSuffix name the result and history file types.
	jsonSuffix   = ".json"
	ndjsonSuffix = ".ndjson"

	// historyOverlayFix and evidenceOverlayFix tell the operator how to rerun
	// without PERF_CONFIGS_DIR when an overlay result is refused.
	historyOverlayFix  = "env -u PERF_CONFIGS_DIR ./le perf run && ./le perf record history"
	evidenceOverlayFix = "env -u PERF_CONFIGS_DIR ./le perf record evidence"
)

// RunReport is the answer of the three verbs that execute a benchmark. It
// states what each step of the chain did, because a reader cannot recover any
// of it from the runner's streamed output.
type RunReport struct {
	// Action is the verb that produced this report.
	Action string `json:"action"`
	// Benchmarked names the DUTs the run measured. It is empty when the run
	// asked for every DUT the runner knows.
	Benchmarked []string `json:"benchmarked,omitempty"`
	// Built says the run built the DUT images and stopped there.
	Built bool `json:"built,omitempty"`
	// Appended names the history files the run added a result line to.
	Appended []string `json:"appended,omitempty"`
	// Checked is the history file the regression check read.
	Checked string `json:"checked,omitempty"`
	// Uncompared is the history file that holds one run, so the regression
	// check had nothing to compare it with and did not run. The run is
	// recorded all the same. Never set together with Checked.
	Uncompared string `json:"uncompared,omitempty"`
	// Recorded is the SHA written as "perf ran here", which clears the nudge.
	Recorded string `json:"recorded,omitempty"`
	// Error explains the step that failed.
	Error string `json:"error,omitempty"`
	// Writes says this action changed the tree.
	Writes bool `json:"writes"`
	// Code is the exit code of the first step that failed.
	Code int `json:"code"`
}

// Text renders the report for a person and ends with a newline.
//
// A failed run renders nothing: leaction.ReportError has already written the
// diagnosis to stderr, and restating it here would put that diagnosis into a
// piped document. The Error field carries it for `| json` and `| yaml`.
func (r RunReport) Text() string {
	if r.Error != "" {
		return ""
	}
	var tb textbuf.Buffer
	tb.Str("perf ").Str(r.Action).Str(": ")
	if r.Built {
		return tb.Str("built the DUT images; measured and recorded nothing\n").String()
	}
	if len(r.Benchmarked) > 0 {
		tb.Str("measured ").Join(r.Benchmarked, ", ").Str("; ")
	}
	if len(r.Appended) > 0 {
		tb.Str("appended ").Join(r.Appended, ", ").Str("; ")
	}
	if r.Checked != "" {
		tb.Str("no regression in ").Str(r.Checked).Str("; ")
	}
	if r.Uncompared != "" {
		tb.Str("no comparison was possible, because this is the only run in ").Str(r.Uncompared).
			Str(", so a regression cannot be detected until a second run is recorded; ")
	}
	return tb.Str("recorded ").Str(r.Recorded).Byte('\n').String()
}

// The four failures a chain step reports. Each names the step rather than the
// program under it, because the program has already written its own diagnosis
// to this terminal.
var (
	errMeasure    = errors.New("the Docker benchmark failed")
	errRegression = errors.New("the committed history shows a regression")
)

// markerError says the marker that clears the nudge was not written.
func markerError(marker Report) error {
	if marker.Error != "" {
		return errors.New(marker.Error)
	}
	return errors.New("the perf-run marker was not written")
}

// commandStep runs one command with the child on this terminal and answers its
// exit code. The regression check goes through it.
type commandStep func(action string, argv []string, dir string, environ []string) int

// suite is one call of the multi-DUT runner: the steps, the DUTs, and the two
// programs the runner needs, the le that renders the report and the tags of
// the linux le it cross-builds for the sender container.
type suite struct {
	Root      string
	Self      string
	LinuxTags string
	Steps     perfrunner.Steps
	DUTs      []string
}

// measureStep runs the multi-DUT Docker benchmark and answers its exit code.
type measureStep func(ctx context.Context, run suite) int

// kernelStep refuses a Docker daemon whose kernel lacks a feature Ze enrolls,
// probing with the linux ze at zePath.
type kernelStep func(ctx context.Context, zePath string) error

// stageStep builds the linux ze the ze DUT image carries into the checkout at
// root, for the Docker daemon's architecture.
type stageStep func(ctx context.Context, root string) error

// Bench is one benchmark chain over a checkout. The two process seams are
// fields so a package test pins what each verb runs without Docker, a compiler,
// or minutes of machine time. Self is the le running this command, which
// answers `perf compare` and `perf track` for the chain.
type Bench struct {
	Root      string
	Self      string
	LinuxTags string
	Toolchain gotoolchain.Toolchain
	Command   commandStep
	Measure   measureStep
	Kernel    kernelStep
	Stage     stageStep
}

// newBench answers a chain over the checkout this command was run in.
func newBench() (*Bench, error) {
	root, err := lepath.Root()
	if err != nil {
		return nil, err
	}
	toolchain, err := gotoolchain.New(root)
	if err != nil {
		return nil, err
	}
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	tags, err := linuxle.Tags(root)
	if err != nil {
		return nil, err
	}
	return &Bench{
		Root:      root,
		Self:      self,
		LinuxTags: tags,
		Toolchain: toolchain,
		Command:   streamCommand,
		Measure:   measureDUTs,
		Kernel:    dockerKernel,
		Stage:     stageZe,
	}, nil
}

// stagedZe answers the ze DUT's binary in this checkout: the ze the BGP lab
// stages, which test/interop/Dockerfile.ze copies into the DUT image, so it is
// the binary the kernel check probes with.
func (b *Bench) stagedZe() string {
	return interoplab.StagedZePath(b.Root, suites.BGPLabBinaries())
}

// runsZe answers whether a run of duts starts the ze DUT. An empty list selects
// every DUT, ze among them.
func runsZe(duts []string) bool {
	if len(duts) == 0 {
		return true
	}
	return slices.Contains(duts, zeDUT)
}

// dockerKernelTimeout bounds the Docker kernel check: the release query and
// the probe container, whose own bound is the interoplab probe timeout.
const dockerKernelTimeout = 3 * time.Minute

// perfKernelCapabilities declares the Docker host kernel capabilities required
// by the BGP perf benchmark. Like the BGP interop suite (interoplab/bgp), the
// perf DUT runs plain TCP BGP sessions and needs no special kernel features
// (plan/records/ruling-interop-scoped-kernel-capabilities.md).
var perfKernelCapabilities = interoplab.KernelCapabilitiesNone()

// dockerKernel is the production kernelStep: the scoped kernel preflight for
// the BGP perf lab (interoplab.DockerKernelFor over perfKernelCapabilities).
func dockerKernel(ctx context.Context, zePath string) error {
	ctx, cancel := context.WithTimeout(ctx, dockerKernelTimeout)
	defer cancel()

	return interoplab.DockerKernelFor(zePath, perfKernelCapabilities)(ctx, interoplab.NewDocker())
}

// stageZeTimeout bounds staging the ze DUT's binary: the daemon architecture
// query and one cross-compile of ze, whose own bound is five minutes.
const stageZeTimeout = 10 * time.Minute

// stageZe is the production stageStep: the cross-compile the BGP lab's own
// preflight runs (interoplab.StageBinaries over suites.BGPLabBinaries), so the ze the
// kernel check probes with and the DUT image carries is built from this
// checkout rather than left from an earlier run, or missing.
func stageZe(ctx context.Context, root string) error {
	ctx, cancel := context.WithTimeout(ctx, stageZeTimeout)
	defer cancel()

	return interoplab.StageBinaries(root, false, suites.BGPLabBinaries()...)(ctx, interoplab.NewDocker())
}

// streamCommand runs one command with the child on this terminal.
func streamCommand(action string, argv []string, dir string, environ []string) int {
	_, code := gaterun.Run(action, argv, dir, environ)
	return code
}

// measureDUTs runs the multi-DUT Docker benchmark in this process. The report
// is rendered by the le running this command, so no host benchmark program is
// built or looked up.
func measureDUTs(ctx context.Context, run suite) int {
	runner := perfrunner.New(run.Root, []string{run.Self, area, compareVerb}, os.Stdout, os.Stderr)
	runner.LinuxTags = run.LinuxTags
	return runner.Execute(ctx, run.Steps, run.DUTs)
}

// suite answers the runner call for these steps and DUTs over this checkout.
func (b *Bench) suite(steps perfrunner.Steps, duts []string) suite {
	return suite{Root: b.Root, Self: b.Self, LinuxTags: b.LinuxTags, Steps: steps, DUTs: duts}
}

// checkArgv answers the regression check over the ze DUT's committed history.
// That is the one series the release gate and .github/workflows/perf-nightly.yml
// both judge: the other DUTs are the comparison, not the subject.
func (b *Bench) checkArgv() []string {
	return []string{b.Self, area, trackVerb, "--check", b.historyFile(zeDUT)}
}

// historyFile answers one DUT's committed NDJSON history.
func (b *Bench) historyFile(dut string) string {
	var tb textbuf.Buffer
	return filepath.Join(b.Root, filepath.FromSlash(historyDir), tb.Str(dut).Str(ndjsonSuffix).String())
}

// runner answers the nudge marker writer over the same checkout.
func (b *Bench) runner() *Runner { return New(b.Root) }

// fail answers a report for a step that did not succeed.
func fail(action string, code int, err error) (RunReport, int) {
	leaction.ReportError(err)
	return RunReport{Action: action, Error: err.Error(), Writes: true, Code: code}, code
}

// Run runs the selected steps over the named DUTs. An empty list selects every
// DUT. A run that measured records the marker that clears the nudge; a run
// that only built the images records nothing, because nothing was measured.
//
// ctx is the command's root: canceling it stops the chain, and the
// benchmark still removes what it started.
func (b *Bench) Run(ctx context.Context, steps perfrunner.Steps, duts []string) (RunReport, int) {
	if err := validateDUTs(duts); err != nil {
		return fail(runVerb, 1, err)
	}
	// Image construction and runtime probing consume the same staged lab
	// binaries. Build-only must refresh them too, but starts no Ze container
	// and therefore needs no runtime kernel probe.
	if (steps.Build || steps.Test) && runsZe(duts) {
		if err := b.Stage(ctx, b.Root); err != nil {
			return fail(runVerb, 1, err)
		}
		if steps.Test {
			// Owner D-4: the Docker kernel must carry every feature Ze
			// enrolls before the DUT starts.
			if err := b.Kernel(ctx, b.stagedZe()); err != nil {
				return fail(runVerb, 1, err)
			}
		}
	}
	gaterun.Announce(measureAction)
	if code := b.Measure(ctx, b.suite(steps, duts)); code != 0 {
		return fail(runVerb, code, errMeasure)
	}
	if !steps.Test {
		return RunReport{Action: runVerb, Built: true, Writes: true}, 0
	}
	marker, code := b.runner().Record()
	if code != 0 {
		return fail(runVerb, code, markerError(marker))
	}
	return RunReport{Action: runVerb, Benchmarked: duts, Recorded: marker.Recorded, Writes: true}, 0
}

// HistoryRecord appends every result of the last measurement to its DUT's
// committed history, then records the marker. A result produced by a config
// overlay (PERF_CONFIGS_DIR) is refused so committed history stays comparable.
func (b *Bench) HistoryRecord() (RunReport, int) {
	results, err := b.results()
	if err != nil {
		return fail(historyVerb, 1, err)
	}
	appended, err := b.appendAll(results, historyOverlayFix)
	if err != nil {
		return fail(historyVerb, 1, err)
	}
	marker, code := b.runner().Record()
	if code != 0 {
		return fail(historyVerb, code, markerError(marker))
	}
	return RunReport{Action: historyVerb, Appended: appended, Recorded: marker.Recorded, Writes: true}, 0
}

// EvidenceRecord measures the ze DUT, appends its result to the committed
// history, and fails when that history shows a regression. It is the release
// evidence gate the retired ze-evidence-perf-record target carried. The first
// run of a history has nothing to be compared with, so it is recorded and the
// report says that no comparison was made: `perf track --check` refuses such a
// history, and that refusal is not a regression. An overlay
// configuration (PERF_CONFIGS_DIR) or an overlay result is refused before any
// history line is written.
func (b *Bench) EvidenceRecord(ctx context.Context) (RunReport, int) {
	if overlay := os.Getenv("PERF_CONFIGS_DIR"); overlay != "" {
		probe := perf.Result{ConfigDir: overlay}
		if probe.IsOverlayConfig() {
			return fail(evidenceVerb, 1, refuseOverlayResult("PERF_CONFIGS_DIR", probe.EffectiveConfigDir(), evidenceOverlayFix))
		}
	}
	if report, code := b.Run(ctx, bothSteps(), []string{zeDUT}); code != 0 {
		report.Action = evidenceVerb
		return report, code
	}
	appended, err := b.appendAll([]string{b.resultFile(zeDUT)}, evidenceOverlayFix)
	if err != nil {
		return fail(evidenceVerb, 1, err)
	}
	report := RunReport{
		Action:      evidenceVerb,
		Benchmarked: []string{zeDUT},
		Appended:    appended,
		Writes:      true,
	}
	history := b.historyFile(zeDUT)
	runs, err := recordedRuns(history)
	if err != nil {
		return fail(evidenceVerb, 1, err)
	}
	if runs < 2 {
		report.Uncompared = history
	} else {
		code := b.Command(checkAction, b.checkArgv(), b.Root, b.Toolchain.Environment(gotoolchain.EnvOptions{}))
		if code != 0 {
			return fail(evidenceVerb, code, errRegression)
		}
		report.Checked = history
	}
	marker, markerCode := b.runner().Record()
	if markerCode != 0 {
		return fail(evidenceVerb, markerCode, markerError(marker))
	}
	report.Recorded = marker.Recorded
	return report, 0
}

// recordedRuns answers how many runs a history holds, the one just appended
// included. It applies the validation the regression check applies, so a first
// run that no later run could be compared with is an error here, never a
// recorded success.
func recordedRuns(history string) (int, error) {
	raw, err := os.ReadFile(history) // #nosec G304 -- a history file this area owns
	if err != nil {
		return 0, unusableHistory(err, history)
	}
	results, err := perf.ReadNDJSON(bytes.NewReader(raw))
	if err != nil {
		return 0, unusableHistory(err, history)
	}
	if err := perfreport.ValidateResults(results); err != nil {
		return 0, unusableHistory(err, history)
	}
	return len(results), nil
}

// unusableHistory builds the operator error for a history no run can be
// compared in. The benchmark appends the run before this is known, so the text
// says to remove the bad line first.
func unusableHistory(cause error, history string) error {
	var problem textbuf.Buffer
	problem.Str("The recorded runs in ").Str(history).Str(" cannot be compared")
	return opererr.Wrap(cause, problem.String(),
		"The regression check refuses the whole history while one line of it is unusable. "+
			"Remove that line, then measure again", "./le perf record evidence")
}

// bothSteps is a run with no step keyword: build the images, then measure.
func bothSteps() perfrunner.Steps { return perfrunner.Steps{Build: true, Test: true} }

// stepsOf reads the step keyword. No keyword runs both steps. Any value other
// than stepBuild or stepTest is refused, naming the value, because running
// both steps on a typo would spend minutes of Docker on work nobody asked for.
func stepsOf(args leaction.Arguments) (perfrunner.Steps, error) {
	if !args.Has(stepKeyword) {
		return bothSteps(), nil
	}
	value := args.One(stepKeyword)
	switch value {
	case stepBuild:
		return perfrunner.Steps{Build: true}, nil
	case stepTest:
		return perfrunner.Steps{Test: true}, nil
	}
	var tb textbuf.Buffer
	return perfrunner.Steps{}, errors.New(tb.Str("step ").Quoted(value).
		Str(" is not a step of perf run; use ").Str(stepBuild).Str(" or ").Str(stepTest).String())
}

// resultFile answers one DUT's result from the last measurement.
func (b *Bench) resultFile(dut string) string {
	var tb textbuf.Buffer
	return filepath.Join(b.Root, filepath.FromSlash(resultsDir), tb.Str(dut).Str(jsonSuffix).String())
}

// results answers every result file the last measurement wrote, sorted.
//
// An empty directory is an error rather than an empty success: a caller asked
// for results to be recorded, and recording none of them is the failure this
// verb exists to report.
func (b *Bench) results() ([]string, error) {
	dir := filepath.Join(b.Root, filepath.FromSlash(resultsDir))
	found, err := filepath.Glob(filepath.Join(dir, "*"+jsonSuffix))
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, fmt.Errorf("no benchmark result in %s: run `le perf run` first", dir)
	}
	slices.Sort(found)
	return found, nil
}

type pendingHistoryLine struct {
	history string
	line    []byte
}

// refuseOverlayResult builds the operator error for a result or run produced
// with a config overlay instead of perf.DefaultConfigDir.
func refuseOverlayResult(source, configDir, fix string) error {
	var problem, why textbuf.Buffer
	problem.Str(source).Str(" was produced with config overlay ").Quoted(configDir)
	why.Str("overlay results (such as route-path or filter variants) are not comparable to the default ").
		Str(perf.DefaultConfigDir).Str(" series in ").Str(historyDir)
	return opererr.New(problem.String(), why.String(), fix)
}

// appendAll validates every result before writing any history file, then
// appends each result to its DUT's history and answers the files it wrote.
func (b *Bench) appendAll(results []string, overlayFix string) ([]string, error) {
	pending := make([]pendingHistoryLine, 0, len(results))
	for _, result := range results {
		entry, err := b.prepareResult(result, overlayFix)
		if err != nil {
			return nil, err
		}
		pending = append(pending, entry)
	}
	written := make([]string, 0, len(pending))
	for _, entry := range pending {
		if err := writeHistoryLine(entry.history, entry.line); err != nil {
			return nil, err
		}
		written = append(written, entry.history)
	}
	return written, nil
}

// prepareResult decodes and validates one result file, refusing truncated
// files and results produced by a config overlay, and returns the compacted
// NDJSON line with its destination history path.
func (b *Bench) prepareResult(result, overlayFix string) (pendingHistoryLine, error) {
	raw, err := os.ReadFile(result) // #nosec G304 -- a benchmark output this chain just wrote
	if err != nil {
		return pendingHistoryLine{}, err
	}
	var decoded perf.Result
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return pendingHistoryLine{}, fmt.Errorf("%s is not a benchmark result: %w", result, err)
	}
	if decoded.IsOverlayConfig() {
		return pendingHistoryLine{}, refuseOverlayResult(result, decoded.EffectiveConfigDir(), overlayFix)
	}
	var line bytes.Buffer
	if err := json.Compact(&line, raw); err != nil {
		return pendingHistoryLine{}, fmt.Errorf("%s: %w", result, err)
	}
	line.WriteByte('\n')

	history := b.historyFile(strings.TrimSuffix(filepath.Base(result), jsonSuffix))
	return pendingHistoryLine{history: history, line: line.Bytes()}, nil
}

func writeHistoryLine(history string, line []byte) error {
	if err := os.MkdirAll(filepath.Dir(history), 0o750); err != nil {
		return err
	}
	file, err := os.OpenFile(history, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) // #nosec G304 -- a history file this area owns
	if err != nil {
		return err
	}
	if _, err := file.Write(line); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

// validateDUTs refuses a name the runner does not know, before the chain spends
// a compile and a Docker image build on it.
func validateDUTs(duts []string) error {
	known := perfrunner.DUTs()
	names := make([]string, 0, len(known))
	for _, dut := range known {
		names = append(names, dut.Name)
	}
	for _, name := range duts {
		if !slices.Contains(names, name) {
			var tb textbuf.Buffer
			return fmt.Errorf("unknown DUT %q; use one of: %s", name, tb.Join(names, ", ").String())
		}
	}
	return nil
}

// splitDUTs reads the dut keyword's value, which names one DUT or several
// separated by spaces. That is the list the retired PERF_DUT variable carried.
func splitDUTs(value string) []string {
	return strings.Fields(value)
}
