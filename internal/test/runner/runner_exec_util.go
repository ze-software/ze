// Design: docs/architecture/testing/ci-format.md -- test execution utilities
// Overview: runner_exec.go -- test execution and process orchestration
// Related: plugin_stage_stall.go -- derives the plugin stall window, then takes withParallelHeadroom

package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/test/tmpfs"
)

var errEmptyExecCommand = errors.New("empty exec command")

// SplitCommand splits an exec= value into argv on space and tab, and keeps a
// quoted span as one argument. Every suite runs through it, so one .ci line
// produces one argv: `ze cli -c "show config validation bad.conf | json"` hands -c the
// whole pipeline rather than the word `"validate`.
// Backslash escapes are not handled; no exec= value uses one.
func SplitCommand(s string) ([]string, error) {
	var args []string
	var current textbuf.Buffer
	var inQuote rune

	for _, r := range s {
		switch {
		case inQuote != 0:
			if r == inQuote {
				inQuote = 0
			} else {
				current.WriteRune(r)
			}
		case r == '"' || r == '\'':
			inQuote = r
		case r == ' ' || r == '\t':
			if current.Len() > 0 {
				args = append(args, current.String())
			}
		default:
			current.WriteRune(r)
		}
	}

	if inQuote != 0 {
		return nil, fmt.Errorf("unclosed quote in %q", s)
	}
	if current.Len() > 0 {
		args = append(args, current.String())
	}
	if len(args) == 0 {
		return nil, errEmptyExecCommand
	}
	return args, nil
}

// errNetnsNeedsUID is returned when ZE_TEST_NETNS is active but no valid
// non-root ZE_TEST_UID is configured. ze must run as a normal user in the netns
// (A-4), so this is a setup error, not a silent root run.
var errNetnsNeedsUID = errors.New("ZE_TEST_NETNS is set but no valid non-root ZE_TEST_UID is configured; ze must run as a normal user (set ZE_TEST_UID=$(id -u) ZE_TEST_GID=$(id -g))")

// netnsModeActive reports whether the opt-in per-test network-namespace launch
// mode (Fix B) is active: ZE_TEST_NETNS is set in the runner's environment and
// the host is Linux. Off by default, so the standard host-netns/unprivileged
// launch path is byte-identical for every suite that passes today (AC-6).
func netnsModeActive() bool {
	return runtime.GOOS == "linux" && os.Getenv("ZE_TEST_NETNS") != ""
}

// netnsActive is the seam the parse-time netns-link skip gate reads (see
// applyNetnsLinkGate in caps.go). The EXECUTION path deliberately keeps calling
// netnsModeActive() directly (runner_exec.go), so flipping this seam changes
// which tests are gated, never what a running test actually gets. It
// is a package var, not a direct call, so a unit test can drive BOTH polarities
// of the gate on any host: netnsModeActive() is false on every non-Linux dev
// box, so asserting only the host's real answer would leave the "runs under
// netns mode" branch vacuous exactly where these tests are authored.
//
// Deliberate, precedented exception to the "no global mutable state" rule in
// ai/rules/go-standards.md: it is a test seam, never written in production
// (only netnsModeActive's result is read), and it mirrors hasNetAdmin in
// caps.go and interfaceByName in internal/component/ike/engine/doctor.go.
var netnsActive = netnsModeActive

// netnsChildIDs parses the normal-user uid/gid the netns mode drops the ze
// daemon to (ZE_TEST_UID, ZE_TEST_GID). ze must NOT run as root in the netns:
// its readiness file is created after dropPrivileges, so a root ze never writes
// it and the native network-namespace action supplies ZE_TEST_UID=$(id -u)
// ZE_TEST_GID=$(id -g); GID defaults to UID when unset.
// ok is false when no valid non-root uid is configured, in which case the caller
// leaves the child as-is (runner-privileged) rather than silently mis-dropping.
func netnsChildIDs() (uid, gid int, ok bool) {
	us := os.Getenv("ZE_TEST_UID")
	if us == "" {
		return 0, 0, false
	}
	u, err := strconv.Atoi(us)
	if err != nil || u <= 0 {
		return 0, 0, false
	}
	g := u
	if gs := os.Getenv("ZE_TEST_GID"); gs != "" {
		if parsed, gerr := strconv.Atoi(gs); gerr == nil && parsed >= 0 {
			g = parsed
		}
	}
	return u, g, true
}

// chownTree recursively chowns root to uid:gid. In netns mode the runner (root,
// under sudo) has already written the per-test tmpfs dir and its config files;
// the ze daemon is dropped to a normal user and must be able to chdir into that
// dir, read its config, and write daemon.ready there. os.MkdirTemp creates the
// dir 0700-root, so without this the dropped ze cannot enter its own workdir.
//
// Lchown changes the link itself. os.Chown follows a symlink, so a link inside
// the tree that points outside it gave the test user the file it pointed at,
// and the runner does this as root under sudo. os.Root confines every name the
// walk produces to the directory opened here, so an entry replaced by a symlink
// while the walk runs cannot move an operation out of the tree either.
func chownTree(root string, uid, gid int) error {
	r, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()

	return fs.WalkDir(r.FS(), ".", func(p string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return r.Lchown(p, uid, gid)
	})
}

// publishDaemonPID publishes a complete daemon identity, which a fixture reads
// to signal the daemon (SIGHUP for a reload). File existence is the fixture's
// barrier: write, close and dropped-user ownership must finish before rename
// makes the file visible. Writing directly to pidPath exposed an empty file
// between creation and the write, even after daemon.ready had appeared.
func publishDaemonPID(pidPath string, pid int, dropped bool, uid, gid int) (err error) {
	staged, err := os.CreateTemp(filepath.Dir(pidPath), ".daemon-pid-*")
	if err != nil {
		return err
	}
	stagedPath := staged.Name()
	defer func() {
		cleanupErr := os.Remove(stagedPath)
		if errors.Is(cleanupErr, os.ErrNotExist) {
			return // A successful rename consumed the staged path.
		}
		err = errors.Join(err, cleanupErr)
	}()
	if _, err := staged.Write(fmt.Appendf(nil, "%d", pid)); err != nil {
		return errors.Join(err, staged.Close())
	}
	if err := staged.Close(); err != nil {
		return err
	}
	if dropped {
		if err := os.Chown(stagedPath, uid, gid); err != nil {
			return err
		}
	}
	return os.Rename(stagedPath, pidPath)
}

// zeRepoRootEnv renders the ZE_REPO_ROOT=<baseDir> environment entry exported
// to every exec'd test process. Shell-script tests use it to locate the source
// tree (the ze binary's own directory is a temp build dir, not <repo>/bin).
func zeRepoRootEnv(baseDir string) string {
	var tb textbuf.Buffer
	return tb.Str("ZE_REPO_ROOT=").Str(baseDir).String()
}

// childEnv is the base environment for every process the runner execs: the
// parent's, plus GOTRACEBACK=all, plus whatever the caller adds.
//
// What this does and does NOT buy, measured rather than assumed:
//
//   - A user-level runtime panic defaults to printing only the panicking
//     goroutine. GOTRACEBACK=all prints every stack, which is what identifies the
//     goroutine racing on the other side of a corrupt buffer. That is the case it
//     buys, and why internal/le/test/stressrepro/actions.go:224 sets it.
//   - A runtime THROW ("fatal error: ...", e.g. the SIGBUS behind
//     test/ospf/ospf-ldp-sync-restore.ci on 2026-07-29) already dumps every
//     goroutine regardless: runtime1.go's gotraceback() forces all=true and
//     level=2 whenever m.throwing is set. Setting the variable changes nothing
//     there. Do not reach for it to explain a "fatal error": if such a crash
//     reaches the failure index without stacks, the loss is in this runner's
//     capture, not in what the child printed.
//
// Cost is zero until something crashes: the variable only changes what the Go
// runtime prints on the way down.
//
// Every command launched from a functional .ci file receives CGO_ENABLED=0
// here. Appending it last prevents an inherited or test-supplied value from
// enabling cgo in nested Go compilations.
//
// The inherited environment loses every variable droppedFromChild names, so a
// run started under `./le --name x` does not refuse its own `le` children, and
// every spelling replacedInChild names gives way to storeTrimOffEntry, so no le
// under test starts the background store trim (storeTrimVariable says why).
//
// Unless inherited or extra already sets ZE_TEST_VPP_SYSTEMD (or ze.test.vpp.systemd),
// childEnv defaults ZE_TEST_VPP_SYSTEMD=off so .ci tests run VPP via direct exec
// rather than probing host systemd, while option=env:var=ZE_TEST_VPP_SYSTEMD:value=on
// still overrides it.
const (
	vppSystemdEnvKey       = "ze_test_vpp_systemd"
	vppSystemdDefaultEntry = "ZE_TEST_VPP_SYSTEMD=off"
)

func isVPPSystemdEntry(entry string) bool {
	name, _, named := strings.Cut(entry, "=")
	if !named {
		return false
	}
	normalized := strings.ReplaceAll(strings.ReplaceAll(name, ".", "_"), "-", "_")
	return strings.EqualFold(normalized, vppSystemdEnvKey)
}

func childEnv(extra ...string) []string {
	inherited := os.Environ()
	hasVPPSystemd := false
	env := make([]string, 0, len(inherited)+len(extra)+4)
	for _, entry := range inherited {
		name, _, _ := strings.Cut(entry, "=")
		if droppedFromChild(name) {
			continue
		}
		if replacedInChild(name) {
			continue
		}
		if isVPPSystemdEntry(entry) {
			hasVPPSystemd = true
		}
		env = append(env, entry)
	}
	if !hasVPPSystemd {
		hasVPPSystemd = slices.ContainsFunc(extra, isVPPSystemdEntry)
	}
	env = append(env, "GOTRACEBACK=all", storeTrimOffEntry)
	if !hasVPPSystemd {
		env = append(env, vppSystemdDefaultEntry)
	}
	env = append(env, extra...)
	return append(env, "CGO_ENABLED=0")
}

// testBudgetEnv publishes the deadline a child actually races, so the child can
// size its own waits inside it instead of picking a constant.
//
// A constant larger than the .ci timeout is a branch that can never run. Every
// one of the 17 callers of run_rs_observer sat under its 30s eor_timeout
// default, so the ZE-OBSERVER-FAIL diagnosis it advertises had never once
// reached anyone (`spec-fixit-test-harness-fail-open-guards`, guard 2).
//
// The value is headroom-SCALED, unlike the input pluginStageStallEnv takes: this
// is the wall-clock the child is measured against, not a budget it must scale
// itself.
//
// The name is written in the underscore spelling, which env.Get reads as the
// same key. dash drops every variable whose name is not a shell identifier, so
// the dot spelling never reached a fixture the runner itself starts through a
// shell, and before the daemon renamed ze keys for its plugin fork
// (env.ShellSafe in startExternal) it never reached a fixture running as a
// plugin either: every WaitBudget there silently answered its fallback
// (measured 2026-09-24 in /proc/<pid>/environ of audit-config-commit's
// observer).
func (r *Runner) testBudgetEnv(testBudget time.Duration) string {
	var tb textbuf.Buffer
	return tb.Str(strings.ReplaceAll(TestBudgetEnv, ".", "_")).Byte('=').
		Str(r.withParallelHeadroom(testBudget).String()).
		String()
}

// parallelFactorEnv publishes the contention factor to a child that enforces a
// deadline inside its own binary. withParallelHeadroom widens the budgets this
// runner measures a child against, and a child racing its own clock never sees
// that widening: `le test mcp` waited a fixed 10s for the daemon's listener and
// failed six tests in one 32-way plugin run for that reason alone.
//
// A factor rather than a duration, because the child owns the value it is
// scaling. Handing it a wall-clock deadline would move the choice of how long a
// readiness wait should be out of the code that knows what it is waiting for.
//
// The name is written in the underscore spelling for the reason testBudgetEnv
// gives: dash drops a name that is not a shell identifier, so a child the
// runner starts through a shell would never see the dot spelling.
func (r *Runner) parallelFactorEnv() string {
	var tb textbuf.Buffer
	return tb.Str(strings.ReplaceAll(ParallelFactorEnv, ".", "_")).Byte('=').Int(int64(r.parallelFactor())).String()
}

// parallelFactor is the multiplier withParallelHeadroom applies:
// ParallelTimeoutHeadroom under concurrent execution, 1 for an isolated serial
// run. An enclosing runner can publish the same factor for concurrent siblings.
// Exposed so COUNT-based budgets (an HTTP readiness poll's retry attempts)
// scale by the same factor as the duration budgets, from one source of truth.
func (r *Runner) parallelFactor() int {
	factor := ChildParallelFactor()
	if r.concurrency > 1 {
		factor = max(factor, ParallelTimeoutHeadroom)
	}
	return factor
}

// withParallelHeadroom widens a resolved per-test timeout by
// ParallelTimeoutHeadroom when this Run executes tests concurrently. Serial
// runs outside an enclosing concurrent run keep the authored value so real
// slowdowns surface quickly. Nested runs retain the larger factor once.
// See ParallelTimeoutHeadroom for rationale.
//
// This applies to the OUTER per-test budget AND to the fixed inner readiness
// gates it used to leave untouched: BOTH daemon.ready waits (background and foreground), the
// await=stderr fence, the per-message `ze bgp decode` fork, and the HTTP
// readiness wait / retry-count / per-request budgets (runner_exec.go,
// await_stderr.go, runner_validate.go). Those gates are what a contended run
// blows first while the widened outer budget still has room -- the flaky-under-load
// class archived in plan/known-failures/RESOLVED.md ("fixed startup deadlines
// fail under CPU oversubscription", resolved 2026-07-25 by this helper).
func (r *Runner) withParallelHeadroom(timeout time.Duration) time.Duration {
	return timeout * time.Duration(r.parallelFactor())
}

// engineStepsForRun returns a copy of steps with each step's timeout widened by
// the parallel headroom. The engine-steps executor runs its per-step polls (an
// establishment wait, a rekey-count poll) inside the spawned daemon against
// these authored timeouts; unlike the outer daemon budget they are not otherwise
// widened, so under contention a poll can expire while the daemon budget is
// still fine. Applying the same headroom keeps two-daemon tests reliable in
// parallel while serial runs (-p 1) stay tight. The original slice is untouched.
func (r *Runner) engineStepsForRun(steps []EngineStep) []EngineStep {
	out := make([]EngineStep, len(steps))
	for i, s := range steps {
		s.Timeout = r.withParallelHeadroom(s.Timeout)
		out[i] = s
	}
	return out
}

// peerDrainGrace bounds the post-run wait for peer processes to exit so their
// captured output is complete. Generous: a check peer that has satisfied its
// expectations exits immediately, so this is only ever paid by a peer that is
// already failing or hung, where the test is red regardless.
const peerDrainGrace = 10 * time.Second

const (
	modeForeground  = "foreground"
	modeBackground  = "background"
	modeStop        = "stop"
	fileCheckFailed = "file_check_failed"
	failParseError  = "parse_error"
)

// Signal names accepted by a cmd=stop directive. Default is SIGKILL: a killed
// responder goes silent (the exact condition IKEv2 liveness detection expects),
// whereas SIGTERM would let the process send a clean protocol teardown and defeat
// the DPD proof. See plan/spec-fixit-runner-kill-background.md (R-1).
const (
	signalKill = "kill"
	signalTerm = "term"
)

// zeReadyFileEnabled reports whether a launched command is a ze daemon whose
// readiness handshake the runner should arm: set ZE_READY_FILE so the daemon
// writes daemon.ready after startup, and track daemon.pid. It is true for a ze
// daemon started either foreground (the default daemon path) or background in a
// suite that polls daemon.pid/daemon.ready. A TmpfsTempDir is required because
// that is where the handshake files live. Non-ze binaries are never armed.
func zeReadyFileEnabled(mode, binName, tmpfsTempDir string) bool {
	if binName != binNameZe || tmpfsTempDir == "" {
		return false
	}
	return mode == modeForeground || mode == modeBackground
}

// lockedBuilder is a mutex-guarded output accumulator.
//
// A .ci test's non-peer client processes, the ze daemon plus every background
// helper, mock server, and observer, all write into ONE stdout and ONE stderr
// accumulator. os/exec spawns a copy
// goroutine per stream per process whenever Cmd.Stdout/Stderr is not an
// *os.File. A bare strings.Builder is not safe for concurrent use: two copy
// goroutines appending at once lose whole lines, so an expect=stderr:pattern=
// that the process really did print fails spuriously under load.
//
// Safe for concurrent use. Deliberately not a syncWriter: syncWriter re-scans
// the whole buffer for its pattern on every Write, which is quadratic for a
// general-purpose accumulator.
type lockedBuilder struct {
	mu        sync.Mutex
	buf       strings.Builder
	truncated bool
}

// truncationMarker is appended, exactly once, the first time an accumulator
// drops output at maxOutputBytes.
//
// The cap must SAY it fired. A silent cap is a guard that neither denies nor
// speaks (ai/rules/evidence.md): a positive `expect=stdout:pattern=`
// whose needle lands past the cap fails over a capture that looks complete, and
// the failure reads as "the daemon never printed it". The runner sets
// every client, so 10 MB is reachable.
const truncationMarker = "\n[le test: output truncated at maxOutputBytes; the capture below this line is incomplete]\n"

// appendCapped stores as much of s as the cap allows and records whether it had
// to drop anything. Caller MUST hold b.mu.
func (b *lockedBuilder) appendCapped(s string) {
	if b.truncated {
		return
	}
	remaining := maxOutputBytes - b.buf.Len()
	if len(s) <= remaining {
		b.buf.WriteString(s) //nolint:errcheck // strings.Builder.WriteString never fails
		return
	}
	if remaining > 0 {
		b.buf.WriteString(s[:remaining]) //nolint:errcheck // strings.Builder.WriteString never fails
	}
	b.buf.WriteString(truncationMarker) //nolint:errcheck // strings.Builder.WriteString never fails
	b.truncated = true
}

// Write appends p, capped at maxOutputBytes so a runaway process cannot exhaust
// memory. It reports the caller's FULL length even when the cap truncates: a
// short count makes os/exec's io.Copy goroutine abort with ErrShortWrite, which
// then kills the child with EPIPE and surfaces as a bogus test failure.
func (b *lockedBuilder) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.appendCapped(string(p))
	return len(p), nil
}

// WriteString appends s under the same lock as Write. It keeps the stdlib
// io.StringWriter signature: a divergent one would shadow the embedded
// strings.Builder's and make io.WriteString / io.MultiWriter silently fall back
// to Write after a failed interface probe.
func (b *lockedBuilder) WriteString(s string) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.appendCapped(s)
	return len(s), nil
}

// String returns everything captured so far.
// mark answers the accumulator's current length, which is where the next byte
// written will land. It is how a command records the start and end of its own
// span (RunCommand.stdoutFrom), and it takes the lock because a background
// process's copy goroutine can be appending while the runner reads it.
func (b *lockedBuilder) mark() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Len()
}

func (b *lockedBuilder) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// syncWriter is an io.Writer that captures output and supports waiting for patterns.
// Used to wait for ze-peer's "listening on" message before starting the client.
type syncWriter struct {
	mu        sync.Mutex
	buf       strings.Builder
	patterns  []string // every one must appear before found is set
	found     bool
	truncated bool
}

// peerListeningPattern is the string ze-peer prints to stdout when ready.
const peerListeningPattern = "listening on"

// newSyncWriter creates a writer that waits for ze-peer's "listening on" output.
func newSyncWriter() *syncWriter {
	return &syncWriter{patterns: []string{peerListeningPattern}}
}

// newSyncWriterPattern creates a writer that waits for caller-supplied
// substrings rather than ze-peer's fixed "listening on" marker. Used by the
// await=stderr:contains= fence to block until a daemon's relayed stderr carries
// every given line (e.g. an external plugin's refuse/warn message, or a reload
// outcome plus the observer lines printed around it). The needles are not
// ordered: a plugin's relayed stderr and the daemon's own writes interleave
// freely, so an order would be a race of its own.
func newSyncWriterPattern(patterns ...string) *syncWriter {
	return &syncWriter{patterns: patterns}
}

// missing returns the needles the captured output does not contain yet, in
// declaration order. The await fence names them when it expires.
func (sw *syncWriter) missing() []string {
	sw.mu.Lock()
	defer sw.mu.Unlock()
	var out []string
	captured := sw.buf.String()
	for _, p := range sw.patterns {
		if !strings.Contains(captured, p) {
			out = append(out, p)
		}
	}
	return out
}

// maxOutputBytes caps captured output to prevent OOM from runaway processes.
const maxOutputBytes = 10 << 20 // 10 MB

// Write captures data and checks for the pattern.
// Output is capped at maxOutputBytes to prevent unbounded memory growth.
func (sw *syncWriter) Write(p []byte) (int, error) {
	sw.mu.Lock()
	defer sw.mu.Unlock()

	// Report the caller's FULL length even when the cap truncates. These writers
	// are driven by os/exec's per-stream io.Copy goroutine, and io.Copy treats a
	// short count as io.ErrShortWrite: it aborts the copy, os/exec closes the
	// pipe read end, the child then gets EPIPE on every later write, and
	// cmd.Wait() surfaces "short write" -- which an expect=exit:code=0 reads as a
	// test failure. Worse, teeDaemonStderr fans stderr through an io.MultiWriter
	// (await_stderr.go), which propagates one leg's ErrShortWrite to the whole
	// daemon stderr stream. The cap must bound memory via the return value never,
	// and announce itself in the buffer instead (see truncationMarker).
	n := len(p)
	if !sw.truncated {
		s := string(p)
		remaining := maxOutputBytes - sw.buf.Len()
		if len(s) <= remaining {
			sw.buf.WriteString(s) //nolint:errcheck // strings.Builder.WriteString never fails
		} else {
			if remaining > 0 {
				sw.buf.WriteString(s[:remaining]) //nolint:errcheck // strings.Builder.WriteString never fails
			}
			sw.buf.WriteString(truncationMarker) //nolint:errcheck // strings.Builder.WriteString never fails
			sw.truncated = true
		}
	}
	if !sw.found {
		sw.found = containsAll(sw.buf.String(), sw.patterns)
	}
	return n, nil
}

// containsAll reports whether captured holds every needle.
func containsAll(captured string, needles []string) bool {
	for _, n := range needles {
		if !strings.Contains(captured, n) {
			return false
		}
	}
	return true
}

// waitFor waits until the pattern is found or context is canceled.
// Returns true if pattern was found, false on timeout/cancel.
func (sw *syncWriter) waitFor(ctx context.Context) bool {
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()

	for {
		sw.mu.Lock()
		found := sw.found
		sw.mu.Unlock()

		if found {
			return true
		}

		select {
		case <-ctx.Done():
			return false
		case <-ticker.C:
		}
	}
}

// String returns all captured output.
func (sw *syncWriter) String() string {
	sw.mu.Lock()
	defer sw.mu.Unlock()
	return sw.buf.String()
}

// peerOutput tracks stdout/stderr for a single ze-peer background process.
// Multi-peer tests create one per ze-peer so each has independent WaitFor
// synchronization and output capture.
type peerOutput struct {
	stdout *syncWriter
	// stderr must be concurrency-safe, not a bare strings.Builder: the
	// peer-never-bound path reads it (runner_exec.go peerBindFailure) while the
	// peer is STILL RUNNING and its os/exec copy goroutine is still appending --
	// only the readiness WaitFor timed out, nothing has Wait()ed the process.
	stderr *lockedBuilder
	proc   *ownedProcess
	// checkMode records whether this peer validates what it receives. Only a
	// check-mode peer reports "successful", so only a check-mode peer may be
	// required to (peer_contract.go failedCheckPeers).
	checkMode bool
	// linger records that a check-mode peer holds its last session open until
	// the daemon closes it (option=linger), so it never ends by itself.
	linger bool
	// label identifies this peer in a failure message. Per-peer attribution is
	// the point of evaluating peers individually, so it has to survive to the
	// verdict rather than be reconstructed from the joined output.
	label string
	// waited records that a verdict consumer has joined this peer. Repeated
	// owner waits are safe, but the drain barrier need not grant another grace.
	waited bool
}

// collectPeerStreams concatenates every peer's capture in process start order,
// returning the joined stdout and the joined stderr separately (the save-output
// path writes them to different files).
//
// A function rather than an inline loop because the await=stderr fence's timeout
// path returns early and must report the same capture the normal tail does;
// duplicating the loop is how the two drift.
func collectPeerStreams(peers []peerOutput) (stdout, stderr string) {
	var out, errOut textbuf.Buffer
	for i := range peers {
		out.Str(peers[i].stdout.String())
		errOut.Str(peers[i].stderr.String())
	}
	return out.String(), errOut.String()
}

// collectPeerOutput is the rec.PeerOutput shape: all peer stdout followed by all
// peer stderr (extractReceivedMessages parses it).
func collectPeerOutput(peers []peerOutput) string {
	stdout, stderr := collectPeerStreams(peers)
	return stdout + stderr
}

// drainPeers waits every launched peer process that has not been waited yet, so
// os/exec's per-stream copy goroutines have finished and combined() returns the
// peer's COMPLETE output.
//
// The verdict reads each check peer's capture, and a peer that is still running
// may not have had its final "successful" line copied out of the pipe. That was
// harmless while any one peer's success carried the whole test; once every check
// peer must report for itself, an undrained capture is a spurious red -- exactly
// the flakiness the per-peer verdict exists to remove.
//
// On grace expiry the remaining peers are stopped and joined before capture is
// read. A grace deadline never transfers ownership to a detached waiter.
func drainPeers(peers []peerOutput, grace time.Duration) {
	timer := time.NewTimer(grace)
	defer timer.Stop()
	expired := false
	for i := range peers {
		if peers[i].proc == nil {
			continue
		}
		if peers[i].waited {
			continue
		}
		if !expired {
			select {
			case <-peers[i].proc.done:
			case <-timer.C:
				expired = true
			}
		}
		if expired {
			terminateGracefully(peers[i].proc)
		}
		_ = peers[i].proc.Wait() //nolint:errcheck // the peer verdict reads its output
		peers[i].waited = true
	}
}

// terminateScaffoldPeers sends SIGTERM to every peer that cannot end itself, so
// the drainPeers barrier below reaps it at once instead of waiting out its grace.
//
// A sink/echo/inject peer is scaffolding: it accepts whatever arrives and loops
// until it is signaled (peer_contract.go hasCheckPeer). Its producer says the same
// thing -- the accept loop of (*Peer).Run in internal/test/peer/peer.go
// `continue`s for every non-check mode, and its only exit is ctx.Done(), which
// returns Result{Success: true}. le test peer maps SIGTERM to that cancel
// (internal/test/cli/cmd_peer.go), so teardown IS such a peer's normal exit.
//
// Without this, the peer is still running when drainPeers starts and the whole
// grace elapses: the exit-code and await=stderr arms of runOrchestrated wait the
// daemon alone, so nothing else ever waits or signals a scaffolding peer. That
// cost every --mode sink or --mode echo test in test/plugin/ a flat peerDrainGrace.
//
// It only signals, so all scaffold peers receive SIGTERM before drainPeers
// joins their owners. A peer the default arm already waited needs no exclusion:
// Signal on a reaped os.Process returns ErrProcessDone and does nothing.
//
// A check-mode peer is left alone. It exits by itself once its expectations are
// met, so signaling one would cut its exchange short and lose the success line
// its verdict is read from (peer_contract.go failedCheckPeers).
func terminateScaffoldPeers(peers []peerOutput) {
	for i := range peers {
		// proc is nil for a peer that was never started as a background process,
		// and for one a cmd=stop step already cleared (runner_exec.go), which is
		// why drainPeers checks it too. It is never non-nil with a nil Process:
		// runOrchestrated assigns it only after Start returned no error.
		if peers[i].checkMode || peers[i].proc == nil {
			continue
		}
		_ = peers[i].proc.cmd.Process.Signal(syscall.SIGTERM)
	}
}

// combined returns this ONE peer's stdout followed by its stderr.
//
// Deliberately per-peer. rec.PeerOutput joins every peer's output, which is fine
// for diagnostics but must never be what a pass/fail decision reads: see
// peer_contract.go failedCheckPeers.
func (p *peerOutput) combined() string {
	return p.stdout.String() + p.stderr.String()
}

// waitReady polls for a readiness file, returning when found or timeout expires.
func waitReady(ctx context.Context, path string, timeout time.Duration) {
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		if _, err := os.Stat(path); err == nil {
			return
		}
		select {
		case <-waitCtx.Done():
			return
		case <-ticker.C:
		}
	}
}

// DaemonConfigArg answers the index in args (the words after `ze`) of the
// operand a ze daemon reads as its configuration, "-" for stdin included, and
// -1 when the invocation starts no daemon (a subcommand such as `config
// validate`). The runner routes a stdin block to the daemon by it, and the
// repository config sweep finds the daemon configs a .ci carries by it.
func DaemonConfigArg(args []string) int {
	explicitStart := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch arg {
		case zeVerbStart:
			if explicitStart {
				return i
			}
			explicitStart = true
			continue
		case "-d", "--debug", "--insecure-web", "--color", "--no-color":
			continue
		case "-f", "--server", "--name", "--token", "--connect-timeout",
			"--managed-server", "--managed-name", "--managed-token", "--managed-connect-timeout",
			flagPlugin, "--pprof", "--chaos-seed", "--chaos-rate", "--bgp-chaos-seed", "--bgp-chaos-rate",
			"--mcp", "--mcp-secret", "--web",
			"--config-file", "--config-dir", "--log", "--log-destination", "--log-source-address", "--log-relay", "--log-color":
			i++
			continue
		}
		if strings.HasPrefix(arg, "--") && strings.Contains(arg, "=") {
			continue
		}

		// The explicit verb owns its next positional operand; a filename
		// does not need a suffix or a directory component to be configuration.
		if explicitStart {
			// Match startConfigPath: value-less flags are not positional
			// operands, including flags the start command itself ignores.
			if arg != "-" {
				if strings.HasPrefix(arg, "-") {
					continue
				}
			}
			return i
		}
		if arg == "-" || strings.HasSuffix(arg, ".conf") || strings.HasSuffix(arg, ".cfg") || strings.HasSuffix(arg, ".yaml") || strings.HasSuffix(arg, ".yml") || strings.HasSuffix(arg, ".json") {
			return i
		}
		if strings.Contains(arg, string(filepath.Separator)) || strings.HasPrefix(arg, ".") {
			return i
		}
		return -1
	}
	return -1
}

// stdinRoute is how a named stdin= block reaches the child process. The zero
// value is unspecified so a route is never taken by an unwritten field.
type stdinRoute int

const (
	stdinRouteUnspecified stdinRoute = iota
	// stdinRoutePipe writes the block to the child's standard input, which is
	// what docs/architecture/testing/ci-format.md says stdin= means.
	stdinRoutePipe
	// stdinRouteDaemonConfig writes the block to a file in the work directory
	// and puts `start <file>` in place of the `-`.
	stdinRouteDaemonConfig
	// stdinRoutePeerFile writes the block to a temporary file and appends its
	// path to argv.
	stdinRoutePeerFile
)

// routeStdinBlock answers how a named stdin= block reaches binName, and, for
// stdinRouteDaemonConfig, the argv index the config file replaces.
//
// A `-` means standard input everywhere in Ze (ai/rules/cli.md), and one place
// is the exception: the `-` that IS a ze daemon's config argument. That daemon
// re-reads its config on SIGHUP, a fixture rewrites it by bare name, a restart
// reuses it and a rollback assertion reads the directory beside it, so the
// block has to be a FILE the child can open twice. DaemonConfigArg is
// the question that separates the two, and it answers on the first non-flag
// token: 0 for `ze -`, 2 for `ze --plugin ./p.run -`, and -1 for every verb
// (`ze config validate -`, `ze bgp decode pcap -`), whose `-` is the cliio
// stdin token and is piped.
//
// The scan used to take the FIRST `-` in argv whatever it meant, so every verb
// form ran against a path the author never wrote. test/ui/bgp-decode-stdin-hex.ci
// failed with `invalid hex: encoding/hex: invalid byte: U+002F '/'`, and
// test/ui/bgp-decode-pcap-stdin.ci passed for a reason it does not assert.
//
// ze-peer takes its expect script as a path argument, and LoadExpectFile opens
// it through cliio, so `-` reads standard input there too
// (internal/test/peer/expect.go). The runner appended a file unconditionally,
// which left a `-` an author wrote as argv[0] of the peer with nothing on
// standard input. ze-peer read an empty expect set and refused to bind with "no
// test data available to test against", a red that names neither the pipe nor
// the `-`. A line that writes `-` now pipes, and a line that writes none keeps
// the appended file.
func routeStdinBlock(binName string, args []string) (stdinRoute, int) {
	switch binName {
	case binNameZe:
		idx := DaemonConfigArg(args)
		if idx >= 0 && args[idx] == "-" {
			return stdinRouteDaemonConfig, idx
		}
		return stdinRoutePipe, -1
	case binNamePeer:
		if slices.Contains(args, "-") {
			return stdinRoutePipe, -1
		}
		return stdinRoutePeerFile, -1
	}
	return stdinRoutePipe, -1
}

func zeDaemonUsesWeb(args []string) bool {
	for _, arg := range args {
		if arg == "--web" || strings.HasPrefix(arg, "--web=") {
			return true
		}
	}
	return false
}

// zeDaemonVerbs are the ze subcommands that start a long-running or blocking
// process (they run until the runner kills them), as opposed to the many
// offline/one-shot subcommands (config, show, bgp decode, format, doctor,
// explain, ...) that run to completion and exit. Config-file and web-server
// invocations (`ze -`, `ze x.conf`, `ze --web 8080 ...`) are also daemons; those
// are detected structurally (DaemonConfigArg / zeDaemonUsesWeb) rather
// than by verb. cli/monitor block on stdin or stream continuously.
// zeVerbStart is the `ze start <config>` verb: it precedes a config path and it
// starts a daemon.
const zeVerbStart = "start"

var zeDaemonVerbs = map[string]bool{
	"hub":       true,
	zeVerbStart: true,
	"cli":       true,
	"monitor":   true,
}

// firstZeSubcommand returns the first non-flag token in a ze argument list (the
// subcommand verb), skipping leading option flags. A bare "-" is the daemon
// "read config from stdin" sentinel, not a verb, so it is treated as a flag and
// produces an empty result. Returns "" when no verb is present.
func firstZeSubcommand(args []string) string {
	for _, arg := range args {
		if arg == "-" || strings.HasPrefix(arg, "-") {
			continue
		}
		return arg
	}
	return ""
}

// isQuickExitZeCommand reports whether a foreground ze invocation is a
// quick-exit (non-daemon) subcommand that must be AWAITED before the next
// command in the same test starts. Two un-awaited quick-exit ze steps in one
// .ci file (e.g. a valid then an invalid `ze config validate -`, or the 14
// `ze pipe ...` steps in pipe-operators) otherwise run concurrently and
// race on the shared client stdout/stderr buffers, so a later step's output
// clobbers (or loses) an earlier step's and the per-test expect=stdout/stderr
// check sees the wrong text.
//
// The classification is by exclusion, so it covers every offline subcommand
// without enumerating them: a foreground ze is quick-exit unless it is a daemon.
// It is a daemon when it carries a config-file argument (DaemonConfigArg
// >= 0: `ze -`, `ze x.conf`, `ze --plugin ... -`), runs a web server
// (zeDaemonUsesWeb: `ze --web 8080 --insecure-web`, with HTTP checks polling
// it), or names an explicit daemon verb (zeDaemonVerbs: hub/start/cli/monitor).
// Daemons are NOT awaited here: they are synchronized via a ze-peer, readiness
// file, or HTTP wait and torn down at the end of the run. Mis-classifying a
// daemon as quick-exit would block the loop forever, so the daemon guards come
// first.
func isQuickExitZeCommand(args []string) bool {
	if DaemonConfigArg(args) >= 0 || zeDaemonUsesWeb(args) {
		return false
	}
	if zeCLIRunsOneCommand(args) {
		return true
	}
	return !zeDaemonVerbs[firstZeSubcommand(args)]
}

// zeCLIStreamingCommand is the first word of every CLI command that streams
// until the connection drops. `monitor` is the whole streaming namespace: every
// prefix handed to pluginserver.RegisterStreamingHandler
// (internal/component/plugin/server/handler.go) starts with it, and runBGP
// (internal/component/cli/client/main.go) routes a -c value that registry
// accepts to cliClient.StreamMonitor.
//
// The word rather than the registry, because the runner classifies an
// invocation of ANOTHER binary. le links a subset of the streaming
// handlers the daemon links -- `monitor interface rate` and
// `monitor traffic stat` are in it, `monitor event` and `monitor vpn ipsec` are
// not -- so pluginserver.StreamingPrefixes() read here would answer about the
// wrong process and would accept `ze cli -c "monitor event"` as quick-exit.
const zeCLIStreamingCommand = "monitor"

// zeCLIRunsOneCommand reports whether a `ze cli` invocation carries a -c that
// sends one command over SSH, prints the answer and exits. Only the
// interactive form blocks on stdin, so the verb alone does not say which shape
// this is.
//
// The runner has to know, because a foreground command it classes as a daemon
// is never awaited: teardown kills the daemon the client is talking to while
// the answer is still in flight, and the assertion then reads an empty buffer.
// That is what `test/policy/policy-interface-list-counters.ci` met, roughly
// 200ms after the client started.
//
// A streaming -c value is refused, because the opposite mistake is the worse
// one: awaitQuickZe does a bare proc.Wait() on the process, so a streaming
// client is only stopped by the test deadline and the step burns the whole
// budget. A -c whose value cannot be read is refused for the same reason.
func zeCLIRunsOneCommand(args []string) bool {
	if firstZeSubcommand(args) != "cli" {
		return false
	}
	command, found := zeCLICommandValue(args)
	if !found {
		return false
	}
	fields := strings.Fields(command)
	if len(fields) == 0 {
		return false
	}
	return fields[0] != zeCLIStreamingCommand
}

// zeCLICommandValue returns the value of the -c flag in a ze argument list.
// Both spellings the standard flag package accepts are read: a separate token
// (`-c "show bgp"`) and an inline one (`-c=show bgp`), each with one dash or
// two. A -c that ends the list carries no value and reports false, and so does
// a list carrying no -c at all.
func zeCLICommandValue(args []string) (string, bool) {
	for i, arg := range args {
		name, value, inline := strings.Cut(arg, "=")
		if name != "-c" && name != "--c" {
			continue
		}
		if inline {
			return value, true
		}
		if i+1 < len(args) {
			return args[i+1], true
		}
		return "", false
	}
	return "", false
}

// forkThread names the OS thread a long-lived .ci child is forked on. The
// kernel sends a child's parent-death signal when the THREAD that forked it
// exits, so the thread decides how long the child may live.
type forkThread uint8

const (
	// forkThreadUnspecified is the zero value, which no start accepts.
	forkThreadUnspecified forkThread = iota
	// forkThreadSpawner forks through plugin.StartChild, whose spawner thread
	// stays locked for the life of the runner. Every start outside netns mode.
	forkThreadSpawner
	// forkThreadLocked forks on the calling goroutine's thread. The caller MUST
	// hold that thread locked until every child it forks is finished: netns
	// mode, where only the test's locked thread is in the test's namespace
	// (enterTestNetns) and its deferred restore runs after each child's finish.
	forkThreadLocked
)

// forkFor answers the start operation for thread. A start that cannot say
// which thread it forks on is refused, because the wrong thread kills the
// child mid-test or leaves it alive after the runner dies.
func forkFor(thread forkThread) (func(*exec.Cmd) error, error) {
	switch thread {
	case forkThreadSpawner:
		return plugin.StartChild, nil
	case forkThreadLocked:
		return (*exec.Cmd).Start, nil
	case forkThreadUnspecified:
		return nil, errors.New("start a .ci child: the fork thread is unspecified")
	}
	return nil, fmt.Errorf("start a .ci child: fork thread %d is not one the runner defines", thread)
}

// startWithETXTBSYRetry starts proc on the thread the caller names, retrying
// on ETXTBSY -- which occurs when a concurrent fork+exec in another test
// goroutine holds a write-open fd to the binary between fork and execve
// (https://go.dev/issue/22315). Only success returns an owned process. The
// caller MUST immediately defer its cleanup before any later operation can fail.
//
// Every attempt is bounded by boundProcessDeadline, so the test's deadline ends
// the whole process tree and Wait returns when it does. Every attempt's child
// also carries the plugin package's fork attributes (forkAttributes): its own
// group and, on Linux, SIGKILL from the kernel when its forking thread dies,
// which is how a child dies with a runner that dies outright.
func startWithETXTBSYRetry(ctx context.Context, binPath string, args []string, proc *exec.Cmd, observe func(*ownedProcess) error, thread forkThread) (*ownedProcess, error) {
	fork, err := forkFor(thread)
	if err != nil {
		return nil, err
	}
	return startWithRetry(ctx, binPath, args, proc, observe, fork)
}

// startWithRetry is startWithETXTBSYRetry with the fork operation passed in,
// so a test can drive the retry branch without racing a real ETXTBSY. Go 1.25+
// marks a Cmd as started even on failure (https://go.dev/issue/77075), so a
// fresh Cmd is created for each retry.
func startWithRetry(ctx context.Context, binPath string, args []string, proc *exec.Cmd, observe func(*ownedProcess) error, fork func(*exec.Cmd) error) (*ownedProcess, error) {
	// The caller's attributes (the netns-mode credential drop, Fix B) are read
	// once, so every attempt builds the same attributes from them: a retry that
	// lost the credential would re-run ze as root, and one that lost the death
	// signal would reopen the orphan leak.
	requested := proc.SysProcAttr
	var startErr error
	var owned *ownedProcess
	for attempt := range 3 {
		if attempt > 0 {
			time.Sleep(10 * time.Millisecond)
			old := proc
			proc = exec.CommandContext(ctx, binPath, args...) //nolint:gosec // test runner
			proc.Env = old.Env
			proc.Dir = old.Dir
			proc.Stdin = old.Stdin
			proc.Stdout = old.Stdout
			proc.Stderr = old.Stderr
		}
		proc.SysProcAttr = forkAttributes(requested)
		owned = boundProcessDeadline(proc)
		owned.observe = observe
		startErr = fork(proc)
		if startErr == nil || !errors.Is(startErr, syscall.ETXTBSY) {
			break
		}
	}
	if startErr != nil {
		return nil, startErr
	}
	go owned.reap()
	return owned, nil
}

// processWaitDelay bounds how long Wait keeps reading a process's output pipes
// after the test deadline kills it, or after it exits. A descendant that
// inherited the pipes holds them open with no end, and Wait then blocks until
// that descendant exits: display-fill-completion.ci, declared at 90s, was
// reported at 588s because its fixture's children outlived the fixture. The
// delay is the teardown grace, so output a clean exit still flushes arrives.
const processWaitDelay = TeardownGraceTimeout

// boundProcessDeadline makes the context deadline end the process TREE, not
// only the process the runner started. The process leads a process group of
// its own, and the context's cancel kills that whole group, so a fixture's
// daemon or a daemon's helper dies with it rather than surviving as an orphan
// that holds ports and the runner's pipes. WaitDelay then bounds Wait against a
// descendant that escaped the group with its own setpgid or setsid.
//
// Normal teardown (terminateGracefully) still signals the process alone, so a
// daemon keeps its chance to stop its children itself.
func boundProcessDeadline(proc *exec.Cmd) *ownedProcess {
	owned := &ownedProcess{cmd: proc, done: make(chan struct{}), groupSignal: syscall.Kill}
	if proc.SysProcAttr == nil {
		proc.SysProcAttr = &syscall.SysProcAttr{}
	}
	proc.SysProcAttr.Setpgid = true
	proc.Cancel = owned.cancel
	proc.WaitDelay = processWaitDelay
	return owned
}

// awaitQuickZe waits for a foreground quick-exit ze command to finish, then
// folds its isolated stdout/stderr into the shared client buffers in start
// order. Because the fold happens only after Wait() returns, sequential
// quick-exit steps never write the shared builders concurrently. It returns the
// command's exit error for the expect=exit check.
// The client accumulators are *lockedBuilder, not *strings.Builder: this merge
// runs on the runner's own goroutine while background processes' os/exec copy
// goroutines are still appending to the same two buffers.
//
// cmd records the span the fold occupies. Marking it HERE rather than at launch
// is what makes a quick command's span exact: its bytes arrive as one
// contiguous block, so a background daemon writing throughout is charged to its
// own span and not to this one.
func awaitQuickZe(cmd *RunCommand, proc *ownedProcess, quickStdout, quickStderr *strings.Builder, clientStdout, clientStderr *lockedBuilder) error {
	waitErr := proc.Wait()
	cmd.stdoutFrom, cmd.stderrFrom = clientStdout.mark(), clientStderr.mark()
	//nolint:errcheck // lockedBuilder.WriteString never returns a non-nil error
	clientStdout.WriteString(quickStdout.String())
	//nolint:errcheck // lockedBuilder.WriteString never returns a non-nil error
	clientStderr.WriteString(quickStderr.String())
	cmd.stdoutTo, cmd.stderrTo = clientStdout.mark(), clientStderr.mark()
	return waitErr
}

// TeardownGraceTimeout is the runner's existing shutdown budget for Ze daemons.
// ServerProcess callers MUST pass their lifecycle's budget explicitly: browser
// cleanup uses this value, while native peer departure retains its shorter grace.
//
// It MUST exceed the shutdown budget the daemon under test declares for itself,
// or the runner kills a shutdown that is still within contract and the test
// measures the runner instead of the product. ze allows itself two sequential
// windows after SIGTERM: the API shutdowns (3s) and then eng.Stop (3s), which
// contains Reactor.cleanup's own 2s per-peer wait (cmd/ze/hub/main.go,
// internal/component/bgp/reactor/reactor.go). Six seconds is therefore lawful,
// and the 2s this held until 2026-09-19 was not.
//
// A kill at 2s skipped the whole session-end defer in peer_run.go: the capture
// terminator, the RFC 6286 identifier claim, the encoding contexts and the
// reported-warning state. Only the capture is asserted anywhere, which is why
// only it was visible, and only intermittently: a healthy shutdown takes 31 to
// 152ms, so the kill lands ahead of it just often enough to look like a flake.
//
// The cost is paid only by a process that genuinely will not exit, and only on
// a failing test.
const TeardownGraceTimeout = 10 * time.Second

// terminateGracefully sends SIGTERM to a process and waits for it to exit.
// If it doesn't exit within TeardownGraceTimeout, it is forcefully killed.
func terminateGracefully(cmd *ownedProcess) {
	_ = cmd.stop() //nolint:errcheck // teardown preserves the caller's assertion result
}

// selfStopShare is the fraction of the daemon's own wall-clock budget that
// terminateAfterSelfExit will wait before it signals. It is a SHARE and not a
// constant for the reason testBudgetEnv gives: a constant unrelated to the
// deadline that kills the process is either unreachable or larger than the run.
// The remainder is what the runner keeps to signal, reap, drain the peers and
// write the report inside the same deadline.
const selfStopShare = 0.5

// selfStopGrace is how long a daemon whose test asks it to stop is given to do
// so, derived from the wall-clock budget that daemon actually races.
func selfStopGrace(budget time.Duration) time.Duration {
	return time.Duration(float64(budget) * selfStopShare)
}

// requestShutdownMarker is the command an observer plugin dispatches to stop the
// daemon it runs inside. A .ci that embeds it is declaring that its daemon ends
// the test itself, which is what terminateAfterSelfExit waits for.
const requestShutdownMarker = "request shutdown"

// tmpfsRequestsDaemonShutdown reports whether any embedded tmpfs file asks the
// daemon to stop. It reads the same tmpfs contents tmpfsHasErrExit does.
func tmpfsRequestsDaemonShutdown(files map[string]tmpfs.File) bool {
	for _, file := range files {
		if bytes.Contains(file.Content, []byte(requestShutdownMarker)) {
			return true
		}
	}
	return false
}

// terminateAfterSelfExit waits up to grace for a daemon to exit on its own, and
// only then falls back to the SIGTERM teardown terminateGracefully performs.
//
// The default arm of runOrchestrated waits the check peers and signals the
// daemon at once. A check peer stops as soon as its LAST expected message
// arrives, so a test whose observer plugin still has work after that message --
// a delivery window to sit out, a state to poll, its own `request shutdown` --
// had the daemon pulled out from under it. The observer's next engine RPC then
// answered nothing, ze_api raised "no response for ze-plugin-engine:
// dispatch-command", and the excepthook turned a teardown the RUNNER ordered
// into a ZE-OBSERVER-FAIL that outranks every other verdict
// (checkObserverSentinel). Six .ci files failed that way with their wire
// expectations already satisfied.
//
// The wait is bounded, so a daemon that does not stop itself still gets the old
// teardown and the test still ends inside its deadline.
func terminateAfterSelfExit(cmd *ownedProcess, grace time.Duration) {
	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case <-cmd.done:
		return
	case <-timer.C:
	}

	terminateGracefully(cmd)
}

// stopNamedBackground executes a cmd=stop step: it looks the named process up in
// namedBg, terminates and reaps it, then removes it from both namedBg and the
// active bgProcs slice so fgProc selection skips it. Its deferred lifetime owner
// remains registered. It returns that owner and the pruned active slice.
// A name that matches no tracked background process
// is a hard error (AC-2, fail-closed): the directive can only ever signal a
// process the runner itself started, never an arbitrary PID.
func stopNamedBackground(cmd *RunCommand, bgProcs []*ownedProcess, namedBg map[string]*ownedProcess) (*ownedProcess, []*ownedProcess, error) {
	proc, ok := namedBg[cmd.Name]
	if !ok {
		return nil, bgProcs, fmt.Errorf("cmd seq=%d: stop names unknown background process %q "+
			"(no cmd=background started with name=%s)", cmd.Seq, cmd.Name, cmd.Name)
	}
	stopBackgroundProcess(proc, cmd.Signal)
	delete(namedBg, cmd.Name)
	for i := range bgProcs {
		if bgProcs[i] == proc {
			bgProcs = append(bgProcs[:i], bgProcs[i+1:]...)
			break
		}
	}
	return proc, bgProcs, nil
}

// stopBackgroundProcess terminates a tracked background process mid-test on
// behalf of a cmd=stop directive, then reaps it so the next step runs against a
// process the OS has actually torn down (AC-1). With signalKill (the default) it
// SIGKILLs the process -- the killed peer goes silent, the condition IKEv2 DPD
// (dead-peer detection) observes. With signalTerm it delegates to
// terminateGracefully (SIGTERM, then SIGKILL after TeardownGraceTimeout) so a test
// wanting a clean stop gets one and the runner never hangs. Errors are ignored
// throughout: the exit status is intentional and the owner caches it for later
// consumers. No second reap occurs during teardown.
func stopBackgroundProcess(cmd *ownedProcess, signal string) {
	if signal == signalTerm {
		terminateGracefully(cmd)
		return
	}
	// Default: SIGKILL. The process cannot flush or send a protocol teardown,
	// which is exactly what the DPD proof requires (a clean DELETE would defeat
	// AC-4). Wait reaps the killed process; it returns fast because the kill has
	// already fired.
	cmd.kill()
	_ = cmd.Wait() //nolint:errcheck // a forced stop intentionally produces a signal exit
}

// resolveOrchestratedTimeout picks the timeout for an orchestrated (cmd=) test.
// Most specific wins: a per-command timeout= on a foreground cmd, then the
// record-level `option=timeout:value=`, then the caller's suggested value
// (baseline-derived, itself capped by the global default).
//
// The record-level option was previously read only on the non-orchestrated path,
// which Run returns from before reaching it. Every test that declared
// `option=timeout:` alongside a `cmd=` directive therefore ran on the global
// default with its declaration silently ignored -- a stated timeout that did
// nothing. An option that is accepted and then discarded is worse than one that
// is rejected, because the .ci file reads as if the budget were set.
func resolveOrchestratedTimeout(suggested time.Duration, recordTimeout string, cmds []*RunCommand) time.Duration {
	timeout := suggested
	if d, err := time.ParseDuration(recordTimeout); recordTimeout != "" && err == nil {
		timeout = d
	}
	for _, cmd := range cmds {
		if cmd.Mode == modeForeground && cmd.Timeout != "" {
			if d, err := time.ParseDuration(cmd.Timeout); err == nil {
				timeout = d
			}
		}
	}
	return timeout
}

// foregroundHelperStopError names why a foreground helper was killed before it
// exited. testCtx is derived from parent, so testCtx being done says only that
// one of the two ended. When parent ended first (the suite's wall-clock budget
// or an interrupt), the test's own timeout did not fire, and blaming it sent a
// reader hunting a hang that was not there.
func foregroundHelperStopError(parent context.Context, seq int, command string, timeout time.Duration) error {
	if parent.Err() != nil {
		return fmt.Errorf("cmd seq=%d (%s): the run ended before this foreground helper exited, "+
			"inside the test's own %s timeout (%w): the suite's wall-clock budget or an interrupt "+
			"stopped it. If the suite budget ran out, lower the suite's slowest tests or set "+
			"ze.suite.timeout.<suite>", seq, command, timeout, context.Cause(parent))
	}
	return fmt.Errorf("cmd seq=%d (%s): foreground helper did not exit within %s; "+
		"a process the test does not wait for is cmd=background", seq, command, timeout)
}
