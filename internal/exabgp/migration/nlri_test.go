// Design: docs/architecture/exabgp-bridge.md - migrated update rows.
package migration

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/nlriconfig"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/nlri/evpn"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/nlri/flowspec"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/nlri/mup"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/nlri/mvpn"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/nlri/srpolicy"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/nlri/vpls"
	"github.com/ze-software/ze/internal/component/config"
)

// SerializeTree is the test assertion for cases expecting successful conversion.
func SerializeTree(tree *config.Tree) string {
	text, err := Render(tree)
	if err != nil {
		panic(err)
	}
	return text
}

func migratedRow(t *testing.T, family string, entry *config.Tree) string {
	t.Helper()
	_, opaque := entry.Get("content")
	require.False(t, opaque)
	words, err := nlriconfig.Format(family, entry)
	require.NoError(t, err)
	return strings.Join(words, " ")
}

// VALIDATES: A broken migrated route fails the export before any text escapes.
func TestRenderRefusesInvalidRoute(t *testing.T) {
	tree := config.NewTree()
	update := config.NewTree()
	update.AddListEntry("nlri", "ipv4/unicast", config.NewTree())
	tree.AddListEntry("update", "", update)
	output, err := Render(tree)
	require.ErrorContains(t, err, "operation")
	require.Empty(t, output)
}
