package yang_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang"

	// Blank import triggers init() registration of the telemetry YANG module.
	"github.com/ze-software/ze/internal/component/config/yang/model"
	_ "github.com/ze-software/ze/internal/component/telemetry/exporter/yang"
)

// TestSchema_ZeTelemetryModule verifies ze-telemetry-conf.yang content.
//
// VALIDATES: ze-telemetry-conf module defines expected namespace and containers.
// PREVENTS: Missing telemetry configuration elements.
func TestSchema_ZeTelemetryModule(t *testing.T) {
	loader := yang.NewLoader()

	require.NoError(t, loader.LoadEmbedded())
	require.NoError(t, loader.LoadRegistered())
	schema, err := loader.Resolve()
	require.NoError(t, err)

	mod, held := schema.Module("ze-telemetry-conf")
	require.True(t, held, "ze-telemetry-conf module should exist")

	// Check namespace
	assert.Equal(t, "urn:ze:telemetry:conf", mod.Namespace)

	// Find telemetry container
	var telemetryContainer bool
	for _, c := range mod.Nodes {
		if c.Kind != model.NodeContainer {
			continue
		}
		if c.Name == "telemetry" {
			telemetryContainer = true
			break
		}
	}
	assert.True(t, telemetryContainer, "telemetry container should exist")
}
