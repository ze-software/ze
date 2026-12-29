// Design: docs/architecture/config/yang-config-design.md -- config editor
// Related: config_permission.go -- the verb table and the gate under test
// Related: model_commands_insert.go -- cmdInsertEntry, the move behind the gate

package cli

import (
	"io/fs"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestInsertEntryPermission moves a list entry as a user whose profile refuses
// `config add` and nothing else.
//
// VALIDATES: spec-config-list-entry-insert AC-13 and R-9 on the model that serves
// an SSH session: the refusal names `config add`, the order stays, and the change
// file records nothing. The same line moves the entry once the profile allows it.
// PREVENTS: a move that a profile without `config add` can make, or one judged
// under another permission. TestInsertEntryPermission in internal/component/web is
// the same proof for the browser terminal.
func TestInsertEntryPermission(t *testing.T) {
	path := []string{"firewall", "table", "wan", "chain", "input", "term"}
	const move = "insert firewall table wan chain input term c before a"

	for _, line := range []string{move, "top " + move} {
		t.Run(line, func(t *testing.T) {
			ed := openInsertSession(t, insertTermsConfig)
			model, err := NewModel(ed, FilesystemAuthorityDaemon)
			require.NoError(t, err)

			mayAdd := false
			var asked []string
			model.SetConfigAuthorizer(func(permission string) bool {
				asked = append(asked, permission)
				if permission == "config add" {
					return mayAdd
				}
				return true
			}, "")

			_, err = model.dispatchCommand(line)
			requireConfigRefusal(t, err, "config add")
			assert.Equal(t, []string{"config add"}, asked)
			assert.Equal(t, []string{"a", "b", "c"}, insertOrder(ed.tree, ed.schema, path...), "a refused insert moved the entry")
			assert.Empty(t, ed.PendingChanges(ed.session.ID), "a refused insert is pending")
			_, err = ed.store.ReadFile(ChangePath(ed.originalPath, ed.session.User))
			require.ErrorIs(t, err, fs.ErrNotExist, "a refused insert wrote the change file")

			mayAdd = true
			_, err = model.dispatchCommand(line)
			require.NoError(t, err)
			assert.Equal(t, []string{"c", "a", "b"}, insertOrder(ed.tree, ed.schema, path...), "the allowed insert did not move the entry")
			assert.Len(t, insertRecorded(t, ed), 1, "the allowed insert is recorded once")
		})
	}
}
