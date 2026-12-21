package fixture

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var testDropAccount = dropAccount{uid: 22, gid: 23}

// droppedStatus is the /proc status text of a process that dropped cleanly.
func droppedStatus(parent int) string {
	return "Name:\tze\nPPid:\t" + strconv.Itoa(parent) + "\n" +
		"Uid:\t22\t22\t22\t22\nGid:\t23\t23\t23\t23\n" +
		"CapInh:\t0000008000003400\nCapPrm:\t0000008000003400\n" +
		"CapEff:\t0000008000003400\nCapBnd:\t000001ffffffffff\nCapAmb:\t0000008000003400\n"
}

// TestParseDropAccount reads the account the tests drop to.
//
// VALIDATES: the uid and the gid come from the named line alone.
// PREVENTS: a missing account, or one that is root, letting a daemon that never
// dropped match what is expected of it.
func TestParseDropAccount(t *testing.T) {
	account, err := parseDropAccount("root:x:0:0::/root:/bin/sh\nsshd:x:22:23::/:/bin/false\n", "sshd")
	require.NoError(t, err)
	assert.Equal(t, testDropAccount, account)

	for _, test := range []struct{ passwd, want string }{
		{"root:x:0:0::/root:/bin/sh\nsshd2:x:1:1::/:\n", "no sshd account"},
		{"sshd:x:0:23::/:\n", "is root"},
		{"sshd:x:22:0::/:\n", "is root"},
		{"sshd:x\n", "holds 2 fields"},
		{"sshd:x:many:23::/:\n", "the uid of sshd"},
		{"sshd:x:22:-1::/:\n", "the gid of sshd"},
	} {
		_, err := parseDropAccount(test.passwd, "sshd")
		require.ErrorContains(t, err, test.want)
	}
}

// TestJudgeProcessStatus changes one field of a clean status at a time.
//
// VALIDATES: all four ids of each kind and all four capability sets are judged,
// and a field the text lacks is a failure.
// PREVENTS: a process that kept one root id, lost one set, or kept more than the
// daemon's capabilities passing as dropped.
func TestJudgeProcessStatus(t *testing.T) {
	clean := droppedStatus(1)
	require.NoError(t, judgeProcessStatus(clean, testDropAccount))
	for _, test := range []struct{ old, changed, want string }{
		{"Uid:\t22\t22\t22\t22", "Uid:\t22\t22\t0\t22", "Uid=22 22 0 22 want 22 22 22 22"},
		{"Gid:\t23\t23\t23\t23", "Gid:\t23\t23\t23\t0", "Gid=23 23 23 0"},
		{"CapInh:\t0000008000003400", "CapInh:\t0000000000000000", "CapInh=0000000000000000"},
		{"CapPrm:\t0000008000003400", "CapPrm:\t000001ffffffffff", "CapPrm=000001ffffffffff"},
		{"CapEff:\t0000008000003400", "CapEff:\t0000000000003400", "CapEff=0000000000003400"},
		{"CapAmb:\t0000008000003400\n", "", "no CapAmb field"},
		{"Uid:\t22\t22\t22\t22\n", "", "no Uid field"},
	} {
		changed := strings.Replace(clean, test.old, test.changed, 1)
		require.NotEqual(t, clean, changed)
		require.ErrorContains(t, judgeProcessStatus(changed, testDropAccount), test.want)
	}
}

// fakeProcess adds one process with one thread to a proc tree.
func fakeProcess(t *testing.T, proc string, pid int, status string, argv ...string) {
	t.Helper()
	directory := filepath.Join(proc, strconv.Itoa(pid))
	require.NoError(t, os.MkdirAll(filepath.Join(directory, "task", strconv.Itoa(pid)), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(directory, "status"), []byte(status), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(directory, "task", strconv.Itoa(pid), "status"), []byte(status), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(directory, "cmdline"), []byte(strings.Join(argv, "\x00")+"\x00"), 0o600))
}

// TestCheckForkedPlugin judges proc trees with one fact changed at a time.
//
// VALIDATES: the plugin and its child are found through a shell between the
// plugin and the daemon, and both must hold the account's credentials.
// PREVENTS: the same command line of another daemon's plugin, or of no plugin,
// standing in for this one, and a plugin left root passing.
func TestCheckForkedPlugin(t *testing.T) {
	root := strings.Replace(droppedStatus(101), "Uid:\t22\t22\t22\t22", "Uid:\t0\t0\t0\t0", 1)
	gnuChild := []string{"/bin/dd", "of=/dev/null"}
	for _, test := range []struct {
		name         string
		plugin       string
		pluginStatus string
		childStatus  string
		daemon       int
		want         string
		childArgv    []string
	}{
		{"dropped", "exabgp", droppedStatus(101), droppedStatus(102), 100, "", gnuChild},
		{"dropped, child is BusyBox dd", "exabgp", droppedStatus(101), droppedStatus(102), 100, "", []string{"dd", "of", "/dev/null"}},
		{"child writes elsewhere", "exabgp", droppedStatus(101), droppedStatus(102), 100, "under an exabgp plugin of daemon 100", []string{"dd", "of", "/dev/zero"}},
		{"plugin is root", "exabgp", root, droppedStatus(102), 100, "external plugin: ", gnuChild},
		{"child lost a set", "exabgp", droppedStatus(101), strings.Replace(droppedStatus(102), "CapAmb:\t0000008000003400", "CapAmb:\t0000000000000000", 1), 100, "external plugin's child: ", gnuChild},
		{"another daemon", "exabgp", droppedStatus(101), droppedStatus(102), 200, "under an exabgp plugin of daemon 200", gnuChild},
		{"no plugin", "start", droppedStatus(101), droppedStatus(102), 100, "under an exabgp plugin of daemon 100", gnuChild},
	} {
		t.Run(test.name, func(t *testing.T) {
			proc := t.TempDir()
			require.NoError(t, os.Mkdir(filepath.Join(proc, "sys"), 0o700))
			fakeProcess(t, proc, 100, droppedStatus(1), "ze", "start", "cfg/running.conf")
			fakeProcess(t, proc, 101, droppedStatus(100), "/bin/sh", "-c", "ze exabgp plugin dd of=/dev/null")
			fakeProcess(t, proc, 102, test.pluginStatus, "ze", test.plugin, "plugin", "dd", "of=/dev/null")
			fakeProcess(t, proc, 103, test.childStatus, test.childArgv...)
			fakeProcess(t, proc, 200, droppedStatus(1), "ze", "start")
			fakeProcess(t, proc, 1, droppedStatus(0), "init")
			// A process that ended between the listing and the read.
			require.NoError(t, os.Mkdir(filepath.Join(proc, "99"), 0o700))

			_, found, err := findForkedPlugin(proc, test.daemon)
			require.NoError(t, err)
			if strings.HasPrefix(test.want, "under ") {
				// The poll would spend its whole budget on a tree that never changes.
				assert.False(t, found)
				return
			}
			require.True(t, found)
			err = checkForkedPlugin(t.Context(), proc, test.daemon, testDropAccount)
			if test.want == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, test.want)
		})
	}
}

// TestCheckProcessThreads covers a process one of whose threads did not drop.
//
// VALIDATES: each thread is judged, not only the thread-group leader.
// PREVENTS: the case the test exists for, a setuid that reached one OS thread,
// and a process with no thread to judge passing.
func TestCheckProcessThreads(t *testing.T) {
	proc := t.TempDir()
	fakeProcess(t, proc, 100, droppedStatus(1), "ze")
	threads, err := checkProcessThreads(proc, 100, testDropAccount)
	require.NoError(t, err)
	assert.Equal(t, 1, threads)

	second := filepath.Join(proc, "100", "task", "101")
	require.NoError(t, os.Mkdir(second, 0o700))
	threads, err = checkProcessThreads(proc, 100, testDropAccount)
	require.NoError(t, err, "a thread that ended has no status left")
	assert.Equal(t, 1, threads)

	require.NoError(t, os.WriteFile(filepath.Join(second, "status"), []byte(strings.ReplaceAll(droppedStatus(1), "\t22", "\t0")), 0o600))
	_, err = checkProcessThreads(proc, 100, testDropAccount)
	require.ErrorContains(t, err, "Uid=0 0 0 0")

	require.NoError(t, os.RemoveAll(filepath.Join(proc, "100", "task")))
	require.NoError(t, os.Mkdir(filepath.Join(proc, "100", "task"), 0o700))
	_, err = checkProcessThreads(proc, 100, testDropAccount)
	require.ErrorContains(t, err, "no thread to judge")
}

// TestCheckOwnerAndMode runs the file checks over files this test owns.
//
// VALIDATES: the owner, the group, the type and every mode bit are compared, at
// each level of a tree.
// PREVENTS: a store left to root, or opened to its group, passing.
func TestCheckOwnerAndMode(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "database")
	require.NoError(t, os.Mkdir(path, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(path, "key"), nil, 0o600))
	info, err := os.Lstat(path)
	require.NoError(t, err)
	owner, err := nodeOwner(path, info)
	require.NoError(t, err)

	require.NoError(t, checkOwnerAndMode(path, owner, modePrivateDirectory))
	require.NoError(t, checkTreeOwner(root, owner.uid))
	require.ErrorContains(t, checkOwnerAndMode(path, owner, 0o600), "mode=drwx------ want -rw-------")
	require.ErrorContains(t, checkOwner(path, dropAccount{uid: owner.uid, gid: owner.gid + 1}), "owner=")
	require.ErrorContains(t, checkOwner(path, dropAccount{uid: owner.uid + 1, gid: owner.gid}), "owner=")
	require.ErrorContains(t, checkTreeOwner(root, owner.uid+1), "owned by uid")
	require.NoError(t, os.Chmod(path, 0o750)) //nolint:gosec // the mode the check must refuse
	require.ErrorContains(t, checkOwnerAndMode(path, owner, modePrivateDirectory), "mode=drwxr-x---")
}
