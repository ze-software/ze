//go:build ze_as112 && ze_geodns && ze_web && ze_l2tp && ze_radius

// Design: docs/architecture/config/yang-config-design.md -- Shared types and defaults.
// Related: source_access_schema_test.go -- lookupConfNode walks the linked configuration.

package infra_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
)

// VALIDATES: the linked consumers retain their transport defaults, references
// and sensitive fields when nested uses statements are expanded.
// PREVENTS: a missing default or a lost secret flag appearing only at runtime.
func TestSharedServiceSettings(t *testing.T) {
	resolved, err := yang.DefaultLoader()
	require.NoError(t, err)
	leaf := func(path string) *model.Node {
		t.Helper()
		node := lookupConfNode(resolved, strings.Split(path, "/"))
		require.NotNil(t, node, path)
		require.NotNil(t, node.Type, path)
		return node
	}
	checkDefault := func(path, want string) {
		t.Helper()
		got, ok := leaf(path).SingleDefaultValue()
		require.True(t, ok, path)
		require.Equal(t, want, got, path)
	}
	sensitive := model.QualifiedName{Module: "ze-extensions", Local: "sensitive"}
	for _, service := range []string{"service/as112/", "service/geodns/"} {
		checkDefault(service+"tls/listen-port", "853")
		checkDefault(service+"doh/listen-port", "443")
		checkDefault(service+"doh/path", "/dns-query")
		require.True(t, leaf(service+"tls/key-file").HasExtension(sensitive), service)
		require.Equal(t, []string{"pki-certificate"}, yang.ReferenceSources(leaf(service+"tls/certificate")))
	}
	for _, server := range []string{"system/authentication/radius/server/", "l2tp/auth/radius/server/"} {
		checkDefault(server+"port", "1812")
		checkDefault(server+"require-message-authenticator", "true")
		require.True(t, leaf(server+"key").HasExtension(sensitive), server)
	}
	for path, source := range map[string]string{
		"bus/hub/server/certificate":  "pki-certificate",
		"bus/hub/client/ca":           "pki-ca",
		"environment/web/certificate": "pki-certificate",
	} {
		n := leaf(path)
		require.Equal(t, []string{source}, yang.ReferenceSources(n), path)
		require.Len(t, n.Type.Lengths, 1, path)
		require.Equal(t, "1", n.Type.Lengths[0].Min.String(), path)
		require.Equal(t, "255", n.Type.Lengths[0].Max.String(), path)
	}
}
