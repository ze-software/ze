// Design: docs/architecture/config/change-file-structural-ops.md -- CommitCandidate, never the view
// Related: editor_commit.go -- VerifySession, LockoutConfigMaps
// Related: commit_lockout_test.go -- the lockout guard of the commits themselves

package cli

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestVerifySessionJudgesWhatTheCommitStages verifies and commits after a
// colleague committed something that the view of the session does not show.
//
// VALIDATES: VerifySession gives the validator the text that the commit gives it,
// with the change of the colleague in it.
// PREVENTS: a `commit verify` in the browser that calls valid what `commit now`
// refuses, because it judged a view older than the last commit.
func TestVerifySessionJudgesWhatTheCommitStages(t *testing.T) {
	f := newLockoutWindowFixture(t, testValidBGPConfigSimplePeer)
	alice, bob := f.model(t, "alice"), f.model(t, "bob")
	var judged string
	alice.editor.SetPreCommitValidate(func(candidate string) error {
		judged = candidate
		return nil
	})
	require.NoError(t, alice.editor.SetValue([]string{"bgp", "session", "asn"}, "local", "65010"))
	require.NoError(t, bob.editor.SetValue([]string{"bgp"}, "router-id", "9.9.9.9"))
	_, err := bob.editor.CommitSession()
	require.NoError(t, err)
	require.NotContains(t, alice.editor.WorkingContent(), "9.9.9.9", "the view is older than the commit")
	before := f.active(t)

	require.NoError(t, alice.editor.VerifySession())
	verified := judged
	assert.Contains(t, verified, "9.9.9.9")
	assert.Contains(t, verified, "65010")
	assert.Equal(t, before, f.active(t), "a verify publishes nothing")

	result, err := alice.editor.CommitSession()
	require.NoError(t, err)
	require.Empty(t, result.Conflicts)
	assert.Equal(t, verifyStatements(judged), verifyStatements(verified), "the commit gave its validator another configuration")
}

// TestCommitVerifyRefusesALockout verifies over SSH a commit that would shut the
// session out, through its own change or through one of a colleague.
//
// VALIDATES: `commit verify` gives the lockout refusal that `commit now` gives, and
// does not ask the daemon.
// PREVENTS: "the candidate is valid" for a commit that is then refused.
func TestCommitVerifyRefusesALockout(t *testing.T) {
	for name, lockOut := range map[string]func(t *testing.T, alice, bob *Editor){
		"own change": func(t *testing.T, alice, _ *Editor) {
			t.Helper()
			require.NoError(t, alice.SetValue([]string{"environment", "ssh"}, "allow-from", "192.0.2.1"))
		},
		"colleague committed the list": func(t *testing.T, alice, bob *Editor) {
			t.Helper()
			require.NoError(t, alice.SetValue([]string{"bgp"}, "router-id", "9.9.9.9"))
			require.NoError(t, bob.SetValue([]string{"environment", "ssh"}, "allow-from", "192.0.2.1"))
			_, err := bob.CommitSessionWithOrigin(sourceaccess.LocalCommitOrigin())
			require.NoError(t, err)
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newLockoutWindowFixture(t, testValidBGPConfigSimplePeer)
			alice, bob := f.model(t, "alice"), f.model(t, "bob")
			alice.SetCommitOrigin(sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "alice", "198.51.100.7:54321", false, true))
			alice.editor.SetLiveVerifyHook(func(context.Context, sourceaccess.CommitOrigin, string) ([]rpc.VerifyWarning, error) {
				t.Error("the daemon was asked about a commit that is refused")
				return nil, nil
			})
			lockOut(t, alice.editor, bob.editor)

			result, verifyErr := alice.cmdCommitRequest(contract.CommitRequest{Action: contract.CommitVerify})
			_, commitErr := alice.cmdCommitRequest(contract.CommitRequest{Action: contract.CommitNow})
			require.ErrorContains(t, commitErr, "198.51.100.7")
			require.EqualError(t, verifyErr, commitErr.Error(), result.statusMessage)
		})
	}
}

// verifyStatements answers the lines of content but its comments, because the
// committed text carries a stamp that is no setting.
func verifyStatements(content string) []string {
	return slices.DeleteFunc(strings.Split(strings.TrimSpace(content), "\n"), func(line string) bool {
		return strings.HasPrefix(line, "#")
	})
}

// TestLockoutMapsHaveTheCommitOfAColleague asks for the maps of the lockout guard
// after a colleague took the address of this session out of the access list.
//
// VALIDATES: the maps are the configuration that is committed now and the one that
// the commit would publish, so the guard refuses on them as the commit does.
// PREVENTS: a lockout that passes unseen, because both maps came from an editor
// that still shows the list which let this session in.
func TestLockoutMapsHaveTheCommitOfAColleague(t *testing.T) {
	f := newLockoutWindowFixture(t, testLockoutGroupConfig)
	alice, bob := f.model(t, "alice"), f.model(t, "bob")
	require.NoError(t, alice.editor.SetValue([]string{"bgp"}, "router-id", "9.9.9.9"))

	group := []string{"policy", "address-group", "ops"}
	require.NoError(t, bob.editor.DeleteByPath(append(group[:3:3], "cidr", "198.51.100.0/24")))
	require.NoError(t, bob.editor.SetValue(group, "cidr", "192.0.2.0/24"))
	_, err := bob.editor.CommitSessionWithOrigin(sourceaccess.LocalCommitOrigin())
	require.NoError(t, err)

	previous, candidate, err := alice.editor.LockoutConfigMaps()
	require.NoError(t, err)
	assert.Contains(t, fmt.Sprint(previous["policy"]), "192.0.2.0/24", "what is committed now")
	assert.NotContains(t, fmt.Sprint(previous["bgp"]), "9.9.9.9", "the change of the session is not committed")
	assert.Contains(t, fmt.Sprint(candidate["bgp"]), "9.9.9.9", "the commit publishes the change of the session")

	origin := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "alice", "198.51.100.7:54321", false, true)
	guarded := sourceaccess.CheckCommitLockout(origin, previous, candidate)
	require.ErrorContains(t, guarded, "198.51.100.7")
	_, err = alice.editor.CommitSessionWithOrigin(origin)
	require.EqualError(t, err, guarded.Error(), "the commit and the maps give one answer")
}
