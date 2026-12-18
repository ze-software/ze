// Design: docs/functional-tests.md -- live smoke case runner over .ci fixtures
// Related: build.go -- race-enabled ze binary build; config_inject.go -- separate-process bus injection
// Related: verdict.go -- JudgeRunningSet and JudgeCase
package testsmoke

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	coreenv "github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/test/runner"
	"github.com/ze-software/ze/internal/test/sessionpath"
	"github.com/ze-software/ze/internal/test/tmpfs"
)

const (
	linuxOS              = "linux"
	skipReasonNeedsLinux = "needs-linux"

	defaultDaemonReadyText = "Ze running."
	daemonReadyFileName    = "daemon.ready"
	stderrLogFileName      = "daemon.stderr.log"

	maxCapturedOutputBytes = 4 << 20
	readyFilePollInterval  = 25 * time.Millisecond
	runningSetPollInterval = 100 * time.Millisecond
	// Each bound below covers the start of a race-built process on a host that
	// runs other cases. It decides only when a failure is reported, and the case
	// budget bounds the sum.
	runningSetPollTimeout  = 25 * time.Second
	cliQueryTimeout        = 15 * time.Second
	backgroundReadyTimeout = 20 * time.Second
	childWaitDelay         = 2 * time.Second

	subsystemListCommand = "show system subsystem list | json"
)

// RunCase executes one plugin smoke case in `ProcessModeInternal` or
// `ProcessModeExternal`. It enforces pre-run skips (`RunsInProcessOnly`,
// `needs-linux`, `# smoke-opt-out:`), leases ports, and injects
// `process separate;` in external mode. It starts background mocks and the
// daemon through `runner.StartServerProcess`. It verifies the plugin with
// `show system subsystem list | json` before and after the hold window. It then
// stops the daemon with SIGTERM and classifies the outcome with JudgeCase.
//
// A case that ctx ends before its daemon starts answers `CaseNotRun`. One that
// ctx ends while it runs keeps its verdict, with the stop named first.
func RunCase(ctx context.Context, spec CaseSpec, opts CaseOptions) CaseResult {
	start := time.Now()
	result := CaseResult{
		Plugin:      spec.Plugin.Name,
		ProcessMode: spec.ProcessMode,
	}

	if spec.ProcessMode == ProcessModeExternal {
		if spec.Plugin.RunsInProcessOnly {
			result.Status = CaseSkipped
			result.SkipReason = "RunsInProcessOnly"
			result.Duration = time.Since(start)
			return result
		}
	}

	fixturePath := spec.FixturePath
	if fixturePath == "" {
		fixturePath = FixturePath(spec.Plugin)
	}

	rawFixture, err := os.ReadFile(fixturePath) //nolint:gosec // fixturePath comes from registry discovery or selftest
	if err != nil {
		result.Status = CaseFailed
		result.Duration = time.Since(start)
		if errors.Is(err, os.ErrNotExist) {
			result.Verdict = CaseVerdict{
				Plugin:       spec.Plugin.Name,
				ProcessMode:  spec.ProcessMode,
				Class:        FailureMissingFixture,
				Detail:       "missing smoke fixture: " + fixturePath,
				EvidencePath: fixturePath,
			}
			return result
		}
		result.Verdict = CaseVerdict{
			Plugin:       spec.Plugin.Name,
			ProcessMode:  spec.ProcessMode,
			Class:        FailureMissingFixture,
			Detail:       "cannot read smoke fixture " + fixturePath + ": " + err.Error(),
			EvidencePath: fixturePath,
		}
		return result
	}

	dirs, dirIssues := ParseFixtureDirectives(string(rawFixture))
	if len(dirIssues) > 0 {
		result.Status = CaseFailed
		result.Duration = time.Since(start)
		result.Verdict = CaseVerdict{
			Plugin:       spec.Plugin.Name,
			ProcessMode:  spec.ProcessMode,
			Class:        FailureStartupRefusal,
			Detail:       "invalid smoke directive in " + fixturePath + ": " + strings.Join(dirIssues, "; "),
			EvidencePath: fixturePath,
		}
		return result
	}
	if dirs.OptOut {
		result.Status = CaseSkipped
		result.SkipReason = "smoke-opt-out: " + dirs.OptOutReason
		result.Duration = time.Since(start)
		return result
	}

	rec, parseErr := runner.ParseCIFile(fixturePath)
	if parseErr != nil {
		result.Status = CaseFailed
		result.Duration = time.Since(start)
		result.Verdict = CaseVerdict{
			Plugin:       spec.Plugin.Name,
			ProcessMode:  spec.ProcessMode,
			Class:        FailureStartupRefusal,
			Detail:       "cannot parse smoke fixture " + fixturePath + ": " + parseErr.Error(),
			EvidencePath: fixturePath,
		}
		return result
	}

	hostOS := opts.HostOS
	if hostOS == "" {
		hostOS = runtime.GOOS
	}
	if rec.NeedsLinux {
		if hostOS != linuxOS {
			result.Status = CaseSkipped
			result.SkipReason = skipReasonNeedsLinux
			result.Duration = time.Since(start)
			return result
		}
	}
	if rec.SkipReason != "" {
		result.Status = CaseSkipped
		result.SkipReason = rec.SkipReason
		result.Duration = time.Since(start)
		return result
	}

	caseBudget, stopBound, holdTime, budgetErr := resolveCaseTimings(rec, dirs, opts)
	if budgetErr != nil {
		result.Status = CaseFailed
		result.Duration = time.Since(start)
		result.Verdict = CaseVerdict{
			Plugin:       spec.Plugin.Name,
			ProcessMode:  spec.ProcessMode,
			Class:        FailureStartupRefusal,
			Detail:       budgetErr.Error(),
			EvidencePath: fixturePath,
		}
		return result
	}

	if stopped := context.Cause(ctx); stopped != nil {
		return notRunResult(result, stopped)
	}
	result = executeLiveCase(ctx, spec, opts, rec, caseBudget, stopBound, holdTime, start)
	blameStoppedRun(ctx, &result)
	return result
}

func resolveCaseTimings(rec *runner.Record, dirs FixtureDirectives, opts CaseOptions) (caseBudget, stopBound, holdTime time.Duration, err error) {
	caseBudget = opts.CaseBudget
	if caseBudget == 0 {
		caseBudget = DefaultCaseBudget
		if rawTimeout, ok := rec.Extra["timeout"]; ok {
			if parsed, parseErr := time.ParseDuration(rawTimeout); parseErr == nil {
				if parsed > 0 {
					caseBudget = parsed
				}
			}
		}
	}

	stopBound = opts.StopBound
	if stopBound == 0 {
		stopBound = DefaultStopBound
	}

	holdTime = opts.HoldTime
	if holdTime == 0 {
		holdTime = DefaultHoldTime
	}
	if dirs.HasHold {
		holdTime = dirs.Hold
	}

	if err := ValidateHoldTime(holdTime, caseBudget, stopBound); err != nil {
		return 0, 0, 0, err
	}
	return caseBudget, stopBound, holdTime, nil
}

func executeLiveCase(
	ctx context.Context,
	spec CaseSpec,
	opts CaseOptions,
	rec *runner.Record,
	caseBudget, stopBound, holdTime time.Duration,
	start time.Time,
) CaseResult {
	result := CaseResult{
		Plugin:      spec.Plugin.Name,
		ProcessMode: spec.ProcessMode,
	}

	if opts.ZeBin == "" {
		result.Status = CaseFailed
		result.Duration = time.Since(start)
		result.Verdict = CaseVerdict{
			Plugin:      spec.Plugin.Name,
			ProcessMode: spec.ProcessMode,
			Class:       FailureStartupRefusal,
			Detail:      "smoke runner requires CaseOptions.ZeBin",
		}
		return result
	}

	daemonStep, bgSteps, stepErr := classifyFixtureSteps(rec.RunCommands)
	if stepErr != nil {
		result.Status = CaseFailed
		result.Duration = time.Since(start)
		result.Verdict = CaseVerdict{
			Plugin:       spec.Plugin.Name,
			ProcessMode:  spec.ProcessMode,
			Class:        FailureStartupRefusal,
			Detail:       stepErr.Error(),
			EvidencePath: rec.CIFile,
		}
		return result
	}

	portLease, leaseErr := runner.LeaseTestPorts(rec.Port)
	if leaseErr != nil {
		result.Status = CaseFailed
		result.Duration = time.Since(start)
		result.Verdict = CaseVerdict{
			Plugin:      spec.Plugin.Name,
			ProcessMode: spec.ProcessMode,
			Class:       FailureStartupRefusal,
			Detail:      "lease ports for smoke case: " + leaseErr.Error(),
		}
		return result
	}
	defer portLease.Release()

	caseDirs, dirsErr := createCaseDirs(opts)
	if dirsErr != nil {
		result.Status = CaseFailed
		result.Duration = time.Since(start)
		result.Verdict = CaseVerdict{
			Plugin:      spec.Plugin.Name,
			ProcessMode: spec.ProcessMode,
			Class:       FailureStartupRefusal,
			Detail:      "prepare smoke case directories: " + dirsErr.Error(),
		}
		return result
	}

	removeCaseDir := true
	defer func() {
		if removeCaseDir {
			if !opts.KeepScratch {
				_ = os.RemoveAll(caseDirs.root)
			}
		}
	}()

	expectedSubsystem, writeErr := materializeCaseTmpfs(rec, portLease.Start, &daemonStep, spec.Plugin.Name, spec.ProcessMode, caseDirs.work)
	if writeErr != nil {
		result.Status = CaseFailed
		result.Duration = time.Since(start)
		result.Verdict = CaseVerdict{
			Plugin:      spec.Plugin.Name,
			ProcessMode: spec.ProcessMode,
			Class:       FailureStartupRefusal,
			Detail:      "prepare smoke fixture files: " + writeErr.Error(),
		}
		return result
	}

	baseEnv := append(buildCaseEnv(caseDirs, opts, rec.EnvVars, portLease.Start), concurrencyEnv(&opts, caseBudget)...)
	daemonEnv := append(slices.Clone(baseEnv),
		"ZE_CRASH_DIR="+caseDirs.crashes,
		"ZE_READY_FILE="+filepath.Join(caseDirs.work, daemonReadyFileName),
	)
	probeEnv := append(slices.Clone(baseEnv), "ZE_CRASH_DIR="+caseDirs.cliCrashes)

	stopBound = opts.widen(stopBound)
	caseCtx, cancelCase := context.WithTimeout(ctx, opts.widen(caseBudget))
	defer cancelCase()

	bgProcs, bgErr := startBackgroundHelpers(caseCtx, bgSteps, portLease.Start, caseDirs.work, probeEnv, opts.ZeBin, caseDirs.leBin)
	defer stopServerProcesses(bgProcs)
	if bgErr != nil {
		result.Status = CaseFailed
		result.Duration = time.Since(start)
		result.Verdict = CaseVerdict{
			Plugin:      spec.Plugin.Name,
			ProcessMode: spec.ProcessMode,
			Class:       FailureStartupRefusal,
			Detail:      "start background fixture helper: " + bgErr.Error(),
		}
		return result
	}

	evidence := runDaemonLifecycle(
		caseCtx,
		spec,
		opts.ZeBin,
		caseDirs,
		&daemonStep,
		portLease.Start,
		daemonEnv,
		probeEnv,
		expectedSubsystem,
		holdTime,
		stopBound,
	)

	if evidence.Stderr != "" {
		stderrPath := filepath.Join(caseDirs.root, stderrLogFileName)
		if writeLogErr := os.WriteFile(stderrPath, []byte(evidence.Stderr), 0o600); writeLogErr == nil {
			evidence.StderrPath = stderrPath
		}
	}

	verdict := JudgeCase(evidence)
	result.Verdict = verdict
	result.Duration = time.Since(start)
	if verdict.Passed {
		result.Status = CasePassed
		return result
	}

	removeCaseDir = false
	result.Status = CaseFailed
	return result
}

type caseDirSet struct {
	root       string
	work       string
	crashes    string
	cliCrashes string
	shim       string
	leBin      string
}

func createCaseDirs(opts CaseOptions) (caseDirSet, error) {
	parent := opts.ScratchDir
	if parent == "" {
		if opts.Root != "" {
			parent = sessionpath.EnsureScratchRoot(opts.Root)
		}
	}
	if parent != "" {
		if err := os.MkdirAll(parent, 0o750); err != nil {
			return caseDirSet{}, err
		}
	}
	root, err := os.MkdirTemp(parent, "smoke-case-*")
	if err != nil {
		return caseDirSet{}, err
	}

	dirs := caseDirSet{
		root:       root,
		work:       filepath.Join(root, "work"),
		crashes:    filepath.Join(root, "crashes"),
		cliCrashes: filepath.Join(root, "cli-crashes"),
		shim:       filepath.Join(root, "binshim"),
	}
	for _, spec := range []struct {
		path string
		mode os.FileMode
	}{
		{dirs.work, 0o750},
		{dirs.crashes, 0o700},
		{dirs.cliCrashes, 0o700},
		{dirs.shim, 0o750},
	} {
		if mkErr := os.MkdirAll(spec.path, spec.mode); mkErr != nil {
			_ = os.RemoveAll(root)
			return caseDirSet{}, mkErr
		}
	}

	leBin := opts.LEBin
	if leBin == "" {
		if exe, exeErr := os.Executable(); exeErr == nil {
			leBin = exe
		}
	}
	dirs.leBin = leBin

	if err := linkBinary(dirs.shim, dutBinName, opts.ZeBin); err != nil {
		_ = os.RemoveAll(root)
		return caseDirSet{}, err
	}
	if leBin != "" {
		if err := linkBinary(dirs.shim, "le", leBin); err != nil {
			_ = os.RemoveAll(root)
			return caseDirSet{}, err
		}
	}

	return dirs, nil
}

func linkBinary(dir, name, target string) error {
	abs, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	return os.Symlink(abs, filepath.Join(dir, name))
}

func classifyFixtureSteps(commands []runner.RunCommand) (daemonStep runner.RunCommand, bgSteps []runner.RunCommand, err error) {
	ordered := slices.Clone(commands)
	slices.SortFunc(ordered, func(a, b runner.RunCommand) int {
		return a.Seq - b.Seq
	})

	foundDaemon := false
	for i := range ordered {
		cmd := &ordered[i]
		args, splitErr := runner.SplitCommand(cmd.Exec)
		if splitErr != nil {
			continue
		}
		if len(args) >= 2 {
			if args[0] == dutBinName {
				if runner.DaemonConfigArg(args[1:]) >= 0 {
					daemonStep = *cmd
					foundDaemon = true
					continue
				}
			}
		}
		if !foundDaemon {
			if cmd.Mode == "background" {
				bgSteps = append(bgSteps, *cmd)
			}
		}
	}

	if !foundDaemon {
		return runner.RunCommand{}, nil, errors.New("smoke fixture declares no ze daemon start command")
	}
	return daemonStep, bgSteps, nil
}

func materializeCaseTmpfs(
	rec *runner.Record,
	port int,
	daemonStep *runner.RunCommand,
	pluginName, processMode, workDir string,
) (string, error) {
	expandedExec := runner.ExpandPorts(daemonStep.Exec, port)
	args, err := runner.SplitCommand(expandedExec)
	if err != nil {
		return "", err
	}
	cfgIdx := runner.DaemonConfigArg(args[1:])
	cfgName := ""
	if cfgIdx >= 0 {
		cfgName = args[1+cfgIdx]
	}

	expectedSubsystem := pluginName
	v := tmpfs.New()
	for path, file := range rec.TmpfsFiles {
		content := runner.ExpandPorts(string(file.Content), port)
		if path == cfgName {
			epName, epErr := ExtractEndpointName(content, pluginName)
			if epErr != nil {
				return "", epErr
			}
			expectedSubsystem = epName
			if processMode == ProcessModeExternal {
				injected, injErr := InjectSeparateProcessConfig(content, pluginName)
				if injErr != nil {
					return "", injErr
				}
				content = injected
			}
		}
		v.AddFileMode(path, []byte(content), file.Mode)
	}
	if err := v.WriteTo(workDir); err != nil {
		return "", err
	}
	return expectedSubsystem, nil
}

func buildCaseEnv(dirs caseDirSet, opts CaseOptions, fixtureEnv []string, port int) []string {
	stripped := coreenv.Without(
		os.Environ(),
		"ze.crash.dir",
		"ze.ready.file",
		"ze.le.build.name",
		"ze.log.relay",
		"ze.config.dir",
	)
	out := make([]string, 0, len(stripped)+len(fixtureEnv)+len(opts.ExtraEnv)+8)
	for _, entry := range stripped {
		name, _, _ := strings.Cut(entry, "=")
		if name == "PATH" {
			continue
		}
		if name == "XDG_DATA_HOME" {
			continue
		}
		if name == "CGO_ENABLED" {
			continue
		}
		out = append(out, entry)
	}

	var pathBuf textbuf.Buffer
	pathBuf.Str("PATH=").Str(dirs.shim).Byte(os.PathListSeparator).Str(filepath.Dir(opts.ZeBin))
	if existing := os.Getenv("PATH"); existing != "" {
		pathBuf.Byte(os.PathListSeparator).Str(existing)
	}
	out = append(out,
		pathBuf.String(),
		"GOTRACEBACK=all",
		"ZE_LOG_RELAY=warn",
		"ZE_CONFIG_DIR="+dirs.work,
		"XDG_DATA_HOME="+dirs.work,
		"CGO_ENABLED=0",
	)

	for _, kv := range fixtureEnv {
		out = append(out, runner.ExpandPorts(kv, port))
	}
	out = append(out, opts.ExtraEnv...)
	return out
}

func startBackgroundHelpers(
	ctx context.Context,
	steps []runner.RunCommand,
	port int,
	workDir string,
	env []string,
	zeBin, leBin string,
) ([]*runner.ServerProcess, error) {
	procs := make([]*runner.ServerProcess, 0, len(steps))
	for i := range steps {
		step := &steps[i]
		expanded := runner.ExpandPorts(step.Exec, port)
		args, err := runner.SplitCommand(expanded)
		if err != nil {
			return procs, err
		}
		prog := resolveChildProgram(args[0], zeBin, leBin)
		cmd := exec.CommandContext(ctx, prog, args[1:]...) //nolint:gosec // fixture command parsed from smoke.ci
		cmd.Dir = workDir
		cmd.Env = env
		cmd.WaitDelay = childWaitDelay

		var readyCh chan struct{}
		var outBuf *lockedBuffer
		if step.Ready == "" {
			outBuf = newLockedBuffer("", nil)
		} else {
			readyCh = make(chan struct{})
			outBuf = newLockedBuffer(step.Ready, readyCh)
		}
		cmd.Stdout = outBuf
		cmd.Stderr = outBuf

		proc, startErr := runner.StartServerProcess(cmd)
		if startErr != nil {
			return procs, startErr
		}
		procs = append(procs, proc)

		if readyCh != nil {
			waitCtx, cancel := context.WithTimeout(ctx, backgroundReadyTimeout)
			waitErr := waitReadyChannel(waitCtx, proc.Done(), readyCh)
			cancel()
			if waitErr != nil {
				return procs, errors.New("background step " + step.Exec + " did not become ready: " + waitErr.Error())
			}
		}
	}
	return procs, nil
}

func resolveChildProgram(head, zeBin, leBin string) string {
	switch head {
	case dutBinName:
		return zeBin
	case "le":
		if leBin != "" {
			return leBin
		}
		return head
	default:
		return head
	}
}

func stopServerProcesses(procs []*runner.ServerProcess) {
	for _, proc := range slices.Backward(procs) {
		if proc != nil {
			_ = proc.Close()
		}
	}
}

func runDaemonLifecycle(
	ctx context.Context,
	spec CaseSpec,
	zeBin string,
	dirs caseDirSet,
	daemonStep *runner.RunCommand,
	port int,
	daemonEnv, probeEnv []string,
	expectedSubsystem string,
	holdTime, stopBound time.Duration,
) CaseEvidence {
	evidence := CaseEvidence{
		PluginName:  spec.Plugin.Name,
		ProcessMode: spec.ProcessMode,
		CrashDir:    dirs.crashes,
	}

	expanded := runner.ExpandPorts(daemonStep.Exec, port)
	args, splitErr := runner.SplitCommand(expanded)
	if splitErr != nil {
		evidence.DaemonExitedBeforeReady = true
		evidence.StartupCheckClass = FailureStartupRefusal
		evidence.StartupCheckDetail = "invalid daemon exec line: " + splitErr.Error()
		return evidence
	}

	readyText := daemonStep.Ready
	if readyText == "" {
		readyText = defaultDaemonReadyText
	}
	readyCh := make(chan struct{})
	var readyOnce sync.Once
	markReady := func() {
		readyOnce.Do(func() { close(readyCh) })
	}

	stdoutBuf := newLockedBufferWithCallback(readyText, markReady)
	stderrBuf := newLockedBufferWithCallback(readyText, markReady)

	cmd := exec.CommandContext(ctx, zeBin, args[1:]...) //nolint:gosec // zeBin is the smoke run's built ze binary
	cmd.Dir = dirs.work
	cmd.Env = daemonEnv
	cmd.WaitDelay = childWaitDelay
	cmd.Stdout = stdoutBuf
	cmd.Stderr = stderrBuf

	daemonProc, startErr := runner.StartServerProcess(cmd)
	if startErr != nil {
		evidence.DaemonExitedBeforeReady = true
		evidence.StartupCheckClass = FailureStartupRefusal
		evidence.StartupCheckDetail = "start ze daemon: " + startErr.Error()
		return evidence
	}
	defer daemonProc.Close() //nolint:errcheck // guaranteed group teardown on all exit paths

	readyFile := filepath.Join(dirs.work, daemonReadyFileName)
	startStatus := waitForDaemonReady(ctx, daemonProc.Done(), readyCh, readyFile)
	switch startStatus {
	case daemonReadyExited:
		_ = daemonProc.Wait()
		evidence.DaemonExitedBeforeReady = true
		_, evidence.DaemonExitCode = classifyProcessState(cmd.ProcessState)
		evidence.Stdout = stdoutBuf.String()
		evidence.Stderr = stderrBuf.String()
		return evidence
	case daemonReadyTimedOut:
		_ = daemonProc.Close()
		evidence.StartupCheckClass = FailureAbsentPlugin
		evidence.StartupCheckDetail = "ze daemon did not become ready before timeout"
		evidence.Stdout = stdoutBuf.String()
		evidence.Stderr = stderrBuf.String()
		return evidence
	case daemonReadyOK:
	case daemonReadyUnspecified:
		panic("BUG: testsmoke: waitForDaemonReady returned unspecified state")
	}

	pollCtx, cancelPoll := context.WithTimeout(ctx, runningSetPollTimeout)
	startedOK, startClass, startDetail, exitedDuringPoll := pollRunningSet(
		pollCtx,
		daemonProc.Done(),
		zeBin,
		dirs.work,
		probeEnv,
		expectedSubsystem,
		spec.ProcessMode,
	)
	cancelPoll()

	evidence.StartedVerified = startedOK
	evidence.StartupCheckClass = startClass
	evidence.StartupCheckDetail = startDetail
	if exitedDuringPoll {
		evidence.DaemonExitedBeforeReady = true
	}

	if startedOK {
		holdExpired, exitedDuringHold := waitHoldWindow(ctx, daemonProc.Done(), holdTime)
		if exitedDuringHold {
			evidence.PostHoldCheckClass = FailureMidHoldExit
			evidence.PostHoldCheckDetail = "daemon exited during hold window"
		} else if holdExpired {
			postClass, postDetail := verifyRunningSetOnce(ctx, zeBin, dirs.work, probeEnv, expectedSubsystem, spec.ProcessMode)
			if postClass != FailureNone {
				evidence.PostHoldCheckClass = FailureMidHoldExit
				evidence.PostHoldCheckDetail = postDetail
			}
		}
	}

	if processAlreadyDone(daemonProc.Done()) {
		_ = daemonProc.Wait()
		_, evidence.DaemonExitCode = classifyProcessState(cmd.ProcessState)
	} else {
		_ = daemonProc.Stop(syscall.SIGTERM, stopBound, 0)
		evidence.StopTimedOut, evidence.DaemonExitCode = classifyProcessState(cmd.ProcessState)
	}

	evidence.Stdout = stdoutBuf.String()
	evidence.Stderr = stderrBuf.String()
	return evidence
}

type daemonReadyState uint8

const (
	daemonReadyUnspecified daemonReadyState = iota
	daemonReadyOK
	daemonReadyExited
	daemonReadyTimedOut
)

func waitForDaemonReady(ctx context.Context, done, readyCh <-chan struct{}, readyFile string) daemonReadyState {
	ticker := time.NewTicker(readyFilePollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return daemonReadyExited
		case <-readyCh:
			return daemonReadyOK
		case <-ctx.Done():
			return daemonReadyTimedOut
		case <-ticker.C:
			if _, err := os.Stat(readyFile); err == nil {
				return daemonReadyOK
			}
		}
	}
}

func waitReadyChannel(ctx context.Context, done, readyCh <-chan struct{}) error {
	select {
	case <-readyCh:
		return nil
	case <-done:
		return errors.New("process exited before ready")
	case <-ctx.Done():
		return ctx.Err()
	}
}

func pollRunningSet(
	ctx context.Context,
	daemonDone <-chan struct{},
	zeBin, workDir string,
	probeEnv []string,
	subsystemName, expectedProcessMode string,
) (ok bool, lastClass FailureClass, lastDetail string, exited bool) {
	return pollRunningSetWith(ctx, daemonDone, func(pollCtx context.Context) (FailureClass, string) {
		return verifyRunningSetOnce(pollCtx, zeBin, workDir, probeEnv, subsystemName, expectedProcessMode)
	})
}

func pollRunningSetWith(
	ctx context.Context,
	daemonDone <-chan struct{},
	verify func(context.Context) (FailureClass, string),
) (ok bool, lastClass FailureClass, lastDetail string, exited bool) {
	ticker := time.NewTicker(runningSetPollInterval)
	defer ticker.Stop()

	for {
		if processAlreadyDone(daemonDone) {
			return false, lastClass, lastDetail, true
		}

		class, detail := verify(ctx)
		if class == FailureNone {
			return true, FailureNone, "", false
		}
		// Preserve an earlier diagnostic when the final poll failed only
		// because the poll context timed out.
		if ctx.Err() != nil {
			if lastDetail != "" {
				if processAlreadyDone(daemonDone) {
					return false, lastClass, lastDetail, true
				}
				return false, lastClass, lastDetail, false
			}
		}
		lastClass = class
		lastDetail = detail

		select {
		case <-daemonDone:
			return false, lastClass, lastDetail, true
		case <-ctx.Done():
			return false, lastClass, lastDetail, false
		case <-ticker.C:
		}
	}
}

func verifyRunningSetOnce(
	ctx context.Context,
	zeBin, workDir string,
	probeEnv []string,
	subsystemName, expectedProcessMode string,
) (FailureClass, string) {
	payload, err := querySubsystemList(ctx, zeBin, workDir, probeEnv)
	if err != nil {
		return FailureAbsentPlugin, "query show system subsystem list failed: " + err.Error()
	}
	return JudgeRunningSet(payload.Subsystems, subsystemName, expectedProcessMode, IsLivePID)
}

func querySubsystemList(ctx context.Context, zeBin, workDir string, probeEnv []string) (SubsystemListPayload, error) {
	queryCtx, cancel := context.WithTimeoutCause(ctx, cliQueryTimeout,
		errors.New("no answer within "+cliQueryTimeout.String()))
	defer cancel()

	cmd := exec.CommandContext(queryCtx, zeBin, "cli", "-c", subsystemListCommand) //nolint:gosec // fixed ze cli query against local smoke daemon
	cmd.Dir = workDir
	cmd.Env = probeEnv
	cmd.WaitDelay = childWaitDelay

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	owner, startErr := runner.StartServerProcess(cmd)
	if startErr != nil {
		return SubsystemListPayload{}, subsystemQueryFailure(context.Cause(queryCtx), startErr, "", "")
	}
	defer owner.Close() //nolint:errcheck // Wait captures command error; Close ensures cleanup

	if waitErr := owner.Wait(); waitErr != nil {
		return SubsystemListPayload{}, subsystemQueryFailure(context.Cause(queryCtx), waitErr, stderr.String(), stdout.String())
	}

	var payload SubsystemListPayload
	if unmarshalErr := json.Unmarshal(stdout.Bytes(), &payload); unmarshalErr != nil {
		return SubsystemListPayload{}, errors.New("decode subsystem list JSON: " + unmarshalErr.Error())
	}
	return payload, nil
}

// subsystemQueryFailure states why the subsystem query answered nothing. stopped
// is the cause its context ended with, or nil when the command ended by itself
// with failure. The cause comes first: what a stopped command had printed by
// then is a partial answer, never the reason there is no whole one.
func subsystemQueryFailure(stopped, failure error, stderr, stdout string) error {
	var detail textbuf.Buffer
	if stopped != nil {
		detail.Str("the query was stopped before it answered: ").Err(stopped)
	} else {
		detail.Err(failure)
	}
	if printed := strings.TrimSpace(stderr); printed != "" {
		detail.Str("; stderr: ").Str(printed)
	}
	if printed := strings.TrimSpace(stdout); printed != "" {
		detail.Str("; stdout: ").Str(printed)
	}
	return errors.New(detail.String())
}

func waitHoldWindow(ctx context.Context, daemonDone <-chan struct{}, hold time.Duration) (expired, exited bool) {
	timer := time.NewTimer(hold)
	defer timer.Stop()
	select {
	case <-daemonDone:
		return false, true
	case <-ctx.Done():
		return false, false
	case <-timer.C:
		return true, false
	}
}

func processAlreadyDone(done <-chan struct{}) bool {
	select {
	case <-done:
		return true
	default:
		return false
	}
}

func classifyProcessState(state *os.ProcessState) (timedOut bool, exitCode int) {
	if state == nil {
		return false, 1
	}
	if ws, ok := state.Sys().(syscall.WaitStatus); ok {
		if ws.Signaled() {
			sig := ws.Signal()
			if sig == syscall.SIGKILL {
				return true, 128 + int(sig)
			}
			return false, 128 + int(sig)
		}
	}
	return false, state.ExitCode()
}

// lockedBuffer is a concurrency-safe, size-bounded io.Writer used to capture
// child stdout/stderr while optionally signaling when a ready marker appears.
//
// Safe for concurrent use.
type lockedBuffer struct {
	mu        sync.Mutex
	buf       strings.Builder
	truncated bool
	needle    string
	onMatch   func()
	matched   bool
}

func newLockedBuffer(needle string, readyCh chan struct{}) *lockedBuffer {
	var once sync.Once
	var cb func()
	if readyCh != nil {
		cb = func() {
			once.Do(func() { close(readyCh) })
		}
	}
	return newLockedBufferWithCallback(needle, cb)
}

func newLockedBufferWithCallback(needle string, onMatch func()) *lockedBuffer {
	return &lockedBuffer{
		needle:  needle,
		onMatch: onMatch,
	}
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	n := len(p)
	if !b.truncated {
		remaining := maxCapturedOutputBytes - b.buf.Len()
		if len(p) <= remaining {
			_, _ = b.buf.Write(p) //nolint:errcheck // strings.Builder.Write never fails
		} else {
			if remaining > 0 {
				_, _ = b.buf.Write(p[:remaining]) //nolint:errcheck // strings.Builder.Write never fails
			}
			_, _ = b.buf.WriteString("\n[smoke: output truncated]\n") //nolint:errcheck // strings.Builder.WriteString never fails
			b.truncated = true
		}
	}
	fire := false
	if !b.matched {
		if b.needle != "" {
			if strings.Contains(b.buf.String(), b.needle) {
				b.matched = true
				fire = b.onMatch != nil
			}
		}
	}
	cb := b.onMatch
	b.mu.Unlock()

	if fire {
		cb()
	}
	return n, nil
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
