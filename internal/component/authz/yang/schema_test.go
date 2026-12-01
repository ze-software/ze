package yang_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	configyang "github.com/ze-software/ze/internal/component/config/yang"
)

func TestSchema_ZeAuthzOwnsSharedAuthenticationUsers(t *testing.T) {
	loader := configyang.NewLoader()
	require.NoError(t, loader.LoadEmbedded())
	require.NoError(t, loader.LoadRegistered())
	schema, err := loader.Resolve()
	require.NoError(t, err)

	module, held := schema.Module("ze-authz-conf")
	require.True(t, held, "ze-authz-conf module should exist in every composition")
	assert.Equal(t, "urn:ze:authz:conf", module.Namespace)

	entry := schema.ModuleRoot("ze-system-conf")
	require.True(t, entry.Valid())
	system := entry.Child("system").Node()
	require.NotNil(t, system, "ze-system-conf must own the shared system container")
	owner, held := schema.Module(system.Module)
	require.True(t, held)
	assert.Equal(t, "urn:ze:system:conf", owner.Namespace)
	authentication := system.Child("authentication")
	require.NotNil(t, authentication, "authz must own shared authentication data")
	assert.Equal(t, module.Name, authentication.Module)
	user := authentication.Child("user")
	require.NotNil(t, user, "authz must own the shared user list")
	assert.Equal(t, module.Name, user.Module)
	assert.Equal(t, "name", user.List.Key)

	for _, field := range []string{"name", "password", "plaintext-password", "profile"} {
		assert.NotNil(t, user.Child(field), "authz user must own shared field %q", field)
	}
	assert.Nil(t, user.Child("public-keys"), "SSH public keys belong only to the ze_ssh augment")
}
