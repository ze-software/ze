// Design: docs/architecture/config/change-file-structural-ops.md -- what a save leaves in the draft, however often it runs.
// Related: editor_draft.go -- SaveDraft builds the draft.
// Related: editor_create_entry.go -- prepareDraftReplay decides which moves are still owed.
// Related: editor_saved_replay_test.go -- the seed and the shared helpers.

package cli

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

// draftMarkerWant is every dummy interface a configuration holds, with every
// leaf of each, so a lost entry, a lost leaf and one nobody asked for all fail.
type draftMarkerWant map[string]map[string]string

// draftMarkerSaved reads the shared draft back from storage.
func draftMarkerSaved(t *testing.T, ed *Editor) *config.Tree {
	t.Helper()
	data, err := ed.store.ReadFile(DraftPath(ed.originalPath))
	require.NoError(t, err)
	tree, _, err := config.NewSetParser(ed.schema).ParseWithMeta(string(data))
	require.NoError(t, err)
	return tree
}

// draftMarkerNames answers the names of the dummy interfaces in tree.
func draftMarkerNames(tree *config.Tree) []string {
	names := []string{}
	interfaces := tree.GetContainer("interface")
	if interfaces == nil {
		return names
	}
	for name := range interfaces.GetList("dummy") {
		names = append(names, name)
	}
	return names
}

// draftMarkerRequire compares the dummy interfaces of tree with want. No case
// keeps the unit of the seed's target, because each one deletes that entry.
func draftMarkerRequire(t *testing.T, ed *Editor, tree *config.Tree, want draftMarkerWant) {
	t.Helper()
	got := draftMarkerWant{}
	for _, name := range draftMarkerNames(tree) {
		entry := walkPath(tree, ed.schema, savedReuseDummy(name))
		require.NotNil(t, entry)
		got[name] = map[string]string{}
		for _, leaf := range entry.Values() {
			got[name][leaf], _ = entry.Get(leaf)
		}
	}
	require.Equal(t, want, got)
	assert.Nil(t, walkPath(tree, ed.schema, []string{"interface", "dummy", "target", "unit", "gone"}),
		"the unit of the deleted target must not come back")
}

func draftMarkerSave(t *testing.T, ed *Editor, times int) {
	t.Helper()
	for save := range times {
		require.NoError(t, ed.SaveDraft(), "save %d", save+1)
	}
}

// draftMarkerCommits publishes a fresh run of edit both ways and compares the
// result with want.
func draftMarkerCommits(t *testing.T, edit func(*testing.T, *Editor), want draftMarkerWant) {
	t.Helper()
	for name, candidate := range map[string]bool{"commit direct": false, "commit staged": true} {
		t.Run(name, func(t *testing.T) {
			ed := savedReplayEditor(t)
			edit(t, ed)
			draftMarkerRequire(t, ed, creationReviewCommit(t, ed, candidate), want)
		})
	}
}

// draftMarkerReplaceTarget deletes target and gives sibling its name.
func draftMarkerReplaceTarget(t *testing.T, ed *Editor) {
	t.Helper()
	require.NoError(t, ed.DeleteByPath(savedReuseDummy("target")))
	savedReuseMove(t, ed, "rename", "sibling", "target")
}

// TestDraftMarkerExample1 saves a setting, then replaces target by the entry
// that holds the setting.
// VALIDATES: AC-1: draft and commit hold target with the description and the
// new mtu of sibling, and nothing else.
// PREVENTS: a commit that answers success, publishes target with the old mtu,
// and adds a sibling that holds only the new one.
func TestDraftMarkerExample1(t *testing.T) {
	want := draftMarkerWant{"target": {"description": "untouched", "mtu": "1310"}}
	edit := func(t *testing.T, ed *Editor) {
		t.Helper()
		require.NoError(t, ed.SetValue(savedReuseDummy("sibling"), "mtu", "1310"))
		draftMarkerSave(t, ed, 1)
		draftMarkerReplaceTarget(t, ed)
	}
	t.Run("draft", func(t *testing.T) {
		ed := savedReplayEditor(t)
		edit(t, ed)
		draftMarkerSave(t, ed, 1)
		draftMarkerRequire(t, ed, draftMarkerSaved(t, ed), want)
	})
	draftMarkerCommits(t, edit, want)
}

// TestDraftMarkerExample2 replaces target by sibling and saves up to three
// times. Each count of saves is a run of its own, because one wrong save can be
// hidden by the next.
// VALIDATES: AC-2: every save succeeds and leaves the same draft, and the
// commit publishes target with what sibling held.
// PREVENTS: a save that loses the renamed content, or fails.
func TestDraftMarkerExample2(t *testing.T) {
	want := draftMarkerWant{"target": {"description": "untouched", "mtu": "1300"}}
	for saves := 1; saves <= 3; saves++ {
		t.Run(fmt.Sprintf("draft after %d", saves), func(t *testing.T) {
			ed := savedReplayEditor(t)
			draftMarkerReplaceTarget(t, ed)
			draftMarkerSave(t, ed, saves)
			draftMarkerRequire(t, ed, draftMarkerSaved(t, ed), want)
		})
	}
	t.Run("third save changes nothing", func(t *testing.T) {
		ed := savedReplayEditor(t)
		draftMarkerReplaceTarget(t, ed)
		draftMarkerSave(t, ed, 2)
		second, err := ed.store.ReadFile(DraftPath(ed.originalPath))
		require.NoError(t, err)
		draftMarkerSave(t, ed, 1)
		third, err := ed.store.ReadFile(DraftPath(ed.originalPath))
		require.NoError(t, err)
		assert.Equal(t, string(second), string(third))
	})
	draftMarkerCommits(t, func(t *testing.T, ed *Editor) {
		t.Helper()
		draftMarkerReplaceTarget(t, ed)
		draftMarkerSave(t, ed, 3)
	}, want)
}

// TestDraftMarkerExample3 renames target away, deletes it under the new name,
// and sets a new target.
// VALIDATES: AC-3: draft and commit hold target with exactly the leaf set after
// the delete, sibling is untouched, and mid is gone.
// PREVENTS: a second save, such as the commit's own, that moves the new target
// to mid and deletes it.
func TestDraftMarkerExample3(t *testing.T) {
	want := draftMarkerWant{
		"sibling": {"description": "untouched", "mtu": "1300"},
		"target":  {"mtu": "1500"},
	}
	edit := func(t *testing.T, ed *Editor, saves int) {
		t.Helper()
		savedReuseMove(t, ed, "rename", "target", "mid")
		require.NoError(t, ed.DeleteByPath(savedReuseDummy("mid")))
		require.NoError(t, ed.SetValue(savedReuseDummy("target"), "mtu", "1500"))
		draftMarkerSave(t, ed, saves)
	}
	for saves := 1; saves <= 3; saves++ {
		t.Run(fmt.Sprintf("draft after %d", saves), func(t *testing.T) {
			ed := savedReplayEditor(t)
			edit(t, ed, saves)
			draftMarkerRequire(t, ed, draftMarkerSaved(t, ed), want)
		})
	}
	draftMarkerCommits(t, func(t *testing.T, ed *Editor) {
		t.Helper()
		edit(t, ed, 1)
	}, want)
}

// draftMarkerRequireSameSituation checks what the two histories below have in
// common just before the save that tells them apart: the change file holds the
// same operations, and the draft holds the same names.
func draftMarkerRequireSameSituation(t *testing.T, ed *Editor) {
	t.Helper()
	data, err := ed.store.ReadFile(ChangePath(ed.originalPath, ed.session.User))
	require.NoError(t, err)
	_, _, ops, err := config.ParseChangeFile(string(data), config.NewSetParser(ed.schema))
	require.NoError(t, err)
	require.Len(t, ops, 2)
	assert.Equal(t, config.StructuralOpDeleteEntry, ops[0].Type)
	assert.Equal(t, "target", ops[0].OldKey)
	assert.Equal(t, config.StructuralOpRename, ops[1].Type)
	assert.Equal(t, "sibling", ops[1].OldKey)
	assert.Equal(t, "target", ops[1].NewKey)
	require.ElementsMatch(t, []string{"sibling", "target"}, draftMarkerNames(draftMarkerSaved(t, ed)))
}

// TestDraftMarkerTwoHistoriesHeld saves again when the draft already holds the
// rename. The sibling in the draft is a new entry, set after the rename.
// VALIDATES: AC-4, run 1: the second save changes nothing, and the commit
// publishes the renamed entry and the new sibling.
// PREVENTS: a save that renames the new sibling over the entry that already has
// the name.
func TestDraftMarkerTwoHistoriesHeld(t *testing.T) {
	want := draftMarkerWant{
		"sibling": {"mtu": "1320"},
		"target":  {"description": "untouched", "mtu": "1300"},
	}
	edit := func(t *testing.T, ed *Editor) {
		t.Helper()
		draftMarkerReplaceTarget(t, ed)
		require.NoError(t, ed.SetValue(savedReuseDummy("sibling"), "mtu", "1320"))
		draftMarkerSave(t, ed, 1)
	}
	t.Run("draft", func(t *testing.T) {
		ed := savedReplayEditor(t)
		edit(t, ed)
		draftMarkerRequireSameSituation(t, ed)
		draftMarkerSave(t, ed, 1)
		draftMarkerRequire(t, ed, draftMarkerSaved(t, ed), want)
	})
	draftMarkerCommits(t, func(t *testing.T, ed *Editor) {
		t.Helper()
		edit(t, ed)
		draftMarkerSave(t, ed, 1)
	}, want)
}

// TestDraftMarkerTwoHistoriesNew saves when the draft does not hold the rename
// yet. The target in the draft is the committed one.
// VALIDATES: AC-4, run 2: the save applies the delete and the rename, the
// session's saved leaf moves with the entry, and the commit publishes it.
// PREVENTS: a save that takes the old target for the renamed entry.
func TestDraftMarkerTwoHistoriesNew(t *testing.T) {
	want := draftMarkerWant{"target": {"description": "untouched", "mtu": "1310"}}
	edit := func(t *testing.T, ed *Editor) {
		t.Helper()
		require.NoError(t, ed.SetValue(savedReuseDummy("sibling"), "mtu", "1310"))
		draftMarkerSave(t, ed, 1)
		draftMarkerReplaceTarget(t, ed)
	}
	t.Run("draft", func(t *testing.T) {
		ed := savedReplayEditor(t)
		edit(t, ed)
		draftMarkerRequireSameSituation(t, ed)
		draftMarkerSave(t, ed, 1)
		draftMarkerRequire(t, ed, draftMarkerSaved(t, ed), want)
	})
	draftMarkerCommits(t, func(t *testing.T, ed *Editor) {
		t.Helper()
		edit(t, ed)
		draftMarkerSave(t, ed, 1)
	}, want)
}
