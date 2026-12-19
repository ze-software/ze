package fixture

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// standaloneTestWrapper speaks the startup stages and one request, and exits 9
// on any answer the daemon would not give.
const standaloneTestWrapper = `echo "declare done"
read -r answer; test "$answer" = "config done" || exit 9
echo "capability done"
read -r answer; test "$answer" = "registry done" || exit 9
echo "ready"
echo "#7 ze-plugin-engine:dispatch-command peer * nlri add 203.0.113.0/24"
read -r answer; test "$answer" = "#7 ok" || exit 9
echo why >&2
exit 3`

// TestStandaloneDriver drives a real child over its standard streams.
//
// VALIDATES: every stage and request is answered, the child's status and output
// are read whole, and a child that waits for the end of its input is refused.
// PREVENTS: a wrapper that hangs on open input passing because the driver closed
// that input first.
func TestStandaloneDriver(t *testing.T) {
	run, err := runStandalone(t.Context(), []string{"sh", "-c", standaloneTestWrapper}, os.Environ())
	require.NoError(t, err)
	assert.Equal(t, 3, run.status)
	assert.Equal(t, "why\n", run.stderr)
	assert.Equal(t, []string{
		"declare done", "capability done", "ready",
		"#7 ze-plugin-engine:dispatch-command peer * nlri add 203.0.113.0/24",
	}, run.lines)
	require.NoError(t, judgeStandalone(run, 3))

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	// cat ends only when its input does.
	_, err = runStandalone(ctx, []string{"cat"}, os.Environ())
	require.ErrorContains(t, err, "still running with its input open")

	_, err = runStandalone(t.Context(), []string{"./no-such-wrapper"}, os.Environ())
	require.ErrorContains(t, err, "start the wrapper")
	require.ErrorContains(t, standaloneDriver(t.Context(), []string{"3"}), standaloneDriverUsage)
	require.ErrorContains(t, standaloneDriver(t.Context(), []string{"three", "x"}), "the wanted status")
}

// TestJudgeStandalone pins the verdict on one finished wrapper.
//
// VALIDATES: the status is compared exactly, the announcement is required, and
// each way to take a route back is refused.
// PREVENTS: a wrapper that swallows its script's status or withdraws on exit.
func TestJudgeStandalone(t *testing.T) {
	announce := "#1 ze-plugin-engine:dispatch-command peer * nlri add 203.0.113.0/24"
	for _, tc := range []struct {
		name  string
		run   standaloneRun
		cause string
	}{
		{"status 3", standaloneRun{lines: []string{announce}, status: 3}, ""},
		{"status swallowed", standaloneRun{lines: []string{announce}}, "exited 0, want 3"},
		{"killed", standaloneRun{lines: []string{announce}, status: -1}, "exited -1, want 3"},
		{"nothing announced", standaloneRun{lines: []string{"declare done"}, status: 3}, "dispatched no"},
		{"withdrawn", standaloneRun{lines: []string{announce, "#2 x nlri del 203.0.113.0/24"}, status: 3}, `the withdrawal "nlri del"`},
		{"restored", standaloneRun{lines: []string{announce, "#2 x restore-configured"}, status: 3}, `the withdrawal "restore-configured"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := judgeStandalone(tc.run, 3)
			if tc.cause == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.cause)
		})
	}
	assert.Equal(t, []string{"HOME=/h", "ze.plugin.name=s"}, standaloneEnvironment([]string{
		"HOME=/h", "ZE_PLUGIN_HUB_TOKEN=t", "ze.plugin.hub.port=1", "Ze_Plugin_Hub=x", "ZE_PLUGIN_MODE=declare", "ze.plugin.name=s",
	}))
}

// TestAfterFiles pins the wait and the program that follows it.
//
// VALIDATES: the program starts only with every file there, it replaces the
// fixture (its status and output are the step's, with no sentinel), and a file
// that never appears is named.
// PREVENTS: a program held back by the first file alone, and one that starts
// although its wait failed.
func TestAfterFiles(t *testing.T) {
	dir := t.TempDir()
	first, second := filepath.Join(dir, "first"), filepath.Join(dir, "second")
	require.NoError(t, os.WriteFile(first, nil, 0o600))
	err := awaitFiles(t.Context(), []string{first, second}, 2)
	require.ErrorContains(t, err, second)
	require.ErrorContains(t, err, "never appeared")

	// A deadline ends the wait with attempts left, and still names the file.
	limited, cancel := context.WithTimeout(t.Context(), busPollDelay/2)
	defer cancel()
	err = awaitFiles(limited, []string{first, second}, 100)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.ErrorContains(t, err, second)

	// The second file appears while the wait runs.
	written := make(chan error, 1)
	timer := time.AfterFunc(3*busPollDelay/2, func() { written <- os.WriteFile(second, nil, 0o600) })
	defer timer.Stop()
	require.NoError(t, awaitFiles(t.Context(), []string{first, second}, 100))
	require.NoError(t, <-written)

	code, stdout, stderr := runFixtureProcess(t, dir, "runner/after-files", "first", "second", "run", "sh", "-c", "echo line; exit 3")
	assert.Equal(t, 3, code)
	assert.Equal(t, "line\n", stdout)
	assert.Empty(t, stderr)

	code, stdout, stderr = runFixtureProcess(t, dir, "runner/after-files", "first", "run", "./no-such-program")
	assert.Equal(t, 1, code)
	assert.Empty(t, stdout)
	assert.Contains(t, stderr, observerFailure)

	call, err := parseAfterFiles([]string{"a", "b", "run", "x", "run", "y"})
	require.NoError(t, err)
	assert.Equal(t, afterFilesCall{files: []string{"a", "b"}, argv: []string{"x", "run", "y"}}, call)
	for _, tc := range []struct {
		name  string
		args  []string
		cause string
	}{
		{"nothing", nil, "no program to run"},
		{"no run", []string{"a", "x"}, "no program to run"},
		{"no argv", []string{"a", "run"}, "no program to run"},
		{"no file", []string{"run", "x"}, "no file to wait for"},
		{"empty name", []string{"", "run", "x"}, "an empty file name"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseAfterFiles(tc.args)
			require.ErrorContains(t, err, tc.cause)
		})
	}
}
