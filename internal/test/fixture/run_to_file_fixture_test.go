package fixture

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestParseRunToFile pins the command line of runner/run-to-file.
//
// VALIDATES: the three file words in any order, argv untouched after `run`
// (a second `run` and a file word included).
// PREVENTS: two streams written over each other in one file, and a misspelled
// word read as the program to start.
func TestParseRunToFile(t *testing.T) {
	accepted := []struct {
		name string
		args []string
		want runToFileCall
	}{
		{"no file", []string{"run", "ze"}, runToFileCall{argv: []string{"ze"}}},
		{
			"every file",
			[]string{"status", "s", "stderr", "e", "stdout", "o", "run", "ze", "start", "x.conf"},
			runToFileCall{stdout: "o", stderr: "e", status: "s", argv: []string{"ze", "start", "x.conf"}},
		},
		{
			"argv is not read",
			[]string{"stdout", "o", "run", "env", "stderr", "run"},
			runToFileCall{stdout: "o", argv: []string{"env", "stderr", "run"}},
		},
	}
	for _, tc := range accepted {
		t.Run(tc.name, func(t *testing.T) {
			call, err := parseRunToFile(tc.args)
			require.NoError(t, err)
			assert.Equal(t, tc.want, call)
		})
	}
	refused := []struct {
		name  string
		args  []string
		cause string
	}{
		{"nothing", nil, "no program to run"},
		{"no argv", []string{"stdout", "o", "run"}, "no program to run"},
		{"no run", []string{"stdout", "o"}, "no program to run"},
		{"unknown word", []string{"output", "o", "run", "ze"}, `unknown word "output"`},
		{"twice", []string{"stdout", "a", "stdout", "b", "run", "ze"}, "stdout is given twice"},
		{"empty name", []string{"stdout", "", "run", "ze"}, "stdout names no file"},
		{"one file for two", []string{"stdout", "a", "stderr", "./a", "run", "ze"}, "stdout and stderr both name a"},
	}
	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseRunToFile(tc.args)
			require.ErrorContains(t, err, tc.cause)
			assert.ErrorContains(t, err, "usage: runner/run-to-file")
		})
	}
}

// readRunFile answers the content of one file a run wrote.
func readRunFile(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path) //nolint:gosec // the test chose the path under its own temp dir
	require.NoError(t, err)
	return string(content)
}

// TestRunToFile runs real children and reads what each left behind.
//
// VALIDATES: each stream reaches its own file and its own stream, the status is
// the child's, and the status file holds it.
// PREVENTS: the two streams crossed, a nonzero status lost, a child a signal
// ended reported as a status it never gave, and a program that never started
// read as one that ended.
func TestRunToFile(t *testing.T) {
	t.Run("streams and status", func(t *testing.T) {
		dir := t.TempDir()
		call := runToFileCall{
			stdout: filepath.Join(dir, "out"), stderr: filepath.Join(dir, "err"), status: filepath.Join(dir, "status"),
			argv: []string{"sh", "-c", "echo to-stdout; echo to-stderr >&2; exit 7"},
		}
		var stdout, stderr bytes.Buffer
		status, err := runToFile(t.Context(), call, &stdout, &stderr)
		require.NoError(t, err)
		assert.Equal(t, 7, status)
		assert.Equal(t, "to-stdout\n", stdout.String())
		assert.Equal(t, "to-stderr\n", stderr.String())
		assert.Equal(t, "to-stdout\n", readRunFile(t, call.stdout))
		assert.Equal(t, "to-stderr\n", readRunFile(t, call.stderr))
		assert.Equal(t, "7\n", readRunFile(t, call.status))
	})
	t.Run("ended by a signal", func(t *testing.T) {
		call := runToFileCall{status: filepath.Join(t.TempDir(), "status"), argv: []string{"sh", "-c", "kill -KILL $$"}}
		status, err := runToFile(t.Context(), call, &bytes.Buffer{}, &bytes.Buffer{})
		require.NoError(t, err)
		assert.Equal(t, 137, status)
		assert.Equal(t, "137\n", readRunFile(t, call.status))
	})
	t.Run("never started", func(t *testing.T) {
		call := runToFileCall{status: filepath.Join(t.TempDir(), "status"), argv: []string{"./no-such-program"}}
		_, err := runToFile(t.Context(), call, &bytes.Buffer{}, &bytes.Buffer{})
		require.ErrorContains(t, err, "the program did not start")
		assert.NoFileExists(t, call.status, "a program that never ran has no status")
	})
	t.Run("capture file cannot be made", func(t *testing.T) {
		dir := t.TempDir()
		marker := filepath.Join(dir, "started")
		call := runToFileCall{
			stdout: filepath.Join(dir, "out"), stderr: filepath.Join(dir, "absent", "err"),
			argv: []string{"touch", marker},
		}
		_, err := runToFile(t.Context(), call, &bytes.Buffer{}, &bytes.Buffer{})
		require.ErrorContains(t, err, "create the capture file")
		assert.NoFileExists(t, marker, "the program must not run uncaptured")
	})
}

// refusingWriter is a stream that takes nothing.
type refusingWriter struct{}

func (refusingWriter) Write([]byte) (int, error) { return 0, errors.New("the stream is gone") }

// TestRunToFileReportsALostCapture proves a capture that lost octets is an
// error even when the child failed too, which is when exec.Cmd.Wait answers the
// child's status alone.
//
// PREVENTS: expect=file:...:not-contains= passing over a file that never
// received the forbidden text.
// MUTATION: drop the teeStream.err assignment and this answers status 3.
func TestRunToFileReportsALostCapture(t *testing.T) {
	call := runToFileCall{
		stdout: filepath.Join(t.TempDir(), "out"), status: filepath.Join(t.TempDir(), "status"),
		argv: []string{"sh", "-c", "echo text; exit 3"},
	}
	_, err := runToFile(t.Context(), call, refusingWriter{}, &bytes.Buffer{})
	require.ErrorContains(t, err, "the stream is gone")
	assert.NoFileExists(t, call.status)
}

// TestRunToFileLetsTheChildDrain proves what a cmd=stop step relies on: the end
// of the context reaches the child as SIGTERM, and the run goes on until the
// child's own end.
//
// VALIDATES: output is in the file while the child runs; the text written after
// the signal is captured; a clean stop is status 0, not the context's error.
// PREVENTS: a daemon killed in the middle of its drain, and its last lines lost.
func TestRunToFileLetsTheChildDrain(t *testing.T) {
	for name, want := range map[string]int{"0": 0, "5": 5} {
		t.Run("exit "+name, func(t *testing.T) {
			call := runToFileCall{
				stdout: filepath.Join(t.TempDir(), "out"),
				argv:   []string{"sh", "-c", "trap 'echo drained; exit " + name + "' TERM; echo ready; while :; do sleep 0.05; done"},
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			type result struct {
				status int
				err    error
			}
			done := make(chan result, 1)
			go func() {
				status, err := runToFile(ctx, call, &bytes.Buffer{}, &bytes.Buffer{})
				done <- result{status, err}
			}()
			require.True(t, Poll(t.Context(), 500, 20*time.Millisecond, func() bool {
				content, err := os.ReadFile(call.stdout)
				return err == nil && strings.Contains(string(content), "ready\n")
			}), "the file never held the line the running child wrote")
			cancel()
			ended := <-done
			require.NoError(t, ended.err)
			assert.Equal(t, want, ended.status)
			assert.Equal(t, "ready\ndrained\n", readRunFile(t, call.stdout))
		})
	}
}

// runFixtureProcess runs one fixture in its own process and directory, as the
// .ci runner does, and answers its status and both streams.
func runFixtureProcess(t *testing.T, dir string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	executable, err := os.Executable()
	require.NoError(t, err)
	command := exec.CommandContext(t.Context(), executable, append([]string{declarationQueryMarker}, args...)...)
	command.Dir = dir
	var out, errOut bytes.Buffer
	command.Stdout, command.Stderr = &out, &errOut
	if err := command.Run(); err != nil {
		if _, ok := errors.AsType[*exec.ExitError](err); !ok {
			t.Fatalf("start the fixture: %v", err)
		}
	}
	return command.ProcessState.ExitCode(), out.String(), errOut.String()
}

// TestRunToFileProcess proves the registered fixture's own exit status, which
// is what exit= on a .ci step compares.
//
// VALIDATES: the child's status is the fixture's, with no ZE-OBSERVER-FAIL.
// PREVENTS: a program that never started satisfying exit=1: that end carries
// the sentinel, which fails the test whatever exit= says.
func TestRunToFileProcess(t *testing.T) {
	dir := t.TempDir()
	code, stdout, stderr := runFixtureProcess(t, dir, "runner/run-to-file", "stdout", "out", "run", "sh", "-c", "echo line; exit 1")
	assert.Equal(t, 1, code)
	assert.Equal(t, "line\n", stdout)
	assert.Empty(t, stderr)
	assert.Equal(t, "line\n", readRunFile(t, filepath.Join(dir, "out")))

	code, _, stderr = runFixtureProcess(t, dir, "runner/run-to-file", "run", "./no-such-program")
	assert.Equal(t, 1, code)
	assert.Contains(t, stderr, observerFailure)
}
