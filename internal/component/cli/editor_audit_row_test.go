// Design: docs/guide/audit.md -- a row names every change that a commit applied or a discard dropped
// Related: editor_pending_diff.go -- pendingAudit
// Related: model_commands_commit.go -- runCommitSession, cmdDiscardSession

package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// auditRowConfig has two peers, in a list whose order has no meaning.
const auditRowConfig = `bgp {
	router-id 1.2.3.4
	session {
		asn {
			local 65000
		}
	}
	peer peer1 {
		connection {
			remote {
				ip 192.0.2.1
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
	peer peer2 {
		connection {
			remote {
				ip 192.0.2.2
			}
			local {
				ip auto
			}
		}
		session {
			asn {
				remote 65002
			}
		}
	}
}
`

const auditRowMove = "~ insert bgp peer peer2 before peer1"

func auditRowModel(t *testing.T, ed *Editor, user string) (*Model, *audit.Log) {
	t.Helper()
	recorder, err := audit.NewMemory(100)
	require.NoError(t, err)
	m, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, m.Close()) })
	m.SetCommitOrigin(sourceaccess.LocalCommitOrigin())
	m.SetAuditRecorder(recorder, audit.SSH, user, "192.0.2.10:2222")
	return &m, recorder
}

// TestAuditRowNamesMoveInPlainList moves a peer, and then commits or discards.
//
// VALIDATES: the audit row of the SSH editor names the move, also when it is the
// only change, for a commit, a whole discard, a path discard and the discard of
// another session. The review on the screen still leaves the move out.
// PREVENTS: an empty row for a commit or a discard that changed something, which
// docs/guide/audit.md says means that nothing was pending.
func TestAuditRowNamesMoveInPlainList(t *testing.T) {
	for _, test := range []struct {
		command string
		action  string
	}{
		{command: "commit now", action: audit.ActionConfigCommit},
		{command: "discard all", action: audit.ActionConfigDiscard},
		{command: "discard bgp peer peer2", action: audit.ActionConfigDiscard},
	} {
		t.Run(test.command, func(t *testing.T) {
			ed := openInsertSession(t, auditRowConfig)
			insertMovePeer(t, ed, "peer2", config.InsertBefore, "peer1")
			review, err := ed.PendingReview(nil)
			require.NoError(t, err)
			require.Empty(t, review, "the review leaves the move out")

			m, recorder := auditRowModel(t, ed, "thomas")
			result, err := m.dispatchCommand(test.command)
			require.NoError(t, err)
			rows := recorder.Query(audit.Filter{Action: test.action})
			require.Len(t, rows, 1, "%s: %s", result.statusMessage, result.output)
			assert.Contains(t, rows[0].Detail, auditRowMove)
		})
	}

	t.Run("a path discard names no change that it kept", func(t *testing.T) {
		ed := openInsertSession(t, auditRowConfig)
		insertMovePeer(t, ed, "peer2", config.InsertBefore, "peer1")
		require.NoError(t, ed.SetValue([]string{"bgp"}, "router-id", "192.0.2.99"))
		m, recorder := auditRowModel(t, ed, "thomas")

		_, err := m.dispatchCommand("discard bgp router-id")
		require.NoError(t, err)
		rows := recorder.Query(audit.Filter{Action: audit.ActionConfigDiscard})
		require.Len(t, rows, 1)
		assert.Contains(t, rows[0].Detail, "192.0.2.99")
		assert.NotContains(t, rows[0].Detail, "insert", "the move stays pending")
	})

	t.Run("discard session", func(t *testing.T) {
		ed := openInsertSession(t, auditRowConfig)
		insertMovePeer(t, ed, "peer2", config.InsertBefore, "peer1")
		m, recorder := auditRowModel(t, creationReviewOther(t, ed), "alice")

		_, err := m.dispatchCommand("discard session " + ed.session.ID)
		require.NoError(t, err)
		rows := recorder.Query(audit.Filter{Action: audit.ActionConfigDiscard})
		require.Len(t, rows, 1)
		assert.Contains(t, rows[0].Detail, auditRowMove)
	})
}
