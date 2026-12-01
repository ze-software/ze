package yang_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang"

	// Blank import triggers init() registration of the web YANG module.
	_ "github.com/ze-software/ze/internal/component/web/yang"
	"github.com/ze-software/ze/internal/test/yangsource"
)

// TestSchema_ZeWebModule verifies ze-web-conf.yang content.
//
// VALIDATES: ze-web-conf module defines the expected namespace and web augment.
// PREVENTS: Missing web configuration elements.
func TestSchema_ZeWebModule(t *testing.T) {
	loader := yang.NewLoader()

	require.NoError(t, loader.LoadEmbedded())
	require.NoError(t, loader.LoadRegistered())
	schema, err := loader.Resolve()
	require.NoError(t, err)

	mod := yangsource.Module(t, schema, "ze-web-conf")
	require.NotNil(t, mod, "ze-web-conf module should exist")

	assert.Equal(t, "urn:ze:web:conf", mod.Namespace.Name)

	for _, augment := range mod.Augment {
		if augment.Name != "/hub:environment" {
			continue
		}
		for _, child := range augment.Container {
			if child.Name == "web" {
				return
			}
		}
	}

	t.Fatal("ze-web-conf must define the web container under /hub:environment")
}
