package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/config"
)

const maskTestHash = "$2a$04$UlwuiuH82Unfsq.XEMPGJeDkXwbm3KW.nvVaVXOd/JeFK8VjMjrQO"

// bcryptEditorSchema builds a schema with a ze:bcrypt leaf at
// system.authentication.user{name}.password.
func bcryptEditorSchema() *config.Schema {
	schema := config.NewSchema()
	pw := config.Leaf(config.TypeString)
	pw.Bcrypt = true
	users := config.List(config.TypeString, config.Field("password", pw))
	users.KeyName = "name"
	auth := config.Container(config.Field("user", users))
	sys := config.Container(config.Field("authentication", auth))
	schema.Define("system", sys)
	return schema
}

func bcryptEditor(t *testing.T) *Editor {
	t.Helper()
	schema := bcryptEditorSchema()
	tree := config.NewTree()
	auth := tree.GetOrCreateContainer("system").GetOrCreateContainer("authentication")
	entry := config.NewTree()
	entry.Set("password", maskTestHash)
	auth.AddListEntry("user", "alice", entry)
	return &Editor{tree: tree, schema: schema, treeValid: true}
}

// VALIDATES: AC-5 -- DisplayContentAtPath masks ze:bcrypt leaves (the web CLI
// `show` verb renders through this), while ContentAtPath (validation/persistence)
// keeps the real hash.
// PREVENTS: the web /cli show verb leaking the raw bcrypt hash to the browser.
func TestDisplayContentAtPathMasksBcrypt(t *testing.T) {
	e := bcryptEditor(t)

	masked := e.DisplayContentAtPath(nil)
	assert.Contains(t, masked, config.SecretDataPlaceholder, "display must mask the hash")
	assert.NotContains(t, masked, maskTestHash, "display must not contain the raw hash")

	// The unmasked twin (feeds validation/persistence) keeps the real hash.
	raw := e.ContentAtPath(nil)
	assert.Contains(t, raw, maskTestHash, "ContentAtPath must keep the real hash for commit/validation")
}

// A startup file may still contain the write-only input when the SSH editor
// opens it. The user block should show the same password line as after commit.
func TestEditorShowsPasswordFromPlaintextStartupFile(t *testing.T) {
	const source = `system {
	authentication {
		user lab {
			plaintext-password "startup-test-value"
		}
	}
}`
	configPath := writeTestConfig(t, source)
	store := newTestTreeStore(t, configPath)
	editor, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = editor.Close() })

	path := []string{"system", "authentication", "user", "lab"}
	want := "password " + config.QuoteIfNeeded(config.SecretDataPlaceholder) + "\n"
	assert.Equal(t, want, editor.DisplayContentAtPath(path))
	assert.Equal(t, want, editor.DisplayOriginalContentAtPath(path))
	assert.Equal(t, want, editor.activeContentAtPath(path))
	full := editor.DisplayContentAtPath(nil)
	assert.Contains(t, full, "user lab {")
	assert.Contains(t, full, want)
	assert.NotContains(t, full, "startup-test-value")
	assert.NotContains(t, full, "plaintext-password")

	onDisk, err := store.ReadFile(configPath)
	require.NoError(t, err)
	assert.Equal(t, source, string(onDisk))
}

// Copy the entire configuration as an operator would. The destination must
// accept the original password without generating a different verifier.
func TestAuthorizedShowRestoresLogin(t *testing.T) {
	const secret = "restore-fixture-42"
	path := writeTestConfig(t, `system {
	authentication {
		user lab {
			plaintext-password "`+secret+`"
		}
	}
}`)
	store := newTestTreeStore(t, path)
	editor, err := NewEditorWithStorage(store, path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = editor.Close() })
	model, err := NewModel(editor, FilesystemAuthorityDaemon)
	require.NoError(t, err)
	model.SetConfigAuthorizer(func(permission string) bool {
		return permission == "config commit router.conf"
	}, "router.conf")
	show := func() string {
		t.Helper()
		result, showErr := model.dispatchCommand("show")
		require.NoError(t, showErr)
		if result.configView != nil {
			return result.configView.content
		}
		return result.output
	}
	first := show()
	require.NotContains(t, first, config.SecretDataPlaceholder)
	require.NotContains(t, first, secret)
	require.Equal(t, first, show(), "reading a verifier twice must preserve its salt")

	restored, err := config.ParseTreeWithYANG(first, nil)
	require.NoError(t, err)
	lab := restored.GetContainer("system").GetContainer("authentication").GetList("user")["lab"]
	require.NotNil(t, lab)
	hash, present := lab.Get("password")
	require.True(t, present)
	require.True(t, config.IsBcryptHash(hash))
	assert.True(t, authz.CheckPassword(hash, secret, false))
	assert.False(t, authz.CheckPassword(hash, "different-password", false))

	model.SetConfigAuthorizer(func(string) bool { return false }, "router.conf")
	view := show()
	assert.NotContains(t, view, hash)
	assert.NotContains(t, view, secret)
	assert.Contains(t, view, config.SecretDataPlaceholder)
}
