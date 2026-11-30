// Design: docs/architecture/ssh/fixit-bcrypt-hash-credential.md -- edit-authorized config
package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/secret"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/passhash"
)

func TestRecoverableTreeKeepsRunningAndPendingVerifiers(t *testing.T) {
	schema := bcryptHashSchema()
	shared := Leaf(TypeString)
	shared.Sensitive = true
	schema.Define("shared-key", shared)

	source := NewTree()
	stored, err := secret.Encode("shared-secret")
	require.NoError(t, err)
	source.Set("shared-key", "shared-secret")
	source.SetStoredSecret("shared-key", stored)
	users := source.GetOrCreateContainer("system").GetOrCreateContainer("authentication")
	for _, name := range []string{"alice", "alice.lab"} {
		entry := NewTree()
		entry.Set("plaintext-password", "same-input")
		users.AddListEntry("user", name, entry)
	}
	live := source.Clone()
	_, err = ApplyPasswordHashing(live, schema)
	require.NoError(t, err)
	coordinator := plugin.NewCoordinator(live.ToRunningMap())
	password := func(tree *Tree, user string) string {
		t.Helper()
		value, present := tree.GetContainer("system").GetContainer("authentication").GetList("user")[user].Get("password")
		require.True(t, present)
		return value
	}
	require.NotEqual(t, password(live, "alice"), password(live, "alice.lab"))
	editor := new(EditorPasswords)
	for _, session := range []*EditorPasswords{editor, editor, new(EditorPasswords)} {
		display, displayErr := session.RecoverableTree(source, schema, coordinator.GetConfigTree())
		require.NoError(t, displayErr)
		for _, name := range []string{"alice", "alice.lab"} {
			assert.Equal(t, password(live, name), password(display, name))
		}
		encoded, _ := display.Get("shared-key")
		assert.Equal(t, stored, encoded)
		assert.Contains(t, SerializeSet(display, schema), stored)
		assert.NotContains(t, SerializeSet(display, schema), "same-input")
	}
	users.GetList("user")["alice"].Set("plaintext-password", "changed-input")
	display, err := editor.RecoverableTree(source, schema, coordinator.GetConfigTree())
	require.NoError(t, err)
	shown := password(display, "alice")
	assert.True(t, passhash.Verify(shown, "changed-input"))
	assert.NotEqual(t, password(live, "alice"), shown)
	committed := source.Clone()
	_, err = editor.Apply(committed, schema, coordinator.GetConfigTree())
	require.NoError(t, err)
	assert.Equal(t, shown, password(committed, "alice"))
	_, err = ApplyPasswordHashing(committed, schema)
	require.NoError(t, err)
	assert.Equal(t, shown, password(committed, "alice"))
	cleartext, _ := source.Get("shared-key")
	assert.Equal(t, "shared-secret", cleartext)
}

func TestRecoverableTreeRefusesMalformedCanonicalVerifier(t *testing.T) {
	schema := NewSchema()
	hash := Leaf(TypeString)
	hash.Bcrypt = true
	schema.Define("outer", Flex(Field("entries", InlineList(TypeString, Field("password", hash)))))
	tree := NewTree()
	entry := NewTree()
	entry.Set("password", "private-malformed-input")
	tree.GetOrCreateContainer("outer").AddListEntry("entries", "one", entry)
	display, err := new(EditorPasswords).RecoverableTree(tree, schema, nil)
	require.ErrorContains(t, err, "outer.entries.one.password")
	assert.NotContains(t, err.Error(), "private-malformed-input")
	assert.Nil(t, display)
}
