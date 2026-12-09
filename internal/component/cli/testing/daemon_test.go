// Design: docs/architecture/testing/ci-format.md -- the daemon an editor test simulates

package testing

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// requirePassed fails with the runner's own diagnostic.
func requirePassed(t *testing.T, result *TestResult) {
	t.Helper()
	require.True(t, result.Passed, "%s", result.Error)
}

// VALIDATES: option=reload:mode=success accepts a session commit the way the
// daemon does, by promoting the candidate, so file/active holds the commit.
// PREVENTS: a mock reload that answers success and leaves the active
// configuration unchanged, which no .et could tell from a lost commit.
func TestETReloadSuccessPromotesTheSessionCandidate(t *testing.T) {
	requirePassed(t, runWaitFile(t, "option=reload:mode=success\n"+
		"session=alice:user=alice,origin=ssh\n"+
		"input=type:text=set bgp router-id 5.6.7.8\ninput=enter\nexpect=error:none\n"+
		"input=type:text=commit now\ninput=enter\nexpect=error:none\n"+
		"expect=status:contains=1 change(s) applied and reloaded\n"+
		"expect=key:path=file/active/test.conf:contains=5.6.7.8\n"+
		"expect=key:path=file/active/test.conf:not-contains=1.2.3.4\n"))
}

// VALIDATES: the reload reaches the initial file editor after restart=.
// PREVENTS: restart dropping the daemon, so a commit silently goes standalone.
func TestETReloadSurvivesRestartOfTheInitialEditor(t *testing.T) {
	requirePassed(t, runWaitFile(t, "option=reload:mode=success\nrestart=editor\n"+
		"input=type:text=set bgp router-id 5.6.7.8\ninput=enter\nexpect=error:none\n"+
		"input=type:text=commit now\ninput=enter\nexpect=error:none\n"+
		"expect=status:contains=committed and reloaded\n"+
		"expect=key:path=file/active/test.conf:contains=5.6.7.8\n"))
}

// VALIDATES: a restarted session= editor keeps the daemon's reload.
func TestETReloadSurvivesRestartOfASession(t *testing.T) {
	requirePassed(t, runWaitFile(t, "option=reload:mode=fail\n"+
		"session=alice:user=alice,origin=ssh\nrestart=editor\n"+
		"input=type:text=set bgp router-id 5.6.7.8\ninput=enter\nexpect=error:none\n"+
		"input=type:text=commit now\ninput=enter\n"+
		"expect=status:contains=daemon not reachable\n"+
		"expect=key:path=file/active/test.conf:not-contains=5.6.7.8\n"))
}

// VALIDATES: declarations of the simulated daemon that cannot be honored
// are refused before any step runs, never ignored.
func TestETDaemonOptionsRefuseWhatTheyCannotHonor(t *testing.T) {
	for option, want := range map[string]string{
		"option=reload:mode=sometimes\n":                        "option=reload:mode=sometimes",
		"option=reload\n":                                       "option=reload needs mode",
		"option=confirm-window\n":                               "add option=reload:mode=success",
		"option=reload:mode=success\noption=confirm-window:x\n": "option=confirm-window takes no value",
	} {
		t.Run(option, func(t *testing.T) {
			result := runWaitFile(t, option)
			require.False(t, result.Passed)
			require.Contains(t, result.Error, want)
			require.Empty(t, result.Steps)
		})
	}
}

// VALIDATES: one confirmed-commit window serves every session of the test:
// another user's commit is refused while it is open and the active
// configuration keeps the owner's commit; the owner's abort reverts it.
// PREVENTS: session `commit confirmed` answering "needs a daemon" in .et.
func TestETConfirmWindowIsSharedByEverySession(t *testing.T) {
	requirePassed(t, runWaitFile(t, "option=reload:mode=success\noption=confirm-window\n"+
		"session=alice:user=alice,origin=ssh\n"+
		"input=type:text=set bgp router-id 5.6.7.8\ninput=enter\nexpect=error:none\n"+
		"input=type:text=commit confirmed 60\ninput=enter\nexpect=error:none\n"+
		"expect=status:contains=Confirm within 60s\n"+
		"expect=key:path=file/active/test.conf:contains=5.6.7.8\n"+
		"session=bob:user=bob,origin=ssh\n"+
		"input=type:text=set bgp session asn local 65009\ninput=enter\nexpect=error:none\n"+
		"input=type:text=commit now\ninput=enter\n"+
		"expect=error:contains=a confirmed commit by alice is pending\n"+
		"expect=key:path=file/active/test.conf:not-contains=65009\n"+
		"session=alice\ninput=type:text=commit abort\ninput=enter\nexpect=error:none\n"+
		"expect=key:path=file/active/test.conf:contains=1.2.3.4\n"+
		"expect=key:path=file/active/test.conf:not-contains=5.6.7.8\n"))
}

// VALIDATES: start= fixes the session id, a restart keeps it, and
// session=initial selects the editor the test started with.
func TestETSessionStartFixesTheID(t *testing.T) {
	requirePassed(t, runWaitFile(t, "option=session:user=root:origin=local\n"+
		"session=alice:user=alice,origin=ssh,start=2026-01-01T00:00:00Z\n"+
		"input=type:text=set bgp router-id 5.6.7.8\ninput=enter\nexpect=error:none\n"+
		"restart=editor\ninput=type:text=show sessions\ninput=enter\n"+
		"expect=viewport:contains=* alice@ssh%2026-01-01T00:00:00Z - 1 pending change\n"+
		"session=initial\ninput=type:text=show sessions\ninput=enter\n"+
		"expect=viewport:contains=  alice@ssh%2026-01-01T00:00:00Z - 1 pending change\n"))
}

// VALIDATES: malformed or shadowing session declarations are parse errors.
func TestETSessionDeclarationsRefuseBadStartAndReservedName(t *testing.T) {
	for _, line := range []string{
		"session=alice:user=alice,origin=ssh,start=yesterday",
		"session=initial:user=alice,origin=ssh",
	} {
		t.Run(line, func(t *testing.T) {
			_, err := parseETFile(line)
			require.Error(t, err)
			require.Contains(t, err.Error(), "session")
		})
	}
}

// VALIDATES: fixture=commit publishes behind the sessions' backs, so a
// session that changed the same leaf meets STALE, and force applies it.
func TestETCommitFixtureProducesAStaleConflict(t *testing.T) {
	requirePassed(t, runWaitFile(t, "option=reload:mode=success\n"+
		"session=alice:user=alice,origin=ssh\n"+
		"input=type:text=set bgp router-id 5.6.7.8\ninput=enter\nexpect=error:none\n"+
		"fixture=commit:path=bgp router-id:value=9.9.9.9\n"+
		"expect=key:path=file/active/test.conf:contains=9.9.9.9\n"+
		"input=type:text=commit now\ninput=enter\n"+
		"expect=viewport:contains=STALE\n"+
		"expect=key:path=file/active/test.conf:contains=9.9.9.9\n"+
		"input=type:text=commit now force\ninput=enter\nexpect=error:none\n"+
		"expect=key:path=file/active/test.conf:contains=5.6.7.8\n"))
}

// VALIDATES: fixture=commit is a writer outside the editors, refused while a
// confirmed commit is pending, as the daemon refuses an API config write.
func TestETCommitFixtureIsRefusedInsideTheWindow(t *testing.T) {
	result := runWaitFile(t, "option=reload:mode=success\noption=confirm-window\n"+
		"session=alice:user=alice,origin=ssh\n"+
		"input=type:text=set bgp router-id 5.6.7.8\ninput=enter\n"+
		"input=type:text=commit confirmed 60\ninput=enter\nexpect=error:none\n"+
		"fixture=commit:path=bgp router-id:value=9.9.9.9\n")
	require.False(t, result.Passed)
	require.Contains(t, result.Error, "(fixture commit)")
	require.Contains(t, result.Error, "a confirmed commit by alice is pending")
}

// VALIDATES: fixture=commit declarations are checked like api-set ones.
func TestETCommitFixtureRefusesBadDeclarations(t *testing.T) {
	for _, line := range []string{
		"fixture=comit:path=bgp router-id:value=1.2.3.4",
		"fixture=commit:path=bgp router-id",
		"fixture=commit:value=1.2.3.4",
	} {
		t.Run(line, func(t *testing.T) {
			_, err := parseETFile(line)
			require.Error(t, err)
			require.Contains(t, err.Error(), "fixture")
		})
	}
	tc, err := parseETFile("fixture=commit:path=bgp router-id:value=192.0.2.1")
	require.NoError(t, err)
	require.Len(t, tc.Fixtures, 1)
	require.Equal(t, fixtureKindCommit, tc.Fixtures[0].kind)
	require.Equal(t, "commit", tc.Fixtures[0].name())
}

// VALIDATES: a restarted session editor loads the saved draft, as the SSH
// session editor does at construction, and its commit publishes it.
func TestETRestartLoadsTheSavedDraft(t *testing.T) {
	requirePassed(t, runWaitFile(t, "option=reload:mode=success\n"+
		"session=alice:user=alice,origin=ssh\n"+
		"input=type:text=set bgp router-id 5.6.7.8\ninput=enter\n"+
		"input=type:text=save\ninput=enter\nexpect=error:none\n"+
		"expect=key:path=file/active/test.conf.draft:contains=5.6.7.8\n"+
		"restart=editor\nexpect=content:contains=5.6.7.8\n"+
		"input=type:text=commit now\ninput=enter\nexpect=error:none\n"+
		"expect=key:path=file/active/test.conf:contains=5.6.7.8\n"))
}

// VALIDATES: every session model is built by the production constructor, so
// an invalid user is refused there as it is for an SSH login.
func TestETSessionUserIsValidatedByTheProductionConstructor(t *testing.T) {
	result := runWaitFile(t, "session=bad:user=a/b,origin=ssh\n")
	require.False(t, result.Passed)
	require.True(t, strings.Contains(result.Error, "invalid username"), fmt.Sprintf("got %q", result.Error))
}
