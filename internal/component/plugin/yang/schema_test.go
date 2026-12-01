package yang_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang"

	// Blank import: ze-plugin-conf imports ze-hub-conf.
	"github.com/ze-software/ze/internal/component/config/yang/model"
	_ "github.com/ze-software/ze/internal/component/hub/yang"
)

// TestSchema_ZePluginModule verifies ze-plugin-conf.yang content.
//
// VALIDATES: ze-plugin-conf module defines expected namespace and containers.
// PREVENTS: Missing plugin configuration schema.
func TestSchema_ZePluginModule(t *testing.T) {
	loader := yang.NewLoader()

	require.NoError(t, loader.LoadEmbedded())
	require.NoError(t, loader.LoadRegistered())
	schema, err := loader.Resolve()
	require.NoError(t, err)

	mod, held := schema.Module("ze-plugin-conf")
	require.True(t, held, "ze-plugin-conf module should exist")

	// Check namespace
	assert.Equal(t, "urn:ze:plugin:conf", mod.Namespace)

	// Find plugin container
	var pluginContainer bool
	for _, c := range mod.Nodes {
		if c.Kind != model.NodeContainer {
			continue
		}
		if c.Name == "plugin" {
			pluginContainer = true
			break
		}
	}
	assert.True(t, pluginContainer, "plugin container should exist")
}
