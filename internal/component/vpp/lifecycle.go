// Design: docs/research/vpp-deployment-reference.md -- VPP failure lifecycle state machine
// Related: vpp.go -- VPPManager runtime entry and DPDK custody
// Related: conn_health.go -- alive-test and declared long-read monitoring
// Related: process_identity.go -- D-5 peer identity verification

package vpp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/programbundle"
	"github.com/ze-software/ze/internal/core/report"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
)

const (
	vppProcessExitedMsg   = "vpp: process exited unexpectedly"
	vppAPILossDeclaredMsg = "vpp: API loss declared"

	// ownProgramPath is the program of this process, also after an update deleted
	// its file.
	ownProgramPath = "/proc/self/exe"
	ownProgramName = "ze"

	// vppStartTimeout bounds the wait for the API socket of a VPP that was just
	// started. The load of VPP into memory is a part of it: 4 seconds were measured
	// on a server, and a slower host needs more. It MUST stay below
	// startupReadyTimeout, which also covers the check of what VPP loaded.
	vppStartTimeout = 30 * time.Second
)

// vppStartPollInterval is the time between two tries to connect to a VPP that was
// just started.
var vppStartPollInterval = time.Second

// LifecycleState identifies the current phase of VPPManager's lifecycle loop.
type LifecycleState uint8

const (
	LifecycleStarting LifecycleState = iota + 1
	LifecycleReady
	LifecycleLost
	LifecycleVerifying
	LifecycleTerminating
	LifecycleRestarting
	LifecycleReconfiguring
	LifecycleBackoff
	LifecycleWithdrawn
	LifecycleStabilizing
)

// String returns a human-readable state name for logs and diagnostics.
func (s LifecycleState) String() string {
	switch s {
	case LifecycleStarting:
		return "starting"
	case LifecycleReady:
		return "ready"
	case LifecycleLost:
		return "lost"
	case LifecycleVerifying:
		return "verifying"
	case LifecycleTerminating:
		return "terminating"
	case LifecycleRestarting:
		return "restarting"
	case LifecycleReconfiguring:
		return "reconfiguring"
	case LifecycleBackoff:
		return "backoff"
	case LifecycleWithdrawn:
		return "withdrawn"
	case LifecycleStabilizing:
		return "stabilizing"
	default:
		return "unknown-state"
	}
}

type lifecycleTiming struct {
	aliveTime                  time.Duration
	verifyTime                 time.Duration
	deadline                   time.Duration
	longReadTime               time.Duration
	crashLoopCount             int
	crashLoopWindow            time.Duration
	initialBackoff             time.Duration
	maxBackoff                 time.Duration
	verifyPollInterval         time.Duration
	recoveryPollInterval       time.Duration
	exitPollInterval           time.Duration
	foreignExitPollInterval    time.Duration
	crashLoopInitialReturnWait time.Duration
	crashLoopMaxReturnWait     time.Duration
	crashLoopResetUpTime       time.Duration
}

func timingFromRecovery(s RecoverySettings) lifecycleTiming {
	defaults := DefaultRecoverySettings()
	if s.AliveTime == 0 {
		s.AliveTime = defaults.AliveTime
	}
	if s.VerifyTime == 0 {
		s.VerifyTime = defaults.VerifyTime
	}
	if s.Deadline == 0 {
		s.Deadline = defaults.Deadline
	}
	if s.LongReadTime == 0 {
		s.LongReadTime = defaults.LongReadTime
	}
	if s.CrashLoop.Count == 0 {
		s.CrashLoop.Count = defaults.CrashLoop.Count
	}
	if s.CrashLoop.Window == 0 {
		s.CrashLoop.Window = defaults.CrashLoop.Window
	}
	return lifecycleTiming{
		aliveTime:                  time.Duration(s.AliveTime) * time.Second,
		verifyTime:                 time.Duration(s.VerifyTime) * time.Second,
		deadline:                   time.Duration(s.Deadline) * time.Second,
		longReadTime:               time.Duration(s.LongReadTime) * time.Second,
		crashLoopCount:             int(s.CrashLoop.Count),
		crashLoopWindow:            time.Duration(s.CrashLoop.Window) * time.Second,
		initialBackoff:             time.Second,
		maxBackoff:                 maxRestartBackoff,
		verifyPollInterval:         time.Second,
		recoveryPollInterval:       50 * time.Millisecond,
		exitPollInterval:           20 * time.Millisecond,
		foreignExitPollInterval:    50 * time.Millisecond,
		crashLoopInitialReturnWait: 60 * time.Second,
		crashLoopMaxReturnWait:     600 * time.Second,
		crashLoopResetUpTime:       10 * time.Minute,
	}
}

type restartWindow struct {
	timestamps []time.Time
}

func (w *restartWindow) prune(now time.Time, window time.Duration) {
	if len(w.timestamps) == 0 {
		return
	}
	kept := w.timestamps[:0]
	for _, ts := range w.timestamps {
		if now.Sub(ts) < window {
			kept = append(kept, ts)
		}
	}
	w.timestamps = kept
}

func (w *restartWindow) count(now time.Time, window time.Duration) int {
	w.prune(now, window)
	return len(w.timestamps)
}

func (w *restartWindow) record(now time.Time, window time.Duration) int {
	w.prune(now, window)
	w.timestamps = append(w.timestamps, now)
	return len(w.timestamps)
}

func (w *restartWindow) backoff(now time.Time, window, initial, maxBackoff time.Duration) time.Duration {
	prior := w.count(now, window)
	if prior <= 0 {
		return 0
	}
	shift := min(prior-1, 10)
	delay := initial << shift
	if delay > maxBackoff {
		return maxBackoff
	}
	if delay <= 0 {
		return maxBackoff
	}
	return delay
}

type returnWaitTracker struct {
	currentWait     time.Duration
	recoveryEndedAt time.Time
	stabilizing     bool
	stabilityDue    time.Time
}

func (r *returnWaitTracker) ensureInitialized(timing lifecycleTiming) {
	if r.currentWait <= 0 {
		r.currentWait = timing.crashLoopInitialReturnWait
	}
}

func (r *returnWaitTracker) onCrashLoopWithdrawal(timing lifecycleTiming) {
	r.ensureInitialized(timing)
	r.stabilizing = false
}

func (r *returnWaitTracker) startStabilizing(now time.Time, timing lifecycleTiming) time.Duration {
	r.ensureInitialized(timing)
	r.recoveryEndedAt = now
	r.stabilizing = true
	r.stabilityDue = now.Add(r.currentWait)
	return r.currentWait
}

func (r *returnWaitTracker) completeStabilizing(now time.Time) {
	r.stabilizing = false
	r.recoveryEndedAt = now
}

func (r *returnWaitTracker) maybeResetWait(now time.Time, timing lifecycleTiming) {
	if r.stabilizing {
		return
	}
	if r.recoveryEndedAt.IsZero() {
		return
	}
	if now.Sub(r.recoveryEndedAt) >= timing.crashLoopResetUpTime {
		r.currentWait = timing.crashLoopInitialReturnWait
		r.recoveryEndedAt = time.Time{}
	}
}

func (r *returnWaitTracker) onLoss(now time.Time, timing lifecycleTiming) {
	if r.currentWait <= 0 {
		return
	}
	recentlyReturned := !r.recoveryEndedAt.IsZero() && now.Sub(r.recoveryEndedAt) < timing.crashLoopResetUpTime
	if r.stabilizing || recentlyReturned {
		doubled := r.currentWait * 2
		if doubled > timing.crashLoopMaxReturnWait || doubled <= 0 {
			doubled = timing.crashLoopMaxReturnWait
		}
		r.currentWait = doubled
	}
	r.stabilizing = false
}

type failureLogState struct {
	mu             sync.Mutex
	lastFailureKey string
	attempts       int
	lastState      LifecycleState
}

func (l *failureLogState) currentState() LifecycleState {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.lastState
}

func (l *failureLogState) transition(lg *slog.Logger, to LifecycleState, attrs ...any) {
	l.mu.Lock()
	if l.lastState == to {
		l.mu.Unlock()
		return
	}
	prev := l.lastState
	l.lastState = to
	l.mu.Unlock()
	if prev == 0 {
		return
	}
	args := make([]any, 0, len(attrs)+4)
	args = append(args, "from", prev.String(), "to", to.String())
	args = append(args, attrs...)
	lg.Info("vpp: lifecycle state changed", args...)
}

func (l *failureLogState) recordFailure(lg *slog.Logger, key, msg string, err error) {
	l.mu.Lock()
	l.attempts++
	attempts := l.attempts
	sameKey := key == l.lastFailureKey
	if !sameKey {
		l.lastFailureKey = key
	}
	l.mu.Unlock()
	if sameKey {
		lg.Debug(msg, "attempt", attempts, "error", err)
		return
	}
	lg.Warn(msg, "code", codeDoctorVPPProcess, "attempt", attempts, "error", err)
}

func (l *failureLogState) recordRecovered(lg *slog.Logger, msg string, attrs ...any) {
	l.mu.Lock()
	attempts := l.attempts
	l.lastFailureKey = ""
	l.attempts = 0
	l.mu.Unlock()
	args := make([]any, 0, len(attrs)+2)
	args = append(args, "attempts", attempts)
	args = append(args, attrs...)
	lg.Info(msg, args...)
}

type lifecycleHistory struct {
	restarts   restartWindow
	returnWait returnWaitTracker
	logs       failureLogState
}

type activeVPPInstance struct {
	cmd         *exec.Cmd
	stop        *managedChildStop
	child       *processWitness
	lease       *ProcessLease
	stats       *runtimeStats
	owned       managedConnection
	outsideUnit bool
	// adopted marks a VPP that an earlier ze started on a host without systemd. It is no
	// child of this one, and ends with the manager as a child does.
	adopted bool
	exited  <-chan error
	lossCh  <-chan error
}

type socketPeerProbe struct {
	classification peerIdentityClassification
	lease          *ProcessLease
	cleanup        func()
}

type stopUnitResult struct {
	terminated bool
}

type lossObservation struct {
	cause    string
	err      error
	exited   bool
	canceled bool
}

type lifecycleOps struct {
	now                  func() time.Time
	waitDuration         func(ctx context.Context, d time.Duration) error
	probeExistingSocket  func(ctx context.Context) (*socketPeerProbe, error)
	stopOtherReleaseUnit func(ctx context.Context, otherUnit string, peer *ProcessLease) (stopUnitResult, error)
	startVPP             func(ctx context.Context, confPath string, readyEvent string) (*activeVPPInstance, error)
	reconnectSameProcess func(ctx context.Context, oldLease *ProcessLease) (*ProcessLease, *runtimeStats, <-chan error, error)
	killPeer             func(active *activeVPPInstance) error
	waitPeerExit         func(ctx context.Context, active *activeVPPInstance, timeout time.Duration) (bool, error)
	closeTransportOnly   func(active *activeVPPInstance)
	cleanupActive        func(ctx context.Context, active *activeVPPInstance) error
	checkRecoveryEnd     func(ctx context.Context, active *activeVPPInstance) (pending bool, detail string)
	checkPresence        func(ctx context.Context) error
	syncSystemdNRestarts func(now time.Time, window time.Duration, restarts *restartWindow)
}

func realWaitDuration(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func waitManagedChildProcess(cmd *exec.Cmd, ch chan<- error) {
	ch <- cmd.Wait()
}

func (m *VPPManager) defaultLifecycleOps() lifecycleOps {
	return lifecycleOps{
		now:          time.Now,
		waitDuration: realWaitDuration,
		probeExistingSocket: func(ctx context.Context) (*socketPeerProbe, error) {
			return m.probeExistingVPPSocket(ctx)
		},
		stopOtherReleaseUnit: func(ctx context.Context, otherUnit string, peer *ProcessLease) (stopUnitResult, error) {
			return m.stopOtherReleaseUnitProcess(ctx, otherUnit, peer)
		},
		startVPP: func(ctx context.Context, confPath, readyEvent string) (*activeVPPInstance, error) {
			return m.startVPPInstance(ctx, confPath, readyEvent)
		},
		reconnectSameProcess: func(ctx context.Context, oldLease *ProcessLease) (*ProcessLease, *runtimeStats, <-chan error, error) {
			return m.reconnectSameVPPProcess(ctx, oldLease)
		},
		killPeer: func(active *activeVPPInstance) error {
			return m.killActiveVPPPeer(active)
		},
		waitPeerExit: waitActiveVPPExit,
		closeTransportOnly: func(active *activeVPPInstance) {
			m.closeTransportKeepLease(active)
		},
		cleanupActive: func(ctx context.Context, active *activeVPPInstance) error {
			return m.stopAndCleanupActive(ctx, active)
		},
		checkRecoveryEnd: func(ctx context.Context, _ *activeVPPInstance) (bool, string) {
			if pending, detail := checkRecoveryConditions(ctx); pending {
				return true, detail
			}
			if m.activeLinkHold().HasPendingWaitingLinks(true) {
				return true, "vpp links waiting for firewall rules"
			}
			return false, ""
		},
		checkPresence: func(ctx context.Context) error {
			return runPresenceChecks(ctx, m.connector)
		},
		syncSystemdNRestarts: func(now time.Time, window time.Duration, restarts *restartWindow) {
			m.syncSystemdUnitRestarts(now, window, restarts)
		},
	}
}

func (m *VPPManager) probeExistingVPPSocket(ctx context.Context) (*socketPeerProbe, error) {
	if _, statErr := os.Stat(m.settings.APISocket); statErr != nil {
		if errors.Is(statErr, os.ErrNotExist) {
			return nil, nil //nolint:nilnil // Absent socket means no pre-existing VPP is running.
		}
		return nil, statErr
	}
	probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := m.connector.Connect(probeCtx, 1, 200*time.Millisecond); err != nil {
		return nil, err
	}
	peer, err := m.connector.currentPeerWitness()
	if err != nil {
		m.connector.Close()
		return nil, err
	}
	gen, genErr := m.connector.ConnectionGeneration()
	var lease *ProcessLease
	if genErr == nil {
		lease, _ = m.connector.RetainProcessForGeneration(gen)
	}
	classification, classifyErr := classifyPeerIdentityFn(peer, m.effectiveStartRecordPath(), m.manifestSHA256, m.unitName)
	// The caller waits for the end of these, and needs the lease for it.
	hasToEnd := false
	switch classification.verdict {
	case peerIdentityNotOurs, peerIdentityOtherRelease:
		hasToEnd = true
	case peerIdentityInUnit, peerIdentityOutsideUnit, peerIdentityUnrecorded:
	}
	if hasToEnd {
		m.connector.Close()
		return &socketPeerProbe{
			classification: classification,
			lease:          lease,
			cleanup:        func() {},
		}, classifyErr
	}
	if lease != nil {
		_ = lease.Close()
	}
	return &socketPeerProbe{
		classification: classification,
		cleanup:        m.connector.Close,
	}, classifyErr
}

// release gives up what the probe holds of a VPP that is Ze's own. startVPPInstance
// then decides what happens to it.
func (p *socketPeerProbe) release() {
	if p.lease != nil {
		_ = p.lease.Close()
	}
	if p.cleanup != nil {
		p.cleanup()
	}
}

// connectStartedVPP connects to a VPP that was just started, and gives up after
// vppStartTimeout.
func (m *VPPManager) connectStartedVPP(ctx context.Context, gone func(context.Context) bool) error {
	try := func(ctx context.Context) error { return m.connector.Connect(ctx, 1, 0) }
	return m.connectVPPWithin(ctx, vppStartTimeout, try, gone)
}

// unansweredError says that no try to connect to VPP succeeded within limit. last is what
// the last one met. A try that the end of limit cut short replaces no earlier answer.
type unansweredError struct {
	limit time.Duration
	last  error
	// silent says that VPP caused the failure of every try, and Ze of none.
	silent bool
}

func (e *unansweredError) Error() string {
	return "VPP did not answer within " + e.limit.String() + ": " + e.last.Error()
}

func (e *unansweredError) Unwrap() []error { return []error{e.last, context.DeadlineExceeded} }

// connectVPPWithin connects with try to a VPP that may need time to answer, and gives up
// after limit with an unansweredError. gone says that there is nothing to wait for any
// more, as after a start command that refused. The error of a canceled ctx is exactly
// ctx.Err.
func (m *VPPManager) connectVPPWithin(ctx context.Context, limit time.Duration,
	try func(context.Context) error, gone func(context.Context) bool) error {
	bounded, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	var last error
	silent := true
	// limit ends this loop.
	for {
		err := try(bounded)
		if err == nil {
			return nil
		}
		if last == nil || bounded.Err() == nil {
			last = err
			silent = silent && comesFromVPP(err)
		}
		if bounded.Err() == nil {
			if gone(ctx) {
				return fmt.Errorf("the process of VPP ended before it answered: %w", err)
			}
			err = realWaitDuration(bounded, vppStartPollInterval)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return &unansweredError{limit: limit, last: last, silent: silent}
		}
	}
}

func peerExitProof(peer *ProcessLease) (ProcessExit, error) {
	if peer == nil {
		return nil, errors.New("vpp: no retained process lease")
	}
	return peer.Exit()
}

// startVPPInstance starts VPP or adopts the one that runs. The start command is
// another process, so its refusal comes back through the run folder.
func (m *VPPManager) startVPPInstance(ctx context.Context, confPath, readyEvent string) (*activeVPPInstance, error) {
	var before os.FileInfo
	if m.startFiles != nil {
		before = m.startFiles.refusalMark()
	}
	running, err := m.settleOldVPP(ctx)
	var active *activeVPPInstance
	switch {
	case err != nil:
	case m.unitName != "":
		active, err = m.startSystemdVPPInstance(ctx, readyEvent, running)
	case running:
		active, err = m.adoptVPPWithoutUnit(ctx, readyEvent)
	default:
		active, err = m.startExecVPPInstance(ctx, confPath, readyEvent)
	}
	if err == nil {
		return active, nil
	}
	if ctx.Err() != nil {
		return nil, err
	}
	return nil, m.refusalBehind(err, before)
}

// refusalBehind answers the refusal that the start command stored since before, or
// err when it stored none. err stays the cause, because it can hold a failed
// cleanup that MUST stop the next start.
func (m *VPPManager) refusalBehind(err error, before os.FileInfo) error {
	if m.startFiles == nil {
		return err
	}
	if _, known := errors.AsType[*bundleRefusalError](err); known {
		return err
	}
	if !m.startFiles.refusalChanged(before) {
		return err
	}
	stored, readErr := m.startFiles.readRefusal()
	if readErr != nil {
		return errors.Join(err, readErr)
	}
	refusal := stored.asError()
	refusal.Cause = err
	return refusal
}

// reportStartFailure tells the lifecycle why the first start failed, which raises
// a refusal itself. Every later one is raised here, and logged when it differs
// from the last.
func (m *VPPManager) reportStartFailure(err error) {
	refusal, refused := errors.AsType[*bundleRefusalError](err)
	first := m.startup != nil
	m.notifyStartup(err)
	if !refused {
		return
	}
	key := refusal.Code + refusal.Message
	if !first && refusal.Code != doctorVPPNotOursCode {
		raiseBundleRefusal(refusal, key != m.loggedRefusal)
	}
	m.loggedRefusal = key
}

// checkStartFromMemory asks the kernel, just before a start, whether it lets VPP
// run from memory. An adopted VPP runs already, so nothing is asked for it.
func (m *VPPManager) checkStartFromMemory() error {
	if m.startsFromMemory == nil {
		return nil
	}
	return m.startsFromMemory()
}

// stopUnusableVPP ends a VPP that the check refused, through the retained pidfd,
// so that the next start gets a new process.
func stopUnusableVPP(err error, peer *processWitness) error {
	if _, unusable := errors.AsType[*unusableVPPError](err); !unusable {
		return err
	}
	if killErr := terminateWitnessFn(peer); killErr != nil && !errors.Is(killErr, syscall.ESRCH) {
		return errors.Join(err, opererr.Wrap(killErr, "Ze cannot stop the VPP that it does not use",
			"The next start needs the sockets of this one.", processReportFix))
	}
	waitPeerExited(peer, unusableVPPExitTimeout)
	return err
}

const (
	vppOutputFile = "vpp-output"
	// vppOutputBeforeFile keeps the last words of a VPP that crashed while the next runs.
	vppOutputBeforeFile = "vpp-output.before"
)

// openVPPOutput opens the file that takes what the start command and VPP print, on a host
// without systemd. VPP outlives a ze that is killed, so it MUST NOT print into something
// that ends with ze: os.Stderr is a pipe that goroutines of ze read (crashlog.Init), and a
// write to a pipe without a reader gives EPIPE and SIGPIPE. It MUST be opened with O_APPEND,
// because limitVPPOutput cuts it while VPP writes. The caller closes it once VPP has started.
func (m *VPPManager) openVPPOutput() (*os.File, error) {
	path := filepath.Join(m.confDir, vppOutputFile)
	err := os.Rename(path, filepath.Join(m.confDir, vppOutputBeforeFile))
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	var output *os.File
	if err == nil {
		output, err = os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC|os.O_APPEND, 0o640) //nolint:gosec // G304: a fixed name in Ze's run folder.
	}
	if err != nil {
		return nil, &bundleRefusalError{
			Code:    codeDoctorVPPProcess,
			Message: "VPP cannot start: Ze cannot open the file for what VPP prints",
			Fix:     "sudo ls -la " + m.confDir,
			Cause:   err,
		}
	}
	return output, nil
}

func (m *VPPManager) startExecVPPInstance(ctx context.Context, confPath, readyEvent string) (*activeVPPInstance, error) {
	if err := checkManagedStartupCLI(m.settings, openStartupCLIFile); err != nil {
		return nil, err
	}
	if len(m.vppCommand) == 0 {
		return nil, errors.New("start vpp: no program command resolved")
	}
	if err := m.checkStartFromMemory(); err != nil {
		return nil, err
	}
	argv := make([]string, 0, len(m.vppCommand))
	argv = append(argv, m.vppCommand[1:]...)
	argv = append(argv, confPath)
	cmd := exec.CommandContext(ctx, m.vppCommand[0], argv...) //nolint:gosec // vppCommand comes from validated bundle resolution or caller
	if m.vppCommand[0] == ownProgramPath {
		cmd.Args[0] = ownProgramName
	}
	configureManagedChildProcessGroup(cmd)
	stop := trackManagedChildStop(cmd)
	output, err := m.openVPPOutput()
	if err != nil {
		return nil, err
	}
	defer output.Close() //nolint:errcheck // VPP has a descriptor of its own, and Ze writes nothing here.
	cmd.Stdout, cmd.Stderr = output, output

	child, err := startManagedProcess(cmd)
	if err != nil {
		if cmd.Process == nil && err == ctx.Err() { //nolint:errorlint // Only exact ctx.Err proves clean pre-start cancel.
			return nil, err
		}
		return nil, opererr.Wrap(err, "start vpp", "VPP child process failed to start.", "ze doctor")
	}

	logger().Info("vpp: process started", "pid", cmd.Process.Pid)

	exited := make(chan error, 1)
	go waitManagedChildProcess(cmd, exited)

	childGone := func(context.Context) bool {
		proof, exitErr := child.exit()
		return exitErr == nil && proof != nil
	}
	if err := m.connectStartedVPP(ctx, childGone); err != nil {
		cleanup := stopChildWithExitedChannel(ctx, cmd, exited, stop)
		m.connector.Close()
		_ = child.release()
		if cleanup == nil && err == ctx.Err() { //nolint:errorlint // Only exact ctx.Err proves clean shutdown.
			return nil, err
		}
		return nil, errors.Join(opererr.Wrap(err, "vpp: connect",
			"Could not connect to VPP API socket. "+output.Name()+" holds what VPP printed.", "ze doctor"), cleanup)
	}
	logger().Info("vpp: GoVPP connected", "socket", m.settings.APISocket)

	owned, err := m.connector.bindManagedProcess(ctx, child)
	if err != nil {
		cleanup := stopChildWithExitedChannel(ctx, cmd, exited, stop)
		m.connector.Close()
		_ = child.release()
		if cleanup == nil {
			return nil, err
		}
		return nil, errors.Join(err, cleanup)
	}

	gen, genErr := m.connector.ConnectionGeneration()
	mgrLease, leaseErr := m.connector.RetainProcessForGeneration(gen)
	if leaseErr != nil {
		mgrLease = nil
	}

	stats, err := m.activateManagedWithMode(ctx, owned, func(path string) (runtimeStatsClient, error) {
		if genErr != nil {
			return nil, genErr
		}
		return connectStats(path, m.connector, gen)
	}, readyEvent)
	if err != nil {
		cleanup := stopChildWithExitedChannel(ctx, cmd, exited, stop)
		m.connector.retireManagedConnection(owned)
		if mgrLease != nil {
			_ = mgrLease.Close()
		}
		_ = child.release()
		if cleanup == nil {
			return nil, err
		}
		return nil, errors.Join(err, cleanup)
	}

	lossCh, lossErr := m.connector.ConnectionLoss()
	if lossErr != nil {
		if stats != nil {
			stats.Close()
		}
		cleanup := stopChildWithExitedChannel(ctx, cmd, exited, stop)
		m.connector.retireManagedConnection(owned)
		if mgrLease != nil {
			_ = mgrLease.Close()
		}
		_ = child.release()
		m.retireReadiness()
		return nil, errors.Join(lossErr, cleanup)
	}

	return &activeVPPInstance{
		cmd:    cmd,
		stop:   stop,
		child:  child,
		lease:  mgrLease,
		stats:  stats,
		owned:  owned,
		exited: exited,
		lossCh: lossCh,
	}, nil
}

// startSystemdVPPInstance uses the VPP of the unit, and starts the unit when none runs.
// running says that settleOldVPP found Ze's VPP alive and connected to it.
func (m *VPPManager) startSystemdVPPInstance(ctx context.Context, readyEvent string, running bool) (*activeVPPInstance, error) {
	// A VPP that is proven alive keeps its InvocationID, as after a start whose last step
	// failed. Only a unit that starts again gets a new one.
	isRestart := readyEvent == vppevents.EventReconnected && !running
	prevInv := ""
	if isRestart && m.unitTracker != nil {
		prevInv = m.unitTracker.previousInvocationID()
	}

	if !m.connector.IsConnected() {
		var connectErr error
		if isRestart {
			connectErr = errors.New("vpp restart inspects systemd unit state")
		} else {
			if _, statErr := os.Stat(m.settings.APISocket); statErr == nil {
				probeCtx, probeCancel := context.WithTimeout(ctx, 2*time.Second)
				connectErr = m.connector.Connect(probeCtx, 1, 200*time.Millisecond)
				probeCancel()
			} else {
				connectErr = statErr
			}
		}
		if connectErr != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if _, err := m.prepareSystemdUnitForConnect(ctx, isRestart, prevInv); err != nil {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				return nil, err
			}
			unitGone := func(ctx context.Context) bool {
				ended, queryErr := vppUnitEnded(ctx, m.unitName)
				return queryErr == nil && ended
			}
			if err := m.connectStartedVPP(ctx, unitGone); err != nil {
				m.connector.Close()
				if err == ctx.Err() { //nolint:errorlint // Only exact ctx.Err proves clean cancel.
					return nil, err
				}
				return nil, opererr.Wrap(err, "vpp: connect", "Could not connect to VPP unit API socket.", "ze doctor")
			}
		}
	}

	peer, err := m.connector.currentPeerWitness()
	if err != nil {
		m.connector.Close()
		return nil, err
	}
	classification, classifyErr := classifyPeerIdentityFn(peer, m.effectiveStartRecordPath(), m.manifestSHA256, m.unitName)
	switch classification.verdict {
	case peerIdentityNotOurs:
		msg, fix, _ := formatNotOursDiagnostic(classification, m.settings.APISocket, m.effectiveStartRecordPath(), m.unitName, classifyErr)
		m.connector.Close()
		return nil, &bundleRefusalError{
			Code:    doctorVPPNotOursCode,
			Message: msg,
			Fix:     fix,
			Cause:   classifyErr,
		}
	case peerIdentityUnrecorded:
		m.connector.Close()
		return nil, m.unrecordedVPP(classification, classifyErr)
	case peerIdentityOutsideUnit:
		if m.unitTracker != nil {
			m.unitTracker.clearInvocationID()
		}
		msg, fix, detail := formatOutsideUnitDiagnostic(classification, m.unitName, m.settings.APISocket, classifyErr)
		report.RaiseWarningFix(processReportSource, doctorVPPOutsideUnitCode, componentVPP, msg, fix, detail)
	case peerIdentityInUnit, peerIdentityOtherRelease:
		if classification.verdict == peerIdentityInUnit && m.unitTracker != nil {
			qCtx, qCancel := context.WithTimeout(ctx, unitQueryTimeout)
			props, propsErr := showVPPUnitPropsFn(qCtx, m.unitName, "ActiveState", "InvocationID", "NRestarts")
			qCancel()
			if propsErr == nil {
				if isRestart && prevInv != "" {
					newInv, _ := props.InvocationID()
					trimmedNewInv := strings.TrimSpace(newInv)
					if trimmedNewInv == "" {
						m.connector.Close()
						return nil, opererr.New(
							"systemd unit "+m.unitName+" reported empty InvocationID after restart",
							"Ze requires a new unit InvocationID before adopting a restarted VPP unit instance.",
							"systemctl status "+m.unitName,
						)
					}
					if trimmedNewInv == prevInv {
						m.connector.Close()
						return nil, opererr.New(
							"systemd unit "+m.unitName+" kept previous InvocationID after restart",
							"Ze requires a new unit InvocationID before adopting a restarted VPP unit instance.",
							"systemctl status "+m.unitName,
						)
					}
				}
				m.unitTracker.observeConnected(props)
			}
		}
		report.ClearWarning(processReportSource, doctorVPPNotOursCode, componentVPP)
		report.ClearWarning(processReportSource, doctorVPPOutsideUnitCode, componentVPP)
	default:
		report.ClearWarning(processReportSource, doctorVPPNotOursCode, componentVPP)
		report.ClearWarning(processReportSource, doctorVPPOutsideUnitCode, componentVPP)
	}

	return m.useConnectedVPP(ctx, peer, readyEvent, classification.verdict == peerIdentityOutsideUnit)
}

// adoptVPPWithoutUnit uses the VPP that an earlier ze started on a host without systemd.
// settleOldVPP connected to the API socket, and this proves who answers there.
func (m *VPPManager) adoptVPPWithoutUnit(ctx context.Context, readyEvent string) (*activeVPPInstance, error) {
	peer, err := m.connector.currentPeerWitness()
	if err != nil {
		m.connector.Close()
		return nil, unknownOldVPP(err)
	}
	found, foundErr := classifyPeerIdentityFn(peer, m.effectiveStartRecordPath(), m.manifestSHA256, "")
	if found.verdict == peerIdentityUnrecorded {
		m.connector.Close()
		return nil, m.unrecordedVPP(found, foundErr)
	}
	if found.verdict != peerIdentityInUnit {
		msg, fix, _ := formatNotOursDiagnostic(found, m.settings.APISocket, m.effectiveStartRecordPath(), "", foundErr)
		m.connector.Close()
		return nil, &bundleRefusalError{Code: doctorVPPNotOursCode, Message: msg, Fix: fix, Cause: foundErr}
	}
	return m.useConnectedVPP(ctx, peer, readyEvent, false)
}

// useConnectedVPP takes a VPP into use that this manager did not spawn: the one of a
// systemd unit, or the one of an earlier ze. peer is the proven process behind the API
// socket. Only its pidfd tells that it ended.
func (m *VPPManager) useConnectedVPP(ctx context.Context, peer *processWitness, readyEvent string, outsideUnit bool) (*activeVPPInstance, error) {
	logger().Info("vpp: GoVPP connected", "socket", m.settings.APISocket, "unit", m.unitName)

	owned, err := m.connector.bindUnitProcess(ctx, peer.identity)
	if err != nil {
		m.connector.Close()
		return nil, err
	}
	gen, genErr := m.connector.ConnectionGeneration()
	mgrLease, leaseErr := m.connector.RetainProcessForGeneration(gen)
	if leaseErr != nil {
		mgrLease = nil
		if m.unitName == "" {
			m.connector.Close()
			return nil, unknownOldVPP(leaseErr) // Without the pidfd nobody could end it.
		}
	}
	if mgrLease != nil {
		if probeErr := mgrLease.ProbeSignal(); probeErr != nil {
			if !errors.Is(probeErr, errSignalProbeUnsupported) {
				logger().Warn("vpp: retained VPP peer cannot be signaled through pidfd",
					"code", codeDoctorVPPProcess, "unit", m.unitName, "error", probeErr)
			}
		}
	}
	stats, err := m.activateManagedWithMode(ctx, owned, func(path string) (runtimeStatsClient, error) {
		if genErr != nil {
			return nil, genErr
		}
		return connectStats(path, m.connector, gen)
	}, readyEvent)
	if err != nil {
		err = stopUnusableVPP(err, peer)
		m.connector.retireManagedConnection(owned)
		if mgrLease != nil {
			_ = mgrLease.Close()
		}
		return nil, err
	}
	lossCh, lossErr := m.connector.ConnectionLoss()
	if lossErr != nil {
		if stats != nil {
			stats.Close()
		}
		m.connector.retireManagedConnection(owned)
		if mgrLease != nil {
			_ = mgrLease.Close()
		}
		m.retireReadiness()
		return nil, lossErr
	}
	return &activeVPPInstance{
		lease:       mgrLease,
		stats:       stats,
		owned:       owned,
		outsideUnit: outsideUnit,
		adopted:     m.unitName == "",
		lossCh:      lossCh,
	}, nil
}

func (m *VPPManager) activateManagedWithMode(ctx context.Context, owned managedConnection,
	connect func(string) (runtimeStatsClient, error), readyEvent string) (*runtimeStats, error) {
	if err := m.runManagedStartupSteps(ctx, owned); err != nil {
		return nil, err
	}
	return m.activateRuntimeStatsWithMode(ctx, owned.generation, connect, readyEvent)
}

func (m *VPPManager) reconnectSameVPPProcess(ctx context.Context, oldLease *ProcessLease) (*ProcessLease, *runtimeStats, <-chan error, error) {
	if oldLease == nil {
		return nil, nil, nil, errors.New("vpp: no retained process lease for adoption")
	}
	attemptCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if err := m.connector.Connect(attemptCtx, 1, 200*time.Millisecond); err != nil {
		return nil, nil, nil, err
	}
	gen, err := m.connector.ConnectionGeneration()
	if err != nil {
		m.connector.Close()
		return nil, nil, nil, err
	}
	newLease, err := m.connector.RetainProcessForGeneration(gen)
	if err != nil {
		m.connector.Close()
		return nil, nil, nil, err
	}
	same, sameErr := oldLease.SameProcess(newLease)
	if sameErr != nil {
		_ = newLease.Close()
		m.connector.Close()
		return nil, nil, nil, sameErr
	}
	if !same {
		_ = newLease.Close()
		m.connector.Close()
		return nil, nil, nil, errors.New("vpp: reconnected API peer is a different process")
	}
	if err := m.connector.Ping(attemptCtx); err != nil {
		_ = newLease.Close()
		m.connector.Close()
		return nil, nil, nil, err
	}
	if err := runPresenceChecks(attemptCtx, m.connector); err != nil {
		_ = newLease.Close()
		m.connector.Close()
		return nil, nil, nil, err
	}
	stats, err := m.activateRuntimeStatsWithMode(ctx, gen, func(path string) (runtimeStatsClient, error) {
		return connectStats(path, m.connector, gen)
	}, vppevents.EventAdopted)
	if err != nil {
		_ = newLease.Close()
		m.connector.Close()
		return nil, nil, nil, err
	}
	lossCh, lossErr := m.connector.ConnectionLoss()
	if lossErr != nil {
		if stats != nil {
			stats.Close()
		}
		_ = newLease.Close()
		m.connector.Close()
		m.retireReadiness()
		return nil, nil, nil, lossErr
	}
	return newLease, stats, lossCh, nil
}

func (m *VPPManager) closeTransportKeepLease(active *activeVPPInstance) {
	if active == nil {
		return
	}
	if active.stats != nil {
		active.stats.Close()
		active.stats = nil
	}
	m.connector.retireManagedConnection(active.owned)
	m.connector.Close()
}

func (m *VPPManager) killActiveVPPPeer(active *activeVPPInstance) error {
	if active == nil {
		return nil
	}
	if active.lease != nil {
		if err := active.lease.Kill(); err != nil {
			if errors.Is(err, syscall.ESRCH) {
				return nil
			}
			return err
		}
		return nil
	}
	if active.cmd != nil && active.cmd.Process != nil {
		if err := active.cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			return err
		}
	}
	return nil
}

func waitActiveVPPExit(ctx context.Context, active *activeVPPInstance, timeout time.Duration) (bool, error) {
	if active == nil {
		return true, nil
	}
	deadline := time.Now().Add(timeout)
	for {
		leaseExited := active.lease == nil
		if active.lease != nil {
			proof, err := active.lease.Exit()
			if err == nil && proof != nil {
				leaseExited = true
			}
		}
		cmdExited := active.exited == nil
		if active.exited != nil {
			select {
			case exitErr := <-active.exited:
				_ = exitErr
				active.exited = nil
				cmdExited = true
			default:
			}
		}
		if leaseExited && cmdExited {
			if active.lease != nil {
				_ = active.lease.Close()
				active.lease = nil
			}
			if active.child != nil {
				_ = active.child.release()
				active.child = nil
			}
			return true, nil
		}
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		if time.Now().After(deadline) {
			return false, nil
		}
		if err := realWaitDuration(ctx, 20*time.Millisecond); err != nil {
			return false, err
		}
	}
}

func (m *VPPManager) stopAndCleanupActive(ctx context.Context, active *activeVPPInstance) error {
	if active == nil {
		m.retireReadiness()
		m.connector.Close()
		return nil
	}
	var cleanupErr error
	if active.stats != nil {
		active.stats.Close()
		active.stats = nil
	}
	m.retireReadiness()
	m.connector.retireManagedConnection(active.owned)
	m.connector.Close()
	if active.cmd != nil && active.exited != nil {
		cleanupErr = stopChildWithExitedChannel(ctx, active.cmd, active.exited, active.stop)
		active.exited = nil
	}
	if active.adopted && active.lease != nil {
		cleanupErr = endAdoptedVPP(ctx, active.lease)
	}
	if active.lease != nil {
		if err := active.lease.Close(); err != nil && cleanupErr == nil {
			cleanupErr = err
		}
		active.lease = nil
	}
	setActiveVPPLease(nil)
	if active.child != nil {
		if err := active.child.release(); err != nil {
			cleanupErr = errors.Join(cleanupErr, nativeCleanupError{cause: err})
		}
		active.child = nil
	}
	return cleanupErr
}

func stopChildWithExitedChannel(ctx context.Context, cmd *exec.Cmd, exited <-chan error, stop *managedChildStop) error {
	if cmd == nil {
		return nil
	}
	if cmd.Process == nil {
		return nil
	}
	var waitErr error
	alreadyExited := false
	select {
	case waitErr = <-exited:
		alreadyExited = true
	default:
	}
	var killErr error
	if !alreadyExited {
		killErr = cmd.Process.Kill()
		waitErr = <-exited
	}
	return managedChildCleanup(ctx, cmd, killErr, waitErr, stop.confirmed())
}

// runLifecycle runs the D-4/D-5/D-6/D-8 lifecycle state machine until ctx cancels.
func (m *VPPManager) runLifecycle(ctx context.Context, confPath string) error {
	return m.runLifecycleWithOps(ctx, confPath, m.defaultLifecycleOps())
}

func (m *VPPManager) runLifecycleWithOps(ctx context.Context, confPath string, ops lifecycleOps) error {
	defaults := m.defaultLifecycleOps()
	if ops.now == nil {
		ops.now = defaults.now
	}
	if ops.waitDuration == nil {
		ops.waitDuration = defaults.waitDuration
	}
	if ops.closeTransportOnly == nil {
		ops.closeTransportOnly = defaults.closeTransportOnly
	}
	if ops.cleanupActive == nil {
		ops.cleanupActive = defaults.cleanupActive
	}
	if ops.killPeer == nil {
		ops.killPeer = defaults.killPeer
	}
	if ops.waitPeerExit == nil {
		ops.waitPeerExit = defaults.waitPeerExit
	}
	if ops.checkRecoveryEnd == nil {
		ops.checkRecoveryEnd = defaults.checkRecoveryEnd
	}
	if m.history == nil {
		m.history = &lifecycleHistory{}
	}
	timing := timingFromRecovery(m.settings.Recovery)
	lg := logger()
	history := m.history

	defer clearRecoveryDoctorStatus()
	defer clearVPPLifecycleState()
	defer setActiveVPPLease(nil)

	var (
		withdrawn           bool
		withdrawReason      string
		recoveryDeadline    time.Time
		lossSince           time.Time
		recoveryNextAttempt time.Time
		active              *activeVPPInstance
		lastLoss            lossObservation
	)

	setState := func(next LifecycleState, attrs ...any) {
		history.logs.transition(lg, next, attrs...)
		recordVPPLifecycleState(next)
		now := ops.now()
		var stabilityDue time.Time
		if next == LifecycleStabilizing {
			stabilityDue = history.returnWait.stabilityDue
		}
		setRecoveryDoctorStatus(recoveryDoctorStatus{
			state:            next,
			lossCause:        lastLoss.cause,
			since:            lossSince,
			nextStep:         lifecycleDoctorNextStep(next),
			withdrawn:        withdrawn,
			withdrawReason:   withdrawReason,
			restartsInWindow: history.restarts.count(now, timing.crashLoopWindow),
			crashLoopWindow:  timing.crashLoopWindow,
			nextAttempt:      recoveryNextAttempt,
			stabilityDue:     stabilityDue,
		})
	}

	cleanupOnExit := func() error {
		return ops.cleanupActive(ctx, active)
	}

	maybeWithdrawDeadline := func(now time.Time) {
		if withdrawn {
			return
		}
		if recoveryDeadline.IsZero() {
			return
		}
		if now.Before(recoveryDeadline) {
			return
		}
		withdrawn = true
		withdrawReason = vppevents.WithdrawReasonRecoveryDeadline
		setState(LifecycleWithdrawn, "reason", withdrawReason)
		m.emitEventPayload(vppevents.EventWithdrawn, vppevents.WithdrawnPayload{
			Reason:   withdrawReason,
			Restarts: history.restarts.count(now, timing.crashLoopWindow),
		})
	}

	// failedStart reports a first start that failed, and waits before the next one.
	failedStart := func(startErr error) error {
		m.reportStartFailure(startErr)
		now := ops.now()
		history.logs.recordFailure(lg, startErrorKey(startErr), "vpp: initial start failed", startErr)
		delay := history.restarts.backoff(now, timing.crashLoopWindow, timing.initialBackoff, timing.maxBackoff)
		history.restarts.record(now, timing.crashLoopWindow)
		if delay == 0 {
			delay = timing.initialBackoff
		}
		return ops.waitDuration(ctx, delay)
	}

	// Step A: Initial startup (handling foreign VPP / other release upgrade / existing Ze VPP).
	for {
		if ctx.Err() != nil {
			return cleanupOnExit()
		}
		if ops.probeExistingSocket != nil {
			probe, probeErr := ops.probeExistingSocket(ctx)
			if probe != nil {
				switch probe.classification.verdict {
				case peerIdentityOtherRelease:
					// B-10 / AC-45: planned upgrade restart (strict stop-before-start), no vpp/lost, no crash-loop count.
					setState(LifecycleStarting, "upgrade_from", probe.classification.otherUnit)
					if probe.classification.otherUnit == "" {
						probe.release()
						break // Without systemd, startVPP ends it through its pidfd.
					}
					m.holdStartClock(true)
					_, stopErr := ops.stopOtherReleaseUnit(ctx, probe.classification.otherUnit, probe.lease)
					m.holdStartClock(false)
					probe.release()
					if stopErr != nil {
						if ctx.Err() != nil {
							return cleanupOnExit()
						}
						if err := failedStart(oldUnitStays(probe.classification.otherUnit, stopErr)); err != nil {
							return err
						}
						continue
					}
				case peerIdentityNotOurs:
					// B-3 / AC-18 / AC-34: report doctor-vpp-not-ours, notify non-fatally at boot so daemon lives,
					// never program or signal it, and wait until its retained pidfd proves exit.
					msg, fix, detail := formatNotOursDiagnostic(probe.classification, m.settings.APISocket, m.effectiveStartRecordPath(), m.unitName, probeErr)
					report.RaiseWarningFix(processReportSource, doctorVPPNotOursCode, componentVPP, msg, fix, detail)
					if probe.cleanup != nil {
						probe.cleanup()
					}
					m.notifyStartup(nil)
					waitRes, waitErr := waitForeignExit(ctx, ops, probe.lease, time.Time{}, func() bool { return false }, func(time.Time) {}, timing.foreignExitPollInterval)
					if probe.lease != nil {
						_ = probe.lease.Close()
					}
					if ctx.Err() != nil {
						return ctx.Err()
					}
					if waitErr != nil {
						history.logs.recordFailure(lg, "foreign-vpp", "vpp: foreign process still owns API socket", probeErr)
						if err := ops.waitDuration(ctx, timing.foreignExitPollInterval); err != nil {
							return err
						}
					} else if !waitRes {
						history.logs.recordFailure(lg, "foreign-vpp", "vpp: foreign process still owns API socket", probeErr)
						if err := ops.waitDuration(ctx, timing.foreignExitPollInterval); err != nil {
							return err
						}
					}
					report.ClearWarning(processReportSource, doctorVPPNotOursCode, componentVPP)
					continue
				case peerIdentityInUnit, peerIdentityOutsideUnit, peerIdentityUnrecorded:
					probe.release() // startVPP uses it, or refuses it with the reason.
				default:
					probe.release()
				}
			}
		}

		// Normal initial start (or adopting already-running Ze VPP in startVPP).
		firstEvent := vppevents.EventConnected
		if m.hasRunOnce {
			firstEvent = vppevents.EventReconnected
		}
		var startErr error
		active, startErr = ops.startVPP(ctx, confPath, firstEvent)
		if startErr != nil {
			if ctx.Err() != nil {
				m.reportStartFailure(startErr)
				return errors.Join(startErr, cleanupOnExit())
			}
			if _, ok := errors.AsType[nativeCleanupError](startErr); ok {
				m.reportStartFailure(startErr)
				return startErr
			}
			if refusal, ok := errors.AsType[*bundleRefusalError](startErr); ok && refusal.Code == doctorVPPNotOursCode {
				m.reportStartFailure(startErr)
				if err := ops.waitDuration(ctx, timing.foreignExitPollInterval); err != nil {
					return err
				}
				continue
			}
			if err := failedStart(startErr); err != nil {
				return err
			}
			continue
		}
		if active != nil {
			setActiveVPPLease(active.lease)
		}
		break
	}

	// Main lifecycle state loop once an active VPP instance exists.
	needsReconfigure := true
	for {
		if ctx.Err() != nil {
			return cleanupOnExit()
		}

		// Stage 1: Settle Reconfiguring -> Ready on form (2) / initial boot
		// (form 1 adoption skips synchronous Reconfiguring and reconciles in background).
		if needsReconfigure {
			settled, settleLoss := m.settleReconfiguring(ctx, &active, ops, timing, history, &withdrawn, recoveryDeadline, lg, setState, maybeWithdrawDeadline)
			if ctx.Err() != nil {
				return cleanupOnExit()
			}
			if !settled {
				lastLoss = settleLoss
				goto handleLoss
			}
		}

		if withdrawn {
			if withdrawReason == vppevents.WithdrawReasonCrashLoop {
				waitDur := history.returnWait.startStabilizing(ops.now(), timing)
				setState(LifecycleStabilizing, "wait", waitDur)
				obs := waitActiveOrStability(ctx, ops, active, waitDur)
				if obs.canceled {
					return cleanupOnExit()
				}
				if obs.cause != "" {
					lastLoss = obs
					goto handleLoss
				}
				history.returnWait.completeStabilizing(ops.now())
			}
			withdrawn = false
			withdrawReason = ""
			m.emitEvent(vppevents.EventRecovered)
		}

		lossSince = time.Time{}
		recoveryNextAttempt = time.Time{}
		setState(LifecycleReady)
		history.logs.recordRecovered(lg, "vpp: dataplane ready")

		// Stage 2: Ready watch loop (also resets return-wait once 10 minutes up).
		lastLoss = waitReadyWithReset(ctx, ops, active, &history.returnWait, timing)
		if lastLoss.canceled {
			return cleanupOnExit()
		}
		if ctx.Err() != nil {
			return cleanupOnExit()
		}

	handleLoss:
		lossAt := ops.now()
		lossSince = lossAt
		recoveryNextAttempt = time.Time{}
		if !lastLoss.exited && hasActiveExited(active) {
			lastLoss.exited = true
			lastLoss.cause = vppevents.LossCauseProcessExit
		}
		setState(LifecycleLost, "cause", lastLoss.cause)
		outsideUnit := active != nil && active.outsideUnit
		m.declareLoss(lastLoss.cause, outsideUnit)
		ops.closeTransportOnly(active)
		history.returnWait.onLoss(lossAt, timing)
		if !withdrawn {
			recoveryDeadline = lossAt.Add(timing.deadline)
		}
		lossMsg := vppAPILossDeclaredMsg
		if lastLoss.exited {
			lossMsg = vppProcessExitedMsg
		}
		if lastLoss.cause == vppevents.LossCauseProcessExit {
			lossMsg = vppProcessExitedMsg
		}
		history.logs.recordFailure(lg, "loss:"+lastLoss.cause, lossMsg, lastLoss.err)

		if !lastLoss.exited {
			setState(LifecycleVerifying)
			adopted, verifiedExit := m.tryFormOneAdoption(ctx, ops, active, lossAt.Add(timing.verifyTime), timing.verifyPollInterval, history, lg)
			if ctx.Err() != nil {
				return cleanupOnExit()
			}
			if adopted {
				if active != nil {
					setActiveVPPLease(active.lease)
				}
				history.logs.recordRecovered(lg, "vpp: adopted same process without restart")
				needsReconfigure = false
				continue
			}
			if verifiedExit {
				lastLoss.exited = true
				history.logs.recordFailure(lg, "loss:"+vppevents.LossCauseProcessExit, vppProcessExitedMsg, lastLoss.err)
			}
		}

		// Step 2b: Terminating (SIGKILL through retained pidfd if not exited + await exit proof).
		if !lastLoss.exited && active != nil {
			setState(LifecycleTerminating)
			exited, termErr := m.terminateUntilExited(ctx, ops, active, timing, &withdrawn, &withdrawReason, recoveryDeadline, &history.restarts, history, lg, setState)
			if termErr != nil {
				return errors.Join(termErr, cleanupOnExit())
			}
			if ctx.Err() != nil {
				return cleanupOnExit()
			}
			if !exited {
				return cleanupOnExit()
			}
		} else if active != nil {
			_ = ops.cleanupActive(ctx, active)
			active = nil
		}

		// Step 2c: Restarting / Backoff loop until a new VPP process starts and becomes API-ready.
		var restartErr error
		active, restartErr = m.restartLoop(ctx, confPath, ops, timing, history, &withdrawn, &withdrawReason, &recoveryNextAttempt, recoveryDeadline, lg, setState, maybeWithdrawDeadline)
		if restartErr != nil {
			return errors.Join(restartErr, cleanupOnExit())
		}
		if ctx.Err() != nil {
			return cleanupOnExit()
		}
		if active == nil {
			return cleanupOnExit()
		}
		setActiveVPPLease(active.lease)
		needsReconfigure = true
	}
}

func (m *VPPManager) settleReconfiguring(
	ctx context.Context,
	activePtr **activeVPPInstance,
	ops lifecycleOps,
	timing lifecycleTiming,
	history *lifecycleHistory,
	withdrawn *bool,
	recoveryDeadline time.Time,
	lg *slog.Logger,
	setState func(LifecycleState, ...any),
	maybeWithdrawDeadline func(time.Time),
) (bool, lossObservation) {
	active := *activePtr
	if active == nil {
		return true, lossObservation{}
	}
	setState(LifecycleReconfiguring)
	attemptDeadline := recoveryDeadline
	if !attemptDeadline.IsZero() && *withdrawn && !ops.now().Before(attemptDeadline) {
		attemptDeadline = ops.now().Add(timing.deadline)
	}
	for {
		if ctx.Err() != nil {
			return false, lossObservation{canceled: true}
		}
		if obs, lost := pollActiveNonBlocking(active); lost {
			return false, obs
		}
		pending, detail := ops.checkRecoveryEnd(ctx, active)
		var presenceErr error
		if ops.checkPresence != nil {
			presenceErr = ops.checkPresence(ctx)
		}
		if !pending && presenceErr == nil {
			history.returnWait.maybeResetWait(ops.now(), timing)
			return true, lossObservation{}
		}
		now := ops.now()
		maybeWithdrawDeadline(now)
		// D-4: A VPP that answers but still fails a presence check at the
		// deadline treats this start as failed so the next step kills & restarts it.
		if presenceErr != nil && !attemptDeadline.IsZero() && !now.Before(attemptDeadline) {
			return false, lossObservation{cause: vppevents.LossCauseAliveTest, err: presenceErr}
		}
		if detail != "" {
			history.logs.recordFailure(lg, "reconfiguring:"+detail, "vpp: waiting for recovery completion", errors.New(detail))
		}
		if err := ops.waitDuration(ctx, timing.recoveryPollInterval); err != nil {
			return false, lossObservation{canceled: true}
		}
	}
}

func (m *VPPManager) tryFormOneAdoption(
	ctx context.Context,
	ops lifecycleOps,
	active *activeVPPInstance,
	verifyDeadline time.Time,
	pollInterval time.Duration,
	history *lifecycleHistory,
	lg *slog.Logger,
) (adopted, exited bool) {
	if active == nil {
		return false, false
	}
	if active.lease == nil {
		return false, false
	}
	for {
		if ctx.Err() != nil {
			return false, false
		}
		if hasActiveExited(active) {
			return false, true
		}
		if !ops.now().Before(verifyDeadline) {
			return false, false
		}
		newLease, newStats, newLossCh, err := ops.reconnectSameProcess(ctx, active.lease)
		if err == nil {
			oldLease := active.lease
			active.lease = newLease
			active.stats = newStats
			active.lossCh = newLossCh
			if active.owned.generation != 0 {
				if adoptedGen, genErr := m.connector.ConnectionGeneration(); genErr == nil {
					active.owned.connector = m.connector.Identity()
					active.owned.generation = adoptedGen
				}
			}
			_ = oldLease.Close()
			return true, false
		}
		history.logs.recordFailure(lg, "verify:"+err.Error(), "vpp: form-1 verify attempt failed", err)
		remaining := verifyDeadline.Sub(ops.now())
		if remaining <= 0 {
			return false, false
		}
		wait := min(pollInterval, remaining)
		if err := ops.waitDuration(ctx, wait); err != nil {
			return false, false
		}
	}
}

func (m *VPPManager) terminateUntilExited(
	ctx context.Context,
	ops lifecycleOps,
	active *activeVPPInstance,
	timing lifecycleTiming,
	withdrawn *bool,
	withdrawReason *string,
	recoveryDeadline time.Time,
	restarts *restartWindow,
	history *lifecycleHistory,
	lg *slog.Logger,
	setState func(LifecycleState, ...any),
) (bool, error) {
	if active == nil {
		return true, nil
	}
	sentInitialKill := false
	for {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		if hasActiveExited(active) {
			_ = ops.cleanupActive(ctx, active)
			return true, nil
		}
		if !sentInitialKill || *withdrawn {
			sentInitialKill = true
			if killErr := ops.killPeer(active); killErr != nil {
				// AC-33: If the kernel refuses the signal (e.g. EPERM), do NOT
				// spawn another VPP; wait for exit proof while respecting deadline.
				history.logs.recordFailure(lg, "kill:"+killErr.Error(), "vpp: cannot signal VPP process through pidfd", killErr)
			}
		}
		exited, waitErr := ops.waitPeerExit(ctx, active, 0)
		if waitErr != nil {
			return false, waitErr
		}
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		if exited {
			_ = ops.cleanupActive(ctx, active)
			return true, nil
		}
		now := ops.now()
		if !*withdrawn && !recoveryDeadline.IsZero() && !now.Before(recoveryDeadline) {
			*withdrawn = true
			*withdrawReason = vppevents.WithdrawReasonRecoveryDeadline
			setState(LifecycleWithdrawn, "reason", *withdrawReason)
			m.emitEventPayload(vppevents.EventWithdrawn, vppevents.WithdrawnPayload{
				Reason:   *withdrawReason,
				Restarts: restarts.count(now, timing.crashLoopWindow),
			})
		}
		step := timing.exitPollInterval
		if *withdrawn {
			setState(LifecycleBackoff)
			step = timing.initialBackoff
		}
		if err := ops.waitDuration(ctx, step); err != nil {
			return false, err
		}
	}
}

func (m *VPPManager) restartLoop(
	ctx context.Context,
	confPath string,
	ops lifecycleOps,
	timing lifecycleTiming,
	history *lifecycleHistory,
	withdrawn *bool,
	withdrawReason *string,
	nextAttempt *time.Time,
	recoveryDeadline time.Time,
	lg *slog.Logger,
	setState func(LifecycleState, ...any),
	maybeWithdrawDeadline func(time.Time),
) (*activeVPPInstance, error) {
	for {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if ops.syncSystemdNRestarts != nil {
			ops.syncSystemdNRestarts(ops.now(), timing.crashLoopWindow, &history.restarts)
		}
		now := ops.now()
		delay := history.restarts.backoff(now, timing.crashLoopWindow, timing.initialBackoff, timing.maxBackoff)
		count := history.restarts.record(now, timing.crashLoopWindow)
		if count >= timing.crashLoopCount && !*withdrawn {
			*withdrawn = true
			*withdrawReason = vppevents.WithdrawReasonCrashLoop
			history.returnWait.onCrashLoopWithdrawal(timing)
			setState(LifecycleWithdrawn, "reason", *withdrawReason, "restarts", count)
			m.emitEventPayload(vppevents.EventWithdrawn, vppevents.WithdrawnPayload{
				Reason:   *withdrawReason,
				Restarts: count,
			})
		}

		if delay > 0 {
			if nextAttempt != nil {
				*nextAttempt = now.Add(delay)
			}
			setState(LifecycleBackoff, "delay", delay)
			if !*withdrawn && !recoveryDeadline.IsZero() && now.Add(delay).After(recoveryDeadline) {
				untilDeadline := max(recoveryDeadline.Sub(now), time.Duration(0))
				if err := ops.waitDuration(ctx, untilDeadline); err != nil {
					return nil, err
				}
				maybeWithdrawDeadline(ops.now())
				rem := delay - untilDeadline
				if rem > 0 {
					if err := ops.waitDuration(ctx, rem); err != nil {
						return nil, err
					}
				}
			} else {
				if err := ops.waitDuration(ctx, delay); err != nil {
					return nil, err
				}
			}
		}

		if nextAttempt != nil {
			*nextAttempt = time.Time{}
		}
		setState(LifecycleRestarting)
		if ops.probeExistingSocket != nil {
			probe, probeErr := ops.probeExistingSocket(ctx)
			if probe != nil {
				switch probe.classification.verdict {
				case peerIdentityNotOurs:
					msg, fix, detail := formatNotOursDiagnostic(probe.classification, m.settings.APISocket, m.effectiveStartRecordPath(), m.unitName, probeErr)
					report.RaiseWarningFix(processReportSource, doctorVPPNotOursCode, componentVPP, msg, fix, detail)
					if probe.cleanup != nil {
						probe.cleanup()
					}
					_, _ = waitForeignExit(ctx, ops, probe.lease, recoveryDeadline, func() bool { return *withdrawn }, maybeWithdrawDeadline, timing.foreignExitPollInterval)
					if probe.lease != nil {
						_ = probe.lease.Close()
					}
					if ctx.Err() != nil {
						return nil, ctx.Err()
					}
					report.ClearWarning(processReportSource, doctorVPPNotOursCode, componentVPP)
					continue
				case peerIdentityInUnit, peerIdentityOutsideUnit, peerIdentityOtherRelease, peerIdentityUnrecorded:
					probe.release()
				default:
					probe.release()
				}
			}
		}

		if m.unitName == "" {
			recordVPPRestartMetric(string(StartMethodExec), vppStarterZe)
		}
		started, err := ops.startVPP(ctx, confPath, vppevents.EventReconnected)
		if err == nil {
			return started, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		m.reportStartFailure(err)
		history.logs.recordFailure(lg, startErrorKey(err), "vpp: restart attempt failed", err)
		maybeWithdrawDeadline(ops.now())
	}
}

func waitReadyWithReset(
	ctx context.Context,
	ops lifecycleOps,
	active *activeVPPInstance,
	tracker *returnWaitTracker,
	timing lifecycleTiming,
) lossObservation {
	for {
		tracker.maybeResetWait(ops.now(), timing)
		if active == nil {
			return lossObservation{canceled: true}
		}
		var exitedCh <-chan error
		if active.exited != nil {
			exitedCh = active.exited
		}
		select {
		case <-ctx.Done():
			return lossObservation{canceled: true}
		case exitErr := <-exitedCh:
			active.exited = nil
			return lossObservation{cause: vppevents.LossCauseProcessExit, err: exitErr, exited: true}
		case lossErr := <-active.lossCh:
			if hasActiveExited(active) {
				return lossObservation{cause: vppevents.LossCauseProcessExit, err: lossErr, exited: true}
			}
			return lossObservation{cause: lossCauseFromError(lossErr), err: lossErr}
		}
	}
}

func waitActiveOrStability(ctx context.Context, ops lifecycleOps, active *activeVPPInstance, waitDur time.Duration) lossObservation {
	if waitDur <= 0 {
		return lossObservation{}
	}
	done := make(chan error, 1)
	waitCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go waitDurationAsync(waitCtx, ops.waitDuration, waitDur, done)

	var exitedCh <-chan error
	if active != nil {
		exitedCh = active.exited
	}
	var lossCh <-chan error
	if active != nil {
		lossCh = active.lossCh
	}
	select {
	case <-ctx.Done():
		return lossObservation{canceled: true}
	case exitErr := <-exitedCh:
		active.exited = nil
		return lossObservation{cause: vppevents.LossCauseProcessExit, err: exitErr, exited: true}
	case lossErr := <-lossCh:
		if hasActiveExited(active) {
			return lossObservation{cause: vppevents.LossCauseProcessExit, err: lossErr, exited: true}
		}
		return lossObservation{cause: lossCauseFromError(lossErr), err: lossErr}
	case err := <-done:
		if err != nil {
			return lossObservation{canceled: true}
		}
		return lossObservation{}
	}
}

func waitDurationAsync(ctx context.Context, waitFn func(context.Context, time.Duration) error, d time.Duration, out chan<- error) {
	out <- waitFn(ctx, d)
}

func waitForeignExit(
	ctx context.Context,
	ops lifecycleOps,
	lease *ProcessLease,
	recoveryDeadline time.Time,
	isWithdrawn func() bool,
	maybeWithdraw func(time.Time),
	interval time.Duration,
) (bool, error) {
	if lease == nil {
		return false, nil
	}
	for {
		proof, err := lease.Exit()
		if err == nil && proof != nil {
			return true, nil
		}
		if err != nil {
			return false, err
		}
		if !recoveryDeadline.IsZero() && !isWithdrawn() {
			maybeWithdraw(ops.now())
		}
		if err := ops.waitDuration(ctx, interval); err != nil {
			return false, err
		}
	}
}

func pollActiveNonBlocking(active *activeVPPInstance) (lossObservation, bool) {
	if active == nil {
		return lossObservation{}, false
	}
	if active.exited != nil {
		select {
		case exitErr := <-active.exited:
			active.exited = nil
			return lossObservation{cause: vppevents.LossCauseProcessExit, err: exitErr, exited: true}, true
		default:
		}
	}
	if active.lossCh != nil {
		select {
		case lossErr := <-active.lossCh:
			exited := hasActiveExited(active)
			cause := lossCauseFromError(lossErr)
			if exited {
				cause = vppevents.LossCauseProcessExit
			}
			return lossObservation{cause: cause, err: lossErr, exited: exited}, true
		default:
		}
	}
	if hasActiveExited(active) {
		return lossObservation{cause: vppevents.LossCauseProcessExit, exited: true}, true
	}
	return lossObservation{}, false
}

func hasActiveExited(active *activeVPPInstance) bool {
	if active == nil {
		return false
	}
	if active.lease != nil {
		if proof, err := active.lease.Exit(); err == nil && proof != nil {
			return true
		}
	}
	if active.exited != nil {
		select {
		case exitErr := <-active.exited:
			_ = exitErr
			active.exited = nil
			return true
		default:
		}
	}
	return false
}

// oldUnitStays is the refusal beside the VPP of another Ze release whose unit did not stop.
func oldUnitStays(unit string, cause error) *bundleRefusalError {
	return &bundleRefusalError{
		Code:    codeDoctorVPPProcess,
		Message: "VPP cannot start: Ze cannot stop " + unit + ", which runs the VPP of another Ze release",
		Why:     "Ze starts no second VPP beside it, and goes on trying (" + cause.Error() + ")",
		Fix:     "systemctl status " + unit,
		Cause:   cause,
	}
}

func startErrorKey(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if len(msg) > 120 {
		return msg[:120]
	}
	return msg
}

// ComputeStartRecordManifestDigest returns the SHA-256 hex digest of a bundle's
// manifest.json used by start-record identity checks.
func ComputeStartRecordManifestDigest(bundleDir string) (string, error) {
	data, err := os.ReadFile(filepath.Clean(filepath.Join(bundleDir, programbundle.ManifestFileName))) //nolint:gosec // G304: explicit bundle manifest path
	if err != nil {
		return "", err
	}
	manifest, err := programbundle.ParseManifest(data)
	if err != nil {
		return "", err
	}
	return computeBundleManifestDigest(data, manifest)
}
