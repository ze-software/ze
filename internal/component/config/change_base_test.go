// Related: change_base.go -- the ^ field that says what a line was typed against

package config

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	baseTestOwner = "#thomas @ssh %2026-12-27T10:00:00Z "
	// baseTestEmptyDigest is the SHA-256 of no bytes.
	baseTestEmptyDigest = "sha256:e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	// baseTestHidden stands for text that no refusal may repeat.
	baseTestHidden = "hunter2"
)

// baseTestSchema holds a list in a container, a list in that list, and a
// leaf-list, so a line can lie in no, one or two entries.
func baseTestSchema() *Schema {
	schema := NewSchema()
	schema.Define("interface", Container(
		Field("dummy", List(TypeString,
			Field("mtu", Leaf(TypeString)),
			Field("tags", &ValueOrArrayNode{Type: TypeString}),
			Field("unit", List(TypeString,
				Field("description", Leaf(TypeString)),
			)),
		)),
		Field("veth", List(TypeString,
			Field("mtu", Leaf(TypeString)),
		)),
	))
	schema.Define("hostname", Leaf(TypeString))
	return schema
}

// VALIDATES: the digest and the ^pending: list of an operation line are read
// strictly and printed back as they were, and a line without one still reads.
// PREVENTS: a base that is lost by a rewrite of the change file, and a damaged
// one that is read as "nothing recorded", so that no question is asked.
func TestChangeFileDeletionDigest(t *testing.T) {
	digest := DigestText([]byte("set hostname a\n"))
	schema := baseTestSchema()

	t.Run("round trip", func(t *testing.T) {
		lines := []string{
			"^" + digest.String() + " delete-entry interface dummy a",
			"^" + digest.String() + " delete-container interface",
			"^" + digest.String() + " delete-list interface dummy",
			"^" + digest.String() + " create-entry interface dummy a unit 0",
			"^" + digest.String() + " create-source interface dummy a",
			"^" + digest.String() + " insert-member interface dummy a tags red first",
			"^pending:interface/dummy create-entry interface dummy a unit 0",
			"^pending:interface/dummy insert-member interface dummy a tags red first",
			"delete-entry interface dummy a",
			"rename interface dummy a to b",
		}
		for _, line := range lines {
			content := baseTestOwner + line + "\n"
			tree, meta, ops, err := ParseChangeFile(content, NewSetParser(schema))
			require.NoError(t, err, line)
			require.Len(t, ops, 1, line)
			assert.Equal(t, strings.HasPrefix(line, "^"), !ops[0].Base.IsZero(), line)
			assert.Equal(t, content, SerializeChangeFile(tree, meta, ops, schema), line)
		}
	})

	t.Run("the kinds of base are told apart", func(t *testing.T) {
		content := baseTestOwner + "^" + digest.String() + " delete-entry interface dummy a\n" +
			baseTestOwner + "^pending:interface/dummy create-entry interface dummy a unit 0\n"
		_, _, ops, err := ParseChangeFile(content, NewSetParser(schema))
		require.NoError(t, err)
		require.Len(t, ops, 2)

		got, onText := ops[0].Base.Text()
		assert.True(t, onText)
		assert.Equal(t, digest, got)
		_, onPending := ops[0].Base.PendingList()
		assert.False(t, onPending)

		list, onPending := ops[1].Base.PendingList()
		assert.True(t, onPending)
		assert.Equal(t, "interface/dummy", list)
		_, onText = ops[1].Base.Text()
		assert.False(t, onText)
	})

	hexSum := strings.TrimPrefix(digest.String(), textDigestPrefix)
	refused := []struct {
		name string
		line string
	}{
		{"63 characters", "^sha256:" + hexSum[:63] + " delete-entry interface dummy a"},
		{"65 characters", "^sha256:" + hexSum + "0 delete-entry interface dummy a"},
		{"no characters", "^sha256: delete-entry interface dummy a"},
		{"upper case", "^sha256:" + strings.Repeat("A", 64) + " delete-entry interface dummy a"},
		{"not hex", "^sha256:" + strings.Repeat("g", 64) + " delete-entry interface dummy a"},
		{"secret in place of a digest", "^sha256:" + baseTestHidden + " delete-entry interface dummy a"},
		{"pending on a deletion", "^pending:interface/dummy delete-entry interface dummy a unit 0"},
		{"pending names no list", "^pending: create-entry interface dummy a"},
		{"pending names another list", "^pending:interface/veth create-entry interface dummy a"},
		{"pending names a container", "^pending:interface create-entry interface dummy a"},
		{"pending holds a key", "^pending:interface/dummy/a create-entry interface dummy a unit 0"},
		{"digest on a rename", "^" + digest.String() + " rename interface dummy a to b"},
		{"digest on a toggle", "^" + digest.String() + " deactivate-path interface dummy a"},
		{"digest on a member toggle", "^" + digest.String() + " deactivate-member interface dummy a tags red"},
		{"digest on a baseline line", "^" + digest.String() + " new-config"},
		{"digest and a previous value", "^" + digest.String() + " ^1500 delete-entry interface dummy a"},
		{"a previous value and a digest", "^1500 ^" + digest.String() + " delete-entry interface dummy a"},
	}
	for _, tt := range refused {
		t.Run("refused: "+tt.name, func(t *testing.T) {
			content := baseTestOwner + "rename interface dummy x to y\n" + baseTestOwner + tt.line + "\n"
			_, _, _, err := ParseChangeFile(content, NewSetParser(schema))
			require.Error(t, err)
			assert.Contains(t, err.Error(), "line 2:")
			assert.NotContains(t, err.Error(), baseTestHidden)
			assert.NotContains(t, err.Error(), hexSum[:63])
		})
	}
}

// VALIDATES: a setting line carries a base in the ^ field, in a change file and
// in the draft, and the line that is refused is named by its own number even
// below operation lines.
// PREVENTS: a setting whose base only one of the two readers checks.
func TestSettingLineBase(t *testing.T) {
	digest := DigestText([]byte("x"))
	schema := baseTestSchema()

	for _, line := range []string{
		"^" + digest.String() + " set interface dummy a mtu 1500",
		"^pending:interface/dummy set interface dummy a mtu 1500",
		"^pending:interface/dummy set interface dummy a tags red",
		"^pending:interface/dummy/unit set interface dummy a unit 0 description x",
		"^pending:interface/dummy set interface dummy a unit 0 description x",
	} {
		content := baseTestOwner + line + "\n"
		tree, meta, err := NewSetParser(schema).ParseWithMeta(content)
		require.NoError(t, err, line)
		assert.Equal(t, content, SerializeSetWithMeta(tree, meta, schema), line)
	}

	refused := []string{
		baseTestOwner + "^sha256:short set interface dummy a mtu 1500",
		baseTestOwner + "^pending:interface/veth set interface dummy a mtu 1500",
		baseTestOwner + "^pending:interface/dummy/unit set interface dummy a mtu 1500",
		baseTestOwner + "^pending:interface/dummy set hostname a",
		"^" + digest.String() + " set hostname a",
		"#thomas ^" + digest.String() + " set hostname a",
	}
	for _, line := range refused {
		_, _, err := NewSetParser(schema).ParseWithMeta("set hostname b\n" + line + "\n")
		require.Error(t, err, line)
		assert.Contains(t, err.Error(), "line 2:", line)

		content := baseTestOwner + "rename interface dummy x to y\n" + line + "\n"
		_, _, _, err = ParseChangeFile(content, NewSetParser(schema))
		require.Error(t, err, line)
		assert.Contains(t, err.Error(), "line 2:", line)
	}
}

// VALIDATES: a previous value that looks like a base is printed in quotes and
// read back as a previous value.
// PREVENTS: a setting whose old value starts with `sha256:` or `pending:`
// making the change file unreadable, or being read as typed against a text.
func TestPreviousValueThatLooksLikeABase(t *testing.T) {
	for _, previous := range []string{
		baseTestEmptyDigest, "sha256:short", "sha256:", "pending:interface/dummy", "pending:", "sha256", "1500",
	} {
		var b textbuf.Buffer
		writeMetaPrefix(&b, MetaEntry{User: "thomas", Source: "ssh", Previous: previous})
		line := b.String() + "set interface dummy a mtu 9000"
		entry, cmdLine, err := extractMeta(line)
		require.NoError(t, err, line)
		assert.Equal(t, previous, entry.Previous, line)
		assert.True(t, entry.Base.IsZero(), line)
		assert.Equal(t, "set interface dummy a mtu 9000", cmdLine, line)
	}
}

// VALIDATES: BaseOnPending names the innermost list and no key, and refuses a
// path that enters no entry.
// PREVENTS: a base that a rename of the entry makes wrong.
func TestBaseOnPending(t *testing.T) {
	schema := baseTestSchema()
	tests := []struct {
		entry []string
		want  string
	}{
		{[]string{"interface", "dummy", "a"}, "interface/dummy"},
		{[]string{"interface", "dummy", "a", "unit", "0"}, "interface/dummy/unit"},
		{[]string{"interface", "dummy"}, ""},
		{[]string{"interface"}, ""},
		{[]string{"nosuch", "a"}, ""},
		{nil, ""},
	}
	for _, tt := range tests {
		base, err := BaseOnPending(schema, tt.entry)
		if tt.want == "" {
			require.Error(t, err, tt.entry)
			continue
		}
		require.NoError(t, err, tt.entry)
		list, pending := base.PendingList()
		assert.True(t, pending, tt.entry)
		assert.Equal(t, tt.want, list, tt.entry)
	}
}

// VALIDATES: the digest is the SHA-256 of the bytes, and no text is a text.
// PREVENTS: an empty committed text being read as "nothing recorded".
func TestDigestTextOfNothing(t *testing.T) {
	assert.Equal(t, baseTestEmptyDigest, DigestText(nil).String())
	assert.False(t, BaseOnText(DigestText(nil)).IsZero())
	assert.True(t, BaseOnText(TextDigest{}).IsZero())
}

// VALIDATES: a copied entry loses the base of its settings with their previous
// value, because both speak about the address the setting was typed at.
// PREVENTS: a copy that a commit judges as typed inside a colleague's entry.
func TestCopyListEntryClearsBase(t *testing.T) {
	schema := baseTestSchema()
	content := baseTestOwner + "^pending:interface/dummy set interface dummy a mtu 1500\n"
	_, meta, err := NewSetParser(schema).ParseWithMeta(content)
	require.NoError(t, err)
	parent := meta.Containers()["interface"]
	require.NotNil(t, parent)
	require.NoError(t, parent.CopyListEntry("dummy", "a", "b"))
	copied := parent.Containers()["dummy"].Lists()["b"]
	require.NotNil(t, copied)
	entries := copied.GetAllEntries("mtu")
	require.Len(t, entries, 1)
	assert.True(t, entries[0].Base.IsZero())
}

func mergeTestStamp() time.Time { return time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC) }

// mergeTestOps reads the operations of one session, one per line.
func mergeTestOps(t *testing.T, lines ...string) []StructuralOp {
	t.Helper()
	var ops []StructuralOp
	for i, line := range lines {
		entry := MetaEntry{User: "thomas", Source: "ssh", Time: mergeTestStamp()}
		op, err, matched := parseStructuralOp(i+1, entry, line)
		require.NoError(t, err, line)
		require.True(t, matched, line)
		ops = append(ops, op)
	}
	return ops
}

// mergeTestLines prints operations without their owner.
func mergeTestLines(ops []StructuralOp) []string {
	lines := make([]string, 0, len(ops))
	for i := range ops {
		lines = append(lines, strings.TrimPrefix(formatStructuralLine(ops[i]), baseTestOwner))
	}
	return lines
}

// VALIDATES: two renames become one only when neither is saved and no operation
// between them names either name.
// PREVENTS: a rename that moves ahead of the deletion that freed its new name,
// and a saved rename that a save cannot find in the change file any more.
func TestRenameMergeLimits(t *testing.T) {
	const (
		aToB = "rename interface dummy a to b"
		bToC = "rename interface dummy b to c"
		aToC = "rename interface dummy a to c"
	)
	tests := []struct {
		name  string
		ops   []string
		saved []string
		want  []string
	}{
		{"nothing between", []string{aToB, bToC}, nil, []string{aToC}},
		{"three in a row", []string{aToB, bToC, "rename interface dummy c to d"}, nil, []string{"rename interface dummy a to d"}},
		{"back to the first name", []string{aToB, "rename interface dummy b to a"}, nil, []string{}},
		{"another entry between", []string{aToB, "delete-entry interface dummy z", bToC}, nil, []string{aToC, "delete-entry interface dummy z"}},
		{"the new name between", []string{aToB, "delete-entry interface dummy c", bToC}, nil, []string{aToB, "delete-entry interface dummy c", bToC}},
		{"something in the new name between", []string{aToB, "delete-entry interface dummy c unit 0", bToC}, nil, []string{aToB, "delete-entry interface dummy c unit 0", bToC}},
		{"something in the shared name between", []string{aToB, "deactivate-leaf interface dummy b mtu", bToC}, nil, []string{aToB, "deactivate-leaf interface dummy b mtu", bToC}},
		{"the list between", []string{aToB, "delete-list interface dummy", bToC}, nil, []string{aToB, "delete-list interface dummy", bToC}},
		{"a copy of the shared name between", []string{aToB, "copy-entry interface dummy b to d", bToC}, nil, []string{aToB, "copy-entry interface dummy b to d", bToC}},
		// The callers rewrite the session's member operations to the new name.
		{"a member of the entry between", []string{aToB, "deactivate-member interface dummy b tags red", bToC}, nil, []string{aToC, "deactivate-member interface dummy b tags red"}},
		{
			"a swap through a temporary name",
			[]string{"rename interface dummy a to tmp", "rename interface dummy b to a", "rename interface dummy tmp to b"}, nil,
			[]string{"rename interface dummy a to tmp", "rename interface dummy b to a", "rename interface dummy tmp to b"},
		},
		{
			"the later of two entries that held the name",
			[]string{aToB, "delete-entry interface dummy b", "rename interface dummy x to b", bToC}, nil,
			[]string{aToB, "delete-entry interface dummy b", "rename interface dummy x to c"},
		},
		{"the first is saved", []string{aToB, bToC}, []string{aToB}, []string{aToB, bToC}},
		{"both are saved", []string{aToB, bToC}, []string{aToB, bToC}, []string{aToB, bToC}},
		{"only later ones merge", []string{aToB, bToC, "rename interface dummy c to d"}, []string{aToB}, []string{aToB, "rename interface dummy b to d"}},
		{
			"a repeat of a saved line is not saved",
			[]string{aToB, "rename interface dummy b to a", aToB, bToC},
			[]string{aToB, "rename interface dummy b to a"},
			[]string{aToB, "rename interface dummy b to a", aToC},
		},
		{"a creation record", []string{"create-entry interface dummy z", aToB, bToC}, nil, []string{"create-entry interface dummy z", aToB, bToC}},
		{"a creation record and a save", []string{"create-entry interface dummy z", aToB, bToC}, []string{aToB}, []string{"create-entry interface dummy z", aToB, bToC}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CoalesceRenameOps(mergeTestOps(t, tt.ops...), mergeTestOps(t, tt.saved...))
			assert.Equal(t, tt.want, mergeTestLines(got))
		})
	}

	t.Run("the member operation of another session blocks", func(t *testing.T) {
		ops := mergeTestOps(t, aToB, "deactivate-member interface dummy b tags red", bToC)
		ops[1].User = "marie"
		assert.Len(t, CoalesceRenameOps(ops, nil), 3)
	})
	t.Run("a key of several leaves", func(t *testing.T) {
		ops := mergeTestOps(t,
			"rename bfd session x to 'fe80::1 interface eth0'",
			"deactivate-leaf bfd session fe80::1 interface eth0 profile",
			"rename bfd session 'fe80::1 interface eth0' to y")
		assert.Len(t, CoalesceRenameOps(ops, nil), 3)
	})
}

// TestInsertEntryBetweenRenames types a move between two renames of one entry.
//
// VALIDATES: spec-config-list-entry-insert R-3 and AC-10: a move that names an entry
// of either rename keeps the two renames two, and a move of other entries does not.
// PREVENTS: a joined rename that runs ahead of the move, which then names an entry
// that is not there under that name.
func TestInsertEntryBetweenRenames(t *testing.T) {
	const (
		aToB = "rename interface dummy a to b"
		bToC = "rename interface dummy b to c"
	)
	for _, tt := range []struct {
		name, move string
		joined     bool
	}{
		{"of the entry", "insert-entry interface dummy b before z", false},
		{"beside the entry", "insert-entry interface dummy z before b", false},
		{"beside an entry of the new name", "insert-entry interface dummy z before c", false},
		{"of other entries", "insert-entry interface dummy z before y", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			want := []string{aToB, tt.move, bToC}
			if tt.joined {
				want = []string{"rename interface dummy a to c", tt.move}
			}
			assert.Equal(t, want, mergeTestLines(CoalesceRenameOps(mergeTestOps(t, aToB, tt.move, bToC), nil)))
		})
	}
}

// FuzzPreviousValueRoundTrip checks that no previous value is read back as
// another one, or as a base.
func FuzzPreviousValueRoundTrip(f *testing.F) {
	for _, seed := range []string{"1500", "sha256:", "pending:a", `"`, `\`, "a b", "a\nb", "\v", baseTestEmptyDigest} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, previous string) {
		if len(previous) > maxMetaFieldLen {
			t.Skip("longer values are cut")
		}
		var b textbuf.Buffer
		writeMetaPrefix(&b, MetaEntry{User: "u", Source: "s", Previous: previous})
		entry, cmdLine, err := extractMeta(b.String() + "set x")
		if err != nil {
			t.Fatal(err)
		}
		if entry.Previous != previous || !entry.Base.IsZero() || cmdLine != "set x" {
			t.Fatalf("%q read back as %q, command %q", previous, entry.Previous, cmdLine)
		}
	})
}
