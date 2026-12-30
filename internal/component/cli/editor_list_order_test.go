// Design: docs/guide/config-editor.md -- load, structural edits and rollback.
// VALIDATES: spec-config-list-entries-operator-order A-3, AC-7, AC-9 and AC-10.

package cli

import (
	"errors"
	"math/rand"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
)

const editorListOrderConfig = `interface {
	dummy zulu { description first; }
	dummy alpha { description second; }
	dummy mike { description third; }
}
`

// TestEditorLoadRecordsEntryOrder reads the recorded keys, not printed text, so
// a printer cannot hide a load that creates entries in map order. Both modes
// retain existing entry positions and append new entries in input order.
func TestEditorLoadRecordsEntryOrder(t *testing.T) {
	for _, session := range []bool{false, true} {
		for _, replace := range []bool{false, true} {
			for _, form := range []string{"hierarchical", "set", "relative"} {
				name := "file/merge/" + form
				if session {
					name = "session/merge/" + form
				}
				if replace {
					name += "/replace"
				}
				t.Run(name, func(t *testing.T) {
					ed, configPath := newListOrderEditor(t, session, `interface {
						dummy zulu { description original; }
						dummy obsolete { description retained-by-merge; }
					}`)
					body := `dummy mike { description third; }
						dummy alpha { description second; }
						dummy bravo { description fourth; }
						dummy zulu { description updated; }`
					input := "interface { " + body + " }"
					var path []string
					if form == "relative" {
						path = []string{"interface"}
						input = body
					}
					if form == "set" {
						input = "set interface dummy mike description third\n" +
							"set interface dummy alpha description second\n" +
							"set interface dummy bravo description fourth\n" +
							"set interface dummy zulu description updated\n"
					}
					loaded, err := ed.ParseLoad(input, path)
					if err != nil {
						t.Fatal(err)
					}
					if replace {
						err = ed.LoadReplace(path, loaded)
					} else {
						err = ed.LoadMerge(path, loaded)
					}
					if err != nil {
						t.Fatal(err)
					}
					want := []string{"zulu", "obsolete", "mike", "alpha", "bravo"}
					if replace {
						want = []string{"zulu", "mike", "alpha", "bravo"}
					}
					requireEditorListOrder(t, ed.tree, want)
					zulu := ed.tree.GetContainer("interface").GetList("dummy")["zulu"]
					if got, _ := zulu.Get("description"); got != "updated" {
						t.Fatalf("loaded description = %q, want updated", got)
					}
					commitListOrderEditor(t, ed)
					reopened := reopenListOrderEditor(t, ed, configPath, session)
					requireEditorListOrder(t, reopened.tree, want)
				})
			}
		}
	}
}

// TestSessionTypedEntriesCommitRecordedOrder creates enough entries that a
// coincidentally matching map iteration cannot credibly hide an unordered replay.
// The candidate must retain typed order, and a fresh editor must read that same
// order from the committed file rather than from the original editor's cache.
func TestSessionTypedEntriesCommitRecordedOrder(t *testing.T) {
	ed, path := newListOrderEditor(t, true, "interface { dummy existing { description baseline; } }")
	want := []string{"existing", "zulu", "alpha", "mike", "bravo", "yankee", "charlie", "xray", "delta", "whiskey", "echo"}
	for _, key := range want[1:] {
		if err := ed.SetValue([]string{"interface", "dummy", key}, "description", key); err != nil {
			t.Fatal(err)
		}
	}
	requireEditorListOrder(t, ed.tree, want)
	commitListOrderEditor(t, ed)
	reopened := reopenListOrderEditor(t, ed, path, true)
	requireEditorListOrder(t, reopened.tree, want)
	for _, key := range want[1:] {
		if got, _ := reopened.tree.GetContainer("interface").GetList("dummy")[key].Get("description"); got != key {
			t.Fatalf("description of %s = %q, want %q", key, got, key)
		}
	}
}

// TestSessionTypedEntriesReplayOrder covers explicit draft save and a partial
// discard's view rebuild, then the candidate-commit path used by the daemon.
func TestSessionTypedEntriesReplayOrder(t *testing.T) {
	for _, action := range []string{"save", "discard"} {
		t.Run(action, func(t *testing.T) {
			ed, _ := newListOrderEditor(t, true, "interface { dummy existing { description baseline; } }")
			want := []string{"existing", "zulu", "alpha", "mike", "bravo", "yankee", "charlie", "xray", "delta", "whiskey", "echo"}
			for _, key := range want[1:] {
				if err := ed.SetValue([]string{"interface", "dummy", key}, "description", key); err != nil {
					t.Fatal(err)
				}
			}
			if action == "save" {
				if err := ed.SaveDraft(); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := ed.SetValue([]string{"interface", "dummy", "existing"}, "description", "trial"); err != nil {
					t.Fatal(err)
				}
				if err := ed.DiscardSessionPath([]string{"interface", "dummy", "existing", "description"}); err != nil {
					t.Fatal(err)
				}
				if got, _ := ed.tree.GetContainer("interface").GetList("dummy")["existing"].Get("description"); got != "baseline" {
					t.Fatalf("discarded description = %q, want baseline", got)
				}
			}
			requireEditorListOrder(t, ed.tree, want)
			candidate := creationReviewCommit(t, ed, true)
			requireEditorListOrder(t, candidate, want)
		})
	}
}

// TestSessionCopyNestedEntriesKeepsOrder records pending child entries before a
// copy, then checks both source and snapshot through direct and candidate commit.
func TestSessionCopyNestedEntriesKeepsOrder(t *testing.T) {
	for _, candidate := range []bool{false, true} {
		name := "direct"
		if candidate {
			name = "candidate"
		}
		t.Run(name, func(t *testing.T) {
			ed, _ := newListOrderEditor(t, true, editorListOrderConfig)
			want := []string{"9", "1", "7", "2", "8", "3", "6", "4", "5", "0"}
			for _, key := range want {
				if err := ed.SetValue([]string{"interface", "dummy", "zulu", "unit", key}, "description", key); err != nil {
					t.Fatal(err)
				}
			}
			if err := ed.CopyListEntry([]string{"interface"}, "dummy", "zulu", []string{"yankee"}); err != nil {
				t.Fatal(err)
			}
			for _, tree := range []*config.Tree{ed.tree, creationReviewCommit(t, ed, candidate)} {
				requireEditorListOrder(t, tree, []string{"zulu", "yankee", "alpha", "mike"})
				for _, parent := range []string{"zulu", "yankee"} {
					units := tree.GetContainer("interface").GetList("dummy")[parent].GetListOrdered("unit")
					got := make([]string, 0, len(units))
					for _, entry := range units {
						got = append(got, entry.Key)
						if value, _ := entry.Value.Get("description"); value != entry.Key {
							t.Fatalf("%s unit %s description = %q", parent, entry.Key, value)
						}
					}
					if !slices.Equal(got, want) {
						t.Fatalf("%s child order = %v, want %v", parent, got, want)
					}
				}
			}
		})
	}
}

// TestSessionCreatedEntryCopyKeepsOrder checks that replay of explicit creation
// operations retains copy adjacency, not only the immediately edited candidate.
func TestSessionCreatedEntryCopyKeepsOrder(t *testing.T) {
	for _, candidate := range []bool{false, true} {
		name := "direct"
		if candidate {
			name = "candidate"
		}
		t.Run(name, func(t *testing.T) {
			ed, _ := newListOrderEditor(t, true, "interface {}")
			for _, key := range []string{"zulu", "alpha", "mike"} {
				path := []string{"interface", "dummy", key}
				if err := ed.CreateEntry(path); err != nil {
					t.Fatal(err)
				}
				if err := ed.SetValue(path, "description", key); err != nil {
					t.Fatal(err)
				}
			}
			if err := ed.CopyListEntry([]string{"interface"}, "dummy", "zulu", []string{"yankee"}); err != nil {
				t.Fatal(err)
			}
			want := []string{"zulu", "yankee", "alpha", "mike"}
			requireEditorListOrder(t, ed.tree, want)
			committed := creationReviewCommit(t, ed, candidate)
			requireEditorListOrder(t, committed, want)
			if got, _ := committed.GetContainer("interface").GetList("dummy")["yankee"].Get("description"); got != "zulu" {
				t.Fatalf("copied description = %q, want zulu", got)
			}
		})
	}
}

// TestSessionCreatedEntryRenameKeepsOrder checks that lowering a new entry's
// rename to its final creation address leaves that creation in the same slot.
func TestSessionCreatedEntryRenameKeepsOrder(t *testing.T) {
	for _, saved := range []bool{false, true} {
		name := "unsaved"
		if saved {
			name = "saved"
		}
		t.Run(name, func(t *testing.T) {
			ed, _ := newListOrderEditor(t, true, "interface {}")
			for _, key := range []string{"zulu", "alpha", "mike"} {
				path := []string{"interface", "dummy", key}
				if err := ed.CreateEntry(path); err != nil {
					t.Fatal(err)
				}
				if err := ed.SetValue(path, "description", key); err != nil {
					t.Fatal(err)
				}
			}
			if saved {
				if err := ed.SaveDraft(); err != nil {
					t.Fatal(err)
				}
			}
			if err := ed.RenameListEntry([]string{"interface"}, "dummy", "alpha", []string{"bravo"}); err != nil {
				t.Fatal(err)
			}
			want := []string{"zulu", "bravo", "mike"}
			requireEditorListOrder(t, ed.tree, want)
			committed := creationReviewCommit(t, ed, false)
			requireEditorListOrder(t, committed, want)
			if got, _ := committed.GetContainer("interface").GetList("dummy")["bravo"].Get("description"); got != "alpha" {
				t.Fatalf("renamed description = %q, want alpha", got)
			}
		})
	}
}

// TestSessionCreatedEntrySavedRenameDraftOrder checks the materialized draft
// itself: a later commit must not be the first operation to restore its order.
func TestSessionCreatedEntrySavedRenameDraftOrder(t *testing.T) {
	ed, _ := newListOrderEditor(t, true, "interface {}")
	for _, key := range []string{"zulu", "alpha", "mike"} {
		path := []string{"interface", "dummy", key}
		if err := ed.CreateEntry(path); err != nil {
			t.Fatal(err)
		}
		if err := ed.SetValue(path, "description", key); err != nil {
			t.Fatal(err)
		}
	}
	if err := ed.SaveDraft(); err != nil {
		t.Fatal(err)
	}
	if err := ed.RenameListEntry([]string{"interface"}, "dummy", "alpha", []string{"bravo"}); err != nil {
		t.Fatal(err)
	}
	if err := ed.SaveDraft(); err != nil {
		t.Fatal(err)
	}
	requireEditorListOrder(t, ed.tree, []string{"zulu", "bravo", "mike"})
}

// TestSessionCreatedEntrySavedCopyDraftOrder checks copy adjacency when replay
// starts from a draft that already materialized all of the original siblings.
func TestSessionCreatedEntrySavedCopyDraftOrder(t *testing.T) {
	ed, _ := newListOrderEditor(t, true, "interface {}")
	for _, key := range []string{"zulu", "alpha", "mike"} {
		path := []string{"interface", "dummy", key}
		if err := ed.CreateEntry(path); err != nil {
			t.Fatal(err)
		}
		if err := ed.SetValue(path, "description", key); err != nil {
			t.Fatal(err)
		}
	}
	if err := ed.SaveDraft(); err != nil {
		t.Fatal(err)
	}
	if err := ed.CopyListEntry([]string{"interface"}, "dummy", "zulu", []string{"yankee"}); err != nil {
		t.Fatal(err)
	}
	if err := ed.SaveDraft(); err != nil {
		t.Fatal(err)
	}
	requireEditorListOrder(t, ed.tree, []string{"zulu", "yankee", "alpha", "mike"})
}

// TestSessionCreatedEntrySavedMoveChainDraftOrder rebases placement destinations
// through later renames, preserving multiple copies' order and copy-time values.
func TestSessionCreatedEntrySavedMoveChainDraftOrder(t *testing.T) {
	ed, _ := newListOrderEditor(t, true, "interface {}")
	for _, key := range []string{"zulu", "alpha", "mike"} {
		path := []string{"interface", "dummy", key}
		if err := ed.CreateEntry(path); err != nil {
			t.Fatal(err)
		}
		if err := ed.SetValue(path, "description", key); err != nil {
			t.Fatal(err)
		}
	}
	if err := ed.SaveDraft(); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"yankee", "xray"} {
		if err := ed.CopyListEntry([]string{"interface"}, "dummy", "zulu", []string{key}); err != nil {
			t.Fatal(err)
		}
	}
	if err := ed.RenameListEntry([]string{"interface"}, "dummy", "yankee", []string{"bravo"}); err != nil {
		t.Fatal(err)
	}
	if err := ed.RenameListEntry([]string{"interface"}, "dummy", "zulu", []string{"november"}); err != nil {
		t.Fatal(err)
	}
	if err := ed.SetValue([]string{"interface", "dummy", "november"}, "description", "changed"); err != nil {
		t.Fatal(err)
	}
	want := []string{"november", "xray", "bravo", "alpha", "mike"}
	for range 2 {
		if err := ed.SaveDraft(); err != nil {
			t.Fatal(err)
		}
		requireEditorListOrder(t, ed.tree, want)
	}
	committed := creationReviewCommit(t, ed, false)
	requireEditorListOrder(t, committed, want)
	for _, key := range []string{"xray", "bravo"} {
		if got, _ := committed.GetContainer("interface").GetList("dummy")[key].Get("description"); got != "zulu" {
			t.Fatalf("%s copy-time description = %q, want zulu", key, got)
		}
	}
}

// TestSessionCreatedEntrySavedMovesPreserveOtherOwner keeps another user's
// independently saved entries, their relative order, values and ownership while
// positioning this session's copied and renamed creation destinations.
func TestSessionCreatedEntrySavedMovesPreserveOtherOwner(t *testing.T) {
	ed, _ := newListOrderEditor(t, true, "interface { dummy existing { description baseline; } }")
	for _, key := range []string{"zulu", "alpha", "mike"} {
		path := []string{"interface", "dummy", key}
		if err := ed.CreateEntry(path); err != nil {
			t.Fatal(err)
		}
		if err := ed.SetValue(path, "description", key); err != nil {
			t.Fatal(err)
		}
	}
	if err := ed.SaveDraft(); err != nil {
		t.Fatal(err)
	}
	other := creationReviewOther(t, ed)
	for _, key := range []string{"existing", "foreign"} {
		if err := other.SetValue([]string{"interface", "dummy", key}, "description", "alice-owned"); err != nil {
			t.Fatal(err)
		}
	}
	if err := other.SaveDraft(); err != nil {
		t.Fatal(err)
	}
	before := other.meta.SessionEntries(other.schema, other.session.ID)
	if len(before) != 2 {
		t.Fatalf("other owner's setup metadata = %v, want two entries", before)
	}
	if err := ed.CopyListEntry([]string{"interface"}, "dummy", "zulu", []string{"yankee"}); err != nil {
		t.Fatal(err)
	}
	if err := ed.RenameListEntry([]string{"interface"}, "dummy", "alpha", []string{"bravo"}); err != nil {
		t.Fatal(err)
	}
	if err := ed.SaveDraft(); err != nil {
		t.Fatal(err)
	}
	requireEditorListOrder(t, ed.tree, []string{"existing", "zulu", "yankee", "bravo", "mike", "foreign"})
	for _, key := range []string{"existing", "foreign"} {
		if got, _ := ed.tree.GetContainer("interface").GetList("dummy")[key].Get("description"); got != "alice-owned" {
			t.Fatalf("other owner's %s payload changed to %q", key, got)
		}
	}
	after := ed.meta.SessionEntries(ed.schema, other.session.ID)
	if len(after) != len(before) {
		t.Fatalf("other owner's metadata = %v, want %v", after, before)
	}
	for _, entry := range before {
		found := slices.ContainsFunc(after, func(candidate config.SessionEntry) bool {
			return slices.Equal(candidate.Path, entry.Path) && candidate.Entry == entry.Entry
		})
		if !found {
			t.Fatalf("other owner's metadata changed: missing %+v", entry)
		}
	}
}

// TestSessionCreatedEntryReusesDeletedDestination preserves chronological
// deletion barriers when a copy or rename reuses a previously deleted key.
// Empty entries ensure later leaf replay cannot disguise a lost creation.
func TestSessionCreatedEntryReusesDeletedDestination(t *testing.T) {
	for _, operation := range []string{"copy", "rename"} {
		for _, mode := range []string{"save", "direct", "candidate"} {
			for _, saved := range []bool{false, true} {
				name := operation + "/" + mode + "/unsaved"
				if saved {
					name = operation + "/" + mode + "/saved"
				}
				t.Run(name, func(t *testing.T) {
					ed, _ := newListOrderEditor(t, true, "interface {}")
					for _, key := range []string{"a", "b", "c"} {
						if err := ed.CreateEntry([]string{"interface", "dummy", key}); err != nil {
							t.Fatal(err)
						}
					}
					if saved {
						if err := ed.SaveDraft(); err != nil {
							t.Fatal(err)
						}
					}
					if err := ed.DeleteByPath([]string{"interface", "dummy", "b"}); err != nil {
						t.Fatal(err)
					}
					want := []string{"a", "b", "c"}
					if operation == "copy" {
						if err := ed.CopyListEntry([]string{"interface"}, "dummy", "a", []string{"b"}); err != nil {
							t.Fatal(err)
						}
					} else {
						if err := ed.RenameListEntry([]string{"interface"}, "dummy", "a", []string{"b"}); err != nil {
							t.Fatal(err)
						}
						want = []string{"b", "c"}
					}
					requireEditorListOrder(t, ed.tree, want)
					if mode == "save" {
						if err := ed.SaveDraft(); err != nil {
							t.Fatal(err)
						}
						requireEditorListOrder(t, ed.tree, want)
						return
					}
					committed := creationReviewCommit(t, ed, mode == "candidate")
					requireEditorListOrder(t, committed, want)
				})
			}
		}
	}
}

// TestEditorListOrderLifecycle checks copy adjacency and rename position before
// printing, then crosses commit storage, a fresh editor and a rollback archive.
// The in-memory assertions isolate producer order from serializer regressions.
func TestEditorListOrderLifecycle(t *testing.T) {
	for _, session := range []bool{false, true} {
		name := "file"
		if session {
			name = "session"
		}
		t.Run(name, func(t *testing.T) {
			ed, path := newListOrderEditor(t, session, editorListOrderConfig)
			requireEditorListOrder(t, ed.tree, []string{"zulu", "alpha", "mike"})
			if err := ed.CopyListEntry([]string{"interface"}, "dummy", "zulu", []string{"yankee"}); err != nil {
				t.Fatal(err)
			}
			requireEditorListOrder(t, ed.tree, []string{"zulu", "yankee", "alpha", "mike"})
			if err := ed.RenameListEntry([]string{"interface"}, "dummy", "alpha", []string{"bravo"}); err != nil {
				t.Fatal(err)
			}
			requireEditorListOrder(t, ed.tree, []string{"zulu", "yankee", "bravo", "mike"})
			commitListOrderEditor(t, ed)
			reopened := reopenListOrderEditor(t, ed, path, session)
			requireEditorListOrder(t, reopened.tree, []string{"zulu", "yankee", "bravo", "mike"})
			backups, err := reopened.ListBackups()
			if err != nil {
				t.Fatal(err)
			}
			if len(backups) == 0 {
				t.Fatal("commit did not record a rollback revision")
			}
			if err := reopened.Rollback(backups[0].Path); err != nil {
				t.Fatal(err)
			}
			requireEditorListOrder(t, reopened.tree, []string{"zulu", "alpha", "mike"})
			restored := reopenListOrderEditor(t, reopened, path, session)
			requireEditorListOrder(t, restored.tree, []string{"zulu", "alpha", "mike"})
		})
	}
}

// TestEditorReorderOnlyCommitRecordsOrder proves AC-7's storage half without
// consulting the diff. Removing and restoring identical content changes only
// the list's recorded order; commit and a fresh load must keep that order.
func TestEditorReorderOnlyCommitRecordsOrder(t *testing.T) {
	for _, session := range []bool{false, true} {
		name := "file"
		if session {
			name = "session"
		}
		t.Run(name, func(t *testing.T) {
			ed, path := newListOrderEditor(t, session, editorListOrderConfig)
			if err := ed.DeleteByPath([]string{"interface", "dummy", "zulu"}); err != nil {
				t.Fatal(err)
			}
			if err := ed.SetValue([]string{"interface", "dummy", "zulu"}, "description", "first"); err != nil {
				t.Fatal(err)
			}
			requireEditorListOrder(t, ed.tree, []string{"alpha", "mike", "zulu"})
			commitListOrderEditor(t, ed)
			reopened := reopenListOrderEditor(t, ed, path, session)
			requireEditorListOrder(t, reopened.tree, []string{"alpha", "mike", "zulu"})
			if got, _ := reopened.tree.GetContainer("interface").GetList("dummy")["zulu"].Get("description"); got != "first" {
				t.Fatalf("reordered entry description = %q, want first", got)
			}
		})
	}
}

// listOrderStep is one edit of the list of dummy interfaces.
type listOrderStep struct {
	verb, key string
	to        string // The new name of a copy or a rename.
}

func (s listOrderStep) String() string { return strings.TrimSpace(s.verb + " " + s.key + " " + s.to) }

// apply types s into ed. The description of an entry is the name it was made with.
func (s listOrderStep) apply(ed *Editor) error {
	parent, path := []string{"interface"}, []string{"interface", "dummy", s.key}
	switch s.verb {
	case "set":
		return ed.SetValue(path, "description", s.key)
	case "create":
		return ed.CreateEntry(path)
	case "load":
		loaded, err := ed.ParseLoad("set interface dummy "+s.key+" description "+s.key+"\n", nil)
		if err != nil {
			return err
		}
		return ed.LoadMerge(nil, loaded)
	case "delete":
		return ed.DeleteByPath(path)
	case "copy":
		return ed.CopyListEntry(parent, "dummy", s.key, []string{s.to})
	case "rename":
		return ed.RenameListEntry(parent, "dummy", s.key, []string{s.to})
	}
	return errors.New("unknown step " + s.verb)
}

// listOrderSteps reads steps written as "copy a to b, set c".
func listOrderSteps(text string) []listOrderStep {
	var steps []listOrderStep
	for part := range strings.SplitSeq(text, ", ") {
		words := strings.Fields(part)
		step := listOrderStep{verb: words[0], key: words[1]}
		if len(words) == 4 {
			step.to = words[3]
		}
		steps = append(steps, step)
	}
	return steps
}

const listOrderTwoConfig = "interface { dummy a { description a; } dummy b { description b; } }"

// openListOrderSession opens a session of thomas in the terminal, or in the browser,
// whose editor shows no colleague.
func openListOrderSession(t *testing.T, content string, browser bool) *Editor {
	t.Helper()
	if !browser {
		ed, _ := newListOrderEditor(t, true, content)
		return ed
	}
	path := writeTestConfig(t, content)
	ed, err := NewIsolatedEditorWithStorage(newTestTreeStore(t, path), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ed.Close() }) //nolint:errcheck,gosec // Best effort cleanup.
	ed.SetSession(NewEditSession("thomas", "web"))
	if err := ed.ResumeSession(); err != nil {
		t.Fatal(err)
	}
	return ed
}

func listOrderOf(ed *Editor, tree *config.Tree) []string {
	return insertOrder(tree, ed.schema, "interface", "dummy")
}

// requireListOrderKept runs steps, and requires the order of the screen in the draft
// of two saves and in the commit. want is that order, or nil when the screen says it.
func requireListOrderKept(t *testing.T, steps []listOrderStep, want []string, saves int, browser, candidate bool) {
	t.Helper()
	ed := openListOrderSession(t, listOrderTwoConfig, browser)
	for _, step := range steps {
		if err := step.apply(ed); err != nil {
			t.Fatalf("%v: %s: %v", steps, step, err)
		}
	}
	shown := listOrderOf(ed, ed.tree)
	if want != nil && !slices.Equal(shown, want) {
		t.Fatalf("%v: the screen shows %v, want %v", steps, shown, want)
	}
	for range saves {
		if err := ed.SaveDraft(); err != nil {
			t.Fatalf("%v: %v", steps, err)
		}
		if got := listOrderOf(ed, draftMarkerSaved(t, ed)); !slices.Equal(got, shown) {
			t.Fatalf("%v: the draft has %v, the screen showed %v", steps, got, shown)
		}
	}
	if got := listOrderOf(ed, creationReviewCommit(t, ed, candidate)); !slices.Equal(got, shown) {
		t.Fatalf("%v: the commit has %v, the screen showed %v", steps, got, shown)
	}
}

// TestSessionSetThenCopyKeepsOrder makes entries with settings and with operations
// in turns, in a list where nothing was moved.
//
// VALIDATES: the committed order is the one of the screen and of the draft, on both
// commit paths, saved or not, in the terminal and in the browser.
// PREVENTS: a firewall term that `set` made behind one that was copied, created or
// loaded after it, with no question.
func TestSessionSetThenCopyKeepsOrder(t *testing.T) {
	for _, tc := range []struct {
		steps string
		want  []string
	}{
		{"set block, set allow, copy allow to allow2", []string{"a", "b", "block", "allow", "allow2"}},
		{"set block, create allow", []string{"a", "b", "block", "allow"}},
		{"set block, load allow", []string{"a", "b", "block", "allow"}},
		{"set block, create allow, set allow", []string{"a", "b", "block", "allow"}},
		{"set block, set allow, rename allow to permit", []string{"a", "b", "block", "permit"}},
		{"set block, copy a to a2, create allow", []string{"a", "a2", "b", "block", "allow"}},
		{"set block, delete a, create a, set allow", []string{"b", "block", "a", "allow"}},
		{"set block, delete a, set a, copy a to a2", []string{"b", "block", "a", "a2"}},
		{"create block, copy a to a2, copy a to a3", []string{"a", "a3", "a2", "b", "block"}},
		{"create block, copy a to a2, rename a to c", []string{"c", "a2", "b", "block"}},
		{"delete a, create a, copy a to a2", []string{"b", "a", "a2"}},
	} {
		for saves, saved := range []string{"typed", "saved", "saved again"} {
			for name, browser := range map[string]bool{"terminal": false, "browser": true} {
				for path, candidate := range map[string]bool{"direct": false, "candidate": true} {
					t.Run(tc.steps+"/"+saved+"/"+name+"/"+path, func(t *testing.T) {
						requireListOrderKept(t, listOrderSteps(tc.steps), tc.want, saves, browser, candidate)
					})
				}
			}
		}
	}
}

// TestSessionProgramsKeepOrder runs seeded programs of edits in a list where nothing
// was moved.
//
// VALIDATES: for any program of one session the committed order is the one that its
// own save shows, which is the one of the screen.
// PREVENTS: an order that only the programs somebody thought of keep.
func TestSessionProgramsKeepOrder(t *testing.T) {
	r := rand.New(rand.NewSource(3)) //nolint:gosec // Deterministic test programs, not security.
	const programs = 60
	for number := range programs {
		there, gone := []string{"a", "b"}, []string{}
		var steps []listOrderStep
		for made := range 2 + r.Intn(6) {
			fresh := "n" + strconv.Itoa(made)
			step := listOrderStep{verb: []string{"set", "create", "load", "copy", "rename", "delete", "remake"}[r.Intn(7)], key: fresh}
			switch step.verb {
			case "copy", "rename", "delete":
				if len(there) == 0 {
					step.verb = "set"
					break
				}
				step.key = there[r.Intn(len(there))]
				if step.verb != "delete" {
					step.to = fresh
				}
			case "remake":
				step.verb = []string{"set", "create"}[r.Intn(2)]
				if len(gone) != 0 {
					step.key = gone[r.Intn(len(gone))]
				}
			}
			named := func(key string) bool { return key == step.key }
			if step.verb == "delete" || step.verb == "rename" {
				there, gone = slices.DeleteFunc(there, named), append(gone, step.key)
			} else if step.verb != "copy" {
				there, gone = append(there, step.key), slices.DeleteFunc(gone, named)
			}
			if step.to != "" {
				there = append(there, step.to)
			}
			steps = append(steps, step)
		}
		t.Run(strconv.Itoa(number), func(t *testing.T) {
			requireListOrderKept(t, steps, nil, number%3, number%2 == 0, number%4 < 2)
		})
	}
}

// TestSessionOrderBesideColleague commits new entries while a colleague has a saved
// deletion or a saved move in the list, or committed an entry meanwhile.
//
// VALIDATES: the new entries keep the order of the screen, behind every committed
// entry. What the colleague did not commit changes nothing in the commit. The draft
// has them behind an entry that was committed meanwhile, as the commit does.
// PREVENTS: a new entry in front of a committed one, because the view does not show
// that one, or shows it elsewhere.
func TestSessionOrderBesideColleague(t *testing.T) {
	colleague := func(t *testing.T, ed *Editor, edit func(other *Editor) error) {
		t.Helper()
		other := creationReviewOther(t, ed)
		if err := edit(other); err != nil {
			t.Fatal(err)
		}
		if err := other.SaveDraft(); err != nil {
			t.Fatal(err)
		}
	}
	for name, tc := range map[string]struct {
		theirs       func(t *testing.T, ed *Editor)
		draft, final []string
	}{
		"a saved deletion": {func(t *testing.T, ed *Editor) {
			t.Helper()
			colleague(t, ed, listOrderStep{verb: "delete", key: "b"}.apply)
		}, []string{"a", "block", "allow", "allow2"}, []string{"a", "b", "block", "allow", "allow2"}},
		"a saved move": {func(t *testing.T, ed *Editor) {
			t.Helper()
			colleague(t, ed, func(other *Editor) error {
				return other.InsertListEntry([]string{"interface"}, "dummy", "b", config.InsertBefore, "a")
			})
		}, []string{"b", "a", "block", "allow", "allow2"}, []string{"a", "b", "block", "allow", "allow2"}},
		"a committed entry": {func(t *testing.T, ed *Editor) {
			t.Helper()
			other := creationReviewOther(t, ed)
			if err := (listOrderStep{verb: "set", key: "c"}).apply(other); err != nil {
				t.Fatal(err)
			}
			creationReviewCommit(t, other, false)
		}, []string{"a", "b", "c", "block", "allow", "allow2"}, []string{"a", "b", "c", "block", "allow", "allow2"}},
	} {
		for path, candidate := range map[string]bool{"direct": false, "candidate": true} {
			t.Run(name+"/"+path, func(t *testing.T) {
				ed := openListOrderSession(t, listOrderTwoConfig, false)
				for _, step := range listOrderSteps("set block, set allow, copy allow to allow2") {
					if err := step.apply(ed); err != nil {
						t.Fatal(err)
					}
				}
				tc.theirs(t, ed)
				if err := ed.SaveDraft(); err != nil {
					t.Fatal(err)
				}
				if got := listOrderOf(ed, draftMarkerSaved(t, ed)); !slices.Equal(got, tc.draft) {
					t.Fatalf("the draft has %v, want %v", got, tc.draft)
				}
				if got := listOrderOf(ed, creationReviewCommit(t, ed, candidate)); !slices.Equal(got, tc.final) {
					t.Fatalf("the commit has %v, want %v", got, tc.final)
				}
			})
		}
	}
}

// TestCopyOfColleaguesEntryKeepsOrder copies an entry that is only a colleague's
// saved setting, and does not edit the copy.
//
// VALIDATES: the draft and the view keep the copy directly behind its source after
// each save of either user, also for a copy of the copy and a copy that is renamed. A
// copy of a committed entry stays in front of the colleague's. Both commits give that
// order.
// PREVENTS: a copy taken for an entry that somebody committed meanwhile, which puts it
// in front of the entry it was copied from.
func TestCopyOfColleaguesEntryKeepsOrder(t *testing.T) {
	for _, tc := range []struct {
		theirs, mine string
		want         []string
	}{
		{"set block", "copy block to block2", []string{"a", "b", "block", "block2"}},
		{"set block, set other", "copy block to block2", []string{"a", "b", "block", "block2", "other"}},
		{"create block, set other", "copy block to block2", []string{"a", "b", "block", "block2", "other"}},
		{"set block", "copy block to block2, copy block2 to block3", []string{"a", "b", "block", "block2", "block3"}},
		{"set block, set other", "copy block to block2, rename block2 to block9", []string{"a", "b", "block", "block9", "other"}},
		{"set block, set other", "copy block to block2, set mine", []string{"a", "b", "block", "block2", "other", "mine"}},
		{"set block", "copy b to b2", []string{"a", "b", "b2", "block"}},
	} {
		for path, candidate := range map[string]bool{"direct": false, "candidate": true} {
			t.Run(tc.theirs+"/"+tc.mine+"/"+path, func(t *testing.T) {
				ed, _ := newListOrderEditor(t, true, listOrderTwoConfig)
				other := creationReviewOther(t, ed)
				run := func(ed *Editor, steps string) {
					t.Helper()
					for _, step := range listOrderSteps(steps) {
						if err := step.apply(ed); err != nil {
							t.Fatalf("%s: %v", step, err)
						}
					}
				}
				run(other, tc.theirs)
				if err := other.SaveDraft(); err != nil {
					t.Fatal(err)
				}
				if !ed.LoadDraft() {
					t.Fatal("the draft of the colleague is not shown")
				}
				run(ed, tc.mine)
				if got := listOrderOf(ed, ed.tree); !slices.Equal(got, tc.want) {
					t.Fatalf("the screen shows %v, want %v", got, tc.want)
				}
				for i, saving := range []*Editor{ed, ed, other, ed} {
					if err := saving.SaveDraft(); err != nil {
						t.Fatal(err)
					}
					if got := listOrderOf(ed, draftMarkerSaved(t, ed)); !slices.Equal(got, tc.want) {
						t.Fatalf("the draft after save %d has %v, want %v", i+1, got, tc.want)
					}
					if got := listOrderOf(ed, ed.tree); !slices.Equal(got, tc.want) {
						t.Fatalf("the view after save %d shows %v, want %v", i+1, got, tc.want)
					}
				}
				creationReviewCommit(t, other, false)
				if got := listOrderOf(ed, creationReviewCommit(t, ed, candidate)); !slices.Equal(got, tc.want) {
					t.Fatalf("the commits give %v, want %v", got, tc.want)
				}
			})
		}
	}
}

// TestCopiesOfOneColleaguesEntryKeepItsContent copies an entry that a colleague saved
// and did not commit, more than once.
//
// VALIDATES: every copy holds what the entry holds: on the screen, in the draft after
// each save, and in the configuration once both have committed.
// PREVENTS: the first copy counting as a change of this session to the entry, which
// made the draft build all copies from this session's own settings: from nothing.
func TestCopiesOfOneColleaguesEntryKeepItsContent(t *testing.T) {
	for _, mine := range []string{
		"copy block to block2, copy block to block3",
		"copy block to block2, copy block to block3, rename block3 to block9",
	} {
		for path, candidate := range map[string]bool{"direct": false, "candidate": true} {
			t.Run(mine+"/"+path, func(t *testing.T) {
				ed, _ := newListOrderEditor(t, true, listOrderTwoConfig)
				other := creationReviewOther(t, ed)
				if err := (listOrderStep{verb: "set", key: "block"}).apply(other); err != nil {
					t.Fatal(err)
				}
				if err := other.SaveDraft(); err != nil {
					t.Fatal(err)
				}
				if !ed.LoadDraft() {
					t.Fatal("the draft of the colleague is not shown")
				}
				for _, step := range listOrderSteps(mine) {
					if err := step.apply(ed); err != nil {
						t.Fatalf("%s: %v", step, err)
					}
				}
				requireCopies := func(where string, tree *config.Tree) {
					t.Helper()
					entries := tree.GetContainer("interface").GetList("dummy")
					if len(entries) != 5 {
						t.Fatalf("%s holds %d entries, want a, b, block and its two copies", where, len(entries))
					}
					for name, entry := range entries {
						if !strings.HasPrefix(name, "block") {
							continue
						}
						if got, _ := entry.Get("description"); got != "block" {
							t.Errorf("%s: %s has description %q, want block", where, name, got)
						}
					}
				}
				requireCopies("the screen", ed.tree)
				for _, saving := range []*Editor{ed, ed, other} {
					if err := saving.SaveDraft(); err != nil {
						t.Fatal(err)
					}
					requireCopies("the draft", draftMarkerSaved(t, ed))
					requireCopies("the view", ed.tree)
				}
				creationReviewCommit(t, other, false)
				requireCopies("the configuration", creationReviewCommit(t, ed, candidate))
			})
		}
	}
}

// newListOrderEditor uses the same tree store for file and session paths.
func newListOrderEditor(t *testing.T, session bool, content string) (*Editor, string) {
	t.Helper()
	path := writeTestConfig(t, content)
	store := newTestTreeStore(t, path)
	var ed *Editor
	var err error
	if session {
		ed, err = NewEditorWithStorage(store, path)
	} else {
		ed, err = NewLooseFileEditor(store, path)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ed.Close() }) //nolint:errcheck,gosec // Best effort cleanup.
	if session {
		ed.SetSession(NewEditSession("thomas", "ssh"))
	}
	return ed, path
}

// reopenListOrderEditor reads persisted content rather than the candidate tree.
func reopenListOrderEditor(t *testing.T, ed *Editor, path string, session bool) *Editor {
	t.Helper()
	var reopened *Editor
	var err error
	if session {
		reopened, err = NewEditorWithStorage(ed.store, path)
	} else {
		reopened, err = NewLooseFileEditor(ed.store, path)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reopened.Close() }) //nolint:errcheck,gosec // Best effort cleanup.
	return reopened
}

// commitListOrderEditor uses the commit primitive belonging to the editor mode.
func commitListOrderEditor(t *testing.T, ed *Editor) {
	t.Helper()
	if ed.session == nil {
		if _, err := ed.Save(); err != nil {
			t.Fatal(err)
		}
		return
	}
	result, err := ed.CommitSession()
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Conflicts) != 0 {
		t.Fatalf("commit conflicts: %v", result.Conflicts)
	}
}

// requireEditorListOrder compares every recorded key and entry count.
func requireEditorListOrder(t *testing.T, tree *config.Tree, want []string) {
	t.Helper()
	interfaces := tree.GetContainer("interface")
	if interfaces == nil {
		t.Fatal("interface container missing")
	}
	entries := interfaces.GetListOrdered("dummy")
	got := make([]string, 0, len(entries))
	for _, entry := range entries {
		got = append(got, entry.Key)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("recorded entry order = %v, want %v", got, want)
	}
	if count := len(interfaces.GetList("dummy")); count != len(want) {
		t.Fatalf("entry count = %d, want %d", count, len(want))
	}
}
