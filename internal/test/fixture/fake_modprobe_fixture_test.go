package fixture

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeModprobeTree makes the proc tree a kernel-module test carries and answers
// the program its proc/sys/kernel/modprobe names once the setup step ran.
func fakeModprobeTree(t *testing.T, args ...string) string {
	t.Helper()
	t.Chdir(t.TempDir())
	require.NoError(t, os.MkdirAll("proc/sys/kernel", 0o700))
	require.NoError(t, os.WriteFile("proc/sys/kernel/osrelease", []byte("6.12.48+deb13-amd64\n"), 0o600))
	require.NoError(t, os.WriteFile("proc/modules", []byte("cls_matchall 16384 0 - Live 0x0\n"), 0o600))
	require.NoError(t, fakeModprobe(t.Context(), args))
	program := readRunFile(t, "proc/sys/kernel/modprobe")
	require.Equal(t, "\n", program[len(program)-1:])
	program = program[:len(program)-1]
	require.True(t, filepath.IsAbs(program))
	return program
}

// TestFakeModprobeAppend starts the stand-in by the path the setup step wrote,
// as Ze does.
//
// VALIDATES: a load is recorded with its whole argument list and joins
// proc/modules; the missing module exits 1 with kmod's text and joins nothing.
// PREVENTS: a stand-in that answers 0 without loading, which a start gate that
// never read proc/modules again would hide.
func TestFakeModprobeAppend(t *testing.T) {
	program := fakeModprobeTree(t, "append", "missing", "sch_ingress")
	assert.NoFileExists(t, fakeModprobeLog)

	output, err := exec.CommandContext(t.Context(), program, "--", "act_police").CombinedOutput() //nolint:gosec // the stand-in this test made
	require.NoError(t, err, "%s", output)

	output, err = exec.CommandContext(t.Context(), program, "--", "sch_ingress").CombinedOutput() //nolint:gosec // the stand-in this test made
	exit, ended := errors.AsType[*exec.ExitError](err)
	require.True(t, ended, "%v", err)
	assert.Equal(t, 1, exit.ExitCode())
	assert.Equal(t, "modprobe: FATAL: Module sch_ingress not found in directory /lib/modules/6.12.48+deb13-amd64\n", string(output))

	assert.Equal(t, "-- act_police\n-- sch_ingress\n", readRunFile(t, fakeModprobeLog))
	assert.Equal(t, "cls_matchall 16384 0 - Live 0x0\nact_police 16384 0 - Live 0x0\n", readRunFile(t, "proc/modules"))
}

// TestFakeModprobeRecord pins what an absent modprobe.log proves.
//
// VALIDATES: the setup step leaves no log, and any later start of the stand-in
// writes one while proc/modules stays as it was.
// PREVENTS: a test that asserts modprobe.log is absent passing because the
// stand-in could not have written it.
func TestFakeModprobeRecord(t *testing.T) {
	program := fakeModprobeTree(t, "record")
	assert.NoFileExists(t, fakeModprobeLog)

	require.NoError(t, exec.CommandContext(t.Context(), program, "--", "act_police").Run()) //nolint:gosec // the stand-in this test made
	assert.Equal(t, "-- act_police\n", readRunFile(t, fakeModprobeLog))
	assert.Equal(t, "cls_matchall 16384 0 - Live 0x0\n", readRunFile(t, "proc/modules"))
}

// TestParseFakeModprobeRefusals covers the command lines an author gets wrong.
//
// VALIDATES: every unknown word is refused with its own text.
// PREVENTS: a misspelled mode installing no stand-in and reporting success.
func TestParseFakeModprobeRefusals(t *testing.T) {
	for _, test := range []struct {
		args []string
		want string
	}{
		{nil, "usage: plugin/fake-modprobe"},
		{[]string{"apend"}, `unknown mode "apend"`},
		{[]string{"append", "missing"}, "usage: plugin/fake-modprobe"},
		{[]string{"append", "absent", "sch_ingress"}, `unknown word "absent"`},
		{[]string{"append", "missing", ""}, "missing names no module"},
	} {
		_, _, err := parseFakeModprobe(test.args)
		require.ErrorContains(t, err, test.want)
	}
	_, standIn := fakeModprobeMode("/usr/bin/le")
	assert.False(t, standIn)
}
