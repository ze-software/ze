// Design: docs/architecture/config/change-file-structural-ops.md -- a discard and a forced commit take changes out of the record.
// Related: editor_take_out.go -- takeOut, settleDraft and writeDiscard.
// Related: editor_draft_rebuild_test.go -- the kinds of operation, and the shared helpers.
// Related: editor_resume_unfinished_test.go -- the store that stops at a write.

package cli

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

const (
	takeOutKeptID = "10.9.9.9"
	takeOutSeedID = "1.2.3.4"
)

func takeOutRouterID(t *testing.T, tree *config.Tree) string {
	t.Helper()
	value, set := tree.GetContainer("bgp").Get("router-id")
	require.True(t, set)
	return value
}

// takeOutKeep saves a change of ed that no test takes out.
func takeOutKeep(t *testing.T, ed *Editor) {
	t.Helper()
	require.NoError(t, ed.SetValue([]string{"bgp"}, "router-id", takeOutKeptID))
	draftMarkerSave(t, ed, 1)
}

// takeOutForce refuses a plain commit of ed, forces it, and answers what is
// committed then.
func takeOutForce(t *testing.T, ed *Editor) *config.Tree {
	t.Helper()
	require.True(t, ed.LoadDraft(), "an open editor reads the shared draft when it changes")
	refused, err := ed.CommitSession()
	require.NoError(t, err)
	require.NotEmpty(t, refused.Conflicts, "a plain commit names the colleague")
	forced, err := ed.CommitSessionForce()
	require.NoError(t, err)
	require.Empty(t, forced.Conflicts)
	require.Empty(t, forced.Warnings)
	return committedLoadTree(t, ed, ed.originalPath)
}

func takeOutDraftExists(ed *Editor) bool {
	return ed.store.Exists(DraftPath(ed.originalPath))
}

// takeOutPrefix is a path that holds everything a kind of operation changes.
func takeOutPrefix(kind string) []string {
	switch kind {
	case "delete container":
		return []string{"bgp", "peer", "peer1"}
	case "insert member", "deactivate member", "activate member":
		return []string{"bgp", "group", "first"}
	}
	return []string{"interface"}
}

// TestDraftMarkerDiscardEveryKind saves each kind of operation, discards it by
// path or with everything else, and commits what is left.
// VALIDATES: AC-15: draft and commit are those of an account that never made
// the change.
// PREVENTS: an operation that leaves the record and stays applied in the draft.
func TestDraftMarkerDiscardEveryKind(t *testing.T) {
	for _, kind := range draftRebuildKinds() {
		for _, whole := range []bool{false, true} {
			name := kind.name + "/path"
			if whole {
				name = kind.name + "/all"
			}
			t.Run(name, func(t *testing.T) {
				run := func(edits bool) (draft, committed string) {
					ed := kind.open(t)
					keeper := ed
					if whole {
						keeper = creationReviewOther(t, ed)
					}
					takeOutKeep(t, keeper)
					if edits {
						kind.edit(t, ed)
						draftMarkerSave(t, ed, 1)
						path := takeOutPrefix(kind.name)
						if whole {
							path = nil
						}
						require.NoError(t, ed.DiscardSessionPath(path))
						assert.Len(t, keeper.PendingChanges(keeper.session.ID), 1)
						if whole {
							assert.Empty(t, ed.PendingChanges(ed.session.ID))
						}
					}
					draft = config.Serialize(draftMarkerSaved(t, ed), ed.schema)
					return draft, config.Serialize(savedReplayCommitted(t, keeper), ed.schema)
				}
				wantDraft, wantCommitted := run(false)
				gotDraft, gotCommitted := run(true)
				assert.Equal(t, wantDraft, gotDraft)
				assert.Equal(t, wantCommitted, gotCommitted)
			})
		}
	}

	for _, holder := range []string{"this session", "earlier session", "colleague"} {
		for _, whole := range []bool{false, true} {
			name := "unaddressable deletion of " + holder + "/path"
			if whole {
				name = "unaddressable deletion of " + holder + "/all"
			}
			t.Run(name, func(t *testing.T) {
				ed := savedReplayEditor(t)
				require.NoError(t, ed.DeleteByPath(savedReuseDummy("target")))
				owner, start := ed.session.User, ed.session.StartTime
				if holder == "earlier session" {
					start = start.Add(-time.Hour)
				}
				if holder == "colleague" {
					owner = "alice"
				}
				path := ChangePath(ed.originalPath, owner)
				var stored []byte
				if ed.store.Exists(path) {
					var err error
					stored, err = ed.store.ReadFile(path)
					require.NoError(t, err)
				}
				line := "#" + owner + " @ssh %" + start.UTC().Format(time.RFC3339) +
					" delete-container interface dummy target mtu 1400\n"
				require.NoError(t, ed.store.WriteFile(path, append(stored, line...), 0o600))
				takeOutKeep(t, ed)
				draftRebuildRequire(t, ed, draftMarkerWant{"sibling": draftRebuildSibling()})

				if whole {
					require.NoError(t, ed.DiscardSessionPath(nil))
					assert.Empty(t, ed.PendingChanges(ed.session.ID))
					return
				}
				require.NoError(t, ed.DiscardSessionPath([]string{"interface"}))
				want := draftMarkerWant{"sibling": draftRebuildSibling(), "target": draftRebuildTarget()}
				draftRebuildRequire(t, ed, want)
				draftMarkerSave(t, ed, 1)
				draftRebuildRequire(t, ed, want)
				data, err := ed.store.ReadFile(path)
				require.NoError(t, err)
				assert.Contains(t, string(data), "delete-container", "a discard by path keeps what names no path")
			})
		}
	}
}

// TestDraftMarkerDiscardWriteFails stops a discard between its two writes. It is
// then repeated, at once or after a save.
// VALIDATES: AC-7, the discard: the operation is pending again, a save puts it
// back without the leaf that was dropped, and the repeat finishes.
// PREVENTS: a discard that cannot be repeated, and a dropped leaf that returns.
func TestDraftMarkerDiscardWriteFails(t *testing.T) {
	seed := draftMarkerWant{"sibling": draftRebuildSibling(), "target": draftRebuildTarget()}
	for _, saves := range []bool{false, true} {
		t.Run(map[bool]string{false: "repeated", true: "saved first"}[saves], func(t *testing.T) {
			ed := savedReplayEditor(t)
			savedReuseMove(t, ed, "rename", "sibling", "moved")
			draftRebuildSet(t, ed, "target", "mtu", "1500")
			takeOutKeep(t, ed)

			working, changePath := ed.store, ChangePath(ed.originalPath, ed.session.User)
			ed.store = &resumeStopStore{Storage: working, stop: 1, counts: func(path string) bool { return path == changePath }}
			require.ErrorIs(t, ed.DiscardSessionPath([]string{"interface"}), errResumeStopped)
			ed.store = working
			draftRebuildRequire(t, ed, seed)
			data, err := ed.store.ReadFile(changePath)
			require.NoError(t, err)
			require.Contains(t, string(data), "rename interface dummy sibling to moved", "the operation is pending again")

			if saves {
				draftMarkerSave(t, ed, 1)
				draftRebuildRequire(t, ed, draftMarkerWant{"moved": draftRebuildSibling(), "target": draftRebuildTarget()})
			}
			require.NoError(t, ed.DiscardSessionPath([]string{"interface"}))
			draftRebuildRequire(t, ed, seed)
			assert.False(t, ed.store.Exists(changePath), "nothing is left in the change file")
			tree := savedReplayCommitted(t, ed)
			assert.Equal(t, seed, draftRebuildLeaves(t, ed, tree))
			assert.Equal(t, takeOutKeptID, takeOutRouterID(t, tree))
		})
	}
}

// TestDraftMarkerDiscardLeafUnderKept discards a saved leaf and keeps the saved
// operation above it.
// VALIDATES: AC-15: below a delete the leaf is absent, and below a rename it
// has the value from the old name, in the draft and in the commit.
// PREVENTS: a leaf restored from the committed entry of the new name, which is
// not there.
func TestDraftMarkerDiscardLeafUnderKept(t *testing.T) {
	for _, tc := range []struct {
		name, entry string
		edit        func(*testing.T, *Editor)
		want        draftMarkerWant
	}{
		{"delete", "target", func(t *testing.T, ed *Editor) {
			t.Helper()
			require.NoError(t, ed.DeleteByPath(savedReuseDummy("target")))
		}, draftMarkerWant{"sibling": draftRebuildSibling()}},
		{"rename", "moved", func(t *testing.T, ed *Editor) {
			t.Helper()
			savedReuseMove(t, ed, "rename", "sibling", "moved")
		}, draftMarkerWant{"moved": draftRebuildSibling(), "target": draftRebuildTarget()}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ed := savedReplayEditor(t)
			tc.edit(t, ed)
			draftRebuildSet(t, ed, tc.entry, "mtu", "1500")
			draftMarkerSave(t, ed, 1)
			require.NoError(t, ed.DiscardSessionPath(append(savedReuseDummy(tc.entry), "mtu")))
			draftRebuildRequire(t, ed, tc.want)
			assert.Len(t, ed.PendingChanges(ed.session.ID), 1, "the operation stays pending")
			assert.Equal(t, tc.want, draftRebuildLeaves(t, ed, savedReplayCommitted(t, ed)))
		})
	}
}

// TestDraftMarkerDroppedMemberOperation saves the deactivation of a member and
// then deletes the member.
// VALIDATES: AC-25: set again with the whole list, or with the delete
// discarded, the member is active in the draft, the view and the commit.
// PREVENTS: a deactivation that the deletion ended, and that acts again.
func TestDraftMarkerDroppedMemberOperation(t *testing.T) {
	first := savedReuseCommunity("first")
	for name, bringBack := range map[string]func(*Editor) error{
		"whole list": func(ed *Editor) error {
			if err := ed.setWholeLeafList(first, "send", []string{"standard", "extended"}); err != nil {
				return err
			}
			return ed.SaveDraft()
		},
		"discard": func(ed *Editor) error {
			return ed.DiscardSessionPath(append(savedReuseCommunity("first"), "send"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			ed := savedReuseSeedGroups(t)
			require.NoError(t, ed.SetValue(first, "send", "extended"))
			savedReplayCommitted(t, ed)
			require.NoError(t, ed.DeactivateLeafListValue(first, "send", "standard"))
			takeOutKeep(t, ed)
			require.NoError(t, ed.DeleteByPath(append(savedReuseCommunity("first"), "send", "standard")))
			require.NoError(t, bringBack(ed))
			active := func(where string, tree *config.Tree) {
				list := walkPath(tree, ed.schema, first)
				require.NotNil(t, list, where)
				present, inactive := list.MultiValueMemberState("send", "standard")
				assert.True(t, present, where)
				assert.False(t, inactive, where)
				assert.True(t, list.HasMultiValueMember("send", "extended"), where)
			}
			active("draft", draftMarkerSaved(t, ed))
			active("view", ed.tree)
			active("commit", savedReplayCommitted(t, ed))
		})
	}
}

// TestDraftMarkerForcedCommitUndoesOperation forces a commit over a saved
// operation of a colleague.
// VALIDATES: AC-26: the draft shows the entry as it is committed now, the leaves
// at the new name go with the copy or the rename, the owner is told, and the
// owner's next commit keeps the forced result. The owner's other change stays.
// PREVENTS: an overridden operation that stays applied in the draft.
func TestDraftMarkerForcedCommitUndoesOperation(t *testing.T) {
	moveWithLeaves := func(t *testing.T, other *Editor, verb string) {
		t.Helper()
		savedReuseMove(t, other, verb, "sibling", "clone")
		draftRebuildSet(t, other, "clone", "description", "theirs")
		draftMarkerSave(t, other, 1)
		draftRebuildSet(t, other, "clone", "mtu", "1600")
	}
	for _, tc := range []struct {
		name string
		edit func(t *testing.T, ed, other *Editor)
		want draftMarkerWant
	}{
		{"delete", func(t *testing.T, ed, other *Editor) {
			t.Helper()
			savedReuseMove(t, ed, "rename", "target", "moved")
			require.NoError(t, other.DeleteByPath(savedReuseDummy("target")))
			draftMarkerSave(t, other, 1)
		}, draftMarkerWant{"sibling": draftRebuildSibling(), "moved": draftRebuildTarget()}},
		{"rename", func(t *testing.T, ed, other *Editor) {
			t.Helper()
			moveWithLeaves(t, other, "rename")
			draftRebuildSet(t, ed, "sibling", "mtu", "1310")
		}, draftMarkerWant{"sibling": {"description": "untouched", "mtu": "1310"}, "target": draftRebuildTarget()}},
		{"copy", func(t *testing.T, ed, other *Editor) {
			t.Helper()
			moveWithLeaves(t, other, "copy")
			draftRebuildSet(t, ed, "clone", "mtu", "1310")
		}, draftMarkerWant{"sibling": draftRebuildSibling(), "target": draftRebuildTarget(), "clone": {"mtu": "1310"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ed := savedReplayEditor(t)
			other := creationReviewOther(t, ed)
			takeOutKeep(t, other)
			tc.edit(t, ed, other)
			assert.Equal(t, tc.want, draftRebuildLeaves(t, ed, takeOutForce(t, ed)))
			draftRebuildRequire(t, ed, tc.want)
			assert.Equal(t, takeOutKeptID, takeOutRouterID(t, draftMarkerSaved(t, ed)))

			assert.Contains(t, other.TakeDiscardNotice(), "discarded by thomas")
			assert.Len(t, other.PendingChanges(other.session.ID), 1)
			tree := savedReplayCommitted(t, other)
			assert.Equal(t, tc.want, draftRebuildLeaves(t, other, tree))
			assert.Equal(t, takeOutKeptID, takeOutRouterID(t, tree))
		})
	}
}

// TestForcedDiscardTakesMovedLeaves overrides a rename whose entry has settings
// at the new name that conflict with nothing.
// VALIDATES: AC-26: they go with the rename, saved or not, along a second
// rename too. What the owner set at the name after deleting that entry stays.
// PREVENTS: a setting left pending at a name that nothing makes any more.
func TestForcedDiscardTakesMovedLeaves(t *testing.T) {
	forced := map[string]string{"description": "untouched", "mtu": "1310"}
	for _, tc := range []struct {
		name  string
		edit  func(*testing.T, *Editor)
		want  draftMarkerWant
		stays int
	}{
		{"renamed twice", func(t *testing.T, other *Editor) {
			t.Helper()
			draftRebuildSet(t, other, "middle", "mtu", "1320")
			draftMarkerSave(t, other, 1)
			savedReuseMove(t, other, "rename", "middle", "final")
			draftRebuildSet(t, other, "final", "description", "theirs")
		}, draftMarkerWant{"sibling": forced, "target": draftRebuildTarget()}, 1},
		{"deleted and set again", func(t *testing.T, other *Editor) {
			t.Helper()
			require.NoError(t, other.DeleteByPath(savedReuseDummy("middle")))
			draftRebuildSet(t, other, "middle", "mtu", "1400")
			draftMarkerSave(t, other, 1)
		}, draftMarkerWant{"sibling": forced, "target": draftRebuildTarget(), "middle": {"mtu": "1400"}}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ed := savedReplayEditor(t)
			other := creationReviewOther(t, ed)
			takeOutKeep(t, other)
			savedReuseMove(t, other, "rename", "sibling", "middle")
			draftMarkerSave(t, other, 1)
			tc.edit(t, other)
			draftRebuildSet(t, ed, "sibling", "mtu", "1310")
			takeOutForce(t, ed)
			draftRebuildRequire(t, ed, tc.want)
			assert.NotEmpty(t, other.TakeDiscardNotice())
			assert.Len(t, other.PendingChanges(other.session.ID), tc.stays)
		})
	}
}

// TestDraftMarkerDraftRemoved ends the last saved change.
// VALIDATES: AC-8: the draft goes when nobody has anything saved, by a discard
// and by a commit. It stays for a colleague who has only an operation there.
// PREVENTS: an empty draft that is left behind, and a draft removed with a
// colleague's operation in it.
func TestDraftMarkerDraftRemoved(t *testing.T) {
	for name, path := range map[string][]string{"all": nil, "path": savedReuseDummy("sibling")} {
		t.Run("discard "+name, func(t *testing.T) {
			ed := savedReplayEditor(t)
			draftRebuildSet(t, ed, "sibling", "mtu", "1310")
			draftMarkerSave(t, ed, 1)
			require.True(t, takeOutDraftExists(ed))
			require.NoError(t, ed.DiscardSessionPath(path))
			assert.False(t, takeOutDraftExists(ed))
			savedReplayRequireLeaves(t, ed, ed.tree, "sibling", draftRebuildSibling())
		})
	}
	t.Run("commit", func(t *testing.T) {
		ed := savedReplayEditor(t)
		other := creationReviewOther(t, ed)
		require.NoError(t, other.DeactivatePath(savedReuseDummy("sibling")))
		draftMarkerSave(t, other, 1)
		draftRebuildSet(t, ed, "target", "mtu", "1500")
		draftMarkerSave(t, ed, 1)
		savedReplayCommitted(t, ed)
		require.True(t, takeOutDraftExists(ed), "the colleague has an operation there")
		assert.True(t, walkPath(draftMarkerSaved(t, ed), ed.schema, savedReuseDummy("sibling")).IsInactive())
		savedReplayCommitted(t, other)
		assert.False(t, takeOutDraftExists(ed))
	})
}

// TestDraftMarkerSharedCreationRenamed has two accounts create one entry with
// `set`, and the first rename its own.
// VALIDATES: AC-14: the draft holds the renamed entry, and the other one with
// the leaves of its owner. A commit is refused until it is forced, and is not
// once the owner of the other one discarded it. The rename can be discarded.
// PREVENTS: an entry of one account that the other's change makes or removes.
func TestDraftMarkerSharedCreationRenamed(t *testing.T) {
	entries := func(more draftMarkerWant) draftMarkerWant {
		more["sibling"], more["target"] = draftRebuildSibling(), draftRebuildTarget()
		return more
	}
	open := func(t *testing.T) (ed, other *Editor) {
		t.Helper()
		ed = savedReplayEditor(t)
		other = creationReviewOther(t, ed)
		draftRebuildSet(t, ed, "fresh", "mtu", "1500")
		savedReuseMove(t, ed, "rename", "fresh", "moved")
		draftRebuildSet(t, other, "fresh", "description", "theirs")
		draftMarkerSave(t, other, 1)
		draftMarkerSave(t, ed, 1)
		draftRebuildRequire(t, ed, entries(draftMarkerWant{"moved": {"mtu": "1500"}, "fresh": {"description": "theirs"}}))
		return ed, other
	}
	moved := func() draftMarkerWant { return entries(draftMarkerWant{"moved": {"mtu": "1500"}}) }

	t.Run("commit", func(t *testing.T) {
		ed, other := open(t)
		assert.Equal(t, moved(), draftRebuildLeaves(t, ed, takeOutForce(t, ed)))
		assert.False(t, takeOutDraftExists(ed))
		assert.NotEmpty(t, other.TakeDiscardNotice())
		assert.Empty(t, other.PendingChanges(other.session.ID))
	})
	t.Run("other discards", func(t *testing.T) {
		ed, other := open(t)
		require.NoError(t, other.DiscardSessionPath(nil))
		draftRebuildRequire(t, ed, moved())
		require.True(t, ed.LoadDraft())
		assert.Equal(t, moved(), draftRebuildLeaves(t, ed, savedReplayCommitted(t, ed)))
	})
	t.Run("rename discarded", func(t *testing.T) {
		ed, other := open(t)
		require.NoError(t, ed.DiscardSessionPath(savedReuseDummy("moved")))
		assert.Empty(t, ed.PendingChanges(ed.session.ID))
		want := entries(draftMarkerWant{"fresh": {"description": "theirs"}})
		draftRebuildRequire(t, ed, want)
		require.True(t, other.LoadDraft())
		assert.Equal(t, want, draftRebuildLeaves(t, other, savedReplayCommitted(t, other)))
	})
}

// TestObsoleteFieldStillDiscards discards over a configuration that holds a
// line this build does not know.
// VALIDATES: AC-49: the discard of one change and then of all work, what was
// discarded leaves the draft, and the file keeps the line.
// PREVENTS: an operator who can neither commit nor discard.
func TestObsoleteFieldStillDiscards(t *testing.T) {
	configPath := writeTestConfig(t, knownSetConfig)
	store := newTestTreeStore(t, configPath)
	first := resumeAt(t, store, configPath, 1)
	draftRebuildSet(t, first, "fresh", "mtu", "1500")
	savedReuseMove(t, first, "rename", "fresh", "moved")
	require.NoError(t, first.CreateEntry(savedReuseDummy("made")))
	takeOutKeep(t, first)
	require.NoError(t, store.WriteFile(configPath, []byte(unknownSetConfig), 0o600))

	ed := resumeAt(t, store, configPath, 2)
	require.NoError(t, resumeOffered(ed))
	require.NoError(t, ed.DiscardSessionPath(savedReuseDummy("made")))
	draftRebuildRequire(t, ed, draftMarkerWant{"moved": {"mtu": "1500"}})
	require.NoError(t, ed.DiscardSessionPath(savedReuseDummy("moved")))
	draftRebuildRequire(t, ed, draftMarkerWant{})
	assert.Equal(t, takeOutKeptID, takeOutRouterID(t, draftMarkerSaved(t, ed)))
	require.NoError(t, ed.DiscardSessionPath(nil))
	assert.False(t, takeOutDraftExists(ed))
	assert.Equal(t, takeOutSeedID, takeOutRouterID(t, ed.tree))
	data, err := store.ReadFile(configPath)
	require.NoError(t, err)
	assert.Contains(t, string(data), unknownSetLine)
}

// TestSessionRefusesUnknownCommittedLine works over a stored configuration that
// holds a line this build does not know, with one change saved and one not.
// VALIDATES: AC-49: a `set`, a save of something new and every kind of commit name
// the line and its fix, offer no force, and write neither file. The review still
// lists the changes. After what the fix says, an import of a corrected copy, the
// same session saves and commits. An API session is refused with the same text.
// PREVENTS: the parser's error as the whole answer, and a fix that names a file
// nobody reads: the store has an active version, as that of a daemon does.
func TestSessionRefusesUnknownCommittedLine(t *testing.T) {
	configPath := writeTestConfig(t, knownSetConfig)
	store := newTestTreeStore(t, configPath)
	_, _, err := storage.EnsureActiveVersion(store, configPath, []byte(knownSetConfig), time.Now().Add(-time.Hour))
	require.NoError(t, err)
	ed := resumeAt(t, store, configPath, 1)
	takeOutKeep(t, ed)
	draftRebuildSet(t, ed, "fresh", "mtu", "1500")
	_, err = storage.RestoreConfig(store, configPath, []byte(unknownSetConfig))
	require.NoError(t, err)
	draft, pending := savedDraftText(t, ed), pendingKinds(ed, ed.session.ID)

	attempts := map[string]func() error{
		"save":             ed.SaveDraft,
		"set":              func() error { return ed.SetValue(savedReuseDummy("fresh"), "mtu", "1400") },
		"candidate":        func() error { _, err := ed.CommitCandidate(false); return err },
		"candidate forced": func() error { _, err := ed.CommitCandidate(true); return err },
		"commit forced":    func() error { _, err := ed.CommitSessionForce(); return err },
		"staged forced":    func() error { _, _, err := ed.CommitSessionCandidateForce(time.Now()); return err },
	}
	for _, path := range commitPaths {
		attempts["commit "+path.name] = func() error { _, err := path.commit(ed); return err }
	}
	api, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, api.Close()) })
	api.EnableDeltaTracking()
	require.NoError(t, api.SetValue([]string{"bgp"}, "router-id", "10.8.8.8"))
	attempts["API"] = func() error {
		_, _, _, err := api.StageDeltaCandidate(time.Now(), sourceaccess.LocalCommitOrigin(), nil)
		return err
	}
	for name, attempt := range attempts {
		err := attempt()
		refusal, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "%s: %v", name, err)
		assert.Equal(t, refusal.Error(), err.Error(), "%s adds nothing around the refusal", name)
		assert.Contains(t, refusal.Problem(), "does not know:\n  line 5: "+unknownSetLine, name)
		ze, base := "`ZE_CONFIG_DIR="+filepath.Dir(configPath)+" ze config ", filepath.Base(configPath)
		assert.Contains(t, refusal.Fix(), ze+"cat "+base+" > fixed.conf`", name)
		assert.Contains(t, refusal.Fix(), ze+"import --name "+base+" fixed.conf`", name)
		assert.NotContains(t, refusal.Fix(), "force", name)
	}
	stored, err := storage.ReadActiveConfig(store, configPath)
	require.NoError(t, err)
	assert.Equal(t, unknownSetConfig, string(stored))
	assert.Equal(t, draft, savedDraftText(t, ed))
	assert.Equal(t, pending, pendingKinds(ed, ed.session.ID))
	review, err := ed.PendingReview(nil)
	require.NoError(t, err)
	assert.Contains(t, review, "+ interface dummy fresh mtu 1500")

	_, err = storage.RestoreConfig(store, configPath, []byte(knownSetConfig))
	require.NoError(t, err)
	draftMarkerSave(t, ed, 1)
	savedDraftCommit(t, ed, false)
	stored, err = storage.ReadActiveConfig(store, configPath)
	require.NoError(t, err)
	assert.Contains(t, string(stored), takeOutKeptID)
}

// TestDiscardAllOverUnreadableConfiguration discards everything while nobody can
// read the committed configuration.
// VALIDATES: the stored changes go, and the answer is a success with a warning. The
// screen can still list them, which the warning says. The audit row has them.
// PREVENTS: an error for a discard that happened, with no row or an empty one.
func TestDiscardAllOverUnreadableConfiguration(t *testing.T) {
	configPath := writeTestConfig(t, knownSetConfig)
	store := newTestTreeStore(t, configPath)
	ed := resumeAt(t, store, configPath, 1)
	takeOutKeep(t, ed)
	require.NoError(t, store.WriteFile(configPath, []byte("bgp {\n\trouter-id\n"), 0o600))

	recorder, err := audit.NewMemory(100)
	require.NoError(t, err)
	m, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	m.SetAuditRecorder(recorder, audit.SSH, "thomas", "192.0.2.10:2222")
	answer := typeCommand(t, &m, "discard all")
	assert.Contains(t, answer.statusMessage+answer.output, "the changes were discarded, but the screen could not be computed again")
	rows := recorder.Query(audit.Filter{Action: audit.ActionConfigDiscard})
	require.Len(t, rows, 1)
	assert.Contains(t, rows[0].Detail, takeOutKeptID)
	assert.False(t, takeOutDraftExists(ed))
	assert.False(t, store.Exists(ChangePath(configPath, ed.session.User)))
}

// TestDiscardAllRowOverUnreadableChanges discards everything over a change file
// that nobody can read, while the screen also shows what a colleague saved.
// VALIDATES: AC-19: the audit row lists what the session had saved, a rename
// included, and says that what was not saved is not listed.
// PREVENTS: a row that says the user discarded the colleague's change, which stays.
func TestDiscardAllRowOverUnreadableChanges(t *testing.T) {
	configPath := writeTestConfig(t, savedReplaySeed)
	store := newTestTreeStore(t, configPath)
	marie := resumeSessionEditor(t, store, configPath, "marie", resumeEarlierStart)
	draftRebuildSet(t, marie, "target", "mtu", "1450")
	require.NoError(t, marie.SaveDraft())

	ed := resumeAt(t, store, configPath, 1)
	savedReuseMove(t, ed, "rename", "sibling", "spare")
	draftRebuildSet(t, ed, "fresh", "mtu", "1500")
	require.NoError(t, ed.SaveDraft())
	require.Contains(t, ed.WorkingContent(), "1450", "the screen has the colleague's change")
	unreadSavedDamage(t, store, configPath, ed.session.User)

	recorder, err := audit.NewMemory(100)
	require.NoError(t, err)
	m, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	m.SetAuditRecorder(recorder, audit.SSH, "thomas", "192.0.2.10:2222")
	_, err = m.dispatchCommand("discard all")
	require.NoError(t, err)

	rows := recorder.Query(audit.Filter{Action: audit.ActionConfigDiscard})
	require.Len(t, rows, 1)
	assert.Contains(t, rows[0].Detail, "interface dummy fresh mtu 1500")
	assert.Contains(t, rows[0].Detail, "~ rename interface dummy sibling to interface dummy spare")
	assert.Contains(t, rows[0].Detail, "could not be read, so the changes in it that were not saved are not listed")
	assert.NotContains(t, rows[0].Detail, "1450")
	assert.NotContains(t, rows[0].Detail, "private-unparseable-secret")
	assert.Contains(t, savedDraftText(t, ed), "1450", "the colleague's change stays")
}

// TestDiscardNotStored discards in a store that writes when its lock goes, and
// fails to.
// VALIDATES: `discard all` and `discard session <id>` answer an error, with no
// text for an audit row.
// PREVENTS: a discard that is reported as done on a full disk.
func TestDiscardNotStored(t *testing.T) {
	for _, whose := range []string{"own", "session"} {
		t.Run(whose, func(t *testing.T) {
			ed := savedReplayEditor(t)
			other := creationReviewOther(t, ed)
			request := contract.DiscardRequest{}
			if whose == "session" {
				takeOutKeep(t, other)
				request.Session = other.session.ID
			} else {
				takeOutKeep(t, ed)
			}
			ed.store = &clearReleaseStore{Storage: ed.store, path: DraftPath(ed.originalPath)}
			warning, err := ed.DiscardPending(request)
			require.ErrorIs(t, err, errNoteRelease)
			assert.ErrorContains(t, err, "the discard could not be stored")
			assert.Empty(t, warning)
			assert.Empty(t, ed.TakeDiscardAudit())
		})
	}
}

// TestDiscardIdleRenameReadsColleagues discards the one setting of an entry that
// was made with it and then renamed, so the rename goes too.
// VALIDATES: AC-35: a file of another account that cannot be read refuses the
// discard, which changes nothing.
// PREVENTS: a rename that goes without a look at the colleagues, because the
// discard did not name it.
func TestDiscardIdleRenameReadsColleagues(t *testing.T) {
	ed := savedReplayEditor(t)
	draftRebuildSet(t, ed, "fresh", "mtu", "1500")
	savedReuseMove(t, ed, "rename", "fresh", "moved")
	draftMarkerSave(t, ed, 1)
	before, pending := savedDraftText(t, ed), pendingKinds(ed, ed.session.ID)
	leaf := append(savedReuseDummy("moved"), "mtu")

	store, failure := ed.store, errors.New("injected listing failure")
	ed.store = &savedReuseListStore{Storage: store, failure: failure}
	require.ErrorIs(t, ed.DiscardSessionPath(leaf), failure)
	ed.store = store
	assert.Equal(t, before, savedDraftText(t, ed))
	assert.Equal(t, pending, pendingKinds(ed, ed.session.ID))

	require.NoError(t, ed.DiscardSessionPath(leaf))
	assert.Empty(t, ed.PendingChanges(ed.session.ID))
}

// takeOutPoll has ed look for a changed draft, and answers the notice.
func takeOutPoll(t *testing.T, ed *Editor) string {
	t.Helper()
	changed, notice := ed.checkDraftChanged()
	require.True(t, changed)
	return notice
}

func takeOutPollQuiet(t *testing.T, ed *Editor) {
	t.Helper()
	changed, notice := ed.checkDraftChanged()
	assert.False(t, changed)
	assert.Empty(t, notice)
}

// TestFirstDraftAfterOpenIsShown opens an editor where nothing is saved, and has
// a colleague save.
// VALIDATES: AC-53: the next look shows the colleague's change beside what the
// operator has not saved, and says so once. A save of the operator says nothing.
// PREVENTS: a first draft that is only noted, and shows at the second change.
func TestFirstDraftAfterOpenIsShown(t *testing.T) {
	ed := savedReplayEditor(t)
	other := creationReviewOther(t, ed)
	takeOutPollQuiet(t, ed)
	draftRebuildSet(t, ed, "sibling", "mtu", "1310")
	draftRebuildSet(t, other, "target", "mtu", "1500")
	draftMarkerSave(t, other, 1)

	assert.Contains(t, takeOutPoll(t, ed), "Draft updated by another session ("+other.session.ID+")")
	assert.Equal(t, draftMarkerWant{
		"sibling": {"description": "untouched", "mtu": "1310"},
		"target":  {"description": "original", "mtu": "1500"},
	}, draftRebuildLeaves(t, ed, ed.tree))
	takeOutPollQuiet(t, ed)
	draftMarkerSave(t, ed, 1)
	takeOutPollQuiet(t, ed)
}

// TestRemovedDraftLeavesView has a colleague end the last saved change, which
// removes the draft that an open editor shows.
// VALIDATES: AC-53: the next look shows the configuration beside what the
// operator has not saved, and says so once.
// PREVENTS: a discarded value that stays on the screen of everybody else.
func TestRemovedDraftLeavesView(t *testing.T) {
	for _, tc := range []struct {
		name string
		end  func(*testing.T, *Editor)
		mtu  string
	}{
		{"discard", func(t *testing.T, other *Editor) {
			t.Helper()
			require.NoError(t, other.DiscardSessionPath(nil))
		}, "1400"},
		{"commit", func(t *testing.T, other *Editor) {
			t.Helper()
			savedReplayCommitted(t, other)
		}, "1500"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ed := savedReplayEditor(t)
			other := creationReviewOther(t, ed)
			draftRebuildSet(t, other, "target", "mtu", "1500")
			draftMarkerSave(t, other, 1)
			takeOutPoll(t, ed)
			draftRebuildSet(t, ed, "sibling", "mtu", "1310")

			tc.end(t, other)
			require.False(t, takeOutDraftExists(ed))
			assert.Contains(t, takeOutPoll(t, ed), "Draft updated by another session")
			assert.Equal(t, draftMarkerWant{
				"sibling": {"description": "untouched", "mtu": "1310"},
				"target":  {"description": "original", "mtu": tc.mtu},
			}, draftRebuildLeaves(t, ed, ed.tree))
			takeOutPollQuiet(t, ed)
		})
	}
}

// TestOwnCommitIsNoNews commits beside a saved change of a colleague, so the
// commit writes the draft again for the colleague.
// VALIDATES: the next look shows the colleague's change again and calls nothing
// an update of another session. A save of the colleague after the commit is one,
// before that look and after it.
// PREVENTS: an operator told that somebody else changed the draft, when it was
// the operator's own commit, and a colleague's save hidden with it.
func TestOwnCommitIsNoNews(t *testing.T) {
	for _, looks := range []bool{true, false} {
		t.Run(map[bool]string{true: "look, then save", false: "save, then look"}[looks], func(t *testing.T) {
			ed := savedReplayEditor(t)
			other := creationReviewOther(t, ed)
			draftRebuildSet(t, other, "target", "mtu", "1500")
			draftMarkerSave(t, other, 1)
			draftRebuildSet(t, ed, "sibling", "mtu", "1310")
			savedReplayCommitted(t, ed)
			require.True(t, takeOutDraftExists(ed), "the draft stays for the colleague")

			want := draftMarkerWant{
				"sibling": {"description": "untouched", "mtu": "1310"},
				"target":  {"description": "original", "mtu": "1500"},
			}
			if looks {
				assert.Empty(t, takeOutPoll(t, ed), "the draft is of the commit itself")
				assert.Equal(t, want, draftRebuildLeaves(t, ed, ed.tree))
				takeOutPollQuiet(t, ed)
			}
			draftRebuildSet(t, other, "target", "description", "later")
			draftMarkerSave(t, other, 1)
			assert.Contains(t, takeOutPoll(t, ed), other.session.ID)
			want["target"]["description"] = "later"
			assert.Equal(t, want, draftRebuildLeaves(t, ed, ed.tree))
		})
	}
}

// TestOwnCommitKeepsStatusLine polls after a commit that wrote the draft again
// for a colleague.
// VALIDATES: the status line keeps the answer of the commit.
// PREVENTS: a poll with nothing to say that blanks it.
func TestOwnCommitKeepsStatusLine(t *testing.T) {
	const answer = "the answer of the commit"
	f := newWindowFixture(t)
	alice, bob := f.model(t, "alice"), f.model(t, "bob")
	require.NoError(t, bob.editor.SetValue([]string{"bgp", "peer", "peer1", "timer"}, "receive-hold-time", "60"))
	require.NoError(t, bob.editor.SaveDraft())
	require.NoError(t, alice.editor.SetValue([]string{"bgp"}, "router-id", takeOutKeptID))
	result, err := alice.editor.CommitSession()
	require.NoError(t, err)
	require.Empty(t, result.Conflicts)
	alice.statusMessage = answer
	alice = draftPoll(t, alice)
	assert.Equal(t, answer, alice.statusMessage)
}

// TestSaveKeepsOtherLoginUnsaved saves in one login while another login of the
// account has a change that is not saved.
// VALIDATES: the view after the save still shows that change, as it did before,
// the draft does not hold it, and the other login can still save it.
// PREVENTS: a save that takes the other login's change off the screen, or that
// saves it.
func TestSaveKeepsOtherLoginUnsaved(t *testing.T) {
	ed := savedReplayEditor(t)
	later := sessionViewLater(t, ed)
	draftRebuildSet(t, later, "sibling", "mtu", "1310")
	draftRebuildSet(t, ed, "target", "mtu", "1500")
	draftMarkerSave(t, ed, 1)

	target := map[string]string{"description": "original", "mtu": "1500"}
	both := draftMarkerWant{"sibling": {"description": "untouched", "mtu": "1310"}, "target": target}
	assert.Equal(t, both, draftRebuildLeaves(t, ed, ed.tree))
	draftRebuildRequire(t, ed, draftMarkerWant{"sibling": draftRebuildSibling(), "target": target})
	assert.Len(t, later.PendingChanges(later.session.ID), 1)
	draftMarkerSave(t, later, 1)
	draftRebuildRequire(t, ed, both)
}

// TestCommitRebuildsDraftOfOthers commits after an API session published
// something that the draft was not computed on.
// VALIDATES: AC-8 and AC-10, the commit: the draft that stays for the other
// session is computed on the new configuration, and holds its operation.
// PREVENTS: a draft that shows a value nobody has configured any more.
func TestCommitRebuildsDraftOfOthers(t *testing.T) {
	ed := savedReplayEditor(t)
	other := creationReviewOther(t, ed)
	savedReuseMove(t, other, "rename", "sibling", "moved")
	draftMarkerSave(t, other, 1)
	draftRebuildSet(t, ed, "target", "mtu", "1500")
	draftMarkerSave(t, ed, 1)
	api := openDeltaEditor(t, ed.store, ed.originalPath)
	require.NoError(t, api.SetValue([]string{"bgp"}, "router-id", "10.7.7.7"))
	_, err := api.CommitDelta(sourceaccess.LocalCommitOrigin(), nil)
	require.NoError(t, err)

	savedReplayCommitted(t, ed)
	want := draftMarkerWant{"moved": draftRebuildSibling(), "target": {"description": "original", "mtu": "1500"}}
	draftRebuildRequire(t, ed, want)
	assert.Equal(t, "10.7.7.7", takeOutRouterID(t, draftMarkerSaved(t, ed)))
	assert.Equal(t, want, draftRebuildLeaves(t, other, savedReplayCommitted(t, other)))
}

// TestDiscardFailsWhereDraftIsRewritten discards what one session saved while a
// colleague has something saved too, so the draft is written and not removed.
// VALIDATES: a write that fails, as on a full disk, changes no file, and the
// same discard then takes out that session's change alone.
// PREVENTS: a change file that loses its lines while the draft keeps them.
func TestDiscardFailsWhereDraftIsRewritten(t *testing.T) {
	ed := savedReplayEditor(t)
	other := creationReviewOther(t, ed)
	draftRebuildSet(t, other, "target", "mtu", "1500")
	draftMarkerSave(t, other, 1)
	savedReuseMove(t, ed, "rename", "sibling", "moved")
	draftMarkerSave(t, ed, 1)
	store := ed.store
	paths := []string{DraftPath(ed.originalPath), ChangePath(ed.originalPath, ed.session.User), ed.originalPath}
	read := func() (texts []string) {
		for _, path := range paths {
			data, err := store.ReadFile(path)
			require.NoError(t, err)
			texts = append(texts, string(data))
		}
		return texts
	}
	before, failure := read(), errors.New("injected draft write failure")

	ed.store = &discardSavedFaultStore{Storage: store, path: paths[0], stage: "write", failure: failure}
	require.ErrorIs(t, ed.DiscardSessionPath(nil), failure)
	ed.store = store
	assert.Equal(t, before, read())

	require.NoError(t, ed.DiscardSessionPath(nil))
	assert.Empty(t, ed.PendingChanges(ed.session.ID))
	assert.Len(t, ed.PendingChanges(other.session.ID), 1)
}

// TestDiscardRenameRefusesUnreadableColleague discards a saved rename and a
// saved copy beside a change file that does not parse.
// VALIDATES: AC-35: the discard changes nothing, because nobody can tell what
// the colleague has at the new name.
// PREVENTS: an entry taken away under a colleague's edit.
func TestDiscardRenameRefusesUnreadableColleague(t *testing.T) {
	for _, verb := range []string{"rename", "copy"} {
		t.Run(verb, func(t *testing.T) {
			ed := savedReplayEditor(t)
			savedReuseMove(t, ed, verb, "sibling", "moved")
			draftMarkerSave(t, ed, 1)
			damaged := []byte("#alice @ssh %2026-10-10T01:02:03Z create-entry\n")
			foreign := ChangePath(ed.originalPath, "alice")
			require.NoError(t, ed.store.WriteFile(foreign, damaged, 0o600))
			before, pending := savedDraftText(t, ed), pendingKinds(ed, ed.session.ID)

			require.Error(t, ed.DiscardSessionPath(savedReuseDummy("moved")))
			assert.Equal(t, before, savedDraftText(t, ed))
			assert.Equal(t, pending, pendingKinds(ed, ed.session.ID))
			after, err := ed.store.ReadFile(foreign)
			require.NoError(t, err)
			assert.Equal(t, damaged, after)
		})
	}
}
