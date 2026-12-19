// Design: docs/architecture/static-routes.md -- CLI editor navigation for routing { table ... }
// Related: model_commands.go, editor_walk.go -- edit path navigation and list entry writes

package cli

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// VALIDATES: CLI editor `edit`, `set`, `top`, `deactivate`, `activate`, and
// `delete` navigate a `routing { table <name> }` entry and its augmented
// `static` container cleanly.
// PREVENTS: routing table list navigation or augmented static child edits
// breaking in the CLI editor.
func TestEditorTopLevelRoutingTableNavigation(t *testing.T) {
	for _, user := range []string{"", "alice"} {
		t.Run("user="+user, func(t *testing.T) {
			m, _, _ := newCommitGrammarModel(t, user)
			run := func(line string) {
				t.Helper()
				*m = enterLine(t, *m, line)
				require.NoError(t, m.err, line)
			}

			run("set routing table tproxy id 100")
			run("edit routing table tproxy")
			require.Same(t, m.editor.tree.GetContainer("routing").GetList("table")["tproxy"], m.editor.WalkPath(m.contextPath))

			run("set description transparent-proxy")
			run("set static route 10.0.0.0/8 next hop 192.0.2.1")
			run("edit static")
			require.Same(t, m.editor.tree.GetContainer("routing").GetList("table")["tproxy"].GetContainer("static"), m.editor.WalkPath(m.contextPath))

			run("top")
			entry := m.editor.tree.GetContainer("routing").GetList("table")["tproxy"]
			require.NotNil(t, entry)
			id, ok := entry.Get("id")
			require.True(t, ok)
			require.Equal(t, "100", id)
			desc, ok := entry.Get("description")
			require.True(t, ok)
			require.Equal(t, "transparent-proxy", desc)
			route := entry.GetContainer("static").GetList("route")["10.0.0.0/8"]
			require.NotNil(t, route)

			run("deactivate routing table tproxy")
			require.True(t, m.editor.tree.GetContainer("routing").GetList("table")["tproxy"].IsInactive())
			run("activate routing table tproxy")
			require.False(t, m.editor.tree.GetContainer("routing").GetList("table")["tproxy"].IsInactive())
			run("delete routing table tproxy")
			require.Empty(t, m.editor.tree.GetContainer("routing").GetList("table"))
		})
	}
}
