package cli

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
)

// resumeEarlierStart is the start of the session every resume test loses. A
// fixed start gives it an id no later session can share: ids have one-second
// resolution.
var resumeEarlierStart = time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)

// resumeSessionEditor opens a session editor the way a daemon session does and
// leaves its changes unsaved when the test ends, as a dropped connection does.
func resumeSessionEditor(t *testing.T, store storage.Storage, configPath, user string, start time.Time) *Editor {
	t.Helper()
	ed, err := NewSessionEditor(SessionEditorSpec{
		Store:      store,
		ConfigPath: configPath,
		User:       user,
		Origin:     "ssh",
		Start:      start,
	})
	require.NoError(t, err)
	t.Cleanup(func() { ed.Close() }) //nolint:errcheck // test cleanup
	return ed
}

// TestResumeEarlierSessionTakesUnsavedChanges covers the reconnect after an SSH
// drop: the lost session typed a change and never ran `save`.
//
// VALIDATES: ResumeEarlierSession moves the unsaved change of an earlier session
// of the same account and origin to the new session, which then lists it as
// its own and commits it.
// PREVENTS: a reconnected operator unable to commit their own earlier work.
// ResumeSessionChanges read only the draft, so with no draft it failed "read draft",
// and with one it left the change file's assignments with the lost session.
func TestResumeEarlierSessionTakesUnsavedChanges(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)
	store := newTestTreeStore(t, configPath)

	lost := resumeSessionEditor(t, store, configPath, "thomas", resumeEarlierStart)
	require.NoError(t, lost.SetValue([]string{"bgp"}, "router-id", "5.6.7.8"))

	reopened := resumeSessionEditor(t, store, configPath, "thomas", resumeEarlierStart.Add(time.Hour))
	require.Equal(t, []string{lost.SessionID()}, reopened.ResumableSessions(),
		"the lost session is not offered, so this case proves nothing")
	require.Empty(t, reopened.PendingChanges(reopened.SessionID()),
		"the new session already owns a change before resuming")

	require.NoError(t, reopened.ResumeEarlierSession(lost.SessionID()))

	mine := reopened.PendingChanges(reopened.SessionID())
	require.Len(t, mine, 1, "the resumed change is not the new session's")
	assert.Equal(t, "5.6.7.8", mine[0].Value)
	assert.Empty(t, reopened.PendingChanges(lost.SessionID()), "the lost session still holds the change")
	assert.Empty(t, reopened.ResumableSessions(), "the resumed session is still offered")

	result, err := reopened.CommitSession()
	require.NoError(t, err)
	assert.Equal(t, 1, result.Applied, "the resumed change was not committed")
}

// TestResumeEarlierSessionRefusesOtherSessions covers the ids resume session must refuse.
//
// VALIDATES: another account's session, this session's own id and an id no
// session holds are refused, and the other account keeps its change.
// PREVENTS: one operator taking over another operator's pending work, and a
// mistyped id reading as a resume that happened.
func TestResumeEarlierSessionRefusesOtherSessions(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)
	store := newTestTreeStore(t, configPath)

	other := resumeSessionEditor(t, store, configPath, "thomasmore", resumeEarlierStart)
	require.NoError(t, other.SetValue([]string{"bgp"}, "router-id", "5.6.7.8"))

	mine := resumeSessionEditor(t, store, configPath, "thomas", resumeEarlierStart.Add(time.Hour))
	assert.Empty(t, mine.ResumableSessions(), "another account's session is offered")

	for _, sessionID := range []string{other.SessionID(), mine.SessionID(), "thomas@ssh%2024-01-01T00:00:00Z"} {
		err := mine.ResumeEarlierSession(sessionID)
		require.Error(t, err, "resume session %s", sessionID)
		assert.Contains(t, err.Error(), "nothing to resume", "resume session %s", sessionID)
	}
	assert.Len(t, mine.PendingChanges(other.SessionID()), 1, "the other account lost its change")
	assert.Empty(t, mine.PendingChanges(mine.SessionID()), "a refused resume changed this session")
}

// resumeModels answers the model of a session reopened by alice after her
// earlier session set a credential and an ordinary leaf and was lost, with the
// earlier session's id.
func resumeModels(t *testing.T) (reopened *Model, lostID string) {
	t.Helper()
	configPath := filepath.Join(t.TempDir(), "test.conf")
	require.NoError(t, os.WriteFile(configPath, []byte(testValidBGPConfig), 0o600))
	store := newTestTreeStore(t, configPath)

	lost, err := NewModel(resumeSessionEditor(t, store, configPath, "alice", resumeEarlierStart), FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	_, err = lost.dispatchCommand("set system authentication user carol plaintext-password " + typedCLISecret)
	require.NoError(t, err)
	_, err = lost.dispatchCommand("set bgp router-id 10.9.8.7")
	require.NoError(t, err)

	model, err := NewModel(resumeSessionEditor(t, store, configPath, "alice", resumeEarlierStart.Add(time.Hour)), FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	return &model, lost.editor.SessionID()
}

// TestResumeOfferAndCommandMaskSecrets covers what the operator reads when the
// session opens and when `resume session all` answers.
//
// VALIDATES: the offer names the earlier session, its changes and both
// commands; `resume session all` moves the changes to this session; neither text
// carries the credential the earlier session typed.
// PREVENTS: resume unreachable from the editor, and the offer or the answer
// printing a credential.
func TestResumeOfferAndCommandMaskSecrets(t *testing.T) {
	model, lostID := resumeModels(t)

	model.OfferResume()
	offer := model.ViewportContent()
	assert.Contains(t, offer, "resume session "+lostID)
	assert.Contains(t, offer, "discard session "+lostID)
	assert.Contains(t, offer, "resume session all")
	assert.Contains(t, offer, "10.9.8.7", "the offer does not show the ordinary change")
	assert.Contains(t, offer, config.SecretDataPlaceholder, "the offer wrote no placeholder")
	assert.NotContains(t, offer, typedCLISecretTail, "the offer published the credential")

	result, err := model.dispatchCommand("resume session all")
	require.NoError(t, err)
	assert.Contains(t, result.output, "10.9.8.7")
	assert.Contains(t, result.output, config.SecretDataPlaceholder)
	assert.NotContains(t, result.output, typedCLISecretTail, "the answer published the credential")
	assert.Equal(t, "Resumed 2 pending changes from 1 earlier session", result.statusMessage)

	assert.Len(t, model.editor.PendingChanges(model.editor.SessionID()), 2)
	assert.Empty(t, model.editor.ResumableSessions())

	_, err = model.dispatchCommand("resume session all")
	require.Error(t, err, "a second resume session all found something to resume")
}

// TestResumeNeedsTheSetPermission covers a user whose profile refuses `set`.
//
// VALIDATES: the editor asks for `config set`, a refused user is offered
// nothing and `resume session` is refused, and the earlier session keeps its changes.
// PREVENTS: resume as a way around a profile that forbids changing the
// candidate.
func TestResumeNeedsTheSetPermission(t *testing.T) {
	model, lostID := resumeModels(t)
	var asked []string
	model.SetConfigAuthorizer(func(permission string) bool {
		asked = append(asked, permission)
		return false
	}, "")

	model.OfferResume()
	assert.NotContains(t, model.ViewportContent(), lostID, "a refused user was offered the resume")

	_, err := model.dispatchCommand("resume session " + lostID)
	require.Error(t, err)
	assert.Contains(t, asked, "config set")
	assert.Equal(t, []string{lostID}, model.editor.ResumableSessions(), "a refused resume moved the changes")
}

// TestResumeDeclinedLeavesTheSessionListed covers an operator who reads the
// offer and types something else.
//
// VALIDATES: without `resume session` the earlier session keeps its changes and `show sessions`
// keeps listing it.
// PREVENTS: the offer itself taking over or dropping anything.
func TestResumeDeclinedLeavesTheSessionListed(t *testing.T) {
	model, lostID := resumeModels(t)
	model.OfferResume()

	sessions, err := model.dispatchCommand("show sessions")
	require.NoError(t, err)
	assert.Contains(t, sessions.output, lostID+" - 2 pending changes")
	assert.Empty(t, model.editor.PendingChanges(model.editor.SessionID()))
}
