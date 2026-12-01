package yang_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang"

	_ "github.com/ze-software/ze/internal/component/authz/yang"
	"github.com/ze-software/ze/internal/test/yangsource"
)

// TestSchema_ZeSSHModule verifies ze-ssh-conf.yang content.
//
// VALIDATES: AC-6 — ze-ssh-conf module loaded and has expected structure.
// PREVENTS: Missing SSH configuration elements in YANG schema.
func TestSchema_ZeSSHModule(t *testing.T) {
	loader := yang.NewLoader()

	require.NoError(t, loader.LoadEmbedded())
	require.NoError(t, loader.LoadRegistered())
	schema, err := loader.Resolve()
	require.NoError(t, err)

	mod := yangsource.Module(t, schema, "ze-ssh-conf")
	require.NotNil(t, mod, "ze-ssh-conf module should exist")

	// Check namespace
	assert.Equal(t, "urn:ze:ssh:conf", mod.Namespace.Name)

	// The gated module owns transport configuration through the hub augment.
	for _, container := range mod.Container {
		assert.NotEqual(t, "system", container.Name, "SSH module must not own the shared system container")
		assert.NotEqual(t, "environment", container.Name, "SSH must extend the shared environment container")
	}

	for _, augment := range mod.Augment {
		if augment.Name != "/hub:environment" {
			continue
		}
		for _, container := range augment.Container {
			if container.Name == "ssh" {
				return
			}
		}
	}
	t.Fatal("ze-ssh-conf must define the ssh container under /hub:environment")
}

// TestSchema_ZeSSHEntry verifies the SSH transport entry remains intact.
//
// VALIDATES: current environment.ssh config syntax is preserved.
// PREVENTS: the user ownership move accidentally dropping SSH listener fields.
func TestSchema_ZeSSHEntry(t *testing.T) {
	loader := yang.NewLoader()

	require.NoError(t, loader.LoadEmbedded())
	require.NoError(t, loader.LoadRegistered())
	schema, err := loader.Resolve()
	require.NoError(t, err)

	entry := schema.ModuleRoot("ze-hub-conf")
	require.True(t, entry.Valid(), "ze-hub-conf entry should exist")

	environment := entry.Child("environment").Node()
	require.NotNil(t, environment, "environment container should exist in entry")
	ssh := environment.Child("ssh")
	require.NotNil(t, ssh, "ssh container should exist inside environment")
	owner, held := schema.Module(ssh.Module)
	require.True(t, held)
	assert.Equal(t, "urn:ze:ssh:conf", owner.Namespace)

	expectedChildren := []string{"enabled", "server", "host-key", "host-certificate", "idle-timeout", "max-sessions"}
	for _, name := range expectedChildren {
		assert.NotNil(t, ssh.Child(name), "ssh should have child %q", name)
	}
}

func TestSchema_ZeSSHOwnsPublicKeyAugmentOnly(t *testing.T) {
	loader := yang.NewLoader()
	require.NoError(t, loader.LoadEmbedded())
	require.NoError(t, loader.LoadRegistered())
	schema, err := loader.Resolve()
	require.NoError(t, err)

	module := yangsource.Module(t, schema, "ze-ssh-conf")
	require.NotNil(t, module)

	var publicKeyAugmentFound bool
	for _, augment := range module.Augment {
		if augment.Name != "/sys:system/authz:authentication/authz:user" {
			continue
		}
		for _, list := range augment.List {
			if list.Name != "public-keys" {
				continue
			}
			publicKeyAugmentFound = true
			assert.Equal(t, "name", list.Key.Name, "public-keys list key should stay name")
			var leaves []string
			for _, leaf := range list.Leaf {
				leaves = append(leaves, leaf.Name)
			}
			assert.ElementsMatch(t, []string{"name", "type", "key"}, leaves)
		}
	}
	assert.True(t, publicKeyAugmentFound,
		"ze_ssh must augment the authz-owned user with public-keys")
}
