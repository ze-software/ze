// Related: editor_commit_stale.go -- the questions about a creation that Ze recorded by itself.
// Related: editor_implicit_create.go -- records the creation, with the mark of the created entry.
// Related: editor_commit_stale_test.go -- the same questions about what the session set.

package cli

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// impliedForeign has alice save lines, shows them to ed, and answers her session.
func impliedForeign(t *testing.T, ed *Editor, lines ...string) *Editor {
	t.Helper()
	other := creationReviewOther(t, ed)
	activationRun(t, other, lines...)
	draftMarkerSave(t, other, 1)
	require.True(t, ed.LoadDraft())
	return other
}

// impliedDummy opens a session that sees interface dummy x, pending for alice.
func impliedDummy(t *testing.T) (ed, other *Editor) {
	t.Helper()
	ed = savedReplayEditor(t)
	return ed, impliedForeign(t, ed, "set interface dummy x description test", "set interface dummy x mtu 1400")
}

// impliedAskedOnce requires one question in text, about entry.
func impliedAskedOnce(t *testing.T, text, entry string) {
	t.Helper()
	assert.Equal(t, 1, strings.Count(text, "    fix: "), text)
	assert.Contains(t, text, "commit refused: "+entry+" ")
}

// TestImpliedCreationOfCopySource copies an entry that only a colleague's pending
// change makes, with nothing but a deletion of the session in it.
//
// VALIDATES: AC-1, AC-3, AC-4, AC-5 and AC-6 of the spec
// commit-asks-about-implied-creation: the commit asks about the source once, names
// both ways out, and each does what it says. A source that the session made itself
// asks nothing.
// PREVENTS: a commit that publishes the source and its copy, both empty, after the
// colleague discarded the source.
func TestImpliedCreationOfCopySource(t *testing.T) {
	const gone = "commit refused: interface dummy x was another user's pending change when you typed, and it is not in the configuration\n"
	source := savedReuseDummy("x")
	published := func(more ...string) draftMarkerWant {
		want := draftMarkerWant{"sibling": draftRebuildSibling(), "target": draftRebuildTarget()}
		for _, name := range more {
			want[name] = map[string]string{}
		}
		return want
	}
	// copied has thomas delete the mtu of alice's x and copy x to y. She then discards.
	copied := func(t *testing.T, saves int) *Editor {
		t.Helper()
		ed, other := impliedDummy(t)
		activationRun(t, ed, "delete interface dummy x mtu", "copy interface dummy x to y")
		draftMarkerSave(t, ed, saves)
		require.NoError(t, other.DiscardSessionPath(nil))
		return ed
	}

	t.Run("force", func(t *testing.T) {
		staleSavedOrNot(t, func(t *testing.T, saves int, staged bool) {
			ed := copied(t, saves)
			assert.Equal(t, staleHeading+gone+
				"    fix: commit now force publishes interface dummy x with no settings, or "+
				"discard interface dummy x drops your changes there and your copies of it\n", questionRefused(t, ed, staged))
			assert.Equal(t, published("x", "y"), draftRebuildLeaves(t, ed, questionForced(t, ed, staged)))
		})
	})
	t.Run("discard", func(t *testing.T) {
		staleSavedOrNot(t, func(t *testing.T, saves int, staged bool) {
			ed := copied(t, saves)
			questionRefused(t, ed, staged)
			require.NoError(t, ed.DiscardSessionPath(source))
			assert.Empty(t, pendingKinds(ed, ed.session.ID))
			result, err := ed.CommitSession()
			require.NoError(t, err)
			assert.Empty(t, result.Conflicts)
			assert.Equal(t, published(), draftRebuildLeaves(t, ed, committedLoadTree(t, ed, ed.originalPath)))
		})
	})
	t.Run("a setting deleted after the copy", func(t *testing.T) {
		staleSavedOrNot(t, func(t *testing.T, saves int, staged bool) {
			ed := savedReplayEditor(t)
			other := impliedForeign(t, ed, "set interface dummy x mtu 1400")
			activationRun(t, ed, "set interface dummy x description mine", "copy interface dummy x to y",
				"delete interface dummy x description")
			draftMarkerSave(t, ed, saves)
			require.NoError(t, other.DiscardSessionPath(nil))
			text := questionRefused(t, ed, staged)
			impliedAskedOnce(t, text, "interface dummy x")
			assert.Contains(t, text, gone)
		})
	})
	t.Run("the deletion discarded after the copy", func(t *testing.T) {
		staleSavedOrNot(t, func(t *testing.T, saves int, staged bool) {
			ed, other := impliedDummy(t)
			activationRun(t, ed, "delete interface dummy x mtu", "copy interface dummy x to y")
			draftMarkerSave(t, ed, saves)
			require.NoError(t, ed.DiscardSessionPath(strings.Fields("interface dummy x mtu")))
			require.NoError(t, other.DiscardSessionPath(nil))
			text := questionRefused(t, ed, staged)
			impliedAskedOnce(t, text, "interface dummy x")
			assert.Contains(t, text, gone)
		})
	})
	t.Run("the colleague still has it", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed, _ := impliedDummy(t)
			activationRun(t, ed, "delete interface dummy x mtu", "copy interface dummy x to y")
			text := questionRefused(t, ed, staged)
			assert.Equal(t, 1, strings.Count(text, "interface dummy x is a pending change of alice, "+
				"and your commit would publish it with no settings, before theirs"), text)
			assert.NotContains(t, text, "your settings alone")
		})
	})

	for name, edits := range map[string][]string{
		"its own entry, copied after a deletion": {
			"set interface dummy x mtu 1400", "set interface dummy x description mine",
			"delete interface dummy x mtu", "copy interface dummy x to y",
		},
		"its own entry, emptied after the copy": {
			"set interface dummy x mtu 1400", "copy interface dummy x to y", "delete interface dummy x mtu",
		},
		"a peer it made in a group it renamed": {
			"rename bgp group first to second", "set bgp group second peer mine description a",
			"set bgp group second peer mine session asn remote 65010",
			"delete bgp group second peer mine description", "copy bgp group second peer mine to other",
		},
	} {
		t.Run(name, func(t *testing.T) {
			questionBothWays(t, func(t *testing.T, staged bool) {
				ed := newListEditor(t)
				activationRun(t, ed, edits...)
				staleCommits(t, ed, staged)
			})
		})
	}
}

// TestImpliedCreationOfMovedEntry moves an entry of a list in which the session
// deleted a setting of a colleague's pending entry. The move records a creation of
// that entry too.
//
// VALIDATES: a creation recorded for a list that holds a move asks like one that a
// copy needs.
// PREVENTS: an empty entry published beside the moved one.
func TestImpliedCreationOfMovedEntry(t *testing.T) {
	questionBothWays(t, func(t *testing.T, staged bool) {
		ed, other := impliedDummy(t)
		activationRun(t, ed, "delete interface dummy x mtu", "insert interface dummy target before sibling")
		require.NoError(t, other.DiscardSessionPath(nil))
		text := questionRefused(t, ed, staged)
		impliedAskedOnce(t, text, "interface dummy x")
		assert.Contains(t, text, "publishes interface dummy x with no settings, or discard interface dummy x drops your changes there\n")
	})
}

// TestImpliedCreationBesideContestedDeletion is TestImpliedCreationOfMovedEntry while
// the colleague still has the setting pending that the session deleted.
//
// VALIDATES: the deletion and the entry are one question, which a save tells too.
// Forced, the commit takes that setting alone from the colleague. The discard that it
// names ends it.
// PREVENTS: two questions about one entry, and a forced commit that takes a setting
// which the question does not name.
func TestImpliedCreationBesideContestedDeletion(t *testing.T) {
	const asked = "commit refused: interface dummy x is a pending change of alice, and your commit would publish it " +
		"with no settings, before theirs. You deleted interface dummy x mtu, which they set\n" +
		"    + interface dummy x mtu 1400\n" +
		"    fix: commit now force publishes interface dummy x with no settings and discards theirs to interface dummy x mtu, or " +
		"discard interface dummy x drops your changes there\n"
	edit := func(t *testing.T) (ed, other *Editor) {
		t.Helper()
		ed, other = impliedDummy(t)
		activationRun(t, ed, "delete interface dummy x mtu", "insert interface dummy target before sibling")
		return ed, other
	}
	questionBothWays(t, func(t *testing.T, staged bool) {
		ed, other := edit(t)
		draftMarkerSave(t, ed, 1)
		assert.Contains(t, ed.SaveNotice(), asked)
		assert.Equal(t, staleHeading+asked, questionRefused(t, ed, staged))
		questionForced(t, ed, staged)
		assert.Equal(t, []string{"set interface dummy x description"}, questionLeft(t, other, "thomas", "interface dummy x mtu"))
	})
	t.Run("discard", func(t *testing.T) {
		ed, other := edit(t)
		require.NoError(t, ed.DiscardSessionPath(savedReuseDummy("x")))
		staleCommits(t, ed, false)
		assert.Len(t, pendingKinds(other, other.session.ID), 2, "alice keeps both settings")
	})
}

// TestImpliedCreationOfDeletedMember inserts a member in a group that only a
// colleague's pending change makes, and deletes it again. The creation of its
// container stays.
//
// VALIDATES: AC-2, AC-3 and AC-4 of the spec commit-asks-about-implied-creation: the
// commit names the group and the colleague, and the colleague keeps what is pending.
// PREVENTS: a colleague's group published without the colleague's settings by
// somebody who has nothing in it.
func TestImpliedCreationOfDeletedMember(t *testing.T) {
	const theirs = "set bgp group fresh session asn remote"
	fresh := []string{"bgp", "group", "fresh"}
	deleted := func(t *testing.T, saves int) (ed, other *Editor) {
		t.Helper()
		ed = newListEditor(t)
		other = impliedForeign(t, ed, theirs+" 65010")
		newListInsert(t, ed, "fresh", "standard", config.InsertFirst)
		newListDelete(t, ed, "fresh", "standard")
		draftMarkerSave(t, ed, saves)
		return ed, other
	}
	t.Run("force", func(t *testing.T) {
		staleSavedOrNot(t, func(t *testing.T, saves int, staged bool) {
			ed, other := deleted(t, saves)
			assert.Equal(t, staleHeading+
				"commit refused: bgp group fresh is a pending change of alice, "+
				"and your commit would publish it with no settings, before theirs\n"+
				"    fix: commit now force publishes bgp group fresh with no settings, or "+
				"discard bgp group fresh drops your changes there\n", questionRefused(t, ed, staged))

			group := walkPath(questionForced(t, ed, staged), ed.schema, fresh)
			require.NotNil(t, group, noteStored(t, ed.store, ed.originalPath))
			assert.Empty(t, group.Values())
			assert.Empty(t, other.TakeDiscardNotice(), "nothing was taken from her")
			assert.Equal(t, []string{theirs}, pendingKinds(other, other.session.ID))
		})
	})
	t.Run("discard", func(t *testing.T) {
		staleSavedOrNot(t, func(t *testing.T, saves int, staged bool) {
			ed, other := deleted(t, saves)
			questionRefused(t, ed, staged)
			require.NoError(t, ed.DiscardSessionPath(fresh))
			assert.Empty(t, pendingKinds(ed, ed.session.ID))
			result, err := ed.CommitSession()
			require.NoError(t, err)
			assert.Empty(t, result.Conflicts)
			assert.Nil(t, walkPath(committedLoadTree(t, ed, ed.originalPath), ed.schema, fresh))
			assert.Equal(t, []string{theirs}, pendingKinds(other, other.session.ID))
		})
	})
	t.Run("its own group", func(t *testing.T) {
		staleSavedOrNot(t, func(t *testing.T, saves int, staged bool) {
			ed := newListEditor(t)
			newListInsert(t, ed, "fresh", "standard", config.InsertFirst)
			newListDelete(t, ed, "fresh", "standard")
			draftMarkerSave(t, ed, saves)
			staleCommits(t, ed, staged)
		})
	})
}

// TestImpliedCreationBesideUnfittingInsert copies a colleague's pending group after
// an insert beside a member of the colleague, who then discards the group.
//
// VALIDATES: AC-7 of the spec commit-asks-about-implied-creation: each insert that
// does not fit is one question, and Ze's creation of the group is asked about only
// when none of them is left.
// PREVENTS: two questions about one change, and a group that comes back empty once
// the inserts are discarded.
func TestImpliedCreationBesideUnfittingInsert(t *testing.T) {
	questionBothWays(t, func(t *testing.T, staged bool) {
		ed := newListEditor(t)
		other := impliedForeign(t, ed, "set bgp group fresh session community send standard")
		newListInsert(t, ed, "fresh", "extended", config.InsertFirst)
		activationRun(t, ed, "copy bgp group fresh to other")
		require.NoError(t, other.DiscardSessionPath(nil))

		text := questionRefused(t, ed, staged)
		assert.Equal(t, 2, strings.Count(text, "committed="+conflictPathRemoved), text)
		assert.NotContains(t, text, "commit refused: ", "one change is one question")

		for _, group := range []string{"fresh", "other"} {
			path := append(savedReuseCommunity(group), "send", "extended")
			assert.Contains(t, text, "discard "+strings.Join(path, " "))
			require.NoError(t, ed.DiscardSessionPath(path))
		}
		text = questionRefused(t, ed, staged)
		impliedAskedOnce(t, text, "bgp group fresh")
		assert.Contains(t, text, "commit now force publishes bgp group fresh with no settings, or "+
			"discard bgp group fresh drops your changes there and your copies of it\n")
	})
}

// TestImpliedCreationInRemovedGroup inserts a member in a committed group, deletes
// it again, and has somebody remove the group.
//
// VALIDATES: AC-8 of the spec commit-asks-about-implied-creation, and one question
// where the session also changed a setting of the group that had a value.
// PREVENTS: a removed group that comes back empty, and two questions about one entry.
func TestImpliedCreationInRemovedGroup(t *testing.T) {
	const remove = "delete bgp group first"
	first := []string{"bgp", "group", "first"}
	emptied := func(t *testing.T, edits ...string) *Editor {
		t.Helper()
		ed := newListEditor(t)
		activationRun(t, ed, edits...)
		newListInsert(t, ed, "first", "standard", config.InsertFirst)
		newListDelete(t, ed, "first", "standard")
		return ed
	}
	t.Run("force", func(t *testing.T) {
		staleSavedOrNot(t, func(t *testing.T, saves int, staged bool) {
			ed := emptied(t)
			draftMarkerSave(t, ed, saves)
			staleAPICommit(t, ed, remove)
			assert.Equal(t, staleHeading+
				"commit refused: bgp group first was removed from the configuration while you were editing\n"+
				"    fix: commit now force publishes bgp group first with no settings, or "+
				"discard bgp group first drops your changes there\n", questionRefused(t, ed, staged))
			group := walkPath(questionForced(t, ed, staged), ed.schema, first)
			require.NotNil(t, group, noteStored(t, ed.store, ed.originalPath))
			assert.Empty(t, group.Values())
		})
	})
	t.Run("discard", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed := emptied(t)
			staleAPICommit(t, ed, remove)
			questionRefused(t, ed, staged)
			require.NoError(t, ed.DiscardSessionPath(first))
			assert.Empty(t, pendingKinds(ed, ed.session.ID))
			result, err := ed.CommitSession()
			require.NoError(t, err)
			assert.Empty(t, result.Conflicts)
			assert.Nil(t, walkPath(committedLoadTree(t, ed, ed.originalPath), ed.schema, first))
		})
	})
	t.Run("a changed setting beside it", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed := emptied(t, "set bgp group first description mine")
			staleAPICommit(t, ed, remove)
			text := questionRefused(t, ed, staged)
			assert.Contains(t, text, "bgp group first description")
			assert.NotContains(t, text, "commit refused: ", "one entry is one question")
			require.NoError(t, ed.DiscardSessionPath(strings.Fields("bgp group first description")))
			impliedAskedOnce(t, questionRefused(t, ed, staged), "bgp group first")
		})
	})
}

// TestImpliedCreationForcedPerDeletion forces the commit after each way to take an
// inserted member away again, in a group that only a colleague's pending change makes.
//
// VALIDATES: the commit asks, and a forced one publishes the group, as the question
// says.
// PREVENTS: a question that promises a group that the committed text then lacks.
func TestImpliedCreationForcedPerDeletion(t *testing.T) {
	const community = "bgp group fresh session community"
	for name, removed := range map[string]string{
		"member": community + " send standard", "list": community + " send",
		"container": community, "container around it": "bgp group fresh session",
	} {
		t.Run(name, func(t *testing.T) {
			questionBothWays(t, func(t *testing.T, staged bool) {
				ed := newListEditor(t)
				impliedForeign(t, ed, "set bgp group fresh description theirs")
				activationRun(t, ed, "insert "+community+" send standard first", "delete "+removed)
				impliedAskedOnce(t, questionRefused(t, ed, staged), "bgp group fresh")
				group := walkPath(questionForced(t, ed, staged), ed.schema, strings.Fields("bgp group fresh"))
				require.NotNil(t, group, noteStored(t, ed.store, ed.originalPath))
				assert.Empty(t, group.Values())
			})
		})
	}
}

// TestLastMemberDeletedLeavesNoRecord deletes the only member of a leaf-list in a
// group that the session created, with each kind of commit.
//
// VALIDATES: the committed text has the group, and no delete line.
// PREVENTS: a commit that answers success and loses the group, because its text holds
// nothing of the group but the record of a deletion.
func TestLastMemberDeletedLeavesNoRecord(t *testing.T) {
	const list = "bgp group mine session community send standard"
	mine := strings.Fields("bgp group mine")
	edit := func(t *testing.T, ed *Editor) {
		t.Helper()
		require.NoError(t, ed.CreateEntry(mine))
		activationRun(t, ed, "insert "+list+" first", "delete "+list)
	}
	questionBothWays(t, func(t *testing.T, staged bool) {
		ed := newListEditor(t)
		edit(t, ed)
		assert.NotNil(t, walkPath(creationReviewCommit(t, ed, staged), ed.schema, mine))
	})
	t.Run("api", func(t *testing.T) {
		ed := newListEditor(t)
		api := openDeltaEditor(t, ed.store, ed.originalPath)
		edit(t, api)
		_, err := api.CommitDelta(sourceaccess.LocalCommitOrigin(), nil)
		require.NoError(t, err)
		text := noteStored(t, ed.store, ed.originalPath)
		assert.NotNil(t, walkPath(committedLoadTree(t, ed, ed.originalPath), ed.schema, mine), text)
		assert.NotContains(t, text, "delete bgp group mine")
	})
}
