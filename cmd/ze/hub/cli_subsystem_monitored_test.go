//go:build ze_ssh

// Related: cli_subsystem_streams.go -- confirmWindowView.
// Related: cli_subsystem.go -- Hello.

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
	"github.com/ze-software/ze/internal/component/config/confirm"
)

// answeredHeartbeat is a client that stays reachable and whose new login worked.
type answeredHeartbeat struct{}

func (answeredHeartbeat) Exchange(_ context.Context, apply uint64) (confirm.HeartbeatAnswer, error) {
	return confirm.HeartbeatAnswer{Apply: apply, LoggedIn: true}, nil
}

// TestSessionLearnsThatTheWindowIsMonitored opens a monitored and then a confirmed
// window, and reads what `ze cli` gets of each.
//
// VALIDATES: spec-commit-monitored AC-9 and AC-13 at the daemon: the hello answer and the
// confirm stream say that the open window is monitored, and only then; the owner's line
// holds the heartbeat, and another user reads whose monitored commit it is. An accept
// typed elsewhere is reported in the words of a monitored commit.
// PREVENTS: a client that tells the owner of a monitored commit to confirm it.
func TestSessionLearnsThatTheWindowIsMonitored(t *testing.T) {
	f := newCLISubsystemTestFixture(t)
	window := daemonConfirmWindow.Load()
	require.NotNil(t, window)
	commit := confirm.Commit{
		Snapshot: func() ([]byte, error) { return []byte(cliSubsystemSeedConfig), nil },
		Apply:    func() error { return nil },
	}
	monitor := confirm.Monitor{Heartbeat: answeredHeartbeat{}, Interval: time.Second, LossLimit: 3}
	require.NoError(t, window.Monitored("admin", time.Minute, false, monitor, commit))

	hello := func() protocol.HelloResponse {
		resp, err := f.openSession(t, "admin").Hello(t.Context(), protocol.HelloRequest{
			ProtocolVersion: protocol.ProtocolVersion,
			Mode:            sshclient.CLIModeEdit,
		})
		require.NoError(t, err)
		return resp
	}
	open := func(user string) (*protocol.ClientStream, confirmStreamPayload) {
		stream, resp, err := enterSubsystemEditor(t, f, user).StreamOpen(t.Context(),
			protocol.StreamOpenRequest{Kind: protocol.StreamKindConfirm})
		require.NoError(t, err)
		var payload confirmStreamPayload
		require.NoError(t, json.Unmarshal(resp.Snapshot, &payload))
		return stream, payload
	}

	greeting := hello()
	assert.True(t, greeting.ConfirmPending)
	assert.True(t, greeting.ConfirmMonitored)
	ownerStream, owner := open("admin")
	assert.True(t, owner.Pending)
	assert.True(t, owner.Own)
	assert.True(t, owner.Monitored)
	assert.NotZero(t, owner.Apply)
	assert.Contains(t, owner.Line, "s left, "+contract.MonitoredHeartbeatOK)
	_, other := open("saver")
	assert.True(t, other.Monitored)
	assert.False(t, other.Own)
	assert.Equal(t, owner.Apply, other.Apply)
	assert.Contains(t, other.Line, "A monitored commit by admin is pending")

	require.NoError(t, window.Accept("admin"))
	assert.Equal(t, contract.MonitoredClosedElsewhere, awaitWindowEnd(t, ownerStream))

	require.NoError(t, window.Confirmed("admin", time.Minute, false, commit))
	assert.False(t, hello().ConfirmMonitored)
	_, confirmed := open("admin")
	assert.True(t, confirmed.Pending)
	assert.False(t, confirmed.Monitored)
	assert.Zero(t, confirmed.Apply)
	require.NoError(t, window.Accept("admin"))
}
