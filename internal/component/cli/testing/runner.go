// Design: docs/architecture/config/yang-config-design.md — editor test infrastructure
// Related: fake_monitor.go -- option=monitor:ping=fake deterministic monitor fakes

package testing

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime/pprof"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/test/trace"
)

var (
	errNoConfigFileSpecifiedUseOption = errors.New("no config file specified (use option=file:path=...)")
	errDaemonNotReachable             = errors.New("daemon not reachable")
	errTimeoutNeedsValue              = errors.New("option=timeout needs value=<duration>")
)

// TestResult represents the outcome of running an .et test.
type TestResult struct {
	Passed   bool               `json:"passed"`   // Whether all expectations passed.
	Error    string             `json:"error"`    // Error message if failed.
	TempDir  string             `json:"temp-dir"` // Temp directory used (empty if cleaned up).
	Duration time.Duration      `json:"duration"`
	Steps    []trace.StepResult `json:"steps"`
}

// runETTest parses and executes an .et test from content string, with its
// declared timeout as the budget. Returns a TestResult with pass/fail status
// and any error message.
func runETTest(content string) *TestResult {
	return runETContent(content, 1)
}

// runETContent parses and executes an .et test from content string, with its
// declared timeout multiplied by headroom as the budget.
func runETContent(content string, headroom int) *TestResult {
	start := time.Now()
	result := &TestResult{}

	// Parse the .et content
	tc, err := parseETFile(content)
	if err != nil {
		result.Error = fmt.Sprintf("parse error: %v", err)
		return result
	}

	// Run the test case
	runResult := runTestCase(tc, headroom)
	result.Passed = runResult.Passed
	result.Error = runResult.Error
	result.TempDir = runResult.TempDir
	result.Steps = runResult.Steps
	result.Duration = time.Since(start)

	return result
}

// RunETFile loads and executes an .et test from a file path. The run's budget
// is its declared option=timeout (defaultTestTimeout when it declares none)
// multiplied by headroom, which MUST be at least 1: a caller running tests
// concurrently passes runner.ParallelTimeoutHeadroom, because authored
// timeouts are measured against an uncontended run. Execution is synchronous:
// only cooperative waits can be interrupted, and blocked commands retain their
// owner until return. The native suite uses a subprocess for hard deadlines.
func RunETFile(path string, headroom int) *TestResult {
	content, err := os.ReadFile(path) //nolint:gosec // Test file path
	if err != nil {
		return &TestResult{Error: fmt.Sprintf("reading file: %v", err)}
	}
	return runETContent(string(content), headroom)
}

// defaultTestTimeout is the budget of a test that declares no option=timeout.
const defaultTestTimeout = 30 * time.Second

// ContentBudget parses the authored snapshot and applies the same budget policy
// as the in-process runner. Process owners MUST start their deadline before
// allocating or starting the child, and MUST NOT multiply this answer again.
func ContentBudget(content string, headroom int) (time.Duration, error) {
	tc, err := parseETFile(content)
	if err != nil {
		return 0, fmt.Errorf("parse error: %w", err)
	}
	return testBudget(tc, headroom)
}

// ContentOptions validates the whole snapshot and its effective timeout before
// discovery admits it. Embedded file contents are not option declarations.
func ContentOptions(content string, headroom int) ([]Option, error) {
	tc, err := parseETFile(content)
	if err != nil {
		return nil, fmt.Errorf("parse error: %w", err)
	}
	if _, err := testBudget(tc, headroom); err != nil {
		return nil, err
	}
	return tc.Options, nil
}

// testBudget answers how long the test case may run: its declared option=timeout, or
// defaultTestTimeout when it declares none, multiplied by headroom. A timeout
// that does not parse is an error, never the default, so a typo cannot hand
// the test a budget nobody wrote.
func testBudget(tc *testCase, headroom int) (time.Duration, error) {
	if headroom < 1 {
		return 0, fmt.Errorf("timeout headroom %d: must be at least 1", headroom)
	}
	timeout := defaultTestTimeout
	for _, opt := range tc.Options {
		if opt.Type != etTimeout {
			continue
		}
		val, ok := opt.Values["value"]
		if !ok {
			return 0, errTimeoutNeedsValue
		}
		d, err := time.ParseDuration(val)
		if err != nil {
			return 0, fmt.Errorf("option=timeout:value=%s: %w", val, err)
		}
		if d <= 0 {
			return 0, fmt.Errorf("option=timeout:value=%s: set value to a positive duration", val)
		}
		timeout = d
	}
	if timeout > time.Duration(math.MaxInt64)/time.Duration(headroom) {
		return 0, fmt.Errorf("option=timeout with headroom %d exceeds the duration limit: reduce the timeout", headroom)
	}
	return timeout * time.Duration(headroom), nil
}

// runTestCase owns synchronous in-process test execution and cleanup. Its
// context interrupts cooperative waits, not blocked commands. A blocked command
// keeps this call attached until it returns; the native suite uses an owned
// process for hard deadlines. No timeout publishes a still-running goroutine.
func runTestCase(tc *testCase, headroom int) (result *TestResult) {
	budget, err := testBudget(tc, headroom)
	if err != nil {
		return &TestResult{Error: err.Error()}
	}

	ctx, cancel := context.WithTimeout(context.Background(), budget)
	defer cancel()

	tmpDir, err := os.MkdirTemp("", "ze-editor-test-*")
	if err != nil {
		var tb textbuf.Buffer
		return &TestResult{Error: tb.Str("creating temp dir: ").Err(err).String()}
	}

	defer func() {
		if err := os.RemoveAll(tmpDir); err != nil {
			result.Passed = false
			result.TempDir = tmpDir
			result.Error = errors.Join(errors.New(result.Error), err).Error()
		}
	}()
	result = runTestCaseInContext(ctx, tc, tmpDir)
	if ctx.Err() != nil {
		result.Passed = false
		result.Error = errors.Join(errors.New(result.Error), errors.New(timedOutError(budget))).Error()
	}
	return result
}

// timedOutError names the budget and writes every goroutine's stack to a
// ze-editor-hang-stacks-*.txt file in the system temp directory, so the
// diagnostic survives the run rather than being lost with it.
//
// The synchronous helper writes this after model/store closure, outside the
// working directory removed before return. The native process owner separately
// captures the child while it is blocked. Both retain diagnostics for post-mortem.
func timedOutError(budget time.Duration) string {
	var tb textbuf.Buffer
	tb.Str("timed out after ").Str(budget.String())
	f, err := os.CreateTemp("", "ze-editor-hang-stacks-*.txt")
	if err != nil {
		return tb.Str(" (stacks not written: ").Err(err).Str(")").String()
	}
	defer f.Close() //nolint:errcheck // best effort diagnostics file
	if err := pprof.Lookup("goroutine").WriteTo(f, 2); err != nil {
		return tb.Str(" (stacks not written: ").Err(err).Str(")").String()
	}
	return tb.Str("; goroutine stacks: ").Str(f.Name()).String()
}

// runTestCaseIn executes a parsed test case with tmpDir as its working
// directory. The caller owns tmpDir and MUST remove it.
//
// The directory holds the tmpfs fixture files, written without a sync, and a
// blob-mode test's backup artifact. A tree-mode store lives in memory and
// closes with the run (createRunnerStore), so a caller asserts on stored keys
// through the .et (expect=key) rather than by reopening the directory.
func runTestCaseIn(tc *testCase, tmpDir string) *TestResult {
	return runTestCaseInContext(context.Background(), tc, tmpDir)
}

// RunETContentIn runs immutable authored content on the calling goroutine.
// The caller MUST own and remove directory after return. Cancellation interrupts
// cooperative waits; a blocked command requires the process owner to kill and
// reap the child. This function never promises a hard in-process timeout.
func RunETContentIn(ctx context.Context, content, directory string) *TestResult {
	start := time.Now()
	tc, err := parseETFile(content)
	if err != nil {
		return &TestResult{Error: "parse error: " + err.Error(), TempDir: directory, Duration: time.Since(start)}
	}
	result := runTestCaseInContext(ctx, tc, directory)
	result.TempDir = directory
	if err := ctx.Err(); err != nil {
		result.Passed = false
		result.Error = errors.Join(errors.New(result.Error), err).Error()
	}
	result.Duration = time.Since(start)
	return result
}

func runTestCaseInContext(ctx context.Context, tc *testCase, tmpDir string) *TestResult {
	result := &TestResult{}
	if err := ctx.Err(); err != nil {
		result.Error = err.Error()
		return result
	}

	// Write tmpfs files to temp directory
	for _, tf := range tc.Tmpfs {
		filePath := filepath.Join(tmpDir, tf.Path)

		// Guard against path traversal (e.g., "../../../etc/cron.d/malicious").
		if !strings.HasPrefix(filepath.Clean(filePath), filepath.Clean(tmpDir)+string(os.PathSeparator)) {
			var tb textbuf.Buffer
			result.Error = tb.Str("path traversal in tmpfs: ").Str(tf.Path).String()
			return result
		}

		// Create parent directories if needed
		if dir := filepath.Dir(filePath); dir != tmpDir {
			if err := os.MkdirAll(dir, 0o750); err != nil {
				result.Error = fmt.Sprintf("creating dir for %s: %v", tf.Path, err)
				return result
			}
		}

		// Determine file mode
		mode := os.FileMode(0o600)
		if tf.Mode != "" {
			if m, err := strconv.ParseUint(tf.Mode, 8, 32); err == nil {
				mode = os.FileMode(m)
			}
		}

		if err := os.WriteFile(filePath, []byte(tf.Content), mode); err != nil {
			result.Error = fmt.Sprintf("writing %s: %v", tf.Path, err)
			return result
		}
	}

	// Get config file path from options
	configPath := ""
	width := 80
	height := 24
	reloadMode := ""           // "success", "fail", or "" (standalone)
	lifecycleMode := ""        // "wired" = canonical lifecycle executor
	useHistoryStore := false   // option=history:store -- persist history in the shared tree
	editorMode := "config"     // option=mode:value=operational -- operational-only mode
	monitorPing := ""          // option=monitor:ping=fake -- deterministic ping factory + resolvers
	storageMode := ""          // option=storage:value=tree|blob -- blob is a `ze config edit --backup` artifact
	withConfirmWindow := false // option=confirm-window -- the daemon's confirmed-commit window
	sessionUser := ""
	sessionOrigin := ""

	for _, opt := range tc.Options {
		switch opt.Type {
		case etFile:
			if path, ok := opt.Values["path"]; ok {
				configPath = filepath.Join(tmpDir, path)
			}
		case "width":
			if val, ok := opt.Values["value"]; ok {
				if w, err := strconv.Atoi(val); err == nil {
					width = w
				}
			}
		case "height":
			if val, ok := opt.Values["value"]; ok {
				if h, err := strconv.Atoi(val); err == nil {
					height = h
				}
			}
		case optionReload:
			mode, ok := opt.Values["mode"]
			if !ok {
				result.Error = "option=reload needs mode=success or mode=fail"
				return result
			}
			reloadMode = mode
		case optionConfirmWindow:
			if len(opt.Values) != 0 {
				result.Error = "option=confirm-window takes no value: write option=confirm-window"
				return result
			}
			withConfirmWindow = true
		case "lifecycle":
			if mode, ok := opt.Values["mode"]; ok {
				lifecycleMode = mode
			}
		case "history":
			if _, ok := opt.Values["store"]; ok {
				useHistoryStore = true
			}
		case etMode:
			if val, ok := opt.Values["value"]; ok {
				editorMode = val
			}
		case etSession:
			if user, ok := opt.Values["user"]; ok {
				sessionUser = user
			}
			if origin, ok := opt.Values["origin"]; ok {
				sessionOrigin = origin
			}
		case "monitor":
			if ping, ok := opt.Values["ping"]; ok {
				monitorPing = ping
			}
		case "storage":
			if val, ok := opt.Values["value"]; ok {
				storageMode = val
			}
		}
	}

	// Every session and restart shares one lifetime owner, just as daemon
	// editors do. Fixtures seed config keys once, never on model restart.
	configStore, storeErr := createRunnerStore(tmpDir, storageMode, tc.Tmpfs)
	if storeErr != nil {
		result.Error = storeErr.Error()
		return result
	}
	defer func() {
		if err := configStore.Close(); err != nil {
			result.Passed = false
			result.Error = errors.Join(errors.New(result.Error), err).Error()
		}
	}()
	// One simulated daemon serves every model, as one daemon serves every SSH
	// session. Its window stops after the models close (defers run last first).
	daemon, daemonErr := newHeadlessDaemon(configStore, configPath, reloadMode, withConfirmWindow)
	if daemonErr != nil {
		result.Error = daemonErr.Error()
		return result
	}
	defer daemon.stop()
	var models []*headlessModel
	defer func() {
		for _, model := range models {
			if err := model.close(); err != nil {
				result.Passed = false
				if result.Error == "" {
					result.Error = err.Error()
				} else {
					result.Error = errors.Join(errors.New(result.Error), err).Error()
				}
			}
		}
	}()

	// Every constructor uses the same resize event as an interactive terminal.
	// Apply it before any authored step, including after a restart or session creation.
	sizeModel := func(hm *headlessModel, err error) (*headlessModel, error) {
		if err != nil {
			return nil, err
		}
		models = append(models, hm)
		hm.canceled = ctx.Done()
		if err := hm.sendMsg(tea.WindowSizeMsg{Width: width, Height: height}); err != nil {
			return nil, err
		}
		return hm, nil
	}

	// The initial session editor keeps this identity across restart=.
	initialIdentity := sessionIdentity{user: sessionUser, origin: sessionOrigin, start: time.Now()}

	// createModel builds a HeadlessModel based on the current mode.
	createModel := func() (*headlessModel, error) {
		if editorMode == "operational" || editorMode == "command" {
			return sizeModel(newHeadlessCommandModel())
		}
		if configPath == "" {
			return nil, errNoConfigFileSpecifiedUseOption
		}
		if storageMode == storageModeBlob {
			return sizeModel(newHeadlessBackupModel(configStore, configPath, sessionUser))
		}
		if _, statErr := os.Stat(configPath); os.IsNotExist(statErr) {
			return nil, fmt.Errorf("config file not found: %s", configPath)
		}
		if sessionUser != "" {
			return sizeModel(newHeadlessSessionModel(daemon, initialIdentity))
		}
		return sizeModel(newHeadlessModel(configStore, configPath))
	}

	// wire gives every model the test's options: the initial one, each
	// session= and each restart=, so no model silently runs without one.
	wire := func(hm *headlessModel) {
		hm.setTmpDir(tmpDir)
		hm.store = configStore
		if useHistoryStore {
			hm.Model().SetHistory(cli.NewHistory(configStore, "testuser"))
		}
		// A session editor got the daemon at construction (NewSessionEditor);
		// a backup editor publishes offline and MUST NOT get a notifier.
		if hm.editor != nil && !hm.editor.HasSession() && daemon.reload != nil {
			hm.SetReloadNotifier(daemon.reload)
		}
		// Lifecycle controls use the same executor as every other operation.
		// The fixture installs no unscoped callback bypassing command dispatch.
		if lifecycleMode == "wired" {
			hm.Model().SetCommandExecutor(func(string) (cli.CommandOutput, error) {
				return cli.CommandOutput{}, nil
			})
		}
		// Deterministic monitor ping factory + resolvers if requested.
		if monitorPing == "fake" {
			wireFakePingMonitor(hm)
		}
	}

	hm, hmErr := createModel()
	if hmErr != nil {
		result.Error = fmt.Sprintf("creating editor: %v", hmErr)
		return result
	}
	wire(hm)

	// Each selection retains its construction recipe. Restarting a named
	// session must not fall back to the file's initial mode or identity.
	type editorInstance struct {
		model  *headlessModel
		create func() (*headlessModel, error)
	}
	createCurrent := createModel
	// Multi-session map: session name -> model and its construction recipe.
	// The initial editor is selectable as session=initial.
	// SEQUENTIAL: test steps run serially; no concurrent map access.
	sessions := map[string]editorInstance{initialSessionName: {model: hm, create: createModel}}

	// Process steps in order (inputs, expectations, waits, sessions interleaved)
	for stepIdx, step := range tc.Steps {
		if err := ctx.Err(); err != nil {
			result.Error = err.Error()
			return result
		}
		stepNum := stepIdx + 1
		switch step.Type {
		case StepFixture:
			fixture := tc.Fixtures[step.FixtureIndex]
			fixtureErr := applyFixture(fixture, hm, daemon)
			result.Steps = append(result.Steps, trace.StepResult{
				Step: stepNum, Kind: etFixture, Assert: fixture.name(),
				Passed: fixtureErr == nil, Detail: trace.ErrString(fixtureErr),
			})
			if fixtureErr != nil {
				var tb textbuf.Buffer
				result.Error = tb.Str("step ").Int(int64(stepNum)).Str(" (fixture ").Str(fixture.name()).Str("): ").Err(fixtureErr).String()
				return result
			}

		case StepSession:
			sa := tc.Sessions[step.SessionIndex]
			if sa.User == "" {
				existing, ok := sessions[sa.Name]
				if !ok {
					result.Steps = append(result.Steps, trace.StepResult{
						Step: stepNum, Kind: etSession, Assert: sa.Name,
						Passed: false, Detail: "unknown session",
					})
					var tb textbuf.Buffer
					result.Error = tb.Str("step ").Int(int64(stepNum)).Str(": unknown session ").Str(sa.Name).String()
					return result
				}
				result.Steps = append(result.Steps, trace.StepResult{
					Step: stepNum, Kind: etSession, Assert: sa.Name, Passed: true,
				})
				hm, createCurrent = existing.model, existing.create
			} else {
				// The identity is fixed here, so a restart reattaches the same
				// session id; start= makes that id one the test can type.
				identity := sessionIdentity{user: sa.User, origin: sa.Origin, start: sa.Start}
				if identity.start.IsZero() {
					identity.start = time.Now()
				}
				createSession := func() (*headlessModel, error) {
					return sizeModel(newHeadlessSessionModel(daemon, identity))
				}
				newHM, sessionErr := createSession()
				result.Steps = append(result.Steps, trace.StepResult{
					Step: stepNum, Kind: etSession, Assert: sa.Name,
					Passed: sessionErr == nil, Detail: trace.ErrString(sessionErr),
				})
				if sessionErr != nil {
					var tb textbuf.Buffer
					result.Error = tb.Str("step ").Int(int64(stepNum)).Str(" (session ").Str(sa.Name).Str("): ").Err(sessionErr).String()
					return result
				}
				wire(newHM)
				sessions[sa.Name] = editorInstance{model: newHM, create: createSession}
				hm, createCurrent = newHM, createSession
			}

		case StepRestart:
			// State commands are already applied. Cancel and join timers before
			// replacing the model; waiting for their expiry is not shutdown.
			if err := hm.close(); err != nil {
				result.Error = fmt.Sprintf("step %d (restart): closing editor: %v", stepNum, err)
				return result
			}
			newHM, restartErr := createCurrent()
			result.Steps = append(result.Steps, trace.StepResult{
				Step: stepNum, Kind: etRestart,
				Passed: restartErr == nil, Detail: trace.ErrString(restartErr),
			})
			if restartErr != nil {
				var tb textbuf.Buffer
				result.Error = tb.Str("step ").Int(int64(stepNum)).Str(" (restart): ").Err(restartErr).String()
				return result
			}
			wire(newHM)
			for name, session := range sessions {
				if session.model == hm {
					session.model = newHM
					sessions[name] = session
				}
			}
			hm = newHM

		case StepInput:
			inp := tc.Inputs[step.InputIndex]
			input := inp.toInput()
			msgs, err := input.toMessages()
			if err != nil {
				result.Steps = append(result.Steps, trace.StepResult{
					Step: stepNum, Kind: etInput, Assert: inp.Action,
					Passed: false, Detail: err.Error(),
				})
				var tb textbuf.Buffer
				result.Error = tb.Str("step ").Int(int64(stepNum)).Str(" (input): ").Err(err).String()
				return result
			}
			var sendErr error
			for _, msg := range msgs {
				if sendErr = hm.sendMsg(msg); sendErr != nil {
					break
				}
			}
			result.Steps = append(result.Steps, trace.StepResult{
				Step: stepNum, Kind: "input", Assert: inp.Action,
				Passed: sendErr == nil, Detail: trace.ErrString(sendErr),
			})
			if sendErr != nil {
				var tb textbuf.Buffer
				result.Error = tb.Str("step ").Int(int64(stepNum)).Str(" (input): sending: ").Err(sendErr).String()
				return result
			}

		case StepExpect:
			// State commands and their cascades complete synchronously.
			// Settle the current validation generation; recurring timers are
			// advanced by authored waits, not by retrying a failed assertion.
			exp := tc.Expects[step.ExpectIndex]
			lastErr := hm.settleWait()
			if lastErr == nil {
				lastErr = checkExpectation(exp, hm)
			}
			result.Steps = append(result.Steps, trace.StepResult{
				Step: stepNum, Kind: etExpect, Assert: exp.Type,
				Passed: lastErr == nil, Detail: trace.ErrString(lastErr),
			})
			if lastErr != nil {
				var tb textbuf.Buffer
				result.Error = tb.Str("step ").Int(int64(stepNum)).Str(" (expect ").Str(exp.Type).Str("): ").Err(lastErr).String()
				return result
			}

		case StepWait:
			err := hm.wait(tc.Waits[step.WaitIndex])
			result.Steps = append(result.Steps, trace.StepResult{
				Step: stepNum, Kind: etWait, Passed: err == nil, Detail: trace.ErrString(err),
			})
			if err != nil {
				result.Error = fmt.Sprintf("step %d (wait): %v", stepNum, err)
				return result
			}
		default:
			panic("BUG: invalid editor test step type")
		}
	}

	// All expectations passed
	result.Passed = true
	return result
}
