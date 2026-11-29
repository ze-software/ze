// Design: docs/architecture/testing/interop.md -- ze against a real peer
// Related: l2tp.go -- the first proof built on what this file holds
// Related: vppiface.go -- the second
// Related: daemonbuild.go -- the daemon both of them drive
// Related: gokrazykernel.go -- the kernel gate an appliance proof goes through
// Detail: netns.go -- the namespaces the on-host proofs keep their daemons apart in
//
// Package testdeployment proves ze against software somebody else wrote. Each
// action here starts a real peer daemon in a container, points ze at it, and
// answers whether the protocol did what the RFC says it does. A stub proves
// that ze agrees with ze; only another implementation proves interoperability
// (ai/rules/interop-and-goal-validation.md).
//
// This file holds what every such proof needs and none of what any one of them
// is about: the daemon build, the container, the collector that watches a
// process's output for the lines that decide the verdict, and the stop path
// that leaves no container behind.
//
// Every docker command goes through interoplab.Docker, which labels each
// container with its owner so a run killed before its own removal is reaped by
// the next start or `./le test integration clean`. The proof is still the
// argv that reaches docker: the tests record it through
// interoplab.NewFixtureDocker rather than replacing the wrapper. The non-docker
// processes (the cross-compile, the on-host daemons, QEMU) are reached through
// PATH.
package testdeployment

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
	"github.com/ze-software/ze/internal/test/runner"
)

const (
	goBuildTagsArg         = "-tags"
	tunnelObjectName       = "tunnel"
	reportValueUnspecified = "unspecified"
)

// srcMount is where every proof container holds the checkout.
const srcMount = "/src"

// LogTailLines is how many of a daemon's last output lines a failed run
// reports.
//
// The tail is bounded because the daemon runs with debug logging on: an
// unbounded log would put a whole session's output into a JSON document, and
// the lines that explain a failure are the last ones. 80 is what the Python
// original printed.
const LogTailLines = 80

// pollInterval is how often a wait re-reads what the collector has seen. The
// events being waited for are a listener binding and a tunnel forming, both of
// which take hundreds of milliseconds at least, so a shorter interval would
// only spin.
const pollInterval = 200 * time.Millisecond

// stopGrace retains the native peer's existing opportunity to send its L2TP
// departure before forced teardown. Cancellation uses immediate group Close
// instead; this grace also bounds the watched container clients' stop path.
const stopGrace = 3 * time.Second

// killGrace is how long a killed process gets to be reaped before the run stops
// waiting for it. A process that survives SIGKILL is stuck in the kernel, and
// nothing this tool does will change that.
const killGrace = 2 * time.Second

// needleHits bounds how many lines one needle keeps.
//
// A caller reads the lines behind a needle to find one field in one of them. The
// field is the address a session was given or the interface a session came up
// on. A handful of lines is enough. The bound stops repeated daemon output from
// making this tool hold a whole log.
const needleHits = 32

// collector watches one process's output for the lines that decide a verdict.
// It keeps the lines that carried each needle and a bounded tail of everything
// it saw.
//
// The needles are declared up front rather than searched for later. This lets
// both stores remain bounded. The collector keeps a line that decides the
// verdict when it arrives, so the line need not survive in a buffer until a
// caller asks for it.
//
// Safe for concurrent use.
type collector struct {
	mu   sync.Mutex
	tail []string
	hits map[string][]string
	kept int
	wg   sync.WaitGroup
}

// newCollector answers a collector watching for each needle.
func newCollector(needles ...string) *collector {
	hits := make(map[string][]string, len(needles))
	for _, needle := range needles {
		hits[needle] = nil
	}
	return &collector{hits: hits, tail: make([]string, LogTailLines)}
}

// add records one line: it keeps the line under every needle the line carries,
// and it joins the bounded tail.
func (c *collector) add(line string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	for needle := range c.hits {
		if !strings.Contains(line, needle) || len(c.hits[needle]) >= needleHits {
			continue
		}
		c.hits[needle] = append(c.hits[needle], line)
	}

	c.tail[c.kept%LogTailLines] = line
	c.kept++
}

// saw reports whether any line carried needle. A needle the collector was not
// built to watch is never seen, because nothing kept it.
func (c *collector) saw(needle string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.hits[needle]) > 0
}

// sawAll reports whether every needle has arrived.
func (c *collector) sawAll(needles []string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, needle := range needles {
		if len(c.hits[needle]) == 0 {
			return false
		}
	}
	return true
}

// carrying answers the lines that carried needle, oldest first, with at most
// needleHits lines. It answers no lines for a needle the collector was not built
// to watch or for a needle that never arrived. In both cases, the collector has
// no line to show for the needle.
func (c *collector) carrying(needle string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.hits[needle])
}

// firstSeen answers the first needle out of fatal that has arrived, or the
// empty string when none has.
func (c *collector) firstSeen(fatal []string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, needle := range fatal {
		if len(c.hits[needle]) > 0 {
			return needle
		}
	}
	return ""
}

// tail answers the last lines, oldest first, at most LogTailLines of them.
func (c *collector) tailLines() []string {
	c.mu.Lock()
	defer c.mu.Unlock()

	count := min(c.kept, LogTailLines)
	lines := make([]string, 0, count)
	for i := c.kept - count; i < c.kept; i++ {
		lines = append(lines, c.tail[i%LogTailLines])
	}
	return lines
}

// lineMax bounds one line. A longer one is delivered in pieces rather than
// buffered, so no daemon can make this tool hold an arbitrary amount of memory.
const lineMax = 64 * 1024

// stream starts the goroutine that reads r into the collector, echoing each
// line to progress with prefix in front of it.
//
// The goroutine ends when r reaches its end, which happens when the process
// holding the other end exits. The caller MUST call wait after the process has
// been stopped.
func (c *collector) stream(prefix string, r io.Reader, progress io.Writer) {
	c.wg.Go(func() {
		// ReadSlice rather than a Scanner: a line longer than the buffer
		// arrives in pieces with ErrBufferFull, where a Scanner would end the
		// scan and lose the rest of the stream. Losing a daemon's output
		// because one of its lines was long is the wrong answer for a tool
		// whose job is to report what the daemon said.
		reader := bufio.NewReaderSize(r, lineMax)
		for {
			chunk, err := reader.ReadSlice('\n')
			if line := strings.TrimRight(string(chunk), "\n"); line != "" {
				c.add(line)
				if progress != nil {
					var tb textbuf.Buffer
					io.WriteString(progress, tb.Str(prefix).Str(line).Byte('\n').String()) //nolint:errcheck // progress output
				}
			}
			if err != nil && !errors.Is(err, bufio.ErrBufferFull) {
				return
			}
		}
	})
}

// wait blocks until every stream this collector started has ended. It MUST be
// called after the processes writing to it have been stopped, or it does not
// return.
func (c *collector) wait() { c.wg.Wait() }

// running is one started process, with the goroutine that reaps it and the
// goroutine that reads its output.
//
// stop or stopAwaitingExit MUST be called for every running a caller starts,
// and wait on the collector MUST come after it.
type running struct {
	done   chan struct{}
	read   *os.File
	signal func(syscall.Signal) error
	// command names the process in a stop failure: the container and argv of
	// a watched exec. A native process is named by its owner instead.
	command string
	// owner is nonnil only for a native process started by startWatched.
	// That process MUST be closed through closeNative before collector.wait.
	owner *runner.ServerProcess
	// execErr is written before done closes by the sole watching worker.
	// It MUST be read only after done is closed.
	execErr error
}

// startWatched starts cmd with BOTH its output streams going into seen, and
// answers the handle whose caller MUST defer closeNative before seen.wait.
//
// The pipe is made here rather than by StderrPipe, because an *os.File is
// handed to the child directly: Wait then answers as soon as the child exits,
// rather than waiting for a copy this package would have to drain first.
//
// Standard output joins the same pipe rather than being left unread. A pipe
// nobody reads fills at 64 KB and the child then blocks in write for ever,
// which is a hang the run reports as a timeout on a daemon that was working.
// The Python original left ze's stdout in exactly that state.
func startWatched(cmd *exec.Cmd, prefix string, seen *collector, progress io.Writer) (*running, error) {
	read, write, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd.Stderr = write
	if cmd.Stdout == nil {
		cmd.Stdout = write
	}

	owner, err := runner.StartServerProcess(cmd)
	if err != nil {
		read.Close()  //nolint:errcheck // the start already failed
		write.Close() //nolint:errcheck // the start already failed
		return nil, err
	}
	// The child holds its own descriptor now. Closing the parent's copy is
	// what lets the reader see the end of the stream when the child exits.
	write.Close() //nolint:errcheck // the child holds the other end

	seen.stream(prefix, read, progress)

	proc := &running{
		done: make(chan struct{}), read: read, owner: owner,
	}
	go proc.watchNative()

	return proc, nil
}

// watchNative observes the shared owner's sole reaper. It never calls Cmd.Wait.
func (r *running) watchNative() {
	defer close(r.done)
	r.execErr = r.owner.Wait()
}

// closeNative MUST be called after startWatched and before collector.wait.
// It joins the owned group immediately, including descendants whose parent
// already exited, and returns cleanup failures rather than inventing a verdict.
func (r *running) closeNative() error {
	return errors.Join(r.owner.Close(), r.closeNativeOutput())
}

// stopNative preserves peer-first protocol teardown's existing grace. xl2tpd's
// death_handler exits 1 after sending its departure, so only this deliberate
// peer stop permits that status. Cancellation MUST use closeNative instead.
func (r *running) stopNative() error {
	return errors.Join(r.owner.Stop(syscall.SIGTERM, stopGrace, 1), r.closeNativeOutput())
}

func (r *running) closeNativeOutput() error {
	<-r.done
	err := r.read.Close()
	if errors.Is(err, os.ErrClosed) {
		return nil
	}
	return err
}

// exited reports whether the process has ended.
func (r *running) exited() bool {
	select {
	case <-r.done:
		return true
	default:
		return false
	}
}

// stop ends the process with the default graces and releases the pipe. It is
// safe to call for one that has already exited. A process that outlived both
// graces is logged at WARN: a proof whose next step needs the process gone
// calls stopAwaitingExit and fails on the answer instead.
func (r *running) stop() {
	if err := r.stopAwaitingExit(stopGrace, killGrace); err != nil {
		slog.Warn("proof process stop failed", "error", err)
	}
}

// errProcessKilled and errProcessSurvived name the two ways a stop can fail
// to see a clean exit, so a caller and a test can tell them apart.
var (
	errProcessKilled   = errors.New("did not exit on SIGTERM and was killed")
	errProcessSurvived = errors.New("did not exit on SIGTERM or SIGKILL")
)

// stopAwaitingExit signals SIGTERM, waits up to termWait for the process to
// exit, then signals SIGKILL and waits up to killWait. It answers nil only when
// the process exited on SIGTERM (or had already exited). A process SIGKILL
// ended answers errProcessKilled: its own stop did not finish. A process still
// running after both waits answers errProcessSurvived; it can still hold what
// it opened (a SIGKILL stays pending while the process sits in an
// uninterruptible disk sync), so the caller MUST NOT start anything that needs
// those resources.
//
// It releases the pipe either way, so the collector's wait returns. For a
// native process it closes the owned group instead, which waits for the exit.
func (r *running) stopAwaitingExit(termWait, killWait time.Duration) error {
	if r.owner != nil {
		return r.closeNative()
	}
	defer r.read.Close() //nolint:errcheck // the stream is finished either way

	if r.exited() {
		return nil
	}
	r.signal(syscall.SIGTERM) //nolint:errcheck // a process the signal does not reach is killed below
	if r.awaitExit(termWait) {
		return nil
	}

	r.signal(syscall.SIGKILL) //nolint:errcheck // the wait below judges whether it reached the process
	if r.awaitExit(killWait) {
		return fmt.Errorf("process %s %w after %s", r.command, errProcessKilled, termWait)
	}
	return fmt.Errorf("process %s %w within %s", r.command, errProcessSurvived, termWait+killWait)
}

// killAwaitingExit signals SIGKILL directly and waits up to killWait for the
// process to exit, releasing its pipe either way. Scenarios that prove
// stale-state recovery across an abrupt daemon crash use this so graceful
// plugin shutdown does not withdraw the route before exit.
func (r *running) killAwaitingExit(killWait time.Duration) error {
	if r.owner != nil {
		return r.closeNative()
	}
	defer r.read.Close() //nolint:errcheck // the stream is finished either way

	if r.exited() {
		return nil
	}
	r.signal(syscall.SIGKILL) //nolint:errcheck // the wait below judges whether it reached the process
	if r.awaitExit(killWait) {
		return nil
	}
	return fmt.Errorf("process %s %w within %s", r.command, errProcessSurvived, killWait)
}

// awaitExit answers whether the process exited within wait.
func (r *running) awaitExit(wait time.Duration) bool {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-r.done:
		return true
	case <-timer.C:
		return false
	}
}

// await waits for seen to report needle, and answers whether it arrived.
//
// It gives up early when the process being watched has exited, because nothing
// more will be written after that, and a run that waited out the whole deadline
// on a dead daemon reports the timeout rather than the crash.
func await(seen *collector, needle string, proc *running, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if seen.saw(needle) {
			return true
		}
		if proc.exited() {
			// One last read: the process can exit between the two checks
			// above, with the line already delivered.
			return seen.saw(needle)
		}
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(pollInterval)
	}
}

// errFatalLine is what a wait answers when the daemon reported a failure it
// cannot come back from. The needle that arrived is in the message, because the
// needle IS the diagnosis: each one names a step of the path that refused.
type errFatalLine struct{ needle string }

// Error answers the sentence the Python originals printed, word for word.
func (e errFatalLine) Error() string {
	var tb textbuf.Buffer
	return tb.Str("ze reported fatal failure: ").Str(e.needle).String()
}

// awaitAll waits for every needle in wanted. It stops early when any needle in
// fatal arrives or when the process under observation exits.
//
// On every pass, awaitAll reads the fatal set BEFORE the wanted set. A run whose
// daemon reports both in one burst therefore reports failure rather than
// success. The Python original uses this order. The order matters because the
// line that ends a session and the line that reports one arrive within
// milliseconds of each other.
func awaitAll(seen *collector, wanted, fatal []string, proc *running, timeout time.Duration) (bool, error) {
	deadline := time.Now().Add(timeout)
	for {
		if needle := seen.firstSeen(fatal); needle != "" {
			return false, errFatalLine{needle: needle}
		}
		if seen.sawAll(wanted) {
			return true, nil
		}
		if proc.exited() {
			// One last read: the process can exit between the checks above,
			// with the deciding line already delivered.
			if needle := seen.firstSeen(fatal); needle != "" {
				return false, errFatalLine{needle: needle}
			}
			return seen.sawAll(wanted), nil
		}
		if !time.Now().Before(deadline) {
			return false, nil
		}
		time.Sleep(pollInterval)
	}
}

// look reports every named command that is not on PATH, as one error naming the
// first of them. Checking all before using any means an operator missing two
// learns about the first in one run rather than after a build.
func look(names ...string) error {
	for _, name := range names {
		if _, err := exec.LookPath(name); err != nil {
			var tb textbuf.Buffer
			return errors.New(tb.Str("missing required command: ").Str(name).String())
		}
	}
	return nil
}

// deploymentPullTimeout bounds a proof's peer image pull: a VPP or xl2tpd
// image runs to gigabytes, longer than the wrapper's default allows on a slow
// link.
const deploymentPullTimeout = 15 * time.Minute

// ensureImage pulls image when the local daemon does not already hold it.
//
// The inspect comes first so that a run on a machine with no network still
// works once the image is cached, which is what makes these proofs runnable on
// a laptop. An inspect that cannot answer is an error rather than a reason to
// pull: a daemon that does not answer would only fail the pull too.
func ensureImage(ctx context.Context, docker *interoplab.Docker, image string, progress io.Writer) error {
	present, err := docker.ImagePresent(ctx, image)
	if err != nil {
		return err
	}
	if present {
		return nil
	}
	if progress != nil {
		var tb textbuf.Buffer
		io.WriteString(progress, tb.Str("pulling ").Str(image).Str("...\n").String()) //nolint:errcheck // progress output
	}
	return docker.Pull(ctx, image, deploymentPullTimeout)
}

// startProofContainer starts the proof's container detached, and answers the
// removal the caller MUST defer whenever docker may have created it. That
// includes a start that failed: `docker create` makes the container before
// `docker start` runs it, so a start refused by the daemon (a device the host lacks) or
// a client a SIGINT canceled can leave a created container behind. It
// answers nil only when docker cannot have created one: the spec did not
// render, or the daemon refused the name as taken by another container.
func startProofContainer(ctx context.Context, docker *interoplab.Docker, spec interoplab.DetachedContainer) (func() string, error) {
	err := docker.RunDetached(ctx, spec)
	if !interoplab.ContainerMayExist(err) {
		return nil, err
	}
	return func() string { return removeContainer(ctx, docker, spec.Name) }, err
}

// cleanupCommand is what an operator runs to remove a proof container this
// run could not remove.
const cleanupCommand = "./le test integration clean"

// removeContainer takes the proof's container down on a context the run's
// cancellation does not reach, so a SIGINT still removes it. Its error is
// answered as text for the report's container-removal field: the run's own
// verdict stays what the caller reads first, and a container left behind is
// named rather than discarded. The text ends with the cleanup command once:
// an error that already names it (interoplab.RemovalNamesCleanup) is answered
// as it is.
func removeContainer(ctx context.Context, docker *interoplab.Docker, name string) string {
	err := docker.RemoveContainer(context.WithoutCancel(ctx), name)
	if err == nil {
		return ""
	}
	if interoplab.RemovalNamesCleanup(err) {
		return err.Error()
	}
	var tb textbuf.Buffer
	return tb.Err(err).Str(". Fix: run `").Str(cleanupCommand).Str("`").String()
}

// watchedExecTimeout bounds a daemon exec a proof watches. The proof's own
// waits end it long before this; the bound only caps a client nobody stopped.
const watchedExecTimeout = 30 * time.Minute

// startWatchedExec runs spec inside a container with BOTH its output streams
// going into seen, and answers the handle the caller stops. Stopping it
// cancels the docker client; the command inside the container ends when it
// exits or its container is removed, which is why a proof that must see the
// command itself stop replaces signal (vppevidence.go).
func startWatchedExec(ctx context.Context, docker *interoplab.Docker, spec interoplab.ContainerExec,
	prefix string, seen *collector, progress io.Writer,
) (*running, error) {
	read, write, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	spec.Stdout = write
	spec.Stderr = write
	if spec.Timeout <= 0 {
		spec.Timeout = watchedExecTimeout
	}
	execCtx, cancel := context.WithCancel(ctx)
	proc := &running{
		done: make(chan struct{}), read: read,
		signal:  func(syscall.Signal) error { cancel(); return nil },
		command: spec.Container + ": " + strings.Join(spec.Command, " "),
	}
	seen.stream(prefix, read, progress)
	go proc.execUntilDone(execCtx, cancel, docker, spec, write)
	return proc, nil
}

// execUntilDone is the goroutine one watched exec runs in. Closing write after
// the client exits is what lets the collector see the end of the stream; the
// outcome is kept for a caller that judges the command's own exit.
func (r *running) execUntilDone(ctx context.Context, cancel context.CancelFunc,
	docker *interoplab.Docker, spec interoplab.ContainerExec, write *os.File,
) {
	defer close(r.done)
	defer cancel()
	defer write.Close() //nolint:errcheck // the stream is finished either way

	_, r.execErr = docker.ExecAttached(ctx, spec)
}

// scratchDir answers a fresh directory under the tree for one run's files, and
// the tree-relative parent it was made in.
//
// It lives under the checkout rather than in the system temporary directory
// because it is bind-mounted into a container, and a Docker daemon in a VM --
// which is every macOS install -- shares the checkout and nothing else.
func scratchDir(tree, prefix string) (string, error) {
	parent := filepath.Join(tree, "tmp", "evidence")
	if err := os.MkdirAll(parent, 0o750); err != nil {
		return "", err
	}
	return os.MkdirTemp(parent, prefix)
}
