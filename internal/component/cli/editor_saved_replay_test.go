// Design: docs/architecture/config/change-file-structural-ops.md -- replay after a save.
// Related: editor_draft.go -- SaveDraft consumes leaves and keeps structural ops.
// Related: editor_saved_delete.go -- the assignments a save keeps under a delete.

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

// savedReplaySeed holds the entry the tests delete and set again (target) and
// the entry no test touches (sibling).
const savedReplaySeed = validBGPConfig + `
interface {
	dummy sibling { description untouched; mtu 1300; }
	dummy target { description original; mtu 1400; unit gone {} }
}
`

// savedReplayEditor opens a session on savedReplaySeed and proves the seed was
// read as written, so a later red is about replay and not about the seed.
func savedReplayEditor(t *testing.T) *Editor {
	t.Helper()
	ed, _, _ := newLoadSessionEditor(t, savedReplaySeed)
	require.True(t, ed.treeValid)
	savedReplayRequireLeaves(t, ed, ed.tree, "sibling", map[string]string{"description": "untouched", "mtu": "1300"})
	savedReplayRequireLeaves(t, ed, ed.tree, "target", map[string]string{"description": "original", "mtu": "1400"})
	require.NotNil(t, walkPath(ed.tree, ed.schema, []string{"interface", "dummy", "target", "unit", "gone"}))
	return ed
}

// savedReplayRequireLeaves compares every leaf of one dummy interface, so a
// lost leaf and a leaf that came back both fail.
func savedReplayRequireLeaves(t *testing.T, ed *Editor, tree *config.Tree, name string, want map[string]string) {
	t.Helper()
	entry := walkPath(tree, ed.schema, []string{"interface", "dummy", name})
	require.NotNil(t, entry, "interface dummy %s is missing", name)
	got := make(map[string]string)
	for _, leaf := range entry.Values() {
		got[leaf], _ = entry.Get(leaf)
	}
	require.Equal(t, want, got, "leaves of interface dummy %s", name)
}

// savedReplayCommit commits the session and reads the committed file back. The
// untouched sibling is checked here because every case owes it.
func savedReplayCommit(t *testing.T, ed *Editor) *config.Tree {
	t.Helper()
	result, err := ed.CommitSession()
	require.NoError(t, err)
	require.Empty(t, result.Conflicts, "nobody else committed, so nothing can conflict")
	tree := committedLoadTree(t, ed, ed.originalPath)
	savedReplayRequireLeaves(t, ed, tree, "sibling", map[string]string{"description": "untouched", "mtu": "1300"})
	return tree
}

// savedReplayDeleteAndSetAgain deletes a committed entry, then sets one leaf to
// the value it had and one to another value. The unit is not set again.
func savedReplayDeleteAndSetAgain(t *testing.T, ed *Editor) {
	t.Helper()
	target := []string{"interface", "dummy", "target"}
	require.NoError(t, ed.DeleteByPath(target))
	require.NoError(t, ed.SetValue(target, "description", "original"))
	require.NoError(t, ed.SetValue(target, "mtu", "1450"))
}

// savedReplayRequireSetAgain checks that the committed entry holds what was set
// after the delete, and nothing from before it.
func savedReplayRequireSetAgain(t *testing.T, ed *Editor, tree *config.Tree) {
	t.Helper()
	savedReplayRequireLeaves(t, ed, tree, "target", map[string]string{"description": "original", "mtu": "1450"})
	assert.Nil(t, walkPath(tree, ed.schema, []string{"interface", "dummy", "target", "unit", "gone"}),
		"the delete must still remove what was not set again")
}

// TestSavedReplayDeleteThenSetWithoutSave commits a delete and the new leaves
// in one step.
// VALIDATES: leaves set after a delete replace the committed entry.
// PREVENTS: a delete that also drops the later leaves, or leaves old content.
func TestSavedReplayDeleteThenSetWithoutSave(t *testing.T) {
	ed := savedReplayEditor(t)
	savedReplayDeleteAndSetAgain(t, ed)
	savedReplayRequireSetAgain(t, ed, savedReplayCommit(t, ed))
}

// TestSavedReplayDeleteThenSetSavedOnce saves the draft before the commit.
// VALIDATES: saving a draft does not change what the commit writes.
// PREVENTS: the commit's own save replaying the delete over the saved leaves.
func TestSavedReplayDeleteThenSetSavedOnce(t *testing.T) {
	ed := savedReplayEditor(t)
	savedReplayDeleteAndSetAgain(t, ed)
	require.NoError(t, ed.SaveDraft())
	savedReplayRequireSetAgain(t, ed, savedReplayCommit(t, ed))
}

// TestSavedReplayDeleteThenSetSavedTwice reads the draft view after a second
// save, before any commit.
// VALIDATES: saving again with no edit in between changes nothing.
// PREVENTS: a second save removing the entry from the shared draft.
func TestSavedReplayDeleteThenSetSavedTwice(t *testing.T) {
	ed := savedReplayEditor(t)
	savedReplayDeleteAndSetAgain(t, ed)
	require.NoError(t, ed.SaveDraft())
	savedReplayRequireSetAgain(t, ed, ed.tree)
	require.NoError(t, ed.SaveDraft())
	savedReplayRequireSetAgain(t, ed, ed.tree)
	savedReplayRequireSetAgain(t, ed, savedReplayCommit(t, ed))
}

// savedReplayNode is one kind of node a session can delete whole: an entry, a
// container or a list. set is what the session assigns after the delete, and
// lost is a committed leaf or child it does not assign again.
type savedReplayNode struct {
	name   string
	delete []string
	parent []string
	set    map[string]string
	lost   []string
}

func savedReplayNodes() []savedReplayNode {
	target := []string{"interface", "dummy", "target"}
	timer := []string{"bgp", "peer", "peer1", "timer"}
	leaves := map[string]string{"description": "original", "mtu": "1450"}
	return []savedReplayNode{
		{name: "entry", delete: target, parent: target, set: leaves, lost: []string{"interface", "dummy", "target", "unit", "gone"}},
		{name: "container", delete: timer, parent: timer, set: map[string]string{"receive-hold-time": "120"}, lost: append(slices.Clone(timer), "send-hold-time")},
		{name: "list", delete: target[:2], parent: target, set: leaves, lost: []string{"interface", "dummy", "sibling"}},
	}
}

// open seeds both committed children this node loses, then deletes the node
// and sets part of it again.
func (node savedReplayNode) open(t *testing.T) *Editor {
	t.Helper()
	const timer = "timer { receive-hold-time 90; }"
	require.Contains(t, savedReplaySeed, timer)
	ed, _, _ := newLoadSessionEditor(t, strings.Replace(savedReplaySeed, timer, "timer { receive-hold-time 90; send-hold-time 480; }", 1))
	require.True(t, ed.treeValid)
	require.True(t, node.holdsLost(ed, ed.tree), "the seed must hold what the delete removes")
	require.NoError(t, ed.DeleteByPath(node.delete))
	for leaf, value := range node.set {
		require.NoError(t, ed.SetValue(node.parent, leaf, value))
	}
	return ed
}

func (node savedReplayNode) holdsLost(ed *Editor, tree *config.Tree) bool {
	if walkPath(tree, ed.schema, node.lost) != nil {
		return true
	}
	last := len(node.lost) - 1
	parent := walkPath(tree, ed.schema, node.lost[:last])
	if parent == nil {
		return false
	}
	_, held := parent.Get(node.lost[last])
	return held
}

func (node savedReplayNode) requireSetAgain(t *testing.T, ed *Editor, tree *config.Tree) {
	t.Helper()
	parent := walkPath(tree, ed.schema, node.parent)
	require.NotNil(t, parent, "what was set after the delete is missing")
	got := make(map[string]string)
	for _, leaf := range parent.Values() {
		got[leaf], _ = parent.Get(leaf)
	}
	require.Equal(t, node.set, got)
	require.False(t, node.holdsLost(ed, tree), "the delete must still remove what was not set again")
}

// TestSavedReplayDeletedNodeSetAgain saves twice and publishes, for each kind
// of node a delete can name and for both ways of publishing.
// VALIDATES: an entry, a container and a list keep what was set after the delete.
// PREVENTS: a save or a staged candidate that replays the delete alone.
func TestSavedReplayDeletedNodeSetAgain(t *testing.T) {
	for _, node := range savedReplayNodes() {
		for _, candidate := range []bool{false, true} {
			name := node.name + "/direct"
			if candidate {
				name = node.name + "/candidate"
			}
			t.Run(name, func(t *testing.T) {
				ed := node.open(t)
				require.NoError(t, ed.SaveDraft())
				require.NoError(t, ed.SaveDraft())
				node.requireSetAgain(t, ed, ed.tree)
				node.requireSetAgain(t, ed, creationReviewCommit(t, ed, candidate))
				if candidate {
					// Staging consumes nothing, so a retry after the daemon refused
					// the candidate stages the same content.
					_, err := ed.SettleFailedCommit(errDaemonRefused)
					require.ErrorIs(t, err, errDaemonRefused)
					node.requireSetAgain(t, ed, creationReviewCommit(t, ed, candidate))
					return
				}
				assert.Empty(t, ed.PendingChanges(ed.session.ID))
				assert.False(t, ed.store.Exists(ChangePath(ed.originalPath, ed.session.User)),
					"publication ends the assignments the saves kept")
			})
		}
	}
}

// TestSavedReplayDiscardAfterSave discards a saved delete with what was set
// after it, by its path and as a whole.
// VALIDATES: the view is the committed configuration again and nothing is pending.
// PREVENTS: a discard that restores the assigned leaves and not the rest.
func TestSavedReplayDiscardAfterSave(t *testing.T) {
	for _, node := range savedReplayNodes() {
		for _, all := range []bool{false, true} {
			name, path := node.name+"/path", node.delete
			if all {
				name, path = node.name+"/all", nil
			}
			t.Run(name, func(t *testing.T) {
				ed := node.open(t)
				require.NoError(t, ed.SaveDraft())
				require.NoError(t, ed.DiscardSessionPath(path))
				assert.Empty(t, ed.PendingChanges(ed.session.ID))
				committed := committedLoadTree(t, ed, ed.originalPath)
				for _, tree := range []*config.Tree{ed.tree, committed} {
					assert.True(t, node.holdsLost(ed, tree))
					savedReplayRequireLeaves(t, ed, tree, "target", map[string]string{"description": "original", "mtu": "1400"})
					hold, _ := walkPath(tree, ed.schema, []string{"bgp", "peer", "peer1", "timer"}).Get("receive-hold-time")
					assert.Equal(t, "90", hold)
					requireEditorListOrder(t, tree, []string{"sibling", "target"})
				}
			})
		}
	}
}

// TestSavedReplayDiscardOneLeafAfterSave discards one of the leaves set after a
// saved delete.
// VALIDATES: the delete and the other leaf stay, in the view and in the commit.
// PREVENTS: the discarded leaf returning, or its committed value showing.
func TestSavedReplayDiscardOneLeafAfterSave(t *testing.T) {
	ed := savedReplayEditor(t)
	savedReplayDeleteAndSetAgain(t, ed)
	require.NoError(t, ed.SaveDraft())
	require.NoError(t, ed.DiscardSessionPath([]string{"interface", "dummy", "target", "mtu"}))
	want := map[string]string{"description": "original"}
	savedReplayRequireLeaves(t, ed, ed.tree, "target", want)
	savedReplayRequireLeaves(t, ed, savedReplayCommit(t, ed), "target", want)
}

// TestSavedReplayPendingOnceAfterSave compares the inventory and the review
// before and after two saves.
// VALIDATES: an assignment held by both the draft and the change file is one change.
// PREVENTS: a save that adds rows to the review or to the pending count.
func TestSavedReplayPendingOnceAfterSave(t *testing.T) {
	ed := savedReplayEditor(t)
	savedReplayDeleteAndSetAgain(t, ed)
	kinds := pendingKinds(ed, ed.session.ID)
	require.Len(t, kinds, 3, "one delete and two assignments")
	review, err := ed.PendingReview(nil)
	require.NoError(t, err)
	for range 2 {
		require.NoError(t, ed.SaveDraft())
		assert.Equal(t, kinds, pendingKinds(ed, ed.session.ID))
		assert.Len(t, ed.SessionChanges(ed.session.ID), 2)
		saved, err := ed.PendingReview(nil)
		require.NoError(t, err)
		assert.Equal(t, review, saved)
	}
}

// TestSavedReplayResumeAfterSave takes the saved work over in a later session.
// VALIDATES: a resumed session has the same changes and commits the same content.
// PREVENTS: a resume that replays the delete without what was set after it.
func TestSavedReplayResumeAfterSave(t *testing.T) {
	ed := savedReplayEditor(t)
	savedReplayDeleteAndSetAgain(t, ed)
	require.NoError(t, ed.SaveDraft())
	kinds := pendingKinds(ed, ed.session.ID)

	later, err := NewEditorWithStorage(ed.store, ed.originalPath)
	require.NoError(t, err)
	t.Cleanup(func() { later.Close() }) //nolint:errcheck,gosec // Best effort cleanup.
	session := *ed.session
	session.StartTime = session.StartTime.Add(time.Minute)
	session.ID = session.User + "@" + session.Origin + "%" + session.StartTime.UTC().Format(time.RFC3339)
	later.SetSession(&session)
	require.NoError(t, later.ResumeSession())
	assert.Equal(t, kinds, pendingKinds(later, session.ID))
	savedReplayRequireSetAgain(t, later, later.tree)
	savedReplayRequireSetAgain(t, later, savedReplayCommit(t, later))
}

// TestSavedReplayKeepsOtherSessionEdit has another session edit the entry after
// it was deleted and set again, then saves the first session once more.
// VALIDATES: the other session's saved edit stays pending, stays out of the
// first session's commit, and is committed by its owner.
// PREVENTS: a replayed delete that takes another session's saved edit with it.
func TestSavedReplayKeepsOtherSessionEdit(t *testing.T) {
	ed := savedReplayEditor(t)
	savedReplayDeleteAndSetAgain(t, ed)
	require.NoError(t, ed.SaveDraft())

	late := []string{"interface", "dummy", "target", "unit", "late"}
	other := creationReviewOther(t, ed)
	require.NoError(t, other.SetValue(late, "description", "theirs"))
	require.NoError(t, other.SaveDraft())

	require.NoError(t, ed.SaveDraft())
	assert.Equal(t, []string{"set interface dummy target unit late description"}, pendingKinds(ed, other.session.ID))
	unit := walkPath(ed.tree, ed.schema, late)
	require.NotNil(t, unit, "the shared draft must still show the other session's edit")
	value, _ := unit.Get("description")
	assert.Equal(t, "theirs", value)

	tree := savedReplayCommit(t, ed)
	savedReplayRequireSetAgain(t, ed, tree)
	assert.Nil(t, walkPath(tree, ed.schema, late), "one session must not commit another's edit")

	tree = savedReplayCommit(t, other)
	savedReplayRequireSetAgain(t, other, tree)
	require.NotNil(t, walkPath(tree, ed.schema, late))
}
