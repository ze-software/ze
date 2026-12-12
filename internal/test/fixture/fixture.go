// Design: docs/architecture/testing/ci-format.md -- compiled functional-test observers

// Package fixture provides compiled helper processes for .ci scenarios.
package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/textbuf"
	testfunctional "github.com/ze-software/ze/internal/le/test/functional"
	"github.com/ze-software/ze/internal/test/fixturedecl"
	"github.com/ze-software/ze/internal/test/sessionpath"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const observerFailure = "ZE-OBSERVER-FAIL"

// nativeLEBinary answers the native le binary THIS run built, by the same route
// as uiZEBinary: a bare name on the child PATH, which the functional runner
// points at the binary set the run compiled. A suite whose fixtures drive le
// says so in the suite table (Suite.LE, internal/le/test/functional/suites.go), and
// the one build then serves every fixture of that suite.
//
// $ZE_REPO_ROOT/bin/le, which the ui and runner fixtures used to stat, is not
// that binary. .gitignore excludes bin/ and the ./le launcher writes one only
// for the tree a developer types it in, so a fresh worktree holds none:
// `./le verify worktree` failed 20 ui cases on this refusal every time it ran,
// while the same suite passed in a checkout where a developer happened to hold
// a build (plan/journal/gate-verdict-depends-on-the-machine.md).
//
// One producer, because there were two: this and a stat of the same path in
// the runner fixtures, which is how the second one kept the defect after the
// first was fixed.
//
// The refusal stays. A binary the run could not produce is reported, never
// skipped over and never replaced by a path that might hold anything.
func nativeLEBinary() (string, error) {
	path, err := exec.LookPath(binaryLE)
	if err != nil {
		return "", fmt.Errorf("locate native le binary, on PATH: %w", err)
	}
	return path, nil
}

// Driver runs one named fixture helper.
type Driver func(context.Context, []string) error

var (
	driversMu sync.RWMutex
	drivers   = make(map[string]Driver)
)

// Property is something a fixture declares about itself at registration, for
// the functional runner to read before the fixture runs.
type Property uint8

const (
	propertyUnspecified Property = iota
	// StopsDaemon declares that the fixture ends the daemon it runs inside, as
	// every driver built on Observe does: it dispatches `request shutdown`
	// after its scenario. The runner then waits for the daemon to exit on its
	// own instead of signaling it once its peers are done, which in a peerless
	// test is about a second after start (fixturedecl.StopsDaemon,
	// runner.recordStartsSelfStoppingFixture).
	StopsDaemon
)

// Register adds one compiled fixture driver and the properties it declares.
// Duplicate names are defects.
func Register(name string, driver Driver, properties ...Property) {
	if name == "" || strings.ContainsAny(name, " \t") || driver == nil {
		panic("BUG: fixture.Register: invalid driver")
	}
	driversMu.Lock()
	defer driversMu.Unlock()
	if _, exists := drivers[name]; exists {
		panic("BUG: fixture.Register: duplicate driver " + name)
	}
	for _, property := range properties {
		switch property {
		case StopsDaemon:
			fixturedecl.DeclareStopsDaemon(name)
		case propertyUnspecified:
			panic("BUG: fixture.Register: unspecified property for " + name)
		default:
			panic("BUG: fixture.Register: unknown property for " + name)
		}
	}
	drivers[name] = driver
}

// Names returns every registered fixture driver in command order.
func Names() []string {
	driversMu.RLock()
	defer driversMu.RUnlock()
	names := make([]string, 0, len(drivers))
	for name := range drivers {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// Run dispatches `le test fixture <name> [args...]`.
func Run(args []string) int {
	if len(args) == 0 {
		fmt.Fprintf(os.Stderr, "fixture requires one of: %s\n", strings.Join(Names(), ", "))
		return 2
	}
	driversMu.RLock()
	driver := drivers[args[0]]
	driversMu.RUnlock()
	if driver == nil {
		fmt.Fprintf(os.Stderr, "unknown fixture %q; use one of: %s\n", args[0], strings.Join(Names(), ", "))
		return 2
	}
	// The refusal is plain text, not a ReportFailure line: the .ci runner
	// always starts a fixture in its per-test directory, so the only reader of
	// this message is a person at a terminal, and the command it prints goes on
	// a line of its own.
	if err := refuseRepoRoot(args[0]); err != nil {
		os.Stderr.WriteString(err.Error() + "\n") //nolint:errcheck // stderr is the report; nothing is left to tell if it fails
		return 1
	}
	// The process that started this fixture owns its stderr, so the fixture
	// writes there directly from here on. crashlog.Init pointed os.Stderr at a
	// pipe two goroutines of THIS process copy on, and a fixture that asks the
	// daemon it runs inside to stop is killed by that stop, at once where the
	// platform gives no exit grace (plugin/process/exitwait_other.go). A
	// verdict still in that queue then dies with the process: on 2026-11-18
	// test/draft/plugin/lg-aspath-search.ci lost its OK line that way, once in
	// 35 loaded runs, with the daemon's exit code 0 and no failure line. A
	// direct write is in the daemon's pipe when it returns, and the daemon
	// reads that pipe to its end after the kill (process.go, monitorCmd).
	// Before the driver, so no logger it builds holds the pipe this closes.
	crashlog.Flush()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// The caller has already removed the quotes: a .ci exec= value is split by
	// runner.SplitCommand and a shell strips its own. Only the environment is
	// expanded here, so `$ZE_REPO_ROOT` reaches a driver as a path.
	driverArgs := make([]string, len(args)-1)
	for index, argument := range args[1:] {
		driverArgs[index] = os.ExpandEnv(argument)
	}
	if err := invokeDriver(ctx, driver, driverArgs); err != nil {
		ReportFailure(err)
		return 1
	}
	return 0
}

// refuseRepoRoot answers an error when this process runs in the ze checkout
// root, and nil anywhere else.
//
// A driver names its scratch files relatively (`daemon.ready`, `testkey`,
// `<case>.conf`), so its working directory IS the per-test directory the .ci
// runner creates and removes for the step (Record.WorkDir,
// internal/test/runner/runner_exec.go). Started in the checkout instead, those
// same names land beside tracked source: on 2026-09-05 one run left two ed25519
// private keys and five config files at the repository root, none of them
// ignored, so any `git add -A` would have committed a private key. See
// plan/journal/test-artifacts-land-in-the-repository-root.md.
//
// A working directory this process cannot read is refused too. "Not the
// checkout root" would then be a guess, and the caller cannot tell a guess from
// a fact.
//
// The refusal ends with the command that does what the reader wanted: run
// fixture through the .ci test that starts it, which gives it that directory.
func refuseRepoRoot(fixture string) error {
	dir, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("read the working directory: %w", err)
	}
	if !sessionpath.IsRepoRoot(dir) {
		return nil
	}
	var tb textbuf.Buffer
	tb.Str("refusing to run a fixture in the ze checkout root ").Str(dir).
		Str(": a fixture writes relative file names, so it runs in the per-test working directory the .ci runner gives it.\n")
	commands, err := fixtureTestCommands(dir, fixture)
	if err != nil {
		return errors.New(tb.Str("Cannot name the .ci test that starts ").Str(fixture).Str(": ").Str(err.Error()).String())
	}
	if len(commands) == 0 {
		return errors.New(tb.Str("No .ci test under test/ starts ").Str(fixture).
			Str(", so no runner command can run it. Add this step to a .ci file, then run that test:\n  ").
			Str("cmd=foreground:seq=1:exec=" + fixtureStep + fixture).String())
	}
	tb.Str("Run the .ci test that starts ").Str(fixture).Str(" instead:")
	for _, command := range commands {
		tb.Str("\n  ").Str(command)
	}
	return errors.New(tb.String())
}

// fixtureStep is how a .ci exec= value starts a fixture.
const fixtureStep = fixturedecl.Command + " "

// fixtureTestCommands answers the command that runs each .ci test whose exec=
// step starts fixture, one test per command, in directory then file order.
//
// It walks every test/<dir>/*.ci and asks the one resolver of which runner
// walks a directory (testfunctional.CIRunnerWords), which reads each runner's
// own declaration, so a directory whose runner is not a suite-table row
// (test/pppoe/) or whose suite has another name (test/install/) is still
// offered. A directory no runner walks offers no command, because nothing
// could run its tests.
func fixtureTestCommands(root, fixture string) ([]string, error) {
	files, err := filepath.Glob(filepath.Join(root, "test", "*", "*.ci"))
	if err != nil {
		return nil, fmt.Errorf("list the .ci files under test/: %w", err)
	}
	var commands []string
	for _, file := range files {
		content, err := os.ReadFile(file) //nolint:gosec // the path is a .ci file under this checkout's test/
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", file, err)
		}
		if !startsFixture(string(content), fixture) {
			continue
		}
		words, held := testfunctional.CIRunnerWords(filepath.Base(filepath.Dir(file)))
		if !held {
			continue
		}
		var tb textbuf.Buffer
		tb.Str("./le test")
		for _, word := range words {
			tb.Byte(' ').Str(word)
		}
		commands = append(commands, tb.Byte(' ').Str(strings.TrimSuffix(filepath.Base(file), ".ci")).String())
	}
	return commands, nil
}

// startsFixture answers whether a .ci file's content holds a step that starts
// fixture by its whole name, so `plugin/a` does not match a step for `plugin/ab`.
// A `#` comment line is not a step, so a test that only mentions the fixture
// in a comment is not offered.
func startsFixture(content, fixture string) bool {
	step := fixtureStep + fixture
	for line := range strings.Lines(content) {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		if lineStartsFixture(line, step) {
			return true
		}
	}
	return false
}

// lineStartsFixture answers whether one line holds step followed by the end of
// the fixture name.
func lineStartsFixture(line, step string) bool {
	for rest := line; ; {
		index := strings.Index(rest, step)
		if index < 0 {
			return false
		}
		rest = rest[index+len(step):]
		if rest == "" || !fixtureNameByte(rest[0]) {
			return true
		}
	}
}

// fixtureNameByte answers whether b can continue a fixture name.
func fixtureNameByte(b byte) bool {
	return b == '-' || b == '_' || b == '/' || b == '.' ||
		('a' <= b && b <= 'z') || ('A' <= b && b <= 'Z') || ('0' <= b && b <= '9')
}

// ObserverScenario runs after all daemon plugins are ready.
type ObserverScenario func(context.Context, *sdk.Plugin) error

// observerSetup installs callbacks and wire delivery options before Stage 1.
type observerSetup func(*sdk.Plugin) error

const (
	bgpPeerFromPrefix    = "/bgp/ip/"
	eventDirectionSep    = " direction "
	eventDirectionTag    = "direction"
	observerSendQuiesce  = "cli:request quiesce"
	observerSendShutdown = "cli:request shutdown"
)

// observerReceivesMu guards pending Stage 1 Receives declarations registered
// by shared capture setup callbacks before observeConfigured calls plugin.Run.
var (
	observerReceivesMu sync.Mutex
	observerReceives   = make(map[*sdk.Plugin][]sdk.MessageReceiveDecl)
)

// declareObserverReceives attaches Stage 1 Receives declarations to an
// observer's Registration when a shared setup callback cannot construct the
// Registration directly. Safe for concurrent use.
func declareObserverReceives(plugin *sdk.Plugin, decls ...sdk.MessageReceiveDecl) {
	observerReceivesMu.Lock()
	defer observerReceivesMu.Unlock()
	observerReceives[plugin] = append(observerReceives[plugin], decls...)
}

func takeObserverReceives(plugin *sdk.Plugin) []sdk.MessageReceiveDecl {
	observerReceivesMu.Lock()
	defer observerReceivesMu.Unlock()
	decls := observerReceives[plugin]
	delete(observerReceives, plugin)
	return decls
}

// mergeReceiveDecls appends extra declarations to base while skipping any
// message name already present in base.
func mergeReceiveDecls(base, extra []sdk.MessageReceiveDecl) []sdk.MessageReceiveDecl {
	if len(extra) == 0 {
		return base
	}
	seen := make(map[string]bool, len(base)+len(extra))
	merged := make([]sdk.MessageReceiveDecl, 0, len(base)+len(extra))
	for i := range base {
		seen[base[i].Message] = true
		merged = append(merged, base[i])
	}
	for i := range extra {
		if seen[extra[i].Message] {
			continue
		}
		seen[extra[i].Message] = true
		merged = append(merged, extra[i])
	}
	return merged
}

// mergeSendDecls appends extra declarations to base while skipping any message
// name already present in base.
func mergeSendDecls(base, extra []sdk.MessageSendDecl) []sdk.MessageSendDecl {
	if len(extra) == 0 {
		return base
	}
	seen := make(map[string]bool, len(base)+len(extra))
	merged := make([]sdk.MessageSendDecl, 0, len(base)+len(extra))
	for i := range base {
		seen[base[i].Message] = true
		merged = append(merged, base[i])
	}
	for i := range extra {
		if seen[extra[i].Message] {
			continue
		}
		seen[extra[i].Message] = true
		merged = append(merged, extra[i])
	}
	return merged
}

// nsReceiveDecls builds Stage 1 MessageReceiveDecl entries for namespace,
// events, and optional BGP peer addresses (nil or ["*"] means all senders).
// An event entry carrying " direction <dir>" splits out a direction tag filter.
func nsReceiveDecls(namespace string, events, peers []string) []sdk.MessageReceiveDecl {
	if len(events) == 0 {
		return nil
	}
	var from []string
	for _, peer := range peers {
		if peer == "" {
			continue
		}
		if peer == "*" {
			continue
		}
		var tb textbuf.Buffer
		from = append(from, tb.Str(bgpPeerFromPrefix).Str(peer).String())
	}
	decls := make([]sdk.MessageReceiveDecl, 0, len(events))
	for _, raw := range events {
		name, dir, hasDir := strings.Cut(raw, eventDirectionSep)
		var tb textbuf.Buffer
		decl := sdk.MessageReceiveDecl{
			Message: tb.Str(namespace).Byte(':').Str(name).String(),
			From:    slices.Clone(from),
		}
		if hasDir {
			if dir != "" {
				decl.Tags = []sdk.MessageTagDecl{{Name: eventDirectionTag, Values: []string{dir}}}
			}
		}
		decls = append(decls, decl)
	}
	return decls
}

// bgpReceiveDecls builds Stage 1 MessageReceiveDecl entries in the "bgp"
// namespace.
func bgpReceiveDecls(events, peers []string) []sdk.MessageReceiveDecl {
	return nsReceiveDecls(namespaceBGP, events, peers)
}

// declareObserverAppliesNothing is the setup of an observer that wants the bgp
// root to watch a reload's verify or its Stage 2 delivery and holds nothing a
// reload could apply.
func declareObserverAppliesNothing(plugin *sdk.Plugin) error {
	plugin.DeclareAppliesNothing("test observer: it reads the config, it applies none")
	return nil
}

// defaultObserverSends is the Stage 1 send declaration set merged for test
// observer fixtures built on Observe when the caller omits Sends. It covers
// the CLI command prefixes, BGP wire send types, and engine operations that
// test observers exercise across the functional suites.
var defaultObserverSends = []sdk.MessageSendDecl{
	{Message: "cli:show"},
	{Message: "cli:request"},
	{Message: "cli:send"},
	{Message: "cli:update"},
	{Message: "cli:clear"},
	{Message: "cli:create"},
	{Message: "cli:delete"},
	{Message: "cli:set"},
	{Message: "cli:config"},
	{Message: "cli:system"},
	{Message: "cli:plugin"},
	{Message: "cli:ping"},
	{Message: "cli:traceroute"},
	{Message: "cli:help"},
	{Message: "cli:debug"},
	{Message: "cli:batch-validate"},
	{Message: "cli:monitor"},
	{Message: "cli:resolve"},
	{Message: busMsgBGPUpdate},
	{Message: "bgp:refresh"},
	{Message: "bgp:raw"},
	{Message: "bgp:enhanced-refresh"},
	{Message: "system-rib:route-install"},
	{Message: "system-rib:route-metrics"},
	{Message: "system-rib:replay-request"},
	{Message: "resolve:dns"},
	{Message: "ldp:session-up"},
	{Message: "ldp:session-down"},
	{Message: "system-dns:snapshot-request"},
	{Message: "redistribute:replay-request"},
}

// mergeObserverSends fills in defaultObserverSends when reg.Sends is empty and
// always includes request quiesce / request shutdown so test observers can
// cleanly stop the daemon. Probe fixtures testing send refusal call plugin.Run
// directly with their explicit Sends list.
func mergeObserverSends(reg *sdk.Registration) *sdk.Registration {
	var merged sdk.Registration
	if reg != nil {
		merged = *reg
	}
	if len(merged.Sends) == 0 {
		merged.Sends = mergeSendDecls(merged.Sends, defaultObserverSends)
	}
	merged.Sends = mergeSendDecls(merged.Sends, []sdk.MessageSendDecl{
		{Message: observerSendQuiesce},
		{Message: observerSendShutdown},
	})
	return &merged
}

// runObserver runs a test observer plugin with defaultObserverSends merged into
// reg when reg.Sends is empty.
func runObserver(ctx context.Context, plugin *sdk.Plugin, reg *sdk.Registration) error {
	return plugin.Run(ctx, mergeObserverSends(reg))
}

// Observe connects as a plugin, completes the five startup stages, runs the
// scenario when every daemon plugin is ready, and requests a clean shutdown.
func Observe(ctx context.Context, name string, registration *sdk.Registration, scenario ObserverScenario) error {
	return observeConfigured(ctx, name, registration, nil, scenario)
}

// errObserverDaemonStopped is returned by an Observe scenario that already
// dispatched `request shutdown` itself so Observe skips the post-scenario
// `request quiesce` and duplicate `request shutdown` without failing on EOF.
var errObserverDaemonStopped = errors.New("observer already stopped daemon")

// observeConfigured installs callbacks before startup, completes the five
// stages, runs the scenario when every daemon plugin is ready, and requests a
// clean shutdown.
func observeConfigured(
	ctx context.Context,
	name string,
	registration *sdk.Registration,
	setup observerSetup,
	scenario ObserverScenario,
) error {
	if declared, err := answerQuery(mergeObserverSends(registration)); declared {
		return err
	}
	plugin, err := newObserver(name)
	if err != nil {
		return fmt.Errorf("connect observer %s: %w", name, err)
	}
	defer plugin.Close() //nolint:errcheck // the run result carries the useful transport error
	if setup != nil {
		if err := setup(plugin); err != nil {
			takeObserverReceives(plugin)
			return fmt.Errorf("configure observer %s: %w", name, err)
		}
	}
	var reg sdk.Registration
	if registration != nil {
		reg = *registration
	}
	if extra := takeObserverReceives(plugin); len(extra) > 0 {
		reg.Receives = mergeReceiveDecls(reg.Receives, extra)
	}
	// Every observer built on Observe dispatches request quiesce and request
	// shutdown below to cleanly stop the daemon, and test observers that pass
	// an empty Sends slice dispatch arbitrary CLI/BGP/engine test commands.
	// Probe fixtures that test send refusal either pass an explicit Sends list
	// or call plugin.Run directly (busScenarioWorker) and stay fail-closed.
	if len(reg.Sends) == 0 {
		reg.Sends = mergeSendDecls(reg.Sends, defaultObserverSends)
	}
	reg.Sends = mergeSendDecls(reg.Sends, []sdk.MessageSendDecl{
		{Message: observerSendQuiesce},
		{Message: observerSendShutdown},
	})

	result := make(chan error, 1)
	started := make(chan struct{})
	plugin.OnAllPluginsReady(func() error {
		close(started)
		go func() {
			scenarioErr := invokeScenario(ctx, plugin, scenario)
			alreadyStopped := errors.Is(scenarioErr, errObserverDaemonStopped)
			if alreadyStopped {
				scenarioErr = nil
			}
			if scenarioErr == nil && !alreadyStopped {
				status, _, quiesceErr := plugin.DispatchCommand(ctx, "request quiesce")
				if quiesceErr != nil {
					scenarioErr = fmt.Errorf("observer quiesce: %w", quiesceErr)
				} else if status != statusDone {
					scenarioErr = fmt.Errorf("observer quiesce status is %q", status)
				}
			}
			// Reported HERE, before the shutdown below, because the runner reads
			// this sentinel out of the DAEMON's stderr: the engine relays a
			// plugin's stderr while that plugin's process and its own are alive
			// (plugin/process/process.go, relayStderrFrom). Run reports the same
			// error after Run returns, which is after the daemon was asked to
			// stop, and that line reaches the runner only if it wins the race
			// with the shutdown. Measured 2026-09-02: an observer asserting a
			// route that can never arrive still passed
			// test/plugin/rpki-group-action.ci, and reporting here made the same
			// assertion fail.
			ReportFailure(scenarioErr)
			result <- scenarioErr
			if !alreadyStopped {
				shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				_, _, _ = plugin.DispatchCommand(shutdownCtx, "request shutdown")
			}
		}()
		return nil
	})

	runErr := plugin.Run(ctx, &reg)
	return awaitObserverResult(started, result, runErr)
}

// awaitObserverResult preserves a scenario's verdict when the plugin transport
// stops first. A completed scenario owns the verdict. Transport closure after a
// successful scenario is expected because the scenario asks the daemon to stop.
func awaitObserverResult(started <-chan struct{}, result <-chan error, runErr error) error {
	completed := func(scenarioErr error) error {
		if scenarioErr == nil {
			return nil
		}
		return errors.Join(scenarioErr, runErr)
	}
	select {
	case scenarioErr := <-result:
		return completed(scenarioErr)
	default:
	}
	select {
	case <-started:
	case scenarioErr := <-result:
		return completed(scenarioErr)
	default:
		return runErr
	}

	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case scenarioErr := <-result:
		return completed(scenarioErr)
	case <-timer.C:
		return errors.Join(errors.New("observer scenario did not finish after its plugin transport stopped"), runErr)
	}
}

// answerQuery answers a declaration query with reg, and reports whether this
// process runs under one. A fixture calls it before newObserver, with the
// registration it passes to Run (through mergeObserverSends when it runs
// through runObserver), so `ze config validate` reads what the live start
// declares and the query connects nothing. Run derives some fields from
// callbacks (DrainHandler from OnDrain); no plugin exists under a query, so a
// fixture that registers such a callback states the field in reg itself.
func answerQuery(reg *sdk.Registration) (bool, error) {
	if !sdk.QueryModeRequested() {
		return false, nil
	}
	code := sdk.RunOrDeclare(reg, func() int {
		panic("BUG: fixture.answerQuery: RunOrDeclare activated under a declaration query")
	})
	if code != 0 {
		return true, fmt.Errorf("answer the declaration query: exit code %d", code)
	}
	return true, nil
}

// newObserver connects with the plugin name the daemon assigned to this
// process. The caller's name is only the fallback for direct SDK tests.
//
// Under a declaration query it refuses and connects nothing: the fixture
// reached its connection without answering the query, so `ze config validate`
// of every config that runs it fails. The refusal names the fix
// (TestEndpointFixturesAnswerDeclarationQuery finds such a fixture).
func newObserver(fallback string) (*sdk.Plugin, error) {
	if sdk.QueryModeRequested() {
		return nil, fmt.Errorf("fixture %s reached its daemon connection under a declaration query: "+
			"build the registration it runs, answer the query with answerQuery before newObserver, "+
			"then Run that same registration (fixture.go, answerQuery)", fallback)
	}
	name := env.Get("ze.plugin.name")
	if name == "" {
		name = fallback
	}
	return sdk.NewFromTLSEnv(name)
}

func invokeDriver(ctx context.Context, driver Driver, args []string) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("fixture panic: %v", recovered)
		}
	}()
	return driver(ctx, args)
}

func invokeScenario(ctx context.Context, plugin *sdk.Plugin, scenario ObserverScenario) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("observer panic: %v", recovered)
		}
	}()
	return scenario(ctx, plugin)
}

// Dispatch returns one command's status and decoded JSON value.
func Dispatch(ctx context.Context, plugin *sdk.Plugin, command string, value any) (string, error) {
	status, raw, err := plugin.DispatchCommand(ctx, command)
	if err != nil {
		return status, err
	}
	if value != nil && len(raw) != 0 {
		if err := json.Unmarshal(raw, value); err != nil {
			return status, fmt.Errorf("decode %q: %w", command, err)
		}
	}
	return status, nil
}

// reportedOnce says the sentinel has already been written, so the second report
// of one failure is dropped instead of printed twice.
var reportedOnce atomic.Bool

// ReportFailure emits the sentinel the .ci runner treats as an authoritative
// observer failure. Quoting with %q matches slog's text format.
//
// The FIRST failure is the one emitted, and a later call is dropped. An observer
// scenario reports where it fails, while the daemon is still alive to relay the
// line, and the process then exits through Run, which holds the same error.
func ReportFailure(err error) {
	if err == nil {
		return
	}
	if reportedOnce.Swap(true) {
		return
	}
	fmt.Fprintf(os.Stderr, "time=runtime level=ERROR msg=%q subsystem=test.observer\n", observerFailure+": "+err.Error())
}

// Poll retries predicate until it succeeds, the attempt count is exhausted, or
// the context is canceled.
func Poll(ctx context.Context, attempts int, delay time.Duration, predicate func() bool) bool {
	if attempts < 1 {
		attempts = 1
	}
	for attempt := range attempts {
		if predicate() {
			return true
		}
		if attempt+1 == attempts {
			break
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return false
		case <-timer.C:
		}
	}
	return false
}

// childEnvironment builds the environment for a child process, replacing every
// SPELLING of each overridden key rather than one of them.
//
// internal/core/env reads a ze variable case-insensitively and treats a dot, an
// underscore and a hyphen as one separator, so `ZE_REPO_ROOT` and `ze.repo.root` are one
// key to the reader and two entries in the environment. env.Set writes the
// canonical DOT spelling, which is deliberate and documented there, so a fixture
// that inherits a root from a caller and sets `ZE_REPO_ROOT` beside it hands the
// child both. env.ensureCache gives a dotted spelling priority regardless of
// order, so an appended uppercase override need not be the value the child reads.
//
// The verify engine is exactly that caller: dispatch.go sets `ze.repo.root` to
// the worktree before every action. Measured 2026-09-19 -- five `le-*` ui
// fixtures passed standalone and failed inside the sweep, each because `le`
// answered about the real checkout instead of the stand-in tree the fixture had
// built for it.
func childEnvironment(base []string, overrides map[string]string) []string {
	shadowed := make(map[string]bool, len(overrides))
	for key := range overrides {
		shadowed[environmentKeyReading(key)] = true
	}
	values := make(map[string]string, len(base)+len(overrides))
	for _, entry := range base {
		key, value, found := strings.Cut(entry, "=")
		if !found || shadowed[environmentKeyReading(key)] {
			continue
		}
		values[key] = value
	}
	maps.Copy(values, overrides)
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	result := make([]string, 0, len(keys))
	for _, key := range keys {
		result = append(result, key+"="+values[key])
	}
	return result
}

// environmentKeyReading renders a variable name the way internal/core/env reads
// it, so two spellings of one key compare equal here as they do there. It is
// env.Normalize, the package's own reading, so the two cannot drift.
func environmentKeyReading(key string) string {
	return env.Normalize(key)
}

// childEnvironmentAssignments is childEnvironment for a caller that already
// holds its overrides as `KEY=value` strings.
//
// An assignment with no `=` names a key and no value, which is not an override
// and is left to withoutEnv, the verb for dropping one.
func childEnvironmentAssignments(base []string, assignments ...string) []string {
	overrides := make(map[string]string, len(assignments))
	for _, assignment := range assignments {
		if key, value, found := strings.Cut(assignment, "="); found {
			overrides[key] = value
		}
	}
	return childEnvironment(base, overrides)
}
