// Design: docs/guide/command-reference.md -- request plugin restart, the command the fixture is restarted by
// Related: plugin_fixture_restart_generation_start.go -- the modes under test

package fixture

import (
	"errors"
	"os"
	"os/exec"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// restartGenerationExitHelper is the environment key that makes
// TestRestartGenerationExitsWithItsCode run the body in this process.
const restartGenerationExitHelper = "ZE_TEST_RESTART_GENERATION_EXIT"

// VALIDATES: each mode is read whole, and a wrong word, count, code or name is
// refused with the usage line.
// PREVENTS: a .ci typo that starts the plain plugin and proves nothing.
func TestParseRestartGeneration(t *testing.T) {
	plain, err := parseRestartGeneration(nil)
	require.NoError(t, err)
	assert.Nil(t, plain.beforeConnect)
	assert.False(t, plain.ignoreFirstStop)

	ignoring, err := parseRestartGeneration([]string{restartGenerationIgnoreStop})
	require.NoError(t, err)
	assert.True(t, ignoring.ignoreFirstStop)

	for _, args := range [][]string{{restartGenerationExitWhen, "fail-next", "7"}, {restartGenerationStallSecond, "slow"}} {
		call, err := parseRestartGeneration(args)
		require.NoError(t, err, "arguments %q", args)
		assert.NotNil(t, call.beforeConnect, "arguments %q", args)
	}
	for _, args := range [][]string{
		{"exit-if", "fail-next", "7"},
		{restartGenerationExitWhen, "fail-next"},
		{restartGenerationExitWhen, "", "7"},
		{restartGenerationExitWhen, "fail-next", "0"},
		{restartGenerationExitWhen, "fail-next", "256"},
		{restartGenerationExitWhen, "fail-next", "seven"},
		{restartGenerationStallSecond},
		{restartGenerationStallSecond, ""},
		{restartGenerationStallSecond, "../slow"},
		{restartGenerationStallSecond, ".."},
		{restartGenerationStallSecond, "slow", "extra"},
	} {
		_, err := parseRestartGeneration(args)
		require.Error(t, err, "arguments %q", args)
		assert.Contains(t, err.Error(), restartGenerationUsage, "arguments %q", args)
	}
}

// VALIDATES: exit-when ends the process with its code once the file exists, and
// goes on while it does not.
// METHOD: the test binary runs itself, because the exit is the process's own.
func TestRestartGenerationExitsWithItsCode(t *testing.T) {
	if os.Getenv(restartGenerationExitHelper) != "" {
		call, err := parseRestartGeneration([]string{restartGenerationExitWhen, "fail-next", "7"})
		require.NoError(t, err)
		require.NoError(t, call.beforeConnect(t.Context()))
		return
	}
	executable, err := os.Executable()
	require.NoError(t, err)
	dir := t.TempDir()
	run := func() error {
		child := exec.CommandContext(t.Context(), executable, "-test.run=^TestRestartGenerationExitsWithItsCode$") //nolint:gosec // this test's own binary
		child.Dir = dir
		child.Env = append(os.Environ(), restartGenerationExitHelper+"=1")
		return child.Run()
	}
	require.NoError(t, run(), "no marker file, so the start goes on")

	t.Chdir(dir)
	require.NoError(t, busWriteAtomicFile("fail-next", "go\n"))
	exit, ok := errors.AsType[*exec.ExitError](run())
	require.True(t, ok, "the marker file ends the start")
	assert.Equal(t, 7, exit.ExitCode())
}

// VALIDATES: the first start goes on, the second says it stalls and fails when
// nothing releases it, a released second start goes on, and a third never stalls.
// PREVENTS: a stall that passes with no release, which would prove no wait.
func TestRestartGenerationStall(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, restartGenerationStall(t.Context(), "slow", 1))
	assert.FileExists(t, "slow.started")
	assert.NoFileExists(t, "slow.stalled")

	err := restartGenerationStall(t.Context(), "slow", 1)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "slow.release")
	assert.FileExists(t, "slow.stalled")

	require.NoError(t, restartGenerationStall(t.Context(), "slow", 1), "the third start")

	require.NoError(t, os.Remove("slow.stalled"))
	require.NoError(t, busWriteAtomicFile("slow.release", "go\n"))
	require.NoError(t, restartGenerationStall(t.Context(), "slow", 1), "a released second start")
}
