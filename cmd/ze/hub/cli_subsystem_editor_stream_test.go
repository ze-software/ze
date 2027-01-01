//go:build ze_ssh

// Related: cli_subsystem_editor_stream.go -- the editor stream under test.
// Related: cli_subsystem_streams.go -- confirmWindowView.

package hub

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/cli/protocol"
	"github.com/ze-software/ze/internal/component/cli/sshclient"
)

// enterSubsystemEditor opens an editor session of user over SSH.
func enterSubsystemEditor(t *testing.T, f *cliSubsystemTestFixture, user string) *protocol.ClientSession {
	t.Helper()
	sess := f.openSession(t, user)
	_, err := sess.Hello(t.Context(), protocol.HelloRequest{
		ProtocolVersion: protocol.ProtocolVersion,
		Mode:            sshclient.CLIModeEdit,
	})
	require.NoError(t, err)
	_, err = sess.ConfigEnter(t.Context(), protocol.ConfigEnterRequest{})
	require.NoError(t, err)
	return sess
}

func execSubsystemLine(t *testing.T, sess *protocol.ClientSession, line string) {
	t.Helper()
	_, generation, _, _ := sess.ConfigMirror()
	resp, err := sess.ConfigExec(t.Context(), protocol.ConfigExecRequest{Line: line, Generation: generation})
	require.NoError(t, err, line)
	require.Nil(t, resp.Error, line)
}

// VALIDATES: a window its deadline reverted is reported to each viewer as timed
// out, and a viewer who did not open it reads whose it is while it is open.
// PREVENTS: "closed by another session" for an automatic rollback, and another
// user invited to accept a window that is not theirs.
func TestConfirmStreamTellsATimeoutFromAClose(t *testing.T) {
	f := newCLISubsystemTestFixture(t)
	owner := enterSubsystemEditor(t, f, "admin")
	viewer := enterSubsystemEditor(t, f, "saver")
	execSubsystemLine(t, owner, "set system host on-probation")
	execSubsystemLine(t, owner, "commit confirmed 5")

	ownerStream, ownerOpen, err := owner.StreamOpen(t.Context(), protocol.StreamOpenRequest{Kind: protocol.StreamKindConfirm})
	require.NoError(t, err)
	viewerStream, viewerOpen, err := viewer.StreamOpen(t.Context(), protocol.StreamOpenRequest{Kind: protocol.StreamKindConfirm})
	require.NoError(t, err)

	var seen confirmStreamPayload
	require.NoError(t, json.Unmarshal(ownerOpen.Snapshot, &seen))
	assert.True(t, seen.Pending)
	assert.True(t, seen.Own)
	assert.Contains(t, seen.Line, "Confirm within")
	seen = confirmStreamPayload{}
	require.NoError(t, json.Unmarshal(viewerOpen.Snapshot, &seen))
	assert.True(t, seen.Pending)
	assert.False(t, seen.Own)
	assert.Contains(t, seen.Line, "A confirmed commit by admin is pending")

	assert.Equal(t, contract.CommitTimedOut, awaitWindowEnd(t, ownerStream))
	assert.Equal(t, contract.CommitTimedOut, awaitWindowEnd(t, viewerStream))
}

// awaitWindowEnd answers the line of the first push that says the window is gone.
func awaitWindowEnd(t *testing.T, stream *protocol.ClientStream) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	for {
		data, ok, err := stream.Recv(ctx)
		require.NoError(t, err)
		require.True(t, ok)
		var payload confirmStreamPayload
		require.NoError(t, json.Unmarshal(data.Payload, &payload))
		if !payload.Pending {
			return payload.Line
		}
	}
}

// VALIDATES: a user whose change another user's forced commit discarded is told
// by the editor stream of the session that is open.
// PREVENTS: a change that disappears with no word to its author.
func TestEditorStreamTellsOfAForcedCommit(t *testing.T) {
	f := newCLISubsystemTestFixture(t)
	loser := enterSubsystemEditor(t, f, "saver")
	stream, _, err := loser.StreamOpen(t.Context(), protocol.StreamOpenRequest{Kind: protocol.StreamKindEditor})
	require.NoError(t, err)

	// The change comes from another session of the same user, because the
	// fixture's profile of that user refuses `set` over SSH.
	other, err := newSessionEditor(f.store, f.configPath, "saver", sessionOriginSSH, nil)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, other.Close()) })
	_, err = other.ExecuteConfigCommand(contract.ConfigCommandRequest{Line: "set system host from-saver"})
	require.NoError(t, err)

	winner := enterSubsystemEditor(t, f, "admin")
	execSubsystemLine(t, winner, "set system host from-admin")
	execSubsystemLine(t, winner, "commit now force")

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	for {
		data, ok, recvErr := stream.Recv(ctx)
		require.NoError(t, recvErr)
		require.True(t, ok)
		var news editorStreamPayload
		require.NoError(t, json.Unmarshal(data.Payload, &news))
		if news.Notice == "" {
			continue
		}
		assert.Contains(t, news.Notice, "discarded by admin's forced commit")
		assert.True(t, news.Changed)
		return
	}
}
