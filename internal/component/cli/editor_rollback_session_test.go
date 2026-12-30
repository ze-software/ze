// Design: docs/guide/config-editor.md -- session rollback is a candidate edit.

package cli

import (
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

// TestSessionRollbackStagesUntilCommit restores verified history into a real
// session and proves storage changes only when that candidate is committed.
func TestSessionRollbackStagesUntilCommit(t *testing.T) {
	ed, _, path := newLoadSessionEditor(t, validBGPConfig)
	backup := parseLoadInput(t, ed, validBGPConfig)
	backup.GetContainer("bgp").Set("router-id", "203.0.113.15")
	require.NoError(t, ed.createBackup(config.Serialize(backup, ed.schema), nil))
	backups, err := ed.ListBackups()
	require.NoError(t, err)
	require.NotEmpty(t, backups)
	committed, err := ed.store.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, ed.Rollback(backups[0].Path))
	assert.Contains(t, ed.ContentAtPath([]string{"bgp"}), "203.0.113.15")
	unchanged, err := ed.store.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, committed, unchanged, "rollback changed committed bytes before review/commit")
	assert.True(t, ed.Dirty())
	result, err := ed.CommitSession()
	require.NoError(t, err)
	require.Empty(t, result.Conflicts)
	changed, err := ed.store.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(changed), "203.0.113.15")
}

// TestSessionRollbackRefusesMalformedBackupAtomically proves a hash-verified
// but invalid saved configuration replaces neither pending nor committed data.
func TestSessionRollbackRefusesMalformedBackupAtomically(t *testing.T) {
	ed, _, path := newLoadSessionEditor(t, validBGPConfig)
	require.NoError(t, ed.SetValue([]string{"bgp"}, "router-id", "198.51.100.15"))
	candidate := ed.WorkingContent()
	committed, err := ed.store.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, ed.createBackup("bgp { not-a-setting true; }", nil))
	backups, err := ed.ListBackups()
	require.NoError(t, err)
	require.NotEmpty(t, backups)
	require.Error(t, ed.Rollback(backups[0].Path))
	assert.Equal(t, candidate, ed.WorkingContent())
	unchanged, err := ed.store.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, committed, unchanged)
	assert.Contains(t, ed.ContentAtPath([]string{"bgp"}), "198.51.100.15")
}

// rollbackTerms is a firewall chain that holds the named terms in that order.
func rollbackTerms(names ...string) string {
	var text strings.Builder
	text.WriteString("firewall {\n  table wan {\n    family inet\n    chain input {\n      type filter\n      hook input\n      priority 0\n      policy accept\n")
	for _, name := range names {
		text.WriteString("      term " + name + " { then { accept; } }\n")
	}
	text.WriteString("    }\n  }\n}\n")
	return text.String()
}

// rollbackTo stores version as the newest history entry of ed and rolls back to it.
func rollbackTo(t *testing.T, ed *Editor, version string) {
	t.Helper()
	require.NoError(t, ed.createBackup(version, nil))
	backups, err := ed.ListBackups()
	require.NoError(t, err)
	require.NotEmpty(t, backups)
	require.NoError(t, ed.Rollback(backups[0].Path))
}

// TestSessionRollbackRestoresListOrder rolls a session back to a version whose
// firewall terms stand in another order, and follows that order from the screen
// through two saves to the committed file, direct and staged.
//
// VALIDATES: a rollback restores the order of an `ordered-by user` list, also
// when terms were added and deleted since, as ordinary insert moves, and as few
// as the difference needs.
// PREVENTS: "Rolled back" over a firewall that evaluates its terms in the order
// of the version the operator wanted to leave.
func TestSessionRollbackRestoresListOrder(t *testing.T) {
	path := []string{"firewall", "table", "wan", "chain", "input", "term"}
	for _, tc := range []struct {
		name            string
		now, version    []string
		movesOfRollback int
	}{
		{"one moved to the front", []string{"c", "a", "b"}, []string{"a", "b", "c"}, 1},
		{"one moved back", []string{"a", "c", "d", "b"}, []string{"a", "b", "c", "d"}, 1},
		{"reversed", []string{"d", "c", "b", "a"}, []string{"a", "b", "c", "d"}, 3},
		{"added and deleted since", []string{"a", "x", "c", "b", "y"}, []string{"a", "b", "c", "d"}, 1},
		{"one deleted from the middle", []string{"a", "c"}, []string{"a", "b", "c"}, 1},
		{"two deleted from the front", []string{"c", "d"}, []string{"a", "b", "c", "d"}, 2},
		{"only one added since", []string{"a", "x", "b"}, []string{"a", "b"}, 0},
	} {
		for _, staged := range []bool{false, true} {
			t.Run(tc.name+"/staged "+strconv.FormatBool(staged), func(t *testing.T) {
				ed := openInsertSession(t, rollbackTerms(tc.now...))
				rollbackTo(t, ed, rollbackTerms(tc.version...))

				require.Equal(t, tc.version, insertOrder(ed.tree, ed.schema, path...), "the candidate")
				assert.Len(t, insertRecorded(t, ed), tc.movesOfRollback, "the recorded moves")
				insertRequireSaved(t, ed, tc.version, path...)
				savedDraftCommit(t, ed, staged)
				assert.Equal(t, tc.version, insertOrder(committedLoadTree(t, ed, ed.originalPath), ed.schema, path...), "the committed file")
			})
		}
	}
}

// TestSessionRollbackUndoesCommittedInsert commits a move and rolls back to the
// version that the commit put in the history.
//
// VALIDATES: the way an operator takes back an `insert` that is committed.
// PREVENTS: a rollback that finds nothing to change because only the order differs.
func TestSessionRollbackUndoesCommittedInsert(t *testing.T) {
	path := []string{"firewall", "table", "wan", "chain", "input", "term"}
	ed := openInsertSession(t, insertTermsConfig)
	require.NoError(t, ed.InsertListEntry(path[:5], "term", "c", config.InsertBefore, "a"))
	insertRequireCommitted(t, ed, []string{"c", "a", "b"}, path...)

	reopened := creationReviewOther(t, ed)
	backups, err := reopened.ListBackups()
	require.NoError(t, err)
	restored := false
	for _, backup := range backups {
		data, err := reopened.readBackupContent(backup.Path)
		require.NoError(t, err)
		version, _, err := parseConfigWithFormat(string(data), reopened.schema)
		require.NoError(t, err)
		if insertOrder(version, reopened.schema, path...)[0] != "a" {
			continue
		}
		require.NoError(t, reopened.Rollback(backup.Path))
		restored = true
		break
	}
	require.True(t, restored, "the history holds the version before the insert")
	require.True(t, reopened.Dirty())
	insertRequireCommitted(t, reopened, []string{"a", "b", "c"}, path...)
}

// TestSessionRollbackRestoresNestedListOrder rolls back policy rules and, inside
// one of them, its prefixes: both lists are `ordered-by user`.
//
// VALIDATES: the order comes back at every depth, below an entry that stays and
// below one that the rollback makes again.
// PREVENTS: a rollback that orders the outer list alone.
func TestSessionRollbackRestoresNestedListOrder(t *testing.T) {
	rule := func(name string, prefixes ...string) string {
		text := "    rule " + name + " { when {"
		for _, prefix := range prefixes {
			text += " prefix " + prefix + " { ge 25; }"
		}
		return text + " } }\n"
	}
	statement := func(rules ...string) string {
		return "policy {\n  statement edge {\n" + strings.Join(rules, "") + "  }\n}\n"
	}
	first, second, third := "192.0.2.0/24", "198.51.100.0/24", "203.0.113.0/24"
	ed := openInsertSession(t, statement(rule("two", first, second), rule("one", third, second, first)))
	rollbackTo(t, ed, statement(rule("one", first, second, third), rule("gone", second, first), rule("two", first, second)))

	rules := []string{"policy", "statement", "edge", "rule"}
	require.Equal(t, []string{"one", "gone", "two"}, insertOrder(ed.tree, ed.schema, rules...), "the candidate")
	savedDraftCommit(t, ed, false)
	committed := committedLoadTree(t, ed, ed.originalPath)
	assert.Equal(t, []string{"one", "gone", "two"}, insertOrder(committed, ed.schema, rules...))
	for name, want := range map[string][]string{"one": {first, second, third}, "gone": {second, first}, "two": {first, second}} {
		assert.Equal(t, want, insertOrder(committed, ed.schema, "policy", "statement", "edge", "rule", name, "when", "prefix"), name)
	}
}

// TestSessionRollbackLeavesOrderWithoutMeaning rolls back a list that is not
// `ordered-by user`.
//
// VALIDATES: the settings come back, and no move is recorded.
// PREVENTS: pending changes that `show | compare` shows nothing of.
func TestSessionRollbackLeavesOrderWithoutMeaning(t *testing.T) {
	ed := openInsertSession(t, editorListOrderConfig)
	rollbackTo(t, ed, `interface {
	dummy alpha { description earlier; }
	dummy mike { description third; }
	dummy zulu { description first; }
}
`)
	assert.Empty(t, insertRecorded(t, ed))
	requireEditorListOrder(t, ed.tree, []string{"zulu", "alpha", "mike"})
	description, _ := ed.tree.GetContainer("interface").GetList("dummy")["alpha"].Get("description")
	assert.Equal(t, "earlier", description)
}

// TestSessionRollbackLargeListBatched reverses 400 terms, the worst case: every
// term but one moves.
//
// VALIDATES: the moves of one rollback share one staged change file.
// PREVENTS: a rollback that reads and writes the change file once for each move.
func TestSessionRollbackLargeListBatched(t *testing.T) {
	const terms = 400
	now, version := make([]string, terms), make([]string, terms)
	for i := range terms {
		name := "t" + strconv.Itoa(i)
		version[i], now[terms-1-i] = name, name
	}
	configPath := writeTestConfig(t, rollbackTerms(now...))
	session := NewEditSession("thomas", "ssh")
	store := &countingIOStore{
		Storage: newTestTreeStore(t, configPath),
		change:  ChangePath(configPath, session.User),
		config:  configPath,
	}
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	t.Cleanup(func() { ed.Close() }) //nolint:errcheck,gosec // Best effort cleanup
	ed.SetSession(session)
	loaded := parseLoadInput(t, ed, rollbackTerms(version...))
	store.changeReads, store.changeWrites, store.configReads = 0, 0, 0

	require.NoError(t, ed.LoadReplace(nil, loaded))

	assert.LessOrEqual(t, store.changeReads, 1, "the change file is read at most once")
	assert.Equal(t, 1, store.changeWrites, "the change file is written once")
	assert.LessOrEqual(t, store.configReads, 1, "the committed config is read at most once")
	assert.Equal(t, version, insertOrder(ed.tree, ed.schema, "firewall", "table", "wan", "chain", "input", "term"))
	assert.Len(t, insertRecorded(t, ed), terms-1)
}
