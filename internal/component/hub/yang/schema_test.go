package yang_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
)

// TestSchema_ZeHubModule verifies ze-hub-conf.yang content.
//
// VALIDATES: ze-hub-conf module defines expected namespace and containers.
// PREVENTS: Missing hub/environment configuration elements.
func TestSchema_ZeHubModule(t *testing.T) {
	loader := yang.NewLoader()

	require.NoError(t, loader.LoadEmbedded())
	require.NoError(t, loader.LoadRegistered())
	schema, err := loader.Resolve()
	require.NoError(t, err)

	mod, held := schema.Module("ze-hub-conf")
	require.True(t, held, "ze-hub-conf module should exist")

	// Check namespace
	assert.Equal(t, "urn:ze:hub:conf", mod.Namespace)

	// Find expected containers
	var envContainer bool
	for _, c := range mod.Nodes {
		if c.Kind != model.NodeContainer {
			continue
		}
		if c.Name == "environment" {
			envContainer = true
		}
	}
	assert.True(t, envContainer, "environment container should exist")
}
