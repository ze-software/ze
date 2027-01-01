// Related: model_shared_news.go -- the editor stream's client half.
// Related: remote_views_streams.go -- the confirm stream's status line.

package cli

import (
	"encoding/json"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/cli/protocol"
)

// openSharedNewsSession opens a session that is in configuration mode. The caller
// MUST close it with defer: a cleanup runs after the context of the test ended, and
// the server of openTestProtocolPair has closed the connection by then.
func openSharedNewsSession(t *testing.T, backend *remoteViewsMockBackend) *RemoteModelSession {
	t.Helper()
	sess, err := NewRemoteModelSession(t.Context(), openTestProtocolPair(t, backend), RemoteSessionOptions{
		Mode:           "operational",
		TermCols:       100,
		TermRows:       30,
		SchemaCacheDir: t.TempDir(),
	})
	require.NoError(t, err)
	require.NotNil(t, sess.remoteEd)
	require.NoError(t, sess.remoteEd.EnterConfig(t.Context()))
	sess.model.SetMode(ModeConfig)
	sess.model.showConfigContent()
	return sess
}

// VALIDATES: a push of the editor stream puts its notice on the status line and
// the daemon's present candidate on the screen, with no command typed.
// PREVENTS: a discard by another user's forced commit that the user never reads.
func TestRemoteEditorNewsReachesTheScreen(t *testing.T) {
	backend := newRemoteViewsMockBackend()
	sess := openSharedNewsSession(t, backend)
	defer func() { assert.NoError(t, sess.Close()) }()
	stream := backend.awaitOpen(t, protocol.StreamKindEditor)

	backend.mu.Lock()
	backend.lines = []string{"bgp {", "    router-id 5.6.7.8", "}"}
	backend.mu.Unlock()
	const notice = "Your change at bgp router-id was discarded by admin's forced commit"
	raw, err := json.Marshal(remoteEditorNews{Notice: notice, Changed: true})
	require.NoError(t, err)
	stream.emit(protocol.PushData{Payload: raw})
	require.Eventually(t, func() bool {
		sess.remoteEd.watch.mu.Lock()
		defer sess.remoteEd.watch.mu.Unlock()
		return sess.remoteEd.watch.news.Changed
	}, 2*time.Second, 5*time.Millisecond)

	m := sess.Model()
	nextM, cmd := m.Update(draftPollMsg{})
	m = mustModel(t, nextM)
	require.NotNil(t, cmd)
	batch, ok := cmd().(tea.BatchMsg)
	require.True(t, ok, "the news runs beside the next tick")
	applied := false
	for _, each := range batch {
		msg, isNews := each().(remoteNewsMsg)
		if !isNews {
			continue
		}
		applied = true
		require.NoError(t, msg.err, "the candidate is fetched again")
		nextM, _ = m.Update(msg)
		m = mustModel(t, nextM)
	}
	require.True(t, applied)
	assert.Equal(t, notice, m.StatusMessage())
	assert.Contains(t, m.ViewportContent(), "5.6.7.8")
	assert.False(t, m.dispatch.busy(), "the turn of the news must end")
}

// VALIDATES: only the owner of a confirmed commit reads the local countdown, and
// the end of a window is told in the daemon's words.
// PREVENTS: another user invited to `commit accept` a window that is not theirs,
// and a deadline revert reported as closed by another session.
func TestRemoteConfirmStatusFollowsTheDaemon(t *testing.T) {
	push := func(t *testing.T, c *remoteConfirmTracker, payload remoteConfirmStreamPayload) remoteConfirmState {
		t.Helper()
		raw, err := json.Marshal(payload)
		require.NoError(t, err)
		c.mu.Lock()
		c.applyPayloadLocked(raw)
		c.mu.Unlock()
		return c.Snapshot()
	}
	const theirs = "A confirmed commit by admin is pending: 57s left."

	tracker := newRemoteConfirmTracker(t.Context(), nil, nil)
	open := push(t, tracker, remoteConfirmStreamPayload{Pending: true, RemainingSec: 57, User: "admin", Line: theirs})
	assert.Equal(t, theirs, open.status(57))
	own := push(t, tracker, remoteConfirmStreamPayload{Pending: true, RemainingSec: 57, User: "admin", Line: "stale", Own: true})
	assert.Equal(t, contract.ConfirmWithin(56), own.status(56))
	ended := push(t, tracker, remoteConfirmStreamPayload{Line: contract.CommitTimedOut})
	assert.Equal(t, contract.CommitTimedOut, ended.endStatus)
}

// VALIDATES: pending changes ask no question once the daemon says that leaving
// loses nothing, and still ask without it.
func TestRemoteExitAsksOnlyWhenSomethingIsLost(t *testing.T) {
	backend := &RemoteEditorBackend{entered: true, gutter: protocol.DiffGutterSummary{Added: 1}}
	assert.True(t, backend.HasPendingChanges())
	backend.exitSafe = true
	assert.False(t, backend.HasPendingChanges())
	assert.True(t, backend.Dirty(), "the header still shows the candidate as modified")
}

// VALIDATES: a session editor greets its user by name.
func TestWelcomeStatusNamesTheUser(t *testing.T) {
	assert.Equal(t, "welcome to ze, admin!", welcomeStatus("admin"))
	assert.Equal(t, "welcome to ze!", welcomeStatus(""))
}

// VALIDATES: a leaf that only the daemon's schema names is completed by the
// daemon, as a leaf of an external plugin is.
// PREVENTS: Tab offering only a type hint for a reference an external plugin
// declared.
func TestRemoteCompleterAsksForAnExternalLeaf(t *testing.T) {
	yangJSON, err := json.Marshal(yangSchemaRootJSON{Nodes: []yangSchemaNodeJSON{{
		Name: "acme-access", Kind: "container",
		Children: []yangSchemaNodeJSON{{Name: "from", Kind: "leaf", Type: "string"}},
	}}})
	require.NoError(t, err)
	bundle := protocol.SchemaGetResponse{YANGSchema: json.RawMessage(yangJSON)}
	bundle.SchemaHash, err = ComputeSchemaBundleHash(bundle)
	require.NoError(t, err)
	backend := &completerMockBackend{
		bundle: bundle,
		completeFn: func(protocol.CmdCompleteRequest) (protocol.CmdCompleteResponse, error) {
			return protocol.CmdCompleteResponse{Candidates: []protocol.CompletionItem{
				{Text: "@noc", Type: completionValue},
				{Text: "@north", Type: completionValue},
			}}, nil
		},
	}
	rc, err := NewRemoteCompleter(t.Context(), openTestProtocolPair(t, backend), bundle, false)
	require.NoError(t, err)
	assert.Equal(t, []string{"@noc", "@north"}, completionTextSlice(rc.CompleteConfig("set acme-access from @n", nil)))
}
