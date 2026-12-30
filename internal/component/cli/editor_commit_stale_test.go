// Design: docs/architecture/config/change-file-structural-ops.md -- a commit asks when the configuration moved under its changes
// Related: editor_commit_stale.go -- askOwnChanges
// Related: editor_commit_pending.go -- askPending
// Related: editor_commit_joined.go -- askJoined
// Related: editor_commit_questions_test.go -- questionRefused, questionForced, questionBothWays

package cli

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

const (
	staleHeading = "Commit blocked by conflicts:\n"
	staleRemoved = "delete interface dummy target"
)

// staleAPICommit commits lines from an API session, which asks nobody.
func staleAPICommit(t *testing.T, ed *Editor, lines ...string) {
	t.Helper()
	api := openDeltaEditor(t, ed.store, ed.originalPath)
	activationRun(t, api, lines...)
	_, err := api.CommitDelta(sourceaccess.LocalCommitOrigin(), nil)
	require.NoError(t, err)
}

// staleCommits commits without force, and requires that nothing is asked.
func staleCommits(t *testing.T, ed *Editor, staged bool) {
	t.Helper()
	creationReviewCommit(t, ed, staged)
}

// staleSavedOrNot runs test with changes that are only typed and with saved ones,
// each with both commits.
func staleSavedOrNot(t *testing.T, test func(t *testing.T, saves int, staged bool)) {
	t.Helper()
	for name, saves := range map[string]int{"typed": 0, "saved": 2} {
		t.Run(name, func(t *testing.T) {
			questionBothWays(t, func(t *testing.T, staged bool) { test(t, saves, staged) })
		})
	}
}

// TestDeletionComparedWithHistory deletes an entry, a list and a container that
// somebody else committed again or changed since the session opened.
//
// VALIDATES: AC-31, and AC-50 for it: the commit is refused, names the entry and
// who changed it, and lists what differs from the text it was deleted from, a
// secret masked. Forced, it deletes. An entry that nobody touched, and one that is
// gone, ask nothing. With the older text stored nowhere, it says it cannot tell.
// PREVENTS: a colleague's committed work deleted by somebody who never saw it.
func TestDeletionComparedWithHistory(t *testing.T) {
	target := savedReuseDummy("target")
	t.Run("changed", func(t *testing.T) {
		staleSavedOrNot(t, func(t *testing.T, saves int, staged bool) {
			ed := savedReplayEditor(t)
			other := creationReviewOther(t, ed)
			draftRebuildSet(t, other, "target", "mtu", "1500")
			savedReplayCommit(t, other)
			require.NoError(t, ed.DeleteByPath(target))
			draftMarkerSave(t, ed, saves)

			assert.Equal(t, staleHeading+
				"commit refused: interface dummy target was changed by alice since you deleted it\n"+
				"    - interface dummy target mtu 1400\n"+
				"    + interface dummy target mtu 1500\n"+
				"    fix: commit now force deletes it anyway, or discard interface dummy target keeps it\n",
				questionRefused(t, ed, staged))
			assert.Equal(t, draftMarkerWant{"sibling": draftRebuildSibling()},
				draftRebuildLeaves(t, ed, questionForced(t, ed, staged)))
		})
	})
	t.Run("another login of the account", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed := savedReplayEditor(t)
			other, err := NewEditorWithStorage(ed.store, ed.originalPath)
			require.NoError(t, err)
			t.Cleanup(func() { other.Close() }) //nolint:errcheck,gosec // Best effort cleanup.
			other.SetSession(NewEditSession("thomas", "web"))
			draftRebuildSet(t, other, "target", "mtu", "1500")
			savedReplayCommit(t, other)
			require.NoError(t, ed.DeleteByPath(target))
			assert.Contains(t, questionRefused(t, ed, staged),
				"interface dummy target was changed by another login of yours since you deleted it\n")
		})
	})
	t.Run("an entry committed into a deleted list", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed := savedReplayEditor(t)
			savedReplayCommitFromAPI(t, ed)
			require.NoError(t, ed.DeleteByPath([]string{"interface", "dummy"}))
			text := questionRefused(t, ed, staged)
			assert.Contains(t, text, "commit refused: interface dummy was changed")
			assert.Contains(t, text, "    + interface dummy fresh\n    + interface dummy fresh mtu 1500\n")
			assert.NotContains(t, text, "target")
			assert.Empty(t, draftRebuildLeaves(t, ed, questionForced(t, ed, staged)))
		})
	})
	t.Run("a secret in a container", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			md5 := []string{"bgp", "peer", "peer1", "connection", "md5"}
			ed := contestedOpen(t, func(t *testing.T, other *Editor) {
				t.Helper()
				require.NoError(t, other.SetValue(md5, "password", contestedKeyTheirs))
			})
			require.NoError(t, ed.DeleteByPath(md5))
			text := questionRefused(t, ed, staged)
			assert.Contains(t, text, "commit refused: bgp peer peer1 connection md5 was changed by alice since you deleted it\n")
			assert.Contains(t, text, "    - bgp peer peer1 connection md5 password "+config.SecretDataPlaceholder+"\n")
			assert.Contains(t, text, "    + bgp peer peer1 connection md5 password "+config.SecretDataPlaceholder+"\n")
			for _, hidden := range []string{contestedKeyOpened, contestedKeyTheirs, "$9$", "sha256"} {
				assert.NotContains(t, text, hidden)
			}
		})
	})
	t.Run("the older text is not stored", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed := savedReplayEditor(t)
			require.NoError(t, ed.DeleteByPath(target))
			foreign := strings.Replace(savedReplaySeed, "mtu 1400", "mtu 1450", 1)
			require.NotEqual(t, savedReplaySeed, foreign)
			require.NoError(t, ed.store.WriteFile(ed.originalPath, []byte(foreign), 0o600))
			assert.Equal(t, staleHeading+
				"commit refused: Ze cannot tell whether interface dummy target changed since you deleted it, "+
				"because the configuration you deleted it from is not stored any more\n"+
				"    fix: commit now force deletes it anyway, or discard interface dummy target keeps it\n",
				questionRefused(t, ed, staged))
		})
	})
	for name, line := range map[string]string{
		"another part was committed":  "set bgp router-id 9.9.9.9",
		"somebody else deleted it":    staleRemoved,
		"another entry was committed": "set interface dummy fresh mtu 1500",
	} {
		t.Run(name, func(t *testing.T) {
			questionBothWays(t, func(t *testing.T, staged bool) {
				ed := savedReplayEditor(t)
				require.NoError(t, ed.DeleteByPath(target))
				staleAPICommit(t, ed, line)
				staleCommits(t, ed, staged)
			})
		})
	}
}

// TestSettingInRemovedEntry sets something in a committed entry that an API commit
// then removes, and in an entry that is only a colleague's pending change.
//
// VALIDATES: AC-52, and AC-50 for it: the commit is refused, names the entry and
// lists the settings. Forced, it publishes the entry with those alone, and the
// colleague keeps theirs. After a discard nothing is asked. An entry that the
// session made or deleted itself asks nothing.
// PREVENTS: an entry published with one setting because somebody removed it, or
// did not commit it yet.
func TestSettingInRemovedEntry(t *testing.T) {
	const removed = "commit refused: interface dummy target was removed from the configuration while you were editing\n"
	target, fresh, gone := savedReuseDummy("target"), savedReuseDummy("fresh"), changeBaseUnit("target", "gone")
	t.Run("removed", func(t *testing.T) {
		staleSavedOrNot(t, func(t *testing.T, saves int, staged bool) {
			ed := savedReplayEditor(t)
			require.NoError(t, ed.SetValue(gone, "description", "mine"))
			draftMarkerSave(t, ed, saves)
			staleAPICommit(t, ed, staleRemoved)
			assert.Equal(t, staleHeading+removed+
				"    + interface dummy target unit gone description mine\n"+
				"    fix: commit now force publishes interface dummy target with that only, or "+
				"discard interface dummy target unit gone description drops it\n", questionRefused(t, ed, staged))

			tree := questionForced(t, ed, staged)
			assert.Equal(t, draftMarkerWant{"sibling": draftRebuildSibling(), "target": {}}, draftRebuildLeaves(t, ed, tree))
			unit := walkPath(tree, ed.schema, gone)
			require.NotNil(t, unit)
			description, _ := unit.Get("description")
			assert.Equal(t, "mine", description)
		})
	})
	t.Run("two settings, then a discard", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed := savedReplayEditor(t)
			require.NoError(t, ed.SetValue(gone, "description", "mine"))
			require.NoError(t, ed.CreateEntry(changeBaseUnit("target", "made")))
			staleAPICommit(t, ed, staleRemoved)
			text := questionRefused(t, ed, staged)
			assert.Equal(t, 1, strings.Count(text, "commit refused: "), text)
			assert.Contains(t, text, "    + interface dummy target unit made\n")
			assert.Contains(t, text, "publishes interface dummy target with those settings only, or discard interface dummy target drops them\n")
			require.NoError(t, ed.DiscardSessionPath(target))
			result, err := ed.CommitSession()
			require.NoError(t, err)
			assert.Empty(t, result.Conflicts)
		})
	})
	t.Run("the older text is not stored", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed := savedReplayEditor(t)
			require.NoError(t, ed.SetValue(gone, "description", "mine"))
			foreign := strings.Replace(savedReplaySeed, "\tdummy target { description original; mtu 1400; unit gone {} }\n", "", 1)
			require.NotEqual(t, savedReplaySeed, foreign)
			require.NoError(t, ed.store.WriteFile(ed.originalPath, []byte(foreign), 0o600))
			assert.Contains(t, questionRefused(t, ed, staged),
				"commit refused: interface dummy target is not in the configuration, and Ze cannot tell whether it was removed, "+
					"because the configuration you typed over is not stored any more\n")
		})
	})
	t.Run("a secret", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed := savedReplayEditor(t)
			require.NoError(t, ed.SetValue([]string{"bgp", "peer", "peer1", "connection", "md5"}, "password", contestedKeyTyped))
			staleAPICommit(t, ed, "delete bgp peer peer1")
			text := questionRefused(t, ed, staged)
			assert.Contains(t, text, "commit refused: bgp peer peer1 was removed from the configuration while you were editing\n"+
				"    + bgp peer peer1 connection md5 password "+config.SecretDataPlaceholder+"\n")
			for _, hidden := range []string{contestedKeyTyped, "$9$", "sha256"} {
				assert.NotContains(t, text, hidden)
			}
		})
	})

	// pending has alice save fresh, and thomas set its mtu after seeing it.
	pending := func(t *testing.T) (ed, other *Editor) {
		t.Helper()
		ed = savedReplayEditor(t)
		other = creationReviewOther(t, ed)
		draftRebuildSet(t, other, "fresh", "description", "theirs")
		draftMarkerSave(t, other, 1)
		require.True(t, ed.LoadDraft())
		draftRebuildSet(t, ed, "fresh", "mtu", "1500")
		return ed, other
	}
	t.Run("a colleague's pending entry", func(t *testing.T) {
		staleSavedOrNot(t, func(t *testing.T, saves int, staged bool) {
			ed, other := pending(t)
			draftMarkerSave(t, ed, saves)
			assert.Equal(t, staleHeading+
				"commit refused: interface dummy fresh is a pending change of alice, "+
				"and your commit would publish it with your settings alone, before theirs\n"+
				"    + interface dummy fresh mtu 1500\n"+
				"    fix: commit now force publishes interface dummy fresh with that only, or "+
				"discard interface dummy fresh mtu drops it\n", questionRefused(t, ed, staged))

			assert.Equal(t, draftMarkerWant{
				"sibling": draftRebuildSibling(), "target": draftRebuildTarget(), "fresh": {"mtu": "1500"},
			}, draftRebuildLeaves(t, ed, questionForced(t, ed, staged)))
			assert.Empty(t, other.TakeDiscardNotice(), "nothing was taken from her")
			assert.Equal(t, []string{"set interface dummy fresh description"}, pendingKinds(other, other.session.ID))
		})
	})
	t.Run("a colleague's pending entry, and one setting contested", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed, other := pending(t)
			draftRebuildSet(t, ed, "fresh", "description", "mine")
			text := questionRefused(t, ed, staged)
			assert.Equal(t, 1, strings.Count(text, "commit refused: "), text)
			assert.NotContains(t, text, "LIVE")
			assert.Contains(t, text, "before theirs. You both set interface dummy fresh description, to different values\n")
			assert.Contains(t, text, "    + interface dummy fresh description theirs\n")
			assert.Contains(t, text, "publishes interface dummy fresh with your settings only and discards theirs to interface dummy fresh description, or ")
			questionForced(t, ed, staged)
			assert.Empty(t, questionLeft(t, other, "thomas", "interface dummy fresh description"))
		})
	})
	t.Run("a colleague discarded the entry", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed, other := pending(t)
			require.NoError(t, other.DiscardSessionPath(nil))
			assert.Contains(t, questionRefused(t, ed, staged),
				"commit refused: interface dummy fresh was another user's pending change when you typed, and it is not in the configuration\n"+
					"    + interface dummy fresh mtu 1500\n")
		})
	})
	t.Run("only settings in the entry are left", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed := savedReplayEditor(t)
			other := creationReviewOther(t, ed)
			draftRebuildSet(t, ed, "fresh", "mtu", "1450")
			draftMarkerSave(t, ed, 1)
			require.True(t, other.LoadDraft())
			draftRebuildSet(t, other, "fresh", "description", "theirs")
			draftMarkerSave(t, other, 1)
			require.NoError(t, ed.DiscardSessionPath(nil))
			ed.LoadDraft()
			require.NotNil(t, walkPath(ed.tree, ed.schema, fresh), "the view shows what alice has in it")
			draftRebuildSet(t, ed, "fresh", "mtu", "1500")
			assert.Contains(t, questionRefused(t, ed, staged),
				"commit refused: no pending change creates interface dummy fresh, and it is not in the configuration\n"+
					"    + interface dummy fresh mtu 1500\n")
		})
	})
	t.Run("a colleague committed the entry", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed, other := pending(t)
			savedReplayCommit(t, other)
			staleCommits(t, ed, staged)
		})
	})

	for name, edit := range map[string]func(t *testing.T, ed *Editor){
		"its own entry": func(t *testing.T, ed *Editor) {
			t.Helper()
			require.NoError(t, ed.SetValue(fresh, "mtu", "1500"))
		},
		"deleted and set again": func(t *testing.T, ed *Editor) {
			t.Helper()
			require.NoError(t, ed.DeleteByPath(target))
			require.NoError(t, ed.SetValue(gone, "description", "mine"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			questionBothWays(t, func(t *testing.T, staged bool) {
				ed := savedReplayEditor(t)
				edit(t, ed)
				staleAPICommit(t, ed, staleRemoved)
				staleCommits(t, ed, staged)
			})
		})
	}
}

// TestInsertInRemovedEntry inserts a member of a leaf-list in a committed group that
// an API commit then removes, and in one that is only a colleague's pending change.
//
// VALIDATES: AC-52 for an inserted member: the commit is refused as for a setting,
// and lists the members alone, without the creation of their container. Forced, it
// publishes the group with those members alone. After a discard nothing is asked. An
// insert with no place left is one question, and so is a toggle. A group that the
// session made or deleted itself asks nothing.
// PREVENTS: a group that a colleague removed and that comes back in silence with one
// inserted member.
func TestInsertInRemovedEntry(t *testing.T) {
	const (
		list    = "bgp group first session community send"
		remove  = "delete bgp group first"
		removed = "commit refused: bgp group first was removed from the configuration while you were editing\n"
	)
	first, community := []string{"bgp", "group", "first"}, savedReuseCommunity("first")
	requireSends := func(t *testing.T, ed *Editor, tree *config.Tree, want ...string) {
		t.Helper()
		group := walkPath(tree, ed.schema, first)
		require.NotNil(t, group)
		assert.Empty(t, group.Values(), "nothing else of the removed group comes back")
		assert.Equal(t, want, newListSends(ed, tree, "first"))
	}

	t.Run("one member", func(t *testing.T) {
		staleSavedOrNot(t, func(t *testing.T, saves int, staged bool) {
			ed := newListEditor(t)
			newListInsert(t, ed, "first", "extended", config.InsertFirst)
			draftMarkerSave(t, ed, saves)
			staleAPICommit(t, ed, remove)
			assert.Equal(t, staleHeading+removed+
				"    + "+list+" extended\n"+
				"    fix: commit now force publishes bgp group first with that only, or "+
				"discard "+list+" extended drops it\n", questionRefused(t, ed, staged))
			requireSends(t, ed, questionForced(t, ed, staged), "extended")
		})
	})
	t.Run("the discard that it names", func(t *testing.T) {
		staleSavedOrNot(t, func(t *testing.T, saves int, staged bool) {
			ed := newListEditor(t)
			newListInsert(t, ed, "first", "extended", config.InsertFirst)
			draftMarkerSave(t, ed, saves)
			staleAPICommit(t, ed, remove)
			questionRefused(t, ed, staged)
			require.NoError(t, ed.DiscardSessionPath(strings.Fields(list)))
			assert.Empty(t, ed.PendingChanges(ed.session.ID))
			result, err := ed.CommitSession()
			require.NoError(t, err)
			assert.Empty(t, result.Conflicts)
			assert.Nil(t, walkPath(committedLoadTree(t, ed, ed.originalPath), ed.schema, first))
		})
	})
	t.Run("a set, then an insert", func(t *testing.T) {
		staleSavedOrNot(t, func(t *testing.T, saves int, staged bool) {
			ed := newListEditor(t)
			newListSet(t, ed, "first", "large")
			newListInsert(t, ed, "first", "extended", config.InsertFirst)
			draftMarkerSave(t, ed, saves)
			staleAPICommit(t, ed, remove)
			text := questionRefused(t, ed, staged)
			assert.Equal(t, 1, strings.Count(text, "commit refused: "), text)
			assert.Contains(t, text, removed)
			assert.Contains(t, text, "    + "+list+" extended\n")
			assert.Contains(t, text, "    + "+list+" large\n")
			assert.NotContains(t, text, "community\n", "nobody typed the creation of the container")
			assert.Contains(t, text, "publishes bgp group first with those settings only, or discard bgp group first drops them\n")
			requireSends(t, ed, questionForced(t, ed, staged), "extended", "large")
		})
	})
	t.Run("an insert, then a deactivation of it", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed := newListEditor(t)
			newListInsert(t, ed, "first", "extended", config.InsertFirst)
			require.NoError(t, ed.DeactivateLeafListValue(community, "send", "extended"))
			staleAPICommit(t, ed, remove)
			text := questionRefused(t, ed, staged)
			assert.Equal(t, 1, strings.Count(text, "commit refused: "), text)
			assert.Contains(t, text, removed)
			requireSends(t, ed, questionForced(t, ed, staged), "!extended")
		})
	})
	for name, edit := range map[string]func(ed *Editor) error{
		"insert beside a removed member": func(ed *Editor) error {
			return ed.InsertLeafListValue(community, "send", "extended", config.InsertFirst, "")
		},
		"deactivate a removed member": func(ed *Editor) error {
			return ed.DeactivateLeafListValue(community, "send", "standard")
		},
	} {
		t.Run(name, func(t *testing.T) {
			questionBothWays(t, func(t *testing.T, staged bool) {
				ed := savedReuseSeedGroups(t)
				require.NoError(t, edit(ed))
				staleAPICommit(t, ed, remove)
				text := questionRefused(t, ed, staged)
				assert.Contains(t, text, "committed="+conflictPathRemoved)
				assert.Contains(t, text, "    fix: discard "+list+" ")
				assert.NotContains(t, text, "commit refused: ", "one change is one question")
				assert.NotContains(t, text, "force")
			})
		})
	}
	t.Run("the older text is not stored", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			inner := []string{"bgp", "group", "first", "peer", "inner"}
			seed := newListEditor(t)
			require.NoError(t, seed.SetValue(inner, "description", "inner"))
			text := config.Serialize(savedReplayCommit(t, seed), seed.schema)

			ed, _, _ := newLoadSessionEditor(t, text)
			require.NoError(t, ed.InsertLeafListValue(append(inner, "session", "community"), "send", "extended", config.InsertFirst, ""))
			tree, err := config.NewParser(ed.schema).Parse(text)
			require.NoError(t, err)
			require.NotNil(t, walkPath(tree, ed.schema, first).RemoveListEntry("peer", "inner"))
			require.NoError(t, ed.store.WriteFile(ed.originalPath, []byte(config.Serialize(tree, ed.schema)), 0o600))
			assert.Contains(t, questionRefused(t, ed, staged),
				"commit refused: bgp group first peer inner is not in the configuration, and Ze cannot tell whether it was removed, "+
					"because the configuration you typed over is not stored any more\n"+
					"    + bgp group first peer inner session community send extended\n")
		})
	})
	t.Run("a colleague's pending entry", func(t *testing.T) {
		staleSavedOrNot(t, func(t *testing.T, saves int, staged bool) {
			ed := savedReplayEditor(t)
			other := creationReviewOther(t, ed)
			require.NoError(t, other.SetValue([]string{"bgp", "group", "third"}, "description", "theirs"))
			draftMarkerSave(t, other, 1)
			require.True(t, ed.LoadDraft())
			newListInsert(t, ed, "third", "extended", config.InsertFirst)
			draftMarkerSave(t, ed, saves)
			text := questionRefused(t, ed, staged)
			assert.Equal(t, 1, strings.Count(text, "commit refused: "), text)
			assert.Contains(t, text, "commit refused: bgp group third is a pending change of alice, "+
				"and your commit would publish it with your settings alone, before theirs\n"+
				"    + bgp group third session community send extended\n")
		})
	})
	for name, edit := range map[string]func(t *testing.T, ed *Editor){
		"its own entry": func(t *testing.T, ed *Editor) {
			t.Helper()
			newListInsert(t, ed, "fresh", "extended", config.InsertFirst)
		},
		"deleted and inserted again": func(t *testing.T, ed *Editor) {
			t.Helper()
			require.NoError(t, ed.DeleteByPath(first))
			newListInsert(t, ed, "first", "extended", config.InsertFirst)
		},
	} {
		t.Run(name, func(t *testing.T) {
			questionBothWays(t, func(t *testing.T, staged bool) {
				ed := newListEditor(t)
				edit(t, ed)
				staleAPICommit(t, ed, remove)
				staleCommits(t, ed, staged)
			})
		})
	}
}

// TestJoinedSettingAsks resumes a login that deletes or renames an entry from one
// that sets a leaf in it.
//
// VALIDATES: AC-43 at the commit: it is refused, before and after a save, names the
// entry and lists the leaf. Forced, it publishes the entry with that leaf alone.
// After a discard of either side it asks nothing. Neither does one login that
// deletes the entry and sets the leaf again, also after the resume.
// PREVENTS: an entry that comes back with one setting because two logins met.
func TestJoinedSettingAsks(t *testing.T) {
	target := savedReuseDummy("target")
	open := func(t *testing.T, rename bool) *Editor {
		t.Helper()
		store, configPath := resumeTestStore(t)
		remover := resumeAt(t, store, configPath, 1)
		if rename {
			savedReuseMove(t, remover, "rename", "target", "moved")
		} else {
			require.NoError(t, remover.DeleteByPath(target))
		}
		ed := resumeAt(t, store, configPath, 2)
		draftRebuildSet(t, ed, "target", "mtu", "1500")
		require.NoError(t, ed.ResumeEarlierSession(remover.SessionID()))
		require.Len(t, resumeJoinedOf(t, ed), 1)
		return ed
	}
	for verb, rename := range map[string]bool{"deletion": false, "rename": true} {
		t.Run(verb, func(t *testing.T) {
			staleSavedOrNot(t, func(t *testing.T, saves int, staged bool) {
				ed := open(t, rename)
				draftMarkerSave(t, ed, saves)
				assert.Equal(t, staleHeading+
					"commit refused: your "+verb+" removes interface dummy target, and another session you resumed set something in it\n"+
					"    - interface dummy target mtu 1400\n"+
					"    + interface dummy target mtu 1500\n"+
					"    fix: commit now force publishes interface dummy target with that only, or "+
					"discard interface dummy target mtu drops it\n", questionRefused(t, ed, staged))

				want := draftMarkerWant{"sibling": draftRebuildSibling(), "target": {"mtu": "1500"}}
				if rename {
					want["moved"] = draftRebuildTarget()
				}
				assert.Equal(t, want, draftRebuildLeaves(t, ed, questionForced(t, ed, staged)))
			})
		})
		t.Run(verb+", the setting discarded", func(t *testing.T) {
			questionBothWays(t, func(t *testing.T, staged bool) {
				ed := open(t, rename)
				require.NoError(t, ed.DiscardSessionPath(append(savedReuseDummy("target"), "mtu")))
				assert.Empty(t, resumeJoinedOf(t, ed))
				staleCommits(t, ed, staged)
			})
		})
	}
	t.Run("the rename discarded", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed := open(t, true)
			require.NoError(t, ed.DiscardSessionPath(savedReuseDummy("moved")))
			assert.False(t, takeOutDraftExists(ed), "nothing saved is left, so no line is left either")
			staleCommits(t, ed, staged)
		})
	})
	t.Run("two settings", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			store, configPath := resumeTestStore(t)
			remover := resumeAt(t, store, configPath, 1)
			require.NoError(t, remover.DeleteByPath(target))
			ed := resumeAt(t, store, configPath, 2)
			draftRebuildSet(t, ed, "target", "mtu", "1500")
			draftRebuildSet(t, ed, "target", "description", "typed")
			require.NoError(t, ed.ResumeEarlierSession(remover.SessionID()))
			assert.Contains(t, questionRefused(t, ed, staged),
				"    fix: commit now force publishes interface dummy target with those settings only, or "+
					"discard interface dummy target description and discard interface dummy target mtu drop them\n")

			require.NoError(t, ed.DiscardSessionPath(append(savedReuseDummy("target"), "description")))
			require.NoError(t, ed.DiscardSessionPath(append(savedReuseDummy("target"), "mtu")))
			assert.Equal(t, draftMarkerWant{"sibling": draftRebuildSibling()},
				draftRebuildLeaves(t, ed, creationReviewCommit(t, ed, staged)), "the deletion is still there")
		})
	})
	t.Run("deleted and set again after the resume", func(t *testing.T) {
		staleSavedOrNot(t, func(t *testing.T, saves int, staged bool) {
			ed := open(t, false)
			require.NoError(t, ed.DeleteByPath(target))
			draftRebuildSet(t, ed, "target", "mtu", "1600")
			draftMarkerSave(t, ed, saves)
			staleCommits(t, ed, staged)
		})
	})
	t.Run("one login", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed := savedReplayEditor(t)
			require.NoError(t, ed.DeleteByPath(target))
			draftRebuildSet(t, ed, "target", "mtu", "1500")
			staleCommits(t, ed, staged)
		})
	})
}
