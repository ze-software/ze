// Design: docs/architecture/web-interface.md -- a commit after one whose daemon did not answer
// Related: editor_commit_window.go -- runCommitFrom, validateTransition, verifyCommitFrom
// Related: editor_commit_note_test.go -- a commit whose daemon answered an error

package web

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/bfd/yang" // Register the BFD YANG: a session names a profile.
	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config/storage"
)

const unfinishedCheckConfig = `bgp {
	router-id 1.2.3.4
	session {
		asn {
			local 65000
		}
	}
	peer peer1 {
		connection {
			remote {
				ip 10.0.0.1
			}
			local {
				ip auto
			}
		}
		session {
			asn {
				remote 65001
			}
		}
	}
}
bfd {
	profile fast {
		detect-multiplier 3
	}
	single-hop-session 192.0.2.9 {
		profile fast
	}
}
`

// TestWebCommitAsksBeforeItValidates commits in the browser after a commit whose
// end nobody knows. The view leaves the copy of that commit out, so what the
// view shows does not validate.
//
// VALIDATES: the commit and `commit verify` ask what became of the earlier one,
// list its copy, and publish nothing. The forced commit validates the text with
// the copy and publishes it.
// PREVENTS: a forced commit, which Ze itself advises, refused over a reference
// that it would have satisfied, and a user who is shown warnings alone and
// forces without being told that the changes may already be applied.
func TestWebCommitAsksBeforeItValidates(t *testing.T) {
	for _, test := range []struct {
		name   string
		edit   func(t *testing.T, mgr *EditorManager, ed contract.Editor)
		listed string
		copied string
	}{{
		name: "copied BFD profile and a session on it",
		edit: func(t *testing.T, mgr *EditorManager, ed contract.Editor) {
			t.Helper()
			require.NoError(t, ed.CopyListEntry([]string{"bfd"}, "profile", "fast", []string{"faster"}))
			require.NoError(t, mgr.SetValue("alice", []string{"bfd", "single-hop-session", "192.0.2.9"}, "profile", "faster"))
		},
		listed: "+ copy bfd profile fast to bfd profile faster",
		copied: "bfd profile faster detect-multiplier 3",
	}, {
		name: "copied peer and its address",
		edit: func(t *testing.T, mgr *EditorManager, ed contract.Editor) {
			t.Helper()
			require.NoError(t, ed.CopyListEntry([]string{"bgp"}, "peer", "peer1", []string{"peer2"}))
			require.NoError(t, mgr.SetValue("alice", []string{"bgp", "peer", "peer2", "connection", "remote"}, "ip", "10.0.0.2"))
		},
		listed: "+ copy bgp peer peer1 to bgp peer peer2",
		copied: "bgp peer peer2 session asn remote 65001",
	}} {
		t.Run(test.name, func(t *testing.T) {
			mgr, _ := newPromotingEditorManagerOver(t, unfinishedCheckConfig)
			us, err := mgr.GetOrCreate("alice")
			require.NoError(t, err)
			test.edit(t, mgr, us.editor)
			_, _, err = us.editor.CommitSessionCandidate(time.Now())
			require.NoError(t, err)
			require.NoError(t, storage.ClearCandidate(mgr.store, mgr.configPath), "ze starts again")
			mgr.mu.Lock()
			delete(mgr.sessions, "alice")
			mgr.mu.Unlock()
			us, err = mgr.GetOrCreate("alice")
			require.NoError(t, err)
			require.NotContains(t, us.editor.WorkingContent(), test.copied, "the view leaves the copy out")

			for _, req := range []contract.CommitRequest{{Action: contract.CommitNow}, {Action: contract.CommitVerify}} {
				answer, err := mgr.runCommitFrom("alice", req, nil, "", "", "")
				require.ErrorContains(t, err, "an earlier commit of yours did not finish, so nothing was committed", answer.refusal+answer.message)
				assert.ErrorContains(t, err, test.listed)
				assert.Empty(t, answer.refusal)
			}
			requireCommitted(t, mgr, "", test.copied)

			forced, err := mgr.runCommitFrom("alice", contract.CommitRequest{Action: contract.CommitNow, Force: true}, nil, "", "", "")
			require.NoError(t, err)
			require.True(t, forced.applied, forced.refusal+forced.message)
			requireCommitted(t, mgr, test.copied, "")
			assert.Zero(t, mgr.ChangeCount("alice"))
		})
	}
}
