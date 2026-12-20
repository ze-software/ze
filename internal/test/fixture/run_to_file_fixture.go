// Design: docs/functional-tests.md -- process orchestration, a step whose output goes to a file
// Related: register_run_to_file.go -- the registration of this runner

package fixture

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
)

const (
	runToFileUsage = "usage: runner/run-to-file [stdout <file>] [stderr <file>] [status <file>] run <argv...>"
	// runToFileRun is the word that ends the file names: what follows is argv.
	runToFileRun = "run"
	// signaledStatusBase is added to the signal number that ended a process
	// with no exit status of its own, as a shell reports it.
	signaledStatusBase = 128
)

// runToFileCall is one parsed command line: the program to run and the file
// each result goes to. An empty file name means that result goes to no file.
type runToFileCall struct {
	stdout string
	stderr string
	status string
	argv   []string
}

// target answers the field a keyword fills, or nil for a word that is no keyword.
func (c *runToFileCall) target(keyword string) *string {
	switch keyword {
	case "stdout":
		return &c.stdout
	case "stderr":
		return &c.stderr
	case wordStatus:
		return &c.status
	default: // an author can write any word
		return nil
	}
}

// parseRunToFile reads the words after the fixture's name. Everything after
// `run` is the child's argv, unread.
func parseRunToFile(args []string) (runToFileCall, error) {
	var call runToFileCall
	named := make(map[string]string)
	rest := args
	for len(rest) > 1 && rest[0] != runToFileRun {
		keyword, file := rest[0], rest[1]
		target := call.target(keyword)
		if target == nil {
			return runToFileCall{}, fmt.Errorf("unknown word %q; %s", keyword, runToFileUsage)
		}
		if *target != "" {
			return runToFileCall{}, fmt.Errorf("%s is given twice; %s", keyword, runToFileUsage)
		}
		if file == "" {
			return runToFileCall{}, fmt.Errorf("%s names no file; %s", keyword, runToFileUsage)
		}
		path := filepath.Clean(file)
		if other, taken := named[path]; taken {
			return runToFileCall{}, fmt.Errorf("%s and %s both name %s: give each its own file; %s", other, keyword, path, runToFileUsage)
		}
		named[path] = keyword
		*target = file
		rest = rest[2:]
	}
	if len(rest) < 2 {
		return runToFileCall{}, errors.New("no program to run; " + runToFileUsage)
	}
	call.argv = rest[1:]
	return call, nil
}

// teeStream copies what the child writes to a file and to this process's stream
// of the same name. It keeps its first write error, because the child's own
// nonzero status hides a copy error from exec.Cmd.Wait, and a capture that lost
// octets would let a check for an absent text pass.
type teeStream struct {
	file   *os.File
	stream io.Writer
	err    error
}

func (t *teeStream) Write(p []byte) (int, error) {
	if _, err := t.file.Write(p); err != nil {
		t.err = err
		return 0, err
	}
	if _, err := t.stream.Write(p); err != nil {
		t.err = err
		return 0, err
	}
	return len(p), nil
}

// finish closes the file and answers the first error of the capture. A nil tee
// is a stream no file was asked for, and it has nothing to finish.
func (t *teeStream) finish() error {
	if t == nil {
		return nil
	}
	return errors.Join(t.err, t.file.Close())
}

// captureStream answers the writer the child's stream goes to, and the tee to
// finish once the child ended. With no file the child writes to stream itself
// and the tee is nil.
func captureStream(path string, stream io.Writer) (io.Writer, *teeStream, error) {
	if path == "" {
		return stream, nil, nil
	}
	file, err := os.Create(path) //nolint:gosec // the .ci names a file of its own work directory
	if err != nil {
		return nil, nil, fmt.Errorf("create the capture file: %w", err)
	}
	tee := &teeStream{file: file, stream: stream}
	return tee, tee, nil
}

// runToFile starts call.argv, waits for its end and answers the status to exit
// with. The end of ctx sends the child SIGTERM and the wait goes on, so a daemon
// under a cmd=stop step drains before this process ends. This wait has no bound
// of its own: the runner kills the whole process group when its stop grace or
// the test's deadline ends.
//
// With a capture file the child writes to a pipe, and the wait lasts until every
// holder of that pipe closed it. A grandchild that keeps the stream open after
// the child ended therefore holds the step until the test's deadline, where a
// shell redirection returns at the child's end.
func runToFile(ctx context.Context, call runToFileCall, stdout, stderr io.Writer) (int, error) {
	childStdout, stdoutTee, err := captureStream(call.stdout, stdout)
	if err != nil {
		return 0, err
	}
	childStderr, stderrTee, err := captureStream(call.stderr, stderr)
	if err != nil {
		return 0, errors.Join(err, stdoutTee.finish())
	}
	command := exec.CommandContext(ctx, call.argv[0], call.argv[1:]...) //nolint:gosec // the .ci chooses the program and its arguments
	command.Stdin = os.Stdin
	command.Stdout, command.Stderr = childStdout, childStderr
	command.Cancel = func() error { return command.Process.Signal(syscall.SIGTERM) }

	runErr := command.Run()
	if err := errors.Join(stdoutTee.finish(), stderrTee.finish()); err != nil {
		return 0, fmt.Errorf("capture the output of %q: %w", call.argv[0], err)
	}
	status, err := childStatus(ctx, command.ProcessState, runErr)
	if err != nil {
		return 0, fmt.Errorf("run %q: %w", call.argv[0], err)
	}
	if call.status == "" {
		return status, nil
	}
	if err := busWriteAtomicFile(call.status, strconv.Itoa(status)+"\n"); err != nil {
		return 0, err
	}
	return status, nil
}

// childStatus answers the status of a child that ended, and an error for one
// that never started or whose end could not be read.
func childStatus(ctx context.Context, state *os.ProcessState, runErr error) (int, error) {
	if state == nil {
		return 0, fmt.Errorf("the program did not start: %w", runErr)
	}
	if runErr != nil {
		if !childEnded(ctx, runErr) {
			return 0, runErr
		}
	}
	if code := state.ExitCode(); code >= 0 {
		return code, nil
	}
	wait, ok := state.Sys().(syscall.WaitStatus)
	if !ok {
		return 0, fmt.Errorf("the program ended with an unreadable status: %s", state)
	}
	if !wait.Signaled() {
		return 0, fmt.Errorf("the program ended with neither a status nor a signal: %s", state)
	}
	return signaledStatusBase + int(wait.Signal()), nil
}

// childEnded reports whether runErr says only how the child ended. A child that
// exits zero after the SIGTERM the context's end sent it makes exec.Cmd answer
// the context's own error, which says nothing against the child.
func childEnded(ctx context.Context, runErr error) bool {
	if _, exited := errors.AsType[*exec.ExitError](runErr); exited {
		return true
	}
	cause := ctx.Err()
	if cause == nil {
		return false
	}
	return errors.Is(runErr, cause)
}

// runToFileDriver implements `le test fixture runner/run-to-file`. Like
// runner/helper-command-exit it supplies output and a status, not a verdict, so
// a nonzero child status ends the process: returning an error would print
// ZE-OBSERVER-FAIL and replace the status with 1.
func runToFileDriver(ctx context.Context, args []string) error {
	call, err := parseRunToFile(args)
	if err != nil {
		return err
	}
	status, err := runToFile(ctx, call, os.Stdout, os.Stderr)
	if err != nil {
		return err
	}
	if status == 0 {
		return nil
	}
	os.Exit(status)
	return nil
}
