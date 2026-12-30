// Related: serialize_set.go -- writes the settings of a change file and of the draft
// Related: setparser_meta.go -- reads them
// Related: draft_record.go -- SerializeDraft, which reads back what it is about to answer

package config

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/opererr"
)

// readbackSchema holds a flag in a container and in a list entry, a presence
// container, and a leaf that takes numbers alone.
func readbackSchema() *Schema {
	mode := Container(Field("level", Leaf(TypeString)))
	mode.Presence = true
	schema := NewSchema()
	schema.Define("box", Container(
		Field("flag", Leaf(TypeEmpty)),
		Field("mode", mode),
		Field("count", Leaf(TypeUint32)),
		Field("port", List(TypeString,
			Field("flag", Leaf(TypeEmpty)),
		)),
	))
	return schema
}

// VALIDATES: a flag, in a container or a list entry, and a presence container that
// one session set and that the tree lacks, beside the delete of another session,
// print as lines that the draft and the change file read back, with both owners.
// PREVENTS: `set <flag> true`, which no reader takes, so that one saved delete
// locks every account out of the draft, or an account out of its change file.
func TestDeletedFlagReadsBack(t *testing.T) {
	schema := readbackSchema()
	stamp := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	set := MetaEntry{User: "thomas", Source: "ssh", Time: stamp, Value: configTrue}
	for name, path := range map[string][]string{
		"flag": {"flag"}, "flag in a list entry": {"port", "a", "flag"}, "presence container": {"mode"},
	} {
		for account, user := range map[string]string{"a colleague": "marie", "another login": "thomas"} {
			t.Run(name+"/"+account, func(t *testing.T) {
				tree, meta := NewTree(), NewMetaTree()
				box, owners := tree.GetOrCreateContainer("box"), meta.GetOrCreateContainer("box")
				leaf := path[len(path)-1]
				if len(path) > 1 {
					box.AddListEntry(path[0], path[1], NewTree())
					owners = owners.GetOrCreateContainer(path[0]).GetOrCreateListEntry(path[1])
				}
				owners.SetEntry(leaf, set)
				want := []MetaEntry{set}
				if leaf != "mode" { // An operation deletes a container, not a line of a setting.
					gone := MetaEntry{User: user, Source: "ssh", Time: stamp.Add(time.Minute)}
					owners.SetEntry(leaf, gone)
					want = append(want, gone)
				}
				check := func(meta *MetaTree) {
					t.Helper()
					got := meta.GetContainer("box")
					require.NotNil(t, got)
					if len(path) > 1 {
						got = got.GetContainer(path[0]).GetListEntry(path[1])
						require.NotNil(t, got)
					}
					assert.Equal(t, want, got.GetAllEntries(leaf))
				}

				draft, err := SerializeDraft(tree, meta, &DraftRecord{}, schema)
				require.NoError(t, err)
				_, read, _, err := ParseDraft(draft, NewSetParser(schema))
				require.NoError(t, err, draft)
				check(read)

				changes := SerializeChangeFile(tree, meta, nil, schema)
				_, read, _, err = ParseCandidateChangeFile(changes, schema)
				require.NoError(t, err, changes)
				check(read)
			})
		}
	}
}

// VALIDATES: a previous value of any length, bare or in quotes, is read back whole.
// The user and the source of a line are still cut at their limit.
// PREVENTS: a cut previous value, which a commit takes for a committed value that
// somebody changed.
func TestPreviousValueOfAnyLength(t *testing.T) {
	schema := baseTestSchema()
	for _, length := range []int{maxMetaFieldLen - 1, maxMetaFieldLen, maxMetaFieldLen + 1, 100_000} {
		for _, previous := range []string{strings.Repeat("v", length), strings.Repeat("v", length-2) + " \""} {
			meta := NewMetaTree()
			meta.SetEntry("hostname", MetaEntry{User: "thomas", Source: "ssh", Previous: previous, Value: "b"})
			tree := NewTree()
			tree.Set("hostname", "b")
			_, read, _, err := ParseChangeFile(SerializeChangeFile(tree, meta, nil, schema), NewSetParser(schema))
			require.NoError(t, err)
			entries := read.GetAllEntries("hostname")
			require.Len(t, entries, 1)
			if entries[0].Previous != previous {
				t.Errorf("a previous value of %d bytes was read back as another one, of %d", length, len(entries[0].Previous))
			}
		}
	}

	name := strings.Repeat("n", maxMetaFieldLen)
	entry, _, err := extractMeta("#" + name + "n @" + name + "n set hostname a")
	require.NoError(t, err)
	assert.Equal(t, name, entry.User)
	assert.Equal(t, name, entry.Source)
}

// VALIDATES: a change file and a draft in which a long key replaces another, or
// deletes it, are read back with the key that was there. The encoding is random,
// so each is written many times.
// PREVENTS: a cut $9$ key, which does not decode, so that nobody can read the file.
func TestLongPreviousSecretReadsBack(t *testing.T) {
	schema := maskTestSchema()
	previous := strings.Repeat("old-key-", 25)
	for name, value := range map[string]string{"set": strings.Repeat("new-key-", 25), "delete": ""} {
		t.Run(name, func(t *testing.T) {
			for range 50 {
				tree, meta := NewTree(), NewMetaTree()
				alice := NewTree()
				if value != "" {
					alice.Set("api-secret", value)
				}
				tree.GetOrCreateContainer("system").GetOrCreateContainer("authentication").AddListEntry("user", "alice", alice)
				meta.GetOrCreateContainer("system").GetOrCreateContainer("authentication").
					GetOrCreateContainer("user").GetOrCreateListEntry("alice").
					SetEntry("api-secret", MetaEntry{User: "thomas", Source: "ssh", Previous: previous, Value: value})

				_, changes, _, err := ParseCandidateChangeFile(SerializeChangeFile(tree, meta, nil, schema), schema)
				require.NoError(t, err)
				draft, err := SerializeDraft(tree, meta, &DraftRecord{}, schema)
				require.NoError(t, err)
				_, saved, _, err := ParseDraft(draft, NewSetParser(schema))
				require.NoError(t, err)
				for _, read := range []*MetaTree{changes, saved} {
					entries := read.GetContainer("system").GetContainer("authentication").
						GetContainer("user").GetListEntry("alice").GetAllEntries("api-secret")
					require.Len(t, entries, 1)
					require.Equal(t, previous, entries[0].Previous)
				}
			}
		})
	}
}

// VALIDATES: a draft whose settings cannot be read back is refused and no text is
// answered. The refusal names the setting and the command that drops it, and never
// the value. The trees here hold values that no reader of a configuration makes, so
// the writer is right to print them and the reader to refuse them: no fix of
// either takes the case away.
// PREVENTS: a defect of the writer that a save stores, which locks every account
// out of the saved changes.
func TestSerializeDraftReadsItsSettingsBack(t *testing.T) {
	for name, leaf := range map[string]string{"a value on a flag": "flag", "a value of another type": "count"} {
		t.Run(name, func(t *testing.T) {
			tree, meta := NewTree(), NewMetaTree()
			tree.GetOrCreateContainer("box").Set(leaf, baseTestHidden)
			meta.GetOrCreateContainer("box").SetEntry(leaf, MetaEntry{User: "thomas", Source: "ssh", Value: baseTestHidden})
			content, err := SerializeDraft(tree, meta, &DraftRecord{}, readbackSchema())
			require.Error(t, err)
			assert.Empty(t, content)
			assert.NotContains(t, err.Error(), baseTestHidden)
			var refusal *opererr.Error
			require.ErrorAs(t, err, &refusal)
			assert.Contains(t, refusal.Problem(), "box "+leaf)
			assert.Equal(t, "discard box "+leaf, refusal.Fix())
		})
	}
}

// VALIDATES: an inserted member beside a member named `first` or `last` is read
// back as that insert, and the positions themselves still are.
// PREVENTS: a reference taken for the position, so that the word before it is
// inserted in place of the member.
func TestInsertMemberReferenceNamedAsPosition(t *testing.T) {
	schema := baseTestSchema()
	for _, op := range []StructuralOp{
		{NewKey: "red", Position: InsertBefore, OldKey: InsertLast},
		{NewKey: "red", Position: InsertAfter, OldKey: InsertFirst},
		{NewKey: InsertBefore, Position: InsertLast},
		{NewKey: InsertLast, Position: InsertFirst},
		{NewKey: InsertFirst, Position: InsertBefore, OldKey: InsertBefore},
	} {
		op.Type, op.User, op.Source, op.Time = StructuralOpInsertMember, "thomas", "ssh", mergeTestStamp()
		op.ParentPath, op.ListName = EditTokens{"interface", "dummy", "a"}, "tags"
		content := SerializeChangeFile(NewTree(), NewMetaTree(), []StructuralOp{op}, schema)
		_, _, ops, err := ParseChangeFile(content, NewSetParser(schema))
		require.NoError(t, err, content)
		assert.Equal(t, []StructuralOp{op}, ops, content)
	}
}
