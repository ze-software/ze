// Design: docs/functional-tests.md -- a fixture a config runs as an endpoint answers the declaration query
// Related: fixture.go -- Register holds the registry walked here; answerQuery answers the query; newObserver refuses a connection under one
// Related: ../../component/plugin/declarations.go -- QueryDeclaration, the one declare-mode fork this test drives

package fixture

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/test/fixturedecl"
	"github.com/ze-software/ze/internal/test/runner"
	"github.com/ze-software/ze/internal/test/tmpfs"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	// declarationQueryMarker starts this test binary as one fixture under a
	// declaration query: the words after it are `le test fixture`'s arguments.
	declarationQueryMarker = "--fixture-declaration-query"
	// declarationBatchMarker starts this test binary as the batch worker: the
	// words after it are the batch directory and the first request to answer.
	declarationBatchMarker = "--fixture-declaration-batch"
	// declarationBatchRequests is the batch's argument lists, in a JSON file of
	// the batch directory.
	declarationBatchRequests = "requests.json"
)

// declarationQueryTest is the test the child process names, by its whole name.
// TestMain answers the child before any test runs.
const declarationQueryTest = "^TestEndpointFixturesAnswerDeclarationQuery$"

// TestMain starts this test binary as one fixture when the declaration query
// shim launched it, as the batch worker when declarationBatch did, and runs the
// tests otherwise.
func TestMain(m *testing.M) {
	if marker := slices.Index(os.Args, declarationQueryMarker); marker >= 0 {
		os.Exit(Run(os.Args[marker+1:]))
	}
	if marker := slices.Index(os.Args, declarationBatchMarker); marker >= 0 {
		if err := answerDeclarationBatch(os.Args[marker+1:]); err != nil {
			fmt.Fprintf(os.Stderr, "declaration batch: %v\n", err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// declarationQueryPort is the lease start the corpus run strings are expanded
// with (runner.ExpandPorts). A fixture under a query binds nothing, so any port
// serves.
const declarationQueryPort = 17000

// endpointRun is one way a repository config starts a fixture as an external
// plugin or bus endpoint.
type endpointRun struct {
	// source is the .ci file whose config holds the run string.
	source string
	// endpoint is the name the config gives the endpoint.
	endpoint string
	// run is the run string as validate hands it to the shell.
	run string
	// argv is the fixture name, then its arguments, as the shell splits them.
	argv []string
}

// TestEndpointFixturesAnswerDeclarationQuery walks every registered fixture
// and queries each one a repository config runs as an endpoint.
//
// VALIDATES: a registered fixture that a .ci config starts under
// `external { run "le test fixture <name> ..." }` answers the declaration query
// `ze config validate` sends it: its run string, started through
// plugin.QueryDeclaration under ZE_PLUGIN_MODE=declare, writes a Stage 1
// declaration the decoder accepts and exits 0 within the query budget.
// PREVENTS: a fixture that connects (newObserver, sdk.NewFromTLSEnv) or does
// live work before it answers the query. Every `ze config validate` of a
// config naming it fails with "declaration query failed", and only the QEMU
// nightly noticed one.
//
// METHOD: the fixture needs a process because its answer is its stdout and its
// exit status, and it needs no process of its own: starting this binary costs
// seconds under the race detector, and over a thousand starts outran the race
// stage's 20 minutes. So one worker process runs every fixture in turn under
// the mode (declarationBatch), and each run string then goes through
// QueryDeclaration and its shell with an `le` that replays what its fixture
// wrote. A replay can only confirm. A fixture the worker saw fail, hang, end
// the process, leave a child holding its stdout or take a tenth of the budget is
// queried again in a process of its own, and that query is the verdict. The first run string always takes that route, so the launch itself
// stays proven.
//
// A fixture is an endpoint because a config runs it as one: that run string is
// what validate queries, and it carries the arguments the fixture parses before
// its declaration. A registered fixture no config runs as an endpoint is only
// ever an exec= step, and validate never queries it.
func TestEndpointFixturesAnswerDeclarationQuery(t *testing.T) {
	t.Parallel()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	budget, err := plugin.QueryBudget()
	if err != nil {
		t.Fatal(err)
	}
	shimDir := writeLauncherShim(t, executable)
	runs := corpusEndpointRuns(t, root)

	names := Names()
	fixtures := 0
	var queries []endpointRun
	for _, name := range names {
		held := runs[name]
		delete(runs, name)
		if len(held) == 0 {
			continue
		}
		fixtures++
		queries = append(queries, held...)
	}
	if len(queries) == 0 {
		t.Fatalf("no repository config runs any of the %d registered fixtures as an endpoint: the corpus walk under %s/test found nothing to query", len(names), root)
	}
	batch := declarationBatch(t, executable, queries)
	for index, run := range queries {
		t.Run(strings.Join(run.argv, " "), func(t *testing.T) {
			t.Parallel()
			if index > 0 {
				if confirmsBatchAnswer(t, batch, index, budget, run) {
					return
				}
			}
			queryEndpointFixture(t, shimDir, budget, run)
		})
	}
	t.Logf("queried %d endpoint run strings of %d of the %d registered fixtures", len(queries), fixtures, len(names))

	for name, held := range runs {
		for _, run := range held {
			t.Run(strings.Join(run.argv, " "), func(t *testing.T) {
				t.Parallel()
				// A fixture whose file carries a _linux suffix registers only
				// on Linux, and only Linux runs its configs. Production is
				// Linux, so there an unregistered name is a broken reference.
				if runtime.GOOS != "linux" {
					t.Skipf("%s runs %q, which this %s build does not register: its fixture file builds on Linux only", run.source, name, runtime.GOOS)
				}
				t.Errorf("%s runs %q as endpoint %q, and no fixture of that name is registered", run.source, name, run.endpoint)
			})
		}
	}
}

// writeLauncherShim writes an `le` that starts this test binary as the fixture
// its `test fixture <name> ...` arguments name, and answers its directory. A
// run string then runs under the shell exactly as written, and only the
// launcher it finds on PATH differs.
func writeLauncherShim(t *testing.T, executable string) string {
	t.Helper()
	var script textbuf.Buffer
	script.Str("#!/bin/sh\n").
		Str("if [ \"$1\" != test ] || [ \"$2\" != fixture ]; then\n").
		Str("\techo \"declaration query shim: not a fixture start: le $*\" >&2\n").
		Str("\texit 2\n").
		Str("fi\n").
		Str("shift 2\n").
		Str("exec ").Str(shellWord(executable)).Str(" -test.run=").Str(shellWord(declarationQueryTest)).
		Str(" -- ").Str(declarationQueryMarker).Str(" \"$@\"\n")
	return writeShim(t, script.String())
}

// writeShim writes script as the `le` a run string finds first on PATH, and
// answers its directory.
func writeShim(t *testing.T, script string) string {
	t.Helper()
	dir := t.TempDir()
	//nolint:gosec // the shim is a launcher: it must be executable, and it lives in this test's own temp directory
	if err := os.WriteFile(filepath.Join(dir, fixturedecl.Command[:strings.IndexByte(fixturedecl.Command, ' ')]), []byte(script), 0o700); err != nil {
		t.Fatalf("write the le shim: %v", err)
	}
	return dir
}

// declarationBatch runs the fixture of every run in queries under one worker
// process and answers the directory that holds what each wrote (batchOutput)
// and the status it ended with (batchStatus). A fixture that ended the worker,
// or that outlived the query budget, has no status, and the next worker starts
// at the request after it.
func declarationBatch(t *testing.T, executable string, queries []endpointRun) string {
	t.Helper()
	dir := t.TempDir()
	requests := make([][]string, 0, len(queries))
	for _, run := range queries {
		requests = append(requests, run.argv)
	}
	raw, err := json.Marshal(requests)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, declarationBatchRequests), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	// The worker's environment is the one QueryDeclaration gives a queried
	// plugin: the mode, and no other variable of the plugin namespace.
	environment := slices.DeleteFunc(os.Environ(), func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		return env.InNamespace(name, "ze.plugin.")
	})
	environment = append(environment,
		strings.ToUpper(strings.ReplaceAll(sdk.EnvPluginMode, ".", "_"))+"="+sdk.ModeDeclare)
	for next := 0; next < len(queries); next++ {
		worker := exec.CommandContext(t.Context(), executable, "-test.run="+declarationQueryTest, //nolint:gosec // this test binary
			"--", declarationBatchMarker, dir, strconv.Itoa(next))
		worker.Dir = dir
		worker.Env = environment
		output, runErr := worker.CombinedOutput()
		if _, err := os.Stat(batchOutput(dir, next)); err != nil {
			t.Fatalf("the declaration batch worker ended before it ran request %d (%v): %v; output: %s",
				next, queries[next].argv, runErr, output)
		}
		for next < len(queries) {
			if _, err := os.Stat(batchStatus(dir, next)); err != nil {
				break
			}
			next++
		}
	}
	return dir
}

// batchOutput is the file that holds what request index wrote to stdout. It
// exists once the worker has started that request.
func batchOutput(dir string, index int) string {
	return filepath.Join(dir, strconv.Itoa(index)+".out")
}

// batchStatus is the file that holds the status request index ended with. It
// exists only for a request whose fixture returned within the query budget.
func batchStatus(dir string, index int) string {
	return filepath.Join(dir, strconv.Itoa(index)+".status")
}

// answerDeclarationBatch is the worker: it runs every request from the first
// one named, in order, as `le test fixture` would, and records each answer.
func answerDeclarationBatch(args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("want the batch directory and the first request, got %q", args)
	}
	dir := args[0]
	first, err := strconv.Atoi(args[1])
	if err != nil {
		return fmt.Errorf("read the first request: %w", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, declarationBatchRequests)) //nolint:gosec // the test's own batch directory
	if err != nil {
		return err
	}
	var requests [][]string
	if err := json.Unmarshal(raw, &requests); err != nil {
		return fmt.Errorf("decode the requests: %w", err)
	}
	budget, err := plugin.QueryBudget()
	if err != nil {
		return err
	}
	registerBatchProbes(budget)
	for index := first; index < len(requests); index++ {
		if err := answerBatchRequest(dir, index, budget, requests[index]); err != nil {
			return fmt.Errorf("request %d %q: %w", index, requests[index], err)
		}
	}
	return nil
}

const (
	// batchDrainBound is how long the worker waits for the last writer of a
	// fixture's stdout to go once the fixture returned. QueryDeclaration gives a
	// program the same time after it exits (queryDrainDelay, declarations.go).
	batchDrainBound = 200 * time.Millisecond
	// batchStatusOverran is the status of a fixture whose body took longer than
	// its share of the budget (batchBodyShare). It is no exit status, so it
	// confirms nothing.
	batchStatusOverran = "overran"
)

// errBatchOutlived ends the worker at a fixture that returned while a process
// it started still held its stdout. The request then has no status, and the
// next fixture runs in a worker that started none of those processes.
var errBatchOutlived = errors.New("the fixture returned and a process it started still holds its stdout")

// batchBodyShare is the part of the query budget a fixture's body may take for
// the batch to speak for it. The budget also covers the start of the fixture's
// process, which the batch does not pay, so a slower body is measured with its
// start, in a process of its own.
func batchBodyShare(budget time.Duration) time.Duration { return budget / 10 }

// answerBatchRequest runs one fixture in a working directory of its own, with a
// pipe as os.Stdout, and records what it wrote and its status. The query reads
// a program through a pipe too, and a pipe ends only when the last holder of
// its write end is gone, the fixture's children included. A fixture that is
// still running at the budget, or whose stdout a child still holds at
// batchDrainBound, ends the worker, which leaves the request with no status.
func answerBatchRequest(dir string, index int, budget time.Duration, args []string) error {
	work := filepath.Join(dir, strconv.Itoa(index))
	if err := os.Mkdir(work, 0o700); err != nil {
		return err
	}
	if err := os.Chdir(work); err != nil {
		return err
	}
	output, err := os.Create(batchOutput(dir, index)) //nolint:gosec // the test's own batch directory
	if err != nil {
		return err
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		return err
	}
	drained := make(chan error, 1)
	go func() {
		_, copyErr := io.Copy(output, reader)
		drained <- copyErr
	}()
	stdout := os.Stdout
	os.Stdout = writer
	overdue := time.AfterFunc(budget, func() { os.Exit(1) })
	started := time.Now()
	status := strconv.Itoa(Run(args))
	if time.Since(started) >= batchBodyShare(budget) {
		status = batchStatusOverran
	}
	overdue.Stop()
	os.Stdout = stdout
	// The next request is a run of its own, and reports its own first failure.
	reportedOnce.Store(false)
	if err := writer.Close(); err != nil {
		return err
	}
	select {
	case copyErr := <-drained:
		if copyErr != nil {
			return copyErr
		}
	case <-time.After(batchDrainBound):
		return errBatchOutlived
	}
	if err := errors.Join(reader.Close(), output.Close()); err != nil {
		return err
	}
	return os.WriteFile(batchStatus(dir, index), []byte(status), 0o600)
}

// The fixtures registerBatchProbes adds. Each writes a declaration the decoder
// accepts and returns nil, so only what its name says keeps it from being
// confirmed.
const (
	batchProbeClean    = "test/batch-probe-clean"
	batchProbeOutlived = "test/batch-probe-outlived"
	batchProbeSlow     = "test/batch-probe-slow"
)

// batchProbeChild keeps the outlived probe's child reachable: its stdin closes
// with the worker, and that is what ends it.
var batchProbeChild *exec.Cmd

// registerBatchProbes registers the probes in the worker process alone, so no
// test that reads the fixture registry meets them.
func registerBatchProbes(budget time.Duration) {
	declare := func() error {
		return rpc.WriteDeclaration(os.Stdout, &sdk.Registration{
			ProtocolVersion: rpc.ProtocolVersion, Sends: defaultObserverSends,
		})
	}
	Register(batchProbeClean, func(context.Context, []string) error { return declare() })
	Register(batchProbeOutlived, func(ctx context.Context, _ []string) error {
		if err := declare(); err != nil {
			return err
		}
		// Run cancels ctx when this driver returns, which would end the child.
		child := exec.CommandContext(context.WithoutCancel(ctx), "cat")
		child.Stdout = os.Stdout
		if _, err := child.StdinPipe(); err != nil {
			return err
		}
		batchProbeChild = child
		return child.Start()
	})
	Register(batchProbeSlow, func(context.Context, []string) error {
		<-time.After(batchBodyShare(budget))
		return declare()
	})
}

// confirmsBatchAnswer reports whether request index of the batch is a clean
// answer to the declaration query, as QueryDeclaration reads it through the
// config's own run string. Anything else is no verdict: false sends the caller
// to a process of the fixture's own.
func confirmsBatchAnswer(t *testing.T, batch string, index int, budget time.Duration, run endpointRun) bool {
	t.Helper()
	status, err := os.ReadFile(batchStatus(batch, index))
	if err != nil {
		return false
	}
	if string(status) != "0" {
		return false
	}
	query := plugin.QueryDeclaration(t.Context(), shimmedQuery(t, writeReplayShim(t, batchOutput(batch, index), run.argv), run), budget)
	if !query.Declared {
		return false
	}
	if query.Refusal != nil {
		return false
	}
	return query.Exit == plugin.QueryExitClean
}

// VALIDATES: a batch answer confirms a run string only when its fixture ended
// with status 0, wrote a declaration the decoder accepts, and was run with the
// words the shell hands `le`.
// PREVENTS: the batch deciding for a fixture that failed, hung or ran with
// other arguments, which would hide it from the query in its own process.
// METHOD: the real worker runs a fixture no build registers; then a declaration
// and a status are written by hand and changed one at a time.
func TestBatchAnswerConfirmsOnlyACleanDeclaration(t *testing.T) {
	t.Parallel()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	budget, err := plugin.QueryBudget()
	if err != nil {
		t.Fatal(err)
	}
	const name = "test/no-such-fixture"
	run := endpointRun{source: "none", endpoint: "batch", run: fixtureStep + name + " one;", argv: []string{name, "one"}}

	batch := declarationBatch(t, executable, []endpointRun{run, run})
	for index := range 2 {
		status, err := os.ReadFile(batchStatus(batch, index))
		if err != nil {
			t.Fatalf("the worker recorded no status for request %d: %v", index, err)
		}
		if string(status) != "2" {
			t.Errorf("an unregistered fixture ended request %d with status %s, want 2", index, status)
		}
		if confirmsBatchAnswer(t, batch, index, budget, run) {
			t.Errorf("request %d was confirmed for an unregistered fixture", index)
		}
	}

	probe := func(name string) endpointRun {
		return endpointRun{source: "none", endpoint: "batch", run: fixtureStep + name + ";", argv: []string{name}}
	}
	probes := []endpointRun{probe(batchProbeClean), probe(batchProbeOutlived), probe(batchProbeSlow), probe(batchProbeClean)}
	batch = declarationBatch(t, executable, probes)
	written, err := os.ReadFile(batchOutput(batch, 0))
	if err != nil {
		t.Fatal(err)
	}
	for index, want := range []struct {
		name, status string
		confirmed    bool
	}{
		{"declared and left nothing behind", "0", true},
		{"a child still holds its stdout", "", false},
		{"its body took more than its share of the budget", batchStatusOverran, false},
		{"declared after a worker ended", "0", true},
	} {
		t.Run(want.name, func(t *testing.T) {
			t.Parallel()
			// Every probe wrote the same declaration, so the status alone
			// decides between them.
			output, err := os.ReadFile(batchOutput(batch, index))
			if err != nil {
				t.Fatal(err)
			}
			if len(output) == 0 || !bytes.Equal(output, written) {
				t.Errorf("the probe wrote %q, want the declaration %q", output, written)
			}
			status, err := os.ReadFile(batchStatus(batch, index))
			if want.status == "" {
				if !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("the worker recorded status %q (%v), want none", status, err)
				}
			} else if string(status) != want.status {
				t.Errorf("the worker recorded status %q (%v), want %q", status, err, want.status)
			}
			if got := confirmsBatchAnswer(t, batch, index, budget, probes[index]); got != want.confirmed {
				t.Errorf("confirmed %v, want %v", got, want.confirmed)
			}
		})
	}

	var declaration bytes.Buffer
	if err := rpc.WriteDeclaration(&declaration, &sdk.Registration{
		ProtocolVersion: rpc.ProtocolVersion, Sends: defaultObserverSends,
	}); err != nil {
		t.Fatal(err)
	}
	other := run
	other.argv = []string{name, "two"}
	for _, answer := range []struct {
		name, output, status string
		run                  endpointRun
		want                 bool
	}{
		{"declared and exited 0", declaration.String(), "0", run, true},
		{"declared and exited 1", declaration.String(), "1", run, false},
		{"declared nothing", "", "0", run, false},
		{"declared and recorded no status", declaration.String(), "", run, false},
		{"ran with other arguments", declaration.String(), "0", other, false},
	} {
		t.Run(answer.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			if err := os.WriteFile(batchOutput(dir, 0), []byte(answer.output), 0o600); err != nil {
				t.Fatal(err)
			}
			if answer.status != "" {
				if err := os.WriteFile(batchStatus(dir, 0), []byte(answer.status), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if got := confirmsBatchAnswer(t, dir, 0, budget, answer.run); got != answer.want {
				t.Errorf("confirmed %v, want %v", got, answer.want)
			}
		})
	}
}

// writeReplayShim writes an `le` that replays output when the shell hands it
// the fixture and the arguments the batch ran, and refuses any other words, and
// answers its directory.
func writeReplayShim(t *testing.T, output string, argv []string) string {
	t.Helper()
	words := slices.Concat(strings.Fields(fixturedecl.Command)[1:], argv)
	var script textbuf.Buffer
	script.Str("#!/bin/sh\n[ $# -eq ").Int(int64(len(words))).Str(" ] || exit 2\n")
	for position, word := range words {
		script.Str("[ \"${").Int(int64(position + 1)).Str("}\" = ").Str(shellWord(word)).Str(" ] || exit 2\n")
	}
	script.Str("exec cat ").Str(shellWord(output)).Byte('\n')
	return writeShim(t, script.String())
}

// corpusEndpointRuns answers, by fixture name, each distinct run string a .ci
// config under root/test starts a fixture with as an external endpoint. A body
// is read the way validate reads it: ports expanded by the runner, then the
// config first pass, whose External list is what validate queries.
func corpusEndpointRuns(t *testing.T, root string) map[string][]endpointRun {
	t.Helper()
	testDir := filepath.Join(root, "test")
	// test/draft is the gitignored incubator: nothing in it is a test yet.
	draftDir := filepath.Join(testDir, "draft")
	runs := make(map[string][]endpointRun)
	seen := make(map[string]bool)
	walkErr := filepath.WalkDir(testDir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if path == draftDir {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".ci" {
			return nil
		}
		data, err := os.ReadFile(path) //nolint:gosec // a .ci file under this checkout's test/
		if err != nil {
			return err
		}
		parsed, err := tmpfs.Parse(bytes.NewReader(data))
		if err != nil {
			return nil //nolint:nilerr // A .ci the tmpfs reader refuses carries no config; its own suite fails it.
		}
		source, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		for _, body := range ciBodies(parsed) {
			for _, run := range bodyEndpointRuns(t, source, runner.ExpandPorts(body, declarationQueryPort)) {
				if seen[run.run] {
					continue
				}
				seen[run.run] = true
				runs[run.argv[0]] = append(runs[run.argv[0]], run)
			}
		}
		return nil
	})
	if walkErr != nil {
		t.Fatalf("walk the .ci corpus under %s: %v", testDir, walkErr)
	}
	return runs
}

// ciBodies answers every file and stdin block a .ci carries. Which of them is
// a config is the first pass's answer, not this function's.
func ciBodies(parsed *tmpfs.Tmpfs) []string {
	bodies := make([]string, 0, len(parsed.Files)+len(parsed.StdinBlocks))
	for _, file := range parsed.Files {
		bodies = append(bodies, string(file.Content))
	}
	for _, block := range parsed.StdinBlocks {
		bodies = append(bodies, string(block))
	}
	return bodies
}

// bodyEndpointRuns answers each external endpoint of body whose run string
// starts a compiled fixture.
func bodyEndpointRuns(t *testing.T, source, body string) []endpointRun {
	t.Helper()
	firstPass, err := config.FirstPass(body, source, nil)
	if err != nil {
		// Not a config, or one the first pass refuses: validate's
		// declaredExternalPlugins skips it the same way, so it queries nothing.
		return nil
	}
	var runs []endpointRun
	for i := range firstPass.External {
		external := &firstPass.External[i]
		words, err := runner.SplitCommand(external.Run)
		if err != nil {
			t.Errorf("%s: endpoint %q: split run string %q: %v", source, external.Name, external.Run, err)
			continue
		}
		argv := firstShellCommand(words)
		if _, starts := fixturedecl.FixtureOf(argv); !starts {
			continue
		}
		runs = append(runs, endpointRun{source: source, endpoint: external.Name, run: external.Run, argv: argv[3:]})
	}
	return runs
}

// firstShellCommand answers the words of the first command in words. A run
// string runs under /bin/sh (plugin.Shell), which ends a command at an unquoted
// `;`, so `run "le test fixture plugin/x;"` starts plugin/x with no argument.
// SplitCommand keeps the `;` inside the word, and the fixture name is cut there.
func firstShellCommand(words []string) []string {
	for index, word := range words {
		cut := strings.IndexByte(word, ';')
		if cut < 0 {
			continue
		}
		if cut == 0 {
			return words[:index]
		}
		return append(words[:index:index], word[:cut])
	}
	return words
}

// shimmedQuery is the endpoint as validate queries it, with the `le` of shimDir
// first on the PATH its run string sees.
func shimmedQuery(t *testing.T, shimDir string, run endpointRun) plugin.PluginConfig {
	t.Helper()
	var command textbuf.Buffer
	command.Str("PATH=").Str(shellWord(shimDir)).Str(":\"$PATH\"; export PATH; ").Str(run.run)
	return plugin.PluginConfig{Name: run.endpoint, Run: command.String(), WorkDir: t.TempDir()}
}

// queryEndpointFixture runs the config's run string in a process of the
// fixture's own, under the declare-mode fork validate uses, and requires its
// declaration.
func queryEndpointFixture(t *testing.T, shimDir string, budget time.Duration, run endpointRun) {
	query := plugin.QueryDeclaration(t.Context(), shimmedQuery(t, shimDir, run), budget)
	if !query.Declared {
		// A child that ran out of the budget is reported as that, so a slow
		// start on a loaded machine is not read as a fixture that cannot answer.
		if query.Exit == plugin.QueryExitTimeout {
			t.Fatalf("%s runs fixture %q as endpoint %q, and under a declaration query it wrote no declaration within the %s budget (%s)",
				run.source, run.argv[0], run.endpoint, budget, query.Cause)
		}
		t.Fatalf("%s runs fixture %q as endpoint %q, and under a declaration query it wrote no declaration "+
			"(exit kind %d, status %d, %s; stdout %q). Build the registration the fixture runs, answer the query "+
			"with answerQuery before newObserver or any live work, then Run that same registration (fixture.go, answerQuery)",
			run.source, run.argv[0], run.endpoint, query.Exit, query.ExitCode, query.Cause, query.Stdout)
	}
	if query.Refusal != nil {
		t.Fatalf("%s runs fixture %q as endpoint %q, and its declaration is refused: %v", run.source, run.argv[0], run.endpoint, query.Refusal)
	}
	if query.Exit != plugin.QueryExitClean {
		t.Fatalf("%s runs fixture %q as endpoint %q: it declared, then ended as exit kind %d (status %d, %s), not a clean exit 0",
			run.source, run.argv[0], run.endpoint, query.Exit, query.ExitCode, query.Cause)
	}
}

// shellWord quotes word for /bin/sh, which QueryDeclaration runs the run
// string under, so the word reaches the shell unchanged.
func shellWord(word string) string {
	return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
}
