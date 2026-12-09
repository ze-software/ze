// Design: docs/architecture/config/change-file-structural-ops.md -- a refused edit records no structural op.
// Related: editor_commands.go -- DeleteByPath refuses a path the schema cannot resolve.

package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/component/config/storage"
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
// only in the session, then adds another key to that user and commits. The key
// is created by the committing session itself, or by an earlier session of
// the same account (saved to the draft or not) that a new SSH session
// resumes, as the appliance does after a reconnect.
//
// VALIDATES: the committed config holds k2 and not k1.
// PREVENTS: commit refusing a delete-entry op whose parent the committed
// config does not hold.
func TestCommitAfterDeletingDraftOnlyEntry(t *testing.T) {
	for _, who := range []string{"same session", "earlier session unsaved", "earlier session saved"} {
		for _, command := range []string{"commit now", "commit now force"} {
			t.Run(who+"/"+command, func(t *testing.T) {
				fixture := newWindowFixture(t)
				creator := fixture.model(t, "thomas")
				if who != "same session" {
					creator.editor.SetSession(earlierSession(creator.editor.session, time.Hour))
				}
				_, err := creator.dispatchCommand("set " + publicKeyK1 + " type ssh-ed25519")
				require.NoError(t, err)
				if who == "earlier session saved" {
					require.NoError(t, creator.editor.SaveDraft())
				}
				model := creator
				if who != "same session" {
					model = resumedSessionModel(t, fixture, "thomas")
				}
				_, err = model.dispatchCommand("delete " + publicKeyK1)
				require.NoError(t, err)
				_, err = model.dispatchCommand("set system authentication user alice public-keys k2 type ssh-ed25519")
				require.NoError(t, err)
				result, err := model.dispatchCommand(command)
				require.NoError(t, err)
				require.NotContains(t, result.statusMessage, "blocked", result.output)
				require.NotContains(t, result.statusMessage, "fail", result.output)
				active := fixture.active(t)
				assert.Contains(t, active, "k2")
				assert.False(t, strings.Contains(active, "k1"), "deleted key was committed: %s", active)
			})
		}
	}
}

// resumedSessionModel opens a session for user the way the SSH server does:
// an isolated editor that resumes the account's pending changes, whose
// commits reach the fixture's daemon.
func resumedSessionModel(t *testing.T, fixture *windowFixture, user string) *Model {
	t.Helper()
	ed, err := NewIsolatedEditorWithStorage(fixture.store, fixture.configPath)
	require.NoError(t, err)
	t.Cleanup(func() { ed.Close() }) //nolint:errcheck,gosec // test cleanup
	ed.SetReloadNotifier(func() error { return storage.PromoteCandidate(fixture.store, fixture.configPath) })
	ed.SetConfirmWindow(func() *confirm.Window { return fixture.window })
	ed.SetSession(NewEditSession(user, "ssh"))
	require.NoError(t, ed.ResumeSession())
	model, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	return &model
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

// TestPublicKeyNamedDefaultShowsItsKey sets a public key the operator named
// `default`, then reads it back on the screen, in the change view and in the
// committed file.
//
// VALIDATES: `show`, `show | compare` and the committed config name the key
// `default`.
// PREVENTS: the key named `default` printing as `public-keys { type ... }`,
// which hides which key the operator set.
func TestPublicKeyNamedDefaultShowsItsKey(t *testing.T) {
	fixture := newWindowFixture(t)
	model := fixture.model(t, "thomas")
	_, err := model.dispatchCommand("set system authentication user alice public-keys default type ssh-ed25519")
	require.NoError(t, err)

	for _, command := range []string{"show system", "show | compare"} {
		result, err := model.dispatchCommand(command)
		require.NoError(t, err)
		shown := result.output
		if result.configView != nil {
			shown = result.configView.content
		}
		assert.Contains(t, shown, "public-keys default", "%s:\n%s", command, shown)
	}

	result, err := model.dispatchCommand("commit now")
	require.NoError(t, err)
	require.NotContains(t, result.statusMessage, "fail", result.output)
	active := fixture.active(t)
	assert.True(t, strings.Contains(active, "public-keys default") || strings.Contains(active, "default ssh-ed25519"),
		"committed config hides the key:\n%s", active)
}

// appendUnresolvableDelete appends to the account's change file the record an
// earlier build wrote for `delete ... k1 type ssh-ed25519`: a structural
// deletion, stamped with owner's session, addressed past the scalar leaf
// `type`, which no schema path resolves.
func appendUnresolvableDelete(t *testing.T, fixture *windowFixture, owner *Model) {
	t.Helper()
	changePath := ChangePath(fixture.configPath, owner.editor.session.User)
	data, err := fixture.store.ReadFile(changePath)
	require.NoError(t, err)
	session := owner.editor.session
	poisoned := string(data) + "#" + session.User + " @" + session.Origin + " %" +
		session.StartTime.UTC().Format(time.RFC3339) +
		" delete-container " + publicKeyK1 + " type ssh-ed25519\n"
	require.NoError(t, fixture.store.WriteFile(changePath, []byte(poisoned), 0o600))
}

// TestCompareUnreadableRecordNamesDiscard reviews pending changes that hold a
// record no schema path resolves, then follows the fix the refusal names.
//
// VALIDATES: `show | compare` names `discard all` as the fix, never `show
// doctor`, and running that fix leaves a review that works.
// PREVENTS: sending the operator to `show doctor`, which has no check for an
// unreadable pending change and reports unrelated findings.
func TestCompareUnreadableRecordNamesDiscard(t *testing.T) {
	fixture := newWindowFixture(t)
	model := fixture.model(t, "thomas")
	_, err := model.dispatchCommand("set " + publicKeyK1 + " type ssh-ed25519")
	require.NoError(t, err)
	appendUnresolvableDelete(t, fixture, model)

	result, err := model.dispatchCommand("show | compare")
	refusal := result.output + result.statusMessage
	if err != nil {
		refusal += err.Error()
	}
	assert.Contains(t, refusal, "cannot be read back", refusal)
	assert.Contains(t, refusal, "fix: discard all", refusal)
	assert.NotContains(t, refusal, "show doctor", refusal)

	_, err = model.dispatchCommand("discard all")
	require.NoError(t, err)
	result, err = model.dispatchCommand("show | compare")
	require.NoError(t, err)
	assert.NotContains(t, result.output+result.statusMessage, "could not be compared")
	assert.NotContains(t, result.output+result.statusMessage, "cannot be read back")
}
