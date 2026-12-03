// Design: docs/architecture/config/yang-config-design.md -- how a config value reaches a plugin.

package pki

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

// VALIDATES: plugin delivery and inspection retain named PKI data and omit
// the daemon's authority, even for a wildcard or explicit descendant request.
// PREVENTS: a plugin receiving the local signing key in its configuration.
func TestLocalCASubtreeDoesNotReachPluginSections(t *testing.T) {
	tree := map[string]any{
		"pki": map[string]any{
			"local-ca": map[string]any{"type": "blob", "blob": "inline-ca-test-sentinel"},
			"ca":       map[string]any{"named": map[string]any{"certificate": "public-test-certificate"}},
		},
	}
	for _, root := range []string{"*", "pki", "pki/ca"} {
		t.Run(root, func(t *testing.T) {
			sections, err := config.BuildPluginConfigSections(tree, []string{root})
			require.NoError(t, err)
			require.Len(t, sections, 1)
			const named = `{"pki":{"ca":{"named":{"certificate":"public-test-certificate"}}}}`
			require.JSONEq(t, named, sections[0].Data)
			inspected, err := json.Marshal(config.ExtractConfigSubtree(tree, root))
			require.NoError(t, err)
			require.JSONEq(t, named, string(inspected))
		})
	}
	sections, err := config.BuildPluginConfigSections(tree, []string{"pki/local-ca", "/pki/local-ca/blob"})
	require.NoError(t, err)
	require.Empty(t, sections)
	pki, ok := tree["pki"].(map[string]any)
	require.True(t, ok, "the canonical tree keeps the PKI container")
	ca, ok := pki["local-ca"].(map[string]any)
	require.True(t, ok, "the canonical tree keeps the daemon-only container")
	require.Equal(t, "inline-ca-test-sentinel", ca["blob"], "the canonical tree keeps the authored input")

	emptyPKI := map[string]any{"pki": map[string]any{}}
	sections, err = config.BuildPluginConfigSections(emptyPKI, []string{"pki"})
	require.NoError(t, err)
	require.Len(t, sections, 1)
	require.JSONEq(t, `{"pki":{}}`, sections[0].Data, "an authored empty ancestor remains visible")
}

// VALIDATES: Whole PKI root changes preserve named entries on every side.
// PREVENTS: A whole ancestor addition, removal, or replacement leaking its
// daemon-only descendant even when no leaf-level diff path names it.
func TestLocalCADiffDoesNotReachPluginsThroughWholeParent(t *testing.T) {
	const secret = "synthetic-ca-material"
	pki := map[string]any{
		"local-ca": map[string]any{"blob": secret},
		"ca":       map[string]any{"named": "named-certificate"},
	}
	withPKI := map[string]any{"pki": pki}
	replacement := map[string]any{"pki": "synthetic-replacement"}
	for _, tc := range []struct {
		name          string
		before, after map[string]any
	}{
		{"added", nil, withPKI},
		{"removed", withPKI, nil},
		{"replaced", withPKI, replacement},
		{"restored", replacement, withPKI},
	} {
		t.Run(tc.name, func(t *testing.T) {
			canonical, projected := config.DiffConfigViews(tc.before, tc.after)
			original, err := json.Marshal(canonical)
			require.NoError(t, err)
			require.Contains(t, string(original), secret)

			delivered, err := json.Marshal(projected)
			require.NoError(t, err)
			require.Contains(t, string(delivered), "named-certificate")
			require.NotContains(t, string(delivered), secret)
			require.NotContains(t, string(delivered), "local-ca")
		})
	}
}
