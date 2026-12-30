// Design: docs/architecture/config/change-file-structural-ops.md -- the insert-entry line, its mark, and the order it gives a list
// Related: editor_insert_entry.go -- writeThroughInsertEntry, newEntryOrder, placeMoved

package cli

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config"
)

const insertTermsConfig = `firewall {
  table wan {
    family inet
    chain input {
      type filter
      hook input
      priority 0
      policy accept
      term a { then { accept; } }
      term b { then { accept; } }
      term c { then { accept; } }
    }
  }
}
`

// openInsertSession opens an editor of thomas, in a session, on content.
func openInsertSession(t *testing.T, content string) *Editor {
	t.Helper()
	configPath := writeTestConfig(t, content)
	ed, err := NewEditorWithStorage(newTestTreeStore(t, configPath), configPath)
	require.NoError(t, err)
	t.Cleanup(func() { ed.Close() }) //nolint:errcheck,gosec // Best effort cleanup
	require.True(t, ed.treeValid, "the test configuration parses")
	ed.SetSession(NewEditSession("thomas", "ssh"))
	return ed
}

// insertOrder answers the keys of the list at path in tree, in order.
func insertOrder(tree *config.Tree, schema *config.Schema, path ...string) []string {
	keys := []string{}
	last := len(path) - 1
	parent := walkPath(tree, schema, path[:last])
	if parent == nil {
		return keys
	}
	for _, entry := range parent.GetListOrdered(path[last]) {
		keys = append(keys, entry.Key)
	}
	return keys
}

func insertSetPeer(t *testing.T, ed *Editor, name string) {
	t.Helper()
	require.NoError(t, ed.SetValue([]string{"bgp", "peer", name, "timer"}, "receive-hold-time", "120"))
}

func insertMovePeer(t *testing.T, ed *Editor, name, position, reference string) {
	t.Helper()
	require.NoError(t, ed.InsertListEntry([]string{"bgp"}, "peer", name, position, reference))
}

// insertFourPeersConfig has an entry on each side of the two that a move names.
const insertFourPeersConfig = `bgp {
  router-id 1.2.3.4;
  session { asn { local 65000; } }
  peer zulu { connection { remote { ip 192.0.2.1; } } session { asn { remote 65001; } } }
  peer alpha { connection { remote { ip 192.0.2.2; } } session { asn { remote 65002; } } }
  peer lima { connection { remote { ip 192.0.2.4; } } session { asn { remote 65004; } } }
  peer mike { connection { remote { ip 192.0.2.3; } } session { asn { remote 65003; } } }
}
`

func insertDeletePeer(t *testing.T, ed *Editor, name string) {
	t.Helper()
	require.NoError(t, ed.DeleteByPath([]string{"bgp", "peer", name}))
}

// insertOpenBeside opens an editor of thomas on content, with peer x that alice
// saved and did not commit on its screen.
func insertOpenBeside(t *testing.T, content string) (ed, other *Editor) {
	t.Helper()
	ed = openInsertSession(t, content)
	other = creationReviewOther(t, ed)
	insertSetPeer(t, other, "x")
	require.NoError(t, other.SaveDraft())
	require.True(t, ed.LoadDraft())
	return ed, other
}

// insertReopened answers the list at path as an editor shows it that opens now.
func insertReopened(t *testing.T, ed *Editor, path ...string) []string {
	t.Helper()
	opened := creationReviewOther(t, ed)
	require.True(t, opened.LoadDraft())
	return insertOrder(opened.tree, opened.schema, path...)
}

// insertRequireSaved requires the order want of the list at path on the screen of
// ed, and saves twice. After each save the draft, the screen and an editor that
// opens then have to show it too, and the second save has to change nothing.
func insertRequireSaved(t *testing.T, ed *Editor, want []string, path ...string) {
	t.Helper()
	require.Equal(t, want, insertOrder(ed.tree, ed.schema, path...), "the candidate")
	var texts []string
	for _, save := range []string{"the first save", "the second save"} {
		require.NoError(t, ed.SaveDraft())
		text, err := ed.store.ReadFile(DraftPath(ed.originalPath))
		require.NoError(t, err)
		texts = append(texts, string(text))
		assert.Equal(t, want, insertOrder(draftMarkerSaved(t, ed), ed.schema, path...), "the draft after "+save)
		assert.Equal(t, want, insertOrder(ed.tree, ed.schema, path...), "the view after "+save)
		assert.Equal(t, want, insertReopened(t, ed, path...), "a view opened after "+save)
	}
	assert.Equal(t, texts[0], texts[1], "a second save changes nothing")
}

// insertRequireCommitted commits ed and requires the order want of the list at
// path in the committed file.
func insertRequireCommitted(t *testing.T, ed *Editor, want []string, path ...string) {
	t.Helper()
	savedDraftCommit(t, ed, false)
	assert.Equal(t, want, insertOrder(committedLoadTree(t, ed, ed.originalPath), ed.schema, path...), "the committed file")
}

// insertRequireWaits requires that the commit of ed, over insertFourPeersConfig,
// stops with the reason refused while peer x of other is not committed, and gives
// the order want once it is.
func insertRequireWaits(t *testing.T, ed, other *Editor, want []string, refused string) {
	t.Helper()
	assert.Contains(t, questionRefused(t, ed, false), refused, "the commit stops, because x is not committed")
	assert.Equal(t, []string{"zulu", "alpha", "lima", "mike"},
		insertOrder(committedLoadTree(t, ed, ed.originalPath), ed.schema, "bgp", "peer"), "nothing is published")
	insertRequireCommitted(t, other, []string{"zulu", "alpha", "lima", "mike", "x"}, "bgp", "peer")
	if !slices.ContainsFunc(insertRecorded(t, ed), func(op config.StructuralOp) bool { return op.OldKey == "x" }) {
		insertRequireCommitted(t, ed, want, "bgp", "peer")
		return
	}
	// AC-26: x was a pending peer when it was moved, and it is committed now.
	assert.Contains(t, questionRefused(t, ed, false), "x was a pending change when you moved it")
	assert.Equal(t, want, insertOrder(questionForced(t, ed, false), ed.schema, "bgp", "peer"), "the forced commit")
}

// insertRequireOnlyTimer requires that peer name holds the setting of
// insertSetPeer and nothing of an earlier entry of that name.
func insertRequireOnlyTimer(t *testing.T, ed *Editor, tree *config.Tree, name string) {
	t.Helper()
	timer := walkPath(tree, ed.schema, []string{"bgp", "peer", name, "timer"})
	require.NotNil(t, timer, name)
	value, set := timer.Get("receive-hold-time")
	assert.True(t, set, name)
	assert.Equal(t, "120", value, name)
	entry := walkPath(tree, ed.schema, []string{"bgp", "peer", name})
	assert.Nil(t, entry.GetContainer("connection"), name)
	assert.Nil(t, entry.GetContainer("session"), name)
}

// insertImplied answers the entries that have a creation record nobody asked for.
func insertImplied(t *testing.T, ed *Editor) []string {
	t.Helper()
	data, err := ed.store.ReadFile(ChangePath(ed.originalPath, ed.session.User))
	require.NoError(t, err)
	_, _, ops, err := config.ParseChangeFile(string(data), config.NewSetParser(ed.schema))
	require.NoError(t, err)
	var names []string
	for i := range ops {
		if ops[i].Implied {
			names = append(names, ops[i].ListName)
		}
	}
	return names
}

// insertRecorded answers the moves in the change file of ed.
func insertRecorded(t *testing.T, ed *Editor) []config.StructuralOp {
	t.Helper()
	data, err := ed.store.ReadFile(ChangePath(ed.originalPath, ed.session.User))
	require.NoError(t, err)
	_, _, ops, err := config.ParseChangeFile(string(data), config.NewSetParser(ed.schema))
	require.NoError(t, err)
	var moves []config.StructuralOp
	for i := range ops {
		if ops[i].Type == config.StructuralOpInsertEntry {
			moves = append(moves, ops[i])
		}
	}
	return moves
}

// TestInsertEntryReplayMatchesCandidate moves a peer beside entries the session
// made, renamed, copied or made again, and follows the order from the screen to
// the committed file.
//
// VALIDATES: spec-config-list-entry-insert AC-11 and Transformation Path step 5:
// the candidate, the draft of two saves and the committed file show one order,
// and the draft lists each move once.
// PREVENTS: R-4, the creation plan or positionCreatedEntries undoing a move, and
// R-14, an order source that stops at an operation it does not know.
func TestInsertEntryReplayMatchesCandidate(t *testing.T) {
	for _, tc := range []struct {
		name  string
		edit  func(t *testing.T, ed *Editor)
		moves int
		want  []string
	}{
		{"two moves in a row", func(t *testing.T, ed *Editor) {
			t.Helper()
			insertMovePeer(t, ed, "zulu", config.InsertAfter, "alpha")
			insertMovePeer(t, ed, "alpha", config.InsertAfter, "mike")
		}, 2, []string{"zulu", "mike", "alpha"}},
		{"set by a leaf, then by its name alone", func(t *testing.T, ed *Editor) {
			t.Helper()
			insertSetPeer(t, ed, "x")
			require.NoError(t, ed.CreateEntry([]string{"bgp", "peer", "y"}))
			insertMovePeer(t, ed, "alpha", config.InsertAfter, "x")
		}, 1, []string{"zulu", "mike", "x", "alpha", "y"}},
		{"set by a leaf, renamed, moved", func(t *testing.T, ed *Editor) {
			t.Helper()
			insertSetPeer(t, ed, "x")
			require.NoError(t, ed.RenameListEntry([]string{"bgp"}, "peer", "x", []string{"y"}))
			insertMovePeer(t, ed, "y", config.InsertBefore, "zulu")
		}, 1, []string{"y", "zulu", "alpha", "mike"}},
		{"deleted, set again, named by a move", func(t *testing.T, ed *Editor) {
			t.Helper()
			require.NoError(t, ed.DeleteByPath([]string{"bgp", "peer", "alpha"}))
			insertSetPeer(t, ed, "alpha")
			insertMovePeer(t, ed, "zulu", config.InsertAfter, "alpha")
		}, 1, []string{"mike", "alpha", "zulu"}},
		{"moved, then copied", func(t *testing.T, ed *Editor) {
			t.Helper()
			insertMovePeer(t, ed, "mike", config.InsertBefore, "zulu")
			require.NoError(t, ed.CopyListEntry([]string{"bgp"}, "peer", "mike", []string{"november"}))
		}, 1, []string{"mike", "november", "zulu", "alpha"}},
		{"moved, then renamed with its reference", func(t *testing.T, ed *Editor) {
			t.Helper()
			insertMovePeer(t, ed, "mike", config.InsertBefore, "zulu")
			require.NoError(t, ed.RenameListEntry([]string{"bgp"}, "peer", "mike", []string{"november"}))
			require.NoError(t, ed.RenameListEntry([]string{"bgp"}, "peer", "zulu", []string{"yankee"}))
		}, 1, []string{"november", "yankee", "alpha"}},
		{"a deactivated entry before one set later", func(t *testing.T, ed *Editor) {
			t.Helper()
			insertSetPeer(t, ed, "y")
			require.NoError(t, ed.DeactivatePath([]string{"bgp", "peer", "y"}))
			insertSetPeer(t, ed, "x")
			insertMovePeer(t, ed, "zulu", config.InsertAfter, "y")
		}, 1, []string{"alpha", "mike", "y", "zulu", "x"}},
		{"two entries set after the move", func(t *testing.T, ed *Editor) {
			t.Helper()
			insertMovePeer(t, ed, "mike", config.InsertBefore, "zulu")
			insertSetPeer(t, ed, "y")
			insertSetPeer(t, ed, "x")
		}, 1, []string{"mike", "zulu", "alpha", "y", "x"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ed := openInsertSession(t, insertPeersConfig)
			tc.edit(t, ed)
			insertRequireSaved(t, ed, tc.want, "bgp", "peer")
			saved, err := ed.store.ReadFile(DraftPath(ed.originalPath)) // The text of both saves.
			require.NoError(t, err)
			assert.Equal(t, tc.moves, strings.Count(string(saved), " insert-entry "), "each move stands in the draft once")
			insertRequireCommitted(t, ed, tc.want, "bgp", "peer")
		})
	}
}

// TestInsertEntrySurvivesDraftAndCommit moves a peer while a colleague works in
// the same list, and publishes through each commit path.
//
// VALIDATES: spec-config-list-entry-insert A-1: a save and a commit of either
// user keep the move, and a colleague's entry keeps its place behind it.
// PREVENTS: R-4, a rebuild by another session that prints the committed order.
func TestInsertEntrySurvivesDraftAndCommit(t *testing.T) {
	for name, staged := range map[string]bool{"commit direct": false, "commit staged": true} {
		t.Run(name, func(t *testing.T) {
			ed := openInsertSession(t, insertPeersConfig)
			insertMovePeer(t, ed, "mike", config.InsertBefore, "zulu")
			require.NoError(t, ed.SaveDraft())

			other := creationReviewOther(t, ed)
			insertSetPeer(t, other, "x")
			require.NoError(t, other.SaveDraft())
			both := []string{"mike", "zulu", "alpha", "x"}
			assert.Equal(t, both, insertOrder(draftMarkerSaved(t, ed), ed.schema, "bgp", "peer"), "a colleague's save keeps the move")

			savedDraftCommit(t, ed, staged)
			assert.Equal(t, both[:3], insertOrder(committedLoadTree(t, ed, ed.originalPath), ed.schema, "bgp", "peer"))
			savedDraftCommit(t, other, staged)
			assert.Equal(t, both, insertOrder(committedLoadTree(t, ed, ed.originalPath), ed.schema, "bgp", "peer"))
		})
	}
}

// TestInsertEntrySavedAgainAfterColleague moves a peer, has a colleague delete the
// reference of the move, and saves both again and again.
//
// VALIDATES: with two users too, a save with nothing new changes no byte of the draft,
// whoever saved last, and the draft shows the move. A later operation of the mover does
// not undo it either. The commit of the mover publishes the move.
// PREVENTS: a repeated save that puts the operations of its session behind those of
// the colleague, so that the draft shows a move undone which the commit publishes.
func TestInsertEntrySavedAgainAfterColleague(t *testing.T) {
	ed := openInsertSession(t, insertPeersConfig)
	insertMovePeer(t, ed, "mike", config.InsertBefore, "zulu")
	require.NoError(t, ed.SaveDraft())
	other := creationReviewOther(t, ed)
	require.True(t, other.LoadDraft())
	insertDeletePeer(t, other, "zulu")

	requireTurns := func(want []string, turns ...*Editor) {
		t.Helper()
		var text string
		for i, saving := range turns {
			require.NoError(t, saving.SaveDraft())
			assert.Equal(t, want, insertOrder(draftMarkerSaved(t, ed), ed.schema, "bgp", "peer"), "the draft after save %d", i+1)
			assert.Equal(t, want, insertOrder(saving.tree, ed.schema, "bgp", "peer"), "the view after save %d", i+1)
			if i == 0 {
				text = savedDraftText(t, ed)
			}
			assert.Equal(t, text, savedDraftText(t, ed), "save %d has nothing new", i+1)
		}
	}
	requireTurns([]string{"mike", "alpha"}, other, ed, other, ed)
	require.NoError(t, ed.CreateEntry([]string{"bgp", "peer", "y"}))
	requireTurns([]string{"mike", "alpha", "y"}, ed, other, ed)

	insertRequireCommitted(t, ed, []string{"mike", "zulu", "alpha", "y"}, "bgp", "peer")
}

// TestInsertEntryResumedAfterColleague moves a peer, has a colleague delete the
// reference of the move, and takes the session over in a later login, as the browser
// does each time it opens the editor.
//
// VALIDATES: a resume keeps the place that the operations had among those of the
// colleague, so the draft still shows the move, and so does the view of the login.
// PREVENTS: a login that only opens the editor, and changes what everybody sees.
func TestInsertEntryResumedAfterColleague(t *testing.T) {
	first := openInsertSession(t, insertPeersConfig)
	ed := resumeAt(t, first.store, first.originalPath, 1)
	insertMovePeer(t, ed, "mike", config.InsertBefore, "zulu")
	require.NoError(t, ed.SaveDraft())
	other := creationReviewOther(t, ed)
	require.True(t, other.LoadDraft())
	insertDeletePeer(t, other, "zulu")
	require.NoError(t, other.SaveDraft())

	want := []string{"mike", "alpha"}
	for hour := 2; hour < 4; hour++ {
		later := resumeAt(t, first.store, first.originalPath, hour)
		require.NoError(t, resumeOffered(later))
		assert.Equal(t, want, insertOrder(draftMarkerSaved(t, later), later.schema, "bgp", "peer"), "the draft")
		assert.Equal(t, want, insertOrder(later.tree, later.schema, "bgp", "peer"), "the view")
	}
}

// TestDraftLaterOperationOnColleaguesEntry deletes an entry that a colleague created,
// in a session that had saved an operation before the colleague did.
//
// VALIDATES: the later operation acts on what the colleague made, and a repeated save
// of either user keeps that.
// PREVENTS: operations that all run at the place of the first one of their session.
func TestDraftLaterOperationOnColleaguesEntry(t *testing.T) {
	ed := savedReplayEditor(t)
	savedReuseMove(t, ed, "rename", "sibling", "moved")
	draftMarkerSave(t, ed, 1)
	other := creationReviewOther(t, ed)
	require.NoError(t, other.CreateEntry(savedReuseDummy("fresh")))
	draftMarkerSave(t, other, 1)
	require.True(t, ed.LoadDraft())
	require.NoError(t, ed.DeleteByPath(savedReuseDummy("fresh")))
	draftMarkerSave(t, ed, 1)
	text := savedDraftText(t, ed)
	for _, saving := range []*Editor{other, ed, other} {
		draftMarkerSave(t, saving, 1)
		assert.ElementsMatch(t, []string{"moved", "target"}, draftMarkerNames(draftMarkerSaved(t, ed)))
		assert.Equal(t, text, savedDraftText(t, ed))
	}
}

// TestInsertEntryBesideColleagueEntry moves the entry a colleague saved and did
// not commit. No operation makes that entry, so the move waits for its leaves.
//
// VALIDATES: spec-config-list-entry-insert Transformation Path step 5: the draft
// shows the move, and the commit of the mover alone stops, because the
// configuration has no such entry.
// PREVENTS: a move lost from the draft without a word, and a commit that
// publishes the mover's other changes without it.
func TestInsertEntryBesideColleagueEntry(t *testing.T) {
	ed := openInsertSession(t, insertPeersConfig)
	other := creationReviewOther(t, ed)
	insertSetPeer(t, other, "x")
	require.NoError(t, other.SaveDraft())
	insertSetPeer(t, ed, "zulu")
	require.NoError(t, ed.SaveDraft())
	require.Equal(t, []string{"zulu", "alpha", "mike", "x"}, insertOrder(ed.tree, ed.schema, "bgp", "peer"))

	insertMovePeer(t, ed, "x", config.InsertBefore, "zulu")
	insertMovePeer(t, ed, "mike", config.InsertAfter, "x")
	want := []string{"x", "mike", "zulu", "alpha"}
	require.NoError(t, ed.SaveDraft())
	assert.Equal(t, want, insertOrder(ed.tree, ed.schema, "bgp", "peer"))
	assert.Equal(t, want, insertOrder(draftMarkerSaved(t, ed), ed.schema, "bgp", "peer"))

	result, err := ed.CommitSession()
	if err == nil {
		require.NotEmpty(t, result.Conflicts, "the commit stops")
	}
	assert.Equal(t, []string{"zulu", "alpha", "mike"},
		insertOrder(committedLoadTree(t, ed, ed.originalPath), ed.schema, "bgp", "peer"), "nothing is published")
	assert.Len(t, insertRecorded(t, ed), 2, "both moves stay pending")
}

// TestInsertEntryMark reads the mark of a recorded move.
//
// VALIDATES: spec-config-list-entry-insert Transformation Path step 4, the mark:
// the digest of the text on the screen for a committed entry, also under a new
// name or made again; the list for a colleague's entry; none for the session's.
// PREVENTS: a commit that later asks about an entry the operator never looked at,
// or does not ask about one another commit changed.
func TestInsertEntryMark(t *testing.T) {
	digestOf := func(ed *Editor) config.ChangeBase {
		return config.BaseOnText(config.DigestText([]byte(ed.originalContent)))
	}
	only := func(t *testing.T, ed *Editor) config.ChangeBase {
		t.Helper()
		moves := insertRecorded(t, ed)
		require.Len(t, moves, 1)
		return moves[0].Base
	}

	t.Run("committed", func(t *testing.T) {
		ed := openInsertSession(t, insertPeersConfig)
		insertMovePeer(t, ed, "mike", config.InsertBefore, "zulu")
		assert.Equal(t, digestOf(ed), only(t, ed))
	})

	t.Run("committed, renamed here", func(t *testing.T) {
		ed := openInsertSession(t, insertPeersConfig)
		require.NoError(t, ed.RenameListEntry([]string{"bgp"}, "peer", "mike", []string{"november"}))
		insertMovePeer(t, ed, "november", config.InsertBefore, "zulu")
		assert.Equal(t, digestOf(ed), only(t, ed))
	})

	t.Run("deleted and made again", func(t *testing.T) {
		ed := openInsertSession(t, insertPeersConfig)
		require.NoError(t, ed.DeleteByPath([]string{"bgp", "peer", "mike"}))
		insertSetPeer(t, ed, "mike")
		insertMovePeer(t, ed, "mike", config.InsertBefore, "zulu")
		assert.Equal(t, digestOf(ed), only(t, ed))
	})

	t.Run("a colleague's", func(t *testing.T) {
		ed := openInsertSession(t, insertPeersConfig)
		other := creationReviewOther(t, ed)
		insertSetPeer(t, other, "x")
		require.NoError(t, other.SaveDraft())
		insertSetPeer(t, ed, "zulu")
		require.NoError(t, ed.SaveDraft())
		insertMovePeer(t, ed, "x", config.InsertBefore, "zulu")
		list, pending := only(t, ed).PendingList()
		assert.True(t, pending)
		assert.Equal(t, "bgp/peer", list)
	})

	t.Run("made here", func(t *testing.T) {
		ed := openInsertSession(t, insertPeersConfig)
		insertSetPeer(t, ed, "x")
		insertMovePeer(t, ed, "x", config.InsertBefore, "zulu")
		assert.True(t, only(t, ed).IsZero())
	})

	t.Run("made here in a committed entry", func(t *testing.T) {
		ed := openInsertSession(t, insertTermsConfig)
		chain := []string{"firewall", "table", "wan", "chain", "input"}
		require.NoError(t, ed.CreateEntry(append(append([]string{}, chain...), "term", "d")))
		require.NoError(t, ed.InsertListEntry(chain, "term", "d", config.InsertBefore, "a"))
		assert.True(t, only(t, ed).IsZero(), "the committed table around the term does not count")
	})
}

// TestInsertEntryKeepsMeta sets a leaf of a peer, moves the peer and commits.
//
// VALIDATES: spec-config-list-entry-insert A-2: the owner of a value stays with
// it through a move, in the draft and in the committed file. The committed file
// names the author and the time of a setting, and no origin (buildCommitMeta).
// PREVENTS: a move that takes the metadata of its entry for that of a neighbor.
func TestInsertEntryKeepsMeta(t *testing.T) {
	ed := openInsertSession(t, insertPeersConfig)
	insertSetPeer(t, ed, "mike")
	insertMovePeer(t, ed, "mike", config.InsertBefore, "zulu")
	require.NoError(t, ed.SaveDraft())

	requireOwned := func(path, owner string) {
		t.Helper()
		data, err := ed.store.ReadFile(path)
		require.NoError(t, err)
		var owned []string
		for line := range strings.SplitSeq(string(data), "\n") {
			if strings.Contains(line, "receive-hold-time") {
				owned = append(owned, line)
			}
		}
		require.Len(t, owned, 1)
		assert.True(t, strings.HasPrefix(owned[0], owner), owned[0])
		assert.Contains(t, owned[0], "bgp peer mike timer receive-hold-time 120")
	}
	requireOwned(DraftPath(ed.originalPath), "#thomas @ssh ")
	savedDraftCommit(t, ed, false)
	requireOwned(ed.originalPath, "#thomas %")
}

// TestInsertEntryCopiedParent moves a term and then copies or renames the chain
// around it.
//
// VALIDATES: spec-config-list-entry-insert Transformation Path step 5: a copy has
// the terms in the order the screen showed when it was made, in the candidate, the
// draft and the committed file, and a later move in one chain leaves the other.
// PREVENTS: a copy published in the committed order, without a word.
func TestInsertEntryCopiedParent(t *testing.T) {
	table := []string{"firewall", "table", "wan"}
	moveTerm := func(t *testing.T, ed *Editor, chain, name, position, reference string) {
		t.Helper()
		require.NoError(t, ed.InsertListEntry(append(slices.Clone(table), "chain", chain), "term", name, position, reference))
	}
	copyChain := func(t *testing.T, ed *Editor, from, to string) {
		t.Helper()
		require.NoError(t, ed.CopyListEntry(slices.Clone(table), "chain", from, []string{to}))
	}
	renameChain := func(t *testing.T, ed *Editor, from, to string) {
		t.Helper()
		require.NoError(t, ed.RenameListEntry(slices.Clone(table), "chain", from, []string{to}))
	}
	for _, tc := range []struct {
		name string
		edit func(t *testing.T, ed *Editor)
		want map[string][]string
	}{
		{"copied", func(t *testing.T, ed *Editor) {
			t.Helper()
			moveTerm(t, ed, "input", "c", config.InsertBefore, "a")
			copyChain(t, ed, "input", "out")
		}, map[string][]string{"input": {"c", "a", "b"}, "out": {"c", "a", "b"}}},
		{"a copy copied", func(t *testing.T, ed *Editor) {
			t.Helper()
			moveTerm(t, ed, "input", "c", config.InsertBefore, "a")
			copyChain(t, ed, "input", "out")
			copyChain(t, ed, "out", "last")
		}, map[string][]string{"input": {"c", "a", "b"}, "out": {"c", "a", "b"}, "last": {"c", "a", "b"}}},
		{"a copy renamed", func(t *testing.T, ed *Editor) {
			t.Helper()
			moveTerm(t, ed, "input", "c", config.InsertBefore, "a")
			copyChain(t, ed, "input", "out")
			renameChain(t, ed, "out", "last")
		}, map[string][]string{"input": {"c", "a", "b"}, "last": {"c", "a", "b"}}},
		{"renamed", func(t *testing.T, ed *Editor) {
			t.Helper()
			moveTerm(t, ed, "input", "c", config.InsertBefore, "a")
			renameChain(t, ed, "input", "last")
		}, map[string][]string{"last": {"c", "a", "b"}}},
		{"copied, then each moved on its own", func(t *testing.T, ed *Editor) {
			t.Helper()
			moveTerm(t, ed, "input", "c", config.InsertBefore, "a")
			copyChain(t, ed, "input", "out")
			moveTerm(t, ed, "input", "b", config.InsertBefore, "c")
			moveTerm(t, ed, "out", "a", config.InsertAfter, "b")
		}, map[string][]string{"input": {"b", "c", "a"}, "out": {"c", "b", "a"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ed := openInsertSession(t, insertTermsConfig)
			tc.edit(t, ed)
			check := func(tree *config.Tree, where string) {
				t.Helper()
				for chain, want := range tc.want {
					assert.Equal(t, want, insertOrder(tree, ed.schema, append(slices.Clone(table), "chain", chain, "term")...), where+", chain "+chain)
				}
			}
			check(ed.tree, "the candidate")
			require.NoError(t, ed.SaveDraft())
			check(draftMarkerSaved(t, ed), "the draft")
			check(ed.tree, "the view after a save")
			savedDraftCommit(t, ed, false)
			check(committedLoadTree(t, ed, ed.originalPath), "the committed file")
		})
	}
}

// TestInsertEntryKeepsColleagueOrder has one user move a peer while a colleague,
// who moves none, sets two new peers against the order of their names.
//
// VALIDATES: spec-config-list-entry-insert Transformation Path step 5: the peers
// that settings alone made keep the order they were set in, on both screens, in
// the draft and in both commits, whoever saved first and after a further save.
// PREVENTS: a move of one user that sorts the new entries of another by name.
func TestInsertEntryKeepsColleagueOrder(t *testing.T) {
	setTwo := func(t *testing.T, ed *Editor) {
		t.Helper()
		insertSetPeer(t, ed, "z-allow")
		insertSetPeer(t, ed, "a-drop")
		require.NoError(t, ed.SaveDraft())
	}
	for name, movedFirst := range map[string]bool{"the move saved first": true, "the peers saved first": false} {
		t.Run(name, func(t *testing.T) {
			ed := openInsertSession(t, insertPeersConfig)
			var other *Editor
			if movedFirst {
				insertMovePeer(t, ed, "mike", config.InsertBefore, "zulu")
				require.NoError(t, ed.SaveDraft())
				other = creationReviewOther(t, ed)
				setTwo(t, other)
			} else {
				other = creationReviewOther(t, ed)
				setTwo(t, other)
				insertMovePeer(t, ed, "mike", config.InsertBefore, "zulu")
				require.NoError(t, ed.SaveDraft())
			}
			want := []string{"mike", "zulu", "alpha", "z-allow", "a-drop"}
			assert.Equal(t, want, insertOrder(draftMarkerSaved(t, ed), ed.schema, "bgp", "peer"), "the draft")

			insertSetPeer(t, ed, "zulu")
			require.NoError(t, ed.SaveDraft())
			assert.Equal(t, want, insertOrder(draftMarkerSaved(t, ed), ed.schema, "bgp", "peer"), "the draft after a further save")
			assert.Equal(t, want, insertOrder(ed.tree, ed.schema, "bgp", "peer"), "the screen of the mover")

			insertSetPeer(t, other, "alpha")
			require.NoError(t, other.SaveDraft())
			assert.Equal(t, want, insertOrder(other.tree, other.schema, "bgp", "peer"), "the screen of the colleague")

			savedDraftCommit(t, other, false)
			assert.Equal(t, []string{"zulu", "alpha", "mike", "z-allow", "a-drop"},
				insertOrder(committedLoadTree(t, ed, ed.originalPath), ed.schema, "bgp", "peer"), "the commit of the colleague")
			savedDraftCommit(t, ed, false)
			assert.Equal(t, want, insertOrder(committedLoadTree(t, ed, ed.originalPath), ed.schema, "bgp", "peer"), "the commit of the mover")
		})
	}
}

// TestInsertEntryLoadJudgesListOnce makes many entries in one load of a list that
// holds a move.
//
// VALIDATES: spec-config-list-entry-insert Transformation Path step 4, the cost:
// the operations run once for the whole load, not once for each new entry, and
// the entries keep the order they were made in.
// PREVENTS: a load whose cost grows with the square of its entries.
func TestInsertEntryLoadJudgesListOnce(t *testing.T) {
	ed := openInsertSession(t, insertPeersConfig)
	insertMovePeer(t, ed, "mike", config.InsertBefore, "zulu")

	guard, err := ed.store.AcquireLock(ed.originalPath)
	require.NoError(t, err)
	defer guard.Release() //nolint:errcheck // A failed test closes the store, which waits for this lock.
	stage := &loadStage{guard: guard, changePath: ChangePath(ed.originalPath, ed.session.User)}
	ed.loadStage = stage
	want := []string{"mike", "zulu", "alpha"}
	var first *listRecords
	for i := range 30 {
		name := "p" + strconv.Itoa(99-i) // Against the order of the names.
		insertSetPeer(t, ed, name)
		want = append(want, name)
		known := stage.lists["bgp peer"]
		require.NotNil(t, known)
		if first == nil {
			first = known
		}
		require.Same(t, first, known, "the list is judged again at %s", name)
	}
	ed.loadStage = nil
	require.NoError(t, stage.flush(ed.schema))
	require.NoError(t, guard.Release())

	require.Equal(t, want, insertOrder(ed.tree, ed.schema, "bgp", "peer"))
	require.NoError(t, ed.SaveDraft())
	assert.Equal(t, want, insertOrder(draftMarkerSaved(t, ed), ed.schema, "bgp", "peer"), "the draft")
	savedDraftCommit(t, ed, false)
	assert.Equal(t, want, insertOrder(committedLoadTree(t, ed, ed.originalPath), ed.schema, "bgp", "peer"), "the committed file")
}

// TestInsertEntryBatchFollowsChanges makes, removes and makes again entries in one
// batch of edits, in a list that holds a move.
//
// VALIDATES: spec-config-list-entry-insert Transformation Path step 4: what a
// batch knows of a list ends with a deletion, and an entry of a colleague gets its
// record once the batch sets something in it.
// PREVENTS: an entry that takes the place it had before its deletion, and one
// that is left out of the order for good.
func TestInsertEntryBatchFollowsChanges(t *testing.T) {
	set := func(name string) contract.Edit {
		return contract.Edit{Path: []string{"bgp", "peer", name, "timer"}, Leaf: "receive-hold-time", Value: "120"}
	}
	t.Run("deleted and made again", func(t *testing.T) {
		ed := openInsertSession(t, insertPeersConfig)
		insertMovePeer(t, ed, "mike", config.InsertBefore, "zulu")
		require.NoError(t, ed.ApplyEdits([]contract.Edit{
			set("r"), set("q"), {Path: []string{"bgp", "peer", "alpha"}, Delete: true}, set("p"), set("alpha"), set("o"),
		}))
		assert.Equal(t, []string{"r", "q", "p", "alpha"}, insertImplied(t, ed), "every entry before the last one made")
		want := []string{"mike", "zulu", "r", "q", "p", "alpha", "o"}
		require.Equal(t, want, insertOrder(ed.tree, ed.schema, "bgp", "peer"))
		require.NoError(t, ed.SaveDraft())
		assert.Equal(t, want, insertOrder(draftMarkerSaved(t, ed), ed.schema, "bgp", "peer"), "the draft")
		savedDraftCommit(t, ed, false)
		assert.Equal(t, want, insertOrder(committedLoadTree(t, ed, ed.originalPath), ed.schema, "bgp", "peer"), "the committed file")
	})

	t.Run("a colleague's", func(t *testing.T) {
		ed := openInsertSession(t, insertPeersConfig)
		other := creationReviewOther(t, ed)
		insertSetPeer(t, other, "x")
		require.NoError(t, other.SaveDraft())
		insertSetPeer(t, ed, "zulu")
		require.NoError(t, ed.SaveDraft())
		insertMovePeer(t, ed, "mike", config.InsertBefore, "zulu")
		require.NoError(t, ed.ApplyEdits([]contract.Edit{set("r"), set("q"), set("x"), set("p")}))
		assert.Equal(t, []string{"x", "r", "q"}, insertImplied(t, ed), "in the order of the screen")
	})
}

// TestInsertEntryOfSetCreatedEntry moves a peer that `set` made, beside a peer that
// a colleague saved, and sets one more after the move.
//
// VALIDATES: spec-config-list-entry-insert AC-7: the moved peer goes where asked,
// the other new ones keep their order behind the committed ones, and only the
// entries of the session get a creation record.
// PREVENTS: R-4, new peers sorted by name once one of them is moved, and a
// colleague's peer that the mover publishes empty.
func TestInsertEntryOfSetCreatedEntry(t *testing.T) {
	ed, _ := insertOpenBeside(t, insertPeersConfig)
	insertSetPeer(t, ed, "xray")
	insertSetPeer(t, ed, "yankee")
	insertMovePeer(t, ed, "yankee", config.InsertBefore, "zulu")
	insertSetPeer(t, ed, "whisky")
	assert.Equal(t, []string{"xray", "yankee"}, insertImplied(t, ed))

	insertRequireSaved(t, ed, []string{"yankee", "zulu", "alpha", "mike", "x", "xray", "whisky"}, "bgp", "peer")
	insertRequireCommitted(t, ed, []string{"yankee", "zulu", "alpha", "mike", "xray", "whisky"}, "bgp", "peer")
}

// TestInsertEntryOfRecreatedEntry moves a peer that the session made again after a
// deletion, and one that it made and renamed.
//
// VALIDATES: spec-config-list-entry-insert AC-22: every form shows the moved peer
// first, with what was set after the deletion, or before the rename, and nothing else.
// PREVENTS: a move that brings the deleted content back or loses the new one.
func TestInsertEntryOfRecreatedEntry(t *testing.T) {
	for _, tc := range []struct {
		name, moved string
		edit        func(t *testing.T, ed *Editor)
		want        []string
	}{
		{"deleted and set again", "alpha", func(t *testing.T, ed *Editor) {
			t.Helper()
			insertDeletePeer(t, ed, "alpha")
			insertSetPeer(t, ed, "alpha")
		}, []string{"alpha", "zulu", "mike"}},
		{"set and renamed", "y", func(t *testing.T, ed *Editor) {
			t.Helper()
			insertSetPeer(t, ed, "x")
			require.NoError(t, ed.RenameListEntry([]string{"bgp"}, "peer", "x", []string{"y"}))
		}, []string{"y", "zulu", "alpha", "mike"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ed := openInsertSession(t, insertPeersConfig)
			tc.edit(t, ed)
			insertMovePeer(t, ed, tc.moved, config.InsertBefore, "zulu")
			insertRequireOnlyTimer(t, ed, ed.tree, tc.moved)
			insertRequireSaved(t, ed, tc.want, "bgp", "peer")
			insertRequireOnlyTimer(t, ed, draftMarkerSaved(t, ed), tc.moved)
			insertRequireCommitted(t, ed, tc.want, "bgp", "peer")
			insertRequireOnlyTimer(t, ed, committedLoadTree(t, ed, ed.originalPath), tc.moved)
		})
	}
}

// TestInsertEntryFollowsRename renames both peers of a move, before and after it.
//
// VALIDATES: spec-config-list-entry-insert AC-10: the moved peer stands before its
// reference under their last names, also with a save after each step, and the
// three renames and the move are four changes.
// PREVENTS: R-3, two renames joined over the move that stands between them.
func TestInsertEntryFollowsRename(t *testing.T) {
	for name, saves := range map[string]bool{"saved after each step": true, "not saved": false} {
		t.Run(name, func(t *testing.T) {
			ed := openInsertSession(t, insertPeersConfig)
			step := func(err error) {
				t.Helper()
				require.NoError(t, err)
				if saves {
					require.NoError(t, ed.SaveDraft())
				}
			}
			bgp := []string{"bgp"}
			step(ed.RenameListEntry(bgp, "peer", "mike", []string{"yankee"}))
			step(ed.InsertListEntry(bgp, "peer", "yankee", config.InsertBefore, "zulu"))
			step(ed.RenameListEntry(bgp, "peer", "yankee", []string{"xray"}))
			step(ed.RenameListEntry(bgp, "peer", "zulu", []string{"bravo"}))
			assert.Len(t, ed.PendingChanges(ed.session.ID), 4)

			want := []string{"xray", "bravo", "alpha"}
			insertRequireSaved(t, ed, want, "bgp", "peer")
			insertRequireCommitted(t, ed, want, "bgp", "peer")
		})
	}
}

// TestInsertEntryOfCreatedEntry moves a term that the session created and renamed,
// copies it, and commits after a colleague put another term first.
//
// VALIDATES: spec-config-list-entry-insert AC-16: the committed list has the order
// of the session, with the colleague's term ahead of it.
// PREVENTS: R-4, the moved term and its copy placed from two different orders.
func TestInsertEntryOfCreatedEntry(t *testing.T) {
	chain := []string{"firewall", "table", "wan", "chain", "input"}
	terms := append(slices.Clone(chain), "term")
	ed := openInsertSession(t, insertTermsConfig)
	require.NoError(t, ed.CreateEntry(append(slices.Clone(terms), "z")))
	require.NoError(t, ed.RenameListEntry(slices.Clone(chain), "term", "z", []string{"y"}))
	require.NoError(t, ed.InsertListEntry(slices.Clone(chain), "term", "y", config.InsertBefore, "a"))
	require.NoError(t, ed.CopyListEntry(slices.Clone(chain), "term", "y", []string{"x"}))
	insertRequireSaved(t, ed, []string{"y", "x", "a", "b", "c"}, terms...)

	other := creationReviewOther(t, ed)
	require.NoError(t, other.CreateEntry(append(slices.Clone(terms), "t")))
	require.NoError(t, other.InsertListEntry(slices.Clone(chain), "term", "t", config.InsertBefore, "a"))
	insertRequireCommitted(t, other, []string{"t", "a", "b", "c"}, terms...)
	insertRequireCommitted(t, ed, []string{"t", "y", "x", "a", "b", "c"}, terms...)
}

// TestInsertEntryThenDeleteReference moves a peer and then deletes the peer it was
// moved beside, or the moved one.
//
// VALIDATES: spec-config-list-entry-insert AC-18: the moved peer keeps the place it
// had beside the deleted one, a deleted peer leaves nothing of its move, and the
// commit asks nothing.
// PREVENTS: R-10, a commit refused over a deletion of the session itself.
func TestInsertEntryThenDeleteReference(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(t *testing.T, ed *Editor)
		want []string
	}{
		{"the reference of a committed peer", func(t *testing.T, ed *Editor) {
			t.Helper()
			insertMovePeer(t, ed, "mike", config.InsertBefore, "alpha")
			insertDeletePeer(t, ed, "alpha")
		}, []string{"zulu", "mike", "lima"}},
		{"the reference of a peer made here", func(t *testing.T, ed *Editor) {
			t.Helper()
			insertSetPeer(t, ed, "yankee")
			insertMovePeer(t, ed, "yankee", config.InsertBefore, "alpha")
			insertDeletePeer(t, ed, "alpha")
		}, []string{"zulu", "yankee", "lima", "mike"}},
		{"the moved committed peer", func(t *testing.T, ed *Editor) {
			t.Helper()
			insertMovePeer(t, ed, "mike", config.InsertBefore, "alpha")
			insertDeletePeer(t, ed, "mike")
		}, []string{"zulu", "alpha", "lima"}},
		{"the moved peer made here", func(t *testing.T, ed *Editor) {
			t.Helper()
			insertSetPeer(t, ed, "yankee")
			insertMovePeer(t, ed, "yankee", config.InsertBefore, "alpha")
			insertDeletePeer(t, ed, "yankee")
		}, []string{"zulu", "alpha", "lima", "mike"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ed := openInsertSession(t, insertFourPeersConfig)
			tc.edit(t, ed)
			insertRequireSaved(t, ed, tc.want, "bgp", "peer")
			insertRequireCommitted(t, ed, tc.want, "bgp", "peer")
		})
	}
}

// TestInsertEntryWaitingThenDelete deletes a peer that a move names while that move
// waits, because peer x is only a colleague's saved change.
//
// VALIDATES: spec-config-list-entry-insert AC-18 and Transformation Path step 5 with
// a waiting move: the screen, the draft and the commit agree. A move of a deleted
// peer is over, a peer set again under its name is not moved, and a peer that was
// moved beside a deleted one stays there, whatever other moves wait.
// PREVENTS: a commit refused with "not found" over a peer the session deleted, and a
// save that puts the peers in another order than the screen. For the colleague's
// peer: a commit that drops the settings of the colleague without a question.
func TestInsertEntryWaitingThenDelete(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(t *testing.T, ed *Editor)
		// want has x in it, which only the commit of the colleague publishes.
		want []string
		// refused is the reason the commit gives while x is not committed, for a peer
		// still there whose place depends on x. Empty when none does.
		refused string
	}{
		{"the moved committed peer", func(t *testing.T, ed *Editor) {
			t.Helper()
			insertMovePeer(t, ed, "mike", config.InsertBefore, "x")
			insertDeletePeer(t, ed, "mike")
		}, []string{"zulu", "alpha", "lima", "x"}, ""},
		{"the moved peer made here", func(t *testing.T, ed *Editor) {
			t.Helper()
			insertSetPeer(t, ed, "yankee")
			insertMovePeer(t, ed, "yankee", config.InsertBefore, "x")
			insertDeletePeer(t, ed, "yankee")
		}, []string{"zulu", "alpha", "lima", "mike", "x"}, ""},
		{"the moved committed peer, then set again", func(t *testing.T, ed *Editor) {
			t.Helper()
			insertMovePeer(t, ed, "mike", config.InsertBefore, "x")
			insertDeletePeer(t, ed, "mike")
			insertSetPeer(t, ed, "mike")
		}, []string{"zulu", "alpha", "lima", "x", "mike"}, ""},
		{"the moved peer made here, then set again", func(t *testing.T, ed *Editor) {
			t.Helper()
			insertSetPeer(t, ed, "yankee")
			insertMovePeer(t, ed, "yankee", config.InsertBefore, "x")
			insertDeletePeer(t, ed, "yankee")
			insertSetPeer(t, ed, "yankee")
		}, []string{"zulu", "alpha", "lima", "mike", "x", "yankee"}, ""},
		{"the reference of a later move", func(t *testing.T, ed *Editor) {
			t.Helper()
			insertMovePeer(t, ed, "x", config.InsertBefore, "zulu")
			insertMovePeer(t, ed, "mike", config.InsertBefore, "alpha")
			insertDeletePeer(t, ed, "alpha")
		}, []string{"x", "zulu", "mike", "lima"}, "x is not in the configuration"},
		{"the reference, after a move of the entry behind it", func(t *testing.T, ed *Editor) {
			t.Helper()
			insertMovePeer(t, ed, "x", config.InsertBefore, "zulu")
			insertMovePeer(t, ed, "lima", config.InsertBefore, "zulu")
			insertMovePeer(t, ed, "mike", config.InsertBefore, "alpha")
			insertDeletePeer(t, ed, "alpha")
		}, []string{"x", "lima", "zulu", "mike"}, "x is not in the configuration"},
		{"a moved peer that is itself a reference", func(t *testing.T, ed *Editor) {
			t.Helper()
			insertMovePeer(t, ed, "mike", config.InsertBefore, "x")
			insertMovePeer(t, ed, "zulu", config.InsertBefore, "mike")
			insertDeletePeer(t, ed, "mike")
		}, []string{"alpha", "lima", "zulu", "x"}, "insert bgp peer zulu before mike cannot be applied: you placed mike before x and then deleted it, and x is not in the configuration"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ed, other := insertOpenBeside(t, insertFourPeersConfig)
			tc.edit(t, ed)
			insertRequireSaved(t, ed, tc.want, "bgp", "peer")
			if tc.refused == "" {
				own := slices.DeleteFunc(slices.Clone(tc.want), func(name string) bool { return name == "x" })
				insertRequireCommitted(t, ed, own, "bgp", "peer")
				return
			}
			insertRequireWaits(t, ed, other, tc.want, tc.refused)
		})
	}

	t.Run("the colleague's peer", func(t *testing.T) {
		ed, _ := insertOpenBeside(t, insertFourPeersConfig)
		insertMovePeer(t, ed, "x", config.InsertBefore, "zulu")
		insertMovePeer(t, ed, "mike", config.InsertBefore, "x")
		insertDeletePeer(t, ed, "x")
		want := []string{"mike", "zulu", "alpha", "lima"}
		require.Equal(t, want, insertOrder(ed.tree, ed.schema, "bgp", "peer"), "the candidate")
		// What the colleague saved in x stays in the draft, so x is back after a save.
		require.NoError(t, ed.SaveDraft())
		insertRequireSaved(t, ed, append(slices.Clone(want), "x"), "bgp", "peer")

		question := questionRefused(t, ed, false)
		assert.Contains(t, question, "alice")
		assert.Contains(t, question, "bgp peer x")
		assert.Equal(t, want, insertOrder(questionForced(t, ed, false), ed.schema, "bgp", "peer"), "the forced commit")
	})
}

// TestInsertEntryCopyWhileMoveWaits copies a peer in a list where a move waits,
// because peer x is only a colleague's saved change, and then changes the source or
// the copy.
//
// VALIDATES: spec-config-list-entry-insert Transformation Path step 5 with a waiting
// move: a copy stands behind its source as the screen showed it, in the draft, in a
// view opened later and in the commit.
// PREVENTS: a copy that stays at the committed place of its source while the source
// goes where it was moved.
func TestInsertEntryCopyWhileMoveWaits(t *testing.T) {
	bgp := []string{"bgp"}
	copyPeer := func(t *testing.T, ed *Editor, from, to string) {
		t.Helper()
		require.NoError(t, ed.CopyListEntry(bgp, "peer", from, []string{to}))
	}
	renamePeer := func(t *testing.T, ed *Editor, from, to string) {
		t.Helper()
		require.NoError(t, ed.RenameListEntry(bgp, "peer", from, []string{to}))
	}
	moveAndCopy := func(t *testing.T, ed *Editor) {
		t.Helper()
		insertMovePeer(t, ed, "alpha", config.InsertBefore, "x")
		copyPeer(t, ed, "alpha", "a2")
	}
	const waits = "x is not in the configuration"
	for _, tc := range []struct {
		name    string
		edit    func(t *testing.T, ed *Editor)
		want    []string
		refused string
	}{
		{"copied", moveAndCopy, []string{"zulu", "lima", "mike", "alpha", "a2", "x"}, waits},
		{"a copy copied", func(t *testing.T, ed *Editor) {
			t.Helper()
			moveAndCopy(t, ed)
			copyPeer(t, ed, "a2", "a3")
		}, []string{"zulu", "lima", "mike", "alpha", "a2", "a3", "x"}, waits},
		{"the source renamed", func(t *testing.T, ed *Editor) {
			t.Helper()
			moveAndCopy(t, ed)
			renamePeer(t, ed, "alpha", "bravo")
		}, []string{"zulu", "lima", "mike", "bravo", "a2", "x"}, waits},
		{"the copy renamed", func(t *testing.T, ed *Editor) {
			t.Helper()
			moveAndCopy(t, ed)
			renamePeer(t, ed, "a2", "bravo")
		}, []string{"zulu", "lima", "mike", "alpha", "bravo", "x"}, waits},
		{"the source deleted", func(t *testing.T, ed *Editor) {
			t.Helper()
			moveAndCopy(t, ed)
			insertDeletePeer(t, ed, "alpha")
		}, []string{"zulu", "lima", "mike", "a2", "x"}, "a2 has no place: you copied it from alpha, you placed alpha before x and then deleted it, and x is not in the configuration"},
		{"the copy deleted", func(t *testing.T, ed *Editor) {
			t.Helper()
			moveAndCopy(t, ed)
			insertDeletePeer(t, ed, "a2")
		}, []string{"zulu", "lima", "mike", "alpha", "x"}, waits},
		{"a source that only a move names", func(t *testing.T, ed *Editor) {
			t.Helper()
			insertMovePeer(t, ed, "x", config.InsertBefore, "zulu")
			insertMovePeer(t, ed, "zulu", config.InsertAfter, "lima")
			copyPeer(t, ed, "lima", "l2")
		}, []string{"x", "alpha", "lima", "l2", "zulu", "mike"}, waits},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ed, other := insertOpenBeside(t, insertFourPeersConfig)
			tc.edit(t, ed)
			insertRequireSaved(t, ed, tc.want, "bgp", "peer")
			insertRequireWaits(t, ed, other, tc.want, tc.refused)
		})
	}

	t.Run("the colleague's peer", func(t *testing.T) {
		ed, _ := insertOpenBeside(t, insertFourPeersConfig)
		insertMovePeer(t, ed, "x", config.InsertBefore, "alpha")
		copyPeer(t, ed, "x", "y")
		insertRequireSaved(t, ed, []string{"zulu", "x", "y", "alpha", "lima", "mike"}, "bgp", "peer")
	})
}

// TestInsertEntryIsolatedViewWithoutColleague opens the browser's view again after a
// colleague saved the deletion of the last committed peer.
//
// VALIDATES: spec-config-list-entry-insert Transformation Path step 5 in an isolated
// view: it shows neither the deletion nor another place for the peer, and the commit
// writes the order of the view.
// PREVENTS: a view that puts a new peer before a committed one because of a deletion
// it does not show.
func TestInsertEntryIsolatedViewWithoutColleague(t *testing.T) {
	configPath := writeTestConfig(t, insertFourPeersConfig)
	store := newTestTreeStore(t, configPath)
	start := time.Now()
	open := func(at time.Time) *Editor {
		t.Helper()
		web, err := NewIsolatedEditorWithStorage(store, configPath)
		require.NoError(t, err)
		t.Cleanup(func() { web.Close() }) //nolint:errcheck,gosec // Best effort cleanup.
		web.SetSession(NewEditSessionAt("thomas", "web", at))
		require.NoError(t, web.ResumeSession())
		return web
	}
	web := open(start)
	insertMovePeer(t, web, "zulu", config.InsertAfter, "alpha")
	insertSetPeer(t, web, "q")
	require.NoError(t, web.SaveDraft())
	want := []string{"alpha", "zulu", "lima", "mike", "q"}
	require.Equal(t, want, insertOrder(web.tree, web.schema, "bgp", "peer"), "the view that typed the changes")

	other := creationReviewOther(t, web)
	insertDeletePeer(t, other, "mike")
	require.NoError(t, other.SaveDraft())

	again := open(start.Add(time.Minute))
	assert.Equal(t, want, insertOrder(again.tree, again.schema, "bgp", "peer"), "the view opened again")
	insertRequireCommitted(t, again, want, "bgp", "peer")
}

// TestInsertEntryStandInLeavesEveryKey deletes a moved entry in a list where another
// entry has a NUL byte in its key.
//
// VALIDATES: a key that a file can hold is never that of a stand-in: the entry stays
// in the draft, the view and the commit, with its setting.
// PREVENTS: a committed entry that goes with the stand-in of a deleted one.
func TestInsertEntryStandInLeavesEveryKey(t *testing.T) {
	const nul = "\x000"
	ed := openInsertSession(t, "interface {\n"+
		"\tdummy a { mtu 1300; }\n"+
		"\tdummy \""+nul+"\" { mtu 1400; }\n"+
		"\tdummy b { mtu 1500; }\n"+
		"\tdummy c { mtu 1600; }\n}\n")
	list := []string{"interface", "dummy"}
	require.Equal(t, []string{"a", nul, "b", "c"}, insertOrder(ed.tree, ed.schema, list...), "the file keeps the byte")
	other := creationReviewOther(t, ed)
	require.NoError(t, other.SetValue([]string{"interface", "dummy", "x"}, "mtu", "1700"))
	require.NoError(t, other.SaveDraft())
	require.True(t, ed.LoadDraft())

	require.NoError(t, ed.InsertListEntry([]string{"interface"}, "dummy", "b", config.InsertBefore, "x"))
	require.NoError(t, ed.DeleteByPath([]string{"interface", "dummy", "b"}))
	insertRequireSaved(t, ed, []string{"a", nul, "c", "x"}, list...)
	insertRequireCommitted(t, ed, []string{"a", nul, "c"}, list...)
	kept := walkPath(committedLoadTree(t, ed, ed.originalPath), ed.schema, []string{"interface", "dummy", nul})
	require.NotNil(t, kept)
	mtu, _ := kept.Get("mtu")
	assert.Equal(t, "1400", mtu)
}

// TestInsertEntryOfColleaguesEntry moves the peer a colleague saved, and another one
// beside it, and has the colleague save again.
//
// VALIDATES: spec-config-list-entry-insert AC-26: both moves wait for
// the settings of the colleague, in every save of either user, and the mark of the
// first says that the peer was a pending one.
// PREVENTS: a save of the colleague that puts the moved peer back at the end, and a
// commit that publishes the place without a question.
func TestInsertEntryOfColleaguesEntry(t *testing.T) {
	ed, other := insertOpenBeside(t, insertPeersConfig)
	insertMovePeer(t, ed, "x", config.InsertBefore, "alpha")
	insertMovePeer(t, ed, "zulu", config.InsertAfter, "x")
	want := []string{"x", "zulu", "alpha", "mike"}
	insertRequireSaved(t, ed, want, "bgp", "peer")
	moves := insertRecorded(t, ed)
	require.Len(t, moves, 2)
	list, pending := moves[0].Base.PendingList()
	assert.True(t, pending)
	assert.Equal(t, "bgp/peer", list)

	insertSetPeer(t, other, "alpha")
	require.NoError(t, other.SaveDraft())
	assert.Equal(t, want, insertOrder(draftMarkerSaved(t, ed), ed.schema, "bgp", "peer"), "the draft after the colleague saved again")
	insertRequireSaved(t, other, want, "bgp", "peer")

	const fix = "    fix: commit again when x is committed, or discard bgp peer "
	waits := staleHeading +
		"commit refused: insert bgp peer x before alpha cannot be applied: x is not in the configuration. x is a pending change of alice\n" +
		fix + "x drops the insert and your other changes to x\n" +
		"commit refused: insert bgp peer zulu after x cannot be applied: x is not in the configuration. x is a pending change of alice\n" +
		fix + "zulu drops the insert and your other changes to zulu; then insert it beside another entry\n"
	assert.Equal(t, waits, questionRefused(t, ed, false))
	assert.Equal(t, waits, unfittingForced(t, ed, false))

	insertRequireCommitted(t, other, []string{"zulu", "alpha", "mike", "x"}, "bgp", "peer")
	assert.Equal(t, staleHeading+"commit refused: insert bgp peer x before alpha: x was a pending change when you moved it. "+
		"It is committed now and stands after mike. Ze cannot tell whether that is the place you saw\n"+
		"    fix: commit now force applies your insert, or discard bgp peer x keeps the committed order and drops your other changes to x\n",
		questionRefused(t, ed, false))
	assert.Equal(t, want, insertOrder(questionForced(t, ed, false), ed.schema, "bgp", "peer"), "the forced commit")
}

// TestInsertEntryDeletedListDropsWaitingMoves deletes a list in which a move waits.
//
// VALIDATES: spec-config-list-entry-insert AC-18 for a deletion around the entries:
// the move of the session is over, and the same move of a colleague still waits. The
// commit asks about the setting of the colleague in the list and, forced, publishes
// no peer.
// PREVENTS: a commit refused over a move in a list that the session deleted.
func TestInsertEntryDeletedListDropsWaitingMoves(t *testing.T) {
	t.Run("committed", func(t *testing.T) {
		ed, _ := insertOpenBeside(t, insertPeersConfig)
		insertMovePeer(t, ed, "mike", config.InsertBefore, "x")
		require.NoError(t, ed.DeleteList([]string{"bgp"}, "peer"))
		require.Len(t, insertRecorded(t, ed), 1, "the move stays recorded")

		assert.Contains(t, questionRefused(t, ed, false), "alice")
		assert.Empty(t, insertOrder(questionForced(t, ed, false), ed.schema, "bgp", "peer"))
	})

	ed, _ := insertOpenBeside(t, insertPeersConfig)
	insertMovePeer(t, ed, "mike", config.InsertBefore, "x")
	mine := insertRecorded(t, ed)
	require.Len(t, mine, 1)
	theirs := mine[0]
	theirs.User = "alice"
	deletion := mine[0]
	deletion.Type, deletion.OldKey, deletion.NewKey, deletion.Position = config.StructuralOpDeleteList, "", "", ""

	committed := committedLoadTree(t, ed, ed.originalPath)
	order, err := newEntryOrder(ed.schema, committed, []config.StructuralOp{mine[0], theirs})
	require.NoError(t, err)
	require.Len(t, order.waiting, 2, "both wait for x")

	order, err = newEntryOrder(ed.schema, committed, []config.StructuralOp{mine[0], theirs, deletion})
	require.NoError(t, err)
	require.Len(t, order.waiting, 1)
	assert.Equal(t, "alice", order.waiting[0].op.User)
}

// TestInsertEntryNoMoveKeepsPositions copies, creates and renames peers in a
// session that moves a firewall term.
//
// VALIDATES: spec-config-list-entry-insert AC-24: a list without a move takes the
// places of its entries from the screen, as before, while another list of the
// same session is ordered by its move.
// PREVENTS: the order source taking over lists nobody moved an entry in.
func TestInsertEntryNoMoveKeepsPositions(t *testing.T) {
	ed := openInsertSession(t, insertPeersConfig+insertTermsConfig)
	bgp, chain := []string{"bgp"}, []string{"firewall", "table", "wan", "chain", "input"}
	insertSetPeer(t, ed, "golf")
	insertSetPeer(t, ed, "x")
	require.NoError(t, ed.InsertListEntry(chain, "term", "c", config.InsertBefore, "a"))
	require.NoError(t, ed.CopyListEntry(bgp, "peer", "alpha", []string{"bravo"}))
	require.NoError(t, ed.RenameListEntry(bgp, "peer", "x", []string{"whiskey"}))

	peers, terms := []string{"zulu", "alpha", "bravo", "mike", "golf", "whiskey"}, []string{"c", "a", "b"}
	termPath := append(append([]string{}, chain...), "term")
	require.Equal(t, peers, insertOrder(ed.tree, ed.schema, "bgp", "peer"))
	require.NoError(t, ed.SaveDraft())
	draft := draftMarkerSaved(t, ed)
	assert.Equal(t, peers, insertOrder(draft, ed.schema, "bgp", "peer"))
	assert.Equal(t, terms, insertOrder(draft, ed.schema, termPath...))
	creations := 0
	for _, change := range ed.PendingChanges(ed.session.ID) {
		if change.Path == "bgp peer golf" {
			creations++
		}
	}
	assert.Zero(t, creations, "no creation record in a list without a move")

	savedDraftCommit(t, ed, false)
	committed := committedLoadTree(t, ed, ed.originalPath)
	assert.Equal(t, peers, insertOrder(committed, ed.schema, "bgp", "peer"))
	assert.Equal(t, terms, insertOrder(committed, ed.schema, termPath...))
}

// TestInsertEntryReview reads what a session is shown about its move.
//
// VALIDATES: spec-config-list-entry-insert AC-3, AC-4 and D-4: the review names a
// move in an `ordered-by user` list and is empty for one in a plain list.
// PREVENTS: a kind the review does not print, and a plain order shown as a change.
func TestInsertEntryReview(t *testing.T) {
	ed := openInsertSession(t, insertPeersConfig+insertTermsConfig)
	insertMovePeer(t, ed, "mike", config.InsertBefore, "zulu")
	review, err := ed.PendingReview(nil)
	require.NoError(t, err)
	assert.Empty(t, review)

	require.NoError(t, ed.InsertListEntry([]string{"firewall", "table", "wan", "chain", "input"}, "term", "c", config.InsertBefore, "a"))
	review, err = ed.PendingReview(nil)
	require.NoError(t, err)
	assert.Equal(t, "~ insert firewall table wan chain input term c before a\n", review)
}
