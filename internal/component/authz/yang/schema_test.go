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

	module := schema.GetModule("ze-authz-conf")
	require.NotNil(t, module, "ze-authz-conf module should exist in every composition")
	assert.Equal(t, "urn:ze:authz:conf", module.Namespace.Name)

	entry := schema.GetEntry("ze-system-conf")
	require.NotNil(t, entry)
	system := entry.Dir["system"]
	require.NotNil(t, system, "ze-system-conf must own the shared system container")
	assert.Equal(t, "urn:ze:system:conf", system.Namespace().Name)
	authentication := system.Dir["authentication"]
	require.NotNil(t, authentication, "authz must own shared authentication data")
	assert.Equal(t, module.Namespace.Name, authentication.Namespace().Name)
	user := authentication.Dir["user"]
	require.NotNil(t, user, "authz must own the shared user list")
	assert.Equal(t, module.Namespace.Name, user.Namespace().Name)
	assert.Equal(t, "name", user.Key)

	for _, field := range []string{"name", "password", "plaintext-password", "profile"} {
		assert.NotNil(t, user.Dir[field], "authz user must own shared field %q", field)
	}
	assert.Nil(t, user.Dir["public-keys"], "SSH public keys belong only to the ze_ssh augment")
}
