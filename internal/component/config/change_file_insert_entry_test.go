// Design: docs/architecture/config/change-file-structural-ops.md -- the insert-entry line
// Related: change_file.go -- ParseChangeFile, SerializeChangeFile

package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestInsertEntryLineRoundTrip reads and writes back the change-file line of a
// list entry move. It parses first and stops there on an error: writing an op
// the serializer does not know panics.
//
// VALIDATES: spec-config-list-entry-insert, Wiring Test "Change-file line round
// trip": the line keeps its metadata prefix, its quoted keys, the keys spelled
// like a position word, and each form of its mark.
// PREVENTS: a recorded move that is lost, or read as another move, when the
// change file is read again.
func TestInsertEntryLineRoundTrip(t *testing.T) {
	const prefix = "#thomas @ssh %2026-04-21T12:34:56Z "
	digest := "^" + DigestText([]byte("set bgp router-id 1.2.3.4\n")).String() + " "
	for _, tc := range []struct {
		name, line             string
		entry, side, reference string
	}{
		{"made by this session", "insert-entry bgp peer zulu before alpha", "zulu", InsertBefore, "alpha"},
		{"committed", digest + "insert-entry bgp peer zulu after alpha", "zulu", InsertAfter, "alpha"},
		{"made by a colleague", "^pending:bgp/peer insert-entry bgp peer zulu before alpha", "zulu", InsertBefore, "alpha"},
		{"quoted keys", digest + `insert-entry bgp peer "zulu one" before "alpha one"`, "zulu one", InsertBefore, "alpha one"},
		{"keys spelled like positions", "insert-entry bgp peer before before after", "before", InsertBefore, "after"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			schema := testChangeFileSchema()
			tree, meta, ops, err := ParseChangeFile(prefix+tc.line+"\n", NewSetParser(schema))
			require.NoError(t, err)
			require.Len(t, ops, 1)
			op := ops[0]
			require.Equal(t, StructuralOpInsertEntry, op.Type)
			assert.Equal(t, "thomas", op.User)
			assert.Equal(t, "ssh", op.Source)
			assert.Equal(t, "peer", op.ListName)
			assert.Equal(t, []string{tc.entry, tc.side, tc.reference}, []string{op.OldKey, op.Position, op.NewKey})
			assert.Equal(t, tc.line[0] == '^', !op.Base.IsZero())
			assert.Equal(t, prefix+tc.line+"\n", SerializeChangeFile(tree, meta, ops, schema))
		})
	}

	for _, tc := range []struct{ name, line string }{
		{"a pending list off the path", "^pending:bgp/group insert-entry bgp peer zulu before alpha"},
		{"a pending container", "^pending:bgp insert-entry bgp peer zulu before alpha"},
		{"no reference", "insert-entry bgp peer zulu before"},
		{"no position", "insert-entry bgp peer zulu beside alpha"},
		{"the position of a member", "insert-entry bgp peer zulu first alpha"},
	} {
		t.Run("refuses "+tc.name, func(t *testing.T) {
			_, _, _, err := ParseChangeFile(prefix+tc.line+"\n", NewSetParser(testChangeFileSchema()))
			require.Error(t, err)
		})
	}

	t.Run("refuses a line of nobody", func(t *testing.T) {
		_, _, _, err := ParseChangeFile("insert-entry bgp peer zulu before alpha\n", NewSetParser(testChangeFileSchema()))
		require.ErrorContains(t, err, "requires #user metadata")
	})
}

// TestInsertEntryPendingChange reads a move as the pending change the operator
// is shown.
//
// VALIDATES: spec-config-list-entry-insert, unit test table: one change of the
// moved entry with its new place, and its words in a summary.
// PREVENTS: the panic of a switch that does not know the kind, and a change that
// also claims the reference, which stays where it is.
func TestInsertEntryPendingChange(t *testing.T) {
	schema := testChangeFileSchema()
	op := StructuralOp{
		Type: StructuralOpInsertEntry, User: "thomas", Source: "ssh",
		ParentPath: EditTokens{"bgp"}, ListName: "peer",
		OldKey: "zulu one", Position: InsertBefore, NewKey: "alpha one",
	}
	change := op.PendingChange(schema)
	assert.Equal(t, PendingChange{
		User: "thomas", SessionID: op.SessionKey(), Kind: PendingChangeInsert,
		Path: `bgp peer "zulu one"`, Value: `before "alpha one"`,
	}, change)
	assert.Equal(t, []string{`bgp peer "zulu one"`}, change.ConflictPaths())
	assert.Equal(t, `insert bgp peer "zulu one" before "alpha one"`, change.Summary(schema))
	assert.Equal(t, op.SourcePath(schema), op.DestinationPath(schema), "a move leaves the entry at its address")
}
