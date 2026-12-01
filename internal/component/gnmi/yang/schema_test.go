package yang_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang"

	_ "github.com/ze-software/ze/internal/component/cmd/show/yang"
	_ "github.com/ze-software/ze/internal/component/gnmi/yang"
	"github.com/ze-software/ze/internal/test/yangsource"
)

func TestGNMISchemaRegistered(t *testing.T) {
	loader := yang.NewLoader()

	require.NoError(t, loader.LoadEmbedded())
	require.NoError(t, loader.LoadRegistered())
	schema, err := loader.Resolve()
	require.NoError(t, err)

	mod := yangsource.Module(t, schema, "ze-gnmi-conf")
	require.NotNil(t, mod, "ze-gnmi-conf module should exist")

	assert.Equal(t, "urn:ze:gnmi:conf", mod.Namespace.Name)

	var envAugment bool
	for _, augment := range mod.Augment {
		if augment.Name != "/hub:environment" {
			continue
		}

		envAugment = true

		var gnmiChild bool
		for _, child := range augment.Container {
			if child.Name != "gnmi" {
				continue
			}

			gnmiChild = true

			var hasEnabled, hasToken, hasTLS, hasServer bool
			for _, leaf := range child.Leaf {
				switch leaf.Name {
				case "enabled":
					hasEnabled = true
				case "token":
					hasToken = true
				}
			}
			for _, sub := range child.Container {
				if sub.Name == "tls" {
					hasTLS = true
				}
			}
			for _, lst := range child.List {
				if lst.Name == "server" {
					hasServer = true
				}
			}

			assert.True(t, hasEnabled, "gnmi.enabled leaf should exist")
			assert.True(t, hasToken, "gnmi.token leaf should exist")
			assert.True(t, hasTLS, "gnmi.tls container should exist")
			assert.True(t, hasServer, "gnmi.server list should exist")
			break
		}

		assert.True(t, gnmiChild, "environment.gnmi container should exist")
		break
	}
	assert.True(t, envAugment, "ze-gnmi-conf should augment /hub:environment")
}

func TestGNMISchemaListenerPattern(t *testing.T) {
	loader := yang.NewLoader()

	require.NoError(t, loader.LoadEmbedded())
	require.NoError(t, loader.LoadRegistered())
	schema, err := loader.Resolve()
	require.NoError(t, err)

	entry := schema.ModuleRoot("ze-hub-conf")
	require.True(t, entry.Valid())

	env := entry.Child("environment").Node()
	require.NotNil(t, env, "environment entry should exist")

	gnmi := env.Child("gnmi")
	require.NotNil(t, gnmi, "gnmi entry should exist")
	owner, held := schema.Module(gnmi.Module)
	require.True(t, held)
	assert.Equal(t, "urn:ze:gnmi:conf", owner.Namespace)

	server := gnmi.Child("server")
	require.NotNil(t, server, "server list entry should exist")

	assert.NotNil(t, server.Child("ip"), "server should have ip leaf from zt:listener")
	assert.NotNil(t, server.Child("port"), "server should have port leaf from zt:listener")
}

func TestGNMISchemaTokenSensitive(t *testing.T) {
	loader := yang.NewLoader()

	require.NoError(t, loader.LoadEmbedded())
	require.NoError(t, loader.LoadRegistered())
	schema, err := loader.Resolve()
	require.NoError(t, err)

	entry := schema.ModuleRoot("ze-hub-conf")
	require.True(t, entry.Valid())

	env := entry.Child("environment").Node()
	require.NotNil(t, env)

	gnmi := env.Child("gnmi")
	require.NotNil(t, gnmi)
	owner, held := schema.Module(gnmi.Module)
	require.True(t, held)
	assert.Equal(t, "urn:ze:gnmi:conf", owner.Namespace)

	token := gnmi.Child("token")
	require.NotNil(t, token, "token leaf should exist")

	var hasSensitive bool
	for _, ext := range token.Extensions {
		if ext.Name.Module == "ze-extensions" && ext.Name.Local == "sensitive" {
			hasSensitive = true
			break
		}
	}
	assert.True(t, hasSensitive, "token leaf should have ze:sensitive extension")
}
