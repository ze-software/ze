// Design: docs/architecture/web-interface.md -- Per-User Editor, `commit verify`
// Related: editor_commit_window.go -- verifyCommitFrom, runCommitFrom, checkLockout

package web

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/bfd/yang" // Register the BFD YANG: a session names a profile.
	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const verifySpareProfile = `bfd {
	profile spare {
		detect-multiplier 5
	}
}
`

// TestWebVerifyAnswersWhatCommitNowAnswers verifies and then commits a setting
// that names a BFD profile, which a colleague deleted and committed meanwhile.
//
// VALIDATES: `commit verify` refuses with the text of `commit now`.
// PREVENTS: "the candidate is valid" for a change that the commit then refuses,
// because the browser judged a view that still had the profile.
func TestWebVerifyAnswersWhatCommitNowAnswers(t *testing.T) {
	mgr, _ := newPromotingEditorManagerOver(t, unfinishedCheckConfig+verifySpareProfile)
	require.NoError(t, mgr.SetValue("alice", []string{"bfd", "single-hop-session", "192.0.2.9"}, "profile", "spare"))
	require.NoError(t, mgr.DeleteByPath("bob", []string{"bfd", "profile"}, "spare"))
	_, err := mgr.CommitNow("bob")
	require.NoError(t, err)
	requireCommitted(t, mgr, "", "spare")

	verified, err := mgr.runCommitFrom("alice", contract.CommitRequest{Action: contract.CommitVerify}, nil, "", "", "")
	require.NoError(t, err)
	committed, err := mgr.runCommitFrom("alice", contract.CommitRequest{Action: contract.CommitNow}, nil, "", "", "")
	require.NoError(t, err)

	require.False(t, committed.applied, committed.message)
	require.Contains(t, committed.refusal, "spare")
	assert.Equal(t, committed, verified)
	assert.Equal(t, 1, mgr.ChangeCount("alice"), "both leave the change pending")
}

// TestWebVerifyGivesTheDaemonWhatACommitPublishes verifies after a colleague
// committed another setting.
//
// VALIDATES: the live verify of the daemon gets the text of the commit, with what
// the colleague committed.
// PREVENTS: a daemon that is asked about a configuration nobody would publish.
func TestWebVerifyGivesTheDaemonWhatACommitPublishes(t *testing.T) {
	mgr, _, _ := newWindowEditorManager(t)
	var asked string
	mgr.SetLiveVerifyHook(func(_ sourceaccess.CommitOrigin, candidate string) ([]rpc.VerifyWarning, error) {
		asked = candidate
		return nil, nil
	})
	require.NoError(t, mgr.SetValue("alice", []string{"bgp"}, "router-id", "2.2.2.2"))
	require.NoError(t, mgr.SetValue("bob", []string{"bgp", "session", "asn"}, "local", "65010"))
	_, err := mgr.CommitNow("bob")
	require.NoError(t, err)

	verified, err := mgr.runCommitFrom("alice", contract.CommitRequest{Action: contract.CommitVerify}, nil, "", "", "")
	require.NoError(t, err)
	assert.Equal(t, webCommitVerified, verified.message, verified.refusal)
	assert.Contains(t, asked, "2.2.2.2")
	assert.Contains(t, asked, "65010", "what bob committed")
	requireCommitted(t, mgr, "65010", "2.2.2.2")
}

// TestWebVerifyRefusesALockout verifies a list that shuts the browser out.
//
// VALIDATES: `commit verify` gives the lockout refusal that `commit now` gives.
// PREVENTS: a verify that calls such a change valid.
func TestWebVerifyRefusesALockout(t *testing.T) {
	mgr, _, _ := newWindowEditorManager(t)
	require.NoError(t, mgr.SetValue("alice", []string{"environment", "web"}, "allow-from", "192.0.2.1"))
	const peer, local = "198.51.100.7:54000", "10.255.0.1:443"

	verified, verifyErr := mgr.runCommitFrom("alice", contract.CommitRequest{Action: contract.CommitVerify}, nil, peer, local, "")
	_, commitErr := mgr.runCommitFrom("alice", contract.CommitRequest{Action: contract.CommitNow}, nil, peer, local, "")
	require.ErrorContains(t, commitErr, "198.51.100.7")
	require.EqualError(t, verifyErr, commitErr.Error(), verified.message)
}
