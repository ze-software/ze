// Design: docs/functional-tests.md -- combined smoke case config assembly and execution (D-5, AC-14)
// Related: config_inject.go -- structural Ze config statement parser
// Related: runner.go -- daemon process lifecycle, port leases, and running-set queries
package testsmoke

import (
	"context"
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

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/test/runner"
	"github.com/ze-software/ze/internal/test/tmpfs"
)

const (
	combinedCaseName   = "combined"
	combinedConfigFile = "running.conf"

	combinedSectionSystem = "system"
	combinedSectionAuth   = "authentication"
	combinedSectionEnv    = "environment"
	combinedSectionSSH    = "ssh"
	combinedSectionBus    = "bus"

	// combinedAdminPasswordHash is the published bcrypt cost-4 hash of "testpass"
	// used across Ze functional test fixtures so `ze cli -c` can authenticate.
	combinedAdminPasswordHash = "$2a$04$UlwuiuH82Unfsq.XEMPGJeDkXwbm3KW.nvVaVXOd/JeFK8VjMjrQO" //nolint:gosec // G101: synthetic fixture bcrypt hash for testpass, not a secret

	combinedDefaultBudget = 120 * time.Second
)

// CombinedAssembly holds the merged combined-case plan built from a set of
// selected plugins, separating included fixtures from visibly skipped ones.
type CombinedAssembly struct {
	Plugins            []PluginEntry
	ExpectedSubsystems []string
	MergedConfig       string
	Skipped            []CombinedSkip
	HoldTime           time.Duration
	CaseBudget         time.Duration

	parts []combinedFixturePart
}

type combinedFixturePart struct {
	entry             PluginEntry
	expectedSubsystem string
	rec               *runner.Record
	configName        string
	configContent     string
	bgSteps           []runner.RunCommand
}

type combinedConfigInput struct {
	pluginName string
	content    string
}

type combinedSectionBucket struct {
	name  string
	items []string
}

// AssembleCombined reads each selected plugin's `testdata/smoke.ci` fixture
// and merges every combinable `running.conf` into one daemon config. It skips
// fixtures marked `# smoke-opt-out:`, `# smoke-no-combine:`, or
// `option=needs-linux` on non-Linux hosts and records a visible skip note.
func AssembleCombined(entries []PluginEntry, hostOS string) (CombinedAssembly, error) {
	if hostOS == "" {
		hostOS = runtime.GOOS
	}

	assembly := CombinedAssembly{
		HoldTime:   DefaultHoldTime,
		CaseBudget: combinedDefaultBudget,
	}

	configInputs := make([]combinedConfigInput, 0, len(entries))
	for _, entry := range entries {
		fixturePath := FixturePath(entry)
		rawFixture, err := os.ReadFile(fixturePath) //nolint:gosec // fixturePath comes from registry discovery
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				assembly.Skipped = append(assembly.Skipped, CombinedSkip{
					Plugin: entry.Name,
					Reason: "missing smoke fixture: " + fixturePath,
				})
				continue
			}
			return CombinedAssembly{}, opererr.Wrap(err,
				"cannot read smoke fixture "+fixturePath+" while assembling combined case",
				"combined smoke assembly refuses unreadable fixtures rather than dropping them silently",
				"fix permissions on "+fixturePath+" and retry ./le test smoke all",
			)
		}

		dirs, dirIssues := ParseFixtureDirectives(string(rawFixture))
		if len(dirIssues) > 0 {
			assembly.Skipped = append(assembly.Skipped, CombinedSkip{
				Plugin: entry.Name,
				Reason: "invalid smoke directive: " + strings.Join(dirIssues, "; "),
			})
			continue
		}
		if dirs.OptOut {
			assembly.Skipped = append(assembly.Skipped, CombinedSkip{
				Plugin: entry.Name,
				Reason: "smoke-opt-out: " + dirs.OptOutReason,
			})
			continue
		}
		if dirs.NoCombine {
			assembly.Skipped = append(assembly.Skipped, CombinedSkip{
				Plugin: entry.Name,
				Reason: "smoke-no-combine: " + dirs.NoCombineReason,
			})
			continue
		}

		rec, parseErr := runner.ParseCIFile(fixturePath)
		if parseErr != nil {
			assembly.Skipped = append(assembly.Skipped, CombinedSkip{
				Plugin: entry.Name,
				Reason: "cannot parse smoke fixture: " + parseErr.Error(),
			})
			continue
		}
		if rec.NeedsLinux {
			if hostOS != linuxOS {
				assembly.Skipped = append(assembly.Skipped, CombinedSkip{
					Plugin: entry.Name,
					Reason: skipReasonNeedsLinux,
				})
				continue
			}
		}
		if rec.SkipReason != "" {
			assembly.Skipped = append(assembly.Skipped, CombinedSkip{
				Plugin: entry.Name,
				Reason: rec.SkipReason,
			})
			continue
		}

		daemonStep, bgSteps, stepErr := classifyFixtureSteps(rec.RunCommands)
		if stepErr != nil {
			assembly.Skipped = append(assembly.Skipped, CombinedSkip{
				Plugin: entry.Name,
				Reason: stepErr.Error(),
			})
			continue
		}

		cfgName, cfgContent, hasCfg := extractFixtureDaemonConfig(rec, &daemonStep)
		if !hasCfg {
			assembly.Skipped = append(assembly.Skipped, CombinedSkip{
				Plugin: entry.Name,
				Reason: "fixture carries no embedded daemon config file",
			})
			continue
		}

		expectedSub, epErr := ExtractEndpointName(cfgContent, entry.Name)
		if epErr != nil {
			assembly.Skipped = append(assembly.Skipped, CombinedSkip{
				Plugin: entry.Name,
				Reason: "cannot parse fixture config: " + epErr.Error(),
			})
			continue
		}

		if dirs.HasHold {
			if dirs.Hold > assembly.HoldTime {
				assembly.HoldTime = dirs.Hold
			}
		}

		assembly.Plugins = append(assembly.Plugins, entry)
		assembly.ExpectedSubsystems = append(assembly.ExpectedSubsystems, expectedSub)
		assembly.parts = append(assembly.parts, combinedFixturePart{
			entry:             entry,
			expectedSubsystem: expectedSub,
			rec:               rec,
			configName:        cfgName,
			configContent:     cfgContent,
			bgSteps:           bgSteps,
		})
		configInputs = append(configInputs, combinedConfigInput{
			pluginName: entry.Name,
			content:    cfgContent,
		})
	}

	if len(configInputs) > 0 {
		merged, mergeErr := mergeCombinedConfigs(configInputs)
		if mergeErr != nil {
			return CombinedAssembly{}, mergeErr
		}
		assembly.MergedConfig = merged
	}

	return assembly, nil
}

func extractFixtureDaemonConfig(rec *runner.Record, daemonStep *runner.RunCommand) (name, content string, ok bool) {
	args, err := runner.SplitCommand(daemonStep.Exec)
	if err == nil {
		if len(args) >= 2 {
			if cfgIdx := runner.DaemonConfigArg(args[1:]); cfgIdx >= 0 {
				cfgName := args[1+cfgIdx]
				if file, exists := rec.TmpfsFiles[cfgName]; exists {
					return cfgName, string(file.Content), true
				}
			}
		}
	}
	if file, exists := rec.TmpfsFiles[combinedConfigFile]; exists {
		return combinedConfigFile, string(file.Content), true
	}
	return "", "", false
}

// mergeCombinedConfigs merges multiple fixtures' running.conf files into one
// Ze config with one shared `system { authentication ... }` and
// `environment { ssh ... }` management header. It merges duplicate top-level
// container blocks (`system`, `environment`, `bus`, and plugin config roots)
// so no endpoint repeats.
func mergeCombinedConfigs(inputs []combinedConfigInput) (string, error) {
	buckets := make([]*combinedSectionBucket, 0, 8)
	bucketIndex := make(map[string]int, 8)
	var extraStmts []string
	seenEndpoints := make(map[string]bool)

	ensureBucket := func(name string) *combinedSectionBucket {
		if idx, exists := bucketIndex[name]; exists {
			return buckets[idx]
		}
		b := &combinedSectionBucket{name: name}
		bucketIndex[name] = len(buckets)
		buckets = append(buckets, b)
		return b
	}

	// Pre-register canonical shared header buckets first so `system` and
	// `environment` always open the merged config in deterministic order.
	sysBucket := ensureBucket(combinedSectionSystem)
	sysBucket.items = append(sysBucket.items, sharedAuthBlock())

	envBucket := ensureBucket(combinedSectionEnv)
	envBucket.items = append(envBucket.items, sharedSSHBlock())

	for _, input := range inputs {
		stmts, err := parseConfigStatements(input.content)
		if err != nil {
			return "", opererr.Wrap(err,
				"cannot parse running.conf for combined plugin "+input.pluginName,
				"combined smoke config merging requires balanced Ze configuration blocks",
				"fix the syntax in "+input.pluginName+"'s testdata/smoke.ci",
			)
		}

		for i := range stmts {
			stmt := &stmts[i]
			if !isTopLevelContainer(stmt) {
				if raw := sliceConfigStmt(input.content, stmt); raw != "" {
					extraStmts = append(extraStmts, raw)
				}
				continue
			}

			section := stmt.words[0].val
			switch section {
			case combinedSectionSystem:
				for j := range stmt.children {
					child := &stmt.children[j]
					if isNamedBlock(child, combinedSectionAuth) {
						continue
					}
					if raw := sliceConfigStmt(input.content, child); raw != "" {
						sysBucket.items = append(sysBucket.items, raw)
					}
				}
			case combinedSectionEnv:
				for j := range stmt.children {
					child := &stmt.children[j]
					if isNamedBlock(child, combinedSectionSSH) {
						continue
					}
					if raw := sliceConfigStmt(input.content, child); raw != "" {
						envBucket.items = append(envBucket.items, raw)
					}
				}
			case combinedSectionBus:
				busBucket := ensureBucket(combinedSectionBus)
				for j := range stmt.children {
					child := &stmt.children[j]
					if isNamedBlock(child, cfgKeywordEndpoint) {
						if len(child.words) >= 2 {
							epName := child.words[1].val
							if seenEndpoints[epName] {
								continue
							}
							seenEndpoints[epName] = true
						}
					}
					if raw := sliceConfigStmt(input.content, child); raw != "" {
						busBucket.items = append(busBucket.items, raw)
					}
				}
			default:
				bucket := ensureBucket(section)
				for j := range stmt.children {
					child := &stmt.children[j]
					if raw := sliceConfigStmt(input.content, child); raw != "" {
						bucket.items = append(bucket.items, raw)
					}
				}
			}
		}
	}

	var tb textbuf.Buffer
	for _, b := range buckets {
		tb.Str(b.name).Str(" {\n")
		for _, item := range b.items {
			writeIndentedBlock(&tb, item, "\t")
		}
		tb.Str("}\n")
	}
	for _, raw := range extraStmts {
		tb.Str(raw).Byte('\n')
	}
	return tb.String(), nil
}

func sharedAuthBlock() string {
	var tb textbuf.Buffer
	tb.Str("authentication {\n").
		Str("\tuser admin {\n").
		Str("\t\tpassword \"").Str(combinedAdminPasswordHash).Str("\"\n").
		Str("\t}\n").
		Str("}")
	return tb.String()
}

func sharedSSHBlock() string {
	return "ssh {\n\tenabled true\n\tserver main {\n\t\tip 127.0.0.1;\n\t\tport $PORT;\n\t}\n}"
}

func isTopLevelContainer(stmt *cfgStmt) bool {
	if !stmt.hasBlock {
		return false
	}
	return len(stmt.words) == 1
}

func isNamedBlock(stmt *cfgStmt, keyword string) bool {
	if !stmt.hasBlock {
		return false
	}
	if len(stmt.words) == 0 {
		return false
	}
	return stmt.words[0].val == keyword
}

func sliceConfigStmt(conf string, stmt *cfgStmt) string {
	if len(stmt.words) == 0 {
		return ""
	}
	start := stmt.words[0].start
	if stmt.hasBlock {
		if stmt.closeBrace+1 > len(conf) {
			return ""
		}
		return strings.TrimSpace(conf[start : stmt.closeBrace+1])
	}
	end := stmt.words[len(stmt.words)-1].end
	for end < len(conf) {
		switch conf[end] {
		case ' ', '\t':
			end++
			continue
		case ';':
			end++
		}
		break
	}
	return strings.TrimSpace(conf[start:end])
}

func writeIndentedBlock(tb *textbuf.Buffer, block, indent string) {
	trimmed := strings.TrimSpace(block)
	if trimmed == "" {
		return
	}
	for rawLine := range strings.SplitSeq(trimmed, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		if strings.TrimSpace(line) == "" {
			tb.Byte('\n')
			continue
		}
		tb.Str(indent).Str(line).Byte('\n')
	}
}

// JudgeCombinedRunningSet verifies that every expected combined plugin appears
// in rows with stage "Running", running == true, process-mode == "internal",
// and pid == 0.
func JudgeCombinedRunningSet(rows []SubsystemRow, expectedSubsystems []string) (FailureClass, string) {
	for _, sub := range expectedSubsystems {
		class, detail := JudgeRunningSet(rows, sub, ProcessModeInternal, IsLivePID)
		if class != FailureNone {
			return class, detail
		}
	}
	return FailureNone, ""
}

// RunCombinedCase assembles and executes the single combined daemon smoke case
// for all combinable plugins in entries, verifying every combined plugin
// reaches Running in `show system subsystem list | json`, holds, and stops
// cleanly with zero crashes.
func RunCombinedCase(ctx context.Context, entries []PluginEntry, opts CaseOptions) (CaseResult, []CombinedSkip) {
	start := time.Now()
	result := CaseResult{
		Plugin:      combinedCaseName,
		ProcessMode: ProcessModeInternal,
	}

	assembly, err := AssembleCombined(entries, opts.HostOS)
	if err != nil {
		result.Status = CaseFailed
		result.Duration = time.Since(start)
		result.Verdict = CaseVerdict{
			Plugin:      combinedCaseName,
			ProcessMode: ProcessModeInternal,
			Class:       FailureStartupRefusal,
			Detail:      err.Error(),
		}
		return result, nil
	}

	if len(assembly.Plugins) == 0 {
		result.Status = CaseSkipped
		result.SkipReason = "no combinable fixtures"
		result.Duration = time.Since(start)
		return result, assembly.Skipped
	}

	if opts.ZeBin == "" {
		result.Status = CaseFailed
		result.Duration = time.Since(start)
		result.Verdict = CaseVerdict{
			Plugin:      combinedCaseName,
			ProcessMode: ProcessModeInternal,
			Class:       FailureStartupRefusal,
			Detail:      "smoke combined runner requires CaseOptions.ZeBin",
		}
		return result, assembly.Skipped
	}

	caseBudget := opts.CaseBudget
	if caseBudget == 0 {
		caseBudget = assembly.CaseBudget
	}
	stopBound := opts.StopBound
	if stopBound == 0 {
		stopBound = DefaultStopBound
	}
	holdTime := opts.HoldTime
	if holdTime == 0 {
		holdTime = assembly.HoldTime
	}
	if err := ValidateHoldTime(holdTime, caseBudget, stopBound); err != nil {
		result.Status = CaseFailed
		result.Duration = time.Since(start)
		result.Verdict = CaseVerdict{
			Plugin:      combinedCaseName,
			ProcessMode: ProcessModeInternal,
			Class:       FailureStartupRefusal,
			Detail:      err.Error(),
		}
		return result, assembly.Skipped
	}

	return executeCombinedLive(ctx, assembly, opts, caseBudget, stopBound, holdTime, start), assembly.Skipped
}

func executeCombinedLive(
	ctx context.Context,
	assembly CombinedAssembly,
	opts CaseOptions,
	caseBudget, stopBound, holdTime time.Duration,
	start time.Time,
) CaseResult {
	result := CaseResult{
		Plugin:      combinedCaseName,
		ProcessMode: ProcessModeInternal,
	}

	mainLease, leaseErr := runner.LeaseTestPorts(0)
	if leaseErr != nil {
		result.Status = CaseFailed
		result.Duration = time.Since(start)
		result.Verdict = CaseVerdict{
			Plugin:      combinedCaseName,
			ProcessMode: ProcessModeInternal,
			Class:       FailureStartupRefusal,
			Detail:      "lease port for combined smoke case: " + leaseErr.Error(),
		}
		return result
	}

	leases := []*runner.PortReservation{mainLease}
	defer func() { releasePortLeases(leases) }()

	caseDirs, dirsErr := createCaseDirs(opts)
	if dirsErr != nil {
		result.Status = CaseFailed
		result.Duration = time.Since(start)
		result.Verdict = CaseVerdict{
			Plugin:      combinedCaseName,
			ProcessMode: ProcessModeInternal,
			Class:       FailureStartupRefusal,
			Detail:      "prepare combined smoke directories: " + dirsErr.Error(),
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

	// Expand each fixture's non-header config and extra files with a dedicated
	// port lease when the fixture references $PORT. Dedicated leases prevent
	// port collisions across combined fixtures and keep the shared SSH port on
	// mainLease.
	expandedInputs := make([]combinedConfigInput, 0, len(assembly.parts))
	v := tmpfs.New()
	var combinedEnv []string
	combinedEnv = append(combinedEnv,
		"ze.ssh.username=admin",
		"ze.ssh.password=testpass",
		"ze.ssh.port=$PORT",
	)
	type bgWithPort struct {
		step runner.RunCommand
		port int
	}
	var allBG []bgWithPort

	for _, part := range assembly.parts {
		partPort := mainLease.Start
		if fixtureUsesExtraPorts(part) {
			extraLease, extraErr := runner.LeaseTestPorts(part.rec.Port)
			if extraErr != nil {
				result.Status = CaseFailed
				result.Duration = time.Since(start)
				result.Verdict = CaseVerdict{
					Plugin:      combinedCaseName,
					ProcessMode: ProcessModeInternal,
					Class:       FailureStartupRefusal,
					Detail:      "lease ports for combined plugin " + part.entry.Name + ": " + extraErr.Error(),
				}
				return result
			}
			leases = append(leases, extraLease)
			partPort = extraLease.Start
		}

		expandedInputs = append(expandedInputs, combinedConfigInput{
			pluginName: part.entry.Name,
			content:    runner.ExpandPorts(part.configContent, partPort),
		})

		for path, file := range part.rec.TmpfsFiles {
			if path == part.configName {
				continue
			}
			v.AddFileMode(path, []byte(runner.ExpandPorts(string(file.Content), partPort)), file.Mode)
		}

		for _, kv := range part.rec.EnvVars {
			key, _, _ := strings.Cut(kv, "=")
			if isSharedSSHEnvKey(key) {
				continue
			}
			combinedEnv = append(combinedEnv, runner.ExpandPorts(kv, partPort))
		}

		for i := range part.bgSteps {
			bg := &part.bgSteps[i]
			allBG = append(allBG, bgWithPort{step: *bg, port: partPort})
		}
	}

	mergedTemplate, mergeErr := mergeCombinedConfigs(expandedInputs)
	if mergeErr != nil {
		result.Status = CaseFailed
		result.Duration = time.Since(start)
		result.Verdict = CaseVerdict{
			Plugin:      combinedCaseName,
			ProcessMode: ProcessModeInternal,
			Class:       FailureStartupRefusal,
			Detail:      mergeErr.Error(),
		}
		return result
	}
	v.AddFileMode(combinedConfigFile, []byte(runner.ExpandPorts(mergedTemplate, mainLease.Start)), 0o600)
	if writeErr := v.WriteTo(caseDirs.work); writeErr != nil {
		result.Status = CaseFailed
		result.Duration = time.Since(start)
		result.Verdict = CaseVerdict{
			Plugin:      combinedCaseName,
			ProcessMode: ProcessModeInternal,
			Class:       FailureStartupRefusal,
			Detail:      "write combined smoke fixture files: " + writeErr.Error(),
		}
		return result
	}

	baseEnv := buildCaseEnv(caseDirs, opts, combinedEnv, mainLease.Start)
	daemonEnv := append(slices.Clone(baseEnv),
		"ZE_CRASH_DIR="+caseDirs.crashes,
		"ZE_READY_FILE="+filepath.Join(caseDirs.work, daemonReadyFileName),
	)
	probeEnv := append(slices.Clone(baseEnv), "ZE_CRASH_DIR="+caseDirs.cliCrashes)

	caseCtx, cancelCase := context.WithTimeout(ctx, caseBudget)
	defer cancelCase()

	bgProcs := make([]*runner.ServerProcess, 0, len(allBG))
	defer func() { stopServerProcesses(bgProcs) }()
	for i := range allBG {
		item := &allBG[i]
		started, bgErr := startBackgroundHelpers(caseCtx, []runner.RunCommand{item.step}, item.port, caseDirs.work, probeEnv, opts.ZeBin, caseDirs.leBin)
		bgProcs = append(bgProcs, started...)
		if bgErr != nil {
			result.Status = CaseFailed
			result.Duration = time.Since(start)
			result.Verdict = CaseVerdict{
				Plugin:      combinedCaseName,
				ProcessMode: ProcessModeInternal,
				Class:       FailureStartupRefusal,
				Detail:      "start combined background helper: " + bgErr.Error(),
			}
			return result
		}
	}

	evidence := runCombinedDaemonLifecycle(
		caseCtx,
		opts.ZeBin,
		caseDirs,
		daemonEnv,
		probeEnv,
		assembly.ExpectedSubsystems,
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

func runCombinedDaemonLifecycle(
	ctx context.Context,
	zeBin string,
	dirs caseDirSet,
	daemonEnv, probeEnv []string,
	expectedSubsystems []string,
	holdTime, stopBound time.Duration,
) CaseEvidence {
	evidence := CaseEvidence{
		PluginName:  combinedCaseName,
		ProcessMode: ProcessModeInternal,
		CrashDir:    dirs.crashes,
	}

	readyCh := make(chan struct{})
	var readyOnce sync.Once
	markReady := func() {
		readyOnce.Do(func() { close(readyCh) })
	}

	stdoutBuf := newLockedBufferWithCallback(defaultDaemonReadyText, markReady)
	stderrBuf := newLockedBufferWithCallback(defaultDaemonReadyText, markReady)

	cmd := exec.CommandContext(ctx, zeBin, "start", combinedConfigFile) //nolint:gosec // zeBin is the smoke run's built ze binary
	cmd.Dir = dirs.work
	cmd.Env = daemonEnv
	cmd.WaitDelay = childWaitDelay
	cmd.Stdout = stdoutBuf
	cmd.Stderr = stderrBuf

	daemonProc, startErr := runner.StartServerProcess(cmd)
	if startErr != nil {
		evidence.DaemonExitedBeforeReady = true
		evidence.StartupCheckClass = FailureStartupRefusal
		evidence.StartupCheckDetail = "start combined ze daemon: " + startErr.Error()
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
		evidence.StartupCheckDetail = "combined ze daemon did not become ready before timeout"
		evidence.Stdout = stdoutBuf.String()
		evidence.Stderr = stderrBuf.String()
		return evidence
	case daemonReadyOK:
	case daemonReadyUnspecified:
		panic("BUG: testsmoke: waitForDaemonReady returned unspecified state")
	}

	pollCtx, cancelPoll := context.WithTimeout(ctx, runningSetPollTimeout)
	startedOK, startClass, startDetail, exitedDuringPoll := pollCombinedRunningSet(
		pollCtx,
		daemonProc.Done(),
		zeBin,
		dirs.work,
		probeEnv,
		expectedSubsystems,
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
			evidence.PostHoldCheckDetail = "combined daemon exited during hold window"
		} else if holdExpired {
			postClass, postDetail := verifyCombinedRunningSetOnce(ctx, zeBin, dirs.work, probeEnv, expectedSubsystems)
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

func pollCombinedRunningSet(
	ctx context.Context,
	daemonDone <-chan struct{},
	zeBin, workDir string,
	probeEnv []string,
	expectedSubsystems []string,
) (ok bool, lastClass FailureClass, lastDetail string, exited bool) {
	return pollRunningSetWith(ctx, daemonDone, func(pollCtx context.Context) (FailureClass, string) {
		return verifyCombinedRunningSetOnce(pollCtx, zeBin, workDir, probeEnv, expectedSubsystems)
	})
}

func verifyCombinedRunningSetOnce(
	ctx context.Context,
	zeBin, workDir string,
	probeEnv []string,
	expectedSubsystems []string,
) (FailureClass, string) {
	payload, err := querySubsystemList(ctx, zeBin, workDir, probeEnv)
	if err != nil {
		return FailureAbsentPlugin, "query show system subsystem list failed: " + err.Error()
	}
	return JudgeCombinedRunningSet(payload.Subsystems, expectedSubsystems)
}

func releasePortLeases(leases []*runner.PortReservation) {
	for _, lease := range slices.Backward(leases) {
		if lease != nil {
			lease.Release()
		}
	}
}

func fixtureUsesExtraPorts(part combinedFixturePart) bool {
	if len(part.bgSteps) > 0 {
		return true
	}
	if part.rec.Port > 0 {
		return true
	}
	for path, file := range part.rec.TmpfsFiles {
		if path == part.configName {
			continue
		}
		if strings.Contains(string(file.Content), "$PORT") {
			return true
		}
	}
	if containsExtraPortPlaceholder(part.configContent) {
		return true
	}
	return slices.ContainsFunc(part.rec.EnvVars, containsExtraPortPlaceholder)
}

func containsExtraPortPlaceholder(text string) bool {
	if strings.Contains(text, "$PORT2") {
		return true
	}
	if strings.Contains(text, "$PORT3") {
		return true
	}
	return strings.Contains(text, "$PORT+")
}

func isSharedSSHEnvKey(key string) bool {
	norm := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(key), "_", "."))
	switch norm {
	case "ze.ssh.username", "ze.ssh.password", "ze.ssh.port":
		return true
	default:
		return false
	}
}
