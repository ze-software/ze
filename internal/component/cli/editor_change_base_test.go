package cli

import (
	"errors"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

const (
	changeBasePendingDummy = "^pending:interface/dummy"
	changeBasePendingUnit  = "^pending:interface/dummy/unit"
)

// changeBaseUnit is a unit of a dummy interface.
func changeBaseUnit(dummy, unit string) []string {
	return append(savedReuseDummy(dummy), "unit", unit)
}

// changeBaseCommitted answers the mark for the configuration on disk now.
func changeBaseCommitted(t *testing.T, ed *Editor) string {
	t.Helper()
	data, err := ed.store.ReadFile(ed.originalPath)
	require.NoError(t, err)
	return "^" + config.DigestText(data).String()
}

// changeBaseMark finds the line of the user of ed that starts with command, in
// the change file and the draft, and answers its ^ field, empty for none. Two
// lines with different fields fail the test.
func changeBaseMark(t *testing.T, ed *Editor, command string) string {
	t.Helper()
	var (
		marks []string
		text  strings.Builder
	)
	for _, path := range []string{ChangePath(ed.originalPath, ed.session.User), DraftPath(ed.originalPath)} {
		data, err := ed.store.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		require.NoError(t, err)
		text.Write(data)
		for line := range strings.Lines(string(data)) {
			line = strings.TrimSuffix(line, "\n")
			if !strings.HasPrefix(line, "#"+ed.session.User+" ") {
				continue
			}
			fields := strings.SplitN(line, " ", 4) // The user, the source, the time and the rest.
			require.Len(t, fields, 4, line)
			mark, rest := "", fields[3]
			if strings.HasPrefix(rest, "^") {
				mark, rest, _ = strings.Cut(rest, " ")
			}
			// The writer repeats the line of a deleted member when the list has no
			// other, and the reader takes the two for one.
			if strings.HasPrefix(rest+" ", command+" ") && !slices.Contains(marks, mark) {
				marks = append(marks, mark)
			}
		}
	}
	require.Len(t, marks, 1, "lines that start with %q in:\n%s", command, text.String())
	return marks[0]
}

// changeBaseColleague saves a change of alice and shows it to ed.
func changeBaseColleague(t *testing.T, ed *Editor, path []string) {
	t.Helper()
	other := creationReviewOther(t, ed)
	require.NoError(t, other.SetValue(path, "description", "theirs"))
	require.NoError(t, other.SaveDraft())
	require.True(t, ed.LoadDraft())
}

// TestDeletionDigestEveryRecorder drives every verb that records a deletion, a
// setting, a member or a creation in a committed entry, and a load that sets a
// leaf or deletes an entry, a list or a container.
//
// VALIDATES: AC-31, AC-52, A-3. The line each verb writes has the digest of the
// committed text the session opened.
// PREVENTS: a recorder that writes no mark, whose commit then asks without a
// cause, or brings back a removed entry with no question.
func TestDeletionDigestEveryRecorder(t *testing.T) {
	gone := changeBaseUnit("target", "gone")
	first := []string{"bgp", "group", "first"}
	community := savedReuseCommunity("first")
	cases := []struct {
		name    string
		seed    func(t *testing.T) *Editor
		edit    func(t *testing.T, ed *Editor)
		command string
	}{
		{"delete an entry", savedReplayEditor, func(t *testing.T, ed *Editor) {
			require.NoError(t, ed.DeleteByPath(savedReuseDummy("target")))
		}, "delete-entry interface dummy target"},
		{"delete a container", savedReuseSeedGroups, func(t *testing.T, ed *Editor) {
			require.NoError(t, ed.DeleteByPath(community))
		}, "delete-container bgp group first session community"},
		{"delete a list", savedReplayEditor, func(t *testing.T, ed *Editor) {
			require.NoError(t, ed.DeleteList([]string{"interface"}, "dummy"))
		}, "delete-list interface dummy"},
		{"set a leaf", savedReplayEditor, func(t *testing.T, ed *Editor) {
			require.NoError(t, ed.SetValue(gone, "description", "typed"))
		}, "set interface dummy target unit gone description typed"},
		{"delete a leaf", savedReplayEditor, func(t *testing.T, ed *Editor) {
			require.NoError(t, ed.DeleteValue(gone, "description"))
		}, "delete interface dummy target unit gone description"},
		{"add a member", savedReuseSeedGroups, func(t *testing.T, ed *Editor) {
			require.NoError(t, ed.SetValue(community, "send", "extended"))
		}, "set bgp group first session community send extended"},
		{"delete a member", savedReuseSeedGroups, func(t *testing.T, ed *Editor) {
			require.NoError(t, ed.DeleteByPath(append(savedReuseCommunity("first"), "send", "standard")))
		}, "delete bgp group first session community send standard"},
		{"insert a member", savedReuseSeedGroups, func(t *testing.T, ed *Editor) {
			require.NoError(t, ed.InsertLeafListValue(community, "send", "extended", config.InsertFirst, ""))
		}, "insert-member bgp group first session community send extended"},
		{"add a member after an insert", savedReuseSeedGroups, func(t *testing.T, ed *Editor) {
			require.NoError(t, ed.InsertLeafListValue(community, "send", "extended", config.InsertFirst, ""))
			require.NoError(t, ed.SetValue(community, "send", "large"))
		}, "insert-member bgp group first session community send large"},
		{"insert after an added member", savedReuseSeedGroups, func(t *testing.T, ed *Editor) {
			require.NoError(t, ed.SetValue(community, "send", "large"))
			require.NoError(t, ed.InsertLeafListValue(community, "send", "extended", config.InsertFirst, ""))
		}, "insert-member bgp group first session community send large"},
		{"create an entry", savedReplayEditor, func(t *testing.T, ed *Editor) {
			require.NoError(t, ed.CreateEntry(changeBaseUnit("target", "made")))
		}, "create-entry interface dummy target unit made"},
		{"create the container of an inserted member", func(t *testing.T) *Editor {
			t.Helper()
			ed := savedReplayEditor(t)
			require.NoError(t, ed.SetValue(first, "description", "no community"))
			savedReplayCommit(t, ed)
			return ed
		}, func(t *testing.T, ed *Editor) {
			require.NoError(t, ed.InsertLeafListValue(community, "send", "extended", config.InsertFirst, ""))
		}, "create-source bgp group first session community"},
		{"create the source of a rename", savedReplayEditor, func(t *testing.T, ed *Editor) {
			require.NoError(t, ed.SetValue(changeBaseUnit("target", "made"), "description", "typed"))
			require.NoError(t, ed.RenameListEntry(savedReuseDummy("target"), "unit", "made", []string{"moved"}))
		}, "create-source interface dummy target unit made"},
		{"load", savedReplayEditor, func(t *testing.T, ed *Editor) {
			loaded := parseLoadInput(t, ed, "interface { dummy target { unit gone { description typed; } } }")
			require.NoError(t, ed.LoadMerge(nil, loaded))
		}, "set interface dummy target unit gone description typed"},
		{"load that deletes an entry", savedReplayEditor, func(t *testing.T, ed *Editor) {
			loaded := parseLoadInput(t, ed, "interface { dummy sibling { description untouched; mtu 1300; } }")
			require.NoError(t, ed.LoadReplace([]string{"interface"}, loaded.GetContainer("interface")))
		}, "delete-entry interface dummy target"},
		{"load that deletes a list", savedReplayEditor, func(t *testing.T, ed *Editor) {
			require.NoError(t, ed.LoadReplace([]string{"interface"}, config.NewTree()))
		}, "delete-list interface dummy"},
		{"load that deletes a container", savedReuseSeedGroups, func(t *testing.T, ed *Editor) {
			require.NoError(t, ed.LoadReplace([]string{"bgp", "group", "first", "session"}, config.NewTree()))
		}, "delete-container bgp group first session community"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ed := tc.seed(t)
			want := changeBaseCommitted(t, ed)
			tc.edit(t, ed)
			assert.Equal(t, want, changeBaseMark(t, ed, tc.command))
		})
	}
}

// TestChangeBaseIsTheOpenedText commits from elsewhere after the session opened.
//
// VALIDATES: the digest names the text the operator saw, for a deletion and for
// a setting.
// PREVENTS: a digest of the text on disk at the write, which would hide from the
// commit what changed between the two.
func TestChangeBaseIsTheOpenedText(t *testing.T) {
	ed := savedReplayEditor(t)
	want := changeBaseCommitted(t, ed)
	savedReplayCommitFromAPI(t, ed)
	require.NotEqual(t, want, changeBaseCommitted(t, ed))

	require.NoError(t, ed.DeleteByPath(savedReuseDummy("sibling")))
	require.NoError(t, ed.SetValue(changeBaseUnit("target", "gone"), "description", "typed"))
	assert.Equal(t, want, changeBaseMark(t, ed, "delete-entry interface dummy sibling"))
	assert.Equal(t, want, changeBaseMark(t, ed, "set interface dummy target unit gone description typed"))
}

// TestChangeBaseLasts follows a deletion and a setting after they were typed.
//
// VALIDATES: AC-31. Another edit, typing again, a rename, a save and both ways to
// resume leave the digest as it was.
// PREVENTS: a mark judged again, against a text the operator did not type over.
func TestChangeBaseLasts(t *testing.T) {
	const deletion = "delete-entry interface dummy sibling"
	open := func(t *testing.T) (*Editor, string) {
		t.Helper()
		ed := savedReplayEditor(t)
		want := changeBaseCommitted(t, ed)
		require.NoError(t, ed.DeleteByPath(savedReuseDummy("sibling")))
		require.NoError(t, ed.SetValue(changeBaseUnit("target", "gone"), "description", "typed"))
		return ed, want
	}
	requireBoth := func(t *testing.T, ed *Editor, want, setting string) {
		t.Helper()
		assert.Equal(t, want, changeBaseMark(t, ed, deletion))
		assert.Equal(t, want, changeBaseMark(t, ed, setting))
	}
	const setting = "set interface dummy target unit gone description typed"

	t.Run("another edit and typing again", func(t *testing.T) {
		ed, want := open(t)
		savedReplayCommitFromAPI(t, ed)
		data, err := ed.store.ReadFile(ed.originalPath)
		require.NoError(t, err)
		ed.originalContent = string(data) // As a refresh of the view leaves it.
		require.NoError(t, ed.SetValue(changeBaseUnit("target", "gone"), "description", "again"))
		requireBoth(t, ed, want, "set interface dummy target unit gone description again")

		require.NoError(t, ed.SetValue(changeBaseUnit("target", "made"), "description", "later"))
		assert.Equal(t, changeBaseCommitted(t, ed), changeBaseMark(t, ed, "set interface dummy target unit made description later"),
			"a change typed after the refresh has the new text")
	})
	t.Run("rename", func(t *testing.T) {
		ed, want := open(t)
		savedReuseMove(t, ed, "rename", "target", "moved")
		requireBoth(t, ed, want, "set interface dummy moved unit gone description typed")
		require.NoError(t, ed.SetValue(changeBaseUnit("moved", "late"), "description", "later"))
		assert.Equal(t, want, changeBaseMark(t, ed, "set interface dummy moved unit late description later"),
			"the entry is committed under its first name")
	})
	for _, saved := range []bool{false, true} {
		for _, reopen := range []bool{false, true} {
			name := "resume by name"
			if reopen {
				name = "resume by reopening"
			}
			if saved {
				name = "save, " + name
			}
			t.Run(name, func(t *testing.T) {
				ed, want := open(t)
				if saved {
					require.NoError(t, ed.SaveDraft())
					requireBoth(t, ed, want, setting)
				}
				later, err := NewEditorWithStorage(ed.store, ed.originalPath)
				require.NoError(t, err)
				t.Cleanup(func() { later.Close() }) //nolint:errcheck,gosec // Best effort cleanup.
				later.SetSession(NewEditSessionAt("thomas", "ssh", ed.session.StartTime.Add(time.Minute)))
				if reopen {
					require.NoError(t, later.ResumeSession())
				} else {
					require.NoError(t, later.ResumeSessionChanges(ed.session.ID))
				}
				requireBoth(t, later, want, setting)
			})
		}
	}
}

// TestChangeBaseColleagueEntry types in an entry that only alice's saved change
// made.
//
// VALIDATES: AC-52. The first and each later line in the entry has ^pending: with
// the innermost list whose entry was hers.
// PREVENTS: a later line taken for one in an entry of the session's own, since
// the first line is there by then.
func TestChangeBaseColleagueEntry(t *testing.T) {
	t.Run("her interface", func(t *testing.T) {
		ed := savedReplayEditor(t)
		changeBaseColleague(t, ed, savedReuseDummy("fresh"))
		require.NoError(t, ed.SetValue(savedReuseDummy("fresh"), "mtu", "1500"))
		require.NoError(t, ed.SetValue(changeBaseUnit("fresh", "mine"), "description", "one"))
		require.NoError(t, ed.SetValue(changeBaseUnit("fresh", "mine"), "vlan-id", "20"))
		require.NoError(t, ed.CreateEntry(changeBaseUnit("fresh", "made")))
		for _, command := range []string{
			"set interface dummy fresh mtu 1500",
			"set interface dummy fresh unit mine description one",
			"set interface dummy fresh unit mine vlan-id 20",
			"create-entry interface dummy fresh unit made",
		} {
			assert.Equal(t, changeBasePendingDummy, changeBaseMark(t, ed, command), command)
		}
	})
	t.Run("her interface, created and nothing set in it", func(t *testing.T) {
		ed := savedReplayEditor(t)
		other := creationReviewOther(t, ed)
		require.NoError(t, other.CreateEntry(savedReuseDummy("fresh")))
		require.NoError(t, other.SaveDraft())
		require.True(t, ed.LoadDraft())
		require.NoError(t, ed.SetValue(savedReuseDummy("fresh"), "mtu", "1500"))
		assert.Equal(t, changeBasePendingDummy, changeBaseMark(t, ed, "set interface dummy fresh mtu 1500"))
	})
	t.Run("her unit in a committed interface", func(t *testing.T) {
		ed := savedReplayEditor(t)
		changeBaseColleague(t, ed, changeBaseUnit("target", "late"))
		require.NoError(t, ed.SetValue(changeBaseUnit("target", "late"), "vlan-id", "20"))
		assert.Equal(t, changeBasePendingUnit, changeBaseMark(t, ed, "set interface dummy target unit late vlan-id 20"))
	})
	t.Run("a member in her group", func(t *testing.T) {
		ed := savedReuseSeedGroups(t)
		changeBaseColleague(t, ed, []string{"bgp", "group", "third"})
		require.NoError(t, ed.SetValue(savedReuseCommunity("third"), "send", "standard"))
		assert.Equal(t, "^pending:bgp/group", changeBaseMark(t, ed, "set bgp group third session community send standard"))
		require.NoError(t, ed.InsertLeafListValue(savedReuseCommunity("third"), "send", "extended", config.InsertFirst, ""))
		assert.Equal(t, "^pending:bgp/group", changeBaseMark(t, ed, "insert-member bgp group third session community send extended"))
	})
	t.Run("an entry another session of the account renamed", func(t *testing.T) {
		ed := savedReplayEditor(t)
		sibling, err := NewEditorWithStorage(ed.store, ed.originalPath)
		require.NoError(t, err)
		t.Cleanup(func() { sibling.Close() }) //nolint:errcheck,gosec // Best effort cleanup.
		sibling.SetSession(NewEditSessionAt("thomas", "ssh", ed.session.StartTime.Add(time.Minute)))
		savedReuseMove(t, sibling, "rename", "target", "moved")
		require.NoError(t, sibling.SaveDraft())
		require.True(t, ed.LoadDraft())
		require.NoError(t, ed.SetValue(changeBaseUnit("moved", "gone"), "description", "typed"))
		assert.Equal(t, changeBasePendingUnit, changeBaseMark(t, ed, "set interface dummy moved unit gone description typed"))
	})
}

// TestChangeBaseOwnEntry types in entries that this session made.
//
// VALIDATES: AC-52. No line has a mark, whichever way the session made the entry.
// PREVENTS: a commit that asks the operator about an entry of their own.
func TestChangeBaseOwnEntry(t *testing.T) {
	fresh := savedReuseDummy("fresh")
	cases := []struct {
		name     string
		edit     func(t *testing.T, ed *Editor)
		commands []string
	}{
		{"set", func(t *testing.T, ed *Editor) {
			require.NoError(t, ed.SetValue(fresh, "mtu", "1500"))
			require.NoError(t, ed.SetValue(fresh, "description", "typed"))
		}, []string{"set interface dummy fresh mtu 1500", "set interface dummy fresh description typed"}},
		{"set, save and set", func(t *testing.T, ed *Editor) {
			require.NoError(t, ed.SetValue(fresh, "mtu", "1500"))
			require.NoError(t, ed.SaveDraft())
			require.NoError(t, ed.SetValue(fresh, "description", "typed"))
		}, []string{"set interface dummy fresh mtu 1500", "set interface dummy fresh description typed"}},
		{"create", func(t *testing.T, ed *Editor) {
			require.NoError(t, ed.CreateEntry(fresh))
			require.NoError(t, ed.SetValue(fresh, "mtu", "1500"))
		}, []string{"create-entry interface dummy fresh", "set interface dummy fresh mtu 1500"}},
		{"set, delete and set", func(t *testing.T, ed *Editor) {
			require.NoError(t, ed.SetValue(changeBaseUnit("fresh", "one"), "description", "typed"))
			require.NoError(t, ed.DeleteByPath(changeBaseUnit("fresh", "one")))
			require.NoError(t, ed.SetValue(changeBaseUnit("fresh", "two"), "description", "typed"))
		}, []string{"set interface dummy fresh unit two description typed"}},
		{"set, save, delete and set", func(t *testing.T, ed *Editor) {
			require.NoError(t, ed.SetValue(changeBaseUnit("fresh", "one"), "description", "typed"))
			require.NoError(t, ed.SaveDraft())
			require.NoError(t, ed.DeleteByPath(changeBaseUnit("fresh", "one")))
			require.NoError(t, ed.SetValue(changeBaseUnit("fresh", "two"), "description", "typed"))
		}, []string{"set interface dummy fresh unit two description typed"}},
		{"load", func(t *testing.T, ed *Editor) {
			loaded := parseLoadInput(t, ed, "interface { dummy fresh { mtu 1500; description typed; } }")
			require.NoError(t, ed.LoadMerge(nil, loaded))
		}, []string{"set interface dummy fresh mtu 1500", "set interface dummy fresh description typed"}},
		{"rename", func(t *testing.T, ed *Editor) {
			require.NoError(t, ed.SetValue(fresh, "mtu", "1500"))
			savedReuseMove(t, ed, "rename", "fresh", "moved")
			require.NoError(t, ed.SetValue(savedReuseDummy("moved"), "description", "typed"))
		}, []string{
			"create-source interface dummy fresh",
			"set interface dummy moved mtu 1500", "set interface dummy moved description typed",
		}},
		{"copy with a pending setting", func(t *testing.T, ed *Editor) {
			require.NoError(t, ed.SetValue(changeBaseUnit("target", "gone"), "description", "typed"))
			savedReuseMove(t, ed, "copy", "target", "twin")
			require.NoError(t, ed.SetValue(savedReuseDummy("twin"), "mtu", "1450"))
			require.NoError(t, ed.SetValue(changeBaseUnit("twin", "gone"), "vlan-id", "20"))
		}, []string{
			"set interface dummy twin unit gone description typed",
			"set interface dummy twin mtu 1450", "set interface dummy twin unit gone vlan-id 20",
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ed := savedReplayEditor(t)
			tc.edit(t, ed)
			for _, command := range tc.commands {
				assert.Empty(t, changeBaseMark(t, ed, command), command)
			}
		})
	}

	t.Run("copy with an inserted member", func(t *testing.T) {
		ed := savedReuseSeedGroups(t)
		require.NoError(t, ed.InsertLeafListValue(savedReuseCommunity("first"), "send", "extended", config.InsertFirst, ""))
		require.NoError(t, ed.CopyListEntry([]string{"bgp"}, "group", "first", []string{"third"}))
		assert.Empty(t, changeBaseMark(t, ed, "insert-member bgp group third session community send extended"))
	})
	t.Run("an isolated view does not show a colleague's entry", func(t *testing.T) {
		ed := savedReplayEditor(t)
		changeBaseColleague(t, ed, savedReuseDummy("fresh"))
		web, err := NewIsolatedEditorWithStorage(ed.store, ed.originalPath)
		require.NoError(t, err)
		t.Cleanup(func() { web.Close() }) //nolint:errcheck,gosec // Best effort cleanup.
		web.SetSession(NewEditSession("bob", "web"))
		require.NoError(t, web.SetValue(fresh, "mtu", "1500"))
		require.NoError(t, web.SetValue(changeBaseUnit("fresh", "mine"), "description", "typed"))
		assert.Empty(t, changeBaseMark(t, web, "set interface dummy fresh mtu 1500"))
		assert.Empty(t, changeBaseMark(t, web, "set interface dummy fresh unit mine description typed"))
	})
}

// TestChangeBaseNotCommitted commits a deletion and a setting that have marks.
//
// VALIDATES: the committed file holds the change and no ^ field.
// PREVENTS: a mark published with the configuration.
func TestChangeBaseNotCommitted(t *testing.T) {
	ed := savedReplayEditor(t)
	require.NoError(t, ed.DeleteByPath(savedReuseDummy("target")))
	require.NoError(t, ed.SetValue(changeBaseUnit("sibling", "made"), "description", "typed"))
	savedReplayCommit(t, ed)
	data, err := ed.store.ReadFile(ed.originalPath)
	require.NoError(t, err)
	assert.Contains(t, string(data), "typed")
	assert.NotContains(t, string(data), "^")
}
