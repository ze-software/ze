//go:build ze_ssh

// Related: cli_subsystem_streams.go -- confirmWindowView
// Related: cli_subsystem_editor_stream.go -- editorStreamPayload

package hub

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/cli/protocol"
	"github.com/ze-software/ze/internal/component/config/confirm"
)

// stuckRecorder is a store that does not remove the record of a window while stuck is set.
type stuckRecorder struct{ stuck atomic.Bool }

func (*stuckRecorder) Save(confirm.Pending) error { return nil }

func (r *stuckRecorder) Clear() error {
	if r.stuck.Load() {
		return errors.New("the disk is read-only")
	}
	return nil
}

// TestConfirmStreamTellsThatTheKeepFailed lets the period of a monitored commit end well
// over a store that refuses to remove its record.
//
// VALIDATES: spec-commit-monitored AC-9 at the daemon: the confirm stream says
// keep-failed while the window stays open, with the line that says what to type, and says
// it no more once the owner has accepted.
// PREVENTS: `ze cli` that shows "heartbeat ok" for a commit that a restart rolls back.
func TestConfirmStreamTellsThatTheKeepFailed(t *testing.T) {
	recorder := &stuckRecorder{}
	recorder.stuck.Store(true)
	window := confirm.NewWindow(func([]byte) error { return nil }, recorder)
	previous := daemonConfirmWindow.Swap(window)
	t.Cleanup(func() {
		daemonConfirmWindow.Store(previous)
		window.Stop()
	})
	monitor := confirm.Monitor{Heartbeat: answeredHeartbeat{}, Interval: 50 * time.Millisecond, LossLimit: 255}
	require.NoError(t, window.Monitored("admin", 300*time.Millisecond, false, monitor, confirm.Commit{
		Snapshot: func() ([]byte, error) { return []byte(cliSubsystemSeedConfig), nil },
		Apply:    func() error { return nil },
	}))

	view := confirmWindowView{viewer: "admin", ended: func() {}}
	look := func() confirmStreamPayload {
		raw, err := view.snapshotJSON()
		require.NoError(t, err)
		var payload confirmStreamPayload
		require.NoError(t, json.Unmarshal(raw, &payload))
		return payload
	}
	require.Eventually(t, func() bool {
		status, open := window.Status()
		return open && status.KeepFailed != nil
	}, 20*time.Second, 5*time.Millisecond)
	payload := look()
	assert.True(t, payload.KeepFailed)
	assert.True(t, payload.Pending)
	assert.True(t, payload.Monitored)
	assert.False(t, payload.RevertFailed)
	assert.Contains(t, payload.Line, "could not be made permanent")
	assert.Contains(t, payload.Line, "'commit accept'")

	// The worker can have tried again and kept the commit before this accept, which then
	// finds no window. Either way the window is over.
	recorder.stuck.Store(false)
	if err := window.Accept("admin"); err != nil {
		require.ErrorIs(t, err, confirm.ErrNoWindow)
	}
	payload = look()
	assert.False(t, payload.KeepFailed)
	assert.False(t, payload.Pending)
}

// TestEditorStreamTellsTheEndOfAWindow lets a confirmed commit time out while another user
// has the editor stream open and no confirm stream.
//
// VALIDATES: spec-commit-monitored AC-2 at the daemon: the editor stream brings how the
// window ended in a field of its own, apart from the notice.
// PREVENTS: an end that `ze cli` takes for a notice, and leaves under an old error.
func TestEditorStreamTellsTheEndOfAWindow(t *testing.T) {
	f := newCLISubsystemTestFixture(t)
	owner := enterSubsystemEditor(t, f, "admin")
	viewer := enterSubsystemEditor(t, f, "saver")
	execSubsystemLine(t, owner, "set system host on-probation")
	execSubsystemLine(t, owner, "commit confirmed 5")
	stream, opened, err := viewer.StreamOpen(t.Context(), protocol.StreamOpenRequest{Kind: protocol.StreamKindEditor})
	require.NoError(t, err)
	var news editorStreamPayload
	require.NoError(t, json.Unmarshal(opened.Snapshot, &news))
	require.True(t, news.ConfirmPending, "the stream saw the window open")

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	for {
		data, ok, recvErr := stream.Recv(ctx)
		require.NoError(t, recvErr)
		require.True(t, ok)
		news = editorStreamPayload{}
		require.NoError(t, json.Unmarshal(data.Payload, &news))
		assert.NotContains(t, news.Notice, contract.CommitTimedOut)
		if news.WindowEnd == "" {
			continue
		}
		assert.Equal(t, contract.CommitTimedOut, news.WindowEnd)
		assert.True(t, news.Changed)
		return
	}
}
