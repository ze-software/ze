// Design: docs/architecture/config/change-file-structural-ops.md -- a copy of an entry in which a colleague has something saved.
// Related: editor_create_entry.go -- planCreations, which keeps such a copy a copy.
// Related: editor_draft_rebuild.go -- waits, which runs it behind the settings it reads.
// Related: editor_list_order_test.go -- TestCopiesOfOneColleaguesEntryKeepItsContent, the copies of an entry nobody else changed.
// Related: editor_draft_rebuild_test.go -- the seed, and the shared helpers.

package cli

import (
	"maps"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

// copyContestedCase is one copy of `fresh`, which is not committed, to `clone`. ed is
// the editor of the session that copies, and other that of the colleague.
type copyContestedCase struct {
	name string
	// first is what the copier does before the colleague does theirs.
	first func(t *testing.T, ed *Editor)
	// theirs the colleague saves, and mine the copier types with it on the screen.
	theirs, mine func(t *testing.T, other *Editor)
	// want is every new entry on the screen, in the draft and after both commits.
	want draftMarkerWant
	// alone is what the copier publishes with force before the colleague commits. It
	// is for an entry that the copier made as well, or changed when a copy made it: the
	// commit of the colleague then asks. Nil: the colleague commits first.
	alone draftMarkerWant
	// units are the units that both names hold, and inactive says that both are off.
	units    []string
	inactive bool
}

func copyContestedWith(entries draftMarkerWant) draftMarkerWant {
	want := draftMarkerWant{"sibling": draftRebuildSibling(), "target": draftRebuildTarget()}
	maps.Copy(want, entries)
	return want
}

func copyContestedCases() []copyContestedCase {
	set := func(name, leaf, value string) func(*testing.T, *Editor) {
		return func(t *testing.T, ed *Editor) {
			t.Helper()
			draftRebuildSet(t, ed, name, leaf, value)
		}
	}
	move := func(verb, from, to string) func(*testing.T, *Editor) {
		return func(t *testing.T, ed *Editor) {
			t.Helper()
			savedReuseMove(t, ed, verb, from, to)
		}
	}
	steps := func(all ...func(*testing.T, *Editor)) func(*testing.T, *Editor) {
		return func(t *testing.T, ed *Editor) {
			t.Helper()
			for _, step := range all {
				step(t, ed)
			}
		}
	}
	save := func(t *testing.T, ed *Editor) {
		t.Helper()
		draftMarkerSave(t, ed, 1)
	}
	create := func(t *testing.T, ed *Editor) {
		t.Helper()
		require.NoError(t, ed.CreateEntry(savedReuseDummy("fresh")))
	}
	open := func(t *testing.T, other *Editor) {
		t.Helper()
		require.True(t, other.LoadDraft())
	}
	theirs, setMTU, copyFresh := set("fresh", "description", "theirs"), set("fresh", "mtu", "1500"), move("copy", "fresh", "clone")
	both := map[string]string{"description": "theirs", "mtu": "1500"}
	mine := map[string]string{"mtu": "1500"}
	bothNames := draftMarkerWant{"fresh": both, "clone": both}

	return []copyContestedCase{
		{name: "a setting before the copy", theirs: theirs, mine: steps(setMTU, copyFresh), want: bothNames},
		{name: "a saved setting before the copy", theirs: theirs, mine: steps(setMTU, save, copyFresh), want: bothNames},
		{
			name: "a setting before two copies", theirs: theirs,
			mine: steps(setMTU, copyFresh, move("copy", "fresh", "again")),
			want: draftMarkerWant{"fresh": both, "clone": both, "again": both},
		},
		{
			name: "deactivated before the copy", theirs: steps(theirs, setMTU),
			mine: steps(func(t *testing.T, ed *Editor) {
				t.Helper()
				require.NoError(t, ed.DeactivatePath(savedReuseDummy("fresh")))
			}, copyFresh),
			want: bothNames, inactive: true,
		},
		{
			name: "a copy inside it before the copy", theirs: theirs,
			mine: steps(setMTU, func(t *testing.T, ed *Editor) {
				t.Helper()
				require.NoError(t, ed.SetValue(changeBaseUnit("fresh", "one"), "description", "typed"))
				require.NoError(t, ed.CopyListEntry(savedReuseDummy("fresh"), "unit", "one", []string{"two"}))
			}, copyFresh),
			want: bothNames, units: []string{"one", "two"},
		},
		{
			name: "a creation inside it before the copy", theirs: theirs,
			mine: steps(setMTU, func(t *testing.T, ed *Editor) {
				t.Helper()
				require.NoError(t, ed.CreateEntry(changeBaseUnit("fresh", "one")))
			}, copyFresh),
			want: bothNames, units: []string{"one"},
		},
		{
			name: "an entry that the colleague created and set",
			theirs: steps(func(t *testing.T, other *Editor) {
				t.Helper()
				require.NoError(t, other.CreateEntry(savedReuseDummy("fresh")))
			}, theirs),
			mine: copyFresh,
			want: draftMarkerWant{"fresh": {"description": "theirs"}, "clone": {"description": "theirs"}},
		},
		{
			name:   "an entry that the colleague copied and changed",
			theirs: steps(move("copy", "sibling", "fresh"), set("fresh", "mtu", "1600")),
			mine:   copyFresh,
			want: draftMarkerWant{
				"fresh": {"description": "untouched", "mtu": "1600"}, "clone": {"description": "untouched", "mtu": "1600"},
			},
		},
		{
			name:   "an entry that the colleague copied and the copier changed",
			theirs: move("copy", "sibling", "fresh"),
			mine:   steps(setMTU, copyFresh),
			want: draftMarkerWant{
				"fresh": {"description": "untouched", "mtu": "1500"}, "clone": {"description": "untouched", "mtu": "1500"},
			},
			alone: draftMarkerWant{"fresh": mine, "clone": mine},
		},
		{
			name: "the changed copy copied", theirs: theirs,
			mine: steps(copyFresh, set("clone", "mtu", "1500"), move("copy", "clone", "again")),
			want: draftMarkerWant{"fresh": {"description": "theirs"}, "clone": both, "again": both},
		},
		{
			name: "the changed copy renamed", theirs: theirs,
			mine: steps(copyFresh, set("clone", "mtu", "1500"), move("rename", "clone", "moved")),
			want: draftMarkerWant{"fresh": {"description": "theirs"}, "moved": both},
		},
		{
			name: "in a list where an entry was moved", theirs: theirs,
			mine: steps(func(t *testing.T, ed *Editor) {
				t.Helper()
				require.NoError(t, ed.InsertListEntry([]string{"interface"}, "dummy", "target", config.InsertBefore, "sibling"))
			}, setMTU, copyFresh),
			want: bothNames,
		},
		{
			name: "an entry that both made", first: setMTU, theirs: theirs, mine: copyFresh,
			want: bothNames, alone: draftMarkerWant{"fresh": mine, "clone": mine},
		},
		{
			name: "an entry of the copier that the colleague changed", first: steps(setMTU, save),
			theirs: steps(func(t *testing.T, other *Editor) {
				t.Helper()
				require.True(t, other.LoadDraft())
			}, theirs),
			mine: copyFresh,
			want: bothNames, alone: draftMarkerWant{"fresh": mine, "clone": mine},
		},
		{
			name: "an entry that the copier created and the colleague set", first: steps(create, save),
			theirs: steps(open, theirs), mine: copyFresh,
			want:  draftMarkerWant{"fresh": {"description": "theirs"}, "clone": {"description": "theirs"}},
			alone: draftMarkerWant{"fresh": {}, "clone": {}},
		},
		{
			name: "an entry that the copier loaded and the colleague set",
			first: steps(func(t *testing.T, ed *Editor) {
				t.Helper()
				require.NoError(t, ed.LoadMerge(nil, parseLoadInput(t, ed, "interface { dummy fresh { mtu 1500; } }")))
			}, save),
			theirs: steps(open, theirs), mine: copyFresh,
			want: bothNames, alone: draftMarkerWant{"fresh": mine, "clone": mine},
		},
		{
			name:  "a renamed entry of the copier that the colleague changed",
			first: steps(set("early", "mtu", "1500"), move("rename", "early", "fresh"), save),
			theirs: steps(func(t *testing.T, other *Editor) {
				t.Helper()
				require.True(t, other.LoadDraft())
			}, theirs),
			mine: copyFresh,
			want: bothNames, alone: draftMarkerWant{"fresh": mine, "clone": mine},
		},
	}
}

// copyContestedOpen runs the edits of tc, and leaves the copy on the screen of ed.
func copyContestedOpen(t *testing.T, tc *copyContestedCase) (ed, other *Editor) {
	t.Helper()
	ed = savedReplayEditor(t)
	other = creationReviewOther(t, ed)
	if tc.first != nil {
		tc.first(t, ed)
	}
	tc.theirs(t, other)
	draftMarkerSave(t, other, 1)
	require.True(t, ed.LoadDraft(), "the draft of the colleague is on the screen")
	tc.mine(t, ed)
	return ed, other
}

// TestCopyOfContestedEntryKeepsItsContent copies an entry that is not committed, and in
// which a colleague and the copier both have changes.
//
// VALIDATES: the copy holds what the colleague saved and what the copier changed before
// it: on the screen, in the draft after each save of either user, in a view opened
// later, and in the configuration, by a direct and by a staged commit. A forced commit
// before that of the colleague publishes the changes of the copier alone.
// PREVENTS: a copy that is built from the settings of the copier alone, so that the
// draft and the screen lose what the colleague saved.
func TestCopyOfContestedEntryKeepsItsContent(t *testing.T) {
	cases := copyContestedCases()
	for i := range cases {
		tc := &cases[i]
		t.Run(tc.name, func(t *testing.T) {
			questionBothWays(t, func(t *testing.T, staged bool) {
				ed, other := copyContestedOpen(t, tc)
				want := copyContestedWith(tc.want)
				requireContent := func(where string, tree *config.Tree) {
					t.Helper()
					require.Equal(t, want, draftRebuildLeaves(t, ed, tree), where)
					for _, name := range []string{"fresh", "clone"} {
						for _, unit := range tc.units {
							assert.NotNil(t, walkPath(tree, ed.schema, changeBaseUnit(name, unit)), "%s: unit %s of %s", where, unit, name)
						}
						if tc.inactive {
							assert.True(t, walkPath(tree, ed.schema, savedReuseDummy(name)).IsInactive(), "%s: %s", where, name)
						}
					}
				}
				requireContent("the screen", ed.tree)
				for _, saving := range []*Editor{ed, ed, other, ed} {
					if saving == other {
						// A save with nothing new builds no draft.
						draftRebuildSet(t, other, "target", "mtu", "1410")
						want["target"]["mtu"] = "1410"
					}
					draftMarkerSave(t, saving, 1)
					requireContent("the draft", draftMarkerSaved(t, ed))
					requireContent("the view", saving.tree)
				}
				opened := creationReviewOther(t, ed)
				require.True(t, opened.LoadDraft())
				requireContent("a view opened later", opened.tree)

				if tc.alone != nil {
					assert.Contains(t, questionRefused(t, ed, staged), "alice has pending changes in interface dummy fresh")
					assert.Equal(t, copyContestedWith(tc.alone), draftRebuildLeaves(t, ed, questionForced(t, ed, staged)))
					return
				}
				savedDraftCommit(t, other, false)
				savedDraftCommit(t, ed, staged)
				requireContent("the configuration", committedLoadTree(t, ed, ed.originalPath))
			})
		})
	}
}

// TestCopyOfContestedEntryBeforeTheColleague commits the copy while the entry is only a
// pending change of the colleague.
//
// VALIDATES: the commit is refused, names the colleague and lists the setting that a
// forced commit takes. Forced, it publishes both names with the settings of the copier
// alone, and the colleague is told.
// PREVENTS: a forced commit that publishes something else than its question says.
func TestCopyOfContestedEntryBeforeTheColleague(t *testing.T) {
	questionBothWays(t, func(t *testing.T, staged bool) {
		ed, other := copyContestedOpen(t, &copyContestedCases()[0])
		draftMarkerSave(t, ed, 1)
		text := questionRefused(t, ed, staged)
		assert.Contains(t, text, "alice has pending changes in interface dummy fresh")
		assert.Contains(t, text, "    + interface dummy fresh description theirs\n")

		mine := map[string]string{"mtu": "1500"}
		assert.Equal(t, copyContestedWith(draftMarkerWant{"fresh": mine, "clone": mine}),
			draftRebuildLeaves(t, ed, questionForced(t, ed, staged)))
		assert.Empty(t, questionLeft(t, other, "thomas", "interface dummy fresh description"))
	})
}

// TestCopyOfContestedEntryColleagueLeaves has the colleague discard their setting, or
// the copier delete the entry, after the copy.
//
// VALIDATES: without the setting of the colleague, both names hold what the copier set.
// After a deletion the copy still holds all that the entry held.
// PREVENTS: a copy that goes, or loses content, with an entry that it no longer needs.
func TestCopyOfContestedEntryColleagueLeaves(t *testing.T) {
	t.Run("the colleague discards", func(t *testing.T) {
		ed, other := copyContestedOpen(t, &copyContestedCases()[0])
		draftMarkerSave(t, ed, 1)
		require.NoError(t, other.DiscardSessionPath(savedReuseDummy("fresh")))
		mine := map[string]string{"mtu": "1500"}
		want := copyContestedWith(draftMarkerWant{"fresh": mine, "clone": mine})
		draftRebuildRequire(t, ed, want)
		draftRebuildSet(t, ed, "sibling", "mtu", "1310")
		want["sibling"]["mtu"] = "1310"
		draftMarkerSave(t, ed, 1)
		draftRebuildRequire(t, ed, want)
	})
	t.Run("the copier deletes the entry", func(t *testing.T) {
		copied := map[string]string{"description": "untouched", "mtu": "1600"}
		ed, other := copyContestedOpen(t, &copyContestedCase{
			theirs: func(t *testing.T, other *Editor) {
				t.Helper()
				savedReuseMove(t, other, "copy", "sibling", "fresh")
				draftRebuildSet(t, other, "fresh", "mtu", "1600")
			},
			mine: func(t *testing.T, ed *Editor) {
				t.Helper()
				savedReuseMove(t, ed, "copy", "fresh", "clone")
				require.NoError(t, ed.DeleteByPath(savedReuseDummy("fresh")))
			},
		})
		require.Equal(t, copyContestedWith(draftMarkerWant{"clone": copied}), draftRebuildLeaves(t, ed, ed.tree))
		for _, saving := range []*Editor{ed, ed, other} {
			draftMarkerSave(t, saving, 1)
			assert.Equal(t, copied, draftRebuildLeaves(t, ed, draftMarkerSaved(t, ed))["clone"], "the deletion is behind the copy")
		}
	})
}

// TestCopyOfOwnRenamedEntryStaysClean has the colleague set something at the old name of
// an entry that the copier made, copied and then renamed.
//
// VALIDATES: that setting is in neither the copy nor the renamed entry.
// PREVENTS: a copy that takes what a colleague typed there after it was made.
func TestCopyOfOwnRenamedEntryStaysClean(t *testing.T) {
	ed := savedReplayEditor(t)
	draftRebuildSet(t, ed, "fresh", "mtu", "1500")
	savedReuseMove(t, ed, "copy", "fresh", "clone")
	savedReuseMove(t, ed, "rename", "fresh", "moved")
	draftMarkerSave(t, ed, 1)
	other := creationReviewOther(t, ed)
	draftRebuildSet(t, other, "fresh", "description", "theirs")
	mine := map[string]string{"mtu": "1500"}
	want := copyContestedWith(draftMarkerWant{"clone": mine, "moved": mine, "fresh": {"description": "theirs"}})
	for _, saving := range []*Editor{other, ed, other} {
		draftMarkerSave(t, saving, 1)
		draftRebuildRequire(t, ed, want)
	}
}

// TestCopyOfEntryUnderAFormerName has the copier make an entry and delete it, or rename
// it. The colleague then makes one of that name, which the copier copies, and discards it.
//
// VALIDATES: the commit is refused, because the source of the copy is gone, and the draft
// holds neither the entry nor the copy.
// PREVENTS: both published empty without a question, because what the copier had in the
// former entry counted as content of the new one.
func TestCopyOfEntryUnderAFormerName(t *testing.T) {
	for _, tc := range []struct {
		name  string
		leave func(t *testing.T, ed *Editor)
		want  string // The entry that keeps what the copier made.
	}{
		{name: "copied and deleted", want: "clone", leave: func(t *testing.T, ed *Editor) {
			t.Helper()
			savedReuseMove(t, ed, "copy", "fresh", "clone")
			require.NoError(t, ed.DeleteByPath(savedReuseDummy("fresh")))
		}},
		{name: "renamed", want: "moved", leave: func(t *testing.T, ed *Editor) {
			t.Helper()
			savedReuseMove(t, ed, "rename", "fresh", "moved")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			questionBothWays(t, func(t *testing.T, staged bool) {
				ed := savedReplayEditor(t)
				draftRebuildSet(t, ed, "fresh", "mtu", "1500")
				tc.leave(t, ed)
				draftMarkerSave(t, ed, 1)
				other := creationReviewOther(t, ed)
				draftRebuildSet(t, other, "fresh", "description", "theirs")
				draftMarkerSave(t, other, 1)

				require.True(t, ed.LoadDraft())
				savedReuseMove(t, ed, "copy", "fresh", "other")
				require.NoError(t, other.DiscardSessionPath(savedReuseDummy("fresh")))
				draftMarkerSave(t, ed, 1)
				draftRebuildRequire(t, ed, copyContestedWith(draftMarkerWant{tc.want: {"mtu": "1500"}}))
				assert.Contains(t, questionRefused(t, ed, staged), "copy source missing")
			})
		})
	}
}

// TestCopyOfCreatedEntryReadsTheCommittedOne has the copier create an entry, and another
// commit put a setting in it after the copy.
//
// VALIDATES: the draft of the next save and both commits give the copy the committed
// setting beside that of the copier. An entry that the copier deleted and created again
// gives its copy nothing of what was deleted.
// PREVENTS: a copy that is published without what its source holds, with no question.
func TestCopyOfCreatedEntryReadsTheCommittedOne(t *testing.T) {
	questionBothWays(t, func(t *testing.T, staged bool) {
		ed := savedReplayEditor(t)
		require.NoError(t, ed.CreateEntry(savedReuseDummy("fresh")))
		draftRebuildSet(t, ed, "fresh", "description", "mine")
		savedReuseMove(t, ed, "copy", "fresh", "clone")
		draftMarkerSave(t, ed, 1)
		savedReplayCommitFromAPI(t, ed)

		both := map[string]string{"description": "mine", "mtu": "1500"}
		want := copyContestedWith(draftMarkerWant{"fresh": both, "clone": both})
		draftMarkerSave(t, ed, 1)
		draftRebuildRequire(t, ed, want)
		savedDraftCommit(t, ed, staged)
		assert.Equal(t, want, draftRebuildLeaves(t, ed, committedLoadTree(t, ed, ed.originalPath)))
	})
	t.Run("deleted and created again", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed := savedReplayEditor(t)
			require.NoError(t, ed.DeleteByPath(savedReuseDummy("target")))
			require.NoError(t, ed.CreateEntry(savedReuseDummy("target")))
			savedReuseMove(t, ed, "copy", "target", "clone")
			want := draftMarkerWant{"sibling": draftRebuildSibling(), "target": {}, "clone": {}}
			for range 2 {
				draftMarkerSave(t, ed, 1)
				draftRebuildRequire(t, ed, want)
			}
			savedDraftCommit(t, ed, staged)
			assert.Equal(t, want, draftRebuildLeaves(t, ed, committedLoadTree(t, ed, ed.originalPath)))
		})
	})
}

// TestCopyOfEntryWithInsertedMembers copies an entry in which the copier and a colleague
// each have a member of one list. The copier made the entry with that member: an address
// group by an insert, and a BGP group by a setting.
//
// VALIDATES: both entries hold both members in the draft and in the view, whoever saved
// an operation last.
// PREVENTS: an entry and its copy that leave the draft because only inserts are in them,
// and a copy that runs before the insert of the colleague.
func TestCopyOfEntryWithInsertedMembers(t *testing.T) {
	for _, tc := range []struct {
		name         string
		parent       []string // Around the list of the entries.
		list         string
		below        []string // From the entry to what holds the members.
		leaf         string
		mine, theirs string
		inserts      bool
	}{
		{"inserted", []string{"policy"}, "address-group", nil, "cidr", "192.0.2.0/24", "198.51.100.0/24", true},
		{"set", []string{"bgp"}, "group", []string{"session", "community"}, "send", "standard", "extended", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			holder := func(entry string) []string {
				return slices.Concat(tc.parent, []string{tc.list, entry}, tc.below)
			}
			ed := savedReplayEditor(t)
			if tc.inserts {
				require.NoError(t, ed.InsertLeafListValue(holder("fresh"), tc.leaf, tc.mine, config.InsertFirst, ""))
			} else {
				require.NoError(t, ed.SetValue(holder("fresh"), tc.leaf, tc.mine))
			}
			draftMarkerSave(t, ed, 1)
			other := creationReviewOther(t, ed)
			require.True(t, other.LoadDraft())
			// Beside a setting, the insert has to wait for it.
			position, beside := config.InsertAfter, tc.mine
			if tc.inserts {
				position, beside = config.InsertLast, ""
			}
			require.NoError(t, other.InsertLeafListValue(holder("fresh"), tc.leaf, tc.theirs, position, beside))
			draftMarkerSave(t, other, 1)
			require.True(t, ed.LoadDraft())
			require.NoError(t, ed.CopyListEntry(tc.parent, tc.list, "fresh", []string{"clone"}))

			requireMembers := func(where string, tree *config.Tree) {
				t.Helper()
				for _, entry := range []string{"fresh", "clone"} {
					members := walkPath(tree, ed.schema, holder(entry))
					require.NotNil(t, members, "%s: %s", where, entry)
					for _, member := range []string{tc.mine, tc.theirs} {
						assert.True(t, members.HasMultiValueMember(tc.leaf, member), "%s: %s of %s", where, member, entry)
					}
				}
			}
			requireMembers("the screen", ed.tree)
			for range 2 {
				draftMarkerSave(t, ed, 1)
				requireMembers("the draft", draftMarkerSaved(t, ed))
				requireMembers("the view", ed.tree)
			}
			require.NoError(t, other.DeactivatePath(savedReuseDummy("sibling")))
			draftMarkerSave(t, other, 1)
			requireMembers("the draft after another operation of the colleague", draftMarkerSaved(t, ed))
			requireMembers("the view of the colleague", other.tree)
		})
	}
}

// TestCopyThenRenameBesideCreation copies a committed entry and then renames it, in a
// session that also created an entry.
//
// VALIDATES: the draft and both commits hold the copy and the new name, each with the
// committed content, and the created entry.
// PREVENTS: a copy that runs behind the rename and no longer finds its source.
func TestCopyThenRenameBesideCreation(t *testing.T) {
	questionBothWays(t, func(t *testing.T, staged bool) {
		ed := savedReplayEditor(t)
		require.NoError(t, ed.CreateEntry(savedReuseDummy("fresh")))
		savedReuseMove(t, ed, "copy", "sibling", "clone")
		savedReuseMove(t, ed, "rename", "sibling", "moved")
		want := draftMarkerWant{
			"moved": draftRebuildSibling(), "clone": draftRebuildSibling(), "target": draftRebuildTarget(), "fresh": {},
		}
		for range 2 {
			draftMarkerSave(t, ed, 1)
			draftRebuildRequire(t, ed, want)
		}
		savedDraftCommit(t, ed, staged)
		assert.Equal(t, want, draftRebuildLeaves(t, ed, committedLoadTree(t, ed, ed.originalPath)))
	})
}

// TestCopyOfEntryChangedInside changes a list inside a committed entry and then copies the
// entry, in a session that also created an entry.
//
// VALIDATES: the draft and both commits give the entry and its copy the units, their
// content and their order from the screen, also when the entry is renamed afterward.
// PREVENTS: an operation inside the entry that runs on the copy again, where it finds
// nothing to act on or removes what an earlier one put there.
func TestCopyOfEntryChangedInside(t *testing.T) {
	const seed = validBGPConfig + `
interface {
	dummy a { unit 1 { description one; } unit 3 { description three; } }
}
`
	a := savedReuseDummy("a")
	for _, tc := range []struct {
		name string
		edit func(ed *Editor) error
		want []string // Each unit and its description, in order.
	}{
		{"renamed", func(ed *Editor) error { return ed.RenameListEntry(a, "unit", "1", []string{"2"}) },
			[]string{"2 one", "3 three"}},
		{"copied", func(ed *Editor) error { return ed.CopyListEntry(a, "unit", "1", []string{"2"}) },
			[]string{"1 one", "2 one", "3 three"}},
		{"deleted and replaced by a rename", func(ed *Editor) error {
			if err := ed.DeleteByPath(changeBaseUnit("a", "3")); err != nil {
				return err
			}
			return ed.RenameListEntry(a, "unit", "1", []string{"3"})
		}, []string{"3 one"}},
		{"deactivated and deleted", func(ed *Editor) error {
			if err := ed.DeactivatePath(changeBaseUnit("a", "1")); err != nil {
				return err
			}
			return ed.DeleteByPath(changeBaseUnit("a", "1"))
		}, []string{"3 three"}},
	} {
		for source, renamed := range map[string]bool{"a": false, "c": true} {
			t.Run(tc.name+"/"+source, func(t *testing.T) {
				questionBothWays(t, func(t *testing.T, staged bool) {
					ed, _, _ := newLoadSessionEditor(t, seed)
					require.NoError(t, ed.CreateEntry(savedReuseDummy("fresh")))
					require.NoError(t, tc.edit(ed))
					savedReuseMove(t, ed, "copy", "a", "a2")
					if renamed {
						savedReuseMove(t, ed, "rename", "a", source)
					}
					requireUnits := func(where string, tree *config.Tree) {
						t.Helper()
						require.Equal(t, []string{source, "a2", "fresh"}, insertOrder(tree, ed.schema, "interface", "dummy"), where)
						for _, name := range []string{source, "a2"} {
							units := []string{}
							for _, unit := range walkPath(tree, ed.schema, savedReuseDummy(name)).GetListOrdered("unit") {
								description, _ := unit.Value.Get("description")
								units = append(units, unit.Key+" "+description)
							}
							assert.Equal(t, tc.want, units, "%s: %s", where, name)
						}
					}
					requireUnits("the screen", ed.tree)
					for range 2 {
						draftMarkerSave(t, ed, 1)
						requireUnits("the draft", draftMarkerSaved(t, ed))
					}
					savedDraftCommit(t, ed, staged)
					requireUnits("the configuration", committedLoadTree(t, ed, ed.originalPath))
				})
			})
		}
	}
}

// TestCopyThenRenameInside copies a term, then the table around it, and then renames the
// chain of that term in the first table.
//
// VALIDATES: the draft and both commits hold the copied term in both tables.
// PREVENTS: a copy of the table that lacks the term, because the rename of the chain takes
// the operation on the term behind the copy.
func TestCopyThenRenameInside(t *testing.T) {
	questionBothWays(t, func(t *testing.T, staged bool) {
		ed := openInsertSession(t, insertTermsConfig)
		require.NoError(t, ed.CreateEntry(savedReuseDummy("fresh")))
		require.NoError(t, ed.CopyListEntry([]string{"firewall", "table", "wan", "chain", "input"}, "term", "a", []string{"a2"}))
		require.NoError(t, ed.CopyListEntry([]string{"firewall"}, "table", "wan", []string{"lan"}))
		require.NoError(t, ed.RenameListEntry([]string{"firewall", "table", "wan"}, "chain", "input", []string{"inner"}))
		requireTerms := func(where string, tree *config.Tree) {
			t.Helper()
			want := []string{"a", "a2", "b", "c"}
			assert.Equal(t, want, insertOrder(tree, ed.schema, "firewall", "table", "wan", "chain", "inner", "term"), where)
			assert.Equal(t, want, insertOrder(tree, ed.schema, "firewall", "table", "lan", "chain", "input", "term"), where)
		}
		requireTerms("the screen", ed.tree)
		draftMarkerSave(t, ed, 1)
		requireTerms("the draft", draftMarkerSaved(t, ed))
		savedDraftCommit(t, ed, staged)
		requireTerms("the configuration", committedLoadTree(t, ed, ed.originalPath))
	})
}
