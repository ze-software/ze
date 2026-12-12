// Design: docs/architecture/config/yang-config-design.md -- external reference projections.
// Related: declared_projection_test.go -- declaration-only external fixture.

package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// VALIDATES: A static transition checks each external endpoint with the candidate data.
// PREVENTS: Requiring a verifier registration or live callback for projected references.
func TestEndpointStaticTransition(t *testing.T) {
	text, runs := projectionDeclaration(t, []string{"acme-projected"})
	_, err := PublishDeclaredSchemas(ConfigSource{Text: text})
	require.NoError(t, err)
	before := map[string]any{
		"acme-projected": map[string]any{"from": "west"},
		"acme-data":      map[string]any{"name": "west"},
	}
	candidate := map[string]any{
		"acme-projected": before["acme-projected"],
		"acme-data":      map[string]any{"name": "east"},
	}
	err = JoinPluginConfigVerifyErrors(VerifyPluginConfigMapTransition(before, candidate))
	require.ErrorContains(t, err, "acme-projected from cannot be projected")
	require.NoError(t, JoinPluginConfigVerifyErrors(VerifyPluginConfigMapTransition(before, map[string]any{})))
	require.Zero(t, runCount(t, runs))
}
