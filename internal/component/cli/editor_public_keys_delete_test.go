// Design: docs/architecture/config/change-file-structural-ops.md -- a refused edit records no structural op.
// Related: editor_commands.go -- DeleteByPath refuses a path the schema cannot resolve.

package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const publicKeyK1 = "system authentication user alice public-keys k1"

// TestDeleteLeafWithValueRefusedWithoutRecording drives the operator's mistake
// of typing a leaf's value after `delete`.
//
// VALIDATES: the refused delete leaves the per-user change file as it was, so
// review, commit and discard keep working afterwards.
// PREVENTS: a `delete-container` op addressed past a scalar leaf being written
// before the refusal, poisoning `show | compare` and `discard all`.
func TestDeleteLeafWithValueRefusedWithoutRecording(t *testing.T) {
	fixture := newWindowFixture(t)
	model := fixture.model(t, "thomas")
	_, err := model.dispatchCommand("set " + publicKeyK1 + " type ssh-ed25519")
	require.NoError(t, err)
	changePath := ChangePath(fixture.configPath, "thomas")
	before, err := fixture.store.ReadFile(changePath)
	require.NoError(t, err)

	_, err = model.dispatchCommand("delete " + publicKeyK1 + " type ssh-ed25519")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "type")
	assert.Contains(t, err.Error(), "single value")

	after, err := fixture.store.ReadFile(changePath)
	require.NoError(t, err)
	assert.Equal(t, string(before), string(after), "a refused delete must not touch the change file")

	result, err := model.dispatchCommand("show | compare")
	require.NoError(t, err)
	assert.NotContains(t, result.output+result.statusMessage, "could not be compared")

	_, err = model.dispatchCommand("discard all")
	require.NoError(t, err)
	assert.Empty(t, model.editor.PendingChanges(model.editor.SessionID()))
}

// TestDeleteUnknownSettingRefusedWithoutRecording covers the sibling mistake:
// a name the schema does not define under a list entry.
//
// VALIDATES: an unknown schema name is refused before any write-through.
// PREVENTS: a structural op naming a node the schema lacks.
func TestDeleteUnknownSettingRefusedWithoutRecording(t *testing.T) {
	fixture := newWindowFixture(t)
	model := fixture.model(t, "thomas")
	_, err := model.dispatchCommand("set " + publicKeyK1 + " type ssh-ed25519")
	require.NoError(t, err)
	changePath := ChangePath(fixture.configPath, "thomas")
	before, err := fixture.store.ReadFile(changePath)
	require.NoError(t, err)

	_, err = model.dispatchCommand("delete " + publicKeyK1 + " flavor")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "flavor")

	after, err := fixture.store.ReadFile(changePath)
	require.NoError(t, err)
	assert.Equal(t, string(before), string(after))
}

// TestDiscardAllRecoversFromUnresolvableOp starts from a change file already
// poisoned by an earlier build: beside a created public key, it holds a delete
// op addressed past that key's scalar leaf. The op belongs to this session, or
// to an earlier session of the same account that also created the key. The
// draft is saved, so discard has a materialization to prune.
//
// VALIDATES: `discard all` still drops this session's intent.
// PREVENTS: an operator locked out of discarding their own session.
func TestDiscardAllRecoversFromUnresolvableOp(t *testing.T) {
	for _, earlier := range []bool{false, true} {
		name := "this session"
		if earlier {
			name = "earlier session"
		}
		t.Run(name, func(t *testing.T) {
			fixture := newWindowFixture(t)
			owner := fixture.model(t, "thomas")
			if earlier {
				owner.editor.SetSession(earlierSession(owner.editor.session, time.Hour))
			}
			_, err := owner.dispatchCommand("set " + publicKeyK1)
			require.NoError(t, err)
			_, err = owner.dispatchCommand("set " + publicKeyK1 + " type ssh-ed25519")
			require.NoError(t, err)
			require.NoError(t, owner.editor.SaveDraft())
			changePath := ChangePath(fixture.configPath, "thomas")
			data, err := fixture.store.ReadFile(changePath)
			require.NoError(t, err)
			session := owner.editor.session
			poisoned := string(data) + "#" + session.User + " @" + session.Origin + " %" +
				session.StartTime.UTC().Format(time.RFC3339) +
				" delete-container " + publicKeyK1 + " type ssh-ed25519\n"
			require.NoError(t, fixture.store.WriteFile(changePath, []byte(poisoned), 0o600))

			model := owner
			if earlier {
				model = fixture.model(t, "thomas")
			}
			_, err = model.dispatchCommand("discard all")
			require.NoError(t, err)
			assert.Empty(t, model.editor.PendingChanges(model.editor.SessionID()))
		})
	}
}

// earlierSession answers a session of the same account and origin that began
// ago before current, so two sessions in one test hold distinct identities.
func earlierSession(current *EditSession, ago time.Duration) *EditSession {
	start := current.StartTime.Add(-ago)
	return &EditSession{
		User:      current.User,
		Origin:    current.Origin,
		ID:        current.User + "@" + current.Origin + "%" + start.UTC().Format(time.RFC3339),
		StartTime: start,
	}
}

// TestCommitAfterDeletingDraftOnlyEntry deletes a public key whose user exists
// only in the session, then adds another key to that user and commits.
//
// VALIDATES: the committed config holds k2 and not k1.
// PREVENTS: commit refusing a delete-entry op whose parent the committed
// config does not hold.
func TestCommitAfterDeletingDraftOnlyEntry(t *testing.T) {
	for _, force := range []bool{false, true} {
		name := "commit now"
		if force {
			name = "commit now force"
		}
		t.Run(name, func(t *testing.T) {
			fixture := newWindowFixture(t)
			model := fixture.model(t, "thomas")
			_, err := model.dispatchCommand("set " + publicKeyK1 + " type ssh-ed25519")
			require.NoError(t, err)
			_, err = model.dispatchCommand("delete " + publicKeyK1)
			require.NoError(t, err)
			_, err = model.dispatchCommand("set system authentication user alice public-keys k2 type ssh-ed25519")
			require.NoError(t, err)
			result, err := model.dispatchCommand(name)
			require.NoError(t, err)
			require.NotContains(t, result.statusMessage, "blocked", result.output)
			require.NotContains(t, result.statusMessage, "fail", result.output)
			active := fixture.active(t)
			assert.Contains(t, active, "k2")
			assert.False(t, strings.Contains(active, "k1"), "deleted key was committed: %s", active)
		})
	}
}

// TestSessionDeleteUnderMissingParentRecordsNothing deletes a container, a
// list and a list entry under parents the schema defines and the session's
// tree does not hold.
//
// VALIDATES: each refusal leaves the per-user change file as it was.
// PREVENTS: the write-through persisting its structural op before it looks
// for the parent, then refusing.
func TestSessionDeleteUnderMissingParentRecordsNothing(t *testing.T) {
	fixture := newWindowFixture(t)
	model := fixture.model(t, "thomas")
	ed := model.editor
	require.NoError(t, ed.SetValue([]string{"system"}, "host", "pending"))
	changePath := ChangePath(fixture.configPath, "thomas")
	before, err := fixture.store.ReadFile(changePath)
	require.NoError(t, err)

	missingUser := []string{"system", "authentication", "user", "nobody"}
	require.ErrorIs(t, ed.DeleteListEntry(missingUser, "public-keys", "k9"), errPathNotFound)
	require.ErrorIs(t, ed.DeleteList(missingUser, "public-keys"), errPathNotFound)
	require.ErrorIs(t, ed.DeleteContainer([]string{"bgp", "peer", "nonexistent"}, "timer"), errPathNotFound)

	after, err := fixture.store.ReadFile(changePath)
	require.NoError(t, err)
	assert.Equal(t, string(before), string(after), "a refused delete must not touch the change file")
}
