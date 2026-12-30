// Design: docs/architecture/config/change-file-structural-ops.md -- what a commit asks about a moved list entry
// Related: editor_commit_moves.go -- askMoves and moveConflict
// Related: editor_insert_entry_test.go -- the order of a moved list, and the helpers used here

package cli

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

// insertAskConfig has zulu behind mike, with an entry on each side of the two.
const insertAskConfig = `bgp {
  router-id 1.2.3.4;
  session { asn { local 65000; } }
  peer alpha { connection { remote { ip 192.0.2.2; } } session { asn { remote 65002; } } }
  peer mike { connection { remote { ip 192.0.2.3; } } session { asn { remote 65003; } } }
  peer zulu { connection { remote { ip 192.0.2.1; } } session { asn { remote 65001; } } }
  peer oscar { connection { remote { ip 192.0.2.5; } } session { asn { remote 65005; } } }
}
`

const (
	insertAsked  = "commit refused: insert bgp peer zulu before alpha: "
	insertAnswer = "\n    fix: commit now force applies your insert, or discard bgp peer zulu " +
		"keeps the committed order and drops your other changes to zulu\n"
)

// insertRun runs steps on the peers of ed, one after the other: "move zulu before
// alpha", "rename mike m2", "copy mike m2", "delete mike", "deactivate mike" or
// "set mike".
func insertRun(t *testing.T, ed *Editor, steps ...string) {
	t.Helper()
	bgp := []string{"bgp"}
	for _, step := range steps {
		words := strings.Fields(step)
		switch words[0] {
		case "move":
			insertMovePeer(t, ed, words[1], words[2], words[3])
		case "rename":
			require.NoError(t, ed.RenameListEntry(bgp, "peer", words[1], []string{words[2]}), step)
		case "copy":
			require.NoError(t, ed.CopyListEntry(bgp, "peer", words[1], []string{words[2]}), step)
		case "delete":
			insertDeletePeer(t, ed, words[1])
		case "deactivate":
			require.NoError(t, ed.DeactivatePath([]string{"bgp", "peer", words[1]}), step)
		case "set":
			insertSetPeer(t, ed, words[1])
		default:
			t.Fatalf("unknown step %q", step)
		}
	}
}

// insertCommitElsewhere commits steps from an editor without a session, which asks
// nobody and stores the text it replaces.
func insertCommitElsewhere(t *testing.T, ed *Editor, steps ...string) {
	t.Helper()
	plain, err := NewEditorWithStorage(ed.store, ed.originalPath)
	require.NoError(t, err)
	t.Cleanup(func() { plain.Close() }) //nolint:errcheck,gosec // Best effort cleanup
	before := noteStored(t, ed.store, ed.originalPath)
	insertRun(t, plain, steps...)
	_, err = plain.Save()
	require.NoError(t, err)
	require.NotEqual(t, before, noteStored(t, ed.store, ed.originalPath), "the other commit changed something")
}

// insertPeers answers the peers of the committed configuration, in order.
func insertPeers(t *testing.T, ed *Editor) []string {
	t.Helper()
	return insertOrder(committedLoadTree(t, ed, ed.originalPath), ed.schema, "bgp", "peer")
}

// TestInsertEntryStaleConflict moves a peer, and another commit removes the moved
// peer or its reference.
//
// VALIDATES: spec-config-list-entry-insert AC-8: the save goes through with a
// notice and shows the committed order, the commit is refused with the insert as
// typed, what is gone and the way on, a forced one with the same text, and the
// discard ends it and leaves the other changes.
// PREVENTS: R-1, a raw replay error with no command in it.
func TestInsertEntryStaleConflict(t *testing.T) {
	const (
		again   = " drops the insert and your other changes to zulu; then insert it beside another entry\n"
		dropped = " drops the insert and your other changes to zulu\n"
	)
	for _, tc := range []struct {
		name            string
		typed, others   []string
		problem, fix    string
		discard         string
		draft, answered []string
	}{
		{
			"the reference deleted", []string{"move zulu before alpha"}, []string{"delete alpha"},
			"insert bgp peer zulu before alpha cannot be applied: alpha is not in the configuration", again, "zulu",
			[]string{"mike", "zulu", "oscar"},
			[]string{"mike", "zulu", "oscar"},
		},
		{
			"the reference renamed", []string{"move zulu before alpha"}, []string{"rename alpha bravo"},
			"insert bgp peer zulu before alpha cannot be applied: alpha is not in the configuration", again, "zulu",
			[]string{"bravo", "mike", "zulu", "oscar"},
			[]string{"bravo", "mike", "zulu", "oscar"},
		},
		{
			"the moved peer deleted", []string{"move zulu before alpha"}, []string{"delete zulu"},
			"insert bgp peer zulu before alpha cannot be applied: zulu is not in the configuration", dropped, "zulu",
			[]string{"alpha", "mike", "oscar"},
			[]string{"alpha", "mike", "oscar"},
		},
		{
			"the moved peer renamed", []string{"move zulu before alpha"}, []string{"rename zulu yankee"},
			"insert bgp peer zulu before alpha cannot be applied: zulu is not in the configuration", dropped, "zulu",
			[]string{"alpha", "mike", "yankee", "oscar"},
			[]string{"alpha", "mike", "yankee", "oscar"},
		},
		{
			"both deleted", []string{"move zulu before alpha"}, []string{"delete zulu", "delete alpha"},
			"insert bgp peer zulu before alpha cannot be applied: zulu is not in the configuration, " +
				"and alpha is not in the configuration", dropped, "zulu",
			[]string{"mike", "oscar"},
			[]string{"mike", "oscar"},
		},
		{
			"a peer made here", []string{"set yankee", "move yankee before alpha"}, []string{"delete alpha"},
			"insert bgp peer yankee before alpha cannot be applied: alpha is not in the configuration",
			" drops the insert and yankee, which you made; then make it again and insert it beside another entry\n", "yankee",
			[]string{"mike", "zulu", "oscar", "yankee"},
			[]string{"mike", "zulu", "oscar"},
		},
		{
			"a peer renamed after the move", []string{"move zulu before alpha", "rename zulu yankee"}, []string{"delete alpha"},
			"insert bgp peer zulu before alpha cannot be applied: alpha is not in the configuration", again, "zulu",
			[]string{"mike", "yankee", "oscar"},
			[]string{"mike", "zulu", "oscar"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			questionBothWays(t, func(t *testing.T, staged bool) {
				ed := openInsertSession(t, insertAskConfig)
				insertRun(t, ed, tc.typed...)
				insertRun(t, ed, "set oscar")
				require.NoError(t, ed.SaveDraft())
				assert.Empty(t, ed.SaveNotice(), "everything fits")

				insertCommitElsewhere(t, ed, tc.others...)
				require.NoError(t, ed.SaveDraft())
				asked := "commit refused: " + tc.problem + "\n    fix: discard bgp peer " + tc.discard + tc.fix
				assert.Equal(t, unfittingNotice+asked, ed.SaveNotice())
				assert.Equal(t, tc.draft, insertOrder(draftMarkerSaved(t, ed), ed.schema, "bgp", "peer"), "the draft")
				assert.Len(t, insertRecorded(t, ed), 1, "the move stays pending")

				assert.Equal(t, staleHeading+asked, questionRefused(t, ed, staged))
				assert.Equal(t, staleHeading+asked, unfittingForced(t, ed, staged))

				require.NoError(t, ed.DiscardSessionPath([]string{"bgp", "peer", tc.discard}))
				savedDraftCommit(t, ed, staged)
				assert.Equal(t, tc.answered, insertPeers(t, ed))
				insertRequireOnlyOscar(t, ed)
			})
		})
	}

	t.Run("a copy of a peer that was deleted while its move waits", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed, other := insertOpenBeside(t, insertAskConfig)
			insertRun(t, ed, "move alpha before x", "copy alpha a2", "delete alpha")
			require.NoError(t, ed.SaveDraft())
			asked := "commit refused: a2 has no place: you copied it from alpha, you placed alpha before x and then deleted it, " +
				"and x is not in the configuration. x is a pending change of alice\n" +
				"    fix: commit again when x is committed, or discard bgp peer a2 drops a2; then make it again\n"
			assert.Equal(t, unfittingNotice+asked, ed.SaveNotice())
			assert.Equal(t, staleHeading+asked, questionRefused(t, ed, staged))
			assert.Equal(t, staleHeading+asked, unfittingForced(t, ed, staged))

			savedDraftCommit(t, other, false)
			savedDraftCommit(t, ed, staged)
			assert.Equal(t, []string{"mike", "zulu", "oscar", "a2", "x"}, insertPeers(t, ed))
		})
	})
}

// insertRequireOnlyOscar requires that the setting "set oscar" typed is committed.
func insertRequireOnlyOscar(t *testing.T, ed *Editor) {
	t.Helper()
	timer := walkPath(committedLoadTree(t, ed, ed.originalPath), ed.schema, []string{"bgp", "peer", "oscar", "timer"})
	require.NotNil(t, timer, "the other change of the session is committed")
	value, _ := timer.Get("receive-hold-time")
	assert.Equal(t, "120", value)
}

// TestInsertEntryLiveConflict moves a peer that a colleague changed and did not
// commit.
//
// VALIDATES: spec-config-list-entry-insert AC-9: another move, a deletion, a rename
// or a copy onto the name is a LIVE question, which a forced commit answers with
// this move. The same move and a setting inside the peer ask nothing. A colleague
// commits a peer they made, whoever moved it meanwhile.
// PREVENTS: R-2, the move of one user lost without a word.
func TestInsertEntryLiveConflict(t *testing.T) {
	for _, tc := range []struct {
		name   string
		theirs []string
		asks   []string // Empty when nothing is asked.
	}{
		{"another move", []string{"move zulu after oscar"}, []string{"insert bgp peer zulu before alpha", "insert bgp peer zulu after oscar"}},
		{"a deletion", []string{"delete zulu"}, []string{"LIVE bgp peer zulu: you=insert bgp peer zulu before alpha"}},
		{"a rename", []string{"rename zulu yankee"}, []string{"alice renames bgp peer zulu to bgp peer yankee"}},
		{"a copy onto the name", []string{"delete zulu", "copy mike zulu"}, []string{"alice copies bgp peer mike to bgp peer zulu"}},
		{"a rename onto the name", []string{"delete zulu", "rename mike zulu"}, []string{"alice renames bgp peer mike to bgp peer zulu"}},
		{"another move after the same one", []string{"move zulu before alpha", "move zulu after oscar"}, []string{"insert bgp peer zulu before alpha", "insert bgp peer zulu after oscar"}},
		{"the same move", []string{"move zulu before alpha"}, nil},
		{"a setting inside", []string{"set zulu"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			questionBothWays(t, func(t *testing.T, staged bool) {
				want := []string{"zulu", "alpha", "mike", "oscar"}
				ed := openInsertSession(t, insertAskConfig)
				// The colleague types first: a rename of a peer that somebody has moved
				// is refused at once (validateRenameLiveConflict).
				other := creationReviewOther(t, ed)
				insertRun(t, other, tc.theirs...)
				insertRun(t, ed, "move zulu before alpha")
				require.NoError(t, other.SaveDraft())

				if len(tc.asks) == 0 {
					savedDraftCommit(t, ed, staged)
					assert.Equal(t, want, insertPeers(t, ed))
					return
				}
				asked := questionRefused(t, ed, staged)
				for _, part := range tc.asks {
					assert.Contains(t, asked, part)
				}
				assert.Contains(t, asked, "alice")
				assert.Contains(t, asked, "commit now force")
				questionForced(t, ed, staged)
				assert.Equal(t, want, insertPeers(t, ed))
			})
		})
	}

	t.Run("the peer a colleague made", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed := openInsertSession(t, insertAskConfig)
			other := creationReviewOther(t, ed)
			// The move beside x records that alice made x.
			insertRun(t, other, "set x", "move mike after x")
			require.NoError(t, other.SaveDraft())
			require.True(t, ed.LoadDraft())
			insertRun(t, ed, "move x before alpha")
			require.NoError(t, ed.SaveDraft())

			savedDraftCommit(t, other, staged)
			assert.Equal(t, []string{"alpha", "zulu", "oscar", "x", "mike"}, insertPeers(t, ed))
		})
	})
}

// TestInsertEntryColleagueCommitsFirst moves a peer and does not commit it, and the
// colleague who also changed that peer commits first.
//
// VALIDATES: spec-config-list-entry-insert AC-9: whoever commits first gets the LIVE
// question, with the insert of the other one in it. Forced, the commit of the
// colleague takes that insert alone, and the one who typed it is told.
// PREVENTS: R-2 from the other side: a colleague whose commit undoes a pending move
// without a word.
func TestInsertEntryColleagueCommitsFirst(t *testing.T) {
	for _, tc := range []struct {
		name   string
		theirs []string
		asks   string
		want   []string
	}{
		{"another move", []string{"move zulu after oscar"}, "LIVE bgp peer zulu: you=insert bgp peer zulu after oscar", []string{"alpha", "mike", "oscar", "zulu"}},
		{"a deletion", []string{"delete zulu"}, "LIVE bgp peer zulu: you=", []string{"alpha", "mike", "oscar"}},
		{"a rename", []string{"rename zulu yankee"}, "you rename bgp peer zulu to bgp peer yankee", []string{"alpha", "mike", "yankee", "oscar"}},
		{"a rename onto the name", []string{"delete zulu", "rename mike zulu"}, "you rename bgp peer mike to bgp peer zulu", []string{"alpha", "zulu", "oscar"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			staleSavedOrNot(t, func(t *testing.T, saves int, staged bool) {
				ed := openInsertSession(t, insertAskConfig)
				other := creationReviewOther(t, ed)
				insertRun(t, other, tc.theirs...)
				insertRun(t, ed, "move zulu before alpha", "set oscar")
				draftMarkerSave(t, ed, saves)

				asked := questionRefused(t, other, staged)
				for _, part := range []string{tc.asks, "insert bgp peer zulu before alpha", "thomas", "commit now force"} {
					assert.Contains(t, asked, part)
				}
				questionForced(t, other, staged)
				assert.Equal(t, tc.want, insertPeers(t, ed))
				assert.Equal(t, []string{"set bgp peer oscar timer receive-hold-time"},
					questionLeft(t, ed, questionColleague, "bgp peer zulu"))
			})
		})
	}
}

// TestInsertEntryMovedByAnother commits a move after another commit changed the
// order of the list.
//
// VALIDATES: spec-config-list-entry-insert AC-21 and AC-25: one question with the
// insert as typed when the place of the moved peer differs, told by a save too, and
// a forced commit applies the insert. Nothing is asked when only another peer or
// the reference has another place (C-2), and when the peer stands where the insert
// puts it already.
// PREVENTS: R-12, a commit that undoes the move of somebody else without a word.
func TestInsertEntryMovedByAnother(t *testing.T) {
	for _, tc := range []struct {
		name    string
		others  []string
		problem string // Empty when nothing is asked.
		forced  []string
	}{
		{
			"moved behind", []string{"move zulu after oscar"},
			"zulu stood after mike and now stands after oscar",
			[]string{"zulu", "alpha", "mike", "oscar"},
		},
		{
			"moved first, with a peer behind it", []string{"move zulu before alpha", "set n", "move n after zulu"},
			"zulu stood after mike and now stands first",
			[]string{"n", "zulu", "alpha", "mike", "oscar"},
		},
		{"moved first", []string{"move zulu before alpha"}, "", []string{"zulu", "alpha", "mike", "oscar"}},
		{
			"the neighbor moved", []string{"move mike after oscar"},
			"zulu stood after mike and now stands after alpha",
			[]string{"zulu", "alpha", "oscar", "mike"},
		},
		{
			"the neighbor deleted", []string{"delete mike"},
			"zulu stood after mike and now stands after alpha. mike is no longer in the configuration",
			[]string{"zulu", "alpha", "oscar"},
		},
		{
			"the neighbor renamed", []string{"rename mike m2"},
			"zulu stood after mike and now stands after m2. mike is no longer in the configuration",
			[]string{"zulu", "alpha", "m2", "oscar"},
		},
		{
			"a peer put between", []string{"set n", "move n before zulu"},
			"zulu stood after mike and now stands after n",
			[]string{"zulu", "alpha", "mike", "n", "oscar"},
		},
		{
			"moved with its neighbor", []string{"move mike after oscar", "move zulu after mike"},
			"zulu still stands after mike, but oscar stood after zulu and now stands before it",
			[]string{"zulu", "alpha", "oscar", "mike"},
		},
		{
			"an unrelated peer to the other side", []string{"move oscar after alpha"},
			"zulu still stands after mike, but oscar stood after zulu and now stands before it",
			[]string{"zulu", "alpha", "oscar", "mike"},
		},
		{"a peer added first", []string{"set n", "move n before alpha"}, "", []string{"n", "zulu", "alpha", "mike", "oscar"}},
		{"a peer added between two others", []string{"set n", "move n after alpha"}, "", []string{"zulu", "alpha", "n", "mike", "oscar"}},
		{"a peer added last", []string{"set n"}, "", []string{"zulu", "alpha", "mike", "oscar", "n"}},
		{"an unrelated peer deleted", []string{"delete oscar"}, "", []string{"zulu", "alpha", "mike"}},
		{"only the reference moved", []string{"move alpha after zulu"}, "", []string{"mike", "zulu", "alpha", "oscar"}},
		// With oscar between the two, zulu does not stand as asked, so its places are compared.
		{"only the reference moved, not next to it", []string{"move alpha after oscar"}, "", []string{"mike", "oscar", "zulu", "alpha"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			staleSavedOrNot(t, func(t *testing.T, saves int, staged bool) {
				ed := openInsertSession(t, insertAskConfig)
				insertRun(t, ed, "move zulu before alpha")
				draftMarkerSave(t, ed, saves)
				insertCommitElsewhere(t, ed, tc.others...)
				if tc.problem == "" {
					savedDraftCommit(t, ed, staged)
					assert.Equal(t, tc.forced, insertPeers(t, ed))
					return
				}
				asked := insertAsked + tc.problem + insertAnswer
				if saves > 0 {
					require.NoError(t, ed.SaveDraft())
					assert.Equal(t, unfittingNotice+asked, ed.SaveNotice())
				}
				assert.Equal(t, staleHeading+asked, questionRefused(t, ed, staged))
				questionForced(t, ed, staged)
				assert.Equal(t, tc.forced, insertPeers(t, ed))
			})
		})
	}

	t.Run("a discard keeps the committed order", func(t *testing.T) {
		ed := openInsertSession(t, insertAskConfig)
		insertRun(t, ed, "move zulu before alpha", "set oscar")
		insertCommitElsewhere(t, ed, "move zulu after oscar")
		questionRefused(t, ed, false)
		require.NoError(t, ed.DiscardSessionPath([]string{"bgp", "peer", "zulu"}))
		savedDraftCommit(t, ed, false)
		assert.Equal(t, []string{"alpha", "mike", "oscar", "zulu"}, insertPeers(t, ed))
	})

	t.Run("committed after the editor opened and before the move", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed := openInsertSession(t, insertAskConfig)
			insertCommitElsewhere(t, ed, "move zulu after oscar")
			insertRun(t, ed, "move zulu before alpha")
			assert.Equal(t, staleHeading+insertAsked+"zulu stood after mike and now stands after oscar"+insertAnswer,
				questionRefused(t, ed, staged))
		})
	})

	t.Run("the reference is the neighbor", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed := openInsertSession(t, insertAskConfig)
			insertRun(t, ed, "move zulu before mike")
			insertCommitElsewhere(t, ed, "move mike after oscar")
			assert.Equal(t, staleHeading+"commit refused: insert bgp peer zulu before mike: "+
				"zulu stood after mike and now stands after alpha"+insertAnswer, questionRefused(t, ed, staged))
			questionForced(t, ed, staged)
			assert.Equal(t, []string{"alpha", "oscar", "zulu", "mike"}, insertPeers(t, ed))
		})
	})

	t.Run("the older text is not stored", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed := openInsertSession(t, insertAskConfig)
			insertRun(t, ed, "move zulu before alpha")
			require.NoError(t, ed.SaveDraft())
			foreign := strings.Replace(insertAskConfig, "local 65000", "local 65010", 1)
			require.NotEqual(t, insertAskConfig, foreign)
			require.NoError(t, ed.store.WriteFile(ed.originalPath, []byte(foreign), 0o600))
			assert.Empty(t, ed.SaveNotice(), "only the commit asks")
			assert.Equal(t, staleHeading+insertAsked+"Ze cannot tell whether zulu was moved since you typed this, "+
				"because the configuration you typed it against is not stored any more"+insertAnswer, questionRefused(t, ed, staged))
			questionForced(t, ed, staged)
			assert.Equal(t, []string{"zulu", "alpha", "mike", "oscar"}, insertPeers(t, ed))
		})
	})

	const askedX = "commit refused: insert bgp peer x before alpha: "
	answerX := strings.ReplaceAll(insertAnswer, "zulu", "x")
	t.Run("another commit made the same peer", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed := openInsertSession(t, insertAskConfig)
			insertRun(t, ed, "set x", "move x before alpha")
			require.NoError(t, ed.SaveDraft())
			plain, err := NewEditorWithStorage(ed.store, ed.originalPath)
			require.NoError(t, err)
			t.Cleanup(func() { plain.Close() }) //nolint:errcheck,gosec // Best effort cleanup
			require.NoError(t, plain.SetValue([]string{"bgp", "peer", "x", "session", "asn"}, "remote", "65009"))
			_, err = plain.Save()
			require.NoError(t, err)

			assert.Empty(t, ed.SaveNotice(), "only the commit asks")
			assert.Equal(t, staleHeading+askedX+"another commit created x after you made it"+answerX, questionRefused(t, ed, staged))
			questionForced(t, ed, staged)
			assert.Equal(t, []string{"x", "alpha", "mike", "zulu", "oscar"}, insertPeers(t, ed))
		})
	})

	t.Run("a pending peer that was committed since", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed, other := insertOpenBeside(t, insertAskConfig)
			insertRun(t, ed, "move x before alpha")
			require.NoError(t, ed.SaveDraft())
			savedDraftCommit(t, other, false)

			assert.Empty(t, ed.SaveNotice(), "only the commit asks")
			assert.Equal(t, staleHeading+askedX+"x was a pending change when you moved it. It is committed now and stands after oscar. "+
				"Ze cannot tell whether that is the place you saw"+answerX, questionRefused(t, ed, staged))
			questionForced(t, ed, staged)
			assert.Equal(t, []string{"x", "alpha", "mike", "zulu", "oscar"}, insertPeers(t, ed))
		})
	})
}

// TestInsertEntryReferenceDeletedByBoth moves a peer beside another one and deletes
// that one, and another commit deletes it too.
//
// VALIDATES: spec-config-list-entry-insert AC-8: the commit cannot tell where the
// moved peer goes, so it asks, and force does not pass it. It asks nothing when the
// list it writes has the order that the screen showed.
// PREVENTS: a commit that puts the moved peer at the end of the list, where nobody
// put it, without a word.
func TestInsertEntryReferenceDeletedByBoth(t *testing.T) {
	const gone = " cannot be applied: alpha is not in the configuration, and you deleted it after the insert, so its place is not known\n"
	for _, tc := range []struct {
		name, discard string
		typed         []string
		asked         string
	}{
		{
			"a committed peer", "zulu", []string{"move zulu before alpha", "delete alpha"},
			"commit refused: insert bgp peer zulu before alpha" + gone +
				"    fix: discard bgp peer zulu drops the insert and your other changes to zulu; then insert it beside another entry\n",
		},
		{
			"a peer made here", "x", []string{"set x", "move x before alpha", "delete alpha"},
			"commit refused: insert bgp peer x before alpha" + gone +
				"    fix: discard bgp peer x drops the insert and x, which you made; then make it again and insert it beside another entry\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			staleSavedOrNot(t, func(t *testing.T, saves int, staged bool) {
				ed := openInsertSession(t, insertAskConfig)
				insertRun(t, ed, tc.typed...)
				insertRun(t, ed, "set oscar")
				draftMarkerSave(t, ed, saves)
				insertCommitElsewhere(t, ed, "delete alpha")

				if saves > 0 {
					require.NoError(t, ed.SaveDraft())
					assert.Equal(t, unfittingNotice+tc.asked, ed.SaveNotice())
				}
				assert.Equal(t, staleHeading+tc.asked, questionRefused(t, ed, staged))
				assert.Equal(t, staleHeading+tc.asked, unfittingForced(t, ed, staged))

				require.NoError(t, ed.DiscardSessionPath([]string{"bgp", "peer", tc.discard}))
				savedDraftCommit(t, ed, staged)
				assert.Equal(t, []string{"mike", "zulu", "oscar"}, insertPeers(t, ed))
				insertRequireOnlyOscar(t, ed)
			})
		})
	}

	for _, tc := range []struct {
		name          string
		typed, others []string
		want          []string
	}{
		{"the last peer", []string{"move zulu after oscar", "delete oscar"}, []string{"delete oscar"}, []string{"alpha", "mike", "zulu"}},
		{
			"a reference that was moved first", []string{"move alpha after oscar", "move zulu before alpha", "delete alpha"},
			[]string{"delete alpha"},
			[]string{"mike", "oscar", "zulu"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			staleSavedOrNot(t, func(t *testing.T, saves int, staged bool) {
				ed := openInsertSession(t, insertAskConfig)
				insertRun(t, ed, tc.typed...)
				insertRun(t, ed, "set mike")
				draftMarkerSave(t, ed, saves)
				require.Equal(t, tc.want, insertOrder(ed.tree, ed.schema, "bgp", "peer"), "the screen")
				insertCommitElsewhere(t, ed, tc.others...)
				assert.Empty(t, ed.SaveNotice())
				savedDraftCommit(t, ed, staged)
				assert.Equal(t, tc.want, insertPeers(t, ed))
			})
		})
	}
}

// TestInsertEntryRemadeMovedByAnother takes the committed peer away, makes another
// one of that name and moves it, and another commit moves the committed one.
//
// VALIDATES: spec-config-list-entry-insert Transformation Path step 4: a peer that
// was deleted and set again asks when another commit changed the place of the
// committed one. A renamed one keeps that place under its new name, so nothing is
// lost and nothing is asked.
// PREVENTS: a commit that undoes the move of somebody else without a word.
func TestInsertEntryRemadeMovedByAnother(t *testing.T) {
	t.Run("deleted and set again", func(t *testing.T) {
		staleSavedOrNot(t, func(t *testing.T, saves int, staged bool) {
			ed := openInsertSession(t, insertAskConfig)
			insertRun(t, ed, "delete zulu", "set zulu", "move zulu before alpha")
			draftMarkerSave(t, ed, saves)
			insertCommitElsewhere(t, ed, "move zulu after oscar")
			assert.Equal(t, staleHeading+insertAsked+"zulu stood after mike and now stands after oscar"+insertAnswer,
				questionRefused(t, ed, staged))
			questionForced(t, ed, staged)
			assert.Equal(t, []string{"zulu", "alpha", "mike", "oscar"}, insertPeers(t, ed))
		})
	})
	t.Run("renamed and set again", func(t *testing.T) {
		staleSavedOrNot(t, func(t *testing.T, saves int, staged bool) {
			ed := openInsertSession(t, insertAskConfig)
			insertRun(t, ed, "rename zulu yankee", "set zulu", "move zulu before alpha")
			draftMarkerSave(t, ed, saves)
			insertCommitElsewhere(t, ed, "move zulu after oscar")
			savedDraftCommit(t, ed, staged)
			assert.Equal(t, []string{"zulu", "alpha", "mike", "oscar", "yankee"}, insertPeers(t, ed))
		})
	})
}

// TestInsertEntryOfColleaguesNewName moves a peer that a colleague copied or renamed
// to its name and did not commit.
//
// VALIDATES: spec-config-list-entry-insert AC-26 for a copy and a rename: the commit
// that moved the peer waits for the colleague and says so once. That of the
// colleague asks nothing, because their peer has to be there first.
// PREVENTS: two users who refuse each other's commit, and a forced commit of the
// colleague that drops the move.
func TestInsertEntryOfColleaguesNewName(t *testing.T) {
	for _, tc := range []struct {
		name, theirs, after string
		committed, forced   []string
	}{
		{"a copy", "copy mike m2", "mike", []string{"alpha", "mike", "m2", "zulu", "oscar"}, []string{"m2", "alpha", "mike", "zulu", "oscar"}},
		{"a rename", "rename mike m2", "alpha", []string{"alpha", "m2", "zulu", "oscar"}, []string{"m2", "alpha", "zulu", "oscar"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			staleSavedOrNot(t, func(t *testing.T, saves int, staged bool) {
				ed := openInsertSession(t, insertAskConfig)
				other := creationReviewOther(t, ed)
				insertRun(t, other, tc.theirs)
				require.NoError(t, other.SaveDraft())
				require.True(t, ed.LoadDraft())
				insertRun(t, ed, "move m2 before alpha")
				draftMarkerSave(t, ed, saves)

				waits := staleHeading + "commit refused: insert bgp peer m2 before alpha cannot be applied: " +
					"m2 is not in the configuration. m2 is a pending change of alice\n" +
					"    fix: commit again when m2 is committed, or discard bgp peer m2 drops the insert and your other changes to m2\n"
				assert.Equal(t, waits, questionRefused(t, ed, staged))
				assert.Equal(t, waits, unfittingForced(t, ed, staged))

				savedDraftCommit(t, other, staged)
				assert.Equal(t, tc.committed, insertPeers(t, ed))
				assert.Contains(t, questionRefused(t, ed, staged), "m2 was a pending change when you moved it. "+
					"It is committed now and stands after "+tc.after)
				questionForced(t, ed, staged)
				assert.Equal(t, tc.forced, insertPeers(t, ed))
			})
		})
	}
}

// TestInsertEntryKeepsColleagueChange moves a peer that a colleague changed in a way
// the move does not touch.
//
// VALIDATES: spec-config-list-entry-insert AC-9: nothing is asked about a toggle of
// the peer, a copy of it, and moves that end at the same place. A forced commit
// takes nothing from the colleague, whose own commit then asks nothing either.
// PREVENTS: a question over nothing, whose force drops the work of a colleague.
func TestInsertEntryKeepsColleagueChange(t *testing.T) {
	want := []string{"zulu", "alpha", "mike", "oscar"}
	for _, tc := range []struct {
		name          string
		typed, theirs []string
		both          []string
	}{
		{"deactivated", []string{"move zulu before alpha"}, []string{"deactivate zulu"}, want},
		{"copied", []string{"move zulu before alpha"}, []string{"copy zulu z2"}, []string{"zulu", "z2", "alpha", "mike", "oscar"}},
		{"moved twice here", []string{"move zulu after oscar", "move zulu before alpha"}, []string{"move zulu before alpha"}, want},
		{"moved twice there", []string{"move zulu before alpha"}, []string{"move zulu after oscar", "move zulu before alpha"}, want},
	} {
		for how, commit := range map[string]func(*testing.T, *Editor, bool){
			"plain":  savedDraftCommit,
			"forced": func(t *testing.T, ed *Editor, staged bool) { t.Helper(); questionForced(t, ed, staged) },
		} {
			t.Run(tc.name+", "+how, func(t *testing.T) {
				questionBothWays(t, func(t *testing.T, staged bool) {
					ed := openInsertSession(t, insertAskConfig)
					other := creationReviewOther(t, ed)
					insertRun(t, other, tc.theirs...)
					require.NoError(t, other.SaveDraft())
					insertRun(t, ed, tc.typed...)
					colleague := ChangePath(ed.originalPath, questionColleague)
					before := noteStored(t, ed.store, colleague)

					commit(t, ed, staged)
					assert.Equal(t, want, insertPeers(t, ed))
					assert.Equal(t, before, noteStored(t, ed.store, colleague), "the changes of the colleague")
					savedDraftCommit(t, other, staged)
					assert.Equal(t, tc.both, insertPeers(t, ed))
				})
			})
		}
	}
}

// TestInsertEntryMeetsRenameOrCopy compares a move with a rename or a copy, in both
// orders.
//
// VALIDATES: spec-config-list-entry-insert AC-9: only a copy of the moved entry
// itself, and a rename or a copy inside it, do not meet the move.
// PREVENTS: a copy that has another order inside than the one its owner saw.
func TestInsertEntryMeetsRenameOrCopy(t *testing.T) {
	ed := openInsertSession(t, insertTermsConfig)
	const table, term = "firewall table wan", "firewall table wan chain input term c"
	for _, tc := range []struct {
		name, moved string
		kind        config.PendingChangeKind
		from, to    string
		meets       bool
	}{
		{"a copy of the entry", term, config.PendingChangeCopy, term, "firewall table wan chain input term d", false},
		{"a copy onto the entry", term, config.PendingChangeCopy, "firewall table wan chain input term a", term, true},
		{"a copy of what holds it", term, config.PendingChangeCopy, table, "firewall table lan", true},
		{"a rename of the entry", term, config.PendingChangeRename, term, "firewall table wan chain input term d", true},
		{"a rename of what holds it", term, config.PendingChangeRename, table, "firewall table lan", true},
		{"a rename inside the entry", table, config.PendingChangeRename, term, "firewall table wan chain input term d", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			insert := config.PendingChange{Kind: config.PendingChangeInsert, Path: tc.moved, Value: "before a"}
			move := config.PendingChange{Kind: tc.kind, Path: tc.to, OldPath: tc.from, NewPath: tc.to}
			for _, pair := range [][2]config.PendingChange{{insert, move}, {move, insert}} {
				meets, err := pendingChangesConflict(ed.schema, pair[0], pair[1])
				require.NoError(t, err)
				assert.Equal(t, tc.meets, meets)
			}
		})
	}

	t.Run("a toggle of the entry", func(t *testing.T) {
		insert := config.PendingChange{Kind: config.PendingChangeInsert, Path: term, Value: "before a"}
		for _, kind := range []config.PendingChangeKind{config.PendingChangeActivate, config.PendingChangeDeactivate} {
			toggle := config.PendingChange{Kind: kind, Path: term}
			for _, pair := range [][2]config.PendingChange{{insert, toggle}, {toggle, insert}} {
				meets, err := pendingChangesConflict(ed.schema, pair[0], pair[1])
				require.NoError(t, err)
				assert.False(t, meets)
			}
		}
	})
}

// TestInsertEntryStandsAsAsked commits a move whose peer another commit put at the
// same place.
//
// VALIDATES: spec-config-list-entry-insert AC-21 and Transformation Path step 7: the
// same move asks nothing, on either side of the reference. It asks when the session
// moved the reference first, or made another one of that name, because the peer then
// goes along to another place.
// PREVENTS: a question that every answer leaves the same, and one that is not asked.
func TestInsertEntryStandsAsAsked(t *testing.T) {
	t.Run("behind the reference", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed := openInsertSession(t, insertAskConfig)
			insertRun(t, ed, "move zulu after oscar", "set mike")
			insertCommitElsewhere(t, ed, "move zulu after oscar")
			savedDraftCommit(t, ed, staged)
			assert.Equal(t, []string{"alpha", "mike", "oscar", "zulu"}, insertPeers(t, ed))
		})
	})
	t.Run("the reference moved here", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed := openInsertSession(t, insertAskConfig)
			insertRun(t, ed, "move alpha after oscar", "move zulu before alpha")
			insertCommitElsewhere(t, ed, "move zulu before alpha")
			assert.Contains(t, questionRefused(t, ed, staged), insertAsked+"zulu stood after mike and now stands first"+insertAnswer)
			questionForced(t, ed, staged)
			assert.Equal(t, []string{"mike", "oscar", "zulu", "alpha"}, insertPeers(t, ed))
		})
	})
	for _, tc := range []struct {
		name   string
		typed  []string
		forced []string
	}{
		{"the reference deleted and made again here", []string{"delete alpha", "set alpha"}, []string{"mike", "oscar", "zulu", "alpha"}},
		{"the reference renamed, and another made under its name here", []string{"rename alpha bravo", "set alpha"}, []string{"bravo", "mike", "oscar", "zulu", "alpha"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			staleSavedOrNot(t, func(t *testing.T, saves int, staged bool) {
				ed := openInsertSession(t, insertAskConfig)
				insertRun(t, ed, tc.typed...)
				insertRun(t, ed, "move zulu before alpha")
				require.Equal(t, tc.forced, insertOrder(ed.tree, ed.schema, "bgp", "peer"), "the screen")
				draftMarkerSave(t, ed, saves)
				insertCommitElsewhere(t, ed, "move zulu before alpha")
				assert.Equal(t, staleHeading+insertAsked+"zulu stood after mike and now stands first"+insertAnswer,
					questionRefused(t, ed, staged))
				questionForced(t, ed, staged)
				assert.Equal(t, tc.forced, insertPeers(t, ed))
			})
		})
	}
}

// TestInsertEntryDiscardNamesCopies copies the moved peer, sets something in the
// copy, and has to discard the move.
//
// VALIDATES: spec-config-list-entry-insert AC-8 and AC-21: the fix names every copy
// that its discard drops, and the discard drops those.
// PREVENTS: a command that takes more than its text says.
func TestInsertEntryDiscardNamesCopies(t *testing.T) {
	const other = "your other changes to zulu"
	one, two := other+", and also z2, which you made from it", other+", and also z2 and z3, which you made from it"
	const unfit = "commit refused: insert bgp peer zulu before alpha cannot be applied: alpha is not in the configuration\n" +
		"    fix: discard bgp peer zulu drops the insert and "
	for _, tc := range []struct {
		name   string
		typed  []string
		others string
		asked  string
		left   []string
	}{
		{
			"another place", []string{"copy zulu z2", "set z2"}, "move zulu after oscar",
			insertAsked + "zulu stood after mike and now stands after oscar" + strings.Replace(insertAnswer, other, one, 1),
			[]string{"alpha", "mike", "oscar", "zulu"},
		},
		{
			"another place, a copy of the copy", []string{"copy zulu z2", "copy z2 z3"}, "move zulu after oscar",
			insertAsked + "zulu stood after mike and now stands after oscar" + strings.Replace(insertAnswer, other, two, 1),
			[]string{"alpha", "mike", "oscar", "zulu"},
		},
		{
			"the reference deleted", []string{"copy zulu z2", "set z2"}, "delete alpha",
			unfit + one + "; then insert it beside another entry\n",
			[]string{"mike", "zulu", "oscar"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			staleSavedOrNot(t, func(t *testing.T, saves int, staged bool) {
				ed := openInsertSession(t, insertAskConfig)
				insertRun(t, ed, "move zulu before alpha")
				insertRun(t, ed, tc.typed...)
				insertRun(t, ed, "set oscar")
				draftMarkerSave(t, ed, saves)
				insertCommitElsewhere(t, ed, tc.others)
				assert.Equal(t, staleHeading+tc.asked, questionRefused(t, ed, staged))

				require.NoError(t, ed.DiscardSessionPath([]string{"bgp", "peer", "zulu"}))
				savedDraftCommit(t, ed, staged)
				assert.Equal(t, tc.left, insertPeers(t, ed))
			})
		})
	}
}

// TestInsertEntryNoSelfConflict changes the moved peer, its neighbor or its
// reference in the same session, while another commit adds a peer at the end.
//
// VALIDATES: spec-config-list-entry-insert AC-21: the changes of the session itself
// ask nothing, because only committed configurations are compared. Two moves of one
// peer are one question, over the place that the first was typed against.
// PREVENTS: a commit refused over what the operator typed a moment before.
func TestInsertEntryNoSelfConflict(t *testing.T) {
	for _, tc := range []struct {
		name  string
		typed []string
		want  []string
	}{
		{"the neighbor renamed", []string{"rename mike m2", "move zulu before alpha"}, []string{"zulu", "alpha", "m2", "oscar", "n"}},
		{"the neighbor moved", []string{"move mike after oscar", "move zulu before alpha"}, []string{"zulu", "alpha", "oscar", "mike", "n"}},
		{"the neighbor deleted", []string{"delete mike", "move zulu before alpha"}, []string{"zulu", "alpha", "oscar", "n"}},
		{"a peer made in front", []string{"set y", "move y before zulu", "move zulu before alpha"}, []string{"zulu", "alpha", "mike", "y", "oscar", "n"}},
		{"renamed before the move", []string{"rename zulu yankee", "move yankee before alpha"}, []string{"yankee", "alpha", "mike", "oscar", "n"}},
		{"renamed after the move", []string{"move zulu before alpha", "rename zulu yankee"}, []string{"yankee", "alpha", "mike", "oscar", "n"}},
		{"the reference renamed", []string{"move zulu before alpha", "rename alpha bravo"}, []string{"zulu", "bravo", "mike", "oscar", "n"}},
		{"deleted and set again before the move", []string{"delete zulu", "set zulu", "move zulu before alpha"}, []string{"zulu", "alpha", "mike", "oscar", "n"}},
		{"deleted after the move", []string{"move zulu before alpha", "delete zulu"}, []string{"alpha", "mike", "oscar", "n"}},
		{"moved twice", []string{"move zulu after oscar", "move zulu before alpha"}, []string{"zulu", "alpha", "mike", "oscar", "n"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			staleSavedOrNot(t, func(t *testing.T, saves int, staged bool) {
				ed := openInsertSession(t, insertAskConfig)
				insertRun(t, ed, tc.typed...)
				draftMarkerSave(t, ed, saves)
				insertCommitElsewhere(t, ed, "set n")
				assert.Empty(t, ed.SaveNotice())
				savedDraftCommit(t, ed, staged)
				assert.Equal(t, tc.want, insertPeers(t, ed))
			})
		})
	}

	t.Run("two moves with another commit between them", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed := openInsertSession(t, insertAskConfig)
			insertRun(t, ed, "move zulu before alpha")
			require.NoError(t, ed.SaveDraft())
			insertCommitElsewhere(t, ed, "move zulu after oscar")
			insertRun(t, ed, "move zulu before mike")
			assert.Equal(t, staleHeading+"commit refused: insert bgp peer zulu before mike: "+
				"zulu stood after mike and now stands after oscar"+insertAnswer, questionRefused(t, ed, staged))
			questionForced(t, ed, staged)
			assert.Equal(t, []string{"alpha", "zulu", "mike", "oscar"}, insertPeers(t, ed))
		})
	})
}

// TestInsertEntryDiscard drops a saved move.
//
// VALIDATES: spec-config-list-entry-insert AC-17: the peer is back at its committed
// place in the view, the draft and the commit, with no line of the move left and no
// question. A peer that the session made is gone. Other moves stay.
// PREVENTS: a discarded move that the next commit applies.
func TestInsertEntryDiscard(t *testing.T) {
	zulu := []string{"bgp", "peer", "zulu"}
	for _, tc := range []struct {
		name    string
		typed   []string
		discard []string // nil for everything.
		left    []string
		want    []string
	}{
		{
			"one path", []string{"move zulu before alpha", "move oscar before mike"}, zulu,
			[]string{"insert bgp peer oscar"},
			[]string{"alpha", "oscar", "mike", "zulu"},
		},
		{"everything", []string{"move zulu before alpha", "move oscar before mike"}, nil, []string{}, []string{"alpha", "mike", "zulu", "oscar"}},
		{
			"a peer made here", []string{"set yankee", "move yankee before alpha"}, []string{"bgp", "peer", "yankee"},
			[]string{},
			[]string{"alpha", "mike", "zulu", "oscar"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ed := openInsertSession(t, insertAskConfig)
			insertRun(t, ed, tc.typed...)
			require.NoError(t, ed.SaveDraft())
			require.NoError(t, ed.DiscardSessionPath(tc.discard))

			assert.Equal(t, tc.left, pendingKinds(ed, ed.session.ID))
			assert.Equal(t, tc.want, insertOrder(ed.tree, ed.schema, "bgp", "peer"), "the view")
			draft := noteStored(t, ed.store, DraftPath(ed.originalPath))
			assert.NotContains(t, draft, "insert-entry bgp peer zulu")
			assert.NotContains(t, draft, "yankee")
			assert.Empty(t, ed.SaveNotice())

			insertRun(t, ed, "set oscar")
			savedDraftCommit(t, ed, false)
			assert.Equal(t, tc.want, insertPeers(t, ed))
		})
	}

	t.Run("the move of a colleague stays", func(t *testing.T) {
		ed := openInsertSession(t, insertAskConfig)
		insertRun(t, ed, "move zulu before alpha")
		require.NoError(t, ed.SaveDraft())
		other := creationReviewOther(t, ed)
		insertRun(t, other, "move mike after oscar")
		require.NoError(t, other.SaveDraft())

		require.NoError(t, ed.DiscardSessionPath(zulu))
		draft := noteStored(t, ed.store, DraftPath(ed.originalPath))
		assert.Contains(t, draft, "insert-entry bgp peer mike after oscar")
		assert.NotContains(t, draft, "insert-entry bgp peer zulu")
		savedDraftCommit(t, other, false)
		assert.Equal(t, []string{"alpha", "zulu", "oscar", "mike"}, insertPeers(t, ed))
	})
}

// TestInsertEntryResume takes over the move of an earlier session.
//
// VALIDATES: spec-config-list-entry-insert AC-19: the new session shows the order,
// has the one change and commits it. When it deleted the peer itself, the sessions
// run in the order they started: a later deletion ends the move without a question,
// and an earlier one leaves a move that does not fit.
// PREVENTS: a resumed session that commits the old order.
func TestInsertEntryResume(t *testing.T) {
	resume := func(t *testing.T, after time.Duration, steps ...string) *Editor {
		t.Helper()
		lost := openInsertSession(t, insertAskConfig)
		insertRun(t, lost, "move zulu before alpha")
		require.NoError(t, lost.SaveDraft())
		ed, err := NewEditorWithStorage(lost.store, lost.originalPath)
		require.NoError(t, err)
		t.Cleanup(func() { ed.Close() }) //nolint:errcheck,gosec // Best effort cleanup
		ed.SetSession(NewEditSessionAt("thomas", "ssh", lost.session.StartTime.Add(after)))
		insertRun(t, ed, steps...)
		require.NoError(t, ed.ResumeSessionChanges(lost.SessionID()))
		return ed
	}
	t.Run("taken over", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			want := []string{"zulu", "alpha", "mike", "oscar"}
			ed := resume(t, time.Minute)
			assert.Equal(t, []string{"insert bgp peer zulu"}, pendingKinds(ed, ed.session.ID))
			assert.Equal(t, want, insertOrder(ed.tree, ed.schema, "bgp", "peer"), "the view")
			assert.Equal(t, want, insertOrder(draftMarkerSaved(t, ed), ed.schema, "bgp", "peer"), "the draft")
			savedDraftCommit(t, ed, staged)
			assert.Equal(t, want, insertPeers(t, ed))
		})
	})
	t.Run("deleted by the later session", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed := resume(t, time.Minute, "delete zulu")
			savedDraftCommit(t, ed, staged)
			assert.Equal(t, []string{"alpha", "mike", "oscar"}, insertPeers(t, ed))
		})
	})
	t.Run("deleted by the earlier session", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed := resume(t, -time.Minute, "delete zulu")
			asked := staleHeading + "commit refused: insert bgp peer zulu before alpha cannot be applied: " +
				"another change of yours removes zulu\n" +
				"    fix: discard bgp peer zulu drops the insert and your other changes to zulu\n"
			assert.Equal(t, asked, questionRefused(t, ed, staged))
			assert.Equal(t, asked, unfittingForced(t, ed, staged))
			require.NoError(t, ed.DiscardSessionPath([]string{"bgp", "peer", "zulu"}))
			assert.Empty(t, ed.PendingChanges(ed.session.ID))
		})
	})
}

// TestInsertEntryQuestionNames lists the peers of a question in a sentence.
//
// VALIDATES: three names are written out, and the rest is a number.
// PREVENTS: a question that prints a list of thousands of entries.
func TestInsertEntryQuestionNames(t *testing.T) {
	plain := func(key string) string { return key }
	was := &entryPlace{before: []string{"m"}, after: []string{"a", "b", "c", "d", "r"}}
	for _, tc := range []struct {
		crossed []string
		want    string
	}{
		{[]string{"a"}, "a stood after z and now stands before it"},
		{[]string{"a", "b"}, "a and b stood after z and now stand before it"},
		{[]string{"a", "b", "c"}, "a, b and c stood after z and now stand before it"},
		{[]string{"a", "b", "c", "d"}, "a, b, c and 1 more stood after z and now stand before it"},
	} {
		now := &entryPlace{before: append(slices.Clone(tc.crossed), "r", "m")}
		assert.Equal(t, "z still stands after m, but "+tc.want, changedPlace("z", "r", was, now, plain))
	}
	assert.Empty(t, changedPlace("z", "r", was, &entryPlace{before: []string{"r", "m"}, after: []string{"a"}}, plain),
		"the place of the reference alone does not count")
}
