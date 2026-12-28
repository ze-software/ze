// Design: docs/architecture/config/change-file-structural-ops.md -- the shared draft is computed from its record.
// Related: editor_draft_rebuild.go -- rebuildDraft, saveOperations and saveLeaf.
// Related: editor_draft_marker_test.go -- the examples, and the shared helpers.
// Related: editor_saved_replay_test.go -- the seed.

package cli

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

// draftRebuildLeaves answers every dummy interface of tree with its leaves.
func draftRebuildLeaves(t *testing.T, ed *Editor, tree *config.Tree) draftMarkerWant {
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
	return got
}

func draftRebuildRequire(t *testing.T, ed *Editor, want draftMarkerWant) {
	t.Helper()
	require.Equal(t, want, draftRebuildLeaves(t, ed, draftMarkerSaved(t, ed)))
}

func draftRebuildSet(t *testing.T, ed *Editor, name, leaf, value string) {
	t.Helper()
	require.NoError(t, ed.SetValue(savedReuseDummy(name), leaf, value))
}

// draftRebuildSibling and draftRebuildTarget are what the seed holds.
func draftRebuildSibling() map[string]string {
	return map[string]string{"description": "untouched", "mtu": "1300"}
}

func draftRebuildTarget() map[string]string {
	return map[string]string{"description": "original", "mtu": "1400"}
}

// TestDraftRebuildTwoUsers saves an operation of one account and a change of
// another that meets it, then saves the first account again.
// VALIDATES: AC-14, AC-27 and AC-28, the save: whoever saved last, the draft
// shows the operation applied and every leaf the other account saved.
// PREVENTS: a save that undoes a colleague's operation, or takes their leaf.
func TestDraftRebuildTwoUsers(t *testing.T) {
	t.Run("same entry created, first renames", func(t *testing.T) {
		ed := savedReplayEditor(t)
		other := creationReviewOther(t, ed)
		draftRebuildSet(t, ed, "fresh", "mtu", "1500")
		savedReuseMove(t, ed, "rename", "fresh", "moved")
		draftRebuildSet(t, other, "fresh", "description", "theirs")
		draftMarkerSave(t, other, 1)
		want := draftMarkerWant{
			"sibling": draftRebuildSibling(), "target": draftRebuildTarget(),
			"moved": {"mtu": "1500"}, "fresh": {"description": "theirs"},
		}
		for range 2 {
			draftMarkerSave(t, ed, 1)
			draftRebuildRequire(t, ed, want)
		}
		draftMarkerSave(t, other, 1)
		draftRebuildRequire(t, ed, want)
	})

	t.Run("deactivated entry deleted and set again", func(t *testing.T) {
		ed := savedReplayEditor(t)
		require.NoError(t, ed.DeactivatePath(savedReuseDummy("target")))
		draftMarkerSave(t, ed, 1)
		other := creationReviewOther(t, ed)
		require.NoError(t, other.DeleteByPath(savedReuseDummy("target")))
		draftRebuildSet(t, other, "target", "mtu", "1500")
		for _, saving := range []*Editor{other, ed, other} {
			draftMarkerSave(t, saving, 1)
			draftRebuildRequire(t, ed, draftMarkerWant{"sibling": draftRebuildSibling(), "target": {"mtu": "1500"}})
			target := walkPath(draftMarkerSaved(t, ed), ed.schema, savedReuseDummy("target"))
			assert.True(t, target.IsInactive(), "the first account's deactivation must still apply")
		}
	})

	t.Run("deactivated member, whole list set", func(t *testing.T) {
		ed := savedReuseSeedGroups(t)
		first := savedReuseCommunity("first")
		require.NoError(t, ed.DeactivateLeafListValue(first, "send", "standard"))
		draftMarkerSave(t, ed, 1)
		other := creationReviewOther(t, ed)
		require.NoError(t, other.setWholeLeafList(first, "send", []string{"standard", "extended"}))
		for _, saving := range []*Editor{other, ed, other} {
			draftMarkerSave(t, saving, 1)
			list := walkPath(draftMarkerSaved(t, ed), ed.schema, first)
			present, inactive := list.MultiValueMemberState("send", "standard")
			assert.True(t, present)
			assert.True(t, inactive)
			assert.True(t, list.HasMultiValueMember("send", "extended"))
		}
	})

	t.Run("copy of a colleague's entry", func(t *testing.T) {
		ed := savedReplayEditor(t)
		draftRebuildSet(t, ed, "fresh", "mtu", "1500")
		draftMarkerSave(t, ed, 1)
		other := creationReviewOther(t, ed)
		require.True(t, other.LoadDraft(), "a real session reads the shared draft when it opens")
		savedReuseMove(t, other, "copy", "fresh", "clone")
		draftRebuildSet(t, other, "clone", "description", "theirs")
		want := draftMarkerWant{
			"sibling": draftRebuildSibling(), "target": draftRebuildTarget(),
			"fresh": {"mtu": "1500"}, "clone": {"mtu": "1500", "description": "theirs"},
		}
		draftMarkerSave(t, other, 1)
		draftRebuildRequire(t, ed, want)
		draftRebuildSet(t, ed, "sibling", "mtu", "1310")
		want["sibling"]["mtu"] = "1310"
		draftMarkerSave(t, ed, 1)
		draftRebuildRequire(t, ed, want)
	})
}

// TestDraftRebuildEqualLines saves operations whose lines are equal.
// VALIDATES: AC-21: each acts once, at its own place.
// PREVENTS: a repeat taken for an operation that the draft holds already.
func TestDraftRebuildEqualLines(t *testing.T) {
	t.Run("delete, set, delete", func(t *testing.T) {
		ed := savedReplayEditor(t)
		require.NoError(t, ed.DeleteByPath(savedReuseDummy("target")))
		draftRebuildSet(t, ed, "target", "mtu", "1500")
		draftMarkerSave(t, ed, 1)
		draftRebuildRequire(t, ed, draftMarkerWant{"sibling": draftRebuildSibling(), "target": {"mtu": "1500"}})
		require.NoError(t, ed.DeleteByPath(savedReuseDummy("target")))
		draftMarkerSave(t, ed, 1)
		want := draftMarkerWant{"sibling": draftRebuildSibling()}
		draftRebuildRequire(t, ed, want)
		assert.Equal(t, want, draftRebuildLeaves(t, ed, savedReplayCommit(t, ed)))
	})

	t.Run("rename typed again", func(t *testing.T) {
		ed := savedReplayEditor(t)
		savedReuseMove(t, ed, "rename", "target", "moved")
		draftMarkerSave(t, ed, 1)
		require.NoError(t, ed.DeleteByPath(savedReuseDummy("moved")))
		draftRebuildSet(t, ed, "target", "mtu", "1500")
		draftMarkerSave(t, ed, 1)
		savedReuseMove(t, ed, "rename", "target", "moved")
		want := draftMarkerWant{"sibling": draftRebuildSibling(), "moved": {"mtu": "1500"}}
		for range 2 {
			draftMarkerSave(t, ed, 1)
			draftRebuildRequire(t, ed, want)
		}
		assert.Equal(t, want, draftRebuildLeaves(t, ed, savedReplayCommit(t, ed)))
	})

	t.Run("deactivate, activate, deactivate", func(t *testing.T) {
		ed := savedReplayEditor(t)
		target := savedReuseDummy("target")
		for _, step := range []struct {
			toggle   func([]string) error
			inactive bool
		}{{ed.DeactivatePath, true}, {ed.ActivatePath, false}, {ed.DeactivatePath, true}} {
			require.NoError(t, step.toggle(target))
			for range 2 {
				draftMarkerSave(t, ed, 1)
				entry := walkPath(draftMarkerSaved(t, ed), ed.schema, target)
				assert.Equal(t, step.inactive, entry.IsInactive())
			}
		}
		record, _ := savedDraftRecord(t, ed, "thomas")
		assert.Len(t, record, 3)
	})
}

// draftRebuildKind is one kind of operation, or a sequence of them.
type draftRebuildKind struct {
	name string
	open func(*testing.T) *Editor
	edit func(*testing.T, *Editor)
}

func draftRebuildKinds() []draftRebuildKind {
	target, sibling := savedReuseDummy("target"), savedReuseDummy("sibling")
	first := savedReuseCommunity("first")
	peer := []string{"bgp", "peer", "peer1"}
	edits := []struct {
		name string
		open func(*testing.T) *Editor
		edit func(*Editor) error
	}{
		{"delete entry", savedReplayEditor, func(ed *Editor) error { return ed.DeleteByPath(target) }},
		{"delete container", savedReplayEditor, func(ed *Editor) error { return ed.DeleteContainer(peer, "timer") }},
		{"delete list", savedReplayEditor, func(ed *Editor) error { return ed.DeleteByPath(target[:2]) }},
		{"rename", savedReplayEditor, func(ed *Editor) error {
			return ed.RenameListEntry(target[:1], "dummy", "sibling", []string{"moved"})
		}},
		{"copy", savedReplayEditor, func(ed *Editor) error {
			return ed.CopyListEntry(target[:1], "dummy", "sibling", []string{"clone"})
		}},
		{"create", savedReplayEditor, func(ed *Editor) error { return ed.CreateEntry(savedReuseDummy("fresh")) }},
		{"deactivate leaf", savedReplayEditor, func(ed *Editor) error { return ed.DeactivateLeaf(target, "mtu") }},
		{"activate leaf", savedReplayEditor, func(ed *Editor) error {
			if err := ed.DeactivateLeaf(target, "mtu"); err != nil {
				return err
			}
			return ed.ActivateLeaf(target, "mtu")
		}},
		{"deactivate path", savedReplayEditor, func(ed *Editor) error { return ed.DeactivatePath(sibling) }},
		{"activate path", savedReplayEditor, func(ed *Editor) error {
			if err := ed.DeactivatePath(sibling); err != nil {
				return err
			}
			return ed.ActivatePath(sibling)
		}},
		{"deactivate a new entry", savedReplayEditor, func(ed *Editor) error {
			if err := ed.SetValue(savedReuseDummy("fresh"), "mtu", "1500"); err != nil {
				return err
			}
			return ed.DeactivatePath(savedReuseDummy("fresh"))
		}},
		{"insert member", savedReuseSeedGroups, func(ed *Editor) error {
			return ed.InsertLeafListValue(first, "send", "extended", config.InsertFirst, "")
		}},
		{"deactivate member", savedReuseSeedGroups, func(ed *Editor) error {
			return ed.DeactivateLeafListValue(first, "send", "standard")
		}},
		{"activate member", savedReuseSeedGroups, func(ed *Editor) error {
			if err := ed.DeactivateLeafListValue(first, "send", "standard"); err != nil {
				return err
			}
			return ed.ActivateLeafListValue(first, "send", "standard")
		}},
	}
	kinds := make([]draftRebuildKind, 0, len(edits)+1)
	for _, edit := range edits {
		kinds = append(kinds, draftRebuildKind{name: edit.name, open: edit.open, edit: func(t *testing.T, ed *Editor) {
			t.Helper()
			require.NoError(t, edit.edit(ed))
		}})
	}
	return append(kinds, draftRebuildKind{name: "delete and rename", open: savedReplayEditor, edit: draftMarkerReplaceTarget})
}

// TestDraftMarkerEveryKindSavedRepeatedly saves each kind of operation three
// times, then commits it.
// VALIDATES: AC-5: the commit publishes what the same edits publish without a
// save, and AC-1: a save with nothing new changes no byte of the draft.
// PREVENTS: a kind of operation that a second save applies again.
func TestDraftMarkerEveryKindSavedRepeatedly(t *testing.T) {
	for _, kind := range draftRebuildKinds() {
		t.Run(kind.name, func(t *testing.T) {
			direct := kind.open(t)
			kind.edit(t, direct)
			want := config.Serialize(savedReplayCommitted(t, direct), direct.schema)

			ed := kind.open(t)
			kind.edit(t, ed)
			draftMarkerSave(t, ed, 1)
			once := savedDraftText(t, ed)
			draftMarkerSave(t, ed, 2)
			assert.Equal(t, once, savedDraftText(t, ed))
			assert.Equal(t, want, config.Serialize(savedReplayCommitted(t, ed), ed.schema))
		})
	}
}

// savedReplayCommitted commits and answers the committed configuration, with no
// demand on what it holds.
func savedReplayCommitted(t *testing.T, ed *Editor) *config.Tree {
	t.Helper()
	savedDraftCommit(t, ed, false)
	return committedLoadTree(t, ed, ed.originalPath)
}

// draftRebuildSaveAndCompare saves, and compares the draft with what the editor
// showed before. The view takes the way to a file and back that the draft took:
// a container that a delete left empty has no line in any saved file.
func draftRebuildSaveAndCompare(t *testing.T, ed *Editor) {
	t.Helper()
	written, err := config.NewSetParser(ed.schema).Parse(config.SerializeSet(ed.tree, ed.schema))
	require.NoError(t, err)
	draftMarkerSave(t, ed, 1)
	assert.Equal(t, config.Serialize(written, ed.schema), config.Serialize(draftMarkerSaved(t, ed), ed.schema))
}

// TestDraftRebuildEveryNodeKind sets a value in each kind of schema node, by a
// command or by a load, and saves it.
// VALIDATES: the draft holds what the view showed, a save with nothing new
// changes no byte, and a change after the save replaces the saved value.
// PREVENTS: a save refused because the rebuild cannot find the node of a leaf.
func TestDraftRebuildEveryNodeKind(t *testing.T) {
	word := config.Leaf(config.TypeString)
	set := func(ed *Editor, path []string, value string) error {
		last := len(path) - 1
		return ed.SetValue(path[:last], path[last], value)
	}
	load := func(ed *Editor, path []string, value string) error {
		loaded, err := ed.ParseLoad("set "+strings.Join(path, " ")+" "+value+"\n", nil)
		if err != nil {
			return err
		}
		return ed.LoadMerge(nil, loaded)
	}
	// All editors of a test run share one schema, so each case has its own name.
	for _, kind := range []struct {
		name          string
		node          config.Node
		under         []string
		edit          func(ed *Editor, path []string, value string) error
		first, second string
	}{
		{"kind-freeform", config.Freeform(), []string{"receive"}, set, "alpha", "omega"},
		{"kind-freeform-loaded", config.Freeform(), []string{"receive"}, load, "alpha", "omega"},
		{"kind-words", &config.MultiLeafNode{Type: config.TypeString}, nil, load, "one alpha", "two omega"},
		{"kind-flex-value", config.Flex(config.Field("tag", word)), nil, set, "alpha", "omega"},
		{"kind-flex-child", config.Flex(config.Field("tag", word)), []string{"tag"}, set, "alpha", "omega"},
		{"kind-inline", config.InlineList(config.TypeString, config.Field("tag", word)), []string{"lab", "tag"}, set, "alpha", "omega"},
		{"kind-bracket", &config.BracketLeafListNode{Type: config.TypeString}, nil, load, "[ one alpha ]", "[ omega ]"},
		{"kind-list", &config.ValueOrArrayNode{Type: config.TypeString}, nil, set, "alpha", "omega"},
		{"kind-container", config.Container(config.Field("tag", word)), []string{"tag"}, set, "alpha", "omega"},
	} {
		t.Run(kind.name, func(t *testing.T) {
			ed, _, _ := newLoadSessionEditor(t, validBGPConfig)
			ed.schema.Define(kind.name, kind.node)
			path := append([]string{kind.name}, kind.under...)
			for _, step := range []struct{ value, holds string }{{kind.first, "alpha"}, {kind.second, "omega"}} {
				require.NoError(t, kind.edit(ed, path, step.value))
				draftRebuildSaveAndCompare(t, ed)
				once := savedDraftText(t, ed)
				assert.Contains(t, once, step.holds)
				draftMarkerSave(t, ed, 1)
				assert.Equal(t, once, savedDraftText(t, ed))
			}
		})
	}
	t.Run("kind-presence", func(t *testing.T) {
		presence := config.Container(config.Field("tag", word))
		presence.Presence = true
		ed, _, _ := newLoadSessionEditor(t, validBGPConfig)
		ed.schema.Define("kind-presence", presence)
		require.NoError(t, ed.SetValue(nil, "kind-presence", "true"))
		draftRebuildSaveAndCompare(t, ed)
		once := savedDraftText(t, ed)
		assert.Contains(t, once, "set kind-presence")
		draftMarkerSave(t, ed, 1)
		assert.Equal(t, once, savedDraftText(t, ed))
	})
}

// TestDraftRebuildReplaceBesideCreation gives an entry the name of another one,
// which a delete or a rename frees first, with and without a `create` in the
// same session.
// VALIDATES: AC-29: the draft and the commit hold the exchanged entries, and
// the created one.
// PREVENTS: a creation elsewhere that puts the last rename in front of the
// operation that frees its name, where the rename does not fit and is lost.
func TestDraftRebuildReplaceBesideCreation(t *testing.T) {
	edits := map[string]func(*testing.T, *Editor){
		"delete": func(t *testing.T, ed *Editor) {
			t.Helper()
			savedReuseMove(t, ed, "rename", "sibling", "middle")
			require.NoError(t, ed.DeleteByPath(savedReuseDummy("target")))
			savedReuseMove(t, ed, "rename", "middle", "target")
		},
		"swap": func(t *testing.T, ed *Editor) {
			t.Helper()
			savedReuseMove(t, ed, "rename", "sibling", "middle")
			savedReuseMove(t, ed, "rename", "target", "sibling")
			savedReuseMove(t, ed, "rename", "middle", "target")
		},
	}
	for name, edit := range edits {
		for _, creates := range []bool{false, true} {
			for _, staged := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/creates %t/staged %t", name, creates, staged), func(t *testing.T) {
					ed := savedReplayEditor(t)
					want := draftMarkerWant{"target": draftRebuildSibling()}
					if name == "swap" {
						want["sibling"] = draftRebuildTarget()
					}
					if creates {
						require.NoError(t, ed.CreateEntry(savedReuseDummy("fresh")))
						want["fresh"] = map[string]string{}
					}
					edit(t, ed)
					for range 2 {
						draftMarkerSave(t, ed, 1)
						draftRebuildRequire(t, ed, want)
					}
					savedDraftCommit(t, ed, staged)
					assert.Equal(t, want, draftRebuildLeaves(t, ed, committedLoadTree(t, ed, ed.originalPath)))
				})
			}
		}
	}
}

// TestDraftMarkerEqualsView compares the draft of the only session with what
// its editor showed before each save.
// VALIDATES: A-4: the two are the same, list order included.
// PREVENTS: a rebuild in another order than the operator typed.
func TestDraftMarkerEqualsView(t *testing.T) {
	saveAndCompare := draftRebuildSaveAndCompare
	for _, kind := range draftRebuildKinds() {
		t.Run(kind.name, func(t *testing.T) {
			ed := kind.open(t)
			kind.edit(t, ed)
			saveAndCompare(t, ed)
			require.NoError(t, ed.SetValue(savedReuseDummy("later"), "mtu", "1500"))
			saveAndCompare(t, ed)
		})
	}
	t.Run("entries in the order they were made", func(t *testing.T) {
		ed := savedReplayEditor(t)
		for _, name := range []string{"zulu", "alpha", "mike"} {
			draftRebuildSet(t, ed, name, "mtu", "1500")
			saveAndCompare(t, ed)
		}
		savedReuseMove(t, ed, "rename", "alpha", "yankee")
		saveAndCompare(t, ed)
		require.NoError(t, ed.DeleteByPath(savedReuseDummy("sibling")))
		draftRebuildSet(t, ed, "sibling", "mtu", "1600")
		saveAndCompare(t, ed)
	})
}

// TestContestedLeafLastSaved saves one leaf from two accounts, in turns.
// VALIDATES: AC-32, the draft: it shows the value saved last, also after the
// first account saves again, and both changes stay saved.
// PREVENTS: a rebuild that applies the owners in the order they first saved.
func TestContestedLeafLastSaved(t *testing.T) {
	ed := savedReplayEditor(t)
	other := creationReviewOther(t, ed)
	for _, step := range []struct {
		by                *Editor
		entry, mtu, shown string
	}{
		{ed, "target", "1500", "1500"},
		{other, "target", "1600", "1600"},
		{ed, "target", "1700", "1700"},
		{other, "sibling", "1310", "1700"},
	} {
		draftRebuildSet(t, step.by, step.entry, "mtu", step.mtu)
		draftMarkerSave(t, step.by, 1)
		got, _ := walkPath(draftMarkerSaved(t, ed), ed.schema, savedReuseDummy("target")).Get("mtu")
		assert.Equal(t, step.shown, got)
	}

	saved, err := ed.readSavedDraft(ed.store)
	require.NoError(t, err)
	owned := walkMetaReadOnly(saved.meta, ed.schema, savedReuseDummy("target"))
	require.NotNil(t, owned)
	assert.Len(t, owned.GetAllEntries("mtu"), 2)
}

// TestDeleteKeepsColleagueEdit deletes an entry that holds a colleague's saved
// leaf, and saves.
// VALIDATES: AC-34, the save: the draft holds the entry with that leaf only,
// still pending for its owner, however often either saves.
// PREVENTS: a saved delete that drops the edit of another account.
func TestDeleteKeepsColleagueEdit(t *testing.T) {
	ed := savedReplayEditor(t)
	other := creationReviewOther(t, ed)
	draftRebuildSet(t, other, "target", "mtu", "1600")
	draftMarkerSave(t, other, 1)
	pending := pendingKinds(other, other.session.ID)
	require.NoError(t, ed.DeleteByPath(savedReuseDummy("target")))
	for _, saving := range []*Editor{ed, ed, other} {
		draftMarkerSave(t, saving, 1)
		draftRebuildRequire(t, ed, draftMarkerWant{"sibling": draftRebuildSibling(), "target": {"mtu": "1600"}})
		assert.Equal(t, pending, pendingKinds(ed, other.session.ID))
	}
}

// TestRenameKeepsColleagueLeaf saves a rename after a colleague saved a leaf at
// the old name.
// VALIDATES: AC-47, the save: the new name holds the committed content, and the
// old one holds the colleague's leaf only.
// PREVENTS: a rename that carries the change of another account along.
func TestRenameKeepsColleagueLeaf(t *testing.T) {
	ed := savedReplayEditor(t)
	other := creationReviewOther(t, ed)
	savedReuseMove(t, ed, "rename", "sibling", "moved")
	draftRebuildSet(t, other, "sibling", "mtu", "1600")
	draftMarkerSave(t, other, 1)
	for _, saving := range []*Editor{ed, ed, other} {
		draftMarkerSave(t, saving, 1)
		draftRebuildRequire(t, ed, draftMarkerWant{
			"target": draftRebuildTarget(), "moved": draftRebuildSibling(), "sibling": {"mtu": "1600"},
		})
	}
}

// TestRenameBesideColleagueLeafEnds discards a saved rename beside a leaf that a
// colleague saved at the old name, or has one of the two force a commit.
// VALIDATES: AC-47, the discard: the old name shows its committed content with
// the colleague's leaf on it, and the colleague commits that. AC-48: the commit
// of either is refused until it is forced, and then the change of the other goes
// and its owner is told.
// PREVENTS: an old name that keeps the colleague's leaf alone, and a forced
// commit that leaves half of the other's change.
func TestRenameBesideColleagueLeafEnds(t *testing.T) {
	kept := draftMarkerWant{
		"sibling": {"description": "untouched", "mtu": "1600"}, "target": draftRebuildTarget(),
	}
	open := func(t *testing.T) (ed, other *Editor) {
		t.Helper()
		ed = savedReplayEditor(t)
		other = creationReviewOther(t, ed)
		savedReuseMove(t, ed, "rename", "sibling", "moved")
		draftRebuildSet(t, ed, "moved", "description", "mine")
		draftRebuildSet(t, other, "sibling", "mtu", "1600")
		draftMarkerSave(t, other, 1)
		draftMarkerSave(t, ed, 1)
		return ed, other
	}
	t.Run("rename discarded", func(t *testing.T) {
		ed, other := open(t)
		require.NoError(t, ed.DiscardSessionPath(savedReuseDummy("moved")))
		assert.Empty(t, ed.PendingChanges(ed.session.ID))
		draftRebuildRequire(t, ed, kept)
		require.True(t, other.LoadDraft())
		assert.Equal(t, kept, draftRebuildLeaves(t, other, savedReplayCommitted(t, other)))
	})
	t.Run("colleague forces", func(t *testing.T) {
		ed, other := open(t)
		assert.Equal(t, kept, draftRebuildLeaves(t, other, takeOutForce(t, other)))
		assert.Contains(t, ed.TakeDiscardNotice(), "discarded by alice")
		assert.Empty(t, ed.PendingChanges(ed.session.ID))
		assert.False(t, takeOutDraftExists(ed), "nothing is saved any more")
	})
	t.Run("renamer forces", func(t *testing.T) {
		ed, other := open(t)
		assert.Equal(t, draftMarkerWant{
			"moved": {"description": "mine", "mtu": "1300"}, "target": draftRebuildTarget(),
		}, draftRebuildLeaves(t, ed, takeOutForce(t, ed)))
		assert.Contains(t, other.TakeDiscardNotice(), "discarded by thomas")
		assert.Empty(t, other.PendingChanges(other.session.ID))
		assert.False(t, takeOutDraftExists(ed), "nothing is saved any more")
	})
}

// TestDraftMarkerTwoSessions saves two sessions in turns, of one account and of
// two, and then has one of them discard a setting.
// VALIDATES: AC-10, the save and the discard: each applies the other session's
// operations once, and keeps them in the record.
// PREVENTS: a save or a discard that applies only its own operations.
func TestDraftMarkerTwoSessions(t *testing.T) {
	for _, user := range []string{"thomas", "alice"} {
		t.Run(user, func(t *testing.T) {
			ed := savedReplayEditor(t)
			other, err := NewEditorWithStorage(ed.store, ed.originalPath)
			require.NoError(t, err)
			t.Cleanup(func() { other.Close() }) //nolint:errcheck // Best effort cleanup.
			other.SetSession(NewEditSessionAt(user, "ssh", ed.session.StartTime.Add(time.Minute)))
			savedReuseMove(t, ed, "rename", "sibling", "moved")
			require.NoError(t, other.DeactivatePath(savedReuseDummy("target")))
			for _, saving := range []*Editor{ed, other, ed, other, ed} {
				draftMarkerSave(t, saving, 1)
			}
			draftRebuildRequire(t, ed, draftMarkerWant{"moved": draftRebuildSibling(), "target": draftRebuildTarget()})
			assert.True(t, walkPath(draftMarkerSaved(t, ed), ed.schema, savedReuseDummy("target")).IsInactive())
			assert.Equal(t, 2, strings.Count(savedDraftText(t, ed), "# ze-held "))

			require.True(t, other.LoadDraft())
			draftMarkerSave(t, other, 1) // The session that saved last stands last in the record.
			before := savedDraftText(t, ed)
			draftRebuildSet(t, other, "moved", "description", "theirs")
			draftMarkerSave(t, other, 1)
			draftRebuildRequire(t, ed, draftMarkerWant{
				"moved": {"description": "theirs", "mtu": "1300"}, "target": draftRebuildTarget(),
			})
			require.NoError(t, other.DiscardSessionPath(append(savedReuseDummy("moved"), "description")))
			assert.Equal(t, before, savedDraftText(t, ed), "the discard leaves the draft from before the setting")
		})
	}
}

// TestDraftMarkerRenameChainAcrossSave renames an entry, saves, and renames it
// again, to a third name and back to the first.
// VALIDATES: AC-12, and a leaf saved in between follows the entry.
// PREVENTS: a second rename that finds nothing, or that is lost.
func TestDraftMarkerRenameChainAcrossSave(t *testing.T) {
	for _, last := range []string{"final", "sibling"} {
		t.Run(last, func(t *testing.T) {
			ed := savedReplayEditor(t)
			savedReuseMove(t, ed, "rename", "sibling", "middle")
			draftRebuildSet(t, ed, "middle", "mtu", "1310")
			draftMarkerSave(t, ed, 1)
			savedReuseMove(t, ed, "rename", "middle", last)
			want := draftMarkerWant{"target": draftRebuildTarget(), last: {"description": "untouched", "mtu": "1310"}}
			for range 2 {
				draftMarkerSave(t, ed, 1)
				draftRebuildRequire(t, ed, want)
			}
			assert.Equal(t, want, draftRebuildLeaves(t, ed, savedReplayCommitted(t, ed)))
		})
	}
}

// TestDraftMarkerSetCreatedThenMoved saves an entry that `set` alone made, then
// renames or copies it.
// VALIDATES: AC-13: the moved entry holds the leaf, before and after the commit.
// PREVENTS: an empty entry at the new name, or a second one at the old.
func TestDraftMarkerSetCreatedThenMoved(t *testing.T) {
	for _, verb := range []string{"rename", "copy"} {
		t.Run(verb, func(t *testing.T) {
			ed := savedReplayEditor(t)
			draftRebuildSet(t, ed, "fresh", "mtu", "1500")
			draftMarkerSave(t, ed, 1)
			savedReuseMove(t, ed, verb, "fresh", "moved")
			want := draftMarkerWant{
				"sibling": draftRebuildSibling(), "target": draftRebuildTarget(), "moved": {"mtu": "1500"},
			}
			if verb == "copy" {
				want["fresh"] = map[string]string{"mtu": "1500"}
			}
			for range 2 {
				draftMarkerSave(t, ed, 1)
				draftRebuildRequire(t, ed, want)
			}
			assert.Equal(t, want, draftRebuildLeaves(t, ed, savedReplayCommitted(t, ed)))
		})
	}
}

// TestDraftMarkerDeleteThenSetOneCopy saves leaves set after a delete.
// VALIDATES: AC-22: they are in the draft only, and the delete stays in the
// change file for the commit.
// PREVENTS: a second copy of a saved leaf, which a later edit can miss.
func TestDraftMarkerDeleteThenSetOneCopy(t *testing.T) {
	ed := savedReplayEditor(t)
	savedReplayDeleteAndSetAgain(t, ed)
	want := draftMarkerWant{
		"sibling": draftRebuildSibling(), "target": {"description": "original", "mtu": "1450"},
	}
	for range 2 {
		draftMarkerSave(t, ed, 1)
		draftRebuildRequire(t, ed, want)
		data, err := ed.store.ReadFile(ChangePath(ed.originalPath, ed.session.User))
		require.NoError(t, err)
		_, meta, ops, err := config.ParseChangeFile(string(data), config.NewSetParser(ed.schema))
		require.NoError(t, err)
		assert.Empty(t, meta.SessionEntries(ed.schema, ed.session.ID))
		require.Len(t, ops, 1)
		assert.Equal(t, config.StructuralOpDeleteEntry, ops[0].Type)
	}
	assert.Equal(t, want, draftRebuildLeaves(t, ed, savedReplayCommitted(t, ed)))
}

// TestDraftMarkerChangeFileWriteFails fails a save between its two writes, and
// repeats it.
// VALIDATES: AC-7, the save: the repeat gives the draft of one clean save. In
// the list case `standard` stands before `extended`.
// PREVENTS: a repeat that applies what the first try wrote to the draft again.
func TestDraftMarkerChangeFileWriteFails(t *testing.T) {
	first := savedReuseCommunity("first")
	for name, edit := range map[string]func(*testing.T, *Editor){
		"entries": func(t *testing.T, ed *Editor) {
			t.Helper()
			draftMarkerReplaceTarget(t, ed)
			draftRebuildSet(t, ed, "sibling", "mtu", "1320")
		},
		"list": func(t *testing.T, ed *Editor) {
			t.Helper()
			require.NoError(t, ed.DeleteByPath(append(slices.Clone(first), "send", "standard")))
			require.NoError(t, ed.InsertLeafListValue(first, "send", "standard", config.InsertBefore, "extended"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			run := func(fails bool) *config.Tree {
				seed := savedReuseSeedGroups(t)
				require.NoError(t, seed.SetValue(first, "send", "extended"))
				savedReplayCommitted(t, seed)
				ed := creationReviewOther(t, seed)
				edit(t, ed)
				if fails {
					working := ed.store
					ed.store = failAfterDraftStore{Storage: working, configPath: ed.originalPath}
					require.ErrorIs(t, ed.SaveDraft(), errChangeFileWrite)
					ed.store = working
				}
				draftMarkerSave(t, ed, 1)
				return draftMarkerSaved(t, ed)
			}
			clean, repeated := run(false), run(true)
			schema, err := config.YANGSchema()
			require.NoError(t, err)
			assert.Equal(t, config.Serialize(clean, schema), config.Serialize(repeated, schema))
			assert.Equal(t, []string{"standard", "extended"},
				walkPath(repeated, schema, first).GetMultiValues("send"))
		})
	}
}

// TestDraftRebuildSkipsWhatDoesNotFit rebuilds a draft whose record holds an
// operation with no target and a deletion that the schema cannot address.
// VALIDATES: both are left out, both lines stay, and the save goes on.
// PREVENTS: one line of a colleague that blocks every save.
func TestDraftRebuildSkipsWhatDoesNotFit(t *testing.T) {
	ed := savedReplayEditor(t)
	owner := config.StructuralOp{User: "alice", Source: "ssh", Time: time.Now()}
	rename, broken := owner, owner
	rename.Type, rename.ParentPath, rename.ListName = config.StructuralOpRename, config.EditTokens{"interface"}, "dummy"
	rename.OldKey, rename.NewKey = "absent", "present"
	broken.Type, broken.ParentPath, broken.ListName = config.StructuralOpDeleteContainer,
		config.EditTokens{"interface", "dummy", "target", "mtu"}, "1400"
	record := &config.DraftRecord{Held: []config.StructuralOp{rename, broken}}
	committed, _, err := parseConfigWithFormat(ed.originalContent, ed.schema)
	require.NoError(t, err)
	lines := slices.Clone(record.Held)
	saved := savedDraft{present: true, tree: config.NewTree(), meta: config.NewMetaTree(), record: record}
	tree, err := ed.rebuildDraft(draftRebuild{committed: committed, saved: saved, session: ed.session.ID})
	require.NoError(t, err)
	assert.Equal(t, config.Serialize(committed, ed.schema), config.Serialize(tree, ed.schema))
	assert.Equal(t, lines, record.Held)
}

// BenchmarkDraftRebuild measures A-7: the rebuild of one save beside a parse of
// the committed text, which every save and commit also does. A save rebuilds
// twice, once for its check.
func BenchmarkDraftRebuild(b *testing.B) {
	schema, err := config.YANGSchema()
	require.NoError(b, err)
	var text strings.Builder
	text.WriteString("interface {\n\tbackend kernel;\n")
	for i := range 1000 {
		fmt.Fprintf(&text, "\tdummy d%d { description entry; mtu 1400; }\n", i)
	}
	text.WriteString("}\n")
	committed, _, err := parseConfigWithFormat(text.String(), schema)
	require.NoError(b, err)

	ed := &Editor{schema: schema}
	session := NewEditSession("thomas", "ssh")
	saved := emptySavedDraft()
	for i := range 100 {
		saved.record.Held = append(saved.record.Held, config.StructuralOp{
			Type: config.StructuralOpRename, User: session.User, Source: session.Origin, Time: session.StartTime,
			ParentPath: config.EditTokens{"interface"}, ListName: "dummy",
			OldKey: fmt.Sprintf("d%d", i), NewKey: fmt.Sprintf("moved%d", i),
		})
		walkOrCreateMeta(saved.meta, schema, savedReuseDummy(fmt.Sprintf("d%d", 500+i))).SetEntry("mtu",
			config.MetaEntry{User: session.User, Source: session.Origin, Time: session.StartTime, Value: "1500"})
	}
	b.Run("rebuild", func(b *testing.B) {
		for b.Loop() {
			_, err := ed.rebuildDraft(draftRebuild{committed: committed, saved: saved, session: session.ID})
			require.NoError(b, err)
		}
	})
	b.Run("parse", func(b *testing.B) {
		for b.Loop() {
			_, _, err := parseConfigWithFormat(text.String(), schema)
			require.NoError(b, err)
		}
	})
}
