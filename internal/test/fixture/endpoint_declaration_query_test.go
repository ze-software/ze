// Design: docs/functional-tests.md -- a fixture a config runs as an endpoint answers the declaration query
// Related: fixture.go -- Register holds the registry walked here; answerQuery answers the query; newObserver refuses a connection under one
// Related: ../../component/plugin/declarations.go -- QueryDeclaration, the one declare-mode fork this test drives

package fixture

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/test/fixturedecl"
	"github.com/ze-software/ze/internal/test/runner"
	"github.com/ze-software/ze/internal/test/tmpfs"
)

// declarationQueryMarker starts this test binary as one fixture under a
// declaration query: the words after it are `le test fixture`'s arguments.
const declarationQueryMarker = "--fixture-declaration-query"

// declarationQueryTest is the test the child process names, by its whole name.
// TestMain answers the child as the fixture before any test runs.
const declarationQueryTest = "^TestEndpointFixturesAnswerDeclarationQuery$"

// TestMain starts this test binary as one fixture when the declaration query
// shim launched it, and runs the tests otherwise.
func TestMain(m *testing.M) {
	if marker := slices.Index(os.Args, declarationQueryMarker); marker >= 0 {
		os.Exit(Run(os.Args[marker+1:]))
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
	fixtures, queries := 0, 0
	for _, name := range names {
		held := runs[name]
		delete(runs, name)
		if len(held) == 0 {
			continue
		}
		fixtures++
		for _, run := range held {
			queries++
			t.Run(strings.Join(run.argv, " "), func(t *testing.T) {
				t.Parallel()
				queryEndpointFixture(t, shimDir, budget, run)
			})
		}
	}
	if queries == 0 {
		t.Fatalf("no repository config runs any of the %d registered fixtures as an endpoint: the corpus walk under %s/test found nothing to query", len(names), root)
	}
	t.Logf("queried %d endpoint run strings of %d of the %d registered fixtures", queries, fixtures, len(names))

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
	dir := t.TempDir()
	var script textbuf.Buffer
	script.Str("#!/bin/sh\n").
		Str("if [ \"$1\" != test ] || [ \"$2\" != fixture ]; then\n").
		Str("\techo \"declaration query shim: not a fixture start: le $*\" >&2\n").
		Str("\texit 2\n").
		Str("fi\n").
		Str("shift 2\n").
		Str("exec ").Str(shellWord(executable)).Str(" -test.run=").Str(shellWord(declarationQueryTest)).
		Str(" -- ").Str(declarationQueryMarker).Str(" \"$@\"\n")
	//nolint:gosec // the shim is a launcher: it must be executable, and it lives in this test's own temp directory
	if err := os.WriteFile(filepath.Join(dir, fixturedecl.Command[:strings.IndexByte(fixturedecl.Command, ' ')]), []byte(script.String()), 0o700); err != nil {
		t.Fatalf("write the le shim: %v", err)
	}
	return dir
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
	for _, external := range firstPass.External {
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

// queryEndpointFixture runs the config's run string, under the declare-mode
// fork validate uses, with the le shim first on PATH, and requires its
// declaration.
func queryEndpointFixture(t *testing.T, shimDir string, budget time.Duration, run endpointRun) {
	var command textbuf.Buffer
	command.Str("PATH=").Str(shellWord(shimDir)).Str(":\"$PATH\"; export PATH; ").Str(run.run)
	configured := plugin.PluginConfig{Name: run.endpoint, Run: command.String(), WorkDir: t.TempDir()}
	query := plugin.QueryDeclaration(t.Context(), configured, budget)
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
