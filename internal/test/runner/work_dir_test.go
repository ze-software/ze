// VALIDATES: every .ci step runs in a directory of its own, and only a
// repository-anchored tool keeps the repository root.
// PREVENTS: the runner handing a child no working directory, so it inherits the
// one `./le` was started in. A ze daemon started there writes its database store,
// daemon.log, its rendered config, its host keys and its rollback/ and crash/
// trees into the checkout, where they show as untracked files beside real work.
// 1503 of 1789 .ci files declare no tmpfs block, so that was the common case.
// See plan/journal/test-artifacts-land-in-the-repository-root.md.

package runner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestChildWorkingDirectoryAnchorsOnlyRepositoryTools pins the decision the
// runner makes per binary. `go test` takes ./... package patterns that mean
// nothing outside the module and `./le` IS a path in the repository root, so
// both keep that root. Everything else gets the test's own directory.
func TestChildWorkingDirectoryAnchorsOnlyRepositoryTools(t *testing.T) {
	r := &Runner{baseDir: "/repo"}
	rec := &Record{WorkDir: "/scratch/ze-work-1"}

	for _, binName := range []string{"go", "le", "./le"} {
		require.Equal(t, "/repo", r.childWorkingDirectory(binName, []string{"chaos", "run"}, rec),
			"%s resolves its arguments against the module, so it keeps the repository root", binName)
	}
	for _, binName := range []string{"ze", "gobgp", "bird", "tc", "curl"} {
		require.Equal(t, "/scratch/ze-work-1", r.childWorkingDirectory(binName, nil, rec),
			"%s writes its runtime files into its cwd, so it gets the test's own directory", binName)
	}
}

// TestMockServerRunsBesideItsObserver pins where a `le mock` stand-in server
// runs. The observer fixture writes its release and outage files by bare name in
// the test's directory, and `le mock rtr --sync-release F` and `--outage-start F`
// wait for exactly that name. Anchor the mock at the repository root, as it was,
// and it waits on a file nobody writes: rpki-revalidate-late-sync never synced and
// rpki-cache-preference-failover never lost its preferred cache.
func TestMockServerRunsBesideItsObserver(t *testing.T) {
	r := &Runner{baseDir: "/repo"}
	rec := &Record{WorkDir: "/scratch/ze-work-1"}

	for _, args := range [][]string{
		{"mock", "rtr", "--port", "1791", "--sync-release", "rpki-sync.release"},
		{"mock", "irr", "--port", "1791"},
	} {
		require.Equal(t, "/scratch/ze-work-1", r.childWorkingDirectory("le", args, rec),
			"le %v reads files the test's observer writes beside the test", args)
	}
	// The bare namespace word names no server, so it is not a mock this test starts.
	require.Equal(t, "/repo", r.childWorkingDirectory("le", []string{"mock"}, rec))
}

// TestAnchoredStepKeepsTheTestsRelativePaths: a relative directory a .ci hands
// its children through option=env names a place in the test's own directory,
// and a step anchored at the repository root keeps that meaning.
// PREVENTS: `le dns query` in test/plugin/dns-resolver-show.ci, which sets
// ZE_CONFIG_DIR=., resolving its crash directory against the repository root
// it runs in, so every run left crash/.pending/run-*.log in the checkout.
// Method: build the child environment through childWorkingDirectory and
// dutEnv, the pair runOrchestrated calls, once for an anchored `le dns query`
// step and once for a `ze` step of the same record.
//
// MUTATION: (record_dut_store.go, `if dir != r.WorkDir {`, `if false {`): the anchored step keeps ZE_CONFIG_DIR=. and resolves it at the repository root.
// MUTATION: (record_dut_store.go, `if dir != r.WorkDir {`, `if true {`): the step in the test's directory gets the value rewritten.
func TestAnchoredStepKeepsTheTestsRelativePaths(t *testing.T) {
	work := t.TempDir()
	r := &Runner{baseDir: "/repo"}
	rec, err := parseCILines(t,
		"option=env:var=ZE_CONFIG_DIR:value=.",
		"option=env:var=XDG_CONFIG_HOME:value=.config",
		"option=env:var=ze.ssh.host:value=127.0.0.1",
		"cmd=foreground:seq=1:exec=true", "expect=exit:code=0")
	require.NoError(t, err)
	rec.WorkDir = work

	anchored := r.childWorkingDirectory(binNameLE, []string{"dns", "query", "--server", "127.0.0.1:53"}, rec)
	require.Equal(t, "/repo", anchored, "le dns query is anchored at the repository root")
	child := rec.dutEnv([]string{"PATH=/usr/bin"}, work, anchored)
	require.Contains(t, child, "ZE_CONFIG_DIR="+work,
		"the anchored step's config root is the test's directory, not the checkout")
	require.Contains(t, child, "XDG_CONFIG_HOME="+filepath.Join(work, ".config"))
	require.Contains(t, child, "ze.ssh.host=127.0.0.1", "a value that is no directory stays as written")

	own := r.childWorkingDirectory(binNameZe, nil, rec)
	require.Equal(t, work, own)
	child = rec.dutEnv([]string{"PATH=/usr/bin"}, work, own)
	require.Contains(t, child, "ZE_CONFIG_DIR=.", "a step in the test's directory keeps the value as written")
	require.Contains(t, child, "XDG_CONFIG_HOME=.config")
}

// TestRecordWithoutTmpfsStillRunsOutsideTheCheckout is the discriminating half.
// It runs a record that declares NO tmpfs block, which is the population the
// defect lived in, and asks the child where it is. Restore the old
// `if rec.TmpfsTempDir != ""` guard and the answer becomes the repository root.
func TestRecordWithoutTmpfsStillRunsOutsideTheCheckout(t *testing.T) {
	if _, err := os.Stat("/bin/pwd"); err != nil {
		t.Skipf("no /bin/pwd to ask: %v", err)
	}

	baseDir := t.TempDir()
	r, err := NewRunner(NewEncodingTests(baseDir), baseDir)
	require.NoError(t, err)
	defer r.Cleanup()

	// expect=exit is what makes the runner WAIT for the foreground child, so its
	// output is complete when the assertion below reads it. Without it the
	// default arm waits peers alone and the probe races its own answer.
	success := 0
	rec := &Record{
		Name:           "work-dir-probe",
		Extra:          map[string]string{"timeout": "30s"},
		Conf:           map[string]any{},
		ExpectExitCode: &success,
		RunCommands: []RunCommand{
			{Mode: modeForeground, Seq: 1, Exec: "/bin/pwd"},
		},
	}

	require.True(t, r.runTest(context.Background(), rec, &RunOptions{}),
		"the probe must run: %v", rec.Error)
	require.NotEmpty(t, rec.WorkDir, "a record with no tmpfs block still owns a working directory")
	require.Empty(t, rec.TmpfsTempDir, "a record that declares no tmpfs files declares no tmpfs directory")

	// The child's own answer. This is the assertion the fix exists for: restore
	// the guard and the child answers with the directory the runner was started
	// in instead.
	reported := strings.TrimSpace(rec.ClientOutput)
	require.Equal(t, rec.WorkDir, reported, "the child must run in the directory the record owns")
	require.True(t, strings.HasPrefix(filepath.Base(rec.WorkDir), workDirPrefix),
		"a directory left behind by a killed run must say what made it: %s", rec.WorkDir)
	require.NotEqual(t, r.baseDir, rec.WorkDir, "the test's directory is never the repository root")

	_, err = os.Stat(rec.WorkDir)
	require.True(t, os.IsNotExist(err), "the work directory is removed when the test ends")
}
