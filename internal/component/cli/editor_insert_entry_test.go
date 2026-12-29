// Design: docs/architecture/config/change-file-structural-ops.md -- the insert-entry line, its mark, and the order it gives a list
// Related: editor_insert_entry.go -- writeThroughInsertEntry, newEntryOrder, placeMoved

package cli

import (
	"slices"
	"strconv"
	"strings"
	"testing"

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
			require.Equal(t, tc.want, insertOrder(ed.tree, ed.schema, "bgp", "peer"), "the candidate")

			require.NoError(t, ed.SaveDraft())
			first, err := ed.store.ReadFile(DraftPath(ed.originalPath))
			require.NoError(t, err)
			assert.Equal(t, tc.want, insertOrder(draftMarkerSaved(t, ed), ed.schema, "bgp", "peer"), "the draft")
			assert.Equal(t, tc.want, insertOrder(ed.tree, ed.schema, "bgp", "peer"), "the view after a save")
			assert.Equal(t, tc.moves, strings.Count(string(first), " insert-entry "), "each move stands in the draft once")
			require.NoError(t, ed.SaveDraft())
			second, err := ed.store.ReadFile(DraftPath(ed.originalPath))
			require.NoError(t, err)
			assert.Equal(t, string(first), string(second), "a second save changes nothing")

			savedDraftCommit(t, ed, false)
			assert.Equal(t, tc.want, insertOrder(committedLoadTree(t, ed, ed.originalPath), ed.schema, "bgp", "peer"), "the committed file")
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
	recorded := func(t *testing.T, ed *Editor) []string {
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
	t.Run("deleted and made again", func(t *testing.T) {
		ed := openInsertSession(t, insertPeersConfig)
		insertMovePeer(t, ed, "mike", config.InsertBefore, "zulu")
		require.NoError(t, ed.ApplyEdits([]contract.Edit{
			set("r"), set("q"), {Path: []string{"bgp", "peer", "alpha"}, Delete: true}, set("p"), set("alpha"), set("o"),
		}))
		assert.Equal(t, []string{"r", "q", "p", "alpha"}, recorded(t, ed), "every entry before the last one made")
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
		assert.Equal(t, []string{"x", "r", "q"}, recorded(t, ed), "in the order of the screen")
	})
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
