// Design: docs/architecture/web-interface.md -- YANG schema integration.

//go:build ze_cos

package web

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/iface/yang" // Register the interface owner.
	_ "github.com/ze-software/ze/internal/plugins/cos/yang"     // Register CoS bindings.
)

// TestCoSWebInterfaceViewKeepsOwnerMetadata builds the Finder fragments from
// the registered interface and CoS modules.
// VALIDATES: The interface help and unique-field tables reach the web editor.
// PREVENTS: The CoS module shadowing the metadata the web editor reads.
func TestCoSWebInterfaceViewKeepsOwnerMetadata(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	renderer, err := newHubRenderer()
	require.NoError(t, err)

	tree := config.NewTree()
	root := buildFragmentData(schema, tree, nil)
	iface := slices.IndexFunc(root.Sidebar, func(section SidebarSection) bool {
		return section.Name == "interface"
	})
	require.NotEqual(t, -1, iface, "the interface root must reach the web view")
	assert.Equal(t, "Network interface configuration.", root.Sidebar[iface].ShortHelp)

	handler := HandleFragment(renderer, schema, tree, nil, false, nil)
	for _, list := range []struct {
		name    string
		columns []string
	}{
		{"ethernet", []string{"mac/address", "mac/match"}},
		{"veth", []string{"mac/address"}},
		{"dummy", nil},
		{"bridge", []string{"mac/address"}},
	} {
		t.Run(list.name, func(t *testing.T) {
			request := httptest.NewRequestWithContext(t.Context(), http.MethodGet,
				"/show/interface/"+list.name+"/", http.NoBody)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			require.Equal(t, http.StatusOK, response.Code)
			body := response.Body.String()
			hasTable := strings.Contains(body, `class="finder-table detail-table"`)
			if len(list.columns) == 0 {
				assert.False(t, hasTable, "a list without unique fields must use the plain view")
				return
			}
			assert.True(t, hasTable, "the list's unique fields must produce a table")
			assert.True(t, strings.Contains(body, "<th>name</th>"), "missing interface key column")
			for _, name := range list.columns {
				assert.True(t, strings.Contains(body, "<th>"+name+"</th>"), "missing %s column", name)
			}
		})
	}
}
