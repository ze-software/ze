//go:build linux

// Design: docs/architecture/container/runtime.md -- Linux libcontainer second-process shell launcher
// Related: shell.go -- session open and preconditions
// Related: shell_join_linux.go -- namespace join hook registered into libcontainer
// Related: shell_terminal_linux.go -- console socket, PTY master verification, and resize

package container

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/opencontainers/runc/libcontainer"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	shellConsoleTimeout = 5 * time.Second
	shellKillWaitGrace  = 1 * time.Second
)

type linuxShellLauncher struct {
	log *slog.Logger
}

func newShellLauncher(log *slog.Logger) shellLauncher {
	return linuxShellLauncher{log: log}
}

func newHealthProbeLauncher(log *slog.Logger) healthProbeLauncher {
	return linuxShellLauncher{log: log}
}

func (l linuxShellLauncher) start(_ context.Context, spec shellLaunchSpec) (shellProcess, error) {
	ctr, ok := spec.containerHandle.(*libcontainer.Container)
	if !ok {
		return nil, noRuntimeHandleError(spec.container)
	}
	if ctr == nil {
		return nil, noRuntimeHandleError(spec.container)
	}
	env := spec.env
	if spec.wantTTY && spec.term != "" {
		env = setEnvValue(env, "TERM", spec.term)
	}
	proc := &libcontainer.Process{
		Args: spec.argv,
		Env:  env,
		Cwd:  spec.cwd,
		UID:  int(spec.uid),
		GID:  int(spec.gid),
		Init: false,
	}
	if spec.wantTTY {
		return l.startTTY(ctr, proc, spec)
	}
	return l.startPiped(ctr, proc, spec)
}

func noRuntimeHandleError(name string) *opererr.Error {
	return opererr.New(
		"container "+name+" has no active runtime handle",
		"a shell can only enter a container created by the Linux runtime library",
		restartCommand(name),
	)
}

func (l linuxShellLauncher) startTTY(ctr *libcontainer.Container, proc *libcontainer.Process, spec shellLaunchSpec) (shellProcess, error) {
	ln, sockPath, cleanup, err := listenConsoleSocket()
	if err != nil {
		return nil, opererr.Wrap(
			err,
			"container "+spec.container+": cannot prepare console socket",
			"interactive shell sessions require a private Unix socket to receive the terminal descriptor",
			restartCommand(spec.container),
		)
	}
	defer cleanup()

	clientConn, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: sockPath, Net: "unix"})
	if err != nil {
		return nil, opererr.Wrap(
			err,
			"container "+spec.container+": cannot connect console socket",
			"interactive shell sessions require a connected console socket for terminal handoff",
			restartCommand(spec.container),
		)
	}
	consoleFile, err := clientConn.File()
	//nolint:errcheck // closing Go wrapper after duplicating fd into consoleFile
	_ = clientConn.Close()
	if err != nil {
		return nil, opererr.Wrap(
			err,
			"container "+spec.container+": cannot duplicate console socket descriptor",
			"interactive shell sessions pass the console socket descriptor to the container runtime",
			restartCommand(spec.container),
		)
	}
	proc.ConsoleSocket = consoleFile
	if spec.cols >= terminalDimensionMin && spec.cols <= terminalDimensionMax {
		proc.ConsoleWidth = uint16(spec.cols) //nolint:gosec // bounded above to [1, 1000]
	}
	if spec.rows >= terminalDimensionMin && spec.rows <= terminalDimensionMax {
		proc.ConsoleHeight = uint16(spec.rows) //nolint:gosec // bounded above to [1, 1000]
	}

	startErr := ctr.Start(proc)
	//nolint:errcheck // parent closes its copy of console socket immediately after Start
	_ = consoleFile.Close()
	if startErr != nil {
		return nil, opererr.Wrap(
			startErr,
			"container "+spec.container+": shell process did not start",
			"the runtime library could not spawn the second process inside the container",
			restartCommand(spec.container),
		)
	}

	master, recvErr := receiveConsoleMaster(ln, shellConsoleTimeout)
	if recvErr != nil {
		killProcessImmediate(proc)
		_, _ = proc.Wait() //nolint:errcheck // reap rejected process before returning refusal
		return nil, opererr.Wrap(
			recvErr,
			"container "+spec.container+": "+codeTerminalRefused+": refused terminal descriptor",
			"the descriptor received from the container was not a verified PTY master, so the entering process was killed",
			logCommand(spec.container),
		)
	}

	if spec.cols >= terminalDimensionMin && spec.rows >= terminalDimensionMin {
		if resizeErr := resizeTerminal(int(master.Fd()), spec.cols, spec.rows); resizeErr != nil {
			l.log.Warn("container: initial PTY resize failed", "name", spec.container, "error", resizeErr, "code", codeTerminalRefused)
		}
	}

	pid, _ := proc.Pid() //nolint:errcheck // pidfd fallback handles zero pid safely
	lp := &linuxShellProcess{
		log:       l.log,
		proc:      proc,
		processID: pid,
		pidfd:     openPidfd(pid),
		ptyMaster: master,
		stdin:     master,
		onOutput:  spec.onOutput,
		done:      make(chan struct{}),
	}
	lp.startRelay("pty", master)
	return lp, nil
}

func (l linuxShellLauncher) startPiped(ctr *libcontainer.Container, proc *libcontainer.Process, spec shellLaunchSpec) (shellProcess, error) {
	stdinW, stdoutR, stderrR, pid, err := startPipedProcess(ctr, proc, spec.container)
	if err != nil {
		return nil, err
	}
	lp := &linuxShellProcess{
		log:       l.log,
		proc:      proc,
		processID: pid,
		pidfd:     openPidfd(pid),
		stdin:     stdinW,
		stdout:    stdoutR,
		stderr:    stderrR,
		onOutput:  spec.onOutput,
		done:      make(chan struct{}),
	}
	lp.startRelay("stdout", stdoutR)
	lp.startRelay("stderr", stderrR)
	return lp, nil
}

// startPipedProcess attaches fresh stdin, stdout, and stderr OS pipes to proc,
// starts proc inside ctr via the A1 second-process entry (Setsid: true), and
// closes the child pipe ends in the parent.
func startPipedProcess(ctr *libcontainer.Container, proc *libcontainer.Process, containerName string) (stdinW, stdoutR, stderrR *os.File, pid int, err error) {
	stdinR, stdinW, err := os.Pipe()
	if err != nil {
		return nil, nil, nil, 0, opererr.Wrap(err, "container "+containerName+": cannot create stdin pipe", "piped shell sessions require OS pipes", restartCommand(containerName))
	}
	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		closeFiles(stdinR, stdinW)
		return nil, nil, nil, 0, opererr.Wrap(err, "container "+containerName+": cannot create stdout pipe", "piped shell sessions require OS pipes", restartCommand(containerName))
	}
	stderrR, stderrW, err := os.Pipe()
	if err != nil {
		closeFiles(stdinR, stdinW, stdoutR, stdoutW)
		return nil, nil, nil, 0, opererr.Wrap(err, "container "+containerName+": cannot create stderr pipe", "piped shell sessions require OS pipes", restartCommand(containerName))
	}
	proc.Stdin = stdinR
	proc.Stdout = stdoutW
	proc.Stderr = stderrW

	startErr := ctr.Start(proc)
	closeFiles(stdinR, stdoutW, stderrW)
	if startErr != nil {
		closeFiles(stdinW, stdoutR, stderrR)
		return nil, nil, nil, 0, opererr.Wrap(
			startErr,
			"container "+containerName+": shell process did not start",
			"the runtime library could not spawn the second process inside the container",
			restartCommand(containerName),
		)
	}
	pid, _ = proc.Pid() //nolint:errcheck // callers guard pid > 1 before process-group signaling
	return stdinW, stdoutR, stderrR, pid, nil
}

// runHealthProbe runs one bounded non-terminal probe inside ctr using the A1
// second-process entry (startPipedProcess). It closes stdin immediately,
// captures up to healthOutputCapBytes per stream while draining excess bytes,
// kills -pgid on timeout or cancellation, and bounds pipe drain so detached
// grandchildren cannot stall container stop or daemon drain.
func (l linuxShellLauncher) runHealthProbe(ctx context.Context, spec healthProbeSpec) healthProbeResult {
	if len(spec.argv) == 0 {
		return healthProbeResult{err: opererr.New(
			"container "+spec.container+": health-check command is empty",
			"a health-check probe requires an executable name",
			setHealthCheckStatement(spec.container, leafHealthCommand, "\"PROGRAM\""),
		)}
	}
	ctr, ok := spec.containerHandle.(*libcontainer.Container)
	if !ok {
		return healthProbeResult{err: noRuntimeHandleError(spec.container)}
	}
	if ctr == nil {
		return healthProbeResult{err: noRuntimeHandleError(spec.container)}
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return probeContextResult(ctxErr, nil, nil)
	}
	proc := &libcontainer.Process{
		Args: spec.argv,
		Env:  spec.env,
		Cwd:  spec.cwd,
		UID:  int(spec.uid),
		GID:  int(spec.gid),
		Init: false,
	}
	stdinW, stdoutR, stderrR, pid, err := startPipedProcess(ctr, proc, spec.container)
	if err != nil {
		return healthProbeResult{err: err}
	}
	closeFiles(stdinW)
	killFn := func(pgid, initPid int) error {
		killErr := killProcessGroup(pgid, initPid)
		if killErr == nil {
			return nil
		}
		if initPid > 0 {
			if pgid == initPid {
				return killErr
			}
		}
		killProcessImmediate(proc)
		return killErr
	}
	return waitHealthProbe(ctx, proc.Wait, pid, spec.initPid, stdoutR, stderrR, healthDrainGrace, killFn)
}

type probeWaitOutcome struct {
	state *os.ProcessState
	err   error
}

// awaitProbeProcess is the single process-wait bridge goroutine for one health
// probe; it always exits when waitFn returns and writes into a buffered
// channel so it can never block on send.
func awaitProbeProcess(waitFn func() (*os.ProcessState, error), waitCh chan<- probeWaitOutcome) {
	state, err := waitFn()
	waitCh <- probeWaitOutcome{state: state, err: err}
}

// waitHealthProbe drains stdoutR and stderrR into bounded captures, waits for
// waitFn while honoring ctx cancellation, kills -pgid on timeout or cancel,
// and bounds post-exit pipe draining to drainGrace.
func waitHealthProbe(
	ctx context.Context,
	waitFn func() (*os.ProcessState, error),
	pgid, initPid int,
	stdoutR, stderrR *os.File,
	drainGrace time.Duration,
	killFn func(pgid, initPid int) error,
) healthProbeResult {
	outCap := newBoundedCapture(healthOutputCapBytes)
	errCap := newBoundedCapture(healthOutputCapBytes)
	stdoutDone := make(chan struct{})
	stderrDone := make(chan struct{})
	go drainPipeBounded(stdoutR, outCap, stdoutDone)
	go drainPipeBounded(stderrR, errCap, stderrDone)

	waitCh := make(chan probeWaitOutcome, 1)
	go awaitProbeProcess(waitFn, waitCh)

	var res healthProbeResult
	select {
	case outcome := <-waitCh:
		waitHealthRelays(stdoutR, stderrR, stdoutDone, stderrDone, drainGrace)
		res = classifyProbeWait(outcome.state, outcome.err)
	case <-ctx.Done():
		ctxErr := ctx.Err()
		if killFn != nil {
			//nolint:errcheck // best-effort group kill before waiting and bounding pipe drain
			_ = killFn(pgid, initPid)
		}
		<-waitCh
		waitHealthRelays(stdoutR, stderrR, stdoutDone, stderrDone, drainGrace)
		res = probeContextResult(ctxErr, outCap, errCap)
		return res
	}
	res.stdout = outCap.String()
	res.stderr = errCap.String()
	res.stdoutTruncated = outCap.truncated
	res.stderrTruncated = errCap.truncated
	return res
}

func drainPipeBounded(r *os.File, capture *boundedCapture, done chan struct{}) {
	defer close(done)
	if r == nil {
		return
	}
	var buf [healthOutputCapBytes]byte
	for {
		n, err := r.Read(buf[:])
		if n > 0 {
			//nolint:errcheck // boundedCapture.Write never returns an error
			_, _ = capture.Write(buf[:n])
		}
		if err != nil {
			return
		}
	}
}

func waitHealthRelays(stdoutR, stderrR *os.File, stdoutDone, stderrDone <-chan struct{}, drainGrace time.Duration) {
	timer := time.NewTimer(drainGrace)
	defer timer.Stop()
	remaining := 2
	for remaining > 0 {
		select {
		case <-stdoutDone:
			stdoutDone = nil
			remaining--
		case <-stderrDone:
			stderrDone = nil
			remaining--
		case <-timer.C:
			closeFiles(stdoutR, stderrR)
			if stdoutDone != nil {
				<-stdoutDone
			}
			if stderrDone != nil {
				<-stderrDone
			}
			return
		}
	}
	closeFiles(stdoutR, stderrR)
}

func killProcessGroup(pgid, initPid int) error {
	if pgid <= 1 {
		return nil
	}
	if initPid > 0 && pgid == initPid {
		return nil
	}
	err := unix.Kill(-pgid, unix.SIGKILL)
	if errors.Is(err, unix.ESRCH) {
		return nil
	}
	return err
}

func probeContextResult(ctxErr error, outCap, errCap *boundedCapture) healthProbeResult {
	var res healthProbeResult
	if outCap != nil {
		res.stdout = outCap.String()
		res.stdoutTruncated = outCap.truncated
	}
	if errCap != nil {
		res.stderr = errCap.String()
		res.stderrTruncated = errCap.truncated
	}
	if errors.Is(ctxErr, context.DeadlineExceeded) {
		res.timedOut = true
	} else {
		res.canceled = true
	}
	res.err = ctxErr
	return res
}

func classifyProbeWait(state *os.ProcessState, err error) healthProbeResult {
	if state == nil {
		if err != nil {
			return healthProbeResult{err: err}
		}
		zero := 0
		return healthProbeResult{exitStatus: &zero}
	}
	var exitErr *exec.ExitError
	if err != nil && !errors.As(err, &exitErr) {
		return healthProbeResult{err: err}
	}
	ws, ok := state.Sys().(syscall.WaitStatus)
	if ok && ws.Signaled() {
		return healthProbeResult{signaled: true, signal: int(ws.Signal())}
	}
	code := state.ExitCode()
	return healthProbeResult{exitStatus: &code}
}

type linuxShellProcess struct {
	log       *slog.Logger
	proc      *libcontainer.Process
	processID int
	pidfd     int
	ptyMaster *os.File
	stdin     *os.File
	stdout    *os.File
	stderr    *os.File
	onOutput  func(stream string, data []byte) error
	relayWG   sync.WaitGroup
	done      chan struct{}
	closeMu   sync.Mutex
	inClosed  bool
}

func (p *linuxShellProcess) pid() int { return p.processID }

// startRelay starts one session-owned relay goroutine for stream, joined by
// wait() after the child exits and the stream descriptor is closed.
func (p *linuxShellProcess) startRelay(stream string, r *os.File) {
	p.relayWG.Add(1)
	go p.relayLoop(stream, r)
}

func (p *linuxShellProcess) relayLoop(stream string, r *os.File) {
	defer p.relayWG.Done()
	buf := make([]byte, rpc.InteractiveChunkMaxBytes)
	for {
		n, err := r.Read(buf)
		if n > 0 && p.onOutput != nil {
			chunk := make([]byte, n)
			copy(chunk, buf[:n])
			if outErr := p.onOutput(stream, chunk); outErr != nil {
				if p.log != nil {
					p.log.Debug("container: shell output relay stopped", "pid", p.processID, "stream", stream, "error", outErr)
				}
				// Close read end so writers hitting a truncated/closed session
				// receive EPIPE/SIGPIPE instead of blocking until timeout.
				//nolint:errcheck // best-effort unblock of writer on relay stop
				_ = r.Close()
				return
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return
			}
			if errors.Is(err, os.ErrClosed) {
				return
			}
			if errors.Is(err, unix.EIO) {
				return
			}
			if p.log != nil {
				p.log.Debug("container: shell output read ended", "pid", p.processID, "stream", stream, "error", err)
			}
			return
		}
	}
}

func (p *linuxShellProcess) writeInput(data []byte) error {
	p.closeMu.Lock()
	defer p.closeMu.Unlock()
	if p.inClosed {
		return nil
	}
	if p.stdin == nil {
		return nil
	}
	_, err := p.stdin.Write(data)
	return err
}

func (p *linuxShellProcess) closeInput() error {
	p.closeMu.Lock()
	defer p.closeMu.Unlock()
	if p.inClosed {
		return nil
	}
	p.inClosed = true
	if p.ptyMaster != nil {
		// Closing a PTY master would terminate output too; wait for child exit.
		return nil
	}
	if p.stdin == nil {
		return nil
	}
	return p.stdin.Close()
}

func (p *linuxShellProcess) resize(cols, rows int) error {
	if p.ptyMaster == nil {
		return nil
	}
	return resizeTerminal(int(p.ptyMaster.Fd()), cols, rows)
}

func (p *linuxShellProcess) signal(sig string) error {
	sysSig, ok := mapShellSignal(sig)
	if !ok {
		return fmt.Errorf("unsupported shell signal %q", sig)
	}
	return p.sendSignal(sysSig)
}

func (p *linuxShellProcess) sendSignal(sig syscall.Signal) error {
	if p.pidfd >= 0 {
		if err := unix.PidfdSendSignal(p.pidfd, sig, nil, 0); err == nil {
			return nil
		}
	}
	return p.proc.Signal(sig)
}

func (p *linuxShellProcess) terminate(_ string, grace time.Duration) bool {
	if err := p.sendSignal(unix.SIGHUP); err != nil && !errors.Is(err, unix.ESRCH) {
		_ = err // Fall through to wait and SIGKILL check.
	}
	if p.ptyMaster != nil {
		//nolint:errcheck // closing PTY master delivers hang-up to controlling session
		_ = p.ptyMaster.Close()
	}
	if p.waitWithTimeout(grace) {
		return false
	}
	if err := p.sendSignal(unix.SIGKILL); err != nil && !errors.Is(err, unix.ESRCH) {
		_ = err
	}
	return !p.waitWithTimeout(shellKillWaitGrace)
}

func (p *linuxShellProcess) waitWithTimeout(timeout time.Duration) bool {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-p.done:
		return true
	case <-timer.C:
		return false
	}
}

func (p *linuxShellProcess) wait() shellExitResult {
	state, err := p.proc.Wait()
	close(p.done)
	if p.ptyMaster != nil {
		// Give the PTY relay a brief window to drain buffered bytes and hit
		// EIO after child exit; force-close only if a detached grandchild kept
		// the slave open.
		timer := time.AfterFunc(250*time.Millisecond, func() {
			//nolint:errcheck // closing PTY master stops relay if a grandchild holds the slave open
			_ = p.ptyMaster.Close()
		})
		p.relayWG.Wait()
		timer.Stop()
		//nolint:errcheck // ensure PTY master fd is closed on exit
		_ = p.ptyMaster.Close()
	} else {
		p.closeMu.Lock()
		if !p.inClosed && p.stdin != nil {
			p.inClosed = true
			//nolint:errcheck // closing write end on child exit
			_ = p.stdin.Close()
		}
		p.closeMu.Unlock()
		// Drain stdout and stderr pipes to EOF before closing our read ends so
		// bytes written right before exit are never lost.
		p.relayWG.Wait()
		closeFiles(p.stdout, p.stderr)
	}
	if p.pidfd >= 0 {
		//nolint:errcheck // closing pidfd after wait completes
		_ = unix.Close(p.pidfd)
		p.pidfd = -1
	}

	if state == nil {
		if err != nil {
			return shellExitResult{reason: shellEndReasonError}
		}
		status := 0
		return shellExitResult{exitStatus: &status, reason: shellEndReasonExited}
	}
	var exitErr *exec.ExitError
	if err != nil && !errors.As(err, &exitErr) {
		return shellExitResult{reason: shellEndReasonError}
	}
	ws, ok := state.Sys().(syscall.WaitStatus)
	if ok && ws.Signaled() {
		return shellExitResult{signal: signalNameOf(ws.Signal()), reason: shellEndReasonSignaled}
	}
	code := state.ExitCode()
	return shellExitResult{exitStatus: &code, reason: shellEndReasonExited}
}

func openPidfd(pid int) int {
	if pid <= 0 {
		return -1
	}
	fd, err := unix.PidfdOpen(pid, 0)
	if err != nil {
		return -1
	}
	return fd
}

func killProcessImmediate(proc *libcontainer.Process) {
	if pid, err := proc.Pid(); err == nil && pid > 0 {
		if pidfd, openErr := unix.PidfdOpen(pid, 0); openErr == nil {
			//nolint:errcheck // best-effort kill of rejected process
			_ = unix.PidfdSendSignal(pidfd, unix.SIGKILL, nil, 0)
			//nolint:errcheck // close pidfd immediately
			_ = unix.Close(pidfd)
			return
		}
	}
	//nolint:errcheck // best-effort kill of rejected process
	_ = proc.Signal(unix.SIGKILL)
}

func closeFiles(files ...*os.File) {
	for _, f := range files {
		if f != nil {
			//nolint:errcheck // best-effort close during cleanup
			_ = f.Close()
		}
	}
}

func setEnvValue(env []string, key, value string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env)+1)
	replaced := false
	for _, entry := range env {
		if len(entry) >= len(prefix) && entry[:len(prefix)] == prefix {
			out = append(out, prefix+value)
			replaced = true
			continue
		}
		out = append(out, entry)
	}
	if !replaced {
		out = append(out, prefix+value)
	}
	return out
}

const shellSigTerm = "TERM"

func mapShellSignal(name string) (syscall.Signal, bool) {
	switch name {
	case "HUP":
		return unix.SIGHUP, true
	case "INT":
		return unix.SIGINT, true
	case "QUIT":
		return unix.SIGQUIT, true
	case shellSigTerm:
		return unix.SIGTERM, true
	case "KILL":
		return unix.SIGKILL, true
	case "USR1":
		return unix.SIGUSR1, true
	case "USR2":
		return unix.SIGUSR2, true
	case "WINCH":
		return unix.SIGWINCH, true
	case "STOP":
		return unix.SIGSTOP, true
	case "CONT":
		return unix.SIGCONT, true
	default:
		return 0, false
	}
}

func signalNameOf(sig syscall.Signal) string {
	// Only shell-control signals are named; other signals fall back to TERM.
	//exhaustive:ignore
	switch sig {
	case unix.SIGHUP:
		return "HUP"
	case unix.SIGINT:
		return "INT"
	case unix.SIGQUIT:
		return "QUIT"
	case unix.SIGTERM:
		return shellSigTerm
	case unix.SIGKILL:
		return "KILL"
	case unix.SIGUSR1:
		return "USR1"
	case unix.SIGUSR2:
		return "USR2"
	case unix.SIGWINCH:
		return "WINCH"
	case unix.SIGSTOP:
		return "STOP"
	case unix.SIGCONT:
		return "CONT"
	default:
		return shellSigTerm
	}
}

// verifyContainerPTS checks that a running container's own mount namespace
// has devpts mounted at /dev/pts (last mount wins so tmpfs shadowing devpts is
// refused per AC-17) and that /dev/pts is a directory. When initPid <= 0 (unit
// tests without a live process), it falls back to checking rootfs on the host.
func verifyContainerPTS(name, rootfs string, initPid int) error {
	if initPid <= 0 {
		if rootfs == "" {
			return nil
		}
		return verifyPTSDirInRoot(name, rootfs)
	}
	mountInfoPath := "/proc/" + strconv.Itoa(initPid) + "/mountinfo"
	data, err := os.ReadFile(mountInfoPath) //nolint:gosec // fixed /proc/<pid>/mountinfo path for running container init
	if err != nil {
		return opererr.Wrap(
			err,
			"container "+name+": cannot read mount table to verify /dev/pts",
			"interactive terminals require a devpts instance at /dev/pts; the non-terminal form with command still works",
			"ze "+cmdRequestShell+" "+name+" command PROGRAM",
		)
	}
	if !hasDevptsMountAt(string(data), "/dev/pts") {
		return opererr.New(
			"container "+name+" has no devpts mount at /dev/pts",
			"interactive terminals require a devpts instance at /dev/pts; the non-terminal form with command still works",
			"ze "+cmdRequestShell+" "+name+" command PROGRAM",
		)
	}
	ptsPath := "/proc/" + strconv.Itoa(initPid) + "/root/dev/pts"
	info, err := os.Stat(ptsPath)
	if err != nil {
		return opererr.New(
			"container "+name+" is missing its /dev/pts mount directory",
			"interactive terminals require a devpts instance at /dev/pts; the non-terminal form with command still works",
			"ze "+cmdRequestShell+" "+name+" command PROGRAM",
		)
	}
	if !info.IsDir() {
		return opererr.New(
			"container "+name+" /dev/pts is not a directory",
			"interactive terminals require a devpts instance at /dev/pts; the non-terminal form with command still works",
			"ze "+cmdRequestShell+" "+name+" command PROGRAM",
		)
	}
	return nil
}

// hasDevptsMountAt parses Linux /proc/<pid>/mountinfo and reports whether the
// last mount entry at target uses filesystem type devpts.
func hasDevptsMountAt(mountinfo, target string) bool {
	lastFSType := ""
	for line := range strings.SplitSeq(mountinfo, "\n") {
		if line == "" {
			continue
		}
		left, right, ok := strings.Cut(line, " - ")
		if !ok {
			continue
		}
		leftFields := strings.Fields(left)
		if len(leftFields) < 5 {
			continue
		}
		if unescapeMountField(leftFields[4]) != target {
			continue
		}
		rightFields := strings.Fields(right)
		if len(rightFields) == 0 {
			continue
		}
		lastFSType = rightFields[0]
	}
	return lastFSType == mountDeviceDevpts
}

func unescapeMountField(field string) string {
	if !strings.ContainsRune(field, '\\') {
		return field
	}
	replacer := strings.NewReplacer(
		`\040`, " ",
		`\011`, "\t",
		`\012`, "\n",
		`\134`, `\`,
	)
	return replacer.Replace(field)
}
