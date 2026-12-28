// Design: docs/architecture/config/change-file-structural-ops.md -- what a forced commit took, until its owner was told
// Related: editor_overridden.go -- takenBy, joinOverridden, dropGoneLines
// Related: editor_overridden_change.go -- which change a line is
// Related: editor_overridden_test.go -- overriddenCase, and who finishes the discard

package cli

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
)

// overriddenRouterOf answers the router id of tree.
func overriddenRouterOf(tree *config.Tree) string {
	value, _ := tree.GetContainer("bgp").Get(overriddenLeaf)
	return value
}

// TestOverriddenIsPendingForNobody asks every list after a forced commit that
// stopped before its cleanup, while the colleague has not come back.
//
// VALIDATES: AC-51: no list, no offer to resume and no editor that opens has the
// change. A third operator commits the same setting without a conflict, and marie
// is told afterwards.
// PREVENTS: a commit refused over a change that no longer counts, and an offer to
// take up work that a forced commit discarded.
func TestOverriddenIsPendingForNobody(t *testing.T) {
	for _, saved := range []bool{false, true} {
		t.Run(map[bool]string{false: "unsaved", true: "saved"}[saved], func(t *testing.T) {
			c := overriddenStart(t, overriddenStored, saved)
			require.NoError(t, c.marie.DiscardSessionPath(append(savedReuseDummy("target"), "mtu")))
			require.Equal(t, []string{noteSecondRouter}, overriddenRouters(c.marie))
			overriddenStop(t, c.thomas)

			later, bob := c.login(t, overriddenOwner, 5), c.login(t, overriddenOther, 6)
			for name, ed := range map[string]*Editor{"marie": c.marie, "marie, later": later, "bob": bob} {
				assert.Empty(t, ed.PendingChanges(""), name)
				assert.Empty(t, ed.PendingChanges(c.marie.session.ID), name)
				assert.Empty(t, ed.SessionChanges(""), name)
				assert.Empty(t, ed.ActiveSessions(), name)
			}
			assert.Empty(t, later.ResumableSessions())
			assert.Equal(t, noteFirstRouter, overriddenRouterOf(later.tree))
			assert.Equal(t, noteFirstRouter, overriddenRouterOf(bob.tree))

			require.NoError(t, noteSetRouter(bob, overriddenThird))
			result, err := bob.CommitSession()
			require.NoError(t, err)
			require.Empty(t, result.Conflicts)
			noteRequireCommitted(t, bob, noteUnswapped(), overriddenThird)

			require.NoError(t, c.marie.SaveDraft())
			c.requireGone(t, c.marie)
		})
	}
}

// TestOverriddenIsNotInTheSavedDraft shows the saved draft before and after the
// publication of a forced commit. The colleague saved last, so hers is the value
// that a draft with both shows.
//
// VALIDATES: AC-51: with the commit published, what the editor and the offline
// commands show of the draft has the committed value. Before that, the change of
// the colleague is still saved and shows.
// PREVENTS: a comparison or an offline check of a configuration that no commit
// can produce any more.
func TestOverriddenIsNotInTheSavedDraft(t *testing.T) {
	c := &overriddenCase{}
	c.store, c.stopping, c.configPath = noteStopStore(t, overriddenStored)
	c.thomas = c.login(t, "thomas", 2)
	require.NoError(t, noteSetRouter(c.thomas, noteFirstRouter))
	require.NoError(t, c.thomas.SaveDraft())
	c.marie = c.login(t, overriddenOwner, 1)
	require.NoError(t, noteSetRouter(c.marie, noteSecondRouter))
	require.NoError(t, c.marie.SaveDraft())
	require.True(t, c.thomas.LoadDraft())

	requireShown := func(t *testing.T, committed, want string) {
		t.Helper()
		tree, present, err := c.thomas.savedDraftToShow()
		require.NoError(t, err)
		require.True(t, present)
		assert.Equal(t, want, overriddenRouterOf(tree))

		text, err := SavedDraftConfiguration([]byte(c.draft(t)), []byte(committed), c.thomas.schema)
		require.NoError(t, err)
		assert.Contains(t, string(text), "router-id "+want)
		assert.Equal(t, 1, strings.Count(string(text), overriddenLeaf))
	}

	content := overriddenStage(t, c.thomas)
	require.Len(t, c.record(t).Overridden, 1)
	requireShown(t, savedReplaySeed, noteSecondRouter)
	notePublish(t, c.thomas)
	requireShown(t, content, noteFirstRouter)
}

// TestOverriddenLeavesAStoredDraft has a third operator write the shared draft
// after a forced commit that stopped.
//
// VALIDATES: AC-51: whatever bob does, the settings he stores do not have the
// change of marie, and the line about it stays, so that she is told.
// PREVENTS: a change that a colleague's save puts back into the draft, and one
// that goes from the draft with nobody told.
func TestOverriddenLeavesAStoredDraft(t *testing.T) {
	for _, action := range []struct {
		name string
		act  func(*testing.T, *overriddenCase, *Editor)
	}{
		{"save", func(t *testing.T, _ *overriddenCase, bob *Editor) {
			t.Helper()
			draftRebuildSet(t, bob, "sibling", "mtu", "1600")
			require.NoError(t, bob.SaveDraft())
		}},
		{"discard all", func(t *testing.T, _ *overriddenCase, bob *Editor) {
			t.Helper()
			require.NoError(t, bob.DiscardSessionPath(nil))
		}},
		{"resume", func(t *testing.T, c *overriddenCase, _ *Editor) {
			t.Helper()
			require.NoError(t, c.login(t, overriddenOther, 6).ResumeSession())
		}},
	} {
		t.Run(action.name, func(t *testing.T) {
			c := overriddenStart(t, overriddenStored, true)
			bob := c.login(t, overriddenOther, 3)
			setHost(t, bob, "bob-edge")
			require.NoError(t, bob.SaveDraft())
			overriddenStop(t, c.thomas)
			require.Contains(t, savedDraftSettings(c.draft(t)), "#"+overriddenOwner+" ")

			action.act(t, c, bob)

			assert.NotContains(t, savedDraftSettings(c.draft(t)), "#"+overriddenOwner+" ")
			assert.True(t, config.MayHoldOverriddenChange([]byte(c.draft(t))), "marie was not told yet")
			assert.Empty(t, c.notices(t, overriddenOwner))
			require.NoError(t, c.marie.SaveDraft())
			c.requireGone(t, c.marie)
		})
	}
}

// TestOverriddenKeepsAValueTypedSince has the colleague set another value while
// the daemon applies the forced commit.
//
// VALIDATES: AC-51: only the change that the commit was forced over goes. The
// value she typed since stays pending, whoever finishes the discard.
// PREVENTS: a change taken from an operator that nobody was asked about.
func TestOverriddenKeepsAValueTypedSince(t *testing.T) {
	for _, byThomas := range []bool{false, true} {
		for _, saved := range []bool{false, true} {
			name := map[bool]string{false: "finished by marie", true: "finished by thomas"}[byThomas] +
				map[bool]string{false: "/unsaved", true: "/saved"}[saved]
			t.Run(name, func(t *testing.T) {
				c := overriddenStart(t, overriddenStored, saved)
				content := overriddenStage(t, c.thomas)
				require.NoError(t, noteSetRouter(c.marie, overriddenThird))
				notePublish(t, c.thomas)
				if byThomas {
					require.NoError(t, c.thomas.MarkCommittedContent(content))
				} else {
					require.NoError(t, c.marie.SaveDraft())
				}

				assert.Equal(t, []string{overriddenThird}, overriddenRouters(c.marie))
				assert.Contains(t, c.changeFile(t)+c.draft(t), overriddenThird)
				assert.NotContains(t, c.changeFile(t)+c.draft(t), noteSecondRouter)
				assert.False(t, config.MayHoldOverriddenChange([]byte(c.draft(t))))
				if !saved {
					assert.Empty(t, c.notices(t, overriddenOwner), "she replaced the change herself")
				}
			})
		}
	}
}

// TestOverriddenAfterAStoppedResume stops the resume of the colleague between
// her change file and the draft, while the forced commit runs.
//
// VALIDATES: AC-51: the change is found under the later session although the line
// names the earlier one, and it goes.
// PREVENTS: a discarded change that a dropped connection brings back.
func TestOverriddenAfterAStoppedResume(t *testing.T) {
	c := overriddenStart(t, overriddenStored, false)
	overriddenStage(t, c.thomas)
	c.stopAt(DraftPath(c.configPath), 2)
	require.ErrorIs(t, c.login(t, overriddenOwner, 5).ResumeSession(), errResumeStopped)
	c.goOn()
	require.Contains(t, c.changeFile(t), "%2025-01-01T05:00:00Z")
	require.NotContains(t, c.changeFile(t), "%2025-01-01T01:00:00Z")
	lines := c.record(t).Overridden
	require.Len(t, lines, 1)
	require.Equal(t, c.marie.session.ID, lines[0].Owner(), "the draft still names the earlier session")
	notePublish(t, c.thomas)

	later := c.login(t, overriddenOwner, 6)
	require.NoError(t, later.ResumeSession())
	c.requireGone(t, later)
}

// TestOverriddenTakesOneOfTwoEqualOperations has the colleague toggle one leaf
// twice in the same way, and a forced commit take one of the two.
//
// VALIDATES: AC-51: one line takes one operation. The other stays pending, in
// the lists too.
// PREVENTS: an operation lost because another one reads the same.
func TestOverriddenTakesOneOfTwoEqualOperations(t *testing.T) {
	c := &overriddenCase{}
	c.store, c.stopping, c.configPath = noteStopStore(t, overriddenStored)
	c.marie = c.login(t, overriddenOwner, 1)
	require.NoError(t, c.marie.DeactivateLeaf(savedReuseDummy("target"), "mtu"))
	text := strings.TrimSuffix(c.changeFile(t), "\n")
	require.NotContains(t, text, "\n", "one change, one line")
	require.NoError(t, c.store.WriteFile(ChangePath(c.configPath, overriddenOwner), []byte(text+"\n"+text+"\n"), 0o600))
	line, err := config.NewSettledOverriddenChange(text)
	require.NoError(t, err)
	draft, err := config.SerializeDraft(config.NewTree(), config.NewMetaTree(),
		&config.DraftRecord{Overridden: []config.OverriddenChange{line}}, c.marie.schema)
	require.NoError(t, err)
	require.NoError(t, c.store.WriteFile(DraftPath(c.configPath), []byte(draft), 0o600))

	want := []string{"deactivate interface dummy target mtu"}
	assert.Equal(t, want, pendingKinds(c.marie, c.marie.session.ID))
	require.NoError(t, c.marie.SaveDraft())
	assert.Equal(t, 1, strings.Count(c.changeFile(t), text))
	assert.Equal(t, want, pendingKinds(c.marie, c.marie.session.ID))
	assert.Len(t, c.notices(t, overriddenOwner), 1)
	assert.False(t, config.MayHoldOverriddenChange([]byte(c.draft(t))))
}

// TestOverriddenFollowsAResume has both operators come back in a later session
// after a forced commit that nobody can tell the end of.
//
// VALIDATES: AC-51, AC-41: the line then names both later sessions. When thomas
// answers with force, the change goes, and marie is told once.
// PREVENTS: a line about sessions that no longer exist, which nobody finishes.
func TestOverriddenFollowsAResume(t *testing.T) {
	c := overriddenStart(t, overriddenStored, false)
	overriddenStage(t, c.thomas)
	require.NoError(t, storage.ClearCandidate(c.store, c.configPath), "ze starts again")

	thomas := c.login(t, "thomas", 5)
	require.NoError(t, thomas.ResumeSession())
	marie := c.login(t, overriddenOwner, 6)
	require.NoError(t, marie.ResumeSession())

	lines := c.record(t).Overridden
	require.Len(t, lines, 1)
	committer, named := lines[0].Committer()
	assert.True(t, named)
	assert.Equal(t, thomas.session.ID, committer)
	assert.Equal(t, marie.session.ID, lines[0].Owner())
	assert.Equal(t, []string{noteSecondRouter}, overriddenRouters(marie), "nobody knows whether the commit applied")

	assert.Empty(t, overriddenForce(t, thomas, true))
	assert.Equal(t, []string{overriddenPath}, c.notices(t, overriddenOwner))
	assert.NotContains(t, c.changeFile(t), noteSecondRouter)
	assert.False(t, config.MayHoldOverriddenChange([]byte(c.draft(t))))
	assert.NotEmpty(t, marie.TakeDiscardNotice())
	assert.Empty(t, overriddenRouters(marie))
}

// TestOverriddenWithNoKnownEnd puts the earlier configuration back after a forced
// commit that did not finish, so nobody can tell whether it applied.
//
// VALIDATES: AC-41, AC-51: a change that is still in the files stays pending, and
// a commit of it names thomas. One that the cleanup already took stays out, and
// marie was told of it.
// PREVENTS: a change dropped for a commit that is not in use, and a silent loss.
func TestOverriddenWithNoKnownEnd(t *testing.T) {
	for _, saved := range []bool{false, true} {
		t.Run(map[bool]string{false: "still there, unsaved", true: "still there, saved"}[saved], func(t *testing.T) {
			c := overriddenStart(t, overriddenStored, saved)
			overriddenStop(t, c.thomas)
			noteRollback(t, c.thomas)
			require.Equal(t, noteNeither, noteStateNow(c.thomas, c.thomas.session.ID))

			assert.Equal(t, []string{noteSecondRouter}, overriddenRouters(c.marie))
			require.True(t, c.marie.LoadDraft())
			result, err := c.marie.CommitSession()
			require.NoError(t, err)
			require.Len(t, result.Conflicts, 1)
			assert.Equal(t, overriddenPath, result.Conflicts[0].Path)
			assert.Equal(t, "thomas", result.Conflicts[0].OtherUser)
			assert.Equal(t, []string{noteSecondRouter}, overriddenRouters(c.marie))
			assert.Empty(t, c.notices(t, overriddenOwner))
			noteRequireCommitted(t, c.marie, noteUnswapped(), noteSeedRouter)
		})
	}

	t.Run("taken already", func(t *testing.T) {
		c := overriddenStart(t, overriddenStored, false)
		c.stopAt(DraftPath(c.configPath), 3)
		overriddenForce(t, c.thomas, false)
		c.goOn()
		noteRollback(t, c.thomas)
		require.Equal(t, noteNeither, noteStateNow(c.thomas, c.thomas.session.ID))

		assert.Contains(t, c.marie.TakeDiscardNotice(), overriddenPath)
		assert.Empty(t, overriddenRouters(c.marie))
		require.NoError(t, c.marie.SaveDraft())
		assert.NotContains(t, c.changeFile(t), noteSecondRouter)
		assert.Equal(t, []string{overriddenPath}, c.notices(t, overriddenOwner))
	})
}

// TestOverriddenDiscardedByItsOwner has one of two colleagues discard her change
// herself, after a forced commit over both that nobody can tell the end of.
//
// VALIDATES: AC-51: her line goes with her change. That of bob stays, and so
// does his change.
// PREVENTS: a colleague whose change is taken later with no line, so that nobody
// tells him.
func TestOverriddenDiscardedByItsOwner(t *testing.T) {
	for name, path := range map[string][]string{"all": nil, "the path": {"bgp", overriddenLeaf}} {
		t.Run(name, func(t *testing.T) {
			c := overriddenStart(t, overriddenStored, false)
			bob := c.login(t, overriddenOther, 3)
			require.NoError(t, noteSetRouter(bob, overriddenThird))
			overriddenStage(t, c.thomas)
			require.NoError(t, storage.ClearCandidate(c.store, c.configPath), "ze starts again")
			require.Len(t, c.record(t).Overridden, 2)

			require.NoError(t, c.marie.DiscardSessionPath(path))

			lines := c.record(t).Overridden
			require.Len(t, lines, 1)
			assert.Equal(t, bob.session.ID, lines[0].Owner())
			assert.Equal(t, []string{overriddenThird}, overriddenRouters(bob))
			assert.Empty(t, overriddenRouters(c.marie))
			assert.Empty(t, c.notices(t, overriddenOwner), "she discarded it herself")
		})
	}
}
