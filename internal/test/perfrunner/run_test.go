package perfrunner

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
	"github.com/ze-software/ze/internal/perf"
)

// testReporter is the report argv the tests hand New: the le that `le perf run`
// passes, spelled as a developer types it.
var testReporter = []string{"le", "perf", "compare"}

func TestGenerateToFileNeverDestroysTheExistingReport(t *testing.T) {
	destination := filepath.Join(t.TempDir(), "report.html")
	if err := os.WriteFile(destination, []byte("OLD\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	failed := func(_ context.Context, stdout, _ io.Writer, _ string, _ []string, _ []string) error {
		_, _ = io.WriteString(stdout, "PARTIAL\n")
		return errors.New("generator failed")
	}
	var stderr strings.Builder
	if generateToFile(context.Background(), failed, []string{"le", "perf", "compare"}, destination, &stderr) {
		t.Fatal("failing generator reported success")
	}
	content, err := os.ReadFile(destination)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "OLD\n" {
		t.Fatalf("destination = %q, want original bytes", content)
	}
	if _, err := os.Stat(destination + ".new"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temporary file remains: %v", err)
	}
}

func TestGenerateToFilePublishesOnlyACompleteResult(t *testing.T) {
	destination := filepath.Join(t.TempDir(), "report.html")
	succeeded := func(_ context.Context, stdout, _ io.Writer, _ string, _ []string, _ []string) error {
		_, _ = io.WriteString(stdout, "HTML\n")
		return nil
	}
	if !generateToFile(context.Background(), succeeded, []string{"le", "perf", "compare"}, destination, io.Discard) {
		t.Fatal("successful generator reported failure")
	}
	content, err := os.ReadFile(destination)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "HTML\n" {
		t.Fatalf("destination = %q", content)
	}
}

func TestUnmeasuredDUTsReportsPartialFleetRuns(t *testing.T) {
	if got, want := unmeasuredDUTs([]string{"/tmp/ze.json", "/tmp/ze-propagation.json", "/tmp/bird.json"}), []string{"frr", "gobgp", "rustbgpd", "rustybgp", "freertr", "openbgpd"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("missing DUTs = %q, want %q", got, want)
	}
	all := make([]string, 0, len(DUTs()))
	for _, dut := range DUTs() {
		all = append(all, dut.Name+".json")
	}
	if got := unmeasuredDUTs(all); len(got) != 0 {
		t.Fatalf("whole fleet reports missing DUTs: %q", got)
	}
}

func TestConfigOverlayWinsPerFileWithoutReplacingDefaults(t *testing.T) {
	root := t.TempDir()
	runner := New(root, testReporter, io.Discard, io.Discard)
	overlay := filepath.Join(root, "overlay")
	if err := os.MkdirAll(overlay, 0o750); err != nil {
		t.Fatal(err)
	}
	runner.ConfigOverlay = overlay
	if err := os.WriteFile(filepath.Join(overlay, "ze.conf"), []byte("filter"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := runner.config("ze.conf"); got != filepath.Join(overlay, "ze.conf") {
		t.Fatalf("overlay config = %s", got)
	}
	if got := runner.config("bird.conf"); got != filepath.Join(root, "test", "perf", "configs", "bird.conf") {
		t.Fatalf("fallback config = %s", got)
	}
}

// fakeCall is one command the runner asked for, with the environment it set.
type fakeCall struct {
	argv []string
	env  []string
}

// dockerRecorder is the Docker process seam: it records every docker argv and
// answers through answer, or success. A command under an ended context fails
// the way the real client does when its context is canceled. A `le perf send`
// writes its result into results, as the sender container does through its
// /results mount: every route arrives unless received names the count for
// that result file, and the result records the pass its -sender-first flag
// selects, as perf.RunBenchmark does.
type dockerRecorder struct {
	commands [][]string
	answer   func([]string) (interoplab.ProcessResult, error)
	// checksumAnswer overrides only the Ze image binary query. An explicit
	// empty success remains empty so refusal tests cannot inherit a digest.
	checksumAnswer func() (interoplab.ProcessResult, error)
	results        string
	received       map[string]int
}

func (r *dockerRecorder) Run(ctx context.Context, command interoplab.ProcessCommand) (interoplab.ProcessResult, error) {
	r.commands = append(r.commands, command.Arguments)
	if err := ctx.Err(); err != nil {
		return interoplab.ProcessResult{ExitCode: -1}, err
	}
	if err := r.send(command.Arguments); err != nil {
		return interoplab.ProcessResult{ExitCode: -1}, err
	}
	argv := command.Arguments
	if len(argv) == 5 && argv[0] == interoplab.DockerExecutable && argv[1] == "exec" && argv[3] == "sha256sum" && argv[4] == "/usr/local/bin/ze" {
		if r.checksumAnswer != nil {
			return r.checksumAnswer()
		}
		return interoplab.ProcessResult{Stdout: strings.Repeat("a", 64) + "  /usr/local/bin/ze\n"}, nil
	}
	if r.answer == nil {
		return interoplab.ProcessResult{}, nil
	}
	return r.answer(command.Arguments)
}

// send writes the result a `le perf send` in argv would write, and nothing for
// any other command.
func (r *dockerRecorder) send(argv []string) error {
	at := slices.Index(argv, "send")
	if at < 1 || argv[at-1] != "perf" {
		return nil
	}
	flag := func(name string) string {
		if i := slices.Index(argv, name); i >= 0 && i+1 < len(argv) {
			return argv[i+1]
		}
		return ""
	}
	routes, err := strconv.Atoi(flag("--routes"))
	if err != nil {
		return err
	}
	name := filepath.Base(flag("--output"))
	received, short := r.received[name]
	if !short {
		received = routes
	}
	result := perf.Result{DUTName: flag("--dut-name"), DUTVersion: flag("--dut-version"), ConfigDir: flag("--config-dir"), Pass: perf.PassFor(slices.Contains(argv, "-sender-first")), RoutesSent: routes, RoutesReceived: received, RoutesLost: routes - received}
	data, err := json.Marshal(&result)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(r.results, 0o750); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(r.results, name), data, 0o600)
}

// recorded answers the commands recorded so far, one joined line each.
func (r *dockerRecorder) recorded() []string {
	lines := make([]string, 0, len(r.commands))
	for _, argv := range r.commands {
		lines = append(lines, strings.Join(argv, " "))
	}
	return lines
}

// fixtureRunner answers a Runner over a temporary checkout whose host
// commands succeed and whose Docker commands go to the returned recorder.
func fixtureRunner(t *testing.T, stderr io.Writer) (*Runner, *dockerRecorder) {
	t.Helper()
	runner := New(t.TempDir(), testReporter, io.Discard, stderr)
	// An image build reads its context before docker runs, so the interop
	// directory the non-ze DUTs build from exists, as it does in a checkout.
	if err := os.MkdirAll(runner.interopDir, 0o750); err != nil {
		t.Fatal(err)
	}
	runner.LinuxTags = "ze_le ze_bgp"
	runner.Run = func(context.Context, io.Writer, io.Writer, string, []string, []string) error { return nil }
	recorder := &dockerRecorder{results: runner.resultsDir}
	runner.Docker = interoplab.NewFixtureDocker(recorder)
	return runner, recorder
}

// TestPerfRunnerMountsLinuxLe pins AC-26 of
// spec-le-subject-first-command-tree at the runner's command seams: the
// cross-build of le is GOOS=linux, CGO_ENABLED=0 and the container's GOARCH,
// its output file is named le, the sender container mounts it at
// /usr/local/bin/le, the sender runs `le perf send`, and no command names a
// bin/ze-perf path. The Docker argv is read where the wrapper renders it.
func TestPerfRunnerMountsLinuxLe(t *testing.T) {
	runner, recorder := fixtureRunner(t, io.Discard)
	var calls []fakeCall
	runner.Run = func(_ context.Context, _, _ io.Writer, _ string, env, argv []string) error {
		calls = append(calls, fakeCall{argv: argv, env: env})
		return nil
	}

	if err := runner.buildLinuxBinary(t.Context()); err != nil {
		t.Fatalf("buildLinuxBinary: %v", err)
	}
	if _, ok := runner.runPerf(t.Context(), DUTs()[0], perf.PassLiveForwarding); !ok {
		t.Fatal("runPerf reported a failure over a fake that always succeeds")
	}

	build := calls[0]
	wantBuild := []string{"go", "build", "-tags", "ze_le ze_bgp", "-o", runner.LinuxBinary, "./cmd/ze"}
	if !reflect.DeepEqual(build.argv, wantBuild) {
		t.Fatalf("build argv = %q, want %q", build.argv, wantBuild)
	}
	for _, want := range []string{"GOOS=linux", "GOARCH=" + runtime.GOARCH, "CGO_ENABLED=0"} {
		if !slices.Contains(build.env, want) {
			t.Errorf("the cross-build environment lacks %s", want)
		}
	}
	if filepath.Base(runner.LinuxBinary) != "le" {
		t.Errorf("the linux binary is %s; the container selects the personality from the name le", runner.LinuxBinary)
	}

	var mounted, sent bool
	for _, joined := range recorder.recorded() {
		if strings.Contains(joined, " create --pull=never ") && strings.Contains(joined, "-v "+runner.LinuxBinary+":"+containerLe+":ro") {
			mounted = true
		}
		if strings.Contains(joined, containerLe+" perf send --dut-addr") {
			sent = true
		}
	}
	if !mounted {
		t.Errorf("no docker run mounts %s at %s: %q", runner.LinuxBinary, containerLe, recorder.recorded())
	}
	if !sent {
		t.Errorf("the sender never runs `le perf send`: %q", recorder.recorded())
	}
	for _, argv := range append(recorder.commands, build.argv) {
		for _, word := range argv {
			if strings.Contains(word, filepath.Join("bin", "ze-perf")) {
				t.Errorf("a command names a bin/ze-perf path: %q", argv)
			}
		}
	}
}

// TestPerfContainersCarryTheirFlagsAndLabels pins the DUT and sender argv
// through the wrapper: the network, address, capabilities, mounts,
// environment and command the runner's own docker argv carried, plus the
// owner labels that let cleanup find a container a dead run left.
func TestPerfContainersCarryTheirFlagsAndLabels(t *testing.T) {
	runner, recorder := fixtureRunner(t, io.Discard)
	runner.GCTrace, runner.PProf, runner.PProfPort = true, true, 6060
	if err := runner.startDUT(t.Context(), DUTs()[0]); err != nil {
		t.Fatalf("startDUT: %v", err)
	}
	if _, ok := runner.runPerf(t.Context(), DUTs()[0], perf.PassLiveForwarding); !ok {
		t.Fatal("runPerf failed over a fake that always succeeds")
	}
	lines := recorder.recorded()
	if len(lines) != 9 {
		t.Fatalf("Docker command count = %d, want the six existing operations, a start after each of the two creates, and one binary identity read: %q", len(lines), lines)
	}
	if want := "docker start " + runner.containerName(dutZE); lines[1] != want {
		t.Errorf("DUT start = %q, want %q", lines[1], want)
	}
	if want := "docker exec " + runner.containerName(dutZE) + " sha256sum /usr/local/bin/ze"; lines[2] != want {
		t.Errorf("Ze binary identity exec = %q, want %q", lines[2], want)
	}
	for _, want := range []string{
		"docker create --pull=never --name " + runner.containerName("ze") + " --label ze.lab",
		"--network " + runner.network + " --ip 172.31.0.2 --cap-add NET_ADMIN",
		"-v " + runner.config("ze.conf") + ":/etc/ze/bgp.conf:ro",
		"-e GODEBUG=gctrace=1",
		"ze-interop --pprof 127.0.0.1:6060 start /etc/ze/bgp.conf",
	} {
		if !strings.Contains(lines[0], want) {
			t.Errorf("DUT argv %q lacks %q", lines[0], want)
		}
	}
	for _, want := range []string{
		"docker create --pull=never --name " + runner.senderName() + " --label ze.lab",
		"--network " + runner.network + " --ip 172.31.0.10 --cap-add NET_ADMIN",
		"-v " + runner.resultsDir + ":/results ",
		"alpine:3.24.3 sleep 3600",
	} {
		if !strings.Contains(lines[3], want) {
			t.Errorf("sender argv %q lacks %q", lines[3], want)
		}
	}
	if want := "docker start " + runner.senderName(); lines[4] != want {
		t.Errorf("sender start = %q, want %q", lines[4], want)
	}
	if want := "docker exec " + runner.senderName() + " ip addr add 172.31.0.11/24 dev eth0"; lines[5] != want {
		t.Errorf("receiver address exec = %q, want %q", lines[5], want)
	}
	if want := "docker rm -f " + runner.senderName(); lines[len(lines)-1] != want {
		t.Errorf("the sender is not removed after the measurement: last command %q", lines[len(lines)-1])
	}
}

// TestPerfRemovalFailureIsReportedAndFailsTheRun pins AC-12: a container or
// network removal that fails is named on stderr with the cleanup command and
// makes Execute answer 1, rather than being discarded.
func TestPerfRemovalFailureIsReportedAndFailsTheRun(t *testing.T) {
	var stderr strings.Builder
	runner, recorder := fixtureRunner(t, &stderr)
	// Bird is measured, so the exit code is the removal's alone: a run of
	// skips fails by itself and would hide a removal that no longer counts.
	recorder.answer = func(argv []string) (interoplab.ProcessResult, error) {
		if slices.Contains(argv, "{{.State.Running}}") {
			return interoplab.ProcessResult{Stdout: "true\n"}, nil
		}
		if slices.Equal(argv[1:3], []string{"network", "rm"}) {
			return interoplab.ProcessResult{ExitCode: 1, Stderr: "Error response from daemon: network has active endpoints"}, nil
		}
		return interoplab.ProcessResult{}, nil
	}
	if code := runner.Execute(t.Context(), Steps{Test: true}, []string{"bird"}); code != 1 {
		t.Fatalf("Execute = %d over a network that could not be removed, want 1", code)
	}
	for _, want := range []string{"error: remove network " + runner.network, "network has active endpoints", cleanupCommand} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("stderr %q lacks %q", stderr.String(), want)
		}
	}

	stderr.Reset()
	recorder.answer = func(argv []string) (interoplab.ProcessResult, error) {
		if argv[1] == "rm" {
			return interoplab.ProcessResult{ExitCode: 1, Stderr: "Error response from daemon: device or resource busy"}, nil
		}
		return interoplab.ProcessResult{}, nil
	}
	runner.removalFailed = false
	runner.runPerf(t.Context(), DUTs()[1], perf.PassLiveForwarding)
	if !runner.removalFailed {
		t.Error("a sender removal that failed did not fail the run")
	}
	if want := "error: remove container " + runner.senderName(); !strings.Contains(stderr.String(), want) {
		t.Errorf("stderr %q lacks %q", stderr.String(), want)
	}
}

// TestPerfRemovalNamesTheFixOnce pins review round 7 ISSUE 3: the stderr line
// for a container this run could not remove names the cleanup command exactly
// once, whether the removal error already carries it (a DUT still settling
// after a refused start) or not (a plain refused removal).
// METHOD: the DUT's `docker run` is refused after the daemon may have created
// it, so the start leaves the unsettled mark; the first `docker rm -f` answers
// the name absent, every later one is refused busy, and the inspect finds the
// container. The plain case refuses the same start, then every removal busy
// with the container present, so the first removal takes the mark and fails.
// The cleanup command is counted on the "error: remove container" line.
// PREVENTS: the fix printed twice, once by the error and once by the runner.
func TestPerfRemovalNamesTheFixOnce(t *testing.T) {
	for _, row := range []struct {
		name     string
		settling bool
	}{
		{name: "settling after a refused start", settling: true},
		{name: "plain refused removal", settling: false},
	} {
		t.Run(row.name, func(t *testing.T) {
			var stderr strings.Builder
			runner, recorder := fixtureRunner(t, &stderr)
			dut := runner.containerName("ze")
			removals := 0
			recorder.answer = func(argv []string) (interoplab.ProcessResult, error) {
				// The runtime creates the task when the container starts.
				if argv[1] == "start" && slices.Contains(argv, dut) {
					return interoplab.ProcessResult{ExitCode: 125, Stderr: "OCI runtime create failed"}, nil
				}
				if argv[1] == "rm" && argv[len(argv)-1] == dut {
					removals++
					if row.settling && removals == 1 {
						// Docker 29.9 answers an absent name with exit 0 and no output.
						return interoplab.ProcessResult{}, nil
					}
					return interoplab.ProcessResult{ExitCode: 1, Stderr: "Error response from daemon: device or resource busy"}, nil
				}
				if slices.Equal(argv[1:3], []string{"container", "inspect"}) {
					return interoplab.ProcessResult{Stdout: "abc\n"}, nil
				}
				return interoplab.ProcessResult{}, nil
			}
			runner.Execute(t.Context(), Steps{Test: true}, []string{"ze"})
			var line string
			for candidate := range strings.Lines(stderr.String()) {
				if strings.Contains(candidate, "error: remove container "+dut) {
					line = candidate
				}
			}
			if line == "" {
				t.Fatalf("stderr names no failed removal of %s: %q", dut, stderr.String())
			}
			if settled := strings.Contains(line, "was created after its start failed"); settled != row.settling {
				t.Fatalf("settling removal error = %v, want %v: %q", settled, row.settling, line)
			}
			if got := strings.Count(line, cleanupCommand); got != 1 {
				t.Errorf("the removal line names %q %d times, want once: %q", cleanupCommand, got, line)
			}
		})
	}
}

// TestPerfInterruptedRunRemovesWhatItStarted pins AC-8 at the runner: when the
// root context ends while a DUT is up, the DUT and the network are still
// removed, on a context the cancellation does not reach, and the run fails.
func TestPerfInterruptedRunRemovesWhatItStarted(t *testing.T) {
	var stderr strings.Builder
	runner, recorder := fixtureRunner(t, &stderr)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	recorder.answer = func(argv []string) (interoplab.ProcessResult, error) {
		if argv[1] == "create" && slices.Contains(argv, runner.containerName("ze")) {
			cancel()
		}
		return interoplab.ProcessResult{}, nil
	}
	if code := runner.Execute(ctx, Steps{Test: true}, []string{"ze"}); code != 1 {
		t.Fatalf("Execute = %d after the root context ended, want 1", code)
	}
	lines := recorder.recorded()
	for _, want := range []string{"docker rm -f " + runner.containerName("ze"), "docker network rm " + runner.network} {
		if !slices.Contains(lines, want) {
			t.Errorf("an interrupted run did not run %q: %q", want, lines)
		}
	}
	if strings.Contains(stderr.String(), "error: remove") {
		t.Errorf("a removal failed under the canceled root: %q", stderr.String())
	}
}

// TestPerfRunnerRefusesALinuxBuildWithoutTags keeps a caller that forgot the
// tags from building a featureless le that answers "unknown command".
func TestPerfRunnerRefusesALinuxBuildWithoutTags(t *testing.T) {
	runner := New(t.TempDir(), testReporter, io.Discard, io.Discard)
	runner.Run = func(context.Context, io.Writer, io.Writer, string, []string, []string) error {
		t.Fatal("the runner built with no tags")
		return nil
	}
	if err := runner.buildLinuxBinary(t.Context()); err == nil {
		t.Fatal("buildLinuxBinary accepted empty LinuxTags")
	}
}

// VALIDATES: a build-only run whose image build fails exits 1 and names the
// DUT and the build error on stderr, and claims no image was built; a run
// that also tests fails the same way, with an error rather than a warning.
// METHOD: the Docker recorder refuses every `docker build` (and, for the
// test run, answers the image absent), and Execute runs the freertr DUT
// with the build step alone, then with both steps.
// PREVENTS: `./le perf run step build` exiting 0 and reporting the images
// built when no image was built.
func TestBuildOnlyRunFailsWhenAnImageBuildFails(t *testing.T) {
	var stderr, stdout strings.Builder
	runner, recorder := fixtureRunner(t, &stderr)
	runner.Stdout = &stdout
	recorder.answer = func(argv []string) (interoplab.ProcessResult, error) {
		if argv[1] == "build" {
			return interoplab.ProcessResult{ExitCode: 1, Stderr: "unknown flag: --build-context"}, nil
		}
		if slices.Equal(argv[1:3], []string{"image", "inspect"}) {
			return interoplab.ProcessResult{ExitCode: 1, Stderr: "Error response from daemon: No such image: " + argv[len(argv)-1]}, nil
		}
		return interoplab.ProcessResult{}, nil
	}
	if code := runner.Execute(t.Context(), Steps{Build: true}, []string{"freertr"}); code != 1 {
		t.Fatalf("Execute(build only) = %d after the freertr build failed, want 1", code)
	}
	for _, want := range []string{"freertr", "unknown flag: --build-context", "FAIL"} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("stderr %q lacks %q", stderr.String(), want)
		}
	}
	if strings.Contains(stderr.String(), "warning") {
		t.Errorf("a build-only failure was reported as a warning: %q", stderr.String())
	}
	if strings.Contains(strings.ToLower(stdout.String()), "built") {
		t.Errorf("stdout claims an image was built: %q", stdout.String())
	}

	stderr.Reset()
	if code := runner.Execute(t.Context(), Steps{Build: true, Test: true}, []string{"freertr"}); code != 1 {
		t.Errorf("Execute(build and test) = %d after the freertr build failed, want 1", code)
	}
	if !strings.Contains(stderr.String(), "error: freertr image build failed") {
		t.Errorf("a test run did not report the build failure as an error: %q", stderr.String())
	}
}

// VALIDATES: a run that builds and tests, whose ze image build fails, still
// measures the DUT that built, never measures the image ze left from an
// earlier run, marks ze FAIL in the summary with the build's cause, prints no
// PASS line and exits 1.
// METHOD: the Docker recorder refuses the ze build, answers every image
// present (a stale ze image included) and every container running; Execute
// runs ze and bird with both steps. Stdout is the summary; the recorder
// shows which containers were started.
// PREVENTS: `./le perf run dut ze` printing "PASS  1 skipped: ze" and
// exiting 0 for a run that measured nothing.
func TestTestRunFailsADUTWhoseImageWasNotMade(t *testing.T) {
	var stderr, stdout strings.Builder
	runner, recorder := fixtureRunner(t, &stderr)
	runner.Stdout = &stdout
	recorder.answer = func(argv []string) (interoplab.ProcessResult, error) {
		zeBuild := slices.ContainsFunc(argv, func(word string) bool { return strings.HasSuffix(word, "Dockerfile.ze") })
		if argv[1] == "build" && zeBuild {
			return interoplab.ProcessResult{ExitCode: 1, Stderr: "failed to solve: process exited with code 2"}, nil
		}
		if argv[1] == "build" {
			return interoplab.ProcessResult{Stdout: "sha256:" + strings.Repeat("ab", 32) + "\n"}, nil
		}
		if slices.Contains(argv, "{{.State.Running}}") {
			return interoplab.ProcessResult{Stdout: "true\n"}, nil
		}
		return interoplab.ProcessResult{}, nil
	}
	if code := runner.Execute(t.Context(), Steps{Build: true, Test: true}, []string{"ze", "bird"}); code != 1 {
		t.Errorf("Execute(build and test) = %d after the ze build failed, want 1", code)
	}
	var summary string
	for line := range strings.Lines(stdout.String()) {
		if strings.HasPrefix(line, "PASS") {
			t.Errorf("a run with a DUT whose image was not made printed a PASS line: %q", line)
		}
		if strings.HasPrefix(line, "FAIL") {
			summary = line
		}
	}
	for _, want := range []string{"1 passed", "1 failed: ze"} {
		if !strings.Contains(summary, want) {
			t.Errorf("summary %q lacks %q; stdout %q", summary, want, stdout.String())
		}
	}
	if strings.Contains(summary, "skipped") {
		t.Errorf("the summary counts ze as skipped: %q", summary)
	}
	for _, want := range []string{"ze: no image was made: ze image build failed", "process exited with code 2"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("the summary does not give ze's cause %q: %q", want, stdout.String())
		}
	}
	started := func(dut string) bool {
		return slices.ContainsFunc(recorder.recorded(), func(joined string) bool {
			return strings.Contains(joined, " create --pull=never ") && strings.Contains(joined, runner.containerName(dut))
		})
	}
	if started("ze") {
		t.Error("the run started a ze container from the image an earlier run left")
	}
	if !started("bird") {
		t.Errorf("the run did not measure bird, whose image built: %q", recorder.recorded())
	}
}

// VALIDATES: a test run in which every selected DUT is skipped, because no
// image exists and the run built none, fails: no PASS line, a FAIL naming the
// skipped DUTs and the build command, exit 1.
// METHOD: the Docker recorder answers every image absent; Execute runs ze and
// bird with the test step alone.
// PREVENTS: a run that measured nothing reporting PASS and exiting 0.
func TestTestRunOfOnlySkippedDUTsFails(t *testing.T) {
	var stdout strings.Builder
	runner, recorder := fixtureRunner(t, io.Discard)
	runner.Stdout = &stdout
	recorder.answer = func(argv []string) (interoplab.ProcessResult, error) {
		if slices.Equal(argv[1:3], []string{"image", "inspect"}) {
			return interoplab.ProcessResult{ExitCode: 1, Stderr: "Error response from daemon: No such image: " + argv[len(argv)-1]}, nil
		}
		return interoplab.ProcessResult{}, nil
	}
	if code := runner.Execute(t.Context(), Steps{Test: true}, []string{"ze", "bird"}); code != 1 {
		t.Errorf("Execute(test) = %d with every DUT skipped, want 1", code)
	}
	if strings.Contains(stdout.String(), "PASS") {
		t.Errorf("a run that measured nothing printed PASS: %q", stdout.String())
	}
	for _, want := range []string{"FAIL  no DUT was measured", "2 skipped: ze bird", `./le perf run step build dut "ze bird"`} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("stdout %q lacks %q", stdout.String(), want)
		}
	}
	if strings.Contains(stdout.String(), "env -u NO_BUILD") {
		t.Errorf("the build command unsets a NO_BUILD this run never set: %q", stdout.String())
	}

	// Under NO_BUILD the plain build command would build nothing, so the
	// command printed MUST unset it.
	stdout.Reset()
	runner.NoBuild = true
	if code := runner.Execute(t.Context(), Steps{Build: true, Test: true}, []string{"ze", "bird"}); code != 1 {
		t.Errorf("Execute(NO_BUILD, build and test) = %d with every DUT skipped, want 1", code)
	}
	if want := `env -u NO_BUILD ./le perf run step build dut "ze bird"`; !strings.Contains(stdout.String(), want) {
		t.Errorf("stdout %q lacks %q", stdout.String(), want)
	}
}

// VALIDATES: a build-only run under NO_BUILD=1, which would build nothing, is
// refused: exit 1, stderr names NO_BUILD as the reason and gives the command
// that unsets it, and nothing claims an image was built. Docker is never asked
// to build.
// METHOD: Execute with the build step alone over a runner whose NoBuild is
// set, once with named DUTs and once with none (every DUT).
// PREVENTS: `NO_BUILD=1 ./le perf run step build` exiting 0 with "built the
// DUT images" when it built none.
func TestBuildOnlyRunUnderNoBuildIsRefused(t *testing.T) {
	for _, row := range []struct {
		names []string
		fix   string
	}{
		{names: []string{"ze"}, fix: `env -u NO_BUILD ./le perf run step build dut "ze"`},
		{names: nil, fix: "env -u NO_BUILD ./le perf run step build\n"},
	} {
		var stderr, stdout strings.Builder
		runner, recorder := fixtureRunner(t, &stderr)
		runner.Stdout = &stdout
		runner.NoBuild = true
		if code := runner.Execute(t.Context(), Steps{Build: true}, row.names); code != 1 {
			t.Errorf("Execute(NO_BUILD, build only, %q) = %d, want 1", row.names, code)
		}
		for _, want := range []string{"NO_BUILD", row.fix} {
			if !strings.Contains(stderr.String(), want) {
				t.Errorf("stderr %q lacks %q", stderr.String(), want)
			}
		}
		if strings.Contains(strings.ToLower(stdout.String()), "built") {
			t.Errorf("stdout claims an image was built: %q", stdout.String())
		}
		for _, joined := range recorder.recorded() {
			if strings.HasPrefix(joined, "docker build") {
				t.Errorf("a NO_BUILD run asked Docker to build: %q", joined)
			}
		}
	}
}

// TestExecuteRefusesARunWithNoStep keeps an empty step selection from
// answering success over no work.
func TestExecuteRefusesARunWithNoStep(t *testing.T) {
	runner := New(t.TempDir(), testReporter, io.Discard, io.Discard)
	if code := runner.Execute(t.Context(), Steps{}, nil); code != 2 {
		t.Fatalf("Execute(no step) = %d, want 2", code)
	}
}

// VALIDATES: a DUT run the daemon refuses because another container holds the
// name records nothing for cleanup, while a run docker issued and failed for
// another reason is still removed (the daemon may have created it).
// Method: the DUT's `docker create` (a taken name) or `docker start` (a
// runtime refusal) answered with each failure over the recorder.
// PREVENTS: cleanup rm -f'ing a container another process owns.
func TestPerfStartContainerRecordsOnlyWhatItMayHaveCreated(t *testing.T) {
	for _, row := range []struct {
		name    string
		verb    string
		stderr  string
		removed bool
	}{
		{name: "name taken", verb: "create", stderr: `Conflict. The container name "/x" is already in use by container "c0".`},
		{name: "start failed", verb: "start", stderr: "OCI runtime create failed", removed: true},
	} {
		t.Run(row.name, func(t *testing.T) {
			runner, recorder := fixtureRunner(t, io.Discard)
			recorder.answer = func(argv []string) (interoplab.ProcessResult, error) {
				if argv[1] == row.verb && slices.Contains(argv, runner.containerName("ze")) {
					return interoplab.ProcessResult{ExitCode: 125, Stderr: row.stderr}, nil
				}
				if argv[1] == "rm" {
					// Docker prints the name of the created container it removed.
					return interoplab.ProcessResult{Stdout: argv[len(argv)-1] + "\n"}, nil
				}
				return interoplab.ProcessResult{}, nil
			}
			runner.Execute(t.Context(), Steps{Test: true}, []string{"ze"})
			removed := slices.Contains(recorder.recorded(), "docker rm -f "+runner.containerName("ze"))
			if removed != row.removed {
				t.Errorf("removed = %v, want %v: %q", removed, row.removed, recorder.recorded())
			}
		})
	}
}

// VALIDATES: a DUT whose measurement lost a route fails the run: exit 1, no
// PASS line, a FAIL counting it as failed, a cause line naming the pass and
// how many routes of how many arrived, and its result never reaches the
// comparison. The same holds for the ze propagation pass, while a complete
// pass of the same DUT is still rendered.
// METHOD: the sender fixture writes a result that lost routes for one pass;
// Execute runs the test step over ze and bird; the reporter seam records every
// result set it is asked to render.
// PREVENTS: `./le perf run dut ze` printing PASS and a table of 0ms values for
// a DUT that forwarded nothing, and recording the commit as measured.
func TestTestRunFailsADUTThatLostRoutes(t *testing.T) {
	cases := []struct {
		name     string
		short    string
		pass     string
		rendered []string
	}{
		{"measurement", "ze.json", "the measurement", []string{"bird.json"}},
		{"propagation pass", "ze-propagation.json", "the propagation pass", []string{"ze.json", "bird.json"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var stdout strings.Builder
			runner, recorder := fixtureRunner(t, io.Discard)
			runner.Stdout = &stdout
			runner.Routes = 1000
			recorder.received = map[string]int{tc.short: 0}
			recorder.answer = func(argv []string) (interoplab.ProcessResult, error) {
				if slices.Contains(argv, "{{.State.Running}}") {
					return interoplab.ProcessResult{Stdout: "true\n"}, nil
				}
				return interoplab.ProcessResult{}, nil
			}
			var rendered [][]string
			runner.Run = func(_ context.Context, _, _ io.Writer, _ string, _, argv []string) error {
				if slices.Contains(argv, "compare") {
					rendered = append(rendered, argv)
				}
				return nil
			}
			if code := runner.Execute(t.Context(), Steps{Test: true}, []string{"ze", "bird"}); code != 1 {
				t.Errorf("Execute(test) = %d with ze losing every route, want 1", code)
			}
			var summary string
			for line := range strings.Lines(stdout.String()) {
				if strings.HasPrefix(line, "PASS") {
					t.Errorf("a run whose DUT lost routes printed a PASS line: %q", line)
				}
				if strings.HasPrefix(line, "FAIL") {
					summary = line
				}
			}
			for _, want := range []string{"1 passed", "1 failed: ze"} {
				if !strings.Contains(summary, want) {
					t.Errorf("summary %q lacks %q; stdout %q", summary, want, stdout.String())
				}
			}
			for _, want := range []string{"ze: " + tc.pass + " lost routes: 0 of 1000 routes reached the receiver", `./le perf run dut "ze"`} {
				if !strings.Contains(stdout.String(), want) {
					t.Errorf("stdout lacks %q: %q", want, stdout.String())
				}
			}
			if len(rendered) == 0 {
				t.Fatal("the run rendered no comparison, want the complete results rendered")
			}
			for _, argv := range rendered {
				var names []string
				for _, word := range argv {
					if strings.HasSuffix(word, ".json") {
						names = append(names, filepath.Base(word))
					}
				}
				if !reflect.DeepEqual(names, tc.rendered) {
					t.Errorf("rendered %q, want %q: a result that lost routes MUST NOT reach the comparison", names, tc.rendered)
				}
			}
		})
	}
}

// VALIDATES: AC-11 "the perf runner over a ze run whose propagation pass lost
// routes: the summary line names the pass with the same words as today (the
// propagation pass), derived from the one declaration; the file is still
// ze-propagation.json".
// METHOD: pin the declaration's spellings to today's words, then run the test
// step over ze with the propagation pass losing every route, and read back
// each result file the sender fixture wrote: the file the declaration names
// for a pass holds a result of that pass, which the fixture derives from the
// -sender-first flag the runner passed.
// PREVENTS: the runner spelling a pass a second time, so a renamed pass or a
// changed flag leaves the summary, the file name and the recorded pass
// disagreeing.
func TestRunnerNamesPassFromDeclaration(t *testing.T) {
	spellings := []struct {
		pass   perf.Pass
		file   string
		phrase string
	}{
		{perf.PassLiveForwarding, "ze.json", "the measurement"},
		{perf.PassRIBPropagation, "ze-propagation.json", "the propagation pass"},
	}
	for _, s := range spellings {
		if got, err := s.pass.ResultFile("ze"); err != nil || got != s.file {
			t.Errorf("%v.ResultFile(ze) = %q, %v, want %q", s.pass, got, err, s.file)
		}
		if got := s.pass.Phrase(); got != s.phrase {
			t.Errorf("%v.Phrase() = %q, want %q", s.pass, got, s.phrase)
		}
	}

	var stdout strings.Builder
	runner, recorder := fixtureRunner(t, io.Discard)
	runner.Stdout = &stdout
	runner.Routes = 1000
	recorder.received = map[string]int{"ze-propagation.json": 0}
	recorder.answer = func(argv []string) (interoplab.ProcessResult, error) {
		if slices.Contains(argv, "{{.State.Running}}") {
			return interoplab.ProcessResult{Stdout: "true\n"}, nil
		}
		return interoplab.ProcessResult{}, nil
	}
	if code := runner.Execute(t.Context(), Steps{Test: true}, []string{"ze"}); code != 1 {
		t.Errorf("Execute(test) = %d with the propagation pass losing every route, want 1", code)
	}
	want := "ze: " + perf.PassRIBPropagation.Phrase() + " lost routes: 0 of 1000 routes reached the receiver"
	if !strings.Contains(stdout.String(), want) {
		t.Errorf("stdout lacks %q: %q", want, stdout.String())
	}
	for _, s := range spellings {
		data, err := os.ReadFile(filepath.Join(runner.resultsDir, s.file))
		if err != nil {
			t.Fatalf("the runner wrote no %s result: %v", s.pass, err)
		}
		var result perf.Result
		if err := json.Unmarshal(data, &result); err != nil {
			t.Fatalf("result %s does not parse: %v", s.file, err)
		}
		if result.Pass != s.pass {
			t.Errorf("%s holds a %v result, want %v: the runner's -sender-first flag disagrees with the file name", s.file, result.Pass, s.pass)
		}
	}
}

// VALIDATES: an unnamed pass reaches no result file: runPerf refuses it before
// any Docker command, so no sender starts, rather than writing under the live-forwarding name.
// METHOD: call runPerf with PassUnrecorded and read what the Docker seam saw.
// PREVENTS: an unrecorded pass measured into <dut>.json and read back as the
// live-forwarding pass.
func TestRunPerfRefusesAnUnnamedPass(t *testing.T) {
	var stderr strings.Builder
	runner, recorder := fixtureRunner(t, &stderr)
	if _, ok := runner.runPerf(t.Context(), DUTs()[0], perf.PassUnrecorded); ok {
		t.Fatal("runPerf answered a result for PassUnrecorded, want false")
	}
	if !strings.Contains(stderr.String(), "has no result file") {
		t.Errorf("stderr %q does not name the refusal", stderr.String())
	}
	if lines := recorder.recorded(); len(lines) != 0 {
		t.Errorf("runPerf ran Docker commands for an unnamed pass: %q", lines)
	}
}

// VALIDATES: spec-fib-dummy AC-19, A-11 -- when the mounted ze.conf holds
// `fib { dummy { } }`, Runner.measureDUT reads `show fib dummy | counters`
// before and after each pass (live-forwarding and rib-propagation), verifies
// `routes-held` returns to its pre-pass value (including non-zero pre-pass
// values) and `installs`/`removals` each rise by routes * (1 + repeat), and
// records an `incompleteRun` naming the pass on a short rise, an unsettled
// `routes-held` at the bound, or an unanswered command; when ze.conf holds no
// `fib dummy`, measureDUT runs zero counter execs. Also verifies `--config-dir`
// reaches the written result JSON.
// METHOD: drive Runner.measureDUT with scripted execDUT responses over a
// temporary checkout whose ze.conf either holds `fib { dummy { } }` (in an
// overlay) or omits it (with a commented-out fib dummy block).
// PREVENTS: a route-path perf run passing when routes bypassed fib-dummy,
// leaving routes stuck held after a pass, or running counter execs against a
// route-server DUT that has no fib-dummy plugin.
func TestRoutesHeldCheckJudgesEachPass(t *testing.T) {
	const (
		fibDummyConf      = "fib {\n\tdummy { }\n}\nbgp {\n\tfilter { import { final accept; } export { final accept; } }\n}\n"
		noDummyConf       = "# fib { dummy { } }\nbgp {\n\tfilter { import { final accept; } export { final accept; } }\n}\n"
		countersZero      = `{"forwarding":"none","routes-held":0,"installs":0,"removals":0}`
		countersPassOne   = `{"forwarding":"none","routes-held":0,"installs":400,"removals":400}`
		countersPassTwo   = `{"forwarding":"none","routes-held":0,"installs":800,"removals":800}`
		expectedRiseLabel = "400"
	)

	type execReply struct {
		stdout string
		err    error
	}

	setupRunner := func(t *testing.T, conf string, useOverlay bool) *Runner {
		t.Helper()
		var stdout strings.Builder
		runner, recorder := fixtureRunner(t, io.Discard)
		runner.Stdout = &stdout
		runner.Routes = 100
		runner.Repeat = 3 // expectedRise = 100 * (1 + 3) = 400
		runner.waitAfterStart = func(context.Context) error { return nil }
		runner.counterPollInterval = time.Millisecond
		runner.counterSettleTimeout = 15 * time.Millisecond
		recorder.answer = func(argv []string) (interoplab.ProcessResult, error) {
			if slices.Contains(argv, "{{.State.Running}}") {
				return interoplab.ProcessResult{Stdout: "true\n"}, nil
			}
			return interoplab.ProcessResult{}, nil
		}

		dir := runner.configDir
		if useOverlay {
			dir = filepath.Join(runner.Root, "test", "perf", "configs-route-path")
			runner.ConfigOverlay = dir
		}
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "ze.conf"), []byte(conf), 0o600); err != nil {
			t.Fatal(err)
		}
		return runner
	}

	scripted := func(t *testing.T, replies []execReply) (func(context.Context, string, []string) (string, error), *int) {
		t.Helper()
		calls := 0
		fn := func(_ context.Context, _ string, command []string) (string, error) {
			joined := strings.Join(command, " ")
			if !strings.Contains(joined, fibDummyCountersCommand) {
				t.Errorf("unexpected DUT exec command: %q", joined)
			}
			idx := calls
			calls++
			if idx >= len(replies) {
				return replies[len(replies)-1].stdout, replies[len(replies)-1].err
			}
			return replies[idx].stdout, replies[idx].err
		}
		return fn, &calls
	}

	t.Run("exact rise zero pre-pass both passes", func(t *testing.T) {
		runner := setupRunner(t, fibDummyConf, true)
		fn, calls := scripted(t, []execReply{
			{stdout: countersZero},
			{stdout: countersPassOne},
			{stdout: countersPassOne},
			{stdout: countersPassTwo},
		})
		runner.execDUT = fn

		var found measurement
		if !runner.measureDUT(t.Context(), DUTs()[0], &found) {
			t.Fatalf("measureDUT returned false, want true; incomplete=%+v", found.incomplete)
		}
		if found.passed != 1 || len(found.results) != 2 || len(found.incomplete) != 0 {
			t.Fatalf("found = %+v, want 1 passed, 2 results, 0 incomplete", found)
		}
		if *calls != 4 {
			t.Errorf("counter exec calls = %d, want 4 (before and after each of the 2 passes)", *calls)
		}
		for _, path := range found.results {
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read result %s: %v", path, err)
			}
			var res perf.Result
			if err := json.Unmarshal(raw, &res); err != nil {
				t.Fatalf("decode result %s: %v", path, err)
			}
			if res.ConfigDir != "test/perf/configs-route-path" {
				t.Errorf("%s config-dir = %q, want test/perf/configs-route-path", filepath.Base(path), res.ConfigDir)
			}
		}
	})

	t.Run("exact rise non-zero pre-pass with delayed settle", func(t *testing.T) {
		runner := setupRunner(t, fibDummyConf, true)
		fn, calls := scripted(t, []execReply{
			// Pass 1: 1 static route held before; poll sees 42 held then settles back to 1.
			{stdout: `{"forwarding":"none","routes-held":1,"installs":1,"removals":0}`},
			{stdout: `{"forwarding":"none","routes-held":42,"installs":401,"removals":359}`},
			{stdout: `{"forwarding":"none","routes-held":1,"installs":401,"removals":400}`},
			// Pass 2: 1 route held before and after, installs/removals rise by 400.
			{stdout: `{"forwarding":"none","routes-held":1,"installs":401,"removals":400}`},
			{stdout: `{"forwarding":"none","routes-held":1,"installs":801,"removals":800}`},
		})
		runner.execDUT = fn

		var found measurement
		if !runner.measureDUT(t.Context(), DUTs()[0], &found) {
			t.Fatalf("measureDUT returned false, want true; incomplete=%+v", found.incomplete)
		}
		if found.passed != 1 || len(found.results) != 2 || len(found.incomplete) != 0 {
			t.Fatalf("found = %+v, want 1 passed, 2 results, 0 incomplete", found)
		}
		if *calls != 5 {
			t.Errorf("counter exec calls = %d, want 5", *calls)
		}
	})

	t.Run("installs rise one short records incompleteRun", func(t *testing.T) {
		runner := setupRunner(t, fibDummyConf, true)
		fn, _ := scripted(t, []execReply{
			{stdout: countersZero},
			{stdout: `{"forwarding":"none","routes-held":0,"installs":399,"removals":400}`},
		})
		runner.execDUT = fn

		var found measurement
		if runner.measureDUT(t.Context(), DUTs()[0], &found) {
			t.Fatal("measureDUT returned true for installs rise 399 of 400, want false")
		}
		if len(found.results) != 0 {
			t.Errorf("incomplete live pass was added to results: %v", found.results)
		}
		if len(found.incomplete) != 1 || found.incomplete[0].pass != perf.PassLiveForwarding {
			t.Fatalf("incomplete = %+v, want one PassLiveForwarding entry", found.incomplete)
		}
		for _, want := range []string{"399", expectedRiseLabel} {
			if !strings.Contains(found.incomplete[0].cause, want) {
				t.Errorf("cause %q lacks %q", found.incomplete[0].cause, want)
			}
		}
	})

	t.Run("removals rise one short on propagation pass keeps live result", func(t *testing.T) {
		runner := setupRunner(t, fibDummyConf, true)
		fn, _ := scripted(t, []execReply{
			{stdout: countersZero},
			{stdout: countersPassOne},
			{stdout: countersPassOne},
			{stdout: `{"forwarding":"none","routes-held":0,"installs":800,"removals":799}`},
		})
		runner.execDUT = fn

		var found measurement
		if runner.measureDUT(t.Context(), DUTs()[0], &found) {
			t.Fatal("measureDUT returned true for removals rise 399 of 400, want false")
		}
		if len(found.results) != 1 || filepath.Base(found.results[0]) != "ze.json" {
			t.Errorf("results = %v, want only the complete ze.json kept", found.results)
		}
		if len(found.incomplete) != 1 || found.incomplete[0].pass != perf.PassRIBPropagation {
			t.Fatalf("incomplete = %+v, want one PassRIBPropagation entry", found.incomplete)
		}
		for _, want := range []string{"399", expectedRiseLabel} {
			if !strings.Contains(found.incomplete[0].cause, want) {
				t.Errorf("cause %q lacks %q", found.incomplete[0].cause, want)
			}
		}
	})

	t.Run("routes-held never returns to pre-pass value by bound", func(t *testing.T) {
		runner := setupRunner(t, fibDummyConf, true)
		fn, _ := scripted(t, []execReply{
			{stdout: `{"forwarding":"none","routes-held":1,"installs":1,"removals":0}`},
			{stdout: `{"forwarding":"none","routes-held":2,"installs":401,"removals":399}`},
		})
		runner.execDUT = fn

		var found measurement
		if runner.measureDUT(t.Context(), DUTs()[0], &found) {
			t.Fatal("measureDUT returned true when routes-held stayed at 2 instead of 1, want false")
		}
		if len(found.incomplete) != 1 || found.incomplete[0].pass != perf.PassLiveForwarding {
			t.Fatalf("incomplete = %+v, want one PassLiveForwarding entry", found.incomplete)
		}
		for _, want := range []string{"routes-held", "1", "2", expectedRiseLabel} {
			if !strings.Contains(found.incomplete[0].cause, want) {
				t.Errorf("cause %q lacks %q", found.incomplete[0].cause, want)
			}
		}
	})

	t.Run("unanswered command before pass records incompleteRun", func(t *testing.T) {
		runner := setupRunner(t, fibDummyConf, true)
		fn, _ := scripted(t, []execReply{
			{err: errors.New("ssh: connection refused")},
		})
		runner.execDUT = fn

		var found measurement
		if runner.measureDUT(t.Context(), DUTs()[0], &found) {
			t.Fatal("measureDUT returned true when pre-pass counter exec failed, want false")
		}
		if len(found.incomplete) != 1 || found.incomplete[0].pass != perf.PassLiveForwarding {
			t.Fatalf("incomplete = %+v, want one PassLiveForwarding entry", found.incomplete)
		}
		if !strings.Contains(found.incomplete[0].cause, "ssh: connection refused") {
			t.Errorf("cause %q lacks command error", found.incomplete[0].cause)
		}
	})

	t.Run("unanswered command after pass records incompleteRun", func(t *testing.T) {
		runner := setupRunner(t, fibDummyConf, true)
		fn, _ := scripted(t, []execReply{
			{stdout: countersZero},
			{err: errors.New("container exec timed out")},
		})
		runner.execDUT = fn

		var found measurement
		if runner.measureDUT(t.Context(), DUTs()[0], &found) {
			t.Fatal("measureDUT returned true when post-pass counter exec failed, want false")
		}
		if len(found.incomplete) != 1 || found.incomplete[0].pass != perf.PassLiveForwarding {
			t.Fatalf("incomplete = %+v, want one PassLiveForwarding entry", found.incomplete)
		}
		if !strings.Contains(found.incomplete[0].cause, "container exec timed out") {
			t.Errorf("cause %q lacks command error", found.incomplete[0].cause)
		}
	})

	t.Run("ze.conf without fib dummy runs zero execs", func(t *testing.T) {
		runner := setupRunner(t, noDummyConf, false)
		execCalls := 0
		runner.execDUT = func(_ context.Context, _ string, command []string) (string, error) {
			execCalls++
			t.Errorf("unexpected counter exec on config without fib dummy: %v", command)
			return "", nil
		}

		var found measurement
		if !runner.measureDUT(t.Context(), DUTs()[0], &found) {
			t.Fatalf("measureDUT returned false, want true; incomplete=%+v", found.incomplete)
		}
		if execCalls != 0 {
			t.Errorf("execCalls = %d, want 0", execCalls)
		}
		if len(found.results) != 2 {
			t.Fatalf("results = %v, want 2 passes", found.results)
		}
		raw, err := os.ReadFile(found.results[0])
		if err != nil {
			t.Fatalf("read result: %v", err)
		}
		var res perf.Result
		if err := json.Unmarshal(raw, &res); err != nil {
			t.Fatalf("decode result: %v", err)
		}
		if res.ConfigDir != perf.DefaultConfigDir {
			t.Errorf("default run config-dir = %q, want %q", res.ConfigDir, perf.DefaultConfigDir)
		}
	})
}
