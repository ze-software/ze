// Design: docs/architecture/testing/ci-format.md -- test execution and process orchestration
// Overview: runner.go -- Runner struct, Build, Run lifecycle
// Related: runner_exec_util.go -- syncWriter, daemon arg helpers, terminateGracefully
// Related: runner_validate.go -- post-execution result validation
// Related: runner_output.go -- output capture and saving

package runner

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/test/sessionpath"
	"github.com/ze-software/ze/internal/test/syslog"
	"github.com/ze-software/ze/internal/test/tmpfs"
)

// startBackgroundLifetime stops a background process once its declared
// timeout= has passed, and does nothing when it declares none.
//
// The timer is bound to the test context, so a test that ends first cancels it
// rather than leaving a goroutine waiting on a process the teardown already
// reaped. Kill rather than a signal: the point is a peer that STOPS ANSWERING,
// which is what a liveness check exists to detect, and a graceful stop would
// let the daemon say goodbye on the wire and prove nothing.
func startBackgroundLifetime(ctx context.Context, cmd *RunCommand, proc *ownedProcess) {
	if cmd.Timeout == "" {
		return
	}
	lifetime, err := time.ParseDuration(cmd.Timeout)
	if err != nil || lifetime <= 0 {
		return
	}
	proc.lifetimeDone = make(chan struct{})
	go func() {
		defer close(proc.lifetimeDone)
		timer := time.NewTimer(lifetime)
		defer timer.Stop()
		select {
		case <-ctx.Done():
		case <-proc.done:
		case <-timer.C:
			proc.kill()
		}
	}()
}

// tmpfsForRecord rebuilds the record's tmpfs with $PORT expanded, which is why
// the orchestrated path cannot simply reuse the parsed one: the port is not
// known until the record is scheduled.
//
// It is a function rather than three lines inside runTest because the mode is
// what the rebuild used to lose. AddFile derives a mode from the path's
// EXTENSION, so a shim a test puts on PATH under a bare name (`wg`, `ip`) came
// out 0644 however its block was written, and nothing could observe that until
// the loop was reachable on its own.
func tmpfsForRecord(rec *Record) *tmpfs.Tmpfs {
	v := tmpfs.New()
	for path, file := range rec.TmpfsFiles {
		s := ExpandPorts(string(file.Content), rec.Port)
		// AddFileMode, not AddFile: the record already carries the mode the
		// block declared, and deriving one here would discard it.
		v.AddFileMode(path, []byte(s), file.Mode)
	}
	return v
}

// stepKindExpect is the trace.StepResult kind for an assertion step.
// failTypeExitCodeMismatch is the Record.FailureType of a command whose exit
// status differs from its exit=, and failTypeExitUnreadable of one whose wait
// ended with an error that carries no exit status.
const (
	stepKindExpect           = "expect"
	failTypeExitCodeMismatch = "exit_code_mismatch"
	failTypeExitUnreadable   = "exit_code_unreadable"
)

// runTest executes a single test.
func (r *Runner) runTest(ctx context.Context, rec *Record, opts *RunOptions) (passed bool) {
	// A .ci file that failed to parse at discovery (see EncodingTests.Discover)
	// has no runnable commands. Report the parse error as a hard failure without
	// attempting execution, so one bad file fails the suite loudly rather than
	// aborting discovery of every other test.
	//
	// Checked BEFORE SkipReason on purpose: a malformed file's skip marker was
	// parsed from the same broken file, so it is not trustworthy evidence that
	// the file need not run. See the fuller argument at the real entry point,
	// parallel.go's per-test goroutine, which short-circuits before this function
	// is ever reached. This ordering governs only direct callers.
	if rec.ParseFailed {
		rec.SetState(StateFail)
		return false
	}

	// option=skip-os matched the current GOOS at parse time: report SKIP
	// without touching any subprocess or port. The feature under test is
	// stubbed on this platform (see rules/os-specific-tests.md); running
	// it would produce a meaningless failure.
	if rec.SkipReason != "" {
		rec.SetState(StateSkip)
		return true
	}

	rec.Begin(StateStarting)

	// Lease this test's port span NOW, and hold the lease until the test is
	// done. Every consumer of rec.Port below this line reads the leased value:
	// the tmpfs port placeholder expansion, the ze-peer --port argument, the
	// ze_test_bgp_port child env, the option=env expansion, the exec strings in
	// runOrchestrated, and the http= URLs in runner_validate.go.
	//
	// The port a test binds used to be decided at DISCOVERY time from a counter
	// shared by every suite, minutes before the test ran, and nothing rechecked
	// it. That is what made "bind: address already in use" a suite-wide flake:
	// see LeaseTestPorts.
	portLease, err := LeaseTestPorts(rec.Port)
	if err != nil {
		rec.SetState(StateFail)
		rec.Error = fmt.Errorf("lease ports for test: %w", err)
		return false
	}
	defer portLease.Release()
	rec.Port = portLease.Start

	// Every test runs its children in a directory of its own, whether or not it
	// declares tmpfs files. A child given no directory inherits the runner's,
	// which is the repository root `./le` runs from, and a ze daemon started
	// there writes its database store, daemon.log, its rendered config, its host keys
	// and its rollback/ and crash/ trees into the checkout. 1503 of 1789 .ci
	// files declare no tmpfs block, so that was the common case rather than the
	// rare one. See plan/journal/test-artifacts-land-in-the-repository-root.md.
	//
	// TmpfsTempDir keeps its narrower meaning and is still set only when the
	// record declares files. Consumers read it as that question: whether to arm
	// the daemon readiness file, where a sendfile lives, which directory a
	// file= check is rooted at. A directory that is always present would answer
	// a different question and change all three.
	workDir, err := os.MkdirTemp(sessionpath.DefaultScratchRoot(), workDirPrefix+"*")
	if err != nil {
		rec.Error = fmt.Errorf("create test work directory: %w", err)
		return false
	}
	defer func() { _ = os.RemoveAll(workDir) }()
	rec.WorkDir = workDir

	// Set up Tmpfs files in that same directory when the record declares any
	// (needed by both paths).
	if len(rec.TmpfsFiles) > 0 || len(rec.EngineSteps) > 0 {
		v := tmpfsForRecord(rec)
		if len(rec.EngineSteps) > 0 {
			// Contract with the .ci-declared external executor plugin:
			// run "le mock engine-steps ./engine-steps.json" (engine_steps.go).
			stepsJSON, stepsErr := marshalEngineSteps(r.engineStepsForRun(rec.EngineSteps))
			if stepsErr != nil {
				rec.Error = fmt.Errorf("marshal engine steps: %w", stepsErr)
				return false
			}
			v.AddFile(EngineStepsFileName, stepsJSON)
		}
		if err := v.WriteTo(workDir); err != nil {
			rec.Error = fmt.Errorf("write Tmpfs files: %w", err)
			return false
		}
		rec.TmpfsTempDir = workDir
	}

	// Make every address this fixture binds usable before anything starts: the
	// ones ze-peer takes from --bind, and the ones ze takes from the config the
	// .ci embeds (connection > local > ip).
	//
	// This FAILS the test. It used to log a warning and carry on, so a host
	// missing the address paid for it later as a bind failure or a whole-test
	// timeout, with nothing on the way naming the cause or the fix.
	//
	// It sits ABOVE the branch rather than inside runOrchestrated, where it
	// used to live, so the peer path below is covered by the same call. That
	// path has no fixture binding a second address today, which is why the gap
	// was invisible: it is one `.ci` with no `cmd=` line and a second local
	// address away from being the 180-second deadline the exabgp-compat suite
	// paid (plan/journal/failing-gate-prints-no-cause.md).
	if bindsOnHost(rec, netnsModeActive()) {
		if err := ensureBindAddresses(rec); err != nil {
			rec.Error = err
			rec.FailureType = FailTypeLoopbackMissing
			return false
		}
	}

	// Use new orchestration if RunCommands present
	if len(rec.RunCommands) > 0 {
		return r.runOrchestrated(ctx, rec, opts)
	}

	// Determine timeout: explicit .ci override > baseline-derived > global default.
	// Baseline-derived = min(global, max(5s, 5x avg)) — catches hangs faster.
	timeout := r.timings.SuggestedTimeout(r.display.label, rec.Name, opts.Timeout)
	if timeoutStr, ok := rec.Extra["timeout"]; ok {
		if d, err := time.ParseDuration(timeoutStr); err == nil {
			timeout = d
		}
	}
	// testBudget is the AUTHORED budget, before parallel headroom. The plugin
	// stall watchdog derives its window from it and applies the same headroom
	// itself, so handing it the already-scaled value would square it (the same
	// split runOrchestrated makes for the await fence).
	testBudget := timeout
	timeout = r.withParallelHeadroom(timeout)

	// Create test context with timeout
	testCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Write expects to temp file
	expectFile, err := r.writeExpectFile(rec)
	if err != nil {
		rec.Error = fmt.Errorf("write expect file: %w", err)
		return false
	}
	defer func() { _ = os.Remove(expectFile) }()

	// Build peer args (le test peer ...)
	peerArgs := []string{leTestWord, leTestPeerWord, "--port", strconv.Itoa(rec.Port)}
	if asn, ok := rec.Extra["asn"]; ok {
		peerArgs = append(peerArgs, "--asn", asn)
	}
	if rec.Extra["bind"] == "ipv6" {
		peerArgs = append(peerArgs, "--ipv6")
	}
	peerArgs = append(peerArgs, expectFile)

	// Start peer (server)
	peerEnv := childEnv(
		textbuf.StrInt("ze_test_bgp_port=", int64(rec.Port)),
	)
	peerCmd := exec.CommandContext(testCtx, r.lePath, peerArgs...) //nolint:gosec // test runner, paths from temp dir
	peerCmd.Env = peerEnv
	// Every child runs in this test's own directory. See Record.WorkDir.
	peerCmd.Dir = rec.WorkDir

	// Use syncWriter to wait for "listening on" before starting client
	peerStdout := newSyncWriter()
	peerStderr := &lockedBuilder{}
	peerCmd.Stdout = peerStdout
	peerCmd.Stderr = peerStderr

	peerProc, err := startWithETXTBSYRetry(testCtx, r.lePath, peerArgs, peerCmd, r.observeProcessExit, forkThreadSpawner)
	if err != nil {
		rec.Error = fmt.Errorf("start peer: %w", err)
		return false
	}
	defer peerProc.finish(rec, &passed)

	if err := awaitPeerListening(testCtx, peerProc, peerStdout, peerStderr); err != nil {
		rec.Error = err
		rec.FailureType = FailTypePeerNeverBound
		return false
	}

	rec.SetState(StateRunning)

	// Start test-syslog server if syslog patterns are expected or rejected.
	// Both expect=syslog and reject=syslog need the capture server: a reject is
	// only meaningful when ze's logs are actually routed to and recorded by it.
	var syslogSrv *syslog.Server
	if len(rec.ExpectSyslog) > 0 || len(rec.RejectSyslog) > 0 {
		syslogSrv = syslog.New(0)
		if err := syslogSrv.Start(testCtx); err != nil {
			peerProc.cleanup()
			rec.Error = fmt.Errorf("start syslog server: %w", err)
			return false
		}
		rec.SyslogPort = syslogSrv.Port()
		defer func() { _ = syslogSrv.Close() }()
	}

	// Start ze (client)
	configPath, _ := rec.Conf["config"].(string)

	// If config is in Tmpfs, use the Tmpfs temp directory path
	if rec.TmpfsTempDir != "" && configPath != "" {
		configBase := filepath.Base(configPath)
		if _, ok := rec.TmpfsFiles[configBase]; ok {
			configPath = filepath.Join(rec.TmpfsTempDir, configBase)
		}
	}
	// parseOption builds the config path by joining the .ci file's directory,
	// and discovery walks a relative tree, so the result carries whatever
	// spelling the walk used. The child runs in this test's own directory now
	// rather than in the repository root, so anchor the path before handing it
	// over.
	if configPath != "" && !filepath.IsAbs(configPath) {
		configPath = filepath.Join(r.baseDir, configPath)
	}
	// A source checked into test/ is input, never a live store location.
	if configPath != "" && filepath.Dir(configPath) != rec.WorkDir {
		content, err := os.ReadFile(configPath) //nolint:gosec // test config input
		if err != nil {
			rec.Error = fmt.Errorf("read config fixture: %w", err)
			return false
		}
		configPath = filepath.Join(rec.WorkDir, filepath.Base(configPath))
		if err := os.WriteFile(configPath, content, 0o600); err != nil {
			rec.Error = fmt.Errorf("copy config fixture: %w", err)
			return false
		}
	}

	// Put the bare-name shim dir on PATH so child processes (like "ze bgp
	// persist") resolve THIS run's ze, not a stale or wrong-architecture one
	// left in bin/ (see Runner.setupBinShims).
	clientEnv := childEnv(
		textbuf.StrInt("ze_test_bgp_port=", int64(rec.Port)),
		// NOTE: ze_bgp_tcp_bind removed - listeners now derived from peer LocalAddress
		r.childPathEnv(),
		// SLOG_LEVEL=DEBUG was set here until 2026-09-04 and nothing has ever
		// read it: slogutil resolves a level from `ze.log*` alone
		// (internal/core/slogutil), and a grep for the name finds no consumer
		// anywhere in the tree. It read as though these children logged at
		// debug, and a session investigating a failure believed that and drew a
		// conclusion from an absence of log lines that were never going to be
		// emitted. The knob that works is `option=env:var=ze.log:value=debug`
		// in the .ci, or `ze.log.<subsystem>` for one component; note the iface
		// component's subsystem is `interface`, so `ze.log.iface` is not it.
		// Plugin startup stall watchdog. Derived from this test's own budget, not
		// a constant: see pluginStageStall (plugin_stage_stall.go).
		r.pluginStageStallEnv(testBudget),
	)
	// The config root, the store a ze DUT creates when its work directory holds
	// none (memory unless the .ci asks for the disk, option=storage), then the
	// .ci's own option=env entries, so an explicit option=env still decides
	// (record_dut_store.go, dutEnv).
	clientEnv = rec.dutEnv(clientEnv, rec.WorkDir, rec.WorkDir)

	// Add syslog destination if syslog server is running.
	// These use the ze.log.backend / ze.log.destination convention from
	// internal/core/slogutil/slogutil.go. Older code used ze.log.bgp.*
	// which is not registered and was silently ignored.
	if syslogSrv != nil {
		clientEnv = append(clientEnv,
			"ze.log.backend=syslog",
			textbuf.StrInt("ze.log.destination=127.0.0.1:", int64(syslogSrv.Port())),
			"ze.log.source-address=auto",
		)
	}

	// Config-file daemon launch: keyword-first grammar places the config path
	// behind the `start` verb (spec-fixit-config-file-positional-grammar).
	// configPath here is always a real file (option=file:), never the stdin
	// sentinel, so it is safe to route through `ze start <config>`.
	clientArgs := []string{configPath}
	if configPath != "" {
		clientArgs = []string{zeVerbStart, configPath}
	}
	clientCmd := exec.CommandContext(testCtx, r.zePath, clientArgs...) //nolint:gosec // test runner, paths from temp dir
	clientCmd.Env = clientEnv
	clientCmd.Dir = rec.WorkDir

	clientStdout := &strings.Builder{}
	clientStderr := &strings.Builder{}
	clientCmd.Stdout = clientStdout
	clientCmd.Stderr = clientStderr

	clientProc, err := startWithETXTBSYRetry(testCtx, r.zePath, clientArgs, clientCmd, r.observeProcessExit, forkThreadSpawner)
	if err != nil {
		rec.Error = fmt.Errorf("start client: %w", err)
		return false
	}
	defer clientProc.finish(rec, &passed)

	// Wait for peer to finish.
	// exec.CommandContext auto-kills on context cancellation (Go 1.20+).
	err = peerProc.Wait()

	// Gracefully stop client - SIGTERM first, force kill after timeout
	terminateGracefully(clientProc)

	rec.PeerOutput = peerStdout.String() + peerStderr.String()
	setClientOutput(rec, clientStdout.String(), clientStderr.String())
	rec.Duration = time.Since(rec.StartTime)

	// Parse received messages from peer output
	rec.ReceivedRaw = extractReceivedMessages(rec.PeerOutput)

	// Save outputs if requested
	if opts.SaveDir != "" {
		out := &testOutput{
			peerStdout:   peerStdout.String(),
			peerStderr:   peerStderr.String(),
			clientStdout: clientStdout.String(),
			clientStderr: clientStderr.String(),
		}
		if saveErr := r.saveTestOutput(rec, out, opts.SaveDir); saveErr != nil {
			logger().Warn("save test output failed", "nick", rec.Nick, "error", saveErr)
		}
	}

	// Observer sentinel takes precedence over every other outcome: if an
	// observer plugin called ze_api.runtime_fail(), the sentinel in stderr is
	// the authoritative failure reason regardless of whether ze itself
	// timed out, exited cleanly, or reported peer mismatches. Without this
	// check, a slow daemon shutdown after runtime_fail would be reported as a
	// generic "timeout" and lose the actual cause.
	if sentinelErr := checkObserverSentinel(clientStderr.String()); sentinelErr != nil {
		rec.Error = sentinelErr
		rec.FailureType = FailTypeLoggingMismatch
		return false
	}
	if sentinelErr := observerSentinelInSyslog(syslogSrv); sentinelErr != nil {
		rec.Error = sentinelErr
		rec.FailureType = FailTypeLoggingMismatch
		return false
	}

	// Check if we timed out
	if testCtx.Err() != nil {
		failPastDeadline(rec)
		return false
	}

	// Check for success
	if err == nil && strings.Contains(rec.PeerOutput, "successful") {
		rec.recordStep("peer-exchange", true, "")
		// Validate JSON expectations if raw check passed
		if jsonErr := r.validateJSON(rec); jsonErr != nil {
			rec.Error = jsonErr
			rec.FailureType = FailTypeJSONMismatch
			rec.recordStep("json-match", false, jsonErr.Error())
			return false
		}
		rec.recordStep("json-match", true, "")

		// Validate logging expectations
		if logErr := r.validateLogging(rec, clientStderr.String(), syslogSrv); logErr != nil {
			rec.Error = logErr
			rec.FailureType = FailTypeLoggingMismatch
			rec.recordStep("logging", false, logErr.Error())
			return false
		}
		if len(rec.ExpectSyslog) > 0 || len(rec.RejectSyslog) > 0 || rec.rejectsRunStderr() {
			rec.recordStep("logging", true, "")
		}
		if fileErr := r.validateFileChecks(rec); fileErr != nil {
			rec.Error = fileErr
			rec.FailureType = fileCheckFailed
			rec.recordStep("file-check", false, fileErr.Error())
			return false
		}
		if len(rec.FileChecks) > 0 {
			rec.recordStep("file-check", true, "")
		}

		return true
	}

	// Determine failure type
	switch {
	case strings.Contains(rec.PeerOutput, FailTypeMismatch):
		rec.FailureType = FailTypeMismatch
		rec.LastExpectedIdx, rec.LastReceivedIdx = extractMismatchIndices(rec.PeerOutput)
	case strings.Contains(rec.PeerOutput, "connection refused"):
		rec.FailureType = FailTypeConnectionRefuse
	default:
		rec.FailureType = stateUnknown
	}

	// Reclassify "unknown" as "near_timeout" when the test consumed most of
	// its budget. This distinguishes CPU-starvation near-misses from genuine
	// unknown failures so failure groups are actionable under load.
	if isNearTimeout(float64(rec.Duration)/float64(timeout), rec.FailureType) {
		rec.FailureType = FailTypeNearTimeout
	}

	if err != nil {
		rec.Error = err
	}
	rec.recordStep("peer-exchange", false, rec.FailureType)
	return false
}

// runOrchestrated executes a test using the new stdin/cmd orchestration format.
func (r *Runner) runOrchestrated(ctx context.Context, rec *Record, opts *RunOptions) (passed bool) {
	// Sort RunCommands by seq.
	//
	// Pointers INTO rec.RunCommands rather than a copy of it: each command
	// records the span of the run's output it produced (RunCommand.stdoutFrom
	// and friends), and checkOutputAssertions reads those marks back off the
	// record afterwards. A sorted copy would carry the marks and be discarded.
	// rec.RunCommands itself stays in FILE order, which is the order the
	// assertions were attached in.
	cmds := make([]*RunCommand, len(rec.RunCommands))
	for i := range rec.RunCommands {
		cmds[i] = &rec.RunCommands[i]
		cmds[i].stdoutFrom, cmds[i].stderrFrom = spanOpen, spanOpen
		cmds[i].stdoutTo, cmds[i].stderrTo = spanOpen, spanOpen
	}
	sort.Slice(cmds, func(i, j int) bool {
		return cmds[i].Seq < cmds[j].Seq
	})

	// Determine timeout, most specific wins: per-command timeout= on a foreground
	// cmd, then the record-level `option=timeout:value=`, then baseline-derived,
	// then the global default.
	//
	// The record-level option used to be read only on the non-orchestrated path
	// (see the sibling block in Run, which returns to this function before
	// reaching it). Any test declaring `option=timeout:` alongside a `cmd=`
	// directive therefore had its declaration silently ignored and ran on the
	// global default instead -- a stated timeout that did nothing.
	// testBudget is the AUTHORED budget, before parallel headroom. The
	// await=stderr fence derives its own default from it and then applies the
	// same headroom itself, so passing the already-scaled value would square it.
	testBudget := resolveOrchestratedTimeout(
		r.timings.SuggestedTimeout(r.display.label, rec.Name, opts.Timeout),
		rec.Extra["timeout"],
		cmds,
	)
	timeout := r.withParallelHeadroom(testBudget)

	testCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	clock := newExecClock(time.Now())
	defer clock.stamp(rec)

	// Per-process output tracking for ze-peer instances.
	// Each ze-peer gets its own syncWriter/stderr so WaitFor works independently.
	var peerOutputs []peerOutput
	// Every non-peer client process (the ze daemon plus each cmd=background
	// helper, mock server, or observer) shares these two accumulators, and
	// os/exec runs one copy goroutine per stream per process.
	// They MUST be concurrency-safe: a plain strings.Builder loses whole lines
	// when two processes write at once, which silently turns an
	// expect=stderr:pattern= into a spurious failure under load.
	var clientStdout, clientStderr lockedBuilder
	var allPeerStdout, allPeerStderr string

	// Every subsequently registered child owner finishes before this defer.
	// The normal path finalizes before assertions; early errors finalize here
	// after writer shutdown. Saving belongs to this lifetime boundary so every
	// return saves the complete streams exactly once without changing its verdict.
	outputFinalized := false
	defer func() {
		if !outputFinalized {
			allPeerStdout, allPeerStderr = collectPeerStreams(peerOutputs)
			rec.PeerOutput = allPeerStdout + allPeerStderr
			finalizeClientOutput(rec, clientStdout.String(), clientStderr.String())
			rec.ReceivedRaw = extractReceivedMessages(rec.PeerOutput)
			rec.Duration = time.Since(rec.StartTime)
		}
		if opts.SaveDir != "" {
			out := &testOutput{
				peerStdout:   allPeerStdout,
				peerStderr:   allPeerStderr,
				clientStdout: rec.ClientStdout,
				clientStderr: rec.ClientStderr,
			}
			if saveErr := r.saveTestOutput(rec, out, opts.SaveDir); saveErr != nil {
				logger().Warn("save test output failed", "nick", rec.Nick, "error", saveErr)
			}
		}
	}()

	rec.SetState(StateRunning)

	// Fix B: opt-in per-test network-namespace isolation. When ZE_TEST_NETNS is
	// set (Linux only) this locks the goroutine's OS thread into a fresh netns
	// before spawning any child. ze, ze-peer, and compiled fixture helpers
	// fork-inherit it (A-5), so they share one throwaway namespace, reach each
	// other over 127.0.0.1, and
	// the nftables firewall the daemon programs stays in that netns -- the host
	// firewall is untouched. The whole orchestration below (syslog socket, HTTP
	// checks) runs on this locked thread so it too reaches the daemon inside the
	// netns. All of it is gated on netnsMode, so the default path is unchanged.
	netnsMode := netnsModeActive()
	var netnsHostInode uint64
	var netnsUID, netnsGID int
	var netnsHasUID bool
	// netnsDropped is whether this test's processes, ze and every helper, run
	// as ZE_TEST_UID (netnsTestDropped): in netns mode, unless the test declared
	// daemon=root (NetnsRootDaemon), whose processes keep the root runner's
	// credential and whose work directory stays the runner's, exactly as in the
	// guest root namespace. Every chown for the dropped user and each child's
	// credential (netnsChildDropped) read this one answer.
	netnsDropped := false
	// Outside netns mode every child forks from plugin.StartChild's spawner
	// thread, which lives as long as the runner, so its death signal fires only
	// when the runner dies.
	childThread := forkThreadSpawner
	if netnsMode {
		netnsUID, netnsGID, netnsHasUID = netnsChildIDs()
		if !netnsHasUID {
			// ze must run as a normal user in the netns: its readiness file is
			// written after dropPrivileges, so a root ze never writes it and the
			// handshake times out (A-4). Fail loudly on a misconfigured netns run
			// rather than silently run ze as root.
			rec.Error = errNetnsNeedsUID
			rec.FailureType = stateUnknown
			return false
		}
		restore, hostInode, nsErr := enterTestNetns(testNetnsName(rec.Nick, rec.Port))
		if nsErr != nil {
			// AC-4: fail loudly rather than fall through and program the host
			// firewall. A kernel-networking suite that cannot get its own namespace is a
			// setup error (missing CAP_SYS_ADMIN / not under sudo), not a pass.
			rec.Error = nsErr
			rec.FailureType = stateUnknown
			return false
		}
		defer restore()
		// The children must inherit this thread's namespace, and the spawner
		// thread sits in the host one, so they fork on this locked thread. The
		// restore above is deferred before every child's finish, so the thread
		// stays locked until each child is finished and outlives all of them.
		childThread = forkThreadLocked
		netnsHostInode = hostInode
		// Provision any interfaces the test declared (option=netns-link) inside the
		// fresh namespace, on this locked thread, before spawning ze. A policy
		// next-hop route needs a connected interface to resolve its gateway; without
		// this the daemon's RouteAdd fails "network is unreachable" and the test
		// asserts against a daemon that never reached its target state.
		if nlErr := provisionNetnsLinks(rec.NetnsLinks); nlErr != nil {
			rec.Error = nlErr
			rec.FailureType = stateUnknown
			return false
		}
		if loErr := provisionNetnsLoopback(namespaceLoopbackAddresses(rec)); loErr != nil {
			rec.Error = loErr
			rec.FailureType = FailTypeLoopbackMissing
			return false
		}
		// A test that reads flows from conntrack (option=netns-conntrack) needs
		// the fresh namespace to track them, which it does not by default. Set
		// on this locked thread, so the sysctl and the ruleset land in the test's
		// own namespace, before anything that could open a flow starts.
		if rec.NetnsConntrack {
			if ctErr := provisionNetnsConntrack(); ctErr != nil {
				rec.Error = ctErr
				rec.FailureType = stateUnknown
				return false
			}
		}
		netnsDropped = netnsTestDropped(netnsMode, rec.NetnsRootDaemon)
		// The test's processes are dropped to a normal user; make it own the
		// directory they run in so ze can chdir in, read config, and write
		// daemon.ready, and a helper can write beside it (see chownTree). The
		// work directory rather than the tmpfs one: every child runs there now,
		// and a test that declares no tmpfs files still has a daemon that must
		// write into it.
		if netnsDropped && rec.WorkDir != "" {
			if chErr := chownTree(rec.WorkDir, netnsUID, netnsGID); chErr != nil {
				rec.Error = fmt.Errorf("prepare work dir for netns child: %w", chErr)
				rec.FailureType = stateUnknown
				return false
			}
		}
	}

	// Start test-syslog server if syslog patterns are expected or rejected.
	// Mirrors the setup in the non-orchestrated path: bound ze process env
	// gets ze.log.backend=syslog and ze.log.destination=<host:port>.
	var syslogSrv *syslog.Server
	if len(rec.ExpectSyslog) > 0 || len(rec.RejectSyslog) > 0 {
		syslogSrv = syslog.New(0)
		if err := syslogSrv.Start(testCtx); err != nil {
			rec.Error = fmt.Errorf("start syslog server: %w", err)
			return false
		}
		rec.SyslogPort = syslogSrv.Port()
		defer func() { _ = syslogSrv.Close() }()
	}

	// Active process selection is separate from the deferred lifetime owners.
	var bgProcs []*ownedProcess
	// foregroundDaemon is the last cmd=foreground ze daemon or le test peer
	// (stepArmDaemon). A foreground peer is in peerProcs like a background
	// one, and fgProc selection still counts it, because its exit is the
	// file-level status expect=exit:code= asserts (ci-format.md, "exit= vs
	// expect=exit:code=").
	var foregroundDaemon *ownedProcess

	// Name -> active background process, populated when a cmd=background line
	// carries name=NAME. A later cmd=stop directive looks the process up here to
	// terminate it mid-test. A stopped process is removed from both bgProcs and
	// this map after it is reaped, so fgProc selection skips it. Its deferred
	// lifetime cleanup remains registered (see the modeStop case below).
	namedBg := make(map[string]*ownedProcess)
	// Name -> the watcher of that process's output for the await= text of its
	// cmd=stop, written with namedBg. nil when that stop declares no text.
	stopAwaits := make(map[string]*syncWriter)

	// await=stderr fence: when set, the daemon's relayed stderr is teed through
	// this syncWriter so the runner can block until it carries the needle before
	// teardown (see await_stderr.go). nil (the common case) leaves stderr
	// handling byte-for-byte unchanged.
	var awaitStderrSW *syncWriter
	if len(rec.AwaitStderr) != 0 {
		awaitStderrSW = newSyncWriterPattern(rec.AwaitStderr...)
	}

	// Exit error of the last awaited quick-exit ze command (see awaitQuickZe),
	// fed into the expect=exit check when there is no daemon fgProc to wait on.
	var lastQuickZeErr error
	quickZeRan := false
	// lastHelperErr is the exit of a foreground helper that is the last cmd=
	// line: expect=exit:code= asserts it independently of that command's exit=.
	var lastHelperErr error
	lastHelperRan := false

	// Track temp files for cleanup after loop (avoid defer in loop)
	var tmpFilesToClean []string
	defer func() {
		for _, name := range tmpFilesToClean {
			os.RemoveAll(name) //nolint:errcheck,gosec // best-effort temp path cleanup
		}
	}()

	// Check if any command starts the peer (which provides BGP-level synchronization).
	hasPeer := false
	for _, cmd := range cmds {
		if isPeerExec(cmd.Exec) {
			hasPeer = true
			break
		}
	}

	// Execute commands in order
	for cmdIdx, cmd := range cmds {
		// A cmd=stop step terminates a named background process mid-test. It runs
		// no binary, so intercept it before the exec/arg parsing below (an empty
		// Exec would otherwise trip errEmptyExecCommand). An unknown name fails
		// the test (AC-2); the process is reaped before step N+1 runs (AC-1).
		if cmd.Mode == modeStop {
			// await= holds the signal until the process has printed its text. A
			// name no process carries is not waited for: the stop refuses it.
			if target, named := namedBg[cmd.Name]; named && cmd.Await != "" {
				if !awaitBeforeStop(testCtx, rec, cmd, target, stopAwaits[cmd.Name]) {
					return false
				}
			}
			stopped, newBgProcs, stopErr := stopNamedBackground(cmd, bgProcs, namedBg)
			if stopErr != nil {
				rec.Error = stopErr
				rec.FailureType = "stop_target_not_found"
				return false
			}
			bgProcs = newBgProcs
			// A named stop intentionally ends this peer. Exclude that intentional
			// signal exit from the final peer verdict, keeping its captured output.
			for i := range peerOutputs {
				if peerOutputs[i].proc == stopped {
					peerOutputs[i].proc = nil
				}
			}
			continue
		}

		execStr := ExpandPorts(cmd.Exec, rec.Port)

		// Parse command and args. SplitCommand keeps a quoted span whole, so
		// `ze cli -c "show config validation bad.conf | json"` reaches ze as three
		// arguments and -c carries the whole pipeline.
		cmdParts, splitErr := SplitCommand(execStr)
		if splitErr != nil {
			rec.Error = fmt.Errorf("cmd seq=%d: %w", cmd.Seq, splitErr)
			return false
		}

		// The arm of the switch below that runs this step. An exit= the arm
		// would drop is refused, never ignored: the parser refuses it first,
		// and this catches a record built without the parser.
		if exitErr := checkExitAssertable(cmd); exitErr != nil {
			rec.Error = exitErr
			rec.FailureType = failParseError
			return false
		}
		arm := classifyStepArm(cmd.Mode, cmdParts)

		// Resolve binary path. An `le` head runs the runner's own le. A step
		// that starts the peer takes the role name binNamePeer (stepRole): the
		// peer's stdin route and port read it.
		binName := stepRole(cmdParts)
		var binPath string
		// lookErr is the miss of a bare name on the step's own PATH; it is
		// handed to Cmd.Err so Start fails with it.
		var lookErr error
		switch binName {
		case binNameLE, binNamePeer:
			binPath = r.lePath
		case binNameZe:
			binPath = r.zePath
		default:
			binPath, lookErr = r.childLookPath(binName)
		}

		args := cmdParts[1:]

		// Handle stdin block content
		var stdinContent []byte
		if cmd.Stdin != "" {
			var ok bool
			stdinContent, ok = rec.StdinBlocks[cmd.Stdin]
			if !ok {
				rec.Error = fmt.Errorf("stdin block %q not found", cmd.Stdin)
				return false
			}
			stdinContent = []byte(ExpandPorts(string(stdinContent), rec.Port))
		}

		// Where the block goes is decided once, before argv is touched, and the
		// two arms below carry that decision out. Nothing else reads argv for a
		// `-`: an author who writes one gets the pipe unless the `-` is the ze
		// daemon's own config argument. See routeStdinBlock.
		stdinDest, daemonCfgIdx := stdinRouteUnspecified, -1
		if stdinContent != nil {
			stdinDest, daemonCfgIdx = routeStdinBlock(binName, args)
		}
		// Wrapped launches keep real stdin but must not discover the developer's
		// store. Their stdin block receives the same stable directory assignment.
		configDir := rec.WorkDir
		wrappedDaemon := false
		if binName == binNameLE && leHarnessArea(args) && stdinContent != nil {
			for i := 0; i+1 < len(args); i++ {
				if args[i] != "--" || filepath.Base(args[i+1]) != binNameZe {
					continue
				}
				if DaemonConfigArg(args[i+2:]) >= 0 {
					wrappedDaemon = true
				}
				break
			}
		}
		if stdinDest == stdinRouteDaemonConfig || wrappedDaemon {
			configDir = filepath.Dir(filepath.Join(rec.WorkDir, zeConfigFileName(rec, cmd.Stdin)))
			if err := os.MkdirAll(configDir, 0o700); err != nil {
				rec.Error = fmt.Errorf("create daemon config directory: %w", err)
				return false
			}
			if netnsDropped {
				if err := os.Chown(configDir, netnsUID, netnsGID); err != nil {
					rec.Error = fmt.Errorf("chown daemon config directory: %w", err)
					return false
				}
			}
			// A plugin runs in its daemon's config directory (reactor.go sets
			// WorkDir to ConfigDir), and the engine-steps executor opens
			// ./engine-steps.json from there. The runner wrote that file to
			// WorkDir, so a daemon whose config lives in daemon-N/ needs the
			// same file beside its config. A restart reuses the directory, so
			// an existing link is not an error.
			if configDir != rec.WorkDir && len(rec.EngineSteps) > 0 {
				err := os.Link(filepath.Join(rec.WorkDir, EngineStepsFileName), filepath.Join(configDir, EngineStepsFileName))
				if err != nil && !errors.Is(err, fs.ErrExist) {
					rec.Error = fmt.Errorf("link engine steps into daemon config directory: %w", err)
					return false
				}
			}
		}

		// ze-peer takes its expect script as a path argument, so a line that
		// wrote no `-` gets the block as a temporary file.
		if stdinDest == stdinRoutePeerFile {
			tmpFile, err := os.CreateTemp("", "ze-peer-expect-*.msg")
			if err != nil {
				rec.Error = fmt.Errorf("create temp file for peer: %w", err)
				return false
			}
			logger().Debug("writing peer expect file", "path", tmpFile.Name(), "size", len(stdinContent), "content", string(stdinContent))
			tmpFilesToClean = append(tmpFilesToClean, tmpFile.Name())
			if _, err := tmpFile.Write(stdinContent); err != nil {
				tmpFile.Close() //nolint:errcheck,gosec // best-effort close on write error
				rec.Error = fmt.Errorf("write peer expect file: %w", err)
				return false
			}
			if err := tmpFile.Close(); err != nil {
				rec.Error = fmt.Errorf("close peer expect file: %w", err)
				return false
			}
			// CreateTemp makes the file 0600 for the root runner, and a dropped
			// peer opens it as the test user.
			if netnsChildDropped(netnsDropped, binName, args) {
				if err := os.Chown(tmpFile.Name(), netnsUID, netnsGID); err != nil {
					rec.Error = fmt.Errorf("chown peer expect file for netns child: %w", err)
					return false
				}
			}
			// The block itself stays in stdinContent: the peer's linger setting
			// is read from it below. Only stdinDest decides what is piped.
			args = append(args, tmpFile.Name())
		}

		// A ze daemon needs its config as a FILE, so the `-` that IS the config
		// argument becomes `start <file>`: keyword-first grammar places the path
		// behind the `start` verb (spec-fixit-config-file-positional-grammar).
		if stdinDest == stdinRouteDaemonConfig {
			// The first block keeps its source in WorkDir for bare-name
			// rewrite fixtures. Further blocks have distinct store directories.
			configName := zeConfigFileName(rec, cmd.Stdin)
			tmpFile, err := os.Create(filepath.Join(rec.WorkDir, configName)) //nolint:gosec // test runner, path from the per-test work directory
			if err != nil {
				rec.Error = fmt.Errorf("create temp config file: %w", err)
				return false
			}
			if _, err := tmpFile.Write(stdinContent); err != nil {
				tmpFile.Close() //nolint:errcheck,gosec // best-effort close on write error
				rec.Error = fmt.Errorf("write config file: %w", err)
				return false
			}
			if err := tmpFile.Close(); err != nil {
				rec.Error = fmt.Errorf("close config file: %w", err)
				return false
			}
			// Fix B: a credential-dropped ze reads this config, but it is
			// created root-owned, so relying on world-read (umask 022) is
			// fragile under a hardened umask (027/077 -> 0640/0600 -> EACCES).
			// Own the file to the target uid so the read never depends on umask.
			if netnsDropped {
				if chErr := os.Chown(tmpFile.Name(), netnsUID, netnsGID); chErr != nil {
					rec.Error = fmt.Errorf("chown config file for netns child: %w", chErr)
					return false
				}
			}
			// The daemon opens the file; stdinDest says nothing is piped.
			args = slices.Concat(args[:daemonCfgIdx], []string{zeVerbStart, tmpFile.Name()}, args[daemonCfgIdx+1:])
		}

		stdinPiped := stdinDest == stdinRoutePipe
		logger().Debug("executing command", "mode", cmd.Mode, "binary", binPath, "args", args, "stdin-piped", stdinPiped)

		// What RAN, in the report every reader already reads. A rewrite above
		// changed argv, and until this step existed nothing said so
		// (runner_exec_trace.go).
		execStep := rec.recordExecStep(binPath, args, cmd.Stdin, stdinPiped)

		// Create command
		proc := exec.CommandContext(testCtx, binPath, args...) //nolint:gosec // test runner
		if lookErr != nil {
			proc.Err = lookErr
		}

		// Set up environment
		// Put the bare-name shim dir on PATH so child processes resolve THIS
		// run's ze for "ze plugin ..." commands, not a stale or
		// wrong-architecture one left in bin/ (see Runner.setupBinShims).
		proc.Env = childEnv(
			r.childPathEnv(),
			// Repo root for shell-script tests that must run repo-anchored
			// tools (e.g. `ze appliance build` resolves third_party/gokrazy/modcache from
			// CWD). Deriving the root from the ze binary's location is wrong
			// here: the runner builds ze into a temp dir, not <repo>/bin.
			zeRepoRootEnv(r.baseDir),
			// Plugin startup stall watchdog. Derived from this test's own budget,
			// not a constant: see pluginStageStall (plugin_stage_stall.go).
			r.pluginStageStallEnv(testBudget),
			r.testBudgetEnv(testBudget),
			// Contention factor for a deadline the child enforces itself (an
			// in-binary readiness wait). See parallelFactorEnv.
			r.parallelFactorEnv(),
			// Cap doctor reachability probes so they fail fast against
			// deliberately-unreachable fixtures instead of waiting out their full
			// multi-second timeout (which dominates wall-clock and flakes under
			// load); the destination is still reported unreachable. See checks_reach.go.
			"ze.test.doctor.probe-timeout=250ms",
		)
		// Only set ze_test_bgp_port for ze and the peer. Other processes
		// (e.g., le chaos run --in-process) manage their own port configuration and
		// the override breaks their mock network setup.
		if binName == binNameZe || binName == binNamePeer {
			proc.Env = append(proc.Env, textbuf.StrInt("ze_test_bgp_port=", int64(rec.Port)))
		}
		// Point ze at the test syslog server when one was started. Uses the
		// ze.log.backend / ze.log.destination convention from slogutil.go.
		// Only applied to ze: ze-peer and helper scripts do not need it.
		if binName == binNameZe && syslogSrv != nil {
			proc.Env = append(proc.Env,
				"ze.log.backend=syslog",
				textbuf.StrInt("ze.log.destination=127.0.0.1:", int64(syslogSrv.Port())),
				"ze.log.source-address=auto",
			)
		}
		// Fix B (R-2 gate): tell ze which netns inode is the HOST so it refuses to
		// program nftables if it somehow ended up there (netns isolation silently
		// failed). Only ze needs it -- it owns the firewall Apply chokepoint.
		if netnsMode && binName == binNameZe {
			proc.Env = append(proc.Env,
				textbuf.StrInt("ZE_TEST_NETNS_HOST=", int64(netnsHostInode)))
		}
		// The config root, the store a ze DUT creates when none exists, and the
		// .ci's own option=env entries, as runTest sets them: for every child,
		// so a fixture that launches ze passes them on. The port placeholders
		// expand like exec strings so per-test ports work in env knobs too (e.g.
		// ze.test.ike.port shared by a two-daemon IKE pair). A child anchored at
		// the repository root gets each relative directory the .ci set joined
		// to the test's own directory, so `le dns query` under ZE_CONFIG_DIR=.
		// keeps its crash/ tree out of the checkout.
		childDir := r.childWorkingDirectory(binName, args, rec)
		proc.Env = rec.dutEnv(proc.Env, configDir, childDir)
		// Tell ze daemons to write a readiness file after signal handlers are
		// registered. The test runner waits for this file before writing
		// daemon.pid, eliminating a startup race condition. Armed for both
		// foreground (default daemon path) and background-daemon suites that poll
		// daemon.pid/daemon.ready; see zeReadyFileEnabled.
		//
		// Rooted at WorkDir, which is where the child actually runs
		// (childWorkingDirectory) and which EVERY record has. It was
		// TmpfsTempDir until 2026-09-03, and that field is set only when the .ci
		// declares files, so for the 1503 .ci files that declare none the runner
		// armed nothing, wrote no daemon.pid, and fell to the default arm's
		// 100ms sleep. Their fixtures poll both by bare relative name and timed
		// out "by construction", which is what that arm's own comment predicts.
		// The two fields name the same directory whenever both are set, so this
		// changes nothing for a record that declares files
		// (plan/journal/guard-added-to-one-half-of-a-pair.md).
		if zeReadyFileEnabled(cmd.Mode, binName, rec.WorkDir) {
			proc.Env = append(proc.Env,
				"ZE_READY_FILE="+filepath.Join(rec.WorkDir, "daemon.ready"))
		}

		// Run the child in this test's own directory, so its tmpfs files resolve
		// by bare name and its runtime files land beside the test rather than in
		// the repository root, unless it is anchored there (childWorkingDirectory).
		proc.Dir = childDir

		// Pipe the block, unless an arm above consumed it into a file.
		if stdinPiped {
			proc.Stdin = strings.NewReader(string(stdinContent))
		}

		// A foreground quick-exit ze subcommand (see quickExitZeVerbs) is awaited
		// in the switch below so sequential steps do not race. It writes to its
		// own buffers, folded into the shared client buffers only after Wait()
		// (see awaitQuickZe).
		quickZe := arm == stepArmQuickZe
		var quickStdout, quickStderr strings.Builder

		// readySW watches a cmd=background process for its ready= text. It sees
		// both streams, because a fixture announces readiness on whichever one
		// it writes, and it is nil for every process that declares no barrier.
		var readySW *syncWriter

		// Capture output: each ze-peer gets its own syncWriter/stderr
		// so WaitFor works independently per process.
		switch {
		case isPeerExec(execStr):
			po := peerOutput{
				stdout: newSyncWriter(),
				stderr: &lockedBuilder{},
				// Recorded at launch, not recovered at verdict time: only a
				// check-mode peer reports peerSuccessToken, and the verdict must
				// require every one of them individually (failedCheckPeers).
				checkMode: isCheckPeerExec(execStr),
				linger:    isCheckPeerExec(execStr) && peerLingers(stdinContent),
				label:     peerLabel(cmd),
			}
			peerOutputs = append(peerOutputs, po)
			proc.Stdout = po.stdout
			proc.Stderr = po.stderr
		case quickZe:
			proc.Stdout = &quickStdout
			proc.Stderr = &quickStderr
		case cmd.Ready != "":
			readySW = newSyncWriterPattern(cmd.Ready)
			proc.Stdout = io.MultiWriter(&clientStdout, readySW)
			proc.Stderr = io.MultiWriter(teeDaemonStderr(&clientStderr, awaitStderrSW, binName == binNameZe), readySW)
		default:
			proc.Stdout = &clientStdout
			proc.Stderr = teeDaemonStderr(&clientStderr, awaitStderrSW, binName == binNameZe)
		}

		// stopSW watches both streams for the await= text of the cmd=stop that
		// ends this process. It starts with the process, because the text can
		// arrive before the stop step is reached.
		var stopSW *syncWriter
		if cmd.Mode == modeBackground {
			if text := stopAwaitText(cmds[cmdIdx+1:], cmd.Name); text != "" {
				stopSW = newSyncWriterPattern(text)
				proc.Stdout = io.MultiWriter(proc.Stdout, stopSW)
				proc.Stderr = io.MultiWriter(proc.Stderr, stopSW)
			}
		}

		// Fix B: drop the test's processes to a normal user. ze's readiness
		// handshake needs it (A-4: the readiness file is written after
		// dropPrivileges, so a root ze never writes it), and the setcap'd binary
		// keeps its file capabilities for nftables. Every other child runs as
		// the same user, holding the le copy's grant as ambient capabilities, so
		// a helper that runs `ze cli` opens the store the daemon created as its
		// owner (netnsChildDropped, dropNetnsChild). A test that declared
		// daemon=root is not dropped (netnsDropped): what it proves is ze's own
		// drop from root, which a ze already started as ZE_TEST_UID skips
		// (privilege.Drop answers nil for a non-root caller), and its helpers
		// stay root beside it.
		if netnsChildDropped(netnsDropped, binName, args) {
			dropNetnsChild(proc, binName, netnsUID, netnsGID)
		}

		// Preserve the pre-launch offsets, but publish the open span only after
		// Start succeeds. An unlaunched command must keep an empty span even
		// when another writer appends bytes during the failed launch.
		stdoutFrom, stderrFrom := clientStdout.mark(), clientStderr.mark()

		stderrSeen := clock.watch(proc.Stderr)
		proc.Stderr = stderrSeen

		// Start the process, retrying on ETXTBSY (see startWithETXTBSYRetry).
		owned, startErr := startWithETXTBSYRetry(testCtx, binPath, args, proc, r.observeProcessExit, childThread)
		if startErr != nil {
			rec.Error = fmt.Errorf("start %s: %w", binName, startErr)
			return false
		}
		// Every started process MUST remain owned until the run ends, because
		// later commands may use it and early returns must join its writers.
		defer owned.finish(rec, &passed) //nolint:gocritic // deferInLoop: ownership lasts for the whole run.
		cmd.stdoutFrom, cmd.stderrFrom = stdoutFrom, stderrFrom
		clock.mark(execStep, owned.cmd.Process.Pid, stderrSeen)
		if isPeerExec(execStr) {
			peerOutputs[len(peerOutputs)-1].proc = owned
		}

		switch arm {
		case stepArmBackground:
			bgProcs = append(bgProcs, owned)
			// Register the name a cmd=stop directive can target (Phase 2 naming
			// grammar). Only background processes are nameable; the binding lives
			// alongside the tracked *exec.Cmd, not a second registry.
			if cmd.Name != "" {
				namedBg[cmd.Name] = owned
				stopAwaits[cmd.Name] = stopSW
			}
			// A background command's timeout= is its LIFETIME: the process is
			// stopped that long after it starts. cmd=background documents
			// timeout=DUR in its own format comment (record_parse_cmd.go) and
			// nothing read it, so an author who wrote one got silence. On a
			// FOREGROUND command the same word means something else, the whole
			// test budget (resolveOrchestratedTimeout), and that meaning is
			// unchanged.
			//
			// It is the controlled death a two-daemon test needs. cmd=stop can
			// only fire between cmd= steps, so it cannot reach a peer while a
			// foreground daemon is still running its own step; a declared
			// lifetime can, and the assertions stay on the foreground process
			// where expect=stderr: reads them.
			startBackgroundLifetime(testCtx, cmd, owned)
			if readySW != nil && !awaitBackgroundReady(testCtx, rec, cmd, readySW) {
				return false
			}
			switch {
			case isPeerExec(execStr):
				// Wait for ze-peer to be ready (listening) instead of a fixed
				// sleep. A peer that never binds is a FAILURE, never a skip: ze
				// would dial a dead port, get connection refused, and back off,
				// which reads as an establishment stall.
				//
				// This barrier used to be skipped when rec.ExpectExitCode != nil
				// ("the peer may not start"). That turned the one condition that
				// detects a non-binding peer into a silent no-op for exactly the
				// tests that could not otherwise notice. See
				// spec-fixit-redistribute-establishment-stall (D1) and
				// ai/rules/evidence.md.
				//
				// The process handle is recorded for EVERY peer, dialing or
				// listening: the end-of-test loop waits on po.proc, so a peer with
				// none is a peer the run never waits for and never reads a verdict
				// from. A --dial peer left unrecorded made its test finish in 3ms
				// with an empty capture, reported as "check peer produced no
				// output": the run had started both processes and then waited for
				// neither.
				po := &peerOutputs[len(peerOutputs)-1]

				// Only the BIND barrier is skipped for a dialing peer: it takes the
				// active role and never listens, so it prints no readiness token.
				// It waits for the daemon itself instead, by retrying the dial
				// (dialTarget, internal/test/peer/peer.go).
				if !strings.Contains(execStr, "--dial") {
					if err := awaitPeerListening(testCtx, owned, po.stdout, po.stderr); err != nil {
						rec.Error = err
						rec.FailureType = FailTypePeerNeverBound
						return false
					}
				}
			case zeReadyFileEnabled(cmd.Mode, binName, rec.WorkDir):
				// Background-daemon suites poll daemon.pid/daemon.ready.
				// ZE_READY_FILE was armed above, so
				// mirror the foreground daemon path: when no ze-peer provides
				// BGP-level synchronization, wait for the readiness file, then
				// publish daemon.pid. Without this the poller times out by
				// construction (the runner never wrote either file).
				if owned.cmd.Process != nil {
					// A plain await=stderr fence provides its own synchronization
					// (and a plugin that aborts startup may never write
					// daemon.ready), so skip this 5s wait then; a then=stop fence
					// keeps it (awaitSkipsReady) -- mirrors the foreground path.
					if !hasPeer && !rec.awaitSkipsReady() {
						readyPath := filepath.Join(rec.WorkDir, "daemon.ready")
						// Parallel-run headroom: a daemon that writes daemon.ready after
						// startup can be slow to reach it under oversubscription. Identity
						// for serial runs.
						waitReady(testCtx, readyPath, r.withParallelHeadroom(5*time.Second))
					}
					pidPath := filepath.Join(rec.WorkDir, "daemon.pid")
					if err := publishDaemonPID(pidPath, owned.cmd.Process.Pid, netnsDropped, netnsUID, netnsGID); err != nil {
						rec.Error = fmt.Errorf("publish daemon PID: %w", err)
						return false
					}
				}
			case readySW != nil:
				// awaitBackgroundReady above already saw the process say it can
				// serve, which is the barrier the sleep below only guesses at.
			default:
				// Other non-peer background process (helper script, or a ze
				// daemon with no tmpfs dir): brief sleep for startup. A process
				// that serves a socket the next step dials declares ready=
				// instead, because no sleep is long enough on a loaded host.
				time.Sleep(100 * time.Millisecond)
			}
		case stepArmHelper:
			// Every helper finishes before the next step. Only the final helper
			// supplies the file-level exit status and closes its expect span.
			// Keep its rejects open through teardown, as before.
			helperErr := owned.Wait()
			finalHelper := cmdIdx == len(cmds)-1
			if finalHelper {
				lastHelperErr = helperErr
				lastHelperRan = true
				cmd.stdoutTo, cmd.stderrTo = clientStdout.mark(), clientStderr.mark()
				cmd.rejectsToRunEnd = true
			}
			// Save output before any early return, including exit mismatches.
			setClientOutput(rec, clientStdout.String(), clientStderr.String())
			rec.PeerOutput = collectPeerOutput(peerOutputs)
			rec.Duration = time.Since(rec.StartTime)
			if testCtx.Err() != nil {
				rec.Error = foregroundHelperStopError(ctx, cmd.Seq, cmd.Exec, timeout)
				rec.SetState(StateTimeout)
				rec.FailureType = stateTimeout
				return false
			}
			if cmd.ExitCode != nil {
				actual := 0
				if helperErr != nil {
					exitErr, ok := errors.AsType[*exec.ExitError](helperErr)
					if !ok {
						rec.Error = fmt.Errorf("cmd seq=%d (%s): cannot read the helper's exit status to compare with exit=%d, "+
							"because waiting for it failed: %w; check that the helper starts and runs to completion "+
							"on this host (its output is saved with this failure), then run the test again", cmd.Seq, cmd.Exec, *cmd.ExitCode, helperErr)
						rec.FailureType = failTypeExitUnreadable
						return false
					}
					actual = exitErr.ExitCode()
				}
				if actual != *cmd.ExitCode {
					rec.Error = fmt.Errorf("cmd seq=%d (%s): expected exit code %d, got %d; inspect the helper output and correct the command or its exit= assertion", cmd.Seq, cmd.Exec, *cmd.ExitCode, actual)
					rec.FailureType = failTypeExitCodeMismatch
					return false
				}
				continue
			}
			if finalHelper && rec.ExpectExitCode != nil {
				continue // The file-level assertion below checks this exit.
			}
			if helperErr != nil {
				rec.Error = fmt.Errorf("cmd seq=%d (%s): helper: %w", cmd.Seq, cmd.Exec, helperErr)
				return false
			}
			continue // Already finished, don't track for cleanup
		case stepArmQuickZe:
			// Foreground quick-exit ze: await completion so the next command does
			// not start (and race on the client buffers) before this one finishes.
			lastQuickZeErr = awaitQuickZe(cmd, owned, &quickStdout, &quickStderr, &clientStdout, &clientStderr)
			quickZeRan = true
			// Assert this command's own exit code when the test declared one.
			// The file-level expect=exit:code= below compares one exit only
			// (see RunCommand.ExitCode), so a file running several validations
			// needs exit= per command to assert the earlier ones at all.
			if cmd.ExitCode != nil {
				actual := 0
				if lastQuickZeErr != nil {
					exitErr, ok := errors.AsType[*exec.ExitError](lastQuickZeErr)
					if !ok {
						rec.Error = fmt.Errorf("cmd seq=%d (%s): cannot read ze's exit status to compare with exit=%d, "+
							"because waiting for it failed: %w; check that the command starts and runs to completion "+
							"on this host (its output is saved with this failure), then run the test again", cmd.Seq, cmd.Exec, *cmd.ExitCode, lastQuickZeErr)
						rec.FailureType = failTypeExitUnreadable
						return false
					}
					actual = exitErr.ExitCode()
				}
				if actual != *cmd.ExitCode {
					rec.Error = fmt.Errorf("cmd seq=%d (%s): expected exit code %d, got %d", cmd.Seq, cmd.Exec, *cmd.ExitCode, actual)
					rec.FailureType = failTypeExitCodeMismatch
					return false
				}
			}
			continue // Already finished, don't track for cleanup
		case stepArmUnspecified:
			// checkExitAssertable and the stop arm above leave no mode but
			// background and foreground, so a step reaching here is a runner defect.
			rec.Error = fmt.Errorf("cmd seq=%d (%s): runner defect: mode %q selects no arm; report it with this .ci file", cmd.Seq, cmd.Exec, cmd.Mode)
			rec.FailureType = failParseError
			return false
		case stepArmDaemon:
			// Foreground daemon (ze) or foreground le test peer: start but don't
			// wait - the runner synchronizes on it and tears it down at the end.
			bgProcs = append(bgProcs, owned)
			foregroundDaemon = owned

			// Write daemon PID to tmpfs dir so background helpers can send signals.
			// Guard on ze: a foreground helper never lands here (the arms above
			// wait for it), and only a ze daemon's pid belongs in daemon.pid. A
			// helper that reads daemon.pid to signal the daemon would otherwise
			// signal itself.
			if zeReadyFileEnabled(cmd.Mode, binName, rec.WorkDir) {
				// When no ze-peer provides BGP-level synchronization, wait for
				// the process readiness file before writing daemon.pid. This
				// prevents a race where signal.sh sends SIGHUP before the
				// process has registered signal handlers. A plain await=stderr
				// fence provides its own synchronization (and a plugin that aborts
				// startup may never write daemon.ready), so skip this wait then;
				// a then=stop fence keeps it (awaitSkipsReady).
				if !hasPeer && !rec.awaitSkipsReady() {
					readyPath := filepath.Join(rec.WorkDir, "daemon.ready")
					// Same parallel-run headroom as the background-daemon path above:
					// a foreground ze slow to write daemon.ready under oversubscription
					// must not make the runner publish daemon.pid (and let signal.sh
					// SIGHUP) before handler registration. Identity for serial runs.
					waitReady(testCtx, readyPath, r.withParallelHeadroom(5*time.Second))
				}
				pidPath := filepath.Join(rec.WorkDir, "daemon.pid")
				if err := publishDaemonPID(pidPath, owned.cmd.Process.Pid, netnsDropped, netnsUID, netnsGID); err != nil {
					rec.Error = fmt.Errorf("publish daemon PID: %w", err)
					return false
				}
			}
		}
	}

	// Execute HTTP waits (readiness polls) before assertion checks.
	if len(rec.HTTPWaits) > 0 {
		if waitErr := r.executeHTTPWaits(testCtx, rec); waitErr != nil {
			rec.Error = waitErr
			rec.FailureType = "http_check_failed"
			rec.Duration = time.Since(rec.StartTime)
			rec.recordStep("http-wait", false, waitErr.Error())
			return false
		}
		rec.recordStep("http-wait", true, "")
	}

	// Execute HTTP checks (after background processes have started). A passing
	// HTTP check is a self-validation signal (folded into hasOutputAssertion
	// below) but it must NOT short-circuit the remaining assertions: a test may
	// combine http= with expect=stderr / expect=syslog / reject= / file checks,
	// and the universal observer-failure sentinel must still be evaluated in the
	// common success tail. The old early `return true` here skipped all of those,
	// so an http= test that also declared logging assertions (or whose observer
	// called runtime_fail) could pass on the HTTP check alone.
	if len(rec.HTTPChecks) > 0 {
		if httpErr := r.executeHTTPChecks(testCtx, rec); httpErr != nil {
			rec.Error = httpErr
			rec.FailureType = "http_check_failed"
			rec.Duration = time.Since(rec.StartTime)
			rec.recordStep("http-check", false, httpErr.Error())
			return false
		}
		rec.recordStep("http-check", true, "")
	}

	// Build set of peer processes for exclusion from graceful stop and fgProc detection.
	peerProcs := make(map[*ownedProcess]bool, len(peerOutputs))
	for i := range peerOutputs {
		if peerOutputs[i].proc != nil {
			peerProcs[peerOutputs[i].proc] = true
		}
	}

	fgProc := selectForegroundProcess(bgProcs, peerProcs, foregroundDaemon)

	// Wait for the signaling process to finish.
	// exec.CommandContext auto-kills on context cancellation (Go 1.20+).
	var err error

	// daemonStopped is set when an arm below already stopped and reaped fgProc,
	// so the teardown after the switch leaves it alone.
	daemonStopped := false
	// A failed fence still MUST drain and save the dialog before returning.
	fenceFailed := false

	switch {
	case awaitStderrSW != nil && rec.AwaitThenStop:
		// await=stderr:then=stop: the runner stops the daemon itself once the
		// fence holds, so a lingering check peer, which never ends by itself,
		// needs no fixed-delay SIGTERM from a fixture (see awaitThenStop).
		daemonErr, peerErr, fenced := r.awaitThenStop(testCtx, rec, awaitStderrSW, fgProc, peerOutputs, testBudget)
		if !fenced {
			fenceFailed = true
			daemonStopped = true
			break
		}
		daemonStopped = true
		// Mirror the two arms this one replaces: an exit-code test asserts the
		// daemon's own exit, and any other test the check peers' exits.
		err = peerErr
		if rec.ExpectExitCode != nil {
			err = daemonErr
		}
	case awaitStderrSW != nil:
		// await=stderr fence: block until the daemon's relayed stderr carries the
		// needle, then fall through to the graceful-stop teardown below. This is
		// the synchronization point for the reject-fence bucket, where the plugin
		// under test aborts startup and no in-daemon observer can run. On timeout
		// the helper tears the daemon down and records the failure.
		if !r.awaitDaemonStderr(testCtx, rec, awaitStderrSW, bgProcs, peerProcs, testBudget) {
			fenceFailed = true
			daemonStopped = true
			break
		}
		// The fence is a PRECONDITION of the peer wait, never a replacement for
		// it. A needle the FIRST reload prints says nothing about the work the
		// peer script still owes: reload-rapid-sighup signals three times, and
		// tearing the daemon down here left its peer signaling a process that
		// was already gone ("sighup pid N: no such process"), a string neither
		// classifier arm matches, so the record landed in state "unknown".
		// The reject-fence bucket starts no peer, so this waits on nothing there.
		err = waitForPeers(peerOutputs)
	case rec.ExpectExitCode != nil && lastHelperRan:
		// Exit-code test whose last command is a foreground helper, already
		// waited in the loop: the code asserted is that helper's own.
		err = lastHelperErr
	case rec.ExpectExitCode != nil && fgProc != nil:
		// Testing exit code: wait for foreground process
		err = fgProc.Wait()
	case rec.ExpectExitCode != nil && quickZeRan:
		// Exit-code test with no daemon fgProc: the exit code comes from the last
		// awaited quick-exit ze command (e.g. isis-config's `ze config validate -`
		// steps, already Wait()ed in the loop).
		err = lastQuickZeErr
	default:
		// Wait for all peer processes (each validates its own messages).
		// Daemons run until killed below.
		err = waitForPeers(peerOutputs)
	}

	// Gracefully stop remaining processes (daemons). The daemon that the test's
	// own observer asks to stop is given that chance first: see
	// selfStopGrace and terminateAfterSelfExit. The observer is either a script
	// the .ci embeds, which carries the command, or a compiled fixture that
	// declared it at registration (recordStartsSelfStoppingFixture).
	selfStop := fgProc != nil && !daemonStopped &&
		(tmpfsRequestsDaemonShutdown(rec.TmpfsFiles) || recordStartsSelfStoppingFixture(rec))
	if selfStop {
		terminateAfterSelfExit(fgProc, selfStopGrace(r.withParallelHeadroom(testBudget)))
	}
	for _, p := range bgProcs {
		if peerProcs[p] || (selfStop && p == fgProc) || (daemonStopped && p == fgProc) {
			continue
		}
		terminateGracefully(p)
	}

	// A scaffolding peer never ends itself, so it is signaled here and reaped by
	// the barrier below, which would otherwise burn its whole grace on a process
	// whose only exit is a signal (see terminateScaffoldPeers).
	//
	// After the daemon teardown above, never before the arms: the daemon is still
	// exchanging with these peers while an arm runs (event-predicate-wait.ci needs
	// its echo peer to reflect an UPDATE back before `ze` exits), so an earlier
	// signal would cut the exchange the test measures.
	terminateScaffoldPeers(peerOutputs)
	if fenceFailed {
		// No exchange can complete after its fence failed. Signal check peers
		// now, before the test deadline can kill them without shutdown output,
		// and MUST reap them before reading their final pipe bytes.
		_ = collectReapedPeers(peerOutputs, reapCheckPeers(peerOutputs), 0) //nolint:errcheck // preserve the fence error
	}

	// Barrier: every peer's output must be complete before anything reads it. Only
	// the default arm above waits peers; the await=stderr and exit-code arms wait
	// the daemon alone, and ~290 .ci files pair a check peer with expect=exit.
	drainPeers(peerOutputs, peerDrainGrace)

	allPeerStdout, allPeerStderr = collectPeerStreams(peerOutputs)
	rec.PeerOutput = allPeerStdout + allPeerStderr
	finalizeClientOutput(rec, clientStdout.String(), clientStderr.String())
	outputFinalized = true
	rec.Duration = time.Since(rec.StartTime)
	logger().Debug("collected output", "peerOutput", rec.PeerOutput, "clientOutput", rec.ClientOutput)

	// Parse received messages
	rec.ReceivedRaw = extractReceivedMessages(rec.PeerOutput)

	if fenceFailed {
		return false
	}

	// Observer sentinel takes precedence in the orchestrated path too.
	// Keep both paths in sync: a failure from a compiled observer must surface
	// as the authoritative reason even when the daemon subsequently times out.
	if sentinelErr := checkObserverSentinel(clientStderr.String()); sentinelErr != nil {
		rec.Error = sentinelErr
		rec.FailureType = FailTypeLoggingMismatch
		return false
	}
	if sentinelErr := observerSentinelInSyslog(syslogSrv); sentinelErr != nil {
		rec.Error = sentinelErr
		rec.FailureType = FailTypeLoggingMismatch
		return false
	}

	// Check for timeout
	if testCtx.Err() != nil {
		failPastDeadline(rec)
		return false
	}

	// Validate the asserted exit code, if any. The comparison only makes sense
	// when the test declared one; the output/logging/file assertions below run
	// regardless.
	if rec.ExpectExitCode != nil {
		expectedCode := *rec.ExpectExitCode
		actualCode := 0
		var exitErr *exec.ExitError
		if err != nil && errors.As(err, &exitErr) {
			actualCode = exitErr.ExitCode()
		}

		if actualCode != expectedCode {
			rec.Error = fmt.Errorf("expected exit code %d, got %d", expectedCode, actualCode)
			rec.FailureType = failTypeExitCodeMismatch
			rec.recordStep("exit-code", false, rec.Error.Error())
			return false
		}
		rec.recordStep("exit-code", true, "")
		// A non-zero exit the test asserted is the outcome under test, not a run
		// failure. Clear it, so the check-peer branch below judges the exchange
		// alone and does not read the asserted exit as a failed run. Only an exit
		// whose code matched is cleared: a wait error that is not an exit, or a
		// mismatched code, still fails.
		if exitErr != nil {
			err = nil
		}
	}

	if !checkOutputAssertions(rec) {
		return false
	}

	// Decide what governs this test's success: a test with a check-mode ze-peer is
	// always governed by the BGP exchange (the peer must print "successful");
	// any other test is governed by the exit/output/file/logging assertions
	// evaluated here. See isSelfValidated in peer_contract.go for why an
	// exit-code assertion must not disable the peer path, and hasCheckPeer for
	// why a sink/echo peer cannot govern. expect=json is NOT part of this
	// decision: it is a runner-side assertion and is evaluated below, for every
	// path.
	if !isSelfValidated(rec, hasCheckPeer(cmds)) {
		// BGP peer path: each check-mode peer validates its own messages and
		// prints peerSuccessToken on a clean exchange. EVERY one of them must,
		// which is why this asks failedCheckPeers rather than searching the
		// joined rec.PeerOutput -- see that function for the masking defect.
		failedPeers := failedCheckPeers(countCheckPeers(cmds), peerOutputs)
		if err != nil || len(failedPeers) > 0 {
			rec.FailedPeers = failedPeers
			switch {
			case strings.Contains(rec.PeerOutput, FailTypeMismatch):
				rec.FailureType = FailTypeMismatch
				rec.LastExpectedIdx, rec.LastReceivedIdx = extractMismatchIndices(rec.PeerOutput)
			case strings.Contains(rec.PeerOutput, "connection refused"):
				rec.FailureType = FailTypeConnectionRefuse
			default:
				rec.FailureType = stateUnknown
			}
			if isNearTimeout(float64(rec.Duration)/float64(timeout), rec.FailureType) {
				rec.FailureType = FailTypeNearTimeout
			}
			if err != nil {
				rec.Error = err
			}
			rec.recordStep("peer-exchange", false, rec.FailureType)
			return false
		}
		rec.recordStep("peer-exchange", true, "")
	}

	// expect=json is evaluated HERE, by the runner, and never by ze-peer:
	// LoadExpectFile forwards only the lines peer.ConsumesLine accepts and drops
	// json outright (internal/test/peer/expect.go). So it must not sit behind the
	// peer branch. It did, and that made the remedy validatePeerBlocks hands out
	// -- run the peer with --mode sink -- silently delete every JSON assertion in
	// the file: sinking clears hasCheckPeer, isSelfValidated then returns true for
	// any record with an exit-code or output assertion, and the whole branch was
	// skipped. A guard against vacuous greens must not prescribe one.
	// Evaluating it out here costs a peer test nothing: a failed peer exchange has
	// already returned above, so the order is unchanged. rec.ReceivedRaw is
	// populated from the peer capture in every mode (a sink peer prints
	// "msg  recv" too, internal/test/peer/peer.go), so the assertion is evaluable
	// wherever it is declared.
	if hasJSONExpectations(rec) {
		if jsonErr := r.validateJSON(rec); jsonErr != nil {
			rec.Error = jsonErr
			rec.FailureType = FailTypeJSONMismatch
			rec.recordStep("json-match", false, jsonErr.Error())
			return false
		}
		rec.recordStep("json-match", true, "")
	}

	// Common success tail: logging and file assertions apply to every passing
	// path (exit-code, peer-less foreground, and BGP peer).
	if logErr := r.validateLogging(rec, clientStderr.String(), syslogSrv); logErr != nil {
		rec.Error = logErr
		rec.FailureType = FailTypeLoggingMismatch
		rec.recordStep("logging", false, logErr.Error())
		return false
	}
	if len(rec.ExpectSyslog) > 0 || len(rec.RejectSyslog) > 0 || rec.rejectsRunStderr() {
		rec.recordStep("logging", true, "")
	}
	if fileErr := r.validateFileChecks(rec); fileErr != nil {
		rec.Error = fileErr
		rec.FailureType = fileCheckFailed
		rec.recordStep("file-check", false, fileErr.Error())
		return false
	}
	if len(rec.FileChecks) > 0 {
		rec.recordStep("file-check", true, "")
	}
	return true
}

// waitForPeers waits for every peer process the test started and joins their
// errors, so no peer failure is silently lost. Each awaited record is marked,
// and a test that runs no peer waits on nothing and answers nil.
func waitForPeers(peerOutputs []peerOutput) error {
	var peerErrs []error
	for i := range peerOutputs {
		if peerOutputs[i].proc == nil {
			continue
		}
		if waitErr := peerOutputs[i].proc.Wait(); waitErr != nil {
			peerErrs = append(peerErrs, waitErr)
		}
		peerOutputs[i].waited = true
	}
	return errors.Join(peerErrs...)
}

// failPastDeadline classifies a run whose deadline passed. A check peer that
// printed "message mismatch" has already failed the run: it refused a message
// and exited, and the deadline passed only because ze kept running after it.
// The mismatch is the cause, so it is reported, with its indices; reporting it
// as a timeout sent the reader looking for a stall that did not exist.
func failPastDeadline(rec *Record) {
	if strings.Contains(rec.PeerOutput, FailTypeMismatch) {
		rec.FailureType = FailTypeMismatch
		rec.LastExpectedIdx, rec.LastReceivedIdx = extractMismatchIndices(rec.PeerOutput)
		return
	}
	rec.SetState(StateTimeout)
	rec.FailureType = stateTimeout
}
